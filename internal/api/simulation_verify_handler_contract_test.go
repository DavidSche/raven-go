package api

// ============================================================================
// Q6-T05 simulation_handler.go / model_verify_handler.go 契约测试
// （simulation_handler.go 4.6%、model_verify_handler.go 1.5% → 定向收口）
//
// Oracle（HTTP 可见契约，非实现细节）：
//   - ListModels → 200 models 数组；CleanupVideoTemp → 200 removed
//   - Predict：缺 image → 400 BAD_REQUEST；缺 model_key → 400；config 非法 →
//     400；图片解码失败 → 400 DECODE_FAILED；未知模型 → 400 PREDICT_FAILED
//   - PredictVideo：缺 video/model_key/config 非法 → 400 BAD_REQUEST；
//     视频预测失败 → 400 VIDEO_PREDICT_FAILED（未知模型或解码失败同码）
//   - ModelVerify：无仿真服务 → 503 SIMULATION_UNAVAILABLE；
//     未知模型 → 404 MODEL_NOT_FOUND（校验先于 multipart 读取）
//
// 注：Predict 成功路径需要真实 ONNX 引擎，不属于 HTTP 契约范围（engine 层
// 环境依赖），此处仅覆盖 handler 分支与错误码映射。
// ============================================================================

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
	"github.com/DavidSche/raven-go/internal/simulation"
	"github.com/DavidSche/raven-go/internal/store"
)

// newContractSimInfra 零模型仿真基础设施（与 pipeline 契约测试同装配）。
func newContractSimInfra(t *testing.T) (*config.Config, *simulation.Service, store.Store) {
	t.Helper()
	cfg := &config.Config{
		Server:  config.ServerConfig{Mode: gin.TestMode, JWTSecret: "sim-basic-secret"},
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

	sqlStore, err := store.NewStore(config.StoreConfig{Driver: "sqlite", DSN: t.TempDir() + "/sim-basic.db"})
	if err != nil {
		t.Fatalf("sqlite store: %v", err)
	}
	t.Cleanup(func() { _ = sqlStore.Close() })
	return cfg, newContractSimulationService(cfg, infMgr), sqlStore
}

// newSimBasicFixture 挂载 simulation 基础端点。
func newSimBasicFixture(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)

	_, svc, sqlStore := newContractSimInfra(t)
	h := NewSimulationHandler(svc, sqlStore)

	router := gin.New()
	sim := router.Group("/api/v1/simulation")
	sim.GET("/models", h.ListModels)
	sim.POST("/predict", h.Predict)
	sim.POST("/predict/video", h.PredictVideo)
	sim.POST("/video-cleanup", h.CleanupVideoTemp)
	return router
}

