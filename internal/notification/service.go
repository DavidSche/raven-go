package notification

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
	"github.com/DavidSche/raven-go/pkg/events"
)

// m14: severityToPriorityMap 改为包级只读 map，避免每次 toEvent 调用重建
var severityToPriorityMap = map[string]events.EventPriority{
	model.NotificationSeverityInfo:     events.PriorityLow,
	model.NotificationSeverityWarning:  events.PriorityNormal,
	model.NotificationSeverityError:    events.PriorityHigh,
	model.NotificationSeverityCritical: events.PriorityCritical,
}

// Notifier 通知接口 —— 领域专用方法，调用方无需关心通知构造细节
type Notifier interface {
	// Channel 通道相关
	ChannelDisconnected(channelID, message string, meta map[string]any)
	ChannelReconnecting(channelID, message string, meta map[string]any)
	ChannelRecovered(channelID, message string, meta map[string]any)
	ChannelDegraded(channelID, message string, meta map[string]any)
	ChannelPermanentError(channelID, message string, meta map[string]any)

	// Inference 推理相关
	InferenceTimeout(scenarioID, message string, meta map[string]any)
	InferenceWorkerPanic(scenarioID, message string, meta map[string]any)
	InferenceEngineError(message string, meta map[string]any)

	// Encoder 编码相关
	EncoderRestart(channelID, message string, meta map[string]any)
	EncoderSuspended(channelID, message string, meta map[string]any)

	// Store 存储相关
	StoreConnectionError(message string, meta map[string]any)

	// Scenario 场景相关
	ScenarioStartFailed(scenarioID, message string, meta map[string]any)
	ScenarioPipelineError(scenarioID, message string, meta map[string]any)

	// System 系统相关
	SystemStartup(message string, meta map[string]any)
	SystemShutdown(message string, meta map[string]any)
	ConfigChanged(message string, meta map[string]any)
}

// Service 通知服务，实现 Notifier 接口
type Service struct {
	store store.Store
	bus   events.EventBus
	log   *zap.SugaredLogger

	dedupMu        sync.Mutex
	dedupCache     map[string]*dedupEntry
	dedupTTL       time.Duration
	lastDedupSweep time.Time // m13: 上次 dedup 过期清理时间，定期扫描而非仅 >1000 时

	cleanupInterval time.Duration
	maxAge          time.Duration

	// M17: publishAsync 改为 worker pool，防止 goroutine 风暴
	notifyQueue chan *model.Notification
	workerWg    sync.WaitGroup
	workerOnce  sync.Once
	workerStop  chan struct{}

	// M18: StartCleanup 可被 Stop 终止
	cleanupCancel context.CancelFunc
	cleanupWg     sync.WaitGroup
}

type dedupEntry struct {
	lastSent time.Time
	count    int
}

// Config 通知服务配置
type Config struct {
	DedupWindowMs     int
	MaxAgeDays        int
	CleanupIntervalMs int
}

// DefaultConfig 默认配置
func DefaultConfig() Config {
	return Config{
		DedupWindowMs:     300000, // 5 分钟
		MaxAgeDays:        30,
		CleanupIntervalMs: 3600000, // 1 小时
	}
}

// New 创建通知服务
func New(s store.Store, bus events.EventBus, log *zap.SugaredLogger, cfg Config) *Service {
	dedupTTL := time.Duration(cfg.DedupWindowMs) * time.Millisecond
	if dedupTTL <= 0 {
		dedupTTL = 5 * time.Minute
	}
	maxAge := time.Duration(cfg.MaxAgeDays) * 24 * time.Hour
	if maxAge <= 0 {
		maxAge = 30 * 24 * time.Hour
	}
	cleanupInterval := time.Duration(cfg.CleanupIntervalMs) * time.Millisecond
	if cleanupInterval <= 0 {
		cleanupInterval = time.Hour
	}

	return &Service{
		store:           s,
		bus:             bus,
		log:             log,
		dedupCache:      make(map[string]*dedupEntry),
		dedupTTL:        dedupTTL,
		cleanupInterval: cleanupInterval,
		maxAge:          maxAge,
		notifyQueue:     make(chan *model.Notification, 1024),
		workerStop:      make(chan struct{}),
	}
}

// ==================== 领域专用方法 ====================

// Channel 通道相关

func (svc *Service) ChannelDisconnected(channelID, message string, meta map[string]any) {
	svc.publishAsync(&model.Notification{
		Type:      model.NotifTypeChannelDisconnected,
		ChannelID: channelID,
		Title:     "通道断线",
		Message:   message,
		Source:    "channel",
		Metadata:  meta,
	})
}

func (svc *Service) ChannelReconnecting(channelID, message string, meta map[string]any) {
	svc.publishAsync(&model.Notification{
		Type:      model.NotifTypeChannelReconnecting,
		ChannelID: channelID,
		Title:     "通道重连中",
		Message:   message,
		Source:    "channel",
		Metadata:  meta,
	})
}

