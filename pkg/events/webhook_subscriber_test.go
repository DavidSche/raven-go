package events

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// ─── NewWebhookSubscriber ─────────────────────────────

func TestWebhookBackoff(t *testing.T) {
	tests := []struct {
		attempt int
		want    time.Duration
	}{
		{attempt: 0, want: 1 * time.Second},
		{attempt: 1, want: 2 * time.Second},
		{attempt: 2, want: 3 * time.Second},
	}

	for _, tt := range tests {
		if got := webhookBackoff(tt.attempt); got != tt.want {
			t.Errorf("webhookBackoff(%d) = %v, want %v", tt.attempt, got, tt.want)
		}
	}
}

func TestNewWebhookSubscriber(t *testing.T) {
	t.Run("default config", func(t *testing.T) {
		s := NewWebhookSubscriber(WebhookConfig{
			URL: "http://example.com/hook",
		})
		if s == nil {
			t.Fatal("NewWebhookSubscriber returned nil")
		}
		if s.cfg.Timeout != 5*time.Second {
			t.Errorf("expected default Timeout=5s, got %v", s.cfg.Timeout)
		}
		if s.cfg.RetryCount != 3 {
			t.Errorf("expected default RetryCount=3, got %d", s.cfg.RetryCount)
		}
		if s.cfg.URL != "http://example.com/hook" {
			t.Errorf("expected URL=http://example.com/hook, got %q", s.cfg.URL)
		}
	})

	t.Run("custom config", func(t *testing.T) {
		s := NewWebhookSubscriber(WebhookConfig{
			URL:        "http://example.com/custom",
			Method:     "PUT",
			Secret:     "my-secret",
			Timeout:    10 * time.Second,
			RetryCount: 5,
		})
		if s.cfg.Timeout != 10*time.Second {
			t.Errorf("expected Timeout=10s, got %v", s.cfg.Timeout)
		}
		if s.cfg.RetryCount != 5 {
			t.Errorf("expected RetryCount=5, got %d", s.cfg.RetryCount)
		}
		if s.cfg.Method != "PUT" {
			t.Errorf("expected Method=PUT, got %q", s.cfg.Method)
		}
		if s.cfg.Secret != "my-secret" {
			t.Errorf("expected Secret=my-secret, got %q", s.cfg.Secret)
		}
	})

	t.Run("zero timeout defaults to 5s", func(t *testing.T) {
		s := NewWebhookSubscriber(WebhookConfig{
			URL:     "http://example.com/hook",
			Timeout: 0,
		})
		if s.cfg.Timeout != 5*time.Second {
			t.Errorf("expected Timeout=5s (default), got %v", s.cfg.Timeout)
		}
	})

	t.Run("zero retry defaults to 3", func(t *testing.T) {
		s := NewWebhookSubscriber(WebhookConfig{
			URL:        "http://example.com/hook",
			RetryCount: 0,
		})
		if s.cfg.RetryCount != 3 {
			t.Errorf("expected RetryCount=3 (default), got %d", s.cfg.RetryCount)
		}
	})
}

// ─── Register / Unregister ────────────────────────────

func TestWebhookSubscriber_Register(t *testing.T) {
	mockBus := newMockEventBus()
	s := NewWebhookSubscriber(WebhookConfig{
		URL: "http://example.com/hook",
	})

	s.Register(mockBus)

	if s.subscriptionID == 0 {
		t.Fatal("expected non-zero subscriptionID after Register")
	}
}

func TestWebhookSubscriber_Register_WithFilter(t *testing.T) {
	mockBus := newMockEventBus()
	s := NewWebhookSubscriber(WebhookConfig{
		URL:         "http://example.com/hook",
		MinPriority: PriorityNormal,
	})

	s.Register(mockBus)

	// Access the stored filter directly from mock bus
	mockBus.mu.Lock()
	filter, ok := mockBus.filters[s.subscriptionID]
	mockBus.mu.Unlock()
	if !ok {
		t.Fatal("expected a filter to be stored for the subscription")
	}

	// Verify filter passes normal and higher priority events
	if !filter(&Event{Priority: PriorityNormal}) {
		t.Error("PriorityNormal events should pass the filter")
	}
	if !filter(&Event{Priority: PriorityHigh}) {
		t.Error("PriorityHigh events should pass the filter")
	}
	if filter(&Event{Priority: PriorityLow}) {
		t.Error("PriorityLow events should be filtered out")
	}
}

