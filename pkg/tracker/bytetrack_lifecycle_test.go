package tracker

import (
	"testing"

	"github.com/DavidSche/raven-go/pkg/types"
)

func TestNewByteTracker(t *testing.T) {
	bt := NewByteTracker(configImmediateActivation())
	if bt == nil {
		t.Fatal("NewByteTracker returned nil")
	}
	if bt.FrameID() != 0 {
		t.Errorf("expected initial FrameID=0, got %d", bt.FrameID())
	}
	m := bt.Metrics()
	if m.ActiveTracks != 0 || m.LostTracks != 0 || m.RemovedTracks != 0 {
		t.Errorf("expected zero tracks initially, got active=%d lost=%d removed=%d",
			m.ActiveTracks, m.LostTracks, m.RemovedTracks)
	}
	if m.TrackCreated != 0 {
		t.Errorf("expected TrackCreated=0 initially, got %d", m.TrackCreated)
	}
}

// TestByteTracker_SingleTargetSingleFrame 验证单帧单目标的 TrackID 分配。
func TestByteTracker_SingleTargetSingleFrame(t *testing.T) {
	bt := NewByteTracker(configImmediateActivation())
	out := bt.Update(makeFrameContext(0), []*types.Detection{
		makeDetection(100, 100, 200, 200, 0.9, 0),
	})
	if len(out) != 1 {
		t.Fatalf("expected 1 output, got %d", len(out))
	}
	if out[0].TrackID != 1 {
		t.Errorf("expected TrackID=1, got %d", out[0].TrackID)
	}
	if out[0].ClassID != 0 {
		t.Errorf("expected ClassID=0, got %d", out[0].ClassID)
	}
	if out[0].ClassName != "person" {
		t.Errorf("expected ClassName=person, got %q", out[0].ClassName)
	}
	if bt.FrameID() != 1 {
		t.Errorf("expected FrameID=1, got %d", bt.FrameID())
	}
	m := bt.Metrics()
	if m.ActiveTracks != 1 {
		t.Errorf("expected ActiveTracks=1, got %d", m.ActiveTracks)
	}
	if m.TrackCreated != 1 {
		t.Errorf("expected TrackCreated=1, got %d", m.TrackCreated)
	}
}

// TestByteTracker_MultiTargetSingleFrame 验证单帧多目标的 TrackID 分配。
func TestByteTracker_MultiTargetSingleFrame(t *testing.T) {
	bt := NewByteTracker(configImmediateActivation())
	dets := []*types.Detection{
		makeDetection(100, 100, 200, 200, 0.9, 0),
		makeDetection(300, 300, 400, 400, 0.85, 0),
		makeDetection(500, 500, 600, 600, 0.8, 0),
	}
	out := bt.Update(makeFrameContext(0), dets)
	if len(out) != 3 {
		t.Fatalf("expected 3 outputs, got %d", len(out))
	}
	got := trackIDs(out)
	want := []int{1, 2, 3}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("expected TrackIDs=%v, got %v", want, got)
			break
		}
	}
}

// TestByteTracker_MultiFrameContinuity 验证多帧连续 Update 的 TrackID 持续性/关联。
// 同一目标在多帧中应保持同一 TrackID。
func TestByteTracker_MultiFrameContinuity(t *testing.T) {
	bt := NewByteTracker(configImmediateActivation())
	for i := 0; i < 5; i++ {
		out := bt.Update(makeFrameContext(i), []*types.Detection{
			makeDetection(100, 100, 200, 200, 0.9, 0),
		})
		if len(out) != 1 {
			t.Fatalf("frame %d: expected 1 output, got %d", i, len(out))
		}
		if out[0].TrackID != 1 {
			t.Errorf("frame %d: expected TrackID=1 (continuity), got %d", i, out[0].TrackID)
		}
	}
	if bt.FrameID() != 5 {
		t.Errorf("expected FrameID=5, got %d", bt.FrameID())
	}
	// 持续匹配不应创建新轨迹
	m := bt.Metrics()
	if m.TrackCreated != 1 {
		t.Errorf("expected TrackCreated=1 after continuity, got %d", m.TrackCreated)
	}
	if m.MatchCount < 4 {
		t.Errorf("expected at least 4 matches, got %d", m.MatchCount)
	}
}

