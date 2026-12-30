package scenario

import (
	"context"
	"fmt"
	"time"

	"github.com/DavidSche/raven-go/internal/store/model"
)

func (m *Manager) CreateScenario(ctx context.Context, s *model.Scenario) error {
	if s.ID == "" {
		s.ID = generateID("sc_")
	}
	if s.Status == "" {
		s.Status = string(ScenarioStatusDraft)
	}
	return m.store.CreateScenario(ctx, s)
}

func (m *Manager) GetScenario(ctx context.Context, id string) (*model.Scenario, error) {
	return m.store.GetScenario(ctx, id)
}

func (m *Manager) ListScenarios(ctx context.Context) ([]*model.Scenario, error) {
	return m.store.ListScenarios(ctx)
}

func (m *Manager) UpdateScenario(ctx context.Context, s *model.Scenario) error {
	return m.store.UpdateScenario(ctx, s)
}

func (m *Manager) DeleteScenario(ctx context.Context, id string) error {
	m.deployMu.Lock()
	defer m.deployMu.Unlock()

	// 在删除前收集 scenario 关联的 Rule/Action ID，用于删除后做孤儿 GC。
	// 删除 scenario 时关联表（rule_scenarios/action_scenarios）会因外键级联被清空，
	// 之后这些 Rule/Action 若无其他 scenario 引用即为孤儿，需物理删除避免膨胀。
	ruleIDs, _ := m.store.ListScenarioRuleIDs(ctx, id)
	actionIDs, _ := m.store.ListScenarioActionIDs(ctx, id)

	m.detachScenarioFromAllChannels(id)
	if m.ruleEngine != nil {
		m.ruleEngine.ClearRulesForScenario(id)
	}
	if err := m.store.DeleteScenario(ctx, id); err != nil {
		return err
	}

	m.gcOrphanRules(ctx, ruleIDs)
	m.gcOrphanActions(ctx, actionIDs)
	return nil
}

// gcOrphanRules 物理删除已无任何 scenario 引用的 Rule。
func (m *Manager) gcOrphanRules(ctx context.Context, ruleIDs []string) {
	for _, rid := range ruleIDs {
		remaining, err := m.store.ListRuleScenarios(ctx, rid)
		if err != nil {
			m.log.Warnw("failed to list rule scenarios during GC", "ruleID", rid, "error", err)
			continue
		}
		if len(remaining) == 0 {
			if err := m.store.DeleteRule(ctx, rid); err != nil {
				m.log.Warnw("failed to GC orphan rule", "ruleID", rid, "error", err)
			}
		}
	}
}

// gcOrphanActions 物理删除已无任何 scenario 引用的 Action。
func (m *Manager) gcOrphanActions(ctx context.Context, actionIDs []string) {
	for _, aid := range actionIDs {
		remaining, err := m.store.ListActionScenarios(ctx, aid)
		if err != nil {
			m.log.Warnw("failed to list action scenarios during GC", "actionID", aid, "error", err)
			continue
		}
		if len(remaining) == 0 {
			if err := m.store.DeleteAction(ctx, aid); err != nil {
				m.log.Warnw("failed to GC orphan action", "actionID", aid, "error", err)
			}
		}
	}
}

func (m *Manager) getChannelBindings(sc *model.Scenario) []model.ChannelBinding {
	if len(sc.ChannelBindings) > 0 {
		return sc.ChannelBindings
	}
	bindings := make([]model.ChannelBinding, len(sc.ChannelRefs))
	for i, ref := range sc.ChannelRefs {
		bindings[i] = model.ChannelBinding{
			ChannelID: ref.ChannelID,
			Profile:   ref.Profile,
			IsPrimary: ref.IsPrimary,
		}
	}
	return bindings
}

func (m *Manager) getEffectivePipeline(sc *model.Scenario) *model.PipelineDef {
	if sc.DefaultPipeline != nil && len(sc.DefaultPipeline.Stages) > 0 {
		return sc.DefaultPipeline
	}
	if sc.Pipeline != nil && len(sc.Pipeline.Stages) > 0 {
		return sc.Pipeline
	}
	return nil
}

func countGlobalRules(rules []*model.RuleDef) int {
	n := 0
	for _, r := range rules {
		if r.ChannelID == "" {
			n++
		}
	}
	return n
}

func generateID(prefix string) string {
	return fmt.Sprintf("%s%d", prefix, time.Now().UnixMilli())
}
