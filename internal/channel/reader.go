package channel

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/pkg/clock"
	"github.com/DavidSche/raven-go/pkg/errors"
	"github.com/DavidSche/raven-go/pkg/ffmpeg"
	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/types"
	"github.com/DavidSche/raven-go/pkg/utils"
)

type VideoReader struct {
	channelID                 string
	source                    string
	frameQueue                chan *Frame
	ctx                       context.Context
	cancel                    context.CancelFunc
	wg                        sync.WaitGroup
	running                   bool
	mu                        sync.Mutex
	frameID                   int64
	mediaClock                *MediaClock
	reconnect                 bool
	maxRetries                int
	retryDelay                time.Duration
	baseRetryDelay            time.Duration
	maxRetryDelay             time.Duration
	slowProbeCount            int           // 进入慢速探测的重试次数阈值
	slowProbeInterval         time.Duration // 慢速探测间隔
	decoder                   *ffmpeg.Decoder
	width                     int
	height                    int
	captureWidth              int
	captureHeight             int
	targetFPS                 float64
	sourceFPS                 float64
	rtspTransport             string
	probeSize                 int
	analyzeDuration           int
	maxDelay                  int
	loopLocalFile             bool
	frameSkipCount            int64
	sceneChangeSampleInterval int64 // P1-3: 场景变化检测采样间隔，默认每5帧
	adaptiveDrop              bool
	queueThreshold            float64
	dropRatio                 float64
	lastFrameSample           []byte
	firstFrame                *Frame
	decoderStartRetries       int           // 解码器启动内部重试次数
	decoderStartDelay         time.Duration // 解码器启动重试间隔
	validateTimeout           time.Duration // 首帧验证超时
	readFrameTimeout          time.Duration // 读帧超时
	onStatus                  func(status string)
	onReconnect               func()          // 断线回调（每次重连尝试前触发）
	onRecovered               func()          // 恢复回调（重连成功后触发）
	onPermanentError          func(err error) // 永久错误回调（不可重试的错误）
	log                       *zap.SugaredLogger
}

type Frame struct {
	ID     int64
	Data   []byte
	Image  image.Image
	Width  int
	Height int
	// CaptureWidth/Height are source-declared; Width/Height are decoder output.
	CaptureWidth     int
	CaptureHeight    int
	Timestamp        time.Time
	FrameCaptureTime time.Time
	StreamPTS        time.Duration
	// Monotonic boundary readings are populated by the decode loop and required
	// by anomaly tasks. They must never be mixed with wall-clock values.
	FrameReceivedMonotonicNS int64
	DecodeMonotonicNS        int64
}

func NewFrame(data []byte, img image.Image, id int64, width, height int) *Frame {
	return &Frame{
		ID:        id,
		Data:      data,
		Image:     img,
		Width:     width,
		Height:    height,
		Timestamp: time.Now(),
	}
}

func (f *Frame) ToImage() image.Image {
	return f.Image
}

func (f *Frame) ToBytes() []byte {
	return f.Data
}

type VideoReaderConfig struct {
	FrameQueueSize      int
	Reconnect           bool
	MaxRetries          int
	RetryDelay          time.Duration
	Width               int
	Height              int
	CaptureWidth        int
	CaptureHeight       int
	FPS                 float64
	TargetFPS           float64
	AdaptiveDrop        bool
	QueueThreshold      float64
	RTSPTransport       string
	ProbeSize           int
	AnalyzeDuration     int
	MaxDelay            int
	LoopLocalFile       bool
	SlowProbeCount      int           // 进入慢速探测的重试次数阈值，默认 10
	SlowProbeInterval   time.Duration // 慢速探测间隔，默认 5 分钟
	ReadFrameTimeout    time.Duration // 读帧超时，默认 5 秒
	DecoderStartRetries int           // 解码器启动内部重试次数，默认 3
	DecoderStartDelay   time.Duration // 解码器启动重试间隔，默认 500ms
	ValidateTimeout     time.Duration // 首帧验证超时，默认 5 秒
}

