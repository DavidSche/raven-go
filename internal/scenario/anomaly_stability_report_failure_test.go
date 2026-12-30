package scenario

import (
	"testing"
	"time"
)

func TestAnomalyStabilityReportFailureStatus(t *testing.T) {
	report := anomalyStabilityReport{
		SchemaVersion: "raven-anomaly-minimum-smoke-report-v1",
		DurationMS:    int64(anomalyStabilityMinimumSmokeTime / time.Millisecond),
	}
	report.setMinimumSmoke()
	finalizeAnomalyStabilityReport(&report, true)

	if report.Status != "failed" {
		t.Fatalf("status = %q, want failed", report.Status)
	}
	if report.MinimumSmokeCompleted {
		t.Fatal("MinimumSmokeCompleted = true for a failed smoke, want false")
	}
	if report.Error == "" {
		t.Fatal("Error is empty for a failed smoke, want failure text")
	}
}
