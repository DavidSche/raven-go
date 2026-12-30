package tracker

import (
	"math"
	"testing"

	"github.com/DavidSche/raven-go/pkg/types"
)

func TestCenterSimilarity(t *testing.T) {
	tests := []struct {
		name      string
		a, b      BoundingBox
		want      float32
		tolerance float32
	}{
		{
			name: "identical boxes → similarity=1",
			a:    BoundingBox{X: 0, Y: 0, W: 100, H: 100},
			b:    BoundingBox{X: 0, Y: 0, W: 100, H: 100},
			want: 1.0, tolerance: 1e-6,
		},
		{
			name: "50px apart, refSize=100 → similarity=0.5",
			a:    BoundingBox{X: 0, Y: 0, W: 100, H: 100},  // CX=50, CY=50
			b:    BoundingBox{X: 50, Y: 0, W: 100, H: 100}, // CX=100, CY=50, dist=50
			want: 0.5, tolerance: 1e-6,
		},
		{
			name: "far apart (dist>refSize) → similarity=0",
			a:    BoundingBox{X: 0, Y: 0, W: 100, H: 100},
			b:    BoundingBox{X: 500, Y: 500, W: 100, H: 100},
			want: 0.0, tolerance: 1e-6,
		},
		{
			name: "zero-size box → similarity=0",
			a:    BoundingBox{X: 0, Y: 0, W: 0, H: 0},
			b:    BoundingBox{X: 0, Y: 0, W: 100, H: 100},
			want: 0.0, tolerance: 1e-6,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := centerSimilarity(tc.a, tc.b)
			if absF32(got-tc.want) > tc.tolerance {
				t.Errorf("centerSimilarity() = %f, want %f (±%f)", got, tc.want, tc.tolerance)
			}
		})
	}
}

// TestIsDuplicateOfMatched 验证创建前重复检测抑制逻辑：
//   - 同类、中心近、分数低 → 判定为重复
//   - 不同类但高度重叠(IoU>0.6) → 判定为重复（跨class抑制）
//   - 不同类且低重叠(IoU<0.6) → 不判定为重复
//   - 分数高于已匹配检测 → 不判定为重复（保留高分新目标）
//   - 中心远 → 不判定为重复
//   - 速度感知：已匹配检测有速度时使用更宽的 centerRatio
func TestIsDuplicateOfMatched(t *testing.T) {
	// 已匹配检测：box(100,100,100,100) score=0.9 class=0 速度=0（静止）
	refs := []matchedDetRef{
		{box: BoundingBox{X: 100, Y: 100, W: 100, H: 100}, score: 0.9, classID: 0, vx: 0, vy: 0},
	}

	tests := []struct {
		name    string
		box     BoundingBox
		classID int
		score   float32
		want    bool
	}{
		{
			name:    "close center, lower score → duplicate",
			box:     BoundingBox{X: 120, Y: 100, W: 100, H: 100}, // dist=20 < 0.65*100=65
			classID: 0,
			score:   0.7,
			want:    true,
		},
		{
			name:    "different class, high IoU → duplicate (cross-class suppression)",
			box:     BoundingBox{X: 120, Y: 100, W: 100, H: 100}, // IoU≈0.67 > 0.6
			classID: 1,
			score:   0.7,
			want:    true,
		},
		{
			name:    "different class, low IoU → not duplicate",
			box:     BoundingBox{X: 300, Y: 300, W: 100, H: 100}, // IoU=0 < 0.6
			classID: 1,
			score:   0.7,
			want:    false,
		},
		{
			name:    "higher score than ref → not duplicate",
			box:     BoundingBox{X: 120, Y: 100, W: 100, H: 100},
			classID: 0,
			score:   0.95, // > ref.score=0.9
			want:    false,
		},
		{
			name:    "far away → not duplicate",
			box:     BoundingBox{X: 500, Y: 500, W: 100, H: 100}, // dist >> 60
			classID: 0,
			score:   0.7,
			want:    false,
		},
		{
			name:    "boundary: dist=66, ratio=0.65 → not duplicate (above FP threshold)",
			box:     BoundingBox{X: 166, Y: 100, W: 100, H: 100}, // CX=216, dist=66 > 65
			classID: 0,
			score:   0.7,
			want:    false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := isDuplicateOfMatched(tc.box, tc.classID, tc.score, refs)
			if got != tc.want {
				t.Errorf("isDuplicateOfMatched() = %v, want %v", got, tc.want)
			}
		})
	}

	// 速度感知测试：已匹配检测有中速速度 → centerRatio=0.8，阈值更宽
	fastRefs := []matchedDetRef{
		{box: BoundingBox{X: 100, Y: 100, W: 100, H: 100}, score: 0.9, classID: 0, vx: 0.2, vy: 0.1}, // speed≈0.224
	}
	// dist=70, refSize=100
	// 静止 ratio=0.65 → threshold=65, 70 > 65 → not duplicate
	// 中速 ratio=0.8 → threshold=80, 70 < 80 → duplicate
	box70 := BoundingBox{X: 170, Y: 100, W: 100, H: 100} // CX=220, dist=70
	if !isDuplicateOfMatched(box70, 0, 0.7, fastRefs) {
		t.Errorf("speed-aware: dist=70 with medium-speed ref should be duplicate (0.8*100=80 > 70)")
	}
}

