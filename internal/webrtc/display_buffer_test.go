package webrtc

import (
	"image"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/pkg/types"
	"github.com/DavidSche/raven-go/pkg/utils"
)

// ==================== 构造测试 ====================

func TestNewFrameDisplayBuffer_DefaultConfig(t *testing.T) {
	buf := NewFrameDisplayBuffer(nil)
	if buf == nil {
		t.Fatal("NewFrameDisplayBuffer(nil) returned nil")
	}

	if buf.displayDelay != 80*time.Millisecond {
		t.Errorf("displayDelay = %v, want 80ms", buf.displayDelay)
	}
	if buf.minDelay != 30*time.Millisecond {
		t.Errorf("minDelay = %v, want 30ms", buf.minDelay)
	}
	// DefaultFrameDisplayBufferConfig.MaxDelay=500ms, not overridden by nil config
	if buf.maxDelay != 500*time.Millisecond {
		t.Errorf("maxDelay = %v, want 500ms", buf.maxDelay)
	}
	if buf.maxBuffer != 30 {
		t.Errorf("maxBuffer = %d, want 30", buf.maxBuffer)
	}
	if buf.overlayMaxAge != 1*time.Second {
		t.Errorf("overlayMaxAge = %v, want 1s", buf.overlayMaxAge)
	}
	// metaWaitTimeout = min(max(150ms, overlayMaxAge/4), 500ms) = min(max(150ms, 250ms), 500ms) = 250ms
	if buf.metaWaitTimeout != 250*time.Millisecond {
		t.Errorf("metaWaitTimeout = %v, want 250ms", buf.metaWaitTimeout)
	}
	if cap(buf.entries) != 30 {
		t.Errorf("entries cap = %d, want 30", cap(buf.entries))
	}
	if len(buf.lagSamples) != 0 || cap(buf.lagSamples) != 60 {
		t.Errorf("lagSamples len/cap = %d/%d, want 0/60", len(buf.lagSamples), cap(buf.lagSamples))
	}
	if buf.lagWindowSize != 60 {
		t.Errorf("lagWindowSize = %d, want 60", buf.lagWindowSize)
	}
}

func TestNewFrameDisplayBuffer_CustomConfig(t *testing.T) {
	cfg := &FrameDisplayBufferConfig{
		DisplayDelay:  150 * time.Millisecond,
		MinDelay:      50 * time.Millisecond,
		MaxDelay:      400 * time.Millisecond,
		MaxBuffer:     60,
		OutputSize:    16,
		OverlayMaxAge: 2 * time.Second,
	}
	buf := NewFrameDisplayBuffer(cfg)

	if buf.displayDelay != 150*time.Millisecond {
		t.Errorf("displayDelay = %v, want 150ms", buf.displayDelay)
	}
	if buf.minDelay != 50*time.Millisecond {
		t.Errorf("minDelay = %v, want 50ms", buf.minDelay)
	}
	if buf.maxDelay != 400*time.Millisecond {
		t.Errorf("maxDelay = %v, want 400ms", buf.maxDelay)
	}
	if buf.maxBuffer != 60 {
		t.Errorf("maxBuffer = %d, want 60", buf.maxBuffer)
	}
	if buf.overlayMaxAge != 2*time.Second {
		t.Errorf("overlayMaxAge = %v, want 2s", buf.overlayMaxAge)
	}
}

func TestNewFrameDisplayBuffer_ClampsDelay(t *testing.T) {
	// delay < minDelay — should be clamped to min
	buf := NewFrameDisplayBuffer(&FrameDisplayBufferConfig{
		DisplayDelay: 10 * time.Millisecond,
		MinDelay:     50 * time.Millisecond,
	})
	if buf.displayDelay != 50*time.Millisecond {
		t.Errorf("displayDelay = %v, want 50ms (clamped from 10ms)", buf.displayDelay)
	}

	// delay > maxDelay — should be clamped to max
	buf2 := NewFrameDisplayBuffer(&FrameDisplayBufferConfig{
		DisplayDelay: 1000 * time.Millisecond,
		MaxDelay:     500 * time.Millisecond,
	})
	if buf2.displayDelay != 500*time.Millisecond {
		t.Errorf("displayDelay = %v, want 500ms (clamped from 1000ms)", buf2.displayDelay)
	}

	// Custom draw config is passed through
	customDraw := &utils.DrawConfig{
		DrawBbox:      false,
		LineThickness: 4,
	}
	buf3 := NewFrameDisplayBuffer(&FrameDisplayBufferConfig{
		DrawConfig: customDraw,
	})
	if buf3.drawConfig != customDraw {
		t.Error("drawConfig should be the same pointer as passed in")
	}
}

