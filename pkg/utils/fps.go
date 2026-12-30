package utils

import (
	"sync"
	"time"
)

type FPSCounter struct {
	timestamps []time.Time
	head       int
	count      int
	window     int
	mu         sync.Mutex
}

func NewFPSCounter(window int) *FPSCounter {
	return &FPSCounter{
		timestamps: make([]time.Time, window),
		window:     window,
	}
}

func (f *FPSCounter) Tick() {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.timestamps[f.head] = time.Now()
	f.head = (f.head + 1) % f.window
	if f.count < f.window {
		f.count++
	}
}

func (f *FPSCounter) FPS() float64 {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.count < 2 {
		return 0.0
	}

	var oldest, newest time.Time
	if f.count < f.window {
		oldest = f.timestamps[0]
		newest = f.timestamps[f.count-1]
	} else {
		oldest = f.timestamps[f.head]
		newest = f.timestamps[(f.head-1+f.window)%f.window]
	}

	duration := newest.Sub(oldest).Seconds()
	if duration < 1e-6 {
		return 0.0
	}

	return float64(f.count-1) / duration
}
