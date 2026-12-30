package lane_detect

import (
	"image"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

func TestLaneDetectStage_Name(t *testing.T) {
	s := NewLaneDetectStage(nil)
	if s.Name() != core.StageLaneDetect {
		t.Errorf("expected %s, got %s", core.StageLaneDetect, s.Name())
	}
}

func TestLaneDetectStage_DefaultConfig(t *testing.T) {
	s := NewLaneDetectStage(nil)
	if s.Cfg.ConfirmFrames != 3 {
		t.Errorf("default ConfirmFrames = %d, want 3", s.Cfg.ConfirmFrames)
	}
	if s.Cfg.ConfThreshold != 0.15 {
		t.Errorf("default ConfThreshold = %f, want 0.15", s.Cfg.ConfThreshold)
	}
}

func TestLaneDetectStage_ShouldProcess(t *testing.T) {
	s := NewLaneDetectStage(nil)

	// No detections → false
	ctx := core.NewPipelineContext()
	if s.ShouldProcess(ctx) {
		t.Error("ShouldProcess should be false with no detections")
	}

	// With detections → true
	ctx.Detections = []*types.Detection{
		{ClassID: 0, Score: 0.9, Box: image.Rect(0, 0, 50, 50)},
	}
	if !s.ShouldProcess(ctx) {
		t.Error("ShouldProcess should be true with detections")
	}
}

func TestLaneDetectStage_SetZonePoints(t *testing.T) {
	s := NewLaneDetectStage(nil)

	pts := []Point2D{
		{X: 0, Y: 0}, {X: 100, Y: 0}, {X: 100, Y: 100}, {X: 0, Y: 100},
	}
	s.SetZonePoints(pts)
	if !s.ZoneLoaded {
		t.Error("ZoneLoaded should be true after setting 4 points")
	}
	if s.ZoneCenterX != 50 {
		t.Errorf("ZoneCenterX = %f, want 50", s.ZoneCenterX)
	}
	if s.ZoneMinX != 0 {
		t.Errorf("ZoneMinX = %f, want 0", s.ZoneMinX)
	}
	if s.ZoneMaxX != 100 {
		t.Errorf("ZoneMaxX = %f, want 100", s.ZoneMaxX)
	}

	// Insufficient points (< 3)
	s2 := NewLaneDetectStage(nil)
	s2.SetZonePoints([]Point2D{{X: 0, Y: 0}, {X: 1, Y: 1}})
	if s2.ZoneLoaded {
		t.Error("ZoneLoaded should be false with < 3 points")
	}
}

func TestLaneDetectStage_PointInPolygon(t *testing.T) {
	s := NewLaneDetectStage(nil)
	s.SetZonePoints([]Point2D{
		{X: 0, Y: 0}, {X: 100, Y: 0}, {X: 100, Y: 100}, {X: 0, Y: 100},
	})

	tests := []struct {
		pt     Point2D
		inside bool
	}{
		{Point2D{X: 50, Y: 50}, true},
		{Point2D{X: 0, Y: 0}, true},     // corner
		{Point2D{X: 150, Y: 50}, false}, // outside right
		{Point2D{X: 50, Y: 150}, false}, // outside bottom
		{Point2D{X: -10, Y: 50}, false}, // outside left
	}

	for _, tc := range tests {
		got := s.pointInPolygon(tc.pt)
		if got != tc.inside {
			t.Errorf("pointInPolygon(%v) = %v, want %v", tc.pt, got, tc.inside)
		}
	}
}

func TestLaneDetectStage_SampleDetectionPoints(t *testing.T) {
	s := NewLaneDetectStage(nil)
	det := &types.Detection{
		Box: image.Rect(10, 20, 110, 120),
	}
	pts := s.sampleDetectionPoints(det)
	if len(pts) != 8 {
		t.Fatalf("got %d sample points, want 8", len(pts))
	}
	// Check corners
	if pts[0].X != 10 || pts[0].Y != 20 {
		t.Errorf("top-left = (%f,%f), want (10,20)", pts[0].X, pts[0].Y)
	}
	if pts[2].X != 110 || pts[2].Y != 120 {
		t.Errorf("bottom-right = (%f,%f), want (110,120)", pts[2].X, pts[2].Y)
	}
	// Check midpoints
	if pts[4].X != 60 || pts[4].Y != 20 {
		t.Errorf("top-mid = (%f,%f), want (60,20)", pts[4].X, pts[4].Y)
	}
	if pts[6].X != 60 || pts[6].Y != 120 {
		t.Errorf("bottom-mid = (%f,%f), want (60,120)", pts[6].X, pts[6].Y)
	}
}

func TestLaneDetectStage_Process_NoZone(t *testing.T) {
	s := NewLaneDetectStage(nil) // no zone loaded
	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.Detections = []*types.Detection{
		{
			ClassID: 2, Score: 0.9, TrackID: 1,
			Box: image.Rect(10, 10, 50, 100),
		},
	}

	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	// Should not crash. When no zone is loaded, Process returns early without writing StageData.
	// This is acceptable behavior — the stage will produce results once SetZonePoints() is called.
}

func TestLaneDetectStage_Process_DirectionDetection(t *testing.T) {
	s := NewLaneDetectStage(&LaneDetectConfig{
		LaneClassIDs:  []int{2},
		ConfThreshold: 0.1,
		ConfirmFrames: 1, // immediate
	})
	s.SetZonePoints([]Point2D{
		{X: 0, Y: 0}, {X: 100, Y: 0}, {X: 100, Y: 100}, {X: 0, Y: 100},
	})

	// Detection inside zone, centered on the right half → left departure
	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.FrameID = 1
	ctx.Detections = []*types.Detection{
		{
			ClassID: 2, Score: 0.9, TrackID: 1,
			Box: image.Rect(60, 40, 90, 70), // center X=75 > ZoneCenterX=50 → left
		},
	}

	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	data := core.GetStageData[LaneDetectResult](ctx, string(core.DataLaneDeparture))
	if data.RawDirection != DirectionLeft {
		t.Errorf("raw direction = %s, want %s (left)", data.RawDirection, DirectionLeft)
	}

	// Detection attributes should be set
	if ctx.Detections[0].Attributes["lane_departure"] != "left" {
		t.Errorf("lane_departure attr = %v, want left", ctx.Detections[0].Attributes["lane_departure"])
	}
}

func TestLaneDetectStage_Process_RightDeparture(t *testing.T) {
	s := NewLaneDetectStage(&LaneDetectConfig{
		LaneClassIDs:  []int{2},
		ConfThreshold: 0.1,
		ConfirmFrames: 1,
	})
	s.SetZonePoints([]Point2D{
		{X: 0, Y: 0}, {X: 100, Y: 0}, {X: 100, Y: 100}, {X: 0, Y: 100},
	})

	// Detection on the left half → right departure
	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.FrameID = 1
	ctx.Detections = []*types.Detection{
		{
			ClassID: 2, Score: 0.9, TrackID: 1,
			Box: image.Rect(10, 40, 40, 70), // center X=25 < ZoneCenterX=50 → right
		},
	}

	_ = s.Process(ctx)

	data := core.GetStageData[LaneDetectResult](ctx, string(core.DataLaneDeparture))
	if data.RawDirection != DirectionRight {
		t.Errorf("raw direction = %s, want %s (right)", data.RawDirection, DirectionRight)
	}
}

func TestLaneDetectStage_Process_ConfirmFrames(t *testing.T) {
	s := NewLaneDetectStage(&LaneDetectConfig{
		LaneClassIDs:  []int{2},
		ConfThreshold: 0.1,
		ConfirmFrames: 3, // need 3 consecutive frames
	})
	s.SetZonePoints([]Point2D{
		{X: 0, Y: 0}, {X: 100, Y: 0}, {X: 100, Y: 100}, {X: 0, Y: 100},
	})

	now := time.Now()
	dets := []*types.Detection{
		{
			ClassID: 2, Score: 0.9, TrackID: 1,
			Box: image.Rect(60, 40, 90, 70),
		},
	}

	// Frame 1-2: not yet confirmed (need 3)
	for i := 1; i <= 2; i++ {
		ctx := core.NewPipelineContext()
		ctx.Timestamp = now.Add(time.Duration(i) * 100 * time.Millisecond)
		ctx.FrameID = int64(i)
		ctx.Detections = dets
		_ = s.Process(ctx)

		data := core.GetStageData[LaneDetectResult](ctx, string(core.DataLaneDeparture))
		if data.Direction != DirectionClear {
			t.Errorf("Frame %d: direction should be clear (not yet confirmed), got %s", i, data.Direction)
		}
	}

	// Frame 3: should confirm
	ctx3 := core.NewPipelineContext()
	ctx3.Timestamp = now.Add(300 * time.Millisecond)
	ctx3.FrameID = 3
	ctx3.Detections = dets
	_ = s.Process(ctx3)

	data3 := core.GetStageData[LaneDetectResult](ctx3, string(core.DataLaneDeparture))
	if data3.Direction == DirectionClear {
		t.Error("Frame 3: direction should be confirmed after 3 consecutive frames")
	}
}

func TestLaneDetectStage_FormatDirection(t *testing.T) {
	if FormatDirection(DirectionLeft) != "Turn Left" {
		t.Errorf("DirectionLeft = %s, want 'Turn Left'", FormatDirection(DirectionLeft))
	}
	if FormatDirection(DirectionRight) != "Turn Right" {
		t.Errorf("DirectionRight = %s, want 'Turn Right'", FormatDirection(DirectionRight))
	}
	if FormatDirection(DirectionClear) != "Path Clear" {
		t.Errorf("DirectionClear = %s, want 'Path Clear'", FormatDirection(DirectionClear))
	}
}

func TestLaneDetectStage_DirectionColor(t *testing.T) {
	if DirectionColor(DirectionLeft) != "yellow" {
		t.Errorf("DirectionLeft color = %s, want yellow", DirectionColor(DirectionLeft))
	}
	if DirectionColor(DirectionRight) != "orange" {
		t.Errorf("DirectionRight color = %s, want orange", DirectionColor(DirectionRight))
	}
	if DirectionColor(DirectionClear) != "green" {
		t.Errorf("DirectionClear color = %s, want green", DirectionColor(DirectionClear))
	}
}
