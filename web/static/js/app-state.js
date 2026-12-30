/**
 * app-state.js — 应用共享状态与 DOM 引用（M34 拆分）
 *
 * 职责：集中管理所有跨模块共享的闭包变量和 DOM 引用，各拆分模块
 * 通过 App.state / App.refs / App.bus 访问，避免状态碎片化。
 *
 * 加载顺序：在各 app-*.js 拆分包之前加载。
 */
(function(global) {
  'use strict';
  var App = global.App || {};

  // ─── FrontendEventBus ──────────────────────────────────
  // 轻量级发布订阅总线，用于模块间通信（ChannelTileView ↔ app 各模块）
  App.FrontendEventBus = class FrontendEventBus {
    constructor() { this._h = {}; }
    on(e, fn) {
      if (!this._h[e]) this._h[e] = [];
      this._h[e].push(fn);
      return () => { this._h[e] = this._h[e].filter(f => f !== fn); };
    }
    emit(e, d) { (this._h[e] || []).forEach(fn => fn(d)); }
  };

  // ─── 共享状态 ──────────────────────────────────────────
  App.state = {
    channelTiles: new Map(),          // Map<channelId, ChannelTileView>
    appConfig: { draw_mask: false, target_fps: 20, overlay_draw_bbox: false },
    ruleTypes: {},
    eventHistory: [],                 // 事件历史（最多 MAX_EVENTS 条）
    contextMenuTarget: null,          // { channelId }
    activeMenuId: null,               // 当前打开的通道菜单 ID
    isUserScrolling: false,           // 用户手动滚动事件列表
    pendingCount: 0,                  // 用户滚动期间积压的事件数
    eventFilter: 'all',               // 事件过滤：all / alert / count / dsl
    channelPendingActions: {},        // 通道进行中的操作标记
    pipelineChannelId: null,          // 管道摘要面板选中的通道
    pipelineStages: [],               // 当前选中的管道 stage 列表
    channelRefreshMs: 5000,           // 通道列表刷新间隔
    lastTargetListUpdate: 0,          // 目标列表上次更新时间（节流）
    flowChannelId: null,              // Flow Editor 当前编辑的通道
    MAX_EVENTS: 100,
    TARGET_LIST_THROTTLE: 2000,
    _channelRefreshTimer: null,       // 刷新定时器句柄
  };

  // ─── DOM 引用 ──────────────────────────────────────────
  App.refs = {
    grid:               document.getElementById('video-grid'),
    noChannels:         document.getElementById('no-channels'),
    channelList:        document.getElementById('channel-list'),
    channelCount:       document.getElementById('channel-count'),
    connStatus:         document.getElementById('connection-status'),
    inferenceFps:       document.getElementById('inference-fps'),
    systemLatency:      document.getElementById('system-latency'),
    queueSize:          document.getElementById('queue-size'),
    liveCount:          document.getElementById('live-count'),
    scanCount:          document.getElementById('scan-count'),
    batchCount:         document.getElementById('batch-count'),
    contextMenu:        document.getElementById('context-menu'),
    eventList:          document.getElementById('event-list'),
    targetList:         document.getElementById('target-list'),
    eventPublished:     document.getElementById('event-published'),
    eventDropped:       document.getElementById('event-dropped'),
    eventDetail:        document.getElementById('event-detail'),
    eventDetailBody:    document.getElementById('event-detail-body'),
  };

  // ─── 总线实例 ──────────────────────────────────────────
  App.bus = new App.FrontendEventBus();

  // ─── 兼容引用（供 rule-editor / flow/* / ChannelTileView 使用） ──
  window.channels = App.state.channelTiles;
  window.bus = App.bus;

  // 更新 App 全局命名空间
  global.App = App;
})(window);
