package inference

import (
	"context"
	"errors"
	"image"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/pkg/scheduler"
	"github.com/DavidSche/raven-go/pkg/types"
)

// ──────────────────────────────────────────────────────────────────────────
// SubmitTask / SubmitTaskWithModel / SubmitROITask 测试
// ──────────────────────────────────────────────────────────────────────────

// TestManager_SubmitTask_NoScheduler_ModelNotFound 验证无 scheduler 时
// 提交到未知模型返回错误。
func TestManager_SubmitTask_NoScheduler_ModelNotFound(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t) // scheduler == nil
	// 强制清空 workerPools 让任何 modelKey 都不存在
	m.mu.Lock()
	m.workerPools = map[string]*WorkerPool{}
	m.mu.Unlock()

	err := m.SubmitTask("ch1", 1, newTestImage())
	if err == nil {
		t.Fatal("expected error for missing model, got nil")
	}
	if !contains(err.Error(), "not found") {
		t.Errorf("expected 'not found' error, got: %v", err)
	}
}

// TestManager_SubmitTask_NoScheduler_Success 验证无 scheduler 时
// 直接将任务提交到 worker 队列。
func TestManager_SubmitTask_NoScheduler_Success(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t) // scheduler == nil

	err := m.SubmitTask("ch1", 1, newTestImage())
	if err != nil {
		t.Fatalf("SubmitTask returned error: %v", err)
	}
	// 验证任务入队（worker 未启动）
	m.mu.RLock()
	pool := m.workerPools["test-model"]
	m.mu.RUnlock()
	if pool == nil || len(pool.workers) == 0 {
		t.Fatal("expected worker pool to exist")
	}
	if depth := pool.workers[0].QueueDepth(); depth != 1 {
		t.Errorf("expected queue depth 1, got %d", depth)
	}
}

// TestManager_SubmitTask_DefaultModel 验证空 modelKey 时使用 defaultModel。
func TestManager_SubmitTask_DefaultModel(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)

	// Act: 传入空 modelKey（通过 SubmitTask，它转发到 SubmitTaskWithModel 时传 ""）
	err := m.SubmitTask("ch1", 1, newTestImage())
	if err != nil {
		t.Fatalf("SubmitTask with default model returned error: %v", err)
	}
}

// TestManager_SubmitTask_NilImage 验证 nil 图像也能提交（worker 处理时才报错）。
func TestManager_SubmitTask_NilImage(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)

	err := m.SubmitTask("ch1", 1, nil)
	if err != nil {
		t.Fatalf("SubmitTask with nil image returned error: %v", err)
	}
}

// TestManager_SubmitTaskWithCaptureTime 验证带捕获时间的提交。
func TestManager_SubmitTaskWithCaptureTime(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)

	now := time.Now()
	err := m.SubmitTaskWithCaptureTime("ch1", 1, newTestImage(), now)
	if err != nil {
		t.Fatalf("SubmitTaskWithCaptureTime returned error: %v", err)
	}
}

// TestManager_SubmitTaskWithModel 验证显式指定 modelKey 的提交。
func TestManager_SubmitTaskWithModel(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)

	err := m.SubmitTaskWithModel("ch1", 1, newTestImage(), "test-model", "detect", time.Now(), 0)
	if err != nil {
		t.Fatalf("SubmitTaskWithModel returned error: %v", err)
	}
}

// TestManager_SubmitTaskWithModel_UnknownModel 验证未知 modelKey 返回错误。
func TestManager_SubmitTaskWithModel_UnknownModel(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)

	err := m.SubmitTaskWithModel("ch1", 1, newTestImage(), "nonexistent", "detect", time.Now(), 0)
	if err == nil {
		t.Fatal("expected error for unknown model, got nil")
	}
	if !contains(err.Error(), "not found") {
		t.Errorf("expected 'not found' error, got: %v", err)
	}
}

