package collision_warning

import (
	"fmt"
	"math"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/logger"
)

// AlertLevel 告警级别
type AlertLevel string

const (
	AlertSafe     AlertLevel = "safe"
	AlertWarning  AlertLevel = "warning"
	AlertCritical AlertLevel = "critical"
)

// CollisionWarning — 单个 Track 的碰撞预警
type CollisionWarning struct {
	TrackID    int        `json:"track_id"`
	TTC        float64    `json:"ttc_seconds"`     // 碰撞时间（秒），-1 表示无法计算
	Distance   float64    `json:"distance_meters"` // 距离（米），-1 表示未知
	SpeedMs    float64    `json:"speed_ms"`        // 速度（米/秒）
	AlertLevel AlertLevel `json:"alert_level"`     // safe / warning / critical
	Position   Point2D    `json:"position"`        // 归一化位置
	LastUpdate time.Time  `json:"last_update"`
}

// Point2D 归一化坐标点
type Point2D struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// CollisionWarningResult — StageData 中的碰撞预警结果
type CollisionWarningResult struct {
	Warnings    map[int]*CollisionWarning `json:"warnings"`
	CriticalCnt int                       `json:"critical_count"`
	WarningCnt  int                       `json:"warning_count"`
	Timestamp   time.Time                 `json:"timestamp"`
}

// trackHistory — 单个 Track 的位置历史（用于速度估计）
type trackHistory struct {
	positions  []Point2D
	timestamps []time.Time
}

// CollisionWarningStage — 基于 Track 速度和距离计算碰撞预警
//
// 算法：
//  1. 读取 ctx.Detections，获取当前帧所有检测目标（含 TrackID + BBox）
//  2. 维护 TrackID → trackHistory 的映射，记录最近 N 帧的位置和时间戳
//  3. 基于位置差和时间差计算瞬时速度（归一化坐标/秒）
//  4. 若有 DataDistance（来自 distance_estimate Stage），使用真实距离计算 TTC
//  5. 若无 DataDistance，使用归一化速度 * 帧宽估算 TTC
//  6. TTC < Threshold 触发对应告警级别
//
// 设计要点：
//   - 并发安全：mutex 保护
//   - 内存控制：historyLen 限制历史长度
//   - 性能：每 100 帧 Debug 一次
type CollisionWarningStage struct {
	cfg       *CollisionWarningConfig
	log       *zap.SugaredLogger
	mu        sync.Mutex
	histories map[int]*trackHistory
	warnings  map[int]*CollisionWarning
}

// NewCollisionWarningStage creates a new CollisionWarningStage.
func NewCollisionWarningStage(cfg *CollisionWarningConfig) *CollisionWarningStage {
	if cfg == nil {
		cfg = &CollisionWarningConfig{
			TTCThreshold:    2.0,
			MinSpeedMs:      0.5,
			AlertLevels:     DefaultAlertLevels(),
			TrackHistoryLen: 5,
		}
	}
	if cfg.TTCThreshold <= 0 {
		cfg.TTCThreshold = 2.0
	}
	if cfg.MinSpeedMs < 0 {
		cfg.MinSpeedMs = 0.5
	}
	if cfg.TrackHistoryLen <= 0 {
		cfg.TrackHistoryLen = 5
	}
	if cfg.AlertLevels.SafeTTC <= 0 {
		cfg.AlertLevels.SafeTTC = 5.0
	}
	if cfg.AlertLevels.WarningTTC <= 0 {
		cfg.AlertLevels.WarningTTC = 2.0
	}

	return &CollisionWarningStage{
		cfg:       cfg,
		log:       logger.With(zap.String("stage", core.StageCollisionWarning)),
		histories: make(map[int]*trackHistory),
		warnings:  make(map[int]*CollisionWarning),
	}
}

func (s *CollisionWarningStage) Name() string { return core.StageCollisionWarning }

func (s *CollisionWarningStage) ShouldProcess(ctx *core.PipelineContext) bool {
	return len(ctx.Detections) > 0
}

