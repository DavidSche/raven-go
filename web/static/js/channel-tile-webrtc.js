/**
 * channel-tile-webrtc.js — ChannelTileView WebRTC 设置模块（M34 拆分）
 *
 * 职责：设置 WebRTC 连接的相关回调：视频流、帧数据、检测数据。
 * 方法通过 _channelTileExts 延迟注册机制挂载到 ChannelTileView.prototype。
 */
(function(global) {
  'use strict';

  function extend(C) {

    C.prototype._setupWebRTC = function() {
      const self = this;

      // 原生视频流优先路径
      this.webrtc.onVideoTrack = function(stream) {
        if (self.videoEl) {
          self.videoEl.srcObject = stream;
          self.videoEl.play().catch(() => {});
        }
      };

      // 连接成功
      this.webrtc.onConnected = function() {
        const loadingEl = document.getElementById(`loading-${self.channelId}`);
        if (loadingEl) {
          const textEl = loadingEl.querySelector('.loading-text');
          if (textEl) textEl.textContent = I18n.t('video.receiving');
        }
      };

      // JPEG 帧数据（fallback，仅当原生视频流不可用时）
      this.webrtc.onVideoFrame = function(frameData) {
        const canvas = self.canvasEl;
        const ctx = self.canvasCtx;
        if (!canvas || !ctx) return;

        // 如果原生视频正在播放，跳过 JPEG 帧渲染
        if (self.videoEl && self.videoEl.srcObject && self.videoEl.readyState >= 2) {
          return;
        }

        // 显示 canvas（原生视频未播放时）
        canvas.style.display = 'block';

        const blob = new Blob([frameData], { type: 'image/jpeg' });
        const url = URL.createObjectURL(blob);
        const img = new Image();
        img.onload = function() {
          canvas.width = img.width;
          canvas.height = img.height;
          ctx.drawImage(img, 0, 0);
          self._frameWidth = img.width;
          self._frameHeight = img.height;
          URL.revokeObjectURL(url);
        };
        img.onerror = function() { URL.revokeObjectURL(url); };
        img.src = url;
      };

      // Base64 帧数据（fallback）
      this.webrtc.onVideoFrameBase64 = function(base64Data) {
        const canvas = self.canvasEl;
        const ctx = self.canvasCtx;
        if (!canvas || !ctx) return;

        if (self.videoEl && self.videoEl.srcObject && self.videoEl.readyState >= 2) {
          return;
        }

        canvas.style.display = 'block';
        const dataUrl = 'data:image/jpeg;base64,' + base64Data;
        const img = new Image();
        img.onload = function() {
          canvas.width = img.width;
          canvas.height = img.height;
          ctx.drawImage(img, 0, 0);
          self._frameWidth = img.width;
          self._frameHeight = img.height;
        };
        img.onerror = function() {
          console.error(`[ChannelTile] Failed to load frame for ${self.channelId}`);
        };
        img.src = dataUrl;
      };

      // 检测数据
      this.webrtc.onDetectionData = function(data) {
        self._onDetectionData(data);
      };

      this.webrtc.onDataChannelOpen = function() {
        console.log(`[ChannelTile] DataChannel ready: ${self.channelId}`);
      };
    };

  }

  if (global.ChannelTileView) {
    extend(global.ChannelTileView);
  } else {
    global._channelTileExts = global._channelTileExts || [];
    global._channelTileExts.push(extend);
  }
})(window);
