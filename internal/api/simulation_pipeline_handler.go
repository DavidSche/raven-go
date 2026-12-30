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
)

// PipelinePredict POST /api/v1/simulation/pipeline/predict
//
// 请求体为 multipart/form-data：
//   - image:         图片文件（JPEG/PNG，≤25MB）
//   - pipeline_json: SimulationPipelineConfig 的 JSON 字符串
//
// 响应：SimulationPipelineResult（含 detections + tracks + events + stage_timing）
func (h *SimulationHandler) PipelinePredict(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, simulationMaxImageBytes)

	file, _, err := c.Request.FormFile("image")
	if err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "missing image field: "+err.Error())
		return
	}
	defer file.Close()

	pipelineJSON := c.PostForm("pipeline_json")
	if pipelineJSON == "" {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "pipeline_json is required")
		return
	}

	var cfg simulation.SimulationPipelineConfig
	if err := json.Unmarshal([]byte(pipelineJSON), &cfg); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "invalid pipeline_json: "+err.Error())
		return
	}

	if cfg.ModelKey == "" {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "model_key in pipeline_json is required")
		return
	}

	decodeStart := time.Now()
	img, _, err := image.Decode(file)
	if err != nil {
		RespondError(c, http.StatusBadRequest, "DECODE_FAILED", fmt.Sprintf("failed to decode image: %v", err))
		return
	}
	decodeMs := time.Since(decodeStart).Milliseconds()

	result, err := h.service.PipelinePredict(c.Request.Context(), img, cfg)
	if err != nil {
		RespondError(c, http.StatusBadRequest, "PIPELINE_FAILED", err.Error())
		return
	}
	result.DecodeMs = decodeMs

	RespondOK(c, result)
}

// PipelineRunRequest POST /api/v1/simulation/pipeline/run 的请求参数
type PipelineRunRequest struct {
	ProfileName string                       `json:"profile_name"`
	Version     int                          `json:"version"`
	Override    *simulation.PipelineOverride `json:"override,omitempty"`
	Config      *simulation.SimulationConfig `json:"config,omitempty"`
}

// PipelineRun POST /api/v1/simulation/pipeline/run
//
// 接受 profile_name + version + override，后端编译 Profile 为 SimulationPipelineConfig 后执行。
// 这确保仿真与生产使用完全相同的 Pipeline 配置。
//
// 请求体为 multipart/form-data：
//   - image:         图片文件（JPEG/PNG，≤25MB）
//   - run_json:      PipelineRunRequest 的 JSON 字符串
//
// 响应：SimulationPipelineResult + profile_meta
func (h *SimulationHandler) PipelineRun(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, simulationMaxImageBytes)

	file, _, err := c.Request.FormFile("image")
	if err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "missing image field: "+err.Error())
		return
	}
	defer file.Close()

	runJSON := c.PostForm("run_json")
	if runJSON == "" {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "run_json is required")
		return
	}

	var req PipelineRunRequest
	if err := json.Unmarshal([]byte(runJSON), &req); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "invalid run_json: "+err.Error())
		return
	}

	if req.ProfileName == "" {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "profile_name is required")
		return
	}

	// 从 store 获取 Profile
	profile, err := h.dataStore.GetProfile(c.Request.Context(), req.ProfileName)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "DB_ERROR", "failed to get profile: "+err.Error())
		return
	}
	if profile == nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "profile not found: "+req.ProfileName)
		return
	}
	if profile.Pipeline == nil || len(profile.Pipeline.Stages) == 0 {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "profile has no pipeline stages")
		return
	}

	// 版本校验（可选：version=0 表示跳过校验）
	if req.Version > 0 && profile.Version > 0 && req.Version != profile.Version {
		RespondError(c, http.StatusConflict, "VERSION_MISMATCH",
			fmt.Sprintf("profile version mismatch: requested=%d, current=%d", req.Version, profile.Version))
		return
	}

	// 编译 Profile → SimulationPipelineConfig
	profileStages := make([]simulation.ProfilePipelineStage, len(profile.Pipeline.Stages))
	for i, s := range profile.Pipeline.Stages {
		profileStages[i] = simulation.ProfilePipelineStage{
			Name:     s.Name,
			Enabled:  s.Enabled,
			Params:   s.Params,
			ModelKey: s.ModelKey,
		}
	}

	cfg, err := simulation.ResolveProfile(req.ProfileName, profile.ModelKey, profileStages, req.Override)
	if err != nil {
		RespondError(c, http.StatusBadRequest, "RESOLVE_FAILED", err.Error())
		return
	}
	cfg.Config = req.Config

	decodeStart := time.Now()
	img, _, err := image.Decode(file)
	if err != nil {
		RespondError(c, http.StatusBadRequest, "DECODE_FAILED", fmt.Sprintf("failed to decode image: %v", err))
		return
	}
	decodeMs := time.Since(decodeStart).Milliseconds()

	result, err := h.service.PipelinePredict(c.Request.Context(), img, *cfg)
	if err != nil {
		RespondError(c, http.StatusBadRequest, "PIPELINE_FAILED", err.Error())
		return
	}
	result.DecodeMs = decodeMs

	RespondOK(c, gin.H{
		"result": result,
		"profile_meta": gin.H{
			"name":    req.ProfileName,
			"version": profile.Version,
		},
	})
}

