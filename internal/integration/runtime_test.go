package integration

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/store/model"
	"github.com/DavidSche/raven-go/pkg/events"
)

// ==================== Mock Driver ====================

type mockDriver struct {
	typeStr   string
	startErr  error
	stopErr   error
	started   bool
	stopCount int
	mu        sync.Mutex
}

func (d *mockDriver) Type() string { return d.typeStr }

func (d *mockDriver) Start() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.startErr != nil {
		return d.startErr
	}
	d.started = true
	return nil
}

func (d *mockDriver) Stop() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.stopCount++
	d.started = false
	return d.stopErr
}

func (d *mockDriver) isStarted() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.started
}

// mockDriverWithHealth 同时实现 Driver 和 HealthChecker
type mockDriverWithHealth struct {
	mockDriver
	healthErr error
	healthMux sync.Mutex
	healthCnt int
	healthCh  chan struct{} // 每次健康检查发送信号（显式同步，替代固定 sleep）
}

func newMockDriverWithHealth(healthErr error) *mockDriverWithHealth {
	return &mockDriverWithHealth{
		healthErr: healthErr,
		healthCh:  make(chan struct{}, 64),
	}
}

func (d *mockDriverWithHealth) Health() error {
	d.healthMux.Lock()
	d.healthCnt++
	d.healthMux.Unlock()
	select {
	case d.healthCh <- struct{}{}:
	default:
	}
	return d.healthErr
}

// waitHealth 显式等待第 n 次健康检查完成。
func (d *mockDriverWithHealth) waitHealth(n int, timeout time.Duration) bool {
	for i := 0; i < n; i++ {
		select {
		case <-d.healthCh:
		case <-time.After(timeout):
			return false
		}
	}
	return true
}

// mockDriverWithPublish 同时实现 Driver 和 EventPublisher
type mockDriverWithPublish struct {
	mockDriver
	publishErr   error
	publishedMux sync.Mutex
	published    []publishedEvent
	publishCh    chan struct{} // 每次发布发送信号（显式同步，替代固定 sleep）
}

type publishedEvent struct {
	eventType string
	data      map[string]any
}

func newMockDriverWithPublish() *mockDriverWithPublish {
	return &mockDriverWithPublish{
		publishCh: make(chan struct{}, 64),
	}
}

func (d *mockDriverWithPublish) Publish(ctx context.Context, eventType string, data map[string]any) error {
	d.publishedMux.Lock()
	d.published = append(d.published, publishedEvent{eventType: eventType, data: data})
	d.publishedMux.Unlock()
	select {
	case d.publishCh <- struct{}{}:
	default:
	}
	return d.publishErr
}

// waitPublish 显式等待第 n 个事件发布完成。
func (d *mockDriverWithPublish) waitPublish(n int, timeout time.Duration) bool {
	for i := 0; i < n; i++ {
		select {
		case <-d.publishCh:
		case <-time.After(timeout):
			return false
		}
	}
	return true
}

func (d *mockDriverWithPublish) getPublished() []publishedEvent {
	d.publishedMux.Lock()
	defer d.publishedMux.Unlock()
	result := make([]publishedEvent, len(d.published))
	copy(result, d.published)
	return result
}

// ==================== Mock EventSource ====================

type mockEventSource struct {
	mu       sync.Mutex
	subs     map[uint64]events.EventHandler
	filters  map[uint64]events.EventFilter
	nextID   uint64
	subCount int
}

func newMockEventSource() *mockEventSource {
	return &mockEventSource{
		subs:    make(map[uint64]events.EventHandler),
		filters: make(map[uint64]events.EventFilter),
	}
}

func (m *mockEventSource) SubscribeWithFilter(handler events.EventHandler, filter events.EventFilter) uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextID++
	id := m.nextID
	m.subs[id] = handler
	m.filters[id] = filter
	m.subCount++
	return id
}

func (m *mockEventSource) Unsubscribe(id uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.subs, id)
	delete(m.filters, id)
}

// ==================== 辅助函数 ====================

