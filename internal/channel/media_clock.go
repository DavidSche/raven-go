package channel

import (
	"sync/atomic"
	"time"
)

type MediaClock struct {
	streamStartWallTime time.Time
	targetFPS           float64
	frameCount          int64
}

func NewMediaClock(targetFPS float64) *MediaClock {
	if targetFPS <= 0 {
		targetFPS = 25
	}
	return &MediaClock{
		streamStartWallTime: time.Now(),
		targetFPS:           targetFPS,
	}
}

func (mc *MediaClock) NextPTS() time.Duration {
	idx := atomic.AddInt64(&mc.frameCount, 1)
	return time.Duration(float64(idx) / mc.targetFPS * float64(time.Second))
}

func (mc *MediaClock) PTSToWallTime(pts time.Duration) time.Time {
	return mc.streamStartWallTime.Add(pts)
}

func (mc *MediaClock) Reset() {
	mc.streamStartWallTime = time.Now()
	atomic.StoreInt64(&mc.frameCount, 0)
}

func (mc *MediaClock) FrameCount() int64 {
	return atomic.LoadInt64(&mc.frameCount)
}
