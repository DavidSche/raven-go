package rules

import (
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/internal/pipeline/spatial"
	"github.com/DavidSche/raven-go/pkg/types"
)

// ─── IntrusionRule ───────────────────────────────────────────────────────

type IntrusionRule struct {
	id            string
	roi           *types.ROI
	polygon       []spatial.Point // M14: 构造期预计算归一化 polygon
	states        map[int]*core.TrackROIState
	cooldown      time.Duration
	dwellInterval time.Duration
}

func NewIntrusionRule(id string, roi *types.ROI) *IntrusionRule {
	return &IntrusionRule{
		id:            id,
		roi:           roi,
		polygon:       NormalizePolygon(roi), // M14: 预计算
		states:        make(map[int]*core.TrackROIState),
		cooldown:      5 * time.Second,
		dwellInterval: 3 * time.Second,
	}
}

func (r *IntrusionRule) ID() string         { return r.id }
func (r *IntrusionRule) Type() string       { return RuleTypeIntrusion } // m10
func (r *IntrusionRule) ShouldFilter() bool { return false }

func (r *IntrusionRule) Evaluate(detections []*types.Detection, frameWidth, frameHeight int, ctx *core.RuleContext) []*core.RuleEvent {
	var events []*core.RuleEvent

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

				events = append(events, &core.RuleEvent{
					EventType: "enter_region",
					ROI:       r.roi,
					Detection: det,
					TrackID:   det.TrackID,
					Duration:  0,
				})
			} else {
				wasInside := state.IsInside
				state.LastSeen = ctx.Timestamp
				state.IsInside = true

				if !wasInside {
					state.EnterTime = ctx.Timestamp
					state.EventTrigger = make(map[string]bool)
					events = append(events, &core.RuleEvent{
						EventType: "enter_region",
						ROI:       r.roi,
						Detection: det,
						TrackID:   det.TrackID,
						Duration:  0,
					})
				} else {
					dwellDuration := ctx.Timestamp.Sub(state.EnterTime)

					if dwellDuration >= r.dwellInterval {
						if !state.EventTrigger["dwell"] {
							state.EventTrigger["dwell"] = true
							events = append(events, &core.RuleEvent{
								EventType: "dwell",
								ROI:       r.roi,
								Detection: det,
								TrackID:   det.TrackID,
								Duration:  dwellDuration,
							})
						} else if ctx.Timestamp.Sub(state.LastDwellTime) >= r.dwellInterval {
							state.LastDwellTime = ctx.Timestamp
							events = append(events, &core.RuleEvent{
								EventType: "dwell",
								ROI:       r.roi,
								Detection: det,
								TrackID:   det.TrackID,
								Duration:  dwellDuration,
							})
						}
					}

					if ctx.Timestamp.Sub(state.EnterTime) >= r.cooldown {
						state.EnterTime = ctx.Timestamp
						events = append(events, &core.RuleEvent{
							EventType: "intrusion",
							ROI:       r.roi,
							Detection: det,
							TrackID:   det.TrackID,
							Duration:  dwellDuration,
						})
					}
				}
			}
		} else {
			state, exists := r.states[stateKey]
			if exists && state.IsInside {
				dwellDuration := ctx.Timestamp.Sub(state.EnterTime)
				state.IsInside = false
				state.LastSeen = ctx.Timestamp
				state.EventTrigger = make(map[string]bool)

				events = append(events, &core.RuleEvent{
					EventType: "leave_region",
					ROI:       r.roi,
					Detection: det,
					TrackID:   det.TrackID,
					Duration:  dwellDuration,
				})
			}
		}
	}

	return events
}

func (r *IntrusionRule) Cleanup(now time.Time) {
	for key, state := range r.states {
		if now.Sub(state.LastSeen) > 2*time.Second {
			delete(r.states, key)
		}
	}
}
