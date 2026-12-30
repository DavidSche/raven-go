package api

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/inference"
	"github.com/DavidSche/raven-go/pkg/logger"
)

// ModelHandler handles model and AI configuration HTTP endpoints.
type ModelHandler struct {
	dataStore        store.Store
	inferenceManager *inference.Manager
	modelScanner     *inference.ModelScanner
	config           *config.Config
	log              *zap.SugaredLogger

	// configMu 保护对 h.config.AI 字段（UseCUDA / OnnxLibPath / ModelsDir / AutoSync）
	// 的并发写入。h.config 与 inference.Manager（m.config）、ModelScanner（s.config）
	// 共享同一 *config.Config 实例，SaveAIConfig 的写入与 GetEffectiveUseCUDA() 等
	// 读取形成数据竞争（Go race detector 报告 concurrent read and write）。
	//
	// 读取侧（GetEffectiveUseCUDA / GetEffectiveOnnxLibPath / GetEffectiveModelsDir）
	// 位于 config 包中，不持有本锁，因此写入必须加锁以确保整个字（bool/string）在
	// 64 位平台上被原子可见。此锁仅保护写入时序同步，读取侧无需等锁（只要不撕裂即可）。
	configMu sync.Mutex
}

func NewModelHandler(dataStore store.Store, inferenceMgr *inference.Manager, cfg *config.Config) *ModelHandler {
	var modelScanner *inference.ModelScanner
	if inferenceMgr != nil {
		modelScanner = inference.NewModelScanner(inferenceMgr, dataStore, cfg)
	}
	return &ModelHandler{
		dataStore:        dataStore,
		inferenceManager: inferenceMgr,
		modelScanner:     modelScanner,
		config:           cfg,
		log: logger.With(
			zap.String("component", "model_handler"),
		),
	}
}

// ListModels
// @Summary List Models
// @Tags models
// @Produce json
// @Success 200 {object} object
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/models [get]
func (h *ModelHandler) ListModels(c *gin.Context) {
	dbModels, err := h.dataStore.ListModels(c.Request.Context())
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}

	models := make([]ModelInfo, 0, len(dbModels))
	for _, m := range dbModels {
		models = append(models, ModelInfo{
			ID:            m.ID,
			Name:          m.ID,
			Type:          m.Type,
			ModelPath:     m.ModelPath,
			Task:          m.Task,
			InputSize:     m.InputSize,
			NumThreads:    m.NumThreads,
			ConfThreshold: m.ConfThreshold,
			IOUThreshold:  m.IOUThreshold,
			MaskThreshold: m.MaskThreshold,
			NumClasses:    m.NumClasses,
			Classes:       m.Classes,
			Half:          m.Half,
			Int8:          m.Int8,
			Segmentation:  m.Segmentation,
			Description:   m.Description,
			Enabled:       m.Enabled,
		})
	}

	RespondOK(c, gin.H{"models": models})
}

// ListModelTypes
// @Summary List Model Types
// @Tags models
// @Produce json
// @Success 200 {object} object
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/model-types [get]
func (h *ModelHandler) ListModelTypes(c *gin.Context) {
	types := inference.ModelTypeList()
	RespondOK(c, gin.H{"model_types": types})
}

