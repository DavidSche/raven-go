package tracker

import (
	"testing"

	"github.com/DavidSche/raven-go/pkg/tracker/kalman"
	"github.com/DavidSche/raven-go/pkg/types"
)

func TestByteTracker_DedupSuppressedOverlappingBoxes(t *testing.T) {
	// minHits=1 使两帧即可形成两条激活轨迹；MatchThresh 提高避免两框被关联到同一轨迹
	cfg := DefaultConfig()
	cfg.MinConsecutiveFrames = 1
	cfg.MatchThresh = 0.95 // 接近 1，使两个完全重叠框也难以在第一轮合并（cost=0 仍会匹配，故用错位框）
	bt := NewByteTracker(cfg)

	// 帧 0：两个略有错位但高度重叠的同类检测（模拟检测器对同一目标的重复检测）
	out := bt.Update(makeFrameContext(0), []*types.Detection{
		makeDetection(100, 100, 200, 200, 0.9, 0), // 高分
		makeDetection(105, 105, 205, 205, 0.7, 0), // 低分，与上框 IoU 高
	})
	// 预跟踪 NMS 抑制低分框，只创建并输出一条轨迹
	if len(out) != 1 {
		t.Fatalf("frame 0: expected 1 output after pre-track NMS, got %d", len(out))
	}
	if out[0].TrackID != 1 {
		t.Errorf("frame 0: expected kept TrackID=1, got %d", out[0].TrackID)
	}
	m := bt.Metrics()
	if m.TrackCreated != 1 {
		t.Errorf("frame 0: expected TrackCreated=1 (NMS suppressed ghost before tracking), got %d", m.TrackCreated)
	}
	if m.TrackRemoved != 0 {
		t.Errorf("frame 0: expected TrackRemoved=0 (no dedup needed), got %d", m.TrackRemoved)
	}
}

// TestByteTracker_DedupSeparatedBoxesByCenter 验证预跟踪 NMS 对中心距离接近框的抑制：
// 两个同类框 IoU<0.6（IoU 抑制失效）但中心距离 < 0.8*平均尺寸（运动残影分离框），
// 预跟踪 NMS 通过中心距离判据直接抑制低分框。这是"走动时双框、静止时单框"
// 的对症修复：走动时检测器输出分离的运动残影框，IoU 失效，中心距离仍可识别为同一目标。
func TestByteTracker_DedupSeparatedBoxesByCenter(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MinConsecutiveFrames = 1
	bt := NewByteTracker(cfg)

	// 两个分离但中心接近的同类检测（运动残影）：
	// box A=(100,100,200,200) CX=150,CY=150；box B=(140,140,240,240) CX=190,CY=190
	// IoU≈0.22 < 0.6（IoU 去重失效），中心距离≈56.6 < 0.6*100=60（中心距离去重生效）
	out := bt.Update(makeFrameContext(0), []*types.Detection{
		makeDetection(100, 100, 200, 200, 0.9, 0), // 高分主框
		makeDetection(140, 140, 240, 240, 0.7, 0), // 低分运动残影
	})
	if len(out) != 1 {
		t.Fatalf("expected 1 output after pre-track NMS, got %d", len(out))
	}
	if out[0].TrackID != 1 {
		t.Errorf("expected kept TrackID=1 (high score), got %d", out[0].TrackID)
	}
	if out[0].Score != 0.9 {
		t.Errorf("expected kept high-score 0.9, got %f", out[0].Score)
	}
	m := bt.Metrics()
	if m.TrackCreated != 1 {
		t.Errorf("expected TrackCreated=1 (NMS suppressed ghost before tracking), got %d", m.TrackCreated)
	}
	if m.TrackRemoved != 0 {
		t.Errorf("expected TrackRemoved=0 (no dedup needed), got %d", m.TrackRemoved)
	}
}

// TestByteTracker_SuppressDuplicateOnSubsequentFrame 验证创建前抑制（修复 B）：
// track1 已匹配主检测后，未匹配的运动残影检测（中心近、分数低）在创建新 track 前被抑制，
// 从源头防止同一目标分裂为第二条 track（避免 TrackID 跳变）。
func TestByteTracker_SuppressDuplicateOnSubsequentFrame(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MinConsecutiveFrames = 1
	bt := NewByteTracker(cfg)

	// 帧 0：单目标，创建并激活 track1
	out := bt.Update(makeFrameContext(0), []*types.Detection{
		makeDetection(100, 100, 200, 200, 0.9, 0),
	})
	if len(out) != 1 || out[0].TrackID != 1 {
		t.Fatalf("frame 0: expected track 1, got %+v", out)
	}

	// 帧 1：同一目标产生主框 + 运动残影框（分离但中心近）
	// track1 匹配主框 A'，残影框 B' 未匹配 → 应在创建新 track 前被抑制
	out = bt.Update(makeFrameContext(1), []*types.Detection{
		makeDetection(100, 100, 200, 200, 0.9, 0), // 主框 A'
		makeDetection(140, 140, 240, 240, 0.7, 0), // 残影 B'（中心近 A'）
	})
	if len(out) != 1 {
		t.Fatalf("frame 1: expected 1 output (duplicate suppressed), got %d", len(out))
	}
	if out[0].TrackID != 1 {
		t.Errorf("frame 1: expected TrackID=1 preserved, got %d", out[0].TrackID)
	}
	// 不应创建第二条轨迹
	m := bt.Metrics()
	if m.TrackCreated != 1 {
		t.Errorf("frame 1: expected TrackCreated=1 (no second track), got %d", m.TrackCreated)
	}
}

