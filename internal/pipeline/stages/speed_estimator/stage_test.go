package speed_estimator

import (
	"image"
	"math"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

func TestSpeedEstimatorStage_Name(t *testing.T) {
	s := NewSpeedEstimatorStage(nil)
	if s.Name() != core.StageSpeedEstimator {
		t.Errorf("expected %s, got %s", core.StageSpeedEstimator, s.Name())
	}
}

func TestSpeedEstimatorStage_DefaultConfig(t *testing.T) {
	s := NewSpeedEstimatorStage(nil)
	if s.Cfg.MetersPerPixel != 0.065 {
		t.Errorf("default MetersPerPixel = %f, want 0.065", s.Cfg.MetersPerPixel)
	}
	if s.Cfg.FPS != 30 {
		t.Errorf("default FPS = %f, want 30", s.Cfg.FPS)
	}
	if s.Cfg.SmoothAlpha != 0.3 {
		t.Errorf("default SmoothAlpha = %f, want 0.3", s.Cfg.SmoothAlpha)
	}
}

func TestSpeedEstimatorStage_ShouldProcess(t *testing.T) {
	s := NewSpeedEstimatorStage(nil)

	ctx := core.NewPipelineContext()
	if s.ShouldProcess(ctx) {
		t.Error("ShouldProcess should be false with no detections")
	}

	ctx.Detections = []*types.Detection{
		{ClassID: 0, Score: 0.9, Box: image.Rect(0, 0, 50, 50)},
	}
	if !s.ShouldProcess(ctx) {
		t.Error("ShouldProcess should be true with detections")
	}
}

func TestSpeedEstimatorStage_Process_TrackHistory(t *testing.T) {
	s := NewSpeedEstimatorStage(&SpeedEstimatorConfig{
		MetersPerPixel: 1.0,
		FPS:            10,
		SmoothAlpha:    1.0,
	})
	s.WindowLen = 10

	now := time.Now()

	// Accumulate 5 frames of track history
	var lastCtx *core.PipelineContext
	for i := 0; i < 5; i++ {
		ctx := core.NewPipelineContext()
		ctx.Timestamp = now.Add(time.Duration(i) * 100 * time.Millisecond)
		ctx.FPS = 10
		ctx.Detections = []*types.Detection{
			{
				ClassID: 0, Score: 0.9, TrackID: 1,
				Box: image.Rect(i*10, 0, i*10+50, 50),
			},
		}
		if err := s.Process(ctx); err != nil {
			t.Fatalf("Frame %d failed: %v", i+1, err)
		}
		lastCtx = ctx
	}

	// Track should exist with speed > 0
	tsd := s.TrackSpeeds[1]
	if tsd.SmoothSpeed <= 0 {
		t.Errorf("SmoothSpeed should be > 0, got %f", tsd.SmoothSpeed)
	}

	// Detection attributes should be set on the last frame
	if lastCtx.Detections[0].Attributes["speed_kmh"] == nil {
		t.Error("speed_kmh attribute should be set on last frame")
	}
	if lastCtx.Detections[0].Attributes["speed_raw"] == nil {
		t.Error("speed_raw attribute should be set on last frame")
	}
}

func TestSpeedEstimatorStage_Process_NoTrackID(t *testing.T) {
	s := NewSpeedEstimatorStage(nil)

	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.Detections = []*types.Detection{
		{
			ClassID: 0, Score: 0.9, TrackID: 0,
			Box: image.Rect(0, 0, 50, 50),
		},
	}

	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	if len(s.TrackSpeeds) != 0 {
		t.Errorf("expected 0 tracks for detections without TrackID, got %d", len(s.TrackSpeeds))
	}
}

func TestSpeedEstimatorStage_Process_TrackCleanup(t *testing.T) {
	s := NewSpeedEstimatorStage(&SpeedEstimatorConfig{
		MetersPerPixel: 1.0,
		FPS:            30,
	})

	now := time.Now()

	// Frame 1: add track 1
	ctx1 := core.NewPipelineContext()
	ctx1.Timestamp = now
	ctx1.FPS = 30
	ctx1.Detections = []*types.Detection{
		{ClassID: 0, Score: 0.9, TrackID: 1, Box: image.Rect(0, 0, 50, 50)},
	}
	_ = s.Process(ctx1)

	if _, exists := s.TrackSpeeds[1]; !exists {
		t.Fatal("Track 1 should exist after first frame")
	}

	// Frame 2: 31s later, add track 2
	ctx2 := core.NewPipelineContext()
	ctx2.Timestamp = now.Add(31 * time.Second)
	ctx2.FPS = 30
	ctx2.Detections = []*types.Detection{
		{ClassID: 0, Score: 0.9, TrackID: 2, Box: image.Rect(0, 0, 50, 50)},
	}
	_ = s.Process(ctx2)

	if _, exists := s.TrackSpeeds[1]; exists {
		t.Error("Track 1 should be cleaned up after 31s")
	}
}

func TestSpeedEstimatorStage_FormatSpeed(t *testing.T) {
	if FormatSpeed(60.5) != "60.5 km/h" {
		t.Errorf("FormatSpeed(60.5) = %s, want '60.5 km/h'", FormatSpeed(60.5))
	}
	if FormatSpeed(0) != "0.0 km/h" {
		t.Errorf("FormatSpeed(0) = %s, want '0.0 km/h'", FormatSpeed(0))
	}
}

func TestSpeedEstimatorStage_SpeedColor(t *testing.T) {
	limit := 60.0

	if SpeedColor(30, limit) != "green" {
		t.Errorf("SpeedColor(30,60) = %s, want green", SpeedColor(30, limit))
	}
	if SpeedColor(48, limit) != "yellow" {
		t.Errorf("SpeedColor(48,60) = %s, want yellow", SpeedColor(48, limit))
	}
	if SpeedColor(57, limit) != "orange" {
		t.Errorf("SpeedColor(57,60) = %s, want orange", SpeedColor(57, limit))
	}
	if SpeedColor(72, limit) != "red" {
		t.Errorf("SpeedColor(72,60) = %s, want red", SpeedColor(72, limit))
	}
	if SpeedColor(100, 0) != "green" {
		t.Errorf("SpeedColor(100,0) = %s, want green", SpeedColor(100, 0))
	}
}

func TestSpeedEstimatorStage_EMASmoothing(t *testing.T) {
	s := NewSpeedEstimatorStage(&SpeedEstimatorConfig{
		MetersPerPixel: 1.0,
		FPS:            10,
		SmoothAlpha:    0.5,
	})
	s.WindowLen = 5

	now := time.Now()

	// 5 frames, 10px/frame, 10fps → 400ms span, 40px displacement
	// Expected raw speed on last frame: 40m / 0.5s = 80m/s = 288 km/h
	// EMA smoothed: 264 km/h (due to alpha=0.5 accumulation)
	for i := 0; i < 5; i++ {
		ctx := core.NewPipelineContext()
		ctx.Timestamp = now.Add(time.Duration(i) * 100 * time.Millisecond)
		ctx.FPS = 10
		ctx.Detections = []*types.Detection{
			{
				ClassID: 0, Score: 0.9, TrackID: 1,
				Box: image.Rect(i*10, 0, i*10+50, 50),
			},
		}
		_ = s.Process(ctx)
	}

	tsd := s.TrackSpeeds[1]
	speed := tsd.SmoothSpeed

	// EMA smoothed speed: 264 km/h (converging to 288)
	if math.Abs(speed-264.0) > 5 {
		t.Errorf("expected speed ~264 km/h (EMA), got %f", speed)
	}
}

func TestSpeedEstimatorResult_GetSpeedForTrack(t *testing.T) {
	result := &SpeedEstimatorResult{
		TrackSpeeds: map[int]*TrackSpeedData{
			1: {TrackID: 1, SmoothSpeed: 50.0},
		},
	}

	speed, ok := result.GetSpeedForTrack(1)
	if !ok {
		t.Error("GetSpeedForTrack should return true for existing track")
	}
	if math.Abs(speed-50.0) > 0.01 {
		t.Errorf("speed = %f, want 50.0", speed)
	}

	_, ok = result.GetSpeedForTrack(999)
	if ok {
		t.Error("GetSpeedForTrack should return false for non-existing track")
	}
}
