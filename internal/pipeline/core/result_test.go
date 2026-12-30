package core

import (
	"image"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/pkg/events"
	"github.com/DavidSche/raven-go/pkg/types"
)

func newTestPipelineContext() *PipelineContext {
	return &PipelineContext{
		ChannelID:      "test-channel",
		FrameID:        42,
		StreamPTS:      100 * time.Millisecond,
		FrameWidth:     1920,
		FrameHeight:    1080,
		FrameImage:     image.NewRGBA(image.Rect(0, 0, 100, 100)),
		Timestamp:      time.Date(2026, 7, 24, 12, 0, 0, 0, time.UTC),
		Detections:     []*types.Detection{{TrackID: 1}, {TrackID: 2}},
		Events:         []*events.Event{},
		Result:         &types.InferenceResult{},
		FPS:            30.0,
		InferenceLagMs: 15.5,
		DrawConfig:     map[string]any{"color": "red", "thickness": 2},
		StageData:      map[string]any{},
		Errors:         []error{},
		Trace:          []StageTrace{},
	}
}

func TestNewPipelineResult(t *testing.T) {
	ctx := newTestPipelineContext()
	r := NewPipelineResult(ctx)
	if r == nil {
		t.Fatal("NewPipelineResult returned nil")
	}
}

func TestPipelineResult_Accessors(t *testing.T) {
	ctx := newTestPipelineContext()
	r := NewPipelineResult(ctx)

	tests := []struct {
		name string
		got  any
		want any
	}{
		{"ChannelID", r.ChannelID(), "test-channel"},
		{"FrameID", r.FrameID(), int64(42)},
		{"FrameWidth", r.FrameWidth(), 1920},
		{"FrameHeight", r.FrameHeight(), 1080},
		{"FPS", r.FPS(), 30.0},
		{"LagMs", r.LagMs(), 15.5},
		{"HasErrors", r.HasErrors(), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.got != tt.want {
				t.Errorf("got %v, want %v", tt.got, tt.want)
			}
		})
	}
}

func TestPipelineResult_Timestamp(t *testing.T) {
	ctx := newTestPipelineContext()
	r := NewPipelineResult(ctx)
	if !r.Timestamp().Equal(ctx.Timestamp) {
		t.Errorf("Timestamp() = %v, want %v", r.Timestamp(), ctx.Timestamp)
	}
}

func TestPipelineResult_Detections(t *testing.T) {
	t.Run("returns copy of detections", func(t *testing.T) {
		ctx := newTestPipelineContext()
		r := NewPipelineResult(ctx)
		dets := r.Detections()
		if len(dets) != 2 {
			t.Fatalf("got %d detections, want 2", len(dets))
		}
		if dets[0].TrackID != 1 || dets[1].TrackID != 2 {
			t.Errorf("unexpected detections: %+v", dets)
		}
		// Verify it's a copy
		ctx.Detections[0] = &types.Detection{TrackID: 99}
		if dets[0].TrackID != 1 {
			t.Error("Detections() should return a copy, not a reference")
		}
	})

	t.Run("returns nil for empty detections", func(t *testing.T) {
		ctx := newTestPipelineContext()
		ctx.Detections = nil
		r := NewPipelineResult(ctx)
		if d := r.Detections(); d != nil {
			t.Errorf("expected nil, got %v", d)
		}
	})
}

func TestPipelineResult_DrawConfig(t *testing.T) {
	t.Run("returns copy of draw config", func(t *testing.T) {
		ctx := newTestPipelineContext()
		r := NewPipelineResult(ctx)
		dc := r.DrawConfig()
		if len(dc) != 2 {
			t.Fatalf("got %d entries, want 2", len(dc))
		}
		if dc["color"] != "red" {
			t.Errorf("unexpected color: %v", dc["color"])
		}
		// Verify it's a copy
		ctx.DrawConfig["color"] = "blue"
		if dc["color"] != "red" {
			t.Error("DrawConfig() should return a copy")
		}
	})

	t.Run("returns nil for nil draw config", func(t *testing.T) {
		ctx := newTestPipelineContext()
		ctx.DrawConfig = nil
		r := NewPipelineResult(ctx)
		if dc := r.DrawConfig(); dc != nil {
			t.Errorf("expected nil, got %v", dc)
		}
	})
}

func TestPipelineResult_Result(t *testing.T) {
	ctx := newTestPipelineContext()
	r := NewPipelineResult(ctx)
	if r.Result() != ctx.Result {
		t.Error("Result() should return the same pointer")
	}
}

func TestPipelineResult_Events(t *testing.T) {
	t.Run("returns copy of events", func(t *testing.T) {
		ctx := newTestPipelineContext()
		ctx.AddEvent(&events.Event{Type: events.EventType("test")})
		r := NewPipelineResult(ctx)
		evts := r.Events()
		if len(evts) != 1 {
			t.Fatalf("got %d events, want 1", len(evts))
		}
		// Modify the returned copy and verify original is unchanged
		evts[0] = &events.Event{Type: events.EventType("modified")}
		reloaded := r.Events()
		if reloaded[0].Type != "test" {
			t.Errorf("Events() should return a copy, got type %q", reloaded[0].Type)
		}
	})

	t.Run("returns nil for no events", func(t *testing.T) {
		ctx := newTestPipelineContext()
		r := NewPipelineResult(ctx)
		if evts := r.Events(); evts != nil {
			t.Errorf("expected nil, got %v", evts)
		}
	})
}

func TestPipelineResult_ForEachEvent(t *testing.T) {
	ctx := newTestPipelineContext()
	ctx.AddEvent(&events.Event{Type: events.EventType("a"), Priority: events.PriorityHigh})
	ctx.AddEvent(&events.Event{Type: events.EventType("b"), Priority: events.PriorityLow})
	r := NewPipelineResult(ctx)

	var collected []events.EventType
	r.ForEachEvent(func(evt *events.Event) {
		collected = append(collected, evt.Type)
	})
	if len(collected) != 2 || collected[0] != "a" || collected[1] != "b" {
		t.Errorf("unexpected event types: %v", collected)
	}
}

func TestPipelineResult_HasErrors(t *testing.T) {
	t.Run("no errors", func(t *testing.T) {
		ctx := newTestPipelineContext()
		r := NewPipelineResult(ctx)
		if r.HasErrors() {
			t.Error("expected HasErrors() = false")
		}
	})

	t.Run("with errors", func(t *testing.T) {
		ctx := newTestPipelineContext()
		ctx.AddError(assertAnError)
		r := NewPipelineResult(ctx)
		if !r.HasErrors() {
			t.Error("expected HasErrors() = true")
		}
	})
}

func TestPipelineResult_NilCtxSafety(t *testing.T) {
	// NewPipelineResult itself does not panic with nil
	r := NewPipelineResult(nil)
	if r == nil {
		t.Fatal("NewPipelineResult(nil) should not return nil")
	}
	// Note: accessing r.ctx fields through r.ctx will panic on nil pointer
	// (HasErrors calls r.ctx.HasErrors() which dereferences ctx)
	t.Run("HasErrors panics on nil ctx", func(t *testing.T) {
		defer func() {
			if recover() == nil {
				t.Error("expected panic for nil ctx")
			}
		}()
		_ = r.HasErrors()
	})
}
