// decoder_test.go
// pkg/ffmpeg 包解码器模块单元测试
//
// 测试范围：
// 1. DecoderConfig 配置与 Decoder 构造（DefaultDecoderConfig / NewDecoder）
// 2. Decoder 纯逻辑访问器（GetDimensions / GetFPS / IsRunning / GetStderr）
// 3. Decoder 生命周期边界（Stop 未启动、ReturnFrameBuffer 空值）
// 4. RGBImage 实现的 image.Image 接口方法（ColorModel / Bounds / At / RawRGB）
// 5. 源地址解析与校验（validateSource / IsLocalFile / ResolveSource）
// 6. CheckFFmpegAvailable 探测函数
// 7. Decoder.Start 的参数校验路径（不依赖 FFmpeg 二进制）
//
// 注意：依赖实际 FFmpeg 二进制的用例使用 t.Skip 在无 FFmpeg 环境下跳过。

package ffmpeg

import (
	"image"
	"image/color"
	"strings"
	"testing"
	"time"
)

// skipIfNoFFmpeg 若环境没有 FFmpeg 二进制则跳过当前测试。
// 用于需要实际启动 ffmpeg 进程的集成型用例。
func skipIfNoFFmpeg(t *testing.T) {
	t.Helper()
	if !CheckFFmpegAvailable() {
		t.Skip("ffmpeg binary not available in PATH, skipping integration test")
	}
}

// -----------------------------------------------------------------------------
// DefaultDecoderConfig / NewDecoder
// -----------------------------------------------------------------------------

func TestDefaultDecoderConfig(t *testing.T) {
	cfg := DefaultDecoderConfig()
	if cfg == nil {
		t.Fatal("DefaultDecoderConfig returned nil")
	}
	if cfg.Width != 640 {
		t.Errorf("Width = %d, want 640", cfg.Width)
	}
	if cfg.Height != 480 {
		t.Errorf("Height = %d, want 480", cfg.Height)
	}
	if cfg.FPS != 30 {
		t.Errorf("FPS = %v, want 30", cfg.FPS)
	}
	if cfg.PixelFormat != "rgb24" {
		t.Errorf("PixelFormat = %q, want %q", cfg.PixelFormat, "rgb24")
	}
	if cfg.RTSPTransport != "tcp" {
		t.Errorf("RTSPTransport = %q, want %q", cfg.RTSPTransport, "tcp")
	}
	if cfg.ProbeSize != 32768 {
		t.Errorf("ProbeSize = %d, want 32768", cfg.ProbeSize)
	}
}

func TestDefaultDecoderConfigReturnsIndependentInstances(t *testing.T) {
	a := DefaultDecoderConfig()
	b := DefaultDecoderConfig()
	a.Width = 100
	if b.Width == 100 {
		t.Fatal("DefaultDecoderConfig should return independent instances")
	}
}

func TestNewDecoderWithNilConfigUsesDefault(t *testing.T) {
	d := NewDecoder("rtsp://example.com/stream", nil)
	if d == nil {
		t.Fatal("NewDecoder returned nil")
	}
	w, h := d.GetDimensions()
	if w != 640 || h != 480 {
		t.Errorf("dimensions = %dx%d, want 640x480", w, h)
	}
	if got := d.GetFPS(); got != 30 {
		t.Errorf("FPS = %v, want 30", got)
	}
}

func TestNewDecoderWithCustomConfig(t *testing.T) {
	cfg := &DecoderConfig{
		Width:           1280,
		Height:          720,
		FPS:             25,
		PixelFormat:     "rgb24",
		RTSPTransport:   "udp",
		ProbeSize:       4096,
		AnalyzeDuration: 1000,
		MaxDelay:        500,
		LoopLocalFile:   true,
		ReadTimeout:     5 * time.Second,
	}
	d := NewDecoder("rtsp://example.com/stream", cfg)
	if d == nil {
		t.Fatal("NewDecoder returned nil")
	}
	if w, h := d.GetDimensions(); w != 1280 || h != 720 {
		t.Errorf("dimensions = %dx%d, want 1280x720", w, h)
	}
	if got := d.GetFPS(); got != 25 {
		t.Errorf("FPS = %v, want 25", got)
	}
}