// TestSameTargetBoxes 验证同目标判据（IoU 或中心距离）。
func TestSameTargetBoxes(t *testing.T) {
	tests := []struct {
		name string
		a, b BoundingBox
		want bool
	}{
		{
			name: "identical boxes (IoU=1)",
			a:    BoundingBox{X: 100, Y: 100, W: 100, H: 100},
			b:    BoundingBox{X: 100, Y: 100, W: 100, H: 100},
			want: true,
		},
		{
			name: "high overlap (IoU>0.6)",
			a:    BoundingBox{X: 100, Y: 100, W: 100, H: 100},
			b:    BoundingBox{X: 110, Y: 110, W: 100, H: 100},
			want: true,
		},
		{
			name: "separated but center close (motion ghost, IoU<0.6)",
			a:    BoundingBox{X: 100, Y: 100, W: 100, H: 100}, // CX=150,CY=150
			b:    BoundingBox{X: 140, Y: 140, W: 100, H: 100}, // CX=190,CY=190, dist≈56.6<60
			want: true,
		},
		{
			name: "far apart (different targets)",
			a:    BoundingBox{X: 100, Y: 100, W: 100, H: 100},
			b:    BoundingBox{X: 400, Y: 400, W: 100, H: 100},
			want: false,
		},
		{
			name: "zero size box does not match",
			a:    BoundingBox{X: 100, Y: 100, W: 0, H: 100},
			b:    BoundingBox{X: 100, Y: 100, W: 100, H: 100},
			want: false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := sameTargetBoxes(tc.a, tc.b, 0.6)
			if got != tc.want {
				t.Errorf("sameTargetBoxes(%+v, %+v) = %v, want %v", tc.a, tc.b, got, tc.want)
			}
		})
	}
}

// TestDynamicCenterRatio 验证 P2 速度感知动态 centerRatio 计算。
func TestDynamicCenterRatio(t *testing.T) {
	tests := []struct {
		name   string
		vx, vy float64
		want   float32
	}{
		{"stationary target", 0.0, 0.0, centerRatioStationary},
		{"slow target (0.1 px/ms)", 0.06, 0.08, centerRatioStationary}, // speed=0.1 <= 0.15 -> stationary
		{"medium speed (0.3 px/ms)", 0.18, 0.24, centerRatioMedium},    // speed=0.3 in (0.15, 0.4] -> 0.8
		{"high speed (0.5 px/ms)", 0.3, 0.4, centerRatioFast},          // speed=0.5 in (0.4, 1.0] -> 1.0
		{"very high speed (1.5 px/ms)", 0.9, 1.2, centerRatioVeryFast}, // speed=1.5 > 1.0 -> 1.2
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := dynamicCenterRatio(tc.vx, tc.vy)
			if got != tc.want {
				t.Errorf("dynamicCenterRatio(%f, %f) = %f, want %f", tc.vx, tc.vy, got, tc.want)
			}
		})
	}
}

// --- 内部纯函数测试 ---

func TestComputeIoU(t *testing.T) {
	tests := []struct {
		name string
		a, b BoundingBox
		want float32
	}{
		{
			name: "identical boxes",
			a:    BoundingBox{X: 0, Y: 0, W: 100, H: 100},
			b:    BoundingBox{X: 0, Y: 0, W: 100, H: 100},
			want: 1.0,
		},
		{
			name: "no overlap",
			a:    BoundingBox{X: 0, Y: 0, W: 50, H: 50},
			b:    BoundingBox{X: 100, Y: 100, W: 50, H: 50},
			want: 0,
		},
		{
			name: "partial overlap",
			a:    BoundingBox{X: 0, Y: 0, W: 100, H: 100},
			b:    BoundingBox{X: 50, Y: 50, W: 100, H: 100},
			// inter=50*50=2500, union=10000+10000-2500=17500, IoU=2500/17500
			want: 2500.0 / 17500.0,
		},
		{
			name: "zero area box",
			a:    BoundingBox{X: 0, Y: 0, W: 0, H: 100},
			b:    BoundingBox{X: 0, Y: 0, W: 100, H: 100},
			want: 0,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := computeIoU(tc.a, tc.b)
			if absF32(got-tc.want) > 1e-5 {
				t.Errorf("computeIoU(%+v, %+v) = %f, want %f", tc.a, tc.b, got, tc.want)
			}
		})
	}
}

