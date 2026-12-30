package api

import (
	"context"
	"fmt"
	"net/http"

	"github.com/DavidSche/raven-go/internal/store/model"

	"github.com/gin-gonic/gin"
)

type ConfigHandler struct {
	dataStore configStoreAdapter
}

type configStoreAdapter interface {
	SaveSystemConfig(ctx context.Context, c *model.SystemConfig) error
	GetSystemConfig(ctx context.Context, category, key string) (*model.SystemConfig, error)
	ListSystemConfigs(ctx context.Context, category string) ([]*model.SystemConfig, error)
	ListSystemConfigCategories(ctx context.Context) ([]string, error)
	DeleteSystemConfig(ctx context.Context, category, key string) error
	BatchSaveSystemConfigs(ctx context.Context, configs []*model.SystemConfig) error
}

func NewConfigHandler(dataStore configStoreAdapter) *ConfigHandler {
	return &ConfigHandler{dataStore: dataStore}
}

type SystemConfigPayload struct {
	ID          string `json:"id"`
	Category    string `json:"category"`
	Key         string `json:"key"`
	Value       string `json:"value"`
	ValueType   string `json:"value_type"`
	Description string `json:"description"`
	IsPublic    bool   `json:"is_public"`
	SortOrder   int    `json:"sort_order"`
}

type SaveConfigRequest struct {
	Configs []SaveConfigItem `json:"configs" binding:"required"`
}

type SaveConfigItem struct {
	Category    string `json:"category" binding:"required"`
	Key         string `json:"key" binding:"required"`
	Value       string `json:"value"`
	ValueType   string `json:"value_type"`
	Description string `json:"description"`
	IsPublic    bool   `json:"is_public"`
	SortOrder   int    `json:"sort_order"`
}

// ListCategories
// @Summary List Categories
// @Tags config
// @Produce json
// @Success 200 {object} object
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/configs/categories [get]
func (h *ConfigHandler) ListCategories(c *gin.Context) {
	categories, err := h.dataStore.ListSystemConfigCategories(c.Request.Context())
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	if categories == nil {
		categories = []string{}
	}
	RespondOK(c, gin.H{"categories": categories})
}

// ListConfigs
// @Summary List Configs
// @Tags config
// @Produce json
// @Success 200 {object} object
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/configs [get]
func (h *ConfigHandler) ListConfigs(c *gin.Context) {
	category := c.Query("category")

	configs, err := h.dataStore.ListSystemConfigs(c.Request.Context(), category)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}

	items := make([]SystemConfigPayload, 0, len(configs))
	for _, cfg := range configs {
		items = append(items, configToPayload(cfg))
	}

	RespondOK(c, gin.H{"items": items})
}

// SaveConfigs
// @Accept json
// @Produce json
// @Summary Save Configs
// @Tags config
// @Param body body SaveConfigRequest true "Config items"
// @Success 200 {object} object
// @Failure 400 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/configs [post]
func (h *ConfigHandler) SaveConfigs(c *gin.Context) {
	var req SaveConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	configs := make([]*model.SystemConfig, 0, len(req.Configs))
	for i, item := range req.Configs {
		valueType := item.ValueType
		if valueType == "" {
			valueType = "string"
		}
		id := fmt.Sprintf("%s_%s", item.Category, item.Key)
		configs = append(configs, &model.SystemConfig{
			ID:          id,
			Category:    item.Category,
			Key:         item.Key,
			Value:       item.Value,
			ValueType:   valueType,
			Description: item.Description,
			IsPublic:    item.IsPublic,
			SortOrder:   item.SortOrder,
		})
		_ = i
	}

	if err := h.dataStore.BatchSaveSystemConfigs(c.Request.Context(), configs); err != nil {
		RespondError(c, http.StatusInternalServerError, "SAVE_FAILED", err.Error())
		return
	}

	RespondOK(c, gin.H{"message": "saved", "count": len(configs)})
}

// DeleteConfig
// @Produce json
// @Summary Delete a Config
// @Tags config
// @Param category path string true "category"
// @Param key path string true "key"
// @Success 200 {object} APIResponse
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/configs/{category}/{key} [delete]
func (h *ConfigHandler) DeleteConfig(c *gin.Context) {
	category := c.Param("category")
	key := c.Param("key")

	if err := h.dataStore.DeleteSystemConfig(c.Request.Context(), category, key); err != nil {
		RespondError(c, http.StatusInternalServerError, "DELETE_FAILED", err.Error())
		return
	}

	RespondOK(c, gin.H{"message": "deleted"})
}

func configToPayload(c *model.SystemConfig) SystemConfigPayload {
	return SystemConfigPayload{
		ID:          c.ID,
		Category:    c.Category,
		Key:         c.Key,
		Value:       c.Value,
		ValueType:   c.ValueType,
		Description: c.Description,
		IsPublic:    c.IsPublic,
		SortOrder:   c.SortOrder,
	}
}