// TestByteTracker_TargetDisappearReappear 验证目标消失后再出现时的 TrackID 回收/重激活。
// 短暂消失后重新出现，应重激活原轨迹并保持同一 TrackID。
func TestByteTracker_TargetDisappearReappear(t *testing.T) {
	bt := NewByteTracker(configImmediateActivation())

	// 帧 0：创建轨迹
	out := bt.Update(makeFrameContext(0), []*types.Detection{
		makeDetection(100, 100, 200, 200, 0.9, 0),
	})
	if len(out) != 1 || out[0].TrackID != 1 {
		t.Fatalf("frame 0: expected track 1, got %+v", out)
	}

	// 帧 1：目标消失（空检测），轨迹转入 lost
	out = bt.Update(makeFrameContext(1), nil)
	if len(out) != 0 {
		t.Errorf("frame 1: expected 0 outputs for empty input, got %d", len(out))
	}
	m := bt.Metrics()
	if m.LostTracks != 1 {
		t.Errorf("frame 1: expected LostTracks=1, got %d", m.LostTracks)
	}

	// 帧 2：目标在原位置重新出现，应重激活（TrackID 保持 1，而非分配新 ID）
	out = bt.Update(makeFrameContext(2), []*types.Detection{
		makeDetection(100, 100, 200, 200, 0.9, 0),
	})
	if len(out) != 1 {
		t.Fatalf("frame 2: expected 1 output, got %d", len(out))
	}
	if out[0].TrackID != 1 {
		t.Errorf("frame 2: expected reactivated TrackID=1, got %d", out[0].TrackID)
	}
	m = bt.Metrics()
	if m.TrackReactivated < 1 {
		t.Errorf("frame 2: expected TrackReactivated>=1, got %d", m.TrackReactivated)
	}
	// 重激活不应创建新轨迹
	if m.TrackCreated != 1 {
		t.Errorf("frame 2: expected TrackCreated=1 (no new track), got %d", m.TrackCreated)
	}
}

// TestByteTracker_EmptyDetections 验证空检测输入不 panic 且无输出。
func TestByteTracker_EmptyDetections(t *testing.T) {
	bt := NewByteTracker(configImmediateActivation())

	// 首帧空输入
	out := bt.Update(makeFrameContext(0), nil)
	if len(out) != 0 {
		t.Errorf("expected 0 outputs for empty input, got %d", len(out))
	}
	if bt.FrameID() != 1 {
		t.Errorf("expected FrameID=1, got %d", bt.FrameID())
	}

	// 连续多帧空输入不应 panic
	for i := 1; i <= 5; i++ {
		out = bt.Update(makeFrameContext(i), []*types.Detection{})
		if len(out) != 0 {
			t.Errorf("frame %d: expected 0 outputs, got %d", i, len(out))
		}
	}
	m := bt.Metrics()
	if m.ActiveTracks != 0 || m.LostTracks != 0 {
		t.Errorf("expected zero tracks after empty frames, got active=%d lost=%d",
			m.ActiveTracks, m.LostTracks)
	}
}

// TestByteTracker_HighLowConfidenceSeparation 验证高/低置信度检测的分离处理。
//   - 低置信度检测单独出现时不创建新轨迹（仅 detHigh 进入新轨迹初始化流程）
//   - 低置信度检测可与已存在轨迹在第二轮匹配中关联（保持轨迹存活并更新分数）
func TestByteTracker_HighLowConfidenceSeparation(t *testing.T) {
	cfg := DefaultConfig()
	// TrackThresh=0.5, HighThresh=0.6
	// 绕过 tentative 确认机制，聚焦于高/低置信度分离逻辑
	cfg.MinConsecutiveFrames = 1
	bt := NewByteTracker(cfg)

	// 帧 0：低置信度检测（< TrackThresh 0.5）单独出现，不应创建轨迹
	out := bt.Update(makeFrameContext(0), []*types.Detection{
		makeDetection(100, 100, 200, 200, 0.3, 0),
	})
	if len(out) != 0 {
		t.Errorf("low-confidence detection alone should not create track, got %d outputs", len(out))
	}
	m := bt.Metrics()
	if m.TrackCreated != 0 {
		t.Errorf("expected TrackCreated=0 for low-conf only, got %d", m.TrackCreated)
	}

	// 帧 1：高置信度检测创建轨迹
	out = bt.Update(makeFrameContext(1), []*types.Detection{
		makeDetection(100, 100, 200, 200, 0.9, 0),
	})
	if len(out) != 1 || out[0].TrackID != 1 {
		t.Fatalf("frame 1: expected track 1, got %+v", out)
	}

	// 帧 2：低置信度检测出现在同一位置，应在第二轮匹配中关联到已存在轨迹
	out = bt.Update(makeFrameContext(2), []*types.Detection{
		makeDetection(100, 100, 200, 200, 0.3, 0),
	})
	if len(out) != 1 {
		t.Fatalf("frame 2: expected low-conf detection to match existing track, got %d outputs", len(out))
	}
	if out[0].TrackID != 1 {
		t.Errorf("frame 2: expected TrackID=1 preserved, got %d", out[0].TrackID)
	}
	// 关联后分数应更新为低置信度检测的分数
	if out[0].Score != 0.3 {
		t.Errorf("frame 2: expected score updated to 0.3, got %f", out[0].Score)
	}
	// 不应创建新轨迹
	m = bt.Metrics()
	if m.TrackCreated != 1 {
		t.Errorf("frame 2: expected TrackCreated=1, got %d", m.TrackCreated)
	}
}

