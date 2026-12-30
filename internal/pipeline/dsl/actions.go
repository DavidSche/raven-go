package dsl

import (
	"fmt"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

type ActionExecutor interface {
	Execute(state *DSLObjectState, det *types.Detection, ctx *RuleContext, evalCtx *EvalContext) *RuleEvent
	SetRuleID(ruleID string)
}

type AlertAction struct {
	EventType string
	Cooldown  float64
	ruleID    string
}

type CountAction struct {
	Key       string
	WindowSec int
	RegionID  string
	ruleID    string
}

type FilterAction struct {
	ruleID string
}

type TagAction struct {
	Key    string
	Value  any
	ruleID string
}

func setActionRuleID(action ActionExecutor, ruleID string) {
	action.SetRuleID(ruleID)
}

func (a *AlertAction) SetRuleID(id string)  { a.ruleID = id }
func (a *CountAction) SetRuleID(id string)  { a.ruleID = id }
func (a *FilterAction) SetRuleID(id string) { a.ruleID = id }
func (a *TagAction) SetRuleID(id string)    { a.ruleID = id }

func ParseActionExecutor(a Action) (ActionExecutor, error) {
	// Try core.ComponentRegistry first
	if factory, ok := core.GetComponentFactory(core.ComponentAction, a.Action); ok {
		if fn, ok := factory.(core.ActionFactory); ok {
			executor, err := fn(a.Params)
			if err != nil {
				return nil, fmt.Errorf("action %q: %w", a.Action, err)
			}
			if ae, ok := executor.(ActionExecutor); ok {
				return ae, nil
			}
			return nil, fmt.Errorf("action %q: executor does not implement ActionExecutor", a.Action)
		}
	}

	// Fallback to legacy registry
	executor, err := GlobalRegistry().CreateExecutor(a.Action, a.Params)
	if err != nil {
		return nil, fmt.Errorf("unknown action: %s", a.Action)
	}
	return executor, nil
}

func (a *AlertAction) Execute(state *DSLObjectState, det *types.Detection, ctx *RuleContext, evalCtx *EvalContext) *RuleEvent {
	// aggregate 路径以 Execute(nil, nil, ...) 调用（无目标级 state），必须容错
	if a.Cooldown > 0 && state != nil {
		eventKey := a.EventType
		if lastTime, ok := state.GetLastAlertTime(eventKey); ok {
			if evalCtx.Timestamp.Sub(lastTime).Seconds() < a.Cooldown {
				return nil
			}
		}
		state.SetLastAlertTime(a.EventType, evalCtx.Timestamp)
	}

	trackID := 0
	if det != nil {
		trackID = det.TrackID
	}

	attrs := map[string]any{
		"event_type": a.EventType,
		"rule_id":    a.ruleID,
	}
	if state != nil {
		for k, v := range state.CopyAttributes() {
			attrs[k] = v
		}
	}

	if a.EventType == "cross_line" && state != nil {
		dirs := state.GetAllCrossedLineDirs()
		if len(dirs) > 0 {
			attrs["cross_line_dirs"] = dirs
			for lineID, dir := range dirs {
				attrs["direction"] = dir
				attrs["line_id"] = lineID
				break
			}
		}
		// Add cumulative count from CountAction
		if evalCtx.CumulativeCounts != nil {
			for key, count := range evalCtx.CumulativeCounts {
				if count > 0 {
					attrs["count"] = count
					attrs["count_key"] = key
					// Add direction-specific counts using the same mapping as CountAction.
					if evalCtx.CumulativeDirectionCounts != nil {
						if dirCounts, ok := evalCtx.CumulativeDirectionCounts[key]; ok {
							attrs["in_count"] = dirCounts["forward"]
							attrs["out_count"] = dirCounts["backward"]
						}
					}
					break
				}
			}
		}
	}

	return &RuleEvent{
		EventType:  a.EventType,
		Detection:  det,
		TrackID:    trackID,
		Attributes: attrs,
	}
}

func (a *CountAction) Execute(state *DSLObjectState, det *types.Detection, ctx *RuleContext, evalCtx *EvalContext) *RuleEvent {
	trackID := 0
	if det != nil {
		trackID = det.TrackID
	}

	countKey := a.Key + ":" + a.RegionID
	if evalCtx.CumulativeCounts == nil {
		evalCtx.CumulativeCounts = make(map[string]int)
	}
	if evalCtx.CumulativeDirectionCounts == nil {
		evalCtx.CumulativeDirectionCounts = make(map[string]map[string]int)
	}

	// Get direction for this track crossing this line
	direction := ""
	if a.RegionID != "" && state != nil {
		direction = state.GetCrossedLineDir(a.RegionID)
	}

	if evalCtx.AggResult != nil {
		// Aggregate mode: use AggResult.Count as the frame count, accumulate it
		evalCtx.CumulativeCounts[countKey] += evalCtx.AggResult.Count
	} else if trackID > 0 {
		// Per-track mode: increment only if this TrackID hasn't been counted for this region yet
		if evalCtx.CountedTracks == nil {
			evalCtx.CountedTracks = make(map[string]map[int]bool)
		}
		if evalCtx.CountedTrackDirs == nil {
			evalCtx.CountedTrackDirs = make(map[string]map[int]string)
		}
		regionTracks, exists := evalCtx.CountedTracks[a.RegionID]
		if !exists {
			regionTracks = make(map[int]bool)
			evalCtx.CountedTracks[a.RegionID] = regionTracks
		}
		regionDirs, dirExists := evalCtx.CountedTrackDirs[a.RegionID]
		if !dirExists {
			regionDirs = make(map[int]string)
			evalCtx.CountedTrackDirs[a.RegionID] = regionDirs
		}
		if !regionTracks[trackID] {
			regionTracks[trackID] = true
			regionDirs[trackID] = direction
			evalCtx.CumulativeCounts[countKey]++
			// Increment direction-specific count
			if direction != "" {
				if evalCtx.CumulativeDirectionCounts[countKey] == nil {
					evalCtx.CumulativeDirectionCounts[countKey] = make(map[string]int)
				}
				evalCtx.CumulativeDirectionCounts[countKey][direction]++
			}
		}
	}
	cumulativeCount := evalCtx.CumulativeCounts[countKey]

	attrs := map[string]any{
		"count":   cumulativeCount,
		"key":     a.Key,
		"rule_id": a.ruleID,
	}

	// Add direction info for line crossing events
	if direction != "" {
		attrs["direction"] = direction
	}

	// Add direction-specific cumulative counts (in_count / out_count).
	// "forward" maps to IN and "backward" maps to OUT to match the
	// existing DSL tests and cross_line_dir semantics.
	dirCounts := evalCtx.CumulativeDirectionCounts[countKey]
	if dirCounts != nil {
		attrs["in_count"] = dirCounts["forward"]
		attrs["out_count"] = dirCounts["backward"]
	}

	return &RuleEvent{
		EventType:  "count",
		Detection:  det,
		TrackID:    trackID,
		Attributes: attrs,
	}
}

func (a *FilterAction) Execute(state *DSLObjectState, det *types.Detection, ctx *RuleContext, evalCtx *EvalContext) *RuleEvent {
	trackID := 0
	if det != nil {
		trackID = det.TrackID
	}
	return &RuleEvent{
		EventType:  "filter",
		Detection:  det,
		TrackID:    trackID,
		Attributes: map[string]any{"filtered": true},
	}
}

func (a *TagAction) Execute(state *DSLObjectState, det *types.Detection, ctx *RuleContext, evalCtx *EvalContext) *RuleEvent {
	// aggregate 路径无 state：无目标可标记，静默跳过
	if state == nil {
		return nil
	}
	state.SetAttribute(a.Key, a.Value)
	return nil
}
