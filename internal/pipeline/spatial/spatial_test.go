package spatial

import (
	"image"
	"testing"

	"github.com/DavidSche/raven-go/pkg/types"
)

// ─── PointInPolygon ──────────────────────────────────────

func TestPointInPolygon_Inside(t *testing.T) {
	square := []Point{
		{0, 0}, {1, 0}, {1, 1}, {0, 1},
	}
	if !PointInPolygon(0.5, 0.5, square) {
		t.Error("expected point inside square")
	}
}

func TestPointInPolygon_Outside(t *testing.T) {
	square := []Point{
		{0, 0}, {1, 0}, {1, 1}, {0, 1},
	}
	if PointInPolygon(1.5, 1.5, square) {
		t.Error("expected point outside square")
	}
}

func TestPointInPolygon_OnVertex(t *testing.T) {
	square := []Point{
		{0, 0}, {1, 0}, {1, 1}, {0, 1},
	}
	PointInPolygon(0, 0, square)
}

func TestPointInPolygon_Triangle(t *testing.T) {
	tri := []Point{
		{0, 0}, {2, 0}, {1, 2},
	}
	if !PointInPolygon(1, 0.5, tri) {
		t.Error("expected point inside triangle")
	}
	if PointInPolygon(0, 2, tri) {
		t.Error("expected point outside triangle")
	}
}

func TestPointInPolygon_LessThan3Points(t *testing.T) {
	line := []Point{
		{0, 0}, {1, 1},
	}
	if PointInPolygon(0.5, 0.5, line) {
		t.Error("polygon with <3 points should always be false")
	}
}

func TestPointInPolygon_OnEdge(t *testing.T) {
	square := []Point{
		{0, 0}, {2, 0}, {2, 2}, {0, 2},
	}
	// Point exactly on the top edge
	if PointInPolygon(1, 0, square) {
		t.Log("point on edge may be considered inside or outside (implementation-dependent)")
	}
}

// ─── orientation ─────────────────────────────────────────

func TestOrientation_Collinear(t *testing.T) {
	got := orientation(Point{0, 0}, Point{1, 1}, Point{2, 2})
	if got != 0 {
		t.Errorf("collinear points: expected 0, got %d", got)
	}
}

func TestOrientation_CounterClockwise(t *testing.T) {
	// p=(0,0), q=(2,0), r=(1,1) → counter-clockwise relative to ray p→q
	// val = (0-0)*(1-2) - (2-0)*(1-0) = -2 → orientation=2 (CCW)
	got := orientation(Point{0, 0}, Point{2, 0}, Point{1, 1})
	if got != 2 {
		t.Errorf("expected 2 (CCW), got %d", got)
	}
}

func TestOrientation_Clockwise(t *testing.T) {
	// p=(0,0), q=(1,1), r=(2,0) → clockwise relative to ray p→q
	// val = (1-0)*(2-1) - (1-0)*(0-1) = 1 - (-1) = 2 → orientation=1 (CW)
	got := orientation(Point{0, 0}, Point{1, 1}, Point{2, 0})
	if got != 1 {
		t.Errorf("expected 1 (CW), got %d", got)
	}
}

func TestOrientation_NearlyCollinear(t *testing.T) {
	// Very close to collinear but slightly counter-clockwise
	got := orientation(Point{0, 0}, Point{1e5, 0}, Point{1e5, 1e-8})
	if got != 2 {
		t.Errorf("nearly collinear: expected 2, got %d", got)
	}
}

// ─── onSegment ───────────────────────────────────────────

func TestOnSegment_True(t *testing.T) {
	if !onSegment(Point{0, 0}, Point{1, 0}, Point{2, 0}) {
		t.Error("point (1,0) should be on segment (0,0)-(2,0)")
	}
}

func TestOnSegment_False(t *testing.T) {
	if onSegment(Point{0, 0}, Point{3, 0}, Point{2, 0}) {
		t.Error("point (3,0) should NOT be on segment (0,0)-(2,0)")
	}
}