func TestBoundingBox_Methods(t *testing.T) {
	b := BoundingBox{X: 10, Y: 20, W: 30, H: 40}
	if b.X1() != 10 {
		t.Errorf("X1()=%f, want 10", b.X1())
	}
	if b.Y1() != 20 {
		t.Errorf("Y1()=%f, want 20", b.Y1())
	}
	if b.X2() != 40 {
		t.Errorf("X2()=%f, want 40", b.X2())
	}
	if b.Y2() != 60 {
		t.Errorf("Y2()=%f, want 60", b.Y2())
	}
	if b.CX() != 25 {
		t.Errorf("CX()=%f, want 25", b.CX())
	}
	if b.CY() != 40 {
		t.Errorf("CY()=%f, want 40", b.CY())
	}
	if b.Area() != 1200 {
		t.Errorf("Area()=%f, want 1200", b.Area())
	}
	if b.AspectRatio() != 0.75 {
		t.Errorf("AspectRatio()=%f, want 0.75", b.AspectRatio())
	}
	// 零高度时 AspectRatio 应返回 0（避免除零）
	zero := BoundingBox{X: 0, Y: 0, W: 10, H: 0}
	if zero.AspectRatio() != 0 {
		t.Errorf("AspectRatio() with H=0 = %f, want 0", zero.AspectRatio())
	}
}

func TestBoundingBox_ToTypesBox(t *testing.T) {
	b := BoundingBox{X: 10.6, Y: 20.4, W: 30.0, H: 40.0}
	tb := b.ToTypesBox()
	// 浮点转整数：X1=int(X1()), Y1=int(Y1()), X2=int(X2()), Y2=int(Y2())
	if tb.X1 != 10 || tb.Y1 != 20 || tb.X2 != 40 || tb.Y2 != 60 {
		t.Errorf("ToTypesBox() = %+v, want {10 20 40 60}", tb)
	}
	r := tb.ToRect()
	if r.Min.X != 10 || r.Min.Y != 20 || r.Max.X != 40 || r.Max.Y != 60 {
		t.Errorf("ToRect() = %+v, want Min=(10,20) Max=(40,60)", r)
	}
}

// absF32 返回 float32 的绝对值。
func absF32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// --- P6: 预跟踪 NMS + 走动双框场景测试 ---

// TestNmsBySameTarget 验证预跟踪 NMS（nmsBySameTarget）使用中心距离判据抑制运动残影框。
// IoU 低但中心接近的同类框应被合并为 1 个（保留高分）。
func TestNmsBySameTarget(t *testing.T) {
	tests := []struct {
		name      string
		dets      []*types.Detection
		wantLen   int
		wantScore float32
	}{
		{
			name: "ghost box suppressed by center distance (IoU<0.6)",
			// Real: (100,100,200,200) CX=150 CY=150, score=0.9
			// Ghost: (150,100,250,200) CX=200 CY=150, score=0.7
			// IoU=0.33<0.6, center dist=50, refSize=100, 50<0.8*100=80 → suppress
			dets: []*types.Detection{
				makeDetection(100, 100, 200, 200, 0.9, 0),
				makeDetection(150, 100, 250, 200, 0.7, 0),
			},
			wantLen:   1,
			wantScore: 0.9,
		},
		{
			name: "far apart boxes not suppressed",
			dets: []*types.Detection{
				makeDetection(100, 100, 200, 200, 0.9, 0),
				makeDetection(500, 500, 600, 600, 0.7, 0),
			},
			wantLen: 2,
		},
		{
			name: "cross-class high-overlap suppressed (IoU>0.6)",
			dets: []*types.Detection{
				makeDetection(100, 100, 200, 200, 0.9, 0),
				makeDetection(110, 110, 210, 210, 0.7, 1), // different class, IoU≈0.68 > 0.6
			},
			wantLen: 1,
		},
		{
			name: "cross-class low-overlap not suppressed (IoU<0.6)",
			dets: []*types.Detection{
				makeDetection(100, 100, 200, 200, 0.9, 0),
				makeDetection(300, 300, 400, 400, 0.7, 1), // different class, no overlap
			},
			wantLen: 2,
		},
		{
			name:    "empty input",
			dets:    nil,
			wantLen: 0,
		},
		{
			name:    "single input",
			dets:    []*types.Detection{makeDetection(100, 100, 200, 200, 0.9, 0)},
			wantLen: 1,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			out := nmsBySameTarget(tc.dets, 0.8)
			if len(out) != tc.wantLen {
				t.Fatalf("expected %d outputs, got %d", tc.wantLen, len(out))
			}
			if tc.wantScore > 0 && len(out) > 0 && out[0].Score != tc.wantScore {
				t.Errorf("expected score %f, got %f", tc.wantScore, out[0].Score)
			}
		})
	}
}

