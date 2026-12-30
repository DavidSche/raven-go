package api

import (
	"net/http"

	"github.com/DavidSche/raven-go/internal/scenario"
	"github.com/DavidSche/raven-go/internal/store/model"

	"github.com/gin-gonic/gin"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/pkg/logger"
)

type ScenarioHandler struct {
	mgr *scenario.Manager
	cfg *config.Config
}

// NewScenarioHandlerWithManager 使用外部传入的 scenario.Manager 构造 ScenarioHandler。
// 避免 ScenarioHandler 内部重复创建 Manager，确保全部组件共享同一个实例。
func NewScenarioHandlerWithManager(mgr *scenario.Manager, cfg *config.Config) *ScenarioHandler {
	return &ScenarioHandler{mgr: mgr, cfg: cfg}
}

func (h *ScenarioHandler) Manager() *scenario.Manager {
	return h.mgr
}

// CreateScenario 创建场景
// @Accept json
// @Produce json
// @Summary Create a Scenario
// @Tags scenario
// @Param body body model.Scenario true "Scenario config"
// @Success 201 {object} object
// @Failure 400 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scenarios [post]
func (h *ScenarioHandler) CreateScenario(c *gin.Context) {
	var req model.Scenario
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}
	if err := h.mgr.CreateScenario(c.Request.Context(), &req); err != nil {
		RespondError(c, http.StatusInternalServerError, "CREATE_FAILED", err.Error())
		return
	}
	RespondCreated(c, req)
}

// ListScenarios 场景列表
// @Summary List Scenarios
// @Tags scenario
// @Produce json
// @Success 200 {object} object
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scenarios [get]
func (h *ScenarioHandler) ListScenarios(c *gin.Context) {
	list, err := h.mgr.ListScenarios(c.Request.Context())
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "LIST_FAILED", err.Error())
		return
	}
	if list == nil {
		list = []*model.Scenario{}
	}
	RespondOK(c, gin.H{"items": list})
}

// GetScenario
// @Produce json
// @Summary Get Scenario
// @Tags scenario
// @Param id path string true "Scenario ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scenarios/{id} [get]
func (h *ScenarioHandler) GetScenario(c *gin.Context) {
	id := c.Param("id")
	sc, err := h.mgr.GetScenario(c.Request.Context(), id)
	if err != nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", err.Error())
		return
	}
	RespondOK(c, sc)
}

// UpdateScenario 更新场景
// @Accept json
// @Produce json
// @Summary Update a Scenario
// @Tags scenario
// @Param id path string true "Scenario ID"
// @Param body body model.Scenario true "Scenario update fields"
// @Success 200 {object} object
// @Failure 400 {object} APIError
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scenarios/{id} [put]
func (h *ScenarioHandler) UpdateScenario(c *gin.Context) {
	id := c.Param("id")
	var req model.Scenario
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}
	req.ID = id

	existing, err := h.mgr.GetScenario(c.Request.Context(), id)
	if err != nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", err.Error())
		return
	}

	if req.Name != "" {
		existing.Name = req.Name
	}
	if req.Description != "" {
		existing.Description = req.Description
	}
	if req.ChannelBindings != nil {
		existing.ChannelBindings = req.ChannelBindings
	}
	if req.ChannelRefs != nil {
		existing.ChannelRefs = req.ChannelRefs
	}
	if req.DefaultPipeline != nil {
		existing.DefaultPipeline = req.DefaultPipeline
	}
	if req.Pipeline != nil {
		existing.Pipeline = req.Pipeline
	}
	if req.Tags != nil {
		existing.Tags = req.Tags
	}
	if req.SpatialAssets != nil {
		existing.SpatialAssets = req.SpatialAssets
	}
	if req.Rules != nil {
		existing.Rules = req.Rules
	}
	if req.Actions != nil {
		existing.Actions = req.Actions
	}

	if err := h.mgr.UpdateScenario(c.Request.Context(), existing); err != nil {
		RespondError(c, http.StatusInternalServerError, "UPDATE_FAILED", err.Error())
		return
	}
	RespondOK(c, gin.H{"message": "updated"})
}

