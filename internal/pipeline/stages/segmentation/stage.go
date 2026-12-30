package segmentation

import (
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/logger"
)

// SegmentationConfig — 实例分割参数
type SegmentationConfig struct {
	MinConf     float64 `json:"min_conf,omitempty" title:"Min Confidence" default:"0.25" minimum:"0" maximum:"1" desc:"Minimum detection confidence to include mask"`
	MinMaskArea int     `json:"min_mask_area,omitempty" title:"Min Mask Area (pixels)" default:"100" minimum:"0" desc:"Minimum mask pixel count to keep"`
}

// SegmentationMask — 单个分割掩码的元数据
type SegmentationMask struct {
	ClassID   int     `json:"class_id"`
	ClassName string  `json:"class_name"`
	Score     float32 `json:"score"`
	TrackID   int     `json:"track_id"`
	Area      int     `json:"area"` // mask 像素面积
}

// SegmentationResult — StageData 中的分割结果
type SegmentationResult struct {
	Masks     []SegmentationMask `json:"masks"`
	TotalArea int                `json:"total_area"`
	Timestamp time.Time          `json:"timestamp"`
}

// SegmentationStage — 实例分割后处理
//
// 从 PipelineContext.Detections 中提取 Mask 数据，
// 计算掩码面积等元数据，写入 StageData 供下游 Stage 消费。
//
// 推理由 InferenceManager 在 Pipeline 外部完成（task=segmentation），
// 推理结果中 Detection.Mask 字段已包含分割掩码。
type SegmentationStage struct {
	Cfg *SegmentationConfig
	Log *zap.SugaredLogger
}

// NewSegmentationStage creates a new SegmentationStage.
func NewSegmentationStage(cfg *SegmentationConfig) *SegmentationStage {
	if cfg == nil {
		cfg = &SegmentationConfig{
			MinConf:     0.25,
			MinMaskArea: 100,
		}
	}
	return &SegmentationStage{
		Cfg: cfg,
		Log: logger.With(zap.String("stage", "segmentation")),
	}
}

func (s *SegmentationStage) Name() string { return core.StageSegmentation }

func (s *SegmentationStage) ShouldProcess(ctx *core.PipelineContext) bool {
	// 有检测且至少一个有 Mask
	for _, det := range ctx.Detections {
		if det.Mask != nil {
			return true
		}
	}
	return len(ctx.Detections) > 0
}

func (s *SegmentationStage) Process(ctx *core.PipelineContext) error {
	masks := make([]SegmentationMask, 0, len(ctx.Detections))
	totalArea := 0

	for _, det := range ctx.Detections {
		if det.Score < float32(s.Cfg.MinConf) {
			continue
		}

		if det.Mask == nil {
			continue
		}

		// 计算掩码面积
		area := 0
		maskPix := det.Mask.Pix
		for _, p := range maskPix {
			if p > 128 { // 二值化阈值
				area++
			}
		}

		if area < s.Cfg.MinMaskArea {
			continue
		}

		masks = append(masks, SegmentationMask{
			ClassID:   det.ClassID,
			ClassName: det.ClassName,
			Score:     det.Score,
			TrackID:   det.TrackID,
			Area:      area,
		})
		totalArea += area

		// 写入 Detection 属性
		if det.Attributes == nil {
			det.Attributes = make(map[string]any)
		}
		det.Attributes["mask_area"] = area
	}

	// 写入 StageData
	result := &SegmentationResult{
		Masks:     masks,
		TotalArea: totalArea,
		Timestamp: ctx.Timestamp,
	}
	core.SetStageData(ctx, string(core.DataMasks), result)

	if ctx.FrameID%100 == 0 && len(masks) > 0 {
		s.Log.Debugw("segmentation stats",
			"maskCount", len(masks),
			"totalArea", totalArea,
		)
	}

	return nil
}

// Ensure SegmentationStage implements PipelineStage
var _ core.PipelineStage = (*SegmentationStage)(nil)
