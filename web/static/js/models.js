var ModelsPanel = (function () {
    var _models = [];
    var _profiles = [];
    var _aiConfig = { use_cuda: false, onnx_lib_path: '', models_dir: '', auto_sync: true };
    var _editingKey = null;
    var _modelTypes = [];
    var _syncing = false;
    var _pendingActions = {};

    function findModelType(value) {
        return _modelTypes.find(function (mt) { return mt.value === value; });
    }

    // Helper: get task display label
    function getTaskLabel(task) {
        var labels = {
            detect: I18n.t('model.typeDetection'),
            pose: I18n.t('model.typePose'),
            segmentation: I18n.t('model.typeSegmentation'),
            classify: I18n.t('model.typeClassification')
        };
        return labels[task] || task;
    }

    function loadModels() {
        var p1 = Auth.authFetch('/api/v1/models').then(function (r) { return r.json(); }).then(function (resp) {
            var data = resp && resp.data ? resp.data : resp;
            _models = data.models || [];
        }).catch(function () { _models = []; });

        var p2 = Auth.authFetch('/api/v1/profiles').then(function (r) { return r.json(); }).then(function (resp) {
            var data = resp && resp.data ? resp.data : resp;
            _profiles = data.profiles || [];
        }).catch(function () { _profiles = []; });

        var p3 = Auth.authFetch('/api/v1/ai-config').then(function (r) { return r.json(); }).then(function (resp) {
            var data = resp && resp.data ? resp.data : resp;
            _aiConfig = { use_cuda: !!data.use_cuda, onnx_lib_path: data.onnx_lib_path || '', models_dir: data.models_dir || '', auto_sync: data.auto_sync !== false };
        }).catch(function () { _aiConfig = { use_cuda: false, onnx_lib_path: '', models_dir: '', auto_sync: true }; });

        var p4 = Auth.authFetch('/api/v1/model-types').then(function (r) { return r.json(); }).then(function (resp) {
            var data = resp && resp.data ? resp.data : resp;
            _modelTypes = data.model_types || [];
        }).catch(function () { _modelTypes = []; });

        Promise.all([p1, p2, p3, p4]).then(function () {
            renderAIConfig();
            renderModelTypeSelects();
            renderModels();
        });
    }

    function renderAIConfig() {
        var container = document.getElementById('ai-config-section');
        if (!container) return;

        var useCuda = _aiConfig.use_cuda;
        var onnxPath = _aiConfig.onnx_lib_path;
        var modelsDir = _aiConfig.models_dir;
        var autoSync = _aiConfig.auto_sync;

        var html = '<div class="ai-config-row">';
        html += '<div class="ai-config-item">';
        html += '<div class="ai-config-icon ' + (useCuda ? 'cuda-on' : 'cuda-off') + '">';
        html += '<span class="ai-config-icon-emoji">' + (useCuda ? '⚡' : '🔌') + '</span>';
        html += '</div>';
        html += '<div class="ai-config-info">';
        html += '<div class="ai-config-label">' + I18n.t('model.cudaAcceleration') + '</div>';
        html += '<div class="ai-config-desc">' + (useCuda ? I18n.t('model.cudaEnabled') : I18n.t('model.cudaDisabled')) + '</div>';
        html += '</div>';
        html += '<label class="toggle-switch">';
        html += '<input type="checkbox" id="cuda-toggle"' + (useCuda ? ' checked' : '') + '>';
        html += '<span class="toggle-slider"></span>';
        html += '</label>';
        html += '</div>';
        html += '<div class="ai-config-item ai-config-onnx">';
        html += '<div class="ai-config-info">';
        html += '<div class="ai-config-label">' + I18n.t('model.onnxLibPath') + '</div>';
        html += '<div class="ai-config-path" title="' + Utils.escHtml(onnxPath) + '">' + (onnxPath || I18n.t('model.onnxLibPathPlaceholder')) + '</div>';
        html += '</div>';
        html += '<button class="btn-sm" id="btn-edit-onnx-path" title="' + I18n.t('model.editOnnxLibPath') + '">✏️</button>';
        html += '</div>';
        html += '</div>';

        // Models dir & auto-sync row
        html += '<div class="ai-config-row" style="margin-top:8px">';
        html += '<div class="ai-config-item ai-config-models-dir">';
        html += '<div class="ai-config-info">';
        html += '<div class="ai-config-label">' + I18n.t('model.modelsDir') + '</div>';
        html += '<div class="ai-config-path" title="' + Utils.escHtml(modelsDir) + '">' + (modelsDir || './models') + '</div>';
        html += '</div>';
        html += '<button class="btn-sm" id="btn-edit-models-dir" title="' + I18n.t('model.editModelsDir') + '">✏️</button>';
        html += '</div>';
        html += '<div class="ai-config-item">';
        html += '<div class="ai-config-info">';
        html += '<div class="ai-config-label">' + I18n.t('model.autoSync') + '</div>';
        html += '<div class="ai-config-desc">' + (autoSync ? I18n.t('model.autoSyncEnabled') : I18n.t('model.autoSyncDisabled')) + '</div>';
        html += '</div>';
        html += '<label class="toggle-switch">';
        html += '<input type="checkbox" id="auto-sync-toggle"' + (autoSync ? ' checked' : '') + '>';
        html += '<span class="toggle-slider"></span>';
        html += '</label>';
        html += '</div>';
        html += '<div class="ai-config-item">';
        html += '<button class="btn-primary btn-sm" id="btn-sync-models"' + (_syncing ? ' disabled' : '') + '>' + (_syncing ? '⏳' : '🔄') + ' ' + I18n.t('model.syncModels') + '</button>';
        html += '</div>';
        html += '</div>';

        container.innerHTML = html;

        document.getElementById('cuda-toggle').addEventListener('change', function () {
            toggleCUDA(this.checked);
        });

        document.getElementById('btn-edit-onnx-path').addEventListener('click', function () {
            showOnnxPathEditor();
        });

        document.getElementById('btn-edit-models-dir').addEventListener('click', function () {
            showModelsDirEditor();
        });

        document.getElementById('auto-sync-toggle').addEventListener('change', function () {
            toggleAutoSync(this.checked);
        });

        document.getElementById('btn-sync-models').addEventListener('click', function () {
            syncModels();
        });
    }

    function toggleCUDA(enabled) {
        Auth.authFetch('/api/v1/ai-config', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ use_cuda: enabled })
        }).then(function (r) { return r.json(); }).then(function (resp) {
            var data = resp && resp.data ? resp.data : resp;
            _aiConfig.use_cuda = !!data.use_cuda;
            renderAIConfig();
            if (data.restart_required) showRestartBanner();
        }).catch(function () {
            alert(I18n.t('model.saveFailed'));
            renderAIConfig();
        });
    }

    function showOnnxPathEditor() {
        var container = document.querySelector('.ai-config-onnx');
        if (!container) return;

        var currentPath = _aiConfig.onnx_lib_path;
        container.innerHTML = '<div class="ai-config-info" style="flex:1"><div class="ai-config-label">' + I18n.t('model.onnxLibPath') + '</div>' +
            '<input type="text" id="onnx-path-input" class="form-input" value="' + Utils.escHtml(currentPath) + '" placeholder="' + I18n.t('model.onnxLibPathPlaceholder') + '"></div>' +
            '<button class="btn-primary btn-sm" id="btn-save-onnx-path">💾</button>' +
            '<button class="btn-secondary btn-sm" id="btn-cancel-onnx-path">✕</button>';

        document.getElementById('onnx-path-input').focus();

        document.getElementById('btn-save-onnx-path').addEventListener('click', function () {
            var newPath = document.getElementById('onnx-path-input').value.trim();
            if (!newPath) return;
            Auth.authFetch('/api/v1/ai-config', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ onnx_lib_path: newPath })
            }).then(function (r) { return r.json(); }).then(function (resp) {
                var data = resp && resp.data ? resp.data : resp;
                _aiConfig.onnx_lib_path = data.onnx_lib_path || newPath;
                renderAIConfig();
                if (data.restart_required) showRestartBanner();
            }).catch(function () { alert(I18n.t('model.saveFailed')); renderAIConfig(); });
        });

        document.getElementById('btn-cancel-onnx-path').addEventListener('click', function () {
            renderAIConfig();
        });

        document.getElementById('onnx-path-input').addEventListener('keydown', function (e) {
            if (e.key === 'Enter') document.getElementById('btn-save-onnx-path').click();
            if (e.key === 'Escape') renderAIConfig();
        });
    }

    function toggleAutoSync(enabled) {
        Auth.authFetch('/api/v1/ai-config', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ auto_sync: enabled })
        }).then(function (r) { return r.json(); }).then(function (resp) {
            var data = resp && resp.data ? resp.data : resp;
            _aiConfig.auto_sync = data.auto_sync !== false;
            renderAIConfig();
        }).catch(function () {
            alert(I18n.t('model.saveFailed'));
            renderAIConfig();
        });
    }

    function showModelsDirEditor() {
        var container = document.querySelector('.ai-config-models-dir');
        if (!container) return;

        var currentDir = _aiConfig.models_dir;
        container.innerHTML = '<div class="ai-config-info" style="flex:1"><div class="ai-config-label">' + I18n.t('model.modelsDir') + '</div>' +
            '<input type="text" id="models-dir-input" class="form-input" value="' + Utils.escHtml(currentDir) + '" placeholder="./models"></div>' +
            '<button class="btn-primary btn-sm" id="btn-save-models-dir">💾</button>' +
            '<button class="btn-secondary btn-sm" id="btn-cancel-models-dir">✕</button>';

        document.getElementById('models-dir-input').focus();

        document.getElementById('btn-save-models-dir').addEventListener('click', function () {
            var newDir = document.getElementById('models-dir-input').value.trim();
            if (!newDir) return;
            Auth.authFetch('/api/v1/ai-config', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ models_dir: newDir })
            }).then(function (r) { return r.json(); }).then(function (resp) {
                var data = resp && resp.data ? resp.data : resp;
                _aiConfig.models_dir = data.models_dir || newDir;
                renderAIConfig();
            }).catch(function () { alert(I18n.t('model.saveFailed')); renderAIConfig(); });
        });

        document.getElementById('btn-cancel-models-dir').addEventListener('click', function () {
            renderAIConfig();
        });

        document.getElementById('models-dir-input').addEventListener('keydown', function (e) {
            if (e.key === 'Enter') document.getElementById('btn-save-models-dir').click();
            if (e.key === 'Escape') renderAIConfig();
        });
    }

    function syncModels() {
        if (_syncing) return;
        _syncing = true;
        renderAIConfig();

        Auth.authFetch('/api/v1/models/sync', {
            method: 'POST'
        }).then(function (r) {
            if (!r.ok) return r.json().then(function (d) { throw new Error(d.error || d.message || 'Sync failed'); });
            return r.json();
        }).then(function (resp) {
            var result = resp && resp.data ? resp.data : resp;
            _syncing = false;
            renderAIConfig();
            loadModels();
            showSyncResult(result);
        }).catch(function (e) {
            _syncing = false;
            renderAIConfig();
            alert(I18n.t('model.syncFailed') + ': ' + e.message);
        });
    }

    function showSyncResult(result) {
        var banner = document.getElementById('ai-restart-banner');
        if (!banner) return;

        var color = result.errors > 0 ? '#ef4444' : result.added > 0 ? '#22c55e' : '#3b82f6';
        var icon = result.errors > 0 ? '❌' : result.added > 0 ? '✅' : 'ℹ️';
        var msg = I18n.t('model.syncResultDesc', {
            scanned: result.scanned || 0,
            added: result.added || 0,
            skipped: result.skipped || 0,
            errors: result.errors || 0
        });

        banner.style.display = '';
        banner.style.borderColor = color + '44';
        banner.style.background = color + '11';
        banner.innerHTML = '<div style="display:flex;align-items:center;gap:8px;width:100%">' +
            '<span>' + icon + '</span>' +
            '<div style="flex:1"><div style="font-weight:600;color:' + color + '">' + I18n.t('model.syncResult') + '</div>' +
            '<div style="font-size:12px;color:' + color + 'aa">' + Utils.escHtml(msg) + '</div></div>' +
            '<button onclick="this.closest(\'#ai-restart-banner\').style.display=\'none\'" style="color:' + color + '80;cursor:pointer;font-size:12px">✕</button></div>';

        setTimeout(function () { banner.style.display = 'none'; }, 8000);
    }

    function showRestartBanner() {
        var banner = document.getElementById('ai-restart-banner');
        if (!banner) return;
        banner.style.display = '';
        setTimeout(function () { banner.style.display = 'none'; }, 10000);
    }

    // Populate model type <select> elements with options from API
    function renderModelTypeSelects() {
        var selects = document.querySelectorAll('.model-type-select');
        selects.forEach(function (sel) {
            var currentVal = sel.value;
            Utils.clearElement(sel);
            _modelTypes.forEach(function (mt) {
                var opt = document.createElement('option');
                opt.value = mt.value;
                opt.textContent = mt.label;
                sel.appendChild(opt);
            });
            // Restore previous selection if still valid
            if (currentVal && findModelType(currentVal)) {
                sel.value = currentVal;
            }
        });
        // Update task display
        updateTaskDisplay();
    }

    // Update task display based on selected model type
    function updateTaskDisplay() {
        var typeSelect = document.getElementById('model-type-input');
        var taskDisplay = document.getElementById('model-task-display');
        var taskInput = document.getElementById('model-task-input');
        if (!typeSelect || !taskDisplay) return;
        var mt = findModelType(typeSelect.value);
        var task = mt ? mt.task : 'detect';
        taskDisplay.textContent = getTaskLabel(task);
        if (taskInput) taskInput.value = task;
    }

    function renderModels() {
        var container = document.getElementById('models-list');
        if (!container) return;

        if (_models.length === 0) {
            container.innerHTML = '<div class="no-data-center"><div class="no-data-icon">🧠</div><div class="no-data-text">' + I18n.t('model.noModels') + '</div><div class="no-data-hint">' + I18n.t('model.clickAdd') + '</div></div>';
            return;
        }

        var html = '<div class="models-grid">';
        _models.forEach(function (m) {
            var relatedProfiles = _profiles.filter(function (p) { return (p.model_key || 'default') === m.id; });
            var taskColor = { detect: '#3b82f6', pose: '#8b5cf6', segmentation: '#10b981', classify: '#f59e0b' }[m.task] || '#6b7280';
            var isEnabled = m.enabled !== false;

            html += '<div class="model-card' + (!isEnabled ? ' model-card-disabled' : '') + '">';
            html += '<div class="model-card-header">';
            html += '<div class="model-card-icon" style="background:' + taskColor + '22;color:' + taskColor + ';border:1px solid ' + taskColor + '44">🧠</div>';
            html += '<div class="model-card-title">';
            html += '<div class="model-card-name">' + Utils.escHtml(m.id) + '</div>';
            html += '<div class="model-card-meta">';
            html += '<span class="model-task-badge" style="background:' + taskColor + '22;color:' + taskColor + '">' + (m.task || 'detect').toUpperCase() + '</span>';
            html += '<span class="model-card-type">' + Utils.escHtml(findModelType(m.type) ? findModelType(m.type).label : (m.type || '')) + '</span>';
            if (m.input_size) html += '<span class="model-card-type">' + m.input_size + 'px</span>';
            html += '</div></div>';
            // Enabled/disabled status badge
            if (isEnabled) {
                html += '<span class="model-status-badge model-status-enabled">' + I18n.t('model.statusEnabled') + '</span>';
            } else {
                html += '<span class="model-status-badge model-status-disabled">' + I18n.t('model.statusDisabled') + '</span>';
            }
            html += '</div>';

            html += '<div class="model-card-body">';
            html += '<div class="model-card-path" title="' + Utils.escHtml(m.model_path || '') + '">📁 ' + Utils.escHtml(m.model_path || '-') + '</div>';
            if (m.description) html += '<div class="model-card-desc">' + Utils.escHtml(m.description) + '</div>';

            // Model parameters summary
            html += '<div class="model-card-params">';
            html += '<span class="model-param-tag">' + I18n.t('model.numThreads') + ': ' + (m.num_threads != null ? m.num_threads : 1) + '</span>';
            html += '<span class="model-param-tag">conf: ' + (m.conf_threshold != null ? m.conf_threshold : 0.45) + '</span>';
            html += '<span class="model-param-tag">iou: ' + (m.iou_threshold != null ? m.iou_threshold : 0.5) + '</span>';
            html += '<span class="model-param-tag">' + (m.half !== false ? 'FP16' : 'FP32') + '</span>';
            if (m.segmentation) html += '<span class="model-param-tag model-param-tag-seg">' + I18n.t('model.segmentation') + '</span>';
            html += '</div>';

            if (relatedProfiles.length > 0) {
                html += '<div class="model-card-profiles">';
                html += '<div class="model-card-profiles-label">' + I18n.t('model.linkedProfile') + '</div>';
                relatedProfiles.slice(0, 2).forEach(function (p) {
                    html += '<div class="model-card-profile-tag">🔗 ' + Utils.escHtml(p.name) + '</div>';
                });
                if (relatedProfiles.length > 2) {
                    html += '<div class="model-card-profile-more">+' + (relatedProfiles.length - 2) + '</div>';
                }
                html += '</div>';
            }
            html += '</div>';

            html += '<div class="model-card-actions">';
            var modelPending = _pendingActions[m.id];
            var isToggling = modelPending === 'enable' || modelPending === 'disable';
            var isDeleting = modelPending === 'delete';
            if (isEnabled) {
                html += '<button class="btn-sm btn-warning-sm" data-disable-model="' + Utils.escHtml(m.id) + '"' + (isToggling ? ' disabled' : '') + '>' + (isToggling ? (I18n.t('model.toggling') || 'Switching...') : I18n.t('model.disableModel')) + '</button>';
            } else {
                html += '<button class="btn-sm btn-success-sm" data-enable-model="' + Utils.escHtml(m.id) + '"' + (isToggling ? ' disabled' : '') + '>' + (isToggling ? (I18n.t('model.toggling') || 'Switching...') : I18n.t('model.enableModel')) + '</button>';
            }
            html += '<button class="btn-sm" data-edit-model="' + Utils.escHtml(m.id) + '">' + I18n.t('users.edit') + '</button>';
            html += '<button class="btn-sm btn-danger-sm" data-delete-model="' + Utils.escHtml(m.id) + '"' + (isDeleting ? ' disabled' : '') + '>' + (isDeleting ? I18n.t('model.deleting') || 'Deleting...' : I18n.t('users.delete')) + '</button>';
            html += '</div>';
            html += '</div>';
        });
        html += '</div>';
        container.innerHTML = html;

        container.querySelectorAll('[data-edit-model]').forEach(function (btn) {
            btn.addEventListener('click', function () { editModel(this.dataset.editModel); });
        });
        container.querySelectorAll('[data-delete-model]').forEach(function (btn) {
            btn.addEventListener('click', function () { deleteModel(this.dataset.deleteModel); });
        });
        container.querySelectorAll('[data-enable-model]').forEach(function (btn) {
            btn.addEventListener('click', function () { toggleModel(this.dataset.enableModel, true); });
        });
        container.querySelectorAll('[data-disable-model]').forEach(function (btn) {
            btn.addEventListener('click', function () { toggleModel(this.dataset.disableModel, false); });
        });
    }

    function showAddForm() {
        _editingKey = null;
        var modal = document.getElementById('model-modal');
        document.getElementById('model-modal-title').textContent = I18n.t('model.addNew');
        document.getElementById('model-key-input').value = '';
        document.getElementById('model-key-input').disabled = false;
        // Set default model type to first available
        var typeSelect = document.getElementById('model-type-input');
        if (typeSelect) {
            typeSelect.disabled = false;
            if (_modelTypes.length > 0) {
                typeSelect.value = _modelTypes[0].value;
            }
        }
        document.getElementById('model-path-input').value = '';
        document.getElementById('model-path-input').disabled = false;
        document.getElementById('model-input-size-input').value = '640';
        document.getElementById('model-desc-input').value = '';
        // Reset inference parameters to defaults
        document.getElementById('model-num-threads-input').value = '1';
        document.getElementById('model-conf-threshold-input').value = '0.45';
        document.getElementById('model-iou-threshold-input').value = '0.5';
        document.getElementById('model-num-classes-input').value = '80';
        document.getElementById('model-classes-input').value = '0';
        document.getElementById('model-half-input').checked = true;
        document.getElementById('model-segmentation-input').checked = false;
        updateTaskDisplay();
        modal.classList.remove('hidden');
    }

    function editModel(key) {
        var model = _models.find(function (m) { return m.id === key; });
        if (!model) return;

        _editingKey = key;
        var modal = document.getElementById('model-modal');
        document.getElementById('model-modal-title').textContent = I18n.t('model.editModel');
        document.getElementById('model-key-input').value = model.id;
        document.getElementById('model-key-input').disabled = true;
        var typeSelect = document.getElementById('model-type-input');
        if (typeSelect) {
            // Try to set the model type; if not in list, add a custom option
            var mt = findModelType(model.type);
            if (!mt && model.type) {
                var opt = document.createElement('option');
                opt.value = model.type;
                opt.textContent = model.type;
                typeSelect.appendChild(opt);
            }
            typeSelect.value = model.type || '';
            // Disable type select when editing (type cannot be changed via PATCH)
            typeSelect.disabled = true;
        }
        document.getElementById('model-path-input').value = model.model_path || '';
        document.getElementById('model-path-input').disabled = true;
        document.getElementById('model-input-size-input').value = model.input_size || 640;
        document.getElementById('model-desc-input').value = model.description || '';
        // Fill inference parameters from model data
        document.getElementById('model-num-threads-input').value = model.num_threads != null ? model.num_threads : 1;
        document.getElementById('model-conf-threshold-input').value = model.conf_threshold != null ? model.conf_threshold : 0.45;
        document.getElementById('model-iou-threshold-input').value = model.iou_threshold != null ? model.iou_threshold : 0.5;
        document.getElementById('model-num-classes-input').value = model.num_classes != null ? model.num_classes : 80;
        document.getElementById('model-classes-input').value = (model.classes || [0]).join(', ');
        document.getElementById('model-half-input').checked = model.half !== false;
        document.getElementById('model-segmentation-input').checked = !!model.segmentation;
        updateTaskDisplay();
        modal.classList.remove('hidden');
    }

    function saveModel() {
        var key = document.getElementById('model-key-input').value.trim();
        if (!key) return;

        var saveBtn = document.getElementById('btn-save-model');
        if (saveBtn.disabled) return;
        saveBtn.disabled = true;
        saveBtn.textContent = I18n.t('model.saving') || 'Saving...';

        // Parse classes from comma-separated input
        var classesStr = document.getElementById('model-classes-input').value.trim();
        var classes = classesStr.split(',').map(function (s) { return parseInt(s.trim()); }).filter(function (n) { return !isNaN(n); });
        if (classes.length === 0) classes = [0];

        var inputSize = parseInt(document.getElementById('model-input-size-input').value) || 640;
        var numThreads = parseInt(document.getElementById('model-num-threads-input').value) || 1;
        var confThreshold = parseFloat(document.getElementById('model-conf-threshold-input').value) || 0.45;
        var iouThreshold = parseFloat(document.getElementById('model-iou-threshold-input').value) || 0.5;
        var numClasses = parseInt(document.getElementById('model-num-classes-input').value) || 80;
        var half = document.getElementById('model-half-input').checked;
        var segmentation = document.getElementById('model-segmentation-input').checked;
        var description = document.getElementById('model-desc-input').value.trim();

        if (_editingKey) {
            // Editing existing model - use PATCH to update parameters only
            Auth.authFetch('/api/v1/models/' + encodeURIComponent(key), {
                method: 'PATCH',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({
                    num_threads: numThreads,
                    conf_threshold: confThreshold,
                    iou_threshold: iouThreshold,
                    num_classes: numClasses,
                    classes: classes,
                    half: half,
                    segmentation: segmentation,
                    input_size: inputSize,
                    description: description
                })
            }).then(function (r) {
                if (!r.ok) return r.json().then(function (d) { throw new Error(d.error || d.message || 'Update failed'); });
                return r.json();
            }).then(function () {
                document.getElementById('model-modal').classList.add('hidden');
                loadModels();
            }).catch(function (e) {
                alert(I18n.t('model.saveFailed') + ': ' + e.message);
            }).finally(function () {
                saveBtn.disabled = false;
                saveBtn.textContent = I18n.t('common.save');
            });
        } else {
            // Adding new model - use POST
            var type = document.getElementById('model-type-input').value.trim();
            var modelPath = document.getElementById('model-path-input').value.trim();
            var mt = findModelType(type);
            var task = mt ? mt.task : 'detect';

            var body = {
                key: key,
                config: {
                    type: type,
                    model_path: modelPath,
                    task: task,
                    input_size: inputSize,
                    description: description,
                    num_threads: numThreads,
                    conf_threshold: confThreshold,
                    iou_threshold: iouThreshold,
                    num_classes: numClasses,
                    classes: classes,
                    half: half,
                    segmentation: segmentation || task === 'segmentation'
                }
            };

            Auth.authFetch('/api/v1/models', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify(body)
            }).then(function (r) {
                if (!r.ok) return r.json().then(function (d) { throw new Error(d.error || d.message || 'Save failed'); });
                return r.json();
            }).then(function () {
                document.getElementById('model-modal').classList.add('hidden');
                loadModels();
            }).catch(function (e) {
                alert(I18n.t('model.saveFailed') + ': ' + e.message);
            }).finally(function () {
                saveBtn.disabled = false;
                saveBtn.textContent = I18n.t('common.save');
            });
        }
    }

    function deleteModel(key) {
        if (!confirm(I18n.t('model.confirmDelete', { key: key }))) return;
        if (_pendingActions[key]) return;
        _pendingActions[key] = 'delete';
        renderModels();
        Auth.authFetch('/api/v1/models/' + encodeURIComponent(key), {
            method: 'DELETE'
        }).then(function (r) {
            if (!r.ok) throw new Error('Delete failed');
            loadModels();
        }).catch(function () {
            alert(I18n.t('model.deleteFailed'));
        }).finally(function () {
            delete _pendingActions[key];
            loadModels();
        });
    }

    function toggleModel(key, enable) {
        var confirmMsg = enable ? I18n.t('model.enableConfirm', { key: key }) : I18n.t('model.disableConfirm', { key: key });
        if (!confirm(confirmMsg)) return;
        if (_pendingActions[key]) return;
        _pendingActions[key] = enable ? 'enable' : 'disable';
        renderModels();
        Auth.authFetch('/api/v1/models/' + encodeURIComponent(key) + '/toggle', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ enabled: enable })
        }).then(function (r) {
            if (!r.ok) return r.json().then(function (d) { throw new Error(d.error || d.message || 'Toggle failed'); });
            return r.json();
        }).then(function () {
            loadModels();
        }).catch(function (e) {
            alert(I18n.t('model.toggleFailed') + ': ' + (e.message || ''));
        }).finally(function () {
            delete _pendingActions[key];
            loadModels();
        });
    }

    var _initialized = false;

    function init() {
        if (_initialized) return;
        _initialized = true;

        var btnAdd = document.getElementById('btn-add-model');
        if (btnAdd) btnAdd.addEventListener('click', showAddForm);

        var btnSave = document.getElementById('btn-save-model');
        if (btnSave) btnSave.addEventListener('click', saveModel);

        var btnCancel = document.getElementById('btn-cancel-model');
        if (btnCancel) btnCancel.addEventListener('click', function () {
            document.getElementById('model-modal').classList.add('hidden');
        });

        var btnClose = document.getElementById('btn-close-model-modal');
        if (btnClose) btnClose.addEventListener('click', function () {
            document.getElementById('model-modal').classList.add('hidden');
        });

        var overlay = document.querySelector('#model-modal .modal-overlay');
        if (overlay) overlay.addEventListener('click', function () {
            document.getElementById('model-modal').classList.add('hidden');
        });
    }

    return {
        init: init,
        loadModels: loadModels,
        showAddForm: showAddForm,
        saveModel: saveModel,
        editModel: editModel,
        deleteModel: deleteModel,
        onTypeChange: updateTaskDisplay
    };
})();

// Expose to App namespace
window.App = window.App || {};
window.App.ModelsPanel = ModelsPanel;