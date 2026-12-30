// Package scheduler 提供多通道视频帧调度功能
// adaptive_controller.go 实现自适应控制器
// 根据系统负载动态调整批处理大小、通道权重和帧率限制
package scheduler

import (
	"context"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/pkg/logger"
)

// ChannelMetrics 通道指标
// 记录单个通道的运行状态和性能数据
type ChannelMetrics struct {
	ChannelID       string
	QueueDepth      int
	DropRate        float64
	AvgLatency      time.Duration
	CurrentFPS      float64
	EffectiveWeight int
}

// AdaptiveController 自适应控制器
// 监控系统负载，动态调整调度参数以优化性能
type AdaptiveController struct {
	scheduler    *Scheduler
	batchBuilder *FairBatchBuilder
	loadCtrl     *LoadController

	baseWeights     map[string]int
	highWaterMark   int
	lowWaterMark    int
	baseBatch       int
	maxBatchLimit   int
	minBatch        int
	adjustInterval  time.Duration
	minWeightFactor float64

	channelMetrics map[string]*ChannelMetrics
	mu             sync.RWMutex
	ctx            context.Context
	cancel         context.CancelFunc
	wg             sync.WaitGroup
	running        bool
	log            *zap.SugaredLogger

	lastBacklog int
	lastLatency time.Duration
	lastBatch   int
	smoothAlpha float64
}

// AdaptiveControllerConfig 自适应控制器配置
type AdaptiveControllerConfig struct {
	HighWaterMark   int
	LowWaterMark    int
	BaseBatch       int
	MaxBatchLimit   int
	MinBatch        int
	AdjustInterval  time.Duration
	MinWeightFactor float64
}

// DefaultAdaptiveControllerConfig 返回默认配置
// 高水位50帧，低水位10帧，基础批处理4帧
func DefaultAdaptiveControllerConfig() *AdaptiveControllerConfig {
	return &AdaptiveControllerConfig{
		HighWaterMark:   50,
		LowWaterMark:    10,
		BaseBatch:       4,
		MaxBatchLimit:   8,
		MinBatch:        1,
		AdjustInterval:  200 * time.Millisecond,
		MinWeightFactor: 0.2,
	}
}

// NewAdaptiveController 创建自适应控制器
func NewAdaptiveController(
	sched *Scheduler,
	bb *FairBatchBuilder,
	lc *LoadController,
	cfg *AdaptiveControllerConfig,
) *AdaptiveController {
	ctx, cancel := context.WithCancel(context.Background())

	if cfg == nil {
		cfg = DefaultAdaptiveControllerConfig()
	}

	baseBatch := cfg.BaseBatch
	if baseBatch <= 0 {
		baseBatch = 4
	}

	return &AdaptiveController{
		scheduler:       sched,
		batchBuilder:    bb,
		loadCtrl:        lc,
		baseWeights:     make(map[string]int),
		highWaterMark:   cfg.HighWaterMark,
		lowWaterMark:    cfg.LowWaterMark,
		baseBatch:       baseBatch,
		maxBatchLimit:   cfg.MaxBatchLimit,
		minBatch:        cfg.MinBatch,
		adjustInterval:  cfg.AdjustInterval,
		minWeightFactor: cfg.MinWeightFactor,
		channelMetrics:  make(map[string]*ChannelMetrics),
		ctx:             ctx,
		cancel:          cancel,
		smoothAlpha:     0.3,
		log: logger.With(
			zap.String("component", "adaptive_controller"),
		),
	}
}

// Start 启动自适应控制器
func (ac *AdaptiveController) Start() {
	ac.mu.Lock()
	if ac.running {
		ac.mu.Unlock()
		return
	}
	ac.running = true
	ac.mu.Unlock()

	ac.wg.Add(1)
	go ac.runLoop()
	ac.log.Infow("adaptive controller started",
		"adjustInterval", ac.adjustInterval.String(),
		"highWaterMark", ac.highWaterMark,
		"lowWaterMark", ac.lowWaterMark,
		"baseBatch", ac.baseBatch,
		"maxBatchLimit", ac.maxBatchLimit,
	)
}

