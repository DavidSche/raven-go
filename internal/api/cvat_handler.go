package api

import (
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/DavidSche/raven-go/internal/integration"
	"github.com/DavidSche/raven-go/internal/integration/cvat"
	"github.com/DavidSche/raven-go/pkg/logger"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// CvatHandler — CVAT 集成 API 处理器
type CvatHandler struct {
	mgr *integration.Manager
	log *zap.SugaredLogger
}

// NewCvatHandler 创建 CVAT 处理器
func NewCvatHandler(mgr *integration.Manager) *CvatHandler {
	return &CvatHandler{
		mgr: mgr,
		log: logger.With(zap.String("component", "cvat_handler")),
	}
}

// getCvatDriver 从运行时获取 CVAT Driver

func (h *CvatHandler) getCvatDriver(c *gin.Context) *cvat.CvatDriver {
	id := c.Param("id")
	rt, exists := h.mgr.GetRuntime(id)
	if !exists {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "integration not found or not active")
		return nil
	}

	driver := rt.Driver()
	cvatDrv, ok := driver.(*cvat.CvatDriver)
	if !ok {
		RespondError(c, http.StatusBadRequest, "NOT_CVAT", "integration is not a CVAT driver")
		return nil
	}
	return cvatDrv
}

// AnnotateJob — POST /integrations/:id/cvat/annotate/job
// @Accept json
// @Produce json
// @Summary AnnotateJob
// @Tags cvat
// @Param id path string true "Integration ID"
// @Param body body cvat.AnnotateRequest true "Annotate request"
// @Success 201 {object} object
// @Failure 400 {object} APIError
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id}/cvat/annotate/job [post]
func (h *CvatHandler) AnnotateJob(c *gin.Context) {
	drv := h.getCvatDriver(c)
	if drv == nil {
		return
	}

	var req cvat.AnnotateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		h.log.Errorw("bind json failed", "error", err)
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	if req.JobID == nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "job_id is required")
		return
	}

	h.log.Infow("annotate job request", "project_id", req.ProjectID, "task_id", req.TaskID, "job_id", req.JobID)

	handle, err := drv.AnnotateJob(c.Request.Context(), &req)
	if err != nil {
		h.log.Errorw("annotate job failed", "error", err, "project_id", req.ProjectID, "task_id", req.TaskID, "job_id", req.JobID)
		RespondError(c, http.StatusInternalServerError, "ANNOTATE_ERROR", "failed to start annotation")
		return
	}

	h.log.Infow("annotate job started", "handle_id", handle.ID)
	RespondCreated(c, handle)
}

// AnnotateTask — POST /integrations/:id/cvat/annotate/task
// @Accept json
// @Produce json
// @Summary AnnotateTask
// @Tags cvat
// @Param id path string true "Integration ID"
// @Param body body cvat.AnnotateRequest true "Annotate request"
// @Success 201 {object} object
// @Failure 400 {object} APIError
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id}/cvat/annotate/task [post]
func (h *CvatHandler) AnnotateTask(c *gin.Context) {
	drv := h.getCvatDriver(c)
	if drv == nil {
		return
	}

	var req cvat.AnnotateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	handle, err := drv.AnnotateTask(c.Request.Context(), &req)
	if err != nil {
		h.log.Errorw("annotate task failed", "error", err, "project_id", req.ProjectID, "task_id", req.TaskID)
		RespondError(c, http.StatusInternalServerError, "ANNOTATE_ERROR", "failed to start annotation")
		return
	}

	RespondCreated(c, handle)
}

