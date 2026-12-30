package channel

import (
	"sync/atomic"
	"testing"
	"time"
)

// ──────────────────────────────────────────────────────────────────────────
// FrameRef
// ──────────────────────────────────────────────────────────────────────────

func TestNewFrameRef(t *testing.T) {
	frame := &Frame{ID: 1}
	onFree := func(f *Frame) {}
	fr := NewFrameRef(frame, onFree)

	if fr == nil {
		t.Fatal("NewFrameRef returned nil")
	}
	if fr.GetFrame() != frame {
		t.Error("frame should be the same instance")
	}
	if fr.RefCount() != 1 {
		t.Errorf("initial refcount = %d, want 1", fr.RefCount())
	}
}

func TestFrameRef_Acquire(t *testing.T) {
	frame := &Frame{ID: 1}
	fr := NewFrameRef(frame, nil)

	ref := fr.Acquire()
	if ref == nil {
		t.Fatal("Acquire returned nil")
	}
	if ref != fr {
		t.Error("Acquire should return the same FrameRef")
	}
	if fr.RefCount() != 2 {
		t.Errorf("refcount after acquire = %d, want 2", fr.RefCount())
	}
}

func TestFrameRef_Release_NoOnFree(t *testing.T) {
	frame := &Frame{ID: 1}
	released := make(chan struct{})
	fr := NewFrameRef(frame, func(f *Frame) {
		close(released)
	})

	// Acquire then release twice
	fr.Acquire() // refcount: 2
	fr.Release() // refcount: 1
	if fr.RefCount() != 1 {
		t.Errorf("refcount after release = %d, want 1", fr.RefCount())
	}

	fr.Release() // refcount: 0, onFree should be called
	if fr.RefCount() != 0 {
		t.Errorf("refcount after final release = %d, want 0", fr.RefCount())
	}

	select {
	case <-released:
		// onFree was called
	case <-time.After(time.Second):
		t.Fatal("onFree was not called after refcount reached 0")
	}

	// GetFrame should return nil after release
	if fr.GetFrame() != nil {
		t.Error("GetFrame should return nil after refcount reaches 0")
	}
}

func TestFrameRef_Release_WithOnFree(t *testing.T) {
	var freed atomic.Bool
	frame := &Frame{ID: 1}
	fr := NewFrameRef(frame, func(f *Frame) {
		freed.Store(true)
	})

	fr.Release()
	if !freed.Load() {
		t.Error("onFree should be called when refcount reaches 0")
	}
}

func TestFrameRef_GetFrame_AfterRelease(t *testing.T) {
	frame := &Frame{ID: 1}
	fr := NewFrameRef(frame, nil)

	fr.Release()

	if fr.GetFrame() != nil {
		t.Error("GetFrame should return nil after release")
	}
}

func TestFrameRef_Acquire_AfterRelease_Nil(t *testing.T) {
	frame := &Frame{ID: 1}
	fr := NewFrameRef(frame, nil)

	// Release to bring refcount to 0
	fr.Release()

	// Acquire after refcount is 0 should return nil
	ref := fr.Acquire()
	if ref != nil {
		t.Error("Acquire after release should return nil")
	}
	// RefCount should remain 0
	if fr.RefCount() != 0 {
		t.Errorf("refcount after failed acquire = %d, want 0", fr.RefCount())
	}
}

func TestFrameRef_SetSkipInference(t *testing.T) {
	fr := NewFrameRef(&Frame{ID: 1}, nil)

	// Default should be false
	if fr.SkipInference() {
		t.Error("default SkipInference should be false")
	}

	// Set to true
	fr.SetSkipInference(true)
	if !fr.SkipInference() {
		t.Error("SkipInference should be true after SetSkipInference(true)")
	}

	// Set to false
	fr.SetSkipInference(false)
	if fr.SkipInference() {
		t.Error("SkipInference should be false after SetSkipInference(false)")
	}

	// Toggle back
	fr.SetSkipInference(true)
	if !fr.SkipInference() {
		t.Error("SkipInference should be true after second SetSkipInference(true)")
	}
}

// ──────────────────────────────────────────────────────────────────────────
// LatestFrameChannel
// ──────────────────────────────────────────────────────────────────────────

func TestNewLatestFrameChannel(t *testing.T) {
	ch := NewLatestFrameChannel()
	if ch == nil {
		t.Fatal("NewLatestFrameChannel returned nil")
	}
	if ch.notify == nil {
		t.Error("notify channel should be initialized")
	}
}

func TestLatestFrameChannel_PutAndGet(t *testing.T) {
	ch := NewLatestFrameChannel()
	frame := &Frame{ID: 42}
	fr := NewFrameRef(frame, nil)

	ch.Put(fr)

	got := ch.Get()
	if got == nil {
		t.Fatal("Get returned nil after Put")
	}
	if got.GetFrame().ID != 42 {
		t.Errorf("frame ID = %d, want 42", got.GetFrame().ID)
	}
}

func TestLatestFrameChannel_Put_ReplacesOld(t *testing.T) {
	ch := NewLatestFrameChannel()
	fr1 := NewFrameRef(&Frame{ID: 1}, nil)
	fr2 := NewFrameRef(&Frame{ID: 2}, nil)

	ch.Put(fr1)
	ch.Put(fr2) // replaces fr1

	got := ch.Get()
	if got == nil {
		t.Fatal("Get returned nil")
	}
	if got.GetFrame().ID != 2 {
		t.Errorf("frame ID = %d, want 2 (latest)", got.GetFrame().ID)
	}
}

func TestLatestFrameChannel_Get_Empty(t *testing.T) {
	ch := NewLatestFrameChannel()
	got := ch.Get()
	if got != nil {
		t.Error("Get should return nil on empty channel")
	}
}

func TestLatestFrameChannel_Notify(t *testing.T) {
	ch := NewLatestFrameChannel()

	// Notify should block until there's a notification
	notify := ch.Notify()
	select {
	case <-notify:
		t.Fatal("should not be notified before Put")
	default:
		// OK: not notified
	}

	ch.Put(NewFrameRef(&Frame{ID: 1}, nil))

	select {
	case <-notify:
		// OK: notified after Put
	case <-time.After(time.Second):
		t.Fatal("should be notified after Put")
	}
}

func TestLatestFrameChannel_Close(t *testing.T) {
	ch := NewLatestFrameChannel()

	ch.Close()

	// Put after close should be no-op
	fr := NewFrameRef(&Frame{ID: 1}, nil)
	ch.Put(fr) // should not panic

	got := ch.Get()
	if got != nil {
		t.Error("Get should return nil after close")
	}

	// Double close should not panic
	ch.Close()
}

func TestLatestFrameChannel_Close_WithFrame(t *testing.T) {
	var freed atomic.Bool
	ch := NewLatestFrameChannel()
	fr := NewFrameRef(&Frame{ID: 1}, func(f *Frame) {
		freed.Store(true)
	})
	ch.Put(fr)

	ch.Close()

	if !freed.Load() {
		t.Error("frame should be freed on close")
	}
}

func TestLatestFrameChannel_Put_Closed(t *testing.T) {
	ch := NewLatestFrameChannel()
	ch.Close()

	// Put on closed channel should not panic
	fr := NewFrameRef(&Frame{ID: 1}, nil)
	ch.Put(fr)

	// Frame should not be in channel
	got := ch.Get()
	if got != nil {
		t.Error("Get should return nil after Put on closed channel")
	}
}
