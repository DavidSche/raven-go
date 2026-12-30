package mask_analyzer

import (
	"fmt"
	"math"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/logger"
)

// MaskAnalyzerConfig — 分割掩码分析参数
type MaskAnalyzerConfig struct {
	ConfThreshold       float64 `json:"conf_threshold" title:"Confidence Threshold" default:"0.7" minimum:"0" maximum:"1"`
	FrameCountThreshold int     `json:"frame_count_threshold" title:"Consecutive Frame Threshold" default:"3" minimum:"1" maximum:"30" desc:"Number of consecutive frames to validate before alerting"`
	AreaRatioThreshold  float64 `json:"area_ratio_threshold" title:"Area Ratio Threshold" default:"0.05" minimum:"0" maximum:"1" desc:"Minimum mask area / frame area ratio"`
	TargetClassIDs      []int   `json:"target_class_ids" title:"Target Class IDs" desc:"YOLO class IDs to analyze" raven_class_selector:"true"`
	ZoneRef             string  `json:"zone_ref" title:"Detection Zone" raven_ref:"asset" raven_asset_kind:"roi_polygon" desc:"Optional: restrict analysis to this ROI"`
}

// DefaultMaskAnalyzerConfig returns the default config.
func DefaultMaskAnalyzerConfig() *MaskAnalyzerConfig {
	cfg, _ := core.ParseConfig[MaskAnalyzerConfig](map[string]any{
		"conf_threshold":        0.7,
		"frame_count_threshold": 3,
		"area_ratio_threshold":  0.05,
		"target_class_ids":      []int{0, 1},
	})
	return cfg
}

// MaskMetric — 单个目标类的掩码分析指标
type MaskMetric struct {
	ClassID        int
	ClassName      string
	AreaRatio      float64   // 掩码面积 / 帧面积
	ConsecFrames   int       // 连续帧计数
	AlertTriggered bool      // 是否触发告警
	LastSeen       time.Time // 最后检测时间
}

// MaskAnalyzerResult — StageData 中的分析结果
type MaskAnalyzerResult struct {
	Metrics map[int]*MaskMetric // classID → metric
	Alerts  []MaskAlert         // 触发的告警列表
}

// MaskAlert — 告警信息
type MaskAlert struct {
	ClassID   int
	ClassName string
	AreaRatio float64
	Frames    int
	Message   string
}

// MaskAnalyzerStage — 通用分割掩码面积分析 + 连续帧计数
//
// 算法来源：Fine-Tune-YOLO-for-Fire-Detection.ipynb
// 统一了 fire_area / smoke_area / water_area / oil_area / crack_area 等场景
// 核心逻辑：
//   - 计算掩码面积占比 = mask_pixels / frame_pixels
//   - 连续帧计数：超过阈值帧数才触发告警（避免闪烁误报）
//   - 支持 ROI 限定分析区域
type MaskAnalyzerStage struct {
	Cfg     *MaskAnalyzerConfig
	Metrics map[int]*MaskMetric // 持久化指标（跨帧）
	Log     *zap.SugaredLogger
	// m6: 构造期缓存的目标类集合，避免每帧重建
	targetSet map[int]bool
}

func NewMaskAnalyzerStage(cfg *MaskAnalyzerConfig) *MaskAnalyzerStage {
	if cfg == nil {
		cfg = DefaultMaskAnalyzerConfig()
	}
	// m6: 构造期缓存目标类集合
	targetSet := make(map[int]bool, len(cfg.TargetClassIDs))
	for _, id := range cfg.TargetClassIDs {
		targetSet[id] = true
	}
	return &MaskAnalyzerStage{
		Cfg:       cfg,
		Metrics:   make(map[int]*MaskMetric),
		Log:       logger.With(zap.String("stage", "mask_analyzer")),
		targetSet: targetSet,
	}
}

func (s *MaskAnalyzerStage) Name() string { return core.StageMaskAnalyzer }

