package postgres

import (
	"context"
	"testing"

	"github.com/DavidSche/raven-go/internal/store/model"
)

func TestChannel_CRUD(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	ch := &model.ChannelRecord{
		ID:     "pg_chan_crud_1",
		Source: "rtsp://pg.example.com/stream1",
		Status: "created",
		Config: map[string]any{"protocol": "tcp"},
	}
	defer cleanupIDs(t, s, map[string][]string{"channel": {ch.ID}})

	if err := s.SaveChannel(ctx, ch); err != nil {
		t.Fatalf("SaveChannel failed: %v", err)
	}

	got, err := s.GetChannel(ctx, ch.ID)
	if err != nil {
		t.Fatalf("GetChannel failed: %v", err)
	}
	if got.Source != ch.Source {
		t.Errorf("source = %q, want %q", got.Source, ch.Source)
	}

	// UpdateChannel
	ch.Status = "running"
	ch.Profile = "high_res"
	if err := s.UpdateChannel(ctx, ch); err != nil {
		t.Fatalf("UpdateChannel failed: %v", err)
	}
	got2, _ := s.GetChannel(ctx, ch.ID)
	if got2.Status != "running" || got2.Profile != "high_res" {
		t.Errorf("after update: status=%q profile=%q", got2.Status, got2.Profile)
	}

	// PatchChannelStatus
	if err := s.PatchChannelStatus(ctx, ch.ID, "stopped"); err != nil {
		t.Fatalf("PatchChannelStatus failed: %v", err)
	}
	got3, _ := s.GetChannel(ctx, ch.ID)
	if got3.Status != "stopped" {
		t.Errorf("status after patch = %q, want %q", got3.Status, "stopped")
	}

	// PatchChannelDesiredStatus
	if err := s.PatchChannelDesiredStatus(ctx, ch.ID, "running"); err != nil {
		t.Fatalf("PatchChannelDesiredStatus failed: %v", err)
	}

	// PatchChannelResolution
	if err := s.PatchChannelResolution(ctx, ch.ID, 1920, 1080); err != nil {
		t.Fatalf("PatchChannelResolution failed: %v", err)
	}
	got4, _ := s.GetChannel(ctx, ch.ID)
	if got4.Width != 1920 || got4.Height != 1080 {
		t.Errorf("resolution = %dx%d, want 1920x1080", got4.Width, got4.Height)
	}

	// ListChannels
	list, err := s.ListChannels(ctx)
	if err != nil {
		t.Fatalf("ListChannels failed: %v", err)
	}
	if len(list) < 1 {
		t.Errorf("ListChannels count = %d, want >= 1", len(list))
	}

	// DeleteChannelCascade
	if err := s.DeleteChannelCascade(ctx, ch.ID); err != nil {
		t.Fatalf("DeleteChannelCascade failed: %v", err)
	}
	_, err = s.GetChannel(ctx, ch.ID)
	if err == nil {
		t.Error("GetChannel after delete should return error")
	}
}

func TestChannel_InsertAndDuplicate(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	ch := &model.ChannelRecord{
		ID: "pg_chan_ins_1", Source: "rtsp://pg-insert.test", Status: "created",
	}
	defer cleanupIDs(t, s, map[string][]string{"channel": {ch.ID}})

	if err := s.InsertChannel(ctx, ch); err != nil {
		t.Fatalf("InsertChannel failed: %v", err)
	}

	// 重复 InsertChannel 应返回 error
	if err := s.InsertChannel(ctx, ch); err == nil {
		t.Error("InsertChannel duplicate should return error")
	}

	// SaveChannel（INSERT OR REPLACE）可覆盖
	ch.Status = "running"
	if err := s.SaveChannel(ctx, ch); err != nil {
		t.Fatalf("SaveChannel upsert failed: %v", err)
	}
}

// ============================================================================
//  Rule CRUD 测试
// ============================================================================

