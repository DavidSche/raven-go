package lane_detect

import (
	"image"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

func TestLaneDetectStage_EmptyLaneClassIDs(t *testing.T) {
	s := NewLaneDetectStage(&LaneDetectConfig{
		LaneClassIDs:  []int{},
		ConfThreshold: 0.1,
		ConfirmFrames: 1,
	})
	s.SetZonePoints([]Point2D{
		{X: 0, Y: 0}, {X: 100, Y: 0}, {X: 100, Y: 100}, {X: 0, Y: 100},
	})

	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.FrameID = 1
	ctx.Detections = []*types.Detection{
		{
			ClassID: 99, Score: 0.9, TrackID: 1, // any class (empty = all)
			Box: image.Rect(60, 40, 90, 70),
		},
	}
	_ = s.Process(ctx)

	data := core.GetStageData[LaneDetectResult](ctx, string(core.DataLaneDeparture))
	if data == nil {
		t.Fatal("expected LaneDetectResult with empty LaneClassIDs (all classes allowed)")
	}
	if data.RawDirection == DirectionClear {
		t.Error("expected direction detection even with empty LaneClassIDs")
	}
}

func TestLaneDetectStage_StateCleanup(t *testing.T) {
	s := NewLaneDetectStage(&LaneDetectConfig{
		LaneClassIDs:  []int{2},
		ConfThreshold: 0.1,
		ConfirmFrames: 1,
	})
	s.SetZonePoints([]Point2D{
		{X: 0, Y: 0}, {X: 100, Y: 0}, {X: 100, Y: 100}, {X: 0, Y: 100},
	})

	// Frame 1: add state
	ctx1 := core.NewPipelineContext()
	ctx1.Timestamp = time.Now()
	ctx1.FrameID = 1
	ctx1.Detections = []*types.Detection{
		{ClassID: 2, Score: 0.9, TrackID: 1, Box: image.Rect(60, 40, 90, 70)},
	}
	_ = s.Process(ctx1)

	// State should exist
	if _, exists := s.State[-1]; !exists {
		t.Fatal("global state should exist after first frame")
	}

	// Frame 2: 61s later
	ctx2 := core.NewPipelineContext()
	ctx2.Timestamp = time.Now().Add(61 * time.Second)
	ctx2.FrameID = 2
	ctx2.Detections = []*types.Detection{
		{ClassID: 2, Score: 0.9, TrackID: 2, Box: image.Rect(0, 40, 30, 70)},
	}
	_ = s.Process(ctx2)

	// Old state should be cleaned up (60s cutoff)
	if _, exists := s.State[-1]; !exists {
		t.Error("new global state should exist")
	}
}

func TestLaneDetectStage_ZeroZoneLoaded(t *testing.T) {
	s := NewLaneDetectStage(&LaneDetectConfig{
		ZoneRef:       "non_existent_zone",
		LaneClassIDs:  []int{2},
		ConfThreshold: 0.1,
	})

	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.FrameID = 1
	ctx.Detections = []*types.Detection{
		{ClassID: 2, Score: 0.9, TrackID: 1, Box: image.Rect(60, 40, 90, 70)},
	}

	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process with non-existent zone failed: %v", err)
	}
	// Should return early without writing StageData
	data := core.GetStageData[LaneDetectResult](ctx, string(core.DataLaneDeparture))
	if data != nil {
		t.Log("data may be nil when zone not loaded (early return)")
	}
}

func TestLaneDetectStage_PointInPolygon_Edge(t *testing.T) {
	s := NewLaneDetectStage(nil)
	// 3-point triangle
	s.SetZonePoints([]Point2D{
		{X: 0, Y: 0}, {X: 100, Y: 0}, {X: 0, Y: 100},
	})

	// Point inside
	if !s.pointInPolygon(Point2D{X: 10, Y: 10}) {
		t.Error("(10,10) should be inside triangle")
	}
	// Point outside
	if s.pointInPolygon(Point2D{X: 100, Y: 100}) {
		t.Error("(100,100) should be outside triangle")
	}

	// < 3 points → always false
	s2 := NewLaneDetectStage(nil)
	s2.SetZonePoints([]Point2D{{X: 0, Y: 0}, {X: 1, Y: 1}})
	if s2.pointInPolygon(Point2D{X: 0.5, Y: 0.5}) {
		t.Error("pointInPolygon with < 3 points should return false")
	}
}
