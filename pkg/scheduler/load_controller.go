// Package scheduler 提供多通道视频帧调度功能
// load_controller.go 实现负载控制器
// 基于令牌桶算法进行流量控制，防止系统过载
package scheduler

import (
	"math"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/metrics"
)

// LoadMetrics 负载指标
// 记录系统当前的负载状态
type LoadMetrics struct {
	SchedulerQueueDepth int
	BatchQueueDepth     int
	WorkerQueueDepth    int
	TotalBacklog        int
	ProcessingLatency   time.Duration
	ActiveChannels      int
	MaxChannels         int
}

// LoadMetricsProvider 负载指标提供者接口
type LoadMetricsProvider interface {
	GetLoadMetrics() LoadMetrics
}

// tokenBucket 令牌桶
// 实现基于令牌桶的速率限制
type tokenBucket struct {
	mu        sync.Mutex
	tokens    float64
	maxTokens float64
	rate      float64
	lastTime  time.Time
}

// newTokenBucket 创建令牌桶
// rate: 每秒生成的令牌数
// maxTokens: 桶的最大容量
func newTokenBucket(rate, maxTokens float64) *tokenBucket {
	now := time.Now()
	return &tokenBucket{
		tokens:    maxTokens,
		maxTokens: maxTokens,
		rate:      rate,
		lastTime:  now,
	}
}

// allow 检查是否允许通过
// 尝试消耗一个令牌
func (tb *tokenBucket) allow() bool {
	tb.mu.Lock()
	defer tb.mu.Unlock()

	now := time.Now()
	elapsed := now.Sub(tb.lastTime).Seconds()
	if elapsed > 0 {
		tb.tokens += elapsed * tb.rate
		if tb.tokens > tb.maxTokens {
			tb.tokens = tb.maxTokens
		}
		tb.lastTime = now
	}

	if tb.tokens >= 1.0 {
		tb.tokens -= 1.0
		return true
	}
	return false
}

// setRate 设置令牌生成速率
func (tb *tokenBucket) setRate(rate float64) {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	tb.rate = rate
	if tb.maxTokens < rate*0.5 {
		tb.maxTokens = rate * 0.5
	}
	if tb.maxTokens < 1 {
		tb.maxTokens = 1
	}
}

// LoadController 负载控制器
// 通过多种策略控制帧处理速率，防止系统过载
type LoadController struct {
	maxFPSPerChannel map[string]float64
	globalMaxFPS     float64
	overlayMaxAge    time.Duration

	backlogThresholdHigh int
	backlogThresholdLow  int
	latencyThresholdHigh time.Duration
	latencyThresholdLow  time.Duration
	globalDropRatio      float64

	metricsProvider LoadMetricsProvider

	globalBucket   *tokenBucket
	channelBuckets sync.Map // map[string]*tokenBucket，C3: 使用 sync.Map 规避 RLock 下并发写 map 的 fatal
	mu             sync.RWMutex
	log            *zap.SugaredLogger
}

// LoadControllerConfig 负载控制器配置
type LoadControllerConfig struct {
	GlobalMaxFPS         float64
	GlobalDropRatio      float64
	MaxQueueDepth        int
	OverlayMaxAge        time.Duration
	PerChannelFPS        map[string]float64
	BacklogThresholdHigh int
	BacklogThresholdLow  int
	LatencyThresholdHigh time.Duration
	LatencyThresholdLow  time.Duration
	MetricsProvider      LoadMetricsProvider
}

// DefaultLoadControllerConfig 返回默认配置
// 高水位24帧，低水位8帧，延迟阈值200ms/50ms
func DefaultLoadControllerConfig() *LoadControllerConfig {
	return &LoadControllerConfig{
		GlobalMaxFPS:         0,
		GlobalDropRatio:      0,
		MaxQueueDepth:        32,
		OverlayMaxAge:        1 * time.Second,
		BacklogThresholdHigh: 24,
		BacklogThresholdLow:  8,
		LatencyThresholdHigh: 200 * time.Millisecond,
		LatencyThresholdLow:  50 * time.Millisecond,
	}
}

