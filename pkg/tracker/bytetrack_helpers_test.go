package tracker

import (
	"image"
	"sort"
	"time"

	"github.com/DavidSche/raven-go/pkg/types"
)

// makeDetection 构造一个用于测试的 Detection（无需真实模型推理）。
// 坐标按 image.Rect(x1, y1, x2, y2) 语义：左上 (x1,y1)，右下 (x2,y2)。
func makeDetection(x1, y1, x2, y2 int, score float32, classID int) *types.Detection {
	return &types.Detection{
		ClassID:   classID,
		ClassName: types.GetClassName(classID),
		Score:     score,
		Box:       image.Rect(x1, y1, x2, y2),
	}
}

// makeFrameContext 构造帧上下文，PTS 按帧序递增（30fps 间隔约 33ms）。
func makeFrameContext(frameIdx int) *FrameContext {
	return &FrameContext{
		PTS:       time.Duration(frameIdx) * 33 * time.Millisecond,
		Timestamp: time.Unix(int64(frameIdx)+1700000000, 0),
		Width:     1920,
		Height:    1080,
	}
}

// configImmediateActivation 返回 MinConsecutiveFrames=1 的配置，绕过 tentative 确认机制。
// 用于聚焦于其他行为（ID 分配、连续性、重激活、超时等）的单元测试，使轨迹在首帧即激活输出。
// 针对 tentative 确认机制本身的验证由 TestByteTracker_TentativeConfirmation 等测试覆盖。
func configImmediateActivation() Config {
	cfg := DefaultConfig()
	cfg.MinConsecutiveFrames = 1
	return cfg
}

// trackIDs 从输出中提取并排序 TrackID 列表，便于确定性比较。
func trackIDs(out []*types.Detection) []int {
	ids := make([]int, 0, len(out))
	for _, d := range out {
		ids = append(ids, d.TrackID)
	}
	sort.Ints(ids)
	return ids
}

// TestNewByteTracker 验证跟踪器构造与初始状态。
