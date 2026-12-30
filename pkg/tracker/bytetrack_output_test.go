package tracker

import (
	"math"
	"sync"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/pkg/types"
)

func TestByteTracker_VelocityComputedFromRealDisplacement(t *testing.T) {
	cfg := configImmediateActivation()
	bt := NewByteTracker(cfg)

	// 模拟 8 帧匀速右移（每帧 20px，30fps → 速度≈0.6 px/ms > speedMediumMax=0.4）
	for frame := 0; frame < 8; frame++ {
		x := 100 + frame*20
		bt.Update(makeFrameContext(frame), []*types.Detection{
			makeDetection(x, 100, x+100, 200, 0.9, 0),
		})
	}

	// 检查 track 速度：snapshot.VX 应显著大于 0
	snap := bt.Snapshot()
	if len(snap.Active) != 1 {
		t.Fatalf("expected 1 active track, got %d", len(snap.Active))
	}
	vx := snap.Active[0].VX
	speed := math.Sqrt(vx*vx + snap.Active[0].VY*snap.Active[0].VY)
	if speed <= speedSlowMax {
		t.Errorf("walking target speed=%f should be > speedSlowMax=%f (velocity bug: using Kalman correction instead of real displacement)",
			speed, speedSlowMax)
	}

	// 速度应触发中速或快速 centerRatio
	ratio := centerRatioForSpeed(speed)
	if ratio <= centerRatioStationary {
		t.Errorf("walking target ratio=%f should be > centerRatioStationary=%f (speed-aware NMS not engaging)",
			ratio, centerRatioStationary)
	}

	// 预跟踪 NMS 的 centerRatio 应反映运动状态（不再是默认值 0.8 或静止值 0.6）
	nmsRatio := bt.speedAwareCenterRatio()
	if nmsRatio <= centerRatioStationary {
		t.Errorf("speedAwareCenterRatio=%f should be > centerRatioStationary=%f after walking",
			nmsRatio, centerRatioStationary)
	}
}

// TestByteTracker_OutputUsesKalmanSmoothedBox 验证输出框使用 Kalman 平滑后的位置
// 而非原始检测框。当检测框位置有噪声抖动时，输出框应比原始检测更平滑。
func TestByteTracker_OutputUsesKalmanSmoothedBox(t *testing.T) {
	cfg := configImmediateActivation()
	bt := NewByteTracker(cfg)

	// 帧 0：创建 track
	bt.Update(makeFrameContext(0), []*types.Detection{
		makeDetection(100, 100, 200, 200, 0.9, 0),
	})

	// 帧 1：检测框位置有 10px 噪声偏移
	out := bt.Update(makeFrameContext(1), []*types.Detection{
		makeDetection(110, 100, 210, 200, 0.9, 0), // X 偏移 10px
	})
	if len(out) != 1 {
		t.Fatalf("expected 1 output, got %d", len(out))
	}

	// Kalman 平滑框应在原始位置(100)和检测位置(110)之间，
	// 而非完全等于检测位置(110)。
	outX1 := float32(out[0].Box.Min.X)
	if outX1 >= 110 {
		t.Errorf("output X1=%f should be < 110 (Kalman smoothed, not raw detection 110)",
			outX1)
	}
	if outX1 < 100 {
		t.Errorf("output X1=%f should be >= 100 (Kalman should not undershoot prediction)",
			outX1)
	}
}

// TestByteTracker_VelocitySkippedOnFirstFrame 验证首帧（prevPTS=0）跳过速度计算。
// 首帧不应产生非零速度。
func TestByteTracker_VelocitySkippedOnFirstFrame(t *testing.T) {
	cfg := configImmediateActivation()
	bt := NewByteTracker(cfg)

	bt.Update(makeFrameContext(0), []*types.Detection{
		makeDetection(100, 100, 200, 200, 0.9, 0),
	})

	snap := bt.Snapshot()
	if len(snap.Active) != 1 {
		t.Fatalf("expected 1 active track, got %d", len(snap.Active))
	}
	if snap.Active[0].VX != 0 || snap.Active[0].VY != 0 {
		t.Errorf("first frame velocity should be 0, got vx=%f vy=%f",
			snap.Active[0].VX, snap.Active[0].VY)
	}
}

