// decoder.go
// FFmpeg视频解码器模块
//
// 功能说明：
// 本模块封装FFmpeg命令行工具，实现视频流解码功能。
// 支持RTSP、RTMP、本地文件等多种视频源。
//
// 核心功能：
// 1. 视频流解码：将视频流解码为原始RGB帧数据
// 2. 分辨率缩放：支持指定输出分辨率
// 3. 帧率控制：支持指定输出帧率
// 4. 状态管理：管理解码器生命周期

package ffmpeg

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/pkg/logger"
)

// syncBuffer 并发安全字节缓冲（规范 §17）：包内 Decoder/Encoder 共用。
// cmd.Stderr 由 exec 内部 goroutine 并发写，而 GetStderr（诊断读）与 Stop
// （Reset）在不同 goroutine——裸 bytes.Buffer 是典型写读竞争（-race 实测）。
// 方法集仅覆盖本包用到的 Write/String/Reset，赋给 cmd.Stderr 传指针使用。
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *syncBuffer) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf.Reset()
}

// Decoder FFmpeg解码器
// 封装FFmpeg进程，实现视频流到原始帧的解码
type Decoder struct {
	source           string        // 视频源URL或文件路径
	cmd              *exec.Cmd     // FFmpeg命令
	stdout           io.ReadCloser // 标准输出（帧数据）
	stderr           syncBuffer    // 标准错误缓冲（并发安全，exec goroutine 写 / GetStderr 读）
	width            int           // 输出宽度
	height           int           // 输出高度
	fps              float64       // 输出帧率
	rtspTransport    string
	probeSize        int
	analyzeDuration  int
	maxDelay         int
	loopLocalFile    bool               // 本地文件循环播放
	running          bool               // 运行状态
	mu               sync.Mutex         // 互斥锁
	ctx              context.Context    // 上下文
	cancel           context.CancelFunc // 取消函数
	frameSize        int                // 单帧大小（字节）
	readTimeout      time.Duration      // 读帧超时
	log              *zap.SugaredLogger // 日志记录器
	startedAt        time.Time
	firstFrameLogged bool
}

// DecoderConfig 解码器配置
type DecoderConfig struct {
	Width           int           // 输出宽度
	Height          int           // 输出高度
	FPS             float64       // 输出帧率
	PixelFormat     string        // 像素格式
	RTSPTransport   string        // RTSP 传输协议（tcp/udp）
	ProbeSize       int           // FFmpeg 探测字节数
	AnalyzeDuration int           // FFmpeg 探测时长（微秒）
	MaxDelay        int           // RTSP 最大延迟（微秒）
	LoopLocalFile   bool          // 本地文件是否循环播放
	ReadTimeout     time.Duration // 读帧超时（0表示使用默认值10秒）
}

// DefaultDecoderConfig 创建默认解码器配置
func DefaultDecoderConfig() *DecoderConfig {
	return &DecoderConfig{
		Width:           640,     // 默认宽度640
		Height:          480,     // 默认高度480
		FPS:             30,      // 默认帧率30
		PixelFormat:     "rgb24", // 默认RGB24格式
		RTSPTransport:   "tcp",
		ProbeSize:       32768,
		AnalyzeDuration: 0,
		MaxDelay:        0,
	}
}

// NewDecoder 创建解码器实例
// 参数:
//   - source: 视频源（RTSP/RTMP URL或本地文件路径）
//   - cfg: 配置对象，nil则使用默认配置
//
// 返回:
//   - *Decoder: 解码器实例
func NewDecoder(source string, cfg *DecoderConfig) *Decoder {
	ctx, cancel := context.WithCancel(context.Background())

	if cfg == nil {
		cfg = DefaultDecoderConfig()
	}

	readTimeout := cfg.ReadTimeout
	if readTimeout <= 0 {
		readTimeout = 10 * time.Second
	}

	return &Decoder{
		source:          source,
		width:           cfg.Width,
		height:          cfg.Height,
		fps:             cfg.FPS,
		rtspTransport:   cfg.RTSPTransport,
		probeSize:       cfg.ProbeSize,
		analyzeDuration: cfg.AnalyzeDuration,
		maxDelay:        cfg.MaxDelay,
		loopLocalFile:   cfg.LoopLocalFile,
		ctx:             ctx,
		cancel:          cancel,
		frameSize:       cfg.Width * cfg.Height * 3, // RGB24每像素3字节
		readTimeout:     readTimeout,
		log: logger.With(
			zap.String("component", "ffmpeg_decoder"),
			zap.String("source", source),
		),
	}
}

