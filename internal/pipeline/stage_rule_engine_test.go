package pipeline

import (
	"image"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/events"
	"github.com/DavidSche/raven-go/pkg/types"
)

// mockRuleEvaluator implements core.RuleEvaluator for testing.
type mockRuleEvaluator struct {
	processFn      func(detections []*types.Detection, frameWidth, frameHeight int, ctx *core.RuleContext) ([]*types.Detection, []*core.RuleEvent)
	hasROIRules    bool
	hasGlobalRules bool
}

func (m *mockRuleEvaluator) Process(detections []*types.Detection, frameWidth, frameHeight int, ctx *core.RuleContext) ([]*types.Detection, []*core.RuleEvent) {
	if m.processFn != nil {
		return m.processFn(detections, frameWidth, frameHeight, ctx)
	}
	return detections, nil
}

func (m *mockRuleEvaluator) HasROIRules() bool                                  { return m.hasROIRules }
func (m *mockRuleEvaluator) HasGlobalRules() bool                               { return m.hasGlobalRules }
func (m *mockRuleEvaluator) AttachGroup(_ string, _ []core.Rule, _ []core.Rule) {}
func (m *mockRuleEvaluator) DetachGroup(_ string)                               {}
func (m *mockRuleEvaluator) AddGlobalRule(_ core.Rule)                          {}

func TestRuleEngineStageV2_Name(t *testing.T) {
	s := NewRuleEngineStageV2(&mockRuleEvaluator{}, nil)
	if s.Name() != core.StageRuleEngine {
		t.Errorf("Name() = %s, want %s", s.Name(), core.StageRuleEngine)
	}
}

func TestRuleEngineStageV2_ShouldProcess(t *testing.T) {
	eng := &mockRuleEvaluator{
		hasROIRules:    true,
		hasGlobalRules: false,
	}

	// Nil engine → false
	s := NewRuleEngineStageV2(nil, nil)
	ctx := core.NewPipelineContext()
	if s.ShouldProcess(ctx) {
		t.Error("ShouldProcess should be false with nil engine")
	}

	// Engine present but no detections → false
	s2 := NewRuleEngineStageV2(eng, nil)
	ctx2 := core.NewPipelineContext()
	ctx2.Detections = []*types.Detection{
		{TrackID: 0}, // no track ID
	}
	if s2.ShouldProcess(ctx2) {
		t.Error("ShouldProcess should be false with no detections with TrackID > 0")
	}

	// With detections with TrackID → true
	ctx2.Detections = []*types.Detection{
		{TrackID: 1},
	}
	if !s2.ShouldProcess(ctx2) {
		t.Error("ShouldProcess should be true with detections with TrackID")
	}

	// Only global rules → also works
	eng2 := &mockRuleEvaluator{
		hasROIRules:    false,
		hasGlobalRules: true,
	}
	s3 := NewRuleEngineStageV2(eng2, nil)
	ctx3 := core.NewPipelineContext()
	ctx3.Detections = []*types.Detection{
		{TrackID: 1},
	}
	if !s3.ShouldProcess(ctx3) {
		t.Error("ShouldProcess should be true with global rules")
	}

	// No rules at all → false
	eng3 := &mockRuleEvaluator{
		hasROIRules:    false,
		hasGlobalRules: false,
	}
	s4 := NewRuleEngineStageV2(eng3, nil)
	ctx4 := core.NewPipelineContext()
	ctx4.Detections = []*types.Detection{
		{TrackID: 1},
	}
	if s4.ShouldProcess(ctx4) {
		t.Error("ShouldProcess should be false with no rules")
	}
}

func TestRuleEngineStageV2_Process_NilEngine(t *testing.T) {
	s := NewRuleEngineStageV2(nil, nil)
	ctx := core.NewPipelineContext()
	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process should not error with nil engine: %v", err)
	}
}

func TestRuleEngineStageV2_Process_FiltersDetections(t *testing.T) {
	eng := &mockRuleEvaluator{
		processFn: func(dets []*types.Detection, _, _ int, _ *core.RuleContext) ([]*types.Detection, []*core.RuleEvent) {
			// Filter out one detection
			return dets[:1], nil
		},
		hasROIRules: true,
	}
	s := NewRuleEngineStageV2(eng, nil)

	ctx := core.NewPipelineContext()
	ctx.ChannelID = "ch1"
	ctx.FrameID = 1
	ctx.Detections = []*types.Detection{
		{ClassID: 0, Score: 0.9, TrackID: 1, Box: image.Rect(0, 0, 50, 50)},
		{ClassID: 1, Score: 0.8, TrackID: 2, Box: image.Rect(60, 60, 100, 100)},
	}

	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	if len(ctx.Detections) != 1 {
		t.Fatalf("got %d detections, want 1 (filtered)", len(ctx.Detections))
	}
}

