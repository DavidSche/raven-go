package pose

import (
	"image"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

func TestPoseStage_Name(t *testing.T) {
	s := NewPoseStage(nil)
	if s.Name() != core.StagePose {
		t.Errorf("expected %s, got %s", core.StagePose, s.Name())
	}
}

func TestPoseStage_DefaultConfig(t *testing.T) {
	s := NewPoseStage(nil)
	if s.Cfg.MinConf != 0.25 {
		t.Errorf("default MinConf = %f, want 0.25", s.Cfg.MinConf)
	}
	if s.Cfg.MinKeypointConf != 0.3 {
		t.Errorf("default MinKeypointConf = %f, want 0.3", s.Cfg.MinKeypointConf)
	}
}

func TestPoseStage_ShouldProcess(t *testing.T) {
	s := NewPoseStage(nil)

	// No detections → false
	ctx := core.NewPipelineContext()
	if s.ShouldProcess(ctx) {
		t.Error("ShouldProcess should be false with no detections")
	}

	// With detections but no keypoints → true (detections exist)
	ctx.Detections = []*types.Detection{
		{ClassID: 0, Score: 0.9, Box: image.Rect(0, 0, 50, 50)},
	}
	if !s.ShouldProcess(ctx) {
		t.Error("ShouldProcess should be true with detections even without keypoints")
	}
}

func TestPoseStage_Process_ExtractsKeypoints(t *testing.T) {
	s := NewPoseStage(&PoseConfig{MinConf: 0.1, MinKeypointConf: 0.15})

	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.Detections = []*types.Detection{
		{
			ClassID: 0, Score: 0.9, TrackID: 1, ClassName: "person",
			Box: image.Rect(10, 10, 100, 200),
			KeyPoints: []types.KeyPoint{
				{X: 50, Y: 30, Score: 0.8},
				{X: 60, Y: 40, Score: 0.9},
				{X: 70, Y: 50, Score: 0.1}, // below min keypoint conf (0.15)
			},
		},
	}

	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	data := core.GetStageData[PoseResult](ctx, string(core.DataKeypoints))
	if data == nil {
		t.Fatal("expected PoseResult in StageData")
	}
	if len(data.Poses) != 1 {
		t.Fatalf("got %d poses, want 1", len(data.Poses))
	}
	if data.Poses[0].TrackID != 1 {
		t.Errorf("trackID = %d, want 1", data.Poses[0].TrackID)
	}
	if data.Poses[0].ValidCount != 2 {
		t.Errorf("validCount = %d, want 2 (two keypoints above 0.15)", data.Poses[0].ValidCount)
	}
	if len(data.Poses[0].Keypoints) != 3 {
		t.Errorf("keypoints count = %d, want 3", len(data.Poses[0].Keypoints))
	}

	// Verify detection attributes were set
	if ctx.Detections[0].Attributes["keypoint_count"] != 3 {
		t.Errorf("keypoint_count attr = %v, want 3", ctx.Detections[0].Attributes["keypoint_count"])
	}
	if ctx.Detections[0].Attributes["valid_keypoints"] != 2 {
		t.Errorf("valid_keypoints attr = %v, want 2", ctx.Detections[0].Attributes["valid_keypoints"])
	}
}

func TestPoseStage_Process_MinConfFilter(t *testing.T) {
	s := NewPoseStage(&PoseConfig{MinConf: 0.7, MinKeypointConf: 0.1})

	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.Detections = []*types.Detection{
		{
			ClassID: 0, Score: 0.5, Box: image.Rect(10, 10, 50, 50),
			KeyPoints: []types.KeyPoint{{X: 25, Y: 25, Score: 0.8}},
		},
		{
			ClassID: 1, Score: 0.9, Box: image.Rect(60, 10, 100, 50),
			KeyPoints: []types.KeyPoint{{X: 80, Y: 25, Score: 0.9}},
		},
	}

	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	data := core.GetStageData[PoseResult](ctx, string(core.DataKeypoints))
	if len(data.Poses) != 1 {
		t.Fatalf("got %d poses, want 1 (low conf filtered out)", len(data.Poses))
	}
	if data.Poses[0].ClassID != 1 {
		t.Errorf("pose classID = %d, want 1", data.Poses[0].ClassID)
	}
}

func TestPoseStage_Process_NoKeypoints(t *testing.T) {
	s := NewPoseStage(nil)

	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.Detections = []*types.Detection{
		{
			ClassID: 0, Score: 0.9, Box: image.Rect(10, 10, 50, 50),
			KeyPoints: nil,
		},
	}

	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	data := core.GetStageData[PoseResult](ctx, string(core.DataKeypoints))
	if len(data.Poses) != 0 {
		t.Errorf("expected 0 poses for detection without keypoints, got %d", len(data.Poses))
	}
}
