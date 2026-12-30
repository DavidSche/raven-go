package dwell_time

import (
	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/logger"
)

// Descriptor — single source of truth for this stage's metadata.
var Descriptor = core.ComponentDescriptor{
	Kind:               core.ComponentStage,
	Name:               core.StageDwellTime,
	Version:            "1.0.0",
	SchemaVersion:      1,
	Label:              "Dwell Time",
	Description:        "Computes per-track dwell duration inside ROI with configurable threshold and reset-on-exit",
	Category:           string(core.CategoryAnalytics),
	RequiresData:       []core.DataKey{core.DataDetections},
	ProvidesData:       []core.DataKey{core.DataDwellTime},
	ProvidesCapability: []core.CapabilityID{"dwell_time", "temporal_analytics"},
	ConfigZero:         DwellTimeConfig{},
	Stage:              &core.StageExt{},
}

func init() {
	core.RegisterComponentStage(Descriptor, newFromConfig)
}

func newFromConfig(sc core.StageConfig, deps core.StageDeps) core.PipelineStage {
	cfg, err := core.ParseConfig[DwellTimeConfig](sc.Params)
	if err != nil {
		// M24: 配置解析失败时记录 warn 日志，回退到默认值
		logger.Warnw("dwell_time stage config parse failed, falling back to defaults",
			"stage", core.StageDwellTime, "error", err,
		)
		cfg = &DwellTimeConfig{
			ThresholdMs: 5000,
			MaxTracks:   256,
			ResetOnExit: true,
		}
	}
	return NewDwellTimeStage(cfg)
}
