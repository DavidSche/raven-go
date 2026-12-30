package distance_estimate

import (
	"image"
	"math"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

func TestDistanceEstimateStage_MaxDistanceCap(t *testing.T) {
	s := NewDistanceEstimateStage(&DistanceEstimateConfig{
		Method:       "bbox",
		RefHeightPx:  100,
		RefDistanceM: 10,
		ScaleFactor:  1.0,
		MaxDistanceM: 15, // cap at 15m
		SmoothAlpha:  1.0,
	})

	// Very small box → large distance → should be capped
	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.FrameWidth = 1920
	ctx.FrameHeight = 1080
	ctx.Detections = []*types.Detection{
		{
			ClassID: 0, Score: 0.9, TrackID: 1,
			Box: image.Rect(10, 10, 20, 15), // box height = 5px → 10*100/5 = 200m
		},
	}
	_ = s.Process(ctx)

	if dd, exists := s.Distances[1]; exists {
		if dd.DistanceM > 15.01 {
			t.Errorf("distance should be capped at 15m, got %f", dd.DistanceM)
		}
	} else {
		t.Error("track 1 should exist")
	}
}

func TestDistanceEstimateStage_ZeroFrameDimensions(t *testing.T) {
	s := NewDistanceEstimateStage(&DistanceEstimateConfig{
		RefHeightPx:  100,
		RefDistanceM: 10,
	})

	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.FrameWidth = 0
	ctx.FrameHeight = 0
	ctx.Detections = []*types.Detection{
		{
			ClassID: 0, Score: 0.9, TrackID: 1,
			Box: image.Rect(10, 10, 50, 110),
		},
	}
	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process with zero frame dimensions failed: %v", err)
	}
	// bbox method uses frameH which is 0 → estimateFromBBox returns 0 → detection skipped
	if len(s.Distances) != 0 {
		t.Errorf("expected 0 distances with zero frame dimensions, got %d", len(s.Distances))
	}
}

func TestDistanceEstimateStage_DetectionAttributes(t *testing.T) {
	s := NewDistanceEstimateStage(&DistanceEstimateConfig{
		Method:       "bbox",
		RefHeightPx:  100,
		RefDistanceM: 10,
		ScaleFactor:  1.0,
		MaxDistanceM: 200,
		SmoothAlpha:  1.0,
	})

	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.FrameWidth = 1920
	ctx.FrameHeight = 1080
	det := &types.Detection{
		ClassID: 0, Score: 0.9, TrackID: 1,
		Box: image.Rect(10, 10, 50, 110),
	}
	ctx.Detections = []*types.Detection{det}
	_ = s.Process(ctx)

	if det.Attributes["distance_m"] == nil {
		t.Error("distance_m attribute should be set")
	}
	if det.Attributes["distance_method"] != "bbox" {
		t.Errorf("distance_method = %v, want bbox", det.Attributes["distance_method"])
	}
}

func TestDistanceEstimateStage_BBoxEstimation(t *testing.T) {
	s := NewDistanceEstimateStage(&DistanceEstimateConfig{
		RefHeightPx:  200,
		RefDistanceM: 10,
		ScaleFactor:  1.0,
	})

	// Box height = 200px → dist = 10 * 200 / 200 = 10m
	det := &types.Detection{
		Box: image.Rect(0, 0, 50, 200),
	}
	dist := s.estimateFromBBox(det, 1080)
	if math.Abs(dist-10.0) > 0.01 {
		t.Errorf("estimateFromBBox = %f, want 10.0", dist)
	}

	// Zero frame height → 0
	dist2 := s.estimateFromBBox(det, 0)
	if dist2 != 0 {
		t.Errorf("estimateFromBBox with zero frameH = %f, want 0", dist2)
	}

	// Zero box height → 0
	det2 := &types.Detection{
		Box: image.Rect(0, 0, 50, 0),
	}
	dist3 := s.estimateFromBBox(det2, 1080)
	if dist3 != 0 {
		t.Errorf("estimateFromBBox with zero box height = %f, want 0", dist3)
	}
}

func TestDistanceEstimateStage_EMASmoothingFromProcess(t *testing.T) {
	s := NewDistanceEstimateStage(&DistanceEstimateConfig{
		Method:       "bbox",
		RefHeightPx:  200,
		RefDistanceM: 10,
		ScaleFactor:  1.0,
		MaxDistanceM: 200,
		SmoothAlpha:  0.5,
	})

	now := time.Now()

	// Frame 1: box height 200px → dist = 10m
	ctx1 := core.NewPipelineContext()
	ctx1.Timestamp = now
	ctx1.FrameWidth = 1920
	ctx1.FrameHeight = 1080
	ctx1.Detections = []*types.Detection{
		{
			ClassID: 0, Score: 0.9, TrackID: 1,
			Box: image.Rect(10, 10, 50, 210), // 200px high → 10m
		},
	}
	_ = s.Process(ctx1)
	initialDist := s.Distances[1].SmoothDistM

	// Frame 2: box height 100px → dist = 20m → EMA = 0.5*20 + 0.5*10 = 15m
	ctx2 := core.NewPipelineContext()
	ctx2.Timestamp = now.Add(100 * time.Millisecond)
	ctx2.FrameWidth = 1920
	ctx2.FrameHeight = 1080
	ctx2.Detections = []*types.Detection{
		{
			ClassID: 0, Score: 0.9, TrackID: 1,
			Box: image.Rect(10, 10, 50, 110), // 100px high → 20m
		},
	}
	_ = s.Process(ctx2)

	expectedEMA := 0.5*20.0 + 0.5*initialDist
	gotEMA := s.Distances[1].SmoothDistM
	if math.Abs(gotEMA-expectedEMA) > 0.1 {
		t.Errorf("EMA smooth = %f, want %f (alpha=0.5, raw=20, prev=%.1f)", gotEMA, expectedEMA, initialDist)
	}
}
