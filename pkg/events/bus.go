package events

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/pkg/logger"
)

type BusMetrics struct {
	PublishedCount uint64
	DroppedCount   uint64
	HandledCount   uint64
}

type subscription struct {
	id           uint64
	handler      EventHandler
	filter       EventFilter
	queue        chan *Event
	cancel       chan struct{}
	handledCount uint64
	droppedCount uint64
}

type EventBus interface {
	Publish(event *Event)
	Subscribe(handler EventHandler) uint64
	SubscribeWithFilter(handler EventHandler, filter EventFilter) uint64
	Unsubscribe(id uint64)
	Metrics() BusMetrics
	RecentEvents(limit int) []*Event
	Stop()
}

type eventBus struct {
	subscriptions map[uint64]*subscription
	nextID        uint64
	mu            sync.RWMutex

	highCh   chan *Event
	normalCh chan *Event
	lowCh    chan *Event

	wg       sync.WaitGroup
	stopCh   chan struct{}
	stopOnce sync.Once

	queueSize      int
	publishedCount uint64
	droppedCount   uint64
	handledCount   uint64
	dispatchCount  uint64

	// M21: 周期性采样 DropRate，避免每次 Publish 都获取 slidingWindow.mu 锁
	dropRateCheckCounter uint64 // atomic

	window *slidingWindowCounter

	recentRing  []*Event
	recentHead  int
	recentCount int
	recentMax   int

	log *zap.SugaredLogger
}

type EventBusConfig struct {
	QueueSize int
}

func DefaultEventBusConfig() *EventBusConfig {
	return &EventBusConfig{
		QueueSize: 256,
	}
}

func NewEventBus() EventBus {
	return NewEventBusWithConfig(DefaultEventBusConfig())
}

func NewEventBusWithConfig(cfg *EventBusConfig) EventBus {
	if cfg.QueueSize <= 0 {
		cfg.QueueSize = 256
	}

	bus := &eventBus{
		subscriptions: make(map[uint64]*subscription),
		highCh:        make(chan *Event, cfg.QueueSize),
		normalCh:      make(chan *Event, cfg.QueueSize*2),
		lowCh:         make(chan *Event, cfg.QueueSize),
		stopCh:        make(chan struct{}),
		queueSize:     cfg.QueueSize,
		window:        newSlidingWindowCounter(),
		recentRing:    make([]*Event, 200),
		recentMax:     200,
		log:           logger.With(zap.String("component", "event_bus")),
	}

	bus.wg.Add(1)
	go bus.dispatcher()

	return bus
}

func (b *eventBus) Publish(event *Event) {
	if event == nil {
		return
	}
	if event.Timestamp.IsZero() {
		event.Timestamp = time.Now()
	}

	// M21: 每 64 次发布才采样一次 DropRate，避免热路径每次获取 slidingWindow.mu 锁
	// 首次发布（counter==0）立即检查，之后每 64 次检查一次
	checkCounter := atomic.AddUint64(&b.dropRateCheckCounter, 1)
	if checkCounter == 1 || checkCounter%64 == 0 {
		dropRate := b.window.DropRate()
		if dropRate > 0.2 {
			if event.Priority < PriorityNormal {
				atomic.AddUint64(&b.droppedCount, 1)
				b.window.RecordDropped()
				return
			}
		}
	}

	atomic.AddUint64(&b.publishedCount, 1)

	ch := b.selectQueue(event.Priority)

	select {
	case ch <- cloneEventForBus(event):
	default:
		atomic.AddUint64(&b.droppedCount, 1)
		b.window.RecordDropped()
	}
}

func (b *eventBus) selectQueue(priority EventPriority) chan *Event {
	switch {
	case priority >= PriorityHigh:
		return b.highCh
	case priority == PriorityNormal:
		return b.normalCh
	default:
		return b.lowCh
	}
}

func (b *eventBus) dispatcher() {
	defer b.wg.Done()
	for {
		// m22: 严格优先级选择——先尝试高优先级，再中，再低，全部为空时才阻塞等待。
		// 原实现内层 select 随机选择三个 channel，违反严格优先级语义。
		select {
		case <-b.stopCh:
			return
		case event := <-b.highCh:
			b.dispatch(event)
			continue
		default:
		}
		select {
		case <-b.stopCh:
			return
		case event := <-b.highCh:
			b.dispatch(event)
			continue
		case event := <-b.normalCh:
			b.dispatch(event)
			continue
		default:
		}
		select {
		case <-b.stopCh:
			return
		case event := <-b.highCh:
			b.dispatch(event)
			continue
		case event := <-b.normalCh:
			b.dispatch(event)
			continue
		case event := <-b.lowCh:
			b.dispatch(event)
			continue
		default:
		}
		// 所有 channel 均空，阻塞等待任意可读 channel。
		select {
		case <-b.stopCh:
			return
		case event := <-b.highCh:
			b.dispatch(event)
		case event := <-b.normalCh:
			b.dispatch(event)
		case event := <-b.lowCh:
			b.dispatch(event)
		}
	}
}