// ==================== 窗口计算测试 ====================

func TestDisplayBufferWindowsScaleWithOverlayAge(t *testing.T) {
	buf := NewFrameDisplayBuffer(&FrameDisplayBufferConfig{
		OverlayMaxAge: 2 * time.Second,
		MaxDelay:      2 * time.Second,
		DisplayDelay:  200 * time.Millisecond,
	})

	if buf.metaWaitTimeout != 500*time.Millisecond {
		t.Fatalf("unexpected metaWaitTimeout: got %v want %v", buf.metaWaitTimeout, 500*time.Millisecond)
	}

	if got := buf.inferenceGraceWindow(); got != 16*time.Second {
		t.Fatalf("unexpected inference grace window: got %v want %v", got, 16*time.Second)
	}

	if got := buf.holdOverlayWindow(); got != 16*time.Second {
		t.Fatalf("unexpected hold overlay window: got %v want %v", got, 16*time.Second)
	}
}

func TestDisplayBufferWindows_ShortOverlayAge(t *testing.T) {
	buf := NewFrameDisplayBuffer(&FrameDisplayBufferConfig{
		OverlayMaxAge: 100 * time.Millisecond,
		MaxDelay:      100 * time.Millisecond,
		DisplayDelay:  50 * time.Millisecond,
	})

	// metaWaitTimeout = min(max(150ms, overlayMaxAge/4=25ms), 500ms) = 150ms
	if buf.metaWaitTimeout != 150*time.Millisecond {
		t.Errorf("metaWaitTimeout = %v, want 150ms", buf.metaWaitTimeout)
	}

	// inferenceGraceWindow = max(2s, max(overlayMaxAge*8, maxDelay*4)) = max(2s, max(800ms, 400ms)) = 2s
	if got := buf.inferenceGraceWindow(); got != 2*time.Second {
		t.Errorf("inferenceGraceWindow = %v, want 2s", got)
	}

	// holdOverlayWindow = max(2s, overlayMaxAge*8) = max(2s, 800ms) = 2s
	if got := buf.holdOverlayWindow(); got != 2*time.Second {
		t.Errorf("holdOverlayWindow = %v, want 2s", got)
	}
}

// ==================== Start/Stop 生命周期测试 ====================

func TestFrameDisplayBuffer_StartStop(t *testing.T) {
	buf := NewFrameDisplayBuffer(nil)
	if buf.running {
		t.Error("should not be running after creation")
	}

	buf.Start()
	if !buf.running {
		t.Error("should be running after Start")
	}

	// 重复 Start 不应 panic 或创建多个 goroutine
	buf.Start()

	buf.Stop()
	if buf.running {
		t.Error("should not be running after Stop")
	}

	// 重复 Stop 不应 panic
	buf.Stop()
}

// ==================== Setter 测试 ====================

func TestFrameDisplayBuffer_SetLatencyEstimator(t *testing.T) {
	buf := NewFrameDisplayBuffer(nil)
	if buf.latencyEst != nil {
		t.Error("latencyEst should be nil initially")
	}

	mock := &mockLatencyEstimator{lagMs: 50}
	buf.SetLatencyEstimator(mock)
	if buf.latencyEst != mock {
		t.Error("latencyEst not set correctly")
	}
}

func TestFrameDisplayBuffer_SetOverlayPredictor(t *testing.T) {
	buf := NewFrameDisplayBuffer(nil)
	if buf.predictor != nil {
		t.Error("predictor should be nil initially")
	}

	mock := &mockPredictor{}
	buf.SetOverlayPredictor(mock)
	if buf.predictor != mock {
		t.Error("predictor not set correctly")
	}
}

func TestFrameDisplayBuffer_SetDrawConfig(t *testing.T) {
	buf := NewFrameDisplayBuffer(nil)
	orig := buf.drawConfig
	if orig == nil {
		t.Fatal("drawConfig should be non-nil after construction")
	}

	// nil config should be ignored
	buf.SetDrawConfig(nil)
	if buf.drawConfig != orig {
		t.Error("nil config should not change drawConfig")
	}

	// custom config should be applied
	custom := &utils.DrawConfig{DrawBbox: false}
	buf.SetDrawConfig(custom)
	if buf.drawConfig != custom {
		t.Error("custom config not applied")
	}
}

// ==================== Output/Subscribe/Unsubscribe 测试 ====================

func TestFrameDisplayBuffer_Output(t *testing.T) {
	buf := NewFrameDisplayBuffer(nil)
	out := buf.Output()
	if out == nil {
		t.Error("Output() returned nil")
	}
}

