/**
 * overlay-constants.js - 视频叠加层渲染相关的共享常量与 EMABox 类
 *
 * M35: 原先在 app.js (L8-31) 与 channel-tile.js (L16-38) 中重复定义，
 *      现抽取为独立文件供两者共享引用。app.js 中的 EMABox 已被
 *      ChannelTileView 接管，属残留死代码，不再保留。
 */
(function(global) {
  'use strict';

  const OVERLAY_FPS      = 25;
  const OVERLAY_INTERVAL = 1000 / OVERLAY_FPS;

  const EMA_ALPHA = 0.55;
  const EMA_ENABLED = false;

  class EMABox {
    constructor(x1, y1, x2, y2) {
      this.x1 = x1; this.y1 = y1;
      this.x2 = x2; this.y2 = y2;
    }
    update(x1, y1, x2, y2) {
      this.x1 = EMA_ALPHA * x1 + (1 - EMA_ALPHA) * this.x1;
      this.y1 = EMA_ALPHA * y1 + (1 - EMA_ALPHA) * this.y1;
      this.x2 = EMA_ALPHA * x2 + (1 - EMA_ALPHA) * this.x2;
      this.y2 = EMA_ALPHA * y2 + (1 - EMA_ALPHA) * this.y2;
    }
    distTo(x1, y1, x2, y2) {
      const dx = ((this.x1 + this.x2) / 2) - ((x1 + x2) / 2);
      const dy = ((this.y1 + this.y2) / 2) - ((y1 + y2) / 2);
      return Math.sqrt(dx * dx + dy * dy);
    }
    get() { return { x1: this.x1, y1: this.y1, x2: this.x2, y2: this.y2 }; }
  }

  // 导出到全局，供 app.js 和 channel-tile.js 共享引用
  global.OVERLAY_FPS      = OVERLAY_FPS;
  global.OVERLAY_INTERVAL = OVERLAY_INTERVAL;
  global.EMA_ALPHA        = EMA_ALPHA;
  global.EMA_ENABLED      = EMA_ENABLED;
  global.EMABox           = EMABox;
})(window);
