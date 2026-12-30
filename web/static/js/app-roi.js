/**
 * app-roi.js — ROI 绘制、上下文菜单、空间资产同步（M34 拆分）
 *
 * 依赖：app-state.js（App.state / App.refs / App.bus）
 * 加载顺序：在 app-state.js 之后，app.js 之前。
 */
(function(global) {
  'use strict';
  var App = global.App || {};
  var state = App.state;
  var refs = App.refs;

  // ─── 上下文菜单 ──────────────────────────────────────────

  function showContextMenu(x, y, isDrawing) {
    refs.contextMenu.style.left = x + 'px';
    refs.contextMenu.style.top = y + 'px';
    refs.contextMenu.style.display = 'block';
    refs.contextMenu.querySelectorAll('.drawing-only').forEach(function(el) {
      el.style.display = isDrawing ? 'flex' : 'none';
    });
    refs.contextMenu.querySelectorAll('.menu-roi-dynamic').forEach(function(el) {
      el.style.display = isDrawing ? 'none' : 'flex';
    });
  }

  // 暴露给 ChannelTileView._onContextMenu 使用
  window._showContextMenu = function(x, y, isDrawing, channelId) {
    state.contextMenuTarget = { channelId: channelId };
    showContextMenu(x, y, isDrawing);
  };

  document.addEventListener('click', function(e) {
    if (!refs.contextMenu.contains(e.target)) {
      refs.contextMenu.style.display = 'none';
    }
  });

  // ─── 开始绘制 ──────────────────────────────────────────

  function startDrawing(ruleType) {
    if (!state.contextMenuTarget) return;
    var tile = state.channelTiles.get(state.contextMenuTarget.channelId);
    if (tile) {
      tile.setDrawingState(true, ruleType, ruleType === 'crossing' || ruleType === 'dsl_line');
    }
    refs.contextMenu.style.display = 'none';
  }

  // ─── 菜单完成/取消 ROI 绘制 ──────────────────────────────

  document.getElementById('menu-finish-roi').addEventListener('click', function() {
    if (!state.contextMenuTarget) return;
    var channelId = state.contextMenuTarget.channelId;
    var tile = state.channelTiles.get(channelId);
    if (!tile) return;

    var minPoints = tile.isLineDrawing ? 2 : 3;
    if (tile.currentPoints.length < minPoints) {
      alert(tile.isLineDrawing ? I18n.t('channel.lineMinPoints') : I18n.t('channel.zoneMinPoints'));
      return;
    }

    var typeCfg = state.ruleTypes[tile.currentRuleType] || {};
    var ruleLabels = {
      intrusion: I18n.t('templates.intrusionName'),
      stay: I18n.t('templates.dwellName'),
      loitering: I18n.t('templates.dwellName'),
      count: I18n.t('templates.countName'),
      BL: I18n.t('ruleNodes.filterLabel'),
      blacklist: I18n.t('ruleNodes.filterLabel'),
      crossing: I18n.t('templates.crossForwardName'),
      dsl_line: I18n.t('roi.drawLine'),
    };
    var defaultName = (ruleLabels[tile.currentRuleType] || typeCfg.label || tile.currentRuleType) + '_' + Date.now().toString().slice(-4);
    var zoneName = prompt(I18n.t('roi.namePrompt'), defaultName);
    if (!zoneName) return;

    var config = {};
    if (tile.currentRuleType === 'stay' || tile.currentRuleType === 'loitering') {
      var t = prompt(I18n.t('channel.dwellThreshold'), String(typeCfg.default_params && typeCfg.default_params.duration || '5'));
      if (t) config.duration = parseFloat(t);
    }
    if (typeCfg.default_params) {
      for (var k in typeCfg.default_params) {
        if (!typeCfg.default_params.hasOwnProperty(k)) continue;
        if (!(k in config)) config[k] = typeCfg.default_params[k];
      }
    }

    tile.finishDrawing(zoneName, config);
    if (window.updateRuleList) window.updateRuleList(channelId);
    refs.contextMenu.style.display = 'none';
  });

  document.getElementById('menu-cancel-roi').addEventListener('click', function() {
    if (!state.contextMenuTarget) return;
    var tile = state.channelTiles.get(state.contextMenuTarget.channelId);
    if (tile) tile.cancelDrawing();
    refs.contextMenu.style.display = 'none';
  });

  // ─── ROI 加载与同步 ──────────────────────────────────────

  function loadChannelROI(channelId) {
    var tile = state.channelTiles.get(channelId);
    if (tile) tile.loadROI();
  }

  function syncROIToBackend(channelId) {
    var tile = state.channelTiles.get(channelId);
    if (tile) tile._syncROIToBackend();
  }

  function syncLinesToBackend(channelId) {
    var tile = state.channelTiles.get(channelId);
    if (tile) tile.syncLinesToBackend();
  }

  function loadROIFromBackend(channelId) {
    var tile = state.channelTiles.get(channelId);
    if (tile) tile.loadROIFromBackend();
  }

  // ─── 动态菜单渲染 ──────────────────────────────────────

  function renderDynamicROIButtons() {
    // 保留空函数（原实现已迁移至 ChannelTileView）
  }

  function renderDynamicContextMenu() {
    var menu = refs.contextMenu;
    var header = menu.querySelector('.menu-header');
    menu.querySelectorAll('.menu-roi-dynamic').forEach(function(el) { el.remove(); });
    var icons = { intrusion: '\u{1F3C3}', loitering: '\u23F3', count: '\u{1F522}', blacklist: '\u{1F6E1}' };
    for (var type in state.ruleTypes) {
      if (!state.ruleTypes.hasOwnProperty(type)) continue;
      var cfg = state.ruleTypes[type];
      var item = document.createElement('div');
      item.className = 'menu-item menu-roi-dynamic';
      var menuIcon = document.createElement('span');
      menuIcon.className = 'menu-icon';
      menuIcon.textContent = icons[type] || '\u{1F4CC}';
      var menuText = document.createElement('span');
      menuText.className = 'menu-text';
      menuText.textContent = I18n.t('roi.draw') + ' ' + (cfg.label || type);
      item.appendChild(menuIcon);
      item.appendChild(menuText);
      item.addEventListener('click', function(t) { return function() { startDrawing(t); }; }(type));
      header.after(item);
    }

    // 线段
    var lineItem = document.createElement('div');
    lineItem.className = 'menu-item menu-roi-dynamic';
    var lineIcon = document.createElement('span');
    lineIcon.className = 'menu-icon';
    lineIcon.textContent = '\u2197';
    var lineText = document.createElement('span');
    lineText.className = 'menu-text';
    lineText.textContent = I18n.t('roi.drawLine');
    lineItem.appendChild(lineIcon);
    lineItem.appendChild(lineText);
    lineItem.addEventListener('click', function() { startDrawing('crossing'); });
    header.after(lineItem);

    // 清除 ROI
    var clearItem = document.createElement('div');
    clearItem.className = 'menu-item menu-roi-dynamic';
    clearItem.id = 'menu-clear-roi';
    var clearIcon = document.createElement('span');
    clearIcon.className = 'menu-icon';
    clearIcon.textContent = '\u{1F5D1}\uFE0F';
    var clearText = document.createElement('span');
    clearText.className = 'menu-text';
    clearText.textContent = I18n.t('roi.clear');
    clearItem.appendChild(clearIcon);
    clearItem.appendChild(clearText);

    clearItem.addEventListener('click', function() {
      if (!state.contextMenuTarget) return;
      if (this.dataset.confirming === 'true') {
        var tile = state.channelTiles.get(state.contextMenuTarget.channelId);
        if (tile) {
          var promises = (tile.getSavedPolygons() || []).map(function(p) {
            return Auth.authFetch('/api/v1/scenarios/quick-roi/' + state.contextMenuTarget.channelId + '/' + p.id, {
              method: 'DELETE',
            }).catch(function() {});
          });
          tile.savedPolygons = [];
          Promise.all(promises).then(function() {
            loadChannelROI(state.contextMenuTarget.channelId);
          });
          if (window.updateRuleList) window.updateRuleList(state.contextMenuTarget.channelId);
        }
        this.dataset.confirming = 'false';
        this.querySelector('.menu-text').textContent = I18n.t('roi.clear');
        this.classList.remove('menu-item-danger');
        refs.contextMenu.style.display = 'none';
      } else {
        this.dataset.confirming = 'true';
        this.querySelector('.menu-text').textContent = I18n.t('common.confirm') + '?';
        this.classList.add('menu-item-danger');
        var self = this;
        setTimeout(function() {
          self.dataset.confirming = 'false';
          self.querySelector('.menu-text').textContent = I18n.t('roi.clear');
          self.classList.remove('menu-item-danger');
        }, 5000);
      }
    });

    var oldClear = document.getElementById('menu-clear-roi');
    if (oldClear) oldClear.remove();
    var divider = menu.querySelector('.menu-divider');
    if (divider) {
      divider.before(clearItem);
    } else {
      menu.appendChild(clearItem);
    }
  }

  // ─── 委托函数（供 ChannelTileView 调用） ───────────────

  function drawBbox(stateMeta, channelId, now) {
    var tile = state.channelTiles.get(channelId);
    if (tile) tile._drawBbox(now);
  }

  function drawRoi(stateMeta, channelId) {
    var tile = state.channelTiles.get(channelId);
    if (tile) tile._drawRoi();
  }

  // ─── Bus 事件 ──────────────────────────────────────────

  App.bus.on('roi:saved', function(data) {
    if (window.FlowEditor && window.FlowEditor.isOpen && window.FlowEditor.isOpen() && data.channelId) {
      window.FlowEditor.loadROIForPanel(data.channelId);
      if (window.FlowPanel) window.FlowPanel.refreshROIFields();
    }
  });

  // 暴露到 App 命名空间
  App.startDrawing = startDrawing;
  App.loadChannelROI = loadChannelROI;
  App.syncROIToBackend = syncROIToBackend;
  App.syncLinesToBackend = syncLinesToBackend;
  App.loadROIFromBackend = loadROIFromBackend;
  App.renderDynamicROIButtons = renderDynamicROIButtons;
  App.renderDynamicContextMenu = renderDynamicContextMenu;
  App.drawBbox = drawBbox;
  App.drawRoi = drawRoi;

})(window);
