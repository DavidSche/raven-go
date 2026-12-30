package events

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func waitForLifecycleSignals(t *testing.T, signals <-chan struct{}, want int) {
	t.Helper()
	for i := 0; i < want; i++ {
		select {
		case <-signals:
		case <-time.After(2 * time.Second):
			t.Fatalf("timeout waiting for lifecycle signal %d/%d", i+1, want)
		}
	}
}

// ─── NewWebSocketSubscriber ───────────────────────────

func TestNewWebSocketSubscriber(t *testing.T) {
	t.Run("default config", func(t *testing.T) {
		s := NewWebSocketSubscriber(WebSocketConfig{})
		if s == nil {
			t.Fatal("NewWebSocketSubscriber returned nil")
		}
		if s.cfg.MinPriority != PriorityNormal {
			t.Errorf("expected default MinPriority=PriorityNormal, got %d", s.cfg.MinPriority)
		}
		if s.clientCount() != 0 {
			t.Errorf("expected 0 clients initially, got %d", s.clientCount())
		}
	})

	t.Run("custom min priority", func(t *testing.T) {
		s := NewWebSocketSubscriber(WebSocketConfig{MinPriority: PriorityHigh})
		if s.cfg.MinPriority != PriorityHigh {
			t.Errorf("expected MinPriority=PriorityHigh, got %d", s.cfg.MinPriority)
		}
	})
}

// ─── Register / Unregister ───────────────────────────

func TestWebSocketSubscriber_Register(t *testing.T) {
	mockBus := newMockEventBus()
	s := NewWebSocketSubscriber(WebSocketConfig{})

	s.Register(mockBus)

	if s.subscriptionID == 0 {
		t.Fatal("expected non-zero subscriptionID after Register")
	}
}

func TestWebSocketSubscriber_Unregister(t *testing.T) {
	mockBus := newMockEventBus()
	s := NewWebSocketSubscriber(WebSocketConfig{})

	s.Register(mockBus)
	s.Unregister(mockBus)

	if s.subscriptionID != 0 {
		t.Errorf("expected subscriptionID=0 after Unregister, got %d", s.subscriptionID)
	}
}

func TestWebSocketSubscriber_Unregister_BeforeRegister(t *testing.T) {
	mockBus := newMockEventBus()
	s := NewWebSocketSubscriber(WebSocketConfig{})

	s.Unregister(mockBus) // should not panic
}

func TestWebSocketSubscriber_Register_FiltersByPriority(t *testing.T) {
	mockBus := newMockEventBus()
	s := NewWebSocketSubscriber(WebSocketConfig{MinPriority: PriorityHigh})

	s.Register(mockBus)

	// Access the stored filter directly from mock bus
	mockBus.mu.Lock()
	filter, ok := mockBus.filters[s.subscriptionID]
	mockBus.mu.Unlock()
	if !ok {
		t.Fatal("expected a filter to be stored for the subscription")
	}

	// Test filter directly
	if filter(&Event{Priority: PriorityLow}) {
		t.Error("low priority event should be filtered out")
	}
	if !filter(&Event{Priority: PriorityCritical}) {
		t.Error("critical priority event should pass filter")
	}
	if !filter(&Event{Priority: PriorityHigh}) {
		t.Error("high priority event should pass filter")
	}
}

// ─── Stats ────────────────────────────────────────────

func TestWebSocketSubscriber_Stats(t *testing.T) {
	s := NewWebSocketSubscriber(WebSocketConfig{})
	stats := s.Stats()

	if stats["connected_clients"].(uint64) != 0 {
		t.Errorf("expected 0 connected clients, got %d", stats["connected_clients"])
	}
	if stats["total_connections"].(uint64) != 0 {
		t.Errorf("expected 0 total connections, got %d", stats["total_connections"])
	}
	if stats["published_count"].(uint64) != 0 {
		t.Errorf("expected 0 published, got %d", stats["published_count"])
	}
	if stats["dropped_count"].(uint64) != 0 {
		t.Errorf("expected 0 dropped, got %d", stats["dropped_count"])
	}
}

