// Package scheduler 提供多通道视频帧调度功能
// batch_builder.go 实现公平批处理构建器
// 将调度器输出的任务组装成批处理，供推理引擎处理
package scheduler

import (
	"context"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/metrics"
)

// Batch 批处理任务
// 包含一组待推理的任务和创建时间
type Batch struct {
	Tasks     []*ScheduledTask
	CreatedAt time.Time
}

// FairBatchBuilder 公平批处理构建器
// 按通道公平地收集任务，构建批处理
type FairBatchBuilder struct {
	in                <-chan *ScheduledTask
	out               chan *Batch
	maxBatch          int
	maxPerChannel     int
	timeout           time.Duration
	maxFrameGap       int64
	maxWaitPerChannel time.Duration
	ctx               context.Context
	cancel            context.CancelFunc
	wg                sync.WaitGroup
	running           bool
	batchCount        int64
	dropCount         int64
	flushByFull       int64
	flushByTimeout    int64
	flushByGap        int64
	flushByWait       int64
	log               *zap.SugaredLogger
}

// FairBatchBuilderConfig 批处理构建器配置
type FairBatchBuilderConfig struct {
	MaxBatch          int
	MaxPerChannel     int
	Timeout           time.Duration
	OutputSize        int
	MaxFrameGap       int64
	MaxWaitPerChannel time.Duration
}

// DefaultFairBatchBuilderConfig 返回默认配置
// 最大批处理4帧，每通道最多2帧，超时8ms
func DefaultFairBatchBuilderConfig() *FairBatchBuilderConfig {
	return &FairBatchBuilderConfig{
		MaxBatch:          4,
		MaxPerChannel:     2,
		Timeout:           8 * time.Millisecond,
		OutputSize:        16,
		MaxFrameGap:       30,
		MaxWaitPerChannel: 50 * time.Millisecond,
	}
}

// NewFairBatchBuilder 创建批处理构建器
func NewFairBatchBuilder(in <-chan *ScheduledTask, cfg *FairBatchBuilderConfig) *FairBatchBuilder {
	ctx, cancel := context.WithCancel(context.Background())

	if cfg == nil {
		cfg = DefaultFairBatchBuilderConfig()
	}

	maxWait := cfg.MaxWaitPerChannel
	if maxWait <= 0 {
		maxWait = 50 * time.Millisecond
	}

	return &FairBatchBuilder{
		in:                in,
		out:               make(chan *Batch, cfg.OutputSize),
		maxBatch:          cfg.MaxBatch,
		maxPerChannel:     cfg.MaxPerChannel,
		timeout:           cfg.Timeout,
		maxFrameGap:       cfg.MaxFrameGap,
		maxWaitPerChannel: maxWait,
		ctx:               ctx,
		cancel:            cancel,
		log: logger.With(
			zap.String("component", "fair_batch_builder"),
		),
	}
}

// Output 获取输出通道
func (b *FairBatchBuilder) Output() <-chan *Batch {
	return b.out
}

// OutputDepth 获取输出队列深度
func (b *FairBatchBuilder) OutputDepth() int {
	return len(b.out)
}

// SetMaxBatch 设置最大批处理大小
func (b *FairBatchBuilder) SetMaxBatch(n int) {
	if n <= 0 {
		n = 1
	}
	b.maxBatch = n
}

// GetMaxBatch 获取最大批处理大小
func (b *FairBatchBuilder) GetMaxBatch() int {
	return b.maxBatch
}

// Start 启动批处理构建器
func (b *FairBatchBuilder) Start() {
	if b.running {
		return
	}
	b.running = true

	b.wg.Add(1)
	go b.run()
	b.log.Infow("fair batch builder started",
		"maxBatch", b.maxBatch,
		"maxPerChannel", b.maxPerChannel,
		"timeout", b.timeout.String(),
		"maxFrameGap", b.maxFrameGap,
		"maxWaitPerChannel", b.maxWaitPerChannel.String(),
	)
}

// Stop 停止批处理构建器
func (b *FairBatchBuilder) Stop() {
	if !b.running {
		return
	}
	b.running = false

	b.cancel()
	b.wg.Wait()
	b.log.Infow("fair batch builder stopped",
		"totalBatches", b.batchCount,
		"totalDropped", b.dropCount,
		"flushByFull", b.flushByFull,
		"flushByTimeout", b.flushByTimeout,
		"flushByGap", b.flushByGap,
		"flushByWait", b.flushByWait,
	)
}

// resetTimer 重置定时器
func resetTimer(t *time.Timer, d time.Duration) {
	if !t.Stop() {
		select {
		case <-t.C:
		default:
		}
	}
	t.Reset(d)
}

// bucket 通道任务桶
// 暂存单个通道的任务
type bucket struct {
	tasks        []*ScheduledTask
	lastFID      int64
	firstArrival time.Time
}

