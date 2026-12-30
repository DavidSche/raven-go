package integration

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/DavidSche/raven-go/internal/store/model"
	"github.com/DavidSche/raven-go/pkg/events"
	"github.com/DavidSche/raven-go/pkg/logger"

	"go.uber.org/zap"
)

type RuntimeStatus string

const (
	RuntimeStarting RuntimeStatus = "starting"
	RuntimeActive   RuntimeStatus = "active"
	RuntimeError    RuntimeStatus = "error"
	RuntimeStopped  RuntimeStatus = "stopped"

	defaultEventQueueSize = 1024
	defaultEventWorkers   = 4
	defaultPublishTimeout = 10 * time.Second
	defaultHealthInterval = 30 * time.Second
	defaultReconnectDelay = 5 * time.Second
	defaultMaxReconnect   = 5
	// m11: 健康检查连续失败阈值，达到后触发 RuntimeError 以驱动重连。
	defaultMaxHealthFailures = 3
)

type RuntimeMetrics struct {
	EventsProcessed   uint64        `json:"events_processed"`
	EventsDropped     uint64        `json:"events_dropped"`
	EventsPublished   uint64        `json:"events_published"`
	PublishErrors     uint64        `json:"publish_errors"`
	PredictCount      uint64        `json:"predict_count"`
	PredictErrors     uint64        `json:"predict_errors"`
	PredictTotalTime  time.Duration `json:"predict_total_time"`
	PredictAvgTime    time.Duration `json:"predict_avg_time"`
	PredictMaxTime    time.Duration `json:"predict_max_time"`
	LastEventAt       time.Time     `json:"last_event_at"`
	LastErrorAt       time.Time     `json:"last_error_at"`
	LastError         string        `json:"last_error"`
	ReconnectCount    uint64        `json:"reconnect_count"`
	QueueLength       int           `json:"queue_length"`
	QueueCapacity     int           `json:"queue_capacity"`
	HealthCheckCount  uint64        `json:"health_check_count"`
	HealthFailCount   uint64        `json:"health_fail_count"`
	LastHealthCheckAt time.Time     `json:"last_health_check_at"`
	StartedAt         time.Time     `json:"started_at"`
	Uptime            time.Duration `json:"uptime"`
	WorkerUtilization float64       `json:"worker_utilization"`
}

type HealthChecker interface {
	Health() error
}

type IntegrationRuntime struct {
	integration *model.Integration
	driver      Driver
	service     *InferenceService
	eventSource EventSource
	eventSubID  uint64
	eventMu     sync.Mutex // 保护 eventQueue 和 eventSubID，防止 Stop 与 enqueueEvent 竞态

	status    RuntimeStatus
	metrics   RuntimeMetrics
	startedAt time.Time
	mu        sync.RWMutex

	// 连续健康检查失败计数，超过阈值触发 RuntimeError 触发重连（M14）
	consecutiveHealthFailures int
	log                       *zap.SugaredLogger

	eventQueue    chan *events.Event
	workerWg      sync.WaitGroup
	cancelWorkers context.CancelFunc

	healthCancel context.CancelFunc
	healthWg     sync.WaitGroup

	workersActiveCount uint64
	workersTotalTicks  uint64
}

func NewRuntime(integration *model.Integration, driver Driver, service *InferenceService) *IntegrationRuntime {
	return &IntegrationRuntime{
		integration: integration,
		driver:      driver,
		service:     service,
		status:      RuntimeStopped,
		log:         logger.With(zap.String("component", "integration_runtime"), zap.String("id", integration.ID)),
	}
}

func (r *IntegrationRuntime) Start() error {
	r.setStatus(RuntimeStarting)
	if err := r.driver.Start(); err != nil {
		r.setStatus(RuntimeError)
		return err
	}

	r.startedAt = time.Now()
	r.startEventWorkers()
	r.startHealthChecker()
	r.setStatus(RuntimeActive)
	r.log.Infow("integration runtime started", "type", r.integration.Type, "name", r.integration.Name)
	return nil
}

