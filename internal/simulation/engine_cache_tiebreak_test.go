package simulation

// LRU 平局测试：钉住 evictLocked 在 lastUsed 时钟粒度相同时用插入序号 seq 打破平局。
//
// 背景：既有 flaky——evictLocked 仅用严格 Before(lastUsed) 找最旧项，而 map 迭代顺序
// 随机；Windows 高负载下 time.Now() 连续调用可能落在同一时钟刻度，a/b 的 lastUsed 相等
// 时随机迭代可能先扫到 b 并把它当"最旧"驱逐（TestEngineCache_LRU_Eviction 偶发丢 b）。
// 修复：cachedEngine.seq 记录插入顺序，lastUsed 相等时驱逐 seq 更小（更早插入）者。
// 本测试直接构造相等 lastUsed 场景，确定性钉住该行为（回退实验：禁用 seq 平局后
// 20 次运行 18 次 FAIL——旧实现依赖 map 迭代顺序，多数运行失败，偶尔碰巧 PASS）。

import (
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/inference"
)

// evictLockedUnderLock 以持锁方式调用 evictLocked（其内部假定调用方持有 c.mu：
// 驱逐循环里会临时 Unlock 调 Destroy 再 Relock，未持锁直接调用会 panic）。
func evictLockedUnderLock(c *EngineCache) {
	c.mu.Lock()
	c.evictLocked()
	c.mu.Unlock()
}

// TestEngineCache_EvictLocked_TieBreakBySeq 直接驱动 evictLocked：构造 lastUsed 完全相等、
// seq 不同的条目，验证驱逐 seq 更小（更早插入）者，而非 map 迭代碰巧扫到的项。
func TestEngineCache_EvictLocked_TieBreakBySeq(t *testing.T) {
	t.Run("equal lastUsed evicts smaller seq", func(t *testing.T) {
		// 表驱动：lastUsed 全相等的条目，驱逐 seq 更小（更早插入）者；
		// 2 条目（单次驱逐）与 3 条目（循环连续驱逐，每轮取当前最小 seq）
		tests := []struct {
			name    string
			entries []struct {
				key string
				seq int64
			}
			// 驱逐后应保留的 key 集合（max=1，最后一个条目为后插入的“新”项）
			want string
		}{
			{"two entries", []struct {
				key string
				seq int64
			}{{"a", 0}, {"b", 1}}, "b"},
			{"two entries swapped seq", []struct {
				key string
				seq int64
			}{{"a", 1}, {"b", 0}}, "a"},
			{"three entries loop", []struct {
				key string
				seq int64
			}{{"a", 0}, {"b", 1}, {"c", 2}}, "c"},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				cache := NewEngineCache(1, time.Minute) // max=1：逐轮驱逐
				t0 := time.Now()
				for _, e := range tc.entries {
					cache.entries[e.key] = &cachedEngine{engine: &testEngine{}, key: e.key, lastUsed: t0, seq: e.seq}
				}

				evictLockedUnderLock(cache)

				snap := cache.Snapshot()
				if len(snap) != 1 {
					t.Fatalf("after eviction len = %d, want 1", len(snap))
				}
				if snap[0].Key != tc.want {
					t.Errorf("tied lastUsed: surviving entry = %q, want %q (smaller seq = earlier insertion must be evicted first)", snap[0].Key, tc.want)
				}
			})
		}
	})

	t.Run("strictly-older lastUsed still wins", func(t *testing.T) {
		cache := NewEngineCache(1, time.Minute)
		t0 := time.Now()
		// a 更早（lastUsed 更旧）但 seq 更大——lastUsed 主比较必须仍然优先
		cache.entries["a"] = &cachedEngine{engine: &testEngine{}, key: "a", lastUsed: t0.Add(-time.Hour), seq: 5}
		cache.entries["b"] = &cachedEngine{engine: &testEngine{}, key: "b", lastUsed: t0, seq: 0}

		evictLockedUnderLock(cache)

		snap := cache.Snapshot()
		if len(snap) != 1 {
			t.Fatalf("after eviction len = %d, want 1", len(snap))
		}
		if snap[0].Key != "b" {
			t.Errorf("evicted entry = %q, want %q (strictly-older lastUsed must win over seq)", snap[0].Key, "b")
		}
	})
}

// TestEngineCache_GetOrCreate_TieBreak_KeepsNewer 走 GetOrCreate 公有路径复现原 flaky 判别：
// a、b 插入后手动把 lastUsed 强制设为同一时刻（模拟时钟粒度退化），再插入 c 触发驱逐，
// 断言 a 被驱逐、b 仍在——修复前 map 迭代顺序不利时会驱逐 b。
func TestEngineCache_GetOrCreate_TieBreak_KeepsNewer(t *testing.T) {
	cache := NewEngineCache(2, time.Minute)
	for _, key := range []string{"a", "b"} {
		if _, hit, err := cache.GetOrCreate(key, func() (inference.Engine, error) { return &testEngine{}, nil }); err != nil {
			t.Fatalf("GetOrCreate(%q): %v", key, err)
		} else if hit {
			t.Fatalf("GetOrCreate(%q) unexpectedly hit", key)
		}
	}

	// 时钟粒度退化：a、b 的 lastUsed 落在同一刻度
	// 与生产写入一致经 ce.mu（c.mu → ce.mu 锁序），保持 lastUsed 全部访问受 ce.mu 保护的不变量
	t0 := time.Now()
	cache.mu.Lock()
	cache.entries["a"].mu.Lock()
	cache.entries["a"].lastUsed = t0
	cache.entries["a"].mu.Unlock()
	cache.entries["b"].mu.Lock()
	cache.entries["b"].lastUsed = t0
	cache.entries["b"].mu.Unlock()
	cache.mu.Unlock()

	if _, _, err := cache.GetOrCreate("c", func() (inference.Engine, error) { return &testEngine{}, nil }); err != nil {
		t.Fatalf("GetOrCreate(c): %v", err)
	}

	snap := cache.Snapshot()
	if len(snap) != 2 {
		t.Fatalf("after eviction len = %d, want 2 (a evicted, b+c kept)", len(snap))
	}
	foundB := false
	for _, s := range snap {
		if s.Key == "b" {
			foundB = true
		}
		if s.Key == "a" {
			t.Errorf("entry 'a' survived tie-break eviction — expected the earlier-inserted entry to be evicted")
		}
	}
	if !foundB {
		t.Errorf("entry 'b' missing after tie-break eviction — the original flaky (map-iteration-dependent eviction of 'b')")
	}
}
