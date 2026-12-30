package api

import (
	"net/http"
	"strconv"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/pipeline"
	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/internal/pipeline/dsl"
	"github.com/DavidSche/raven-go/pkg/logger"

	"github.com/gin-gonic/gin"
)

// ComponentHandler handles catalog, schema, and pipeline component HTTP endpoints.
type ComponentHandler struct {
	config           *config.Config
	stageCatalog     *core.StageCatalog
	componentCatalog *core.Catalog
	schemaRegistry   *core.SchemaRegistry
	schemaError      string
}

func NewComponentHandler(cfg *config.Config) *ComponentHandler {
	registry, err := pipeline.BuildSchemaRegistry()
	var schemaErr string
	if err != nil {
		schemaErr = err.Error()
		logger.Warnw("schema registry build failed", "error", err)
	}
	return &ComponentHandler{
		config:           cfg,
		stageCatalog:     core.GetCatalog(),
		componentCatalog: core.BuildComponentCatalog(core.CatalogQuery{}),
		schemaRegistry:   registry,
		schemaError:      schemaErr,
	}
}

// GetRuleTypes
// @Summary Get RuleTypes
// @Tags catalog
// @Produce json
// @Success 200 {object} object
// @Security BearerAuth
// @Router /api/v1/rules/types [get]
func (h *ComponentHandler) GetRuleTypes(c *gin.Context) {
	if !h.config.Rules.Enabled {
		RespondOK(c, gin.H{"enabled": false, "types": map[string]config.RuleTypeConfig{}})
		return
	}

	RespondOK(c, gin.H{
		"enabled": h.config.Rules.Enabled,
		"types":   h.config.Rules.Types,
	})
}

// GetActionTypes
// @Summary Get ActionTypes
// @Tags catalog
// @Produce json
// @Success 200 {object} object
// @Security BearerAuth
// @Router /api/v1/action-types [get]
func (h *ComponentHandler) GetActionTypes(c *gin.Context) {
	// 返回 { action_types: [{ type, label, category, icon, params: [{key, label, type, ...}] }] } 格式。
	// params 元数据唯一来源是 dsl.GlobalRegistry（core.ComponentDescriptor 无参数元数据），
	// 前端（raven-console DynamicActionParams/ActionModal/action-node 与旧嵌入 bundle）直接渲染该字段。
	actions := core.ListComponents(core.ComponentAction)
	result := make([]map[string]any, 0, len(actions))
	for _, a := range actions {
		entry := map[string]any{
			"type":     a.Name,
			"label":    a.Label,
			"category": a.Category,
			"icon":     a.Icon,
		}
		if params := buildActionParamsFromDSLRegistry(a.Name); params != nil {
			entry["params"] = params
		}
		result = append(result, entry)
	}
	RespondOK(c, gin.H{
		"action_types": result,
	})
}

// ListPipelineStages
// @Summary List PipelineStages
// @Tags catalog
// @Produce json
// @Success 200 {object} object
// @Security BearerAuth
// @Router /api/v1/pipeline/stages [get]
func (h *ComponentHandler) ListPipelineStages(c *gin.Context) {
	if h.stageCatalog != nil {
		RespondOK(c, h.stageCatalog)
		return
	}
	// fallback: return only names
	names := core.ComponentStageNames()
	RespondOK(c, gin.H{
		"stages": names,
	})
}

// ListComponents
// @Summary List Components
// @Tags catalog
// @Produce json
// @Success 200 {object} object
// @Security BearerAuth
// @Router /api/v1/pipeline/components [get]
func (h *ComponentHandler) ListComponents(c *gin.Context) {
	if h.componentCatalog != nil {
		RespondOK(c, h.componentCatalog)
		return
	}
	// fallback
	RespondOK(c, gin.H{
		"components": []any{},
		"templates":  []any{},
	})
}

// GetStageSchema
// @Summary Get StageSchema
// @Tags catalog
// @Produce json
// @Param name path string true "name"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/pipeline/stages/{name}/schema [get]
func (h *ComponentHandler) GetStageSchema(c *gin.Context) {
	name := c.Param("name")
	if h.schemaRegistry == nil {
		msg := "schema registry not initialized"
		if h.schemaError != "" {
			msg += ": " + h.schemaError
		}
		RespondError(c, http.StatusNotFound, "NOT_FOUND", msg)
		return
	}
	// M10: 使用 V2 三键查询替代 legacy Get(name)，避免同名跨 Kind 的静默覆盖问题。
	entry, ok := h.schemaRegistry.GetByDomainKindName("component", "stage", name)
	if !ok {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "schema not found for stage: "+name)
		return
	}
	c.Data(http.StatusOK, "application/json", entry.Schema)
}

