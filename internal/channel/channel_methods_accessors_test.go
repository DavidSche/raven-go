package channel

import (
	"errors"
	"sync/atomic"
	"testing"
)

var errTestPermanent = errors.New("permanent test error")

// ──────────────────────────────────────────────────────────────────────────
// Getters (simple field accessors)
// ──────────────────────────────────────────────────────────────────────────

func TestChannelGetFrameQueue(t *testing.T) {
	cfg := &ChannelConfig{FrameQueueSize: 10}
	ch := NewChannel("test-gfq", "rtsp://test", cfg)

	q := ch.GetFrameQueue()
	if q == nil {
		t.Error("GetFrameQueue should not return nil")
	}
}

func TestChannelGetOverlayCache(t *testing.T) {
	ch := NewChannel("test-goc", "rtsp://test", &ChannelConfig{})
	cache := ch.GetOverlayCache()
	if cache == nil {
		t.Error("GetOverlayCache should not return nil")
	}
}

func TestChannelGetHealth(t *testing.T) {
	ch := NewChannel("test-gh", "rtsp://test", &ChannelConfig{})
	health := ch.GetHealth()
	if health != ChannelHealthDisconnected {
		t.Errorf("GetHealth = %q, want %q", health, ChannelHealthDisconnected)
	}
}

func TestChannelGetStatus(t *testing.T) {
	ch := NewChannel("test-gs", "rtsp://test", &ChannelConfig{})
	status := ch.GetStatus()
	if status != string(ChannelStateCreated) {
		t.Errorf("GetStatus = %q, want %q", status, string(ChannelStateCreated))
	}
}

func TestChannelGetLastFrameTime(t *testing.T) {
	ch := NewChannel("test-glft", "rtsp://test", &ChannelConfig{})
	// Should return zero time for new channel
	last := ch.GetLastFrameTime()
	if !last.IsZero() {
		t.Errorf("GetLastFrameTime should be zero for new channel, got %v", last)
	}
}

func TestChannelGetResolution(t *testing.T) {
	cfg := &ChannelConfig{ReadWidth: 1920, ReadHeight: 1080}
	ch := NewChannel("test-gr", "rtsp://test", cfg)

	w, h := ch.GetResolution()
	if w != 1920 || h != 1080 {
		t.Errorf("GetResolution = (%d, %d), want (1920, 1080)", w, h)
	}

	// Zero config
	ch2 := NewChannel("test-gr2", "rtsp://test", &ChannelConfig{})
	w2, h2 := ch2.GetResolution()
	if w2 != 0 || h2 != 0 {
		t.Errorf("GetResolution with zero config = (%d, %d), want (0, 0)", w2, h2)
	}
}

// ──────────────────────────────────────────────────────────────────────────
// Subscribe / Unsubscribe
// ──────────────────────────────────────────────────────────────────────────

func TestChannelSubscribe(t *testing.T) {
	ch := NewChannel("test-sub", "rtsp://test", &ChannelConfig{})

	sub := ch.Subscribe()
	if sub == nil {
		t.Fatal("Subscribe returned nil")
	}

	// Verify the subscriber is added
	ch.subMu.RLock()
	if len(ch.subscribers) != 1 {
		t.Errorf("subscribers count = %d, want 1", len(ch.subscribers))
	}
	ch.subMu.RUnlock()
}

func TestChannelSubscribe_Multiple(t *testing.T) {
	ch := NewChannel("test-sub-multi", "rtsp://test", &ChannelConfig{})

	sub1 := ch.Subscribe()
	sub2 := ch.Subscribe()
	sub3 := ch.Subscribe()

	if sub1 == nil || sub2 == nil || sub3 == nil {
		t.Fatal("Subscribe returned nil")
	}

	ch.subMu.RLock()
	if len(ch.subscribers) != 3 {
		t.Errorf("subscribers count = %d, want 3", len(ch.subscribers))
	}
	ch.subMu.RUnlock()

	// All subscribers should be unique
	if sub1 == sub2 || sub2 == sub3 || sub1 == sub3 {
		t.Error("subscribers should be unique instances")
	}
}

