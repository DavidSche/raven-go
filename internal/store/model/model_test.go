package model

import (
	"encoding/json"
	"testing"
	"time"
)

func TestPointJSON(t *testing.T) {
	p := Point{X: 1.5, Y: 2.5}
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}

	var decoded Point
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	if decoded.X != p.X || decoded.Y != p.Y {
		t.Errorf("Point roundtrip = {%f, %f}; want {%f, %f}", decoded.X, decoded.Y, p.X, p.Y)
	}
}

func TestModelRecordDefaults(t *testing.T) {
	m := &ModelRecord{
		ID:            "test_model",
		Type:          "yolo26n",
		ModelPath:     "/models/test.onnx",
		NumThreads:    1,
		ConfThreshold: 0.45,
		IOUThreshold:  0.5,
		InputSize:     640,
		NumClasses:    80,
		Task:          "detect",
		Description:   "Test model",
		Enabled:       true,
	}

	if m.ID != "test_model" {
		t.Errorf("ID = %q; want %q", m.ID, "test_model")
	}
	if m.Task != "detect" {
		t.Errorf("Task = %q; want %q", m.Task, "detect")
	}
	if !m.Enabled {
		t.Error("Enabled should be true")
	}

	// New fields should default to false
	if m.Half {
		t.Error("Half should default to false")
	}
	if m.Int8 {
		t.Error("Int8 should default to false")
	}
	if m.Segmentation {
		t.Error("Segmentation should default to false")
	}
}

func TestModelRecordWithNewFields(t *testing.T) {
	m := &ModelRecord{
		ID:           "int8_model",
		Type:         "yolo26n",
		ModelPath:    "/models/int8.onnx",
		Int8:         true,
		Segmentation: false,
		Task:         "detect",
	}

	if !m.Int8 {
		t.Error("Int8 should be true")
	}
}

func TestPipelineDefJSON(t *testing.T) {
	def := &PipelineDef{
		Stages: []PipelineStageDef{
			{
				Name:    "detect",
				Enabled: true,
				Params: map[string]any{
					"conf_threshold": 0.5,
				},
				ModelKey: "default",
			},
			{
				Name:    "tracker",
				Enabled: true,
			},
		},
	}

	data, err := json.Marshal(def)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}

	var decoded PipelineDef
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}

	if len(decoded.Stages) != 2 {
		t.Fatalf("Stages length = %d; want 2", len(decoded.Stages))
	}
	if decoded.Stages[0].Name != "detect" {
		t.Errorf("Stage[0].Name = %q; want %q", decoded.Stages[0].Name, "detect")
	}
	if decoded.Stages[1].Name != "tracker" {
		t.Errorf("Stage[1].Name = %q; want %q", decoded.Stages[1].Name, "tracker")
	}
}

func TestRuleDefJSON(t *testing.T) {
	rule := &RuleDef{
		ID:      "rule_001",
		Name:    "Test Rule",
		Enabled: true,
		Scope:   "channel",
		Trigger: RuleTrigger{
			Event: "enter_region",
		},
		When: RuleCondition{
			All: []RuleCondition{
				{Fact: "class", Operator: "eq", Value: "person"},
			},
		},
		Then: []ActionRef{
			{Action: "alert", Params: map[string]any{"message": "Intrusion detected"}},
		},
	}

	data, err := json.Marshal(rule)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}

	var decoded RuleDef
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}

	if decoded.ID != rule.ID {
		t.Errorf("ID = %q; want %q", decoded.ID, rule.ID)
	}
	if len(decoded.Then) != 1 {
		t.Fatalf("Then length = %d; want 1", len(decoded.Then))
	}
	if decoded.Then[0].Action != "alert" {
		t.Errorf("Then[0].Action = %q; want %q", decoded.Then[0].Action, "alert")
	}
}

func TestChannelRecordROIJSON(t *testing.T) {
	roiData := []byte(`[{"id":"roi1","type":"polygon","points":[[0.1,0.2],[0.3,0.4]]}]`)
	rec := &ChannelRecord{
		ID:     "ch_001",
		Source: "rtsp://example.com/stream",
		Status: "running",
		Width:  640,
		Height: 480,
		ROI:    roiData,
	}

	data, err := json.Marshal(rec)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}

	var decoded ChannelRecord
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}

	if decoded.ID != rec.ID {
		t.Errorf("ID = %q; want %q", decoded.ID, rec.ID)
	}
	if decoded.Width != 640 {
		t.Errorf("Width = %d; want 640", decoded.Width)
	}
	if decoded.ROI == nil {
		t.Fatal("ROI should not be nil")
	}
}

