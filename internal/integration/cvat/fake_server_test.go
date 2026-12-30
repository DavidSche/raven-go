package cvat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/integration"
	"github.com/DavidSche/raven-go/pkg/types"
)

// ============================================================
// Test Oracle 约定（Q6-T02 CVAT driver 层契约）
//   - 成功：driver 副作用正确发生（fake server 收到预期请求、
//     handle 进入目标终态、标注写入 CVAT）
//   - 失败：fake server 返回错误码时 driver 进入明确失败态
//   - 所有等待均为完成信号/条件轮询，禁止固定 sleep
// ============================================================

// fakeDetectionPNG 生成一张 8x8 PNG 图片作为 CVAT 帧数据
func fakeDetectionPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	img.Set(4, 4, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

// fakeCVATServer 可编程的 CVAT REST API fake。
// 记录收到的请求（method+path+query），允许按路径前缀注入状态码。
type fakeCVATServer struct {
	t       *testing.T
	server  *httptest.Server
	mu      sync.Mutex
	paths   []string
	inject  map[string]int // path 前缀 → 强制状态码
	annMu   sync.Mutex
	annData map[int]*LabeledData // jobID → 当前标注
}

func newFakeCVATServer(t *testing.T) *fakeCVATServer {
	t.Helper()
	f := &fakeCVATServer{
		t:      t,
		inject: map[string]int{},
		annData: map[int]*LabeledData{
			11: {Version: 1, Shapes: []LabeledShape{{
				Type: ShapeTypeRectangle, LabelID: 9, Frame: 0, Source: "manual",
				Points: []float64{0, 0, 2, 2},
			}}},
		},
	}
	mux := http.NewServeMux()

	// /api/jobs/{id}、/api/jobs/{id}/annotations、/api/jobs/{id}/data
	mux.HandleFunc("/api/jobs/", func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		if f.rejected(r.URL.Path, w) {
			return
		}
		// 路径形态：/api/jobs/{id}[/annotations|/data]
		rest := strings.TrimPrefix(r.URL.Path, "/api/jobs/")
		segs := strings.Split(rest, "/")
		jobID, err := strconv.Atoi(segs[0])
		if err != nil {
			http.Error(w, "bad job id", http.StatusBadRequest)
			return
		}

		// GET /api/jobs/{id}/data?number=N — 帧图片
		if len(segs) == 2 && segs[1] == "data" {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(fakeDetectionPNG(t))
			return
		}

		// /api/jobs/{id}/annotations — GET/PUT/PATCH/DELETE
		if len(segs) == 2 && segs[1] == "annotations" {
			f.annMu.Lock()
			defer f.annMu.Unlock()
			cur := f.annData[jobID]
			if cur == nil {
				cur = &LabeledData{Version: 0}
			}
			switch r.Method {
			case http.MethodGet:
				writeJSON(w, cur)
			case http.MethodPut: // UpdateAnnotations：全量替换
				var body LabeledData
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					http.Error(w, "bad body", http.StatusBadRequest)
					return
				}
				body.Version = cur.Version + 1
				f.annData[jobID] = &body
				writeJSON(w, body)
			case http.MethodPatch: // PatchAnnotations：追加
				var body LabeledData
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					http.Error(w, "bad body", http.StatusBadRequest)
					return
				}
				cur.Shapes = append(cur.Shapes, body.Shapes...)
				cur.Version++
				writeJSON(w, cur)
			case http.MethodDelete: // DeleteAnnotations：清空
				f.annData[jobID] = &LabeledData{Version: cur.Version + 1}
				w.WriteHeader(http.StatusNoContent)
			default:
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			}
			return
		}

		// GET /api/jobs/{id} — Job 详情
		if r.Method == http.MethodGet {
			writeJSON(w, Job{ID: jobID, TaskID: 1, StartFrame: 0, StopFrame: 0})
			return
		}
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	})

	// /api/tasks、/api/tasks/{id}
	mux.HandleFunc("/api/tasks", func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		writeJSON(w, TaskList{Count: 1, Results: []Task{{ID: 1, ProjectID: 7, StartFrame: 0, StopFrame: 0}}})
	})
	mux.HandleFunc("/api/tasks/", func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		if f.rejected(r.URL.Path, w) {
			return
		}
		if strings.HasSuffix(r.URL.Path, "/dataset/export") {
			writeJSON(w, map[string]string{"rq_id": "rq-1"})
			return
		}
		rest := strings.TrimPrefix(r.URL.Path, "/api/tasks/")
		taskID, err := strconv.Atoi(strings.Split(rest, "/")[0])
		if err != nil {
			http.Error(w, "bad task id", http.StatusBadRequest)
			return
		}
		writeJSON(w, Task{ID: taskID, ProjectID: 7, StartFrame: 0, StopFrame: 0,
			Jobs: JobList{Count: 1, Results: []Job{{ID: 11, TaskID: taskID, StartFrame: 0, StopFrame: 0}}}})
	})

	// GET /api/labels?task_id= 或 ?project_id=
	mux.HandleFunc("/api/labels", func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		writeJSON(w, PaginatedLabelList{Count: 1, Results: []Label{
			{ID: 3, Name: "person", ProjectID: 7},
		}})
	})

	// /api/projects、/api/projects/{id}[/dataset/export]
	mux.HandleFunc("/api/projects", func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		writeJSON(w, ProjectList{Count: 1, Results: []Project{{ID: 7, Name: "demo"}}})
	})
	mux.HandleFunc("/api/projects/", func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		if f.rejected(r.URL.Path, w) {
			return
		}
		if strings.HasSuffix(r.URL.Path, "/dataset/export") {
			writeJSON(w, map[string]string{"rq_id": "rq-1"})
			return
		}
		writeJSON(w, Project{ID: 7, Name: "demo"})
	})

	// GET /api/requests/{rq_id} — 异步导出状态轮询（一次性成功）
	mux.HandleFunc("/api/requests/", func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		writeJSON(w, ExportRequestStatus{Status: "finished", Progress: 1,
			ResultURL: f.server.URL + "/download/dataset.zip"})
	})

	// GET /download/dataset.zip — 导出结果下载
	mux.HandleFunc("/download/", func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		_, _ = w.Write([]byte("zip-bytes"))
	})

	// GET /api/server/annotation/formats — 健康检查 + 导出格式列表
	mux.HandleFunc("/api/server/annotation/formats", func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		writeJSON(w, ExportFormatListResponse{Exporters: []ExportFormatInfo{
			{Name: "YOLO 1.1", Ext: "zip", Enabled: true, Dimension: "2d"},
		}})
	})

	// POST /api/auth/login — login 认证模式
	mux.HandleFunc("/api/auth/login", func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		var creds map[string]string
		_ = json.NewDecoder(r.Body).Decode(&creds)
		if creds["username"] != "svc" || creds["password"] != "pw" {
			http.Error(w, "invalid credentials", http.StatusUnauthorized)
			return
		}
		writeJSON(w, map[string]string{"key": "issued-token"})
	})

	// /api/webhooks — 注册 webhook
	mux.HandleFunc("/api/webhooks", func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		writeJSON(w, WebhookInfo{ID: 42, TargetURL: "http://raven/api", IsActive: true})
	})

	f.server = httptest.NewServer(mux)
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeCVATServer) record(r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.paths = append(f.paths, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
}

// rejected 按路径前缀注入强制状态码（错误路径 Oracle）
func (f *fakeCVATServer) rejected(path string, w http.ResponseWriter) bool {
	for prefix, code := range f.inject {
		if strings.HasPrefix(path, prefix) {
			w.WriteHeader(code)
			return true
		}
	}
	return false
}

func (f *fakeCVATServer) saw(method, pathPrefix string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.paths {
		if strings.HasPrefix(p, method+" "+pathPrefix) {
			return true
		}
	}
	return false
}

// sawAuthHeader 校验最近同类请求携带了 Authorization 头（认证契约）
func (f *fakeCVATServer) requestCount(method, pathPrefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, p := range f.paths {
		if strings.HasPrefix(p, method+" "+pathPrefix) {
			n++
		}
	}
	return n
}

// annotations 返回 fake server 中 job 的当前标注（供写入断言）
func (f *fakeCVATServer) annotations(jobID int) LabeledData {
	f.annMu.Lock()
	defer f.annMu.Unlock()
	if d := f.annData[jobID]; d != nil {
		return *d
	}
	return LabeledData{}
}

// replaceAnnotations 直接改写 fake server 中 job 的标注（fixture 用）
func (f *fakeCVATServer) replaceAnnotations(jobID int, data LabeledData) {
	f.annMu.Lock()
	defer f.annMu.Unlock()
	f.annData[jobID] = &data
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// newTestDriver 构造已启动的 CvatDriver（默认 token 认证，指向 fake server）。
// 调用方 cfg 中显式提供的 auth_mode/username/password 不会被覆盖。
func newTestDriver(t *testing.T, f *fakeCVATServer, cfg map[string]any) *CvatDriver {
	t.Helper()
	if cfg == nil {
		cfg = map[string]any{}
	}
	if _, ok := cfg["cvat_url"]; !ok {
		cfg["cvat_url"] = f.server.URL
	}
	if _, ok := cfg["auth_mode"]; !ok {
		cfg["auth_mode"] = "token"
		cfg["token"] = "test-token"
	}
	cfg["data_dir"] = t.TempDir()
	cfg["export_root_dir"] = t.TempDir()

	driver, err := NewCvatDriver(cfg, &integration.InferenceService{
		Detect: func(ctx context.Context, img image.Image, modelKey string) ([]*types.Detection, error) {
			return []*types.Detection{{
				ClassID:   0,
				ClassName: "person",
				Score:     0.9,
				Box:       image.Rect(1, 1, 6, 6),
			}}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewCvatDriver: %v", err)
	}
	d := driver.(*CvatDriver)
	d.exportPollInterval = 5 * time.Millisecond

	if err := d.Start(); err != nil {
		t.Fatalf("driver Start: %v", err)
	}
	t.Cleanup(func() { _ = d.Stop() })
	return d
}

// waitForAnnotateTerminal 等待标注 handle 进入终态，且落盘收尾完成（条件轮询，无固定 sleep）。
//
// 为什么不能在内存 handle 进入终态时立即返回：runAnnotateJob/runAnnotateTask 的
// defer 顺序是 setStatus(Completed)（close done）→ 日志 → finalizeHandle（先
// annotateStore.Save 落盘再移出 runningHandles）。若测试看到终态立即返回，
// t.TempDir 的 RemoveAll 清理会与 finalizeHandle 的落盘写竞态——Windows 上
// 全仓并发压力下实测报 "TempDir RemoveAll cleanup: ... The directory is not empty"
// （2026-09-21 Q6-T09 shuffle 治理，D 类→B 类测试基建缺陷）。
//
// 确定信号：finalizeHandle 先 Save 后从 runningHandles 删除，故「store 反序列化
// 副本命中 + 终态」⇒ 所有落盘写已完成。返回 store 副本（Status/Progress/Error
// 为序列化字段，与内存 handle 读取语义一致）。
func waitForAnnotateTerminal(t *testing.T, d *CvatDriver, handleID string) *AnnotateHandle {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		h, err := d.annotateStore.Get(context.Background(), handleID)
		if err == nil && h != nil {
			switch h.Status {
			case AnnotateStatusCompleted, AnnotateStatusCancelled, AnnotateStatusFailed:
				return h
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("annotate handle %s did not reach terminal state in time", handleID)
	return nil
}

// waitForExportTerminal 等待导出 handle 进入终态（条件轮询）
func waitForExportTerminal(t *testing.T, d *CvatDriver, handleID string) *ExportHandle {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		h, err := d.GetExportStatus(handleID)
		if err == nil {
			switch h.Status {
			case AnnotateStatusCompleted, AnnotateStatusCancelled, AnnotateStatusFailed:
				return h
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("export handle %s did not reach terminal state in time", handleID)
	return nil
}

var _ = fmt.Sprintf // 保持 fmt 引用（部分断言辅助函数使用）
