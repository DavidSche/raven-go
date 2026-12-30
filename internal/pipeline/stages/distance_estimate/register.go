package distance_estimate

import (
	"github.com/DavidSche/raven-go/internal/pipeline/core"
)

// Descriptor — single source of truth for this stage's metadata.
var Descriptor = core.ComponentDescriptor{
	Kind:               core.ComponentStage,
	Name:               core.StageDistanceEstimate,
	Version:            "1.0.0",
	SchemaVersion:      1,
	Label:              "Distance Estimation",
	Description:        "Estimates object distance using depth map or perspective-aware bounding box scaling",
	Category:           string(core.CategoryAnalytics),
	RequiresData:       []core.DataKey{core.DataTracks, core.DataDetections},
	ProvidesData:       []core.DataKey{core.DataDistance},
	ProvidesCapability: []core.CapabilityID{"distance_estimation", "adas", "depth"},
	ConfigZero:         DistanceEstimateConfig{},
	Stage:              &core.StageExt{},
}

func init() {
	core.RegisterComponentStage(Descriptor, newFromConfig)
}

func newFromConfig(sc core.StageConfig, deps core.StageDeps) core.PipelineStage {
	cfg, err := core.ParseConfig[DistanceEstimateConfig](sc.Params)
	if err != nil {
		cfg = DefaultDistanceEstimateConfig()
	}
	return NewDistanceEstimateStage(cfg)
}