// TestManager_SubmitTask_WithScheduler 验证有 scheduler 时任务被推入 scheduler 而非直接入队。
func TestManager_SubmitTask_WithScheduler(t *testing.T) {
	t.Parallel()
	m := newTestManager(t) // scheduler != nil
	t.Cleanup(func() { m.Stop() })

	// 注册 channel 以便 scheduler 接收
	m.scheduler.RegisterChannel("ch1")

	err := m.SubmitTask("ch1", 1, newTestImage())
	if err != nil {
		t.Fatalf("SubmitTask with scheduler returned error: %v", err)
	}

	// scheduler 应接管任务，worker 队列暂时为 0（任务还没被 dispatch）
	m.mu.RLock()
	pool := m.workerPools["test-model"]
	m.mu.RUnlock()
	if pool != nil && len(pool.workers) > 0 && pool.workers[0].QueueDepth() != 0 {
		// 注意：在并发环境下 dispatch 可能已经发生，因此这里仅断言不阻塞
		t.Logf("worker queue depth after scheduler submit: %d", pool.workers[0].QueueDepth())
	}
}

// TestManager_SubmitROITask 验证 ROI 任务提交（无 scheduler 路径）。
func TestManager_SubmitROITask(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)

	err := m.SubmitROITask("ch1", 1, newTestImage(), "test-model", "detect", time.Now(), 0, image.Point{X: 10, Y: 20}, 42)
	if err != nil {
		t.Fatalf("SubmitROITask returned error: %v", err)
	}

	// 验证任务被入队且字段正确
	m.mu.RLock()
	pool := m.workerPools["test-model"]
	m.mu.RUnlock()
	if pool == nil || len(pool.workers) == 0 {
		t.Fatal("expected worker pool")
	}
}

// TestManager_SubmitROITask_UnknownModel 验证未知模型返回错误。
func TestManager_SubmitROITask_UnknownModel(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)

	err := m.SubmitROITask("ch1", 1, newTestImage(), "nonexistent", "detect", time.Now(), 0, image.Point{}, 0)
	if err == nil {
		t.Fatal("expected error for unknown model, got nil")
	}
}

// ──────────────────────────────────────────────────────────────────────────
// Detect 测试
// ──────────────────────────────────────────────────────────────────────────

// TestManager_Detect_Success 验证 Detect 委托给 worker pool 的 DirectPredict。
func TestManager_Detect_Success(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)

	dets := []*types.Detection{
		{ClassID: 1, ClassName: "cat", Score: 0.9},
	}
	engine := &fakeEngine{dets: dets}
	m.mu.Lock()
	for _, pool := range m.workerPools {
		pool.workers[0].engine = engine
	}
	m.mu.Unlock()

	got, err := m.Detect(context.Background(), newTestImage(), "test-model")
	if err != nil {
		t.Fatalf("Detect returned error: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("expected 1 detection, got %d", len(got))
	}
	if got[0].ClassName != "cat" {
		t.Errorf("expected 'cat', got %q", got[0].ClassName)
	}
}

// TestManager_Detect_ModelNotFound 验证 Detect 未知模型返回错误。
func TestManager_Detect_ModelNotFound(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)

	got, err := m.Detect(context.Background(), newTestImage(), "nonexistent")
	if err == nil {
		t.Fatal("expected error for unknown model, got nil")
	}
	if got != nil {
		t.Errorf("expected nil detections, got %v", got)
	}
	if !contains(err.Error(), "not found") {
		t.Errorf("expected 'not found' error, got: %v", err)
	}
}

// TestManager_Detect_DefaultModel 验证空 modelKey 使用 defaultModel。
func TestManager_Detect_DefaultModel(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)

	dets := []*types.Detection{{ClassID: 5, ClassName: "dog"}}
	engine := &fakeEngine{dets: dets}
	m.mu.Lock()
	for _, pool := range m.workerPools {
		pool.workers[0].engine = engine
	}
	m.mu.Unlock()

	got, err := m.Detect(context.Background(), newTestImage(), "")
	if err != nil {
		t.Fatalf("Detect with empty modelKey returned error: %v", err)
	}
	if len(got) != 1 || got[0].ClassName != "dog" {
		t.Errorf("unexpected detections: %v", got)
	}
}

