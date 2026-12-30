package api

import (
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/DavidSche/raven-go/internal/simulation"
	"github.com/DavidSche/raven-go/internal/store"
)

const (
	simulationMaxImageBytes = 25 << 20  // 25MB
	simulationMaxVideoBytes = 200 << 20 // 200MB
)

type SimulationHandler struct {
	service   *simulation.Service
	dataStore store.Store
}

func NewSimulationHandler(service *simulation.Service, dataStore store.Store) *SimulationHandler {
	return &SimulationHandler{service: service, dataStore: dataStore}
}

// ListModels GET /api/v1/simulation/models
func (h *SimulationHandler) ListModels(c *gin.Context) {
	models := h.service.ListModels()
	RespondOK(c, gin.H{"models": models})
}

// Predict POST /api/v1/simulation/predict
//
// 请求体为 multipart/form-data：
//   - image:     图片文件（JPEG/PNG，≤25MB）
//   - model_key: 模型 key
//   - config:    SimulationConfig 的 JSON 字符串
//
// 响应：PredictResult（含 detections + 性能分解 + engine_cache_hit + 回显 config）
func (h *SimulationHandler) Predict(c *gin.Context) {
	// 全局 MaxBodyMiddleware 已跳过本路径，这里显式设置 25MB 上限
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, simulationMaxImageBytes)

	file, _, err := c.Request.FormFile("image")
	if err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "missing image field: "+err.Error())
		return
	}
	defer file.Close()

	modelKey := c.PostForm("model_key")
	if modelKey == "" {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "model_key is required")
		return
	}

	configStr := c.PostForm("config")
	var cfg simulation.SimulationConfig
	if configStr != "" {
		if err := json.Unmarshal([]byte(configStr), &cfg); err != nil {
			RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "invalid config JSON: "+err.Error())
			return
		}
	}

	decodeStart := time.Now()
	img, _, err := image.Decode(file)
	if err != nil {
		RespondError(c, http.StatusBadRequest, "DECODE_FAILED", fmt.Sprintf("failed to decode image: %v", err))
		return
	}
	decodeMs := time.Since(decodeStart).Milliseconds()

	result, err := h.service.Predict(img, modelKey, cfg)
	if err != nil {
		RespondError(c, http.StatusBadRequest, "PREDICT_FAILED", err.Error())
		return
	}
	result.DecodeMs = decodeMs

	RespondOK(c, result)
}

// PredictVideo POST /api/v1/simulation/predict/video
//
// 请求体为 multipart/form-data：
//   - video:             视频文件（≤200MB）
//   - model_key:         模型 key
//   - config:            SimulationConfig 的 JSON 字符串
//   - frame_interval_sec: 帧采样间隔（秒，可选，默认 2）
//
// 响应：PredictVideoResult（含 frames 数组 + 总帧数 + 视频尺寸 + 时长）
func (h *SimulationHandler) PredictVideo(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, simulationMaxVideoBytes)

	file, _, err := c.Request.FormFile("video")
	if err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "missing video field: "+err.Error())
		return
	}
	defer file.Close()

	videoData, err := io.ReadAll(file)
	if err != nil {
		RespondError(c, http.StatusBadRequest, "READ_FAILED", "failed to read video: "+err.Error())
		return
	}

	modelKey := c.PostForm("model_key")
	if modelKey == "" {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "model_key is required")
		return
	}

	configStr := c.PostForm("config")
	var cfg simulation.SimulationConfig
	if configStr != "" {
		if err := json.Unmarshal([]byte(configStr), &cfg); err != nil {
			RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "invalid config JSON: "+err.Error())
			return
		}
	}

	frameIntervalSec := 2.0
	if intervalStr := c.PostForm("frame_interval_sec"); intervalStr != "" {
		if v, err := strconv.ParseFloat(intervalStr, 64); err == nil && v > 0 {
			frameIntervalSec = v
		}
	}

	result, err := h.service.PredictVideo(c.Request.Context(), videoData, modelKey, cfg, frameIntervalSec)
	if err != nil {
		RespondError(c, http.StatusBadRequest, "VIDEO_PREDICT_FAILED", err.Error())
		return
	}

	RespondOK(c, result)
}

// CleanupVideoTemp POST /api/v1/simulation/video-cleanup
//
// 清理视频处理产生的临时文件。
//
// 响应：{ removed: number }
func (h *SimulationHandler) CleanupVideoTemp(c *gin.Context) {
	count, err := h.service.CleanupVideoTemp()
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "CLEANUP_FAILED", err.Error())
		return
	}
	RespondOK(c, gin.H{"removed": count})
}
