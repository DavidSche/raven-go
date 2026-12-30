/**
 * ChannelTileView - 每个通道完全独立的视频 Tile 组件
 * 参考 raven-console 的 VideoTile + VideoPlayer 组件架构
 *
 * M34 拆分：职责分离为以下子模块：
 *   - channel-tile-dom.js     DOM 创建（_createTile）
 *   - channel-tile-webrtc.js  WebRTC 设置（_setupWebRTC）
 *   - channel-tile-data.js    检测数据处理（_onDetectionData / EMA / 事件）
 *   - channel-tile-render.js  动画循环与渲染（_startAnimation / 绘制）
 *   - channel-tile-input.js   鼠标事件（移动/点击/右键）
 *   - channel-tile-roi.js     ROI 管理（loadROI / sync / refresh）
 *
 * 每个子文件通过全局 _channelTileExts 延迟注册机制挂载 prototype 方法，
 * 确保无论加载顺序如何，所有方法都能正确附加。
 */
(function(global) {
  'use strict';

  // M35: OVERLAY_FPS / OVERLAY_INTERVAL / EMA_ALPHA / EMA_ENABLED / EMABox
  // 已移至 overlay-constants.js（全局 window 上），本文件直接引用全局符号即可。

  class ChannelTileView {
    /**
     * @param {string} channelId
     * @param {object} options
     * @param {HTMLElement} options.gridContainer - video-grid 容器
     * @param {function} options.onRemove - 移除回调
     * @param {object} options.appConfig - 全局应用配置
     * @param {object} options.ruleTypes - 规则类型配置
     * @param {function} options.addEvent - 添加事件到全局事件列表
     * @param {function} options.onStatsUpdate - 统计更新回调
     */
    constructor(channelId, options) {
      this.channelId = channelId;
      this.options = options;
      this._destroyed = false;

      // Per-channel EMA trackers（原全局 emaTrackers，现在每个通道独立）
      this.emaTrackers = {};

      // WebRTC - 每个通道独立实例
      this.webrtc = new ChannelWebRTC(channelId);

      // Animation loop handles - 用于正确清理
      this._videoRafHandle = null;
      this._animFrameHandle = null;
      this._roiRefreshTimer = null;

      // Per-channel state
      this.videoEl = null;
      this.canvasEl = null;
      this.canvasCtx = null;
      this.layers = {};
      this.ctxBbox = null;
      this.ctxMask = null;
      this.ctxRoi = null;
      this.ctxTrack = null;
      this.tile = null;
      this._frameWidth = 640;
      this._frameHeight = 480;
      this._lastOverlayTs = 0;
      this._dataRecvCount = 0;
      this._lastDataRecvTs = 0;
      this._cachedLive = 0;
      this._cachedScan = 0;

      // Detection state
      this.lastData = null;
      this.lastTime = 0;
      this.lastFrameId = null;
      this.currentMeta = null;
      this.hoverObj = null;
      this.selectedObj = null;

      // ROI/Drawing state
      this.isDrawing = false;
      this.currentRuleType = 'intrusion';
      this.currentPoints = [];
      this.isLineDrawing = false;
      this.savedPolygons = [];
      this.mousePos = [0.5, 0.5];
      this.zoneAlerts = {};
      this.zoneCounts = {};
      this.lineCrossCounts = {};
      this.processedEventIds = new Set();
      this.recentOverlayEvents = [];

      this._createTile();
      this._setupWebRTC();
      this._startAnimation();
      this.webrtc.connect().catch(e => {
        console.error(`[ChannelTile] WebRTC connect failed: ${channelId}`, e);
      });
      this.loadROI();
      this._startROIRefresh();
    }

    // ─── 辅助方法 ─────────────────────────────────────

    _createEl(tag, className, text) {
      const el = document.createElement(tag);
      el.className = className;
      if (text) el.textContent = text;
      return el;
    }

    getCachedLive() { return this._cachedLive || 0; }
    getCachedScan() { return this._cachedScan || 0; }

    static hexToRgba(hex, alpha) {
      const r = parseInt(hex.slice(1, 3), 16);
      const g = parseInt(hex.slice(3, 5), 16);
      const b = parseInt(hex.slice(5, 7), 16);
      return `rgba(${r},${g},${b},${alpha})`;
    }

    // ─── 销毁（完整清理） ──────────────────────────────

    destroy() {
      if (this._destroyed) return;
      this._destroyed = true;

      // 取消动画循环
      if (this._videoRafHandle !== null && this.videoEl && 'cancelVideoFrameCallback' in this.videoEl) {
        try { this.videoEl.cancelVideoFrameCallback(this._videoRafHandle); } catch(e) {}
        this._videoRafHandle = null;
      }
      if (this._animFrameHandle !== null) {
        try { cancelAnimationFrame(this._animFrameHandle); } catch(e) {}
        this._animFrameHandle = null;
      }

      // 清理 noFrameTimer
      if (this._noFrameTimer) {
        clearTimeout(this._noFrameTimer);
        this._noFrameTimer = null;
      }

      // 清理 ROI 刷新定时器
      if (this._roiRefreshTimer) {
        clearInterval(this._roiRefreshTimer);
        this._roiRefreshTimer = null;
      }

      // 断开 WebRTC
      this.webrtc.disconnect();

      // 清理 EMA
      delete this.emaTrackers[this.channelId];

      // 清理事件提醒
      if (this.processedEventIds) {
        this.processedEventIds.clear();
      }

      // 移除 DOM
      if (this.tile && this.tile.parentElement) {
        this.tile.parentElement.removeChild(this.tile);
      }

      // 清理引用
      this.videoEl = null;
      this.canvasEl = null;
      this.canvasCtx = null;
      this.layers = {};
      this.ctxBbox = null;
      this.ctxMask = null;
      this.ctxRoi = null;
      this.ctxTrack = null;
      this.currentMeta = null;
      this.lastData = null;
      this.savedPolygons = [];
      this.zoneAlerts = {};
      this.zoneCounts = {};
      this.lineCrossCounts = {};
      this.recentOverlayEvents = [];

      // 更新全局通道计数
      const grid = this.options.gridContainer;
      const countEl = document.getElementById('channel-count');
      if (countEl && grid) {
        countEl.textContent = grid.querySelectorAll('.video-tile').length;
      }
    }
  }

  // 导出到全局
  global.ChannelTileView = ChannelTileView;
  global.App = global.App || {};
  global.App.ChannelTileView = ChannelTileView;

  // 应用任何延迟注册的子模块扩展（处理加载顺序颠倒的情况）
  if (global._channelTileExts) {
    global._channelTileExts.forEach(function(fn) { fn(ChannelTileView); });
    delete global._channelTileExts;
  }

})(window);
