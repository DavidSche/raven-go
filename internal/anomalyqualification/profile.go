// Package anomalyqualification validates M4.5 Scenario Qualification Profile
// contracts and compares immutable qualification results against them.
package anomalyqualification

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"regexp"
)

const (
	ProfileSchema = "anomaly-qualification-profile-v1"
	ResultSchema  = "anomaly-qualification-result-v1"
	ReportSchema  = "anomaly-qualification-report-v1"
)

var sha256Pattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

type MinimumSamples struct {
	NormalFrames           *int64 `json:"normal_frames"`
	AnomalyInstances       *int64 `json:"anomaly_instances"`
	UnseenAnomalyInstances *int64 `json:"unseen_anomaly_instances"`
}

type LatencyThreshold struct {
	P95Max *float64 `json:"p95_max"`
	P99Max *float64 `json:"p99_max"`
}

type ConsecutiveDetectionThreshold struct {
	N3Min *float64 `json:"n3_min"`
	N5Min *float64 `json:"n5_min"`
}

type LocalizationThreshold struct {
	IoU03Min *float64 `json:"iou_03_min"`
	IoU05Min *float64 `json:"iou_05_min"`
}

type IdentityProfile struct {
	ModelArtifactHash        string `json:"model_artifact_hash"`
	ThresholdVersion         string `json:"threshold_version"`
	RegionPolicyVersion      string `json:"region_policy_version"`
	DecisionPolicyVersion    string `json:"decision_policy_version"`
	ROIPolicyHash            string `json:"roi_policy_hash"`
	CalibrationContextSHA256 string `json:"calibration_context_sha256"`
}

type Profile struct {
	ExampleOnly                      *bool                          `json:"example_only,omitempty"`
	SchemaVersion                    string                         `json:"schema_version"`
	ProfileVersion                   string                         `json:"profile_version"`
	MinimumExposureHours             *float64                       `json:"minimum_exposure_hours"`
	MinimumSamples                   *MinimumSamples                `json:"minimum_samples"`
	FalseAlarmsPerHourMax            *float64                       `json:"false_alarms_per_hour_max"`
	NormalAnomalyFrameRateMax        *float64                       `json:"normal_anomaly_frame_rate_max"`
	UnseenAnomalyInstanceRecallMin   *float64                       `json:"unseen_anomaly_instance_recall_min"`
	UnseenAnomalyFrameRecallMin      *float64                       `json:"unseen_anomaly_frame_recall_min"`
	ConsecutiveDetectionRate         *ConsecutiveDetectionThreshold `json:"consecutive_detection_rate"`
	QueueWaitLatencyMS               *LatencyThreshold              `json:"queue_wait_latency_ms"`
	DetectionToEventLatencyMS        *LatencyThreshold              `json:"detection_to_event_latency_ms"`
	FirstDetectionLatencyMS          *LatencyThreshold              `json:"first_detection_latency_ms"`
	FirstEventLatencyMS              *LatencyThreshold              `json:"first_event_latency_ms"`
	MissedAnomalyDurationMSMax       *float64                       `json:"missed_anomaly_duration_ms_max"`
	RegionWithoutImageAnomalyRateMax *float64                       `json:"region_without_image_anomaly_rate_max"`
	Localization                     *LocalizationThreshold         `json:"localization"`
	Identity                         *IdentityProfile               `json:"identity,omitempty"`
}

type DataSplit struct {
	TrainingFingerprint      string `json:"training_fingerprint"`
	CalibrationFingerprint   string `json:"calibration_fingerprint"`
	QualificationFingerprint string `json:"qualification_fingerprint"`
}

type FailureSample struct {
	InstanceID  string `json:"instance_id"`
	AnomalyType string `json:"anomaly_type"`
	Bucket      string `json:"bucket"`
	Reason      string `json:"reason"`
}