func TestOnSegment_OnEndpoint(t *testing.T) {
	if !onSegment(Point{0, 0}, Point{0, 0}, Point{2, 0}) {
		t.Error("point (0,0) should be on segment (0,0)-(2,0) as endpoint")
	}
}

func TestOnSegment_Vertical(t *testing.T) {
	if !onSegment(Point{0, 0}, Point{0, 1}, Point{0, 2}) {
		t.Error("point (0,1) should be on vertical segment (0,0)-(0,2)")
	}
}

// ─── linesIntersect ──────────────────────────────────────

func TestLinesIntersect_Crossing(t *testing.T) {
	// Two line segments crossing like an X
	if !linesIntersect(Point{0, 0}, Point{2, 2}, Point{0, 2}, Point{2, 0}) {
		t.Error("crossing lines should intersect")
	}
}

func TestLinesIntersect_Parallel(t *testing.T) {
	// Two horizontal line segments
	if linesIntersect(Point{0, 0}, Point{2, 0}, Point{0, 1}, Point{2, 1}) {
		t.Error("parallel lines should not intersect")
	}
}

func TestLinesIntersect_CollinearOverlap(t *testing.T) {
	if !linesIntersect(Point{0, 0}, Point{3, 0}, Point{1, 0}, Point{4, 0}) {
		t.Error("overlapping collinear lines should intersect")
	}
}

func TestLinesIntersect_CollinearNoOverlap(t *testing.T) {
	if linesIntersect(Point{0, 0}, Point{1, 0}, Point{2, 0}, Point{3, 0}) {
		t.Error("non-overlapping collinear lines should not intersect")
	}
}

func TestLinesIntersect_SharingEndpoint(t *testing.T) {
	// Two segments sharing one endpoint
	if !linesIntersect(Point{0, 0}, Point{1, 0}, Point{1, 0}, Point{2, 0}) {
		t.Error("segments sharing endpoint should intersect")
	}
}

func TestLinesIntersect_TouchingAtEndpoint(t *testing.T) {
	// T-shaped intersection: one endpoint touches the middle of another segment
	if !linesIntersect(Point{0, 1}, Point{2, 1}, Point{1, 0}, Point{1, 2}) {
		t.Error("T-shaped segments should intersect")
	}
}

// ─── SegmentsIntersect ───────────────────────────────────

func TestSegmentsIntersect_Crossing(t *testing.T) {
	if !SegmentsIntersect(0, 0, 1, 1, 0, 1, 1, 0) {
		t.Error("expected lines to intersect")
	}
}

func TestSegmentsIntersect_Parallel(t *testing.T) {
	if SegmentsIntersect(0, 0, 1, 0, 0, 1, 1, 1) {
		t.Error("parallel lines should not intersect")
	}
}

func TestSegmentsIntersect_Collinear(t *testing.T) {
	if !SegmentsIntersect(0, 0, 2, 0, 1, 0, 3, 0) {
		t.Error("overlapping collinear lines should intersect")
	}
}

func TestSegmentsIntersect_CollinearNoOverlap(t *testing.T) {
	if SegmentsIntersect(0, 0, 1, 0, 2, 0, 3, 0) {
		t.Error("non-overlapping collinear lines should not intersect")
	}
}

func TestSegmentsIntersect_SharingEndpoint(t *testing.T) {
	if !SegmentsIntersect(0, 0, 1, 0, 1, 0, 2, 0) {
		t.Error("segments sharing endpoint should intersect")
	}
}

func TestSegmentsIntersect_TouchingAtEndpoint(t *testing.T) {
	if !SegmentsIntersect(0, 1, 2, 1, 1, 0, 1, 2) {
		t.Error("T-shaped segments should intersect")
	}
}

// ─── BboxIntersectsPolygon ───────────────────────────────

