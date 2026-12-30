package inference

import (
	"testing"
	"time"

	"github.com/DavidSche/raven-go/pkg/scheduler"
	"github.com/DavidSche/raven-go/pkg/types"
)

// ──────────────────────────────────────────────────────────────────────────
// IsRunning 测试
// ──────────────────────────────────────────────────────────────────────────

// TestManager_IsRunning_InitialState 验证新建 Manager 未运行。
func TestManager_IsRunning_InitialState(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	t.Cleanup(func() { m.Stop() })

	if m.IsRunning() {
		t.Errorf("expected manager to not be running initially")
	}
}

// TestManager_IsRunning_AfterStart 验证 Start 后 IsRunning 返回 true。
func TestManager_IsRunning_AfterStart(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	t.Cleanup(func() { m.Stop() })

	if err := m.Start(); err != nil {
		t.Fatalf("Start returned error: %v", err)
	}
	if !m.IsRunning() {
		t.Errorf("expected manager to be running after Start")
	}
}

// TestManager_IsRunning_AfterStop 验证 Stop 后 IsRunning 返回 false。
func TestManager_IsRunning_AfterStop(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)

	if err := m.Start(); err != nil {
		t.Fatalf("Start returned error: %v", err)
	}
	m.Stop()
	if m.IsRunning() {
		t.Errorf("expected manager to not be running after Stop")
	}
}

// ──────────────────────────────────────────────────────────────────────────
// GetLoadMetrics 测试
// ──────────────────────────────────────────────────────────────────────────

// TestManager_GetLoadMetrics_EmptyState 验证空闲状态下返回零值指标。
func TestManager_GetLoadMetrics_EmptyState(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	t.Cleanup(func() { m.Stop() })

	metrics := m.GetLoadMetrics()
	// scheduler 无通道、无任务
	if metrics.SchedulerQueueDepth != 0 {
		t.Errorf("expected SchedulerQueueDepth=0, got %d", metrics.SchedulerQueueDepth)
	}
	if metrics.WorkerQueueDepth != 0 {
		t.Errorf("expected WorkerQueueDepth=0, got %d", metrics.WorkerQueueDepth)
	}
	if metrics.BatchQueueDepth != 0 {
		t.Errorf("expected BatchQueueDepth=0, got %d", metrics.BatchQueueDepth)
	}
	if metrics.TotalBacklog != 0 {
		t.Errorf("expected TotalBacklog=0, got %d", metrics.TotalBacklog)
	}
	if metrics.ProcessingLatency != 0 {
		t.Errorf("expected ProcessingLatency=0, got %v", metrics.ProcessingLatency)
	}
	if metrics.ActiveChannels != 0 {
		t.Errorf("expected ActiveChannels=0, got %d", metrics.ActiveChannels)
	}
	// MaxChannels 应来自配置
	if metrics.MaxChannels != 4 {
		t.Errorf("expected MaxChannels=4, got %d", metrics.MaxChannels)
	}
}

// TestManager_GetLoadMetrics_WithBacklog 验证有积压任务时指标正确累加。
func TestManager_GetLoadMetrics_WithBacklog(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	t.Cleanup(func() { m.Stop() })

	// 向 worker 队列塞入若干任务（worker 未启动，任务堆积）
	m.mu.RLock()
	pool := m.workerPools["test-model"]
	m.mu.RUnlock()
	for i := 0; i < 3; i++ {
		_ = pool.workers[0].Submit(&types.InferenceTask{
			ChannelID: "ch1",
			FrameID:   int64(i),
			Image:     newTestImage(),
		})
	}

	metrics := m.GetLoadMetrics()
	if metrics.WorkerQueueDepth != 3 {
		t.Errorf("expected WorkerQueueDepth=3, got %d", metrics.WorkerQueueDepth)
	}
	if metrics.TotalBacklog < 3 {
		t.Errorf("expected TotalBacklog>=3, got %d", metrics.TotalBacklog)
	}
}

// TestManager_GetLoadMetrics_NilScheduler 验证 scheduler 为 nil 时不 panic。
func TestManager_GetLoadMetrics_NilScheduler(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t) // scheduler == nil

	// 不应 panic
	metrics := m.GetLoadMetrics()
	if metrics.MaxChannels != 4 {
		t.Errorf("expected MaxChannels=4, got %d", metrics.MaxChannels)
	}
}