func DefaultVideoReaderConfig() *VideoReaderConfig {
	return &VideoReaderConfig{
		FrameQueueSize:      4,
		Reconnect:           true,
		MaxRetries:          -1,
		RetryDelay:          5 * time.Second,
		Width:               640,
		Height:              480,
		FPS:                 30,
		TargetFPS:           20,
		AdaptiveDrop:        true,
		QueueThreshold:      0.5,
		RTSPTransport:       "tcp",
		ProbeSize:           32768,
		AnalyzeDuration:     0,
		MaxDelay:            0,
		SlowProbeCount:      10,
		SlowProbeInterval:   5 * time.Minute,
		ReadFrameTimeout:    5 * time.Second,
		DecoderStartRetries: 3,
		DecoderStartDelay:   500 * time.Millisecond,
		ValidateTimeout:     5 * time.Second,
	}
}

func NewVideoReaderWithConfig(channelID, source string, frameQueue chan *Frame, cfg *VideoReaderConfig) (*VideoReader, error) {
	ctx, cancel := context.WithCancel(context.Background())

	if cfg == nil {
		cfg = DefaultVideoReaderConfig()
	}

	reader := &VideoReader{
		channelID:           channelID,
		source:              source,
		frameQueue:          frameQueue,
		ctx:                 ctx,
		cancel:              cancel,
		mediaClock:          NewMediaClock(cfg.TargetFPS),
		reconnect:           cfg.Reconnect,
		maxRetries:          cfg.MaxRetries,
		retryDelay:          cfg.RetryDelay,
		baseRetryDelay:      2 * time.Second,
		maxRetryDelay:       60 * time.Second,
		slowProbeCount:      cfg.SlowProbeCount,
		slowProbeInterval:   cfg.SlowProbeInterval,
		width:               cfg.Width,
		height:              cfg.Height,
		captureWidth:        cfg.CaptureWidth,
		captureHeight:       cfg.CaptureHeight,
		targetFPS:           cfg.TargetFPS,
		sourceFPS:           cfg.FPS,
		rtspTransport:       cfg.RTSPTransport,
		probeSize:           defaultProbeSize(cfg.ProbeSize),
		analyzeDuration:     cfg.AnalyzeDuration,
		maxDelay:            cfg.MaxDelay,
		loopLocalFile:       cfg.LoopLocalFile,
		adaptiveDrop:        cfg.AdaptiveDrop,
		queueThreshold:      cfg.QueueThreshold,
		dropRatio:           0.0,
		decoderStartRetries: cfg.DecoderStartRetries,
		decoderStartDelay:   cfg.DecoderStartDelay,
		validateTimeout:     cfg.ValidateTimeout,
		readFrameTimeout:    cfg.ReadFrameTimeout,
		log: logger.With(
			zap.String("component", "video_reader"),
			zap.String("channelID", channelID),
		),
	}

	if cfg.RetryDelay > 0 {
		reader.baseRetryDelay = cfg.RetryDelay
	}
	if reader.slowProbeCount <= 0 {
		reader.slowProbeCount = 10
	}
	if reader.slowProbeInterval <= 0 {
		reader.slowProbeInterval = 5 * time.Minute
	}
	if reader.decoderStartRetries <= 0 {
		reader.decoderStartRetries = 3
	}
	if reader.decoderStartDelay <= 0 {
		reader.decoderStartDelay = 500 * time.Millisecond
	}
	if reader.validateTimeout <= 0 {
		reader.validateTimeout = 5 * time.Second
	}
	if reader.readFrameTimeout <= 0 {
		reader.readFrameTimeout = 5 * time.Second
	}
	if reader.captureWidth <= 0 {
		reader.captureWidth = reader.width
	}
	if reader.captureHeight <= 0 {
		reader.captureHeight = reader.height
	}

	reader.log.Infow("video reader created",
		"source", utils.SanitizeURL(source),
		"resolution", fmt.Sprintf("%dx%d", cfg.Width, cfg.Height),
		"targetFPS", cfg.TargetFPS,
	)

	return reader, nil
}

