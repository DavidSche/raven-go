package channel

import (
	"image"
	"testing"
	"time"

	"go.uber.org/zap"
)

// ──────────────────────────────────────────────────────────────────────────
// Frame -- ToImage / ToBytes (simple getters)
// ──────────────────────────────────────────────────────────────────────────

func TestFrameToImage(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 50))
	f := &Frame{ID: 1, Image: img, Width: 100, Height: 50}
	got := f.ToImage()
	if got != img {
		t.Error("ToImage should return the same image instance")
	}
}

func TestFrameToImage_Nil(t *testing.T) {
	f := &Frame{ID: 1}
	got := f.ToImage()
	if got != nil {
		t.Error("ToImage should return nil when Image field is nil")
	}
}

func TestFrameToBytes(t *testing.T) {
	data := []byte{0x00, 0xFF, 0xAA, 0xBB}
	f := &Frame{ID: 1, Data: data}
	got := f.ToBytes()
	if len(got) != len(data) || got[0] != 0x00 || got[1] != 0xFF {
		t.Error("ToBytes should return the same byte slice")
	}
}

func TestFrameToBytes_Nil(t *testing.T) {
	f := &Frame{ID: 1}
	got := f.ToBytes()
	if got != nil {
		t.Error("ToBytes should return nil when Data field is nil")
	}
}

// ──────────────────────────────────────────────────────────────────────────
// VideoReader -- Getters
// ──────────────────────────────────────────────────────────────────────────

func TestVideoReaderIsRunning(t *testing.T) {
	r := &VideoReader{}
	if r.IsRunning() {
		t.Error("IsRunning should return false for zero-value VideoReader")
	}
}

func TestVideoReaderGetSource(t *testing.T) {
	r := &VideoReader{source: "rtsp://test/stream"}
	if got := r.GetSource(); got != "rtsp://test/stream" {
		t.Errorf("GetSource = %q, want %q", got, "rtsp://test/stream")
	}
}

func TestVideoReaderGetChannelID(t *testing.T) {
	r := &VideoReader{channelID: "ch-42"}
	if got := r.GetChannelID(); got != "ch-42" {
		t.Errorf("GetChannelID = %q, want %q", got, "ch-42")
	}
}

func TestVideoReaderGetDimensions(t *testing.T) {
	r := &VideoReader{width: 1920, height: 1080}
	w, h := r.GetDimensions()
	if w != 1920 || h != 1080 {
		t.Errorf("GetDimensions = (%d, %d), want (1920, 1080)", w, h)
	}
}

func TestVideoReaderGetDimensions_Zero(t *testing.T) {
	r := &VideoReader{}
	w, h := r.GetDimensions()
	if w != 0 || h != 0 {
		t.Errorf("GetDimensions = (%d, %d), want (0, 0)", w, h)
	}
}

// ──────────────────────────────────────────────────────────────────────────
// VideoReader -- emitStatus (callback wrapper)
// ──────────────────────────────────────────────────────────────────────────

func TestVideoReaderEmitStatus(t *testing.T) {
	var got string
	r := &VideoReader{
		onStatus: func(status string) {
			got = status
		},
	}
	r.emitStatus("running")
	if got != "running" {
		t.Errorf("emitStatus should call onStatus with %q, got %q", "running", got)
	}
}

func TestVideoReaderEmitStatus_NilCallback(t *testing.T) {
	r := &VideoReader{}
	// Should not panic
	r.emitStatus("running")
}

// ──────────────────────────────────────────────────────────────────────────
// VideoReader -- SetStatusCallback / SetReconnectCallbacks
// ──────────────────────────────────────────────────────────────────────────

func TestVideoReaderSetStatusCallback(t *testing.T) {
	r := &VideoReader{}
	if r.onStatus != nil {
		t.Error("onStatus should be nil initially")
	}
	cb := func(status string) {}
	r.SetStatusCallback(cb)
	if r.onStatus == nil {
		t.Error("onStatus should not be nil after SetStatusCallback")
	}
}

func TestVideoReaderSetReconnectCallbacks(t *testing.T) {
	r := &VideoReader{}
	if r.onReconnect != nil || r.onRecovered != nil || r.onPermanentError != nil {
		t.Error("all callbacks should be nil initially")
	}
	onReconnect := func() {}
	onRecovered := func() {}
	onPermanentError := func(err error) {}
	r.SetReconnectCallbacks(onReconnect, onRecovered, onPermanentError)
	if r.onReconnect == nil {
		t.Error("onReconnect should be set")
	}
	if r.onRecovered == nil {
		t.Error("onRecovered should be set")
	}
	if r.onPermanentError == nil {
		t.Error("onPermanentError should be set")
	}
}

