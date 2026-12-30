package channel

import (
	"context"
	"fmt"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/types"
	"github.com/DavidSche/raven-go/pkg/utils"
)

type Notifier interface {
	ChannelDisconnected(channelID, message string, meta map[string]any)
	ChannelDegraded(channelID, message string, meta map[string]any)
	ChannelRecovered(channelID, message string, meta map[string]any)
	ChannelPermanentError(channelID, message string, meta map[string]any)
	EncoderSuspended(channelID, message string, meta map[string]any)
	EncoderRestart(channelID, message string, meta map[string]any)
}

type Manager struct {
	channels map[string]*Channel
	mu       sync.RWMutex
	ctx      context.Context
	cancel   context.CancelFunc
	config   *ChannelConfig
	log      *zap.SugaredLogger
	notifier Notifier
}

func NewManager(cfg *ChannelConfig) *Manager {
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{
		channels: make(map[string]*Channel),
		ctx:      ctx,
		cancel:   cancel,
		config:   cfg,
		log: logger.With(
			zap.String("component", "channel_manager"),
		),
	}
}

// SetNotifier 设置通知服务，用于健康状态变更时发送通知
func (m *Manager) SetNotifier(n Notifier) {
	m.notifier = n
}

func (m *Manager) CreateChannel(id, source string) (*Channel, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.channels[id]; exists {
		return nil, fmt.Errorf("channel %s already exists", id)
	}

	channel := NewChannel(id, source, m.config)
	m.channels[id] = channel

	// 设置健康状态变更回调
	if m.notifier != nil {
		notifier := m.notifier
		channel.SetHealthCallback(func(channelID string, oldHealth, newHealth ChannelHealth) {
			switch newHealth {
			case ChannelHealthDisconnected:
				notifier.ChannelDisconnected(channelID, "通道 "+channelID+" 已断开连接", nil)
			case ChannelHealthDegraded:
				notifier.ChannelDegraded(channelID, "通道 "+channelID+" 状态降级", nil)
			case ChannelHealthHealthy:
				if oldHealth == ChannelHealthDisconnected || oldHealth == ChannelHealthDegraded {
					notifier.ChannelRecovered(channelID, "通道 "+channelID+" 已恢复正常", nil)
				}
			}
		})
		channel.SetPermanentErrorCallback(func(channelID string, err error) {
			notifier.ChannelPermanentError(channelID, "通道 "+channelID+" 遇到不可恢复错误: "+err.Error(), map[string]any{"error": err.Error()})
		})
	}

	m.log.Infow("channel created", "channelID", id, "source", utils.SanitizeURL(source))
	return channel, nil
}

func (m *Manager) GetChannel(id string) (*Channel, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	channel, exists := m.channels[id]
	return channel, exists
}

func (m *Manager) DeleteChannel(id string) error {
	m.mu.Lock()
	channel, exists := m.channels[id]
	if !exists {
		m.mu.Unlock()
		return fmt.Errorf("channel %s not found", id)
	}
	delete(m.channels, id)
	m.mu.Unlock()

	channel.Stop()

	m.log.Infow("channel deleted", "channelID", id)
	return nil
}

func (m *Manager) UpdateChannelSource(id, source string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	ch, exists := m.channels[id]
	if !exists {
		m.log.Warnw("cannot update source: channel not in memory", "channelID", id)
		return
	}

	ch.mu.Lock()
	ch.Source = source
	ch.mu.Unlock()

	m.log.Infow("channel source updated", "channelID", id)
}
func (m *Manager) StartChannel(id string) error {
	m.mu.RLock()
	channel, exists := m.channels[id]
	m.mu.RUnlock()

	if !exists {
		return fmt.Errorf("channel %s not found", id)
	}

	return channel.Start()
}

func (m *Manager) StopChannel(id string) error {
	m.mu.RLock()
	channel, exists := m.channels[id]
	m.mu.RUnlock()

	if !exists {
		return fmt.Errorf("channel %s not found", id)
	}

	channel.Stop()
	return nil
}

