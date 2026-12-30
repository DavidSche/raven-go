package simulation

import (
	"image"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/internal/pipeline/dsl"

	pkgtracker "github.com/DavidSche/raven-go/pkg/tracker"
	"github.com/DavidSche/raven-go/pkg/types"
)

// buildTracker 从 stage 配置创建 ByteTracker（供 ExecuteMulti 跨帧复用）。
func (e *PipelineExecutor) buildTracker(stageConfigs []PipelineStageConfig) pkgtracker.Tracker {
	for _, sc := range stageConfigs {
		if sc.Name == core.StageTracker && sc.Enabled {
			trackerCfg := pkgtracker.DefaultConfig()
			if sc.Params != nil {
				if v, ok := sc.Params["track_thresh"]; ok {
					if f, ok := toFloat64(v); ok {
						trackerCfg.TrackThresh = float32(f)
					}
				}
				if v, ok := sc.Params["match_thresh"]; ok {
					if f, ok := toFloat64(v); ok {
						trackerCfg.MatchThresh = float32(f)
					}
				}
				if v, ok := sc.Params["min_consecutive_frames"]; ok {
					if f, ok := toFloat64(v); ok {
						trackerCfg.MinConsecutiveFrames = int(f)
					}
				}
			}
			return pkgtracker.NewByteTracker(trackerCfg)
		}
	}
	return nil
}

// buildRuleEngine 从 stage 配置创建 ROI Manager 和 RuleEngine。
// 返回 (roiMgr, ruleEngine, ruleIDs)。
// ruleIDs 为所有注册规则的 ID 列表，用于规则覆盖率统计。
// 支持以下规则类型：
//   - intrusion / zone / loitering: 基础区域规则
//   - count: 区域计数
//   - blacklist: 黑名单过滤
//   - dsl: 完整的 DSL 规则（条件+动作）
//
// 当 use_production_rules=true 时，基础规则使用生产环境的 Rule 实现。
func (e *PipelineExecutor) buildRuleEngine(stageConfigs []PipelineStageConfig) (*ROIManagerForSim, core.RuleEvaluator, []string) {
	loiteringDuration, areaRatioThreshold := e.extractRuleParams(stageConfigs)

	var roiMgr *ROIManagerForSim
	var useProduction bool
	var dslRules []core.Rule
	var ruleIDs []string

	for _, sc := range stageConfigs {
		if sc.Name == "roi" && sc.Enabled && sc.Params != nil {
			if roiMgr == nil {
				roiMgr = NewROIManagerForSim()
			}
			if polygons, ok := sc.Params["polygons"]; ok {
				if polyList, ok := polygons.([]any); ok {
					for _, p := range polyList {
						if pmap, ok := p.(map[string]any); ok {
							// 检查是否为 DSL 规则
							if rule, ok := pmap["rule"]; ok {
								if ruleStr, ok := rule.(string); ok && ruleStr == "dsl" {
									dslDef := parseDSLRuleFromPolygon(pmap)
									if dslDef != nil {
										ruleIDs = append(ruleIDs, dslDef.ID)
										adapter, err := NewSimDSLAdapter(dslDef, roiMgr)
										if err == nil {
											dslRules = append(dslRules, adapter)
										} else {
											e.log.Warnw("failed to create DSL rule", "error", err)
										}
									}
									continue // DSL 规则不添加到 ROIManager
								}
							}
							roiMgr.AddFromMap(pmap)
							// 收集 ROI 区域 ID 作为规则 ID
							if id, ok := pmap["id"].(string); ok && id != "" {
								ruleIDs = append(ruleIDs, id)
							}
						}
					}
				}
			}
		}
		// 检查是否使用生产规则
		if sc.Name == core.StageRuleEngine && sc.Enabled && sc.Params != nil {
			if v, ok := sc.Params["use_production_rules"]; ok {
				if b, ok := v.(bool); ok && b {
					useProduction = true
				}
			}
		}
	}

	if roiMgr == nil && len(dslRules) == 0 {
		return nil, nil, nil
	}

	// 构建基础规则引擎
	var baseEngine core.RuleEvaluator
	if roiMgr != nil && roiMgr.HasRegions() {
		if useProduction {
			baseEngine = NewProductionRuleAdapter(roiMgr, loiteringDuration)
		} else {
			baseEngine = NewSimRuleEngine(roiMgr, loiteringDuration, areaRatioThreshold)
		}
	}

	// 组合 DSL 规则引擎
	var evaluators []core.RuleEvaluator
	if baseEngine != nil {
		evaluators = append(evaluators, baseEngine)
	}
	if len(dslRules) > 0 {
		evaluators = append(evaluators, NewSimDSLRuleEngine(dslRules))
	}

	if len(evaluators) == 1 {
		return roiMgr, evaluators[0], ruleIDs
	}

	return roiMgr, NewCompositeRuleEngine(evaluators...), ruleIDs
}