type Result struct {
	SchemaVersion                 string                        `json:"schema_version"`
	ProfileVersion                string                        `json:"profile_version"`
	ProfileSHA256                 string                        `json:"profile_sha256"`
	ModelArtifactHash             string                        `json:"model_artifact_hash"`
	ThresholdVersion              string                        `json:"threshold_version"`
	RegionPolicyVersion           string                        `json:"region_policy_version"`
	DecisionPolicyVersion         string                        `json:"decision_policy_version"`
	ROIPolicyHash                 string                        `json:"roi_policy_hash"`
	CalibrationContextSHA256      string                        `json:"calibration_context_sha256"`
	DataSplit                     DataSplit                     `json:"data_split"`
	ExposureHours                 *float64                      `json:"exposure_hours"`
	ActualSamples                 MinimumSamples                `json:"actual_samples"`
	FalseAlarmsPerHour            *float64                      `json:"false_alarms_per_hour"`
	NormalAnomalyFrameRate        *float64                      `json:"normal_anomaly_frame_rate"`
	UnseenAnomalyInstanceRecall   *float64                      `json:"unseen_anomaly_instance_recall"`
	UnseenAnomalyFrameRecall      *float64                      `json:"unseen_anomaly_frame_recall"`
	ConsecutiveDetectionRate      ConsecutiveDetectionThreshold `json:"consecutive_detection_rate"`
	QueueWaitLatencyMS            LatencyResult                 `json:"queue_wait_latency_ms"`
	DetectionToEventLatencyMS     LatencyResult                 `json:"detection_to_event_latency_ms"`
	FirstDetectionLatencyMS       LatencyResult                 `json:"first_detection_latency_ms"`
	FirstEventLatencyMS           LatencyResult                 `json:"first_event_latency_ms"`
	MissedAnomalyDurationMS       *float64                      `json:"missed_anomaly_duration_ms"`
	RegionWithoutImageAnomalyRate *float64                      `json:"region_without_image_anomaly_rate"`
	Localization                  LocalizationResult            `json:"localization"`
	FailureSamples                *[]FailureSample              `json:"failure_samples"`
}

type LatencyResult struct {
	P95MS *float64 `json:"p95_ms"`
	P99MS *float64 `json:"p99_ms"`
}

type LocalizationResult struct {
	IoU03Rate *float64 `json:"iou_03_rate"`
	IoU05Rate *float64 `json:"iou_05_rate"`
}

func LoadProfileFile(path string) (*Profile, string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", fmt.Errorf("read qualification profile: %w", err)
	}
	profile, err := DecodeProfile(data)
	if err != nil {
		return nil, "", err
	}
	return profile, fmt.Sprintf("sha256:%x", sha256.Sum256(data)), nil
}

func DecodeProfile(data []byte) (*Profile, error) {
	var profile Profile
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&profile); err != nil {
		return nil, fmt.Errorf("parse qualification profile: %w", err)
	}
	if err := requireEOF(decoder); err != nil {
		return nil, err
	}
	if err := profile.Validate(); err != nil {
		return nil, err
	}
	return &profile, nil
}

