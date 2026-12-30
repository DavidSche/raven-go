package types

import (
	"image"
	"testing"
)

func TestInferenceResultPool_AnomalyLifecycle(t *testing.T) {
	first := AcquireInferenceResult()
	first.ChannelID = "camera"
	first.ModelKey = "anomaly"
	first.TaskType = "anomaly"
	first.Events = []ROIEvent{{EventType: "old"}}
	first.StageData = map[string]any{"old": true}
	first.Anomaly = &AnomalySummary{
		Score:           0.9,
		AnomalyMap:      make([]float32, 16),
		Timeline:        AnomalyFrameTimeline{FrameID: 99},
		ProjectionStats: AnomalyProjectionStats{DetectedRegionCount: 2},
	}
	first.Detections = append(first.Detections, &Detection{
		ClassName:  "anomaly",
		Box:        image.Rect(1, 2, 3, 4),
		Attributes: map[string]any{"region_trace_id": "old"},
	})

	ReleaseInferenceResult(first)

	second := AcquireInferenceResult()
	if second.ChannelID != "" || second.ModelKey != "" || second.TaskType != "" {
		t.Fatalf("pool retained scalars: %+v", second)
	}
	if second.Anomaly != nil || len(second.Events) != 0 || second.StageData != nil {
		t.Fatalf("pool retained anomaly/event/stage state: %+v", second)
	}
	if len(second.Detections) != 0 {
		t.Fatalf("pool retained detections: %+v", second.Detections)
	}
	ReleaseInferenceResult(second)
}