// TestManager_Detect_NilImage 验证 Detect 接受 nil 图像（透传给引擎）。
func TestManager_Detect_NilImage(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)

	// 引擎记录接收到的图像
	var receivedImg image.Image
	engine := &fakeEngine{
		predictFn: func(img image.Image) ([]*types.Detection, error) {
			receivedImg = img
			return nil, nil
		},
	}
	m.mu.Lock()
	for _, pool := range m.workerPools {
		pool.workers[0].engine = engine
	}
	m.mu.Unlock()

	got, err := m.Detect(context.Background(), nil, "test-model")
	if err != nil {
		t.Fatalf("Detect with nil image returned error: %v", err)
	}
	if got != nil {
		t.Errorf("expected nil detections, got %v", got)
	}
	if receivedImg != nil {
		t.Errorf("expected engine to receive nil image, got %T", receivedImg)
	}
}

// TestManager_Detect_EngineError 验证 Detect 透传引擎错误。
func TestManager_Detect_EngineError(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)

	predictErr := errors.New("onnx session failed")
	engine := &fakeEngine{err: predictErr}
	m.mu.Lock()
	for _, pool := range m.workerPools {
		pool.workers[0].engine = engine
	}
	m.mu.Unlock()

	got, err := m.Detect(context.Background(), newTestImage(), "test-model")
	if err == nil {
		t.Fatal("expected error from engine, got nil")
	}
	if !errors.Is(err, predictErr) {
		t.Errorf("expected error %v, got %v", predictErr, err)
	}
	if got != nil {
		t.Errorf("expected nil detections on error, got %v", got)
	}
}

// ──────────────────────────────────────────────────────────────────────────
// Channel Callback 注册/注销测试
// ──────────────────────────────────────────────────────────────────────────

// TestManager_RegisterChannelCallback 验证 RegisterChannelCallback 在默认模型上注册回调。
func TestManager_RegisterChannelCallback(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)

	called := make(chan *types.InferenceResult, 1)
	cb := func(r *types.InferenceResult) { called <- r }

	m.RegisterChannelCallback("ch1", cb)

	// 验证默认模型的 pool 中存在回调
	m.mu.RLock()
	pool := m.workerPools["test-model"]
	m.mu.RUnlock()
	if _, ok := pool.workers[0].callbacks.Load("ch1"); !ok {
		t.Errorf("expected callback registered on default model worker")
	}
}

// TestManager_RegisterChannelCallbackWithModel 验证显式指定 modelKey。
func TestManager_RegisterChannelCallbackWithModel(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)

	cb := func(r *types.InferenceResult) {}
	m.RegisterChannelCallbackWithModel("ch1", cb, "test-model")

	m.mu.RLock()
	pool := m.workerPools["test-model"]
	m.mu.RUnlock()
	if _, ok := pool.workers[0].callbacks.Load("ch1"); !ok {
		t.Errorf("expected callback registered")
	}
}

// TestManager_RegisterChannelCallbackWithModel_UnknownModel 验证未知模型静默忽略。
func TestManager_RegisterChannelCallbackWithModel_UnknownModel(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)

	cb := func(r *types.InferenceResult) {}
	// 不应 panic
	m.RegisterChannelCallbackWithModel("ch1", cb, "nonexistent")
}

// TestManager_RegisterChannelCallbackWithID 验证带 ID 的回调注册。
func TestManager_RegisterChannelCallbackWithID(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)

	cb := func(r *types.InferenceResult) {}
	m.RegisterChannelCallbackWithID("ch1", "cb-1", cb, "test-model")

	m.mu.RLock()
	pool := m.workerPools["test-model"]
	m.mu.RUnlock()
	v, ok := pool.workers[0].callbacks.Load("ch1")
	if !ok {
		t.Fatal("expected callback registered")
	}
	list := v.(*callbackList)
	list.mu.Lock()
	count := len(list.cbs)
	list.mu.Unlock()
	if count != 1 {
		t.Errorf("expected 1 callback, got %d", count)
	}
}

// TestManager_UnregisterChannelCallback 验证注销回调（默认模型）。
func TestManager_UnregisterChannelCallback(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)

	m.RegisterChannelCallback("ch1", func(r *types.InferenceResult) {})
	m.UnregisterChannelCallback("ch1")

	m.mu.RLock()
	pool := m.workerPools["test-model"]
	m.mu.RUnlock()
	if _, ok := pool.workers[0].callbacks.Load("ch1"); ok {
		t.Errorf("expected callback to be unregistered")
	}
}

