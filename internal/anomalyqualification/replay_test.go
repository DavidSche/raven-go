package anomalyqualification

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func replayProfile() Profile {
	profile := validProfile()
	profile.MinimumExposureHours = floatPtr(1)
	profile.MinimumSamples = &MinimumSamples{
		NormalFrames:           int64Ptr(1),
		AnomalyInstances:       int64Ptr(1),
		UnseenAnomalyInstances: int64Ptr(1),
	}
	profile.FalseAlarmsPerHourMax = floatPtr(0.1)
	profile.NormalAnomalyFrameRateMax = floatPtr(0.1)
	profile.UnseenAnomalyInstanceRecallMin = floatPtr(0.9)
	profile.UnseenAnomalyFrameRecallMin = floatPtr(0.9)
	profile.ConsecutiveDetectionRate = &ConsecutiveDetectionThreshold{
		N3Min: floatPtr(0),
		N5Min: floatPtr(0),
	}
	profile.QueueWaitLatencyMS = &LatencyThreshold{P95Max: floatPtr(50), P99Max: floatPtr(50)}
	profile.DetectionToEventLatencyMS = &LatencyThreshold{P95Max: floatPtr(50), P99Max: floatPtr(50)}
	profile.FirstDetectionLatencyMS = &LatencyThreshold{P95Max: floatPtr(50), P99Max: floatPtr(50)}
	profile.FirstEventLatencyMS = &LatencyThreshold{P95Max: floatPtr(100), P99Max: floatPtr(100)}
	profile.MissedAnomalyDurationMSMax = floatPtr(1)
	profile.RegionWithoutImageAnomalyRateMax = floatPtr(0.1)
	profile.Localization = &LocalizationThreshold{IoU03Min: floatPtr(0.9), IoU05Min: floatPtr(0.8)}
	return profile
}

func replayContext() ReplayContext {
	return ReplayContext{
		CameraID:   "camera-a",
		StreamID:   "stream-a",
		ROIID:      "roi-a",
		TimeBucket: "night",
		Lighting:   "low",
		BatchID:    "batch-1",
	}
}

func replayGroundTruth() []GroundTruthFrame {
	base := time.Unix(0, 0).UTC()
	context := replayContext()
	return []GroundTruthFrame{
		{FrameID: 1, CaptureTime: base, Anomalous: false, Context: context},
		{FrameID: 2, CaptureTime: base.Add(100 * time.Millisecond), Anomalous: true,
			InstanceID: "instance-1", AnomalyType: "foreign_object", Bucket: "night", Unseen: true,
			Regions: []ReplayRegion{{X: 0.1, Y: 0.1, Width: 0.4, Height: 0.4}}, Context: context},
		{FrameID: 3, CaptureTime: base.Add(200 * time.Millisecond), Anomalous: true,
			InstanceID: "instance-1", AnomalyType: "foreign_object", Bucket: "night", Unseen: true,
			Regions: []ReplayRegion{{X: 0.1, Y: 0.1, Width: 0.4, Height: 0.4}}, Context: context},
	}
}

func replayRuntimeFrames() []RuntimeFrame {
	base := time.Unix(0, 0).UTC()
	region := ReplayRegion{X: 0.1, Y: 0.1, Width: 0.4, Height: 0.4}
	context := replayContext()
	return []RuntimeFrame{
		{
			FrameID: 1, CaptureTime: base, Context: context,
			QueueWaitMS: floatPtr(10), PreprocessMS: floatPtr(1), ORTRunMS: floatPtr(2),
			PostprocessMS: floatPtr(1), RuleMS: floatPtr(1), EventMS: floatPtr(1),
		},
		{
			FrameID: 2, CaptureTime: base.Add(100 * time.Millisecond), Context: context,
			Detected: true, Regions: []ReplayRegion{region},
			QueueWaitMS: floatPtr(10), PreprocessMS: floatPtr(1), ORTRunMS: floatPtr(2),
			PostprocessMS: floatPtr(1), RuleMS: floatPtr(1), EventMS: floatPtr(1),
			DetectionMonotonicNS: 1_000_000,
		},
		{
			FrameID: 3, CaptureTime: base.Add(200 * time.Millisecond), Context: context,
			Detected: true, Regions: []ReplayRegion{region}, EventID: "event-1",
			QueueWaitMS: floatPtr(10), PreprocessMS: floatPtr(1), ORTRunMS: floatPtr(2),
			PostprocessMS: floatPtr(1), RuleMS: floatPtr(1), EventMS: floatPtr(1),
			DetectionMonotonicNS: 51_000_000, EventCreatedMonotonicNS: 101_000_000,
		},
	}
}

