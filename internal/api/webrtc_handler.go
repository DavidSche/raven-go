package api

import (
	internalwebrtc "github.com/DavidSche/raven-go/internal/webrtc"

	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/pion/webrtc/v4"
)

// HandleOffer
// @Accept json
// @Produce json
// @Summary Handle WebRTC offer
// @Tags webrtc
// @Param body body OfferRequest true "SDP offer"
// @Success 200 {object} object
// @Failure 400 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/webrtc/offer [post]
func (h *Handler) HandleOffer(c *gin.Context) {
	var req OfferRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}

	pc, err := h.webrtcEndpoint.CreatePeerConnection(req.PeerID, req.ChannelID)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "WEBRTC_ERROR", err.Error())
		return
	}

	offer := webrtc.SessionDescription{
		SDP:  req.SDP,
		Type: webrtc.NewSDPType(req.Type),
	}

	answer, err := pc.HandleOffer(offer)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "WEBRTC_ERROR", err.Error())
		return
	}

	pc.Start()

	RespondOK(c, OfferResponse{
		SDP:  answer.SDP,
		Type: answer.Type.String(),
	})
}

// HandleICECandidate
// @Accept json
// @Produce json
// @Summary Handle ICE candidate
// @Tags webrtc
// @Param body body ICECandidateRequest true "ICE candidate"
// @Success 200 {object} object
// @Failure 400 {object} APIError
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/webrtc/ice [post]
func (h *Handler) HandleICECandidate(c *gin.Context) {
	var req ICECandidateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}

	pc, exists := h.webrtcEndpoint.GetPeerConnection(req.PeerID)
	if !exists {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "peer connection not found")
		return
	}

	candidate := webrtc.ICECandidateInit{
		Candidate:     req.Candidate,
		SDPMid:        &req.SDPMid,
		SDPMLineIndex: req.SDPMLineIndex,
	}

	if err := pc.HandleICECandidate(candidate); err != nil {
		RespondError(c, http.StatusInternalServerError, "WEBRTC_ERROR", err.Error())
		return
	}

	RespondOK(c, gin.H{"message": "ICE candidate added"})
}

// CloseWebRTC 关闭 WebRTC
// @Summary Close WebRTC connection
// @Tags webrtc
// @Produce json
// @Param peer_id path string true "Peer ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/webrtc/close/{peer_id} [delete]
func (h *Handler) CloseWebRTC(c *gin.Context) {
	peerID := c.Param("peer_id")

	if err := h.webrtcEndpoint.ClosePeerConnection(peerID); err != nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", err.Error())
		return
	}

	RespondOK(c, gin.H{"message": "connection closed"})
}

// HandleWebSocketEvents
// @Summary Handle WebSocket events
// @Tags webrtc
// @Produce json
// @Success 200 {object} object
// @Failure 503 {object} APIError
// @Security BearerAuth
// @Router /api/v1/ws/events [get]
func (h *Handler) HandleWebSocketEvents(c *gin.Context) {
	if h.wsSubscriber == nil {
		RespondError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "websocket subscriber not initialized")
		return
	}
	h.wsSubscriber.HandleUpgrade(c.Writer, c.Request)
}

// GetWebSocketStats
// @Summary Get WebSocketStats
// @Tags webrtc
// @Produce json
// @Success 200 {object} object
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/ws/stats [get]
func (h *Handler) GetWebSocketStats(c *gin.Context) {
	if h.wsSubscriber == nil {
		RespondOK(c, gin.H{"enabled": false})
		return
	}
	stats := h.wsSubscriber.Stats()
	stats["enabled"] = true
	RespondOK(c, stats)
}

// HandleWebRTCOffer
// @Accept json
// @Produce json
// @Summary Handle WebRTC offer with channel
// @Tags webrtc
// @Param channelId path string true "Channel ID"
// @Param body body WebRTCOfferRequest true "SDP offer"
// @Success 200 {object} object
// @Failure 400 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /webrtc/offer/{channelId} [post]
func (h *Handler) HandleWebRTCOffer(c *gin.Context) {
	channelId := c.Param("channelId")
	traceID := c.GetString("traceID")
	log := h.log.With("traceID", traceID, "channelID", channelId)

	var req WebRTCOfferRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}

	log.Infow("creating webrtc connection")

	peerID := channelId + "_" + generatePeerID()

	pc, err := h.webrtcEndpoint.CreatePeerConnection(peerID, channelId)
	if err != nil {
		log.Errorw("failed to create peer connection", "peerID", peerID, "error", err)
		RespondError(c, http.StatusInternalServerError, "WEBRTC_ERROR", err.Error())
		return
	}

	pc.SetEventHandler(func(event *internalwebrtc.InteractionEvent) {
		h.handleInteractionEvent(channelId, event)
	})

	offer := webrtc.SessionDescription{
		SDP:  req.SDP,
		Type: webrtc.NewSDPType(req.Type),
	}

	answer, err := pc.HandleOffer(offer)
	if err != nil {
		log.Errorw("failed to handle offer", "peerID", peerID, "error", err)
		RespondError(c, http.StatusInternalServerError, "WEBRTC_ERROR", err.Error())
		return
	}

	pc.Start()
	log.Infow("webrtc connection started", "peerID", peerID)

	RespondOK(c, WebRTCOfferResponse{
		SDP:  answer.SDP,
		Type: answer.Type.String(),
		PcID: peerID,
	})
}
