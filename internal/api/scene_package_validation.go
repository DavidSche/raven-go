package api

import (
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"strings"
	"time"

	"github.com/DavidSche/raven-go/internal/scenario"
	"github.com/DavidSche/raven-go/internal/simulation"
	"github.com/DavidSche/raven-go/internal/store/model"

	"github.com/gin-gonic/gin"
)

// ──────────────────────────────────────────────────────────────────────────
// P1-4: 场景包测试框架（validate / dry-run）
// ──────────────────────────────────────────────────────────────────────────

// ValidateManifest 深度校验场景包 Manifest
//
// 校验层次：
//  1. 基础结构校验（ManifestValidator）
//  2. v2.0 DAG 校验（Kahn 环检测、节点完整性）
//  3. v2.0 UI 声明校验（widget 类型、overlay 类型）
//  4. v2.0 Integration 契约校验
//  5. v2.0 依赖声明校验
//
// @Summary Deep validate scene package manifest
// @Tags scene-package
// @Produce json
// @Param id path string true "Scene package ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scene-packages/{id}/validate [get]
func (h *ScenePackageHandler) ValidateManifest(c *gin.Context) {
	id := c.Param("id")
	pkg, err := h.store.GetScenePackage(c.Request.Context(), id)
	if err != nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND",
			fmt.Sprintf("scene package %s not found", id))
		return
	}

	// 层 1：基础结构校验
	result, err := h.validator.ValidateManifest(c.Request.Context(), pkg.Manifest)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "VALIDATE_FAILED", err.Error())
		return
	}

	checks := []gin.H{
		{
			"name":   "basic_structure",
			"passed": result.Valid,
			"errors": result.Errors,
		},
	}

	// 层 2-5：v2.0 扩展校验
	var manifestV2 scenario.ManifestV2
	if v2err := json.Unmarshal(pkg.Manifest, &manifestV2); v2err == nil && manifestV2.SchemaVersion == "2.0" {
		// DAG 校验
		if manifestV2.HasDAG() {
			dagErr := manifestV2.PipelineDAG.Validate()
			checks = append(checks, gin.H{
				"name":   "pipeline_dag",
				"passed": dagErr == nil,
				"errors": func() []string {
					if dagErr == nil {
						return []string{}
					}
					return []string{dagErr.Error()}
				}(),
			})
		}

		// UI 声明校验
		if manifestV2.HasUI() {
			uiChecks := validateUIDeclaration(manifestV2.UI)
			checks = append(checks, uiChecks...)
		}

		// Integration 契约校验
		if manifestV2.HasIntegrations() {
			intChecks := validateIntegrations(manifestV2.Integrations)
			checks = append(checks, intChecks...)
		}

		// 依赖声明校验
		if len(manifestV2.Dependencies) > 0 {
			depChecks := validateDependencies(manifestV2.Dependencies)
			checks = append(checks, depChecks...)
		}
	}

	// 汇总
	allPassed := true
	for _, chk := range checks {
		if !chk["passed"].(bool) {
			allPassed = false
			break
		}
	}

	RespondOK(c, gin.H{
		"valid":        allPassed,
		"checks":       checks,
		"total_checks": len(checks),
	})
}