func (m *Manager) ReconnectChannel(id string) error {
	m.mu.RLock()
	channel, exists := m.channels[id]
	m.mu.RUnlock()

	if !exists {
		return fmt.Errorf("channel %s not found", id)
	}

	return channel.Reconnect()
}

func (m *Manager) ListChannels() []*types.ChannelStatus {
	m.mu.RLock()
	defer m.mu.RUnlock()

	statuses := make([]*types.ChannelStatus, 0, len(m.channels))
	for _, channel := range m.channels {
		statuses = append(statuses, channel.GetStats())
	}
	return statuses
}

func (m *Manager) GetStats() *types.Stats {
	m.mu.RLock()
	defer m.mu.RUnlock()

	stats := &types.Stats{
		Channels: make(map[string]*types.ChannelStatus),
	}

	for id, channel := range m.channels {
		status := channel.GetStats()
		stats.Channels[id] = status
		stats.TotalFrames += status.FrameCount
		stats.TotalDrops += status.DropCount
		stats.TotalFPS += status.FPS
	}

	return stats
}

func (m *Manager) StopAll() {
	// 锁内快照、锁外停止：channel.Stop() 可阻塞至 30s（等待 reader/decodeLoop/
	// healthCheckLoop 退出），全程持锁会使所有其他操作（创建、查询、删除、列表）
	// 被阻塞。参考 inference.Manager.StopWithTimeout 与 runtime_stop.go 的
	// Phase 1（锁内收集引用）/ Phase 2（锁外 Release）拆分模式。
	m.mu.Lock()
	channels := make([]*Channel, 0, len(m.channels))
	for _, ch := range m.channels {
		channels = append(channels, ch)
	}
	m.channels = make(map[string]*Channel)
	m.mu.Unlock()

	for _, ch := range channels {
		ch.Stop()
	}
}

func (m *Manager) StopAllWithTimeout(timeout time.Duration) error {
	// 锁内快照、锁外并发停止：channel.Stop() 可阻塞至 30s，不能持锁。
	// 锁内只做快照 + 清空 channels map，随后在锁外 goroutine 并发停止。
	m.mu.Lock()
	if len(m.channels) == 0 {
		m.mu.Unlock()
		return nil
	}

	m.log.Infow("stopping all channels", "count", len(m.channels))

	channels := make([]*Channel, 0, len(m.channels))
	channelIDs := make([]string, 0, len(m.channels))
	for id, ch := range m.channels {
		channels = append(channels, ch)
		channelIDs = append(channelIDs, id)
	}
	m.channels = make(map[string]*Channel)
	m.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	var wg sync.WaitGroup
	errChan := make(chan error, len(channels))

	for idx, ch := range channels {
		channelID := channelIDs[idx]
		wg.Add(1)
		go func(channelID string, channel *Channel) {
			defer func() {
				if r := recover(); r != nil {
					logger.Errorw("panic recovered in goroutine", "error", r)
				}
			}()
			defer wg.Done()

			done := make(chan struct{})
			go func() {
				defer func() {
					if r := recover(); r != nil {
						logger.Errorw("panic recovered in goroutine", "error", r)
					}
				}()
				channel.Stop()
				close(done)
			}()

			select {
			case <-done:
				m.log.Infow("channel stopped", "channelID", channelID)
			case <-ctx.Done():
				errChan <- fmt.Errorf("channel %s stop timeout", channelID)
				m.log.Warnw("channel stop timeout", "channelID", channelID)
			}
		}(channelID, ch)
	}

	wg.Wait()
	close(errChan)

	errors := make([]error, 0, len(channels))
	for err := range errChan {
		errors = append(errors, err)
	}

	if len(errors) > 0 {
		return fmt.Errorf("some channels failed to stop: %v", errors)
	}

	return nil
}

func (m *Manager) Count() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.channels)
}
