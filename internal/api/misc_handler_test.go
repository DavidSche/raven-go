package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DavidSche/raven-go/internal/config"

	"github.com/gin-gonic/gin"
)

func TestHandler_Health(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewHandler(&config.Config{}, nil, nil, nil, nil, nil, nil)

	t.Run("returns healthy status", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/health", nil)

		h.Health(c)

		if w.Code != http.StatusOK {
			t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
		}

		var apiResp APIResponse
		if err := json.Unmarshal(w.Body.Bytes(), &apiResp); err != nil {
			t.Fatalf("unmarshal error: %v", err)
		}
		if !apiResp.Success {
			t.Error("Success should be true")
		}
		data, ok := apiResp.Data.(map[string]any)
		if !ok {
			t.Fatal("data should be a map")
		}
		if data["status"] != "healthy" {
			t.Errorf("status = %v, want 'healthy'", data["status"])
		}
	})
}

func TestHandler_Index(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewHandler(&config.Config{}, nil, nil, nil, nil, nil, nil)

	t.Run("returns service info", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/", nil)

		h.Index(c)

		if w.Code != http.StatusOK {
			t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
		}

		var apiResp APIResponse
		if err := json.Unmarshal(w.Body.Bytes(), &apiResp); err != nil {
			t.Fatalf("unmarshal error: %v", err)
		}
		if !apiResp.Success {
			t.Error("Success should be true")
		}
		data, ok := apiResp.Data.(map[string]any)
		if !ok {
			t.Fatal("data should be a map")
		}
		if data["name"] != "raven-go" {
			t.Errorf("name = %v, want 'raven-go'", data["name"])
		}
		if data["message"] == "" {
			t.Error("message should not be empty")
		}
	})
}

func TestHandler_NewHandler(t *testing.T) {
	t.Run("stores all fields", func(t *testing.T) {
		cfg := &config.Config{}
		h := NewHandler(cfg, nil, nil, nil, nil, nil, nil)

		if h.config != cfg {
			t.Error("config should be the same instance")
		}
		if h.log == nil {
			t.Error("log should be initialized")
		}
	})

}

func TestHandler_GetPipeline_NilScenarioMgr(t *testing.T) {
	h := NewHandler(&config.Config{}, nil, nil, nil, nil, nil, nil)

	// scenarioMgr is nil, getPipeline should return nil
	p := h.getPipeline("ch1")
	if p != nil {
		t.Error("getPipeline should return nil when scenarioMgr is nil")
	}
}

func TestHandler_ActivateDeactivateSubscriber_NilEventBus(t *testing.T) {
	h := NewHandler(&config.Config{}, nil, nil, nil, nil, nil, nil)

	// eventBus is nil — should not panic
	h.activateSubscriber(nil)
	h.deactivateSubscriber(nil)
}
