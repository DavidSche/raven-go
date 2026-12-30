package lane_detect

import (
	"github.com/DavidSche/raven-go/internal/pipeline/core"
)

// Descriptor — single source of truth for this stage's metadata.
var Descriptor = core.ComponentDescriptor{
	Kind:               core.ComponentStage,
	Name:               core.StageLaneDetect,
	Version:            "1.0.0",
	SchemaVersion:      1,
	Label:              "Lane Departure Detection",
	Description:        "Detects lane line intersection with a sensor zone polygon and determines departure direction (left/right)",
	Category:           string(core.CategoryAnalytics),
	RequiresData:       []core.DataKey{core.DataDetections, core.DataMasks},
	ProvidesData:       []core.DataKey{core.DataLaneDeparture},
	ProvidesCapability: []core.CapabilityID{"lane_detection", "departure_warning", "adas"},
	ConfigZero:         LaneDetectConfig{},
	Stage:              &core.StageExt{},
}

func init() {
	core.RegisterComponentStage(Descriptor, newFromConfig)
}

func newFromConfig(sc core.StageConfig, deps core.StageDeps) core.PipelineStage {
	cfg, err := core.ParseConfig[LaneDetectConfig](sc.Params)
	if err != nil {
		cfg = DefaultLaneDetectConfig()
	}
	return NewLaneDetectStage(cfg)
}
