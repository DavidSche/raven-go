(function(global) {
  'use strict';
  var App = global.App || {};

(function () {
    'use strict';

    var currentBuilder = null;
    var currentChannelId = null;
    var editMode = false;
    var editPolygonId = null;

    function getROIOptions() {
        var ch = window.channels && window.channels.get(currentChannelId);
        if (!ch) return [];
        var options = [];
        for (var i = 0; i < ch.savedPolygons.length; i++) {
            var p = ch.savedPolygons[i];
            if (!p.isLine && p.points && p.points.length >= 3) {
                options.push({ id: p.id, name: p.name || p.id });
            }
        }
        return options;
    }

    function getLineOptions() {
        var ch = window.channels && window.channels.get(currentChannelId);
        if (!ch) return [];
        var options = [];
        for (var i = 0; i < ch.savedPolygons.length; i++) {
            var p = ch.savedPolygons[i];
            if (p.isLine) {
                options.push({ id: p.id, name: p.name || p.id });
            }
        }
        return options;
    }

    function openDSLEditor(channelId) {
        currentChannelId = channelId;
        editMode = false;
        editPolygonId = null;
        currentBuilder = new DSLBuilder();
        renderEditor();
        document.getElementById('dsl-editor-modal').classList.remove('hidden');
    }

    function openDSLEditorForEdit(channelId, polygon) {
        currentChannelId = channelId;
        editMode = true;
        editPolygonId = polygon.id;
        currentBuilder = new DSLBuilder();

        if (polygon.rule === 'dsl' && polygon.config) {
            currentBuilder.loadFromJSON(polygon.config);
        }
        currentBuilder.name = currentBuilder.name || polygon.name;

        renderEditor();
        document.getElementById('dsl-editor-modal').classList.remove('hidden');
    }

    function renderEditor() {
        renderBasicInfo();
        renderConditions();
        renderAggregate();
        renderHaving();
        renderActions();
        renderPreview();
    }

    function renderBasicInfo() {
        var container = document.getElementById('dsl-basic-info');
        if (!container) return;
        container.innerHTML =
            '<div class="form-row">' +
                '<label>' + I18n.t('pipeline.ruleName') + '</label>' +
                '<input type="text" id="dsl-name" value="' + Utils.escHtml(currentBuilder.name) + '" placeholder="' + I18n.t('dsl.enterRuleName') + '">' +
            '</div>' +
            '<div class="form-row">' +
                '<label>' + I18n.t('ruleNodes.mode') + '</label>' +
                '<div class="radio-group">' +
                    '<label class="radio-label">' +
                        '<input type="radio" name="dwell-mode" value="continuous"' +
                        (currentBuilder.dwellTimeMode === 'continuous' ? ' checked' : '') + '>' +
                        I18n.t('ruleNodes.continuous') +
                    '</label>' +
                    '<label class="radio-label">' +
                        '<input type="radio" name="dwell-mode" value="cumulative"' +
                        (currentBuilder.dwellTimeMode === 'cumulative' ? ' checked' : '') + '>' +
                        I18n.t('ruleNodes.cumulative') +
                    '</label>' +
                '</div>' +
            '</div>';

        document.getElementById('dsl-name').addEventListener('input', function (e) {
            currentBuilder.name = e.target.value;
            renderPreview();
        });

        container.querySelectorAll('input[name="dwell-mode"]').forEach(function (radio) {
            radio.addEventListener('change', function (e) {
                currentBuilder.dwellTimeMode = e.target.value;
                renderPreview();
            });
        });
    }

    function renderConditions() {
        var container = document.getElementById('dsl-conditions');
        if (!container) return;

        var group = currentBuilder.conditions[0];
        var html =
            '<div class="condition-header">' +
                '<span>' + I18n.t('dsl.combineMode') + ':</span>' +
                '<label class="radio-label">' +
                    '<input type="radio" name="cond-logic" value="all"' +
                    (group.logic === 'all' ? ' checked' : '') + '>' +
                    I18n.t('dsl.allMatch') +
                '</label>' +
                '<label class="radio-label">' +
                    '<input type="radio" name="cond-logic" value="any"' +
                    (group.logic === 'any' ? ' checked' : '') + '>' +
                    I18n.t('dsl.anyMatch') +
                '</label>' +
            '</div>' +
            '<div class="condition-items" id="condition-items">';

        for (var i = 0; i < group.items.length; i++) {
            html += renderConditionItem(group.items[i], i);
        }

        html +=
            '</div>' +
            '<div class="condition-actions">' +
                '<button class="btn-sm" id="btn-add-condition">+ ' + I18n.t('dsl.addCondition') + '</button>' +
                '<button class="btn-sm" id="btn-add-group">+ ' + I18n.t('dsl.addSubGroup') + '</button>' +
            '</div>';

        container.innerHTML = html;

        container.querySelectorAll('input[name="cond-logic"]').forEach(function (radio) {
            radio.addEventListener('change', function (e) {
                currentBuilder.conditions[0].logic = e.target.value;
                renderPreview();
            });
        });

        document.getElementById('btn-add-condition').addEventListener('click', function () {
            currentBuilder.conditions[0].items.push({
                isGroup: false, fact: 'class', operator: '==', value: 'person'
            });
            renderConditions();
            renderPreview();
        });

        document.getElementById('btn-add-group').addEventListener('click', function () {
            currentBuilder.conditions[0].items.push({
                isGroup: true, logic: 'all', items: [{ isGroup: false, fact: 'class', operator: '==', value: 'person' }]
            });
            renderConditions();
            renderPreview();
        });

        bindConditionEvents();
    }

    function renderConditionItem(item, idx) {
        if (item.isGroup) {
            var subHtml = '';
            for (var i = 0; i < item.items.length; i++) {
                subHtml += renderConditionItem(item.items[i], idx + '_' + i);
            }
            return '<div class="condition-group" data-idx="' + idx + '">' +
                '<div class="condition-group-header">' +
                    '<select class="cond-group-logic" data-idx="' + idx + '">' +
                        '<option value="all"' + (item.logic === 'all' ? ' selected' : '') + '>ALL</option>' +
                        '<option value="any"' + (item.logic === 'any' ? ' selected' : '') + '>ANY</option>' +
                    '</select>' +
                    '<button class="btn-remove" data-remove-group="' + idx + '">' + I18n.t('dsl.deleteGroup') + '</button>' +
                '</div>' +
                '<div class="condition-group-items">' + subHtml + '</div>' +
                '<button class="btn-sm btn-add-sub" data-add-sub="' + idx + '">+ ' + I18n.t('dsl.subCondition') + '</button>' +
            '</div>';
        }

        var factDef = FACT_DEFS[item.fact] || {};
        var operators = OPERATORS_BY_TYPE[factDef.type] || ['==', '!='];

        var valueInput = buildValueInput(item, idx, factDef);

        return '<div class="condition-item" data-idx="' + idx + '">' +
            '<select class="cond-fact" data-idx="' + idx + '">' +
                buildFactOptions(item.fact) +
            '</select>' +
            '<select class="cond-operator" data-idx="' + idx + '">' +
                operators.map(function (op) {
                    return '<option value="' + op + '"' + (item.operator === op ? ' selected' : '') + '>' + op + '</option>';
                }).join('') +
            '</select>' +
            valueInput +
            '<button class="btn-remove" data-remove="' + idx + '">✕</button>' +
        '</div>';
    }

    function buildFactOptions(selectedFact) {
        var html = '';
        for (var key in FACT_DEFS) {
            if (!FACT_DEFS.hasOwnProperty(key)) continue;
            html += '<option value="' + key + '"' + (selectedFact === key ? ' selected' : '') + '>' + FACT_DEFS[key].label + '</option>';
        }
        return html;
    }

    function buildValueInput(item, idx, factDef) {
        if (factDef.type === 'string' && factDef.options) {
            return '<select class="cond-value" data-idx="' + idx + '">' +
                factDef.options.map(function (o) {
                    return '<option value="' + o + '"' + (item.value === o ? ' selected' : '') + '>' + o + '</option>';
                }).join('') +
            '</select>';
        }

        if (factDef.type === 'region') {
            var roiOpts = getROIOptions();
            if (roiOpts.length > 0) {
                return '<select class="cond-value" data-idx="' + idx + '">' +
                    '<option value="">-- ' + I18n.t('roi.selectRegion') + ' --</option>' +
                    roiOpts.map(function (o) {
                        return '<option value="' + o.id + '"' + (item.value === o.id ? ' selected' : '') + '>' + o.name + '</option>';
                    }).join('') +
                '</select>';
            }
            return '<input type="text" class="cond-value" data-idx="' + idx + '" value="' + Utils.escHtml(item.value || '') + '" placeholder="' + I18n.t('roi.drawRegionFirst') + '">';
        }

        if (factDef.type === 'line') {
            var lineOpts = getLineOptions();
            if (lineOpts.length > 0) {
                return '<select class="cond-value" data-idx="' + idx + '">' +
                    '<option value="">-- ' + I18n.t('roi.selectLine') + ' --</option>' +
                    lineOpts.map(function (o) {
                        return '<option value="' + o.id + '"' + (item.value === o.id ? ' selected' : '') + '>' + o.name + '</option>';
                    }).join('') +
                '</select>';
            }
            return '<input type="text" class="cond-value" data-idx="' + idx + '" value="' + Utils.escHtml(item.value || '') + '" placeholder="' + I18n.t('roi.drawLineFirst') + '">';
        }

        if (factDef.type === 'line_dir') {
            var ldLineOpts = getLineOptions();
            if (ldLineOpts.length > 0) {
                return '<select class="cond-value" data-idx="' + idx + '">' +
                    '<option value="">-- ' + I18n.t('dsl.selectLineDirection') + ' --</option>' +
                    ldLineOpts.map(function (o) {
                        return '<option value="' + o.id + ':forward"' + (item.value === o.id + ':forward' ? ' selected' : '') + '>' + o.name + ': ' + I18n.t('ruleNodes.forward') + '</option>' +
                               '<option value="' + o.id + ':backward"' + (item.value === o.id + ':backward' ? ' selected' : '') + '>' + o.name + ': ' + I18n.t('ruleNodes.backward') + '</option>';
                    }).join('') +
                '</select>';
            }
            return '<input type="text" class="cond-value" data-idx="' + idx + '" value="' + Utils.escHtml(item.value || '') + '" placeholder="lineID:forward/backward">';
        }

        if (factDef.type === 'region_count') {
            var rcOpts = getROIOptions();
            if (rcOpts.length > 0) {
                return '<select class="cond-value" data-idx="' + idx + '">' +
                    '<option value="">-- ' + I18n.t('roi.selectRegion') + ' --</option>' +
                    rcOpts.map(function (o) {
                        return '<option value="' + o.id + '"' + (item.value === o.id ? ' selected' : '') + '>' + o.name + '</option>';
                    }).join('') +
                '</select>';
            }
            return '<input type="text" class="cond-value" data-idx="' + idx + '" value="' + Utils.escHtml(item.value || '') + '" placeholder="' + I18n.t('roi.drawRegionFirst') + '">';
        }

        return '<input type="number" class="cond-value" data-idx="' + idx + '"' +
            ' value="' + (item.value || '') + '"' +
            ' step="' + (factDef.step || 1) + '"' +
            (factDef.min !== undefined ? ' min="' + factDef.min + '"' : '') +
            (factDef.max !== undefined ? ' max="' + factDef.max + '"' : '') + '>';
    }

    function renderAggregate() {
        var container = document.getElementById('dsl-aggregate');
        if (!container) return;

        var enabled = currentBuilder.aggregateEnabled;
        var agg = currentBuilder.aggregate;

        container.innerHTML =
            '<div class="section-toggle">' +
                '<label class="switch switch-sm">' +
                    '<input type="checkbox" id="agg-enabled"' + (enabled ? ' checked' : '') + '>' +
                    '<span class="slider"></span>' +
                '</label>' +
                '<span>' + I18n.t('dsl.aggregateConfig') + '</span>' +
            '</div>' +
            '<div class="aggregate-fields" style="' + (enabled ? '' : 'display:none') + '">' +
                '<div class="form-row">' +
                    '<label>' + I18n.t('dsl.aggregateType') + '</label>' +
                    '<select id="agg-type">' +
                        '<option value="count"' + (agg.type === 'count' ? ' selected' : '') + '>' + I18n.t('ruleAct.count') + '(count)</option>' +
                    '</select>' +
                '</div>' +
                '<div class="form-row">' +
                    '<label>' + I18n.t('ruleNodes.windowSec') + '</label>' +
                    '<input type="number" id="agg-window" value="' + agg.window_sec + '" min="0" step="1">' +
                    '<span class="hint">' + I18n.t('dsl.instantCountHint') + '</span>' +
                '</div>' +
                '<div class="form-row">' +
                    '<label>' + I18n.t('dsl.groupBy') + '</label>' +
                    '<input type="text" id="agg-groupby" value="' + Utils.escHtml(agg.group_by || '') + '" placeholder="' + I18n.t('dsl.optional') + '">' +
                '</div>' +
            '</div>';

        document.getElementById('agg-enabled').addEventListener('change', function (e) {
            currentBuilder.aggregateEnabled = e.target.checked;
            renderAggregate();
            renderPreview();
        });

        var fields = container.querySelector('.aggregate-fields');
        if (fields) {
            fields.addEventListener('change', function (e) {
                if (e.target.id === 'agg-type') currentBuilder.aggregate.type = e.target.value;
                if (e.target.id === 'agg-window') currentBuilder.aggregate.window_sec = parseInt(e.target.value) || 0;
                if (e.target.id === 'agg-groupby') currentBuilder.aggregate.group_by = e.target.value;
                renderPreview();
            });
        }
    }

    function renderHaving() {
        var container = document.getElementById('dsl-having');
        if (!container) return;

        var enabled = currentBuilder.havingEnabled;
        var having = currentBuilder.having;

        container.innerHTML =
            '<div class="section-toggle">' +
                '<label class="switch switch-sm">' +
                    '<input type="checkbox" id="having-enabled"' + (enabled ? ' checked' : '') + '>' +
                    '<span class="slider"></span>' +
                '</label>' +
                '<span>' + I18n.t('dsl.aggregateFilter') + '</span>' +
            '</div>' +
            '<div class="having-fields" style="' + (enabled ? '' : 'display:none') + '">' +
                '<select id="having-op">' +
                    ['>', '>=', '<', '<=', '=='].map(function (op) {
                        return '<option value="' + op + '"' + (having.operator === op ? ' selected' : '') + '>' + op + '</option>';
                    }).join('') +
                '</select>' +
                '<input type="number" id="having-value" value="' + having.value + '" step="1">' +
            '</div>';

        document.getElementById('having-enabled').addEventListener('change', function (e) {
            currentBuilder.havingEnabled = e.target.checked;
            renderHaving();
            renderPreview();
        });

        var fields = container.querySelector('.having-fields');
        if (fields) {
            fields.addEventListener('change', function (e) {
                if (e.target.id === 'having-op') currentBuilder.having.operator = e.target.value;
                if (e.target.id === 'having-value') currentBuilder.having.value = parseFloat(e.target.value) || 0;
                renderPreview();
            });
        }
    }

    function renderActions() {
        var container = document.getElementById('dsl-actions');
        if (!container) return;

        var html = '';
        for (var i = 0; i < currentBuilder.actions.length; i++) {
            var action = currentBuilder.actions[i];
            var actionDef = ACTION_DEFS[action.action] || {};
            html += '<div class="action-item" data-idx="' + i + '">' +
                '<div class="action-header">' +
                    '<select class="action-type" data-idx="' + i + '">' +
                        buildActionOptions(action.action) +
                    '</select>' +
                    '<button class="btn-remove" data-remove-action="' + i + '">✕</button>' +
                '</div>' +
                '<div class="action-params">';

            var paramDefs = actionDef.params || {};
            for (var paramKey in paramDefs) {
                if (!paramDefs.hasOwnProperty(paramKey)) continue;
                var paramDef = paramDefs[paramKey];
                var paramValue = action.params[paramKey];
                html += renderActionParam(i, paramKey, paramDef, paramValue);
            }

            html += '</div></div>';
        }

        html += '<button class="btn-sm" id="btn-add-action">+ ' + I18n.t('dsl.addAction') + '</button>';
        container.innerHTML = html;

        document.getElementById('btn-add-action').addEventListener('click', function () {
            var defaultAction = 'alert';
            var defaultParams = {};
            var actionDef = ACTION_DEFS[defaultAction] || {};
            for (var k in actionDef.params) {
                if (!actionDef.params.hasOwnProperty(k)) continue;
                defaultParams[k] = actionDef.params[k].default !== undefined ? actionDef.params[k].default : '';
            }
            currentBuilder.actions.push({ action: defaultAction, params: defaultParams });
            renderActions();
            renderPreview();
        });

        bindActionEvents();
    }

    function buildActionOptions(selectedAction) {
        var html = '';
        for (var key in ACTION_DEFS) {
            if (!ACTION_DEFS.hasOwnProperty(key)) continue;
            html += '<option value="' + key + '"' + (selectedAction === key ? ' selected' : '') + '>' + ACTION_DEFS[key].label + '</option>';
        }
        return html;
    }

    function renderActionParam(idx, paramKey, paramDef, paramValue) {
        if (paramDef.options && paramDef.options.length > 0) {
            return '<div class="form-row">' +
                '<label>' + paramDef.label + '</label>' +
                '<select class="action-param" data-idx="' + idx + '" data-param="' + paramKey + '">' +
                    paramDef.options.map(function (o) {
                        return '<option value="' + o + '"' + (paramValue === o ? ' selected' : '') + '>' + o + '</option>';
                    }).join('') +
                '</select>' +
            '</div>';
        }
        if (paramDef.type === 'number') {
            return '<div class="form-row">' +
                '<label>' + paramDef.label + '</label>' +
                '<input type="number" class="action-param" data-idx="' + idx + '" data-param="' + paramKey + '"' +
                    ' value="' + (paramValue !== undefined ? paramValue : (paramDef.default || '')) + '"' +
                    ' step="' + (paramDef.step || 1) + '"' +
                    ' min="' + (paramDef.min !== undefined ? paramDef.min : 0) + '"' +
                    (paramDef.max !== undefined ? ' max="' + paramDef.max + '"' : '') + '>' +
            '</div>';
        }
        if (paramDef.type === 'url') {
            return '<div class="form-row">' +
                '<label>' + paramDef.label + '</label>' +
                '<input type="url" class="action-param" data-idx="' + idx + '" data-param="' + paramKey + '"' +
                    ' value="' + (paramValue !== undefined ? paramValue : (paramDef.default || '')) + '"' +
                    ' placeholder="https://...">' +
            '</div>';
        }
        if (paramDef.type === 'secret') {
            return '<div class="form-row">' +
                '<label>' + paramDef.label + '</label>' +
                '<input type="password" class="action-param" data-idx="' + idx + '" data-param="' + paramKey + '"' +
                    ' value="' + (paramValue !== undefined ? paramValue : (paramDef.default || '')) + '"' +
                    ' placeholder="' + paramDef.label + '">' +
            '</div>';
        }
        return '<div class="form-row">' +
            '<label>' + paramDef.label + '</label>' +
            '<input type="text" class="action-param" data-idx="' + idx + '" data-param="' + paramKey + '"' +
                ' value="' + (paramValue !== undefined ? paramValue : (paramDef.default || '')) + '"' +
                ' placeholder="' + paramDef.label + '">' +
        '</div>';
    }

    function renderPreview() {
        var container = document.getElementById('dsl-preview');
        if (!container) return;
        container.textContent = JSON.stringify(currentBuilder.build(), null, 2);
    }

    function saveRule() {
        var errors = currentBuilder.validate();
        if (errors.length > 0) {
            alert(I18n.t('pipeline.validateFailed') + ':\n' + errors.join('\n'));
            return;
        }

        var dslDef = currentBuilder.build();

        if (editMode && editPolygonId) {
            updateExistingDSLRules(editPolygonId, dslDef);
        } else {
            createNewDSLRule(dslDef);
        }
    }

    function createNewDSLRule(dslDef) {
        var ch = window.channels && window.channels.get(currentChannelId);
        if (!ch) return;

        var polygon = {
            id: 'dsl_' + Date.now(),
            name: dslDef.name,
            rule: 'dsl',
            points: [],
            config: dslDef,
        };

        ch.savedPolygons.push(polygon);
        if (window.syncROIToBackend) window.syncROIToBackend(currentChannelId);
        if (window.syncLinesToBackend) window.syncLinesToBackend(currentChannelId);
        if (window.updateRuleList) window.updateRuleList(currentChannelId);
        closeEditor();
    }

    function updateExistingDSLRules(polygonId, dslDef) {
        var ch = window.channels && window.channels.get(currentChannelId);
        if (!ch) return;

        var poly = null;
        for (var i = 0; i < ch.savedPolygons.length; i++) {
            if (ch.savedPolygons[i].id === polygonId) {
                poly = ch.savedPolygons[i];
                break;
            }
        }
        if (poly) {
            poly.name = dslDef.name;
            poly.config = dslDef;
            if (window.syncROIToBackend) window.syncROIToBackend(currentChannelId);
            if (window.syncLinesToBackend) window.syncLinesToBackend(currentChannelId);
            if (window.updateRuleList) window.updateRuleList(currentChannelId);
        }
        closeEditor();
    }

    function closeEditor() {
        document.getElementById('dsl-editor-modal').classList.add('hidden');
        currentBuilder = null;
        currentChannelId = null;
    }

    function bindConditionEvents() {
        document.querySelectorAll('.cond-fact').forEach(function (sel) {
            sel.addEventListener('change', function (e) {
                var idx = parseInt(e.target.dataset.idx);
                var items = currentBuilder.conditions[0].items;
                if (items[idx]) {
                    items[idx].fact = e.target.value;
                    var newFactDef = FACT_DEFS[e.target.value] || {};
                    items[idx].operator = (OPERATORS_BY_TYPE[newFactDef.type] || ['=='])[0];
                    items[idx].value = '';
                }
                renderConditions();
                renderPreview();
            });
        });

        document.querySelectorAll('.cond-operator').forEach(function (sel) {
            sel.addEventListener('change', function (e) {
                var idx = parseInt(e.target.dataset.idx);
                var items = currentBuilder.conditions[0].items;
                if (items[idx]) items[idx].operator = e.target.value;
                renderPreview();
            });
        });

        document.querySelectorAll('.cond-value').forEach(function (input) {
            input.addEventListener('change', function (e) {
                var idx = parseInt(e.target.dataset.idx);
                var items = currentBuilder.conditions[0].items;
                if (!items[idx]) return;
                var factDef = FACT_DEFS[items[idx].fact] || {};
                if (factDef.type === 'number' || factDef.type === 'region_count') {
                    items[idx].value = parseFloat(e.target.value) || 0;
                } else {
                    items[idx].value = e.target.value;
                }
                renderPreview();
            });
        });

        document.querySelectorAll('[data-remove]').forEach(function (btn) {
            btn.addEventListener('click', function (e) {
                var idx = parseInt(e.target.dataset.remove);
                currentBuilder.conditions[0].items.splice(idx, 1);
                renderConditions();
                renderPreview();
            });
        });

        document.querySelectorAll('[data-remove-group]').forEach(function (btn) {
            btn.addEventListener('click', function (e) {
                var idx = parseInt(e.target.dataset.removeGroup);
                currentBuilder.conditions[0].items.splice(idx, 1);
                renderConditions();
                renderPreview();
            });
        });

        document.querySelectorAll('.cond-group-logic').forEach(function (sel) {
            sel.addEventListener('change', function (e) {
                var idx = parseInt(e.target.dataset.idx);
                var items = currentBuilder.conditions[0].items;
                if (items[idx] && items[idx].isGroup) {
                    items[idx].logic = e.target.value;
                }
                renderPreview();
            });
        });

        document.querySelectorAll('[data-add-sub]').forEach(function (btn) {
            btn.addEventListener('click', function (e) {
                var idx = parseInt(e.target.dataset.addSub);
                var items = currentBuilder.conditions[0].items;
                if (items[idx] && items[idx].isGroup) {
                    items[idx].items.push({ isGroup: false, fact: 'class', operator: '==', value: 'person' });
                }
                renderConditions();
                renderPreview();
            });
        });
    }

    function bindActionEvents() {
        document.querySelectorAll('.action-type').forEach(function (sel) {
            sel.addEventListener('change', function (e) {
                var idx = parseInt(e.target.dataset.idx);
                var actionType = e.target.value;
                var actionDef = ACTION_DEFS[actionType] || {};
                var defaultParams = {};
                for (var k in actionDef.params) {
                    if (!actionDef.params.hasOwnProperty(k)) continue;
                    defaultParams[k] = actionDef.params[k].default !== undefined ? actionDef.params[k].default : '';
                }
                currentBuilder.actions[idx] = { action: actionType, params: defaultParams };
                renderActions();
                renderPreview();
            });
        });

        document.querySelectorAll('.action-param').forEach(function (input) {
            input.addEventListener('change', function (e) {
                var idx = parseInt(e.target.dataset.idx);
                var param = e.target.dataset.param;
                var actionDef = ACTION_DEFS[currentBuilder.actions[idx] ? currentBuilder.actions[idx].action : ''] || {};
                var paramDef = (actionDef.params || {})[param] || {};
                var value = e.target.value;
                if (paramDef.type === 'number') {
                    value = parseFloat(value) || 0;
                }
                if (currentBuilder.actions[idx]) {
                    currentBuilder.actions[idx].params[param] = value;
                }
                renderPreview();
            });
        });

        document.querySelectorAll('[data-remove-action]').forEach(function (btn) {
            btn.addEventListener('click', function (e) {
                var idx = parseInt(e.target.dataset.removeAction);
                currentBuilder.actions.splice(idx, 1);
                renderActions();
                renderPreview();
            });
        });
    }

    window.RuleEditor = {
        openDSLEditor: openDSLEditor,
        openDSLEditorForEdit: openDSLEditorForEdit,
        saveRule: saveRule,
        closeEditor: closeEditor,
    };
})();


  // Expose to global and App namespace
  global.RuleEditor = RuleEditor;
  global.App.RuleEditor = RuleEditor;
})(window);