func TestFrameDisplayBuffer_Subscribe(t *testing.T) {
	buf := NewFrameDisplayBuffer(nil)
	ch := buf.Subscribe()
	if ch == nil {
		t.Fatal("Subscribe() returned nil")
	}

	buf.mu.Lock()
	if len(buf.subscribers) != 1 {
		t.Errorf("expected 1 subscriber, got %d", len(buf.subscribers))
	}
	buf.mu.Unlock()

	// 同一个 ch 不应重复存在
	buf.Unsubscribe(ch)
	buf.mu.Lock()
	if len(buf.subscribers) != 0 {
		t.Errorf("expected 0 subscribers after Unsubscribe, got %d", len(buf.subscribers))
	}
	buf.mu.Unlock()

	// 重复 Unsubscribe 不应 panic
	buf.Unsubscribe(ch)
}

func TestFrameDisplayBuffer_LatestOutput(t *testing.T) {
	buf := NewFrameDisplayBuffer(nil)

	// 初始状态返回 nil
	if latest := buf.GetLatestOutput(); latest != nil {
		t.Error("initial GetLatestOutput should return nil")
	}

	// 存入后应能取出
	synced := &SyncedFrame{FrameID: 42}
	buf.latestOutput.Store(synced)
	if got := buf.GetLatestOutput(); got == nil || got.FrameID != 42 {
		t.Errorf("GetLatestOutput after store = %+v, want FrameID=42", got)
	}
}

// ==================== SetDisplayDelay 测试 ====================

func TestFrameDisplayBuffer_SetDisplayDelay(t *testing.T) {
	tests := []struct {
		name         string
		initialDelay time.Duration
		inputDelay   time.Duration
		wantDelay    time.Duration // after smoothing
	}{
		{
			name:         "within range, significant change",
			initialDelay: 80 * time.Millisecond,
			inputDelay:   200 * time.Millisecond,
			// smoothed = 80 + (200-80)*3/10 = 80 + 36 = 116
			wantDelay: 116 * time.Millisecond,
		},
		{
			name:         "small change, ignored",
			initialDelay: 80 * time.Millisecond,
			inputDelay:   85 * time.Millisecond, // diff=5ms < 20ms
			wantDelay:    80 * time.Millisecond, // unchanged
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			buf := NewFrameDisplayBuffer(&FrameDisplayBufferConfig{
				DisplayDelay: tt.initialDelay,
				MinDelay:     30 * time.Millisecond,
				MaxDelay:     300 * time.Millisecond,
			})
			buf.SetDisplayDelay(tt.inputDelay)
			if buf.displayDelay != tt.wantDelay {
				t.Errorf("displayDelay = %v, want %v", buf.displayDelay, tt.wantDelay)
			}
		})
	}
}

func TestFrameDisplayBuffer_SetDisplayDelay_ClampsToMin(t *testing.T) {
	buf := NewFrameDisplayBuffer(&FrameDisplayBufferConfig{
		DisplayDelay: 80 * time.Millisecond,
		MinDelay:     50 * time.Millisecond,
		MaxDelay:     300 * time.Millisecond,
	})
	// input 10ms → clamped to 50ms → smoothed = 80 + (50-80)*3/10 = 71
	buf.SetDisplayDelay(10 * time.Millisecond)
	if buf.displayDelay != 71*time.Millisecond {
		t.Errorf("displayDelay = %v, want 71ms (clamped+smooth)", buf.displayDelay)
	}
}

func TestFrameDisplayBuffer_SetDisplayDelay_ClampsToMax(t *testing.T) {
	buf := NewFrameDisplayBuffer(&FrameDisplayBufferConfig{
		DisplayDelay: 80 * time.Millisecond,
		MinDelay:     30 * time.Millisecond,
		MaxDelay:     500 * time.Millisecond,
	})
	// input 1000ms → clamped to 500ms → smoothed = 80 + (500-80)*3/10 = 206
	buf.SetDisplayDelay(1000 * time.Millisecond)
	if buf.displayDelay != 206*time.Millisecond {
		t.Errorf("displayDelay = %v, want 206ms (clamped+smooth)", buf.displayDelay)
	}
}

// ==================== BufferDepth / GetDisplayDelay 测试 ====================

func TestFrameDisplayBuffer_BufferDepth(t *testing.T) {
	buf := NewFrameDisplayBuffer(nil)
	if buf.BufferDepth() != 0 {
		t.Errorf("initial buffer depth = %d, want 0", buf.BufferDepth())
	}

	// PushFrame without context — just check depth via internal state
	buf.mu.Lock()
	buf.entries = append(buf.entries, &displayBufferEntry{frameID: 1})
	buf.mu.Unlock()

	if buf.BufferDepth() != 1 {
		t.Errorf("buffer depth after push = %d, want 1", buf.BufferDepth())
	}
}

