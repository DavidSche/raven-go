package api

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/DavidSche/raven-go/pkg/events"

	"net/http"

	"github.com/gin-gonic/gin"
)

// GetStats 状态信息
// @Summary Get Stats
// @Tags system
// @Produce json
// @Success 200 {object} object
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/stats [get]
func (h *Handler) GetStats(c *gin.Context) {
	stats := h.channelManager.GetStats()

	if h.inferenceManager != nil {
		lm := h.inferenceManager.GetLoadMetrics()
		stats.AvgLatency = float64(lm.ProcessingLatency.Milliseconds())
		stats.QueueSize = lm.TotalBacklog
	}

	var totalInferenceFPS float64
	if h.scenarioMgr != nil {
		totalInferenceFPS = h.scenarioMgr.GetTotalInferenceFPS()
	}
	stats.InferenceFPS = totalInferenceFPS

	result := map[string]any{
		"channels":      stats.Channels,
		"total_fps":     stats.TotalFPS,
		"total_frames":  stats.TotalFrames,
		"total_drops":   stats.TotalDrops,
		"inference_fps": stats.InferenceFPS,
		"avg_latency":   stats.AvgLatency,
		"queue_size":    stats.QueueSize,
		"uptime":        stats.Uptime,
	}

	if h.scenarioMgr != nil {
		result["instance_count"] = h.scenarioMgr.GetRunningRuntimeCount()
		result["instance_channel_ids"] = h.scenarioMgr.GetRunningRuntimeChannelIDs()
	}

	if h.eventBus != nil {
		metrics := h.eventBus.Metrics()
		result["event_bus"] = map[string]any{
			"published_count": metrics.PublishedCount,
			"dropped_count":   metrics.DroppedCount,
		}
	}

	RespondOK(c, result)
}

// ListEvents
// @Summary List Events
// @Tags system
// @Produce json
// @Success 200 {object} object
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/events [get]
func (h *Handler) ListEvents(c *gin.Context) {
	limit := 50
	if l := c.Query("limit"); l != "" {
		if parsed, err := strconv.Atoi(l); err == nil && parsed > 0 && parsed <= 200 {
			limit = parsed
		}
	}

	scenarioID := c.Query("scenario_id")
	channelID := c.Query("channel_id")

	if h.eventBus == nil {
		RespondOK(c, gin.H{"items": []any{}})
		return
	}

	allEvents := h.eventBus.RecentEvents(limit)

	filtered := make([]*events.Event, 0, len(allEvents))
	for _, evt := range allEvents {
		if scenarioID != "" && evt.ScenarioID != scenarioID {
			continue
		}
		if channelID != "" && evt.ChannelID != channelID {
			continue
		}
		filtered = append(filtered, evt)
	}

	RespondOK(c, gin.H{"items": filtered})
}

// GetEventSnapshot
// @Summary Get EventSnapshot
// @Tags system
// @Produce json
// @Success 200 {file} binary "Snapshot image"
// @Failure 400 {object} APIError
// @Failure 403 {object} APIError
// @Failure 404 {object} APIError
// @Security BearerAuth
// @Router /api/v1/events/snapshots/filepath [get]
func (h *Handler) GetEventSnapshot(c *gin.Context) {
	filePath := c.Param("filepath")
	if filePath == "" {
		RespondError(c, http.StatusBadRequest, "INVALID_PATH", "snapshot path is required")
		return
	}

	filePath = strings.TrimPrefix(filePath, "/")
	if filePath == "" || strings.Contains(filePath, "..") {
		RespondError(c, http.StatusBadRequest, "INVALID_PATH", "invalid snapshot path")
		return
	}

	baseDir := filepath.Clean(filepath.Join(".", "data", "event_snapshots"))
	absPath := filepath.Clean(filepath.Join(baseDir, filePath))

	if !strings.HasPrefix(absPath+string(os.PathSeparator), baseDir+string(os.PathSeparator)) {
		RespondError(c, http.StatusForbidden, "FORBIDDEN", "access denied")
		return
	}

	if _, err := os.Stat(absPath); os.IsNotExist(err) {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "snapshot not found")
		return
	}

	c.Header("Cache-Control", "public, max-age=86400")
	c.File(absPath)
}

// GetLogs
// @Summary Get Logs
// @Tags system
// @Produce json
// @Success 200 {object} object
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/logs [get]
func (h *Handler) GetLogs(c *gin.Context) {
	tail := clampLogTail(c.DefaultQuery("tail", "200"))
	search := c.Query("search")
	level := c.Query("level")
	requestedDate := c.Query("date")

	view, err := resolveLogView(&h.config.Logging, requestedDate)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "LOGS_UNAVAILABLE", err.Error())
		return
	}

	if view.Source == "stdout" {
		RespondOK(c, gin.H{
			"lines":           []string{},
			"total":           0,
			"source":          view.Source,
			"selected_date":   view.SelectedDate,
			"available_dates": view.AvailableDates,
			"active_file":     view.ActiveFile,
			"has_more":        false,
			"warning":         view.Warning,
		})
		return
	}

	if view.ActiveFile == "" {
		RespondOK(c, gin.H{
			"lines":           []string{},
			"total":           0,
			"source":          view.Source,
			"selected_date":   view.SelectedDate,
			"available_dates": view.AvailableDates,
			"active_file":     view.ActiveFile,
			"has_more":        false,
			"warning":         view.Warning,
		})
		return
	}

	lines, total, hasMore, err := readAndFilterLogs(view.ActiveFile, search, level, tail)
	if err != nil {
		RespondOK(c, gin.H{
			"lines":           []string{fmt.Sprintf("failed to read log file: %v", err)},
			"total":           0,
			"source":          view.Source,
			"selected_date":   view.SelectedDate,
			"available_dates": view.AvailableDates,
			"active_file":     view.ActiveFile,
			"has_more":        false,
			"warning":         err.Error(),
		})
		return
	}

	RespondOK(c, gin.H{
		"lines":           lines,
		"total":           total,
		"source":          view.Source,
		"selected_date":   view.SelectedDate,
		"available_dates": view.AvailableDates,
		"active_file":     view.ActiveFile,
		"has_more":        hasMore,
		"warning":         view.Warning,
	})
}

// Health
// @Summary Health check
// @Tags system
// @Produce json
// @Success 200 {object} object
// @Router /health [get]
func (h *Handler) Health(c *gin.Context) {
	RespondOK(c, gin.H{
		"status":  "healthy",
		"version": "1.0.0",
	})
}

// Index
// @Summary Serve web interface
// @Tags system
// @Produce json
// @Success 200 {object} object
// @Router / [get]
func (h *Handler) Index(c *gin.Context) {
	RespondOK(c, gin.H{
		"name":    "raven-go",
		"version": "1.0.0",
		"message": "Intelligent Video Interaction Platform",
	})
}

// ServeIndex
// @Summary Serve web interface
// @Tags system
// @Success 200 {file} html "Web app"
// @Failure 404 {object} APIError
// @Router /app [get]
func (h *Handler) ServeIndex(c *gin.Context) {
	c.File("./web/index.html")
}
