package pipeline

import (
	"image"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

func anomalyRuleEngine(t *testing.T, roiMgr *ROIManager) *AnomalyRuleEngine {
	t.Helper()
	base := NewRuleEngine(time.Second, roiMgr)
	rules := config.RulesConfig{Enabled: true, Types: map[string]config.RuleTypeConfig{
		AnomalyScoreRuleType: {DefaultParams: map[string]any{
			"consecutive_frames":     2,
			"alert_cooldown_seconds": 1,
		}},
		AnomalyRecoveryRuleType: {DefaultParams: map[string]any{
			"recovery_frames": 1,
		}},
	}}
	return NewAnomalyRuleEngine(base, rules)
}

func anomalyRuleContext(now time.Time, summary *types.AnomalySummary) *core.RuleContext {
	return &core.RuleContext{ChannelID: "camera-1", FrameID: 1, Timestamp: now, Anomaly: summary}
}

func TestAnomalyRuleEngine_ImageLevelTemporalCooldownAndRecovery(t *testing.T) {
	engine := anomalyRuleEngine(t, nil)
	summary := &types.AnomalySummary{Score: 0.9, Threshold: 0.25}
	now := time.Unix(1000, 0)

	if _, events := engine.Process(nil, 100, 100, anomalyRuleContext(now, summary)); len(events) != 0 {
		t.Fatalf("first anomalous frame emitted %d event(s), want 0", len(events))
	}

	_, events := engine.Process(nil, 100, 100, anomalyRuleContext(now.Add(time.Second), summary))
	if len(events) != 1 || events[0].EventType != AnomalyScoreRuleType {
		t.Fatalf("expected image-level alert after two frames, got %+v", events)
	}
	if events[0].TrackID != 0 || events[0].Detection != nil {
		t.Fatalf("image-level event must have zero identity, got %+v", events[0])
	}

	if _, events := engine.Process(nil, 100, 100, anomalyRuleContext(now.Add(1500*time.Millisecond), summary)); len(events) != 0 {
		t.Fatalf("cooldown suppressed event, got %+v", events)
	}

	lowScore := &types.AnomalySummary{Score: 0.1, Threshold: 0.25}
	_, recovery := engine.Process(nil, 100, 100, anomalyRuleContext(now.Add(2*time.Second), lowScore))
	if len(recovery) != 1 || recovery[0].EventType != AnomalyRecoveryRuleType {
		t.Fatalf("expected recovery after calibrated normal frame, got %+v", recovery)
	}
	if recovery[0].TrackID != 0 || recovery[0].Detection != nil {
		t.Fatalf("recovery event must have zero identity, got %+v", recovery[0])
	}
	if recovery[0].Attributes["recovery_frames_required"] != 1 {
		t.Fatalf("recovery contract missing required frames: %+v", recovery[0].Attributes)
	}

	if _, events := engine.Process(nil, 100, 100, anomalyRuleContext(now.Add(3*time.Second), lowScore)); len(events) != 0 {
		t.Fatalf("recovery repeated on normal frame, got %+v", events)
	}
}

func TestAnomalyRuleEngine_RecoveryFramesConfigurable(t *testing.T) {
	base := NewRuleEngine(time.Second, NewROIManager(nil))
	rules := config.RulesConfig{Enabled: true, Types: map[string]config.RuleTypeConfig{
		AnomalyScoreRuleType:    {DefaultParams: map[string]any{"consecutive_frames": 1, "alert_cooldown_seconds": 0}},
		AnomalyRecoveryRuleType: {DefaultParams: map[string]any{"recovery_frames": 2.0}},
	}}
	engine := NewAnomalyRuleEngine(base, rules)
	now := time.Unix(2000, 0)

	engine.Process(nil, 100, 100, anomalyRuleContext(now, &types.AnomalySummary{Score: 0.8, Threshold: 0.2}))
	if _, events := engine.Process(nil, 100, 100, anomalyRuleContext(now.Add(time.Second), &types.AnomalySummary{Score: 0.1, Threshold: 0.2})); len(events) != 0 {
		t.Fatalf("recovery fired before configured normal-frame count: %+v", events)
	}

	_, events := engine.Process(nil, 100, 100, anomalyRuleContext(now.Add(2*time.Second), &types.AnomalySummary{Score: 0.1, Threshold: 0.2}))
	if len(events) != 1 || events[0].EventType != AnomalyRecoveryRuleType {
		t.Fatalf("expected recovery after two normal frames, got %+v", events)
	}
}

func TestAnomalyRuleEngine_StageConfigOverridesGlobalDefaults(t *testing.T) {
	engine := anomalyRuleEngine(t, nil)
	err := engine.ApplyStageConfig(map[string]any{
		"consecutive_frames":     4.0,
		"alert_cooldown_seconds": 0,
		"recovery_frames":        3,
	})
	if err != nil {
		t.Fatalf("ApplyStageConfig returned error: %v", err)
	}
	if engine.consecutiveFrames != 4 || engine.recoveryFrames != 3 || engine.cooldown != 0 {
		t.Fatalf("stage config not applied: consecutive=%d cooldown=%v recovery=%d", engine.consecutiveFrames, engine.cooldown, engine.recoveryFrames)
	}
}

func TestAnomalyRuleEngine_RuleIdentityChangeResetsTemporalState(t *testing.T) {
	engine := anomalyRuleEngine(t, nil)
	summary := &types.AnomalySummary{Score: 0.9, Threshold: 0.25}
	now := time.Unix(3000, 0)

	engine.Process(nil, 100, 100, anomalyRuleContext(now, summary))
	if _, events := engine.Process(nil, 100, 100, anomalyRuleContext(now.Add(time.Second), summary)); len(events) != 1 {
		t.Fatalf("expected alert before rule identity change, got %+v", events)
	}

	if err := engine.ApplyStageConfig(map[string]any{"rule_id": "custom_score", "rule_version": "v2"}); err != nil {
		t.Fatalf("ApplyStageConfig returned error: %v", err)
	}
	if len(engine.states) != 0 {
		t.Fatalf("rule identity change kept %d temporal state(s)", len(engine.states))
	}

	engine.Process(nil, 100, 100, anomalyRuleContext(now.Add(2*time.Second), summary))
	if _, events := engine.Process(nil, 100, 100, anomalyRuleContext(now.Add(3*time.Second), summary)); len(events) != 1 {
		t.Fatalf("new rule identity did not rebuild temporal state, got %+v", events)
	}
}

func TestAnomalyRuleEngine_StreamDiscontinuityResetsTemporalState(t *testing.T) {
	engine := anomalyRuleEngine(t, nil)
	if err := engine.ApplyStageConfig(map[string]any{"stream_discontinuity_reset_seconds": 10}); err != nil {
		t.Fatalf("ApplyStageConfig returned error: %v", err)
	}
	summary := &types.AnomalySummary{Score: 0.9, Threshold: 0.25}
	now := time.Unix(4000, 0)

	ctx := anomalyRuleContext(now, summary)
	ctx.StreamPTS = 1 * time.Second
	engine.Process(nil, 100, 100, ctx)
	ctx = anomalyRuleContext(now.Add(time.Second), summary)
	ctx.StreamPTS = 2 * time.Second
	if _, events := engine.Process(nil, 100, 100, ctx); len(events) != 1 || events[0].Attributes["rule_id"] != AnomalyScoreRuleType || events[0].Attributes["rule_version"] != "v1" {
		t.Fatalf("expected alert with rule identity, got %+v", events)
	}

	ctx = anomalyRuleContext(now.Add(1500*time.Millisecond), summary)
	ctx.StreamPTS = 3 * time.Second
	if _, events := engine.Process(nil, 100, 100, ctx); len(events) != 0 {
		t.Fatalf("cooldown should suppress before discontinuity, got %+v", events)
	}

	ctx = anomalyRuleContext(now.Add(2*time.Second), summary)
	ctx.StreamPTS = 20 * time.Second
	engine.Process(nil, 100, 100, ctx)
	state, ok := engine.states[engine.temporalStateKey(summary, AnomalyScoreRuleType)]
	if !ok || state.HasAlerted || !state.LastAlertAt.IsZero() {
		t.Fatalf("stream discontinuity did not reset cooldown state: %+v", state)
	}
	if state.ConsecutiveFrames != 1 {
		t.Fatalf("stream discontinuity did not reset consecutive frame state: %+v", state)
	}

	ctx = anomalyRuleContext(now.Add(3*time.Second), summary)
	ctx.StreamPTS = 21 * time.Second
	if _, events := engine.Process(nil, 100, 100, ctx); len(events) != 1 {
		t.Fatalf("expected fresh alert after reset, got %+v", events)
	}

	ctx = anomalyRuleContext(now.Add(4*time.Second), summary)
	ctx.StreamPTS = 22 * time.Second
	if _, events := engine.Process(nil, 100, 100, ctx); len(events) != 1 || events[0].EventType != AnomalyScoreRuleType {
		t.Fatalf("expected fresh alert after discontinuity, got %+v", events)
	}
}

func TestAnomalyRuleEngine_StreamPTSRegressResetsTemporalState(t *testing.T) {
	engine := anomalyRuleEngine(t, nil)
	summary := &types.AnomalySummary{Score: 0.9, Threshold: 0.25}
	now := time.Unix(5000, 0)

	ctx := anomalyRuleContext(now, summary)
	ctx.StreamPTS = 10 * time.Second
	engine.Process(nil, 100, 100, ctx)
	ctx = anomalyRuleContext(now.Add(time.Second), summary)
	ctx.StreamPTS = 11 * time.Second
	if _, events := engine.Process(nil, 100, 100, ctx); len(events) != 1 {
		t.Fatalf("expected alert, got %+v", events)
	}

	ctx = anomalyRuleContext(now.Add(2*time.Second), summary)
	ctx.StreamPTS = 10 * time.Second
	engine.Process(nil, 100, 100, ctx)
	state := engine.states[engine.temporalStateKey(summary, AnomalyScoreRuleType)]
	if state.HasAlerted || !state.LastAlertAt.IsZero() || state.ConsecutiveFrames != 1 {
		t.Fatalf("PTS regression did not reset temporal state: %+v", state)
	}

	ctx = anomalyRuleContext(now.Add(3*time.Second), summary)
	ctx.StreamPTS = 11 * time.Second
	engine.Process(nil, 100, 100, ctx)
	ctx = anomalyRuleContext(now.Add(4*time.Second), summary)
	ctx.StreamPTS = 12 * time.Second
	if _, events := engine.Process(nil, 100, 100, ctx); len(events) != 1 {
		t.Fatalf("expected fresh alert after regression reset, got %+v", events)
	}
}

func TestAnomalyRuleEngine_RecoveryRemainsNormalAfterDiscontinuityReset(t *testing.T) {
	engine := anomalyRuleEngine(t, nil)
	summary := &types.AnomalySummary{Score: 0.9, Threshold: 0.25}
	lowScore := &types.AnomalySummary{Score: 0.1, Threshold: 0.25}
	now := time.Unix(6000, 0)

	ctx := anomalyRuleContext(now, summary)
	ctx.StreamPTS = time.Second
	engine.Process(nil, 100, 100, ctx)
	ctx = anomalyRuleContext(now.Add(time.Second), summary)
	ctx.StreamPTS = 2 * time.Second
	if _, events := engine.Process(nil, 100, 100, ctx); len(events) != 1 {
		t.Fatalf("expected alert, got %+v", events)
	}

	ctx = anomalyRuleContext(now.Add(2*time.Second), lowScore)
	ctx.StreamPTS = 3 * time.Second
	_, events := engine.Process(nil, 100, 100, ctx)
	if len(events) != 1 || events[0].EventType != AnomalyRecoveryRuleType {
		t.Fatalf("expected normal recovery, got %+v", events)
	}
	if events[0].Attributes["rule_id"] != AnomalyScoreRuleType || events[0].Attributes["rule_version"] != "v1" {
		t.Fatalf("recovery event missing rule identity: %+v", events[0].Attributes)
	}
	if _, events := engine.Process(nil, 100, 100, anomalyRuleContext(now.Add(3*time.Second), lowScore)); len(events) != 0 {
		t.Fatalf("recovery repeated after reset-free normal frame, got %+v", events)
	}
}

func TestAnomalyRuleEngine_CleansInactiveTemporalStates(t *testing.T) {
	engine := anomalyRuleEngine(t, nil)
	activeSummary := &types.AnomalySummary{Score: 0.9, Threshold: 0.25, DeploymentBindingID: "active"}
	staleSummary := &types.AnomalySummary{Score: 0.9, Threshold: 0.25, DeploymentBindingID: "stale"}
	staleKey := engine.temporalStateKey(staleSummary, AnomalyScoreRuleType)
	activeKey := engine.temporalStateKey(activeSummary, AnomalyScoreRuleType)
	engine.states[staleKey] = &AnomalyTemporalState{LastActivity: time.Now().Add(-2 * anomalyStateIdleTTL)}
	engine.states[activeKey] = &AnomalyTemporalState{LastActivity: time.Now()}

	engine.Process(nil, 100, 100, anomalyRuleContext(time.Unix(7000, 0), activeSummary))

	if _, ok := engine.states[staleKey]; ok {
		t.Fatal("inactive anomaly temporal state was not cleaned")
	}
	if _, ok := engine.states[activeKey]; !ok {
		t.Fatal("active anomaly temporal state was cleaned")
	}
}

func TestAnomalyRuleEngine_ResetClearsTemporalStates(t *testing.T) {
	engine := anomalyRuleEngine(t, nil)
	summary := &types.AnomalySummary{Score: 0.9, Threshold: 0.25}

	engine.Process(nil, 100, 100, anomalyRuleContext(time.Unix(7100, 0), summary))
	if len(engine.states) == 0 {
		t.Fatal("expected temporal state before reset")
	}

	engine.Reset()
	if len(engine.states) != 0 {
		t.Fatalf("reset kept %d temporal state(s)", len(engine.states))
	}
}

func TestAnomalyRuleEngine_StageConfigRejectsInvalidValues(t *testing.T) {
	engine := anomalyRuleEngine(t, nil)
	if err := engine.ApplyStageConfig(map[string]any{"consecutive_frames": 0}); err == nil {
		t.Fatal("zero consecutive_frames was accepted")
	}
	if err := engine.ApplyStageConfig(map[string]any{"alert_cooldown_seconds": -1}); err == nil {
		t.Fatal("negative alert_cooldown_seconds was accepted")
	}
	if err := engine.ApplyStageConfig(map[string]any{"recovery_frames": "2"}); err == nil {
		t.Fatal("string recovery_frames was accepted")
	}
	if err := engine.ApplyStageConfig(map[string]any{"rule_id": ""}); err == nil {
		t.Fatal("empty rule_id was accepted")
	}
	if err := engine.ApplyStageConfig(map[string]any{"rule_version": ""}); err == nil {
		t.Fatal("empty rule_version was accepted")
	}
	if err := engine.ApplyStageConfig(map[string]any{"stream_discontinuity_reset_seconds": 0}); err == nil {
		t.Fatal("zero stream_discontinuity_reset_seconds was accepted")
	}
	if err := engine.ApplyStageConfig(map[string]any{"stream_discontinuity_reset_seconds": -1}); err == nil {
		t.Fatal("negative stream_discontinuity_reset_seconds was accepted")
	}
}

func TestAnomalyRuleEngine_ObserveOnlySuppressed(t *testing.T) {
	engine := anomalyRuleEngine(t, nil)
	summary := &types.AnomalySummary{Score: 0.9, Threshold: 0.1, ObserveOnly: true}
	now := time.Unix(1000, 0)
	for i := 0; i < 5; i++ {
		if _, events := engine.Process(nil, 100, 100, anomalyRuleContext(now.Add(time.Duration(i)*time.Second), summary)); len(events) != 0 {
			t.Fatalf("observe-only emitted event, got %+v", events)
		}
	}
}

func TestAnomalyRuleEngine_ROIRegionHasNoObjectIdentity(t *testing.T) {
	roiMgr := NewROIManager(nil)
	roiMgr.AddRegion(&types.ROI{
		ID:      "roi-1",
		Name:    "press",
		Type:    "polygon",
		Polygon: []image.Point{{X: 0, Y: 0}, {X: 10000, Y: 0}, {X: 10000, Y: 10000}, {X: 0, Y: 10000}},
		Enabled: true,
	})
	engine := anomalyRuleEngine(t, roiMgr)
	det := &types.Detection{
		ClassID:        0,
		ClassName:      "anomaly",
		Score:          0.04,
		Box:            image.Rect(10, 10, 20, 20),
		Source:         types.DetectionSourceAnomaly,
		ScoreSemantics: types.ScoreSemanticsAnomalyPeak,
		TrackID:        0,
		Attributes: map[string]any{
			"region_trace_id": "binding:camera:stream:99:0",
			"region_index":    0,
		},
	}

	_, events := engine.Process([]*types.Detection{det}, 100, 100, anomalyRuleContext(time.Unix(1000, 0), nil))
	if len(events) != 1 || events[0].EventType != AnomalyRegionInROIRuleType {
		t.Fatalf("expected ROI anomaly event, got %+v", events)
	}
	if events[0].TrackID != 0 || events[0].Detection != det {
		t.Fatalf("ROI event identity contract failed: %+v", events[0])
	}
	if events[0].Attributes["region_trace_id"] != "binding:camera:stream:99:0" {
		t.Fatalf("frame-local trace missing: %+v", events[0].Attributes)
	}
	if events[0].Attributes["rule_id"] != AnomalyScoreRuleType || events[0].Attributes["rule_version"] != "v1" {
		t.Fatalf("ROI event missing rule identity: %+v", events[0].Attributes)
	}

	det.TrackID = 7
	_, events = engine.Process([]*types.Detection{det}, 100, 100, anomalyRuleContext(time.Unix(1001, 0), nil))
	if len(events) != 0 {
		t.Fatalf("nonzero TrackID projection was consumed, got %+v", events)
	}
}
func TestAnomalyRuleEngine_TemporalStateKeyIsCanonical(t *testing.T) {
	engine := anomalyRuleEngine(t, nil)
	base := func() *types.AnomalySummary {
		return &types.AnomalySummary{
			ModelArtifactHash:     "model-hash",
			DecisionPolicyVersion: "decision-v1",
			DeploymentBindingID:   "deployment-v1",
			ThresholdVersion:      "threshold-v1",
			RegionPolicyVersion:   "region-v1",
		}
	}
	baseKey := engine.temporalStateKey(base(), AnomalyScoreRuleType)

	mutations := []struct {
		name   string
		mutate func(*types.AnomalySummary)
	}{
		{"model artifact hash", func(s *types.AnomalySummary) { s.ModelArtifactHash = "model-hash-v2" }},
		{"decision policy version", func(s *types.AnomalySummary) { s.DecisionPolicyVersion = "decision-v2" }},
		{"deployment binding", func(s *types.AnomalySummary) { s.DeploymentBindingID = "deployment-v2" }},
		{"threshold version", func(s *types.AnomalySummary) { s.ThresholdVersion = "threshold-v2" }},
		{"region policy version", func(s *types.AnomalySummary) { s.RegionPolicyVersion = "region-v2" }},
	}

	for _, mutation := range mutations {
		summary := base()
		mutation.mutate(summary)
		if key := engine.temporalStateKey(summary, AnomalyScoreRuleType); key == baseKey {
			t.Fatalf("%s change reused temporal state identity", mutation.name)
		}
	}

	// The former delimiter-joined implementation could move one pipe between adjacent fields.
	originalRuleID, originalRuleVersion := engine.ruleID, engine.ruleVersion
	t.Cleanup(func() { engine.ruleID, engine.ruleVersion = originalRuleID, originalRuleVersion })
	engine.ruleID, engine.ruleVersion = "rule|v1", "extra"
	leftKey := engine.temporalStateKey(base(), AnomalyScoreRuleType)
	engine.ruleID, engine.ruleVersion = "rule", "v1|extra"
	rightKey := engine.temporalStateKey(base(), AnomalyScoreRuleType)
	if leftKey == rightKey {
		t.Fatal("rule identities containing the legacy delimiter collided")
	}
}
