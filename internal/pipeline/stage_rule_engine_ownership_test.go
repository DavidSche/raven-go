package pipeline

import (
	"image"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

func TestRuleEngineStageV2_EventDetectionsSurviveResultRelease(t *testing.T) {
	result := types.AcquireInferenceResult()
	result.FrameID = 36
	result.ModelKey = "detect"
	result.StreamPTS = 360 * time.Millisecond
	result.Detections = []*types.Detection{{
		ClassID:    1,
		ClassName:  "person",
		Score:      0.94,
		TrackID:    3,
		Box:        image.Rect(12, 24, 48, 60),
		KeyPoints:  []types.KeyPoint{{X: 13, Y: 25, Score: 0.7}},
		Attributes: map[string]any{"region_trace_id": "trace-36"},
	}}
	originalDetection := result.Detections[0]

	engine := &mockRuleEvaluator{
		hasROIRules: true,
		processFn: func(dets []*types.Detection, _, _ int, _ *core.RuleContext) ([]*types.Detection, []*core.RuleEvent) {
			return dets, []*core.RuleEvent{{
				EventType:  "intrusion",
				TrackID:    3,
				ScenarioID: "scenario-ownership",
				Detection:  dets[0],
				Attributes: map[string]any{"alert_trace_id": "alert-36"},
			}}
		},
	}
	stage := NewRuleEngineStageV2(engine, nil)

	ctx := core.NewPipelineContext()
	ctx.ChannelID = "ch-event-ownership"
	ctx.Result = result
	ctx.Detections = result.Detections

	if err := stage.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	types.ReleaseInferenceResult(result)

	if len(ctx.Events) != 1 || ctx.Events[0].Detection == nil {
		t.Fatalf("published event lost detection: %#v", ctx.Events)
	}
	event := ctx.Events[0]
	if event.Detection == originalDetection {
		t.Fatal("published event retained the pooled detection pointer")
	}
	if event.Detection.ClassName != "person" || event.Detection.TrackID != 3 {
		t.Fatalf("published event lost detection payload: %+v", event.Detection)
	}
	if len(event.Detection.KeyPoints) != 1 || event.Detection.KeyPoints[0].X != 13 {
		t.Fatalf("published event lost keypoints: %+v", event.Detection.KeyPoints)
	}
	if event.Attributes["alert_trace_id"] != "alert-36" {
		t.Fatalf("published event lost attributes: %+v", event.Attributes)
	}

	if len(result.Events) != 1 || result.Events[0].Detection != nil {
		t.Fatalf("released result event detection was not cleared: %#v", result.Events)
	}
}
