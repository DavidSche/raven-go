// Package scheduler 提供多通道视频帧调度功能
// 实现公平调度算法，支持轮询、加权和优先级策略
// 管理各通道的任务队列，确保帧处理的实时性和公平性
package scheduler

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/metrics"
	"github.com/DavidSche/raven-go/pkg/types"
)

// ScheduledTask 调度任务
// 包装推理任务，添加调度所需的元数据
type ScheduledTask struct {
	*types.InferenceTask
	ModelKey   string
	SubmitTime time.Time
}

// channelQueue 通道任务队列
// 每个视频通道维护一个独立的FIFO队列
type channelQueue struct {
	tasks []*ScheduledTask
	mu    sync.Mutex
}

// newChannelQueue 创建通道队列
func newChannelQueue(cap int) *channelQueue {
	return &channelQueue{
		tasks: make([]*ScheduledTask, 0, cap),
	}
}

// push 添加任务到队列尾部
func (q *channelQueue) push(task *ScheduledTask) {
	q.tasks = append(q.tasks, task)
}

// pop 从队列头部取出任务
func (q *channelQueue) pop() *ScheduledTask {
	if len(q.tasks) == 0 {
		return nil
	}
	task := q.tasks[0]
	q.tasks[0] = nil
	q.tasks = q.tasks[1:]
	return task
}

// popOldest 取出最旧的任务（等同于pop）
func (q *channelQueue) popOldest() *ScheduledTask {
	return q.pop()
}

// len 获取队列长度
func (q *channelQueue) len() int {
	return len(q.tasks)
}

// Scheduler 多通道帧调度器
// 管理多个视频通道的任务队列，按策略选择任务输出
type Scheduler struct {
	queues     map[string]*channelQueue
	keys       []string
	keysAtomic atomic.Value // M11: 只读快照，供 pick() 无锁读取
	output     chan *ScheduledTask
	maxPerCh   int
	strategy   ScheduleStrategy
	weights    map[string]int
	mu         sync.RWMutex
	ctx        context.Context
	cancel     context.CancelFunc
	wg         sync.WaitGroup
	running    bool
	rrIdx      int
	dropCount  map[string]int64
	dropMu     sync.Mutex
	log        *zap.SugaredLogger

	pending    atomic.Int64
	wakeup     chan struct{}
	latencySum atomic.Int64
	latencyCnt atomic.Int64
}

// ScheduleStrategy 调度策略枚举
type ScheduleStrategy int

const (
	RoundRobin ScheduleStrategy = iota
	Weighted

	// Priority 优先级策略：按通道注册序扫描，先注册的通道先被服务。
	// 运行中为「随到随发」：每次 Push 触发 wakeup，dispatch 立即按注册序
	// 扫描——若希望观察「全部装载完成后的完整优先级顺序」（如测试或
	// 批量灌入），需先 Push 后 Start（见 scheduler_test.go 预装载范式）。
	Priority
)

// SchedulerConfig 调度器配置
type SchedulerConfig struct {
	MaxQueuePerChannel int
	OutputQueueSize    int
	Strategy           ScheduleStrategy
	Weights            map[string]int
}

// DefaultSchedulerConfig 返回默认调度器配置
func DefaultSchedulerConfig() *SchedulerConfig {
	return &SchedulerConfig{
		MaxQueuePerChannel: 5,
		OutputQueueSize:    32,
		Strategy:           RoundRobin,
	}
}