func (r *VideoReader) Start() {
	r.mu.Lock()
	if r.running {
		r.mu.Unlock()
		return
	}
	r.running = true
	r.mu.Unlock()

	r.log.Infow("video reader starting")
	r.wg.Add(1)
	go r.readLoop()
}

func (r *VideoReader) Stop() {
	r.mu.Lock()
	if !r.running {
		r.mu.Unlock()
		return
	}
	r.running = false
	r.mu.Unlock()

	r.log.Infow("video reader stopping")
	r.cancel()

	if r.decoder != nil {
		_ = r.decoder.Stop()
	}

	r.wg.Wait()
	r.log.Infow("video reader stopped")
}

func (r *VideoReader) readLoop() {
	defer r.wg.Done()
	defer func() {
		if rec := recover(); rec != nil {
			r.log.Errorw("readLoop panic", "error", rec)
		}
	}()

	r.log.Infow("read loop started", "source", utils.SanitizeURL(r.source))

	if !ffmpeg.CheckFFmpegAvailable() {
		r.log.Errorw("ffmpeg not available, falling back to dummy frames")
		r.dummyLoop()
		return
	}

	retryCount := 0
	for {
		if r.maxRetries >= 0 && retryCount > r.maxRetries {
			r.log.Warnw("max retries reached, stopping", "retries", retryCount-1, "maxRetries", r.maxRetries)
			return
		}

		if retryCount > 0 {
			delay := r.backoffDelay(retryCount)
			r.log.Infow("retry backoff", "attempt", retryCount, "delay", delay, "maxRetries", r.maxRetries)
			r.emitStatus("reconnecting")
			// 通知上层断线，正在重连
			if r.onReconnect != nil {
				r.onReconnect()
			}
			select {
			case <-time.After(delay):
			case <-r.ctx.Done():
				r.log.Infow("read loop stopped")
				return
			}
		}

		err := r.startDecoderWithValidation()
		if err != nil {
			// 通道正在被停止（context 已取消）：预期行为，静默退出，
			// 不触发 onPermanentError 误报（E2E 实测：端口冲突二次启动 graceful shutdown 时误报"不可恢复错误"）
			if r.ctx.Err() != nil {
				r.log.Infow("read loop stopped during decoder start")
				return
			}

			classifiedErr := errors.Classify(err, "video_reader")
			r.log.Errorw("failed to start decoder",
				"error", classifiedErr,
				"errorClass", classifiedErr.Class.String(),
				"retryable", classifiedErr.Retryable,
			)
			r.emitStatus("reconnecting")

			// 与 readFrames 错误分支对齐：降级错误不触发永久错误（context canceled 等停止期误报）
			if !classifiedErr.Retryable && !errors.IsDegraded(classifiedErr) {
				r.log.Errorw("permanent error, stopping reconnect", "errorClass", classifiedErr.Class.String())
				if r.onPermanentError != nil {
					r.onPermanentError(classifiedErr)
				}
				break
			}

			if !r.reconnect {
				break
			}
			retryCount++
			continue
		}

		// 解码器启动成功，重连恢复
		if retryCount > 0 {
			r.log.Infow("reconnected successfully", "previousAttempts", retryCount)
			if r.onRecovered != nil {
				r.onRecovered()
			}
		}
		retryCount = 0

		err = r.readFrames()
		if err != nil {
			// 通道正在被停止（context 已取消）：静默退出，避免 shutdown 期间产生误导性 error/warn 日志
			if r.ctx.Err() != nil {
				r.log.Infow("read loop stopped during read frames")
				return
			}

			classifiedErr := errors.Classify(err, "video_reader")
			r.log.Errorw("read error",
				"error", classifiedErr,
				"errorClass", classifiedErr.Class.String(),
				"retryable", classifiedErr.Retryable,
			)

			if errors.IsDegraded(classifiedErr) {
				r.log.Warnw("degraded error, continuing with reduced quality")
			}

			if r.decoder != nil {
				r.log.Debugw("ffmpeg stderr", "stderr", r.decoder.GetStderr())
			}

			if !classifiedErr.Retryable && !errors.IsDegraded(classifiedErr) {
				r.log.Errorw("permanent error, stopping reconnect", "errorClass", classifiedErr.Class.String())
				if r.onPermanentError != nil {
					r.onPermanentError(classifiedErr)
				}
				r.stopDecoder()
				break
			}
		}

		r.stopDecoder()

		select {
		case <-r.ctx.Done():
			r.log.Infow("read loop stopped")
			return
		default:
		}

		if !r.reconnect {
			break
		}

		retryCount++
	}

	r.log.Infow("read loop ended")
}