// Stop 停止自适应控制器
func (ac *AdaptiveController) Stop() {
	ac.mu.Lock()
	if !ac.running {
		ac.mu.Unlock()
		return
	}
	ac.running = false
	ac.mu.Unlock()

	ac.cancel()
	ac.wg.Wait()
	ac.log.Infow("adaptive controller stopped")
}

// runLoop 控制主循环
// 定期执行自适应调整
func (ac *AdaptiveController) runLoop() {
	defer ac.wg.Done()
	defer func() {
		if r := recover(); r != nil {
			ac.log.Errorw("adaptive controller run loop panic", "error", r)
		}
	}()

	ticker := time.NewTicker(ac.adjustInterval)
	defer ticker.Stop()

	adjustCount := 0

	for {
		select {
		case <-ac.ctx.Done():
			return
		case <-ticker.C:
			ac.adjust(adjustCount)
			adjustCount++
		}
	}
}

// adjust 执行自适应调整
// 根据负载指标调整权重、批处理大小和帧率限制
func (ac *AdaptiveController) adjust(tick int) {
	lm := LoadMetrics{}
	if ac.loadCtrl != nil && ac.loadCtrl.metricsProvider != nil {
		lm = ac.loadCtrl.metricsProvider.GetLoadMetrics()
	}

	backlogChanged := ac.isBacklogSignificantChange(lm.TotalBacklog)
	latencyChanged := ac.isLatencySignificantChange(lm.ProcessingLatency)
	needsAdjust := backlogChanged || latencyChanged || tick%5 == 0

	if needsAdjust {
		ac.adjustWeights(lm)
		ac.adjustBatchSize(lm)
		ac.adjustFPSLimits(lm)
		ac.adjustPerChannelFPS(lm)
	}

	ac.collectChannelMetrics(lm)

	ac.lastBacklog = lm.TotalBacklog
	ac.lastLatency = lm.ProcessingLatency
	//   CHE 5-->50
	if tick%50 == 0 {
		ac.log.Debugw("adaptive adjustment",
			"totalBacklog", lm.TotalBacklog,
			"processingLatency", lm.ProcessingLatency.String(),
			"currentMaxBatch", ac.batchBuilder.maxBatch,
			"activeChannels", lm.ActiveChannels,
			"maxChannels", lm.MaxChannels,
			"backlogChanged", backlogChanged,
			"latencyChanged", latencyChanged,
		)
	}
}

// isBacklogSignificantChange 检查积压是否发生显著变化
func (ac *AdaptiveController) isBacklogSignificantChange(currentBacklog int) bool {
	if ac.lastBacklog == 0 && currentBacklog > 0 {
		return true
	}
	if ac.lastBacklog > 0 && currentBacklog == 0 {
		return true
	}
	if ac.highWaterMark > 0 {
		threshold := ac.highWaterMark / 5
		if threshold < 2 {
			threshold = 2
		}
		diff := currentBacklog - ac.lastBacklog
		if diff < 0 {
			diff = -diff
		}
		if diff >= threshold {
			return true
		}
	}
	return false
}

// isLatencySignificantChange 检查延迟是否发生显著变化
func (ac *AdaptiveController) isLatencySignificantChange(currentLatency time.Duration) bool {
	if ac.lastLatency == 0 && currentLatency > 0 {
		return true
	}
	if ac.lastLatency > 0 && currentLatency == 0 {
		return true
	}
	if ac.loadCtrl != nil {
		threshold := ac.loadCtrl.latencyThresholdLow / 5
		if threshold < 5*time.Millisecond {
			threshold = 5 * time.Millisecond
		}
		diff := currentLatency - ac.lastLatency
		if diff < 0 {
			diff = -diff
		}
		if diff >= threshold {
			return true
		}
	}
	return false
}