// parseDSLRuleFromPolygon 从 polygon map 中解析 DSL 规则定义。
// polygon map 应包含 "dsl_def" 内嵌对象，或 "trigger"/"when"/"then" 等顶级字段。
func parseDSLRuleFromPolygon(pmap map[string]any) *dsl.DSLRuleDef {
	// 优先从 dsl_def 内嵌对象读取完整定义
	if dslDefRaw, ok := pmap["dsl_def"]; ok {
		if dslDefMap, ok := dslDefRaw.(map[string]any); ok {
			return parseDSLDefFromMap(dslDefMap, pmap)
		}
	}

	// 回退：从 polygon 顶层字段构建 DSLRuleDef
	id, _ := pmap["id"].(string)
	if id == "" {
		return nil
	}
	name, _ := pmap["name"].(string)

	def := &dsl.DSLRuleDef{
		ID:      id,
		Name:    name,
		Enabled: true,
	}

	// 解析 trigger
	if triggerRaw, ok := pmap["trigger"]; ok {
		if triggerMap, ok := triggerRaw.(map[string]any); ok {
			def.Trigger = parseTriggerFromMap(triggerMap)
		}
	}

	// 解析 when
	if whenRaw, ok := pmap["when"]; ok {
		if whenMap, ok := whenRaw.(map[string]any); ok {
			def.When = parseConditionFromMap(whenMap)
		}
	}

	// 解析 then
	if thenRaw, ok := pmap["then"]; ok {
		if thenArr, ok := thenRaw.([]any); ok {
			def.Then = parseActionsFromArray(thenArr)
		}
	}

	return def
}

// parseDSLDefFromMap 从 dsl_def 内嵌 map 中解析 DSL 规则定义。
func parseDSLDefFromMap(dslDefMap map[string]any, pmap map[string]any) *dsl.DSLRuleDef {
	id, _ := pmap["id"].(string)
	if id == "" {
		id, _ = dslDefMap["id"].(string)
		if id == "" {
			return nil
		}
	}
	name, _ := pmap["name"].(string)

	def := &dsl.DSLRuleDef{
		ID:      id,
		Name:    name,
		Enabled: true,
	}

	// 从 dsl_def 读取各个字段
	if v, ok := dslDefMap["enabled"]; ok {
		if b, ok := v.(bool); ok {
			def.Enabled = b
		}
	}
	if v, ok := dslDefMap["name"]; ok {
		if s, ok := v.(string); ok {
			def.Name = s
		}
	}
	if v, ok := dslDefMap["dwell_time_mode"]; ok {
		if s, ok := v.(string); ok {
			def.DwellTimeMode = s
		}
	}

	// trigger
	if triggerRaw, ok := dslDefMap["trigger"]; ok {
		if triggerMap, ok := triggerRaw.(map[string]any); ok {
			def.Trigger = parseTriggerFromMap(triggerMap)
		}
	}

	// when
	if whenRaw, ok := dslDefMap["when"]; ok {
		if whenMap, ok := whenRaw.(map[string]any); ok {
			def.When = parseConditionFromMap(whenMap)
		}
	}

	// then
	if thenRaw, ok := dslDefMap["then"]; ok {
		if thenArr, ok := thenRaw.([]any); ok {
			def.Then = parseActionsFromArray(thenArr)
		}
	}

	// aggregate
	if aggRaw, ok := dslDefMap["aggregate"]; ok {
		if aggMap, ok := aggRaw.(map[string]any); ok {
			def.Aggregate = parseAggregateFromMap(aggMap)
		}
	}

	// having
	if havingRaw, ok := dslDefMap["having"]; ok {
		if havingMap, ok := havingRaw.(map[string]any); ok {
			def.Having = parseHavingFromMap(havingMap)
		}
	}

	return def
}

// extractRuleParams 从 stage 配置中提取 rule_engine 参数。
func (e *PipelineExecutor) extractRuleParams(stageConfigs []PipelineStageConfig) (loiteringDuration float64, areaRatioThreshold float64) {
	loiteringDuration = 5 // default
	areaRatioThreshold = 0
	for _, sc := range stageConfigs {
		if sc.Name == core.StageRuleEngine && sc.Enabled && sc.Params != nil {
			if v, ok := sc.Params["duration"]; ok {
				if f, ok := toFloat64(v); ok && f > 0 {
					loiteringDuration = f
				}
			}
			if v, ok := sc.Params["area_ratio_threshold"]; ok {
				if f, ok := toFloat64(v); ok && f > 0 && f <= 1 {
					areaRatioThreshold = f
				}
			}
		}
	}
	return
}

