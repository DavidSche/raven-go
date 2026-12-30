package events

import (
	"testing"
	"time"
)

// ─── ParsePriority ────────────────────────────────────

func TestParsePriority(t *testing.T) {
	tests := []struct {
		input string
		want  EventPriority
	}{
		{"low", PriorityLow},
		{"normal", PriorityNormal},
		{"high", PriorityHigh},
		{"critical", PriorityCritical},
		{"unknown", PriorityNormal}, // 未知字符串返回 Normal
		{"", PriorityNormal},        // 空字符串返回 Normal
		{"HIGH", PriorityNormal},    // 大小写敏感，非小写返回 Normal
	}
	for _, tc := range tests {
		t.Run(tc.input, func(t *testing.T) {
			got := ParsePriority(tc.input)
			if got != tc.want {
				t.Errorf("ParsePriority(%q) = %d, want %d", tc.input, got, tc.want)
			}
		})
	}
}

// ─── PriorityString ───────────────────────────────────

func TestPriorityString(t *testing.T) {
	tests := []struct {
		input EventPriority
		want  string
	}{
		{PriorityLow, "low"},
		{PriorityNormal, "normal"},
		{PriorityHigh, "high"},
		{PriorityCritical, "critical"},
		{EventPriority(99), "low"}, // 未知值返回 "low"
		{EventPriority(-1), "low"}, // 未知值返回 "low"
	}
	for _, tc := range tests {
		t.Run(tc.want, func(t *testing.T) {
			got := PriorityString(tc.input)
			if got != tc.want {
				t.Errorf("PriorityString(%d) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

// ─── ChannelFilter ────────────────────────────────────

func TestChannelFilter(t *testing.T) {
	f := ChannelFilter("ch1")

	if !f(&Event{ChannelID: "ch1"}) {
		t.Error("ChannelFilter should match ch1")
	}
	if f(&Event{ChannelID: "ch2"}) {
		t.Error("ChannelFilter should not match ch2")
	}
	if f(&Event{}) {
		t.Error("ChannelFilter should not match empty channel")
	}
}

// ─── ScenarioFilter ───────────────────────────────────

func TestScenarioFilter(t *testing.T) {
	f := ScenarioFilter("scenario1")

	if !f(&Event{ScenarioID: "scenario1"}) {
		t.Error("ScenarioFilter should match scenario1")
	}
	if f(&Event{ScenarioID: "scenario2"}) {
		t.Error("ScenarioFilter should not match scenario2")
	}
	if f(&Event{}) {
		t.Error("ScenarioFilter should not match empty scenario")
	}
}

// ─── TypeFilter ───────────────────────────────────────

func TestTypeFilter(t *testing.T) {
	f := TypeFilter(EventROIEnter, EventIntrusion)

	if !f(&Event{Type: EventROIEnter}) {
		t.Error("TypeFilter should match EventROIEnter")
	}
	if !f(&Event{Type: EventIntrusion}) {
		t.Error("TypeFilter should match EventIntrusion")
	}
	if f(&Event{Type: EventDwell}) {
		t.Error("TypeFilter should not match EventDwell")
	}
}

func TestTypeFilter_Empty(t *testing.T) {
	f := TypeFilter() // 无参数 — 不匹配任何事件

	if f(&Event{Type: EventROIEnter}) {
		t.Error("empty TypeFilter should not match any event")
	}
}

// ─── PriorityFilter ───────────────────────────────────

func TestPriorityFilter(t *testing.T) {
	f := PriorityFilter(PriorityHigh)

	if !f(&Event{Priority: PriorityHigh}) {
		t.Error("PriorityFilter(High) should match PriorityHigh")
	}
	if !f(&Event{Priority: PriorityCritical}) {
		t.Error("PriorityFilter(High) should match PriorityCritical (> High)")
	}
	if f(&Event{Priority: PriorityNormal}) {
		t.Error("PriorityFilter(High) should NOT match PriorityNormal")
	}
	if f(&Event{Priority: PriorityLow}) {
		t.Error("PriorityFilter(High) should NOT match PriorityLow")
	}
}

// ─── CompositeFilter ─────────────────────────────────

func TestCompositeFilter(t *testing.T) {
	f := CompositeFilter(
		ChannelFilter("ch1"),
		TypeFilter(EventROIEnter, EventIntrusion),
	)

	cases := []struct {
		name  string
		event *Event
		want  bool
	}{
		{"ch1 + roi_enter", &Event{ChannelID: "ch1", Type: EventROIEnter}, true},
		{"ch1 + intrusion", &Event{ChannelID: "ch1", Type: EventIntrusion}, true},
		{"ch2 + roi_enter", &Event{ChannelID: "ch2", Type: EventROIEnter}, false},
		{"ch1 + dwell", &Event{ChannelID: "ch1", Type: EventDwell}, false},
		{"ch2 + dwell", &Event{ChannelID: "ch2", Type: EventDwell}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := f(tc.event)
			if got != tc.want {
				t.Errorf("CompositeFilter(%s) = %v, want %v", tc.name, got, tc.want)
			}
		})
	}
}

func TestCompositeFilter_Empty(t *testing.T) {
	f := CompositeFilter() // 无过滤器 — 所有事件通过

	if !f(&Event{Type: EventROIEnter, ChannelID: "ch1"}) {
		t.Error("empty CompositeFilter should match all events")
	}
}

// ─── Event 结构 ───────────────────────────────────────

func TestEvent_Defaults(t *testing.T) {
	e := &Event{}
	if e.Priority != 0 {
		t.Errorf("expected default Priority=0 (PriorityLow), got %d", e.Priority)
	}
	if !e.Timestamp.IsZero() {
		t.Error("expected zero Timestamp by default")
	}
	if e.Attributes != nil {
		t.Errorf("expected nil Attributes by default")
	}
}

func TestEvent_TimestampPreserved(t *testing.T) {
	ts := time.Date(2026, 7, 22, 10, 0, 0, 0, time.UTC)
	e := &Event{Timestamp: ts}
	if !e.Timestamp.Equal(ts) {
		t.Errorf("expected Timestamp=%v, got %v", ts, e.Timestamp)
	}
}

func TestEvent_AllFields(t *testing.T) {
	ts := time.Now()
	e := &Event{
		Type:       EventIntrusion,
		ChannelID:  "ch1",
		ScenarioID: "scenario1",
		Timestamp:  ts,
		StreamPTS:  100 * time.Millisecond,
		Priority:   PriorityHigh,
		TrackID:    42,
		Duration:   5 * time.Second,
		Attributes: map[string]any{"key": "value"},
	}

	if e.Type != EventIntrusion {
		t.Errorf("Type mismatch")
	}
	if e.ChannelID != "ch1" {
		t.Errorf("ChannelID mismatch")
	}
	if e.ScenarioID != "scenario1" {
		t.Errorf("ScenarioID mismatch")
	}
	if e.Priority != PriorityHigh {
		t.Errorf("Priority mismatch")
	}
	if e.TrackID != 42 {
		t.Errorf("TrackID mismatch")
	}
	if e.Attributes["key"] != "value" {
		t.Errorf("Attributes mismatch")
	}
}

// ─── EventType 常量 ────────────────────────────────────

func TestEventType_Constants(t *testing.T) {
	if EventROIEnter != "roi_enter" {
		t.Errorf("EventROIEnter=%q, want \"roi_enter\"", EventROIEnter)
	}
	if EventROIExit != "roi_exit" {
		t.Errorf("EventROIExit=%q, want \"roi_exit\"", EventROIExit)
	}
	if EventIntrusion != "intrusion" {
		t.Errorf("EventIntrusion=%q", EventIntrusion)
	}
	if EventDwell != "dwell" {
		t.Errorf("EventDwell=%q", EventDwell)
	}
	if EventExclusion != "exclusion" {
		t.Errorf("EventExclusion=%q", EventExclusion)
	}
	if EventCrossLine != "cross_line" {
		t.Errorf("EventCrossLine=%q", EventCrossLine)
	}
	if EventLoitering != "loitering" {
		t.Errorf("EventLoitering=%q", EventLoitering)
	}
	if EventObjectCount != "count" {
		t.Errorf("EventObjectCount=%q", EventObjectCount)
	}
	if EventCustom != "custom" {
		t.Errorf("EventCustom=%q", EventCustom)
	}
}

// ─── EventPriority 常量 ────────────────────────────────

func TestEventPriority_Constants(t *testing.T) {
	if PriorityLow != 0 {
		t.Errorf("PriorityLow=%d, want 0", PriorityLow)
	}
	if PriorityNormal != 1 {
		t.Errorf("PriorityNormal=%d, want 1", PriorityNormal)
	}
	if PriorityHigh != 2 {
		t.Errorf("PriorityHigh=%d, want 2", PriorityHigh)
	}
	if PriorityCritical != 3 {
		t.Errorf("PriorityCritical=%d, want 3", PriorityCritical)
	}
}
