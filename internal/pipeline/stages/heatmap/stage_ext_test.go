package heatmap

import (
	"image"
	"math"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

func TestHeatmapStage_ShouldProcess(t *testing.T) {
	stage := NewHeatmapStage(nil)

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

func TestHeatmapStage_Process_ZeroFrameArea(t *testing.T) {
	stage := NewHeatmapStage(nil)

	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.FrameWidth = 0
	ctx.FrameHeight = 0
	ctx.Detections = []*types.Detection{
		{ClassID: 0, Score: 0.9, Box: image.Rect(10, 10, 50, 50)},
	}

	if err := stage.Process(ctx); err != nil {
		t.Fatalf("Process with zero frame area failed: %v", err)
	}
}

func TestHeatmapStage_Process_MinConfFilter(t *testing.T) {
	stage := NewHeatmapStage(&HeatmapConfig{
		Resolution: 8,
		DecayAlpha: 1.0, // no decay
		Sigma:      2.0,
		MinConf:    0.7,
	})

	ctx := core.NewPipelineContext()
	ctx.FrameWidth = 640
	ctx.FrameHeight = 480
	ctx.Timestamp = time.Now()
	ctx.Detections = []*types.Detection{
		{ClassID: 0, Score: 0.9, Box: image.Rect(300, 200, 340, 280)}, // above
		{ClassID: 0, Score: 0.3, Box: image.Rect(100, 100, 140, 180)}, // below → filtered
	}
	_ = stage.Process(ctx)

	result := core.GetStageData[HeatmapResult](ctx, string(core.DataHeatmap))
	if result.MaxValue <= 0 {
		t.Error("expected MaxValue > 0 after processing detection above threshold")
	}
}

func TestApplyGaussian(t *testing.T) {
	grid := make([]float64, 16*16)
	applyGaussian(grid, 16, 8, 8, 2.0, 6)

	// Center point should have the highest value
	center := grid[8*16+8]
	if center <= 0 {
		t.Error("center grid value should be > 0 after gaussian")
	}

	// Points far from center should have lower or zero value
	far := grid[0*16+0]
	if far > center {
		t.Error("corner value should be <= center value")
	}
}

func TestApplyGaussian_OutsideBounds(t *testing.T) {
	grid := make([]float64, 8*8)
	// Center at (-10, -10) with radius 6 → (-16,-16) to (-4,-4), none overlaps 0..7
	applyGaussian(grid, 8, -10, -10, 2.0, 6)

	for _, v := range grid {
		if v > 0 {
			t.Error("all grid values should be 0 when center is outside bounds")
			break
		}
	}
}

func TestHeatmapToColorMap_AllRanges(t *testing.T) {
	tests := []struct {
		t     float64
		wantR uint8
		wantG uint8
		wantB uint8
	}{
		{0.0, 0, 0, 255},     // blue
		{0.125, 0, 127, 255}, // mid blue-cyan
		{0.25, 0, 255, 255},  // cyan
		{0.375, 0, 255, 127}, // mid cyan-green
		{0.5, 0, 255, 0},     // green
		{0.625, 127, 255, 0}, // mid green-yellow
		{0.75, 255, 255, 0},  // yellow
		{0.875, 255, 127, 0}, // mid yellow-red
		{1.0, 255, 0, 0},     // red
	}

	for _, tt := range tests {
		r, g, b := HeatmapToColorMap(tt.t, 1.0)
		if math.Abs(float64(r)-float64(tt.wantR)) > 2 ||
			math.Abs(float64(g)-float64(tt.wantG)) > 2 ||
			math.Abs(float64(b)-float64(tt.wantB)) > 2 {
			t.Errorf("HeatmapToColorMap(%.3f,1) = (%d,%d,%d), want approx (%d,%d,%d)",
				tt.t, r, g, b, tt.wantR, tt.wantG, tt.wantB)
		}
	}
}

func TestHeatmapToColorMap_Clamp(t *testing.T) {
	// t < 0 should behave like t=0 (blue)
	r, g, b := HeatmapToColorMap(-0.5, 1.0)
	if r != 0 || g != 0 || b != 255 {
		t.Errorf("clamped at 0: (%d,%d,%d), want (0,0,255)", r, g, b)
	}

	// t > 1 should behave like t=1 (red)
	r, g, b = HeatmapToColorMap(1.5, 1.0)
	if r != 255 || g != 0 || b != 0 {
		t.Errorf("clamped at 1: (%d,%d,%d), want (255,0,0)", r, g, b)
	}
}
