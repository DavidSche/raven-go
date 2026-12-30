package tracker

import (
	"testing"
	"time"

	"github.com/DavidSche/raven-go/pkg/types"
)

// ─── Config / DefaultConfig ───────────────────────────

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Algorithm != "bytetrack" {
		t.Errorf("expected Algorithm=bytetrack, got %q", cfg.Algorithm)
	}
	if cfg.FrameRate != 30 {
		t.Errorf("expected FrameRate=30, got %d", cfg.FrameRate)
	}
	if cfg.TrackBuffer != 30 {
		t.Errorf("expected TrackBuffer=30, got %d", cfg.TrackBuffer)
	}
	if cfg.TrackThresh != 0.5 {
		t.Errorf("expected TrackThresh=0.5, got %f", cfg.TrackThresh)
	}
	if cfg.HighThresh != 0.6 {
		t.Errorf("expected HighThresh=0.6, got %f", cfg.HighThresh)
	}
	if cfg.MatchThresh != 0.8 {
		t.Errorf("expected MatchThresh=0.8, got %f", cfg.MatchThresh)
	}
	if cfg.MinConsecutiveFrames != 2 {
		t.Errorf("expected MinConsecutiveFrames=2, got %d", cfg.MinConsecutiveFrames)
	}
}

func TestNewTracker_ByteTrackDefault(t *testing.T) {
	trk := NewTracker(DefaultConfig())
	if trk == nil {
		t.Fatal("NewTracker returned nil")
	}
	if _, ok := trk.(*ByteTracker); !ok {
		t.Errorf("expected *ByteTracker, got %T", trk)
	}
}

func TestNewTracker_EmptyAlgorithm(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Algorithm = ""
	trk := NewTracker(cfg)
	if trk == nil {
		t.Fatal("NewTracker with empty algorithm returned nil")
	}
}

func TestNewTracker_UnknownAlgorithm(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Algorithm = "unknown_algorithm"
	// Fallback to ByteTracker
	trk := NewTracker(cfg)
	if trk == nil {
		t.Fatal("NewTracker with unknown algorithm returned nil")
	}
}

// ─── Tracker 接口 ─────────────────────────────────────

func TestTrackerInterface(t *testing.T) {
	var trk Tracker = NewByteTracker(DefaultConfig())
	if trk.FrameID() != 0 {
		t.Errorf("expected FrameID=0, got %d", trk.FrameID())
	}
	m := trk.Metrics()
	if m.ActiveTracks != 0 {
		t.Errorf("expected ActiveTracks=0, got %d", m.ActiveTracks)
	}
	_ = trk.Update(makeFrameContext(0), nil)
}

func TestConfig_StdWeightDefaults(t *testing.T) {
	// 零值 std_weight 在 Update 中被替换为默认值
	cfg := Config{
		FrameRate:   30,
		TrackBuffer: 30,
		TrackThresh: 0.5,
		HighThresh:  0.6,
		MatchThresh: 0.8,
	}
	bt := NewByteTracker(cfg)
	_ = bt.Update(makeFrameContext(0), []*types.Detection{
		makeDetection(100, 100, 200, 200, 0.9, 0),
	})
	m := bt.Metrics()
	if m.ActiveTracks != 1 {
		t.Errorf("expected ActiveTracks=1 with zero std_weight, got %d", m.ActiveTracks)
	}
}

// ─── BoundingBox ──────────────────────────────────────

func TestBoundingBox_ZeroValue(t *testing.T) {
	b := BoundingBox{}
	if b.X1() != 0 || b.Y1() != 0 || b.X2() != 0 || b.Y2() != 0 {
		t.Error("zero BoundingBox should have all zero coordinates")
	}
	if b.Area() != 0 {
		t.Errorf("expected Area=0, got %f", b.Area())
	}
	if b.AspectRatio() != 0 {
		t.Errorf("expected AspectRatio=0 (H=0), got %f", b.AspectRatio())
	}
}

func TestBoundingBox_CX_CY(t *testing.T) {
	b := BoundingBox{X: 10, Y: 20, W: 100, H: 50}
	if b.CX() != 60 {
		t.Errorf("expected CX=60, got %f", b.CX())
	}
	if b.CY() != 45 {
		t.Errorf("expected CY=45, got %f", b.CY())
	}
}

func TestBoundingBox_ToImageRect(t *testing.T) {
	b := BoundingBox{X: 10.5, Y: 20.3, W: 100.0, H: 50.0}
	ir := b.ToImageRect()
	if ir.X1 != 10 || ir.Y1 != 20 || ir.X2 != 110 || ir.Y2 != 70 {
		t.Errorf("ToImageRect() = %+v, want {10 20 110 70}", ir)
	}
}

func TestFromDetectionBox(t *testing.T) {
	b := FromDetectionBox(50, 60, 150, 160)
	if b.X != 50 || b.Y != 60 || b.W != 100 || b.H != 100 {
		t.Errorf("FromDetectionBox(50,60,150,160) = %+v", b)
	}
}

// ─── FrameContext ──────────────────────────────────────

