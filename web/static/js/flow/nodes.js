(function(global) {
  'use strict';
  var App = global.App || {};

var FlowNodes = (function() {

    var PIPELINE_CATEGORIES = {
        pipeline: { labelKey: 'pipeline.pipelineComponents', color: '#06b6d4', bgColor: '#0c4a6e' }
    };

    var PIPELINE_DEFS = {
        decoder: {
            labelKey: 'pipelineStages.decoder',
            category: 'pipeline',
            icon: '\u{1F3AC}',
            descKey: 'pipelineStages.decoderDesc',
            inputs: 0,
            outputs: 1,
            data: { nodeType: 'pipeline', stageName: 'decoder', enabled: true, params: {} },
            fields: [],
            required: true
        },
        inferencer: {
            labelKey: 'pipelineStages.inferencer',
            category: 'pipeline',
            icon: '\u{1F9E0}',
            descKey: 'pipelineStages.inferencerDesc',
            inputs: 1,
            outputs: 1,
            data: { nodeType: 'pipeline', stageName: 'inferencer', enabled: true, params: {} },
            fields: [
                { key: 'model_key', labelKey: 'pipelineStages.model', type: 'text', placeholderKey: 'pipelineStages.modelPlaceholder' }
            ],
            required: true
        },
        tracker: {
            labelKey: 'pipelineStages.tracker',
            category: 'pipeline',
            icon: '\u{1F3AF}',
            descKey: 'pipelineStages.trackerDesc',
            inputs: 1,
            outputs: 1,
            data: { nodeType: 'pipeline', stageName: 'tracker', enabled: true, params: {} },
            fields: [],
            required: false
        },
        filter: {
            labelKey: 'pipelineStages.filter',
            category: 'pipeline',
            icon: '\u{1F50D}',
            descKey: 'pipelineStages.filterDesc',
            inputs: 1,
            outputs: 1,
            data: { nodeType: 'pipeline', stageName: 'filter', enabled: true, params: {} },
            fields: [
                { key: 'min_conf', labelKey: 'pipelineStages.minConfidence', type: 'number', min: 0, max: 1, step: 0.05 },
                { key: 'classes', labelKey: 'pipelineStages.classIds', type: 'text', placeholderKey: 'pipelineStages.classIdsPlaceholder' }
            ],
            required: false
        },
        rule_engine: {
            labelKey: 'pipelineStages.rule_engine',
            category: 'pipeline',
            icon: '\u{1F4D0}',
            descKey: 'pipelineStages.ruleEngineDesc',
            inputs: 1,
            outputs: 1,
            data: { nodeType: 'pipeline', stageName: 'rule_engine', enabled: true, params: {}, rules: [] },
            fields: [],
            required: false
        },
        overlay: {
            labelKey: 'pipelineStages.overlay',
            category: 'pipeline',
            icon: '\u{1F5BC}',
            descKey: 'pipelineStages.overlayDesc',
            inputs: 1,
            outputs: 1,
            data: { nodeType: 'pipeline', stageName: 'overlay', enabled: true, params: {} },
            fields: [
                { key: 'draw_bbox', labelKey: 'pipelineStages.drawBbox', type: 'select', options: [
                    { value: 'true', labelKey: 'pipeline.yes' },
                    { value: 'false', labelKey: 'pipeline.no' }
                ]},
                { key: 'draw_label', labelKey: 'pipelineStages.drawLabel', type: 'select', options: [
                    { value: 'true', labelKey: 'pipeline.yes' },
                    { value: 'false', labelKey: 'pipeline.no' }
                ]}
            ],
            required: true
        },
        broadcast: {
            labelKey: 'pipelineStages.broadcast',
            category: 'pipeline',
            icon: '\u{1F4E1}',
            descKey: 'pipelineStages.broadcastDesc',
            inputs: 1,
            outputs: 0,
            data: { nodeType: 'pipeline', stageName: 'broadcast', enabled: true, params: {} },
            fields: [],
            required: true
        }
    };

    var RULE_CATEGORIES = {
        trigger:  { labelKey: 'ruleNodes.trigger', color: '#10b981', bgColor: '#064e3b' },
        filter:   { labelKey: 'ruleNodes.filter', color: '#3b82f6', bgColor: '#1e3a5f' },
        time:     { labelKey: 'ruleNodes.time', color: '#f59e0b', bgColor: '#78350f' },
        logic:    { labelKey: 'ruleNodes.logic', color: '#8b5cf6', bgColor: '#3b0764' },
        action:   { labelKey: 'ruleNodes.action', color: '#ef4444', bgColor: '#7f1d1d' }
    };

    var RULE_DEFS = {
        source: {
            labelKey: 'ruleNodes.source',
            category: 'trigger',
            inputs: 0,
            outputs: 1,
            data: { nodeType: 'source', name: '' },
            fields: [
                { key: 'name', labelKey: 'pipeline.ruleName', type: 'text', placeholderKey: 'ruleNodes.sourcePlaceholder' }
            ],
            acceptFromRuleEngine: true
        },
        enter_zone: {
            labelKey: 'ruleNodes.enterZone',
            category: 'trigger',
            inputs: 1,
            outputs: 1,
            data: { nodeType: 'enter_zone', zone_id: '' },
            fields: [
                { key: 'zone_id', labelKey: 'ruleNodes.zone', type: 'select-roi', required: true, requiredMsgKey: 'roi.selectRegion' }
            ]
        },
        exit_zone: {
            labelKey: 'ruleNodes.exitZone',
            category: 'trigger',
            inputs: 1,
            outputs: 1,
            data: { nodeType: 'exit_zone', zone_id: '' },
            fields: [
                { key: 'zone_id', labelKey: 'ruleNodes.zone', type: 'select-roi', required: true, requiredMsgKey: 'roi.selectRegion' }
            ]
        },
        cross_line: {
            labelKey: 'ruleNodes.crossLine',
            category: 'trigger',
            inputs: 1,
            outputs: 1,
            data: { nodeType: 'cross_line', line_id: '', direction: 'forward' },
            fields: [
                { key: 'line_id', labelKey: 'ruleNodes.line', type: 'select-line', required: true, requiredMsgKey: 'roi.selectLine' },
                { key: 'direction', labelKey: 'ruleNodes.direction', type: 'radio', options: [
                    { value: 'forward', labelKey: 'ruleNodes.forward' },
                    { value: 'backward', labelKey: 'ruleNodes.backward' }
                ]}
            ]
        },
        class_filter: {
            labelKey: 'ruleNodes.classType',
            category: 'filter',
            inputs: 1,
            outputs: 1,
            data: { nodeType: 'class_filter', class_name: '', operator: '==' },
            fields: [
                { key: 'class_name', labelKey: 'ruleNodes.classType', type: 'select-class', required: true, requiredMsgKey: 'roi.selectClass' },
                { key: 'operator', labelKey: 'ruleNodes.matchMode', type: 'select', options: [
                    { value: '==', labelKey: 'ruleNodes.equals' },
                    { value: '!=', labelKey: 'ruleNodes.notEquals' }
                ]}
            ]
        },
        dwell_time: {
            labelKey: 'ruleNodes.dwellTime',
            category: 'time',
            inputs: 1,
            outputs: 1,
            data: { nodeType: 'dwell_time', seconds: 5, mode: 'continuous' },
            fields: [
                { key: 'seconds', labelKey: 'ruleNodes.durationSec', type: 'number', min: 1, required: true, requiredMsgKey: 'ruleNodes.enterDuration' },
                { key: 'mode', labelKey: 'ruleNodes.mode', type: 'radio', options: [
                    { value: 'continuous', labelKey: 'ruleNodes.continuous' },
                    { value: 'cumulative', labelKey: 'ruleNodes.cumulative' }
                ]}
            ]
        },
        window_count: {
            labelKey: 'ruleNodes.windowCount',
            category: 'time',
            inputs: 1,
            outputs: 1,
            data: { nodeType: 'window_count', agg_type: 'count', window_sec: 10, condition: '>', threshold: 5 },
            fields: [
                { key: 'agg_type', labelKey: 'ruleNodes.aggType', type: 'select', options: [
                    { value: 'count', labelKey: 'ruleAct.count' }
                ]},
                { key: 'window_sec', labelKey: 'ruleNodes.windowSec', type: 'number', min: 1 },
                { key: 'condition', labelKey: 'ruleNodes.condition', type: 'select', options: [
                    { value: '>', label: '>' },
                    { value: '>=', label: '>=' },
                    { value: '<', label: '<' },
                    { value: '<=', label: '<=' },
                    { value: '==', label: '==' }
                ]},
                { key: 'threshold', labelKey: 'ruleNodes.threshold', type: 'number', min: 1, required: true, requiredMsgKey: 'ruleNodes.enterThreshold' }
            ]
        },
        alert: {
            labelKey: 'ruleAct.alert',
            category: 'action',
            inputs: 1,
            outputs: 0,
            data: { nodeType: 'alert', event_type: 'intrusion', cooldown: 5 },
            fields: [
                { key: 'event_type', labelKey: 'ruleNodes.alertType', type: 'select', required: true, requiredMsgKey: 'ruleNodes.selectAlertType', options: [
                    { value: 'intrusion', labelKey: 'ruleNodes.intrusion' },
                    { value: 'loitering', labelKey: 'ruleNodes.loitering' },
                    { value: 'crowd', labelKey: 'ruleNodes.crowd' },
                    { value: 'custom', labelKey: 'ruleNodes.custom' }
                ]},
                { key: 'cooldown', labelKey: 'ruleNodes.cooldownSec', type: 'number', min: 0 }
            ]
        },
        count: {
            labelKey: 'ruleAct.count',
            category: 'action',
            inputs: 1,
            outputs: 0,
            data: { nodeType: 'count', key: 'count', window_sec: 0 },
            fields: [
                { key: 'key', labelKey: 'ruleNodes.countKey', type: 'text', placeholderKey: 'ruleNodes.countKeyPlaceholder' },
                { key: 'window_sec', labelKey: 'ruleNodes.windowSec', type: 'number', min: 0 }
            ]
        },
        confidence: {
            labelKey: 'ruleCond.confidence',
            category: 'filter',
            inputs: 1,
            outputs: 1,
            data: { nodeType: 'confidence', min_confidence: 0.5, operator: '>=' },
            fields: [
                { key: 'min_confidence', labelKey: 'ruleNodes.confThreshold', type: 'number', min: 0, max: 1, step: 0.05, required: true, requiredMsgKey: 'ruleNodes.enterConfThreshold' },
                { key: 'operator', labelKey: 'ruleNodes.condition', type: 'select', options: [
                    { value: '>=', label: '>=' },
                    { value: '>', label: '>' },
                    { value: '==', label: '==' }
                ]}
            ]
        },
        speed: {
            labelKey: 'ruleCond.speed',
            category: 'filter',
            inputs: 1,
            outputs: 1,
            data: { nodeType: 'speed', min_speed: 0, operator: '>' },
            fields: [
                { key: 'operator', labelKey: 'ruleNodes.condition', type: 'select', options: [
                    { value: '>', labelKey: 'ruleNodes.greaterThan' },
                    { value: '<', labelKey: 'ruleNodes.lessThan' },
                    { value: '>=', label: '>=' },
                    { value: '<=', label: '<=' }
                ]},
                { key: 'min_speed', labelKey: 'ruleNodes.speedValue', type: 'number', min: 0, step: 0.1, required: true, requiredMsgKey: 'ruleNodes.enterSpeed' }
            ]
        },
        size: {
            labelKey: 'ruleNodes.targetSize',
            category: 'filter',
            inputs: 1,
            outputs: 1,
            data: { nodeType: 'size', size_type: 'width', operator: '>', value: 50 },
            fields: [
                { key: 'size_type', labelKey: 'ruleNodes.dimension', type: 'select', options: [
                    { value: 'width', labelKey: 'ruleNodes.width' },
                    { value: 'height', labelKey: 'ruleNodes.height' },
                    { value: 'area', labelKey: 'ruleNodes.area' }
                ]},
                { key: 'operator', labelKey: 'ruleNodes.condition', type: 'select', options: [
                    { value: '>', label: '>' },
                    { value: '<', label: '<' },
                    { value: '>=', label: '>=' },
                    { value: '<=', label: '<=' }
                ]},
                { key: 'value', labelKey: 'ruleNodes.thresholdPx', type: 'number', min: 1, required: true, requiredMsgKey: 'ruleNodes.enterSizeThreshold' }
            ]
        },
        filter_out: {
            labelKey: 'ruleAct.filter',
            category: 'action',
            inputs: 1,
            outputs: 0,
            data: { nodeType: 'filter_out' },
            fields: []
        },
        tag: {
            labelKey: 'ruleAct.tag',
            category: 'action',
            inputs: 1,
            outputs: 0,
            data: { nodeType: 'tag', key: '', value: '' },
            fields: [
                { key: 'key', labelKey: 'ruleNodes.tagKey', type: 'text', placeholderKey: 'ruleNodes.tagKeyPlaceholder', required: true, requiredMsgKey: 'ruleNodes.enterTagKey' },
                { key: 'value', labelKey: 'ruleNodes.tagValue', type: 'text', placeholderKey: 'ruleNodes.tagValuePlaceholder', required: true, requiredMsgKey: 'ruleNodes.enterTagValue' }
            ]
        },
        or_gate: {
            labelKey: 'ruleNodes.orMerge',
            category: 'logic',
            inputs: 2,
            outputs: 1,
            data: { nodeType: 'or_gate' },
            fields: []
        }
    };

    var ALL_NODE_DEFS = {};
    for (var k in PIPELINE_DEFS) { if (PIPELINE_DEFS.hasOwnProperty(k)) ALL_NODE_DEFS[k] = PIPELINE_DEFS[k]; }
    for (var k2 in RULE_DEFS) { if (RULE_DEFS.hasOwnProperty(k2)) ALL_NODE_DEFS[k2] = RULE_DEFS[k2]; }

    var ALL_CATEGORIES = {};
    for (var ck in PIPELINE_CATEGORIES) { if (PIPELINE_CATEGORIES.hasOwnProperty(ck)) ALL_CATEGORIES[ck] = PIPELINE_CATEGORIES[ck]; }
    for (var ck2 in RULE_CATEGORIES) { if (RULE_CATEGORIES.hasOwnProperty(ck2)) ALL_CATEGORIES[ck2] = RULE_CATEGORIES[ck2]; }

    var ACTION_TYPES = ['alert', 'count', 'filter_out', 'tag'];

    function t(key) {
        return (typeof I18n !== 'undefined' && I18n.t) ? I18n.t(key) : key;
    }

    function resolveDef(type) {
        var raw = ALL_NODE_DEFS[type];
        if (!raw) return null;
        var resolved = {};
        for (var prop in raw) {
            if (!raw.hasOwnProperty(prop)) continue;
            if (prop === 'labelKey') {
                resolved.label = t(raw.labelKey);
            } else if (prop === 'descKey') {
                resolved.desc = t(raw.descKey);
            } else if (prop === 'fields') {
                resolved.fields = raw.fields.map(function(f) {
                    var rf = {};
                    for (var fp in f) {
                        if (!f.hasOwnProperty(fp)) continue;
                        if (fp === 'labelKey') rf.label = t(f.labelKey);
                        else if (fp === 'placeholderKey') rf.placeholder = t(f.placeholderKey);
                        else if (fp === 'requiredMsgKey') rf.requiredMsg = t(f.requiredMsgKey);
                        else if (fp === 'options') {
                            rf.options = f.options.map(function(o) {
                                if (o.labelKey) return { value: o.value, label: t(o.labelKey) };
                                return o;
                            });
                        }
                        else rf[fp] = f[fp];
                    }
                    return rf;
                });
            } else {
                resolved[prop] = raw[prop];
            }
        }
        return resolved;
    }

    function resolvePipelineDef(stageName) {
        var raw = PIPELINE_DEFS[stageName];
        if (!raw) return null;
        return resolveDef(stageName);
    }

    function isPipelineNode(data) {
        return data && data.nodeType === 'pipeline';
    }

    function isRuleNode(data) {
        return data && data.nodeType !== 'pipeline' && data.nodeType !== 'pipeline_stage';
    }

    function getPipelineStageOrder() {
        return ['decoder', 'inferencer', 'tracker', 'filter', 'rule_engine', 'overlay', 'broadcast'];
    }

    function updateNodeSummary(cell) {
        if (!cell || !cell.getData) return;
        var data = cell.getData();
        if (!data) return;

        if (isPipelineNode(data)) {
            updatePipelineNodeSummary(cell, data);
            return;
        }

        var type = data.nodeType;
        var summary = '';
        switch (type) {
            case 'source': summary = data.name || t('pipeline.unnamed'); break;
            case 'enter_zone': case 'exit_zone': summary = data.zone_id || t('ruleNodes.noZoneSelected'); break;
            case 'cross_line': summary = (data.line_id || t('ruleNodes.noLineSelected')) + ' ' + (data.direction || 'forward'); break;
            case 'class_filter': summary = data.class_name || t('ruleNodes.noClassSelected'); break;
            case 'dwell_time': summary = (data.seconds || 0) + t('ruleNodes.secUnit') + ' ' + (data.mode === 'continuous' ? t('ruleNodes.continuous') : t('ruleNodes.cumulative')); break;
            case 'window_count': summary = (data.condition || '>') + ' ' + (data.threshold || 0); break;
            case 'alert': summary = data.event_type || 'intrusion'; break;
            case 'count': summary = data.key || 'count'; break;
            case 'confidence': summary = (data.operator || '>=') + ' ' + (data.min_confidence || 0.5); break;
            case 'speed': summary = (data.operator || '>') + ' ' + (data.min_speed || 0); break;
            case 'size': summary = (data.size_type || 'width') + ' ' + (data.operator || '>') + ' ' + (data.value || 50); break;
            case 'filter_out': summary = t('ruleAct.filter'); break;
            case 'tag': summary = (data.key || 'key') + '=' + (data.value || ''); break;
            case 'or_gate': summary = 'OR'; break;
        }

        if (summary.length > 16) summary = summary.substring(0, 15) + '...';
        try { cell.attr('summaryText/text', summary); } catch(e) {}
    }

    function updatePipelineNodeSummary(cell, data) {
        var ruleCount = (data.rules && data.rules.length) || 0;
        var summary = data.enabled ? 'ON' : 'OFF';
        if (data.stageName === 'rule_engine' && ruleCount > 0) {
            summary = ruleCount + ' ' + t('pipeline.rulesCountShort');
        }
        if (data.params) {
            var paramParts = [];
            for (var pk in data.params) {
                if (data.params.hasOwnProperty(pk) && data.params[pk] !== '' && data.params[pk] !== undefined) {
                    paramParts.push(pk + '=' + data.params[pk]);
                }
            }
            if (paramParts.length > 0 && data.stageName !== 'rule_engine') {
                summary += ' | ' + paramParts.join(', ');
            }
        }
        if (summary.length > 20) summary = summary.substring(0, 19) + '...';
        try { cell.attr('summaryText/text', summary); } catch(e) {}
    }

    function getStencilGroups() {
        var groups = {};

        groups.pipeline = {
            label: t('pipeline.pipelineComponents'),
            color: '#06b6d4',
            nodes: []
        };
        var order = getPipelineStageOrder();
        order.forEach(function(key) {
            var def = PIPELINE_DEFS[key];
            if (def) groups.pipeline.nodes.push({ type: key, label: def.icon + ' ' + t(def.labelKey) });
        });

        for (var type in RULE_DEFS) {
            if (!RULE_DEFS.hasOwnProperty(type)) continue;
            var def = RULE_DEFS[type];
            var cat = def.category;
            if (!groups[cat]) {
                groups[cat] = { label: t(RULE_CATEGORIES[cat].labelKey), color: RULE_CATEGORIES[cat].color, nodes: [] };
            }
            groups[cat].nodes.push({ type: type, label: t(def.labelKey) });
        }

        return groups;
    }

    function getNodeSVGMarkup(isPipeline) {
        return [
            { tagName: 'rect', selector: 'body' },
            { tagName: 'rect', selector: 'headerBg' },
            { tagName: 'text', selector: 'headerLabel' },
            { tagName: 'line', selector: 'divider' },
            { tagName: 'text', selector: 'summaryText' }
        ];
    }

    function getNodeSVGAttrs(type) {
        var pDef = PIPELINE_DEFS[type];
        if (pDef) {
            var cat = PIPELINE_CATEGORIES[pDef.category];
            return {
                body: {
                    refWidth: '100%', refHeight: '100%',
                    fill: cat.bgColor, stroke: cat.color, strokeWidth: 2, rx: 8, ry: 8
                },
                headerBg: { refX: 0, refY: 0, width: 160, height: 24, fill: cat.color },
                headerLabel: {
                    refX: 8, refY: 15, fill: '#ffffff', fontSize: 11, fontWeight: 600,
                    fontFamily: '-apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif',
                    text: pDef.icon + ' ' + t(pDef.labelKey) + (pDef.required ? ' *' : ''),
                    textAnchor: 'start', textVerticalAnchor: 'middle'
                },
                divider: { refX: 0, refY: 24, refWidth: '100%', stroke: 'rgba(255,255,255,0.1)', strokeWidth: 1 },
                summaryText: {
                    refX: 8, refY: 40, fill: 'rgba(255,255,255,0.6)', fontSize: 10,
                    fontFamily: '-apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif',
                    text: '', textAnchor: 'start', textVerticalAnchor: 'middle'
                }
            };
        }

        var rDef = RULE_DEFS[type];
        if (rDef) {
            var rCat = RULE_CATEGORIES[rDef.category];
            return {
                body: {
                    refWidth: '100%', refHeight: '100%',
                    fill: rCat.bgColor, stroke: rCat.color, strokeWidth: 2, rx: 8, ry: 8
                },
                headerBg: { refX: 0, refY: 0, width: 160, height: 24, fill: rCat.color },
                headerLabel: {
                    refX: 8, refY: 15, fill: '#ffffff', fontSize: 11, fontWeight: 600,
                    fontFamily: '-apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif',
                    text: t(rCat.labelKey) + ' \u00b7 ' + t(rDef.labelKey),
                    textAnchor: 'start', textVerticalAnchor: 'middle'
                },
                divider: { refX: 0, refY: 24, refWidth: '100%', stroke: 'rgba(255,255,255,0.1)', strokeWidth: 1 },
                summaryText: {
                    refX: 8, refY: 40, fill: 'rgba(255,255,255,0.6)', fontSize: 10,
                    fontFamily: '-apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif',
                    text: '', textAnchor: 'start', textVerticalAnchor: 'middle'
                }
            };
        }

        return {};
    }

    function getNodePortGroups() {
        return {
            in: {
                position: 'left',
                attrs: { circle: { r: 5, magnet: true, stroke: '#4b5563', strokeWidth: 1, fill: '#1f2937' } }
            },
            out: {
                position: 'right',
                attrs: { circle: { r: 5, magnet: true, stroke: '#4b5563', strokeWidth: 1, fill: '#1f2937' } }
            },
            rule_out: {
                position: 'bottom',
                attrs: { circle: { r: 5, magnet: true, stroke: '#10b981', strokeWidth: 2, fill: '#064e3b' } }
            },
            rule_in: {
                position: 'top',
                attrs: { circle: { r: 5, magnet: true, stroke: '#10b981', strokeWidth: 2, fill: '#064e3b' } }
            }
        };
    }

    function registerNodeShapes() {
        if (typeof X6 === 'undefined') return;
        var allTypes = Object.keys(ALL_NODE_DEFS);
        allTypes.forEach(function(type) {
            var def = ALL_NODE_DEFS[type];
            var h = type === 'or_gate' ? 70 : 60;
            X6.Graph.registerNode('flow-' + type, {
                inherit: 'rect',
                width: 160,
                height: h,
                markup: getNodeSVGMarkup(!!PIPELINE_DEFS[type]),
                attrs: getNodeSVGAttrs(type),
                ports: { groups: getNodePortGroups() }
            }, true);
        });
    }

    return {
        PIPELINE_DEFS: PIPELINE_DEFS,
        RULE_DEFS: RULE_DEFS,
        NODE_DEFS: ALL_NODE_DEFS,
        NODE_CATEGORIES: ALL_CATEGORIES,
        PIPELINE_CATEGORIES: PIPELINE_CATEGORIES,
        RULE_CATEGORIES: RULE_CATEGORIES,
        ACTION_TYPES: ACTION_TYPES,
        isPipelineNode: isPipelineNode,
        isRuleNode: isRuleNode,
        getPipelineStageOrder: getPipelineStageOrder,
        updateNodeSummary: updateNodeSummary,
        getStencilGroups: getStencilGroups,
        registerNodeShapes: registerNodeShapes,
        getNodeSVGMarkup: getNodeSVGMarkup,
        getNodeSVGAttrs: getNodeSVGAttrs,
        getNodePortGroups: getNodePortGroups,
        resolveDef: resolveDef,
        resolvePipelineDef: resolvePipelineDef,
        t: t
    };
})();


  // Expose to global and App namespace
  global.FlowNodes = FlowNodes;
  global.App.FlowNodes = FlowNodes;
})(window);