func (p *Profile) Validate() error {
	issues := make([]string, 0)
	if p.ExampleOnly != nil {
		issues = append(issues, "example_only is forbidden in a production profile")
	}
	if p.SchemaVersion != ProfileSchema {
		issues = append(issues, fmt.Sprintf("schema_version must be %s, got %q", ProfileSchema, p.SchemaVersion))
	}
	if p.ProfileVersion == "" {
		issues = append(issues, "profile_version is required")
	}

	if p.MinimumExposureHours == nil || !positive(*p.MinimumExposureHours) {
		issues = append(issues, "minimum_exposure_hours must be > 0")
	}
	if p.MinimumSamples == nil {
		issues = append(issues, "minimum_samples is required")
	} else {
		issues = append(issues, validatePositiveInts(map[string]*int64{
			"minimum_samples.normal_frames":            p.MinimumSamples.NormalFrames,
			"minimum_samples.anomaly_instances":        p.MinimumSamples.AnomalyInstances,
			"minimum_samples.unseen_anomaly_instances": p.MinimumSamples.UnseenAnomalyInstances,
		})...)
	}

	issues = append(issues, validateNonNegative(p.FalseAlarmsPerHourMax, "false_alarms_per_hour_max")...)
	issues = append(issues, validateUnitInterval(p.NormalAnomalyFrameRateMax, "normal_anomaly_frame_rate_max")...)
	issues = append(issues, validateUnitInterval(p.UnseenAnomalyInstanceRecallMin, "unseen_anomaly_instance_recall_min")...)
	issues = append(issues, validateUnitInterval(p.UnseenAnomalyFrameRecallMin, "unseen_anomaly_frame_recall_min")...)

	if p.ConsecutiveDetectionRate == nil {
		issues = append(issues, "consecutive_detection_rate is required")
	} else {
		issues = append(issues, validateUnitInterval(p.ConsecutiveDetectionRate.N3Min, "consecutive_detection_rate.n3_min")...)
		issues = append(issues, validateUnitInterval(p.ConsecutiveDetectionRate.N5Min, "consecutive_detection_rate.n5_min")...)
		if p.ConsecutiveDetectionRate.N3Min != nil && p.ConsecutiveDetectionRate.N5Min != nil &&
			*p.ConsecutiveDetectionRate.N5Min > *p.ConsecutiveDetectionRate.N3Min {
			issues = append(issues, "consecutive_detection_rate.n5_min must be <= n3_min")
		}
	}

	issues = append(issues, validateLatency(p.QueueWaitLatencyMS, "queue_wait_latency_ms")...)
	issues = append(issues, validateLatency(p.DetectionToEventLatencyMS, "detection_to_event_latency_ms")...)
	issues = append(issues, validateLatency(p.FirstDetectionLatencyMS, "first_detection_latency_ms")...)
	issues = append(issues, validateLatency(p.FirstEventLatencyMS, "first_event_latency_ms")...)
	issues = append(issues, validateNonNegative(p.MissedAnomalyDurationMSMax, "missed_anomaly_duration_ms_max")...)
	issues = append(issues, validateUnitInterval(p.RegionWithoutImageAnomalyRateMax, "region_without_image_anomaly_rate_max")...)

	if p.Localization == nil {
		issues = append(issues, "localization is required")
	} else {
		issues = append(issues, validateUnitInterval(p.Localization.IoU03Min, "localization.iou_03_min")...)
		issues = append(issues, validateUnitInterval(p.Localization.IoU05Min, "localization.iou_05_min")...)
		if p.Localization.IoU03Min != nil && p.Localization.IoU05Min != nil &&
			*p.Localization.IoU05Min > *p.Localization.IoU03Min {
			issues = append(issues, "localization.iou_05_min must be <= iou_03_min")
		}
	}

	if p.Identity != nil {
		if !validSHA256(p.Identity.ModelArtifactHash) {
			issues = append(issues, "identity.model_artifact_hash must be sha256:<64 lowercase hex characters>")
		}
		if !validSHA256(p.Identity.ROIPolicyHash) {
			issues = append(issues, "identity.roi_policy_hash must be sha256:<64 lowercase hex characters>")
		}
		if !validSHA256(p.Identity.CalibrationContextSHA256) {
			issues = append(issues, "identity.calibration_context_sha256 must be sha256:<64 lowercase hex characters>")
		}
		for name, value := range map[string]string{
			"identity.model_artifact_hash":        p.Identity.ModelArtifactHash,
			"identity.threshold_version":          p.Identity.ThresholdVersion,
			"identity.region_policy_version":      p.Identity.RegionPolicyVersion,
			"identity.decision_policy_version":    p.Identity.DecisionPolicyVersion,
			"identity.roi_policy_hash":            p.Identity.ROIPolicyHash,
			"identity.calibration_context_sha256": p.Identity.CalibrationContextSHA256,
		} {
			if value == "" {
				issues = append(issues, name+" is required when identity is present")
			}
		}
	}

	if len(issues) == 0 {
		return nil
	}
	return fmt.Errorf("invalid anomaly qualification profile: %s", joinIssues(issues))
}

func LoadResultFile(path string) (*Result, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read qualification result: %w", err)
	}
	return DecodeResult(data)
}

