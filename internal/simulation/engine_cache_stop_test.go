package simulation

// StartCleanup 后台 goroutine 的退出时机与泄漏路径测试（M18 模式）。
//
// 覆盖三条泄漏路径：
//  1. ctx 被取消 → goroutine 必须退出且 drain 全部缓存引擎（Destroy 逐个调用），
//     否则 ONNX Runtime session 原生资源在服务关闭后仍驻留（测试/嵌入式场景为真实泄漏）；
//  2. Stop() → 显式终止 + drain（幂等，重复调用不重复销毁）；
//  3. 从未 StartCleanup 直接 Stop → 仍应 drain 现存条目（不 panic）。
//
// 判别性：若实现退化为"ctx.Done 仅 return 不 drain"，
// CtxCancel 测试将超时或断言 Destroy 计数为 0 而 FAIL。

import (
	"context"
	"fmt"
	"image"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/inference"
	"github.com/DavidSche/raven-go/pkg/types"
)

// destroyAwareEngine 统计 Predict/Destroy 调用，并检测"Destroy 之后仍被 Predict"的
// use-after-free 场景（真实 ONNX Runtime session 销毁后再 Predict 为未定义行为）。
// predictFn/destroyFn 为可选钩子（阻塞/定制行为），nil 时立即返回/完成。
// 计数用 atomic：排队 Predict 在后台 goroutine 中执行，测试主 goroutine 需并发读取。
type destroyAwareEngine struct {
	predictFn           func()
	destroyFn           func() // Destroy 钩子：测试用它阻塞销毁，观察"销毁临界区进行中"的确定性信号
	predictCalls        atomic.Int32
	predictAfterDestroy atomic.Int32
	destroyCalls        atomic.Int32
	destroyed           atomic.Bool
}

func (e *destroyAwareEngine) Predict(img image.Image) ([]*types.Detection, error) {
	if e.destroyed.Load() {
		e.predictAfterDestroy.Add(1)
	}
	e.predictCalls.Add(1)
	if e.predictFn != nil {
		e.predictFn()
	}
	return makeDetections([6]int{0, 90, 100, 100, 200, 200}), nil
}

func (e *destroyAwareEngine) Destroy() {
	e.destroyed.Store(true)
	e.destroyCalls.Add(1)
	if e.destroyFn != nil {
		e.destroyFn()
	}
}

func (e *destroyAwareEngine) MaxBatchSupport() int { return 1 }

// newStopCacheForTest 构造可注入计数引擎的缓存，返回 Destroy 计数器。
func newStopCacheForTest(maxEntries int) (*EngineCache, *atomic.Int32) {
	cache := NewEngineCache(maxEntries, time.Minute)
	var destroyed atomic.Int32
	return cache, &destroyed
}

// insertCountingViaGetOrCreate 走公有路径 GetOrCreate 插入 N 个计数引擎条目。
func insertCountingViaGetOrCreate(t *testing.T, cache *EngineCache, n int, destroyed *atomic.Int32) {
	t.Helper()
	for i := 0; i < n; i++ {
		key := fmt.Sprintf("k%d", i)
		if _, _, err := cache.GetOrCreate(key, func() (inference.Engine, error) {
			return &countingEngine{testEngine: testEngine{}, destroyed: destroyed}, nil
		}); err != nil {
			t.Fatalf("GetOrCreate(%q) failed: %v", key, err)
		}
	}
}

// TestEngineCache_Stop_DrainsAllEngines Stop() 后全部缓存引擎被销毁、缓存清空。
func TestEngineCache_Stop_DrainsAllEngines(t *testing.T) {
	cache, destroyed := newStopCacheForTest(10)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cache.StartCleanup(ctx, time.Millisecond)

	insertCountingViaGetOrCreate(t, cache, 3, destroyed)

	cache.Stop()

	if got := destroyed.Load(); got != 3 {
		t.Errorf("Destroy called %d times after Stop, want 3 (all cached engines)", got)
	}
	if snap := cache.Snapshot(); len(snap) != 0 {
		t.Errorf("cache not drained after Stop: %d entries remain", len(snap))
	}
}

// TestEngineCache_Stop_Idempotent 重复 Stop 不重复销毁（stopOnce 守卫）。
func TestEngineCache_Stop_Idempotent(t *testing.T) {
	cache, destroyed := newStopCacheForTest(10)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cache.StartCleanup(ctx, time.Millisecond)

	insertCountingViaGetOrCreate(t, cache, 2, destroyed)

	cache.Stop()
	cache.Stop() // 第二次：必须是无操作

	if got := destroyed.Load(); got != 2 {
		t.Errorf("Destroy called %d times after double Stop, want 2 (no double-destroy)", got)
	}
}