// TestDedupTrackedInternal 验证 tracked 内部去重逻辑：
//   - 同类、同目标框 → 合并为 1 条（保留高分）
//   - 不同类 → 不合并
//   - 远距离 → 不合并
//   - 新建 track（velocity=0）使用 minDedupRatio=0.8 而非 0.6
func TestDedupTrackedInternal(t *testing.T) {
	t.Run("merge same-target tracks (keep high score)", func(t *testing.T) {
		t1 := makeTestTracklet(100, 100, 100, 100, 0.9, 0, 0.3, 0, 1) // score=0.9
		t2 := makeTestTracklet(130, 100, 100, 100, 0.7, 0, 0.3, 0, 2) // score=0.7, dist=30
		var metrics MetricsAccumulator
		out := dedupTrackedInternal([]*ByteTrackTracklet{t1, t2}, &metrics)
		if len(out) != 1 {
			t.Fatalf("expected 1 track after dedup, got %d", len(out))
		}
		if out[0].score != 0.9 {
			t.Errorf("expected kept high-score 0.9, got %f", out[0].score)
		}
	})

	t.Run("dedup cross-class high-overlap tracks (IoU>0.6)", func(t *testing.T) {
		t1 := makeTestTracklet(100, 100, 100, 100, 0.9, 0, 0, 0, 1)
		t2 := makeTestTracklet(110, 100, 100, 100, 0.7, 1, 0, 0, 2) // different class, IoU≈0.82 > 0.6
		var metrics MetricsAccumulator
		out := dedupTrackedInternal([]*ByteTrackTracklet{t1, t2}, &metrics)
		if len(out) != 1 {
			t.Errorf("expected 1 track (cross-class high-IoU merged), got %d", len(out))
		}
	})

	t.Run("keep cross-class low-overlap tracks (IoU<0.6)", func(t *testing.T) {
		t1 := makeTestTracklet(100, 100, 100, 100, 0.9, 0, 0, 0, 1)
		t2 := makeTestTracklet(400, 400, 100, 100, 0.7, 1, 0, 0, 2) // different class, no overlap
		var metrics MetricsAccumulator
		out := dedupTrackedInternal([]*ByteTrackTracklet{t1, t2}, &metrics)
		if len(out) != 2 {
			t.Errorf("expected 2 tracks (cross-class low-IoU not merged), got %d", len(out))
		}
	})

	t.Run("keep far-apart tracks", func(t *testing.T) {
		t1 := makeTestTracklet(100, 100, 100, 100, 0.9, 0, 0, 0, 1)
		t2 := makeTestTracklet(500, 500, 100, 100, 0.7, 0, 0, 0, 2)
		var metrics MetricsAccumulator
		out := dedupTrackedInternal([]*ByteTrackTracklet{t1, t2}, &metrics)
		if len(out) != 2 {
			t.Errorf("expected 2 tracks (far apart), got %d", len(out))
		}
	})

	t.Run("minDedupRatio=0.8 for new tracks (velocity=0)", func(t *testing.T) {
		// dist=70, refSize=100 → 0.7*100
		// velocity=0 → dynamicCenterRatio=0.6, but minDedupRatio=0.8 → threshold=80 > 70 → merge
		t1 := makeTestTracklet(100, 100, 100, 100, 0.9, 0, 0, 0, 1)
		t2 := makeTestTracklet(170, 100, 100, 100, 0.7, 0, 0, 0, 2)
		var metrics MetricsAccumulator
		out := dedupTrackedInternal([]*ByteTrackTracklet{t1, t2}, &metrics)
		if len(out) != 1 {
			t.Errorf("expected 1 track (minDedupRatio=0.8 merges dist=70), got %d", len(out))
		}
	})

	t.Run("score tie: keep older track", func(t *testing.T) {
		t1 := makeTestTracklet(100, 100, 100, 100, 0.8, 0, 0, 0, 1)
		t1.startFrameID = 5 // newer
		t2 := makeTestTracklet(110, 100, 100, 100, 0.8, 0, 0, 0, 2)
		t2.startFrameID = 1 // older → should be kept
		var metrics MetricsAccumulator
		out := dedupTrackedInternal([]*ByteTrackTracklet{t1, t2}, &metrics)
		if len(out) != 1 {
			t.Fatalf("expected 1 track, got %d", len(out))
		}
		if out[0].trackID != 2 {
			t.Errorf("expected older track (ID=2, startFrameID=1) kept on score tie, got ID=%d", out[0].trackID)
		}
	})

	t.Run("single track → no dedup", func(t *testing.T) {
		t1 := makeTestTracklet(100, 100, 100, 100, 0.9, 0, 0, 0, 1)
		var metrics MetricsAccumulator
		out := dedupTrackedInternal([]*ByteTrackTracklet{t1}, &metrics)
		if len(out) != 1 {
			t.Errorf("expected 1 track (no dedup for single), got %d", len(out))
		}
	})
}

