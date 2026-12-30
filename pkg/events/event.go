// event.go
// 事件定义模块
//
// 功能说明：
// 本模块定义了系统中使用的事件类型、事件结构和事件过滤器。
// 事件用于在系统各组件之间传递检测、告警等信息。
//
// 事件类型：
// - ROI进入/离开事件
// - 徘徊检测事件
// - 入侵检测事件
// - 目标计数事件
// - 自定义事件

package events

import (
	"time"

	"github.com/DavidSche/raven-go/pkg/types"
)

// EventType 事件类型枚举
type EventType string

const (
	EventROIEnter    EventType = "roi_enter"
	EventROIExit     EventType = "roi_exit"
	EventIntrusion   EventType = "intrusion"
	EventDwell       EventType = "dwell"
	EventExclusion   EventType = "exclusion"
	EventCrossLine   EventType = "cross_line"
	EventLoitering   EventType = "loitering"
	EventObjectCount EventType = "count"
	EventCustom      EventType = "custom"
)

// EventPriority 事件优先级枚举
type EventPriority int

const (
	// PriorityLow 低优先级：普通信息事件
	PriorityLow EventPriority = 0
	// PriorityNormal 普通优先级：默认事件优先级
	PriorityNormal EventPriority = 1
	// PriorityHigh 高优先级：重要事件
	PriorityHigh EventPriority = 2
	// PriorityCritical 关键优先级：紧急事件，需要立即处理
	PriorityCritical EventPriority = 3
)

// ParsePriority 将优先级字符串转换为 EventPriority。
// 不支持的字符串返回 PriorityNormal。
func ParsePriority(s string) EventPriority {
	switch s {
	case "low":
		return PriorityLow
	case "normal":
		return PriorityNormal
	case "high":
		return PriorityHigh
	case "critical":
		return PriorityCritical
	default:
		return PriorityNormal
	}
}

// PriorityString 将 EventPriority 转换为字符串表示。
// M8: 统一替代 pipeline.priorityStr 与 pipeline.priorityString 两份不一致实现。
// 未知值返回 "low"（与 stage_rule_engine.priorityString 默认行为一致，更安全）。
func PriorityString(p EventPriority) string {
	switch p {
	case PriorityCritical:
		return "critical"
	case PriorityHigh:
		return "high"
	case PriorityNormal:
		return "normal"
	case PriorityLow:
		return "low"
	default:
		return "low"
	}
}

// Event 事件结构
// 包含事件的完整信息，用于事件传递和处理
type Event struct {
	Type       EventType        `json:"type"`
	ChannelID  string           `json:"channel_id"`
	ScenarioID string           `json:"scenario_id,omitempty"`
	Timestamp  time.Time        `json:"timestamp"`
	StreamPTS  time.Duration    `json:"stream_pts"`
	Priority   EventPriority    `json:"priority"`
	ROI        *types.ROI       `json:"roi,omitempty"`
	Detection  *types.Detection `json:"detection,omitempty"`
	TrackID    int              `json:"track_id,omitempty"`
	Duration   time.Duration    `json:"duration,omitempty"`
	Attributes map[string]any   `json:"attributes,omitempty"`
}

// EventHandler 事件处理函数类型
type EventHandler func(*Event)

// EventFilter 事件过滤器函数类型
// 返回true表示事件通过过滤器
type EventFilter func(*Event) bool

// ChannelFilter 创建通道过滤器
// 只处理指定通道的事件
// 参数:
//   - channelID: 通道ID
//
// 返回:
//   - EventFilter: 通道过滤器函数
func ChannelFilter(channelID string) EventFilter {
	return func(e *Event) bool { return e.ChannelID == channelID }
}

func ScenarioFilter(scenarioID string) EventFilter {
	return func(e *Event) bool { return e.ScenarioID == scenarioID }
}

// TypeFilter 创建事件类型过滤器
// 只处理指定类型的事件
// 参数:
//   - eventTypes: 允许的事件类型列表
//
// 返回:
//   - EventFilter: 类型过滤器函数
func TypeFilter(eventTypes ...EventType) EventFilter {
	set := make(map[EventType]bool, len(eventTypes))
	for _, t := range eventTypes {
		set[t] = true
	}
	return func(e *Event) bool { return set[e.Type] }
}

// PriorityFilter 创建优先级过滤器
// 只处理不低于指定优先级的事件
// 参数:
//   - minPriority: 最小优先级
//
// 返回:
//   - EventFilter: 优先级过滤器函数
func PriorityFilter(minPriority EventPriority) EventFilter {
	return func(e *Event) bool { return e.Priority >= minPriority }
}

// CompositeFilter 创建组合过滤器
// 组合多个过滤器，事件必须通过所有过滤器
// 参数:
//   - filters: 过滤器列表
//
// 返回:
//   - EventFilter: 组合过滤器函数
func CompositeFilter(filters ...EventFilter) EventFilter {
	return func(e *Event) bool {
		for _, f := range filters {
			if !f(e) {
				return false
			}
		}
		return true
	}
}
