package inference

import (
	"testing"
	"time"

	"github.com/DavidSche/raven-go/pkg/scheduler"
)

// TestParseScheduleStrategy 验证字符串到 ScheduleStrategy 的映射（表驱动测试）。
func TestParseScheduleStrategy(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   string
		want scheduler.ScheduleStrategy
	}{
		{name: "weighted", in: "weighted", want: scheduler.Weighted},
		{name: "priority", in: "priority", want: scheduler.Priority},
		{name: "roundrobin_default", in: "roundrobin", want: scheduler.RoundRobin},
		{name: "empty_defaults_to_roundrobin", in: "", want: scheduler.RoundRobin},
		{name: "unknown_defaults_to_roundrobin", in: "unknown_strategy", want: scheduler.RoundRobin},
		{name: "case_sensitive_unknown", in: "Weighted", want: scheduler.RoundRobin},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := parseScheduleStrategy(tt.in)
			if got != tt.want {
				t.Errorf("parseScheduleStrategy(%q) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

// TestManager_Stop_NotRunning 验证对未启动的 Manager 调用 Stop 是安全的空操作。
func TestManager_Stop_NotRunning(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	// 未调用 Start，running 为 false；Stop 应当是空操作且不阻塞。
	done := make(chan struct{})
	go func() {
		m.Stop()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Stop() on non-running manager blocked")
	}
	if m.IsRunning() {
		t.Errorf("expected manager to remain not running after Stop()")
	}
}

// TestManager_StartAndStop 验证 Start/Stop 完整生命周期。
func TestManager_StartAndStop(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	t.Cleanup(func() { m.Stop() })

	// Arrange: 初始状态未运行
	if m.IsRunning() {
		t.Fatalf("expected manager to not be running initially")
	}

	// Act: 启动
	if err := m.Start(); err != nil {
		t.Fatalf("Start() returned error: %v", err)
	}

	// Assert: 正在运行
	if !m.IsRunning() {
		t.Errorf("expected manager to be running after Start()")
	}

	// Act: 停止
	m.Stop()
	if m.IsRunning() {
		t.Errorf("expected manager to not be running after Stop()")
	}
}

// TestManager_Start_AlreadyRunning 验证重复 Start 返回错误。
func TestManager_Start_AlreadyRunning(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	t.Cleanup(func() { m.Stop() })

	if err := m.Start(); err != nil {
		t.Fatalf("first Start() returned error: %v", err)
	}

	// 第二次 Start 应返回 "already running" 错误
	err := m.Start()
	if err == nil {
		t.Fatal("expected error when starting already-running manager, got nil")
	}
	if !contains(err.Error(), "already running") {
		t.Errorf("expected 'already running' error, got: %v", err)
	}
}

// TestManager_StopWithTimeout_NotRunning 验证对未运行的 Manager
// 调用 StopWithTimeout 立即返回 nil。
func TestManager_StopWithTimeout_NotRunning(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	// 未启动：应立即返回 nil
	done := make(chan error, 1)
	go func() {
		done <- m.StopWithTimeout(1 * time.Second)
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("expected nil error for StopWithTimeout on non-running manager, got: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("StopWithTimeout on non-running manager blocked")
	}
}

// TestManager_StopWithTimeout_Success 验证正常停止流程。
func TestManager_StopWithTimeout_Success(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)

	if err := m.Start(); err != nil {
		t.Fatalf("Start() returned error: %v", err)
	}

	err := m.StopWithTimeout(5 * time.Second)
	if err != nil {
		t.Errorf("StopWithTimeout() returned error: %v", err)
	}
	if m.IsRunning() {
		t.Errorf("expected manager to not be running after StopWithTimeout()")
	}
}

// TestManager_Stop_ConcurrentMapWrite 验证 Stop 迭代 workerPools/depthEngines
// 与 RegisterModel/UnregisterModel 的并发写（m.mu.Lock 下写 map）不产生数据竞争。
// 需在 go test -race 下运行：修复前会报 concurrent map iteration and map write。
func TestManager_Stop_ConcurrentMapWrite(t *testing.T) {
	m := newTestManager(t)

	if err := m.Start(); err != nil {
		t.Fatalf("Start() returned error: %v", err)
	}

	stop := make(chan struct{})
	done := make(chan struct{})

	// 写 goroutine 模拟 RegisterModel/UnregisterModel 并发写 workerPools。
	// 必须写入独立的 pool 实例：若复用 test-model 的 pool 指针，Stop() 快照
	// 可能同时捕获两个键指向同一 pool，导致 pool.Stop() 被调用两次
	// （Worker.Stop() 非幂等，close(closed channel) 会 panic）。
	extraPool := NewWorkerPool(NewWorker(&fakeEngine{}, &WorkerConfig{
		QueueSize: 8, MaxBatch: 1, BatchTimeout: 10 * time.Millisecond, PredictTimeout: time.Second,
	}))
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			m.mu.Lock()
			m.workerPools["race-stop-model"] = extraPool
			m.mu.Unlock()

			m.mu.Lock()
			delete(m.workerPools, "race-stop-model")
			m.mu.Unlock()
		}
	}()

	// Act: 并发执行 Stop（迭代 workerPools + depthEngines）
	m.Stop()

	close(stop)
	<-done

	if m.IsRunning() {
		t.Errorf("expected manager to not be running after Stop()")
	}
}

// TestManager_StopWithTimeout_ConcurrentMapWrite 验证 StopWithTimeout 迭代
// workerPools 与 RegisterModel/UnregisterModel 的并发写不产生数据竞争。
// 需在 go test -race 下运行。
func TestManager_StopWithTimeout_ConcurrentMapWrite(t *testing.T) {
	m := newTestManager(t)

	if err := m.Start(); err != nil {
		t.Fatalf("Start() returned error: %v", err)
	}

	stop := make(chan struct{})
	done := make(chan struct{})

	// 写 goroutine 模拟 RegisterModel/UnregisterModel 并发写 workerPools。
	// 与 TestManager_Stop_ConcurrentMapWrite 同理，必须用独立 pool 实例
	// 避免两个键指向同一 pool 导致双重 Stop（close(closed channel) panic）。
	extraPool := NewWorkerPool(NewWorker(&fakeEngine{}, &WorkerConfig{
		QueueSize: 8, MaxBatch: 1, BatchTimeout: 10 * time.Millisecond, PredictTimeout: time.Second,
	}))
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			m.mu.Lock()
			m.workerPools["race-stopt-model"] = extraPool
			m.mu.Unlock()

			m.mu.Lock()
			delete(m.workerPools, "race-stopt-model")
			m.mu.Unlock()
		}
	}()

	// Act: 并发执行 StopWithTimeout（迭代 workerPools）
	err := m.StopWithTimeout(5 * time.Second)

	close(stop)
	<-done

	if err != nil {
		t.Errorf("StopWithTimeout() returned error: %v", err)
	}
	if m.IsRunning() {
		t.Errorf("expected manager to not be running after StopWithTimeout()")
	}
}

