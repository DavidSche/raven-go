package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
	"github.com/DavidSche/raven-go/pkg/events"
)

const (
	testWebhookSecret = "raw-webhook-secret"
	testWebhookURL    = "https://alice:secret@collector.example/hooks"
)

type subscriberStoreStub struct {
	store.Store
	subscriber  *model.SubscriberConfig
	subscribers []*model.SubscriberConfig
	created     *model.SubscriberConfig
	updated     *model.SubscriberConfig
	createCalls int
	updateCalls int
}

type subscriberEventBusStub struct {
	unsubscribeCalls int
}

func (b *subscriberEventBusStub) Subscribe(events.EventHandler) uint64 { return 1 }

func (b *subscriberEventBusStub) SubscribeWithFilter(events.EventHandler, events.EventFilter) uint64 {
	return 2
}

func (b *subscriberEventBusStub) Publish(*events.Event) {}

func (b *subscriberEventBusStub) Unsubscribe(uint64) { b.unsubscribeCalls++ }

func (b *subscriberEventBusStub) Metrics() events.BusMetrics { return events.BusMetrics{} }

func (b *subscriberEventBusStub) RecentEvents(int) []*events.Event { return nil }

func (b *subscriberEventBusStub) Stop() {}

func (s *subscriberStoreStub) ListSubscribers(_ context.Context) ([]*model.SubscriberConfig, error) {
	return s.subscribers, nil
}

func (s *subscriberStoreStub) GetSubscriber(_ context.Context, _ string) (*model.SubscriberConfig, error) {
	return s.subscriber, nil
}

func (s *subscriberStoreStub) CreateSubscriber(_ context.Context, subscriber *model.SubscriberConfig) error {
	s.created = subscriber
	s.createCalls++
	return nil
}

func (s *subscriberStoreStub) UpdateSubscriber(_ context.Context, subscriber *model.SubscriberConfig) error {
	s.updated = subscriber
	s.updateCalls++
	return nil
}

func TestSubscriberResponses_DoNotExposeSensitiveConfig(t *testing.T) {
	gin.SetMode(gin.TestMode)
	subscriber := &model.SubscriberConfig{
		ID:      "webhook-1",
		Name:    "Collector",
		Type:    "webhook",
		Enabled: true,
		Config: map[string]any{
			"url":    testWebhookURL,
			"secret": testWebhookSecret,
		},
	}
	storeStub := &subscriberStoreStub{subscriber: subscriber, subscribers: []*model.SubscriberConfig{subscriber}}
	handler := NewHandler(&config.Config{}, nil, nil, nil, storeStub, nil, nil)
	router := gin.New()
	router.GET("/api/v1/subscribers", handler.ListSubscribers)
	router.GET("/api/v1/subscribers/:id", handler.GetSubscriber)

	tests := []struct {
		name string
		path string
	}{
		{name: "list subscribers", path: "/api/v1/subscribers"},
		{name: "get subscriber", path: "/api/v1/subscribers/webhook-1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, tt.path, nil))
			if recorder.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d, body=%s", recorder.Code, http.StatusOK, recorder.Body.String())
			}

			body := recorder.Body.String()
			if strings.Contains(body, "alice") || strings.Contains(body, testWebhookSecret) {
				t.Fatalf("response leaked subscriber credentials: %s", body)
			}
			if !strings.Contains(body, "https://***@collector.example/hooks") {
				t.Fatalf("response webhook URL was not sanitized: %s", body)
			}
			if !strings.Contains(body, "[REDACTED]") {
				t.Fatalf("response webhook secret was not redacted: %s", body)
			}
			if tt.path == "/api/v1/subscribers" && (!strings.Contains(body, `"items"`) || !strings.Contains(body, `"subscribers"`)) {
				t.Fatalf("list response missing console and legacy contracts: %s", body)
			}
		})
	}
}

func TestCreateSubscriber_PreservesInputSecret(t *testing.T) {
	gin.SetMode(gin.TestMode)
	storeStub := &subscriberStoreStub{}
	handler := NewHandler(&config.Config{}, nil, nil, nil, storeStub, nil, nil)
	router := gin.New()
	router.POST("/api/v1/subscribers", handler.CreateSubscriber)

	requestBody := `{"id":"webhook-1","name":"Collector","type":"webhook","enabled":true,"config":{"url":"` + testWebhookURL + `","secret":"` + testWebhookSecret + `"}}`
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/subscribers", bytes.NewBufferString(requestBody)))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body=%s", recorder.Code, http.StatusOK, recorder.Body.String())
	}

	if storeStub.createCalls != 1 || storeStub.created == nil {
		t.Fatalf("CreateSubscriber calls = %d, subscriber = %+v, want one stored subscriber", storeStub.createCalls, storeStub.created)
	}
	if got := storeStub.created.Config["secret"]; got != testWebhookSecret {
		t.Fatalf("stored secret = %v, want raw secret", got)
	}

	body := recorder.Body.String()
	if strings.Contains(body, testWebhookSecret) || strings.Contains(body, "alice") {
		t.Fatalf("create response leaked webhook credentials: %s", body)
	}
}

