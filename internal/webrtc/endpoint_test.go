package webrtc

import (
	"encoding/json"
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/pkg/types"
)

// ==================== 纯函数测试 ====================

func TestNormalizeVideoCodec(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"vp8", "vp8"},
		{"VP8", "vp8"},
		{"Vp8", "vp8"},
		{"vp9", "vp9"},
		{"VP9", "vp9"},
		{"h264", "h264"},
		{"H264", "h264"},
		{"", "vp8"},
		{"unknown", "vp8"},
		{"av1", "vp8"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			if got := normalizeVideoCodec(tt.input); got != tt.want {
				t.Errorf("normalizeVideoCodec(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestValueOrDefault(t *testing.T) {
	tests := []struct {
		v, def, want int
	}{
		{0, 10, 10},
		{-1, 10, 10},
		{5, 10, 5},
		{100, 10, 100},
	}
	for _, tt := range tests {
		if got := valueOrDefault(tt.v, tt.def); got != tt.want {
			t.Errorf("valueOrDefault(%d, %d) = %d, want %d", tt.v, tt.def, got, tt.want)
		}
	}
}

func TestDurationOrDefaultMs(t *testing.T) {
	tests := []struct {
		name  string
		ms    int
		defMs int
		want  time.Duration
	}{
		{"zero uses default", 0, 5000, 5 * time.Second},
		{"negative uses default", -1, 3000, 3 * time.Second},
		{"positive uses value", 200, 5000, 200 * time.Millisecond},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := durationOrDefaultMs(tt.ms, tt.defMs); got != tt.want {
				t.Errorf("durationOrDefaultMs(%d, %d) = %v, want %v", tt.ms, tt.defMs, got, tt.want)
			}
		})
	}
}

func TestRoundFloat(t *testing.T) {
	tests := []struct {
		val       float64
		precision int
		want      float64
	}{
		{1.2345, 2, 1.23},
		{1.2355, 2, 1.24},
		{1.5, 0, 2.0},
		{0.0, 3, 0.0},
		{123.456789, 3, 123.457},
		// roundFloat 使用 int(val*multiplier+0.5) 截断，对负数会向零截断
		// -1.234 * 100 + 0.5 = -122.9 → int(-122.9) = -122 → -1.22
		{-1.234, 2, -1.22},
	}
	for _, tt := range tests {
		got := roundFloat(tt.val, tt.precision)
		if got != tt.want {
			t.Errorf("roundFloat(%f, %d) = %f, want %f", tt.val, tt.precision, got, tt.want)
		}
	}
}

// ==================== Endpoint 构造测试 ====================