func newTestIntegration(id string) *model.Integration {
	return &model.Integration{
		ID:     id,
		Name:   "test-integration",
		Type:   "mock",
		Status: "inactive",
		Config: map[string]any{},
	}
}

// ==================== NewRuntime 测试 ====================

func TestNewRuntime(t *testing.T) {
	integration := newTestIntegration("int-1")
	driver := &mockDriver{typeStr: "mock"}

	rt := NewRuntime(integration, driver, nil)

	if rt == nil {
		t.Fatal("NewRuntime returned nil")
	}
	if rt.Status() != RuntimeStopped {
		t.Errorf("initial Status = %q, want %q", rt.Status(), RuntimeStopped)
	}
	if rt.Integration() != integration {
		t.Error("Integration() returned wrong integration")
	}
	if rt.Driver() != driver {
		t.Error("Driver() returned wrong driver")
	}
}

// ==================== Status 测试 ====================

func TestRuntime_Status(t *testing.T) {
	integration := newTestIntegration("int-1")
	driver := &mockDriver{typeStr: "mock"}
	rt := NewRuntime(integration, driver, nil)

	if rt.Status() != RuntimeStopped {
		t.Errorf("initial Status = %q, want %q", rt.Status(), RuntimeStopped)
	}

	rt.setStatus(RuntimeStarting)
	if rt.Status() != RuntimeStarting {
		t.Errorf("Status after setStatus = %q, want %q", rt.Status(), RuntimeStarting)
	}

	rt.setStatus(RuntimeActive)
	if rt.Status() != RuntimeActive {
		t.Errorf("Status after setStatus = %q, want %q", rt.Status(), RuntimeActive)
	}

	rt.setStatus(RuntimeError)
	if rt.Status() != RuntimeError {
		t.Errorf("Status after setStatus = %q, want %q", rt.Status(), RuntimeError)
	}
}

// ==================== Integration / Driver 查询测试 ====================

func TestRuntime_Integration(t *testing.T) {
	integration := newTestIntegration("int-1")
	integration.Name = "my-integration"
	rt := NewRuntime(integration, &mockDriver{typeStr: "mock"}, nil)

	got := rt.Integration()
	if got.ID != "int-1" {
		t.Errorf("Integration ID = %q, want %q", got.ID, "int-1")
	}
	if got.Name != "my-integration" {
		t.Errorf("Integration Name = %q, want %q", got.Name, "my-integration")
	}
}

func TestRuntime_Driver(t *testing.T) {
	driver := &mockDriver{typeStr: "mock-driver"}
	rt := NewRuntime(newTestIntegration("int-1"), driver, nil)

	if rt.Driver() != driver {
		t.Error("Driver() returned wrong driver")
	}
}

// ==================== Metrics 测试 ====================

func TestRuntime_Metrics_Initial(t *testing.T) {
	rt := NewRuntime(newTestIntegration("int-1"), &mockDriver{typeStr: "mock"}, nil)

	m := rt.Metrics()

	if m.EventsProcessed != 0 {
		t.Errorf("EventsProcessed = %d, want 0", m.EventsProcessed)
	}
	if m.EventsDropped != 0 {
		t.Errorf("EventsDropped = %d, want 0", m.EventsDropped)
	}
	if m.EventsPublished != 0 {
		t.Errorf("EventsPublished = %d, want 0", m.EventsPublished)
	}
	if m.PredictCount != 0 {
		t.Errorf("PredictCount = %d, want 0", m.PredictCount)
	}
	if m.ReconnectCount != 0 {
		t.Errorf("ReconnectCount = %d, want 0", m.ReconnectCount)
	}
}

// ==================== RecordPredict 测试 ====================

