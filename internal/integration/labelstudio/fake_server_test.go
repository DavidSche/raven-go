package labelstudio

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
// Test Oracle 约定（Q6-T02 Label Studio driver 层契约）
//   - 成功：driver 副作用正确发生（token 刷新、predictions 写回、
//     导出文件落地、handle 进入目标终态）
//   - 失败：fake server 返回错误码时 driver 进入明确失败态
//   - 所有等待均为完成信号/条件轮询，禁止固定 sleep
// ============================================================

// fakeLSPNG 生成一张 8x8 PNG 作为 LS 任务图片
func fakeLSPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	img.Set(4, 4, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

// defaultTestLabelConfig RectangleLabels 配置（与 convertDetections 的 tag 解析契约对齐）
const defaultTestLabelConfig = `<View><RectangleLabels name="label" toName="image"><Label value="person"/><Label value="car"/></RectangleLabels></View>`

// fakeLSServer 可编程的 Label Studio REST API fake。
// 记录请求，允许按路径前缀注入状态码；图片服务自带。
type fakeLSServer struct {
	t        *testing.T
	server   *httptest.Server
	mu       sync.Mutex
	paths    []string
	inject   map[string]int // path 前缀 → 强制状态码
	refreshN atomicInt32    // /api/token/refresh 调用次数
	// 可编程任务集（默认 1 个任务，带图片）
	tasks map[int]map[string]any // taskID → data
}

func newFakeLSServer(t *testing.T) *fakeLSServer {
	t.Helper()
	f := &fakeLSServer{
		t:      t,
		inject: map[string]int{},
		tasks:  map[int]map[string]any{1: {"image": "/data/task-1.png"}},
	}

	// 相对图片路径直接由 fake server 提供
	mux := http.NewServeMux()
	mux.HandleFunc("/data/task-1.png", func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(fakeLSPNG(t))
	})

	// POST /api/token/refresh — PAT 换 access token
	mux.HandleFunc("/api/token/refresh", func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		f.refreshN.Add(1)
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["refresh"] == "" {
			http.Error(w, "refresh token required", http.StatusBadRequest)
			return
		}
		writeJSONLS(w, map[string]string{"access": "access-token-1"})
	})

	// GET /api/projects?page_size=100 / GET /api/projects/{id}
	mux.HandleFunc("/api/projects", func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		if f.rejected(r.URL.Path, w) {
			return
		}
		writeJSONLS(w, LSProjectList{Count: 1, Results: []LSProject{{ID: 5, Title: "demo", LabelConfig: defaultTestLabelConfig}}})
	})
	mux.HandleFunc("/api/projects/", func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		if f.rejected(r.URL.Path, w) {
			return
		}
		// GET /api/projects/{id}/export?exportType=X — 原生导出
		if strings.HasSuffix(r.URL.Path, "/export") {
			_, _ = w.Write([]byte(`{"exported":true}`))
			return
		}
		id, err := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/api/projects/"))
		if err != nil {
			http.Error(w, "bad project id", http.StatusBadRequest)
			return
		}
		writeJSONLS(w, LSProject{ID: id, Title: "demo", LabelConfig: defaultTestLabelConfig})
	})

	// GET /api/tasks?project=&page=&page_size=
	mux.HandleFunc("/api/tasks", func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		if f.rejected(r.URL.Path, w) {
			return
		}
		results := make([]LSTask, 0, len(f.tasks))
		for id, data := range f.tasks {
			results = append(results, LSTask{ID: id, ProjectID: 5, Data: data})
		}
		writeJSONLS(w, LSTaskList{Count: len(results), Results: results})
	})

	// PATCH /api/tasks/{id} — 写回 predictions
	mux.HandleFunc("/api/tasks/", func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		if f.rejected(r.URL.Path, w) {
			return
		}
		if strings.HasSuffix(r.URL.Path, "/annotations") {
			w.WriteHeader(http.StatusCreated)
			return
		}
		w.WriteHeader(http.StatusOK)
	})

	// GET /api/health — 健康检查
	mux.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		writeJSONLS(w, map[string]string{"status": "UP"})
	})

	// POST /api/ml — ML Backend 注册（默认幂等已存在语义可经注入测试）
	mux.HandleFunc("/api/ml", func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		if f.rejected(r.URL.Path, w) {
			return
		}
		w.WriteHeader(http.StatusCreated)
	})

	f.server = httptest.NewServer(mux)
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeLSServer) record(r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.paths = append(f.paths, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
}

func (f *fakeLSServer) rejected(path string, w http.ResponseWriter) bool {
	for prefix, code := range f.inject {
		if strings.HasPrefix(path, prefix) {
			w.WriteHeader(code)
			return true
		}
	}
	return false
}

func (f *fakeLSServer) saw(method, pathPrefix string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.paths {
		if strings.HasPrefix(p, method+" "+pathPrefix) {
			return true
		}
	}
	return false
}

func (f *fakeLSServer) requestCount(method, pathPrefix string) int {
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

func writeJSONLS(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// newLSTestDriver 构造已启动的 LabelStudioDriver（PAT 模式，指向 fake server）。
// 调用方 cfg 显式提供的键不会被覆盖。
func newLSTestDriver(t *testing.T, f *fakeLSServer, cfg map[string]any) *LabelStudioDriver {
	t.Helper()
	if cfg == nil {
		cfg = map[string]any{}
	}
	if _, ok := cfg["ls_url"]; !ok {
		cfg["ls_url"] = f.server.URL
	}
	if _, ok := cfg["ls_api_token"]; !ok {
		cfg["ls_api_token"] = "refresh-token-1"
	}
	cfg["export_root_dir"] = t.TempDir()

	driver, err := NewLabelStudioDriver(cfg, &integration.InferenceService{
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
		t.Fatalf("NewLabelStudioDriver: %v", err)
	}
	d := driver.(*LabelStudioDriver)
	d.pushRetryDelay = time.Millisecond
	if err := d.Start(); err != nil {
		t.Fatalf("driver Start: %v", err)
	}
	t.Cleanup(func() { _ = d.Stop() })
	return d
}

// waitForLSAnnotateTerminal 等待标注 handle 进入终态（条件轮询）
func waitForLSAnnotateTerminal(t *testing.T, d *LabelStudioDriver, handleID string) *LSAnnotateHandle {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		h, err := d.GetAnnotateStatus(handleID)
		if err == nil {
			switch h.Status {
			case LSAnnotateCompleted, LSAnnotateCancelled, LSAnnotateFailed:
				return h
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("ls annotate handle %s did not reach terminal state in time", handleID)
	return nil
}

// waitForLSExportTerminal 等待导出 handle 进入终态（条件轮询）
func waitForLSExportTerminal(t *testing.T, d *LabelStudioDriver, handleID string) *LSExportHandle {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		h, err := d.GetExportStatus(handleID)
		if err == nil {
			switch h.Status {
			case LSAnnotateCompleted, LSAnnotateCancelled, LSAnnotateFailed:
				return h
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("ls export handle %s did not reach terminal state in time", handleID)
	return nil
}

var _ = fmt.Sprintf // 引用保持（断言扩展点）
