/**
 * channel-tile-data.js — ChannelTileView 检测数据处理模块（M34 拆分）
 *
 * 职责：处理 WebRTC 接收到的检测数据，包括 EMA 平滑、事件处理、统计更新。
 * 方法通过 _channelTileExts 延迟注册机制挂载到 ChannelTileView.prototype。
 */
(function(global) {
  'use strict';

  function extend(C) {

    C.prototype._onDetectionData = function(data) {
      if (this._destroyed) return;

      // 数据过期检查
      if (data.serverTs) {
        const age = Date.now() - data.serverTs * 1000;
        if (age > 2000) {
          console.warn(`[DetectionData] 过期丢弃 | channel=${this.channelId} | age=${age}ms`);
          return;
        }
      }

      // 乱序检查
      if (data.frameId && data.frameId > 0) {
        if (this.lastFrameId === undefined || this.lastFrameId === null) {
          this.lastFrameId = data.frameId;
        } else if (data.frameId <= this.lastFrameId) {
          console.log(`[DetectionData] 乱序帧丢弃 | channel=${this.channelId} | frameId=${data.frameId} | lastFrameId=${this.lastFrameId}`);
          return;
        } else {
          this.lastFrameId = data.frameId;
        }
      }

      // Per-channel EMA 跟踪
      if (EMA_ENABLED) {
        this._applyEMA(data);
      }

      this.currentMeta = data;
      this.lastData = data;
      this.lastTime = Date.now();

      // 移除 loading
      const loadingEl = document.getElementById(`loading-${this.channelId}`);
      if (loadingEl) loadingEl.remove();

      // 事件处理
      if (data.events && data.events.length > 0) {
        this._processEvents(data.events);
      }

      // 统计
      this._updateMetrics(data);
      if (this.options.onStatsUpdate) this.options.onStatsUpdate();
    };

    C.prototype._applyEMA = function(data) {
      if (!this.emaTrackers[this.channelId]) this.emaTrackers[this.channelId] = new Map();
      const trackers = this.emaTrackers[this.channelId];
      const objects = data.objects || [];
      const activeIds = new Set();

      for (const obj of objects) {
        activeIds.add(obj.id);
        if (trackers.has(obj.id)) {
          trackers.get(obj.id).update(obj.x1, obj.y1, obj.x2, obj.y2);
        } else {
          const diag = Math.sqrt((obj.x2 - obj.x1) ** 2 + (obj.y2 - obj.y1) ** 2);
          const inheritThresh = Math.max(diag * 0.6, 0.08);
          let nearest = null, nearestDist = inheritThresh;
          for (const [oldId, box] of trackers) {
            if (activeIds.has(oldId)) continue;
            const d = box.distTo(obj.x1, obj.y1, obj.x2, obj.y2);
            if (d < nearestDist) { nearestDist = d; nearest = oldId; }
          }
          if (nearest !== null) {
            const oldBox = trackers.get(nearest);
            trackers.delete(nearest);
            oldBox.update(obj.x1, obj.y1, obj.x2, obj.y2);
            trackers.set(obj.id, oldBox);
          } else {
            trackers.set(obj.id, new EMABox(obj.x1, obj.y1, obj.x2, obj.y2));
          }
        }
      }
      for (const id of trackers.keys()) {
        if (!activeIds.has(id)) trackers.delete(id);
      }
    };

    C.prototype._processEvents = function(events) {
      for (const ev of events) {
        this.zoneAlerts[ev.polygonId] = { event: ev, expiry: Date.now() + 3000 };
        if (ev.type === 'count') {
          this.zoneCounts[ev.polygonId] = (ev.extra && ev.extra.count) || ev.count || 0;
        }
        if (!this.processedEventIds.has(ev.eventId)) {
          this.processedEventIds.add(ev.eventId);
          if (this.processedEventIds.size > 500) {
            const arr = Array.from(this.processedEventIds);
            this.processedEventIds = new Set(arr.slice(-250));
          }
          if ((ev.type === 'cross_line' || ev.type === 'count')) {
            this._processCrossLineEvent(ev);
          }
          this.recentOverlayEvents.push({
            eventId: ev.eventId,
            type: ev.type,
            polygonId: ev.polygonId,
            polygonName: ev.polygonName,
            direction: (ev.extra && ev.extra.direction) || (ev.extra && ev.extra.dir) || null,
            timestamp: ev.timestamp,
            expiry: Date.now() + 5000
          });
          if (this.recentOverlayEvents.length > 50) {
            this.recentOverlayEvents = this.recentOverlayEvents.slice(-30);
          }
        }
        if (this.options.addEvent) {
          this.options.addEvent(this.channelId, ev);
        }
      }
    };

    C.prototype._processCrossLineEvent = function(ev) {
      if (!ev.polygonId) {
        console.warn('[CrossLine] event with EMPTY polygonId:', ev.type, ev.eventId);
        return;
      }
      const rawDir = (ev.extra && (ev.extra.direction || ev.extra.dir)) || '';
      const dir = rawDir === 'backward' ? 'in' : rawDir === 'forward' ? 'out' : rawDir;
      const serverInCount = ev.extra && ev.extra.in_count;
      const serverOutCount = ev.extra && ev.extra.out_count;
      const serverCount = ev.extra && ev.extra.count;
      const counts = this.lineCrossCounts[ev.polygonId] || { in: 0, out: 0 };
      if (serverInCount !== undefined || serverOutCount !== undefined) {
        if (serverInCount !== undefined) counts.in = serverInCount;
        if (serverOutCount !== undefined) counts.out = serverOutCount;
      } else if (serverCount !== undefined && serverCount > 0) {
        if (dir === 'out' || dir === 'OUT' || dir === 'exit' || dir === 'leave') {
          counts.out = serverCount;
        } else {
          counts.in = serverCount;
        }
      } else {
        if (dir === 'in' || dir === 'IN' || dir === 'enter') {
          counts.in += 1;
        } else if (dir === 'out' || dir === 'OUT' || dir === 'exit' || dir === 'leave') {
          counts.out += 1;
        } else {
          counts.in += 1;
        }
      }
      this.lineCrossCounts[ev.polygonId] = counts;
    };

    C.prototype._updateMetrics = function(data) {
      let live = 0, scan = 0;
      if (data.objects) {
        for (const obj of data.objects) {
          obj.isLive ? live++ : scan++;
        }
      }
      this._cachedLive = live;
      this._cachedScan = scan;
    };

  }

  if (global.ChannelTileView) {
    extend(global.ChannelTileView);
  } else {
    global._channelTileExts = global._channelTileExts || [];
    global._channelTileExts.push(extend);
  }
})(window);
