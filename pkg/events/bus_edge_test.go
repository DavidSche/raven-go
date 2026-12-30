package events

import (
	"sync"
	"testing"
	"time"

	"go.uber.org/zap"
)

// ─── Publish: drop rate check path ──────────────────────

func TestPublish_DropRateCheck_DropsLowPriority(t *testing.T) {
	// 触发 Publish 中的 drop rate check 路径：
	// 当 dropRate > 0.2 且 event.Priority < PriorityNormal 时，事件被直接丢弃
	bus := NewEventBusWithConfig(&EventBusConfig{QueueSize: 1})
	defer bus.Stop()

	// 慢消费者阻塞队列，产生高丢包率
	slow := make(chan struct{})
	bus.Subscribe(func(e *Event) {
		<-slow
	})
	defer close(slow)

	// 发 128+ 个低优先级事件：
	// - 第一个批次填满队列后开始丢弃
	// - 每 64 次发布触发一次 dropRate 采样
	// - 当 dropRate > 0.2 时，低优先级事件在 Publish 入口直接丢弃
	for i := 0; i < 200; i++ {
		bus.Publish(&Event{Type: "drop_test", Priority: PriorityLow})
	}

	m := bus.Metrics()
	if m.DroppedCount == 0 {
		t.Error("expected some events dropped via drop rate check")
	}
	if m.PublishedCount == 0 {
		t.Error("expected some events published")
	}
}

func TestPublish_DropRateCheck_ProtectsHighPriority(t *testing.T) {
	bus := NewEventBusWithConfig(&EventBusConfig{QueueSize: 1})
	defer bus.Stop()

	slow := make(chan struct{})
	bus.Subscribe(func(e *Event) {
		<-slow
	})
	defer close(slow)

	// 先发大量低优先级填满队列并触发高丢包率
	for i := 0; i < 100; i++ {
		bus.Publish(&Event{Type: "low", Priority: PriorityLow})
	}

	// 高优先级/关键优先级事件即使在丢包率高的状态下也应被发布（不会被丢弃）
	beforePublish := bus.Metrics().PublishedCount
	bus.Publish(&Event{Type: "critical", Priority: PriorityCritical})
	afterPublish := bus.Metrics().PublishedCount

	if afterPublish <= beforePublish {
		t.Error("critical priority event should be published even under high drop rate")
	}
}

// ─── dispatcher: 严格优先级顺序 ─────────────────────────

func TestDispatcher_StrictPriorityOrder(t *testing.T) {
	// 使用最小 eventBus 构造真实调度器和订阅链路，避免全局订阅 goroutine
	// 与测试生命周期耦合；订阅队列保持 FIFO，接收顺序即调度输出顺序。
	bus := &eventBus{
		subscriptions: make(map[uint64]*subscription),
		highCh:        make(chan *Event, 4),
		normalCh:      make(chan *Event, 8),
		lowCh:         make(chan *Event, 4),
		stopCh:        make(chan struct{}),
		queueSize:     4,
		window:        newSlidingWindowCounter(),
		recentRing:    make([]*Event, 200),
		recentMax:     200,
		log:           zap.NewNop().Sugar(),
	}
	received := make(chan EventPriority, 4)
	sub := &subscription{
		id:      1,
		handler: func(event *Event) { received <- event.Priority },
		queue:   make(chan *Event, 4),
	}
	bus.subscriptions[1] = sub
	bus.wg.Add(1)
	go bus.subscriberLoop(sub)
	defer bus.Stop()

	// 按 低 → 中 → 高 → 关键 顺序发布，但分发应优先处理高优先级
	bus.Publish(&Event{Type: "low", Priority: PriorityLow})
	bus.Publish(&Event{Type: "normal", Priority: PriorityNormal})
	bus.Publish(&Event{Type: "high", Priority: PriorityHigh})
	bus.Publish(&Event{Type: "critical", Priority: PriorityCritical})

	// 预填队列后启动调度器，避免调度器在每个 Publish 后立即消费，
	// 使测试退化为单事件顺序而非跨优先级竞争。
	bus.wg.Add(1)
	go bus.dispatcher()

	var order []EventPriority
	for i := 0; i < 4; i++ {
		select {
		case r := <-received:
			order = append(order, r)
		case <-time.After(time.Second):
			t.Fatalf("timeout waiting for priority event %d", i+1)
		}
	}

	want := []EventPriority{PriorityHigh, PriorityCritical, PriorityNormal, PriorityLow}
	if len(order) != len(want) {
		t.Fatalf("expected %d events, got %d: %v", len(want), len(order), order)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("dispatcher order = %v, want %v", order, want)
		}
	}
}

