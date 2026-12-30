// action_handler.go
package api

import (
	"errors"

	"github.com/DavidSche/raven-go/internal/store/model"

	"net/http"

	"github.com/gin-gonic/gin"
)

// CreateAction 添加动作
// @Summary Create an action
// @Tags actions
// @Accept json
// @Produce json
// @Param body body model.ActionDef true "Action definition (type, params)"
// @Success 201 {object} APIResponse{data=model.ActionDef} "Action created"
// @Failure 400 {object} APIResponse "BAD_REQUEST"
// @Failure 500 {object} APIResponse "CREATE_FAILED"
// @Security BearerAuth
// @Router /api/v1/actions [post]
func (h *Handler) CreateAction(c *gin.Context) {
	var req model.ActionDef
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}
	if err := validateActionDef(req); err != nil {
		RespondError(c, http.StatusBadRequest, "INVALID_ACTION", err.Error())
		return
	}
	if err := h.dataStore.SaveAction(c.Request.Context(), &req); err != nil {
		RespondError(c, http.StatusInternalServerError, "CREATE_FAILED", err.Error())
		return
	}
	RespondCreated(c, req)
}

// ListActions 获取动作列表
// @Summary List all actions
// @Tags actions
// @Produce json
// @Success 200 {object} APIResponse{data=map[string][]model.ActionDef} "Action list"
// @Security BearerAuth
// @Router /api/v1/actions [get]
func (h *Handler) ListActions(c *gin.Context) {
	list, err := h.dataStore.ListActions(c.Request.Context())
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "LIST_FAILED", err.Error())
		return
	}
	if list == nil {
		list = []*model.ActionDef{}
	}
	RespondOK(c, gin.H{"items": list})
}

// GetAction 获取动作详情
// @Summary Get an action by ID
// @Tags actions
// @Produce json
// @Param aid path string true "Action ID"
// @Success 200 {object} APIResponse{data=model.ActionDef} "Action details"
// @Failure 404 {object} APIResponse "NOT_FOUND"
// @Security BearerAuth
// @Router /api/v1/actions/{aid} [get]
func (h *Handler) GetAction(c *gin.Context) {
	actionID := c.Param("aid")
	action, err := h.dataStore.GetAction(c.Request.Context(), actionID)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	if action == nil {
		// store 对未知 ID 返回 (nil, nil)，缺此分支会对 nil 解引用 panic
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "action not found: "+actionID)
		return
	}
	scenarioIDs, _ := h.dataStore.ListActionScenarios(c.Request.Context(), actionID)
	action.ScenarioIDs = scenarioIDs
	RespondOK(c, action)
}

// UpdateAction 更新动作
// @Summary Update an action
// @Tags actions
// @Accept json
// @Produce json
// @Param aid path string true "Action ID"
// @Param body body model.ActionDef true "Updated action definition"
// @Success 200 {object} APIResponse "Action updated"
// @Failure 400 {object} APIResponse "BAD_REQUEST"
// @Security BearerAuth
// @Router /api/v1/actions/{aid} [put]
func (h *Handler) UpdateAction(c *gin.Context) {
	actionID := c.Param("aid")
	var req model.ActionDef
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}
	req.ID = actionID
	if err := validateActionDef(req); err != nil {
		RespondError(c, http.StatusBadRequest, "INVALID_ACTION", err.Error())
		return
	}
	if err := h.dataStore.SaveAction(c.Request.Context(), &req); err != nil {
		RespondError(c, http.StatusInternalServerError, "UPDATE_FAILED", err.Error())
		return
	}
	RespondOK(c, gin.H{"message": "updated"})
}

// validateActionDef 校验 ActionDef 的必要字段，防止全量 upsert 时前端漏字段导致静默清空。
func validateActionDef(a model.ActionDef) error {
	if a.ID == "" {
		return errors.New("id is required")
	}
	if a.Name == "" {
		return errors.New("name is required")
	}
	if a.Type == "" {
		return errors.New("type is required")
	}
	return nil
}

// DeleteAction 删除动作
// @Summary Delete an action
// @Tags actions
// @Produce json
// @Param aid path string true "Action ID"
// @Success 200 {object} APIResponse "Action deleted"
// @Failure 500 {object} APIResponse "DELETE_FAILED"
// @Security BearerAuth
// @Router /api/v1/actions/{aid} [delete]
func (h *Handler) DeleteAction(c *gin.Context) {
	actionID := c.Param("aid")
	if err := h.dataStore.DeleteAction(c.Request.Context(), actionID); err != nil {
		RespondError(c, http.StatusInternalServerError, "DELETE_FAILED", err.Error())
		return
	}
	RespondOK(c, gin.H{"message": "deleted"})
}

// AssociateActionScenario 将动作关联到场景
// @Summary Associate an action with a scenario
// @Tags actions
// @Produce json
// @Param aid path string true "Action ID"
// @Param sid path string true "Scenario ID"
// @Success 200 {object} APIResponse "Associated"
// @Failure 500 {object} APIResponse "ASSOCIATE_FAILED"
// @Security BearerAuth
// @Router /api/v1/actions/{aid}/scenarios/{sid} [post]
func (h *Handler) AssociateActionScenario(c *gin.Context) {
	actionID := c.Param("aid")
	scenarioID := c.Param("sid")
	if err := h.dataStore.AssociateActionWithScenario(c.Request.Context(), actionID, scenarioID); err != nil {
		RespondError(c, http.StatusInternalServerError, "ASSOCIATE_FAILED", err.Error())
		return
	}
	RespondOK(c, gin.H{"message": "associated"})
}

// DissociateActionScenario 将动作从场景解关联
// @Summary Dissociate an action from a scenario
// @Tags actions
// @Produce json
// @Param aid path string true "Action ID"
// @Param sid path string true "Scenario ID"
// @Success 200 {object} APIResponse "Dissociated"
// @Failure 500 {object} APIResponse "DISSOCIATE_FAILED"
// @Security BearerAuth
// @Router /api/v1/actions/{aid}/scenarios/{sid} [delete]
func (h *Handler) DissociateActionScenario(c *gin.Context) {
	actionID := c.Param("aid")
	scenarioID := c.Param("sid")
	if err := h.dataStore.DissociateActionFromScenario(c.Request.Context(), actionID, scenarioID); err != nil {
		RespondError(c, http.StatusInternalServerError, "DISSOCIATE_FAILED", err.Error())
		return
	}
	RespondOK(c, gin.H{"message": "dissociated"})
}

// ListActionScenarios 获取动作关联的场景列表
// @Summary List scenarios associated with an action
// @Tags actions
// @Produce json
// @Param aid path string true "Action ID"
// @Success 200 {object} APIResponse{data=map[string][]string} "Scenario ID list"
// @Security BearerAuth
// @Router /api/v1/actions/{aid}/scenarios [get]
func (h *Handler) ListActionScenarios(c *gin.Context) {
	actionID := c.Param("aid")
	scenarioIDs, err := h.dataStore.ListActionScenarios(c.Request.Context(), actionID)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "LIST_FAILED", err.Error())
		return
	}
	if scenarioIDs == nil {
		scenarioIDs = []string{}
	}
	RespondOK(c, gin.H{"scenario_ids": scenarioIDs})
}
