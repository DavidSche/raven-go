package homography

import (
	"image"
	"math"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

func TestHomographyStage_Name(t *testing.T) {
	s := NewHomographyStage(nil)
	if s.Name() != core.StageHomography {
		t.Errorf("expected %s, got %s", core.StageHomography, s.Name())
	}
}

func TestHomographyStage_DefaultConfig(t *testing.T) {
	s := NewHomographyStage(nil)
	if s.Cfg.EmaAlpha != 0.2 {
		t.Errorf("default EmaAlpha = %f, want 0.2", s.Cfg.EmaAlpha)
	}
	if s.Cfg.Scale != 40 {
		t.Errorf("default Scale = %d, want 40", s.Cfg.Scale)
	}
}

func TestHomographyStage_ShouldProcess(t *testing.T) {
	s := NewHomographyStage(nil)

	// Not built yet → false even with detections
	ctx := core.NewPipelineContext()
	ctx.Detections = []*types.Detection{
		{ClassID: 0, Score: 0.9, Box: image.Rect(0, 0, 50, 50)},
	}
	if s.ShouldProcess(ctx) {
		t.Error("ShouldProcess should be false when MatrixBuilt is false")
	}

	// Set matrix, now should process
	s.MatrixBuilt = true
	if !s.ShouldProcess(ctx) {
		t.Error("ShouldProcess should be true when MatrixBuilt and detections exist")
	}
}

func TestHomographyStage_SetHomographyMatrix_Valid(t *testing.T) {
	s := NewHomographyStage(nil)

	srcPts := []struct{ X, Y float64 }{
		{0, 0}, {100, 0}, {100, 100}, {0, 100},
	}
	dstPts := []struct{ X, Y float64 }{
		{0, 0}, {10, 0}, {10, 10}, {0, 10},
	}

	if err := s.SetHomographyMatrix(srcPts, dstPts); err != nil {
		t.Fatalf("SetHomographyMatrix failed: %v", err)
	}
	if !s.MatrixBuilt {
		t.Error("MatrixBuilt should be true after successful build")
	}
	if s.HMatrix == nil {
		t.Fatal("HMatrix should not be nil after successful build")
	}
}

func TestHomographyStage_SetHomographyMatrix_InsufficientPoints(t *testing.T) {
	s := NewHomographyStage(nil)

	srcPts := []struct{ X, Y float64 }{{0, 0}, {100, 0}, {100, 100}}
	dstPts := []struct{ X, Y float64 }{{0, 0}, {10, 0}, {10, 10}}

	if err := s.SetHomographyMatrix(srcPts, dstPts); err == nil {
		t.Error("SetHomographyMatrix should fail with < 4 points")
	}
}

func TestHomographyStage_Process_TransformAndSmooth(t *testing.T) {
	s := NewHomographyStage(&HomographyConfig{
		EmaAlpha: 1.0, // instant smoothing = no smoothing
	})

	// Set a simple identity-like matrix
	srcPts := []struct{ X, Y float64 }{
		{0, 0}, {100, 0}, {100, 100}, {0, 100},
	}
	dstPts := []struct{ X, Y float64 }{
		{0, 0}, {10, 0}, {10, 10}, {0, 10},
	}
	if err := s.SetHomographyMatrix(srcPts, dstPts); err != nil {
		t.Fatalf("SetHomographyMatrix failed: %v", err)
	}

	now := time.Now()
	ctx := core.NewPipelineContext()
	ctx.Timestamp = now
	ctx.Detections = []*types.Detection{
		{
			ClassID: 0, Score: 0.9, TrackID: 1,
			Box: image.Rect(10, 10, 50, 100), // foot at (30, 100)
		},
	}

	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	data := core.GetStageData[HomographyResult](ctx, string(core.DataWorldPositions))
	if data == nil {
		t.Fatal("expected HomographyResult in StageData")
	}
	if len(data.Positions) != 1 {
		t.Fatalf("got %d positions, want 1", len(data.Positions))
	}

	wp := data.Positions[1]
	if math.IsNaN(wp.SmoothX) || math.IsNaN(wp.SmoothY) {
		t.Error("smooth position should not be NaN")
	}

	// Detection attributes should be set
	if ctx.Detections[0].Attributes["world_x"] == nil {
		t.Error("world_x attribute should be set")
	}
	if ctx.Detections[0].Attributes["world_y"] == nil {
		t.Error("world_y attribute should be set")
	}
}

func TestHomographyStage_Process_EMASmoothing(t *testing.T) {
	s := NewHomographyStage(&HomographyConfig{
		EmaAlpha: 0.5,
	})

	srcPts := []struct{ X, Y float64 }{
		{0, 0}, {100, 0}, {100, 100}, {0, 100},
	}
	dstPts := []struct{ X, Y float64 }{
		{0, 0}, {10, 0}, {10, 10}, {0, 10},
	}
	if err := s.SetHomographyMatrix(srcPts, dstPts); err != nil {
		t.Fatalf("SetHomographyMatrix failed: %v", err)
	}

	now := time.Now()

	// Frame 1: establish first position (SmoothX starts at 0, then converges)
	ctx1 := core.NewPipelineContext()
	ctx1.Timestamp = now
	ctx1.Detections = []*types.Detection{
		{
			ClassID: 0, Score: 0.9, TrackID: 1,
			Box: image.Rect(10, 10, 50, 100),
		},
	}
	_ = s.Process(ctx1)

	// Frame 10: after many frames with same position, smooth should converge to raw
	for i := 0; i < 10; i++ {
		ctx := core.NewPipelineContext()
		ctx.Timestamp = now.Add(time.Duration(i+1) * 100 * time.Millisecond)
		ctx.Detections = []*types.Detection{
			{
				ClassID: 0, Score: 0.9, TrackID: 1,
				Box: image.Rect(10, 10, 50, 100),
			},
		}
		_ = s.Process(ctx)
	}

	// After 10 frames, smooth should have converged close to raw (alpha=0.5: after 10 iterations, difference = raw * 0.5^10 ≈ 0.001 * raw)
	smoothX := s.Smoothed[1].SmoothX
	rawX := s.Smoothed[1].XMeters
	diff := math.Abs(smoothX - rawX)
	if diff > 0.05 {
		t.Errorf("after 10 frames, smoothX=%f should closely converge to rawX=%f (diff=%f)", smoothX, rawX, diff)
	}
	// Verify SmoothX is moving toward rawX (closer than zero)
	if diff >= math.Abs(rawX) {
		t.Errorf("SmoothX=%f should be closer to rawX=%f than zero (EMA should pull toward raw)", smoothX, rawX)
	}
}

func TestHomographyStage_Process_TrackCleanup(t *testing.T) {
	s := NewHomographyStage(&HomographyConfig{EmaAlpha: 1.0})

	srcPts := []struct{ X, Y float64 }{
		{0, 0}, {100, 0}, {100, 100}, {0, 100},
	}
	dstPts := []struct{ X, Y float64 }{
		{0, 0}, {10, 0}, {10, 10}, {0, 10},
	}
	_ = s.SetHomographyMatrix(srcPts, dstPts)

	// Add a track, then advance time by 60s (cleanup cutoff is 30s)
	ctx1 := core.NewPipelineContext()
	ctx1.Timestamp = time.Now()
	ctx1.Detections = []*types.Detection{
		{
			ClassID: 0, Score: 0.9, TrackID: 1,
			Box: image.Rect(10, 10, 50, 100),
		},
	}
	_ = s.Process(ctx1)

	ctx2 := core.NewPipelineContext()
	ctx2.Timestamp = time.Now().Add(60 * time.Second)
	ctx2.Detections = []*types.Detection{
		{
			ClassID: 1, Score: 0.9, TrackID: 2,
			Box: image.Rect(10, 10, 50, 100),
		},
	}
	_ = s.Process(ctx2)

	// Track 1 should have been cleaned up
	if _, exists := s.Smoothed[1]; exists {
		t.Error("Track 1 should have been cleaned up after 60s")
	}
	// Track 2 should exist
	if _, exists := s.Smoothed[2]; !exists {
		t.Error("Track 2 should exist")
	}
}

func TestHomographyStage_transformPoint(t *testing.T) {
	s := NewHomographyStage(nil)

	// Nil matrix should return NaN
	x, y := s.transformPoint(10, 20)
	if !math.IsNaN(x) || !math.IsNaN(y) {
		t.Error("transformPoint with nil HMatrix should return NaN")
	}
}

func TestHomographyStage_matMulATB(t *testing.T) {
	A := [][]float64{
		{1, 2},
		{3, 4},
	}
	result := matMulATB(A, 2)
	// A^T * A for 2x2 matrix [1,2; 3,4]
	// = [1*1+3*3, 1*2+3*4; 2*1+4*3, 2*2+4*4]
	// = [10, 14; 14, 20]
	expected := [][]float64{{10, 14}, {14, 20}}
	for i := 0; i < 2; i++ {
		for j := 0; j < 2; j++ {
			if math.Abs(result[i][j]-expected[i][j]) > 1e-10 {
				t.Errorf("result[%d][%d] = %f, want %f", i, j, result[i][j], expected[i][j])
			}
		}
	}
}

func TestHomographyStage_MapDimensions(t *testing.T) {
	s := NewHomographyStage(&HomographyConfig{
		CourtWidthM:  10,
		CourtHeightM: 20,
		Scale:        50,
	})

	srcPts := []struct{ X, Y float64 }{
		{0, 0}, {100, 0}, {100, 100}, {0, 100},
	}
	dstPts := []struct{ X, Y float64 }{
		{0, 0}, {10, 0}, {10, 10}, {0, 10},
	}
	_ = s.SetHomographyMatrix(srcPts, dstPts)

	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.Detections = []*types.Detection{
		{
			ClassID: 0, Score: 0.9, TrackID: 1,
			Box: image.Rect(10, 10, 50, 100),
		},
	}
	_ = s.Process(ctx)

	data := core.GetStageData[HomographyResult](ctx, string(core.DataWorldPositions))
	// pad=2.5, mapW = (10+5)*50 = 750, mapH = (20+5)*50 = 1250
	if data.MapWidth != 750 {
		t.Errorf("MapWidth = %d, want 750", data.MapWidth)
	}
	if data.MapHeight != 1250 {
		t.Errorf("MapHeight = %d, want 1250", data.MapHeight)
	}
}