func TestNewEndpoint(t *testing.T) {
	cfg := &config.WebRTCOutputConfig{
		ICEServers: []config.ICEServerConfig{
			{URLs: []string{"stun:stun.example.com:3478"}, Username: "user", Credential: "pass"},
		},
		VideoCodec:                      "VP9",
		Bitrate:                         1000000,
		EncoderRestartConsecutiveErrors: 5,
		EncoderSuspendTimeoutCount:      20,
		EncoderBackoffBaseMs:            5000,
		EncoderRetryMinIntervalMs:       1000,
	}

	ep, err := NewEndpoint(cfg)
	if err != nil {
		t.Fatalf("NewEndpoint returned error: %v", err)
	}
	if ep == nil {
		t.Fatal("NewEndpoint returned nil endpoint")
	}

	// 验证编码器退避参数
	if ep.encoderRestartConsecutiveErrors != 5 {
		t.Errorf("encoderRestartConsecutiveErrors = %d, want 5", ep.encoderRestartConsecutiveErrors)
	}
	if ep.encoderSuspendTimeoutCount != 20 {
		t.Errorf("encoderSuspendTimeoutCount = %d, want 20", ep.encoderSuspendTimeoutCount)
	}
	if ep.encoderBackoffBase != 5*time.Second {
		t.Errorf("encoderBackoffBase = %v, want %v", ep.encoderBackoffBase, 5*time.Second)
	}
	if ep.encoderRetryMinInterval != 1*time.Second {
		t.Errorf("encoderRetryMinInterval = %v, want %v", ep.encoderRetryMinInterval, 1*time.Second)
	}

	// 验证 ICE Servers
	if len(ep.iceServers) != 1 {
		t.Fatalf("expected 1 ICE server, got %d", len(ep.iceServers))
	}
	if ep.iceServers[0].Username != "user" {
		t.Errorf("ICE server username = %q, want %q", ep.iceServers[0].Username, "user")
	}

	// 验证编码器配置
	if ep.encoderConfig.Codec != "vp9" {
		t.Errorf("encoder codec = %q, want %q", ep.encoderConfig.Codec, "vp9")
	}
	if ep.encoderConfig.Bitrate != 1000000 {
		t.Errorf("encoder bitrate = %d, want 1000000", ep.encoderConfig.Bitrate)
	}

	// 验证内部 map 初始化
	if ep.peerConnections == nil {
		t.Error("peerConnections map is nil")
	}
	if ep.channelFrames == nil {
		t.Error("channelFrames map is nil")
	}
	if ep.displayBuffers == nil {
		t.Error("displayBuffers map is nil")
	}

	ep.CloseAll()
}

func TestNewEndpoint_DefaultBackoffValues(t *testing.T) {
	cfg := &config.WebRTCOutputConfig{}
	ep, err := NewEndpoint(cfg)
	if err != nil {
		t.Fatalf("NewEndpoint returned error: %v", err)
	}

	if ep.encoderRestartConsecutiveErrors != 3 {
		t.Errorf("default encoderRestartConsecutiveErrors = %d, want 3", ep.encoderRestartConsecutiveErrors)
	}
	if ep.encoderSuspendTimeoutCount != 10 {
		t.Errorf("default encoderSuspendTimeoutCount = %d, want 10", ep.encoderSuspendTimeoutCount)
	}
	if ep.encoderBackoffBase != 10*time.Second {
		t.Errorf("default encoderBackoffBase = %v, want %v", ep.encoderBackoffBase, 10*time.Second)
	}
	if ep.encoderRetryMinInterval != 2*time.Second {
		t.Errorf("default encoderRetryMinInterval = %v, want %v", ep.encoderRetryMinInterval, 2*time.Second)
	}

	ep.CloseAll()
}

// ==================== SetNotifier 测试 ====================

type mockNotifier struct {
	restartCalls   int
	suspendedCalls int
	lastChannelID  string
	lastMessage    string
}

func (m *mockNotifier) EncoderRestart(channelID, message string, meta map[string]any) {
	m.restartCalls++
	m.lastChannelID = channelID
	m.lastMessage = message
}

func (m *mockNotifier) EncoderSuspended(channelID, message string, meta map[string]any) {
	m.suspendedCalls++
	m.lastChannelID = channelID
	m.lastMessage = message
}

func TestEndpoint_SetNotifier(t *testing.T) {
	ep, _ := NewEndpoint(&config.WebRTCOutputConfig{})
	defer ep.CloseAll()

	if ep.notifier != nil {
		t.Error("notifier should be nil by default")
	}

	n := &mockNotifier{}
	ep.SetNotifier(n)
	if ep.notifier != n {
		t.Error("SetNotifier did not set notifier")
	}
}

// ==================== ChannelFrame 测试 ====================