func defaultProbeSize(value int) int {
	if value <= 0 {
		return 32768
	}
	return value
}

func (r *VideoReader) startDecoder() error {
	maxStartAttempts := r.decoderStartRetries
	startRetryDelay := r.decoderStartDelay

	for attempt := 1; attempt <= maxStartAttempts; attempt++ {
		select {
		case <-r.ctx.Done():
			return r.ctx.Err()
		default:
		}

		probeSize := defaultProbeSize(r.probeSize)

		cfg := &ffmpeg.DecoderConfig{
			Width:           r.width,
			Height:          r.height,
			FPS:             r.sourceFPS,
			RTSPTransport:   r.rtspTransport,
			ProbeSize:       probeSize,
			AnalyzeDuration: r.analyzeDuration,
			MaxDelay:        r.maxDelay,
			LoopLocalFile:   r.loopLocalFile,
		}

		r.decoder = ffmpeg.NewDecoder(r.source, cfg)

		if err := r.decoder.Start(); err != nil {
			r.log.Warnw("decoder start failed", "attempt", attempt, "error", err)
			_ = r.decoder.Stop()
			r.decoder = nil
			if attempt < maxStartAttempts {
				select {
				case <-time.After(startRetryDelay):
				case <-r.ctx.Done():
					return r.ctx.Err()
				}
			}
			continue
		}

		r.width, r.height = r.decoder.GetDimensions()
		r.log.Infow("decoder started", "resolution", fmt.Sprintf("%dx%d", r.width, r.height))
		return nil
	}

	return fmt.Errorf("decoder failed to start after %d attempts", maxStartAttempts)
}

func (r *VideoReader) startDecoderWithValidation() error {
	if err := r.startDecoder(); err != nil {
		return err
	}

	r.mediaClock.Reset()

	validateCtx, cancel := context.WithTimeout(r.ctx, r.validateTimeout)
	defer cancel()

	type validateResult struct {
		data          []byte
		img           image.Image
		err           error
		frameReceived int64
		decoded       int64
	}
	validCh := make(chan validateResult, 1)
	go func() {
		frameReceived := clock.Now()
		data, img, err := r.decoder.ReadFrame()
		decoded := clock.Now()
		validCh <- validateResult{data: data, img: img, err: err, frameReceived: frameReceived, decoded: decoded}
	}()

	select {
	case res := <-validCh:
		if res.err != nil {
			stderr := ""
			if r.decoder != nil {
				stderr = r.decoder.GetStderr()
			}
			r.log.Warnw("decoder validation failed, first frame read error", "error", res.err, "ffmpegStderr", stderr)
			r.stopDecoder()
			return res.err
		}
		rgbImage, ok := res.img.(*ffmpeg.RGBImage)
		if !ok {
			r.stopDecoder()
			return fmt.Errorf("decoder returned %T, want *ffmpeg.RGBImage", res.img)
		}
		borrowed := res.data
		res.img, res.data = copyDecoderFrame(rgbImage)
		r.decoder.ReturnFrameBuffer(borrowed)
		r.frameID++
		r.firstFrame = NewFrame(res.data, res.img, r.frameID, r.width, r.height)
		r.setFrameCaptureResolution(r.firstFrame)
		r.firstFrame.FrameCaptureTime = time.Now()
		r.firstFrame.StreamPTS = r.mediaClock.NextPTS()
		r.firstFrame.FrameReceivedMonotonicNS = res.frameReceived
		r.firstFrame.DecodeMonotonicNS = res.decoded
		r.log.Infow("decoder validated, first frame readable")
		return nil
	case <-validateCtx.Done():
		r.log.Warnw("decoder validation timed out")
		r.stopDecoder()
		return fmt.Errorf("decoder validation timed out")
	}
}