// adjustWeights 调整通道权重
// 根据积压情况动态调整各通道的调度权重
func (ac *AdaptiveController) adjustWeights(lm LoadMetrics) {
	if ac.scheduler == nil || len(ac.baseWeights) == 0 {
		return
	}

	if ac.scheduler.strategy != Weighted {
		return
	}

	var factor float64 = 1.0
	if ac.highWaterMark > 0 && lm.TotalBacklog > 0 {
		factor = 1.0 - float64(lm.TotalBacklog)/float64(ac.highWaterMark)
		if factor < ac.minWeightFactor {
			factor = ac.minWeightFactor
		}
		if factor > 1.0 {
			factor = 1.0
		}
	}

	channelFactor := 1.0
	if lm.MaxChannels > 0 && lm.ActiveChannels > 0 {
		channelRatio := float64(lm.ActiveChannels) / float64(lm.MaxChannels)
		if channelRatio > 0.75 {
			channelFactor = 1.0 - (channelRatio-0.75)/0.25*0.5
			if channelFactor < 0.5 {
				channelFactor = 0.5
			}
		}
	}

	newWeights := make(map[string]int)
	for ch, bw := range ac.baseWeights {
		newW := int(float64(bw) * factor * channelFactor)
		if newW < 1 {
			newW = 1
		}
		newWeights[ch] = newW
	}

	ac.scheduler.SetWeights(newWeights)
}

// adjustBatchSize 调整批处理大小
// 积压高时减小批处理，积压低时增大批处理
func (ac *AdaptiveController) adjustBatchSize(lm LoadMetrics) {
	if ac.batchBuilder == nil {
		return
	}

	currentBatch := ac.batchBuilder.maxBatch
	targetBatch := 0

	if lm.TotalBacklog > ac.highWaterMark {
		targetBatch = ac.baseBatch / 2
		if targetBatch < ac.minBatch {
			targetBatch = ac.minBatch
		}
	} else if lm.TotalBacklog < ac.lowWaterMark {
		targetBatch = ac.baseBatch * 2
		if targetBatch > ac.maxBatchLimit {
			targetBatch = ac.maxBatchLimit
		}
	} else {
		targetBatch = ac.baseBatch
	}

	newBatch := int(float64(currentBatch)*(1-ac.smoothAlpha) + float64(targetBatch)*ac.smoothAlpha)
	if newBatch < ac.minBatch {
		newBatch = ac.minBatch
	}
	if newBatch > ac.maxBatchLimit {
		newBatch = ac.maxBatchLimit
	}

	if newBatch != currentBatch {
		ac.batchBuilder.SetMaxBatch(newBatch)
		ac.lastBatch = newBatch
		if newBatch < currentBatch {
			ac.log.Infow("batch size reduced due to high backlog",
				"backlog", lm.TotalBacklog,
				"oldBatch", currentBatch,
				"newBatch", newBatch,
				"targetBatch", targetBatch,
			)
		} else {
			ac.log.Infow("batch size increased due to low backlog",
				"backlog", lm.TotalBacklog,
				"oldBatch", currentBatch,
				"newBatch", newBatch,
				"targetBatch", targetBatch,
			)
		}
	}
}

// adjustFPSLimits 调整全局帧率限制
// 根据处理延迟动态调整丢帧比例
func (ac *AdaptiveController) adjustFPSLimits(lm LoadMetrics) {
	if ac.loadCtrl == nil {
		return
	}

	if lm.ProcessingLatency > 0 {
		latencyMs := lm.ProcessingLatency.Milliseconds()
		thresholdHighMs := ac.loadCtrl.latencyThresholdHigh.Milliseconds()
		thresholdLowMs := ac.loadCtrl.latencyThresholdLow.Milliseconds()

		if latencyMs > thresholdHighMs {
			ac.loadCtrl.SetGlobalDropRatio(0.5)
		} else if latencyMs > thresholdLowMs {
			ratio := float64(latencyMs-thresholdLowMs) / float64(thresholdHighMs-thresholdLowMs) * 0.3
			ac.loadCtrl.SetGlobalDropRatio(ratio)
		} else {
			ac.loadCtrl.SetGlobalDropRatio(0)
		}
	}
}

