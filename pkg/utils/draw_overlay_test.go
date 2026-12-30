package utils

import (
	"image"
	"image/color"
	"testing"

	"github.com/DavidSche/raven-go/pkg/types"
)

// mockDetection implements Detection interface for tests.
type mockDetection struct {
	box         image.Rectangle
	classID     int
	className   string
	score       float32
	trackID     int
	scenarioIDs []string
}

func (d *mockDetection) GetBox() image.Rectangle  { return d.box }
func (d *mockDetection) GetClassID() int          { return d.classID }
func (d *mockDetection) GetClassName() string     { return d.className }
func (d *mockDetection) GetScore() float32        { return d.score }
func (d *mockDetection) GetTrackID() int          { return d.trackID }
func (d *mockDetection) GetScenarioIDs() []string { return d.scenarioIDs }

// mockPoseDetection implements PoseDetection interface.
type mockPoseDetection struct {
	mockDetection
	kps []types.KeyPoint
}

func (d *mockPoseDetection) GetKeyPoints() []types.KeyPoint { return d.kps }

// mockMaskDetection implements MaskDetection interface.
type mockMaskDetection struct {
	mockDetection
	mask *image.Gray
}

func (d *mockMaskDetection) GetMask() *image.Gray { return d.mask }

// mockTrailDetection implements TrailDetection interface.
type mockTrailDetection struct {
	mockDetection
	trail []image.Point
}

func (d *mockTrailDetection) GetTrail() []image.Point { return d.trail }

// mockProximityDetection implements ProximityDetection interface.
type mockProximityDetection struct {
	mockDetection
	attrs map[string]any
}

func (d *mockProximityDetection) GetAttributes() map[string]any { return d.attrs }

// mockOBBDetection implements OBBDetection interface.
type mockOBBDetection struct {
	mockDetection
	corners []types.Corner
}

func (d *mockOBBDetection) GetCorners() []types.Corner { return d.corners }

// compile-time assertion: *types.Detection implements OBBDetection
var _ OBBDetection = (*types.Detection)(nil)

// TestDrawDetectionsWithConfig_NilConfig uses DefaultDrawConfig.
func TestDrawDetectionsWithConfig_NilConfig(t *testing.T) {
	img := newTestImage(100, 100)
	dets := []Detection{
		&mockDetection{box: image.Rect(10, 10, 50, 50), trackID: 1, className: "person", score: 0.95},
	}
	// Should not panic with nil config
	DrawDetectionsWithConfig(img, dets, nil)

	// Bbox should be drawn (green for tracked)
	if p := pixelAt(img, 10, 10); p.R != 0 || p.G != 255 {
		t.Errorf("expected green at (10,10) for tracked detection, got %+v", p)
	}
}

// TestDrawDetectionsWithConfig_EmptyDetections does nothing.
func TestDrawDetectionsWithConfig_EmptyDetections(t *testing.T) {
	img := newTestImage(50, 50)
	cfg := DefaultDrawConfig()

	DrawDetectionsWithConfig(img, nil, cfg)
	// Should not panic, should not draw
	if p := pixelAt(img, 25, 25); p.R != 0 || p.G != 0 {
		t.Error("expected no drawing for empty detections")
	}
}

// TestDrawDetectionsWithStyle_DashedStyle draws with dashed style.
func TestDrawDetectionsWithStyle_DashedStyle(t *testing.T) {
	img := newTestImage(100, 100)
	dets := []Detection{
		&mockDetection{box: image.Rect(10, 10, 40, 40), trackID: 1},
	}
	cfg := DefaultDrawConfig()
	style := PredictedDrawStyle()

	DrawDetectionsWithStyle(img, dets, cfg, style)

	// Should draw dashed rectangle (some pixels should have gap)
	// dashLen=6, dashGap=4, so x=10 (offset 0 in dash) yes, x=16 (offset 6 in gap) no
	// At least some pixels should be drawn
	hasDrawing := false
	for x := 10; x <= 40; x++ {
		if p := pixelAt(img, x, 10); p.R != 0 || p.G != 0 {
			hasDrawing = true
			break
		}
	}
	if !hasDrawing {
		t.Error("expected dashed rectangle to draw some pixels")
	}
}

