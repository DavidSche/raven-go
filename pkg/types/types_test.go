package types

import (
	"image"
	"testing"
)

// --- classes.go 纯函数测试 ---

func TestGetClassName(t *testing.T) {
	tests := []struct {
		name    string
		classID int
		want    string
	}{
		{"first class", 0, "person"},
		{"second class", 1, "bicycle"},
		{"car", 2, "car"},
		{"last valid (79)", 79, "toothbrush"},
		{"negative id", -1, "unknown"},
		{"out of range high", 80, "unknown"},
		{"far out of range", 1000, "unknown"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := GetClassName(tc.classID); got != tc.want {
				t.Errorf("GetClassName(%d) = %q, want %q", tc.classID, got, tc.want)
			}
		})
	}
}

func TestCOCOClasses_Length(t *testing.T) {
	if len(COCOClasses) != 80 {
		t.Errorf("expected 80 COCO classes, got %d", len(COCOClasses))
	}
}

func TestGetClassColor(t *testing.T) {
	// 有效 ID 返回对应颜色
	if c := GetClassColor(0); c != (Color{255, 0, 0}) {
		t.Errorf("GetClassColor(0) = %+v, want {255 0 0}", c)
	}
	if c := GetClassColor(1); c != (Color{0, 255, 0}) {
		t.Errorf("GetClassColor(1) = %+v, want {0 255 0}", c)
	}
	// 最后一个有效索引
	if c := GetClassColor(len(ClassColors) - 1); c == (Color{255, 255, 255}) {
		t.Errorf("GetClassColor(%d) should not be default white", len(ClassColors)-1)
	}
	// 无效 ID 返回白色
	if c := GetClassColor(-1); c != (Color{255, 255, 255}) {
		t.Errorf("GetClassColor(-1) = %+v, want white", c)
	}
	if c := GetClassColor(len(ClassColors)); c != (Color{255, 255, 255}) {
		t.Errorf("GetClassColor(out-of-range) = %+v, want white", c)
	}
}

func TestPoint_ToImagePoint(t *testing.T) {
	p := Point{X: 10, Y: 20}
	ip := p.ToImagePoint()
	if ip.X != 10 || ip.Y != 20 {
		t.Errorf("ToImagePoint() = %+v, want {10 20}", ip)
	}
}

func TestPolygon_Contains(t *testing.T) {
	// 正方形多边形
	square := Polygon{
		{X: 0, Y: 0},
		{X: 100, Y: 0},
		{X: 100, Y: 100},
		{X: 0, Y: 100},
	}
	tests := []struct {
		name  string
		point Point
		want  bool
	}{
		{"inside", Point{X: 50, Y: 50}, true},
		{"inside near edge", Point{X: 1, Y: 1}, true},
		{"outside top-left", Point{X: -10, Y: -10}, false},
		{"outside right", Point{X: 150, Y: 50}, false},
		{"outside below", Point{X: 50, Y: 150}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := square.Contains(tc.point); got != tc.want {
				t.Errorf("Polygon.Contains(%+v) = %v, want %v", tc.point, got, tc.want)
			}
		})
	}

	// 不足 3 个顶点不能构成多边形，应返回 false
	deg := Polygon{{X: 0, Y: 0}, {X: 1, Y: 1}}
	if deg.Contains(Point{X: 0, Y: 0}) {
		t.Error("degenerate polygon (<3 vertices) should return false")
	}
}

// --- types.go BoundingBox 纯函数测试 ---

func TestBoundingBox_ToRect(t *testing.T) {
	b := BoundingBox{X1: 10, Y1: 20, X2: 110, Y2: 120}
	r := b.ToRect()
	if r.Min.X != 10 || r.Min.Y != 20 || r.Max.X != 110 || r.Max.Y != 120 {
		t.Errorf("ToRect() = %+v, want Min=(10,20) Max=(110,120)", r)
	}
}

func TestBoundingBox_Center(t *testing.T) {
	b := BoundingBox{X1: 0, Y1: 0, X2: 100, Y2: 100}
	cx, cy := b.Center()
	if cx != 50 || cy != 50 {
		t.Errorf("Center() = (%d,%d), want (50,50)", cx, cy)
	}
	// 奇数尺寸取整行为：(1+2)/2 = 1
	b2 := BoundingBox{X1: 1, Y1: 1, X2: 2, Y2: 2}
	cx, cy = b2.Center()
	if cx != 1 || cy != 1 {
		t.Errorf("Center() = (%d,%d), want (1,1)", cx, cy)
	}
}