func (svc *Service) ChannelRecovered(channelID, message string, meta map[string]any) {
	svc.publishAsync(&model.Notification{
		Type:      model.NotifTypeChannelRecovered,
		ChannelID: channelID,
		Title:     "通道恢复",
		Message:   message,
		Source:    "channel",
		Metadata:  meta,
	})
}

func (svc *Service) ChannelDegraded(channelID, message string, meta map[string]any) {
	svc.publishAsync(&model.Notification{
		Type:      model.NotifTypeChannelDegraded,
		ChannelID: channelID,
		Title:     "通道降级",
		Message:   message,
		Source:    "channel",
		Metadata:  meta,
	})
}

func (svc *Service) ChannelPermanentError(channelID, message string, meta map[string]any) {
	svc.publishAsync(&model.Notification{
		Type:      model.NotifTypeChannelPermanentErr,
		ChannelID: channelID,
		Title:     "通道永久错误",
		Message:   message,
		Source:    "channel",
		Metadata:  meta,
	})
}

// Inference 推理相关

func (svc *Service) InferenceTimeout(scenarioID, message string, meta map[string]any) {
	svc.publishAsync(&model.Notification{
		Type:       model.NotifTypeInferenceTimeout,
		ScenarioID: scenarioID,
		Title:      "推理超时",
		Message:    message,
		Source:     "inference",
		Metadata:   meta,
	})
}

func (svc *Service) InferenceWorkerPanic(scenarioID, message string, meta map[string]any) {
	svc.publishAsync(&model.Notification{
		Type:       model.NotifTypeInferenceWorkerPanic,
		ScenarioID: scenarioID,
		Title:      "推理 Worker 异常",
		Message:    message,
		Source:     "inference",
		Metadata:   meta,
	})
}

func (svc *Service) InferenceEngineError(message string, meta map[string]any) {
	svc.publishAsync(&model.Notification{
		Type:     model.NotifTypeInferenceEngineError,
		Title:    "推理引擎错误",
		Message:  message,
		Source:   "inference",
		Metadata: meta,
	})
}

// Encoder 编码相关

func (svc *Service) EncoderRestart(channelID, message string, meta map[string]any) {
	svc.publishAsync(&model.Notification{
		Type:      model.NotifTypeEncoderRestart,
		ChannelID: channelID,
		Title:     "编码器重启",
		Message:   message,
		Source:    "webrtc",
		Metadata:  meta,
	})
}

func (svc *Service) EncoderSuspended(channelID, message string, meta map[string]any) {
	svc.publishAsync(&model.Notification{
		Type:      model.NotifTypeEncoderSuspended,
		ChannelID: channelID,
		Title:     "编码器挂起",
		Message:   message,
		Source:    "webrtc",
		Metadata:  meta,
	})
}

// Store 存储相关

func (svc *Service) StoreConnectionError(message string, meta map[string]any) {
	svc.publishAsync(&model.Notification{
		Type:     model.NotifTypeStoreConnError,
		Title:    "存储连接错误",
		Message:  message,
		Source:   "store",
		Metadata: meta,
	})
}

// Scenario 场景相关

func (svc *Service) ScenarioStartFailed(scenarioID, message string, meta map[string]any) {
	svc.publishAsync(&model.Notification{
		Type:       model.NotifTypeScenarioStartFailed,
		ScenarioID: scenarioID,
		Title:      "场景启动失败",
		Message:    message,
		Source:     "scenario",
		Metadata:   meta,
	})
}

func (svc *Service) ScenarioPipelineError(scenarioID, message string, meta map[string]any) {
	svc.publishAsync(&model.Notification{
		Type:       model.NotifTypeScenarioPipelineErr,
		ScenarioID: scenarioID,
		Title:      "场景流水线错误",
		Message:    message,
		Source:     "scenario",
		Metadata:   meta,
	})
}

// System 系统相关

func (svc *Service) SystemStartup(message string, meta map[string]any) {
	svc.publishAsync(&model.Notification{
		Type:     model.NotifTypeSystemStartup,
		Title:    "系统启动",
		Message:  message,
		Source:   "system",
		Metadata: meta,
	})
}

func (svc *Service) SystemShutdown(message string, meta map[string]any) {
	svc.publishAsync(&model.Notification{
		Type:     model.NotifTypeSystemShutdown,
		Title:    "系统关闭",
		Message:  message,
		Source:   "system",
		Metadata: meta,
	})
}

func (svc *Service) ConfigChanged(message string, meta map[string]any) {
	svc.publishAsync(&model.Notification{
		Type:     model.NotifTypeConfigChanged,
		Title:    "配置变更",
		Message:  message,
		Source:   "system",
		Metadata: meta,
	})
}

// ==================== 内部方法 ====================

// publishAsync 异步发布通知（M17: 改为 worker pool，防止 goroutine 风暴）
func (svc *Service) publishAsync(n *model.Notification) {
	svc.workerOnce.Do(func() {
		svc.startWorkers()
	})
	select {
	case svc.notifyQueue <- n:
	default:
		svc.log.Warnw("notification queue full, dropping event", "type", n.Type)
	}
}