func TestSubscriberResponses_DoNotExposeLegacyCredentialKeys(t *testing.T) {
	gin.SetMode(gin.TestMode)
	subscriber := &model.SubscriberConfig{
		ID:      "webhook-legacy",
		Name:    "Legacy Collector",
		Type:    "webhook",
		Enabled: true,
		Config: map[string]any{
			"url":               testWebhookURL,
			"secret":            testWebhookSecret,
			"basic_pass":        "raw-basic-pass",
			"legacy_credential": "raw-legacy-credential",
			"service_apikey":    "raw-service-apikey",
		},
	}
	storeStub := &subscriberStoreStub{subscriber: subscriber, subscribers: []*model.SubscriberConfig{subscriber}}
	handler := NewHandler(&config.Config{}, nil, nil, nil, storeStub, nil, nil)
	router := gin.New()
	router.GET("/api/v1/subscribers", handler.ListSubscribers)
	router.GET("/api/v1/subscribers/:id", handler.GetSubscriber)

	for _, path := range []string{"/api/v1/subscribers", "/api/v1/subscribers/webhook-legacy"} {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		if recorder.Code != http.StatusOK {
			t.Fatalf("%s status = %d, want %d", path, recorder.Code, http.StatusOK)
		}
		body := recorder.Body.String()
		for _, secret := range []string{"raw-basic-pass", "raw-legacy-credential", "raw-service-apikey"} {
			if strings.Contains(body, secret) {
				t.Fatalf("%s leaked %q: %s", path, secret, body)
			}
		}
		if strings.Count(body, "[REDACTED]") < 4 {
			t.Fatalf("%s did not redact all sensitive keys: %s", path, body)
		}
	}
}

func TestUpdateSubscriber_PreservesRedactedLegacyCredentials(t *testing.T) {
	gin.SetMode(gin.TestMode)
	storeStub := &subscriberStoreStub{subscriber: &model.SubscriberConfig{
		ID:      "webhook-legacy",
		Name:    "Legacy Collector",
		Type:    "webhook",
		Enabled: true,
		Config: map[string]any{
			"url":               testWebhookURL,
			"secret":            testWebhookSecret,
			"basic_pass":        "raw-basic-pass",
			"legacy_credential": "raw-legacy-credential",
			"service_apikey":    "raw-service-apikey",
		},
	}}
	handler := NewHandler(&config.Config{}, nil, nil, nil, storeStub, nil, nil)
	router := gin.New()
	router.PUT("/api/v1/subscribers/:id", handler.UpdateSubscriber)

	requestBody := `{"name":"Renamed","type":"webhook","enabled":false,"config":{"url":"https://***@collector.example/hooks","secret":"[REDACTED]","method":"POST","basic_pass":"[REDACTED]","legacy_credential":"[REDACTED]","service_apikey":"[REDACTED]"}}`
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPut, "/api/v1/subscribers/webhook-legacy", bytes.NewBufferString(requestBody)))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s, want %d", recorder.Code, recorder.Body.String(), http.StatusOK)
	}

	config := storeStub.updated.Config
	expected := map[string]string{
		"secret":            testWebhookSecret,
		"basic_pass":        "raw-basic-pass",
		"legacy_credential": "raw-legacy-credential",
		"service_apikey":    "raw-service-apikey",
	}
	for key, want := range expected {
		if got := config[key]; got != want {
			t.Fatalf("stored %s = %v, want %v", key, got, want)
		}
	}
	if got := config["url"]; got != testWebhookURL {
		t.Fatalf("stored url = %v, want existing credential-bearing URL preserved", got)
	}
}

func TestCreateSubscriber_RejectsInvalidWebhookURL(t *testing.T) {
	gin.SetMode(gin.TestMode)
	storeStub := &subscriberStoreStub{}
	handler := NewHandler(&config.Config{}, nil, nil, nil, storeStub, nil, nil)
	router := gin.New()
	router.POST("/api/v1/subscribers", handler.CreateSubscriber)

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/subscribers", bytes.NewBufferString(
		`{"id":"webhook-1","name":"Collector","type":"webhook","enabled":true,"config":{"url":"file:///etc/passwd"}}`,
	)))
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s, want 400", recorder.Code, recorder.Body.String())
	}
	if storeStub.createCalls != 0 || storeStub.created != nil {
		t.Fatalf("invalid subscriber was stored: calls=%d, subscriber=%+v", storeStub.createCalls, storeStub.created)
	}
	if !strings.Contains(recorder.Body.String(), "INVALID_CONFIG") {
		t.Fatalf("response = %s, want INVALID_CONFIG", recorder.Body.String())
	}
}