// NewScheduler 创建调度器实例
func NewScheduler(cfg *SchedulerConfig) *Scheduler {
	ctx, cancel := context.WithCancel(context.Background())

	if cfg == nil {
		cfg = DefaultSchedulerConfig()
	}

	// 防御 nil weights map：当 cfg.Weights 未在 yaml 中配置时为 nil，
	// 后续 SetWeights / AdaptiveController.RegisterChannel 会向 nil map 写入导致 panic。
	// 在构造期统一初始化为空 map，消除 nil 写入风险。
	weights := cfg.Weights
	if weights == nil {
		weights = make(map[string]int)
	}

	return &Scheduler{
		queues:    make(map[string]*channelQueue),
		keys:      make([]string, 0),
		output:    make(chan *ScheduledTask, cfg.OutputQueueSize),
		maxPerCh:  cfg.MaxQueuePerChannel,
		strategy:  cfg.Strategy,
		weights:   weights,
		ctx:       ctx,
		cancel:    cancel,
		rrIdx:     0,
		dropCount: make(map[string]int64),
		wakeup:    make(chan struct{}, 1),
		log: logger.With(
			zap.String("component", "scheduler"),
		),
	}
}

// RegisterChannel 注册视频通道
// 为新通道创建独立的任务队列
func (s *Scheduler) RegisterChannel(channelID string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.queues[channelID]; !exists {
		s.queues[channelID] = newChannelQueue(s.maxPerCh)
		// M11: 创建新切片而非 append，确保 keysAtomic 中的快照不可变
		newKeys := make([]string, len(s.keys)+1)
		copy(newKeys, s.keys)
		newKeys[len(s.keys)] = channelID
		s.keys = newKeys
		s.keysAtomic.Store(newKeys)
		s.dropCount[channelID] = 0
		s.log.Infow("channel registered", "channelID", channelID, "maxQueue", s.maxPerCh, "keyIndex", len(s.keys)-1)
	}
}

// UnregisterChannel 注销视频通道
// 移除通道队列和相关数据
func (s *Scheduler) UnregisterChannel(channelID string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.queues[channelID]; exists {
		delete(s.queues, channelID)
		delete(s.dropCount, channelID)

		newKeys := make([]string, 0, len(s.keys)-1)
		for _, k := range s.keys {
			if k != channelID {
				newKeys = append(newKeys, k)
			}
		}
		s.keys = newKeys
		s.keysAtomic.Store(newKeys)

		if s.rrIdx >= len(s.keys) {
			s.rrIdx = 0
		}

		s.log.Infow("channel unregistered", "channelID", channelID)
	}
}

// Push 提交任务到调度器
// 如果队列已满，丢弃最旧的任务
func (s *Scheduler) Push(task *ScheduledTask) {
	if task.SubmitTime.IsZero() {
		task.SubmitTime = time.Now()
	}

	var q *channelQueue
	s.mu.RLock()
	var exists bool
	q, exists = s.queues[task.ChannelID]
	s.mu.RUnlock()

	if !exists {
		s.mu.Lock()
		q, exists = s.queues[task.ChannelID]
		if !exists {
			q = newChannelQueue(s.maxPerCh)
			s.queues[task.ChannelID] = q
			// M11: 创建新切片确保 keysAtomic 快照不可变
			newKeys := make([]string, len(s.keys)+1)
			copy(newKeys, s.keys)
			newKeys[len(s.keys)] = task.ChannelID
			s.keys = newKeys
			s.keysAtomic.Store(newKeys)
			s.dropCount[task.ChannelID] = 0
		}
		s.mu.Unlock()
	}

	q.mu.Lock()
	if q.len() >= s.maxPerCh {
		old := q.popOldest()
		if old != nil {
			q.push(task)
		}
		q.mu.Unlock()

		if old != nil {
			s.recordDrop(old, "scheduler_drop_oldest")
		} else {
			s.recordDrop(task, "scheduler_full")
		}
	} else {
		q.push(task)
		q.mu.Unlock()
	}

	s.pending.Add(1)
	s.signalWakeup()
}

// recordDrop 记录丢帧事件
func (s *Scheduler) recordDrop(task *ScheduledTask, reason string) {
	s.dropMu.Lock()
	s.dropCount[task.ChannelID]++
	count := s.dropCount[task.ChannelID]
	s.dropMu.Unlock()

	metrics.RecordFrameDrop(task.ChannelID, reason)

	if reason == "scheduler_drop_oldest" && count%100 == 0 {
		s.log.Warnw("scheduler dropped oldest frame",
			"channelID", task.ChannelID,
			"droppedFrameID", task.FrameID,
			"totalDropped", count,
		)
	}
}

