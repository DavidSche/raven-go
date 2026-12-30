package inference

import (
	"errors"
	"image"
	"sync"
	"testing"

	"github.com/DavidSche/raven-go/pkg/types"
)

// ──────────────────────────────────────────────────────────────────────────
// WorkerPool 构造与基础方法
// ──────────────────────────────────────────────────────────────────────────

// TestNewWorkerPool 验证 NewWorkerPool 正确保存传入的 workers。
func TestNewWorkerPool(t *testing.T) {
	t.Parallel()
	engine := &fakeEngine{}
	w1 := NewWorker(engine, DefaultWorkerConfig())
	w2 := NewWorker(engine, DefaultWorkerConfig())

	pool := NewWorkerPool(w1, w2)
	if len(pool.workers) != 2 {
		t.Errorf("expected 2 workers in pool, got %d", len(pool.workers))
	}
}

// TestWorkerPool_Next_RoundRobin 验证 Next 以轮询方式选择 worker。
func TestWorkerPool_Next_RoundRobin(t *testing.T) {
	t.Parallel()
	// Arrange: 用不同 engine 标识不同 worker
	e1 := &fakeEngine{}
	e2 := &fakeEngine{}
	e3 := &fakeEngine{}
	pool := NewWorkerPool(
		NewWorker(e1, DefaultWorkerConfig()),
		NewWorker(e2, DefaultWorkerConfig()),
		NewWorker(e3, DefaultWorkerConfig()),
	)

	// Act & Assert: 连续 6 次调用应按 e1, e2, e3, e1, e2, e3 顺序循环
	expected := []*fakeEngine{e1, e2, e3, e1, e2, e3}
	for i, want := range expected {
		got := pool.Next()
		if got.engine != want {
			t.Errorf("call %d: expected engine %p, got %p", i, want, got.engine)
		}
	}
}

// TestWorkerPool_Next_SingleWorker 验证单 worker 池的 Next 始终返回同一 worker。
func TestWorkerPool_Next_SingleWorker(t *testing.T) {
	t.Parallel()
	engine := &fakeEngine{}
	pool := NewWorkerPool(NewWorker(engine, DefaultWorkerConfig()))

	w := pool.Next()
	for i := 0; i < 5; i++ {
		if pool.Next() != w {
			t.Fatalf("call %d: expected same worker for single-worker pool", i)
		}
	}
}

// TestWorkerPool_Next_Concurrent 验证 Next 在并发调用下不会出错且分配均衡。
func TestWorkerPool_Next_Concurrent(t *testing.T) {
	t.Parallel()
	const numWorkers = 4
	engines := make([]*fakeEngine, numWorkers)
	workers := make([]*Worker, numWorkers)
	for i := 0; i < numWorkers; i++ {
		engines[i] = &fakeEngine{}
		workers[i] = NewWorker(engines[i], DefaultWorkerConfig())
	}
	pool := NewWorkerPool(workers...)

	const goroutines = 50
	const callsPerGoroutine = 100
	var wg sync.WaitGroup
	selections := make([][]*Worker, goroutines)

	// Act: 并发调用 Next
	for g := 0; g < goroutines; g++ {
		selections[g] = make([]*Worker, callsPerGoroutine)
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			for c := 0; c < callsPerGoroutine; c++ {
				selections[idx][c] = pool.Next()
			}
		}(g)
	}
	wg.Wait()

	// Assert: 所有返回的 worker 都属于该池，且每个 worker 都被选中
	workerSet := make(map[*Worker]int)
	for g := 0; g < goroutines; g++ {
		for c := 0; c < callsPerGoroutine; c++ {
			w := selections[g][c]
			workerSet[w]++
		}
	}
	if len(workerSet) != numWorkers {
		t.Errorf("expected %d distinct workers selected, got %d", numWorkers, len(workerSet))
	}
	totalCalls := goroutines * callsPerGoroutine
	totalSelected := 0
	for _, count := range workerSet {
		totalSelected += count
	}
	if totalSelected != totalCalls {
		t.Errorf("expected %d total selections, got %d", totalCalls, totalSelected)
	}
}

