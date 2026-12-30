package events

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/pkg/types"
)

// ─── mockEventBus for subscriber tests ─────────────────
type mockEventBus struct {
	mu        sync.Mutex
	handlers  map[uint64]EventHandler
	filters   map[uint64]EventFilter
	nextID    uint64
	published []*Event
}

func newMockEventBus() *mockEventBus {
	return &mockEventBus{
		handlers: make(map[uint64]EventHandler),
		filters:  make(map[uint64]EventFilter),
	}
}

func (m *mockEventBus) Subscribe(handler EventHandler) uint64 {
	return m.SubscribeWithFilter(handler, nil)
}

func (m *mockEventBus) SubscribeWithFilter(handler EventHandler, filter EventFilter) uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextID++
	id := m.nextID
	m.handlers[id] = handler
	if filter != nil {
		m.filters[id] = filter
	}
	return id
}

func (m *mockEventBus) Unsubscribe(id uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.handlers, id)
	delete(m.filters, id)
}

func (m *mockEventBus) Publish(event *Event) {
	m.mu.Lock()
	m.published = append(m.published, event)
	handlers := make(map[uint64]EventHandler)
	filters := make(map[uint64]EventFilter)
	for k, v := range m.handlers {
		handlers[k] = v
	}
	for k, v := range m.filters {
		filters[k] = v
	}
	m.mu.Unlock()

	for id, handler := range handlers {
		if filter, ok := filters[id]; ok {
			if !filter(event) {
				continue
			}
		}
		handler(event)
	}
}

func (m *mockEventBus) Metrics() BusMetrics             { return BusMetrics{} }
func (m *mockEventBus) RecentEvents(limit int) []*Event { return nil }
func (m *mockEventBus) Stop()                           {}

// ─── NewSnapshotSubscriber ────────────────────────────

func TestNewSnapshotSubscriber(t *testing.T) {
	t.Run("default config", func(t *testing.T) {
		s := NewSnapshotSubscriber(SnapshotConfig{})
		if s == nil {
			t.Fatal("NewSnapshotSubscriber returned nil")
		}
		if s.cfg.SavePath != "./snapshots" {
			t.Errorf("expected default SavePath=./snapshots, got %q", s.cfg.SavePath)
		}
		if s.cfg.Format != "jpeg" {
			t.Errorf("expected default Format=jpeg, got %q", s.cfg.Format)
		}
		if s.cfg.Quality != 85 {
			t.Errorf("expected default Quality=85, got %d", s.cfg.Quality)
		}
	})

	t.Run("custom config", func(t *testing.T) {
		s := NewSnapshotSubscriber(SnapshotConfig{
			SavePath: "/tmp/snapshots",
			Format:   "png",
			Quality:  90,
		})
		if s == nil {
			t.Fatal("NewSnapshotSubscriber returned nil")
		}
		if s.cfg.SavePath != "/tmp/snapshots" {
			t.Errorf("expected SavePath=/tmp/snapshots, got %q", s.cfg.SavePath)
		}
		if s.cfg.Format != "png" {
			t.Errorf("expected Format=png, got %q", s.cfg.Format)
		}
		if s.cfg.Quality != 90 {
			t.Errorf("expected Quality=90, got %d", s.cfg.Quality)
		}
	})

	t.Run("zero quality defaults to 85", func(t *testing.T) {
		s := NewSnapshotSubscriber(SnapshotConfig{Quality: 0})
		if s.cfg.Quality != 85 {
			t.Errorf("expected Quality=85 (default), got %d", s.cfg.Quality)
		}
	})

	t.Run("negative quality defaults to 85", func(t *testing.T) {
		s := NewSnapshotSubscriber(SnapshotConfig{Quality: -1})
		if s.cfg.Quality != 85 {
			t.Errorf("expected Quality=85 (default), got %d", s.cfg.Quality)
		}
	})
}

// ─── Register / Unregister ────────────────────────────

