var I18n = (function () {
    var LANG_KEY = 'raven_lang';
    // 迁移旧 key raven_web_lang → raven_lang（与 raven-console 对齐）
    if (!localStorage.getItem(LANG_KEY) && localStorage.getItem('raven_web_lang')) {
        localStorage.setItem(LANG_KEY, localStorage.getItem('raven_web_lang'));
        localStorage.removeItem('raven_web_lang');
    }
    var _lang = localStorage.getItem(LANG_KEY) || (navigator.language && navigator.language.startsWith('zh') ? 'zh' : 'en');
    var _messages = {};
    var _loaded = false;
    var _listeners = [];

    function t(key, params) {
        var keys = key.split('.');
        var val = _messages;
        for (var i = 0; i < keys.length; i++) {
            if (val == null || val[keys[i]] === undefined) return key;
            val = val[keys[i]];
        }
        if (typeof val !== 'string') return key;
        if (params) {
            return val.replace(/\{\{(\w+)\}\}/g, function (_, k) {
                return params[k] !== undefined ? params[k] : '{{' + k + '}}';
            });
        }
        return val;
    }

    function getLang() {
        return _lang;
    }

    function setLang(lang) {
        if (lang === _lang) return;
        _lang = lang;
        localStorage.setItem(LANG_KEY, lang);
        load(lang).then(function () {
            applyDOM();
            _listeners.forEach(function (fn) { fn(lang); });
        });
    }

    function onChange(fn) {
        _listeners.push(fn);
    }

    function load(lang) {
        return fetch('/static/i18n/' + lang + '.json?v=' + Date.now())
            .then(function (r) { return r.ok ? r.json() : Promise.reject('load failed'); })
            .then(function (data) {
                _messages = data;
                _loaded = true;
            })
            .catch(function () {
                console.error('[I18n] Failed to load language:', lang);
            });
    }

    function applyDOM() {
        var els = document.querySelectorAll('[data-i18n]');
        for (var i = 0; i < els.length; i++) {
            var el = els[i];
            var key = el.getAttribute('data-i18n');
            if (!key) continue;
            var text = t(key);
            if (text !== key) el.textContent = text;
        }
        var placeholders = document.querySelectorAll('[data-i18n-placeholder]');
        for (var j = 0; j < placeholders.length; j++) {
            var pEl = placeholders[j];
            var pKey = pEl.getAttribute('data-i18n-placeholder');
            if (!pKey) continue;
            var pText = t(pKey);
            if (pText !== pKey) pEl.placeholder = pText;
        }
        var titles = document.querySelectorAll('[data-i18n-title]');
        for (var k = 0; k < titles.length; k++) {
            var tEl = titles[k];
            var tKey = tEl.getAttribute('data-i18n-title');
            if (!tKey) continue;
            var tText = t(tKey);
            if (tText !== tKey) tEl.title = tText;
        }
        document.documentElement.lang = _lang === 'zh' ? 'zh-CN' : 'en';
    }

    function init() {
        return load(_lang).then(function () {
            applyDOM();
        });
    }

    return {
        t: t,
        getLang: getLang,
        setLang: setLang,
        onChange: onChange,
        init: init,
        applyDOM: applyDOM
    };
})();

// Expose to App namespace
window.App = window.App || {};
window.App.I18n = I18n;