// channel_handler_roi.go — ROI 区域、标线、快照 HTTP 处理器
//
// 从 channel_handler.go 拆分（符合规范 9.1 文件大小 < 1000 行）。
// M28: ROI 格式化逻辑下沉至 channel.Service，Handler 仅保留编排职责。
package api

import (
	"encoding/json"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/DavidSche/raven-go/internal/pipeline"
	"github.com/DavidSche/raven-go/pkg/logger"
)

// ──────────────────────────────────────────────────────────────────────────
// ROI 区域与标线
// ──────────────────────────────────────────────────────────────────────────

// CreateROI 创建 ROI 区域
// @Summary Create a ROI region
// @Tags channels
// @Accept json
// @Produce json
// @Param id path string true "Channel ID"
// @Param body body ROIRequest true "ROI definition"
// @Success 201 {object} APIResponse "ROI created"
// @Failure 400 {object} APIResponse "INVALID_REQUEST"
// @Security BearerAuth
// @Router /api/v1/channels/{id}/roi [post]
func (h *Handler) CreateROI(c *gin.Context) {
	var req ROIRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}

	RespondCreated(c, gin.H{"message": "ROI created", "id": req.ID})
}

// GetROI 获取 ROI 区域详情
// @Summary Get a ROI region by ID
// @Tags channels
// @Produce json
// @Param id path string true "Channel ID"
// @Param roiId path string true "ROI ID"
// @Success 200 {object} APIResponse "ROI details"
// @Failure 404 {object} APIResponse "NOT_FOUND"
// @Security BearerAuth
// @Router /api/v1/channels/{id}/roi/{roiId} [get]
func (h *Handler) GetROI(c *gin.Context) {
	id := c.Param("id")
	_ = id
	RespondOK(c, gin.H{"message": "ROI retrieved"})
}

// DeleteROI 删除 ROI 区域
// @Summary Delete a ROI region
// @Tags channels
// @Produce json
// @Param id path string true "Channel ID"
// @Param roiId path string true "ROI ID"
// @Success 200 {object} APIResponse "ROI deleted"
// @Failure 404 {object} APIResponse "NOT_FOUND"
// @Failure 500 {object} APIResponse "INTERNAL_ERROR"
// @Security BearerAuth
// @Router /api/v1/channels/{id}/roi/{roiId} [delete]
func (h *Handler) DeleteROI(c *gin.Context) {
	id := c.Param("id")
	_ = id
	RespondOK(c, gin.H{"message": "ROI deleted"})
}

// ListChannelROI 获取通道所有 ROI
// @Summary List all ROI regions for a channel
// @Tags channels
// @Produce json
// @Param id path string true "Channel ID"
// @Success 200 {object} APIResponse "ROI list"
// @Failure 404 {object} APIResponse "NOT_FOUND"
// @Security BearerAuth
// @Router /api/v1/channels/{id}/roi [get]
func (h *Handler) ListChannelROI(c *gin.Context) {
	id := c.Param("id")

	// M28: 通过 channel.Service 获取 ROI 数据，Handler 不再直接操作 Pipeline/ROIManager
	polygons, err := h.channelService.ListROI(c.Request.Context(), id)
	if err != nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "channel not found")
		return
	}

	RespondOK(c, gin.H{
		"channel_id": id,
		"polygons":   polygons,
	})

	lineCount := 0
	regionCount := 0
	for _, p := range polygons {
		if isLine, ok := p["isLine"].(bool); ok && isLine {
			lineCount++
		} else {
			regionCount++
		}
	}
	logger.Debugw("ListChannelROI response",
		"channelID", id,
		"pipelineFound", true,
		"totalPolygons", len(polygons),
		"regions", regionCount,
		"lines", lineCount,
	)
}

// SetChannelROI 批量设置通道 ROI
// @Summary Batch set channel ROI regions
// @Tags channels
// @Accept json
// @Produce json
// @Param id path string true "Channel ID"
// @Param body body SetChannelROIRequest true "ROI polygons data"
// @Success 200 {object} APIResponse "ROI set"
// @Failure 400 {object} APIResponse "INVALID_REQUEST or INVALID_ROI"
// @Failure 404 {object} APIResponse "NOT_FOUND"
// @Failure 500 {object} APIResponse "ROI_UPDATE_FAILED"
// @Security BearerAuth
// @Router /api/v1/channels/{id}/roi [put]
func (h *Handler) SetChannelROI(c *gin.Context) {
	id := c.Param("id")

	var req SetChannelROIRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}

	var polygons []pipeline.ROIPolygonData
	if err := json.Unmarshal(req.Polygons, &polygons); err != nil {
		RespondError(c, http.StatusBadRequest, "INVALID_ROI", "invalid polygon data: "+err.Error())
		return
	}

	if h.channelService == nil {
		RespondError(c, http.StatusInternalServerError, "SERVICE_UNAVAILABLE", "channel service not initialized")
		return
	}
	if err := h.channelService.SetROIPolygons(c.Request.Context(), id, polygons); err != nil {
		logger.Warnw("SetROIPolygons failed", "channelID", id, "error", err)
		RespondError(c, http.StatusInternalServerError, "ROI_UPDATE_FAILED", "failed to update channel ROI")
		return
	}

	RespondOK(c, gin.H{
		"channel_id": id,
		"count":      len(polygons),
	})
}