func replayManifest(profileSHA256 string) ReplayManifest {
	return ReplayManifest{
		SchemaVersion:            ReplayManifestSchema,
		ProfileVersion:           "press-line-a-v1",
		ProfileSHA256:            profileSHA256,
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
		ExposureHours: floatPtr(1),
	}
}

func TestProductionReplayAggregatesResultAndPassesValidator(t *testing.T) {
	profile := replayProfile()
	profileSHA256 := "sha256:" + strings.Repeat("9", 64)
	manifest := replayManifest(profileSHA256)

	result, evidence, err := BuildProductionReplayResult(
		&profile, profileSHA256, &manifest, replayGroundTruth(), replayRuntimeFrames(),
		"sha256:"+strings.Repeat("e", 64), "sha256:"+strings.Repeat("e", 64),
	)
	if err != nil {
		t.Fatalf("BuildProductionReplayResult() error = %v", err)
	}
	if result.ActualSamples.NormalFrames == nil || *result.ActualSamples.NormalFrames != 1 {
		t.Fatalf("normal frames = %v, want 1", result.ActualSamples.NormalFrames)
	}
	if *result.ActualSamples.AnomalyInstances != 1 || *result.ActualSamples.UnseenAnomalyInstances != 1 {
		t.Fatalf("actual instances = %+v, want one instance and one unseen instance", result.ActualSamples)
	}
	if *result.FalseAlarmsPerHour != 0 || *result.NormalAnomalyFrameRate != 0 {
		t.Fatalf("false alarm metrics = %v, %v, want zero", *result.FalseAlarmsPerHour, *result.NormalAnomalyFrameRate)
	}
	if *result.UnseenAnomalyInstanceRecall != 1 || *result.UnseenAnomalyFrameRecall != 1 {
		t.Fatalf("unseen recall = %v, %v, want one", *result.UnseenAnomalyInstanceRecall, *result.UnseenAnomalyFrameRecall)
	}
	if *result.FirstDetectionLatencyMS.P95MS != 0 || *result.FirstEventLatencyMS.P95MS != 100 {
		t.Fatalf("first latency metrics = %v, %v", *result.FirstDetectionLatencyMS.P95MS, *result.FirstEventLatencyMS.P95MS)
	}
	if *result.DetectionToEventLatencyMS.P95MS != 50 {
		t.Fatalf("detection-to-event latency = %v, want 50", *result.DetectionToEventLatencyMS.P95MS)
	}
	if *result.MissedAnomalyDurationMS != 0 || *result.RegionWithoutImageAnomalyRate != 0 {
		t.Fatalf("missed duration/normal region rate = %v, %v", *result.MissedAnomalyDurationMS, *result.RegionWithoutImageAnomalyRate)
	}
	if *result.Localization.IoU03Rate != 1 || *result.Localization.IoU05Rate != 1 {
		t.Fatalf("localization rates = %v, %v", *result.Localization.IoU03Rate, *result.Localization.IoU05Rate)
	}
	if evidence.Counters["false_event_frames"] != 0 || evidence.Counters["false_events"] != 0 ||
		evidence.InputCounts["runtime_frames"] != 3 {
		t.Fatalf("unexpected evidence counters: %+v", evidence)
	}

	report, err := profile.Evaluate(result, profileSHA256)
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if report.Status != "PASS" {
		t.Fatalf("validator status = %s, reasons = %v", report.Status, report.FailureReasons)
	}
	if len(*result.FailureSamples) != 0 {
		t.Fatalf("failure samples = %+v, want []", *result.FailureSamples)
	}
}

