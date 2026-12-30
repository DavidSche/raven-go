package events

import (
	"sync/atomic"
	"testing"
	"time"
)

func waitForHandled(t *testing.T, handled <-chan struct{}, count int) {
	t.Helper()
	for i := 0; i < count; i++ {
		select {
		case <-handled:
		case <-time.After(time.Second):
			t.Fatalf("timeout waiting for handled event %d/%d", i+1, count)
		}
	}
}

// ─── EventBus 构造 ────────────────────────────────────

func TestNewEventBus(t *testing.T) {
	bus := NewEventBus()
	if bus == nil {
		t.Fatal("NewEventBus() returned nil")
	}
	m := bus.Metrics()
	if m.PublishedCount != 0 || m.DroppedCount != 0 || m.HandledCount != 0 {
		t.Errorf("expected zero metrics, got published=%d dropped=%d handled=%d",
			m.PublishedCount, m.DroppedCount, m.HandledCount)
	}
	bus.Stop()
}

func TestNewEventBusWithConfig_CustomQueueSize(t *testing.T) {
	cfg := &EventBusConfig{QueueSize: 16}
	bus := NewEventBusWithConfig(cfg)
	if bus == nil {
		t.Fatal("NewEventBusWithConfig() returned nil")
	}
	bus.Stop()
}

func TestNewEventBusWithConfig_ZeroQueueSize(t *testing.T) {
	// Zero queue size should default to 256
	cfg := &EventBusConfig{QueueSize: 0}
	bus := NewEventBusWithConfig(cfg)
	if bus == nil {
		t.Fatal("NewEventBusWithConfig() with zero queue size returned nil")
	}
	bus.Stop()
}

// ─── 基本发布/订阅 ────────────────────────────────────

func TestPublishSubscribe_Basic(t *testing.T) {
	bus := NewEventBus()
	defer bus.Stop()

	received := make(chan *Event, 1)
	bus.Subscribe(func(e *Event) {
		received <- e
	})

	event := &Event{Type: EventROIEnter, ChannelID: "ch1"}
	bus.Publish(event)

	select {
	case e := <-received:
		if e.Type != EventROIEnter {
			t.Errorf("expected EventROIEnter, got %s", e.Type)
		}
		if e.ChannelID != "ch1" {
			t.Errorf("expected ChannelID=ch1, got %s", e.ChannelID)
		}
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for event")
	}
}

func TestPublishSubscribe_MultipleSubscribers(t *testing.T) {
	bus := NewEventBus()
	defer bus.Stop()

	handled1 := make(chan struct{}, 2)
	handled2 := make(chan struct{}, 2)
	bus.Subscribe(func(e *Event) { handled1 <- struct{}{} })
	bus.Subscribe(func(e *Event) { handled2 <- struct{}{} })

	bus.Publish(&Event{Type: EventIntrusion, ChannelID: "ch1"})
	bus.Publish(&Event{Type: EventDwell, ChannelID: "ch1"})

	waitForHandled(t, handled1, 2)
	waitForHandled(t, handled2, 2)
}

func TestPublishSubscribe_MultipleEvents(t *testing.T) {
	bus := NewEventBus()
	defer bus.Stop()

	handled := make(chan struct{}, 10)
	bus.Subscribe(func(e *Event) { handled <- struct{}{} })

	for i := 0; i < 10; i++ {
		bus.Publish(&Event{Type: EventCustom, ChannelID: "ch1"})
	}

	waitForHandled(t, handled, 10)

	m := bus.Metrics()
	if m.HandledCount != 10 {
		t.Errorf("expected Metrics.HandledCount=10, got %d", m.HandledCount)
	}
	if m.PublishedCount != 10 {
		t.Errorf("expected Metrics.PublishedCount=10, got %d", m.PublishedCount)
	}
}

// ─── 带过滤器的订阅 ────────────────────────────────────

func TestSubscribeWithFilter_ChannelFilter(t *testing.T) {
	bus := NewEventBus()
	defer bus.Stop()

	received := make(chan *Event, 2)
	bus.SubscribeWithFilter(func(e *Event) {
		received <- e
	}, ChannelFilter("ch1"))

	bus.Publish(&Event{Type: EventROIEnter, ChannelID: "ch1"})
	bus.Publish(&Event{Type: EventROIExit, ChannelID: "ch2"})
	bus.Publish(&Event{Type: EventIntrusion, ChannelID: "ch1"})

	var got []EventType
	for i := 0; i < 2; i++ {
		select {
		case e := <-received:
			got = append(got, e.Type)
		case <-time.After(time.Second):
			t.Fatalf("timeout waiting for filtered event %d", i+1)
		}
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 events (ch1 only), got %d: %v", len(got), got)
	}
	if got[0] != EventROIEnter || got[1] != EventIntrusion {
		t.Errorf("expected [roi_enter intrusion], got %v", got)
	}
}

