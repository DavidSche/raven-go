package dsl

import (
	"image"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/pkg/types"
)

type mockROIRegion struct {
	id      string
	name    string
	enabled bool
}

func (m *mockROIRegion) GetID() string    { return m.id }
func (m *mockROIRegion) GetName() string  { return m.name }
func (m *mockROIRegion) GetEnabled() bool { return m.enabled }

type mockROIManager struct {
	regions []ROIRegion
	lines   []ROILine
	inside  map[string]bool
}

func (m *mockROIManager) GetAllRegionsAsROIRegion() []ROIRegion { return m.regions }
func (m *mockROIManager) GetAllLinesAsROILine() []ROILine       { return m.lines }
func (m *mockROIManager) IsPointInROI(normX, normY float64, roiID string) bool {
	return m.inside[roiID]
}
func (m *mockROIManager) GetRegionName(roiID string) string {
	for _, r := range m.regions {
		if r.GetID() == roiID {
			return r.GetName()
		}
	}
	return roiID
}

func newMockROIManager() *mockROIManager {
	return &mockROIManager{
		regions: []ROIRegion{
			&mockROIRegion{id: "zoneA", name: "Zone A", enabled: true},
		},
		lines:  []ROILine{},
		inside: map[string]bool{"zoneA": true},
	}
}

func makeDetection(trackID, classID int, className string, score float32, minX, minY, maxX, maxY int) *types.Detection {
	return &types.Detection{
		TrackID:   trackID,
		ClassID:   classID,
		ClassName: className,
		Score:     score,
		Box:       image.Rect(minX, minY, maxX, maxY),
	}
}

func TestParseCondition_LeafFact(t *testing.T) {
	cond := Condition{Fact: "class", Operator: "==", Value: "person"}
	eval, err := ParseCondition(cond)
	if err != nil {
		t.Fatalf("ParseCondition failed: %v", err)
	}
	fc, ok := eval.(*FactCondition)
	if !ok {
		t.Fatal("expected FactCondition")
	}
	if fc.Fact != "class" || fc.Operator != "==" || fc.Value != "person" {
		t.Fatalf("unexpected fact condition: %+v", fc)
	}
}

func TestParseCondition_All(t *testing.T) {
	cond := Condition{
		All: []Condition{
			{Fact: "class", Operator: "==", Value: "person"},
			{Fact: "confidence", Operator: ">", Value: 0.5},
		},
	}
	eval, err := ParseCondition(cond)
	if err != nil {
		t.Fatalf("ParseCondition failed: %v", err)
	}
	ac, ok := eval.(*AllCondition)
	if !ok {
		t.Fatal("expected AllCondition")
	}
	if len(ac.Children) != 2 {
		t.Fatalf("expected 2 children, got %d", len(ac.Children))
	}
}

func TestParseCondition_Any(t *testing.T) {
	cond := Condition{
		Any: []Condition{
			{Fact: "class", Operator: "==", Value: "person"},
			{Fact: "class", Operator: "==", Value: "car"},
		},
	}
	eval, err := ParseCondition(cond)
	if err != nil {
		t.Fatalf("ParseCondition failed: %v", err)
	}
	ac, ok := eval.(*AnyCondition)
	if !ok {
		t.Fatal("expected AnyCondition")
	}
	if len(ac.Children) != 2 {
		t.Fatalf("expected 2 children, got %d", len(ac.Children))
	}
}

func TestParseCondition_Empty(t *testing.T) {
	cond := Condition{}
	_, err := ParseCondition(cond)
	if err == nil {
		t.Fatal("expected error for empty condition")
	}
}

func TestFactCondition_CompareString(t *testing.T) {
	fc := &FactCondition{Fact: "class", Operator: "==", Value: "person"}
	state := &DSLObjectState{ClassName: "person"}
	state.ensureMapInitialized()
	ctx := &EvalContext{RegionCounts: make(map[string]int)}
	if !fc.Eval(state, ctx) {
		t.Error("expected true for class==person")
	}

	fc.Value = "car"
	if fc.Eval(state, ctx) {
		t.Error("expected false for class==car when actual is person")
	}
}