// DryRun 对场景包执行 dry-run（使用测试图片运行 pipeline）
//
// 兼容 v1（线性 Pipeline）与 v2（PipelineDAG）清单：
//   - v2 优先从 pipeline_dag.nodes 展平为线性 stages
//   - 否则回退到 pipeline.stages（v1 或 v2 兼容字段）
//
// model_key 解析优先级：请求参数 model_key > manifest 中首个具体 ModelKey > required_models[0].model_id
//
// 请求体为 multipart/form-data：
//   - image: 测试图片（JPEG/PNG）
//   - model_key: （可选）覆盖 manifest 中声明的模型
//   - config: （可选）JSON 编码的 SimulationConfig，用于参数实时调优
//     （覆盖 conf_threshold / iou_threshold / input_size 等，与 /simulation/predict 同语义）
//
// @Summary Dry-run scene package pipeline with test image
// @Tags scene-package
// @Accept multipart/form-data
// @Produce json
// @Param id path string true "Scene package ID"
// @Param image formData file true "Test image"
// @Param model_key formData string false "Override model key"
// @Param config formData string false "SimulationConfig override (JSON)"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scene-packages/{id}/dry-run [post]
func (h *ScenePackageHandler) DryRun(c *gin.Context) {
	if h.simulationSvc == nil {
		RespondError(c, http.StatusServiceUnavailable, "SIMULATION_UNAVAILABLE",
			"simulation service is not initialized")
		return
	}

	id := c.Param("id")
	pkg, err := h.store.GetScenePackage(c.Request.Context(), id)
	if err != nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND",
			fmt.Sprintf("scene package %s not found", id))
		return
	}

	// 从 manifest 提取 pipeline stages 与默认 model_key（兼容 v1/v2）
	manifestStages, defaultModelKey := extractPipelineFromManifest(pkg.Manifest)
	if len(manifestStages) == 0 {
		RespondError(c, http.StatusBadRequest, "NO_PIPELINE",
			"manifest does not declare a pipeline to dry-run")
		return
	}

	// 读取测试图片
	file, _, err := c.Request.FormFile("image")
	if err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "missing image field: "+err.Error())
		return
	}
	defer file.Close()

	img, _, err := image.Decode(file)
	if err != nil {
		RespondError(c, http.StatusBadRequest, "DECODE_FAILED",
			fmt.Sprintf("failed to decode image: %v", err))
		return
	}

	// 确定 model_key：请求参数 > manifest 声明
	modelKey := c.PostForm("model_key")
	if modelKey == "" {
		modelKey = defaultModelKey
	}
	if modelKey == "" {
		RespondError(c, http.StatusBadRequest, "NO_MODEL",
			"no model_key specified (neither in manifest nor in request)")
		return
	}

	// 构建 SimulationPipelineConfig（仅保留启用的 stage）
	simStages := make([]simulation.PipelineStageConfig, 0, len(manifestStages))
	for _, s := range manifestStages {
		if !s.Enabled {
			continue
		}
		simStages = append(simStages, simulation.PipelineStageConfig{
			Name:    s.Name,
			Enabled: s.Enabled,
			Params:  s.Params,
		})
	}
	if len(simStages) == 0 {
		RespondError(c, http.StatusBadRequest, "NO_ENABLED_STAGE",
			"pipeline has no enabled stages to dry-run")
		return
	}

	// 解析可选的 config 覆盖（conf/iou/input_size 等参数实时调优）
	// 与 /simulation/pipeline/predict 的 config 字段同语义：非 nil 时走 EngineCache 临时引擎。
	var simConfig *simulation.SimulationConfig
	if configJSON := c.PostForm("config"); configJSON != "" {
		var cfg simulation.SimulationConfig
		if err := json.Unmarshal([]byte(configJSON), &cfg); err != nil {
			RespondError(c, http.StatusBadRequest, "INVALID_CONFIG",
				fmt.Sprintf("failed to parse config: %v", err))
			return
		}
		simConfig = &cfg
	}

	simCfg := simulation.SimulationPipelineConfig{
		ModelKey: modelKey,
		Stages:   simStages,
		Config:   simConfig,
	}

	// 执行 dry-run（复用仿真服务的 PipelinePredict，与生产解耦）
	startTime := time.Now()
	result, runErr := h.simulationSvc.PipelinePredict(c.Request.Context(), img, simCfg)
	dryRunMs := time.Since(startTime).Milliseconds()

	if runErr != nil {
		RespondError(c, http.StatusInternalServerError, "DRY_RUN_FAILED", runErr.Error())
		return
	}

	RespondOK(c, gin.H{
		"status":       "completed",
		"dry_run_ms":   dryRunMs,
		"result":       result,
		"model_key":    modelKey,
		"stages_count": len(simStages),
	})
}

// extractPipelineFromManifest 从 manifest 原始 JSON 中提取 pipeline stages 和默认 model_key
//
// 兼容 v1（线性 Pipeline）与 v2（PipelineDAG / Pipeline）：
//   - v2 优先解析 pipeline_dag.nodes（展平为线性 stages）
//   - 否则回退到 pipeline.stages（v1 或 v2 兼容字段）
//
// defaultModelKey 取首个非空、非 ${...} 占位符的 ModelKey；仍为空时回退到 required_models[0].model_id。
func extractPipelineFromManifest(manifestData []byte) (stages []model.PipelineStageDef, defaultModelKey string) {
	var raw struct {
		SchemaVersion  string                   `json:"schema_version"`
		Pipeline       *model.PipelineDef       `json:"pipeline,omitempty"`
		PipelineDAG    *scenario.PipelineDAG    `json:"pipeline_dag,omitempty"`
		RequiredModels []scenario.ModelContract `json:"required_models"`
	}
	if err := json.Unmarshal(manifestData, &raw); err != nil {
		return nil, ""
	}

	// v2 DAG 优先：将 nodes 展平为线性 stages（node.Stage 作为 stage name）
	if raw.PipelineDAG != nil && len(raw.PipelineDAG.Nodes) > 0 {
		stages = make([]model.PipelineStageDef, 0, len(raw.PipelineDAG.Nodes))
		for _, n := range raw.PipelineDAG.Nodes {
			stages = append(stages, model.PipelineStageDef{
				Name:     n.Stage,
				Enabled:  n.Enabled,
				Params:   n.Params,
				ModelKey: n.ModelKey,
				Mode:     n.Mode,
			})
			if defaultModelKey == "" && isConcreteModelKey(n.ModelKey) {
				defaultModelKey = n.ModelKey
			}
		}
		return stages, defaultModelKey
	}

	// 线性 Pipeline（v1 或 v2 兼容字段）
	if raw.Pipeline != nil && len(raw.Pipeline.Stages) > 0 {
		stages = raw.Pipeline.Stages
		for _, s := range stages {
			if defaultModelKey == "" && isConcreteModelKey(s.ModelKey) {
				defaultModelKey = s.ModelKey
			}
		}
	}

	// 仍无 model_key 时回退到 RequiredModels[0].ModelID
	if defaultModelKey == "" && len(raw.RequiredModels) > 0 {
		defaultModelKey = raw.RequiredModels[0].ModelID
	}

	return stages, defaultModelKey
}

