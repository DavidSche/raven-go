/**
 * channel-tile-input.js — ChannelTileView 鼠标事件模块（M34 拆分）
 *
 * 职责：鼠标移动/点击/右键事件处理、绘制状态管理。
 * 方法通过 _channelTileExts 延迟注册机制挂载到 ChannelTileView.prototype。
 */
(function(global) {
  'use strict';

  function extend(C) {

    // ─── 鼠标事件 ──────────────────────────────────────

    C.prototype._onMouseMove = function(e) {
      const topCanvas = this.layers.track;
      const rect = topCanvas.getBoundingClientRect();
      const x = (e.clientX - rect.left) / rect.width;
      const y = (e.clientY - rect.top) / rect.height;
      this.mousePos = [x, y];

      this.hoverObj = null;
      const meta = this.currentMeta;
      if (meta && meta.objects) {
        for (const obj of meta.objects) {
          if (x >= obj.x1 && x <= obj.x2 && y >= obj.y1 && y <= obj.y2) {
            this.hoverObj = obj;
            break;
          }
        }
      }
      topCanvas.style.cursor = this.hoverObj ? 'pointer' : 'default';
    };

    C.prototype._onMouseClick = function(e) {
      const topCanvas = this.layers.track;
      const rect = topCanvas.getBoundingClientRect();
      const x = (e.clientX - rect.left) / rect.width;
      const y = (e.clientY - rect.top) / rect.height;

      if (this.isDrawing) {
        this.currentPoints.push([x, y]);
        if (this.isLineDrawing && this.currentPoints.length >= 2) {
          document.getElementById('menu-finish-roi').click();
        }
        return;
      }

      this.selectedObj = this.hoverObj;
      const sendObj = this.selectedObj ? {
        ...this.selectedObj,
        trackId: this.selectedObj.id,
        className: this.selectedObj.clsName,
      } : null;
      this.webrtc.sendData({
        type: 'click', channelId: this.channelId,
        action: this.selectedObj ? 'select' : 'unselect',
        x, y, obj: sendObj,
      });
    };

    C.prototype._onContextMenu = function(e) {
      e.preventDefault();
      if (window._showContextMenu) {
        window._showContextMenu(e.clientX, e.clientY, this.isDrawing, this.channelId);
      }
    };

    // ─── 绘制状态 ──────────────────────────────────────

    C.prototype.setDrawingState = function(drawing, ruleType, isLine) {
      this.isDrawing = drawing;
      if (ruleType) this.currentRuleType = ruleType;
      this.currentPoints = [];
      if (isLine !== undefined) this.isLineDrawing = isLine;
    };

    C.prototype.finishDrawing = function(zoneName, config) {
      const poly = {
        id: (this.isLineDrawing ? 'line_' : 'zone_') + Date.now(),
        name: zoneName,
        points: this.currentPoints,
        rule: this.currentRuleType,
        config: config || {},
        isLine: !!this.isLineDrawing,
      };

      this.savedPolygons.push(poly);
      this._syncROIToBackend();
      this._updateRuleList();

      this.isDrawing = false;
      this.currentPoints = [];
      this.isLineDrawing = false;
    };

    C.prototype.cancelDrawing = function() {
      this.isDrawing = false;
      this.currentPoints = [];
    };

  }

  if (global.ChannelTileView) {
    extend(global.ChannelTileView);
  } else {
    global._channelTileExts = global._channelTileExts || [];
    global._channelTileExts.push(extend);
  }
})(window);