// buildStagesWithRuleEngine 使用指定的 RuleEngine 构建 stages（供 ExecuteMulti 内部使用）。
// 仿真环境中，InferenceMgr 和 DepthProvider 使用仿真实现（如可用）。
func (e *PipelineExecutor) buildStagesWithRuleEngine(
	stageConfigs []PipelineStageConfig,
	tracker pkgtracker.Tracker,
	ruleEngine core.RuleEvaluator,
) ([]core.PipelineStage, error) {
	stages := make([]core.PipelineStage, 0, len(stageConfigs))

	// 创建仿真依赖注入
	var simInferMgr core.InferenceManager
	var simDepthProvider core.DepthEngineProvider
	for _, sc := range stageConfigs {
		if sc.Name == core.StageROIFetch && sc.Enabled {
			if simInferMgr == nil {
				simInferMgr = NewSimInferenceManager()
			}
		}
		if sc.Name == core.StageDepth && sc.Enabled {
			if simDepthProvider == nil {
				simDepthProvider = NewSimDepthProvider()
			}
		}
	}

	for _, sc := range stageConfigs {
		if !sc.Enabled {
			continue
		}
		// 跳过 roi stage（它仅用于配置 ROI 区域，不是真正的 pipeline stage）
		if sc.Name == "roi" {
			continue
		}
		factory, ok := core.GetComponentStageFactory(sc.Name)
		if !ok {
			e.log.Warnw("stage factory not found, skipping", "stage", sc.Name)
			continue
		}
		deps := core.StageDeps{
			ChannelID:     "simulation",
			Tracker:       tracker,
			RuleEngine:    ruleEngine,
			InferenceMgr:  simInferMgr,
			DepthProvider: simDepthProvider,
			Config:        e.cfg,
		}
		stage := factory(core.StageConfig{Name: sc.Name, Enabled: true, Params: sc.Params}, deps)
		if stage != nil {
			stages = append(stages, stage)
		} else {
			e.log.Warnw("stage factory returned nil", "stage", sc.Name)
		}
	}
	return stages, nil
}

// prepareSimDefaults 在 stage 执行前，根据配置为仿真创建默认依赖数据。
// 例如：lane_detect 的默认传感器区域、homography 的默认单位矩阵。
func (e *PipelineExecutor) prepareSimDefaults(stageConfigs []PipelineStageConfig, ctx *core.PipelineContext) {
	for _, sc := range stageConfigs {
		if !sc.Enabled || sc.Params == nil {
			continue
		}

		switch sc.Name {
		case core.StageLaneDetect:
			// 当 sim_zone_auto=true 时，使用整个画面作为默认传感器区域
			if v, ok := sc.Params["sim_zone_auto"]; ok {
				if b, ok := v.(bool); ok && b {
					bounds := ctx.FrameImage.Bounds()
					if bounds.Dx() <= 0 || bounds.Dy() <= 0 {
						bounds = image.Rect(0, 0, ctx.FrameWidth, ctx.FrameHeight)
					}
					ctx.ROICtx = &core.ROIContext{
						Regions: []*core.DetectedRegionRef{
							{
								Label:      "__sim_auto_zone__",
								Box:        bounds,
								Score:      1.0,
								TrackID:    0,
								SourceTask: "simulation",
							},
						},
					}
				}
			}

		case core.StageHomography:
			// homography stage 需要校准数据（src_points_ref + 对应点），
			// 仿真场景暂无法自动构建矩阵，跳过默认参数设置。
		}
	}
}

// fillStageData 将 stage 处理后的结果写入 PipelineContext.StageData，
// 供下游 stage 通过 core.GetStageData[T] 读取。
//
// 每个新 Stage 自己写入的 StageData key 不做重复操作，
// 此处只补全仿真需要的额外元数据。
func (e *PipelineExecutor) fillStageData(ctx *core.PipelineContext, stageName string) {
	switch stageName {
	case core.StageTracker:
		// 快照拷贝：避免下游 stage 修改 ctx.Detections 后污染 tracks 数据
		snapshot := make([]*types.Detection, len(ctx.Detections))
		copy(snapshot, ctx.Detections)
		core.SetStageData(ctx, "tracks", &snapshot)

	case core.StageDepth:
		// depth stage 已在其 Process 中调用 SetStageData(ctx, "depth", depthCtx)

	case core.StageSegmentation:
		// segmentation stage 会写入 StageData masks

	case core.StageDensityEstimator, core.StageHeatmap, core.StageSpeedEstimator,
		core.StageClassCounter, core.StageMaskAnalyzer, core.StageDistanceEstimate,
		core.StageProximity:
		// 这些 Stage 在其 Process 方法内已经自行写入对应的 StageData key，
		// 此处无需额外操作。

	case core.StageLaneDetect:
	// lane_detect 已自行写入 StageData["lane_departure"]
	// 仿真中默认 ZoneRef 为空，Stage 会通过 loadZoneFromAssets 尝试加载；
	// 若加载失败则 Process 返回 nil，Stage 不产出数据（预期降级行为）。
	// 可通过 params.sim_zone_auto=true 启用仿真默认区域。

	case core.StageHomography:
	// homography 已自行写入 StageData["world_positions"]
	// 仿真中默认 MatrixBuilt=false，ShouldProcess 返回 false。
	// 可通过 params.sim_matrix_identity=true 启用单位矩阵回退。

	case core.StageRuleEngine:
		// 将 rule_engine 输出的事件也写入 StageData
		if len(ctx.Events) > 0 {
			core.SetStageData(ctx, "events", &ctx.Events)
		}
	}
}

// toFloat64 将 any 类型安全转换为 float64，支持 float64/float32/int。
func toFloat64(v any) (float64, bool) {
	switch f := v.(type) {
	case float64:
		return f, true
	case float32:
		return float64(f), true
	case int:
		return float64(f), true
	}
	return 0, false
}
