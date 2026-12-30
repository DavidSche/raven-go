package api

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/DavidSche/raven-go/internal/integration"
	"github.com/DavidSche/raven-go/internal/integration/cvat"
	"github.com/DavidSche/raven-go/internal/integration/labelstudio"
	"github.com/DavidSche/raven-go/internal/store/model"
)

func TestIntegrationCreateRejectsInvalidConfigWithoutPersistence(t *testing.T) {
	gin.SetMode(gin.TestMode)
	storeStub := &integrationStoreStub{}
	manager := integration.NewManager(storeStub, integration.NewDriverRegistry(), nil, nil)
	manager.Registry().RegisterConfigValidator("label_studio", labelstudio.ValidateConfig)
	handler := NewIntegrationHandler(manager)
	router := gin.New()
	router.POST("/api/v1/integrations", handler.Create)

	request := httptest.NewRequest(http.MethodPost, "/api/v1/integrations", bytes.NewBufferString(
		`{"id":"invalid","name":"Invalid","type":"label_studio","config":{"ls_url":"file:///etc/passwd"}}`,
	))
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d, body=%s", recorder.Code, http.StatusBadRequest, recorder.Body.String())
	}
	if storeStub.created != nil {
		t.Fatalf("invalid integration persisted: %+v", storeStub.created)
	}
}

func TestIntegrationUpdateRejectsInvalidConfigWithoutPersistence(t *testing.T) {
	gin.SetMode(gin.TestMode)
	storeStub := &integrationStoreStub{integration: &model.Integration{
		ID:     "cvat-1",
		Name:   "CVAT",
		Type:   "cvat",
		Status: "inactive",
		Config: map[string]any{"token": "secret"},
	}}
	manager := integration.NewManager(storeStub, integration.NewDriverRegistry(), nil, nil)
	manager.Registry().RegisterConfigValidator("cvat", cvat.ValidateConfig)
	handler := NewIntegrationHandler(manager)
	router := gin.New()
	router.PUT("/api/v1/integrations/:id", handler.Update)

	request := httptest.NewRequest(http.MethodPut, "/api/v1/integrations/cvat-1", bytes.NewBufferString(
		`{"config":{"cvat_url":"https://cvat.example","auth_mode":"basic"}}`,
	))
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d, body=%s", recorder.Code, http.StatusBadRequest, recorder.Body.String())
	}
	if storeStub.updateCalls != 0 {
		t.Fatalf("update calls = %d, want 0", storeStub.updateCalls)
	}
}
