package api

// ============================================================================
// Q6-T05 webrtc_handler.go 契约测试（0% → 定向收口）
//
// Oracle（HTTP 可见契约，非实现细节）：
//   - HandleOffer：非法 JSON → 400 INVALID_REQUEST；合法 JSON + 非法 SDP →
//     500 WEBRTC_ERROR（pion SetRemoteDescription 失败路径）
//   - HandleICECandidate：未知 peer → 404 NOT_FOUND
//   - CloseWebRTC：未知 peer → 404 NOT_FOUND；已创建 peer → 200 connection closed
//   - HandleWebRTCOffer（channelId 路径）：非法 JSON → 400；非法 SDP → 500
//   - GetWebSocketStats：wsSubscriber 为 nil → 200 {"enabled": false}
//   - HandleWebSocketEvents：wsSubscriber 为 nil → 503 SERVICE_UNAVAILABLE
// ============================================================================

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/DavidSche/raven-go/internal/config"
	internalwebrtc "github.com/DavidSche/raven-go/internal/webrtc"
)

// ─── 测试装配 ────────────────────────────────────────────────────────────────

// newWebRTCHandlerFixture 构造仅装配 webrtc 端点的 Handler 与路由。
// webrtc 端点走 NewEndpoint 轻量路径（与 route_contract_matrix_test 一致），
// pion PeerConnection 创建/描述符校验均为纯内存操作，无需网络与 ffmpeg 二进制。
func newWebRTCHandlerFixture(t *testing.T) (*gin.Engine, *internalwebrtc.Endpoint) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	ep, err := internalwebrtc.NewEndpoint(&config.WebRTCOutputConfig{})
	if err != nil {
		t.Fatalf("new webrtc endpoint: %v", err)
	}
	t.Cleanup(func() { ep.CloseAll() })

	cfg := &config.Config{Server: config.ServerConfig{Mode: gin.TestMode}}
	h := NewHandler(cfg, nil, nil, ep, nil, nil, nil)

	router := gin.New()
	webrtcGroup := router.Group("/api/v1/webrtc")
	webrtcGroup.POST("/offer", h.HandleOffer)
	webrtcGroup.POST("/ice", h.HandleICECandidate)
	webrtcGroup.DELETE("/close/:peer_id", h.CloseWebRTC)
	router.POST("/webrtc/offer/:channelId", h.HandleWebRTCOffer)
	router.GET("/api/v1/ws/stats", h.GetWebSocketStats)
	router.GET("/api/v1/ws/events", h.HandleWebSocketEvents)
	return router, ep
}