func TestRuntime_RecordPredict(t *testing.T) {
	rt := NewRuntime(newTestIntegration("int-1"), &mockDriver{typeStr: "mock"}, nil)

	rt.RecordPredict(10*time.Millisecond, nil)
	rt.RecordPredict(30*time.Millisecond, nil)
	rt.RecordPredict(20*time.Millisecond, nil)

	m := rt.Metrics()
	if m.PredictCount != 3 {
		t.Errorf("PredictCount = %d, want 3", m.PredictCount)
	}
	if m.PredictTotalTime != 60*time.Millisecond {
		t.Errorf("PredictTotalTime = %v, want %v", m.PredictTotalTime, 60*time.Millisecond)
	}
	if m.PredictMaxTime != 30*time.Millisecond {
		t.Errorf("PredictMaxTime = %v, want %v", m.PredictMaxTime, 30*time.Millisecond)
	}
	if m.PredictAvgTime != 20*time.Millisecond {
		t.Errorf("PredictAvgTime = %v, want %v", m.PredictAvgTime, 20*time.Millisecond)
	}
	if m.PredictErrors != 0 {
		t.Errorf("PredictErrors = %d, want 0", m.PredictErrors)
	}
}

func TestRuntime_RecordPredict_WithError(t *testing.T) {
	rt := NewRuntime(newTestIntegration("int-1"), &mockDriver{typeStr: "mock"}, nil)

	rt.RecordPredict(5*time.Millisecond, errors.New("predict failed"))

	m := rt.Metrics()
	if m.PredictCount != 1 {
		t.Errorf("PredictCount = %d, want 1", m.PredictCount)
	}
	if m.PredictErrors != 1 {
		t.Errorf("PredictErrors = %d, want 1", m.PredictErrors)
	}
	if m.LastError != "predict failed" {
		t.Errorf("LastError = %q, want %q", m.LastError, "predict failed")
	}
	if m.LastErrorAt.IsZero() {
		t.Error("LastErrorAt should be set on error")
	}
}

// ==================== SetReconnectCount 测试 ====================

func TestRuntime_SetReconnectCount(t *testing.T) {
	rt := NewRuntime(newTestIntegration("int-1"), &mockDriver{typeStr: "mock"}, nil)

	rt.SetReconnectCount(5)
	if m := rt.Metrics(); m.ReconnectCount != 5 {
		t.Errorf("ReconnectCount = %d, want 5", m.ReconnectCount)
	}

	rt.SetReconnectCount(10)
	if m := rt.Metrics(); m.ReconnectCount != 10 {
		t.Errorf("ReconnectCount = %d, want 10", m.ReconnectCount)
	}
}

// ==================== HealthCheck 测试 ====================

func TestRuntime_HealthCheck_NoHealthChecker(t *testing.T) {
	// mockDriver 不实现 HealthChecker
	rt := NewRuntime(newTestIntegration("int-1"), &mockDriver{typeStr: "mock"}, nil)

	// 不实现 HealthChecker 时应返回 nil
	if err := rt.HealthCheck(); err != nil {
		t.Errorf("HealthCheck on non-HealthChecker driver should return nil, got %v", err)
	}

	m := rt.Metrics()
	if m.HealthCheckCount != 0 {
		t.Errorf("HealthCheckCount = %d, want 0 (no checker means no count)", m.HealthCheckCount)
	}
}

func TestRuntime_HealthCheck_Healthy(t *testing.T) {
	driver := &mockDriverWithHealth{healthErr: nil}
	rt := NewRuntime(newTestIntegration("int-1"), driver, nil)

	if err := rt.HealthCheck(); err != nil {
		t.Errorf("HealthCheck returned error: %v", err)
	}

	m := rt.Metrics()
	if m.HealthCheckCount != 1 {
		t.Errorf("HealthCheckCount = %d, want 1", m.HealthCheckCount)
	}
	if m.HealthFailCount != 0 {
		t.Errorf("HealthFailCount = %d, want 0", m.HealthFailCount)
	}
	if m.LastHealthCheckAt.IsZero() {
		t.Error("LastHealthCheckAt should be set")
	}
}

func TestRuntime_HealthCheck_Unhealthy(t *testing.T) {
	driver := &mockDriverWithHealth{healthErr: errors.New("connection lost")}
	rt := NewRuntime(newTestIntegration("int-1"), driver, nil)

	if err := rt.HealthCheck(); err == nil {
		t.Error("HealthCheck should return error when health fails")
	}

	m := rt.Metrics()
	if m.HealthCheckCount != 1 {
		t.Errorf("HealthCheckCount = %d, want 1", m.HealthCheckCount)
	}
	if m.HealthFailCount != 1 {
		t.Errorf("HealthFailCount = %d, want 1", m.HealthFailCount)
	}
}

