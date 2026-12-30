package core

import (
	"errors"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/pkg/events"
)

var assertAnError = errors.New("assertion error for test")

func TestNewPipelineContext(t *testing.T) {
	ctx := NewPipelineContext()
	if ctx == nil {
		t.Fatal("NewPipelineContext returned nil")
	}
	if ctx.Events == nil {
		t.Error("Events should be initialized, not nil")
	}
	if ctx.Errors == nil {
		t.Error("Errors should be initialized, not nil")
	}
	if ctx.Trace == nil {
		t.Error("Trace should be initialized, not nil")
	}
	if ctx.StageData == nil {
		t.Error("StageData should be initialized, not nil")
	}
	if ctx.TrackerCtx == nil {
		t.Error("TrackerCtx should be initialized, not nil")
	}
	if ctx.TrackerCtx.TrackIDVersion == nil {
		t.Error("TrackerCtx.TrackIDVersion should be initialized, not nil")
	}
}

func TestPipelineContext_AddEvent(t *testing.T) {
	ctx := NewPipelineContext()
	evt := &events.Event{Type: "test_event", Priority: events.PriorityHigh}
	ctx.AddEvent(evt)

	if len(ctx.Events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(ctx.Events))
	}
	if ctx.Events[0] != evt {
		t.Error("event pointer mismatch")
	}
	if ctx.Events[0].Type != "test_event" {
		t.Errorf("event type = %q, want %q", ctx.Events[0].Type, "test_event")
	}
}

func TestPipelineContext_AddEvent_Multiple(t *testing.T) {
	ctx := NewPipelineContext()
	ctx.AddEvent(&events.Event{Type: "a"})
	ctx.AddEvent(&events.Event{Type: "b"})
	ctx.AddEvent(&events.Event{Type: "c"})

	if len(ctx.Events) != 3 {
		t.Fatalf("expected 3 events, got %d", len(ctx.Events))
	}
}

func TestPipelineContext_AddError(t *testing.T) {
	ctx := NewPipelineContext()
	err := errors.New("test error")
	ctx.AddError(err)

	if len(ctx.Errors) != 1 {
		t.Fatalf("expected 1 error, got %d", len(ctx.Errors))
	}
	if ctx.Errors[0] != err {
		t.Error("error pointer mismatch")
	}
}

func TestPipelineContext_AddError_Multiple(t *testing.T) {
	ctx := NewPipelineContext()
	ctx.AddError(errors.New("err1"))
	ctx.AddError(errors.New("err2"))

	if len(ctx.Errors) != 2 {
		t.Fatalf("expected 2 errors, got %d", len(ctx.Errors))
	}
}

func TestPipelineContext_HasErrors(t *testing.T) {
	t.Run("no errors", func(t *testing.T) {
		ctx := NewPipelineContext()
		if ctx.HasErrors() {
			t.Error("expected HasErrors() = false for fresh context")
		}
	})

	t.Run("one error", func(t *testing.T) {
		ctx := NewPipelineContext()
		ctx.AddError(assertAnError)
		if !ctx.HasErrors() {
			t.Error("expected HasErrors() = true after AddError")
		}
	})

	t.Run("after clearing errors", func(t *testing.T) {
		ctx := NewPipelineContext()
		ctx.AddError(assertAnError)
		ctx.Errors = ctx.Errors[:0] // simulate clearing
		if ctx.HasErrors() {
			t.Error("expected HasErrors() = false after clearing errors")
		}
	})
}

func TestGetStageData(t *testing.T) {
	type TestData struct {
		Value int
	}
	ctx := NewPipelineContext()
	data := &TestData{Value: 42}
	SetStageData[TestData](ctx, "my_stage", data)

	got := GetStageData[TestData](ctx, "my_stage")
	if got == nil {
		t.Fatal("GetStageData returned nil for existing key")
	}
	if got.Value != 42 {
		t.Errorf("Value = %d, want 42", got.Value)
	}
}

func TestGetStageData_NonExistent(t *testing.T) {
	ctx := NewPipelineContext()
	got := GetStageData[int](ctx, "nonexistent")
	if got != nil {
		t.Errorf("expected nil for nonexistent key, got %v", got)
	}
}

func TestGetStageData_TypeMismatch(t *testing.T) {
	ctx := NewPipelineContext()
	notInt := "not an int"
	SetStageData[string](ctx, "key", &notInt)

	got := GetStageData[int](ctx, "key")
	if got != nil {
		t.Errorf("expected nil for type mismatch, got %v", got)
	}
}

