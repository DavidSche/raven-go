package api

// ============================================================================
// Q6-T05 scenario_handler.go 契约测试（0.7% → 定向收口）
//
// Oracle（HTTP 可见契约，非实现细节）：
//   - Scenario CRUD：非法 JSON → 400；未知 ID → 404；创建 → 201；
//     列表 → 200 items；更新 → 200；删除 → 200
//   - Deploy/Stop：失败（未知/校验不过）→ 400 DEPLOY_FAILED / STOP_FAILED
//   - GetScenarioStatus：存在 → 200；未知 → 404
//   - SpatialAssets / Rules / Actions（场景域）：创建 → 201；列表 → 200；
//     规则校验失败 → 400 INVALID_RULE / INVALID_ACTION
//   - QuickROI：入参非法 → 500 QUICK_ADD_FAILED；合法 + 预置通道 → 200；
//     EnsureBuiltinScenario → 200（幂等）
//   - ListProfiles / ListModels → 200
// ============================================================================

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/DavidSche/raven-go/internal/channel"
	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/scenario"
	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
)

// ─── 测试装配 ────────────────────────────────────────────────────────────────

type scenarioHandlerFixture struct {
	router *gin.Engine
	mgr    *scenario.Manager
	store  store.Store
}

func newScenarioHandlerFixture(t *testing.T) *scenarioHandlerFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)

	cfg := &config.Config{Pipeline: &config.PipelineConfig{}, Channel: config.ChannelConfig{FrameQueueSize: 4}}
	chMgr := channel.NewManager(&channel.ChannelConfig{FrameQueueSize: 4})

	sqlStore, err := store.NewStore(config.StoreConfig{Driver: "sqlite", DSN: t.TempDir() + "/scenario.db"})
	if err != nil {
		t.Fatalf("sqlite store: %v", err)
	}
	t.Cleanup(func() { _ = sqlStore.Close() })

	mgr := scenario.NewManager(sqlStore, chMgr, cfg)
	h := NewScenarioHandlerWithManager(mgr, cfg)

	router := gin.New()
	scenarios := router.Group("/api/v1/scenarios")
	scenarios.POST("", h.CreateScenario)
	scenarios.GET("", h.ListScenarios)
	scenarios.GET("/:id", h.GetScenario)
	scenarios.PUT("/:id", h.UpdateScenario)
	scenarios.DELETE("/:id", h.DeleteScenario)
	scenarios.POST("/:id/deploy", h.DeployScenario)
	scenarios.POST("/:id/stop", h.StopScenario)
	scenarios.GET("/:id/status", h.GetScenarioStatus)
	scenarios.GET("/profiles", h.ListProfiles)
	scenarios.GET("/models", h.ListModels)

	spatialAssets := scenarios.Group("/:id/spatial-assets")
	spatialAssets.POST("", h.CreateSpatialAsset)
	spatialAssets.GET("", h.ListSpatialAssets)
	spatialAssets.PUT("/:aid", h.UpdateSpatialAsset)
	spatialAssets.DELETE("/:aid", h.DeleteSpatialAsset)

	scenarioRules := scenarios.Group("/:id/rules")
	scenarioRules.POST("", h.CreateRule)
	scenarioRules.GET("", h.ListRules)
	scenarioRules.PUT("/:rid", h.UpdateRule)
	scenarioRules.DELETE("/:rid", h.DeleteRule)

	scenarioActions := scenarios.Group("/:id/actions")
	scenarioActions.POST("", h.CreateAction)
	scenarioActions.GET("", h.ListActions)
	scenarioActions.PUT("/:aid", h.UpdateAction)
	scenarioActions.DELETE("/:aid", h.DeleteAction)

	quickROI := scenarios.Group("/quick-roi")
	quickROI.POST("/:channelId", h.QuickAddROI)
	quickROI.DELETE("/:channelId/:roiId", h.QuickRemoveROI)
	quickROI.GET("/:channelId/ensure", h.EnsureBuiltinScenario)

	return &scenarioHandlerFixture{router: router, mgr: mgr, store: sqlStore}
}