// ListRuleTypes
// @Summary List RuleTypes
// @Tags catalog
// @Produce json
// @Success 200 {object} object
// @Security BearerAuth
// @Router /api/v1/rule-types [get]
func (h *ComponentHandler) ListRuleTypes(c *gin.Context) {
	templates := core.ListTemplates(core.TemplateTypeRule)
	if len(templates) > 0 {
		RespondOK(c, gin.H{
			"rule_types": templates,
		})
		return
	}
	RespondOK(c, gin.H{
		"rule_types": []any{},
	})
}

// buildActionParamsFromDSLRegistry 从 DSL 动作注册表获取动作参数元数据。
// 注意：dsl.GlobalRegistry 并非死代码——它是 /api/v1/action-types 响应中 params 字段的
// 唯一来源，raven-console 的动作参数表单直接渲染该字段（core.ComponentDescriptor 无参数元数据）。
// 曾命名 buildLegacyActionParams 因 "legacy" 前缀有误导性而改名，勿按死代码误删。
func buildActionParamsFromDSLRegistry(name string) any {
	descriptors := dsl.GlobalRegistry().List()
	for _, d := range descriptors {
		if d.Type == name {
			return d.Params
		}
	}
	return nil
}

// ─── Catalog & Schema Handlers (P4) ──────────────────────────────────────

// GetCatalog returns the unified component/template catalog with filtering and pagination.
// @Description Returns the full catalog of components (stages, triggers, facts, actions) and templates (rules) with optional filtering by kind/type and pagination.
// @Summary Get Catalog
// @Tags catalog
// @Produce json
// @Success 200 {object} object
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/catalog [get]
func (h *ComponentHandler) GetCatalog(c *gin.Context) {
	query := core.CatalogQuery{
		Kind: core.ComponentKind(c.Query("kind")),
		Type: core.TemplateType(c.Query("type")),
	}

	if v := c.Query("offset"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			query.Offset = n
		}
	}
	if v := c.Query("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			query.Limit = n
		}
	}

	catalog := core.BuildComponentCatalog(query)
	RespondOK(c, catalog)
}

// GetSchema returns the JSON Schema for a component or template config.
// @Description Returns the auto-generated JSON Schema for a component or template's configuration, based on its ConfigZero struct tags.
// @Summary Get Schema
// @Tags catalog
// @Produce json
// @Success 200 {object} object
// @Failure 400 {object} APIError
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/schema [get]
func (h *ComponentHandler) GetSchema(c *gin.Context) {
	domain := c.Query("domain")
	kind := c.Query("kind")
	name := c.Query("name")

	if domain == "" || name == "" {
		RespondError(c, http.StatusBadRequest, "INVALID_PARAMS", "domain and name are required")
		return
	}

	switch domain {
	case "component":
		desc, ok := core.GetComponent(core.ComponentKind(kind), name)
		if !ok {
			RespondError(c, http.StatusNotFound, "NOT_FOUND", "component not found: "+kind+"/"+name)
			return
		}
		if desc.ConfigZero == nil {
			RespondOK(c, gin.H{"type": "object"})
			return
		}
		schema, err := core.GenerateSchema(desc.ConfigZero)
		if err != nil {
			RespondError(c, http.StatusInternalServerError, "SCHEMA_ERROR", err.Error())
			return
		}
		c.Data(http.StatusOK, "application/json", schema)

	case "template":
		tmpl, ok := core.GetTemplate(core.TemplateType(kind), name)
		if !ok {
			RespondError(c, http.StatusNotFound, "NOT_FOUND", "template not found: "+kind+"/"+name)
			return
		}
		if tmpl.ConfigZero == nil {
			RespondOK(c, gin.H{"type": "object"})
			return
		}
		schema, err := core.GenerateSchema(tmpl.ConfigZero)
		if err != nil {
			RespondError(c, http.StatusInternalServerError, "SCHEMA_ERROR", err.Error())
			return
		}
		c.Data(http.StatusOK, "application/json", schema)

	default:
		RespondError(c, http.StatusBadRequest, "INVALID_PARAMS", "domain must be 'component' or 'template'")
	}
}