// TestEngineCache_Stop_WithoutStart 从未 StartCleanup 直接 Stop：仍应 drain 现存条目且不 panic。
func TestEngineCache_Stop_WithoutStart(t *testing.T) {
	cache, destroyed := newStopCacheForTest(10)

	insertCountingViaGetOrCreate(t, cache, 1, destroyed)

	cache.Stop()

	if got := destroyed.Load(); got != 1 {
		t.Errorf("Destroy called %d times, want 1 (drain works without StartCleanup)", got)
	}
}

// TestEngineCache_CtxCancel_DrainsEngines 外部 ctx 取消 → goroutine 退出并 drain 全部引擎。
// 这是真实服务关闭路径（App rootCtx 取消）的行为守卫。
func TestEngineCache_CtxCancel_DrainsEngines(t *testing.T) {
	cache, destroyed := newStopCacheForTest(10)
	ctx, cancel := context.WithCancel(context.Background())
	cache.StartCleanup(ctx, time.Millisecond)

	insertCountingViaGetOrCreate(t, cache, 3, destroyed)

	cancel()

	cache.cleanupWg.Wait()
	if len(cache.Snapshot()) != 0 || destroyed.Load() != 3 {
		t.Fatalf("ctx-cancel drain did not complete: entries=%d destroyed=%d, want 0/3",
			len(cache.Snapshot()), destroyed.Load())
	}
}

// TestEngineCache_StartCleanup_Idempotent 重复 StartCleanup 仅首次生效（startOnce），
// 第二次调用不产生第二个 goroutine（Stop 后 drain 计数不受影响）。
func TestEngineCache_StartCleanup_Idempotent(t *testing.T) {
	cache, destroyed := newStopCacheForTest(10)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cache.StartCleanup(ctx, time.Millisecond)
	cache.StartCleanup(ctx, time.Millisecond) // 第二次：无操作

	insertCountingViaGetOrCreate(t, cache, 1, destroyed)
	cache.Stop()

	if got := destroyed.Load(); got != 1 {
		t.Errorf("Destroy called %d times, want 1 (single drain from one goroutine)", got)
	}
}

// TestEngineCache_Stop_RejectsGetOrCreate Stop 后 GetOrCreate 直接拒绝（不调用 create），
// 终态语义不再接纳新引擎。
func TestEngineCache_Stop_RejectsGetOrCreate(t *testing.T) {
	cache, destroyed := newStopCacheForTest(10)
	cache.StartCleanup(context.Background(), time.Millisecond)

	insertCountingViaGetOrCreate(t, cache, 1, destroyed)
	cache.Stop()

	createCalled := false
	_, _, err := cache.GetOrCreate("after-stop", func() (inference.Engine, error) {
		createCalled = true
		return &countingEngine{testEngine: testEngine{}, destroyed: destroyed}, nil
	})
	if err != ErrCacheStopped {
		t.Fatalf("GetOrCreate after Stop err = %v, want ErrCacheStopped", err)
	}
	if createCalled {
		t.Error("create was invoked after Stop — must be rejected before building")
	}
}

// ─────────────────────────────────────────────────────
// 排队 Predict 对已销毁引擎执行的封堵（cachedEngine.Predict 的 stopped 检查）
// ─────────────────────────────────────────────────────

// TestCachedEngine_Predict_AfterStop_FailsFast Stop/drain 销毁引擎后，
// 仍持有条目引用的 Predict 必须快速失败（ErrCacheStopped），不再触碰底层 session。
func TestCachedEngine_Predict_AfterStop_FailsFast(t *testing.T) {
	cache := NewEngineCache(10, time.Hour)
	cache.StartCleanup(context.Background(), time.Millisecond)

	eng := &destroyAwareEngine{}
	ce, _, err := cache.GetOrCreate("k", func() (inference.Engine, error) { return eng, nil })
	if err != nil {
		t.Fatalf("GetOrCreate failed: %v", err)
	}

	// 正常路径：Stop 前 Predict 正常执行
	if _, err := ce.Predict(newTestImg(640, 640)); err != nil {
		t.Fatalf("Predict before Stop failed: %v", err)
	}
	if got := eng.predictCalls.Load(); got != 1 {
		t.Fatalf("engine.Predict called %d times before Stop, want 1", got)
	}

	cache.Stop()

	// Stop 后（条目已销毁）Predict 必须快速失败，不再触碰底层引擎
	_, err = ce.Predict(newTestImg(640, 640))
	if err != ErrCacheStopped {
		t.Fatalf("Predict after Stop err = %v, want ErrCacheStopped", err)
	}
	if got := eng.predictCalls.Load(); got != 1 {
		t.Errorf("engine.Predict called %d times after Stop, want 1 (destroyed engine must not be touched)", got)
	}
	if got := eng.predictAfterDestroy.Load(); got != 0 {
		t.Errorf("Predict ran after Destroy %d times, want 0 (use-after-free)", got)
	}
}