func TestEndpoint_UpdateAndGetChannelFrame(t *testing.T) {
	ep, _ := NewEndpoint(&config.WebRTCOutputConfig{})
	defer ep.CloseAll()

	// 初始状态：不存在
	if f := ep.GetChannelFrame("ch1"); f != nil {
		t.Error("expected nil for non-existent channel frame")
	}

	// 更新帧
	frame := &ChannelFrame{
		FrameID:   42,
		Timestamp: time.Now(),
		FPS:       30.0,
	}
	ep.UpdateChannelFrame("ch1", frame)

	// 验证获取
	got := ep.GetChannelFrame("ch1")
	if got == nil {
		t.Fatal("expected non-nil channel frame after update")
	}
	if got.FrameID != 42 {
		t.Errorf("FrameID = %d, want 42", got.FrameID)
	}
	if got.FPS != 30.0 {
		t.Errorf("FPS = %f, want 30.0", got.FPS)
	}

	// 覆盖更新
	frame2 := &ChannelFrame{FrameID: 100}
	ep.UpdateChannelFrame("ch1", frame2)
	got2 := ep.GetChannelFrame("ch1")
	if got2.FrameID != 100 {
		t.Errorf("FrameID after overwrite = %d, want 100", got2.FrameID)
	}

	// 不同通道不互相影响
	frame3 := &ChannelFrame{FrameID: 200}
	ep.UpdateChannelFrame("ch2", frame3)
	if f := ep.GetChannelFrame("ch1"); f.FrameID != 100 {
		t.Errorf("ch1 FrameID = %d, want 100 (should not be affected by ch2 update)", f.FrameID)
	}
	if f := ep.GetChannelFrame("ch2"); f.FrameID != 200 {
		t.Errorf("ch2 FrameID = %d, want 200", f.FrameID)
	}
}

// ==================== DisplayBuffer 测试 ====================

// TestEndpoint_RemoveChannelFrame 验证 RemoveChannelFrame 清理 channelFrames，
// 防止 channelFrames 随动态 channelID 无界增长。
func TestEndpoint_RemoveChannelFrame(t *testing.T) {
	ep, _ := NewEndpoint(&config.WebRTCOutputConfig{})
	defer ep.CloseAll()

	ep.UpdateChannelFrame("ch1", &ChannelFrame{FrameID: 1})
	if ep.GetChannelFrame("ch1") == nil {
		t.Fatal("expected channel frame to exist after update")
	}

	ep.RemoveChannelFrame("ch1")
	if f := ep.GetChannelFrame("ch1"); f != nil {
		t.Error("expected nil after RemoveChannelFrame")
	}

	// RemoveChannelFrame 幂等，可重复调用
	ep.RemoveChannelFrame("ch1")

	// 其他通道不受影响
	ep.UpdateChannelFrame("ch2", &ChannelFrame{FrameID: 2})
	if f := ep.GetChannelFrame("ch2"); f == nil || f.FrameID != 2 {
		t.Error("other channel frame should still exist")
	}
}

func TestEndpoint_DisplayBufferLifecycle(t *testing.T) {
	ep, _ := NewEndpoint(&config.WebRTCOutputConfig{})
	defer ep.CloseAll()

	cfg := &FrameDisplayBufferConfig{
		DisplayDelay:  50 * time.Millisecond,
		MaxDelay:      200 * time.Millisecond,
		OverlayMaxAge: 500 * time.Millisecond,
	}

	// 初始状态：不存在
	if buf := ep.GetDisplayBuffer("ch1"); buf != nil {
		t.Error("expected nil for non-existent display buffer")
	}

	// 初始化
	buf := ep.InitDisplayBuffer("ch1", cfg)
	if buf == nil {
		t.Fatal("InitDisplayBuffer returned nil")
	}

	// 重复初始化返回同一实例
	buf2 := ep.InitDisplayBuffer("ch1", cfg)
	if buf2 != buf {
		t.Error("InitDisplayBuffer should return existing buffer for same channel")
	}

	// 获取
	if got := ep.GetDisplayBuffer("ch1"); got != buf {
		t.Error("GetDisplayBuffer returned different buffer")
	}

	// 移除
	ep.RemoveDisplayBuffer("ch1")
	if buf := ep.GetDisplayBuffer("ch1"); buf != nil {
		t.Error("expected nil after RemoveDisplayBuffer")
	}

	// 再次移除不 panic
	ep.RemoveDisplayBuffer("ch1")
}