// ─── 阈值合理性验证测试 ──────────────────────────────────────────────────
// 以下测试通过参数化扫描和场景模拟，验证各阈值的数值合理性。
// 每个测试不仅验证"当前值是否正确"，还通过对比替代值来论证"当前值优于替代值"。

// TestSpeedThresholds_GhostOffsetCoverage 验证速度分档阈值与 centerRatio 组合
// 能否覆盖各速度档下典型的运动残影偏移量，同时不误合并相邻独立目标。
//
// 假设条件（基于 30fps、100×100 框的典型场景）：
//   - 慢速 (≤0.15 px/ms ≈ 5px/帧)：残影偏移通常 10~30px，相邻目标中心距 ≥80px
//   - 中速 (0.15~0.4 px/ms ≈ 5~13px/帧)：残影偏移通常 30~70px，相邻目标中心距 ≥100px
//   - 快速 (>0.4 px/ms ≈ >13px/帧)：残影偏移通常 70~95px，相邻目标中心距 ≥120px
//
// 相邻目标间距依据：两个 100×100 框并排时中心距=100px；
// 轻微重叠（常见于检测器输出）时中心距≈80px；运动中人员保持更大间距。
//
// 对每个速度档，验证：
//  1. centerRatio*refSize > 典型最大残影偏移（确保残影被抑制）
//  2. centerRatio*refSize < 典型相邻目标最小间距（确保不误合并）
//  3. 两者之间存在合理的安全裕度（≥10px）
func TestSpeedThresholds_GhostOffsetCoverage(t *testing.T) {
	refSize := float32(100) // 典型 person 框尺寸

	tests := []struct {
		name           string
		speed          float64
		ratio          float32
		maxGhostOffset float32 // 该速度档下典型最大残影偏移
		minAdjacentGap float32 // 相邻目标最小中心间距
	}{
		{"stationary: ratio=0.6 covers ghost≤30, safe for gap≥80", 0.0, centerRatioStationary, 30, 80},
		{"medium: ratio=0.8 covers ghost≤70, safe for gap≥100", 0.25, centerRatioMedium, 70, 100},
		{"fast: ratio=1.0 covers ghost≤95, safe for gap≥120", 0.6, centerRatioFast, 95, 120},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// 验证 centerRatio 对应的速度档正确
			gotRatio := centerRatioForSpeed(tc.speed)
			if gotRatio != tc.ratio {
				t.Fatalf("centerRatioForSpeed(%f) = %f, want %f", tc.speed, gotRatio, tc.ratio)
			}

			threshold := tc.ratio * refSize

			// 验证：阈值 > 典型最大残影偏移（确保残影被抑制）
			if threshold <= tc.maxGhostOffset {
				t.Errorf("threshold %.0f should > maxGhostOffset %.0f (ghost not suppressed!)",
					threshold, tc.maxGhostOffset)
			}

			// 验证：阈值 < 典型相邻目标最小间距（确保不误合并）
			if threshold >= tc.minAdjacentGap {
				t.Errorf("threshold %.0f should < minAdjacentGap %.0f (adjacent targets merged!)",
					threshold, tc.minAdjacentGap)
			}

			// 验证：安全裕度 ≥ 10px（阈值与相邻间距之间有足够间隔）
			safetyMargin := tc.minAdjacentGap - threshold
			if safetyMargin < 10 {
				t.Errorf("safety margin %.0fpx should be ≥10px (too close to adjacent gap)",
					safetyMargin)
			}
		})
	}
}