// TestByteTracker_Reset 验证重置后状态清空。
func TestByteTracker_Reset(t *testing.T) {
	bt := NewByteTracker(configImmediateActivation())
	bt.Update(makeFrameContext(0), []*types.Detection{
		makeDetection(100, 100, 200, 200, 0.9, 0),
		makeDetection(300, 300, 400, 400, 0.85, 0),
	})
	if bt.FrameID() != 1 {
		t.Fatalf("expected FrameID=1 before reset, got %d", bt.FrameID())
	}

	bt.Reset()

	if bt.FrameID() != 0 {
		t.Errorf("expected FrameID=0 after reset, got %d", bt.FrameID())
	}
	m := bt.Metrics()
	if m.ActiveTracks != 0 || m.LostTracks != 0 {
		t.Errorf("expected zero tracks after reset, got active=%d lost=%d",
			m.ActiveTracks, m.LostTracks)
	}
	if m.TrackCreated != 0 {
		t.Errorf("expected TrackCreated=0 after reset, got %d", m.TrackCreated)
	}

	// 重置后应能重新从 TrackID=1 开始分配
	out := bt.Update(makeFrameContext(0), []*types.Detection{
		makeDetection(100, 100, 200, 200, 0.9, 0),
	})
	if len(out) != 1 || out[0].TrackID != 1 {
		t.Errorf("after reset: expected TrackID=1, got %+v", out)
	}
}

// TestByteTracker_Snapshot 验证调试快照接口返回活跃轨迹信息。
func TestByteTracker_Snapshot(t *testing.T) {
	bt := NewByteTracker(configImmediateActivation())
	bt.Update(makeFrameContext(0), []*types.Detection{
		makeDetection(100, 100, 200, 200, 0.9, 0),
	})

	snap := bt.Snapshot()
	if len(snap.Active) != 1 {
		t.Fatalf("expected 1 active track in snapshot, got %d", len(snap.Active))
	}
	if snap.Active[0].ID != 1 {
		t.Errorf("expected snapshot track ID=1, got %d", snap.Active[0].ID)
	}
	if snap.Active[0].ClassID != 0 {
		t.Errorf("expected snapshot ClassID=0, got %d", snap.Active[0].ClassID)
	}
	if snap.Active[0].State != TrackTracked {
		t.Errorf("expected state=Tracked, got %s", snap.Active[0].State)
	}
}

// TestByteTracker_TwoTargetsConcurrentContinuity 验证两个并发目标在多帧中各自保持 TrackID。
func TestByteTracker_TwoTargetsConcurrentContinuity(t *testing.T) {
	bt := NewByteTracker(configImmediateActivation())
	// 两个不重叠目标，位置全程固定
	for i := 0; i < 4; i++ {
		out := bt.Update(makeFrameContext(i), []*types.Detection{
			makeDetection(100, 100, 200, 200, 0.9, 0),
			makeDetection(500, 500, 600, 600, 0.85, 0),
		})
		if len(out) != 2 {
			t.Fatalf("frame %d: expected 2 outputs, got %d", i, len(out))
		}
		got := trackIDs(out)
		if got[0] != 1 || got[1] != 2 {
			t.Errorf("frame %d: expected TrackIDs=[1 2], got %v", i, got)
		}
	}
}