// DeleteScenario 删除场景
// @Produce json
// @Summary Delete a Scenario
// @Tags scenario
// @Param id path string true "Scenario ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scenarios/{id} [delete]
func (h *ScenarioHandler) DeleteScenario(c *gin.Context) {
	id := c.Param("id")
	// 不存在资源按 404 而非 500（对齐本文件 GET/Update 既有映射；swagger 已声明
	// @Failure 404）。幂等删除是清理脚本/重试客户端的常规路径，删除不存在资源
	// 不应伪装成服务器内部错误。
	if _, err := h.mgr.GetScenario(c.Request.Context(), id); err != nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", err.Error())
		return
	}
	if err := h.mgr.DeleteScenario(c.Request.Context(), id); err != nil {
		RespondError(c, http.StatusInternalServerError, "DELETE_FAILED", err.Error())
		return
	}
	RespondOK(c, gin.H{"message": "deleted"})
}

// DeployScenario 部署场景
// @Produce json
// @Summary Deploy scenario
// @Tags scenario
// @Param id path string true "Scenario ID"
// @Success 200 {object} object
// @Failure 400 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scenarios/{id}/deploy [post]
func (h *ScenarioHandler) DeployScenario(c *gin.Context) {
	id := c.Param("id")

	if err := h.mgr.DeployScenario(c.Request.Context(), id); err != nil {
		RespondError(c, http.StatusBadRequest, "DEPLOY_FAILED", err.Error())
		return
	}
	RespondOK(c, gin.H{"message": "deployed", "id": id})
}

// StopScenario 停止场景
// @Summary Stop Scenario
// @Tags scenario
// @Produce json
// @Param id path string true "Scenario ID"
// @Success 200 {object} object
// @Failure 400 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scenarios/{id}/stop [post]
func (h *ScenarioHandler) StopScenario(c *gin.Context) {
	id := c.Param("id")

	if err := h.mgr.StopScenario(c.Request.Context(), id); err != nil {
		RespondError(c, http.StatusBadRequest, "STOP_FAILED", err.Error())
		return
	}
	RespondOK(c, gin.H{"message": "stopped", "id": id})
}

// GetScenarioStatus 获取场景状态
// @Produce json
// @Summary Get ScenarioStatus
// @Tags scenario
// @Param id path string true "Scenario ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scenarios/{id}/status [get]
func (h *ScenarioHandler) GetScenarioStatus(c *gin.Context) {
	id := c.Param("id")
	status, err := h.mgr.GetScenarioStatus(c.Request.Context(), id)
	if err != nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", err.Error())
		return
	}
	RespondOK(c, status)
}

// CreateSpatialAsset 创建空间资源
// @Accept json
// @Produce json
// @Summary Create a SpatialAsset
// @Tags scenario
// @Param id path string true "Scenario ID"
// @Param body body model.SpatialAsset true "Spatial asset"
// @Success 201 {object} object
// @Failure 400 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scenarios/{id}/spatial-assets [post]
func (h *ScenarioHandler) CreateSpatialAsset(c *gin.Context) {
	scenarioID := c.Param("id")
	var req model.SpatialAsset
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}
	if err := h.mgr.GetStore().CreateSpatialAsset(c.Request.Context(), scenarioID, &req); err != nil {
		RespondError(c, http.StatusInternalServerError, "CREATE_FAILED", err.Error())
		return
	}
	if err := h.mgr.ReloadSpatialAssets(c.Request.Context(), scenarioID); err != nil {
		logger.Warnw("failed to reload spatial assets after create", "scenarioID", scenarioID, "error", err)
	}
	RespondCreated(c, req)
}

// ListSpatialAssets 空间资源列表
// @Summary List SpatialAssets
// @Tags scenario
// @Produce json
// @Param id path string true "Scenario ID"
// @Success 200 {object} object
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scenarios/{id}/spatial-assets [get]
func (h *ScenarioHandler) ListSpatialAssets(c *gin.Context) {
	scenarioID := c.Param("id")
	list, err := h.mgr.GetStore().ListSpatialAssets(c.Request.Context(), scenarioID)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "LIST_FAILED", err.Error())
		return
	}
	if list == nil {
		list = []*model.SpatialAsset{}
	}
	RespondOK(c, gin.H{"items": list})
}

// UpdateSpatialAsset  更新空间资源
// @Accept json
// @Produce json
// @Summary Update a SpatialAsset
// @Tags scenario
// @Param id path string true "Scenario ID"
// @Param aid path string true "Asset ID"
// @Param body body model.SpatialAsset true "Spatial asset"
// @Success 200 {object} object
// @Failure 400 {object} APIError
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scenarios/{id}/spatial-assets/{aid} [put]
func (h *ScenarioHandler) UpdateSpatialAsset(c *gin.Context) {
	scenarioID := c.Param("id")
	assetID := c.Param("aid")
	var req model.SpatialAsset
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}
	req.ID = assetID
	if err := h.mgr.GetStore().UpdateSpatialAsset(c.Request.Context(), scenarioID, &req); err != nil {
		RespondError(c, http.StatusInternalServerError, "UPDATE_FAILED", err.Error())
		return
	}
	if err := h.mgr.ReloadSpatialAssets(c.Request.Context(), scenarioID); err != nil {
		logger.Warnw("failed to reload spatial assets after update", "scenarioID", scenarioID, "error", err)
	}
	RespondOK(c, gin.H{"message": "updated"})
}

