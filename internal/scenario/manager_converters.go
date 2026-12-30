package scenario

import (
	"github.com/DavidSche/raven-go/internal/pipeline/dsl"
	"github.com/DavidSche/raven-go/internal/store/model"
)

func (m *Manager) buildDSLRulesForChannel(sc *model.Scenario, channelID string) []*dsl.DSLRuleDef {
	channelRules := make([]*model.RuleDef, 0, len(sc.Rules))
	for _, r := range sc.Rules {
		if r.ChannelID == "" || r.ChannelID == channelID {
			channelRules = append(channelRules, r)
		}
	}
	if len(channelRules) == 0 {
		return nil
	}
	return m.buildDSLRulesFromDefs(channelRules)
}

func (m *Manager) buildDSLRulesFromDefs(rules []*model.RuleDef) []*dsl.DSLRuleDef {
	result := make([]*dsl.DSLRuleDef, 0, len(rules))
	for i := range rules {
		r := rules[i]
		when := convertCondition(r.When)

		if r.Trigger.ClassValue != "" {
			classCond := dsl.Condition{
				Fact:     "class",
				Operator: "eq",
				Value:    r.Trigger.ClassValue,
			}
			if when.IsLeaf() && when.Fact == "" {
				when = classCond
			} else {
				existing := when
				when = dsl.Condition{
					All: []dsl.Condition{classCond, existing},
				}
			}
		}

		dslDef := &dsl.DSLRuleDef{
			ID:            r.ID,
			Name:          r.Name,
			Enabled:       r.Enabled,
			DwellTimeMode: r.DwellTimeMode,
			When:          when,
			Aggregate:     convertAggregate(r.Aggregate),
			Having:        convertHaving(r.Having),
			Then:          convertActions(r.Then, r.Trigger.Event),
		}
		if r.Trigger.Event != "" {
			dslDef.Trigger = dsl.Trigger{
				Event:          r.Trigger.Event,
				RoiRefs:        append([]string(nil), r.Trigger.RoiRefs...),
				DwellThreshold: float64(r.Trigger.DwellThreshold),
				CountOperator:  r.Trigger.CountOperator,
				CountValue:     float64(r.Trigger.CountValue),
			}
		}
		result = append(result, dslDef)
	}
	return result
}

func convertCondition(c model.RuleCondition) dsl.Condition {
	result := dsl.Condition{
		Fact:     c.Fact,
		Operator: c.Operator,
		Value:    c.Value,
		RoiRefs:  c.RoiRefs,
	}
	if len(c.All) > 0 {
		result.All = make([]dsl.Condition, len(c.All))
		for i, sub := range c.All {
			result.All[i] = convertCondition(sub)
		}
	}
	if len(c.Any) > 0 {
		result.Any = make([]dsl.Condition, len(c.Any))
		for i, sub := range c.Any {
			result.Any[i] = convertCondition(sub)
		}
	}
	return result
}

func convertAggregate(a *model.AggregateDef) *dsl.Aggregate {
	if a == nil {
		return nil
	}
	return &dsl.Aggregate{
		Type:      a.Type,
		WindowSec: a.WindowSec,
		GroupBy:   a.GroupBy,
	}
}

func convertHaving(h *model.HavingCondition) *dsl.HavingCondition {
	if h == nil {
		return nil
	}
	return &dsl.HavingCondition{
		Operator: h.Operator,
		Value:    h.Value,
	}
}

func convertActions(actions []model.ActionRef, triggerEvent string) []dsl.Action {
	result := make([]dsl.Action, len(actions))
	for i, a := range actions {
		params := a.Params
		if a.Action == "alert" {
			if params == nil {
				params = make(map[string]any)
			}
			if _, ok := params["event_type"]; !ok {
				params["event_type"] = inferEventType(triggerEvent)
			}
		}
		result[i] = dsl.Action{
			Action: a.Action,
			Params: params,
		}
	}
	return result
}

func inferEventType(triggerEvent string) string {
	switch triggerEvent {
	case "enter_region":
		return "intrusion"
	case "exit_region":
		return "roi_exit"
	case "dwell", "dwell_time":
		return "dwell"
	case "cross_line":
		return "cross_line"
	case "in_region":
		return "intrusion"
	default:
		return "intrusion"
	}
}
