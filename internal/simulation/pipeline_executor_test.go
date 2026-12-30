package simulation

import (
	"image"
	"math"
	"testing"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

// ─── 辅助：构建 ROI ──────────────────────────────────────────────────────

// normalizedPoint 将归一化坐标 [0,1] 转为 ROI 内部存储格式（×10000）。
func normalizedPoint(x, y float64) image.Point {
	return image.Pt(int(x*10000), int(y*10000))
}

// newTestROI 构建一个用于测试的 ROI。
func newTestROI(id, name, rule string, pts []image.Point) *types.ROI {
	return &types.ROI{
		ID:      id,
		Name:    name,
		Type:    rule,
		Polygon: pts,
		Enabled: true,
	}
}

// newDetection 构建一个用于测试的检测结果。
func newDetection(classID int, x1, y1, x2, y2 int, trackID int) *types.Detection {
	return &types.Detection{
		ClassID: classID,
		Box:     image.Rect(x1, y1, x2, y2),
		TrackID: trackID,
	}
}

// ─── simPolygonArea ──────────────────────────────────────────────────────

func TestSimPolygonArea_Triangle(t *testing.T) {
	poly := []simPoint{
		{X: 0, Y: 0},
		{X: 4, Y: 0},
		{X: 0, Y: 3},
	}
	got := simPolygonArea(poly)
	// right triangle: area = ½ * 4 * 3 = 6
	if got != 6 {
		t.Errorf("triangle area = %f, want 6", got)
	}
}

func TestSimPolygonArea_Rectangle(t *testing.T) {
	poly := []simPoint{
		{X: 0, Y: 0},
		{X: 100, Y: 0},
		{X: 100, Y: 50},
		{X: 0, Y: 50},
	}
	got := simPolygonArea(poly)
	if got != 5000 {
		t.Errorf("rectangle area = %f, want 5000", got)
	}
}

func TestSimPolygonArea_Empty(t *testing.T) {
	if got := simPolygonArea(nil); got != 0 {
		t.Errorf("nil area = %f, want 0", got)
	}
	if got := simPolygonArea([]simPoint{}); got != 0 {
		t.Errorf("empty area = %f, want 0", got)
	}
	if got := simPolygonArea([]simPoint{{X: 0, Y: 0}}); got != 0 {
		t.Errorf("single point area = %f, want 0", got)
	}
	if got := simPolygonArea([]simPoint{{X: 0, Y: 0}, {X: 1, Y: 1}}); got != 0 {
		t.Errorf("two point area = %f, want 0", got)
	}
}

func TestSimPolygonArea_Concave(t *testing.T) {
	// L-shaped polygon (concave quadrilateral)
	poly := []simPoint{
		{X: 0, Y: 0},
		{X: 4, Y: 0},
		{X: 4, Y: 2},
		{X: 2, Y: 2},
		{X: 2, Y: 4},
		{X: 0, Y: 4},
	}
	got := simPolygonArea(poly)
	// area = 4*2 + 2*2 = 12
	if got != 12 {
		t.Errorf("L-shape area = %f, want 12", got)
	}
}

// ─── simLineIntersect ────────────────────────────────────────────────────

func TestSimLineIntersect_Crossing(t *testing.T) {
	// Line 1: (0,0)-(4,4)
	// Line 2: (0,4)-(4,0)
	p := simLineIntersect(
		simPoint{X: 0, Y: 0}, simPoint{X: 4, Y: 4},
		simPoint{X: 0, Y: 4}, simPoint{X: 4, Y: 0},
	)
	// Intersection should be (2,2)
	if math.Abs(p.X-2) > 1e-9 || math.Abs(p.Y-2) > 1e-9 {
		t.Errorf("crossing intersect = (%f,%f), want (2,2)", p.X, p.Y)
	}
}

func TestSimLineIntersect_EndpointTouch(t *testing.T) {
	// Line 1: (0,0)-(2,2)
	// Line 2: (2,2)-(4,0)
	p := simLineIntersect(
		simPoint{X: 0, Y: 0}, simPoint{X: 2, Y: 2},
		simPoint{X: 2, Y: 2}, simPoint{X: 4, Y: 0},
	)
	if math.Abs(p.X-2) > 1e-9 || math.Abs(p.Y-2) > 1e-9 {
		t.Errorf("endpoint touch = (%f,%f), want (2,2)", p.X, p.Y)
	}
}

func TestSimLineIntersect_Parallel(t *testing.T) {
	p := simLineIntersect(
		simPoint{X: 0, Y: 0}, simPoint{X: 4, Y: 0},
		simPoint{X: 0, Y: 2}, simPoint{X: 4, Y: 2},
	)
	// Parallel lines: denominator ≈ 0, return p (first param's start)
	if p.X != 0 || p.Y != 0 {
		t.Errorf("parallel intersect = (%f,%f), want (0,0)", p.X, p.Y)
	}
}

// ─── isInsideEdge ────────────────────────────────────────────────────────

func TestIsInsideEdge(t *testing.T) {
	// Edge from (0,0) to (4,0) — right side is "inside" (y ≥ 0)
	a, b := simPoint{X: 0, Y: 0}, simPoint{X: 4, Y: 0}

	tests := []struct {
		name string
		p    simPoint
		want bool
	}{
		{"above", simPoint{X: 2, Y: 1}, true},
		{"on edge", simPoint{X: 2, Y: 0}, true},
		{"below", simPoint{X: 2, Y: -1}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := isInsideEdge(tt.p, a, b)
			if got != tt.want {
				t.Errorf("isInsideEdge(%v) = %v, want %v", tt.p, got, tt.want)
			}
		})
	}
}

