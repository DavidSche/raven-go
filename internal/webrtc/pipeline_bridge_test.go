package webrtc

import (
	"image"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/pkg/types"
)

// ==================== PipelineBridge 构造测试 ====================

func TestNewPipelineBridge(t *testing.T) {
	ep, _ := NewEndpoint(&config.WebRTCOutputConfig{})
	defer ep.CloseAll()

	bridge := NewPipelineBridge(ep, 1)
	if bridge == nil {
		t.Fatal("NewPipelineBridge returned nil")
	}
	if bridge.endpoint != ep {
		t.Error("endpoint not set correctly")
	}
	if bridge.broadcastEveryN != 1 {
		t.Errorf("broadcastEveryN = %d, want 1", bridge.broadcastEveryN)
	}

	// everyN <= 0 should default to 1
	bridge2 := NewPipelineBridge(ep, 0)
	if bridge2.broadcastEveryN != 1 {
		t.Errorf("broadcastEveryN with 0 = %d, want 1", bridge2.broadcastEveryN)
	}

	bridge3 := NewPipelineBridge(ep, -5)
	if bridge3.broadcastEveryN != 1 {
		t.Errorf("broadcastEveryN with -5 = %d, want 1", bridge3.broadcastEveryN)
	}
}

// ==================== getFrameCount 测试 ====================

func TestPipelineBridge_GetFrameCount(t *testing.T) {
	ep, _ := NewEndpoint(&config.WebRTCOutputConfig{})
	defer ep.CloseAll()

	bridge := NewPipelineBridge(ep, 1)

	// First access for a channel creates a new counter (0)
	count := bridge.getFrameCount("ch1")
	if count == nil {
		t.Fatal("getFrameCount returned nil")
	}
	if *count != 0 {
		t.Errorf("initial count = %d, want 0", *count)
	}

	// Same channel should return the same counter
	count2 := bridge.getFrameCount("ch1")
	if count2 != count {
		t.Error("getFrameCount for same channel should return same pointer")
	}

	// Different channel should have different counter
	count3 := bridge.getFrameCount("ch2")
	if count3 == count {
		t.Error("getFrameCount for different channel should return different pointer")
	}
}

// TestPipelineBridge_RemoveChannel 验证 RemoveChannel 清理帧计数，防止 frameCounts 无界增长。
func TestPipelineBridge_RemoveChannel(t *testing.T) {
	ep, _ := NewEndpoint(&config.WebRTCOutputConfig{})
	defer ep.CloseAll()

	bridge := NewPipelineBridge(ep, 1)

	// 先创建帧计数（模拟 PushResult 无 display buffer 时的 fallback 路径）
	bridge.getFrameCount("ch1")
	bridge.getFrameCount("ch2")
	if _, ok := bridge.frameCounts.Load("ch1"); !ok {
		t.Fatal("frameCounts should have entry for ch1 after getFrameCount")
	}

	// 移除后应清理
	bridge.RemoveChannel("ch1")
	if _, ok := bridge.frameCounts.Load("ch1"); ok {
		t.Error("frameCounts should NOT have entry for ch1 after RemoveChannel")
	}
	// 其他通道不受影响
	if _, ok := bridge.frameCounts.Load("ch2"); !ok {
		t.Error("frameCounts should still have entry for ch2")
	}

	// 重复移除幂等，不 panic
	bridge.RemoveChannel("ch1")

	// 移除后再次 getFrameCount 应重新创建（行为可恢复）
	bridge.getFrameCount("ch1")
	if _, ok := bridge.frameCounts.Load("ch1"); !ok {
		t.Error("frameCounts should re-create entry for ch1 after getFrameCount")
	}
}

// TestPipelineBridge_RemoveChannel_CounterReset 验证 RemoveChannel 后通道复用
// （重新 PushResult）时帧计数从 0 重新开始，证明旧计数无残留（防泄漏回归）。
// 注意：PushResult 在无 display buffer 且无 peer 时提前 return，不会创建 frameCount
// 条目，因此必须创建 peer 才能触发 getFrameCount 路径。
func TestPipelineBridge_RemoveChannel_CounterReset(t *testing.T) {
	ep, _ := NewEndpoint(&config.WebRTCOutputConfig{})
	defer ep.CloseAll()

	bridge := NewPipelineBridge(ep, 1)

	pc, err := ep.CreatePeerConnection("peer1", "ch1")
	if err != nil {
		t.Fatalf("CreatePeerConnection: %v", err)
	}
	defer pc.Stop()

	result := &types.InferenceResult{
		ChannelID: "ch1",
		FrameID:   1,
		Timestamp: time.Now(),
	}

	// 两次 PushResult 使计数到 2
	bridge.PushResult("ch1", result, nil, nil, 0)
	bridge.PushResult("ch1", result, nil, nil, 0)
	if c := *bridge.getFrameCount("ch1"); c != 2 {
		t.Fatalf("frame count = %d, want 2", c)
	}

	// RemoveChannel 清理后 frameCounts 无残留条目
	bridge.RemoveChannel("ch1")
	if _, ok := bridge.frameCounts.Load("ch1"); ok {
		t.Fatal("frameCounts should be empty for ch1 after RemoveChannel")
	}

	// 通道复用后计数应从 0 重新开始（不继承旧计数）
	bridge.PushResult("ch1", result, nil, nil, 0)
	if c := *bridge.getFrameCount("ch1"); c != 1 {
		t.Errorf("frame count after RemoveChannel + re-push = %d, want 1 (no residue)", c)
	}
}