func TestWebhookSubscriber_Unregister(t *testing.T) {
	mockBus := newMockEventBus()
	s := NewWebhookSubscriber(WebhookConfig{
		URL: "http://example.com/hook",
	})

	s.Register(mockBus)
	s.Unregister(mockBus)

	if s.subscriptionID != 0 {
		t.Errorf("expected subscriptionID=0 after Unregister, got %d", s.subscriptionID)
	}
}

func TestWebhookSubscriber_Unregister_BeforeRegister(t *testing.T) {
	mockBus := newMockEventBus()
	s := NewWebhookSubscriber(WebhookConfig{
		URL: "http://example.com/hook",
	})

	s.Unregister(mockBus) // should not panic
}

// ─── Handle ───────────────────────────────────────────

func TestWebhookSubscriber_Handle_SuccessfulDelivery(t *testing.T) {
	var receivedEvent Event
	var gotHeaders http.Header

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeaders = r.Header
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &receivedEvent)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	s := NewWebhookSubscriber(WebhookConfig{
		URL:    server.URL,
		Method: "POST",
	})

	event := &Event{
		Type:      EventIntrusion,
		ChannelID: "ch1",
		Timestamp: time.Now(),
		Priority:  PriorityHigh,
	}

	s.Handle(event)

	if receivedEvent.Type != EventIntrusion {
		t.Errorf("expected event type Intrusion, got %s", receivedEvent.Type)
	}
	if receivedEvent.ChannelID != "ch1" {
		t.Errorf("expected ChannelID=ch1, got %s", receivedEvent.ChannelID)
	}
	if gotHeaders.Get("Content-Type") != "application/json" {
		t.Errorf("expected Content-Type=application/json, got %q", gotHeaders.Get("Content-Type"))
	}
	if gotHeaders.Get("X-Event-Type") != string(EventIntrusion) {
		t.Errorf("expected X-Event-Type=intrusion, got %q", gotHeaders.Get("X-Event-Type"))
	}
}

func TestWebhookSubscriber_Handle_CustomMethod(t *testing.T) {
	var gotMethod string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	s := NewWebhookSubscriber(WebhookConfig{
		URL:    server.URL,
		Method: "PUT",
	})

	s.Handle(&Event{
		Type:       EventCustom,
		ChannelID:  "ch1",
		Timestamp:  time.Now(),
		Attributes: map[string]any{},
	})

	if gotMethod != "PUT" {
		t.Errorf("expected Method=PUT, got %q", gotMethod)
	}
}

func TestWebhookSubscriber_Handle_Signature(t *testing.T) {
	var (
		gotPayload []byte
		gotSig     string
	)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSig = r.Header.Get("X-Signature-256")
		gotPayload, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	secret := "test-secret"
	s := NewWebhookSubscriber(WebhookConfig{
		URL:    server.URL,
		Secret: secret,
	})

	event := &Event{
		Type:      EventCustom,
		ChannelID: "ch1",
		Timestamp: time.Now(),
	}
	s.Handle(event)

	// Verify signature
	expectedMAC := hmac.New(sha256.New, []byte(secret))
	expectedMAC.Write(gotPayload)
	expectedSig := "sha256=" + hex.EncodeToString(expectedMAC.Sum(nil))
	if gotSig != expectedSig {
		t.Errorf("expected signature %q, got %q", expectedSig, gotSig)
	}
}