// ─── clipPolygonByBox ────────────────────────────────────────────────────

func TestClipPolygonByBox_FullyInside(t *testing.T) {
	box := []simPoint{
		{X: 0, Y: 0},
		{X: 100, Y: 0},
		{X: 100, Y: 100},
		{X: 0, Y: 100},
	}
	subject := []simPoint{
		{X: 10, Y: 10},
		{X: 20, Y: 10},
		{X: 20, Y: 20},
		{X: 10, Y: 20},
	}
	clipped := clipPolygonByBox(box, subject)
	if len(clipped) < 3 {
		t.Fatal("fully inside: clipped polygon is empty")
	}
	// Area should equal original subject area (10*10=100)
	area := simPolygonArea(clipped)
	if math.Abs(area-100) > 1e-6 {
		t.Errorf("fully inside: area = %f, want 100", area)
	}
}

func TestClipPolygonByBox_FullyOutside(t *testing.T) {
	box := []simPoint{
		{X: 0, Y: 0},
		{X: 100, Y: 0},
		{X: 100, Y: 100},
		{X: 0, Y: 100},
	}
	subject := []simPoint{
		{X: 200, Y: 200},
		{X: 300, Y: 200},
		{X: 300, Y: 300},
		{X: 200, Y: 300},
	}
	clipped := clipPolygonByBox(box, subject)
	if len(clipped) >= 3 {
		t.Errorf("fully outside: clipped polygon has %d vertices, want < 3", len(clipped))
	}
}

func TestClipPolygonByBox_PartialOverlap_RightHalf(t *testing.T) {
	box := []simPoint{
		{X: 0, Y: 0},
		{X: 100, Y: 0},
		{X: 100, Y: 100},
		{X: 0, Y: 100},
	}
	// Subject polygon spans from x=50 to x=150 → only right half inside
	subject := []simPoint{
		{X: 50, Y: 0},
		{X: 150, Y: 0},
		{X: 150, Y: 100},
		{X: 50, Y: 100},
	}
	clipped := clipPolygonByBox(box, subject)
	if len(clipped) < 3 {
		t.Fatal("partial overlap: clipped polygon is empty")
	}
	area := simPolygonArea(clipped)
	// Expected: 50*100 = 5000 (the half inside the box)
	if math.Abs(area-5000) > 1e-6 {
		t.Errorf("partial overlap: area = %f, want 5000", area)
	}
}

func TestClipPolygonByBox_PartialOverlap_Corner(t *testing.T) {
	box := []simPoint{
		{X: 0, Y: 0},
		{X: 100, Y: 0},
		{X: 100, Y: 100},
		{X: 0, Y: 100},
	}
	// Subject polygon: bottom-left corner clipped
	subject := []simPoint{
		{X: -50, Y: -50},
		{X: 50, Y: -50},
		{X: 50, Y: 50},
		{X: -50, Y: 50},
	}
	clipped := clipPolygonByBox(box, subject)
	if len(clipped) < 3 {
		t.Fatal("corner overlap: clipped polygon is empty")
	}
	area := simPolygonArea(clipped)
	// The visible portion is a 50x50 square → area = 2500
	if math.Abs(area-2500) > 1e-6 {
		t.Errorf("corner overlap: area = %f, want 2500", area)
	}
}

func TestClipPolygonByBox_BoxContainsSubject(t *testing.T) {
	// Subject is a triangle inside the box
	box := []simPoint{
		{X: 0, Y: 0},
		{X: 100, Y: 0},
		{X: 100, Y: 100},
		{X: 0, Y: 100},
	}
	subject := []simPoint{
		{X: 10, Y: 10},
		{X: 40, Y: 10},
		{X: 25, Y: 40},
	}
	clipped := clipPolygonByBox(box, subject)
	if len(clipped) < 3 {
		t.Fatal("box contains subject: clipped polygon is empty")
	}
	area := simPolygonArea(clipped)
	// Original triangle area = ½ * 30 * 30 = 450
	if math.Abs(area-450) > 1e-6 {
		t.Errorf("box contains subject: area = %f, want 450", area)
	}
}