func TestDispatcher_OnlyLowPriority(t *testing.T) {
	// 只有低优先级事件时，分发器不应死锁
	bus := NewEventBusWithConfig(&EventBusConfig{QueueSize: 4})
	defer bus.Stop()

	received := make(chan struct{}, 4)
	bus.Subscribe(func(e *Event) {
		received <- struct{}{}
	})

	for i := 0; i < 4; i++ {
		bus.Publish(&Event{Type: "low_only", Priority: PriorityLow})
	}

	for i := 0; i < 4; i++ {
		select {
		case <-received:
		case <-time.After(2 * time.Second):
			t.Fatalf("timeout waiting for low-priority event %d", i)
		}
	}
}

// ─── maybeCheckBackpressure ────────────────────────────

func TestBackpressure_CheckAfter1000Dispatches(t *testing.T) {
	// maybeCheckBackpressure 每 1000 次 dispatch 触发一次日志告警
	// 这里验证该路径不会 panic
	bus := NewEventBusWithConfig(&EventBusConfig{QueueSize: 2048})
	defer bus.Stop()

	done := make(chan struct{}, 1)
	bus.Subscribe(func(e *Event) {
		done <- struct{}{}
	})

	// 发布 1050 个事件以确保触发 backpressure check (1000 % 1000 == 0)
	for i := 0; i < 1050; i++ {
		bus.Publish(&Event{Type: EventCustom, Priority: PriorityNormal})
	}

	// 等待所有事件被处理
	for i := 0; i < 1050; i++ {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatalf("timeout waiting for event %d", i+1)
		}
	}
}

// ─── Publish edge case: nil event (already tested briefly) ──

func TestPublish_NilEventNoPanic(t *testing.T) {
	bus := NewEventBus()
	defer bus.Stop()

	// Publish nil 应不 panic
	bus.Publish(nil)
	bus.Publish(nil)
	bus.Publish(nil)

	m := bus.Metrics()
	if m.PublishedCount != 0 {
		t.Errorf("nil events should not be counted as published, got %d", m.PublishedCount)
	}
}

// ─── Publish edge case: zero timestamp ─────────────────

func TestPublish_NoTimestampGetsAutoAssigned(t *testing.T) {
	bus := NewEventBus()
	defer bus.Stop()

	received := make(chan *Event, 1)
	bus.Subscribe(func(e *Event) {
		received <- e
	})

	bus.Publish(&Event{Type: EventROIEnter, ChannelID: "ch1"})

	select {
	case e := <-received:
		if e.Timestamp.IsZero() {
			t.Error("expected auto-assigned Timestamp")
		}
		if e.ChannelID != "ch1" {
			t.Errorf("expected ChannelID=ch1, got %s", e.ChannelID)
		}
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for event")
	}
}

// ─── Metrics concurrency ───────────────────────────────

func TestMetrics_ConcurrentAccess(t *testing.T) {
	bus := NewEventBus()
	defer bus.Stop()

	done := make(chan struct{})
	go func() {
		for i := 0; i < 100; i++ {
			bus.Publish(&Event{Type: EventCustom})
		}
		done <- struct{}{}
	}()
	go func() {
		for i := 0; i < 100; i++ {
			bus.Metrics()
		}
		done <- struct{}{}
	}()
	go func() {
		for i := 0; i < 100; i++ {
			bus.Subscribe(func(e *Event) {})
		}
		done <- struct{}{}
	}()
	go func() {
		for i := 0; i < 100; i++ {
			bus.RecentEvents(5)
		}
		done <- struct{}{}
	}()

	for i := 0; i < 4; i++ {
		<-done
	}
	// 不应 panic 或 race
}

// ─── 多次 Stop ─────────────────────────────────────────

func TestStop_AfterStop(t *testing.T) {
	bus := NewEventBus()

	// 首次 Stop 应正常
	bus.Stop()
	bus.Stop()

	// Stop 后不应 panic
	bus.Publish(&Event{Type: EventROIEnter})
	_ = bus.Subscribe(func(e *Event) {})
	_ = bus.Metrics()
}

