// encoder.go
// FFmpeg视频编码器模块
//
// 功能说明：
// 本模块封装FFmpeg命令行工具，实现视频编码功能。
// 支持VP8、VP9、H264等多种编码格式，输出IVF或MP4格式。
//
// 核心功能：
// 1. 原始帧编码：将RGB帧数据编码为压缩视频流
// 2. 多编码格式：支持VP8、VP9、H264
// 3. 低延迟配置：针对实时流优化编码参数
// 4. IVF格式输出：支持VP8/VP9的IVF容器格式

package ffmpeg

import (
	"context"
	"fmt"
	"image"
	"image/draw"
	"io"
	"os/exec"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/pkg/logger"
)

// Encoder FFmpeg编码器
// 封装FFmpeg进程，实现原始帧到压缩视频的编码
type Encoder struct {
	cmd           *exec.Cmd          // FFmpeg命令
	stdin         io.WriteCloser     // 标准输入（帧数据）
	stdout        io.ReadCloser      // 标准输出（编码数据）
	stderr        syncBuffer         // 标准错误缓冲（并发安全，exec goroutine 写 / GetStderr·Stop 读）
	width         int                // 输入宽度
	height        int                // 输入高度
	fps           float64            // 输入帧率
	codec         string             // 编码格式
	bitrate       int                // 编码比特率
	running       bool               // 运行状态
	mu            sync.Mutex         // 互斥锁
	ctx           context.Context    // 上下文
	cancel        context.CancelFunc // 取消函数
	frameSize     int                // 单帧大小（字节）
	ivfHeaderRead bool               // IVF头是否已读取
	readTimeout   time.Duration      // 读取编码数据超时
	log           *zap.SugaredLogger // 日志记录器

}

// EncoderConfig 编码器配置
type EncoderConfig struct {
	Width       int     // 输入宽度
	Height      int     // 输入高度
	FPS         float64 // 输入帧率
	Codec       string  // 编码格式（vp8/vp9/h264）
	Bitrate     int     // 比特率
	PixelFormat string  // 像素格式
}

// DefaultEncoderConfig 创建默认编码器配置
func DefaultEncoderConfig() *EncoderConfig {
	return &EncoderConfig{
		Width:       640,     // 默认宽度640
		Height:      480,     // 默认高度480
		FPS:         30,      // 默认帧率30
		Codec:       "vp8",   // 默认VP8编码
		Bitrate:     2000000, // 默认2Mbps
		PixelFormat: "rgb24", // 默认RGB24格式
	}
}

// LowLatencyEncoderConfig 创建低延迟编码器配置
// 针对实时流优化
func LowLatencyEncoderConfig() *EncoderConfig {
	return &EncoderConfig{
		Width:       640,
		Height:      480,
		FPS:         30,
		Codec:       "vp8",
		Bitrate:     2000000,
		PixelFormat: "rgb24",
	}
}

// NewEncoder 创建编码器实例
// 参数:
//   - cfg: 配置对象，nil则使用默认配置
//
// 返回:
//   - *Encoder: 编码器实例
func NewEncoder(cfg *EncoderConfig) *Encoder {
	ctx, cancel := context.WithCancel(context.Background())

	if cfg == nil {
		cfg = DefaultEncoderConfig()
	}

	return &Encoder{
		width:       cfg.Width,
		height:      cfg.Height,
		fps:         cfg.FPS,
		codec:       cfg.Codec,
		bitrate:     cfg.Bitrate,
		ctx:         ctx,
		cancel:      cancel,
		frameSize:   cfg.Width * cfg.Height * 3, // RGB24每像素3字节
		readTimeout: 10 * time.Second,
		log: logger.With(
			zap.String("component", "ffmpeg_encoder"),
		),
	}
}

