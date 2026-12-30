package anomalyqualification

import (
	"fmt"
)

type Comparison struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Actual    any    `json:"actual"`
	Threshold any    `json:"threshold,omitempty"`
	Operation string `json:"operation"`
	Pass      bool   `json:"pass"`
}

type Report struct {
	SchemaVersion  string       `json:"schema_version"`
	ProfileVersion string       `json:"profile_version"`
	ProfileSHA256  string       `json:"profile_sha256"`
	Status         string       `json:"status"`
	Comparisons    []Comparison `json:"comparisons"`
	FailureReasons []string     `json:"failure_reasons"`
}

func (p *Profile) Evaluate(result *Result, profileSHA256 string) (*Report, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	if result == nil {
		return nil, fmt.Errorf("qualification result is required")
	}
	if err := result.Validate(); err != nil {
		return nil, err
	}

	comparisons := make([]Comparison, 0)
	addNumeric(&comparisons, "exposure_hours", result.ExposureHours, p.MinimumExposureHours, ">=")
	addInt(&comparisons, "normal_frames", result.ActualSamples.NormalFrames, p.MinimumSamples.NormalFrames, ">=")
	addInt(&comparisons, "anomaly_instances", result.ActualSamples.AnomalyInstances, p.MinimumSamples.AnomalyInstances, ">=")
	addInt(&comparisons, "unseen_anomaly_instances", result.ActualSamples.UnseenAnomalyInstances, p.MinimumSamples.UnseenAnomalyInstances, ">=")

	addNumeric(&comparisons, "false_alarms_per_hour", result.FalseAlarmsPerHour, p.FalseAlarmsPerHourMax, "<=")
	addNumeric(&comparisons, "normal_anomaly_frame_rate", result.NormalAnomalyFrameRate, p.NormalAnomalyFrameRateMax, "<=")
	addNumeric(&comparisons, "unseen_anomaly_instance_recall", result.UnseenAnomalyInstanceRecall, p.UnseenAnomalyInstanceRecallMin, ">=")
	addNumeric(&comparisons, "unseen_anomaly_frame_recall", result.UnseenAnomalyFrameRecall, p.UnseenAnomalyFrameRecallMin, ">=")
	addNumeric(&comparisons, "consecutive_detection_rate_n3", result.ConsecutiveDetectionRate.N3Min, p.ConsecutiveDetectionRate.N3Min, ">=")
	addNumeric(&comparisons, "consecutive_detection_rate_n5", result.ConsecutiveDetectionRate.N5Min, p.ConsecutiveDetectionRate.N5Min, ">=")

	addNumeric(&comparisons, "queue_wait_latency_ms_p95", result.QueueWaitLatencyMS.P95MS, p.QueueWaitLatencyMS.P95Max, "<=")
	addNumeric(&comparisons, "queue_wait_latency_ms_p99", result.QueueWaitLatencyMS.P99MS, p.QueueWaitLatencyMS.P99Max, "<=")
	addNumeric(&comparisons, "detection_to_event_latency_ms_p95", result.DetectionToEventLatencyMS.P95MS, p.DetectionToEventLatencyMS.P95Max, "<=")
	addNumeric(&comparisons, "detection_to_event_latency_ms_p99", result.DetectionToEventLatencyMS.P99MS, p.DetectionToEventLatencyMS.P99Max, "<=")
	addNumeric(&comparisons, "first_detection_latency_ms_p95", result.FirstDetectionLatencyMS.P95MS, p.FirstDetectionLatencyMS.P95Max, "<=")
	addNumeric(&comparisons, "first_detection_latency_ms_p99", result.FirstDetectionLatencyMS.P99MS, p.FirstDetectionLatencyMS.P99Max, "<=")
	addNumeric(&comparisons, "first_event_latency_ms_p95", result.FirstEventLatencyMS.P95MS, p.FirstEventLatencyMS.P95Max, "<=")
	addNumeric(&comparisons, "first_event_latency_ms_p99", result.FirstEventLatencyMS.P99MS, p.FirstEventLatencyMS.P99Max, "<=")

	addNumeric(&comparisons, "missed_anomaly_duration_ms", result.MissedAnomalyDurationMS, p.MissedAnomalyDurationMSMax, "<=")
	addNumeric(&comparisons, "region_without_image_anomaly_rate", result.RegionWithoutImageAnomalyRate, p.RegionWithoutImageAnomalyRateMax, "<=")
	addNumeric(&comparisons, "localization_iou_03_rate", result.Localization.IoU03Rate, p.Localization.IoU03Min, ">=")
	addNumeric(&comparisons, "localization_iou_05_rate", result.Localization.IoU05Rate, p.Localization.IoU05Min, ">=")

	comparisons = append(comparisons, Comparison{
		Name:      "profile_sha256",
		Kind:      "identity",
		Actual:    result.ProfileSHA256,
		Threshold: profileSHA256,
		Operation: "==",
		Pass:      result.ProfileSHA256 == profileSHA256,
	})
	comparisons = append(comparisons, Comparison{
		Name:      "profile_version",
		Kind:      "identity",
		Actual:    result.ProfileVersion,
		Threshold: p.ProfileVersion,
		Operation: "==",
		Pass:      result.ProfileVersion == p.ProfileVersion,
	})

	if p.Identity != nil {
		comparisons = append(comparisons,
			identityComparison("model_artifact_hash", result.ModelArtifactHash, p.Identity.ModelArtifactHash),
			identityComparison("threshold_version", result.ThresholdVersion, p.Identity.ThresholdVersion),
			identityComparison("region_policy_version", result.RegionPolicyVersion, p.Identity.RegionPolicyVersion),
			identityComparison("decision_policy_version", result.DecisionPolicyVersion, p.Identity.DecisionPolicyVersion),
			identityComparison("roi_policy_hash", result.ROIPolicyHash, p.Identity.ROIPolicyHash),
			identityComparison("calibration_context_sha256", result.CalibrationContextSHA256, p.Identity.CalibrationContextSHA256),
		)
	}

	reasons := make([]string, 0)
	for _, comparison := range comparisons {
		if !comparison.Pass {
			reasons = append(reasons, fmt.Sprintf("%s failed %s check", comparison.Name, comparison.Operation))
		}
	}

	status := "PASS"
	if len(reasons) != 0 {
		status = "FAIL"
	}
	return &Report{
		SchemaVersion:  ReportSchema,
		ProfileVersion: p.ProfileVersion,
		ProfileSHA256:  profileSHA256,
		Status:         status,
		Comparisons:    comparisons,
		FailureReasons: reasons,
	}, nil
}

func addNumeric(comparisons *[]Comparison, name string, actual, threshold *float64, operation string) {
	pass := false
	switch operation {
	case "<=":
		pass = actual != nil && threshold != nil && *actual <= *threshold
	case ">=":
		pass = actual != nil && threshold != nil && *actual >= *threshold
	}
	*comparisons = append(*comparisons, Comparison{
		Name:      name,
		Kind:      "numeric",
		Actual:    actual,
		Threshold: threshold,
		Operation: operation,
		Pass:      pass,
	})
}

func addInt(comparisons *[]Comparison, name string, actual, threshold *int64, operation string) {
	pass := false
	switch operation {
	case "<=":
		pass = actual != nil && threshold != nil && *actual <= *threshold
	case ">=":
		pass = actual != nil && threshold != nil && *actual >= *threshold
	}
	*comparisons = append(*comparisons, Comparison{
		Name:      name,
		Kind:      "integer",
		Actual:    actual,
		Threshold: threshold,
		Operation: operation,
		Pass:      pass,
	})
}

func identityComparison(name, actual, expected string) Comparison {
	return Comparison{
		Name:      name,
		Kind:      "identity",
		Actual:    actual,
		Threshold: expected,
		Operation: "==",
		Pass:      actual == expected,
	}
}
