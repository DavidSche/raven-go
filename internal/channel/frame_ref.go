package channel

import (
	"sync/atomic"
)

type FrameRef struct {
	frame         *Frame
	refCount      int32
	onFree        func(*Frame)
	skipInference int32 // atomic: 1 = skip inference, 0 = normal
}

func NewFrameRef(frame *Frame, onFree func(*Frame)) *FrameRef {
	return &FrameRef{
		frame:    frame,
		refCount: 1,
		onFree:   onFree,
	}
}

func (fr *FrameRef) Acquire() *FrameRef {
	if atomic.AddInt32(&fr.refCount, 1) <= 1 {
		atomic.AddInt32(&fr.refCount, -1)
		return nil
	}
	return fr
}

func (fr *FrameRef) Release() {
	if atomic.AddInt32(&fr.refCount, -1) == 0 {
		if fr.onFree != nil {
			fr.onFree(fr.frame)
		}
		fr.frame = nil
	}
}

func (fr *FrameRef) GetFrame() *Frame {
	if atomic.LoadInt32(&fr.refCount) <= 0 {
		return nil
	}
	return fr.frame
}

func (fr *FrameRef) RefCount() int32 {
	return atomic.LoadInt32(&fr.refCount)
}

// SetSkipInference marks this frame to skip inference processing.
// Display pipeline still receives the frame, but inference is skipped
// to reduce load when the system is overloaded.
func (fr *FrameRef) SetSkipInference(skip bool) {
	if skip {
		atomic.StoreInt32(&fr.skipInference, 1)
	} else {
		atomic.StoreInt32(&fr.skipInference, 0)
	}
}

// SkipInference returns whether this frame should skip inference.
func (fr *FrameRef) SkipInference() bool {
	return atomic.LoadInt32(&fr.skipInference) == 1
}