func TestFactCondition_CompareFloat(t *testing.T) {
	fc := &FactCondition{Fact: "confidence", Operator: ">", Value: 0.5}
	state := &DSLObjectState{Score: 0.8}
	state.ensureMapInitialized()
	ctx := &EvalContext{RegionCounts: make(map[string]int)}
	if !fc.Eval(state, ctx) {
		t.Error("expected true for confidence>0.5 when score=0.8")
	}

	state.Score = 0.3
	if fc.Eval(state, ctx) {
		t.Error("expected false for confidence>0.5 when score=0.3")
	}
}

func TestFactCondition_InRegion(t *testing.T) {
	fc := &FactCondition{Fact: "in_region", Operator: "==", Value: "zoneA"}
	state := &DSLObjectState{IsInside: map[string]bool{"zoneA": true}}
	ctx := &EvalContext{RegionCounts: make(map[string]int)}
	if !fc.Eval(state, ctx) {
		t.Error("expected true for in_region zoneA")
	}

	state.mu.Lock()
	state.IsInside["zoneA"] = false
	state.mu.Unlock()
	if fc.Eval(state, ctx) {
		t.Error("expected false for in_region zoneA when not inside")
	}
}

func TestFactCondition_EnterRegion(t *testing.T) {
	fc := &FactCondition{Fact: "enter_region", Operator: "==", Value: "zoneA"}
	state := &DSLObjectState{
		IsInside:  map[string]bool{"zoneA": true},
		WasInside: map[string]bool{"zoneA": false},
	}
	ctx := &EvalContext{RegionCounts: make(map[string]int)}
	if !fc.Eval(state, ctx) {
		t.Error("expected true for enter_region zoneA")
	}

	state.mu.Lock()
	state.WasInside["zoneA"] = true
	state.mu.Unlock()
	if fc.Eval(state, ctx) {
		t.Error("expected false for enter_region zoneA when already inside")
	}
}

func TestFactCondition_EnterRegion_WithMultipleROIRefs(t *testing.T) {
	fc := &FactCondition{Fact: "enter_region", Operator: "==", Value: []any{"zoneA", "zoneB"}}
	state := &DSLObjectState{
		IsInside:  map[string]bool{"zoneA": false, "zoneB": true},
		WasInside: map[string]bool{"zoneA": false, "zoneB": false},
	}
	ctx := &EvalContext{RegionCounts: make(map[string]int)}
	if !fc.Eval(state, ctx) {
		t.Error("expected true when any ROI enters")
	}
}

func TestFactCondition_DwellTime(t *testing.T) {
	fc := &FactCondition{Fact: "dwell_time", Operator: ">", Value: 2.0}
	state := &DSLObjectState{
		IsInside:  map[string]bool{"zoneA": true},
		DwellTime: map[string]time.Duration{"zoneA": 3 * time.Second},
	}
	ctx := &EvalContext{RegionCounts: make(map[string]int)}
	if !fc.Eval(state, ctx) {
		t.Error("expected true for dwell_time>2 when 3s")
	}

	state.mu.Lock()
	state.DwellTime["zoneA"] = 1 * time.Second
	state.mu.Unlock()
	if fc.Eval(state, ctx) {
		t.Error("expected false for dwell_time>2 when 1s")
	}
}

func TestFactCondition_CrossLineDir(t *testing.T) {
	fc := &FactCondition{Fact: "cross_line_dir", Operator: "==", Value: "line1:forward"}
	state := &DSLObjectState{
		CrossedLineDirs: map[string]string{"line1": "forward"},
	}
	ctx := &EvalContext{RegionCounts: make(map[string]int)}
	if !fc.Eval(state, ctx) {
		t.Error("expected true for cross_line_dir line1:forward")
	}

	fc.Value = "line1:backward"
	if fc.Eval(state, ctx) {
		t.Error("expected false for cross_line_dir line1:backward when actual is forward")
	}
}

func TestAllCondition_ShortCircuit(t *testing.T) {
	all := &AllCondition{
		Children: []ConditionEvaluator{
			&FactCondition{Fact: "class", Operator: "==", Value: "person"},
			&FactCondition{Fact: "confidence", Operator: ">", Value: 0.5},
		},
	}
	state := &DSLObjectState{ClassName: "person", Score: 0.8}
	state.ensureMapInitialized()
	ctx := &EvalContext{RegionCounts: make(map[string]int)}
	if !all.Eval(state, ctx) {
		t.Error("expected true when all conditions match")
	}

	state.Score = 0.3
	if all.Eval(state, ctx) {
		t.Error("expected false when one condition fails")
	}
}

