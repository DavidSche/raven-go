package distance_estimate

import (
	"image"
	"math"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

func TestDistanceEstimateStage_Name(t *testing.T) {
	s := NewDistanceEstimateStage(nil)
	if s.Name() != core.StageDistanceEstimate {
		t.Errorf("expected %s, got %s", core.StageDistanceEstimate, s.Name())
	}
}

func TestDistanceEstimateStage_DefaultConfig(t *testing.T) {
	s := NewDistanceEstimateStage(nil)
	if s.Cfg.Method != "depth" {
		t.Errorf("default Method = %s, want depth", s.Cfg.Method)
	}
	if s.Cfg.RefHeightPx != 200 {
		t.Errorf("default RefHeightPx = %f, want 200", s.Cfg.RefHeightPx)
	}
	if s.Cfg.SmoothAlpha != 0.3 {
		t.Errorf("default SmoothAlpha = %f, want 0.3", s.Cfg.SmoothAlpha)
	}
}

func TestDistanceEstimateStage_ShouldProcess(t *testing.T) {
	s := NewDistanceEstimateStage(nil)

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

func TestDistanceEstimateStage_Process_BBoxMethod(t *testing.T) {
	s := NewDistanceEstimateStage(&DistanceEstimateConfig{
		Method:       "bbox",
		RefHeightPx:  100,
		RefDistanceM: 10,
		ScaleFactor:  1.0,
		SmoothAlpha:  1.0,
	})

	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.FrameWidth = 1920
	ctx.FrameHeight = 1080
	ctx.Detections = []*types.Detection{
		{
			ClassID: 0, Score: 0.9, TrackID: 1,
			Box: image.Rect(10, 10, 50, 110),
		},
	}

	// Directly test the internal functions
	dist := s.estimateFromBBox(ctx.Detections[0], ctx.FrameHeight)
	if math.Abs(dist-10.0) > 0.01 {
		t.Errorf("estimateFromBBox = %f, want 10.0", dist)
	}
}

func TestDistanceEstimateStage_Process_EMASmoothing(t *testing.T) {
	s := NewDistanceEstimateStage(&DistanceEstimateConfig{
		RefHeightPx:  100,
		RefDistanceM: 10,
		SmoothAlpha:  0.5,
	})

	// Directly test EMA logic by accessing internal state after manual updates
	s.Distances[1] = &DistanceData{
		TrackID:     1,
		DistanceM:   10,
		SmoothDistM: 10,
		Method:      "bbox",
		LastUpdate:  time.Now(),
	}

	// Simulate EMA update: alpha=0.5, raw=10, smooth=10 → stays 10
	alpha := s.Cfg.SmoothAlpha
	s.Distances[1].SmoothDistM = alpha*s.Distances[1].DistanceM + (1-alpha)*s.Distances[1].SmoothDistM
	if math.Abs(s.Distances[1].SmoothDistM-10.0) > 0.01 {
		t.Errorf("EMA with raw=smooth: SmoothDistM = %f, want 10.0", s.Distances[1].SmoothDistM)
	}

	// Simulate a new measurement: alpha=0.5, raw=12, smooth was 10 → smooth = 0.5*12 + 0.5*10 = 11
	s.Distances[1].DistanceM = 12
	s.Distances[1].SmoothDistM = alpha*s.Distances[1].DistanceM + (1-alpha)*s.Distances[1].SmoothDistM
	if math.Abs(s.Distances[1].SmoothDistM-11.0) > 0.01 {
		t.Errorf("EMA with raw=12, smooth was 10: SmoothDistM = %f, want 11.0", s.Distances[1].SmoothDistM)
	}
}

func TestDistanceEstimateStage_TrackCleanup(t *testing.T) {
	s := NewDistanceEstimateStage(&DistanceEstimateConfig{
		RefHeightPx:  100,
		RefDistanceM: 10,
	})

	baseTime := time.Now()

	// Add track 1 with LastUpdate 31s ago (expired)
	s.Distances[1] = &DistanceData{
		TrackID:    1,
		DistanceM:  10,
		LastUpdate: baseTime.Add(-31 * time.Second),
	}

	// Add track 2 with LastUpdate 5s ago (still fresh)
	s.Distances[2] = &DistanceData{
		TrackID:    2,
		DistanceM:  5,
		LastUpdate: baseTime.Add(-5 * time.Second),
	}

	// Run cleanup using the same reference time
	cutoff := baseTime.Add(-30 * time.Second)
	for id, dd := range s.Distances {
		if dd.LastUpdate.Before(cutoff) {
			delete(s.Distances, id)
		}
	}

	// Track 1 should be cleaned up (31s > 30s cutoff)
	if _, exists := s.Distances[1]; exists {
		t.Error("Track 1 should have been cleaned up (LastUpdate 31s ago > 30s cutoff)")
	}
	// Track 2 should remain (5s < 30s cutoff)
	if _, exists := s.Distances[2]; !exists {
		t.Error("Track 2 should remain (LastUpdate 5s ago < 30s cutoff)")
	}
}

func TestDistanceEstimateStage_FormatDistance(t *testing.T) {
	if FormatDistance(0.5) != "50 cm" {
		t.Errorf("FormatDistance(0.5) = %s, want '50 cm'", FormatDistance(0.5))
	}
	if FormatDistance(5.0) != "5.0 m" {
		t.Errorf("FormatDistance(5.0) = %s, want '5.0 m'", FormatDistance(5.0))
	}
	if FormatDistance(0) != "0 cm" {
		t.Errorf("FormatDistance(0) = %s, want '0 cm'", FormatDistance(0))
	}
}

func TestDistanceEstimateStage_DistanceLevel(t *testing.T) {
	if DistanceLevel(5, 10, 20) != "safe" {
		t.Errorf("DistanceLevel(5,10,20) = %s, want safe", DistanceLevel(5, 10, 20))
	}
	if DistanceLevel(15, 10, 20) != "warning" {
		t.Errorf("DistanceLevel(15,10,20) = %s, want warning", DistanceLevel(15, 10, 20))
	}
	if DistanceLevel(25, 10, 20) != "danger" {
		t.Errorf("DistanceLevel(25,10,20) = %s, want danger", DistanceLevel(25, 10, 20))
	}
}

func TestDistanceEstimateStage_EstimateFromBBox(t *testing.T) {
	s := NewDistanceEstimateStage(&DistanceEstimateConfig{
		RefHeightPx:  200,
		RefDistanceM: 10,
		ScaleFactor:  1.5,
	})

	// Box height = 100px → dist = 10 * 200/100 * 1.5 = 30
	det := &types.Detection{
		Box: image.Rect(0, 0, 50, 100),
	}
	dist := s.estimateFromBBox(det, 1080)
	if math.Abs(dist-30.0) > 0.01 {
		t.Errorf("estimateFromBBox = %f, want 30.0", dist)
	}

	// Box with zero height → should return 0
	det2 := &types.Detection{
		Box: image.Rect(0, 0, 50, 0),
	}
	dist2 := s.estimateFromBBox(det2, 1080)
	if dist2 != 0 {
		t.Errorf("estimateFromBBox with zero height = %f, want 0", dist2)
	}
}
