/**
 * channel-tile-dom.js — ChannelTileView DOM 创建模块（M34 拆分）
 *
 * 职责：创建视频 tile 的 DOM 结构，包括 video、canvas、layers、info、remove button。
 * 方法通过 _channelTileExts 延迟注册机制挂载到 ChannelTileView.prototype。
 */
(function(global) {
  'use strict';

  function extend(C) {

    C.prototype._createTile = function() {
      const { channelId, options } = this;
      const grid = options.gridContainer;
      const noChannels = document.getElementById('no-channels');
      if (noChannels) noChannels.style.display = 'none';

      const tile = document.createElement('div');
      tile.className = 'video-tile';
      tile.id = `tile-${channelId}`;

      const wrap = document.createElement('div');
      wrap.className = 'cell-media';
      wrap.dataset.channelId = channelId;
      wrap.style.cssText = 'width:100%;height:100%;position:relative;overflow:hidden;';

      // Loading overlay
      const loadingOverlay = document.createElement('div');
      loadingOverlay.className = 'loading-overlay';
      loadingOverlay.id = `loading-${channelId}`;
      loadingOverlay.appendChild(this._createEl('div', 'loading-spinner'));
      const loadingText = this._createEl('div', 'loading-text', I18n.t('video.connecting'));
      loadingOverlay.appendChild(loadingText);
      wrap.appendChild(loadingOverlay);

      // Video element
      const video = document.createElement('video');
      video.autoplay = true;
      video.playsinline = true;
      video.muted = true;
      video.id = `video-${channelId}`;
      video.style.cssText = 'width:100%;height:100%;display:block;object-fit:fill;';
      this.videoEl = video;

      // 当原生视频流播放时，隐藏 canvas JPEG 层以避免双路径冲突
      video.addEventListener('playing', () => {
        const loadingEl = document.getElementById(`loading-${channelId}`);
        if (loadingEl) loadingEl.remove();
        if (this.canvasEl) {
          this.canvasEl.style.display = 'none';
        }
      });

      const noFrameTimer = setTimeout(() => {
        const loadingEl = document.getElementById(`loading-${channelId}`);
        if (loadingEl) {
          const textEl = loadingEl.querySelector('.loading-text');
          const spinnerEl = loadingEl.querySelector('.loading-spinner');
          if (textEl) textEl.textContent = I18n.t('video.connectingWait');
          if (spinnerEl) spinnerEl.style.borderTopColor = '#f59e0b';
        }
      }, 8000);
      this._noFrameTimer = noFrameTimer;

      wrap.appendChild(video);

      // Main canvas (JPEG frame fallback - hidden when native video plays)
      const canvas = document.createElement('canvas');
      canvas.id = `canvas-video-${channelId}`;
      canvas.style.cssText = 'width:100%;height:100%;display:none;position:absolute;top:0;left:0;';
      wrap.appendChild(canvas);
      this.canvasEl = canvas;
      this.canvasCtx = canvas.getContext('2d');

      // Layered canvases (mask, bbox, roi, track)
      const layerNames = ['mask', 'bbox', 'roi', 'track'];
      layerNames.forEach((name, i) => {
        const c = document.createElement('canvas');
        c.id = `canvas-${name}-${channelId}`;
        c.className = `overlay-canvas overlay-${name}`;
        c.style.cssText = [
          'position:absolute', 'top:0', 'left:0',
          'width:100%', 'height:100%',
          `z-index:${i + 1}`,
          `pointer-events:${name === 'track' ? 'auto' : 'none'}`,
        ].join(';');
        wrap.appendChild(c);
        this.layers[name] = c;
      });
      this.ctxBbox = this.layers.bbox.getContext('2d');
      this.ctxMask = this.layers.mask.getContext('2d');
      this.ctxRoi = this.layers.roi.getContext('2d');
      this.ctxTrack = this.layers.track.getContext('2d');

      // Info overlay
      const infoDiv = document.createElement('div');
      infoDiv.className = 'video-info';
      const infoLeft = document.createElement('div');
      infoLeft.className = 'video-info-left';
      const chLabel = document.createElement('span');
      chLabel.className = 'channel-label';
      chLabel.textContent = channelId;
      infoLeft.appendChild(chLabel);
      const infoRight = document.createElement('div');
      infoRight.className = 'video-info-right';
      const badge = this._createEl('span', 'cell-badge', '● WebRTC');
      infoRight.appendChild(badge);
      infoDiv.appendChild(infoLeft);
      infoDiv.appendChild(infoRight);
      tile.appendChild(wrap);
      tile.appendChild(infoDiv);

      // Remove button
      const removeBtn = document.createElement('button');
      removeBtn.className = 'btn-remove';
      removeBtn.textContent = '✕';
      removeBtn.onclick = () => {
        if (options.onRemove) options.onRemove(channelId);
      };
      tile.appendChild(removeBtn);

      grid.appendChild(tile);
      this.tile = tile;

      // Mouse/touch event handlers on track layer (top)
      const topCanvas = this.layers.track;
      topCanvas.addEventListener('mousemove', (e) => this._onMouseMove(e));
      topCanvas.addEventListener('click', (e) => this._onMouseClick(e));
      topCanvas.addEventListener('contextmenu', (e) => this._onContextMenu(e));

      // Update channel count
      const countEl = document.getElementById('channel-count');
      if (countEl) countEl.textContent = grid.querySelectorAll('.video-tile').length;

      const connStatus = document.getElementById('connection-status');
      if (connStatus) {
        connStatus.textContent = I18n.t('status.connected');
        connStatus.className = 'status-badge connected';
      }
    };

  }

  if (global.ChannelTileView) {
    extend(global.ChannelTileView);
  } else {
    global._channelTileExts = global._channelTileExts || [];
    global._channelTileExts.push(extend);
  }
})(window);
