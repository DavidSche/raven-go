// display_buffer.go — 帧显示缓冲区核心定义
//
// 帧与检测结果同步显示的核心机制。通过缓冲区确保目标框与视频帧严格一致。
//
// 拆分说明（符合规范 9.1 文件大小 < 1000 行）：
//   - display_buffer_dispatch.go — dispatchLoop + dispatch + flushAll
//   - display_buffer_draw.go     — drawOverlay + drawHelpers + parseDrawConfig
//   - display_buffer_stats.go    — PushFrame + PushMetadata + 延迟统计

package webrtc

import (
	"context"
	"image"
	"sync"
	"sync/atomic"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/types"
	"github.com/DavidSche/raven-go/pkg/utils"
)

// OverlayPredictor 预测框提供器接口
// 由 pipeline.TrackerOverlayPredictor 实现，display buffer 通过此接口解耦
type OverlayPredictor interface {
	Predict(captureTime time.Time, frameBounds image.Rectangle) []*types.Detection
	PredictByPTS(streamPTS time.Duration, frameBounds image.Rectangle) []*types.Detection
}

// displayBufferEntry 显示缓冲区条目
// 存储单个视频帧及其关联的检测结果
type displayBufferEntry struct {
	frameID   int64
	img       *image.RGBA
	meta      *types.InferenceResult
	enqueueAt time.Time
	captureAt time.Time
	streamPTS time.Duration
}

// SyncedFrame 同步帧结构
// 包含视频帧图像和对应的检测元数据，用于输出到下游处理
type SyncedFrame struct {
	FrameID   int64
	Image     image.Image
	Metadata  *types.InferenceResult
	CaptureAt time.Time
	DisplayAt time.Time
	StreamPTS time.Duration
}

// LatencyEstimator 延迟估算器接口
// 用于获取推理延迟，实现自适应显示延迟调整
type LatencyEstimator interface {
	GetInferenceLagMs() float64
}

// lagSample 延迟采样，用于滑动窗口 P90 统计
type lagSample struct {
	lagMs float64
	at    time.Time
}

// FrameDisplayBuffer 帧显示缓冲区
//
// 核心功能：
// 1. 缓冲视频帧，等待检测结果到达
// 2. 实现帧与检测结果的精确匹配（confirmed box）
// 3. 精确匹配超时时，用 tracker 外推预测框（predicted box）
// 4. 在帧上绘制检测结果（目标框、标签等）
// 5. displayDelay 使用滑动窗口 P90 统计，避免推理抖动
type FrameDisplayBuffer struct {
	displayDelay    time.Duration
	minDelay        time.Duration
	maxDelay        time.Duration
	maxBuffer       int
	entries         []*displayBufferEntry
	metaIndex       map[int64]*types.InferenceResult
	latestMeta      atomic.Pointer[types.InferenceResult]
	latestOutput    atomic.Pointer[SyncedFrame]
	mu              sync.Mutex
	running         bool
	output          chan *SyncedFrame
	subscribers     map[<-chan *SyncedFrame]chan *SyncedFrame
	subMu           sync.RWMutex
	ctx             context.Context
	cancel          context.CancelFunc
	wg              sync.WaitGroup
	wakeup          chan struct{}
	latencyEst      LatencyEstimator
	predictor       OverlayPredictor
	drawConfig      *utils.DrawConfig
	overlayMaxAge   time.Duration
	metaWaitTimeout time.Duration
	lastMetaTime    atomic.Int64
	lagSamples      []lagSample
	lagWindowSize   int
	lagMu           sync.Mutex
	dispatchCount   int64
	log             *zap.SugaredLogger
}

// FrameDisplayBufferConfig 帧显示缓冲区配置
type FrameDisplayBufferConfig struct {
	DisplayDelay  time.Duration     // 显示延迟
	MinDelay      time.Duration     // 最小延迟
	MaxDelay      time.Duration     // 最大延迟
	MaxBuffer     int               // 最大缓冲帧数
	OutputSize    int               // 输出通道大小
	OverlayMaxAge time.Duration     // 检测结果最大有效期
	DrawConfig    *utils.DrawConfig // 绘制配置
}

