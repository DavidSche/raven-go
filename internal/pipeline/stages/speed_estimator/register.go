package speed_estimator

import (
	"github.com/DavidSche/raven-go/internal/pipeline/core"
)

// Descriptor — single source of truth for this stage's metadata.
// Go Struct → ComponentDescriptor → Catalog → API
var Descriptor = core.ComponentDescriptor{
	Kind:               core.ComponentStage,
	Name:               core.StageSpeedEstimator,
	Version:            "1.0.0",
	SchemaVersion:      1,
	Label:              "Speed Estimator",
	Description:        "Estimates object speed from pixel displacement using MPP calibration",
	Category:           string(core.CategoryAnalytics),
	RequiresData:       []core.DataKey{core.DataTracks},
	ProvidesData:       []core.DataKey{core.DataSpeed},
	ProvidesCapability: []core.CapabilityID{"tracking", "speed_estimation"},
	ConfigZero:         SpeedEstimatorConfig{},
	Stage:              &core.StageExt{},
}

func init() {
	core.RegisterComponentStage(Descriptor, newFromConfig)
}

// newFromConfig creates a SpeedEstimatorStage from StageConfig.
func newFromConfig(sc core.StageConfig, deps core.StageDeps) core.PipelineStage {
	cfg, err := core.ParseConfig[SpeedEstimatorConfig](sc.Params)
	if err != nil {
		cfg = DefaultSpeedEstimatorConfig()
	}
	return NewSpeedEstimatorStage(cfg)
}