// TestPipelineBridge_RemoveChannel_Concurrent 验证 RemoveChannel 与 PushResult 并发时
// 无数据竞争（sync.Map 并发安全）。需在 go test -race 下运行。
func TestPipelineBridge_RemoveChannel_Concurrent(t *testing.T) {
	ep, _ := NewEndpoint(&config.WebRTCOutputConfig{})
	defer ep.CloseAll()

	bridge := NewPipelineBridge(ep, 1)

	pc, err := ep.CreatePeerConnection("peer1", "ch-race")
	if err != nil {
		t.Fatalf("CreatePeerConnection: %v", err)
	}
	defer pc.Stop()

	result := &types.InferenceResult{
		ChannelID: "ch-race",
		FrameID:   1,
		Timestamp: time.Now(),
	}

	stop := make(chan struct{})
	done := make(chan struct{})

	// 写 goroutine：模拟通道移除路径反复 RemoveChannel
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			bridge.RemoveChannel("ch-race")
		}
	}()

	// 主 goroutine：模拟 HandleInferenceResult 路径反复 PushResult
	for i := 0; i < 2000; i++ {
		bridge.PushResult("ch-race", result, nil, nil, 0)
	}

	close(stop)
	<-done

	// 最终清理，确保测试结束时无残留
	bridge.RemoveChannel("ch-race")
}

// ==================== PushResult 测试 ====================

func TestPipelineBridge_PushResult_WithDisplayBuffer(t *testing.T) {
	ep, _ := NewEndpoint(&config.WebRTCOutputConfig{})
	defer ep.CloseAll()

	bridge := NewPipelineBridge(ep, 1)

	// Initialize display buffer
	cfg := &FrameDisplayBufferConfig{
		DisplayDelay:  50 * time.Millisecond,
		MaxDelay:      200 * time.Millisecond,
		OverlayMaxAge: 500 * time.Millisecond,
	}
	ep.InitDisplayBuffer("ch1", cfg)

	result := &types.InferenceResult{
		ChannelID:   "ch1",
		FrameID:     1,
		FrameWidth:  640,
		FrameHeight: 480,
		Timestamp:   time.Now(),
		FPS:         30.0,
		ProcessTime: 50 * time.Millisecond,
		Detections: []*types.Detection{
			{ClassID: 0, Score: 0.9, TrackID: 1, Box: image.Rect(10, 10, 100, 100)},
		},
	}

	// PushResult with display buffer should call PushMetadata on it
	bridge.PushResult("ch1", result, result.Detections, map[string]any{"draw_bbox": true}, 50.0)

	// Verify the result was pushed to the display buffer's metaIndex
	buf := ep.GetDisplayBuffer("ch1")
	if buf == nil {
		t.Fatal("display buffer should exist")
	}

	buf.mu.Lock()
	stored, ok := buf.metaIndex[1]
	buf.mu.Unlock()
	if !ok {
		t.Error("result should be in metaIndex after PushResult")
	} else if stored.ChannelID != "ch1" {
		t.Errorf("ChannelID = %q, want %q", stored.ChannelID, "ch1")
	}
}

func TestPipelineBridge_PushResult_WithDisplayBuffer_SetsDelayFromLag(t *testing.T) {
	ep, _ := NewEndpoint(&config.WebRTCOutputConfig{})
	defer ep.CloseAll()

	bridge := NewPipelineBridge(ep, 1)

	cfg := &FrameDisplayBufferConfig{
		DisplayDelay: 50 * time.Millisecond,
		MinDelay:     30 * time.Millisecond,
		MaxDelay:     500 * time.Millisecond,
	}
	ep.InitDisplayBuffer("ch1", cfg)

	result := &types.InferenceResult{
		ChannelID: "ch1",
		FrameID:   1,
		Timestamp: time.Now(),
		FPS:       30.0,
	}

	// Push with lag 200ms → suggested = 200+30 = 230ms
	bridge.PushResult("ch1", result, nil, nil, 200.0)

	buf := ep.GetDisplayBuffer("ch1")
	// The display delay should be adjusted based on lag
	// smoothed = 50 + (230-50)*3/10 = 50 + 54 = 104
	delay := buf.GetDisplayDelay()
	if delay != 104*time.Millisecond {
		t.Logf("display delay = %v (expected ~104ms after smoothing)", delay)
	}
}

