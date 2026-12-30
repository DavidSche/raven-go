package api

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/DavidSche/raven-go/internal/integration"
	"github.com/DavidSche/raven-go/internal/store/model"
	"github.com/DavidSche/raven-go/pkg/logger"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/integration/labelstudio"
)

type IntegrationHandler struct {
	mgr *integration.Manager
	log *zap.SugaredLogger
}

func NewIntegrationHandler(mgr *integration.Manager) *IntegrationHandler {
	return &IntegrationHandler{
		mgr: mgr,
		log: logger.With(zap.String("component", "integration_handler")),
	}
}

// Create
// @Accept json
// @Produce json
// @Summary Create resource
// @Tags integration
// @Param body body object true "Integration config"
// @Success 201 {object} object
// @Failure 400 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations [post]
func (h *IntegrationHandler) Create(c *gin.Context) {
	var req struct {
		ID            string                    `json:"id"`
		Name          string                    `json:"name"`
		Type          string                    `json:"type"`
		Description   string                    `json:"description,omitempty"`
		Config        map[string]any            `json:"config"`
		Subscriptions []model.EventSubscription `json:"subscriptions,omitempty"`
		Tags          []string                  `json:"tags,omitempty"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	if req.ID == "" || req.Name == "" || req.Type == "" {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "id, name, and type are required")
		return
	}

	if req.Config == nil {
		req.Config = make(map[string]any)
	}

	i := &model.Integration{
		ID:            req.ID,
		Name:          req.Name,
		Type:          req.Type,
		Status:        "inactive",
		Description:   req.Description,
		Config:        req.Config,
		Subscriptions: req.Subscriptions,
		Tags:          req.Tags,
		CreatedAt:     time.Now(),
		UpdatedAt:     time.Now(),
	}

	if err := h.mgr.Create(c.Request.Context(), i); err != nil {
		if errors.Is(err, integration.ErrInvalidIntegrationConfig) {
			RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
			return
		}
		RespondError(c, http.StatusInternalServerError, "CREATE_ERROR", err.Error())
		return
	}

	RespondCreated(c, sanitizeIntegration(i))
}

// Get
// @Produce json
// @Summary Get resource
// @Tags integration
// @Param id path string true "Integration ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id} [get]
func (h *IntegrationHandler) Get(c *gin.Context) {
	id := c.Param("id")
	i, err := h.mgr.Get(c.Request.Context(), id)
	if err != nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", err.Error())
		return
	}
	RespondOK(c, sanitizeIntegration(i))
}

// List
// @Produce json
// @Summary List integrations
// @Tags integration
// @Success 200 {object} object
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations [get]
func (h *IntegrationHandler) List(c *gin.Context) {
	integrations, err := h.mgr.List(c.Request.Context())
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "LIST_ERROR", err.Error())
		return
	}
	if integrations == nil {
		integrations = []*model.Integration{}
	}
	RespondOK(c, gin.H{"items": sanitizeIntegrations(integrations)})
}

// Update
// @Accept json
// @Produce json
// @Summary Update resource
// @Tags integration
// @Param id path string true "Integration ID"
// @Param body body object true "Integration update fields"
// @Success 200 {object} object
// @Failure 400 {object} APIError
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id} [put]
func (h *IntegrationHandler) Update(c *gin.Context) {
	id := c.Param("id")

	existing, err := h.mgr.Get(c.Request.Context(), id)
	if err != nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", err.Error())
		return
	}

	var req struct {
		Name          *string                   `json:"name,omitempty"`
		Description   *string                   `json:"description,omitempty"`
		Config        map[string]any            `json:"config,omitempty"`
		Subscriptions []model.EventSubscription `json:"subscriptions,omitempty"`
		Tags          []string                  `json:"tags,omitempty"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	if req.Name != nil {
		existing.Name = *req.Name
	}
	if req.Description != nil {
		existing.Description = *req.Description
	}
	if req.Config != nil {
		existing.Config = mergeIntegrationCredentialConfig(existing.Config, req.Config)
	}
	if req.Subscriptions != nil {
		existing.Subscriptions = req.Subscriptions
	}
	if req.Tags != nil {
		existing.Tags = req.Tags
	}
	existing.UpdatedAt = time.Now()

	if err := h.mgr.Update(c.Request.Context(), existing); err != nil {
		if errors.Is(err, integration.ErrInvalidIntegrationConfig) {
			RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
			return
		}
		RespondError(c, http.StatusInternalServerError, "UPDATE_ERROR", err.Error())
		return
	}

	RespondOK(c, sanitizeIntegration(existing))
}

// Delete
// @Produce json
// @Summary Delete resource
// @Tags integration
// @Param id path string true "Integration ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id} [delete]
func (h *IntegrationHandler) Delete(c *gin.Context) {
	id := c.Param("id")
	if err := h.mgr.Delete(c.Request.Context(), id); err != nil {
		RespondError(c, http.StatusInternalServerError, "DELETE_ERROR", err.Error())
		return
	}
	RespondOK(c, gin.H{"deleted": true})
}

// Start
// @Produce json
// @Summary Start
// @Tags integration
// @Param id path string true "Integration ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id}/start [post]
func (h *IntegrationHandler) Start(c *gin.Context) {
	id := c.Param("id")
	if err := h.mgr.Start(c.Request.Context(), id); err != nil {
		RespondError(c, http.StatusInternalServerError, "START_ERROR", err.Error())
		return
	}
	RespondOK(c, gin.H{"status": "active"})
}

// Stop
// @Produce json
// @Summary Stop
// @Tags integration
// @Param id path string true "Integration ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id}/stop [post]
func (h *IntegrationHandler) Stop(c *gin.Context) {
	id := c.Param("id")
	if err := h.mgr.Stop(c.Request.Context(), id); err != nil {
		RespondError(c, http.StatusInternalServerError, "STOP_ERROR", err.Error())
		return
	}
	RespondOK(c, gin.H{"status": "inactive"})
}

// Restart
// @Produce json
// @Summary Restart
// @Tags integration
// @Param id path string true "Integration ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id}/restart [post]
func (h *IntegrationHandler) Restart(c *gin.Context) {
	id := c.Param("id")
	if err := h.mgr.Restart(c.Request.Context(), id); err != nil {
		RespondError(c, http.StatusInternalServerError, "RESTART_ERROR", err.Error())
		return
	}
	RespondOK(c, gin.H{"status": "active"})
}

// Status
// @Summary Status
// @Tags integration
// @Produce json
// @Param id path string true "Integration ID"
// @Success 200 {object} object
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id}/status [get]
func (h *IntegrationHandler) Status(c *gin.Context) {
	id := c.Param("id")
	rt, exists := h.mgr.GetRuntime(id)
	if !exists {
		RespondOK(c, gin.H{"status": "inactive", "running": false})
		return
	}
	RespondOK(c, gin.H{
		"status":  string(rt.Status()),
		"running": rt.Status() == integration.RuntimeActive,
		"metrics": rt.Metrics(),
	})
}

