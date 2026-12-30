package sqlite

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
		ID:     "chan_crud_1",
		Source: "rtsp://example.com/stream1",
		Status: "created",
		Config: map[string]any{"protocol": "tcp"},
	}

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
	if got2.Status != "running" {
		t.Errorf("status after update = %q, want %q", got2.Status, "running")
	}
	if got2.Profile != "high_res" {
		t.Errorf("profile after update = %q, want %q", got2.Profile, "high_res")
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
		t.Errorf("resolution after patch = %dx%d, want 1920x1080", got4.Width, got4.Height)
	}

	// ListChannels
	list, err := s.ListChannels(ctx)
	if err != nil {
		t.Fatalf("ListChannels failed: %v", err)
	}
	if len(list) != 1 {
		t.Errorf("ListChannels count = %d, want 1", len(list))
	}

	// DeleteChannelCascade
	if err := s.DeleteChannelCascade(ctx, ch.ID); err != nil {
		t.Fatalf("DeleteChannelCascade failed: %v", err)
	}
	gotDeletedChan, _ := s.GetChannel(ctx, ch.ID)
	if gotDeletedChan != nil {
		t.Errorf("GetChannel after delete returned %v, want nil", gotDeletedChan)
	}
}

// ============================================================================
//  Rule CRUD 测试
// ============================================================================

