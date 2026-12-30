// labelstudio_handler.go — Label Studio 集成 API 处理器
//
// 本文件包含两类端点：
//  1. ML Backend 端点（/api/v1/ls/*）— Label Studio 主动调用（health/setup/predict/webhook/metrics）
//  2. 管理端点（/api/v1/integrations/:id/ls/*）— 管理界面调用（项目浏览/自动标注/导出/注册）
package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/DavidSche/raven-go/internal/integration"
	"github.com/DavidSche/raven-go/internal/integration/labelstudio"
	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/utils"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// LabelStudioHandler — Label Studio 集成 API 处理器
type LabelStudioHandler struct {
	mgr *integration.Manager
	log *zap.SugaredLogger
}

// NewLabelStudioHandler 创建 Label Studio 处理器
func NewLabelStudioHandler(mgr *integration.Manager) *LabelStudioHandler {
	return &LabelStudioHandler{
		mgr: mgr,
		log: logger.With(zap.String("component", "labelstudio_handler")),
	}
}

// ── 辅助方法 ──────────────────────────────────────────────────────────────

// getLSDriver 从管理端点路由参数 :id 获取运行时，返回 Label Studio Driver
func (h *LabelStudioHandler) getLSDriver(c *gin.Context) *labelstudio.LabelStudioDriver {
	id := c.Param("id")
	rt, exists := h.mgr.GetRuntime(id)
	if !exists {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "integration not found or not active")
		return nil
	}

	driver := rt.Driver()
	lsDrv, ok := driver.(*labelstudio.LabelStudioDriver)
	if !ok {
		RespondError(c, http.StatusBadRequest, "NOT_LABEL_STUDIO", "integration is not a Label Studio driver")
		return nil
	}
	return lsDrv
}

// resolveIntegrationID 从 ML Backend 路由参数 :integrationId 提取 ID，为空时回退到第一个可用运行时
func (h *LabelStudioHandler) resolveIntegrationID(c *gin.Context) string {
	if id := c.Param("integrationId"); id != "" {
		return id
	}
	for id := range h.mgr.ListRuntimes() {
		return id
	}
	return ""
}

// ── ML Backend 端点 ───────────────────────────────────────────────────────
// 以下端点由 Label Studio 主动调用，路由前缀 /api/v1/ls
// 支持可选参数 :integrationId，未传时自动选择第一个可用集成

// Health — GET /api/v1/ls/health 及 /api/v1/ls/:integrationId/health
// @Summary Health Check
// @Description Label Studio ML Backend connectivity health check
// @Tags labelstudio
// @Produce json
// @Param integrationId path string false "Integration ID（可选）"
// @Success 200 {object} object
// @Router /api/v1/ls/{integrationId}/health [get]
func (h *LabelStudioHandler) Health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"status":      "UP",
		"model_class": "raven-go",
	})
}

// Setup — POST /api/v1/ls/setup 及 /api/v1/ls/:integrationId/setup
// @Summary ML Backend Setup
// @Description Called by Label Studio when connecting an ML Backend to a project, initializes model and schema
// @Tags labelstudio
// @Accept json
// @Produce json
// @Param integrationId path string false "Integration ID（可选）"
// @Param body body labelstudio.SetupRequest true "Setup request"
// @Success 200 {object} labelstudio.SetupResponse
// @Failure 400 {object} APIError
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/ls/{integrationId}/setup [post]
func (h *LabelStudioHandler) Setup(c *gin.Context) {
	integrationID := h.resolveIntegrationID(c)
	if integrationID == "" {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "no active integration found")
		return
	}

	rt, exists := h.mgr.GetRuntime(integrationID)
	if !exists {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "integration not found or not active")
		return
	}

	driver := rt.Driver()
	setupProvider, ok := driver.(integration.SetupProvider)
	if !ok {
		RespondError(c, http.StatusBadRequest, "NOT_SUPPORTED", "integration does not support setup")
		return
	}

	var req labelstudio.SetupRequest
	if c.Request.Body != nil {
		if err := c.ShouldBindJSON(&req); err != nil {
			RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
			return
		}
	}

	modelVersion, err := setupProvider.Setup(req.Project, req.Schema)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "SETUP_ERROR", err.Error())
		return
	}

	c.JSON(http.StatusOK, labelstudio.SetupResponse{ModelVersion: modelVersion})
}