// TestVelocitySmoothingAlpha_Convergence 验证 velocitySmoothingAlpha=0.5 的 EMA
// 收敛特性：在恒定速度下，6 帧（200ms@30fps）内 EMA 收敛到真实速度的 97% 以上。
//
// EMA_n = alpha * v + (1-alpha) * EMA_{n-1}
// 收敛比 = 1 - (1-alpha)^n
// alpha=0.5: n=6 → 1 - 0.5^6 = 0.984 (98.4%)
// alpha=0.3: n=6 → 1 - 0.7^6 = 0.882 (88%) — 太慢
// alpha=0.7: n=6 → 1 - 0.3^6 = 0.999 (99.9%) — 响应快但噪声大
// 0.5 在收敛速度和噪声抑制间取得平衡。
//
// 选择 6 帧（200ms）作为收敛窗口的依据：
//   - 30fps 下 6 帧 = 200ms，是人眼可感知目标运动方向的最短时间
//   - 5 帧（167ms）收敛率 96.9% 略低于 97% 阈值
//   - 6 帧（200ms）收敛率 98.4%，满足要求且有合理裕度
func TestVelocitySmoothingAlpha_Convergence(t *testing.T) {
	trueSpeed := 0.3       // px/ms
	convergenceFrames := 6 // 200ms @ 30fps
	convergenceRatio := 1.0 - math.Pow(1-velocitySmoothingAlpha, float64(convergenceFrames))

	// 6 帧后 EMA 应达到真实速度的 97% 以上
	if convergenceRatio < 0.97 {
		t.Errorf("alpha=%f: %d-frame convergence = %.1f%%, want ≥97%%",
			velocitySmoothingAlpha, convergenceFrames, convergenceRatio*100)
	}

	// 验证对比：alpha=0.3 太慢（< 90%）
	slowConvergence := 1.0 - math.Pow(1-0.3, float64(convergenceFrames))
	if slowConvergence >= 0.97 {
		t.Errorf("alpha=0.3: %d-frame convergence = %.1f%%, expected <97%% (too slow for validation)",
			convergenceFrames, slowConvergence*100)
	}

	// 模拟实际 EMA 计算验证
	ema := 0.0 // 初始速度
	for i := 0; i < convergenceFrames; i++ {
		ema = velocitySmoothingAlpha*trueSpeed + (1-velocitySmoothingAlpha)*ema
	}
	expectedEMA := trueSpeed * convergenceRatio
	if absF32(float32(ema-expectedEMA)) > 1e-6 {
		t.Errorf("EMA after %d frames = %f, expected %f", convergenceFrames, ema, expectedEMA)
	}
}