func TestChannelUnsubscribe(t *testing.T) {
	ch := NewChannel("test-unsub", "rtsp://test", &ChannelConfig{})

	sub := ch.Subscribe()
	ch.Unsubscribe(sub)

	ch.subMu.RLock()
	if len(ch.subscribers) != 0 {
		t.Errorf("subscribers count = %d, want 0 after unsubscribe", len(ch.subscribers))
	}
	ch.subMu.RUnlock()

	// Verify subscriber channel is closed
	select {
	case _, ok := <-sub.Notify():
		if ok {
			t.Error("subscriber channel should be closed after Unsubscribe")
		}
	default:
		t.Error("subscriber channel should be closed (select should not block)")
	}
}

func TestChannelUnsubscribe_Multiple(t *testing.T) {
	ch := NewChannel("test-unsub-multi", "rtsp://test", &ChannelConfig{})

	sub1 := ch.Subscribe()
	sub2 := ch.Subscribe()
	sub3 := ch.Subscribe()

	// Remove middle one
	ch.Unsubscribe(sub2)

	ch.subMu.RLock()
	if len(ch.subscribers) != 2 {
		t.Errorf("subscribers count = %d, want 2 after removing one", len(ch.subscribers))
	}
	ch.subMu.RUnlock()

	// sub1 and sub3 should remain
	ch.subMu.RLock()
	if ch.subscribers[0] != sub1 {
		t.Error("first subscriber should still be sub1")
	}
	if ch.subscribers[1] != sub3 {
		t.Error("second subscriber should be sub3 after sub2 removed")
	}
	ch.subMu.RUnlock()
}

func TestChannelUnsubscribe_NotSubscribed(t *testing.T) {
	ch := NewChannel("test-unsub-na", "rtsp://test", &ChannelConfig{})
	otherCh := NewChannel("other", "rtsp://test", &ChannelConfig{})

	// Unsubscribe a subscriber from a different channel
	otherSub := otherCh.Subscribe()

	// Should not panic
	ch.Unsubscribe(otherSub)

	// Channel subscribers should remain empty
	ch.subMu.RLock()
	if len(ch.subscribers) != 0 {
		t.Errorf("subscribers should remain 0, got %d", len(ch.subscribers))
	}
	ch.subMu.RUnlock()

	// Other channel's subscriber should still be in other channel
	otherCh.subMu.RLock()
	if len(otherCh.subscribers) != 1 {
		t.Errorf("other channel subscribers = %d, want 1", len(otherCh.subscribers))
	}
	otherCh.subMu.RUnlock()
}

func TestChannelSubscribe_FrameDelivery(t *testing.T) {
	cfg := &ChannelConfig{FrameQueueSize: 10}
	ch := NewChannel("test-delivery", "rtsp://test", cfg)
	sub := ch.Subscribe()

	// Simulate frame delivery via handleFrame
	frame := &Frame{ID: 1}
	ch.handleFrame(frame)

	// Subscriber should receive the frame ref
	fr := sub.Get()
	if fr == nil {
		t.Fatal("subscriber should receive frame ref via Get")
	}
	if fr.GetFrame() == nil || fr.GetFrame().ID != 1 {
		t.Errorf("frame ID = %d, want 1", fr.GetFrame().ID)
	}
	fr.Release()
}

func TestChannelSubscribe_FrameDelivery_SkipInference(t *testing.T) {
	ch := NewChannel("test-delivery-skip", "rtsp://test", &ChannelConfig{})
	sub := ch.Subscribe()

	// Set load controller that always rejects (to trigger skip inference)
	ch.SetLoadController(&rejectingFrameAcceptor{})

	frame := &Frame{ID: 1}
	ch.handleFrame(frame)

	fr := sub.Get()
	if fr == nil {
		t.Fatal("subscriber should receive frame ref")
	}
	if !fr.SkipInference() {
		t.Error("expected frame to have SkipInference set when load controller rejects")
	}
	fr.Release()
}