func TestFrameContext_Defaults(t *testing.T) {
	fc := &FrameContext{}
	if fc.Width != 0 || fc.Height != 0 {
		t.Errorf("expected zero dimensions, got %dx%d", fc.Width, fc.Height)
	}
	if fc.PTS != 0 {
		t.Errorf("expected PTS=0, got %v", fc.PTS)
	}
	if !fc.Timestamp.IsZero() {
		t.Error("expected zero Timestamp")
	}
}

func TestFrameContext_Values(t *testing.T) {
	ts := time.Now()
	fc := &FrameContext{
		PTS:       100 * time.Millisecond,
		Timestamp: ts,
		Width:     1920,
		Height:    1080,
	}
	if fc.Width != 1920 {
		t.Errorf("Width mismatch")
	}
	if fc.Height != 1080 {
		t.Errorf("Height mismatch")
	}
	if fc.PTS != 100*time.Millisecond {
		t.Errorf("PTS mismatch")
	}
	if !fc.Timestamp.Equal(ts) {
		t.Errorf("Timestamp mismatch")
	}
}

// ─── BaseTrack / TrackState ───────────────────────────

func TestTrackState_Values(t *testing.T) {
	if TrackNew != 0 {
		t.Errorf("TrackNew=%d", TrackNew)
	}
	if TrackTracked != 1 {
		t.Errorf("TrackTracked=%d", TrackTracked)
	}
	if TrackLost != 2 {
		t.Errorf("TrackLost=%d", TrackLost)
	}
	if TrackRemoved != 3 {
		t.Errorf("TrackRemoved=%d", TrackRemoved)
	}
}

func TestTrackState_String(t *testing.T) {
	tests := []struct {
		state TrackState
		want  string
	}{
		{TrackNew, "New"},
		{TrackTracked, "Tracked"},
		{TrackLost, "Lost"},
		{TrackRemoved, "Removed"},
		{TrackState(99), "Unknown"},
	}
	for _, tc := range tests {
		t.Run(tc.want, func(t *testing.T) {
			got := tc.state.String()
			if got != tc.want {
				t.Errorf("TrackState(%d).String() = %q, want %q", tc.state, got, tc.want)
			}
		})
	}
}

func TestBaseTrack_MarkMethods(t *testing.T) {
	track := &BaseTrack{state: TrackTracked}
	track.MarkLost()
	if track.state != TrackLost {
		t.Errorf("MarkLost should set TrackLost")
	}
	track.MarkRemoved()
	if track.state != TrackRemoved {
		t.Errorf("MarkRemoved should set TrackRemoved")
	}
}

func TestBaseTrack_Getters(t *testing.T) {
	box := BoundingBox{X: 10, Y: 20, W: 100, H: 50}
	ts := time.Now()
	track := &BaseTrack{
		trackID:      42,
		classID:      2,
		box:          box,
		state:        TrackTracked,
		frameID:      10,
		startFrameID: 5,
		trackletLen:  8,
		age:          10,
		lastPTS:      100 * time.Millisecond,
		lastSeenTime: ts,
		score:        0.95,
	}

	if track.ID() != 42 {
		t.Errorf("ID() = %d", track.ID())
	}
	if track.ClassID() != 2 {
		t.Errorf("ClassID() = %d", track.ClassID())
	}
	if track.Box() != box {
		t.Errorf("Box() mismatch")
	}
	if track.State() != TrackTracked {
		t.Errorf("State() mismatch")
	}
	if track.Age() != 10 {
		t.Errorf("Age() = %d", track.Age())
	}
	if track.Hits() != 8 {
		t.Errorf("Hits() = %d", track.Hits())
	}
	if track.ConsecutiveHits() != 8 {
		t.Errorf("ConsecutiveHits() = %d", track.ConsecutiveHits())
	}
	if track.TimeSinceUpdate() != 10 {
		t.Errorf("TimeSinceUpdate() = %d", track.TimeSinceUpdate())
	}
	if track.LastPTS() != 100*time.Millisecond {
		t.Errorf("LastPTS() mismatch")
	}
	if !track.LastSeenTime().Equal(ts) {
		t.Errorf("LastSeenTime() mismatch")
	}
	if track.Score() != 0.95 {
		t.Errorf("Score() = %f", track.Score())
	}
}

// ─── ToTrackInfo ──────────────────────────────────────

func TestToTrackInfo(t *testing.T) {
	track := &BaseTrack{
		trackID:      7,
		classID:      1,
		box:          BoundingBox{X: 0, Y: 0, W: 50, H: 50},
		state:        TrackTracked,
		frameID:      5,
		startFrameID: 1,
		trackletLen:  4,
		age:          5,
		lastPTS:      50 * time.Millisecond,
	}

	info := ToTrackInfo(track)
	if info.ID != 7 {
		t.Errorf("ID = %d", info.ID)
	}
	if info.ClassID != 1 {
		t.Errorf("ClassID = %d", info.ClassID)
	}
	if info.State != TrackTracked {
		t.Errorf("State mismatch")
	}
	if info.Hits != 4 {
		t.Errorf("Hits = %d", info.Hits)
	}
	if info.TimeSinceUpdate != 5 {
		t.Errorf("TimeSinceUpdate = %d", info.TimeSinceUpdate)
	}
}
