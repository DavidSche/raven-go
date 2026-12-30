package pipeline

import (
	"fmt"
	"maps"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/events"
	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/types"
)

// RuleEngineStageV2 evaluates rules against detections.
type RuleEngineStageV2 struct {
	Engine    core.RuleEvaluator
	RuleTypes map[string]config.RuleTypeConfig
}

func NewRuleEngineStageV2(engine core.RuleEvaluator, ruleTypes map[string]config.RuleTypeConfig) *RuleEngineStageV2 {
	return &RuleEngineStageV2{
		Engine:    engine,
		RuleTypes: ruleTypes,
	}
}

func (s *RuleEngineStageV2) Name() string { return core.StageRuleEngine }

func isAnomalyPipelineContext(ctx *core.PipelineContext) bool {
	if ctx == nil {
		return false
	}
	if ctx.Result != nil && ctx.Result.Anomaly != nil {
		return true
	}
	for _, det := range ctx.Detections {
		if det != nil && det.Source == types.DetectionSourceAnomaly && det.ScoreSemantics == types.ScoreSemanticsAnomalyPeak {
			return true
		}
	}
	return false
}

func (s *RuleEngineStageV2) ShouldProcess(ctx *core.PipelineContext) bool {
	if s.Engine == nil {
		return false
	}
	if isAnomalyPipelineContext(ctx) {
		return true
	}

	hasTrackID := false
	for _, det := range ctx.Detections {
		if det.TrackID > 0 {
			hasTrackID = true
			break
		}
	}
	hasROIRules := s.Engine.HasROIRules()
	hasGlobalRules := s.Engine.HasGlobalRules()
	hasRules := hasROIRules || hasGlobalRules
	if ctx.FrameID%300 == 0 {
		logger.Infow("rule_engine ShouldProcess check",
			"frameID", ctx.FrameID,
			"hasTrackID", hasTrackID,
			"hasROIRules", hasROIRules,
			"hasGlobalRules", hasGlobalRules,
			"detectionCount", len(ctx.Detections),
		)
	}
	return hasTrackID && hasRules
}

