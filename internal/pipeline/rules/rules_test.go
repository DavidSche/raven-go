package rules

import (
	"image"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

// ─── 辅助函数 ─────────────────────────────────────────────────────────────

func testROI(id string, enabled bool, polygon []image.Point) *types.ROI {
	return &types.ROI{
		ID:      id,
		Enabled: enabled,
		Polygon: polygon,
	}
}

func testDetection(trackID int, classID int, className string, score float32, x1, y1, x2, y2 int) *types.Detection {
	return &types.Detection{
		TrackID:   trackID,
		ClassID:   classID,
		ClassName: className,
		Score:     score,
		Box:       image.Rect(x1, y1, x2, y2),
	}
}

func testRuleCtx(ts time.Time) *core.RuleContext {
	return &core.RuleContext{
		Timestamp: ts,
	}
}

var testPolygon = []image.Point{
	{X: 1000, Y: 1000},
	{X: 9000, Y: 1000},
	{X: 9000, Y: 9000},
	{X: 1000, Y: 9000},
}

// 1.5m x 1.5m ROI at 4K resolution
var detectionInROI = testDetection(1, 0, "person", 0.9, 2000, 2000, 3000, 3000)
var detectionOutsideROI = testDetection(2, 0, "person", 0.9, 0, 0, 100, 100)

// ─── IntrusionRule ────────────────────────────────────────────────────────

func TestIntrusionRule_New(t *testing.T) {
	r := NewIntrusionRule("test", testROI("roi1", true, testPolygon))
	if r.ID() != "test" {
		t.Errorf("ID() = %s, want test", r.ID())
	}
	if r.Type() != "intrusion" {
		t.Errorf("Type() = %s, want intrusion", r.Type())
	}
	if r.ShouldFilter() {
		t.Error("ShouldFilter should be false")
	}
}

func TestIntrusionRule_EnterRegion(t *testing.T) {
	r := NewIntrusionRule("intrusion_test", testROI("roi1", true, testPolygon))
	now := time.Now()

	events := r.Evaluate([]*types.Detection{detectionInROI}, 10000, 10000, testRuleCtx(now))
	if len(events) != 1 {
		t.Fatalf("expected 1 enter_region event, got %d", len(events))
	}
	if events[0].EventType != "enter_region" {
		t.Errorf("event type = %s, want enter_region", events[0].EventType)
	}
	if events[0].TrackID != 1 {
		t.Errorf("trackID = %d, want 1", events[0].TrackID)
	}
}

func TestIntrusionRule_NoEventForOutsideROI(t *testing.T) {
	r := NewIntrusionRule("intrusion_test", testROI("roi1", true, testPolygon))
	now := time.Now()

	events := r.Evaluate([]*types.Detection{detectionOutsideROI}, 10000, 10000, testRuleCtx(now))
	if len(events) != 0 {
		t.Errorf("expected 0 events for detection outside ROI, got %d", len(events))
	}
}

func TestIntrusionRule_LeaveRegion(t *testing.T) {
	r := NewIntrusionRule("intrusion_test", testROI("roi1", true, testPolygon))
	now := time.Now()

	// Enter ROI with TrackID=1
	detIn := testDetection(1, 0, "person", 0.9, 2000, 2000, 3000, 3000)
	events := r.Evaluate([]*types.Detection{detIn}, 10000, 10000, testRuleCtx(now))
	if len(events) != 1 {
		t.Fatalf("expected 1 enter event, got %d", len(events))
	}

	// Leave ROI — same TrackID=1, different position outside
	detOut := testDetection(1, 0, "person", 0.9, 0, 0, 100, 100)
	events = r.Evaluate([]*types.Detection{detOut}, 10000, 10000, testRuleCtx(now.Add(100*time.Millisecond)))
	if len(events) != 1 {
		t.Fatalf("expected 1 leave_region event, got %d", len(events))
	}
	if events[0].EventType != "leave_region" {
		t.Errorf("event type = %s, want leave_region", events[0].EventType)
	}
}

func TestIntrusionRule_DwellAfterInterval(t *testing.T) {
	r := NewIntrusionRule("intrusion_test", testROI("roi1", true, testPolygon))
	now := time.Now()

	// Enter ROI
	r.Evaluate([]*types.Detection{detectionInROI}, 10000, 10000, testRuleCtx(now))

	// Stay in ROI past dwell interval (3s default)
	events := r.Evaluate([]*types.Detection{detectionInROI}, 10000, 10000, testRuleCtx(now.Add(4*time.Second)))
	if len(events) == 0 {
		t.Fatal("expected at least one event after dwell interval")
	}
	// Should include intrusion event (cooldown=5s, so no intrusion yet)
	foundDwell := false
	for _, evt := range events {
		if evt.EventType == "dwell" {
			foundDwell = true
			break
		}
	}
	if !foundDwell {
		t.Error("expected dwell event after dwell interval")
	}
}

func TestIntrusionRule_DisabledROI(t *testing.T) {
	r := NewIntrusionRule("intrusion_test", testROI("roi1", false, testPolygon))
	now := time.Now()

	events := r.Evaluate([]*types.Detection{detectionInROI}, 10000, 10000, testRuleCtx(now))
	if len(events) != 0 {
		t.Errorf("expected 0 events for disabled ROI, got %d", len(events))
	}
}

func TestIntrusionRule_Cleanup(t *testing.T) {
	r := NewIntrusionRule("intrusion_test", testROI("roi1", true, testPolygon))
	now := time.Now()

	r.Evaluate([]*types.Detection{detectionInROI}, 10000, 10000, testRuleCtx(now))

	if len(r.states) != 1 {
		t.Fatalf("expected 1 state after enter, got %d", len(r.states))
	}

	// Cleanup after 3s (>2s TTL)
	r.Cleanup(now.Add(3 * time.Second))
	if len(r.states) != 0 {
		t.Errorf("expected 0 states after cleanup, got %d", len(r.states))
	}
}

// ─── LoiteringRule ────────────────────────────────────────────────────────

func TestLoiteringRule_New(t *testing.T) {
	r := NewLoiteringRule("loiter_test", testROI("roi1", true, testPolygon), 5*time.Second)
	if r.ID() != "loiter_test" {
		t.Errorf("ID() = %s, want loiter_test", r.ID())
	}
	if r.Type() != "loitering" {
		t.Errorf("Type() = %s, want loitering", r.Type())
	}
}

func TestLoiteringRule_TriggersAfterThreshold(t *testing.T) {
	r := NewLoiteringRule("loiter_test", testROI("roi1", true, testPolygon), 3*time.Second)
	now := time.Now()

	// Enter and stay inside
	r.Evaluate([]*types.Detection{detectionInROI}, 10000, 10000, testRuleCtx(now))

	// Still inside after 4s (>3s threshold)
	events := r.Evaluate([]*types.Detection{detectionInROI}, 10000, 10000, testRuleCtx(now.Add(4*time.Second)))
	if len(events) != 1 {
		t.Fatalf("expected 1 loitering event, got %d", len(events))
	}
	if events[0].EventType != "loitering" {
		t.Errorf("event type = %s, want loitering", events[0].EventType)
	}
	if events[0].Duration < 3*time.Second {
		t.Errorf("duration = %v, should be >= 3s", events[0].Duration)
	}
}

func TestLoiteringRule_NoEventBeforeThreshold(t *testing.T) {
	r := NewLoiteringRule("loiter_test", testROI("roi1", true, testPolygon), 10*time.Second)
	now := time.Now()

	r.Evaluate([]*types.Detection{detectionInROI}, 10000, 10000, testRuleCtx(now))

	events := r.Evaluate([]*types.Detection{detectionInROI}, 10000, 10000, testRuleCtx(now.Add(2*time.Second)))
	if len(events) != 0 {
		t.Errorf("expected 0 events before loitering threshold, got %d", len(events))
	}
}

// ─── CountRule ────────────────────────────────────────────────────────────

func TestCountRule_New(t *testing.T) {
	r := NewCountRule("count_test", testROI("roi1", true, testPolygon))
	if r.ID() != "count_test" {
		t.Errorf("ID() = %s, want count_test", r.ID())
	}
	if r.Type() != "count" {
		t.Errorf("Type() = %s, want count", r.Type())
	}
}

func TestCountRule_CountsInsideROI(t *testing.T) {
	r := NewCountRule("count_test", testROI("roi1", true, testPolygon))
	now := time.Now()

	// Two detections inside ROI
	dets := []*types.Detection{
		testDetection(1, 0, "person", 0.9, 2000, 2000, 3000, 3000),
		testDetection(2, 0, "person", 0.9, 4000, 4000, 5000, 5000),
	}

	events := r.Evaluate(dets, 10000, 10000, testRuleCtx(now))
	if len(events) != 1 {
		t.Fatalf("expected 1 count event, got %d", len(events))
	}
	if events[0].EventType != "count" {
		t.Errorf("event type = %s, want count", events[0].EventType)
	}
	count, ok := events[0].Attributes["count"].(int)
	if !ok || count != 2 {
		t.Errorf("count = %v, want 2", events[0].Attributes["count"])
	}
}

func TestCountRule_NoDetectionsOutsideROI(t *testing.T) {
	r := NewCountRule("count_test", testROI("roi1", true, testPolygon))
	now := time.Now()

	events := r.Evaluate([]*types.Detection{detectionOutsideROI}, 10000, 10000, testRuleCtx(now))
	if len(events) != 0 {
		t.Errorf("expected 0 events for detection outside ROI, got %d", len(events))
	}
}

// ─── BlacklistRule ────────────────────────────────────────────────────────

func TestBlacklistRule_New(t *testing.T) {
	r := NewBlacklistRule("blacklist_test", testROI("roi1", true, testPolygon))
	if r.ID() != "blacklist_test" {
		t.Errorf("ID() = %s, want blacklist_test", r.ID())
	}
	if r.Type() != "blacklist" {
		t.Errorf("Type() = %s, want blacklist", r.Type())
	}
	if !r.ShouldFilter() {
		t.Error("ShouldFilter should be true for blacklist")
	}
}

func TestBlacklistRule_TriggersInsideROI(t *testing.T) {
	r := NewBlacklistRule("blacklist_test", testROI("roi1", true, testPolygon))
	now := time.Now()

	events := r.Evaluate([]*types.Detection{detectionInROI}, 10000, 10000, testRuleCtx(now))
	if len(events) != 1 {
		t.Fatalf("expected 1 blacklist event, got %d", len(events))
	}
	if events[0].EventType != "blacklist" {
		t.Errorf("event type = %s, want blacklist", events[0].EventType)
	}
	if events[0].TrackID != 1 {
		t.Errorf("trackID = %d, want 1", events[0].TrackID)
	}
}

func TestBlacklistRule_InROIConsecutiveFrames(t *testing.T) {
	r := NewBlacklistRule("blacklist_test", testROI("roi1", true, testPolygon))
	now := time.Now()

	// Each frame with detection inside ROI should trigger an event
	events1 := r.Evaluate([]*types.Detection{detectionInROI}, 10000, 10000, testRuleCtx(now))
	if len(events1) != 1 {
		t.Errorf("frame 1: expected 1 event, got %d", len(events1))
	}

	events2 := r.Evaluate([]*types.Detection{detectionInROI}, 10000, 10000, testRuleCtx(now.Add(100*time.Millisecond)))
	if len(events2) != 1 {
		t.Errorf("frame 2: expected 1 event (blacklist fires every frame), got %d", len(events2))
	}
}

// ─── ProximityRule ────────────────────────────────────────────────────────

func TestProximityRule_New(t *testing.T) {
	r := NewProximityRule("prox_test", testROI("roi1", true, testPolygon), 50, "", 5*time.Second)
	if r.ID() != "prox_test" {
		t.Errorf("ID() = %s, want prox_test", r.ID())
	}
	if r.Type() != "proximity_threshold" {
		t.Errorf("Type() = %s, want proximity_threshold", r.Type())
	}
}

func TestProximityRule_TriggersOnThresholdExceeded(t *testing.T) {
	r := NewProximityRule("prox_test", nil, 50, "", 10*time.Second)
	now := time.Now()

	det := testDetection(1, 0, "person", 0.9, 0, 0, 50, 50)
	det.Attributes = map[string]any{"proximity_pct": 75}

	events := r.Evaluate([]*types.Detection{det}, 10000, 10000, testRuleCtx(now))
	if len(events) != 1 {
		t.Fatalf("expected 1 proximity event, got %d", len(events))
	}
	if events[0].EventType != "proximity_threshold" {
		t.Errorf("event type = %s, want proximity_threshold", events[0].EventType)
	}
	if events[0].Attributes["direction"] != "enter" {
		t.Errorf("direction = %v, want enter", events[0].Attributes["direction"])
	}
}

func TestProximityRule_BelowThreshold(t *testing.T) {
	r := NewProximityRule("prox_test", nil, 50, "", 10*time.Second)
	now := time.Now()

	det := testDetection(1, 0, "person", 0.9, 0, 0, 50, 50)
	det.Attributes = map[string]any{"proximity_pct": 30}

	events := r.Evaluate([]*types.Detection{det}, 10000, 10000, testRuleCtx(now))
	if len(events) != 0 {
		t.Errorf("expected 0 events below threshold, got %d", len(events))
	}
}

func TestProximityRule_ExitAfterThreshold(t *testing.T) {
	r := NewProximityRule("prox_test", nil, 50, "", 10*time.Second)
	now := time.Now()

	det := testDetection(1, 0, "person", 0.9, 0, 0, 50, 50)

	// Enter: above threshold
	detAbove := *det
	detAbove.Attributes = map[string]any{"proximity_pct": 75}
	r.Evaluate([]*types.Detection{&detAbove}, 10000, 10000, testRuleCtx(now))

	// Exit: below threshold
	detBelow := *det
	detBelow.Attributes = map[string]any{"proximity_pct": 30}
	events := r.Evaluate([]*types.Detection{&detBelow}, 10000, 10000, testRuleCtx(now.Add(100*time.Millisecond)))
	if len(events) != 1 {
		t.Fatalf("expected 1 exit event, got %d", len(events))
	}
	if events[0].Attributes["direction"] != "exit" {
		t.Errorf("direction = %v, want exit", events[0].Attributes["direction"])
	}
}

func TestProximityRule_ClassFilter(t *testing.T) {
	r := NewProximityRule("prox_test", nil, 50, "car", 10*time.Second)
	now := time.Now()

	// Person should be filtered out
	det := testDetection(1, 1, "person", 0.9, 0, 0, 50, 50)
	det.Attributes = map[string]any{"proximity_pct": 75}

	events := r.Evaluate([]*types.Detection{det}, 10000, 10000, testRuleCtx(now))
	if len(events) != 0 {
		t.Errorf("expected 0 events for non-matching class, got %d", len(events))
	}

	// Car should trigger
	det2 := testDetection(2, 2, "car", 0.9, 0, 0, 50, 50)
	det2.Attributes = map[string]any{"proximity_pct": 75}
	events2 := r.Evaluate([]*types.Detection{det2}, 10000, 10000, testRuleCtx(now))
	if len(events2) != 1 {
		t.Errorf("expected 1 event for matching class, got %d", len(events2))
	}
}

func TestProximityRule_NoAttribute(t *testing.T) {
	r := NewProximityRule("prox_test", nil, 50, "", 10*time.Second)
	now := time.Now()

	det := testDetection(1, 0, "person", 0.9, 0, 0, 50, 50)
	// No proximity_pct attribute

	events := r.Evaluate([]*types.Detection{det}, 10000, 10000, testRuleCtx(now))
	if len(events) != 0 {
		t.Errorf("expected 0 events when no proximity_pct attr, got %d", len(events))
	}
}

func TestProximityRule_SustainedAfterCooldown(t *testing.T) {
	r := NewProximityRule("prox_test", nil, 50, "", 2*time.Second)
	now := time.Now()

	det := testDetection(1, 0, "person", 0.9, 0, 0, 50, 50)
	det.Attributes = map[string]any{"proximity_pct": 75}

	// Enter
	r.Evaluate([]*types.Detection{det}, 10000, 10000, testRuleCtx(now))

	// Stay above threshold past cooldown
	events := r.Evaluate([]*types.Detection{det}, 10000, 10000, testRuleCtx(now.Add(3*time.Second)))
	if len(events) != 1 {
		t.Fatalf("expected 1 sustained event after cooldown, got %d", len(events))
	}
	if events[0].Attributes["direction"] != "sustained" {
		t.Errorf("direction = %v, want sustained", events[0].Attributes["direction"])
	}
}

// ─── getProximityPct ──────────────────────────────────────────────────────

func TestGetProximityPct(t *testing.T) {
	// int
	det := testDetection(1, 0, "person", 0.9, 0, 0, 50, 50)
	det.Attributes = map[string]any{"proximity_pct": 75}
	pct, ok := getProximityPct(det)
	if !ok || pct != 75 {
		t.Errorf("getProximityPct(int) = (%d, %v), want (75, true)", pct, ok)
	}

	// float64
	det.Attributes = map[string]any{"proximity_pct": 75.5}
	pct, ok = getProximityPct(det)
	if !ok || pct != 75 {
		t.Errorf("getProximityPct(float64) = (%d, %v), want (75, true)", pct, ok)
	}

	// no attribute
	delete(det.Attributes, "proximity_pct")
	_, ok = getProximityPct(det)
	if ok {
		t.Error("getProximityPct without attribute should return false")
	}
}

// ─── 补充测试：cooldown / cleanup / 边界场景 ────────────────────────────────

// IntrusionRule cooldown: intrusion 事件应在 cooldown(5s) 后触发，cooldown 内不重复
func TestIntrusionRule_Cooldown(t *testing.T) {
	r := NewIntrusionRule("intrusion_test", testROI("roi1", true, testPolygon))
	now := time.Now()

	// 进入 ROI → enter_region
	r.Evaluate([]*types.Detection{detectionInROI}, 10000, 10000, testRuleCtx(now))

	// 在 ROI 内停留 2s（< 5s cooldown），不应有 intrusion 事件
	events := r.Evaluate([]*types.Detection{detectionInROI}, 10000, 10000, testRuleCtx(now.Add(2*time.Second)))
	foundIntrusion := false
	for _, evt := range events {
		if evt.EventType == "intrusion" {
			foundIntrusion = true
		}
	}
	if foundIntrusion {
		t.Error("should not trigger intrusion within cooldown period")
	}

	// 在 ROI 内停留 6s（>= 5s cooldown），应有 intrusion 事件
	events = r.Evaluate([]*types.Detection{detectionInROI}, 10000, 10000, testRuleCtx(now.Add(6*time.Second)))
	foundIntrusion = false
	for _, evt := range events {
		if evt.EventType == "intrusion" {
			foundIntrusion = true
		}
	}
	if !foundIntrusion {
		t.Error("should trigger intrusion after cooldown period")
	}
}

// IntrusionRule 离开后重新进入应再次触发 enter_region
func TestIntrusionRule_ReenterAfterLeave(t *testing.T) {
	r := NewIntrusionRule("intrusion_test", testROI("roi1", true, testPolygon))
	now := time.Now()

	// 进入
	events := r.Evaluate([]*types.Detection{detectionInROI}, 10000, 10000, testRuleCtx(now))
	if len(events) != 1 || events[0].EventType != "enter_region" {
		t.Fatalf("first enter: expected 1 enter_region, got %v", events)
	}

	// 离开
	detOut := testDetection(1, 0, "person", 0.9, 0, 0, 100, 100)
	events = r.Evaluate([]*types.Detection{detOut}, 10000, 10000, testRuleCtx(now.Add(100*time.Millisecond)))
	if len(events) != 1 || events[0].EventType != "leave_region" {
		t.Fatalf("leave: expected 1 leave_region, got %v", events)
	}

	// 重新进入
	events = r.Evaluate([]*types.Detection{detectionInROI}, 10000, 10000, testRuleCtx(now.Add(200*time.Millisecond)))
	if len(events) != 1 || events[0].EventType != "enter_region" {
		t.Fatalf("re-enter: expected 1 enter_region, got %v", events)
	}
}

// LoiteringRule cleanup 清理过期 state
func TestLoiteringRule_Cleanup(t *testing.T) {
	r := NewLoiteringRule("loiter_test", testROI("roi1", true, testPolygon), 5*time.Second)
	now := time.Now()

	r.Evaluate([]*types.Detection{detectionInROI}, 10000, 10000, testRuleCtx(now))
	if len(r.states) != 1 {
		t.Fatalf("expected 1 state, got %d", len(r.states))
	}

	// 3s 后清理（>2s TTL）
	r.Cleanup(now.Add(3 * time.Second))
	if len(r.states) != 0 {
		t.Errorf("expected 0 states after cleanup, got %d", len(r.states))
	}
}

// CountRule 混合内外检测，count 仅计算 ROI 内的
func TestCountRule_MixedDetections(t *testing.T) {
	r := NewCountRule("count_test", testROI("roi1", true, testPolygon))
	now := time.Now()

	dets := []*types.Detection{
		testDetection(1, 0, "person", 0.9, 2000, 2000, 3000, 3000), // inside
		testDetection(2, 0, "person", 0.9, 4000, 4000, 5000, 5000), // inside
		testDetection(3, 0, "person", 0.9, 0, 0, 100, 100),         // outside
	}

	events := r.Evaluate(dets, 10000, 10000, testRuleCtx(now))
	if len(events) != 1 {
		t.Fatalf("expected 1 count event, got %d", len(events))
	}
	count, ok := events[0].Attributes["count"].(int)
	if !ok || count != 2 {
		t.Errorf("count = %v, want 2 (only inside detections)", events[0].Attributes["count"])
	}
}

// CountRule cleanup 清理过期 state 后 count 归零
func TestCountRule_Cleanup(t *testing.T) {
	r := NewCountRule("count_test", testROI("roi1", true, testPolygon))
	now := time.Now()

	r.Evaluate([]*types.Detection{detectionInROI}, 10000, 10000, testRuleCtx(now))
	if len(r.states) != 1 {
		t.Fatalf("expected 1 state, got %d", len(r.states))
	}

	r.Cleanup(now.Add(3 * time.Second))
	if len(r.states) != 0 {
		t.Errorf("expected 0 states after cleanup, got %d", len(r.states))
	}

	// 清理后无检测时不应产生 count 事件
	events := r.Evaluate([]*types.Detection{}, 10000, 10000, testRuleCtx(now.Add(3*time.Second)))
	if len(events) != 0 {
		t.Errorf("expected 0 events after cleanup with no detections, got %d", len(events))
	}
}

// BlacklistRule ROI 外检测不触发
func TestBlacklistRule_NoEventOutsideROI(t *testing.T) {
	r := NewBlacklistRule("blacklist_test", testROI("roi1", true, testPolygon))
	now := time.Now()

	events := r.Evaluate([]*types.Detection{detectionOutsideROI}, 10000, 10000, testRuleCtx(now))
	if len(events) != 0 {
		t.Errorf("expected 0 events for detection outside ROI, got %d", len(events))
	}
}

// BlacklistRule cleanup 清理过期 state
func TestBlacklistRule_Cleanup(t *testing.T) {
	r := NewBlacklistRule("blacklist_test", testROI("roi1", true, testPolygon))
	now := time.Now()

	r.Evaluate([]*types.Detection{detectionInROI}, 10000, 10000, testRuleCtx(now))
	if len(r.states) != 1 {
		t.Fatalf("expected 1 state, got %d", len(r.states))
	}

	r.Cleanup(now.Add(3 * time.Second))
	if len(r.states) != 0 {
		t.Errorf("expected 0 states after cleanup, got %d", len(r.states))
	}
}

// ─── 辅助函数测试 ─────────────────────────────────────────────────────────

func TestIsDetectionInROI_NilROI(t *testing.T) {
	det := testDetection(1, 0, "person", 0.9, 2000, 2000, 3000, 3000)
	if IsDetectionInROI(det, nil, 10000, 10000) {
		t.Error("IsDetectionInROI with nil ROI should return false")
	}
}

func TestIsDetectionInROI_ShortPolygon(t *testing.T) {
	det := testDetection(1, 0, "person", 0.9, 2000, 2000, 3000, 3000)
	shortROI := testROI("roi1", true, []image.Point{{X: 1000, Y: 1000}, {X: 9000, Y: 9000}})
	if IsDetectionInROI(det, shortROI, 10000, 10000) {
		t.Error("IsDetectionInROI with <3 polygon points should return false")
	}
}

func TestIsDetectionInROI_BoundaryCenter(t *testing.T) {
	// 检测中心恰在 ROI 中心
	det := testDetection(1, 0, "person", 0.9, 4500, 4500, 5500, 5500)
	if !IsDetectionInROI(det, testROI("roi1", true, testPolygon), 10000, 10000) {
		t.Error("detection centered in ROI should be inside")
	}
}

func TestHashROI_Deterministic(t *testing.T) {
	h1 := HashROI("roi_abc")
	h2 := HashROI("roi_abc")
	if h1 != h2 {
		t.Errorf("HashROI not deterministic: %d != %d", h1, h2)
	}

	// 不同 ID 应产生不同 hash（极大概率）
	h3 := HashROI("roi_xyz")
	if h1 == h3 {
		t.Error("different IDs should produce different hashes (unlikely collision)")
	}
}

func TestHashROI_NonNegative(t *testing.T) {
	// 任何字符串的 hash 都应非负
	for _, id := range []string{"", "a", "roi_1", "test-with-dash", "中文ID"} {
		h := HashROI(id)
		if h < 0 {
			t.Errorf("HashROI(%q) = %d, should be non-negative", id, h)
		}
	}
}