func TestRule_CRUDWithScenarioAssociations(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	sc := &model.Scenario{ID: "pg_sc_rule_1", Name: "PG Rule Test", Status: "draft"}
	if err := s.CreateScenario(ctx, sc); err != nil {
		t.Fatalf("CreateScenario failed: %v", err)
	}
	defer cleanupIDs(t, s, map[string][]string{"scenario": {sc.ID}})

	rule := &model.RuleDef{
		ID: "pg_rule_crud_1", Name: "PG Motion Rule", Enabled: true,
		Trigger: model.RuleTrigger{Event: "motion_detected"},
	}
	defer cleanupIDs(t, s, map[string][]string{"rule": {rule.ID}})

	if err := s.SaveRule(ctx, rule); err != nil {
		t.Fatalf("SaveRule failed: %v", err)
	}

	if err := s.AssociateRuleWithScenario(ctx, rule.ID, sc.ID); err != nil {
		t.Fatalf("AssociateRuleWithScenario failed: %v", err)
	}

	got, err := s.GetRule(ctx, rule.ID)
	if err != nil {
		t.Fatalf("GetRule failed: %v", err)
	}
	if got.Name != "PG Motion Rule" {
		t.Errorf("rule name = %q", got.Name)
	}

	// ListRulesByScenario
	rules, err := s.ListRulesByScenario(ctx, sc.ID)
	if err != nil {
		t.Fatalf("ListRulesByScenario failed: %v", err)
	}
	if len(rules) != 1 || rules[0].ID != rule.ID {
		t.Errorf("ListRulesByScenario = %v, want [pg_rule_crud_1]", len(rules))
	}

	// ListRules
	allRules, err := s.ListRules(ctx)
	if err != nil {
		t.Fatalf("ListRules failed: %v", err)
	}
	if len(allRules) < 1 {
		t.Errorf("ListRules empty, expected at least 1 rule")
	}

	// ListRuleScenarios
	scIDs, err := s.ListRuleScenarios(ctx, rule.ID)
	if err != nil {
		t.Fatalf("ListRuleScenarios failed: %v", err)
	}
	if len(scIDs) != 1 || scIDs[0] != sc.ID {
		t.Errorf("ListRuleScenarios = %v, want [%s]", scIDs, sc.ID)
	}

	// ListScenarioRuleIDs
	ruleIDs, err := s.ListScenarioRuleIDs(ctx, sc.ID)
	if err != nil {
		t.Fatalf("ListScenarioRuleIDs failed: %v", err)
	}
	if len(ruleIDs) != 1 || ruleIDs[0] != rule.ID {
		t.Errorf("ListScenarioRuleIDs = %v", ruleIDs)
	}

	// DissociateRuleFromScenario
	if err := s.DissociateRuleFromScenario(ctx, rule.ID, sc.ID); err != nil {
		t.Fatalf("DissociateRuleFromScenario failed: %v", err)
	}
	rules2, _ := s.ListRulesByScenario(ctx, sc.ID)
	if len(rules2) != 0 {
		t.Errorf("rules after dissociation = %d, want 0", len(rules2))
	}

	// DeleteRule
	if err := s.DeleteRule(ctx, rule.ID); err != nil {
		t.Fatalf("DeleteRule failed: %v", err)
	}
}

// ============================================================================
//  Action CRUD 测试
// ============================================================================

func TestAction_CRUDWithScenarioAssociations(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	sc := &model.Scenario{ID: "pg_sc_action_1", Name: "PG Action Test", Status: "draft"}
	if err := s.CreateScenario(ctx, sc); err != nil {
		t.Fatalf("CreateScenario failed: %v", err)
	}
	defer cleanupIDs(t, s, map[string][]string{"scenario": {sc.ID}})

	action := &model.ActionDef{
		ID: "pg_action_crud_1", Name: "PG Webhook Alert", Type: "webhook",
		Params: map[string]any{"url": "https://hooks.example.com/alert"},
	}
	defer cleanupIDs(t, s, map[string][]string{"action": {action.ID}})

	if err := s.SaveAction(ctx, action); err != nil {
		t.Fatalf("SaveAction failed: %v", err)
	}

	if err := s.AssociateActionWithScenario(ctx, action.ID, sc.ID); err != nil {
		t.Fatalf("AssociateActionWithScenario failed: %v", err)
	}

	got, err := s.GetAction(ctx, action.ID)
	if err != nil {
		t.Fatalf("GetAction failed: %v", err)
	}
	if got.Name != "PG Webhook Alert" {
		t.Errorf("name = %q", got.Name)
	}

	// ListActionsByScenario
	actions, err := s.ListActionsByScenario(ctx, sc.ID)
	if err != nil {
		t.Fatalf("ListActionsByScenario failed: %v", err)
	}
	if len(actions) != 1 {
		t.Fatalf("ListActionsByScenario count = %d, want 1", len(actions))
	}

	// ListActions
	allActions, err := s.ListActions(ctx)
	if err != nil {
		t.Fatalf("ListActions failed: %v", err)
	}
	if len(allActions) < 1 {
		t.Errorf("ListActions empty")
	}

	// ListActionScenarios
	scIDs, err := s.ListActionScenarios(ctx, action.ID)
	if err != nil {
		t.Fatalf("ListActionScenarios failed: %v", err)
	}
	if len(scIDs) != 1 || scIDs[0] != sc.ID {
		t.Errorf("ListActionScenarios = %v", scIDs)
	}

	// ListScenarioActionIDs
	actionIDs, err := s.ListScenarioActionIDs(ctx, sc.ID)
	if err != nil {
		t.Fatalf("ListScenarioActionIDs failed: %v", err)
	}
	if len(actionIDs) != 1 || actionIDs[0] != action.ID {
		t.Errorf("ListScenarioActionIDs = %v", actionIDs)
	}

	// DissociateActionFromScenario
	if err := s.DissociateActionFromScenario(ctx, action.ID, sc.ID); err != nil {
		t.Fatalf("DissociateActionFromScenario failed: %v", err)
	}
	actions2, _ := s.ListActionsByScenario(ctx, sc.ID)
	if len(actions2) != 0 {
		t.Errorf("actions after dissociation = %d, want 0", len(actions2))
	}

	// DeleteAction
	if err := s.DeleteAction(ctx, action.ID); err != nil {
		t.Fatalf("DeleteAction failed: %v", err)
	}
}

// ============================================================================
//  Spatial Asset CRUD 测试
// ============================================================================