// GetAnnotateStatus — GET /integrations/:id/cvat/annotate/:handleId
// @Produce json
// @Summary Get AnnotateStatus
// @Tags cvat
// @Param id path string true "Integration ID"
// @Param handleId path string true "handleId"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id}/cvat/annotate/{handleId} [get]
func (h *CvatHandler) GetAnnotateStatus(c *gin.Context) {
	drv := h.getCvatDriver(c)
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

// ListAnnotateStatus — GET /integrations/:id/cvat/annotate
// @Summary List AnnotateStatus
// @Tags cvat
// @Produce json
// @Param id path string true "Integration ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id}/cvat/annotate [get]
func (h *CvatHandler) ListAnnotateStatus(c *gin.Context) {
	drv := h.getCvatDriver(c)
	if drv == nil {
		return
	}

	var filter cvat.AnnotateFilter
	filter.Status = cvat.AnnotateStatus(c.Query("status"))
	if taskID := c.Query("task_id"); taskID != "" {
		if tid, err := strconv.Atoi(taskID); err == nil {
			filter.TaskID = tid
		}
	}

	handles, err := drv.ListAnnotateStatus(c.Request.Context(), filter)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "LIST_ERROR", err.Error())
		return
	}

	if handles == nil {
		handles = []*cvat.AnnotateHandle{}
	}
	RespondOK(c, gin.H{"items": handles})
}

// CancelAnnotate — POST /integrations/:id/cvat/annotate/:handleId/cancel
// @Produce json
// @Summary CancelAnnotate
// @Tags cvat
// @Param id path string true "Integration ID"
// @Param handleId path string true "handleId"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id}/cvat/annotate/{handleId}/cancel [post]
func (h *CvatHandler) CancelAnnotate(c *gin.Context) {
	drv := h.getCvatDriver(c)
	if drv == nil {
		return
	}

	handleID := c.Param("handleId")
	if err := drv.CancelAnnotate(handleID); err != nil {
		msg := err.Error()
		if strings.Contains(msg, "not found") {
			RespondError(c, http.StatusNotFound, "NOT_FOUND", msg)
		} else if strings.Contains(msg, "cannot cancel") {
			RespondError(c, http.StatusConflict, "CONFLICT", msg)
		} else {
			h.log.Errorw("cancel annotate failed", "error", err, "handleId", handleID)
			RespondError(c, http.StatusInternalServerError, "CANCEL_ERROR", "failed to cancel annotation")
		}
		return
	}

	RespondOK(c, gin.H{"status": "cancelling"})
}

// Webhook — POST /integrations/:id/cvat/webhook
// @Accept json
// @Summary Webhook
// @Tags cvat
// @Produce json
// @Param id path string true "Integration ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id}/cvat/webhook [post]
func (h *CvatHandler) Webhook(c *gin.Context) {
	drv := h.getCvatDriver(c)
	if drv == nil {
		return
	}

	drv.HandleRawWebhook(c.Writer, c.Request)
}

// ListProjects — GET /integrations/:id/cvat/projects
// @Produce json
// @Summary List Projects
// @Tags cvat
// @Param id path string true "Integration ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id}/cvat/projects [get]
func (h *CvatHandler) ListProjects(c *gin.Context) {
	drv := h.getCvatDriver(c)
	if drv == nil {
		return
	}

	client := drv.GetClient()
	projects, err := client.ListProjects(c.Request.Context())
	if err != nil {
		h.log.Errorw("list cvat projects failed", "error", err)
		RespondError(c, http.StatusInternalServerError, "SYNC_ERROR", err.Error())
		return
	}

	if projects == nil {
		projects = []cvat.Project{}
	}
	RespondOK(c, gin.H{"items": projects})
}

// ListTasks — GET /integrations/:id/cvat/tasks?project_id=X
// @Produce json
// @Summary List Tasks
// @Tags cvat
// @Param id path string true "Integration ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id}/cvat/tasks [get]
func (h *CvatHandler) ListTasks(c *gin.Context) {
	drv := h.getCvatDriver(c)
	if drv == nil {
		return
	}

	var projectID int
	if pid := c.Query("project_id"); pid != "" {
		if n, err := strconv.Atoi(pid); err == nil {
			projectID = n
		}
	}

	client := drv.GetClient()
	tasks, err := client.ListTasks(c.Request.Context(), projectID)
	if err != nil {
		h.log.Errorw("list cvat tasks failed", "error", err, "project_id", projectID)
		RespondError(c, http.StatusInternalServerError, "SYNC_ERROR", err.Error())
		return
	}

	if tasks == nil {
		tasks = []cvat.Task{}
	}
	RespondOK(c, gin.H{"items": tasks})
}