func TestSnapshotSubscriber_Register(t *testing.T) {
	mockBus := newMockEventBus()
	s := NewSnapshotSubscriber(SnapshotConfig{
		SavePath: t.TempDir(),
	})

	s.Register(mockBus)

	if s.subscriptionID == 0 {
		t.Fatal("expected non-zero subscriptionID after Register")
	}

	// Verify the subscription exists in the mock bus
	mockBus.mu.Lock()
	_, ok := mockBus.handlers[s.subscriptionID]
	mockBus.mu.Unlock()
	if !ok {
		t.Error("subscription handler not found in mock bus")
	}
}

func TestSnapshotSubscriber_Register_WithPriorityFilter(t *testing.T) {
	mockBus := newMockEventBus()
	s := NewSnapshotSubscriber(SnapshotConfig{
		SavePath:    t.TempDir(),
		MinPriority: PriorityHigh,
	})

	s.Register(mockBus)

	// Access the stored filter directly from mock bus
	mockBus.mu.Lock()
	filter, ok := mockBus.filters[s.subscriptionID]
	mockBus.mu.Unlock()
	if !ok {
		t.Fatal("expected a filter to be stored for the subscription")
	}

	// Test the filter directly
	if filter(&Event{Priority: PriorityLow}) {
		t.Error("low-priority event should be filtered out")
	}
	if !filter(&Event{Priority: PriorityHigh}) {
		t.Error("high-priority event should pass filter")
	}
	if !filter(&Event{Priority: PriorityCritical}) {
		t.Error("critical-priority event should pass filter")
	}
}

func TestSnapshotSubscriber_Unregister(t *testing.T) {
	mockBus := newMockEventBus()
	s := NewSnapshotSubscriber(SnapshotConfig{SavePath: t.TempDir()})

	s.Register(mockBus)
	s.Unregister(mockBus)

	if s.subscriptionID != 0 {
		t.Errorf("expected subscriptionID=0 after Unregister, got %d", s.subscriptionID)
	}
}

func TestSnapshotSubscriber_Unregister_BeforeRegister(t *testing.T) {
	mockBus := newMockEventBus()
	s := NewSnapshotSubscriber(SnapshotConfig{SavePath: t.TempDir()})

	// Unregister before Register should not panic
	s.Unregister(mockBus)
}

// ─── Handle ───────────────────────────────────────────

func TestSnapshotSubscriber_Handle_CreatesFile(t *testing.T) {
	dir := t.TempDir()
	s := NewSnapshotSubscriber(SnapshotConfig{SavePath: dir})

	event := &Event{
		Type:      EventROIEnter,
		ChannelID: "ch1",
		TrackID:   42,
		Timestamp: time.Date(2026, 7, 22, 10, 30, 0, 0, time.UTC),
		Attributes: map[string]any{
			"action_type": "snapshot",
		},
	}

	s.Handle(event)

	// Verify a JSON file was created
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir failed: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("expected at least one snapshot file to be created")
	}

	// Verify file name contains channel ID and track ID
	found := false
	for _, e := range entries {
		if strings.Contains(e.Name(), "ch1") && strings.Contains(e.Name(), "42") && strings.HasSuffix(e.Name(), ".json") {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected snapshot file with channel ID and track ID, got: %v", entries)
	}
}

func TestSnapshotSubscriber_Handle_WithCustomSavePath(t *testing.T) {
	dir := t.TempDir()
	subDir := filepath.Join(dir, "custom_subdir")
	s := NewSnapshotSubscriber(SnapshotConfig{SavePath: dir})

	event := &Event{
		Type:      EventROIEnter,
		ChannelID: "ch1",
		TrackID:   1,
		Timestamp: time.Now(),
		Attributes: map[string]any{
			"action_type": "snapshot",
			"save_path":   subDir,
		},
	}

	s.Handle(event)

	// Verify file was created in subDir
	entries, err := os.ReadDir(subDir)
	if err != nil {
		t.Fatalf("expected custom save_path dir to be created: %v", err)
	}
	if len(entries) == 0 {
		t.Error("expected snapshot file in custom save_path")
	}
}

