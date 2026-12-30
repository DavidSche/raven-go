package simulation

// Service.Stop 集成测试：Predict 进行中调用 Stop，验证 Stop 等待 in-flight 预测完成
// 后才销毁引擎（而非并发销毁）。
//
// 复用 pipeline_executor_integration_test.go 的集成构造模式：
//   1. DefaultConfig + 空模型 map（NewManager 成功且不加载真实引擎）
//   2. Manager 创建后向 cfg.AI.Models 注册 test-model（GetModelConfig 读实时配置 map）
//   3. 预填充 EngineCache 阻塞 mock 引擎（cacheKey 用 computeCacheKey 精确计算，确保命中
//      Service.Predict 内部的 GetOrCreate，绕过 EngineFactory 的真实 ONNX 构建）
//   4. NewService + 注入预填充缓存
//
// 关键断言（判别性）：
//   - Predict 阻塞期间 Stop 必须挂起（否则并发销毁 FAIL：destroyFn 检查 predictRunning）
//   - 放行后 Predict 正常返回 → Stop 返回 → 引擎恰好销毁 1 次且销毁时 Predict 已不在运行
//   - Stop 后缓存清空、再次 Predict 返回 ErrCacheStopped 链路错误
//
// 边界已封堵：cachedEngine.Predict 增加 stopped 检查（destroyEngine 销毁前置位），
// 排队等待 ce.mu 的 Predict 在 drain 销毁引擎后拿到锁时快速失败（ErrCacheStopped），
// 不再触碰已销毁的 ONNX session（详见 engine_cache_stop_test.go 的 QueuedPredict 用例）。
// 本测试聚焦另一条契约：in-flight Predict 期间 Stop 必须等待完成而非并发销毁。

import (
	"context"
	"errors"
	"image"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
	"github.com/DavidSche/raven-go/pkg/types"
)

// newStopTestService 构造可注入阻塞引擎的 Service（模式同 newTestExecutor）。
func newStopTestService(t *testing.T, mock inference.Engine) (*Service, *EngineCache) {
	t.Helper()

	cfg := config.DefaultConfig()
	cfg.AI.Models = make(map[string]config.ModelConfig)

	mgr, err := inference.NewManager(cfg)
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}

	cfg.AI.Models["test-model"] = config.ModelConfig{
		Type:          "yolo26",
		ModelPath:     "",
		ConfThreshold: 0.25,
		IOUThreshold:  0.45,
		InputSize:     640,
		Task:          "detect",
	}

	cache := NewEngineCache(10, time.Hour)
	baseCfg, err := mgr.GetModelConfig("test-model")
	if err != nil {
		t.Fatalf("GetModelConfig failed: %v", err)
	}
	runtimeCfg := resolveRuntimeConfig(baseCfg, SimulationConfig{})
	cacheKey := computeCacheKey("test-model", runtimeCfg)
	cache.entries[cacheKey] = &cachedEngine{
		engine:   mock,
		key:      cacheKey,
		lastUsed: time.Now(),
	}

	svc := NewService(cfg, mgr)
	svc.cache = cache // 注入预填充缓存：Predict 命中 mock，不触发真实 ONNX 构建
	return svc, cache
}

// TestService_Stop_WaitsForInflightPredict 核心集成测试：
// Predict 阻塞期间调用 Stop → Stop 必须等待而非并发销毁。
func TestService_Stop_WaitsForInflightPredict(t *testing.T) {
	predictStarted := make(chan struct{}) // Predict 进入阻塞段时关闭
	release := make(chan struct{})        // 测试放行 Predict 返回
	// Once 守卫：任意早期断言失败时 defer 也能放行 Predict，避免阻塞 goroutine 泄漏（重复 close 会 panic）
	var releaseOnce sync.Once
	defer releaseOnce.Do(func() { close(release) })

	var predictRunning atomic.Bool // 是否正处于 Predict 执行中
	var destroyedWhileRunning atomic.Bool
	var destroyed atomic.Int32

	mock := &mockEngine{
		predictFn: func(img image.Image) ([]*types.Detection, error) {
			predictRunning.Store(true)
			close(predictStarted)
			<-release
			predictRunning.Store(false)
			return makeDetections([6]int{0, 90, 100, 100, 200, 200}), nil
		},
		destroyFn: func() {
			destroyed.Add(1)
			if predictRunning.Load() {
				// drain 在取到 ce.mu 前不会 Destroy：Predict 持有 ce.mu 期间不可能走到这里
				destroyedWhileRunning.Store(true)
			}
		},
	}

	svc, cache := newStopTestService(t, mock)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.StartCleanup(ctx)

	img := newTestImg(640, 640)
	type predictOutcome struct {
		res *PredictResult
		err error
	}
	predictDone := make(chan predictOutcome, 1)
	go func() {
		res, err := svc.Predict(img, "test-model", SimulationConfig{})
		predictDone <- predictOutcome{res: res, err: err}
	}()

	// Predict 必须真正进入阻塞段（否则说明 cacheKey 未命中、走了真实引擎构建路径）
	select {
	case <-predictStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("Predict never reached the blocking engine (cacheKey mismatch?)")
	}

	stopDone := make(chan struct{})
	go func() {
		svc.Stop()
		close(stopDone)
	}()

	// 判别性断言 1：Predict 阻塞期间 Stop 必须挂起
	select {
	case <-stopDone:
		t.Fatal("Stop returned while Predict was still in flight — must wait for completion")
	case <-time.After(100 * time.Millisecond):
		// 正确：Stop 在 drain 等待 in-flight Predict 释放 ce.mu
	}

	releaseOnce.Do(func() { close(release) }) // 放行 Predict（幂等，兼容失败路径的 defer 放行）

	// Predict 正常返回且命中预填充缓存（引擎未被并发销毁）
	select {
	case out := <-predictDone:
		if out.err != nil {
			t.Fatalf("Predict failed: %v", out.err)
		}
		if len(out.res.Detections) != 1 {
			t.Errorf("detections = %d, want 1", len(out.res.Detections))
		}
		if !out.res.EngineCacheHit {
			t.Error("EngineCacheHit = false, want true (pre-populated mock must be hit)")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Predict did not return after release")
	}

	// 判别性断言 2：Predict 完成后 Stop 才返回
	select {
	case <-stopDone:
	case <-time.After(2 * time.Second):
		t.Fatal("Stop did not return after Predict completed")
	}

	if got := destroyed.Load(); got != 1 {
		t.Errorf("Destroy called %d times, want 1", got)
	}
	if destroyedWhileRunning.Load() {
		t.Error("engine destroyed while Predict in flight — Stop must wait for completion, not destroy concurrently")
	}
	if snap := cache.Snapshot(); len(snap) != 0 {
		t.Errorf("cache not drained after Stop: %d entries remain", len(snap))
	}

	// 终态：Stop 后再次 Predict 走 ErrCacheStopped 链路（不创建新引擎）
	// Service.Predict 以 %w 包装 ErrCacheStopped，errors.Is 精确断言哨兵而非错误文案
	_, err := svc.Predict(img, "test-model", SimulationConfig{})
	if !errors.Is(err, ErrCacheStopped) {
		t.Fatalf("Predict after Stop err = %v, want ErrCacheStopped", err)
	}
}
