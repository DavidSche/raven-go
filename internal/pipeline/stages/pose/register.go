package pose

import (
	"github.com/DavidSche/raven-go/internal/pipeline/core"
)

// Descriptor — single source of truth for this stage's metadata.
var Descriptor = core.ComponentDescriptor{
	Kind:               core.ComponentStage,
	Name:               core.StagePose,
	Version:            "1.0.0",
	SchemaVersion:      1,
	Label:              "Pose Estimation",
	Description:        "Extracts and analyzes human pose keypoints from detection results",
	Category:           string(core.CategoryProcessing),
	RequiresData:       []core.DataKey{core.DataDetections},
	ProvidesData:       []core.DataKey{core.DataKeypoints},
	ProvidesCapability: []core.CapabilityID{"pose_estimation", "keypoint_detection"},
	ConfigZero:         PoseConfig{},
	Stage:              &core.StageExt{},
}

func init() {
	core.RegisterComponentStage(Descriptor, newFromConfig)
}

func newFromConfig(sc core.StageConfig, deps core.StageDeps) core.PipelineStage {
	cfg, err := core.ParseConfig[PoseConfig](sc.Params)
	if err != nil {
		cfg = &PoseConfig{
			MinConf:         0.25,
			MinKeypointConf: 0.3,
		}
	}
	return NewPoseStage(cfg)
}