// SaveModel
// @Accept json
// @Produce json
// @Summary Save Model
// @Tags models
// @Param body body SaveModelRequest true "Model config"
// @Success 200 {object} object
// @Failure 400 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/models [post]
func (h *ModelHandler) SaveModel(c *gin.Context) {
	var req SaveModelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	// Auto-infer task type from model type if not explicitly set or if it doesn't match
	inferredTask := inference.InferTaskFromType(req.Config.Type)
	if req.Config.Task == "" || req.Config.Task != inferredTask {
		h.log.Infow("auto-inferred task type from model type",
			"key", req.Key, "modelType", req.Config.Type,
			"originalTask", req.Config.Task, "inferredTask", inferredTask)
		req.Config.Task = inferredTask
	}
	// Auto-set segmentation flag based on task
	req.Config.Segmentation = req.Config.Task == "segmentation"

	// Determine enabled state: default to true for new models unless explicitly set
	shouldEnable := true
	if req.Enable != nil {
		shouldEnable = *req.Enable
	}

	// Only register with inference manager if model is enabled
	// 按 Task 路由：depth 模型走 RegisterDepthEngine，其余走检测 worker pool。
	if shouldEnable && h.inferenceManager != nil {
		if err := h.inferenceManager.RegisterModelByTask(req.Key, &req.Config); err != nil {
			RespondError(c, http.StatusBadRequest, "MODEL_LOAD_FAILED",
				fmt.Sprintf("模型验证/加载失败: %s (请检查模型文件路径、模型类型是否正确)", err.Error()))
			return
		}
	} else if !shouldEnable && h.inferenceManager != nil {
		// If model is being disabled, unregister it from inference manager
		if err := h.inferenceManager.UnregisterModel(req.Key); err != nil {
			h.log.Warnw("failed to unregister model", "key", req.Key, "error", err)
		}
	}

	record := &model.ModelRecord{
		ID:            req.Key,
		Type:          req.Config.Type,
		ModelPath:     req.Config.ModelPath,
		NumThreads:    req.Config.NumThreads,
		ConfThreshold: req.Config.ConfThreshold,
		IOUThreshold:  req.Config.IOUThreshold,
		MaskThreshold: req.Config.MaskThreshold,
		InputSize:     req.Config.InputSize,
		NumClasses:    req.Config.NumClasses,
		Classes:       req.Config.Classes,
		Half:          req.Config.Half,
		Int8:          req.Config.Int8,
		Segmentation:  req.Config.Segmentation,
		Task:          req.Config.Task,
		Description:   req.Config.Description,
		Enabled:       shouldEnable,
	}

	if err := h.dataStore.SaveModel(c.Request.Context(), record); err != nil {
		// Rollback: unregister from inference manager since DB save failed
		if shouldEnable && h.inferenceManager != nil {
			if err := h.inferenceManager.UnregisterModel(req.Key); err != nil {
				h.log.Warnw("failed to unregister model", "key", req.Key, "error", err)
			}
		}
		RespondError(c, http.StatusInternalServerError, "SAVE_FAILED", err.Error())
		return
	}

	h.log.Infow("model saved", "key", req.Key, "type", req.Config.Type, "modelPath", req.Config.ModelPath, "enabled", shouldEnable)
	RespondOK(c, gin.H{"key": req.Key, "enabled": shouldEnable})
}