// copyDecoderFrame detaches FFmpeg's pooled RGB buffer before the frame enters any asynchronous queue.
func copyDecoderFrame(source *ffmpeg.RGBImage) (image.Image, []byte) {
	owned := make([]byte, len(source.Pix))
	copy(owned, source.Pix)
	return &ffmpeg.RGBImage{Pix: owned, Stride: source.Stride, Rect: source.Rect}, owned
}

func (r *VideoReader) setFrameCaptureResolution(frame *Frame) {
	frame.CaptureWidth = r.captureWidth
	frame.CaptureHeight = r.captureHeight
}

func (r *VideoReader) stopDecoder() {
	if r.decoder != nil {
		_ = r.decoder.Stop()
		r.decoder = nil
	}
}

func (r *VideoReader) readFrames() error {
	if r.targetFPS <= 0 {
		r.targetFPS = 20
		r.log.Warnw("targetFPS invalid, using default", "defaultFPS", 20)
	}

	frameInterval := time.Second / time.Duration(r.targetFPS)
	lastSentTime := time.Now()
	frameCount := 0

	if r.firstFrame != nil {
		select {
		case r.frameQueue <- r.firstFrame:
			lastSentTime = time.Now()
			r.emitStatus("running")
			frameCount++
		default:
		}
		r.firstFrame = nil
	}

	for {
		select {
		case <-r.ctx.Done():
			return nil
		default:
		}

		frameReceived := clock.Now()
		data, img, err := r.decoder.ReadFrame()
		if err != nil {
			return err
		}
		decoded := clock.Now()

		if frameCount == 0 {
			r.emitStatus("running")
		}
		frameCount++

		r.frameID++
		now := time.Now()

		shouldDrop := r.shouldDropFrame(data, now, lastSentTime, frameInterval)

		if shouldDrop {
			r.frameSkipCount++
			if r.frameSkipCount%100 == 0 {
				r.log.Debugw("frames dropped", "totalDropped", r.frameSkipCount, "dropRatio", r.dropRatio)
			}
			r.decoder.ReturnFrameBuffer(data)
			continue
		}

		rgbImage, ok := img.(*ffmpeg.RGBImage)
		if !ok {
			r.decoder.ReturnFrameBuffer(data)
			return fmt.Errorf("decoder returned %T, want *ffmpeg.RGBImage", img)
		}
		ownedImage, ownedData := copyDecoderFrame(rgbImage)
		r.decoder.ReturnFrameBuffer(data)
		data = ownedData
		img = ownedImage

		frame := NewFrame(data, img, r.frameID, r.width, r.height)
		r.setFrameCaptureResolution(frame)
		frame.FrameCaptureTime = now
		frame.StreamPTS = r.mediaClock.NextPTS()
		frame.FrameReceivedMonotonicNS = frameReceived
		frame.DecodeMonotonicNS = decoded

		select {
		case r.frameQueue <- frame:
			lastSentTime = now
			if r.frameID%100 == 0 {
				r.log.Debugw("frame sent", "frameID", r.frameID)
			}
		default:
			r.frameSkipCount++
			if r.frameSkipCount%100 == 0 {
				r.log.Warnw("frame queue full, dropping frame", "frameID", r.frameID)
			}
		}
	}
}

