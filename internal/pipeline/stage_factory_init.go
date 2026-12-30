package pipeline

import (
	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/pipeline/core"
)

// m13: 将原位于 import 与函数之间、不与任何声明紧邻的文件级注释合并到函数文档注释中。
//
// RegisterBuiltinStages registers all built-in stage factories.
// Must be called once during application startup (before any ChannelPipeline is created).
//
// Since V4, most stages self-register via init() in their packages.
// This function only registers stages that have cross-package dependencies
// preventing them from being in the stages package (e.g., rule_engine depends
// on engine.GetRuleTypeDescriptor). All other stages are registered via
// core.RegisterComponentStage in their own packages' init() functions.
func RegisterBuiltinStages() {
	// RuleEngine — depends on engine.GetRuleTypeDescriptor (circular if in stages package)
	desc := core.ComponentDescriptor{
		Kind:               core.ComponentStage,
		Name:               core.StageRuleEngine,
		Version:            "1.0.0",
		SchemaVersion:      1,
		Label:              "Rule Engine",
		Description:        "Evaluates business rules on detections including dwell time, collision warning, and custom temporal rules",
		Category:           string(core.CategoryAnalytics),
		RequiresData:       []core.DataKey{core.DataDetections, core.DataTracks},
		ProvidesData:       nil,
		ProvidesCapability: []core.CapabilityID{"rule_evaluation", "temporal_rules", "collision_warning", "dwell_time"},
		ConfigZero:         RuleEngineConfig{},
		Stage:              &core.StageExt{},
	}
	core.RegisterComponentStage(desc, func(sc core.StageConfig, deps core.StageDeps) core.PipelineStage {
		ruleTypes := deps.Config.Rules.Types
		if ruleTypes == nil {
			ruleTypes = make(map[string]config.RuleTypeConfig)
		}
		return NewRuleEngineStageV2(deps.RuleEngine, ruleTypes)
	})
}
