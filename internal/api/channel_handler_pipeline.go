// channel_handler_pipeline.go — 管道（Pipeline）与流程图（Flow）HTTP 处理器
//
// 从 channel_handler.go 拆分（符合规范 9.1 文件大小 < 1000 行）。
package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/DavidSche/raven-go/internal/config"
)

// ──────────────────────────────────────────────────────────────────────────
// 管道（Pipeline）与流程图（Flow）
// ──────────────────────────────────────────────────────────────────────────

// GetPipelineStatus 获取通道管道状态
// @Summary Get channel pipeline status
// @Tags channels
// @Produce json
// @Param id path string true "Channel ID"
// @Success 200 {object} APIResponse{data=map[string]any} "Pipeline status"
// @Failure 404 {object} APIResponse "NOT_FOUND"
// @Failure 500 {object} APIResponse "INTERNAL_ERROR"
// @Security BearerAuth
// @Router /api/v1/channels/{id}/pipeline [get]
func (h *Handler) GetPipelineStatus(c *gin.Context) {
	id := c.Param("id")
	p := h.getPipeline(id)
	if p == nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "channel not found")
		return
	}
	stages := p.GetStageStatus()
	RespondOK(c, gin.H{
		"channel_id": id,
		"stages":     stages,
		"metrics":    p.GetStageMetrics(),
	})
}

// UpdatePipeline 更新通道管道配置
// @Summary Update channel pipeline config
// @Tags channels
// @Accept json
// @Produce json
// @Param id path string true "Channel ID"
// @Param body body config.PipelineConfig true "Pipeline configuration"
// @Success 200 {object} APIResponse "Pipeline updated"
// @Failure 400 {object} APIResponse "INVALID_REQUEST"
// @Failure 404 {object} APIResponse "NOT_FOUND"
// @Security BearerAuth
// @Router /api/v1/channels/{id}/pipeline [put]
func (h *Handler) UpdatePipeline(c *gin.Context) {
	id := c.Param("id")
	p := h.getPipeline(id)
	if p == nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "channel not found")
		return
	}

	var req config.PipelineConfig
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}
	if len(req.Stages) == 0 {
		RespondError(c, http.StatusBadRequest, "INVALID_REQUEST", "stages must not be empty")
		return
	}

	p.RebuildStages(&req)
	RespondOK(c, gin.H{
		"channel_id": id,
		"stages":     p.GetStageStatus(),
	})
}

// GetPipelineRuntime 获取管道运行时状态
// @Summary Get pipeline runtime status
// @Tags channels
// @Produce json
// @Param id path string true "Channel ID"
// @Success 200 {object} APIResponse{data=map[string]any} "Runtime status"
// @Failure 404 {object} APIResponse "NOT_FOUND"
// @Failure 500 {object} APIResponse "INTERNAL_ERROR"
// @Security BearerAuth
// @Router /api/v1/channels/{id}/pipeline/runtime [get]
func (h *Handler) GetPipelineRuntime(c *gin.Context) {
	id := c.Param("id")

	if h.scenarioMgr == nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "runtime not available")
		return
	}

	rt := h.scenarioMgr.GetChannelRuntime(id)
	if rt == nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "channel runtime not found")
		return
	}

	RespondOK(c, rt.GetPipelineRuntimeStatus())
}

// PausePipeline 暂停管道
// @Summary Pause channel pipeline
// @Tags channels
// @Produce json
// @Param id path string true "Channel ID"
// @Success 200 {object} APIResponse "Pipeline paused"
// @Failure 404 {object} APIResponse "NOT_FOUND"
// @Failure 400 {object} APIResponse "PAUSE_FAILED"
// @Security BearerAuth
// @Router /api/v1/channels/{id}/pipeline/pause [post]
func (h *Handler) PausePipeline(c *gin.Context) {
	id := c.Param("id")

	if h.scenarioMgr == nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "runtime not available")
		return
	}

	rt := h.scenarioMgr.GetChannelRuntime(id)
	if rt == nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "channel runtime not found")
		return
	}

	if err := rt.PauseInference(); err != nil {
		RespondError(c, http.StatusBadRequest, "PAUSE_FAILED", err.Error())
		return
	}

	RespondOK(c, gin.H{"message": "pipeline paused", "channel_id": id})
}