// ==================== Start / Stop 测试 ====================

func TestRuntime_StartStop(t *testing.T) {
	driver := &mockDriver{typeStr: "mock"}
	rt := NewRuntime(newTestIntegration("int-1"), driver, nil)

	if err := rt.Start(); err != nil {
		t.Fatalf("Start returned error: %v", err)
	}

	if rt.Status() != RuntimeActive {
		t.Errorf("Status after Start = %q, want %q", rt.Status(), RuntimeActive)
	}
	if !driver.isStarted() {
		t.Error("driver should be started")
	}
	if m := rt.Metrics(); m.StartedAt.IsZero() {
		t.Error("StartedAt should be set after Start")
	}

	if err := rt.Stop(); err != nil {
		t.Fatalf("Stop returned error: %v", err)
	}

	if rt.Status() != RuntimeStopped {
		t.Errorf("Status after Stop = %q, want %q", rt.Status(), RuntimeStopped)
	}
	if driver.isStarted() {
		t.Error("driver should be stopped")
	}
}

func TestRuntime_Start_DriverError(t *testing.T) {
	driver := &mockDriver{
		typeStr:  "mock",
		startErr: errors.New("driver start failed"),
	}
	rt := NewRuntime(newTestIntegration("int-1"), driver, nil)

	if err := rt.Start(); err == nil {
		t.Error("Start should return error when driver.Start fails")
	}

	if rt.Status() != RuntimeError {
		t.Errorf("Status after Start failure = %q, want %q", rt.Status(), RuntimeError)
	}
}

func TestRuntime_Stop_DriverError(t *testing.T) {
	driver := &mockDriver{
		typeStr: "mock",
		stopErr: errors.New("driver stop failed"),
	}
	rt := NewRuntime(newTestIntegration("int-1"), driver, nil)

	if err := rt.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}

	if err := rt.Stop(); err == nil {
		t.Error("Stop should return error when driver.Stop fails")
	}

	// 即使 driver.Stop 失败，状态仍应变为 Stopped
	if rt.Status() != RuntimeStopped {
		t.Errorf("Status after Stop = %q, want %q", rt.Status(), RuntimeStopped)
	}
}

func TestRuntime_StartStop_WithHealthChecker(t *testing.T) {
	driver := newMockDriverWithHealth(nil)
	rt := NewRuntime(newTestIntegration("int-1"), driver, nil)

	// Config 中可以设置健康检查间隔
	rt.integration.Config = map[string]any{
		"health_check_interval": "50ms",
	}

	if err := rt.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}

	// 显式等待健康检查执行（信号同步，替代固定 sleep；5s 兜底防挂起）
	if !driver.waitHealth(1, 5*time.Second) {
		t.Fatal("health check did not run within 5s")
	}

	driver.healthMux.Lock()
	cnt := driver.healthCnt
	driver.healthMux.Unlock()
	if cnt == 0 {
		t.Error("expected health checks to be performed")
	}

	if err := rt.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
}