// TestCachedEngine_Predict_AfterEvict_FailsFast LRU 淘汰销毁引擎后，
// 已淘汰条目的 Predict 同样快速失败（evict 路径也必须置位 stopped）。
func TestCachedEngine_Predict_AfterEvict_FailsFast(t *testing.T) {
	cache := NewEngineCache(1, time.Hour) // maxEntries=1：插入第二条即淘汰第一条
	eng1 := &destroyAwareEngine{}
	eng2 := &destroyAwareEngine{}

	ce1, _, err := cache.GetOrCreate("k1", func() (inference.Engine, error) { return eng1, nil })
	if err != nil {
		t.Fatalf("GetOrCreate(k1) failed: %v", err)
	}
	ce2, _, err := cache.GetOrCreate("k2", func() (inference.Engine, error) { return eng2, nil })
	if err != nil {
		t.Fatalf("GetOrCreate(k2) failed: %v", err)
	}

	// k1 已被 LRU 淘汰并销毁：其条目 Predict 必须快速失败
	if got := eng1.destroyCalls.Load(); got != 1 {
		t.Fatalf("k1 Destroy called %d times after evict, want 1", got)
	}
	if _, err := ce1.Predict(newTestImg(640, 640)); err != ErrCacheStopped {
		t.Fatalf("evicted engine Predict err = %v, want ErrCacheStopped", err)
	}
	if got := eng1.predictCalls.Load(); got != 0 {
		t.Errorf("evicted engine.Predict called %d times, want 0", got)
	}

	// 存活条目不受影响
	if _, err := ce2.Predict(newTestImg(640, 640)); err != nil {
		t.Fatalf("live engine Predict failed: %v", err)
	}
	if got := eng2.predictCalls.Load(); got != 1 {
		t.Errorf("live engine.Predict called %d times, want 1", got)
	}
}

// TestCachedEngine_Predict_AfterTTL_FailsFast TTL 过期销毁引擎后，
// 已过期条目的 Predict 同样快速失败（cleanupExpired 路径也必须置位 stopped）。
func TestCachedEngine_Predict_AfterTTL_FailsFast(t *testing.T) {
	const ttl = time.Minute
	fixedNow := time.Date(2026, 8, 13, 12, 0, 0, 0, time.UTC)
	cache, _ := newTTLCacheForTest(fixedNow, ttl)

	eng := &destroyAwareEngine{}
	ce := &cachedEngine{engine: eng, key: "k", lastUsed: fixedNow.Add(-2 * ttl)}
	cache.entries["k"] = ce

	cache.cleanupExpired() // 过期条目被销毁并置位 stopped

	if got := eng.destroyCalls.Load(); got != 1 {
		t.Fatalf("Destroy called %d times after TTL cleanup, want 1", got)
	}
	if _, ok := cache.entries["k"]; ok {
		t.Fatal("expired entry still in cache after cleanup")
	}

	_, err := ce.Predict(newTestImg(640, 640))
	if err != ErrCacheStopped {
		t.Fatalf("Predict after TTL destroy err = %v, want ErrCacheStopped", err)
	}
	if got := eng.predictCalls.Load(); got != 0 {
		t.Errorf("destroyed engine.Predict called %d times, want 0", got)
	}
}

