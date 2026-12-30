package channel

import (
	"sync"
)

type LatestFrameChannel struct {
	mu     sync.Mutex
	frame  *FrameRef
	notify chan struct{}
	closed bool
}

func NewLatestFrameChannel() *LatestFrameChannel {
	return &LatestFrameChannel{
		notify: make(chan struct{}, 1),
	}
}

func (l *LatestFrameChannel) Put(frameRef *FrameRef) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return
	}

	if l.frame != nil {
		l.frame.Release()
	}
	l.frame = frameRef

	select {
	case l.notify <- struct{}{}:
	default:
	}
}

func (l *LatestFrameChannel) Get() *FrameRef {
	l.mu.Lock()
	if l.frame == nil {
		l.mu.Unlock()
		return nil
	}
	fr := l.frame
	l.frame = nil
	l.mu.Unlock()
	return fr
}

func (l *LatestFrameChannel) Notify() <-chan struct{} {
	return l.notify
}

func (l *LatestFrameChannel) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return
	}
	l.closed = true
	if l.frame != nil {
		l.frame.Release()
		l.frame = nil
	}
	close(l.notify)
}