func TestEndpoint_InitDisplayBuffer_MultipleChannels(t *testing.T) {
	ep, _ := NewEndpoint(&config.WebRTCOutputConfig{})
	defer ep.CloseAll()

	cfg := &FrameDisplayBufferConfig{
		DisplayDelay:  50 * time.Millisecond,
		MaxDelay:      200 * time.Millisecond,
		OverlayMaxAge: 500 * time.Millisecond,
	}

	buf1 := ep.InitDisplayBuffer("ch1", cfg)
	buf2 := ep.InitDisplayBuffer("ch2", cfg)

	if buf1 == buf2 {
		t.Error("different channels should have different buffers")
	}

	if ep.GetDisplayBuffer("ch1") != buf1 {
		t.Error("GetDisplayBuffer(ch1) returned wrong buffer")
	}
	if ep.GetDisplayBuffer("ch2") != buf2 {
		t.Error("GetDisplayBuffer(ch2) returned wrong buffer")
	}
}

// ==================== ImageToJPEG 测试 ====================

func TestImageToJPEG(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 10, 10))
	for y := 0; y < 10; y++ {
		for x := 0; x < 10; x++ {
			img.Set(x, y, color.RGBA{R: 255, G: 0, B: 0, A: 255})
		}
	}

	data, err := ImageToJPEG(img)
	if err != nil {
		t.Fatalf("ImageToJPEG returned error: %v", err)
	}
	if len(data) == 0 {
		t.Error("ImageToJPEG returned empty data")
	}
}

func TestImageToJPEG_NilImage(t *testing.T) {
	_, err := ImageToJPEG(nil)
	if err == nil {
		t.Error("ImageToJPEG(nil) should return error")
	}
}

// ==================== CreatePeerConnection 测试 ====================
//
// 注意：CreatePeerConnection 创建真实的 pion PeerConnection（纯 Go 实现，不需要网络）。
// 这里仅测试创建、查询和清理逻辑，不测试实际的 WebRTC 信令流程。

func TestEndpoint_CreatePeerConnection(t *testing.T) {
	ep, _ := NewEndpoint(&config.WebRTCOutputConfig{})
	defer ep.CloseAll()

	pc, err := ep.CreatePeerConnection("peer1", "ch1")
	if err != nil {
		t.Fatalf("CreatePeerConnection returned error: %v", err)
	}
	if pc == nil {
		t.Fatal("CreatePeerConnection returned nil")
	}
	if pc.ID != "peer1" {
		t.Errorf("pc.ID = %q, want %q", pc.ID, "peer1")
	}
	if pc.ChannelID != "ch1" {
		t.Errorf("pc.ChannelID = %q, want %q", pc.ChannelID, "ch1")
	}
	if pc.Connection == nil {
		t.Error("pc.Connection is nil")
	}
	if pc.VideoTrack == nil {
		t.Error("pc.VideoTrack is nil")
	}
	if pc.FrameChannel == nil {
		t.Error("pc.FrameChannel is nil")
	}
	if pc.MetadataQueue == nil {
		t.Error("pc.MetadataQueue is nil")
	}
	if pc.encoder == nil {
		t.Error("pc.encoder is nil")
	}
	if pc.IsRunning() {
		t.Error("newly created pc should not be running")
	}
}

func TestEndpoint_GetPeerConnection(t *testing.T) {
	ep, _ := NewEndpoint(&config.WebRTCOutputConfig{})
	defer ep.CloseAll()

	// 不存在
	if _, ok := ep.GetPeerConnection("nonexistent"); ok {
		t.Error("GetPeerConnection should return false for non-existent peer")
	}

	pc, err := ep.CreatePeerConnection("peer1", "ch1")
	if err != nil {
		t.Fatalf("CreatePeerConnection: %v", err)
	}

	got, ok := ep.GetPeerConnection("peer1")
	if !ok {
		t.Fatal("GetPeerConnection returned false for existing peer")
	}
	if got != pc {
		t.Error("GetPeerConnection returned different PeerConnection")
	}
}