func doWebRTCRequest(t *testing.T, router *gin.Engine, method, path string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	var req *http.Request
	if body != nil {
		req = httptest.NewRequest(method, path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	} else {
		req = httptest.NewRequest(method, path, nil)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

// assertAPIError 校验统一错误信封 {"success":false,"error":{"code":...}}。
func assertAPIError(t *testing.T, w *httptest.ResponseRecorder, wantStatus int, wantCode string) {
	t.Helper()
	if w.Code != wantStatus {
		t.Fatalf("status = %d, want %d (body: %s)", w.Code, wantStatus, w.Body.String())
	}
	var env struct {
		Success bool `json:"success"`
		Error   *struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode envelope: %v (body: %s)", err, w.Body.String())
	}
	if env.Success {
		t.Errorf("success = true, want false")
	}
	if env.Error == nil || env.Error.Code != wantCode {
		t.Errorf("error.code = %+v, want %q", env.Error, wantCode)
	}
}

// ─── HandleOffer / HandleWebRTCOffer ─────────────────────────────────────────

func TestWebRTCHandleOfferInvalidJSON(t *testing.T) {
	router, _ := newWebRTCHandlerFixture(t)

	w := doWebRTCRequest(t, router, http.MethodPost, "/api/v1/webrtc/offer", []byte(`{not-json`))
	assertAPIError(t, w, http.StatusBadRequest, "INVALID_REQUEST")
}

func TestWebRTCHandleOfferInvalidSDP(t *testing.T) {
	router, _ := newWebRTCHandlerFixture(t)

	body, _ := json.Marshal(map[string]any{
		"peer_id":    "peer-bad-sdp",
		"channel_id": "ch-webrtc",
		"sdp":        "v=0\r\nthis is not a valid sdp\r\n",
		"type":       "offer",
	})
	w := doWebRTCRequest(t, router, http.MethodPost, "/api/v1/webrtc/offer", body)
	assertAPIError(t, w, http.StatusInternalServerError, "WEBRTC_ERROR")
}

func TestWebRTCHandleChannelOfferInvalidJSON(t *testing.T) {
	router, _ := newWebRTCHandlerFixture(t)

	w := doWebRTCRequest(t, router, http.MethodPost, "/webrtc/offer/ch-webrtc", []byte(`nope`))
	assertAPIError(t, w, http.StatusBadRequest, "INVALID_REQUEST")
}

func TestWebRTCHandleChannelOfferInvalidSDP(t *testing.T) {
	router, _ := newWebRTCHandlerFixture(t)

	body, _ := json.Marshal(map[string]any{
		"sdp":  "broken-sdp",
		"type": "offer",
	})
	w := doWebRTCRequest(t, router, http.MethodPost, "/webrtc/offer/ch-webrtc", body)
	assertAPIError(t, w, http.StatusInternalServerError, "WEBRTC_ERROR")
}

// ─── HandleICECandidate / CloseWebRTC ────────────────────────────────────────

func TestWebRTCHandleICECandidateUnknownPeer(t *testing.T) {
	router, _ := newWebRTCHandlerFixture(t)

	body, _ := json.Marshal(map[string]any{
		"peer_id":   "peer-not-exists",
		"candidate": "candidate:1 1 udp 2130706431 192.168.1.4 5000 typ host",
	})
	w := doWebRTCRequest(t, router, http.MethodPost, "/api/v1/webrtc/ice", body)
	assertAPIError(t, w, http.StatusNotFound, "NOT_FOUND")
}

func TestWebRTCHandleICECandidateInvalidJSON(t *testing.T) {
	router, _ := newWebRTCHandlerFixture(t)

	w := doWebRTCRequest(t, router, http.MethodPost, "/api/v1/webrtc/ice", []byte(`[`))
	assertAPIError(t, w, http.StatusBadRequest, "INVALID_REQUEST")
}

func TestWebRTCCloseUnknownPeer(t *testing.T) {
	router, _ := newWebRTCHandlerFixture(t)

	w := doWebRTCRequest(t, router, http.MethodDelete, "/api/v1/webrtc/close/peer-ghost", nil)
	assertAPIError(t, w, http.StatusNotFound, "NOT_FOUND")
}

func TestWebRTCCloseCreatedPeer(t *testing.T) {
	router, ep := newWebRTCHandlerFixture(t)

	if _, err := ep.CreatePeerConnection("peer-close-me", "ch-close"); err != nil {
		t.Fatalf("create peer connection: %v", err)
	}

	w := doWebRTCRequest(t, router, http.MethodDelete, "/api/v1/webrtc/close/peer-close-me", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", w.Code, w.Body.String())
	}
	var env struct {
		Success bool `json:"success"`
		Data    struct {
			Message string `json:"message"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !env.Success || env.Data.Message != "connection closed" {
		t.Errorf("data.message = %q, want %q", env.Data.Message, "connection closed")
	}

	// 关闭后再次关闭 → 404（终态语义）
	w2 := doWebRTCRequest(t, router, http.MethodDelete, "/api/v1/webrtc/close/peer-close-me", nil)
	assertAPIError(t, w2, http.StatusNotFound, "NOT_FOUND")
}

// ─── WebSocket stats / events（nil subscriber 分支）──────────────────────────

func TestWebRTCGetWebSocketStatsWithoutSubscriber(t *testing.T) {
	router, _ := newWebRTCHandlerFixture(t)

	w := doWebRTCRequest(t, router, http.MethodGet, "/api/v1/ws/stats", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	var env struct {
		Success bool `json:"success"`
		Data    struct {
			Enabled bool `json:"enabled"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !env.Success || env.Data.Enabled {
		t.Errorf("stats without subscriber: success=%v enabled=%v, want true/false", env.Success, env.Data.Enabled)
	}
}

func TestWebRTCHandleWebSocketEventsWithoutSubscriber(t *testing.T) {
	router, _ := newWebRTCHandlerFixture(t)

	w := doWebRTCRequest(t, router, http.MethodGet, "/api/v1/ws/events", nil)
	assertAPIError(t, w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE")
}
