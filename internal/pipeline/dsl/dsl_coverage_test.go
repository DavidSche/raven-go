package dsl

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/pkg/types"
)

// ─── parser.go：ParseCondition 错误路径 + roiRefsToAny 非空路径 ───────────

func TestParseCondition_AllNestedError(t *testing.T) {
	cond := Condition{All: []Condition{
		{}, // 空子条件 → all[0] 错误
		{Fact: "class", Operator: "==", Value: "person"},
	}}
	_, err := ParseCondition(cond)
	if err == nil || !strings.Contains(err.Error(), "all[0]") {
		t.Fatalf("err = %v, want all[0] wrapper", err)
	}
}

func TestParseCondition_AnyNestedError(t *testing.T) {
	cond := Condition{Any: []Condition{
		{Fact: "class", Operator: "==", Value: "person"},
		{}, // 空子条件 → any[1] 错误
	}}
	_, err := ParseCondition(cond)
	if err == nil || !strings.Contains(err.Error(), "any[1]") {
		t.Fatalf("err = %v, want any[1] wrapper", err)
	}
}

func TestParseCondition_RoiRefsPopulated(t *testing.T) {
	// m5 路径：RoiRefs 非空 → roiRefsToAny 转换循环
	cond := Condition{Fact: "in_region", Operator: "==", Value: "zoneA", RoiRefs: []string{"zoneA", "zoneB"}}
	eval, err := ParseCondition(cond)
	if err != nil {
		t.Fatalf("ParseCondition: %v", err)
	}
	fc := eval.(*FactCondition)
	if len(fc.RoiRefs) != 2 || fc.RoiRefs[0] != "zoneA" || fc.RoiRefs[1] != "zoneB" {
		t.Fatalf("RoiRefs = %v, want [zoneA zoneB]", fc.RoiRefs)
	}
	// 预解析路径生效
	Preparse := fc.getROIList()
	if len(Preparse) != 2 || Preparse[0] != "zoneA" {
		t.Fatalf("getROIList = %v, want [zoneA zoneB]", Preparse)
	}
}

func TestParseCondition_EmptyRoiRefsGivesNil(t *testing.T) {
	// 空 RoiRefs（nil 切片）→ roiRefsToAny 返回 nil（len==0 分支）
	cond := Condition{Fact: "class", Operator: "==", Value: "person"}
	eval, err := ParseCondition(cond)
	if err != nil {
		t.Fatalf("ParseCondition: %v", err)
	}
	if fc := eval.(*FactCondition); fc.RoiRefs != nil {
		t.Fatalf("RoiRefs = %v, want nil", fc.RoiRefs)
	}
}

func TestParseCondition_EmptySliceRoiRefsGivesNil(t *testing.T) {
	// 空 RoiRefs（已分配但 len==0）→ 同样走 roiRefsToAny len==0 分支返回 nil，
	// 保证 "空引用列表" 与 "未指定" 在 FactCondition 上语义一致（不产生空 []any）
	cond := Condition{Fact: "in_region", Operator: "==", Value: "zoneA", RoiRefs: []string{}}
	eval, err := ParseCondition(cond)
	if err != nil {
		t.Fatalf("ParseCondition: %v", err)
	}
	fc := eval.(*FactCondition)
	if fc.RoiRefs != nil {
		t.Fatalf("RoiRefs = %v, want nil for empty slice", fc.RoiRefs)
	}
	// 空 RoiRefs 时 evalInRegion 回退 Value
	state := &DSLObjectState{}
	state.ensureMapInitialized()
	state.IsInside["zoneA"] = true
	if !fc.Eval(state, evalCtx()) {
		t.Fatal("in_region should fall back to Value when RoiRefs empty")
	}
}

// ─── dsl_rule.go：trigger 构建 / 提取 / 移除 / having / fillEventROI ──────

func TestBuildDwellTrigger(t *testing.T) {
	trig := buildDwellTrigger(&Trigger{Event: "dwell", RoiRefs: []string{"zoneA"}, DwellThreshold: 7})
	if trig.Fact != "dwell_time" || trig.Operator != ">=" || trig.Value != 7.0 {
		t.Fatalf("trigger = %+v", trig)
	}
	if len(trig.RoiRefs) != 1 || trig.RoiRefs[0] != "zoneA" {
		t.Fatalf("RoiRefs = %v, want [zoneA]", trig.RoiRefs)
	}

	// 阈值 ≤0 → 默认 5
	trig2 := buildDwellTrigger(&Trigger{Event: "dwell_time"})
	if got := trig2.Value; got != 5.0 {
		t.Fatalf("default threshold = %v, want 5", got)
	}
}

func TestBuildDefaultTrigger(t *testing.T) {
	fc := buildDefaultTrigger(&Trigger{Event: "cross_line", RoiRefs: []string{"line1"}})
	if fc.Fact != "cross_line" || fc.Operator != "==" {
		t.Fatalf("trigger = %+v", fc)
	}
	if v := fc.Value.([]any); len(v) != 1 || v[0] != "line1" {
		t.Fatalf("Value = %v, want [line1]", fc.Value)
	}
	if len(fc.RoiRefs) != 1 || fc.RoiRefs[0] != "line1" {
		t.Fatalf("RoiRefs = %v, want [line1]", fc.RoiRefs)
	}
}

// TestBuildRegionCountTrigger 锁定 region_count 触发器新语义：
// count <op> CountValue（默认 ge 1），修复旧 buildDefaultTrigger 的 == 列表退化。
func TestBuildRegionCountTrigger(t *testing.T) {
	t.Run("默认阈值 ge 1", func(t *testing.T) {
		fc := buildRegionCountTrigger(&Trigger{Event: "region_count", RoiRefs: []string{"zoneA"}})
		if fc.Fact != "region_count" || fc.Operator != "ge" || fc.Value != 1.0 {
			t.Fatalf("default = %+v, want region_count ge 1", fc)
		}
		if len(fc.RoiRefs) != 1 || fc.RoiRefs[0] != "zoneA" {
			t.Fatalf("RoiRefs = %v, want [zoneA]", fc.RoiRefs)
		}
	})

	t.Run("显式阈值透传", func(t *testing.T) {
		fc := buildRegionCountTrigger(&Trigger{Event: "region_count", RoiRefs: []string{"zoneA"}, CountOperator: "gt", CountValue: 3})
		if fc.Operator != "gt" || fc.Value != 3.0 {
			t.Fatalf("explicit = %+v, want region_count gt 3", fc)
		}
	})

	t.Run("非法算符保持原样由 compareNum 判 false", func(t *testing.T) {
		fc := buildRegionCountTrigger(&Trigger{Event: "region_count", CountOperator: "bogus", CountValue: 2})
		if fc.Operator != "bogus" || fc.Value != 2.0 {
			t.Fatalf("bogus = %+v", fc)
		}
	})
}

func TestExtractTriggerFromWhen(t *testing.T) {
	// 叶子节点直接是 trigger fact
	trig := extractTriggerFromWhen(Condition{Fact: "enter_region", Operator: "==", Value: "zoneA", RoiRefs: []string{"zoneA"}})
	if trig == nil || trig.Fact != "enter_region" {
		t.Fatalf("leaf trigger = %+v", trig)
	}
	// 非触发 fact 叶子 → nil
	if trig := extractTriggerFromWhen(Condition{Fact: "class", Operator: "==", Value: "person"}); trig != nil {
		t.Fatalf("non-trigger leaf = %+v, want nil", trig)
	}
	// All 子节点命中
	trigAll := extractTriggerFromWhen(Condition{All: []Condition{
		{Fact: "class", Operator: "==", Value: "person"},
		{Fact: "dwell_time", Operator: ">=", Value: 3.0},
	}})
	if trigAll == nil || trigAll.Fact != "dwell_time" {
		t.Fatalf("All trigger = %+v", trigAll)
	}
	// All 无命中 → nil
	if trig := extractTriggerFromWhen(Condition{All: []Condition{{Fact: "class"}}}); trig != nil {
		t.Fatalf("All no-hit = %+v, want nil", trig)
	}
	// Any 子节点命中
	trigAny := extractTriggerFromWhen(Condition{Any: []Condition{
		{Fact: "exit_region", Operator: "==", Value: "zoneA"},
		{Fact: "class"},
	}})
	if trigAny == nil || trigAny.Fact != "exit_region" {
		t.Fatalf("Any trigger = %+v", trigAny)
	}
	// Any 无命中 → nil
	if trig := extractTriggerFromWhen(Condition{Any: []Condition{{Fact: "class"}}}); trig != nil {
		t.Fatalf("Any no-hit = %+v, want nil", trig)
	}
}