// TestNewDecoderFrameSizeCalculation 验证 frameSize = width*height*3 的纯数学计算。
// 通过 ReadFrame 路径间接验证 frameSize 的正确性过于复杂（需要真实 ffmpeg），
// 这里通过配置不同分辨率验证构造过程不崩溃。
func TestNewDecoderFrameSizeCalculation(t *testing.T) {
	cases := []struct {
		name   string
		width  int
		height int
	}{
		{"640x480", 640, 480},
		{"1280x720", 1280, 720},
		{"1920x1080", 1920, 1080},
		{"1x1", 1, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &DecoderConfig{Width: tc.width, Height: tc.height, FPS: 30, PixelFormat: "rgb24"}
			d := NewDecoder("rtsp://example.com/stream", cfg)
			if d == nil {
				t.Fatal("NewDecoder returned nil")
			}
			if w, h := d.GetDimensions(); w != tc.width || h != tc.height {
				t.Errorf("dimensions = %dx%d, want %dx%d", w, h, tc.width, tc.height)
			}
		})
	}
}

// TestNewDecoderDefaultReadTimeout 验证 ReadTimeout <= 0 时回退到默认 10 秒。
func TestNewDecoderDefaultReadTimeout(t *testing.T) {
	cases := []struct {
		name        string
		readTimeout time.Duration
		want        time.Duration
	}{
		{"zero", 0, 10 * time.Second},
		{"negative", -1 * time.Second, 10 * time.Second},
		{"custom", 3 * time.Second, 3 * time.Second},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := DefaultDecoderConfig()
			cfg.ReadTimeout = tc.readTimeout
			d := NewDecoder("rtsp://example.com/stream", cfg)
			if d.readTimeout != tc.want {
				t.Errorf("readTimeout = %v, want %v", d.readTimeout, tc.want)
			}
		})
	}
}

// -----------------------------------------------------------------------------
// Decoder 访问器与生命周期（不依赖 FFmpeg）
// -----------------------------------------------------------------------------

func TestDecoderIsRunningInitiallyFalse(t *testing.T) {
	d := NewDecoder("rtsp://example.com/stream", nil)
	if d.IsRunning() {
		t.Error("newly created decoder should not be running")
	}
}

func TestDecoderGetStderrInitiallyEmpty(t *testing.T) {
	d := NewDecoder("rtsp://example.com/stream", nil)
	if got := d.GetStderr(); got != "" {
		t.Errorf("GetStderr = %q, want empty", got)
	}
}

func TestDecoderStopWhenNotRunningIsNoop(t *testing.T) {
	d := NewDecoder("rtsp://example.com/stream", nil)
	if err := d.Stop(); err != nil {
		t.Errorf("Stop on non-running decoder returned error: %v", err)
	}
	if d.IsRunning() {
		t.Error("decoder should not be running after Stop")
	}
}

func TestDecoderReadFrameWhenNotRunning(t *testing.T) {
	d := NewDecoder("rtsp://example.com/stream", nil)
	buf, img, err := d.ReadFrame()
	if err == nil {
		t.Error("ReadFrame on non-running decoder should return error")
	}
	if buf != nil {
		t.Error("buf should be nil on error")
	}
	if img != nil {
		t.Error("img should be nil on error")
	}
}

// TestDecoderReturnFrameBufferSafety 验证 ReturnFrameBuffer 对空输入的安全性。
func TestDecoderReturnFrameBufferSafety(t *testing.T) {
	d := NewDecoder("rtsp://example.com/stream", nil)
	// nil 或空切片不应 panic
	d.ReturnFrameBuffer(nil)
	d.ReturnFrameBuffer([]byte{})
	d.ReturnFrameBuffer(make([]byte, 0))
}