// HealthCheck
// @Produce json
// @Summary Health check
// @Tags integration
// @Param id path string true "Integration ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id}/health [get]
func (h *IntegrationHandler) HealthCheck(c *gin.Context) {
	id := c.Param("id")
	rt, exists := h.mgr.GetRuntime(id)
	if !exists {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "integration not running")
		return
	}

	if err := rt.HealthCheck(); err != nil {
		RespondOK(c, gin.H{"healthy": false, "error": err.Error()})
		return
	}
	RespondOK(c, gin.H{"healthy": true})
}

// Metrics
// @Summary Metrics
// @Tags integration
// @Produce json
// @Success 200 {object} object
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/metrics [get]
func (h *IntegrationHandler) Metrics(c *gin.Context) {
	allMetrics := h.mgr.AllMetrics()
	if allMetrics == nil {
		allMetrics = map[string]integration.RuntimeMetrics{}
	}
	RespondOK(c, allMetrics)
}

// Types
// @Summary Types
// @Tags integration
// @Produce json
// @Success 200 {object} object
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/types [get]
func (h *IntegrationHandler) Types(c *gin.Context) {
	types := h.mgr.Registry().ListTypes()
	if types == nil {
		types = []string{}
	}
	RespondOK(c, gin.H{"types": types})
}

