// Package webrtc provides WebRTC peer connection management.
//
// track.go 已删除：VideoTrack / FrameEncoder / FrameBroadcaster 为死代码，
// 生产代码中零引用（真正的 Peer 使用 pion/webrtc.TrackLocalStaticSample，
// 见 endpoint_peer.go:22、endpoint.go:259）。FrameEncoder.Encode 永远返回
// "not implemented"。track_test.go 中的相关测试也已移除。
package webrtc
