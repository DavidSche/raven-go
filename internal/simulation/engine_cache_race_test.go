package simulation

// lastUsed 跨锁数据竞争的并发压力测试。
//
// 背景：lastUsed 此前在 Predict（ce.mu 下写）与 GetOrCreate 命中/evictLocked/
// cleanupExpired/Snapshot（仅 c.mu 下读写）之间无同步，构成数据竞争——time.Time
// 为多字结构，撕裂读可产生损坏时间（LRU 误淘汰、TTL 误删活条目）。修复后全部访问
// 经 ce.mu（touchLocked/touch 写、lastUsedAt 读）。
//
// 本测试并发压五个访问路径。本机无 cgo 跑不了 -race，它作为 CI 的 -race 回归门
// （修复前在 -race 下立即报 data race），本机作为并发压力路径保留。

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/inference"
)

// TestEngineCache_CleanupExpired_ZeroValueConcurrent 并发对零值缓存调用 cleanupExpired，
// 触发 now 的防御性 nil-guard：guard 的补默认写入必须持 c.mu，否则两个 goroutine
// 同时写 c.now 构成数据竞争（生产缓存构造时 now 已置位，本测试专门钉住 guard 路径）。
// 本测试永远不会功能性失败（竞态双方写同一 time.Now 值，无撕裂可见影响），
// 是纯 CI -race 门控：修复前在 -race 下报 write-write data race。本机无 cgo 仅验证不崩溃。
func TestEngineCache_CleanupExpired_ZeroValueConcurrent(t *testing.T) {
	var c EngineCache // 零值：now == nil、entries == nil、idleTTL == 0
	var wg sync.WaitGroup
	const iterations = 500 // 迭代次数界定压力时长（确定性，替代 time.Sleep soak）
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < iterations; j++ {
				c.cleanupExpired() // nil map 迭代无操作，仅触发 now guard
			}
		}()
	}
	wg.Wait()
	if c.now == nil {
		t.Error("now not initialized after cleanupExpired on zero-value cache")
	}
}

// TestEngineCache_LastUsed_ConcurrentAccess 并发驱动 lastUsed 的全部访问路径：
//  1. GetOrCreate 命中 → touch（c.mu 临界区内取 ce.mu 写）
//  2. Predict → touchLocked（ce.mu 内写）
//  3. LRU 淘汰 → evictLocked（c.mu 下 lastUsedAt 读）
//  4. TTL 清理 → cleanupExpired（c.mu 下 lastUsedAt 读，与 StartCleanup 后台
//     ticker 并发执行，进一步加码 c.mu 竞争）
//  5. Snapshot（c.mu 下 lastUsedAt 读）
//
// 结束后验证缓存被 Stop 正确 drain（无残留/无泄漏）。f 返回 false 表示缓存已停止
// （GetOrCreate 收到 ErrCacheStopped），goroutine 立即退出。
func TestEngineCache_LastUsed_ConcurrentAccess(t *testing.T) {
	cache := NewEngineCache(4, time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cache.StartCleanup(ctx, time.Millisecond)

	const n = 8
	ces := make([]*cachedEngine, n)
	for i := range ces {
		ce := &cachedEngine{
			engine:   &destroyAwareEngine{},
			key:      fmt.Sprintf("k%d", i),
			lastUsed: time.Now(),
		}
		cache.entries[ce.key] = ce
		ces[i] = ce
	}

	stop := make(chan struct{})
	var wg sync.WaitGroup
	const iterations = 300 // 每类路径的迭代上限（确定性，替代 time.Sleep soak）
	run := func(f func() bool) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < iterations; j++ {
				select {
				case <-stop:
					return
				default:
					if !f() {
						return
					}
				}
			}
		}()
	}

	img := newTestImg(64, 64)

	// 1. GetOrCreate 命中路径（touch）：并发命中既有 key
	run(func() bool {
		for i := range ces {
			if _, _, err := cache.GetOrCreate(fmt.Sprintf("k%d", i), func() (inference.Engine, error) {
				return &testEngine{}, nil
			}); err != nil {
				return false
			}
		}
		return true
	})

	// 2. Predict 路径（touchLocked）：持预先捕获的 ce 引用调用，可命中已淘汰/停止条目
	run(func() bool {
		for _, ce := range ces {
			_, _ = ce.Predict(img)
		}
		return true
	})

	// 3. LRU 淘汰路径（lastUsedAt 读）：插入超出 maxEntries 的唯一 key 持续触发 evictLocked
	spillSeq := 0
	run(func() bool {
		spillSeq++
		if _, _, err := cache.GetOrCreate(fmt.Sprintf("spill-%d", spillSeq), func() (inference.Engine, error) {
			return &testEngine{}, nil
		}); err != nil {
			return false
		}
		return true
	})

	// 4. TTL 清理路径（lastUsedAt 读）
	run(func() bool {
		cache.cleanupExpired()
		return true
	})

	// 5. Snapshot 路径（lastUsedAt 读）
	run(func() bool {
		_ = cache.Snapshot()
		return true
	})

	// 迭代次数界定的压力窗口；close(stop) 仅作提前退出通道
	close(stop)
	wg.Wait()

	cache.Stop()
	if snap := cache.Snapshot(); len(snap) != 0 {
		t.Errorf("cache not drained after Stop: %d entries remain", len(snap))
	}
}