// TestByteTracker_VelocitySkippedAfterReactivation 验证重激活后首帧跳过速度计算。
// 重激活前的 lastPTS 已过期，不应用于计算速度。
func TestByteTracker_VelocitySkippedAfterReactivation(t *testing.T) {
	cfg := configImmediateActivation()
	cfg.FrameRate = 30
	cfg.TrackBuffer = 5 // 足够长的 lost 缓冲，允许重激活
	bt := NewByteTracker(cfg)

	// 帧 0-2：创建并保持 track，积累速度
	for i := 0; i < 3; i++ {
		bt.Update(makeFrameContext(i), []*types.Detection{
			makeDetection(100+i*20, 100, 200+i*20, 200, 0.9, 0),
		})
	}

	// 帧 3-4：目标消失，track 进入 lost
	bt.Update(makeFrameContext(3), nil)
	bt.Update(makeFrameContext(4), nil)

	// 帧 5：目标在远处重新出现（模拟重激活）
	out := bt.Update(makeFrameContext(5), []*types.Detection{
		makeDetection(300, 100, 400, 200, 0.9, 0),
	})
	if len(out) != 1 {
		t.Fatalf("expected 1 output after reactivation, got %d", len(out))
	}

	// 重激活后速度应被重置为 0（lastPTS=0 → updateVelocity 跳过）
	snap := bt.Snapshot()
	if len(snap.Active) != 1 {
		t.Fatalf("expected 1 active track, got %d", len(snap.Active))
	}
	if snap.Active[0].VX != 0 || snap.Active[0].VY != 0 {
		t.Errorf("velocity after reactivation should be 0 (prevPTS=0 guard), got vx=%f vy=%f",
			snap.Active[0].VX, snap.Active[0].VY)
	}
}

// ─── 速度自适应输出混合测试 ──────────────────────────────────────────────────

// TestSpeedAdaptiveBlendAlpha 验证速度自适应混合系数的分段单调递增特性。
// 低速时 α 小（偏好 Kalman 平滑），高速时 α 大（偏好检测响应），
// 超高速时 α 接近 1（几乎纯检测，因 Kalman 严重滞后）。
func TestSpeedAdaptiveBlendAlpha(t *testing.T) {
	// 静止速度 → 最低 α
	alpha0 := speedAdaptiveBlendAlpha(0)
	if alpha0 != outputBlendAlphaLow {
		t.Errorf("speed=0: alpha=%f, want %f", alpha0, outputBlendAlphaLow)
	}

	// 慢速边界 → 仍是最低 α
	alphaSlow := speedAdaptiveBlendAlpha(outputBlendSpeedLow)
	if alphaSlow != outputBlendAlphaLow {
		t.Errorf("speed=%f: alpha=%f, want %f", outputBlendSpeedLow, alphaSlow, outputBlendAlphaLow)
	}

	// 高速边界 → 高速 α
	alphaFast := speedAdaptiveBlendAlpha(outputBlendSpeedHigh)
	if alphaFast != outputBlendAlphaHigh {
		t.Errorf("speed=%f: alpha=%f, want %f", outputBlendSpeedHigh, alphaFast, outputBlendAlphaHigh)
	}

	// 超高速边界 → 超高速 α
	alphaVeryFast := speedAdaptiveBlendAlpha(outputBlendSpeedVeryHigh)
	if alphaVeryFast != outputBlendAlphaVeryHigh {
		t.Errorf("speed=%f: alpha=%f, want %f", outputBlendSpeedVeryHigh, alphaVeryFast, outputBlendAlphaVeryHigh)
	}

	// 远超超高速 → 仍是超高速 α（截断）
	alphaSuperFast := speedAdaptiveBlendAlpha(outputBlendSpeedVeryHigh * 3)
	if alphaSuperFast != outputBlendAlphaVeryHigh {
		t.Errorf("speed=%f: alpha=%f, want %f (capped)", outputBlendSpeedVeryHigh*3, alphaSuperFast, outputBlendAlphaVeryHigh)
	}

	// 中速 → 介于低速和高速之间
	midSpeed := (outputBlendSpeedLow + outputBlendSpeedHigh) / 2
	alphaMid := speedAdaptiveBlendAlpha(midSpeed)
	if alphaMid <= outputBlendAlphaLow || alphaMid >= outputBlendAlphaHigh {
		t.Errorf("mid speed=%f: alpha=%f should be in (%f, %f)",
			midSpeed, alphaMid, outputBlendAlphaLow, outputBlendAlphaHigh)
	}

	// 高速到超高速之间 → 介于高速和超高速之间
	midHighSpeed := (outputBlendSpeedHigh + outputBlendSpeedVeryHigh) / 2
	alphaMidHigh := speedAdaptiveBlendAlpha(midHighSpeed)
	if alphaMidHigh <= outputBlendAlphaHigh || alphaMidHigh >= outputBlendAlphaVeryHigh {
		t.Errorf("mid-high speed=%f: alpha=%f should be in (%f, %f)",
			midHighSpeed, alphaMidHigh, outputBlendAlphaHigh, outputBlendAlphaVeryHigh)
	}

	// 单调递增验证（覆盖低速到超高速全范围）
	prev := outputBlendAlphaLow
	for s := outputBlendSpeedLow; s <= outputBlendSpeedVeryHigh; s += 0.01 {
		a := speedAdaptiveBlendAlpha(s)
		if a < prev-1e-6 {
			t.Errorf("alpha not monotonically increasing: speed=%f alpha=%f < prev=%f", s, a, prev)
		}
		prev = a
	}
}