// Start 启动解码器
// 启动FFmpeg进程，开始解码视频流
// 返回:
//   - error: 启动失败时返回错误
func (d *Decoder) Start() error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.running {
		return fmt.Errorf("decoder is already running")
	}

	if err := validateSource(d.source); err != nil {
		return fmt.Errorf("invalid source: %w", err)
	}

	resolvedSource := ResolveSource(d.source)

	args := make([]string, 0, 22)
	// 低延迟流化参数仅适用于实时流（RTSP/RTMP）；本地文件源禁用。
	// 实测（Windows + Go StdoutPipe，2026-09-21）：`-fflags nobuffer` 与
	// `stream_loop -1` 组合下 ffmpeg 经 Go 管道输出首帧延迟约 9.6s（bash 直管道
	// 无此现象，属 Windows 命名管道缓冲语义差异），超过 5s 首帧验证超时，
	// 导致本地文件通道永久 reconnecting。本地文件零网络抖动，无需低延迟参数。
	isRealtimeStream := !IsLocalFile(d.source)
	if d.loopLocalFile && IsLocalFile(d.source) {
		args = append(args, "-stream_loop", "-1")
		args = append(args, "-re")
	}
	if isRealtimeStream {
		args = append(args,
			"-fflags", "nobuffer",
			"-flags", "low_delay",
		)
	}
	args = append(args,
		"-analyzeduration", fmt.Sprintf("%d", d.analyzeDuration),
		"-probesize", fmt.Sprintf("%d", d.probeSize),
	)
	if strings.HasPrefix(strings.ToLower(d.source), "rtsp://") {
		transport := "tcp"
		if d.rtspTransport != "" {
			transport = d.rtspTransport
		}
		args = append(args, "-rtsp_transport", transport)
		args = append(args, rtspTimeoutArgs(5000000)...)
		args = append(args, "-max_delay", fmt.Sprintf("%d", d.maxDelay))
	}
	args = append(args,
		"-i", resolvedSource,
		"-vf", fmt.Sprintf("scale=%d:%d", d.width, d.height),
		"-f", "rawvideo",
		"-pix_fmt", "rgb24",
		"-r", fmt.Sprintf("%.0f", d.fps),
		"-",
	)

	d.cmd = exec.CommandContext(d.ctx, "ffmpeg", args...)
	d.cmd.Stderr = &d.stderr

	// 创建标准输出管道
	stdout, err := d.cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("failed to create stdout pipe: %w", err)
	}
	d.stdout = stdout

	d.log.Infow("starting decoder",
		"rtspTransport", d.rtspTransport,
		"probeSize", d.probeSize,
		"analyzeDuration", d.analyzeDuration,
		"maxDelay", d.maxDelay,
		"fps", d.fps,
		"resolution", fmt.Sprintf("%dx%d", d.width, d.height),
	)
	d.log.Debugw("ffmpeg command", "args", args)

	// 启动FFmpeg进程
	if err := d.cmd.Start(); err != nil {
		return fmt.Errorf("failed to start ffmpeg: %w", err)
	}

	d.startedAt = time.Now()
	d.firstFrameLogged = false
	d.running = true
	d.log.Infow("decoder started successfully")

	return nil
}