// Start 启动编码器
// 启动FFmpeg进程，开始接收帧数据进行编码
// 返回:
//   - error: 启动失败时返回错误
func (e *Encoder) Start() error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.running {
		return fmt.Errorf("encoder is already running")
	}

	e.ctx, e.cancel = context.WithCancel(context.Background())

	// 根据编码格式选择FFmpeg参数
	codecArg := "libvpx"
	outputFormat := "ivf"
	codecSpecificArgs := []string{}
	switch e.codec {
	case "vp8":
		codecArg = "libvpx"
		outputFormat = "ivf"
		codecSpecificArgs = []string{
			"-deadline", "realtime",
			"-cpu-used", "8",
			"-quality", "realtime",
			"-lag-in-frames", "0",
			"-error-resilient", "1",
			"-auto-alt-ref", "0",
			"-g", "10",
			"-keyint_min", "10",
			"-threads", "2",
		}
	case "vp9":
		codecArg = "libvpx-vp9"
		outputFormat = "ivf"
		codecSpecificArgs = []string{
			"-deadline", "realtime",
			"-cpu-used", "8",
			"-quality", "realtime",
			"-lag-in-frames", "0",
			"-row-mt", "1",
			"-g", "10",
			"-keyint_min", "10",
			"-threads", "2",
		}
	case "h264":
		codecArg = "libx264"
		outputFormat = "mp4"
		codecSpecificArgs = []string{
			"-preset", "ultrafast",
			"-tune", "zerolatency",
			"-g", "10",
			"-keyint_min", "10",
			"-sc_threshold", "0",
			"-threads", "2",
		}
	}

	// 构建FFmpeg命令参数（低延迟优化）
	args := []string{
		"-f", "rawvideo", // 输入原始视频
		"-pix_fmt", "rgb24", // RGB24像素格式
		"-s", fmt.Sprintf("%dx%d", e.width, e.height), // 输入尺寸
		"-r", fmt.Sprintf("%.0f", e.fps), // 输入帧率
		"-i", "-", // 从标准输入读取
		"-c:v", codecArg, // 视频编码器
		"-b:v", fmt.Sprintf("%d", e.frameBitrate()), // 比特率
	}
	args = append(args, codecSpecificArgs...)
	args = append(args,
		"-maxrate", fmt.Sprintf("%d", e.frameBitrate()),
		"-bufsize", fmt.Sprintf("%d", e.frameBitrate()/2),
		"-f", outputFormat, // 输出格式
		"-", // 输出到标准输出
	)

	e.cmd = exec.CommandContext(e.ctx, "ffmpeg", args...)
	e.cmd.Stderr = &e.stderr

	// 创建标准输入管道
	stdin, err := e.cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("failed to create stdin pipe: %w", err)
	}
	e.stdin = stdin

	// 创建标准输出管道
	stdout, err := e.cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("failed to create stdout pipe: %w", err)
	}
	e.stdout = stdout

	e.log.Infow("starting encoder", "codec", e.codec, "width", e.width, "height", e.height)
	e.log.Debugw("ffmpeg command", "args", args)

	// 启动FFmpeg进程
	if err := e.cmd.Start(); err != nil {
		return fmt.Errorf("failed to start ffmpeg encoder: %w", err)
	}

	e.running = true
	e.ivfHeaderRead = false
	e.log.Infow("encoder started successfully")

	return nil
}

func (e *Encoder) frameBitrate() int {
	if e != nil && e.bitrate > 0 {
		return e.bitrate
	}
	return 2000000
}

// EncodeFrame 将原始RGB帧数据写入编码器管道
// 注意：此方法仅将帧数据写入编码器管道，不返回编码结果。
// 编码后的数据需通过 ReadEncoded() 方法异步读取。
// 参数:
//   - frameData: 原始RGB帧数据（长度必须为 width * height * 3）
//
// 返回:
//   - []byte: 始终为 nil（编码数据通过 ReadEncoded 获取）
//   - error: 写入失败时返回错误
func (e *Encoder) EncodeFrame(frameData []byte) ([]byte, error) {
	e.mu.Lock()
	running := e.running
	e.mu.Unlock()

	if !running {
		return nil, fmt.Errorf("encoder is not running")
	}

	// 验证帧大小
	expectedSize := e.width * e.height * 3
	if len(frameData) != expectedSize {
		return nil, fmt.Errorf("invalid frame size: expected %d, got %d", expectedSize, len(frameData))
	}

	// 写入帧数据
	_, err := e.stdin.Write(frameData)
	if err != nil {
		return nil, fmt.Errorf("failed to write frame: %w", err)
	}

	return nil, nil
}