func TestAnyCondition(t *testing.T) {
	any := &AnyCondition{
		Children: []ConditionEvaluator{
			&FactCondition{Fact: "class", Operator: "==", Value: "person"},
			&FactCondition{Fact: "class", Operator: "==", Value: "car"},
		},
	}
	state := &DSLObjectState{ClassName: "person"}
	state.ensureMapInitialized()
	ctx := &EvalContext{RegionCounts: make(map[string]int)}
	if !any.Eval(state, ctx) {
		t.Error("expected true when one condition matches")
	}

	state.ClassName = "truck"
	if any.Eval(state, ctx) {
		t.Error("expected false when no condition matches")
	}
}

func TestAggregateExecutor_WindowZero(t *testing.T) {
	agg := NewAggregateExecutor(&Aggregate{Type: "count", WindowSec: 0})
	result := agg.Process(5, time.Now())
	if result.Count != 5 {
		t.Fatalf("expected count=5 for window_sec=0, got %d", result.Count)
	}
}

func TestAggregateExecutor_WithWindow(t *testing.T) {
	agg := NewAggregateExecutor(&Aggregate{Type: "count", WindowSec: 10})
	now := time.Now()
	result := agg.Process(3, now)
	if result.Count != 3 {
		t.Fatalf("expected count=3, got %d", result.Count)
	}
}

func TestDSLRule_ClassMatch(t *testing.T) {
	roiMgr := newMockROIManager()
	def := &DSLRuleDef{
		ID:      "test_rule",
		Enabled: true,
		When: Condition{
			All: []Condition{
				{Fact: "class", Operator: "==", Value: "person"},
			},
		},
		Then: []Action{
			{Action: "alert", Params: map[string]any{"event_type": "intrusion"}},
		},
	}

	rule, err := NewDSLRule(def, roiMgr)
	if err != nil {
		t.Fatalf("NewDSLRule failed: %v", err)
	}

	ctx := &RuleContext{Timestamp: time.Now(), ChannelID: "ch1"}
	dets := []*types.Detection{
		makeDetection(1, 0, "person", 0.9, 100, 100, 200, 200),
		makeDetection(2, 1, "car", 0.8, 300, 300, 400, 400),
	}

	events := rule.Evaluate(dets, 640, 480, ctx)
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	if events[0].EventType != "intrusion" {
		t.Fatalf("expected event_type=intrusion, got %s", events[0].EventType)
	}
}

func TestDSLRule_Disabled(t *testing.T) {
	roiMgr := newMockROIManager()
	def := &DSLRuleDef{
		ID:      "test_rule",
		Enabled: false,
		When:    Condition{Fact: "class", Operator: "==", Value: "person"},
		Then:    []Action{{Action: "alert", Params: map[string]any{"event_type": "test"}}},
	}

	rule, err := NewDSLRule(def, roiMgr)
	if err != nil {
		t.Fatalf("NewDSLRule failed: %v", err)
	}

	ctx := &RuleContext{Timestamp: time.Now()}
	dets := []*types.Detection{makeDetection(1, 0, "person", 0.9, 100, 100, 200, 200)}

	events := rule.Evaluate(dets, 640, 480, ctx)
	if len(events) != 0 {
		t.Fatalf("expected 0 events for disabled rule, got %d", len(events))
	}
}

func TestDSLRule_ClassMatch_DetectionPrefix(t *testing.T) {
	roiMgr := newMockROIManager()
	def := &DSLRuleDef{
		ID:      "test_rule",
		Enabled: true,
		When: Condition{
			All: []Condition{
				{Fact: "detection.class", Operator: "eq", Value: "person"},
			},
		},
		Then: []Action{
			{Action: "alert", Params: map[string]any{"event_type": "intrusion"}},
		},
	}

	rule, err := NewDSLRule(def, roiMgr)
	if err != nil {
		t.Fatalf("NewDSLRule failed: %v", err)
	}

	ctx := &RuleContext{Timestamp: time.Now(), ChannelID: "ch1"}
	dets := []*types.Detection{
		makeDetection(1, 0, "person", 0.9, 100, 100, 200, 200),
		makeDetection(2, 1, "car", 0.8, 300, 300, 400, 400),
	}

	events := rule.Evaluate(dets, 640, 480, ctx)
	if len(events) != 1 {
		t.Fatalf("expected 1 event with detection.class prefix, got %d", len(events))
	}
	if events[0].EventType != "intrusion" {
		t.Fatalf("expected event_type=intrusion, got %s", events[0].EventType)
	}
}

