var SystemConfigPanel = (function () {
    var initialized = false;
    var currentCategory = '';
    var editValues = {};

    function loadCategories() {
        Auth.authFetch('/api/v1/configs/categories')
            .then(function (r) { return r.json(); })
            .then(function (resp) {
                var data = resp.data || resp;
                var categories = data.categories || [];
                renderCategories(categories);
                if (categories.length > 0 && !currentCategory) {
                    currentCategory = categories[0];
                    loadConfigs(currentCategory);
                }
            })
            .catch(function (err) {
                console.error('[Config] load categories failed:', err);
            });
    }

    function renderCategories(categories) {
        var nav = document.getElementById('config-categories');
        if (!nav) return;
        Utils.clearElement(nav);

        var icons = { channel: '📹', runtime: '⚡', webrtc: '🌐', tracker: '🎯' };
        var labels = {
            channel: I18n.t('config.channelCat'), runtime: I18n.t('config.runtimeCat'),
            webrtc: 'WebRTC', tracker: I18n.t('config.trackerCat')
        };

        categories.forEach(function (cat) {
            var btn = document.createElement('button');
            btn.className = 'config-cat-btn' + (cat === currentCategory ? ' active' : '');
            btn.innerHTML = '<span class="cat-icon">' + (icons[cat] || '⚙️') + '</span> ' +
                '<span class="cat-label">' + (labels[cat] || cat) + '</span>';
            btn.addEventListener('click', function () {
                currentCategory = cat;
                loadConfigs(cat);
                var btns = nav.querySelectorAll('.config-cat-btn');
                for (var i = 0; i < btns.length; i++) btns[i].classList.remove('active');
                btn.classList.add('active');
            });
            nav.appendChild(btn);
        });
    }

    function loadConfigs(category) {
        Auth.authFetch('/api/v1/configs?category=' + encodeURIComponent(category))
            .then(function (r) { return r.json(); })
            .then(function (resp) {
                var data = resp.data || resp;
                var configs = data.items || [];
                editValues = {};
                configs.forEach(function (c) { editValues[c.key] = c.value; });
                renderConfigs(configs);
            })
            .catch(function (err) {
                console.error('[Config] load configs failed:', err);
            });
    }

    function renderConfigs(configs) {
        var container = document.getElementById('config-items');
        if (!container) return;
        Utils.clearElement(container);

        var header = document.getElementById('config-category-title');
        if (header) {
            var labels = {
                channel: I18n.t('config.channelCat'), runtime: I18n.t('config.runtimeCat'),
                webrtc: 'WebRTC', tracker: I18n.t('config.trackerCat')
            };
            header.textContent = labels[currentCategory] || currentCategory;
        }

        if (configs.length === 0) {
            Utils.setContent(container, Utils.createElement("p", "no-data", I18n.t("config.noConfigs")));
            return;
        }

        configs.sort(function (a, b) { return (a.sort_order || 0) - (b.sort_order || 0); });

        configs.forEach(function (cfg) {
            var row = document.createElement('div');
            row.className = 'config-row';
            row.dataset.key = cfg.key;

            var isChanged = (editValues[cfg.key] || cfg.value) !== cfg.value;

            var inputHtml;
            if (cfg.value_type === 'bool') {
                inputHtml = '<select class="config-input" data-key="' + Utils.escHtml(cfg.key) + '" data-original="' + Utils.escHtml(cfg.value) + '" data-value-type="' + Utils.escHtml(cfg.value_type) + '">' +
                    '<option value="true"' + (cfg.value === 'true' ? ' selected' : '') + '>true</option>' +
                    '<option value="false"' + (cfg.value === 'false' ? ' selected' : '') + '>false</option>' +
                    '</select>';
            } else if (cfg.value_type === 'int') {
                inputHtml = '<input type="number" class="config-input" data-key="' + Utils.escHtml(cfg.key) + '" data-original="' + Utils.escHtml(cfg.value) + '" data-value-type="' + Utils.escHtml(cfg.value_type) + '" value="' + Utils.escHtml(cfg.value) + '">';
            } else {
                inputHtml = '<input type="text" class="config-input" data-key="' + Utils.escHtml(cfg.key) + '" data-original="' + Utils.escHtml(cfg.value) + '" data-value-type="' + Utils.escHtml(cfg.value_type) + '" value="' + Utils.escHtml(cfg.value) + '">';
            }

            row.innerHTML =
                '<div class="config-key-col">' +
                    '<div class="config-key">' + Utils.escHtml(cfg.key) + '</div>' +
                    '<div class="config-desc">' + Utils.escHtml(cfg.description || '') + '</div>' +
                '</div>' +
                '<div class="config-value-col">' + inputHtml + '</div>' +
                '<div class="config-meta-col">' +
                    '<span class="type-badge">' + Utils.escHtml(cfg.value_type) + '</span>' +
                    '<button class="btn-sm btn-danger-sm btn-delete-config" data-category="' + Utils.escHtml(cfg.category) + '" data-key="' + Utils.escHtml(cfg.key) + '" title="' + I18n.t('users.delete') + '">✕</button>' +
                '</div>';

            container.appendChild(row);
        });

        container.querySelectorAll('.config-input').forEach(function (input) {
            input.addEventListener('change', function () {
                editValues[this.dataset.key] = this.value;
                updateSaveButton();
            });
        });

        container.querySelectorAll('.btn-delete-config').forEach(function (btn) {
            btn.addEventListener('click', function () {
                deleteConfig(btn.dataset.category, btn.dataset.key);
            });
        });

        updateSaveButton();
    }

    function updateSaveButton() {
        var btn = document.getElementById('btn-save-configs');
        if (!btn) return;
        var inputs = document.querySelectorAll('.config-input');
        var changed = 0;
        inputs.forEach(function (input) {
            if (input.value !== input.dataset.original) changed++;
        });
        btn.textContent = changed > 0 ? I18n.t('config.saveWithChanges', { count: changed }) : I18n.t('config.save');
        btn.disabled = changed === 0;
    }

    function saveConfigs() {
        var inputs = document.querySelectorAll('.config-input');
        var items = [];
        inputs.forEach(function (input) {
            var key = input.dataset.key;
            var original = input.dataset.original;
            var value = input.value;
            if (value !== original) {
                items.push({
                    category: currentCategory,
                    key: key,
                    value: value,
                    value_type: input.dataset.valueType || 'string'
                });
            }
        });

        if (items.length === 0) return;

        var saveBtn = document.getElementById('btn-save-configs');
        saveBtn.disabled = true;
        saveBtn.textContent = I18n.t('config.saving');

        Auth.authFetch('/api/v1/configs', {
            method: 'POST',
            body: { configs: items }
        })
        .then(function (r) {
            if (!r.ok) return r.json().then(function (d) { throw new Error((d.error && d.error.message) || I18n.t('config.saveFailed')); });
            return r.json();
        })
        .then(function () {
            loadConfigs(currentCategory);
        })
        .catch(function (err) {
            alert(err.message || I18n.t('config.saveFailed'));
        })
        .finally(function () {
            updateSaveButton();
        });
    }

    function deleteConfig(category, key) {
        if (!confirm(I18n.t('config.deleteConfirm', { key: key }))) return;
        var deleteBtn = document.querySelector('.btn-delete-config[data-key="' + key + '"]');
        if (deleteBtn) {
            if (deleteBtn.disabled) return;
            deleteBtn.disabled = true;
            deleteBtn.textContent = '...';
        }
        Auth.authFetch('/api/v1/configs/' + encodeURIComponent(category) + '/' + encodeURIComponent(key), {
            method: 'DELETE'
        })
        .then(function () {
            loadConfigs(currentCategory);
            loadCategories();
        })
        .catch(function (err) {
            alert(err.message || I18n.t('config.deleteFailed'));
        })
        .finally(function () {
            if (deleteBtn) {
                deleteBtn.disabled = false;
                deleteBtn.textContent = '✕';
            }
        });
    }

    function showAddForm() {
        var modal = document.getElementById('config-add-modal');
        document.getElementById('new-config-category').value = currentCategory;
        document.getElementById('new-config-key').value = '';
        document.getElementById('new-config-value').value = '';
        document.getElementById('new-config-type').value = 'string';
        document.getElementById('new-config-desc').value = '';
        modal.classList.remove('hidden');
    }

    function addConfig() {
        var category = document.getElementById('new-config-category').value.trim();
        var key = document.getElementById('new-config-key').value.trim();
        var value = document.getElementById('new-config-value').value;
        var valueType = document.getElementById('new-config-type').value;
        var desc = document.getElementById('new-config-desc').value.trim();

        if (!category || !key) {
            alert(I18n.t('config.categoryAndKeyRequired'));
            return;
        }

        var saveBtn = document.getElementById('btn-save-new-config');
        if (saveBtn.disabled) return;
        saveBtn.disabled = true;
        saveBtn.textContent = I18n.t('config.saving');

        Auth.authFetch('/api/v1/configs', {
            method: 'POST',
            body: { configs: [{ category: category, key: key, value: value, value_type: valueType, description: desc }] }
        })
        .then(function (r) {
            if (!r.ok) return r.json().then(function (d) { throw new Error((d.error && d.error.message) || I18n.t('config.addFailed')); });
            return r.json();
        })
        .then(function () {
            document.getElementById('config-add-modal').classList.add('hidden');
            loadCategories();
            currentCategory = category;
            loadConfigs(category);
        })
        .catch(function (err) {
            alert(err.message || I18n.t('config.addFailed'));
        })
        .finally(function () {
            saveBtn.disabled = false;
            saveBtn.textContent = I18n.t('config.save');
        });
    }

    function closeAddModal() {
        document.getElementById('config-add-modal').classList.add('hidden');
    }

    function init() {
        if (initialized) return;
        initialized = true;

        var btnSave = document.getElementById('btn-save-configs');
        if (btnSave) btnSave.addEventListener('click', saveConfigs);

        var btnAdd = document.getElementById('btn-add-config');
        if (btnAdd) btnAdd.addEventListener('click', showAddForm);

        var btnSaveNew = document.getElementById('btn-save-new-config');
        if (btnSaveNew) btnSaveNew.addEventListener('click', addConfig);

        var btnCancelNew = document.getElementById('btn-cancel-new-config');
        if (btnCancelNew) btnCancelNew.addEventListener('click', closeAddModal);

        var btnCloseAdd = document.getElementById('btn-close-config-add-modal');
        if (btnCloseAdd) btnCloseAdd.addEventListener('click', closeAddModal);
    }

    return {
        init: init,
        loadCategories: loadCategories,
        loadConfigs: loadConfigs,
        deleteConfig: deleteConfig
    };
})();

// Expose to App namespace
window.App = window.App || {};
window.App.SystemConfigPanel = SystemConfigPanel;