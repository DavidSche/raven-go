package class_counter

import (
	"github.com/DavidSche/raven-go/internal/pipeline/core"
)

// Descriptor — single source of truth for this stage's metadata.
var Descriptor = core.ComponentDescriptor{
	Kind:               core.ComponentStage,
	Name:               core.StageClassCounter,
	Version:            "1.0.0",
	SchemaVersion:      1,
	Label:              "Class Counter",
	Description:        "Counts detections by class label with optional time window and confidence filtering",
	Category:           string(core.CategoryAnalytics),
	RequiresData:       []core.DataKey{core.DataDetections},
	ProvidesData:       []core.DataKey{core.DataClassCounts},
	ProvidesCapability: []core.CapabilityID{"counting", "classification"},
	ConfigZero:         ClassCounterConfig{},
	Stage:              &core.StageExt{},
}

func init() {
	core.RegisterComponentStage(Descriptor, newFromConfig)
}

func newFromConfig(sc core.StageConfig, deps core.StageDeps) core.PipelineStage {
	cfg, err := core.ParseConfig[ClassCounterConfig](sc.Params)
	if err != nil {
		cfg = &ClassCounterConfig{
			ClassLabels: []string{},
			WindowMs:    0,
			MinConf:     0.25,
		}
	}
	return NewClassCounterStage(cfg)
}
