package density_estimator

import (
	"github.com/DavidSche/raven-go/internal/pipeline/core"
)

// Descriptor — single source of truth for this stage's metadata.
var Descriptor = core.ComponentDescriptor{
	Kind:               core.ComponentStage,
	Name:               core.StageDensityEstimator,
	Version:            "1.0.0",
	SchemaVersion:      1,
	Label:              "Density Estimator",
	Description:        "Estimates detection density using grid-based spatial analysis with crowding level classification",
	Category:           string(core.CategoryAnalytics),
	RequiresData:       []core.DataKey{core.DataDetections},
	ProvidesData:       []core.DataKey{core.DataDensity},
	ProvidesCapability: []core.CapabilityID{"density_estimation", "crowd_analysis"},
	ConfigZero:         DensityEstimatorConfig{},
	Stage:              &core.StageExt{},
}

func init() {
	core.RegisterComponentStage(Descriptor, newFromConfig)
}

func newFromConfig(sc core.StageConfig, deps core.StageDeps) core.PipelineStage {
	cfg, err := core.ParseConfig[DensityEstimatorConfig](sc.Params)
	if err != nil {
		cfg = &DensityEstimatorConfig{
			GridSize:  8,
			Threshold: 0.5,
			MinConf:   0.25,
		}
	}
	return NewDensityEstimatorStage(cfg)
}