// EncodeImage 编码图像对象
// 将image.Image转换为RGB数据后编码
// 参数:
//   - img: 图像对象
//
// 返回:
//   - []byte: 编码后的数据
//   - error: 编码失败时返回错误
func (e *Encoder) EncodeImage(img image.Image) ([]byte, error) {
	return e.EncodeFrame(ImageToRGB(img))
}

// ReadEncoded 读取编码后的数据
// 从编码器读取压缩后的视频帧（IVF格式）
// 返回:
//   - []byte: 编码后的帧数据
//   - error: 读取失败时返回错误
func (e *Encoder) ReadEncoded() ([]byte, error) {
	e.mu.Lock()
	running := e.running
	ivfHeaderRead := e.ivfHeaderRead
	e.mu.Unlock()

	if !running {
		return nil, fmt.Errorf("encoder is not running")
	}

	if !ivfHeaderRead {
		type headerResult struct {
			n   int
			err error
		}
		ch := make(chan headerResult, 1)
		ivfHeader := make([]byte, 32)
		go func() {
			defer func() {
				if r := recover(); r != nil {
					logger.Errorw("panic recovered in goroutine", "error", r)
				}
			}()
			n, err := io.ReadFull(e.stdout, ivfHeader)
			ch <- headerResult{n: n, err: err}
		}()

		select {
		case res := <-ch:
			if res.err != nil {
				return nil, fmt.Errorf("failed to read IVF header: %w", res.err)
			}
			if res.n < 32 {
				return nil, fmt.Errorf("invalid IVF header size: %d", res.n)
			}
			e.mu.Lock()
			e.ivfHeaderRead = true
			e.mu.Unlock()
		case <-time.After(e.readTimeout):
			e.forceCleanup("read IVF header timeout, killing ffmpeg process")
			return nil, fmt.Errorf("read IVF header timeout after %v: encoder appears stuck", e.readTimeout)
		case <-e.ctx.Done():
			return nil, fmt.Errorf("encoder context cancelled")
		}
	}

	type frameResult struct {
		data []byte
		err  error
	}
	frameCh := make(chan frameResult, 1)

	go func() {
		defer func() {
			if r := recover(); r != nil {
				logger.Errorw("panic recovered in goroutine", "error", r)
			}
		}()
		header := make([]byte, 12)
		n, err := io.ReadFull(e.stdout, header)
		if err != nil {
			frameCh <- frameResult{err: fmt.Errorf("failed to read frame header: %w", err)}
			return
		}
		if n < 12 {
			frameCh <- frameResult{err: fmt.Errorf("invalid frame header size: %d", n)}
			return
		}

		frameSize := int(header[0]) | (int(header[1]) << 8) | (int(header[2]) << 16) | (int(header[3]) << 24)
		if frameSize <= 0 || frameSize > 10*1024*1024 {
			frameCh <- frameResult{err: fmt.Errorf("invalid frame size: %d", frameSize)}
			return
		}

		frameData := make([]byte, frameSize)
		n, err = io.ReadFull(e.stdout, frameData)
		if err != nil {
			frameCh <- frameResult{err: fmt.Errorf("failed to read frame data: %w", err)}
			return
		}
		if n < frameSize {
			frameCh <- frameResult{err: fmt.Errorf("incomplete frame data: expected %d, got %d", frameSize, n)}
			return
		}

		frameCh <- frameResult{data: frameData}
	}()

	select {
	case res := <-frameCh:
		if res.err != nil {
			return nil, res.err
		}
		return res.data, nil
	case <-time.After(e.readTimeout):
		e.forceCleanup("read encoded frame timeout, killing ffmpeg process")
		return nil, fmt.Errorf("read encoded frame timeout after %v: encoder appears stuck", e.readTimeout)
	case <-e.ctx.Done():
		return nil, fmt.Errorf("encoder context cancelled")
	}
}

