package scenario

import (
	"sync"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/channel"
	"github.com/DavidSche/raven-go/pkg/logger"
)

type subscriberEntry struct {
	ch     *channel.LatestFrameChannel
	closed bool
}

type FrameDistributor struct {
	subscribers map[string]*subscriberEntry
	mu          sync.RWMutex
	log         *zap.SugaredLogger
}

func NewFrameDistributor() *FrameDistributor {
	return &FrameDistributor{
		subscribers: make(map[string]*subscriberEntry),
		log: logger.With(
			zap.String("component", "frame_distributor"),
		),
	}
}

func (d *FrameDistributor) Subscribe(taskType string, ch *channel.LatestFrameChannel) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.subscribers[taskType] = &subscriberEntry{ch: ch}
}

func (d *FrameDistributor) Unsubscribe(taskType string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if entry, ok := d.subscribers[taskType]; ok {
		entry.closed = true
		delete(d.subscribers, taskType)
	}
}

func (d *FrameDistributor) Distribute(frame *channel.Frame) {
	d.mu.RLock()
	defer d.mu.RUnlock()

	for _, entry := range d.subscribers {
		if entry.closed {
			continue
		}
		fr := channel.NewFrameRef(frame, nil)
		entry.ch.Put(fr)
	}
}

func (d *FrameDistributor) SubscriberCount() int {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return len(d.subscribers)
}