// DeleteModel
// @Summary Delete a Model
// @Tags models
// @Produce json
// @Param key path string true "key"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 409 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/models/{key} [delete]
func (h *ModelHandler) DeleteModel(c *gin.Context) {
	key := c.Param("key")

	// Check if model is referenced by integrations or scenarios before deleting
	var references []string

	// Check integrations
	integrations, err := h.dataStore.ListIntegrations(c.Request.Context())
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	for _, integ := range integrations {
		if mk, ok := integ.Config["model_key"]; ok {
			if mkStr, ok := mk.(string); ok && mkStr == key {
				references = append(references, fmt.Sprintf("集成[%s](%s)", integ.Name, integ.ID))
			}
		}
	}

	// Check scenarios (pipeline stages and channel bindings)
	scenarios, err := h.dataStore.ListScenarios(c.Request.Context())
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	for _, sc := range scenarios {
		for _, cb := range sc.ChannelBindings {
			if cb.ModelKey == key {
				references = append(references, fmt.Sprintf("场景[%s]通道绑定[%s]", sc.Name, cb.ChannelID))
			}
		}
		if sc.Pipeline != nil {
			for _, stage := range sc.Pipeline.Stages {
				if stage.ModelKey == key {
					references = append(references, fmt.Sprintf("场景[%s]流水线阶段[%s]", sc.Name, stage.Name))
				}
			}
		}
		if sc.DefaultPipeline != nil {
			for _, stage := range sc.DefaultPipeline.Stages {
				if stage.ModelKey == key {
					references = append(references, fmt.Sprintf("场景[%s]默认流水线阶段[%s]", sc.Name, stage.Name))
				}
			}
		}
	}

	// Check profiles
	profiles, err := h.dataStore.ListProfiles(c.Request.Context())
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	for _, p := range profiles {
		if p.ModelKey == key {
			references = append(references, fmt.Sprintf("配置[%s]", p.Name))
		}
	}

	if len(references) > 0 {
		RespondError(c, http.StatusConflict, "MODEL_IN_USE",
			fmt.Sprintf("模型 %s 正在被以下资源引用，请先移除引用后再删除: %s", key, strings.Join(references, ", ")))
		return
	}

	// Unregister from inference manager (release GPU/CPU resources). Snapshot
	// first so persistence failure can restore the still-existing model record
	// to its previous runtime state.
	var loadedConfig *config.ModelConfig
	if h.inferenceManager != nil {
		if cfg, err := h.inferenceManager.GetModelConfig(key); err == nil {
			loadedConfig = cfg
		}
		if err := h.inferenceManager.UnregisterModel(key); err != nil {
			h.log.Warnw("model not loaded in inference manager, skipping unload", "key", key, "error", err)
		}
	}

	if err := h.dataStore.DeleteModel(c.Request.Context(), key); err != nil {
		if loadedConfig != nil {
			if restoreErr := h.inferenceManager.RegisterModelByTask(key, loadedConfig); restoreErr != nil {
				h.log.Errorw("failed to restore model runtime after delete failure", "key", key, "error", restoreErr)
				RespondError(c, http.StatusInternalServerError, "DELETE_FAILED",
					fmt.Sprintf("%s; runtime rollback failed: %s", err.Error(), restoreErr.Error()))
				return
			}
		}
		RespondError(c, http.StatusInternalServerError, "DELETE_FAILED", err.Error())
		return
	}

	h.log.Infow("model deleted and unloaded", "key", key)
	RespondOK(c, gin.H{"key": key})
}

// ToggleModel 设置模型状态
// @Accept json
// @Produce json
// @Summary Toggle Model
// @Tags models
// @Param key path string true "key"
// @Param body body ToggleModelRequest true "Toggle request"
// @Success 200 {object} object
// @Failure 400 {object} APIError
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/models/{key}/toggle [post]
func (h *ModelHandler) ToggleModel(c *gin.Context) {
	key := c.Param("key")

	var req ToggleModelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	// 使用 PatchModelEnabled 定点更新 enabled 标志，避免全字段 upsert 覆盖
	if req.Enabled {
		// Enable: 先从 DB 获取完整记录以构建推理配置，再注册到 inference manager
		record, err := h.dataStore.GetModel(c.Request.Context(), key)
		if err != nil {
			RespondError(c, http.StatusInternalServerError, "DB_ERROR", err.Error())
			return
		}
		if record == nil {
			RespondError(c, http.StatusNotFound, "NOT_FOUND", fmt.Sprintf("model %s not found", key))
			return
		}

		if record.Enabled {
			RespondOK(c, gin.H{"key": key, "enabled": true})
			return
		}

		modelCfg := config.ModelConfig{
			Type:          record.Type,
			ModelPath:     record.ModelPath,
			NumThreads:    record.NumThreads,
			ConfThreshold: record.ConfThreshold,
			IOUThreshold:  record.IOUThreshold,
			MaskThreshold: record.MaskThreshold,
			InputSize:     record.InputSize,
			NumClasses:    record.NumClasses,
			Classes:       record.Classes,
			Half:          record.Half,
			Int8:          record.Int8,
			Segmentation:  record.Segmentation,
			Task:          record.Task,
			Description:   record.Description,
		}
		if h.inferenceManager != nil {
			// 按 Task 路由：depth 模型走 RegisterDepthEngine，避免检测注册表解析失败
			if err := h.inferenceManager.RegisterModelByTask(key, &modelCfg); err != nil {
				RespondError(c, http.StatusBadRequest, "MODEL_LOAD_FAILED",
					fmt.Sprintf("模型启用失败: %s (请检查模型文件和GPU显存)", err.Error()))
				return
			}
		}

		// 定点更新 enabled=true，不会覆盖其他字段
		if err := h.dataStore.PatchModelEnabled(c.Request.Context(), key, true); err != nil {
			// Rollback
			if h.inferenceManager != nil {
				if err := h.inferenceManager.UnregisterModel(key); err != nil {
					h.log.Warnw("failed to unregister model", "key", key, "error", err)
				}
			}
			RespondError(c, http.StatusInternalServerError, "SAVE_FAILED", err.Error())
			return
		}
	} else {
		// Disable: 先取消注册推理引擎，再定点更新 DB
		if h.inferenceManager != nil {
			if err := h.inferenceManager.UnregisterModel(key); err != nil {
				h.log.Warnw("failed to unregister model", "key", key, "error", err)
			}
		}
		if err := h.dataStore.PatchModelEnabled(c.Request.Context(), key, false); err != nil {
			RespondError(c, http.StatusInternalServerError, "SAVE_FAILED", err.Error())
			return
		}
	}

	h.log.Infow("model toggled", "key", key, "enabled", req.Enabled)
	RespondOK(c, gin.H{"key": key, "enabled": req.Enabled})
}

