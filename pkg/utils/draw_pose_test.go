package utils

import (
	"image"
	"testing"

	"github.com/DavidSche/raven-go/pkg/types"
)

// TestCountDrawableKeyPoints_AllValid verifies counting with all points valid.
func TestCountDrawableKeyPoints_AllValid(t *testing.T) {
	bounds := image.Rect(0, 0, 100, 100)
	kps := []types.KeyPoint{
		{X: 50, Y: 50, Score: 0.9},
		{X: 60, Y: 60, Score: 0.8},
	}

	drawable, _, _ := CountDrawableKeyPoints(kps, 0.5, bounds)
	if drawable != 2 {
		t.Errorf("expected drawable=2, got %d", drawable)
	}
}

// TestCountDrawableKeyPoints_LowScore filters low-confidence points.
func TestCountDrawableKeyPoints_LowScore(t *testing.T) {
	bounds := image.Rect(0, 0, 100, 100)
	kps := []types.KeyPoint{
		{X: 50, Y: 50, Score: 0.9},
		{X: 60, Y: 60, Score: 0.3}, // below threshold
	}

	drawable, lowScore, _ := CountDrawableKeyPoints(kps, 0.5, bounds)
	if drawable != 1 {
		t.Errorf("expected drawable=1, got %d", drawable)
	}
	if lowScore != 1 {
		t.Errorf("expected lowScore=1, got %d", lowScore)
	}
}

// TestCountDrawableKeyPoints_OutOfBounds filters out-of-bounds points.
func TestCountDrawableKeyPoints_OutOfBounds(t *testing.T) {
	bounds := image.Rect(0, 0, 50, 50)
	kps := []types.KeyPoint{
		{X: 25, Y: 25, Score: 0.9},
		{X: 100, Y: 100, Score: 0.9}, // out of bounds
	}

	drawable, _, outOfBounds := CountDrawableKeyPoints(kps, 0.5, bounds)
	if drawable != 1 {
		t.Errorf("expected drawable=1, got %d", drawable)
	}
	if outOfBounds != 1 {
		t.Errorf("expected outOfBounds=1, got %d", outOfBounds)
	}
}

// TestCountDrawableKeyPoints_Empty returns zero for empty slice.
func TestCountDrawableKeyPoints_Empty(t *testing.T) {
	bounds := image.Rect(0, 0, 100, 100)
	drawable, lowScore, outOfBounds := CountDrawableKeyPoints(nil, 0.5, bounds)
	if drawable != 0 || lowScore != 0 || outOfBounds != 0 {
		t.Errorf("expected all zero, got %d,%d,%d", drawable, lowScore, outOfBounds)
	}
}

// TestDrawKeyPoints draws keypoints and verifies pixels.
func TestDrawKeyPoints(t *testing.T) {
	img := newTestImage(100, 100)
	kps := []types.KeyPoint{
		{X: 50, Y: 50, Score: 0.9},
		{X: 20, Y: 30, Score: 0.8},
	}

	count := DrawKeyPoints(img, kps, 3, 0.5)
	if count != 2 {
		t.Errorf("expected drawn=2, got %d", count)
	}

	// Center of first keypoint (50,50) should be colored (keyPointColors[0] = red)
	p := pixelAt(img, 50, 50)
	if p.R != 255 || p.G != 0 || p.B != 0 {
		t.Errorf("expected red at (50,50), got %+v", p)
	}

	// Second keypoint at index 1 should have keyPointColors[0] too (idx < 5)
	p = pixelAt(img, 20, 30)
	if p.R != 255 || p.G != 0 || p.B != 0 {
		t.Errorf("expected red at (20,30), got %+v", p)
	}
}

// TestDrawKeyPoints_LowScore skips low-confidence keypoints.
func TestDrawKeyPoints_LowScore(t *testing.T) {
	img := newTestImage(50, 50)
	kps := []types.KeyPoint{
		{X: 25, Y: 25, Score: 0.9},
		{X: 30, Y: 30, Score: 0.1}, // below threshold
	}

	count := DrawKeyPoints(img, kps, 2, 0.5)
	if count != 1 {
		t.Errorf("expected drawn=1 (one below threshold), got %d", count)
	}

	// Low-score point should not be drawn
	p := pixelAt(img, 30, 30)
	if p.R != 0 || p.G != 0 {
		t.Errorf("expected black at (30,30) (low score), got %+v", p)
	}
}

// TestDrawKeyPoints_Empty returns 0.
func TestDrawKeyPoints_Empty(t *testing.T) {
	img := newTestImage(20, 20)
	count := DrawKeyPoints(img, nil, 2, 0.5)
	if count != 0 {
		t.Errorf("expected 0 for empty input, got %d", count)
	}
}