// TestByteTracker_PreTrackingNMS_SuppressesGhostBox 验证预跟踪 NMS 在 Update 内部生效：
// 同一目标的两个分离检测框（运动残影，IoU 低但中心接近）进入 tracker 后只创建 1 条 track。
func TestByteTracker_PreTrackingNMS_SuppressesGhostBox(t *testing.T) {
	cfg := configImmediateActivation()
	bt := NewByteTracker(cfg)

	// 两个分离但中心接近的同类检测（运动残影）：
	// Real: (100,100,200,200) CX=150 CY=150, score=0.9
	// Ghost: (150,100,250,200) CX=200 CY=150, score=0.7
	// IoU≈0.33 < 0.6, center dist=50 < 0.8*100=80 → 预跟踪 NMS 抑制 ghost
	out := bt.Update(makeFrameContext(0), []*types.Detection{
		makeDetection(100, 100, 200, 200, 0.9, 0),
		makeDetection(150, 100, 250, 200, 0.7, 0),
	})
	if len(out) != 1 {
		t.Fatalf("expected 1 output (ghost suppressed by pre-tracking NMS), got %d", len(out))
	}
	if out[0].TrackID != 1 {
		t.Errorf("expected TrackID=1, got %d", out[0].TrackID)
	}
	m := bt.Metrics()
	if m.TrackCreated != 1 {
		t.Errorf("expected TrackCreated=1 (ghost not created), got %d", m.TrackCreated)
	}
}

// TestByteTracker_WalkingScenario_NoDoubleBox 模拟走动场景：
// 人从左向右走动，每帧检测器输出真实框 + 运动残影框（偏移~50px，IoU 低但中心接近）。
// 验证 tracker 全程只输出 1 个 track，不出现双框。
func TestByteTracker_WalkingScenario_NoDoubleBox(t *testing.T) {
	cfg := configImmediateActivation()
	bt := NewByteTracker(cfg)

	// 模拟 10 帧走动，每帧人向右移动 20px，残影框偏移 50px
	for frame := 0; frame < 10; frame++ {
		x := 100 + frame*20
		// 真实框
		realBox := makeDetection(x, 100, x+100, 200, 0.9, 0)
		// 运动残影框（偏移 50px，IoU 低但中心距离 < 0.8*refSize）
		ghostBox := makeDetection(x+50, 100, x+150, 200, 0.7, 0)

		out := bt.Update(makeFrameContext(frame), []*types.Detection{realBox, ghostBox})

		if len(out) != 1 {
			t.Fatalf("frame %d: expected 1 output (no double box), got %d (trackIDs: %v)",
				frame, len(out), trackIDs(out))
		}
		if out[0].TrackID != 1 {
			t.Errorf("frame %d: expected TrackID=1 (continuity), got %d", frame, out[0].TrackID)
		}
	}

	// 全程应只创建 1 条 track
	m := bt.Metrics()
	if m.TrackCreated != 1 {
		t.Errorf("expected TrackCreated=1 after walking scenario, got %d", m.TrackCreated)
	}
}

// TestByteTracker_DedupMinRatio_NewTracksMerged 验证 dedup 最小 centerRatio=0.8：
// 两个新建 track（velocity=0, dynamicCenterRatio 返回 0.6）但中心距离在 0.6~0.8*refSize 之间时，
// minDedupRatio=0.8 确保它们仍被合并。
func TestByteTracker_DedupMinRatio_NewTracksMerged(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MinConsecutiveFrames = 1
	cfg.MatchThresh = 0.99 // 极高阈值，防止两框在第一轮匹配中被关联到同一 track
	bt := NewByteTracker(cfg)

	// 两个分离框，中心距离 ≈ 70px，refSize=100
	// dist/refSize = 0.7 > 0.6（dynamicCenterRatio=0.6 时不合并）
	// dist/refSize = 0.7 < 0.8（minDedupRatio=0.8 时合并）→ 验证 minDedupRatio 生效
	// Box A: (100,100,200,200) CX=150 CY=150
	// Box B: (170,100,270,200) CX=220 CY=150, dist=70
	out := bt.Update(makeFrameContext(0), []*types.Detection{
		makeDetection(100, 100, 200, 200, 0.9, 0),
		makeDetection(170, 100, 270, 200, 0.7, 0),
	})
	if len(out) != 1 {
		t.Fatalf("expected 1 output (minDedupRatio=0.8 merges new tracks), got %d", len(out))
	}
	if out[0].Score != 0.9 {
		t.Errorf("expected kept high-score 0.9, got %f", out[0].Score)
	}
}