func TestWebhookSubscriber_Handle_RetryOnFailure(t *testing.T) {
	var attemptCount int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&attemptCount, 1)
		w.WriteHeader(http.StatusServiceUnavailable) // 503
	}))
	defer server.Close()

	s := NewWebhookSubscriber(WebhookConfig{
		URL:        server.URL,
		RetryCount: 3,
	})
	s.backoffDelay = func(int) time.Duration { return 0 }

	s.Handle(&Event{
		Type:      EventCustom,
		ChannelID: "ch1",
		Timestamp: time.Now(),
	})

	total := atomic.LoadInt32(&attemptCount)
	if total != 3 {
		t.Errorf("expected exactly 3 attempts with RetryCount=3, got %d", total)
	}
}

func TestWebhookSubscriber_Handle_DoesNotRetryPermanentHTTPFailure(t *testing.T) {
	var attemptCount int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&attemptCount, 1)
		w.WriteHeader(http.StatusGone)
	}))
	defer server.Close()

	subscriber := NewWebhookSubscriber(WebhookConfig{
		URL:        server.URL,
		RetryCount: 3,
	})
	subscriber.backoffDelay = func(int) time.Duration { return 0 }

	subscriber.Handle(&Event{Type: EventCustom, ChannelID: "ch1", Timestamp: time.Now()})

	if got := atomic.LoadInt32(&attemptCount); got != 1 {
		t.Fatalf("permanent HTTP failures should not be retried: attempts = %d, want 1", got)
	}
}

func TestWebhookRetryStatus(t *testing.T) {
	tests := []struct {
		status    int
		retryable bool
	}{
		{status: http.StatusOK, retryable: false},
		{status: http.StatusMovedPermanently, retryable: false},
		{status: http.StatusBadRequest, retryable: false},
		{status: http.StatusUnauthorized, retryable: false},
		{status: http.StatusForbidden, retryable: false},
		{status: http.StatusNotFound, retryable: false},
		{status: http.StatusConflict, retryable: false},
		{status: http.StatusGone, retryable: false},
		{status: http.StatusRequestTimeout, retryable: true},
		{status: http.StatusTooEarly, retryable: true},
		{status: http.StatusTooManyRequests, retryable: true},
		{status: http.StatusInternalServerError, retryable: true},
		{status: http.StatusServiceUnavailable, retryable: true},
		{status: http.StatusGatewayTimeout, retryable: true},
	}

	for _, test := range tests {
		if got := isWebhookRetryStatus(test.status); got != test.retryable {
			t.Errorf("isWebhookRetryStatus(%d) = %v, want %v", test.status, got, test.retryable)
		}
	}
}

func TestWebhookSubscriber_Handle_SuccessOnRetry(t *testing.T) {
	var attemptCount int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&attemptCount, 1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	s := NewWebhookSubscriber(WebhookConfig{
		URL:        server.URL,
		RetryCount: 5,
	})
	s.backoffDelay = func(int) time.Duration { return 0 }

	s.Handle(&Event{
		Type:      EventCustom,
		ChannelID: "ch1",
		Timestamp: time.Now(),
	})

	total := atomic.LoadInt32(&attemptCount)
	if total != 3 {
		t.Errorf("expected 3 attempts (2 failures + 1 success), got %d", total)
	}
}

func TestWebhookSubscriber_Handle_EmptyURL(t *testing.T) {
	s := NewWebhookSubscriber(WebhookConfig{
		URL: "",
	})

	// Should not panic with empty URL
	s.Handle(&Event{
		Type:      EventCustom,
		ChannelID: "ch1",
		Timestamp: time.Now(),
	})
}

func TestWebhookSubscriber_Handle_CustomURLFromAttributes(t *testing.T) {
	var receivedURL string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedURL = r.URL.String()
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	s := NewWebhookSubscriber(WebhookConfig{
		URL: "http://should-not-be-used.com/hook",
	})

	s.Handle(&Event{
		Type:      EventCustom,
		ChannelID: "ch1",
		Timestamp: time.Now(),
		Attributes: map[string]any{
			"url": server.URL + "/custom",
		},
	})

	if receivedURL != "/custom" {
		t.Errorf("expected custom URL path /custom, got %q", receivedURL)
	}
}