// NewLoadController 创建负载控制器
func NewLoadController(cfg *LoadControllerConfig) *LoadController {
	if cfg == nil {
		cfg = DefaultLoadControllerConfig()
	}

	backlogHigh := cfg.BacklogThresholdHigh
	if backlogHigh <= 0 {
		backlogHigh = 24
	}
	backlogLow := cfg.BacklogThresholdLow
	if backlogLow <= 0 {
		backlogLow = 8
	}

	latencyHigh := cfg.LatencyThresholdHigh
	if latencyHigh <= 0 {
		latencyHigh = 200 * time.Millisecond
	}
	latencyLow := cfg.LatencyThresholdLow
	if latencyLow <= 0 {
		latencyLow = 50 * time.Millisecond
	}

	lc := &LoadController{
		maxFPSPerChannel:     cfg.PerChannelFPS,
		globalMaxFPS:         cfg.GlobalMaxFPS,
		overlayMaxAge:        cfg.OverlayMaxAge,
		backlogThresholdHigh: backlogHigh,
		backlogThresholdLow:  backlogLow,
		latencyThresholdHigh: latencyHigh,
		latencyThresholdLow:  latencyLow,
		globalDropRatio:      cfg.GlobalDropRatio,
		metricsProvider:      cfg.MetricsProvider,
		log: logger.With(
			zap.String("component", "load_controller"),
		),
	}

	if lc.globalMaxFPS > 0 {
		lc.globalBucket = newTokenBucket(lc.globalMaxFPS, lc.globalMaxFPS*0.5)
	}

	for chID, fps := range cfg.PerChannelFPS {
		if fps > 0 {
			// C3: sync.Map 无锁写入
			lc.channelBuckets.Store(chID, newTokenBucket(fps, fps*0.5))
		}
	}

	return lc
}

// SetMetricsProvider 设置指标提供者
func (lc *LoadController) SetMetricsProvider(provider LoadMetricsProvider) {
	lc.mu.Lock()
	defer lc.mu.Unlock()
	lc.metricsProvider = provider
}

// getOrCreateChannelBucket 获取或创建通道令牌桶
// C3: 使用 sync.Map.LoadOrStore 原子处理"不存在则创建"，规避 RLock 下并发写 map 的 fatal
func (lc *LoadController) getOrCreateChannelBucket(channelID string) *tokenBucket {
	if v, ok := lc.channelBuckets.Load(channelID); ok {
		return v.(*tokenBucket)
	}
	newTB := newTokenBucket(0, 5)
	actual, _ := lc.channelBuckets.LoadOrStore(channelID, newTB)
	return actual.(*tokenBucket)
}

func (lc *LoadController) baseChannelRate(channelID string, lm LoadMetrics) float64 {
	if maxFPS, ok := lc.maxFPSPerChannel[channelID]; ok && maxFPS > 0 {
		return maxFPS
	}

	if lm.MaxChannels > 0 && lm.ActiveChannels > 0 && lc.globalMaxFPS > 0 {
		fairFPS := lc.globalMaxFPS / float64(lm.ActiveChannels)
		if fairFPS > 0 {
			return fairFPS * 1.2
		}
	}

	if lc.globalMaxFPS > 0 {
		return lc.globalMaxFPS / 4
	}

	return 30
}

func applyRateFloor(rate float64) float64 {
	if rate < 1 {
		return 1
	}
	return rate
}

func (lc *LoadController) normalizeChannelRate(channelID string, lm LoadMetrics, overloaded bool) {
	tb := lc.getOrCreateChannelBucket(channelID)
	baseRate := lc.baseChannelRate(channelID, lm)
	if overloaded {
		// Reduce from the stable base rate, not from the bucket's current rate.
		tb.setRate(baseRate)
		return
	}
	tb.setRate(baseRate)
}