func TestDSLRule_WithAggregate(t *testing.T) {
	roiMgr := newMockROIManager()
	def := &DSLRuleDef{
		ID:      "count_rule",
		Enabled: true,
		When: Condition{
			All: []Condition{
				{Fact: "class", Operator: "==", Value: "person"},
			},
		},
		Aggregate: &Aggregate{Type: "count", WindowSec: 0},
		Having:    &HavingCondition{Operator: ">", Value: 0},
		Then: []Action{
			{Action: "count", Params: map[string]any{"key": "person_count"}},
		},
	}

	rule, err := NewDSLRule(def, roiMgr)
	if err != nil {
		t.Fatalf("NewDSLRule failed: %v", err)
	}

	ctx := &RuleContext{Timestamp: time.Now()}
	dets := []*types.Detection{
		makeDetection(1, 0, "person", 0.9, 100, 100, 200, 200),
		makeDetection(2, 0, "person", 0.8, 300, 300, 400, 400),
	}

	events := rule.Evaluate(dets, 640, 480, ctx)
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	if events[0].EventType != "count" {
		t.Fatalf("expected event_type=count, got %s", events[0].EventType)
	}
	if count, ok := events[0].Attributes["count"].(int); !ok || count != 2 {
		t.Fatalf("expected count=2, got %v", events[0].Attributes["count"])
	}
}

func TestDSLRule_FilterAction(t *testing.T) {
	roiMgr := newMockROIManager()
	def := &DSLRuleDef{
		ID:      "filter_rule",
		Enabled: true,
		When:    Condition{Fact: "class", Operator: "==", Value: "car"},
		Then:    []Action{{Action: "filter"}},
	}

	rule, err := NewDSLRule(def, roiMgr)
	if err != nil {
		t.Fatalf("NewDSLRule failed: %v", err)
	}

	ctx := &RuleContext{Timestamp: time.Now()}
	dets := []*types.Detection{makeDetection(1, 1, "car", 0.9, 100, 100, 200, 200)}

	events := rule.Evaluate(dets, 640, 480, ctx)
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	if events[0].EventType != "filter" {
		t.Fatalf("expected event_type=filter, got %s", events[0].EventType)
	}
}

func TestDSLRule_Cleanup(t *testing.T) {
	roiMgr := newMockROIManager()
	def := &DSLRuleDef{
		ID:      "test_rule",
		Enabled: true,
		When:    Condition{Fact: "class", Operator: "==", Value: "person"},
		Then:    []Action{{Action: "alert", Params: map[string]any{"event_type": "test"}}},
	}

	rule, err := NewDSLRule(def, roiMgr)
	if err != nil {
		t.Fatalf("NewDSLRule failed: %v", err)
	}

	ctx := &RuleContext{Timestamp: time.Now()}
	dets := []*types.Detection{makeDetection(1, 0, "person", 0.9, 100, 100, 200, 200)}
	rule.Evaluate(dets, 640, 480, ctx)

	rule.mu.RLock()
	stateCount := len(rule.states)
	rule.mu.RUnlock()
	if stateCount != 1 {
		t.Fatalf("expected 1 state, got %d", stateCount)
	}

	rule.Cleanup(time.Now().Add(5 * time.Second))
	rule.mu.RLock()
	stateCount = len(rule.states)
	rule.mu.RUnlock()
	if stateCount != 0 {
		t.Fatalf("expected 0 states after cleanup, got %d", stateCount)
	}
}

func TestAlertAction_Cooldown(t *testing.T) {
	action := &AlertAction{EventType: "intrusion", Cooldown: 5.0}
	state := &DSLObjectState{}
	state.ensureMapInitialized()
	ctx := &RuleContext{Timestamp: time.Now()}
	evalCtx := &EvalContext{
		Timestamp:    time.Now(),
		RegionCounts: make(map[string]int),
	}

	evt1 := action.Execute(state, nil, ctx, evalCtx)
	if evt1 == nil {
		t.Fatal("expected first event")
	}

	evt2 := action.Execute(state, nil, ctx, evalCtx)
	if evt2 != nil {
		t.Fatal("expected nil during cooldown")
	}

	evalCtx.Timestamp = evalCtx.Timestamp.Add(6 * time.Second)
	evt3 := action.Execute(state, nil, ctx, evalCtx)
	if evt3 == nil {
		t.Fatal("expected event after cooldown")
	}
}

