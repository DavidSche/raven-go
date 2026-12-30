package webrtc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"

	"github.com/pion/webrtc/v4"
)

// SetEventHandler 设置交互事件处理器。
func (pc *PeerConnection) SetEventHandler(handler func(*InteractionEvent)) {
	pc.mu.Lock()
	defer pc.mu.Unlock()
	pc.eventHandler = handler
}

// OnICECandidate 注册 ICE Candidate 回调。
func (pc *PeerConnection) OnICECandidate(callback func(candidate *webrtc.ICECandidate)) {
	pc.Connection.OnICECandidate(callback)
}

// OnConnectionStateChange 注册连接状态变化回调。
func (pc *PeerConnection) OnConnectionStateChange(callback func(state webrtc.PeerConnectionState)) {
	pc.Connection.OnConnectionStateChange(callback)
}

// OnDataChannel 注册 DataChannel 回调。
func (pc *PeerConnection) OnDataChannel(callback func(channel *webrtc.DataChannel)) {
	pc.Connection.OnDataChannel(callback)
}

// handleDataChannelMessage 处理来自前端的 DataChannel 交互消息。
func (pc *PeerConnection) handleDataChannelMessage(data []byte) {
	var event InteractionEvent
	if err := json.Unmarshal(data, &event); err != nil {
		pc.log.Warnw("failed to parse data channel message", "error", err)
		return
	}

	event.Channel = pc.ChannelID

	pc.log.Infow("received interaction event",
		"type", event.Type,
		"action", event.Action,
		"x", event.X,
		"y", event.Y,
	)

	pc.mu.Lock()
	handler := pc.eventHandler
	pc.mu.Unlock()

	if handler != nil {
		handler(&event)
	}
}

// ImageToJPEG 将图像编码为 JPEG 字节流。
func ImageToJPEG(img image.Image) ([]byte, error) {
	if img == nil {
		return nil, fmt.Errorf("image is nil")
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		return nil, fmt.Errorf("jpeg encode failed: %w", err)
	}
	return buf.Bytes(), nil
}