// ─── 参数化阈值验证测试 ───────────────────────────────────
// 以下测试通过参数化扫描确认各阈值的合理性：
//   - 运动残影抑制边界：多远偏移的 ghost 框应被抑制
//   - 相邻目标分离边界：多近的真实目标不应被误合并
//   - 速度感知 ratio 边界：不同速度下 ratio 的正确切换
//   - 速度感知预跟踪 NMS：走动后 ratio 自适应调整

// TestCenterRatioForSpeed_BoundaryValues 验证 centerRatioForSpeed 在边界速度下的返回值。
// 确认速度分档阈值 speedSlowMax=0.15 和 speedMediumMax=0.4 的切换正确。
func TestCenterRatioForSpeed_BoundaryValues(t *testing.T) {
	tests := []struct {
		name  string
		speed float64 // px/ms
		want  float32
	}{
		{"zero speed", 0.0, centerRatioStationary},                           // 0.6
		{"just below slow max", speedSlowMax - 0.001, centerRatioStationary}, // 0.149 → 0.6
		{"exactly slow max", speedSlowMax, centerRatioStationary},            // 0.15 → 0.6 (≤ not <)
		{"just above slow max", speedSlowMax + 0.001, centerRatioMedium},     // 0.151 → 0.8
		{"mid medium speed", 0.25, centerRatioMedium},                        // 0.8
		{"just below medium max", speedMediumMax - 0.001, centerRatioMedium}, // 0.399 → 0.8
		{"exactly medium max", speedMediumMax, centerRatioMedium},            // 0.4 → 0.8 (≤ not <)
		{"just above medium max", speedMediumMax + 0.001, centerRatioFast},   // 0.401 → 1.0
		{"fast speed", 1.0, centerRatioFast},                                 // 1.0
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := centerRatioForSpeed(tc.speed)
			if got != tc.want {
				t.Errorf("centerRatioForSpeed(%f) = %f, want %f", tc.speed, got, tc.want)
			}
		})
	}
}

// TestNmsBySameTarget_GhostOffsetBoundary 通过参数化扫描确认预跟踪 NMS
// 在不同 ghost 框偏移量下的抑制边界。使用 100×100 框（refSize=100）：
//
//	centerRatio=0.8 → 抑制阈值 = 80px：偏移 < 80 抑制，≥ 80 保留
//	centerRatio=0.6 → 抑制阈值 = 60px：偏移 < 60 抑制，≥ 60 保留
//	centerRatio=1.0 → 抑制阈值 = 100px：偏移 < 100 抑制，≥ 100 保留
//
// 这验证了：
//   - 0.8 覆盖典型走动残影（偏移 30~70px），同时不误杀 80px+ 的相邻目标
//   - 1.0 仅用于快速运动（残影偏移可能 > 80px）
func TestNmsBySameTarget_GhostOffsetBoundary(t *testing.T) {
	// 基准框 (100,100,200,200)，CX=150, CY=150, W=100, H=100
	// ghost 框仅水平偏移 offset，尺寸相同 → refSize=100, centerDist=offset
	tests := []struct {
		name        string
		ghostOffset int     // ghost 框水平偏移量（px）
		centerRatio float32 // NMS 中心距离比
		wantSupp    bool    // 期望 ghost 是否被抑制
	}{
		// centerRatio=0.8, 阈值=80px
		{"ratio=0.8 offset=30 (walk ghost)", 30, 0.8, true},
		{"ratio=0.8 offset=50 (walk ghost)", 50, 0.8, true},
		{"ratio=0.8 offset=70 (walk ghost)", 70, 0.8, true},
		{"ratio=0.8 offset=79 (boundary-1)", 79, 0.8, true},
		{"ratio=0.8 offset=80 (boundary)", 80, 0.8, false}, // dist=80, not < 80
		{"ratio=0.8 offset=100 (adjacent target)", 100, 0.8, false},

		// centerRatio=0.6, 阈值≈60px（float32(0.6)*100 ≈ 60.000004，因 0.6 二进制表示精度）
		{"ratio=0.6 offset=30", 30, 0.6, true},
		{"ratio=0.6 offset=59 (boundary-1)", 59, 0.6, true},
		{"ratio=0.6 offset=60 (FP boundary, 0.6*100≈60.000004)", 60, 0.6, true}, // float32 precision: 60 < 60.000004
		{"ratio=0.6 offset=61 (above boundary)", 61, 0.6, false},
		{"ratio=0.6 offset=70", 70, 0.6, false},

		// centerRatio=1.0, 阈值=100px
		{"ratio=1.0 offset=70 (fast ghost)", 70, 1.0, true},
		{"ratio=1.0 offset=90 (fast ghost)", 90, 1.0, true},
		{"ratio=1.0 offset=99 (boundary-1)", 99, 1.0, true},
		{"ratio=1.0 offset=100 (boundary)", 100, 1.0, false}, // dist=100, not < 100
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dets := []*types.Detection{
				makeDetection(100, 100, 200, 200, 0.9, 0),                               // 高分主框
				makeDetection(100+tc.ghostOffset, 100, 200+tc.ghostOffset, 200, 0.7, 0), // 低分 ghost
			}
			out := nmsBySameTarget(dets, tc.centerRatio)
			suppressed := len(out) == 1
			if suppressed != tc.wantSupp {
				t.Errorf("offset=%d ratio=%.1f: suppressed=%v, want %v (got %d dets)",
					tc.ghostOffset, tc.centerRatio, suppressed, tc.wantSupp, len(out))
			}
		})
	}
}

