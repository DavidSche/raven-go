// channel_handler.go — 通道管理、管道（Pipeline）、ROI/标线、快照 HTTP 处理器
//
// 本文件仅做 HTTP 请求参数校验和响应序列化，业务逻辑全部委托给 channel.Service。
package api

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/DavidSche/raven-go/internal/channel"
	"github.com/DavidSche/raven-go/internal/pipeline"
	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/types"
	"github.com/DavidSche/raven-go/pkg/utils"

	"net/http"

	"github.com/gin-gonic/gin"
)

// ──────────────────────────────────────────────────────────────────────────
// 通道 CRUD 与生命周期
// ──────────────────────────────────────────────────────────────────────────

// CreateChannel 创建新的视频通道
// @Summary Create a new video channel
// @Description Probe the RTSP stream, create channel, start video reader and scenario runtime asynchronously
// @Tags channels
// @Accept json
// @Produce json
// @Param body body CreateChannelRequest true "Channel configuration (ID, source URL, profile)"
// @Success 201 {object} APIResponse{data=ChannelResponse} "Channel created"
// @Failure 400 {object} APIResponse "STREAM_OFFLINE or INVALID_REQUEST"
// @Failure 409 {object} APIResponse "CONFLICT - channel ID already exists"
// @Security BearerAuth
// @Router /api/v1/channels [post]
func (h *Handler) CreateChannel(c *gin.Context) {
	var req CreateChannelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		h.log.Errorw("invalid request", "error", err)
		RespondError(c, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}

	h.log.Infow("creating channel", "channelID", req.ID, "source", utils.SanitizeURL(req.Source), "profile", req.Profile)

	result, svcErr := h.channelService.CreateWithProbe(c.Request.Context(), req.ID, req.Source, req.Profile, req.Pipeline)
	if svcErr != nil {
		h.log.Warnw("channel creation failed", "channelID", req.ID, "error", svcErr)
		respondServiceError(c, svcErr)
		return
	}

	h.log.Infow("channel created and started successfully",
		"channelID", req.ID)

	// 异步恢复场景 + ROI 后续处理
	if h.scenarioMgr != nil && h.dataStore != nil {
		h.enableChannelScenariosDelayed(c.Request.Context(), req.ID)
	}

	ch := result.Channel
	RespondCreated(c, ChannelResponse{
		ID:           ch.ID,
		Source:       utils.SanitizeURL(ch.Source),
		State:        string(ch.GetState()),
		Health:       string(ch.GetHealth()),
		DesiredState: string(channel.DesiredRunning),
		Online:       true,
	})
}

// GetChannel 获取通道详细信息
// @Summary Get a channel by ID
// @Tags channels
// @Produce json
// @Param id path string true "Channel ID"
// @Success 200 {object} APIResponse "Channel status"
// @Failure 404 {object} APIResponse "NOT_FOUND"
// @Failure 500 {object} APIResponse "INTERNAL_ERROR"
// @Security BearerAuth
// @Router /api/v1/channels/{id} [get]
func (h *Handler) GetChannel(c *gin.Context) {
	id := c.Param("id")

	ch, exists := h.channelManager.GetChannel(id)
	if exists {
		RespondOK(c, ch.GetStats())
		return
	}

	if h.dataStore != nil {
		rec, err := h.dataStore.GetChannel(c.Request.Context(), id)
		if err == nil && rec != nil {
			chScenarios := []gin.H{}
			if scenarios, err := h.dataStore.ListScenarios(c.Request.Context()); err == nil {
				for _, sc := range scenarios {
					for _, binding := range sc.ChannelBindings {
						if binding.ChannelID == id {
							chScenarios = append(chScenarios, gin.H{
								"id":     sc.ID,
								"name":   sc.Name,
								"status": sc.Status,
							})
						}
					}
				}
			}
			RespondOK(c, gin.H{
				"id":            rec.ID,
				"source":        utils.SanitizeURL(rec.Source),
				"profile":       rec.Profile,
				"state":         rec.Status,
				"desired_state": rec.DesiredStatus,
				"health":        "disconnected",
				"width":         rec.Width,
				"height":        rec.Height,
				"online":        false,
				"scenarios":     chScenarios,
			})
			return
		}
	}

	RespondError(c, http.StatusNotFound, "NOT_FOUND", "channel not found")
}

