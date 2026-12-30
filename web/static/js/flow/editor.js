var FlowEditor = (function() {
    var _graph = null;
    var _keyboard = null;
    var _channelId = null;
    var _isInitialized = false;
    var _minimapVisible = true;

    function init() {
        if (_isInitialized) return;
        if (typeof X6 === 'undefined') {
            console.error('[FlowEditor] AntV X6 not loaded');
            return;
        }

        FlowNodes.registerNodeShapes();

        var container = document.getElementById('flow-canvas');
        if (!container) return;

        var w = container.offsetWidth || 800;
        var h = container.offsetHeight || 500;

        _graph = new X6.Graph({
            container: container,
            width: w,
            height: h,
            grid: { visible: true, type: 'dot', args: { color: '#333', thickness: 1 } },
            background: { color: '#0f172a' },
            panning: { enabled: true },
            mousewheel: { enabled: true, modifiers: ['ctrl', 'meta'] },
            connecting: {
                anchor: 'center',
                connectionPoint: 'anchor',
                allowBlank: false,
                allowLoop: false,
                allowMulti: true,
                snap: { radius: 30 },
                validateConnection: function(args) {
                    var sourceCell = args.sourceCell;
                    var targetCell = args.targetCell;
                    if (!sourceCell || !targetCell) return false;
                    if (sourceCell.id === targetCell.id) return false;

                    var sourceData = sourceCell.getData ? sourceCell.getData() : {};
                    var targetData = targetCell.getData ? targetCell.getData() : {};

                    if (FlowNodes.isPipelineNode(sourceData)) {
                        if (sourceData.stageName === 'broadcast') return false;
                    }

                    var isSourceAction = FlowNodes.ACTION_TYPES.indexOf(sourceData.nodeType) !== -1;
                    if (isSourceAction) return false;

                    var sourcePortId = args.sourcePortId || '';
                    var targetPortId = args.targetPortId || '';

                    if (targetData.nodeType === 'source') {
                        if (sourcePortId === 'rule_out' && targetPortId === 'rule_in') {
                            return true;
                        }
                        return false;
                    }

                    if (sourcePortId === 'rule_out' && targetPortId !== 'rule_in') return false;
                    if (targetPortId === 'rule_in' && sourcePortId !== 'rule_out') return false;

                    if (targetData.nodeType === 'or_gate') {
                        var existingEdges = _graph.getIncomingEdges(targetCell.id) || [];
                        if (existingEdges.length >= 2) return false;
                    }

                    return true;
                },
                createEdge: function() {
                    return _graph.createEdge({
                        shape: 'edge',
                        attrs: {
                            line: {
                                stroke: '#4b5563',
                                strokeWidth: 2,
                                targetMarker: { name: 'block', width: 8, height: 6 }
                            }
                        }
                    });
                }
            },
            highlighting: {
                magnetAvailable: {
                    name: 'stroke',
                    args: { attrs: { fill: '#fff', stroke: '#3b82f6', strokeWidth: 2 } }
                }
            }
        });

        if (X6.History) _graph.use(new X6.History({ enabled: true }));
        if (X6.Snapline) _graph.use(new X6.Snapline({ enabled: true }));
        if (X6.Selection) {
            _graph.use(new X6.Selection({
                enabled: true, multiple: true, rubberband: true,
                showNodeSelectionBox: true, modifiers: ['shift']
            }));
        }
        if (X6.Keyboard) {
            _keyboard = new X6.Keyboard({ enabled: true, global: true });
            _graph.use(_keyboard);
            _keyboard.bindKey(['delete', 'backspace'], function() {
                var cells = _graph.getSelectedCells();
                if (cells && cells.length > 0) {
                    _graph.removeCells(cells);
                }
                return false;
            });
        }

        _graph.on('node:click', function(args) {
            FlowPanel.render(args.node.id, _graph);
        });

        _graph.on('blank:click', function() {
            FlowPanel.render(null, _graph);
        });

        _graph.on('node:change:data', function(args) {
            FlowNodes.updateNodeSummary(args.node);
        });

        _graph.on('cell:removed', function() {
            saveGraph();
        });

        _graph.on('edge:connected', function() {
            saveGraph();
        });

        initStencil();
        initMinimapToggle();
        initResizeListener();
        initToolbar();

        _isInitialized = true;
    }

    function initStencil() {
        var container = document.getElementById('flow-stencil');
        if (!container) return;

        renderUnifiedStencil(container);

        var canvasWrap = document.querySelector('.flow-canvas-wrap');
        if (canvasWrap) {
            canvasWrap.addEventListener('dragover', function(e) {
                e.preventDefault();
                e.dataTransfer.dropEffect = 'copy';
            });
            canvasWrap.addEventListener('drop', function(e) {
                e.preventDefault();
                var type = e.dataTransfer.getData('nodeType');
                if (!type || !_graph) return;
                var canvasEl = document.getElementById('flow-canvas');
                if (!canvasEl) return;
                var rect = canvasEl.getBoundingClientRect();
                var x = e.clientX - rect.left;
                var y = e.clientY - rect.top;
                var p = _graph.clientToLocal({ x: x, y: y });
                addNode(type, p.x, p.y);
                saveGraph();
            });
        }
    }

    function renderUnifiedStencil(container) {
        var groups = FlowNodes.getStencilGroups();
        var html = '';

        for (var catKey in groups) {
            if (!groups.hasOwnProperty(catKey)) continue;
            var group = groups[catKey];
            var isPipeline = catKey === 'pipeline';

            html += '<div class="flow-stencil-group' + (isPipeline ? ' pipeline-group' : '') + '">';
            html += '<div class="flow-stencil-group-title"><span class="stencil-dot" style="background:' + group.color + '"></span>' + group.label + '</div>';
            group.nodes.forEach(function(node) {
                var rawDef = FlowNodes.NODE_DEFS[node.type];
                var resolvedDef = FlowNodes.resolveDef(node.type);
                var hasInput = rawDef && rawDef.inputs > 0;
                var hasOutput = rawDef && rawDef.outputs > 0;
                html += '<div class="flow-stencil-item" data-node-type="' + node.type + '" draggable="true">';
                html += '<div class="stencil-node-card" style="border-left:3px solid ' + group.color + '">';
                html += '<div class="stencil-node-header" style="background:' + group.color + '22">';
                html += '<span class="stencil-node-label">' + node.label + '</span>';
                html += '<span class="stencil-node-cat">' + group.label + '</span>';
                html += '</div>';
                if (isPipeline && resolvedDef && resolvedDef.desc) {
                    html += '<div class="stencil-node-desc">' + resolvedDef.desc + '</div>';
                }
                html += '<div class="stencil-node-ports">';
                html += '<span class="stencil-port-in">' + (hasInput ? '\u25CF' : '') + '</span>';
                html += '<span class="stencil-port-out">' + (hasOutput ? '\u25CF' : '') + '</span>';
                html += '</div>';
                html += '</div>';
                html += '</div>';
            });
            html += '</div>';
        }

        container.innerHTML = html;

        container.addEventListener('dragstart', function(e) {
            var item = e.target.closest('.flow-stencil-item');
            if (!item) return;
            e.dataTransfer.setData('nodeType', item.dataset.nodeType);
            e.dataTransfer.effectAllowed = 'copy';
        });
    }

    function initToolbar() {
        var deployBtn = document.getElementById('btn-flow-deploy');
        if (deployBtn) {
            deployBtn.addEventListener('click', function() { deploy(); });
        }

        var saveBtn = document.getElementById('btn-flow-save');
        if (saveBtn) {
            saveBtn.addEventListener('click', function() { saveGraph(); });
        }

        var clearBtn = document.getElementById('btn-flow-clear');
        if (clearBtn) {
            clearBtn.addEventListener('click', function() { clearCanvas(); });
        }

        var saveProfileBtn = document.getElementById('btn-save-profile');
        if (saveProfileBtn) {
            saveProfileBtn.addEventListener('click', function() { saveAsProfile(); });
        }

        var loadPipelineBtn = document.getElementById('btn-load-pipeline');
        if (loadPipelineBtn) {
            loadPipelineBtn.addEventListener('click', function() { loadPipelineDefaults(); });
        }
    }

    function loadPipelineDefaults() {
        if (!_graph) return;

        var order = FlowNodes.getPipelineStageOrder();
        var startX = 60;
        var startY = 120;
        var gapX = 200;
        var prevNode = null;

        _graph.clearCells();

        order.forEach(function(stageName, idx) {
            var def = FlowNodes.PIPELINE_DEFS[stageName];
            if (!def) return;

            var node = addNode(stageName, startX + idx * gapX, startY);
            if (prevNode && node) {
                _graph.addEdge({
                    source: { cell: prevNode.id, port: 'out' },
                    target: { cell: node.id, port: 'in' },
                    attrs: {
                        line: { stroke: '#4b5563', strokeWidth: 2, targetMarker: { name: 'block', width: 8, height: 6 } }
                    }
                });
            }
            prevNode = node;
        });

        _graph.centerContent();
        if (_channelId) saveGraph();
    }

    function initResizeListener() {
        var resizeTimer = null;
        window.addEventListener('resize', function() {
            clearTimeout(resizeTimer);
            resizeTimer = setTimeout(function() {
                if (!_graph) return;
                var canvasWrap = document.querySelector('.flow-canvas-wrap');
                if (canvasWrap) {
                    var w = canvasWrap.offsetWidth || 800;
                    var h = canvasWrap.offsetHeight || 500;
                    _graph.resize(w, h);
                }
            }, 150);
        });

        if (typeof ResizeObserver !== 'undefined') {
            var canvasWrap = document.querySelector('.flow-canvas-wrap');
            if (canvasWrap) {
                var ro = new ResizeObserver(function() {
                    if (!_graph) return;
                    var w = canvasWrap.offsetWidth || 800;
                    var h = canvasWrap.offsetHeight || 500;
                    if (w > 0 && h > 0) _graph.resize(w, h);
                });
                ro.observe(canvasWrap);
            }
        }
    }

    function initMinimapToggle() {
        var toggleBtn = document.getElementById('btn-minimap-toggle');
        if (!toggleBtn) return;
        toggleBtn.addEventListener('click', function() {
            _minimapVisible = !_minimapVisible;
            var minimap = document.getElementById('flow-minimap');
            if (minimap) {
                if (_minimapVisible) minimap.classList.remove('collapsed');
                else minimap.classList.add('collapsed');
            }
        });
    }

    function initMinimap() {
        if (!_graph) return;
        var minimapContainer = document.getElementById('flow-minimap');
        if (!minimapContainer) return;
        if (!X6.MiniMap) return;
        _graph.use(new X6.MiniMap({
            container: minimapContainer,
            width: 200, height: 140, padding: 10,
            graphOptions: { async: true, getCellView: function() { return null; } }
        }));
    }

    function open(channelId) {
        _channelId = channelId;

        var drawer = document.getElementById('flow-drawer');
        if (drawer) {
            drawer.classList.remove('hidden');
            drawer.classList.add('visible');
        }

        var videoArea = document.getElementById('video-area');
        if (videoArea) {
            videoArea.style.flex = '1';
            videoArea.style.minWidth = '300px';
        }

        setTimeout(function() {
            requestAnimationFrame(function() {
                init();
                if (_graph) {
                    var canvasWrap = document.querySelector('.flow-canvas-wrap');
                    if (canvasWrap) {
                        var w = canvasWrap.offsetWidth || 800;
                        var h = canvasWrap.offsetHeight || 500;
                        _graph.resize(w, h);
                    }
                    initMinimap();
                }
                loadROIForPanel(channelId);
                loadSavedGraph(channelId);
            });
        }, 350);
    }

    function close() {
        var drawer = document.getElementById('flow-drawer');
        if (drawer) {
            drawer.classList.remove('visible');
            drawer.classList.add('hidden');
        }

        var videoArea = document.getElementById('video-area');
        if (videoArea) {
            videoArea.style.flex = '1';
            videoArea.style.minWidth = '';
        }

        _channelId = null;
    }

    function isOpen() {
        var drawer = document.getElementById('flow-drawer');
        return drawer && drawer.classList.contains('visible');
    }

    function addNode(type, x, y, customData) {
        if (!_graph) return;

        var def = FlowNodes.NODE_DEFS[type];
        if (!def) return;

        var data = customData || JSON.parse(JSON.stringify(def.data));
        var h = type === 'or_gate' ? 70 : 60;

        var ports = [];
        if (type === 'or_gate') {
            ports.push({ id: 'in1', group: 'in' });
            ports.push({ id: 'in2', group: 'in' });
            ports.push({ id: 'out', group: 'out' });
        } else if (type === 'rule_engine') {
            if (def.inputs > 0) ports.push({ id: 'in', group: 'in' });
            if (def.outputs > 0) ports.push({ id: 'out', group: 'out' });
            ports.push({ id: 'rule_out', group: 'rule_out' });
        } else if (type === 'source') {
            if (def.outputs > 0) ports.push({ id: 'out', group: 'out' });
            ports.push({ id: 'rule_in', group: 'rule_in' });
        } else {
            if (def.inputs > 0) ports.push({ id: 'in', group: 'in' });
            if (def.outputs > 0) ports.push({ id: 'out', group: 'out' });
        }

        var isPipeline = !!FlowNodes.PIPELINE_DEFS[type];

        var node = _graph.addNode({
            x: x || 100,
            y: y || 100,
            width: 160,
            height: h,
            shape: 'rect',
            markup: FlowNodes.getNodeSVGMarkup(isPipeline),
            attrs: FlowNodes.getNodeSVGAttrs(type),
            data: data,
            ports: {
                groups: FlowNodes.getNodePortGroups(),
                items: ports
            }
        });

        FlowNodes.updateNodeSummary(node);
        return node;
    }

    function loadTemplate(templateIndex) {
        if (!_graph) return;
        var tpl = FlowTemplates.getTemplate(templateIndex);
        if (!tpl) return;

        _graph.clearCells();

        var nodeMap = {};
        tpl.nodes.forEach(function(n) {
            var node = addNode(n.type, n.x, n.y, n.data);
            if (node) nodeMap[n.id] = node;
        });

        tpl.edges.forEach(function(e) {
            var source = nodeMap[e.source];
            var target = nodeMap[e.target];
            if (source && target) {
                _graph.addEdge({
                    source: { cell: source.id, port: 'out' },
                    target: { cell: target.id, port: 'in' },
                    attrs: {
                        line: { stroke: '#4b5563', strokeWidth: 2, targetMarker: { name: 'block', width: 8, height: 6 } }
                    }
                });
            }
        });
    }

    function deploy() {
        if (!_graph || !_channelId) {
            alert(I18n.t('pipeline.openFlowFirst'));
            return;
        }

        var deployBtn = document.getElementById('btn-flow-deploy');
        if (deployBtn.disabled) return;
        deployBtn.disabled = true;
        deployBtn.textContent = I18n.t('pipeline.deploying');

        try {
            var result = FlowCompiler.compileUnified(_graph);

            var pipelinePromise = Promise.resolve();

            if (result.pipeline && result.pipeline.stages && result.pipeline.stages.length > 0) {
                pipelinePromise = FlowAPI.savePipelineConfig(_channelId, result.pipeline);
            }

            // M37: 不再调用 FlowAPI.deployRules，因为 flow graph（含所有 DSL 规则）
            // 已由 saveGraph() 在编辑过程中自动保存。deploy() 仅负责推送 pipeline
            // stage 配置到通道运行时。
            pipelinePromise.then(function() {
                var msg = I18n.t('pipeline.deploySuccess');
                if (result.pipeline && result.pipeline.stages) {
                    msg += '\n' + I18n.t('pipeline.pipelineStages', { count: result.pipeline.stages.length });
                }
                if (result.dsl_rules && result.dsl_rules.length > 0) {
                    msg += '\n' + I18n.t('pipeline.rulesCount', { count: result.dsl_rules.length });
                }
                alert(msg);
            }).catch(function(err) {
                alert(I18n.t('pipeline.deployFailed') + ': ' + err.message);
            }).finally(function() {
                deployBtn.disabled = false;
                deployBtn.textContent = I18n.t('pipeline.deployToChannel');
            });
        } catch (e) {
            alert(e.message);
            deployBtn.disabled = false;
            deployBtn.textContent = I18n.t('pipeline.deployToChannel');
        }
    }

    function saveGraph() {
        if (!_graph || !_channelId) return;
        var json = _graph.toJSON();
        FlowAPI.saveFlowGraph(_channelId, json).then(function() {
            console.log('[FlowEditor] Graph saved');
        }).catch(function(err) {
            console.error('[FlowEditor] Save failed:', err);
        });
    }

    function saveAsProfile() {
        if (!_graph) {
            alert(I18n.t('pipeline.canvasEmpty'));
            return;
        }

        try {
            var result = FlowCompiler.compileUnified(_graph);
            showProfileSaveDialog(result);
        } catch (e) {
            alert(I18n.t('pipeline.compileFailed') + ': ' + e.message);
        }
    }

    function showProfileSaveDialog(compiledResult) {
        var existing = document.getElementById('profile-save-dialog');
        if (existing) existing.remove();

        var pipeline = compiledResult.pipeline || { stages: [] };
        var dslRules = compiledResult.dsl_rules || [];
        var stageCount = pipeline.stages ? pipeline.stages.length : 0;
        var ruleCount = dslRules.length;

        var previewLines = [];
        previewLines.push(I18n.t('pipeline.pipelineStages', { count: stageCount }));
        if (pipeline.stages) {
            pipeline.stages.forEach(function(s) {
                previewLines.push('  - ' + s.name + (s.enabled ? '' : I18n.t('pipeline.stageDisabled')));
            });
        }
        previewLines.push('');
        previewLines.push(I18n.t('pipeline.dslRules') + ': ' + ruleCount + ' ' + I18n.t('scenario.rulesUnit'));
        dslRules.forEach(function(r) {
            previewLines.push('  - ' + (r.name || r.id || I18n.t('pipeline.unnamed')));
        });

        var dialog = document.createElement('div');
        dialog.id = 'profile-save-dialog';
        dialog.className = 'profile-save-dialog';
        dialog.innerHTML =
            '<div class="profile-save-content">' +
            '<h3>' + I18n.t('pipeline.saveProfileTitle') + '</h3>' +
            '<div class="form-group">' +
            '<label>' + I18n.t('pipeline.profileName') + '</label>' +
            '<input type="text" id="profile-name-input" placeholder="' + I18n.t('pipeline.profileNamePlaceholder') + '" value="custom_profile">' +
            '</div>' +
            '<div class="form-group">' +
            '<label>' + I18n.t('pipeline.profileDesc') + '</label>' +
            '<textarea id="profile-desc-input" placeholder="' + I18n.t('pipeline.profileDescPlaceholder') + '">' + I18n.t('pipeline.profileDescDefault', { stages: stageCount, rules: ruleCount }) + '</textarea>' +
            '</div>' +
            '<div class="form-group">' +
            '<label>' + I18n.t('pipeline.compilePreview') + '</label>' +
            '<div class="profile-save-preview">' + Utils.escHtml(previewLines.join('\n')) + '</div>' +
            '</div>' +
            '<div class="profile-save-actions">' +
            '<button class="btn-secondary" id="profile-cancel-btn">' + I18n.t('scenario.close') + '</button>' +
            '<button class="btn-primary" id="profile-confirm-btn">' + I18n.t('pipeline.saveProfileBtn') + '</button>' +
            '</div>' +
            '</div>';

        document.body.appendChild(dialog);

        var nameInput = document.getElementById('profile-name-input');
        if (nameInput) nameInput.focus();

        document.getElementById('profile-cancel-btn').addEventListener('click', function() {
            dialog.remove();
        });

        dialog.addEventListener('click', function(e) {
            if (e.target === dialog) dialog.remove();
        });

        document.getElementById('profile-confirm-btn').addEventListener('click', function() {
            var name = document.getElementById('profile-name-input').value.trim();
            var desc = document.getElementById('profile-desc-input').value.trim();

            if (!name) {
                alert(I18n.t('pipeline.profileNameRequired'));
                return;
            }

            var profileData = {
                name: name,
                description: desc,
                graph: _graph.toJSON(),
                pipeline: pipeline,
                dsl_rules: dslRules
            };

            FlowAPI.saveProfile(name, profileData).then(function() {
                dialog.remove();
                alert(I18n.t('pipeline.profileSaveSuccess', { name: name, stages: stageCount, rules: ruleCount }));
            }).catch(function(err) {
                alert(I18n.t('flowApi.saveFailed') + ': ' + err.message);
            });
        });
    }

    function migrateGraphJSON(graphJSON) {
        if (!graphJSON || !graphJSON.cells) return;
        graphJSON.cells.forEach(function(cell) {
            if (cell.shape === 'html' && cell.data && cell.data.nodeType) {
                var newShape = 'flow-' + cell.data.nodeType;
                if (FlowNodes.NODE_DEFS[cell.data.nodeType]) cell.shape = newShape;
                else cell.shape = 'rect';
                delete cell.html;
            }
            if (cell.shape && cell.shape.indexOf('flow-') === 0) {
                delete cell.markup;
                delete cell.attrs;
            }
            if (cell.data && cell.data.nodeType === 'pipeline_stage') {
                cell.data.nodeType = 'pipeline';
            }
        });
    }

    function loadSavedGraph(channelId) {
        if (!_graph) return;

        FlowAPI.loadFlowGraph(channelId).then(function(graphJSON) {
            if (graphJSON) {
                migrateGraphJSON(graphJSON);
                _graph.fromJSON(graphJSON);
                refreshAllNodeHTML();
                console.log('[FlowEditor] Graph loaded');
            } else {
                loadPipelineDefaults();
            }
        }).catch(function(err) {
            console.warn('[FlowEditor] Load graph failed:', err);
            loadPipelineDefaults();
        });
    }

    function refreshAllNodeHTML() {
        if (!_graph) return;
        var cells = _graph.getCells();
        cells.forEach(function(cell) {
            if (!cell.isNode || !cell.isNode()) return;
            var data = cell.getData ? cell.getData() : {};
            var type = data.nodeType;
            if (type === 'pipeline') type = data.stageName;

            if (type && FlowNodes.NODE_DEFS[type]) {
                try {
                    var isPipeline = FlowNodes.isPipelineNode(data);
                    cell.setMarkup(FlowNodes.getNodeSVGMarkup(isPipeline));
                    cell.attr(FlowNodes.getNodeSVGAttrs(type));
                } catch(e) {
                    console.warn('[FlowEditor] refresh node failed:', type, e);
                }
                FlowNodes.updateNodeSummary(cell);
            }
        });
    }

    function loadROIForPanel(channelId) {
        FlowAPI.loadROIList(channelId).then(function(result) {
            window._flowROIList = result.regions || [];
            window._flowLineList = result.lines || [];

            // M36: 使用 window.channels（app.js 挂载的 channelTiles Map）
            if (typeof window.channels !== 'undefined' && window.channels && window.channels.get) {
                var ch = window.channels.get(channelId);
                if (ch) {
                    ch.savedPolygons = (result.regions || []).concat(result.lines || []);
                }
            }

            FlowPanel.refreshROIFields();
        });
    }

    function clearCanvas() {
        if (_graph) {
            _graph.clearCells();
            FlowPanel.render(null, _graph);
        }
    }

    function undo() {
        if (_graph && _graph.canUndo && _graph.canUndo()) _graph.undo();
    }

    function redo() {
        if (_graph && _graph.canRedo && _graph.canRedo()) _graph.redo();
    }

    function getGraph() { return _graph; }
    function getChannelId() { return _channelId; }

    return {
        init: init,
        open: open,
        close: close,
        isOpen: isOpen,
        addNode: addNode,
        loadTemplate: loadTemplate,
        deploy: deploy,
        saveGraph: saveGraph,
        loadSavedGraph: loadSavedGraph,
        loadROIForPanel: loadROIForPanel,
        clearCanvas: clearCanvas,
        undo: undo,
        redo: redo,
        getGraph: getGraph,
        getChannelId: getChannelId
    };
})();
