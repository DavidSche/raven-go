package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/DavidSche/raven-go/internal/config"
)

func TestNewComponentHandler(t *testing.T) {
	t.Run("stores config and initializes catalogs", func(t *testing.T) {
		cfg := &config.Config{
			Rules: config.RulesConfig{
				Enabled: true,
				Types:   map[string]config.RuleTypeConfig{"test": {}},
			},
		}
		h := NewComponentHandler(cfg)
		if h.config == nil {
			t.Fatal("config should not be nil")
		}
		if h.config != cfg {
			t.Error("config pointer should be the same instance")
		}
		if h.stageCatalog == nil {
			t.Error("stageCatalog should be initialized")
		}
		if h.componentCatalog == nil {
			t.Error("componentCatalog should be initialized")
		}
		if h.schemaRegistry == nil {
			t.Error("schemaRegistry should be initialized")
		}
	})

	t.Run("nil config is accepted", func(t *testing.T) {
		h := NewComponentHandler(nil)
		if h.config != nil {
			t.Error("config should be nil when constructed with nil")
		}
		if h.stageCatalog == nil {
			t.Error("stageCatalog should still be initialized even with nil config")
		}
	})

	t.Run("stores disabled rules config", func(t *testing.T) {
		cfg := &config.Config{
			Rules: config.RulesConfig{Enabled: false},
		}
		h := NewComponentHandler(cfg)
		if h.config.Rules.Enabled {
			t.Error("Rules.Enabled should be false")
		}
	})
}

func TestComponentHandler_GetCatalog(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewComponentHandler(&config.Config{})

	t.Run("returns OK with catalog data", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/catalog", nil)

		h.GetCatalog(c)

		if w.Code != http.StatusOK {
			t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
		}

		var resp map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal error: %v", err)
		}
		// Catalog should have components and/or templates
		if resp == nil {
			t.Error("response body should not be nil")
		}
	})

	t.Run("accepts pagination params", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/catalog?offset=0&limit=10", nil)

		h.GetCatalog(c)

		if w.Code != http.StatusOK {
			t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
		}
	})
}

func TestComponentHandler_GetSchema(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewComponentHandler(&config.Config{})

	t.Run("missing params returns 400", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/schema", nil)

		h.GetSchema(c)

		if w.Code != http.StatusBadRequest {
			t.Errorf("status = %d, want %d", w.Code, http.StatusBadRequest)
		}
	})

	t.Run("invalid domain returns 400", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/schema?domain=invalid&name=test", nil)

		h.GetSchema(c)

		if w.Code != http.StatusBadRequest {
			t.Errorf("status = %d, want %d", w.Code, http.StatusBadRequest)
		}
	})

	t.Run("nonexistent component returns 404", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/schema?domain=component&kind=stage&name=nonexistent_component", nil)

		h.GetSchema(c)

		if w.Code != http.StatusNotFound {
			t.Errorf("status = %d, want %d", w.Code, http.StatusNotFound)
		}
	})
}

func TestComponentHandler_ListPipelineStages(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewComponentHandler(&config.Config{})

	t.Run("returns OK with stages", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/pipeline/stages", nil)

		h.ListPipelineStages(c)

		if w.Code != http.StatusOK {
			t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
		}
	})
}

func TestComponentHandler_ListComponents(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewComponentHandler(&config.Config{})

	t.Run("returns OK with components", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/pipeline/components", nil)

		h.ListComponents(c)

		if w.Code != http.StatusOK {
			t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
		}
	})
}

func TestComponentHandler_ListRuleTypes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewComponentHandler(&config.Config{})

	t.Run("returns OK with rule types", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/rule-types", nil)

		h.ListRuleTypes(c)

		if w.Code != http.StatusOK {
			t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
		}
	})
}

