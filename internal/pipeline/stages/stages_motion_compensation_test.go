package stages

import (
	"image"
	"testing"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

func TestMotionCompensationStage_Name(t *testing.T) {
	s := NewMotionCompensationStage(nil)
	if s.Name() != core.StageMotionCompensation {
		t.Errorf("Name() = %s, want %s", s.Name(), core.StageMotionCompensation)
	}
}

func TestMotionCompensationStage_ShouldProcess(t *testing.T) {
	s := NewMotionCompensationStage(nil)

	// No detections → false
	ctx := core.NewPipelineContext()
	if s.ShouldProcess(ctx) {
		t.Error("ShouldProcess should be false with no detections")
	}

	// With detections but no lag → false
	ctx.Detections = []*types.Detection{
		{ClassID: 0, Score: 0.9, Box: image.Rect(0, 0, 50, 50)},
	}
	if s.ShouldProcess(ctx) {
		t.Error("ShouldProcess should be false with InferenceLagMs=0")
	}

	// With detections and lag in range → true
	ctx.InferenceLagMs = 100
	if !s.ShouldProcess(ctx) {
		t.Error("ShouldProcess should be true with InferenceLagMs=100 and detections")
	}

	// With detections but lag too high → false
	ctx.InferenceLagMs = 600
	if s.ShouldProcess(ctx) {
		t.Error("ShouldProcess should be false with InferenceLagMs=600 (>500)")
	}
}

func TestMotionCompensationStage_Process(t *testing.T) {
	// Use existing mockTracker from stages_tracker_test.go (implements tracker.Tracker interface)
	s := NewMotionCompensationStage(&mockTracker{})

	ctx := core.NewPipelineContext()
	ctx.InferenceLagMs = 100
	ctx.Detections = []*types.Detection{
		{ClassID: 0, Score: 0.9, TrackID: 1, Box: image.Rect(0, 0, 50, 50)},
		{ClassID: 1, Score: 0.8, TrackID: 2, Box: image.Rect(60, 60, 100, 100)},
	}

	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	// Detections should be preserved
	if len(ctx.Detections) != 2 {
		t.Fatalf("got %d detections, want 2", len(ctx.Detections))
	}
	if ctx.Detections[0].ClassID != 0 || ctx.Detections[0].Score != 0.9 {
		t.Errorf("first detection fields modified")
	}
}

func TestMotionCompensationStage_Process_NilTracker(t *testing.T) {
	s := NewMotionCompensationStage(nil)

	ctx := core.NewPipelineContext()
	ctx.InferenceLagMs = 100
	ctx.Detections = []*types.Detection{
		{ClassID: 0, Score: 0.9, Box: image.Rect(0, 0, 50, 50)},
	}

	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed with nil tracker: %v", err)
	}
	if len(ctx.Detections) != 1 {
		t.Errorf("got %d detections, want 1", len(ctx.Detections))
	}
}
