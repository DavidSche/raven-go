package channel

import (
	"context"
	"fmt"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/pkg/ffmpeg"
	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/metrics"
	"github.com/DavidSche/raven-go/pkg/types"
	"github.com/DavidSche/raven-go/pkg/utils"
)

type FrameAcceptor interface {
	ShouldAccept(channelID string, currentFPS float64) bool
}

type ChannelState string

const (
	ChannelStateCreated  ChannelState = "created"
	ChannelStateStarting ChannelState = "starting"
	ChannelStateRunning  ChannelState = "running"
	ChannelStateStopping ChannelState = "stopping"
	ChannelStateStopped  ChannelState = "stopped"
	ChannelStateFailed   ChannelState = "failed"
)

type ChannelHealth string

const (
	ChannelHealthHealthy      ChannelHealth = "healthy"
	ChannelHealthDegraded     ChannelHealth = "degraded"
	ChannelHealthReconnecting ChannelHealth = "reconnecting"
	ChannelHealthDisconnected ChannelHealth = "disconnected"
)

type Channel struct {
	ID               string
	Source           string
	State            ChannelState
	Health           ChannelHealth
	frameQueue       chan *Frame
	ctx              context.Context
	cancel           context.CancelFunc
	wg               sync.WaitGroup
	reader           *VideoReader
	mu               sync.RWMutex
	stats            *types.ChannelStatus
	startTime        time.Time
	frameCount       int64
	dropCount        int64
	lastFrameTime    time.Time
	subscribers      []*LatestFrameChannel
	subMu            sync.RWMutex
	overlayCache     *types.OverlayCache
	loadCtrl         FrameAcceptor
	cfg              *ChannelConfig
	log              *zap.SugaredLogger
	onHealthChange   func(channelID string, oldHealth, newHealth ChannelHealth)
	onPermanentError func(channelID string, err error)
}

type ChannelConfig struct {
	FrameQueueSize        int
	TargetFPS             float64
	SourceFPS             float64
	ReadWidth             int
	ReadHeight            int
	CaptureWidth          int
	CaptureHeight         int
	RTSPTransport         string
	ProbeSize             int
	AnalyzeDuration       int
	MaxDelay              int
	MaxRetries            int
	AdaptiveDrop          bool
	QueueThreshold        float64
	ReconnectBaseDelay    time.Duration // 重连基础退避延迟
	ReconnectMaxDelay     time.Duration // 重连最大退避延迟
	ReconnectSlowProbe    int           // 进入慢速探测的重试次数阈值
	ReconnectSlowInterval time.Duration // 慢速探测间隔
	ReadFrameTimeout      time.Duration // 读帧超时
	DecoderStartRetries   int           // 解码器启动内部重试次数
	DecoderStartDelay     time.Duration // 解码器启动重试间隔
	ValidateTimeout       time.Duration // 首帧验证超时
	HealthCheckInterval   time.Duration // 健康检查间隔
	HealthDegradedSec     int           // 无帧超过此秒数标记降级
	HealthDisconnectedSec int           // 无帧超过此秒数标记断线
	StopTimeout           time.Duration // Stop() 等待 goroutine 退出的超时，默认 30s
	ReconnectStopTimeout  time.Duration // Reconnect() 停旧 reader 的超时，默认 15s
}

func NewChannel(id, source string, cfg *ChannelConfig) *Channel {
	ctx, cancel := context.WithCancel(context.Background())
	return &Channel{
		ID:           id,
		Source:       source,
		State:        ChannelStateCreated,
		Health:       ChannelHealthDisconnected,
		frameQueue:   make(chan *Frame, cfg.FrameQueueSize),
		ctx:          ctx,
		cancel:       cancel,
		overlayCache: types.NewOverlayCache(),
		cfg:          cfg,
		stats: &types.ChannelStatus{
			ID:     id,
			Source: source,
			State:  string(ChannelStateCreated),
			Health: string(ChannelHealthDisconnected),
		},
		log: logger.With(
			zap.String("component", "channel"),
			zap.String("channelID", id),
		),
	}
}

