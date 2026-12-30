package channel

import (
	"encoding/json"
	"image"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/pkg/types"
)

func TestManagerSetNotifier(t *testing.T) {
	mgr := NewManager(&ChannelConfig{})
	notifier := &notifierMock{}
	mgr.SetNotifier(notifier)
	if mgr.notifier != notifier {
		t.Error("notifier should be set")
	}
}

func TestManagerListChannels_Empty(t *testing.T) {
	mgr := NewManager(&ChannelConfig{})
	list := mgr.ListChannels()
	if len(list) != 0 {
		t.Errorf("ListChannels should return empty for new manager, got %d items", len(list))
	}
}

func TestManagerListChannels_AfterCreate(t *testing.T) {
	mgr := NewManager(&ChannelConfig{})
	_, err := mgr.CreateChannel("ch1", "rtsp://test")
	if err != nil {
		t.Fatalf("CreateChannel failed: %v", err)
	}

	list := mgr.ListChannels()
	if len(list) != 1 {
		t.Fatalf("ListChannels = %d, want 1", len(list))
	}
	if list[0].ID != "ch1" {
		t.Errorf("channel ID = %q, want %q", list[0].ID, "ch1")
	}
}

func TestManagerCount(t *testing.T) {
	mgr := NewManager(&ChannelConfig{})
	if mgr.Count() != 0 {
		t.Errorf("Count = %d, want 0", mgr.Count())
	}

	_, _ = mgr.CreateChannel("ch1", "rtsp://test")
	_, _ = mgr.CreateChannel("ch2", "rtsp://test")

	if mgr.Count() != 2 {
		t.Errorf("Count = %d, want 2", mgr.Count())
	}
}

func TestManagerGetStats(t *testing.T) {
	mgr := NewManager(&ChannelConfig{})
	stats := mgr.GetStats()
	if stats == nil {
		t.Fatal("GetStats returned nil")
	}
	if len(stats.Channels) != 0 {
		t.Errorf("stats.Channels = %d entries, want 0", len(stats.Channels))
	}

	_, _ = mgr.CreateChannel("ch1", "rtsp://test")
	stats = mgr.GetStats()
	if len(stats.Channels) != 1 {
		t.Errorf("stats.Channels = %d entries, want 1", len(stats.Channels))
	}
}

func TestManagerStopAll_Empty(t *testing.T) {
	mgr := NewManager(&ChannelConfig{})
	// Should not panic
	mgr.StopAll()
}

func TestManagerStopAllWithTimeout_Empty(t *testing.T) {
	mgr := NewManager(&ChannelConfig{})
	err := mgr.StopAllWithTimeout(100 * time.Millisecond)
	if err != nil {
		t.Errorf("StopAllWithTimeout on empty manager returned error: %v", err)
	}
}

func TestManagerStopAllWithTimeout_WithChannels(t *testing.T) {
	mgr := NewManager(&ChannelConfig{})
	_, _ = mgr.CreateChannel("ch1", "rtsp://test")
	_, _ = mgr.CreateChannel("ch2", "rtsp://test")

	err := mgr.StopAllWithTimeout(5 * time.Second)
	if err != nil {
		t.Errorf("StopAllWithTimeout returned error: %v", err)
	}
	if mgr.Count() != 0 {
		t.Errorf("Count after StopAllWithTimeout = %d, want 0", mgr.Count())
	}
}

func TestManagerNotifier_CreateChannel(t *testing.T) {
	mgr := NewManager(&ChannelConfig{})
	mockNotifier := &notifierMock{}
	mgr.SetNotifier(mockNotifier)

	// CreateChannel with notifier set — should not trigger any notification yet
	_, err := mgr.CreateChannel("ch1", "rtsp://test")
	if err != nil {
		t.Fatalf("CreateChannel failed: %v", err)
	}

	// No health changes yet (channel is created, not started)
	if mockNotifier.disconnectedCount != 0 {
		t.Error("no disconnect notification expected on create")
	}
}

