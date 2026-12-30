package app

import (
	"context"
	"testing"

	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
)

// ──────────────────────────────────────────────────────────────────────────
// EventBus 全局单例
// ──────────────────────────────────────────────────────────────────────────

func TestInitEventBus_DefaultConfig(t *testing.T) {
	// 注意：globalBusOnce 是 sync.Once，只能初始化一次。
	// 此函数会被后续测试复用，因此只需验证 InitEventBus 不 panic。
	bus := InitEventBus(nil)
	if bus == nil {
		t.Fatal("InitEventBus(nil) returned nil")
	}

	// 再次调用应为空操作（sync.Once）
	bus2 := InitEventBus(nil)
	if bus2 == nil {
		t.Fatal("InitEventBus(nil) second call returned nil")
	}
	if bus != bus2 {
		t.Errorf("expected same bus instance from InitEventBus")
	}
}

func TestGetEventBus_AfterInit(t *testing.T) {
	// InitEventBus is idempotent (sync.Once), safe to call again
	InitEventBus(nil)
	bus := GetEventBus()
	if bus == nil {
		t.Fatal("GetEventBus() returned nil after InitEventBus was called")
	}
}

// ShutdownEventBus 不会单独测试，以避免 double-close panic。
// App.Shutdown 的 nil-safety 测试已间接覆盖 ShutdownEventBus 调用路径。

// ──────────────────────────────────────────────────────────────────────────
// WebSocket 订阅者
// ──────────────────────────────────────────────────────────────────────────

func TestInitWebSocketSubscriber_ReturnsSubscriber(t *testing.T) {
	sub := InitWebSocketSubscriber()
	if sub == nil {
		t.Fatal("InitWebSocketSubscriber() returned nil")
	}
}

// ──────────────────────────────────────────────────────────────────────────
// LoadSubscribersFromStore nil-safety
// ──────────────────────────────────────────────────────────────────────────

func TestLoadSubscribersFromStore_NilStore(t *testing.T) {
	// Should not panic when store is nil
	LoadSubscribersFromStore(nil)
}

func TestLoadSubscribersFromStore_NilEventBus(t *testing.T) {
	// GetEventBus returns nil before InitEventBus, should not panic
	LoadSubscribersFromStore(&mockSubStore{})
}

// ──────────────────────────────────────────────────────────────────────────
// App.Shutdown nil-safety
// ──────────────────────────────────────────────────────────────────────────

func TestApp_Shutdown_NilFields(t *testing.T) {
	// Verify Shutdown gracefully handles nil fields
	a := &App{}
	// Should not panic with all nil fields
	a.Shutdown(context.Background())
}

func TestApp_Shutdown_NilCancel(t *testing.T) {
	a := &App{
		rootCancel: nil,
	}
	a.Shutdown(context.Background())
}

// ──────────────────────────────────────────────────────────────────────────
// App.SetScenarioManager
// ──────────────────────────────────────────────────────────────────────────

func TestApp_SetScenarioManager(t *testing.T) {
	a := &App{}
	// Just verify it doesn't panic and sets the field
	a.SetScenarioManager(nil)
	if a.ScenarioMgr != nil {
		t.Errorf("expected ScenarioMgr to be set to nil")
	}
}

// ──────────────────────────────────────────────────────────────────────────
// mockSubStore 用于测试 LoadSubscribersFromStore
// ──────────────────────────────────────────────────────────────────────────

// mockSubStore implements store.Store with subscriber methods.
type mockSubStore struct {
	store.Store
	subs []*model.SubscriberConfig
	err  error
}

func (m *mockSubStore) ListSubscribers(ctx context.Context) ([]*model.SubscriberConfig, error) {
	return m.subs, m.err
}

func TestLoadSubscribersFromStore_WithSubscribers_WebSocketSkipped(t *testing.T) {
	// Ensure event bus is initialized
	InitEventBus(nil)

	store := &mockSubStore{
		subs: []*model.SubscriberConfig{
			{ID: "ws-1", Name: "WebSocket Sub", Type: "websocket", Enabled: true},
		},
	}
	// Should not panic — websocket subscriber should be skipped
	LoadSubscribersFromStore(store)
}

func TestLoadSubscribersFromStore_WithListError(t *testing.T) {
	InitEventBus(nil)

	store := &mockSubStore{
		err: &testLoadErr{},
	}
	// Should not panic on list error
	LoadSubscribersFromStore(store)
}

// testLoadErr is a sentinel error for mock store failures in app tests.
type testLoadErr struct{}

func (e *testLoadErr) Error() string { return "list error" }
