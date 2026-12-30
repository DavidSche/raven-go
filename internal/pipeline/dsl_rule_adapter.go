package pipeline

import (
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/internal/pipeline/dsl"
	"github.com/DavidSche/raven-go/internal/pipeline/engine"
	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/types"
)

type DSLRuleAdapter struct {
	rule   *dsl.DSLRule
	roiMgr core.ROIManagerRef
}

// timelineStoreAdapter bridges core.FrameTimelineStorer to dsl.TimelineStore.
type timelineStoreAdapter struct {
	core.FrameTimelineStorer
}

func (a timelineStoreAdapter) QueryTemporal(channelID string, centerPTS time.Duration, window time.Duration) *dsl.TemporalResult {
	v := a.FrameTimelineStorer.QueryTemporal(channelID, centerPTS, window)
	if v == nil {
		return nil
	}
	tr, ok := v.(*engine.TemporalResult)
	if !ok || tr == nil {
		return nil
	}
	return &dsl.TemporalResult{
		DetectResult: toDSLModelResult(tr.DetectResult),
		SegResult:    toDSLModelResult(tr.SegResult),
		OCRResult:    toDSLModelResult(tr.OCRResult),
		PoseResult:   toDSLModelResult(tr.PoseResult),
	}
}

func (a timelineStoreAdapter) LatestModelResult(channelID string, modelKey string) *dsl.ModelResult {
	v := a.FrameTimelineStorer.LatestModelResult(channelID, modelKey)
	if v == nil {
		return nil
	}
	mr, ok := v.(*engine.ModelResult)
	if !ok || mr == nil {
		return nil
	}
	return toDSLModelResult(mr)
}

func toDSLModelResult(mr *engine.ModelResult) *dsl.ModelResult {
	if mr == nil {
		return nil
	}
	return &dsl.ModelResult{
		ModelKey:    mr.ModelKey,
		FrameID:     mr.FrameID,
		Detections:  mr.Detections,
		ProcessTime: mr.ProcessTime,
		StreamPTS:   mr.StreamPTS,
	}
}

func NewDSLRuleAdapter(rule *dsl.DSLRule, roiMgr core.ROIManagerRef) *DSLRuleAdapter {
	return &DSLRuleAdapter{rule: rule, roiMgr: roiMgr}
}

func (a *DSLRuleAdapter) ID() string   { return a.rule.ID() }
func (a *DSLRuleAdapter) Type() string { return a.rule.Type() }

func (a *DSLRuleAdapter) Evaluate(detections []*types.Detection, frameWidth, frameHeight int, ctx *core.RuleContext) []*core.RuleEvent {
	dslCtx := &dsl.RuleContext{
		ChannelID:     ctx.ChannelID,
		FrameID:       ctx.FrameID,
		StreamPTS:     ctx.StreamPTS,
		Frame:         ctx.Frame,
		Timestamp:     ctx.Timestamp,
		TimelineStore: timelineStoreAdapter{ctx.TimelineStore},
	}

	dslEvents := a.rule.Evaluate(detections, frameWidth, frameHeight, dslCtx)
	if len(dslEvents) == 0 {
		return nil
	}

	events := make([]*core.RuleEvent, 0, len(dslEvents))
	for _, de := range dslEvents {
		var roi *types.ROI
		if de.ROI != nil {
			roiID := de.ROI.GetID()
			roi = a.roiMgr.GetRegion(roiID)
			// For line-type ROIs, GetRegion returns nil since lines are stored separately.
			// Construct a minimal ROI from the line definition so that PolygonID is preserved.
			if roi == nil {
				// M2: 使用 ROIManagerRef 接口方法 GetLineRef 替代运行时类型断言
				line := a.roiMgr.GetLineRef(roiID)
				if line.ID != "" {
					roi = &types.ROI{
						ID:      line.ID,
						Name:    line.Name,
						Type:    "line",
						Enabled: true,
					}
					logger.Infow("DSLRuleAdapter: GetRegion returned nil, using GetLineRef fallback",
						"roiID", roiID,
						"lineID", line.ID,
						"lineName", line.Name,
					)
				} else {
					logger.Warnw("DSLRuleAdapter: ROI not found in regions or lines",
						"roiID", roiID,
						"eventType", de.EventType,
					)
				}
			}
		} else {
			logger.Infow("DSLRuleAdapter: event has nil ROI",
				"eventType", de.EventType,
			)
		}
		events = append(events, &core.RuleEvent{
			EventType:  de.EventType,
			ROI:        roi,
			Detection:  de.Detection,
			TrackID:    de.TrackID,
			Duration:   de.Duration,
			Attributes: de.Attributes,
		})
	}
	return events
}

func (a *DSLRuleAdapter) Cleanup(now time.Time) {
	a.rule.Cleanup(now)
}