// TestBlendBoxes 验证 BoundingBox 线性混合的正确性。
func TestBlendBoxes(t *testing.T) {
	kalman := BoundingBox{X: 100, Y: 100, W: 50, H: 50}
	det := BoundingBox{X: 200, Y: 200, W: 60, H: 60}

	// α=0 → 纯 Kalman
	out0 := blendBoxes(kalman, det, 0)
	if out0 != kalman {
		t.Errorf("alpha=0: got %v, want %v", out0, kalman)
	}

	// α=1 → 纯检测
	out1 := blendBoxes(kalman, det, 1)
	if out1 != det {
		t.Errorf("alpha=1: got %v, want %v", out1, det)
	}

	// α=0.5 → 中点
	outMid := blendBoxes(kalman, det, 0.5)
	wantMid := BoundingBox{X: 150, Y: 150, W: 55, H: 55}
	if outMid != wantMid {
		t.Errorf("alpha=0.5: got %v, want %v", outMid, wantMid)
	}
}

// TestByteTracker_OutputBlendReducesLagForMovingTarget 验证速度自适应混合
// 在加速阶段（从静止到走动）输出框比纯 Kalman 框更接近检测框（减少滞后）。
// Kalman 速度从 0 收敛需要多帧，此期间预测位置落后 → 纯 Kalman 输出有明显滞后。
func TestByteTracker_OutputBlendReducesLagForMovingTarget(t *testing.T) {
	cfg := configImmediateActivation()
	bt := NewByteTracker(cfg)

	// 帧 0-1：目标静止，Kalman 速度 = 0
	for frame := 0; frame < 2; frame++ {
		bt.Update(makeFrameContext(frame), []*types.Detection{
			makeDetection(100, 100, 200, 200, 0.9, 0),
		})
	}

	// 帧 2-4：目标突然开始走动（每帧 20px），Kalman 速度尚未收敛
	// 此时纯 Kalman 预测位置 = 上一帧位置 + 旧速度(≈0) * dt ≈ 上一帧位置
	// 检测位置已移动 20-60px，Kalman 修正后仍落后
	var maxBlendAdvantage float64
	for frame := 2; frame <= 4; frame++ {
		x := 100 + (frame-1)*20 // frame2: 120, frame3: 140, frame4: 160
		out := bt.Update(makeFrameContext(frame), []*types.Detection{
			makeDetection(x, 100, x+100, 200, 0.9, 0),
		})

		if len(out) != 1 {
			continue
		}

		snap := bt.Snapshot()
		if len(snap.Active) != 1 {
			continue
		}

		detX := float64(x)
		// 输出框经过 ToTypesBox().ToRect() 转为 int，比较中心点更准确
		outCX := float64(out[0].Box.Min.X+out[0].Box.Max.X) / 2
		detCX := detX + 50 // 检测框中心
		kalmanCX := float64(snap.Active[0].Box.CX())

		lagOut := math.Abs(outCX - detCX)
		lagKalman := math.Abs(kalmanCX - detCX)
		advantage := lagKalman - lagOut
		if advantage > maxBlendAdvantage {
			maxBlendAdvantage = advantage
		}
	}

	// 在加速阶段，混合输出应比纯 Kalman 更接近检测框（至少有一帧明显减少滞后）
	if maxBlendAdvantage <= 0.5 {
		t.Errorf("blend should reduce lag during acceleration phase: maxAdvantage=%f px (should be > 0.5)",
			maxBlendAdvantage)
	}
}