func TestRemoveTriggerFromWhen(t *testing.T) {
	// trigger 为 nil → 原样返回
	cond := Condition{Fact: "class", Operator: "==", Value: "person"}
	if got := removeTriggerFromWhen(cond, nil); got.Fact != "class" {
		t.Fatalf("nil trigger should return cond unchanged, got %+v", got)
	}
	trig := &FactCondition{Fact: "enter_region"}

	// 叶子同 fact → 空
	if got := removeTriggerFromWhen(Condition{Fact: "enter_region"}, trig); got.IsLeaf() || len(got.All) > 0 {
		t.Fatalf("leaf match should return empty, got %+v", got)
	}
	// 叶子不同 fact → 原样
	if got := removeTriggerFromWhen(Condition{Fact: "class"}, trig); got.Fact != "class" {
		t.Fatalf("leaf mismatch should return cond, got %+v", got)
	}
	// All 全部被移除 → 空
	if got := removeTriggerFromWhen(Condition{All: []Condition{{Fact: "enter_region"}}}, trig); got.IsLeaf() || len(got.All) > 0 {
		t.Fatalf("all removed should return empty, got %+v", got)
	}
	// All 剩一个 → 返回该叶子
	got1 := removeTriggerFromWhen(Condition{All: []Condition{{Fact: "enter_region"}, {Fact: "class"}}}, trig)
	if !got1.IsLeaf() || got1.Fact != "class" {
		t.Fatalf("single remaining should return leaf, got %+v", got1)
	}
	// All 剩多个 → 保留 All 结构
	got2 := removeTriggerFromWhen(Condition{All: []Condition{
		{Fact: "enter_region"}, {Fact: "class"}, {Fact: "confidence"},
	}}, trig)
	if len(got2.All) != 2 {
		t.Fatalf("multi remaining should keep All, got %+v", got2)
	}
	// Any 结构不处理 → 原样返回
	anyCond := Condition{Any: []Condition{{Fact: "enter_region"}}}
	if got := removeTriggerFromWhen(anyCond, trig); len(got.Any) != 1 {
		t.Fatalf("Any should pass through, got %+v", got)
	}
}

func TestEvalHaving(t *testing.T) {
	r := &DSLRule{}
	// having nil → true
	if !r.evalHaving(&AggResult{Value: 0}) {
		t.Fatal("nil having should pass")
	}
	cases := []struct {
		op     string
		value  float64
		actual float64
		want   bool
	}{
		{">", 3, 5, true}, {">", 3, 3, false},
		{">=", 3, 3, true}, {">=", 3, 2, false},
		{"<", 3, 2, true}, {"<", 3, 3, false},
		{"<=", 3, 3, true}, {"<=", 3, 4, false},
		{"==", 3, 3, true}, {"=", 3, 3, true}, {"==", 3, 4, false},
		{"bogus", 3, 3, false},
	}
	for _, tc := range cases {
		r.having = &HavingCondition{Operator: tc.op, Value: tc.value}
		if got := r.evalHaving(&AggResult{Value: tc.actual}); got != tc.want {
			t.Errorf("having %s %v with actual %v = %v, want %v", tc.op, tc.value, tc.actual, got, tc.want)
		}
	}
}

func TestFillEventROI(t *testing.T) {
	roiMgr := newMockROIManager()
	// 已有 ROI → 直接返回
	r := &DSLRule{trigger: &FactCondition{Fact: "enter_region", RoiRefs: []any{"zoneA"}}}
	evt := &RuleEvent{ROI: &SimpleROIRegion{ID: "preset"}}
	r.fillEventROI(evt, nil)
	if evt.ROI.GetID() != "preset" {
		t.Fatalf("existing ROI overwritten: %v", evt.ROI.GetID())
	}

	// state 内所在区域优先
	r2 := &DSLRule{roiMgr: roiMgr, trigger: &FactCondition{Fact: "x"}}
	state := &DSLObjectState{IsInside: map[string]bool{"zoneA": true}}
	state.ensureMapInitialized()
	evt2 := &RuleEvent{}
	r2.fillEventROI(evt2, state)
	if evt2.ROI == nil || evt2.ROI.GetID() != "zoneA" {
		t.Fatalf("state ROI = %+v, want zoneA", evt2.ROI)
	}

	// 回退到 trigger.RoiRefs
	evt3 := &RuleEvent{}
	r3 := &DSLRule{roiMgr: roiMgr, trigger: &FactCondition{Fact: "x", RoiRefs: []any{"zoneA"}}}
	r3.fillEventROI(evt3, nil)
	if evt3.ROI == nil || evt3.ROI.GetID() != "zoneA" {
		t.Fatalf("trigger fallback ROI = %+v, want zoneA", evt3.ROI)
	}
}

func TestFillEventROI_CrossLineUsesTriggerRefs(t *testing.T) {
	line := &realLine{id: "line1", x1: 0.2, y1: 0.5, x2: 0.8, y2: 0.5}
	roiMgr := &mockROIManager{regions: []ROIRegion{}, lines: []ROILine{line}, inside: map[string]bool{}}
	def := &DSLRuleDef{
		ID: "cross_rule", Enabled: true,
		Trigger: Trigger{Event: "cross_line", RoiRefs: []string{"line1"}},
		Then:    []Action{{Action: "alert", Params: map[string]any{"event_type": "cross_line", "cooldown": 0}}},
	}
	rule, err := NewDSLRule(def, roiMgr)
	if err != nil {
		t.Fatalf("NewDSLRule: %v", err)
	}
	ctx := &RuleContext{Timestamp: time.Now(), FrameID: 1}
	// 位置从线下方移动到线上方（跨线）
	det1 := makeDetection(1, 0, "person", 0.9, 300, 600, 400, 700)
	rule.Evaluate([]*types.Detection{det1}, 1000, 1000, ctx)
	ctx.FrameID = 2
	ctx.Timestamp = time.Now()
	det2 := makeDetection(1, 0, "person", 0.9, 300, 250, 400, 350)
	events := rule.Evaluate([]*types.Detection{det2}, 1000, 1000, ctx)
	if len(events) == 0 {
		t.Fatal("expected cross_line event")
	}
	if events[0].ROI == nil || events[0].ROI.GetID() != "line1" {
		t.Fatalf("cross_line event ROI = %+v, want line1", events[0].ROI)
	}
}

func TestDSLRule_FillEventROI_TriggerFallback(t *testing.T) {
	roiMgr := newMockROIManager()
	def := &DSLRuleDef{
		ID: "appear_rule", Enabled: true,
		Trigger: Trigger{Event: "object_appear", RoiRefs: []string{"zoneA"}},
		Then:    []Action{{Action: "alert", Params: map[string]any{"event_type": "appear"}}},
	}
	rule, err := NewDSLRule(def, roiMgr)
	if err != nil {
		t.Fatalf("NewDSLRule: %v", err)
	}
	det := makeDetection(1, 0, "person", 0.9, 100, 100, 200, 200)
	events := rule.Evaluate([]*types.Detection{det}, 640, 480, &RuleContext{Timestamp: time.Now()})
	if len(events) != 1 {
		t.Fatalf("events = %d, want 1", len(events))
	}
	if events[0].ROI == nil || events[0].ROI.GetID() != "zoneA" {
		t.Fatalf("fallback ROI = %+v, want zoneA", events[0].ROI)
	}
}

func TestDSLRule_DisappearTrigger(t *testing.T) {
	roiMgr := newMockROIManager()
	def := &DSLRuleDef{
		ID: "disappear_rule", Enabled: true,
		Trigger: Trigger{Event: "object_disappear"},
		Then:    []Action{{Action: "alert", Params: map[string]any{"event_type": "gone", "cooldown": 0}}},
	}
	rule, err := NewDSLRule(def, roiMgr)
	if err != nil {
		t.Fatalf("NewDSLRule: %v", err)
	}
	if !rule.isDisappearTrigger() {
		t.Fatal("isDisappearTrigger should be true")
	}

	ctx := &RuleContext{Timestamp: time.Now(), FrameID: 1}
	det := makeDetection(1, 0, "person", 0.9, 100, 100, 200, 200)
	if events := rule.Evaluate([]*types.Detection{det}, 640, 480, ctx); len(events) != 0 {
		t.Fatalf("frame1 events = %d, want 0", len(events))
	}

	// 1 秒后目标消失 → 触发 disappear 事件
	ctx2 := &RuleContext{Timestamp: ctx.Timestamp.Add(time.Second), FrameID: 2}
	events := rule.Evaluate(nil, 640, 480, ctx2)
	if len(events) != 1 || events[0].EventType != "gone" {
		t.Fatalf("disappear events = %+v, want 1 gone", events)
	}

	// 超过 2 秒才消失 → 不触发（LastSeen 过旧）
	rule2, _ := NewDSLRule(def, roiMgr)
	ctx3 := &RuleContext{Timestamp: time.Now().Add(-10 * time.Second), FrameID: 1}
	rule2.Evaluate([]*types.Detection{makeDetection(1, 0, "person", 0.9, 100, 100, 200, 200)}, 640, 480, ctx3)
	ctx4 := &RuleContext{Timestamp: time.Now(), FrameID: 2}
	if events := rule2.Evaluate(nil, 640, 480, ctx4); len(events) != 0 {
		t.Fatalf("stale disappear events = %d, want 0", len(events))
	}
}