// Predict — POST /api/v1/ls/predict 及 /api/v1/ls/:integrationId/predict
// @Summary ML Backend Predict
// @Description Called by Label Studio to get predictions for labeling tasks
// @Tags labelstudio
// @Accept json
// @Produce json
// @Param integrationId path string false "Integration ID（可选）"
// @Param body body labelstudio.PredictRequest true "Predict request"
// @Success 200 {object} object
// @Failure 400 {object} APIError
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/ls/{integrationId}/predict [post]
func (h *LabelStudioHandler) Predict(c *gin.Context) {
	integrationID := h.resolveIntegrationID(c)
	if integrationID == "" {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "no active integration found")
		return
	}

	rt, exists := h.mgr.GetRuntime(integrationID)
	if !exists {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "integration not found or not active")
		return
	}

	driver := rt.Driver()
	predictionProvider, ok := driver.(integration.PredictionProvider)
	if !ok {
		RespondError(c, http.StatusBadRequest, "NOT_SUPPORTED", "integration does not support prediction")
		return
	}

	var req labelstudio.PredictRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		h.log.Warnw("predict request parse error", "error", err)
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	h.log.Infow("predict request received",
		"integrationId", integrationID,
		"taskCount", len(req.Tasks),
		"project", req.Project,
		"modelVersion", req.ModelVersion,
		"labelConfigLen", len(req.LabelConfig),
	)
	for i, t := range req.Tasks {
		h.log.Infow("predict task detail",
			"taskIndex", i,
			"taskID", t.ID,
			"dataKeys", func() []string {
				keys := make([]string, 0, len(t.Data))
				for k := range t.Data {
					keys = append(keys, k)
				}
				return keys
			}(),
		)
	}

	tasksAny := make([]any, len(req.Tasks))
	for i, t := range req.Tasks {
		tasksAny[i] = t
	}

	startTime := time.Now()
	result, err := predictionProvider.Predict(c.Request.Context(), tasksAny, req.LabelConfig, req.ModelVersion)
	duration := time.Since(startTime)

	if rt, exists := h.mgr.GetRuntime(integrationID); exists {
		rt.RecordPredict(duration, err)
	}

	if err != nil {
		h.log.Errorw("predict failed", "integrationId", integrationID, "error", err, "duration", duration)
		RespondError(c, http.StatusInternalServerError, "PREDICT_ERROR", err.Error())
		return
	}

	h.log.Infow("predict response sent",
		"integrationId", integrationID,
		"duration", duration,
		"resultType", fmt.Sprintf("%T", result),
	)

	c.JSON(http.StatusOK, result)
}

// Webhook — POST /api/v1/ls/webhook 及 /api/v1/ls/:integrationId/webhook
// @Summary ML Backend Webhook
// @Description Called by Label Studio for annotation events and training requests
// @Tags labelstudio
// @Accept json
// @Produce json
// @Param integrationId path string false "Integration ID（可选）"
// @Param body body labelstudio.WebhookPayload true "Webhook payload"
// @Success 200 {object} object
// @Failure 400 {object} APIError
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/ls/{integrationId}/webhook [post]
func (h *LabelStudioHandler) Webhook(c *gin.Context) {
	integrationID := h.resolveIntegrationID(c)
	if integrationID == "" {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "no active integration found")
		return
	}

	rt, exists := h.mgr.GetRuntime(integrationID)
	if !exists {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "integration not found or not active")
		return
	}

	driver := rt.Driver()
	webhookConsumer, ok := driver.(integration.WebhookConsumer)
	if !ok {
		RespondError(c, http.StatusBadRequest, "NOT_SUPPORTED", "integration does not support webhooks")
		return
	}

	// 读取原始 body 用于 HMAC 签名验证（验证通过后再解析 JSON）。
	// 注意：c.ShouldBindJSON 内部会消费 body，必须先读取再验证。
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "failed to read request body")
		return
	}

	// HMAC-SHA256 签名验证（强制要求：未配置 webhook_secret 时拒绝请求）。
	// Label Studio 在 webhook 配置中设置 secret 后，会通过 X-Signature-256 头
	// 发送 "sha256=<hex>" 格式的 HMAC-SHA256 签名（GitHub 风格）。
	cfg := rt.Integration().Config
	secret, _ := cfg["webhook_secret"].(string)
	if secret == "" {
		h.log.Warnw("webhook rejected: webhook_secret not configured", "integrationID", integrationID)
		RespondError(c, http.StatusUnauthorized, "UNAUTHORIZED", "webhook_secret not configured")
		return
	}
	verifier, err := integration.NewHMACVerifierSHA256(secret)
	if err != nil {
		h.log.Errorw("invalid webhook_secret configuration", "integrationID", integrationID, "error", err)
		RespondError(c, http.StatusUnauthorized, "UNAUTHORIZED", "invalid webhook secret configuration")
		return
	}
	if err := verifier.Verify(body, c.GetHeader("X-Signature-256")); err != nil {
		h.log.Warnw("webhook signature verification failed", "integrationID", integrationID, "error", err)
		RespondError(c, http.StatusUnauthorized, "UNAUTHORIZED", "invalid signature")
		return
	}

	var payload labelstudio.WebhookPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	if err := webhookConsumer.HandleWebhook(c.Request.Context(), payload.Action, payload.Project); err != nil {
		RespondError(c, http.StatusInternalServerError, "WEBHOOK_ERROR", err.Error())
		return
	}

	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