// TestDrawDetectionsWithStyle_ColorOverride verifies color override.
func TestDrawDetectionsWithStyle_ColorOverride(t *testing.T) {
	img := newTestImage(100, 100)
	dets := []Detection{
		&mockDetection{box: image.Rect(20, 20, 60, 60)},
	}
	cfg := DefaultDrawConfig()
	red := color.RGBA{R: 255, G: 0, B: 0, A: 255}
	style := DrawStyle{ColorOverride: &red, Alpha: 1.0}

	DrawDetectionsWithStyle(img, dets, cfg, style)

	if p := pixelAt(img, 20, 20); p.R != 255 || p.G != 0 {
		t.Errorf("expected red at (20,20), got %+v", p)
	}
}

// TestDrawDetectionsWithStyle_MinBoxSize skips small detections.
func TestDrawDetectionsWithStyle_MinBoxSize(t *testing.T) {
	img := newTestImage(50, 50)
	dets := []Detection{
		&mockDetection{box: image.Rect(0, 0, 3, 3), trackID: 1}, // too small
	}
	cfg := DefaultDrawConfig() // minBoxSize=30

	DrawDetectionsWithStyle(img, dets, cfg, DrawStyle{Alpha: 1.0})

	// No drawing should occur
	if p := pixelAt(img, 1, 1); p.R != 0 || p.G != 0 {
		t.Error("expected no drawing for detection smaller than MinBoxSize")
	}
}

// TestDrawDetectionsWithStyle_Label verifies label drawing.
func TestDrawDetectionsWithStyle_Label(t *testing.T) {
	img := newTestImage(200, 100)
	dets := []Detection{
		&mockDetection{box: image.Rect(20, 20, 80, 80), trackID: 5, className: "car", score: 0.85},
	}
	cfg := DefaultDrawConfig()
	cfg.DrawLabel = true
	cfg.DrawConfidence = true

	DrawDetectionsWithStyle(img, dets, cfg, DrawStyle{Alpha: 1.0})

	// Label should be drawn above the box at y=15 (y1=20 - 5)
	hasLabel := false
	for x := 20; x < 100; x++ {
		if p := pixelAt(img, x, 15); p.R != 0 || p.G != 0 {
			hasLabel = true
			break
		}
	}
	if !hasLabel {
		t.Error("expected label text above the detection box")
	}
}

// TestDrawDetectionsWithStyle_LabelBelowBox when label would be above top edge.
func TestDrawDetectionsWithStyle_LabelBelowBox(t *testing.T) {
	img := newTestImage(100, 100)
	// Box too close to top edge
	dets := []Detection{
		&mockDetection{box: image.Rect(10, 2, 50, 40), trackID: 1},
	}
	cfg := DefaultDrawConfig()

	DrawDetectionsWithStyle(img, dets, cfg, DrawStyle{Alpha: 1.0})

	// Should not panic - label would be at y=2-5=-3 < 15, so moves to y=40+15=55
	// Face7x13 renders text 13px above the baseline, so visible pixels at y=42..55
	hasLabel := false
	for x := 10; x < 60; x++ {
		for y := 42; y <= 55; y++ {
			if p := pixelAt(img, x, y); p.R != 0 || p.G != 0 {
				hasLabel = true
				break
			}
		}
	}
	if !hasLabel {
		t.Error("expected label text below box for top-edge detection")
	}
}

// TestDrawDetectionsWithStyle_PoseDetection draws keypoints and skeleton.
func TestDrawDetectionsWithStyle_PoseDetection(t *testing.T) {
	img := newTestImage(200, 200)
	dets := []Detection{
		&mockPoseDetection{
			mockDetection: mockDetection{box: image.Rect(50, 50, 150, 150), trackID: 1},
			kps: []types.KeyPoint{
				{X: 100, Y: 80, Score: 0.9},
				{X: 90, Y: 80, Score: 0.9},
				{X: 110, Y: 80, Score: 0.9},
			},
		},
	}
	cfg := DefaultDrawConfig()
	cfg.DrawKeyPoints = true
	cfg.DrawSkeleton = true
	cfg.KeyPointThresh = 0.5

	DrawDetectionsWithStyle(img, dets, cfg, DrawStyle{Alpha: 1.0})

	// Keypoints should be drawn (only 3 kps, but DrawKeyPoints still draws them)
	// Note: DrawSkeleton requires 17 kps so it won't draw with just 3
	if p := pixelAt(img, 100, 80); p.R != 255 {
		t.Errorf("expected red keypoint at (100,80), got %+v", p)
	}
}