// TestByteTracker_OutputBlendPreservesSmoothnessForStaticTarget 验证低速时
// 输出框仍以 Kalman 平滑为主，不会因引入检测框权重而明显抖动。
func TestByteTracker_OutputBlendPreservesSmoothnessForStaticTarget(t *testing.T) {
	cfg := configImmediateActivation()
	bt := NewByteTracker(cfg)

	// 模拟 8 帧静止目标（位置不变），但检测器有 ±2px 抖动
	var outputs []float32
	for frame := 0; frame < 8; frame++ {
		jitter := float32((frame%2)*2 - 1) // -1, +1, -1, +1...
		x := 100 + int(jitter)
		out := bt.Update(makeFrameContext(frame), []*types.Detection{
			makeDetection(x, 100, x+100, 200, 0.9, 0),
		})
		if len(out) == 1 {
			outputs = append(outputs, float32(out[0].Box.Min.X))
		}
	}

	if len(outputs) < 4 {
		t.Fatal("expected at least 4 outputs")
	}

	// 低速时 α=0.1（90% Kalman），输出抖动应远小于检测器抖动（±1px）
	// 计算输出位置的峰峰值
	minX, maxX := outputs[0], outputs[0]
	for _, x := range outputs[2:] { // 跳过前两帧（初始化阶段）
		if x < minX {
			minX = x
		}
		if x > maxX {
			maxX = x
		}
	}
	peakToPeak := maxX - minX
	// 检测器抖动峰峰值 = 2px，Kalman 混合后应显著小于 2px
	if peakToPeak > 1.5 {
		t.Errorf("static target output jitter too large: peakToPeak=%f (should be < 1.5 with alpha=0.1)",
			peakToPeak)
	}
}

// TestOutputBlendConstants 验证速度自适应混合常量的合理性。
func TestOutputBlendConstants(t *testing.T) {
	// α 值范围合理
	if outputBlendAlphaLow < 0 || outputBlendAlphaLow > 0.3 {
		t.Errorf("outputBlendAlphaLow=%f should be in [0, 0.3] (low speed prefers Kalman)",
			outputBlendAlphaLow)
	}
	if outputBlendAlphaHigh < 0.7 || outputBlendAlphaHigh > 1.0 {
		t.Errorf("outputBlendAlphaHigh=%f should be in [0.7, 1.0] (high speed prefers detection)",
			outputBlendAlphaHigh)
	}
	if outputBlendAlphaLow >= outputBlendAlphaHigh {
		t.Errorf("outputBlendAlphaLow=%f should be < outputBlendAlphaHigh=%f",
			outputBlendAlphaLow, outputBlendAlphaHigh)
	}
	// 速度阈值与 NMS 分档对齐
	if outputBlendSpeedLow != speedSlowMax {
		t.Errorf("outputBlendSpeedLow=%f should equal speedSlowMax=%f",
			outputBlendSpeedLow, speedSlowMax)
	}
	if outputBlendSpeedHigh != speedMediumMax {
		t.Errorf("outputBlendSpeedHigh=%f should equal speedMediumMax=%f",
			outputBlendSpeedHigh, speedMediumMax)
	}
}

