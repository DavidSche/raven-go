// Package anomalyqualification contains the production replay aggregation
// contract for Scenario Qualification Profile v1. It converts immutable
// ground-truth and runtime replay records into Result v1 metrics; it never
// changes thresholds or declares a scenario qualified by itself.
package anomalyqualification

import (
	"time"
)

type ReplayManifest struct {
	SchemaVersion            string    `json:"schema_version"`
	ProfileVersion           string    `json:"profile_version"`
	ProfileSHA256            string    `json:"profile_sha256"`
	ModelArtifactHash        string    `json:"model_artifact_hash"`
	ThresholdVersion         string    `json:"threshold_version"`
	RegionPolicyVersion      string    `json:"region_policy_version"`
	DecisionPolicyVersion    string    `json:"decision_policy_version"`
	ROIPolicyHash            string    `json:"roi_policy_hash"`
	CalibrationContextSHA256 string    `json:"calibration_context_sha256"`
	DataSplit                DataSplit `json:"data_split"`
	ExposureHours            *float64  `json:"exposure_hours"`
}

type ReplayRegion struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

type ReplayContext struct {
	CameraID   string `json:"camera_id"`
	StreamID   string `json:"stream_id"`
	ROIID      string `json:"roi_id"`
	TimeBucket string `json:"time_bucket"`
	Lighting   string `json:"lighting"`
	BatchID    string `json:"batch_id"`
}

type GroundTruthFrame struct {
	FrameID     int64          `json:"frame_id"`
	CaptureTime time.Time      `json:"capture_time"`
	Anomalous   bool           `json:"anomalous"`
	InstanceID  string         `json:"instance_id"`
	AnomalyType string         `json:"anomaly_type"`
	Bucket      string         `json:"bucket"`
	Unseen      bool           `json:"unseen"`
	Regions     []ReplayRegion `json:"regions"`
	Context     ReplayContext  `json:"context"`
}

type RuntimeFrame struct {
	FrameID                 int64          `json:"frame_id"`
	CaptureTime             time.Time      `json:"capture_time"`
	Detected                bool           `json:"detected"`
	Regions                 []ReplayRegion `json:"regions"`
	QueueWaitMS             *float64       `json:"queue_wait_ms"`
	PreprocessMS            *float64       `json:"preprocess_ms"`
	ORTRunMS                *float64       `json:"ort_run_ms"`
	PostprocessMS           *float64       `json:"postprocess_ms"`
	RuleMS                  *float64       `json:"rule_ms"`
	EventMS                 *float64       `json:"event_ms"`
	DetectionMonotonicNS    int64          `json:"detection_monotonic_ns"`
	EventCreatedMonotonicNS int64          `json:"event_created_monotonic_ns"`
	EventID                 string         `json:"event_id"`
	Context                 ReplayContext  `json:"context"`
}

type LatencySummary struct {
	SampleCount int      `json:"sample_count"`
	P50MS       *float64 `json:"p50_ms"`
	P95MS       *float64 `json:"p95_ms"`
	P99MS       *float64 `json:"p99_ms"`
}

type ReplayBucketMetrics struct {
	GroundTruthRecordCount             int64    `json:"ground_truth_record_count"`
	NormalFrameCount                   int64    `json:"normal_frame_count"`
	DetectedNormalFrameCount           int64    `json:"detected_normal_frame_count"`
	AnomalousRecordCount               int64    `json:"anomalous_record_count"`
	DetectedAnomalousFrameCount        int64    `json:"detected_anomalous_frame_count"`
	FalseEventFrameCount               int64    `json:"false_event_frame_count"`
	FalseEventCount                    int64    `json:"false_event_count"`
	NormalRuntimeRegionCount           int64    `json:"normal_runtime_region_count"`
	FalseNormalRegionCount             int64    `json:"false_normal_region_count"`
	NormalFramesWithFalseRegionCount   int64    `json:"normal_frames_with_false_region_count"`
	AnomalyInstanceCount               int64    `json:"anomaly_instance_count"`
	UnseenAnomalyInstanceCount         int64    `json:"unseen_anomaly_instance_count"`
	DetectedUnseenAnomalyInstanceCount int64    `json:"detected_unseen_anomaly_instance_count"`
	ConsecutiveN3InstanceCount         int64    `json:"consecutive_n3_instance_count"`
	ConsecutiveN5InstanceCount         int64    `json:"consecutive_n5_instance_count"`
	NormalAnomalyFrameRate             *float64 `json:"normal_anomaly_frame_rate,omitempty"`
	NormalFramesWithFalseRegionRatio   *float64 `json:"normal_frames_with_false_region_ratio,omitempty"`
	UnseenAnomalyInstanceRecall        *float64 `json:"unseen_anomaly_instance_recall,omitempty"`
	FalseEventsPerHour                 *float64 `json:"false_events_per_hour,omitempty"`
}

type ReplayEvidence struct {
	SchemaVersion       string                                    `json:"schema_version"`
	ProfileVersion      string                                    `json:"profile_version"`
	ProfileSHA256       string                                    `json:"profile_sha256"`
	QualificationSHA256 string                                    `json:"qualification_sha256"`
	RuntimeFramesSHA256 string                                    `json:"runtime_frames_sha256"`
	InputCounts         map[string]int64                          `json:"input_counts"`
	Counters            map[string]int64                          `json:"counters"`
	StageLatencies      map[string]LatencySummary                 `json:"stage_latencies"`
	Buckets             map[string]map[string]ReplayBucketMetrics `json:"buckets"`
	GeneratedAt         time.Time                                 `json:"generated_at"`
}
