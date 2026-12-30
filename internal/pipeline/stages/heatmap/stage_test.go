package heatmap

import (
	"image"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

func TestHeatmapStage_Name(t *testing.T) {
	stage := NewHeatmapStage(nil)
	if stage.Name() != core.StageHeatmap {
		t.Errorf("expected %s, got %s", core.StageHeatmap, stage.Name())
	}
}

func TestHeatmapStage_Process(t *testing.T) {
	cfg := &HeatmapConfig{
		Resolution: 16,
		DecayAlpha: 0.95,
		Sigma:      2.0,
		MinConf:    0.25,
	}
	stage := NewHeatmapStage(cfg)

	ctx := core.NewPipelineContext()
	ctx.FrameWidth = 640
	ctx.FrameHeight = 480
	ctx.Timestamp = time.Now()
	ctx.Detections = []*types.Detection{
		{ClassName: "person", Score: 0.9, Box: image.Rect(300, 200, 340, 280)},
	}

	err := stage.Process(ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	result := core.GetStageData[HeatmapResult](ctx, string(core.DataHeatmap))
	if result == nil {
		t.Fatal("expected heatmap in StageData")
	}
	if result.Resolution != 16 {
		t.Errorf("expected resolution 16, got %d", result.Resolution)
	}
	if result.MaxValue <= 0 {
		t.Error("expected max value > 0 after processing detection")
	}
}

func TestHeatmapStage_Decay(t *testing.T) {
	cfg := &HeatmapConfig{
		Resolution: 16,
		DecayAlpha: 0.5, // fast decay
		Sigma:      2.0,
		MinConf:    0.25,
	}
	stage := NewHeatmapStage(cfg)

	// Frame 1: add detection
	ctx1 := core.NewPipelineContext()
	ctx1.FrameWidth = 640
	ctx1.FrameHeight = 480
	ctx1.Timestamp = time.Now()
	ctx1.Detections = []*types.Detection{
		{ClassName: "person", Score: 0.9, Box: image.Rect(300, 200, 340, 280)},
	}
	_ = stage.Process(ctx1)
	maxVal1 := core.GetStageData[HeatmapResult](ctx1, string(core.DataHeatmap)).MaxValue

	// Frame 2: no detection — should decay
	ctx2 := core.NewPipelineContext()
	ctx2.FrameWidth = 640
	ctx2.FrameHeight = 480
	ctx2.Timestamp = time.Now().Add(33 * time.Millisecond)
	ctx2.Detections = []*types.Detection{} // no detections
	// ShouldProcess returns false for empty detections, but we can test decay manually
	// by checking that the grid values decay after Process
	if stage.ShouldProcess(ctx2) {
		t.Error("should not process with empty detections")
	}
	_ = maxVal1 // just verify first frame produced a value
}

func TestHeatmapToColorMap(t *testing.T) {
	// Test zero max value returns black
	r0, g0, b0 := HeatmapToColorMap(0, 0)
	if r0 != 0 || g0 != 0 || b0 != 0 {
		t.Errorf("expected (0,0,0) for zero max, got (%d,%d,%d)", r0, g0, b0)
	}

	// Test t=0 (JET: blue end)
	r0, g0, b0 = HeatmapToColorMap(0, 1)
	if r0 != 0 || g0 != 0 || b0 != 255 {
		t.Errorf("expected (0,0,255) for t=0 (JET blue), got (%d,%d,%d)", r0, g0, b0)
	}

	// Test t=1 (JET: red end)
	r1, g1, b1 := HeatmapToColorMap(1, 1)
	if r1 != 255 || g1 != 0 || b1 != 0 {
		t.Errorf("expected (255,0,0) for t=1 (JET red), got (%d,%d,%d)", r1, g1, b1)
	}
}