// ShouldAccept 判断是否应该接受帧处理
// 综合全局和通道级别的速率限制
func (lc *LoadController) ShouldAccept(channelID string, currentFPS float64) bool {
	lc.mu.RLock()
	defer lc.mu.RUnlock()

	if lc.globalBucket != nil {
		if !lc.globalBucket.allow() {
			metrics.RecordFrameDrop(channelID, "load_controller_global_rate")
			return false
		}
	}

	if v, ok := lc.channelBuckets.Load(channelID); ok && v.(*tokenBucket).rate > 0 {
		tb := v.(*tokenBucket)
		if !tb.allow() {
			metrics.RecordFrameDrop(channelID, "load_controller_channel_rate")
			return false
		}
	}

	if lc.metricsProvider != nil {
		lm := lc.metricsProvider.GetLoadMetrics()

		if lc.shouldDropByChannelOverload(channelID, lm) {
			return false
		}

		if lc.shouldDropByBacklog(channelID, lm) {
			return false
		}

		if lc.shouldDropByLatency(channelID, lm) {
			return false
		}

		// When the system is healthy again, restore the bucket to its stable
		// base rate so we recover quickly after a burst.
		if lm.TotalBacklog <= lc.backlogThresholdLow && lm.ProcessingLatency > 0 && lm.ProcessingLatency < lc.latencyThresholdLow {
			lc.normalizeChannelRate(channelID, lm, false)
		}
	}

	return true
}

// shouldDropByChannelOverload 根据通道过载判断是否丢帧
func (lc *LoadController) shouldDropByChannelOverload(channelID string, lm LoadMetrics) bool {
	if lm.MaxChannels <= 0 || lm.ActiveChannels <= 0 {
		return false
	}

	if lm.ActiveChannels > lm.MaxChannels {
		metrics.RecordFrameDrop(channelID, "load_controller_channel_overlimit")
		return true
	}

	channelRatio := float64(lm.ActiveChannels) / float64(lm.MaxChannels)
	if channelRatio <= 0.8 {
		return false
	}

	if lc.globalMaxFPS <= 0 {
		return false
	}

	fairFPS := lc.globalMaxFPS / float64(lm.ActiveChannels)
	if fairFPS <= 0 {
		fairFPS = 1
	}

	perChannelMaxFPS := fairFPS * 1.2
	if maxFPS, ok := lc.maxFPSPerChannel[channelID]; ok && maxFPS > 0 && maxFPS < perChannelMaxFPS {
		perChannelMaxFPS = maxFPS
	}

	tb := lc.getOrCreateChannelBucket(channelID)
	tb.setRate(perChannelMaxFPS)
	if !tb.allow() {
		metrics.RecordFrameDrop(channelID, "load_controller_channel_overload")
		return true
	}

	return false
}

// shouldDropByBacklog 根据积压判断是否丢帧
func (lc *LoadController) shouldDropByBacklog(channelID string, lm LoadMetrics) bool {
	if lm.TotalBacklog >= lc.backlogThresholdHigh {
		metrics.RecordFrameDrop(channelID, "load_controller_backlog_high")
		return true
	}

	if lm.TotalBacklog >= lc.backlogThresholdLow {
		backlogRange := lc.backlogThresholdHigh - lc.backlogThresholdLow
		if backlogRange > 0 {
			overRatio := float64(lm.TotalBacklog-lc.backlogThresholdLow) / float64(backlogRange)
			tb := lc.getOrCreateChannelBucket(channelID)
			baseRate := lc.baseChannelRate(channelID, lm)
			reducedRate := applyRateFloor(baseRate * (1.0 - overRatio*0.7))
			tb.setRate(reducedRate)
			if !tb.allow() {
				metrics.RecordFrameDrop(channelID, "load_controller_backlog_mid")
				return true
			}
		}
	}

	return false
}