// rejectingFrameAcceptor always returns false (reject/drop).
type rejectingFrameAcceptor struct{}

func (a *rejectingFrameAcceptor) ShouldAccept(channelID string, currentFPS float64) bool {
	return false
}

// ──────────────────────────────────────────────────────────────────────────
// SetLoadController
// ──────────────────────────────────────────────────────────────────────────

func TestChannelSetLoadController(t *testing.T) {
	ch := NewChannel("test-lc", "rtsp://test", &ChannelConfig{})

	// Initially nil
	if ch.loadCtrl != nil {
		t.Error("loadCtrl should be nil initially")
	}

	ctrl := &rejectingFrameAcceptor{}
	ch.SetLoadController(ctrl)

	if ch.loadCtrl != ctrl {
		t.Error("loadCtrl should be the same instance after SetLoadController")
	}
}

// acceptingFrameAcceptor always returns true (accept).
type acceptingFrameAcceptor struct{}

func (a *acceptingFrameAcceptor) ShouldAccept(channelID string, currentFPS float64) bool {
	return true
}

func TestChannelSetLoadController_Accepting(t *testing.T) {
	ch := NewChannel("test-lc-accept", "rtsp://test", &ChannelConfig{})

	ctrl := &acceptingFrameAcceptor{}
	ch.SetLoadController(ctrl)

	// Subscribe BEFORE handleFrame to receive frame
	sub := ch.Subscribe()

	// Frame should NOT skip inference with accepting controller
	frame := &Frame{ID: 1}
	ch.handleFrame(frame)

	fr := sub.Get()
	if fr == nil {
		t.Fatal("subscriber should receive frame ref")
	}
	if fr.SkipInference() {
		t.Error("frame should NOT have SkipInference when load controller accepts")
	}
	fr.Release()
}

// ──────────────────────────────────────────────────────────────────────────
// SetHealthCallback / SetPermanentErrorCallback
// ──────────────────────────────────────────────────────────────────────────

func TestChannelSetHealthCallback(t *testing.T) {
	ch := NewChannel("test-hc", "rtsp://test", &ChannelConfig{})

	var called bool
	ch.SetHealthCallback(func(channelID string, oldHealth, newHealth ChannelHealth) {
		called = true
		if channelID != "test-hc" {
			t.Errorf("channelID = %q, want %q", channelID, "test-hc")
		}
		if newHealth != ChannelHealthDegraded {
			t.Errorf("newHealth = %q, want %q", newHealth, ChannelHealthDegraded)
		}
	})

	// Trigger health change via setHealth
	ch.setHealth(ChannelHealthDegraded)

	if !called {
		t.Error("health callback should have been called")
	}
}

func TestChannelSetHealthCallback_NoDuplicate(t *testing.T) {
	ch := NewChannel("test-hc-noop", "rtsp://test", &ChannelConfig{})

	callCount := 0
	ch.SetHealthCallback(func(channelID string, oldHealth, newHealth ChannelHealth) {
		callCount++
	})

	// Same health change should be no-op
	ch.setHealth(ChannelHealthDegraded)
	ch.setHealth(ChannelHealthDegraded) // same health — should not trigger callback

	if callCount != 1 {
		t.Errorf("callback should only be called once for distinct changes, got %d", callCount)
	}
}

func TestChannelSetHealthCallback_Replace(t *testing.T) {
	ch := NewChannel("test-hc-replace", "rtsp://test", &ChannelConfig{})

	callCount := 0
	ch.SetHealthCallback(func(channelID string, oldHealth, newHealth ChannelHealth) {
		callCount++
	})

	// Replace with new callback
	callCount2 := 0
	ch.SetHealthCallback(func(channelID string, oldHealth, newHealth ChannelHealth) {
		callCount2++
	})

	ch.setHealth(ChannelHealthDegraded)

	if callCount != 0 {
		t.Error("old callback should not be called after replacement")
	}
	if callCount2 != 1 {
		t.Errorf("new callback should be called once, got %d", callCount2)
	}
}