func TestBoundingBox_Area(t *testing.T) {
	tests := []struct {
		box  BoundingBox
		want int
	}{
		{BoundingBox{X1: 0, Y1: 0, X2: 100, Y2: 100}, 10000},
		{BoundingBox{X1: 10, Y1: 10, X2: 60, Y2: 40}, 1500}, // 50*30
		{BoundingBox{X1: 0, Y1: 0, X2: 0, Y2: 0}, 0},        // 退化
	}
	for _, tc := range tests {
		if got := tc.box.Area(); got != tc.want {
			t.Errorf("Area(%+v) = %d, want %d", tc.box, got, tc.want)
		}
	}
}

func TestBoundingBox_IoU(t *testing.T) {
	tests := []struct {
		name string
		a, b BoundingBox
		want float32
	}{
		{
			name: "identical boxes",
			a:    BoundingBox{X1: 0, Y1: 0, X2: 100, Y2: 100},
			b:    BoundingBox{X1: 0, Y1: 0, X2: 100, Y2: 100},
			want: 1.0,
		},
		{
			name: "no overlap",
			a:    BoundingBox{X1: 0, Y1: 0, X2: 50, Y2: 50},
			b:    BoundingBox{X1: 100, Y1: 100, X2: 150, Y2: 150},
			want: 0,
		},
		{
			name: "partial overlap",
			a:    BoundingBox{X1: 0, Y1: 0, X2: 100, Y2: 100},   // area 10000
			b:    BoundingBox{X1: 50, Y1: 50, X2: 150, Y2: 150}, // area 10000
			// inter = 50*50 = 2500, union = 10000+10000-2500 = 17500
			want: 2500.0 / 17500.0,
		},
		{
			name: "adjacent edges (zero overlap)",
			a:    BoundingBox{X1: 0, Y1: 0, X2: 50, Y2: 50},
			b:    BoundingBox{X1: 50, Y1: 50, X2: 100, Y2: 100},
			// interX2=50, interX1=50 -> width 0 => IoU 0
			want: 0,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.a.IoU(tc.b)
			if absF32(got-tc.want) > 1e-5 {
				t.Errorf("IoU = %f, want %f", got, tc.want)
			}
			// IoU 应满足对称性
			rev := tc.b.IoU(tc.a)
			if absF32(rev-got) > 1e-6 {
				t.Errorf("IoU not symmetric: a.IoU(b)=%f, b.IoU(a)=%f", got, rev)
			}
		})
	}
}

// --- types.go Detection getter 测试 ---

func TestDetection_Getters(t *testing.T) {
	kp := []KeyPoint{{X: 1, Y: 2, Score: 0.8}}
	attrs := map[string]any{"color": "red"}
	scenarios := []string{"s1"}
	d := &Detection{
		ClassID:     2,
		ClassName:   "car",
		Score:       0.95,
		Box:         image.Rect(10, 20, 30, 40),
		TrackID:     7,
		KeyPoints:   kp,
		Attributes:  attrs,
		ScenarioIDs: scenarios,
		IsLive:      true,
	}

	if d.GetClassID() != 2 {
		t.Errorf("GetClassID() = %d, want 2", d.GetClassID())
	}
	if d.GetClassName() != "car" {
		t.Errorf("GetClassName() = %q, want car", d.GetClassName())
	}
	if d.GetScore() != 0.95 {
		t.Errorf("GetScore() = %f, want 0.95", d.GetScore())
	}
	if d.GetTrackID() != 7 {
		t.Errorf("GetTrackID() = %d, want 7", d.GetTrackID())
	}
	box := d.GetBox()
	if box.Min.X != 10 || box.Min.Y != 20 || box.Max.X != 30 || box.Max.Y != 40 {
		t.Errorf("GetBox() = %+v, want Min=(10,20) Max=(30,40)", box)
	}
	if got := d.GetKeyPoints(); len(got) != 1 || got[0] != kp[0] {
		t.Errorf("GetKeyPoints() = %+v, want %+v", got, kp)
	}
	if got := d.GetAttributes(); got["color"] != "red" {
		t.Errorf("GetAttributes() = %+v, want color=red", got)
	}
	if got := d.GetScenarioIDs(); len(got) != 1 || got[0] != "s1" {
		t.Errorf("GetScenarioIDs() = %+v, want [s1]", got)
	}
}

// --- types.go ROI getter 测试 ---

func TestROI_Getters(t *testing.T) {
	r := &ROI{
		ID:      "roi-1",
		Name:    "gate",
		Type:    "polygon",
		Enabled: true,
	}
	if r.GetID() != "roi-1" {
		t.Errorf("GetID() = %q, want roi-1", r.GetID())
	}
	if r.GetName() != "gate" {
		t.Errorf("GetName() = %q, want gate", r.GetName())
	}
	if !r.GetEnabled() {
		t.Errorf("GetEnabled() = false, want true")
	}
}

// absF32 返回 float32 的绝对值。
func absF32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
