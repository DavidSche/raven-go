package cvat

import (
	"context"
	"errors"
	"fmt"
	"image"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/pkg/types"
)

// ============================================================
// Q6-T02 CVAT driver 层契约测试
// 层级：Driver HTTP 契约（httptest fake server + fake InferenceService）
// Mutation Thinking：若认证头丢失/帧拉取路径漂移/清理策略回退错误/
// 导出轮询断裂/幂等缓存失效，以下用例将失败。
// ============================================================

// --- 认证契约（driver → CVAT 方向） ---

func TestClient_TokenAuthSendsAuthorizationHeader(t *testing.T) {
	var gotAuth, gotAccept string
	srv := newMinimalServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotAccept = r.Header.Get("Accept")
		writeJSON(w, Project{ID: 1})
	})
	defer srv.Close()

	c := NewClient(srv.URL, nil)
	c.SetTokenAuth("tok-123")
	if _, err := c.GetProject(context.Background(), 1); err != nil {
		t.Fatalf("GetProject: %v", err)
	}
	if gotAuth != "Token tok-123" {
		t.Fatalf("Authorization = %q, want %q", gotAuth, "Token tok-123")
	}
	if gotAccept != "application/vnd.cvat+json" {
		t.Fatalf("Accept = %q, want cvat vendor type", gotAccept)
	}
}

func TestClient_PATAuthUsesBearerPrefix(t *testing.T) {
	var gotAuth string
	srv := newMinimalServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		writeJSON(w, Project{ID: 1})
	})
	defer srv.Close()

	c := NewClient(srv.URL, nil)
	c.SetPATAuth("pat-1")
	if _, err := c.GetProject(context.Background(), 1); err != nil {
		t.Fatalf("GetProject: %v", err)
	}
	if gotAuth != "Bearer pat-1" {
		t.Fatalf("Authorization = %q, want %q", gotAuth, "Bearer pat-1")
	}
}

func TestClient_BasicAuthSendsBasicHeader(t *testing.T) {
	var gotUser, gotPass string
	srv := newMinimalServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotUser, gotPass, _ = r.BasicAuth()
		writeJSON(w, Project{ID: 1})
	})
	defer srv.Close()

	c := NewClient(srv.URL, nil)
	c.SetBasicAuth("svc", "pw")
	if _, err := c.GetProject(context.Background(), 1); err != nil {
		t.Fatalf("GetProject: %v", err)
	}
	if gotUser != "svc" || gotPass != "pw" {
		t.Fatalf("basic credentials = %q/%q, want svc/pw", gotUser, gotPass)
	}
}

// TestClient_LoginFlow_IssuesTokenAndSwitchesAuthMode 固定 login 模式契约：
// POST /api/auth/login 携带凭证 → 返回 key → 后续请求使用 Token 认证。
func TestClient_LoginFlow_IssuesTokenAndSwitchesAuthMode(t *testing.T) {
	var loginBody string
	var subsequentAuth string
	loginSeen := false
	srv := newMinimalServer(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/api/auth/login") {
			loginSeen = true
			buf := readAllBody(t, r)
			loginBody = buf
			var creds map[string]string
			_ = jsonUnmarshalString(buf, &creds)
			if creds["username"] != "svc" || creds["password"] != "pw" {
				http.Error(w, "invalid credentials", http.StatusUnauthorized)
				return
			}
			writeJSON(w, map[string]string{"key": "issued-token"})
			return
		}
		subsequentAuth = r.Header.Get("Authorization")
		writeJSON(w, Project{ID: 1})
	})
	defer srv.Close()

	c := NewClient(srv.URL, nil)
	c.SetLoginAuth("svc", "pw")
	if err := c.Login(context.Background()); err != nil {
		t.Fatalf("Login: %v", err)
	}
	if !loginSeen || !strings.Contains(loginBody, "svc") {
		t.Fatalf("login request body = %q, want credentials", loginBody)
	}
	if _, err := c.GetProject(context.Background(), 1); err != nil {
		t.Fatalf("GetProject after login: %v", err)
	}
	if subsequentAuth != "Token issued-token" {
		t.Fatalf("Authorization after login = %q, want token from login response", subsequentAuth)
	}
}

func TestClient_LoginRejectsBadCredentials(t *testing.T) {
	srv := newMinimalServer(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "invalid credentials", http.StatusUnauthorized)
	})
	defer srv.Close()

	c := NewClient(srv.URL, nil)
	c.SetLoginAuth("svc", "wrong")
	if err := c.Login(context.Background()); err == nil {
		t.Fatal("Login with bad credentials succeeded, want error")
	}
}