func DecodeResult(data []byte) (*Result, error) {
	var result Result
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return nil, fmt.Errorf("parse qualification result: %w", err)
	}
	if err := requireEOF(decoder); err != nil {
		return nil, err
	}
	if err := result.Validate(); err != nil {
		return nil, err
	}
	return &result, nil
}

func (r *Result) Validate() error {
	issues := make([]string, 0)
	if r.SchemaVersion != ResultSchema {
		issues = append(issues, fmt.Sprintf("schema_version must be %s, got %q", ResultSchema, r.SchemaVersion))
	}
	if r.ProfileVersion == "" {
		issues = append(issues, "profile_version is required")
	}
	if !validSHA256(r.ProfileSHA256) {
		issues = append(issues, "profile_sha256 must be sha256:<64 lowercase hex characters>")
	}
	for name, value := range map[string]string{
		"model_artifact_hash":        r.ModelArtifactHash,
		"threshold_version":          r.ThresholdVersion,
		"region_policy_version":      r.RegionPolicyVersion,
		"decision_policy_version":    r.DecisionPolicyVersion,
		"roi_policy_hash":            r.ROIPolicyHash,
		"calibration_context_sha256": r.CalibrationContextSHA256,
	} {
		if value == "" {
			issues = append(issues, name+" is required")
		}
	}
	if !validSHA256(r.CalibrationContextSHA256) {
		issues = append(issues, "calibration_context_sha256 must be sha256:<64 lowercase hex characters>")
	}
	if !validSHA256(r.ModelArtifactHash) {
		issues = append(issues, "model_artifact_hash must be sha256:<64 lowercase hex characters>")
	}
	if !validSHA256(r.ROIPolicyHash) {
		issues = append(issues, "roi_policy_hash must be sha256:<64 lowercase hex characters>")
	}
	for name, value := range map[string]string{
		"data_split.training_fingerprint":      r.DataSplit.TrainingFingerprint,
		"data_split.calibration_fingerprint":   r.DataSplit.CalibrationFingerprint,
		"data_split.qualification_fingerprint": r.DataSplit.QualificationFingerprint,
	} {
		if !validSHA256(value) {
			issues = append(issues, name+" must be sha256:<64 lowercase hex characters>")
		}
	}
	if r.DataSplit.TrainingFingerprint != "" && r.DataSplit.TrainingFingerprint == r.DataSplit.CalibrationFingerprint {
		issues = append(issues, "training and calibration fingerprints must differ")
	}
	if r.DataSplit.TrainingFingerprint != "" && r.DataSplit.TrainingFingerprint == r.DataSplit.QualificationFingerprint {
		issues = append(issues, "training and qualification fingerprints must differ")
	}
	if r.DataSplit.CalibrationFingerprint != "" && r.DataSplit.CalibrationFingerprint == r.DataSplit.QualificationFingerprint {
		issues = append(issues, "calibration and qualification fingerprints must differ")
	}

	if r.ExposureHours == nil || !positive(*r.ExposureHours) {
		issues = append(issues, "exposure_hours must be > 0")
	}
	issues = append(issues, validatePositiveInts(map[string]*int64{
		"actual_samples.normal_frames":            r.ActualSamples.NormalFrames,
		"actual_samples.anomaly_instances":        r.ActualSamples.AnomalyInstances,
		"actual_samples.unseen_anomaly_instances": r.ActualSamples.UnseenAnomalyInstances,
	})...)

	issues = append(issues, validateNonNegative(r.FalseAlarmsPerHour, "false_alarms_per_hour")...)
	issues = append(issues, validateUnitInterval(r.NormalAnomalyFrameRate, "normal_anomaly_frame_rate")...)
	issues = append(issues, validateUnitInterval(r.UnseenAnomalyInstanceRecall, "unseen_anomaly_instance_recall")...)
	issues = append(issues, validateUnitInterval(r.UnseenAnomalyFrameRecall, "unseen_anomaly_frame_recall")...)
	issues = append(issues, validateUnitInterval(r.ConsecutiveDetectionRate.N3Min, "consecutive_detection_rate.n3")...)
	issues = append(issues, validateUnitInterval(r.ConsecutiveDetectionRate.N5Min, "consecutive_detection_rate.n5")...)
	issues = append(issues, validateLatencyResult(r.QueueWaitLatencyMS, "queue_wait_latency_ms")...)
	issues = append(issues, validateLatencyResult(r.DetectionToEventLatencyMS, "detection_to_event_latency_ms")...)
	issues = append(issues, validateLatencyResult(r.FirstDetectionLatencyMS, "first_detection_latency_ms")...)
	issues = append(issues, validateLatencyResult(r.FirstEventLatencyMS, "first_event_latency_ms")...)
	issues = append(issues, validateNonNegative(r.MissedAnomalyDurationMS, "missed_anomaly_duration_ms")...)
	issues = append(issues, validateUnitInterval(r.RegionWithoutImageAnomalyRate, "region_without_image_anomaly_rate")...)
	issues = append(issues, validateUnitInterval(r.Localization.IoU03Rate, "localization.iou_03_rate")...)
	issues = append(issues, validateUnitInterval(r.Localization.IoU05Rate, "localization.iou_05_rate")...)

	if r.FailureSamples == nil {
		issues = append(issues, "failure_samples is required; use [] when there are no failures")
	} else {
		for index, sample := range *r.FailureSamples {
			if sample.InstanceID == "" {
				issues = append(issues, fmt.Sprintf("failure_samples[%d].instance_id is required", index))
			}
			if sample.AnomalyType == "" {
				issues = append(issues, fmt.Sprintf("failure_samples[%d].anomaly_type is required", index))
			}
			if sample.Bucket == "" {
				issues = append(issues, fmt.Sprintf("failure_samples[%d].bucket is required", index))
			}
			if sample.Reason == "" {
				issues = append(issues, fmt.Sprintf("failure_samples[%d].reason is required", index))
			}
		}
	}

	if len(issues) == 0 {
		return nil
	}
	return fmt.Errorf("invalid anomaly qualification result: %s", joinIssues(issues))
}
func requireEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); err == nil {
		return fmt.Errorf("unexpected trailing JSON content")
	} else if !errors.Is(err, io.EOF) {
		return fmt.Errorf("validate trailing JSON content: %w", err)
	}
	return nil
}

