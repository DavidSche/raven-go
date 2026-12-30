package api

import (
	"testing"

	"github.com/DavidSche/raven-go/internal/store/model"
)

func TestValidateRuleDef(t *testing.T) {
	t.Run("complete rule passes validation", func(t *testing.T) {
		r := model.RuleDef{
			ID:   "rule_test",
			Name: "test rule",
			Trigger: model.RuleTrigger{
				Event: "enter_region",
			},
			When: model.RuleCondition{
				All: []model.RuleCondition{
					{Fact: "class", Operator: "eq", Value: "person"},
				},
			},
			Then: []model.ActionRef{
				{Action: "notify"},
			},
			Aggregate: &model.AggregateDef{Type: "count", WindowSec: 30},
			Having:    &model.HavingCondition{Operator: ">", Value: 0},
		}
		if err := validateRuleDef(r); err != nil {
			t.Errorf("unexpected error: %v", err)
		}
	})

	t.Run("empty id returns error", func(t *testing.T) {
		r := model.RuleDef{
			ID:   "",
			Name: "test",
			Trigger: model.RuleTrigger{
				Event: "enter_region",
			},
			Then: []model.ActionRef{{Action: "notify"}},
		}
		if err := validateRuleDef(r); err == nil {
			t.Error("expected error for empty id, got nil")
		} else if err.Error() != "id is required" {
			t.Errorf("got %q, want %q", err.Error(), "id is required")
		}
	})

	t.Run("empty name returns error", func(t *testing.T) {
		r := model.RuleDef{
			ID:   "rule_test",
			Name: "",
			Trigger: model.RuleTrigger{
				Event: "enter_region",
			},
			Then: []model.ActionRef{{Action: "notify"}},
		}
		if err := validateRuleDef(r); err == nil {
			t.Error("expected error for empty name, got nil")
		} else if err.Error() != "name is required" {
			t.Errorf("got %q, want %q", err.Error(), "name is required")
		}
	})

	t.Run("empty trigger.event returns error", func(t *testing.T) {
		r := model.RuleDef{
			ID:      "rule_test",
			Name:    "test",
			Trigger: model.RuleTrigger{},
			Then:    []model.ActionRef{{Action: "notify"}},
		}
		if err := validateRuleDef(r); err == nil {
			t.Error("expected error for empty trigger.event, got nil")
		} else if err.Error() != "trigger.event is required" {
			t.Errorf("got %q, want %q", err.Error(), "trigger.event is required")
		}
	})

	t.Run("nil then (no actions) returns error", func(t *testing.T) {
		r := model.RuleDef{
			ID:   "rule_test",
			Name: "test",
			Trigger: model.RuleTrigger{
				Event: "enter_region",
			},
			Then: nil,
		}
		if err := validateRuleDef(r); err == nil {
			t.Error("expected error for nil then, got nil")
		} else if err.Error() != "then (at least one action) is required" {
			t.Errorf("got %q, want %q", err.Error(), "then (at least one action) is required")
		}
	})

	t.Run("empty then slice returns error", func(t *testing.T) {
		r := model.RuleDef{
			ID:   "rule_test",
			Name: "test",
			Trigger: model.RuleTrigger{
				Event: "enter_region",
			},
			Then: []model.ActionRef{},
		}
		if err := validateRuleDef(r); err == nil {
			t.Error("expected error for empty then slice, got nil")
		} else if err.Error() != "then (at least one action) is required" {
			t.Errorf("got %q, want %q", err.Error(), "then (at least one action) is required")
		}
	})

	t.Run("multiple missing fields returns first error (id)", func(t *testing.T) {
		r := model.RuleDef{}
		if err := validateRuleDef(r); err == nil {
			t.Error("expected error for empty rule, got nil")
		} else if err.Error() != "id is required" {
			t.Errorf("got %q, want %q", err.Error(), "id is required")
		}
	})

	t.Run("zero value When (no conditions) is valid", func(t *testing.T) {
		r := model.RuleDef{
			ID:   "rule_test",
			Name: "trigger-only rule",
			Trigger: model.RuleTrigger{
				Event: "enter_region",
			},
			When: model.RuleCondition{}, // zero value = no filter = valid
			Then: []model.ActionRef{{Action: "notify"}},
		}
		if err := validateRuleDef(r); err != nil {
			t.Errorf("expected no error for trigger-only rule, got: %v", err)
		}
	})

	t.Run("nil aggregate/having is valid", func(t *testing.T) {
		r := model.RuleDef{
			ID:   "rule_test",
			Name: "no-aggregation rule",
			Trigger: model.RuleTrigger{
				Event: "enter_region",
			},
			When:      model.RuleCondition{Fact: "class", Operator: "eq", Value: "person"},
			Then:      []model.ActionRef{{Action: "notify"}},
			Aggregate: nil,
			Having:    nil,
		}
		if err := validateRuleDef(r); err != nil {
			t.Errorf("expected no error for rule without aggregation, got: %v", err)
		}
	})
}