// DeleteSpatialAsset 删除空间资源
// @Summary Delete a SpatialAsset
// @Tags scenario
// @Produce json
// @Param id path string true "Scenario ID"
// @Param aid path string true "Asset ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scenarios/{id}/spatial-assets/{aid} [delete]
func (h *ScenarioHandler) DeleteSpatialAsset(c *gin.Context) {
	scenarioID := c.Param("id")
	assetID := c.Param("aid")
	if err := h.mgr.GetStore().DeleteSpatialAsset(c.Request.Context(), scenarioID, assetID); err != nil {
		RespondError(c, http.StatusInternalServerError, "DELETE_FAILED", err.Error())
		return
	}
	if err := h.mgr.ReloadSpatialAssets(c.Request.Context(), scenarioID); err != nil {
		logger.Warnw("failed to reload spatial assets after delete", "scenarioID", scenarioID, "error", err)
	}
	RespondOK(c, gin.H{"message": "deleted"})
}

// CreateRule 创建规则
// @Accept json
// @Produce json
// @Summary Create a Rule
// @Tags scenario
// @Param id path string true "Scenario ID"
// @Param body body model.RuleDef true "Rule definition"
// @Success 201 {object} object
// @Failure 400 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scenarios/{id}/rules [post]
func (h *ScenarioHandler) CreateRule(c *gin.Context) {
	scenarioID := c.Param("id")
	var req model.RuleDef
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}
	if err := validateRuleDef(req); err != nil {
		RespondError(c, http.StatusBadRequest, "INVALID_RULE", err.Error())
		return
	}
	if err := h.mgr.GetStore().SaveRule(c.Request.Context(), &req); err != nil {
		RespondError(c, http.StatusInternalServerError, "CREATE_FAILED", err.Error())
		return
	}
	if err := h.mgr.GetStore().AssociateRuleWithScenario(c.Request.Context(), req.ID, scenarioID); err != nil {
		logger.Warnw("failed to associate rule with scenario", "ruleID", req.ID, "scenarioID", scenarioID, "error", err)
	}
	RespondCreated(c, req)
}

// ListRules 规则列表
// @Summary List Rules
// @Tags scenario
// @Produce json
// @Param id path string true "Scenario ID"
// @Success 200 {object} object
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scenarios/{id}/rules [get]
func (h *ScenarioHandler) ListRules(c *gin.Context) {
	scenarioID := c.Param("id")
	list, err := h.mgr.GetStore().ListRulesByScenario(c.Request.Context(), scenarioID)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "LIST_FAILED", err.Error())
		return
	}
	if list == nil {
		list = []*model.RuleDef{}
	}
	RespondOK(c, gin.H{"items": list})
}

// UpdateRule 更新规则
// @Accept json
// @Produce json
// @Summary Update a Rule
// @Tags scenario
// @Param id path string true "Scenario ID"
// @Param rid path string true "Rule ID"
// @Param body body model.RuleDef true "Rule definition"
// @Success 200 {object} object
// @Failure 400 {object} APIError
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scenarios/{id}/rules/{rid} [put]
func (h *ScenarioHandler) UpdateRule(c *gin.Context) {
	var req model.RuleDef
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}
	req.ID = c.Param("rid")
	if err := validateRuleDef(req); err != nil {
		RespondError(c, http.StatusBadRequest, "INVALID_RULE", err.Error())
		return
	}
	if err := h.mgr.GetStore().SaveRule(c.Request.Context(), &req); err != nil {
		RespondError(c, http.StatusInternalServerError, "UPDATE_FAILED", err.Error())
		return
	}
	RespondOK(c, gin.H{"message": "updated"})
}

