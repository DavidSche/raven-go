package mask_analyzer

import (
	"github.com/DavidSche/raven-go/internal/pipeline/core"
)

// Descriptor — single source of truth for this stage's metadata.
var Descriptor = core.ComponentDescriptor{
	Kind:               core.ComponentStage,
	Name:               core.StageMaskAnalyzer,
	Version:            "1.0.0",
	SchemaVersion:      1,
	Label:              "Mask Analyzer",
	Description:        "Analyzes segmentation mask area ratio with consecutive frame validation",
	Category:           string(core.CategoryAnalytics),
	RequiresData:       []core.DataKey{core.DataDetections, core.DataMasks},
	ProvidesData:       []core.DataKey{core.DataMaskMetrics},
	ProvidesCapability: []core.CapabilityID{"segmentation_analysis", "fire_detection", "anomaly_detection"},
	ConfigZero:         MaskAnalyzerConfig{},
	Stage:              &core.StageExt{},
}

func init() {
	core.RegisterComponentStage(Descriptor, newFromConfig)
}

func newFromConfig(sc core.StageConfig, deps core.StageDeps) core.PipelineStage {
	cfg, err := core.ParseConfig[MaskAnalyzerConfig](sc.Params)
	if err != nil {
		cfg = DefaultMaskAnalyzerConfig()
	}
	return NewMaskAnalyzerStage(cfg)
}
