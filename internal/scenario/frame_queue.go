package scenario

import (
	"sync"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/channel"
	"github.com/DavidSche/raven-go/pkg/logger"
)

const DefaultFrameQueueCapacity = 2

type FrameQueue struct {
	capacity int
	queue    []*channel.FrameRef
	mu       sync.Mutex
	log      *zap.SugaredLogger
}

func NewFrameQueue(capacity int) *FrameQueue {
	if capacity <= 0 {
		capacity = DefaultFrameQueueCapacity
	}
	return &FrameQueue{
		capacity: capacity,
		queue:    make([]*channel.FrameRef, 0, capacity),
		log: logger.With(
			zap.String("component", "frame_queue"),
		),
	}
}

func (q *FrameQueue) Push(frameRef *channel.FrameRef) {
	q.mu.Lock()
	defer q.mu.Unlock()

	if len(q.queue) >= q.capacity {
		old := q.queue[0]
		q.queue = q.queue[1:]
		old.Release()
	}
	q.queue = append(q.queue, frameRef)
}

func (q *FrameQueue) Pop() *channel.FrameRef {
	q.mu.Lock()
	defer q.mu.Unlock()

	if len(q.queue) == 0 {
		return nil
	}
	frameRef := q.queue[0]
	q.queue = q.queue[1:]
	return frameRef
}

func (q *FrameQueue) Len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.queue)
}

func (q *FrameQueue) Clear() {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, fr := range q.queue {
		fr.Release()
	}
	q.queue = q.queue[:0]
}
