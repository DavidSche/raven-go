// encoder_test.go
// pkg/ffmpeg 包编码器模块单元测试
//
// 测试范围：
// 1. EncoderConfig 配置与 Encoder 构造（DefaultEncoderConfig / LowLatencyEncoderConfig / NewEncoder）
// 2. Encoder 纯逻辑访问器与生命周期（IsRunning / GetStderr / Stop / SetResolution）
// 3. Encoder.EncodeFrame / EncodeImage 在非运行态与非法参数下的错误路径
// 4. frameBitrate 内部纯数学函数
// 5. ImageToRGB 对多种图像类型的转换（RGBImage 快路径、RGBA、NRGBA、draw.Image、回退路径）
// 6. Encoder.Start 集成型测试（无 ffmpeg 跳过）
//
// 注意：依赖实际 FFmpeg 二进制的用例使用 t.Skip 在无 FFmpeg 环境下跳过。

package ffmpeg

import (
	"image"
	"image/color"
	"strings"
	"testing"
)

// -----------------------------------------------------------------------------
// DefaultEncoderConfig / LowLatencyEncoderConfig / NewEncoder
// -----------------------------------------------------------------------------

func TestDefaultEncoderConfig(t *testing.T) {
	cfg := DefaultEncoderConfig()
	if cfg == nil {
		t.Fatal("DefaultEncoderConfig returned nil")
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
	if cfg.Codec != "vp8" {
		t.Errorf("Codec = %q, want %q", cfg.Codec, "vp8")
	}
	if cfg.Bitrate != 2000000 {
		t.Errorf("Bitrate = %d, want 2000000", cfg.Bitrate)
	}
	if cfg.PixelFormat != "rgb24" {
		t.Errorf("PixelFormat = %q, want %q", cfg.PixelFormat, "rgb24")
	}
}

func TestLowLatencyEncoderConfig(t *testing.T) {
	cfg := LowLatencyEncoderConfig()
	if cfg == nil {
		t.Fatal("LowLatencyEncoderConfig returned nil")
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
	if cfg.Codec != "vp8" {
		t.Errorf("Codec = %q, want %q", cfg.Codec, "vp8")
	}
	if cfg.Bitrate != 2000000 {
		t.Errorf("Bitrate = %d, want 2000000", cfg.Bitrate)
	}
}

func TestDefaultEncoderConfigIndependentInstances(t *testing.T) {
	a := DefaultEncoderConfig()
	b := DefaultEncoderConfig()
	a.Width = 100
	if b.Width == 100 {
		t.Error("DefaultEncoderConfig should return independent instances")
	}
}

func TestNewEncoderWithNilConfigUsesDefault(t *testing.T) {
	e := NewEncoder(nil)
	if e == nil {
		t.Fatal("NewEncoder returned nil")
	}
	if e.IsRunning() {
		t.Fatal("encoder must not be running before Start()")
	}
}

func TestNewEncoderWithCustomConfig(t *testing.T) {
	cfg := &EncoderConfig{
		Width:       1280,
		Height:      720,
		FPS:         24,
		Codec:       "h264",
		Bitrate:     1000000,
		PixelFormat: "rgb24",
	}
	e := NewEncoder(cfg)
	if e == nil {
		t.Fatal("NewEncoder returned nil")
	}
	if e.width != 1280 {
		t.Errorf("width = %d, want 1280", e.width)
	}
	if e.height != 720 {
		t.Errorf("height = %d, want 720", e.height)
	}
	if e.fps != 24 {
		t.Errorf("fps = %v, want 24", e.fps)
	}
	if e.codec != "h264" {
		t.Errorf("codec = %q, want h264", e.codec)
	}
	if e.bitrate != 1000000 {
		t.Errorf("bitrate = %d, want 1000000", e.bitrate)
	}
	// frameSize = width * height * 3
	if e.frameSize != 1280*720*3 {
		t.Errorf("frameSize = %d, want %d", e.frameSize, 1280*720*3)
	}
}

// TestNewEncoderFrameSizeCalculation 验证 frameSize = width*height*3。
func TestNewEncoderFrameSizeCalculation(t *testing.T) {
	cases := []struct {
		name        string
		width       int
		height      int
		wantFrameSz int
	}{
		{"640x480", 640, 480, 640 * 480 * 3},
		{"1280x720", 1280, 720, 1280 * 720 * 3},
		{"1920x1080", 1920, 1080, 1920 * 1080 * 3},
		{"1x1", 1, 1, 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &EncoderConfig{Width: tc.width, Height: tc.height, FPS: 30, Codec: "vp8", Bitrate: 1000}
			e := NewEncoder(cfg)
			if e.frameSize != tc.wantFrameSz {
				t.Errorf("frameSize = %d, want %d", e.frameSize, tc.wantFrameSz)
			}
		})
	}
}

// -----------------------------------------------------------------------------
// Encoder 访问器与生命周期（不依赖 FFmpeg）
// -----------------------------------------------------------------------------

func TestEncoderIsRunningInitiallyFalse(t *testing.T) {
	e := NewEncoder(nil)
	if e.IsRunning() {
		t.Error("newly created encoder should not be running")
	}
}

func TestEncoderGetStderrInitiallyEmpty(t *testing.T) {
	e := NewEncoder(nil)
	if got := e.GetStderr(); got != "" {
		t.Errorf("GetStderr = %q, want empty", got)
	}
}

func TestEncoderStopWhenNotRunningIsNoop(t *testing.T) {
	e := NewEncoder(nil)
	if err := e.Stop(); err != nil {
		t.Errorf("Stop on non-running encoder returned error: %v", err)
	}
	if e.IsRunning() {
		t.Error("encoder should not be running after Stop")
	}
}

// TestEncoderSetResolutionWhenNotRunning 验证未运行时设置分辨率生效。
func TestEncoderSetResolutionWhenNotRunning(t *testing.T) {
	e := NewEncoder(nil)
	e.SetResolution(1920, 1080)
	if e.width != 1920 || e.height != 1080 {
		t.Errorf("dimensions = %dx%d, want 1920x1080", e.width, e.height)
	}
	if e.frameSize != 1920*1080*3 {
		t.Errorf("frameSize = %d, want %d", e.frameSize, 1920*1080*3)
	}
}

// TestEncoderSetResolutionWhenRunning 验证运行时设置分辨率被忽略。
// 通过白盒方式设置 running 标志。
func TestEncoderSetResolutionWhenRunning(t *testing.T) {
	e := NewEncoder(nil)
	originalW, originalH := e.width, e.height

	e.mu.Lock()
	e.running = true
	e.mu.Unlock()

	e.SetResolution(1920, 1080)

	if e.width != originalW || e.height != originalH {
		t.Errorf("dimensions changed while running = %dx%d, want %dx%d",
			e.width, e.height, originalW, originalH)
	}
}

// -----------------------------------------------------------------------------
// EncodeFrame / EncodeImage 错误路径（不依赖 FFmpeg）
// -----------------------------------------------------------------------------

func TestEncoderEncodeFrameWhenNotRunning(t *testing.T) {
	e := NewEncoder(nil)
	data := make([]byte, 640*480*3)
	got, err := e.EncodeFrame(data)
	if err == nil {
		t.Error("EncodeFrame on non-running encoder should return error")
	}
	if !strings.Contains(err.Error(), "not running") {
		t.Errorf("error = %q, want substring %q", err.Error(), "not running")
	}
	if got != nil {
		t.Error("returned data should be nil on error")
	}
}

// TestEncoderEncodeFrameWrongSize 验证运行中但帧大小不匹配时的错误。
// 通过白盒方式设置 running 标志，避免依赖真实 ffmpeg。
func TestEncoderEncodeFrameWrongSize(t *testing.T) {
	e := NewEncoder(nil)
	expectedSize := e.width * e.height * 3

	e.mu.Lock()
	e.running = true
	e.mu.Unlock()

	cases := []struct {
		name string
		data []byte
	}{
		{"too-small", make([]byte, expectedSize-1)},
		{"too-large", make([]byte, expectedSize+1)},
		{"empty", []byte{}},
		{"nil", nil},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := e.EncodeFrame(tc.data)
			if err == nil {
				t.Fatal("EncodeFrame with wrong size should return error")
			}
			if !strings.Contains(err.Error(), "invalid frame size") {
				t.Errorf("error = %q, want substring %q", err.Error(), "invalid frame size")
			}
		})
	}
}

