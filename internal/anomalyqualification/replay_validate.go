// Package anomalyqualification contains the production replay aggregation
// contract for Scenario Qualification Profile v1. It converts immutable
// ground-truth and runtime replay records into Result v1 metrics; it never
// changes thresholds or declares a scenario qualified by itself.
package anomalyqualification

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

func (m *ReplayManifest) Validate() error {
	issues := make([]string, 0)
	if m.SchemaVersion != ReplayManifestSchema {
		issues = append(issues, fmt.Sprintf("schema_version must be %s, got %q", ReplayManifestSchema, m.SchemaVersion))
	}
	if m.ProfileVersion == "" {
		issues = append(issues, "profile_version is required")
	}
	if !replaySHA256Pattern.MatchString(m.ProfileSHA256) {
		issues = append(issues, "profile_sha256 must be sha256:<64 lowercase hex characters>")
	}
	for name, value := range map[string]string{
		"model_artifact_hash":                  m.ModelArtifactHash,
		"threshold_version":                    m.ThresholdVersion,
		"region_policy_version":                m.RegionPolicyVersion,
		"decision_policy_version":              m.DecisionPolicyVersion,
		"roi_policy_hash":                      m.ROIPolicyHash,
		"calibration_context_sha256":           m.CalibrationContextSHA256,
		"data_split.training_fingerprint":      m.DataSplit.TrainingFingerprint,
		"data_split.calibration_fingerprint":   m.DataSplit.CalibrationFingerprint,
		"data_split.qualification_fingerprint": m.DataSplit.QualificationFingerprint,
	} {
		if value == "" {
			issues = append(issues, name+" is required")
		}
	}
	if !replaySHA256Pattern.MatchString(m.CalibrationContextSHA256) {
		issues = append(issues, "calibration_context_sha256 must be sha256:<64 lowercase hex characters>")
	}
	if !replaySHA256Pattern.MatchString(m.ModelArtifactHash) {
		issues = append(issues, "model_artifact_hash must be sha256:<64 lowercase hex characters>")
	}
	if !replaySHA256Pattern.MatchString(m.ROIPolicyHash) {
		issues = append(issues, "roi_policy_hash must be sha256:<64 lowercase hex characters>")
	}
	for name, value := range map[string]string{
		"data_split.training_fingerprint":      m.DataSplit.TrainingFingerprint,
		"data_split.calibration_fingerprint":   m.DataSplit.CalibrationFingerprint,
		"data_split.qualification_fingerprint": m.DataSplit.QualificationFingerprint,
	} {
		if value != "" && !replaySHA256Pattern.MatchString(value) {
			issues = append(issues, name+" must be sha256:<64 lowercase hex characters>")
		}
	}
	if m.DataSplit.TrainingFingerprint == m.DataSplit.CalibrationFingerprint {
		issues = append(issues, "training and calibration fingerprints must differ")
	}
	if m.DataSplit.TrainingFingerprint == m.DataSplit.QualificationFingerprint {
		issues = append(issues, "training and qualification fingerprints must differ")
	}
	if m.DataSplit.CalibrationFingerprint == m.DataSplit.QualificationFingerprint {
		issues = append(issues, "calibration and qualification fingerprints must differ")
	}
	if m.ExposureHours == nil || !positive(*m.ExposureHours) {
		issues = append(issues, "exposure_hours must be finite and > 0")
	}
	if len(issues) == 0 {
		return nil
	}
	return fmt.Errorf("invalid anomaly qualification replay manifest: %s", joinIssues(issues))
}