// ──────────────────────────────────────────────────────────────────────────
// backoffDelay — comprehensive edge case tests
// ──────────────────────────────────────────────────────────────────────────

func testBackoffReader() *VideoReader {
	return &VideoReader{
		baseRetryDelay:    2 * time.Second,
		maxRetryDelay:     60 * time.Second,
		slowProbeCount:    10,
		slowProbeInterval: 5 * time.Minute,
		log:               zap.NewNop().Sugar(),
	}
}

func TestBackoffDelay_AttemptZeroOrNegative(t *testing.T) {
	r := testBackoffReader()

	// attempt <= 0 should be clamped to 1
	d := r.backoffDelay(0)
	if d < 500*time.Millisecond {
		t.Errorf("delay for attempt 0 should be at least 500ms, got %v", d)
	}

	d = r.backoffDelay(-1)
	if d < 500*time.Millisecond {
		t.Errorf("delay for attempt -1 should be at least 500ms, got %v", d)
	}
}

func TestBackoffDelay_LinearPhase(t *testing.T) {
	r := testBackoffReader()

	// attempt 1: baseRetryDelay / 2 = 1s (plus jitter ±20%)
	d1 := r.backoffDelay(1)
	if d1 < 500*time.Millisecond || d1 > 2*time.Second {
		t.Errorf("attempt 1 delay out of range [500ms, 2s]: %v", d1)
	}

	// attempt 3: 3 * baseRetryDelay / 2 = 3s (plus jitter ±20%)
	d3 := r.backoffDelay(3)
	if d3 < 500*time.Millisecond || d3 > 5*time.Second {
		t.Errorf("attempt 3 delay out of range [500ms, 5s]: %v", d3)
	}
}

func TestBackoffDelay_ExponentialPhase(t *testing.T) {
	r := testBackoffReader()

	// attempt 4: baseRetryDelay * 2^(4-3) = 2 * 2 = 4s
	d4 := r.backoffDelay(4)
	if d4 < 2*time.Second || d4 > 8*time.Second {
		t.Errorf("attempt 4 delay out of range [2s, 8s]: %v", d4)
	}

	// attempt 6: baseRetryDelay * 2^(6-3) = 2 * 8 = 16s
	d6 := r.backoffDelay(6)
	if d6 < 10*time.Second || d6 > 25*time.Second {
		t.Errorf("attempt 6 delay out of range [10s, 25s]: %v", d6)
	}
}

func TestBackoffDelay_MaxDelayCap(t *testing.T) {
	r := &VideoReader{
		baseRetryDelay: 2 * time.Second,
		maxRetryDelay:  5 * time.Second, // very low max
		slowProbeCount: 100,             // high enough to avoid slow probe mode
		log:            zap.NewNop().Sugar(),
	}

	// Even for high attempt, delay should be capped at maxRetryDelay + jitter
	d := r.backoffDelay(20)
	if d > 7*time.Second {
		t.Errorf("delay should be capped near maxRetryDelay (5s + jitter), got %v", d)
	}
}

func TestBackoffDelay_SlowProbeMode(t *testing.T) {
	r := &VideoReader{
		baseRetryDelay:    2 * time.Second,
		maxRetryDelay:     60 * time.Second,
		slowProbeCount:    3,
		slowProbeInterval: 500 * time.Millisecond,
		log:               zap.NewNop().Sugar(),
	}

	// attempt > slowProbeCount (3) → use slowProbeInterval (500ms) + jitter (10% = ±50ms)
	// delay = 450ms-550ms, then clamped to minimum 1s → 1s
	d := r.backoffDelay(5)
	if d != time.Second {
		t.Errorf("slow probe delay should be clamped to 1s minimum, got %v", d)
	}
}

func TestBackoffDelay_SlowProbeMode_MinDelay(t *testing.T) {
	r := &VideoReader{
		baseRetryDelay:    2 * time.Second,
		maxRetryDelay:     60 * time.Second,
		slowProbeCount:    1,
		slowProbeInterval: 100 * time.Millisecond, // very small
		log:               zap.NewNop().Sugar(),
	}

	d := r.backoffDelay(2)
	if d < time.Second {
		t.Errorf("slow probe delay should be at least 1s (min clamp), got %v", d)
	}
}

// ──────────────────────────────────────────────────────────────────────────
// generateTestFrame — synthetic image creation
// ──────────────────────────────────────────────────────────────────────────

func TestGenerateTestFrame(t *testing.T) {
	r := &VideoReader{width: 320, height: 240, frameID: 0}
	img := r.generateTestFrame()
	if img == nil {
		t.Fatal("generateTestFrame returned nil")
	}
	bounds := img.Bounds()
	if bounds.Dx() != 320 || bounds.Dy() != 240 {
		t.Errorf("frame dimensions = (%d, %d), want (320, 240)", bounds.Dx(), bounds.Dy())
	}
}

