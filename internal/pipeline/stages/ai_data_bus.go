package stages

import (
	"sync"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/pkg/logger"
)

// SubscribeOptions configures an AIDataBus subscription.
type SubscribeOptions struct {
	ChannelID  string
	TaskType   string
	Priority   int
	BufferSize int
}

// AIDataBusMetrics holds metrics for the AIDataBus.
type AIDataBusMetrics struct {
	PublishCount     uint64
	DropCount        uint64
	SubscribeCount   int
	ValidationReject uint64
}

// AIDataBus is a pub/sub bus for AI inference data.
type AIDataBus interface {
	Publish(data *StageData)
	Subscribe(opts SubscribeOptions) <-chan *StageData
	Unsubscribe(ch <-chan *StageData)
	Latest(channelID string, taskType string) *StageData
	Metrics() AIDataBusMetrics
	Stop()
}

type subscription struct {
	ch       chan *StageData
	opts     SubscribeOptions
	latest   *StageData
	latestMu sync.RWMutex
	closed   bool
}

type aiDataBus struct {
	mu            sync.RWMutex
	subscriptions map[<-chan *StageData]*subscription
	metrics       AIDataBusMetrics
	stopped       bool
	log           *zap.SugaredLogger
}

// NewAIDataBus creates a new AIDataBus.
func NewAIDataBus() AIDataBus {
	bus := &aiDataBus{
		subscriptions: make(map[<-chan *StageData]*subscription),
		log: logger.With(
			zap.String("component", "ai_data_bus"),
		),
	}
	return bus
}

func (b *aiDataBus) Publish(data *StageData) {
	if data == nil {
		return
	}

	b.mu.RLock()
	if b.stopped {
		b.mu.RUnlock()
		return
	}
	b.mu.RUnlock()

	if err := data.Validate(); err != nil {
		b.mu.Lock()
		b.metrics.ValidationReject++
		b.mu.Unlock()
		b.log.Errorw("AIDataBus data contract violation", "error", err)
		return
	}

	b.mu.Lock()
	b.metrics.PublishCount++
	subs := make([]*subscription, 0, len(b.subscriptions))
	for _, sub := range b.subscriptions {
		if sub.opts.ChannelID != "" && sub.opts.ChannelID != data.ChannelID {
			continue
		}
		if sub.opts.TaskType != "" && sub.opts.TaskType != data.TaskType {
			continue
		}
		subs = append(subs, sub)
	}
	b.mu.Unlock()

	for _, sub := range subs {
		sub.latestMu.Lock()
		sub.latest = data
		sub.latestMu.Unlock()

		select {
		case sub.ch <- data:
		default:
			b.mu.Lock()
			b.metrics.DropCount++
			b.mu.Unlock()
		}
	}
}

func (b *aiDataBus) Subscribe(opts SubscribeOptions) <-chan *StageData {
	bufSize := opts.BufferSize
	if bufSize <= 0 {
		bufSize = 8
	}

	ch := make(chan *StageData, bufSize)
	sub := &subscription{
		ch:   ch,
		opts: opts,
	}

	b.mu.Lock()
	b.subscriptions[ch] = sub
	b.metrics.SubscribeCount = len(b.subscriptions)
	b.mu.Unlock()

	return ch
}

func (b *aiDataBus) Unsubscribe(ch <-chan *StageData) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if sub, ok := b.subscriptions[ch]; ok {
		if !sub.closed {
			close(sub.ch)
			sub.closed = true
		}
		delete(b.subscriptions, ch)
		b.metrics.SubscribeCount = len(b.subscriptions)
	}
}

func (b *aiDataBus) Latest(channelID string, taskType string) *StageData {
	b.mu.RLock()
	defer b.mu.RUnlock()

	for _, sub := range b.subscriptions {
		if sub.opts.ChannelID == channelID && sub.opts.TaskType == taskType {
			sub.latestMu.RLock()
			data := sub.latest
			sub.latestMu.RUnlock()
			return data
		}
	}
	return nil
}

func (b *aiDataBus) Metrics() AIDataBusMetrics {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.metrics
}

func (b *aiDataBus) Stop() {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.stopped {
		return
	}
	b.stopped = true

	for ch, sub := range b.subscriptions {
		if !sub.closed {
			close(sub.ch)
			sub.closed = true
		}
		delete(b.subscriptions, ch)
	}
}
