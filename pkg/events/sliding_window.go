package events

import (
	"sync"
	"time"
)

const (
	slidingWindowBucketCount = 5
	slidingWindowBucketDur   = 1 * time.Second
)

type slidingWindowCounter struct {
	mu      sync.Mutex
	buckets [slidingWindowBucketCount]windowBucket
	current int
	lastRot time.Time
}

type windowBucket struct {
	handled uint64
	dropped uint64
}

func newSlidingWindowCounter() *slidingWindowCounter {
	return &slidingWindowCounter{
		lastRot: time.Now(),
	}
}

func (sw *slidingWindowCounter) RecordHandled() {
	sw.mu.Lock()
	defer sw.mu.Unlock()
	sw.rotate()
	sw.buckets[sw.current].handled++
}

func (sw *slidingWindowCounter) RecordDropped() {
	sw.mu.Lock()
	defer sw.mu.Unlock()
	sw.rotate()
	sw.buckets[sw.current].dropped++
}

func (sw *slidingWindowCounter) DropRate() float64 {
	sw.mu.Lock()
	defer sw.mu.Unlock()
	sw.rotate()

	var handled, dropped uint64
	for i := 0; i < slidingWindowBucketCount; i++ {
		handled += sw.buckets[i].handled
		dropped += sw.buckets[i].dropped
	}
	total := handled + dropped
	if total == 0 {
		return 0
	}
	return float64(dropped) / float64(total)
}

func (sw *slidingWindowCounter) Snapshot() (handled, dropped uint64) {
	sw.mu.Lock()
	defer sw.mu.Unlock()
	sw.rotate()

	for i := 0; i < slidingWindowBucketCount; i++ {
		handled += sw.buckets[i].handled
		dropped += sw.buckets[i].dropped
	}
	return
}

func (sw *slidingWindowCounter) rotate() {
	now := time.Now()
	elapsed := now.Sub(sw.lastRot)
	if elapsed < slidingWindowBucketDur {
		return
	}

	steps := int(elapsed / slidingWindowBucketDur)
	if steps > slidingWindowBucketCount {
		steps = slidingWindowBucketCount
	}

	for i := 0; i < steps; i++ {
		sw.current = (sw.current + 1) % slidingWindowBucketCount
		sw.buckets[sw.current] = windowBucket{}
	}

	sw.lastRot = now
}