// ─── broadcast ───────────────────────────────────────

func TestWebSocketSubscriber_Broadcast_NoClients(t *testing.T) {
	s := NewWebSocketSubscriber(WebSocketConfig{})

	// broadcast with no clients should not panic
	s.broadcast(&Event{
		Type:      EventCustom,
		ChannelID: "ch1",
		Timestamp: time.Now(),
	})
}

func TestWebSocketSubscriber_Broadcast_UpdatesStats(t *testing.T) {
	s := NewWebSocketSubscriber(WebSocketConfig{})

	s.broadcast(&Event{
		Type:      EventCustom,
		ChannelID: "ch1",
	})

	stats := s.Stats()
	if stats["published_count"].(uint64) != 1 {
		t.Errorf("expected published_count=1, got %d", stats["published_count"])
	}
}

func TestWebSocketSubscriber_Broadcast_Multiple(t *testing.T) {
	s := NewWebSocketSubscriber(WebSocketConfig{})

	for i := 0; i < 10; i++ {
		s.broadcast(&Event{
			Type:      EventCustom,
			ChannelID: "ch1",
		})
	}

	stats := s.Stats()
	if stats["published_count"].(uint64) != 10 {
		t.Errorf("expected published_count=10, got %d", stats["published_count"])
	}
}

func TestWebSocketSubscriber_Broadcast_Concurrent(t *testing.T) {
	s := NewWebSocketSubscriber(WebSocketConfig{})

	done := make(chan struct{})
	for i := 0; i < 5; i++ {
		go func() {
			for j := 0; j < 20; j++ {
				s.broadcast(&Event{
					Type:      EventCustom,
					ChannelID: "ch1",
				})
			}
			done <- struct{}{}
		}()
	}
	for i := 0; i < 5; i++ {
		<-done
	}

	stats := s.Stats()
	if stats["published_count"].(uint64) != 100 {
		t.Errorf("expected published_count=100, got %d", stats["published_count"])
	}
}

// ─── HandleUpgrade ────────────────────────────────────

func TestWebSocketSubscriber_HandleUpgrade_Success(t *testing.T) {
	s := NewWebSocketSubscriber(WebSocketConfig{})
	connected := make(chan struct{}, 1)
	s.onClientConnected = func(*wsClient) { connected <- struct{}{} }

	// Start test HTTP server with WebSocket upgrade handler
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.HandleUpgrade(w, r)
	}))
	defer server.Close()

	// Connect as WebSocket client
	url := "ws" + server.URL[4:] // http:// → ws://
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("WebSocket dial failed: %v", err)
	}
	defer conn.Close()

	// Wait for client to be registered
	waitForLifecycleSignals(t, connected, 1)

	stats := s.Stats()
	if stats["total_connections"].(uint64) != 1 {
		t.Errorf("expected total_connections=1, got %d", stats["total_connections"])
	}
	if stats["connected_clients"].(uint64) != 1 {
		t.Errorf("expected connected_clients=1, got %d", stats["connected_clients"])
	}
}

func TestWebSocketSubscriber_HandleUpgrade_ClientDisconnect(t *testing.T) {
	s := NewWebSocketSubscriber(WebSocketConfig{})
	connected := make(chan struct{}, 1)
	removed := make(chan struct{}, 1)
	s.onClientConnected = func(*wsClient) { connected <- struct{}{} }
	s.onClientRemoved = func(*wsClient) { removed <- struct{}{} }

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.HandleUpgrade(w, r)
	}))
	defer server.Close()

	url := "ws" + server.URL[4:]
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("WebSocket dial failed: %v", err)
	}

	waitForLifecycleSignals(t, connected, 1)

	// Close the client
	_ = conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
	conn.Close()

	// Client should be removed
	waitForLifecycleSignals(t, removed, 1)
}