func (r *VideoReader) shouldDropFrame(data []byte, now, lastSentTime time.Time, frameInterval time.Duration) bool {
	if r.targetFPS <= 0 || r.sourceFPS <= r.targetFPS {
		return false
	}

	elapsed := now.Sub(lastSentTime)
	if elapsed < frameInterval {
		return true
	}

	if r.adaptiveDrop {
		queueLen := len(r.frameQueue)
		queueCap := cap(r.frameQueue)
		queueUsage := float64(queueLen) / float64(queueCap)

		if queueUsage > r.queueThreshold {
			r.dropRatio = (queueUsage - r.queueThreshold) / (1.0 - r.queueThreshold)
			r.dropRatio = r.dropRatio * 0.5

			if queueUsage > 0.8 {
				r.dropRatio = 0.8
			}
		} else {
			r.dropRatio = r.dropRatio * 0.9
			if r.dropRatio < 0.01 {
				r.dropRatio = 0
			}
		}

		if r.dropRatio > 0 {
			dropThreshold := int(r.dropRatio * 100)
			frameNum := int(r.frameID % 100)
			if frameNum < dropThreshold {
				return true
			}
		}
	}

	// P1-3: 每 5 帧采样一次场景变化检测，降低 CPU 开销 80%
	if r.sceneChangeSampleInterval > 0 && r.frameID%r.sceneChangeSampleInterval == 0 && len(data) > 0 && len(r.lastFrameSample) > 0 {
		sceneChanged := r.detectSceneChange(data)
		if sceneChanged {
			r.updateSceneSample(data)
			return false
		}
	}

	if len(data) > 0 {
		r.updateSceneSample(data)
	}

	return false
}

func (r *VideoReader) detectSceneChange(current []byte) bool {
	if len(current) == 0 || len(r.lastFrameSample) == 0 {
		return false
	}

	sampleSize := len(r.lastFrameSample)
	if sampleSize == 0 {
		return false
	}

	if sampleSize > len(current) {
		sampleSize = len(current)
	}

	if sampleSize == 0 {
		return false
	}

	step := len(current) / sampleSize
	if step <= 0 {
		step = 1
	}

	expectedSampleSize := (len(current) + step - 1) / step
	if expectedSampleSize != len(r.lastFrameSample) {
		return true
	}

	diff := 0
	sampleIdx := 0
	for i := 0; i < len(current) && sampleIdx < len(r.lastFrameSample); i += step {
		d := int(current[i]) - int(r.lastFrameSample[sampleIdx])
		if d < 0 {
			d = -d
		}
		diff += d
		sampleIdx++
	}

	avgDiff := float64(diff) / float64(sampleIdx)
	threshold := 30.0

	return avgDiff > threshold
}

func (r *VideoReader) updateSceneSample(data []byte) {
	const maxSceneSampleSize = 2048

	if len(data) == 0 {
		r.lastFrameSample = r.lastFrameSample[:0]
		return
	}

	sampleSize := len(data)
	if sampleSize > maxSceneSampleSize {
		sampleSize = maxSceneSampleSize
	}

	step := len(data) / sampleSize
	if step <= 0 {
		step = 1
	}

	expectedSize := (len(data) + step - 1) / step
	if cap(r.lastFrameSample) < expectedSize {
		r.lastFrameSample = make([]byte, expectedSize)
	} else {
		r.lastFrameSample = r.lastFrameSample[:expectedSize]
	}

	idx := 0
	for i := 0; i < len(data) && idx < expectedSize; i += step {
		r.lastFrameSample[idx] = data[i]
		idx++
	}

	r.lastFrameSample = r.lastFrameSample[:idx]
}