// Metrics — GET /api/v1/ls/metrics 及 /api/v1/ls/:integrationId/metrics
// @Summary ML Backend Metrics
// @Description Returns runtime metrics for the ML Backend
// @Tags labelstudio
// @Produce json
// @Param integrationId path string false "Integration ID（可选）"
// @Success 200 {object} object
// @Security BearerAuth
// @Router /api/v1/ls/{integrationId}/metrics [get]
func (h *LabelStudioHandler) Metrics(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{})
}

// ── 管理与项目浏览端点 ────────────────────────────────────────────────────
// 以下端点由管理界面调用，路由前缀 /api/v1/integrations/:id/ls

// ListProjects — GET /integrations/:id/ls/projects
// @Summary List Label Studio Projects
// @Description List all Label Studio projects for the given integration
// @Tags labelstudio
// @Produce json
// @Param id path string true "Integration ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id}/ls/projects [get]
func (h *LabelStudioHandler) ListProjects(c *gin.Context) {
	drv := h.getLSDriver(c)
	if drv == nil {
		return
	}

	projects, err := drv.ListLSProjects(c.Request.Context())
	if err != nil {
		h.log.Errorw("list ls projects failed", "error", err)
		RespondError(c, http.StatusInternalServerError, "SYNC_ERROR", err.Error())
		return
	}

	if projects == nil {
		projects = []labelstudio.LSProject{}
	}
	RespondOK(c, gin.H{"items": projects})
}

// ListTasks — GET /integrations/:id/ls/projects/:projectId/tasks
// @Summary List Label Studio Tasks
// @Description List all tasks in a Label Studio project
// @Tags labelstudio
// @Produce json
// @Param id path string true "Integration ID"
// @Param projectId path int true "Project ID"
// @Success 200 {object} object
// @Failure 400 {object} APIError
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id}/ls/projects/{projectId}/tasks [get]
func (h *LabelStudioHandler) ListTasks(c *gin.Context) {
	drv := h.getLSDriver(c)
	if drv == nil {
		return
	}

	projectID, err := strconv.Atoi(c.Param("projectId"))
	if err != nil || projectID <= 0 {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "invalid project_id")
		return
	}

	tasks, err := drv.ListLSTasks(c.Request.Context(), projectID)
	if err != nil {
		h.log.Errorw("list ls tasks failed", "error", err, "projectId", projectID)
		RespondError(c, http.StatusInternalServerError, "SYNC_ERROR", "failed to list tasks")
		return
	}

	if tasks == nil {
		tasks = []labelstudio.LSTask{}
	}
	RespondOK(c, gin.H{"items": tasks})
}

// ── 自动标注端点 ─────────────────────────────────────────────────────────

// StartAnnotate — POST /integrations/:id/ls/annotate
// @Summary Start Auto Annotation
// @Description Start automatic annotation on a Label Studio project
// @Tags labelstudio
// @Accept json
// @Produce json
// @Param id path string true "Integration ID"
// @Param body body labelstudio.LSAnnotateRequest true "Annotate request"
// @Success 201 {object} object
// @Failure 400 {object} APIError
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id}/ls/annotate [post]
func (h *LabelStudioHandler) StartAnnotate(c *gin.Context) {
	drv := h.getLSDriver(c)
	if drv == nil {
		return
	}

	var req labelstudio.LSAnnotateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}
	if req.ProjectID <= 0 {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "project_id must be positive")
		return
	}

	handle, err := drv.AnnotateProject(c.Request.Context(), req)
	if err != nil {
		h.log.Errorw("start annotate failed", "error", err, "projectId", req.ProjectID)
		RespondError(c, http.StatusInternalServerError, "ANNOTATE_ERROR", "failed to start annotation")
		return
	}

	h.log.Infow("annotate started", "handleId", handle.ID, "projectId", req.ProjectID)
	RespondCreated(c, handle)
}

