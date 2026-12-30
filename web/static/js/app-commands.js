/**
 * app-commands.js — 通道操作命令与菜单（M34 拆分）
 *
 * 依赖：app-state.js / app-events.js（App.state / App.refs）
 * 加载顺序：在 app-state.js 之后，app.js 之前。
 */
(function(global) {
  'use strict';
  var App = global.App || {};
  var state = App.state;

  // ─── 通道操作 ──────────────────────────────────────────

  function startChannel(id) {
    state.channelPendingActions[id] = 'start';
    refreshChannelList();
    Auth.authFetch('/api/v1/channels/' + id + '/start', { method: 'POST' })
      .then(function(r) {
        return r.json().then(function(d) {
          if (!r.ok) throw new Error((d.error && d.error.message) || d.error || I18n.t('scenario.deployFailed'));
          return d;
        });
      })
      .catch(function(e) { alert(I18n.t('scenario.deployFailed') + ': ' + e.message); })
      .finally(function() { delete state.channelPendingActions[id]; refreshChannelList(); });
  }

  function stopChannel(id) {
    state.channelPendingActions[id] = 'stop';
    refreshChannelList();
    Auth.authFetch('/api/v1/channels/' + id + '/stop', { method: 'POST' })
      .then(function(r) {
        return r.json().then(function(d) {
          if (!r.ok) throw new Error((d.error && d.error.message) || d.error || I18n.t('scenario.stopFailed'));
          return d;
        });
      })
      .catch(function(e) { alert(I18n.t('scenario.stopFailed') + ': ' + e.message); })
      .finally(function() { delete state.channelPendingActions[id]; refreshChannelList(); });
  }

  function reconnectChannel(id) {
    state.channelPendingActions[id] = 'reconnect';
    refreshChannelList();
    Auth.authFetch('/api/v1/channels/' + id + '/reconnect', { method: 'POST' })
      .then(function(r) { return r.json(); })
      .catch(function(e) { alert('Reconnect failed: ' + e.message); })
      .finally(function() { delete state.channelPendingActions[id]; refreshChannelList(); });
  }

  function pausePipeline(id) {
    closeChannelMenu(id);
    state.channelPendingActions[id] = 'pause';
    refreshChannelList();
    Auth.authFetch('/api/v1/channels/' + id + '/pipeline/pause', { method: 'POST' })
      .then(function(r) { return r.json(); })
      .then(function() { refreshChannelList(); })
      .catch(function(e) { alert('Pause failed: ' + e.message); })
      .finally(function() { delete state.channelPendingActions[id]; refreshChannelList(); });
  }

  function resumePipeline(id) {
    closeChannelMenu(id);
    state.channelPendingActions[id] = 'resume';
    refreshChannelList();
    Auth.authFetch('/api/v1/channels/' + id + '/pipeline/resume', { method: 'POST' })
      .then(function(r) { return r.json(); })
      .then(function() { refreshChannelList(); })
      .catch(function(e) { alert('Resume failed: ' + e.message); })
      .finally(function() { delete state.channelPendingActions[id]; refreshChannelList(); });
  }

  // ─── 通道菜单 ──────────────────────────────────────────

  function closeChannelMenu(id) {
    var menu = document.getElementById('ch-menu-' + id);
    if (menu) {
      menu.classList.remove('show');
      menu.style.top = '';
      menu.style.left = '';
    }
    state.activeMenuId = null;
  }

  function toggleChannelMenu(id, event) {
    event.stopPropagation();
    if (state.activeMenuId && state.activeMenuId !== id) {
      closeChannelMenu(state.activeMenuId);
    }
    var menu = document.getElementById('ch-menu-' + id);
    if (menu) {
      var showing = !menu.classList.contains('show');
      if (showing) {
        var btn = event.currentTarget;
        var rect = btn.getBoundingClientRect();
        menu.style.top = (rect.bottom + 4) + 'px';
        menu.style.left = (rect.right - 140) + 'px';
      }
      menu.classList.toggle('show');
      state.activeMenuId = showing ? id : null;
    }
  }

  // ─── 全局点击/滚动关闭菜单 ─────────────────────────────

  document.addEventListener('click', function(e) {
    if (state.activeMenuId && !e.target.closest('.ch-menu') && !e.target.closest('.ch-menu-btn')) {
      closeChannelMenu(state.activeMenuId);
    }
  });

  window.addEventListener('scroll', function() {
    if (state.activeMenuId) closeChannelMenu(state.activeMenuId);
  }, true);

  window.addEventListener('resize', function() {
    if (state.activeMenuId) closeChannelMenu(state.activeMenuId);
  });

  // 暴露到 App 命名空间
  App.startChannel = startChannel;
  App.stopChannel = stopChannel;
  App.reconnectChannel = reconnectChannel;
  App.pausePipeline = pausePipeline;
  App.resumePipeline = resumePipeline;
  App.closeChannelMenu = closeChannelMenu;
  App.toggleChannelMenu = toggleChannelMenu;

})(window);