// ─── 1001 通道冻结事故回归测试 ────────────────────────────────────────────────
// 事故根因：Update 的无锁匹配窗口期间，并发 Reset() 对 pool 中 tracklet 执行
// releaseKF() 置 kf=nil，随后 reActivate/update/predict 对 nil kf 解引用触发 panic；
// 且持锁区间无 defer，panic 后 bt.mu 永久不释放 → worker 阻塞、画面静止、停止通道卡死。
// 修复：Update 合并为单临界区 + defer；reActivate/predict/update 加 nil kf 兜底。

// TestByteTrackTracklet_NilKFSafety 验证 kf 为 nil 时 predict/reActivate/update
// 不会 nil 解引用 panic（兜底防御，单临界区修复后理论上不应进入此分支）。
func TestByteTrackTracklet_NilKFSafety(t *testing.T) {
	// 构造一个 kf=nil 的 tracklet（模拟 releaseKF 之后的状态）。
	tk := newByteTrackTracklet(BoundingBox{X: 100, Y: 100, W: 100, H: 100}, 0.9, 0, nil, nil)
	tk.isActivated = true
	tk.state = TrackTracked
	tk.trackID = 1

	// predict 不应 panic。
	tk.predict()

	// reActivate 不应 panic，且应采用检测框。
	det := newByteTrackTracklet(BoundingBox{X: 120, Y: 110, W: 100, H: 100}, 0.8, 0, nil, nil)
	var metrics MetricsAccumulator
	tk.reActivate(det, 5, -1, time.Now(), &metrics)
	if tk.box.X != det.box.X || tk.box.W != det.box.W {
		t.Errorf("reActivate with nil kf should adopt detection box, got X=%f W=%f", tk.box.X, tk.box.W)
	}
	if metrics.kalmanFailures == 0 {
		t.Errorf("reActivate with nil kf should record a KalmanFailure")
	}

	// update 不应 panic，且应采用检测框。
	tk.kf = nil
	det2 := newByteTrackTracklet(BoundingBox{X: 140, Y: 120, W: 100, H: 100}, 0.85, 0, nil, det.kf)
	metrics = MetricsAccumulator{}
	tk.update(det2, 6, 6*33*time.Millisecond, time.Now(), &metrics)
	if tk.box.X != det2.box.X {
		t.Errorf("update with nil kf should adopt detection box, got X=%f", tk.box.X)
	}
	if metrics.kalmanFailures == 0 {
		t.Errorf("update with nil kf should record a KalmanFailure")
	}
}

// TestByteTracker_ConcurrentUpdateReset_NoDeadlock 验证 Update 与 Reset 并发执行
// 不死锁、不 panic（回归事故：无锁窗口 + 并发 Reset 导致 nil kf panic 与死锁）。
// 建议配合 -race 运行：go test -race -run TestByteTracker_ConcurrentUpdateReset_NoDeadlock
func TestByteTracker_ConcurrentUpdateReset_NoDeadlock(t *testing.T) {
	bt := NewByteTracker(configImmediateActivation())

	const numUpdaters = 2
	const updatesPer = 800
	const resets = 300
	var wg sync.WaitGroup

	// 多个 goroutine 并发 Update（模拟多帧驱动；同一 tracker 上并发 Update 由 bt.mu 串行化）。
	for i := 0; i < numUpdaters; i++ {
		wg.Add(1)
		go func(seed int) {
			defer wg.Done()
			for f := 0; f < updatesPer; f++ {
				bt.Update(makeFrameContext(f), []*types.Detection{
					makeDetection(100+(f%50)+seed, 100, 200+(f%50)+seed, 200, 0.9, 0),
				})
			}
		}(i)
	}

	// 一个 goroutine 并发 Reset（模拟停止通道；旧实现下会在 Update 无锁窗口
	// releaseKF 掉 pool 中 tracklet，随后 reActivate 对 nil kf 解引用 panic）。
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < resets; i++ {
			bt.Reset()
		}
	}()

	// 守护：若发生死锁，3s 后超时失败（正常情况下远快于此）。
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Update/Reset concurrent execution deadlocked (timeout)")
	}

	// 最终一次 Reset + Update 验证锁仍可用。
	bt.Reset()
	if bt.FrameID() != 0 {
		t.Errorf("after Reset, FrameID should be 0, got %d", bt.FrameID())
	}
	out := bt.Update(makeFrameContext(0), []*types.Detection{
		makeDetection(100, 100, 200, 200, 0.9, 0),
	})
	if len(out) != 1 {
		t.Fatalf("after concurrent reset, Update should still produce 1 output, got %d", len(out))
	}
}

