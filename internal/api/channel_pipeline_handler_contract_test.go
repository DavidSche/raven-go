package api

// ============================================================================
// Q6-T05 channel_handler_pipeline.go 契约测试（0% → 定向收口）
//
// Oracle（HTTP 可见契约，非实现细节）：
//   - GetPipelineStatus：未知通道 → 404 NOT_FOUND；有 detect 管线 →
//     200 {channel_id, stages, metrics}
//   - UpdatePipeline / ReloadPipeline：非法 JSON → 400 INVALID_REQUEST；
//     空 stages → 400；合法 → 200 {channel_id, stages}
//   - GetPipelineRuntime：scenarioMgr nil → 404 runtime not available；
//     未知通道 → 404 channel runtime not found；有 runtime → 200 状态快照
//   - PausePipeline / ResumePipeline：非 running 态 → 400 PAUSE_FAILED /
//     RESUME_FAILED；running 态 pause → 200（幂等成功）、resume → 200
//   - GetChannelFlow / SetChannelFlow：非法 JSON → 400；set 后 get 回读一致
// ============================================================================

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/DavidSche/raven-go/internal/channel"
	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/scenario"
	"github.com/DavidSche/raven-go/internal/store"
)

// ─── 测试装配 ────────────────────────────────────────────────────────────────

type pipelineHandlerFixture struct {
	router      *gin.Engine
	scenarioMgr *scenario.Manager
	runtime     *scenario.ChannelRuntime
}

// newPipelineHandlerFixture 构造 Handler + scenario.Manager + 通道运行时 +
// detect 任务管线（复用 runtime_lifecycle_test 的最小配置做法）。
func newPipelineHandlerFixture(t *testing.T, channelID string) *pipelineHandlerFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)

	cfg := &config.Config{Pipeline: &config.PipelineConfig{}}
	chMgr := channel.NewManager(&channel.ChannelConfig{FrameQueueSize: 4})
	if _, err := chMgr.CreateChannel(channelID, "file://test.mp4"); err != nil {
		t.Fatalf("create channel: %v", err)
	}

	sqlStore, err := store.NewStore(config.StoreConfig{Driver: "sqlite", DSN: t.TempDir() + "/pipeline.db"})
	if err != nil {
		t.Fatalf("sqlite store: %v", err)
	}
	t.Cleanup(func() { _ = sqlStore.Close() })

	scenarioMgr := scenario.NewManager(sqlStore, chMgr, cfg)
	rt := scenarioMgr.EnsureChannelRuntime(channelID)
	if rt == nil {
		t.Fatal("EnsureChannelRuntime returned nil for existing channel")
	}

	h := NewHandler(cfg, chMgr, nil, nil, sqlStore, nil, nil)
	h.SetScenarioManager(scenarioMgr)
	h.channelService = channel.NewService(chMgr, scenarioMgr, sqlStore, nil, cfg)

	router := gin.New()
	channels := router.Group("/api/v1/channels")
	channels.GET("/:id/pipeline", h.GetPipelineStatus)
	channels.PUT("/:id/pipeline", h.UpdatePipeline)
	channels.GET("/:id/pipeline/runtime", h.GetPipelineRuntime)
	channels.POST("/:id/pipeline/pause", h.PausePipeline)
	channels.POST("/:id/pipeline/resume", h.ResumePipeline)
	channels.POST("/:id/pipeline/reload", h.ReloadPipeline)
	channels.GET("/:id/flow", h.GetChannelFlow)
	channels.PUT("/:id/flow", h.SetChannelFlow)
	return &pipelineHandlerFixture{router: router, scenarioMgr: scenarioMgr, runtime: rt}
}

// seedDetectPipeline 在 runtime 上挂一个 detect 任务管线（构造器完成日志等初始化）。
func (f *pipelineHandlerFixture) seedDetectPipeline(t *testing.T, cfg *config.Config) {
	t.Helper()
	f.runtime.TaskPipelines["detect"] = scenario.NewTaskPipeline("detect", f.runtime.ChannelID, "m1", cfg)
}

