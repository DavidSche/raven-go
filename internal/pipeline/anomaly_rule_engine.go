package pipeline

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

const (
	AnomalyScoreRuleType       = "anomaly_score"
	AnomalyRegionInROIRuleType = "anomaly_region_in_roi"
	AnomalyRecoveryRuleType    = "anomaly_recovery"
)

// AnomalyTemporalState is the image-level, no-identity temporal state.
// anomalyStateIdleTTL bounds inactive deployment/rule identities without tying temporal-state cleanup to the external source clock.
const anomalyStateIdleTTL = time.Hour

type AnomalyTemporalState struct {
	ConsecutiveFrames       int
	ConsecutiveNormalFrames int
	HasAlerted              bool
	LastAlertAt             time.Time
	LastActivity            time.Time
	LastStreamPTS           time.Duration
	HasStreamPTS            bool
}

type AnomalyRuleEngine struct {
	Engine                   *RuleEngine
	consecutiveFrames        int
	cooldown                 time.Duration
	recoveryFrames           int
	ruleID                   string
	ruleVersion              string
	streamDiscontinuityReset time.Duration
	states                   map[string]*AnomalyTemporalState
}

func NewAnomalyRuleEngine(engine *RuleEngine, rules config.RulesConfig) *AnomalyRuleEngine {
	consecutiveFrames := 3
	cooldown := 30 * time.Second
	recoveryFrames := 1
	ruleID := AnomalyScoreRuleType
	ruleVersion := "v1"
	streamDiscontinuityReset := 10 * time.Second
	if rules.Enabled {
		if ruleCfg, ok := rules.Types[AnomalyScoreRuleType]; ok {
			if v, ok := ruleCfg.DefaultParams["consecutive_frames"].(int); ok && v > 0 {
				consecutiveFrames = v
			} else if v, ok := ruleCfg.DefaultParams["consecutive_frames"].(float64); ok && v > 0 {
				consecutiveFrames = int(v)
			}
			if v, ok := ruleCfg.DefaultParams["alert_cooldown_seconds"].(int); ok && v >= 0 {
				cooldown = time.Duration(v) * time.Second
			} else if v, ok := ruleCfg.DefaultParams["alert_cooldown_seconds"].(float64); ok && v >= 0 {
				cooldown = time.Duration(v) * time.Second
			}
		}
		if ruleCfg, ok := rules.Types[AnomalyRecoveryRuleType]; ok {
			if v, ok := ruleCfg.DefaultParams["recovery_frames"].(int); ok && v > 0 {
				recoveryFrames = v
			} else if v, ok := ruleCfg.DefaultParams["recovery_frames"].(float64); ok && v > 0 {
				recoveryFrames = int(v)
			}
		}
	}
	return &AnomalyRuleEngine{
		Engine:                   engine,
		consecutiveFrames:        consecutiveFrames,
		cooldown:                 cooldown,
		recoveryFrames:           recoveryFrames,
		ruleID:                   ruleID,
		ruleVersion:              ruleVersion,
		streamDiscontinuityReset: streamDiscontinuityReset,
		states:                   make(map[string]*AnomalyTemporalState),
	}
}

func (e *AnomalyRuleEngine) HasROIRules() bool { return e.Engine.HasROIRules() }

// ApplyStageConfig lets a pipeline's rule_engine stage override the global anomaly defaults.
func (e *AnomalyRuleEngine) ApplyStageConfig(params map[string]any) error {
	if params == nil {
		return nil
	}
	consecutiveFrames := e.consecutiveFrames
	cooldown := e.cooldown
	recoveryFrames := e.recoveryFrames
	ruleID := e.ruleID
	ruleVersion := e.ruleVersion
	streamDiscontinuityReset := e.streamDiscontinuityReset
	if v, ok := params["consecutive_frames"]; ok {
		n, err := toPositiveInt(v, "consecutive_frames")
		if err != nil {
			return err
		}
		consecutiveFrames = n
	}
	if v, ok := params["alert_cooldown_seconds"]; ok {
		n, err := toNonNegativeInt(v, "alert_cooldown_seconds")
		if err != nil {
			return err
		}
		cooldown = time.Duration(n) * time.Second
	}
	if v, ok := params["recovery_frames"]; ok {
		n, err := toPositiveInt(v, "recovery_frames")
		if err != nil {
			return err
		}
		recoveryFrames = n
	}
	if v, ok := params["rule_id"]; ok {
		s, err := toNonEmptyString(v, "rule_id")
		if err != nil {
			return err
		}
		ruleID = s
	}
	if v, ok := params["rule_version"]; ok {
		s, err := toNonEmptyString(v, "rule_version")
		if err != nil {
			return err
		}
		ruleVersion = s
	}
	if v, ok := params["stream_discontinuity_reset_seconds"]; ok {
		n, err := toPositiveInt(v, "stream_discontinuity_reset_seconds")
		if err != nil {
			return err
		}
		streamDiscontinuityReset = time.Duration(n) * time.Second
	}

	identityChanged := ruleID != e.ruleID || ruleVersion != e.ruleVersion
	e.consecutiveFrames = consecutiveFrames
	e.cooldown = cooldown
	e.recoveryFrames = recoveryFrames
	e.ruleID = ruleID
	e.ruleVersion = ruleVersion
	e.streamDiscontinuityReset = streamDiscontinuityReset
	if identityChanged {
		e.states = make(map[string]*AnomalyTemporalState)
	}
	return nil
}

