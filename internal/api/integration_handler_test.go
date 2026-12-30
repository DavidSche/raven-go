package api

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/DavidSche/raven-go/internal/integration"
	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
)

type integrationStoreStub struct {
	store.Store
	integration  *model.Integration
	integrations []*model.Integration
	created      *model.Integration
	updated      *model.Integration
	updateCalls  int
}

func (s *integrationStoreStub) GetIntegration(_ context.Context, _ string) (*model.Integration, error) {
	return s.integration, nil
}

func (s *integrationStoreStub) ListIntegrations(_ context.Context) ([]*model.Integration, error) {
	return s.integrations, nil
}

func (s *integrationStoreStub) CreateIntegration(_ context.Context, item *model.Integration) error {
	s.created = item
	return nil
}

func (s *integrationStoreStub) UpdateIntegration(_ context.Context, item *model.Integration) error {
	s.updated = item
	s.updateCalls++
	return nil
}

func TestIntegrationResponses_DoNotExposeSensitiveConfig(t *testing.T) {
	gin.SetMode(gin.TestMode)
	item := &model.Integration{
		ID:     "label-studio-1",
		Name:   "Label Studio",
		Type:   "label_studio",
		Status: "inactive",
		Config: map[string]any{
			"ls_url":         "https://alice:secret@labelstudio.example",
			"ls_api_token":   "raw-ls-token",
			"webhook_secret": "raw-webhook-secret",
		},
	}
	manager := integration.NewManager(&integrationStoreStub{integration: item, integrations: []*model.Integration{item}}, integration.NewDriverRegistry(), nil, nil)
	manager.Registry().RegisterConfigValidator(item.Type, func(config map[string]any) error {
		return nil
	})
	handler := NewIntegrationHandler(manager)
	router := gin.New()
	router.GET("/api/v1/integrations", handler.List)
	router.GET("/api/v1/integrations/:id", handler.Get)

	tests := []struct {
		name string
		path string
	}{
		{name: "list integrations", path: "/api/v1/integrations"},
		{name: "get integration", path: "/api/v1/integrations/label-studio-1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, tt.path, nil))
			if recorder.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d, body=%s", recorder.Code, http.StatusOK, recorder.Body.String())
			}

			body := recorder.Body.String()
			if strings.Contains(body, "alice") || strings.Contains(body, "raw-ls-token") || strings.Contains(body, "raw-webhook-secret") {
				t.Fatalf("response leaked integration credentials: %s", body)
			}
			if !strings.Contains(body, "https://***@labelstudio.example") || !strings.Contains(body, "[REDACTED]") {
				t.Fatalf("response integration config was not sanitized: %s", body)
			}
		})
	}
}

func TestIntegrationResponses_DoNotExposeSuffixCredentialKeys(t *testing.T) {
	gin.SetMode(gin.TestMode)
	item := &model.Integration{
		ID:     "cvat-1",
		Name:   "CVAT",
		Type:   "cvat",
		Status: "inactive",
		Config: map[string]any{
			"url":             "https://cvat.example",
			"basic_pass":      "raw-cvat-pass",
			"turn_credential": "raw-turn-credential",
			"service_apikey":  "raw-service-apikey",
		},
	}
	manager := integration.NewManager(&integrationStoreStub{integration: item, integrations: []*model.Integration{item}}, integration.NewDriverRegistry(), nil, nil)
	handler := NewIntegrationHandler(manager)
	router := gin.New()
	router.GET("/api/v1/integrations", handler.List)
	router.GET("/api/v1/integrations/:id", handler.Get)

	for _, path := range []string{"/api/v1/integrations", "/api/v1/integrations/cvat-1"} {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		if recorder.Code != http.StatusOK {
			t.Fatalf("%s status = %d, want %d", path, recorder.Code, http.StatusOK)
		}
		body := recorder.Body.String()
		for _, secret := range []string{"raw-cvat-pass", "raw-turn-credential", "raw-service-apikey"} {
			if strings.Contains(body, secret) {
				t.Fatalf("%s leaked %q: %s", path, secret, body)
			}
		}
		if strings.Count(body, "[REDACTED]") < 3 {
			t.Fatalf("%s did not redact all credential keys: %s", path, body)
		}
	}
}

func TestCreateIntegration_PreservesInputCredentials(t *testing.T) {
	gin.SetMode(gin.TestMode)
	storeStub := &integrationStoreStub{}
	manager := integration.NewManager(storeStub, integration.NewDriverRegistry(), nil, nil)
	manager.Registry().RegisterConfigValidator("label_studio", func(config map[string]any) error {
		return nil
	})
	handler := NewIntegrationHandler(manager)
	router := gin.New()
	router.POST("/api/v1/integrations", handler.Create)

	requestBody := `{"id":"label-studio-1","name":"Label Studio","type":"label_studio","config":{"ls_url":"https://alice:secret@labelstudio.example","ls_api_token":"raw-ls-token"}}`
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/integrations", bytes.NewBufferString(requestBody)))
	if recorder.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d, body=%s", recorder.Code, http.StatusCreated, recorder.Body.String())
	}

	if storeStub.created == nil || storeStub.created.Config["ls_api_token"] != "raw-ls-token" {
		t.Fatalf("stored integration = %+v, want raw credentials preserved", storeStub.created)
	}

	body := recorder.Body.String()
	if strings.Contains(body, "raw-ls-token") || strings.Contains(body, "alice") {
		t.Fatalf("create response leaked integration credentials: %s", body)
	}
}

func TestUpdateIntegration_PreservesOmittedAndRedactedCredentials(t *testing.T) {
	gin.SetMode(gin.TestMode)
	item := &model.Integration{
		ID:     "label-studio-1",
		Name:   "Label Studio",
		Type:   "label_studio",
		Status: "inactive",
		Config: map[string]any{
			"ls_url":       "https://alice:secret@labelstudio.example",
			"ls_api_token": "raw-ls-token",
			"model_key":    "detector",
		},
	}
	storeStub := &integrationStoreStub{integration: item}
	manager := integration.NewManager(storeStub, integration.NewDriverRegistry(), nil, nil)
	manager.Registry().RegisterConfigValidator(item.Type, func(config map[string]any) error {
		return nil
	})
	handler := NewIntegrationHandler(manager)
	router := gin.New()
	router.PUT("/api/v1/integrations/:id", handler.Update)

	requestBody := `{"description":"Updated","config":{"ls_url":"https://***@labelstudio.example","ls_api_token":"[REDACTED]","model_version":"2.0.0"}}`
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPut, "/api/v1/integrations/label-studio-1", bytes.NewBufferString(requestBody)))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body=%s", recorder.Code, http.StatusOK, recorder.Body.String())
	}

	if storeStub.updateCalls != 1 || storeStub.updated == nil {
		t.Fatalf("UpdateIntegration calls = %d, integration = %+v, want one stored update", storeStub.updateCalls, storeStub.updated)
	}
	config := storeStub.updated.Config
	if config["ls_api_token"] != "raw-ls-token" || config["ls_url"] != "https://alice:secret@labelstudio.example" {
		t.Fatalf("stored config = %+v, want credentials preserved", config)
	}
	if config["model_key"] != "detector" || config["model_version"] != "2.0.0" {
		t.Fatalf("stored config = %+v, want existing and submitted non-sensitive values merged", config)
	}

	body := recorder.Body.String()
	if strings.Contains(body, "raw-ls-token") || strings.Contains(body, "alice") {
		t.Fatalf("update response leaked integration credentials: %s", body)
	}
}