func TestRuntime_StartStop_WithEventPublisher(t *testing.T) {
	driver := newMockDriverWithPublish()
	integration := newTestIntegration("int-1")
	// 注意：subscribeEvents 在 SetEventSource 内部被调用时，会检查
	// integration.Subscriptions 是否为空，若为空则直接返回不订阅。
	// 因此必须在 SetEventSource 之前配置好订阅。
	integration.Subscriptions = []model.EventSubscription{
		{ScenarioID: "sc1", EventTypes: nil}, // nil 表示接受所有类型
	}
	integration.Config = map[string]any{
		"event_queue_size": float64(16),
		"event_workers":    float64(2),
	}
	rt := NewRuntime(integration, driver, nil)

	if err := rt.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}

	// 设置事件源以接收事件（此时 integration.Subscriptions 已配置好，
	// subscribeEvents 会真正创建订阅）
	src := newMockEventSource()
	rt.SetEventSource(src)

	// 通过 mockEventSource 的订阅回调注入一个事件
	src.mu.Lock()
	subs := make([]events.EventHandler, 0, len(src.subs))
	for _, h := range src.subs {
		subs = append(subs, h)
	}
	src.mu.Unlock()

	if len(subs) == 0 {
		t.Fatal("expected at least one subscription")
	}

	// 注入事件
	testEvent := &events.Event{
		Type:       events.EventIntrusion,
		ChannelID:  "ch1",
		ScenarioID: "sc1",
		Timestamp:  time.Now(),
	}
	for _, h := range subs {
		h(testEvent)
	}

	// 显式等待事件被 worker 处理并发布（信号同步，替代固定 sleep）
	if !driver.waitPublish(1, 5*time.Second) {
		t.Fatal("event was not published within 5s")
	}

	published := driver.getPublished()
	if len(published) == 0 {
		t.Error("expected events to be published")
	}

	if err := rt.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
}

// TestRuntime_StopConcurrentEnqueue 并发回归（规范 §17）：Stop 的 close/nil 写
// vs eventWorker 快照读 / enqueueEvent 判空发送——全部经 eventMu 互斥，
// -race 下不允许报 eventQueue 字段竞争。
// 场景：多轮 Start/Stop 循环，每轮在 worker 消费期间并发注入事件（确定性
// 重建「Stop∥worker 读取」竞争窗口，即 -race 首次逮到的失败形态）。
func TestRuntime_StopConcurrentEnqueue(t *testing.T) {
	driver := newMockDriverWithPublish()
	integration := newTestIntegration("int-race")
	integration.Subscriptions = []model.EventSubscription{
		{ScenarioID: "sc1", EventTypes: nil},
	}
	integration.Config = map[string]any{
		"event_queue_size": float64(16),
		"event_workers":    float64(2),
	}
	src := newMockEventSource()

	rt := NewRuntime(integration, driver, nil)
	_ = rt.Start()
	rt.SetEventSource(src)

	// 采集订阅回调（SetEventSource 后订阅已建；回调内部经 runtime 的
	// enqueueEvent → eventMu，与 Stop 的 close/nil 写互斥）
	src.mu.Lock()
	handlers := make([]events.EventHandler, 0, len(src.subs))
	for _, h := range src.subs {
		handlers = append(handlers, h)
	}
	src.mu.Unlock()
	if len(handlers) == 0 {
		t.Fatal("expected at least one subscription handler")
	}
	inject := func() {
		ev := &events.Event{
			Type:       events.EventIntrusion,
			ChannelID:  "ch-race",
			ScenarioID: "sc1",
			Timestamp:  time.Now(),
		}
		for _, h := range handlers {
			h(ev)
		}
	}

	const rounds = 20
	for i := 0; i < rounds; i++ {
		if i > 0 {
			// 重建 worker 与队列（上一轮 Stop 已完全回收：workerWg.Wait 后才返回）
			if err := rt.Start(); err != nil {
				t.Fatalf("round %d Start: %v", i, err)
			}
		}
		var wg sync.WaitGroup
		// 注入方：worker 消费期间持续灌事件
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				inject()
			}
		}()
		// Stop 方：与注入并发（close/nil 写 vs worker 读取/enqueue 发送）
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = rt.Stop()
		}()
		wg.Wait()
	}

	// Metrics 读路径同样消费 eventQueue 字段，跑一遍确认无竞争
	_ = rt.Metrics()
}

// ==================== buildEventFilter 测试 ====================

