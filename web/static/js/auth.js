(function(global) {
  'use strict';
  var App = global.App || {};

var Auth = (function () {
    var TOKEN_KEY = 'raven_jwt_token';
    var USER_KEY = 'raven_current_user';

    function getToken() {
        return localStorage.getItem(TOKEN_KEY) || '';
    }

    function setToken(token) {
        localStorage.setItem(TOKEN_KEY, token);
    }

    function getUser() {
        try {
            return JSON.parse(localStorage.getItem(USER_KEY) || 'null');
        } catch (e) {
            return null;
        }
    }

    function setUser(user) {
        localStorage.setItem(USER_KEY, JSON.stringify(user));
    }

    function isLoggedIn() {
        return !!getToken();
    }

    function isAdmin() {
        var user = getUser();
        return user && user.role === 'admin';
    }

    function logout() {
        localStorage.removeItem(TOKEN_KEY);
        localStorage.removeItem(USER_KEY);
        showLoginPage();
    }

    // ─── JWT 工具 ──────────────────────────────────────────────────────────────
    // P0-3: 解析 JWT payload 获取 scope 等信息（不含验签）
    function decodeToken(token) {
        try {
            var parts = token.split('.');
            if (parts.length !== 3) return null;
            return JSON.parse(atob(parts[1]));
        } catch (e) {
            return null;
        }
    }

    function isPasswordChangeScope() {
        var token = getToken();
        if (!token) return false;
        var payload = decodeToken(token);
        return payload && payload.scope === 'password_change';
    }

    // ─── 登录 ──────────────────────────────────────────────────────────────────
    function login(username, password) {
        return fetch('/api/v1/auth/login', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ username: username, password: password })
        })
        .then(function (r) {
            if (!r.ok) {
                return r.json().then(function (d) {
                    // P0-3: 处理 403 PASSWORD_EXPIRED — 提取受限 token
                    if (r.status === 403 && d && d.error && d.error.code === 'PASSWORD_EXPIRED' && d.data && d.data.token) {
                        setToken(d.data.token);
                        setUser(d.data.user);
                        return { passwordChangeRequired: true };
                    }
                    throw new Error((d.error && d.error.message) || I18n.t('login.errorFailed'));
                });
            }
            return r.json();
        })
        .then(function (result) {
            // P0-3: 如果返回标记，直接返回给调用方（不保存正常 token）
            if (result && result.passwordChangeRequired) {
                return result;
            }
            var data = result.data || result;
            if (data.token) {
                setToken(data.token);
                setUser(data.user);
                return { user: data.user };
            }
            throw new Error(I18n.t('login.errorResponse'));
        });
    }

    // ─── 修改密码 ──────────────────────────────────────────────────────────────
    function changePassword(oldPassword, newPassword) {
        // 使用裸 fetch 而非 authFetch，避免受限 token 过期时被 authFetch 的 401 拦截器强制退出
        return fetch('/api/v1/auth/change-password', {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json',
                'Authorization': 'Bearer ' + getToken(),
            },
            body: JSON.stringify({ old_password: oldPassword, new_password: newPassword })
        })
        .then(function (r) {
            if (!r.ok) return r.json().then(function (d) { throw new Error((d.error && d.error.message) || I18n.t('changePassword.changeFailed')); });
            return r.json();
        })
        .then(function (resp) {
            var data = resp.data || resp;
            if (data.token) {
                // 更新为全 scope 的 JWT
                setToken(data.token);
                setUser(data.user);
                return data;
            }
            throw new Error(I18n.t('changePassword.changeFailed'));
        });
    }

    // ─── 认证 Header & Fetch ──────────────────────────────────────────────────
    function authHeaders() {
        var token = getToken();
        if (token) {
            return { 'Authorization': 'Bearer ' + token };
        }
        return {};
    }

    function authFetch(url, options) {
        options = options || {};
        options.headers = options.headers || {};
        var extra = authHeaders();
        for (var k in extra) {
            if (extra.hasOwnProperty(k)) {
                options.headers[k] = extra[k];
            }
        }
        if (options.body && typeof options.body === 'object' && !(options.body instanceof FormData)) {
            options.headers['Content-Type'] = 'application/json';
            options.body = JSON.stringify(options.body);
        }
        return fetch(url, options).then(function (r) {
            if (r.status === 401) {
                logout();
                throw new Error(I18n.t('login.errorExpired'));
            }
            return r;
        });
    }

    // ─── UI 切换 ───────────────────────────────────────────────────────────────
    function showLoginPage() {
        var appEl = document.querySelector('.app');
        var loginEl = document.getElementById('login-page');
        var cpEl = document.getElementById('change-password-page');
        if (appEl) appEl.style.display = 'none';
        if (cpEl) cpEl.style.display = 'none';
        if (loginEl) loginEl.style.display = 'flex';
    }

    function showChangePasswordPage() {
        var appEl = document.querySelector('.app');
        var loginEl = document.getElementById('login-page');
        var cpEl = document.getElementById('change-password-page');
        if (appEl) appEl.style.display = 'none';
        if (loginEl) loginEl.style.display = 'none';
        if (cpEl) cpEl.style.display = 'flex';
        // 聚焦旧密码输入框
        var oldPwEl = document.getElementById('cp-old-password');
        if (oldPwEl) setTimeout(function () { oldPwEl.focus(); }, 100);
    }

    function showApp() {
        var appEl = document.querySelector('.app');
        var loginEl = document.getElementById('login-page');
        var cpEl = document.getElementById('change-password-page');
        if (loginEl) loginEl.style.display = 'none';
        if (cpEl) cpEl.style.display = 'none';
        if (appEl) appEl.style.display = 'flex';
    }

    // ─── 初始化 ────────────────────────────────────────────────────────────────
    function init() {
        var loginEl = document.getElementById('login-page');
        if (!loginEl) return;

        // --- 登录表单 ---
        var form = document.getElementById('login-form');
        var errorEl = document.getElementById('login-error');

        form.addEventListener('submit', function (e) {
            e.preventDefault();
            var username = document.getElementById('login-username').value.trim();
            var password = document.getElementById('login-password').value;
            if (!username || !password) {
                errorEl.textContent = I18n.t('login.errorRequired');
                return;
            }
            errorEl.textContent = '';
            var submitBtn = form.querySelector('button[type="submit"]');
            if (submitBtn.disabled) return;
            submitBtn.disabled = true;
            submitBtn.textContent = I18n.t('login.submitting');
            login(username, password).then(function (result) {
                if (result && result.passwordChangeRequired) {
                    // P0-3: 默认密码需要修改 → 显示修改密码页面
                    showChangePasswordPage();
                    return;
                }
                showApp();
                if (typeof initApp === 'function') initApp();
                UsersPanel.init();
                SystemConfigPanel.init();
                Auth.updateUserDisplay();
            }).catch(function (err) {
                errorEl.textContent = err.message || I18n.t('login.errorFailed');
            }).finally(function () {
                submitBtn.disabled = false;
                submitBtn.textContent = I18n.t('login.submit');
            });
        });

        // --- 修改密码表单 ---
        var cpForm = document.getElementById('change-password-form');
        var cpErrorEl = document.getElementById('cp-error');

        cpForm.addEventListener('submit', function (e) {
            e.preventDefault();
            var oldPw = document.getElementById('cp-old-password').value;
            var newPw = document.getElementById('cp-new-password').value;
            var confirmPw = document.getElementById('cp-confirm-password').value;

            if (!oldPw) {
                cpErrorEl.textContent = I18n.t('changePassword.oldPasswordRequired');
                return;
            }
            if (newPw.length < 6) {
                cpErrorEl.textContent = I18n.t('changePassword.newPasswordMinLength');
                return;
            }
            if (newPw !== confirmPw) {
                cpErrorEl.textContent = I18n.t('changePassword.passwordMismatch');
                return;
            }

            cpErrorEl.textContent = '';
            var submitBtn = cpForm.querySelector('button[type="submit"]');
            submitBtn.disabled = true;
            submitBtn.textContent = I18n.t('changePassword.changing');

            changePassword(oldPw, newPw).then(function () {
                // 改密成功 → 进入主应用（token 已更新为全 scope）
                showApp();
                if (typeof initApp === 'function') initApp();
                UsersPanel.init();
                SystemConfigPanel.init();
                Auth.updateUserDisplay();
            }).catch(function (err) {
                cpErrorEl.textContent = err.message || I18n.t('changePassword.changeFailed');
            }).finally(function () {
                submitBtn.disabled = false;
                submitBtn.textContent = I18n.t('changePassword.submit');
            });
        });

        // --- 修改密码页 → 返回登录 ---
        document.getElementById('btn-cp-logout').addEventListener('click', function () {
            logout();
        });

        // --- 退出登录 ---
        document.getElementById('btn-logout').addEventListener('click', function () {
            logout();
        });

        // --- 会话恢复 ---
        if (isLoggedIn()) {
            // P0-3: 检查 token 是否是 password_change scope
            if (isPasswordChangeScope()) {
                showChangePasswordPage();
                return;
            }

            authFetch('/api/v1/auth/me').then(function (r) {
                if (r.ok) return r.json();
                // 如果返回 403 PASSWORD_EXPIRED，显示修改密码页面
                if (r.status === 403) {
                    return r.json().then(function (d) {
                        if (d && d.error && d.error.code === 'PASSWORD_EXPIRED') {
                            throw { _code: 'PASSWORD_EXPIRED' };
                        }
                        throw new Error('token invalid');
                    });
                }
                throw new Error('token invalid');
            }).then(function (resp) {
                var data = resp.data || resp;
                setUser(data);
                showApp();
                if (typeof initApp === 'function') initApp();
                UsersPanel.init();
                SystemConfigPanel.init();
                Auth.updateUserDisplay();
            }).catch(function (err) {
                if (err && err._code === 'PASSWORD_EXPIRED') {
                    showChangePasswordPage();
                    return;
                }
                logout();
            });
        } else {
            showLoginPage();
        }
    }

    function updateUserDisplay() {
        var user = getUser();
        var el = document.getElementById('current-user-name');
        if (el && user) {
            el.textContent = user.display_name || user.username || 'User';
        }
        var roleEl = document.getElementById('current-user-role');
        if (roleEl && user) {
            roleEl.textContent = user.role || '';
        }
        var adminItems = document.querySelectorAll('.admin-only');
        for (var i = 0; i < adminItems.length; i++) {
            adminItems[i].style.display = isAdmin() ? '' : 'none';
        }
    }

    return {
        getToken: getToken,
        isLoggedIn: isLoggedIn,
        isAdmin: isAdmin,
        logout: logout,
        authFetch: authFetch,
        authHeaders: authHeaders,
        init: init,
        showApp: showApp,
        showLoginPage: showLoginPage,
        showChangePasswordPage: showChangePasswordPage,
        changePassword: changePassword,
        updateUserDisplay: updateUserDisplay
    };
})();


  // Expose to global and App namespace
  global.Auth = Auth;
  global.App.Auth = Auth;
})(window);
