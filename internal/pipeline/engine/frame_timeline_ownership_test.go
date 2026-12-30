package engine

import (
	"testing"
	"time"

	"github.com/DavidSche/raven-go/pkg/types"
)

func TestFrameTimelineStore_DetectionsSurviveResultRelease(t *testing.T) {
	store := NewFrameTimelineStore(4, 5*time.Second)
	result := &types.InferenceResult{
		ChannelID: "ch-timeline",
		FrameID:   12,
		ModelKey:  "detect",
		StreamPTS: 120 * time.Millisecond,
		Detections: []*types.Detection{
			{
				ClassID:        3,
				ClassName:      "defect",
				Score:          0.91,
				Source:         types.DetectionSourceAnomaly,
				ScoreSemantics: types.ScoreSemanticsAnomalyPeak,
				TrackID:        0,
				Attributes: map[string]any{
					"region_trace_id": "trace-12",
				},
			},
		},
	}

	store.UpdateModelResult("ch-timeline", result)
	types.ReleaseInferenceResult(result)

	detections := store.LatestDetectDetections("ch-timeline")
	if len(detections) != 1 {
		t.Fatalf("timeline retained %d detections after source release, want 1", len(detections))
	}
	got := detections[0]
	if got == nil || got.ClassID != 3 || got.ClassName != "defect" || got.Score != 0.91 {
		t.Fatalf("timeline detection lost payload: %+v", got)
	}
	if got.Source != types.DetectionSourceAnomaly || got.ScoreSemantics != types.ScoreSemanticsAnomalyPeak {
		t.Fatalf("timeline detection lost semantics: %+v", got)
	}
	if got.Attributes["region_trace_id"] != "trace-12" {
		t.Fatalf("timeline detection lost attributes: %+v", got.Attributes)
	}
	if got.Attributes["anything"] != nil {
		t.Fatal("timeline detection attributes unexpectedly mutated")
	}
}
