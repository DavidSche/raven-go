// ============================================================
// Raven-Go Web App 命名空间
// 所有模块挂载到 window.App 下，避免全局变量污染
// ============================================================
window.App = window.App || {};

var Utils = (function () {
    'use strict';

    function escHtml(s) {
        if (s == null) return '';
        var d = document.createElement('div');
        d.textContent = String(s);
        return d.innerHTML;
    }

    function parseApiResponse(resp) {
        return (resp && resp.data) ? resp.data : resp;
    }

    // 安全 DOM 操作：清空元素内容
    function clearElement(el) {
        if (el) el.textContent = '';
    }

    // 安全 DOM 操作：创建带文本的元素
    function createElement(tag, className, text) {
        var el = document.createElement(tag);
        if (className) el.className = className;
        if (text != null) el.textContent = String(text);
        return el;
    }

    // 安全 DOM 操作：替换子元素
    function setContent(parent) {
        if (!parent) return;
        parent.textContent = '';
        for (var i = 1; i < arguments.length; i++) {
            if (arguments[i]) parent.appendChild(arguments[i]);
        }
    }

    // 安全 DOM 操作：创建带文本的 option
    function createOption(value, text) {
        var opt = document.createElement('option');
        opt.value = value != null ? String(value) : '';
        if (text != null) opt.textContent = String(text);
        return opt;
    }

    // 安全 DOM 操作：创建带文本的 div/span
    function createTextElement(tag, className, text) {
        return createElement(tag, className, text);
    }

    return {
        escHtml: escHtml,
        parseApiResponse: parseApiResponse,
        clearElement: clearElement,
        createElement: createElement,
        setContent: setContent,
        createOption: createOption,
        createTextElement: createTextElement
    };
})();

// Expose to App namespace
window.App.Utils = Utils;