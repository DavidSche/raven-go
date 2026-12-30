package scenario

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/pipeline/engine"
	"github.com/DavidSche/raven-go/internal/store/model"
	"github.com/DavidSche/raven-go/pkg/events"
	"github.com/DavidSche/raven-go/pkg/logger"
)

type CrossChannelCondition struct {
	ChannelID string `json:"channel_id"`
	Class     string `json:"class"`
	Operator  string `json:"operator"`
	Value     int    `json:"value"`
}

type CrossChannelRule struct {
	ID          string
	ScenarioID  string
	Name        string
	Enabled     bool
	Conditions  []CrossChannelCondition
	LogicOp     string
	CooldownSec int
	Actions     []model.ActionRef
	LastFiredAt atomic.Int64
}

type ScenarioRuleEngine struct {
	stateStore    *ChannelStateStore
	timelineStore *engine.FrameTimelineStore
	eventBus      events.EventBus
	rules         map[string]*CrossChannelRule
	ruleMu        sync.RWMutex
	log           *zap.SugaredLogger
}

func NewScenarioRuleEngine(stateStore *ChannelStateStore, eventBus events.EventBus) *ScenarioRuleEngine {
	return &ScenarioRuleEngine{
		stateStore: stateStore,
		eventBus:   eventBus,
		rules:      make(map[string]*CrossChannelRule),
		log: logger.With(
			zap.String("component", "scenario_rule_engine"),
		),
	}
}

func (e *ScenarioRuleEngine) SetTimelineStore(store *engine.FrameTimelineStore) {
	e.timelineStore = store
}

func (e *ScenarioRuleEngine) AddRule(rule *CrossChannelRule) {
	e.ruleMu.Lock()
	defer e.ruleMu.Unlock()
	e.rules[rule.ID] = rule
}

func (e *ScenarioRuleEngine) RemoveRule(ruleID string) {
	e.ruleMu.Lock()
	defer e.ruleMu.Unlock()
	delete(e.rules, ruleID)
}

func (e *ScenarioRuleEngine) ClearRulesForScenario(scenarioID string) {
	e.ruleMu.Lock()
	defer e.ruleMu.Unlock()
	for id, rule := range e.rules {
		if rule.ScenarioID == scenarioID {
			delete(e.rules, id)
		}
	}
}

func (e *ScenarioRuleEngine) LoadRulesFromScenario(sc *model.Scenario) {
	e.ClearRulesForScenario(sc.ID)

	for _, r := range sc.Rules {
		if r.Scope == "channel" && r.ChannelID != "" {
			continue
		}
		if len(r.When.All) == 0 && len(r.When.Any) == 0 {
			continue
		}

		conditions := e.extractCrossChannelConditions(r)
		if len(conditions) == 0 {
			continue
		}

		cooldownSec := 0
		if r.Aggregate != nil && r.Aggregate.WindowSec > 0 {
			cooldownSec = r.Aggregate.WindowSec
		}

		logicOp := "and"
		if len(r.When.Any) > 0 {
			logicOp = "or"
		}

		crossRule := &CrossChannelRule{
			ID:          r.ID,
			ScenarioID:  sc.ID,
			Name:        r.Name,
			Enabled:     r.Enabled,
			Conditions:  conditions,
			LogicOp:     logicOp,
			CooldownSec: cooldownSec,
			Actions:     r.Then,
		}

		e.AddRule(crossRule)
		e.log.Infow("loaded cross-channel rule",
			"ruleID", r.ID, "scenarioID", sc.ID, "conditionCount", len(conditions))
	}
}

func (e *ScenarioRuleEngine) extractCrossChannelConditions(r *model.RuleDef) []CrossChannelCondition {
	conds := r.When.All
	if len(conds) == 0 {
		conds = r.When.Any
	}
	conditions := make([]CrossChannelCondition, 0, len(conds))

	for _, c := range conds {
		if c.Fact == "" {
			continue
		}

		channelID, class := e.parseCrossChannelFact(c.Fact)
		if channelID == "" {
			continue
		}

		value := 0
		if v, ok := c.Value.(float64); ok {
			value = int(v)
		} else if v, ok := c.Value.(int); ok {
			value = v
		}

		conditions = append(conditions, CrossChannelCondition{
			ChannelID: channelID,
			Class:     class,
			Operator:  c.Operator,
			Value:     value,
		})
	}

	return conditions
}

