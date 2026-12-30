package notification

import (
	"context"
	"sync"
	"testing"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
	"github.com/DavidSche/raven-go/pkg/events"
)

// ==================== Mock Store ====================
//
// mockNotifStore 嵌入 store.Store 接口（nil），仅覆盖通知相关方法。
// 未覆盖的方法会在调用时 panic，帮助发现意外的依赖。

type mockNotifStore struct {
	store.Store
	mu            sync.Mutex
	notifications []*model.Notification
	cleanupCalls  int
	cleanupMaxAge time.Duration
	createErr     error
	cleanupErr    error
	createCh      chan struct{}
	cleanupCh     chan struct{}
}

func newMockNotifStore() *mockNotifStore {
	return &mockNotifStore{
		createCh:  make(chan struct{}, 256),
		cleanupCh: make(chan struct{}, 256),
	}
}

func (m *mockNotifStore) CreateNotification(ctx context.Context, n *model.Notification) error {
	m.mu.Lock()
	m.notifications = append(m.notifications, n)
	m.mu.Unlock()
	select {
	case m.createCh <- struct{}{}:
	default:
	}
	return m.createErr
}

func (m *mockNotifStore) CleanupOldNotifications(ctx context.Context, maxAge time.Duration) (int, error) {
	m.mu.Lock()
	m.cleanupCalls++
	m.cleanupMaxAge = maxAge
	deleted := len(m.notifications)
	m.notifications = nil
	m.mu.Unlock()
	select {
	case m.cleanupCh <- struct{}{}:
	default:
	}
	return deleted, m.cleanupErr
}

func (m *mockNotifStore) getNotifications() []*model.Notification {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := make([]*model.Notification, len(m.notifications))
	copy(result, m.notifications)
	return result
}

func (m *mockNotifStore) waitForCreate(timeout time.Duration) bool {
	select {
	case <-m.createCh:
		return true
	case <-time.After(timeout):
		return false
	}
}

// waitCleanup 显式等待清理循环执行（信号同步，替代固定 sleep）。
func (m *mockNotifStore) waitCleanup(timeout time.Duration) bool {
	select {
	case <-m.cleanupCh:
		return true
	case <-time.After(timeout):
		return false
	}
}

// ==================== Config 测试 ====================

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.DedupWindowMs != 300000 {
		t.Errorf("DedupWindowMs = %d, want 300000", cfg.DedupWindowMs)
	}
	if cfg.MaxAgeDays != 30 {
		t.Errorf("MaxAgeDays = %d, want 30", cfg.MaxAgeDays)
	}
	if cfg.CleanupIntervalMs != 3600000 {
		t.Errorf("CleanupIntervalMs = %d, want 3600000", cfg.CleanupIntervalMs)
	}
}

// ==================== New 测试 ====================

func TestNew(t *testing.T) {
	log := zap.NewNop().Sugar()
	bus := events.NewEventBus()
	defer bus.Stop()
	st := newMockNotifStore()

	cfg := Config{
		DedupWindowMs:     1000,
		MaxAgeDays:        7,
		CleanupIntervalMs: 60000,
	}

	svc := New(st, bus, log, cfg)

	if svc.store != st {
		t.Error("store not set correctly")
	}
	if svc.bus != bus {
		t.Error("bus not set correctly")
	}
	if svc.dedupTTL != 1*time.Second {
		t.Errorf("dedupTTL = %v, want 1s", svc.dedupTTL)
	}
	if svc.maxAge != 7*24*time.Hour {
		t.Errorf("maxAge = %v, want 7d", svc.maxAge)
	}
	if svc.cleanupInterval != 60*time.Second {
		t.Errorf("cleanupInterval = %v, want 60s", svc.cleanupInterval)
	}
	if svc.notifyQueue == nil {
		t.Error("notifyQueue is nil")
	}
	if svc.workerStop == nil {
		t.Error("workerStop is nil")
	}
}

func TestNew_DefaultValues(t *testing.T) {
	log := zap.NewNop().Sugar()
	bus := events.NewEventBus()
	defer bus.Stop()
	st := newMockNotifStore()

	// 所有配置值为 0 时应使用默认值
	svc := New(st, bus, log, Config{})

	if svc.dedupTTL != 5*time.Minute {
		t.Errorf("default dedupTTL = %v, want 5m", svc.dedupTTL)
	}
	if svc.maxAge != 30*24*time.Hour {
		t.Errorf("default maxAge = %v, want 30d", svc.maxAge)
	}
	if svc.cleanupInterval != time.Hour {
		t.Errorf("default cleanupInterval = %v, want 1h", svc.cleanupInterval)
	}
}