// ResumePipeline 恢复管道
// @Summary Resume channel pipeline
// @Tags channels
// @Produce json
// @Param id path string true "Channel ID"
// @Success 200 {object} APIResponse "Pipeline resumed"
// @Failure 404 {object} APIResponse "NOT_FOUND"
// @Failure 400 {object} APIResponse "RESUME_FAILED"
// @Security BearerAuth
// @Router /api/v1/channels/{id}/pipeline/resume [post]
func (h *Handler) ResumePipeline(c *gin.Context) {
	id := c.Param("id")

	if h.scenarioMgr == nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "runtime not available")
		return
	}

	rt := h.scenarioMgr.GetChannelRuntime(id)
	if rt == nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "channel runtime not found")
		return
	}

	if err := rt.ResumeInference(); err != nil {
		RespondError(c, http.StatusBadRequest, "RESUME_FAILED", err.Error())
		return
	}

	RespondOK(c, gin.H{"message": "pipeline resumed", "channel_id": id})
}

// ReloadPipeline 重新加载管道
// @Summary Reload channel pipeline
// @Tags channels
// @Accept json
// @Produce json
// @Param id path string true "Channel ID"
// @Param body body config.PipelineConfig true "New pipeline configuration"
// @Success 200 {object} APIResponse "Pipeline reloaded"
// @Failure 404 {object} APIResponse "NOT_FOUND"
// @Failure 400 {object} APIResponse "INVALID_REQUEST"
// @Security BearerAuth
// @Router /api/v1/channels/{id}/pipeline/reload [post]
func (h *Handler) ReloadPipeline(c *gin.Context) {
	id := c.Param("id")

	p := h.getPipeline(id)
	if p == nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "channel not found")
		return
	}

	var req config.PipelineConfig
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}
	if len(req.Stages) == 0 {
		RespondError(c, http.StatusBadRequest, "INVALID_REQUEST", "stages must not be empty")
		return
	}

	p.RebuildStages(&req)

	if h.scenarioMgr != nil {
		if rt := h.scenarioMgr.GetChannelRuntime(id); rt != nil {
			rt.UpdatePipelineFromReload(p)
		}
	}

	RespondOK(c, gin.H{
		"channel_id": id,
		"stages":     p.GetStageStatus(),
	})
}

// GetChannelFlow 获取通道流程图
// @Summary Get channel flow graph
// @Tags channels
// @Produce json
// @Param id path string true "Channel ID"
// @Success 200 {object} APIResponse{data=map[string]any} "Flow graph"
// @Security BearerAuth
// @Router /api/v1/channels/{id}/flow [get]
func (h *Handler) GetChannelFlow(c *gin.Context) {
	id := c.Param("id")
	graph := h.channelService.GetFlowGraph(id)

	if graph == nil {
		RespondOK(c, gin.H{"channel_id": id, "graph": nil})
		return
	}
	RespondOK(c, gin.H{"channel_id": id, "graph": graph})
}

// SetChannelFlow 设置通道流程图
// @Summary Set channel flow graph
// @Tags channels
// @Accept json
// @Produce json
// @Param id path string true "Channel ID"
// @Param body body ChannelFlowRequest true "Flow graph"
// @Success 200 {object} APIResponse "Flow set"
// @Failure 400 {object} APIResponse "INVALID_REQUEST"
// @Security BearerAuth
// @Router /api/v1/channels/{id}/flow [put]
func (h *Handler) SetChannelFlow(c *gin.Context) {
	id := c.Param("id")
	var req ChannelFlowRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}

	h.channelService.SetFlowGraph(id, req.Graph)
	RespondOK(c, gin.H{"channel_id": id, "saved": true})
}
