/**
 * app-profiles.js — 场景模板与管道摘要面板（M34 拆分）
 *
 * 依赖：app-state.js / flow/api.js（App.state / App.refs / FlowAPI）
 * 加载顺序：在 app-state.js 之后，app.js 之前。
 */
(function(global) {
  'use strict';
  var App = global.App || {};
  var state = App.state;
  var refs = App.refs;

  // ─── 场景模板加载 ──────────────────────────────────────

  function loadProfiles() {
    Auth.authFetch('/api/v1/profiles')
      .then(function(r) { return r.json(); })
      .then(function(resp) {
        var data = resp && resp.data ? resp.data : resp;
        var select = document.getElementById('profile-select');
        Utils.setContent(select, Utils.createOption('', I18n.t('channel.noProfile')));
        var profiles = data.profiles || [];
        profiles.forEach(function(p) {
          var opt = document.createElement('option');
          opt.value = p.name;
          opt.textContent = p.description ? p.name + '\uFF08' + p.description + '\uFF09' : p.name;
          select.appendChild(opt);
        });
      })
      .catch(function() {});
  }
  App.loadProfiles = loadProfiles;

  // ─── 管道摘要面板 ──────────────────────────────────────

  function loadPipelineStatus(channelId) {
    if (!channelId) return;
    state.pipelineChannelId = channelId;

    var pipelinePromise = Auth.authFetch('/api/v1/channels/' + channelId + '/pipeline')
      .then(function(r) { return r.ok ? r.json() : null; }).catch(function() { return null; });

    var roiPromise = Auth.authFetch('/api/v1/scenarios/builtin_' + channelId + '/spatial-assets')
      .then(function(r) { return r.ok ? r.json() : null; }).catch(function() { return null; });

    Promise.all([pipelinePromise, roiPromise]).then(function(results) {
      var pipeData = results[0] && results[0].data ? results[0].data : results[0];
      var roiResp = results[1] && results[1].data ? results[1].data : results[1];
      var roiItems = roiResp ? (roiResp.items || roiResp || []) : [];

      if (pipeData && pipeData.stages && pipeData.stages.length > 0) {
        var stages = pipeData.stages || [];
        state.pipelineStages = stages;
        var enabledCount = stages.filter(function(s) { return s.enabled; }).length;
        renderPipelineSummary(channelId, enabledCount, stages.length, roiItems.length);
      } else {
        state.pipelineStages = [];
        renderPipelineSummary(channelId, 0, 0, roiItems.length);
      }

      loadProfileApplySelect();
    });
  }
  App.loadPipelineStatus = loadPipelineStatus;

  function renderPipelineSummary(channelId, enabledStages, totalStages, ruleCount) {
    var tag = document.getElementById('pipeline-channel-tag');
    if (tag) tag.textContent = channelId;

    var container = document.getElementById('pipeline-summary');
    if (!container) return;

    var html = '';
    if (totalStages === 0) {
      html += '<div class="pipeline-summary-row">';
      html += '<span class="pipeline-summary-label" style="color:var(--text-dim)">' + I18n.t('channel.channelNotRunning') + '</span>';
      html += '</div>';
    } else {
      html += '<div class="pipeline-summary-row">';
      html += '<span class="pipeline-summary-label">' + I18n.t('channel.pipelineStagesLabel') + '</span>';
      html += '<span class="pipeline-summary-value">' + enabledStages + '/' + totalStages + ' ' + I18n.t('channel.enabled') + '</span>';
      html += '</div>';
    }
    html += '<div class="pipeline-summary-row">';
    html += '<span class="pipeline-summary-label">' + I18n.t('channel.businessRules') + '</span>';
    html += '<span class="pipeline-summary-value">' + ruleCount + ' ' + I18n.t('channel.rulesUnit') + '</span>';
    html += '</div>';

    if (state.pipelineStages.length > 0) {
      html += '<div style="margin-top:4px;display:flex;flex-wrap:wrap;gap:3px;">';
      state.pipelineStages.forEach(function(s) {
        var color = s.enabled ? 'var(--success)' : 'var(--border)';
        html += '<span style="font-size:10px;padding:1px 5px;border-radius:3px;background:' + color + '22;color:' + color + ';border:1px solid ' + color + '44">' + s.name + '</span>';
      });
      html += '</div>';
    }

    container.innerHTML = html;
  }

  function loadProfileApplySelect() {
    var select = document.getElementById('profile-apply-select');
    if (!select) return;

    FlowAPI.listProfiles().then(function(profiles) {
      Utils.setContent(select, Utils.createOption('', I18n.t('channel.selectProfile')));
      profiles.forEach(function(p) {
        var opt = document.createElement('option');
        opt.value = p.name;
        opt.textContent = I18n.t('channel.profileOpt', { name: p.name, stages: p.stage_count || 0, rules: p.rule_count || 0, desc: (p.description ? ' - ' + p.description : '') });
        select.appendChild(opt);
      });
    }).catch(function() {});
  }

  function applyProfileToChannel() {
    var select = document.getElementById('profile-apply-select');
    if (!select || !select.value) {
      alert(I18n.t('channel.selectTemplateFirst'));
      return;
    }
    var profileName = select.value;
    var channelId = state.pipelineChannelId;
    if (!channelId) {
      alert(I18n.t('channel.selectChannelFirst'));
      return;
    }

    var applyBtn = document.getElementById('btn-apply-profile');
    if (applyBtn.disabled) return;
    applyBtn.disabled = true;
    applyBtn.textContent = I18n.t('channel.applyingProfile');

    FlowAPI.loadProfile(profileName).then(function(profile) {
      var promises = [];

      if (profile.pipeline && profile.pipeline.stages && profile.pipeline.stages.length > 0) {
        promises.push(FlowAPI.savePipelineConfig(channelId, profile.pipeline));
      }

      if (profile.graph && profile.graph.cells && profile.graph.cells.length > 0) {
        // M37: 保存 profile 中的完整 flow graph（含 DSL 规则节点）
        promises.push(FlowAPI.saveFlowGraph(channelId, profile.graph));
      } else if (profile.dsl_rules && profile.dsl_rules.length > 0) {
        // 兼容旧 profile：仅有 dsl_rules 无 graph，走 deployRules 编译为 graph 后保存
        promises.push(FlowAPI.deployRules(channelId, profile.dsl_rules));
      }

      if (promises.length === 0) {
        alert(I18n.t('channel.noContentInProfile'));
        applyBtn.disabled = false;
        applyBtn.textContent = I18n.t('channel.apply');
        return;
      }

      Promise.all(promises).then(function() {
        alert(I18n.t('channel.profileApplied', { name: profileName, channel: channelId }));
        loadPipelineStatus(channelId);
        if (App.loadROIFromBackend) App.loadROIFromBackend(channelId);
      }).catch(function(err) {
        alert(I18n.t('channel.applyFailed') + ': ' + err.message);
      }).finally(function() {
        applyBtn.disabled = false;
        applyBtn.textContent = I18n.t('channel.apply');
      });
    }).catch(function(err) {
      alert(I18n.t('channel.loadProfileFailed') + ': ' + err.message);
      applyBtn.disabled = false;
      applyBtn.textContent = I18n.t('channel.apply');
    });
  }

  // ─── 规则列表更新（与管道摘要联动） ────────────────────

  function updateRuleList(channelId) {
    var tile = state.channelTiles.get(channelId);
    if (!tile) return;

    var ruleCount = (tile.getSavedPolygons() || []).filter(function(p) { return p.rule === 'dsl'; }).length;
    if (state.pipelineChannelId === channelId) {
      var container = document.getElementById('pipeline-summary');
      if (container) {
        var enabledCount = state.pipelineStages.filter(function(s) { return s.enabled; }).length;
        renderPipelineSummary(channelId, enabledCount, state.pipelineStages.length, ruleCount);
      }
    }
  }
  window.updateRuleList = updateRuleList;

  // ─── 暴露到 App 命名空间 ──────────────────────────────

  App.loadProfileApplySelect = loadProfileApplySelect;
  App.applyProfileToChannel = applyProfileToChannel;
  App.updateRuleList = updateRuleList;

})(window);