func TestFrameDisplayBuffer_GetDisplayDelay(t *testing.T) {
	buf := NewFrameDisplayBuffer(&FrameDisplayBufferConfig{
		DisplayDelay: 200 * time.Millisecond,
	})
	if got := buf.GetDisplayDelay(); got != 200*time.Millisecond {
		t.Errorf("GetDisplayDelay = %v, want 200ms", got)
	}
}

// ==================== PushFrame / PushMetadata / 统计测试 ====================

func TestFrameDisplayBuffer_PushFrame_CreatesEntry(t *testing.T) {
	buf := NewFrameDisplayBuffer(nil)

	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	buf.PushFrame(1, time.Now(), img, 33*time.Millisecond)

	buf.mu.Lock()
	defer buf.mu.Unlock()
	if len(buf.entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(buf.entries))
	}
	if buf.entries[0].frameID != 1 {
		t.Errorf("entry.frameID = %d, want 1", buf.entries[0].frameID)
	}
	if buf.entries[0].img.Bounds().Dx() != 100 {
		t.Errorf("entry image width = %d, want 100", buf.entries[0].img.Bounds().Dx())
	}
}

func TestFrameDisplayBuffer_PushFrame_ConvertsToRGBA(t *testing.T) {
	buf := NewFrameDisplayBuffer(nil)

	// Non-RGBA image should be converted
	nrgba := image.NewNRGBA(image.Rect(0, 0, 50, 50))
	buf.PushFrame(2, time.Now(), nrgba, 0)

	buf.mu.Lock()
	defer buf.mu.Unlock()
	if len(buf.entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(buf.entries))
	}
	if _, ok := interface{}(buf.entries[0].img).(*image.RGBA); !ok {
		t.Error("entry image should be *image.RGBA")
	}
}

func TestFrameDisplayBuffer_PushFrame_ZeroCaptureAt(t *testing.T) {
	buf := NewFrameDisplayBuffer(nil)

	buf.PushFrame(3, time.Time{}, image.NewRGBA(image.Rect(0, 0, 10, 10)), 0)

	buf.mu.Lock()
	defer buf.mu.Unlock()
	if len(buf.entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(buf.entries))
	}
	if buf.entries[0].captureAt.IsZero() {
		t.Error("entry.captureAt should not be zero after PushFrame")
	}
}

func TestFrameDisplayBuffer_PushFrame_EvictsOldest(t *testing.T) {
	buf := NewFrameDisplayBuffer(&FrameDisplayBufferConfig{MaxBuffer: 3})
	img := image.NewRGBA(image.Rect(0, 0, 10, 10))

	buf.PushFrame(1, time.Now(), img, 0)
	buf.PushFrame(2, time.Now(), img, 0)
	buf.PushFrame(3, time.Now(), img, 0)
	buf.PushFrame(4, time.Now(), img, 0) // should evict frame 1

	buf.mu.Lock()
	defer buf.mu.Unlock()
	if len(buf.entries) != 3 {
		t.Fatalf("expected 3 entries, got %d", len(buf.entries))
	}
	if buf.entries[0].frameID != 2 {
		t.Errorf("first entry frameID = %d, want 2 (oldest should be evicted)", buf.entries[0].frameID)
	}
	if buf.entries[2].frameID != 4 {
		t.Errorf("last entry frameID = %d, want 4", buf.entries[2].frameID)
	}

	// metaIndex should also be cleaned up
	if _, ok := buf.metaIndex[1]; ok {
		t.Error("frameID 1 should be removed from metaIndex after eviction")
	}
}

func TestFrameDisplayBuffer_PushMetadata_UpdatesEntries(t *testing.T) {
	buf := NewFrameDisplayBuffer(nil)

	img := image.NewRGBA(image.Rect(0, 0, 10, 10))
	buf.PushFrame(1, time.Now(), img, 0)

	now := time.Now()
	result := &types.InferenceResult{
		ChannelID: "ch1",
		FrameID:   1,
		Timestamp: now,
		Detections: []*types.Detection{{
			ClassID: 0, Score: 0.9, TrackID: 1,
			Box: image.Rect(0, 0, 100, 100),
		}},
	}

	buf.PushMetadata(result)

	buf.mu.Lock()
	defer buf.mu.Unlock()

	// metaIndex should have the result
	stored, ok := buf.metaIndex[1]
	if !ok {
		t.Fatal("metaIndex should have entry for frameID 1")
	}
	if stored.ChannelID != "ch1" {
		t.Errorf("stored ChannelID = %q, want %q", stored.ChannelID, "ch1")
	}

	// entry.meta should be updated
	if len(buf.entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(buf.entries))
	}
	if buf.entries[0].meta != stored {
		t.Error("entry.meta should point to the stored result")
	}

	// latestMeta should be updated
	latest := buf.latestMeta.Load()
	if latest != stored {
		t.Error("latestMeta should point to the stored result")
	}
}