// DefaultFrameDisplayBufferConfig 创建默认配置
// 返回包含所有默认值的配置对象
func DefaultFrameDisplayBufferConfig() *FrameDisplayBufferConfig {
	return &FrameDisplayBufferConfig{
		DisplayDelay:  80 * time.Millisecond,  // 默认显示延迟 80ms
		MinDelay:      30 * time.Millisecond,  // 最小延迟 30ms
		MaxDelay:      500 * time.Millisecond, // 最大延迟 500ms
		MaxBuffer:     30,                     // 最大缓冲 30 帧
		OutputSize:    8,                      // 输出通道大小 8
		OverlayMaxAge: 1 * time.Second,        // 检测结果有效期 1 秒
		DrawConfig: &utils.DrawConfig{
			DrawBbox:       true, // 绘制边界框
			DrawLabel:      true, // 绘制标签
			DrawConfidence: true, // 绘制置信度
			LineThickness:  2,    // 线条粗细
			MinBoxSize:     10,   // 最小框尺寸
		},
	}
}

func maxDuration(a, b time.Duration) time.Duration {
	if a > b {
		return a
	}
	return b
}

func minDuration(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}

// NewFrameDisplayBuffer 创建帧显示缓冲区实例
// 参数:
//   - cfg: 配置对象，如果为 nil 则使用默认配置
//
// 返回:
//   - *FrameDisplayBuffer: 缓冲区实例
func NewFrameDisplayBuffer(cfg *FrameDisplayBufferConfig) *FrameDisplayBuffer {
	ctx, cancel := context.WithCancel(context.Background())

	// 使用默认配置
	if cfg == nil {
		cfg = DefaultFrameDisplayBufferConfig()
	}

	// 初始化显示延迟
	delay := cfg.DisplayDelay
	if delay <= 0 {
		delay = 80 * time.Millisecond
	}
	minDelay := cfg.MinDelay
	if minDelay <= 0 {
		minDelay = 30 * time.Millisecond
	}
	maxDelay := cfg.MaxDelay
	if maxDelay <= 0 {
		maxDelay = 300 * time.Millisecond
	}
	// 确保延迟在有效范围内
	if delay < minDelay {
		delay = minDelay
	}
	if delay > maxDelay {
		delay = maxDelay
	}

	// 初始化缓冲区大小
	maxBuf := cfg.MaxBuffer
	if maxBuf <= 0 {
		maxBuf = 30
	}

	// 初始化输出通道大小
	outSize := cfg.OutputSize
	if outSize <= 0 {
		outSize = 8
	}

	// 初始化检测结果有效期
	overlayMaxAge := cfg.OverlayMaxAge
	if overlayMaxAge <= 0 {
		overlayMaxAge = 1 * time.Second
	}

	// 根据有效期计算等待超时时间
	metaWaitTimeout := 150 * time.Millisecond
	if overlayMaxAge > 0 {
		metaWaitTimeout = minDuration(maxDuration(metaWaitTimeout, overlayMaxAge/4), 500*time.Millisecond)
	}

	// 初始化绘制配置
	drawCfg := cfg.DrawConfig
	if drawCfg == nil {
		drawCfg = &utils.DrawConfig{
			DrawBbox:       true,
			DrawLabel:      true,
			DrawConfidence: true,
			LineThickness:  2,
			MinBoxSize:     10,
		}
	}

	return &FrameDisplayBuffer{
		displayDelay:    delay,
		minDelay:        minDelay,
		maxDelay:        maxDelay,
		maxBuffer:       maxBuf,
		entries:         make([]*displayBufferEntry, 0, maxBuf),
		metaIndex:       make(map[int64]*types.InferenceResult),
		output:          make(chan *SyncedFrame, outSize),
		subscribers:     make(map[<-chan *SyncedFrame]chan *SyncedFrame),
		ctx:             ctx,
		cancel:          cancel,
		wakeup:          make(chan struct{}, 1),
		overlayMaxAge:   overlayMaxAge,
		metaWaitTimeout: metaWaitTimeout,
		drawConfig:      drawCfg,
		lagWindowSize:   60,
		lagSamples:      make([]lagSample, 0, 60),
		log: logger.With(
			zap.String("component", "frame_display_buffer"),
		),
	}
}

// SetLatencyEstimator 设置延迟估算器
// 用于实现自适应显示延迟调整
func (b *FrameDisplayBuffer) SetLatencyEstimator(est LatencyEstimator) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.latencyEst = est
}

