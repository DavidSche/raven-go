// Package anomalyqualification contains the production replay aggregation
// contract for Scenario Qualification Profile v1. It converts immutable
// ground-truth and runtime replay records into Result v1 metrics; it never
// changes thresholds or declares a scenario qualified by itself.
package anomalyqualification

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"time"
)

func aggregateReplay(
	profile *Profile,
	profileSHA256 string,
	manifest *ReplayManifest,
	groundTruth []GroundTruthFrame,
	runtimeFrames []RuntimeFrame,
	qualificationSHA256 string,
	runtimeFramesSHA256 string,
) (*Result, *ReplayEvidence, error) {
	runtimeByID := make(map[int64]RuntimeFrame, len(runtimeFrames))
	for _, frame := range runtimeFrames {
		runtimeByID[frame.FrameID] = frame
	}

	groundTruth = normalizeGroundTruthFrames(groundTruth)
	uniqueNormalFrames := make(map[int64]struct{})
	anomalousFrames := make(map[int64][]ReplayRegion)
	anomalousRecordsByFrame := make(map[int64][]GroundTruthFrame)
	unseenFrameIDs := make(map[int64]struct{})
	instanceFrames := make(map[string][]GroundTruthFrame)
	for _, frame := range groundTruth {
		if frame.Anomalous {
			anomalousFrames[frame.FrameID] = append(anomalousFrames[frame.FrameID], frame.Regions...)
			anomalousRecordsByFrame[frame.FrameID] = append(anomalousRecordsByFrame[frame.FrameID], frame)
			if frame.Unseen {
				unseenFrameIDs[frame.FrameID] = struct{}{}
			}
			instanceFrames[frame.InstanceID] = append(instanceFrames[frame.InstanceID], frame)
		} else {
			uniqueNormalFrames[frame.FrameID] = struct{}{}
		}
	}

	buckets := newReplayBucketAggregator(manifest.ExposureHours)
	for _, frame := range groundTruth {
		if frame.Anomalous {
			buckets.addGroundTruthRecord(frame.Context, &frame, nil)
		}
	}

	normalDetectedFrames := int64(0)
	normalRuntimeRegions := int64(0)
	falseNormalRegions := int64(0)
	normalFramesWithFalseRegion := int64(0)
	falseEventFrames := int64(0)
	falseEvents := make(map[string]struct{})
	for frameID := range uniqueNormalFrames {
		runtime := runtimeByID[frameID]
		if runtime.Detected {
			normalDetectedFrames++
		}
		normalRuntimeRegions += int64(len(runtime.Regions))
		falseNormalRegions += int64(len(runtime.Regions))
		if len(runtime.Regions) > 0 {
			normalFramesWithFalseRegion++
		}
		if runtime.EventCreatedMonotonicNS != 0 {
			falseEventFrames++
			falseEvents[runtime.EventID] = struct{}{}
		}
		buckets.addGroundTruthRecord(runtime.Context, nil, &runtime)
	}

	detectedAnomalousFrames := int64(0)
	unseenAnomalousFrames := int64(0)
	detectedUnseenAnomalousFrames := int64(0)
	iou03Matches := int64(0)
	iou05Matches := int64(0)
	localizationSamples := 0
	for frameID, regions := range anomalousFrames {
		runtime := runtimeByID[frameID]
		gtRecords := anomalousRecordsByFrame[frameID]
		if len(gtRecords) == 0 {
			return nil, nil, fmt.Errorf("anomalous frame %d has no GT record", frameID)
		}
		if runtime.Detected {
			detectedAnomalousFrames++
			if _, frameIsUnseen := unseenFrameIDs[frameID]; frameIsUnseen {
				detectedUnseenAnomalousFrames++
			}
			for index := range gtRecords {
				buckets.addDetectedAnomalousFrame(gtRecords[index].Context, &gtRecords[index])
			}
		}
		if _, frameIsUnseen := unseenFrameIDs[frameID]; frameIsUnseen {
			unseenAnomalousFrames++
		}
		best := bestIoU(regions, runtime.Regions)
		localizationSamples++
		if best >= 0.3 {
			iou03Matches++
		}
		if best >= 0.5 {
			iou05Matches++
		}
	}

	unseenInstanceCount := int64(0)
	detectedUnseenInstanceCount := int64(0)
	n3Instances := int64(0)
	n5Instances := int64(0)
	firstDetectionLatencies := make([]float64, 0, len(instanceFrames))
	firstEventLatencies := make([]float64, 0, len(instanceFrames))
	failureSamples := make([]FailureSample, 0)
	for _, frames := range instanceFrames {
		sort.Slice(frames, func(i, j int) bool { return frames[i].FrameID < frames[j].FrameID })
		firstGT := frames[0]
		firstDetectionFrameID := int64(-1)
		firstEventFrameID := int64(-1)
		for _, frame := range frames {
			runtime := runtimeByID[frame.FrameID]
			if runtime.Detected && firstDetectionFrameID < 0 {
				firstDetectionFrameID = frame.FrameID
			}
			if runtime.EventCreatedMonotonicNS != 0 && firstEventFrameID < 0 {
				firstEventFrameID = frame.FrameID
			}
		}
		if firstGT.Unseen {
			unseenInstanceCount++
			if firstDetectionFrameID >= 0 {
				detectedUnseenInstanceCount++
			}
		}

		longestRun := longestDetectedRun(frames, runtimeByID)
		if longestRun >= 3 {
			n3Instances++
		}
		if longestRun >= 5 {
			n5Instances++
		}
		buckets.addInstance(firstGT.Context, firstGT.AnomalyType, firstGT.Unseen, firstDetectionFrameID >= 0, longestRun)
		if firstDetectionFrameID >= 0 {
			firstDetectionLatencies = append(firstDetectionLatencies, msBetween(
				firstGT.CaptureTime,
				runtimeByID[firstDetectionFrameID].CaptureTime,
			))
		} else {
			failureSamples = append(failureSamples, newFailureSample(firstGT, "no_detection_frame"))
		}
		if firstEventFrameID >= 0 {
			firstEventLatencies = append(firstEventLatencies, msBetween(
				firstGT.CaptureTime,
				runtimeByID[firstEventFrameID].CaptureTime,
			))
		} else {
			failureSamples = append(failureSamples, newFailureSample(firstGT, "no_event_frame"))
		}

		best := float64(0)
		for _, frame := range frames {
			best = math.Max(best, bestIoU(frame.Regions, runtimeByID[frame.FrameID].Regions))
		}
		if best < 0.3 {
			failureSamples = append(failureSamples, newFailureSample(firstGT, "localization_below_iou_03"))
		}
	}

	detectionToEventLatencies := make([]float64, 0)
	queueLatencies := collectLatencySamples(runtimeFrames, func(frame *RuntimeFrame) *float64 { return frame.QueueWaitMS })
	preprocessLatencies := collectLatencySamples(runtimeFrames, func(frame *RuntimeFrame) *float64 { return frame.PreprocessMS })
	ortLatencies := collectLatencySamples(runtimeFrames, func(frame *RuntimeFrame) *float64 { return frame.ORTRunMS })
	postprocessLatencies := collectLatencySamples(runtimeFrames, func(frame *RuntimeFrame) *float64 { return frame.PostprocessMS })
	ruleLatencies := collectLatencySamples(runtimeFrames, func(frame *RuntimeFrame) *float64 { return frame.RuleMS })
	eventLatencies := collectLatencySamples(runtimeFrames, func(frame *RuntimeFrame) *float64 { return frame.EventMS })
	detectionToEventByEventID := make(map[string]float64)
	for _, frame := range runtimeFrames {
		if frame.EventCreatedMonotonicNS == 0 || frame.EventID == "" {
			continue
		}
		latency := float64(frame.EventCreatedMonotonicNS-frame.DetectionMonotonicNS) / float64(time.Millisecond)
		if existing, exists := detectionToEventByEventID[frame.EventID]; !exists || latency < existing {
			detectionToEventByEventID[frame.EventID] = latency
		}
	}
	for _, latency := range detectionToEventByEventID {
		detectionToEventLatencies = append(detectionToEventLatencies, latency)
	}

	missedDuration := missedAnomalyDurationMS(groundTruth, runtimeByID)
	if unseenInstanceCount == 0 {
		return nil, nil, errors.New("at least one unseen anomaly instance is required")
	}
	if len(firstDetectionLatencies) == 0 || len(firstEventLatencies) == 0 {
		return nil, nil, errors.New("first detection and first event latency samples are required")
	}
	if len(detectionToEventLatencies) == 0 {
		return nil, nil, errors.New("detection-to-event latency samples are required")
	}
	if len(queueLatencies) == 0 || len(preprocessLatencies) == 0 || len(ortLatencies) == 0 ||
		len(postprocessLatencies) == 0 || len(ruleLatencies) == 0 || len(eventLatencies) == 0 {
		return nil, nil, errors.New("all pipeline stage latency samples are required")
	}

	stageLatencies := map[string]LatencySummary{
		"preprocess":         latencySummary(preprocessLatencies),
		"ort_run":            latencySummary(ortLatencies),
		"postprocess":        latencySummary(postprocessLatencies),
		"queue_wait":         latencySummary(queueLatencies),
		"rule":               latencySummary(ruleLatencies),
		"event":              latencySummary(eventLatencies),
		"detection_to_event": latencySummary(detectionToEventLatencies),
		"first_detection":    latencySummary(firstDetectionLatencies),
		"first_event":        latencySummary(firstEventLatencies),
	}

	result := &Result{
		SchemaVersion:            ResultSchema,
		ProfileVersion:           manifest.ProfileVersion,
		ProfileSHA256:            profileSHA256,
		ModelArtifactHash:        manifest.ModelArtifactHash,
		ThresholdVersion:         manifest.ThresholdVersion,
		RegionPolicyVersion:      manifest.RegionPolicyVersion,
		DecisionPolicyVersion:    manifest.DecisionPolicyVersion,
		ROIPolicyHash:            manifest.ROIPolicyHash,
		CalibrationContextSHA256: manifest.CalibrationContextSHA256,
		DataSplit:                manifest.DataSplit,
		ExposureHours:            manifest.ExposureHours,
		ActualSamples: MinimumSamples{
			NormalFrames:           replayInt64Ptr(int64(len(uniqueNormalFrames))),
			AnomalyInstances:       replayInt64Ptr(int64(len(instanceFrames))),
			UnseenAnomalyInstances: replayInt64Ptr(unseenInstanceCount),
		},
		FalseAlarmsPerHour:          replayFloatPtr(float64(len(falseEvents)) / *manifest.ExposureHours),
		NormalAnomalyFrameRate:      replayFloatPtr(float64(normalDetectedFrames) / float64(len(uniqueNormalFrames))),
		UnseenAnomalyInstanceRecall: replayFloatPtr(float64(detectedUnseenInstanceCount) / float64(unseenInstanceCount)),
		UnseenAnomalyFrameRecall:    replayFloatPtr(float64(detectedUnseenAnomalousFrames) / float64(unseenAnomalousFrames)),
		ConsecutiveDetectionRate: ConsecutiveDetectionThreshold{
			N3Min: replayFloatPtr(float64(n3Instances) / float64(len(instanceFrames))),
			N5Min: replayFloatPtr(float64(n5Instances) / float64(len(instanceFrames))),
		},
		QueueWaitLatencyMS:            latencyResult(queueLatencies),
		DetectionToEventLatencyMS:     latencyResult(detectionToEventLatencies),
		FirstDetectionLatencyMS:       latencyResult(firstDetectionLatencies),
		FirstEventLatencyMS:           latencyResult(firstEventLatencies),
		MissedAnomalyDurationMS:       replayFloatPtr(missedDuration),
		RegionWithoutImageAnomalyRate: replayFloatPtr(falseRegionRate(falseNormalRegions, normalRuntimeRegions)),
		Localization: LocalizationResult{
			IoU03Rate: replayFloatPtr(float64(iou03Matches) / float64(localizationSamples)),
			IoU05Rate: replayFloatPtr(float64(iou05Matches) / float64(localizationSamples)),
		},
		FailureSamples: &failureSamples,
	}

	evidence := &ReplayEvidence{
		SchemaVersion:       ReplayEvidenceSchema,
		ProfileVersion:      manifest.ProfileVersion,
		ProfileSHA256:       profileSHA256,
		QualificationSHA256: qualificationSHA256,
		RuntimeFramesSHA256: runtimeFramesSHA256,
		InputCounts: map[string]int64{
			"ground_truth_records": int64(len(groundTruth)),
			"runtime_frames":       int64(len(runtimeFrames)),
		},
		Counters: map[string]int64{
			"normal_frames":                     int64(len(uniqueNormalFrames)),
			"anomalous_frames":                  int64(len(anomalousFrames)),
			"anomaly_instances":                 int64(len(instanceFrames)),
			"unseen_anomaly_instances":          unseenInstanceCount,
			"detected_anomalous_frames":         detectedAnomalousFrames,
			"detected_unseen_anomalous_frames":  detectedUnseenAnomalousFrames,
			"detected_unseen_anomaly_instances": detectedUnseenInstanceCount,
			"normal_detected_frames":            normalDetectedFrames,
			"false_event_frames":                falseEventFrames,
			"false_events":                      int64(len(falseEvents)),
			"normal_runtime_regions":            normalRuntimeRegions,
			"false_normal_regions":              falseNormalRegions,
			"normal_frames_with_false_region":   normalFramesWithFalseRegion,
			"localization_iou_03_matches":       iou03Matches,
			"localization_iou_05_matches":       iou05Matches,
			"consecutive_n3_instances":          n3Instances,
			"consecutive_n5_instances":          n5Instances,
		},
		StageLatencies: stageLatencies,
		Buckets:        buckets.metrics(),
		GeneratedAt:    time.Now().UTC(),
	}
	return result, evidence, nil
}

