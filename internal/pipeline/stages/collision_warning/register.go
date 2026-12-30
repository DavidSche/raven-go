package collision_warning

import (
	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/logger"
)

// Descriptor — single source of truth for this stage's metadata.
var Descriptor = core.ComponentDescriptor{
	Kind:               core.ComponentStage,
	Name:               core.StageCollisionWarning,
	Version:            "1.0.0",
	SchemaVersion:      1,
	Label:              "Collision Warning",
	Description:        "Computes Time-To-Collision (TTC) per track using speed and distance estimation, with three-level alerts (safe/warning/critical)",
	Category:           string(core.CategoryAnalytics),
	RequiresData:       []core.DataKey{core.DataDetections},
	ProvidesData:       []core.DataKey{core.DataCollisionWarning},
	ProvidesCapability: []core.CapabilityID{"collision_warning", "safety", "adas"},
	ConfigZero:         CollisionWarningConfig{},
	Stage:              &core.StageExt{},
}

func init() {
	core.RegisterComponentStage(Descriptor, newFromConfig)
}

func newFromConfig(sc core.StageConfig, deps core.StageDeps) core.PipelineStage {
	cfg, err := core.ParseConfig[CollisionWarningConfig](sc.Params)
	if err != nil {
		// M24: 配置解析失败时记录 warn 日志，回退到默认值
		logger.Warnw("collision_warning stage config parse failed, falling back to defaults",
			"stage", core.StageCollisionWarning, "error", err,
		)
		cfg = &CollisionWarningConfig{
			TTCThreshold:    2.0,
			MinSpeedMs:      0.5,
			AlertLevels:     DefaultAlertLevels(),
			TrackHistoryLen: 5,
		}
	}
	return NewCollisionWarningStage(cfg)
}
