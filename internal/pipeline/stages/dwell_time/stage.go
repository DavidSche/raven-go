package dwell_time

import (
	"fmt"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/logger"
)

// DwellEntry — 单个 Track 的驻留记录
type DwellEntry struct {
	TrackID      int       `json:"track_id"`
	EnterTime    time.Time `json:"enter_time"`
	LastSeen     time.Time `json:"last_seen"`
	ExitTime     time.Time `json:"exit_time,omitempty"`
	DwellMs      int64     `json:"dwell_ms"`      // 当前累计驻留毫秒
	CumulativeMs int64     `json:"cumulative_ms"` // 历史累计驻留毫秒（ResetOnExit=false 时有意义）
	State        string    `json:"state"`         // "inside" / "exited" / "expired"
}

// DwellTimeResult — StageData 中的驻留结果
type DwellTimeResult struct {
	Entries   map[int]*DwellEntry `json:"entries"`
	Active    int                 `json:"active"`       // 当前在区域内的 Track 数
	Threshold int64               `json:"threshold_ms"` // 阈值（ms）
	Timestamp time.Time           `json:"timestamp"`
}

// DwellTimeStage — 计算 Track 在 ROI 区域内的驻留时间
//
// 算法：
//  1. 读取 ctx.Detections，获取当前帧所有检测目标（含 TrackID）
//  2. 维护 TrackID → DwellEntry 的映射
//  3. Track 出现 → 记录/更新 EnterTime + LastSeen
//  4. Track 消失（连续 maxMissFrames 帧）→ 标记 exited，记录 ExitTime
//  5. 计算 DwellMs = LastSeen - EnterTime
//  6. 超过 ThresholdMs 的 Entry 写入 StageData.DataDwellTime
//
// 设计要点：
//   - 并发安全：Stage 本身单 goroutine 调用，但为防御性编程加 mutex
//   - 内存控制：MaxTracks 限制，超出时淘汰最久未活跃的 Entry
//   - 性能：每 100 帧 Debug 一次日志
type DwellTimeStage struct {
	cfg       *DwellTimeConfig
	log       *zap.SugaredLogger
	mu        sync.Mutex
	entries   map[int]*DwellEntry
	trackSet  map[int]bool // 构造期缓存：限定 TrackID 集合，空表示全部
	allTracks bool
	// 跟踪丢失帧数（用于判定 exited）
	missCount map[int]int
}

// NewDwellTimeStage creates a new DwellTimeStage.
func NewDwellTimeStage(cfg *DwellTimeConfig) *DwellTimeStage {
	if cfg == nil {
		cfg = &DwellTimeConfig{
			ThresholdMs: 5000,
			MaxTracks:   256,
			ResetOnExit: true,
		}
	}
	if cfg.ThresholdMs <= 0 {
		cfg.ThresholdMs = 5000
	}
	if cfg.MaxTracks <= 0 {
		cfg.MaxTracks = 256
	}

	trackSet := make(map[int]bool, len(cfg.TrackIDs))
	for _, id := range cfg.TrackIDs {
		trackSet[id] = true
	}

	return &DwellTimeStage{
		cfg:       cfg,
		log:       logger.With(zap.String("stage", core.StageDwellTime)),
		entries:   make(map[int]*DwellEntry, cfg.MaxTracks),
		trackSet:  trackSet,
		allTracks: len(cfg.TrackIDs) == 0,
		missCount: make(map[int]int, cfg.MaxTracks),
	}
}

func (s *DwellTimeStage) Name() string { return core.StageDwellTime }

func (s *DwellTimeStage) ShouldProcess(ctx *core.PipelineContext) bool {
	// 有检测目标或已有驻留记录时处理
	return len(ctx.Detections) > 0 || len(s.entries) > 0
}

const maxMissFrames = 30 // 连续 30 帧未见即判定 exited（约 1 秒 @30fps）

