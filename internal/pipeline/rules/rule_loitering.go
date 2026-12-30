package rules

import (
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/internal/pipeline/spatial"
	"github.com/DavidSche/raven-go/pkg/types"
)

// ─── LoiteringRule ───────────────────────────────────────────────────────

type LoiteringRule struct {
	id            string
	roi           *types.ROI
	polygon       []spatial.Point // M14: 构造期预计算归一化 polygon
	loiteringTime time.Duration
	states        map[int]*core.TrackROIState
}

func NewLoiteringRule(id string, roi *types.ROI, loiteringTime time.Duration) *LoiteringRule {
	// M15: 在构造期解析 ROI Metadata 中的 threshold/duration，避免热路径每帧类型断言
	parsedThreshold := loiteringTime
	if roi != nil && roi.Metadata != nil {
		if threshold, ok := roi.Metadata["threshold"].(float64); ok && threshold > 0 {
			parsedThreshold = time.Duration(threshold * float64(time.Second))
		}
		if dur, ok := roi.Metadata["duration"].(float64); ok && dur > 0 {
			parsedThreshold = time.Duration(dur * float64(time.Second))
		}
	}
	if parsedThreshold <= 0 {
		parsedThreshold = loiteringTime
	}

	return &LoiteringRule{
		id:            id,
		roi:           roi,
		polygon:       NormalizePolygon(roi), // M14: 预计算
		loiteringTime: parsedThreshold,
		states:        make(map[int]*core.TrackROIState),
	}
}

func (r *LoiteringRule) ID() string         { return r.id }
func (r *LoiteringRule) Type() string       { return RuleTypeLoitering } // m10
func (r *LoiteringRule) ShouldFilter() bool { return false }

func (r *LoiteringRule) Evaluate(detections []*types.Detection, frameWidth, frameHeight int, ctx *core.RuleContext) []*core.RuleEvent {
	var events []*core.RuleEvent

	// M15: loiteringThreshold 已在构造期解析，热路径直接使用
	loiteringThreshold := r.loiteringTime

	for _, det := range detections {
		if det.TrackID <= 0 {
			continue
		}
		if !r.roi.Enabled {
			continue
		}

		isInside := IsDetectionInPolygon(det, r.polygon, frameWidth, frameHeight) // M14: 使用预计算 polygon
		stateKey := det.TrackID*1000 + HashROI(r.roi.ID)

		if isInside {
			state, exists := r.states[stateKey]
			if !exists {
				state = &core.TrackROIState{
					TrackID:      det.TrackID,
					ROI:          r.roi,
					EnterTime:    ctx.Timestamp,
					LastSeen:     ctx.Timestamp,
					IsInside:     true,
					EventTrigger: make(map[string]bool),
				}
				r.states[stateKey] = state
			} else {
				state.LastSeen = ctx.Timestamp
				state.TotalTime = ctx.Timestamp.Sub(state.EnterTime)
				state.IsInside = true

				if !state.EventTrigger["loitering"] && state.TotalTime > loiteringThreshold {
					state.EventTrigger["loitering"] = true
					events = append(events, &core.RuleEvent{
						EventType: "loitering",
						ROI:       r.roi,
						Detection: det,
						TrackID:   det.TrackID,
						Duration:  state.TotalTime,
						Attributes: map[string]any{
							"duration": state.TotalTime.Seconds(),
						},
					})
				}
			}
		}
	}

	return events
}

func (r *LoiteringRule) Cleanup(now time.Time) {
	for key, state := range r.states {
		if now.Sub(state.LastSeen) > 2*time.Second {
			delete(r.states, key)
		}
	}
}
