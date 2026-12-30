// Package anomalyqualification contains the production replay aggregation
// contract for Scenario Qualification Profile v1. It converts immutable
// ground-truth and runtime replay records into Result v1 metrics; it never
// changes thresholds or declares a scenario qualified by itself.
package anomalyqualification

import (
	"math"
	"sort"
	"time"
)

func normalizeGroundTruthFrames(frames []GroundTruthFrame) []GroundTruthFrame {
	type instanceKey struct {
		frameID    int64
		instanceID string
		anomalous  bool
	}
	normalized := make([]GroundTruthFrame, 0, len(frames))
	indexes := make(map[instanceKey]int, len(frames))
	for _, frame := range frames {
		key := instanceKey{frameID: frame.FrameID, instanceID: frame.InstanceID, anomalous: frame.Anomalous}
		index, exists := indexes[key]
		if !exists {
			clone := frame
			clone.Regions = append([]ReplayRegion(nil), frame.Regions...)
			normalized = append(normalized, clone)
			indexes[key] = len(normalized) - 1
			continue
		}
		normalized[index].Regions = append(normalized[index].Regions, frame.Regions...)
	}
	return normalized
}

func missedAnomalyDurationMS(groundTruth []GroundTruthFrame, runtimeByID map[int64]RuntimeFrame) float64 {
	frameIDs := make([]int64, 0, len(groundTruth))
	framesByID := make(map[int64]GroundTruthFrame, len(groundTruth))
	for _, frame := range groundTruth {
		if _, exists := framesByID[frame.FrameID]; !exists {
			framesByID[frame.FrameID] = frame
			frameIDs = append(frameIDs, frame.FrameID)
		}
	}
	sort.Slice(frameIDs, func(i, j int) bool { return frameIDs[i] < frameIDs[j] })

	intervals := make([]float64, 0, len(frameIDs))
	for index := 1; index < len(frameIDs); index++ {
		previous := framesByID[frameIDs[index-1]]
		current := framesByID[frameIDs[index]]
		interval := current.CaptureTime.Sub(previous.CaptureTime).Seconds() * 1000
		if interval >= 0 {
			intervals = append(intervals, interval)
		}
	}
	sort.Float64s(intervals)
	defaultInterval := 0.0
	if len(intervals) != 0 {
		defaultInterval = intervals[len(intervals)/2]
	}

	missed := 0.0
	for index, frameID := range frameIDs {
		frame := framesByID[frameID]
		if !frame.Anomalous || runtimeByID[frameID].Detected {
			continue
		}
		if index+1 < len(frameIDs) {
			next := framesByID[frameIDs[index+1]]
			if interval := next.CaptureTime.Sub(frame.CaptureTime).Seconds() * 1000; interval >= 0 {
				missed += interval
				continue
			}
		}
		missed += defaultInterval
	}
	return missed
}

func longestDetectedRun(frames []GroundTruthFrame, runtimeByID map[int64]RuntimeFrame) int {
	longest := 0
	current := 0
	for _, frame := range frames {
		if runtimeByID[frame.FrameID].Detected {
			current++
			longest = max(longest, current)
			continue
		}
		current = 0
	}
	return longest
}

func collectLatencySamples(frames []RuntimeFrame, selector func(*RuntimeFrame) *float64) []float64 {
	samples := make([]float64, 0, len(frames))
	for index := range frames {
		if value := selector(&frames[index]); value != nil && !math.IsNaN(*value) && !math.IsInf(*value, 0) && *value >= 0 {
			samples = append(samples, *value)
		}
	}
	return samples
}

func latencySummary(samples []float64) LatencySummary {
	summary := LatencySummary{SampleCount: len(samples)}
	if len(samples) == 0 {
		return summary
	}
	summary.P50MS = replayFloatPtr(percentile(samples, 0.50))
	summary.P95MS = replayFloatPtr(percentile(samples, 0.95))
	summary.P99MS = replayFloatPtr(percentile(samples, 0.99))
	return summary
}

func latencyResult(samples []float64) LatencyResult {
	if len(samples) == 0 {
		return LatencyResult{}
	}
	return LatencyResult{
		P95MS: replayFloatPtr(percentile(samples, 0.95)),
		P99MS: replayFloatPtr(percentile(samples, 0.99)),
	}
}

func percentile(samples []float64, probability float64) float64 {
	if len(samples) == 0 {
		return 0
	}
	sorted := append([]float64(nil), samples...)
	sort.Float64s(sorted)
	index := int(math.Ceil(probability*float64(len(sorted)))) - 1
	if index < 0 {
		index = 0
	}
	if index >= len(sorted) {
		index = len(sorted) - 1
	}
	return sorted[index]
}

func bestIoU(groundTruth, runtime []ReplayRegion) float64 {
	best := 0.0
	for _, gt := range groundTruth {
		for _, prediction := range runtime {
			best = math.Max(best, iou(gt, prediction))
		}
	}
	return best
}

func iou(a, b ReplayRegion) float64 {
	left := math.Max(a.X, b.X)
	top := math.Max(a.Y, b.Y)
	right := math.Min(a.X+a.Width, b.X+b.Width)
	bottom := math.Min(a.Y+a.Height, b.Y+b.Height)
	if right <= left || bottom <= top {
		return 0
	}
	intersection := (right - left) * (bottom - top)
	union := a.Width*a.Height + b.Width*b.Height - intersection
	if union <= 0 {
		return 0
	}
	return intersection / union
}

func falseRegionRate(falseRegions, totalRegions int64) float64 {
	if totalRegions == 0 {
		return 0
	}
	return float64(falseRegions) / float64(totalRegions)
}

func newFailureSample(frame GroundTruthFrame, reason string) FailureSample {
	return FailureSample{
		InstanceID:  frame.InstanceID,
		AnomalyType: frame.AnomalyType,
		Bucket:      frame.Bucket,
		Reason:      reason,
	}
}

func msBetween(from, to time.Time) float64 {
	return to.Sub(from).Seconds() * 1000
}