func (c *Channel) Start() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	// 幂等守卫：合法前置态 created / stopped / failed
	switch c.State {
	case ChannelStateRunning:
		return nil // 幂等
	case ChannelStateStarting, ChannelStateStopping:
		return fmt.Errorf("channel %s is in %s state, cannot start", c.ID, c.State)
	case ChannelStateCreated, ChannelStateStopped, ChannelStateFailed:
		// 合法，继续
	}

	c.State = ChannelStateStarting
	c.stats.State = string(ChannelStateStarting)

	c.ctx, c.cancel = context.WithCancel(context.Background())
	c.frameQueue = make(chan *Frame, c.cfg.FrameQueueSize)
	c.frameCount = 0
	c.dropCount = 0
	c.startTime = time.Now()

	readerCfg := &VideoReaderConfig{
		FrameQueueSize:      cap(c.frameQueue),
		Reconnect:           true,
		MaxRetries:          c.cfg.MaxRetries,
		RetryDelay:          c.cfg.ReconnectBaseDelay,
		Width:               c.cfg.ReadWidth,
		Height:              c.cfg.ReadHeight,
		CaptureWidth:        c.cfg.CaptureWidth,
		CaptureHeight:       c.cfg.CaptureHeight,
		FPS:                 c.cfg.SourceFPS,
		TargetFPS:           c.cfg.TargetFPS,
		AdaptiveDrop:        c.cfg.AdaptiveDrop,
		QueueThreshold:      c.cfg.QueueThreshold,
		RTSPTransport:       c.cfg.RTSPTransport,
		ProbeSize:           c.cfg.ProbeSize,
		AnalyzeDuration:     c.cfg.AnalyzeDuration,
		MaxDelay:            c.cfg.MaxDelay,
		LoopLocalFile:       ffmpeg.IsLocalFile(c.Source),
		SlowProbeCount:      c.cfg.ReconnectSlowProbe,
		SlowProbeInterval:   c.cfg.ReconnectSlowInterval,
		ReadFrameTimeout:    c.cfg.ReadFrameTimeout,
		DecoderStartRetries: c.cfg.DecoderStartRetries,
		DecoderStartDelay:   c.cfg.DecoderStartDelay,
		ValidateTimeout:     c.cfg.ValidateTimeout,
	}

	reader, err := NewVideoReaderWithConfig(c.ID, c.Source, c.frameQueue, readerCfg)
	if err != nil {
		c.State = ChannelStateFailed
		c.stats.State = string(ChannelStateFailed)
		return fmt.Errorf("failed to create video reader: %w", err)
	}

	c.reader = reader
	c.State = ChannelStateRunning
	c.Health = ChannelHealthHealthy
	c.stats.State = string(ChannelStateRunning)
	c.stats.Health = string(ChannelHealthHealthy)

	// 设置重连回调：断线/恢复/永久错误时通知上层
	reader.SetReconnectCallbacks(
		func() { // onReconnect
			c.setHealth(ChannelHealthReconnecting)
		},
		func() { // onRecovered
			c.setHealth(ChannelHealthHealthy)
		},
		func(err error) { // onPermanentError
			c.setHealth(ChannelHealthDisconnected)
			c.emitPermanentError(err)
		},
	)

	reader.SetStatusCallback(func(status string) {
		c.mu.Lock()
		var newHealth ChannelHealth
		switch status {
		case "running":
			newHealth = ChannelHealthHealthy
		case "connecting", "reconnecting":
			newHealth = ChannelHealthReconnecting
		case "degraded":
			newHealth = ChannelHealthDegraded
		case "stopped", "error":
			newHealth = ChannelHealthDisconnected
		default:
			newHealth = ChannelHealthDegraded
		}
		oldHealth := c.Health
		if oldHealth != newHealth {
			c.Health = newHealth
			c.stats.Health = string(newHealth)
			c.mu.Unlock()
			if c.onHealthChange != nil {
				c.onHealthChange(c.ID, oldHealth, newHealth)
			}
		} else {
			c.mu.Unlock()
		}
	})

	reader.Start()

	c.wg.Add(1)
	go c.decodeLoop()
	c.wg.Add(1)
	go c.healthCheckLoop()

	c.log.Infow("channel started", "source", utils.SanitizeURL(c.Source), "targetFPS", readerCfg.TargetFPS, "maxRetries", readerCfg.MaxRetries)
	return nil
}

func (c *Channel) Stop() {
	c.mu.Lock()
	// 幂等守卫
	switch c.State {
	case ChannelStateStopped, ChannelStateFailed:
		c.mu.Unlock()
		return // 幂等
	case ChannelStateCreated:
		// 未启动直接标记 stopped
		c.State = ChannelStateStopped
		c.stats.State = string(ChannelStateStopped)
		c.mu.Unlock()
		return
	case ChannelStateStopping:
		c.mu.Unlock()
		return // 已在停止中
	}
	c.State = ChannelStateStopping
	c.Health = ChannelHealthDisconnected
	c.stats.State = string(ChannelStateStopping)
	c.stats.Health = string(ChannelHealthDisconnected)
	c.log.Infow("channel stopping...")
	c.mu.Unlock()

	c.cancel()

	if c.reader != nil {
		c.reader.Stop()
	}

	done := make(chan struct{})
	go func() {
		c.wg.Wait()
		close(done)
	}()

	stopTimeout := c.cfg.StopTimeout
	if stopTimeout <= 0 {
		stopTimeout = 30 * time.Second
	}
	select {
	case <-done:
	case <-time.After(stopTimeout):
		c.log.Warnw("channel stop timed out, forcing cleanup", "timeout", stopTimeout)
	}

	c.cleanupQueues()

	c.mu.Lock()
	c.State = ChannelStateStopped
	c.Health = ChannelHealthDisconnected
	c.stats.State = string(ChannelStateStopped)
	c.stats.Health = string(ChannelHealthDisconnected)
	c.mu.Unlock()

	c.log.Infow("channel stopped")
}

