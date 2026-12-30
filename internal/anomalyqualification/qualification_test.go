package anomalyqualification

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func floatPtr(value float64) *float64 { return &value }
func int64Ptr(value int64) *int64     { return &value }
func boolPtr(value bool) *bool        { return &value }

func validProfile() Profile {
	return Profile{
		SchemaVersion:        ProfileSchema,
		ProfileVersion:       "press-line-a-v1",
		MinimumExposureHours: floatPtr(72),
		MinimumSamples: &MinimumSamples{
			NormalFrames:           int64Ptr(100000),
			AnomalyInstances:       int64Ptr(100),
			UnseenAnomalyInstances: int64Ptr(30),
		},
		FalseAlarmsPerHourMax:          floatPtr(0.2),
		NormalAnomalyFrameRateMax:      floatPtr(0.002),
		UnseenAnomalyInstanceRecallMin: floatPtr(0.90),
		UnseenAnomalyFrameRecallMin:    floatPtr(0.80),
		ConsecutiveDetectionRate: &ConsecutiveDetectionThreshold{
			N3Min: floatPtr(0.95),
			N5Min: floatPtr(0.90),
		},
		QueueWaitLatencyMS: &LatencyThreshold{P95Max: floatPtr(100), P99Max: floatPtr(200)},
		DetectionToEventLatencyMS: &LatencyThreshold{
			P95Max: floatPtr(500),
			P99Max: floatPtr(800),
		},
		FirstDetectionLatencyMS: &LatencyThreshold{
			P95Max: floatPtr(3000),
			P99Max: floatPtr(5000),
		},
		FirstEventLatencyMS: &LatencyThreshold{
			P95Max: floatPtr(3500),
			P99Max: floatPtr(5500),
		},
		MissedAnomalyDurationMSMax:       floatPtr(1000),
		RegionWithoutImageAnomalyRateMax: floatPtr(0.05),
		Localization: &LocalizationThreshold{
			IoU03Min: floatPtr(0.85),
			IoU05Min: floatPtr(0.70),
		},
		Identity: &IdentityProfile{
			ModelArtifactHash:        "sha256:" + strings.Repeat("a", 64),
			ThresholdVersion:         "threshold-v1",
			RegionPolicyVersion:      "region-v1",
			DecisionPolicyVersion:    "decision-v1",
			ROIPolicyHash:            "sha256:" + strings.Repeat("f", 64),
			CalibrationContextSHA256: "sha256:" + strings.Repeat("b", 64),
		},
	}
}

func validResult(profileHash string) Result {
	return Result{
		SchemaVersion:            ResultSchema,
		ProfileVersion:           "press-line-a-v1",
		ProfileSHA256:            profileHash,
		ModelArtifactHash:        "sha256:" + strings.Repeat("a", 64),
		ThresholdVersion:         "threshold-v1",
		RegionPolicyVersion:      "region-v1",
		DecisionPolicyVersion:    "decision-v1",
		ROIPolicyHash:            "sha256:" + strings.Repeat("f", 64),
		CalibrationContextSHA256: "sha256:" + strings.Repeat("b", 64),
		DataSplit: DataSplit{
			TrainingFingerprint:      "sha256:" + strings.Repeat("c", 64),
			CalibrationFingerprint:   "sha256:" + strings.Repeat("d", 64),
			QualificationFingerprint: "sha256:" + strings.Repeat("e", 64),
		},
		ExposureHours: floatPtr(72),
		ActualSamples: MinimumSamples{
			NormalFrames:           int64Ptr(100000),
			AnomalyInstances:       int64Ptr(100),
			UnseenAnomalyInstances: int64Ptr(30),
		},
		FalseAlarmsPerHour:          floatPtr(0.1),
		NormalAnomalyFrameRate:      floatPtr(0.001),
		UnseenAnomalyInstanceRecall: floatPtr(0.95),
		UnseenAnomalyFrameRecall:    floatPtr(0.90),
		ConsecutiveDetectionRate: ConsecutiveDetectionThreshold{
			N3Min: floatPtr(0.97),
			N5Min: floatPtr(0.92),
		},
		QueueWaitLatencyMS:            LatencyResult{P95MS: floatPtr(80), P99MS: floatPtr(150)},
		DetectionToEventLatencyMS:     LatencyResult{P95MS: floatPtr(450), P99MS: floatPtr(700)},
		FirstDetectionLatencyMS:       LatencyResult{P95MS: floatPtr(2500), P99MS: floatPtr(4500)},
		FirstEventLatencyMS:           LatencyResult{P95MS: floatPtr(3000), P99MS: floatPtr(5000)},
		MissedAnomalyDurationMS:       floatPtr(500),
		RegionWithoutImageAnomalyRate: floatPtr(0.02),
		Localization: LocalizationResult{
			IoU03Rate: floatPtr(0.90),
			IoU05Rate: floatPtr(0.80),
		},
		FailureSamples: &[]FailureSample{},
	}
}