func TestEncoderEncodeImageWhenNotRunning(t *testing.T) {
	e := NewEncoder(nil)
	img := image.NewRGBA(image.Rect(0, 0, 10, 10))
	got, err := e.EncodeImage(img)
	if err == nil {
		t.Error("EncodeImage on non-running encoder should return error")
	}
	if !strings.Contains(err.Error(), "not running") {
		t.Errorf("error = %q, want substring %q", err.Error(), "not running")
	}
	if got != nil {
		t.Error("returned data should be nil on error")
	}
}

func TestEncoderReadEncodedWhenNotRunning(t *testing.T) {
	e := NewEncoder(nil)
	got, err := e.ReadEncoded()
	if err == nil {
		t.Error("ReadEncoded on non-running encoder should return error")
	}
	if !strings.Contains(err.Error(), "not running") {
		t.Errorf("error = %q, want substring %q", err.Error(), "not running")
	}
	if got != nil {
		t.Error("returned data should be nil on error")
	}
}

// -----------------------------------------------------------------------------
// frameBitrate 纯数学函数
// -----------------------------------------------------------------------------

func TestEncoderFrameBitrate(t *testing.T) {
	cases := []struct {
		name    string
		bitrate int
		want    int
	}{
		{"positive", 1500000, 1500000},
		{"large", 8000000, 8000000},
		{"zero", 0, 2000000},
		{"negative", -1000, 2000000},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := &Encoder{bitrate: tc.bitrate}
			if got := e.frameBitrate(); got != tc.want {
				t.Errorf("frameBitrate() = %d, want %d", got, tc.want)
			}
		})
	}
}