func TestProductionReplayRejectsIdentityAndInputMismatch(t *testing.T) {
	profile := replayProfile()
	profileSHA256 := "sha256:" + strings.Repeat("9", 64)
	manifest := replayManifest(profileSHA256)
	manifest.ModelArtifactHash = "sha256:" + strings.Repeat("7", 64)

	if _, _, err := BuildProductionReplayResult(
		&profile, profileSHA256, &manifest, replayGroundTruth(), replayRuntimeFrames(),
		"sha256:"+strings.Repeat("e", 64), "sha256:"+strings.Repeat("e", 64),
	); err == nil || !strings.Contains(err.Error(), "model_artifact_hash") {
		t.Fatalf("identity mismatch error = %v, want model_artifact_hash mismatch", err)
	}

	manifest = replayManifest(profileSHA256)
	if _, _, err := BuildProductionReplayResult(
		&profile, profileSHA256, &manifest, replayGroundTruth(), replayRuntimeFrames(),
		"sha256:"+strings.Repeat("6", 64), "sha256:"+strings.Repeat("e", 64),
	); err == nil || !strings.Contains(err.Error(), "qualification fingerprint") {
		t.Fatalf("fingerprint mismatch error = %v, want qualification fingerprint mismatch", err)
	}
}

func TestProductionReplayRejectsMissingStageLatency(t *testing.T) {
	profile := replayProfile()
	profileSHA256 := "sha256:" + strings.Repeat("9", 64)
	manifest := replayManifest(profileSHA256)
	runtimeFrames := replayRuntimeFrames()
	runtimeFrames[0].ORTRunMS = nil
	runtimeFrames[1].ORTRunMS = nil
	runtimeFrames[2].ORTRunMS = nil

	if _, _, err := BuildProductionReplayResult(
		&profile, profileSHA256, &manifest, replayGroundTruth(), runtimeFrames,
		"sha256:"+strings.Repeat("e", 64), "sha256:"+strings.Repeat("e", 64),
	); err == nil || !strings.Contains(err.Error(), "stage latency") {
		t.Fatalf("missing stage latency error = %v, want stage latency failure", err)
	}
}

