package types

import (
	"errors"
	"image"
	"time"
)

// DetectionSource identifies the producer semantics of a Detection.
type DetectionSource string

const (
	DetectionSourceDetection DetectionSource = "detection"
	DetectionSourceAnomaly   DetectionSource = "anomaly"
)

// ScoreSemantics identifies the numeric meaning of Detection.Score.
type ScoreSemantics string

const (
	ScoreSemanticsDetectionConfidence ScoreSemantics = "detection_confidence"
	ScoreSemanticsAnomalyPeak         ScoreSemantics = "anomaly_peak"
	ScoreSemanticsMapMax              ScoreSemantics = "map_max"
	ScoreSemanticsModelDefined        ScoreSemantics = "model_defined"
)

// AnomalyProjectionStats are the production-owned region counts.
//
// AnomalySummary.ProjectionStats is the only source of truth in raven-go.
// vision debug statistics remain qualification-only telemetry.
type AnomalyProjectionStats struct {
	DetectedRegionCount  int `json:"detected_region_count,omitempty"`
	ProjectedRegionCount int `json:"projected_region_count,omitempty"`
	FilteredRegionCount  int `json:"filtered_region_count,omitempty"`
}

// AnomalyFrameTimeline separates external source time from Raven process
// monotonic clock. Derived durations are serialized for metrics; source wall
// clock fields are audit/correlation evidence only.
type AnomalyFrameTimeline struct {
	FrameID     int64         `json:"frame_id,omitempty"`
	CaptureTime time.Time     `json:"capture_time,omitempty"`
	StreamPTS   time.Duration `json:"stream_pts,omitempty"`

	FrameReceivedMonotonicNS  int64 `json:"frame_received_monotonic_ns,omitempty"`
	DecodeMonotonicNS         int64 `json:"decode_monotonic_ns,omitempty"`
	EnqueueMonotonicNS        int64 `json:"enqueue_monotonic_ns,omitempty"`
	InferenceStartMonotonicNS int64 `json:"inference_start_monotonic_ns,omitempty"`
	InferenceEndMonotonicNS   int64 `json:"inference_end_monotonic_ns,omitempty"`
	DecisionMonotonicNS       int64 `json:"decision_monotonic_ns,omitempty"`
	EventCreatedMonotonicNS   int64 `json:"event_created_monotonic_ns,omitempty"`

	DecodeLatencyMS   *float64 `json:"decode_latency_ms,omitempty"`
	DecodeToEnqueueMS *float64 `json:"decode_to_enqueue_ms,omitempty"`
	QueueWaitMS       *float64 `json:"queue_wait_ms,omitempty"`
	PreprocessMS      *float64 `json:"preprocess_ms,omitempty"`
	ORTRunMS          *float64 `json:"ort_run_ms,omitempty"`
	PostprocessMS     *float64 `json:"postprocess_ms,omitempty"`
	DecisionMS        *float64 `json:"decision_ms,omitempty"`
	EventMS           *float64 `json:"event_ms,omitempty"`
	SourceAgeMS       *float64 `json:"source_age_ms,omitempty"`
}

// AnomalySummary is the frame-level anomaly semantic carrier.
//
// AnomalyMap dimensions are MapWidth x MapHeight, which is the actual
// transmitted map size. MapSourceWidth/Height describe the ONNX map before
// downsampling. Regions are represented by compatibility Detections only.
type AnomalySummary struct {
	Score                 float32                `json:"score"`
	ScoreSemantics        ScoreSemantics         `json:"score_semantics"`
	IsAnomalous           bool                   `json:"is_anomalous"`
	Threshold             float32                `json:"threshold,omitempty"`
	ThresholdVersion      string                 `json:"threshold_version,omitempty"`
	ModelArtifactHash     string                 `json:"model_artifact_hash,omitempty"`
	DeploymentBindingID   string                 `json:"deployment_binding_id,omitempty"`
	RegionPolicyVersion   string                 `json:"region_policy_version,omitempty"`
	DecisionPolicyVersion string                 `json:"decision_policy_version,omitempty"`
	ObserveOnly           bool                   `json:"observe_only,omitempty"`
	RegionCount           int                    `json:"region_count,omitempty"`
	ProjectionStats       AnomalyProjectionStats `json:"projection_stats,omitempty"`
	MapWidth              int                    `json:"map_width,omitempty"`
	MapHeight             int                    `json:"map_height,omitempty"`
	MapSourceWidth        int                    `json:"map_source_width,omitempty"`
	MapSourceHeight       int                    `json:"map_source_height,omitempty"`
	MapDownsample         int                    `json:"map_downsample,omitempty"`
	// AnomalyMap is an internal runtime artifact; it is excluded from generic
	// JSON serialization. Only the anomaly_overlay stage's explicit rendering
	// contract (AnomalyOverlayResult) forwards it to the client data contract.
	AnomalyMap []float32            `json:"-"`
	Timeline   AnomalyFrameTimeline `json:"timeline,omitempty"`
}

// AnomalyTaskContext carries the explicit deployment context required by
// anomaly inference. Empty CameraID/LightingProfile/Environment are allowed
// only when the model context policy declares observe mode.
type AnomalyTaskContext struct {
	DeploymentBindingID string
	CameraID            string
	StreamID            string
	CaptureResolution   image.Point
	DecodedResolution   image.Point
	ROIResolution       image.Point
	ROIPolicyHash       string
	ROIPolicyVersion    string
	LightingProfile     string
	Environment         string
}

// AnomalyTaskRequest is the only admission path for production anomaly
// inference. It is assembled at pipeline boundaries and never populated by
// the inference worker from image bounds or stale per-channel state.
type AnomalyTaskRequest struct {
	ChannelID                string
	FrameID                  int64
	ModelKey                 string
	Image                    image.Image
	CaptureTime              time.Time
	StreamPTS                time.Duration
	FrameReceivedAt          time.Time
	DecodedAt                time.Time
	FrameReceivedMonotonicNS int64
	DecodeMonotonicNS        int64
	IsROI                    bool
	ROIOffset                image.Point
	Context                  AnomalyTaskContext
}

// ErrAnomalyDirectPredictUnsupported is returned by every direct-predict path
// when the target model is an anomaly model. Use SubmitAnomalyTask instead.
var ErrAnomalyDirectPredictUnsupported = errors.New("anomaly direct prediction is unsupported: use SubmitAnomalyTask with a complete runtime context")