// MLSetup
// @Description Called by Label Studio when connecting an ML Backend to a project
// @Accept json
// @Produce json
// @Summary MLSetup
// @Tags integration
// @Param id path string true "Integration ID"
// @Param body body labelstudio.SetupRequest true "Setup request"
// @Success 200 {object} object
// @Failure 400 {object} APIError
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id}/setup [post]
func (h *IntegrationHandler) MLSetup(c *gin.Context) {
	id := c.Param("id")
	rt, exists := h.mgr.GetRuntime(id)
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

// MLPredict
// @Description Called by Label Studio to get predictions for labeling tasks
// @Accept json
// @Produce json
// @Summary MLPredict
// @Tags integration
// @Param id path string true "Integration ID"
// @Param body body labelstudio.PredictRequest true "Predict request"
// @Success 200 {object} object
// @Failure 400 {object} APIError
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id}/predict [post]
func (h *IntegrationHandler) MLPredict(c *gin.Context) {
	id := c.Param("id")
	rt, exists := h.mgr.GetRuntime(id)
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
		h.log.Warnw("predict request parse error", "error", err, "id", id)
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	h.log.Infow("predict request received",
		"id", id,
		"taskCount", len(req.Tasks),
		"project", req.Project,
		"modelVersion", req.ModelVersion,
		"labelConfigLen", len(req.LabelConfig),
	)
	for i, t := range req.Tasks {
		h.log.Infow("predict task detail",
			"id", id,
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

	if rt, exists := h.mgr.GetRuntime(id); exists {
		rt.RecordPredict(duration, err)
	}

	if err != nil {
		h.log.Errorw("predict failed", "id", id, "error", err, "duration", duration)
		RespondError(c, http.StatusInternalServerError, "PREDICT_ERROR", err.Error())
		return
	}

	h.log.Infow("predict response sent", "id", id, "duration", duration, "resultType", fmt.Sprintf("%T", result))

	c.JSON(http.StatusOK, result)
}

// MLWebhook
// @Description Called by Label Studio for annotation events and training requests
// @Accept json
// @Produce json
// @Summary MLWebhook
// @Tags integration
// @Param id path string true "Integration ID"
// @Param body body labelstudio.WebhookPayload true "Webhook payload"
// @Success 200 {object} object
// @Failure 400 {object} APIError
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id}/webhook [post]
func (h *IntegrationHandler) MLWebhook(c *gin.Context) {
	id := c.Param("id")
	rt, exists := h.mgr.GetRuntime(id)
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

	var payload labelstudio.WebhookPayload
	if err := c.ShouldBindJSON(&payload); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	if err := webhookConsumer.HandleWebhook(c.Request.Context(), payload.Action, payload.Project); err != nil {
		RespondError(c, http.StatusInternalServerError, "WEBHOOK_ERROR", err.Error())
		return
	}

	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

// MLMetrics
// @Description Returns runtime metrics for the ML Backend
// @Summary MLMetrics
// @Tags integration
// @Produce json
// @Param id path string true "Integration ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id}/ml-metrics [get]
func (h *IntegrationHandler) MLMetrics(c *gin.Context) {
	id := c.Param("id")
	rt, exists := h.mgr.GetRuntime(id)
	if !exists {
		c.JSON(http.StatusOK, gin.H{})
		return
	}
	c.JSON(http.StatusOK, rt.Metrics())
}
