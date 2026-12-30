package inference

// engine_guard_test.go — GO-02 回归测试：
// 「推理超时后不得并发进入同一 ONNX session，销毁前必须等在飞调用归零」。

import (
	"image"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/pkg/types"
)

// blockingEngine 模拟卡住的 native 推理：Predict 阻塞直到 release 被关闭。
type blockingEngine struct {
	started   chan struct{}
	release   chan struct{}
	startOnce sync.Once

	active    atomic.Int32
	maxActive atomic.Int32
	destroyed atomic.Bool
}

func newBlockingEngine() *blockingEngine {
	return &blockingEngine{
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
}

func (e *blockingEngine) Predict(_ image.Image) ([]*types.Detection, error) {
	cur := e.active.Add(1)
	for {
		max := e.maxActive.Load()
		if cur <= max || e.maxActive.CompareAndSwap(max, cur) {
			break
		}
	}
	defer e.active.Add(-1)

	e.startOnce.Do(func() { close(e.started) })
	<-e.release
	return nil, nil
}

func (e *blockingEngine) Destroy() { e.destroyed.Store(true) }

func (e *blockingEngine) MaxBatchSupport() int { return 1 }

func testImage() image.Image {
	return image.NewRGBA(image.Rect(0, 0, 1, 1))
}

func TestGuardedEngine_TimeoutDegradesAndRejectsNewCalls(t *testing.T) {
	raw := newBlockingEngine()
	engine := guardEngine(raw)

	// 第一次调用在飞并超时（Worker 放弃等待，但 native 调用继续）
	firstDone := make(chan error, 1)
	go func() {
		_, err := engine.Predict(testImage())
		firstDone <- err
	}()

	select {
	case <-raw.started:
	case <-time.After(2 * time.Second):
		t.Fatal("predict did not start")
	}

	// 超时路径等价动作：标记降级
	markEngineDegraded(engine, "test timeout")

	// 后续调用必须快速失败，不得再进入 native 代码（maxActive 仍为 1）
	start := time.Now()
	if _, err := engine.Predict(testImage()); err != ErrEngineDegraded {
		t.Fatalf("err = %v, want ErrEngineDegraded", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("degraded engine must fail fast, took %s", elapsed)
	}
	if got := raw.maxActive.Load(); got != 1 {
		t.Fatalf("max concurrent native calls = %d, want 1 (no concurrent session entry after timeout)", got)
	}

	close(raw.release)
	if err := <-firstDone; err != nil {
		t.Fatalf("in-flight call error = %v", err)
	}
}

func TestGuardedEngine_DestroyWaitsForInFlightCall(t *testing.T) {
	raw := newBlockingEngine()
	engine := guardEngine(raw)

	predictDone := make(chan struct{})
	go func() {
		defer close(predictDone)
		_, _ = engine.Predict(testImage())
	}()
	<-raw.started

	destroyReturned := make(chan struct{})
	go func() {
		defer close(destroyReturned)
		engine.Destroy()
	}()

	// 在飞调用未结束时，Destroy 不得销毁 session
	select {
	case <-destroyReturned:
		t.Fatal("Destroy must wait for in-flight predict calls before destroying the session")
	case <-time.After(150 * time.Millisecond):
	}
	if raw.destroyed.Load() {
		t.Fatal("underlying session destroyed while a predict call was in flight (use-after-free risk)")
	}

	close(raw.release)
	select {
	case <-destroyReturned:
	case <-time.After(5 * time.Second):
		t.Fatal("Destroy did not return after in-flight call finished")
	}
	if !raw.destroyed.Load() {
		t.Fatal("Destroy must destroy the underlying session after draining")
	}
	<-predictDone
}

func TestGuardedEngine_DestroyIsIdempotent(t *testing.T) {
	raw := newBlockingEngine()
	engine := guardEngine(raw)
	engine.Destroy()
	engine.Destroy()
	if _, err := engine.Predict(testImage()); err != ErrEngineDegraded {
		t.Fatalf("err = %v, want ErrEngineDegraded after destroy", err)
	}
}

func TestWorker_PredictTimeoutQuarantinesEngine(t *testing.T) {
	raw := newBlockingEngine()
	defer close(raw.release)

	engine := guardEngine(raw)
	guard, ok := engine.(*guardedEngine)
	if !ok {
		t.Fatalf("guardEngine returned %T, want *guardedEngine", engine)
	}

	worker := NewWorker(engine, &WorkerConfig{
		QueueSize:      1,
		MaxBatch:       1,
		BatchTimeout:   time.Millisecond,
		PredictTimeout: 20 * time.Millisecond,
	})
	defer worker.Stop()

	_, err := worker.safePredict(testImage())
	if err == nil {
		t.Fatal("safePredict must report a timeout error for a hung engine")
	}
	if !guard.Degraded() {
		t.Fatal("worker timeout must mark the engine degraded so no further predict enters the session")
	}

	// 第二次调用不再启动 native 调用，直接失败
	if _, err := worker.safePredict(testImage()); err != ErrEngineDegraded {
		t.Fatalf("second call err = %v, want ErrEngineDegraded", err)
	}
	if got := raw.maxActive.Load(); got != 1 {
		t.Fatalf("max concurrent native calls = %d, want 1", got)
	}
}

func TestGuardEngine_PreservesBatchCapability(t *testing.T) {
	if _, ok := guardEngine(newBlockingEngine()).(BatchEngine); ok {
		t.Fatal("engine without PredictBatch must not become a BatchEngine after wrapping")
	}
	if _, ok := guardEngine(&batchCapableStub{}).(BatchEngine); !ok {
		t.Fatal("batch-capable engine must keep BatchEngine capability after wrapping")
	}
}

type batchCapableStub struct{}

func (e *batchCapableStub) Predict(image.Image) ([]*types.Detection, error) { return nil, nil }
func (e *batchCapableStub) PredictBatch([]image.Image) ([][]*types.Detection, error) {
	return nil, nil
}
func (e *batchCapableStub) Destroy()             {}
func (e *batchCapableStub) MaxBatchSupport() int { return 4 }

// anomalyStub 同时具备 AnomalyTaskPredictor 与 AnomalyWarmupEngine（真实 adapter 即如此）。
type anomalyStub struct {
	batchCapableStub
	taskCalls   atomic.Int32
	warmupCalls atomic.Int32
}

func (e *anomalyStub) PredictAnomalyTask(*types.InferenceTask) (*AnomalyPrediction, error) {
	e.taskCalls.Add(1)
	return &AnomalyPrediction{}, nil
}

func (e *anomalyStub) WarmupAnomaly(*config.ModelConfig) error {
	e.warmupCalls.Add(1)
	return nil
}

// 回归：包装后必须仍然满足 Worker/Manager 依赖的可选接口断言。
// 曾因统一包装成只实现 Engine 的结构体，异常引擎被当作普通检测引擎，
// 导致 E2E 报「anomaly direct prediction is unsupported」。
func TestGuardEngine_PreservesAnomalyTaskAndWarmupCapability(t *testing.T) {
	raw := &anomalyStub{}
	guarded := guardEngine(raw)

	taskPredictor, ok := guarded.(AnomalyTaskPredictor)
	if !ok {
		t.Fatal("anomaly engine lost AnomalyTaskPredictor capability after wrapping")
	}
	if _, err := taskPredictor.PredictAnomalyTask(&types.InferenceTask{}); err != nil {
		t.Fatalf("PredictAnomalyTask through guard: %v", err)
	}
	if got := raw.taskCalls.Load(); got != 1 {
		t.Fatalf("underlying PredictAnomalyTask calls = %d, want 1", got)
	}

	warmup, ok := guarded.(AnomalyWarmupEngine)
	if !ok {
		t.Fatal("anomaly engine lost AnomalyWarmupEngine capability after wrapping")
	}
	if err := warmup.WarmupAnomaly(&config.ModelConfig{}); err != nil {
		t.Fatalf("WarmupAnomaly through guard: %v", err)
	}
	if got := raw.warmupCalls.Load(); got != 1 {
		t.Fatalf("underlying WarmupAnomaly calls = %d, want 1", got)
	}

	// 普通引擎不得凭空获得异常接口
	if _, ok := guardEngine(newBlockingEngine()).(AnomalyTaskPredictor); ok {
		t.Fatal("detection engine must not become AnomalyTaskPredictor after wrapping")
	}
}

func TestGuardedAnomalyEngine_RejectsAfterDegrade(t *testing.T) {
	raw := &anomalyStub{}
	guarded := guardEngine(raw)
	markEngineDegraded(guarded, "test timeout")

	if _, err := guarded.(AnomalyTaskPredictor).PredictAnomalyTask(&types.InferenceTask{}); err == nil {
		t.Fatal("degraded anomaly engine must reject new tasks")
	}
	if got := raw.taskCalls.Load(); got != 0 {
		t.Fatalf("underlying PredictAnomalyTask calls = %d, want 0 after degrade", got)
	}
}