func TestFrameDisplayBuffer_LagP90(t *testing.T) {
	buf := NewFrameDisplayBuffer(nil)

	// Less than 5 samples → 0
	if p90 := buf.lagP90(); p90 != 0 {
		t.Errorf("lagP90 with <5 samples = %f, want 0", p90)
	}

	// Record 10 samples: 10, 20, 30, 40, 50, 60, 70, 80, 90, 100
	for i := 0; i < 10; i++ {
		buf.recordLagSample(float64((i + 1) * 10))
	}

	p90 := buf.lagP90()
	// P90 of 10 values → index = int(10 * 0.90) = 9 → vals[9] = 100
	if p90 != 100.0 {
		t.Errorf("lagP90 = %f, want 100.0", p90)
	}

	// Lag samples > lagWindowSize should be trimmed
	for i := 0; i < 100; i++ {
		buf.recordLagSample(200.0)
	}
	p90 = buf.lagP90()
	if p90 != 200.0 {
		t.Errorf("lagP90 after overflow = %f, want 200.0", p90)
	}

	// Lag <= 0 should be skipped
	buf.recordLagSample(0)
	buf.recordLagSample(-1)
	// Should not affect count
}

func TestFrameDisplayBuffer_RecordLagSample_NonPositiveIgnored(t *testing.T) {
	buf := NewFrameDisplayBuffer(nil)
	buf.recordLagSample(0)
	buf.recordLagSample(-5)

	buf.lagMu.Lock()
	defer buf.lagMu.Unlock()
	if len(buf.lagSamples) != 0 {
		t.Errorf("expected 0 samples (all invalid), got %d", len(buf.lagSamples))
	}
}

// ==================== parseDrawConfig 测试 ====================

func TestFrameDisplayBuffer_ParseDrawConfig_Nil(t *testing.T) {
	buf := NewFrameDisplayBuffer(nil)
	cfg := buf.parseDrawConfig(nil)

	if cfg == nil {
		t.Fatal("parseDrawConfig(nil) returned nil")
	}
	if !cfg.DrawBbox {
		t.Error("default DrawBbox should be true")
	}
	if !cfg.DrawLabel {
		t.Error("default DrawLabel should be true")
	}
	if cfg.LineThickness != 2 {
		t.Errorf("default LineThickness = %d, want 2", cfg.LineThickness)
	}
	if cfg.MinBoxSize != 10 {
		t.Errorf("default MinBoxSize = %d, want 10", cfg.MinBoxSize)
	}
}

func TestFrameDisplayBuffer_ParseDrawConfig_Custom(t *testing.T) {
	buf := NewFrameDisplayBuffer(nil)
	cfg := buf.parseDrawConfig(map[string]any{
		"draw_bbox":       false,
		"draw_label":      false,
		"draw_conf":       true,
		"line_thickness":  5,
		"min_box_size":    20,
		"font_scale":      1.5,
		"keypoint_thresh": 0.5,
		"draw_proximity":  true,
	})

	if cfg.DrawBbox {
		t.Error("DrawBbox should be false")
	}
	if cfg.DrawLabel {
		t.Error("DrawLabel should be false")
	}
	if !cfg.DrawConfidence {
		t.Error("DrawConfidence should be true")
	}
	if cfg.LineThickness != 5 {
		t.Errorf("LineThickness = %d, want 5", cfg.LineThickness)
	}
	if cfg.FontScale != 1.5 {
		t.Errorf("FontScale = %f, want 1.5", cfg.FontScale)
	}
	if cfg.KeyPointThresh != 0.5 {
		t.Errorf("KeyPointThresh = %f, want 0.5", cfg.KeyPointThresh)
	}
	if !cfg.DrawProximity {
		t.Error("DrawProximity should be true")
	}
}