// shouldDropByLatency 根据延迟判断是否丢帧
func (lc *LoadController) shouldDropByLatency(channelID string, lm LoadMetrics) bool {
	if lm.ProcessingLatency <= 0 {
		return false
	}

	if lm.ProcessingLatency >= lc.latencyThresholdHigh {
		metrics.RecordFrameDrop(channelID, "load_controller_latency_high")
		return true
	}

	if lm.ProcessingLatency >= lc.latencyThresholdLow {
		latencyRange := lc.latencyThresholdHigh - lc.latencyThresholdLow
		if latencyRange > 0 {
			overRatio := float64(lm.ProcessingLatency-lc.latencyThresholdLow) / float64(latencyRange)
			tb := lc.getOrCreateChannelBucket(channelID)
			baseRate := lc.baseChannelRate(channelID, lm)
			reducedRate := applyRateFloor(baseRate * (1.0 - overRatio*0.7))
			tb.setRate(reducedRate)
			if !tb.allow() {
				metrics.RecordFrameDrop(channelID, "load_controller_latency_mid")
				return true
			}
		}
	}

	return false
}

// GetMaxQueueDepth 获取最大队列深度
func (lc *LoadController) GetMaxQueueDepth() int {
	lc.mu.RLock()
	defer lc.mu.RUnlock()
	return lc.backlogThresholdHigh
}

// GetOverlayMaxAge 获取叠加层最大有效期
func (lc *LoadController) GetOverlayMaxAge() time.Duration {
	lc.mu.RLock()
	defer lc.mu.RUnlock()
	return lc.overlayMaxAge
}

// GetInferenceLagMs 获取推理延迟（毫秒）
func (lc *LoadController) GetInferenceLagMs() float64 {
	lc.mu.RLock()
	defer lc.mu.RUnlock()

	if lc.metricsProvider == nil {
		return 0
	}

	lm := lc.metricsProvider.GetLoadMetrics()

	if lm.ProcessingLatency > 0 {
		return float64(lm.ProcessingLatency.Milliseconds())
	}

	totalBacklog := lm.TotalBacklog
	if totalBacklog <= 0 {
		return 0
	}

	estimatedLagMs := float64(totalBacklog) * 5.0
	if estimatedLagMs > 1000 {
		estimatedLagMs = 1000
	}

	return estimatedLagMs
}

// SetGlobalDropRatio 设置全局丢帧比例
func (lc *LoadController) SetGlobalDropRatio(ratio float64) {
	lc.mu.Lock()
	defer lc.mu.Unlock()

	if math.Abs(lc.globalDropRatio-ratio) < 0.01 {
		return
	}

	lc.globalDropRatio = ratio

	if lc.globalBucket != nil {
		if ratio > 0 && lc.globalMaxFPS > 0 {
			effectiveRate := lc.globalMaxFPS * (1.0 - ratio)
			lc.globalBucket.setRate(effectiveRate)
		} else if lc.globalMaxFPS > 0 {
			lc.globalBucket.setRate(lc.globalMaxFPS)
		}
	}

	lc.log.Infow("global drop ratio updated", "ratio", ratio)
}

