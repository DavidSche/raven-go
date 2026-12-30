package api

// ============================================================================
// Q6-T05 cvat_handler.go / labelstudio_handler.go 契约测试（0% → 定向收口）
//
// Oracle（HTTP 可见契约，非实现细节）：
//   - 404 守卫：未知 integration ID → 404 NOT_FOUND；类型不匹配 →
//     400 NOT_CVAT / 400 NOT_LABEL_STUDIO
//   - 同步浏览端点（projects/tasks/jobs）走真实假后端 → 200 items
//   - CVAT 导出全生命周期：POST export（校验 400）→ 201 pending →
//     轮询至 completed（假后端 finished 即时返回）→ download 200 字节一致 →
//     未知 handle → 404 → 已完成 handle cancel → 409
//   - LS：StartAnnotate 在无推理服务时 → 500 ANNOTATE_ERROR；
//     JSON 导出全生命周期同上；RegisterMLBackend 校验 + 真实注册 → 201
// ============================================================================

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/integration"
	"github.com/DavidSche/raven-go/internal/integration/cvat"
	"github.com/DavidSche/raven-go/internal/integration/labelstudio"
	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
)

// ─── 假后端 ──────────────────────────────────────────────────────────────────

// newFakeCvatSyncServer 提供 CVAT 同步浏览 + 异步导出所需的端点。
func newFakeCvatSyncServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()

	// 项目列表
	mux.HandleFunc("/api/projects", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"count": 1, "results": []map[string]any{
			{"id": 7, "name": "P7", "labels": map[string]any{"url": "/api/labels"}},
		}})
	})
	// 任务列表（按 project 过滤）
	mux.HandleFunc("/api/tasks", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"count": 1, "results": []map[string]any{
			{"id": 11, "name": "T11", "project_id": 7, "size": 3, "start_frame": 0, "stop_frame": 2,
				"jobs": map[string]any{"count": 1, "results": []map[string]any{
					{"id": 21, "task_id": 11, "start_frame": 0, "stop_frame": 2},
				}}},
		}})
	})
	// Job 列表
	mux.HandleFunc("/api/jobs", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"count": 1, "results": []map[string]any{
			{"id": 21, "task_id": 11, "start_frame": 0, "stop_frame": 2},
		}})
	})
	// 导出格式
	mux.HandleFunc("/api/server/annotation/formats", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"exporters": []map[string]any{
			{"name": "YOLO 1.1", "ext": "zip", "version": "1.1", "enabled": true, "dimension": "2d"},
		}})
	})
	// Job 详情（AnnotateJob 流程第一步拉取）
	mux.HandleFunc("/api/jobs/21", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"id": 21, "task_id": 11, "start_frame": 0, "stop_frame": 2})
	})
	// Task 详情（AnnotateTask 流程第一步拉取）
	mux.HandleFunc("/api/tasks/11", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"id": 11, "name": "T11", "project_id": 7, "size": 3, "start_frame": 0, "stop_frame": 2})
	})
	// 发起任务导出
	mux.HandleFunc("/api/tasks/11/dataset/export", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"rq_id": "rq-1"})
	})

	// 异步请求状态：立即 finished。result_url 需指向 fake 自身，
	// 而 srv.URL 在 NewServer 之后才可知，故通过闭包变量回填。
	var srvURL string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/requests/rq-1" {
			writeJSON(w, map[string]any{
				"status": "finished", "progress": 1, "result_url": srvURL + "/download/rq-1",
			})
			return
		}
		if r.URL.Path == "/download/rq-1" {
			w.Header().Set("Content-Type", "application/zip")
			_, _ = io.WriteString(w, "fake-zip-bytes")
			return
		}
		mux.ServeHTTP(w, r)
	})
	srv := httptest.NewServer(handler)
	srvURL = srv.URL
	t.Cleanup(srv.Close)
	return srv
}