// TestDecoderReturnFrameBufferRoundTrip 验证归还的缓冲可以被 Pool 复用。
func TestDecoderReturnFrameBufferRoundTrip(t *testing.T) {
	d := NewDecoder("rtsp://example.com/stream", nil)
	buf := make([]byte, 100, 1024)
	d.ReturnFrameBuffer(buf)
	// 从 Pool 取出应得到非空切片
	got := frameBufferPool.Get().(*[]byte)
	if got == nil {
		t.Fatal("frameBufferPool returned nil")
	}
	if cap(*got) < 1024 {
		t.Errorf("cap = %d, want >= 1024", cap(*got))
	}
	frameBufferPool.Put(got)
}

// -----------------------------------------------------------------------------
// RGBImage (image.Image 接口实现)
// -----------------------------------------------------------------------------

func TestRGBImageColorModel(t *testing.T) {
	m := &RGBImage{}
	if got := m.ColorModel(); got != color.RGBAModel {
		t.Errorf("ColorModel = %v, want color.RGBAModel", got)
	}
}

func TestRGBImageBounds(t *testing.T) {
	rect := image.Rect(0, 0, 10, 20)
	m := &RGBImage{Rect: rect}
	if got := m.Bounds(); got != rect {
		t.Errorf("Bounds = %v, want %v", got, rect)
	}
}

func TestRGBImageRawRGB(t *testing.T) {
	pix := []byte{1, 2, 3, 4, 5, 6}
	m := &RGBImage{Pix: pix, Stride: 6}
	gotPix, gotStride := m.RawRGB()
	if gotStride != 6 {
		t.Errorf("stride = %d, want 6", gotStride)
	}
	// RawRGB 返回底层切片，应与 Pix 相同
	if &gotPix[0] != &pix[0] {
		t.Error("RawRGB should return underlying slice, not a copy")
	}
}

// TestRGBImageAt 表驱动测试 At 方法，覆盖边界内外、数据不足等场景。
func TestRGBImageAt(t *testing.T) {
	// 2x2 图像，stride=6，完整数据 12 字节
	pix := []byte{
		10, 20, 30, // (0,0)
		40, 50, 60, // (1,0)
		70, 80, 90, // (0,1)
		100, 110, 120, // (1,1)
	}
	rect := image.Rect(0, 0, 2, 2)

	cases := []struct {
		name string
		pix  []byte
		rect image.Rectangle
		x, y int
		want color.RGBA
	}{
		{
			name: "origin",
			pix:  pix,
			rect: rect,
			x:    0, y: 0,
			want: color.RGBA{R: 10, G: 20, B: 30, A: 255},
		},
		{
			name: "top-right",
			pix:  pix,
			rect: rect,
			x:    1, y: 0,
			want: color.RGBA{R: 40, G: 50, B: 60, A: 255},
		},
		{
			name: "bottom-left",
			pix:  pix,
			rect: rect,
			x:    0, y: 1,
			want: color.RGBA{R: 70, G: 80, B: 90, A: 255},
		},
		{
			name: "bottom-right",
			pix:  pix,
			rect: rect,
			x:    1, y: 1,
			want: color.RGBA{R: 100, G: 110, B: 120, A: 255},
		},
		{
			name: "out-of-bounds-negative-x",
			pix:  pix,
			rect: rect,
			x:    -1, y: 0,
			want: color.RGBA{},
		},
		{
			name: "out-of-bounds-negative-y",
			pix:  pix,
			rect: rect,
			x:    0, y: -1,
			want: color.RGBA{},
		},
		{
			name: "out-of-bounds-x-eq-width",
			pix:  pix,
			rect: rect,
			x:    2, y: 0,
			want: color.RGBA{},
		},
		{
			name: "out-of-bounds-y-eq-height",
			pix:  pix,
			rect: rect,
			x:    0, y: 2,
			want: color.RGBA{},
		},
		{
			name: "insufficient-data-empty-pix",
			pix:  []byte{},
			rect: rect,
			x:    0, y: 0,
			want: color.RGBA{},
		},
		{
			name: "insufficient-data-partial-pix",
			pix:  []byte{1, 2}, // 不足 3 字节
			rect: rect,
			x:    0, y: 0,
			want: color.RGBA{},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := &RGBImage{
				Pix:    tc.pix,
				Stride: tc.rect.Dx() * 3,
				Rect:   tc.rect,
			}
			got := m.At(tc.x, tc.y)
			rgba, ok := got.(color.RGBA)
			if !ok {
				t.Fatalf("At returned %T, want color.RGBA", got)
			}
			if rgba != tc.want {
				t.Errorf("At(%d,%d) = %+v, want %+v", tc.x, tc.y, rgba, tc.want)
			}
		})
	}
}

