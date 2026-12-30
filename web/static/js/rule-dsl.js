(function(global) {
  'use strict';
  var App = global.App || {};

(function () {
    'use strict';

    // ── Default FACT_DEFS (hardcoded fallback) ──
    // Will be overridden by /api/v1/rules/types if available.
    var FACT_DEFS = {
        class:          { label: I18n.t('dslFact.className'),   type: 'string',  options: ['person', 'car', 'truck', 'bus', 'bicycle', 'motorcycle'] },
        class_id:       { label: I18n.t('dslFact.classId'),     type: 'number',  min: 0 },
        confidence:     { label: I18n.t('ruleCond.confidence'),     type: 'number',  min: 0, max: 1, step: 0.05 },
        in_region:      { label: I18n.t('dslFact.inRegion'),   type: 'region',  desc: I18n.t('dslFact.inRegionDesc') },
        enter_region:   { label: I18n.t('ruleCond.enterRegion'),   type: 'region',  desc: I18n.t('dslFact.enterRegionDesc') },
        exit_region:    { label: I18n.t('ruleCond.exitRegion'),    type: 'region',  desc: I18n.t('dslFact.exitRegionDesc') },
        cross_line:     { label: I18n.t('ruleCond.crossLine'),     type: 'line',    desc: I18n.t('dslFact.crossLineDesc') },
        cross_line_dir: { label: I18n.t('dslFact.crossLineDir'), type: 'line_dir', desc: I18n.t('dslFact.crossLineDirDesc') },
        dwell_time:     { label: I18n.t('ruleCond.dwellTime'),     type: 'number',  unit: I18n.t('dslFact.secUnit'), min: 0, step: 0.5 },
        speed:          { label: I18n.t('ruleCond.speed'),          type: 'number',  min: 0, step: 0.001 },
        bbox_width:     { label: I18n.t('dslFact.bboxWidth'),     type: 'number',  min: 0, max: 1, step: 0.01, desc: I18n.t('dslFact.normalizedWidth') },
        bbox_height:    { label: I18n.t('dslFact.bboxHeight'),    type: 'number',  min: 0, max: 1, step: 0.01, desc: I18n.t('dslFact.normalizedHeight') },
        track_id:       { label: I18n.t('dslFact.trackId'),     type: 'number',  min: 0 },
        region_count:   { label: I18n.t('dslFact.regionCount'), type: 'region_count', desc: I18n.t('dslFact.regionCountDesc') },
    };

    var OPERATORS_BY_TYPE = {
        string:        ['==', '!='],
        number:        ['==', '!=', '>', '>=', '<', '<='],
        region:        ['==', '!='],
        line:          ['=='],
        line_dir:      ['=='],
        region_count:  ['>', '>=', '<', '<=', '=='],
    };

    var ACTION_DEFS = {
        alert:  { label: I18n.t('ruleAct.alert'), params: {
            event_type: { label: I18n.t('ruleNodes.alertType'), type: 'string', required: true, options: ['intrusion', 'loitering', 'count', 'crossing', 'custom'] },
            cooldown:   { label: I18n.t('ruleNodes.cooldownSec'), type: 'number', default: 5.0, min: 0, step: 0.5 },
        }},
        count:  { label: I18n.t('ruleAct.count'), params: {
            key:        { label: I18n.t('ruleNodes.countKey'), type: 'string', required: true },
            window_sec: { label: I18n.t('dslFact.windowSec'), type: 'number', default: 0, min: 0 },
            region_id:  { label: I18n.t('dslFact.regionId'), type: 'string' },
        }},
        filter: { label: I18n.t('ruleAct.filter'), params: {} },
        tag:    { label: I18n.t('ruleAct.tag'), params: {
            key:   { label: I18n.t('ruleNodes.tagKey'), type: 'string', required: true },
            value: { label: I18n.t('ruleNodes.tagValue'), type: 'string', required: true },
        }},
    };

    // ── Load Facts and Operators from /api/v1/rules/types ──
    function loadFactDefsFromServer() {
        Auth.authFetch('/api/v1/rules/types')
            .then(function (r) { return r.ok ? r.json() : null; })
            .then(function (resp) {
                if (!resp) return;
                var data = resp && resp.data ? resp.data : resp;
                var dsl = data.dsl || {};
                var facts = dsl.facts || {};
                var operators = dsl.operators || {};

                // Override FACT_DEFS with server-provided definitions
                if (facts && typeof facts === 'object') {
                    var keys = Object.keys(facts);
                    if (keys.length > 0) {
                        FACT_DEFS = {};
                        keys.forEach(function (key) {
                            var f = facts[key];
                            FACT_DEFS[key] = {
                                label: f.label || key,
                                type: f.type || 'string'
                            };
                            if (f.options) FACT_DEFS[key].options = f.options;
                            if (f.min !== undefined) FACT_DEFS[key].min = f.min;
                            if (f.max !== undefined) FACT_DEFS[key].max = f.max;
                            if (f.step !== undefined) FACT_DEFS[key].step = f.step;
                            if (f.unit) FACT_DEFS[key].unit = f.unit;
                            if (f.desc) FACT_DEFS[key].desc = f.desc;
                            if (f.operators) FACT_DEFS[key].operators = f.operators;
                        });
                    }
                }

                // Override OPERATORS_BY_TYPE with server-provided definitions
                if (operators && typeof operators === 'object') {
                    var opKeys = Object.keys(operators);
                    if (opKeys.length > 0) {
                        OPERATORS_BY_TYPE = {};
                        opKeys.forEach(function (type) {
                            OPERATORS_BY_TYPE[type] = operators[type];
                        });
                    }
                }

                // Also load actions from dsl.actions if present
                var actions = dsl.actions || {};
                if (actions && typeof actions === 'object') {
                    var actKeys = Object.keys(actions);
                    if (actKeys.length > 0) {
                        actKeys.forEach(function (key) {
                            var a = actions[key];
                            var params = {};
                            if (a.params) {
                                for (var pk in a.params) {
                                    if (!a.params.hasOwnProperty(pk)) continue;
                                    var p = a.params[pk];
                                    params[pk] = {
                                        label: p.label || pk,
                                        type: p.type || 'string',
                                        required: p.required || false
                                    };
                                    if (p.default !== undefined) params[pk].default = p.default;
                                    if (p.options) params[pk].options = p.options;
                                    if (p.min !== undefined) params[pk].min = p.min;
                                    if (p.max !== undefined) params[pk].max = p.max;
                                    if (p.step !== undefined) params[pk].step = p.step;
                                }
                            }
                            ACTION_DEFS[key] = {
                                label: a.label || key,
                                category: a.category || '',
                                icon: a.icon || '',
                                params: params
                            };
                        });
                    }
                }

                if (window.DSLBuilder && window.DSLBuilder._onFactDefsLoaded) {
                    window.DSLBuilder._onFactDefsLoaded();
                }
            })
            .catch(function () {});
    }

    // ── Load Action Types from /api/v1/action-types ──
    function loadActionTypesFromServer() {
        Auth.authFetch('/api/v1/action-types')
            .then(function (r) { return r.ok ? r.json() : null; })
            .then(function (resp) {
                if (!resp) return;
                var data = resp && resp.data ? resp.data : resp;
                var types = data.action_types || [];
                types.forEach(function (t) {
                    var params = {};
                    // Support both legacy format (t.params as array) and new format (t.params as object)
                    if (Array.isArray(t.params)) {
                        t.params.forEach(function (p) {
                            var paramDef = {
                                label: p.label || p.key,
                                type: p.type || 'string',
                                required: p.required || false
                            };
                            if (p.default !== undefined && p.default !== null) paramDef.default = p.default;
                            if (p.options && p.options.length > 0) paramDef.options = p.options;
                            if (p.min !== undefined && p.min !== null) paramDef.min = p.min;
                            if (p.max !== undefined && p.max !== null) paramDef.max = p.max;
                            if (p.step !== undefined && p.step !== null) paramDef.step = p.step;
                            params[p.key] = paramDef;
                        });
                    } else if (t.params && typeof t.params === 'object') {
                        for (var pk in t.params) {
                            if (!t.params.hasOwnProperty(pk)) continue;
                            var p = t.params[pk];
                            params[pk] = {
                                label: p.label || pk,
                                type: p.type || 'string',
                                required: p.required || false
                            };
                            if (p.default !== undefined && p.default !== null) params[pk].default = p.default;
                            if (p.options && p.options.length > 0) params[pk].options = p.options;
                            if (p.min !== undefined && p.min !== null) params[pk].min = p.min;
                            if (p.max !== undefined && p.max !== null) params[pk].max = p.max;
                            if (p.step !== undefined && p.step !== null) params[pk].step = p.step;
                        }
                    }
                    ACTION_DEFS[t.type] = {
                        label: t.label || t.type,
                        category: t.category || '',
                        icon: t.icon || '',
                        params: params
                    };
                });
                if (window.DSLBuilder && window.DSLBuilder._onActionTypesLoaded) {
                    window.DSLBuilder._onActionTypesLoaded();
                }
            })
            .catch(function () {});
    }

    loadFactDefsFromServer();
    loadActionTypesFromServer();

    function DSLBuilder() {
        this.reset();
    }

    DSLBuilder.prototype.reset = function () {
        this.id = 'dsl_' + Date.now();
        this.name = '';
        this.enabled = true;
        this.dwellTimeMode = 'continuous';
        this.conditions = [{ logic: 'all', items: [] }];
        this.aggregateEnabled = false;
        this.aggregate = { type: 'count', window_sec: 0, group_by: '' };
        this.havingEnabled = false;
        this.having = { operator: '>', value: 1 };
        this.actions = [{ action: 'alert', params: { event_type: 'intrusion', cooldown: 5.0 } }];
    };

    DSLBuilder.prototype.loadFromJSON = function (json) {
        this.id = json.id || 'dsl_' + Date.now();
        this.name = json.name || '';
        this.enabled = json.enabled !== false;
        this.dwellTimeMode = json.dwell_time_mode || 'continuous';

        if (json.when) {
            this.conditions = this._parseConditionGroup(json.when);
        }

        if (json.aggregate) {
            this.aggregateEnabled = true;
            this.aggregate = {
                type: json.aggregate.type || 'count',
                window_sec: json.aggregate.window_sec || 0,
                group_by: json.aggregate.group_by || ''
            };
        } else {
            this.aggregateEnabled = false;
        }

        if (json.having) {
            this.havingEnabled = true;
            this.having = { operator: json.having.operator || '>', value: json.having.value || 0 };
        } else {
            this.havingEnabled = false;
        }

        if (json.then && json.then.length > 0) {
            this.actions = json.then.map(function (a) {
                return { action: a.action, params: Object.assign({}, a.params || {}) };
            });
        }
    };

    DSLBuilder.prototype._parseConditionGroup = function (cond) {
        var self = this;
        if (cond.all) {
            return [{ logic: 'all', items: cond.all.map(function (c) { return self._parseConditionItem(c); }) }];
        }
        if (cond.any) {
            return [{ logic: 'any', items: cond.any.map(function (c) { return self._parseConditionItem(c); }) }];
        }
        if (cond.fact) {
            return [{ logic: 'all', items: [{ fact: cond.fact, operator: cond.operator, value: cond.value }] }];
        }
        return [{ logic: 'all', items: [] }];
    };

    DSLBuilder.prototype._parseConditionItem = function (cond) {
        var self = this;
        if (cond.all || cond.any) {
            return {
                isGroup: true,
                logic: cond.all ? 'all' : 'any',
                items: (cond.all || cond.any).map(function (c) { return self._parseConditionItem(c); })
            };
        }
        return { isGroup: false, fact: cond.fact, operator: cond.operator, value: cond.value };
    };

    DSLBuilder.prototype.build = function () {
        var rule = {
            id: this.id,
            name: this.name,
            enabled: this.enabled,
            dwell_time_mode: this.dwellTimeMode,
            when: this._buildWhen(),
            then: this.actions.map(function (a) { return { action: a.action, params: a.params }; })
        };

        if (this.aggregateEnabled) {
            rule.aggregate = { type: this.aggregate.type, window_sec: this.aggregate.window_sec || 0 };
            if (this.aggregate.group_by) rule.aggregate.group_by = this.aggregate.group_by;
        }

        if (this.havingEnabled) {
            rule.having = { operator: this.having.operator, value: this.having.value };
        }

        return rule;
    };

    DSLBuilder.prototype._buildWhen = function () {
        var group = this.conditions[0];
        if (!group || group.items.length === 0) return { all: [] };
        var items = group.items.map(this._buildConditionItem, this);
        return group.logic === 'any' ? { any: items } : { all: items };
    };

    DSLBuilder.prototype._buildConditionItem = function (item) {
        if (item.isGroup) {
            var subItems = item.items.map(this._buildConditionItem, this);
            return item.logic === 'any' ? { any: subItems } : { all: subItems };
        }
        return { fact: item.fact, operator: item.operator, value: item.value };
    };

    DSLBuilder.prototype.validate = function () {
        var errors = [];
        if (!this.name) errors.push(I18n.t('dsl.ruleNameRequired'));
        var group = this.conditions[0];
        if (!group || group.items.length === 0) errors.push(I18n.t('dsl.needOneCondition'));
        if (this.actions.length === 0) errors.push(I18n.t('dsl.needOneAction'));
        if (this.aggregateEnabled && this.aggregate.window_sec < 0) errors.push(I18n.t('dsl.windowCannotNegative'));
        if (this.havingEnabled && this.having.value < 0) errors.push(I18n.t('dsl.havingCannotNegative'));
        return errors;
    };

    window.DSLBuilder = DSLBuilder;
    window.FACT_DEFS = FACT_DEFS;
    window.OPERATORS_BY_TYPE = OPERATORS_BY_TYPE;
    window.ACTION_DEFS = ACTION_DEFS;
})();


  // Expose to global and App namespace
  global.RuleDSL = DSLBuilder;
  global.App.RuleDSL = DSLBuilder;
})(window);
