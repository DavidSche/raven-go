package stages

import (
	"image"
	"math"
	"testing"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

func TestProximityStage_Name(t *testing.T) {
	s := NewProximityStage(0.15, 0.70, "median")
	if s.Name() != core.StageProximity {
		t.Errorf("Name() = %s, want %s", s.Name(), core.StageProximity)
	}
}

func TestProximityStage_ShouldProcess(t *testing.T) {
	s := NewProximityStage(0.15, 0.70, "median")

	// No detections → false
	ctx := core.NewPipelineContext()
	if s.ShouldProcess(ctx) {
		t.Error("ShouldProcess should be false with no detections")
	}

	// With detections but no depth → false
	ctx.Detections = []*types.Detection{
		{ClassID: 0, Score: 0.9, Box: image.Rect(0, 0, 50, 50)},
	}
	if s.ShouldProcess(ctx) {
		t.Error("ShouldProcess should be false without depth context")
	}

	// With depth context set directly
	ctx.DepthCtx = &core.DepthContext{
		Width:  100,
		Height: 100,
	}
	if !s.ShouldProcess(ctx) {
		t.Error("ShouldProcess should be true with detections and depth context")
	}
}

func TestProximityStage_ComputeProximity_Median(t *testing.T) {
	s := NewProximityStage(0.15, 0.70, "median")

	depthCtx := &core.DepthContext{
		Width:    100,
		Height:   100,
		DepthMap: make([]float32, 10000),
		MaxDepth: 10.0,
	}
	// Fill with depth values (0.0 = far, 10.0 = close)
	for y := 0; y < 100; y++ {
		for x := 0; x < 100; x++ {
			depthCtx.DepthMap[y*100+x] = float32(x) * 0.1 // 0 to 9.9
		}
	}

	det := &types.Detection{
		ClassID: 0, Score: 0.9, TrackID: 1,
		Box: image.Rect(10, 10, 50, 50),
	}

	info := s.computeProximity(det, depthCtx, 100, 100)
	if info == nil {
		t.Fatal("computeProximity returned nil")
	}
	if info.Depth <= 0 {
		t.Errorf("depth should be > 0, got %f", info.Depth)
	}
	// Depth should be in range
	if info.Percent < 0 || info.Percent > 100 {
		t.Errorf("percent = %d, want 0-100", info.Percent)
	}
}

func TestProximityStage_ComputeProximity_MinSample(t *testing.T) {
	s := NewProximityStage(0.15, 0.70, "min")

	depthCtx := &core.DepthContext{
		Width:    100,
		Height:   100,
		DepthMap: make([]float32, 10000),
		MinDepth: 0,
		MaxDepth: 10,
	}
	// All depth values = 5.0
	for i := range depthCtx.DepthMap {
		depthCtx.DepthMap[i] = 5.0
	}

	det := &types.Detection{
		ClassID: 0, Score: 0.9, TrackID: 1,
		Box: image.Rect(10, 10, 50, 50),
	}

	info := s.computeProximity(det, depthCtx, 100, 100)
	if info == nil {
		t.Fatal("computeProximity returned nil")
	}
	// depth = 5.0, mid point between 0 and 10 → ratio = 0.5 → percent = 50
	if math.Abs(float64(info.Percent)-50.0) > 10 {
		t.Errorf("expected percent ~50 (depth=5, min=0, max=10), got %d", info.Percent)
	}
}

func TestProximityStage_ComputeProximity_MeanSample(t *testing.T) {
	s := NewProximityStage(0.15, 0.70, "mean")

	depthCtx := &core.DepthContext{
		Width:    100,
		Height:   100,
		DepthMap: make([]float32, 10000),
		MinDepth: 0,
		MaxDepth: 20,
	}
	// All depth values = 10.0
	for i := range depthCtx.DepthMap {
		depthCtx.DepthMap[i] = 10.0
	}

	det := &types.Detection{
		ClassID: 0, Score: 0.9, TrackID: 1,
		Box: image.Rect(10, 10, 50, 50),
	}

	info := s.computeProximity(det, depthCtx, 100, 100)
	if info == nil {
		t.Fatal("computeProximity returned nil")
	}
	// depth = 10.0, mid point between 0 and 20 → ratio = 0.5 → percent = 50
	if math.Abs(float64(info.Percent)-50.0) > 10 {
		t.Errorf("expected percent ~50 (depth=10, min=0, max=20), got %d", info.Percent)
	}
}

func TestProximityStage_ComputeProximity_NoDepths(t *testing.T) {
	s := NewProximityStage(0.15, 0.70, "median")

	// Depth map with all NaN values (invalid)
	depthCtx := &core.DepthContext{
		Width:    100,
		Height:   100,
		DepthMap: make([]float32, 10000),
		MinDepth: 0,
		MaxDepth: 10,
	}
	// All NaN
	for i := range depthCtx.DepthMap {
		depthCtx.DepthMap[i] = float32(math.NaN())
	}

	det := &types.Detection{
		ClassID: 0, Score: 0.9, TrackID: 1,
		Box: image.Rect(10, 10, 50, 50),
	}

	info := s.computeProximity(det, depthCtx, 100, 100)
	if info != nil {
		t.Error("computeProximity should return nil for all-NaN depth")
	}
}

func TestProximityStage_ComputeProximity_ZeroDimension(t *testing.T) {
	s := NewProximityStage(0.15, 0.70, "median")

	depthCtx := &core.DepthContext{
		Width:  0,
		Height: 0,
	}

	det := &types.Detection{
		ClassID: 0, Score: 0.9, Box: image.Rect(0, 0, 50, 50),
	}

	info := s.computeProximity(det, depthCtx, 100, 100)
	if info != nil {
		t.Error("computeProximity should return nil for zero-dimension depth context")
	}
}

func TestProximityStage_ProximityColor(t *testing.T) {
	s := NewProximityStage(0.15, 0.70, "median")

	tests := []struct {
		ratio float64
		color string
	}{
		{0.0, "green"},
		{0.10, "green"},
		{0.15, "green"},
		{0.20, "yellow"},
		{0.40, "yellow"}, // rescaled = (0.40-0.15)/(0.70-0.15) = 0.25/0.55 ≈ 0.4545 < 0.5 → yellow
		{0.70, "red"},    // >= DangerRatio (0.70) → red
		{0.75, "red"},
		{1.0, "red"},
	}

	for _, tc := range tests {
		color := s.getProximityColor(tc.ratio)
		if color != tc.color {
			t.Errorf("getProximityColor(%f) = %s, want %s", tc.ratio, color, tc.color)
		}
	}
}

func TestProximityStage_Process_WithDepthCtx(t *testing.T) {
	s := NewProximityStage(0.15, 0.70, "median")

	depthCtx := &core.DepthContext{
		Width:    10,
		Height:   10,
		DepthMap: make([]float32, 100),
		MinDepth: 0,
		MaxDepth: 10,
	}
	// Fill with depth values
	for i := range depthCtx.DepthMap {
		depthCtx.DepthMap[i] = 5.0
	}

	ctx := core.NewPipelineContext()
	ctx.DepthCtx = depthCtx
	ctx.FrameWidth = 10
	ctx.FrameHeight = 10
	ctx.Detections = []*types.Detection{
		{
			ClassID: 0, Score: 0.9, TrackID: 1,
			Box: image.Rect(2, 2, 6, 6),
		},
	}

	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	// Detection attributes should be set by Process
	if ctx.Detections[0].Attributes == nil {
		t.Fatal("detection attributes should not be nil")
	}
	if ctx.Detections[0].Attributes["proximity_pct"] == nil {
		t.Error("proximity_pct attribute should be set")
	}
	if ctx.Detections[0].Attributes["proximity_color"] == nil {
		t.Error("proximity_color attribute should be set")
	}
	if ctx.Detections[0].Attributes["depth_value"] == nil {
		t.Error("depth_value attribute should be set")
	}
}