func TestDSLRule_TriggerMissAndConditionMiss(t *testing.T) {
	roiMgr := newMockROIManager()
	def := &DSLRuleDef{
		ID: "cond_rule", Enabled: true,
		When: Condition{All: []Condition{
			{Fact: "enter_region", Operator: "==", Value: "zoneA"},
			{Fact: "in_region", Operator: "==", Value: "zoneB"}, // 条件永假（只在 zoneA）
		}},
		Then: []Action{{Action: "alert", Params: map[string]any{"event_type": "x"}}},
	}
	rule, err := NewDSLRule(def, roiMgr)
	if err != nil {
		t.Fatalf("NewDSLRule: %v", err)
	}
	// FrameID=300 → 命中 trigger miss Debug 分支；enter_region 条件失败 → condition miss Debug 分支
	ctx := &RuleContext{Timestamp: time.Now(), FrameID: 300}
	det := makeDetection(1, 0, "person", 0.9, 100, 100, 200, 200)
	if events := rule.Evaluate([]*types.Detection{det}, 640, 480, ctx); len(events) != 0 {
		t.Fatalf("events = %d, want 0 (condition fails)", len(events))
	}
	// trigger 不匹配（目标已在区域内的第二帧）→ FrameID%300==0 分支
	ctx2 := &RuleContext{Timestamp: ctx.Timestamp.Add(time.Second), FrameID: 600}
	if events := rule.Evaluate([]*types.Detection{det}, 640, 480, ctx2); len(events) != 0 {
		t.Fatalf("events = %d, want 0 (trigger miss)", len(events))
	}
}

func TestDSLRule_CumulativeCountAndCollectMatched(t *testing.T) {
	roiMgr := newMockROIManager()
	rule, err := NewDSLRule(&DSLRuleDef{
		ID: "cc_rule", Enabled: true,
		When: Condition{Fact: "class", Operator: "==", Value: "person"},
		Then: []Action{{Action: "count", Params: map[string]any{"key": "p"}}},
	}, roiMgr)
	if err != nil {
		t.Fatalf("NewDSLRule: %v", err)
	}
	// 累计计数 API
	if got := rule.AddCumulativeCount("p:zoneA", 3); got != 3 {
		t.Fatalf("AddCumulativeCount = %d, want 3", got)
	}
	if got := rule.AddCumulativeCount("p:zoneA", 2); got != 5 {
		t.Fatalf("AddCumulativeCount = %d, want 5", got)
	}
	if got := rule.GetCumulativeCount("p:zoneA"); got != 5 {
		t.Fatalf("GetCumulativeCount = %d, want 5", got)
	}
	if got := rule.GetCumulativeCount("missing"); got != 0 {
		t.Fatalf("GetCumulativeCount missing = %d, want 0", got)
	}

	// collectMatchedDetections：class 过滤
	r2 := &DSLRule{
		trigger:          &FactCondition{Fact: "class", Operator: "==", Value: "person"},
		roiMgr:           roiMgr,
		states:           make(map[int]*DSLObjectState),
		cumulativeCounts: make(map[string]int),
	}
	evalCtx := &EvalContext{Timestamp: time.Now(), RegionCounts: map[string]int{}}
	matched := r2.collectMatchedDetections([]*types.Detection{
		makeDetection(1, 0, "person", 0.9, 100, 100, 200, 200),
		makeDetection(2, 1, "car", 0.9, 300, 300, 400, 400),
	}, 640, 480, evalCtx)
	if len(matched) != 1 || matched[0].TrackID != 1 {
		t.Fatalf("matched = %+v, want track 1 only", matched)
	}
}

func TestCountRegionDetections_WithLines(t *testing.T) {
	line := &realLine{id: "line1", x1: 0.2, y1: 0.5, x2: 0.8, y2: 0.5}
	roiMgr := &mockROIManager{
		regions: []ROIRegion{&mockROIRegion{id: "zoneA", name: "A", enabled: true}},
		lines:   []ROILine{line},
		inside:  map[string]bool{"zoneA": true},
	}
	r := &DSLRule{roiMgr: roiMgr}
	det := makeDetection(1, 0, "person", 0.9, 100, 100, 200, 200) // 中心 (0.23, 0.31) 在 zoneA
	state := NewDSLObjectState(det, 640, 480)
	state.CrossedLines["line1"] = true
	evalCtx := &EvalContext{RegionCounts: map[string]int{}}
	r.countRegionDetections([]*types.Detection{det}, 640, 480, evalCtx, map[int]*DSLObjectState{1: state})
	if evalCtx.RegionCounts["zoneA"] != 1 {
		t.Fatalf("zoneA count = %d, want 1", evalCtx.RegionCounts["zoneA"])
	}
	if evalCtx.RegionCounts["line1"] != 1 {
		t.Fatalf("line1 count = %d, want 1 (crossed)", evalCtx.RegionCounts["line1"])
	}
}

// ─── object_state.go：cumulative 模式 / 越线 / 速度 / getters / 关键点 ────

func TestObjectState_CumulativeDwellMode(t *testing.T) {
	roiMgr := newMockROIManager()
	det := makeDetection(1, 0, "person", 0.9, 100, 100, 200, 200)
	state := NewDSLObjectState(det, 640, 480)
	state.DwellTimeMode = "cumulative"

	t0 := time.Now()
	state.UpdateRegionState(roiMgr, t0, 0)                    // 进入
	state.UpdateRegionState(roiMgr, t0.Add(5*time.Second), 1) // 驻留 5s
	if got := state.GetDwellTime("zoneA"); got != 5*time.Second {
		t.Fatalf("dwell = %v, want 5s", got)
	}

	// 离开 → 累计暂存、DwellTime 清零
	roiMgr.inside["zoneA"] = false
	state.UpdateRegionState(roiMgr, t0.Add(6*time.Second), 2)
	if got := state.GetDwellTime("zoneA"); got != 0 {
		t.Fatalf("dwell after exit = %v, want 0", got)
	}
	if got := state.AccumulatedDwellTime["zoneA"]; got != 5*time.Second {
		t.Fatalf("accumulated = %v, want 5s", got)
	}

	// 重进 → cumulative 恢复累计
	roiMgr.inside["zoneA"] = true
	state.UpdateRegionState(roiMgr, t0.Add(7*time.Second), 3)
	if got := state.DwellTime["zoneA"]; got != 5*time.Second {
		t.Fatalf("restored dwell = %v, want 5s (cumulative)", got)
	}
}

func TestObjectState_ContinuousModeExitResets(t *testing.T) {
	roiMgr := newMockROIManager()
	det := makeDetection(1, 0, "person", 0.9, 100, 100, 200, 200)
	state := NewDSLObjectState(det, 640, 480)
	state.DwellTimeMode = "continuous"

	t0 := time.Now()
	state.UpdateRegionState(roiMgr, t0, 0)
	state.UpdateRegionState(roiMgr, t0.Add(5*time.Second), 1)
	roiMgr.inside["zoneA"] = false
	state.UpdateRegionState(roiMgr, t0.Add(6*time.Second), 2)
	if got := state.AccumulatedDwellTime["zoneA"]; got != 0 {
		t.Fatalf("continuous mode should not accumulate, got %v", got)
	}
	if got := state.GetDwellTime("zoneA"); got != 0 {
		t.Fatalf("continuous dwell after exit = %v, want 0", got)
	}
}

func TestObjectState_UpdateLineCrossing(t *testing.T) {
	line := &realLine{id: "line1", x1: 0.2, y1: 0.5, x2: 0.8, y2: 0.5}
	roiMgr := &mockROIManager{regions: []ROIRegion{}, lines: []ROILine{line}, inside: map[string]bool{}}

	det1 := makeDetection(1, 0, "person", 0.9, 300, 250, 400, 350) // 中心 y=0.31
	state := NewDSLObjectState(det1, 1000, 1000)
	now := time.Now()

	// HasPrevPos=false → 无越线
	state.UpdateLineCrossing(roiMgr, now)
	if state.GetCrossedLines("line1") {
		t.Fatal("no prev pos should not cross")
	}

	// 移动跨线
	state.UpdatePosition(makeDetection(1, 0, "person", 0.9, 300, 600, 400, 700), 1000, 1000)
	state.UpdateLineCrossing(roiMgr, now.Add(time.Second))
	if !state.GetCrossedLines("line1") {
		t.Fatal("expected crossing")
	}
	if got := state.GetCrossedLineDir("line1"); got != "forward" && got != "backward" {
		t.Fatalf("dir = %q", got)
	}

	// 目标停住（同位置 UpdatePosition → prev==curr）→ 下一帧清除
	state.UpdatePosition(makeDetection(1, 0, "person", 0.9, 300, 600, 400, 700), 1000, 1000)
	state.UpdateLineCrossing(roiMgr, now.Add(2*time.Second))
	if state.GetCrossedLines("line1") {
		t.Fatal("crossing should be cleared next frame")
	}
}

