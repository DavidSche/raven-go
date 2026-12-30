package webrtc

import (
	"context"
	"fmt"
	"image"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/pkg/ffmpeg"
	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/types"

	"github.com/pion/webrtc/v4"
)

// Notifier WebRTC 模块通知接口
type Notifier interface {
	EncoderRestart(channelID, message string, meta map[string]any)
	EncoderSuspended(channelID, message string, meta map[string]any)
}

const lostPeerCleanupDelay = 2 * time.Second

// Endpoint 管理所有 WebRTC PeerConnection 和 DisplayBuffer。
type Endpoint struct {
	peerConnections map[string]*PeerConnection
	iceServers      []webrtc.ICEServer
	encoderConfig   *ffmpeg.EncoderConfig
	mu              sync.RWMutex
	ctx             context.Context
	cancel          context.CancelFunc
	channelFrames   map[string]*ChannelFrame
	frameMu         sync.RWMutex
	displayBuffers  map[string]*FrameDisplayBuffer
	displayBufMu    sync.RWMutex
	notifier        Notifier
	log             *zap.SugaredLogger

	// 编码器退避参数（从配置读取）
	encoderRestartConsecutiveErrors int
	encoderSuspendTimeoutCount      int
	encoderBackoffBase              time.Duration
	encoderRetryMinInterval         time.Duration
}

// ChannelFrame 缓存通道的最新帧。
type ChannelFrame struct {
	Image       image.Image
	Detections  []*types.Detection
	FrameID     int64
	Timestamp   time.Time
	FPS         float64
	UpdateCount int64
}