func (r *VideoReader) dummyLoop() {
	targetFPS := 30
	frameInterval := time.Second / time.Duration(targetFPS)
	ticker := time.NewTicker(frameInterval)
	defer ticker.Stop()

	for {
		select {
		case <-r.ctx.Done():
			r.log.Infow("dummy loop stopped")
			return
		case <-ticker.C:
		}

		r.frameID++

		img := r.generateTestFrame()
		data := make([]byte, r.width*r.height*3)

		frame := NewFrame(data, img, r.frameID, r.width, r.height)

		select {
		case r.frameQueue <- frame:
			if r.frameID%100 == 0 {
				r.log.Debugw("dummy frame sent", "frameID", r.frameID)
			}
		default:
		}
	}
}

func (r *VideoReader) generateTestFrame() image.Image {
	img := image.NewRGBA(image.Rect(0, 0, r.width, r.height))

	for y := 0; y < r.height; y++ {
		for x := 0; x < r.width; x++ {
			px := float64(x) / float64(r.width)
			py := float64(y) / float64(r.height)

			r_ := uint8((px * 255) * (1 - py))
			g_ := uint8((py * 255) * (1 - px))
			b_ := uint8((px + py) * 127.5)

			t := float64(r.frameID%60) / 60.0
			if t < 0.5 {
				r_ = uint8(float64(r_) * (1 - t*2))
			} else {
				g_ = uint8(float64(g_) * (t*2 - 1))
			}

			img.SetRGBA(x, y, color.RGBA{R: r_, G: g_, B: b_, A: 255})
		}
	}

	return img
}

func (r *VideoReader) IsRunning() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.running
}

func (r *VideoReader) GetSource() string {
	return r.source
}

func (r *VideoReader) GetChannelID() string {
	return r.channelID
}

func (r *VideoReader) GetDimensions() (int, int) {
	return r.width, r.height
}

func (r *VideoReader) SetStatusCallback(cb func(status string)) {
	r.onStatus = cb
}

func (r *VideoReader) SetReconnectCallbacks(onReconnect, onRecovered func(), onPermanentError func(err error)) {
	r.onReconnect = onReconnect
	r.onRecovered = onRecovered
	r.onPermanentError = onPermanentError
}

func (r *VideoReader) emitStatus(status string) {
	if r.onStatus != nil {
		r.onStatus(status)
	}
}

func (r *VideoReader) backoffDelay(attempt int) time.Duration {
	if attempt <= 0 {
		attempt = 1
	}

	// 慢速探测：超过阈值后使用固定长间隔
	if r.slowProbeCount > 0 && attempt > r.slowProbeCount {
		r.log.Infow("entering slow probe mode",
			"attempt", attempt,
			"slowProbeCount", r.slowProbeCount,
			"slowProbeInterval", r.slowProbeInterval,
		)
		// 慢速探测也加少量抖动，避免多通道同时重连
		jitter := time.Duration(float64(r.slowProbeInterval) * 0.1 * (2*float64(time.Now().UnixNano()%1000)/1000 - 1))
		delay := r.slowProbeInterval + jitter
		if delay < time.Second {
			delay = time.Second
		}
		return delay
	}

	var delay time.Duration
	if attempt <= 3 {
		delay = time.Duration(attempt) * r.baseRetryDelay / 2
	} else {
		delay = r.baseRetryDelay * time.Duration(1<<uint(attempt-3))
	}
	if delay > r.maxRetryDelay {
		delay = r.maxRetryDelay
	}
	jitter := time.Duration(float64(delay) * 0.2 * (2*float64(time.Now().UnixNano()%1000)/1000 - 1))
	delay += jitter
	if delay < 500*time.Millisecond {
		delay = 500 * time.Millisecond
	}
	return delay
}

type FrameProcessor interface {
	Process(frame *Frame) (*types.InferenceResult, error)
}

type VideoDecoder interface {
	Decode(data []byte) (image.Image, int, int, error)
	Close()
}