func TestRuleEngineStageV2_Process_AddsEvents(t *testing.T) {
	eng := &mockRuleEvaluator{
		processFn: func(dets []*types.Detection, _, _ int, _ *core.RuleContext) ([]*types.Detection, []*core.RuleEvent) {
			return dets, []*core.RuleEvent{
				{
					EventType:  "intrusion",
					TrackID:    1,
					ScenarioID: "scenario_1",
					Detection:  dets[0],
					Attributes: map[string]any{"key": "value"},
				},
			}
		},
		hasROIRules: true,
	}
	ruleTypes := map[string]config.RuleTypeConfig{
		"intrusion": {
			Event:    "alarm",
			Priority: "high",
		},
	}
	s := NewRuleEngineStageV2(eng, ruleTypes)

	ctx := core.NewPipelineContext()
	ctx.ChannelID = "ch1"
	ctx.FrameID = 1
	ctx.Timestamp = time.Now()
	ctx.StreamPTS = time.Duration(33) * time.Millisecond
	ctx.Detections = []*types.Detection{
		{ClassID: 0, Score: 0.9, TrackID: 1, Box: image.Rect(0, 0, 50, 50)},
	}

	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	// Events should be added to context
	if len(ctx.Events) != 1 {
		t.Fatalf("got %d events, want 1", len(ctx.Events))
	}
	evt := ctx.Events[0]
	if evt.Type != events.EventType("alarm") {
		t.Errorf("event type = %s, want alarm", evt.Type)
	}
	if evt.ChannelID != "ch1" {
		t.Errorf("event channelID = %s, want ch1", evt.ChannelID)
	}
	if evt.TrackID != 1 {
		t.Errorf("event TrackID = %d, want 1", evt.TrackID)
	}
	if evt.ScenarioID != "scenario_1" {
		t.Errorf("event ScenarioID = %s, want scenario_1", evt.ScenarioID)
	}
}

func TestRuleEngineStageV2_Process_NoScenarioIDs(t *testing.T) {
	eng := &mockRuleEvaluator{
		processFn: func(dets []*types.Detection, _, _ int, _ *core.RuleContext) ([]*types.Detection, []*core.RuleEvent) {
			return dets, []*core.RuleEvent{
				{EventType: "intrusion", TrackID: 1, ScenarioID: ""}, // empty scenario ID
			}
		},
		hasROIRules: true,
	}
	s := NewRuleEngineStageV2(eng, nil)

	ctx := core.NewPipelineContext()
	ctx.ChannelID = "ch1"
	ctx.Detections = []*types.Detection{
		{ClassID: 0, Score: 0.9, TrackID: 1, Box: image.Rect(0, 0, 50, 50)},
		{ClassID: 1, Score: 0.8, TrackID: 2, Box: image.Rect(60, 60, 100, 100)},
	}

	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	// No scenario IDs added to detections
	for _, det := range ctx.Detections {
		if len(det.ScenarioIDs) > 0 {
			t.Errorf("det TrackID=%d has ScenarioIDs=%v, expected empty", det.TrackID, det.ScenarioIDs)
		}
	}
}

func TestRuleEngineStageV2_Process_SetsScenarioIDs(t *testing.T) {
	eng := &mockRuleEvaluator{
		processFn: func(dets []*types.Detection, _, _ int, _ *core.RuleContext) ([]*types.Detection, []*core.RuleEvent) {
			return dets, []*core.RuleEvent{
				{EventType: "intrusion", TrackID: 1, ScenarioID: "scenario_1"},
			}
		},
		hasROIRules: true,
	}
	s := NewRuleEngineStageV2(eng, nil)

	ctx := core.NewPipelineContext()
	ctx.ChannelID = "ch1"
	ctx.Detections = []*types.Detection{
		{ClassID: 0, Score: 0.9, TrackID: 1, Box: image.Rect(0, 0, 50, 50)},
	}

	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	if len(ctx.Detections[0].ScenarioIDs) != 1 {
		t.Fatalf("got %d ScenarioIDs, want 1", len(ctx.Detections[0].ScenarioIDs))
	}
	if ctx.Detections[0].ScenarioIDs[0] != "scenario_1" {
		t.Errorf("ScenarioID = %s, want scenario_1", ctx.Detections[0].ScenarioIDs[0])
	}
}

func TestRuleEngineStageV2_GetRuleEngine(t *testing.T) {
	eng := &mockRuleEvaluator{}
	s := NewRuleEngineStageV2(eng, nil)

	// M4: GetRuleEngine 现在直接返回 core.RuleEvaluator 接口，不再进行类型断言。
	got := s.GetRuleEngine()
	if got == nil {
		t.Error("GetRuleEngine should not return nil for a valid engine")
	}
	if got != eng {
		t.Error("GetRuleEngine should return the same RuleEvaluator instance")
	}

	// Nil engine should return nil
	s2 := NewRuleEngineStageV2(nil, nil)
	got2 := s2.GetRuleEngine()
	if got2 != nil {
		t.Error("GetRuleEngine should return nil for nil engine")
	}
}
