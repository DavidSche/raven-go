package events

import (
	"encoding/json"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/pkg/logger"

	"github.com/gorilla/websocket"
)

const (
	// wsWriteTimeout is the timeout for writing a message to a WebSocket client.
	wsWriteTimeout = 10 * time.Second
	// wsPongTimeout is the timeout for waiting for a pong response.
	wsPongTimeout = 60 * time.Second
	// wsPingInterval is the interval between ping messages.
	wsPingInterval = (wsPongTimeout * 9) / 10
	// wsClientQueueSize is the per-client event queue size.
	wsClientQueueSize = 64
	// wsMaxMessageSize is the maximum size of a message sent to the client.
	wsMaxMessageSize = 0 // unlimited
)

// WebSocketConfig holds the configuration for a WebSocket subscriber.
type WebSocketConfig struct {
	MinPriority EventPriority
}

// wsClient represents a single WebSocket connection.
type wsClient struct {
	id       string
	conn     *websocket.Conn
	outbound chan *Event
	done     chan struct{}
}

// WebSocketSubscriber implements EventSubscriber and broadcasts events
// to all connected WebSocket clients in real time.
type WebSocketSubscriber struct {
	cfg               WebSocketConfig
	clients           map[string]*wsClient
	mu                sync.RWMutex
	subscriptionID    uint64
	log               *zap.SugaredLogger
	onClientConnected func(*wsClient)
	onClientRemoved   func(*wsClient)

	// upgrader for HTTP → WebSocket upgrade
	upgrader websocket.Upgrader

	// stats
	publishedCount uint64
	droppedCount   uint64
	connectedCount uint64
	totalConnCount uint64
}

// NewWebSocketSubscriber creates a new WebSocket subscriber.
func NewWebSocketSubscriber(cfg WebSocketConfig) *WebSocketSubscriber {
	if cfg.MinPriority == 0 {
		cfg.MinPriority = PriorityNormal
	}
	return &WebSocketSubscriber{
		cfg:     cfg,
		clients: make(map[string]*wsClient),
		upgrader: websocket.Upgrader{
			ReadBufferSize:  1024,
			WriteBufferSize: 4096,
			CheckOrigin:     func(r *http.Request) bool { return true },
		},
		log: logger.With(zap.String("component", "websocket_subscriber")),
	}
}

// Register subscribes to the EventBus with a priority filter.
func (s *WebSocketSubscriber) Register(bus EventBus) {
	filter := PriorityFilter(s.cfg.MinPriority)
	s.subscriptionID = bus.SubscribeWithFilter(func(event *Event) {
		s.broadcast(event)
	}, filter)
}

// Unregister removes the subscription from the EventBus.
func (s *WebSocketSubscriber) Unregister(bus EventBus) {
	if s.subscriptionID > 0 {
		bus.Unsubscribe(s.subscriptionID)
		s.subscriptionID = 0
	}
}

// HandleUpgrade handles the HTTP → WebSocket upgrade request.
// This should be called from an HTTP handler.
func (s *WebSocketSubscriber) HandleUpgrade(w http.ResponseWriter, r *http.Request) {
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		s.log.Warnw("websocket upgrade failed", "error", err, "remote", r.RemoteAddr)
		return
	}

	clientID := conn.RemoteAddr().String() + "_" + time.Now().Format("150405.000000")
	client := &wsClient{
		id:       clientID,
		conn:     conn,
		outbound: make(chan *Event, wsClientQueueSize),
		done:     make(chan struct{}),
	}

	s.mu.Lock()
	s.clients[clientID] = client
	s.mu.Unlock()

	atomic.AddUint64(&s.totalConnCount, 1)
	atomic.AddUint64(&s.connectedCount, 1)
	if s.onClientConnected != nil {
		s.onClientConnected(client)
	}

	s.log.Infow("websocket client connected",
		"clientID", clientID,
		"remote", conn.RemoteAddr().String(),
		"totalClients", s.clientCount(),
	)

	// Start write pump
	go s.writePump(client)

	// Start read pump (for pong handling and close detection)
	go s.readPump(client)
}

// Stats returns current WebSocket subscriber statistics.
func (s *WebSocketSubscriber) Stats() map[string]any {
	return map[string]any{
		"connected_clients": atomic.LoadUint64(&s.connectedCount),
		"total_connections": atomic.LoadUint64(&s.totalConnCount),
		"published_count":   atomic.LoadUint64(&s.publishedCount),
		"dropped_count":     atomic.LoadUint64(&s.droppedCount),
	}
}

// broadcast sends an event to all connected clients.
func (s *WebSocketSubscriber) broadcast(event *Event) {
	atomic.AddUint64(&s.publishedCount, 1)

	s.mu.RLock()
	clients := make([]*wsClient, 0, len(s.clients))
	for _, c := range s.clients {
		clients = append(clients, c)
	}
	s.mu.RUnlock()

	for _, client := range clients {
		select {
		case client.outbound <- event:
		default:
			atomic.AddUint64(&s.droppedCount, 1)
			// Client is too slow, drop the event for this client
		}
	}
}

// writePump pumps events from the outbound channel to the WebSocket connection.
func (s *WebSocketSubscriber) writePump(client *wsClient) {
	ticker := time.NewTicker(wsPingInterval)
	defer func() {
		ticker.Stop()
		s.removeClient(client)
		client.conn.Close()
	}()

	for {
		select {
		case <-client.done:
			return
		case event, ok := <-client.outbound:
			if !ok {
				// Channel closed
				_ = client.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			data, err := json.Marshal(event)
			if err != nil {
				continue
			}
			_ = client.conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
			if err := client.conn.WriteMessage(websocket.TextMessage, data); err != nil {
				s.log.Debugw("websocket write failed", "clientID", client.id, "error", err)
				return
			}
		case <-ticker.C:
			_ = client.conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
			if err := client.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

// readPump reads messages from the WebSocket connection (mainly for pong and close).
func (s *WebSocketSubscriber) readPump(client *wsClient) {
	defer func() {
		close(client.done)
	}()

	client.conn.SetReadLimit(wsMaxMessageSize)
	_ = client.conn.SetReadDeadline(time.Now().Add(wsPongTimeout))
	client.conn.SetPongHandler(func(string) error {
		_ = client.conn.SetReadDeadline(time.Now().Add(wsPongTimeout))
		return nil
	})

	for {
		_, _, err := client.conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseNormalClosure) {
				s.log.Debugw("websocket read error", "clientID", client.id, "error", err)
			}
			return
		}
	}
}

// removeClient removes a client from the subscriber and updates stats.
func (s *WebSocketSubscriber) removeClient(client *wsClient) {
	s.mu.Lock()
	delete(s.clients, client.id)
	s.mu.Unlock()

	atomic.AddUint64(&s.connectedCount, ^uint64(0)) // decrement
	if s.onClientRemoved != nil {
		s.onClientRemoved(client)
	}

	s.log.Infow("websocket client disconnected",
		"clientID", client.id,
		"totalClients", s.clientCount(),
	)
}

// clientCount returns the current number of connected clients.
func (s *WebSocketSubscriber) clientCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.clients)
}