// ==================== checkDedup 测试 ====================

func TestService_CheckDedup(t *testing.T) {
	log := zap.NewNop().Sugar()
	bus := events.NewEventBus()
	defer bus.Stop()
	st := newMockNotifStore()

	svc := New(st, bus, log, Config{DedupWindowMs: 200}) // 200ms TTL
	defer svc.Stop()

	n := &model.Notification{
		Type:      model.NotifTypeChannelDisconnected,
		ChannelID: "ch1",
		Source:    "channel",
	}

	// 第一次调用应返回 true（允许发送）
	if !svc.checkDedup(n) {
		t.Error("first checkDedup should return true")
	}

	// 第二次调用在 TTL 内应返回 false（去重）
	if svc.checkDedup(n) {
		t.Error("second checkDedup within TTL should return false")
	}

	// 确定性模拟 TTL 过期：将缓存条目的 lastSent 回拨到 TTL 之前
	//（真实时间流逝不可靠且慢，直接操纵时间戳等价且瞬时）
	svc.dedupMu.Lock()
	key := "channel_disconnected:ch1:channel"
	if entry, ok := svc.dedupCache[key]; !ok {
		svc.dedupMu.Unlock()
		t.Fatalf("dedup entry for key %q not found", key)
	} else {
		entry.lastSent = time.Now().Add(-svc.dedupTTL - time.Second)
		svc.dedupMu.Unlock()
	}

	// TTL 过期后应返回 true
	if !svc.checkDedup(n) {
		t.Error("checkDedup after TTL expiry should return true")
	}
}

func TestService_CheckDedup_DifferentKeys(t *testing.T) {
	log := zap.NewNop().Sugar()
	bus := events.NewEventBus()
	defer bus.Stop()
	st := newMockNotifStore()

	svc := New(st, bus, log, Config{DedupWindowMs: 60000})
	defer svc.Stop()

	n1 := &model.Notification{
		Type:      model.NotifTypeChannelDisconnected,
		ChannelID: "ch1",
		Source:    "channel",
	}
	n2 := &model.Notification{
		Type:      model.NotifTypeChannelDisconnected,
		ChannelID: "ch2", // 不同的 channel
		Source:    "channel",
	}
	n3 := &model.Notification{
		Type:      model.NotifTypeEncoderRestart, // 不同的 type
		ChannelID: "ch1",
		Source:    "webrtc", // 不同的 source
	}

	// 三个不同 key 的通知都应返回 true
	if !svc.checkDedup(n1) {
		t.Error("first dedup with key1 should return true")
	}
	if !svc.checkDedup(n2) {
		t.Error("first dedup with key2 should return true")
	}
	if !svc.checkDedup(n3) {
		t.Error("first dedup with key3 should return true")
	}

	// 相同 key 的第二次调用应返回 false
	if svc.checkDedup(n1) {
		t.Error("second dedup with key1 should return false")
	}
	if svc.checkDedup(n2) {
		t.Error("second dedup with key2 should return false")
	}
}

func TestService_CheckDedup_SweepExpiredEntries(t *testing.T) {
	log := zap.NewNop().Sugar()
	bus := events.NewEventBus()
	defer bus.Stop()
	st := newMockNotifStore()

	// 使用短 TTL 和短 sweep 间隔
	svc := New(st, bus, log, Config{DedupWindowMs: 100}) // 100ms TTL
	defer svc.Stop()

	n := &model.Notification{
		Type:      model.NotifTypeChannelDisconnected,
		ChannelID: "ch1",
		Source:    "channel",
	}

	// 第一次调用创建条目
	svc.checkDedup(n)

	// 确定性模拟 TTL 过期：将缓存条目的 lastSent 回拨到 TTL 之前
	//（sweep 条件 now.Sub(entry.lastSent) > TTL 随之成立）
	svc.dedupMu.Lock()
	key := "channel_disconnected:ch1:channel"
	entry, ok := svc.dedupCache[key]
	if !ok {
		svc.dedupMu.Unlock()
		t.Fatalf("dedup entry for key %q not found", key)
	}
	entry.lastSent = time.Now().Add(-svc.dedupTTL - time.Second)
	svc.dedupMu.Unlock()

	// 第二次调用应触发 sweep 清理过期条目，并返回 true
	if !svc.checkDedup(n) {
		t.Error("checkDedup after sweep should return true")
	}

	// 验证 sweep 清理了旧条目
	svc.dedupMu.Lock()
	count := len(svc.dedupCache)
	svc.dedupMu.Unlock()
	// sweep 后应该只有 1 个条目（新创建的）
	if count != 1 {
		t.Errorf("dedupCache count after sweep = %d, want 1", count)
	}
}