func doPipelineRequest(t *testing.T, router *gin.Engine, method, path string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	var req *http.Request
	if body != nil {
		req = httptest.NewRequest(method, path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	} else {
		req = httptest.NewRequest(method, path, nil)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func decodePipelineEnvelope(t *testing.T, w *httptest.ResponseRecorder) (success bool, data map[string]any, errCode string) {
	t.Helper()
	var env struct {
		Success bool           `json:"success"`
		Data    map[string]any `json:"data"`
		Error   *struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode envelope: %v (body: %s)", err, w.Body.String())
	}
	var code string
	if env.Error != nil {
		code = env.Error.Code
	}
	return env.Success, env.Data, code
}

// ─── GetPipelineStatus / UpdatePipeline / ReloadPipeline ─────────────────────

func TestGetPipelineStatusUnknownChannel(t *testing.T) {
	f := newPipelineHandlerFixture(t, "ch-status")

	w := doPipelineRequest(t, f.router, http.MethodGet, "/api/v1/channels/ch-unknown/pipeline", nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", w.Code)
	}
	success, _, code := decodePipelineEnvelope(t, w)
	if success || code != "NOT_FOUND" {
		t.Errorf("error code = %q, want NOT_FOUND", code)
	}
}

func TestGetPipelineStatusWithDetectPipeline(t *testing.T) {
	f := newPipelineHandlerFixture(t, "ch-status")
	f.seedDetectPipeline(t, &config.Config{Pipeline: &config.PipelineConfig{}})

	w := doPipelineRequest(t, f.router, http.MethodGet, "/api/v1/channels/ch-status/pipeline", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", w.Code, w.Body.String())
	}
	success, data, code := decodePipelineEnvelope(t, w)
	if !success || code != "" {
		t.Fatalf("unexpected error: %q", code)
	}
	if data["channel_id"] != "ch-status" {
		t.Errorf("channel_id = %v, want ch-status", data["channel_id"])
	}
	if _, ok := data["stages"].([]any); !ok {
		t.Errorf("stages missing or not an array: %#v", data["stages"])
	}
	if _, ok := data["metrics"].(map[string]any); !ok {
		t.Errorf("metrics missing or not an object: %#v", data["metrics"])
	}
}

func TestUpdatePipelineValidation(t *testing.T) {
	f := newPipelineHandlerFixture(t, "ch-update")
	f.seedDetectPipeline(t, &config.Config{Pipeline: &config.PipelineConfig{}})

	// 非法 JSON → 400 INVALID_REQUEST
	w := doPipelineRequest(t, f.router, http.MethodPut, "/api/v1/channels/ch-update/pipeline", []byte(`{`))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("malformed json status = %d, want 400", w.Code)
	}
	_, _, code := decodePipelineEnvelope(t, w)
	if code != "INVALID_REQUEST" {
		t.Errorf("malformed json code = %q, want INVALID_REQUEST", code)
	}

	// 空 stages → 400
	empty, _ := json.Marshal(map[string]any{"stages": []any{}})
	w2 := doPipelineRequest(t, f.router, http.MethodPut, "/api/v1/channels/ch-update/pipeline", empty)
	if w2.Code != http.StatusBadRequest {
		t.Fatalf("empty stages status = %d, want 400", w2.Code)
	}
	_, _, code2 := decodePipelineEnvelope(t, w2)
	if code2 != "INVALID_REQUEST" {
		t.Errorf("empty stages code = %q, want INVALID_REQUEST", code2)
	}

	// 合法 stages → 200 + channel_id 回显
	valid, _ := json.Marshal(map[string]any{
		"stages": []map[string]any{{"name": "decode", "enabled": true}},
	})
	w3 := doPipelineRequest(t, f.router, http.MethodPut, "/api/v1/channels/ch-update/pipeline", valid)
	if w3.Code != http.StatusOK {
		t.Fatalf("valid update status = %d, want 200 (body: %s)", w3.Code, w3.Body.String())
	}
	success, data, _ := decodePipelineEnvelope(t, w3)
	if !success || data["channel_id"] != "ch-update" {
		t.Errorf("valid update response data = %#v", data)
	}
}

func TestReloadPipelineSuccess(t *testing.T) {
	f := newPipelineHandlerFixture(t, "ch-reload")
	f.seedDetectPipeline(t, &config.Config{Pipeline: &config.PipelineConfig{}})

	body, _ := json.Marshal(map[string]any{
		"stages": []map[string]any{{"name": "decode", "enabled": true}},
	})
	w := doPipelineRequest(t, f.router, http.MethodPost, "/api/v1/channels/ch-reload/pipeline/reload", body)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", w.Code, w.Body.String())
	}
	success, data, _ := decodePipelineEnvelope(t, w)
	if !success || data["channel_id"] != "ch-reload" {
		t.Errorf("reload response data = %#v", data)
	}
}

// ─── GetPipelineRuntime / PausePipeline / ResumePipeline ─────────────────────

func TestGetPipelineRuntimeContract(t *testing.T) {
	f := newPipelineHandlerFixture(t, "ch-runtime")
	f.seedDetectPipeline(t, &config.Config{Pipeline: &config.PipelineConfig{}})

	// 未知通道 → 404
	w := doPipelineRequest(t, f.router, http.MethodGet, "/api/v1/channels/ch-unknown/pipeline/runtime", nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("unknown channel status = %d, want 404", w.Code)
	}
	_, _, code := decodePipelineEnvelope(t, w)
	if code != "NOT_FOUND" {
		t.Errorf("unknown channel code = %q, want NOT_FOUND", code)
	}

	// 有 runtime → 200 状态快照
	w2 := doPipelineRequest(t, f.router, http.MethodGet, "/api/v1/channels/ch-runtime/pipeline/runtime", nil)
	if w2.Code != http.StatusOK {
		t.Fatalf("runtime status = %d, want 200 (body: %s)", w2.Code, w2.Body.String())
	}
	success, data, _ := decodePipelineEnvelope(t, w2)
	if !success || data["channel_id"] != "ch-runtime" {
		t.Errorf("runtime response data = %#v", data)
	}
}

func TestGetPipelineRuntimeNilScenarioManager(t *testing.T) {
	// 装配一个无 scenarioMgr 的独立 handler，验证 404 runtime not available 分支
	cfg := &config.Config{Pipeline: &config.PipelineConfig{}}
	h := NewHandler(cfg, nil, nil, nil, nil, nil, nil)
	router := gin.New()
	router.GET("/api/v1/channels/:id/pipeline/runtime", h.GetPipelineRuntime)

	w := doPipelineRequest(t, router, http.MethodGet, "/api/v1/channels/ch-nil-mgr/pipeline/runtime", nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", w.Code)
	}
	_, _, code := decodePipelineEnvelope(t, w)
	if code != "NOT_FOUND" {
		t.Errorf("code = %q, want NOT_FOUND", code)
	}
}

func TestPauseResumePipelineContract(t *testing.T) {
	f := newPipelineHandlerFixture(t, "ch-pause")
	f.seedDetectPipeline(t, &config.Config{Pipeline: &config.PipelineConfig{}})

	// 非 running 态 → 400 PAUSE_FAILED
	w := doPipelineRequest(t, f.router, http.MethodPost, "/api/v1/channels/ch-pause/pipeline/pause", nil)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("pause on non-running status = %d, want 400", w.Code)
	}
	_, _, code := decodePipelineEnvelope(t, w)
	if code != "PAUSE_FAILED" {
		t.Errorf("pause on non-running code = %q, want PAUSE_FAILED", code)
	}

	// 置于 running 态（与 runtime_lifecycle_test 的 seedRunningRuntime 一致）
	f.runtime.State = scenario.RuntimeStateRunning
	f.runtime.Mode = scenario.RuntimeModePreview

	// pause → 200
	w2 := doPipelineRequest(t, f.router, http.MethodPost, "/api/v1/channels/ch-pause/pipeline/pause", nil)
	if w2.Code != http.StatusOK {
		t.Fatalf("pause status = %d, want 200 (body: %s)", w2.Code, w2.Body.String())
	}
	if f.runtime.Mode != scenario.RuntimeModeMaintenance {
		t.Errorf("mode after pause = %q, want maintenance", f.runtime.Mode)
	}

	// 幂等 pause → 200
	w3 := doPipelineRequest(t, f.router, http.MethodPost, "/api/v1/channels/ch-pause/pipeline/pause", nil)
	if w3.Code != http.StatusOK {
		t.Fatalf("idempotent pause status = %d, want 200", w3.Code)
	}

	// resume → 200，回到 preview
	w4 := doPipelineRequest(t, f.router, http.MethodPost, "/api/v1/channels/ch-pause/pipeline/resume", nil)
	if w4.Code != http.StatusOK {
		t.Fatalf("resume status = %d, want 200 (body: %s)", w4.Code, w4.Body.String())
	}
	if f.runtime.Mode != scenario.RuntimeModePreview {
		t.Errorf("mode after resume = %q, want preview", f.runtime.Mode)
	}

	// 非 maintenance 态 resume → 幂等成功（契约：仅非 running 态拒绝）
	w5 := doPipelineRequest(t, f.router, http.MethodPost, "/api/v1/channels/ch-pause/pipeline/resume", nil)
	if w5.Code != http.StatusOK {
		t.Fatalf("idempotent resume status = %d, want 200", w5.Code)
	}

	// 非 running 态 resume → 400 RESUME_FAILED
	f.runtime.State = scenario.RuntimeStateStopped
	w6 := doPipelineRequest(t, f.router, http.MethodPost, "/api/v1/channels/ch-pause/pipeline/resume", nil)
	if w6.Code != http.StatusBadRequest {
		t.Fatalf("resume on stopped status = %d, want 400", w6.Code)
	}
	_, _, code6 := decodePipelineEnvelope(t, w6)
	if code6 != "RESUME_FAILED" {
		t.Errorf("resume on stopped code = %q, want RESUME_FAILED", code6)
	}
}