// DeleteRule 删除规则
// @Summary Delete a Rule
// @Tags scenario
// @Produce json
// @Param id path string true "Scenario ID"
// @Param rid path string true "Rule ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scenarios/{id}/rules/{rid} [delete]
func (h *ScenarioHandler) DeleteRule(c *gin.Context) {
	scenarioID := c.Param("id")
	ruleID := c.Param("rid")
	store := h.mgr.GetStore()
	if err := store.DissociateRuleFromScenario(c.Request.Context(), ruleID, scenarioID); err != nil {
		logger.Warnw("failed to dissociate rule from scenario", "ruleID", ruleID, "scenarioID", scenarioID, "error", err)
	}
	// GC：若该 Rule 已无任何 scenario 引用，物理删除避免孤儿
	remaining, _ := store.ListRuleScenarios(c.Request.Context(), ruleID)
	if len(remaining) == 0 {
		if err := store.DeleteRule(c.Request.Context(), ruleID); err != nil {
			logger.Warnw("failed to GC orphan rule", "ruleID", ruleID, "error", err)
		} else {
			logger.Infow("orphan rule GC'd", "ruleID", ruleID)
		}
	}
	RespondOK(c, gin.H{"message": "dissociated"})
}

// CreateAction 创建动作
// @Accept json
// @Produce json
// @Summary Create a Action
// @Tags scenario
// @Param id path string true "Scenario ID"
// @Param body body model.ActionDef true "Action definition"
// @Success 201 {object} object
// @Failure 400 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scenarios/{id}/actions [post]
func (h *ScenarioHandler) CreateAction(c *gin.Context) {
	scenarioID := c.Param("id")
	var req model.ActionDef
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}
	if err := validateActionDef(req); err != nil {
		RespondError(c, http.StatusBadRequest, "INVALID_ACTION", err.Error())
		return
	}
	if err := h.mgr.GetStore().SaveAction(c.Request.Context(), &req); err != nil {
		RespondError(c, http.StatusInternalServerError, "CREATE_FAILED", err.Error())
		return
	}
	if err := h.mgr.GetStore().AssociateActionWithScenario(c.Request.Context(), req.ID, scenarioID); err != nil {
		logger.Warnw("failed to associate action with scenario", "actionID", req.ID, "scenarioID", scenarioID, "error", err)
	}
	RespondCreated(c, req)
}

// ListActions 动作列表
// @Summary List Actions
// @Tags scenario
// @Produce json
// @Param id path string true "Scenario ID"
// @Success 200 {object} object
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scenarios/{id}/actions [get]
func (h *ScenarioHandler) ListActions(c *gin.Context) {
	scenarioID := c.Param("id")
	list, err := h.mgr.GetStore().ListActionsByScenario(c.Request.Context(), scenarioID)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "LIST_FAILED", err.Error())
		return
	}
	if list == nil {
		list = []*model.ActionDef{}
	}
	RespondOK(c, gin.H{"items": list})
}

// UpdateAction 更新动作
// @Accept json
// @Produce json
// @Summary Update a Action
// @Tags scenario
// @Param id path string true "Scenario ID"
// @Param aid path string true "Action ID"
// @Param body body model.ActionDef true "Action definition"
// @Success 200 {object} object
// @Failure 400 {object} APIError
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scenarios/{id}/actions/{aid} [put]
func (h *ScenarioHandler) UpdateAction(c *gin.Context) {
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
	if err := h.mgr.GetStore().SaveAction(c.Request.Context(), &req); err != nil {
		RespondError(c, http.StatusInternalServerError, "UPDATE_FAILED", err.Error())
		return
	}
	RespondOK(c, gin.H{"message": "updated"})
}

// DeleteAction 删除动作
// @Summary Delete a Action
// @Tags scenario
// @Produce json
// @Param id path string true "Scenario ID"
// @Param aid path string true "Action ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scenarios/{id}/actions/{aid} [delete]
func (h *ScenarioHandler) DeleteAction(c *gin.Context) {
	scenarioID := c.Param("id")
	actionID := c.Param("aid")
	store := h.mgr.GetStore()
	if err := store.DissociateActionFromScenario(c.Request.Context(), actionID, scenarioID); err != nil {
		logger.Warnw("failed to dissociate action from scenario", "actionID", actionID, "scenarioID", scenarioID, "error", err)
	}
	// GC：若该 Action 已无任何 scenario 引用，物理删除避免孤儿
	remaining, _ := store.ListActionScenarios(c.Request.Context(), actionID)
	if len(remaining) == 0 {
		if err := store.DeleteAction(c.Request.Context(), actionID); err != nil {
			logger.Warnw("failed to GC orphan action", "actionID", actionID, "error", err)
		} else {
			logger.Infow("orphan action GC'd", "actionID", actionID)
		}
	}
	RespondOK(c, gin.H{"message": "dissociated"})
}

