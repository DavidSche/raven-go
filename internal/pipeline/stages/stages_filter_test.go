package stages

import (
	"image"
	"testing"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

// ─── 辅助函数 ─────────────────────────────────────────────────────────────

func newFilterDet(classID int, score float32, x1, y1, x2, y2 int) *types.Detection {
	return &types.Detection{
		ClassID: classID,
		Score:   score,
		Box:     image.Rect(x1, y1, x2, y2),
		TrackID: classID + 100, // ensure unique track IDs
	}
}

func newFilterCtx(dets []*types.Detection) *core.PipelineContext {
	ctx := core.NewPipelineContext()
	ctx.Detections = dets
	ctx.FrameID = 1
	ctx.FrameWidth = 1920
	ctx.FrameHeight = 1080
	return ctx
}

// ─── 创建与名称 ────────────────────────────────────────────────────────────

func TestFilterStageV2_New(t *testing.T) {
	s := NewFilterStageV2(10, 0.5, 5, []int{1, 2}, 1, 0)
	if s == nil {
		t.Fatal("NewFilterStageV2 returned nil")
	}
	if s.Name() != core.StageFilter {
		t.Errorf("Name() = %s, want %s", s.Name(), core.StageFilter)
	}
	// Temporal should NOT be created when minFrames=1 and cooldownMs=0
	if s.Temporal != nil {
		t.Error("Temporal should be nil when minFrames=1 and cooldownMs=0")
	}
}

func TestFilterStageV2_New_WithTemporal(t *testing.T) {
	s := NewFilterStageV2(10, 0.5, 5, nil, 3, 100)
	if s.Temporal == nil {
		t.Error("Temporal should be non-nil when minFrames>1 or cooldownMs>0")
	}
}

// ─── ShouldProcess ────────────────────────────────────────────────────────

func TestFilterStageV2_ShouldProcess(t *testing.T) {
	s := NewFilterStageV2(0, 0, 0, nil, 1, 0)

	// Empty detections → false
	ctx := newFilterCtx(nil)
	if s.ShouldProcess(ctx) {
		t.Error("ShouldProcess should be false with nil detections")
	}

	// With detections → true
	ctx.Detections = []*types.Detection{newFilterDet(0, 0.9, 0, 0, 50, 50)}
	if !s.ShouldProcess(ctx) {
		t.Error("ShouldProcess should be true with detections")
	}
}

// ─── Process: 基础过滤 ────────────────────────────────────────────────────

func TestFilterStageV2_Process_MinConf(t *testing.T) {
	s := NewFilterStageV2(0, 0.5, 0, nil, 1, 0)
	ctx := newFilterCtx([]*types.Detection{
		newFilterDet(0, 0.9, 0, 0, 50, 50), // keep
		newFilterDet(0, 0.3, 0, 0, 50, 50), // filter out (below minConf)
		newFilterDet(0, 0.7, 0, 0, 50, 50), // keep
	})
	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	if len(ctx.Detections) != 2 {
		t.Fatalf("after min_conf filter: got %d detections, want 2", len(ctx.Detections))
	}
	for _, d := range ctx.Detections {
		if d.Score < 0.5 {
			t.Errorf("detection with score %f should have been filtered out", d.Score)
		}
	}
}

func TestFilterStageV2_Process_MinBoxSize(t *testing.T) {
	s := NewFilterStageV2(30, 0, 0, nil, 1, 0) // min box size = 30
	ctx := newFilterCtx([]*types.Detection{
		newFilterDet(0, 0.9, 0, 0, 50, 50),  // 50x50 → keep
		newFilterDet(0, 0.9, 0, 0, 10, 10),  // 10x10 → filter out
		newFilterDet(0, 0.9, 0, 0, 40, 20),  // 40x20, min=20 < 30 → filter out
		newFilterDet(0, 0.9, 0, 0, 100, 30), // 100x30, both ≥ 30 → keep
	})
	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	if len(ctx.Detections) != 2 {
		t.Fatalf("after min_box_size filter: got %d detections, want 2", len(ctx.Detections))
	}
}

func TestFilterStageV2_Process_FilterClasses(t *testing.T) {
	s := NewFilterStageV2(0, 0, 0, []int{1, 3}, 1, 0) // only keep class 1 and 3
	ctx := newFilterCtx([]*types.Detection{
		newFilterDet(0, 0.9, 0, 0, 50, 50), // filter out
		newFilterDet(1, 0.9, 0, 0, 50, 50), // keep
		newFilterDet(2, 0.9, 0, 0, 50, 50), // filter out
		newFilterDet(3, 0.9, 0, 0, 50, 50), // keep
	})
	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	if len(ctx.Detections) != 2 {
		t.Fatalf("after class filter: got %d detections, want 2", len(ctx.Detections))
	}
	if ctx.Detections[0].ClassID != 1 {
		t.Errorf("first detection class = %d, want 1", ctx.Detections[0].ClassID)
	}
	if ctx.Detections[1].ClassID != 3 {
		t.Errorf("second detection class = %d, want 3", ctx.Detections[1].ClassID)
	}
}

func TestFilterStageV2_Process_MaxObjects(t *testing.T) {
	s := NewFilterStageV2(0, 0, 2, nil, 1, 0) // max 2 objects
	ctx := newFilterCtx([]*types.Detection{
		newFilterDet(0, 0.9, 0, 0, 50, 50),
		newFilterDet(1, 0.9, 0, 0, 50, 50),
		newFilterDet(2, 0.9, 0, 0, 50, 50),
		newFilterDet(3, 0.9, 0, 0, 50, 50),
	})
	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	if len(ctx.Detections) != 2 {
		t.Fatalf("after max_objects filter: got %d detections, want 2", len(ctx.Detections))
	}
}

func TestFilterStageV2_Process_NoDetections(t *testing.T) {
	s := NewFilterStageV2(0, 0, 0, nil, 1, 0)

	// Nil detections → filter turns nil into empty slice → len = 0
	ctx := newFilterCtx(nil)
	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process with nil detections failed: %v", err)
	}
	if len(ctx.Detections) != 0 {
		t.Errorf("nil detections: got %d, want 0", len(ctx.Detections))
	}

	// Empty slice → should stay empty
	ctx2 := newFilterCtx([]*types.Detection{})
	if err := s.Process(ctx2); err != nil {
		t.Fatalf("Process with empty detections failed: %v", err)
	}
	if len(ctx2.Detections) != 0 {
		t.Errorf("empty detections: got %d, want 0", len(ctx2.Detections))
	}
}