// TestRGBImageAtWithNonZeroOrigin 验证非零起点 Rect 的行为。
//
// 注意：RGBImage.At 的索引计算为 i := y*m.Stride + x*3，
// 未减去 Rect.Min，因此非零起点 Rect 下的 At 会因索引越界返回零值。
// 这是当前实现的已知局限：RGBImage 在生产代码中始终使用 image.Rect(0,0,w,h)
// 构造（见 decoder.go ReadFrame），非零起点场景不在支持范围内。
// 本测试文档化该行为，确保后续修改不会无意中改变它。
func TestRGBImageAtWithNonZeroOrigin(t *testing.T) {
	// Rect 起点 (5,5)，2x2 图像
	rect := image.Rect(5, 5, 7, 7)
	pix := []byte{
		1, 2, 3, // (5,5)
		4, 5, 6, // (6,5)
		7, 8, 9, // (5,6)
		10, 11, 12, // (6,6)
	}
	m := &RGBImage{Pix: pix, Stride: 6, Rect: rect}

	// (5,5) 在 Rect 内，但索引 5*6+5*3=45 超出 len(Pix)=12，返回零值
	got := m.At(5, 5).(color.RGBA)
	if got != (color.RGBA{}) {
		t.Errorf("At(5,5) = %+v, want zero RGBA (non-zero origin not supported)", got)
	}

	// (0,0) 在 Rect 之外，返回零值
	got = m.At(0, 0).(color.RGBA)
	if got != (color.RGBA{}) {
		t.Errorf("At(0,0) = %+v, want zero RGBA", got)
	}
}

// -----------------------------------------------------------------------------
// validateSource / IsLocalFile / ResolveSource
// -----------------------------------------------------------------------------

func TestValidateSource(t *testing.T) {
	cases := []struct {
		name    string
		source  string
		wantErr bool
		errSub  string
	}{
		// 合法 scheme
		{"rtsp", "rtsp://example.com/stream", false, ""},
		{"rtsp-uppercase", "RTSP://example.com/stream", false, ""},
		{"rtmp", "rtmp://example.com/stream", false, ""},
		{"http", "http://example.com/stream", false, ""},
		{"https", "https://example.com/stream", false, ""},
		{"file-unix", "file:///path/to/file", false, ""},
		{"file-windows", "file:///C:/path/to/file", false, ""},
		// 本地路径
		{"unix-absolute", "/home/user/video.mp4", false, ""},
		{"relative", "./video.mp4", false, ""},
		{"relative-dotdot", "../video.mp4", false, ""},
		{"windows-drive-upper", "C:\\Users\\video.mp4", false, ""},
		{"windows-drive-lower", "c:\\Users\\video.mp4", false, ""},
		// 含 "://" 的其他 scheme 也被放行（当前实现行为）
		{"other-scheme-with-separator", "ftp://server/file", false, ""},
		// 非法
		{"empty", "", true, "empty"},
		{"plain-text", "foobar", true, "not allowed"},
		{"plain-text-with-space", "foo bar", true, "not allowed"},
		{"javascript-scheme", "javascript:alert(1)", true, "not allowed"},
		// 命令注入防护
		{"dash-injection", "rtsp://example.com/stream -i evil", true, "invalid characters"},
		{"newline-injection", "rtsp://example.com\n-stream", true, "invalid characters"},
		{"carriage-return-injection", "rtsp://example.com\r-stream", true, "invalid characters"},
		{"windows-path-dash-injection", "C:\\path -i evil", true, "invalid characters"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateSource(tc.source)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("validateSource(%q) expected error, got nil", tc.source)
				}
				if tc.errSub != "" && !strings.Contains(err.Error(), tc.errSub) {
					t.Errorf("validateSource(%q) error = %q, want substring %q", tc.source, err.Error(), tc.errSub)
				}
			} else {
				if err != nil {
					t.Errorf("validateSource(%q) unexpected error: %v", tc.source, err)
				}
			}
		})
	}
}