func writeJSON(t *testing.T, name string, value any) string {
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

func TestProfileValidation(t *testing.T) {
	profile := validProfile()
	if err := profile.Validate(); err != nil {
		t.Fatalf("valid profile rejected: %v", err)
	}

	exampleProfile := validProfile()
	exampleProfile.ExampleOnly = boolPtr(true)
	if err := exampleProfile.Validate(); err == nil {
		t.Fatal("example_only profile accepted")
	}

	invalidProfile := validProfile()
	invalidProfile.NormalAnomalyFrameRateMax = floatPtr(1.1)
	if err := (&invalidProfile).Validate(); err == nil {
		t.Fatal("out-of-range profile accepted")
	}

	missingThreshold := validProfile()
	missingThreshold.FalseAlarmsPerHourMax = nil
	if err := (&missingThreshold).Validate(); err == nil {
		t.Fatal("profile with missing threshold accepted")
	}

	data, err := json.Marshal(validProfile())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeProfile(append(data, []byte(`,"unknown":1`)...)); err == nil {
		t.Fatal("unknown profile field accepted")
	}
}

func TestResultValidation(t *testing.T) {
	result := validResult("sha256:" + strings.Repeat("f", 64))
	if err := result.Validate(); err != nil {
		t.Fatalf("valid result rejected: %v", err)
	}

	leak := validResult("sha256:" + strings.Repeat("f", 64))
	leak.DataSplit.QualificationFingerprint = leak.DataSplit.CalibrationFingerprint
	if err := leak.Validate(); err == nil {
		t.Fatal("qualification/calibration fingerprint collision accepted")
	}

	missingFailureList := validResult("sha256:" + strings.Repeat("f", 64))
	missingFailureList.FailureSamples = nil
	if err := missingFailureList.Validate(); err == nil {
		t.Fatal("result without failure_samples list accepted")
	}

	invalidFailure := validResult("sha256:" + strings.Repeat("f", 64))
	invalidFailure.FailureSamples = &[]FailureSample{{InstanceID: "instance-1"}}
	if err := invalidFailure.Validate(); err == nil {
		t.Fatal("incomplete failure sample accepted")
	}
}

func TestLoadProfileFileUsesImmutableFileHash(t *testing.T) {
	profilePath := writeJSON(t, "profile.json", validProfile())
	profile, profileHash, err := LoadProfileFile(profilePath)
	if err != nil {
		t.Fatalf("LoadProfileFile() error = %v", err)
	}
	if profileHash[:7] != "sha256:" || len(profileHash) != 71 {
		t.Fatalf("unexpected profile hash %q", profileHash)
	}
	result := validResult(profileHash)
	report, err := profile.Evaluate(&result, profileHash)
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if report.Status != "PASS" {
		t.Fatalf("status = %s, reasons = %v", report.Status, report.FailureReasons)
	}
}

func TestEvaluateFailsMachineChecks(t *testing.T) {
	profile := validProfile()
	wrongHash := "sha256:" + strings.Repeat("0", 64)
	result := validResult(wrongHash)
	result.FalseAlarmsPerHour = floatPtr(0.3)

	report, err := profile.Evaluate(&result, "sha256:"+strings.Repeat("f", 64))
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if report.Status != "FAIL" {
		t.Fatalf("status = %s, want FAIL", report.Status)
	}
	failed := make(map[string]bool)
	for _, comparison := range report.Comparisons {
		if !comparison.Pass {
			failed[comparison.Name] = true
		}
	}
	if !failed["false_alarms_per_hour"] || !failed["profile_sha256"] {
		t.Fatalf("expected false alarm and profile hash failures, got %v", report.Comparisons)
	}
}

func TestEvaluateRejectsInvalidContracts(t *testing.T) {
	profile := validProfile()
	if _, err := profile.Evaluate(nil, "sha256:"+strings.Repeat("f", 64)); err == nil {
		t.Fatal("nil result accepted")
	}

	result := validResult("sha256:" + strings.Repeat("f", 64))
	invalidProfile := validProfile()
	invalidProfile.SchemaVersion = "wrong"
	if _, err := invalidProfile.Evaluate(&result, "sha256:"+strings.Repeat("f", 64)); err == nil {
		t.Fatal("invalid profile accepted")
	}
}