// PipelinePredictVideo POST /api/v1/simulation/pipeline/predict/video
//
// 接受视频文件 + pipeline_json，执行多帧 pipeline 仿真。
// 使用 PipelineExecutor.ExecuteMulti 保持 Tracker/RuleEngine 跨帧状态。
func (h *SimulationHandler) PipelinePredictVideo(c *gin.Context) {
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

	pipelineJSON := c.PostForm("pipeline_json")
	if pipelineJSON == "" {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "pipeline_json is required")
		return
	}

	var cfg simulation.SimulationPipelineConfig
	if err := json.Unmarshal([]byte(pipelineJSON), &cfg); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "invalid pipeline_json: "+err.Error())
		return
	}

	if cfg.ModelKey == "" {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "model_key in pipeline_json is required")
		return
	}

	frameIntervalSec := 2.0
	if intervalStr := c.PostForm("frame_interval_sec"); intervalStr != "" {
		if v, err := strconv.ParseFloat(intervalStr, 64); err == nil && v > 0 {
			frameIntervalSec = v
		}
	}

	result, err := h.service.PipelinePredictVideo(c.Request.Context(), videoData, cfg, frameIntervalSec)
	if err != nil {
		RespondError(c, http.StatusBadRequest, "PIPELINE_VIDEO_FAILED", err.Error())
		return
	}

	RespondOK(c, result)
}

// PipelineRunVideo POST /api/v1/simulation/pipeline/run/video
//
// 接受视频文件 + run_json（profile_name + version + override），基于 Profile 执行多帧 pipeline 仿真。
func (h *SimulationHandler) PipelineRunVideo(c *gin.Context) {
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

	runJSON := c.PostForm("run_json")
	if runJSON == "" {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "run_json is required")
		return
	}

	var req PipelineRunRequest
	if err := json.Unmarshal([]byte(runJSON), &req); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "invalid run_json: "+err.Error())
		return
	}

	if req.ProfileName == "" {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "profile_name is required")
		return
	}

	profile, err := h.dataStore.GetProfile(c.Request.Context(), req.ProfileName)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "DB_ERROR", "failed to get profile: "+err.Error())
		return
	}
	if profile == nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "profile not found: "+req.ProfileName)
		return
	}
	if profile.Pipeline == nil || len(profile.Pipeline.Stages) == 0 {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "profile has no pipeline stages")
		return
	}

	if req.Version > 0 && profile.Version > 0 && req.Version != profile.Version {
		RespondError(c, http.StatusConflict, "VERSION_MISMATCH",
			fmt.Sprintf("profile version mismatch: requested=%d, current=%d", req.Version, profile.Version))
		return
	}

	profileStages := make([]simulation.ProfilePipelineStage, len(profile.Pipeline.Stages))
	for i, s := range profile.Pipeline.Stages {
		profileStages[i] = simulation.ProfilePipelineStage{
			Name:     s.Name,
			Enabled:  s.Enabled,
			Params:   s.Params,
			ModelKey: s.ModelKey,
		}
	}

	cfg, err := simulation.ResolveProfile(req.ProfileName, profile.ModelKey, profileStages, req.Override)
	if err != nil {
		RespondError(c, http.StatusBadRequest, "RESOLVE_FAILED", err.Error())
		return
	}
	cfg.Config = req.Config

	frameIntervalSec := 2.0
	if intervalStr := c.PostForm("frame_interval_sec"); intervalStr != "" {
		if v, err := strconv.ParseFloat(intervalStr, 64); err == nil && v > 0 {
			frameIntervalSec = v
		}
	}

	result, err := h.service.PipelinePredictVideo(c.Request.Context(), videoData, *cfg, frameIntervalSec)
	if err != nil {
		RespondError(c, http.StatusBadRequest, "PIPELINE_VIDEO_FAILED", err.Error())
		return
	}

	RespondOK(c, gin.H{
		"result": result,
		"profile_meta": gin.H{
			"name":    req.ProfileName,
			"version": profile.Version,
		},
	})
}
