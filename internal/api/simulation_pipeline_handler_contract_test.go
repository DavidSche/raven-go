package api

// ============================================================================
// Q6-T05 simulation_pipeline_handler.go 契约测试（0% → 定向收口）
//
// Oracle（HTTP 可见契约，非实现细节）：
//   - PipelinePredict / PipelinePredictVideo：缺失 multipart 字段 →
//     400 BAD_REQUEST；pipeline_json 缺失/非法/model_key 缺失 → 400；
//     图片解码失败 → 400 DECODE_FAILED；未知模型 → 400 PIPELINE_FAILED /
//     PIPELINE_VIDEO_FAILED（executeWithState: model not found）
//   - PipelineRun / PipelineRunVideo：run_json 缺失/非法 → 400；
//     profile_name 缺失 → 400；未知 Profile → 404 NOT_FOUND；
//     Profile 无 stages → 400；版本不匹配 → 409 VERSION_MISMATCH；
//     Profile 命中后未知模型/坏视频 → 400 PIPELINE_FAILED / PIPELINE_VIDEO_FAILED
// ============================================================================

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
)

// ─── 测试装配 ────────────────────────────────────────────────────────────────

type simulationHandlerFixture struct {
	router *gin.Engine
	store  store.Store
}

// newSimulationHandlerFixture 与 route_contract_matrix 相同装配：
// 真实 inference.Manager（零模型）+ simulation.Service + sqlite store。
func newSimulationHandlerFixture(t *testing.T) *simulationHandlerFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)

	cfg := &config.Config{
		Server:  config.ServerConfig{Mode: gin.TestMode, JWTSecret: "sim-test-secret"},
		Channel: config.ChannelConfig{FrameQueueSize: 4},
		AI:      config.AIConfig{Models: map[string]config.ModelConfig{}},
		Runtime: config.RuntimeConfig{Inference: config.InferenceConfig{
			NumWorkers: 1, MaxBatch: 1, QueueSize: 4,
		}},
	}
	infMgr, err := inference.NewManager(cfg)
	if err != nil {
		t.Fatalf("inference manager: %v", err)
	}
	t.Cleanup(func() { infMgr.Stop() })

	sqlStore, err := store.NewStore(config.StoreConfig{Driver: "sqlite", DSN: t.TempDir() + "/sim.db"})
	if err != nil {
		t.Fatalf("sqlite store: %v", err)
	}
	t.Cleanup(func() { _ = sqlStore.Close() })

	h := NewSimulationHandler(newContractSimulationService(cfg, infMgr), sqlStore)

	router := gin.New()
	sim := router.Group("/api/v1/simulation")
	sim.POST("/pipeline/predict", h.PipelinePredict)
	sim.POST("/pipeline/run", h.PipelineRun)
	sim.POST("/pipeline/predict/video", h.PipelinePredictVideo)
	sim.POST("/pipeline/run/video", h.PipelineRunVideo)
	return &simulationHandlerFixture{router: router, store: sqlStore}
}

// tinyPNG 生成 2x2 的最小 PNG（走真实 image/png 编码器）。
func tinyPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