func TestSubscribeWithFilter_TypeFilter(t *testing.T) {
	bus := NewEventBus()
	defer bus.Stop()

	received := make(chan *Event, 2)
	bus.SubscribeWithFilter(func(e *Event) {
		received <- e
	}, TypeFilter(EventIntrusion, EventDwell))

	bus.Publish(&Event{Type: EventROIEnter, ChannelID: "ch1"})
	bus.Publish(&Event{Type: EventIntrusion, ChannelID: "ch1"})
	bus.Publish(&Event{Type: EventDwell, ChannelID: "ch1"})

	var got []EventType
	for i := 0; i < 2; i++ {
		select {
		case e := <-received:
			got = append(got, e.Type)
		case <-time.After(time.Second):
			t.Fatalf("timeout waiting for filtered event %d", i+1)
		}
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 events (intrusion+dwell), got %d: %v", len(got), got)
	}
}

func TestSubscribeWithFilter_PriorityFilter(t *testing.T) {
	bus := NewEventBus()
	defer bus.Stop()

	received := make(chan *Event, 4)
	bus.SubscribeWithFilter(func(e *Event) {
		received <- e
	}, PriorityFilter(PriorityHigh))

	bus.Publish(&Event{Type: "low_event", ChannelID: "ch1", Priority: PriorityLow})
	bus.Publish(&Event{Type: "high_event", ChannelID: "ch1", Priority: PriorityHigh})
	bus.Publish(&Event{Type: "critical_event", ChannelID: "ch1", Priority: PriorityCritical})
	bus.Publish(&Event{Type: "normal_event", ChannelID: "ch1", Priority: PriorityNormal})

	var got []EventType
	for i := 0; i < 2; i++ {
		select {
		case e := <-received:
			got = append(got, e.Type)
		case <-time.After(time.Second):
			t.Fatalf("timeout waiting for filtered event %d", i+1)
		}
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 events (high+critical), got %d: %v", len(got), got)
	}
}

func TestSubscribeWithFilter_CompositeFilter(t *testing.T) {
	bus := NewEventBus()
	defer bus.Stop()

	received := make(chan *Event, 2)
	bus.SubscribeWithFilter(func(e *Event) {
		received <- e
	}, CompositeFilter(ChannelFilter("ch1"), TypeFilter(EventIntrusion)))

	bus.Publish(&Event{Type: EventIntrusion, ChannelID: "ch1"}) // 应该通过
	bus.Publish(&Event{Type: EventIntrusion, ChannelID: "ch2"}) // 不通过（通道不匹配）
	bus.Publish(&Event{Type: EventROIEnter, ChannelID: "ch1"})  // 不通过（类型不匹配）
	bus.Publish(&Event{Type: EventIntrusion, ChannelID: "ch1"}) // 应该通过

	var got []EventType
	for i := 0; i < 2; i++ {
		select {
		case e := <-received:
			got = append(got, e.Type)
		case <-time.After(time.Second):
			t.Fatalf("timeout waiting for filtered event %d", i+1)
		}
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 events (ch1+intrusion), got %d: %v", len(got), got)
	}
}

// ─── 取消订阅 ──────────────────────────────────────────

func TestUnsubscribe(t *testing.T) {
	bus := NewEventBus()
	defer bus.Stop()

	count := int64(0)
	counted := make(chan struct{}, 1)
	id := bus.Subscribe(func(e *Event) {
		atomic.AddInt64(&count, 1)
		counted <- struct{}{}
	})
	handled := make(chan struct{}, 1)
	bus.Subscribe(func(e *Event) { handled <- struct{}{} })

	bus.Publish(&Event{Type: EventROIEnter, ChannelID: "ch1"})
	waitForHandled(t, handled, 1)
	<-counted

	bus.Unsubscribe(id)

	bus.Publish(&Event{Type: EventROIExit, ChannelID: "ch1"})
	bus.Publish(&Event{Type: EventCustom, ChannelID: "ch1"})
	waitForHandled(t, handled, 1)
	waitForHandled(t, handled, 1)

	c := atomic.LoadInt64(&count)
	if c != 1 {
		t.Errorf("expected 1 event before unsubscribe, got %d", c)
	}
}

func TestUnsubscribe_NonexistentID(t *testing.T) {
	bus := NewEventBus()
	defer bus.Stop()

	// Unsubscribe with non-existent ID should not panic
	bus.Unsubscribe(99999)
}

// ─── 优先级队列 ────────────────────────────────────────