func doScenarioRequest(t *testing.T, router *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var req *http.Request
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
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

func assertScenarioCode(t *testing.T, w *httptest.ResponseRecorder, wantStatus int, wantCode string) {
	t.Helper()
	if w.Code != wantStatus {
		t.Fatalf("status = %d, want %d (body: %s)", w.Code, wantStatus, w.Body.String())
	}
	if wantCode == "" {
		return
	}
	if !bytes.Contains(w.Body.Bytes(), []byte(`"`+wantCode+`"`)) {
		t.Errorf("body missing code %q: %s", wantCode, w.Body.String())
	}
}

// seedChannelRecord 预置一条通道记录（quick-roi 依赖 store 中的通道 Profile）。
func (f *scenarioHandlerFixture) seedChannelRecord(t *testing.T, id string) {
	t.Helper()
	rec := &model.ChannelRecord{ID: id, Source: "file://test.mp4", Status: "online"}
	if err := f.store.SaveChannel(context.Background(), rec); err != nil {
		t.Fatalf("save channel record: %v", err)
	}
	// EnsureBuiltinScenario 依通道 Profile 解析绑定；部署校验要求绑定或
	// Profile 提供 ModelKey，且模型已在模型管理中注册并启用。
	profile := &model.ProfileRecord{Name: "person_detect", ModelKey: "m1"}
	if err := f.store.SaveProfile(context.Background(), profile); err != nil {
		t.Fatalf("save profile: %v", err)
	}
	mdl := &model.ModelRecord{ID: "m1", Type: "detection", ModelPath: "models/m1.onnx", Enabled: true}
	if err := f.store.SaveModel(context.Background(), mdl); err != nil {
		t.Fatalf("save model: %v", err)
	}
}

// ─── Scenario CRUD ───────────────────────────────────────────────────────────

func TestScenarioCRUDContract(t *testing.T) {
	f := newScenarioHandlerFixture(t)
	const base = "/api/v1/scenarios"

	// 创建 → 201
	created := doScenarioRequest(t, f.router, http.MethodPost, base, map[string]any{
		"id": "sc-1", "name": "Test Scenario", "status": "draft",
	})
	assertScenarioCode(t, created, http.StatusCreated, "")

	// 非法 JSON → 400
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, base, bytes.NewReader([]byte(`{bad`)))
	req.Header.Set("Content-Type", "application/json")
	f.router.ServeHTTP(w, req)
	assertScenarioCode(t, w, http.StatusBadRequest, "BAD_REQUEST")

	// 列表 → 200 且包含刚创建的场景
	list := doScenarioRequest(t, f.router, http.MethodGet, base, nil)
	assertScenarioCode(t, list, http.StatusOK, "")
	if !bytes.Contains(list.Body.Bytes(), []byte("sc-1")) {
		t.Errorf("list body missing sc-1: %s", list.Body.String())
	}

	// 获取 → 200 / 未知 → 404
	get := doScenarioRequest(t, f.router, http.MethodGet, base+"/sc-1", nil)
	assertScenarioCode(t, get, http.StatusOK, "")
	getMissing := doScenarioRequest(t, f.router, http.MethodGet, base+"/sc-ghost", nil)
	assertScenarioCode(t, getMissing, http.StatusNotFound, "NOT_FOUND")

	// 更新 → 200；未知 → 404；非法 JSON → 400
	update := doScenarioRequest(t, f.router, http.MethodPut, base+"/sc-1", map[string]any{
		"name": "Renamed", "tags": []string{"demo"},
	})
	assertScenarioCode(t, update, http.StatusOK, "updated")
	updateMissing := doScenarioRequest(t, f.router, http.MethodPut, base+"/sc-ghost", map[string]any{"name": "x"})
	assertScenarioCode(t, updateMissing, http.StatusNotFound, "NOT_FOUND")
	updateBad := doScenarioRequest(t, f.router, http.MethodPut, base+"/sc-1", map[string]any{"channel_bindings": "oops"})
	assertScenarioCode(t, updateBad, http.StatusBadRequest, "BAD_REQUEST")

	// 删除 → 200；重复删除不存在资源 → 404（幂等清理路径，不得伪装成 500）
	del := doScenarioRequest(t, f.router, http.MethodDelete, base+"/sc-1", nil)
	assertScenarioCode(t, del, http.StatusOK, "deleted")
	delMissing := doScenarioRequest(t, f.router, http.MethodDelete, base+"/sc-ghost", nil)
	assertScenarioCode(t, delMissing, http.StatusNotFound, "NOT_FOUND")
}

// ─── Deploy / Stop / Status ──────────────────────────────────────────────────

func TestScenarioDeployStopStatusContract(t *testing.T) {
	f := newScenarioHandlerFixture(t)
	const base = "/api/v1/scenarios"

	doScenarioRequest(t, f.router, http.MethodPost, base, map[string]any{
		"id": "sc-dep", "name": "Deploy Me", "status": "draft",
	})

	// 未知场景 deploy → 400 DEPLOY_FAILED
	assertScenarioCode(t, doScenarioRequest(t, f.router, http.MethodPost, base+"/sc-ghost/deploy", nil),
		http.StatusBadRequest, "DEPLOY_FAILED")
	// 未知场景 stop → 400 STOP_FAILED
	assertScenarioCode(t, doScenarioRequest(t, f.router, http.MethodPost, base+"/sc-ghost/stop", nil),
		http.StatusBadRequest, "STOP_FAILED")

	// 存在但无 channel bindings → deploy 校验失败 → 400
	assertScenarioCode(t, doScenarioRequest(t, f.router, http.MethodPost, base+"/sc-dep/deploy", nil),
		http.StatusBadRequest, "DEPLOY_FAILED")

	// status：存在 → 200；未知 → 404
	status := doScenarioRequest(t, f.router, http.MethodGet, base+"/sc-dep/status", nil)
	assertScenarioCode(t, status, http.StatusOK, "")
	statusMissing := doScenarioRequest(t, f.router, http.MethodGet, base+"/sc-ghost/status", nil)
	assertScenarioCode(t, statusMissing, http.StatusNotFound, "NOT_FOUND")
}