func TestStop_Concurrent(t *testing.T) {
	bus := NewEventBus()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			bus.Stop()
		}()
	}
	wg.Wait()
}

// ─── 订阅后立即取消订阅 ─────────────────────────────────

func TestSubscribeThenImmediateUnsubscribe(t *testing.T) {
	bus := NewEventBus()
	defer bus.Stop()

	handled := make(chan struct{}, 1)
	id := bus.Subscribe(func(e *Event) {
		t.Error("should not receive event after unsubscribe")
	})
	bus.Unsubscribe(id)
	bus.Subscribe(func(e *Event) { handled <- struct{}{} })

	bus.Publish(&Event{Type: EventROIEnter, ChannelID: "ch1"})
	select {
	case <-handled:
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for sentinel event")
	}
}

// ─── sliding_window: rotate with elapsed time ──────────

func TestSlidingWindowCounter_RotateAfterTime(t *testing.T) {
	// 验证 rotate 函数正确归零过期桶
	sw := newSlidingWindowCounter()

	// 记录事件
	sw.RecordHandled()
	sw.RecordHandled()
	sw.RecordDropped()

	rate := sw.DropRate()
	if rate == 0 {
		t.Error("expected non-zero drop rate after recording drops")
	}

	// 手动将 lastRot 设置为过去的时间，触发 rotate
	sw.mu.Lock()
	sw.lastRot = time.Now().Add(-6 * time.Second) // 超过 5×1s = 5 个桶
	sw.mu.Unlock()

	// 再次调用 RecordHandled 触发 rotate
	sw.RecordHandled()

	// 所有旧桶已被归零，仅有刚刚记录的 1 个 handled
	rate2 := sw.DropRate()
	if rate2 != 0 {
		t.Errorf("expected DropRate=0 after full rotation, got %f", rate2)
	}
}

func TestSlidingWindowCounter_RotatePartial(t *testing.T) {
	// 验证 rotate 仅部分过期桶归零
	sw := newSlidingWindowCounter()

	// 记录到 2 个桶
	for i := 0; i < 10; i++ {
		sw.RecordHandled()
	}
	for i := 0; i < 5; i++ {
		sw.RecordDropped()
	}

	// 推进 2 秒（2 个桶过期）
	sw.mu.Lock()
	sw.lastRot = time.Now().Add(-2 * time.Second)
	sw.mu.Unlock()

	sw.RecordHandled() // 触发 rotate

	// 应该有 2 个桶被清零，3 个桶保留旧数据 + 1 个新桶
	total, _ := sw.Snapshot()
	if total == 0 {
		t.Error("expected non-zero total after partial rotation")
	}
}

// ─── Publish with explicitly assigned timestamp ────────

func TestPublish_ExplicitTimestampNotOverwritten(t *testing.T) {
	bus := NewEventBus()
	defer bus.Stop()

	received := make(chan *Event, 1)
	bus.Subscribe(func(e *Event) {
		received <- e
	})

	ts := time.Date(2026, 1, 15, 10, 30, 0, 0, time.UTC)
	bus.Publish(&Event{Type: EventCustom, ChannelID: "ch1", Timestamp: ts})

	select {
	case e := <-received:
		if !e.Timestamp.Equal(ts) {
			t.Errorf("expected Timestamp=%v, got %v", ts, e.Timestamp)
		}
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for event")
	}
}

// ─── 大量并发 subscriber ───────────────────────────────

func TestConcurrentSubscribeUnsubscribe(t *testing.T) {
	bus := NewEventBusWithConfig(&EventBusConfig{QueueSize: 256})
	defer bus.Stop()

	var ids []uint64
	for i := 0; i < 50; i++ {
		id := bus.Subscribe(func(e *Event) {})
		ids = append(ids, id)
	}

	// 并发取消订阅
	for _, id := range ids {
		bus.Unsubscribe(id)
	}

	// 并发发布
	done := make(chan struct{})
	for i := 0; i < 10; i++ {
		go func() {
			for j := 0; j < 20; j++ {
				bus.Publish(&Event{Type: EventCustom, Priority: PriorityNormal})
			}
			done <- struct{}{}
		}()
	}
	for i := 0; i < 10; i++ {
		<-done
	}
	// 不应 panic
}
