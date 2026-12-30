package stages

import (
	"image"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

func TestOverlayStageV2_DetectionsSurviveResultRelease(t *testing.T) {
	stage := NewOverlayStageV2(time.Second)
	result := types.AcquireInferenceResult()
	result.FrameID = 24
	result.ModelKey = "detect"
	result.StreamPTS = 240 * time.Millisecond
	result.Detections = []*types.Detection{{
		ClassID:        4,
		ClassName:      "defect",
		Score:          0.93,
		Box:            image.Rect(10, 20, 40, 50),
		Source:         types.DetectionSourceAnomaly,
		ScoreSemantics: types.ScoreSemanticsAnomalyPeak,
		KeyPoints:      []types.KeyPoint{{X: 11, Y: 21, Score: 0.8}},
		Attributes:     map[string]any{"region_trace_id": "trace-24"},
	}}
	originalDetection := result.Detections[0]

	ctx := core.NewPipelineContext()
	ctx.ChannelID = "ch-overlay-ownership"
	ctx.Result = result
	ctx.Detections = result.Detections
	ctx.OverlayCtx = &core.OverlayContext{Cache: types.NewOverlayCache(), MaxAge: time.Second}

	if err := stage.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	types.ReleaseInferenceResult(result)

	data := ctx.OverlayCtx.Cache.Get(ctx.ChannelID)
	if data == nil {
		t.Fatal("overlay cache lost data after source release")
	}
	if len(data.Detections) != 1 || data.Detections[0] == nil {
		t.Fatalf("overlay cache detection was cleared: %#v", data.Detections)
	}
	if data.Detections[0] == originalDetection {
		t.Fatal("overlay cache retained the pooled detection pointer")
	}
	got := data.Detections[0]
	if got.ClassName != "defect" || got.Score != 0.93 {
		t.Fatalf("overlay cache lost detection payload: %+v", got)
	}
	if got.Source != types.DetectionSourceAnomaly || got.ScoreSemantics != types.ScoreSemanticsAnomalyPeak {
		t.Fatalf("overlay cache lost semantics: %+v", got)
	}
	if len(got.KeyPoints) != 1 || got.KeyPoints[0].X != 11 {
		t.Fatalf("overlay cache lost keypoints: %+v", got.KeyPoints)
	}
	if got.Attributes["region_trace_id"] != "trace-24" {
		t.Fatalf("overlay cache lost attributes: %+v", got.Attributes)
	}
}