// ReadFrame 读取一帧
// 从FFmpeg标准输出读取原始帧数据
// 返回:
//   - []byte: 原始帧数据
//   - image.Image: 图像对象
//   - error: 读取失败时返回错误
//
// M17: 使用 sync.Pool 复用帧缓冲 []byte，避免 30fps 热路径每帧 900KB 堆分配。
// 注意：调用方应在使用完毕后调用 ReturnFrameBuffer 归还缓冲，否则 Pool 无收益。
func (d *Decoder) ReadFrame() ([]byte, image.Image, error) {
	d.mu.Lock()
	running := d.running
	d.mu.Unlock()

	if !running {
		return nil, nil, fmt.Errorf("decoder is not running")
	}

	type readResult struct {
		n   int
		err error
	}

	// M17: 从 Pool 复用 buf，避免每帧 make([]byte, ~900KB)
	bufPtr := frameBufferPool.Get().(*[]byte)
	buf := *bufPtr
	if cap(buf) < d.frameSize {
		buf = make([]byte, d.frameSize)
	} else {
		buf = buf[:d.frameSize]
	}
	*bufPtr = buf

	ch := make(chan readResult, 1)

	go func() {
		defer func() {
			if r := recover(); r != nil {
				d.log.Errorw("panic recovered in goroutine", "error", r)
			}
		}()
		n, err := io.ReadFull(d.stdout, buf)
		ch <- readResult{n: n, err: err}
	}()

	select {
	case res := <-ch:
		if res.err != nil {
			// M17: 失败时归还缓冲
			frameBufferPool.Put(bufPtr)
			return nil, nil, fmt.Errorf("failed to read frame: %w", res.err)
		}
		if res.n != d.frameSize {
			frameBufferPool.Put(bufPtr)
			return nil, nil, fmt.Errorf("incomplete frame: expected %d, got %d", d.frameSize, res.n)
		}
	case <-time.After(d.readTimeout):
		d.forceCleanup("read frame timeout, killing ffmpeg process")
		frameBufferPool.Put(bufPtr)
		return nil, nil, fmt.Errorf("read frame timeout after %v: decoder appears stuck, rtsp stream may be interrupted", d.readTimeout)
	case <-d.ctx.Done():
		frameBufferPool.Put(bufPtr)
		return nil, nil, fmt.Errorf("decoder context cancelled")
	}

	img := &RGBImage{
		Pix:    buf,
		Stride: d.width * 3,
		Rect:   image.Rect(0, 0, d.width, d.height),
	}

	if !d.firstFrameLogged {
		d.firstFrameLogged = true
		d.log.Infow("first frame received", "elapsed", time.Since(d.startedAt).String())
	}

	// M17: 注意 buf 由 Pool 管理，调用方若需保留 buf 应 copy 后调用 ReturnFrameBuffer。
	// 当前实现下 img.Pix 与 buf 共享底层数组，img 不应跨帧长期保留。
	return buf, img, nil
}

// ReturnFrameBuffer 归还由 ReadFrame 借出的帧缓冲。
// M17: 调用方在使用完毕后应调用本方法归还缓冲，否则 Pool 无收益。
// 传入 nil 时无操作，便于 defer 安全使用。
func (d *Decoder) ReturnFrameBuffer(buf []byte) {
	if cap(buf) == 0 {
		return
	}
	b := buf[:cap(buf)]
	frameBufferPool.Put(&b)
}

// frameBufferPool M17: 帧缓冲对象池，复用 []byte 避免每帧 900KB 堆分配
var frameBufferPool = sync.Pool{
	New: func() any {
		b := make([]byte, 0, 1024*1024) // 初始容量 1MB，后续按需扩展
		return &b
	},
}

// Stop 停止解码器
// 终止FFmpeg进程并清理资源
func (d *Decoder) Stop() error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if !d.running && d.cmd == nil && d.stdout == nil {
		return nil
	}

	d.log.Infow("stopping decoder")

	d.cancel()

	if d.cmd != nil && d.cmd.Process != nil {
		if err := d.cmd.Process.Kill(); err != nil {
			d.log.Warnw("decoder: failed to kill ffmpeg process", "error", err)
		}
		_ = d.cmd.Wait() // Kill 后 Wait 返回 signal:killed 为预期
	}
	d.cmd = nil

	if d.stdout != nil {
		d.stdout.Close()
		d.stdout = nil
	}

	d.running = false
	d.log.Infow("decoder stopped")

	return nil
}

func (d *Decoder) forceCleanup(reason string) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if !d.running {
		return
	}

	d.log.Warnw(reason, "timeout", d.readTimeout)

	d.cancel()

	if d.cmd != nil && d.cmd.Process != nil {
		if err := d.cmd.Process.Kill(); err != nil {
			d.log.Warnw("decoder: failed to kill ffmpeg process", "error", err)
		}
		_ = d.cmd.Wait() // Kill 后 Wait 返回 signal:killed 为预期
	}
	d.cmd = nil

	if d.stdout != nil {
		d.stdout.Close()
		d.stdout = nil
	}

	d.running = false
}

// IsRunning 检查解码器是否运行中
func (d *Decoder) IsRunning() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.running
}

// GetDimensions 获取输出尺寸
// 返回:
//   - int: 宽度
//   - int: 高度
func (d *Decoder) GetDimensions() (int, int) {
	return d.width, d.height
}

// GetFPS 获取输出帧率
func (d *Decoder) GetFPS() float64 {
	return d.fps
}

// GetStderr 获取FFmpeg标准错误输出
// 用于调试和错误诊断
func (d *Decoder) GetStderr() string {
	return d.stderr.String()
}

