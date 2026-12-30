package stages

import (
	"errors"
	"slices"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

// AnomalyOverlayConfig selects which real anomaly frames are exposed to the
// client data contract. It never changes model inference or thresholds.
type AnomalyOverlayConfig struct {
	MaxMapPixels  int     `json:"max_map_pixels" title:"Max map pixels" desc:"Drop the forwarded anomaly map above this element count (0 uses default 4096)" default:"4096" minimum:"0"`
	Alpha         float64 `json:"alpha" title:"Opacity" desc:"Client heatmap opacity" default:"0.4" minimum:"0" maximum:"1" raven_step:"0.05"`
	Colormap      string  `json:"colormap" title:"Colormap" desc:"Pseudocolor map" enum:"jet" default:"jet"`
	OnlyAnomalous bool    `json:"only_anomalous" title:"Only Anomalous" desc:"Forward only frames above the calibrated threshold" default:"true"`
}

// AnomalyOverlayResult is the client-facing semantic carrier. The anomaly map
// retains its transmitted dimensions; frontend rendering scales it to the
// current video frame and draws the threshold as a read-only reference.
type AnomalyOverlayResult struct {
	Score                 float32       `json:"score"`
	IsAnomalous           bool          `json:"is_anomalous"`
	Threshold             float32       `json:"threshold,omitempty"`
	ThresholdVersion      string        `json:"threshold_version,omitempty"`
	ModelArtifactHash     string        `json:"model_artifact_hash,omitempty"`
	DeploymentBindingID   string        `json:"deployment_binding_id,omitempty"`
	RegionPolicyVersion   string        `json:"region_policy_version,omitempty"`
	DecisionPolicyVersion string        `json:"decision_policy_version,omitempty"`
	MapWidth              int           `json:"map_width,omitempty"`
	MapHeight             int           `json:"map_height,omitempty"`
	MapSourceWidth        int           `json:"map_source_width,omitempty"`
	MapSourceHeight       int           `json:"map_source_height,omitempty"`
	MapDownsample         int           `json:"map_downsample,omitempty"`
	AnomalyMap            []float32     `json:"anomaly_map,omitempty"`
	Timestamp             time.Time     `json:"timestamp"`
	FrameID               int64         `json:"frame_id"`
	StreamPTS             time.Duration `json:"stream_pts"`
	Colormap              string        `json:"colormap"`
	Alpha                 float64       `json:"alpha"`
	OnlyAnomalous         bool          `json:"only_anomalous"`
}

var ErrInvalidAnomalyOverlayConfig = errors.New("invalid anomaly overlay config")

// maxOverlayMapPixels bounds the client-facing anomaly map contract so a
// misconfigured or malicious max_map_pixels cannot bypass the overlay size
// limit and flood the client data contract.
const maxOverlayMapPixels = 65536

type AnomalyOverlayStage struct {
	Cfg AnomalyOverlayConfig
}

func NewAnomalyOverlayStage(cfg *AnomalyOverlayConfig) (*AnomalyOverlayStage, error) {
	if cfg == nil {
		cfg = &AnomalyOverlayConfig{MaxMapPixels: 4096, Alpha: 0.4, Colormap: "jet", OnlyAnomalous: true}
	}
	if cfg.Colormap != "jet" {
		return nil, ErrInvalidAnomalyOverlayConfig
	}
	if cfg.Alpha < 0 || cfg.Alpha > 1 {
		return nil, ErrInvalidAnomalyOverlayConfig
	}
	if cfg.MaxMapPixels <= 0 {
		cfg.MaxMapPixels = 4096
	}
	if cfg.MaxMapPixels > maxOverlayMapPixels {
		return nil, ErrInvalidAnomalyOverlayConfig
	}
	return &AnomalyOverlayStage{Cfg: *cfg}, nil
}

func (s *AnomalyOverlayStage) Name() string { return core.StageAnomalyOverlay }

func (s *AnomalyOverlayStage) ShouldProcess(ctx *core.PipelineContext) bool {
	return ctx != nil && ctx.Result != nil && ctx.Result.Anomaly != nil
}

func (s *AnomalyOverlayStage) Process(ctx *core.PipelineContext) error {
	summary := ctx.Result.Anomaly
	if summary == nil {
		return nil
	}
	if s.Cfg.OnlyAnomalous && !summary.IsAnomalous {
		return nil
	}

	out := &AnomalyOverlayResult{
		Score:                 summary.Score,
		IsAnomalous:           summary.IsAnomalous,
		Threshold:             summary.Threshold,
		ThresholdVersion:      summary.ThresholdVersion,
		ModelArtifactHash:     summary.ModelArtifactHash,
		DeploymentBindingID:   summary.DeploymentBindingID,
		RegionPolicyVersion:   summary.RegionPolicyVersion,
		DecisionPolicyVersion: summary.DecisionPolicyVersion,
		MapWidth:              summary.MapWidth,
		MapHeight:             summary.MapHeight,
		MapSourceWidth:        summary.MapSourceWidth,
		MapSourceHeight:       summary.MapSourceHeight,
		MapDownsample:         summary.MapDownsample,
		Timestamp:             ctx.Timestamp,
		FrameID:               ctx.FrameID,
		StreamPTS:             ctx.StreamPTS,
		Colormap:              s.Cfg.Colormap,
		Alpha:                 s.Cfg.Alpha,
		OnlyAnomalous:         s.Cfg.OnlyAnomalous,
	}
	// Enforce the explicit overlay contract's size limit; oversized maps are
	// dropped from the rendering payload but identity metadata still forwards.
	mapDimensionConsistent := summary.MapWidth <= 0 || summary.MapHeight <= 0 ||
		len(summary.AnomalyMap) == summary.MapWidth*summary.MapHeight
	if mapDimensionConsistent && len(summary.AnomalyMap) <= s.Cfg.MaxMapPixels {
		// The rendering payload can outlive the pooled InferenceResult in a
		// WebRTC display buffer. Keep it independent from Release's in-place map
		// cleanup so a queued sender never races against pool reset.
		out.AnomalyMap = slices.Clone(summary.AnomalyMap)
	}
	core.SetStageData[types.AnomalySummary](ctx, string(core.DataAnomaly), summary)
	// Keep the anomaly-specific rendering contract separate so video overlays
	// do not depend on a generic heatmap grid shape.
	core.SetStageData(ctx, core.StageAnomalyOverlay, out)
	return nil
}