// ─── GetChannelFlow / SetChannelFlow ─────────────────────────────────────────

func TestChannelFlowSetThenGet(t *testing.T) {
	f := newPipelineHandlerFixture(t, "ch-flow")

	// set → 200 saved: true
	graph := map[string]any{"nodes": []any{map[string]any{"id": "n1"}}, "edges": []any{}}
	body, _ := json.Marshal(map[string]any{"graph": graph})
	w := doPipelineRequest(t, f.router, http.MethodPut, "/api/v1/channels/ch-flow/flow", body)
	if w.Code != http.StatusOK {
		t.Fatalf("set flow status = %d, want 200 (body: %s)", w.Code, w.Body.String())
	}
	success, data, _ := decodePipelineEnvelope(t, w)
	if !success || data["saved"] != true {
		t.Errorf("set flow response data = %#v", data)
	}

	// get → 200 graph 回读一致
	w2 := doPipelineRequest(t, f.router, http.MethodGet, "/api/v1/channels/ch-flow/flow", nil)
	if w2.Code != http.StatusOK {
		t.Fatalf("get flow status = %d, want 200", w2.Code)
	}
	success2, data2, _ := decodePipelineEnvelope(t, w2)
	if !success2 {
		t.Fatal("get flow success = false")
	}
	got, ok := data2["graph"].(map[string]any)
	if !ok {
		t.Fatalf("graph = %#v, want object", data2["graph"])
	}
	nodes, _ := got["nodes"].([]any)
	if len(nodes) != 1 {
		t.Errorf("graph nodes = %#v, want 1 entry", got["nodes"])
	}
}

func TestSetChannelFlowInvalidJSON(t *testing.T) {
	f := newPipelineHandlerFixture(t, "ch-flow-bad")

	w := doPipelineRequest(t, f.router, http.MethodPut, "/api/v1/channels/ch-flow-bad/flow", []byte(`{invalid`))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
	_, _, code := decodePipelineEnvelope(t, w)
	if code != "INVALID_REQUEST" {
		t.Errorf("code = %q, want INVALID_REQUEST", code)
	}
}

func TestGetChannelFlowUnknownChannel(t *testing.T) {
	f := newPipelineHandlerFixture(t, "ch-flow-empty")

	w := doPipelineRequest(t, f.router, http.MethodGet, "/api/v1/channels/ch-other/flow", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (nil graph 仍是成功响应)", w.Code)
	}
	_, data, _ := decodePipelineEnvelope(t, w)
	if data["graph"] != nil {
		t.Errorf("graph = %#v, want nil for unknown channel", data["graph"])
	}
}