func TestComponentHandler_GetActionTypes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewComponentHandler(&config.Config{})

	t.Run("returns OK with action types", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/action-types", nil)

		h.GetActionTypes(c)

		if w.Code != http.StatusOK {
			t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
		}
		// Lock in the API contract: action_types entries must carry params
		// (frontend form rendering depends on this field).
		var apiResp APIResponse
		if err := json.Unmarshal(w.Body.Bytes(), &apiResp); err != nil {
			t.Fatalf("unmarshal error: %v", err)
		}
		data, ok := apiResp.Data.(map[string]any)
		if !ok {
			t.Fatal("data should be a map")
		}
		actionTypes, ok := data["action_types"].([]any)
		if !ok || len(actionTypes) == 0 {
			t.Fatal("action_types should be a non-empty array")
		}
		first, ok := actionTypes[0].(map[string]any)
		if !ok {
			t.Fatal("action_types[0] should be a map")
		}
		if first["type"] == "" {
			t.Error("action_types[0].type should not be empty")
		}
		if _, hasParams := first["params"]; !hasParams {
			t.Error("action_types[0] should include params (frontend form depends on it)")
		}
		if _, hasParamsSchema := first["params_schema"]; hasParamsSchema {
			t.Error("action_types[0].params_schema should be removed (zero consumers, 2026-08 cleanup)")
		}
	})
}

func TestComponentHandler_GetRuleTypes(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("disabled rules returns early", func(t *testing.T) {
		cfg := &config.Config{
			Rules: config.RulesConfig{Enabled: false},
		}
		h := NewComponentHandler(cfg)

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/rules/types", nil)

		h.GetRuleTypes(c)

		if w.Code != http.StatusOK {
			t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
		}
		var apiResp APIResponse
		if err := json.Unmarshal(w.Body.Bytes(), &apiResp); err != nil {
			t.Fatalf("unmarshal error: %v", err)
		}
		data, ok := apiResp.Data.(map[string]any)
		if !ok {
			t.Fatal("data should be a map")
		}
		if enabled, ok := data["enabled"]; !ok || enabled != false {
			t.Errorf("enabled = %v, want false", enabled)
		}
	})

	t.Run("enabled rules returns config types", func(t *testing.T) {
		cfg := &config.Config{
			Rules: config.RulesConfig{
				Enabled: true,
				Types: map[string]config.RuleTypeConfig{
					"intrusion": {Label: "Intrusion", Event: "intrusion", Priority: "high"},
				},
			},
		}
		h := NewComponentHandler(cfg)

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/rules/types", nil)

		h.GetRuleTypes(c)

		if w.Code != http.StatusOK {
			t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
		}

		// 响应形状回归断言：enabled/types 保留，dsl 子对象必须整体移除。
		//（2026-08 清理：dsl.facts/operators/actions 均为数组形状，旧嵌入前端期望对象 map 早已损坏；
		//  现代前端 raven-console 零消费（走 /api/v1/catalog），三个 builder 一并删除）
		var apiResp APIResponse
		if err := json.Unmarshal(w.Body.Bytes(), &apiResp); err != nil {
			t.Fatalf("unmarshal error: %v", err)
		}
		data, ok := apiResp.Data.(map[string]any)
		if !ok {
			t.Fatal("data should be a map")
		}
		if _, hasDSL := data["dsl"]; hasDSL {
			t.Error("dsl sub-object should be removed (unconsumed and shape-broken for legacy bundle)")
		}
		if _, hasTypes := data["types"]; !hasTypes {
			t.Error("types should exist")
		}
		if enabled, ok := data["enabled"]; !ok || enabled != true {
			t.Error("enabled should be true in the enabled case")
		}
	})
}

func TestComponentHandler_GetStageSchema(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewComponentHandler(&config.Config{})

	t.Run("nonexistent stage returns 404", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/pipeline/stages/nonexistent/schema", nil)
		c.Params = []gin.Param{{Key: "name", Value: "nonexistent"}}

		h.GetStageSchema(c)

		if w.Code != http.StatusNotFound {
			t.Errorf("status = %d, want %d", w.Code, http.StatusNotFound)
		}
	})
}