type replayBucketAggregator struct {
	exposureHours *float64
	falseEventIDs map[string]map[string]map[string]struct{}
	anomalyType   map[string]*ReplayBucketMetrics
	timeBucket    map[string]*ReplayBucketMetrics
	lighting      map[string]*ReplayBucketMetrics
	roi           map[string]*ReplayBucketMetrics
	camera        map[string]*ReplayBucketMetrics
	stream        map[string]*ReplayBucketMetrics
	batch         map[string]*ReplayBucketMetrics
}

func newReplayBucketAggregator(exposureHours *float64) *replayBucketAggregator {
	return &replayBucketAggregator{
		exposureHours: exposureHours,
		falseEventIDs: make(map[string]map[string]map[string]struct{}),
		anomalyType:   make(map[string]*ReplayBucketMetrics),
		timeBucket:    make(map[string]*ReplayBucketMetrics),
		lighting:      make(map[string]*ReplayBucketMetrics),
		roi:           make(map[string]*ReplayBucketMetrics),
		camera:        make(map[string]*ReplayBucketMetrics),
		stream:        make(map[string]*ReplayBucketMetrics),
		batch:         make(map[string]*ReplayBucketMetrics),
	}
}

func (a *replayBucketAggregator) metricsFor(group, key string) *ReplayBucketMetrics {
	var selected map[string]*ReplayBucketMetrics
	switch group {
	case "anomaly_type":
		selected = a.anomalyType
	case "time_bucket":
		selected = a.timeBucket
	case "lighting":
		selected = a.lighting
	case "roi":
		selected = a.roi
	case "camera":
		selected = a.camera
	case "stream":
		selected = a.stream
	case "batch":
		selected = a.batch
	default:
		return nil
	}
	metric, exists := selected[key]
	if !exists {
		metric = &ReplayBucketMetrics{}
		selected[key] = metric
	}
	return metric
}