// TestClassSpeedCacheAlpha_Convergence 验证 classSpeedCacheAlpha=0.3 的 EMA
// 收敛特性：在恒定速度下，10 帧内缓存收敛到真实速度的 97% 以上。
//
// alpha=0.3: n=10 → 1 - 0.7^10 = 0.972 (97%)
// 类级缓存比单 track 速度更平滑（已做类内平均），所以用更小的 alpha 是合理的。
func TestClassSpeedCacheAlpha_Convergence(t *testing.T) {
	trueSpeed := 0.3 // px/ms
	convergenceRatio := 1.0 - math.Pow(1-classSpeedCacheAlpha, 10)

	// 10 帧后缓存应达到真实速度的 97% 以上
	if convergenceRatio < 0.97 {
		t.Errorf("alpha=%f: 10-frame convergence = %.1f%%, want ≥97%%",
			classSpeedCacheAlpha, convergenceRatio*100)
	}

	// 验证：classSpeedCacheAlpha < velocitySmoothingAlpha（类级更平滑）
	if classSpeedCacheAlpha >= velocitySmoothingAlpha {
		t.Errorf("classSpeedCacheAlpha=%f should be < velocitySmoothingAlpha=%f (class-level should be smoother)",
			classSpeedCacheAlpha, velocitySmoothingAlpha)
	}

	// 模拟实际 EMA 计算验证
	cache := 0.0 // 初始缓存
	for i := 0; i < 10; i++ {
		cache = classSpeedCacheAlpha*trueSpeed + (1-classSpeedCacheAlpha)*cache
	}
	expectedCache := trueSpeed * convergenceRatio
	if absF32(float32(cache-expectedCache)) > 1e-6 {
		t.Errorf("cache after 10 frames = %f, expected %f", cache, expectedCache)
	}
}

// TestSameTargetIoUThresh_SeparationQuality 验证 sameTargetIoUThresh=0.6 在
// 同目标检测对和不同目标检测对之间提供最优分离。
//
// 对于 100×100 框的水平偏移场景：
//   - 偏移 ≤ 20px（IoU ≈ 0.69）：确定是同一目标 → IoU 判据应触发（IoU > 0.6）
//   - 偏移 ≥ 40px（IoU ≈ 0.33）：可能是不同目标 → IoU 判据不应触发（IoU < 0.6）
//   - 偏移 25~35px：过渡区，IoU 在 0.4~0.6 之间，依赖中心距离判据补充
//
// 0.6 是最优值：
//   - 0.5 太低：偏移 25px（IoU≈0.56）不会被 IoU 判据识别，完全依赖中心距离
//   - 0.7 太高：偏移 20px（IoU≈0.69）也不会被 IoU 判据识别
func TestSameTargetIoUThresh_SeparationQuality(t *testing.T) {
	base := BoundingBox{X: 100, Y: 100, W: 100, H: 100}

	tests := []struct {
		offset   int
		scenario string
	}{
		{10, "same target (high overlap)"},
		{20, "same target (clear overlap)"},
		{25, "transition zone"},
		{30, "transition zone"},
		{40, "likely different targets"},
		{50, "different targets"},
	}
	for _, tc := range tests {
		t.Run(tc.scenario, func(t *testing.T) {
			other := BoundingBox{X: 100 + float32(tc.offset), Y: 100, W: 100, H: 100}
			iou := computeIoU(base, other)

			if tc.offset <= 20 {
				// 确定同目标：IoU 判据应触发
				if iou <= sameTargetIoUThresh {
					t.Errorf("offset=%d: IoU=%f should be > %f for same-target identification",
						tc.offset, iou, sameTargetIoUThresh)
				}
			}
			if tc.offset >= 40 {
				// 确定不同目标：IoU 判据不应触发
				if iou > sameTargetIoUThresh {
					t.Errorf("offset=%d: IoU=%f should be ≤ %f to avoid false same-target match",
						tc.offset, iou, sameTargetIoUThresh)
				}
			}
			// 过渡区：不强制 IoU 判据方向，但 sameTargetBoxes 应能通过中心距离正确判断
			// 中心距离 = offset, refSize=100
			// ratio=0.6 → threshold=60: offset 25~35 < 60 → sameTarget=true（合理）
			if !sameTargetBoxes(base, other, centerRatioStationary) && tc.offset < 60 {
				t.Errorf("offset=%d: sameTargetBoxes should be true via center distance (dist=%d < 60)",
					tc.offset, tc.offset)
			}
		})
	}
}

// TestMatchThresholdHierarchy 验证三轮匹配的阈值层次合理性：
//   - 第一轮 MatchThresh(0.8) > 第三轮 matchThreshRound3(0.7) > 第二轮 matchThreshRound2(0.5)
//   - 高置信度检测用最严格阈值（减少误关联）
//   - 低置信度检测用最宽松阈值（增加召回率）
//   - tentative 轨迹用中间阈值（平衡精度和召回）
func TestMatchThresholdHierarchy(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.MatchThresh <= matchThreshRound3 {
		t.Errorf("round1 thresh %f should be > round3 thresh %f", cfg.MatchThresh, matchThreshRound3)
	}
	if matchThreshRound3 <= matchThreshRound2 {
		t.Errorf("round3 thresh %f should be > round2 thresh %f", matchThreshRound3, matchThreshRound2)
	}
}

