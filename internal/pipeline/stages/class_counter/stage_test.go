package class_counter

import (
	"image"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

func TestClassCounterStage_Name(t *testing.T) {
	stage := NewClassCounterStage(nil)
	if stage.Name() != core.StageClassCounter {
		t.Errorf("expected %s, got %s", core.StageClassCounter, stage.Name())
	}
}

func TestClassCounterStage_ShouldProcess(t *testing.T) {
	stage := NewClassCounterStage(&ClassCounterConfig{
		ClassLabels: []string{"RBC", "WBC", "Platelet"},
	})

	ctx := core.NewPipelineContext()
	if stage.ShouldProcess(ctx) {
		t.Error("should not process with no detections")
	}

	ctx.Detections = []*types.Detection{
		{ClassID: 0, ClassName: "RBC", Score: 0.9, Box: image.Rect(10, 10, 50, 50)},
	}
	if !stage.ShouldProcess(ctx) {
		t.Error("should process with detections")
	}
}

func TestClassCounterStage_Process(t *testing.T) {
	cfg := &ClassCounterConfig{
		ClassLabels: []string{"RBC", "WBC", "Platelet"},
		MinConf:     0.25,
	}
	stage := NewClassCounterStage(cfg)

	ctx := core.NewPipelineContext()
	ctx.FrameWidth = 640
	ctx.FrameHeight = 480
	ctx.Timestamp = time.Now()
	ctx.Detections = []*types.Detection{
		{ClassID: 0, ClassName: "RBC", Score: 0.9, Box: image.Rect(10, 10, 50, 50)},
		{ClassID: 0, ClassName: "RBC", Score: 0.8, Box: image.Rect(60, 10, 100, 50)},
		{ClassID: 1, ClassName: "WBC", Score: 0.85, Box: image.Rect(110, 10, 150, 50)},
		{ClassID: 2, ClassName: "Platelet", Score: 0.7, Box: image.Rect(160, 10, 180, 30)},
		{ClassID: 3, ClassName: "Noise", Score: 0.1, Box: image.Rect(200, 10, 220, 30)}, // below min_conf
	}

	err := stage.Process(ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	result := core.GetStageData[ClassCounterResult](ctx, string(core.DataClassCounts))
	if result == nil {
		t.Fatal("expected class_counts in StageData")
	}

	if result.Counts["RBC"].Count != 2 {
		t.Errorf("expected RBC count 2, got %d", result.Counts["RBC"].Count)
	}
	if result.Counts["WBC"].Count != 1 {
		t.Errorf("expected WBC count 1, got %d", result.Counts["WBC"].Count)
	}
	if result.Counts["Platelet"].Count != 1 {
		t.Errorf("expected Platelet count 1, got %d", result.Counts["Platelet"].Count)
	}
	if result.Total != 4 {
		t.Errorf("expected total 4, got %d", result.Total)
	}
}

func TestClassCounterStage_SlidingWindow(t *testing.T) {
	cfg := &ClassCounterConfig{
		ClassLabels: []string{"car"},
		WindowMs:    1000,
		MinConf:     0.25,
	}
	stage := NewClassCounterStage(cfg)

	now := time.Now()

	// Frame 1: add 3 cars
	ctx1 := core.NewPipelineContext()
	ctx1.FrameWidth = 640
	ctx1.FrameHeight = 480
	ctx1.Timestamp = now
	ctx1.Detections = []*types.Detection{
		{ClassName: "car", Score: 0.9, Box: image.Rect(10, 10, 50, 50)},
		{ClassName: "car", Score: 0.8, Box: image.Rect(60, 10, 100, 50)},
		{ClassName: "car", Score: 0.85, Box: image.Rect(110, 10, 150, 50)},
	}
	_ = stage.Process(ctx1)
	result1 := core.GetStageData[ClassCounterResult](ctx1, string(core.DataClassCounts))
	if result1.Counts["car"].Count != 3 {
		t.Errorf("expected car count 3, got %d", result1.Counts["car"].Count)
	}

	// Frame 2: 1.5s later (outside window), add 1 car — old 3 should be evicted
	ctx2 := core.NewPipelineContext()
	ctx2.FrameWidth = 640
	ctx2.FrameHeight = 480
	ctx2.Timestamp = now.Add(1500 * time.Millisecond)
	ctx2.Detections = []*types.Detection{
		{ClassName: "car", Score: 0.9, Box: image.Rect(10, 10, 50, 50)},
	}
	_ = stage.Process(ctx2)
	result2 := core.GetStageData[ClassCounterResult](ctx2, string(core.DataClassCounts))
	if result2.Counts["car"].Count != 1 {
		t.Errorf("expected car count 1 after window expiry, got %d", result2.Counts["car"].Count)
	}
}

func TestClassCounterStage_AllLabels(t *testing.T) {
	cfg := &ClassCounterConfig{
		ClassLabels: []string{}, // empty = all classes
		MinConf:     0.25,
	}
	stage := NewClassCounterStage(cfg)

	ctx := core.NewPipelineContext()
	ctx.FrameWidth = 640
	ctx.FrameHeight = 480
	ctx.Timestamp = time.Now()
	ctx.Detections = []*types.Detection{
		{ClassName: "cat", Score: 0.9, Box: image.Rect(10, 10, 50, 50)},
		{ClassName: "dog", Score: 0.8, Box: image.Rect(60, 10, 100, 50)},
	}

	_ = stage.Process(ctx)
	result := core.GetStageData[ClassCounterResult](ctx, string(core.DataClassCounts))
	if result.Counts["cat"].Count != 1 {
		t.Errorf("expected cat count 1, got %d", result.Counts["cat"].Count)
	}
	if result.Counts["dog"].Count != 1 {
		t.Errorf("expected dog count 1, got %d", result.Counts["dog"].Count)
	}
}