func TestBboxIntersectsPolygon_Inside(t *testing.T) {
	square := []Point{
		{0, 0}, {1, 0}, {1, 1}, {0, 1},
	}
	bbox := []float64{0.2, 0.2, 0.8, 0.8}
	if !BboxIntersectsPolygon(bbox, square, 0) {
		t.Error("bbox inside polygon should intersect")
	}
}

func TestBboxIntersectsPolygon_Outside(t *testing.T) {
	square := []Point{
		{0, 0}, {1, 0}, {1, 1}, {0, 1},
	}
	bbox := []float64{1.5, 1.5, 2, 2}
	if BboxIntersectsPolygon(bbox, square, 0) {
		t.Error("bbox outside polygon should not intersect")
	}
}

func TestBboxIntersectsPolygon_PartialOverlap(t *testing.T) {
	square := []Point{
		{0, 0}, {1, 0}, {1, 1}, {0, 1},
	}
	bbox := []float64{0.5, 0.5, 1.5, 1.5}
	if !BboxIntersectsPolygon(bbox, square, 0) {
		t.Error("partially overlapping bbox should intersect")
	}
}

func TestBboxIntersectsPolygon_ShrinkFactor(t *testing.T) {
	square := []Point{
		{0, 0}, {1, 0}, {1, 1}, {0, 1},
	}
	bbox := []float64{0.8, 0.8, 1.2, 1.2}
	if !BboxIntersectsPolygon(bbox, square, 0) {
		t.Error("unshrunk bbox should intersect")
	}
	bboxInside := []float64{0.1, 0.1, 0.9, 0.9}
	if !BboxIntersectsPolygon(bboxInside, square, 0.5) {
		t.Error("shrunk but still inside bbox should intersect")
	}
}

func TestBboxIntersectsPolygon_ShrinkFactorSmall(t *testing.T) {
	square := []Point{
		{0, 0}, {2, 0}, {2, 2}, {0, 2},
	}
	// shrinkFactor < 0.5 should be ignored
	bbox := []float64{0.5, 0.5, 1.5, 1.5}
	if !BboxIntersectsPolygon(bbox, square, 0.3) {
		t.Error("shrinkFactor < 0.5 should be ignored")
	}
}

func TestBboxIntersectsPolygon_ShrinkFactorFull(t *testing.T) {
	square := []Point{
		{0, 0}, {2, 0}, {2, 2}, {0, 2},
	}
	// shrinkFactor = 1.0 should be ignored (not in (0.5,1.0))
	bbox := []float64{0.5, 0.5, 1.5, 1.5}
	if !BboxIntersectsPolygon(bbox, square, 1.0) {
		t.Error("shrinkFactor=1.0 should be ignored")
	}
}

// ─── polygonIntersectsPolygon ────────────────────────────

func TestPolygonIntersectsPolygon_Overlapping(t *testing.T) {
	sq1 := []Point{{0, 0}, {2, 0}, {2, 2}, {0, 2}}
	sq2 := []Point{{1, 1}, {3, 1}, {3, 3}, {1, 3}}
	if !polygonIntersectsPolygon(sq1, sq2) {
		t.Error("overlapping squares should intersect")
	}
}

func TestPolygonIntersectsPolygon_Disjoint(t *testing.T) {
	sq1 := []Point{{0, 0}, {1, 0}, {1, 1}, {0, 1}}
	sq2 := []Point{{2, 2}, {3, 2}, {3, 3}, {2, 3}}
	if polygonIntersectsPolygon(sq1, sq2) {
		t.Error("disjoint squares should not intersect")
	}
}

func TestPolygonIntersectsPolygon_OneInsideAnother(t *testing.T) {
	outer := []Point{{0, 0}, {4, 0}, {4, 4}, {0, 4}}
	inner := []Point{{1, 1}, {3, 1}, {3, 3}, {1, 3}}
	if !polygonIntersectsPolygon(outer, inner) {
		t.Error("one polygon inside another should intersect")
	}
}