// SyncModels 同步模型
// @Summary Sync Models
// @Tags models
// @Produce json
// @Success 200 {object} object
// @Failure 500 {object} APIError
// @Failure 503 {object} APIError
// @Security BearerAuth
// @Router /api/v1/models/sync [post]
func (h *ModelHandler) SyncModels(c *gin.Context) {
	if h.modelScanner == nil {
		RespondError(c, http.StatusServiceUnavailable, "SCANNER_UNAVAILABLE", "model scanner is not available")
		return
	}

	result, err := h.modelScanner.ScanAndSync(c.Request.Context())
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "SYNC_FAILED", err.Error())
		return
	}

	RespondOK(c, result)
}

// UpdateModel 更新模型信息
// @Accept json
// @Produce json
// @Summary Update a Model
// @Tags models
// @Param key path string true "key"
// @Param body body UpdateModelRequest true "Model update fields"
// @Success 200 {object} object
// @Failure 400 {object} APIError
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/models/{key} [patch]
func (h *ModelHandler) UpdateModel(c *gin.Context) {
	key := c.Param("key")

	var req UpdateModelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	record, err := h.dataStore.GetModel(c.Request.Context(), key)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	if record == nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", fmt.Sprintf("model %s not found", key))
		return
	}

	if req.Type != nil {
		modelType := strings.TrimSpace(*req.Type)
		if modelType == "" || !modelTypeIsSupported(modelType) {
			RespondError(c, http.StatusBadRequest, "INVALID_MODEL_TYPE", "unsupported model type")
			return
		}
	}
	if req.ModelPath != nil && strings.TrimSpace(*req.ModelPath) == "" {
		RespondError(c, http.StatusBadRequest, "INVALID_MODEL_PATH", "model_path must not be empty")
		return
	}
	if req.Task != nil && strings.TrimSpace(*req.Task) == "" {
		RespondError(c, http.StatusBadRequest, "INVALID_TASK", "task must not be empty")
		return
	}

	updated := *record
	// Apply updates (only non-nil fields) to a copy so a failed reload
	// cannot mutate the store-owned record.
	if req.Type != nil {
		updated.Type = strings.TrimSpace(*req.Type)
		if req.Task == nil {
			updated.Task = inference.InferTaskFromType(updated.Type)
			updated.Segmentation = updated.Task == "segmentation"
		}
	}
	if req.ModelPath != nil {
		updated.ModelPath = strings.TrimSpace(*req.ModelPath)
	}
	if req.Task != nil {
		updated.Task = strings.TrimSpace(*req.Task)
	}
	if req.NumThreads != nil {
		updated.NumThreads = *req.NumThreads
	}
	if req.ConfThreshold != nil {
		updated.ConfThreshold = *req.ConfThreshold
	}
	if req.IOUThreshold != nil {
		updated.IOUThreshold = *req.IOUThreshold
	}
	if req.MaskThreshold != nil {
		updated.MaskThreshold = *req.MaskThreshold
	}
	if req.InputSize != nil {
		updated.InputSize = *req.InputSize
	}
	if req.NumClasses != nil {
		updated.NumClasses = *req.NumClasses
	}
	if req.Classes != nil {
		updated.Classes = req.Classes
	}
	if req.Half != nil {
		updated.Half = *req.Half
	}
	if req.Int8 != nil {
		updated.Int8 = *req.Int8
	}
	if req.Segmentation != nil {
		updated.Segmentation = *req.Segmentation
	}
	if req.Description != nil {
		updated.Description = *req.Description
	}

	// If model is currently enabled, reload it with updated parameters
	if updated.Enabled && h.inferenceManager != nil {
		modelCfg := config.ModelConfig{
			Type:          updated.Type,
			ModelPath:     updated.ModelPath,
			NumThreads:    updated.NumThreads,
			ConfThreshold: updated.ConfThreshold,
			IOUThreshold:  updated.IOUThreshold,
			MaskThreshold: updated.MaskThreshold,
			InputSize:     updated.InputSize,
			NumClasses:    updated.NumClasses,
			Classes:       updated.Classes,
			Half:          updated.Half,
			Int8:          updated.Int8,
			Segmentation:  updated.Segmentation,
			Task:          updated.Task,
			Description:   updated.Description,
		}

		// 按 Task 路由重载；Manager 会先构建替换引擎，成功后才热替换，
		// 因此失败时旧引擎与运行时配置保持不变。
		if err := h.inferenceManager.RegisterModelByTask(key, &modelCfg); err != nil {
			h.log.Warnw("failed to reload model with updated params, preserving old engine", "key", key, "error", err)
			RespondError(c, http.StatusBadRequest, "MODEL_RELOAD_FAILED",
				fmt.Sprintf("模型参数更新后重载失败: %s (已保留原模型)", err.Error()))
			return
		}
	}

	if err := h.dataStore.UpdateModel(c.Request.Context(), &updated); err != nil {
		RespondError(c, http.StatusInternalServerError, "SAVE_FAILED", err.Error())
		return
	}

	h.log.Infow("model params updated", "key", key, "enabled", updated.Enabled)
	RespondOK(c, gin.H{
		"key":            key,
		"type":           updated.Type,
		"model_path":     updated.ModelPath,
		"task":           updated.Task,
		"segmentation":   updated.Segmentation,
		"num_threads":    updated.NumThreads,
		"conf_threshold": updated.ConfThreshold,
		"iou_threshold":  updated.IOUThreshold,
		"mask_threshold": updated.MaskThreshold,
		"input_size":     updated.InputSize,
		"num_classes":    updated.NumClasses,
		"classes":        updated.Classes,
		"half":           updated.Half,
		"int8":           updated.Int8,
		"description":    updated.Description,
	})
}