func (a *replayBucketAggregator) metricsForContext(context ReplayContext) []*ReplayBucketMetrics {
	return []*ReplayBucketMetrics{
		a.metricsFor("time_bucket", context.TimeBucket),
		a.metricsFor("lighting", context.Lighting),
		a.metricsFor("roi", context.ROIID),
		a.metricsFor("camera", context.CameraID),
		a.metricsFor("stream", context.StreamID),
		a.metricsFor("batch", context.BatchID),
	}
}

func (a *replayBucketAggregator) addFalseEvent(context ReplayContext, eventID string) {
	if eventID == "" {
		return
	}
	groups := []struct{ group, key string }{
		{"time_bucket", context.TimeBucket},
		{"lighting", context.Lighting},
		{"roi", context.ROIID},
		{"camera", context.CameraID},
		{"stream", context.StreamID},
		{"batch", context.BatchID},
	}
	for _, bucket := range groups {
		group, exists := a.falseEventIDs[bucket.group]
		if !exists {
			group = make(map[string]map[string]struct{})
			a.falseEventIDs[bucket.group] = group
		}
		events, exists := group[bucket.key]
		if !exists {
			events = make(map[string]struct{})
			group[bucket.key] = events
		}
		events[eventID] = struct{}{}
	}
}
func (a *replayBucketAggregator) addGroundTruthRecord(context ReplayContext, groundTruth *GroundTruthFrame, runtime *RuntimeFrame) {
	metrics := a.metricsForContext(context)
	if groundTruth != nil && groundTruth.Anomalous {
		a.metricsFor("anomaly_type", groundTruth.AnomalyType).GroundTruthRecordCount++
		a.metricsFor("anomaly_type", groundTruth.AnomalyType).AnomalousRecordCount++
		for _, metric := range metrics {
			metric.GroundTruthRecordCount++
			metric.AnomalousRecordCount++
		}
		return
	}

	if runtime == nil {
		return
	}
	if runtime.EventCreatedMonotonicNS != 0 {
		a.addFalseEvent(context, runtime.EventID)
	}
	for _, metric := range metrics {
		metric.GroundTruthRecordCount++
		metric.NormalFrameCount++
		if runtime.Detected {
			metric.DetectedNormalFrameCount++
		}
		metric.NormalRuntimeRegionCount += int64(len(runtime.Regions))
		metric.FalseNormalRegionCount += int64(len(runtime.Regions))
		if len(runtime.Regions) > 0 {
			metric.NormalFramesWithFalseRegionCount++
		}
		if runtime.EventCreatedMonotonicNS != 0 {
			metric.FalseEventFrameCount++
		}
	}
}