func TestFrameDisplayBuffer_ParseDrawConfig_DefaultsForUnset(t *testing.T) {
	buf := NewFrameDisplayBuffer(nil)
	cfg := buf.parseDrawConfig(map[string]any{
		"draw_bbox": false,
	})

	// Only draw_bbox overridden; others should be defaults
	if cfg.DrawBbox {
		t.Error("DrawBbox should be false")
	}
	if !cfg.DrawLabel {
		t.Error("DrawLabel should be true (default)")
	}
	if cfg.LineThickness != 2 {
		t.Errorf("LineThickness = %d, want 2 (default)", cfg.LineThickness)
	}
	if cfg.DepthPiPScale != 0.22 {
		t.Errorf("DepthPiPScale = %f, want 0.22 (default)", cfg.DepthPiPScale)
	}
	if cfg.ProximitySafeRatio != 0.15 {
		t.Errorf("ProximitySafeRatio = %f, want 0.15 (default)", cfg.ProximitySafeRatio)
	}
	if cfg.ProximityDangerRatio != 0.70 {
		t.Errorf("ProximityDangerRatio = %f, want 0.70 (default)", cfg.ProximityDangerRatio)
	}
}

// ==================== drawOverlay 测试 ====================

func TestFrameDisplayBuffer_DrawOverlay_EmptyDetections(t *testing.T) {
	buf := NewFrameDisplayBuffer(nil)
	img := image.NewRGBA(image.Rect(0, 0, 10, 10))

	result := buf.drawOverlay(img, nil, false)
	if result == nil {
		t.Fatal("drawOverlay with nil detections returned nil")
	}
	// Should return the same image (no drawing needed)
	if result.Bounds().Dx() != 10 {
		t.Errorf("result width = %d, want 10", result.Bounds().Dx())
	}
}

func TestFrameDisplayBuffer_DrawOverlayWithConfig_EmptyDetections(t *testing.T) {
	buf := NewFrameDisplayBuffer(nil)
	img := image.NewRGBA(image.Rect(0, 0, 10, 10))

	result := buf.drawOverlayWithConfig(img, nil, false, nil)
	if result == nil {
		t.Fatal("drawOverlayWithConfig with nil detections returned nil")
	}
	if result != img {
		t.Error("should return original image when no detections")
	}
}

func TestFrameDisplayBuffer_DrawHeldOverlayWithConfig_EmptyDetections(t *testing.T) {
	buf := NewFrameDisplayBuffer(nil)
	img := image.NewRGBA(image.Rect(0, 0, 10, 10))

	result := buf.drawHeldOverlayWithConfig(img, nil, nil)
	if result == nil {
		t.Fatal("drawHeldOverlayWithConfig with nil detections returned nil")
	}
	if result != img {
		t.Error("should return original image when no detections")
	}
}

// ==================== DefaultConfig 测试 ====================

func TestDefaultFrameDisplayBufferConfig(t *testing.T) {
	cfg := DefaultFrameDisplayBufferConfig()
	if cfg == nil {
		t.Fatal("DefaultFrameDisplayBufferConfig returned nil")
	}
	if cfg.DisplayDelay != 80*time.Millisecond {
		t.Errorf("DisplayDelay = %v, want 80ms", cfg.DisplayDelay)
	}
	if cfg.MinDelay != 30*time.Millisecond {
		t.Errorf("MinDelay = %v, want 30ms", cfg.MinDelay)
	}
	if cfg.MaxDelay != 500*time.Millisecond {
		t.Errorf("MaxDelay = %v, want 500ms", cfg.MaxDelay)
	}
	if cfg.MaxBuffer != 30 {
		t.Errorf("MaxBuffer = %d, want 30", cfg.MaxBuffer)
	}
	if cfg.OverlayMaxAge != 1*time.Second {
		t.Errorf("OverlayMaxAge = %v, want 1s", cfg.OverlayMaxAge)
	}
	if cfg.DrawConfig == nil {
		t.Error("DrawConfig should not be nil")
	}
}

// ==================== minDuration/maxDuration 测试 ====================

func TestMinDuration(t *testing.T) {
	tests := []struct {
		a, b, want time.Duration
	}{
		{100, 200, 100},
		{300, 100, 100},
		{0, 50, 0},
		{-10, 5, -10},
	}
	for _, tt := range tests {
		got := minDuration(tt.a, tt.b)
		if got != tt.want {
			t.Errorf("minDuration(%v, %v) = %v, want %v", tt.a, tt.b, got, tt.want)
		}
	}
}

func TestMaxDuration(t *testing.T) {
	tests := []struct {
		a, b, want time.Duration
	}{
		{100, 200, 200},
		{300, 100, 300},
		{0, 50, 50},
		{-10, 5, 5},
	}
	for _, tt := range tests {
		got := maxDuration(tt.a, tt.b)
		if got != tt.want {
			t.Errorf("maxDuration(%v, %v) = %v, want %v", tt.a, tt.b, got, tt.want)
		}
	}
}

// ==================== purgeStaleMetaIndex 测试 ====================

