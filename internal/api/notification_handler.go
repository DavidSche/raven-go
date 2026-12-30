package api

import (
	"net/http"
	"strconv"

	"github.com/DavidSche/raven-go/internal/store/model"

	"github.com/gin-gonic/gin"

	"github.com/DavidSche/raven-go/internal/store"
)

// NotificationHandler 通知 API 处理器
type NotificationHandler struct {
	dataStore store.Store
}

// NewNotificationHandler 创建通知处理器
func NewNotificationHandler(dataStore store.Store) *NotificationHandler {
	return &NotificationHandler{dataStore: dataStore}
}

// ListNotifications 查询通知列表
// @Description Get paginated list of system notifications
// @Summary List Notifications
// @Tags notification
// @Produce json
// @Success 200 {object} object
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/notifications [get]
func (h *NotificationHandler) ListNotifications(c *gin.Context) {
	opts := model.NotificationListOpts{
		Severity:   c.Query("severity"),
		Type:       c.Query("type"),
		Source:     c.Query("source"),
		ChannelID:  c.Query("channel_id"),
		UnreadOnly: c.Query("unread_only") == "true",
	}

	if limitStr := c.Query("limit"); limitStr != "" {
		if v, err := strconv.Atoi(limitStr); err == nil && v > 0 && v <= 500 {
			opts.Limit = v
		}
	}
	if offsetStr := c.Query("offset"); offsetStr != "" {
		if v, err := strconv.Atoi(offsetStr); err == nil && v >= 0 {
			opts.Offset = v
		}
	}

	items, total, err := h.dataStore.ListNotifications(c.Request.Context(), opts)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to list notifications")
		return
	}

	RespondOK(c, gin.H{
		"items": items,
		"total": total,
	})
}

// GetNotification 获取单条通知
// @Description Get a single notification by ID
// @Summary Get Notification
// @Tags notification
// @Produce json
// @Param id path string true "Notification ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/notifications/{id} [get]
func (h *NotificationHandler) GetNotification(c *gin.Context) {
	id := c.Param("id")
	n, err := h.dataStore.GetNotification(c.Request.Context(), id)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to get notification")
		return
	}
	if n == nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "notification not found")
		return
	}
	RespondOK(c, n)
}

// AcknowledgeNotification 确认通知
// @Description Mark a notification as acknowledged
// @Summary Acknowledge Notification
// @Tags notification
// @Produce json
// @Param id path string true "Notification ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/notifications/{id}/acknowledge [put]
func (h *NotificationHandler) AcknowledgeNotification(c *gin.Context) {
	id := c.Param("id")
	if err := h.dataStore.AcknowledgeNotification(c.Request.Context(), id); err != nil {
		RespondError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to acknowledge notification")
		return
	}
	RespondOK(c, gin.H{"acknowledged": true})
}

// AcknowledgeAllNotifications 全部确认
// @Description Mark all unread notifications as acknowledged
// @Summary Acknowledge All Notifications
// @Tags notification
// @Produce json
// @Success 200 {object} object
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/notifications/acknowledge-all [put]
func (h *NotificationHandler) AcknowledgeAllNotifications(c *gin.Context) {
	if err := h.dataStore.AcknowledgeAllNotifications(c.Request.Context()); err != nil {
		RespondError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to acknowledge all notifications")
		return
	}
	RespondOK(c, gin.H{"acknowledged": true})
}

// DeleteNotification 删除通知
// @Description Delete a notification by ID
// @Summary Delete a Notification
// @Tags notification
// @Produce json
// @Param id path string true "Notification ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/notifications/{id} [delete]
func (h *NotificationHandler) DeleteNotification(c *gin.Context) {
	id := c.Param("id")
	if err := h.dataStore.DeleteNotification(c.Request.Context(), id); err != nil {
		RespondError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to delete notification")
		return
	}
	RespondOK(c, gin.H{"deleted": true})
}

// GetUnreadCount 获取未读数量
// @Description Get the count of unread notifications
// @Summary Get UnreadCount
// @Tags notification
// @Produce json
// @Success 200 {object} object
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/notifications/unread-count [get]
func (h *NotificationHandler) GetUnreadCount(c *gin.Context) {
	count, err := h.dataStore.GetUnreadNotificationCount(c.Request.Context())
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to get unread count")
		return
	}
	RespondOK(c, gin.H{"count": count})
}