// signalWakeup 唤醒调度协程
func (s *Scheduler) signalWakeup() {
	select {
	case s.wakeup <- struct{}{}:
	default:
	}
}

// Output 获取输出通道
func (s *Scheduler) Output() <-chan *ScheduledTask {
	return s.output
}

// Start 启动调度器
func (s *Scheduler) Start() {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return
	}
	s.running = true
	s.mu.Unlock()

	s.wg.Add(1)
	go s.run()
	s.log.Infow("scheduler started", "strategy", s.strategyName())
}

// Stop 停止调度器
func (s *Scheduler) Stop() {
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return
	}
	s.running = false
	s.mu.Unlock()

	s.cancel()
	s.wg.Wait()
	s.log.Infow("scheduler stopped")
}

// run 调度主循环
func (s *Scheduler) run() {
	defer s.wg.Done()
	defer func() {
		if r := recover(); r != nil {
			s.log.Errorw("scheduler run loop panic", "error", r)
		}
	}()

	idleTimeout := time.NewTimer(5 * time.Millisecond)
	defer idleTimeout.Stop()

	for {
		select {
		case <-s.ctx.Done():
			return
		case <-s.wakeup:
			if !idleTimeout.Stop() {
				select {
				case <-idleTimeout.C:
				default:
				}
			}
			idleTimeout.Reset(5 * time.Millisecond)
			s.drainAndDispatch()
		case <-idleTimeout.C:
			idleTimeout.Reset(5 * time.Millisecond)
			s.drainAndDispatch()
		}
	}
}

// drainAndDispatch 排空队列并分发任务
func (s *Scheduler) drainAndDispatch() {
	for s.pending.Load() > 0 {
		task := s.pick()
		if task == nil {
			s.pending.Store(0)
			break
		}
		s.pending.Add(-1)

		select {
		case s.output <- task:
		default:
			s.recordDrop(task, "batch_builder_full")
		}
	}
}

// pick 根据策略选择任务
func (s *Scheduler) pick() *ScheduledTask {
	// M11: 从 atomic.Value 加载只读快照，无需加锁和复制
	var keys []string
	if v := s.keysAtomic.Load(); v != nil {
		keys = v.([]string)
	}
	if len(keys) == 0 {
		return nil
	}

	switch s.strategy {
	case Weighted:
		return s.pickWeighted(keys)
	case Priority:
		return s.pickPriority(keys)
	default:
		return s.pickRoundRobin(keys)
	}
}

// pickRoundRobin 轮询选择任务
// 按顺序从各通道队列中取任务
func (s *Scheduler) pickRoundRobin(keys []string) *ScheduledTask {
	n := len(keys)
	if n == 0 {
		return nil
	}

	s.mu.RLock()
	rrIdx := s.rrIdx
	s.mu.RUnlock()

	for i := 0; i < n; i++ {
		idx := (rrIdx + i) % n
		chID := keys[idx]

		s.mu.RLock()
		q := s.queues[chID]
		s.mu.RUnlock()

		q.mu.Lock()
		if q.len() > 0 {
			task := q.pop()
			q.mu.Unlock()

			s.mu.Lock()
			s.rrIdx = (idx + 1) % n
			s.mu.Unlock()

			s.updateLatencySample(task)
			return task
		}
		q.mu.Unlock()
	}

	s.mu.Lock()
	s.rrIdx = 0
	s.mu.Unlock()
	return nil
}

