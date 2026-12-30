package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/anomalyqualification"
)

func writeReplayFile(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatalf("marshal %s: %v", path, err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func replayContext() anomalyqualification.ReplayContext {
	return anomalyqualification.ReplayContext{
		CameraID:   "camera-a",
		StreamID:   "stream-a",
		ROIID:      "roi-a",
		TimeBucket: "night",
		Lighting:   "low",
		BatchID:    "batch-1",
	}
}

func replayInputs(t *testing.T, dir string) (string, string, string, string) {
	t.Helper()
	base := time.Unix(0, 0).UTC()
	profile := anomalyqualification.Profile{
		SchemaVersion:        anomalyqualification.ProfileSchema,
		ProfileVersion:       "press-line-a-v1",
		MinimumExposureHours: ptrFloat(1),
		MinimumSamples: &anomalyqualification.MinimumSamples{
			NormalFrames:           ptrInt(1),
			AnomalyInstances:       ptrInt(1),
			UnseenAnomalyInstances: ptrInt(1),
		},
		FalseAlarmsPerHourMax:          ptrFloat(0.1),
		NormalAnomalyFrameRateMax:      ptrFloat(0.1),
		UnseenAnomalyInstanceRecallMin: ptrFloat(0.9),
		UnseenAnomalyFrameRecallMin:    ptrFloat(0.9),
		ConsecutiveDetectionRate: &anomalyqualification.ConsecutiveDetectionThreshold{
			N3Min: ptrFloat(0), N5Min: ptrFloat(0),
		},
		QueueWaitLatencyMS:               &anomalyqualification.LatencyThreshold{P95Max: ptrFloat(50), P99Max: ptrFloat(50)},
		DetectionToEventLatencyMS:        &anomalyqualification.LatencyThreshold{P95Max: ptrFloat(50), P99Max: ptrFloat(50)},
		FirstDetectionLatencyMS:          &anomalyqualification.LatencyThreshold{P95Max: ptrFloat(50), P99Max: ptrFloat(50)},
		FirstEventLatencyMS:              &anomalyqualification.LatencyThreshold{P95Max: ptrFloat(100), P99Max: ptrFloat(100)},
		MissedAnomalyDurationMSMax:       ptrFloat(1),
		RegionWithoutImageAnomalyRateMax: ptrFloat(0.1),
		Localization: &anomalyqualification.LocalizationThreshold{
			IoU03Min: ptrFloat(0.9), IoU05Min: ptrFloat(0.8),
		},
		Identity: &anomalyqualification.IdentityProfile{
			ModelArtifactHash:        "sha256:" + strings.Repeat("a", 64),
			ThresholdVersion:         "threshold-v1",
			RegionPolicyVersion:      "region-v1",
			DecisionPolicyVersion:    "decision-v1",
			ROIPolicyHash:            "sha256:" + strings.Repeat("f", 64),
			CalibrationContextSHA256: "sha256:" + strings.Repeat("b", 64),
		},
	}
	profilePath := filepath.Join(dir, "profile.json")
	writeReplayFile(t, profilePath, profile)
	profileSHA256, err := anomalyqualification.SHA256File(profilePath)
	if err != nil {
		t.Fatalf("hash profile: %v", err)
	}

	manifest := anomalyqualification.ReplayManifest{
		SchemaVersion:            anomalyqualification.ReplayManifestSchema,
		ProfileVersion:           "press-line-a-v1",
		ProfileSHA256:            profileSHA256,
		ModelArtifactHash:        "sha256:" + strings.Repeat("a", 64),
		ThresholdVersion:         "threshold-v1",
		RegionPolicyVersion:      "region-v1",
		DecisionPolicyVersion:    "decision-v1",
		ROIPolicyHash:            "sha256:" + strings.Repeat("f", 64),
		CalibrationContextSHA256: "sha256:" + strings.Repeat("b", 64),
		DataSplit: anomalyqualification.DataSplit{
			TrainingFingerprint:      "sha256:" + strings.Repeat("c", 64),
			CalibrationFingerprint:   "sha256:" + strings.Repeat("d", 64),
			QualificationFingerprint: "sha256:" + strings.Repeat("e", 64),
		},
		ExposureHours: ptrFloat(1),
	}
	manifestPath := filepath.Join(dir, "manifest.json")
	writeReplayFile(t, manifestPath, manifest)

	groundTruthPath := filepath.Join(dir, "ground-truth.jsonl")
	records := []anomalyqualification.GroundTruthFrame{
		{FrameID: 1, CaptureTime: base, Anomalous: false, Context: replayContext()},
		{FrameID: 2, CaptureTime: base.Add(100 * time.Millisecond), Anomalous: true,
			InstanceID: "instance-1", AnomalyType: "foreign_object", Bucket: "night", Unseen: true,
			Regions: []anomalyqualification.ReplayRegion{{X: 0.1, Y: 0.1, Width: 0.4, Height: 0.4}}, Context: replayContext()},
	}
	writeJSONL(t, groundTruthPath, records)
	qualificationSHA256, err := anomalyqualification.SHA256File(groundTruthPath)
	if err != nil {
		t.Fatalf("hash ground truth: %v", err)
	}
	manifest.DataSplit.QualificationFingerprint = qualificationSHA256
	writeReplayFile(t, manifestPath, manifest)

	runtimePath := filepath.Join(dir, "runtime-frames.ndjson")
	runtimeRecords := []anomalyqualification.RuntimeFrame{
		{FrameID: 1, CaptureTime: base, Context: replayContext(), QueueWaitMS: ptrFloat(10), PreprocessMS: ptrFloat(1), ORTRunMS: ptrFloat(2),
			PostprocessMS: ptrFloat(1), RuleMS: ptrFloat(1), EventMS: ptrFloat(1)},
		{FrameID: 2, CaptureTime: base.Add(100 * time.Millisecond), Detected: true, Context: replayContext(),
			Regions:     []anomalyqualification.ReplayRegion{{X: 0.1, Y: 0.1, Width: 0.4, Height: 0.4}},
			QueueWaitMS: ptrFloat(10), PreprocessMS: ptrFloat(1), ORTRunMS: ptrFloat(2),
			PostprocessMS: ptrFloat(1), RuleMS: ptrFloat(1), EventMS: ptrFloat(1),
			DetectionMonotonicNS: 1_000_000, EventCreatedMonotonicNS: 51_000_000, EventID: "event-1"},
	}
	writeJSONL(t, runtimePath, runtimeRecords)
	return profilePath, manifestPath, groundTruthPath, runtimePath
}

func writeJSONL[T any](t *testing.T, path string, records []T) {
	t.Helper()
	var builder strings.Builder
	for _, record := range records {
		data, err := json.Marshal(record)
		if err != nil {
			t.Fatalf("marshal record: %v", err)
		}
		builder.Write(data)
		builder.WriteByte('\n')
	}
	if err := os.WriteFile(path, []byte(builder.String()), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func ptrFloat(value float64) *float64 { return &value }
func ptrInt(value int64) *int64       { return &value }

func TestRunBuildsReplayResultAndEvidence(t *testing.T) {
	dir := t.TempDir()
	profilePath, manifestPath, groundTruthPath, runtimePath := replayInputs(t, dir)
	resultPath := filepath.Join(dir, "result.json")
	evidencePath := filepath.Join(dir, "evidence.json")

	var stdout, stderr bytes.Buffer
	code := run([]string{
		"--profile", profilePath,
		"--manifest", manifestPath,
		"--ground-truth", groundTruthPath,
		"--runtime-frames", runtimePath,
		"--output-result", resultPath,
		"--output-evidence", evidencePath,
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("run() = %d, stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "built result") {
		t.Fatalf("stdout = %q", stdout.String())
	}

	var result anomalyqualification.Result
	readJSONFile(t, resultPath, &result)
	if result.SchemaVersion != anomalyqualification.ResultSchema || result.ActualSamples.NormalFrames == nil || *result.ActualSamples.NormalFrames != 1 {
		t.Fatalf("unexpected result: %+v", result)
	}
	var evidence anomalyqualification.ReplayEvidence
	readJSONFile(t, evidencePath, &evidence)
	if evidence.SchemaVersion != anomalyqualification.ReplayEvidenceSchema || evidence.InputCounts["runtime_frames"] != 2 {
		t.Fatalf("unexpected evidence: %+v", evidence)
	}
}

func TestRunRejectsMissingRequiredFlags(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run(nil, &stdout, &stderr); code != 2 {
		t.Fatalf("run() = %d, want 2", code)
	}
}

func TestRunRejectsUnreadableProfile(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--profile", filepath.Join(t.TempDir(), "missing.json"), "--manifest", "x",
		"--ground-truth", "y", "--runtime-frames", "z", "--output-result", "a", "--output-evidence", "b"},
		&stdout, &stderr); code != 2 {
		t.Fatalf("run() = %d, want 2", code)
	}
}

func readJSONFile(t *testing.T, path string, target any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if err := json.Unmarshal(data, target); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
}