// ListJobs — GET /integrations/:id/cvat/jobs?task_id=X
// @Produce json
// @Summary List Jobs
// @Tags cvat
// @Param id path string true "Integration ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/integrations/{id}/cvat/jobs [get]
func (h *CvatHandler) ListJobs(c *gin.Context) {
	drv := h.getCvatDriver(c)
	if drv == nil {
		return
	}

	var taskID int
	if tid := c.Query("task_id"); tid != "" {
		if n, err := strconv.Atoi(tid); err == nil {
			taskID = n
		}
	}

	client := drv.GetClient()
	jobs, err := client.ListJobs(c.Request.Context(), taskID)
	if err != nil {
		h.log.Errorw("list cvat jobs failed", "error", err, "task_id", taskID)
		RespondError(c, http.StatusInternalServerError, "SYNC_ERROR", err.Error())
		return
	}

	if jobs == nil {
		jobs = []cvat.Job{}
	}
	RespondOK(c, gin.H{"items": jobs})
}

// ============================================================
// 导出
// ============================================================

// StartExport — POST /integrations/:id/cvat/export
func (h *CvatHandler) StartExport(c *gin.Context) {
	drv := h.getCvatDriver(c)
	if drv == nil {
		return
	}

	var req cvat.ExportRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}
	if req.Format == "" {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "format is required")
		return
	}

	var handle *cvat.ExportHandle
	var err error
	switch req.Target {
	case cvat.ExportTargetProject:
		if req.ProjectID <= 0 {
			RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "project_id must be positive")
			return
		}
		handle, err = drv.ExportProject(c.Request.Context(), req)
	case cvat.ExportTargetTask:
		if req.TaskID <= 0 {
			RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "task_id must be positive")
			return
		}
		handle, err = drv.ExportTask(c.Request.Context(), req)
	default:
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "invalid target, must be 'project' or 'task'")
		return
	}

	if err != nil {
		h.log.Errorw("start export failed", "error", err, "target", req.Target, "format", req.Format)
		RespondError(c, http.StatusInternalServerError, "EXPORT_ERROR", "failed to start export")
		return
	}

	h.log.Infow("export started", "handleId", handle.ID, "target", req.Target, "format", req.Format)
	RespondCreated(c, handle)
}

// ListExport — GET /integrations/:id/cvat/export
func (h *CvatHandler) ListExport(c *gin.Context) {
	drv := h.getCvatDriver(c)
	if drv == nil {
		return
	}
	handles := drv.ListExportStatus()
	if handles == nil {
		handles = []cvat.ExportHandle{}
	}
	RespondOK(c, gin.H{"items": handles})
}

// ListExportFormats — GET /integrations/:id/cvat/export/formats
func (h *CvatHandler) ListExportFormats(c *gin.Context) {
	drv := h.getCvatDriver(c)
	if drv == nil {
		return
	}
	formats, err := drv.ListExportFormats(c.Request.Context())
	if err != nil {
		h.log.Errorw("list export formats failed", "error", err)
		RespondError(c, http.StatusInternalServerError, "FORMATS_ERROR", "failed to list export formats")
		return
	}
	RespondOK(c, formats)
}

// GetExport — GET /integrations/:id/cvat/export/:handleId
func (h *CvatHandler) GetExport(c *gin.Context) {
	drv := h.getCvatDriver(c)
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

// CancelExport — POST /integrations/:id/cvat/export/:handleId/cancel
func (h *CvatHandler) CancelExport(c *gin.Context) {
	drv := h.getCvatDriver(c)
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

// DownloadExport — GET /integrations/:id/cvat/export/:handleId/download
func (h *CvatHandler) DownloadExport(c *gin.Context) {
	drv := h.getCvatDriver(c)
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