func TestFrameDisplayBuffer_PurgeStaleMetaIndex_WithEntries(t *testing.T) {
	buf := NewFrameDisplayBuffer(&FrameDisplayBufferConfig{MaxBuffer: 30})

	// Fill metaIndex with 40 entries
	for i := 0; i < 40; i++ {
		buf.metaIndex[int64(i+1)] = &types.InferenceResult{FrameID: int64(i + 1)}
	}

	// Add an entry at frameID=35 → cutoff = 35 - 30 = 5 → remove id < 5
	buf.mu.Lock()
	buf.entries = append(buf.entries, &displayBufferEntry{frameID: 35})
	buf.mu.Unlock()

	buf.purgeStaleMetaIndex()

	buf.mu.Lock()
	defer buf.mu.Unlock()

	// frameID < 5 should be purged
	if _, ok := buf.metaIndex[4]; ok {
		t.Error("frameID 4 should have been purged (cutoff=5)")
	}
	// frameID >= 5 should still exist
	if _, ok := buf.metaIndex[5]; !ok {
		t.Error("frameID 5 should still exist (>= cutoff)")
	}
	if _, ok := buf.metaIndex[6]; !ok {
		t.Error("frameID 6 should still exist (>= cutoff)")
	}
}

// TestFrameDisplayBuffer_PurgeStaleMetaIndex_NoEntries 回归测试（内存泄漏修复）：
// 当无缓冲帧（entries 为空）时，purge 应保留最新的 maxBuffer 条元数据。
// 修复前使用最小 frameID 计算 cutoff，导致删除条件永不成立，metaIndex 无界增长。
func TestFrameDisplayBuffer_PurgeStaleMetaIndex_NoEntries(t *testing.T) {
	buf := NewFrameDisplayBuffer(&FrameDisplayBufferConfig{MaxBuffer: 30})

	// 填充 100 条元数据（无任何缓冲帧），模拟“只推元数据不推帧”场景
	for i := 0; i < 100; i++ {
		buf.metaIndex[int64(i+1)] = &types.InferenceResult{FrameID: int64(i + 1)}
	}

	buf.purgeStaleMetaIndex()

	buf.mu.Lock()
	defer buf.mu.Unlock()

	// 只保留最新的 maxBuffer=30 条（frameID 71..100）
	if len(buf.metaIndex) != 30 {
		t.Fatalf("metaIndex len = %d, want 30 (bounded to maxBuffer)", len(buf.metaIndex))
	}
	// 最旧的 70 条（frameID 1..70）应被清除
	if _, ok := buf.metaIndex[70]; ok {
		t.Error("frameID 70 should have been purged (oldest kept boundary - 1)")
	}
	// 最新的 30 条（frameID 71..100）应保留
	if _, ok := buf.metaIndex[71]; !ok {
		t.Error("frameID 71 should still exist (oldest kept)")
	}
	if _, ok := buf.metaIndex[100]; !ok {
		t.Error("frameID 100 should still exist (newest)")
	}
}

// TestFrameDisplayBuffer_PurgeStaleMetaIndex_NoEntries_SmallIDs 边界：
// 元数据条目数 ≤ maxBuffer 时不执行 purge（顶层 guard 直接返回），不应误删任何条目。
func TestFrameDisplayBuffer_PurgeStaleMetaIndex_NoEntries_SmallIDs(t *testing.T) {
	buf := NewFrameDisplayBuffer(&FrameDisplayBufferConfig{MaxBuffer: 30})

	// 仅 5 条元数据，小于 maxBuffer → 直接返回，不清除
	for i := 0; i < 5; i++ {
		buf.metaIndex[int64(i+1)] = &types.InferenceResult{FrameID: int64(i + 1)}
	}

	buf.purgeStaleMetaIndex()

	buf.mu.Lock()
	defer buf.mu.Unlock()
	if len(buf.metaIndex) != 5 {
		t.Errorf("metaIndex len = %d, want 5 (below maxBuffer, no purge)", len(buf.metaIndex))
	}
}