func (e *ScenarioRuleEngine) parseCrossChannelFact(fact string) (channelID string, class string) {
	if len(fact) < 9 || fact[:8] != "channel:" {
		return "", ""
	}
	rest := fact[8:]
	for i, c := range rest {
		if c == ':' {
			return rest[:i], rest[i+1:]
		}
	}
	return rest, ""
}

func (e *ScenarioRuleEngine) Evaluate() {
	e.ruleMu.RLock()
	rules := make([]*CrossChannelRule, 0, len(e.rules))
	for _, r := range e.rules {
		if r.Enabled {
			rules = append(rules, r)
		}
	}
	e.ruleMu.RUnlock()

	for _, rule := range rules {
		if e.evaluateRule(rule) {
			e.fireRule(rule)
		}
	}
}

func (e *ScenarioRuleEngine) evaluateRule(rule *CrossChannelRule) bool {
	if rule.CooldownSec > 0 {
		lastFired := rule.LastFiredAt.Load()
		if lastFired > 0 && time.Since(time.UnixMilli(lastFired)) < time.Duration(rule.CooldownSec)*time.Second {
			return false
		}
	}

	if rule.LogicOp == "or" {
		for _, cond := range rule.Conditions {
			if e.evaluateCondition(cond) {
				return true
			}
		}
		return false
	}

	for _, cond := range rule.Conditions {
		if !e.evaluateCondition(cond) {
			return false
		}
	}
	return len(rule.Conditions) > 0
}

func (e *ScenarioRuleEngine) evaluateCondition(cond CrossChannelCondition) bool {
	if e.timelineStore != nil {
		return e.evaluateConditionFromTimeline(cond)
	}
	return e.evaluateConditionFromState(cond)
}

func (e *ScenarioRuleEngine) evaluateConditionFromTimeline(cond CrossChannelCondition) bool {
	v := e.timelineStore.LatestModelResult(cond.ChannelID, "detect")
	mr, ok := v.(*engine.ModelResult)
	// 注意：LatestModelResult 返回 any，nil 指针装箱后接口本身非 nil，
	// 故直接断言 + mr == nil 兜底（v == nil 恒假，已移除）。
	if !ok || mr == nil || len(mr.Detections) == 0 {
		return false
	}

	count := 0
	for _, d := range mr.Detections {
		if cond.Class == "" || d.ClassName == cond.Class || d.ClassName != "" && cond.Class != "" && matchClass(cond.Class, d.ClassName) {
			count++
		}
	}

	return compareCount(count, cond.Operator, cond.Value)
}

func (e *ScenarioRuleEngine) evaluateConditionFromState(cond CrossChannelCondition) bool {
	state := e.stateStore.GetChannelState(cond.ChannelID)
	if state == nil {
		return false
	}

	count := 0
	for _, d := range state.Detections {
		if cond.Class == "" || d.Class == cond.Class {
			count += d.Count
		}
	}

	return compareCount(count, cond.Operator, cond.Value)
}

func compareCount(count int, operator string, value int) bool {
	switch operator {
	case "eq", "==":
		return count == value
	case "ne", "!=":
		return count != value
	case "gt", ">":
		return count > value
	case "ge", ">=":
		return count >= value
	case "lt", "<":
		return count < value
	case "le", "<=":
		return count <= value
	default:
		return count > 0
	}
}

func matchClass(pattern, className string) bool {
	return pattern == className || pattern == "*"
}

func (e *ScenarioRuleEngine) fireRule(rule *CrossChannelRule) {
	rule.LastFiredAt.Store(time.Now().UnixMilli())

	if e.eventBus != nil {
		evt := &events.Event{
			Type:       "cross_channel_alert",
			ScenarioID: rule.ScenarioID,
			Attributes: map[string]any{
				"rule_id":   rule.ID,
				"rule_name": rule.Name,
				"message":   fmt.Sprintf("跨摄像头规则触发: %s", rule.Name),
			},
		}
		e.eventBus.Publish(evt)
	}

	e.log.Infow("cross-channel rule fired",
		"ruleID", rule.ID, "scenarioID", rule.ScenarioID, "ruleName", rule.Name)
}

func (e *ScenarioRuleEngine) StartEvaluationLoop(interval time.Duration) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logger.Errorw("panic recovered in goroutine", "error", r)
			}
		}()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for range ticker.C {
			e.Evaluate()
		}
	}()

	e.log.Infow("cross-channel rule evaluation loop started", "interval", interval.String())
}