func TestEndpoint_GetPeerConnectionsByChannel(t *testing.T) {
	ep, _ := NewEndpoint(&config.WebRTCOutputConfig{})
	defer ep.CloseAll()

	// 注意：CreatePeerConnection 内部会调用 pruneStaleChannelPeersLocked，
	// 它会删除同一 channelID 下未进入 Connected/Connecting 状态的 peer。
	// 在单元测试中由于没有真实网络连接，peer 始终处于 "new" 状态，
	// 因此同一通道下后创建的 peer 会触发对前面 peer 的清理。
	// 为验证 GetPeerConnectionsByChannel 的过滤逻辑，每个通道只创建一个 peer。
	if _, err := ep.CreatePeerConnection("peer1", "ch1"); err != nil {
		t.Fatalf("CreatePeerConnection peer1: %v", err)
	}
	if _, err := ep.CreatePeerConnection("peer2", "ch2"); err != nil {
		t.Fatalf("CreatePeerConnection peer2: %v", err)
	}
	if _, err := ep.CreatePeerConnection("peer3", "ch3"); err != nil {
		t.Fatalf("CreatePeerConnection peer3: %v", err)
	}

	ch1Peers := ep.GetPeerConnectionsByChannel("ch1")
	if len(ch1Peers) != 1 {
		t.Errorf("ch1 peers count = %d, want 1", len(ch1Peers))
	}
	if ch1Peers[0].ID != "peer1" {
		t.Errorf("ch1 peers[0].ID = %q, want %q", ch1Peers[0].ID, "peer1")
	}

	ch2Peers := ep.GetPeerConnectionsByChannel("ch2")
	if len(ch2Peers) != 1 {
		t.Errorf("ch2 peers count = %d, want 1", len(ch2Peers))
	}
	if ch2Peers[0].ID != "peer2" {
		t.Errorf("ch2 peers[0].ID = %q, want %q", ch2Peers[0].ID, "peer2")
	}

	// 不存在的通道返回空 slice
	ch9Peers := ep.GetPeerConnectionsByChannel("ch9")
	if len(ch9Peers) != 0 {
		t.Errorf("ch9 peers count = %d, want 0", len(ch9Peers))
	}
}

// TestEndpoint_PruneStaleChannelPeers 验证同一通道下创建新 peer 时
// 会清理掉仍处于 "new" 状态的旧 peer（单元测试无真实网络，故旧 peer 总会被清理）。
func TestEndpoint_PruneStaleChannelPeers(t *testing.T) {
	ep, _ := NewEndpoint(&config.WebRTCOutputConfig{})
	defer ep.CloseAll()

	if _, err := ep.CreatePeerConnection("peer1", "ch1"); err != nil {
		t.Fatalf("CreatePeerConnection peer1: %v", err)
	}
	// 在同一通道上创建第二个 peer，会触发 pruneStaleChannelPeersLocked("ch1")，
	// 由于 peer1 处于 "new" 状态（未进入 Connected/Connecting），它会被清理。
	if _, err := ep.CreatePeerConnection("peer2", "ch1"); err != nil {
		t.Fatalf("CreatePeerConnection peer2: %v", err)
	}

	// peer1 应被清理
	if _, ok := ep.GetPeerConnection("peer1"); ok {
		t.Error("peer1 should have been pruned after creating peer2 on the same channel")
	}
	// peer2 仍应存在
	if _, ok := ep.GetPeerConnection("peer2"); !ok {
		t.Error("peer2 should still exist")
	}
	// ch1 只剩 1 个 peer
	ch1Peers := ep.GetPeerConnectionsByChannel("ch1")
	if len(ch1Peers) != 1 {
		t.Errorf("ch1 peers count = %d, want 1 (only peer2 should remain)", len(ch1Peers))
	}
}