// ==================== toEvent 测试 ====================

func TestService_ToEvent(t *testing.T) {
	log := zap.NewNop().Sugar()
	bus := events.NewEventBus()
	defer bus.Stop()
	st := newMockNotifStore()
	svc := New(st, bus, log, DefaultConfig())

	n := &model.Notification{
		ID:         "notif-1",
		Type:       model.NotifTypeChannelDisconnected,
		Severity:   model.NotificationSeverityCritical,
		ChannelID:  "ch1",
		ScenarioID: "sc1",
		CreatedAt:  time.Unix(1000, 0),
	}

	evt := svc.toEvent(n)

	if evt.Type != events.EventType("system_notification") {
		t.Errorf("event Type = %q, want %q", evt.Type, "system_notification")
	}
	if evt.ChannelID != "ch1" {
		t.Errorf("event ChannelID = %q, want %q", evt.ChannelID, "ch1")
	}
	if evt.ScenarioID != "sc1" {
		t.Errorf("event ScenarioID = %q, want %q", evt.ScenarioID, "sc1")
	}
	if evt.Priority != events.PriorityCritical {
		t.Errorf("event Priority = %d, want %d", evt.Priority, events.PriorityCritical)
	}
	if evt.Timestamp.Unix() != 1000 {
		t.Errorf("event Timestamp = %v, want unix 1000", evt.Timestamp)
	}
	if evt.Attributes["notification_id"] != "notif-1" {
		t.Errorf("event Attributes notification_id = %v, want %q", evt.Attributes["notification_id"], "notif-1")
	}
}

func TestService_ToEvent_SeverityMapping(t *testing.T) {
	log := zap.NewNop().Sugar()
	bus := events.NewEventBus()
	defer bus.Stop()
	st := newMockNotifStore()
	svc := New(st, bus, log, DefaultConfig())

	tests := []struct {
		severity     string
		wantPriority events.EventPriority
	}{
		{model.NotificationSeverityInfo, events.PriorityLow},
		{model.NotificationSeverityWarning, events.PriorityNormal},
		{model.NotificationSeverityError, events.PriorityHigh},
		{model.NotificationSeverityCritical, events.PriorityCritical},
		{"unknown", events.PriorityNormal}, // 未知严重度默认为 Normal
	}

	for _, tt := range tests {
		n := &model.Notification{
			Severity:  tt.severity,
			CreatedAt: time.Now(),
		}
		evt := svc.toEvent(n)
		if evt.Priority != tt.wantPriority {
			t.Errorf("severity %q -> priority %d, want %d", tt.severity, evt.Priority, tt.wantPriority)
		}
	}
}

// ==================== publish 测试 ====================

func TestService_Publish(t *testing.T) {
	log := zap.NewNop().Sugar()
	bus := events.NewEventBus()
	defer bus.Stop()
	st := newMockNotifStore()
	svc := New(st, bus, log, DefaultConfig())
	defer svc.Stop()

	n := &model.Notification{
		Type:      model.NotifTypeChannelDisconnected,
		ChannelID: "ch1",
		Source:    "channel",
		Title:     "test",
		Message:   "test message",
	}

	err := svc.publish(context.Background(), n)
	if err != nil {
		t.Errorf("publish returned error: %v", err)
	}

	// 验证 ID 被自动生成
	if n.ID == "" {
		t.Error("publish should auto-generate ID")
	}

	// 验证 CreatedAt 被自动设置
	if n.CreatedAt.IsZero() {
		t.Error("publish should auto-set CreatedAt")
	}

	// 验证 Severity 被自动设置
	if n.Severity == "" {
		t.Error("publish should auto-set Severity")
	}

	// 验证通知被持久化
	notifs := st.getNotifications()
	if len(notifs) != 1 {
		t.Fatalf("stored notifications count = %d, want 1", len(notifs))
	}
	if notifs[0].ID != n.ID {
		t.Errorf("stored notification ID = %q, want %q", notifs[0].ID, n.ID)
	}
}

