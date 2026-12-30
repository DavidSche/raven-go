package channel

import (
	"errors"
	"testing"
	"time"
)

func TestNewChannel(t *testing.T) {
	cfg := &ChannelConfig{
		FrameQueueSize: 10,
	}
	ch := NewChannel("test-1", "rtsp://test", cfg)

	if ch.ID != "test-1" {
		t.Errorf("NewChannel ID = %q, want %q", ch.ID, "test-1")
	}
	if ch.Source != "rtsp://test" {
		t.Errorf("NewChannel Source = %q, want %q", ch.Source, "rtsp://test")
	}
	if ch.State != ChannelStateCreated {
		t.Errorf("NewChannel State = %q, want %q", ch.State, ChannelStateCreated)
	}
	if ch.Health != ChannelHealthDisconnected {
		t.Errorf("NewChannel Health = %q, want %q", ch.Health, ChannelHealthDisconnected)
	}
	if ch.GetState() != ChannelStateCreated {
		t.Errorf("GetState = %q, want %q", ch.GetState(), ChannelStateCreated)
	}
}

func TestChannelStateTransitions(t *testing.T) {
	cfg := &ChannelConfig{
		FrameQueueSize:        10,
		SourceFPS:             25,
		TargetFPS:             25,
		ReadWidth:             640,
		ReadHeight:            480,
		ReadFrameTimeout:      5 * time.Second,
		DecoderStartRetries:   1,
		DecoderStartDelay:     10 * time.Millisecond,
		ValidateTimeout:       2 * time.Second,
		ReconnectBaseDelay:    100 * time.Millisecond,
		ReconnectMaxDelay:     1 * time.Second,
		HealthCheckInterval:   1 * time.Second,
		HealthDegradedSec:     5,
		HealthDisconnectedSec: 10,
	}
	ch := NewChannel("test-2", "rtsp://test", cfg)

	// Initial state
	if ch.GetState() != ChannelStateCreated {
		t.Fatalf("initial state = %q, want %q", ch.GetState(), ChannelStateCreated)
	}

	// Start changes state to Starting then Running or Failed
	err := ch.Start()
	if err != nil {
		// Start can fail (no real RTSP source), but state should be Failed
		if ch.GetState() != ChannelStateFailed {
			t.Errorf("after failed Start, state = %q, want %q", ch.GetState(), ChannelStateFailed)
		}
	} else {
		// Start succeeded — should be Running
		if ch.GetState() != ChannelStateRunning {
			t.Errorf("after Start, state = %q, want %q", ch.GetState(), ChannelStateRunning)
		}

		// Stop transitions to Stopped
		ch.Stop()
		if ch.GetState() != ChannelStateStopped {
			t.Errorf("after Stop, state = %q, want %q", ch.GetState(), ChannelStateStopped)
		}
	}
}

func TestChannelGetStats(t *testing.T) {
	cfg := &ChannelConfig{
		FrameQueueSize: 10,
	}
	ch := NewChannel("test-3", "rtsp://test", cfg)

	stats := ch.GetStats()
	if stats == nil {
		t.Fatal("GetStats returned nil")
	}
	if stats.ID != "test-3" {
		t.Errorf("stats.ID = %q, want %q", stats.ID, "test-3")
	}
	if stats.State != string(ChannelStateCreated) {
		t.Errorf("stats.State = %q, want %q", stats.State, string(ChannelStateCreated))
	}
}

func TestChannelIsHealthy(t *testing.T) {
	cfg := &ChannelConfig{
		FrameQueueSize: 10,
	}
	ch := NewChannel("test-4", "rtsp://test", cfg)

	// Created state — not running, so not healthy
	if ch.IsHealthy() {
		t.Error("IsHealthy = true, want false for created channel")
	}
}

func TestChannelStopIdempotent(t *testing.T) {
	cfg := &ChannelConfig{
		FrameQueueSize: 10,
	}
	ch := NewChannel("test-5", "rtsp://test", cfg)

	// Stop on a non-running channel should not panic
	ch.Stop()
	if ch.GetState() != ChannelStateStopped {
		t.Errorf("after Stop, state = %q, want %q", ch.GetState(), ChannelStateStopped)
	}

	// Second Stop should be idempotent
	ch.Stop()
	if ch.GetState() != ChannelStateStopped {
		t.Errorf("after second Stop, state = %q, want %q", ch.GetState(), ChannelStateStopped)
	}
}

// ──────────────────────────────────────────────────────────────────────────
// emitPermanentError — 停止期间抑制误报（graceful shutdown 的 context canceled）
// ──────────────────────────────────────────────────────────────────────────

func TestChannelEmitPermanentError_FiresWhenRunning(t *testing.T) {
	ch := NewChannel("test-pe-1", "rtsp://test", &ChannelConfig{FrameQueueSize: 4})
	ch.mu.Lock()
	ch.State = ChannelStateRunning
	ch.mu.Unlock()

	var called []string
	ch.SetPermanentErrorCallback(func(id string, err error) {
		called = append(called, id)
	})

	ch.emitPermanentError(errors.New("rtsp: 401"))
	if len(called) != 1 || called[0] != "test-pe-1" {
		t.Errorf("emitPermanentError during Running should fire callback, got %v", called)
	}
}

func TestChannelEmitPermanentError_SuppressedWhileStopping(t *testing.T) {
	ch := NewChannel("test-pe-2", "rtsp://test", &ChannelConfig{FrameQueueSize: 4})
	ch.mu.Lock()
	ch.State = ChannelStateStopping
	ch.mu.Unlock()

	var called int
	ch.SetPermanentErrorCallback(func(id string, err error) {
		called++
	})

	// 停止中收到 context canceled 等错误：不应上报"不可恢复错误"
	ch.emitPermanentError(errors.New("[degraded:video_reader] context canceled"))
	if called != 0 {
		t.Errorf("emitPermanentError during Stopping should be suppressed, called=%d", called)
	}
}

func TestChannelEmitPermanentError_SuppressedWhenStopped(t *testing.T) {
	ch := NewChannel("test-pe-3", "rtsp://test", &ChannelConfig{FrameQueueSize: 4})
	ch.mu.Lock()
	ch.State = ChannelStateStopped
	ch.mu.Unlock()

	var called int
	ch.SetPermanentErrorCallback(func(id string, err error) {
		called++
	})

	ch.emitPermanentError(errors.New("[degraded:video_reader] context canceled"))
	if called != 0 {
		t.Errorf("emitPermanentError when Stopped should be suppressed, called=%d", called)
	}
}