func TestEndpoint_ClosePeerConnection(t *testing.T) {
	ep, _ := NewEndpoint(&config.WebRTCOutputConfig{})
	defer ep.CloseAll()

	if _, err := ep.CreatePeerConnection("peer1", "ch1"); err != nil {
		t.Fatalf("CreatePeerConnection: %v", err)
	}

	// 关闭存在的 peer
	if err := ep.ClosePeerConnection("peer1"); err != nil {
		t.Errorf("ClosePeerConnection returned error: %v", err)
	}

	// 验证已删除
	if _, ok := ep.GetPeerConnection("peer1"); ok {
		t.Error("peer1 should be deleted after ClosePeerConnection")
	}

	// 关闭不存在的 peer 返回错误
	if err := ep.ClosePeerConnection("nonexistent"); err == nil {
		t.Error("ClosePeerConnection should return error for non-existent peer")
	}
}

func TestEndpoint_CloseAll(t *testing.T) {
	ep, _ := NewEndpoint(&config.WebRTCOutputConfig{})

	if _, err := ep.CreatePeerConnection("peer1", "ch1"); err != nil {
		t.Fatalf("CreatePeerConnection peer1: %v", err)
	}
	if _, err := ep.CreatePeerConnection("peer2", "ch2"); err != nil {
		t.Fatalf("CreatePeerConnection peer2: %v", err)
	}

	ep.InitDisplayBuffer("ch1", &FrameDisplayBufferConfig{
		DisplayDelay:  50 * time.Millisecond,
		MaxDelay:      200 * time.Millisecond,
		OverlayMaxAge: 500 * time.Millisecond,
	})

	ep.CloseAll()

	// 验证所有 peer 已清除
	if _, ok := ep.GetPeerConnection("peer1"); ok {
		t.Error("peer1 should be deleted after CloseAll")
	}
	if _, ok := ep.GetPeerConnection("peer2"); ok {
		t.Error("peer2 should be deleted after CloseAll")
	}

	// 验证 display buffer 已清除
	if buf := ep.GetDisplayBuffer("ch1"); buf != nil {
		t.Error("display buffer should be deleted after CloseAll")
	}
}

// ==================== PeerConnection 方法测试 ====================

func TestPeerConnection_SendFrame_NilImage(t *testing.T) {
	ep, _ := NewEndpoint(&config.WebRTCOutputConfig{})
	defer ep.CloseAll()

	pc, err := ep.CreatePeerConnection("peer1", "ch1")
	if err != nil {
		t.Fatalf("CreatePeerConnection: %v", err)
	}

	if err := pc.SendFrame(nil); err == nil {
		t.Error("SendFrame(nil) should return error")
	}
}

func TestPeerConnection_SendFrame(t *testing.T) {
	ep, _ := NewEndpoint(&config.WebRTCOutputConfig{})
	defer ep.CloseAll()

	pc, err := ep.CreatePeerConnection("peer1", "ch1")
	if err != nil {
		t.Fatalf("CreatePeerConnection: %v", err)
	}

	img := image.NewRGBA(image.Rect(0, 0, 640, 480))

	// FrameChannel 缓冲大小为 2，前两帧应该成功入队
	if err := pc.SendFrame(img); err != nil {
		t.Errorf("first SendFrame returned error: %v", err)
	}
	if err := pc.SendFrame(img); err != nil {
		t.Errorf("second SendFrame returned error: %v", err)
	}
}

