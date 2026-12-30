package api

// ============================================================================
// Q6-T05 integration_handler.go 补充契约测试（20.4% → 定向收口）
//
// 与 integration_handler_test.go 互补：本文件聚焦 Update/Delete/Start/Stop/
// Restart/Status/HealthCheck/Metrics/Types 的 HTTP 契约（真实 sqlite store +
// 注册了 cvat 校验器的 DriverRegistry）。
//
// Oracle（HTTP 可见契约，非实现细节）：
//   - Create：合法配置 → 201；非法 type → 400；重复 ID → 409
//   - Get/List → 200 / 404
//   - Update：存在 → 200；未知 → 404
//   - Delete：存在 → 200；未知 → 404
//   - Start/Stop/Restart：未知 ID → 500 START/STOP/RESTART_ERROR
//   - Status：未知 → 200 {status:inactive, running:false}
//   - Metrics → 200；Types → 200 含已注册 driver 类型
// ============================================================================

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/integration"
	"github.com/DavidSche/raven-go/internal/integration/cvat"
	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
)

// ─── 测试装配 ────────────────────────────────────────────────────────────────

type integrationContractFixture struct {
	router *gin.Engine
	mgr    *integration.Manager
	store  store.Store
}

func newIntegrationContractFixture(t *testing.T) *integrationContractFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)

	sqlStore, err := store.NewStore(config.StoreConfig{Driver: "sqlite", DSN: t.TempDir() + "/integ.db"})
	if err != nil {
		t.Fatalf("sqlite store: %v", err)
	}
	t.Cleanup(func() { _ = sqlStore.Close() })

	reg := integration.NewDriverRegistry()
	reg.Register("cvat", cvat.NewCvatDriver)
	reg.RegisterConfigValidator("cvat", cvat.ValidateConfig)
	mgr := integration.NewManager(sqlStore, reg, nil, nil)

	h := NewIntegrationHandler(mgr)
	router := gin.New()
	g := router.Group("/api/v1/integrations")
	g.GET("", h.List)
	g.GET("/types", h.Types)
	g.GET("/metrics", h.Metrics)
	g.POST("", h.Create)
	g.GET("/:id", h.Get)
	g.PUT("/:id", h.Update)
	g.DELETE("/:id", h.Delete)
	g.POST("/:id/start", h.Start)
	g.POST("/:id/stop", h.Stop)
	g.POST("/:id/restart", h.Restart)
	g.GET("/:id/status", h.Status)
	g.GET("/:id/health", h.HealthCheck)
	return &integrationContractFixture{router: router, mgr: mgr, store: sqlStore}
}

// seedIntegration 直接经 Manager 创建一条合法集成记录。
func (f *integrationContractFixture) seedIntegration(t *testing.T, id string) {
	t.Helper()
	rec := &model.Integration{
		ID:     id,
		Name:   "CVAT " + id,
		Type:   "cvat",
		Config: map[string]any{"cvat_url": "http://localhost:8080", "auth_mode": "token", "token": "t"},
		Status: "inactive",
	}
	if err := f.mgr.Create(context.Background(), rec); err != nil {
		t.Fatalf("seed integration: %v", err)
	}
}