func TestCountAction_WithRegionCounts(t *testing.T) {
	action := &CountAction{Key: "zoneA_count", RegionID: "zoneA"}
	state := &DSLObjectState{}
	state.ensureMapInitialized()
	ctx := &RuleContext{Timestamp: time.Now()}
	evalCtx := &EvalContext{
		Timestamp:    time.Now(),
		RegionCounts: map[string]int{"zoneA": 3},
	}

	// With a detection that has a valid TrackID, count should increment
	det := &types.Detection{TrackID: 1}
	evt := action.Execute(state, det, ctx, evalCtx)
	if evt == nil {
		t.Fatal("expected event")
	}
	if count, ok := evt.Attributes["count"].(int); !ok || count != 1 {
		t.Fatalf("expected count=1 for first track, got %v", evt.Attributes["count"])
	}

	// Same TrackID should not increment count again
	evt2 := action.Execute(state, det, ctx, evalCtx)
	if evt2 == nil {
		t.Fatal("expected event")
	}
	if count, ok := evt2.Attributes["count"].(int); !ok || count != 1 {
		t.Fatalf("expected count=1 for same track, got %v", evt2.Attributes["count"])
	}

	// Different TrackID should increment count
	det2 := &types.Detection{TrackID: 2}
	evt3 := action.Execute(state, det2, ctx, evalCtx)
	if evt3 == nil {
		t.Fatal("expected event")
	}
	if count, ok := evt3.Attributes["count"].(int); !ok || count != 2 {
		t.Fatalf("expected count=2 for new track, got %v", evt3.Attributes["count"])
	}
}

func TestCountAction_DirectionCounts(t *testing.T) {
	action := &CountAction{Key: "cross_count", RegionID: "line1"}
	ctx := &RuleContext{Timestamp: time.Now()}
	evalCtx := &EvalContext{
		Timestamp: time.Now(),
	}

	// Track 1 crosses forward (IN)
	state1 := &DSLObjectState{}
	state1.ensureMapInitialized()
	state1.CrossedLineDirs = map[string]string{"line1": "forward"}
	det1 := &types.Detection{TrackID: 1}
	evt1 := action.Execute(state1, det1, ctx, evalCtx)
	if evt1 == nil {
		t.Fatal("expected event")
	}
	if count, ok := evt1.Attributes["count"].(int); !ok || count != 1 {
		t.Fatalf("expected count=1, got %v", evt1.Attributes["count"])
	}
	if dir, ok := evt1.Attributes["direction"].(string); !ok || dir != "forward" {
		t.Fatalf("expected direction=forward, got %v", evt1.Attributes["direction"])
	}
	if inCount, ok := evt1.Attributes["in_count"].(int); !ok || inCount != 1 {
		t.Fatalf("expected in_count=1, got %v", evt1.Attributes["in_count"])
	}

	// Track 2 crosses backward (OUT)
	state2 := &DSLObjectState{}
	state2.ensureMapInitialized()
	state2.CrossedLineDirs = map[string]string{"line1": "backward"}
	det2 := &types.Detection{TrackID: 2}
	evt2 := action.Execute(state2, det2, ctx, evalCtx)
	if evt2 == nil {
		t.Fatal("expected event")
	}
	if count, ok := evt2.Attributes["count"].(int); !ok || count != 2 {
		t.Fatalf("expected count=2, got %v", evt2.Attributes["count"])
	}
	if dir, ok := evt2.Attributes["direction"].(string); !ok || dir != "backward" {
		t.Fatalf("expected direction=backward, got %v", evt2.Attributes["direction"])
	}
	if outCount, ok := evt2.Attributes["out_count"].(int); !ok || outCount != 1 {
		t.Fatalf("expected out_count=1, got %v", evt2.Attributes["out_count"])
	}
	if inCount, ok := evt2.Attributes["in_count"].(int); !ok || inCount != 1 {
		t.Fatalf("expected in_count=1 (unchanged), got %v", evt2.Attributes["in_count"])
	}

	// Track 3 crosses forward (IN) again
	state3 := &DSLObjectState{}
	state3.ensureMapInitialized()
	state3.CrossedLineDirs = map[string]string{"line1": "forward"}
	det3 := &types.Detection{TrackID: 3}
	evt3 := action.Execute(state3, det3, ctx, evalCtx)
	if evt3 == nil {
		t.Fatal("expected event")
	}
	if count, ok := evt3.Attributes["count"].(int); !ok || count != 3 {
		t.Fatalf("expected count=3, got %v", evt3.Attributes["count"])
	}
	if inCount, ok := evt3.Attributes["in_count"].(int); !ok || inCount != 2 {
		t.Fatalf("expected in_count=2, got %v", evt3.Attributes["in_count"])
	}
	if outCount, ok := evt3.Attributes["out_count"].(int); !ok || outCount != 1 {
		t.Fatalf("expected out_count=1 (unchanged), got %v", evt3.Attributes["out_count"])
	}
}