func TestReplayFileDecoders(t *testing.T) {
	dir := t.TempDir()

	groundTruthPath := filepath.Join(dir, "ground-truth.jsonl")
	groundTruthLines := make([]string, 0)
	for _, frame := range replayGroundTruth() {
		data, err := json.Marshal(frame)
		if err != nil {
			t.Fatalf("marshal ground truth: %v", err)
		}
		groundTruthLines = append(groundTruthLines, string(data))
	}
	if err := os.WriteFile(groundTruthPath, []byte(strings.Join(groundTruthLines, "\n")+"\n"), 0o600); err != nil {
		t.Fatalf("write ground truth: %v", err)
	}
	loadedGroundTruth, err := LoadGroundTruthFile(groundTruthPath)
	if err != nil {
		t.Fatalf("LoadGroundTruthFile() error = %v", err)
	}
	if len(loadedGroundTruth) != 3 {
		t.Fatalf("loaded ground truth count = %d, want 3", len(loadedGroundTruth))
	}

	runtimePath := filepath.Join(dir, "runtime-frames.ndjson")
	runtimeLines := make([]string, 0)
	for _, frame := range replayRuntimeFrames() {
		data, err := json.Marshal(frame)
		if err != nil {
			t.Fatalf("marshal runtime frame: %v", err)
		}
		runtimeLines = append(runtimeLines, string(data))
	}
	if err := os.WriteFile(runtimePath, []byte(strings.Join(runtimeLines, "\n")+"\n"), 0o600); err != nil {
		t.Fatalf("write runtime frames: %v", err)
	}
	loadedRuntime, err := LoadRuntimeFramesFile(runtimePath)
	if err != nil {
		t.Fatalf("LoadRuntimeFramesFile() error = %v", err)
	}
	if len(loadedRuntime) != 3 {
		t.Fatalf("loaded runtime frame count = %d, want 3", len(loadedRuntime))
	}

	manifestPath := filepath.Join(dir, "manifest.json")
	manifestData, err := json.Marshal(replayManifest("sha256:" + strings.Repeat("9", 64)))
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	if err := os.WriteFile(manifestPath, manifestData, 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	manifest, err := LoadReplayManifestFile(manifestPath)
	if err != nil {
		t.Fatalf("LoadReplayManifestFile() error = %v", err)
	}
	if manifest.ProfileVersion != "press-line-a-v1" {
		t.Fatalf("manifest profile version = %q", manifest.ProfileVersion)
	}
}

func TestReplayFileDecodersRejectUnknownFields(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.jsonl")
	if err := os.WriteFile(path, []byte(`{"frame_id":1,"capture_time":"1970-01-01T00:00:00Z","unknown":true}`), 0o600); err != nil {
		t.Fatalf("write bad record: %v", err)
	}
	if _, err := LoadGroundTruthFile(path); err == nil {
		t.Fatal("LoadGroundTruthFile accepted unknown field")
	}
	if _, err := LoadRuntimeFramesFile(path); err == nil {
		t.Fatal("LoadRuntimeFramesFile accepted unknown field")
	}
}

func TestProductionReplaySupportsMultipleInstancesPerFrame(t *testing.T) {
	profile := replayProfile()
	profileSHA256 := "sha256:" + strings.Repeat("9", 64)
	manifest := replayManifest(profileSHA256)
	groundTruth := replayGroundTruth()
	secondInstance := groundTruth[1]
	secondInstance.InstanceID = "instance-2"
	secondInstance.AnomalyType = "liquid"
	secondInstance.Bucket = "day"
	groundTruth = append(groundTruth, secondInstance)

	result, evidence, err := BuildProductionReplayResult(
		&profile, profileSHA256, &manifest, groundTruth, replayRuntimeFrames(),
		"sha256:"+strings.Repeat("e", 64), "sha256:"+strings.Repeat("e", 64),
	)
	if err != nil {
		t.Fatalf("BuildProductionReplayResult() error = %v", err)
	}
	if *result.ActualSamples.AnomalyInstances != 2 || *result.ActualSamples.UnseenAnomalyInstances != 2 {
		t.Fatalf("actual instances = %+v, want two unseen instances", result.ActualSamples)
	}
	if len(*result.FailureSamples) == 0 {
		t.Fatal("failure samples are empty; second instance should have no event")
	}
	if evidence.Buckets["anomaly_type"]["foreign_object"].AnomalousRecordCount != 2 ||
		evidence.Buckets["anomaly_type"]["liquid"].AnomalousRecordCount != 1 {
		t.Fatalf("multi-instance anomaly-type buckets = %+v, %+v",
			evidence.Buckets["anomaly_type"]["foreign_object"], evidence.Buckets["anomaly_type"]["liquid"])
	}
	if evidence.Buckets["camera"]["camera-a"].AnomalousRecordCount != 3 {
		t.Fatalf("multi-instance camera bucket = %+v", evidence.Buckets["camera"]["camera-a"])
	}
}

func TestProductionReplayCountsFalseRegionsOnNormalFrames(t *testing.T) {
	profile := replayProfile()
	profileSHA256 := "sha256:" + strings.Repeat("9", 64)
	manifest := replayManifest(profileSHA256)
	runtimeFrames := replayRuntimeFrames()
	runtimeFrames[0].Detected = true
	runtimeFrames[0].Regions = []ReplayRegion{
		{X: 0.5, Y: 0.5, Width: 0.1, Height: 0.1},
		{X: 0.6, Y: 0.6, Width: 0.1, Height: 0.1},
	}

	result, evidence, err := BuildProductionReplayResult(
		&profile, profileSHA256, &manifest, replayGroundTruth(), runtimeFrames,
		"sha256:"+strings.Repeat("e", 64), "sha256:"+strings.Repeat("e", 64),
	)
	if err != nil {
		t.Fatalf("BuildProductionReplayResult() error = %v", err)
	}
	if *result.RegionWithoutImageAnomalyRate != 1 || evidence.Counters["false_normal_regions"] != 2 {
		t.Fatalf("false region metrics = %v, %d; want 1, 2", *result.RegionWithoutImageAnomalyRate, evidence.Counters["false_normal_regions"])
	}
	if evidence.Counters["normal_frames_with_false_region"] != 1 {
		t.Fatalf("normal frames with false region = %d, want 1", evidence.Counters["normal_frames_with_false_region"])
	}
}

func TestProductionReplayCountsUniqueFalseEvents(t *testing.T) {
	profile := replayProfile()
	profileSHA256 := "sha256:" + strings.Repeat("9", 64)
	manifest := replayManifest(profileSHA256)
	runtimeFrames := replayRuntimeFrames()
	runtimeFrames[0].Detected = true
	runtimeFrames[0].EventID = "false-event-1"
	runtimeFrames[0].EventCreatedMonotonicNS = 1_000_000
	runtimeFrames[0].DetectionMonotonicNS = 500_000
	runtimeFrame := runtimeFrames[0]
	runtimeFrame.FrameID = 4
	runtimeFrame.CaptureTime = runtimeFrame.CaptureTime.Add(300 * time.Millisecond)
	runtimeFrame.EventCreatedMonotonicNS = 2_000_000
	runtimeFrames = append(runtimeFrames, runtimeFrame)
	groundTruth := replayGroundTruth()
	groundTruth = append(groundTruth, GroundTruthFrame{
		FrameID: 4, CaptureTime: runtimeFrame.CaptureTime, Anomalous: false,
		Context: replayContext(),
	})

	result, evidence, err := BuildProductionReplayResult(
		&profile, profileSHA256, &manifest, groundTruth, runtimeFrames,
		"sha256:"+strings.Repeat("e", 64), "sha256:"+strings.Repeat("e", 64),
	)
	if err != nil {
		t.Fatalf("BuildProductionReplayResult() error = %v", err)
	}
	if evidence.Counters["false_event_frames"] != 2 || evidence.Counters["false_events"] != 1 {
		t.Fatalf("false event counts = %d frames, %d events; want 2, 1", evidence.Counters["false_event_frames"], evidence.Counters["false_events"])
	}
	if *result.FalseAlarmsPerHour != 1 {
		t.Fatalf("false alarms per hour = %v, want 1", *result.FalseAlarmsPerHour)
	}
	cameraMetric := evidence.Buckets["camera"]["camera-a"]
	if cameraMetric.FalseEventFrameCount != 2 || cameraMetric.FalseEventCount != 1 ||
		cameraMetric.FalseEventsPerHour == nil || *cameraMetric.FalseEventsPerHour != 1 {
		t.Fatalf("camera false event bucket = %+v", cameraMetric)
	}
}

func TestProductionReplayRequiresEventIdentity(t *testing.T) {
	profile := replayProfile()
	profileSHA256 := "sha256:" + strings.Repeat("9", 64)
	manifest := replayManifest(profileSHA256)
	runtimeFrames := replayRuntimeFrames()
	runtimeFrames[2].EventID = ""

	if _, _, err := BuildProductionReplayResult(
		&profile, profileSHA256, &manifest, replayGroundTruth(), runtimeFrames,
		"sha256:"+strings.Repeat("e", 64), "sha256:"+strings.Repeat("e", 64),
	); err == nil || !strings.Contains(err.Error(), "event_id") {
		t.Fatalf("missing event identity error = %v, want event_id failure", err)
	}
}

func TestProductionReplayRejectsEventIdentityWithoutEvent(t *testing.T) {
	profile := replayProfile()
	profileSHA256 := "sha256:" + strings.Repeat("9", 64)
	manifest := replayManifest(profileSHA256)
	runtimeFrames := replayRuntimeFrames()
	runtimeFrames[1].EventID = "orphan-event"
	runtimeFrames[1].EventCreatedMonotonicNS = 0

	if _, _, err := BuildProductionReplayResult(
		&profile, profileSHA256, &manifest, replayGroundTruth(), runtimeFrames,
		"sha256:"+strings.Repeat("e", 64), "sha256:"+strings.Repeat("e", 64),
	); err == nil || !strings.Contains(err.Error(), "event_id without event") {
		t.Fatalf("event identity without event error = %v", err)
	}
}

func TestProductionReplayRejectsEventIdentityContextConflict(t *testing.T) {
	profile := replayProfile()
	profileSHA256 := "sha256:" + strings.Repeat("9", 64)
	manifest := replayManifest(profileSHA256)
	groundTruth := replayGroundTruth()
	groundTruth[1].Context.CameraID = "camera-2"
	runtimeFrames := replayRuntimeFrames()
	runtimeFrames[1].Context.CameraID = "camera-2"
	runtimeFrames[1].EventCreatedMonotonicNS = 1_000_000
	runtimeFrames[1].EventID = "event-1"

	if _, _, err := BuildProductionReplayResult(
		&profile, profileSHA256, &manifest, groundTruth, runtimeFrames,
		"sha256:"+strings.Repeat("e", 64), "sha256:"+strings.Repeat("e", 64),
	); err == nil || !strings.Contains(err.Error(), "reuses the same event_id") {
		t.Fatalf("event context conflict error = %v, want same event_id failure", err)
	}
}

func TestProductionReplayRejectsContextMismatch(t *testing.T) {
	profile := replayProfile()
	profileSHA256 := "sha256:" + strings.Repeat("9", 64)
	manifest := replayManifest(profileSHA256)
	runtimeFrames := replayRuntimeFrames()
	runtimeFrames[1].Context.ROIID = "other-roi"

	if _, _, err := BuildProductionReplayResult(
		&profile, profileSHA256, &manifest, replayGroundTruth(), runtimeFrames,
		"sha256:"+strings.Repeat("e", 64), "sha256:"+strings.Repeat("e", 64),
	); err == nil || !strings.Contains(err.Error(), "does not match ground-truth context") {
		t.Fatalf("context mismatch error = %v, want ground-truth context mismatch", err)
	}
}

func TestProductionReplayAddsBucketEvidence(t *testing.T) {
	profile := replayProfile()
	profileSHA256 := "sha256:" + strings.Repeat("9", 64)
	manifest := replayManifest(profileSHA256)

	result, evidence, err := BuildProductionReplayResult(
		&profile, profileSHA256, &manifest, replayGroundTruth(), replayRuntimeFrames(),
		"sha256:"+strings.Repeat("e", 64), "sha256:"+strings.Repeat("e", 64),
	)
	if err != nil {
		t.Fatalf("BuildProductionReplayResult() error = %v", err)
	}
	if result == nil || result.SchemaVersion != ResultSchema {
		t.Fatalf("unexpected result schema: %+v", result)
	}
	if evidence.SchemaVersion != ReplayEvidenceSchema {
		t.Fatalf("evidence schema = %q, want %q", evidence.SchemaVersion, ReplayEvidenceSchema)
	}
	typeMetric := evidence.Buckets["anomaly_type"]["foreign_object"]
	if typeMetric.AnomalousRecordCount != 2 || typeMetric.AnomalyInstanceCount != 1 ||
		typeMetric.UnseenAnomalyInstanceRecall == nil || *typeMetric.UnseenAnomalyInstanceRecall != 1 {
		t.Fatalf("anomaly type bucket = %+v", typeMetric)
	}
	cameraMetric := evidence.Buckets["camera"]["camera-a"]
	if cameraMetric.GroundTruthRecordCount != 3 || cameraMetric.NormalFrameCount != 1 || cameraMetric.AnomalousRecordCount != 2 {
		t.Fatalf("camera bucket = %+v", cameraMetric)
	}
	if cameraMetric.FalseEventsPerHour == nil || *cameraMetric.FalseEventsPerHour != 0 {
		t.Fatalf("camera false events/hour = %v", cameraMetric.FalseEventsPerHour)
	}
	for _, group := range []string{"time_bucket", "lighting", "roi", "stream", "batch"} {
		if len(evidence.Buckets[group]) == 0 {
			t.Fatalf("bucket group %q is empty", group)
		}
	}
}
