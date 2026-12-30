package pipeline

import (
	"sort"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/pkg/logger"
)

type ROIThrottle struct {
	mu         sync.Mutex
	lastInfer  map[int64]time.Time
	interval   time.Duration
	maxEntries int
	log        *zap.SugaredLogger
}

func NewROIThrottle(interval time.Duration, maxEntries int) *ROIThrottle {
	if interval <= 0 {
		interval = 100 * time.Millisecond
	}
	if maxEntries <= 0 {
		maxEntries = 256
	}
	return &ROIThrottle{
		lastInfer:  make(map[int64]time.Time),
		interval:   interval,
		maxEntries: maxEntries,
		log: logger.With(
			zap.String("component", "roi_throttle"),
		),
	}
}

func (t *ROIThrottle) ShouldInfer(trackID int64) bool {
	if trackID <= 0 {
		return true
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	last, exists := t.lastInfer[trackID]
	if exists && time.Since(last) < t.interval {
		return false
	}

	if len(t.lastInfer) >= t.maxEntries {
		t.evictOldestLocked()
	}
	t.lastInfer[trackID] = time.Now()
	return true
}

func (t *ROIThrottle) evictOldestLocked() {
	type entry struct {
		id   int64
		time time.Time
	}
	entries := make([]entry, 0, len(t.lastInfer))
	for id, tm := range t.lastInfer {
		entries = append(entries, entry{id: id, time: tm})
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].time.Before(entries[j].time)
	})
	evictCount := len(entries) / 2
	if evictCount < 1 {
		evictCount = 1
	}
	for i := 0; i < evictCount; i++ {
		delete(t.lastInfer, entries[i].id)
	}
}

func (t *ROIThrottle) Reset() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.lastInfer = make(map[int64]time.Time)
}

func (t *ROIThrottle) Size() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.lastInfer)
}