func (a *replayBucketAggregator) addDetectedAnomalousFrame(context ReplayContext, groundTruth *GroundTruthFrame) {
	metrics := a.metricsForContext(context)
	a.metricsFor("anomaly_type", groundTruth.AnomalyType).DetectedAnomalousFrameCount++
	for _, metric := range metrics {
		metric.DetectedAnomalousFrameCount++
	}
}

func (a *replayBucketAggregator) addInstance(context ReplayContext, anomalyType string, unseen bool, detected bool, longestRun int) {
	typeMetric := a.metricsFor("anomaly_type", anomalyType)
	typeMetric.AnomalyInstanceCount++
	if unseen {
		typeMetric.UnseenAnomalyInstanceCount++
		if detected {
			typeMetric.DetectedUnseenAnomalyInstanceCount++
		}
	}
	metrics := a.metricsForContext(context)
	for _, metric := range metrics {
		metric.AnomalyInstanceCount++
		if unseen {
			metric.UnseenAnomalyInstanceCount++
			if detected {
				metric.DetectedUnseenAnomalyInstanceCount++
			}
		}
		if longestRun >= 3 {
			metric.ConsecutiveN3InstanceCount++
		}
		if longestRun >= 5 {
			metric.ConsecutiveN5InstanceCount++
		}
	}
}

