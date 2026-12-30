/**
 * app-stats.js — 全局统计刷新（M34 拆分）
 *
 * 依赖：app-state.js（App.state / App.refs）
 * 加载顺序：在 app-state.js 之后，app.js 之前。
 */
(function(global) {
  'use strict';
  var App = global.App || {};

  // ─── 全局统计 ──────────────────────────────────────────

  function updateGlobalStats() {
    var live = 0;
    var scan = 0;
    App.state.channelTiles.forEach(function(tile) {
      live += tile.getCachedLive();
      scan += tile.getCachedScan();
    });
    App.refs.liveCount.textContent = live;
    App.refs.scanCount.textContent = scan;
  }
  App.updateGlobalStats = updateGlobalStats;

  function refreshStats() {
    Auth.authFetch('/api/v1/stats')
      .then(function(r) { return r.json(); })
      .then(function(resp) {
        var data = resp && resp.data ? resp.data : resp;
        App.refs.batchCount.textContent = data.total_frames || data.totalFrames || 0;

        var totalFps = data.total_fps || data.totalFPS || 0;
        var inferFps = data.inference_fps !== undefined ? data.inference_fps
          : (data.inferenceFPS !== undefined ? data.inferenceFPS : 0);

        var $systemFps = document.getElementById('system-fps');
        if ($systemFps) $systemFps.textContent = totalFps.toFixed(1);
        App.refs.inferenceFps.textContent = inferFps.toFixed(1);

        if (data.avg_latency !== undefined || data.avgLatency !== undefined) {
          var latVal = data.avg_latency !== undefined ? data.avg_latency : data.avgLatency;
          App.refs.systemLatency.textContent = latVal.toFixed(0);
          var unitSpan = document.createElement('span');
          unitSpan.className = 'unit';
          unitSpan.textContent = 'ms';
          App.refs.systemLatency.appendChild(unitSpan);
        }
        if (data.queue_size !== undefined || data.queueSize !== undefined) {
          App.refs.queueSize.textContent = data.queue_size !== undefined ? data.queue_size : data.queueSize;
        }
        if (data.event_bus) {
          App.refs.eventPublished.textContent = data.event_bus.published_count || 0;
          App.refs.eventDropped.textContent = data.event_bus.dropped_count || 0;
          if (data.event_bus.dropped_count > 0) {
            App.refs.eventDropped.classList.add('stat-warning');
          } else {
            App.refs.eventDropped.classList.remove('stat-warning');
          }
        }
      })
      .catch(function() {});
  }
  App.refreshStats = refreshStats;

  // ─── 定时统计刷新 ──────────────────────────────────────
  setInterval(refreshStats, 3000);

})(window);