func toPositiveInt(value any, name string) (int, error) {
	n, err := toNonNegativeInt(value, name)
	if err != nil {
		return 0, err
	}
	if n <= 0 {
		return 0, fmt.Errorf("%s must be greater than zero, got %d", name, n)
	}
	return n, nil
}

func toNonNegativeInt(value any, name string) (int, error) {
	switch v := value.(type) {
	case int:
		if v < 0 {
			return 0, fmt.Errorf("%s cannot be negative, got %d", name, v)
		}
		return v, nil
	case int64:
		if v < 0 {
			return 0, fmt.Errorf("%s cannot be negative, got %d", name, v)
		}
		return int(v), nil
	case float64:
		if v < 0 {
			return 0, fmt.Errorf("%s cannot be negative, got %v", name, v)
		}
		return int(v), nil
	default:
		return 0, fmt.Errorf("%s must be a number, got %T", name, value)
	}
}

func (e *AnomalyRuleEngine) HasGlobalRules() bool { return e.Engine.HasGlobalRules() }

func toNonEmptyString(value any, name string) (string, error) {
	v, ok := value.(string)
	if !ok || v == "" {
		return "", fmt.Errorf("%s must be a non-empty string, got %T", name, value)
	}
	return v, nil
}

func (e *AnomalyRuleEngine) AttachGroup(scenarioID string, roiRules []core.Rule, globalRules []core.Rule) {
	e.Engine.AttachGroup(scenarioID, roiRules, globalRules)
}

func (e *AnomalyRuleEngine) DetachGroup(scenarioID string) {
	e.Engine.DetachGroup(scenarioID)
}

func (e *AnomalyRuleEngine) AddGlobalRule(rule core.Rule) {
	e.Engine.AddGlobalRule(rule)
}

func (e *AnomalyRuleEngine) Process(detections []*types.Detection, frameWidth, frameHeight int, ctx *core.RuleContext) ([]*types.Detection, []*core.RuleEvent) {
	events := make([]*core.RuleEvent, 0)
	if imageEvent := e.evaluateAnomalyScore(ctx); imageEvent != nil {
		events = append(events, imageEvent)
	}
	events = append(events, e.evaluateAnomalyRegionInROI(detections, frameWidth, frameHeight)...)
	e.cleanupInactiveStates()
	return detections, events
}

func (e *AnomalyRuleEngine) Reset() {
	e.Engine.Reset()
	e.states = make(map[string]*AnomalyTemporalState)
}

func (e *AnomalyRuleEngine) evaluateAnomalyScore(ctx *core.RuleContext) *core.RuleEvent {
	if ctx == nil || ctx.Anomaly == nil || ctx.Anomaly.ObserveOnly {
		return nil
	}
	summary := ctx.Anomaly

	stateKey := e.temporalStateKey(summary, AnomalyScoreRuleType)
	state := e.getState(stateKey)
	e.resetOnStreamDiscontinuity(state, ctx)
	if summary.Score >= summary.Threshold {
		state.ConsecutiveFrames++
		state.ConsecutiveNormalFrames = 0
		if state.ConsecutiveFrames < e.consecutiveFrames {
			return nil
		}
		if e.cooldown > 0 && !state.LastAlertAt.IsZero() && ctx.Timestamp.Sub(state.LastAlertAt) < e.cooldown {
			return nil
		}

		state.HasAlerted = true
		state.LastAlertAt = ctx.Timestamp
		return e.scoreEvent(ctx, AnomalyScoreRuleType, map[string]any{
			"rule_type":                   AnomalyScoreRuleType,
			"rule_id":                     e.ruleID,
			"rule_version":                e.ruleVersion,
			"anomaly_score":               summary.Score,
			"threshold":                   summary.Threshold,
			"threshold_version":           summary.ThresholdVersion,
			"decision_policy_version":     summary.DecisionPolicyVersion,
			"region_policy_version":       summary.RegionPolicyVersion,
			"model_artifact_hash":         summary.ModelArtifactHash,
			"deployment_binding_id":       summary.DeploymentBindingID,
			"consecutive_frames":          state.ConsecutiveFrames,
			"consecutive_frames_required": e.consecutiveFrames,
			"alert_cooldown_seconds":      int(e.cooldown.Seconds()),
			"region_count":                summary.RegionCount,
			"observe_only":                false,
		})
	}

	state.ConsecutiveFrames = 0
	state.ConsecutiveNormalFrames++
	if !state.HasAlerted || state.ConsecutiveNormalFrames < e.recoveryFrames {
		return nil
	}
	state.HasAlerted = false
	lastAlertAt := state.LastAlertAt
	state.LastAlertAt = time.Time{}
	return e.scoreEvent(ctx, AnomalyRecoveryRuleType, map[string]any{
		"rule_type":                AnomalyRecoveryRuleType,
		"rule_id":                  e.ruleID,
		"rule_version":             e.ruleVersion,
		"anomaly_score":            summary.Score,
		"threshold":                summary.Threshold,
		"threshold_version":        summary.ThresholdVersion,
		"decision_policy_version":  summary.DecisionPolicyVersion,
		"region_policy_version":    summary.RegionPolicyVersion,
		"model_artifact_hash":      summary.ModelArtifactHash,
		"deployment_binding_id":    summary.DeploymentBindingID,
		"recovery_frames":          state.ConsecutiveNormalFrames,
		"recovery_frames_required": e.recoveryFrames,
		"alert_cooldown_seconds":   int(e.cooldown.Seconds()),
		"last_alert_at":            lastAlertAt,
		"region_count":             summary.RegionCount,
		"observe_only":             false,
	})
}