// --- APIError 契约：错误码映射 ---

func TestClient_APIErrorCarriesStatusAndPath(t *testing.T) {
	srv := newMinimalServer(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"detail":"not found"}`, http.StatusNotFound)
	})
	defer srv.Close()

	c := NewClient(srv.URL, nil)
	_, err := c.GetProject(context.Background(), 99)
	if err == nil {
		t.Fatal("GetProject 404 succeeded, want error")
	}
	apiErr := &APIError{}
	if !errors.As(err, &apiErr) {
		t.Fatalf("error chain = %v, want *APIError inside", err)
	}
	if apiErr.StatusCode != http.StatusNotFound {
		t.Fatalf("StatusCode = %d, want 404", apiErr.StatusCode)
	}
	if !strings.Contains(apiErr.Path, "/api/projects/99") {
		t.Fatalf("Path = %q, want /api/projects/99", apiErr.Path)
	}
	if !strings.Contains(apiErr.Body, "not found") {
		t.Fatalf("Body = %q, want detail preserved", apiErr.Body)
	}
}

// --- 分页列表契约 ---

func TestClient_ListTasks_FiltersByProject(t *testing.T) {
	var gotQuery string
	srv := newMinimalServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		writeJSON(w, TaskList{Count: 1, Results: []Task{{ID: 5, ProjectID: 7}}})
	})
	defer srv.Close()

	c := NewClient(srv.URL, nil)
	tasks, err := c.ListTasks(context.Background(), 7)
	if err != nil {
		t.Fatalf("ListTasks: %v", err)
	}
	if gotQuery != "project_id=7&limit=100" {
		t.Fatalf("query = %q, want project_id=7&limit=100", gotQuery)
	}
	if len(tasks) != 1 || tasks[0].ID != 5 {
		t.Fatalf("tasks = %+v, want [task 5]", tasks)
	}
}

func TestClient_GetLabels_PrefersTaskIDOverProjectID(t *testing.T) {
	var gotQuery string
	srv := newMinimalServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		writeJSON(w, PaginatedLabelList{Results: []Label{{ID: 3, Name: "person"}}})
	})
	defer srv.Close()

	c := NewClient(srv.URL, nil)
	labels, err := c.GetLabels(context.Background(), 7, 21)
	if err != nil {
		t.Fatalf("GetLabels: %v", err)
	}
	if gotQuery != "task_id=21" {
		t.Fatalf("query = %q, want task_id=21 (task 优先于 project)", gotQuery)
	}
	if len(labels) != 1 || labels[0].Name != "person" {
		t.Fatalf("labels = %+v", labels)
	}
}

// --- Start/Stop/Health 生命周期 ---

func TestDriver_StartStop_HealthAndIdempotentStop(t *testing.T) {
	f := newFakeCVATServer(t)
	d := newTestDriver(t, f, nil)

	if err := d.Health(); err != nil {
		t.Fatalf("Health against fake server: %v", err)
	}
	if err := d.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if err := d.Stop(); err != nil {
		t.Fatalf("second Stop must be idempotent: %v", err)
	}
}

func TestDriver_Health_FailsWhenServerDown(t *testing.T) {
	f := newFakeCVATServer(t)
	d := newTestDriver(t, f, nil)
	_ = d.Stop()

	// 关闭底层 server 模拟 CVAT 不可达
	f.server.Close()
	if err := d.Health(); err == nil {
		t.Fatal("Health succeeded against closed server, want error")
	}
}

func TestDriver_Start_LoginMode_PerformsLogin(t *testing.T) {
	f := newFakeCVATServer(t)
	newTestDriver(t, f, map[string]any{"auth_mode": "login", "username": "svc", "password": "pw"})

	// login 模式启动后应已切换为 token 认证；固定「启动即登录」副作用
	if !f.saw("POST", "/api/auth/login") {
		t.Fatal("Start with login mode did not call /api/auth/login")
	}
}

func TestDriver_Start_LoginMode_FailsOnBadCredentials(t *testing.T) {
	f := newFakeCVATServer(t)
	cfg := map[string]any{
		"cvat_url":  f.server.URL,
		"auth_mode": "login",
		"username":  "svc",
		"password":  "wrong",
		"data_dir":  t.TempDir(),
	}
	driver, err := NewCvatDriver(cfg, nil)
	if err != nil {
		t.Fatalf("NewCvatDriver: %v", err)
	}
	d := driver.(*CvatDriver)
	if err := d.Start(); err == nil {
		t.Fatal("Start with bad login credentials succeeded, want error")
	}
}

// --- AnnotateJob 契约：帧循环 → 推理 → 写回 ---

func TestAnnotateJob_WritesShapesAndCompletes(t *testing.T) {
	f := newFakeCVATServer(t)
	d := newTestDriver(t, f, nil)

	jobID := 11
	handle, err := d.AnnotateJob(context.Background(), &AnnotateRequest{
		TaskID:    1,
		JobID:     &jobID,
		ModelKey:  "yolo26",
		Threshold: 0.5,
		Cleanup:   CleanupAppend,
	})
	if err != nil {
		t.Fatalf("AnnotateJob: %v", err)
	}

	done := waitForAnnotateTerminal(t, d, handle.ID)
	if done.Status != AnnotateStatusCompleted {
		t.Fatalf("status = %s (err=%q), want completed", done.Status, done.Error)
	}
	if done.Progress != 1 || done.Total != 1 {
		t.Fatalf("progress/total = %d/%d, want 1/1", done.Progress, done.Total)
	}

	// 副作用：帧拉取 + 标注写入都发生了
	if !f.saw("GET", "/api/jobs/11/data") {
		t.Fatal("frame image endpoint not called")
	}
	ann := f.annotations(jobID)
	foundAutoRect := false
	for _, s := range ann.Shapes {
		if s.Source == "auto" && s.Type == ShapeTypeRectangle && s.LabelID == 3 {
			foundAutoRect = true
			if len(s.Points) != 4 {
				t.Fatalf("rectangle points = %v, want 4 values [x1,y1,x2,y2]", s.Points)
			}
		}
	}
	if !foundAutoRect {
		t.Fatalf("auto rectangle shape with mapped label not written; shapes=%+v", ann.Shapes)
	}
}

func TestAnnotateJob_ReplaceAutoCleanup_KeepsManualShapesOnly(t *testing.T) {
	f := newFakeCVATServer(t)
	d := newTestDriver(t, f, nil)

	jobID := 11
	// 预置：1 个 manual + 1 个 auto 旧标注
	f.replaceAnnotations(jobID, LabeledData{Version: 2, Shapes: []LabeledShape{
		{Type: ShapeTypeRectangle, LabelID: 9, Frame: 0, Source: "manual", Points: []float64{0, 0, 2, 2}},
		{Type: ShapeTypeRectangle, LabelID: 8, Frame: 0, Source: "auto", Points: []float64{3, 3, 5, 5}},
	}})

	handle, err := d.AnnotateJob(context.Background(), &AnnotateRequest{
		TaskID:  1,
		JobID:   &jobID,
		Cleanup: CleanupReplaceAuto,
	})
	if err != nil {
		t.Fatalf("AnnotateJob: %v", err)
	}
	done := waitForAnnotateTerminal(t, d, handle.ID)
	if done.Status != AnnotateStatusCompleted {
		t.Fatalf("status = %s, want completed", done.Status)
	}

	ann := f.annotations(jobID)
	hasManual := false
	hasNewAuto := false
	for _, s := range ann.Shapes {
		if s.Source == "auto" && s.LabelID == 8 {
			t.Fatalf("stale auto shape survived replace_auto cleanup: %+v", ann.Shapes)
		}
		if s.Source == "manual" && s.LabelID == 9 {
			hasManual = true
		}
		if s.Source == "auto" && s.LabelID == 3 {
			hasNewAuto = true
		}
	}
	if !hasManual {
		t.Fatalf("manual shape was removed by replace_auto; shapes=%+v", ann.Shapes)
	}
	if !hasNewAuto {
		t.Fatalf("new auto shape missing after annotate; shapes=%+v", ann.Shapes)
	}
}

func TestAnnotateJob_ReplaceAllCleanup_ClearsAllAnnotations(t *testing.T) {
	f := newFakeCVATServer(t)
	d := newTestDriver(t, f, nil)

	jobID := 11
	f.replaceAnnotations(jobID, LabeledData{Version: 2, Shapes: []LabeledShape{
		{Type: ShapeTypeRectangle, LabelID: 9, Frame: 0, Source: "manual", Points: []float64{0, 0, 2, 2}},
	}})

	handle, err := d.AnnotateJob(context.Background(), &AnnotateRequest{
		TaskID:  1,
		JobID:   &jobID,
		Cleanup: CleanupReplaceAll,
	})
	if err != nil {
		t.Fatalf("AnnotateJob: %v", err)
	}
	done := waitForAnnotateTerminal(t, d, handle.ID)
	if done.Status != AnnotateStatusCompleted {
		t.Fatalf("status = %s, want completed", done.Status)
	}

	ann := f.annotations(jobID)
	for _, s := range ann.Shapes {
		if s.LabelID == 9 {
			t.Fatalf("manual shape survived replace_all cleanup: %+v", ann.Shapes)
		}
	}
}

func TestAnnotateJob_ThresholdFiltersLowScoreDetections(t *testing.T) {
	f := newFakeCVATServer(t)
	// 推理返回 0.3 分检测，阈值 0.5 → 应被过滤，不写任何 shape
	d := newTestDriverWithDetector(t, f, func(ctx context.Context, img image.Image, modelKey string) ([]*types.Detection, error) {
		return []*types.Detection{{ClassID: 0, ClassName: "person", Score: 0.3, Box: image.Rect(1, 1, 6, 6)}}, nil
	})

	jobID := 11
	handle, err := d.AnnotateJob(context.Background(), &AnnotateRequest{
		TaskID:    1,
		JobID:     &jobID,
		Cleanup:   CleanupAppend,
		Threshold: 0.5,
	})
	if err != nil {
		t.Fatalf("AnnotateJob: %v", err)
	}
	done := waitForAnnotateTerminal(t, d, handle.ID)
	if done.Status != AnnotateStatusCompleted {
		t.Fatalf("status = %s, want completed", done.Status)
	}
	ann := f.annotations(jobID)
	for _, s := range ann.Shapes {
		if s.Source == "auto" {
			t.Fatalf("low-score detection was written; shapes=%+v", ann.Shapes)
		}
	}
}

func TestAnnotateJob_UnknownModelClass_SkipsShapeNotFailsTask(t *testing.T) {
	f := newFakeCVATServer(t)
	// 返回未在 labels 端点注册的类名 → convertDetections 跳过该 shape
	d := newTestDriverWithDetector(t, f, func(ctx context.Context, img image.Image, modelKey string) ([]*types.Detection, error) {
		return []*types.Detection{{ClassID: 0, ClassName: "aeroplane", Score: 0.9, Box: image.Rect(1, 1, 6, 6)}}, nil
	})

	jobID := 11
	handle, err := d.AnnotateJob(context.Background(), &AnnotateRequest{
		TaskID:  1,
		JobID:   &jobID,
		Cleanup: CleanupAppend,
	})
	if err != nil {
		t.Fatalf("AnnotateJob: %v", err)
	}
	done := waitForAnnotateTerminal(t, d, handle.ID)
	if done.Status != AnnotateStatusCompleted {
		t.Fatalf("unknown class must skip shape, not fail task; status=%s err=%q", done.Status, done.Error)
	}
	ann := f.annotations(jobID)
	for _, s := range ann.Shapes {
		if s.Source == "auto" {
			t.Fatalf("unmapped class was written; shapes=%+v", ann.Shapes)
		}
	}
}

func TestAnnotateJob_CleanupFailure_MarksHandleFailed(t *testing.T) {
	f := newFakeCVATServer(t)
	f.inject["/api/jobs/11/annotations"] = http.StatusInternalServerError
	d := newTestDriver(t, f, nil)

	jobID := 11
	handle, err := d.AnnotateJob(context.Background(), &AnnotateRequest{
		TaskID:  1,
		JobID:   &jobID,
		Cleanup: CleanupReplaceAuto, // cleanup 需要先 GET annotations → 500
	})
	if err != nil {
		t.Fatalf("AnnotateJob: %v", err)
	}
	done := waitForAnnotateTerminal(t, d, handle.ID)
	if done.Status != AnnotateStatusFailed {
		t.Fatalf("status = %s, want failed", done.Status)
	}
	if !strings.Contains(done.Error, "cleanup failed") {
		t.Fatalf("error = %q, want cleanup failure", done.Error)
	}
}

func TestAnnotateJob_GetJobFailure_ReturnsError(t *testing.T) {
	f := newFakeCVATServer(t)
	f.inject["/api/jobs/11"] = http.StatusBadGateway
	d := newTestDriver(t, f, nil)

	jobID := 11
	_, err := d.AnnotateJob(context.Background(), &AnnotateRequest{TaskID: 1, JobID: &jobID})
	if err == nil {
		t.Fatal("AnnotateJob with GetJob 502 succeeded, want error")
	}
}

func TestAnnotateJob_RequiresJobID(t *testing.T) {
	f := newFakeCVATServer(t)
	d := newTestDriver(t, f, nil)

	if _, err := d.AnnotateJob(context.Background(), &AnnotateRequest{TaskID: 1}); err == nil {
		t.Fatal("AnnotateJob without job_id succeeded, want error")
	}
}

// --- Cancel / 状态查询契约 ---

func TestCancelAnnotate_UnknownHandle_ReturnsError(t *testing.T) {
	f := newFakeCVATServer(t)
	d := newTestDriver(t, f, nil)

	if err := d.CancelAnnotate("ann_missing"); err == nil {
		t.Fatal("CancelAnnotate unknown handle succeeded, want error")
	}
}

func TestGetAnnotateStatus_UnknownHandle_ReturnsError(t *testing.T) {
	f := newFakeCVATServer(t)
	d := newTestDriver(t, f, nil)

	if _, err := d.GetAnnotateStatus("ann_missing"); err == nil {
		t.Fatal("GetAnnotateStatus unknown handle succeeded, want error")
	}
}

// --- 导出契约：三阶段（发起 → 轮询 → 下载） ---

func TestExportProject_CompletesAndWritesFile(t *testing.T) {
	f := newFakeCVATServer(t)
	d := newTestDriver(t, f, nil)

	handle, err := d.ExportProject(context.Background(), ExportRequest{
		Target:     ExportTargetProject,
		ProjectID:  7,
		Format:     "YOLO 1.1",
		SaveImages: true,
	})
	if err != nil {
		t.Fatalf("ExportProject: %v", err)
	}
	done := waitForExportTerminal(t, d, handle.ID)
	if done.Status != AnnotateStatusCompleted {
		t.Fatalf("status = %s (err=%q), want completed", done.Status, done.Error)
	}
	if done.OutputPath == "" {
		t.Fatal("OutputPath empty after completed export")
	}
	if done.Progress != 100 {
		t.Fatalf("progress = %d, want 100", done.Progress)
	}
	// 副作用：导出请求、状态轮询与下载均发生
	if !f.saw("POST", "/api/projects/7/dataset/export") {
		t.Fatal("project export endpoint not called")
	}
	if !f.saw("GET", "/api/requests/rq-1") {
		t.Fatal("export status polling not called")
	}
	if !f.saw("GET", "/download/") {
		t.Fatal("export result download not called")
	}
}

func TestExportTask_UsesTaskEndpoint(t *testing.T) {
	f := newFakeCVATServer(t)
	d := newTestDriver(t, f, nil)

	handle, err := d.ExportTask(context.Background(), ExportRequest{
		Target: ExportTargetTask,
		TaskID: 1,
		Format: "YOLO 1.1",
	})
	if err != nil {
		t.Fatalf("ExportTask: %v", err)
	}
	done := waitForExportTerminal(t, d, handle.ID)
	if done.Status != AnnotateStatusCompleted {
		t.Fatalf("status = %s, want completed", done.Status)
	}
	if !f.saw("POST", "/api/tasks/1/dataset/export") {
		t.Fatal("task export endpoint not called")
	}
}

func TestExport_CreateFailure_MarksHandleFailed(t *testing.T) {
	f := newFakeCVATServer(t)
	f.inject["/api/projects/7/dataset/export"] = http.StatusInternalServerError
	d := newTestDriver(t, f, nil)

	handle, err := d.ExportProject(context.Background(), ExportRequest{
		Target: ExportTargetProject, ProjectID: 7, Format: "YOLO 1.1",
	})
	if err != nil {
		t.Fatalf("ExportProject: %v", err)
	}
	done := waitForExportTerminal(t, d, handle.ID)
	if done.Status != AnnotateStatusFailed {
		t.Fatalf("status = %s, want failed", done.Status)
	}
	if !strings.Contains(done.Error, "create export") {
		t.Fatalf("error = %q, want create export failure", done.Error)
	}
}

func TestExport_InputValidation(t *testing.T) {
	f := newFakeCVATServer(t)
	d := newTestDriver(t, f, nil)

	if _, err := d.ExportProject(context.Background(), ExportRequest{Target: ExportTargetProject, ProjectID: 0, Format: "YOLO 1.1"}); err == nil {
		t.Fatal("ExportProject with project_id=0 succeeded, want error")
	}
	if _, err := d.ExportProject(context.Background(), ExportRequest{Target: ExportTargetProject, ProjectID: 7, Format: ""}); err == nil {
		t.Fatal("ExportProject without format succeeded, want error")
	}
	if _, err := d.ExportTask(context.Background(), ExportRequest{Target: ExportTargetTask, TaskID: 0, Format: "YOLO 1.1"}); err == nil {
		t.Fatal("ExportTask with task_id=0 succeeded, want error")
	}
}

func TestExport_CancelTerminalHandle_ReturnsError(t *testing.T) {
	f := newFakeCVATServer(t)
	d := newTestDriver(t, f, nil)

	handle, err := d.ExportProject(context.Background(), ExportRequest{
		Target: ExportTargetProject, ProjectID: 7, Format: "YOLO 1.1",
	})
	if err != nil {
		t.Fatalf("ExportProject: %v", err)
	}
	done := waitForExportTerminal(t, d, handle.ID)
	if done.Status != AnnotateStatusCompleted {
		t.Fatalf("status = %s, want completed", done.Status)
	}
	if err := d.CancelExport(handle.ID); err == nil {
		t.Fatal("CancelExport on completed handle succeeded, want error")
	}
}

func TestExport_GetFilePath_UnknownHandle_ReturnsError(t *testing.T) {
	f := newFakeCVATServer(t)
	d := newTestDriver(t, f, nil)

	if _, err := d.GetExportFilePath("exp_missing"); err == nil {
		t.Fatal("GetExportFilePath unknown handle succeeded, want error")
	}
}

func TestDriver_ListExportFormats(t *testing.T) {
	f := newFakeCVATServer(t)
	d := newTestDriver(t, f, nil)

	formats, err := d.ListExportFormats(context.Background())
	if err != nil {
		t.Fatalf("ListExportFormats: %v", err)
	}
	if len(formats.Exporters) == 0 || formats.Exporters[0].Name != "YOLO 1.1" {
		t.Fatalf("formats = %+v", formats)
	}
}

// --- Webhook 契约：幂等 + mapper 失效分发 ---

func TestHandleWebhook_LabelChange_InvalidatesMapperCache(t *testing.T) {
	f := newFakeCVATServer(t)
	d := newTestDriver(t, f, nil)

	// 预热 mapper 缓存
	if _, err := d.labelMapper.Resolve(context.Background(), 7, 0, "person", d.fetchLabels); err != nil {
		t.Fatalf("warm resolve: %v", err)
	}

	payload := &WebhookPayload{Action: "updated", Resource: "label"}
	payload.Object.ProjectID = 7
	if err := d.HandleWebhook(context.Background(), "updated", payload); err != nil {
		t.Fatalf("HandleWebhook: %v", err)
	}

	// 失效后再次 Resolve 必须重新 fetch（labels 端点被第二次调用）
	if _, err := d.labelMapper.Resolve(context.Background(), 7, 0, "person", d.fetchLabels); err != nil {
		t.Fatalf("resolve after invalidation: %v", err)
	}
	if got := f.requestCount("GET", "/api/labels"); got < 2 {
		t.Fatalf("labels fetch count after invalidation = %d, want >=2", got)
	}
}

func TestHandleWebhook_AnnotationChange_DoesNotInvalidateMapper(t *testing.T) {
	f := newFakeCVATServer(t)
	d := newTestDriver(t, f, nil)

	if _, err := d.labelMapper.Resolve(context.Background(), 7, 0, "person", d.fetchLabels); err != nil {
		t.Fatalf("warm resolve: %v", err)
	}

	payload := &WebhookPayload{Action: "created", Resource: "annotation"}
	payload.Object.ProjectID = 7
	if err := d.HandleWebhook(context.Background(), "created", payload); err != nil {
		t.Fatalf("HandleWebhook: %v", err)
	}

	// annotation 事件不失效 mapper → 后续 Resolve 走缓存，labels 拉取数不变
	if got := f.requestCount("GET", "/api/labels"); got != 1 {
		t.Fatalf("labels fetch count after annotation webhook = %d, want 1 (no invalidation)", got)
	}
}

func TestHandleWebhook_DuplicatePayload_IsIdempotent(t *testing.T) {
	f := newFakeCVATServer(t)
	d := newTestDriver(t, f, nil)

	payload := &WebhookPayload{Action: "updated", Resource: "label"}
	payload.Object.ProjectID = 7

	if err := d.HandleWebhook(context.Background(), "updated", payload); err != nil {
		t.Fatalf("first HandleWebhook: %v", err)
	}
	if err := d.HandleWebhook(context.Background(), "updated", payload); err != nil {
		t.Fatalf("second HandleWebhook: %v", err)
	}
	// 幂等命中：第二次不应再触发 mapper 失效（labels 拉取总数不超过 2 次：
	// 1 次预热 + 1 次首轮失效后重取）
	if got := f.requestCount("GET", "/api/labels"); got > 2 {
		t.Fatalf("labels fetch count = %d, duplicate webhook must be idempotent", got)
	}
}

func TestHandleWebhook_InvalidPayloadType_ReturnsError(t *testing.T) {
	f := newFakeCVATServer(t)
	d := newTestDriver(t, f, nil)

	if err := d.HandleWebhook(context.Background(), "created", "not-a-payload"); err == nil {
		t.Fatal("HandleWebhook with invalid payload type succeeded, want error")
	}
}

// TestHandleRawWebhook_SignatureEnforced 固定 webhook 安全契约：
// 未配置 webhook_secret 拒绝；签名缺失/不匹配拒绝；正确 HMAC-SHA256 裸 hex 签名放行。
func TestHandleRawWebhook_SignatureEnforced(t *testing.T) {
	f := newFakeCVATServer(t)
	cfg := map[string]any{"cvat_url": f.server.URL, "token": "t", "webhook_secret": "whsec", "data_dir": t.TempDir()}
	driver, err := NewCvatDriver(cfg, nil)
	if err != nil {
		t.Fatalf("NewCvatDriver: %v", err)
	}
	d := driver.(*CvatDriver)
	if err := d.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() { _ = d.Stop() }()

	body := []byte(`{"action":"updated","resource":"label","object":{"id":1,"project_id":7}}`)

	// 签名缺失 → 401
	code, _ := serveRawWebhook(t, d, body, "")
	if code != http.StatusUnauthorized {
		t.Fatalf("missing signature: code = %d, want 401", code)
	}

	// 错误签名 → 401
	code, _ = serveRawWebhook(t, d, body, "deadbeef")
	if code != http.StatusUnauthorized {
		t.Fatalf("bad signature: code = %d, want 401", code)
	}

	// 正确 HMAC-SHA256 裸 hex 签名 → 200
	correct := computeHMACHex(t, "whsec", body)
	code, respBody := serveRawWebhook(t, d, body, correct)
	if code != http.StatusOK {
		t.Fatalf("valid signature: code = %d, want 200 (resp=%s)", code, respBody)
	}
}

// TestHandleRawWebhook_RejectsWhenSecretNotConfigured 默认拒绝契约（S7 语义）。
func TestHandleRawWebhook_RejectsWhenSecretNotConfigured(t *testing.T) {
	f := newFakeCVATServer(t)
	cfg := map[string]any{"cvat_url": f.server.URL, "token": "t", "data_dir": t.TempDir()}
	driver, err := NewCvatDriver(cfg, nil)
	if err != nil {
		t.Fatalf("NewCvatDriver: %v", err)
	}
	d := driver.(*CvatDriver)
	if err := d.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() { _ = d.Stop() }()

	body := []byte(`{"action":"updated","resource":"label","object":{"id":1}}`)
	code, _ := serveRawWebhook(t, d, body, computeHMACHex(t, "whsec", body))
	if code != http.StatusUnauthorized {
		t.Fatalf("code = %d, want 401 when webhook_secret not configured", code)
	}
}

// --- LabelMapper 契约 ---

func TestLabelMapper_ResolvesAliasAndCaches(t *testing.T) {
	f := newFakeCVATServer(t)
	d := newTestDriver(t, f, nil)

	lm, err := d.labelMapper.Resolve(context.Background(), 7, 0, "PERSON", d.fetchLabels)
	if err != nil {
		t.Fatalf("resolve upper: %v", err)
	}
	if lm.CVATLabelID != 3 {
		t.Fatalf("label id = %d, want 3", lm.CVATLabelID)
	}

	// 别名解析（person 的别名组）
	if _, err := d.labelMapper.Resolve(context.Background(), 7, 0, "human", d.fetchLabels); err != nil {
		t.Fatalf("resolve alias: %v", err)
	}

	before := f.requestCount("GET", "/api/labels")
	if _, err := d.labelMapper.Resolve(context.Background(), 7, 0, "person", d.fetchLabels); err != nil {
		t.Fatalf("resolve cached: %v", err)
	}
	if f.requestCount("GET", "/api/labels") != before {
		t.Fatal("cached resolve re-fetched labels")
	}

	// 未知类名报错
	_, err = d.labelMapper.Resolve(context.Background(), 7, 0, "aeroplane", d.fetchLabels)
	if err == nil || !strings.Contains(err.Error(), "no CVAT label found") {
		t.Fatalf("unknown class err = %v, want no CVAT label found", err)
	}
}

// --- Store 契约（TTL 只清终态过期项） ---

func TestAnnotateStore_EnforceTTL_DeletesOnlyTerminatedExpired(t *testing.T) {
	dir := t.TempDir()
	store, err := NewBoltAnnotateStore(dir)
	if err != nil {
		t.Fatalf("NewBoltAnnotateStore: %v", err)
	}
	ctx := context.Background()

	old := time.Now().Add(-2 * time.Hour)
	newly := time.Now().Add(-time.Minute)

	expired := &AnnotateHandle{ID: "h_expired", Status: AnnotateStatusCompleted, EndedAt: &old, done: make(chan struct{})}
	fresh := &AnnotateHandle{ID: "h_fresh", Status: AnnotateStatusCompleted, EndedAt: &newly, done: make(chan struct{})}
	running := &AnnotateHandle{ID: "h_running", Status: AnnotateStatusRunning, EndedAt: &old, done: make(chan struct{})}

	for _, h := range []*AnnotateHandle{expired, fresh, running} {
		if err := store.Save(ctx, h); err != nil {
			t.Fatalf("save %s: %v", h.ID, err)
		}
	}

	deleted, err := store.EnforceTTL(ctx, time.Hour)
	if err != nil {
		t.Fatalf("EnforceTTL: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("deleted = %d, want 1", deleted)
	}
	if got, _ := store.Get(ctx, "h_expired"); got != nil {
		t.Fatal("expired completed handle not deleted")
	}
	if got, _ := store.Get(ctx, "h_fresh"); got == nil {
		t.Fatal("fresh handle deleted")
	}
	if got, _ := store.Get(ctx, "h_running"); got == nil {
		t.Fatal("running handle deleted by TTL")
	}
}

// --- 并发契约：Task 级多 Job 聚合（race 门禁覆盖并发字段访问） ---

func TestAnnotateTask_ConcurrentJobs_AggregatesProgress(t *testing.T) {
	f := newFakeCVATServer(t)
	d := newTestDriver(t, f, map[string]any{"max_concurrent_jobs": 2})

	taskID := 1
	handle, err := d.AnnotateTask(context.Background(), &AnnotateRequest{TaskID: taskID, Cleanup: CleanupAppend})
	if err != nil {
		t.Fatalf("AnnotateTask: %v", err)
	}

	deadline := time.Now().Add(10 * time.Second)
	var snap *AnnotateHandle
	for time.Now().Before(deadline) {
		// 与 waitForAnnotateTerminal 同语义：轮询 annotateStore 落盘副本而非内存
		// handle——finalizeHandle 先 Save 后移出 runningHandles，store 命中即代表
		// 落盘收尾完成，避免 TempDir 清理与异步落盘竞态（见 fake_server_test.go 注释）
		h, err := d.annotateStore.Get(context.Background(), handle.ID)
		if err == nil && h != nil {
			if h.Status == AnnotateStatusFailed {
				t.Fatalf("task annotate failed: %s", h.Error)
			}
			if h.Status == AnnotateStatusCompleted {
				snap = h
				break
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	if snap == nil {
		t.Fatal("AnnotateTask did not complete in time")
	}
	if snap.Progress != 1 {
		t.Fatalf("progress = %d, want 1 (single job in fake task)", snap.Progress)
	}
	ann := f.annotations(11)
	found := false
	for _, s := range ann.Shapes {
		if s.Source == "auto" {
			found = true
		}
	}
	if !found {
		t.Fatal("task-level annotate did not write auto shapes")
	}
}

var _ = fmt.Sprintf // 保持 fmt 引用（断言辅助扩展点）