// TestWorkerPool_TotalQueueDepth 验证 TotalQueueDepth 返回所有 worker 队列深度之和。
func TestWorkerPool_TotalQueueDepth(t *testing.T) {
	t.Parallel()
	engine := &fakeEngine{}
	w1 := NewWorker(engine, &WorkerConfig{QueueSize: 8, MaxBatch: 1, BatchTimeout: 1, PredictTimeout: 1000})
	w2 := NewWorker(engine, &WorkerConfig{QueueSize: 8, MaxBatch: 1, BatchTimeout: 1, PredictTimeout: 1000})
	pool := NewWorkerPool(w1, w2)

	// 初始为 0
	if depth := pool.TotalQueueDepth(); depth != 0 {
		t.Errorf("expected depth 0, got %d", depth)
	}

	// 向 w1 提交 2 个任务（worker 未启动，任务只入队）
	_ = w1.Submit(&types.InferenceTask{ChannelID: "ch1", FrameID: 1, Image: newTestImage()})
	_ = w1.Submit(&types.InferenceTask{ChannelID: "ch1", FrameID: 2, Image: newTestImage()})
	_ = w2.Submit(&types.InferenceTask{ChannelID: "ch1", FrameID: 3, Image: newTestImage()})

	if depth := pool.TotalQueueDepth(); depth != 3 {
		t.Errorf("expected depth 3, got %d", depth)
	}
}

// TestWorkerPool_MaxBatchSupport 验证 MaxBatchSupport 返回第一个 worker 的引擎批量支持。
func TestWorkerPool_MaxBatchSupport(t *testing.T) {
	t.Parallel()
	engine := &fakeEngine{maxBatch: 4}
	pool := NewWorkerPool(NewWorker(engine, DefaultWorkerConfig()))
	if got := pool.MaxBatchSupport(); got != 4 {
		t.Errorf("expected MaxBatchSupport=4, got %d", got)
	}
}

// TestWorkerPool_MaxBatchSupport_DefaultOne 验证 maxBatch<=0 时返回 1。
func TestWorkerPool_MaxBatchSupport_DefaultOne(t *testing.T) {
	t.Parallel()
	engine := &fakeEngine{maxBatch: 0}
	pool := NewWorkerPool(NewWorker(engine, DefaultWorkerConfig()))
	if got := pool.MaxBatchSupport(); got != 1 {
		t.Errorf("expected MaxBatchSupport=1 when maxBatch=0, got %d", got)
	}
}

// TestWorkerPool_MaxBatchSupport_NoWorkers 验证空池返回 1。
func TestWorkerPool_MaxBatchSupport_NoWorkers(t *testing.T) {
	t.Parallel()
	pool := NewWorkerPool()
	if got := pool.MaxBatchSupport(); got != 1 {
		t.Errorf("expected MaxBatchSupport=1 for empty pool, got %d", got)
	}
}

// TestWorkerPool_StartStop 验证 Start/Stop 不会 panic 并启动 worker。
func TestWorkerPool_StartStop(t *testing.T) {
	t.Parallel()
	engine := &fakeEngine{}
	pool := NewWorkerPool(
		NewWorker(engine, DefaultWorkerConfig()),
		NewWorker(engine, DefaultWorkerConfig()),
	)

	// Start 应启动所有 worker 的 processLoop goroutine
	pool.Start()
	// Stop 应取消所有 worker 并等待退出
	pool.Stop()

	// A shared engine is owned by the pool, not by each worker.
	if engine.destroyCount() != 1 {
		t.Errorf("expected 1 Destroy call for shared engine, got %d", engine.destroyCount())
	}
	pool.Stop()
	if engine.destroyCount() != 1 {
		t.Errorf("expected repeated Stop to be idempotent, got %d destroys", engine.destroyCount())
	}
}

// TestWorkerPool_DirectPredict 验证 DirectPredict 委托给第一个 worker 的引擎。
func TestWorkerPool_DirectPredict(t *testing.T) {
	t.Parallel()
	// Arrange: 第一个 worker 的引擎返回 2 个检测
	dets := []*types.Detection{
		{ClassID: 1, ClassName: "cat", Score: 0.9},
		{ClassID: 2, ClassName: "dog", Score: 0.8},
	}
	engine := &fakeEngine{dets: dets}
	pool := NewWorkerPool(NewWorker(engine, DefaultWorkerConfig()))

	// Act
	got, err := pool.DirectPredict(newTestImage())

	// Assert
	if err != nil {
		t.Fatalf("DirectPredict returned error: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 detections, got %d", len(got))
	}
	if got[0].ClassName != "cat" {
		t.Errorf("expected first detection 'cat', got %q", got[0].ClassName)
	}
	if engine.predictCount() != 1 {
		t.Errorf("expected 1 Predict call on engine, got %d", engine.predictCount())
	}
}

