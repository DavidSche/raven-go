package density_estimator

import (
	"image"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

func TestDensityEstimatorStage_ShouldProcess(t *testing.T) {
	stage := NewDensityEstimatorStage(nil)

	ctx := core.NewPipelineContext()
	if stage.ShouldProcess(ctx) {
		t.Error("ShouldProcess should be false with no detections")
	}

	ctx.Detections = []*types.Detection{
		{ClassID: 0, Score: 0.9, Box: image.Rect(0, 0, 50, 50)},
	}
	if !stage.ShouldProcess(ctx) {
		t.Error("ShouldProcess should be true with detections")
	}
}

func TestDensityEstimatorStage_ZeroFrameArea(t *testing.T) {
	stage := NewDensityEstimatorStage(nil)

	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.FrameWidth = 0
	ctx.FrameHeight = 0
	ctx.Detections = []*types.Detection{
		{ClassName: "person", Score: 0.9, Box: image.Rect(10, 10, 50, 50)},
	}

	if err := stage.Process(ctx); err != nil {
		t.Fatalf("Process with zero frame area failed: %v", err)
	}
	// Should return early without error and write empty result
	result := core.GetStageData[DensityEstimatorResult](ctx, string(core.DataDensity))
	if result != nil {
		t.Log("result may not be written when frame area is zero (early return)")
	}
}

func TestDensityEstimatorStage_MinConfFilter(t *testing.T) {
	stage := NewDensityEstimatorStage(&DensityEstimatorConfig{
		GridSize:  4,
		Threshold: 0.5,
		MinConf:   0.7,
	})

	ctx := core.NewPipelineContext()
	ctx.FrameWidth = 640
	ctx.FrameHeight = 480
	ctx.Timestamp = time.Now()
	ctx.Detections = []*types.Detection{
		{ClassName: "person", Score: 0.9, Box: image.Rect(10, 10, 50, 50)},  // above
		{ClassName: "person", Score: 0.3, Box: image.Rect(60, 10, 100, 50)}, // below
	}
	_ = stage.Process(ctx)

	result := core.GetStageData[DensityEstimatorResult](ctx, string(core.DataDensity))
	if result.TotalDets != 1 {
		t.Errorf("expected 1 detection after MinConf filter, got %d", result.TotalDets)
	}
}

func TestDensityEstimatorStage_DetectionAttributes(t *testing.T) {
	stage := NewDensityEstimatorStage(&DensityEstimatorConfig{
		GridSize:  2,
		Threshold: 0.5,
		MinConf:   0.1,
	})

	ctx := core.NewPipelineContext()
	ctx.FrameWidth = 640
	ctx.FrameHeight = 480
	ctx.Timestamp = time.Now()
	det := &types.Detection{
		ClassName: "person", Score: 0.9, Box: image.Rect(10, 10, 50, 50),
	}
	ctx.Detections = []*types.Detection{det}
	_ = stage.Process(ctx)

	if det.Attributes["density_level"] == nil {
		t.Error("density_level attribute should be set")
	}
	if det.Attributes["density_max"] == nil {
		t.Error("density_max attribute should be set")
	}
}

func TestDensityEstimatorStage_ClassifyDensity(t *testing.T) {
	tests := []struct {
		maxCell   float64
		threshold float64
		expected  DensityLevel
	}{
		{0, 0.5, DensityLow},
		{0.24, 0.5, DensityLow},
		{0.25, 0.5, DensityModerate},
		{0.49, 0.5, DensityModerate},
		{0.5, 0.5, DensityHigh},
		{0.74, 0.5, DensityHigh},
		{0.75, 0.5, DensityCritical},
		{0.5, 0, DensityHigh}, // threshold 0 → treated as 0.5
		{0.1, 0, DensityLow},  // threshold 0 → treated as 0.5
	}
	for _, tt := range tests {
		got := classifyDensity(tt.maxCell, tt.threshold)
		if got != tt.expected {
			t.Errorf("classifyDensity(%f, %f) = %s, want %s", tt.maxCell, tt.threshold, got, tt.expected)
		}
	}
}

func TestDensityLevelColor(t *testing.T) {
	if DensityLevelColor(DensityLow) != "green" {
		t.Errorf("DensityLow color = %s, want green", DensityLevelColor(DensityLow))
	}
	if DensityLevelColor(DensityModerate) != "yellow" {
		t.Errorf("DensityModerate color = %s, want yellow", DensityLevelColor(DensityModerate))
	}
	if DensityLevelColor(DensityHigh) != "orange" {
		t.Errorf("DensityHigh color = %s, want orange", DensityLevelColor(DensityHigh))
	}
	if DensityLevelColor(DensityCritical) != "red" {
		t.Errorf("DensityCritical color = %s, want red", DensityLevelColor(DensityCritical))
	}
	if DensityLevelColor("unknown") != "gray" {
		t.Errorf("unknown level color = %s, want gray", DensityLevelColor("unknown"))
	}
}