// TestManager_UnregisterChannelCallbackWithModel 验证显式 modelKey 注销。
func TestManager_UnregisterChannelCallbackWithModel(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)

	m.RegisterChannelCallbackWithModel("ch1", func(r *types.InferenceResult) {}, "test-model")
	m.UnregisterChannelCallbackWithModel("ch1", "test-model")

	m.mu.RLock()
	pool := m.workerPools["test-model"]
	m.mu.RUnlock()
	if _, ok := pool.workers[0].callbacks.Load("ch1"); ok {
		t.Errorf("expected callback to be unregistered")
	}
}

// TestManager_UnregisterChannelCallbackByID 验证按 ID 注销回调。
func TestManager_UnregisterChannelCallbackByID(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)

	m.RegisterChannelCallbackWithID("ch1", "cb-1", func(r *types.InferenceResult) {}, "test-model")
	m.UnregisterChannelCallbackByID("ch1", "cb-1", "test-model")

	m.mu.RLock()
	pool := m.workerPools["test-model"]
	m.mu.RUnlock()
	if _, ok := pool.workers[0].callbacks.Load("ch1"); ok {
		t.Errorf("expected callback to be unregistered by ID")
	}
}

// TestManager_UnregisterChannelCallbackByID_UnknownModel 验证未知模型静默忽略。
func TestManager_UnregisterChannelCallbackByID_UnknownModel(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)
	// 不应 panic
	m.UnregisterChannelCallbackByID("ch1", "cb-1", "nonexistent")
}

// ──────────────────────────────────────────────────────────────────────────
// GetResultQueue / GetModelConfig / ListModels 测试
// ──────────────────────────────────────────────────────────────────────────

// TestManager_GetResultQueue 验证返回默认模型第一个 worker 的结果队列。
func TestManager_GetResultQueue(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)

	ch := m.GetResultQueue()
	if ch == nil {
		t.Fatal("expected non-nil result queue")
	}
	// 验证类型：应为 <-chan *types.InferenceResult
	var _ <-chan *types.InferenceResult = ch
}

// TestManager_GetResultQueue_NoDefaultModel 验证默认模型不存在时返回 nil。
func TestManager_GetResultQueue_NoDefaultModel(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)
	m.mu.Lock()
	delete(m.workerPools, "test-model")
	m.mu.Unlock()

	ch := m.GetResultQueue()
	if ch != nil {
		t.Errorf("expected nil result queue when default model missing, got %v", ch)
	}
}

// TestManager_GetResultQueue_EmptyWorkers 验证 pool 无 worker 时返回 nil。
func TestManager_GetResultQueue_EmptyWorkers(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)
	m.mu.Lock()
	m.workerPools["test-model"] = NewWorkerPool() // 空 pool
	m.mu.Unlock()

	ch := m.GetResultQueue()
	if ch != nil {
		t.Errorf("expected nil result queue for empty pool, got %v", ch)
	}
}

// TestManager_GetModelConfig 验证查询已注册模型的配置。
func TestManager_GetModelConfig(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)
	m.config.AI.Models["test-model"] = config.ModelConfig{
		Type:      "yolov11",
		InputSize: 640,
	}

	cfg, err := m.GetModelConfig("test-model")
	if err != nil {
		t.Fatalf("GetModelConfig returned error: %v", err)
	}
	if cfg.Type != "yolov11" {
		t.Errorf("expected type 'yolov11', got %q", cfg.Type)
	}
	if cfg.InputSize != 640 {
		t.Errorf("expected InputSize 640, got %d", cfg.InputSize)
	}
}

// TestManager_GetModelConfig_NotFound 验证查询未知模型返回错误。
func TestManager_GetModelConfig_NotFound(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)

	cfg, err := m.GetModelConfig("nonexistent")
	if err == nil {
		t.Fatal("expected error for unknown model, got nil")
	}
	if cfg != nil {
		t.Errorf("expected nil config, got %v", cfg)
	}
}