// TestDrawDetectionsWithStyle_ProximityDetection color from proximity.
func TestDrawDetectionsWithStyle_ProximityDetection(t *testing.T) {
	img := newTestImage(100, 100)
	dets := []Detection{
		&mockProximityDetection{
			mockDetection: mockDetection{box: image.Rect(10, 10, 40, 40)},
			attrs: map[string]any{
				"proximity_pct": 85,
			},
		},
	}
	cfg := DefaultDrawConfig()
	cfg.DrawProximity = true
	cfg.ProximitySafeRatio = 0.15
	cfg.ProximityDangerRatio = 0.70

	DrawDetectionsWithStyle(img, dets, cfg, DrawStyle{Alpha: 1.0})

	// 85% is above danger ratio (0.70), should be red
	if p := pixelAt(img, 10, 10); p.R != 255 || p.G != 0 {
		t.Errorf("expected red (danger proximity) at (10,10), got %+v", p)
	}
}

// TestDrawDetectionsWithStyle_ProximityDetectionSafe uses safe (green) color.
func TestDrawDetectionsWithStyle_ProximityDetectionSafe(t *testing.T) {
	img := newTestImage(100, 100)
	dets := []Detection{
		&mockProximityDetection{
			mockDetection: mockDetection{box: image.Rect(10, 10, 40, 40)},
			attrs: map[string]any{
				"proximity_pct": 10,
			},
		},
	}
	cfg := &DrawConfig{
		DrawBbox:             true,
		DrawProximity:        true,
		LineThickness:        2,
		ProximitySafeRatio:   0.15,
		ProximityDangerRatio: 0.70,
	}

	DrawDetectionsWithStyle(img, dets, cfg, DrawStyle{Alpha: 1.0})

	// 10% proximity = ratio 0.10, below safe ratio (0.15), should be green
	if p := pixelAt(img, 10, 10); p.R != 0 || p.G != 255 {
		t.Errorf("expected green (safe proximity) at (10,10), got %+v", p)
	}
}

// TestDrawDetectionsWithStyle_ProximityColorByName uses proximity_color attribute.
func TestDrawDetectionsWithStyle_ProximityColorByName(t *testing.T) {
	img := newTestImage(100, 100)
	dets := []Detection{
		&mockProximityDetection{
			mockDetection: mockDetection{box: image.Rect(10, 10, 40, 40)},
			attrs: map[string]any{
				"proximity_color": "orange",
			},
		},
	}
	cfg := DefaultDrawConfig()
	cfg.DrawProximity = true

	DrawDetectionsWithStyle(img, dets, cfg, DrawStyle{Alpha: 1.0})

	// Should be orange
	p := pixelAt(img, 10, 10)
	if p.R != 255 || p.G != 165 {
		t.Errorf("expected orange at (10,10), got %+v", p)
	}
}

// --- OBB 旋转框（Corners）绘制测试 ---

// diamondCorners 返回一个 45° 菱形四顶点（像素坐标，中心 (50,50)）
func diamondCorners() []types.Corner {
	return []types.Corner{
		{X: 50, Y: 20}, // 上
		{X: 80, Y: 50}, // 右
		{X: 50, Y: 80}, // 下
		{X: 20, Y: 50}, // 左
	}
}

// TestDrawDetectionsWithStyle_OBBRotatedQuad 验证四顶点齐备时绘制旋转四边形（而非水平框）。
func TestDrawDetectionsWithStyle_OBBRotatedQuad(t *testing.T) {
	img := newTestImage(100, 100)
	dets := []Detection{
		&mockOBBDetection{
			mockDetection: mockDetection{box: image.Rect(20, 20, 80, 80), trackID: 1},
			corners:       diamondCorners(),
		},
	}
	cfg := DefaultDrawConfig()
	cfg.DrawLabel = false
	cfg.LineThickness = 1

	DrawDetectionsWithStyle(img, dets, cfg, DrawStyle{Alpha: 1.0})

	// 旋转四边形边上的中点应被着色（菱形右上边 (50,20)->(80,50) 的中点 (65,35)）
	if p := pixelAt(img, 65, 35); p.G != 255 {
		t.Errorf("expected rotated edge pixel colored at (65,35), got %+v", p)
	}
	// 菱形顶点应被着色
	if p := pixelAt(img, 50, 20); p.G != 255 {
		t.Errorf("expected diamond vertex colored at (50,20), got %+v", p)
	}
	// 水平框的四角（如 (20,20)）不在菱形边上，不应被着色 → 证明画的是旋转框而非水平框
	for _, pt := range []image.Point{{20, 20}, {80, 20}, {80, 80}, {20, 80}} {
		if p := pixelAt(img, pt.X, pt.Y); p.G != 0 || p.R != 0 || p.B != 0 {
			t.Errorf("expected axis-aligned box corner (%d,%d) NOT colored (rotated quad), got %+v", pt.X, pt.Y, p)
		}
	}
}

