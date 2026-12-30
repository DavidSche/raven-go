package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/DavidSche/raven-go/internal/scenario"
	"github.com/DavidSche/raven-go/internal/store/model"
)

// ListProfiles
// @Summary List Profiles
// @Tags profiles
// @Produce json
// @Success 200 {object} object
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/profiles [get]
func (h *Handler) ListProfiles(c *gin.Context) {
	dbProfiles, err := h.dataStore.ListProfiles(c.Request.Context())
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
			"version":     p.Version,
			"graph":       p.Graph,
			// P5: 列表仅回传 has_dag 标志（避免全量 DAG 增大列表载荷），完整 DAG 走 GetProfile
			"has_dag": p.PipelineDAG != nil,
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

// SaveProfile
// @Accept json
// @Produce json
// @Summary Save Profile
// @Tags profiles
// @Param body body SaveProfileRequest true "Profile configuration"
// @Success 200 {object} object
// @Failure 400 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/profiles [post]
// buildProfilePipeline 构造保存到 Profile 的线性 pipeline（供运行时消费）：
//
//   - 仅提供 DAG（req.PipelineDAG）：Validate（唯一性/边引用/自环/环检测）后经
//     ToLinearPipeline 派生线性 stages（Kahn 拓扑排序，保留 Mode）；重复 stage 名
//     （多模型/并行分支被扁平化）在 dupNames 中返回，由调用方告警。
//   - DAG 与线性并存（前端同时回传线性 pipeline 作为 channel_ref 载体）：以 DAG 派生
//     结果为基线，按 stage 名（顺序首次匹配）从线性 pipeline 覆盖 channel_ref——
//     PipelineNode 无 channel_ref 字段（v2 设计），channel_ref 只能经线性载体保留。
//   - 仅提供线性：完整拷贝（补齐 Mode，修复历史 SaveProfile 丢 Mode 问题）。
//   - 两者皆空/空 DAG：返回 nil（不保存 pipeline）。
func buildProfilePipeline(dagRaw *json.RawMessage, linear *model.PipelineDef) (result *model.PipelineDef, dupNames []string, err error) {
	// 无 DAG：拷贝线性（含 Mode）
	if dagRaw == nil || len(*dagRaw) == 0 {
		if linear == nil {
			return nil, nil, nil
		}
		out := &model.PipelineDef{Stages: make([]model.PipelineStageDef, len(linear.Stages))}
		copy(out.Stages, linear.Stages)
		return out, nil, nil
	}

	var dag scenario.PipelineDAG
	if err := json.Unmarshal(*dagRaw, &dag); err != nil {
		return nil, nil, fmt.Errorf("parse pipeline_dag: %w", err)
	}
	if len(dag.Nodes) == 0 {
		// 空 DAG（无 pipeline 节点）视同无 DAG
		if linear == nil {
			return nil, nil, nil
		}
		out := &model.PipelineDef{Stages: make([]model.PipelineStageDef, len(linear.Stages))}
		copy(out.Stages, linear.Stages)
		return out, nil, nil
	}
	if err := dag.Validate(); err != nil {
		return nil, nil, fmt.Errorf("validate pipeline_dag: %w", err)
	}

	result = dag.ToLinearPipeline()

	// 重复 stage 名告警（多模型 DAG → 派生线性可能同名，语义被扁平化）
	seen := make(map[string]int, len(result.Stages))
	for _, st := range result.Stages {
		seen[st.Name]++
	}
	for name, cnt := range seen {
		if cnt > 1 {
			dupNames = append(dupNames, name)
		}
	}

	// 覆盖 channel_ref（按 stage 名、顺序首次匹配）
	if linear != nil {
		consumed := make([]bool, len(linear.Stages))
		for i := range result.Stages {
			for j, ls := range linear.Stages {
				if !consumed[j] && ls.Name == result.Stages[i].Name {
					result.Stages[i].ChannelRef = ls.ChannelRef
					consumed[j] = true
					break
				}
			}
		}
	}
	return result, dupNames, nil
}

// SaveProfile
// @Accept json
// @Produce json
// @Summary Save Profile
// @Tags profiles
// @Param body body SaveProfileRequest true "Profile configuration"
// @Success 200 {object} object
// @Failure 400 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/profiles [post]
func (h *Handler) SaveProfile(c *gin.Context) {
	var req SaveProfileRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}
	if err := validateProfileRequest(req); err != nil {
		RespondError(c, http.StatusBadRequest, "INVALID_PROFILE", err.Error())
		return
	}

	pd, dupNames, err := buildProfilePipeline(req.PipelineDAG, req.Pipeline)
	if err != nil {
		RespondError(c, http.StatusBadRequest, "INVALID_PIPELINE_DAG", err.Error())
		return
	}
	for _, name := range dupNames {
		h.log.Warnw("profile DAG derives linear pipeline with duplicate stage name (parallel/multi-model semantics flattened)",
			"name", req.Name, "stage", name)
	}

	record := &model.ProfileRecord{
		Name:        req.Name,
		Description: req.Description,
		ModelKey:    req.ModelKey,
		TargetFPS:   req.TargetFPS,
		Version:     req.Version,
		Pipeline:    pd,
		PipelineDAG: req.PipelineDAG,
		DSLRules:    req.DSLRules,
		Graph:       string(req.Graph),
	}

	if err := h.dataStore.SaveProfile(c.Request.Context(), record); err != nil {
		RespondError(c, http.StatusInternalServerError, "SAVE_FAILED", err.Error())
		return
	}

	h.log.Infow("profile saved to store", "name", req.Name)

	RespondOK(c, gin.H{
		"name": req.Name,
	})
}

