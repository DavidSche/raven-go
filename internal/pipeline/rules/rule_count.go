package rules

import (
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/internal/pipeline/spatial"
	"github.com/DavidSche/raven-go/pkg/types"
)

// ─── CountRule ───────────────────────────────────────────────────────────

type CountRule struct {
	id      string
	roi     *types.ROI
	polygon []spatial.Point // M14: 构造期预计算归一化 polygon
	states  map[int]*core.TrackROIState
}

func NewCountRule(id string, roi *types.ROI) *CountRule {
	return &CountRule{
		id:      id,
		roi:     roi,
		polygon: NormalizePolygon(roi), // M14: 预计算
		states:  make(map[int]*core.TrackROIState),
	}
}

func (r *CountRule) ID() string         { return r.id }
func (r *CountRule) Type() string       { return RuleTypeCount } // m10
func (r *CountRule) ShouldFilter() bool { return false }

func (r *CountRule) Evaluate(detections []*types.Detection, frameWidth, frameHeight int, ctx *core.RuleContext) []*core.RuleEvent {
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
				state.IsInside = true
			}
		}
	}

	count := 0
	for _, state := range r.states {
		if state.IsInside && state.ROI.ID == r.roi.ID {
			count++
		}
	}

	if count > 0 {
		return []*core.RuleEvent{{
			EventType: "count",
			ROI:       r.roi,
			Attributes: map[string]any{
				"count": count,
			},
		}}
	}

	return nil
}

func (r *CountRule) Cleanup(now time.Time) {
	for key, state := range r.states {
		if now.Sub(state.LastSeen) > 2*time.Second {
			delete(r.states, key)
		}
	}
}