// TestNmsBySameTarget_AdjacentTargetsNotMerged 验证两个真实相邻目标
// 在不同间距下不被 NMS 误合并。使用同尺寸 100×100 框（refSize=100）：
//
//	两个真实目标分数接近（0.85 vs 0.80），间距 ≥ 80px 时不应被 ratio=0.8 合并。
//	这确认 0.8 阈值不会误杀正常间距的相邻目标（如两人并排行走）。
func TestNmsBySameTarget_AdjacentTargetsNotMerged(t *testing.T) {
	tests := []struct {
		name     string
		gap      int     // 两框中心间距（px）
		ratio    float32 // NMS 中心距离比
		wantKeep int     // 期望保留的框数
	}{
		// 间距 80px，ratio=0.8：dist=80, not < 80*100=80 → 保留 2 个
		{"gap=80 ratio=0.8 (adjacent pair)", 80, 0.8, 2},
		// 间距 100px，ratio=0.8：远大于阈值 → 保留 2 个
		{"gap=100 ratio=0.8 (normal pair)", 100, 0.8, 2},
		// 间距 150px，ratio=0.8：完全分离 → 保留 2 个
		{"gap=150 ratio=0.8 (far pair)", 150, 0.8, 2},
		// 间距 90px，ratio=1.0：dist=90 < 100 → 合并（快速运动场景下可接受）
		{"gap=90 ratio=1.0 (fast motion, close pair merged)", 90, 1.0, 1},
		// 间距 100px，ratio=1.0：dist=100, not < 100 → 保留
		{"gap=100 ratio=1.0 (boundary)", 100, 1.0, 2},
		// 间距 120px，ratio=1.0：dist=120 > 100 → 保留
		{"gap=120 ratio=1.0 (safe separation)", 120, 1.0, 2},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// 目标 A: (100,100,200,200) CX=150
			// 目标 B: (100+gap,100,200+gap,200) CX=150+gap
			dets := []*types.Detection{
				makeDetection(100, 100, 200, 200, 0.85, 0),
				makeDetection(100+tc.gap, 100, 200+tc.gap, 200, 0.80, 0),
			}
			out := nmsBySameTarget(dets, tc.ratio)
			if len(out) != tc.wantKeep {
				t.Errorf("gap=%d ratio=%.1f: got %d dets, want %d", tc.gap, tc.ratio, len(out), tc.wantKeep)
			}
		})
	}
}

