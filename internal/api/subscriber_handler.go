package api

import (
	"fmt"
	"time"

	"github.com/DavidSche/raven-go/internal/store/model"
	"github.com/DavidSche/raven-go/pkg/events"

	"net/http"

	"github.com/gin-gonic/gin"
)

// ListSubscribers
// @Summary List Subscribers
// @Tags subscribers
// @Produce json
// @Success 200 {object} object
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/subscribers [get]
func (h *Handler) ListSubscribers(c *gin.Context) {
	subs, err := h.dataStore.ListSubscribers(c.Request.Context())
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "LIST_FAILED", err.Error())
		return
	}
	if subs == nil {
		subs = []*model.SubscriberConfig{}
	}
	sanitized := sanitizeSubscribers(subs)
	RespondOK(c, gin.H{"items": sanitized, "subscribers": sanitized})
}

// GetSubscriber
// @Summary Get Subscriber
// @Tags subscribers
// @Produce json
// @Param id path string true "Subscriber ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/subscribers/{id} [get]
func (h *Handler) GetSubscriber(c *gin.Context) {
	id := c.Param("id")
	sub, err := h.dataStore.GetSubscriber(c.Request.Context(), id)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "GET_FAILED", err.Error())
		return
	}
	if sub == nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "subscriber not found")
		return
	}
	RespondOK(c, sanitizeSubscriber(sub))
}

// CreateSubscriber
// @Accept json
// @Produce json
// @Summary Create a Subscriber
// @Tags subscribers
// @Param body body CreateSubscriberRequest true "Subscriber config"
// @Success 200 {object} object
// @Failure 400 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/subscribers [post]
func (h *Handler) CreateSubscriber(c *gin.Context) {
	var req CreateSubscriberRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}

	if _, ok := events.GlobalSubscriberRegistry().Get(req.Type); !ok {
		RespondError(c, http.StatusBadRequest, "INVALID_TYPE", fmt.Sprintf("unknown subscriber type: %s", req.Type))
		return
	}
	if err := events.GlobalSubscriberRegistry().ValidateSubscriberConfig(req.Type, req.Config); err != nil {
		RespondError(c, http.StatusBadRequest, "INVALID_CONFIG", err.Error())
		return
	}

	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	if req.Config == nil {
		req.Config = map[string]any{}
	}
	if req.EventTypes == nil {
		req.EventTypes = []string{}
	}
	if req.Channels == nil {
		req.Channels = []string{}
	}

	sub := &model.SubscriberConfig{
		ID:         req.ID,
		Name:       req.Name,
		Type:       req.Type,
		Enabled:    enabled,
		Config:     req.Config,
		EventTypes: req.EventTypes,
		Channels:   req.Channels,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}

	if err := h.dataStore.CreateSubscriber(c.Request.Context(), sub); err != nil {
		RespondError(c, http.StatusInternalServerError, "CREATE_FAILED", err.Error())
		return
	}

	if sub.Enabled {
		h.activateSubscriber(sub)
	}

	RespondOK(c, sanitizeSubscriber(sub))
}

// UpdateSubscriber
// @Accept json
// @Produce json
// @Summary Update a Subscriber
// @Tags subscribers
// @Param id path string true "Subscriber ID"
// @Param body body CreateSubscriberRequest true "Subscriber update fields"
// @Success 200 {object} object
// @Failure 400 {object} APIError
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/subscribers/{id} [put]
func (h *Handler) UpdateSubscriber(c *gin.Context) {
	id := c.Param("id")
	existing, err := h.dataStore.GetSubscriber(c.Request.Context(), id)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "GET_FAILED", err.Error())
		return
	}
	if existing == nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "subscriber not found")
		return
	}

	var req CreateSubscriberRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}

	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	if req.Config == nil {
		req.Config = map[string]any{}
	}
	if req.EventTypes == nil {
		req.EventTypes = []string{}
	}
	if req.Channels == nil {
		req.Channels = []string{}
	}
	preserveSubscriberSensitiveValues(existing.Type, existing.Config, req.Type, req.Config)
	if err := events.GlobalSubscriberRegistry().ValidateSubscriberConfig(req.Type, req.Config); err != nil {
		RespondError(c, http.StatusBadRequest, "INVALID_CONFIG", err.Error())
		return
	}

	h.deactivateSubscriber(existing)

	existing.Name = req.Name
	existing.Type = req.Type
	existing.Enabled = enabled
	existing.Config = req.Config
	existing.EventTypes = req.EventTypes
	existing.Channels = req.Channels
	existing.UpdatedAt = time.Now()

	if err := h.dataStore.UpdateSubscriber(c.Request.Context(), existing); err != nil {
		RespondError(c, http.StatusInternalServerError, "UPDATE_FAILED", err.Error())
		return
	}

	if existing.Enabled {
		h.activateSubscriber(existing)
	}

	RespondOK(c, sanitizeSubscriber(existing))
}

// DeleteSubscriber
// @Summary Delete a Subscriber
// @Tags subscribers
// @Produce json
// @Param id path string true "Subscriber ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/subscribers/{id} [delete]
func (h *Handler) DeleteSubscriber(c *gin.Context) {
	id := c.Param("id")
	existing, err := h.dataStore.GetSubscriber(c.Request.Context(), id)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "GET_FAILED", err.Error())
		return
	}
	if existing == nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "subscriber not found")
		return
	}

	h.deactivateSubscriber(existing)

	if err := h.dataStore.DeleteSubscriber(c.Request.Context(), id); err != nil {
		RespondError(c, http.StatusInternalServerError, "DELETE_FAILED", err.Error())
		return
	}
	RespondOK(c, gin.H{"message": "deleted"})
}

// GetSubscriberTypes
// @Summary Get SubscriberTypes
// @Tags subscribers
// @Produce json
// @Success 200 {object} object
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/subscriber-types [get]
func (h *Handler) GetSubscriberTypes(c *gin.Context) {
	types := events.GlobalSubscriberRegistry().List()
	RespondOK(c, gin.H{"types": types, "subscriber_types": types})
}
