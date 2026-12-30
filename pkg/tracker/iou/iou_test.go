package iou

import (
	"testing"

	"github.com/DavidSche/raven-go/pkg/tracker"
)

func TestStandardIoU_EmptyBoxes(t *testing.T) {
	s := NewStandardIoU()

	// Empty boxes1
	dist := s.Compute(nil, []tracker.BoundingBox{{}})
	if dist != nil {
		t.Error("Compute(nil, ...) should return nil")
	}

	// Empty boxes2
	dist = s.Compute([]tracker.BoundingBox{{}}, nil)
	if dist != nil {
		t.Error("Compute(..., nil) should return nil")
	}

	// Both empty
	dist = s.Compute(nil, nil)
	if dist != nil {
		t.Error("Compute(nil, nil) should return nil")
	}
}

func TestStandardIoU_NonOverlapping(t *testing.T) {
	s := NewStandardIoU()

	// Two non-overlapping boxes (far apart)
	box1 := tracker.BoundingBox{X: 0, Y: 0, W: 10, H: 10}   // [0,0,10,10]
	box2 := tracker.BoundingBox{X: 20, Y: 20, W: 10, H: 10} // [20,20,30,30]

	dist := s.Compute([]tracker.BoundingBox{box1}, []tracker.BoundingBox{box2})

	if len(dist) != 1 || len(dist[0]) != 1 {
		t.Fatalf("expected 1x1 matrix, got %dx%d", len(dist), len(dist[0]))
	}

	// Distance = 1 - IoU, and IoU should be 0 for non-overlapping boxes
	if dist[0][0] != 1.0 {
		t.Errorf("expected distance 1.0 (IoU=0), got %f", dist[0][0])
	}
}

func TestStandardIoU_PerfectOverlap(t *testing.T) {
	s := NewStandardIoU()

	box := tracker.BoundingBox{X: 0, Y: 0, W: 10, H: 10}

	dist := s.Compute([]tracker.BoundingBox{box}, []tracker.BoundingBox{box})

	if len(dist) != 1 || len(dist[0]) != 1 {
		t.Fatalf("expected 1x1 matrix, got %dx%d", len(dist), len(dist[0]))
	}

	// Distance = 1 - IoU, and IoU should be 1 for perfectly overlapping boxes
	if dist[0][0] != 0.0 {
		t.Errorf("expected distance 0.0 (IoU=1), got %f", dist[0][0])
	}
}

func TestStandardIoU_PartialOverlap(t *testing.T) {
	s := NewStandardIoU()

	// Two boxes overlapping by half
	// Box A: [0,0,10,10], Box B: [5,5,15,15]
	// Intersection: [5,5,10,10] = 5*5 = 25
	// Area A: 10*10 = 100, Area B: 10*10 = 100
	// Union: 100 + 100 - 25 = 175
	// IoU: 25/175 = 0.142857...
	boxA := tracker.BoundingBox{X: 0, Y: 0, W: 10, H: 10}
	boxB := tracker.BoundingBox{X: 5, Y: 5, W: 10, H: 10}

	dist := s.Compute([]tracker.BoundingBox{boxA}, []tracker.BoundingBox{boxB})

	expectedDist := float32(1.0 - 25.0/175.0) // ≈ 0.85714
	if abs(dist[0][0]-expectedDist) > 1e-6 {
		t.Errorf("expected distance ≈ %f, got %f", expectedDist, dist[0][0])
	}
}

func TestStandardIoU_Asymmetric(t *testing.T) {
	s := NewStandardIoU()

	// Two boxes of different sizes with partial overlap
	boxA := tracker.BoundingBox{X: 0, Y: 0, W: 10, H: 10} // 100 area, [0,0,10,10]
	boxB := tracker.BoundingBox{X: 2, Y: 2, W: 4, H: 4}   // 16 area, [2,2,6,6], fully inside A
	// Intersection: 16 (the entire smaller box)
	// Union: 100
	// IoU: 16/100 = 0.16

	dist := s.Compute([]tracker.BoundingBox{boxA}, []tracker.BoundingBox{boxB})

	expectedDist := float32(1.0 - 16.0/100.0) // 0.84
	if abs(dist[0][0]-expectedDist) > 1e-6 {
		t.Errorf("expected distance %f, got %f", expectedDist, dist[0][0])
	}
}

func TestStandardIoU_MultipleBoxes(t *testing.T) {
	s := NewStandardIoU()

	boxes1 := []tracker.BoundingBox{
		{X: 0, Y: 0, W: 10, H: 10},   // box 0: [0,0,10,10]
		{X: 20, Y: 20, W: 10, H: 10}, // box 1: [20,20,30,30] (far from box0)
	}
	boxes2 := []tracker.BoundingBox{
		{X: 5, Y: 5, W: 10, H: 10},   // box A: [5,5,15,15] (overlaps box0)
		{X: 25, Y: 25, W: 10, H: 10}, // box B: [25,25,35,35] (overlaps box1)
	}

	dist := s.Compute(boxes1, boxes2)

	if len(dist) != 2 || len(dist[0]) != 2 {
		t.Fatalf("expected 2x2 matrix, got %dx%d", len(dist), len(dist[0]))
	}

	// box0 vs boxA: intersection = [5,5,10,10] = 25, area0=100, areaA=100, union=175, IoU=25/175
	expected00 := float32(1.0 - 25.0/175.0)
	if abs(dist[0][0]-expected00) > 1e-6 {
		t.Errorf("dist[0][0] expected %f, got %f", expected00, dist[0][0])
	}

	// box0 vs boxB: non-overlapping → IoU=0 → distance=1
	if abs(dist[0][1]-1.0) > 1e-6 {
		t.Errorf("dist[0][1] expected 1.0, got %f", dist[0][1])
	}

	// box1 vs boxA: non-overlapping → distance=1
	if abs(dist[1][0]-1.0) > 1e-6 {
		t.Errorf("dist[1][0] expected 1.0, got %f", dist[1][0])
	}

	// box1 vs boxB: intersection = [25,25,30,30] = 25, area1=100, areaB=100, union=175, IoU=25/175
	expected11 := float32(1.0 - 25.0/175.0)
	if abs(dist[1][1]-expected11) > 1e-6 {
		t.Errorf("dist[1][1] expected %f, got %f", expected11, dist[1][1])
	}
}

func TestComputeIoU_ZeroArea(t *testing.T) {
	// Zero-area box (line)
	a := tracker.BoundingBox{X: 0, Y: 0, W: 0, H: 10} // zero width
	b := tracker.BoundingBox{X: 0, Y: 0, W: 10, H: 10}

	s := NewStandardIoU()
	dist := s.Compute([]tracker.BoundingBox{a}, []tracker.BoundingBox{b})
	// Area a = 0, area b = 100, union = 100, IoU = 0 → distance = 1
	if dist[0][0] != 1.0 {
		t.Errorf("expected distance 1.0 for zero-area box, got %f", dist[0][0])
	}
}

func abs(x float32) float32 {
	if x < 0 {
		return -x
	}
	return x
}