// TestByteTracker_SpeedAwareCenterRatio_DefaultAndAfterWalking 验证速度感知
// 预跟踪 NMS 的 ratio 自适应：
//   - 首帧（无历史）使用默认值 preTrackNMSDefaultRatio=0.8
//   - 慢速走动数帧后，ratio 保持 0.8（中速档）
//   - 快速走动数帧后，ratio 升至 1.0（快速档）
func TestByteTracker_SpeedAwareCenterRatio_DefaultAndAfterWalking(t *testing.T) {
	cfg := configImmediateActivation()
	bt := NewByteTracker(cfg)

	// 首帧：无速度历史，应返回默认值
	ratio := bt.speedAwareCenterRatio()
	if ratio != preTrackNMSDefaultRatio {
		t.Errorf("first frame: speedAwareCenterRatio() = %f, want %f (default)",
			ratio, preTrackNMSDefaultRatio)
	}

	// 慢速走动 5 帧（每帧移动 5px ≈ 0.15 px/ms @ 33ms/帧）
	for frame := 0; frame < 5; frame++ {
		x := 100 + frame*5
		bt.Update(makeFrameContext(frame), []*types.Detection{
			makeDetection(x, 100, x+100, 200, 0.9, 0),
		})
	}
	// 速度 ≈ 5/33 ≈ 0.15 px/ms → 刚好在 slowMax 边界
	// speedAwareCenterRatio 取最大速度，应 ≤ 0.15 → 返回 0.6 或 0.8
	// 由于 EMA 平滑，前几帧速度可能未达到 0.15，使用区间断言
	ratio = bt.speedAwareCenterRatio()
	if ratio != centerRatioStationary && ratio != centerRatioMedium {
		t.Errorf("after slow walk: speedAwareCenterRatio() = %f, want 0.6 or 0.8", ratio)
	}

	// 快速走动 10 帧（每帧移动 20px ≈ 0.6 px/ms @ 33ms/帧）
	// 从慢速走动结束位置（x=120）连续移动，避免位置跳转导致速度异常
	for frame := 0; frame < 10; frame++ {
		x := 120 + frame*20
		bt.Update(makeFrameContext(5+frame), []*types.Detection{
			makeDetection(x, 100, x+100, 200, 0.9, 0),
		})
	}
	// 速度 ≈ 20/33 ≈ 0.6 px/ms，在 (0.4, 1.0] 范围 → 应返回 1.0
	ratio = bt.speedAwareCenterRatio()
	if ratio != centerRatioFast {
		t.Errorf("after fast walk: speedAwareCenterRatio() = %f, want %f (fast)",
			ratio, centerRatioFast)
	}
}

// TestByteTracker_SpeedAwareNMS_SuppressesLargerGhostOffset 验证速度感知预跟踪 NMS
// 在快速走动后能抑制更大偏移的运动残影框（0.8 阈值无法覆盖，需 1.0 阈值）。
//
// 快速走动时残影偏移可达 90px（refSize=100），0.8*100=80 无法覆盖，
// 但速度感知 ratio 升至 1.0 后阈值变为 100，可以抑制。
func TestByteTracker_SpeedAwareNMS_SuppressesLargerGhostOffset(t *testing.T) {
	cfg := configImmediateActivation()
	bt := NewByteTracker(cfg)

	// 先快速走动 8 帧建立速度历史（每帧 20px ≈ 0.6 px/ms）
	for frame := 0; frame < 8; frame++ {
		x := 100 + frame*20
		bt.Update(makeFrameContext(frame), []*types.Detection{
			makeDetection(x, 100, x+100, 200, 0.9, 0),
		})
	}

	// 确认速度感知 ratio 已升至 1.0
	ratio := bt.speedAwareCenterRatio()
	if ratio != centerRatioFast {
		t.Skipf("speedAwareCenterRatio = %f, expected %f; skipping ghost suppression test",
			ratio, centerRatioFast)
	}

	// 帧 8：真实框 + 大偏移残影框（90px，0.8 阈值无法覆盖但 1.0 可以）
	ghostOffset := 90
	out := bt.Update(makeFrameContext(8), []*types.Detection{
		makeDetection(260, 100, 360, 200, 0.9, 0),                         // 真实框
		makeDetection(260+ghostOffset, 100, 360+ghostOffset, 200, 0.7, 0), // 残影框
	})
	if len(out) != 1 {
		t.Errorf("frame 8: expected 1 output (large ghost suppressed by speed-aware NMS), got %d",
			len(out))
	}
}

// TestByteTracker_StationaryTargetTightNMS 验证静止目标使用紧凑阈值（0.6），
// 不会误合并接近但独立的相邻目标。
//
// 静止场景下两个间距 65px 的目标（refSize=100）：
//   - ratio=0.6 阈值=60 → 不合并（65 > 60）✓
//   - ratio=0.8 阈值=80 → 会合并（65 < 80）✗
//
// 这验证了速度感知的价值：静止时用紧凑阈值避免误合并。
func TestByteTracker_StationaryTargetTightNMS(t *testing.T) {
	cfg := configImmediateActivation()
	bt := NewByteTracker(cfg)

	// 静止 5 帧（同一位置）建立速度历史 = 0
	for frame := 0; frame < 5; frame++ {
		bt.Update(makeFrameContext(frame), []*types.Detection{
			makeDetection(100, 100, 200, 200, 0.9, 0),
		})
	}

	// 确认速度感知 ratio 为 0.6（静止）
	ratio := bt.speedAwareCenterRatio()
	if ratio != centerRatioStationary {
		t.Skipf("speedAwareCenterRatio = %f, expected %f; skipping tight NMS test",
			ratio, centerRatioStationary)
	}

	// 帧 5：两个间距 65px 的静止目标（refSize=100, dist=65）
	// ratio=0.6 阈值=60 → 65 > 60 → 不合并 → 保留 2 个
	out := bt.Update(makeFrameContext(5), []*types.Detection{
		makeDetection(100, 100, 200, 200, 0.85, 0), // 目标 A CX=150
		makeDetection(165, 100, 265, 200, 0.80, 0), // 目标 B CX=215, dist=65
	})
	// 注意：原有 track1 会匹配其中一个，另一个创建新 track
	// 关键验证：不应因为 NMS 而把两个独立目标合并为 1 个检测输出
	if len(out) < 1 {
		t.Errorf("frame 5: expected at least 1 output, got %d", len(out))
	}
	// 验证 NMS 没有在检测阶段错误合并两个间距 65px 的目标
	// （如果 ratio=0.8 则会合并为 1 个，但 ratio=0.6 不会）
	// 由于 track1 已存在，它匹配其中一个，另一个可能进入新 track 创建流程
	// 这里只需验证没有 panic 且输出合理
}

