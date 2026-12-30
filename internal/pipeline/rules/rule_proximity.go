package rules

import (
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/internal/pipeline/spatial"
	"github.com/DavidSche/raven-go/pkg/types"
)

// ─── ProximityRule ───────────────────────────────────────────────────────

type ProximityRule struct {
	id          string
	roi         *types.ROI
	polygon     []spatial.Point // M14: 构造期预计算归一化 polygon（roi 非 nil 时）
	threshold   int
	classFilter string
	cooldown    time.Duration
	states      map[int]*proximityTrackState
}

type proximityTrackState struct {
	TrackID        int
	LastAlertTime  time.Time
	AboveThreshold bool
}

func NewProximityRule(id string, roi *types.ROI, threshold int, classFilter string, cooldown time.Duration) *ProximityRule {
	return &ProximityRule{
		id:          id,
		roi:         roi,
		polygon:     NormalizePolygon(roi), // M14: 预计算
		threshold:   threshold,
		classFilter: classFilter,
		cooldown:    cooldown,
		states:      make(map[int]*proximityTrackState),
	}
}

func (r *ProximityRule) ID() string         { return r.id }
func (r *ProximityRule) Type() string       { return RuleTypeProximity } // m10
func (r *ProximityRule) ShouldFilter() bool { return false }

func (r *ProximityRule) Evaluate(detections []*types.Detection, frameWidth, frameHeight int, ctx *core.RuleContext) []*core.RuleEvent {
	var events []*core.RuleEvent

	for _, det := range detections {
		if det.TrackID <= 0 {
			continue
		}

		if r.classFilter != "" && det.ClassName != r.classFilter {
			continue
		}

		if r.roi != nil && r.roi.Enabled && len(r.polygon) >= 3 {
			if !IsDetectionInPolygon(det, r.polygon, frameWidth, frameHeight) { // M14: 使用预计算 polygon
				continue
			}
		}

		proximityPct, ok := getProximityPct(det)
		if !ok {
			continue
		}

		stateKey := det.TrackID
		state, exists := r.states[stateKey]
		if !exists {
			state = &proximityTrackState{
				TrackID:        det.TrackID,
				AboveThreshold: false,
			}
			r.states[stateKey] = state
		}

		nowAbove := proximityPct >= r.threshold

		if nowAbove && !state.AboveThreshold {
			state.AboveThreshold = true
			state.LastAlertTime = ctx.Timestamp
			events = append(events, &core.RuleEvent{
				EventType: "proximity_threshold",
				ROI:       r.roi,
				Detection: det,
				TrackID:   det.TrackID,
				Attributes: map[string]any{
					"proximity_pct": proximityPct,
					"threshold":     r.threshold,
					"direction":     "enter",
				},
			})
		} else if nowAbove && state.AboveThreshold {
			if ctx.Timestamp.Sub(state.LastAlertTime) >= r.cooldown {
				state.LastAlertTime = ctx.Timestamp
				events = append(events, &core.RuleEvent{
					EventType: "proximity_threshold",
					ROI:       r.roi,
					Detection: det,
					TrackID:   det.TrackID,
					Attributes: map[string]any{
						"proximity_pct": proximityPct,
						"threshold":     r.threshold,
						"direction":     "sustained",
					},
				})
			}
		} else if !nowAbove && state.AboveThreshold {
			state.AboveThreshold = false
			events = append(events, &core.RuleEvent{
				EventType: "proximity_threshold",
				ROI:       r.roi,
				Detection: det,
				TrackID:   det.TrackID,
				Attributes: map[string]any{
					"proximity_pct": proximityPct,
					"threshold":     r.threshold,
					"direction":     "exit",
				},
			})
		}
	}

	return events
}

func (r *ProximityRule) Cleanup(now time.Time) {
	for key, state := range r.states {
		if now.Sub(state.LastAlertTime) > 30*time.Second {
			delete(r.states, key)
		}
	}
}

func getProximityPct(det *types.Detection) (int, bool) {
	if det.Attributes == nil {
		return 0, false
	}
	v, ok := det.Attributes["proximity_pct"]
	if !ok {
		return 0, false
	}
	switch n := v.(type) {
	case int:
		return n, true
	case float64:
		return int(n), true
	case float32:
		return int(n), true
	}
	return 0, false
}
