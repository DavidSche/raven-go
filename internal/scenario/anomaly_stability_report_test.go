package scenario

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAnomalyStabilityReportWriter(t *testing.T) {
	report := anomalyStabilityReport{
		SchemaVersion: "raven-anomaly-minimum-smoke-report-v1",
		StartedAt:     time.Date(2026, 9, 26, 0, 0, 0, 0, time.UTC),
		FinishedAt:    time.Date(2026, 9, 26, 8, 0, 0, 0, time.UTC),
	}
	report.DurationMS = int64(report.FinishedAt.Sub(report.StartedAt) / time.Millisecond)
	report.setMinimumSmoke()

	path := filepath.Join(t.TempDir(), "report.json")
	if err := writeAnomalyStabilityReport(path, report); err != nil {
		t.Fatalf("writeAnomalyStabilityReport() error = %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("os.ReadFile() error = %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}
	if decoded["schema_version"] != report.SchemaVersion {
		t.Fatalf("schema_version = %v, want %q", decoded["schema_version"], report.SchemaVersion)
	}
	if decoded["status"] != "passed" {
		t.Fatalf("status = %v, want passed", decoded["status"])
	}
	if decoded["minimum_smoke_completed"] != true {
		t.Fatalf("minimum_smoke_completed = %v, want true", decoded["minimum_smoke_completed"])
	}
	wantDuration := float64(8 * time.Hour / time.Millisecond)
	if decoded["duration_ms"] != wantDuration {
		t.Fatalf("duration_ms = %v, want %v", decoded["duration_ms"], wantDuration)
	}
}

func TestAnomalyStabilityReportMinimumSmokeFlag(t *testing.T) {
	report := anomalyStabilityReport{SchemaVersion: "raven-anomaly-minimum-smoke-report-v1"}
	report.setMinimumSmoke()

	if report.MinimumSmokeCompleted {
		t.Fatal("MinimumSmokeCompleted = true without an 8h duration, want false")
	}
	if report.Status != "development_smoke_passed" {
		t.Fatalf("status = %q, want development_smoke_passed", report.Status)
	}
}

type anomalyStabilityReportPhase struct {
	DurationMS int64 `json:"duration_ms"`

	NormalFrames           int64   `json:"normal_frames"`
	AnomalyFrames          int64   `json:"anomaly_frames"`
	EventFrames            int64   `json:"event_frames"`
	NormalInputEventFrames int64   `json:"normal_input_event_frames"`
	MinScore               float64 `json:"min_score"`
	MaxScore               float64 `json:"max_score"`

	Latency map[string]float64 `json:"latency"`

	RSSBaselineMIB     float64 `json:"rss_baseline_mib"`
	RSSFinalMIB        float64 `json:"rss_final_mib"`
	RSSPeakMIB         float64 `json:"rss_peak_mib"`
	PrivateBaselineMIB float64 `json:"private_baseline_mib"`
	PrivateFinalMIB    float64 `json:"private_final_mib"`
	PrivatePeakMIB     float64 `json:"private_peak_mib"`
	HeapBaselineMIB    float64 `json:"heap_baseline_mib"`
	HeapFinalMIB       float64 `json:"heap_final_mib"`
	HeapPeakMIB        float64 `json:"heap_peak_mib"`
	ProcessCPUSeconds  float64 `json:"process_cpu_seconds"`
	GoroutinesPeak     int     `json:"goroutines_peak"`
	RSSGrowthMIB       float64 `json:"rss_growth_mib"`
	PrivateGrowthMIB   float64 `json:"private_growth_mib"`
	HeapGrowthMIB      float64 `json:"heap_growth_mib"`
	GoroutineGrowth    int     `json:"goroutine_growth"`
}

type anomalyStabilityReportSettings struct {
	MaxRSSGrowthMIB     float64 `json:"max_rss_growth_mib"`
	MaxPrivateGrowthMIB float64 `json:"max_private_growth_mib"`
	MaxHeapGrowthMIB    float64 `json:"max_heap_growth_mib"`
	MaxGoroutineGrowth  int     `json:"max_goroutine_growth"`
}

type anomalyStabilityReport struct {
	SchemaVersion         string    `json:"schema_version"`
	StartedAt             time.Time `json:"started_at"`
	FinishedAt            time.Time `json:"finished_at"`
	Status                string    `json:"status"`
	MinimumSmokeCompleted bool      `json:"minimum_smoke_completed"`
	Error                 string    `json:"error,omitempty"`

	Variant          string `json:"variant"`
	ModelVersion     string `json:"model_version"`
	ModelSpec        string `json:"model_spec"`
	ModelArtifact    string `json:"model_artifact_hash,omitempty"`
	ThresholdVersion string `json:"threshold_version"`

	DurationMS    int64 `json:"duration_ms"`
	TargetFPS     int   `json:"target_fps"`
	Streams       int   `json:"streams"`
	MapDownsample int   `json:"map_downsample"`

	Thresholds           anomalyStabilityReportSettings          `json:"thresholds"`
	Phases               map[string]*anomalyStabilityReportPhase `json:"phases"`
	FinalGoroutineGrowth int                                     `json:"final_goroutine_growth"`

	EvidenceScope string `json:"evidence_scope"`
}

func (r *anomalyStabilityReport) setMinimumSmoke() {
	r.MinimumSmokeCompleted = r.DurationMS >= int64(anomalyStabilityMinimumSmokeTime/time.Millisecond)
	if r.MinimumSmokeCompleted {
		r.Status = "passed"
	} else {
		r.Status = "development_smoke_passed"
	}
}

func anomalyStabilityResourceMIB[T ~int64 | ~uint64](value T) float64 {
	if signed := int64(value); signed < 0 {
		return float64(signed) / (1024 * 1024)
	}
	return float64(value) / (1024 * 1024)
}

func newAnomalyStabilityReportPhase(
	samples *anomalyStabilitySamples,
	resources stabilityResourceSummary,
	duration time.Duration,
) *anomalyStabilityReportPhase {
	return &anomalyStabilityReportPhase{
		DurationMS:             int64(duration / time.Millisecond),
		NormalFrames:           samples.normalFrames,
		AnomalyFrames:          samples.anomalyFrames,
		EventFrames:            samples.eventFrames,
		NormalInputEventFrames: samples.falseEventFrames,
		MinScore:               float64(samples.minScore),
		MaxScore:               float64(samples.maxScore),
		Latency: map[string]float64{
			"queue_wait_p50_ms":      percentileMS(samples.queueWait, 0.50),
			"queue_wait_p95_ms":      percentileMS(samples.queueWait, 0.95),
			"queue_wait_p99_ms":      percentileMS(samples.queueWait, 0.99),
			"inference_p50_ms":       percentileMS(samples.inference, 0.50),
			"inference_p95_ms":       percentileMS(samples.inference, 0.95),
			"inference_p99_ms":       percentileMS(samples.inference, 0.99),
			"frame_service_p50_ms":   percentileMS(samples.frameService, 0.50),
			"frame_service_p95_ms":   percentileMS(samples.frameService, 0.95),
			"frame_service_p99_ms":   percentileMS(samples.frameService, 0.99),
			"decision_p50_ms":        percentileMS(samples.decision, 0.50),
			"decision_p95_ms":        percentileMS(samples.decision, 0.95),
			"decision_p99_ms":        percentileMS(samples.decision, 0.99),
			"detection_event_p50_ms": percentileMS(samples.detectionEvent, 0.50),
			"detection_event_p95_ms": percentileMS(samples.detectionEvent, 0.95),
			"detection_event_p99_ms": percentileMS(samples.detectionEvent, 0.99),
		},
		RSSBaselineMIB:     anomalyStabilityResourceMIB(resources.baseline.workingSetBytes),
		RSSFinalMIB:        anomalyStabilityResourceMIB(resources.final.workingSetBytes),
		RSSPeakMIB:         anomalyStabilityResourceMIB(resources.peakRSSBytes),
		PrivateBaselineMIB: anomalyStabilityResourceMIB(resources.baseline.privateBytes),
		PrivateFinalMIB:    anomalyStabilityResourceMIB(resources.final.privateBytes),
		PrivatePeakMIB:     anomalyStabilityResourceMIB(resources.peakPrivateBytes),
		HeapBaselineMIB:    anomalyStabilityResourceMIB(resources.heapBaselineBytes),
		HeapFinalMIB:       anomalyStabilityResourceMIB(resources.heapFinalBytes),
		HeapPeakMIB:        anomalyStabilityResourceMIB(resources.heapPeakBytes),
		ProcessCPUSeconds:  resources.final.cpuTotal.Seconds() - resources.baseline.cpuTotal.Seconds(),
		GoroutinesPeak:     resources.goroutineMax,
		RSSGrowthMIB:       anomalyStabilityResourceMIB(int64(resources.final.workingSetBytes) - int64(resources.baseline.workingSetBytes)),
		PrivateGrowthMIB:   anomalyStabilityResourceMIB(int64(resources.final.privateBytes) - int64(resources.baseline.privateBytes)),
		HeapGrowthMIB:      anomalyStabilityResourceMIB(int64(resources.heapFinalBytes) - int64(resources.heapBaselineBytes)),
		GoroutineGrowth:    resources.goroutineFinal - resources.goroutineBaseline,
	}
}

func writeAnomalyStabilityReport(path string, report anomalyStabilityReport) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}

	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o600)
}