func TestService_Publish_DedupSuppresses(t *testing.T) {
	log := zap.NewNop().Sugar()
	bus := events.NewEventBus()
	defer bus.Stop()
	st := newMockNotifStore()
	svc := New(st, bus, log, Config{DedupWindowMs: 60000})
	defer svc.Stop()

	n := &model.Notification{
		Type:      model.NotifTypeChannelDisconnected,
		ChannelID: "ch1",
		Source:    "channel",
	}

	// 第一次 publish 成功
	if err := svc.publish(context.Background(), n); err != nil {
		t.Fatalf("first publish: %v", err)
	}

	// 第二次 publish 被去重抑制
	n2 := &model.Notification{
		Type:      model.NotifTypeChannelDisconnected,
		ChannelID: "ch1",
		Source:    "channel",
	}
	if err := svc.publish(context.Background(), n2); err != nil {
		t.Fatalf("second publish: %v", err)
	}

	// 只应持久化一条通知
	notifs := st.getNotifications()
	if len(notifs) != 1 {
		t.Errorf("stored notifications count = %d, want 1 (dedup should suppress second)", len(notifs))
	}
}

// ==================== 异步域方法测试 ====================

func TestService_ChannelDisconnected(t *testing.T) {
	log := zap.NewNop().Sugar()
	bus := events.NewEventBus()
	defer bus.Stop()
	st := newMockNotifStore()
	svc := New(st, bus, log, DefaultConfig())
	defer svc.Stop()

	svc.ChannelDisconnected("ch1", "channel disconnected", map[string]any{"reason": "timeout"})

	if !st.waitForCreate(2 * time.Second) {
		t.Fatal("timeout waiting for CreateNotification")
	}

	notifs := st.getNotifications()
	if len(notifs) != 1 {
		t.Fatalf("notifications count = %d, want 1", len(notifs))
	}
	n := notifs[0]
	if n.Type != model.NotifTypeChannelDisconnected {
		t.Errorf("Type = %q, want %q", n.Type, model.NotifTypeChannelDisconnected)
	}
	if n.ChannelID != "ch1" {
		t.Errorf("ChannelID = %q, want %q", n.ChannelID, "ch1")
	}
	if n.Source != "channel" {
		t.Errorf("Source = %q, want %q", n.Source, "channel")
	}
	if n.Title != "通道断线" {
		t.Errorf("Title = %q, want %q", n.Title, "通道断线")
	}
	if n.Severity != model.NotificationSeverityCritical {
		t.Errorf("Severity = %q, want %q", n.Severity, model.NotificationSeverityCritical)
	}
}