// GetRecommendedFPS 获取推荐帧率
// 根据当前负载计算推荐的帧处理速率
func (lc *LoadController) GetRecommendedFPS(channelID string, baseFPS float64) float64 {
	lc.mu.RLock()
	defer lc.mu.RUnlock()

	if lc.metricsProvider == nil {
		return baseFPS
	}

	lm := lc.metricsProvider.GetLoadMetrics()

	recommendedFPS := baseFPS

	if lm.MaxChannels > 0 && lm.ActiveChannels > 0 && lc.globalMaxFPS > 0 {
		fairFPS := lc.globalMaxFPS / float64(lm.ActiveChannels)
		if fairFPS < recommendedFPS {
			recommendedFPS = fairFPS
		}
	}

	if lm.ProcessingLatency >= lc.latencyThresholdHigh {
		recommendedFPS = recommendedFPS * 0.3
	} else if lm.ProcessingLatency >= lc.latencyThresholdLow {
		latencyRange := lc.latencyThresholdHigh - lc.latencyThresholdLow
		if latencyRange > 0 {
			overRatio := float64(lm.ProcessingLatency-lc.latencyThresholdLow) / float64(latencyRange)
			reductionFactor := 1.0 - overRatio*0.5
			recommendedFPS = recommendedFPS * reductionFactor
		}
	}

	if lm.TotalBacklog >= lc.backlogThresholdHigh {
		recommendedFPS = recommendedFPS * 0.3
	} else if lm.TotalBacklog >= lc.backlogThresholdLow {
		backlogRange := lc.backlogThresholdHigh - lc.backlogThresholdLow
		if backlogRange > 0 {
			overRatio := float64(lm.TotalBacklog-lc.backlogThresholdLow) / float64(backlogRange)
			reductionFactor := 1.0 - overRatio*0.5
			adjustedFPS := recommendedFPS * reductionFactor
			if adjustedFPS < recommendedFPS {
				recommendedFPS = adjustedFPS
			}
		}
	}

	minFPS := baseFPS * 0.2
	if recommendedFPS < minFPS {
		recommendedFPS = minFPS
	}

	return recommendedFPS
}

// SetChannelFPS 设置通道帧率限制
func (lc *LoadController) SetChannelFPS(channelID string, fps float64) {
	lc.mu.Lock()
	defer lc.mu.Unlock()

	if currentFPS, ok := lc.maxFPSPerChannel[channelID]; ok && math.Abs(currentFPS-fps) < 0.1 {
		return
	}

	if lc.maxFPSPerChannel == nil {
		lc.maxFPSPerChannel = make(map[string]float64)
	}
	lc.maxFPSPerChannel[channelID] = fps

	tb := lc.getOrCreateChannelBucket(channelID)
	tb.setRate(fps)
	tb.maxTokens = fps * 0.5
	if tb.maxTokens < 1 {
		tb.maxTokens = 1
	}

	lc.log.Infow("channel fps limit updated", "channelID", channelID, "fps", fps)
}

// RemoveChannel 清理该通道的令牌桶与 FPS 限制，防止 channelBuckets/maxFPSPerChannel
// 随动态 channelID 无界增长。应在通道注销/删除时调用（如 Manager.UnregisterSchedulerChannel）。
// sync.Map.Delete 幂等，可重复调用。
func (lc *LoadController) RemoveChannel(channelID string) {
	lc.channelBuckets.Delete(channelID)
	lc.mu.Lock()
	delete(lc.maxFPSPerChannel, channelID)
	lc.mu.Unlock()
}

// GetStats 获取控制器统计信息
func (lc *LoadController) GetStats() map[string]interface{} {
	lc.mu.RLock()
	defer lc.mu.RUnlock()

	stats := map[string]interface{}{
		"global_max_fps":         lc.globalMaxFPS,
		"global_drop_ratio":      lc.globalDropRatio,
		"backlog_threshold_high": lc.backlogThresholdHigh,
		"backlog_threshold_low":  lc.backlogThresholdLow,
		"latency_threshold_high": lc.latencyThresholdHigh.String(),
		"latency_threshold_low":  lc.latencyThresholdLow.String(),
		"overlay_max_age_ms":     lc.overlayMaxAge.Milliseconds(),
	}

	if lc.metricsProvider != nil {
		lm := lc.metricsProvider.GetLoadMetrics()
		stats["scheduler_queue_depth"] = lm.SchedulerQueueDepth
		stats["batch_queue_depth"] = lm.BatchQueueDepth
		stats["worker_queue_depth"] = lm.WorkerQueueDepth
		stats["total_backlog"] = lm.TotalBacklog
		stats["processing_latency_ms"] = lm.ProcessingLatency.Milliseconds()
		stats["active_channels"] = lm.ActiveChannels
		stats["max_channels"] = lm.MaxChannels
	}

	return stats
}