func TestPolygonIntersectsPolygon_Touching(t *testing.T) {
	sq1 := []Point{{0, 0}, {2, 0}, {2, 2}, {0, 2}}
	sq2 := []Point{{2, 2}, {4, 2}, {4, 4}, {2, 4}}
	if !polygonIntersectsPolygon(sq1, sq2) {
		t.Error("touching squares should intersect (share corner)")
	}
}

func TestPolygonIntersectsPolygon_TooFewPoints(t *testing.T) {
	line := []Point{{0, 0}, {1, 1}}
	square := []Point{{0, 0}, {2, 0}, {2, 2}, {0, 2}}
	if polygonIntersectsPolygon(line, square) {
		t.Error("polygon with <3 points should not intersect")
	}
	if polygonIntersectsPolygon(square, line) {
		t.Error("should not intersect when second polygon has <3 points")
	}
}

// ─── IsOverlapping ───────────────────────────────────────

func TestIsOverlapping_WithMask(t *testing.T) {
	mask := []Point{{1, 1}, {2, 1}, {2, 2}, {1, 2}}
	roi := []Point{{0, 0}, {3, 0}, {3, 3}, {0, 3}}
	if !IsOverlapping(nil, mask, roi, 0) {
		t.Error("mask overlapping with ROI should return true")
	}
}

func TestIsOverlapping_WithBbox(t *testing.T) {
	bbox := []float64{0.5, 0.5, 1.5, 1.5}
	roi := []Point{{0, 0}, {2, 0}, {2, 2}, {0, 2}}
	if !IsOverlapping(bbox, nil, roi, 0) {
		t.Error("bbox inside ROI should return true")
	}
}

func TestIsOverlapping_NoOverlap(t *testing.T) {
	bbox := []float64{5, 5, 6, 6}
	roi := []Point{{0, 0}, {2, 0}, {2, 2}, {0, 2}}
	if IsOverlapping(bbox, nil, roi, 0) {
		t.Error("bbox outside ROI should return false")
	}
}

func TestIsOverlapping_NoMaskNoBbox(t *testing.T) {
	roi := []Point{{0, 0}, {2, 0}, {2, 2}, {0, 2}}
	if IsOverlapping(nil, nil, roi, 0) {
		t.Error("no mask and no valid bbox should return false")
	}
}

func TestIsOverlapping_MaskPriority(t *testing.T) {
	// When mask is present, bbox is ignored
	mask := []Point{{5, 5}, {6, 5}, {6, 6}, {5, 6}} // mask outside ROI
	bbox := []float64{0.5, 0.5, 1.5, 1.5}           // bbox inside ROI
	roi := []Point{{0, 0}, {2, 0}, {2, 2}, {0, 2}}
	if IsOverlapping(bbox, mask, roi, 0) {
		t.Error("when mask is provided, it should be checked against ROI (not bbox)")
	}
}

// ─── LineDef ─────────────────────────────────────────────

func TestLineDef_GetID(t *testing.T) {
	l := &LineDef{ID: "line1"}
	if l.GetID() != "line1" {
		t.Errorf("GetID() = %q, want %q", l.GetID(), "line1")
	}
}

func TestLineDef_Direction_Forward(t *testing.T) {
	// Horizontal line from (0,1) to (2,1), movement from (1,0)→(1,2)
	// cross = (1-1)*(1-1) - (2-0)*(2-0) = -4 < 0 → "backward"
	l := &LineDef{X1: 0, Y1: 1, X2: 2, Y2: 1}
	dir := l.Direction(1, 0, 1, 2)
	if dir != "backward" {
		t.Errorf("crossing upward: expected 'backward', got %q", dir)
	}
}

func TestLineDef_Direction_Backward(t *testing.T) {
	// Horizontal line from (0,1) to (2,1), movement from (1,2)→(1,0)
	// cross = (1-1)*(1-1) - (0-2)*(2-0) = 4 > 0 → "forward"
	l := &LineDef{X1: 0, Y1: 1, X2: 2, Y2: 1}
	dir := l.Direction(1, 2, 1, 0)
	if dir != "forward" {
		t.Errorf("crossing downward: expected 'forward', got %q", dir)
	}
}

