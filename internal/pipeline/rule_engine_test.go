package pipeline

import (
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

type testRule struct {
	id   string
	kind string
}

func (r testRule) ID() string { return r.id }

func (r testRule) Type() string { return r.kind }

func (r testRule) Evaluate(_ []*types.Detection, _ int, _ int, _ *core.RuleContext) []*core.RuleEvent {
	return nil
}

func (r testRule) Cleanup(_ time.Time) {}

func TestRuleEngineRulePresenceCache(t *testing.T) {
	engine := NewRuleEngine(5*time.Second, NewROIManager(nil))

	if engine.HasROIRules() {
		t.Fatal("expected no ROI rules initially")
	}
	if engine.HasGlobalRules() {
		t.Fatal("expected no global rules initially")
	}

	roiRule := testRule{id: "roi-1", kind: "intrusion"}
	globalRule := testRule{id: "global-1", kind: "count"}
	engine.AttachGroup("scenario-a", []core.Rule{roiRule}, []core.Rule{globalRule})

	if !engine.HasROIRules() {
		t.Fatal("expected ROI rules after attach")
	}
	if !engine.HasGlobalRules() {
		t.Fatal("expected global rules after attach")
	}

	engine.DetachGroup("scenario-a")
	if engine.HasROIRules() {
		t.Fatal("expected ROI rules to clear after detach")
	}
	if engine.HasGlobalRules() {
		t.Fatal("expected global rules to clear after detach")
	}

	engine.AddGlobalRule(globalRule)
	if !engine.HasGlobalRules() {
		t.Fatal("expected global rule after add")
	}

	engine.ClearROIRules()
	if engine.HasROIRules() {
		t.Fatal("expected no ROI rules after clear")
	}

	engine.Reset()
	if engine.HasROIRules() || engine.HasGlobalRules() {
		t.Fatal("expected no rules after reset")
	}
}