func TestUpdateSubscriber_RejectsInvalidWebhookMethod(t *testing.T) {
	gin.SetMode(gin.TestMode)
	busStub := &subscriberEventBusStub{}
	storeStub := &subscriberStoreStub{subscriber: &model.SubscriberConfig{
		ID: "webhook-1", Name: "Collector", Type: "webhook", Enabled: true,
		Config: map[string]any{"url": "https://collector.example/hooks"},
	}}
	handler := NewHandler(&config.Config{}, nil, nil, nil, storeStub, busStub, nil)
	router := gin.New()
	router.PUT("/api/v1/subscribers/:id", handler.UpdateSubscriber)

	handler.activateSubscriber(storeStub.subscriber)
	busStub.unsubscribeCalls = 0

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPut, "/api/v1/subscribers/webhook-1", bytes.NewBufferString(
		`{"name":"Renamed","type":"webhook","enabled":true,"config":{"url":"https://collector.example/hooks","method":"DELETE"}}`,
	)))
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s, want 400", recorder.Code, recorder.Body.String())
	}
	if storeStub.updateCalls != 0 || storeStub.updated != nil {
		t.Fatalf("invalid subscriber was stored: calls=%d, subscriber=%+v", storeStub.updateCalls, storeStub.updated)
	}
	if !strings.Contains(recorder.Body.String(), "INVALID_CONFIG") {
		t.Fatalf("response = %s, want INVALID_CONFIG", recorder.Body.String())
	}
	if busStub.unsubscribeCalls != 0 {
		t.Fatalf("invalid update unsubscribe calls = %d, want 0 because validation must run before deactivation", busStub.unsubscribeCalls)
	}
}

func TestUpdateSubscriber_PreservesRedactedSecretAndURL(t *testing.T) {
	gin.SetMode(gin.TestMode)
	storeStub := &subscriberStoreStub{subscriber: &model.SubscriberConfig{
		ID:      "webhook-1",
		Name:    "Collector",
		Type:    "webhook",
		Enabled: true,
		Config: map[string]any{
			"url":    testWebhookURL,
			"secret": testWebhookSecret,
		},
	}}
	handler := NewHandler(&config.Config{}, nil, nil, nil, storeStub, nil, nil)
	router := gin.New()
	router.PUT("/api/v1/subscribers/:id", handler.UpdateSubscriber)

	requestBody := `{"name":"Renamed","type":"webhook","enabled":false,"config":{"url":"https://***@collector.example/hooks","secret":"[REDACTED]","method":"POST"}}`
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPut, "/api/v1/subscribers/webhook-1", bytes.NewBufferString(requestBody)))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body=%s", recorder.Code, http.StatusOK, recorder.Body.String())
	}

	if storeStub.updateCalls != 1 || storeStub.updated == nil {
		t.Fatalf("UpdateSubscriber calls = %d, subscriber = %+v, want one stored update", storeStub.updateCalls, storeStub.updated)
	}
	if storeStub.updated.Name != "Renamed" || storeStub.updated.Enabled {
		t.Fatalf("stored fields = %+v, want renamed disabled subscriber", storeStub.updated)
	}
	if got := storeStub.updated.Config["secret"]; got != testWebhookSecret {
		t.Fatalf("stored secret = %v, want existing secret preserved", got)
	}
	if got := storeStub.updated.Config["url"]; got != testWebhookURL {
		t.Fatalf("stored URL = %v, want existing credential-bearing URL preserved", got)
	}

	body := recorder.Body.String()
	if strings.Contains(body, testWebhookSecret) || strings.Contains(body, "alice") {
		t.Fatalf("update response leaked webhook credentials: %s", body)
	}
}

func TestSubscriberListResponses_UseConsoleAndLegacyContracts(t *testing.T) {
	gin.SetMode(gin.TestMode)
	subscriber := &model.SubscriberConfig{
		ID: "webhook-1", Name: "Collector", Type: "webhook", Enabled: true,
		Config: map[string]any{},
	}
	storeStub := &subscriberStoreStub{subscriber: subscriber, subscribers: []*model.SubscriberConfig{subscriber}}
	handler := NewHandler(&config.Config{}, nil, nil, nil, storeStub, nil, nil)
	router := gin.New()
	router.GET("/api/v1/subscribers", handler.ListSubscribers)

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/subscribers", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body=%s", recorder.Code, http.StatusOK, recorder.Body.String())
	}

	var response struct {
		Data struct {
			Items       []model.SubscriberConfig `json:"items"`
			Subscribers []model.SubscriberConfig `json:"subscribers"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if len(response.Data.Items) != 1 || len(response.Data.Subscribers) != 1 {
		t.Fatalf("items = %d, subscribers = %d, want 1 each", len(response.Data.Items), len(response.Data.Subscribers))
	}
}

func TestGetSubscriberTypes_ConsoleContract(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := NewHandler(&config.Config{}, nil, nil, nil, &subscriberStoreStub{}, nil, nil)
	router := gin.New()
	router.GET("/api/v1/subscriber-types", handler.GetSubscriberTypes)

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/subscriber-types", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body=%s", recorder.Code, http.StatusOK, recorder.Body.String())
	}

	var response struct {
		Data struct {
			Types           []map[string]any `json:"types"`
			SubscriberTypes []map[string]any `json:"subscriber_types"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if len(response.Data.Types) == 0 || len(response.Data.SubscriberTypes) == 0 {
		t.Fatalf("types = %d, subscriber_types = %d, want non-empty contracts", len(response.Data.Types), len(response.Data.SubscriberTypes))
	}
}