// Stop 停止编码器
// 终止FFmpeg进程并清理资源
func (e *Encoder) Stop() error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if !e.running && e.cmd == nil && e.stdout == nil {
		return nil
	}

	e.log.Infow("stopping encoder")

	e.running = false

	if e.cancel != nil {
		e.cancel()
	}

	if e.stdin != nil {
		e.stdin.Close()
		e.stdin = nil
	}

	if e.stdout != nil {
		e.stdout.Close()
		e.stdout = nil
	}

	if e.cmd != nil && e.cmd.Process != nil {
		if err := e.cmd.Process.Kill(); err != nil {
			e.log.Warnw("encoder: failed to kill ffmpeg process", "error", err)
		}
		_ = e.cmd.Wait() // Kill 后 Wait 返回 signal:killed 为预期
	}
	e.cmd = nil

	e.stderr.Reset()
	e.ivfHeaderRead = false

	e.log.Infow("encoder stopped")

	return nil
}

func (e *Encoder) forceCleanup(reason string) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if !e.running {
		return
	}

	e.log.Warnw(reason, "timeout", e.readTimeout)

	e.running = false

	if e.cancel != nil {
		e.cancel()
	}

	if e.stdin != nil {
		e.stdin.Close()
		e.stdin = nil
	}

	if e.stdout != nil {
		e.stdout.Close()
		e.stdout = nil
	}

	if e.cmd != nil && e.cmd.Process != nil {
		if err := e.cmd.Process.Kill(); err != nil {
			e.log.Warnw("encoder: failed to kill ffmpeg process", "error", err)
		}
		_ = e.cmd.Wait() // Kill 后 Wait 返回 signal:killed 为预期
	}
	e.cmd = nil

	e.ivfHeaderRead = false
}

// IsRunning 检查编码器是否运行中
func (e *Encoder) IsRunning() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.running
}

// SetResolution 设置分辨率
// 仅在编码器未运行时有效
func (e *Encoder) SetResolution(width, height int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.running {
		e.width = width
		e.height = height
		e.frameSize = width * height * 3
	}
}

// GetStderr 获取FFmpeg标准错误输出
// 用于调试和错误诊断
func (e *Encoder) GetStderr() string {
	return e.stderr.String()
}

// ImageToRGB 将图像转换为RGB字节数组
// 参数:
//   - img: 图像对象
//
// 返回:
//   - []byte: RGB字节数组
func ImageToRGB(img image.Image) []byte {
	bounds := img.Bounds()
	width := bounds.Dx()
	height := bounds.Dy()

	type rawRGBImage interface {
		RawRGB() ([]byte, int)
	}

	if raw, ok := img.(rawRGBImage); ok {
		src, stride := raw.RawRGB()
		rowSize := width * 3
		totalSize := rowSize * height
		if stride == rowSize {
			if len(src) >= totalSize {
				return src[:totalSize]
			}
		}
		rgbData := make([]byte, totalSize)
		for y := 0; y < height; y++ {
			srcStart := y * stride
			dstStart := y * rowSize
			copy(rgbData[dstStart:dstStart+rowSize], src[srcStart:srcStart+rowSize])
		}
		return rgbData
	}

	if rgba, ok := img.(*image.RGBA); ok {
		rgbData := make([]byte, width*height*3)
		dst := 0
		for y := 0; y < height; y++ {
			row := rgba.Pix[y*rgba.Stride:]
			for x := 0; x < width; x++ {
				src := x * 4
				rgbData[dst] = row[src]
				rgbData[dst+1] = row[src+1]
				rgbData[dst+2] = row[src+2]
				dst += 3
			}
		}
		return rgbData
	}

	if nrgba, ok := img.(*image.NRGBA); ok {
		rgbData := make([]byte, width*height*3)
		dst := 0
		for y := 0; y < height; y++ {
			row := nrgba.Pix[y*nrgba.Stride:]
			for x := 0; x < width; x++ {
				src := x * 4
				rgbData[dst] = row[src]
				rgbData[dst+1] = row[src+1]
				rgbData[dst+2] = row[src+2]
				dst += 3
			}
		}
		return rgbData
	}

	if src, ok := img.(draw.Image); ok {
		rgba := image.NewRGBA(bounds)
		draw.Draw(rgba, bounds, src, bounds.Min, draw.Src)
		return ImageToRGB(rgba)
	}

	rgbData := make([]byte, width*height*3)
	idx := 0
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			c := img.At(x, y)
			r, g, b, _ := c.RGBA()
			rgbData[idx] = byte(r >> 8)
			rgbData[idx+1] = byte(g >> 8)
			rgbData[idx+2] = byte(b >> 8)
			idx += 3
		}
	}

	return rgbData
}