// multipartBody 构造 multipart/form-data 请求体。
func multipartBody(t *testing.T, fields map[string]string, files map[string][]byte) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for k, v := range fields {
		if err := w.WriteField(k, v); err != nil {
			t.Fatalf("write field %s: %v", k, err)
		}
	}
	for k, data := range files {
		fw, err := w.CreateFormFile(k, k)
		if err != nil {
			t.Fatalf("create form file %s: %v", k, err)
		}
		if _, err := fw.Write(data); err != nil {
			t.Fatalf("write file %s: %v", k, err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}
	return &buf, w.FormDataContentType()
}

// doSimMultipart 发送 multipart 请求并返回响应。
func doSimMultipart(t *testing.T, router *gin.Engine, path string, fields map[string]string, files map[string][]byte) *httptest.ResponseRecorder {
	t.Helper()
	body, contentType := multipartBody(t, fields, files)
	req := httptest.NewRequest(http.MethodPost, path, body)
	req.Header.Set("Content-Type", contentType)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func assertSimError(t *testing.T, w *httptest.ResponseRecorder, wantStatus int, wantCode string) {
	t.Helper()
	if w.Code != wantStatus {
		t.Fatalf("status = %d, want %d (body: %s)", w.Code, wantStatus, w.Body.String())
	}
	var env struct {
		Success bool `json:"success"`
		Error   *struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode envelope: %v (body: %s)", err, w.Body.String())
	}
	if env.Success || env.Error == nil || env.Error.Code != wantCode {
		t.Errorf("error code = %+v, want %q", env.Error, wantCode)
	}
}

// seedProfile 落库一个 Profile 记录。
func seedProfile(t *testing.T, st store.Store, name string, version int, stages []model.PipelineStageDef) {
	t.Helper()
	rec := &model.ProfileRecord{
		Name:     name,
		ModelKey: "ghost-model",
		Version:  version,
		Pipeline: &model.PipelineDef{Stages: stages},
	}
	if err := st.SaveProfile(t.Context(), rec); err != nil {
		t.Fatalf("save profile: %v", err)
	}
}

// ─── PipelinePredict ─────────────────────────────────────────────────────────

func TestPipelinePredictValidation(t *testing.T) {
	f := newSimulationHandlerFixture(t)
	const path = "/api/v1/simulation/pipeline/predict"

	// 缺 image 字段 → 400
	w := doSimMultipart(t, f.router, path, map[string]string{}, nil)
	assertSimError(t, w, http.StatusBadRequest, "BAD_REQUEST")

	// 有 image 但缺 pipeline_json → 400
	w2 := doSimMultipart(t, f.router, path, map[string]string{}, map[string][]byte{"image": tinyPNG(t)})
	assertSimError(t, w2, http.StatusBadRequest, "BAD_REQUEST")

	// pipeline_json 非法 JSON → 400
	w3 := doSimMultipart(t, f.router, path,
		map[string]string{"pipeline_json": "{invalid"}, map[string][]byte{"image": tinyPNG(t)})
	assertSimError(t, w3, http.StatusBadRequest, "BAD_REQUEST")

	// 缺 model_key → 400
	w4 := doSimMultipart(t, f.router, path,
		map[string]string{"pipeline_json": `{"stages":[]}`}, map[string][]byte{"image": tinyPNG(t)})
	assertSimError(t, w4, http.StatusBadRequest, "BAD_REQUEST")
}

func TestPipelinePredictDecodeFailure(t *testing.T) {
	f := newSimulationHandlerFixture(t)

	w := doSimMultipart(t, f.router, "/api/v1/simulation/pipeline/predict",
		map[string]string{"pipeline_json": `{"model_key":"m1","stages":[]}`},
		map[string][]byte{"image": []byte("this is not an image")})
	assertSimError(t, w, http.StatusBadRequest, "DECODE_FAILED")
}

func TestPipelinePredictUnknownModel(t *testing.T) {
	f := newSimulationHandlerFixture(t)

	// 装配为零模型：合法 PNG + 未知 model_key → 服务层模型未找到 → 400
	w := doSimMultipart(t, f.router, "/api/v1/simulation/pipeline/predict",
		map[string]string{"pipeline_json": `{"model_key":"ghost-model","stages":[]}`},
		map[string][]byte{"image": tinyPNG(t)})
	assertSimError(t, w, http.StatusBadRequest, "PIPELINE_FAILED")
}

// ─── PipelineRun ─────────────────────────────────────────────────────────────

func TestPipelineRunValidation(t *testing.T) {
	f := newSimulationHandlerFixture(t)
	const path = "/api/v1/simulation/pipeline/run"

	// 缺 image → 400
	w := doSimMultipart(t, f.router, path, map[string]string{}, nil)
	assertSimError(t, w, http.StatusBadRequest, "BAD_REQUEST")

	// 有 image 缺 run_json → 400
	w2 := doSimMultipart(t, f.router, path, map[string]string{}, map[string][]byte{"image": tinyPNG(t)})
	assertSimError(t, w2, http.StatusBadRequest, "BAD_REQUEST")

	// run_json 非法 JSON → 400
	w3 := doSimMultipart(t, f.router, path,
		map[string]string{"run_json": "{bad"}, map[string][]byte{"image": tinyPNG(t)})
	assertSimError(t, w3, http.StatusBadRequest, "BAD_REQUEST")

	// 缺 profile_name → 400
	w4 := doSimMultipart(t, f.router, path,
		map[string]string{"run_json": `{"version":1}`}, map[string][]byte{"image": tinyPNG(t)})
	assertSimError(t, w4, http.StatusBadRequest, "BAD_REQUEST")
}

func TestPipelineRunProfileContract(t *testing.T) {
	f := newSimulationHandlerFixture(t)
	const path = "/api/v1/simulation/pipeline/run"

	// 未知 Profile → 404
	w := doSimMultipart(t, f.router, path,
		map[string]string{"run_json": `{"profile_name":"no-such-profile"}`},
		map[string][]byte{"image": tinyPNG(t)})
	assertSimError(t, w, http.StatusNotFound, "NOT_FOUND")

	// Profile 无 stages → 400
	seedProfile(t, f.store, "p-nostages", 1, nil)
	w2 := doSimMultipart(t, f.router, path,
		map[string]string{"run_json": `{"profile_name":"p-nostages"}`},
		map[string][]byte{"image": tinyPNG(t)})
	assertSimError(t, w2, http.StatusBadRequest, "BAD_REQUEST")

	// 版本不匹配 → 409 VERSION_MISMATCH
	seedProfile(t, f.store, "p-versioned", 2, []model.PipelineStageDef{{Name: "decode", Enabled: true}})
	w3 := doSimMultipart(t, f.router, path,
		map[string]string{"run_json": `{"profile_name":"p-versioned","version":1}`},
		map[string][]byte{"image": tinyPNG(t)})
	assertSimError(t, w3, http.StatusConflict, "VERSION_MISMATCH")

	// Profile 命中 + 版本一致，但模型未装配 → 400 PIPELINE_FAILED
	w4 := doSimMultipart(t, f.router, path,
		map[string]string{"run_json": `{"profile_name":"p-versioned","version":2}`},
		map[string][]byte{"image": tinyPNG(t)})
	assertSimError(t, w4, http.StatusBadRequest, "PIPELINE_FAILED")
}

func TestPipelineRunDecodeFailure(t *testing.T) {
	f := newSimulationHandlerFixture(t)

	seedProfile(t, f.store, "p-decode", 1, []model.PipelineStageDef{{Name: "decode", Enabled: true}})
	w := doSimMultipart(t, f.router, "/api/v1/simulation/pipeline/run",
		map[string]string{"run_json": `{"profile_name":"p-decode","version":1}`},
		map[string][]byte{"image": []byte("garbage-not-an-image")})
	assertSimError(t, w, http.StatusBadRequest, "DECODE_FAILED")
}

// ─── PipelinePredictVideo ────────────────────────────────────────────────────

func TestPipelinePredictVideoValidation(t *testing.T) {
	f := newSimulationHandlerFixture(t)
	const path = "/api/v1/simulation/pipeline/predict/video"

	// 缺 video 字段 → 400
	w := doSimMultipart(t, f.router, path, map[string]string{}, nil)
	assertSimError(t, w, http.StatusBadRequest, "BAD_REQUEST")

	// 有 video 缺 pipeline_json → 400
	w2 := doSimMultipart(t, f.router, path, map[string]string{}, map[string][]byte{"video": []byte("raw-bytes")})
	assertSimError(t, w2, http.StatusBadRequest, "BAD_REQUEST")

	// pipeline_json 非法 → 400
	w3 := doSimMultipart(t, f.router, path,
		map[string]string{"pipeline_json": "{nope"}, map[string][]byte{"video": []byte("raw-bytes")})
	assertSimError(t, w3, http.StatusBadRequest, "BAD_REQUEST")

	// 缺 model_key → 400
	w4 := doSimMultipart(t, f.router, path,
		map[string]string{"pipeline_json": `{"stages":[]}`}, map[string][]byte{"video": []byte("raw-bytes")})
	assertSimError(t, w4, http.StatusBadRequest, "BAD_REQUEST")

	// 注：非法视频数据的端到端行为依赖环境是否安装 ffmpeg 二进制
	// （有 ffmpeg → 解码错误被容错吞掉，200 + total_frames=0；
	//   无 ffmpeg → decoder.Start 失败，400 PIPELINE_VIDEO_FAILED），
	// 跨环境不确定，不作为契约断言。发现项已记录至 playbook。
}

// ─── PipelineRunVideo ────────────────────────────────────────────────────────

func TestPipelineRunVideoValidation(t *testing.T) {
	f := newSimulationHandlerFixture(t)
	const path = "/api/v1/simulation/pipeline/run/video"

	// 缺 video → 400
	w := doSimMultipart(t, f.router, path, map[string]string{}, nil)
	assertSimError(t, w, http.StatusBadRequest, "BAD_REQUEST")

	// 有 video 缺 run_json → 400
	w2 := doSimMultipart(t, f.router, path, map[string]string{}, map[string][]byte{"video": []byte("raw")})
	assertSimError(t, w2, http.StatusBadRequest, "BAD_REQUEST")

	// run_json 非法 → 400
	w3 := doSimMultipart(t, f.router, path,
		map[string]string{"run_json": "{bad"}, map[string][]byte{"video": []byte("raw")})
	assertSimError(t, w3, http.StatusBadRequest, "BAD_REQUEST")

	// 缺 profile_name → 400
	w4 := doSimMultipart(t, f.router, path,
		map[string]string{"run_json": `{"version":1}`}, map[string][]byte{"video": []byte("raw")})
	assertSimError(t, w4, http.StatusBadRequest, "BAD_REQUEST")

	// 未知 Profile → 404
	w5 := doSimMultipart(t, f.router, path,
		map[string]string{"run_json": `{"profile_name":"ghost-profile"}`},
		map[string][]byte{"video": []byte("raw")})
	assertSimError(t, w5, http.StatusNotFound, "NOT_FOUND")

	// Profile 无 stages → 400
	seedProfile(t, f.store, "pv-nostages", 1, nil)
	w6 := doSimMultipart(t, f.router, path,
		map[string]string{"run_json": `{"profile_name":"pv-nostages"}`},
		map[string][]byte{"video": []byte("raw")})
	assertSimError(t, w6, http.StatusBadRequest, "BAD_REQUEST")

	// 版本不匹配 → 409
	seedProfile(t, f.store, "pv-versioned", 3, []model.PipelineStageDef{{Name: "decode", Enabled: true}})
	w7 := doSimMultipart(t, f.router, path,
		map[string]string{"run_json": `{"profile_name":"pv-versioned","version":2}`},
		map[string][]byte{"video": []byte("raw")})
	assertSimError(t, w7, http.StatusConflict, "VERSION_MISMATCH")
	// （坏视频数据分支同 PipelinePredictVideo：依赖 ffmpeg 环境不断言）
}