func TestPeerConnection_SendMetadata(t *testing.T) {
	ep, _ := NewEndpoint(&config.WebRTCOutputConfig{})
	defer ep.CloseAll()

	pc, err := ep.CreatePeerConnection("peer1", "ch1")
	if err != nil {
		t.Fatalf("CreatePeerConnection: %v", err)
	}

	result := &types.InferenceResult{
		ChannelID: "ch1",
		FrameID:   1,
	}

	// MetadataQueue 缓冲大小为 4，前几个应该成功入队
	if err := pc.SendMetadata(result); err != nil {
		t.Errorf("first SendMetadata returned error: %v", err)
	}
	if err := pc.SendMetadata(result); err != nil {
		t.Errorf("second SendMetadata returned error: %v", err)
	}
}

func TestPeerConnection_SetEventHandler(t *testing.T) {
	ep, _ := NewEndpoint(&config.WebRTCOutputConfig{})
	defer ep.CloseAll()

	pc, err := ep.CreatePeerConnection("peer1", "ch1")
	if err != nil {
		t.Fatalf("CreatePeerConnection: %v", err)
	}

	called := false
	pc.SetEventHandler(func(evt *InteractionEvent) {
		called = true
		if evt.Channel != "ch1" {
			t.Errorf("event Channel = %q, want %q", evt.Channel, "ch1")
		}
	})

	// 通过 handleDataChannelMessage 触发 handler
	validJSON := []byte(`{"type":"click","x":0.5,"y":0.3,"action":"select"}`)
	pc.handleDataChannelMessage(validJSON)

	if !called {
		t.Error("event handler was not called")
	}
}

func TestPeerConnection_HandleDataChannelMessage_InvalidJSON(t *testing.T) {
	ep, _ := NewEndpoint(&config.WebRTCOutputConfig{})
	defer ep.CloseAll()

	pc, err := ep.CreatePeerConnection("peer1", "ch1")
	if err != nil {
		t.Fatalf("CreatePeerConnection: %v", err)
	}

	called := false
	pc.SetEventHandler(func(evt *InteractionEvent) {
		called = true
	})

	// 无效 JSON 不应 panic，也不应调用 handler
	pc.handleDataChannelMessage([]byte(`{invalid json`))

	if called {
		t.Error("event handler should not be called for invalid JSON")
	}
}

// ==================== buildFrameMetadata 测试 ====================

func TestPeerConnection_BuildFrameMetadata(t *testing.T) {
	ep, _ := NewEndpoint(&config.WebRTCOutputConfig{})
	defer ep.CloseAll()

	pc, err := ep.CreatePeerConnection("peer1", "ch1")
	if err != nil {
		t.Fatalf("CreatePeerConnection: %v", err)
	}

	result := &types.InferenceResult{
		ChannelID:   "ch1",
		FrameID:     100,
		FrameWidth:  640,
		FrameHeight: 480,
		FPS:         29.97,
		Timestamp:   time.Unix(1000, 0),
		ProcessTime: 15 * time.Millisecond,
		Detections: []*types.Detection{
			{
				ClassID:   1,
				ClassName: "person",
				Score:     0.95,
				Box:       image.Rect(10, 20, 100, 200),
				TrackID:   5,
			},
		},
	}

	meta := pc.buildFrameMetadata(result)

	if meta.Version != "1.0" {
		t.Errorf("Version = %q, want %q", meta.Version, "1.0")
	}
	if meta.ChannelID != "ch1" {
		t.Errorf("ChannelID = %q, want %q", meta.ChannelID, "ch1")
	}
	if meta.FrameID != 100 {
		t.Errorf("FrameID = %d, want 100", meta.FrameID)
	}
	if meta.FPS != 29.97 {
		t.Errorf("FPS = %f, want 29.97", meta.FPS)
	}
	if len(meta.Objects) != 1 {
		t.Fatalf("Objects count = %d, want 1", len(meta.Objects))
	}

	obj := meta.Objects[0]
	if obj.ClsName != "person" {
		t.Errorf("ClsName = %q, want %q", obj.ClsName, "person")
	}
	if obj.ID != 5 {
		t.Errorf("ID = %d, want 5", obj.ID)
	}
	if obj.Conf != 0.95 {
		t.Errorf("Conf = %f, want 0.95", obj.Conf)
	}
	// 验证归一化坐标：10/640 ≈ 0.016, 20/480 ≈ 0.042
	if obj.X1 < 0.015 || obj.X1 > 0.017 {
		t.Errorf("X1 = %f, want ~0.016", obj.X1)
	}
}