// isConcreteModelKey 判断 ModelKey 是否为具体值（非空、非 ${...} 占位符）
func isConcreteModelKey(key string) bool {
	return key != "" && !strings.HasPrefix(key, "${")
}

// ─── 校验辅助函数 ────────────────────────────────────────────────────────

var validWidgetTypes = map[string]bool{
	"gauge": true, "counter": true, "line-chart": true, "bar-chart": true,
	"pie-chart": true, "heatmap": true, "grid": true, "table": true,
	"text": true, "timeline": true, "skeleton": true, "track-trail": true,
	"alert-indicator": true, "progress-bar": true,
}

var validOverlayTypes = map[string]bool{
	"mask": true, "text": true, "skeleton": true, "bbox": true, "track_trail": true,
	// v2.1 扩展类型（仅用于 ui.video.layers）
	"crosshair": true, "depth": true, "bev_inset": true, "heatmap": true,
	"parking_grid": true, "ocr_panel": true, "speed_readout": true,
	"zone_flash": true, "lane_lines": true, "anomaly_heatmap": true,
}

// validVideoLayouts — ui.video.layout 合法值
var validVideoLayouts = map[string]bool{
	"single": true, "focus": true, "pip": true, "split": true, "bev": true, "dashboard": true,
}

// validVideoOverlayModes — ui.video.overlay_mode 合法值
var validVideoOverlayModes = map[string]bool{
	"server": true, "client": true, "mixed": true,
}

// validVideoDecorKinds — ui.video.decor[].kind 合法值
var validVideoDecorKinds = map[string]bool{
	"hud": true, "readout": true, "overlay_action": true, "axis": true, "watermark": true,
}

// validVideoPipPositions — ui.video.pip.position 合法值
var validVideoPipPositions = map[string]bool{
	"tl": true, "tr": true, "bl": true, "br": true,
}

// validVideoSplitModes — ui.video.split.mode 合法值
var validVideoSplitModes = map[string]bool{
	"lr": true, "tb": true,
}

func validateUIDeclaration(ui *scenario.UIDeclaration) []gin.H {
	checks := make([]gin.H, 0, len(ui.Widgets)+len(ui.Overlays)+8)

	// Widget 类型校验
	for _, w := range ui.Widgets {
		valid := validWidgetTypes[w.Type]
		checks = append(checks, gin.H{
			"name":   fmt.Sprintf("widget_type:%s (id=%s)", w.Type, w.ID),
			"passed": valid,
			"errors": func() []string {
				if valid {
					return []string{}
				}
				return []string{fmt.Sprintf("unknown widget type: %s", w.Type)}
			}(),
		})
	}

	// Overlay 类型校验（ui.overlays，基础 5 类）
	for _, ov := range ui.Overlays {
		valid := validOverlayTypes[ov.Type]
		checks = append(checks, gin.H{
			"name":   fmt.Sprintf("overlay_type:%s (id=%s)", ov.Type, ov.ID),
			"passed": valid,
			"errors": func() []string {
				if valid {
					return []string{}
				}
				return []string{fmt.Sprintf("unknown overlay type: %s", ov.Type)}
			}(),
		})
	}

	// v2.1：ui.video 结构校验
	if ui.Video != nil {
		checks = append(checks, validateVideoDeclaration(ui.Video)...)
	}

	return checks
}