func (e *AnomalyRuleEngine) scoreEvent(_ *core.RuleContext, ruleType string, attrs map[string]any) *core.RuleEvent {
	return &core.RuleEvent{
		EventType:  ruleType,
		TrackID:    0,
		Detection:  nil,
		Attributes: attrs,
	}
}

func (e *AnomalyRuleEngine) evaluateAnomalyRegionInROI(detections []*types.Detection, frameWidth, frameHeight int) []*core.RuleEvent {
	if e.Engine == nil || frameWidth <= 0 || frameHeight <= 0 {
		return nil
	}
	roiMgr := e.Engine.GetROIManager()
	if roiMgr == nil {
		return nil
	}

	events := make([]*core.RuleEvent, 0)
	for _, det := range detections {
		if !isAnomalyProjection(det) || det.TrackID != 0 {
			continue
		}
		regionTraceID, _ := det.Attributes["region_trace_id"].(string)
		for _, roi := range roiMgr.GetAllRegions() {
			if !roi.Enabled || !roiMgr.IsBoxInROI(det.Box, roi.ID, frameWidth, frameHeight) {
				continue
			}
			events = append(events, &core.RuleEvent{
				EventType: AnomalyRegionInROIRuleType,
				ROI:       roi,
				Detection: det,
				TrackID:   0,
				Attributes: map[string]any{
					"rule_type":       AnomalyRegionInROIRuleType,
					"rule_id":         e.ruleID,
					"rule_version":    e.ruleVersion,
					"region_trace_id": regionTraceID,
					"region_index":    det.Attributes["region_index"],
					"peak_score":      det.Score,
					"observe_only":    false,
				},
			})
			break
		}
	}
	return events
}

func (e *AnomalyRuleEngine) resetOnStreamDiscontinuity(state *AnomalyTemporalState, ctx *core.RuleContext) {
	if ctx.StreamPTS < 0 {
		return
	}
	if state.HasStreamPTS {
		regressed := ctx.StreamPTS < state.LastStreamPTS
		gap := ctx.StreamPTS - state.LastStreamPTS
		if regressed || gap > e.streamDiscontinuityReset {
			state.ConsecutiveFrames = 0
			state.ConsecutiveNormalFrames = 0
			state.HasAlerted = false
			state.LastAlertAt = time.Time{}
		}
	}
	state.LastStreamPTS = ctx.StreamPTS
	state.HasStreamPTS = true
}

func (e *AnomalyRuleEngine) getState(key string) *AnomalyTemporalState {

	state, ok := e.states[key]
	if !ok {
		state = &AnomalyTemporalState{}
		e.states[key] = state
	}
	state.LastActivity = time.Now()
	return state
}

func (e *AnomalyRuleEngine) temporalStateKey(summary *types.AnomalySummary, ruleType string) string {
	return canonicalIdentityHash(
		summary.ModelArtifactHash,
		summary.DecisionPolicyVersion,
		summary.DeploymentBindingID,
		summary.ThresholdVersion,
		summary.RegionPolicyVersion,
		ruleType,
		e.ruleID,
		e.ruleVersion,
	)
}

// canonicalIdentityHash encodes each field with its byte length so delimiter
// characters in policy, deployment, or rule identity cannot collide fields.
func canonicalIdentityHash(fields ...string) string {
	var raw strings.Builder
	for _, field := range fields {
		fmt.Fprintf(&raw, "%d:%s", len(field), field)
	}
	digest := sha256.Sum256([]byte(raw.String()))
	return hex.EncodeToString(digest[:])
}

func (e *AnomalyRuleEngine) cleanupInactiveStates() {
	if len(e.states) == 0 {
		return
	}
	cutoff := time.Now().Add(-anomalyStateIdleTTL)
	for key, state := range e.states {
		if state.LastActivity.Before(cutoff) {
			delete(e.states, key)
		}
	}
}

func isAnomalyProjection(det *types.Detection) bool {
	return det != nil && det.Source == types.DetectionSourceAnomaly && det.ScoreSemantics == types.ScoreSemanticsAnomalyPeak
}