// TestCachedEngine_QueuedPredict_AfterDrain_FailsFast 排队 Predict 封堵测试：
// Predict #1 持锁阻塞时 Stop 触发 drain，排队中的 Predict #2 在销毁完成后拿到锁时
// 必须看到 stopped 而快速失败——不得对已销毁的 session 执行。
//
// 确定性设计：mock 的 Destroy 阻塞在 destroyRelease 上，测试等待 destroyEntered
// （drain 已进入 destroyEngine 临界区：stopped 已置位、ce.mu 被 drain 持有）后才派发
// Predict #2。此刻 #2 的 ce.mu.Lock 无论先排队还是后到达，都必然在 drain 释放锁之后
// 才获得（stopped 早已为 true）——无需依赖 mutex FIFO/调度，结果 100% 确定：
// #2 拿到锁 → 看到 stopped → ErrCacheStopped，引擎 Predict 不被调用。
func TestCachedEngine_QueuedPredict_AfterDrain_FailsFast(t *testing.T) {
	releaseFirst := make(chan struct{})
	var releaseFirstOnce sync.Once
	defer releaseFirstOnce.Do(func() { close(releaseFirst) }) // 失败路径也放行，避免 goroutine 泄漏
	firstStarted := make(chan struct{})
	var firstStartedOnce sync.Once // 幂等：回退实验中失控的 Predict #2 也会进 predictFn，重复 close 会 panic，需 Once 守卫

	destroyEntered := make(chan struct{}) // drain 进入 Destroy（stopped 已置位、持 ce.mu）时关闭
	destroyRelease := make(chan struct{})
	var destroyEnteredOnce sync.Once
	var destroyReleaseOnce sync.Once
	defer destroyReleaseOnce.Do(func() { close(destroyRelease) }) // 失败路径也放行 Destroy，避免 Stop 挂死

	eng := &destroyAwareEngine{
		predictFn: func() {
			firstStartedOnce.Do(func() { close(firstStarted) })
			<-releaseFirst // 阻塞在引擎内（Predict #1 持锁）
		},
		destroyFn: func() {
			destroyEnteredOnce.Do(func() { close(destroyEntered) })
			<-destroyRelease // 阻塞销毁：让测试观察到"销毁临界区进行中"
		},
	}

	cache := NewEngineCache(10, time.Hour)
	cache.StartCleanup(context.Background(), time.Millisecond)
	ce, _, err := cache.GetOrCreate("k", func() (inference.Engine, error) { return eng, nil })
	if err != nil {
		t.Fatalf("GetOrCreate failed: %v", err)
	}

	// Predict #1 持锁阻塞在引擎内（模拟长时间推理）
	firstDone := make(chan struct{})
	go func() {
		defer close(firstDone)
		_, _ = ce.Predict(newTestImg(640, 640))
	}()
	<-firstStarted

	// Stop：drain 先交换 entries，再排队等待 ce.mu（排在 Predict #1 之后）
	stopDone := make(chan struct{})
	go func() {
		cache.Stop()
		close(stopDone)
	}()

	releaseFirstOnce.Do(func() { close(releaseFirst) }) // 放行 Predict #1 → drain 获得 ce.mu
	<-firstDone

	// 等 drain 进入 Destroy 临界区：stopped 已置位、ce.mu 被 drain 持有（确定性锚点）
	select {
	case <-destroyEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("drain never entered Destroy within deadline")
	}

	// 此刻派发排队 Predict #2：无论它排队还是后到，都只能在 drain 释放 ce.mu 后
	// 获得锁——stopped 早已为 true，必然快速失败（无需依赖 mutex FIFO）
	queuedErr := make(chan error, 1)
	go func() {
		_, err := ce.Predict(newTestImg(640, 640))
		queuedErr <- err
	}()

	destroyReleaseOnce.Do(func() { close(destroyRelease) }) // 放行 Destroy → drain 完成销毁并释放锁

	// Stop 在销毁完成后返回
	select {
	case <-stopDone:
	case <-time.After(2 * time.Second):
		t.Fatal("Stop did not return after destroy completed")
	}

	// 排队 Predict #2 快速失败：不得对已销毁的 session 执行
	select {
	case err := <-queuedErr:
		if err != ErrCacheStopped {
			t.Fatalf("queued Predict err = %v, want ErrCacheStopped", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("queued Predict did not return after drain")
	}

	if got := eng.predictCalls.Load(); got != 1 {
		t.Errorf("engine.Predict called %d times, want 1 (queued Predict must not touch destroyed session)", got)
	}
	if got := eng.predictAfterDestroy.Load(); got != 0 {
		t.Errorf("Predict ran after Destroy %d times, want 0 (use-after-free)", got)
	}
	if got := eng.destroyCalls.Load(); got != 1 {
		t.Errorf("Destroy called %d times, want 1", got)
	}
}

// TestEngineCache_Stop_DestroysInflightCreate Stop 时已有 create 在 singleflight 中执行：
// 闭包二次检查发现 stopped 后销毁刚构建的引擎并返回 ErrCacheStopped（不泄漏）。
func TestEngineCache_Stop_DestroysInflightCreate(t *testing.T) {
	cache, destroyed := newStopCacheForTest(10)
	cache.StartCleanup(context.Background(), time.Millisecond)

	insertCountingViaGetOrCreate(t, cache, 1, destroyed)

	release := make(chan struct{})
	created := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, _, err := cache.GetOrCreate("inflight", func() (inference.Engine, error) {
			close(created)
			<-release // 卡住 create，等待 Stop 完成 drain
			return &countingEngine{testEngine: testEngine{}, destroyed: destroyed}, nil
		})
		done <- err
	}()

	<-created // create 已进入执行（singleflight 持有）
	cache.Stop()
	before := destroyed.Load()
	close(release)

	select {
	case err := <-done:
		if err != ErrCacheStopped {
			t.Fatalf("GetOrCreate during Stop err = %v, want ErrCacheStopped", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("GetOrCreate did not return after Stop")
	}
	if got := destroyed.Load(); got != before+1 {
		t.Errorf("Destroy called %d times, want %d (in-flight engine destroyed on stop, no leak)",
			got, before+1)
	}
}