func TestWebSocketSubscriber_HandleUpgrade_EventDelivery(t *testing.T) {
	s := NewWebSocketSubscriber(WebSocketConfig{})
	connected := make(chan struct{}, 1)
	s.onClientConnected = func(*wsClient) { connected <- struct{}{} }

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.HandleUpgrade(w, r)
	}))
	defer server.Close()

	url := "ws" + server.URL[4:]
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("WebSocket dial failed: %v", err)
	}
	defer conn.Close()

	waitForLifecycleSignals(t, connected, 1)

	// Send an event via broadcast
	s.broadcast(&Event{
		Type:      EventCustom,
		ChannelID: "ch1",
		Priority:  PriorityNormal,
	})

	// Read the event from WebSocket
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, msg, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("failed to read WebSocket message: %v", err)
	}

	if len(msg) == 0 {
		t.Error("expected non-empty WebSocket message")
	}
}

func TestWebSocketSubscriber_HandleUpgrade_MultipleClients(t *testing.T) {
	s := NewWebSocketSubscriber(WebSocketConfig{})
	connected := make(chan struct{}, 3)
	s.onClientConnected = func(*wsClient) { connected <- struct{}{} }

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.HandleUpgrade(w, r)
	}))
	defer server.Close()

	url := "ws" + server.URL[4:]

	// Connect 3 clients
	conns := make([]*websocket.Conn, 3)
	for i := 0; i < 3; i++ {
		conn, _, err := websocket.DefaultDialer.Dial(url, nil)
		if err != nil {
			t.Fatalf("dial %d failed: %v", i, err)
		}
		defer conn.Close()
		conns[i] = conn
	}

	waitForLifecycleSignals(t, connected, 3)
}

// ─── HandleUpgrade via bus + priority filter ──────────

func TestWebSocketSubscriber_RegisterAndBroadcast(t *testing.T) {
	s := NewWebSocketSubscriber(WebSocketConfig{MinPriority: PriorityNormal})
	connected := make(chan struct{}, 1)
	s.onClientConnected = func(*wsClient) { connected <- struct{}{} }

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.HandleUpgrade(w, r)
	}))
	defer server.Close()

	url := "ws" + server.URL[4:]
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("WebSocket dial failed: %v", err)
	}
	defer conn.Close()

	waitForLifecycleSignals(t, connected, 1)

	// Register with mock bus and send event
	mockBus := newMockEventBus()
	s.Register(mockBus)

	mockBus.Publish(&Event{
		Type:      EventCustom,
		ChannelID: "ch1",
		Priority:  PriorityNormal,
	})

	// Read the event from WebSocket
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, msg, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("failed to read WebSocket message: %v", err)
	}
	if len(msg) == 0 {
		t.Error("expected non-empty message from bus broadcast")
	}
}

// ─── Concurrent access ───────────────────────────────

func TestWebSocketSubscriber_Concurrent(t *testing.T) {
	s := NewWebSocketSubscriber(WebSocketConfig{})

	done := make(chan struct{})

	// Concurrent register/unregister
	go func() {
		for i := 0; i < 10; i++ {
			mockBus := newMockEventBus()
			s.Register(mockBus)
			s.Unregister(mockBus)
		}
		done <- struct{}{}
	}()

	// Concurrent broadcast
	go func() {
		for i := 0; i < 50; i++ {
			s.broadcast(&Event{Type: EventCustom, ChannelID: "ch1"})
		}
		done <- struct{}{}
	}()

	// Concurrent stats
	go func() {
		for i := 0; i < 50; i++ {
			s.Stats()
		}
		done <- struct{}{}
	}()

	for i := 0; i < 3; i++ {
		<-done
	}
	// should not panic or race
}

// ─── Subscriber interface ─────────────────────────────

func TestWebSocketSubscriber_SubscriberInterface(t *testing.T) {
	var sub EventSubscriber = NewWebSocketSubscriber(WebSocketConfig{})
	_ = sub // compile-time interface check
}
