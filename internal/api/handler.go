package api

import (
	"context"
	"sync"
	"time"

	"github.com/DavidSche/raven-go/internal/channel"
	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
	"github.com/DavidSche/raven-go/internal/pipeline"
	"github.com/DavidSche/raven-go/internal/scenario"
	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
	internalwebrtc "github.com/DavidSche/raven-go/internal/webrtc"
	"github.com/DavidSche/raven-go/pkg/events"
	"github.com/DavidSche/raven-go/pkg/logger"

	"go.uber.org/zap"
)

type Handler struct {
	channelManager       *channel.Manager
	channelService       *channel.Service
	inferenceManager     *inference.Manager
	webrtcEndpoint       *internalwebrtc.Endpoint
	eventBus             events.EventBus
	wsSubscriber         *events.WebSocketSubscriber
	config               *config.Config
	dataStore            store.Store
	scenarioMgr          *scenario.Manager
	activeSubscribers    map[string]events.EventSubscriber
	activeSubscribersMu  sync.Mutex
	scenarioRestoreDelay time.Duration
	log                  *zap.SugaredLogger
}

func NewHandler(cfg *config.Config, channelMgr *channel.Manager, inferenceMgr *inference.Manager, webrtcEp *internalwebrtc.Endpoint, dataStore store.Store, eventBus events.EventBus, wsSubscriber *events.WebSocketSubscriber) *Handler {
	return &Handler{
		channelManager:       channelMgr,
		inferenceManager:     inferenceMgr,
		webrtcEndpoint:       webrtcEp,
		eventBus:             eventBus,
		wsSubscriber:         wsSubscriber,
		config:               cfg,
		dataStore:            dataStore,
		activeSubscribers:    make(map[string]events.EventSubscriber),
		scenarioRestoreDelay: 500 * time.Millisecond,
		log: logger.With(
			zap.String("component", "api_handler"),
		),
	}
}

// SetChannelService 注入 ChannelService 供 Handler 使用。
func (h *Handler) SetChannelService(svc *channel.Service) {
	h.channelService = svc
}

// SetScenarioManager 注入 Scenario Manager。
func (h *Handler) SetScenarioManager(mgr *scenario.Manager) {
	h.scenarioMgr = mgr
}

// getPipeline 从 scenario runtime 获取通道的 ChannelPipeline。
func (h *Handler) getPipeline(channelID string) *pipeline.ChannelPipeline {
	if h.scenarioMgr != nil {
		if rt := h.scenarioMgr.GetChannelRuntime(channelID); rt != nil {
			return rt.GetDetectPipeline()
		}
	}
	return nil
}

// getChannelSnapshotPath 获取通道快照的磁盘路径。
func (h *Handler) getChannelSnapshotPath(channelID string) string {
	return channel.GetChannelSnapshotPath(channelID)
}

// handleInteractionEvent 处理来自前端的交互事件（点击/设置ROI/清除ROI）。
func (h *Handler) handleInteractionEvent(channelID string, event *internalwebrtc.InteractionEvent) {
	switch event.Type {
	case "click":
		obj := event.Obj
		var targetID int
		var clsName string
		if objMap, ok := obj.(map[string]any); ok {
			if id, ok := objMap["trackId"].(float64); ok {
				targetID = int(id)
			}
			if name, ok := objMap["className"].(string); ok {
				clsName = name
			}
		}
		action := event.Action
		if action == "" {
			action = "click"
		}
		h.log.Infow("interaction event",
			"channelID", channelID,
			"eventType", event.Type,
			"action", action,
			"targetID", targetID,
			"className", clsName,
			"x", event.X,
			"y", event.Y,
		)

	case "set_roi":
		if payload, ok := event.Payload.(map[string]any); ok {
			if polygonsData, ok := payload["polygons"].([]any); ok {
				polygons := make([]pipeline.ROIPolygonData, 0, len(polygonsData))
				for _, p := range polygonsData {
					if pMap, ok := p.(map[string]any); ok {
						polygon := pipeline.ROIPolygonData{}
						if id, ok := pMap["id"].(string); ok {
							polygon.ID = id
						}
						if name, ok := pMap["name"].(string); ok {
							polygon.Name = name
						}
						if rule, ok := pMap["rule"].(string); ok {
							polygon.Rule = rule
						}
						if t, ok := pMap["type"].(string); ok {
							polygon.Type = t
						}
						if points, ok := pMap["points"].([]any); ok {
							polygon.Points = make([][]float64, 0, len(points))
							for _, pt := range points {
								if ptArray, ok := pt.([]any); ok && len(ptArray) >= 2 {
									x, _ := ptArray[0].(float64)
									y, _ := ptArray[1].(float64)
									polygon.Points = append(polygon.Points, []float64{x, y})
								}
							}
						}
						if isLine, ok := pMap["isLine"].(bool); ok {
							polygon.IsLine = isLine
						}
						if config, ok := pMap["config"].(map[string]any); ok {
							polygon.Config = config
						}
						polygons = append(polygons, polygon)
					}
				}
				// M28: 通过 ChannelService 设置 ROI，不再直接操作 ROIManager
				if h.channelService != nil {
					ctx := context.Background()
					if err := h.channelService.SetROIPolygons(ctx, channelID, polygons); err != nil {
						logger.Warnw("SetROIPolygons via interaction event failed",
							"channelID", channelID, "error", err)
					}
				}
			}
		}

	case "clear_roi":
		// M28: 通过 ChannelService 清除 ROI，不再直接操作 ROIManager
		if h.channelService != nil {
			ctx := context.Background()
			if err := h.channelService.ClearROI(ctx, channelID); err != nil {
				logger.Warnw("ClearROI via interaction event failed",
					"channelID", channelID, "error", err)
			}
		}

	default:
		h.log.Debugw("unknown interaction event", "channelID", channelID, "eventType", event.Type)
	}
}

func (h *Handler) activateSubscriber(sub *model.SubscriberConfig) {
	bus := h.eventBus
	if bus == nil {
		return
	}

	subscriber, err := events.GlobalSubscriberRegistry().CreateSubscriber(
		sub.Type, sub.ID, sub.Name, sub.Config, sub.EventTypes, sub.Channels,
	)
	if err != nil {
		logger.Errorw("failed to create subscriber", "error", err, "type", sub.Type, "id", sub.ID)
		return
	}

	subscriber.Register(bus)
	h.activeSubscribersMu.Lock()
	h.activeSubscribers[sub.ID] = subscriber
	h.activeSubscribersMu.Unlock()

	logger.Infow("subscriber activated", "id", sub.ID, "type", sub.Type, "name", sub.Name)
}

func (h *Handler) deactivateSubscriber(sub *model.SubscriberConfig) {
	bus := h.eventBus
	if bus == nil {
		return
	}

	h.activeSubscribersMu.Lock()
	subscriber := h.activeSubscribers[sub.ID]
	delete(h.activeSubscribers, sub.ID)
	h.activeSubscribersMu.Unlock()
	if subscriber == nil {
		return
	}

	subscriber.Unregister(bus)

	logger.Infow("subscriber deactivated", "id", sub.ID, "type", sub.Type)
}