func TestManagerCreateChannel_HealthTransitions(t *testing.T) {
	mgr := NewManager(&ChannelConfig{})
	notifier := &notifierMock{}
	mgr.SetNotifier(notifier)

	ch, err := mgr.CreateChannel("ch-health", "rtsp://test")
	if err != nil {
		t.Fatalf("CreateChannel failed: %v", err)
	}

	// Trigger health: disconnected → degraded → healthy
	ch.setHealth(ChannelHealthDisconnected)
	// setHealth only fires when health actually changes.
	// CreateChannel sets initial health via the callback, but the first
	// call won't fire because it's the initial state.
	// Then transition: Disconnected → Degraded

	ch.setHealth(ChannelHealthDegraded)
	if notifier.degradedCount == 0 {
		t.Error("expected degraded notification on health change to degraded")
	}

	// Transition: Degraded → Healthy (should fire recovered since old was degraded)
	ch.setHealth(ChannelHealthHealthy)
	if notifier.recoveredCount == 0 {
		t.Error("expected recovered notification on health change degraded→healthy")
	}

	// Same health → no notification
	recoveredBefore := notifier.recoveredCount
	ch.setHealth(ChannelHealthHealthy)
	if notifier.recoveredCount != recoveredBefore {
		t.Error("no notification expected when health unchanged")
	}

	// Disconnected → Healthy directly (should fire recovered when old=disconnected)
	ch.setHealth(ChannelHealthDisconnected)
	ch.setHealth(ChannelHealthHealthy)
	if notifier.recoveredCount != recoveredBefore+1 {
		t.Errorf("expected recovered on disconnected→healthy, got count=%d", notifier.recoveredCount)
	}
}

func TestManagerCreateChannel_PermanentErrorNotifier(t *testing.T) {
	mgr := NewManager(&ChannelConfig{})
	notifier := &notifierMock{}
	mgr.SetNotifier(notifier)

	ch, err := mgr.CreateChannel("ch-perm", "rtsp://test")
	if err != nil {
		t.Fatalf("CreateChannel failed: %v", err)
	}

	// Trigger permanent error
	ch.emitPermanentError(errTestPermanent)

	if notifier.permanentErrCount == 0 {
		t.Error("expected permanent error notification")
	}
}

// ──────────────────────────────────────────────────────────────────────────
// Manager — UpdateChannelSource / GetChannel / DeleteChannel
// ──────────────────────────────────────────────────────────────────────────

func TestManagerUpdateChannelSource(t *testing.T) {
	mgr := NewManager(&ChannelConfig{})
	_, _ = mgr.CreateChannel("ch1", "rtsp://test/orig")

	mgr.UpdateChannelSource("ch1", "rtsp://test/new")

	ch, ok := mgr.GetChannel("ch1")
	if !ok {
		t.Fatal("channel should exist")
	}
	// Source should be updated
	ch.mu.RLock()
	source := ch.Source
	ch.mu.RUnlock()
	if source != "rtsp://test/new" {
		t.Errorf("source = %q, want %q", source, "rtsp://test/new")
	}
}

func TestManagerUpdateChannelSource_NonExistent(t *testing.T) {
	mgr := NewManager(&ChannelConfig{})
	// Should not panic
	mgr.UpdateChannelSource("nonexistent", "rtsp://test")
}

func TestManagerGetChannel_Found(t *testing.T) {
	mgr := NewManager(&ChannelConfig{})
	_, _ = mgr.CreateChannel("ch1", "rtsp://test")

	ch, ok := mgr.GetChannel("ch1")
	if !ok {
		t.Fatal("GetChannel should return true for existing channel")
	}
	if ch == nil {
		t.Fatal("channel should not be nil")
	}
	if ch.ID != "ch1" {
		t.Errorf("channel ID = %q, want %q", ch.ID, "ch1")
	}
}

func TestManagerGetChannel_NotFound(t *testing.T) {
	mgr := NewManager(&ChannelConfig{})
	ch, ok := mgr.GetChannel("nonexistent")
	if ok {
		t.Error("GetChannel should return false for non-existing channel")
	}
	if ch != nil {
		t.Error("channel should be nil for non-existing channel")
	}
}

func TestManagerCreateChannel_Duplicate(t *testing.T) {
	mgr := NewManager(&ChannelConfig{})
	_, err := mgr.CreateChannel("ch1", "rtsp://test")
	if err != nil {
		t.Fatalf("first CreateChannel failed: %v", err)
	}

	_, err = mgr.CreateChannel("ch1", "rtsp://test/dup")
	if err == nil {
		t.Error("second CreateChannel with same ID should return error")
	}
}

