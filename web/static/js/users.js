var UsersPanel = (function () {
    var initialized = false;

    function loadUsers() {
        Auth.authFetch('/api/v1/users')
            .then(function (r) { return r.json(); })
            .then(function (resp) {
                var data = resp.data || resp;
                var users = data.items || [];
                renderUsers(users);
            })
            .catch(function (err) {
                console.error('[Users] load failed:', err);
            });
    }

    function renderUsers(users) {
        var container = document.getElementById('users-list');
        if (!container) return;
        Utils.clearElement(container);

        if (users.length === 0) {
            Utils.setContent(container, Utils.createElement("p", "no-data", I18n.t("users.noUsers")));
            return;
        }

        var table = document.createElement('table');
        table.className = 'data-table';
        table.innerHTML = '<thead><tr>' +
            '<th>' + I18n.t('users.username') + '</th><th>' + I18n.t('users.displayName') + '</th><th>' + I18n.t('users.role') + '</th><th>' + I18n.t('users.status') + '</th><th>' + I18n.t('users.lastLogin') + '</th><th>' + I18n.t('users.operations') + '</th>' +
            '</tr></thead><tbody></tbody>';

        var tbody = table.querySelector('tbody');
        users.forEach(function (user) {
            var tr = document.createElement('tr');
            var statusClass = user.status === 'active' ? 'status-active' : 'status-disabled';
            var roleClass = 'role-' + (user.role || 'viewer');
            var lastLogin = user.last_login_at ? new Date(user.last_login_at).toLocaleString() : '-';
            tr.innerHTML =
                '<td><code>' + Utils.escHtml(user.username) + '</code></td>' +
                '<td>' + Utils.escHtml(user.display_name || '-') + '</td>' +
                '<td><span class="role-badge ' + roleClass + '">' + Utils.escHtml(user.role) + '</span></td>' +
                '<td><span class="status-badge ' + statusClass + '">' + Utils.escHtml(user.status) + '</span></td>' +
                '<td class="text-muted">' + lastLogin + '</td>' +
                '<td class="action-cell">' +
                    '<button class="btn-sm btn-edit-user" data-user-id="' + Utils.escHtml(user.id) + '">' + I18n.t('users.edit') + '</button> ' +
                    '<button class="btn-sm btn-danger-sm btn-delete-user" data-user-id="' + Utils.escHtml(user.id) + '" data-username="' + Utils.escHtml(user.username) + '">' + I18n.t('users.delete') + '</button>' +
                '</td>';
            tbody.appendChild(tr);
        });

        table.querySelectorAll('.btn-edit-user').forEach(function (btn) {
            btn.addEventListener('click', function () { editUser(btn.dataset.userId); });
        });
        table.querySelectorAll('.btn-delete-user').forEach(function (btn) {
            btn.addEventListener('click', function () { deleteUser(btn.dataset.userId, btn.dataset.username); });
        });

        container.appendChild(table);
    }

    function showCreateForm() {
        var modal = document.getElementById('user-modal');
        var title = document.getElementById('user-modal-title');
        title.textContent = I18n.t('users.addTitle');
        document.getElementById('user-edit-id').value = '';
        document.getElementById('user-username').value = '';
        document.getElementById('user-username').disabled = false;
        document.getElementById('user-password').value = '';
        document.getElementById('user-password').placeholder = I18n.t('users.passwordPlaceholder');
        document.getElementById('user-display-name').value = '';
        document.getElementById('user-role').value = 'viewer';
        modal.classList.remove('hidden');
    }

    function editUser(id) {
        Auth.authFetch('/api/v1/users')
            .then(function (r) { return r.json(); })
            .then(function (resp) {
                var data = resp.data || resp;
                var users = data.items || [];
                var user = users.find(function (u) { return u.id === id; });
                if (!user) return;
                var modal = document.getElementById('user-modal');
                document.getElementById('user-modal-title').textContent = I18n.t('users.editTitle');
                document.getElementById('user-edit-id').value = user.id;
                document.getElementById('user-username').value = user.username;
                document.getElementById('user-username').disabled = true;
                document.getElementById('user-password').value = '';
                document.getElementById('user-password').placeholder = I18n.t('users.passwordEditPlaceholder');
                document.getElementById('user-display-name').value = user.display_name || '';
                document.getElementById('user-role').value = user.role || 'viewer';
                modal.classList.remove('hidden');
            });
    }

    function saveUser() {
        var editId = document.getElementById('user-edit-id').value;
        var username = document.getElementById('user-username').value.trim();
        var password = document.getElementById('user-password').value;
        var displayName = document.getElementById('user-display-name').value.trim();
        var role = document.getElementById('user-role').value;

        if (!editId && (!username || !password)) {
            alert(I18n.t('users.usernameAndPasswordRequired'));
            return;
        }

        var saveBtn = document.getElementById('btn-save-user');
        if (saveBtn.disabled) return;
        saveBtn.disabled = true;
        saveBtn.textContent = I18n.t('users.saveSaving');

        var payload, url, method;
        if (editId) {
            url = '/api/v1/users/' + editId;
            method = 'PUT';
            payload = { display_name: displayName, role: role };
            if (password) payload.password = password;
        } else {
            url = '/api/v1/users';
            method = 'POST';
            payload = { username: username, password: password, display_name: displayName, role: role };
        }

        Auth.authFetch(url, { method: method, body: payload })
            .then(function (r) {
                if (!r.ok) return r.json().then(function (d) { throw new Error((d.error && d.error.message) || I18n.t('users.saveFailed')); });
                return r.json();
            })
            .then(function () {
                document.getElementById('user-modal').classList.add('hidden');
                loadUsers();
            })
            .catch(function (err) {
                alert(err.message || I18n.t('users.saveFailed'));
            })
            .finally(function () {
                saveBtn.disabled = false;
                saveBtn.textContent = I18n.t('users.save');
            });
    }

    function deleteUser(id, username) {
        if (!confirm(I18n.t('users.deleteConfirm', { username: username }))) return;
        // Find and disable the delete button
        var deleteBtn = document.querySelector('.btn-delete-user[data-user-id="' + id + '"]');
        if (deleteBtn) {
            if (deleteBtn.disabled) return;
            deleteBtn.disabled = true;
            deleteBtn.textContent = I18n.t('users.deleting') || 'Deleting...';
        }
        Auth.authFetch('/api/v1/users/' + id, { method: 'DELETE' })
            .then(function (r) {
                if (!r.ok) throw new Error(I18n.t('users.deleteFailed'));
                loadUsers();
            })
            .catch(function (err) {
                alert(err.message || I18n.t('users.deleteFailed'));
            })
            .finally(function () {
                if (deleteBtn) {
                    deleteBtn.disabled = false;
                    deleteBtn.textContent = I18n.t('users.delete');
                }
            });
    }

    function closeModal() {
        document.getElementById('user-modal').classList.add('hidden');
    }

    function init() {
        if (initialized) return;
        initialized = true;

        var btnAdd = document.getElementById('btn-add-user');
        if (btnAdd) btnAdd.addEventListener('click', showCreateForm);

        var btnSave = document.getElementById('btn-save-user');
        if (btnSave) btnSave.addEventListener('click', saveUser);

        var btnCancel = document.getElementById('btn-cancel-user');
        if (btnCancel) btnCancel.addEventListener('click', closeModal);

        var btnClose = document.getElementById('btn-close-user-modal');
        if (btnClose) btnClose.addEventListener('click', closeModal);
    }

    return {
        init: init,
        loadUsers: loadUsers,
        editUser: editUser,
        deleteUser: deleteUser
    };
})();

// Expose to App namespace
window.App = window.App || {};
window.App.UsersPanel = UsersPanel;