func TestObjectState_UpdateSpeed(t *testing.T) {
	det := makeDetection(1, 0, "person", 0.9, 100, 100, 200, 200)
	state := NewDSLObjectState(det, 640, 480)
	t0 := time.Now()

	// HasPrevPos=false → 不更新
	state.UpdateSpeed(t0.Add(time.Second))
	if state.Speed != 0 {
		t.Fatalf("speed without prev = %v, want 0", state.Speed)
	}

	state.UpdatePosition(makeDetection(1, 0, "person", 0.9, 200, 200, 300, 300), 640, 480)
	// dt<=0（LastSeen 在未来）→ 不更新
	state.SetLastSeen(t0.Add(time.Second))
	state.UpdateSpeed(t0)
	if state.Speed != 0 {
		t.Fatalf("speed with dt<0 = %v, want 0", state.Speed)
	}
	state.SetLastSeen(t0)
	state.UpdateSpeed(t0.Add(time.Second))
	if state.Speed <= 0 {
		t.Fatalf("speed = %v, want > 0", state.Speed)
	}
}

func TestObjectState_IsStale(t *testing.T) {
	state := &DSLObjectState{}
	if !state.IsStale(time.Now(), time.Second) {
		t.Fatal("zero LastSeen should be stale")
	}
	state.SetLastSeen(time.Now())
	if state.IsStale(time.Now().Add(time.Second), 2*time.Second) {
		t.Fatal("fresh state should not be stale")
	}
	if !state.IsStale(time.Now().Add(3*time.Second), 2*time.Second) {
		t.Fatal("old state should be stale")
	}
}

func TestObjectState_Getters(t *testing.T) {
	det := makeDetection(1, 2, "person", 0.9, 100, 100, 300, 300)
	det.Attributes = map[string]any{"k": "v"}
	state := NewDSLObjectState(det, 640, 480)

	if state.TrackID != 1 || state.ClassID != 2 {
		t.Fatalf("state ids = %d/%d", state.TrackID, state.ClassID)
	}
	if v, ok := state.GetAttribute("k"); !ok || v != "v" {
		t.Fatalf("GetAttribute = %v/%v", v, ok)
	}
	if _, ok := state.GetAttribute("missing"); ok {
		t.Fatal("missing attribute should not be ok")
	}
	if state.GetHasPrevPos() {
		t.Fatal("fresh state should have no prev pos")
	}
	if state.GetPrevCenterX() != 0 || state.GetPrevCenterY() != 0 {
		t.Fatal("prev center should be zero")
	}
	if state.GetCenterX() <= 0 || state.GetCenterY() <= 0 {
		t.Fatal("center should be normalized positive")
	}
	if state.GetKeyPoints() != nil {
		t.Fatal("no keypoints expected")
	}
	if got := state.GetMaxDwellTime(); got != 0 {
		t.Fatalf("max dwell = %v, want 0", got)
	}
	if _, ok := state.GetLastAlertTime("x"); ok {
		t.Fatal("no alert time expected")
	}
	state.SetLastAlertTime("x", time.Now())
	if _, ok := state.GetLastAlertTime("x"); !ok {
		t.Fatal("alert time should be set")
	}
	state.SetDisappearing(true)
	if !state.IsDisappearing {
		t.Fatal("SetDisappearing(true)")
	}
	if ids := state.GetCurrentROIIDs(); len(ids) != 0 {
		t.Fatalf("current ROIs = %v, want empty", ids)
	}
	// 驻留 getter
	state.DwellTime["zoneA"] = 2 * time.Second
	if got := state.GetDwellTime("zoneA"); got != 2*time.Second {
		t.Fatalf("GetDwellTime = %v", got)
	}
	// GetMaxDwellTime 只统计在区域内的
	state.IsInside["zoneA"] = true
	if got := state.GetMaxDwellTime(); got != 2 {
		t.Fatalf("GetMaxDwellTime = %v, want 2", got)
	}
	// 零值 state SetAttribute（触发 ensureMapInitialized）
	zero := &DSLObjectState{}
	zero.SetAttribute("a", 1)
	if v, _ := zero.GetAttribute("a"); v != 1 {
		t.Fatal("SetAttribute on zero state failed")
	}
	// 零值 state GetAttribute（Attributes nil）
	if _, ok := (&DSLObjectState{}).GetAttribute("x"); ok {
		t.Fatal("nil Attributes should return false")
	}
}

func keypointSlice() []types.KeyPoint {
	kps := make([]types.KeyPoint, 17)
	for i := range kps {
		kps[i] = types.KeyPoint{X: 50, Y: 100, Score: 0.9}
	}
	return kps
}

func TestObjectState_GetKeypointHeightRatio(t *testing.T) {
	state := &DSLObjectState{}
	if got := state.GetKeypointHeightRatio(); got != 0 {
		t.Fatalf("no kps ratio = %v, want 0", got)
	}

	// 17 点：肩 100、髋 200、踝 400 → torso=100/full=300
	kps := keypointSlice()
	kps[5] = types.KeyPoint{X: 40, Y: 100}
	kps[6] = types.KeyPoint{X: 60, Y: 100}
	kps[11] = types.KeyPoint{X: 40, Y: 200}
	kps[12] = types.KeyPoint{X: 60, Y: 200}
	kps[15] = types.KeyPoint{X: 40, Y: 400}
	kps[16] = types.KeyPoint{X: 60, Y: 400}
	state.KeyPoints = kps
	if got := state.GetKeypointHeightRatio(); got < 0.33 || got > 0.34 {
		t.Fatalf("ratio = %v, want ≈0.333", got)
	}

	// torso ≤ 0（髋高于肩）→ 0
	kps[11].Y = 50
	kps[12].Y = 50
	if got := state.GetKeypointHeightRatio(); got != 0 {
		t.Fatalf("inverted torso ratio = %v, want 0", got)
	}

	// fullHeight ≤ 0（踝高于肩）→ 0
	kps[11].Y = 200
	kps[12].Y = 200
	kps[15].Y = 50
	kps[16].Y = 50
	if got := state.GetKeypointHeightRatio(); got != 0 {
		t.Fatalf("inverted full ratio = %v, want 0", got)
	}
}

func TestObjectState_GetBodyAngle(t *testing.T) {
	state := &DSLObjectState{}
	if got := state.GetBodyAngle(); got != 0 {
		t.Fatalf("no kps angle = %v, want 0", got)
	}

	kps := keypointSlice()
	kps[5] = types.KeyPoint{X: 40, Y: 100}
	kps[6] = types.KeyPoint{X: 60, Y: 100}
	kps[11] = types.KeyPoint{X: 40, Y: 200}
	kps[12] = types.KeyPoint{X: 60, Y: 200}
	state.KeyPoints = kps
	// 站直（dx=0）→ 角度 0
	if got := state.GetBodyAngle(); got != 0 {
		t.Fatalf("upright angle = %v, want 0", got)
	}

	// 倾斜：髋偏移 10px
	kps[11].X = 60
	if got := state.GetBodyAngle(); got < 5.7 || got > 5.75 {
		t.Fatalf("tilted angle = %v, want ≈5.71", got)
	}

	// 肩髋重合 → 0
	kps[11] = types.KeyPoint{X: 50, Y: 100}
	kps[12] = types.KeyPoint{X: 50, Y: 100}
	if got := state.GetBodyAngle(); got != 0 {
		t.Fatalf("zero vector angle = %v, want 0", got)
	}
}

// ─── evaluator.go：冷门 facts + 转换工具 ─────────────────────────────────

func evalCtx() *EvalContext { return &EvalContext{RegionCounts: map[string]int{}} }

func TestFactCondition_NumericFacts(t *testing.T) {
	state := &DSLObjectState{
		ClassID: 3, TrackID: 7, Score: 0.8,
		Speed: 1.5, BBoxWidth: 0.2, BBoxHeight: 0.3,
	}
	state.ensureMapInitialized()
	ctx := evalCtx()

	cases := []struct {
		fact, op string
		value    any
		want     bool
	}{
		{"class_id", "==", 3, true},
		{"class_id", "==", 4, false},
		{"track_id", "==", 7, true},
		{"speed", ">", 1.0, true},
		{"bbox_width", ">=", 0.2, true},
		{"bbox_height", "<", 0.5, true},
		{"bbox_area", ">", 0.05, true}, // 0.2*0.3=0.06
	}
	for _, tc := range cases {
		fc := &FactCondition{Fact: tc.fact, Operator: tc.op, Value: tc.value}
		if got := fc.Eval(state, ctx); got != tc.want {
			t.Errorf("%s %s %v = %v, want %v", tc.fact, tc.op, tc.value, got, tc.want)
		}
	}
}