// validateProfileRequest 校验 Profile 请求的必要字段。
func validateProfileRequest(req SaveProfileRequest) error {
	if req.Name == "" {
		return errors.New("name is required")
	}
	return nil
}

// GetProfile
// @Summary Get Profile
// @Tags profiles
// @Produce json
// @Param name path string true "Profile name"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/profiles/{name} [get]
func (h *Handler) GetProfile(c *gin.Context) {
	name := c.Param("name")
	profile, err := h.dataStore.GetProfile(c.Request.Context(), name)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	if profile == nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "profile not found: "+name)
		return
	}

	result := map[string]any{
		"name":        profile.Name,
		"description": profile.Description,
		"model_key":   profile.ModelKey,
		"target_fps":  profile.TargetFPS,
		"version":     profile.Version,
		"graph":       profile.Graph,
	}
	if profile.Pipeline != nil {
		result["pipeline"] = profile.Pipeline
		result["stage_count"] = len(profile.Pipeline.Stages)
	}
	if len(profile.DSLRules) > 0 {
		result["dsl_rules"] = profile.DSLRules
		result["rule_count"] = len(profile.DSLRules)
	}
	if profile.PipelineDAG != nil {
		result["pipeline_dag"] = *profile.PipelineDAG
	}

	RespondOK(c, result)
}

// DeleteProfile
// @Summary Delete a Profile
// @Tags profiles
// @Produce json
// @Param name path string true "Profile name"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/profiles/{name} [delete]
func (h *Handler) DeleteProfile(c *gin.Context) {
	name := c.Param("name")
	if err := h.dataStore.DeleteProfile(c.Request.Context(), name); err != nil {
		// store 层引用检查返回的错误含 "referenced by"，返回 409 便于前端区分
		if strings.Contains(err.Error(), "referenced by") {
			RespondError(c, http.StatusConflict, "PROFILE_IN_USE", err.Error())
			return
		}
		RespondError(c, http.StatusInternalServerError, "DELETE_FAILED", err.Error())
		return
	}
	RespondOK(c, gin.H{"name": name})
}