// pickWeighted 加权选择任务
// 根据通道权重随机选择
func (s *Scheduler) pickWeighted(keys []string) *ScheduledTask {
	type chInfo struct {
		id      string
		weight  int
		hasTask bool
	}

	s.mu.RLock()
	infos := make([]chInfo, 0, len(keys))
	totalWeight := 0
	for _, chID := range keys {
		w := 1
		if v, ok := s.weights[chID]; ok && v > 0 {
			w = v
		}
		q := s.queues[chID]
		q.mu.Lock()
		has := q.len() > 0
		q.mu.Unlock()
		if has {
			infos = append(infos, chInfo{id: chID, weight: w, hasTask: true})
			totalWeight += w
		}
	}
	s.mu.RUnlock()

	if totalWeight == 0 {
		return nil
	}

	threshold := int(time.Now().UnixNano()%int64(totalWeight)) + 1
	cumWeight := 0

	for _, info := range infos {
		cumWeight += info.weight
		if cumWeight >= threshold {
			s.mu.RLock()
			q := s.queues[info.id]
			s.mu.RUnlock()

			q.mu.Lock()
			if q.len() > 0 {
				task := q.pop()
				q.mu.Unlock()
				s.updateLatencySample(task)
				return task
			}
			q.mu.Unlock()
		}
	}

	for _, info := range infos {
		s.mu.RLock()
		q := s.queues[info.id]
		s.mu.RUnlock()

		q.mu.Lock()
		if q.len() > 0 {
			task := q.pop()
			q.mu.Unlock()
			s.updateLatencySample(task)
			return task
		}
		q.mu.Unlock()
	}
	return nil
}

// pickPriority 优先级选择任务
// 按通道顺序依次检查
func (s *Scheduler) pickPriority(keys []string) *ScheduledTask {
	for _, chID := range keys {
		s.mu.RLock()
		q := s.queues[chID]
		s.mu.RUnlock()

		q.mu.Lock()
		if q.len() > 0 {
			task := q.pop()
			q.mu.Unlock()
			s.updateLatencySample(task)
			return task
		}
		q.mu.Unlock()
	}
	return nil
}

// updateLatencySample 更新延迟采样
func (s *Scheduler) updateLatencySample(task *ScheduledTask) {
	if !task.SubmitTime.IsZero() {
		latencyMs := time.Since(task.SubmitTime).Milliseconds()
		s.latencySum.Add(latencyMs)
		s.latencyCnt.Add(1)
	}
}

// strategyName 获取策略名称
func (s *Scheduler) strategyName() string {
	switch s.strategy {
	case Weighted:
		return "weighted"
	case Priority:
		return "priority"
	default:
		return "round_robin"
	}
}

// GetStats 获取丢帧统计
func (s *Scheduler) GetStats() map[string]int64 {
	s.dropMu.Lock()
	defer s.dropMu.Unlock()

	stats := make(map[string]int64, len(s.dropCount))
	for k, v := range s.dropCount {
		stats[k] = v
	}
	return stats
}

// ChannelCount 获取通道数量
func (s *Scheduler) ChannelCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.keys)
}

// TotalQueueDepth 获取总队列深度
func (s *Scheduler) TotalQueueDepth() int {
	s.mu.RLock()
	queues := make([]*channelQueue, 0, len(s.queues))
	for _, q := range s.queues {
		queues = append(queues, q)
	}
	s.mu.RUnlock()

	total := 0
	for _, q := range queues {
		q.mu.Lock()
		total += q.len()
		q.mu.Unlock()
	}
	return total
}

// OutputQueueDepth 获取输出队列深度
func (s *Scheduler) OutputQueueDepth() int {
	return len(s.output)
}

// AvgProcessingLatency 获取平均处理延迟
func (s *Scheduler) AvgProcessingLatency() time.Duration {
	cnt := s.latencyCnt.Load()
	if cnt == 0 {
		return 0
	}
	sumMs := s.latencySum.Load()
	return time.Duration(sumMs/cnt) * time.Millisecond
}

// SetWeights 设置通道权重
func (s *Scheduler) SetWeights(weights map[string]int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for ch, w := range weights {
		s.weights[ch] = w
	}
}