// reset 重置桶
func (bkt *bucket) reset() {
	bkt.tasks = bkt.tasks[:0]
	bkt.lastFID = 0
	bkt.firstArrival = time.Time{}
}

// run 批处理主循环
// 收集任务并按条件触发批处理输出
func (b *FairBatchBuilder) run() {
	defer b.wg.Done()
	defer func() {
		if r := recover(); r != nil {
			b.log.Errorw("batch builder run loop panic", "error", r)
		}
	}()

	buckets := make(map[string]*bucket)
	totalTasks := 0
	timer := time.NewTimer(b.timeout)
	defer timer.Stop()

	for {
		select {
		case <-b.ctx.Done():
			b.flushBuckets(buckets)
			return

		case task, ok := <-b.in:
			if !ok {
				b.flushBuckets(buckets)
				return
			}

			bkt, exists := buckets[task.ChannelID]
			if !exists {
				bkt = &bucket{
					tasks:        make([]*ScheduledTask, 0, b.maxPerChannel),
					firstArrival: time.Now(),
				}
				buckets[task.ChannelID] = bkt
			}

			if b.maxFrameGap > 0 && bkt.lastFID > 0 {
				gap := task.FrameID - bkt.lastFID
				if gap > b.maxFrameGap {
					b.flushBuckets(buckets)
					b.flushByGap++
					totalTasks = 0
					clearBuckets(buckets)
					resetTimer(timer, b.timeout)

					bkt = &bucket{
						tasks:        make([]*ScheduledTask, 0, b.maxPerChannel),
						firstArrival: time.Now(),
					}
					buckets[task.ChannelID] = bkt
				}
			}
			bkt.lastFID = task.FrameID

			if len(bkt.tasks) < b.maxPerChannel {
				bkt.tasks = append(bkt.tasks, task)
				totalTasks++
			}

			if b.maxWaitPerChannel > 0 && bkt.firstArrival.IsZero() {
				bkt.firstArrival = time.Now()
			}

			if totalTasks >= b.maxBatch {
				b.flushBuckets(buckets)
				b.flushByFull++
				totalTasks = 0
				clearBuckets(buckets)
				resetTimer(timer, b.timeout)
			}

		case <-timer.C:
			if len(buckets) == 0 {
				resetTimer(timer, b.timeout)
				continue
			}

			now := time.Now()

			if b.maxWaitPerChannel > 0 {
				waitTriggered := false
				for _, bkt := range buckets {
					if len(bkt.tasks) > 0 && !bkt.firstArrival.IsZero() {
						if now.Sub(bkt.firstArrival) >= b.maxWaitPerChannel {
							waitTriggered = true
							break
						}
					}
				}
				if waitTriggered {
					b.flushBuckets(buckets)
					b.flushByWait++
					totalTasks = 0
					clearBuckets(buckets)
					resetTimer(timer, b.timeout)
					continue
				}
			}

			if totalTasks > 0 {
				b.flushBuckets(buckets)
				b.flushByTimeout++
				totalTasks = 0
				clearBuckets(buckets)
			}
			resetTimer(timer, b.timeout)
		}
	}
}

// clearBuckets 清空所有桶
func clearBuckets(buckets map[string]*bucket) {
	for chID, bkt := range buckets {
		bkt.reset()
		delete(buckets, chID)
	}
}

// flushBuckets 输出批处理
// 将桶中的任务组装成批处理并发送
func (b *FairBatchBuilder) flushBuckets(buckets map[string]*bucket) {
	// M12: 预分配 allTasks 容量，避免多次扩容
	total := 0
	for _, bkt := range buckets {
		total += len(bkt.tasks)
	}
	allTasks := make([]*ScheduledTask, 0, total)

	for _, bkt := range buckets {
		if len(bkt.tasks) == 0 {
			continue
		}
		allTasks = append(allTasks, bkt.tasks...)
	}

	if len(allTasks) == 0 {
		return
	}

	batch := &Batch{
		Tasks:     allTasks,
		CreatedAt: time.Now(),
	}

	select {
	case b.out <- batch:
		b.batchCount++
		if b.batchCount%100 == 0 {
			b.log.Debugw("batch flushed",
				"batchSize", len(allTasks),
				"channelCount", countNonEmptyBuckets(buckets),
				"totalBatches", b.batchCount,
			)
		}
	default:
		b.dropCount++
		if b.dropCount%10 == 0 {
			b.log.Warnw("batch output full, dropping batch",
				"batchSize", len(allTasks),
				"totalDropped", b.dropCount,
			)
		}

		for _, t := range allTasks {
			metrics.RecordFrameDrop(t.ChannelID, "batch_builder_overflow")
		}
	}
}

// countNonEmptyBuckets 统计非空桶数量
func countNonEmptyBuckets(buckets map[string]*bucket) int {
	count := 0
	for _, bkt := range buckets {
		if len(bkt.tasks) > 0 {
			count++
		}
	}
	return count
}
