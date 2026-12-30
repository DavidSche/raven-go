package heatmap

import (
	"github.com/DavidSche/raven-go/internal/pipeline/core"
)

// Descriptor — single source of truth for this stage's metadata.
var Descriptor = core.ComponentDescriptor{
	Kind:               core.ComponentStage,
	Name:               core.StageHeatmap,
	Version:            "1.0.0",
	SchemaVersion:      1,
	Label:              "Heatmap",
	Description:        "Generates cumulative heatmap from detection/track positions with exponential decay and Gaussian smoothing",
	Category:           string(core.CategoryAnalytics),
	RequiresData:       []core.DataKey{core.DataDetections},
	ProvidesData:       []core.DataKey{core.DataHeatmap},
	ProvidesCapability: []core.CapabilityID{"heatmap", "spatial_analysis"},
	ConfigZero:         HeatmapConfig{},
	Stage:              &core.StageExt{},
}

func init() {
	core.RegisterComponentStage(Descriptor, newFromConfig)
}

func newFromConfig(sc core.StageConfig, deps core.StageDeps) core.PipelineStage {
	cfg, err := core.ParseConfig[HeatmapConfig](sc.Params)
	if err != nil {
		cfg = &HeatmapConfig{
			Resolution: 64,
			DecayAlpha: 0.95,
			Sigma:      2.0,
			MinConf:    0.25,
			UseTracks:  true,
		}
	}
	return NewHeatmapStage(cfg)
}