func (b *eventBus) dispatch(event *Event) {
	if event == nil {
		return
	}

	b.mu.Lock()
	b.recentRing[b.recentHead] = event
	b.recentHead = (b.recentHead + 1) % b.recentMax
	if b.recentCount < b.recentMax {
		b.recentCount++
	}
	b.mu.Unlock()

	b.mu.RLock()
	subs := make([]*subscription, 0, len(b.subscriptions))
	for _, sub := range b.subscriptions {
		subs = append(subs, sub)
	}
	b.mu.RUnlock()

	for _, sub := range subs {
		if !b.passesFilter(sub, event) {
			continue
		}

		subscriberEvent := cloneEventForBus(event)
		select {
		case sub.queue <- subscriberEvent:
		default:
			atomic.AddUint64(&sub.droppedCount, 1)
			atomic.AddUint64(&b.droppedCount, 1)
			b.window.RecordDropped()
		}
	}

	b.maybeCheckBackpressure()
}

// passesFilter isolates a subscriber filter panic in the dispatcher. The event
// remains visible to recent-ring consumers while the failing subscription is
// treated as non-matching instead of stopping all priority queues.
func (b *eventBus) passesFilter(sub *subscription, event *Event) (matched bool) {
	if sub.filter == nil {
		return true
	}

	defer func() {
		if r := recover(); r != nil {
			b.log.Errorw("subscriber filter panic recovered",
				"subscriptionID", sub.id,
				"eventType", string(event.Type),
				"channelID", event.ChannelID,
				"error", r,
			)
			matched = false
		}
	}()
	return sub.filter(event)
}

func (b *eventBus) maybeCheckBackpressure() {
	count := atomic.AddUint64(&b.dispatchCount, 1)
	if count%1000 != 0 {
		return
	}

	dropRate := b.window.DropRate()
	if dropRate > 0.1 {
		windowHandled, windowDropped := b.window.Snapshot()
		b.log.Warnw("eventbus backpressure warning",
			"dropRate", fmt.Sprintf("%.2f%%", dropRate*100),
			"windowDropped", windowDropped,
			"windowHandled", windowHandled,
			"totalDropped", atomic.LoadUint64(&b.droppedCount),
			"totalHandled", atomic.LoadUint64(&b.handledCount),
		)
	}
}

func (b *eventBus) Subscribe(handler EventHandler) uint64 {
	return b.SubscribeWithFilter(handler, nil)
}

func (b *eventBus) SubscribeWithFilter(handler EventHandler, filter EventFilter) uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()

	id := atomic.AddUint64(&b.nextID, 1)
	sub := &subscription{
		id:      id,
		handler: handler,
		filter:  filter,
		queue:   make(chan *Event, b.queueSize),
		cancel:  make(chan struct{}),
	}
	b.subscriptions[id] = sub

	b.wg.Add(1)
	go b.subscriberLoop(sub)

	return id
}

func (b *eventBus) Unsubscribe(id uint64) {
	b.mu.Lock()
	sub, ok := b.subscriptions[id]
	if ok {
		delete(b.subscriptions, id)
	}
	b.mu.Unlock()

	if ok {
		close(sub.cancel)
	}
}

func (b *eventBus) subscriberLoop(sub *subscription) {
	defer b.wg.Done()
	for {
		select {
		case <-sub.cancel:
			return
		case <-b.stopCh:
			return
		case event := <-sub.queue:
			// C9: handler panic 不应导致订阅 goroutine 永久退出
			// 否则订阅条目仍保留在 subscriptions map 中，queue 持续堆积被静默丢弃，且无日志告警
			func() {
				defer func() {
					if r := recover(); r != nil {
						b.log.Errorw("subscriber handler panic recovered",
							"subscriptionID", sub.id,
							"eventType", string(event.Type),
							"channelID", event.ChannelID,
							"error", r,
						)
					}
				}()
				sub.handler(event)
			}()
			atomic.AddUint64(&sub.handledCount, 1)
			atomic.AddUint64(&b.handledCount, 1)
			b.window.RecordHandled()
		}
	}
}

func (b *eventBus) Metrics() BusMetrics {
	return BusMetrics{
		PublishedCount: atomic.LoadUint64(&b.publishedCount),
		DroppedCount:   atomic.LoadUint64(&b.droppedCount),
		HandledCount:   atomic.LoadUint64(&b.handledCount),
	}
}

func (b *eventBus) RecentEvents(limit int) []*Event {
	b.mu.RLock()
	defer b.mu.RUnlock()

	n := b.recentCount
	if limit > n {
		limit = n
	}
	result := make([]*Event, limit)
	start := b.recentCount - limit
	for i := 0; i < limit; i++ {
		idx := (b.recentHead - n + start + i + b.recentMax) % b.recentMax
		result[i] = cloneEventForBus(b.recentRing[idx])
	}
	return result
}

func (b *eventBus) Stop() {
	b.stopOnce.Do(func() {
		close(b.stopCh)
	})
	b.wg.Wait()

	b.mu.Lock()
	b.subscriptions = make(map[uint64]*subscription)
	b.mu.Unlock()
}