// ListAnnotate — GET /integrations/:id/ls/annotate
// @Summary List Annotations
// @Description List all annotation handles for the given integration
// @Tags labelstudio
// @Produce json
// @Param id path string true "Integration ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id}/ls/annotate [get]
func (h *LabelStudioHandler) ListAnnotate(c *gin.Context) {
	drv := h.getLSDriver(c)
	if drv == nil {
		return
	}

	handles := drv.ListAnnotateStatus()
	if handles == nil {
		handles = []labelstudio.LSAnnotateHandle{}
	}
	RespondOK(c, gin.H{"items": handles})
}

// GetAnnotate — GET /integrations/:id/ls/annotate/:handleId
// @Summary Get Annotation Status
// @Description Get the status of a specific annotation handle
// @Tags labelstudio
// @Produce json
// @Param id path string true "Integration ID"
// @Param handleId path string true "Annotation handle ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id}/ls/annotate/{handleId} [get]
func (h *LabelStudioHandler) GetAnnotate(c *gin.Context) {
	drv := h.getLSDriver(c)
	if drv == nil {
		return
	}

	handleID := c.Param("handleId")
	handle, err := drv.GetAnnotateStatus(handleID)
	if err != nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", err.Error())
		return
	}

	RespondOK(c, handle)
}

// CancelAnnotate — POST /integrations/:id/ls/annotate/:handleId/cancel
// @Summary Cancel Annotation
// @Description Cancel a running annotation
// @Tags labelstudio
// @Produce json
// @Param id path string true "Integration ID"
// @Param handleId path string true "Annotation handle ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 409 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id}/ls/annotate/{handleId}/cancel [post]
func (h *LabelStudioHandler) CancelAnnotate(c *gin.Context) {
	drv := h.getLSDriver(c)
	if drv == nil {
		return
	}

	handleID := c.Param("handleId")
	if err := drv.CancelAnnotate(handleID); err != nil {
		msg := err.Error()
		if strings.Contains(msg, "not found") {
			RespondError(c, http.StatusNotFound, "NOT_FOUND", msg)
		} else if strings.Contains(msg, "already in terminal") {
			RespondError(c, http.StatusConflict, "CONFLICT", msg)
		} else {
			RespondError(c, http.StatusInternalServerError, "CANCEL_ERROR", "failed to cancel annotation")
		}
		return
	}

	RespondOK(c, gin.H{"status": "cancelling"})
}

// ── 导出端点 ──────────────────────────────────────────────────────────────

// StartExport — POST /integrations/:id/ls/export
// @Summary Start Export
// @Description Start exporting annotations from a Label Studio project
// @Tags labelstudio
// @Accept json
// @Produce json
// @Param id path string true "Integration ID"
// @Param body body labelstudio.LSExportRequest true "Export request"
// @Success 201 {object} object
// @Failure 400 {object} APIError
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id}/ls/export [post]
func (h *LabelStudioHandler) StartExport(c *gin.Context) {
	drv := h.getLSDriver(c)
	if drv == nil {
		return
	}

	var req labelstudio.LSExportRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}
	if req.ProjectID <= 0 {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "project_id must be positive")
		return
	}

	handle, err := drv.ExportProject(c.Request.Context(), req)
	if err != nil {
		h.log.Errorw("start export failed", "error", err, "projectId", req.ProjectID, "format", req.Format)
		RespondError(c, http.StatusInternalServerError, "EXPORT_ERROR", "failed to start export")
		return
	}

	h.log.Infow("export started", "handleId", handle.ID, "projectId", req.ProjectID, "format", req.Format)
	RespondCreated(c, handle)
}

// ListExport — GET /integrations/:id/ls/export
// @Summary List Exports
// @Description List all export handles for the given integration
// @Tags labelstudio
// @Produce json
// @Param id path string true "Integration ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id}/ls/export [get]
func (h *LabelStudioHandler) ListExport(c *gin.Context) {
	drv := h.getLSDriver(c)
	if drv == nil {
		return
	}

	handles := drv.ListExportStatus()
	if handles == nil {
		handles = []labelstudio.LSExportHandle{}
	}
	RespondOK(c, gin.H{"items": handles})
}