// ─── calcBoxROIIntersectionRatio ─────────────────────────────────────────

func TestCalcBoxROIIntersectionRatio_NoOverlap(t *testing.T) {
	fw, fh := 1920, 1080
	// Box at top-left
	det := newDetection(0, 0, 0, 100, 100, 1)
	// ROI at bottom-right (normalized coords: 0.6~0.9 → pixel: 1152~1728, 648~972)
	roi := newTestROI("r1", "zone", "zone", []image.Point{
		normalizedPoint(0.6, 0.6),
		normalizedPoint(0.9, 0.6),
		normalizedPoint(0.9, 0.9),
		normalizedPoint(0.6, 0.9),
	})

	ratio := calcBoxROIIntersectionRatio(det, roi, fw, fh)
	if ratio != 0 {
		t.Errorf("no overlap: ratio = %f, want 0", ratio)
	}
}

func TestCalcBoxROIIntersectionRatio_FullyInside(t *testing.T) {
	fw, fh := 1920, 1080
	// Box inside ROI (100x100 box in a 200x200 ROI)
	// ROI: normalized (0.1~0.3) → pixel: (192~576, 108~324)
	det := newDetection(0, 200, 120, 300, 220, 1)
	roi := newTestROI("r1", "zone", "zone", []image.Point{
		normalizedPoint(0.1, 0.1),
		normalizedPoint(0.3, 0.1),
		normalizedPoint(0.3, 0.3),
		normalizedPoint(0.1, 0.3),
	})
	// Box area = 100*100 = 10000
	// Intersection area = 100*100 = 10000 (fully inside)
	// Ratio = 10000/10000 = 1.0
	ratio := calcBoxROIIntersectionRatio(det, roi, fw, fh)
	if math.Abs(ratio-1.0) > 1e-6 {
		t.Errorf("fully inside: ratio = %f, want 1.0", ratio)
	}
}

func TestCalcBoxROIIntersectionRatio_HalfOverlap(t *testing.T) {
	fw, fh := 1000, 1000
	// Box spans full width: x=0~1000, y=0~100, area = 100000
	det := newDetection(0, 0, 0, 1000, 100, 1)
	// ROI: left half, normalized (0,0)-(0.5,1.0) → pixel (0,0)-(500,1000)
	roi := newTestROI("r1", "zone", "zone", []image.Point{
		normalizedPoint(0, 0),
		normalizedPoint(0.5, 0),
		normalizedPoint(0.5, 1.0),
		normalizedPoint(0, 1.0),
	})
	// Only left half of box (x: 0~500) overlaps ROI → area = 500×100 = 50000
	// Ratio: 50000/100000 = 0.5
	ratio := calcBoxROIIntersectionRatio(det, roi, fw, fh)
	if math.Abs(ratio-0.5) > 1e-6 {
		t.Errorf("half overlap: ratio = %f, want 0.5", ratio)
	}
}

func TestCalcBoxROIIntersectionRatio_ZeroAreaBox(t *testing.T) {
	fw, fh := 1920, 1080
	// Zero-width box
	det := newDetection(0, 100, 100, 100, 200, 1)
	roi := newTestROI("r1", "zone", "zone", []image.Point{
		normalizedPoint(0, 0),
		normalizedPoint(1, 0),
		normalizedPoint(1, 1),
		normalizedPoint(0, 1),
	})
	ratio := calcBoxROIIntersectionRatio(det, roi, fw, fh)
	if ratio != 0 {
		t.Errorf("zero-width box: ratio = %f, want 0", ratio)
	}

	// Zero-height box
	det2 := newDetection(0, 100, 100, 200, 100, 1)
	ratio2 := calcBoxROIIntersectionRatio(det2, roi, fw, fh)
	if ratio2 != 0 {
		t.Errorf("zero-height box: ratio = %f, want 0", ratio2)
	}
}

func TestCalcBoxROIIntersectionRatio_ROIEncompassesBox(t *testing.T) {
	fw, fh := 1000, 1000
	// Small box inside large ROI
	det := newDetection(0, 100, 100, 200, 200, 1)
	// ROI covers nearly entire frame
	roi := newTestROI("r1", "full", "zone", []image.Point{
		normalizedPoint(0, 0),
		normalizedPoint(1, 0),
		normalizedPoint(1, 1),
		normalizedPoint(0, 1),
	})
	ratio := calcBoxROIIntersectionRatio(det, roi, fw, fh)
	// Box area = 10000, intersection = 10000
	if math.Abs(ratio-1.0) > 1e-6 {
		t.Errorf("ROI encompasses box: ratio = %f, want 1.0", ratio)
	}
}

