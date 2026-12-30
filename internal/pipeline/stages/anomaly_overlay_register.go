package stages

import (
	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/logger"
)

var AnomalyOverlayDescriptor = core.ComponentDescriptor{
	Kind:               core.ComponentStage,
	Name:               core.StageAnomalyOverlay,
	Version:            "1.0.0",
	SchemaVersion:      1,
	Label:              "Anomaly Overlay",
	Description:        "Publishes the calibrated anomaly image/map contract for client-side anomaly heatmap rendering",
	Category:           string(core.CategoryOutput),
	RequiresData:       []core.DataKey{core.DataAnomaly},
	ProvidesData:       []core.DataKey{core.DataAnomaly},
	ProvidesCapability: []core.CapabilityID{"anomaly_heatmap", "anomaly_rendering"},
	ConfigZero:         AnomalyOverlayConfig{},
	Stage:              &core.StageExt{},
}

func init() {
	core.RegisterComponentStage(AnomalyOverlayDescriptor, newAnomalyOverlayFromConfig)
}

func newAnomalyOverlayFromConfig(sc core.StageConfig, deps core.StageDeps) core.PipelineStage {
	cfg, err := core.ParseConfig[AnomalyOverlayConfig](sc.Params)
	if err != nil {
		logger.Warnw("anomaly overlay stage config parse failed, falling back to defaults",
			"stage", core.StageAnomalyOverlay, "error", err,
		)
		cfg = &AnomalyOverlayConfig{Alpha: 0.4, Colormap: "jet", OnlyAnomalous: true}
	}
	stage, err := NewAnomalyOverlayStage(cfg)
	if err != nil {
		logger.Warnw("anomaly overlay stage config invalid, returning disabled stage",
			"stage", core.StageAnomalyOverlay, "error", err,
		)
		return &disabledStage{name: core.StageAnomalyOverlay}
	}
	return stage
}