func TestRuntime_BuildEventFilter(t *testing.T) {
	integration := newTestIntegration("int-1")
	integration.Subscriptions = []model.EventSubscription{
		{ScenarioID: "sc1", EventTypes: []string{"intrusion", "dwell"}},
		{ScenarioID: "sc2", EventTypes: nil}, // nil 表示接受所有类型
	}

	rt := NewRuntime(integration, &mockDriver{typeStr: "mock"}, nil)
	filter := rt.buildEventFilter()

	tests := []struct {
		name       string
		eventType  events.EventType
		scenarioID string
		want       bool
	}{
		{"sc1 matched type", events.EventIntrusion, "sc1", true},
		{"sc1 matched type 2", events.EventDwell, "sc1", true},
		{"sc1 unmatched type", events.EventLoitering, "sc1", false},
		{"sc2 any type (nil filter)", events.EventIntrusion, "sc2", true},
		{"sc2 any type 2", events.EventCustom, "sc2", true},
		{"unknown scenario", events.EventIntrusion, "sc3", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			evt := &events.Event{
				Type:       tt.eventType,
				ScenarioID: tt.scenarioID,
			}
			if got := filter(evt); got != tt.want {
				t.Errorf("filter(%+v) = %v, want %v", tt, got, tt.want)
			}
		})
	}
}

func TestRuntime_BuildEventFilter_EmptySubscriptions(t *testing.T) {
	integration := newTestIntegration("int-1")
	// 没有订阅

	rt := NewRuntime(integration, &mockDriver{typeStr: "mock"}, nil)
	filter := rt.buildEventFilter()

	evt := &events.Event{Type: events.EventIntrusion, ScenarioID: "sc1"}
	if filter(evt) {
		t.Error("filter should return false for all events when no subscriptions")
	}
}

// ==================== SetEventSource / RefreshSubscriptions 测试 ====================

func TestRuntime_SetEventSource_NoSubscriptions(t *testing.T) {
	integration := newTestIntegration("int-1")
	// 没有订阅配置
	rt := NewRuntime(integration, &mockDriver{typeStr: "mock"}, nil)

	src := newMockEventSource()
	rt.SetEventSource(src)

	// 没有订阅时不应创建订阅
	src.mu.Lock()
	subCount := len(src.subs)
	src.mu.Unlock()
	if subCount != 0 {
		t.Errorf("subscription count = %d, want 0 (no subscriptions configured)", subCount)
	}
}

func TestRuntime_SetEventSource_WithSubscriptions(t *testing.T) {
	integration := newTestIntegration("int-1")
	integration.Subscriptions = []model.EventSubscription{
		{ScenarioID: "sc1", EventTypes: []string{"intrusion"}},
	}
	rt := NewRuntime(integration, &mockDriver{typeStr: "mock"}, nil)

	src := newMockEventSource()
	rt.SetEventSource(src)

	src.mu.Lock()
	subCount := len(src.subs)
	src.mu.Unlock()
	if subCount != 1 {
		t.Errorf("subscription count = %d, want 1", subCount)
	}
}

func TestRuntime_RefreshSubscriptions(t *testing.T) {
	integration := newTestIntegration("int-1")
	integration.Subscriptions = []model.EventSubscription{
		{ScenarioID: "sc1", EventTypes: []string{"intrusion"}},
	}
	rt := NewRuntime(integration, &mockDriver{typeStr: "mock"}, nil)

	src := newMockEventSource()
	rt.SetEventSource(src)

	src.mu.Lock()
	firstSubCount := len(src.subs)
	src.mu.Unlock()
	if firstSubCount != 1 {
		t.Fatalf("first subscription count = %d, want 1", firstSubCount)
	}

	// 更新订阅配置
	newIntegration := newTestIntegration("int-1")
	newIntegration.Subscriptions = []model.EventSubscription{
		{ScenarioID: "sc1", EventTypes: []string{"intrusion"}},
		{ScenarioID: "sc2", EventTypes: nil},
	}
	rt.RefreshSubscriptions(newIntegration)

	// 验证旧订阅被取消，新订阅被创建
	src.mu.Lock()
	finalSubCount := len(src.subs)
	src.mu.Unlock()
	if finalSubCount != 1 {
		t.Errorf("subscription count after refresh = %d, want 1 (old unsubscribed, new subscribed)", finalSubCount)
	}

	// 验证 integration 被更新
	got := rt.Integration()
	if len(got.Subscriptions) != 2 {
		t.Errorf("integration subscriptions count = %d, want 2", len(got.Subscriptions))
	}
}