func TestService_DomainMethods(t *testing.T) {
	tests := []struct {
		name      string
		call      func(svc *Service)
		wantType  string
		wantTitle string
		wantSrc   string
	}{
		{
			name:      "ChannelReconnecting",
			call:      func(s *Service) { s.ChannelReconnecting("ch1", "msg", nil) },
			wantType:  model.NotifTypeChannelReconnecting,
			wantTitle: "通道重连中",
			wantSrc:   "channel",
		},
		{
			name:      "ChannelRecovered",
			call:      func(s *Service) { s.ChannelRecovered("ch1", "msg", nil) },
			wantType:  model.NotifTypeChannelRecovered,
			wantTitle: "通道恢复",
			wantSrc:   "channel",
		},
		{
			name:      "ChannelDegraded",
			call:      func(s *Service) { s.ChannelDegraded("ch1", "msg", nil) },
			wantType:  model.NotifTypeChannelDegraded,
			wantTitle: "通道降级",
			wantSrc:   "channel",
		},
		{
			name:      "ChannelPermanentError",
			call:      func(s *Service) { s.ChannelPermanentError("ch1", "msg", nil) },
			wantType:  model.NotifTypeChannelPermanentErr,
			wantTitle: "通道永久错误",
			wantSrc:   "channel",
		},
		{
			name:      "InferenceTimeout",
			call:      func(s *Service) { s.InferenceTimeout("sc1", "msg", nil) },
			wantType:  model.NotifTypeInferenceTimeout,
			wantTitle: "推理超时",
			wantSrc:   "inference",
		},
		{
			name:      "InferenceWorkerPanic",
			call:      func(s *Service) { s.InferenceWorkerPanic("sc1", "msg", nil) },
			wantType:  model.NotifTypeInferenceWorkerPanic,
			wantTitle: "推理 Worker 异常",
			wantSrc:   "inference",
		},
		{
			name:      "InferenceEngineError",
			call:      func(s *Service) { s.InferenceEngineError("msg", nil) },
			wantType:  model.NotifTypeInferenceEngineError,
			wantTitle: "推理引擎错误",
			wantSrc:   "inference",
		},
		{
			name:      "EncoderRestart",
			call:      func(s *Service) { s.EncoderRestart("ch1", "msg", nil) },
			wantType:  model.NotifTypeEncoderRestart,
			wantTitle: "编码器重启",
			wantSrc:   "webrtc",
		},
		{
			name:      "EncoderSuspended",
			call:      func(s *Service) { s.EncoderSuspended("ch1", "msg", nil) },
			wantType:  model.NotifTypeEncoderSuspended,
			wantTitle: "编码器挂起",
			wantSrc:   "webrtc",
		},
		{
			name:      "StoreConnectionError",
			call:      func(s *Service) { s.StoreConnectionError("msg", nil) },
			wantType:  model.NotifTypeStoreConnError,
			wantTitle: "存储连接错误",
			wantSrc:   "store",
		},
		{
			name:      "ScenarioStartFailed",
			call:      func(s *Service) { s.ScenarioStartFailed("sc1", "msg", nil) },
			wantType:  model.NotifTypeScenarioStartFailed,
			wantTitle: "场景启动失败",
			wantSrc:   "scenario",
		},
		{
			name:      "ScenarioPipelineError",
			call:      func(s *Service) { s.ScenarioPipelineError("sc1", "msg", nil) },
			wantType:  model.NotifTypeScenarioPipelineErr,
			wantTitle: "场景流水线错误",
			wantSrc:   "scenario",
		},
		{
			name:      "SystemStartup",
			call:      func(s *Service) { s.SystemStartup("msg", nil) },
			wantType:  model.NotifTypeSystemStartup,
			wantTitle: "系统启动",
			wantSrc:   "system",
		},
		{
			name:      "SystemShutdown",
			call:      func(s *Service) { s.SystemShutdown("msg", nil) },
			wantType:  model.NotifTypeSystemShutdown,
			wantTitle: "系统关闭",
			wantSrc:   "system",
		},
		{
			name:      "ConfigChanged",
			call:      func(s *Service) { s.ConfigChanged("msg", nil) },
			wantType:  model.NotifTypeConfigChanged,
			wantTitle: "配置变更",
			wantSrc:   "system",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			log := zap.NewNop().Sugar()
			bus := events.NewEventBus()
			defer bus.Stop()
			st := newMockNotifStore()
			svc := New(st, bus, log, DefaultConfig())
			defer svc.Stop()

			tt.call(svc)

			if !st.waitForCreate(2 * time.Second) {
				t.Fatal("timeout waiting for CreateNotification")
			}

			notifs := st.getNotifications()
			if len(notifs) != 1 {
				t.Fatalf("notifications count = %d, want 1", len(notifs))
			}
			n := notifs[0]
			if n.Type != tt.wantType {
				t.Errorf("Type = %q, want %q", n.Type, tt.wantType)
			}
			if n.Title != tt.wantTitle {
				t.Errorf("Title = %q, want %q", n.Title, tt.wantTitle)
			}
			if n.Source != tt.wantSrc {
				t.Errorf("Source = %q, want %q", n.Source, tt.wantSrc)
			}
		})
	}
}

// ==================== StartCleanup / Stop 测试 ====================

func TestService_StartCleanup_Stop(t *testing.T) {
	log := zap.NewNop().Sugar()
	bus := events.NewEventBus()
	defer bus.Stop()
	st := newMockNotifStore()

	cfg := Config{
		DedupWindowMs:     60000,
		MaxAgeDays:        1,
		CleanupIntervalMs: 100, // 100ms 间隔，快速触发
	}
	svc := New(st, bus, log, cfg)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	svc.StartCleanup(ctx)

	// 显式等待第一次清理执行（信号同步，替代固定 sleep）
	if !st.waitCleanup(5 * time.Second) {
		t.Fatal("cleanup loop did not run within 5s")
	}

	// 验证清理被调用
	st.mu.Lock()
	calls := st.cleanupCalls
	st.mu.Unlock()
	if calls == 0 {
		t.Error("expected cleanup to be called at least once")
	}

	// 验证 maxAge 传递正确
	st.mu.Lock()
	maxAge := st.cleanupMaxAge
	st.mu.Unlock()
	if maxAge != 24*time.Hour {
		t.Errorf("cleanup maxAge = %v, want %v", maxAge, 24*time.Hour)
	}

	// Stop 应终止清理循环
	svc.Stop()
}

func TestService_Stop_Idempotent(t *testing.T) {
	log := zap.NewNop().Sugar()
	bus := events.NewEventBus()
	defer bus.Stop()
	st := newMockNotifStore()
	svc := New(st, bus, log, DefaultConfig())

	// 多次调用 Stop 不应 panic
	svc.Stop()
	svc.Stop()
	svc.Stop()
}