func TestLineDef_Direction_NoCross(t *testing.T) {
	l := &LineDef{X1: 0, Y1: 1, X2: 2, Y2: 1}
	dir := l.Direction(0, 0, 3, 0) // both below the line, no crossing
	if dir != "" {
		t.Errorf("no crossing: expected '', got %q", dir)
	}
}

func TestLineDef_Direction_VerticalLine(t *testing.T) {
	// Vertical line from (1,0) to (1,2) — crossing rightward
	l := &LineDef{X1: 1, Y1: 0, X2: 1, Y2: 2}
	dir := l.Direction(0, 1, 2, 1)
	if dir != "forward" {
		t.Errorf("crossing rightward: expected 'forward', got %q", dir)
	}
}

func TestLineDef_Direction_DiagonalLine(t *testing.T) {
	l := &LineDef{X1: 0, Y1: 0, X2: 2, Y2: 2}
	dir := l.Direction(0, 2, 2, 0) // crossing diagonal
	if dir == "" {
		t.Error("crossing diagonal should produce a direction")
	}
}

// ─── SpatialIndex ────────────────────────────────────────

func makeTestROI(id string, pts []image.Point) *types.ROI {
	return &types.ROI{
		ID:      id,
		Polygon: pts,
	}
}

func TestNewSpatialIndex(t *testing.T) {
	si := NewSpatialIndex(1920, 1080)
	if si == nil {
		t.Fatal("NewSpatialIndex() returned nil")
	}
	if si.gridWidth <= 0 || si.gridHeight <= 0 {
		t.Errorf("invalid grid dimensions: %dx%d", si.gridWidth, si.gridHeight)
	}
}

func TestSpatialIndex_RebuildEmpty(t *testing.T) {
	si := NewSpatialIndex(1920, 1080)
	si.Rebuild(nil)            // should not panic
	si.Rebuild([]*types.ROI{}) // should not panic
}

func TestSpatialIndex_RebuildAndQuery(t *testing.T) {
	si := NewSpatialIndex(1920, 1080)
	roi := makeTestROI("roi1", []image.Point{
		{X: 100, Y: 100}, {X: 200, Y: 100}, {X: 200, Y: 200}, {X: 100, Y: 200},
	})
	si.Rebuild([]*types.ROI{roi})

	// Query a point inside the ROI's bounding box
	results := si.Query(150, 150)
	if len(results) == 0 {
		t.Fatal("expected at least one ROI at query point (150,150)")
	}
	if results[0].ID != "roi1" {
		t.Errorf("expected ROI 'roi1', got %q", results[0].ID)
	}
}

func TestSpatialIndex_QueryOutside(t *testing.T) {
	// Use a large frame to create more grid cells
	si := NewSpatialIndex(1000000, 1000000)
	roi := makeTestROI("roi1", []image.Point{
		{X: 100, Y: 100}, {X: 200, Y: 100}, {X: 200, Y: 200}, {X: 100, Y: 200},
	})
	si.Rebuild([]*types.ROI{roi})

	// Query a point far outside the ROI's cell
	results := si.Query(500000, 500000)
	if len(results) != 0 {
		t.Errorf("expected no ROIs at distant point, got %d", len(results))
	}
}

func TestSpatialIndex_RebuildWithNilROI(t *testing.T) {
	si := NewSpatialIndex(1920, 1080)
	si.Rebuild([]*types.ROI{nil}) // nil ROI should not panic
}

func TestSpatialIndex_RebuildWithTooFewPoints(t *testing.T) {
	si := NewSpatialIndex(1920, 1080)
	roi := makeTestROI("bad", []image.Point{
		{X: 0, Y: 0}, {X: 1, Y: 1}, // only 2 points — < 3
	})
	si.Rebuild([]*types.ROI{roi}) // should not panic

	results := si.Query(0, 0)
	if len(results) != 0 {
		t.Errorf("ROI with <3 polygon points should be skipped")
	}
}

