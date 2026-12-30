package class_counter

import (
	"fmt"
	"math"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/logger"
)

// ClassCount — 单个类别的计数结果
type ClassCount struct {
	Label    string    `json:"label"`
	Count    int       `json:"count"`
	Rate     float64   `json:"rate,omitempty"` // counts per second (when WindowMs > 0)
	LastSeen time.Time `json:"last_seen"`
	CumTotal int       `json:"cum_total,omitempty"` // cumulative total across all time
}

// ClassCounterResult — StageData 中的计数结果
type ClassCounterResult struct {
	Counts    map[string]*ClassCount `json:"counts"`
	Total     int                    `json:"total"`
	Timestamp time.Time              `json:"timestamp"`
}

// ClassCounterStage — 按类别标签统计检测数量
//
// 算法来源：Different_blood_cell_type_counting.ipynb, Pill_Counting_Using_YOLOv12.ipynb 等
// 核心逻辑：
//   - 遍历 Detections，按 ClassLabel 分组计数
//   - 支持时间窗口滑动计数（WindowMs > 0 时只统计窗口内的检测）
//   - 支持最低置信度过滤
//   - 输出 ClassCounterResult 到 StageData，供 rule_engine 和 overlay 消费
type ClassCounterStage struct {
	Cfg       *ClassCounterConfig
	Counts    map[string]*ClassCount
	Log       *zap.SugaredLogger
	windowBuf []windowEntry // 滑动窗口缓冲
	// m6: 构造期缓存的标签集合，避免每帧重建
	labelSet  map[string]bool
	allLabels bool
}

// windowEntry — 滑动窗口中的单条记录
type windowEntry struct {
	label     string
	timestamp time.Time
}

// NewClassCounterStage creates a new ClassCounterStage.
func NewClassCounterStage(cfg *ClassCounterConfig) *ClassCounterStage {
	if cfg == nil {
		cfg = &ClassCounterConfig{
			ClassLabels: []string{},
			WindowMs:    0,
			MinConf:     0.25,
		}
	}
	counts := make(map[string]*ClassCount, len(cfg.ClassLabels))
	for _, label := range cfg.ClassLabels {
		counts[label] = &ClassCount{Label: label}
	}
	// m6: 构造期缓存标签集合
	labelSet := make(map[string]bool, len(cfg.ClassLabels))
	for _, l := range cfg.ClassLabels {
		labelSet[l] = true
	}
	return &ClassCounterStage{
		Cfg:       cfg,
		Counts:    counts,
		Log:       logger.With(zap.String("stage", "class_counter")),
		labelSet:  labelSet,
		allLabels: len(cfg.ClassLabels) == 0,
	}
}

func (s *ClassCounterStage) Name() string { return core.StageClassCounter }

func (s *ClassCounterStage) ShouldProcess(ctx *core.PipelineContext) bool {
	return len(ctx.Detections) > 0
}

func (s *ClassCounterStage) Process(ctx *core.PipelineContext) error {
	// m6: 使用构造期缓存的标签集合，避免每帧重建
	labelSet := s.labelSet
	allLabels := s.allLabels

	// 滑动窗口：移除过期条目
	if s.Cfg.WindowMs > 0 {
		windowDur := time.Duration(s.Cfg.WindowMs) * time.Millisecond
		cutoff := ctx.Timestamp.Add(-windowDur)
		newBuf := s.windowBuf[:0]
		for _, e := range s.windowBuf {
			if !e.timestamp.Before(cutoff) {
				newBuf = append(newBuf, e)
			}
		}
		s.windowBuf = newBuf
	}

	// 重置当前帧计数
	for _, cc := range s.Counts {
		cc.Count = 0
	}

	// 遍历检测，按类别计数
	for _, det := range ctx.Detections {
		if det.Score < s.Cfg.MinConf {
			continue
		}
		label := det.ClassName
		if label == "" {
			continue
		}
		if !allLabels && !labelSet[label] {
			continue
		}

		// 确保类别存在
		if _, ok := s.Counts[label]; !ok {
			s.Counts[label] = &ClassCount{Label: label}
		}

		cc := s.Counts[label]
		cc.Count++
		cc.LastSeen = ctx.Timestamp
		cc.CumTotal++

		// 滑动窗口模式：记录到缓冲
		if s.Cfg.WindowMs > 0 {
			s.windowBuf = append(s.windowBuf, windowEntry{
				label:     label,
				timestamp: ctx.Timestamp,
			})
		}
	}

	// 滑动窗口模式：从缓冲重新计算计数
	if s.Cfg.WindowMs > 0 {
		for _, cc := range s.Counts {
			cc.Count = 0
		}
		for _, e := range s.windowBuf {
			if cc, ok := s.Counts[e.label]; ok {
				cc.Count++
			}
		}
		// 计算速率
		windowSec := float64(s.Cfg.WindowMs) / 1000.0
		if windowSec > 0 {
			for _, cc := range s.Counts {
				cc.Rate = math.Round(float64(cc.Count)/windowSec*100) / 100
			}
		}
	}

	// 计算总数
	total := 0
	for _, cc := range s.Counts {
		total += cc.Count
	}

	// 写入 StageData
	result := &ClassCounterResult{
		Counts:    s.Counts,
		Total:     total,
		Timestamp: ctx.Timestamp,
	}
	core.SetStageData(ctx, string(core.DataClassCounts), result)

	// 写入 Detection 属性
	for _, det := range ctx.Detections {
		if det.Attributes == nil {
			det.Attributes = make(map[string]any)
		}
		if cc, ok := s.Counts[det.ClassName]; ok {
			det.Attributes["class_count"] = cc.Count
			det.Attributes["class_cum_total"] = cc.CumTotal
		}
	}

	if ctx.FrameID%100 == 0 && len(s.Counts) > 0 {
		parts := make([]string, 0, len(s.Counts))
		for _, cc := range s.Counts {
			parts = append(parts, fmt.Sprintf("%s=%d", cc.Label, cc.Count))
		}
		s.Log.Debugw("class counter stats", "counts", parts)
	}

	return nil
}

// Ensure ClassCounterStage implements PipelineStage
var _ core.PipelineStage = (*ClassCounterStage)(nil)