func TestCalcBoxROIIntersectionRatio_BoxPartiallyOutside(t *testing.T) {
	fw, fh := 1920, 1080
	// Box half outside the frame (negative coords)
	det := newDetection(0, -50, -50, 150, 150, 1)
	// ROI covers entire frame
	roi := newTestROI("r1", "full", "zone", []image.Point{
		normalizedPoint(0, 0),
		normalizedPoint(1, 0),
		normalizedPoint(1, 1),
		normalizedPoint(0, 1),
	})

	ratio := calcBoxROIIntersectionRatio(det, roi, fw, fh)
	// Box area = 200*200 = 40000
	// ROI intersection = 150*150 = 22500 (the part inside [0,150]×[0,150])
	// Ratio = 22500/40000 = 0.5625
	if math.Abs(ratio-0.5625) > 1e-6 {
		t.Errorf("box partially outside: ratio = %f, want 0.5625", ratio)
	}
}

func TestCalcBoxROIIntersectionRatio_TriangularROI(t *testing.T) {
	fw, fh := 100, 100
	// Box at top-left
	det := newDetection(0, 0, 0, 50, 50, 1)
	// Triangular ROI covering bottom-right diagonal half
	roi := newTestROI("r1", "tri", "zone", []image.Point{
		normalizedPoint(0, 0),
		normalizedPoint(1, 0),
		normalizedPoint(0, 1),
	})
	// Box is at (0,0)-(50,50), ROI is the triangle with vertices at (0,0), (100,0), (0,100)
	// The box is fully inside the triangle, so ratio = 1.0
	ratio := calcBoxROIIntersectionRatio(det, roi, fw, fh)
	if math.Abs(ratio-1.0) > 0.02 {
		t.Errorf("triangular ROI: ratio = %f, want ~1.0", ratio)
	}
}

// ─── SimRuleEngine ───────────────────────────────────────────────────────

func TestSimRuleEngine_NoROI(t *testing.T) {
	// No ROI manager → no events
	engine := NewSimRuleEngine(nil, 5, 0)
	if engine.HasROIRules() {
		t.Error("HasROIRules should be false with nil ROI manager")
	}

	dets := []*types.Detection{newDetection(0, 0, 0, 100, 100, 1)}
	_, events := engine.Process(dets, 1920, 1080, &core.RuleContext{})
	if len(events) != 0 {
		t.Errorf("no ROI: got %d events, want 0", len(events))
	}
}

func TestSimRuleEngine_EmptyROIManager(t *testing.T) {
	roiMgr := NewROIManagerForSim()
	engine := NewSimRuleEngine(roiMgr, 5, 0)
	if engine.HasROIRules() {
		t.Error("HasROIRules should be false with empty ROI manager")
	}

	dets := []*types.Detection{newDetection(0, 0, 0, 100, 100, 1)}
	_, events := engine.Process(dets, 1920, 1080, &core.RuleContext{})
	if len(events) != 0 {
		t.Errorf("empty ROI manager: got %d events, want 0", len(events))
	}
}

func TestSimRuleEngine_CenterPointCheck_Inside(t *testing.T) {
	// areaRatioThreshold = 0 → use center-point check
	roiMgr := NewROIManagerForSim()
	roiMgr.regions["r1"] = newTestROI("r1", "zone", "intrusion", []image.Point{
		normalizedPoint(0.2, 0.2),
		normalizedPoint(0.8, 0.2),
		normalizedPoint(0.8, 0.8),
		normalizedPoint(0.2, 0.8),
	})

	engine := NewSimRuleEngine(roiMgr, 5, 0) // areaRatioThreshold = 0 → center-point
	if !engine.HasROIRules() {
		t.Error("HasROIRules should be true")
	}

	// Detection at center of ROI (pixel: 500, 500)
	fw, fh := 1000, 1000
	det := newDetection(0, 450, 450, 550, 550, 1) // trackID = 1
	dets := []*types.Detection{det}

	_, events := engine.Process(dets, fw, fh, &core.RuleContext{})
	if len(events) != 1 {
		t.Fatalf("center inside: got %d events, want 1", len(events))
	}
	if events[0].EventType != "intrusion" {
		t.Errorf("center inside: event type = %s, want intrusion", events[0].EventType)
	}
	if events[0].ROI == nil || events[0].ROI.ID != "r1" {
		t.Errorf("center inside: ROI ID mismatch")
	}
	// area_ratio should NOT be in attributes (threshold = 0)
	if _, ok := events[0].Attributes["area_ratio"]; ok {
		t.Error("center inside: area_ratio should not be set when threshold = 0")
	}
}