// ─── Process: 时间过滤（Temporal） ──────────────────────────────────────

func TestFilterStageV2_Process_Temporal_MinFrames(t *testing.T) {
	// minFrames=3: a detection needs 3 consecutive frames to appear
	s := NewFilterStageV2(0, 0, 0, nil, 3, 0)
	if s.Temporal == nil {
		t.Fatal("Temporal should be non-nil")
	}

	// Same detection appearing frame after frame
	det := newFilterDet(1, 0.9, 0, 0, 50, 50)

	// Frame 1: should be filtered (only 1 frame seen)
	ctx := newFilterCtx([]*types.Detection{det})
	ctx.FrameID = 1
	if err := s.Process(ctx); err != nil {
		t.Fatalf("Frame 1 failed: %v", err)
	}
	if len(ctx.Detections) != 0 {
		t.Errorf("Frame 1: got %d detections, want 0 (minFrames=3)", len(ctx.Detections))
	}

	// Frame 2: still filtered (only 2 frames seen)
	ctx2 := newFilterCtx([]*types.Detection{det})
	ctx2.FrameID = 2
	if err := s.Process(ctx2); err != nil {
		t.Fatalf("Frame 2 failed: %v", err)
	}
	if len(ctx2.Detections) != 0 {
		t.Errorf("Frame 2: got %d detections, want 0", len(ctx2.Detections))
	}

	// Frame 3: should appear now (3 consecutive frames)
	ctx3 := newFilterCtx([]*types.Detection{det})
	ctx3.FrameID = 3
	if err := s.Process(ctx3); err != nil {
		t.Fatalf("Frame 3 failed: %v", err)
	}
	if len(ctx3.Detections) != 1 {
		t.Errorf("Frame 3: got %d detections, want 1", len(ctx3.Detections))
	}
}

// ─── 验证 Process 不修改无关检测 ──────────────────────────────────────────