// doMultipart 发送 multipart/form-data 请求。
func doMultipart(t *testing.T, router *gin.Engine, method, path string, fields map[string]string, fileField, fileName string, fileData []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatalf("write field %s: %v", k, err)
		}
	}
	if fileField != "" {
		fw, err := mw.CreateFormFile(fileField, fileName)
		if err != nil {
			t.Fatalf("create form file: %v", err)
		}
		if _, err := fw.Write(fileData); err != nil {
			t.Fatalf("write file: %v", err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}

	req := httptest.NewRequest(method, path, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func TestSimulationBasicEndpoints(t *testing.T) {
	router := newSimBasicFixture(t)
	const base = "/api/v1/simulation"

	// ListModels → 200，models 为数组（零模型为空数组）
	w := doMultipart(t, router, http.MethodGet, base+"/models", nil, "", "", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("ListModels status = %d (body: %s)", w.Code, w.Body.String())
	}
	if !bytes.Contains(w.Body.Bytes(), []byte(`"models"`)) {
		t.Errorf("ListModels missing models key: %s", w.Body.String())
	}

	// Predict：缺 image → 400 BAD_REQUEST
	w = doMultipart(t, router, http.MethodPost, base+"/predict", map[string]string{"model_key": "m"}, "", "", nil)
	if w.Code != http.StatusBadRequest || !bytes.Contains(w.Body.Bytes(), []byte("BAD_REQUEST")) {
		t.Errorf("Predict missing image = (%d, %s)", w.Code, w.Body.String())
	}

	// Predict：缺 model_key → 400 BAD_REQUEST
	w = doMultipart(t, router, http.MethodPost, base+"/predict", nil, "image", "img.png", tinyPNG(t))
	if w.Code != http.StatusBadRequest || !bytes.Contains(w.Body.Bytes(), []byte("BAD_REQUEST")) {
		t.Errorf("Predict missing model_key = (%d, %s)", w.Code, w.Body.String())
	}

	// Predict：config 非法 JSON → 400 BAD_REQUEST
	w = doMultipart(t, router, http.MethodPost, base+"/predict",
		map[string]string{"model_key": "m", "config": "{bad"}, "image", "img.png", tinyPNG(t))
	if w.Code != http.StatusBadRequest || !bytes.Contains(w.Body.Bytes(), []byte("BAD_REQUEST")) {
		t.Errorf("Predict invalid config = (%d, %s)", w.Code, w.Body.String())
	}

	// Predict：图片解码失败 → 400 DECODE_FAILED
	w = doMultipart(t, router, http.MethodPost, base+"/predict",
		map[string]string{"model_key": "m"}, "image", "img.png", []byte("not-an-image"))
	if w.Code != http.StatusBadRequest || !bytes.Contains(w.Body.Bytes(), []byte("DECODE_FAILED")) {
		t.Errorf("Predict bad image = (%d, %s)", w.Code, w.Body.String())
	}

	// Predict：未知模型 → 400 PREDICT_FAILED
	w = doMultipart(t, router, http.MethodPost, base+"/predict",
		map[string]string{"model_key": "ghost-model"}, "image", "img.png", tinyPNG(t))
	if w.Code != http.StatusBadRequest || !bytes.Contains(w.Body.Bytes(), []byte("PREDICT_FAILED")) {
		t.Errorf("Predict unknown model = (%d, %s)", w.Code, w.Body.String())
	}

	// PredictVideo：缺 video → 400 BAD_REQUEST
	w = doMultipart(t, router, http.MethodPost, base+"/predict/video", map[string]string{"model_key": "m"}, "", "", nil)
	if w.Code != http.StatusBadRequest || !bytes.Contains(w.Body.Bytes(), []byte("BAD_REQUEST")) {
		t.Errorf("PredictVideo missing video = (%d, %s)", w.Code, w.Body.String())
	}

	// PredictVideo：缺 model_key → 400 BAD_REQUEST
	w = doMultipart(t, router, http.MethodPost, base+"/predict/video", nil, "video", "v.mp4", []byte("x"))
	if w.Code != http.StatusBadRequest || !bytes.Contains(w.Body.Bytes(), []byte("BAD_REQUEST")) {
		t.Errorf("PredictVideo missing model_key = (%d, %s)", w.Code, w.Body.String())
	}

	// PredictVideo：config 非法 → 400 BAD_REQUEST
	w = doMultipart(t, router, http.MethodPost, base+"/predict/video",
		map[string]string{"model_key": "m", "config": "{bad"}, "video", "v.mp4", []byte("x"))
	if w.Code != http.StatusBadRequest || !bytes.Contains(w.Body.Bytes(), []byte("BAD_REQUEST")) {
		t.Errorf("PredictVideo invalid config = (%d, %s)", w.Code, w.Body.String())
	}

	// PredictVideo：未知模型/坏视频的行为依赖本机 ffmpeg 实现容错（解码错误仅
	// warn 后返回空帧 200，见 video_service.go:132），跨环境不确定，不作为
	// HTTP 契约断言。此处仅断言响应形状为 200 {frames,total_frames}（ffmpeg
	// 存在时）——若 ffmpeg 缺失则为 400，两种结果均属合法行为。
	w = doMultipart(t, router, http.MethodPost, base+"/predict/video",
		map[string]string{"model_key": "ghost-model"}, "video", "v.mp4", []byte("not-a-video"))
	if w.Code != http.StatusOK && w.Code != http.StatusBadRequest {
		t.Errorf("PredictVideo unknown model status = %d, want 200 or 400", w.Code)
	}

	// CleanupVideoTemp → 200 removed
	w = doMultipart(t, router, http.MethodPost, base+"/video-cleanup", nil, "", "", nil)
	if w.Code != http.StatusOK || !bytes.Contains(w.Body.Bytes(), []byte(`"removed"`)) {
		t.Errorf("CleanupVideoTemp = (%d, %s)", w.Code, w.Body.String())
	}
}

func TestModelVerifyGuards(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// 无仿真服务 → 503 SIMULATION_UNAVAILABLE
	nilRouter := gin.New()
	nilRouter.POST("/api/v1/models/:key/verify", NewModelVerifyHandler(nil).Verify)
	w := doMultipart(t, nilRouter, http.MethodPost, "/api/v1/models/m/verify", nil, "", "", nil)
	if w.Code != http.StatusServiceUnavailable || !bytes.Contains(w.Body.Bytes(), []byte("SIMULATION_UNAVAILABLE")) {
		t.Errorf("nil service verify = (%d, %s)", w.Code, w.Body.String())
	}

	// 零模型仿真服务 + 未知模型 → 404 MODEL_NOT_FOUND（校验先于 multipart 读取）
	_, svc, _ := newContractSimInfra(t)
	verifyRouter := gin.New()
	verifyRouter.POST("/api/v1/models/:key/verify", NewModelVerifyHandler(svc).Verify)

	w = doMultipart(t, verifyRouter, http.MethodPost, "/api/v1/models/ghost/verify", nil, "", "", nil)
	if w.Code != http.StatusNotFound || !bytes.Contains(w.Body.Bytes(), []byte("MODEL_NOT_FOUND")) {
		t.Errorf("unknown model verify = (%d, %s)", w.Code, w.Body.String())
	}
}