func TestIsLocalFile(t *testing.T) {
	cases := []struct {
		name   string
		source string
		want   bool
	}{
		{"file-scheme", "file:///path/to/file", true},
		{"file-scheme-uppercase", "FILE:///path/to/file", true},
		{"unix-absolute", "/home/user/video.mp4", true},
		{"relative-dot", "./video.mp4", true},
		{"relative-dotdot", "../video.mp4", true},
		{"windows-drive-upper", "C:\\Users\\video.mp4", true},
		{"windows-drive-lower", "d:/video.mp4", true},
		{"rtsp", "rtsp://example.com/stream", false},
		{"rtmp", "rtmp://example.com/stream", false},
		{"http", "http://example.com/stream", false},
		{"https", "https://example.com/stream", false},
		{"empty", "", false},
		{"plain-text", "foobar", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsLocalFile(tc.source); got != tc.want {
				t.Errorf("IsLocalFile(%q) = %v, want %v", tc.source, got, tc.want)
			}
		})
	}
}

func TestResolveSource(t *testing.T) {
	cases := []struct {
		name   string
		source string
		want   string
	}{
		{"rtsp-unchanged", "rtsp://example.com/stream", "rtsp://example.com/stream"},
		{"rtmp-unchanged", "rtmp://example.com/stream", "rtmp://example.com/stream"},
		{"http-unchanged", "http://example.com/stream", "http://example.com/stream"},
		{"unix-path-unchanged", "/home/user/video.mp4", "/home/user/video.mp4"},
		{"windows-path-unchanged", "C:\\Users\\video.mp4", "C:\\Users\\video.mp4"},
		{"file-unix", "file:///home/user/video.mp4", "/home/user/video.mp4"},
		{"file-unix-nested", "file:///var/lib/video.mp4", "/var/lib/video.mp4"},
		{"file-windows-drive", "file:///C:/Users/video.mp4", "C:/Users/video.mp4"},
		{"file-windows-drive-lower", "file:///d:/video.mp4", "d:/video.mp4"},
		{"file-no-triple-slash", "file://path", "file://path"},
		{"file-uppercase-scheme", "FILE:///home/user/video.mp4", "/home/user/video.mp4"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ResolveSource(tc.source); got != tc.want {
				t.Errorf("ResolveSource(%q) = %q, want %q", tc.source, got, tc.want)
			}
		})
	}
}

// -----------------------------------------------------------------------------
// CheckFFmpegAvailable
// -----------------------------------------------------------------------------

// TestCheckFFmpegAvailableReturnsBool 仅验证函数不 panic 且返回布尔值。
// 不对返回值做断言，因为 CI 环境可能有也可能没有 ffmpeg。
func TestCheckFFmpegAvailableReturnsBool(t *testing.T) {
	// 不应 panic
	got := CheckFFmpegAvailable()
	t.Logf("CheckFFmpegAvailable = %v", got)
	// 仅验证返回值是 bool 类型（Go 已保证），无具体值断言
	_ = got
}