// InteractionEvent 前端交互事件。
type InteractionEvent struct {
	Type    string  `json:"type"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Action  string  `json:"action"`
	Obj     any     `json:"obj"`
	Channel string  `json:"channel"`
	Payload any     `json:"payload"`
}

// VideoFrame 视频帧。
type VideoFrame struct {
	Image  image.Image
	Width  int
	Height int
}

// EndpointConfig WebRTC 端点配置。
type EndpointConfig struct {
	ICEServers []webrtc.ICEServer
}

func valueOrDefault(v, def int) int {
	if v <= 0 {
		return def
	}
	return v
}

func durationOrDefaultMs(ms, defMs int) time.Duration {
	if ms <= 0 {
		ms = defMs
	}
	return time.Duration(ms) * time.Millisecond
}

// NewEndpoint 创建 WebRTC 端点。
func NewEndpoint(cfg *config.WebRTCOutputConfig) (*Endpoint, error) {
	ctx, cancel := context.WithCancel(context.Background())

	iceServers := make([]webrtc.ICEServer, len(cfg.ICEServers))
	for i, server := range cfg.ICEServers {
		iceServers[i] = webrtc.ICEServer{
			URLs:           server.URLs,
			Username:       server.Username,
			Credential:     server.Credential,
			CredentialType: webrtc.ICECredentialTypePassword,
		}
	}

	return &Endpoint{
		peerConnections: make(map[string]*PeerConnection),
		iceServers:      iceServers,
		encoderConfig: &ffmpeg.EncoderConfig{
			Width:       640,
			Height:      480,
			FPS:         30,
			Codec:       normalizeVideoCodec(cfg.VideoCodec),
			Bitrate:     cfg.Bitrate,
			PixelFormat: "rgb24",
		},
		ctx:            ctx,
		cancel:         cancel,
		channelFrames:  make(map[string]*ChannelFrame),
		displayBuffers: make(map[string]*FrameDisplayBuffer),
		log: logger.With(
			zap.String("component", "webrtc_endpoint"),
		),

		encoderRestartConsecutiveErrors: valueOrDefault(cfg.EncoderRestartConsecutiveErrors, 3),
		encoderSuspendTimeoutCount:      valueOrDefault(cfg.EncoderSuspendTimeoutCount, 10),
		encoderBackoffBase:              durationOrDefaultMs(cfg.EncoderBackoffBaseMs, 10000),
		encoderRetryMinInterval:         durationOrDefaultMs(cfg.EncoderRetryMinIntervalMs, 2000),
	}, nil
}

// SetNotifier 设置通知服务
func (e *Endpoint) SetNotifier(n Notifier) {
	e.notifier = n
}

func (e *Endpoint) UpdateChannelFrame(channelID string, frame *ChannelFrame) {
	e.frameMu.Lock()
	e.channelFrames[channelID] = frame
	e.frameMu.Unlock()
}

func (e *Endpoint) GetChannelFrame(channelID string) *ChannelFrame {
	e.frameMu.RLock()
	frame := e.channelFrames[channelID]
	e.frameMu.RUnlock()
	return frame
}

// RemoveChannelFrame 清理该通道的最新帧缓存，防止 channelFrames 随动态 channelID 无界增长。
// 应在通道移除时调用（如 ChannelRuntime.Stop）。map 删除幂等，可重复调用。
func (e *Endpoint) RemoveChannelFrame(channelID string) {
	e.frameMu.Lock()
	delete(e.channelFrames, channelID)
	e.frameMu.Unlock()
}

func (e *Endpoint) InitDisplayBuffer(channelID string, cfg *FrameDisplayBufferConfig) *FrameDisplayBuffer {
	e.displayBufMu.Lock()
	defer e.displayBufMu.Unlock()

	if buf, exists := e.displayBuffers[channelID]; exists {
		return buf
	}

	buf := NewFrameDisplayBuffer(cfg)
	e.displayBuffers[channelID] = buf
	buf.Start()

	e.log.Infow("display buffer initialized for channel", "channelID", channelID)
	return buf
}

func (e *Endpoint) GetDisplayBuffer(channelID string) *FrameDisplayBuffer {
	e.displayBufMu.RLock()
	defer e.displayBufMu.RUnlock()
	return e.displayBuffers[channelID]
}

func (e *Endpoint) RemoveDisplayBuffer(channelID string) {
	e.displayBufMu.Lock()
	defer e.displayBufMu.Unlock()

	if buf, exists := e.displayBuffers[channelID]; exists {
		buf.Stop()
		delete(e.displayBuffers, channelID)
	}
}

func (e *Endpoint) CreatePeerConnection(peerID, channelID string) (*PeerConnection, error) {
	// 锁内快照 + 清理旧连接，锁外创建新连接：pc.Stop() 会等编码 goroutine 退出，
	// 属可阻塞的"重操作"；MediaEngine/PeerConnection/Encoder 的创建也涉及 I/O。
	// 全程持 e.mu 会拖慢所有 WebRTC 管理操作（前端切流、开关预览）。
	e.mu.Lock()

	// 收集需停止的旧连接
	oldPCs := make([]*PeerConnection, 0, 1)
	if pc, exists := e.peerConnections[peerID]; exists {
		oldPCs = append(oldPCs, pc)
		delete(e.peerConnections, peerID)
	}

	// 收集需清理的过期连接（同一 channel 的 stale peers）
	for id, pc := range e.peerConnections {
		if pc.ChannelID != channelID {
			continue
		}
		state := webrtc.PeerConnectionStateClosed
		if pc.Connection != nil {
			state = pc.Connection.ConnectionState()
		}
		if pc.IsRunning() && (state == webrtc.PeerConnectionStateConnected || state == webrtc.PeerConnectionStateConnecting) {
			continue
		}
		oldPCs = append(oldPCs, pc)
		delete(e.peerConnections, id)
	}

	// 释放锁后再停止旧连接和创建新连接
	e.mu.Unlock()

	// 锁外停止旧连接
	for _, pc := range oldPCs {
		pc.Stop()
	}

	// 锁外创建新连接（I/O 密集型）
	mediaEngine := &webrtc.MediaEngine{}
	if err := mediaEngine.RegisterDefaultCodecs(); err != nil {
		return nil, fmt.Errorf("failed to register codecs: %w", err)
	}

	api := webrtc.NewAPI(webrtc.WithMediaEngine(mediaEngine))

	configuration := webrtc.Configuration{
		ICEServers: e.iceServers,
	}

	connection, err := api.NewPeerConnection(configuration)
	if err != nil {
		return nil, fmt.Errorf("failed to create peer connection: %w", err)
	}

	videoTrack, err := webrtc.NewTrackLocalStaticSample(
		webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeVP8},
		"video",
		channelID,
	)
	if err != nil {
		connection.Close()
		return nil, fmt.Errorf("failed to create video track: %w", err)
	}

	_, err = connection.AddTrack(videoTrack)
	if err != nil {
		connection.Close()
		return nil, fmt.Errorf("failed to add track: %w", err)
	}

	pcCtx, pcCancel := context.WithCancel(context.Background())

	encoderCfg := ffmpeg.DefaultEncoderConfig()
	if e.encoderConfig != nil {
		cfgCopy := *e.encoderConfig
		if cfgCopy.Bitrate <= 0 {
			cfgCopy.Bitrate = encoderCfg.Bitrate
		}
		if cfgCopy.Codec == "" {
			cfgCopy.Codec = encoderCfg.Codec
		}
		encoderCfg = &cfgCopy
	}
	encoder := ffmpeg.NewEncoder(encoderCfg)

	pcLog := logger.With(
		zap.String("component", "webrtc_peer"),
		zap.String("peerID", peerID),
		zap.String("channelID", channelID),
	)

	pc := &PeerConnection{
		ID:            peerID,
		ChannelID:     channelID,
		Connection:    connection,
		VideoTrack:    videoTrack,
		DataChannel:   nil,
		FrameChannel:  make(chan *VideoFrame, 2),
		MetadataQueue: make(chan *types.InferenceResult, 4),
		LastFrameTime: time.Now(),
		ctx:           pcCtx,
		cancel:        pcCancel,
		encoder:       encoder,
		frameWidth:    640,
		frameHeight:   480,
		endpoint:      e,
		log:           pcLog,
		createdAt:     time.Now(),

		encoderRestartConsecutiveErrors: e.encoderRestartConsecutiveErrors,
		encoderSuspendTimeoutCount:      e.encoderSuspendTimeoutCount,
		encoderBackoffBase:              e.encoderBackoffBase,
		encoderRetryMinInterval:         e.encoderRetryMinInterval,
		mediaReadyCh:                    make(chan struct{}),
	}

	connection.OnDataChannel(func(dc *webrtc.DataChannel) {
		pc.log.Infow("data channel received", "label", dc.Label())
		pc.mu.Lock()
		pc.DataChannel = dc
		pc.mu.Unlock()

		dc.OnOpen(func() {
			pc.log.Infow("data channel opened")
			pc.wg.Add(1)
			go pc.metadataSender()
		})

		dc.OnClose(func() {
			pc.log.Infow("data channel closed")
		})

		dc.OnMessage(func(msg webrtc.DataChannelMessage) {
			pc.handleDataChannelMessage(msg.Data)
		})
	})

	connection.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		pc.log.Infow("connection state changed", "state", state.String())
		if state == webrtc.PeerConnectionStateConnected {
			pc.connectedAt = time.Now()
			pc.mediaReadyOnce.Do(func() {
				close(pc.mediaReadyCh)
			})
		}

		switch state {
		case webrtc.PeerConnectionStateFailed,
			webrtc.PeerConnectionStateClosed,
			webrtc.PeerConnectionStateDisconnected:
			pc.log.Warnw("peer connection lost, scheduling cleanup",
				"state", state.String(),
				"peerID", peerID,
				"channelID", channelID,
			)
			go func() {
				timer := time.NewTimer(lostPeerCleanupDelay)
				defer timer.Stop()
				select {
				case <-e.ctx.Done():
					return
				case <-timer.C:
				}
				if pc.isLost() {
					pc.log.Warnw("peer connection confirmed lost, stopping",
						"peerID", peerID, "channelID", channelID)
					e.stopLostPeerConnection(pc)
				}
			}()
		}
	})

	// 新连接注册到 map（需要短持锁）
	e.mu.Lock()
	e.peerConnections[peerID] = pc
	e.mu.Unlock()

	e.log.Infow("peer connection created",
		"peerID", peerID,
		"channelID", channelID,
		"activePeersForChannel", e.countChannelPeersLocked(channelID),
	)

	return pc, nil
}

//nolint:unused // 测试辅助函数：在 endpoint_test.go 中通过 CreatePeerConnection 间接验证 stale peer 清理逻辑
func (e *Endpoint) pruneStaleChannelPeersLocked(channelID string) {
	for id, pc := range e.peerConnections {
		if pc.ChannelID != channelID {
			continue
		}
		state := webrtc.PeerConnectionStateClosed
		if pc.Connection != nil {
			state = pc.Connection.ConnectionState()
		}
		if pc.IsRunning() && (state == webrtc.PeerConnectionStateConnected || state == webrtc.PeerConnectionStateConnecting) {
			continue
		}

		e.log.Infow("pruning stale peer connection",
			"peerID", id,
			"channelID", channelID,
			"state", state.String(),
		)
		pc.Stop()
		delete(e.peerConnections, id)
	}
}

func (e *Endpoint) countChannelPeersLocked(channelID string) int {
	count := 0
	for _, pc := range e.peerConnections {
		if pc.ChannelID == channelID {
			count++
		}
	}
	return count
}

func (e *Endpoint) GetPeerConnection(peerID string) (*PeerConnection, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	pc, exists := e.peerConnections[peerID]
	return pc, exists
}

func (e *Endpoint) ClosePeerConnection(peerID string) error {
	// 锁内取出引用后释放锁，锁外停止：pc.Stop() 可阻塞。
	e.mu.Lock()
	pc, exists := e.peerConnections[peerID]
	if !exists {
		e.mu.Unlock()
		return fmt.Errorf("peer connection %s not found", peerID)
	}
	delete(e.peerConnections, peerID)
	e.mu.Unlock()

	pc.Stop()
	return nil
}

func (e *Endpoint) CloseAll() {
	e.cancel()

	// 锁内快照 peerConnections + displayBuffers 后释放锁，锁外停止：
	// pc.Stop() 和 buf.Stop() 可阻塞（等待编码/goroutine 退出）。
	// channelFrames 的清理无阻塞操作，仍可在锁内完成。
	e.mu.Lock()
	pcs := make([]*PeerConnection, 0, len(e.peerConnections))
	for _, pc := range e.peerConnections {
		pcs = append(pcs, pc)
	}
	e.peerConnections = make(map[string]*PeerConnection)

	e.displayBufMu.Lock()
	bufs := make([]*FrameDisplayBuffer, 0, len(e.displayBuffers))
	for _, buf := range e.displayBuffers {
		bufs = append(bufs, buf)
	}
	e.displayBuffers = make(map[string]*FrameDisplayBuffer)
	e.displayBufMu.Unlock()

	e.frameMu.Lock()
	for chID := range e.channelFrames {
		delete(e.channelFrames, chID)
	}
	e.frameMu.Unlock()
	e.mu.Unlock()

	for _, pc := range pcs {
		pc.Stop()
	}

	for _, buf := range bufs {
		buf.Stop()
	}
}

func (e *Endpoint) GetPeerConnectionsByChannel(channelID string) []*PeerConnection {
	e.mu.RLock()
	defer e.mu.RUnlock()

	var connections []*PeerConnection
	for _, pc := range e.peerConnections {
		if pc.ChannelID == channelID {
			connections = append(connections, pc)
		}
	}
	return connections
}

func (pc *PeerConnection) isLost() bool {
	if pc == nil || pc.Connection == nil {
		return true
	}
	switch pc.Connection.ConnectionState() {
	case webrtc.PeerConnectionStateFailed,
		webrtc.PeerConnectionStateClosed,
		webrtc.PeerConnectionStateDisconnected:
		return true
	default:
		return false
	}
}

func (e *Endpoint) stopLostPeerConnection(pc *PeerConnection) bool {
	if !pc.isLost() {
		return false
	}

	e.mu.Lock()
	current, exists := e.peerConnections[pc.ID]
	if !exists || current != pc {
		e.mu.Unlock()
		return false
	}
	delete(e.peerConnections, pc.ID)
	e.mu.Unlock()

	pc.Stop()
	return true
}

func normalizeVideoCodec(codec string) string {
	switch strings.ToLower(codec) {
	case "vp8":
		return "vp8"
	case "vp9":
		return "vp9"
	case "h264":
		return "h264"
	default:
		return "vp8"
	}
}