// TestByteTracker_LostTrackRefoundAndTimeoutInSameFrame 验证丢失轨迹在同一帧中
// 既被重激活（匹配到检测）又达到超时条件时的正确行为。
//
// M18 edge case: 当丢失轨迹在此帧通过 IoU 匹配被 reActivate 后（state=TrackTracked），
// 超时移除循环不应再对其调用 MarkRemoved + releaseKF，否则轨迹在下一帧 predict()
// 时会因 nil kf 崩溃。
func TestByteTracker_LostTrackRefoundAndTimeoutInSameFrame(t *testing.T) {
	cfg := DefaultConfig()
	// TrackBuffer=1, FrameRate=30 → maxTimeLost = int(30/30*1 + 0.5) = 1
	cfg.FrameRate = 30
	cfg.TrackBuffer = 1
	// 绕过 tentative 确认机制，聚焦于重激活+超时边界条件
	cfg.MinConsecutiveFrames = 1
	bt := NewByteTracker(cfg)

	// 帧 0：创建轨迹
	// bt.frameID → 1, track.frameID → 1
	out := bt.Update(makeFrameContext(0), []*types.Detection{
		makeDetection(100, 100, 200, 200, 0.9, 0),
	})
	if len(out) != 1 || out[0].TrackID != 1 {
		t.Fatalf("frame 0: expected track 1, got %+v", out)
	}

	// 帧 1：目标消失，轨迹转入 lost
	// bt.frameID → 2
	out = bt.Update(makeFrameContext(1), nil)
	if len(out) != 0 {
		t.Errorf("frame 1: expected 0 outputs, got %d", len(out))
	}
	m := bt.Metrics()
	if m.LostTracks != 1 {
		t.Fatalf("frame 1: expected LostTracks=1, got %d", m.LostTracks)
	}

	// 帧 2：目标在原位置重新出现
	// bt.frameID → 3, 轨迹在 bt.lost 中 t.frameID=1
	// 条件 bt.frameID(3) - t.frameID(1) = 2 > maxTimeLost(1) → 超时条件成立
	// 同时 IoU = 1.0 > MatchThresh(0.8) → 匹配成功 → reActivate
	// 两者在同一帧触发，若超时循环未检查 state，会导致已重激活轨迹的 KF 被错误释放
	out = bt.Update(makeFrameContext(2), []*types.Detection{
		makeDetection(100, 100, 200, 200, 0.9, 0),
	})
	if len(out) != 1 {
		t.Fatalf("frame 2: expected 1 output, got %d", len(out))
	}
	if out[0].TrackID != 1 {
		t.Errorf("frame 2: expected TrackID=1 (refound), got %d", out[0].TrackID)
	}

	// 帧 3：如果帧 2 超时循环错误释放了 KF，此处的 predict() 会因 nil kf 崩溃。
	// 使用 recover 显式捕获 panic 来断言不应崩溃。
	func() {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("frame 3: predict() panicked on nil kf: %v (refound+timeout edge case bug)", r)
			}
		}()
		out = bt.Update(makeFrameContext(3), []*types.Detection{
			makeDetection(100, 100, 200, 200, 0.9, 0),
		})
		if len(out) != 1 {
			t.Errorf("frame 3: expected 1 output, got %d", len(out))
		}
		if out[0].TrackID != 1 {
			t.Errorf("frame 3: expected TrackID=1 (continuity after edge case), got %d", out[0].TrackID)
		}
	}()
}

// TestByteTracker_LostTrackRemovedAfterTimeout 验证丢失轨迹在超时后被移除。
func TestByteTracker_LostTrackRemovedAfterTimeout(t *testing.T) {
	cfg := DefaultConfig()
	// 缩小 TrackBuffer 使超时更快发生（maxTimeLost = FrameRate/30 * TrackBuffer）
	cfg.FrameRate = 30
	cfg.TrackBuffer = 2 // maxTimeLost = int(30/30*2 + 0.5) = 2
	// 绕过 tentative 确认机制，聚焦于超时移除逻辑
	cfg.MinConsecutiveFrames = 1
	bt := NewByteTracker(cfg)

	// 帧 0：创建轨迹
	bt.Update(makeFrameContext(0), []*types.Detection{
		makeDetection(100, 100, 200, 200, 0.9, 0),
	})

	// 帧 1：目标消失，进入 lost
	bt.Update(makeFrameContext(1), nil)
	if m := bt.Metrics(); m.LostTracks != 1 {
		t.Fatalf("frame 1: expected LostTracks=1, got %d", m.LostTracks)
	}

	// 持续空帧直到超时（frameID - t.frameID > maxTimeLost=2）
	for i := 2; i <= 5; i++ {
		bt.Update(makeFrameContext(i), nil)
	}

	m := bt.Metrics()
	if m.LostTracks != 0 {
		t.Errorf("expected LostTracks=0 after timeout, got %d", m.LostTracks)
	}
	if m.TrackRemoved < 1 {
		t.Errorf("expected TrackRemoved>=1 after timeout, got %d", m.TrackRemoved)
	}
}

// --- tentative 确认机制测试 ---
// 以下测试使用默认配置（MinConsecutiveFrames=2），验证轨迹需连续命中 minHits 次后才激活输出。
// 这是修复“移动目标出现两个接近的目标框”问题的关键机制：防止检测器瞬时抖动/重复检测
// 直接产生输出轨迹。

