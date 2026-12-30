package utils

import "github.com/DavidSche/raven-go/pkg/types"

// FilterStats reports production region projection accounting. Filtered is
// the number of input regions removed by topology policy after the anomaly
// confidence/minimum-size exemptions.
type FilterStats struct {
	InputCount    int
	OutputCount   int
	FilteredCount int
}

func isAnomalyProjection(det *types.Detection) bool {
	return det != nil && det.Source == types.DetectionSourceAnomaly && det.ScoreSemantics == types.ScoreSemanticsAnomalyPeak
}

// shouldKeepAnomalyProjection keeps regions selected by the model's region
// policy. anomaly_peak is not detection confidence, so MinConf and MinBoxSize
// are exempt. Class whitelist and MaxObjects remain topology policy.
func shouldKeepAnomalyProjection(det *types.Detection, cfg *FilterConfig) bool {
	if len(cfg.FilterClasses) == 0 {
		return true
	}
	for _, classID := range cfg.FilterClasses {
		if det.ClassID == classID {
			return true
		}
	}
	return false
}

// FilterDetectionsWithStats applies static filter policy and reports the
// production projection counts.
func FilterDetectionsWithStats(detections []*types.Detection, cfg *FilterConfig) ([]*types.Detection, FilterStats) {
	if cfg == nil {
		cfg = DefaultFilterConfig()
	}
	stats := FilterStats{InputCount: len(detections)}
	output := make([]*types.Detection, 0, len(detections))
	for _, det := range detections {
		keep := isAnomalyProjection(det) && shouldKeepAnomalyProjection(det, cfg)
		if !keep {
			continue
		}
		output = append(output, det)
		if cfg.MaxObjects > 0 && len(output) >= cfg.MaxObjects {
			break
		}
	}
	stats.OutputCount = len(output)
	stats.FilteredCount = stats.InputCount - stats.OutputCount
	return output, stats
}