// TestWorkerPool_DirectPredict_PredictError 验证 DirectPredict 透传引擎错误。
func TestWorkerPool_DirectPredict_PredictError(t *testing.T) {
	t.Parallel()
	predictErr := errors.New("engine unavailable")
	engine := &fakeEngine{err: predictErr}
	pool := NewWorkerPool(NewWorker(engine, DefaultWorkerConfig()))

	got, err := pool.DirectPredict(newTestImage())
	if err == nil {
		t.Fatal("expected error from DirectPredict, got nil")
	}
	if !errors.Is(err, predictErr) {
		t.Errorf("expected error %v, got %v", predictErr, err)
	}
	if got != nil {
		t.Errorf("expected nil detections on error, got %v", got)
	}
}

// TestWorkerPool_DirectPredict_NoWorkers 验证空池 DirectPredict 返回错误。
func TestWorkerPool_DirectPredict_NoWorkers(t *testing.T) {
	t.Parallel()
	pool := NewWorkerPool()
	got, err := pool.DirectPredict(newTestImage())
	if err == nil {
		t.Fatal("expected error for DirectPredict on empty pool, got nil")
	}
	if got != nil {
		t.Errorf("expected nil detections, got %v", got)
	}
	if !contains(err.Error(), "no workers") {
		t.Errorf("expected 'no workers' error, got: %v", err)
	}
}

// TestWorkerPool_DirectPredict_NilImage 验证 DirectPredict 接受 nil 图像
// （透传给引擎，由引擎决定如何处理）。
func TestWorkerPool_DirectPredict_NilImage(t *testing.T) {
	t.Parallel()
	var capturedImg image.Image
	engine := &fakeEngine{
		predictFn: func(img image.Image) ([]*types.Detection, error) {
			capturedImg = img
			return nil, nil
		},
	}
	pool := NewWorkerPool(NewWorker(engine, DefaultWorkerConfig()))

	got, err := pool.DirectPredict(nil)
	if err != nil {
		t.Fatalf("DirectPredict with nil image returned error: %v", err)
	}
	if got != nil {
		t.Errorf("expected nil detections, got %v", got)
	}
	if capturedImg != nil {
		t.Errorf("expected engine to receive nil image, got %T", capturedImg)
	}
}

// ──────────────────────────────────────────────────────────────────────────
// WorkerPool 回调管理
// ──────────────────────────────────────────────────────────────────────────

// TestWorkerPool_RegisterCallback 验证 RegisterCallback 将回调注册到所有 worker。
func TestWorkerPool_RegisterCallback(t *testing.T) {
	t.Parallel()
	engine := &fakeEngine{}
	w1 := NewWorker(engine, DefaultWorkerConfig())
	w2 := NewWorker(engine, DefaultWorkerConfig())
	pool := NewWorkerPool(w1, w2)

	called := make(chan *types.InferenceResult, 4)
	cb := func(r *types.InferenceResult) { called <- r }

	pool.RegisterCallback("ch1", cb)

	// Assert: 两个 worker 的 callback 列表都应包含该回调
	for i, w := range []*Worker{w1, w2} {
		v, ok := w.callbacks.Load("ch1")
		if !ok {
			t.Errorf("worker %d: expected callback registered for ch1", i)
			continue
		}
		list := v.(*callbackList)
		list.mu.Lock()
		count := len(list.cbs)
		list.mu.Unlock()
		if count != 1 {
			t.Errorf("worker %d: expected 1 callback, got %d", i, count)
		}
	}
}

