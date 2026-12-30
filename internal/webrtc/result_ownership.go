package webrtc

import (
	"maps"
	"slices"

	"github.com/DavidSche/raven-go/pkg/types"
)

// cloneResultForDisplay creates an independent snapshot for asynchronous
// WebRTC metadata consumers. InferenceResult is returned to the object pool
// immediately after PushResult returns, so shared Detection/Event/StageData
// references must not be retained here.
func cloneResultForDisplay(
	result *types.InferenceResult,
	detections []*types.Detection,
	drawConfig map[string]any,
) *types.InferenceResult {
	if result == nil {
		return nil
	}

	synced := *result
	synced.Detections = types.CloneDetections(detections)
	synced.Events = cloneROIEventsForDisplay(result.Events)
	synced.StageData = maps.Clone(result.StageData)
	synced.DrawConfig = maps.Clone(drawConfig)
	synced.ActiveScenarios = slices.Clone(result.ActiveScenarios)
	// The anomaly map is an internal runtime artifact owned by the pooled
	// result. Client-facing data is carried by StageData["anomaly_overlay"].
	synced.Anomaly = nil
	return &synced
}

func cloneROIEventsForDisplay(events []types.ROIEvent) []types.ROIEvent {
	if len(events) == 0 {
		return nil
	}
	cloned := make([]types.ROIEvent, len(events))
	for i, event := range events {
		cloned[i] = event
		if event.Detection != nil {
			cloned[i].Detection = types.CloneDetection(event.Detection)
		}
		if event.Attributes != nil {
			cloned[i].Attributes = maps.Clone(event.Attributes)
		}
	}
	return cloned
}