func (c *Channel) Reconnect() error {
	c.mu.Lock()
	switch c.State {
	case ChannelStateStopped, ChannelStateFailed, ChannelStateCreated:
		c.mu.Unlock()
		return c.Start() // 直接启动，无需 cleanup
	case ChannelStateStarting, ChannelStateStopping:
		c.mu.Unlock()
		return fmt.Errorf("channel %s is in %s state, cannot reconnect", c.ID, c.State)
	}
	// State == Running：已运行，先停后启
	c.mu.Unlock()

	c.log.Infow("channel reconnecting")

	c.cancel()

	if c.reader != nil {
		c.reader.Stop()
	}

	done := make(chan struct{})
	go func() {
		c.wg.Wait()
		close(done)
	}()

	stopTimeout := c.cfg.ReconnectStopTimeout
	if stopTimeout <= 0 {
		stopTimeout = 15 * time.Second
	}
	select {
	case <-done:
	case <-time.After(stopTimeout):
		c.log.Warnw("channel stop timed out during reconnect, forcing cleanup", "timeout", stopTimeout)
	}

	c.cleanupQueues()

	c.mu.Lock()
	c.State = ChannelStateStopped
	c.Health = ChannelHealthDisconnected
	c.stats.State = string(ChannelStateStopped)
	c.stats.Health = string(ChannelHealthDisconnected)
	c.mu.Unlock()

	return c.Start()
}

func (c *Channel) cleanupQueues() {
	frameCount := 0
	for {
		select {
		case <-c.frameQueue:
			frameCount++
		default:
			goto done
		}
	}

done:

	if frameCount > 0 {
		c.log.Debugw("frame queue cleaned up", "frameCount", frameCount)
	}

	close(c.frameQueue)

	c.subMu.Lock()
	for _, sub := range c.subscribers {
		sub.Close()
	}
	c.subscribers = nil
	c.subMu.Unlock()
}

func (c *Channel) decodeLoop() {
	defer c.wg.Done()

	c.log.Infow("decode loop started")

	for {
		select {
		case <-c.ctx.Done():
			c.log.Infow("decode loop stopped")
			return
		case frame, ok := <-c.frameQueue:
			if !ok {
				c.log.Infow("frame queue closed")
				return
			}
			func() {
				defer func() {
					if r := recover(); r != nil {
						c.log.Errorw("decodeLoop handleFrame panic recovered", "error", r, "frameID", frame.ID)
					}
				}()
				c.handleFrame(frame)
			}()
		}
	}
}

func (c *Channel) handleFrame(frame *Frame) {
	c.mu.Lock()
	c.frameCount++
	c.lastFrameTime = time.Now()
	fps := float64(0)
	if c.frameCount > 0 && time.Since(c.startTime).Seconds() > 0 {
		fps = float64(c.frameCount) / time.Since(c.startTime).Seconds()
	}
	c.mu.Unlock()

	skipInference := false
	if c.loadCtrl != nil && !c.loadCtrl.ShouldAccept(c.ID, fps) {
		c.mu.Lock()
		c.dropCount++
		c.mu.Unlock()
		metrics.RecordFrameDrop(c.ID, "load_controller")
		skipInference = true
	}

	c.subMu.RLock()
	for _, sub := range c.subscribers {
		fr := NewFrameRef(frame, nil)
		if skipInference {
			fr.SetSkipInference(true)
		}
		sub.Put(fr)
	}
	c.subMu.RUnlock()
}

func (c *Channel) GetFrameQueue() chan<- *Frame {
	return c.frameQueue
}

func (c *Channel) GetOverlayCache() *types.OverlayCache {
	return c.overlayCache
}

func (c *Channel) GetStats() *types.ChannelStatus {
	c.mu.RLock()
	defer c.mu.RUnlock()

	stats := *c.stats
	stats.FrameCount = c.frameCount
	stats.DropCount = c.dropCount
	stats.LastFrame = c.lastFrameTime
	stats.Uptime = time.Since(c.startTime)

	if stats.Uptime.Seconds() > 0 {
		stats.FPS = float64(c.frameCount) / stats.Uptime.Seconds()
	}

	stats.Online = c.State == ChannelStateRunning

	return &stats
}

func (c *Channel) GetState() ChannelState {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.State
}

func (c *Channel) GetHealth() ChannelHealth {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.Health
}

func (c *Channel) GetStatus() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return string(c.State)
}

