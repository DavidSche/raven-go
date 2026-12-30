var FlowTemplates = (function() {

    var TEMPLATES = [
        {
            name: '🚨 ' + I18n.t('templates.intrusionDetection'),
            desc: I18n.t('templates.intrusionDetectionDesc'),
            nodes: [
                { id: 's1', x: 100, y: 100, type: 'source', data: { nodeType: 'source', name: I18n.t('templates.intrusionDetection') } },
                { id: 't1', x: 300, y: 100, type: 'enter_zone', data: { nodeType: 'enter_zone', zone_id: '' } },
                { id: 'f1', x: 500, y: 100, type: 'class_filter', data: { nodeType: 'class_filter', class_name: 'person', operator: '==' } },
                { id: 'a1', x: 700, y: 100, type: 'alert', data: { nodeType: 'alert', event_type: 'intrusion', cooldown: 5 } }
            ],
            edges: [
                { source: 's1', target: 't1' },
                { source: 't1', target: 'f1' },
                { source: 'f1', target: 'a1' }
            ]
        },
        {
            name: '⏱️ ' + I18n.t('templates.loiteringAlert'),
            desc: I18n.t('templates.loiteringAlertDesc'),
            nodes: [
                { id: 's1', x: 100, y: 100, type: 'source', data: { nodeType: 'source', name: I18n.t('templates.loiteringAlert') } },
                { id: 't1', x: 300, y: 100, type: 'enter_zone', data: { nodeType: 'enter_zone', zone_id: '' } },
                { id: 'f1', x: 500, y: 100, type: 'class_filter', data: { nodeType: 'class_filter', class_name: 'person', operator: '==' } },
                { id: 'd1', x: 700, y: 100, type: 'dwell_time', data: { nodeType: 'dwell_time', seconds: 5, mode: 'continuous' } },
                { id: 'a1', x: 900, y: 100, type: 'alert', data: { nodeType: 'alert', event_type: 'loitering', cooldown: 10 } }
            ],
            edges: [
                { source: 's1', target: 't1' },
                { source: 't1', target: 'f1' },
                { source: 'f1', target: 'd1' },
                { source: 'd1', target: 'a1' }
            ]
        },
        {
            name: '📊 ' + I18n.t('templates.peopleCounting'),
            desc: I18n.t('templates.peopleCountingDesc'),
            nodes: [
                { id: 's1', x: 100, y: 100, type: 'source', data: { nodeType: 'source', name: I18n.t('templates.peopleCounting') } },
                { id: 't1', x: 300, y: 100, type: 'enter_zone', data: { nodeType: 'enter_zone', zone_id: '' } },
                { id: 'w1', x: 500, y: 100, type: 'window_count', data: { nodeType: 'window_count', agg_type: 'count', window_sec: 10, condition: '>', threshold: 5 } },
                { id: 'a1', x: 700, y: 100, type: 'alert', data: { nodeType: 'alert', event_type: 'crowd', cooldown: 30 } }
            ],
            edges: [
                { source: 's1', target: 't1' },
                { source: 't1', target: 'w1' },
                { source: 'w1', target: 'a1' }
            ]
        },
        {
            name: '➡️ ' + I18n.t('templates.oneWayCrossing'),
            desc: I18n.t('templates.oneWayCrossingDesc'),
            nodes: [
                { id: 's1', x: 100, y: 100, type: 'source', data: { nodeType: 'source', name: I18n.t('templates.crossingCount') } },
                { id: 't1', x: 300, y: 100, type: 'cross_line', data: { nodeType: 'cross_line', line_id: '', direction: 'forward' } },
                { id: 'f1', x: 500, y: 100, type: 'class_filter', data: { nodeType: 'class_filter', class_name: 'person', operator: '==' } },
                { id: 'c1', x: 700, y: 100, type: 'count', data: { nodeType: 'count', key: 'cross_count', window_sec: 0 } }
            ],
            edges: [
                { source: 's1', target: 't1' },
                { source: 't1', target: 'f1' },
                { source: 'f1', target: 'c1' }
            ]
        },
        {
            name: '↔️ ' + I18n.t('templates.twoWayCrossing'),
            desc: I18n.t('templates.twoWayCrossingDesc'),
            nodes: [
                { id: 's1', x: 100, y: 80, type: 'source', data: { nodeType: 'source', name: I18n.t('templates.forwardCrossing') } },
                { id: 't1', x: 300, y: 80, type: 'cross_line', data: { nodeType: 'cross_line', line_id: '', direction: 'forward' } },
                { id: 'c1', x: 500, y: 80, type: 'count', data: { nodeType: 'count', key: 'ab_count', window_sec: 0 } },
                { id: 's2', x: 100, y: 200, type: 'source', data: { nodeType: 'source', name: I18n.t('templates.backwardCrossing') } },
                { id: 't2', x: 300, y: 200, type: 'cross_line', data: { nodeType: 'cross_line', line_id: '', direction: 'backward' } },
                { id: 'c2', x: 500, y: 200, type: 'count', data: { nodeType: 'count', key: 'ba_count', window_sec: 0 } }
            ],
            edges: [
                { source: 's1', target: 't1' },
                { source: 't1', target: 'c1' },
                { source: 's2', target: 't2' },
                { source: 't2', target: 'c2' }
            ]
        },
        {
            name: '👥 ' + I18n.t('templates.crowdDetection'),
            desc: I18n.t('templates.crowdDetectionDesc'),
            nodes: [
                { id: 's1', x: 100, y: 100, type: 'source', data: { nodeType: 'source', name: I18n.t('templates.crowdDetection') } },
                { id: 't1', x: 300, y: 100, type: 'enter_zone', data: { nodeType: 'enter_zone', zone_id: '' } },
                { id: 'w1', x: 500, y: 100, type: 'window_count', data: { nodeType: 'window_count', agg_type: 'count', window_sec: 5, condition: '>', threshold: 10 } },
                { id: 'a1', x: 700, y: 100, type: 'alert', data: { nodeType: 'alert', event_type: 'crowd', cooldown: 30 } },
                { id: 'c1', x: 700, y: 200, type: 'count', data: { nodeType: 'count', key: 'crowd_count', window_sec: 60 } }
            ],
            edges: [
                { source: 's1', target: 't1' },
                { source: 't1', target: 'w1' },
                { source: 'w1', target: 'a1' },
                { source: 'w1', target: 'c1' }
            ]
        }
    ];

    function renderTemplateBar(container) {
        if (!container) return;
        var html = '<div class="template-bar">';
        TEMPLATES.forEach(function(tpl, idx) {
            html += '<button class="template-btn" data-tpl="' + idx + '" title="' + tpl.desc + '">' + tpl.name + '</button>';
        });
        html += '</div>';
        container.innerHTML = html;
    }

    function getTemplate(index) {
        return TEMPLATES[index] || null;
    }

    return {
        TEMPLATES: TEMPLATES,
        renderTemplateBar: renderTemplateBar,
        getTemplate: getTemplate
    };
})();

// Expose to App namespace
window.App = window.App || {};
window.App.FlowTemplates = FlowTemplates;