func (r *IntegrationRuntime) Stop() error {
	if r.healthCancel != nil {
		r.healthCancel()
	}
	r.healthWg.Wait()

	// Unsubscribe 并关闭 eventQueue 在同一把 eventMu 下完成，
	// 确保 in-flight enqueueEvent（在 EventBus 回调线程中执行）
	// 不会向已关闭 channel 发送：enqueueEvent 持 eventMu 做 nil 检查 + select send，
	// 此处持 eventMu 做 Unsubscribe + close，二者互斥。
	r.eventMu.Lock()
	if r.eventSource != nil && r.eventSubID != 0 {
		r.eventSource.Unsubscribe(r.eventSubID)
		r.eventSubID = 0
	}
	if r.eventQueue != nil {
		close(r.eventQueue)
		r.eventQueue = nil
	}
	r.eventMu.Unlock()

	if r.cancelWorkers != nil {
		r.cancelWorkers()
	}
	r.workerWg.Wait()

	err := r.driver.Stop()
	r.setStatus(RuntimeStopped)
	if err != nil {
		r.log.Warnw("driver stop error", "error", err)
	}
	r.log.Infow("integration runtime stopped", "id", r.integration.ID)
	return err
}

func (r *IntegrationRuntime) SetEventSource(source EventSource) {
	r.eventSource = source
	r.subscribeEvents()
}

func (r *IntegrationRuntime) RefreshSubscriptions(integration *model.Integration) {
	r.mu.Lock()
	r.integration = integration
	r.mu.Unlock()

	r.eventMu.Lock()
	if r.eventSource != nil && r.eventSubID != 0 {
		r.eventSource.Unsubscribe(r.eventSubID)
		r.eventSubID = 0
	}
	r.eventMu.Unlock()

	r.subscribeEvents()
	r.log.Infow("subscriptions refreshed", "id", integration.ID, "count", len(integration.Subscriptions))
}

func (r *IntegrationRuntime) subscribeEvents() {
	if r.eventSource == nil {
		return
	}
	r.mu.RLock()
	subs := r.integration.Subscriptions
	r.mu.RUnlock()
	if len(subs) == 0 {
		return
	}

	r.eventMu.Lock()
	r.eventSubID = r.eventSource.SubscribeWithFilter(
		func(event *events.Event) {
			r.enqueueEvent(event)
		},
		r.buildEventFilter(),
	)
	r.eventMu.Unlock()
}

func (r *IntegrationRuntime) Integration() *model.Integration {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.integration
}

func (r *IntegrationRuntime) Driver() Driver {
	return r.driver
}

func (r *IntegrationRuntime) Status() RuntimeStatus {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.status
}

func (r *IntegrationRuntime) Metrics() RuntimeMetrics {
	r.mu.RLock()
	m := r.metrics
	startedAt := r.startedAt
	r.mu.RUnlock()

	// eventQueue 访问用 eventMu，与 r.mu 分开持有，避免锁顺序反转
	// （enqueueEvent 是 eventMu → r.mu，此处若 r.mu → eventMu 会死锁）
	r.eventMu.Lock()
	if r.eventQueue != nil {
		m.QueueLength = len(r.eventQueue)
		m.QueueCapacity = cap(r.eventQueue)
	}
	r.eventMu.Unlock()

	if !startedAt.IsZero() {
		m.Uptime = time.Since(startedAt)
	}
	m.StartedAt = startedAt

	totalTicks := atomic.LoadUint64(&r.workersTotalTicks)
	activeCount := atomic.LoadUint64(&r.workersActiveCount)
	if totalTicks > 0 {
		m.WorkerUtilization = float64(activeCount) / float64(totalTicks)
	}

	if m.PredictCount > 0 {
		m.PredictAvgTime = time.Duration(int64(m.PredictTotalTime) / int64(m.PredictCount))
	}

	return m
}

