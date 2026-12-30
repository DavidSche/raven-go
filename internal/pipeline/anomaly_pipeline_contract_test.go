package pipeline

import (
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/config"
)

func TestNewChannelPipeline_AnomalyHasNoTracker(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.AI.Models = map[string]config.ModelConfig{
		"anomaly-model": {Task: "anomaly", AnomalyContext: &config.AnomalyContextConfig{}},
	}
	resolved := config.ResolvedChannelConfig{
		ModelKey: "anomaly-model",
		Pipeline: &config.PipelineConfig{Stages: []config.StageConfig{
			{Name: "filter", Enabled: true},
			{Name: "tracker", Enabled: true},
			{Name: "dwell_time", Enabled: true},
		}},
	}

	p := NewChannelPipeline("camera-anomaly", cfg, resolved)
	if p.Tracker != nil {
		t.Fatalf("anomaly pipeline tracker = %T, want nil", p.Tracker)
	}
	for _, stage := range p.GetStages() {
		if requiresObjectIdentity(stage.Name()) {
			t.Fatalf("anomaly pipeline contains identity stage %q", stage.Name())
		}
	}
}

func TestNewChannelPipeline_AnomalyStageConfigOverridesRulesDefaults(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.AI.Models = map[string]config.ModelConfig{
		"anomaly-model": {Task: "anomaly", AnomalyContext: &config.AnomalyContextConfig{}},
	}
	resolved := config.ResolvedChannelConfig{
		ModelKey: "anomaly-model",
		Pipeline: &config.PipelineConfig{Stages: []config.StageConfig{{
			Name:    "rule_engine",
			Enabled: true,
			Params: map[string]any{
				"consecutive_frames":                 5.0,
				"alert_cooldown_seconds":             7.0,
				"recovery_frames":                    2.0,
				"rule_id":                            "deployment-score-rule",
				"rule_version":                       "v2",
				"stream_discontinuity_reset_seconds": 12.0,
			},
		}}},
	}

	p := NewChannelPipeline("camera-anomaly", cfg, resolved)
	if p.IsDisabled() {
		t.Fatal("valid anomaly stage config disabled the pipeline")
	}
	if p.AnomalyRuleEngine.consecutiveFrames != 5 || int(p.AnomalyRuleEngine.cooldown.Seconds()) != 7 || p.AnomalyRuleEngine.recoveryFrames != 2 {
		t.Fatalf("anomaly stage config not applied: consecutive=%d cooldown=%v recovery=%d", p.AnomalyRuleEngine.consecutiveFrames, p.AnomalyRuleEngine.cooldown, p.AnomalyRuleEngine.recoveryFrames)
	}
	if p.AnomalyRuleEngine.ruleID != "deployment-score-rule" || p.AnomalyRuleEngine.ruleVersion != "v2" || p.AnomalyRuleEngine.streamDiscontinuityReset != 12*time.Second {
		t.Fatalf("anomaly identity config not applied: rule=%s/%s reset=%v", p.AnomalyRuleEngine.ruleID, p.AnomalyRuleEngine.ruleVersion, p.AnomalyRuleEngine.streamDiscontinuityReset)
	}
}

func TestNewChannelPipeline_AnomalyStageConfigInvalidDisablesPipeline(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.AI.Models = map[string]config.ModelConfig{
		"anomaly-model": {Task: "anomaly", AnomalyContext: &config.AnomalyContextConfig{}},
	}
	resolved := config.ResolvedChannelConfig{
		ModelKey: "anomaly-model",
		Pipeline: &config.PipelineConfig{Stages: []config.StageConfig{{
			Name: "rule_engine", Enabled: true,
			Params: map[string]any{"consecutive_frames": 0},
		}}},
	}

	p := NewChannelPipeline("camera-anomaly", cfg, resolved)
	if !p.IsDisabled() {
		t.Fatal("invalid anomaly stage config did not disable pipeline")
	}
}

func TestNewChannelPipeline_DetectionKeepsTracker(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.AI.Models = map[string]config.ModelConfig{
		"detector": {Task: "detect"},
	}
	resolved := config.ResolvedChannelConfig{
		ModelKey: "detector",
		Pipeline: &config.PipelineConfig{Stages: []config.StageConfig{
			{Name: "filter", Enabled: true},
			{Name: "tracker", Enabled: true},
		}},
	}

	p := NewChannelPipeline("camera-detect", cfg, resolved)
	if p.Tracker == nil {
		t.Fatal("detection pipeline tracker is nil")
	}
}