// adjustPerChannelFPS 调整每通道帧率限制
// 公平分配全局帧率资源给各通道
func (ac *AdaptiveController) adjustPerChannelFPS(lm LoadMetrics) {
	if ac.loadCtrl == nil || lm.MaxChannels <= 0 || lm.ActiveChannels <= 0 {
		return
	}

	globalMaxFPS := ac.loadCtrl.globalMaxFPS
	if globalMaxFPS <= 0 {
		return
	}

	fairFPS := globalMaxFPS / float64(lm.ActiveChannels)

	for chID := range ac.baseWeights {
		channelMaxFPS := fairFPS
		if perChMax, ok := ac.loadCtrl.maxFPSPerChannel[chID]; ok && perChMax > 0 && perChMax < channelMaxFPS {
			channelMaxFPS = perChMax
		}

		if channelMaxFPS < 2 {
			channelMaxFPS = 2
		}

		ac.loadCtrl.SetChannelFPS(chID, channelMaxFPS)
	}
}

// collectChannelMetrics 收集通道指标
func (ac *AdaptiveController) collectChannelMetrics(lm LoadMetrics) {
	ac.mu.Lock()
	defer ac.mu.Unlock()

	if ac.scheduler == nil {
		return
	}

	type snapshot struct {
		chID   string
		depth  int
		weight int
	}

	ac.scheduler.mu.RLock()
	snapshots := make([]snapshot, 0, len(ac.scheduler.keys))
	for _, chID := range ac.scheduler.keys {
		q := ac.scheduler.queues[chID]
		q.mu.Lock()
		depth := q.len()
		q.mu.Unlock()

		w := 1
		if v, ok := ac.scheduler.weights[chID]; ok {
			w = v
		}
		snapshots = append(snapshots, snapshot{chID: chID, depth: depth, weight: w})
	}
	ac.scheduler.mu.RUnlock()

	for _, sn := range snapshots {
		cm, exists := ac.channelMetrics[sn.chID]
		if !exists {
			cm = &ChannelMetrics{ChannelID: sn.chID}
			ac.channelMetrics[sn.chID] = cm
		}
		cm.QueueDepth = sn.depth
		cm.EffectiveWeight = sn.weight
	}
}

// RegisterChannel 注册通道
// 设置通道的基础权重
func (ac *AdaptiveController) RegisterChannel(channelID string, baseWeight int) {
	ac.mu.Lock()
	defer ac.mu.Unlock()

	if baseWeight <= 0 {
		baseWeight = 1
	}
	ac.baseWeights[channelID] = baseWeight

	if ac.scheduler != nil {
		ac.scheduler.weights[channelID] = baseWeight
	}

	ac.channelMetrics[channelID] = &ChannelMetrics{
		ChannelID:       channelID,
		EffectiveWeight: baseWeight,
	}
}

// UnregisterChannel 注销通道
func (ac *AdaptiveController) UnregisterChannel(channelID string) {
	ac.mu.Lock()
	defer ac.mu.Unlock()

	delete(ac.baseWeights, channelID)
	delete(ac.channelMetrics, channelID)
}

// GetChannelMetrics 获取所有通道指标
func (ac *AdaptiveController) GetChannelMetrics() []ChannelMetrics {
	ac.mu.RLock()
	defer ac.mu.RUnlock()

	result := make([]ChannelMetrics, 0, len(ac.channelMetrics))
	for _, cm := range ac.channelMetrics {
		result = append(result, *cm)
	}
	return result
}

// GetStats 获取控制器统计信息
func (ac *AdaptiveController) GetStats() map[string]interface{} {
	ac.mu.RLock()
	defer ac.mu.RUnlock()

	stats := map[string]interface{}{
		"high_water_mark":    ac.highWaterMark,
		"low_water_mark":     ac.lowWaterMark,
		"base_batch":         ac.baseBatch,
		"max_batch_limit":    ac.maxBatchLimit,
		"min_batch":          ac.minBatch,
		"adjust_interval_ms": ac.adjustInterval.Milliseconds(),
		"min_weight_factor":  ac.minWeightFactor,
		"channel_count":      len(ac.baseWeights),
	}

	if ac.batchBuilder != nil {
		stats["current_max_batch"] = ac.batchBuilder.maxBatch
	}

	return stats
}
