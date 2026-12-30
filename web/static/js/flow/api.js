(function(global) {
  'use strict';
  var App = global.App || {};

var FlowAPI = (function() {

    function deployRules(channelId, rules) {
        if (!channelId) {
            return Promise.reject(new Error(I18n.t('flowApi.channelIdRequired')));
        }
        if (!rules || rules.length === 0) {
            return Promise.resolve({ deployed: 0 });
        }

        // M37: 将 dsl_rules 写到 flow graph 中。
        // 新架构下 DSL 规则作为 flow graph 的一部分存储（见 saveFlowGraph）。
        // 部署规则时，加载已有 graph 并与新规则合并后统一保存。
        return loadFlowGraph(channelId).then(function(existingGraph) {
            var newGraph = createDeployGraphFromRules(existingGraph, channelId, rules);
            return saveFlowGraph(channelId, newGraph);
        }).then(function() {
            console.log('[FlowAPI] deployRules: ' + rules.length + ' rule(s) saved via flow graph. channelId=' + channelId);
            return { deployed: rules.length };
        });
    }

    function createDeployGraphFromRules(existingGraph, channelId, rules) {
        // 过滤掉旧的 deploy source 节点（保留 pipeline 节点和其他节点）
        var preservedCells = [];
        if (existingGraph && existingGraph.cells) {
            existingGraph.cells.forEach(function(cell) {
                if (cell.data && cell.data.nodeType === 'source' && cell.data._dslDeployRule) {
                    return; // 跳过旧的 deploy 规则节点
                }
                preservedCells.push(cell);
            });
        }

        // 为每个 DSL 规则创建 source 节点
        var ruleNodes = [];
        var startX = 80;
        var startY = 60;
        var gapY = 80;

        rules.forEach(function(rule, idx) {
            var nodeId = 'dsl_deploy_' + channelId.replace(/[^a-zA-Z0-9_]/g, '_') + '_' + idx;
            ruleNodes.push({
                id: nodeId,
                shape: 'flow-source',
                position: { x: startX, y: startY + idx * gapY },
                size: { width: 180, height: 60 },
                data: {
                    nodeType: 'source',
                    name: rule.name || I18n.t('pipeline.ruleLabel', { idx: idx + 1 }),
                    _dslDeployRule: true,
                    rule: rule
                }
            });
        });

        return {
            cells: preservedCells.concat(ruleNodes)
        };
    }

    function saveFlowGraph(channelId, graphJSON) {
        if (!channelId) return Promise.reject(new Error(I18n.t('flowApi.channelIdRequired')));

        return Auth.authFetch('/api/v1/channels/' + channelId + '/flow', {
            method: 'PUT',
            body: { graph: graphJSON }
        }).then(function(r) {
            if (!r.ok) throw new Error(I18n.t('flowApi.saveFailed') + ': ' + r.statusText);
            return r.json();
        });
    }

    function loadFlowGraph(channelId) {
        if (!channelId) return Promise.reject(new Error(I18n.t('flowApi.channelIdRequired')));

        return Auth.authFetch('/api/v1/channels/' + channelId + '/flow')
            .then(function(r) {
                if (!r.ok) throw new Error(I18n.t('flowApi.loadFailed') + ': ' + r.statusText);
                return r.json();
            })
            .then(function(resp) {
                var data = resp && resp.data ? resp.data : resp;
                return data.graph || null;
            });
    }

    function loadROIList(channelId) {
        if (!channelId) return Promise.resolve([]);

        return Auth.authFetch('/api/v1/scenarios/builtin_' + channelId + '/spatial-assets')
            .then(function(r) { return r.ok ? r.json() : null; })
            .then(function(resp) {
                if (!resp) return { regions: [], lines: [] };
                var data = resp && resp.data ? resp.data : resp;
                var items = data.items || data || [];
                var regions = [];
                var lines = [];
                items.forEach(function(asset) {
                    var isLine = asset.type === 'line';
                    var rule = 'intrusion';
                    if (asset.metadata && asset.metadata.preset) {
                        rule = asset.metadata.preset;
                    } else if (isLine) {
                        rule = 'crossing';
                    } else if (asset.type === 'exclusion') {
                        rule = 'exclusion';
                    }
                    var points = (asset.points || []).map(function(pt) {
                        return [pt.x, pt.y];
                    });
                    var poly = {
                        id: asset.id,
                        name: asset.name,
                        rule: rule,
                        points: points,
                        config: asset.metadata || {},
                        isLine: isLine
                    };
                    if (isLine) {
                        lines.push(poly);
                    } else {
                        regions.push(poly);
                    }
                });
                return { regions: regions, lines: lines };
            })
            .catch(function() { return { regions: [], lines: [] }; });
    }

    function savePipelineConfig(channelId, pipeline) {
        if (!channelId) return Promise.reject(new Error(I18n.t('flowApi.channelIdRequired')));

        return Auth.authFetch('/api/v1/channels/' + channelId + '/pipeline', {
            method: 'PUT',
            body: pipeline
        }).then(function(r) {
            if (!r.ok) throw new Error(I18n.t('flowApi.pipelineSaveFailed') + ': ' + r.statusText);
            return r.json();
        });
    }

    function saveProfile(name, profileData) {
        if (!name) return Promise.reject(new Error(I18n.t('flowApi.profileNameRequired')));

        var payload = {
            name: name,
            description: profileData.description || '',
            pipeline: profileData.pipeline || { stages: [] },
            dsl_rules: profileData.dsl_rules || [],
            graph: profileData.graph || null
        };

        return Auth.authFetch('/api/v1/profiles', {
            method: 'POST',
            body: payload
        }).then(function(r) {
            if (!r.ok) throw new Error(I18n.t('flowApi.profileSaveFailed') + ': ' + r.statusText);
            return r.json();
        });
    }

    function listProfiles() {
        return Auth.authFetch('/api/v1/profiles')
            .then(function(r) {
                if (!r.ok) throw new Error(I18n.t('flowApi.profileListFailed'));
                return r.json();
            })
            .then(function(resp) {
                var data = resp && resp.data ? resp.data : resp;
                return data.profiles || [];
            });
    }

    function loadProfile(name) {
        if (!name) return Promise.reject(new Error(I18n.t('flowApi.profileNameRequired')));

        return Auth.authFetch('/api/v1/profiles/' + encodeURIComponent(name))
            .then(function(r) {
                if (!r.ok) throw new Error(I18n.t('flowApi.profileLoadFailed') + ': ' + r.statusText);
                return r.json();
            })
            .then(function(resp) {
                var data = resp && resp.data ? resp.data : resp;
                return data.profile || data;
            });
    }

    function deleteProfile(name) {
        if (!name) return Promise.reject(new Error(I18n.t('flowApi.profileNameRequired')));

        return Auth.authFetch('/api/v1/profiles/' + encodeURIComponent(name), {
            method: 'DELETE'
        }).then(function(r) {
            if (!r.ok) throw new Error(I18n.t('flowApi.profileDeleteFailed') + ': ' + r.statusText);
            return r.json();
        });
    }

    return {
        deployRules: deployRules,
        saveFlowGraph: saveFlowGraph,
        loadFlowGraph: loadFlowGraph,
        loadROIList: loadROIList,
        savePipelineConfig: savePipelineConfig,
        saveProfile: saveProfile,
        listProfiles: listProfiles,
        loadProfile: loadProfile,
        deleteProfile: deleteProfile
    };
})();


  // Expose to global and App namespace
  global.FlowAPI = FlowAPI;
  global.App.FlowAPI = FlowAPI;
})(window);