func TestGetStageData_DifferentTypes(t *testing.T) {
	type A struct{ X int }
	type B struct{ Y string }

	ctx := NewPipelineContext()
	SetStageData[A](ctx, "a", &A{X: 10})
	SetStageData[B](ctx, "b", &B{Y: "hello"})

	aVal := GetStageData[A](ctx, "a")
	if aVal == nil || aVal.X != 10 {
		t.Errorf("Get A = %+v, want {X:10}", aVal)
	}
	bVal := GetStageData[B](ctx, "b")
	if bVal == nil || bVal.Y != "hello" {
		t.Errorf("Get B = %+v, want {Y:hello}", bVal)
	}
}

func TestSetStageData_Overwrite(t *testing.T) {
	ctx := NewPipelineContext()
	first, second := "first", "second"
	SetStageData[string](ctx, "key", &first)
	SetStageData[string](ctx, "key", &second)

	got := GetStageData[string](ctx, "key")
	if got == nil || *got != "second" {
		t.Errorf("got %v, want 'second'", got)
	}
}

func TestSetStageData_NilValue(t *testing.T) {
	ctx := NewPipelineContext()
	SetStageData[*int](ctx, "key", nil)

	got := GetStageData[*int](ctx, "key")
	if got != nil {
		t.Errorf("expected nil, got %v", got)
	}
}

func TestPipelineContext_RecordTrace(t *testing.T) {
	ctx := NewPipelineContext()
	start := time.Now()
	ctx.RecordTrace("stage1", start, 10*time.Millisecond, nil, false)
	ctx.RecordTrace("stage2", start, 20*time.Millisecond, assertAnError, false)
	ctx.RecordTrace("stage3", start, 5*time.Millisecond, nil, true)

	if len(ctx.Trace) != 3 {
		t.Fatalf("expected 3 traces, got %d", len(ctx.Trace))
	}

	// Check stage1 (success)
	if ctx.Trace[0].StageName != "stage1" || ctx.Trace[0].Duration != 10*time.Millisecond || ctx.Trace[0].Error != nil || ctx.Trace[0].Skipped {
		t.Errorf("unexpected trace[0]: %+v", ctx.Trace[0])
	}
	// Check stage2 (error)
	if ctx.Trace[1].StageName != "stage2" || ctx.Trace[1].Duration != 20*time.Millisecond || ctx.Trace[1].Error != assertAnError || ctx.Trace[1].Skipped {
		t.Errorf("unexpected trace[1]: %+v", ctx.Trace[1])
	}
	// Check stage3 (skipped)
	if ctx.Trace[2].StageName != "stage3" || ctx.Trace[2].Duration != 5*time.Millisecond || ctx.Trace[2].Error != nil || !ctx.Trace[2].Skipped {
		t.Errorf("unexpected trace[2]: %+v", ctx.Trace[2])
	}
}

func TestPipelineContext_TraceSummary(t *testing.T) {
	t.Run("no trace", func(t *testing.T) {
		ctx := NewPipelineContext()
		summary := ctx.TraceSummary()
		if summary != "no trace" {
			t.Errorf("expected 'no trace', got %q", summary)
		}
	})

	t.Run("single trace", func(t *testing.T) {
		ctx := NewPipelineContext()
		start := time.Now()
		ctx.RecordTrace("single", start, 5*time.Millisecond, nil, false)
		summary := ctx.TraceSummary()
		if !contains(summary, "single") || !contains(summary, "stages=1") {
			t.Errorf("unexpected summary: %q", summary)
		}
	})

	t.Run("mixed traces with skip and error", func(t *testing.T) {
		ctx := NewPipelineContext()
		start := time.Now()
		ctx.RecordTrace("a", start, 10*time.Millisecond, nil, false)
		ctx.RecordTrace("b", start, 0, nil, true)
		ctx.RecordTrace("c", start, 5*time.Millisecond, assertAnError, false)

		summary := ctx.TraceSummary()
		if !contains(summary, "stages=3") {
			t.Errorf("expected stages=3, got: %s", summary)
		}
		if !contains(summary, "skipped=1") {
			t.Errorf("expected skipped=1, got: %s", summary)
		}
		if !contains(summary, "errors=0") {
			t.Errorf("expected errors=0 (RecordTrace stores error in trace, not ctx.Errors), got: %s", summary)
		}
		if !contains(summary, "a:") || !contains(summary, "b:skip") || !contains(summary, "(err)") {
			t.Errorf("expected stage details with skip/err markers, got: %s", summary)
		}
	})
}

func TestPipelineContext_AddNilEvent(t *testing.T) {
	ctx := NewPipelineContext()
	ctx.AddEvent(nil)
	if len(ctx.Events) != 1 {
		t.Errorf("expected 1 event (nil is valid), got %d", len(ctx.Events))
	}
	if ctx.Events[0] != nil {
		t.Error("expected nil event")
	}
}
