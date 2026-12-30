package pose

import (
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/types"
)

// PoseConfig — 姿态估计参数
type PoseConfig struct {
	MinConf         float64 `json:"min_conf,omitempty" title:"Min Confidence" default:"0.25" minimum:"0" maximum:"1" desc:"Minimum detection confidence to include keypoints"`
	MinKeypointConf float64 `json:"min_keypoint_conf,omitempty" title:"Min Keypoint Confidence" default:"0.3" minimum:"0" maximum:"1" desc:"Minimum keypoint confidence to consider valid"`
}

// PoseKeypoints — 单个目标的姿态关键点数据
type PoseKeypoints struct {
	TrackID    int              `json:"track_id"`
	ClassID    int              `json:"class_id"`
	ClassName  string           `json:"class_name"`
	Score      float32          `json:"score"`
	Keypoints  []types.KeyPoint `json:"keypoints"`
	ValidCount int              `json:"valid_count"` // 置信度高于阈值的点数
}

// PoseResult — StageData 中的姿态估计结果
type PoseResult struct {
	Poses     []PoseKeypoints `json:"poses"`
	Timestamp time.Time       `json:"timestamp"`
}

// PoseStage — 姿态估计后处理
//
// 从 PipelineContext.Detections 中提取 KeyPoints 数据，
// 统计有效关键点数量，写入 StageData 供下游 Stage 消费。
//
// 推理由 InferenceManager 在 Pipeline 外部完成（task=pose），
// 推理结果中 Detection.KeyPoints 字段已包含关键点坐标和置信度。
type PoseStage struct {
	Cfg *PoseConfig
	Log *zap.SugaredLogger
}

// NewPoseStage creates a new PoseStage.
func NewPoseStage(cfg *PoseConfig) *PoseStage {
	if cfg == nil {
		cfg = &PoseConfig{
			MinConf:         0.25,
			MinKeypointConf: 0.3,
		}
	}
	return &PoseStage{
		Cfg: cfg,
		Log: logger.With(zap.String("stage", "pose")),
	}
}

func (s *PoseStage) Name() string { return core.StagePose }

func (s *PoseStage) ShouldProcess(ctx *core.PipelineContext) bool {
	for _, det := range ctx.Detections {
		if len(det.KeyPoints) > 0 {
			return true
		}
	}
	return len(ctx.Detections) > 0
}

func (s *PoseStage) Process(ctx *core.PipelineContext) error {
	poses := make([]PoseKeypoints, 0, len(ctx.Detections))

	for _, det := range ctx.Detections {
		if det.Score < float32(s.Cfg.MinConf) {
			continue
		}

		if len(det.KeyPoints) == 0 {
			continue
		}

		// 统计有效关键点
		validCount := 0
		for _, kp := range det.KeyPoints {
			if kp.Score >= float32(s.Cfg.MinKeypointConf) {
				validCount++
			}
		}

		poses = append(poses, PoseKeypoints{
			TrackID:    det.TrackID,
			ClassID:    det.ClassID,
			ClassName:  det.ClassName,
			Score:      det.Score,
			Keypoints:  det.KeyPoints,
			ValidCount: validCount,
		})

		// 写入 Detection 属性
		if det.Attributes == nil {
			det.Attributes = make(map[string]any)
		}
		det.Attributes["keypoint_count"] = len(det.KeyPoints)
		det.Attributes["valid_keypoints"] = validCount
	}

	// 写入 StageData
	result := &PoseResult{
		Poses:     poses,
		Timestamp: ctx.Timestamp,
	}
	core.SetStageData(ctx, string(core.DataKeypoints), result)

	if ctx.FrameID%100 == 0 && len(poses) > 0 {
		s.Log.Debugw("pose stats",
			"poseCount", len(poses),
		)
	}

	return nil
}

// Ensure PoseStage implements PipelineStage
var _ core.PipelineStage = (*PoseStage)(nil)