// TestDrawDetectionsWithStyle_OBBFallbackHorizontal 验证四顶点不足时回退水平框。
func TestDrawDetectionsWithStyle_OBBFallbackHorizontal(t *testing.T) {
	img := newTestImage(100, 100)
	dets := []Detection{
		&mockOBBDetection{
			mockDetection: mockDetection{box: image.Rect(20, 20, 80, 80), trackID: 1},
			corners:       []types.Corner{{X: 50, Y: 20}, {X: 80, Y: 50}}, // 不足 4 顶点
		},
	}
	cfg := DefaultDrawConfig()
	cfg.DrawLabel = false
	cfg.LineThickness = 1

	DrawDetectionsWithStyle(img, dets, cfg, DrawStyle{Alpha: 1.0})

	// 回退水平框：水平框四角应被着色
	if p := pixelAt(img, 20, 20); p.G != 255 {
		t.Errorf("expected horizontal box corner colored (fallback) at (20,20), got %+v", p)
	}
}

// TestDrawDetectionsWithStyle_OBBDashed 验证预测框虚线样式同样支持旋转四边形。
func TestDrawDetectionsWithStyle_OBBDashed(t *testing.T) {
	img := newTestImage(100, 100)
	dets := []Detection{
		&mockOBBDetection{
			mockDetection: mockDetection{box: image.Rect(20, 20, 80, 80), trackID: 1},
			corners:       diamondCorners(),
		},
	}
	cfg := DefaultDrawConfig()
	cfg.DrawLabel = false
	cfg.LineThickness = 1

	DrawDetectionsWithStyle(img, dets, cfg, PredictedDrawStyle())

	// 虚线样式下菱形顶点应仍被着色（dashLen=6 时偏移 0 落在笔段内）；
	// PredictedDrawStyle Alpha=0.55 会混合到灰底，G 非 0 即视为着色
	if p := pixelAt(img, 50, 20); p.G == 0 {
		t.Errorf("expected dashed rotated quad vertex colored at (50,20), got %+v", p)
	}
}

// TestDrawBoundingBoxes_OBBRotatedQuad 验证 DrawBoundingBoxes 同样绘制旋转四边形。
func TestDrawBoundingBoxes_OBBRotatedQuad(t *testing.T) {
	img := newTestImage(100, 100)
	dets := []Detection{
		&mockOBBDetection{
			mockDetection: mockDetection{box: image.Rect(20, 20, 80, 80), trackID: 1},
			corners:       diamondCorners(),
		},
	}
	cfg := DefaultDrawConfig()
	cfg.LineThickness = 1

	DrawBoundingBoxes(img, dets, cfg)

	// 菱形右上边中点 (65,35) 被着色，水平框角 (20,20) 不着色
	if p := pixelAt(img, 65, 35); p.G != 255 {
		t.Errorf("expected rotated edge pixel colored at (65,35), got %+v", p)
	}
	if p := pixelAt(img, 20, 20); p.G != 0 || p.R != 0 {
		t.Errorf("expected axis-aligned box corner (20,20) NOT colored, got %+v", p)
	}
}

// TestDrawBoundingBoxes draws boxes with track IDs.
func TestDrawBoundingBoxes(t *testing.T) {
	img := newTestImage(100, 100)
	dets := []Detection{
		&mockDetection{box: image.Rect(10, 10, 50, 50), trackID: 1},
		&mockDetection{box: image.Rect(60, 60, 90, 90)}, // no track ID
	}
	cfg := DefaultDrawConfig()

	DrawBoundingBoxes(img, dets, cfg)

	// Tracked detection: green
	if p := pixelAt(img, 10, 10); p.R != 0 || p.G != 255 {
		t.Errorf("expected green at (10,10) (tracked), got %+v", p)
	}
	// Untracked detection: cyan
	if p := pixelAt(img, 60, 60); p.G != 255 || p.B != 255 {
		t.Errorf("expected cyan at (60,60) (untracked), got %+v", p)
	}
}