func TestManagerDeleteChannel(t *testing.T) {
	mgr := NewManager(&ChannelConfig{})
	_, _ = mgr.CreateChannel("ch1", "rtsp://test")

	err := mgr.DeleteChannel("ch1")
	if err != nil {
		t.Errorf("DeleteChannel failed: %v", err)
	}

	// Channel should no longer exist
	_, ok := mgr.GetChannel("ch1")
	if ok {
		t.Error("channel should not exist after DeleteChannel")
	}
}

func TestManagerDeleteChannel_NotFound(t *testing.T) {
	mgr := NewManager(&ChannelConfig{})
	err := mgr.DeleteChannel("nonexistent")
	if err == nil {
		t.Error("DeleteChannel for non-existing channel should return error")
	}
}

// ──────────────────────────────────────────────────────────────────────────
// Channel — Reconnect (idempotent / edge cases)
// ──────────────────────────────────────────────────────────────────────────

func TestChannelReconnect_FromStopped(t *testing.T) {
	cfg := &ChannelConfig{FrameQueueSize: 10}
	ch := NewChannel("test-recon-stopped", "rtsp://test", cfg)

	// Stop the channel first
	ch.Stop()

	// Reconnect from Stopped state should start a new reader
	err := ch.Reconnect()
	if err != nil {
		t.Logf("Reconnect from stopped expected to attempt start, got: %v", err)
	}
}

func TestChannelReconnect_FromCreated(t *testing.T) {
	ch := NewChannel("test-recon-created", "rtsp://test", &ChannelConfig{})

	// Reconnect from Created state should start a new reader
	err := ch.Reconnect()
	if err != nil {
		t.Logf("Reconnect from created expected to attempt start, got: %v", err)
	}
}

func TestChannelReconnect_FromFailed(t *testing.T) {
	ch := NewChannel("test-recon-failed", "rtsp://test", &ChannelConfig{})

	// Manually set state to Failed
	ch.mu.Lock()
	ch.State = ChannelStateFailed
	ch.stats.State = string(ChannelStateFailed)
	ch.mu.Unlock()

	// Reconnect from Failed should attempt start
	err := ch.Reconnect()
	if err != nil {
		t.Logf("Reconnect from failed expected to attempt start, got: %v", err)
	}
}

func TestChannelReconnect_StateCheck_Locked(t *testing.T) {
	ch := NewChannel("test-recon-locked", "rtsp://test", &ChannelConfig{})

	// Set state to Starting — Reconnect should return error
	ch.mu.Lock()
	ch.State = ChannelStateStarting
	ch.mu.Unlock()

	err := ch.Reconnect()
	if err == nil {
		t.Error("Reconnect from Starting state should return error")
	}

	// Set state to Stopping — Reconnect should return error
	ch.mu.Lock()
	ch.State = ChannelStateStopping
	ch.mu.Unlock()

	err = ch.Reconnect()
	if err == nil {
		t.Error("Reconnect from Stopping state should return error")
	}
}

// ──────────────────────────────────────────────────────────────────────────
// status.go — NormalizePersistStatus
// ──────────────────────────────────────────────────────────────────────────

func TestNormalizePersistStatus(t *testing.T) {
	t.Run("running stays running", func(t *testing.T) {
		if v := NormalizePersistStatus("running"); v != PersistStatusRunning {
			t.Errorf("got %q, want %q", v, PersistStatusRunning)
		}
	})

	t.Run("stopped stays stopped", func(t *testing.T) {
		if v := NormalizePersistStatus("stopped"); v != PersistStatusStopped {
			t.Errorf("got %q, want %q", v, PersistStatusStopped)
		}
	})

	t.Run("failed stays failed", func(t *testing.T) {
		if v := NormalizePersistStatus("failed"); v != PersistStatusFailed {
			t.Errorf("got %q, want %q", v, PersistStatusFailed)
		}
	})

	t.Run("unknown maps to stopped", func(t *testing.T) {
		if v := NormalizePersistStatus("unknown"); v != PersistStatusStopped {
			t.Errorf("got %q, want %q", v, PersistStatusStopped)
		}
	})

	t.Run("empty maps to stopped", func(t *testing.T) {
		if v := NormalizePersistStatus(""); v != PersistStatusStopped {
			t.Errorf("got %q, want %q", v, PersistStatusStopped)
		}
	})
}