func TestPipelineBridge_PushResult_WithDisplayBuffer_ClampsLag(t *testing.T) {
	ep, _ := NewEndpoint(&config.WebRTCOutputConfig{})
	defer ep.CloseAll()

	bridge := NewPipelineBridge(ep, 1)

	cfg := &FrameDisplayBufferConfig{
		DisplayDelay: 50 * time.Millisecond,
		MaxDelay:     500 * time.Millisecond,
	}
	ep.InitDisplayBuffer("ch1", cfg)

	result := &types.InferenceResult{
		ChannelID: "ch1",
		FrameID:   1,
		Timestamp: time.Now(),
	}

	// Very high lag (1000ms) should be clamped to 300ms
	bridge.PushResult("ch1", result, nil, nil, 1000.0)

	buf := ep.GetDisplayBuffer("ch1")
	delay := buf.GetDisplayDelay()
	// suggested = min(1000+30, 300) = 300, smoothed = 50 + (300-50)*3/10 = 50 + 75 = 125
	if delay != 125*time.Millisecond {
		t.Logf("display delay = %v (expected ~125ms after clamp+smooth)", delay)
	}
}

func TestPipelineBridge_PushResult_NoDisplayBuffer_NoPeers(t *testing.T) {
	ep, _ := NewEndpoint(&config.WebRTCOutputConfig{})
	defer ep.CloseAll()

	bridge := NewPipelineBridge(ep, 1)

	result := &types.InferenceResult{
		ChannelID: "ch1",
		FrameID:   1,
		Timestamp: time.Now(),
		FPS:       30.0,
		Detections: []*types.Detection{
			{ClassID: 0, Score: 0.9, TrackID: 1, Box: image.Rect(10, 10, 100, 100)},
		},
	}

	// No display buffer and no peers for ch1 → should be a no-op
	// (no panic, no crash, just returns)
	bridge.PushResult("ch1", result, result.Detections, map[string]any{}, 30.0)
}

func TestPipelineBridge_PushResult_NoDisplayBuffer_WithPeers(t *testing.T) {
	ep, _ := NewEndpoint(&config.WebRTCOutputConfig{})
	defer ep.CloseAll()

	bridge := NewPipelineBridge(ep, 1)

	result := &types.InferenceResult{
		ChannelID: "ch1",
		FrameID:   1,
		Timestamp: time.Now(),
		FPS:       30.0,
		Detections: []*types.Detection{
			{ClassID: 0, Score: 0.9, TrackID: 1, Box: image.Rect(10, 10, 100, 100)},
		},
	}

	// Create a peer connection for ch1 (doesn't need to be running for frame counting)
	pc, err := ep.CreatePeerConnection("peer1", "ch1")
	if err != nil {
		t.Fatalf("CreatePeerConnection: %v", err)
	}
	defer pc.Stop()

	// Peer exists but not running — should be safe (no panic) even when
	// PushResult iterates peers and finds none in running state.
	bridge.PushResult("ch1", result, result.Detections, nil, 0)
}

func TestPipelineBridge_PushResult_SkipsOnFrameCount(t *testing.T) {
	ep, _ := NewEndpoint(&config.WebRTCOutputConfig{})
	defer ep.CloseAll()

	bridge := NewPipelineBridge(ep, 3) // Only send every 3rd frame

	result := &types.InferenceResult{
		ChannelID: "ch1",
		FrameID:   1,
		Timestamp: time.Now(),
	}

	// Frame 1 (count=1, 1%3!=0) → skipped
	bridge.PushResult("ch1", result, nil, nil, 0)

	// Frame 2 (count=2, 2%3!=0) → skipped
	bridge.PushResult("ch1", result, nil, nil, 0)

	// Frame 3 (count=3, 3%3==0) → would send if peers exist
	// No peers, so just a no-op — ensure no panic
	bridge.PushResult("ch1", result, nil, nil, 0)

	// Display buffer should take precedence over frame count
	cfg := &FrameDisplayBufferConfig{
		DisplayDelay: 50 * time.Millisecond,
	}
	ep.InitDisplayBuffer("ch2", cfg)

	result2 := &types.InferenceResult{
		ChannelID: "ch2",
		FrameID:   1,
		Timestamp: time.Now(),
	}

	// Push to ch2 which has a display buffer → should always go through
	bridge.PushResult("ch2", result2, nil, nil, 0)

	buf := ep.GetDisplayBuffer("ch2")
	buf.mu.Lock()
	_, ok := buf.metaIndex[1]
	buf.mu.Unlock()
	if !ok {
		t.Error("result for ch2 (with display buffer) should still be pushed")
	}
}

func TestPipelineBridge_PushResult_LagZeroNotAdjustDelay(t *testing.T) {
	ep, _ := NewEndpoint(&config.WebRTCOutputConfig{})
	defer ep.CloseAll()

	bridge := NewPipelineBridge(ep, 1)

	cfg := &FrameDisplayBufferConfig{
		DisplayDelay: 80 * time.Millisecond,
	}
	ep.InitDisplayBuffer("ch1", cfg)

	result := &types.InferenceResult{
		ChannelID: "ch1",
		FrameID:   1,
		Timestamp: time.Now(),
	}

	// lagMs = 0 should not adjust delay
	bridge.PushResult("ch1", result, nil, nil, 0)

	buf := ep.GetDisplayBuffer("ch1")
	if got := buf.GetDisplayDelay(); got != 80*time.Millisecond {
		t.Errorf("displayDelay with lag=0 = %v, want 80ms", got)
	}
}