func TestParseActionExecutor_Unknown(t *testing.T) {
	_, err := ParseActionExecutor(Action{Action: "unknown"})
	if err == nil {
		t.Fatal("expected error for unknown action")
	}
}

func TestTagAction(t *testing.T) {
	action := &TagAction{Key: "risk", Value: "high"}
	state := &DSLObjectState{}
	state.ensureMapInitialized()
	ctx := &RuleContext{Timestamp: time.Now()}
	evalCtx := &EvalContext{
		Timestamp:    time.Now(),
		RegionCounts: make(map[string]int),
	}

	evt := action.Execute(state, nil, ctx, evalCtx)
	if evt != nil {
		t.Fatal("expected nil for tag action")
	}
	if state.CopyAttributes()["risk"] != "high" {
		t.Fatalf("expected risk=high, got %v", state.CopyAttributes()["risk"])
	}
}

func TestDSLRule_EnterRegion(t *testing.T) {
	roiMgr := newMockROIManager()
	def := &DSLRuleDef{
		ID:      "enter_rule",
		Enabled: true,
		When: Condition{
			All: []Condition{
				{Fact: "enter_region", Operator: "==", Value: "zoneA"},
			},
		},
		Then: []Action{
			{Action: "alert", Params: map[string]any{"event_type": "enter"}},
		},
	}

	rule, err := NewDSLRule(def, roiMgr)
	if err != nil {
		t.Fatalf("NewDSLRule failed: %v", err)
	}

	ctx := &RuleContext{Timestamp: time.Now(), ChannelID: "ch1"}
	det := makeDetection(1, 0, "person", 0.9, 100, 100, 200, 200)

	events := rule.Evaluate([]*types.Detection{det}, 640, 480, ctx)
	if len(events) != 1 {
		t.Fatalf("expected 1 event on first entry, got %d", len(events))
	}

	events = rule.Evaluate([]*types.Detection{det}, 640, 480, ctx)
	if len(events) != 0 {
		t.Fatalf("expected 0 event on second frame (already inside), got %d", len(events))
	}
}

func TestDSLRule_TriggerWithMultipleROIRefs(t *testing.T) {
	roiMgr := &mockROIManager{
		regions: []ROIRegion{
			&mockROIRegion{id: "zoneA", name: "Zone A", enabled: true},
			&mockROIRegion{id: "zoneB", name: "Zone B", enabled: true},
		},
		lines: []ROILine{},
		inside: map[string]bool{
			"zoneA": false,
			"zoneB": true,
		},
	}
	def := &DSLRuleDef{
		ID:      "enter_multi_rule",
		Enabled: true,
		Trigger: Trigger{
			Event:   "enter_region",
			RoiRefs: []string{"zoneA", "zoneB"},
		},
		Then: []Action{
			{Action: "alert", Params: map[string]any{"event_type": "enter_multi"}},
		},
	}

	rule, err := NewDSLRule(def, roiMgr)
	if err != nil {
		t.Fatalf("NewDSLRule failed: %v", err)
	}

	ctx := &RuleContext{Timestamp: time.Now(), ChannelID: "ch1"}
	det := makeDetection(1, 0, "person", 0.9, 100, 100, 200, 200)

	events := rule.Evaluate([]*types.Detection{det}, 640, 480, ctx)
	if len(events) != 1 {
		t.Fatalf("expected 1 event for multi-ROI trigger, got %d", len(events))
	}
	if events[0].EventType != "enter_multi" {
		t.Fatalf("expected enter_multi event, got %s", events[0].EventType)
	}
}

