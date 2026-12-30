package homography

import (
	"github.com/DavidSche/raven-go/internal/pipeline/core"
)

// Descriptor — single source of truth for this stage's metadata.
var Descriptor = core.ComponentDescriptor{
	Kind:               core.ComponentStage,
	Name:               core.StageHomography,
	Version:            "1.0.0",
	SchemaVersion:      1,
	Label:              "Homography Projection",
	Description:        "Projects pixel coordinates to real-world coordinates using homography matrix",
	Category:           string(core.CategoryAnalytics),
	RequiresData:       []core.DataKey{core.DataTracks},
	ProvidesData:       []core.DataKey{core.DataWorldPositions},
	ProvidesCapability: []core.CapabilityID{"coordinate_projection", "topview"},
	ConfigZero:         HomographyConfig{},
	Stage:              &core.StageExt{},
}

func init() {
	core.RegisterComponentStage(Descriptor, newFromConfig)
}

func newFromConfig(sc core.StageConfig, deps core.StageDeps) core.PipelineStage {
	cfg, err := core.ParseConfig[HomographyConfig](sc.Params)
	if err != nil {
		cfg = DefaultHomographyConfig()
	}
	return NewHomographyStage(cfg)
}