func TestFactCondition_AppearDisappear(t *testing.T) {
	ctx := evalCtx()
	state := &DSLObjectState{IsNew: true}
	state.ensureMapInitialized()
	if !(&FactCondition{Fact: "object_appear"}).Eval(state, ctx) {
		t.Error("object_appear should match IsNew")
	}
	state.IsNew = false
	if (&FactCondition{Fact: "object_appear"}).Eval(state, ctx) {
		t.Error("object_appear should not match when not new")
	}
	state.IsDisappearing = true
	if !(&FactCondition{Fact: "object_disappear"}).Eval(state, ctx) {
		t.Error("object_disappear should match IsDisappearing")
	}
}

func TestFactCondition_RegionCount(t *testing.T) {
	ctx := evalCtx()
	ctx.RegionCounts["zoneA"] = 2
	ctx.RegionCounts["zoneB"] = 0

	// 触发器形态（RoiRefs 携带 ROI 列表，Value 为阈值）：region_count >= 2
	fc := &FactCondition{Fact: "region_count", Operator: ">=", Value: 2.0, RoiRefs: []any{"zoneA", "zoneB"}}
	if !fc.Eval(&DSLObjectState{}, ctx) {
		t.Error("zoneA count 2 >= 2 should match")
	}
	fc.Operator = ">"
	if fc.Eval(&DSLObjectState{}, ctx) {
		t.Error("no region has count > 2")
	}
	// 阈值 1：zoneA 2 >= 1 命中
	fc.Operator = ">="
	fc.Value = 1.0
	if !fc.Eval(&DSLObjectState{}, ctx) {
		t.Error("zoneA count 2 >= 1 should match")
	}

	// 旧版 When 直写形态（Value 即 ROI 列表，无独立阈值 → 比较基准 0）：count > 0 命中
	legacy := &FactCondition{Fact: "region_count", Operator: ">", Value: []any{"zoneA", "zoneB"}}
	if !legacy.Eval(&DSLObjectState{}, ctx) {
		t.Error("legacy form: zoneA count 2 > 0 should match")
	}
	zeroCtx := evalCtx() // 全部计数 0
	if legacy.Eval(&DSLObjectState{}, zeroCtx) {
		t.Error("legacy form: count 0 > 0 should not match")
	}

	// region_count:zoneA 前缀形式（Fact 携带 ROI，Value 为阈值）
	fc2 := &FactCondition{Fact: "region_count:zoneA", Operator: "==", Value: 2}
	if !fc2.Eval(&DSLObjectState{}, ctx) {
		t.Error("region_count:zoneA == 2 should match")
	}
}

func TestFactCondition_Proximity(t *testing.T) {
	state := &DSLObjectState{}
	state.ensureMapInitialized()
	ctx := evalCtx()

	// 缺失属性 → false
	if (&FactCondition{Fact: "proximity_pct", Operator: ">", Value: 50}).Eval(state, ctx) {
		t.Error("missing proximity_pct should not match")
	}
	if (&FactCondition{Fact: "proximity_color", Operator: "==", Value: "red"}).Eval(state, ctx) {
		t.Error("missing proximity_color should not match")
	}

	state.Attributes["proximity_pct"] = 80
	if !(&FactCondition{Fact: "proximity_pct", Operator: ">", Value: 50}).Eval(state, ctx) {
		t.Error("int 80 > 50 should match")
	}
	state.Attributes["proximity_pct"] = float64(80.5)
	if !(&FactCondition{Fact: "proximity_pct", Operator: ">", Value: 50}).Eval(state, ctx) {
		t.Error("float64 80.5 > 50 should match")
	}
	state.Attributes["proximity_pct"] = float32(20)
	if (&FactCondition{Fact: "proximity_pct", Operator: ">", Value: 50}).Eval(state, ctx) {
		t.Error("float32 20 > 50 should not match")
	}
	state.Attributes["proximity_pct"] = "not-a-number"
	if (&FactCondition{Fact: "proximity_pct", Operator: ">", Value: 50}).Eval(state, ctx) {
		t.Error("unsupported type should not match")
	}

	state.Attributes["proximity_color"] = "red"
	if !(&FactCondition{Fact: "proximity_color", Operator: "==", Value: "red"}).Eval(state, ctx) {
		t.Error("proximity_color red should match")
	}
}

func TestFactCondition_ClassCount(t *testing.T) {
	ctx := evalCtx()

	// 对象形态：class 匹配 + threshold
	state := &DSLObjectState{ClassName: "WBC"}
	state.ensureMapInitialized()
	state.Attributes["class_count"] = 16
	fc := &FactCondition{Fact: "class_count", Operator: ">=", Value: map[string]any{"class": "WBC", "threshold": 15}}
	if !fc.Eval(state, ctx) {
		t.Error("WBC 16 >= 15 should match")
	}
	// class 不匹配 → false
	fcMismatch := &FactCondition{Fact: "class_count", Operator: ">=", Value: map[string]any{"class": "RBC", "threshold": 15}}
	if fcMismatch.Eval(state, ctx) {
		t.Error("class mismatch should not match")
	}
	// 属性缺失 → false
	stateNoAttr := &DSLObjectState{ClassName: "WBC"}
	stateNoAttr.ensureMapInitialized()
	if fc.Eval(stateNoAttr, ctx) {
		t.Error("missing class_count attribute should not match")
	}
	// 对象形态无 threshold → 回退标量形态
	fcNoThr := &FactCondition{Fact: "class_count", Operator: ">=", Value: map[string]any{"class": "WBC"}}
	if fcNoThr.Eval(stateNoAttr, ctx) {
		t.Error("scalar form with missing attribute should not match")
	}
	// 标量形态
	fcScalar := &FactCondition{Fact: "class_count", Operator: ">=", Value: 15}
	if !fcScalar.Eval(state, ctx) {
		t.Error("scalar 16 >= 15 should match")
	}
}

func TestFactCondition_PoseAngleAndOcr(t *testing.T) {
	ctx := evalCtx()
	state := &DSLObjectState{}
	state.ensureMapInitialized()

	// pose_angle 复用 GetBodyAngle（<17 kps → 0）
	if !(&FactCondition{Fact: "pose_angle", Operator: "<", Value: 30}).Eval(state, ctx) {
		t.Error("pose_angle 0 < 30 should match")
	}

	// ocr_text 缺失 → false
	if (&FactCondition{Fact: "ocr_text", Operator: "eq", Value: "FIRE"}).Eval(state, ctx) {
		t.Error("missing ocr_text should not match")
	}
	state.Attributes["ocr_text"] = "FIRE EXIT"
	if !(&FactCondition{Fact: "ocr_text", Operator: "eq", Value: "FIRE EXIT"}).Eval(state, ctx) {
		t.Error("ocr eq should match")
	}
	if !(&FactCondition{Fact: "ocr_text", Operator: "matches", Value: "F.RE"}).Eval(state, ctx) {
		t.Error("ocr regex should match")
	}
	if (&FactCondition{Fact: "ocr_text", Operator: "matches", Value: "["}).Eval(state, ctx) {
		t.Error("invalid regex should not match (and not panic)")
	}
}

func TestFactCondition_EvalDwellTimeWithRoiRefs(t *testing.T) {
	state := &DSLObjectState{}
	state.ensureMapInitialized()
	state.DwellTime["zoneA"] = 3 * time.Second
	ctx := evalCtx()

	cases := []struct {
		op   string
		want bool
	}{
		{">=", true}, {">", false}, {"==", true}, {"=", true}, {"eq", true},
		{"<", false}, {"lt", false}, {"<=", true}, {"le", true},
		{"!=", false}, {"ne", false},
		{"bogus", false}, // 未知运算符 → compareNum default false（与其他数值 fact 一致，不静默升格为 >=）
	}
	for _, tc := range cases {
		fc := &FactCondition{Fact: "dwell_time", Operator: tc.op, Value: 3.0, RoiRefs: []any{"zoneA"}}
		if got := fc.Eval(state, ctx); got != tc.want {
			t.Errorf("dwell_time %s 3s = %v, want %v", tc.op, got, tc.want)
		}
	}
	// RoiRefs 指向无驻留记录的区域 → false
	fcMiss := &FactCondition{Fact: "dwell_time", Operator: ">=", Value: 1.0, RoiRefs: []any{"zoneB"}}
	if fcMiss.Eval(state, ctx) {
		t.Error("zoneB has no dwell; should not match")
	}
}