// TestDrawBoundingBoxes_ScenarioPalette uses scenario colors.
func TestDrawBoundingBoxes_ScenarioPalette(t *testing.T) {
	img := newTestImage(100, 100)
	// "scenario_1" byte sum = 115+99+101+110+97+114+105+111+95+49 = 996, 996%8 = 4 → palette[4]
	dets := []Detection{
		&mockDetection{
			box:         image.Rect(10, 10, 50, 50),
			scenarioIDs: []string{"scenario_1"},
		},
	}
	cfg := DefaultDrawConfig()

	DrawBoundingBoxes(img, dets, cfg)

	// ScenarioPalette[4] = {R:180, G:255, B:0, A:255}
	if p := pixelAt(img, 10, 10); p.R != 180 || p.G != 255 {
		t.Errorf("expected palette[4] color at (10,10), got %+v", p)
	}
}

// TestDrawBoundingBoxes_NilConfig uses defaults.
func TestDrawBoundingBoxes_NilConfig(t *testing.T) {
	img := newTestImage(50, 50)
	// Default MinBoxSize=30, box must be >= 30px wide/high to be drawn
	dets := []Detection{
		&mockDetection{box: image.Rect(5, 5, 40, 40), trackID: 1},
	}
	DrawBoundingBoxes(img, dets, nil)
	// Should not panic, and should draw a green box
	if p := pixelAt(img, 5, 5); p.R != 0 || p.G != 255 {
		t.Errorf("expected green at (5,5), got %+v", p)
	}
}