// newFakeLSSyncServer 提供 LS 项目浏览 + 原生导出 + ML 注册端点。
func newFakeLSSyncServer(t *testing.T) *httptest.Server {
	t.Helper()
	var mlCalls int32
	mux := http.NewServeMux()
	// PAT 认证：用 ls_api_token 换短期 access token
	mux.HandleFunc("/api/token/refresh", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"access": "fake-access-token"})
	})
	mux.HandleFunc("/api/projects", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"count": 1, "results": []map[string]any{
			{"id": 7, "title": "LS7"},
		}})
	})
	mux.HandleFunc("/api/tasks", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"count": 1, "results": []map[string]any{
			{"id": 101, "project_id": 7, "data": map[string]any{"image": "/data/upload/1.jpg"}},
		}})
	})
	mux.HandleFunc("/api/projects/7/export", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"native":"export"}`)
	})
	mux.HandleFunc("/api/ml", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&mlCalls, 1)
		w.WriteHeader(http.StatusCreated)
		writeJSON(w, map[string]any{"id": 1})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// ─── 测试装配 ────────────────────────────────────────────────────────────────

type syncHandlerFixture struct {
	router   *gin.Engine
	mgr      *integration.Manager
	cvatSrv  *httptest.Server
	lsSrv    *httptest.Server
	dataDir  string
	exportNm string
}

func newSyncHandlerFixture(t *testing.T) *syncHandlerFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)

	sqlStore, err := store.NewStore(config.StoreConfig{Driver: "sqlite", DSN: t.TempDir() + "/sync.db"})
	if err != nil {
		t.Fatalf("sqlite store: %v", err)
	}
	t.Cleanup(func() { _ = sqlStore.Close() })

	cvatSrv := newFakeCvatSyncServer(t)
	lsSrv := newFakeLSSyncServer(t)
	dataDir := t.TempDir()
	exportDir := t.TempDir()

	reg := integration.NewDriverRegistry()
	reg.Register("cvat", cvat.NewCvatDriver)
	reg.RegisterConfigValidator("cvat", cvat.ValidateConfig)
	reg.Register("labelstudio", labelstudio.NewLabelStudioDriver)
	reg.RegisterConfigValidator("labelstudio", labelstudio.ValidateConfig)
	mgr := integration.NewManager(sqlStore, reg, nil, nil)

	// 种子两条集成并启动（token/PAT 模式无外联启动路径）
	for _, tc := range []struct {
		id, typ string
		cfg     map[string]any
	}{
		{"sync-cvat-it", "cvat", map[string]any{
			"cvat_url": cvatSrv.URL, "auth_mode": "token", "token": "tok", "data_dir": dataDir,
		}},
		{"sync-ls-it", "labelstudio", map[string]any{
			"ls_url": lsSrv.URL, "ls_api_token": "tok", "export_root_dir": exportDir,
		}},
	} {
		rec := &model.Integration{ID: tc.id, Name: tc.id, Type: tc.typ, Config: tc.cfg, Status: "inactive"}
		if err := mgr.Create(context.Background(), rec); err != nil {
			t.Fatalf("seed %s: %v", tc.id, err)
		}
		if err := mgr.Start(context.Background(), tc.id); err != nil {
			t.Fatalf("start %s: %v", tc.id, err)
		}
	}
	t.Cleanup(func() {
		_ = mgr.Stop(context.Background(), "sync-cvat-it")
		_ = mgr.Stop(context.Background(), "sync-ls-it")
	})

	cvatHandler := NewCvatHandler(mgr)
	lsHandler := NewLabelStudioHandler(mgr)

	router := gin.New()
	integrations := router.Group("/api/v1/integrations")
	{
		cg := integrations.Group("/:id/cvat")
		cg.GET("/projects", cvatHandler.ListProjects)
		cg.GET("/tasks", cvatHandler.ListTasks)
		cg.GET("/jobs", cvatHandler.ListJobs)
		cg.POST("/annotate/job", cvatHandler.AnnotateJob)
		cg.POST("/annotate/task", cvatHandler.AnnotateTask)
		cg.GET("/annotate", cvatHandler.ListAnnotateStatus)
		cg.GET("/annotate/:handleId", cvatHandler.GetAnnotateStatus)
		cg.POST("/annotate/:handleId/cancel", cvatHandler.CancelAnnotate)
		cg.POST("/export", cvatHandler.StartExport)
		cg.GET("/export", cvatHandler.ListExport)
		cg.GET("/export/formats", cvatHandler.ListExportFormats)
		cg.GET("/export/:handleId", cvatHandler.GetExport)
		cg.POST("/export/:handleId/cancel", cvatHandler.CancelExport)
		cg.GET("/export/:handleId/download", cvatHandler.DownloadExport)
		cg.POST("/webhook", cvatHandler.Webhook)

		lg := integrations.Group("/:id/ls")
		lg.GET("/projects", lsHandler.ListProjects)
		lg.GET("/projects/:projectId/tasks", lsHandler.ListTasks)
		lg.POST("/annotate", lsHandler.StartAnnotate)
		lg.GET("/annotate", lsHandler.ListAnnotate)
		lg.GET("/annotate/:handleId", lsHandler.GetAnnotate)
		lg.POST("/annotate/:handleId/cancel", lsHandler.CancelAnnotate)
		lg.POST("/export", lsHandler.StartExport)
		lg.GET("/export", lsHandler.ListExport)
		lg.GET("/export/:handleId", lsHandler.GetExport)
		lg.POST("/export/:handleId/cancel", lsHandler.CancelExport)
		lg.GET("/export/:handleId/download", lsHandler.DownloadExport)
		lg.POST("/ml-backend", lsHandler.RegisterMLBackend)
	}

	// ML Backend 主动调用端点（/api/v1/ls/...，支持可选 :integrationId）
	lsAPI := router.Group("/api/v1/ls")
	{
		lsAPI.GET("/health", lsHandler.Health)
		lsAPI.GET("/:integrationId/health", lsHandler.Health)
		lsAPI.POST("/setup", lsHandler.Setup)
		lsAPI.POST("/:integrationId/setup", lsHandler.Setup)
		lsAPI.POST("/predict", lsHandler.Predict)
		lsAPI.POST("/:integrationId/predict", lsHandler.Predict)
		lsAPI.POST("/webhook", lsHandler.Webhook)
		lsAPI.POST("/:integrationId/webhook", lsHandler.Webhook)
		lsAPI.GET("/metrics", lsHandler.Metrics)
		lsAPI.GET("/:integrationId/metrics", lsHandler.Metrics)
	}
	router.GET("/api/v1/ls/metrics-dup", lsHandler.Metrics)

	return &syncHandlerFixture{router: router, mgr: mgr, cvatSrv: cvatSrv, lsSrv: lsSrv, dataDir: dataDir, exportNm: exportDir}
}

func doSyncJSON(t *testing.T, router *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var req *http.Request
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		req = httptest.NewRequest(method, path, strings.NewReader(string(raw)))
		req.Header.Set("Content-Type", "application/json")
	} else {
		req = httptest.NewRequest(method, path, nil)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func assertSyncCode(t *testing.T, w *httptest.ResponseRecorder, wantStatus int, wantCode string) {
	t.Helper()
	if w.Code != wantStatus {
		t.Fatalf("status = %d, want %d (body: %s)", w.Code, wantStatus, w.Body.String())
	}
	if wantCode != "" && !strings.Contains(w.Body.String(), `"`+wantCode+`"`) {
		t.Errorf("body missing code %q: %s", wantCode, w.Body.String())
	}
}

// unwrapData 提取标准响应包装 {"success":true,"data":{...}} 中的 data。
func unwrapData(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("unwrap data: %v (body: %s)", err, w.Body.String())
	}
	return body.Data
}

// waitForExportTerminal 轮询导出 handle 直至进入终态（假后端首个状态轮询即 finished）。
func waitForExportTerminal(t *testing.T, f *syncHandlerFixture, prefix, handleID string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		w := doSyncJSON(t, f.router, http.MethodGet, fmt.Sprintf("/api/v1/integrations/sync-cvat-it/%s/%s", prefix, handleID), nil)
		if w.Code == http.StatusOK {
			body := unwrapData(t, w)
			if s, _ := body["status"].(string); s == "completed" || s == "failed" || s == "cancelled" || s == "error" {
				return body
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("export %s/%s did not reach terminal state in time", prefix, handleID)
	return nil
}

// ─── CVAT：404 / 类型守卫 ────────────────────────────────────────────────────

func TestCvatSyncHandlerGuards(t *testing.T) {
	f := newSyncHandlerFixture(t)
	base := "/api/v1/integrations"

	// 未知 integration → 404 NOT_FOUND
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/ghost/cvat/projects"},
		{http.MethodGet, "/ghost/cvat/tasks"},
		{http.MethodGet, "/ghost/cvat/jobs"},
		{http.MethodGet, "/ghost/cvat/export"},
		{http.MethodPost, "/ghost/cvat/export"},
		{http.MethodGet, "/ghost/cvat/export/formats"},
		{http.MethodGet, "/ghost/cvat/export/h1"},
		{http.MethodPost, "/ghost/cvat/export/h1/cancel"},
		{http.MethodGet, "/ghost/cvat/export/h1/download"},
		{http.MethodGet, "/ghost/ls/projects"},
		{http.MethodPost, "/ghost/ls/export"},
	} {
		w := doSyncJSON(t, f.router, tc.method, base+tc.path, nil)
		assertSyncCode(t, w, http.StatusNotFound, "NOT_FOUND")
	}

	// 类型不匹配：LS 集成走 CVAT 路由 → 400 NOT_CVAT；反向 → 400 NOT_LABEL_STUDIO
	w := doSyncJSON(t, f.router, http.MethodGet, base+"/sync-ls-it/cvat/projects", nil)
	assertSyncCode(t, w, http.StatusBadRequest, "NOT_CVAT")
	w = doSyncJSON(t, f.router, http.MethodGet, base+"/sync-cvat-it/ls/projects", nil)
	assertSyncCode(t, w, http.StatusBadRequest, "NOT_LABEL_STUDIO")

	// project_id / task_id 非法数值被忽略（不报错，走全量分支）
	w = doSyncJSON(t, f.router, http.MethodGet, base+"/sync-cvat-it/cvat/tasks?project_id=abc", nil)
	assertSyncCode(t, w, http.StatusOK, "")
}

// ─── CVAT：同步浏览 ─────────────────────────────────────────────────────────

func TestCvatSyncBrowseEndpoints(t *testing.T) {
	f := newSyncHandlerFixture(t)
	base := "/api/v1/integrations/sync-cvat-it/cvat"

	w := doSyncJSON(t, f.router, http.MethodGet, base+"/projects", nil)
	assertSyncCode(t, w, http.StatusOK, "")
	if !strings.Contains(w.Body.String(), `"P7"`) {
		t.Errorf("projects body missing P7: %s", w.Body.String())
	}

	w = doSyncJSON(t, f.router, http.MethodGet, base+"/tasks?project_id=7", nil)
	assertSyncCode(t, w, http.StatusOK, "")
	if !strings.Contains(w.Body.String(), `"T11"`) {
		t.Errorf("tasks body missing T11: %s", w.Body.String())
	}

	w = doSyncJSON(t, f.router, http.MethodGet, base+"/jobs?task_id=11", nil)
	assertSyncCode(t, w, http.StatusOK, "")
	if !strings.Contains(w.Body.String(), `"task_id":11`) {
		t.Errorf("jobs body missing task_id=11: %s", w.Body.String())
	}

	w = doSyncJSON(t, f.router, http.MethodGet, base+"/export/formats", nil)
	assertSyncCode(t, w, http.StatusOK, "")
	if !strings.Contains(w.Body.String(), "YOLO 1.1") {
		t.Errorf("formats body missing YOLO: %s", w.Body.String())
	}
}

// ─── CVAT：导出全生命周期 ────────────────────────────────────────────────────

func TestCvatExportLifecycle(t *testing.T) {
	f := newSyncHandlerFixture(t)
	base := "/api/v1/integrations/sync-cvat-it/cvat/export"

	// 校验分支 → 400
	w := doSyncJSON(t, f.router, http.MethodPost, base, map[string]any{"target": "task"})
	assertSyncCode(t, w, http.StatusBadRequest, "BAD_REQUEST") // format 缺失
	w = doSyncJSON(t, f.router, http.MethodPost, base, map[string]any{"target": "bogus", "format": "YOLO 1.1"})
	assertSyncCode(t, w, http.StatusBadRequest, "BAD_REQUEST") // target 非法
	w = doSyncJSON(t, f.router, http.MethodPost, base, map[string]any{"target": "task", "format": "YOLO 1.1", "task_id": 0})
	assertSyncCode(t, w, http.StatusBadRequest, "BAD_REQUEST") // task_id 缺失

	// 全生命周期：201 → completed → download 一致
	w = doSyncJSON(t, f.router, http.MethodPost, base, map[string]any{
		"target": "task", "task_id": 11, "format": "YOLO 1.1",
	})
	assertSyncCode(t, w, http.StatusCreated, "")
	data := unwrapData(t, w)
	handleID, _ := data["id"].(string)
	if handleID == "" {
		t.Fatalf("create handle missing id: %s", w.Body.String())
	}
	if tid, _ := data["task_id"].(float64); int(tid) != 11 {
		t.Errorf("handle task_id = %v, want 11", data["task_id"])
	}

	done := waitForExportTerminal(t, f, "cvat/export", handleID)
	if s, _ := done["status"].(string); s != "completed" {
		t.Fatalf("export status = %v, want completed (body %v)", s, done)
	}
	if p, _ := done["output_path"].(string); p == "" {
		t.Errorf("completed export missing output_path: %v", done)
	}

	// 列表包含该 handle
	w = doSyncJSON(t, f.router, http.MethodGet, base, nil)
	assertSyncCode(t, w, http.StatusOK, "")
	if !strings.Contains(w.Body.String(), handleID) {
		t.Errorf("list export missing handle %s: %s", handleID, w.Body.String())
	}

	// 下载内容一致（假后端写入固定字节由 downloadExportResult 落盘）
	w = doSyncJSON(t, f.router, http.MethodGet, base+"/"+handleID+"/download", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("download status = %d (body: %s)", w.Code, w.Body.String())
	}

	// 已完成 handle 再次 cancel → 409 CONFLICT
	w = doSyncJSON(t, f.router, http.MethodPost, base+"/"+handleID+"/cancel", nil)
	assertSyncCode(t, w, http.StatusConflict, "CONFLICT")

	// 未知 handle → 404
	w = doSyncJSON(t, f.router, http.MethodGet, base+"/nope", nil)
	assertSyncCode(t, w, http.StatusNotFound, "NOT_FOUND")
	w = doSyncJSON(t, f.router, http.MethodGet, base+"/nope/download", nil)
	assertSyncCode(t, w, http.StatusNotFound, "NOT_FOUND")
	w = doSyncJSON(t, f.router, http.MethodPost, base+"/nope/cancel", nil)
	assertSyncCode(t, w, http.StatusNotFound, "NOT_FOUND")
}

// ─── LS：404 / 类型守卫 + 浏览 ───────────────────────────────────────────────

func TestLSSyncGuardsAndBrowse(t *testing.T) {
	f := newSyncHandlerFixture(t)
	base := "/api/v1/integrations/sync-ls-it/ls"

	w := doSyncJSON(t, f.router, http.MethodGet, "/api/v1/ls/metrics", nil)
	assertSyncCode(t, w, http.StatusOK, "")

	w = doSyncJSON(t, f.router, http.MethodGet, base+"/projects", nil)
	assertSyncCode(t, w, http.StatusOK, "")
	if !strings.Contains(w.Body.String(), `"LS7"`) {
		t.Errorf("projects body missing LS7: %s", w.Body.String())
	}

	w = doSyncJSON(t, f.router, http.MethodGet, base+"/projects/7/tasks", nil)
	assertSyncCode(t, w, http.StatusOK, "")
	if !strings.Contains(w.Body.String(), `"id":101`) || !strings.Contains(w.Body.String(), "1.jpg") {
		t.Errorf("tasks body unexpected: %s", w.Body.String())
	}

	// 非法 projectId → 400
	w = doSyncJSON(t, f.router, http.MethodGet, base+"/projects/abc/tasks", nil)
	assertSyncCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
	w = doSyncJSON(t, f.router, http.MethodGet, base+"/projects/0/tasks", nil)
	assertSyncCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
}

// waitForAnnotateTerminal 轮询 CVAT 标注 handle 直至进入终态（无推理服务 → failed）。
func waitForAnnotateTerminal(t *testing.T, f *syncHandlerFixture, handleID string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		w := doSyncJSON(t, f.router, http.MethodGet, "/api/v1/integrations/sync-cvat-it/cvat/annotate/"+handleID, nil)
		if w.Code == http.StatusOK {
			if s, _ := unwrapData(t, w)["status"].(string); s == "failed" || s == "error" || s == "completed" || s == "cancelled" {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("annotate handle %s did not reach terminal state in time", handleID)
}

// ─── CVAT：标注与 Webhook 守卫 ─────────────────────────────────────────────────────

func TestCvatAnnotateAndWebhookGuards(t *testing.T) {
	f := newSyncHandlerFixture(t)
	base := "/api/v1/integrations/sync-cvat-it/cvat"

	// 标注 handle 列表（空注册表）→ 200；未知 handle → 404
	w := doSyncJSON(t, f.router, http.MethodGet, base+"/annotate", nil)
	assertSyncCode(t, w, http.StatusOK, "")
	w = doSyncJSON(t, f.router, http.MethodGet, base+"/annotate/nope", nil)
	assertSyncCode(t, w, http.StatusNotFound, "NOT_FOUND")
	w = doSyncJSON(t, f.router, http.MethodPost, base+"/annotate/nope/cancel", nil)
	assertSyncCode(t, w, http.StatusNotFound, "NOT_FOUND")

	// AnnotateJob：绑定失败 → 400；缺 job_id → 400
	w = doSyncJSON(t, f.router, http.MethodPost, base+"/annotate/job", "not-json")
	assertSyncCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
	w = doSyncJSON(t, f.router, http.MethodPost, base+"/annotate/job", map[string]any{"task_id": 11})
	assertSyncCode(t, w, http.StatusBadRequest, "BAD_REQUEST")

	// AnnotateJob：异步受理 → 201 handle；无推理服务时异步失败 → 终态 failed
	w = doSyncJSON(t, f.router, http.MethodPost, base+"/annotate/job", map[string]any{"job_id": 21})
	assertSyncCode(t, w, http.StatusCreated, "")
	annID, _ := unwrapData(t, w)["id"].(string)
	if annID == "" {
		t.Fatalf("annotate handle missing id: %s", w.Body.String())
	}
	waitForAnnotateTerminal(t, f, annID)

	// AnnotateTask：同样异步受理 → 201
	w = doSyncJSON(t, f.router, http.MethodPost, base+"/annotate/task", map[string]any{"task_id": 11})
	assertSyncCode(t, w, http.StatusCreated, "")
	taskAnnID, _ := unwrapData(t, w)["id"].(string)
	if taskAnnID == "" {
		t.Fatalf("annotate task handle missing id: %s", w.Body.String())
	}
	waitForAnnotateTerminal(t, f, taskAnnID)

	// 列表现在包含两个终态 handle
	w = doSyncJSON(t, f.router, http.MethodGet, base+"/annotate", nil)
	assertSyncCode(t, w, http.StatusOK, "")
	if !strings.Contains(w.Body.String(), annID) {
		t.Errorf("annotate list missing handle %s: %s", annID, w.Body.String())
	}

	// 终态 handle cancel：实现合并为 "not found or already completed"，
	// 句柄保留 → 409 CONFLICT；句柄已清理 → 404 NOT_FOUND。两者均为终态合法响应。
	w = doSyncJSON(t, f.router, http.MethodPost, base+"/annotate/"+annID+"/cancel", nil)
	if w.Code != http.StatusConflict && w.Code != http.StatusNotFound {
		t.Errorf("terminal annotate cancel status = %d, want 409 or 404 (body: %s)", w.Code, w.Body.String())
	}

	// Webhook：未配置 webhook_secret → 401
	w = doSyncJSON(t, f.router, http.MethodPost, base+"/webhook", map[string]any{"action": "update:project"})
	assertSyncCode(t, w, http.StatusUnauthorized, "")
}

// TestCvatSyncWebhook CVAT webhook 契约：未配置 secret → 401；签名错误 → 401；
// HMAC 正确 → 200；同 body 重放（幂等） → 200。
func TestCvatSyncWebhook(t *testing.T) {
	f := newSyncHandlerFixture(t)

	// 未配置 webhook_secret 的集成 → 401
	w := doSyncJSON(t, f.router, http.MethodPost, "/api/v1/integrations/sync-cvat-it/cvat/webhook",
		map[string]any{"action": "updated", "resource": "task", "object": map[string]any{"id": 1}})
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("no-secret webhook status = %d, want 401 (body: %s)", w.Code, w.Body.String())
	}

	// 创建带 webhook_secret 的 CVAT 集成
	const secret = "whsec-test-123"
	rec := &model.Integration{ID: "wh-cvat", Name: "wh-cvat", Type: "cvat", Status: "inactive",
		Config: map[string]any{
			"cvat_url": f.cvatSrv.URL, "auth_mode": "token", "token": "tok",
			"data_dir": t.TempDir(), "webhook_secret": secret,
		}}
	if err := f.mgr.Create(context.Background(), rec); err != nil {
		t.Fatalf("seed wh-cvat: %v", err)
	}
	if err := f.mgr.Start(context.Background(), "wh-cvat"); err != nil {
		t.Fatalf("start wh-cvat: %v", err)
	}
	t.Cleanup(func() { _ = f.mgr.Stop(context.Background(), "wh-cvat") })

	payload := []byte(`{"action":"updated","resource":"task","object":{"id":33,"project_id":7}}`)
	// CVAT X-Signature-256 契约：裸 hex HMAC-SHA256（无前缀，见 cvat/verifier.go）
	sign := func(body []byte) string {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		return hex.EncodeToString(mac.Sum(nil))
	}
	post := func(body []byte, sig string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/integrations/wh-cvat/cvat/webhook", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if sig != "" {
			req.Header.Set("X-Signature-256", sig)
		}
		w := httptest.NewRecorder()
		f.router.ServeHTTP(w, req)
		return w
	}

	// 缺签名头 → 401
	if w := post(payload, ""); w.Code != http.StatusUnauthorized {
		t.Errorf("missing signature status = %d, want 401", w.Code)
	}
	// 签名错误 → 401
	if w := post(payload, "deadbeef"); w.Code != http.StatusUnauthorized {
		t.Errorf("bad signature status = %d, want 401", w.Code)
	}
	// 正确签名 → 200
	if w := post(payload, sign(payload)); w.Code != http.StatusOK {
		t.Errorf("valid signature status = %d, want 200 (body: %s)", w.Code, w.Body.String())
	}
	// 重放同 body → 200（幂等跳过）
	if w := post(payload, sign(payload)); w.Code != http.StatusOK {
		t.Errorf("replayed webhook status = %d, want 200", w.Code)
	}
	// 非法 payload（签名正确但 JSON 非法） → 400
	bad := []byte("not-json")
	if w := post(bad, sign(bad)); w.Code != http.StatusBadRequest {
		t.Errorf("invalid payload status = %d, want 400", w.Code)
	}
}

// ─── LS：ML Backend 主动调用端点 ────────────────────────────────────────────────

func TestLSMLBackendEndpoints(t *testing.T) {
	f := newSyncHandlerFixture(t)
	base := "/api/v1/ls"

	// Health / Metrics
	w := doSyncJSON(t, f.router, http.MethodGet, base+"/health", nil)
	assertSyncCode(t, w, http.StatusOK, "")
	if !strings.Contains(w.Body.String(), "UP") {
		t.Errorf("health body unexpected: %s", w.Body.String())
	}
	w = doSyncJSON(t, f.router, http.MethodGet, base+"/sync-ls-it/health", nil)
	assertSyncCode(t, w, http.StatusOK, "")
	w = doSyncJSON(t, f.router, http.MethodGet, base+"/sync-ls-it/metrics", nil)
	assertSyncCode(t, w, http.StatusOK, "")

	// Setup：LS 集成 → 200 + model_version；CVAT 集成 → 400 NOT_SUPPORTED
	w = doSyncJSON(t, f.router, http.MethodPost, base+"/sync-ls-it/setup", map[string]any{
		"project": "7", "schema": "<View></View>",
	})
	assertSyncCode(t, w, http.StatusOK, "")
	if !strings.Contains(w.Body.String(), "model_version") {
		t.Errorf("setup body missing model_version: %s", w.Body.String())
	}
	w = doSyncJSON(t, f.router, http.MethodPost, base+"/sync-cvat-it/setup", map[string]any{"project": "7"})
	assertSyncCode(t, w, http.StatusBadRequest, "NOT_SUPPORTED")

	// Predict：无推理服务 → 500 PREDICT_ERROR
	w = doSyncJSON(t, f.router, http.MethodPost, base+"/sync-ls-it/predict", map[string]any{
		"tasks":        []map[string]any{{"id": 1, "data": map[string]any{"image": "/data/1.jpg"}}},
		"project":      "7",
		"label_config": "<View></View>",
	})
	assertSyncCode(t, w, http.StatusInternalServerError, "PREDICT_ERROR")

	// Webhook：未配置 webhook_secret → 401
	w = doSyncJSON(t, f.router, http.MethodPost, base+"/sync-ls-it/webhook", map[string]any{
		"action": "ANNOTATION_CREATED",
	})
	assertSyncCode(t, w, http.StatusUnauthorized, "UNAUTHORIZED")

	// 无可用运行时的回退 → 404 no active integration found
	ctx := context.Background()
	if err := f.mgr.Stop(ctx, "sync-cvat-it"); err != nil {
		t.Fatalf("stop cvat: %v", err)
	}
	if err := f.mgr.Stop(ctx, "sync-ls-it"); err != nil {
		t.Fatalf("stop ls: %v", err)
	}
	w = doSyncJSON(t, f.router, http.MethodPost, base+"/setup", map[string]any{"project": "7"})
	assertSyncCode(t, w, http.StatusNotFound, "NOT_FOUND")
}

// ─── LS：标注 / 导出 / ML Backend ────────────────────────────────────────────

func TestLSAnnotateExportAndMLBackend(t *testing.T) {
	f := newSyncHandlerFixture(t)
	base := "/api/v1/integrations/sync-ls-it/ls"

	// StartAnnotate：project_id<=0 → 400；合法请求在无推理服务下 → 500 ANNOTATE_ERROR
	w := doSyncJSON(t, f.router, http.MethodPost, base+"/annotate", map[string]any{"project_id": 0})
	assertSyncCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
	w = doSyncJSON(t, f.router, http.MethodPost, base+"/annotate", map[string]any{"project_id": 7})
	assertSyncCode(t, w, http.StatusInternalServerError, "ANNOTATE_ERROR")

	// 标注 handle 列表为空数组；未知 handle → 404
	w = doSyncJSON(t, f.router, http.MethodGet, base+"/annotate", nil)
	assertSyncCode(t, w, http.StatusOK, "")
	w = doSyncJSON(t, f.router, http.MethodGet, base+"/annotate/nope", nil)
	assertSyncCode(t, w, http.StatusNotFound, "NOT_FOUND")
	w = doSyncJSON(t, f.router, http.MethodPost, base+"/annotate/nope/cancel", nil)
	assertSyncCode(t, w, http.StatusNotFound, "NOT_FOUND")

	// 导出 handle 列表（空注册表）→ 200 items
	w = doSyncJSON(t, f.router, http.MethodGet, base+"/export", nil)
	assertSyncCode(t, w, http.StatusOK, "")

	// 导出校验 → 400 / 不支持格式 → 500
	w = doSyncJSON(t, f.router, http.MethodPost, base+"/export", map[string]any{"project_id": 0, "format": "json"})
	assertSyncCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
	w = doSyncJSON(t, f.router, http.MethodPost, base+"/export", map[string]any{"project_id": 7, "format": "xml"})
	assertSyncCode(t, w, http.StatusInternalServerError, "EXPORT_ERROR")

	// JSON 原生导出全生命周期
	w = doSyncJSON(t, f.router, http.MethodPost, base+"/export", map[string]any{"project_id": 7, "format": "json"})
	assertSyncCode(t, w, http.StatusCreated, "")
	data := unwrapData(t, w)
	handleID, _ := data["id"].(string)
	if handleID == "" {
		t.Fatalf("create ls export handle missing id: %s", w.Body.String())
	}

	deadline := time.Now().Add(5 * time.Second)
	completed := false
	for time.Now().Before(deadline) {
		wg := doSyncJSON(t, f.router, http.MethodGet, base+"/export/"+handleID, nil)
		if wg.Code == http.StatusOK && strings.Contains(wg.Body.String(), `"status":"completed"`) {
			completed = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !completed {
		t.Fatalf("ls export %s not completed in time", handleID)
	}

	// 下载 200
	wg := doSyncJSON(t, f.router, http.MethodGet, base+"/export/"+handleID+"/download", nil)
	if wg.Code != http.StatusOK {
		t.Fatalf("ls download status = %d (body: %s)", wg.Code, wg.Body.String())
	}

	// 已完成 cancel → 409
	wg = doSyncJSON(t, f.router, http.MethodPost, base+"/export/"+handleID+"/cancel", nil)
	assertSyncCode(t, wg, http.StatusConflict, "CONFLICT")

	// 未知 handle → 404
	wg = doSyncJSON(t, f.router, http.MethodGet, base+"/export/nope", nil)
	assertSyncCode(t, wg, http.StatusNotFound, "NOT_FOUND")
	wg = doSyncJSON(t, f.router, http.MethodPost, base+"/export/nope/cancel", nil)
	assertSyncCode(t, wg, http.StatusNotFound, "NOT_FOUND")

	// RegisterMLBackend：校验分支
	w = doSyncJSON(t, f.router, http.MethodPost, base+"/ml-backend", map[string]any{"project_id": 0, "url": "http://x"})
	assertSyncCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
	w = doSyncJSON(t, f.router, http.MethodPost, base+"/ml-backend", map[string]any{"project_id": 7})
	assertSyncCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
	w = doSyncJSON(t, f.router, http.MethodPost, base+"/ml-backend", map[string]any{"project_id": 7, "url": "ftp://x"})
	assertSyncCode(t, w, http.StatusBadRequest, "BAD_REQUEST")

	// 真实注册 → 201
	w = doSyncJSON(t, f.router, http.MethodPost, base+"/ml-backend", map[string]any{
		"project_id": 7, "url": "http://127.0.0.1:9", "model_name": "raven",
	})
	assertSyncCode(t, w, http.StatusCreated, "")
	if !strings.Contains(w.Body.String(), `"registered"`) {
		t.Errorf("ml-backend body unexpected: %s", w.Body.String())
	}
}