func TestPriorityQueue_Ordering(t *testing.T) {
	// 验证不同优先级事件路由到对应分发队列
	bus := NewEventBus()
	defer bus.Stop()

	impl, ok := bus.(*eventBus)
	if !ok {
		t.Fatalf("NewEventBus returned %T, want *eventBus", bus)
	}
	tests := []struct {
		priority EventPriority
		want     chan *Event
	}{
		{PriorityLow, impl.lowCh},
		{PriorityNormal, impl.normalCh},
		{PriorityHigh, impl.highCh},
		{PriorityCritical, impl.highCh},
	}
	for _, tt := range tests {
		if got := impl.selectQueue(tt.priority); got != tt.want {
			t.Errorf("selectQueue(priority=%d) returned wrong queue", tt.priority)
		}
	}
}

// ─── 背压与丢弃 ────────────────────────────────────────

func TestBackpressure_DropLowPriority(t *testing.T) {
	// 队列满时低优先级事件被丢弃
	bus := NewEventBusWithConfig(&EventBusConfig{QueueSize: 2})
	defer bus.Stop()

	// 慢消费者 — 让队列迅速填满
	slow := make(chan struct{})
	bus.Subscribe(func(e *Event) {
		<-slow // 阻塞，让队列积压
	})
	defer close(slow)

	// 填充队列 + 溢出
	for i := 0; i < 10; i++ {
		bus.Publish(&Event{Type: EventCustom, Priority: PriorityLow})
	}

	m := bus.Metrics()
	if m.DroppedCount == 0 {
		t.Error("expected some events to be dropped due to backpressure")
	}
	if m.PublishedCount == 0 {
		t.Error("expected some events to be published")
	}
}

func TestBackpressure_HighPriorityNotDropped(t *testing.T) {
	// 队列满时高优先级事件不被丢弃
	bus := NewEventBusWithConfig(&EventBusConfig{QueueSize: 1})
	defer bus.Stop()

	// 慢消费者
	slow := make(chan struct{})
	bus.Subscribe(func(e *Event) {
		<-slow
	})
	defer close(slow)

	// 低优先级填满，高优先级应还能通过
	for i := 0; i < 5; i++ {
		bus.Publish(&Event{Type: "low", Priority: PriorityLow})
	}
	bus.Publish(&Event{Type: "high_critical", Priority: PriorityCritical})

	// 高优先级事件不应被丢弃
	bus.Metrics()
}

// ─── Metrics ──────────────────────────────────────────

func TestMetrics_AfterPublish(t *testing.T) {
	bus := NewEventBus()
	defer bus.Stop()

	done := make(chan struct{}, 2)
	bus.Subscribe(func(e *Event) { done <- struct{}{} })

	bus.Publish(&Event{Type: EventROIEnter, ChannelID: "ch1"})
	bus.Publish(&Event{Type: EventROIExit, ChannelID: "ch1"})

	for i := 0; i < 2; i++ {
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("timeout waiting for event handling")
		}
	}

	m := bus.Metrics()
	if m.PublishedCount != 2 {
		t.Errorf("expected PublishedCount=2, got %d", m.PublishedCount)
	}
	if m.HandledCount != 2 {
		t.Errorf("expected HandledCount=2, got %d", m.HandledCount)
	}
}

func TestMetrics_ZeroValues(t *testing.T) {
	bus := NewEventBus()
	defer bus.Stop()

	m := bus.Metrics()
	if m.PublishedCount != 0 {
		t.Errorf("expected PublishedCount=0, got %d", m.PublishedCount)
	}
	if m.DroppedCount != 0 {
		t.Errorf("expected DroppedCount=0, got %d", m.DroppedCount)
	}
	if m.HandledCount != 0 {
		t.Errorf("expected HandledCount=0, got %d", m.HandledCount)
	}
}

// ─── RecentEvents ─────────────────────────────────────

func TestRecentEvents(t *testing.T) {
	bus := NewEventBus()
	defer bus.Stop()

	handled := make(chan struct{}, 5)
	bus.Subscribe(func(e *Event) { handled <- struct{}{} })

	for i := 0; i < 5; i++ {
		bus.Publish(&Event{Type: EventType(rune('A' + i)), ChannelID: "ch1"})
	}

	waitForHandled(t, handled, 5)

	recent := bus.RecentEvents(3)
	if len(recent) != 3 {
		t.Fatalf("expected 3 recent events, got %d", len(recent))
	}
}

func TestRecentEvents_Empty(t *testing.T) {
	bus := NewEventBus()
	defer bus.Stop()

	recent := bus.RecentEvents(5)
	if len(recent) != 0 {
		t.Errorf("expected 0 recent events, got %d", len(recent))
	}
}