// QuickAddROI 快速添加ROI
// @Accept json
// @Produce json
// @Summary Quick add ROI
// @Tags scenario
// @Param channelId path string true "Channel ID"
// @Param body body scenario.QuickROIDef true "Quick ROI definition"
// @Success 200 {object} object
// @Failure 400 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scenarios/quick-roi/{channelId} [post]
func (h *ScenarioHandler) QuickAddROI(c *gin.Context) {
	channelID := c.Param("channelId")
	var req scenario.QuickROIDef
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}
	sc, err := h.mgr.AddQuickROI(c.Request.Context(), channelID, req)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "QUICK_ADD_FAILED", err.Error())
		return
	}
	RespondOK(c, gin.H{
		"scenario":    sc,
		"scenario_id": sc.ID,
		"roi_id":      req.ID,
		"rule_id":     "rule_" + req.ID,
	})
}

// QuickRemoveROI 删除ROI
// @Summary Quick remove ROI
// @Tags scenario
// @Produce json
// @Param channelId path string true "Channel ID"
// @Param roiId path string true "ROI ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scenarios/quick-roi/{channelId}/{roiId} [delete]
func (h *ScenarioHandler) QuickRemoveROI(c *gin.Context) {
	channelID := c.Param("channelId")
	roiID := c.Param("roiId")
	sc, err := h.mgr.RemoveQuickROI(c.Request.Context(), channelID, roiID)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "QUICK_REMOVE_FAILED", err.Error())
		return
	}
	RespondOK(c, gin.H{
		"scenario":    sc,
		"scenario_id": sc.ID,
		"roi_id":      roiID,
	})
}

// EnsureBuiltinScenario 内置场景检查
// @Summary Ensure builtin scenario exists
// @Tags scenario
// @Produce json
// @Param channelId path string true "Channel ID"
// @Success 200 {object} object
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scenarios/quick-roi/{channelId}/ensure [get]
func (h *ScenarioHandler) EnsureBuiltinScenario(c *gin.Context) {
	channelID := c.Param("channelId")
	sc, err := h.mgr.EnsureBuiltinScenario(c.Request.Context(), channelID)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "ENSURE_FAILED", err.Error())
		return
	}
	RespondOK(c, sc)
}

// ListProfiles pipline profile 列表
// @Summary List Profiles
// @Tags scenario
// @Produce json
// @Success 200 {object} object
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scenarios/profiles [get]
func (h *ScenarioHandler) ListProfiles(c *gin.Context) {
	s := h.mgr.GetStore()
	if s == nil {
		RespondOK(c, gin.H{"profiles": []any{}})
		return
	}
	dbProfiles, err := s.ListProfiles(c.Request.Context())
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	profiles := make([]map[string]any, 0, len(dbProfiles))
	for _, p := range dbProfiles {
		item := map[string]any{
			"name":        p.Name,
			"description": p.Description,
			"model_key":   p.ModelKey,
			"target_fps":  p.TargetFPS,
			"graph":       p.Graph,
		}
		if p.Pipeline != nil {
			item["pipeline"] = p.Pipeline
			item["stage_count"] = len(p.Pipeline.Stages)
		}
		if len(p.DSLRules) > 0 {
			item["dsl_rules"] = p.DSLRules
			item["rule_count"] = len(p.DSLRules)
		}
		profiles = append(profiles, item)
	}
	RespondOK(c, gin.H{"profiles": profiles})
}

// ListModels 模型列表
// @Summary List Models
// @Tags scenario
// @Produce json
// @Success 200 {object} object
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scenarios/models [get]
func (h *ScenarioHandler) ListModels(c *gin.Context) {
	s := h.mgr.GetStore()
	if s == nil {
		RespondOK(c, gin.H{"models": []any{}})
		return
	}
	dbModels, err := s.ListModels(c.Request.Context())
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	models := make([]map[string]any, 0, len(dbModels))
	for _, m := range dbModels {
		item := map[string]any{
			"id":             m.ID,
			"type":           m.Type,
			"model_path":     m.ModelPath,
			"num_threads":    m.NumThreads,
			"conf_threshold": m.ConfThreshold,
			"iou_threshold":  m.IOUThreshold,
			"input_size":     m.InputSize,
			"num_classes":    m.NumClasses,
			"half":           m.Half,
			"int8":           m.Int8,
			"segmentation":   m.Segmentation,
			"task":           m.Task,
			"description":    m.Description,
		}
		models = append(models, item)
	}
	//默认模型
	defaultModel := "default"
	if h.cfg != nil && h.cfg.AI.DefaultModel != "" {
		defaultModel = h.cfg.AI.DefaultModel
	}
	RespondOK(c, gin.H{"models": models, "default_model": defaultModel})
}
