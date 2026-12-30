package density_estimator

import (
	"image"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

func TestDensityEstimatorStage_Name(t *testing.T) {
	stage := NewDensityEstimatorStage(nil)
	if stage.Name() != core.StageDensityEstimator {
		t.Errorf("expected %s, got %s", core.StageDensityEstimator, stage.Name())
	}
}

func TestDensityEstimatorStage_Process(t *testing.T) {
	cfg := &DensityEstimatorConfig{
		GridSize:  4,
		Threshold: 0.5,
		MinConf:   0.25,
	}
	stage := NewDensityEstimatorStage(cfg)

	ctx := core.NewPipelineContext()
	ctx.FrameWidth = 640
	ctx.FrameHeight = 480
	ctx.Timestamp = time.Now()
	ctx.Detections = []*types.Detection{
		{ClassName: "person", Score: 0.9, Box: image.Rect(10, 10, 50, 50)},
		{ClassName: "person", Score: 0.85, Box: image.Rect(60, 10, 100, 50)},
		{ClassName: "person", Score: 0.8, Box: image.Rect(110, 10, 150, 50)},
	}

	err := stage.Process(ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	result := core.GetStageData[DensityEstimatorResult](ctx, string(core.DataDensity))
	if result == nil {
		t.Fatal("expected density in StageData")
	}
	if result.TotalDets != 3 {
		t.Errorf("expected 3 detections, got %d", result.TotalDets)
	}
	if result.Grid == nil {
		t.Fatal("expected grid to be non-nil")
	}
	if result.Grid.Rows != 4 || result.Grid.Cols != 4 {
		t.Errorf("expected 4x4 grid, got %dx%d", result.Grid.Rows, result.Grid.Cols)
	}
}

func TestDensityEstimatorStage_TargetClass(t *testing.T) {
	cfg := &DensityEstimatorConfig{
		GridSize:    4,
		Threshold:   0.5,
		TargetClass: "person",
		MinConf:     0.25,
	}
	stage := NewDensityEstimatorStage(cfg)

	ctx := core.NewPipelineContext()
	ctx.FrameWidth = 640
	ctx.FrameHeight = 480
	ctx.Timestamp = time.Now()
	ctx.Detections = []*types.Detection{
		{ClassName: "person", Score: 0.9, Box: image.Rect(10, 10, 50, 50)},
		{ClassName: "car", Score: 0.9, Box: image.Rect(60, 10, 100, 50)}, // filtered out
	}

	_ = stage.Process(ctx)
	result := core.GetStageData[DensityEstimatorResult](ctx, string(core.DataDensity))
	if result.TotalDets != 1 {
		t.Errorf("expected 1 detection (car filtered), got %d", result.TotalDets)
	}
}

func TestClassifyDensity(t *testing.T) {
	tests := []struct {
		maxCell   float64
		threshold float64
		expected  DensityLevel
	}{
		{0.1, 0.5, DensityLow},
		{0.3, 0.5, DensityModerate},
		{0.6, 0.5, DensityHigh},
		{0.9, 0.5, DensityCritical},
	}
	for _, tt := range tests {
		got := classifyDensity(tt.maxCell, tt.threshold)
		if got != tt.expected {
			t.Errorf("classifyDensity(%v, %v) = %v, want %v", tt.maxCell, tt.threshold, got, tt.expected)
		}
	}
}