func TestFilterStageV2_Process_PreservesDetections(t *testing.T) {
	s := NewFilterStageV2(0, 0, 0, nil, 1, 0)
	dets := []*types.Detection{
		newFilterDet(0, 0.9, 10, 10, 50, 50),
		newFilterDet(1, 0.8, 20, 20, 60, 60),
	}
	ctx := newFilterCtx(dets)
	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	if len(ctx.Detections) != 2 {
		t.Fatalf("got %d detections, want 2", len(ctx.Detections))
	}
	// Verify detection fields preserved
	if ctx.Detections[0].ClassID != 0 || ctx.Detections[0].Score != 0.9 {
		t.Errorf("first detection fields modified")
	}
	if ctx.Detections[1].ClassID != 1 || ctx.Detections[1].Score != 0.8 {
		t.Errorf("second detection fields modified")
	}
}

// ─── Temporal: Cooldown ───────────────────────────────────────────────────

func TestFilterStageV2_Temporal_CooldownNotZero(t *testing.T) {
	// Just verify that cooldownMs > 0 creates temporal state
	s := NewFilterStageV2(0, 0, 0, nil, 1, 500)
	if s.Temporal == nil {
		t.Fatal("Temporal should be non-nil when cooldownMs > 0")
	}
}

// ─── UpdateConfig ─────────────────────────────────────────────────────────

func TestFilterStageV2_UpdateConfig(t *testing.T) {
	s := NewFilterStageV2(10, 0.5, 5, []int{1}, 1, 0)

	// Initial: no temporal
	if s.Temporal != nil {
		t.Error("initial Temporal should be nil")
	}

	// Update with minFrames > 1 → Temporal should be created
	s.UpdateConfig(20, 0.3, 10, []int{2, 3}, 3, 0)
	if s.Cfg.MinBoxSize != 20 {
		t.Errorf("MinBoxSize = %d, want 20", s.Cfg.MinBoxSize)
	}
	if s.Cfg.MinConf != 0.3 {
		t.Errorf("MinConf = %f, want 0.3", s.Cfg.MinConf)
	}
	if s.Cfg.MaxObjects != 10 {
		t.Errorf("MaxObjects = %d, want 10", s.Cfg.MaxObjects)
	}
	if len(s.Cfg.FilterClasses) != 2 || s.Cfg.FilterClasses[0] != 2 || s.Cfg.FilterClasses[1] != 3 {
		t.Errorf("FilterClasses = %v, want [2 3]", s.Cfg.FilterClasses)
	}
	if s.Cfg.MinFrames != 3 {
		t.Errorf("MinFrames = %d, want 3", s.Cfg.MinFrames)
	}
	if s.Temporal == nil {
		t.Error("Temporal should be created after UpdateConfig with minFrames > 1")
	}
}

// ─── Temporal: multiple detections with tracking ─────────────────────────

func TestFilterStageV2_Process_Temporal_MultipleTracks(t *testing.T) {
	s := NewFilterStageV2(0, 0, 0, nil, 2, 0)

	// Two different tracks appearing together
	dets := []*types.Detection{
		{ClassID: 0, Score: 0.9, Box: image.Rect(0, 0, 50, 50), TrackID: 1},
		{ClassID: 1, Score: 0.8, Box: image.Rect(100, 100, 150, 150), TrackID: 2},
	}

	// Frame 1: both still below minFrames=2 → none should appear
	ctx := newFilterCtx(dets)
	ctx.FrameID = 1
	if err := s.Process(ctx); err != nil {
		t.Fatal(err)
	}
	if len(ctx.Detections) != 0 {
		t.Errorf("Frame 1: got %d detections, want 0", len(ctx.Detections))
	}

	// Frame 2: both should now appear
	ctx2 := newFilterCtx(dets)
	ctx2.FrameID = 2
	if err := s.Process(ctx2); err != nil {
		t.Fatal(err)
	}
	if len(ctx2.Detections) != 2 {
		t.Errorf("Frame 2: got %d detections, want 2", len(ctx2.Detections))
	}
}

// ─── Temporal: detections without TrackID pass through ───────────────────

func TestFilterStageV2_Process_Temporal_NoTrackID(t *testing.T) {
	s := NewFilterStageV2(0, 0, 0, nil, 3, 0)

	// Detection without TrackID should always pass through even with minFrames
	det := &types.Detection{
		ClassID: 0, Score: 0.9, Box: image.Rect(0, 0, 50, 50),
		TrackID: 0,
	}
	ctx := newFilterCtx([]*types.Detection{det})
	ctx.FrameID = 1
	if err := s.Process(ctx); err != nil {
		t.Fatal(err)
	}
	if len(ctx.Detections) != 1 {
		t.Errorf("detection without TrackID: got %d, want 1", len(ctx.Detections))
	}
}