func (s *DwellTimeStage) Process(ctx *core.PipelineContext) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := ctx.Timestamp

	// 标记本帧出现的 Track
	seenThisFrame := make(map[int]bool, len(ctx.Detections))
	for _, det := range ctx.Detections {
		if det.TrackID <= 0 {
			continue
		}
		if !s.allTracks && !s.trackSet[det.TrackID] {
			continue
		}
		seenThisFrame[det.TrackID] = true

		entry, exists := s.entries[det.TrackID]
		if !exists {
			// 新 Track 进入
			if len(s.entries) >= s.cfg.MaxTracks {
				s.evictOldest()
			}
			entry = &DwellEntry{
				TrackID:   det.TrackID,
				EnterTime: now,
				LastSeen:  now,
				State:     "inside",
			}
			s.entries[det.TrackID] = entry
		} else {
			// 已有 Track 更新
			entry.LastSeen = now
			if entry.State == "exited" {
				// 重新进入
				if s.cfg.ResetOnExit {
					entry.EnterTime = now
					entry.DwellMs = 0
				}
				entry.State = "inside"
				entry.ExitTime = time.Time{}
			}
			entry.DwellMs = now.Sub(entry.EnterTime).Milliseconds()
		}
		delete(s.missCount, det.TrackID)
	}

	// 处理本帧未出现的 Track
	for id, entry := range s.entries {
		if seenThisFrame[id] {
			continue
		}
		s.missCount[id]++
		if s.missCount[id] >= maxMissFrames && entry.State == "inside" {
			// 判定离开
			entry.State = "exited"
			entry.ExitTime = now
			entry.DwellMs = entry.LastSeen.Sub(entry.EnterTime).Milliseconds()
			entry.CumulativeMs += entry.DwellMs
			delete(s.missCount, id)
		}
	}

	// 清理过期 exited 记录（超过 5 分钟）
	expireCutoff := now.Add(-5 * time.Minute)
	for id, entry := range s.entries {
		if entry.State == "exited" && !entry.ExitTime.IsZero() && entry.ExitTime.Before(expireCutoff) {
			delete(s.entries, id)
			delete(s.missCount, id)
		}
	}

	// 统计 active 数
	active := 0
	for _, entry := range s.entries {
		if entry.State == "inside" {
			active++
		}
	}

	// 写入 StageData
	result := &DwellTimeResult{
		Entries:   s.entries,
		Active:    active,
		Threshold: int64(s.cfg.ThresholdMs),
		Timestamp: now,
	}
	core.SetStageData(ctx, string(core.DataDwellTime), result)

	// 将驻留时间写入 Detection.Attributes，供 rule_engine 和 overlay 消费
	for _, det := range ctx.Detections {
		if det.TrackID <= 0 {
			continue
		}
		if entry, ok := s.entries[det.TrackID]; ok {
			if det.Attributes == nil {
				det.Attributes = make(map[string]any)
			}
			det.Attributes["dwell_ms"] = entry.DwellMs
			det.Attributes["dwell_state"] = entry.State
		}
	}

	// 每 100 帧 Debug 日志
	if ctx.FrameID%100 == 0 && len(s.entries) > 0 {
		s.log.Debugw("dwell time stats",
			"active", active,
			"total_tracked", len(s.entries),
			"threshold_ms", s.cfg.ThresholdMs,
		)
	}

	return nil
}

// evictOldest 淘汰最久未活跃的 Entry
func (s *DwellTimeStage) evictOldest() {
	var oldestID int
	var oldestTime time.Time
	first := true
	for id, entry := range s.entries {
		if first || entry.LastSeen.Before(oldestTime) {
			oldestID = id
			oldestTime = entry.LastSeen
			first = false
		}
	}
	if !first {
		delete(s.entries, oldestID)
		delete(s.missCount, oldestID)
	}
}

// String 用于调试
func (r *DwellTimeResult) String() string {
	return fmt.Sprintf("DwellTimeResult{active=%d, total=%d, threshold=%dms}",
		r.Active, len(r.Entries), r.Threshold)
}

// Ensure DwellTimeStage implements PipelineStage
var _ core.PipelineStage = (*DwellTimeStage)(nil)