// TestManager_SetNotifier 验证 SetNotifier 将通知器传播给所有 worker。
func TestManager_SetNotifier(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	t.Cleanup(func() { m.Stop() })

	notifier := &fakeNotifier{}
	m.SetNotifier(notifier)

	// Assert: 每个 worker 的 notifier 字段被设置
	m.mu.RLock()
	for _, pool := range m.workerPools {
		for _, w := range pool.workers {
			if w.notifier == nil {
				t.Errorf("expected worker notifier to be set after SetNotifier")
			}
		}
	}
	m.mu.RUnlock()
}

// TestManager_NotifierForwarding 验证 Manager 的 InferenceTimeout /
// InferenceWorkerPanic 方法会转发给已注册的 notifier。
func TestManager_NotifierForwarding(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	t.Cleanup(func() { m.Stop() })

	notifier := &fakeNotifier{}
	m.SetNotifier(notifier)

	// Act: 调用转发方法
	m.InferenceTimeout("scenario-1", "timeout msg", map[string]any{"k": "v"})
	m.InferenceWorkerPanic("scenario-2", "panic msg", map[string]any{"k2": "v2"})

	// Assert: notifier 收到对应调用
	if notifier.timeoutCount() != 1 {
		t.Errorf("expected 1 timeout call, got %d", notifier.timeoutCount())
	}
	if notifier.panicCount() != 1 {
		t.Errorf("expected 1 panic call, got %d", notifier.panicCount())
	}
}

// TestManager_NotifierForwarding_NilNotifier 验证未设置 notifier 时不 panic。
func TestManager_NotifierForwarding_NilNotifier(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	t.Cleanup(func() { m.Stop() })

	// 未调用 SetNotifier，m.notifier 为 nil
	// 调用转发方法不应 panic
	m.InferenceTimeout("scenario-1", "msg", nil)
	m.InferenceWorkerPanic("scenario-2", "msg", nil)
}

// contains 是一个简单的字符串包含检查（避免引入 strings 包只为单个断言）。
func contains(s, substr string) bool {
	if len(substr) == 0 {
		return true
	}
	for i := 0; i+len(substr) <= len(s); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
