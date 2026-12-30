/**
 * view-switcher.js - 顶部导航视图切换与语言切换逻辑
 *
 * M34: 从 app.js 第二个 IIFE（原 L1447-1499）抽出。
 * 该块不与 app.js 主 IIFE 共享任何闭包变量，仅依赖全局单例
 * （I18n / Auth / ModelsPanel / IntegrationsPanel / UsersPanel / SystemConfigPanel），
 * 属于可安全剥离的独立模块。
 */
(function () {
    'use strict';

    function switchView(viewName) {
        var views = ['main', 'models', 'integrations', 'users', 'config'];
        views.forEach(function (v) {
            var el = document.getElementById('view-' + v);
            if (el) el.style.display = v === viewName ? '' : 'none';
        });

        var layout = document.querySelector('.layout');
        if (layout) layout.style.display = viewName === 'main' ? '' : 'none';

        var navBtns = document.querySelectorAll('.topbar-nav-btn');
        for (var i = 0; i < navBtns.length; i++) {
            navBtns[i].classList.toggle('active', navBtns[i].dataset.view === viewName);
        }

        if (viewName === 'models') { ModelsPanel.init(); ModelsPanel.loadModels(); }
        if (viewName === 'integrations') { IntegrationsPanel.load(); }
        if (viewName === 'users') UsersPanel.loadUsers();
        if (viewName === 'config') {
            SystemConfigPanel.loadCategories();
        }
    }

    document.querySelectorAll('.topbar-nav-btn').forEach(function (btn) {
        btn.addEventListener('click', function () {
            switchView(this.dataset.view);
        });
    });

    var langBtn = document.getElementById('btn-lang-switch');
    if (langBtn) {
        langBtn.addEventListener('click', function () {
            var current = I18n.getLang();
            I18n.setLang(current === 'zh' ? 'en' : 'zh');
            this.textContent = current === 'zh' ? '中文' : 'EN';
        });
    }

    window.initApp = function () {
        switchView('main');
    };

    I18n.init().then(function () {
        var langBtnEl = document.getElementById('btn-lang-switch');
        if (langBtnEl) {
            langBtnEl.textContent = I18n.getLang() === 'zh' ? 'EN' : '中文';
        }
        if (typeof Auth !== 'undefined') {
            Auth.init();
        }
    });
})();