func TestChannelSetHealthCallback_Nil(t *testing.T) {
	ch := NewChannel("test-hc-nil", "rtsp://test", &ChannelConfig{})

	// Setting nil callback should clear without panic
	ch.SetHealthCallback(nil)

	// Setting health with nil callback should not panic
	ch.setHealth(ChannelHealthDegraded)
}

func TestChannelSetPermanentErrorCallback(t *testing.T) {
	ch := NewChannel("test-pec", "rtsp://test", &ChannelConfig{})

	var called bool
	ch.SetPermanentErrorCallback(func(channelID string, err error) {
		called = true
		if channelID != "test-pec" {
			t.Errorf("channelID = %q, want %q", channelID, "test-pec")
		}
	})

	// Trigger via emitPermanentError
	ch.emitPermanentError(errTestPermanent)

	if !called {
		t.Error("permanent error callback should have been called")
	}
}

func TestChannelSetPermanentErrorCallback_Nil(t *testing.T) {
	ch := NewChannel("test-pec-nil", "rtsp://test", &ChannelConfig{})

	// Setting nil should clear without panic
	ch.SetPermanentErrorCallback(nil)

	// emitPermanentError with nil callback should not panic
	ch.emitPermanentError(errTestPermanent)
}

// ──────────────────────────────────────────────────────────────────────────
// State / Health helpers
// ──────────────────────────────────────────────────────────────────────────

func TestChannelStateConstants(t *testing.T) {
	if ChannelStateCreated != "created" {
		t.Errorf("ChannelStateCreated = %q", ChannelStateCreated)
	}
	if ChannelStateRunning != "running" {
		t.Errorf("ChannelStateRunning = %q", ChannelStateRunning)
	}
	if ChannelStateStopped != "stopped" {
		t.Errorf("ChannelStateStopped = %q", ChannelStateStopped)
	}
	if ChannelStateFailed != "failed" {
		t.Errorf("ChannelStateFailed = %q", ChannelStateFailed)
	}
	if ChannelStateStarting != "starting" {
		t.Errorf("ChannelStateStarting = %q", ChannelStateStarting)
	}
	if ChannelStateStopping != "stopping" {
		t.Errorf("ChannelStateStopping = %q", ChannelStateStopping)
	}
}

func TestChannelHealthConstants(t *testing.T) {
	if ChannelHealthHealthy != "healthy" {
		t.Errorf("ChannelHealthHealthy = %q", ChannelHealthHealthy)
	}
	if ChannelHealthDegraded != "degraded" {
		t.Errorf("ChannelHealthDegraded = %q", ChannelHealthDegraded)
	}
	if ChannelHealthReconnecting != "reconnecting" {
		t.Errorf("ChannelHealthReconnecting = %q", ChannelHealthReconnecting)
	}
	if ChannelHealthDisconnected != "disconnected" {
		t.Errorf("ChannelHealthDisconnected = %q", ChannelHealthDisconnected)
	}
}

// ──────────────────────────────────────────────────────────────────────────
// Manager — SetNotifier / ListChannels / GetStats / StopAll / Count
// ──────────────────────────────────────────────────────────────────────────

type notifierMock struct {
	disconnectedCount int32
	degradedCount     int32
	recoveredCount    int32
	permanentErrCount int32
}

func (n *notifierMock) ChannelDisconnected(channelID, message string, meta map[string]any) {
	atomic.AddInt32(&n.disconnectedCount, 1)
}
func (n *notifierMock) ChannelDegraded(channelID, message string, meta map[string]any) {
	atomic.AddInt32(&n.degradedCount, 1)
}
func (n *notifierMock) ChannelRecovered(channelID, message string, meta map[string]any) {
	atomic.AddInt32(&n.recoveredCount, 1)
}
func (n *notifierMock) ChannelPermanentError(channelID, message string, meta map[string]any) {
	atomic.AddInt32(&n.permanentErrCount, 1)
}
func (n *notifierMock) EncoderSuspended(channelID, message string, meta map[string]any) {}
func (n *notifierMock) EncoderRestart(channelID, message string, meta map[string]any)   {}