func modelTypeIsSupported(modelType string) bool {
	for _, meta := range inference.RegisteredModelMetas() {
		if strings.EqualFold(meta.Value, modelType) {
			return true
		}
	}
	return false
}

// RegisterModel 注册外部训练产出的 ONNX 模型到推理平台。
//
// 该端点供 raven-trainer 在训练完成后自动调用（见 raven-trainer.integration.raven_go），
// 将导出的 ONNX 模型登记到 raven-go 的模型注册表，使其可用于推理 / 仿真 / 场景部署。
//
// 注册语义：
//   - model_key 作为 ModelRecord.ID（幂等：同 key 覆盖更新）
//   - 默认注册为 disabled 状态，避免训练机与推理机文件路径不一致导致加载失败阻塞流程
//   - 推理引擎加载为 best-effort：加载失败仅记录日志，不影响注册成功
//   - task → 默认模型类型映射（detection→yolo26, seg→yolo26-seg, pose→yolo26-pose, obb→yolo26-obb, classify→yolo26-cls）
//     用户可后续通过 PATCH /models/:key 调整 type 等参数
//
// @Accept json
// @Produce json
// @Summary Register trained model to platform
// @Tags models
// @Param body body RegisterModelRequest true "Model registration"
// @Success 201 {object} object
// @Failure 400 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/models/register [post]
func (h *ModelHandler) RegisterModel(c *gin.Context) {
	var req RegisterModelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	// 解析量化标记
	half := false
	int8 := false
	if req.Quantization != nil {
		if v, ok := req.Quantization["half"]; ok {
			half = v
		}
		if v, ok := req.Quantization["int8"]; ok {
			int8 = v
		}
	}

	// task → 默认模型类型映射
	task := req.Task
	if task == "" {
		task = "detect"
	}
	modelType := defaultModelTypeForTask(task)
	// 未显式指定 task 时，用 scanner 从模型路径推导类型（仅当路径明确命名了已知类型）
	if req.Task == "" {
		if scannedType := inference.InferModelConfig(req.ModelPath).Type; scannedType != "" && scannedType != "yolo26" {
			modelType = scannedType
		}
	}

	// 构建 description：包含模型名、项目、量化、关键指标
	description := buildRegisterDescription(req, half, int8)

	// 推断 task（与 SaveModel 一致的推断逻辑，确保 obb/segmentation 标记正确）
	inferredTask := inference.InferTaskFromType(modelType)
	if task == "" || task != inferredTask {
		task = inferredTask
	}
	segmentation := task == "segmentation"

	// 数值默认值走 scanner 推导（与引擎 Default*Config 对齐，避免第三个入口漂移）
	def := inference.DefaultConfigForType(modelType)

	// 注册到 DB（默认 disabled，best-effort 加载到推理引擎）
	record := &model.ModelRecord{
		ID:            req.ModelKey,
		Type:          modelType,
		ModelPath:     req.ModelPath,
		NumThreads:    0,
		ConfThreshold: def.ConfThreshold,
		IOUThreshold:  def.IOUThreshold,
		MaskThreshold: def.MaskThreshold,
		InputSize:     def.InputSize,
		NumClasses:    def.NumClasses,
		Classes:       []int{},
		Half:          half,
		Int8:          int8,
		Segmentation:  segmentation,
		Task:          task,
		Description:   description,
		Enabled:       false, // 默认禁用，用户验证后手动启用
	}

	if err := h.dataStore.SaveModel(c.Request.Context(), record); err != nil {
		RespondError(c, http.StatusInternalServerError, "SAVE_FAILED", err.Error())
		return
	}

	// best-effort 加载到推理引擎（失败不阻塞注册流程）
	loaded := false
	if h.inferenceManager != nil {
		modelCfg := config.ModelConfig{
			Type:          record.Type,
			ModelPath:     record.ModelPath,
			NumThreads:    record.NumThreads,
			ConfThreshold: record.ConfThreshold,
			IOUThreshold:  record.IOUThreshold,
			MaskThreshold: record.MaskThreshold,
			InputSize:     record.InputSize,
			NumClasses:    record.NumClasses,
			Classes:       record.Classes,
			Half:          record.Half,
			Int8:          record.Int8,
			Segmentation:  record.Segmentation,
			Task:          record.Task,
			Description:   record.Description,
		}
		// 按 Task 路由：depth 模型走 RegisterDepthEngine（best-effort 加载）
		if err := h.inferenceManager.RegisterModelByTask(req.ModelKey, &modelCfg); err != nil {
			h.log.Warnw("registered model failed to load into inference engine (saved as disabled)",
				"key", req.ModelKey, "modelPath", req.ModelPath, "error", err)
		} else {
			loaded = true
		}
	}

	h.log.Infow("model registered from trainer", "key", req.ModelKey, "type", modelType,
		"task", task, "half", half, "int8", int8, "loaded", loaded)

	RespondCreated(c, gin.H{
		"key":         req.ModelKey,
		"type":        modelType,
		"task":        task,
		"model_path":  req.ModelPath,
		"half":        half,
		"int8":        int8,
		"enabled":     false,
		"loaded":      loaded,
		"description": description,
	})
}