// ListChannels 获取通道列表
// @Summary List all channels
// @Description Returns all channels merged with live runtime status from channel manager
// @Tags channels
// @Produce json
// @Success 200 {object} APIResponse "Channel list"
// @Failure 500 {object} APIResponse "INTERNAL_ERROR"
// @Security BearerAuth
// @Router /api/v1/channels [get]
func (h *Handler) ListChannels(c *gin.Context) {
	liveChannels := h.channelManager.ListChannels()
	liveMap := make(map[string]*types.ChannelStatus, len(liveChannels))
	for _, ch := range liveChannels {
		liveMap[ch.ID] = ch
	}

	channelScenarios := make(map[string][]gin.H)
	if h.dataStore != nil {
		scenarios, err := h.dataStore.ListScenarios(c.Request.Context())
		if err != nil {
			h.log.Warnw("failed to list scenarios for channel references", "error", err)
		} else {
			for _, sc := range scenarios {
				for _, binding := range sc.ChannelBindings {
					channelScenarios[binding.ChannelID] = append(channelScenarios[binding.ChannelID], gin.H{
						"id":     sc.ID,
						"name":   sc.Name,
						"status": sc.Status,
					})
				}
			}
		}
	}

	result := make([]gin.H, 0, len(liveChannels))
	seen := make(map[string]bool, len(liveChannels))

	if h.dataStore != nil {
		records, err := h.dataStore.ListChannels(c.Request.Context())
		if err != nil {
			h.log.Warnw("failed to list channels from store", "error", err)
		} else {
			for _, rec := range records {
				item := gin.H{
					"id":            rec.ID,
					"source":        utils.SanitizeURL(rec.Source),
					"profile":       rec.Profile,
					"state":         rec.Status,
					"desired_state": rec.DesiredStatus,
					"health":        "disconnected",
					"width":         rec.Width,
					"height":        rec.Height,
					"scenarios":     channelScenarios[rec.ID],
				}
				if live, ok := liveMap[rec.ID]; ok {
					item["state"] = live.State
					item["health"] = live.Health
					item["fps"] = live.FPS
					item["frameCount"] = live.FrameCount
					item["online"] = live.State == "running"
				} else {
					item["online"] = false
				}
				if h.scenarioMgr != nil {
					if rt := h.scenarioMgr.GetChannelRuntime(rec.ID); rt != nil {
						item["mode"] = rt.GetMode()
						item["runtime_state"] = rt.GetState()
						item["runtime_health"] = rt.GetHealth()
						item["display"] = rt.GetDisplayMode()
					}
				}
				if item["scenarios"] == nil {
					item["scenarios"] = []gin.H{}
				}
				result = append(result, item)
				seen[rec.ID] = true
			}
		}
	}

	for _, live := range liveChannels {
		if seen[live.ID] {
			continue
		}
		item := gin.H{
			"id":            live.ID,
			"source":        utils.SanitizeURL(live.Source),
			"state":         live.State,
			"desired_state": string(channel.DesiredRunning),
			"health":        live.Health,
			"fps":           live.FPS,
			"frameCount":    live.FrameCount,
			"online":        live.Online,
			"scenarios":     channelScenarios[live.ID],
		}
		if h.scenarioMgr != nil {
			if rt := h.scenarioMgr.GetChannelRuntime(live.ID); rt != nil {
				item["mode"] = rt.GetMode()
				item["runtime_state"] = rt.GetState()
				item["runtime_health"] = rt.GetHealth()
				item["display"] = rt.GetDisplayMode()
			}
		}
		if item["scenarios"] == nil {
			item["scenarios"] = []gin.H{}
		}
		result = append(result, item)
	}

	if result == nil {
		result = []gin.H{}
	}
	RespondOK(c, gin.H{"channels": result})
}