func TestSimRuleEngine_CenterPointCheck_Outside(t *testing.T) {
	roiMgr := NewROIManagerForSim()
	roiMgr.regions["r1"] = newTestROI("r1", "zone", "intrusion", []image.Point{
		normalizedPoint(0.2, 0.2),
		normalizedPoint(0.8, 0.2),
		normalizedPoint(0.8, 0.8),
		normalizedPoint(0.2, 0.8),
	})
	engine := NewSimRuleEngine(roiMgr, 5, 0)

	// Detection outside ROI (top-left corner)
	fw, fh := 1000, 1000
	det := newDetection(0, 0, 0, 50, 50, 1)
	dets := []*types.Detection{det}

	_, events := engine.Process(dets, fw, fh, &core.RuleContext{})
	if len(events) != 0 {
		t.Errorf("center outside: got %d events, want 0", len(events))
	}
}

func TestSimRuleEngine_CenterPointCheck_NoTrackID(t *testing.T) {
	roiMgr := NewROIManagerForSim()
	roiMgr.regions["r1"] = newTestROI("r1", "zone", "intrusion", []image.Point{
		normalizedPoint(0.2, 0.2),
		normalizedPoint(0.8, 0.2),
		normalizedPoint(0.8, 0.8),
		normalizedPoint(0.2, 0.8),
	})
	engine := NewSimRuleEngine(roiMgr, 5, 0)

	// Detection inside ROI but trackID = 0 → should be skipped
	fw, fh := 1000, 1000
	det := newDetection(0, 450, 450, 550, 550, 0) // trackID = 0
	dets := []*types.Detection{det}

	_, events := engine.Process(dets, fw, fh, &core.RuleContext{})
	if len(events) != 0 {
		t.Errorf("no track ID: got %d events, want 0", len(events))
	}
}

func TestSimRuleEngine_CenterPointCheck_LoiteringDuration(t *testing.T) {
	roiMgr := NewROIManagerForSim()
	roiMgr.regions["r1"] = newTestROI("r1", "zone", "loitering", []image.Point{
		normalizedPoint(0, 0),
		normalizedPoint(1, 0),
		normalizedPoint(1, 1),
		normalizedPoint(0, 1),
	})
	engine := NewSimRuleEngine(roiMgr, 10, 0) // loiteringDuration = 10s, center-point

	fw, fh := 1000, 1000
	det := newDetection(0, 100, 100, 200, 200, 1)
	dets := []*types.Detection{det}

	_, events := engine.Process(dets, fw, fh, &core.RuleContext{})
	if len(events) != 1 {
		t.Fatalf("loitering: got %d events, want 1", len(events))
	}
	if events[0].EventType != "loitering" {
		t.Errorf("loitering: event type = %s, want loitering", events[0].EventType)
	}
	// Should have duration attribute (not area_ratio)
	if events[0].Attributes == nil {
		t.Fatal("loitering: attributes should not be nil")
	}
	dur, ok := events[0].Attributes["duration"]
	if !ok {
		t.Fatal("loitering: duration attribute missing")
	}
	if dur != float64(10) {
		t.Errorf("loitering: duration = %v, want 10", dur)
	}
}

// ─── SimRuleEngine with Area Ratio Threshold ──────────────────────────────

func TestSimRuleEngine_AreaRatio_ThresholdExceeded(t *testing.T) {
	// areaRatioThreshold = 0.5 → detection must cover ≥ 50% of its area within ROI
	roiMgr := NewROIManagerForSim()
	// ROI covers left half of frame
	roiMgr.regions["r1"] = newTestROI("r1", "left", "intrusion", []image.Point{
		normalizedPoint(0, 0),
		normalizedPoint(0.5, 0),
		normalizedPoint(0.5, 1),
		normalizedPoint(0, 1),
	})
	engine := NewSimRuleEngine(roiMgr, 5, 0.5)

	// Detection fully inside left half → ratio = 1.0 ≥ 0.5
	fw, fh := 1000, 1000
	det := newDetection(0, 0, 0, 200, 200, 1)
	dets := []*types.Detection{det}

	_, events := engine.Process(dets, fw, fh, &core.RuleContext{})
	if len(events) != 1 {
		t.Fatalf("threshold exceeded: got %d events, want 1", len(events))
	}
	// Should have area_ratio attribute
	if events[0].Attributes == nil {
		t.Fatal("threshold exceeded: attributes should not be nil")
	}
	ar, ok := events[0].Attributes["area_ratio"]
	if !ok {
		t.Fatal("threshold exceeded: area_ratio attribute missing")
	}
	// area_ratio should be 100 (100%) since box is fully inside left half
	arVal, ok := ar.(float64)
	if !ok {
		t.Fatalf("area_ratio type = %T, want float64", ar)
	}
	if math.Abs(arVal-100) > 1 {
		t.Errorf("area_ratio = %f, want 100", arVal)
	}
}

