(function(global) {
  'use strict';
  var App = global.App || {};

var IntegrationsPanel = (function () {
    var _integrations = [];
    var _types = [];
    var _editingId = null;
    var _subscriptions = [];
    var _models = [];
    var _pendingActions = {};

    // CVAT annotation state
    var _cvatIntegrationId = null;
    var _cvatProjects = [];
    var _cvatTasks = [];
    var _cvatJobs = [];
    var _annotateMode = 'job'; // 'job' or 'task'
    var _annotateStatuses = [];
    var _statusPollTimer = null;

    // Label Studio annotation state
    var _lsIntegrationId = null;
    var _lsProjects = [];
    var _lsAnnotateStatuses = [];
    var _lsStatusPollTimer = null;

    function load() {
        var p1 = Auth.authFetch('/api/v1/integrations').then(function (r) { return r.json(); }).then(function (resp) {
            var data = resp && resp.data ? resp.data : resp;
            _integrations = data.items || [];
        }).catch(function () { _integrations = []; });

        var p2 = Auth.authFetch('/api/v1/integrations/types').then(function (r) { return r.json(); }).then(function (resp) {
            var data = resp && resp.data ? resp.data : resp;
            _types = data.types || [];
        }).catch(function () { _types = []; });

        var p3 = Auth.authFetch('/api/v1/models').then(function (r) { return r.json(); }).then(function (resp) {
            var data = resp && resp.data ? resp.data : resp;
            _models = data.models || [];
        }).catch(function () { _models = []; });

        Promise.all([p1, p2, p3]).then(function () {
            render();
        });
    }

    function render() {
        var container = document.getElementById('integrations-list');
        if (!container) return;

        if (_integrations.length === 0) {
            Utils.setContent(container, Utils.createElement("div", "empty-state"), Utils.createElement("p", null, I18n.t("integration.noIntegrations")));
            return;
        }

        var html = '<table class="data-table"><thead><tr>';
        html += '<th>ID</th>';
        html += '<th>' + I18n.t('integration.name') + '</th>';
        html += '<th>' + I18n.t('integration.type') + '</th>';
        html += '<th>' + I18n.t('integration.status') + '</th>';
        html += '<th>' + I18n.t('integration.modelKey') + '</th>';
        html += '<th>' + I18n.t('integration.subscriptions') + '</th>';
        html += '<th></th>';
        html += '</tr></thead><tbody>';

        _integrations.forEach(function (item) {
            var statusClass = item.status === 'active' ? 'status-active' : 'status-inactive';
            var statusText = item.status === 'active' ? I18n.t('integration.active') : I18n.t('integration.inactive');
            var subNames = (item.subscriptions || []).map(function (s) { return s.scenario_id; }).join(', ');
            var modelKey = (item.config && item.config.model_key) || '—';
            var typeBadge = item.type === 'cvat' ? 'badge-blue' : 'badge-purple';
            var pendingAction = _pendingActions[item.id];
            var isPending = !!pendingAction;

            html += '<tr>';
            html += '<td class="mono">' + Utils.escHtml(item.id) + '</td>';
            html += '<td>' + Utils.escHtml(item.name) + '</td>';
            html += '<td><span class="badge ' + typeBadge + '">' + Utils.escHtml(item.type) + '</span></td>';
            html += '<td><span class="badge ' + statusClass + '">' + statusText + '</span></td>';
            html += '<td class="mono">' + Utils.escHtml(modelKey) + '</td>';
            html += '<td class="text-muted">' + (subNames || '—') + '</td>';
            html += '<td class="actions">';

            if (item.type === 'cvat' && item.status === 'active') {
                html += '<button class="btn-sm btn-annotate" data-action="annotate" data-id="' + Utils.escHtml(item.id) + '">' + I18n.t('cvat.autoAnnotate') + '</button> ';
            }
            if (item.type === 'label_studio' && item.status === 'active') {
                html += '<button class="btn-sm btn-annotate" data-action="annotateLs" data-id="' + Utils.escHtml(item.id) + '">' + I18n.t('ls.autoAnnotate') + '</button> ';
            }
            if (item.status === 'active') {
                html += '<button class="btn-sm btn-warn" data-action="stop" data-id="' + Utils.escHtml(item.id) + '"' + (isPending ? ' disabled' : '') + '>' + (isPending ? I18n.t('integration.stopping') || 'Stopping...' : I18n.t('integration.stop')) + '</button> ';
            } else {
                html += '<button class="btn-sm btn-success" data-action="start" data-id="' + Utils.escHtml(item.id) + '"' + (isPending ? ' disabled' : '') + '>' + (isPending ? I18n.t('integration.starting') || 'Starting...' : I18n.t('integration.start')) + '</button> ';
            }
            html += '<button class="btn-sm" data-action="edit" data-id="' + Utils.escHtml(item.id) + '">' + I18n.t('common.edit') + '</button> ';
            html += '<button class="btn-sm btn-danger" data-action="delete" data-id="' + Utils.escHtml(item.id) + '"' + (isPending ? ' disabled' : '') + '>' + (isPending ? I18n.t('integration.deleting') || 'Deleting...' : I18n.t('common.delete')) + '</button>';
            html += '</td></tr>';
        });

        html += '</tbody></table>';
        container.innerHTML = html;

        container.querySelectorAll('[data-action]').forEach(function (btn) {
            btn.addEventListener('click', function () {
                var action = this.getAttribute('data-action');
                var id = this.getAttribute('data-id');
                handleAction(action, id);
            });
        });
    }

    function handleAction(action, id) {
        switch (action) {
            case 'start':
                if (_pendingActions[id]) return;
                _pendingActions[id] = 'start';
                render();
                Auth.authFetch('/api/v1/integrations/' + id + '/start', { method: 'POST' })
                    .then(function () { load(); })
                    .finally(function () { delete _pendingActions[id]; });
                break;
            case 'stop':
                if (_pendingActions[id]) return;
                _pendingActions[id] = 'stop';
                render();
                Auth.authFetch('/api/v1/integrations/' + id + '/stop', { method: 'POST' })
                    .then(function () { load(); })
                    .finally(function () { delete _pendingActions[id]; });
                break;
            case 'edit':
                var item = _integrations.find(function (i) { return i.id === id; });
                if (item) openModal(item);
                break;
            case 'delete':
                if (!confirm(I18n.t('integration.confirmDelete'))) return;
                if (_pendingActions[id]) return;
                _pendingActions[id] = 'delete';
                render();
                Auth.authFetch('/api/v1/integrations/' + id, { method: 'DELETE' })
                    .then(function () { load(); })
                    .finally(function () { delete _pendingActions[id]; });
                break;
            case 'annotate':
                openAnnotatePanel(id);
                break;
            case 'annotateLs':
                openLsAnnotatePanel(id);
                break;
        }
    }

    // ==================== Integration Modal ====================

    function openModal(item) {
        _editingId = item ? item.id : null;
        _subscriptions = item ? (item.subscriptions || []).map(function (s) {
            return { scenario_id: s.scenario_id, event_types: (s.event_types || []).join(',') };
        }) : [];

        document.getElementById('integration-id-input').value = item ? item.id : '';
        document.getElementById('integration-id-input').disabled = !!item;
        document.getElementById('integration-name-input').value = item ? item.name : '';
        document.getElementById('integration-type-input').value = item ? item.type : 'label_studio';

        // Parse config: extract model_key, model_version and CVAT-specific fields
        var config = item ? (item.config || {}) : {};
        var modelKey = config.model_key || '';
        var modelVersion = config.model_version || '1.0.0';

        document.getElementById('integration-model-version-input').value = modelVersion;

        // Populate model select
        populateModelSelect('integration-model-select', modelKey);

        // CVAT-specific fields
        var cvatUrl = config.server_url || config.url || '';
        var cvatUser = config.username || '';
        var cvatPass = ''; // never pre-fill password

        document.getElementById('integration-cvat-url-input').value = cvatUrl;
        document.getElementById('integration-cvat-user-input').value = cvatUser;
        document.getElementById('integration-cvat-pass-input').value = cvatPass;

        // Label Studio-specific fields
        var lsUrl = config.ls_url || '';
        var lsToken = ''; // never pre-fill token
        var lsAuthMode = config.ls_auth_mode || 'legacy';
        var lsTlsVerify = config.ls_tls_verify ? 'true' : 'false';

        document.getElementById('integration-ls-url-input').value = lsUrl;
        document.getElementById('integration-ls-token-input').value = lsToken;
        document.getElementById('integration-ls-auth-mode-input').value = lsAuthMode;
        document.getElementById('integration-ls-tls-verify-input').value = lsTlsVerify;

        // Custom config (exclude common params and type-specific params)
        var customConfig = Object.assign({}, config);
        delete customConfig.model_key;
        delete customConfig.model_version;
        delete customConfig.server_url;
        delete customConfig.url;
        delete customConfig.username;
        delete customConfig.password;
        delete customConfig.ls_url;
        delete customConfig.ls_api_token;
        delete customConfig.ls_auth_mode;
        delete customConfig.ls_tls_verify;
        delete customConfig.ls_ml_auth_mode;
        delete customConfig.mask_simplify;
        delete customConfig.mask_simplify_scale;
        document.getElementById('integration-config-input').value = Object.keys(customConfig).length > 0 ? JSON.stringify(customConfig, null, 2) : '';

        // Show/hide CVAT section
        toggleTypeSections();

        renderSubscriptions();
        document.getElementById('integration-modal').classList.remove('hidden');
    }

    function closeModal() {
        document.getElementById('integration-modal').classList.add('hidden');
        _editingId = null;
        _subscriptions = [];
    }

    function toggleTypeSections() {
        var type = document.getElementById('integration-type-input').value;
        var cvatSection = document.getElementById('integration-cvat-section');
        var lsSection = document.getElementById('integration-ls-section');
        cvatSection.style.display = type === 'cvat' ? '' : 'none';
        lsSection.style.display = type === 'label_studio' ? '' : 'none';
    }

    function populateModelSelect(selectId, selectedKey) {
        var sel = document.getElementById(selectId);
        if (!sel) return;
        Utils.setContent(sel, Utils.createOption("", I18n.t("integration.selectModel")));
        _models.forEach(function (m) {
            var opt = document.createElement('option');
            opt.value = m.id;
            opt.textContent = m.id + ' (' + (m.task || m.type || '') + ')';
            if (m.id === selectedKey) opt.selected = true;
            sel.appendChild(opt);
        });
    }

    function renderSubscriptions() {
        var container = document.getElementById('integration-subscriptions-list');
        if (!container) return;

        var html = '';
        _subscriptions.forEach(function (sub, idx) {
            html += '<div class="subscription-row" style="display:flex;gap:8px;margin-bottom:6px;">';
            html += '<input type="text" class="form-input" placeholder="' + I18n.t('integration.scenarioId') + '" value="' + Utils.escHtml(sub.scenario_id) + '" data-sub-idx="' + idx + '" data-sub-field="scenario_id" style="flex:1;">';
            html += '<input type="text" class="form-input" placeholder="' + I18n.t('integration.eventTypesPlaceholder') + '" value="' + Utils.escHtml(sub.event_types) + '" data-sub-idx="' + idx + '" data-sub-field="event_types" style="flex:1;">';
            html += '<button class="btn-sm btn-danger" data-sub-remove="' + idx + '">✕</button>';
            html += '</div>';
        });

        if (_subscriptions.length === 0) {
            html = '<div class="text-muted" style="font-size:12px;">' + I18n.t('integration.noSubscriptions') + '</div>';
        }

        container.innerHTML = html;

        container.querySelectorAll('[data-sub-idx]').forEach(function (input) {
            input.addEventListener('change', function () {
                var idx = parseInt(this.getAttribute('data-sub-idx'));
                var field = this.getAttribute('data-sub-field');
                _subscriptions[idx][field] = this.value;
            });
        });

        container.querySelectorAll('[data-sub-remove]').forEach(function (btn) {
            btn.addEventListener('click', function () {
                var idx = parseInt(this.getAttribute('data-sub-remove'));
                _subscriptions.splice(idx, 1);
                renderSubscriptions();
            });
        });
    }

    function save() {
        var id = document.getElementById('integration-id-input').value.trim();
        var name = document.getElementById('integration-name-input').value.trim();
        var type = document.getElementById('integration-type-input').value;
        var modelKey = document.getElementById('integration-model-select').value;
        var modelVersion = document.getElementById('integration-model-version-input').value.trim();
        var configStr = document.getElementById('integration-config-input').value.trim();

        if (!id || !name || !type) {
            alert(I18n.t('integration.requiredFields'));
            return;
        }

        var saveBtn = document.getElementById('btn-save-integration');
        if (saveBtn.disabled) return;
        saveBtn.disabled = true;
        saveBtn.textContent = I18n.t('integration.saving');

        // Build config
        var config = {};
        try {
            if (configStr) config = JSON.parse(configStr);
        } catch (e) {
            alert(I18n.t('integration.invalidConfig'));
            saveBtn.disabled = false;
            saveBtn.textContent = I18n.t('common.save');
            return;
        }

        // Add common params
        if (modelKey) config.model_key = modelKey;
        if (modelVersion) config.model_version = modelVersion;

        // Add CVAT-specific params
        if (type === 'cvat') {
            var cvatUrl = document.getElementById('integration-cvat-url-input').value.trim();
            var cvatUser = document.getElementById('integration-cvat-user-input').value.trim();
            var cvatPass = document.getElementById('integration-cvat-pass-input').value;
            if (cvatUrl) config.cvat_url = cvatUrl;
            if (cvatUser) config.basic_user = cvatUser;
            if (cvatPass) config.basic_pass = cvatPass;
        }

        // Add Label Studio-specific params
        if (type === 'label_studio') {
            var lsUrl = document.getElementById('integration-ls-url-input').value.trim();
            var lsToken = document.getElementById('integration-ls-token-input').value;
            var lsAuthMode = document.getElementById('integration-ls-auth-mode-input').value;
            var lsTlsVerify = document.getElementById('integration-ls-tls-verify-input').value === 'true';
            if (lsUrl) config.ls_url = lsUrl;
            if (lsToken) config.ls_api_token = lsToken;
            if (lsAuthMode) config.ls_auth_mode = lsAuthMode;
            config.ls_tls_verify = lsTlsVerify;
        }

        var subs = _subscriptions.map(function (s) {
            return {
                scenario_id: s.scenario_id,
                event_types: s.event_types ? s.event_types.split(',').map(function (v) { return v.trim(); }).filter(Boolean) : []
            };
        });

        var payload = { id: id, name: name, type: type, config: config, subscriptions: subs };
        var url = _editingId ? '/api/v1/integrations/' + _editingId : '/api/v1/integrations';
        var method = _editingId ? 'PUT' : 'POST';

        Auth.authFetch(url, {
            method: method,
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(payload)
        }).then(function () {
            closeModal();
            load();
        }).catch(function (e) {
            alert(I18n.t('integration.saveFailed') || 'Save failed: ' + e.message);
        }).finally(function () {
            saveBtn.disabled = false;
            saveBtn.textContent = I18n.t('common.save');
        });
    }

    // ==================== CVAT Annotation Panel ====================

    function openAnnotatePanel(integrationId) {
        _cvatIntegrationId = integrationId;
        _cvatProjects = [];
        _cvatTasks = [];
        _cvatJobs = [];
        _annotateMode = 'job';
        _annotateStatuses = [];

        var item = _integrations.find(function (i) { return i.id === integrationId; });
        var info = document.getElementById('cvat-annotate-info');
        if (info && item) {
            info.innerHTML = '<div class="cvat-integration-badge">' +
                '<span class="badge badge-blue">CVAT</span> ' +
                '<strong>' + Utils.escHtml(item.name) + '</strong>' +
                (item.config && item.config.model_key ? ' <span class="text-muted">(' + Utils.escHtml(item.config.model_key) + ')</span>' : '') +
                '</div>';
        }

        // Reset selects
        Utils.setContent(document.getElementById("cvat-project-select"), Utils.createOption("", "--"));
        Utils.setContent(document.getElementById("cvat-task-select"), Utils.createOption("", "--"));
        Utils.setContent(document.getElementById("cvat-job-select"), Utils.createOption("", "--"));
        document.getElementById('cvat-frame-step-input').value = '1';

        // Populate model select
        var defaultModel = item && item.config ? item.config.model_key : '';
        populateModelSelect('cvat-annotate-model-select', defaultModel);

        // Reset annotate mode buttons
        updateAnnotateMode('job');

        // Hide status
        document.getElementById('cvat-annotate-status').style.display = 'none';

        document.getElementById('cvat-annotate-modal').classList.remove('hidden');

        // Auto-load statuses
        loadAnnotateStatuses();
    }

    function closeAnnotatePanel() {
        document.getElementById('cvat-annotate-modal').classList.add('hidden');
        stopStatusPolling();
        _cvatIntegrationId = null;
    }

    function syncCvat() {
        if (!_cvatIntegrationId) return;
        var btn = document.getElementById('btn-sync-cvat');
        btn.disabled = true;
        btn.textContent = I18n.t('cvat.syncing') || 'Syncing...';

        Auth.authFetch('/api/v1/integrations/' + _cvatIntegrationId + '/cvat/projects')
            .then(function (r) { return r.json(); })
            .then(function (resp) {
                var data = resp && resp.data ? resp.data : resp;
                _cvatProjects = data.items || data || [];
                renderCvatProjects();
                btn.disabled = false;
                btn.textContent = I18n.t('cvat.syncCvat');
            })
            .catch(function (e) {
                alert(I18n.t('cvat.syncFailed') + ': ' + e.message);
                btn.disabled = false;
                btn.textContent = I18n.t('cvat.syncCvat');
            });
    }

    function renderCvatProjects() {
        var sel = document.getElementById('cvat-project-select');
        Utils.setContent(sel, Utils.createOption("", "--"));
        _cvatProjects.forEach(function (p) {
            var opt = document.createElement('option');
            opt.value = p.id;
            opt.textContent = '#' + p.id + ' ' + Utils.escHtml(p.name || '');
            sel.appendChild(opt);
        });
        // Reset downstream
        Utils.setContent(document.getElementById("cvat-task-select"), Utils.createOption("", "--"));
        Utils.setContent(document.getElementById("cvat-job-select"), Utils.createOption("", "--"));
    }

    function onProjectChange() {
        var projectId = document.getElementById('cvat-project-select').value;
        _cvatTasks = [];
        _cvatJobs = [];
        Utils.setContent(document.getElementById("cvat-task-select"), Utils.createOption("", "--"));
        Utils.setContent(document.getElementById("cvat-job-select"), Utils.createOption("", "--"));

        if (!projectId || !_cvatIntegrationId) return;

        Auth.authFetch('/api/v1/integrations/' + _cvatIntegrationId + '/cvat/tasks?project_id=' + projectId)
            .then(function (r) { return r.json(); })
            .then(function (resp) {
                var data = resp && resp.data ? resp.data : resp;
                _cvatTasks = data.items || data || [];
                renderCvatTasks();
            })
            .catch(function () { _cvatTasks = []; });
    }

    function renderCvatTasks() {
        var sel = document.getElementById('cvat-task-select');
        Utils.setContent(sel, Utils.createOption("", "--"));
        _cvatTasks.forEach(function (t) {
            var opt = document.createElement('option');
            opt.value = t.id;
            opt.textContent = '#' + t.id + ' ' + Utils.escHtml(t.name || '') + ' (' + (t.size || 0) + ' ' + I18n.t('cvat.frames') + ')';
            sel.appendChild(opt);
        });
        Utils.setContent(document.getElementById("cvat-job-select"), Utils.createOption("", "--"));
    }

    function onTaskChange() {
        var taskId = document.getElementById('cvat-task-select').value;
        _cvatJobs = [];
        Utils.setContent(document.getElementById("cvat-job-select"), Utils.createOption("", "--"));

        if (!taskId || !_cvatIntegrationId) return;

        Auth.authFetch('/api/v1/integrations/' + _cvatIntegrationId + '/cvat/jobs?task_id=' + taskId)
            .then(function (r) { return r.json(); })
            .then(function (resp) {
                var data = resp && resp.data ? resp.data : resp;
                _cvatJobs = data.items || data || [];
                renderCvatJobs();
            })
            .catch(function () { _cvatJobs = []; });
    }

    function renderCvatJobs() {
        var sel = document.getElementById('cvat-job-select');
        Utils.setContent(sel, Utils.createOption("", "--"));
        _cvatJobs.forEach(function (j) {
            var opt = document.createElement('option');
            opt.value = j.id;
            opt.textContent = 'Job #' + j.id + ' (' + (j.start_frame || 0) + '-' + (j.stop_frame || 0) + ')';
            sel.appendChild(opt);
        });
    }

    function updateAnnotateMode(mode) {
        _annotateMode = mode;
        var btnJob = document.getElementById('btn-annotate-job');
        var btnTask = document.getElementById('btn-annotate-task');
        if (mode === 'job') {
            btnJob.classList.add('btn-group-active');
            btnTask.classList.remove('btn-group-active');
        } else {
            btnTask.classList.add('btn-group-active');
            btnJob.classList.remove('btn-group-active');
        }
    }

    function startAnnotate() {
        if (!_cvatIntegrationId) return;

        var modelKey = document.getElementById('cvat-annotate-model-select').value;
        var frameStep = parseInt(document.getElementById('cvat-frame-step-input').value) || 1;

        if (!modelKey) {
            alert(I18n.t('integration.selectModel'));
            return;
        }

        var url, payload;

        if (_annotateMode === 'job') {
            var jobId = document.getElementById('cvat-job-select').value;
            if (!jobId) {
                alert(I18n.t('cvat.selectJob'));
                return;
            }
            url = '/api/v1/integrations/' + _cvatIntegrationId + '/cvat/annotate/job';
            payload = {
                job_id: parseInt(jobId),
                model_key: modelKey,
                frame_step: frameStep
            };
        } else {
            var taskId = document.getElementById('cvat-task-select').value;
            if (!taskId) {
                alert(I18n.t('cvat.selectTask'));
                return;
            }
            url = '/api/v1/integrations/' + _cvatIntegrationId + '/cvat/annotate/task';
            payload = {
                task_id: parseInt(taskId),
                model_key: modelKey,
                frame_step: frameStep
            };
        }

        var btn = document.getElementById('btn-start-cvat-annotate');
        btn.disabled = true;
        btn.textContent = I18n.t('cvat.starting') || 'Starting...';

        Auth.authFetch(url, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(payload)
        }).then(function (r) { return r.json(); }).then(function (resp) {
            btn.disabled = false;
            btn.textContent = I18n.t('cvat.startAnnotate');
            var data = resp && resp.data ? resp.data : resp;
            if (data.handle_id || data.id) {
                loadAnnotateStatuses();
            }
        }).catch(function (e) {
            btn.disabled = false;
            btn.textContent = I18n.t('cvat.startAnnotate');
            alert(I18n.t('cvat.annotateFailed') + ': ' + e.message);
        });
    }

    function loadAnnotateStatuses() {
        if (!_cvatIntegrationId) return;

        Auth.authFetch('/api/v1/integrations/' + _cvatIntegrationId + '/cvat/annotate')
            .then(function (r) { return r.json(); })
            .then(function (resp) {
                var data = resp && resp.data ? resp.data : resp;
                _annotateStatuses = data.items || data || [];
                renderAnnotateStatuses();
                startStatusPolling();
            })
            .catch(function () { _annotateStatuses = []; renderAnnotateStatuses(); });
    }

    function startStatusPolling() {
        stopStatusPolling();
        var hasActive = _annotateStatuses.some(function (s) {
            return s.status === 'running' || s.status === 'pending';
        });
        if (hasActive) {
            _statusPollTimer = setInterval(loadAnnotateStatuses, 3000);
        }
    }

    function stopStatusPolling() {
        if (_statusPollTimer) {
            clearInterval(_statusPollTimer);
            _statusPollTimer = null;
        }
    }

    function renderAnnotateStatuses() {
        var statusDiv = document.getElementById('cvat-annotate-status');
        var listDiv = document.getElementById('cvat-annotate-status-list');

        if (_annotateStatuses.length === 0) {
            statusDiv.style.display = 'none';
            return;
        }

        statusDiv.style.display = '';
        var html = '';
        _annotateStatuses.forEach(function (s) {
            var statusClass = s.status === 'completed' ? 'status-active' :
                              s.status === 'failed' ? 'status-inactive' : 'status-running';
            html += '<div class="cvat-status-item">';
            html += '<span class="badge ' + statusClass + '">' + Utils.escHtml(s.status) + '</span> ';
            if (s.job_id) html += 'Job #' + s.job_id + ' ';
            if (s.task_id) html += 'Task #' + s.task_id + ' ';
            if (s.model_key) html += '<span class="text-muted">' + Utils.escHtml(s.model_key) + '</span> ';
            if (s.progress !== undefined && s.total > 0) html += '<span class="text-muted">(' + Math.round(s.progress / s.total * 100) + '%)</span>';
            if (s.status === 'running' || s.status === 'pending') {
                html += ' <button class="btn-sm" data-cancel-annotate="' + Utils.escHtml(s.handle_id || s.id || '') + '">✕</button>';
            }
            html += '</div>';
        });
        listDiv.innerHTML = html;

        listDiv.querySelectorAll('[data-cancel-annotate]').forEach(function (btn) {
            btn.addEventListener('click', function () {
                var handleId = this.getAttribute('data-cancel-annotate');
                if (handleId && _cvatIntegrationId) {
                    Auth.authFetch('/api/v1/integrations/' + _cvatIntegrationId + '/cvat/annotate/' + handleId + '/cancel', { method: 'POST' })
                        .then(function () { loadAnnotateStatuses(); });
                }
            });
        });
    }

    // ==================== Label Studio Annotate Panel ====================

    function openLsAnnotatePanel(integrationId) {
        _lsIntegrationId = integrationId;
        _lsProjects = [];
        _lsAnnotateStatuses = [];
        Utils.setContent(document.getElementById("ls-project-select"), Utils.createOption("", "--"));
        var item = _integrations.find(function (i) { return i.id === integrationId; });
        var defaultModel = item && item.config ? item.config.model_key : '';
        populateModelSelect('ls-annotate-model-select', defaultModel);
        document.getElementById('ls-batch-size-input').value = '10';
        document.getElementById('ls-skip-labeled-input').checked = true;
        document.getElementById('ls-auto-accept-input').checked = false;
        document.getElementById('ls-annotate-status').style.display = 'none';
        document.getElementById('ls-annotate-modal').classList.remove('hidden');
        loadLsAnnotateStatuses();
    }

    function closeLsAnnotatePanel() {
        document.getElementById('ls-annotate-modal').classList.add('hidden');
        stopLsStatusPolling();
        _lsIntegrationId = null;
    }

    function syncLs() {
        if (!_lsIntegrationId) return;
        var btn = document.getElementById('btn-sync-ls');
        btn.disabled = true;
        btn.textContent = I18n.t('ls.syncing') || 'Syncing...';

        Auth.authFetch('/api/v1/integrations/' + _lsIntegrationId + '/ls/projects')
            .then(function (r) { return r.json(); })
            .then(function (resp) {
                var data = resp && resp.data ? resp.data : resp;
                _lsProjects = data.items || data || [];
                renderLsProjects();
                btn.disabled = false;
                btn.textContent = I18n.t('ls.syncLs');
            })
            .catch(function (e) {
                alert(I18n.t('ls.syncFailed') + ': ' + e.message);
                btn.disabled = false;
                btn.textContent = I18n.t('ls.syncLs');
            });
    }

    function renderLsProjects() {
        var sel = document.getElementById('ls-project-select');
        Utils.setContent(sel, Utils.createOption("", "--"));
        _lsProjects.forEach(function (p) {
            var opt = document.createElement('option');
            opt.value = p.id;
            opt.textContent = '#' + p.id + ' ' + Utils.escHtml(p.title || '') + (p.task_number ? ' (' + p.task_number + ' ' + I18n.t('ls.tasks') + ')' : '');
            sel.appendChild(opt);
        });
    }

    function startLsAnnotate() {
        if (!_lsIntegrationId) return;
        var modelKey = document.getElementById('ls-annotate-model-select').value;
        var projectId = document.getElementById('ls-project-select').value;
        var batchSize = parseInt(document.getElementById('ls-batch-size-input').value) || 10;
        var skipLabeled = document.getElementById('ls-skip-labeled-input').checked;
        var autoAccept = document.getElementById('ls-auto-accept-input').checked;

        if (!projectId) { alert(I18n.t('ls.selectProject')); return; }

        var btn = document.getElementById('btn-start-ls-annotate');
        btn.disabled = true;
        btn.textContent = I18n.t('cvat.starting') || 'Starting...';

        Auth.authFetch('/api/v1/integrations/' + _lsIntegrationId + '/ls/annotate', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({
                project_id: parseInt(projectId),
                model_key: modelKey || undefined,
                batch_size: batchSize,
                skip_labeled: skipLabeled,
                auto_accept: autoAccept
            })
        }).then(function (r) { return r.json(); }).then(function (resp) {
            btn.disabled = false;
            btn.textContent = I18n.t('ls.startAnnotate');
            var data = resp && resp.data ? resp.data : resp;
            if (data.id || data.handle_id) {
                loadLsAnnotateStatuses();
            }
        }).catch(function (e) {
            btn.disabled = false;
            btn.textContent = I18n.t('ls.startAnnotate');
            alert(I18n.t('cvat.annotateFailed') + ': ' + e.message);
        });
    }

    function loadLsAnnotateStatuses() {
        if (!_lsIntegrationId) return;
        Auth.authFetch('/api/v1/integrations/' + _lsIntegrationId + '/ls/annotate')
            .then(function (r) { return r.json(); })
            .then(function (resp) {
                var data = resp && resp.data ? resp.data : resp;
                _lsAnnotateStatuses = data.items || data || [];
                renderLsAnnotateStatuses();
            })
            .catch(function () { _lsAnnotateStatuses = []; renderLsAnnotateStatuses(); });
    }

    function renderLsAnnotateStatuses() {
        var container = document.getElementById('ls-annotate-status-list');
        var statusSection = document.getElementById('ls-annotate-status');
        if (_lsAnnotateStatuses.length === 0) {
            statusSection.style.display = 'none';
            container.innerHTML = '';
            return;
        }
        statusSection.style.display = '';
        var html = '';
        _lsAnnotateStatuses.forEach(function (h) {
            var statusClass = h.status === 'completed' ? 'status-completed' : h.status === 'failed' ? 'status-failed' : 'status-running';
            html += '<div class="cvat-status-item ' + statusClass + '">';
            html += '<span class="status-badge ' + statusClass + '">' + Utils.escHtml(h.status) + '</span>';
            html += ' <span class="text-muted">Proj#' + h.project_id + '</span>';
            if (h.model_key) html += ' <span class="text-muted">' + Utils.escHtml(h.model_key) + '</span>';
            if ((h.status === 'running' || h.status === 'pending') && h.total > 0) {
                html += ' <span class="text-muted">' + h.progress + '/' + h.total + '</span>';
            }
            if (h.error) html += ' <span class="text-error">' + Utils.escHtml(h.error) + '</span>';
            html += '</div>';
        });
        container.innerHTML = html;
    }

    function startLsStatusPolling() {
        stopLsStatusPolling();
        _lsStatusPollTimer = setInterval(loadLsAnnotateStatuses, 3000);
    }

    function stopLsStatusPolling() {
        if (_lsStatusPollTimer) {
            clearInterval(_lsStatusPollTimer);
            _lsStatusPollTimer = null;
        }
    }

    // ==================== Init ====================

    function init() {
        document.getElementById('btn-add-integration').addEventListener('click', function () {
            openModal(null);
        });
        document.getElementById('btn-close-integration-modal').addEventListener('click', closeModal);
        document.getElementById('btn-cancel-integration').addEventListener('click', closeModal);
        document.getElementById('btn-save-integration').addEventListener('click', save);
        document.getElementById('btn-add-integration-sub').addEventListener('click', function () {
            _subscriptions.push({ scenario_id: '', event_types: '' });
            renderSubscriptions();
        });

        // Type change
        document.getElementById('integration-type-input').addEventListener('change', toggleTypeSections);

        // CVAT annotate panel
        document.getElementById('btn-close-cvat-annotate').addEventListener('click', closeAnnotatePanel);
        document.getElementById('btn-sync-cvat').addEventListener('click', syncCvat);
        document.getElementById('cvat-project-select').addEventListener('change', onProjectChange);
        document.getElementById('cvat-task-select').addEventListener('change', onTaskChange);
        document.getElementById('btn-annotate-job').addEventListener('click', function () { updateAnnotateMode('job'); });
        document.getElementById('btn-annotate-task').addEventListener('click', function () { updateAnnotateMode('task'); });
        document.getElementById('btn-start-cvat-annotate').addEventListener('click', startAnnotate);
        document.getElementById('btn-refresh-cvat-status').addEventListener('click', loadAnnotateStatuses);

        // Overlay close
        document.querySelector('#cvat-annotate-modal .modal-overlay').addEventListener('click', closeAnnotatePanel);

        // Label Studio annotate panel
        document.getElementById('btn-close-ls-annotate').addEventListener('click', closeLsAnnotatePanel);
        document.getElementById('btn-sync-ls').addEventListener('click', syncLs);
        document.getElementById('btn-start-ls-annotate').addEventListener('click', startLsAnnotate);
        document.getElementById('btn-refresh-ls-status').addEventListener('click', loadLsAnnotateStatuses);
        document.querySelector('#ls-annotate-modal .modal-overlay').addEventListener('click', closeLsAnnotatePanel);
    }

    return { init: init, load: load };
})();

document.addEventListener('DOMContentLoaded', function () {
    IntegrationsPanel.init();
});

  // Expose to global and App namespace
  global.IntegrationsPanel = IntegrationsPanel;
  global.App.IntegrationsPanel = IntegrationsPanel;
})(window);