// RGBImage RGB图像结构
// 实现image.Image接口，用于包装原始RGB数据
type RGBImage struct {
	Pix    []byte          // 像素数据
	Stride int             // 每行字节数
	Rect   image.Rectangle // 图像边界
}

// ColorModel 返回颜色模型
func (m *RGBImage) ColorModel() color.Model {
	return color.RGBAModel
}

// Bounds 返回图像边界
func (m *RGBImage) Bounds() image.Rectangle {
	return m.Rect
}

// At 返回指定位置的像素颜色
func (m *RGBImage) At(x, y int) color.Color {
	if !(image.Point{X: x, Y: y}.In(m.Rect)) {
		return color.RGBA{}
	}
	i := y*m.Stride + x*3
	if i+2 >= len(m.Pix) {
		return color.RGBA{}
	}
	return color.RGBA{R: m.Pix[i], G: m.Pix[i+1], B: m.Pix[i+2], A: 255}
}

// RawRGB 暴露底层 RGB24 像素缓冲，供预处理快路径直接读取。
func (m *RGBImage) RawRGB() ([]byte, int) {
	return m.Pix, m.Stride
}

// m15: 原此处误置的 CheckFFmpegAvailable 注释已移动到对应函数上方。
var allowedSchemes = []string{"rtsp://", "rtmp://", "http://", "https://", "file://"}

func validateSource(source string) error {
	if source == "" {
		return fmt.Errorf("source URL is empty")
	}

	lower := strings.ToLower(source)
	isAllowed := false
	for _, scheme := range allowedSchemes {
		if strings.HasPrefix(lower, scheme) {
			isAllowed = true
			break
		}
	}

	if !isAllowed {
		if !strings.Contains(lower, "://") && !strings.HasPrefix(lower, "/") && !strings.HasPrefix(lower, ".") {
			if len(source) >= 2 && source[1] == ':' && (source[0] >= 'A' && source[0] <= 'Z' || source[0] >= 'a' && source[0] <= 'z') {
				isAllowed = true
			} else {
				return fmt.Errorf("source URL scheme not allowed: %s", source)
			}
		} else {
			isAllowed = true
		}
	}

	if isAllowed {
		if strings.Contains(source, " -") || strings.Contains(source, "\n") || strings.Contains(source, "\r") {
			return fmt.Errorf("source URL contains invalid characters")
		}
	}

	return nil
}

func IsLocalFile(source string) bool {
	if strings.HasPrefix(strings.ToLower(source), "file://") {
		return true
	}
	if strings.HasPrefix(source, "/") || strings.HasPrefix(source, ".") {
		return true
	}
	if len(source) >= 2 && source[1] == ':' && (source[0] >= 'A' && source[0] <= 'Z' || source[0] >= 'a' && source[0] <= 'z') {
		return true
	}
	return false
}

func ResolveSource(source string) string {
	lower := strings.ToLower(source)
	if !strings.HasPrefix(lower, "file://") {
		return source
	}

	if strings.HasPrefix(lower, "file:///") {
		path := source[8:]
		if len(path) >= 2 && path[1] == ':' {
			return path
		}
		return "/" + path
	}

	return source
}

// CheckFFmpegAvailable 检查FFmpeg是否可用
// m15: 注释从原误置位置（allowedSchemes 上方）移动到此函数上方。
// 返回:
//   - bool: true表示FFmpeg可用
func CheckFFmpegAvailable() bool {
	cmd := exec.Command("ffmpeg", "-version")
	if err := cmd.Run(); err != nil {
		logger.L().Warnw("ffmpeg is not available", "error", err)
		return false
	}
	return true
}

var (
	stimeoutSupported bool
	stimeoutProbed    bool
	stimeoutProbeMu   sync.Mutex
)

func probeSTimeoutSupport() bool {
	stimeoutProbeMu.Lock()
	defer stimeoutProbeMu.Unlock()

	if stimeoutProbed {
		return stimeoutSupported
	}
	stimeoutProbed = true

	cmd := exec.Command("ffmpeg", "-h", "demuxer=rtsp")
	output, err := cmd.CombinedOutput()
	if err != nil {
		stimeoutSupported = false
		return false
	}

	stimeoutSupported = strings.Contains(string(output), "-stimeout")
	return stimeoutSupported
}

func rtspTimeoutArgs(timeoutMicroseconds int) []string {
	if probeSTimeoutSupport() {
		return []string{"-stimeout", fmt.Sprintf("%d", timeoutMicroseconds)}
	}
	return []string{"-timeout", fmt.Sprintf("%d", timeoutMicroseconds)}
}