// GetExport — GET /integrations/:id/ls/export/:handleId
// @Summary Get Export Status
// @Description Get the status of a specific export handle
// @Tags labelstudio
// @Produce json
// @Param id path string true "Integration ID"
// @Param handleId path string true "Export handle ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id}/ls/export/{handleId} [get]
func (h *LabelStudioHandler) GetExport(c *gin.Context) {
	drv := h.getLSDriver(c)
	if drv == nil {
		return
	}

	handleID := c.Param("handleId")
	handle, err := drv.GetExportStatus(handleID)
	if err != nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", err.Error())
		return
	}

	RespondOK(c, handle)
}

// CancelExport — POST /integrations/:id/ls/export/:handleId/cancel
// @Summary Cancel Export
// @Description Cancel a running export
// @Tags labelstudio
// @Produce json
// @Param id path string true "Integration ID"
// @Param handleId path string true "Export handle ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 409 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id}/ls/export/{handleId}/cancel [post]
func (h *LabelStudioHandler) CancelExport(c *gin.Context) {
	drv := h.getLSDriver(c)
	if drv == nil {
		return
	}

	handleID := c.Param("handleId")
	if err := drv.CancelExport(handleID); err != nil {
		msg := err.Error()
		if strings.Contains(msg, "not found") {
			RespondError(c, http.StatusNotFound, "NOT_FOUND", msg)
		} else if strings.Contains(msg, "already in terminal") {
			RespondError(c, http.StatusConflict, "CONFLICT", msg)
		} else {
			RespondError(c, http.StatusInternalServerError, "CANCEL_ERROR", "failed to cancel export")
		}
		return
	}

	RespondOK(c, gin.H{"status": "cancelling"})
}

// DownloadExport — GET /integrations/:id/ls/export/:handleId/download
// @Summary Download Export
// @Description Download the exported file for a completed export handle
// @Tags labelstudio
// @Produce application/octet-stream
// @Param id path string true "Integration ID"
// @Param handleId path string true "Export handle ID"
// @Success 200 {file} binary
// @Failure 400 {object} APIError
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id}/ls/export/{handleId}/download [get]
func (h *LabelStudioHandler) DownloadExport(c *gin.Context) {
	drv := h.getLSDriver(c)
	if drv == nil {
		return
	}

	handleID := c.Param("handleId")
	filePath, err := drv.GetExportFilePath(handleID)
	if err != nil {
		msg := err.Error()
		if strings.Contains(msg, "not found") {
			RespondError(c, http.StatusNotFound, "NOT_FOUND", msg)
		} else {
			RespondError(c, http.StatusBadRequest, "DOWNLOAD_ERROR", msg)
		}
		return
	}

	c.FileAttachment(filePath, filepath.Base(filePath))
}

// ── ML Backend 注册端点 ───────────────────────────────────────────────────

// RegisterMLBackend — POST /integrations/:id/ls/ml-backend
// @Summary Register ML Backend
// @Description Register a Label Studio ML Backend for the given project
// @Tags labelstudio
// @Accept json
// @Produce json
// @Param id path string true "Integration ID"
// @Param body body labelstudio.LSMLBackendRegister true "ML Backend register request"
// @Success 201 {object} object
// @Failure 400 {object} APIError
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id}/ls/ml-backend [post]
func (h *LabelStudioHandler) RegisterMLBackend(c *gin.Context) {
	drv := h.getLSDriver(c)
	if drv == nil {
		return
	}

	var req labelstudio.LSMLBackendRegister
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	if req.ProjectID <= 0 {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "project_id must be positive")
		return
	}
	if req.URL == "" {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "url is required")
		return
	}
	if !strings.HasPrefix(req.URL, "http://") && !strings.HasPrefix(req.URL, "https://") {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "url must start with http:// or https://")
		return
	}

	modelName := req.ModelName
	if modelName == "" {
		modelName = "raven-go"
	}

	if err := drv.RegisterMLBackend(c.Request.Context(), req.ProjectID, req.URL, modelName); err != nil {
		h.log.Errorw("register ml backend failed", "error", err, "projectId", req.ProjectID, "url", utils.SanitizeURL(req.URL))
		RespondError(c, http.StatusInternalServerError, "REGISTER_ERROR", "failed to register ML backend")
		return
	}

	RespondCreated(c, gin.H{"status": "registered", "project_id": req.ProjectID, "url": req.URL})
}