func TestRule_CRUDWithScenarioAssociations(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	// 先创建场景
	sc := &model.Scenario{ID: "sc_rule_1", Name: "Rule Test", Status: "draft"}
	if err := s.CreateScenario(ctx, sc); err != nil {
		t.Fatalf("CreateScenario failed: %v", err)
	}

	rule := &model.RuleDef{
		ID: "rule_assoc_1", Name: "Motion Rule", Enabled: true,
		Trigger: model.RuleTrigger{Event: "motion_detected"},
	}

	// SaveRule
	if err := s.SaveRule(ctx, rule); err != nil {
		t.Fatalf("SaveRule failed: %v", err)
	}

	// AssociateRuleWithScenario
	if err := s.AssociateRuleWithScenario(ctx, rule.ID, sc.ID); err != nil {
		t.Fatalf("AssociateRuleWithScenario failed: %v", err)
	}

	// GetRule
	got, err := s.GetRule(ctx, rule.ID)
	if err != nil {
		t.Fatalf("GetRule failed: %v", err)
	}
	if got.Name != "Motion Rule" {
		t.Errorf("rule name = %q, want %q", got.Name, "Motion Rule")
	}

	// ListRulesByScenario
	rules, err := s.ListRulesByScenario(ctx, sc.ID)
	if err != nil {
		t.Fatalf("ListRulesByScenario failed: %v", err)
	}
	if len(rules) != 1 {
		t.Fatalf("ListRulesByScenario count = %d, want 1", len(rules))
	}
	if rules[0].ID != rule.ID {
		t.Errorf("rule ID = %q, want %q", rules[0].ID, rule.ID)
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
		t.Errorf("ListScenarioRuleIDs = %v, want [%s]", ruleIDs, rule.ID)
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
	gotDeletedRule, _ := s.GetRule(ctx, rule.ID)
	if gotDeletedRule != nil {
		t.Errorf("GetRule after delete returned %v, want nil", gotDeletedRule)
	}
}

// ============================================================================
//  Action CRUD 测试
// ============================================================================

func TestAction_CRUDWithScenarioAssociations(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	sc := &model.Scenario{ID: "sc_action_1", Name: "Action Test", Status: "draft"}
	if err := s.CreateScenario(ctx, sc); err != nil {
		t.Fatalf("CreateScenario failed: %v", err)
	}

	action := &model.ActionDef{
		ID: "action_assoc_1", Name: "Webhook Alert", Type: "webhook",
		Params: map[string]any{"url": "https://hooks.example.com/alert"},
	}

	// SaveAction
	if err := s.SaveAction(ctx, action); err != nil {
		t.Fatalf("SaveAction failed: %v", err)
	}
	got, err := s.GetAction(ctx, action.ID)
	if err != nil {
		t.Fatalf("GetAction failed: %v", err)
	}
	if got.Name != "Webhook Alert" {
		t.Errorf("action name = %q, want %q", got.Name, "Webhook Alert")
	}

	// AssociateActionWithScenario
	if err := s.AssociateActionWithScenario(ctx, action.ID, sc.ID); err != nil {
		t.Fatalf("AssociateActionWithScenario failed: %v", err)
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
		t.Errorf("ListActions empty, expected at least 1 action")
	}

	// ListActionScenarios
	scIDs, err := s.ListActionScenarios(ctx, action.ID)
	if err != nil {
		t.Fatalf("ListActionScenarios failed: %v", err)
	}
	if len(scIDs) != 1 || scIDs[0] != sc.ID {
		t.Errorf("ListActionScenarios = %v, want [%s]", scIDs, sc.ID)
	}

	// ListScenarioActionIDs
	actionIDs, err := s.ListScenarioActionIDs(ctx, sc.ID)
	if err != nil {
		t.Fatalf("ListScenarioActionIDs failed: %v", err)
	}
	if len(actionIDs) != 1 || actionIDs[0] != action.ID {
		t.Errorf("ListScenarioActionIDs = %v, want [%s]", actionIDs, action.ID)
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
	gotDeletedAction, _ := s.GetAction(ctx, action.ID)
	if gotDeletedAction != nil {
		t.Errorf("GetAction after delete returned %v, want nil", gotDeletedAction)
	}
}

// ============================================================================
//  Spatial Asset CRUD 测试
// ============================================================================

func TestSpatialAsset_CRUD(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	sc := &model.Scenario{ID: "sc_asset_1", Name: "Asset Test", Status: "draft"}
	if err := s.CreateScenario(ctx, sc); err != nil {
		t.Fatalf("CreateScenario failed: %v", err)
	}

	asset := &model.SpatialAsset{
		ID: "sa_1", Name: "Detection Zone", Type: "rectangle",
		Points:    []model.Point{{X: 10, Y: 20}, {X: 200, Y: 300}},
		ChannelID: "chan_1",
		Metadata:  map[string]any{"label": "entry"},
	}

	if err := s.CreateSpatialAsset(ctx, sc.ID, asset); err != nil {
		t.Fatalf("CreateSpatialAsset failed: %v", err)
	}

	got, err := s.GetSpatialAsset(ctx, sc.ID, asset.ID)
	if err != nil {
		t.Fatalf("GetSpatialAsset failed: %v", err)
	}
	if got.Name != "Detection Zone" {
		t.Errorf("name = %q, want %q", got.Name, "Detection Zone")
	}
	if got.ChannelID != "chan_1" {
		t.Errorf("channel_id = %q, want %q", got.ChannelID, "chan_1")
	}

	// UpdateSpatialAsset
	asset.Name = "Updated Zone"
	if err := s.UpdateSpatialAsset(ctx, sc.ID, asset); err != nil {
		t.Fatalf("UpdateSpatialAsset failed: %v", err)
	}
	got2, _ := s.GetSpatialAsset(ctx, sc.ID, asset.ID)
	if got2.Name != "Updated Zone" {
		t.Errorf("name after update = %q, want %q", got2.Name, "Updated Zone")
	}

	// ListSpatialAssets
	list, err := s.ListSpatialAssets(ctx, sc.ID)
	if err != nil {
		t.Fatalf("ListSpatialAssets failed: %v", err)
	}
	if len(list) != 1 {
		t.Errorf("ListSpatialAssets count = %d, want 1", len(list))
	}

	// DeleteSpatialAsset
	if err := s.DeleteSpatialAsset(ctx, sc.ID, asset.ID); err != nil {
		t.Fatalf("DeleteSpatialAsset failed: %v", err)
	}
	gotDeletedAsset, _ := s.GetSpatialAsset(ctx, sc.ID, asset.ID)
	if gotDeletedAsset != nil {
		t.Errorf("GetSpatialAsset after delete returned %v, want nil", gotDeletedAsset)
	}
}

// ============================================================================
//  Subscriber CRUD 测试
// ============================================================================

func TestSubscriber_CRUD(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	sub := &model.SubscriberConfig{
		ID:         "sub_1",
		Name:       "Webhook Subscriber",
		Type:       "webhook",
		Enabled:    true,
		Config:     map[string]any{"url": "https://hooks.example.com/event"},
		EventTypes: []string{"alert", "warning"},
		Channels:   []string{"chan_1"},
	}

	if err := s.CreateSubscriber(ctx, sub); err != nil {
		t.Fatalf("CreateSubscriber failed: %v", err)
	}

	got, err := s.GetSubscriber(ctx, sub.ID)
	if err != nil {
		t.Fatalf("GetSubscriber failed: %v", err)
	}
	if got.Name != "Webhook Subscriber" {
		t.Errorf("name = %q, want %q", got.Name, "Webhook Subscriber")
	}
	if got.Enabled != true {
		t.Errorf("enabled = %v, want true", got.Enabled)
	}
	if url, ok := got.Config["url"].(string); !ok || url != "https://hooks.example.com/event" {
		t.Errorf("config.url = %v, want %v", got.Config["url"], "https://hooks.example.com/event")
	}

	// UpdateSubscriber
	sub.Enabled = false
	if err := s.UpdateSubscriber(ctx, sub); err != nil {
		t.Fatalf("UpdateSubscriber failed: %v", err)
	}
	got2, _ := s.GetSubscriber(ctx, sub.ID)
	if got2.Enabled != false {
		t.Errorf("enabled after update = %v, want false", got2.Enabled)
	}

	// ListSubscribers
	list, err := s.ListSubscribers(ctx)
	if err != nil {
		t.Fatalf("ListSubscribers failed: %v", err)
	}
	if len(list) != 1 {
		t.Errorf("ListSubscribers count = %d, want 1", len(list))
	}

	// DeleteSubscriber
	if err := s.DeleteSubscriber(ctx, sub.ID); err != nil {
		t.Fatalf("DeleteSubscriber failed: %v", err)
	}
	gotDeleted, _ := s.GetSubscriber(ctx, sub.ID)
	if gotDeleted != nil {
		t.Errorf("GetSubscriber after delete returned %v, want nil", gotDeleted)
	}
}

// ============================================================================
//  Model CRUD 测试
// ============================================================================

func TestModel_CRUD(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	m := &model.ModelRecord{
		ID:            "model_1",
		Type:          "yolo",
		ModelPath:     "/models/yolov8n.onnx",
		NumThreads:    4,
		ConfThreshold: 0.5,
		IOUThreshold:  0.45,
		InputSize:     640,
		NumClasses:    80,
		Classes:       []int{0, 1, 2},
		Half:          true,
		Segmentation:  false,
		Task:          "detect",
		Description:   "YOLOv8 nano",
	}

	if err := s.SaveModel(ctx, m); err != nil {
		t.Fatalf("SaveModel failed: %v", err)
	}

	got, err := s.GetModel(ctx, m.ID)
	if err != nil {
		t.Fatalf("GetModel failed: %v", err)
	}
	if got.Type != "yolo" {
		t.Errorf("type = %q, want %q", got.Type, "yolo")
	}
	if got.ModelPath != "/models/yolov8n.onnx" {
		t.Errorf("model_path = %q", got.ModelPath)
	}

	// UpdateModel
	m.Description = "Updated YOLO model"
	if err := s.UpdateModel(ctx, m); err != nil {
		t.Fatalf("UpdateModel failed: %v", err)
	}
	got2, _ := s.GetModel(ctx, m.ID)
	if got2.Description != "Updated YOLO model" {
		t.Errorf("description after update = %q", got2.Description)
	}

	// PatchModelEnabled
	if err := s.PatchModelEnabled(ctx, m.ID, false); err != nil {
		t.Fatalf("PatchModelEnabled failed: %v", err)
	}
	got3, _ := s.GetModel(ctx, m.ID)
	if got3.Enabled != false {
		t.Errorf("enabled after patch = %v, want false", got3.Enabled)
	}

	// ListModels
	list, err := s.ListModels(ctx)
	if err != nil {
		t.Fatalf("ListModels failed: %v", err)
	}
	if len(list) != 1 {
		t.Errorf("ListModels count = %d, want 1", len(list))
	}

	// DeleteModel
	if err := s.DeleteModel(ctx, m.ID); err != nil {
		t.Fatalf("DeleteModel failed: %v", err)
	}
	gotDeleted, _ := s.GetModel(ctx, m.ID)
	if gotDeleted != nil {
		t.Errorf("GetModel after delete returned %v, want nil", gotDeleted)
	}
}

// ============================================================================
//  Profile CRUD 测试
// ============================================================================

func TestProfile_CRUD(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	targetFPS := 30
	p := &model.ProfileRecord{
		Name:        "high_perf",
		Description: "High performance profile",
		ModelKey:    "yolov8n",
		TargetFPS:   &targetFPS,
		Version:     1,
	}

	if err := s.SaveProfile(ctx, p); err != nil {
		t.Fatalf("SaveProfile failed: %v", err)
	}

	got, err := s.GetProfile(ctx, p.Name)
	if err != nil {
		t.Fatalf("GetProfile failed: %v", err)
	}
	if got.ModelKey != "yolov8n" {
		t.Errorf("model_key = %q, want %q", got.ModelKey, "yolov8n")
	}
	if got.TargetFPS == nil || *got.TargetFPS != 30 {
		t.Errorf("target_fps = %v, want 30", got.TargetFPS)
	}

	// UpdateProfile
	p.Description = "Updated profile"
	if err := s.UpdateProfile(ctx, p); err != nil {
		t.Fatalf("UpdateProfile failed: %v", err)
	}
	got2, _ := s.GetProfile(ctx, p.Name)
	if got2.Description != "Updated profile" {
		t.Errorf("description after update = %q", got2.Description)
	}

	// ListProfiles
	list, err := s.ListProfiles(ctx)
	if err != nil {
		t.Fatalf("ListProfiles failed: %v", err)
	}
	if len(list) != 1 {
		t.Errorf("ListProfiles count = %d, want 1", len(list))
	}

	// DeleteProfile
	if err := s.DeleteProfile(ctx, p.Name); err != nil {
		t.Fatalf("DeleteProfile failed: %v", err)
	}
	gotDeleted, _ := s.GetProfile(ctx, p.Name)
	if gotDeleted != nil {
		t.Errorf("GetProfile after delete returned %v, want nil", gotDeleted)
	}
}

// ============================================================================
//  User CRUD 测试
// ============================================================================
