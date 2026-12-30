/**
 * app.js — 应用引导与主调度（M34 拆分）
 *
 * 职责：应用初始化、通道 tile 管理、通道列表渲染、Flow Editor 集成、window 导出。
 *
 * 拆分后显著缩小的职责范围：
 *   - 移出 → app-state.js（共享状态、DOM 引用、FrontendEventBus）
 *   - 移出 → app-events.js（事件列表、事件详情、目标列表）
 *   - 移出 → app-stats.js（全局统计刷新）
 *   - 移出 → app-commands.js（通道操作命令与菜单）
 *   - 移出 → app-roi.js（ROI 绘制、上下文菜单）
 *   - 移出 → app-profiles.js（场景模板、管道摘要）
 */
(function(global) {
  'use strict';
  var App = global.App || {};

(function () {
    'use strict';

    // ─── 共享状态（定义见 app-state.js） ──────────────────
    var state = App.state;
    var refs  = App.refs;
    var bus   = App.bus;

    // ─── 辅助函数 ──────────────────────────────────────────

    function addChannelTile(channelId) {
        if (state.channelTiles.has(channelId)) return;
        refs.noChannels.style.display = 'none';

        var tile = new ChannelTileView(channelId, {
            gridContainer: refs.grid,
            appConfig: state.appConfig,
            ruleTypes: state.ruleTypes,
            onRemove: function(id) { removeChannel(id); },
            addEvent: function(cid, ev) { App.addEvent(cid, ev); },
            onStatsUpdate: function() { App.updateGlobalStats(); },
        });
        state.channelTiles.set(channelId, tile);

        refs.channelCount.textContent = state.channelTiles.size;
        refs.connStatus.textContent   = I18n.t('status.connected');
        refs.connStatus.className     = 'status-badge connected';
    }

    function removeChannel(channelId) {
        var tile = state.channelTiles.get(channelId);
        if (tile) {
            tile.destroy();
            state.channelTiles.delete(channelId);
        }

        if (state.pipelineChannelId === channelId) {
            state.pipelineChannelId = null;
            state.pipelineStages = [];
            var tag = document.getElementById('pipeline-channel-tag');
            if (tag) tag.textContent = '';
            var container = document.getElementById('pipeline-summary');
            if (container) Utils.setContent(container, Utils.createElement('p', 'no-data', I18n.t('pipeline.selectChannel')));
        }

        if (state.channelTiles.size === 0) {
            refs.noChannels.style.display = '';
            refs.connStatus.textContent   = I18n.t('status.disconnected');
            refs.connStatus.className     = 'status-badge disconnected';
            refs.inferenceFps.textContent = '0';
            refs.systemLatency.textContent = '0';
            var unitSpan0 = document.createElement('span');
            unitSpan0.className = 'unit';
            unitSpan0.textContent = 'ms';
            refs.systemLatency.appendChild(unitSpan0);
            refs.queueSize.textContent    = '0';
            refs.liveCount.textContent    = '0';
            refs.scanCount.textContent    = '0';
            refs.batchCount.textContent   = '0';
        }
        Auth.authFetch('/api/v1/channels/' + channelId, { method: 'DELETE' }).catch(function() {});
    }

    // ─── 规则类型加载 ──────────────────────────────────────

    function loadRuleTypes() {
        Auth.authFetch('/api/v1/rules/types')
            .then(function(r) { return r.json(); })
            .then(function(resp) {
                var data = resp && resp.data ? resp.data : resp;
                if (data.enabled === false) return;
                state.ruleTypes = data.types || {};
                App.renderDynamicROIButtons();
                App.renderDynamicContextMenu();
                bus.emit('ruleTypes:loaded', state.ruleTypes);
            })
            .catch(function() {});
    }

    // ─── 通道状态文本 ──────────────────────────────────────

    function getChannelStatusText(stateStr, desiredState) {
        var stateKey = 'channel.status' + stateStr.charAt(0).toUpperCase() + stateStr.slice(1);
        var stateText = I18n.t(stateKey) !== stateKey ? I18n.t(stateKey) : stateStr;
        if (stateStr !== desiredState && (stateStr === 'starting' || stateStr === 'stopping')) {
            var desiredKey = 'channel.status' + desiredState.charAt(0).toUpperCase() + desiredState.slice(1);
            var desiredText = I18n.t(desiredKey) !== desiredKey ? I18n.t(desiredKey) : desiredState;
            return stateText + ' \u2192 ' + desiredText;
        }
        return stateText;
    }

    // ─── 通道菜单按钮 ──────────────────────────────────────

    function refreshChannelList() {
        Auth.authFetch('/api/v1/channels')
            .then(function(r) { return r.json(); })
            .then(function(resp) {
                var data = resp && resp.data ? resp.data : resp;
                var list = data.channels || [];
                Utils.clearElement(refs.channelList);
                if (list.length === 0) {
                    Utils.setContent(refs.channelList, Utils.createElement('p', 'no-data', I18n.t('channel.noChannels')));
                    return;
                }
                for (var i = 0; i < list.length; i++) {
                    var info = list[i];
                    var id = info.id || info.ID;
                    var stateStr = info.state || 'stopped';
                    var desiredState = info.desired_state || stateStr;
                    var health = info.health || (stateStr === 'running' ? 'healthy' : 'disconnected');
                    var mode = info.mode || '';
                    var fps = info.fps || info.FPS || 0;
                    var source = info.source || '';
                    var errorMsg = info.error || '';

                    var statusClass = stateStr === 'running' ? 'status-live' :
                                      stateStr === 'starting' ? 'status-warning' :
                                      stateStr === 'stopping' ? 'status-warning' :
                                      stateStr === 'failed' ? 'status-error' : 'status-offline';
                    var statusText = getChannelStatusText(stateStr, desiredState);

                    var item = document.createElement('div');
                    item.className = 'channel-item';
                    item.addEventListener('click', function(chId) {
                        return function(e) {
                            if (e.target.closest('.ch-menu-wrapper')) return;
                            document.querySelectorAll('.channel-item').forEach(function(el) { el.classList.remove('selected'); });
                            e.currentTarget.classList.add('selected');
                            loadPipelineStatus(chId);
                        };
                    }(id));

                    var header = document.createElement('div');
                    header.className = 'ch-header';
                    var chIdSpan = document.createElement('span');
                    chIdSpan.className = 'ch-id';
                    chIdSpan.title = source;
                    chIdSpan.textContent = id;
                    var chStatusSpan = document.createElement('span');
                    chStatusSpan.className = 'ch-status ' + statusClass;
                    chStatusSpan.textContent = statusText;
                    header.appendChild(chIdSpan);
                    header.appendChild(chStatusSpan);
                    if (stateStr === 'running' && health !== 'healthy') {
                        var healthSpan = document.createElement('span');
                        healthSpan.className = 'ch-health';
                        healthSpan.textContent = health === 'degraded' ? '\u26A0' : health === 'reconnecting' ? '\u21BB' : health === 'disconnected' ? '\u2715' : health;
                        healthSpan.title = health;
                        header.appendChild(healthSpan);
                    }
                    if (mode && mode !== 'preview' && mode !== 'idle') {
                        var modeSpan = document.createElement('span');
                        modeSpan.className = 'ch-mode';
                        modeSpan.textContent = mode === 'scenario_active' ? '\u25CF' : mode === 'multi_scenario' ? '\u25CF\u25CF' : mode === 'maintenance' ? '\u23F8' : mode;
                        modeSpan.title = mode;
                        header.appendChild(modeSpan);
                    }

                    var loadingEl = document.getElementById('loading-' + id);
                    if (loadingEl) {
                        var textEl = loadingEl.querySelector('.loading-text');
                        if (stateStr === 'starting' && textEl) {
                            textEl.textContent = I18n.t('video.connecting');
                        } else if (stateStr === 'running' && textEl) {
                            textEl.textContent = I18n.t('video.receiving');
                        }
                    }

                    var footer = document.createElement('div');
                    footer.className = 'ch-footer';
                    var fpsSpan = document.createElement('span');
                    fpsSpan.className = 'ch-fps';
                    fpsSpan.textContent = fps.toFixed(1) + ' FPS';
                    footer.appendChild(fpsSpan);

                    // Display mode selector
                    var displayVal = info.display || 'always';
                    var displaySelect = document.createElement('select');
                    displaySelect.className = 'ch-display-select';
                    displaySelect.title = I18n.t('channel.display');
                    var displayOpts = [
                        { value: 'always', label: I18n.t('channel.displayAlways') },
                        { value: 'on_demand', label: I18n.t('channel.displayOnDemand') },
                        { value: 'hidden', label: I18n.t('channel.displayHidden') },
                    ];
                    displayOpts.forEach(function(opt) {
                        var o = document.createElement('option');
                        o.value = opt.value;
                        o.textContent = opt.label;
                        if (opt.value === displayVal) o.selected = true;
                        displaySelect.appendChild(o);
                    });
                    displaySelect.addEventListener('change', function() {
                        Auth.authFetch('/api/v1/channels/' + id, {
                            method: 'PUT',
                            body: { display: displaySelect.value },
                        }).catch(function(e) { console.error('[App] Failed to update display mode:', e); });
                    });
                    displaySelect.addEventListener('click', function(e) { e.stopPropagation(); });
                    footer.appendChild(displaySelect);

                    if (errorMsg) {
                        var errSpan = document.createElement('span');
                        errSpan.className = 'ch-error';
                        errSpan.title = errorMsg;
                        errSpan.textContent = '\u26A0';
                        footer.appendChild(errSpan);
                    }

                    // Menu
                    var menuWrapper = document.createElement('div');
                    menuWrapper.className = 'ch-menu-wrapper';
                    var menuBtn = document.createElement('button');
                    menuBtn.className = 'ch-menu-btn';
                    menuBtn.textContent = '\u22EE';
                    menuBtn.addEventListener('click', function(chId) { return function(e) { App.toggleChannelMenu(chId, e); }; }(id));

                    var menuDiv = document.createElement('div');
                    menuDiv.className = 'ch-menu';
                    menuDiv.id = 'ch-menu-' + id;

                    var viewBtn = document.createElement('button');
                    viewBtn.className = 'ch-menu-item';
                    viewBtn.textContent = I18n.t('channel.view');
                    viewBtn.addEventListener('click', function() { if (!state.channelTiles.has(id)) addChannelTile(id); });

                    var pipeBtn = document.createElement('button');
                    pipeBtn.className = 'ch-menu-item';
                    pipeBtn.textContent = '\u{1F527} Pipeline';
                    pipeBtn.addEventListener('click', function() { loadPipelineStatus(id); });

                    var toggleBtn = document.createElement('button');
                    var pendingAction = state.channelPendingActions[id];
                    var isPending = !!pendingAction;
                    toggleBtn.className = stateStr === 'running' ? 'ch-menu-item ch-menu-warning' : 'ch-menu-item ch-menu-success';
                    if (isPending) {
                        toggleBtn.disabled = true;
                        toggleBtn.textContent = pendingAction === 'start' ? I18n.t('channel.starting') :
                                                pendingAction === 'stop' ? I18n.t('channel.stopping') :
                                                pendingAction === 'reconnect' ? I18n.t('channel.reconnecting') : '';
                    } else {
                        toggleBtn.textContent = stateStr === 'running' ? I18n.t('channel.stopBtn') : I18n.t('channel.startBtn');
                    }
                    toggleBtn.addEventListener('click', function() { stateStr === 'running' ? App.stopChannel(id) : App.startChannel(id); });

                    var reconnectBtn = document.createElement('button');
                    reconnectBtn.className = 'ch-menu-item';
                    if (isPending && pendingAction === 'reconnect') {
                        reconnectBtn.disabled = true;
                        reconnectBtn.textContent = I18n.t('channel.reconnecting');
                    } else {
                        reconnectBtn.textContent = I18n.t('channel.reconnect');
                    }
                    reconnectBtn.addEventListener('click', function() { App.reconnectChannel(id); });

                    var pauseBtn = document.createElement('button');
                    pauseBtn.className = 'ch-menu-item';
                    if (stateStr === 'running' && mode === 'maintenance') {
                        pauseBtn.disabled = pendingAction === 'resume';
                        pauseBtn.textContent = pendingAction === 'resume' ? I18n.t('channel.resuming') : '\u25B6 Resume Inference';
                        pauseBtn.addEventListener('click', function() { App.resumePipeline(id); });
                    } else if (stateStr === 'running') {
                        pauseBtn.disabled = pendingAction === 'pause';
                        pauseBtn.textContent = pendingAction === 'pause' ? I18n.t('channel.pausing') : '\u23F8 Pause Inference';
                        pauseBtn.addEventListener('click', function() { App.pausePipeline(id); });
                    } else {
                        pauseBtn.style.display = 'none';
                    }

                    var divider = document.createElement('div');
                    divider.className = 'ch-menu-divider';
                    var removeBtn = document.createElement('button');
                    removeBtn.className = 'ch-menu-item ch-menu-danger';
                    removeBtn.textContent = I18n.t('channel.remove');
                    removeBtn.addEventListener('click', function() { removeChannel(id); });

                    menuDiv.appendChild(viewBtn);
                    menuDiv.appendChild(pipeBtn);
                    menuDiv.appendChild(toggleBtn);
                    menuDiv.appendChild(reconnectBtn);
                    menuDiv.appendChild(pauseBtn);
                    menuDiv.appendChild(divider);
                    menuDiv.appendChild(removeBtn);
                    menuWrapper.appendChild(menuBtn);
                    menuWrapper.appendChild(menuDiv);
                    footer.appendChild(menuWrapper);
                    item.appendChild(header);
                    item.appendChild(footer);
                    refs.channelList.appendChild(item);

                    if (!state.channelTiles.has(id)) addChannelTile(id);
                }
                refs.channelCount.textContent = list.length;
            })
            .catch(function(e) { console.error('[App] Refresh channels failed:', e); });
    }

    // ─── 定时刷新 ──────────────────────────────────────────

    var scheduleChannelRefresh = function() {
        if (state._channelRefreshTimer) clearTimeout(state._channelRefreshTimer);
        state._channelRefreshTimer = setTimeout(function() {
            refreshChannelList();
            scheduleChannelRefresh();
        }, state.channelRefreshMs);
    };

    window._accelerateChannelRefresh = function() {
        state.channelRefreshMs = 2000;
        setTimeout(function() { state.channelRefreshMs = 5000; }, 30000);
    };

    // ─── Flow Editor 集成 ──────────────────────────────────

    var getActiveChannelId = function() {
        if (state.pipelineChannelId) return state.pipelineChannelId;
        if (state.channelTiles.size > 0) return state.channelTiles.keys().next().value;
        return null;
    };

    document.getElementById('btn-flow-editor').addEventListener('click', function() {
        var channelId = getActiveChannelId();
        if (!channelId) {
            alert(I18n.t('channel.addChannelFirst'));
            return;
        }
        state.flowChannelId = channelId;
        FlowEditor.open(channelId);
    });

    document.getElementById('btn-close-drawer').addEventListener('click', function() {
        FlowEditor.close();
    });

    document.getElementById('btn-flow-deploy').addEventListener('click', function() {
        FlowEditor.deploy();
    });

    document.getElementById('btn-flow-save').addEventListener('click', function() {
        FlowEditor.saveGraph();
    });

    document.getElementById('btn-load-pipeline').addEventListener('click', function() {
        var channelId = state.flowChannelId || getActiveChannelId();
        if (channelId) {
            FlowEditor.loadSavedGraph(channelId);
        }
    });

    document.getElementById('btn-flow-clear').addEventListener('click', function() {
        FlowEditor.clearCanvas();
    });

    document.getElementById('btn-flow-undo').addEventListener('click', function() {
        FlowEditor.undo();
    });

    document.getElementById('btn-flow-redo').addEventListener('click', function() {
        FlowEditor.redo();
    });

    // ─── 快捷键 ──────────────────────────────────────────

    document.addEventListener('keydown', function(e) {
        if (e.ctrlKey && e.shiftKey && e.key === 'F') {
            e.preventDefault();
            if (FlowEditor.isOpen()) {
                FlowEditor.close();
            } else {
                var channelId = getActiveChannelId();
                if (channelId) {
                    state.flowChannelId = channelId;
                    FlowEditor.open(channelId);
                }
            }
        }
        if (FlowEditor.isOpen() && e.ctrlKey && e.key === 'z') {
            e.preventDefault();
            if (e.shiftKey) {
                FlowEditor.redo();
            } else {
                FlowEditor.undo();
            }
        }
    });

    // ─── 通道添加 ──────────────────────────────────────────

    document.getElementById('add-channel-btn').addEventListener('click', function() {
        var channelId = document.getElementById('channel-id').value.trim();
        var url       = document.getElementById('channel-url').value.trim();
        var profile   = document.getElementById('profile-select').value;

        if (!channelId || !url) { alert(I18n.t('channel.fillChannelInfo')); return; }

        var btn = this;
        if (btn.disabled) return;
        btn.disabled = true;
        btn.textContent = I18n.t('channel.adding');

        var body = { id: channelId, source: url };
        if (profile) body.profile = profile;

        Auth.authFetch('/api/v1/channels', { method: 'POST', body: body })
            .then(function(r) {
                if (!r.ok) return r.json().then(function(d) { throw new Error((d.error && d.error.message) || d.error || I18n.t('channel.addFailed')); });
                return r.json();
            })
            .then(function() {
                addChannelTile(channelId);
                document.getElementById('channel-id').value  = '';
                document.getElementById('channel-url').value = '';
                document.getElementById('profile-select').value = '';
                if (window._accelerateChannelRefresh) window._accelerateChannelRefresh();
                refreshChannelList();
                setTimeout(function() { loadPipelineStatus(channelId); }, 500);
            })
            .catch(function(e) { alert(I18n.t('channel.addChannelFailed') + ': ' + e.message); })
            .finally(function() {
                btn.disabled = false;
                btn.textContent = I18n.t('channel.addChannel');
            });
    });

    document.getElementById('refresh-channels-btn').addEventListener('click', refreshChannelList);

    // ─── 系统配置更新 ──────────────────────────────────────

    state.appConfig = { draw_mask: false, target_fps: 20, overlay_draw_bbox: true };
    console.log('[App] Config loaded:', state.appConfig);

    // ─── 其他 DOM 事件 ──────────────────────────────────

    document.querySelectorAll('.filter-btn').forEach(function(btn) {
        btn.addEventListener('click', function() {
            document.querySelectorAll('.filter-btn').forEach(function(b) { b.classList.remove('active'); });
            btn.classList.add('active');
            state.eventFilter = btn.dataset.filter;
            state.pendingCount = 0;
            if (App.renderEventList) {
                // app-events.js 已提供 renderEventList
                App.renderEventList();
            }
        });
    });

    document.getElementById('btn-close-event-detail').addEventListener('click', function() {
        if (refs.eventDetail) refs.eventDetail.style.display = 'none';
    });

    document.getElementById('btn-close-dsl-editor').addEventListener('click', function() {
        RuleEditor.closeEditor();
    });

    document.getElementById('btn-cancel-dsl').addEventListener('click', function() {
        RuleEditor.closeEditor();
    });

    document.getElementById('btn-save-dsl').addEventListener('click', function() {
        RuleEditor.saveRule();
    });

    document.querySelector('#dsl-editor-modal .modal-overlay').addEventListener('click', function() {
        RuleEditor.closeEditor();
    });

    document.getElementById('btn-apply-profile').addEventListener('click', function() {
        App.applyProfileToChannel();
    });

    // ─── 初始化 ──────────────────────────────────────────

    I18n.init().then(function() {
        App.loadProfiles();
        loadRuleTypes();
        refreshChannelList();
        if (window.ScenarioManager) window.ScenarioManager.load();
    });

    scheduleChannelRefresh();

    // ─── Window 导出 ──────────────────────────────────────

    window._viewChannel   = function(id) { if (!state.channelTiles.has(id)) addChannelTile(id); };
    window._removeChannel = function(id) { removeChannel(id); };
    window._loadPipeline  = function(id) { loadPipelineStatus(id); };
    window._toggleMenu    = function(id, e) { App.toggleChannelMenu(id, e); };
    window._startChannel  = function(id) { App.startChannel(id); };
    window._stopChannel   = function(id) { App.stopChannel(id); };
    window._reconnectChannel = function(id) { App.reconnectChannel(id); };
    window._pausePipeline  = function(id) { App.pausePipeline(id); };
    window._resumePipeline = function(id) { App.resumePipeline(id); };

    window.syncROIToBackend   = function(id) { App.syncROIToBackend(id); };
    window.syncLinesToBackend = function(id) { App.syncLinesToBackend(id); };

    // ─── 高亮函数（Flow Editor 集成） ────────────────────

    window.highlightROI = function(zoneId) {
        var canvas = document.querySelector('.roi-canvas');
        if (!canvas) return;
        var tile = null;
        state.channelTiles.forEach(function(t) { tile = t; });
        if (!tile || !tile.getSavedPolygons()) return;
        var savedPolygons = tile.getSavedPolygons();
        var roi = savedPolygons.find(function(p) { return p.id === zoneId && !p.isLine; });
        if (roi && roi.points) {
            var ctx = canvas.getContext('2d');
            ctx.save();
            ctx.strokeStyle = '#00ff00';
            ctx.lineWidth = 3;
            ctx.setLineDash([5, 5]);
            ctx.beginPath();
            roi.points.forEach(function(pt, i) {
                var x = pt[0] * canvas.width;
                var y = pt[1] * canvas.height;
                if (i === 0) ctx.moveTo(x, y);
                else ctx.lineTo(x, y);
            });
            ctx.closePath();
            ctx.stroke();
            ctx.restore();
            setTimeout(function() {
                if (tile && tile.canvasCtx) {
                    tile.canvasCtx.clearRect(0, 0, canvas.width, canvas.height);
                }
            }, 2000);
        }
    };

    window.highlightLine = function(lineId) {
        var canvas = document.querySelector('.roi-canvas');
        if (!canvas) return;
        var tile = null;
        state.channelTiles.forEach(function(t) { tile = t; });
        if (!tile || !tile.getSavedPolygons()) return;
        var savedPolygons = tile.getSavedPolygons();
        var line = savedPolygons.find(function(p) { return p.id === lineId && p.isLine; });
        if (line && line.points && line.points.length >= 2) {
            var ctx = canvas.getContext('2d');
            ctx.save();
            ctx.strokeStyle = '#00ff00';
            ctx.lineWidth = 3;
            ctx.setLineDash([5, 5]);
            ctx.beginPath();
            ctx.moveTo(line.points[0][0] * canvas.width, line.points[0][1] * canvas.height);
            ctx.lineTo(line.points[1][0] * canvas.width, line.points[1][1] * canvas.height);
            ctx.stroke();
            ctx.restore();
            setTimeout(function() {
                if (tile && tile.canvasCtx) {
                    tile.canvasCtx.clearRect(0, 0, canvas.width, canvas.height);
                }
            }, 2000);
        }
    };

})();

  global.App = App;
})(window);