func (r *IntegrationRuntime) HealthCheck() error {
	checker, ok := r.driver.(HealthChecker)
	if !ok {
		return nil
	}

	err := checker.Health()
	r.mu.Lock()
	r.metrics.HealthCheckCount++
	r.metrics.LastHealthCheckAt = time.Now()
	if err != nil {
		r.metrics.HealthFailCount++
	}
	r.mu.Unlock()
	return err
}

func (r *IntegrationRuntime) setStatus(status RuntimeStatus) {
	r.mu.Lock()
	r.status = status
	r.mu.Unlock()
}

func (r *IntegrationRuntime) startHealthChecker() {
	checker, ok := r.driver.(HealthChecker)
	if !ok {
		return
	}

	interval := defaultHealthInterval
	if v, ok := r.integration.Config["health_check_interval"]; ok {
		if d, ok := v.(string); ok {
			if parsed, err := time.ParseDuration(d); err == nil && parsed > 0 {
				interval = parsed
			}
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	r.healthCancel = cancel
	r.healthWg.Add(1)

	go func() {
		defer func() {
			if r := recover(); r != nil {
				logger.Errorw("panic recovered in goroutine", "error", r)
			}
		}()
		defer r.healthWg.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := checker.Health(); err != nil {
					r.mu.Lock()
					r.metrics.HealthCheckCount++
					r.metrics.HealthFailCount++
					r.metrics.LastHealthCheckAt = time.Now()
					r.metrics.LastErrorAt = time.Now()
					r.metrics.LastError = err.Error()
					r.consecutiveHealthFailures++
					consecutive := r.consecutiveHealthFailures
					// m11: 使用 defaultMaxHealthFailures 常量替代硬编码 3。
					if consecutive >= defaultMaxHealthFailures {
						if r.status != RuntimeError {
							r.status = RuntimeError
						}
					}
					r.mu.Unlock()
					if consecutive >= defaultMaxHealthFailures {
						r.log.Warnw("health check threshold reached, setting RuntimeError to trigger reconnect",
							"failures", consecutive)
					}
					r.log.Warnw("health check failed", "error", err, "consecutiveFailures", consecutive)
				} else {
					r.mu.Lock()
					r.metrics.HealthCheckCount++
					r.metrics.LastHealthCheckAt = time.Now()
					r.consecutiveHealthFailures = 0
					r.mu.Unlock()
				}
			}
		}
	}()

	r.log.Infow("health checker started", "interval", interval)
}

func (r *IntegrationRuntime) startEventWorkers() {
	pub, ok := r.driver.(EventPublisher)
	if !ok {
		return
	}

	queueSize := defaultEventQueueSize
	if v, ok := r.integration.Config["event_queue_size"]; ok {
		if n, ok := v.(float64); ok && n > 0 {
			queueSize = int(n)
		}
	}

	workerCount := defaultEventWorkers
	if v, ok := r.integration.Config["event_workers"]; ok {
		if n, ok := v.(float64); ok && n > 0 {
			workerCount = int(n)
		}
	}

	// eventQueue 重建写持 eventMu（规范 §17）：与 Stop() 的 close/nil、
	// enqueueEvent 的判空发送、eventWorker 的快照读同锁互斥。
	r.eventMu.Lock()
	r.eventQueue = make(chan *events.Event, queueSize)
	r.eventMu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	r.cancelWorkers = cancel

	r.workerWg.Add(workerCount)
	for i := 0; i < workerCount; i++ {
		go r.eventWorker(ctx, pub)
	}

	r.log.Infow("event workers started", "workers", workerCount, "queueSize", queueSize)
}