// TestWorkerPool_RegisterCallbackWithID 验证 RegisterCallbackWithID
// 在所有 worker 上以指定 callbackID 注册回调。
func TestWorkerPool_RegisterCallbackWithID(t *testing.T) {
	t.Parallel()
	engine := &fakeEngine{}
	w1 := NewWorker(engine, DefaultWorkerConfig())
	w2 := NewWorker(engine, DefaultWorkerConfig())
	pool := NewWorkerPool(w1, w2)

	cb := func(r *types.InferenceResult) {}
	pool.RegisterCallbackWithID("ch1", "cb-1", cb)
	pool.RegisterCallbackWithID("ch1", "cb-2", cb)

	for i, w := range []*Worker{w1, w2} {
		v, ok := w.callbacks.Load("ch1")
		if !ok {
			t.Errorf("worker %d: expected callback registered for ch1", i)
			continue
		}
		list := v.(*callbackList)
		list.mu.Lock()
		count := len(list.cbs)
		list.mu.Unlock()
		if count != 2 {
			t.Errorf("worker %d: expected 2 callbacks, got %d", i, count)
		}
	}
}

// TestWorkerPool_UnregisterCallback 验证 UnregisterCallback 在所有 worker 上删除通道。
func TestWorkerPool_UnregisterCallback(t *testing.T) {
	t.Parallel()
	engine := &fakeEngine{}
	w1 := NewWorker(engine, DefaultWorkerConfig())
	w2 := NewWorker(engine, DefaultWorkerConfig())
	pool := NewWorkerPool(w1, w2)

	pool.RegisterCallback("ch1", func(r *types.InferenceResult) {})
	pool.UnregisterCallback("ch1")

	for i, w := range []*Worker{w1, w2} {
		if _, ok := w.callbacks.Load("ch1"); ok {
			t.Errorf("worker %d: expected ch1 callback to be unregistered", i)
		}
	}
}

// TestWorkerPool_UnregisterCallbackByID 验证 UnregisterCallbackByID
// 在所有 worker 上按 ID 删除回调。
func TestWorkerPool_UnregisterCallbackByID(t *testing.T) {
	t.Parallel()
	engine := &fakeEngine{}
	w1 := NewWorker(engine, DefaultWorkerConfig())
	w2 := NewWorker(engine, DefaultWorkerConfig())
	pool := NewWorkerPool(w1, w2)

	pool.RegisterCallbackWithID("ch1", "cb-1", func(r *types.InferenceResult) {})
	pool.RegisterCallbackWithID("ch1", "cb-2", func(r *types.InferenceResult) {})

	// 删除 cb-1
	pool.UnregisterCallbackByID("ch1", "cb-1")

	for i, w := range []*Worker{w1, w2} {
		v, ok := w.callbacks.Load("ch1")
		if !ok {
			t.Errorf("worker %d: expected ch1 still registered (cb-2 remains)", i)
			continue
		}
		list := v.(*callbackList)
		list.mu.Lock()
		count := len(list.cbs)
		// 剩余的回调 id 应为 cb-2
		var ids []string
		for _, c := range list.cbs {
			ids = append(ids, c.id)
		}
		list.mu.Unlock()
		if count != 1 {
			t.Errorf("worker %d: expected 1 remaining callback, got %d (%v)", i, count, ids)
		}
		if count == 1 && ids[0] != "cb-2" {
			t.Errorf("worker %d: expected remaining callback id 'cb-2', got %q", i, ids[0])
		}
	}
}

// TestWorkerPool_UnregisterCallbackByID_LastRemovesChannel 验证删除最后一个回调时
// 会移除整个通道条目。
func TestWorkerPool_UnregisterCallbackByID_LastRemovesChannel(t *testing.T) {
	t.Parallel()
	engine := &fakeEngine{}
	w1 := NewWorker(engine, DefaultWorkerConfig())
	pool := NewWorkerPool(w1)

	pool.RegisterCallbackWithID("ch1", "cb-1", func(r *types.InferenceResult) {})
	pool.UnregisterCallbackByID("ch1", "cb-1")

	if _, ok := w1.callbacks.Load("ch1"); ok {
		t.Errorf("expected ch1 to be removed when last callback unregistered")
	}
}

