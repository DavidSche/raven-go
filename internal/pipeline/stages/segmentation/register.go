package segmentation

import (
	"github.com/DavidSche/raven-go/internal/pipeline/core"
)

// Descriptor — single source of truth for this stage's metadata.
var Descriptor = core.ComponentDescriptor{
	Kind:               core.ComponentStage,
	Name:               core.StageSegmentation,
	Version:            "1.0.0",
	SchemaVersion:      1,
	Label:              "Segmentation",
	Description:        "Extracts and analyzes instance segmentation masks from detection results",
	Category:           string(core.CategoryProcessing),
	RequiresData:       []core.DataKey{core.DataDetections},
	ProvidesData:       []core.DataKey{core.DataMasks},
	ProvidesCapability: []core.CapabilityID{"segmentation", "mask_analysis"},
	ConfigZero:         SegmentationConfig{},
	Stage:              &core.StageExt{},
}

func init() {
	core.RegisterComponentStage(Descriptor, newFromConfig)
}

func newFromConfig(sc core.StageConfig, deps core.StageDeps) core.PipelineStage {
	cfg, err := core.ParseConfig[SegmentationConfig](sc.Params)
	if err != nil {
		cfg = &SegmentationConfig{
			MinConf:     0.25,
			MinMaskArea: 100,
		}
	}
	return NewSegmentationStage(cfg)
}