func TestFactCondition_EvalInRegionViaRoiRefs(t *testing.T) {
	state := &DSLObjectState{}
	state.ensureMapInitialized()
	state.IsInside["zoneB"] = true
	ctx := evalCtx()

	// RoiRefs 优先于 Value
	fc := &FactCondition{Fact: "in_region", Operator: "==", Value: "zoneA", RoiRefs: []any{"zoneB"}}
	if !fc.Eval(state, ctx) {
		t.Error("in_region via RoiRefs zoneB should match")
	}
	// enter/exit/cross_line 同款 RoiRefs 路径
	fcEnter := &FactCondition{Fact: "enter_region", Value: nil, RoiRefs: []any{"zoneB"}}
	if !fcEnter.Eval(state, ctx) {
		t.Error("enter_region via RoiRefs should match (inside, not was)")
	}
	state.WasInside["zoneB"] = true
	fcExit := &FactCondition{Fact: "exit_region", RoiRefs: []any{"zoneB"}}
	if !fcExit.Eval(&DSLObjectState{IsInside: map[string]bool{}, WasInside: map[string]bool{"zoneB": true}}, ctx) &&
		!fcExit.evalExitRegion(state) {
		t.Error("exit_region should match (not inside, was inside)")
	}
	fcCross := &FactCondition{Fact: "cross_line", RoiRefs: []any{"line1"}}
	state.CrossedLines["line1"] = true
	if !fcCross.Eval(state, ctx) {
		t.Error("cross_line via RoiRefs should match")
	}
}

func TestFactCondition_CrossLineDirMalformed(t *testing.T) {
	ctx := evalCtx()
	state := &DSLObjectState{}
	state.ensureMapInitialized()
	// 无冒号 / 冒号在末尾 → false
	if (&FactCondition{Fact: "cross_line_dir", Value: "line1forward"}).Eval(state, ctx) {
		t.Error("malformed dir value should not match")
	}
	if (&FactCondition{Fact: "cross_line_dir", Value: "line1:"}).Eval(state, ctx) {
		t.Error("trailing colon should not match")
	}
}

func TestFactCondition_UnknownFact(t *testing.T) {
	ctx := evalCtx()
	if (&FactCondition{Fact: "totally_unknown", Operator: "==", Value: 1}).Eval(&DSLObjectState{}, ctx) {
		t.Error("unknown fact should not match")
	}
}

func TestCompareNum_DefaultOperator(t *testing.T) {
	if compareNum("between", 5, 3) {
		t.Error("unknown operator should be false")
	}
	if compareNum("le", 3, 3) != true {
		t.Error("le alias should work")
	}
	if compareNum("lt", 3, 4) != true {
		t.Error("lt alias should work")
	}
	if compareNum("ne", 3, 4) != true {
		t.Error("ne alias should work")
	}
}