// TestDrawMasks draws mask overlays.
func TestDrawMasks(t *testing.T) {
	img := newTestImage(60, 60)
	// Fill with white
	for y := 0; y < 60; y++ {
		for x := 0; x < 60; x++ {
			img.Set(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}

	mask := image.NewGray(image.Rect(0, 0, 20, 20))
	for y := 0; y < 20; y++ {
		for x := 0; x < 20; x++ {
			mask.Pix[y*mask.Stride+x] = 255
		}
	}

	dets := []Detection{
		&mockMaskDetection{
			mockDetection: mockDetection{box: image.Rect(10, 10, 50, 50)},
			mask:          mask,
		},
	}

	DrawMasks(img, dets, DefaultDrawConfig())

	// Mask area should have green tint from DrawMask(alpha=0.5, green)
	p := pixelAt(img, 5, 5)
	if p.R != 127 || p.G != 255 {
		t.Errorf("expected green tint at (5,5) (mask area), got %+v", p)
	}
}

// TestDrawMasks_NoMaskDetection does nothing.
func TestDrawMasks_NoMaskDetection(t *testing.T) {
	img := newTestImage(20, 20)
	dets := []Detection{
		&mockDetection{box: image.Rect(0, 0, 10, 10)},
	}
	DrawMasks(img, dets, nil)
	// Should not panic
}

// TestDrawSkeletons draws skeleton for pose detections.
func TestDrawSkeletons(t *testing.T) {
	img := newTestImage(100, 100)
	kps := make([]types.KeyPoint, 17)
	for i := range kps {
		kps[i] = types.KeyPoint{X: 30 + i*3, Y: 30 + i*2, Score: 0.9}
	}
	dets := []Detection{
		&mockPoseDetection{
			mockDetection: mockDetection{box: image.Rect(20, 20, 80, 80)},
			kps:           kps,
		},
	}
	cfg := DefaultDrawConfig()
	cfg.DrawSkeleton = true
	cfg.DrawKeyPoints = true

	DrawSkeletons(img, dets, cfg)

	// Original image was black, skeleton should have drawn some colored pixels
	hasDrawing := false
	for y := 0; y < 100; y++ {
		for x := 0; x < 100; x++ {
			if p := pixelAt(img, x, y); p.R != 0 || p.G != 0 || p.B != 0 {
				hasDrawing = true
				break
			}
		}
	}
	if !hasDrawing {
		t.Error("expected skeleton drawing to add some color to the image")
	}
}

// TestDrawTrajectories draws trail lines.
func TestDrawTrajectories(t *testing.T) {
	img := newTestImage(100, 100)
	dets := []Detection{
		&mockTrailDetection{
			mockDetection: mockDetection{box: image.Rect(10, 10, 30, 30)},
			trail: []image.Point{
				{X: 10, Y: 10},
				{X: 20, Y: 20},
				{X: 30, Y: 30},
			},
		},
	}

	DrawTrajectories(img, dets, DefaultDrawConfig())

	// Trail should be drawn in orange
	if p := pixelAt(img, 15, 15); p.R != 255 || p.G != 165 {
		t.Errorf("expected orange trail at (15,15), got %+v", p)
	}
}

// TestDrawTrajectories_SinglePoint does nothing.
func TestDrawTrajectories_SinglePoint(t *testing.T) {
	img := newTestImage(30, 30)
	dets := []Detection{
		&mockTrailDetection{
			mockDetection: mockDetection{box: image.Rect(0, 0, 10, 10)},
			trail:         []image.Point{{X: 5, Y: 5}},
		},
	}
	DrawTrajectories(img, dets, nil)
	// Should not panic
}

// TestDrawLabels draws labels above detections.
func TestDrawLabels(t *testing.T) {
	img := newTestImage(200, 100)
	dets := []Detection{
		&mockDetection{box: image.Rect(10, 20, 80, 80), trackID: 3, className: "person", score: 0.92},
	}
	cfg := DefaultDrawConfig()

	DrawLabels(img, dets, cfg)

	// Label should be drawn above box
	hasLabel := false
	for x := 10; x < 60; x++ {
		if p := pixelAt(img, x, 15); p.R != 0 || p.G != 0 {
			hasLabel = true
			break
		}
	}
	if !hasLabel {
		t.Error("expected label text for detection")
	}
}

// TestDrawLabels_NilConfig uses defaults.
func TestDrawLabels_NilConfig(t *testing.T) {
	img := newTestImage(50, 50)
	dets := []Detection{
		&mockDetection{box: image.Rect(5, 5, 30, 30), trackID: 1},
	}
	DrawLabels(img, dets, nil)
	// Should not panic
}

// TestDrawLabels_EmptyDetections does nothing.
func TestDrawLabels_EmptyDetections(t *testing.T) {
	img := newTestImage(20, 20)
	DrawLabels(img, nil, DefaultDrawConfig())
	// Should not panic
}

// TestDrawEvents is a no-op, just verify it doesn't panic.
func TestDrawEvents(t *testing.T) {
	img := newTestImage(50, 50)
	DrawEvents(img, nil, nil)
}

// --- Proximity-related tests ---

// TestProximityColorFromString maps color names correctly.
func TestProximityColorFromString(t *testing.T) {
	tests := []struct {
		name string
		r    uint8
		g    uint8
		b    uint8
	}{
		{"red", 255, 0, 0},
		{"orange", 255, 165, 0},
		{"yellow", 255, 255, 0},
		{"green", 0, 255, 0},
		{"unknown", 0, 255, 0}, // fallback to green
	}
	for _, tt := range tests {
		c := proximityColorFromString(tt.name)
		if c.R != tt.r || c.G != tt.g || c.B != tt.b {
			t.Errorf("proximityColorFromString(%q) = %+v, want (%d,%d,%d)", tt.name, c, tt.r, tt.g, tt.b)
		}
	}
}

// TestGetProximityPctFromDet extracts percentage from detection attributes.
func TestGetProximityPctFromDet(t *testing.T) {
	det := &mockProximityDetection{
		attrs: map[string]any{"proximity_pct": 75},
	}
	pct := getProximityPctFromDet(det)
	if pct != 75 {
		t.Errorf("expected 75, got %d", pct)
	}
}

// TestGetProximityPctFromDet_Missing returns -1.
func TestGetProximityPctFromDet_Missing(t *testing.T) {
	det := &mockProximityDetection{
		attrs: map[string]any{},
	}
	pct := getProximityPctFromDet(det)
	if pct != -1 {
		t.Errorf("expected -1 for missing attribute, got %d", pct)
	}
}

// TestGetProximityPctFromDet_NilAttributes returns -1.
func TestGetProximityPctFromDet_NilAttributes(t *testing.T) {
	det := &mockDetection{}
	pct := getProximityPctFromDet(det)
	if pct != -1 {
		t.Errorf("expected -1 for nil attributes, got %d", pct)
	}
}

// TestToProximityInt converts various numeric types to int.
func TestToProximityInt(t *testing.T) {
	tests := []struct {
		v    any
		want int
	}{
		{int(42), 42},
		{float64(42.5), 42},
		{float32(42.7), 42},
		{"string", 0},
		{nil, 0},
	}
	for _, tt := range tests {
		got := toProximityInt(tt.v)
		if got != tt.want {
			t.Errorf("toProximityInt(%v) = %d, want %d", tt.v, got, tt.want)
		}
	}
}

// TestDrawProximityHUD draws HUD panel with proximity info.
func TestDrawProximityHUD(t *testing.T) {
	img := newTestImage(400, 200)
	dets := []Detection{
		&mockProximityDetection{
			mockDetection: mockDetection{box: image.Rect(10, 10, 50, 50), className: "person"},
			attrs:         map[string]any{"proximity_pct": 85},
		},
		&mockProximityDetection{
			mockDetection: mockDetection{box: image.Rect(60, 60, 100, 100), className: "car"},
			attrs:         map[string]any{"proximity_pct": 20},
		},
	}
	cfg := DefaultDrawConfig()
	cfg.DrawProximityHUD = true

	DrawProximityHUD(img, dets, cfg)

	// HUD panel background (semi-transparent black) should be at top-left
	p := pixelAt(img, 15, 15)
	if p.R != 0 || p.G != 0 || p.B != 0 {
		t.Errorf("expected dark HUD background at (15,15), got %+v", p)
	}
}

// TestDrawProximityHUD_Disabled does nothing when flag is false.
func TestDrawProximityHUD_Disabled(t *testing.T) {
	img := newTestImage(100, 100)
	dets := []Detection{
		&mockProximityDetection{
			mockDetection: mockDetection{box: image.Rect(10, 10, 30, 30)},
			attrs:         map[string]any{"proximity_pct": 50},
		},
	}
	cfg := DefaultDrawConfig()
	cfg.DrawProximityHUD = false

	DrawProximityHUD(img, dets, cfg)

	// No drawing should occur
	if p := pixelAt(img, 15, 15); p.R != 0 || p.G != 0 {
		t.Error("expected no HUD drawing when disabled")
	}
}

// TestDrawDepthPiP draws PiP with depth data.
func TestDrawDepthPiP(t *testing.T) {
	img := newTestImage(200, 200)
	depthW, depthH := 20, 20
	depthMap := make([]float32, depthW*depthH)
	// Fill with gradient: points closer to bottom-right are nearer
	for y := 0; y < depthH; y++ {
		for x := 0; x < depthW; x++ {
			depthMap[y*depthW+x] = float32(x+y) / float32(depthW+depthH)
		}
	}

	DrawDepthPiP(img, depthMap, depthW, depthH, 0, 1.0, 1.0)

	// PiP border should be white
	pipX := 200 - int(20*1.0) - 10 // 170
	pipY := 200 - int(20*1.0) - 10 // 170
	if p := pixelAt(img, pipX-1, pipY-1); p.R != 255 || p.G != 255 {
		t.Errorf("expected white PiP border at (%d,%d), got %+v", pipX-1, pipY-1, p)
	}
}

// TestDrawDepthPiP_EmptyDepth does nothing.
func TestDrawDepthPiP_EmptyDepth(t *testing.T) {
	img := newTestImage(50, 50)
	DrawDepthPiP(img, nil, 0, 0, 0, 0, 1.0)
	// Should not panic
}

// TestDrawDepthPiP_NoScale does nothing when scale makes PiP too small.
func TestDrawDepthPiP_NoScale(t *testing.T) {
	img := newTestImage(30, 30)
	depthMap := []float32{0.5, 0.5, 0.5, 0.5}
	DrawDepthPiP(img, depthMap, 2, 2, 0, 1.0, 0.1)
	// scale=0.1, pipW=int(2*0.1)=0 < 10, should return early
}

// TestDrawDetections verifies the default convenience wrapper.
func TestDrawDetections(t *testing.T) {
	img := newTestImage(80, 80)
	dets := []Detection{
		&mockDetection{box: image.Rect(5, 5, 35, 35), trackID: 1},
	}

	DrawDetections(img, dets)

	// Should use default config and draw
	if p := pixelAt(img, 5, 5); p.R != 0 || p.G != 255 {
		t.Errorf("expected green at (5,5), got %+v", p)
	}
}