func TestSnapshotSubscriber_NoActionTypeFilter(t *testing.T) {
	dir := t.TempDir()
	mockBus := newMockEventBus()
	s := NewSnapshotSubscriber(SnapshotConfig{SavePath: dir})

	s.Register(mockBus)

	// Event without snapshot action_type should be filtered by the Register wrapper
	mockBus.Publish(&Event{
		Type:      EventROIEnter,
		ChannelID: "ch1",
		TrackID:   1,
		Timestamp: time.Now(),
		// No attributes — Register wrapper checks action_type=="snapshot"
	})

	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Errorf("expected no snapshot files without snapshot action_type, got %d", len(entries))
	}
}

func TestSnapshotSubscriber_Handle_WithDetection(t *testing.T) {
	dir := t.TempDir()
	s := NewSnapshotSubscriber(SnapshotConfig{SavePath: dir})

	event := &Event{
		Type:      EventIntrusion,
		ChannelID: "ch1",
		TrackID:   42,
		Timestamp: time.Now(),
		Detection: &types.Detection{
			ClassID:   1,
			ClassName: "person",
			Score:     0.95,
			TrackID:   42,
		},
		Attributes: map[string]any{
			"action_type": "snapshot",
		},
	}

	s.Handle(event)

	// Verify file was created
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir failed: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("expected snapshot file with detection info")
	}
}

func TestSnapshotSubscriber_Handle_MkdirFailureNoPanic(t *testing.T) {
	blocked := filepath.Join(t.TempDir(), "blocked")
	if err := os.WriteFile(blocked, []byte("file"), 0644); err != nil {
		t.Fatalf("create blocking file: %v", err)
	}

	s := NewSnapshotSubscriber(SnapshotConfig{SavePath: filepath.Join(blocked, "snapshots")})
	event := &Event{
		Type:      EventROIEnter,
		ChannelID: "ch1",
		TrackID:   1,
		Timestamp: time.Now(),
		Attributes: map[string]any{
			"action_type": "snapshot",
		},
	}

	s.Handle(event)

	info, err := os.Stat(blocked)
	if err != nil {
		t.Fatalf("stat blocking file: %v", err)
	}
	if info.IsDir() {
		t.Fatal("snapshot handling must not replace an existing file with a directory")
	}
	data, err := os.ReadFile(blocked)
	if err != nil {
		t.Fatalf("read blocking file: %v", err)
	}
	if string(data) != "file" {
		t.Fatalf("blocking file contents changed: %q", data)
	}
}

// ─── Register then Handle via bus ─────────────────────

func TestSnapshotSubscriber_HandleViaBus(t *testing.T) {
	dir := t.TempDir()
	mockBus := newMockEventBus()
	s := NewSnapshotSubscriber(SnapshotConfig{SavePath: dir})

	s.Register(mockBus)

	event := &Event{
		Type:      EventROIEnter,
		ChannelID: "ch1",
		TrackID:   1,
		Timestamp: time.Now(),
		Attributes: map[string]any{
			"action_type": "snapshot",
		},
	}

	mockBus.Publish(event)

	entries, _ := os.ReadDir(dir)
	if len(entries) == 0 {
		t.Error("expected snapshot file to be created via bus publish")
	}
}

// ─── Thread safety ────────────────────────────────────

func TestSnapshotSubscriber_Concurrent(t *testing.T) {
	dir := t.TempDir()
	s := NewSnapshotSubscriber(SnapshotConfig{SavePath: dir})

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			event := &Event{
				Type:      EventROIEnter,
				ChannelID: "ch1",
				TrackID:   idx,
				Timestamp: time.Now(),
				Attributes: map[string]any{
					"action_type": "snapshot",
				},
			}
			s.Handle(event)
		}(i)
	}
	wg.Wait()

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir failed: %v", err)
	}
	if len(entries) == 0 {
		t.Error("expected snapshot files to be created concurrently")
	}
}

// ─── Config tracking ──────────────────────────────────

func TestSnapshotSubscriber_SubscriberInterface(t *testing.T) {
	var sub EventSubscriber = NewSnapshotSubscriber(SnapshotConfig{})
	_ = sub // compile-time interface check
}