func (r *IntegrationRuntime) eventWorker(ctx context.Context, pub EventPublisher) {
	defer r.workerWg.Done()

	for {
		// 队列引用快照（持 eventMu）：eventQueue 字段会被 Stop() 置 nil、
		// startEventWorkers() 重建（规范 §17 单锁归属：该字段全部读写在 eventMu
		// 下）。select 直接读字段是无锁访问，-race 报写（Stop 置 nil）读（select）竞争。
		r.eventMu.Lock()
		queue := r.eventQueue
		r.eventMu.Unlock()
		if queue == nil {
			return
		}

		select {
		case <-ctx.Done():
			return
		case event, ok := <-queue:
			if !ok {
				return
			}
			atomic.AddUint64(&r.workersTotalTicks, 1)
			atomic.AddUint64(&r.workersActiveCount, 1)
			r.publishEvent(ctx, pub, event)
			atomic.AddUint64(&r.workersActiveCount, ^uint64(0)) // decrement by 1
		}
	}
}

func (r *IntegrationRuntime) enqueueEvent(event *events.Event) {
	// 持 eventMu 做 nil 检查 + select send，与 Stop 中的 close 互斥，
	// 防止向已关闭 channel 发送导致 panic。
	// select 用 default 保证不阻塞，eventMu 不会长时间持有。
	r.eventMu.Lock()
	defer r.eventMu.Unlock()
	if r.eventQueue == nil {
		return
	}

	select {
	case r.eventQueue <- event:
		r.mu.Lock()
		r.metrics.EventsProcessed++
		r.metrics.LastEventAt = time.Now()
		r.mu.Unlock()
	default:
		r.mu.Lock()
		r.metrics.EventsDropped++
		r.mu.Unlock()
		r.log.Warnw("event queue full, dropping event", "eventType", event.Type)
	}
}

func (r *IntegrationRuntime) publishEvent(ctx context.Context, pub EventPublisher, event *events.Event) {
	publishCtx, cancel := context.WithTimeout(ctx, defaultPublishTimeout)
	defer cancel()

	data := map[string]any{
		"type":        string(event.Type),
		"channel_id":  event.ChannelID,
		"scenario_id": event.ScenarioID,
		"timestamp":   event.Timestamp,
		"priority":    int(event.Priority),
	}
	if event.Detection != nil {
		data["class_name"] = event.Detection.ClassName
		data["score"] = event.Detection.Score
		data["track_id"] = event.Detection.TrackID
	}
	if event.ROI != nil {
		data["roi_id"] = event.ROI.ID
		data["roi_name"] = event.ROI.Name
	}
	if event.Duration > 0 {
		data["duration"] = event.Duration.String()
	}

	if err := pub.Publish(publishCtx, string(event.Type), data); err != nil {
		r.mu.Lock()
		r.metrics.PublishErrors++
		r.metrics.LastErrorAt = time.Now()
		r.metrics.LastError = err.Error()
		r.mu.Unlock()
		r.log.Warnw("event publish failed", "error", err, "eventType", event.Type)
	} else {
		r.mu.Lock()
		r.metrics.EventsPublished++
		r.mu.Unlock()
	}
}

func (r *IntegrationRuntime) RecordPredict(duration time.Duration, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.metrics.PredictCount++
	r.metrics.PredictTotalTime += duration
	if duration > r.metrics.PredictMaxTime {
		r.metrics.PredictMaxTime = duration
	}
	if err != nil {
		r.metrics.PredictErrors++
		r.metrics.LastErrorAt = time.Now()
		r.metrics.LastError = err.Error()
	}
}

// SetReconnectCount 设置重连计数（m8: 供 Manager.checkAndReconnect 调用，避免外部直接访问内部 mu+metrics）
func (r *IntegrationRuntime) SetReconnectCount(count uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.metrics.ReconnectCount = count
}

func (r *IntegrationRuntime) buildEventFilter() events.EventFilter {
	subMap := make(map[string]map[string]bool)
	for _, sub := range r.integration.Subscriptions {
		types := make(map[string]bool)
		for _, t := range sub.EventTypes {
			types[t] = true
		}
		if len(types) == 0 {
			types = nil
		}
		subMap[sub.ScenarioID] = types
	}

	return func(event *events.Event) bool {
		types, ok := subMap[event.ScenarioID]
		if !ok {
			return false
		}
		if types == nil {
			return true
		}
		return types[string(event.Type)]
	}
}