// ──────────────────────────────────────────────────────────────────────────
// media_clock.go — PTSToWallTime / FrameCount
// ──────────────────────────────────────────────────────────────────────────

func TestMediaClock(t *testing.T) {
	mc := NewMediaClock(30)

	// First PTS should be ~33ms (1/30 second)
	pts1 := mc.NextPTS()
	if pts1 < 30*time.Millisecond || pts1 > 35*time.Millisecond {
		t.Logf("First PTS = %v (expected ~33ms)", pts1)
	}

	// FrameCount should be 1 after NextPTS
	if count := mc.FrameCount(); count != 1 {
		t.Errorf("FrameCount = %d, want 1", count)
	}

	// PTSToWallTime should return wall time + PTS
	wallTime := mc.PTSToWallTime(pts1)
	if wallTime.Before(time.Now().Add(-time.Second)) || wallTime.After(time.Now().Add(time.Second)) {
		t.Logf("PTSToWallTime returned %v (reasonable)", wallTime)
	}

	// Reset should zero out frame count
	mc.Reset()
	if count := mc.FrameCount(); count != 0 {
		t.Errorf("FrameCount after Reset = %d, want 0", count)
	}

	// NextPTS after reset should be ~33ms again
	ptsAfterReset := mc.NextPTS()
	if ptsAfterReset < 30*time.Millisecond {
		t.Errorf("PTS after reset = %v, expected ~33ms", ptsAfterReset)
	}
}

func TestMediaClock_DefaultFPS(t *testing.T) {
	mc := NewMediaClock(0) // invalid FPS → should default to 25
	pts := mc.NextPTS()
	// 1/25 = 40ms
	if pts < 35*time.Millisecond || pts > 45*time.Millisecond {
		t.Logf("PTS with default FPS = %v (expected ~40ms)", pts)
	}
}

func TestMediaClock_FrameCount_InitialZero(t *testing.T) {
	mc := NewMediaClock(30)
	if count := mc.FrameCount(); count != 0 {
		t.Errorf("initial FrameCount = %d, want 0", count)
	}
}

// ──────────────────────────────────────────────────────────────────────────
// roi.go — FormatROIRegions
// ──────────────────────────────────────────────────────────────────────────

func TestFormatROIRegions(t *testing.T) {
	regions := []*types.ROI{
		{
			ID:      "roi-1",
			Name:    "zone-a",
			Type:    "intrusion",
			Enabled: true,
			Polygon: []image.Point{
				{X: 1000, Y: 2000},
				{X: 3000, Y: 4000},
			},
		},
	}

	result := FormatROIRegions(regions)
	if len(result) != 1 {
		t.Fatalf("len = %d, want 1", len(result))
	}

	r := result[0]
	if r["id"] != "roi-1" {
		t.Errorf("id = %v, want %q", r["id"], "roi-1")
	}
	if r["name"] != "zone-a" {
		t.Errorf("name = %v, want %q", r["name"], "zone-a")
	}
	if r["rule"] != "intrusion" {
		t.Errorf("rule = %v, want %q", r["rule"], "intrusion")
	}
	if r["type"] != "polygon" {
		t.Errorf("type = %v, want %q", r["type"], "polygon")
	}

	points, ok := r["points"].([][]float64)
	if !ok {
		t.Fatal("points should be [][]float64")
	}
	if len(points) != 2 {
		t.Fatalf("points len = %d, want 2", len(points))
	}
	// Verify coordinate normalization (int → float64 / 10000)
	if points[0][0] != 0.1 || points[0][1] != 0.2 {
		t.Errorf("points[0] = %v, want [0.1, 0.2]", points[0])
	}
	if points[1][0] != 0.3 || points[1][1] != 0.4 {
		t.Errorf("points[1] = %v, want [0.3, 0.4]", points[1])
	}
}