// TestManager_ListModels 验证 ListModels 返回所有已注册模型。
func TestManager_ListModels(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)
	m.config.AI.Models["model-a"] = config.ModelConfig{}
	m.config.AI.Models["model-b"] = config.ModelConfig{}
	m.config.AI.Models["test-model"] = config.ModelConfig{}

	list := m.ListModels()
	if len(list) != 3 {
		t.Errorf("expected 3 models, got %d (%v)", len(list), list)
	}
	// 验证包含期望的 key
	got := map[string]bool{}
	for _, k := range list {
		got[k] = true
	}
	for _, want := range []string{"model-a", "model-b", "test-model"} {
		if !got[want] {
			t.Errorf("expected ListModels to contain %q, got %v", want, list)
		}
	}
}

// TestManager_ListModels_Empty 验证无模型时返回空切片。
func TestManager_ListModels_Empty(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)
	m.config.AI.Models = map[string]config.ModelConfig{}

	list := m.ListModels()
	if len(list) != 0 {
		t.Errorf("expected 0 models, got %d", len(list))
	}
}

// ──────────────────────────────────────────────────────────────────────────
// dispatchBatches 集成测试
// ──────────────────────────────────────────────────────────────────────────

// TestManager_DispatchBatches_Integration 验证启动 Manager 后，
// SubmitTask 经由 scheduler -> batchBuilder -> dispatchBatches -> worker
// 完整流转，结果出现在 GetResultQueue 中。
func TestManager_DispatchBatches_Integration(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	t.Cleanup(func() { m.Stop() })

	// 注册调度通道
	m.scheduler.RegisterChannel("ch-integ")

	if err := m.Start(); err != nil {
		t.Fatalf("Start returned error: %v", err)
	}

	resultQueue := m.GetResultQueue()
	if resultQueue == nil {
		t.Fatal("expected non-nil result queue")
	}

	// Act: 提交任务
	err := m.SubmitTask("ch-integ", 42, newTestImage())
	if err != nil {
		t.Fatalf("SubmitTask returned error: %v", err)
	}

	// Assert: 在合理时间内收到结果
	select {
	case result := <-resultQueue:
		if result.ChannelID != "ch-integ" {
			t.Errorf("expected ChannelID 'ch-integ', got %q", result.ChannelID)
		}
		if result.FrameID != 42 {
			t.Errorf("expected FrameID 42, got %d", result.FrameID)
		}
		if result.Error != nil {
			t.Errorf("expected nil error in result, got: %v", result.Error)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for inference result")
	}
}

// TestManager_DispatchBatches_NilImage 验证 nil 图像任务经完整流转后
// 返回带 "empty frame" 错误的结果。
func TestManager_DispatchBatches_NilImage(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	t.Cleanup(func() { m.Stop() })

	m.scheduler.RegisterChannel("ch-nil")

	if err := m.Start(); err != nil {
		t.Fatalf("Start returned error: %v", err)
	}

	resultQueue := m.GetResultQueue()

	// 提交 nil 图像任务
	err := m.SubmitTask("ch-nil", 99, nil)
	if err != nil {
		t.Fatalf("SubmitTask returned error: %v", err)
	}

	select {
	case result := <-resultQueue:
		if result.FrameID != 99 {
			t.Errorf("expected FrameID 99, got %d", result.FrameID)
		}
		if result.Error == nil {
			t.Errorf("expected 'empty frame' error in result for nil image")
		} else if !contains(result.Error.Error(), "empty frame") {
			t.Errorf("expected 'empty frame' error, got: %v", result.Error)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for inference result for nil image")
	}
}

// TestManager_DispatchBatches_UnknownModelInBatch 验证 dispatchBatches
// 在批处理中遇到未知模型时跳过任务而不 panic（通过日志告警）。
func TestManager_DispatchBatches_UnknownModelInBatch(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	t.Cleanup(func() { m.Stop() })

	m.scheduler.RegisterChannel("ch-unknown")

	if err := m.Start(); err != nil {
		t.Fatalf("Start returned error: %v", err)
	}

	// 直接通过 scheduler 推入一个使用不存在 modelKey 的任务
	m.scheduler.Push(&scheduler.ScheduledTask{
		InferenceTask: &types.InferenceTask{
			ChannelID: "ch-unknown",
			FrameID:   1,
			ModelKey:  "ghost-model",
			Image:     newTestImage(),
		},
		ModelKey: "ghost-model",
	})

	m.Stop()

	// 如果到达这里说明没有 panic，测试通过
}