func TestDSLRule_DwellTime(t *testing.T) {
	roiMgr := newMockROIManager()
	def := &DSLRuleDef{
		ID:            "loiter_rule",
		Enabled:       true,
		DwellTimeMode: "continuous",
		When: Condition{
			All: []Condition{
				{Fact: "in_region", Operator: "==", Value: "zoneA"},
				{Fact: "dwell_time", Operator: ">", Value: 2.0},
			},
		},
		Then: []Action{
			{Action: "alert", Params: map[string]any{"event_type": "loitering"}},
		},
	}

	rule, err := NewDSLRule(def, roiMgr)
	if err != nil {
		t.Fatalf("NewDSLRule failed: %v", err)
	}

	det := makeDetection(1, 0, "person", 0.9, 100, 100, 200, 200)
	baseTime := time.Now()

	ctx1 := &RuleContext{Timestamp: baseTime, ChannelID: "ch1"}
	events := rule.Evaluate([]*types.Detection{det}, 640, 480, ctx1)
	if len(events) != 0 {
		t.Fatalf("expected 0 events at t=0, got %d", len(events))
	}

	ctx2 := &RuleContext{Timestamp: baseTime.Add(3 * time.Second), ChannelID: "ch1"}
	events = rule.Evaluate([]*types.Detection{det}, 640, 480, ctx2)
	if len(events) != 1 {
		t.Fatalf("expected 1 event at t=3s, got %d", len(events))
	}
	if events[0].EventType != "loitering" {
		t.Fatalf("expected loitering event, got %s", events[0].EventType)
	}
}

func TestObjectState_UpdateRegionState(t *testing.T) {
	roiMgr := newMockROIManager()
	det := makeDetection(1, 0, "person", 0.9, 100, 100, 200, 200)

	state := NewDSLObjectState(det, 640, 480)
	state.DwellTimeMode = "continuous"

	now := time.Now()
	state.UpdateRegionState(roiMgr, now, 0)

	if !state.GetIsInside("zoneA") {
		t.Error("expected to be inside zoneA")
	}
	if state.GetWasInside("zoneA") {
		t.Error("expected WasInside to be false on first frame")
	}

	state.UpdateRegionState(roiMgr, now.Add(time.Second), 1)
	if !state.GetWasInside("zoneA") {
		t.Error("expected WasInside to be true on second frame")
	}
}

func TestCompareOperators(t *testing.T) {
	tests := []struct {
		operator string
		actual   float64
		expected float64
		result   bool
	}{
		{">", 5, 3, true},
		{">", 3, 5, false},
		{">=", 5, 5, true},
		{"<", 3, 5, true},
		{"<=", 5, 5, true},
		{"==", 5, 5, true},
		{"==", 5, 3, false},
		{"!=", 5, 3, true},
		{"!=", 5, 5, false},
	}

	for _, tt := range tests {
		fc := &FactCondition{Fact: "confidence", Operator: tt.operator, Value: tt.expected}
		state := &DSLObjectState{Score: float32(tt.actual)}
		state.ensureMapInitialized()
		ctx := &EvalContext{RegionCounts: make(map[string]int)}
		if fc.Eval(state, ctx) != tt.result {
			t.Errorf("operator %s: actual=%v expected=%v, wanted %v", tt.operator, tt.actual, tt.expected, tt.result)
		}
	}
}

func TestCompareString_In(t *testing.T) {
	fc := &FactCondition{Fact: "class", Operator: "in", Value: []any{"person", "vehicle"}}
	state := &DSLObjectState{ClassName: "person"}
	state.ensureMapInitialized()
	ctx := &EvalContext{RegionCounts: make(map[string]int)}
	if !fc.Eval(state, ctx) {
		t.Error("expected true for class in [person, vehicle]")
	}

	state.ClassName = "animal"
	if fc.Eval(state, ctx) {
		t.Error("expected false for class in [person, vehicle] when class=animal")
	}
}

// realLine implements ROILine using the same logic as pipeline.LineDef
type realLine struct {
	id     string
	x1, y1 float64
	x2, y2 float64
}

func (l *realLine) GetID() string { return l.id }
func (l *realLine) Direction(prevX, prevY, currX, currY float64) string {
	if !segmentsIntersect(prevX, prevY, currX, currY, l.x1, l.y1, l.x2, l.y2) {
		return ""
	}
	cross := (currX-prevX)*(l.y2-l.y1) - (currY-prevY)*(l.x2-l.x1)
	if cross > 0 {
		return "forward"
	}
	return "backward"
}

