package ocr

import (
	"fmt"
	"image"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/logger"
)

// OCRConfig — OCR 参数
type OCRConfig struct {
	MinConf       float64 `json:"min_conf,omitempty" title:"Min Confidence" default:"0.5" minimum:"0" maximum:"1" desc:"Minimum OCR confidence to include result"`
	TargetClasses []int   `json:"target_classes,omitempty" title:"Target Classes" desc:"Only run OCR on detections of these class IDs (empty = all)"`
	Language      string  `json:"language,omitempty" title:"Language" default:"en" desc:"OCR language hint (en, zh, ja, ko, etc.)"`
}

// OCRItem — 单个 OCR 识别结果
type OCRItem struct {
	Text      string          `json:"text"`
	Box       image.Rectangle `json:"box"`
	Score     float32         `json:"score"`
	TrackID   int             `json:"track_id"`
	ClassName string          `json:"class_name,omitempty"`
}

// OCRResult — StageData 中的 OCR 结果
type OCRResult struct {
	Items     []OCRItem `json:"items"`
	Timestamp time.Time `json:"timestamp"`
}

// OCRStage — OCR 文字识别后处理
//
// 从 PipelineContext.Detections 中提取 OCR 文字识别结果，
// 写入 StageData 供下游 Stage（如 rule_engine、overlay）消费。
//
// 推理由 InferenceManager 在 Pipeline 外部完成（task=ocr 或 task=detect + OCR 后处理），
// 推理结果中 Detection 的 Attributes["ocr_text"] 包含识别文本。
//
// 注意：当前为轻量实现，从 Detection.Attributes 提取 OCR 文本。
// 完整实现需要集成 PaddleOCR/RapidOCR 推理引擎。
type OCRStage struct {
	Cfg        *OCRConfig
	targetSet  map[int]bool // M16: 构造期预计算目标类别集合，避免每帧重建 map
	allClasses bool         // M16: 缓存 TargetClasses 是否为空
	Log        *zap.SugaredLogger
}

// NewOCRStage creates a new OCRStage.
func NewOCRStage(cfg *OCRConfig) *OCRStage {
	if cfg == nil {
		cfg = &OCRConfig{
			MinConf:  0.5,
			Language: "en",
		}
	}
	// M16: 构造期预计算 targetSet，避免热路径每帧 make + 填充 map
	targetSet := make(map[int]bool, len(cfg.TargetClasses))
	for _, id := range cfg.TargetClasses {
		targetSet[id] = true
	}
	return &OCRStage{
		Cfg:        cfg,
		targetSet:  targetSet,
		allClasses: len(cfg.TargetClasses) == 0,
		Log:        logger.With(zap.String("stage", "ocr")),
	}
}

func (s *OCRStage) Name() string { return core.StageOCR }

func (s *OCRStage) ShouldProcess(ctx *core.PipelineContext) bool {
	return len(ctx.Detections) > 0
}

func (s *OCRStage) Process(ctx *core.PipelineContext) error {
	items := make([]OCRItem, 0, len(ctx.Detections))

	// M16: targetSet 与 allClasses 已在构造期预计算
	targetSet := s.targetSet
	allClasses := s.allClasses

	for _, det := range ctx.Detections {
		if !allClasses && !targetSet[det.ClassID] {
			continue
		}

		// 从 Detection.Attributes 提取 OCR 文本
		if det.Attributes == nil {
			continue
		}

		textVal, ok := det.Attributes["ocr_text"]
		if !ok {
			continue
		}
		text, ok := textVal.(string)
		if !ok {
			continue
		}
		if text == "" {
			continue
		}

		// 提取置信度
		score := det.Score
		if confVal, ok := det.Attributes["ocr_conf"]; ok {
			if conf, ok := confVal.(float64); ok && conf > 0 {
				score = float32(conf)
			}
		}

		if score < float32(s.Cfg.MinConf) {
			continue
		}

		items = append(items, OCRItem{
			Text:      text,
			Box:       det.Box,
			Score:     score,
			TrackID:   det.TrackID,
			ClassName: det.ClassName,
		})
	}

	// 写入 StageData
	result := &OCRResult{
		Items:     items,
		Timestamp: ctx.Timestamp,
	}
	core.SetStageData(ctx, string(core.DataOCRResult), result)

	if ctx.FrameID%100 == 0 && len(items) > 0 {
		s.Log.Debugw("ocr stats",
			"itemCount", len(items),
		)
	}

	return nil
}

// Ensure OCRStage implements PipelineStage
var _ core.PipelineStage = (*OCRStage)(nil)

// Ensure unused import is consumed
var _ = fmt.Sprintf
