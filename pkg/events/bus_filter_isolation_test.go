package events

import (
	"testing"
	"time"
)

func TestEventBus_FilterPanic_DoesNotStopDispatcher(t *testing.T) {
	bus := NewEventBus()
	defer bus.Stop()

	panickingID := bus.SubscribeWithFilter(func(*Event) {}, func(*Event) bool {
		panic("filter panic")
	})
	defer bus.Unsubscribe(panickingID)

	handled := make(chan EventType, 2)
	normalID := bus.Subscribe(func(event *Event) {
		handled <- event.Type
	})
	defer bus.Unsubscribe(normalID)

	bus.Publish(&Event{Type: EventCustom, ChannelID: "ch1", Priority: PriorityNormal})
	bus.Publish(&Event{Type: EventROIEnter, ChannelID: "ch1", Priority: PriorityNormal})

	got := make([]EventType, 0, 2)
	for i := 0; i < 2; i++ {
		select {
		case eventType := <-handled:
			got = append(got, eventType)
		case <-time.After(time.Second):
			t.Fatalf("timeout waiting for dispatched event %d/2; got %v", i+1, got)
		}
	}
	if got[0] != EventCustom || got[1] != EventROIEnter {
		t.Fatalf("dispatcher order = %v, want [%v %v]", got, EventCustom, EventROIEnter)
	}

	recent := bus.RecentEvents(2)
	if len(recent) != 2 {
		t.Fatalf("RecentEvents length = %d, want 2", len(recent))
	}
	if recent[0].Type != EventCustom || recent[1].Type != EventROIEnter {
		t.Fatalf("recent order = [%v %v], want [%v %v]",
			recent[0].Type, recent[1].Type, EventCustom, EventROIEnter)
	}
}