func TestSimRuleEngine_AreaRatio_ThresholdNotMet(t *testing.T) {
	roiMgr := NewROIManagerForSim()
	// ROI covers left quarter of frame
	roiMgr.regions["r1"] = newTestROI("r1", "left", "intrusion", []image.Point{
		normalizedPoint(0, 0),
		normalizedPoint(0.25, 0),
		normalizedPoint(0.25, 1),
		normalizedPoint(0, 1),
	})
	engine := NewSimRuleEngine(roiMgr, 5, 0.8) // need 80% overlap

	// Detection spans left half (0~500) → only ~50% inside ROI
	fw, fh := 1000, 1000
	det := newDetection(0, 0, 0, 500, 100, 1)
	dets := []*types.Detection{det}

	_, events := engine.Process(dets, fw, fh, &core.RuleContext{})
	if len(events) != 0 {
		t.Errorf("threshold not met: got %d events, want 0", len(events))
	}
}

func TestSimRuleEngine_AreaRatio_MultipleROIs(t *testing.T) {
	roiMgr := NewROIManagerForSim()
	// Two ROIs: left half and right half
	roiMgr.regions["left"] = newTestROI("left", "Left", "intrusion", []image.Point{
		normalizedPoint(0, 0), normalizedPoint(0.5, 0),
		normalizedPoint(0.5, 1), normalizedPoint(0, 1),
	})
	roiMgr.regions["right"] = newTestROI("right", "Right", "zone", []image.Point{
		normalizedPoint(0.5, 0), normalizedPoint(1, 0),
		normalizedPoint(1, 1), normalizedPoint(0.5, 1),
	})
	engine := NewSimRuleEngine(roiMgr, 5, 0.3)

	fw, fh := 1000, 1000
	// Detection spans both halves (x: 200~800) → each ROI gets partial overlap
	det := newDetection(0, 200, 0, 800, 100, 1)
	dets := []*types.Detection{det}

	_, events := engine.Process(dets, fw, fh, &core.RuleContext{})
	// Box: width=600, height=100, area=60000
	// Left ROI overlap: x:200~500, width=300 → area=30000, ratio=0.5 ≥ 0.3 ✓
	// Right ROI overlap: x:500~800, width=300 → area=30000, ratio=0.5 ≥ 0.3 ✓
	if len(events) != 2 {
		t.Fatalf("multiple ROIs: got %d events, want 2", len(events))
	}
}

func TestSimRuleEngine_AreaRatio_DisabledBoxOnly(t *testing.T) {
	// areaRatioThreshold = 0 → should fall through to center-point check
	roiMgr := NewROIManagerForSim()
	roiMgr.regions["r1"] = newTestROI("r1", "zone", "intrusion", []image.Point{
		normalizedPoint(0, 0), normalizedPoint(0.5, 0),
		normalizedPoint(0.5, 1), normalizedPoint(0, 1),
	})
	engine := NewSimRuleEngine(roiMgr, 5, 0) // disabled

	fw, fh := 1000, 1000
	// Detection center (450, 50) → inside left half (0~500) ✓
	det := newDetection(0, 400, 0, 500, 100, 1)
	dets := []*types.Detection{det}

	_, events := engine.Process(dets, fw, fh, &core.RuleContext{})
	if len(events) != 1 {
		t.Errorf("disabled area ratio: got %d events, want 1 (center-point check)", len(events))
	}
	// area_ratio should NOT be in attributes
	for _, ev := range events {
		if _, ok := ev.Attributes["area_ratio"]; ok {
			t.Error("disabled area ratio: area_ratio should not be set")
		}
	}
}

func TestSimRuleEngine_DisabledROI(t *testing.T) {
	roiMgr := NewROIManagerForSim()
	roiMgr.regions["r1"] = &types.ROI{
		ID:      "r1",
		Name:    "disabled",
		Type:    "intrusion",
		Polygon: []image.Point{normalizedPoint(0, 0), normalizedPoint(1, 0), normalizedPoint(1, 1), normalizedPoint(0, 1)},
		Enabled: false, // disabled ROI
	}
	engine := NewSimRuleEngine(roiMgr, 5, 0)

	fw, fh := 1000, 1000
	det := newDetection(0, 100, 100, 200, 200, 1)
	dets := []*types.Detection{det}

	_, events := engine.Process(dets, fw, fh, &core.RuleContext{})
	if len(events) != 0 {
		t.Errorf("disabled ROI: got %d events, want 0", len(events))
	}
}

func TestSimRuleEngine_NoPolygonROI(t *testing.T) {
	roiMgr := NewROIManagerForSim()
	roiMgr.regions["r1"] = &types.ROI{
		ID:      "r1",
		Name:    "nopoly",
		Type:    "intrusion",
		Polygon: nil, // no polygon
		Enabled: true,
	}
	engine := NewSimRuleEngine(roiMgr, 5, 0)

	fw, fh := 1000, 1000
	det := newDetection(0, 100, 100, 200, 200, 1)
	dets := []*types.Detection{det}

	_, events := engine.Process(dets, fw, fh, &core.RuleContext{})
	if len(events) != 0 {
		t.Errorf("no polygon ROI: got %d events, want 0", len(events))
	}
}