func (s *CollisionWarningStage) Process(ctx *core.PipelineContext) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := ctx.Timestamp
	histLen := s.cfg.TrackHistoryLen

	// 更新历史
	for _, det := range ctx.Detections {
		if det.TrackID <= 0 {
			continue
		}
		pos := Point2D{
			X: (float64(det.Box.Min.X) + float64(det.Box.Dx())/2.0) / math.Max(1, float64(ctx.FrameWidth)),
			Y: (float64(det.Box.Min.Y) + float64(det.Box.Dy())/2.0) / math.Max(1, float64(ctx.FrameHeight)),
		}

		hist, exists := s.histories[det.TrackID]
		if !exists {
			hist = &trackHistory{
				positions:  make([]Point2D, 0, histLen),
				timestamps: make([]time.Time, 0, histLen),
			}
			s.histories[det.TrackID] = hist
		}
		hist.positions = append(hist.positions, pos)
		hist.timestamps = append(hist.timestamps, now)
		// 限制历史长度
		if len(hist.positions) > histLen {
			hist.positions = hist.positions[len(hist.positions)-histLen:]
			hist.timestamps = hist.timestamps[len(hist.timestamps)-histLen:]
		}
	}

	// 清理不存在的 Track
	activeIDs := make(map[int]bool, len(ctx.Detections))
	for _, det := range ctx.Detections {
		if det.TrackID > 0 {
			activeIDs[det.TrackID] = true
		}
	}
	for id := range s.histories {
		if !activeIDs[id] {
			delete(s.histories, id)
			delete(s.warnings, id)
		}
	}

	// 读取距离数据（来自 distance_estimate Stage）
	var distances map[int]float64
	if distResult := core.GetStageData[map[int]float64](ctx, string(core.DataDistance)); distResult != nil {
		distances = *distResult
	}

	// 计算每个 Track 的 TTC
	criticalCnt, warningCnt := 0, 0
	for _, det := range ctx.Detections {
		if det.TrackID <= 0 {
			continue
		}
		hist, ok := s.histories[det.TrackID]
		if !ok || len(hist.positions) < 2 {
			continue
		}

		// 计算平均速度（归一化坐标/秒）
		speedNorm := computeAvgSpeed(hist.positions, hist.timestamps)
		// 转换为米/秒（假设帧宽对应 10 米，可配置化扩展）
		// 这里使用归一化速度 * 估算系数
		speedMs := speedNorm * 10.0

		if speedMs < s.cfg.MinSpeedMs {
			continue
		}

		// 计算 TTC
		ttc := -1.0
		distance := -1.0
		if distances != nil {
			if d, ok := distances[det.TrackID]; ok && d > 0 {
				distance = d
				ttc = d / speedMs
			}
		}
		if ttc < 0 {
			// 无距离数据时，使用归一化距离估算
			// 假设目标在画面中心前方，距离 = 1 - pos.Y（越靠近底部越近）
			pos := hist.positions[len(hist.positions)-1]
			distance = (1.0 - pos.Y) * 10.0
			if distance > 0 {
				ttc = distance / speedMs
			}
		}

		// 判定告警级别
		level := AlertSafe
		if ttc > 0 && ttc < s.cfg.AlertLevels.WarningTTC {
			level = AlertCritical
			criticalCnt++
		} else if ttc > 0 && ttc < s.cfg.AlertLevels.SafeTTC {
			level = AlertWarning
			warningCnt++
		}

		pos := hist.positions[len(hist.positions)-1]
		warning := &CollisionWarning{
			TrackID:    det.TrackID,
			TTC:        ttc,
			Distance:   distance,
			SpeedMs:    speedMs,
			AlertLevel: level,
			Position:   pos,
			LastUpdate: now,
		}
		s.warnings[det.TrackID] = warning

		// 写入 Detection.Attributes
		if det.Attributes == nil {
			det.Attributes = make(map[string]any)
		}
		det.Attributes["ttc"] = ttc
		det.Attributes["collision_alert"] = string(level)
		det.Attributes["speed_ms"] = speedMs
	}

	// 写入 StageData
	result := &CollisionWarningResult{
		Warnings:    s.warnings,
		CriticalCnt: criticalCnt,
		WarningCnt:  warningCnt,
		Timestamp:   now,
	}
	core.SetStageData(ctx, string(core.DataCollisionWarning), result)

	// 每 100 帧 Debug 日志
	if ctx.FrameID%100 == 0 && len(s.warnings) > 0 {
		s.log.Debugw("collision warning stats",
			"total", len(s.warnings),
			"critical", criticalCnt,
			"warning", warningCnt,
			"ttc_threshold", s.cfg.TTCThreshold,
		)
	}

	return nil
}

// computeAvgSpeed 计算平均速度（归一化坐标/秒）
func computeAvgSpeed(positions []Point2D, timestamps []time.Time) float64 {
	if len(positions) < 2 {
		return 0
	}
	totalDist := 0.0
	totalTime := 0.0
	for i := 1; i < len(positions); i++ {
		dx := positions[i].X - positions[i-1].X
		dy := positions[i].Y - positions[i-1].Y
		totalDist += math.Sqrt(dx*dx + dy*dy)
		totalTime += timestamps[i].Sub(timestamps[i-1]).Seconds()
	}
	if totalTime <= 0 {
		return 0
	}
	return totalDist / totalTime
}

// String 用于调试
func (r *CollisionWarningResult) String() string {
	return fmt.Sprintf("CollisionWarningResult{total=%d, critical=%d, warning=%d}",
		len(r.Warnings), r.CriticalCnt, r.WarningCnt)
}

// Ensure CollisionWarningStage implements PipelineStage
var _ core.PipelineStage = (*CollisionWarningStage)(nil)