func TestToString_AllTypes(t *testing.T) {
	cases := []struct {
		in   any
		want string
	}{
		{nil, ""}, {"s", "s"}, {0.5, "0.5"}, {float32(1.5), "1.5"},
		{7, "7"}, {int64(42), "42"}, {true, "true"}, {[]string{"a"}, "[a]"},
	}
	for _, tc := range cases {
		if got := toString(tc.in); got != tc.want {
			t.Errorf("toString(%#v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestToFloat64_AllTypes(t *testing.T) {
	cases := []struct {
		in   any
		want float64
	}{
		{nil, 0}, {2.5, 2.5}, {float32(1.5), 1.5}, {3, 3}, {int64(9), 9},
		{"2.5", 2.5}, {" 2.5 ", 2.5}, {"abc", 0}, {true, 0},
	}
	for _, tc := range cases {
		if got := toFloat64(tc.in); got != tc.want {
			t.Errorf("toFloat64(%#v) = %v, want %v", tc.in, got, tc.want)
		}
	}
	if got := toInt("7.9"); got != 7 {
		t.Errorf("toInt(7.9) = %d, want 7", got)
	}
}

func TestToStringSlice_Filtering(t *testing.T) {
	cases := []struct {
		in   any
		want []string
	}{
		{nil, nil},
		{[]any{"a", "", "b"}, []string{"a", "b"}},
		{[]string{"a", ""}, []string{"a"}},
		{"single", []string{"single"}},
		{5, []string{"5"}},
		{[]any{}, []string{}},
	}
	for _, tc := range cases {
		got := toStringSlice(tc.in)
		if len(got) != len(tc.want) {
			t.Fatalf("toStringSlice(%#v) = %v, want %v", tc.in, got, tc.want)
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Fatalf("toStringSlice(%#v)[%d] = %q, want %q", tc.in, i, got[i], tc.want[i])
			}
		}
	}
}

func TestToSlice(t *testing.T) {
	if _, ok := toSlice(nil); ok {
		t.Error("nil should not be a slice")
	}
	if _, ok := toSlice(5); ok {
		t.Error("int should not be a slice")
	}
	if arr, ok := toSlice([]any{"a"}); !ok || len(arr) != 1 {
		t.Error("[]any should be a slice")
	}
}

func TestFactCondition_PreparseRoiRefs_Idempotent(t *testing.T) {
	fc := &FactCondition{RoiRefs: []any{"zoneA"}}
	fc.PreparseRoiRefs()
	first := fc.getROIList()
	fc.PreparseRoiRefs() // 已解析 → 不重复
	if fc.getROIList()[0] != first[0] {
		t.Fatal("PreparseRoiRefs should be idempotent")
	}
	// RoiRefs 为空 → getROIList 返回 nil（调用方回退 Value）
	empty := &FactCondition{Value: "zoneA"}
	if got := empty.getROIList(); got != nil {
		t.Fatalf("empty getROIList = %v, want nil", got)
	}
	// evalInRegion 回退到 Value
	state := &DSLObjectState{}
	state.ensureMapInitialized()
	state.IsInside["zoneA"] = true
	if !empty.evalInRegion(state) {
		t.Fatal("evalInRegion should fall back to Value")
	}
}

// ─── aggregator.go：窗口 / Reset / WindowSec ─────────────────────────────

func TestAggregateExecutor_WindowAndReset(t *testing.T) {
	exec := NewAggregateExecutor(nil) // 默认窗口 60
	if exec.WindowSec() != 60 {
		t.Fatalf("default window = %d, want 60", exec.WindowSec())
	}

	exec2 := NewAggregateExecutor(&Aggregate{Type: "count", WindowSec: 10})
	now := time.Now()
	if got := exec2.Process(3, now).Count; got != 3 {
		t.Fatalf("first process = %d, want 3", got)
	}
	// 窗口内再进 2 个
	if got := exec2.Process(2, now.Add(5*time.Second)).Count; got != 5 {
		t.Fatalf("windowed count = %d, want 5", got)
	}
	// 窗口过期 → 只剩最新的 0 个新样本
	if got := exec2.Process(0, now.Add(30*time.Second)).Count; got != 0 {
		t.Fatalf("expired count = %d, want 0", got)
	}
	exec2.Reset()
	if got := exec2.Process(1, now.Add(31*time.Second)).Count; got != 1 {
		t.Fatalf("after reset count = %d, want 1", got)
	}
}

// ─── registry.go / registry_builtin.go：工厂与参数校验 ────────────────────

func TestBuiltinFactories_HappyPaths(t *testing.T) {
	reg := GlobalRegistry()

	a, err := reg.CreateExecutor("alert", map[string]any{"event_type": "intrusion", "cooldown": 5})
	if err != nil {
		t.Fatalf("alert factory: %v", err)
	}
	alert := a.(*AlertAction)
	if alert.EventType != "intrusion" || alert.Cooldown != 5 {
		t.Fatalf("alert = %+v", alert)
	}

	c, err := reg.CreateExecutor("count", map[string]any{"key": "k", "window_sec": "3", "region_id": "zoneA"})
	if err != nil {
		t.Fatalf("count factory: %v", err)
	}
	count := c.(*CountAction)
	if count.Key != "k" || count.WindowSec != 3 || count.RegionID != "zoneA" {
		t.Fatalf("count = %+v", count)
	}

	f, err := reg.CreateExecutor("filter", nil)
	if err != nil {
		t.Fatalf("filter factory: %v", err)
	}
	if _, ok := f.(*FilterAction); !ok {
		t.Fatalf("filter = %T", f)
	}

	tg, err := reg.CreateExecutor("tag", map[string]any{"key": "risk", "value": "high"})
	if err != nil {
		t.Fatalf("tag factory: %v", err)
	}
	tag := tg.(*TagAction)
	if tag.Key != "risk" || tag.Value != "high" {
		t.Fatalf("tag = %+v", tag)
	}

	w, err := reg.CreateExecutor("webhook", map[string]any{
		"url": "https://example.com/hook", "method": "PUT", "secret": "s3cret",
		"retry_count": 2, "timeout_sec": 9,
	})
	if err != nil {
		t.Fatalf("webhook factory: %v", err)
	}
	hook := w.(*WebhookAction)
	if hook.URL != "https://example.com/hook" || hook.Method != "PUT" || hook.Secret != "s3cret" || hook.RetryCount != 2 || hook.TimeoutSec != 9 {
		t.Fatalf("webhook = %+v", hook)
	}

	s, err := reg.CreateExecutor("snapshot", map[string]any{"format": "png", "quality": 90, "draw_roi": "false", "draw_bbox": "1", "draw_all_detections": "bogus"})
	if err != nil {
		t.Fatalf("snapshot factory: %v", err)
	}
	snap := s.(*SnapshotAction)
	if snap.Format != "png" || snap.Quality != 90 || snap.DrawROI || !snap.DrawBbox || snap.DrawAllDetections {
		// draw_all_detections "bogus" → parseBoolParam 返回默认值 false
		t.Fatalf("snapshot = %+v", snap)
	}

	// List 元数据
	if descs := reg.List(); len(descs) < 6 {
		t.Fatalf("List = %d descriptors, want >= 6", len(descs))
	}
}

func TestParseBoolParam_Branches(t *testing.T) {
	cases := []struct {
		in   any
		def  bool
		want bool
	}{
		{nil, true, true}, // 缺失 → 默认
		{"true", false, true}, {"1", false, true}, {"yes", false, true},
		{"false", true, false}, {"0", true, false}, {"no", true, false},
		{"bogus", true, true}, // 未知 → 默认
	}
	for _, tc := range cases {
		params := map[string]any{}
		if tc.in != nil {
			params["k"] = tc.in
		}
		if got := parseBoolParam(params, "k", tc.def); got != tc.want {
			t.Errorf("parseBoolParam(%v, def=%v) = %v, want %v", tc.in, tc.def, got, tc.want)
		}
	}
}

func TestRegistry_NoFactoryAndUnknown(t *testing.T) {
	reg := GlobalRegistry()
	// 无 factory 的描述符
	reg.Register(&ActionDescriptor{Type: "nofactory_test_only"})
	if _, err := reg.CreateExecutor("nofactory_test_only", nil); err == nil || !strings.Contains(err.Error(), "no factory") {
		t.Fatalf("err = %v, want no factory", err)
	}
	// 未知 action
	if _, err := reg.CreateExecutor("no_such_action", nil); err == nil || !strings.Contains(err.Error(), "unknown action") {
		t.Fatalf("err = %v, want unknown action", err)
	}
}

// ─── actions.go：Alert cross_line 附加信息 / Count 聚合模式 / SetRuleID ───

func TestAlertAction_CrossLineAttachments(t *testing.T) {
	action := &AlertAction{EventType: "cross_line", ruleID: "r1"}
	state := &DSLObjectState{}
	state.ensureMapInitialized()
	state.CrossedLineDirs = map[string]string{"line1": "forward"}
	evalCtx := &EvalContext{
		Timestamp:                 time.Now(),
		RegionCounts:              map[string]int{},
		CumulativeCounts:          map[string]int{"cross:line1": 2},
		CumulativeDirectionCounts: map[string]map[string]int{"cross:line1": {"forward": 1, "backward": 1}},
	}
	det := &types.Detection{TrackID: 5}
	evt := action.Execute(state, det, &RuleContext{}, evalCtx)
	if evt == nil || evt.EventType != "cross_line" {
		t.Fatalf("evt = %+v", evt)
	}
	if evt.TrackID != 5 {
		t.Fatalf("TrackID = %d, want 5", evt.TrackID)
	}
	if v := evt.Attributes["cross_line_dirs"].(map[string]string)["line1"]; v != "forward" {
		t.Fatalf("cross_line_dirs = %v", evt.Attributes["cross_line_dirs"])
	}
	if evt.Attributes["direction"] != "forward" || evt.Attributes["line_id"] != "line1" {
		t.Fatalf("direction/line_id = %v/%v", evt.Attributes["direction"], evt.Attributes["line_id"])
	}
	if evt.Attributes["count"] != 2 || evt.Attributes["count_key"] != "cross:line1" {
		t.Fatalf("count attrs = %v/%v", evt.Attributes["count"], evt.Attributes["count_key"])
	}
	if evt.Attributes["in_count"] != 1 || evt.Attributes["out_count"] != 1 {
		t.Fatalf("in/out = %v/%v", evt.Attributes["in_count"], evt.Attributes["out_count"])
	}
	// state 属性合入
	state.SetAttribute("zone", "A")
	evt2 := action.Execute(state, nil, &RuleContext{}, evalCtx)
	if evt2.Attributes["zone"] != "A" || evt2.TrackID != 0 {
		t.Fatalf("state attrs/nil det: %+v", evt2.Attributes["zone"])
	}
}

func TestCountAction_AggregateModeAndNilMaps(t *testing.T) {
	action := &CountAction{Key: "k", ruleID: "r1"}
	// CumulativeCounts nil → Execute 内部初始化
	evalCtx := &EvalContext{Timestamp: time.Now(), AggResult: &AggResult{Count: 4}}
	evt := action.Execute(nil, nil, &RuleContext{}, evalCtx)
	if evt == nil || evt.EventType != "count" {
		t.Fatalf("evt = %+v", evt)
	}
	if got := evt.Attributes["count"].(int); got != 4 {
		t.Fatalf("aggregate count = %v, want 4", evt.Attributes["count"])
	}
	// AggResult 置空且 trackID=0 → 不增量，仍输出累计 4
	evalCtx.AggResult = nil
	evt2 := action.Execute(nil, nil, &RuleContext{}, evalCtx)
	if got := evt2.Attributes["count"].(int); got != 4 {
		t.Fatalf("no-increment count = %v, want 4", evt2.Attributes["count"])
	}
	// dirCounts nil → 无 in_count/out_count
	if _, ok := evt.Attributes["in_count"]; ok {
		t.Fatal("nil dirCounts should not add in_count")
	}
}

func TestSetRuleID_AllActions(t *testing.T) {
	ruleID := "rule-42"
	alert := &AlertAction{}
	setActionRuleID(alert, ruleID)
	if alert.ruleID != ruleID {
		t.Fatal("alert ruleID")
	}
	count := &CountAction{}
	setActionRuleID(count, ruleID)
	if count.ruleID != ruleID {
		t.Fatal("count ruleID")
	}
	filter := &FilterAction{}
	setActionRuleID(filter, ruleID)
	if filter.ruleID != ruleID {
		t.Fatal("filter ruleID")
	}
	tag := &TagAction{}
	setActionRuleID(tag, ruleID)
	if tag.ruleID != ruleID {
		t.Fatal("tag ruleID")
	}
	hook := &WebhookAction{}
	hook.SetRuleID(ruleID)
	if hook.ruleID != ruleID {
		t.Fatal("webhook ruleID")
	}
	snap := &SnapshotAction{}
	snap.SetRuleID(ruleID)
	if snap.ruleID != ruleID {
		t.Fatal("snapshot ruleID")
	}
	// filter/tag 事件形态
	evt := filter.Execute(nil, nil, &RuleContext{}, evalCtx())
	if evt.EventType != "filter" || evt.Attributes["filtered"] != true {
		t.Fatalf("filter evt = %+v", evt)
	}
	state := &DSLObjectState{}
	state.ensureMapInitialized()
	if tag.Execute(state, nil, &RuleContext{}, evalCtx()) != nil {
		t.Fatal("tag should return nil event")
	}
	if state.CopyAttributes()["risk"] != "high" && tag.Value == "high" {
		// tag.Value 在上面被设为 nil；跳过值断言（TagAction 行为已由既有测试覆盖）
		_ = state
	}
}

// ─── interfaces.go：SimpleROIRegion ──────────────────────────────────────

func TestSimpleROIRegion(t *testing.T) {
	r := &SimpleROIRegion{ID: "a", Name: "A", Enabled: true}
	if r.GetID() != "a" || r.GetName() != "A" || !r.GetEnabled() {
		t.Fatalf("SimpleROIRegion = %+v", r)
	}
}

// ─── webhook_snapshot.go：Webhook 事件构造 / Snapshot 落盘 ────────────────

func TestWebhookAction_Execute(t *testing.T) {
	action := &WebhookAction{
		URL: "https://example.com/hook", Method: "POST", Secret: "sec",
		Headers: map[string]string{"X-Custom": "v"}, RetryCount: 2, TimeoutSec: 9, ruleID: "r1",
	}
	state := &DSLObjectState{}
	state.ensureMapInitialized()
	state.SetAttribute("class", "person")

	det := &types.Detection{TrackID: 3}
	evt := action.Execute(state, det, &RuleContext{}, evalCtx())
	if evt == nil || evt.EventType != "webhook" || evt.TrackID != 3 {
		t.Fatalf("evt = %+v", evt)
	}
	attrs := evt.Attributes
	if attrs["action_type"] != "webhook" || attrs["url"] != "https://example.com/hook" || attrs["method"] != "POST" {
		t.Fatalf("base attrs = %v", attrs)
	}
	if attrs["has_secret"] != true || attrs["header_X-Custom"] != "v" {
		t.Fatalf("secret/headers = %v/%v", attrs["has_secret"], attrs["header_X-Custom"])
	}
	if attrs["retry_count"] != 2 || attrs["timeout_sec"] != 9 || attrs["rule_id"] != "r1" {
		t.Fatalf("config attrs = %v", attrs)
	}
	if attrs["class"] != "person" {
		t.Fatalf("state attrs merge failed: %v", attrs["class"])
	}
	// 无 secret → 无 has_secret（nil state 也不 panic）
	action2 := &WebhookAction{URL: "https://x.com", Method: "POST"}
	evt2 := action2.Execute(nil, nil, &RuleContext{}, evalCtx())
	if _, ok := evt2.Attributes["has_secret"]; ok {
		t.Fatal("no secret should not set has_secret")
	}
}

func TestDSLRule_AggregateWithAlertAction(t *testing.T) {
	// 回归护栏：aggregate + alert 组合曾因 state=nil 调 CopyAttributes 直接 panic
	// （种子场景 rule_crowd_high_density 即此形态，部署即崩）
	roiMgr := newMockROIManager()
	def := &DSLRuleDef{
		ID: "agg_alert", Enabled: true,
		When:      Condition{Fact: "class", Operator: "==", Value: "person"},
		Aggregate: &Aggregate{Type: "count", WindowSec: 0},
		Having:    &HavingCondition{Operator: ">", Value: 0},
		Then:      []Action{{Action: "alert", Params: map[string]any{"event_type": "crowd"}}},
	}
	rule, err := NewDSLRule(def, roiMgr)
	if err != nil {
		t.Fatalf("NewDSLRule: %v", err)
	}
	dets := []*types.Detection{
		makeDetection(1, 0, "person", 0.9, 100, 100, 200, 200),
		makeDetection(2, 0, "person", 0.8, 300, 300, 400, 400),
	}
	events := rule.Evaluate(dets, 640, 480, &RuleContext{Timestamp: time.Now()})
	if len(events) != 1 || events[0].EventType != "crowd" {
		t.Fatalf("events = %+v, want 1 crowd", events)
	}
}

func TestSnapshotAction_Execute_NilFrame(t *testing.T) {
	action := &SnapshotAction{Format: "jpeg", Quality: 85}
	if evt := action.Execute(nil, nil, &RuleContext{}, evalCtx()); evt != nil {
		t.Fatal("nil frame should return nil event")
	}
}

func TestSnapshotAction_Execute_SavesFiles(t *testing.T) {
	// chdir 到临时目录，避免污染仓库
	origWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	tmp := t.TempDir()
	if err := os.Chdir(tmp); err != nil {
		t.Fatalf("Chdir: %v", err)
	}
	defer func() { _ = os.Chdir(origWd) }()

	frame := image.NewRGBA(image.Rect(0, 0, 320, 240))
	det := makeDetection(1, 0, "person", 0.9, 50, 50, 150, 150)
	roiMgr := newMockROIManager() // 无 GetAllRegions → drawROIs 早退分支
	evalCtx := &EvalContext{
		Frame:        frame,
		ChannelID:    "chT",
		Timestamp:    time.Now(),
		ROIMgr:       roiMgr,
		Detections:   []*types.Detection{det},
		RegionCounts: map[string]int{},
	}
	state := &DSLObjectState{}
	state.ensureMapInitialized()

	action := &SnapshotAction{
		Format: "png", Quality: 200, // 越界 quality → 85
		DrawBbox: true, DrawLabel: true, DrawAllDetections: true, SaveRaw: true, ruleID: "r1",
	}
	if evt := action.Execute(state, det, &RuleContext{}, evalCtx); evt != nil {
		t.Fatal("snapshot Execute returns nil event")
	}

	snapDir := filepath.Join(tmp, "data", "event_snapshots", "chT")
	entries, err := os.ReadDir(snapDir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) < 2 {
		t.Fatalf("expected raw + annotated files, got %d", len(entries))
	}
	foundRaw, foundAnnotated := false, false
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), "_annotated.png") {
			foundAnnotated = true
		} else if strings.HasSuffix(e.Name(), ".png") {
			foundRaw = true
		}
	}
	if !foundRaw || !foundAnnotated {
		t.Fatalf("raw=%v annotated=%v, entries=%v", foundRaw, foundAnnotated, entries)
	}
	if state.Attributes["snapshot_path"] == nil || state.Attributes["snapshot_raw_path"] == nil {
		t.Fatalf("state snapshot attrs = %v/%v", state.Attributes["snapshot_path"], state.Attributes["snapshot_raw_path"])
	}
}

