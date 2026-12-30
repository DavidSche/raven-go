var FlowPanel = (function() {
    var _currentNodeId = null;

    function getROIList() {
        var channelId = FlowEditor.getChannelId();
        if (!channelId) return { regions: [], lines: [] };

        if (window._flowROIList && window._flowROIList.length > 0) {
            return { regions: window._flowROIList, lines: window._flowLineList || [] };
        }

        // M36: 使用 window.channels（app.js 挂载的 channelTiles Map），不再裸引用 channels
        if (typeof window.channels !== 'undefined' && window.channels && window.channels.get) {
            var ch = window.channels.get(channelId);
            if (ch && ch.savedPolygons) {
                var regions = ch.savedPolygons.filter(function(p) { return !p.isLine; });
                var lines = ch.savedPolygons.filter(function(p) { return p.isLine; });
                return { regions: regions, lines: lines };
            }
        }

        return { regions: [], lines: [] };
    }

    function render(nodeId, graph) {
        var panel = document.getElementById('flow-panel');
        if (!panel) return;

        if (!nodeId) {
            Utils.setContent(panel, Utils.createElement("div", "panel-empty", I18n.t("pipeline.clickToEdit")));
            _currentNodeId = null;
            return;
        }

        _currentNodeId = nodeId;
        var cell = graph.getCellById(nodeId);
        if (!cell) return;

        var data = cell.getData ? cell.getData() : {};

        if (FlowNodes.isPipelineNode(data)) {
            renderPipelineInspector(cell, data, panel);
            return;
        }

        var nodeType = data.nodeType;
        var def = FlowNodes.resolveDef(nodeType);
        if (!def) {
            Utils.setContent(panel, Utils.createElement("div", "panel-empty", I18n.t("pipeline.unknownNode")));
            return;
        }

        var cat = FlowNodes.NODE_CATEGORIES[def.category];

        var html = '<div class="panel-node-props">';
        html += '<div class="panel-node-title" style="border-left:3px solid ' + cat.color + '; padding-left:8px;">' + def.label + '</div>';

        var hasROIField = false;

        def.fields.forEach(function(field) {
            var value = data[field.key] !== undefined ? data[field.key] : '';
            var isRequired = field.required;
            var isEmpty = !value && value !== 0;
            var requiredClass = (isRequired && isEmpty) ? ' field-required' : '';

            html += '<div class="panel-field' + requiredClass + '">';
            html += '<label>' + field.label + '</label>';

            switch (field.type) {
                case 'text':
                    html += '<input type="text" data-key="' + field.key + '" value="' + Utils.escHtml(String(value)) + '" placeholder="' + (field.placeholder || '') + '">';
                    break;
                case 'number':
                    html += '<input type="number" data-key="' + field.key + '" value="' + value + '"' +
                        (field.min !== undefined ? ' min="' + field.min + '"' : '') +
                        (field.max !== undefined ? ' max="' + field.max + '"' : '') +
                        (field.step !== undefined ? ' step="' + field.step + '"' : '') + '>';
                    break;
                case 'select':
                    html += '<select data-key="' + field.key + '">';
                    (field.options || []).forEach(function(opt) {
                        var selected = String(value) === String(opt.value) ? ' selected' : '';
                        html += '<option value="' + opt.value + '"' + selected + '>' + opt.label + '</option>';
                    });
                    html += '</select>';
                    break;
                case 'select-roi':
                    hasROIField = true;
                    html += renderROISelect(field.key, value);
                    if (isRequired && isEmpty) html += '<div class="field-required-msg">' + field.requiredMsg + '</div>';
                    html += ' <button class="btn-preview-roi" data-key="' + field.key + '" title="' + I18n.t('pipeline.preview') + '">\u{1F441}</button>';
                    html += ' <button class="btn-draw-roi" data-draw-type="zone" data-key="' + field.key + '" title="' + I18n.t('roi.drawZone') + '">\u270F ' + I18n.t('pipeline.draw') + '</button>';
                    break;
                case 'select-line':
                    hasROIField = true;
                    html += renderLineSelect(field.key, value);
                    if (isRequired && isEmpty) html += '<div class="field-required-msg">' + field.requiredMsg + '</div>';
                    html += ' <button class="btn-preview-line" data-key="' + field.key + '" title="' + I18n.t('pipeline.preview') + '">\u{1F441}</button>';
                    html += ' <button class="btn-draw-roi" data-draw-type="line" data-key="' + field.key + '" title="' + I18n.t('roi.drawLine') + '">\u270F ' + I18n.t('pipeline.draw') + '</button>';
                    break;
                case 'select-class':
                    html += renderClassSelect(field.key, value);
                    if (isRequired && isEmpty) html += '<div class="field-required-msg">' + field.requiredMsg + '</div>';
                    break;
                case 'radio':
                    html += '<div class="radio-group">';
                    (field.options || []).forEach(function(opt) {
                        var checked = String(value) === String(opt.value) ? ' checked' : '';
                        html += '<label class="radio-item"><input type="radio" name="' + field.key + '" data-key="' + field.key + '" value="' + opt.value + '"' + checked + '>' + opt.label + '</label>';
                    });
                    html += '</div>';
                    break;
            }

            html += '</div>';
        });

        html += '</div>';
        panel.innerHTML = html;

        bindPanelEvents(nodeId, graph);

        if (hasROIField) {
            var roiData = getROIList();
            if (roiData.regions.length === 0 && roiData.lines.length === 0) {
                FlowEditor.loadROIForPanel(FlowEditor.getChannelId());
            }
        }
    }

    function renderPipelineInspector(cell, data, panel) {
        var def = FlowNodes.resolvePipelineDef(data.stageName);
        if (!def) {
            Utils.setContent(panel, Utils.createElement("div", "panel-empty", I18n.t("pipeline.unknownStage")));
            return;
        }

        var html = '<div class="panel-node-props">';
        html += '<div class="panel-node-title" style="border-left:3px solid #06b6d4; padding-left:8px;">' + def.icon + ' ' + def.label + '</div>';
        html += '<div class="panel-field"><label>' + I18n.t('pipeline.description') + '</label><span style="color:var(--text-dim);font-size:12px">' + def.desc + '</span></div>';
        html += '<div class="panel-field"><label>' + I18n.t('pipeline.required') + '</label><span style="color:var(--text-dim);font-size:12px">' + (def.required ? I18n.t('pipeline.yes') : I18n.t('pipeline.no')) + '</span></div>';

        html += '<div class="panel-field"><label>' + I18n.t('pipeline.enabled') + '</label>';
        html += '<label class="toggle-switch"><input type="checkbox" data-pipeline-toggle="enabled"' + (data.enabled ? ' checked' : '') + '><span class="toggle-slider"></span></label>';
        html += '</div>';

        if (def.fields && def.fields.length > 0) {
            html += '<div class="panel-node-title" style="border-left:3px solid #06b6d4; padding-left:8px; margin-top:8px;">' + I18n.t('pipeline.paramConfig') + '</div>';
            def.fields.forEach(function(field) {
                var value = data.params ? (data.params[field.key] !== undefined ? data.params[field.key] : '') : '';
                html += '<div class="panel-field">';
                html += '<label>' + field.label + '</label>';
                if (field.type === 'select') {
                    html += '<select data-stage-param="' + field.key + '">';
                    (field.options || []).forEach(function(opt) {
                        var selected = String(value) === String(opt.value) ? ' selected' : '';
                        html += '<option value="' + opt.value + '"' + selected + '>' + opt.label + '</option>';
                    });
                    html += '</select>';
                } else if (field.type === 'number') {
                    html += '<input type="number" data-stage-param="' + field.key + '" value="' + value + '"' +
                        (field.min !== undefined ? ' min="' + field.min + '"' : '') +
                        (field.max !== undefined ? ' max="' + field.max + '"' : '') +
                        (field.step !== undefined ? ' step="' + field.step + '"' : '') + '>';
                } else {
                    html += '<input type="text" data-stage-param="' + field.key + '" value="' + Utils.escHtml(String(value)) + '" placeholder="' + (field.placeholder || '') + '">';
                }
                html += '</div>';
            });
        }

        if (data.stageName === 'rule_engine') {
            html += renderRuleEngineEditor(cell, data);
        }

        html += '</div>';
        panel.innerHTML = html;

        bindPipelineEvents(cell, data, panel);
    }

    function renderRuleEngineEditor(cell, data) {
        var rules = data.rules || [];
        var html = '';

        html += '<div class="panel-node-title" style="border-left:3px solid #10b981; padding-left:8px; margin-top:12px;">' + I18n.t('pipeline.businessRules') + ' (' + rules.length + ')</div>';

        var connectedChains = getConnectedRuleChains(cell);
        if (connectedChains.length > 0) {
            html += '<div style="margin:6px 0;padding:6px 8px;background:#064e3b;border:1px solid #10b981;border-radius:4px;font-size:11px;color:#6ee7b7">';
            html += '🔗 ' + I18n.t('pipeline.connectedChains', { count: connectedChains.length });
            connectedChains.forEach(function(chain) {
                html += '<div style="margin-top:2px;padding-left:8px;color:#a7f3d0">• ' + Utils.escHtml(chain.name) + ' (' + chain.conditionCount + I18n.t('pipeline.conditions') + '→' + chain.actionCount + I18n.t('pipeline.actions') + ')</div>';
            });
            html += '</div>';
        } else {
            html += '<div style="margin:6px 0;padding:6px 8px;background:var(--bg);border:1px dashed var(--border);border-radius:4px;font-size:11px;color:var(--text-dim)">';
            html += I18n.t('pipeline.connectHint');
            html += '</div>';
        }

        var canvasRuleCount = countCanvasRules();
        if (canvasRuleCount > 0) {
            html += '<div style="margin:6px 0;padding:6px 8px;background:var(--bg);border:1px solid var(--border);border-radius:4px;font-size:11px;color:var(--text-dim)">';
            html += I18n.t('pipeline.unconnectedRules', { count: canvasRuleCount });
            html += '</div>';
            html += '<button class="btn-secondary btn-import-canvas-rules" style="width:100%;margin-bottom:8px">📥 ' + I18n.t('pipeline.importFromCanvas') + '</button>';
        }

        rules.forEach(function(rule, idx) {
            var condCount = rule.conditions ? rule.conditions.length : 0;
            var actCount = rule.actions ? rule.actions.length : 0;
            html += '<div class="rule-engine-rule-item">';
            html += '<div class="rule-engine-rule-header">';
            html += '<span class="rule-engine-rule-name">' + Utils.escHtml(rule.name || I18n.t('pipeline.ruleLabel', { idx: idx + 1 })) + '</span>';
            html += '<button class="btn-icon btn-rule-delete" data-rule-idx="' + idx + '" title="' + I18n.t('pipeline.delete') + '">\u2715</button>';
            html += '</div>';
            html += '<div class="rule-engine-rule-meta">';
            html += '<span>' + condCount + ' ' + I18n.t('pipeline.conditions') + '</span> \u2192 <span>' + actCount + ' ' + I18n.t('pipeline.actions') + '</span>';
            html += '</div>';

            if (rule.conditions && rule.conditions.length > 0) {
                html += '<div class="rule-engine-rule-conds">';
                rule.conditions.forEach(function(cond) {
                    html += '<span class="rule-engine-cond-tag">' + Utils.escHtml(cond.label || cond.fact || '?') + '</span>';
                });
                html += '</div>';
            }
            if (rule.actions && rule.actions.length > 0) {
                html += '<div class="rule-engine-rule-acts">';
                rule.actions.forEach(function(act) {
                    html += '<span class="rule-engine-act-tag">' + Utils.escHtml(act.action || '?') + '</span>';
                });
                html += '</div>';
            }

            html += '<button class="btn-secondary btn-rule-edit" data-rule-idx="' + idx + '" style="width:100%;margin-top:4px">' + I18n.t('pipeline.editRule') + '</button>';
            html += '</div>';
        });

        html += '<button class="btn-secondary btn-rule-add" style="width:100%;margin-top:8px">+ ' + I18n.t('pipeline.addRule') + '</button>';
        html += '<button class="btn-secondary btn-open-dsl-editor" style="width:100%;margin-top:6px;background:var(--primary);color:#fff;border-color:var(--primary)">📝 ' + I18n.t('pipeline.openDslEditor') + '</button>';

        return html;
    }

    function countCanvasRules() {
        var graph = FlowEditor.getGraph();
        if (!graph) return 0;

        var cells = graph.getCells();
        var sourceCount = 0;
        cells.forEach(function(cell) {
            if (cell.isNode && cell.isNode()) {
                var data = cell.getData ? cell.getData() : {};
                if (data.nodeType === 'source') sourceCount++;
            }
        });
        return sourceCount;
    }

    function getConnectedRuleChains(cell) {
        var graph = FlowEditor.getGraph();
        if (!graph) return [];

        var edges = graph.getEdges();
        var reId = cell.id;
        var chains = [];

        edges.forEach(function(edge) {
            var sourceCellId = edge.getSourceCellId ? edge.getSourceCellId() : null;
            var sourcePortId = edge.getSourcePortId ? edge.getSourcePortId() : '';
            var targetCellId = edge.getTargetCellId ? edge.getTargetCellId() : null;

            if (sourceCellId === reId && sourcePortId === 'rule_out' && targetCellId) {
                var targetNode = graph.getCellById(targetCellId);
                if (!targetNode) return;
                var targetData = targetNode.getData ? targetNode.getData() : {};
                if (targetData.nodeType !== 'source') return;

                var chainInfo = analyzeRuleChain(targetCellId, graph);
                chains.push(chainInfo);
            }
        });

        return chains;
    }

    function analyzeRuleChain(sourceId, graph) {
        var name = I18n.t('pipeline.unnamed');
        var conditionCount = 0;
        var actionCount = 0;

        var sourceNode = graph.getCellById(sourceId);
        if (sourceNode) {
            var sourceData = sourceNode.getData ? sourceNode.getData() : {};
            name = sourceData.name || I18n.t('pipeline.unnamed');
        }

        var visited = {};
        var queue = [sourceId];
        visited[sourceId] = true;

        while (queue.length > 0) {
            var nodeId = queue.shift();
            var node = graph.getCellById(nodeId);
            if (!node) continue;
            var data = node.getData ? node.getData() : {};

            if (data.nodeType !== 'source') {
                if (FlowNodes.ACTION_TYPES.indexOf(data.nodeType) !== -1) {
                    actionCount++;
                } else {
                    conditionCount++;
                }
            }

            var outEdges = graph.getOutgoingEdges(nodeId) || [];
            outEdges.forEach(function(edge) {
                var nextId = edge.getTargetCellId ? edge.getTargetCellId() : null;
                if (nextId && !visited[nextId]) {
                    visited[nextId] = true;
                    queue.push(nextId);
                }
            });
        }

        return { name: name, conditionCount: conditionCount, actionCount: actionCount };
    }

    function importCanvasRulesToEngine(cell, data) {
        var graph = FlowEditor.getGraph();
        if (!graph) return;

        var result = FlowCompiler.compileUnified(graph);
        var flowRules = result.dsl_rules || [];

        if (flowRules.length === 0) {
            alert(I18n.t('pipeline.noRulesToImport'));
            return;
        }

        if (!data.rules) data.rules = [];

        var imported = 0;
        flowRules.forEach(function(dslRule) {
            var conditions = [];
            if (dslRule.when && dslRule.when.all) {
                dslRule.when.all.forEach(function(c) {
                    conditions.push({
                        fact: c.fact,
                        operator: c.operator || '==',
                        value: c.value,
                        label: c.fact
                    });
                });
            }

            var actions = [];
            if (dslRule.then) {
                dslRule.then.forEach(function(a) {
                    actions.push({
                        action: a.action,
                        params: a.params || {}
                    });
                });
            }

            if (conditions.length > 0 && actions.length > 0) {
                data.rules.push({
                    name: dslRule.name || I18n.t('pipeline.importedRule', { idx: data.rules.length + 1 }),
                    conditions: conditions,
                    actions: actions
                });
                imported++;
            }
        });

        if (imported > 0) {
            cell.setData(data);
            FlowNodes.updateNodeSummary(cell);
            FlowEditor.saveGraph();
            var panel = document.getElementById('flow-panel');
            renderPipelineInspector(cell, data, panel);
            alert(I18n.t('pipeline.importRulesSuccess', { count: imported }));
        } else {
            alert(I18n.t('pipeline.noCompleteRules'));
        }
    }

    function renderRuleEditForm(cell, data, ruleIdx) {
        var panel = document.getElementById('flow-panel');
        if (!panel) return;

        var rules = data.rules || [];
        var rule = ruleIdx >= 0 && ruleIdx < rules.length ? rules[ruleIdx] : { name: '', conditions: [], actions: [] };

        var html = '<div class="panel-node-props">';
        html += '<div class="panel-node-title" style="border-left:3px solid #10b981; padding-left:8px;">' + (ruleIdx >= 0 ? I18n.t('pipeline.editRule') : I18n.t('pipeline.newRule')) + '</div>';

        html += '<div class="panel-field"><label>' + I18n.t('pipeline.ruleName') + '</label>';
        html += '<input type="text" data-rule-key="name" value="' + Utils.escHtml(rule.name || '') + '" placeholder="' + I18n.t('pipeline.ruleNamePlaceholder') + '"></div>';

        html += '<div class="panel-node-title" style="border-left:3px solid #3b82f6; padding-left:8px; margin-top:8px;">' + I18n.t('pipeline.conditionsTitle') + '</div>';

        if (rule.conditions && rule.conditions.length > 0) {
            rule.conditions.forEach(function(cond, ci) {
                html += '<div class="rule-cond-item">';
                html += '<div class="rule-cond-item-row">';
                html += '<span class="rule-cond-label">' + Utils.escHtml(cond.label || cond.fact) + '</span>';
                html += '<span class="rule-cond-op">' + Utils.escHtml(cond.operator || '==') + '</span>';
                if (cond.fact === 'enter_region' || cond.fact === 'exit_region') {
                    html += renderROISelect('cond-val-' + ci, cond.value);
                    html += ' <button class="btn-draw-roi" data-draw-type="zone" data-cond-idx="' + ci + '" title="' + I18n.t('roi.drawZone') + '">\u270F</button>';
                } else if (cond.fact === 'cross_line') {
                    html += renderLineSelect('cond-val-' + ci, cond.value);
                    html += ' <button class="btn-draw-roi" data-draw-type="line" data-cond-idx="' + ci + '" title="' + I18n.t('roi.drawLine') + '">\u270F</button>';
                } else {
                    html += '<span class="rule-cond-val">' + Utils.escHtml(String(cond.value || '')) + '</span>';
                }
                html += '<button class="btn-icon btn-cond-delete" data-cond-idx="' + ci + '" title="' + I18n.t('pipeline.delete') + '">\u2715</button>';
                html += '</div>';
                html += '</div>';
            });
        }

        html += '<div class="rule-cond-add-row">';
        html += '<select id="rule-cond-type">';
        html += '<option value="enter_region">' + I18n.t('ruleCond.enterRegion') + '</option>';
        html += '<option value="exit_region">' + I18n.t('ruleCond.exitRegion') + '</option>';
        html += '<option value="cross_line">' + I18n.t('ruleCond.crossLine') + '</option>';
        html += '<option value="class">' + I18n.t('ruleCond.classType') + '</option>';
        html += '<option value="confidence">' + I18n.t('ruleCond.confidence') + '</option>';
        html += '<option value="speed">' + I18n.t('ruleCond.speed') + '</option>';
        html += '<option value="dwell_time">' + I18n.t('ruleCond.dwellTime') + '</option>';
        html += '<option value="bbox_area">' + I18n.t('ruleCond.bboxArea') + '</option>';
        html += '</select>';
        html += '<button class="btn-secondary btn-cond-add" style="margin-left:4px">+</button>';
        html += '</div>';

        html += '<div class="panel-node-title" style="border-left:3px solid #ef4444; padding-left:8px; margin-top:8px;">' + I18n.t('pipeline.actionsTitle') + '</div>';

        if (rule.actions && rule.actions.length > 0) {
            rule.actions.forEach(function(act, ai) {
                html += '<div class="rule-act-item">';
                html += '<span class="rule-act-label">' + Utils.escHtml(act.action) + '</span>';
                if (act.params) {
                    var paramStr = Object.keys(act.params).map(function(k) { return k + '=' + act.params[k]; }).join(', ');
                    html += '<span class="rule-act-params">' + Utils.escHtml(paramStr) + '</span>';
                }
                html += '<button class="btn-icon btn-act-delete" data-act-idx="' + ai + '" title="' + I18n.t('pipeline.delete') + '">\u2715</button>';
                html += '</div>';
            });
        }

        html += '<div class="rule-act-add-row">';
        html += '<select id="rule-act-type">';
        html += '<option value="alert">' + I18n.t('ruleAct.alert') + '</option>';
        html += '<option value="count">' + I18n.t('ruleAct.count') + '</option>';
        html += '<option value="filter">' + I18n.t('ruleAct.filter') + '</option>';
        html += '<option value="tag">' + I18n.t('ruleAct.tag') + '</option>';
        html += '</select>';
        html += '<button class="btn-secondary btn-act-add" style="margin-left:4px">+</button>';
        html += '</div>';

        html += '<div style="margin-top:12px;display:flex;gap:8px">';
        html += '<button class="btn-secondary btn-rule-save" data-rule-idx="' + ruleIdx + '" style="flex:1">' + I18n.t('pipeline.saveRule') + '</button>';
        html += '<button class="btn-secondary btn-rule-cancel" style="flex:1">' + I18n.t('scenario.close') + '</button>';
        html += '</div>';

        html += '</div>';
        panel.innerHTML = html;

        bindRuleEditEvents(cell, data, ruleIdx, rule);
    }

    function bindRuleEditEvents(cell, data, ruleIdx, rule) {
        var panel = document.getElementById('flow-panel');
        if (!panel) return;

        panel.querySelector('.btn-rule-save').addEventListener('click', function() {
            var nameInput = panel.querySelector('[data-rule-key="name"]');
            if (nameInput) rule.name = nameInput.value;

            if (!rule.name) rule.name = I18n.t('pipeline.ruleLabel', { idx: (data.rules || []).length + 1 });

            if (!data.rules) data.rules = [];
            if (ruleIdx >= 0 && ruleIdx < data.rules.length) {
                data.rules[ruleIdx] = rule;
            } else {
                data.rules.push(rule);
            }

            cell.setData(data);
            FlowNodes.updateNodeSummary(cell);
            FlowEditor.saveGraph();
            renderPipelineInspector(cell, data, panel);
        });

        panel.querySelector('.btn-rule-cancel').addEventListener('click', function() {
            renderPipelineInspector(cell, data, panel);
        });

        panel.querySelector('.btn-cond-add').addEventListener('click', function() {
            var sel = panel.querySelector('#rule-cond-type');
            if (!sel) return;
            var fact = sel.value;
            var cond = buildConditionFromFact(fact);
            if (!rule.conditions) rule.conditions = [];
            rule.conditions.push(cond);
            renderRuleEditForm(cell, data, ruleIdx >= 0 ? ruleIdx : -1);
        });

        panel.querySelector('.btn-act-add').addEventListener('click', function() {
            var sel = panel.querySelector('#rule-act-type');
            if (!sel) return;
            var actionType = sel.value;
            var act = buildActionFromType(actionType);
            if (!rule.actions) rule.actions = [];
            rule.actions.push(act);
            renderRuleEditForm(cell, data, ruleIdx >= 0 ? ruleIdx : -1);
        });

        panel.querySelectorAll('.btn-cond-delete').forEach(function(btn) {
            btn.addEventListener('click', function() {
                var ci = parseInt(this.dataset.condIdx);
                rule.conditions.splice(ci, 1);
                renderRuleEditForm(cell, data, ruleIdx >= 0 ? ruleIdx : -1);
            });
        });

        panel.querySelectorAll('.btn-act-delete').forEach(function(btn) {
            btn.addEventListener('click', function() {
                var ai = parseInt(this.dataset.actIdx);
                rule.actions.splice(ai, 1);
                renderRuleEditForm(cell, data, ruleIdx >= 0 ? ruleIdx : -1);
            });
        });

        panel.querySelectorAll('[data-key^="cond-val-"]').forEach(function(sel) {
            sel.addEventListener('change', function() {
                var ci = parseInt(this.dataset.key.replace('cond-val-', ''));
                if (rule.conditions[ci]) {
                    rule.conditions[ci].value = this.value;
                }
            });
        });

        panel.querySelectorAll('.btn-draw-roi').forEach(function(btn) {
            btn.addEventListener('click', function() {
                var drawType = this.dataset.drawType;
                var condIdx = this.dataset.condIdx;
                var channelId = FlowEditor.getChannelId();
                if (!channelId) {
                    alert(I18n.t('pipeline.selectChannelFirst'));
                    return;
                }
                if (typeof ROIDrawer === 'undefined') {
                    alert(I18n.t('roi.drawerNotLoaded'));
                    return;
                }
                ROIDrawer.open(channelId, {
                    isLineMode: drawType === 'line',
                    onComplete: function(roi) {
                        if (condIdx !== undefined && condIdx !== null) {
                            var ci = parseInt(condIdx);
                            if (rule.conditions[ci]) {
                                rule.conditions[ci].value = roi.id;
                            }
                        }
                        renderRuleEditForm(cell, data, ruleIdx >= 0 ? ruleIdx : -1);
                    }
                });
            });
        });
    }

    function buildConditionFromFact(fact) {
        var roiData = getROIList();
        var condMap = {
            enter_region: { fact: 'enter_region', operator: '==', value: (roiData.regions[0] && roiData.regions[0].id) || '', label: I18n.t('ruleCond.enterRegion') },
            exit_region: { fact: 'exit_region', operator: '==', value: (roiData.regions[0] && roiData.regions[0].id) || '', label: I18n.t('ruleCond.exitRegion') },
            cross_line: { fact: 'cross_line', operator: '==', value: (roiData.lines[0] && roiData.lines[0].id) || '', label: I18n.t('ruleCond.crossLine') },
            class: { fact: 'class', operator: '==', value: 'person', label: I18n.t('ruleCond.classType') },
            confidence: { fact: 'confidence', operator: '>=', value: 0.5, label: I18n.t('ruleCond.confidence') },
            speed: { fact: 'speed', operator: '>', value: 0, label: I18n.t('ruleCond.speed') },
            dwell_time: { fact: 'dwell_time', operator: '>=', value: 5, label: I18n.t('ruleCond.dwellTime') },
            bbox_area: { fact: 'bbox_area', operator: '>', value: 50, label: I18n.t('ruleCond.bboxArea') }
        };
        return condMap[fact] || { fact: fact, operator: '==', value: '', label: fact };
    }

    function buildActionFromType(actionType) {
        var actMap = {
            alert: { action: 'alert', params: { event_type: 'intrusion', cooldown: 5 } },
            count: { action: 'count', params: { key: 'count', window_sec: 0 } },
            filter: { action: 'filter', params: {} },
            tag: { action: 'tag', params: { key: 'risk', value: 'high' } }
        };
        return actMap[actionType] || { action: actionType, params: {} };
    }

    function bindPipelineEvents(cell, data, panel) {
        panel.querySelectorAll('input[data-stage-param], select[data-stage-param]').forEach(function(el) {
            el.addEventListener('change', function() {
                var paramKey = this.dataset.stageParam;
                var paramValue = this.value;
                if (!data.params) data.params = {};
                data.params[paramKey] = paramValue;
                cell.setData(data);
                FlowNodes.updateNodeSummary(cell);
                FlowEditor.saveGraph();
            });
        });

        var toggleEl = panel.querySelector('[data-pipeline-toggle]');
        if (toggleEl) {
            toggleEl.addEventListener('change', function() {
                data.enabled = this.checked;
                cell.setData(data);
                FlowNodes.updateNodeSummary(cell);
                FlowEditor.saveGraph();

                var color = data.enabled ? '#06b6d4' : '#4b5563';
                try {
                    cell.attr('body/stroke', color);
                    cell.attr('headerBg/fill', color);
                } catch(e) {}
            });
        }

        panel.querySelectorAll('.btn-rule-add').forEach(function(btn) {
            btn.addEventListener('click', function() {
                renderRuleEditForm(cell, data, -1);
            });
        });

        panel.querySelectorAll('.btn-rule-edit').forEach(function(btn) {
            btn.addEventListener('click', function() {
                var idx = parseInt(this.dataset.ruleIdx);
                renderRuleEditForm(cell, data, idx);
            });
        });

        panel.querySelectorAll('.btn-rule-delete').forEach(function(btn) {
            btn.addEventListener('click', function() {
                var idx = parseInt(this.dataset.ruleIdx);
                if (data.rules && data.rules.length > idx) {
                    data.rules.splice(idx, 1);
                    cell.setData(data);
                    FlowNodes.updateNodeSummary(cell);
                    FlowEditor.saveGraph();
                    renderPipelineInspector(cell, data, panel);
                }
            });
        });

        var importBtn = panel.querySelector('.btn-import-canvas-rules');
        if (importBtn) {
            importBtn.addEventListener('click', function() {
                importCanvasRulesToEngine(cell, data);
            });
        }

        var dslBtn = panel.querySelector('.btn-open-dsl-editor');
        if (dslBtn) {
            dslBtn.addEventListener('click', function() {
                var channelId = FlowEditor.getChannelId();
                if (channelId && window.RuleEditor) {
                    window.RuleEditor.openDSLEditor(channelId);
                } else {
                    alert(I18n.t('pipeline.selectChannelFirst'));
                }
            });
        }
    }

    function renderROISelect(key, currentValue) {
        var data = getROIList();
        var rois = data.regions;
        var html = '<select data-key="' + key + '">';
        html += '<option value="">-- ' + I18n.t('roi.selectRegion') + ' (' + rois.length + ') --</option>';
        rois.forEach(function(roi) {
            var selected = currentValue === roi.id ? ' selected' : '';
            var name = roi.name || roi.id;
            html += '<option value="' + roi.id + '"' + selected + '>' + name + '</option>';
        });
        html += '</select>';
        return html;
    }

    function renderLineSelect(key, currentValue) {
        var data = getROIList();
        var lines = data.lines;
        var html = '<select data-key="' + key + '">';
        html += '<option value="">-- ' + I18n.t('roi.selectLine') + ' (' + lines.length + ') --</option>';
        lines.forEach(function(line) {
            var selected = currentValue === line.id ? ' selected' : '';
            var name = line.name || line.id;
            html += '<option value="' + line.id + '"' + selected + '>' + name + '</option>';
        });
        html += '</select>';
        return html;
    }

    function renderClassSelect(key, currentValue) {
        var classes = window._flowClassList || ['person', 'car', 'truck', 'bus', 'bicycle', 'motorcycle'];
        var html = '<select data-key="' + key + '">';
        html += '<option value="">-- ' + I18n.t('roi.selectClass') + ' --</option>';
        classes.forEach(function(cls) {
            var selected = currentValue === cls ? ' selected' : '';
            html += '<option value="' + cls + '"' + selected + '>' + cls + '</option>';
        });
        html += '</select>';
        return html;
    }

    function refreshROIFields() {
        if (!_currentNodeId) return;
        var graph = FlowEditor.getGraph();
        if (!graph) return;
        render(_currentNodeId, graph);
    }

    function bindPanelEvents(nodeId, graph) {
        var panel = document.getElementById('flow-panel');
        if (!panel) return;

        var cell = graph.getCellById(nodeId);
        if (!cell) return;

        panel.querySelectorAll('input, select').forEach(function(el) {
            var eventType = el.type === 'radio' ? 'change' : 'input';
            el.addEventListener(eventType, function() {
                var key = this.dataset.key || this.name;
                var value = this.value;
                var data = cell.getData ? cell.getData() : {};

                if (this.type === 'number') value = parseFloat(value) || 0;

                data[key] = value;
                cell.setData(data);
                FlowNodes.updateNodeSummary(cell);
                updateRequiredState(panel, key, value);
            });
        });

        panel.querySelectorAll('input[type="radio"]').forEach(function(el) {
            el.addEventListener('change', function() {
                var key = this.dataset.key;
                var value = this.value;
                var data = cell.getData ? cell.getData() : {};
                data[key] = value;
                cell.setData(data);
                FlowNodes.updateNodeSummary(cell);
            });
        });

        panel.querySelectorAll('.btn-preview-roi').forEach(function(btn) {
            btn.addEventListener('click', function() {
                var key = this.dataset.key;
                var data = cell.getData ? cell.getData() : {};
                if (data[key] && window.highlightROI) window.highlightROI(data[key]);
            });
        });

        panel.querySelectorAll('.btn-preview-line').forEach(function(btn) {
            btn.addEventListener('click', function() {
                var key = this.dataset.key;
                var data = cell.getData ? cell.getData() : {};
                if (data[key] && window.highlightLine) window.highlightLine(data[key]);
            });
        });

        panel.querySelectorAll('.btn-draw-roi').forEach(function(btn) {
            btn.addEventListener('click', function() {
                var drawType = this.dataset.drawType;
                var fieldKey = this.dataset.key;
                var channelId = FlowEditor.getChannelId();
                if (!channelId) {
                    alert(I18n.t('pipeline.selectChannelFirst'));
                    return;
                }
                if (typeof ROIDrawer === 'undefined') {
                    alert(I18n.t('roi.drawerNotLoaded'));
                    return;
                }
                ROIDrawer.open(channelId, {
                    isLineMode: drawType === 'line',
                    onComplete: function(roi) {
                        var data = cell.getData ? cell.getData() : {};
                        data[fieldKey] = roi.id;
                        cell.setData(data);
                        FlowNodes.updateNodeSummary(cell);
                        FlowEditor.saveGraph();
                        refreshROIFields();
                    }
                });
            });
        });
    }

    function updateRequiredState(panel, key, value) {
        var fieldEl = panel.querySelector('[data-key="' + key + '"]');
        if (!fieldEl) return;
        var container = fieldEl.closest('.panel-field');
        if (!container) return;

        var isEmpty = !value && value !== 0;
        if (isEmpty) container.classList.add('field-required');
        else container.classList.remove('field-required');
    }

    return {
        render: render,
        refreshROIFields: refreshROIFields
    };
})();

// Expose to App namespace
window.App = window.App || {};
window.App.FlowPanel = FlowPanel;