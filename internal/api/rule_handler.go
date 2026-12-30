package api

import (
	"errors"

	"github.com/DavidSche/raven-go/internal/store/model"

	"net/http"

	"github.com/gin-gonic/gin"
)

// CreateRule
// @Accept json
// @Produce json
// @Summary Create a Rule
// @Tags rules
// @Param body body model.RuleDef true "Rule definition"
// @Success 201 {object} object
// @Failure 400 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/rules [post]
func (h *Handler) CreateRule(c *gin.Context) {
	var req model.RuleDef
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}
	if err := validateRuleDef(req); err != nil {
		RespondError(c, http.StatusBadRequest, "INVALID_RULE", err.Error())
		return
	}
	if err := h.dataStore.SaveRule(c.Request.Context(), &req); err != nil {
		RespondError(c, http.StatusInternalServerError, "CREATE_FAILED", err.Error())
		return
	}
	RespondCreated(c, req)
}

// ListRules
// @Summary List Rules
// @Tags rules
// @Produce json
// @Success 200 {object} object
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/rules [get]
func (h *Handler) ListRules(c *gin.Context) {
	list, err := h.dataStore.ListRules(c.Request.Context())
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "LIST_FAILED", err.Error())
		return
	}
	if list == nil {
		list = []*model.RuleDef{}
	}
	RespondOK(c, gin.H{"items": list})
}

// GetRule
// @Summary Get Rule
// @Tags rules
// @Produce json
// @Param rid path string true "Rule ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/rules/{rid} [get]
func (h *Handler) GetRule(c *gin.Context) {
	ruleID := c.Param("rid")
	rule, err := h.dataStore.GetRule(c.Request.Context(), ruleID)
	if err != nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", err.Error())
		return
	}
	scenarioIDs, _ := h.dataStore.ListRuleScenarios(c.Request.Context(), ruleID)
	rule.ScenarioIDs = scenarioIDs
	RespondOK(c, rule)
}

// UpdateRule
// @Accept json
// @Produce json
// @Summary Update a Rule
// @Tags rules
// @Param rid path string true "Rule ID"
// @Param body body model.RuleDef true "Rule definition"
// @Success 200 {object} object
// @Failure 400 {object} APIError
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/rules/{rid} [put]
func (h *Handler) UpdateRule(c *gin.Context) {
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
	if err := h.dataStore.SaveRule(c.Request.Context(), &req); err != nil {
		RespondError(c, http.StatusInternalServerError, "UPDATE_FAILED", err.Error())
		return
	}
	RespondOK(c, gin.H{"message": "updated"})
}

// validateRuleDef 校验 RuleDef 的必要字段，防止全量 upsert 时前端漏字段导致静默清空。
// 注意：trigger、when、then 为值类型（非指针），JSON 缺失时 Go 反序列化为零值，
// 此处拦截零值写回 DB，避免数据损坏。
func validateRuleDef(r model.RuleDef) error {
	if r.ID == "" {
		return errors.New("id is required")
	}
	if r.Name == "" {
		return errors.New("name is required")
	}
	if r.Trigger.Event == "" {
		return errors.New("trigger.event is required")
	}
	if len(r.Then) == 0 {
		return errors.New("then (at least one action) is required")
	}
	return nil
}

// DeleteRule
// @Summary Delete a Rule
// @Tags rules
// @Produce json
// @Param rid path string true "Rule ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/rules/{rid} [delete]
func (h *Handler) DeleteRule(c *gin.Context) {
	ruleID := c.Param("rid")
	if err := h.dataStore.DeleteRule(c.Request.Context(), ruleID); err != nil {
		RespondError(c, http.StatusInternalServerError, "DELETE_FAILED", err.Error())
		return
	}
	RespondOK(c, gin.H{"message": "deleted"})
}

// AssociateRuleScenario
// @Summary Associate RuleScenario with scenario
// @Tags rules
// @Produce json
// @Param rid path string true "Rule ID"
// @Param sid path string true "Scenario ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/rules/{rid}/scenarios/{sid} [post]
func (h *Handler) AssociateRuleScenario(c *gin.Context) {
	ruleID := c.Param("rid")
	scenarioID := c.Param("sid")
	if err := h.dataStore.AssociateRuleWithScenario(c.Request.Context(), ruleID, scenarioID); err != nil {
		RespondError(c, http.StatusInternalServerError, "ASSOCIATE_FAILED", err.Error())
		return
	}
	RespondOK(c, gin.H{"message": "associated"})
}

// DissociateRuleScenario
// @Summary Dissociate RuleScenario from scenario
// @Tags rules
// @Produce json
// @Param rid path string true "Rule ID"
// @Param sid path string true "Scenario ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/rules/{rid}/scenarios/{sid} [delete]
func (h *Handler) DissociateRuleScenario(c *gin.Context) {
	ruleID := c.Param("rid")
	scenarioID := c.Param("sid")
	if err := h.dataStore.DissociateRuleFromScenario(c.Request.Context(), ruleID, scenarioID); err != nil {
		RespondError(c, http.StatusInternalServerError, "DISSOCIATE_FAILED", err.Error())
		return
	}
	RespondOK(c, gin.H{"message": "dissociated"})
}

// ListRuleScenarios
// @Summary List RuleScenarios
// @Tags rules
// @Produce json
// @Param rid path string true "Rule ID"
// @Success 200 {object} object
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/rules/{rid}/scenarios [get]
func (h *Handler) ListRuleScenarios(c *gin.Context) {
	ruleID := c.Param("rid")
	scenarioIDs, err := h.dataStore.ListRuleScenarios(c.Request.Context(), ruleID)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "LIST_FAILED", err.Error())
		return
	}
	if scenarioIDs == nil {
		scenarioIDs = []string{}
	}
	RespondOK(c, gin.H{"scenario_ids": scenarioIDs})
}
