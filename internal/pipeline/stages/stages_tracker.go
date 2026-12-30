package stages

import (
	"image"
	"math"
	"sort"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/metrics"
	"github.com/DavidSche/raven-go/pkg/tracker"
	"github.com/DavidSche/raven-go/pkg/types"
)

// TrackerStageV3 uses the pkg/tracker interface for tracking.
type TrackerStageV3 struct {
	Tracker     tracker.Tracker
	Log         *zap.SugaredLogger
	ChannelID   string
	PrevMetrics tracker.TrackerMetrics
}

// 回退 NMS 参数常量（tracker 清空检测时使用）。
const (
	// fallbackIoUThresh: IoU 超过此值的同类低分框被抑制。
	fallbackIoUThresh float32 = 0.5
	// fallbackCenterRatio: 中心距离 < 此值 * 平均尺寸 的同类低分框被抑制。
	// 用于抑制运动残影框（IoU 低但中心接近同一目标）。
	fallbackCenterRatio float32 = 0.8
)

func NewTrackerStageV3(t tracker.Tracker, channelID string) *TrackerStageV3 {
	return &TrackerStageV3{
		Tracker:   t,
		ChannelID: channelID,
		Log: logger.With(
			zap.String("component", "tracker_stage_v3"),
			zap.String("channelID", channelID),
		),
	}
}

func (s *TrackerStageV3) Name() string { return core.StageTracker }

func (s *TrackerStageV3) ShouldProcess(_ *core.PipelineContext) bool {
	return true
}

func (s *TrackerStageV3) Process(ctx *core.PipelineContext) error {
	inputCount := len(ctx.Detections)
	originalDetections := ctx.Detections

	hasKeyPointsBefore := false
	for _, det := range ctx.Detections {
		if len(det.KeyPoints) > 0 {
			hasKeyPointsBefore = true
			break
		}
	}

	frameCtx := &tracker.FrameContext{
		PTS:       ctx.StreamPTS,
		Width:     ctx.FrameWidth,
		Height:    ctx.FrameHeight,
		Timestamp: ctx.Timestamp,
	}

	ctx.Detections = s.Tracker.Update(frameCtx, ctx.Detections)

	hasKeyPointsAfter := false
	for _, det := range ctx.Detections {
		if len(det.KeyPoints) > 0 {
			hasKeyPointsAfter = true
			break
		}
	}

	if len(ctx.Detections) == 0 && inputCount > 0 {
		s.Log.Debugw("tracker cleared all detections, using NMS-filtered original as fallback",
			"frameID", ctx.FrameID,
			"inputCount", inputCount,
		)
		// P6: 回退前做按 class NMS，使用 IoU + 中心距离双重判据抑制检测器对同一目标的重复检测框。
		// 运动残影框 IoU 低但中心接近，纯 IoU NMS 无法抑制，需补充中心距离判据。
		ctx.Detections = nmsDetectionsWithCenter(originalDetections, fallbackIoUThresh, fallbackCenterRatio)
	}

	for _, det := range ctx.Detections {
		if det.TrackID > 0 {
			ctx.TrackerCtx.TrackIDVersion[det.TrackID]++
		}
	}

	if inputCount > 0 && ctx.FrameID%30 == 0 {
		currentMetrics := s.Tracker.Metrics()
		delta := currentMetrics.Delta(s.PrevMetrics)
		metrics.RecordTrackerMetrics(s.ChannelID, delta)
		s.PrevMetrics = currentMetrics
	}

	if inputCount > 0 && ctx.FrameID%100 == 0 {
		trackIDs := make([]int, 0, len(ctx.Detections))
		for _, det := range ctx.Detections {
			trackIDs = append(trackIDs, det.TrackID)
		}

		m := s.Tracker.Metrics()
		s.Log.Infow("tracker stage result",
			"frameID", ctx.FrameID,
			"inputCount", inputCount,
			"outputCount", len(ctx.Detections),
			"hasKeyPointsBefore", hasKeyPointsBefore,
			"hasKeyPointsAfter", hasKeyPointsAfter,
			"trackIDs", trackIDs,
			"activeTracks", m.ActiveTracks,
			"lostTracks", m.LostTracks,
			"matchRate", m.MatchRate,
			"kalmanFailures", m.KalmanFailures,
		)
	}

	return nil
}

func (s *TrackerStageV3) GetTracker() tracker.Tracker {
	return s.Tracker
}

func (s *TrackerStageV3) GetDebuggableTracker() (tracker.DebuggableTracker, bool) {
	dt, ok := s.Tracker.(tracker.DebuggableTracker)
	return dt, ok
}

// nmsDetectionsWithCenter 对检测结果做按 class 的 NMS，使用 IoU + 中心距离双重判据。
// IoU > iouThresh 或 中心距离 < centerRatio*平均尺寸 的低分同类框被丢弃。
// 用于回退路径中抑制运动残影框（IoU 低但中心接近同一目标）。
func nmsDetectionsWithCenter(dets []*types.Detection, iouThresh, centerRatio float32) []*types.Detection {
	if len(dets) <= 1 {
		return dets
	}
	sorted := make([]*types.Detection, len(dets))
	copy(sorted, dets)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].Score > sorted[j].Score
	})
	suppressed := make([]bool, len(sorted))
	result := make([]*types.Detection, 0, len(sorted))
	for i, d := range sorted {
		if suppressed[i] {
			continue
		}
		result = append(result, d)
		for j := i + 1; j < len(sorted); j++ {
			if suppressed[j] || d.ClassID != sorted[j].ClassID {
				continue
			}
			if detectionIoU(d.Box, sorted[j].Box) > iouThresh {
				suppressed[j] = true
				continue
			}
			// 中心距离判据：抑制运动残影框（IoU 低但中心接近）
			if detectionCenterClose(d.Box, sorted[j].Box, centerRatio) {
				suppressed[j] = true
			}
		}
	}
	return result
}

// detectionCenterClose 判断两个框的中心距离是否小于 centerRatio * 平均尺寸。
// 用于识别运动残影框（IoU 低但中心接近同一目标）。
func detectionCenterClose(a, b image.Rectangle, ratio float32) bool {
	cx1 := float32(a.Min.X+a.Max.X) / 2
	cy1 := float32(a.Min.Y+a.Max.Y) / 2
	cx2 := float32(b.Min.X+b.Max.X) / 2
	cy2 := float32(b.Min.Y+b.Max.Y) / 2
	dx := cx1 - cx2
	dy := cy1 - cy2
	dist := float32(math.Sqrt(float64(dx*dx + dy*dy)))
	refSize := (float32(a.Dx()) + float32(a.Dy()) + float32(b.Dx()) + float32(b.Dy())) / 4
	if refSize <= 0 {
		return false
	}
	return dist < ratio*refSize
}

// detectionIoU 计算两个 image.Rectangle 的 IoU。
func detectionIoU(a, b image.Rectangle) float32 {
	iw := minInt(a.Max.X, b.Max.X) - maxInt(a.Min.X, b.Min.X)
	if iw <= 0 {
		return 0
	}
	ih := minInt(a.Max.Y, b.Max.Y) - maxInt(a.Min.Y, b.Min.Y)
	if ih <= 0 {
		return 0
	}
	inter := float32(iw * ih)
	areaA := float32((a.Max.X - a.Min.X) * (a.Max.Y - a.Min.Y))
	areaB := float32((b.Max.X - b.Min.X) * (b.Max.Y - b.Min.Y))
	union := areaA + areaB - inter
	if union <= 0 {
		return 0
	}
	return inter / union
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