// TestDrawKeyPoints_Radius ensures pixel spread.
func TestDrawKeyPoints_Radius(t *testing.T) {
	img := newTestImage(30, 30)
	kps := []types.KeyPoint{
		{X: 15, Y: 15, Score: 0.9},
	}
	radius := 2

	count := DrawKeyPoints(img, kps, radius, 0.5)
	if count != 1 {
		t.Errorf("expected drawn=1, got %d", count)
	}

	// Edge of radius (15+2=17, 15) should be drawn
	if p := pixelAt(img, 17, 15); p.R != 255 {
		t.Errorf("expected red at (17,15) (radius edge), got %+v", p)
	}
	// Just outside radius (15+3=18, 15) should NOT be drawn
	if p := pixelAt(img, 18, 15); p.R != 0 {
		t.Errorf("expected black at (18,15) (outside radius), got %+v", p)
	}
}

// TestDrawSkeleton_17Keypoints draws skeleton with exactly 17 keypoints.
func TestDrawSkeleton_17Keypoints(t *testing.T) {
	img := newTestImage(200, 200)

	// Create all 17 COCO keypoints at various positions
	kps := make([]types.KeyPoint, 17)
	positions := []struct{ x, y int }{
		{100, 30},  // 0 nose
		{95, 25},   // 1 left eye
		{105, 25},  // 2 right eye
		{90, 25},   // 3 left ear
		{110, 25},  // 4 right ear
		{80, 60},   // 5 left shoulder
		{120, 60},  // 6 right shoulder
		{75, 80},   // 7 left elbow
		{125, 80},  // 8 right elbow
		{70, 100},  // 9 left wrist
		{130, 100}, // 10 right wrist
		{85, 110},  // 11 left hip
		{115, 110}, // 12 right hip
		{85, 140},  // 13 left knee
		{115, 140}, // 14 right knee
		{85, 170},  // 15 left ankle
		{115, 170}, // 16 right ankle
	}
	for i, pos := range positions {
		kps[i] = types.KeyPoint{X: pos.x, Y: pos.y, Score: 0.9}
	}

	count := DrawSkeleton(img, kps, 0.5)
	if count != len(cocoSkeleton) {
		t.Errorf("expected drawn=%d bones, got %d", len(cocoSkeleton), count)
	}

	// Bone 0 connects nose(0) to left eye(1): (100,30)-(95,25)
	// Midpoint should have skeleton color
	p := pixelAt(img, 97, 27)
	if p.R != 255 || p.G != 0 || p.B != 0 {
		t.Errorf("expected red (skeletonColors[0]) near (97,27), got %+v", p)
	}
}

// TestDrawSkeleton_LessThan17 does nothing.
func TestDrawSkeleton_LessThan17(t *testing.T) {
	img := newTestImage(50, 50)
	kps := []types.KeyPoint{
		{X: 10, Y: 10, Score: 0.9},
		{X: 20, Y: 20, Score: 0.9},
	}

	count := DrawSkeleton(img, kps, 0.5)
	if count != 0 {
		t.Errorf("expected 0 for <17 keypoints, got %d", count)
	}
}

// TestDrawSkeleton_LowScoreConnection skips connections with low-score endpoints.
func TestDrawSkeleton_LowScoreConnection(t *testing.T) {
	img := newTestImage(100, 100)
	kps := make([]types.KeyPoint, 17)
	for i := range kps {
		kps[i] = types.KeyPoint{X: 10 + i*3, Y: 10 + i*3, Score: 0.9}
	}
	// Set nose (index 0) to low score, which affects bone 0 (0,1) and bone 1 (0,2)
	kps[0].Score = 0.1

	count := DrawSkeleton(img, kps, 0.5)
	expected := len(cocoSkeleton) - 2 // 2 bones affected (0-1, 0-2)
	if count != expected {
		t.Errorf("expected drawn=%d (2 bones skipped), got %d", expected, count)
	}
}

// TestGetKeyPointColor verifies color mapping by index.
func TestGetKeyPointColor(t *testing.T) {
	tests := []struct {
		idx int
		r   uint8
	}{
		{0, 255},  // head → red
		{4, 255},  // head → red
		{5, 0},    // shoulder → green
		{6, 0},    // shoulder → green
		{7, 0},    // elbow → blue
		{9, 255},  // wrist → yellow
		{11, 255}, // hip → purple
		{15, 255}, // ankle → orange
	}
	for _, tt := range tests {
		c := getKeyPointColor(tt.idx)
		if c.R != tt.r {
			t.Errorf("getKeyPointColor(%d).R = %d, want %d", tt.idx, c.R, tt.r)
		}
	}
}

// TestGetSkeletonColor verifies skeleton color mapping by connection index.
func TestGetSkeletonColor(t *testing.T) {
	tests := []struct {
		conn int
		r    uint8
	}{
		{0, 255},  // head → red
		{3, 255},  // head → red
		{4, 0},    // torso → green
		{6, 0},    // left arm → blue
		{8, 255},  // right arm → yellow
		{10, 255}, // left leg → purple
		{14, 0},   // right leg → cyan
		{16, 255}, // hip → orange
	}
	for _, tt := range tests {
		c := getSkeletonColor(tt.conn)
		if c.R != tt.r {
			t.Errorf("getSkeletonColor(%d).R = %d, want %d", tt.conn, c.R, tt.r)
		}
	}
}