func (s *MaskAnalyzerStage) ShouldProcess(ctx *core.PipelineContext) bool {
	return len(ctx.Detections) > 0
}

func (s *MaskAnalyzerStage) Process(ctx *core.PipelineContext) error {
	frameArea := float64(ctx.FrameWidth * ctx.FrameHeight)
	if frameArea <= 0 {
		return nil
	}

	// m6: 使用构造期缓存的目标类集合
	targetSet := s.targetSet

	// 收集当前帧中目标类的掩码面积
	currentClassArea := map[int]float64{}
	for _, det := range ctx.Detections {
		if !targetSet[det.ClassID] && len(targetSet) > 0 {
			continue
		}
		if det.Score < float32(s.Cfg.ConfThreshold) {
			continue
		}

		// 使用检测框面积作为近似（精确面积需要 segmentation mask）
		boxArea := float64(det.Box.Max.X-det.Box.Min.X) * float64(det.Box.Max.Y-det.Box.Min.Y)
		currentClassArea[det.ClassID] += boxArea
	}

	// 更新指标
	var alerts []MaskAlert
	for classID, area := range currentClassArea {
		ratio := area / frameArea

		metric, exists := s.Metrics[classID]
		if !exists {
			metric = &MaskMetric{
				ClassID: classID,
			}
			s.Metrics[classID] = metric
		}

		metric.AreaRatio = ratio
		metric.LastSeen = ctx.Timestamp

		if ratio >= s.Cfg.AreaRatioThreshold {
			metric.ConsecFrames++
		} else {
			metric.ConsecFrames = 0
		}

		// 连续帧达到阈值 → 触发告警
		if metric.ConsecFrames >= s.Cfg.FrameCountThreshold && !metric.AlertTriggered {
			metric.AlertTriggered = true
			alerts = append(alerts, MaskAlert{
				ClassID:   classID,
				AreaRatio: ratio,
				Frames:    metric.ConsecFrames,
				Message:   fmt.Sprintf("Class %d area ratio %.2f%% exceeded threshold for %d consecutive frames", classID, ratio*100, metric.ConsecFrames),
			})
		}

		// 面积低于阈值 → 重置告警
		if ratio < s.Cfg.AreaRatioThreshold {
			metric.AlertTriggered = false
		}
	}

	// 清理长时间未见的类
	cutoff := ctx.Timestamp.Add(-60 * time.Second)
	for id, metric := range s.Metrics {
		if metric.LastSeen.Before(cutoff) {
			delete(s.Metrics, id)
		}
	}

	// 写入 StageData
	// C5: 深拷贝 Metrics map + MaskMetric 指针后写入 StageData，
	// 避免下游跨帧使用时被本 Stage 下一帧原地修改（ConsecFrames 累加、AlertTriggered 翻转）篡改
	metricsCopy := make(map[int]*MaskMetric, len(s.Metrics))
	for id, m := range s.Metrics {
		mCopy := *m
		metricsCopy[id] = &mCopy
	}
	result := &MaskAnalyzerResult{
		Metrics: metricsCopy,
		Alerts:  alerts,
	}
	core.SetStageData(ctx, string(core.DataMaskMetrics), result)

	// 写入 Detection 属性
	for _, det := range ctx.Detections {
		if metric, ok := s.Metrics[det.ClassID]; ok {
			if det.Attributes == nil {
				det.Attributes = make(map[string]any)
			}
			det.Attributes["mask_area_ratio"] = math.Round(metric.AreaRatio*10000) / 100
			det.Attributes["mask_consec_frames"] = metric.ConsecFrames
		}
	}

	if ctx.FrameID%100 == 0 && len(s.Metrics) > 0 {
		s.Log.Debugw("mask analyzer stats",
			"trackedClasses", len(s.Metrics),
			"alerts", len(alerts),
		)
	}

	return nil
}

// Ensure MaskAnalyzerStage implements PipelineStage
var _ core.PipelineStage = (*MaskAnalyzerStage)(nil)