// TestRemoveDuplicateTracklets_ReleasesKF 验证被丢弃的重复 track 会 releaseKF
// 回池（修复前仅从结果中剔除，导致 kf 对象累积泄漏）。
func TestRemoveDuplicateTracklets_ReleasesKF(t *testing.T) {
	// 两条高度重叠的同 class track：年轻的应被丢弃并 releaseKF。
	older := makeTestTracklet(100, 100, 100, 100, 0.9, 0, 0, 0, 1)
	older.frameID = 50
	older.startFrameID = 1
	younger := makeTestTracklet(102, 102, 100, 100, 0.85, 0, 0, 0, 2)
	younger.frameID = 50
	younger.startFrameID = 40

	var trackedOut, lostOut []*ByteTrackTracklet
	removeDuplicateTracklets([]*ByteTrackTracklet{older}, []*ByteTrackTracklet{younger}, &trackedOut, &lostOut)

	// 年轻 track 应被丢弃，其 kf 应被释放（nil）。
	if len(trackedOut) != 1 || trackedOut[0] != older {
		t.Fatalf("older track should be kept, got trackedOut=%v", trackedOut)
	}
	if len(lostOut) != 0 {
		t.Fatalf("younger duplicate should be dropped, got lostOut=%d", len(lostOut))
	}
	if younger.kf != nil {
		t.Errorf("dropped duplicate track should have kf released (nil), got non-nil kf")
	}
}

// TestByteTracker_RemovedPoolBounded 回归测试（M18 内存泄漏修复）：
// 验证长时间运行下 bt.removed 只保留最近一帧的移除轨迹，而非累计全部历史移除。
// 修复前 bt.removed = allRemoved 永不修剪，每个被移除的 tracklet（含 mean/cov/history/keyPoints）
// 都会永久保留，造成内存无界增长。修复后 bt.removed = currentRemoved，内存上界为单帧移除量。
func TestByteTracker_RemovedPoolBounded(t *testing.T) {
	cfg := DefaultConfig()
	// 小 TrackBuffer 使轨迹快速超时移除，制造大量移除事件
	cfg.FrameRate = 30
	cfg.TrackBuffer = 1 // maxTimeLost = int(30/30*1+0.5) = 1
	cfg.MinConsecutiveFrames = 1
	bt := NewByteTracker(cfg)

	// 交替出现/消失的目标：每帧创建一个新轨迹并立即丢失，产生持续移除
	for frame := 0; frame < 200; frame++ {
		if frame%2 == 0 {
			bt.Update(makeFrameContext(frame), []*types.Detection{
				makeDetection(100+frame%3*50, 100, 200+frame%3*50, 200, 0.9, 0),
			})
		} else {
			bt.Update(makeFrameContext(frame), nil)
		}
	}

	// 累计移除数应远大于 0，证明确实发生了大量移除
	m := bt.Metrics()
	if m.TrackRemoved < 10 {
		t.Fatalf("expected many cumulative removals after 200 frames, got %d", m.TrackRemoved)
	}
	// 修复前：len(bt.removed) ≈ 累计移除数（无界增长）；修复后：≤ 最近一帧移除量（每帧至多 1）
	if len(bt.removed) > 2 {
		t.Errorf("bt.removed should be bounded to recent frame removals, got len=%d (cumulative removed=%d)",
			len(bt.removed), m.TrackRemoved)
	}
}