// defaultModelTypeForTask 根据任务类型返回默认模型类型（用于训练注册）
func defaultModelTypeForTask(task string) string {
	switch strings.ToLower(task) {
	case "detection", "detect":
		return "yolo26"
	case "segmentation", "seg", "segment":
		return "yolo26-seg"
	case "pose":
		return "yolo26-pose"
	case "obb":
		return "yolo26-obb"
	case "classification", "classify", "cls":
		return "yolo26-cls"
	case "depth":
		return "depth-anything-v3"
	default:
		return "yolo26"
	}
}

// buildRegisterDescription 构建注册模型的描述信息
func buildRegisterDescription(req RegisterModelRequest, half, int8 bool) string {
	parts := make([]string, 0, 4)
	if req.ModelName != "" {
		parts = append(parts, req.ModelName)
	}
	if req.Project != "" {
		parts = append(parts, "project="+req.Project)
	}
	quantParts := make([]string, 0, 2)
	if half {
		quantParts = append(quantParts, "fp16")
	}
	if int8 {
		quantParts = append(quantParts, "int8")
	}
	if len(quantParts) == 0 {
		quantParts = append(quantParts, "fp32")
	}
	parts = append(parts, "quant="+strings.Join(quantParts, "+"))
	if len(req.Metrics) > 0 {
		// 提取常见关键指标
		metricStrs := make([]string, 0, len(req.Metrics))
		for k, v := range req.Metrics {
			metricStrs = append(metricStrs, fmt.Sprintf("%s=%.4f", k, v))
		}
		sort.Strings(metricStrs)
		parts = append(parts, "metrics=["+strings.Join(metricStrs, ",")+"]")
	}
	return strings.Join(parts, " | ")
}