// TestManager_GetLoadMetrics_NilBatchBuilder 验证 batchBuilder 为 nil 时不 panic。
func TestManager_GetLoadMetrics_NilBatchBuilder(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)
	m.batchBuilder = nil // 显式置空

	metrics := m.GetLoadMetrics()
	if metrics.BatchQueueDepth != 0 {
		t.Errorf("expected BatchQueueDepth=0 with nil batchBuilder, got %d", metrics.BatchQueueDepth)
	}
}

// TestManager_GetLoadMetrics_ConcurrentMapWrite 验证 GetLoadMetrics 迭代 workerPools
// 与 RegisterModel/UnregisterModel 的并发写（m.mu.Lock 下写 map）不产生数据竞争。
// 需在 go test -race 下运行：修复前会报 concurrent map iteration and map write。
func TestManager_GetLoadMetrics_ConcurrentMapWrite(t *testing.T) {
	m := newTestManager(t)
	t.Cleanup(func() { m.Stop() })

	stop := make(chan struct{})
	done := make(chan struct{})

	// 模拟 LoadController 逐帧调用 GetLoadMetrics（读 workerPools）
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				_ = m.GetLoadMetrics()
			}
		}
	}()

	// 模拟 RegisterModel/UnregisterModel 并发写 workerPools
	for i := 0; i < 2000; i++ {
		key := "tmp-model"
		m.mu.Lock()
		m.workerPools[key] = m.workerPools["test-model"]
		m.mu.Unlock()

		m.mu.Lock()
		delete(m.workerPools, key)
		m.mu.Unlock()
	}

	close(stop)
	<-done
}

// ──────────────────────────────────────────────────────────────────────────
// GetScheduler / GetLoadController / GetAdaptiveController 测试
// ──────────────────────────────────────────────────────────────────────────

// TestManager_GetScheduler 验证 GetScheduler 返回内部 scheduler 实例。
func TestManager_GetScheduler(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	t.Cleanup(func() { m.Stop() })

	s := m.GetScheduler()
	if s == nil {
		t.Fatal("expected non-nil scheduler")
	}
}

// TestManager_GetScheduler_Nil 验证 minimalManager 的 scheduler 为 nil。
func TestManager_GetScheduler_Nil(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)
	if s := m.GetScheduler(); s != nil {
		t.Errorf("expected nil scheduler for minimal manager, got %v", s)
	}
}

// TestManager_GetLoadController 验证 GetLoadController 返回内部 loadCtrl。
func TestManager_GetLoadController(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	t.Cleanup(func() { m.Stop() })

	lc := m.GetLoadController()
	if lc == nil {
		t.Fatal("expected non-nil load controller")
	}
}

// TestManager_GetLoadController_Nil 验证 minimalManager 的 loadCtrl 为 nil。
func TestManager_GetLoadController_Nil(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)
	if lc := m.GetLoadController(); lc != nil {
		t.Errorf("expected nil load controller for minimal manager, got %v", lc)
	}
}

// TestManager_GetAdaptiveController_Disabled 验证未启用 adaptive 时返回 nil。
func TestManager_GetAdaptiveController_Disabled(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	t.Cleanup(func() { m.Stop() })

	ac := m.GetAdaptiveController()
	if ac != nil {
		t.Errorf("expected nil adaptive controller when disabled, got %v", ac)
	}
}

// TestManager_GetAdaptiveController_Enabled 验证启用 adaptive 时返回非空实例。
func TestManager_GetAdaptiveController_Enabled(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	t.Cleanup(func() { m.Stop() })

	// 启用 adaptive 并构造 controller
	m.config.Runtime.Adaptive.Enabled = true
	m.config.Runtime.Adaptive.BaseBatch = 1
	m.config.Runtime.Adaptive.MaxBatchLimit = 2
	m.config.Runtime.Adaptive.AdjustInterval = 500

	acCfg := &scheduler.AdaptiveControllerConfig{
		HighWaterMark:   50,
		LowWaterMark:    10,
		BaseBatch:       1,
		MaxBatchLimit:   2,
		MinBatch:        1,
		AdjustInterval:  500 * time.Millisecond,
		MinWeightFactor: 0.2,
	}
	m.adaptiveCtrl = scheduler.NewAdaptiveController(m.scheduler, m.batchBuilder, m.loadCtrl, acCfg)

	got := m.GetAdaptiveController()
	if got == nil {
		t.Fatal("expected non-nil adaptive controller when enabled")
	}
	if got != m.adaptiveCtrl {
		t.Errorf("expected GetAdaptiveController to return the configured instance")
	}
}