// DeleteChannel 删除通道
// @Summary Delete a channel
// @Tags channels
// @Produce json
// @Param id path string true "Channel ID"
// @Success 200 {object} APIResponse "Channel deleted"
// @Failure 404 {object} APIResponse "NOT_FOUND"
// @Failure 500 {object} APIResponse "INTERNAL_ERROR"
// @Security BearerAuth
// @Router /api/v1/channels/{id} [delete]
func (h *Handler) DeleteChannel(c *gin.Context) {
	id := c.Param("id")

	if err := h.channelService.DeleteChannel(c.Request.Context(), id); err != nil {
		if svcErr, ok := err.(*channel.ServiceError); ok && svcErr.Code == "NOT_FOUND" {
			h.log.Warnw("channel not found", "channelID", id)
			RespondError(c, http.StatusNotFound, "NOT_FOUND", fmt.Sprintf("channel %s not found", id))
			return
		}
		h.log.Warnw("channel deletion error", "channelID", id, "error", err)
		RespondError(c, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}

	h.log.Infow("channel deleted and resources cleaned up", "channelID", id)
	RespondOK(c, gin.H{"message": "channel deleted"})
}

// UpdateChannel 更新通道配置
// @Summary Update a channel
// @Tags channels
// @Accept json
// @Produce json
// @Param id path string true "Channel ID"
// @Param body body UpdateChannelRequest true "Channel update fields"
// @Success 200 {object} APIResponse "Channel updated"
// @Failure 400 {object} APIResponse "INVALID_REQUEST"
// @Failure 404 {object} APIResponse "NOT_FOUND"
// @Security BearerAuth
// @Router /api/v1/channels/{id} [put]
func (h *Handler) UpdateChannel(c *gin.Context) {
	id := c.Param("id")

	var req UpdateChannelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}

	// 校验 display 字段
	if req.Display != "" {
		validDisplays := map[string]bool{"always": true, "on_demand": true, "hidden": true}
		if !validDisplays[req.Display] {
			RespondError(c, http.StatusBadRequest, "INVALID_DISPLAY", "display must be one of: always, on_demand, hidden")
			return
		}
	}

	if err := h.channelService.UpdateChannel(c.Request.Context(), id, req.Source, req.Profile, req.Status, req.Display); err != nil {
		h.log.Warnw("failed to update channel", "channelID", id, "error", err)
		respondServiceError(c, err)
		return
	}

	RespondOK(c, gin.H{"message": "channel updated"})
}

// StartChannel 启动通道
// @Summary Start a channel
// @Tags channels
// @Produce json
// @Param id path string true "Channel ID"
// @Success 200 {object} APIResponse "Channel started"
// @Failure 400 {object} APIResponse "START_FAILED"
// @Failure 404 {object} APIResponse "NOT_FOUND"
// @Security BearerAuth
// @Router /api/v1/channels/{id}/start [post]
func (h *Handler) StartChannel(c *gin.Context) {
	id := c.Param("id")

	h.log.Infow("starting channel via API", "channelID", id)

	if err := h.channelService.StartChannel(c.Request.Context(), id); err != nil {
		respondServiceError(c, err)
		return
	}

	h.log.Infow("channel started successfully", "channelID", id)
	RespondOK(c, gin.H{"message": "channel started", "id": id})
}

// StopChannel 停止通道（异步）
// @Summary Stop a channel
// @Tags channels
// @Produce json
// @Param id path string true "Channel ID"
// @Success 200 {object} APIResponse "Channel stopped"
// @Failure 400 {object} APIResponse "STOP_FAILED"
// @Failure 404 {object} APIResponse "NOT_FOUND"
// @Security BearerAuth
// @Router /api/v1/channels/{id}/stop [post]
func (h *Handler) StopChannel(c *gin.Context) {
	id := c.Param("id")

	h.log.Infow("stopping channel via API", "channelID", id)

	if err := h.channelService.StopChannel(c.Request.Context(), id); err != nil {
		respondServiceError(c, err)
		return
	}

	RespondOK(c, gin.H{"message": "channel stopped", "id": id})
}