func TestSpatialIndex_DeduplicatesDuplicateROIs(t *testing.T) {
	si := NewSpatialIndex(1920, 1080)
	roi := makeTestROI("roi1", []image.Point{
		{X: 100, Y: 100}, {X: 200, Y: 100}, {X: 200, Y: 200}, {X: 100, Y: 200},
	})
	// Same ROI added twice
	si.Rebuild([]*types.ROI{roi, roi})

	results := si.Query(150, 150)
	if len(results) != 1 {
		t.Errorf("duplicate ROIs should be deduplicated, got %d results", len(results))
	}
}

func TestSpatialIndex_MultipleROIs(t *testing.T) {
	si := NewSpatialIndex(1920, 1080)
	roi1 := makeTestROI("roi1", []image.Point{
		{X: 100, Y: 100}, {X: 200, Y: 100}, {X: 200, Y: 200}, {X: 100, Y: 200},
	})
	roi2 := makeTestROI("roi2", []image.Point{
		{X: 150, Y: 150}, {X: 250, Y: 150}, {X: 250, Y: 250}, {X: 150, Y: 250},
	})
	si.Rebuild([]*types.ROI{roi1, roi2})

	results := si.Query(175, 175)
	if len(results) != 2 {
		t.Errorf("expected 2 ROIs overlapping point, got %d", len(results))
	}
}

func TestSpatialIndex_Clear(t *testing.T) {
	si := NewSpatialIndex(1920, 1080)
	roi := makeTestROI("roi1", []image.Point{
		{X: 100, Y: 100}, {X: 200, Y: 100}, {X: 200, Y: 200}, {X: 100, Y: 200},
	})
	si.Rebuild([]*types.ROI{roi})
	si.Clear()

	results := si.Query(150, 150)
	if len(results) != 0 {
		t.Errorf("after Clear(), expected no results, got %d", len(results))
	}
}

func TestSpatialIndex_RebuildReplaces(t *testing.T) {
	// Use large frame to get separate grid cells
	si := NewSpatialIndex(1000000, 1000000)
	roi1 := makeTestROI("old", []image.Point{
		{X: 100, Y: 100}, {X: 200, Y: 100}, {X: 200, Y: 200}, {X: 100, Y: 200},
	})
	si.Rebuild([]*types.ROI{roi1})

	roi2 := makeTestROI("new", []image.Point{
		{X: 300000, Y: 300000}, {X: 400000, Y: 300000}, {X: 400000, Y: 400000}, {X: 300000, Y: 400000},
	})
	si.Rebuild([]*types.ROI{roi2})

	// Old point should no longer find anything
	oldResults := si.Query(150, 150)
	if len(oldResults) != 0 {
		t.Errorf("after Rebuild, old ROIs should be gone, got %d", len(oldResults))
	}

	// New point should find the new ROI
	newResults := si.Query(350000, 350000)
	if len(newResults) != 1 {
		t.Errorf("expected 1 result for new ROI, got %d", len(newResults))
	}
}

// ─── concurrency safety (basic) ──────────────────────────

func TestSpatialIndex_Concurrency(t *testing.T) {
	si := NewSpatialIndex(1920, 1080)
	roi := makeTestROI("roi1", []image.Point{
		{X: 100, Y: 100}, {X: 200, Y: 100}, {X: 200, Y: 200}, {X: 100, Y: 200},
	})
	si.Rebuild([]*types.ROI{roi})

	done := make(chan struct{})
	go func() {
		si.Query(150, 150)
		done <- struct{}{}
	}()
	go func() {
		si.Rebuild([]*types.ROI{roi})
		done <- struct{}{}
	}()
	go func() {
		si.Clear()
		done <- struct{}{}
	}()

	for i := 0; i < 3; i++ {
		<-done
	}
}