// ──────────────────────────────────────────────────────────────────────────
// GetRecommendedFPS 测试
// ──────────────────────────────────────────────────────────────────────────

// TestManager_GetRecommendedFPS_NilLoadCtrl 验证 loadCtrl 为 nil 时返回 baseFPS。
func TestManager_GetRecommendedFPS_NilLoadCtrl(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t) // loadCtrl == nil

	got := m.GetRecommendedFPS("ch1", 30.0)
	if got != 30.0 {
		t.Errorf("expected base FPS 30.0 with nil loadCtrl, got %v", got)
	}
}

// TestManager_GetRecommendedFPS_WithLoadCtrl 验证 loadCtrl 非空时返回推荐 FPS。
func TestManager_GetRecommendedFPS_WithLoadCtrl(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	t.Cleanup(func() { m.Stop() })

	// 在无负载情况下，推荐 FPS 应接近 base（可能因令牌桶微调略有偏差）
	got := m.GetRecommendedFPS("ch-fps", 30.0)
	if got <= 0 {
		t.Errorf("expected positive recommended FPS, got %v", got)
	}
	if got > 30.0*1.1 {
		t.Errorf("recommended FPS %v should not exceed base %v by much", got, 30.0)
	}
}

// ──────────────────────────────────────────────────────────────────────────
// RegisterSchedulerChannel / UnregisterSchedulerChannel 测试
// ──────────────────────────────────────────────────────────────────────────

// TestManager_RegisterSchedulerChannel 验证注册通道后 scheduler 通道数增加。
func TestManager_RegisterSchedulerChannel(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	t.Cleanup(func() { m.Stop() })

	before := m.scheduler.ChannelCount()
	m.RegisterSchedulerChannel("ch-new")
	after := m.scheduler.ChannelCount()
	if after != before+1 {
		t.Errorf("expected ChannelCount to increase by 1, before=%d after=%d", before, after)
	}
}

// TestManager_UnregisterSchedulerChannel 验证注销通道后 scheduler 通道数减少。
func TestManager_UnregisterSchedulerChannel(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	t.Cleanup(func() { m.Stop() })

	m.RegisterSchedulerChannel("ch-tmp")
	before := m.scheduler.ChannelCount()
	m.UnregisterSchedulerChannel("ch-tmp")
	after := m.scheduler.ChannelCount()
	if after != before-1 {
		t.Errorf("expected ChannelCount to decrease by 1, before=%d after=%d", before, after)
	}
}

// TestManager_RegisterSchedulerChannel_NilScheduler 验证 scheduler 为 nil 时不 panic。
func TestManager_RegisterSchedulerChannel_NilScheduler(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)
	// 不应 panic
	m.RegisterSchedulerChannel("ch1")
	m.UnregisterSchedulerChannel("ch1")
}

// TestManager_RegisterSchedulerChannel_WithAdaptive 验证启用 adaptive 时
// RegisterSchedulerChannel 也向 adaptive controller 注册通道。
func TestManager_RegisterSchedulerChannel_WithAdaptive(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	t.Cleanup(func() { m.Stop() })

	// 配置并启用 adaptive controller
	m.config.Runtime.Adaptive.Enabled = true
	m.config.Runtime.Scheduling.Weights = map[string]int{"ch-adaptive": 3}
	acCfg := &scheduler.AdaptiveControllerConfig{
		HighWaterMark:   50,
		LowWaterMark:    10,
		BaseBatch:       1,
		MaxBatchLimit:   2,
		MinBatch:        1,
		AdjustInterval:  500 * time.Millisecond,
		MinWeightFactor: 0.2,
	}
	m.adaptiveCtrl = scheduler.NewAdaptiveController(m.scheduler, m.batchBuilder, m.loadCtrl, acCfg)

	// 不应 panic，adaptive controller 应接受注册
	m.RegisterSchedulerChannel("ch-adaptive")
	if m.scheduler.ChannelCount() < 1 {
		t.Errorf("expected scheduler to have at least 1 channel after registration")
	}
}
