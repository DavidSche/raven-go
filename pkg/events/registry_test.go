package events

import (
	"testing"
)

func TestGlobalSubscriberRegistry_NotEmpty(t *testing.T) {
	r := GlobalSubscriberRegistry()
	if r == nil {
		t.Fatal("GlobalSubscriberRegistry() returned nil")
	}
	types := r.List()
	// 内置注册了 websocket、webhook、snapshot
	if len(types) < 3 {
		t.Errorf("expected at least 3 built-in subscriber types, got %d", len(types))
	}
}

func TestSubscriberRegistry_Register(t *testing.T) {
	r := &SubscriberRegistry{types: make(map[string]*SubscriberTypeDescriptor)}
	desc := &SubscriberTypeDescriptor{
		Type:     "test_type",
		Label:    "Test Type",
		Category: "test",
		Icon:     "🔧",
	}
	r.Register(desc)

	got, ok := r.Get("test_type")
	if !ok {
		t.Fatal("expected to find registered type")
	}
	if got.Label != "Test Type" {
		t.Errorf("expected Label='Test Type', got %q", got.Label)
	}
	if got.Category != "test" {
		t.Errorf("expected Category='test', got %q", got.Category)
	}
}

func TestSubscriberRegistry_Get_NotFound(t *testing.T) {
	r := &SubscriberRegistry{types: make(map[string]*SubscriberTypeDescriptor)}
	_, ok := r.Get("nonexistent")
	if ok {
		t.Error("expected false for nonexistent type")
	}
}

func TestSubscriberRegistry_List_Empty(t *testing.T) {
	r := &SubscriberRegistry{types: make(map[string]*SubscriberTypeDescriptor)}
	types := r.List()
	if len(types) != 0 {
		t.Errorf("expected empty list, got %d items", len(types))
	}
}

func TestSubscriberRegistry_List_Multiple(t *testing.T) {
	r := &SubscriberRegistry{types: make(map[string]*SubscriberTypeDescriptor)}
	r.Register(&SubscriberTypeDescriptor{Type: "type_a", Label: "A"})
	r.Register(&SubscriberTypeDescriptor{Type: "type_b", Label: "B"})
	r.Register(&SubscriberTypeDescriptor{Type: "type_c", Label: "C"})

	types := r.List()
	if len(types) != 3 {
		t.Errorf("expected 3 types, got %d", len(types))
	}
}

func TestSubscriberRegistry_CreateSubscriber_UnknownType(t *testing.T) {
	r := &SubscriberRegistry{types: make(map[string]*SubscriberTypeDescriptor)}
	_, err := r.CreateSubscriber("unknown", "id1", "name", nil, nil, nil)
	if err == nil {
		t.Fatal("expected error for unknown subscriber type")
	}
}

func TestSubscriberRegistry_CreateSubscriber_NoFactory(t *testing.T) {
	r := &SubscriberRegistry{types: make(map[string]*SubscriberTypeDescriptor)}
	r.Register(&SubscriberTypeDescriptor{
		Type:  "no_factory_type",
		Label: "No Factory",
	})

	_, err := r.CreateSubscriber("no_factory_type", "id1", "name", nil, nil, nil)
	if err == nil {
		t.Fatal("expected error when no factory is registered")
	}
}

func TestSubscriberRegistry_CreateSubscriber_WithFactory(t *testing.T) {
	r := &SubscriberRegistry{types: make(map[string]*SubscriberTypeDescriptor)}
	r.Register(&SubscriberTypeDescriptor{
		Type:  "custom_factory",
		Label: "Custom Factory",
		Factory: func(id, name string, config map[string]any, eventTypes, channels []string) EventSubscriber {
			return &mockSubscriber{id: id}
		},
	})

	sub, err := r.CreateSubscriber("custom_factory", "id1", "name", nil, nil, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sub == nil {
		t.Fatal("expected non-nil subscriber")
	}
}

// ─── 内置订阅器类型检查 ─────────────────────────────────

func TestBuiltin_WebSocketType(t *testing.T) {
	r := GlobalSubscriberRegistry()
	desc, ok := r.Get("websocket")
	if !ok {
		t.Fatal("expected built-in 'websocket' type")
	}
	if desc.Label != "WebSocket 推送" {
		t.Errorf("expected label 'WebSocket 推送', got %q", desc.Label)
	}
	if desc.Category != "realtime" {
		t.Errorf("expected category 'realtime', got %q", desc.Category)
	}
	if desc.Factory == nil {
		t.Error("expected non-nil Factory for websocket")
	}
}

func TestBuiltin_WebhookType(t *testing.T) {
	r := GlobalSubscriberRegistry()
	desc, ok := r.Get("webhook")
	if !ok {
		t.Fatal("expected built-in 'webhook' type")
	}
	if desc.Label != "Webhook 推送" {
		t.Errorf("expected label 'Webhook 推送', got %q", desc.Label)
	}
	if desc.Category != "integration" {
		t.Errorf("expected category 'integration', got %q", desc.Category)
	}
	if desc.Factory == nil {
		t.Error("expected non-nil Factory for webhook")
	}
}

func TestBuiltin_SnapshotType(t *testing.T) {
	r := GlobalSubscriberRegistry()
	desc, ok := r.Get("snapshot")
	if !ok {
		t.Fatal("expected built-in 'snapshot' type")
	}
	if desc.Label != "截图保存" {
		t.Errorf("expected label '截图保存', got %q", desc.Label)
	}
	if desc.Category != "storage" {
		t.Errorf("expected category 'storage', got %q", desc.Category)
	}
	if desc.Factory == nil {
		t.Error("expected non-nil Factory for snapshot")
	}
}

// ─── Mock ─────────────────────────────────────────────

type mockSubscriber struct {
	id string
}

func (m *mockSubscriber) Register(bus EventBus)   {}
func (m *mockSubscriber) Unregister(bus EventBus) {}
