// Package utils 提供通用工具函数
// filter.go 实现检测结果过滤功能
package utils

import (
	"sync"
	"time"

	"github.com/DavidSche/raven-go/pkg/types"
)

// FilterConfig 过滤配置
// 定义检测结果过滤的规则
type FilterConfig struct {
	MinBoxSize    int
	MinConf       float32
	MaxObjects    int
	FilterClasses []int

	// 时间过滤参数
	MinFrames  int // 目标至少连续存在 N 帧才输出，默认 1（不启用）
	CooldownMs int // 目标消失后 N 毫秒内不再重复触发，默认 0（不启用）
}

// DefaultFilterConfig 返回默认过滤配置
func DefaultFilterConfig() *FilterConfig {
	return &FilterConfig{
		MinBoxSize:    30,
		MinConf:       0.0,
		MaxObjects:    0,
		FilterClasses: nil,
		MinFrames:     1,
		CooldownMs:    0,
	}
}

// TemporalFilterState 时间过滤状态
// 跟踪每个目标的连续帧计数和冷却时间
type TemporalFilterState struct {
	mu sync.Mutex

	// trackID -> 连续检测到的帧数
	frameCounts map[int]int
	// trackID -> 最后可见时间
	lastSeen map[int]time.Time
	// trackID -> 上次输出时间（用于冷却期判断）
	lastOutput map[int]time.Time
}

// NewTemporalFilterState 创建时间过滤状态
func NewTemporalFilterState() *TemporalFilterState {
	return &TemporalFilterState{
		frameCounts: make(map[int]int),
		lastSeen:    make(map[int]time.Time),
		lastOutput:  make(map[int]time.Time),
	}
}

// FilterDetections 过滤检测结果
// 根据配置规则过滤不符合条件的检测结果
func FilterDetections(detections []*types.Detection, cfg *FilterConfig) []*types.Detection {
	if cfg == nil {
		cfg = DefaultFilterConfig()
	}

	filtered := make([]*types.Detection, 0, len(detections))

	for _, det := range detections {
		if !shouldKeepDetection(det, cfg) {
			continue
		}
		filtered = append(filtered, det)

		if cfg.MaxObjects > 0 && len(filtered) >= cfg.MaxObjects {
			break
		}
	}

	return filtered
}

// FilterDetectionsTemporal 带时间过滤的检测结果过滤
// 在基础过滤之上增加 MinFrames（防闪烁）和 CooldownMs（防抖动）逻辑
func FilterDetectionsTemporal(detections []*types.Detection, cfg *FilterConfig, state *TemporalFilterState) []*types.Detection {
	if cfg == nil {
		cfg = DefaultFilterConfig()
	}
	if state == nil {
		return FilterDetections(detections, cfg)
	}

	// 如果时间过滤未启用，走快速路径
	if cfg.MinFrames <= 1 && cfg.CooldownMs <= 0 {
		return FilterDetections(detections, cfg)
	}

	state.mu.Lock()
	defer state.mu.Unlock()

	now := time.Now()

	// 基础过滤
	basicFiltered := FilterDetections(detections, cfg)

	// 构建当前帧中可见的 trackID 集合
	currentTracks := make(map[int]bool, len(basicFiltered))
	for _, det := range basicFiltered {
		if det.TrackID != 0 {
			currentTracks[det.TrackID] = true
		}
	}

	// 更新帧计数和最后可见时间
	for trackID := range currentTracks {
		state.frameCounts[trackID]++
		state.lastSeen[trackID] = now
	}

	// 对于没有 TrackID 的检测，直接通过（无法做时间过滤）
	result := make([]*types.Detection, 0, len(basicFiltered))

	for _, det := range basicFiltered {
		if det.TrackID == 0 {
			result = append(result, det)
			continue
		}

		trackID := det.TrackID
		count := state.frameCounts[trackID]

		// MinFrames 检查：连续帧数不足则跳过
		if cfg.MinFrames > 1 && count < cfg.MinFrames {
			continue
		}

		// CooldownMs 检查：目标当前不可见且在冷却期内则保留
		// （目标刚消失，还在冷却期内，视为仍然存在）
		if cfg.CooldownMs > 0 {
			if lastOutput, ok := state.lastOutput[trackID]; ok {
				if !currentTracks[trackID] {
					elapsed := now.Sub(lastOutput).Milliseconds()
					if elapsed < int64(cfg.CooldownMs) {
						// 在冷却期内，保留该目标（使用上次输出时的检测结果）
						continue
					}
				}
			}
		}

		state.lastOutput[trackID] = now
		result = append(result, det)

		if cfg.MaxObjects > 0 && len(result) >= cfg.MaxObjects {
			break
		}
	}

	// 清理长时间不可见的目标状态
	cleanupThreshold := 30 * time.Second
	for trackID, lastSeen := range state.lastSeen {
		if now.Sub(lastSeen) > cleanupThreshold {
			delete(state.frameCounts, trackID)
			delete(state.lastSeen, trackID)
			delete(state.lastOutput, trackID)
		}
	}

	return result
}

// shouldKeepDetection 判断是否保留检测结果
// 检查置信度、边界框大小和类别是否符合过滤条件
func shouldKeepDetection(det *types.Detection, cfg *FilterConfig) bool {
	if det.Score < cfg.MinConf {
		return false
	}

	boxWidth := det.Box.Max.X - det.Box.Min.X
	boxHeight := det.Box.Max.Y - det.Box.Min.Y
	if boxWidth < cfg.MinBoxSize || boxHeight < cfg.MinBoxSize {
		return false
	}

	if len(cfg.FilterClasses) > 0 {
		keep := false
		for _, classID := range cfg.FilterClasses {
			if det.ClassID == classID {
				keep = true
				break
			}
		}
		if !keep {
			return false
		}
	}

	return true
}
