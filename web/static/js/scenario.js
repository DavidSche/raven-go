(function(global) {
  'use strict';
  var App = global.App || {};

(function () {
    'use strict';

    var scenarios = [];
    var editScenarioId = null;
    var editBindings = [];
    var editSpatialAssets = [];
    var editRules = [];
    var editActions = [];
    var availableChannels = [];
    var actionTypeRegistry = {};
    var _scenarioPendingActions = {};

    function loadScenarios() {
        Auth.authFetch('/api/v1/scenarios')
            .then(function (r) { return r.ok ? r.json() : null; })
            .then(function (resp) {
                if (!resp) return;
                var data = resp && resp.data ? resp.data : resp;
                scenarios = data.items || [];
                renderScenarioList();
            })
            .catch(function () {});
    }

    function loadAvailableChannels() {
        Auth.authFetch('/api/v1/channels')
            .then(function (r) { return r.ok ? r.json() : null; })
            .then(function (resp) {
                if (!resp) return;
                var data = resp && resp.data ? resp.data : resp;
                availableChannels = data.channels || [];
            })
            .catch(function () {});
    }

    function loadActionTypes() {
        Auth.authFetch('/api/v1/action-types')
            .then(function (r) { return r.ok ? r.json() : null; })
            .then(function (resp) {
                if (!resp) return;
                var data = resp && resp.data ? resp.data : resp;
                var types = data.action_types || [];
                actionTypeRegistry = {};
                types.forEach(function (t) {
                    // Support both legacy format (t.type) and new format (t.name mapped to t.type)
                    var actionType = t.type || t.name || '';
                    if (!actionType) return;
                    actionTypeRegistry[actionType] = t;
                    // Ensure t.type is set for downstream code
                    if (!t.type) t.type = actionType;
                });
            })
            .catch(function () {});
    }

    function renderScenarioList() {
        var container = document.getElementById('scenario-list');
        if (!container) return;

        if (scenarios.length === 0) {
            Utils.setContent(container, Utils.createElement("p", "no-data", I18n.t("scenario.noScenarios")));
            return;
        }

        var html = '';
        scenarios.forEach(function (sc) {
            var statusClass = sc.status === 'active' ? 'status-active' : (sc.status === 'paused' ? 'status-paused' : 'status-draft');
            var statusLabel = sc.status === 'active' ? I18n.t('scenario.active') : (sc.status === 'paused' ? I18n.t('scenario.paused') : I18n.t('scenario.draft'));
            var channelCount = (sc.channel_bindings || sc.channel_refs || []).length;
            html += '<div class="scenario-item" data-id="' + Utils.escHtml(sc.id) + '">' +
                '<div class="scenario-item-header">' +
                    '<span class="scenario-name">' + Utils.escHtml(sc.name || sc.id) + '</span>' +
                    '<span class="scenario-status ' + statusClass + '">' + statusLabel + '</span>' +
                '</div>' +
                '<div class="scenario-item-meta">' +
                    '<span>' + I18n.t('scenario.channels') + ': ' + channelCount + '</span>' +
                    '<span>' + I18n.t('scenario.rules') + ': ' + (sc.rules || []).length + '</span>' +
                '</div>';
                    var scPending = _scenarioPendingActions[sc.id];
                    var isDeploying = scPending === 'deploy';
                    var isStopping = scPending === 'stop';
                    var isDeleting = scPending === 'delete';
                    var stopBtn = '<button class="btn-sm btn-stop-scenario" data-id="' + Utils.escHtml(sc.id) + '"' + (isStopping ? ' disabled' : '') + '>' + (isStopping ? I18n.t('scenario.stopping') : I18n.t('scenario.stop')) + '</button>';
                    var deployBtn = '<button class="btn-sm btn-deploy-scenario" data-id="' + Utils.escHtml(sc.id) + '"' + (isDeploying ? ' disabled' : '') + '>' + (isDeploying ? I18n.t('scenario.deploying') : I18n.t('scenario.deploy')) + '</button>';
                    html += '<div class="scenario-item-actions">' +
                    (sc.status === 'active' ? stopBtn : deployBtn) +
                    '<button class="btn-sm btn-status-scenario" data-id="' + Utils.escHtml(sc.id) + '">' + I18n.t('scenario.statusBtn') + '</button>' +
                    '<button class="btn-sm btn-edit-scenario" data-id="' + Utils.escHtml(sc.id) + '">' + I18n.t('scenario.edit') + '</button>' +
                    '<button class="btn-sm btn-delete-scenario" data-id="' + Utils.escHtml(sc.id) + '"' + (isDeleting ? ' disabled' : '') + '>' + (isDeleting ? I18n.t('scenario.deleting') : I18n.t('scenario.delete')) + '</button>' +
                '</div>' +
            '</div>';
        });
        container.innerHTML = html;

        container.querySelectorAll('.btn-deploy-scenario').forEach(function (btn) {
            btn.addEventListener('click', function () { deployScenario(btn.dataset.id); });
        });
        container.querySelectorAll('.btn-stop-scenario').forEach(function (btn) {
            btn.addEventListener('click', function () { stopScenario(btn.dataset.id); });
        });
        container.querySelectorAll('.btn-status-scenario').forEach(function (btn) {
            btn.addEventListener('click', function () { showScenarioStatus(btn.dataset.id); });
        });
        container.querySelectorAll('.btn-edit-scenario').forEach(function (btn) {
            btn.addEventListener('click', function () { editScenario(btn.dataset.id); });
        });
        container.querySelectorAll('.btn-delete-scenario').forEach(function (btn) {
            btn.addEventListener('click', function () { deleteScenario(btn.dataset.id); });
        });
    }

    function openCreateModal() {
        editScenarioId = null;
        editBindings = [];
        editSpatialAssets = [];
        editRules = [];
        editActions = [];
        document.getElementById('scenario-modal-title').textContent = I18n.t('scenario.createTitle');
        document.getElementById('scenario-name').value = '';
        document.getElementById('scenario-desc').value = '';
        renderBindings();
        renderSpatialAssets();
        renderScenarioRules();
        renderScenarioActions();
        document.getElementById('scenario-modal').classList.remove('hidden');
    }

    function editScenario(id) {
        Auth.authFetch('/api/v1/scenarios/' + id)
            .then(function (r) { return r.ok ? r.json() : null; })
            .then(function (resp) {
                if (!resp) return;
                var sc = resp && resp.data ? resp.data : resp;
                editScenarioId = sc.id;
                document.getElementById('scenario-modal-title').textContent = I18n.t('scenario.editTitle');
                document.getElementById('scenario-name').value = sc.name || '';
                document.getElementById('scenario-desc').value = sc.description || '';
                editBindings = (sc.channel_bindings || []).map(function (b) {
                    return {
                        channel_id: b.channel_id || b.channelId || '',
                        profile: b.profile || '',
                        is_primary: b.is_primary || b.isPrimary || false,
                        model_key: b.model_key || b.modelKey || ''
                    };
                });
                editSpatialAssets = (sc.spatial_assets || []).map(function (a) {
                    return {
                        id: a.id || '',
                        name: a.name || '',
                        type: a.type || 'polygon',
                        points: a.points || [],
                        metadata: a.metadata || {}
                    };
                });
                editRules = sc.rules || [];
                editActions = sc.actions || [];
                renderBindings();
                renderSpatialAssets();
                renderScenarioRules();
                renderScenarioActions();
                document.getElementById('scenario-modal').classList.remove('hidden');
            })
            .catch(function () {});
    }

    function saveScenario() {
        var name = document.getElementById('scenario-name').value.trim();
        if (!name) {
            alert(I18n.t('scenario.nameRequired'));
            return;
        }

        var saveBtn = document.getElementById('btn-save-scenario');
        if (saveBtn.disabled) return;
        saveBtn.disabled = true;
        saveBtn.textContent = I18n.t('scenario.saving');

        var payload = {
            id: editScenarioId || 'sc_' + Date.now(),
            name: name,
            description: document.getElementById('scenario-desc').value.trim(),
            status: editScenarioId ? undefined : 'draft',
            channel_bindings: editBindings,
            spatial_assets: editSpatialAssets,
            rules: editRules,
            actions: editActions
        };

        var url = editScenarioId
            ? '/api/v1/scenarios/' + editScenarioId
            : '/api/v1/scenarios';
        var method = editScenarioId ? 'PUT' : 'POST';

        Auth.authFetch(url, {
            method: method,
            body: payload
        }).then(function (r) {
            if (!r.ok) return r.json().then(function (d) { throw new Error((d.error && d.error.message) || I18n.t('scenario.saveFailedShort')); });
            document.getElementById('scenario-modal').classList.add('hidden');
            loadScenarios();
        }).catch(function (e) {
            alert(I18n.t('scenario.saveFailed') + ': ' + e.message);
        }).finally(function () {
            saveBtn.disabled = false;
            // Restore save button text: use common.save for new, or just keep original
            saveBtn.textContent = I18n.t('common.save');
        });
    }

    function deployScenario(id) {
        if (_scenarioPendingActions[id]) return;
        _scenarioPendingActions[id] = 'deploy';
        renderScenarioList();
        Auth.authFetch('/api/v1/scenarios/' + id + '/deploy', { method: 'POST' })
            .then(function (r) {
                if (!r.ok) return r.json().then(function (d) { throw new Error((d.error && d.error.message) || I18n.t('scenario.deployFailed')); });
            })
            .catch(function (e) { alert(I18n.t('scenario.deployFailed') + ': ' + e.message); })
            .finally(function () {
                delete _scenarioPendingActions[id];
                loadScenarios();
            });
    }

    function stopScenario(id) {
        if (_scenarioPendingActions[id]) return;
        _scenarioPendingActions[id] = 'stop';
        renderScenarioList();
        Auth.authFetch('/api/v1/scenarios/' + id + '/stop', { method: 'POST' })
            .then(function (r) {
                if (!r.ok) return r.json().then(function (d) { throw new Error((d.error && d.error.message) || I18n.t('scenario.stopFailed')); });
            })
            .catch(function (e) { alert(I18n.t('scenario.stopFailed') + ': ' + e.message); })
            .finally(function () {
                delete _scenarioPendingActions[id];
                loadScenarios();
            });
    }

    function deleteScenario(id) {
        if (!confirm(I18n.t('scenario.deleteConfirm'))) return;
        if (_scenarioPendingActions[id]) return;
        _scenarioPendingActions[id] = 'delete';
        renderScenarioList();
        Auth.authFetch('/api/v1/scenarios/' + id, { method: 'DELETE' })
            .then(function (r) {
                if (!r.ok) return r.json().then(function (d) { throw new Error((d.error && d.error.message) || I18n.t('scenario.deleteFailed')); });
                loadScenarios();
            })
            .catch(function (e) { alert(I18n.t('scenario.deleteFailed') + ': ' + e.message); })
            .finally(function () {
                delete _scenarioPendingActions[id];
                loadScenarios();
            });
    }

    function showScenarioStatus(id) {
        Auth.authFetch('/api/v1/scenarios/' + id + '/status')
            .then(function (r) { return r.ok ? r.json() : null; })
            .then(function (resp) {
                if (!resp) return;
                var data = resp && resp.data ? resp.data : resp;
                renderScenarioStatus(data);
                document.getElementById('scenario-status-modal').classList.remove('hidden');
            })
            .catch(function () {});
    }

    function renderScenarioStatus(data) {
        var body = document.getElementById('scenario-status-body');
        document.getElementById('scenario-status-title').textContent = I18n.t('scenario.statusTitle') + ' - ' + (data.name || data.id);

        var html = '<div class="status-overview">' +
            '<div class="status-row"><span class="status-label">' + I18n.t('scenario.status') + '</span><span class="status-value">' + Utils.escHtml(data.status) + '</span></div>' +
            '<div class="status-row"><span class="status-label">' + I18n.t('scenario.activeRules') + '</span><span class="status-value">' + (data.active_rules || 0) + '</span></div>' +
            '<div class="status-row"><span class="status-label">' + I18n.t('scenario.roiCount') + '</span><span class="status-value">' + (data.roi_count || 0) + '</span></div>' +
            '<div class="status-row"><span class="status-label">' + I18n.t('scenario.ruleCount') + '</span><span class="status-value">' + (data.rule_count || 0) + '</span></div>' +
            '<div class="status-row"><span class="status-label">' + I18n.t('scenario.actionCount') + '</span><span class="status-value">' + (data.action_count || 0) + '</span></div>' +
        '</div>';

        if (data.channels && data.channels.length > 0) {
            html += '<h4 style="margin-top:16px;">' + I18n.t('scenario.channelStatus') + '</h4>';
            data.channels.forEach(function (ch) {
                var chState = ch.state || ch.status || '';
                var chStatusText = chState === 'running' ? I18n.t('channel.statusRunning') :
                                  chState === 'starting' ? I18n.t('channel.statusConnecting') :
                                  chState === 'stopping' ? I18n.t('channel.statusStopping') :
                                  chState === 'failed' ? I18n.t('channel.statusError') :
                                  chState === 'offline' ? I18n.t('channel.statusOffline') :
                                  I18n.t('channel.statusStopped');
                html += '<div class="status-row"><span class="status-label">' + Utils.escHtml(ch.channel_id) + '</span><span class="status-value">' + Utils.escHtml(chStatusText) + '</span></div>';
            });
        }

        if (data.runtime) {
            html += '<h4 style="margin-top:16px;">' + I18n.t('scenario.runtimeStatus') + '</h4>';
            var runtimeKeys = Object.keys(data.runtime);
            runtimeKeys.forEach(function (channelID) {
                var rt = data.runtime[channelID];
                html += '<div class="runtime-info">' +
                    '<div class="status-row"><span class="status-label">' + I18n.t('scenario.channelLabel') + ' ' + Utils.escHtml(channelID) + '</span><span class="status-value">' + I18n.t('scenario.mode') + ': ' + Utils.escHtml(rt.mode) + ' | ' + I18n.t('scenario.status') + ': ' + Utils.escHtml(rt.status) + '</span></div>';
                if (rt.task_pipelines && rt.task_pipelines.length > 0) {
                    rt.task_pipelines.forEach(function (tp) {
                        html += '<div class="status-row" style="padding-left:20px;"><span class="status-label">' + Utils.escHtml(tp.task_type) + '</span><span class="status-value">' + Utils.escHtml(tp.status) + ' | FPS: ' + (tp.fps || 0).toFixed(1) + '</span></div>';
                    });
                }
                html += '<div class="status-row" style="padding-left:20px;"><span class="status-label">' + I18n.t('scenario.cacheSize') + '</span><span class="status-value">' + (rt.overlay_cache_size || 0) + '</span></div>';
                html += '</div>';
            });
        }

        if (data.runtime) {
            var runtimeEntries = Object.entries(data.runtime);
            var hasTaskPipelines = runtimeEntries.some(function (entry) {
                return entry[1].task_pipelines && entry[1].task_pipelines.length > 0;
            });
            if (hasTaskPipelines) {
                html += '<h4 style="margin-top:16px;">' + I18n.t('scenario.taskPipeline') + '</h4>';
                runtimeEntries.forEach(function (entry) {
                    var channelID = entry[0];
                    var rt = entry[1];
                    if (rt.task_pipelines && rt.task_pipelines.length > 0) {
                        rt.task_pipelines.forEach(function (tp) {
                            html += '<div class="status-row"><span class="status-label">' + I18n.t('scenario.channelLabel') + ' ' + Utils.escHtml(channelID) + ' / ' + Utils.escHtml(tp.task_type) + '</span><span class="status-value">' + Utils.escHtml(tp.status) + ' | FPS: ' + (tp.fps || 0).toFixed(1) + '</span></div>';
                        });
                    }
                });
            }
        }

        body.innerHTML = html;
    }

    function renderBindings() {
        var container = document.getElementById('scenario-channel-bindings');
        if (!container) return;

        var html = '';
        editBindings.forEach(function (b, i) {
            var displayVal = b.display || 'always';
            html += '<div class="binding-item" data-idx="' + i + '">' +
                '<select class="binding-channel" data-idx="' + i + '">' +
                    '<option value="">' + I18n.t('scenario.selectChannel') + '</option>' +
                    availableChannels.map(function (ch) {
                        return '<option value="' + Utils.escHtml(ch.id) + '"' + (b.channel_id === ch.id ? ' selected' : '') + '>' + Utils.escHtml(ch.id) + '</option>';
                    }).join('') +
                '</select>' +
                '<input type="text" class="binding-profile" data-idx="' + i + '" value="' + Utils.escHtml(b.profile) + '" placeholder="Profile">' +
                '<input type="text" class="binding-model" data-idx="' + i + '" value="' + Utils.escHtml(b.model_key) + '" placeholder="Model Key">' +
                '<select class="binding-display" data-idx="' + i + '">' +
                    '<option value="always"' + (displayVal === 'always' ? ' selected' : '') + '>Always visible</option>' +
                    '<option value="on_demand"' + (displayVal === 'on_demand' ? ' selected' : '') + '>On demand</option>' +
                    '<option value="hidden"' + (displayVal === 'hidden' ? ' selected' : '') + '>Hidden</option>' +
                '</select>' +
                '<label class="radio-label"><input type="checkbox" class="binding-primary" data-idx="' + i + '"' + (b.is_primary ? ' checked' : '') + '>' + I18n.t('scenario.primaryChannel') + '</label>' +
                '<button class="btn-remove" data-remove-binding="' + i + '">✕</button>' +
            '</div>';
        });
        container.innerHTML = html;

        container.querySelectorAll('.binding-channel').forEach(function (sel) {
            sel.addEventListener('change', function (e) {
                editBindings[parseInt(e.target.dataset.idx)].channel_id = e.target.value;
            });
        });
        container.querySelectorAll('.binding-profile').forEach(function (inp) {
            inp.addEventListener('input', function (e) {
                editBindings[parseInt(e.target.dataset.idx)].profile = e.target.value;
            });
        });
        container.querySelectorAll('.binding-model').forEach(function (inp) {
            inp.addEventListener('input', function (e) {
                editBindings[parseInt(e.target.dataset.idx)].model_key = e.target.value;
            });
        });
        container.querySelectorAll('.binding-display').forEach(function (sel) {
            sel.addEventListener('change', function (e) {
                editBindings[parseInt(e.target.dataset.idx)].display = e.target.value;
            });
        });
        container.querySelectorAll('.binding-primary').forEach(function (cb) {
            cb.addEventListener('change', function (e) {
                editBindings[parseInt(e.target.dataset.idx)].is_primary = e.target.checked;
            });
        });
        container.querySelectorAll('[data-remove-binding]').forEach(function (btn) {
            btn.addEventListener('click', function () {
                editBindings.splice(parseInt(btn.dataset.removeBinding), 1);
                renderBindings();
            });
        });
    }

    function renderSpatialAssets() {
        var container = document.getElementById('scenario-spatial-assets');
        if (!container) return;

        if (editSpatialAssets.length === 0) {
            Utils.setContent(container, Utils.createElement("p", "no-data", I18n.t("scenario.noSpatial")));
            return;
        }

        var html = '';
        editSpatialAssets.forEach(function (a, i) {
            html += '<div class="spatial-asset-item" data-idx="' + i + '">' +
                '<input type="text" class="asset-name" data-idx="' + i + '" value="' + Utils.escHtml(a.name) + '" placeholder="' + I18n.t('roi.zoneName') + '">' +
                '<select class="asset-type" data-idx="' + i + '">' +
                    '<option value="polygon"' + (a.type === 'polygon' ? ' selected' : '') + '>' + I18n.t('scenario.polygon') + '</option>' +
                    '<option value="line"' + (a.type === 'line' ? ' selected' : '') + '>' + I18n.t('scenario.line') + '</option>' +
                '</select>' +
                '<span class="asset-point-count">' + (a.points ? a.points.length : 0) + ' ' + I18n.t('scenario.points') + '</span>' +
                '<button class="btn-remove" data-remove-asset="' + i + '">✕</button>' +
            '</div>';
        });
        container.innerHTML = html;

        container.querySelectorAll('.asset-name').forEach(function (inp) {
            inp.addEventListener('input', function (e) {
                editSpatialAssets[parseInt(e.target.dataset.idx)].name = e.target.value;
            });
        });
        container.querySelectorAll('.asset-type').forEach(function (sel) {
            sel.addEventListener('change', function (e) {
                editSpatialAssets[parseInt(e.target.dataset.idx)].type = e.target.value;
            });
        });
        container.querySelectorAll('[data-remove-asset]').forEach(function (btn) {
            btn.addEventListener('click', function () {
                editSpatialAssets.splice(parseInt(btn.dataset.removeAsset), 1);
                renderSpatialAssets();
            });
        });
    }

    function renderScenarioRules() {
        var container = document.getElementById('scenario-rules');
        if (!container) return;

        if (editRules.length === 0) {
            Utils.setContent(container, Utils.createElement("p", "no-data", I18n.t("scenario.noRules")));
            return;
        }

        var html = '';
        editRules.forEach(function (r, i) {
            html += '<div class="rule-item" data-idx="' + i + '">' +
                '<span class="rule-name">' + Utils.escHtml(r.name || r.id || 'Rule ' + (i + 1)) + '</span>' +
                '<span class="rule-status">' + (r.enabled !== false ? I18n.t('scenario.enabled') : I18n.t('scenario.disabled')) + '</span>' +
                '<button class="btn-remove" data-remove-rule="' + i + '">✕</button>' +
            '</div>';
        });
        container.innerHTML = html;

        container.querySelectorAll('[data-remove-rule]').forEach(function (btn) {
            btn.addEventListener('click', function () {
                editRules.splice(parseInt(btn.dataset.removeRule), 1);
                renderScenarioRules();
            });
        });
    }

    function renderScenarioActions() {
        var container = document.getElementById('scenario-actions-list');
        if (!container) return;

        if (editActions.length === 0) {
            Utils.setContent(container, Utils.createElement("p", "no-data", I18n.t("scenario.noActions")));
            return;
        }

        var html = '';
        editActions.forEach(function (a, i) {
            html += '<div class="action-item" data-idx="' + i + '">' +
                '<div class="action-header">' +
                    '<select class="sc-action-type" data-idx="' + i + '">' +
                        buildScenarioActionOptions(a.type) +
                    '</select>' +
                    '<button class="btn-remove" data-remove-action="' + i + '">✕</button>' +
                '</div>' +
                '<div class="action-params">';

            var regType = actionTypeRegistry[a.type];
            if (regType && regType.params && regType.params.length > 0) {
                regType.params.forEach(function (p) {
                    var val = a.params ? a.params[p.key] : undefined;
                    if (val === undefined && p.default !== undefined && p.default !== null) {
                        val = p.default;
                    }
                    html += renderScenarioActionParam(i, p, val);
                });
            } else {
                var params = a.params || {};
                for (var k in params) {
                    if (!params.hasOwnProperty(k)) continue;
                    html += '<div class="form-row"><label>' + Utils.escHtml(k) + '</label>' +
                        '<input type="text" class="sc-action-param" data-idx="' + i + '" data-param="' + k + '"' +
                        ' value="' + Utils.escHtml(params[k]) + '"></div>';
                }
            }

            html += '</div></div>';
        });
        container.innerHTML = html;

        container.querySelectorAll('.sc-action-type').forEach(function (sel) {
            sel.addEventListener('change', function (e) {
                var idx = parseInt(e.target.dataset.idx);
                var newType = e.target.value;
                var regType = actionTypeRegistry[newType];
                var defaultParams = {};
                if (regType && regType.params) {
                    regType.params.forEach(function (p) {
                        defaultParams[p.key] = p.default !== undefined && p.default !== null ? p.default : '';
                    });
                }
                editActions[idx].type = newType;
                editActions[idx].params = defaultParams;
                renderScenarioActions();
            });
        });

        container.querySelectorAll('.sc-action-param').forEach(function (input) {
            input.addEventListener('change', function (e) {
                var idx = parseInt(e.target.dataset.idx);
                var param = e.target.dataset.param;
                if (editActions[idx] && editActions[idx].params) {
                    var regType = actionTypeRegistry[editActions[idx].type];
                    var paramDef = null;
                    if (regType && regType.params) {
                        regType.params.forEach(function (p) {
                            if (p.key === param) paramDef = p;
                        });
                    }
                    var value = e.target.value;
                    if (paramDef && paramDef.type === 'number') {
                        value = parseFloat(value) || 0;
                    }
                    editActions[idx].params[param] = value;
                }
            });
        });

        container.querySelectorAll('[data-remove-action]').forEach(function (btn) {
            btn.addEventListener('click', function () {
                editActions.splice(parseInt(btn.dataset.removeAction), 1);
                renderScenarioActions();
            });
        });
    }

    function buildScenarioActionOptions(selectedType) {
        var html = '';
        for (var key in actionTypeRegistry) {
            if (!actionTypeRegistry.hasOwnProperty(key)) continue;
            var t = actionTypeRegistry[key];
            html += '<option value="' + key + '"' + (selectedType === key ? ' selected' : '') + '>' +
                (t.icon ? t.icon + ' ' : '') + Utils.escHtml(t.label || key) + '</option>';
        }
        if (!actionTypeRegistry[selectedType]) {
            html += '<option value="' + Utils.escHtml(selectedType) + '" selected>' + Utils.escHtml(selectedType) + '</option>';
        }
        return html;
    }

    function renderScenarioActionParam(idx, paramDef, paramValue) {
        if (paramDef.options && paramDef.options.length > 0) {
            return '<div class="form-row">' +
                '<label>' + Utils.escHtml(paramDef.label || paramDef.key) + '</label>' +
                '<select class="sc-action-param" data-idx="' + idx + '" data-param="' + paramDef.key + '">' +
                    paramDef.options.map(function (o) {
                        return '<option value="' + o + '"' + (paramValue === o ? ' selected' : '') + '>' + o + '</option>';
                    }).join('') +
                '</select></div>';
        }
        if (paramDef.type === 'number') {
            return '<div class="form-row">' +
                '<label>' + Utils.escHtml(paramDef.label || paramDef.key) + '</label>' +
                '<input type="number" class="sc-action-param" data-idx="' + idx + '" data-param="' + paramDef.key + '"' +
                    ' value="' + (paramValue !== undefined ? paramValue : (paramDef.default || '')) + '"' +
                    ' step="' + (paramDef.step || 1) + '"' +
                    ' min="' + (paramDef.min !== undefined && paramDef.min !== null ? paramDef.min : 0) + '"' +
                    (paramDef.max !== undefined && paramDef.max !== null ? ' max="' + paramDef.max + '"' : '') + '></div>';
        }
        if (paramDef.type === 'url') {
            return '<div class="form-row">' +
                '<label>' + Utils.escHtml(paramDef.label || paramDef.key) + '</label>' +
                '<input type="url" class="sc-action-param" data-idx="' + idx + '" data-param="' + paramDef.key + '"' +
                    ' value="' + (paramValue !== undefined ? paramValue : (paramDef.default || '')) + '"' +
                    ' placeholder="https://..."></div>';
        }
        if (paramDef.type === 'secret') {
            return '<div class="form-row">' +
                '<label>' + Utils.escHtml(paramDef.label || paramDef.key) + '</label>' +
                '<input type="password" class="sc-action-param" data-idx="' + idx + '" data-param="' + paramDef.key + '"' +
                    ' value="' + (paramValue !== undefined ? paramValue : (paramDef.default || '')) + '"></div>';
        }
        return '<div class="form-row">' +
            '<label>' + Utils.escHtml(paramDef.label || paramDef.key) + '</label>' +
            '<input type="text" class="sc-action-param" data-idx="' + idx + '" data-param="' + paramDef.key + '"' +
                ' value="' + (paramValue !== undefined ? paramValue : (paramDef.default || '')) + '"></div>';
    }

    function buildActionDesc(action) {
        var desc = action.type || '';
        var params = action.params || action.config || {};
        var parts = [];
        for (var k in params) {
            if (!params.hasOwnProperty(k)) continue;
            parts.push(k + '=' + params[k]);
        }
        if (parts.length > 0) desc += ' (' + parts.join(', ') + ')';
        return desc;
    }

    function addBinding() {
        editBindings.push({ channel_id: '', profile: '', is_primary: false, model_key: '' });
        renderBindings();
    }

    function addSpatialAsset() {
        editSpatialAssets.push({
            id: 'roi_' + Date.now(),
            name: '',
            type: 'polygon',
            points: [],
            metadata: {}
        });
        renderSpatialAssets();
    }

    function addScenarioRule() {
        editRules.push({
            id: 'rule_' + Date.now(),
            name: I18n.t('scenario.newRule'),
            enabled: true,
            trigger: { event: 'intrusion', enabled: true },
            when: { all: [{ fact: 'class', operator: '==', value: 'person' }] },
            then: [{ action: 'alert', params: { event_type: 'intrusion', cooldown: 5.0 } }]
        });
        renderScenarioRules();
    }

    function addScenarioAction() {
        editActions.push({
            id: 'action_' + Date.now(),
            name: I18n.t('scenario.webhookPush'),
            type: 'webhook',
            params: { url: '', method: 'POST' }
        });
        renderScenarioActions();
    }

    function init() {
        var createBtn = document.getElementById('btn-create-scenario');
        if (createBtn) {
            createBtn.addEventListener('click', function () {
                loadAvailableChannels();
                openCreateModal();
            });
        }

        var saveBtn = document.getElementById('btn-save-scenario');
        if (saveBtn) {
            saveBtn.addEventListener('click', saveScenario);
        }

        var cancelBtn = document.getElementById('btn-cancel-scenario');
        if (cancelBtn) {
            cancelBtn.addEventListener('click', function () {
                document.getElementById('scenario-modal').classList.add('hidden');
            });
        }

        var closeBtn = document.getElementById('btn-close-scenario-modal');
        if (closeBtn) {
            closeBtn.addEventListener('click', function () {
                document.getElementById('scenario-modal').classList.add('hidden');
            });
        }

        var addBindingBtn = document.getElementById('btn-add-binding');
        if (addBindingBtn) {
            addBindingBtn.addEventListener('click', addBinding);
        }

        var addAssetBtn = document.getElementById('btn-add-spatial-asset');
        if (addAssetBtn) {
            addAssetBtn.addEventListener('click', addSpatialAsset);
        }

        var addRuleBtn = document.getElementById('btn-add-scenario-rule');
        if (addRuleBtn) {
            addRuleBtn.addEventListener('click', addScenarioRule);
        }

        var addActionBtn = document.getElementById('btn-add-scenario-action');
        if (addActionBtn) {
            addActionBtn.addEventListener('click', addScenarioAction);
        }

        var closeStatusBtn = document.getElementById('btn-close-scenario-status');
        if (closeStatusBtn) {
            closeStatusBtn.addEventListener('click', function () {
                document.getElementById('scenario-status-modal').classList.add('hidden');
            });
        }

        var closeStatusDetailBtn = document.getElementById('btn-close-status-detail');
        if (closeStatusDetailBtn) {
            closeStatusDetailBtn.addEventListener('click', function () {
                document.getElementById('scenario-status-modal').classList.add('hidden');
            });
        }

        loadScenarios();
        loadActionTypes();
    }

    window.ScenarioManager = {
        load: loadScenarios,
        init: init
    };

    if (document.readyState === 'loading') {
        document.addEventListener('DOMContentLoaded', init);
    } else {
        init();
    }
})();


  // ScenarioManager already set on window by the inner IIFE above.
  // Expose via App namespace for consistency with other modules.
  global.App.ScenarioManager = global.ScenarioManager;
})(window);
