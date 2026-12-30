(function(global) {
  'use strict';
  var App = global.App || {};

// m6: removed unused WebRTCManager class (no `new WebRTCManager` callers in codebase).

/**
 * ChannelWebRTC - 每个通道独立的 WebRTC 连接管理
 * 参考 raven-console 的 WebRTCClient 模式，每个通道拥有完全独立的连接生命周期
 */
class ChannelWebRTC {
    constructor(channelId) {
        this.channelId = channelId;
        this.pc = null;
        this.dc = null;
        this._timeOffset = null;
        this._reconnectTimer = null;
        this._reconnectAttempt = 0;
        this._maxReconnectDelay = 30000;
        this._maxReconnectAttempts = 10;
        this._connected = false;

        // Per-instance callbacks（由 ChannelTileView 设置）
        this.onVideoTrack = null;
        this.onVideoFrame = null;
        this.onVideoFrameBase64 = null;
        this.onDetectionData = null;
        this.onConnected = null;
        this.onDisconnected = null;
        this.onDataChannelOpen = null;
        this.onDataChannelClose = null;
    }

    async connect() {
        this._cancelReconnect();

        if (this.pc) {
            this.disconnect();
        }

        const pc = new RTCPeerConnection({
            iceServers: [{ urls: 'stun:stun.l.google.com:19302' }]
        });

        const dc = pc.createDataChannel("detections", {
            ordered: false,
            maxRetransmits: 0
        });

        pc._metaDc = dc;
        pc._timeOffset = null;
        this.pc = pc;
        this.dc = dc;

        console.log(`[ChannelWebRTC] DataChannel created | channel=${this.channelId}`);

        pc.ontrack = (event) => {
            console.log(`[ChannelWebRTC] Track received | channel=${this.channelId} kind=${event.track.kind}`);
            if (this.onVideoTrack) {
                this.onVideoTrack(event.streams[0]);
            }
        };

        dc.onopen = () => {
            console.log(`[ChannelWebRTC] DataChannel open | channel=${this.channelId}`);
            if (this.onDataChannelOpen) this.onDataChannelOpen();
        };

        dc.onclose = () => {
            console.log(`[ChannelWebRTC] DataChannel closed | channel=${this.channelId}`);
            if (this.onDataChannelClose) this.onDataChannelClose();
        };

        dc.onerror = (e) => {
            console.error(`[ChannelWebRTC] DataChannel error | channel=${this.channelId}:`, e);
        };

        dc.onmessage = (msg) => {
            try {
                if (msg.data instanceof ArrayBuffer) {
                    if (this.onVideoFrame) this.onVideoFrame(msg.data);
                    return;
                }

                const data = JSON.parse(msg.data);

                if (data.type === 'frame') {
                    if (this.onVideoFrameBase64 && data.data) {
                        this.onVideoFrameBase64(data.data);
                    }
                    return;
                }

                const captureMs = data.ts * 1000;
                if (!pc._timeOffset) {
                    const networkDelay = pc._serverTs
                        ? Math.max(0, (data.serverTs - data.ts) * 1000)
                        : 0;
                    pc._timeOffset = performance.now() - captureMs - networkDelay;
                }
                data.localTs = captureMs + pc._timeOffset;

                if (data.streamPts !== undefined) {
                    data.mediaTime = data.streamPts;
                }

                if (this.onDetectionData) {
                    this.onDetectionData(data);
                }
            } catch (e) {
                console.error('[ChannelWebRTC] DataChannel parse error:', e);
            }
        };

        pc.onconnectionstatechange = () => {
            const state = pc.connectionState;
            console.log(`[ChannelWebRTC] State | channel=${this.channelId} state=${state}`);
            if (state === 'connected') {
                this._connected = true;
                if (this.onConnected) this.onConnected();
            }
            if (state === 'failed' || state === 'closed') {
                this._connected = false;
                this.pc = null;
                this.dc = null;
                if (this.onDisconnected) this.onDisconnected();
                this._scheduleReconnect();
            }
        };

        pc.oniceconnectionstatechange = () => {
            console.log(`[ChannelWebRTC] ICE | channel=${this.channelId} state=${pc.iceConnectionState}`);
        };

        pc.addTransceiver('video', { direction: 'recvonly' });

        const offer = await pc.createOffer();
        await pc.setLocalDescription(offer);

        try {
            const headers = { 'Content-Type': 'application/json' };
            if (typeof Auth !== 'undefined' && Auth.authHeaders) {
                const authExtra = Auth.authHeaders();
                Object.keys(authExtra).forEach(k => { headers[k] = authExtra[k]; });
            }
            const response = await fetch(`/webrtc/offer/${this.channelId}`, {
                method: 'POST',
                headers: headers,
                body: JSON.stringify({
                    sdp: pc.localDescription.sdp,
                    type: pc.localDescription.type,
                }),
            });

            if (!response.ok) {
                throw new Error(`WebRTC offer failed: ${response.statusText}`);
            }

            const answer = await response.json();
            const answerData = answer.data || answer;
            await pc.setRemoteDescription(new RTCSessionDescription({
                sdp: answerData.sdp,
                type: answerData.type,
            }));

            return answerData.pc_id;
        } catch (e) {
            console.error(`[ChannelWebRTC] Connection failed | channel=${this.channelId}:`, e);
            pc.close();
            this.pc = null;
            this.dc = null;
            this._scheduleReconnect();
            throw e;
        }
    }

    _scheduleReconnect() {
        if (this._reconnectTimer) return;

        const tryReconnect = () => {
            this._reconnectAttempt++;
            if (this._reconnectAttempt > this._maxReconnectAttempts) {
                console.warn(`[ChannelWebRTC] Max reconnect | channel=${this.channelId}`);
                this._reconnectAttempt = 0;
                return;
            }
            const delay = Math.min(1000 * Math.pow(2, this._reconnectAttempt - 1), this._maxReconnectDelay);
            console.log(`[ChannelWebRTC] Reconnect scheduled | channel=${this.channelId} attempt=${this._reconnectAttempt} delay=${delay}ms`);
            this._reconnectTimer = setTimeout(async () => {
                try {
                    await this.connect();
                    this._reconnectTimer = null;
                    this._reconnectAttempt = 0;
                    console.log(`[ChannelWebRTC] Reconnect succeeded | channel=${this.channelId}`);
                } catch (e) {
                    console.warn(`[ChannelWebRTC] Reconnect failed | channel=${this.channelId}:`, e);
                    this._reconnectTimer = null;
                    tryReconnect();
                }
            }, delay);
        };
        tryReconnect();
    }

    _cancelReconnect() {
        if (this._reconnectTimer) {
            clearTimeout(this._reconnectTimer);
            this._reconnectTimer = null;
        }
        this._reconnectAttempt = 0;
    }

    disconnect() {
        this._cancelReconnect();
        if (this.dc) {
            try { this.dc.close(); } catch(e) {}
            this.dc = null;
        }
        if (this.pc) {
            try { this.pc.close(); } catch(e) {}
            this.pc = null;
        }
        this._connected = false;
    }

    sendData(data) {
        if (this.dc && this.dc.readyState === 'open') {
            this.dc.send(JSON.stringify(data));
            return true;
        }
        return false;
    }

    isConnected() {
        return this._connected;
    }
}

window.ChannelWebRTC = ChannelWebRTC;

  // Expose App namespace
  global.App = App;

  // Expose to global and App namespace
  // m6: removed WebRTCManager exports (class deleted as dead code).
  global.ChannelWebRTC = ChannelWebRTC;
  global.App.ChannelWebRTC = ChannelWebRTC;
})(window);