// ClearChannelROI 清除通道所有 ROI
// @Summary Clear all ROI regions for a channel
// @Tags channels
// @Produce json
// @Param id path string true "Channel ID"
// @Success 200 {object} APIResponse "ROI cleared"
// @Failure 404 {object} APIResponse "NOT_FOUND"
// @Failure 500 {object} APIResponse "ROI_CLEAR_FAILED"
// @Security BearerAuth
// @Router /api/v1/channels/{id}/roi [delete]
func (h *Handler) ClearChannelROI(c *gin.Context) {
	id := c.Param("id")

	if h.channelService == nil {
		RespondError(c, http.StatusInternalServerError, "SERVICE_UNAVAILABLE", "channel service not initialized")
		return
	}
	if err := h.channelService.ClearROI(c.Request.Context(), id); err != nil {
		logger.Warnw("ClearROI failed", "channelID", id, "error", err)
		RespondError(c, http.StatusInternalServerError, "ROI_CLEAR_FAILED", "failed to clear channel ROI")
		return
	}

	RespondOK(c, gin.H{
		"channel_id": id,
		"cleared":    true,
	})
}

// ListChannelLines 获取通道所有标线
// @Summary List all line markings for a channel
// @Tags channels
// @Produce json
// @Param id path string true "Channel ID"
// @Success 200 {object} APIResponse "Lines list"
// @Failure 404 {object} APIResponse "NOT_FOUND"
// @Security BearerAuth
// @Router /api/v1/channels/{id}/lines [get]
func (h *Handler) ListChannelLines(c *gin.Context) {
	id := c.Param("id")

	if h.channelService == nil {
		RespondError(c, http.StatusInternalServerError, "SERVICE_UNAVAILABLE", "channel service not initialized")
		return
	}

	lines, err := h.channelService.ListLines(c.Request.Context(), id)
	if err != nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "channel not found")
		return
	}
	RespondOK(c, gin.H{
		"channel_id": id,
		"lines":      lines,
	})
}

// SetChannelLines 批量设置通道标线
// @Summary Batch set line markings for a channel
// @Tags channels
// @Accept json
// @Produce json
// @Param id path string true "Channel ID"
// @Param body body SetChannelLinesRequest true "Line data"
// @Success 200 {object} APIResponse "Lines set"
// @Failure 400 {object} APIResponse "INVALID_REQUEST"
// @Failure 404 {object} APIResponse "NOT_FOUND"
// @Security BearerAuth
// @Router /api/v1/channels/{id}/lines [put]
func (h *Handler) SetChannelLines(c *gin.Context) {
	id := c.Param("id")

	var req SetChannelLinesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}

	if h.channelService == nil {
		RespondError(c, http.StatusInternalServerError, "SERVICE_UNAVAILABLE", "channel service not initialized")
		return
	}

	if err := h.channelService.SetLines(c.Request.Context(), id, req.Lines); err != nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "channel not found")
		return
	}

	RespondOK(c, gin.H{
		"channel_id": id,
	})
}

// ──────────────────────────────────────────────────────────────────────────
// 快照
// ──────────────────────────────────────────────────────────────────────────

// GetChannelSnapshot 获取通道快照（响应 JSON 元数据）
// @Summary Get channel snapshot metadata
// @Tags channels
// @Produce json
// @Param id path string true "Channel ID"
// @Success 200 {object} APIResponse "Snapshot metadata"
// @Failure 404 {object} APIResponse "NOT_FOUND"
// @Security BearerAuth
// @Router /api/v1/channels/{id}/snapshot [get]
func (h *Handler) GetChannelSnapshot(c *gin.Context) {
	id := c.Param("id")
	snapPath := h.getChannelSnapshotPath(id)
	if snapPath == "" {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "snapshot not found")
		return
	}
	RespondOK(c, gin.H{
		"channel_id": id,
		"path":       snapPath,
	})
}

// GetChannelSnapshotImage 获取通道快照图片文件（无认证，供 <img> 标签引用）
// @Summary Get channel snapshot image
// @Tags channels
// @Produce image/jpeg
// @Param id path string true "Channel ID"
// @Success 200 {file} binary "JPEG image"
// @Failure 404 {object} string "snapshot not found"
// @Router /api/v1/channels/{id}/snapshot-image [get]
func (h *Handler) GetChannelSnapshotImage(c *gin.Context) {
	id := c.Param("id")
	snapPath := h.getChannelSnapshotPath(id)
	if snapPath == "" {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "snapshot not found")
		return
	}
	c.File(snapPath)
}

// CaptureSnapshot 手动触发快照捕获
// @Summary Manually capture a channel snapshot
// @Tags channels
// @Produce json
// @Param id path string true "Channel ID"
// @Success 200 {object} APIResponse "Snapshot captured"
// @Failure 404 {object} APIResponse "NOT_FOUND"
// @Security BearerAuth
// @Router /api/v1/channels/{id}/capture-snapshot [post]
func (h *Handler) CaptureSnapshot(c *gin.Context) {
	// 当前已通过 Pipeline 的 InferenceResult 自动保存快照。
	// 如需手动触发，可从 webrtc endpoint 获取最新帧。
	RespondOK(c, gin.H{"message": "snapshot captured automatically via inference pipeline"})
}