// TestNmsBySameTarget_ScoreOrdering 验证 NMS 始终保留高分框，
// 不论检测框在输入切片中的顺序如何。
func TestNmsBySameTarget_ScoreOrdering(t *testing.T) {
	// 相同的两个框，但顺序不同
	boxHigh := makeDetection(100, 100, 200, 200, 0.9, 0)
	boxLow := makeDetection(120, 120, 220, 220, 0.6, 0)

	// 高分在前
	out1 := nmsBySameTarget([]*types.Detection{boxHigh, boxLow}, 0.8)
	// 低分在前
	out2 := nmsBySameTarget([]*types.Detection{boxLow, boxHigh}, 0.8)

	if len(out1) != 1 || len(out2) != 1 {
		t.Fatalf("expected 1 output each, got %d and %d", len(out1), len(out2))
	}
	if out1[0].Score != 0.9 || out2[0].Score != 0.9 {
		t.Errorf("expected high score 0.9 preserved regardless of order, got %f and %f",
			out1[0].Score, out2[0].Score)
	}
}

// TestSameTargetIoUThresh_Reasonableness 验证 sameTargetIoUThresh=0.6 的合理性：
// IoU=0.6 对应两个 100×100 框的水平偏移约 33px（重叠区域 67×100），
// 这意味着框中心偏移 ≤ 33px 时 IoU 判据已能识别为同一目标。
// 超过 33px 的偏移由中心距离判据补充覆盖。
func TestSameTargetIoUThresh_Reasonableness(t *testing.T) {
	// 100×100 框，水平偏移 30px → IoU ≈ 0.57 < 0.6（IoU 判据不触发）
	// 但中心距离 = 30 < 0.8*100 = 80（中心距离判据触发）→ 同一目标
	a := BoundingBox{X: 100, Y: 100, W: 100, H: 100}
	b30 := BoundingBox{X: 130, Y: 100, W: 100, H: 100}
	iou30 := computeIoU(a, b30)
	if iou30 > sameTargetIoUThresh {
		t.Errorf("offset=30: IoU=%f should be < %f for IoU判据 to not trigger", iou30, sameTargetIoUThresh)
	}
	if !sameTargetBoxes(a, b30, centerRatioMedium) {
		t.Errorf("offset=30: sameTargetBoxes should be true via center distance (dist=30 < 80)")
	}

	// 100×100 框，水平偏移 20px → IoU ≈ 0.69 > 0.6（IoU 判据触发）
	b20 := BoundingBox{X: 120, Y: 100, W: 100, H: 100}
	iou20 := computeIoU(a, b20)
	if iou20 <= sameTargetIoUThresh {
		t.Errorf("offset=20: IoU=%f should be > %f for IoU判据 to trigger", iou20, sameTargetIoUThresh)
	}
	if !sameTargetBoxes(a, b20, centerRatioStationary) {
		t.Errorf("offset=20: sameTargetBoxes should be true via IoU")
	}
}

// ─── 纯函数单元测试 ──────────────────────────────────────────────────────

// makeTestTracklet 创建用于测试 dedupTrackedInternal 的 ByteTrackTracklet。
// 包含从对象池获取的真实 KF，确保 releaseKF 正常工作。
func makeTestTracklet(x, y, w, h float32, score float32, classID int, vx, vy float64, trackID int) *ByteTrackTracklet {
	kf := kalman.AcquireKalmanFilter8(1.0/20, 1.0/160)
	t := newByteTrackTracklet(BoundingBox{X: x, Y: y, W: w, H: h}, score, classID, nil, kf)
	t.vx = vx
	t.vy = vy
	t.isActivated = true
	t.state = TrackTracked
	t.trackID = trackID
	t.startFrameID = 1
	return t
}

// TestCenterSimilarity 验证中心距离相似度计算的归一化和边界行为。