func (a *replayBucketAggregator) metrics() map[string]map[string]ReplayBucketMetrics {
	groups := map[string]map[string]*ReplayBucketMetrics{
		"anomaly_type": a.anomalyType,
		"time_bucket":  a.timeBucket,
		"lighting":     a.lighting,
		"roi":          a.roi,
		"camera":       a.camera,
		"stream":       a.stream,
		"batch":        a.batch,
	}
	result := make(map[string]map[string]ReplayBucketMetrics, len(groups))
	for group, bucketMetrics := range groups {
		result[group] = make(map[string]ReplayBucketMetrics, len(bucketMetrics))
		for key, metrics := range bucketMetrics {
			if metrics.NormalFrameCount != 0 {
				metrics.NormalAnomalyFrameRate = replayFloatPtr(float64(metrics.DetectedNormalFrameCount) / float64(metrics.NormalFrameCount))
			}
			if metrics.NormalFrameCount != 0 {
				metrics.NormalFramesWithFalseRegionRatio = replayFloatPtr(float64(metrics.NormalFramesWithFalseRegionCount) / float64(metrics.NormalFrameCount))
			}
			events := a.falseEventIDs[group][key]
			metrics.FalseEventCount = int64(len(events))
			if a.exposureHours != nil {
				metrics.FalseEventsPerHour = replayFloatPtr(float64(metrics.FalseEventCount) / *a.exposureHours)
			}
			if metrics.UnseenAnomalyInstanceCount != 0 {
				metrics.UnseenAnomalyInstanceRecall = replayFloatPtr(float64(metrics.DetectedUnseenAnomalyInstanceCount) / float64(metrics.UnseenAnomalyInstanceCount))
			}
			result[group][key] = *metrics
		}
	}
	return result
}