// SetOverlayPredictor 设置预测框提供器
// 当精确匹配超时时，通过此接口获取基于 tracker 的预测框
func (b *FrameDisplayBuffer) inferenceGraceWindow() time.Duration {
	return maxDuration(2*time.Second, maxDuration(b.overlayMaxAge*8, b.maxDelay*4))
}

func (b *FrameDisplayBuffer) holdOverlayWindow() time.Duration {
	return maxDuration(2*time.Second, b.overlayMaxAge*8)
}

func (b *FrameDisplayBuffer) SetOverlayPredictor(p OverlayPredictor) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.predictor = p
}

// SetDrawConfig 设置绘制配置
// 用于动态更新目标框绘制参数
func (b *FrameDisplayBuffer) SetDrawConfig(cfg *utils.DrawConfig) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if cfg != nil {
		b.drawConfig = cfg
	}
}

// Start 启动缓冲区处理循环
// 启动 dispatchLoop 协程，开始处理帧和检测结果的匹配
func (b *FrameDisplayBuffer) Start() {
	b.mu.Lock()
	if b.running {
		b.mu.Unlock()
		return
	}
	b.running = true
	b.mu.Unlock()

	b.wg.Add(1)
	go b.dispatchLoop()

	b.log.Infow("frame display buffer started",
		"displayDelay", b.displayDelay.String(),
		"minDelay", b.minDelay.String(),
		"maxDelay", b.maxDelay.String(),
	)
}

// Stop 停止缓冲区处理
// 取消上下文，等待处理协程退出
func (b *FrameDisplayBuffer) Stop() {
	b.mu.Lock()
	if !b.running {
		b.mu.Unlock()
		return
	}
	b.running = false
	b.mu.Unlock()

	b.cancel()
	b.wg.Wait()

	b.log.Infow("frame display buffer stopped")
}

// Output 获取输出通道
// 下游通过此通道接收同步后的帧
func (b *FrameDisplayBuffer) Output() <-chan *SyncedFrame {
	return b.output
}

func (b *FrameDisplayBuffer) Subscribe() <-chan *SyncedFrame {
	ch := make(chan *SyncedFrame, 8)
	b.subMu.Lock()
	b.subscribers[ch] = ch
	b.subMu.Unlock()

	if latest := b.latestOutput.Load(); latest != nil {
		select {
		case ch <- latest:
		default:
		}
	}

	return ch
}

func (b *FrameDisplayBuffer) Unsubscribe(ch <-chan *SyncedFrame) {
	b.subMu.Lock()
	delete(b.subscribers, ch)
	b.subMu.Unlock()
}

func (b *FrameDisplayBuffer) GetLatestOutput() *SyncedFrame {
	return b.latestOutput.Load()
}

// signalWakeup 发送唤醒信号
// 非阻塞方式通知 dispatchLoop 有新数据需要处理
func (b *FrameDisplayBuffer) signalWakeup() {
	select {
	case b.wakeup <- struct{}{}:
	default:
	}
}

// SetDisplayDelay 设置显示延迟
//
// 参数:
//   - d: 建议的显示延迟
//
// 调整策略：
// 1. 延迟必须在 minDelay 和 maxDelay 范围内
// 2. 使用平滑过渡，避免延迟突变
// 3. 变化小于 20ms 时不调整
func (b *FrameDisplayBuffer) SetDisplayDelay(d time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()
	// 限制延迟范围
	if d < b.minDelay {
		d = b.minDelay
	}
	if d > b.maxDelay {
		d = b.maxDelay
	}
	// 计算变化量
	old := b.displayDelay
	diff := d - old
	if diff < 0 {
		diff = -diff
	}
	// 变化太小，不调整
	if diff < 20*time.Millisecond {
		return
	}
	// 平滑过渡：新延迟 = 旧延迟 + (建议延迟 - 旧延迟) * 0.3
	smoothed := old + (d-old)*3/10
	b.displayDelay = smoothed
	b.log.Debugw("display delay updated", "delay", smoothed.String(), "suggested", d.String())
}

// BufferDepth 获取缓冲区深度
// 返回当前缓冲区中的帧数量
func (b *FrameDisplayBuffer) BufferDepth() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.entries)
}

// GetDisplayDelay 获取当前显示延迟
func (b *FrameDisplayBuffer) GetDisplayDelay() time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.displayDelay
}
