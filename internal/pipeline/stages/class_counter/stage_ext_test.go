package class_counter

import (
	"image"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

func TestClassCounterStage_MinConfFilter(t *testing.T) {
	stage := NewClassCounterStage(&ClassCounterConfig{
		ClassLabels: []string{"person"},
		MinConf:     0.5,
	})

	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.Detections = []*types.Detection{
		{ClassName: "person", Score: 0.9, Box: image.Rect(10, 10, 50, 50)},  // above
		{ClassName: "person", Score: 0.3, Box: image.Rect(60, 10, 100, 50)}, // below
	}
	_ = stage.Process(ctx)

	result := core.GetStageData[ClassCounterResult](ctx, string(core.DataClassCounts))
	if result.Counts["person"].Count != 1 {
		t.Errorf("expected count 1 (1 filtered), got %d", result.Counts["person"].Count)
	}
}

func TestClassCounterStage_EmptyClassName(t *testing.T) {
	stage := NewClassCounterStage(&ClassCounterConfig{
		ClassLabels: []string{},
	})

	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.Detections = []*types.Detection{
		{ClassName: "", Score: 0.9, Box: image.Rect(10, 10, 50, 50)},
	}
	_ = stage.Process(ctx)

	result := core.GetStageData[ClassCounterResult](ctx, string(core.DataClassCounts))
	if result.Total != 0 {
		t.Errorf("expected total 0 for empty class name, got %d", result.Total)
	}
}

func TestClassCounterStage_CumulativeTotal(t *testing.T) {
	stage := NewClassCounterStage(&ClassCounterConfig{
		ClassLabels: []string{"car"},
		WindowMs:    0, // cumulative mode
	})

	now := time.Now()

	for i := 0; i < 3; i++ {
		ctx := core.NewPipelineContext()
		ctx.Timestamp = now.Add(time.Duration(i) * 100 * time.Millisecond)
		ctx.Detections = []*types.Detection{
			{ClassName: "car", Score: 0.9, Box: image.Rect(10, 10, 50, 50)},
		}
		_ = stage.Process(ctx)
	}

	if stage.Counts["car"].CumTotal != 3 {
		t.Errorf("expected cumulative total 3 across 3 frames, got %d", stage.Counts["car"].CumTotal)
	}
}

func TestClassCounterStage_NoDetections(t *testing.T) {
	stage := NewClassCounterStage(&ClassCounterConfig{
		ClassLabels: []string{"car"},
	})

	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	if err := stage.Process(ctx); err != nil {
		t.Fatalf("Process with no detections failed: %v", err)
	}

	result := core.GetStageData[ClassCounterResult](ctx, string(core.DataClassCounts))
	if result.Total != 0 {
		t.Errorf("expected total 0 with no detections, got %d", result.Total)
	}
}

func TestClassCounterStage_DetectionAttributes(t *testing.T) {
	stage := NewClassCounterStage(&ClassCounterConfig{
		ClassLabels: []string{"person"},
	})

	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	det := &types.Detection{
		ClassName: "person", Score: 0.9, Box: image.Rect(10, 10, 50, 50),
	}
	ctx.Detections = []*types.Detection{det}
	_ = stage.Process(ctx)

	if det.Attributes["class_count"] != 1 {
		t.Errorf("expected class_count=1, got %v", det.Attributes["class_count"])
	}
	if det.Attributes["class_cum_total"] != 1 {
		t.Errorf("expected class_cum_total=1, got %v", det.Attributes["class_cum_total"])
	}
}