// validateVideoDeclaration 校验 ui.video 声明的合法性与一致性。
// 不做 data_key 存在性强校验（stage 落地前允许引用规划中的 key，由前端按可用性降级），
// 但对枚举字段（layout/overlay_mode/pip.position/split.mode/decor.kind）做强校验。
func validateVideoDeclaration(v *scenario.VideoDeclaration) []gin.H {
	checks := make([]gin.H, 0, 8)

	// layout 枚举
	if v.Layout != "" && !validVideoLayouts[v.Layout] {
		checks = append(checks, gin.H{
			"name": "video.layout", "passed": false,
			"errors": []string{fmt.Sprintf("unknown video layout: %s", v.Layout)},
		})
	} else {
		checks = append(checks, gin.H{"name": "video.layout", "passed": true, "errors": []string{}})
	}

	// overlay_mode 枚举
	if v.OverlayMode != "" && !validVideoOverlayModes[v.OverlayMode] {
		checks = append(checks, gin.H{
			"name": "video.overlay_mode", "passed": false,
			"errors": []string{fmt.Sprintf("unknown overlay_mode: %s", v.OverlayMode)},
		})
	} else {
		checks = append(checks, gin.H{"name": "video.overlay_mode", "passed": true, "errors": []string{}})
	}

	// layers 类型校验（支持基础 + 扩展类型）
	for _, layer := range v.Layers {
		valid := validOverlayTypes[layer.Type]
		checks = append(checks, gin.H{
			"name":   fmt.Sprintf("video.layer_type:%s (id=%s)", layer.Type, layer.ID),
			"passed": valid,
			"errors": func() []string {
				if valid {
					return []string{}
				}
				return []string{fmt.Sprintf("unknown video layer type: %s", layer.Type)}
			}(),
		})
	}

	// decor.kind 枚举
	for _, d := range v.Decor {
		valid := validVideoDecorKinds[d.Kind]
		checks = append(checks, gin.H{
			"name":   fmt.Sprintf("video.decor_kind:%s (id=%s)", d.Kind, d.ID),
			"passed": valid,
			"errors": func() []string {
				if valid {
					return []string{}
				}
				return []string{fmt.Sprintf("unknown video decor kind: %s", d.Kind)}
			}(),
		})
	}

	// pip 配置
	if v.PiP != nil {
		errs := []string{}
		if v.PiP.DataKey == "" {
			errs = append(errs, "video.pip.data_key is required")
		}
		if v.PiP.Position != "" && !validVideoPipPositions[v.PiP.Position] {
			errs = append(errs, fmt.Sprintf("unknown pip position: %s", v.PiP.Position))
		}
		if v.PiP.Scale < 0 || v.PiP.Scale > 1 {
			errs = append(errs, fmt.Sprintf("pip.scale out of range [0,1]: %v", v.PiP.Scale))
		}
		checks = append(checks, gin.H{
			"name": "video.pip", "passed": len(errs) == 0, "errors": errs,
		})
	}

	// split 配置
	if v.Split != nil {
		errs := []string{}
		if v.Split.Second == "" {
			errs = append(errs, "video.split.second is required")
		}
		if v.Split.Mode != "" && !validVideoSplitModes[v.Split.Mode] {
			errs = append(errs, fmt.Sprintf("unknown split mode: %s", v.Split.Mode))
		}
		if v.Split.Mode == "" {
			errs = append(errs, "video.split.mode is required when split is set")
		}
		checks = append(checks, gin.H{
			"name": "video.split", "passed": len(errs) == 0, "errors": errs,
		})
	}

	// focus 配置
	if v.Focus != nil {
		errs := []string{}
		if len(v.Focus.Readout) > 0 {
			for _, r := range v.Focus.Readout {
				if r == "" {
					errs = append(errs, "video.focus.readout contains empty data_key")
					break
				}
			}
		}
		checks = append(checks, gin.H{
			"name": "video.focus", "passed": len(errs) == 0, "errors": errs,
		})
	}

	return checks
}

func validateIntegrations(contracts []scenario.IntegrationContract) []gin.H {
	checks := make([]gin.H, 0, len(contracts))
	for _, ic := range contracts {
		errors := []string{}
		if ic.Key == "" {
			errors = append(errors, "integration contract missing key")
		}
		if ic.Driver == "" {
			errors = append(errors, "integration contract missing driver")
		}
		checks = append(checks, gin.H{
			"name":   fmt.Sprintf("integration:%s (driver=%s)", ic.Key, ic.Driver),
			"passed": len(errors) == 0,
			"errors": errors,
		})
	}
	return checks
}

func validateDependencies(deps []scenario.PackageDependency) []gin.H {
	checks := make([]gin.H, 0, len(deps))
	for _, dep := range deps {
		errors := []string{}
		if dep.PkgID == "" {
			errors = append(errors, "dependency missing pkg_id")
		}
		if dep.Version == "" {
			errors = append(errors, "dependency missing version")
		}
		checks = append(checks, gin.H{
			"name":   fmt.Sprintf("dependency:%s (version=%s)", dep.PkgID, dep.Version),
			"passed": len(errors) == 0,
			"errors": errors,
		})
	}
	return checks
}