func TestWebhookSubscriber_Handle_CustomMethodFromAttributes(t *testing.T) {
	var gotMethod string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	s := NewWebhookSubscriber(WebhookConfig{
		URL: server.URL,
	})

	s.Handle(&Event{
		Type:      EventCustom,
		ChannelID: "ch1",
		Timestamp: time.Now(),
		Attributes: map[string]any{
			"method": "PATCH",
		},
	})

	if gotMethod != "PATCH" {
		t.Errorf("expected Method=PATCH from attributes, got %q", gotMethod)
	}
}

// ─── sign ─────────────────────────────────────────────

func TestWebhookSubscriber_Sign(t *testing.T) {
	s := NewWebhookSubscriber(WebhookConfig{
		URL:    "http://example.com/hook",
		Secret: "my-secret",
	})

	payload := []byte(`{"test":"data"}`)
	sig := s.sign(payload)

	// Verify the signature format
	if len(sig) < 10 {
		t.Fatalf("signature too short: %q", sig)
	}
	if sig[:7] != "sha256=" {
		t.Errorf("expected signature to start with 'sha256=', got %q", sig[:7])
	}

	// Verify the signature is valid
	expectedMAC := hmac.New(sha256.New, []byte("my-secret"))
	expectedMAC.Write(payload)
	expectedSig := "sha256=" + hex.EncodeToString(expectedMAC.Sum(nil))
	if sig != expectedSig {
		t.Errorf("expected signature %q, got %q", expectedSig, sig)
	}
}

func TestWebhookSubscriber_Sign_EmptySecret(t *testing.T) {
	s := NewWebhookSubscriber(WebhookConfig{
		URL:    "http://example.com/hook",
		Secret: "",
	})

	payload := []byte(`{"test":"data"}`)
	sig := s.sign(payload)
	_ = sig // should not panic with empty secret
}

func TestWebhookSubscriber_Sign_DifferentSecrets(t *testing.T) {
	s1 := NewWebhookSubscriber(WebhookConfig{URL: "http://example.com/hook", Secret: "secret1"})
	s2 := NewWebhookSubscriber(WebhookConfig{URL: "http://example.com/hook", Secret: "secret2"})

	payload := []byte(`{"test":"data"}`)
	sig1 := s1.sign(payload)
	sig2 := s2.sign(payload)

	if sig1 == sig2 {
		t.Error("different secrets should produce different signatures")
	}
}

// ─── Register then Handle via bus ─────────────────────

func TestWebhookSubscriber_HandleViaBus(t *testing.T) {
	received := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received <- struct{}{}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	mockBus := newMockEventBus()
	s := NewWebhookSubscriber(WebhookConfig{
		URL: server.URL,
	})

	s.Register(mockBus)

	mockBus.Publish(&Event{
		Type:       EventCustom,
		ChannelID:  "ch1",
		Timestamp:  time.Now(),
		Attributes: map[string]any{"action_type": "webhook"},
	})

	select {
	case <-received:
	case <-time.After(time.Second):
		t.Error("expected webhook to be delivered via bus")
	}
}

// ─── No webhook action_type filter ────────────────────

func TestWebhookSubscriber_OnlyHandlesWebhookActionType(t *testing.T) {
	received := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received <- struct{}{}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	mockBus := newMockEventBus()
	s := NewWebhookSubscriber(WebhookConfig{
		URL: server.URL,
	})

	s.Register(mockBus)

	// Event without webhook action_type should be filtered by the Register wrapper
	mockBus.Publish(&Event{
		Type:       EventCustom,
		ChannelID:  "ch1",
		Timestamp:  time.Now(),
		Attributes: map[string]any{"action_type": "snapshot"},
	})

	select {
	case <-received:
		t.Error("webhook subscriber should not handle non-webhook action_type events")
	default:
	}
}

// ─── Subscriber interface ─────────────────────────────

func TestWebhookSubscriber_SubscriberInterface(t *testing.T) {
	var sub EventSubscriber = NewWebhookSubscriber(WebhookConfig{
		URL: "http://example.com/hook",
	})
	_ = sub // compile-time interface check
}
