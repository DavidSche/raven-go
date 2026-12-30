package api

import (
	"testing"
	"time"

	"github.com/DavidSche/raven-go/pkg/events"
)

func TestBuildAnomalyTrendResponseSeparatesRuleIdentities(t *testing.T) {
	base := time.Date(2026, time.September, 27, 11, 0, 0, 0, time.UTC)
	baseAttrs := map[string]any{
		"model_artifact_hash":     "hash-rule",
		"deployment_binding_id":   "deployment-rule",
		"threshold":               0.045,
		"threshold_version":       "thr-rule",
		"decision_policy_version": "policy-rule",
		"region_policy_version":   "region-rule",
		"observe_only":            false,
	}

	oldRuleAttrs := make(map[string]any, len(baseAttrs)+3)
	for key, value := range baseAttrs {
		oldRuleAttrs[key] = value
	}
	oldRuleAttrs["rule_id"] = "old_rule"
	oldRuleAttrs["rule_version"] = "v1"
	oldRuleAttrs["anomaly_score"] = 0.10

	newRuleAttrs := make(map[string]any, len(baseAttrs)+3)
	for key, value := range baseAttrs {
		newRuleAttrs[key] = value
	}
	newRuleAttrs["rule_id"] = "new_rule"
	newRuleAttrs["rule_version"] = "v2"
	newRuleAttrs["anomaly_score"] = 0.20

	got := BuildAnomalyTrendResponse([]*events.Event{
		{Type: events.EventType("anomaly_score"), Timestamp: base, Attributes: oldRuleAttrs},
		{Type: events.EventType("anomaly_score"), Timestamp: base.Add(time.Second), Attributes: newRuleAttrs},
	}, 200, 60)

	if len(got.Series) != 2 {
		t.Fatalf("different rule identities must produce separate series, got %d", len(got.Series))
	}
	for _, series := range got.Series {
		if series.AnomalyEvents != 1 {
			t.Fatalf("each rule identity should have exactly one event, got %+v", series)
		}
	}
	found := map[string]bool{}
	for _, series := range got.Series {
		key := series.Identity.RuleID + "/" + series.Identity.RuleVersion
		found[key] = true
	}
	if !found["old_rule/v1"] || !found["new_rule/v2"] {
		t.Fatalf("expected old_rule/v1 and new_rule/v2 series, got %v", found)
	}
}
