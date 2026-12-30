/**
 * channel-tile-roi.js — ChannelTileView ROI 管理模块（M34 拆分）
 *
 * 职责：ROI 数据加载、后端同步、定时刷新、规则列表更新。
 * 方法通过 _channelTileExts 延迟注册机制挂载到 ChannelTileView.prototype。
 */
(function(global) {
  'use strict';

  function extend(C) {

    // ─── ROI 管理 ──────────────────────────────────────

    C.prototype.loadROI = function() {
      const scenarioId = 'builtin_' + this.channelId;
      Auth.authFetch('/api/v1/scenarios/' + scenarioId + '/spatial-assets')
        .then(r => r.ok ? r.json() : null)
        .then(resp => {
          if (!resp) return;
          const data = resp && resp.data ? resp.data : resp;
          const items = data.items || data || [];
          if (!items.length && !data) return;
          this.savedPolygons = items.map(asset => {
            const isLine = asset.type === 'line';
            let rule = 'intrusion';
            if (asset.metadata && asset.metadata.preset) {
              rule = asset.metadata.preset;
            } else if (isLine) {
              rule = 'crossing';
            } else if (asset.type === 'exclusion') {
              rule = 'exclusion';
            }
            const points = (asset.points || []).map(pt => [pt.x, pt.y]);
            return {
              id: asset.id,
              name: asset.name,
              points: points,
              rule: rule,
              config: asset.metadata || {},
              isLine: isLine,
            };
          });
          this._updateRuleList();
          if (window.bus) window.bus.emit('roi:loaded', { channelId: this.channelId, polygons: this.savedPolygons });
        })
        .catch(() => {});
    };

    C.prototype.getSavedPolygons = function() {
      return this.savedPolygons;
    };

    C.prototype._syncROIToBackend = function() {
      const unsynced = this.savedPolygons.filter(p => !p._synced);
      if (unsynced.length === 0) return;

      const presetMap = {
        'intrusion': 'intrusion', 'stay': 'dwell', 'loitering': 'dwell',
        'dwell': 'dwell', 'exclusion': 'exclusion', 'blacklist': 'exclusion',
        'BL': 'exclusion', 'count': 'intrusion', 'crossing': 'cross_line',
        'cross_line': 'cross_line', 'dsl_line': 'cross_line',
        'parking_slot': 'parking_slot', 'ppe_zone': 'ppe_zone',
        'fall_zone': 'fall_zone', 'speed_zone': 'speed_zone',
      };

      const promises = unsynced.map(p => {
        const roiType = p.isLine ? 'line' : (p.rule === 'exclusion' || p.rule === 'blacklist' || p.rule === 'BL' ? 'exclusion' : 'polygon');
        const preset = presetMap[p.rule] || 'intrusion';
        let dwellSec = 0;
        if (p.config && p.config.duration) dwellSec = Math.round(p.config.duration);
        if (p.config && p.config.dwell_sec) dwellSec = p.config.dwell_sec;
        const points = (p.points || []).map(pt => ({ x: pt[0], y: pt[1] }));

        return Auth.authFetch('/api/v1/scenarios/quick-roi/' + this.channelId, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({
            id: p.id,
            name: p.name,
            type: roiType,
            points: points,
            dwell_sec: dwellSec,
            preset: preset,
          }),
        }).then(r => r.ok ? r.json() : Promise.reject())
          .then(resp => {
            p._synced = true;
            p.rule = preset;
            const data = resp && resp.data ? resp.data : resp;
            if (data.roi_id && data.roi_id !== p.id) p.id = data.roi_id;
          });
      });

      Promise.all(promises).then(() => {
        if (window.bus) window.bus.emit('roi:saved', { channelId: this.channelId });
        this.loadROI();
      }).catch(e => console.error('[ROI] Sync failed:', e));
    };

    C.prototype.loadROIFromBackend = function() {
      const scenarioId = 'builtin_' + this.channelId;
      Auth.authFetch('/api/v1/scenarios/' + scenarioId + '/spatial-assets')
        .then(r => r.ok ? r.json() : null)
        .then(resp => {
          if (!resp) return;
          const data = resp && resp.data ? resp.data : resp;
          const items = data.items || data || [];
          this.savedPolygons = items.map(asset => {
            const isLine = asset.type === 'line';
            let rule = 'intrusion';
            if (asset.metadata && asset.metadata.preset) rule = asset.metadata.preset;
            else if (isLine) rule = 'crossing';
            else if (asset.type === 'exclusion') rule = 'exclusion';
            const points = (asset.points || []).map(pt => [pt.x, pt.y]);
            return {
              id: asset.id, name: asset.name, points: points,
              rule: rule, config: asset.metadata || {}, isLine: isLine,
            };
          });
          this._updateRuleList();
        })
        .catch(() => {});
    };

    C.prototype.syncLinesToBackend = function() {
      const lines = this.savedPolygons
        .filter(p => p.isLine && p.points && p.points.length >= 2)
        .map(p => ({
          id: p.id,
          x1: p.points[0][0], y1: p.points[0][1],
          x2: p.points[1][0], y2: p.points[1][1],
        }));
      Auth.authFetch('/api/v1/channels/' + this.channelId + '/lines', {
        method: 'PUT',
        body: { lines: lines }
      }).catch(e => console.error('[Lines] sync failed:', e));
    };

    C.prototype._startROIRefresh = function() {
      const self = this;
      this._roiRefreshTimer = setInterval(() => {
        if (!self._destroyed) self.loadROI();
        else clearInterval(self._roiRefreshTimer);
      }, 5000);
    };

    C.prototype._updateRuleList = function() {
      if (window.updateRuleList) window.updateRuleList(this.channelId);
    };

  }

  if (global.ChannelTileView) {
    extend(global.ChannelTileView);
  } else {
    global._channelTileExts = global._channelTileExts || [];
    global._channelTileExts.push(extend);
  }
})(window);