// ReconnectChannel 重新连接通道
// @Summary Reconnect a channel
// @Description Forcefully reconnect the RTSP stream and restart the video reader
// @Tags channels
// @Produce json
// @Param id path string true "Channel ID"
// @Success 200 {object} APIResponse "Channel reconnected"
// @Failure 400 {object} APIResponse "RECONNECT_FAILED"
// @Failure 404 {object} APIResponse "NOT_FOUND"
// @Security BearerAuth
// @Router /api/v1/channels/{id}/reconnect [post]
func (h *Handler) ReconnectChannel(c *gin.Context) {
	id := c.Param("id")

	h.log.Infow("reconnecting channel via API", "channelID", id)

	if err := h.channelService.ReconnectChannel(c.Request.Context(), id); err != nil {
		respondServiceError(c, err)
		return
	}

	h.log.Infow("channel reconnected successfully", "channelID", id)
	RespondOK(c, gin.H{"message": "channel reconnected", "id": id})
}

// CheckChannelStatus 检测通道连通性
// @Summary Check channel connectivity
// @Description Probe the RTSP stream and return online/offline status
// @Tags channels
// @Produce json
// @Param id path string true "Channel ID"
// @Success 200 {object} APIResponse "Probe result"
// @Failure 404 {object} APIResponse "NOT_FOUND"
// @Security BearerAuth
// @Router /api/v1/channels/{id}/check [post]
func (h *Handler) CheckChannelStatus(c *gin.Context) {
	id := c.Param("id")

	probeResult, err := h.channelService.CheckChannelStatus(c.Request.Context(), id)
	if err != nil {
		respondServiceError(c, err)
		return
	}

	RespondOK(c, gin.H{
		"channel_id": id,
		"online":     probeResult.Online,
		"width":      probeResult.Width,
		"height":     probeResult.Height,
		"latency_ms": probeResult.LatencyMs,
		"error":      probeResult.Error,
	})
}

// ──────────────────────────────────────────────────────────────────────────
// 内部辅助
// ──────────────────────────────────────────────────────────────────────────

// enableChannelScenariosDelayed 异步恢复通道的场景绑定。
func (h *Handler) enableChannelScenariosDelayed(ctx context.Context, channelID string) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logger.Errorw("panic recovered in goroutine", "error", r)
			}
		}()
		// CreateChannel 的 HTTP 生命周期在响应返回后结束；后续恢复必须与该取消信号解耦。
		ctx = context.WithoutCancel(ctx)
		timer := time.NewTimer(h.scenarioRestoreDelay)
		defer timer.Stop()
		<-timer.C
		// 加载 store 中该通道绑定的场景
		rec, err := h.dataStore.GetChannel(ctx, channelID)
		if err != nil || rec == nil || len(rec.ROI) == 0 {
			return
		}
		var polygons []pipeline.ROIPolygonData
		if err := json.Unmarshal(rec.ROI, &polygons); err != nil {
			logger.Warnw("failed to unmarshal channel ROI", "channelID", channelID, "error", err)
			return
		}
		if len(polygons) == 0 {
			return
		}
		if h.scenarioMgr != nil {
			rt := h.scenarioMgr.GetChannelRuntime(channelID)
			if rt != nil {
				rt.InjectSpatialAssets(convertROIPolygonsToAssets(polygons))
			}
		}
	}()
}

// respondServiceError 将 channel.ServiceError 转换为 HTTP 响应。
func respondServiceError(c *gin.Context, err error) {
	if svcErr, ok := err.(*channel.ServiceError); ok {
		switch svcErr.Code {
		case "STREAM_OFFLINE", "INVALID_STATUS", "INVALID_DISPLAY":
			RespondError(c, http.StatusBadRequest, svcErr.Code, svcErr.Message)
		case "CONFLICT":
			RespondError(c, http.StatusConflict, svcErr.Code, svcErr.Message)
		case "START_FAILED", "STOP_FAILED", "RECONNECT_FAILED", "SOURCE_NOT_CONFIGURED":
			RespondError(c, http.StatusBadRequest, svcErr.Code, svcErr.Message)
		case "NOT_FOUND":
			RespondError(c, http.StatusNotFound, svcErr.Code, svcErr.Message)
		default:
			RespondError(c, http.StatusInternalServerError, "INTERNAL_ERROR", svcErr.Message)
		}
		return
	}
	RespondError(c, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
}