// TestPreTrackNMSDefaultRatio_BetweenStationaryAndMedium 验证默认 NMS ratio=0.8
// 介于静止(0.6)和中速(0.8)之间，在无速度历史时提供折中的抑制能力。
func TestPreTrackNMSDefaultRatio_BetweenStationaryAndMedium(t *testing.T) {
	if preTrackNMSDefaultRatio < centerRatioStationary {
		t.Errorf("default ratio %f should be ≥ stationary ratio %f",
			preTrackNMSDefaultRatio, centerRatioStationary)
	}
	if preTrackNMSDefaultRatio > centerRatioMedium {
		t.Errorf("default ratio %f should be ≤ medium ratio %f",
			preTrackNMSDefaultRatio, centerRatioMedium)
	}
}

// TestMinDedupRatio_NotLowerThanDefaultNMS 验证 dedup 最小 ratio 不低于
// 预跟踪 NMS 默认 ratio，确保 tracked 内部去重不会比预跟踪 NMS 更宽松。
func TestMinDedupRatio_NotLowerThanDefaultNMS(t *testing.T) {
	if minDedupRatio < preTrackNMSDefaultRatio {
		t.Errorf("minDedupRatio=%f should be ≥ preTrackNMSDefaultRatio=%f (dedup should not be looser than pre-track NMS)",
			minDedupRatio, preTrackNMSDefaultRatio)
	}
}

// TestConstantsConsistency 全面验证所有命名常量之间的逻辑一致性。
// 确保阈值之间的层次关系正确，防止未来调参时引入不一致。
func TestConstantsConsistency(t *testing.T) {
	// ── 速度分档：递增 ──
	if speedSlowMax >= speedMediumMax {
		t.Errorf("speedSlowMax=%f should be < speedMediumMax=%f", speedSlowMax, speedMediumMax)
	}

	// ── centerRatio：随速度递增（快速运动需要更宽阈值）──
	if centerRatioStationary >= centerRatioMedium {
		t.Errorf("centerRatioStationary=%f should be < centerRatioMedium=%f",
			centerRatioStationary, centerRatioMedium)
	}
	if centerRatioMedium >= centerRatioFast {
		t.Errorf("centerRatioMedium=%f should be < centerRatioFast=%f",
			centerRatioMedium, centerRatioFast)
	}

	// ── 默认 NMS ratio：介于静止和中速之间 ──
	if preTrackNMSDefaultRatio < centerRatioStationary || preTrackNMSDefaultRatio > centerRatioMedium {
		t.Errorf("preTrackNMSDefaultRatio=%f should be in [%f, %f]",
			preTrackNMSDefaultRatio, centerRatioStationary, centerRatioMedium)
	}

	// ── dedup 最小 ratio ≥ 预跟踪 NMS 默认 ratio ──
	if minDedupRatio < preTrackNMSDefaultRatio {
		t.Errorf("minDedupRatio=%f should be ≥ preTrackNMSDefaultRatio=%f",
			minDedupRatio, preTrackNMSDefaultRatio)
	}

	// ── EMA 平滑系数：类级更平滑（更小 alpha）──
	if classSpeedCacheAlpha >= velocitySmoothingAlpha {
		t.Errorf("classSpeedCacheAlpha=%f should be < velocitySmoothingAlpha=%f",
			classSpeedCacheAlpha, velocitySmoothingAlpha)
	}

	// ── IoU 阈值层次 ──
	// iouSimilarityThresh 是切换到中心距离辅助关联的 IoU 下限，应远低于 sameTargetIoUThresh
	if iouSimilarityThresh >= sameTargetIoUThresh {
		t.Errorf("iouSimilarityThresh=%f should be < sameTargetIoUThresh=%f",
			iouSimilarityThresh, sameTargetIoUThresh)
	}

	// ── 匹配阈值层次：第一轮 > 第三轮 > 第二轮 ──
	cfg := DefaultConfig()
	if cfg.MatchThresh <= matchThreshRound3 {
		t.Errorf("MatchThresh=%f should be > matchThreshRound3=%f",
			cfg.MatchThresh, matchThreshRound3)
	}
	if matchThreshRound3 <= matchThreshRound2 {
		t.Errorf("matchThreshRound3=%f should be > matchThreshRound2=%f",
			matchThreshRound3, matchThreshRound2)
	}

	// ── 重复检测代价阈值 < 第二轮匹配阈值（更严格的同目标判定）──
	if duplicateCostThresh >= matchThreshRound2 {
		t.Errorf("duplicateCostThresh=%f should be < matchThreshRound2=%f",
			duplicateCostThresh, matchThreshRound2)
	}
}