func TestSimRuleEngine_MultipleDetections_SameROI(t *testing.T) {
	roiMgr := NewROIManagerForSim()
	roiMgr.regions["r1"] = newTestROI("r1", "zone", "intrusion", []image.Point{
		normalizedPoint(0, 0), normalizedPoint(1, 0),
		normalizedPoint(1, 1), normalizedPoint(0, 1),
	})
	engine := NewSimRuleEngine(roiMgr, 5, 0.5)

	fw, fh := 1000, 1000
	dets := []*types.Detection{
		newDetection(0, 0, 0, 100, 100, 1),     // inside
		newDetection(0, 200, 200, 300, 300, 2), // inside
		newDetection(0, 900, 900, 950, 950, 0), // trackID=0 → skipped
	}
	_, events := engine.Process(dets, fw, fh, &core.RuleContext{})
	if len(events) != 2 {
		t.Errorf("multiple detections: got %d events, want 2", len(events))
	}
	if events[0].TrackID != 1 {
		t.Errorf("first event trackID = %d, want 1", events[0].TrackID)
	}
	if events[1].TrackID != 2 {
		t.Errorf("second event trackID = %d, want 2", events[1].TrackID)
	}
}

// ─── ROIManagerForSim ────────────────────────────────────────────────────

func TestROIManagerForSim_AddFromMap(t *testing.T) {
	mgr := NewROIManagerForSim()
	mgr.AddFromMap(map[string]any{
		"id":   "r1",
		"name": "Test Zone",
		"rule": "intrusion",
		"points": []any{
			[]any{float64(0.1), float64(0.1)},
			[]any{float64(0.5), float64(0.1)},
			[]any{float64(0.5), float64(0.5)},
			[]any{float64(0.1), float64(0.5)},
		},
	})
	if !mgr.HasRegions() {
		t.Fatal("HasRegions should be true after AddFromMap")
	}
	roi := mgr.GetRegion("r1")
	if roi == nil {
		t.Fatal("GetRegion should return non-nil")
	}
	if roi.Name != "Test Zone" {
		t.Errorf("name = %s, want Test Zone", roi.Name)
	}
	if roi.Type != "intrusion" {
		t.Errorf("type = %s, want intrusion", roi.Type)
	}
	if len(roi.Polygon) != 4 {
		t.Errorf("polygon points = %d, want 4", len(roi.Polygon))
	}
	// First point: (0.1*10000, 0.1*10000) = (1000, 1000)
	if roi.Polygon[0].X != 1000 || roi.Polygon[0].Y != 1000 {
		t.Errorf("first point = (%d,%d), want (1000,1000)", roi.Polygon[0].X, roi.Polygon[0].Y)
	}
}

func TestROIManagerForSim_AddFromMap_NoID(t *testing.T) {
	mgr := NewROIManagerForSim()
	mgr.AddFromMap(map[string]any{
		"name": "No ID",
		"rule": "intrusion",
	})
	if mgr.HasRegions() {
		t.Error("HasRegions should be false when no ID provided")
	}
}

func TestROIManagerForSim_AddFromMap_FewerThan3Points(t *testing.T) {
	mgr := NewROIManagerForSim()
	mgr.AddFromMap(map[string]any{
		"id":   "r1",
		"name": "Bad polygon",
		"rule": "intrusion",
		"points": []any{
			[]any{float64(0.1), float64(0.1)},
			[]any{float64(0.5), float64(0.5)},
		},
	})
	roi := mgr.GetRegion("r1")
	if roi == nil {
		t.Fatal("GetRegion should return non-nil")
	}
	if len(roi.Polygon) != 0 {
		t.Errorf("polygon should be empty for <3 points, got %d", len(roi.Polygon))
	}
}

func TestROIManagerForSim_AddFromMap_InvalidPoints(t *testing.T) {
	mgr := NewROIManagerForSim()
	mgr.AddFromMap(map[string]any{
		"id":     "r1",
		"name":   "Invalid",
		"rule":   "intrusion",
		"points": "not an array",
	})
	roi := mgr.GetRegion("r1")
	if roi == nil {
		t.Fatal("GetRegion should return non-nil")
	}
	if len(roi.Polygon) != 0 {
		t.Errorf("polygon should be empty for invalid points, got %d", len(roi.Polygon))
	}
}

// ─── toFloat64 ────────────────────────────────────────────────────────────

