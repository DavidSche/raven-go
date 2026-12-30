package app

import (
	"context"
	"sync"
	"sync/atomic"

	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/pkg/events"
	"github.com/DavidSche/raven-go/pkg/logger"
)

var (
	globalBusValue atomic.Value
	globalBusOnce  sync.Once

	globalWSSub     *events.WebSocketSubscriber
	globalWSSubOnce sync.Once

	shutdownBusOnce sync.Once // 确保 ShutdownEventBus 仅执行一次
)

func InitEventBus(cfg *events.EventBusConfig) events.EventBus {
	globalBusOnce.Do(func() {
		if cfg == nil {
			cfg = &events.EventBusConfig{
				QueueSize: 512,
			}
		}
		bus := events.NewEventBusWithConfig(cfg)
		globalBusValue.Store(bus)
	})
	v := globalBusValue.Load()
	if v == nil {
		return nil
	}
	return v.(events.EventBus)
}

func GetEventBus() events.EventBus {
	if v := globalBusValue.Load(); v != nil {
		return v.(events.EventBus)
	}
	return nil
}

func ShutdownEventBus() {
	shutdownBusOnce.Do(func() {
		if v := globalBusValue.Load(); v != nil {
			if bus, ok := v.(events.EventBus); ok {
				bus.Stop()
			}
		}
	})
}

// InitWebSocketSubscriber creates and registers the global WebSocket subscriber.
// This should be called after InitEventBus.
func InitWebSocketSubscriber() *events.WebSocketSubscriber {
	globalWSSubOnce.Do(func() {
		bus := InitEventBus(nil)
		wsSub := events.NewWebSocketSubscriber(events.WebSocketConfig{
			MinPriority: events.PriorityNormal,
		})
		wsSub.Register(bus)
		globalWSSub = wsSub
		logger.Infow("websocket subscriber initialized and registered to event bus")
	})
	return globalWSSub
}

func LoadSubscribersFromStore(dataStore store.Store) {
	bus := GetEventBus()
	if bus == nil || dataStore == nil {
		return
	}

	subs, err := dataStore.ListSubscribers(context.Background())
	if err != nil {
		logger.Warnw("failed to load subscribers from store", "error", err)
		return
	}

	for _, sub := range subs {
		if !sub.Enabled {
			continue
		}

		// Skip websocket type — it's managed as a singleton via InitWebSocketSubscriber
		if sub.Type == "websocket" {
			continue
		}

		subscriber, err := events.GlobalSubscriberRegistry().CreateSubscriber(
			sub.Type, sub.ID, sub.Name, sub.Config, sub.EventTypes, sub.Channels,
		)
		if err != nil {
			logger.Warnw("failed to create subscriber from config", "error", err, "type", sub.Type, "id", sub.ID)
			continue
		}

		subscriber.Register(bus)
		logger.Infow("subscriber loaded from store", "id", sub.ID, "type", sub.Type, "name", sub.Name)
	}
}