// GetAIConfig 获取AI 配置
// @Summary Get AIConfig
// @Tags models
// @Produce json
// @Success 200 {object} APIResponse{data=api.AIConfigData} "AI config"
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/ai-config [get]
func (h *ModelHandler) GetAIConfig(c *gin.Context) {
	useCUDAVal, _ := h.dataStore.GetAIGlobalConfig(c.Request.Context(), "use_cuda")
	useCoreMLVal, _ := h.dataStore.GetAIGlobalConfig(c.Request.Context(), "use_coreml")
	onnxLibPathVal, _ := h.dataStore.GetAIGlobalConfig(c.Request.Context(), "onnx_lib_path")
	modelsDirVal, _ := h.dataStore.GetAIGlobalConfig(c.Request.Context(), "models_dir")
	autoSyncVal, _ := h.dataStore.GetAIGlobalConfig(c.Request.Context(), "auto_sync")
	RespondOK(c, AIConfigData{
		UseCUDA:     useCUDAVal == "true",
		UseCoreML:   useCoreMLVal == "true",
		OnnxLibPath: onnxLibPathVal,
		ModelsDir:   modelsDirVal,
		AutoSync:    autoSyncVal == "" || autoSyncVal == "true",
	})
}

// SaveAIConfig 保存AI配置
// @Accept json
// @Produce json
// @Summary Save AIConfig
// @Tags models
// @Param body body SaveAIConfigRequest true "AI config fields"
// @Success 200 {object} APIResponse{data=api.AIConfigSaveResult} "AI config saved"
// @Failure 400 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/ai-config [post]
func (h *ModelHandler) SaveAIConfig(c *gin.Context) {
	var req SaveAIConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	changed := false

	// 在 h.configMu 下原子化写入所有 AI 配置字段：h.config 与 inference.Manager
	// 及 ModelScanner 共享同一 *config.Config 实例，无锁写入会与 GetEffectiveUseCUDA()
	// /GetEffectiveOnnxLibPath()/GetEffectiveModelsDir() 形成数据竞争。
	// 每个字段先写入 DB（可并行），再在锁内一次性更新内存配置。
	h.configMu.Lock()

	if req.UseCUDA != nil {
		if err := h.dataStore.SaveAIGlobalConfig(c.Request.Context(), "use_cuda", fmt.Sprintf("%v", *req.UseCUDA)); err != nil {
			h.configMu.Unlock()
			RespondError(c, http.StatusInternalServerError, "SAVE_FAILED", err.Error())
			return
		}
		h.config.AI.UseCUDA = *req.UseCUDA
		changed = true
	}
	if req.UseCoreML != nil {
		if err := h.dataStore.SaveAIGlobalConfig(c.Request.Context(), "use_coreml", fmt.Sprintf("%v", *req.UseCoreML)); err != nil {
			h.configMu.Unlock()
			RespondError(c, http.StatusInternalServerError, "SAVE_FAILED", err.Error())
			return
		}
		h.config.AI.UseCoreML = *req.UseCoreML
		changed = true
	}
	if req.OnnxLibPath != "" {
		if err := h.dataStore.SaveAIGlobalConfig(c.Request.Context(), "onnx_lib_path", req.OnnxLibPath); err != nil {
			h.configMu.Unlock()
			RespondError(c, http.StatusInternalServerError, "SAVE_FAILED", err.Error())
			return
		}
		h.config.AI.OnnxLibPath = req.OnnxLibPath
		changed = true
	}
	if req.ModelsDir != nil {
		if err := h.dataStore.SaveAIGlobalConfig(c.Request.Context(), "models_dir", *req.ModelsDir); err != nil {
			h.configMu.Unlock()
			RespondError(c, http.StatusInternalServerError, "SAVE_FAILED", err.Error())
			return
		}
		h.config.AI.ModelsDir = *req.ModelsDir
	}
	if req.AutoSync != nil {
		if err := h.dataStore.SaveAIGlobalConfig(c.Request.Context(), "auto_sync", fmt.Sprintf("%v", *req.AutoSync)); err != nil {
			h.configMu.Unlock()
			RespondError(c, http.StatusInternalServerError, "SAVE_FAILED", err.Error())
			return
		}
		h.config.AI.AutoSync = *req.AutoSync
	}

	h.configMu.Unlock()

	useCUDAVal, _ := h.dataStore.GetAIGlobalConfig(c.Request.Context(), "use_cuda")
	useCoreMLVal, _ := h.dataStore.GetAIGlobalConfig(c.Request.Context(), "use_coreml")
	onnxLibPathVal, _ := h.dataStore.GetAIGlobalConfig(c.Request.Context(), "onnx_lib_path")
	modelsDirVal, _ := h.dataStore.GetAIGlobalConfig(c.Request.Context(), "models_dir")
	autoSyncVal, _ := h.dataStore.GetAIGlobalConfig(c.Request.Context(), "auto_sync")
	RespondOK(c, AIConfigSaveResult{
		AIConfigData: AIConfigData{
			UseCUDA:     useCUDAVal == "true",
			UseCoreML:   useCoreMLVal == "true",
			OnnxLibPath: onnxLibPathVal,
			ModelsDir:   modelsDirVal,
			AutoSync:    autoSyncVal == "" || autoSyncVal == "true",
		},
		RestartRequired: changed,
	})
}