func (c *Channel) Subscribe() *LatestFrameChannel {
	c.subMu.Lock()
	defer c.subMu.Unlock()
	ch := NewLatestFrameChannel()
	c.subscribers = append(c.subscribers, ch)
	return ch
}

func (c *Channel) Unsubscribe(ch *LatestFrameChannel) {
	c.subMu.Lock()
	defer c.subMu.Unlock()
	for i, sub := range c.subscribers {
		if sub == ch {
			c.subscribers = append(c.subscribers[:i], c.subscribers[i+1:]...)
			ch.Close()
			break
		}
	}
}

func (c *Channel) SetLoadController(ctrl FrameAcceptor) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.loadCtrl = ctrl
}

func (c *Channel) SetHealthCallback(cb func(channelID string, oldHealth, newHealth ChannelHealth)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.onHealthChange = cb
}

// SetPermanentErrorCallback 设置永久错误回调
func (c *Channel) SetPermanentErrorCallback(cb func(channelID string, err error)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.onPermanentError = cb
}

// emitPermanentError 触发永久错误回调
// 通道处于停止中/已停止时不触发：停止期间的 context canceled 属预期行为（graceful shutdown/重启），
// 非真实故障，避免误报"不可恢复错误"（E2E 实测：端口冲突二次启动 shutdown 时误报）。
func (c *Channel) emitPermanentError(err error) {
	c.mu.RLock()
	if c.State == ChannelStateStopping || c.State == ChannelStateStopped {
		c.mu.RUnlock()
		return
	}
	cb := c.onPermanentError
	c.mu.RUnlock()
	if cb != nil {
		cb(c.ID, err)
	}
}

// setHealth 统一更新健康状态并触发回调
func (c *Channel) setHealth(newHealth ChannelHealth) {
	c.mu.Lock()
	oldHealth := c.Health
	if oldHealth == newHealth {
		c.mu.Unlock()
		return
	}
	c.Health = newHealth
	c.stats.Health = string(newHealth)
	c.mu.Unlock()

	c.log.Infow("health changed", "old", oldHealth, "new", newHealth)
	if c.onHealthChange != nil {
		c.onHealthChange(c.ID, oldHealth, newHealth)
	}
}

func (c *Channel) IsHealthy() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.State != ChannelStateRunning {
		return false
	}
	return c.Health == ChannelHealthHealthy
}

func (c *Channel) GetLastFrameTime() time.Time {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.lastFrameTime
}

func (c *Channel) healthCheckLoop() {
	defer c.wg.Done()

	checkInterval := c.cfg.HealthCheckInterval
	if checkInterval <= 0 {
		checkInterval = 5 * time.Second
	}
	degradedSec := c.cfg.HealthDegradedSec
	if degradedSec <= 0 {
		degradedSec = 10
	}
	disconnectedSec := c.cfg.HealthDisconnectedSec
	if disconnectedSec <= 0 {
		disconnectedSec = 60
	}

	ticker := time.NewTicker(checkInterval)
	defer ticker.Stop()

	degradedThreshold := time.Duration(degradedSec) * time.Second
	disconnectedThreshold := time.Duration(disconnectedSec) * time.Second

	for {
		select {
		case <-c.ctx.Done():
			return
		case <-ticker.C:
		}

		c.mu.Lock()
		if c.State != ChannelStateRunning {
			c.mu.Unlock()
			continue
		}

		if c.lastFrameTime.IsZero() {
			c.mu.Unlock()
			continue
		}

		elapsed := time.Since(c.lastFrameTime)
		oldHealth := c.Health
		var newHealth ChannelHealth

		switch {
		case elapsed > disconnectedThreshold:
			newHealth = ChannelHealthDisconnected
		case elapsed > degradedThreshold:
			newHealth = ChannelHealthDegraded
		default:
			newHealth = ChannelHealthHealthy
		}

		if oldHealth != newHealth {
			c.Health = newHealth
			c.stats.Health = string(newHealth)
			c.mu.Unlock()

			if newHealth == ChannelHealthDegraded || newHealth == ChannelHealthDisconnected {
				c.log.Warnw("channel health changed",
					"oldHealth", oldHealth,
					"newHealth", newHealth,
					"lastFrameAt", c.lastFrameTime.Format(time.RFC3339),
					"elapsed", elapsed.String(),
				)
			} else {
				c.log.Infow("channel health recovered",
					"oldHealth", oldHealth,
					"newHealth", newHealth,
				)
			}

			if c.onHealthChange != nil {
				c.onHealthChange(c.ID, oldHealth, newHealth)
			}
			continue
		}

		c.mu.Unlock()
	}
}

func (c *Channel) GetResolution() (int, int) {
	if c.cfg != nil {
		return c.cfg.ReadWidth, c.cfg.ReadHeight
	}
	return 0, 0
}
