package scenario

func finalizeAnomalyStabilityReport(report *anomalyStabilityReport, failed bool) {
	if failed {
		if report.Error == "" {
			report.Error = "anomaly stability smoke failed"
		}
		report.Status = "failed"
		report.MinimumSmokeCompleted = false
		return
	}
	if report.Status == "" {
		report.Status = "development_smoke_passed"
	}
}