func TestToFloat64(t *testing.T) {
	tests := []struct {
		input any
		want  float64
		ok    bool
	}{
		{float64(3.14), 3.14, true},
		{float32(2.5), 2.5, true},
		{int(42), 42, true},
		{"not a number", 0, false},
		{nil, 0, false},
	}
	for _, tt := range tests {
		got, ok := toFloat64(tt.input)
		if ok != tt.ok {
			t.Errorf("toFloat64(%v): ok = %v, want %v", tt.input, ok, tt.ok)
		}
		if ok && got != tt.want {
			t.Errorf("toFloat64(%v): got %f, want %f", tt.input, got, tt.want)
		}
	}
}

// ─── ResolveProfile ──────────────────────────────────────────────────────

func TestResolveProfile_BasicStages(t *testing.T) {
	stages := []ProfilePipelineStage{
		{Name: "filter", Enabled: true, Params: map[string]any{"min_conf": 0.3}},
		{Name: "tracker", Enabled: true},
		{Name: "rule_engine", Enabled: false},
	}
	cfg, err := ResolveProfile("test", "default", stages, nil)
	if err != nil {
		t.Fatalf("ResolveProfile: %v", err)
	}
	if cfg.ModelKey != "default" {
		t.Errorf("model_key = %q, want %q", cfg.ModelKey, "default")
	}
	if len(cfg.Stages) != 3 {
		t.Fatalf("stages count = %d, want 3", len(cfg.Stages))
	}
	if cfg.Stages[0].Name != "filter" || !cfg.Stages[0].Enabled {
		t.Errorf("stage[0] = %+v", cfg.Stages[0])
	}
	if cfg.Stages[2].Enabled {
		t.Errorf("stage[2] should be disabled")
	}
	if cfg.Stages[0].Params["min_conf"] != 0.3 {
		t.Errorf("stage[0].params.min_conf = %v", cfg.Stages[0].Params["min_conf"])
	}
}

func TestResolveProfile_StageModelKeyPassthrough(t *testing.T) {
	stages := []ProfilePipelineStage{
		{Name: "inferencer", Enabled: true, ModelKey: "pose"},
		{Name: "filter", Enabled: true},
	}
	cfg, err := ResolveProfile("test", "default", stages, nil)
	if err != nil {
		t.Fatalf("ResolveProfile: %v", err)
	}
	if cfg.Stages[0].Params["model_key"] != "pose" {
		t.Errorf("stage model_key not passthrough: params = %v", cfg.Stages[0].Params)
	}
	if _, ok := cfg.Stages[1].Params["model_key"]; ok {
		t.Errorf("stage[1] should not have model_key in params")
	}
}

func TestResolveProfile_OverrideModelKey(t *testing.T) {
	stages := []ProfilePipelineStage{
		{Name: "filter", Enabled: true},
	}
	override := &PipelineOverride{ModelKey: "vehicle"}
	cfg, err := ResolveProfile("test", "default", stages, override)
	if err != nil {
		t.Fatalf("ResolveProfile: %v", err)
	}
	if cfg.ModelKey != "vehicle" {
		t.Errorf("model_key = %q, want %q (override)", cfg.ModelKey, "vehicle")
	}
}

func TestResolveProfile_OverrideStages(t *testing.T) {
	stages := []ProfilePipelineStage{
		{Name: "filter", Enabled: true, Params: map[string]any{"min_conf": 0.3}},
		{Name: "tracker", Enabled: true},
	}
	override := &PipelineOverride{
		Stages: []PipelineStageConfig{
			{Name: "filter", Enabled: false, Params: map[string]any{"min_conf": 0.5}},
		},
	}
	cfg, err := ResolveProfile("test", "default", stages, override)
	if err != nil {
		t.Fatalf("ResolveProfile: %v", err)
	}
	if cfg.Stages[0].Enabled {
		t.Errorf("stage[0] should be disabled by override")
	}
	if cfg.Stages[0].Params["min_conf"] != 0.5 {
		t.Errorf("stage[0].params.min_conf = %v, want 0.5 (override)", cfg.Stages[0].Params["min_conf"])
	}
	// tracker unaffected
	if !cfg.Stages[1].Enabled {
		t.Errorf("stage[1] should still be enabled")
	}
}

func TestResolveProfile_EmptyStages(t *testing.T) {
	_, err := ResolveProfile("test", "default", nil, nil)
	if err == nil {
		t.Error("expected error for empty stages")
	}
}

func TestResolveProfile_NoOverride(t *testing.T) {
	stages := []ProfilePipelineStage{
		{Name: "filter", Enabled: true, Params: map[string]any{"min_conf": 0.3}},
	}
	cfg, err := ResolveProfile("test", "default", stages, nil)
	if err != nil {
		t.Fatalf("ResolveProfile: %v", err)
	}
	if cfg.ModelKey != "default" {
		t.Errorf("model_key = %q", cfg.ModelKey)
	}
	if len(cfg.Stages) != 1 {
		t.Errorf("stages count = %d", len(cfg.Stages))
	}
}