func segmentsIntersect(x1, y1, x2, y2, x3, y3, x4, y4 float64) bool {
	d1 := crossProd(x3, y3, x4, y4, x1, y1)
	d2 := crossProd(x3, y3, x4, y4, x2, y2)
	d3 := crossProd(x1, y1, x2, y2, x3, y3)
	d4 := crossProd(x1, y1, x2, y2, x4, y4)
	if ((d1 > 0 && d2 < 0) || (d1 < 0 && d2 > 0)) &&
		((d3 > 0 && d4 < 0) || (d3 < 0 && d4 > 0)) {
		return true
	}
	return false
}

func crossProd(xi, yi, xj, yj, xk, yk float64) float64 {
	return (xk-xi)*(yj-yi) - (yk-yi)*(xj-xi)
}

func TestDSLRule_CrossLine(t *testing.T) {
	lineID := "line_test"
	// Horizontal line at y=0.5 from x=0.2 to x=0.8
	line := &realLine{id: lineID, x1: 0.2, y1: 0.5, x2: 0.8, y2: 0.5}

	roiMgr := &mockROIManager{
		regions: []ROIRegion{},
		lines:   []ROILine{line},
		inside:  map[string]bool{},
	}

	def := &DSLRuleDef{
		ID:      "cross_line_rule",
		Name:    "Cross Line Test",
		Enabled: true,
		Trigger: Trigger{
			Event:   "cross_line",
			RoiRefs: []string{lineID},
		},
		Then: []Action{
			{Action: "alert", Params: map[string]any{"event_type": "cross_line", "cooldown": 0}},
		},
	}

	rule, err := NewDSLRule(def, roiMgr)
	if err != nil {
		t.Fatalf("NewDSLRule failed: %v", err)
	}

	ctx := &RuleContext{Timestamp: time.Now(), ChannelID: "ch1", FrameID: 1}

	// Frame 1: person at top (y=0.3), not crossing yet
	det1 := makeDetection(1, 0, "person", 0.9, 300, 250, 400, 350)
	events := rule.Evaluate([]*types.Detection{det1}, 1000, 1000, ctx)
	if len(events) != 0 {
		t.Fatalf("expected 0 events before crossing, got %d", len(events))
	}

	// Frame 2: person moved below the line (y=0.7), should cross the line
	ctx.FrameID = 2
	ctx.Timestamp = time.Now()
	det2 := makeDetection(1, 0, "person", 0.9, 300, 600, 400, 700)
	events = rule.Evaluate([]*types.Detection{det2}, 1000, 1000, ctx)
	if len(events) == 0 {
		t.Fatal("expected cross_line event when person crosses the line, got 0")
	}
	if events[0].EventType != "cross_line" {
		t.Fatalf("expected event_type=cross_line, got %s", events[0].EventType)
	}
	t.Logf("cross_line event generated: %+v", events[0])
}

func TestToFloat64_StringParsing(t *testing.T) {
	tests := []struct {
		name  string
		value any
		want  float64
	}{
		{"float64", float64(0.7), 0.7},
		{"int", 5, 5},
		{"numeric string", "0.7", 0.7},
		{"numeric string with spaces", " 0.7 ", 0.7},
		{"integer string", "5", 5},
		{"nil", nil, 0},
		{"non-numeric string", "abc", 0},
		{"bool", true, 0},
	}
	for _, tt := range tests {
		if got := toFloat64(tt.value); got != tt.want {
			t.Errorf("%s: toFloat64(%v) = %v, want %v", tt.name, tt.value, got, tt.want)
		}
	}
}

func TestFactCondition_CompareFloat_StringValue(t *testing.T) {
	// 前端可能以字符串形式下发数字条件值（"0.7"），
	// 修复前 toFloat64 不解析字符串返回 0，导致 confidence>=0.7 恒真/恒假。
	fc := &FactCondition{Fact: "confidence", Operator: ">", Value: "0.5"}
	state := &DSLObjectState{Score: 0.8}
	state.ensureMapInitialized()
	ctx := &EvalContext{RegionCounts: make(map[string]int)}
	if !fc.Eval(state, ctx) {
		t.Error("expected true for confidence>\"0.5\" when score=0.8")
	}

	state.Score = 0.3
	if fc.Eval(state, ctx) {
		t.Error("expected false for confidence>\"0.5\" when score=0.3")
	}

	fc.Operator = ">="
	fc.Value = "0.8"
	state.Score = 0.8
	if !fc.Eval(state, ctx) {
		t.Error("expected true for confidence>=\"0.8\" when score=0.8")
	}
}