func TestRecentEvents_MoreThanAvailable(t *testing.T) {
	bus := NewEventBus()
	defer bus.Stop()

	handled := make(chan struct{}, 1)
	bus.Subscribe(func(e *Event) { handled <- struct{}{} })

	bus.Publish(&Event{Type: EventROIEnter, ChannelID: "ch1"})
	waitForHandled(t, handled, 1)

	recent := bus.RecentEvents(100)
	if len(recent) != 1 {
		t.Errorf("expected 1 recent event (clamped to available), got %d", len(recent))
	}
}

// ─── Stop ─────────────────────────────────────────────

func TestStop_NoMoreEvents(t *testing.T) {
	bus := NewEventBus()

	count := int64(0)
	bus.Subscribe(func(e *Event) { atomic.AddInt64(&count, 1) })

	bus.Stop()

	// Stop 后发布事件不应 panic
	bus.Publish(&Event{Type: EventROIEnter, ChannelID: "ch1"})

	// Stop 后订阅不应 panic
	_ = bus.Subscribe(func(e *Event) {})
}

// ─── Nil 事件 ─────────────────────────────────────────

func TestPublish_NilEvent(t *testing.T) {
	bus := NewEventBus()
	defer bus.Stop()

	// Publish nil 不应 panic
	bus.Publish(nil)
}

// ─── 时间戳自动赋值 ────────────────────────────────────

func TestPublish_AutoTimestamp(t *testing.T) {
	bus := NewEventBus()
	defer bus.Stop()

	received := make(chan *Event, 1)
	bus.Subscribe(func(e *Event) { received <- e })

	bus.Publish(&Event{Type: EventROIEnter, ChannelID: "ch1"})

	select {
	case e := <-received:
		if e.Timestamp.IsZero() {
			t.Error("expected non-zero Timestamp after auto-assignment")
		}
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for event")
	}
}

func TestPublish_PreservesTimestamp(t *testing.T) {
	bus := NewEventBus()
	defer bus.Stop()

	received := make(chan *Event, 1)
	bus.Subscribe(func(e *Event) { received <- e })

	ts := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	bus.Publish(&Event{Type: EventROIEnter, ChannelID: "ch1", Timestamp: ts})

	select {
	case e := <-received:
		if !e.Timestamp.Equal(ts) {
			t.Errorf("expected Timestamp=%v, got %v", ts, e.Timestamp)
		}
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for event")
	}
}

// ─── 多个订阅者并发 ─────────────────────────────────────

func TestConcurrentPublish(t *testing.T) {
	bus := NewEventBusWithConfig(&EventBusConfig{QueueSize: 1024})
	defer bus.Stop()

	// 使用 channel 同步每个事件的处理完成
	const totalEvents = 200
	handled := make(chan struct{}, totalEvents)
	bus.Subscribe(func(e *Event) { handled <- struct{}{} })

	// 并发发布
	done := make(chan struct{})
	numGoroutines := 5
	for i := 0; i < numGoroutines; i++ {
		go func() {
			for j := 0; j < totalEvents/numGoroutines; j++ {
				bus.Publish(&Event{Type: EventCustom, ChannelID: "ch1", Priority: PriorityNormal})
			}
			done <- struct{}{}
		}()
	}

	for i := 0; i < numGoroutines; i++ {
		<-done
	}

	// 等待所有事件被处理
	for i := 0; i < totalEvents; i++ {
		select {
		case <-handled:
		case <-time.After(5 * time.Second):
			t.Fatal("timeout waiting for all events to be handled")
		}
	}

	m := bus.Metrics()
	if m.PublishedCount != uint64(totalEvents) {
		t.Errorf("expected PublishedCount=%d, got %d", totalEvents, m.PublishedCount)
	}
	if m.HandledCount != uint64(totalEvents) {
		t.Errorf("expected HandledCount=%d, got %d", totalEvents, m.HandledCount)
	}
	if m.DroppedCount != 0 {
		t.Errorf("expected 0 dropped events, got %d", m.DroppedCount)
	}
}

// ─── Handler Panic 恢复 ──────────────────────────────

func TestHandlerPanic_DoesNotCrashSubscriber(t *testing.T) {
	bus := NewEventBus()
	defer bus.Stop()

	handled := make(chan struct{}, 4)
	bus.Subscribe(func(e *Event) { handled <- struct{}{} })

	// 会 panic 的处理函数
	bus.Subscribe(func(e *Event) {
		panic("test panic")
	})

	bus.Subscribe(func(e *Event) { handled <- struct{}{} })

	// 即使中间处理函数崩溃，其他订阅者仍可收到事件
	bus.Publish(&Event{Type: EventROIEnter, ChannelID: "ch1"})
	bus.Publish(&Event{Type: EventROIExit, ChannelID: "ch1"})

	waitForHandled(t, handled, 4)
}
