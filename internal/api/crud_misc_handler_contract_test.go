package api

// ============================================================================
// Q6-T05 独立 CRUD handler 收口：rule / action / profile / logs
// （rule_handler.go 12.5%、action_handler.go 9.9%、profile_handler.go 36.5%、
//   logs.go 31.9% → 定向提升）
//
// Oracle（HTTP 可见契约，非实现细节）：
//   - Rules：创建 → 201；校验失败 → 400 INVALID_RULE；列表/详情 → 200/404；
//     更新 → 200；删除 → 200；关联/解除关联场景 → 200；列场景 → 200
//   - Actions：创建 → 201；校验失败 → 400 INVALID_ACTION；详情 → 200/404；
//     更新 → 200；删除 → 200
//   - Profiles：保存 → 200 {name}；缺 name → 400 INVALID_PROFILE；
//     详情 → 200/404；列表 → 200；删除 → 200
//   - Logs：/api/v1/logs → 200（stdout 源返回空行列表，确定性）
// ============================================================================

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
)

// ─── 测试装配 ────────────────────────────────────────────────────────────────

func newMiscCRUDRouter(t *testing.T) (*gin.Engine, store.Store) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	sqlStore, err := store.NewStore(config.StoreConfig{Driver: "sqlite", DSN: t.TempDir() + "/misc.db"})
	if err != nil {
		t.Fatalf("sqlite store: %v", err)
	}
	t.Cleanup(func() { _ = sqlStore.Close() })

	cfg := &config.Config{
		Server:  config.ServerConfig{Mode: gin.TestMode, JWTSecret: "misc-secret"},
		Channel: config.ChannelConfig{FrameQueueSize: 4},
		AI:      config.AIConfig{Models: map[string]config.ModelConfig{}},
	}
	h := NewHandler(cfg, nil, nil, nil, sqlStore, nil, nil)

	router := gin.New()
	api := router.Group("/api/v1")
	api.GET("/logs", h.GetLogs)

	rules := api.Group("/rules")
	rules.POST("", h.CreateRule)
	rules.GET("", h.ListRules)
	rules.GET("/:rid", h.GetRule)
	rules.PUT("/:rid", h.UpdateRule)
	rules.DELETE("/:rid", h.DeleteRule)
	rules.POST("/:rid/scenarios/:sid", h.AssociateRuleScenario)
	rules.DELETE("/:rid/scenarios/:sid", h.DissociateRuleScenario)
	rules.GET("/:rid/scenarios", h.ListRuleScenarios)

	actions := api.Group("/actions")
	actions.POST("", h.CreateAction)
	actions.GET("", h.ListActions)
	actions.GET("/:aid", h.GetAction)
	actions.PUT("/:aid", h.UpdateAction)
	actions.DELETE("/:aid", h.DeleteAction)
	actions.POST("/:aid/scenarios/:sid", h.AssociateActionScenario)
	actions.DELETE("/:aid/scenarios/:sid", h.DissociateActionScenario)
	actions.GET("/:aid/scenarios", h.ListActionScenarios)

	api.GET("/profiles", h.ListProfiles)
	api.POST("/profiles", h.SaveProfile)
	api.GET("/profiles/:name", h.GetProfile)
	api.DELETE("/profiles/:name", h.DeleteProfile)
	return router, sqlStore
}