func (s *RuleEngineStageV2) Process(ctx *core.PipelineContext) error {
	if s.Engine == nil {
		return nil
	}

	ruleCtx := &core.RuleContext{
		ChannelID:     ctx.ChannelID,
		FrameID:       ctx.FrameID,
		StreamPTS:     ctx.StreamPTS,
		Frame:         ctx.FrameImage,
		Timestamp:     ctx.Timestamp,
		TimelineStore: ctx.TimelineStore,
	}

	var filteredDetections []*types.Detection
	var ruleEvents []*core.RuleEvent

	if isAnomalyPipelineContext(ctx) {
		anomalyEngine, ok := s.Engine.(*AnomalyRuleEngine)
		if !ok {
			return fmt.Errorf("anomaly pipeline requires *pipeline.AnomalyRuleEngine, got %T", s.Engine)
		}
		if ctx.Result != nil {
			ruleCtx.Anomaly = ctx.Result.Anomaly
		}
		filteredDetections, ruleEvents = anomalyEngine.Process(ctx.Detections, ctx.FrameWidth, ctx.FrameHeight, ruleCtx)
	} else if anomalyEngine, ok := s.Engine.(*AnomalyRuleEngine); ok {
		filteredDetections, ruleEvents = anomalyEngine.Engine.Process(ctx.Detections, ctx.FrameWidth, ctx.FrameHeight, ruleCtx)
	} else {
		filteredDetections, ruleEvents = s.Engine.Process(ctx.Detections, ctx.FrameWidth, ctx.FrameHeight, ruleCtx)
	}

	if len(ruleEvents) > 0 {
		logger.Infow("rule engine generated events",
			"channelID", ctx.ChannelID,
			"frameID", ctx.FrameID,
			"eventCount", len(ruleEvents),
		)
	} else if ctx.FrameID%300 == 0 {
		if ce := logger.L().Desugar().Check(zapcore.InfoLevel, "rule engine no events"); ce != nil {
			trackIDs := make([]int, 0, len(filteredDetections))
			for _, det := range filteredDetections {
				trackIDs = append(trackIDs, det.TrackID)
			}
			ce.Write(
				zap.String("channelID", ctx.ChannelID),
				zap.Int64("frameID", ctx.FrameID),
				zap.Int("detectionCount", len(filteredDetections)),
				zap.Ints("trackIDs", trackIDs),
				zap.Bool("hasROIRules", s.Engine.HasROIRules()),
				zap.Bool("hasGlobalRules", s.Engine.HasGlobalRules()),
			)
		}
	}

	ctx.Detections = filteredDetections

	trackScenarioMap := make(map[int]map[string]struct{})
	for _, re := range ruleEvents {
		if re.TrackID > 0 && re.ScenarioID != "" {
			if trackScenarioMap[re.TrackID] == nil {
				trackScenarioMap[re.TrackID] = make(map[string]struct{})
			}
			trackScenarioMap[re.TrackID][re.ScenarioID] = struct{}{}
		}
	}
	if len(trackScenarioMap) > 0 {
		for _, det := range ctx.Detections {
			if scenarios, ok := trackScenarioMap[det.TrackID]; ok && len(scenarios) > 0 {
				det.ScenarioIDs = make([]string, 0, len(scenarios))
				for sid := range scenarios {
					det.ScenarioIDs = append(det.ScenarioIDs, sid)
				}
			}
		}
	}

	for _, re := range ruleEvents {
		eventType := s.getEventType(re.EventType)
		priority := s.getEventPriority(re.EventType)
		evt := &events.Event{
			Type:       eventType,
			ChannelID:  ctx.ChannelID,
			Timestamp:  ctx.Timestamp,
			StreamPTS:  ctx.StreamPTS,
			Priority:   priority,
			ROI:        re.ROI,
			Detection:  types.CloneDetection(re.Detection),
			TrackID:    re.TrackID,
			Duration:   re.Duration,
			Attributes: maps.Clone(re.Attributes),
			ScenarioID: re.ScenarioID,
		}

		if evt.TrackID > 0 && ctx.TrackerCtx != nil {
			if version, ok := ctx.TrackerCtx.TrackIDVersion[evt.TrackID]; ok {
				if evt.Attributes == nil {
					evt.Attributes = make(map[string]any)
				}
				evt.Attributes["track_version"] = version
			}
		}

		ctx.AddEvent(evt)
	}

	if ctx.Result != nil && len(ruleEvents) > 0 {
		if ctx.Result.Anomaly != nil {
			ctx.Result.Anomaly.Timeline.EventCreatedMonotonicNS = ctx.Result.Anomaly.Timeline.DecisionMonotonicNS
		}
		ctx.Result.Events = make([]types.ROIEvent, len(ruleEvents))
		for i, e := range ruleEvents {
			priority := s.getEventPriority(e.EventType)
			ctx.Result.Events[i] = types.ROIEvent{
				ChannelID:  ctx.ChannelID,
				ROI:        e.ROI,
				Detection:  types.CloneDetection(e.Detection),
				EventType:  e.EventType,
				Timestamp:  ctx.Timestamp,
				Priority:   events.PriorityString(priority),
				Attributes: maps.Clone(e.Attributes),
				ScenarioID: e.ScenarioID,
			}
		}
	}

	return nil
}

func (s *RuleEngineStageV2) getEventType(ruleType string) events.EventType {
	if cfg, ok := s.RuleTypes[ruleType]; ok && cfg.Event != "" {
		return events.EventType(cfg.Event)
	}
	if tmpl, ok := core.GetTemplate(core.TemplateTypeRule, ruleType); ok && tmpl.EventType != "" {
		return events.EventType(tmpl.EventType)
	}
	return events.EventCustom
}

func (s *RuleEngineStageV2) getEventPriority(ruleType string) events.EventPriority {
	if cfg, ok := s.RuleTypes[ruleType]; ok && cfg.Priority != "" {
		return events.ParsePriority(cfg.Priority)
	}
	if tmpl, ok := core.GetTemplate(core.TemplateTypeRule, ruleType); ok && tmpl.EventPriority != "" {
		return events.ParsePriority(tmpl.EventPriority)
	}
	return events.PriorityLow
}

// GetRuleEngine returns the underlying RuleEvaluator interface.
func (s *RuleEngineStageV2) GetRuleEngine() core.RuleEvaluator {
	return s.Engine
}