// -----------------------------------------------------------------------------
// Decoder.Start 参数校验路径（不依赖 FFmpeg 二进制）
// -----------------------------------------------------------------------------

// TestDecoderStartInvalidSource 验证 Start 在调用 ffmpeg 前的源校验逻辑。
// 这些用例在 ffmpeg 不存在时也能运行，因为错误发生在 exec.Command 之前。
func TestDecoderStartInvalidSource(t *testing.T) {
	cases := []struct {
		name   string
		source string
		errSub string
	}{
		{"empty", "", "invalid source"},
		{"plain-text", "foobar", "invalid source"},
		{"dash-injection", "rtsp://example.com -i evil", "invalid source"},
		{"newline-injection", "rtsp://example.com\n-stream", "invalid source"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := NewDecoder(tc.source, nil)
			err := d.Start()
			if err == nil {
				t.Fatalf("Start(%q) expected error, got nil", tc.source)
			}
			if !strings.Contains(err.Error(), tc.errSub) {
				t.Errorf("Start(%q) error = %q, want substring %q", tc.source, err.Error(), tc.errSub)
			}
			if d.IsRunning() {
				t.Error("decoder should not be running after failed Start")
			}
		})
	}
}

// TestDecoderStartAlreadyRunning 通过白盒方式设置 running 标志，
// 验证重复启动返回错误。不需要真实 ffmpeg。
func TestDecoderStartAlreadyRunning(t *testing.T) {
	d := NewDecoder("rtsp://example.com/stream", nil)
	d.mu.Lock()
	d.running = true
	d.mu.Unlock()

	err := d.Start()
	if err == nil {
		t.Fatal("Start on already-running decoder should return error")
	}
	if !strings.Contains(err.Error(), "already running") {
		t.Errorf("error = %q, want substring %q", err.Error(), "already running")
	}
}

// TestDecoderStartWithFFmpeg 集成型测试：需要真实 ffmpeg 且需要可访问的视频源。
// 由于没有可靠的视频源，本用例仅验证 Start 对合法参数不会在参数校验阶段失败。
// 在无 ffmpeg 环境下跳过。
func TestDecoderStartWithFFmpeg(t *testing.T) {
	skipIfNoFFmpeg(t)

	// 使用一个不存在的 rtsp 地址，ffmpeg 会启动但随后失败。
	// 这里只验证 Start 本身能执行到 cmd.Start() 阶段。
	d := NewDecoder("rtsp://nonexistent.example.com/stream", nil)
	err := d.Start()
	if err != nil {
		// ffmpeg 启动失败是可接受的（网络不可达），只要不是参数校验错误
		if strings.Contains(err.Error(), "invalid source") {
			t.Errorf("should not fail on source validation: %v", err)
		}
		t.Logf("Start failed (expected for unreachable source): %v", err)
		return
	}
	t.Cleanup(func() { _ = d.Stop() })
	if !d.IsRunning() {
		t.Error("decoder should be running after successful Start")
	}
}

// -----------------------------------------------------------------------------
// rtspTimeoutArgs / probeSTimeoutSupport
// -----------------------------------------------------------------------------

// TestRtspTimeoutArgsReturnsTwoElements 验证返回的参数切片格式。
// 该函数内部会探测 ffmpeg 支持，需要 ffmpeg；无 ffmpeg 时跳过。
func TestRtspTimeoutArgsReturnsTwoElements(t *testing.T) {
	skipIfNoFFmpeg(t)

	args := rtspTimeoutArgs(5000000)
	if len(args) != 2 {
		t.Fatalf("len(args) = %d, want 2", len(args))
	}
	wantVal := "5000000"
	if args[1] != wantVal {
		t.Errorf("args[1] = %q, want %q", args[1], wantVal)
	}
	if args[0] != "-stimeout" && args[0] != "-timeout" {
		t.Errorf("args[0] = %q, want -stimeout or -timeout", args[0])
	}
}