func validSHA256(value string) bool {
	return sha256Pattern.MatchString(value)
}

func positive(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value > 0
}

func validateNonNegative(value *float64, name string) []string {
	if value == nil {
		return []string{name + " is required"}
	}
	if math.IsNaN(*value) || math.IsInf(*value, 0) || *value < 0 {
		return []string{name + " must be finite and >= 0"}
	}
	return nil
}

func validateUnitInterval(value *float64, name string) []string {
	if value == nil {
		return []string{name + " is required"}
	}
	if math.IsNaN(*value) || math.IsInf(*value, 0) || *value < 0 || *value > 1 {
		return []string{name + " must be finite and within [0,1]"}
	}
	return nil
}

func validatePositiveInts(values map[string]*int64) []string {
	issues := make([]string, 0)
	for name, value := range values {
		if value == nil || *value <= 0 {
			issues = append(issues, name+" must be > 0")
		}
	}
	return issues
}

func validateLatency(value *LatencyThreshold, name string) []string {
	if value == nil {
		return []string{name + " is required"}
	}
	issues := make([]string, 0)
	issues = append(issues, validateNonNegative(value.P95Max, name+".p95_max")...)
	issues = append(issues, validateNonNegative(value.P99Max, name+".p99_max")...)
	if value.P95Max != nil && value.P99Max != nil && *value.P95Max > *value.P99Max {
		issues = append(issues, name+".p95_max must be <= p99_max")
	}
	return issues
}

func validateLatencyResult(value LatencyResult, name string) []string {
	issues := make([]string, 0)
	issues = append(issues, validateNonNegative(value.P95MS, name+".p95_ms")...)
	issues = append(issues, validateNonNegative(value.P99MS, name+".p99_ms")...)
	return issues
}

func joinIssues(issues []string) string {
	if len(issues) == 0 {
		return "unknown validation failure"
	}
	message := issues[0]
	for _, issue := range issues[1:] {
		message += "; " + issue
	}
	return message
}