func TestUserRecordPasswordHashOmitted(t *testing.T) {
	u := &UserRecord{
		ID:           "user_001",
		Username:     "testuser",
		PasswordHash: "should-not-appear-in-json",
		Role:         "operator",
		Status:       "active",
	}

	data, err := json.Marshal(u)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}

	var result map[string]any
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}

	// PasswordHash uses `json:"-"` so it should be excluded
	if _, exists := result["password_hash"]; exists {
		t.Error("PasswordHash should be omitted from JSON output")
	}
	if _, exists := result["PasswordHash"]; exists {
		t.Error("PasswordHash should be omitted from JSON output")
	}
}

func TestScenePackageRecordJSON(t *testing.T) {
	manifest := json.RawMessage(`{"version":"1.0","stages":[]}`)
	rec := &ScenePackageRecord{
		ID:            "pkg_001",
		PkgID:         "scene_parking",
		Name:          "智能停车场",
		Version:       "1.0.0",
		SchemaVersion: "v1",
		Description:   "Parking management scene",
		Category:      "parking",
		Manifest:      manifest,
		Status:        "imported",
		IsBuiltin:     true,
	}

	data, err := json.Marshal(rec)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}

	var decoded ScenePackageRecord
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}

	if decoded.PkgID != rec.PkgID {
		t.Errorf("PkgID = %q; want %q", decoded.PkgID, rec.PkgID)
	}
	if !decoded.IsBuiltin {
		t.Error("IsBuiltin should be true")
	}
}

func TestScenarioWithBindings(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	sc := &Scenario{
		ID:          "scenario_001",
		Name:        "Test Scenario",
		Description: "A test scenario",
		Status:      "active",
		ChannelBindings: []ChannelBinding{
			{
				ChannelID: "ch_001",
				Profile:   "person_detect",
				IsPrimary: true,
			},
		},
		SpatialAssets: []*SpatialAsset{},
		Tags:          []string{"test", "demo"},
		CreatedAt:     now,
		UpdatedAt:     now,
	}

	data, err := json.Marshal(sc)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}

	var decoded Scenario
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}

	if len(decoded.ChannelBindings) != 1 {
		t.Fatalf("ChannelBindings length = %d; want 1", len(decoded.ChannelBindings))
	}
	if decoded.ChannelBindings[0].ChannelID != "ch_001" {
		t.Errorf("ChannelBindings[0].ChannelID = %q; want %q", decoded.ChannelBindings[0].ChannelID, "ch_001")
	}
	if !decoded.ChannelBindings[0].IsPrimary {
		t.Error("ChannelBindings[0].IsPrimary should be true")
	}
	if len(decoded.Tags) != 2 {
		t.Fatalf("Tags length = %d; want 2", len(decoded.Tags))
	}
}

func TestAggregateAndHaving(t *testing.T) {
	aggr := &AggregateDef{
		Type:      "count",
		WindowSec: 30,
	}
	having := &HavingCondition{
		Operator: ">=",
		Value:    10,
	}

	if aggr.Type != "count" {
		t.Errorf("AggregateDef.Type = %q; want %q", aggr.Type, "count")
	}
	if having.Value != 10 {
		t.Errorf("HavingCondition.Value = %f; want 10", having.Value)
	}
}

func TestIntegrationWithSubscriptions(t *testing.T) {
	integ := &Integration{
		ID:          "integ_001",
		Name:        "Webhook Alert",
		Type:        "webhook",
		Status:      "active",
		Description: "Sends alerts via webhook",
		Config: map[string]any{
			"url": "https://example.com/webhook",
		},
		Subscriptions: []EventSubscription{
			{
				ScenarioID: "scenario_001",
				EventTypes: []string{"intrusion", "loitering"},
			},
		},
	}

	data, err := json.Marshal(integ)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}

	var decoded Integration
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}

	if decoded.Type != "webhook" {
		t.Errorf("Type = %q; want %q", decoded.Type, "webhook")
	}
	if len(decoded.Subscriptions) != 1 {
		t.Fatalf("Subscriptions length = %d; want 1", len(decoded.Subscriptions))
	}
	if decoded.Subscriptions[0].ScenarioID != "scenario_001" {
		t.Errorf("Subscription ScenarioID = %q; want %q", decoded.Subscriptions[0].ScenarioID, "scenario_001")
	}
}