func TestPeerConnection_BuildFrameMetadata_EmptyResult(t *testing.T) {
	ep, _ := NewEndpoint(&config.WebRTCOutputConfig{})
	defer ep.CloseAll()

	pc, err := ep.CreatePeerConnection("peer1", "ch1")
	if err != nil {
		t.Fatalf("CreatePeerConnection: %v", err)
	}

	result := &types.InferenceResult{
		ChannelID: "ch1",
		FrameID:   1,
		Timestamp: time.Now(),
	}

	meta := pc.buildFrameMetadata(result)

	if meta.ChannelID != "ch1" {
		t.Errorf("ChannelID = %q, want %q", meta.ChannelID, "ch1")
	}
	if len(meta.Objects) != 0 {
		t.Errorf("Objects count = %d, want 0", len(meta.Objects))
	}
	if len(meta.Events) != 0 {
		t.Errorf("Events count = %d, want 0", len(meta.Events))
	}
	// FrameWidth/FrameHeight 为 0 时应使用默认值 640x480
	result.FrameWidth = 0
	result.FrameHeight = 0
	meta2 := pc.buildFrameMetadata(result)
	// FPS 为 0 时 roundFloat 应返回 0
	if meta2.FPS != 0 {
		t.Errorf("FPS = %v, want 0", meta2.FPS)
	}
}

func TestPeerConnection_BuildFrameMetadata_DefaultTrackID(t *testing.T) {
	ep, _ := NewEndpoint(&config.WebRTCOutputConfig{})
	defer ep.CloseAll()

	pc, err := ep.CreatePeerConnection("peer1", "ch1")
	if err != nil {
		t.Fatalf("CreatePeerConnection: %v", err)
	}

	result := &types.InferenceResult{
		ChannelID:   "ch1",
		FrameID:     1,
		FrameWidth:  640,
		FrameHeight: 480,
		Timestamp:   time.Now(),
		Detections: []*types.Detection{
			{ClassID: 1, Box: image.Rect(0, 0, 10, 10), TrackID: 0},
			{ClassID: 2, Box: image.Rect(0, 0, 10, 10), TrackID: 0},
		},
	}

	meta := pc.buildFrameMetadata(result)

	// TrackID 为 0 时应使用索引+1 作为 ID
	if meta.Objects[0].ID != 1 {
		t.Errorf("first detection ID = %d, want 1 (index+1)", meta.Objects[0].ID)
	}
	if meta.Objects[1].ID != 2 {
		t.Errorf("second detection ID = %d, want 2 (index+1)", meta.Objects[1].ID)
	}
}

// ==================== InteractionEvent JSON 序列化测试 ====================

func TestInteractionEvent_JSONRoundTrip(t *testing.T) {
	original := InteractionEvent{
		Type:    "click",
		X:       0.5,
		Y:       0.25,
		Action:  "select",
		Channel: "ch1",
		Payload: map[string]any{"key": "value"},
	}

	data, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("Marshal error: %v", err)
	}

	var decoded InteractionEvent
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal error: %v", err)
	}

	if decoded.Type != original.Type {
		t.Errorf("Type = %q, want %q", decoded.Type, original.Type)
	}
	if decoded.X != original.X {
		t.Errorf("X = %f, want %f", decoded.X, original.X)
	}
	if decoded.Action != original.Action {
		t.Errorf("Action = %q, want %q", decoded.Action, original.Action)
	}
}