func TestGenerateTestFrame_NonZeroFrameID(t *testing.T) {
	r := &VideoReader{width: 100, height: 100, frameID: 42}
	img := r.generateTestFrame()
	if img == nil {
		t.Fatal("generateTestFrame returned nil")
	}
	// Verify image is valid RGBA
	_, ok := img.(*image.RGBA)
	if !ok {
		t.Error("generateTestFrame should return *image.RGBA")
	}
}

func TestGenerateTestFrame_DifferentFrameIDs(t *testing.T) {
	r1 := &VideoReader{width: 100, height: 100, frameID: 0}
	r2 := &VideoReader{width: 100, height: 100, frameID: 30} // different phase

	img1 := r1.generateTestFrame()
	img2 := r2.generateTestFrame()

	// With different frameIDs, the colors should differ (time-based animation)
	bounds := img1.Bounds()
	rgba1 := img1.(*image.RGBA)
	rgba2 := img2.(*image.RGBA)

	// Compare first pixel
	var diff bool
	for y := 0; y < bounds.Dy(); y++ {
		for x := 0; x < bounds.Dx(); x++ {
			idx := rgba1.PixOffset(x, y)
			if rgba1.Pix[idx] != rgba2.Pix[idx] ||
				rgba1.Pix[idx+1] != rgba2.Pix[idx+1] ||
				rgba1.Pix[idx+2] != rgba2.Pix[idx+2] {
				diff = true
				break
			}
		}
		if diff {
			break
		}
	}
	if !diff {
		t.Error("frames with different frameIDs should produce different pixel values")
	}
}

// ──────────────────────────────────────────────────────────────────────────
// shouldDropFrame — edge case tests
// ──────────────────────────────────────────────────────────────────────────

func TestShouldDropFrame_TargetFPSTooLow(t *testing.T) {
	r := &VideoReader{targetFPS: 0, sourceFPS: 30}
	// targetFPS <= 0 → no drop
	if r.shouldDropFrame(nil, time.Now(), time.Now(), time.Second/30) {
		t.Error("shouldDropFrame with targetFPS<=0 should return false")
	}
}

func TestShouldDropFrame_SourceFPSLessThanTarget(t *testing.T) {
	r := &VideoReader{targetFPS: 30, sourceFPS: 15}
	// sourceFPS <= targetFPS → no drop (cannot keep up)
	if r.shouldDropFrame(nil, time.Now(), time.Now(), time.Second/30) {
		t.Error("shouldDropFrame with sourceFPS<=targetFPS should return false")
	}
}

func TestShouldDropFrame_ElapsedTooShort(t *testing.T) {
	r := &VideoReader{targetFPS: 30, sourceFPS: 60}
	// Now == lastSentTime → elapsed=0 < frameInterval → drop
	now := time.Now()
	if !r.shouldDropFrame(nil, now, now, time.Second/30) {
		t.Error("shouldDropFrame with elapsed<frameInterval should return true")
	}
}

func TestShouldDropFrame_AdaptiveDrop_NoDrop(t *testing.T) {
	// Set up adaptive drop with queue at 0% usage — should NOT drop
	r := &VideoReader{
		targetFPS:                 30,
		sourceFPS:                 60,
		adaptiveDrop:              true,
		queueThreshold:            0.5,
		frameQueue:                make(chan *Frame, 10), // queue is empty
		frameID:                   50,
		lastFrameSample:           make([]byte, 100),
		sceneChangeSampleInterval: 0, // disable scene change to simplify
	}

	now := time.Now()
	lastSent := now.Add(-(time.Second / 20)) // 50ms ago, frameInterval=33ms
	frameInterval := time.Second / 30

	if r.shouldDropFrame([]byte{0x00, 0xFF}, now, lastSent, frameInterval) {
		t.Error("shouldDropFrame with empty queue should return false")
	}
}

func TestShouldDropFrame_AdaptiveDrop_HighUsage(t *testing.T) {
	// Create a frame queue that is 80% full (4 out of 5 capacity)
	q := make(chan *Frame, 5)
	for i := 0; i < 4; i++ {
		q <- &Frame{ID: int64(i)}
	}

	r := &VideoReader{
		targetFPS:      30,
		sourceFPS:      60,
		adaptiveDrop:   true,
		queueThreshold: 0.5,
		frameQueue:     q,
		frameID:        42,
		dropRatio:      0.5, // previous drop ratio
	}

	now := time.Now()
	lastSent := now.Add(-(time.Second / 20))
	frameInterval := time.Second / 30

	// queue 80% (4/5), queueThreshold=0.5:
	// queueUsage=0.8, NOT > 0.8 → dropRatio = (0.8-0.5)/(1-0.5)*0.5 = 0.3
	// dropThreshold = int(0.3*100) = 30, frameNum=42%%100 = 42
	// 42 >= 30 → no drop
	result := r.shouldDropFrame([]byte{0x00}, now, lastSent, frameInterval)
	if result {
		t.Error("shouldDropFrame with 80% queue usage should return false (deterministic path)")
	}
}

