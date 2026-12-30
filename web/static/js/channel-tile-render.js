/**
 * channel-tile-render.js — ChannelTileView 动画循环与渲染模块（M34 拆分）
 *
 * 职责：逐帧动画循环、检测框绘制、掩码绘制、ROI/告警绘制、标线绘制。
 * 方法通过 _channelTileExts 延迟注册机制挂载到 ChannelTileView.prototype。
 */
(function(global) {
  'use strict';

  function extend(C) {

    // ─── 动画循环（每个通道独立） ──────────────────────

    C.prototype._startAnimation = function() {
      const video = this.videoEl;
      const self = this;

      function syncSize() {
        const vw = video.videoWidth || video.clientWidth || 1280;
        const vh = video.videoHeight || video.clientHeight || 720;
        for (const c of Object.values(self.layers)) {
          if (c.width !== vw || c.height !== vh) {
            c.width = vw;
            c.height = vh;
          }
        }
      }

      function onVideoFrameCallback(now) {
        if (self._destroyed || !self.tile || !self.tile.parentElement) return;

        const loadingEl = document.getElementById(`loading-${self.channelId}`);
        if (loadingEl && loadingEl.parentNode) loadingEl.remove();

        syncSize();

        if (self.lastTime > 0 && now - self.lastTime > 2500) {
          self.currentMeta = null;
        }

        if (now - self._lastOverlayTs >= OVERLAY_INTERVAL) {
          self._lastOverlayTs = now;
          try {
            self._drawBbox(now);
            if (self.options.appConfig && self.options.appConfig.draw_mask) self._drawMask();
            self._drawRoi();
          } catch (err) {
            console.error('[drawOverlay] error:', err);
          }
        }

        if (!self._destroyed) {
          self._videoRafHandle = video.requestVideoFrameCallback(onVideoFrameCallback);
        }
      }

      if ('requestVideoFrameCallback' in video) {
        this._videoRafHandle = video.requestVideoFrameCallback(onVideoFrameCallback);
      } else {
        function rafLoop(now) {
          if (self._destroyed || !self.tile || !self.tile.parentElement) return;

          const loadingEl = document.getElementById(`loading-${self.channelId}`);
          if (loadingEl && loadingEl.parentNode && video.readyState >= 2) loadingEl.remove();

          syncSize();
          if (self.lastTime > 0 && now - self.lastTime > 2500) {
            self.currentMeta = null;
          }
          if (now - self._lastOverlayTs >= OVERLAY_INTERVAL) {
            self._lastOverlayTs = now;
            try {
              self._drawBbox(now);
              if (self.options.appConfig && self.options.appConfig.draw_mask) self._drawMask();
              self._drawRoi();
            } catch (err) {
              console.error('[drawOverlay] error:', err);
            }
          }
          if (!self._destroyed) {
            self._animFrameHandle = requestAnimationFrame(rafLoop);
          }
        }
        this._animFrameHandle = requestAnimationFrame(rafLoop);
      }
    };

    // ─── 渲染方法 ──────────────────────────────────────

    C.prototype._drawBbox = function(now) {
      const ctx = this.ctxBbox;
      const canvas = this.layers.bbox;
      ctx.clearRect(0, 0, canvas.width, canvas.height);
      if (!this.currentMeta) return;

      const objects = this.currentMeta.objects || [];
      const trackers = EMA_ENABLED ? (this.emaTrackers[this.channelId]) : null;
      const backendOverlay = this.options.appConfig ? this.options.appConfig.overlay_draw_bbox : false;

      ctx.font = 'bold 14px sans-serif';

      for (const obj of objects) {
        if (backendOverlay && !this.hoverObj && !this.selectedObj) continue;
        if (backendOverlay && this.hoverObj?.id !== obj.id && this.selectedObj?.id !== obj.id) continue;

        let x1 = obj.x1, y1 = obj.y1, x2 = obj.x2, y2 = obj.y2;
        if (EMA_ENABLED && trackers && trackers.has(obj.id)) {
          const smooth = trackers.get(obj.id).get();
          x1 = smooth.x1; y1 = smooth.y1;
          x2 = smooth.x2; y2 = smooth.y2;
        }

        const px = x1 * canvas.width;
        const py = y1 * canvas.height;
        const pw = (x2 - x1) * canvas.width;
        const ph = (y2 - y1) * canvas.height;
        if (pw < 8 || ph < 8) continue;

        let color = obj.isLive ? '#10b981' : '#f59e0b';
        let lw = 2;
        if (this.hoverObj && this.hoverObj.id === obj.id) { color = '#FFFF00'; lw = 3; }
        if (this.selectedObj && this.selectedObj.id === obj.id) { color = '#FF4444'; lw = 4; }

        ctx.strokeStyle = color;
        ctx.lineWidth = lw;
        ctx.strokeRect(px, py, pw, ph);

        if (backendOverlay) continue;

        const label = `#${obj.id} ${obj.clsName || 'cls' + obj.cls} ${(obj.conf * 100).toFixed(0)}%`;
        const ty = Math.max(py - 4, 28);
        const tw = ctx.measureText(label).width;
        ctx.fillStyle = 'rgba(0,0,0,0.55)';
        ctx.fillRect(px, ty - 24, tw + 10, 26);
        ctx.fillStyle = color;
        ctx.fillText(label, px + 5, ty - 22);
      }
    };

    C.prototype._drawMask = function() {
      const ctx = this.ctxMask;
      const canvas = this.layers.mask;
      ctx.clearRect(0, 0, canvas.width, canvas.height);
      if (!this.currentMeta) return;

      const objects = this.currentMeta.objects || [];
      for (const obj of objects) {
        if (!obj.mask || obj.mask.length < 3) continue;
        const color = obj.isLive ? '#10b981' : '#f59e0b';
        ctx.beginPath();
        ctx.moveTo(obj.mask[0][0] * canvas.width, obj.mask[0][1] * canvas.height);
        for (let i = 1; i < obj.mask.length; i++) {
          ctx.lineTo(obj.mask[i][0] * canvas.width, obj.mask[i][1] * canvas.height);
        }
        ctx.closePath();
        ctx.fillStyle = C.hexToRgba(color, 0.15);
        ctx.fill();
        ctx.strokeStyle = color;
        ctx.lineWidth = 1.5;
        ctx.lineJoin = 'round';
        ctx.stroke();
      }
    };

    C.prototype._drawRoi = function() {
      const ctx = this.ctxRoi;
      const canvas = this.layers.roi;
      ctx.clearRect(0, 0, canvas.width, canvas.height);

      const nowMs = Date.now();

      // 清理过期告警
      if (this.zoneAlerts) {
        for (const key of Object.keys(this.zoneAlerts)) {
          if (this.zoneAlerts[key].expiry <= nowMs) {
            delete this.zoneAlerts[key];
          }
        }
      }

      for (const poly of this.savedPolygons) {
        const alert = this.zoneAlerts[poly.id];
        const isAlert = alert && alert.expiry > nowMs;

        let color = poly.rule === 'BL' ? '#64748b' : '#ef4444';
        let lw = 2;

        if (isAlert) {
          color = (Math.floor(nowMs / 200) % 2 === 0) ? '#ff0000' : '#fb923c';
          lw = 4;
        }

        if (poly.isLine) {
          this._drawLineCtx(ctx, canvas, poly.points, color, lw, poly.name || poly.id, this.lineCrossCounts, poly.id);
        } else {
          this._drawPolygonCtx(ctx, canvas, poly.points, color, lw, true);
        }

        if (isAlert && alert.event) {
          const px = poly.points[0][0] * canvas.width;
          const py = poly.points[0][1] * canvas.height;
          const evType = (alert.event.type || 'ALERT').toUpperCase();
          const evDir = (alert.event.extra && (alert.event.extra.direction || alert.event.extra.dir)) || '';
          const dirLabel = evDir ? ' ' + String(evDir).toUpperCase() : '';
          const alertText = '\u{1F6A8} ' + evType + dirLabel;
          ctx.font = 'bold 14px sans-serif';
          const alertTw = ctx.measureText(alertText).width;
          ctx.fillStyle = 'rgba(0,0,0,0.7)';
          ctx.fillRect(px - 2, py - 38, alertTw + 8, 20);
          ctx.fillStyle = '#ff0000';
          ctx.fillText(alertText, px + 2, py - 22);
        }

        if (poly.rule === 'count') {
          const count = this.zoneCounts[poly.id] ?? 0;
          const px = poly.points[0][0] * canvas.width;
          const py = poly.points[0][1] * canvas.height;
          ctx.fillStyle = 'rgba(0,0,0,0.65)';
          ctx.fillRect(px, py, 110, 28);
          ctx.fillStyle = '#06b6d4';
          ctx.font = 'bold 16px sans-serif';
          ctx.fillText(`Count: ${count}`, px + 5, py + 4);
        }
      }

      this._drawRecentEvents(ctx, canvas, nowMs);
      this._drawDrawingPreview(ctx, canvas);
    };

    C.prototype._drawRecentEvents = function(ctx, canvas, nowMs) {
      if (!this.recentOverlayEvents || this.recentOverlayEvents.length === 0) return;

      const activeEvents = this.recentOverlayEvents.filter(e => e.expiry > nowMs);
      this.recentOverlayEvents = activeEvents;

      if (activeEvents.length === 0) return;

      let evStartX = 8;
      let evStartY = canvas.height - 8;
      const maxShow = Math.min(activeEvents.length, 5);
      ctx.font = 'bold 10px monospace';

      for (let i = activeEvents.length - 1; i >= Math.max(0, activeEvents.length - maxShow); i--) {
        const ev = activeEvents[i];
        const remaining = Math.max(0, Math.ceil((ev.expiry - nowMs) / 1000));
        const dirStr = ev.direction ? ' ' + String(ev.direction).toUpperCase() : '';
        const nameStr = ev.polygonName ? ' [' + String(ev.polygonName) + ']' : '';
        const evText = '\u26A0 ' + String(ev.type).toUpperCase() + dirStr + nameStr + ' ' + remaining + 's';
        const evTw = ctx.measureText(evText).width;
        evStartY -= 16;
        ctx.fillStyle = 'rgba(0,0,0,0.65)';
        ctx.fillRect(evStartX - 2, evStartY - 10, evTw + 8, 15);
        ctx.fillStyle = ev.type === 'cross_line' ? '#fbbf24' : '#f87171';
        ctx.fillText(evText, evStartX + 2, evStartY);
      }
    };

    C.prototype._drawDrawingPreview = function(ctx, canvas) {
      if (!this.isDrawing || this.currentPoints.length === 0) return;

      if (this.isLineDrawing) {
        this._drawLineCtx(ctx, canvas, this.currentPoints, '#3b82f6', 2);
      } else {
        this._drawPolygonCtx(ctx, canvas, this.currentPoints, '#3b82f6', 2, false);
      }

      const last = this.currentPoints[this.currentPoints.length - 1];
      ctx.beginPath();
      ctx.setLineDash([5, 5]);
      ctx.moveTo(last[0] * canvas.width, last[1] * canvas.height);
      ctx.lineTo(this.mousePos[0] * canvas.width, this.mousePos[1] * canvas.height);
      ctx.strokeStyle = '#3b82f6';
      ctx.lineWidth = 1.5;
      ctx.stroke();
      ctx.setLineDash([]);
    };

    C.prototype._drawLineCtx = function(ctx, canvas, points, color, lineWidth, name, lineCrossCounts, polyId) {
      if (points.length < 2) return;
      ctx.beginPath();
      ctx.moveTo(points[0][0] * canvas.width, points[0][1] * canvas.height);
      for (let i = 1; i < points.length; i++) {
        ctx.lineTo(points[i][0] * canvas.width, points[i][1] * canvas.height);
      }
      ctx.strokeStyle = color;
      ctx.lineWidth = lineWidth;
      ctx.lineJoin = 'round';
      ctx.lineCap = 'round';
      ctx.setLineDash([8, 4]);
      ctx.stroke();
      ctx.setLineDash([]);

      for (const pt of points) {
        ctx.beginPath();
        ctx.arc(pt[0] * canvas.width, pt[1] * canvas.height, 4, 0, Math.PI * 2);
        ctx.fillStyle = color;
        ctx.fill();
      }

      const midX = (points[0][0] + points[1][0]) / 2 * canvas.width;
      const midY = (points[0][1] + points[1][1]) / 2 * canvas.height;
      const dx = (points[1][0] - points[0][0]) * canvas.width;
      const dy = (points[1][1] - points[0][1]) * canvas.height;
      const len = Math.sqrt(dx * dx + dy * dy);

      if (len > 0) {
        const arrowLen = 8;
        const nx = dx / len;
        const ny = dy / len;
        ctx.beginPath();
        ctx.moveTo(midX + nx * arrowLen, midY + ny * arrowLen);
        ctx.lineTo(midX - nx * arrowLen * 0.5 - ny * arrowLen * 0.5, midY - ny * arrowLen * 0.5 + nx * arrowLen * 0.5);
        ctx.lineTo(midX - nx * arrowLen * 0.5 + ny * arrowLen * 0.5, midY - ny * arrowLen * 0.5 - nx * arrowLen * 0.5);
        ctx.closePath();
        ctx.fillStyle = color;
        ctx.fill();
      }

      if (lineCrossCounts && polyId) {
        const counts = lineCrossCounts[polyId] || { in: 0, out: 0 };
        const perpX = len > 0 ? -dy / len : 0;
        const perpY = len > 0 ? dx / len : -1;
        const offsetDist = 20;
        const inX = midX - perpX * offsetDist;
        const inY = midY - perpY * offsetDist;
        const outX = midX + perpX * offsetDist;
        const outY = midY + perpY * offsetDist;

        ctx.font = 'bold 12px monospace';
        const inLabel = 'IN: ' + counts.in;
        const outLabel = 'OUT: ' + counts.out;
        const inTw = ctx.measureText(inLabel).width;
        ctx.fillStyle = 'rgba(0,0,0,0.7)';
        ctx.fillRect(inX - 3, inY - 12, inTw + 6, 16);
        ctx.fillStyle = '#4ade80';
        ctx.fillText(inLabel, inX, inY);

        const outTw = ctx.measureText(outLabel).width;
        ctx.fillStyle = 'rgba(0,0,0,0.7)';
        ctx.fillRect(outX - 3, outY - 12, outTw + 6, 16);
        ctx.fillStyle = '#f87171';
        ctx.fillText(outLabel, outX, outY);
      }

      if (name) {
        ctx.font = '11px sans-serif';
        const nTw = ctx.measureText(name).width;
        ctx.fillStyle = 'rgba(0,0,0,0.6)';
        ctx.fillRect(midX + 8, midY - 20, nTw + 6, 16);
        ctx.fillStyle = color;
        ctx.fillText(name, midX + 11, midY - 7);
      }
    };

    C.prototype._drawPolygonCtx = function(ctx, canvas, points, color, lineWidth, close) {
      if (points.length < 1) return;
      ctx.beginPath();
      ctx.moveTo(points[0][0] * canvas.width, points[0][1] * canvas.height);
      for (let i = 1; i < points.length; i++) {
        ctx.lineTo(points[i][0] * canvas.width, points[i][1] * canvas.height);
      }
      if (close && points.length > 2) ctx.closePath();
      ctx.strokeStyle = color;
      ctx.lineWidth = lineWidth;
      ctx.lineJoin = 'round';
      ctx.lineCap = 'round';
      ctx.stroke();
    };

  }

  if (global.ChannelTileView) {
    extend(global.ChannelTileView);
  } else {
    global._channelTileExts = global._channelTileExts || [];
    global._channelTileExts.push(extend);
  }
})(window);