// TestFrameDisplayBuffer_PurgeStaleMetaIndex_WithEntries_MetaAhead 场景：
// 缓冲帧存在但帧/元数据不匹配（metaIndex 同时包含落后与领先于缓冲帧的元数据）。
// with-entries 分支应以最旧缓冲帧为基准修剪：删除 cutoff 之前的旧元数据，
// 同时保留 cutoff 之后（包括领先于缓冲帧的未来元数据）的条目，供后续帧匹配。
func TestFrameDisplayBuffer_PurgeStaleMetaIndex_WithEntries_MetaAhead(t *testing.T) {
	buf := NewFrameDisplayBuffer(&FrameDisplayBufferConfig{MaxBuffer: 30})

	// 缓冲帧最旧为 frameID 35（帧/元数据不匹配：帧从 35 开始，元数据从 1 开始）
	buf.mu.Lock()
	buf.entries = append(buf.entries,
		&displayBufferEntry{frameID: 35},
		&displayBufferEntry{frameID: 36},
		&displayBufferEntry{frameID: 37},
	)
	buf.mu.Unlock()

	// metaIndex: 落后元数据 (1..4) + 窗口内 (5..40) + 领先未来元数据 (41..45)
	for i := 1; i <= 45; i++ {
		buf.metaIndex[int64(i)] = &types.InferenceResult{FrameID: int64(i)}
	}

	buf.purgeStaleMetaIndex()

	buf.mu.Lock()
	defer buf.mu.Unlock()

	// cutoff = entries[0].frameID(35) - maxBuffer(30) = 5 → 删除 id < 5
	// 应保留 5..45 共 41 条
	if len(buf.metaIndex) != 41 {
		t.Errorf("metaIndex len = %d, want 41 (5..45)", len(buf.metaIndex))
	}
	// 落后于 cutoff 的旧元数据应被清除
	for _, id := range []int64{1, 2, 3, 4} {
		if _, ok := buf.metaIndex[id]; ok {
			t.Errorf("frameID %d should have been purged (cutoff=5)", id)
		}
	}
	// cutoff 边界保留
	if _, ok := buf.metaIndex[5]; !ok {
		t.Error("frameID 5 should still exist (>= cutoff)")
	}
	// 领先于缓冲帧的未来元数据保留（将匹配后续入队的帧）
	for _, id := range []int64{38, 41, 45} {
		if _, ok := buf.metaIndex[id]; !ok {
			t.Errorf("frameID %d (future meta ahead of buffered frames) should still exist", id)
		}
	}
	// 缓冲帧本身不受影响
	if len(buf.entries) != 3 {
		t.Errorf("entries len = %d, want 3 (unchanged)", len(buf.entries))
	}
}

// ==================== mock 类型 ====================

type panicRecoveryPredictor struct {
	panicked chan struct{}
	calls    int32
}

func (p *panicRecoveryPredictor) Predict(_ time.Time, _ image.Rectangle) []*types.Detection {
	return nil
}

func (p *panicRecoveryPredictor) PredictByPTS(_ time.Duration, _ image.Rectangle) []*types.Detection {
	if atomic.AddInt32(&p.calls, 1) == 1 {
		defer close(p.panicked)
		panic("predictor failure")
	}
	return []*types.Detection{{ClassName: "person", Score: 1, Box: image.Rect(0, 0, 4, 4)}}
}

type mockLatencyEstimator struct {
	lagMs float64
}

func (m *mockLatencyEstimator) GetInferenceLagMs() float64 {
	return m.lagMs
}

type mockPredictor struct{}

func (m *mockPredictor) Predict(captureTime time.Time, frameBounds image.Rectangle) []*types.Detection {
	return nil
}

func (m *mockPredictor) PredictByPTS(streamPTS time.Duration, frameBounds image.Rectangle) []*types.Detection {
	return nil
}

func TestFrameDisplayBuffer_DispatchPanicDoesNotStopLoop(t *testing.T) {
	buf := NewFrameDisplayBuffer(&FrameDisplayBufferConfig{
		DisplayDelay: 1 * time.Millisecond,
		MinDelay:     1 * time.Millisecond,
		MaxDelay:     1 * time.Millisecond,
		MaxBuffer:    3,
		OutputSize:   1,
	})
	predictor := &panicRecoveryPredictor{panicked: make(chan struct{})}
	buf.SetOverlayPredictor(predictor)
	buf.metaWaitTimeout = 1 * time.Millisecond
	buf.Start()
	defer buf.Stop()

	buf.PushMetadata(&types.InferenceResult{FrameID: 100})
	buf.PushFrame(1, time.Now(), image.NewRGBA(image.Rect(0, 0, 8, 8)), 0)
	select {
	case <-predictor.panicked:
	case <-time.After(time.Second):
		t.Fatal("first frame did not reach the panic predictor")
	}
	buf.PushFrame(2, time.Now(), image.NewRGBA(image.Rect(0, 0, 8, 8)), 0)

	select {
	case frame := <-buf.Output():
		if frame.FrameID != 2 {
			t.Fatalf("recovered frame ID = %d, want 2", frame.FrameID)
		}
	case <-time.After(time.Second):
		t.Fatal("dispatch loop stopped delivering frames after a panic")
	}
}