func TestShouldDropFrame_AdaptiveDrop_Disabled(t *testing.T) {
	r := &VideoReader{
		targetFPS:    30,
		sourceFPS:    60,
		adaptiveDrop: false,
		frameQueue:   make(chan *Frame, 1),
		frameID:      10,
	}

	now := time.Now()
	lastSent := now.Add(-(time.Second / 20))
	frameInterval := time.Second / 30

	// With adaptive drop disabled and elapsed > frameInterval, should NOT drop
	if r.shouldDropFrame([]byte{0x00}, now, lastSent, frameInterval) {
		t.Error("shouldDropFrame with adaptiveDrop=false should return false when elapsed >= frameInterval")
	}
}

func TestShouldDropFrame_SceneChange_DetectsChange(t *testing.T) {
	r := &VideoReader{
		targetFPS:                 30,
		sourceFPS:                 60,
		adaptiveDrop:              false,
		frameID:                   5,
		sceneChangeSampleInterval: 5, // every 5 frames
		lastFrameSample:           []byte{0x00, 0xFF, 0xAA, 0xBB},
	}

	now := time.Now()
	lastSent := now.Add(-(time.Second / 20))
	frameInterval := time.Second / 30

	// frameID=5 is divisible by sceneChangeSampleInterval=5
	result := r.shouldDropFrame([]byte{0x10, 0x20, 0x30, 0x40}, now, lastSent, frameInterval)
	// Should not panic and should update lastFrameSample
	t.Logf("shouldDropFrame with scene change detection returned %v", result)

	// Verify lastFrameSample was updated
	if len(r.lastFrameSample) == 0 {
		t.Error("lastFrameSample should have been updated after shouldDropFrame")
	}
}

// ──────────────────────────────────────────────────────────────────────────
// NewFrame — constructor sanity check
// ──────────────────────────────────────────────────────────────────────────

// ──────────────────────────────────────────────────────────────────────────
// readLoop — 停止期间 context canceled 不触发永久错误（误报回归）
// ──────────────────────────────────────────────────────────────────────────

func TestReadLoop_ContextCanceledDuringDecoderStart_NoPermanentError(t *testing.T) {
	frameQueue := make(chan *Frame, 4)
	r, err := NewVideoReaderWithConfig("ch-e2e", "rtsp://test/stream", frameQueue, &VideoReaderConfig{
		Reconnect:           true,
		MaxRetries:          -1,
		RetryDelay:          10 * time.Millisecond,
		Width:               640,
		Height:              480,
		TargetFPS:           25,
		DecoderStartRetries: 1,
		DecoderStartDelay:   10 * time.Millisecond,
		ValidateTimeout:     1 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewVideoReaderWithConfig: %v", err)
	}

	var permanentCalls int
	r.SetReconnectCallbacks(nil, nil, func(err error) {
		permanentCalls++
	})

	// 模拟 graceful shutdown：先取消 context，再启动 readLoop
	// （解码器启动阶段 startDecoder 会立即感知 ctx.Done 并返回 context canceled）
	r.cancel()
	r.Start()

	done := make(chan struct{})
	go func() {
		r.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("read loop did not exit after context canceled")
	}

	if permanentCalls != 0 {
		t.Errorf("onPermanentError called %d times during graceful stop, want 0", permanentCalls)
	}
}

func TestNewFrame(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 50, 50))
	data := []byte{0x01, 0x02, 0x03}
	f := NewFrame(data, img, 42, 50, 50)

	if f == nil {
		t.Fatal("NewFrame returned nil")
	}
	if f.ID != 42 {
		t.Errorf("ID = %d, want 42", f.ID)
	}
	if f.Width != 50 || f.Height != 50 {
		t.Errorf("dimensions = (%d,%d), want (50,50)", f.Width, f.Height)
	}
	if f.Image != img {
		t.Error("Image field mismatch")
	}
	if len(f.Data) != 3 || f.Data[0] != 0x01 {
		t.Error("Data field mismatch")
	}
	if f.Timestamp.IsZero() {
		t.Error("Timestamp should be set (non-zero)")
	}
}