func doMiscJSON(t *testing.T, router *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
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

func assertMiscCode(t *testing.T, w *httptest.ResponseRecorder, wantStatus int, wantCode string) {
	t.Helper()
	if w.Code != wantStatus {
		t.Fatalf("status = %d, want %d (body: %s)", w.Code, wantStatus, w.Body.String())
	}
	if wantCode != "" && !bytes.Contains(w.Body.Bytes(), []byte(`"`+wantCode+`"`)) {
		t.Errorf("body missing code %q: %s", wantCode, w.Body.String())
	}
}

// ─── Rules ───────────────────────────────────────────────────────────────────

func TestMiscRulesCRUD(t *testing.T) {
	router, st := newMiscCRUDRouter(t)
	const base = "/api/v1/rules"

	validRule := map[string]any{
		"id": "r-1", "name": "Intrusion", "enabled": true,
		"trigger": map[string]any{"event": "enter_region"},
		"then":    []map[string]any{{"action": "notify"}},
	}

	// 创建 → 201
	assertMiscCode(t, doMiscJSON(t, router, http.MethodPost, base, validRule), http.StatusCreated, "")

	// 校验失败（缺 then）→ 400 INVALID_RULE
	assertMiscCode(t, doMiscJSON(t, router, http.MethodPost, base, map[string]any{
		"id": "r-2", "name": "No Then", "trigger": map[string]any{"event": "x"},
	}), http.StatusBadRequest, "INVALID_RULE")

	// 列表 → 200；详情 → 200/404
	assertMiscCode(t, doMiscJSON(t, router, http.MethodGet, base, nil), http.StatusOK, "")
	assertMiscCode(t, doMiscJSON(t, router, http.MethodGet, base+"/r-1", nil), http.StatusOK, "")
	assertMiscCode(t, doMiscJSON(t, router, http.MethodGet, base+"/ghost", nil), http.StatusNotFound, "")

	// 更新 → 200
	assertMiscCode(t, doMiscJSON(t, router, http.MethodPut, base+"/r-1", map[string]any{
		"id": "r-1", "name": "Intrusion v2",
		"trigger": map[string]any{"event": "enter_region"},
		"then":    []map[string]any{{"action": "notify"}},
	}), http.StatusOK, "updated")

	// 场景关联（需先经 store 预置场景满足 FK）→ 200；列场景 → 200；解除关联 → 200
	if err := st.CreateScenario(t.Context(), &model.Scenario{ID: "sc-x", Name: "Misc Scenario"}); err != nil {
		t.Fatalf("seed scenario: %v", err)
	}
	assertMiscCode(t, doMiscJSON(t, router, http.MethodPost, base+"/r-1/scenarios/sc-x", nil), http.StatusOK, "")
	assertMiscCode(t, doMiscJSON(t, router, http.MethodGet, base+"/r-1/scenarios", nil), http.StatusOK, "")
	assertMiscCode(t, doMiscJSON(t, router, http.MethodDelete, base+"/r-1/scenarios/sc-x", nil), http.StatusOK, "")

	// 删除 → 200
	assertMiscCode(t, doMiscJSON(t, router, http.MethodDelete, base+"/r-1", nil), http.StatusOK, "deleted")
}

// ─── Actions ─────────────────────────────────────────────────────────────────

// seedMiscScenario 已内联（直接经 store 预置场景记录）。
func TestMiscActionsCRUD(t *testing.T) {
	router, _ := newMiscCRUDRouter(t)
	const base = "/api/v1/actions"

	// 创建 → 201
	assertMiscCode(t, doMiscJSON(t, router, http.MethodPost, base, map[string]any{
		"id": "a-1", "name": "Notify", "type": "notification",
	}), http.StatusCreated, "")

	// 校验失败（缺 type）→ 400 INVALID_ACTION
	assertMiscCode(t, doMiscJSON(t, router, http.MethodPost, base, map[string]any{
		"id": "a-2", "name": "No Type",
	}), http.StatusBadRequest, "INVALID_ACTION")

	// 详情 → 200/404
	assertMiscCode(t, doMiscJSON(t, router, http.MethodGet, base+"/a-1", nil), http.StatusOK, "")
	assertMiscCode(t, doMiscJSON(t, router, http.MethodGet, base+"/ghost", nil), http.StatusNotFound, "")

	// 更新 → 200
	assertMiscCode(t, doMiscJSON(t, router, http.MethodPut, base+"/a-1", map[string]any{
		"id": "a-1", "name": "Notify v2", "type": "notification",
	}), http.StatusOK, "updated")

	// 删除 → 200
	assertMiscCode(t, doMiscJSON(t, router, http.MethodDelete, base+"/a-1", nil), http.StatusOK, "deleted")
}

// TestMiscActionScenarioAssoc 动作-场景关联契约：关联 → 200；列表包含 sid；
// 解除 → 200；未关联动作 → 500 ASSOCIATE_FAILED。
func TestMiscActionScenarioAssoc(t *testing.T) {
	router, st := newMiscCRUDRouter(t)
	const base = "/api/v1/actions"

	// 种子场景（关联表外键需要）
	if err := st.CreateScenario(context.Background(), &model.Scenario{ID: "sc-a", Name: "Assoc", Status: "active"}); err != nil {
		t.Fatalf("seed scenario: %v", err)
	}

	// 创建动作 → 201
	assertMiscCode(t, doMiscJSON(t, router, http.MethodPost, base, map[string]any{
		"id": "a-9", "name": "Assoc Action", "type": "notification",
	}), http.StatusCreated, "")

	// 关联 → 200
	assertMiscCode(t, doMiscJSON(t, router, http.MethodPost, base+"/a-9/scenarios/sc-a", nil),
		http.StatusOK, "associated")

	// 列表 → 200 且包含 sc-a
	w := doMiscJSON(t, router, http.MethodGet, base+"/a-9/scenarios", nil)
	assertMiscCode(t, w, http.StatusOK, "")
	if !bytes.Contains(w.Body.Bytes(), []byte("sc-a")) {
		t.Errorf("scenario list missing sc-a: %s", w.Body.String())
	}

	// 解除 → 200；再次列表为空数组
	assertMiscCode(t, doMiscJSON(t, router, http.MethodDelete, base+"/a-9/scenarios/sc-a", nil),
		http.StatusOK, "dissociated")
	w = doMiscJSON(t, router, http.MethodGet, base+"/a-9/scenarios", nil)
	assertMiscCode(t, w, http.StatusOK, "")
	if !bytes.Contains(w.Body.Bytes(), []byte("[]")) {
		t.Errorf("scenario list should be empty: %s", w.Body.String())
	}

	// 关联未知动作 → 500 ASSOCIATE_FAILED
	assertMiscCode(t, doMiscJSON(t, router, http.MethodPost, base+"/ghost/scenarios/sc-a", nil),
		http.StatusInternalServerError, "ASSOCIATE_FAILED")
}

// ─── Profiles ────────────────────────────────────────────────────────────────

func TestMiscProfilesCRUD(t *testing.T) {
	router, _ := newMiscCRUDRouter(t)
	const base = "/api/v1/profiles"

	// 保存 → 200 {name}
	assertMiscCode(t, doMiscJSON(t, router, http.MethodPost, base, map[string]any{
		"name": "p-1", "model_key": "m1",
		"pipeline": map[string]any{"stages": []map[string]any{{"name": "decode", "enabled": true}}},
	}), http.StatusOK, "p-1")

	// 缺 name → 400 INVALID_PROFILE
	assertMiscCode(t, doMiscJSON(t, router, http.MethodPost, base, map[string]any{"model_key": "m1"}),
		http.StatusBadRequest, "INVALID_PROFILE")

	// 详情 → 200/404
	assertMiscCode(t, doMiscJSON(t, router, http.MethodGet, base+"/p-1", nil), http.StatusOK, "")
	assertMiscCode(t, doMiscJSON(t, router, http.MethodGet, base+"/ghost", nil), http.StatusNotFound, "")

	// 列表 → 200 含 p-1
	list := doMiscJSON(t, router, http.MethodGet, base, nil)
	assertMiscCode(t, list, http.StatusOK, "")
	if !bytes.Contains(list.Body.Bytes(), []byte("p-1")) {
		t.Errorf("profiles list missing p-1: %s", list.Body.String())
	}

	// 删除 → 200
	assertMiscCode(t, doMiscJSON(t, router, http.MethodDelete, base+"/p-1", nil), http.StatusOK, "")
}

// TestResolveLogView logs.go 视图解析契约（纯函数直测）：stdout 源、
// 非轮转日期告警、轮转最新/指定/缺失/无文件四分支、日期文件名解析。
func TestResolveLogView(t *testing.T) {
	// stdout → warning
	v, err := resolveLogView(&config.LoggingConfig{Output: "stdout"}, "")
	if err != nil || v.Source != "stdout" || v.Warning == "" {
		t.Errorf("stdout view = %+v, err %v", v, err)
	}

	// 非轮转：请求日期 → 告警；无日期 → ActiveFile
	v, err = resolveLogView(&config.LoggingConfig{Output: filepath.Join(t.TempDir(), "app.log")}, "2026-09-01")
	if err != nil || v.Warning == "" {
		t.Errorf("non-rotate dated view = %+v, err %v", v, err)
	}
	v, err = resolveLogView(&config.LoggingConfig{Output: filepath.Join(t.TempDir(), "app.log")}, "")
	if err != nil || v.ActiveFile == "" || v.Warning != "" {
		t.Errorf("non-rotate plain view = %+v, err %v", v, err)
	}

	// 轮转：两个日期文件 → 默认选最新
	dir := t.TempDir()
	for name, content := range map[string]string{
		"app-20260901.log": "old", "app-20260902.log": "new", "ignore.txt": "x",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("seed %s: %v", name, err)
		}
	}
	active := filepath.Join(dir, "app.log")

	v, err = resolveLogView(&config.LoggingConfig{Output: active, RotateDaily: true}, "")
	if err != nil || v.Source != "app-20260902.log" || v.SelectedDate != "2026-09-02" || len(v.AvailableDates) != 2 {
		t.Errorf("rotate latest view = %+v, err %v", v, err)
	}

	// 指定存在日期 → 命中
	v, err = resolveLogView(&config.LoggingConfig{Output: active, RotateDaily: true}, "2026-09-01")
	if err != nil || v.SelectedDate != "2026-09-01" || v.ActiveFile == "" {
		t.Errorf("rotate chosen view = %+v, err %v", v, err)
	}

	// 指定不存在日期 → 告警
	v, err = resolveLogView(&config.LoggingConfig{Output: active, RotateDaily: true}, "2026-01-01")
	if err != nil || v.Warning == "" || v.SelectedDate != "2026-01-01" {
		t.Errorf("rotate missing view = %+v, err %v", v, err)
	}

	// 轮转开启但无文件 → 告警
	v, err = resolveLogView(&config.LoggingConfig{Output: filepath.Join(t.TempDir(), "none.log"), RotateDaily: true}, "")
	if err != nil || v.Warning == "" {
		t.Errorf("rotate empty view = %+v, err %v", v, err)
	}

	// 日期文件名解析：非法长度/非法日期/前缀不匹配
	if _, ok := parseLogDateFromName("app-2026090.log", "app", ".log"); ok {
		t.Error("short date should not parse")
	}
	if _, ok := parseLogDateFromName("app-20260999.log", "app", ".log"); ok {
		t.Error("invalid date should not parse")
	}
	if _, ok := parseLogDateFromName("other-20260901.log", "app", ".log"); ok {
		t.Error("wrong prefix should not parse")
	}
}

// ─── Logs ────────────────────────────────────────────────────────────────────

func TestMiscGetLogsStdoutSource(t *testing.T) {
	router, _ := newMiscCRUDRouter(t)

	w := doMiscJSON(t, router, http.MethodGet, "/api/v1/logs", nil)
	assertMiscCode(t, w, http.StatusOK, "")
	if !bytes.Contains(w.Body.Bytes(), []byte(`"lines":[]`)) || !bytes.Contains(w.Body.Bytes(), []byte(`"total":0`)) {
		t.Errorf("logs body = %s, want 空 lines + total 0", w.Body.String())
	}

	// 带 tail/search/level 参数不 panic，返回同形状
	w2 := doMiscJSON(t, router, http.MethodGet, "/api/v1/logs?tail=50&search=x&level=info", nil)
	assertMiscCode(t, w2, http.StatusOK, "")
}