// TestByteTracker_TentativeConfirmation 验证 tentative 确认机制：
//   - 首帧检测创建轨迹但不激活输出（state=TrackNew, isActivated=false）
//   - 次帧同一目标再次命中，累计 trackletLen 达到 minHits，轨迹激活并输出（TrackID 保持不变）
//   - 全程仅创建一条轨迹（不应在次帧新建轨迹）
func TestByteTracker_TentativeConfirmation(t *testing.T) {
	bt := NewByteTracker(DefaultConfig()) // minHits=2

	// 帧 0：首帧检测，创建 tentative 轨迹，不激活输出
	out := bt.Update(makeFrameContext(0), []*types.Detection{
		makeDetection(100, 100, 200, 200, 0.9, 0),
	})
	if len(out) != 0 {
		t.Fatalf("frame 0: tentative track should not produce output, got %d", len(out))
	}
	m := bt.Metrics()
	if m.TrackCreated != 1 {
		t.Errorf("frame 0: expected TrackCreated=1 (tentative created), got %d", m.TrackCreated)
	}
	// tentative 轨迹尚未激活，不应出现在 Snapshot().Active
	snap := bt.Snapshot()
	if len(snap.Active) != 0 {
		t.Errorf("frame 0: expected 0 active tracks in snapshot, got %d", len(snap.Active))
	}

	// 帧 1：同一目标再次命中，确认并激活输出，TrackID 保持为 1
	out = bt.Update(makeFrameContext(1), []*types.Detection{
		makeDetection(100, 100, 200, 200, 0.9, 0),
	})
	if len(out) != 1 {
		t.Fatalf("frame 1: expected 1 output after confirmation, got %d", len(out))
	}
	if out[0].TrackID != 1 {
		t.Errorf("frame 1: expected confirmed TrackID=1, got %d", out[0].TrackID)
	}
	m = bt.Metrics()
	if m.TrackCreated != 1 {
		t.Errorf("frame 1: expected TrackCreated=1 (no new track), got %d", m.TrackCreated)
	}
	if m.MatchCount < 1 {
		t.Errorf("frame 1: expected MatchCount>=1 (tentative matched), got %d", m.MatchCount)
	}
	// 激活后应出现在 Snapshot().Active
	snap = bt.Snapshot()
	if len(snap.Active) != 1 || snap.Active[0].ID != 1 {
		t.Errorf("frame 1: expected snapshot active=[1], got %+v", snap.Active)
	}
	if snap.Active[0].State != TrackTracked {
		t.Errorf("frame 1: expected state=Tracked, got %s", snap.Active[0].State)
	}
}

// TestByteTracker_TentativeTrackRemovedIfUnconfirmed 验证 tentative 轨迹未确认时被移除（而非转入 lost）。
// 这是 ByteTrack 标准行为：tentative 轨迹在次帧未命中检测时直接移除，避免短寿命轨迹污染 lost 池。
func TestByteTracker_TentativeTrackRemovedIfUnconfirmed(t *testing.T) {
	bt := NewByteTracker(DefaultConfig()) // minHits=2

	// 帧 0：创建 tentative 轨迹（不激活）
	bt.Update(makeFrameContext(0), []*types.Detection{
		makeDetection(100, 100, 200, 200, 0.9, 0),
	})
	if m := bt.Metrics(); m.TrackCreated != 1 {
		t.Fatalf("frame 0: expected TrackCreated=1, got %d", m.TrackCreated)
	}

	// 帧 1：空检测，tentative 轨迹未确认 → 直接移除（不进 lost）
	out := bt.Update(makeFrameContext(1), nil)
	if len(out) != 0 {
		t.Errorf("frame 1: expected 0 outputs, got %d", len(out))
	}
	m := bt.Metrics()
	if m.LostTracks != 0 {
		t.Errorf("frame 1: tentative track should not enter lost, got LostTracks=%d", m.LostTracks)
	}
	if m.TrackRemoved < 1 {
		t.Errorf("frame 1: expected TrackRemoved>=1 (tentative purged), got %d", m.TrackRemoved)
	}
	if m.ActiveTracks != 0 {
		t.Errorf("frame 1: expected ActiveTracks=0, got %d", m.ActiveTracks)
	}
}

// TestByteTracker_DedupSuppressedOverlappingBoxes 验证预跟踪 NMS 对高度重叠同类框的抑制：
// 当两个同类检测框高度重叠（IoU>0.6）时，预跟踪 NMS 直接抑制低分框，
// 只创建一条轨迹，无需 dedupTrackedInternal 介入。这是"移动目标出现两个接近的目标框"
// 的第一道防线，比 tracked 内部去重更高效（从源头避免 ghost track 创建）。