// TestWorkerPool_UnregisterCallbackByID_NotFound 验证删除不存在的回调 ID 是安全的。
func TestWorkerPool_UnregisterCallbackByID_NotFound(t *testing.T) {
	t.Parallel()
	engine := &fakeEngine{}
	pool := NewWorkerPool(NewWorker(engine, DefaultWorkerConfig()))

	// 不应 panic
	pool.UnregisterCallbackByID("nonexistent", "nope")
	pool.UnregisterCallbackByID("ch1", "nope")
}

// ──────────────────────────────────────────────────────────────────────────
// Manager 上的 pool 相关查询方法
// ──────────────────────────────────────────────────────────────────────────

// TestManager_HasModel 验证 HasModel 正确返回模型是否存在。
// 同时覆盖 depth 引擎：depth 模型经 RegisterDepthEngine 写入 depthEngines
// （不在 workerPools 中），HasModel 应返回 true（修复前仅查 workerPools 返回 false）。
func TestManager_HasModel(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	t.Cleanup(func() { m.Stop() })

	// 注册一个 depth 引擎，验证 HasModel 对 depth 模型返回 true
	m.mu.Lock()
	m.depthEngines["depth-1"] = &NoopDepthEngine{}
	m.mu.Unlock()

	tests := []struct {
		name     string
		modelKey string
		want     bool
	}{
		{name: "existing_model", modelKey: "test-model", want: true},
		{name: "depth_engine", modelKey: "depth-1", want: true},
		{name: "missing_model", modelKey: "nonexistent", want: false},
		{name: "empty_key", modelKey: "", want: false},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := m.HasModel(tt.modelKey)
			if got != tt.want {
				t.Errorf("HasModel(%q) = %v, want %v", tt.modelKey, got, tt.want)
			}
		})
	}
}

// TestManager_GetModelMaxBatchSupport 验证查询已知/未知模型的批量支持。
func TestManager_GetModelMaxBatchSupport(t *testing.T) {
	t.Parallel()
	engine := &fakeEngine{maxBatch: 3}
	m := newMinimalManager(t)
	// 替换默认 engine 的 maxBatch
	m.mu.Lock()
	for _, pool := range m.workerPools {
		if len(pool.workers) > 0 {
			pool.workers[0].engine = engine
		}
	}
	m.mu.Unlock()

	if got := m.GetModelMaxBatchSupport("test-model"); got != 3 {
		t.Errorf("expected MaxBatchSupport=3, got %d", got)
	}
	// 未知模型返回 1
	if got := m.GetModelMaxBatchSupport("nonexistent"); got != 1 {
		t.Errorf("expected MaxBatchSupport=1 for missing model, got %d", got)
	}
}

// TestManager_GetDepthEngine_NoopFallback 验证未注册深度引擎时返回 NoopDepthEngine。
func TestManager_GetDepthEngine_NoopFallback(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	t.Cleanup(func() { m.Stop() })

	engine := m.GetDepthEngine("nonexistent")
	if engine == nil {
		t.Fatal("expected non-nil depth engine fallback")
	}
	// 应为 NoopDepthEngine
	if _, ok := engine.(*NoopDepthEngine); !ok {
		t.Errorf("expected NoopDepthEngine fallback, got %T", engine)
	}

	// NoopDepthEngine 应能处理 nil 图像而不 panic（bounds 会 panic on nil）
	// 使用真实图像测试
	img := newTestImage()
	result, err := engine.PredictDepth(img)
	if err != nil {
		t.Errorf("NoopDepthEngine.PredictDepth returned error: %v", err)
	}
	if result == nil {
		t.Fatal("expected non-nil result from NoopDepthEngine")
	}
	if result.Width != 10 || result.Height != 10 {
		t.Errorf("expected 10x10 result, got %dx%d", result.Width, result.Height)
	}
	// Destroy 应为空操作
	engine.Destroy()
}

// TestManager_GetDepthEngine_Registered 验证注册的深度引擎可被查询。
func TestManager_GetDepthEngine_Registered(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	t.Cleanup(func() { m.Stop() })

	// 注册一个 NoopDepthEngine
	noop := &NoopDepthEngine{}
	m.mu.Lock()
	m.depthEngines["depth-1"] = noop
	m.mu.Unlock()

	got := m.GetDepthEngine("depth-1")
	if got != noop {
		t.Errorf("expected registered depth engine, got different instance")
	}
}
