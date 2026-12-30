package webrtc

import (
	"testing"

	"github.com/pion/webrtc/v4"

	"github.com/DavidSche/raven-go/internal/config"
)

func TestEndpoint_CloseAll_CancelsLifecycleContext(t *testing.T) {
	endpoint, err := NewEndpoint(&config.WebRTCOutputConfig{})
	if err != nil {
		t.Fatalf("NewEndpoint: %v", err)
	}

	endpoint.CloseAll()

	if endpoint.ctx.Err() == nil {
		t.Fatal("CloseAll should cancel the endpoint lifecycle context")
	}
}

func TestEndpoint_StopLostPeerConnection_DoesNotStopReplacement(t *testing.T) {
	endpoint, err := NewEndpoint(&config.WebRTCOutputConfig{})
	if err != nil {
		t.Fatalf("NewEndpoint: %v", err)
	}
	defer endpoint.CloseAll()

	lost, err := endpoint.CreatePeerConnection("peer1", "ch1")
	if err != nil {
		t.Fatalf("CreatePeerConnection lost: %v", err)
	}
	lost.Stop()

	replacement, err := endpoint.CreatePeerConnection("peer1", "ch1")
	if err != nil {
		t.Fatalf("CreatePeerConnection replacement: %v", err)
	}

	if endpoint.stopLostPeerConnection(lost) {
		t.Fatal("cleanup for a replaced peer should not remove the current peer")
	}
	if current, exists := endpoint.GetPeerConnection("peer1"); !exists || current != replacement {
		t.Fatalf("replacement peer was not preserved: exists=%v same=%v", exists, current == replacement)
	}
	if state := replacement.Connection.ConnectionState(); state != webrtc.PeerConnectionStateNew {
		t.Fatalf("replacement connection state = %s, want %s", state, webrtc.PeerConnectionStateNew)
	}

	replacement.Connection = nil
	if !endpoint.stopLostPeerConnection(replacement) {
		t.Fatal("cleanup for the current lost peer should remove it")
	}
	if _, exists := endpoint.GetPeerConnection("peer1"); exists {
		t.Fatal("current lost peer should be removed after cleanup")
	}
}