// TestEncoderFrameBitrateNilReceiver 验证 nil 接收者返回默认值。
func TestEncoderFrameBitrateNilReceiver(t *testing.T) {
	var e *Encoder
	if got := e.frameBitrate(); got != 2000000 {
		t.Errorf("frameBitrate() on nil receiver = %d, want 2000000", got)
	}
}

// -----------------------------------------------------------------------------
// ImageToRGB
// -----------------------------------------------------------------------------

// TestImageToRGBWithRGBImageFastPath 验证 RGBImage 快路径：stride 匹配时返回原切片。
func TestImageToRGBWithRGBImageFastPath(t *testing.T) {
	width, height := 2, 2
	stride := width * 3
	pix := []byte{
		1, 2, 3, 4, 5, 6,
		7, 8, 9, 10, 11, 12,
	}
	img := &RGBImage{
		Pix:    pix,
		Stride: stride,
		Rect:   image.Rect(0, 0, width, height),
	}

	got := ImageToRGB(img)
	wantLen := width * height * 3
	if len(got) != wantLen {
		t.Fatalf("len = %d, want %d", len(got), wantLen)
	}
	// 快路径应返回原切片的子切片，底层数组相同
	if &got[0] != &pix[0] {
		t.Error("fast path should return slice sharing underlying array with Pix")
	}
	for i, v := range pix {
		if got[i] != v {
			t.Errorf("byte[%d] = %d, want %d", i, got[i], v)
		}
	}
}

// TestImageToRGBWithRGBImageStrideMismatch 验证 stride 不匹配时按行复制。
func TestImageToRGBWithRGBImageStrideMismatch(t *testing.T) {
	width, height := 2, 2
	rowSize := width * 3
	// stride 比 rowSize 大，模拟填充字节
	stride := rowSize + 2
	pix := []byte{
		1, 2, 3, 4, 5, 6, 0, 0, // 第一行 + 2 字节填充
		7, 8, 9, 10, 11, 12, 0, 0, // 第二行 + 2 字节填充
	}
	img := &RGBImage{
		Pix:    pix,
		Stride: stride,
		Rect:   image.Rect(0, 0, width, height),
	}

	got := ImageToRGB(img)
	wantLen := width * height * 3
	if len(got) != wantLen {
		t.Fatalf("len = %d, want %d", len(got), wantLen)
	}
	want := []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
	for i, v := range want {
		if got[i] != v {
			t.Errorf("byte[%d] = %d, want %d", i, got[i], v)
		}
	}
}

