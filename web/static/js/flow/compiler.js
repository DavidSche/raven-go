var FlowCompiler = (function() {

    var ACTION_TYPES = ['alert', 'count', 'filter_out', 'tag'];

    function compileUnified(graph) {
        var cells = graph.getCells();
        var nodes = {};
        var edges = [];

        cells.forEach(function(cell) {
            if (cell.isNode && cell.isNode()) {
                nodes[cell.id] = cell;
            } else if (cell.isEdge && cell.isEdge()) {
                edges.push({
                    source: cell.getSourceCellId(),
                    target: cell.getTargetCellId(),
                    sourcePort: cell.getSourcePortId ? cell.getSourcePortId() : '',
                    targetPort: cell.getTargetPortId ? cell.getTargetPortId() : ''
                });
            }
        });

        var pipeline = compilePipelineStages(nodes, edges);
        var dsl_rules = compileDSLRules(nodes, edges);

        return {
            pipeline: pipeline,
            dsl_rules: dsl_rules
        };
    }

    function compilePipelineStages(nodes, edges) {
        var pipelineNodes = [];
        var nodeArr = Object.values(nodes);

        nodeArr.forEach(function(node) {
            var data = node.getData ? node.getData() : {};
            if (FlowNodes.isPipelineNode(data)) {
                pipelineNodes.push(node);
            }
        });

        if (pipelineNodes.length === 0) {
            return { stages: [] };
        }

        var sorted = topologicalSort(pipelineNodes, edges);

        var stages = [];
        sorted.forEach(function(node) {
            var data = node.getData ? node.getData() : {};
            var stage = {
                name: data.stageName,
                enabled: data.enabled !== false
            };

            if (data.params && Object.keys(data.params).length > 0) {
                var cleanParams = {};
                for (var k in data.params) {
                    if (data.params.hasOwnProperty(k) && data.params[k] !== '' && data.params[k] !== undefined) {
                        cleanParams[k] = data.params[k];
                    }
                }
                if (Object.keys(cleanParams).length > 0) {
                    stage.params = cleanParams;
                }
            }

            if (data.stageName === 'filter' && data.params) {
                if (data.params.classes) {
                    try {
                        stage.params = stage.params || {};
                        stage.params.classes = data.params.classes.split(',').map(function(s) { return parseInt(s.trim()); }).filter(function(n) { return !isNaN(n); });
                    } catch(e) {}
                }
                if (data.params.min_conf) {
                    stage.params = stage.params || {};
                    stage.params.min_conf = parseFloat(data.params.min_conf);
                }
            }

            if (data.stageName === 'overlay' && data.params) {
                stage.params = stage.params || {};
                if (data.params.draw_bbox !== undefined) stage.params.draw_bbox = data.params.draw_bbox === 'true';
                if (data.params.draw_label !== undefined) stage.params.draw_label = data.params.draw_label === 'true';
            }

            stages.push(stage);
        });

        return { stages: stages };
    }

    function topologicalSort(pipelineNodes, edges) {
        var nodeMap = {};
        pipelineNodes.forEach(function(n) { nodeMap[n.id] = n; });

        var inDegree = {};
        var adjList = {};
        pipelineNodes.forEach(function(n) {
            inDegree[n.id] = 0;
            adjList[n.id] = [];
        });

        edges.forEach(function(e) {
            if (nodeMap[e.source] && nodeMap[e.target]) {
                adjList[e.source].push(e.target);
                inDegree[e.target] = (inDegree[e.target] || 0) + 1;
            }
        });

        var queue = [];
        pipelineNodes.forEach(function(n) {
            if (inDegree[n.id] === 0) queue.push(n.id);
        });

        var sorted = [];
        while (queue.length > 0) {
            var nodeId = queue.shift();
            sorted.push(nodeMap[nodeId]);
            (adjList[nodeId] || []).forEach(function(nextId) {
                inDegree[nextId]--;
                if (inDegree[nextId] === 0) queue.push(nextId);
            });
        }

        if (sorted.length < pipelineNodes.length) {
            pipelineNodes.forEach(function(n) {
                if (sorted.indexOf(n) === -1) sorted.push(n);
            });
        }

        return sorted;
    }

    function compileDSLRules(nodes, edges) {
        var ruleEngineNodes = [];
        var nodeArr = Object.values(nodes);

        nodeArr.forEach(function(node) {
            var data = node.getData ? node.getData() : {};
            if (FlowNodes.isPipelineNode(data) && data.stageName === 'rule_engine') {
                if (data.rules && data.rules.length > 0) {
                    data.rules.forEach(function(rule) {
                        var dslRule = compileInlineRule(rule, node.id);
                        if (dslRule) ruleEngineNodes.push(dslRule);
                    });
                }

                var connectedRules = compileRuleEngineConnectedRules(node, nodes, edges);
                connectedRules.forEach(function(r) { ruleEngineNodes.push(r); });
            }
        });

        var flowRules = compileFlowRules(nodes, edges);

        return ruleEngineNodes.concat(flowRules);
    }

    function compileRuleEngineConnectedRules(ruleEngineNode, nodes, edges) {
        var reId = ruleEngineNode.id;
        var ruleOutEdges = edges.filter(function(e) {
            return e.source === reId && e.sourcePort === 'rule_out';
        });

        if (ruleOutEdges.length === 0) return [];

        var rules = [];
        ruleOutEdges.forEach(function(edge) {
            var sourceNode = nodes[edge.target];
            if (!sourceNode) return;
            var sourceData = sourceNode.getData ? sourceNode.getData() : {};
            if (sourceData.nodeType !== 'source') return;

            var chains = collectChains(sourceNode.id, edges, nodes);
            chains.forEach(function(chain) {
                var rule = compileChain(chain, nodes, sourceNode, null);
                if (rule) {
                    rule.id = 'dsl_re_flow_' + reId + '_' + sourceNode.id;
                    rules.push(rule);
                }
            });
        });

        return rules;
    }

    function compileInlineRule(rule, parentNodeId) {
        if (!rule.conditions || rule.conditions.length === 0) return null;
        if (!rule.actions || rule.actions.length === 0) return null;

        var conditions = [];
        rule.conditions.forEach(function(cond) {
            conditions.push({
                fact: cond.fact,
                operator: cond.operator || '==',
                value: cond.value
            });
        });

        var actions = [];
        rule.actions.forEach(function(act) {
            actions.push({
                action: act.action,
                params: act.params || {}
            });
        });

        return {
            id: 'dsl_re_' + parentNodeId + '_' + (rule.name || 'rule'),
            name: rule.name || I18n.t('pipeline.ruleEngineRule'),
            enabled: true,
            when: { all: conditions },
            then: actions
        };
    }

    function compileFlowRules(nodes, edges) {
        var sources = Object.values(nodes).filter(function(n) {
            var data = n.getData ? n.getData() : {};
            return data.nodeType === 'source';
        });

        if (sources.length === 0) return [];

        var rules = [];
        sources.forEach(function(source) {
            var chains = collectChains(source.id, edges, nodes);
            var orGroups = collectORGroups(edges, nodes);

            chains.forEach(function(chain) {
                var rule = compileChain(chain, nodes, source, orGroups);
                if (rule) rules.push(rule);
            });
        });

        return rules;
    }

    function collectChains(sourceId, edges, nodes) {
        var chains = [];
        var currentChain = [sourceId];

        function walk(nodeId) {
            var node = nodes[nodeId];
            if (!node) return;

            var outEdges = edges.filter(function(e) { return e.source === nodeId; });
            var nodeData = node.getData ? node.getData() : {};
            var isAction = ACTION_TYPES.indexOf(nodeData.nodeType) !== -1;

            if (outEdges.length === 0) {
                if (isAction) chains.push(currentChain.slice());
                return;
            }

            if (outEdges.length === 1) {
                var nextId = outEdges[0].target;
                if (currentChain.indexOf(nextId) === -1) {
                    currentChain.push(nextId);
                    walk(nextId);
                    currentChain.pop();
                }
            } else {
                outEdges.forEach(function(edge) {
                    var nextId = edge.target;
                    if (currentChain.indexOf(nextId) === -1) {
                        var branch = currentChain.slice();
                        branch.push(nextId);
                        walkBranch(branch, nextId, edges, nodes, chains);
                    }
                });
            }
        }

        walk(sourceId);
        return chains;
    }

    function walkBranch(chain, nodeId, edges, nodes, chains) {
        var node = nodes[nodeId];
        if (!node) return;

        var outEdges = edges.filter(function(e) { return e.source === nodeId; });
        var nodeData = node.getData ? node.getData() : {};
        var isAction = ACTION_TYPES.indexOf(nodeData.nodeType) !== -1;

        if (outEdges.length === 0) {
            if (isAction) chains.push(chain.slice());
            return;
        }

        outEdges.forEach(function(edge) {
            var nextId = edge.target;
            if (chain.indexOf(nextId) === -1) {
                chain.push(nextId);
                walkBranch(chain, nextId, edges, nodes, chains);
                chain.pop();
            }
        });
    }

    function collectORGroups(edges, nodes) {
        var orGates = Object.values(nodes).filter(function(n) {
            return n.getData && n.getData().nodeType === 'or_gate';
        });

        var groups = {};
        orGates.forEach(function(gate) {
            var gateId = gate.id;
            var inEdges = edges.filter(function(e) { return e.target === gateId; });
            var branches = [];

            inEdges.forEach(function(edge) {
                var branchNodes = [];
                traceBranchBack(edge.source, edges, nodes, branchNodes, {});
                branches.push(branchNodes);
            });

            groups[gateId] = branches;
        });

        return groups;
    }

    function traceBranchBack(nodeId, edges, nodes, branchNodes, visited) {
        if (visited[nodeId]) return;
        visited[nodeId] = true;

        var node = nodes[nodeId];
        if (!node) return;
        var data = node.getData ? node.getData() : {};

        if (data.nodeType === 'source' || data.nodeType === 'or_gate') return;

        branchNodes.unshift(nodeId);

        var inEdges = edges.filter(function(e) { return e.target === nodeId; });
        inEdges.forEach(function(edge) {
            traceBranchBack(edge.source, edges, nodes, branchNodes, visited);
        });
    }

    function compileChain(chain, nodes, sourceNode, orGroups) {
        var conditions = [];
        var aggregate = null;
        var having = null;
        var actions = [];
        var dwellTimeMode = '';
        var sourceData = sourceNode.getData ? sourceNode.getData() : {};
        var orGateIds = [];

        chain.forEach(function(nodeId, index) {
            if (index === 0) return;
            var node = nodes[nodeId];
            if (!node) return;
            var data = node.getData ? node.getData() : {};

            if (data.nodeType === 'or_gate') {
                orGateIds.push(nodeId);
                return;
            }

            var cond = compileCondition(data, nodeId);
            if (cond) {
                if (Array.isArray(cond)) {
                    cond.forEach(function(c) { conditions.push(c); });
                } else {
                    conditions.push(cond);
                }
            }

            if (data.nodeType === 'dwell_time') dwellTimeMode = data.mode || 'continuous';

            if (data.nodeType === 'window_count') {
                aggregate = { type: data.agg_type || 'count', window_sec: parseInt(data.window_sec) || 0 };
                if (data.group_by) aggregate.group_by = data.group_by;
                having = { operator: data.condition || '>', value: parseFloat(data.threshold) || 0 };
            }

            var act = compileAction(data);
            if (act) actions.push(act);
        });

        if (conditions.length === 0 && orGateIds.length === 0) return null;
        if (actions.length === 0) return null;

        var rule = {
            id: 'dsl_flow_' + sourceNode.id,
            name: sourceData.name || I18n.t('pipeline.flowRule'),
            enabled: true,
            when: { all: conditions },
            then: actions
        };
        if (dwellTimeMode) rule.dwell_time_mode = dwellTimeMode;
        if (aggregate) rule.aggregate = aggregate;
        if (having) rule.having = having;

        if (orGateIds.length > 0 && orGroups) {
            var anyConditions = [];
            orGateIds.forEach(function(gateId) {
                var branches = orGroups[gateId];
                if (!branches) return;

                branches.forEach(function(branchNodeIds) {
                    var branchConds = [];
                    // Include conditions already collected from the main chain
                    conditions.forEach(function(c) { branchConds.push(c); });
                    branchNodeIds.forEach(function(bNodeId) {
                        var bNode = nodes[bNodeId];
                        if (!bNode) return;
                        var bData = bNode.getData ? bNode.getData() : {};
                        var cond = compileCondition(bData, bNodeId);
                        if (cond) branchConds.push(cond);
                    });
                    if (branchConds.length > 0) anyConditions.push({ all: branchConds });
                });
            });

            if (anyConditions.length > 0) rule.when = { any: anyConditions };
        }

        return rule;
    }

    function compileCondition(data, nodeId) {
        switch (data.nodeType) {
            case 'enter_zone':
                return { fact: 'enter_region', operator: '==', value: data.zone_id };
            case 'exit_zone':
                return { fact: 'exit_region', operator: '==', value: data.zone_id };
            case 'cross_line':
                var conds = [{ fact: 'cross_line', operator: '==', value: data.line_id }];
                if (data.direction) {
                    conds.push({ fact: 'cross_line_dir', operator: '==', value: data.line_id + ':' + data.direction });
                }
                return conds.length === 1 ? conds[0] : conds;
            case 'class_filter':
                return { fact: 'class', operator: data.operator || '==', value: data.class_name };
            case 'confidence':
                return { fact: 'confidence', operator: data.operator || '>=', value: parseFloat(data.min_confidence) || 0.5 };
            case 'speed':
                return { fact: 'speed', operator: data.operator || '>', value: parseFloat(data.min_speed) || 0 };
            case 'size':
                var sizeFact = data.size_type === 'width' ? 'bbox_width' : data.size_type === 'height' ? 'bbox_height' : 'bbox_area';
                return { fact: sizeFact, operator: data.operator || '>', value: parseFloat(data.value) || 50 };
            case 'dwell_time':
                return { fact: 'dwell_time', operator: '>=', value: parseFloat(data.seconds) || 0 };
            default:
                return null;
        }
    }

    function compileAction(data) {
        switch (data.nodeType) {
            case 'alert':
                return { action: 'alert', params: { event_type: data.event_type || 'custom', cooldown: parseFloat(data.cooldown) || 5.0 } };
            case 'count':
                return { action: 'count', params: { key: data.key || 'count', window_sec: parseInt(data.window_sec) || 0 } };
            case 'filter_out':
                return { action: 'filter', params: {} };
            case 'tag':
                return { action: 'tag', params: { key: data.key, value: data.value } };
            default:
                return null;
        }
    }

    function compileFlowToDSL(graph) {
        var cells = graph.getCells();
        var nodes = {};
        var edges = [];

        cells.forEach(function(cell) {
            if (cell.isNode && cell.isNode()) nodes[cell.id] = cell;
            else if (cell.isEdge && cell.isEdge()) {
                edges.push({
                    source: cell.getSourceCellId(),
                    target: cell.getTargetCellId(),
                    sourcePort: cell.getSourcePortId ? cell.getSourcePortId() : '',
                    targetPort: cell.getTargetPortId ? cell.getTargetPortId() : ''
                });
            }
        });

        return compileFlowRules(nodes, edges);
    }

    function validateGraph(graph) {
        var cells = graph.getCells();
        var nodes = {};
        var edges = [];
        var errors = [];

        cells.forEach(function(cell) {
            if (cell.isNode && cell.isNode()) nodes[cell.id] = cell;
            else if (cell.isEdge && cell.isEdge()) {
                edges.push({ source: cell.getSourceCellId(), target: cell.getTargetCellId() });
            }
        });

        var nodeArr = Object.values(nodes);

        var hasPipeline = nodeArr.some(function(n) {
            var d = n.getData ? n.getData() : {};
            return FlowNodes.isPipelineNode(d);
        });

        if (hasPipeline) {
            var pipelineNodes = nodeArr.filter(function(n) {
                var d = n.getData ? n.getData() : {};
                return FlowNodes.isPipelineNode(d);
            });

            var hasDecoder = pipelineNodes.some(function(n) {
                var d = n.getData ? n.getData() : {};
                return d.stageName === 'decoder';
            });
            if (!hasDecoder) errors.push(I18n.t('pipeline.validateNoDecoder'));

            var hasBroadcast = pipelineNodes.some(function(n) {
                var d = n.getData ? n.getData() : {};
                return d.stageName === 'broadcast';
            });
            if (!hasBroadcast) errors.push(I18n.t('pipeline.validateNoBroadcast'));

            pipelineNodes.forEach(function(node) {
                var data = node.getData ? node.getData() : {};
                var connected = edges.some(function(e) { return e.source === node.id || e.target === node.id; });
                if (!connected) {
                    errors.push(I18n.t('pipeline.validateNoConnection', { name: data.stageName || node.id }));
                }
            });
        }

        var sources = nodeArr.filter(function(n) {
            var d = n.getData ? n.getData() : {};
            return d.nodeType === 'source';
        });

        if (sources.length > 0) {
            sources.forEach(function(source) {
                var hasAction = hasPathToAction(source.id, edges, nodes);
                if (!hasAction) {
                    var name = (source.getData && source.getData().name) || I18n.t('ruleNodes.source');
                    errors.push(I18n.t('pipeline.validateNoAction', { name: name }));
                }
            });
        }

        if (errors.length > 0) {
            throw new Error(I18n.t('pipeline.validateFailed') + ':\n' + errors.join('\n'));
        }
    }

    function hasPathToAction(nodeId, edges, nodes) {
        var visited = {};
        function walk(id) {
            if (visited[id]) return false;
            visited[id] = true;
            var outEdges = edges.filter(function(e) { return e.source === id; });
            for (var i = 0; i < outEdges.length; i++) {
                var targetId = outEdges[i].target;
                var targetNode = nodes[targetId];
                if (!targetNode) continue;
                var data = targetNode.getData ? targetNode.getData() : {};
                if (ACTION_TYPES.indexOf(data.nodeType) !== -1) return true;
                if (walk(targetId)) return true;
            }
            return false;
        }
        return walk(nodeId);
    }

    return {
        compileUnified: compileUnified,
        compileFlowToDSL: compileFlowToDSL,
        validateGraph: validateGraph
    };
})();

// Expose to App namespace
window.App = window.App || {};
window.App.FlowCompiler = FlowCompiler;