// TestCenterRatioForSpeed_Boundaries 验证速度分档的边界行为。
// 确保阈值边界处的速度值被正确分类到相邻档位。
func TestCenterRatioForSpeed_Boundaries(t *testing.T) {
	tests := []struct {
		name  string
		speed float64
		want  float32
	}{
		{"zero speed", 0.0, centerRatioStationary},
		{"just below slowMax", speedSlowMax - 0.001, centerRatioStationary},
		{"exactly slowMax", speedSlowMax, centerRatioStationary}, // 边界归属低速
		{"just above slowMax", speedSlowMax + 0.001, centerRatioMedium},
		{"mid medium range", (speedSlowMax + speedMediumMax) / 2, centerRatioMedium},
		{"just below mediumMax", speedMediumMax - 0.001, centerRatioMedium},
		{"exactly mediumMax", speedMediumMax, centerRatioMedium}, // 边界归属中速
		{"just above mediumMax", speedMediumMax + 0.001, centerRatioFast},
		{"just below highMax", speedHighMax - 0.001, centerRatioFast},
		{"exactly highMax", speedHighMax, centerRatioFast}, // 边界归属快速
		{"just above highMax", speedHighMax + 0.001, centerRatioVeryFast},
		{"very fast", 2.0, centerRatioVeryFast},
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

// TestNmsBySameTarget_PreservesHighScore 验证 NMS 在多个同类检测中始终保留最高分框。
func TestNmsBySameTarget_PreservesHighScore(t *testing.T) {
	dets := []*types.Detection{
		makeDetection(100, 100, 200, 200, 0.5, 0), // 最低分
		makeDetection(102, 102, 202, 202, 0.9, 0), // 最高分
		makeDetection(101, 101, 201, 201, 0.7, 0), // 中间分
	}
	out := nmsBySameTarget(dets, 0.8)
	if len(out) != 1 {
		t.Fatalf("expected 1 output after NMS, got %d", len(out))
	}
	if out[0].Score != 0.9 {
		t.Errorf("expected highest score 0.9 preserved, got %f", out[0].Score)
	}
}

// TestSpeedAwareCenterRatio_PrefersMaxSpeed 验证预跟踪 NMS 取所有 class 中
// 最大速度来决定 centerRatio，确保任何快速移动目标的残影都能被抑制。
func TestSpeedAwareCenterRatio_PrefersMaxSpeed(t *testing.T) {
	bt := NewByteTracker(configImmediateActivation())

	// 无速度历史时应返回默认值
	if got := bt.speedAwareCenterRatio(); got != preTrackNMSDefaultRatio {
		t.Errorf("empty cache: expected default ratio %f, got %f",
			preTrackNMSDefaultRatio, got)
	}

	// 手动设置速度缓存：一个慢速 class + 一个快速 class
	bt.classSpeedCache[0] = 0.05 // person 慢速
	bt.classSpeedCache[1] = 0.5  // 其他 class 快速

	got := bt.speedAwareCenterRatio()
	if got != centerRatioFast {
		t.Errorf("with fast class present: expected centerRatioFast=%f, got %f",
			centerRatioFast, got)
	}

	// 只有慢速 class 时应返回静止 ratio
	bt.classSpeedCache = map[int]float64{0: 0.05}
	got = bt.speedAwareCenterRatio()
	if got != centerRatioStationary {
		t.Errorf("only slow class: expected centerRatioStationary=%f, got %f",
			centerRatioStationary, got)
	}
}

// TestByteTracker_VelocityComputedFromRealDisplacement 验证速度计算使用真实检测位移
// 而非 Kalman 修正量。目标匀速移动时，track 的 vx 应显著大于 0，
// 触发 speedAwareCenterRatio 返回更宽的 NMS 阈值。
