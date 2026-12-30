package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DavidSche/raven-go/internal/anomalyqualification"
)

func testFloat(value float64) *float64 { return &value }
func testInt(value int64) *int64       { return &value }
func testBool(value bool) *bool        { return &value }

func testProfile() anomalyqualification.Profile {
	return anomalyqualification.Profile{
		SchemaVersion:        anomalyqualification.ProfileSchema,
		ProfileVersion:       "press-line-a-v1",
		MinimumExposureHours: testFloat(72),
		MinimumSamples: &anomalyqualification.MinimumSamples{
			NormalFrames:           testInt(100000),
			AnomalyInstances:       testInt(100),
			UnseenAnomalyInstances: testInt(30),
		},
		FalseAlarmsPerHourMax:          testFloat(0.2),
		NormalAnomalyFrameRateMax:      testFloat(0.002),
		UnseenAnomalyInstanceRecallMin: testFloat(0.90),
		UnseenAnomalyFrameRecallMin:    testFloat(0.80),
		ConsecutiveDetectionRate: &anomalyqualification.ConsecutiveDetectionThreshold{
			N3Min: testFloat(0.95),
			N5Min: testFloat(0.90),
		},
		QueueWaitLatencyMS: &anomalyqualification.LatencyThreshold{
			P95Max: testFloat(100),
			P99Max: testFloat(200),
		},
		DetectionToEventLatencyMS: &anomalyqualification.LatencyThreshold{
			P95Max: testFloat(500),
			P99Max: testFloat(800),
		},
		FirstDetectionLatencyMS: &anomalyqualification.LatencyThreshold{
			P95Max: testFloat(3000),
			P99Max: testFloat(5000),
		},
		FirstEventLatencyMS: &anomalyqualification.LatencyThreshold{
			P95Max: testFloat(3500),
			P99Max: testFloat(5500),
		},
		MissedAnomalyDurationMSMax:       testFloat(1000),
		RegionWithoutImageAnomalyRateMax: testFloat(0.05),
		Localization: &anomalyqualification.LocalizationThreshold{
			IoU03Min: testFloat(0.85),
			IoU05Min: testFloat(0.70),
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
}

func writeTestJSON(t *testing.T, name string, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal %s: %v", name, err)
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	return path
}

func TestRunWritesPassReport(t *testing.T) {
	profilePath := writeTestJSON(t, "profile.json", testProfile())
	profile, profileHash, err := anomalyqualification.LoadProfileFile(profilePath)
	if err != nil {
		t.Fatalf("LoadProfileFile() error = %v", err)
	}

	result := anomalyqualification.Result{
		SchemaVersion:            anomalyqualification.ResultSchema,
		ProfileVersion:           profile.ProfileVersion,
		ProfileSHA256:            profileHash,
		ModelArtifactHash:        profile.Identity.ModelArtifactHash,
		ThresholdVersion:         profile.Identity.ThresholdVersion,
		RegionPolicyVersion:      profile.Identity.RegionPolicyVersion,
		DecisionPolicyVersion:    profile.Identity.DecisionPolicyVersion,
		ROIPolicyHash:            profile.Identity.ROIPolicyHash,
		CalibrationContextSHA256: profile.Identity.CalibrationContextSHA256,
		DataSplit: anomalyqualification.DataSplit{
			TrainingFingerprint:      "sha256:" + strings.Repeat("c", 64),
			CalibrationFingerprint:   "sha256:" + strings.Repeat("d", 64),
			QualificationFingerprint: "sha256:" + strings.Repeat("e", 64),
		},
		ExposureHours: testFloat(72),
		ActualSamples: anomalyqualification.MinimumSamples{
			NormalFrames:           testInt(100000),
			AnomalyInstances:       testInt(100),
			UnseenAnomalyInstances: testInt(30),
		},
		FalseAlarmsPerHour:          testFloat(0.1),
		NormalAnomalyFrameRate:      testFloat(0.001),
		UnseenAnomalyInstanceRecall: testFloat(0.95),
		UnseenAnomalyFrameRecall:    testFloat(0.90),
		ConsecutiveDetectionRate: anomalyqualification.ConsecutiveDetectionThreshold{
			N3Min: testFloat(0.97),
			N5Min: testFloat(0.92),
		},
		QueueWaitLatencyMS:            anomalyqualification.LatencyResult{P95MS: testFloat(80), P99MS: testFloat(150)},
		DetectionToEventLatencyMS:     anomalyqualification.LatencyResult{P95MS: testFloat(450), P99MS: testFloat(700)},
		FirstDetectionLatencyMS:       anomalyqualification.LatencyResult{P95MS: testFloat(2500), P99MS: testFloat(4500)},
		FirstEventLatencyMS:           anomalyqualification.LatencyResult{P95MS: testFloat(3000), P99MS: testFloat(5000)},
		MissedAnomalyDurationMS:       testFloat(500),
		RegionWithoutImageAnomalyRate: testFloat(0.02),
		Localization: anomalyqualification.LocalizationResult{
			IoU03Rate: testFloat(0.90),
			IoU05Rate: testFloat(0.80),
		},
		FailureSamples: &[]anomalyqualification.FailureSample{},
	}
	resultPath := writeTestJSON(t, "result.json", result)
	outputPath := filepath.Join(t.TempDir(), "report.json")

	var stdout, stderr bytes.Buffer
	if code := run([]string{
		"-profile", profilePath,
		"-result", resultPath,
		"-output", outputPath,
	}, &stdout, &stderr); code != 0 {
		t.Fatalf("run() = %d, stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}

	data, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	var report anomalyqualification.Report
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("parse report: %v", err)
	}
	if report.Status != "PASS" || report.ProfileSHA256 != profileHash {
		t.Fatalf("unexpected report status/hash: %+v", report)
	}
}

func TestRunRejectsExampleProfile(t *testing.T) {
	profile := testProfile()
	profile.ExampleOnly = testBool(true)
	profilePath := writeTestJSON(t, "profile.json", profile)
	outputPath := filepath.Join(t.TempDir(), "report.json")

	var stdout, stderr bytes.Buffer
	if code := run([]string{
		"-profile", profilePath,
		"-result", "unused.json",
		"-output", outputPath,
	}, &stdout, &stderr); code != 2 {
		t.Fatalf("run() = %d, want 2; stderr=%q", code, stderr.String())
	}
}

func TestRunRequiresArguments(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run(nil, &stdout, &stderr); code != 2 {
		t.Fatalf("run() = %d, want 2", code)
	}
}