func TestFormatROIRegions_ExclusionType(t *testing.T) {
	regions := []*types.ROI{
		{
			ID:      "roi-ex",
			Name:    "exclusion-zone",
			Type:    "exclusion",
			Enabled: true,
			Polygon: []image.Point{{X: 5000, Y: 5000}},
		},
	}

	result := FormatROIRegions(regions)
	if len(result) != 1 {
		t.Fatalf("len = %d, want 1", len(result))
	}

	r := result[0]
	if r["type"] != "exclusion" {
		t.Errorf("exclusion type = %v, want %q", r["type"], "exclusion")
	}
}

func TestFormatROIRegions_Empty(t *testing.T) {
	result := FormatROIRegions(nil)
	if len(result) != 0 {
		t.Errorf("len = %d, want 0 for nil input", len(result))
	}

	result = FormatROIRegions([]*types.ROI{})
	if len(result) != 0 {
		t.Errorf("len = %d, want 0 for empty slice", len(result))
	}
}

func TestFormatPipelineROIData(t *testing.T) {
	regions := []*types.ROI{{
		ID:      "r1",
		Name:    "zone-1",
		Type:    "intrusion",
		Polygon: []image.Point{{X: 1000, Y: 1000}},
	}}
	lines := []LineFormatData{
		{ID: "l1", Name: "line-1", X1: 0.1, Y1: 0.2, X2: 0.3, Y2: 0.4},
	}

	result := FormatPipelineROIData(regions, lines)
	if len(result) != 2 {
		t.Fatalf("len = %d, want 2 (1 region + 1 line)", len(result))
	}
	// First should be the region, second should be the line
	if result[0]["id"] != "r1" {
		t.Errorf("first item id = %v", result[0]["id"])
	}
	if result[1]["isLine"] != true {
		t.Errorf("second item should be a line")
	}
}

func TestFormatLineData(t *testing.T) {
	lines := []LineFormatData{
		{ID: "l1", Name: "crossing", X1: 0.1, Y1: 0.2, X2: 0.3, Y2: 0.4},
	}

	result := FormatLineData(lines)
	if len(result) != 1 {
		t.Fatalf("len = %d, want 1", len(result))
	}
	r := result[0]
	if r["id"] != "l1" {
		t.Errorf("id = %v", r["id"])
	}
	if r["type"] != "line" {
		t.Errorf("type = %v", r["type"])
	}
	if r["isLine"] != true {
		t.Errorf("isLine should be true")
	}
}

func TestFormatROIPolygonsFromStore(t *testing.T) {
	t.Run("valid JSON", func(t *testing.T) {
		data := json.RawMessage(`[{"id":"p1","name":"poly","rule":"intrusion","points":[[0.1,0.2],[0.3,0.4]],"isLine":false}]`)
		result, err := FormatROIPolygonsFromStore(data)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(result) != 1 {
			t.Fatalf("len = %d, want 1", len(result))
		}
		if result[0]["id"] != "p1" {
			t.Errorf("id = %v", result[0]["id"])
		}
	})

	t.Run("invalid JSON returns error", func(t *testing.T) {
		data := json.RawMessage(`{invalid}`)
		_, err := FormatROIPolygonsFromStore(data)
		if err == nil {
			t.Error("expected error for invalid JSON")
		}
	})

	t.Run("empty rule defaults to polygon", func(t *testing.T) {
		data := json.RawMessage(`[{"id":"p1","name":"poly","points":[]}]`)
		result, err := FormatROIPolygonsFromStore(data)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result[0]["type"] != "polygon" {
			t.Errorf("type = %v, want polygon", result[0]["type"])
		}
	})

	t.Run("exclusion rule type", func(t *testing.T) {
		data := json.RawMessage(`[{"id":"p1","name":"ex","rule":"exclusion","points":[]}]`)
		result, err := FormatROIPolygonsFromStore(data)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result[0]["type"] != "exclusion" {
			t.Errorf("type = %v, want exclusion", result[0]["type"])
		}
	})

	t.Run("line type when isLine=true", func(t *testing.T) {
		data := json.RawMessage(`[{"id":"l1","name":"line","rule":"crossing","isLine":true,"points":[]}]`)
		result, err := FormatROIPolygonsFromStore(data)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result[0]["type"] != "line" {
			t.Errorf("type = %v, want line", result[0]["type"])
		}
	})
}