// ─── SpatialAssets ───────────────────────────────────────────────────────────

func TestScenarioSpatialAssetsContract(t *testing.T) {
	f := newScenarioHandlerFixture(t)
	// FK 约束：空间资源挂在已存在的场景下
	doScenarioRequest(t, f.router, http.MethodPost, "/api/v1/scenarios", map[string]any{
		"id": "sc-asset", "name": "Asset Host", "status": "draft",
	})
	const base = "/api/v1/scenarios/sc-asset/spatial-assets"

	// 创建 → 201
	created := doScenarioRequest(t, f.router, http.MethodPost, base, map[string]any{
		"id": "zone-1", "name": "Intrusion Zone", "type": "polygon",
		"points": []map[string]float64{{"x": 0, "y": 0}, {"x": 1, "y": 0}, {"x": 1, "y": 1}},
	})
	assertScenarioCode(t, created, http.StatusCreated, "")

	// 非法 JSON → 400
	bad := doScenarioRequest(t, f.router, http.MethodPost, base, map[string]any{"points": "oops"})
	assertScenarioCode(t, bad, http.StatusBadRequest, "BAD_REQUEST")

	// 列表 → 200 且含 zone-1
	list := doScenarioRequest(t, f.router, http.MethodGet, base, nil)
	assertScenarioCode(t, list, http.StatusOK, "")
	if !bytes.Contains(list.Body.Bytes(), []byte("zone-1")) {
		t.Errorf("list missing zone-1: %s", list.Body.String())
	}

	// 更新 → 200
	update := doScenarioRequest(t, f.router, http.MethodPut, base+"/zone-1", map[string]any{
		"id": "zone-1", "name": "Renamed Zone", "type": "polygon",
		"points": []map[string]float64{{"x": 0, "y": 0}, {"x": 2, "y": 0}, {"x": 2, "y": 2}},
	})
	assertScenarioCode(t, update, http.StatusOK, "")

	// 删除 → 200
	del := doScenarioRequest(t, f.router, http.MethodDelete, base+"/zone-1", nil)
	assertScenarioCode(t, del, http.StatusOK, "")
}

// ─── Rules / Actions（场景域）────────────────────────────────────────────────

func TestScenarioRulesContract(t *testing.T) {
	f := newScenarioHandlerFixture(t)
	// FK 约束：规则关联到已存在的场景
	doScenarioRequest(t, f.router, http.MethodPost, "/api/v1/scenarios", map[string]any{
		"id": "sc-rule", "name": "Rule Host", "status": "draft",
	})
	const base = "/api/v1/scenarios/sc-rule/rules"

	validRule := map[string]any{
		"id": "rule-1", "name": "Intrusion", "enabled": true,
		"trigger": map[string]any{"event": "enter_region", "roi_refs": []string{"zone-1"}},
		"then":    []map[string]any{{"action": "notify"}},
	}

	// 创建 → 201
	assertScenarioCode(t, doScenarioRequest(t, f.router, http.MethodPost, base, validRule),
		http.StatusCreated, "")

	// 校验失败（缺 trigger.event）→ 400 INVALID_RULE
	assertScenarioCode(t, doScenarioRequest(t, f.router, http.MethodPost, base, map[string]any{
		"id": "rule-2", "name": "No Event", "trigger": map[string]any{},
		"then": []map[string]any{{"action": "notify"}},
	}), http.StatusBadRequest, "INVALID_RULE")

	// 非法 JSON → 400
	assertScenarioCode(t, doScenarioRequest(t, f.router, http.MethodPost, base, map[string]any{"then": 1}),
		http.StatusBadRequest, "BAD_REQUEST")

	// 列表 → 200 含 rule-1
	list := doScenarioRequest(t, f.router, http.MethodGet, base, nil)
	assertScenarioCode(t, list, http.StatusOK, "")
	if !bytes.Contains(list.Body.Bytes(), []byte("rule-1")) {
		t.Errorf("rules list missing rule-1: %s", list.Body.String())
	}

	// 更新 → 200（独立 body，避免复用已发送 map 的别名问题）
	assertScenarioCode(t, doScenarioRequest(t, f.router, http.MethodPut, base+"/rule-1", map[string]any{
		"id": "rule-1", "name": "Intrusion v2", "enabled": true,
		"trigger": map[string]any{"event": "enter_region"},
		"then":    []map[string]any{{"action": "notify"}},
	}), http.StatusOK, "updated")

	// 删除 → 200（幂等解除关联 + GC）
	assertScenarioCode(t, doScenarioRequest(t, f.router, http.MethodDelete, base+"/rule-1", nil),
		http.StatusOK, "dissociated")
}