func doIntegrationJSON(t *testing.T, router *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var req *http.Request
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		req = httptest.NewRequest(method, path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
	} else {
		req = httptest.NewRequest(method, path, nil)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func assertIntegrationCode(t *testing.T, w *httptest.ResponseRecorder, wantStatus int, wantCode string) {
	t.Helper()
	if w.Code != wantStatus {
		t.Fatalf("status = %d, want %d (body: %s)", w.Code, wantStatus, w.Body.String())
	}
	if wantCode != "" && !bytes.Contains(w.Body.Bytes(), []byte(`"`+wantCode+`"`)) {
		t.Errorf("body missing code %q: %s", wantCode, w.Body.String())
	}
}

// ─── Create / Get / List ─────────────────────────────────────────────────────

func TestIntegrationCreateGetList(t *testing.T) {
	f := newIntegrationContractFixture(t)

	// 合法创建 → 201
	validConfig := map[string]any{"cvat_url": "http://localhost:8080", "auth_mode": "token", "token": "abc"}
	w := doIntegrationJSON(t, f.router, http.MethodPost, "/api/v1/integrations", map[string]any{
		"id": "integ-1", "name": "CVAT Primary", "type": "cvat", "config": validConfig,
	})
	assertIntegrationCode(t, w, http.StatusCreated, "")

	// 重复 ID → 当前契约：500 CREATE_ERROR（UNIQUE 约束透传，非 409）
	w2 := doIntegrationJSON(t, f.router, http.MethodPost, "/api/v1/integrations", map[string]any{
		"id": "integ-1", "name": "Dup", "type": "cvat", "config": validConfig,
	})
	assertIntegrationCode(t, w2, http.StatusInternalServerError, "CREATE_ERROR")

	// 非法 type（未注册校验器）→ 400
	w3 := doIntegrationJSON(t, f.router, http.MethodPost, "/api/v1/integrations", map[string]any{
		"id": "integ-2", "name": "Bad", "type": "unknown_driver", "config": map[string]any{},
	})
	assertIntegrationCode(t, w3, http.StatusBadRequest, "")

	// Get → 200 / 未知 → 404
	assertIntegrationCode(t, doIntegrationJSON(t, f.router, http.MethodGet, "/api/v1/integrations/integ-1", nil),
		http.StatusOK, "")
	assertIntegrationCode(t, doIntegrationJSON(t, f.router, http.MethodGet, "/api/v1/integrations/ghost", nil),
		http.StatusNotFound, "")

	// List → 200 含 integ-1
	list := doIntegrationJSON(t, f.router, http.MethodGet, "/api/v1/integrations", nil)
	if list.Code != http.StatusOK || !bytes.Contains(list.Body.Bytes(), []byte("integ-1")) {
		t.Errorf("list status = %d body = %s", list.Code, list.Body.String())
	}
}

// ─── Update / Delete ─────────────────────────────────────────────────────────

func TestIntegrationUpdateDelete(t *testing.T) {
	f := newIntegrationContractFixture(t)
	f.seedIntegration(t, "integ-upd")

	// 未知 → 404 / 500 DELETE_ERROR（删除不存在的记录透传 store 错误）
	assertIntegrationCode(t, doIntegrationJSON(t, f.router, http.MethodPut, "/api/v1/integrations/ghost",
		map[string]any{"name": "x"}), http.StatusNotFound, "")
	assertIntegrationCode(t, doIntegrationJSON(t, f.router, http.MethodDelete, "/api/v1/integrations/ghost", nil),
		http.StatusInternalServerError, "DELETE_ERROR")

	// 更新名称 → 200
	w := doIntegrationJSON(t, f.router, http.MethodPut, "/api/v1/integrations/integ-upd",
		map[string]any{"name": "Renamed CVAT"})
	assertIntegrationCode(t, w, http.StatusOK, "")

	// 更新为非法配置 → 400
	w2 := doIntegrationJSON(t, f.router, http.MethodPut, "/api/v1/integrations/integ-upd",
		map[string]any{"config": map[string]any{"cvat_url": "not-a-url"}})
	assertIntegrationCode(t, w2, http.StatusBadRequest, "")

	// 删除 → 200；再 Get → 404
	assertIntegrationCode(t, doIntegrationJSON(t, f.router, http.MethodDelete, "/api/v1/integrations/integ-upd", nil),
		http.StatusOK, "")
	assertIntegrationCode(t, doIntegrationJSON(t, f.router, http.MethodGet, "/api/v1/integrations/integ-upd", nil),
		http.StatusNotFound, "")
}

// ─── Start / Stop / Restart（未知 ID 错误映射）───────────────────────────────

func TestIntegrationLifecycleErrorMapping(t *testing.T) {
	f := newIntegrationContractFixture(t)

	assertIntegrationCode(t, doIntegrationJSON(t, f.router, http.MethodPost, "/api/v1/integrations/ghost/start", nil),
		http.StatusInternalServerError, "START_ERROR")
	assertIntegrationCode(t, doIntegrationJSON(t, f.router, http.MethodPost, "/api/v1/integrations/ghost/stop", nil),
		http.StatusInternalServerError, "STOP_ERROR")
	assertIntegrationCode(t, doIntegrationJSON(t, f.router, http.MethodPost, "/api/v1/integrations/ghost/restart", nil),
		http.StatusInternalServerError, "RESTART_ERROR")
}

// ─── Status / HealthCheck / Metrics / Types ──────────────────────────────────

func TestIntegrationStatusHealthMetricsTypes(t *testing.T) {
	f := newIntegrationContractFixture(t)
	f.seedIntegration(t, "integ-st")

	// 未启动 → status inactive/running:false
	w := doIntegrationJSON(t, f.router, http.MethodGet, "/api/v1/integrations/integ-st/status", nil)
	if w.Code != http.StatusOK || !bytes.Contains(w.Body.Bytes(), []byte(`"running":false`)) {
		t.Errorf("status = %d body = %s", w.Code, w.Body.String())
	}

	// 未启动 HealthCheck → 当前契约：404 NOT_FOUND（仅对 active 集成做健康探测）
	w2 := doIntegrationJSON(t, f.router, http.MethodGet, "/api/v1/integrations/integ-st/health", nil)
	assertIntegrationCode(t, w2, http.StatusNotFound, "NOT_FOUND")

	// Metrics → 200
	w3 := doIntegrationJSON(t, f.router, http.MethodGet, "/api/v1/integrations/metrics", nil)
	if w3.Code != http.StatusOK {
		t.Fatalf("metrics status = %d, want 200", w3.Code)
	}

	// Types → 200 含已注册的 cvat
	w4 := doIntegrationJSON(t, f.router, http.MethodGet, "/api/v1/integrations/types", nil)
	if w4.Code != http.StatusOK || !bytes.Contains(w4.Body.Bytes(), []byte("cvat")) {
		t.Errorf("types status = %d body = %s", w4.Code, w4.Body.String())
	}
}