// startWorkers 启动固定数量的 worker 消费 notifyQueue
func (svc *Service) startWorkers() {
	const workerCount = 4
	svc.workerWg.Add(workerCount)
	for i := 0; i < workerCount; i++ {
		go svc.notificationWorker()
	}
	svc.log.Infow("notification workers started", "count", workerCount)
}

func (svc *Service) notificationWorker() {
	defer svc.workerWg.Done()
	for {
		select {
		case <-svc.workerStop:
			return
		case n, ok := <-svc.notifyQueue:
			if !ok {
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			if err := svc.publish(ctx, n); err != nil {
				svc.log.Warnw("async publish notification failed", "error", err, "type", n.Type)
			}
			cancel()
		}
	}
}

// publish 创建通知：持久化 + 发布到 EventBus
func (svc *Service) publish(ctx context.Context, n *model.Notification) error {
	if n.ID == "" {
		n.ID = uuid.New().String()
	}
	if n.CreatedAt.IsZero() {
		n.CreatedAt = time.Now()
	}
	if n.Severity == "" {
		n.Severity = model.DefaultSeverityForType(n.Type)
	}

	// 去重检查
	if !svc.checkDedup(n) {
		svc.log.Debugw("notification deduplicated", "type", n.Type, "channel_id", n.ChannelID)
		return nil
	}

	// 持久化
	if err := svc.store.CreateNotification(ctx, n); err != nil {
		svc.log.Warnw("failed to persist notification", "error", err, "type", n.Type)
	}

	// 发布到 EventBus
	svc.bus.Publish(svc.toEvent(n))
	return nil
}

// StartCleanup 启动清理循环（M18: 可被 Stop 终止，重复调用安全）
func (svc *Service) StartCleanup(ctx context.Context) {
	// 使用内部 cancel context，使 Stop() 能独立于外部 ctx 终止清理循环
	cleanupCtx, cancel := context.WithCancel(ctx)
	svc.cleanupCancel = cancel

	ticker := time.NewTicker(svc.cleanupInterval)
	svc.cleanupWg.Add(1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				svc.log.Errorw("panic recovered in goroutine", "error", r)
			}
		}()
		defer svc.cleanupWg.Done()
		defer ticker.Stop()
		for {
			select {
			case <-cleanupCtx.Done():
				return
			case <-ticker.C:
				deleted, err := svc.store.CleanupOldNotifications(cleanupCtx, svc.maxAge)
				if err != nil {
					svc.log.Warnw("notification cleanup failed", "error", err)
				} else if deleted > 0 {
					svc.log.Infow("old notifications cleaned up", "deleted", deleted)
				}
			}
		}
	}()
}

// Stop 停止通知服务：终止 worker pool 和清理循环（M17+M18）
func (svc *Service) Stop() {
	// 停止 worker pool
	select {
	case <-svc.workerStop:
		// already closed
	default:
		close(svc.workerStop)
	}
	svc.workerWg.Wait()

	// 停止清理循环
	if svc.cleanupCancel != nil {
		svc.cleanupCancel()
	}
	svc.cleanupWg.Wait()
	svc.log.Infow("notification service stopped")
}

// checkDedup 去重检查，返回 true 表示可以发送
func (svc *Service) checkDedup(n *model.Notification) bool {
	key := fmt.Sprintf("%s:%s:%s", n.Type, n.ChannelID, n.Source)
	now := time.Now()

	svc.dedupMu.Lock()
	defer svc.dedupMu.Unlock()

	entry, exists := svc.dedupCache[key]
	if exists && now.Sub(entry.lastSent) < svc.dedupTTL {
		entry.count++
		return false
	}

	// m13: 定期清理过期条目（每 dedupTTL/2 扫描一次），避免常态下过期条目驻留
	if now.Sub(svc.lastDedupSweep) > svc.dedupTTL/2 || len(svc.dedupCache) > 1000 {
		svc.lastDedupSweep = now
		for k, v := range svc.dedupCache {
			if now.Sub(v.lastSent) > svc.dedupTTL {
				delete(svc.dedupCache, k)
			}
		}
	}

	svc.dedupCache[key] = &dedupEntry{lastSent: now, count: 1}
	return true
}

// toEvent 将 Notification 转换为 EventBus 事件
func (svc *Service) toEvent(n *model.Notification) *events.Event {
	priority := events.PriorityNormal
	if p, ok := severityToPriorityMap[n.Severity]; ok {
		priority = p
	}

	return &events.Event{
		Type:       events.EventType("system_notification"),
		ChannelID:  n.ChannelID,
		ScenarioID: n.ScenarioID,
		Timestamp:  n.CreatedAt,
		Priority:   priority,
		Attributes: map[string]any{
			"notification_id": n.ID,
			"notification":    n,
		},
	}
}