func validateReplayInputs(groundTruth []GroundTruthFrame, runtimeFrames []RuntimeFrame) error {
	if len(groundTruth) == 0 {
		return errors.New("ground truth frames are required")
	}
	if len(runtimeFrames) == 0 {
		return errors.New("runtime frames are required")
	}

	groundTruthContexts := make(map[int64]ReplayContext, len(groundTruth))
	groundTruthFrameTimes := make(map[int64]time.Time, len(groundTruth))
	instanceMetadata := make(map[string]GroundTruthFrame, len(groundTruth))
	for index, frame := range groundTruth {
		if frame.FrameID <= 0 {
			return fmt.Errorf("ground_truth_frames[%d].frame_id must be > 0", index)
		}
		if frame.CaptureTime.IsZero() {
			return fmt.Errorf("ground_truth_frames[%d].capture_time is required", index)
		}
		if err := validateReplayContext(frame.Context, fmt.Sprintf("ground_truth_frames[%d].context", index)); err != nil {
			return err
		}
		if previousContext, exists := groundTruthContexts[frame.FrameID]; exists && previousContext != frame.Context {
			return fmt.Errorf("ground_truth_frames[%d].frame_id=%d has conflicting contexts", index, frame.FrameID)
		}
		groundTruthContexts[frame.FrameID] = frame.Context
		if previousTime, exists := groundTruthFrameTimes[frame.FrameID]; exists {
			if !previousTime.Equal(frame.CaptureTime) {
				return fmt.Errorf("ground_truth_frames[%d].frame_id=%d has conflicting capture times", index, frame.FrameID)
			}
		} else {
			groundTruthFrameTimes[frame.FrameID] = frame.CaptureTime
		}
		if frame.Anomalous {
			if strings.TrimSpace(frame.InstanceID) == "" {
				return fmt.Errorf("ground_truth_frames[%d].instance_id is required for an anomalous frame", index)
			}
			if strings.TrimSpace(frame.AnomalyType) == "" {
				return fmt.Errorf("ground_truth_frames[%d].anomaly_type is required for an anomalous frame", index)
			}
			if strings.TrimSpace(frame.Bucket) == "" {
				return fmt.Errorf("ground_truth_frames[%d].bucket is required for an anomalous frame", index)
			}
			if len(frame.Regions) == 0 {
				return fmt.Errorf("ground_truth_frames[%d].frame_id=%d must have a GT region", index, frame.FrameID)
			}
			if previous, exists := instanceMetadata[frame.InstanceID]; exists {
				if previous.AnomalyType != frame.AnomalyType || previous.Bucket != frame.Bucket || previous.Unseen != frame.Unseen {
					return fmt.Errorf("ground_truth_frames[%d].instance_id=%q has conflicting anomaly metadata", index, frame.InstanceID)
				}
			} else {
				instanceMetadata[frame.InstanceID] = frame
			}
		}
		for regionIndex, region := range frame.Regions {
			if err := validateReplayRegion(region); err != nil {
				return fmt.Errorf("ground_truth_frames[%d].regions[%d]: %w", index, regionIndex, err)
			}
		}
	}

	runtimeByID := make(map[int64]RuntimeFrame, len(runtimeFrames))
	for index, frame := range runtimeFrames {
		if frame.FrameID <= 0 {
			return fmt.Errorf("runtime_frames[%d].frame_id must be > 0", index)
		}
		if frame.CaptureTime.IsZero() {
			return fmt.Errorf("runtime_frames[%d].capture_time is required", index)
		}
		if _, exists := runtimeByID[frame.FrameID]; exists {
			return fmt.Errorf("runtime_frames[%d].frame_id=%d is duplicated", index, frame.FrameID)
		}
		if err := validateReplayContext(frame.Context, fmt.Sprintf("runtime_frames[%d].context", index)); err != nil {
			return err
		}
		if frame.EventCreatedMonotonicNS != 0 && !frame.Detected {
			return fmt.Errorf("runtime_frames[%d].frame_id=%d has an event without detection", index, frame.FrameID)
		}
		if frame.EventCreatedMonotonicNS != 0 && frame.DetectionMonotonicNS <= 0 {
			return fmt.Errorf("runtime_frames[%d].frame_id=%d has an event without a detection monotonic boundary", index, frame.FrameID)
		}
		if frame.EventCreatedMonotonicNS != 0 && frame.EventCreatedMonotonicNS < frame.DetectionMonotonicNS {
			return fmt.Errorf("runtime_frames[%d].frame_id=%d event is before detection", index, frame.FrameID)
		}
		if frame.EventCreatedMonotonicNS != 0 && strings.TrimSpace(frame.EventID) == "" {
			return fmt.Errorf("runtime_frames[%d].frame_id=%d has an event without event_id", index, frame.FrameID)
		}
		if frame.EventCreatedMonotonicNS == 0 && frame.EventID != "" {
			return fmt.Errorf("runtime_frames[%d].frame_id=%d has event_id without event", index, frame.FrameID)
		}
		if _, exists := groundTruthFrameTimes[frame.FrameID]; !exists {
			return fmt.Errorf("runtime frame %d has no aligned ground-truth frame", frame.FrameID)
		}
		if frame.Context != groundTruthContexts[frame.FrameID] {
			return fmt.Errorf("runtime frame %d context does not match ground-truth context", frame.FrameID)
		}
		for regionIndex, region := range frame.Regions {
			if err := validateReplayRegion(region); err != nil {
				return fmt.Errorf("runtime_frames[%d].regions[%d]: %w", index, regionIndex, err)
			}
		}
		runtimeByID[frame.FrameID] = frame
	}
	for frameID := range groundTruthFrameTimes {
		if _, exists := runtimeByID[frameID]; !exists {
			return fmt.Errorf("ground-truth frame %d has no aligned runtime frame", frameID)
		}
	}

	eventContexts := make(map[string]ReplayContext)
	for _, frame := range runtimeFrames {
		if frame.EventID == "" {
			continue
		}
		if previous, exists := eventContexts[frame.EventID]; exists && previous != frame.Context {
			return fmt.Errorf("runtime frame %d reuses the same event_id in different contexts", frame.FrameID)
		}
		eventContexts[frame.EventID] = frame.Context
	}
	return nil
}

func validateReplayContext(context ReplayContext, field string) error {
	issues := make([]string, 0)
	values := map[string]string{
		"camera_id":   context.CameraID,
		"stream_id":   context.StreamID,
		"roi_id":      context.ROIID,
		"time_bucket": context.TimeBucket,
		"lighting":    context.Lighting,
		"batch_id":    context.BatchID,
	}
	for _, name := range []string{"camera_id", "stream_id", "roi_id", "time_bucket", "lighting", "batch_id"} {
		value := values[name]
		if strings.TrimSpace(value) == "" {
			issues = append(issues, name+" is required")
		} else if value != strings.TrimSpace(value) {
			issues = append(issues, name+" must not have leading or trailing whitespace")
		}
	}
	if len(issues) != 0 {
		return fmt.Errorf("%s: %s", field, joinIssues(issues))
	}
	return nil
}

func validateReplayRegion(region ReplayRegion) error {
	values := map[string]float64{"x": region.X, "y": region.Y, "width": region.Width, "height": region.Height}
	for name, value := range values {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return fmt.Errorf("%s must be finite", name)
		}
	}
	if region.Width <= 0 || region.Height <= 0 {
		return errors.New("width and height must be > 0")
	}
	if region.X < 0 || region.Y < 0 || region.X+region.Width > 1+1e-9 || region.Y+region.Height > 1+1e-9 {
		return errors.New("normalized region must be inside [0,1]")
	}
	return nil
}