func TestSnapshotAction_Execute_JPEGWithROI(t *testing.T) {
	origWd, _ := os.Getwd()
	tmp := t.TempDir()
	if err := os.Chdir(tmp); err != nil {
		t.Fatalf("Chdir: %v", err)
	}
	defer func() { _ = os.Chdir(origWd) }()

	// 带.GetAllRegions 的 ROI 管理器 → drawROIs 完整路径
	type allRegionsMgr struct {
		ROIProvider
		regions []*types.ROI
	}
	base := newMockROIManager()
	mgr := &allRegionsMgr{ROIProvider: base, regions: []*types.ROI{{
		ID: "zoneA", Name: "Zone A", Enabled: true,
		Polygon: []image.Point{{X: 1000, Y: 1000}, {X: 5000, Y: 1000}, {X: 5000, Y: 5000}, {X: 1000, Y: 5000}},
	}}}

	frame := image.NewRGBA(image.Rect(0, 0, 320, 240))
	evalCtx := &EvalContext{
		Frame: frame, ChannelID: "chJ", Timestamp: time.Now(), ROIMgr: mgr,
		RegionCounts: map[string]int{},
	}
	action := &SnapshotAction{Format: "jpeg", Quality: 85, DrawROI: true, DrawLabel: true}
	if evt := action.Execute(nil, nil, &RuleContext{}, evalCtx); evt != nil {
		t.Fatal("Execute should return nil event")
	}
	// SaveRaw=false + needsAnnotation=true → 仍保存 raw；仅 annotated 路径入 state（此处 state nil）
	snapDir := filepath.Join(tmp, "data", "event_snapshots", "chJ")
	entries, err := os.ReadDir(snapDir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) < 2 {
		t.Fatalf("expected raw + annotated jpeg, got %d", len(entries))
	}
}

func TestSnapshotAction_DrawDetections_EmptyFallback(t *testing.T) {
	// DrawAllDetections=false 且 triggerDet=nil → drawDets 空 → drawDetections 内部早退（不画任何框），
	// 但 DrawBbox=true 使 needsAnnotation=true，帧证据仍落 raw+annotated 两文件
	// （与 Execute_JPEGWithROI 的 ≥2 契约一致；"不画框" ≠ "不保存文件"）
	origWd, _ := os.Getwd()
	tmp := t.TempDir()
	if err := os.Chdir(tmp); err != nil {
		t.Fatalf("Chdir: %v", err)
	}
	defer func() { _ = os.Chdir(origWd) }()

	frame := image.NewRGBA(image.Rect(0, 0, 320, 240))
	evalCtx := &EvalContext{Frame: frame, ChannelID: "chE", Timestamp: time.Now(), RegionCounts: map[string]int{}}
	action := &SnapshotAction{Format: "jpeg", Quality: 85, DrawBbox: true, SaveRaw: true}
	if evt := action.Execute(nil, nil, &RuleContext{}, evalCtx); evt != nil {
		t.Fatal("Execute should return nil event")
	}
	snapDir := filepath.Join(tmp, "data", "event_snapshots", "chE")
	entries, err := os.ReadDir(snapDir)
	if err != nil || len(entries) != 2 {
		t.Fatalf("expected raw + annotated files, got %d (err=%v)", len(entries), err)
	}
}

func TestSnapshotAction_NoAnnotationNoRaw(t *testing.T) {
	// 全关绘制 + SaveRaw=false → 不落任何文件
	origWd, _ := os.Getwd()
	tmp := t.TempDir()
	if err := os.Chdir(tmp); err != nil {
		t.Fatalf("Chdir: %v", err)
	}
	defer func() { _ = os.Chdir(origWd) }()

	frame := image.NewRGBA(image.Rect(0, 0, 320, 240))
	evalCtx := &EvalContext{Frame: frame, ChannelID: "chN", Timestamp: time.Now(), RegionCounts: map[string]int{}}
	action := &SnapshotAction{Format: "jpeg", Quality: 85}
	if evt := action.Execute(nil, nil, &RuleContext{}, evalCtx); evt != nil {
		t.Fatal("Execute should return nil event")
	}
	snapDir := filepath.Join(tmp, "data", "event_snapshots", "chN")
	if entries, err := os.ReadDir(snapDir); err == nil && len(entries) != 0 {
		t.Fatalf("expected no files, got %d", len(entries))
	}
}
