package simulation

// TTL 清理时钟边界测试：通过注入固定时钟（EngineCache.now）确定性钉住
// cleanupExpired 的过期判定边界——严格大于 idleTTL 才过期（now.Sub(lastUsed) > idleTTL），
// 恰好等于 idleTTL 的条目必须保留（真实时钟下该边界依赖时钟粒度，无法确定性复现，
// 故引入可注入时钟；既有的 TestEngineCache_CleanupExpired 已改为注入前移时钟，
// 全部 TTL 路径均确定性执行，无 time.Sleep）。
//
// 判别性：若实现退化为 >=（或 <=、<），本测试的边界用例会立即失败（实测 > 改 >=
// 后 ClockBoundary 与 MixedRetention 全部 FAIL）。

import (
	"sync/atomic"
	"testing"
	"time"
)

// countingEngine 嵌入 testEngine，统计 Destroy 调用次数（验证过期条目释放资源）。
// 计数用 atomic：ctx 取消路径的 drain 在后台 goroutine 中执行，测试主 goroutine 需并发读取。
type countingEngine struct {
	testEngine
	destroyed *atomic.Int32
}

func (e *countingEngine) Destroy() { e.destroyed.Add(1) }

// newTTLCacheForTest 构造注入固定时钟的缓存，返回 Destroy 计数器。
func newTTLCacheForTest(fixedNow time.Time, ttl time.Duration) (*EngineCache, *atomic.Int32) {
	cache := NewEngineCache(10, ttl)
	cache.now = func() time.Time { return fixedNow }
	var destroyed atomic.Int32
	return cache, &destroyed
}

// insertCountingEntry 直接插入带 Destroy 计数的条目。
func insertCountingEntry(cache *EngineCache, key string, lastUsed time.Time, destroyed *atomic.Int32) {
	cache.entries[key] = &cachedEngine{
		engine:   &countingEngine{testEngine: testEngine{}, destroyed: destroyed},
		key:      key,
		lastUsed: lastUsed,
	}
}

// TestEngineCache_CleanupExpired_ClockBoundary 钉住 TTL 边界三态：
//   - exactlyTTL：now.Sub(lastUsed) 恰好 == idleTTL → 保留（严格大于才过期）
//   - overTTL：超 idleTTL 1ns → 删除（且 Destroy 被调用）
//   - active：lastUsed == now → 保留
func TestEngineCache_CleanupExpired_ClockBoundary(t *testing.T) {
	const ttl = time.Minute
	fixedNow := time.Date(2026, 8, 13, 12, 0, 0, 0, time.UTC)
	cache, destroyed := newTTLCacheForTest(fixedNow, ttl)

	insertCountingEntry(cache, "active", fixedNow, destroyed)                            // 活跃：now.Sub = 0
	insertCountingEntry(cache, "exactlyTTL", fixedNow.Add(-ttl), destroyed)              // 恰好边界：now.Sub == ttl
	insertCountingEntry(cache, "overTTL", fixedNow.Add(-ttl-time.Nanosecond), destroyed) // 超 1ns：now.Sub > ttl

	cache.cleanupExpired()

	snap := cache.Snapshot()
	if len(snap) != 2 {
		t.Fatalf("after cleanup len = %d, want 2 (active + exactlyTTL kept, overTTL evicted)", len(snap))
	}
	kept := map[string]bool{}
	for _, s := range snap {
		kept[s.Key] = true
	}
	if !kept["active"] {
		t.Errorf("entry 'active' (now.Sub=0) was evicted — must be kept")
	}
	if !kept["exactlyTTL"] {
		t.Errorf("entry 'exactlyTTL' (now.Sub == idleTTL) was evicted — strictly-greater-than boundary violated")
	}
	if kept["overTTL"] {
		t.Errorf("entry 'overTTL' (now.Sub == idleTTL+1ns) survived — must be evicted")
	}
	if destroyed.Load() != 1 {
		t.Errorf("Destroy called %d times, want 1 (only the expired entry)", destroyed.Load())
	}
}

// TestEngineCache_CleanupExpired_MixedRetention 混合场景：同轮清理只删过期的，
// 未过期条目（含边界）原样保留。
func TestEngineCache_CleanupExpired_MixedRetention(t *testing.T) {
	const ttl = 30 * time.Second
	fixedNow := time.Date(2026, 8, 13, 8, 30, 0, 0, time.UTC)
	cache, destroyed := newTTLCacheForTest(fixedNow, ttl)

	// ages 记录各条目年龄，错误信息用它而非事后读 entries（避免 key 被误删后 nil 解引用）
	ages := map[string]time.Duration{}
	insert := func(key string, age time.Duration) {
		ages[key] = age
		insertCountingEntry(cache, key, fixedNow.Add(-age), destroyed)
	}
	insert("a", 0)                 // 活跃
	insert("b", ttl)               // 恰好边界
	insert("c", ttl-1*time.Second) // 边界内
	insert("d", ttl+1*time.Second) // 过期
	insert("e", 2*ttl)             // 深度过期

	cache.cleanupExpired()

	snap := cache.Snapshot()
	if len(snap) != 3 {
		t.Fatalf("after cleanup len = %d, want 3 (a/b/c kept, d/e evicted)", len(snap))
	}
	kept := map[string]bool{}
	for _, s := range snap {
		kept[s.Key] = true
	}
	for _, k := range []string{"a", "b", "c"} {
		if !kept[k] {
			t.Errorf("entry %q (age %v <= ttl %v) was evicted — must be kept", k, ages[k], ttl)
		}
	}
	for _, k := range []string{"d", "e"} {
		if kept[k] {
			t.Errorf("entry %q (age %v > ttl %v) survived — must be evicted", k, ages[k], ttl)
		}
	}
	if destroyed.Load() != 2 {
		t.Errorf("Destroy called %d times, want 2 (d + e)", destroyed.Load())
	}
}