func TestScenarioActionsContract(t *testing.T) {
	f := newScenarioHandlerFixture(t)
	// FK 约束：动作关联到已存在的场景
	doScenarioRequest(t, f.router, http.MethodPost, "/api/v1/scenarios", map[string]any{
		"id": "sc-act", "name": "Action Host", "status": "draft",
	})
	const base = "/api/v1/scenarios/sc-act/actions"

	// 创建 → 201
	assertScenarioCode(t, doScenarioRequest(t, f.router, http.MethodPost, base, map[string]any{
		"id": "act-1", "name": "Notify", "type": "notification",
	}), http.StatusCreated, "")

	// 列表 → 200 含 act-1
	list := doScenarioRequest(t, f.router, http.MethodGet, base, nil)
	assertScenarioCode(t, list, http.StatusOK, "")
	if !bytes.Contains(list.Body.Bytes(), []byte("act-1")) {
		t.Errorf("actions list missing act-1: %s", list.Body.String())
	}

	// 更新 → 200
	assertScenarioCode(t, doScenarioRequest(t, f.router, http.MethodPut, base+"/act-1", map[string]any{
		"id": "act-1", "name": "Notify v2", "type": "notification",
	}), http.StatusOK, "updated")

	// 删除 → 200
	assertScenarioCode(t, doScenarioRequest(t, f.router, http.MethodDelete, base+"/act-1", nil),
		http.StatusOK, "")
}

// ─── QuickROI ────────────────────────────────────────────────────────────────

func TestQuickROIContract(t *testing.T) {
	f := newScenarioHandlerFixture(t)
	f.seedChannelRecord(t, "ch-qr")
	const base = "/api/v1/scenarios/quick-roi"

	// 入参非法（未知类型）→ 500 QUICK_ADD_FAILED
	assertScenarioCode(t, doScenarioRequest(t, f.router, http.MethodPost, base+"/ch-qr", map[string]any{
		"id": "roi-bad", "name": "Bad", "type": "circle",
	}), http.StatusInternalServerError, "QUICK_ADD_FAILED")

	// 合法 region ROI（3 点）→ 200，返回 scenario_id/roi_id/rule_id
	added := doScenarioRequest(t, f.router, http.MethodPost, base+"/ch-qr", map[string]any{
		"id": "roi-1", "name": "Front Zone", "type": "region", "preset": "intrusion",
		"points": []map[string]float64{{"x": 0.1, "y": 0.1}, {"x": 0.5, "y": 0.1}, {"x": 0.5, "y": 0.5}},
	})
	assertScenarioCode(t, added, http.StatusOK, "")
	for _, field := range []string{"scenario_id", "roi_id", "rule_id"} {
		if !bytes.Contains(added.Body.Bytes(), []byte(field)) {
			t.Errorf("quick add response missing %q: %s", field, added.Body.String())
		}
	}

	// EnsureBuiltinScenario → 200（幂等）
	ensure := doScenarioRequest(t, f.router, http.MethodGet, base+"/ch-qr/ensure", nil)
	assertScenarioCode(t, ensure, http.StatusOK, "")
	ensure2 := doScenarioRequest(t, f.router, http.MethodGet, base+"/ch-qr/ensure", nil)
	assertScenarioCode(t, ensure2, http.StatusOK, "")

	// QuickRemoveROI → 200
	removed := doScenarioRequest(t, f.router, http.MethodDelete, base+"/ch-qr/roi-1", nil)
	assertScenarioCode(t, removed, http.StatusOK, "roi_id")
}

// ─── Profiles / Models ───────────────────────────────────────────────────────

func TestScenarioListProfilesAndModels(t *testing.T) {
	f := newScenarioHandlerFixture(t)

	profiles := doScenarioRequest(t, f.router, http.MethodGet, "/api/v1/scenarios/profiles", nil)
	assertScenarioCode(t, profiles, http.StatusOK, "")

	models := doScenarioRequest(t, f.router, http.MethodGet, "/api/v1/scenarios/models", nil)
	assertScenarioCode(t, models, http.StatusOK, "")
}