// TestImageToRGBWithRGBA 验证 *image.RGBA 转换路径。
func TestImageToRGBWithRGBA(t *testing.T) {
	width, height := 2, 2
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	// RGBA 像素：(R,G,B,A)
	img.SetRGBA(0, 0, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	img.SetRGBA(1, 0, color.RGBA{R: 40, G: 50, B: 60, A: 255})
	img.SetRGBA(0, 1, color.RGBA{R: 70, G: 80, B: 90, A: 255})
	img.SetRGBA(1, 1, color.RGBA{R: 100, G: 110, B: 120, A: 255})

	got := ImageToRGB(img)
	wantLen := width * height * 3
	if len(got) != wantLen {
		t.Fatalf("len = %d, want %d", len(got), wantLen)
	}
	want := []byte{
		10, 20, 30, 40, 50, 60,
		70, 80, 90, 100, 110, 120,
	}
	for i, v := range want {
		if got[i] != v {
			t.Errorf("byte[%d] = %d, want %d", i, got[i], v)
		}
	}
}

// TestImageToRGBWithNRGBA 验证 *image.NRGBA 转换路径。
func TestImageToRGBWithNRGBA(t *testing.T) {
	width, height := 2, 1
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	img.SetNRGBA(0, 0, color.NRGBA{R: 10, G: 20, B: 30, A: 255})
	img.SetNRGBA(1, 0, color.NRGBA{R: 40, G: 50, B: 60, A: 128})

	got := ImageToRGB(img)
	wantLen := width * height * 3
	if len(got) != wantLen {
		t.Fatalf("len = %d, want %d", len(got), wantLen)
	}
	// NRGBA 直接取 R/G/B 字节，不做 alpha 预乘
	want := []byte{10, 20, 30, 40, 50, 60}
	for i, v := range want {
		if got[i] != v {
			t.Errorf("byte[%d] = %d, want %d", i, got[i], v)
		}
	}
}

// TestImageToRGBWithUniform 验证通用回退路径（使用 At 方法）。
// image.Uniform 不实现 RawRGB / *RGBA / *NRGBA / draw.Image，触发最终回退。
func TestImageToRGBWithUniform(t *testing.T) {
	width, height := 2, 2
	c := color.RGBA{R: 100, G: 150, B: 200, A: 255}
	img := image.NewUniform(c)
	// image.NewUniform 实际上 Bounds 返回无限大矩形，这里用一个包装器限制尺寸
	bounded := &boundedImage{
		Image:  img,
		bounds: image.Rect(0, 0, width, height),
	}

	got := ImageToRGB(bounded)
	wantLen := width * height * 3
	if len(got) != wantLen {
		t.Fatalf("len = %d, want %d", len(got), wantLen)
	}
	for i := 0; i < wantLen; i += 3 {
		if got[i] != 100 || got[i+1] != 150 || got[i+2] != 200 {
			t.Errorf("pixel[%d] = (%d,%d,%d), want (100,150,200)",
				i/3, got[i], got[i+1], got[i+2])
		}
	}
}

// boundedImage 包装一个 image.Image 并覆盖 Bounds，用于测试回退路径。
type boundedImage struct {
	image.Image
	bounds image.Rectangle
}

func (b *boundedImage) Bounds() image.Rectangle { return b.bounds }

// TestImageToRGBEmptyImage 验证零尺寸图像不 panic。
func TestImageToRGBEmptyImage(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 0, 0))
	got := ImageToRGB(img)
	if len(got) != 0 {
		t.Errorf("len = %d, want 0 for empty image", len(got))
	}
}

// -----------------------------------------------------------------------------
// Encoder.Start 集成型测试（无 ffmpeg 跳过）
// -----------------------------------------------------------------------------

// TestEncoderStartWithFFmpeg 验证编码器能启动 ffmpeg 进程。
// 在无 ffmpeg 环境下跳过。
func TestEncoderStartWithFFmpeg(t *testing.T) {
	skipIfNoFFmpeg(t)

	e := NewEncoder(nil)
	err := e.Start()
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	t.Cleanup(func() { _ = e.Stop() })

	if !e.IsRunning() {
		t.Error("encoder should be running after Start")
	}
}

// TestEncoderStartAlreadyRunning 验证重复启动返回错误。
// 通过白盒方式设置 running 标志，不需要真实 ffmpeg。
func TestEncoderStartAlreadyRunning(t *testing.T) {
	e := NewEncoder(nil)
	e.mu.Lock()
	e.running = true
	e.mu.Unlock()

	err := e.Start()
	if err == nil {
		t.Fatal("Start on already-running encoder should return error")
	}
	if !strings.Contains(err.Error(), "already running") {
		t.Errorf("error = %q, want substring %q", err.Error(), "already running")
	}
}

// TestEncoderStartWithDifferentCodecs 验证不同编码格式的 Start。
// 需要 ffmpeg，无 ffmpeg 时跳过。
func TestEncoderStartWithDifferentCodecs(t *testing.T) {
	skipIfNoFFmpeg(t)

	codecs := []string{"vp8", "vp9", "h264"}
	for _, codec := range codecs {
		t.Run(codec, func(t *testing.T) {
			cfg := &EncoderConfig{
				Width:       320,
				Height:      240,
				FPS:         10,
				Codec:       codec,
				Bitrate:     500000,
				PixelFormat: "rgb24",
			}
			e := NewEncoder(cfg)
			err := e.Start()
			if err != nil {
				// 某些编码器可能未安装（如 libvpx/libx264），允许失败
				t.Logf("Start with codec %s failed (may not be installed): %v", codec, err)
				return
			}
			t.Cleanup(func() { _ = e.Stop() })
			if !e.IsRunning() {
				t.Errorf("encoder with codec %s should be running", codec)
			}
		})
	}
}
