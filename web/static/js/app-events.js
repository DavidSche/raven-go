/**
 * app-events.js — 事件列表、详情、目标列表（M34 拆分）
 *
 * 依赖：app-state.js（App.state / App.refs / App.bus）
 * 加载顺序：在 app-state.js 之后，app.js 之前。
 */
(function(global) {
  'use strict';
  var App = global.App || {};

  var $eventList       = App.refs.eventList;
  var $targetList      = App.refs.targetList;
  var $eventDetail     = App.refs.eventDetail;
  var $eventDetailBody = App.refs.eventDetailBody;

  // ─── 事件过滤 ──────────────────────────────────────────

  function _matchesFilter(ev) {
    if (App.state.eventFilter === 'all') return true;
    if (App.state.eventFilter === 'alert') return ev.priority === 'critical' || ev.priority === 'high';
    if (App.state.eventFilter === 'warning') return ev.priority === 'warning';
    return true;
  }

  // ─── 事件添加 ──────────────────────────────────────────

  function addEvent(channelId, event) {
    var eventItem = {
      channelId: channelId,
      type: event.type,
      polygonId: event.polygonId,
      polygonName: event.polygonName,
      priority: event.priority || 'info',
      timestamp: event.timestamp ? event.timestamp * 1000 : Date.now(),
      data: event,
    };

    App.state.eventHistory.unshift(eventItem);
    if (App.state.eventHistory.length > App.state.MAX_EVENTS) {
      App.state.eventHistory.pop();
    }

    if (App.state.isUserScrolling) {
      if (_matchesFilter(eventItem)) {
        App.state.pendingCount++;
        _updateNewEventHint();
      }
      return;
    }

    _prependEventItem(eventItem);
  }
  App.addEvent = addEvent;

  // ─── 事件渲染 ──────────────────────────────────────────

  function _prependEventItem(ev) {
    if (!_matchesFilter(ev)) return;
    var noData = $eventList.querySelector('.no-data');
    if (noData) noData.remove();

    var item = _createEventItem(ev);
    $eventList.insertBefore(item, $eventList.firstChild);

    while ($eventList.children.length > 20) {
      $eventList.removeChild($eventList.lastChild);
    }
  }

  function _flushPending() {
    if (App.state.pendingCount === 0) return;
    var filtered = App.state.eventHistory.filter(_matchesFilter).slice(0, 20);
    $eventList.textContent = '';
    for (var i = 0; i < filtered.length; i++) {
      $eventList.appendChild(_createEventItem(filtered[i]));
    }
    App.state.pendingCount = 0;
    _updateNewEventHint();
  }

  function _updateNewEventHint() {
    var hint = document.getElementById('new-event-hint');
    if (App.state.pendingCount > 0) {
      if (!hint) {
        hint = document.createElement('div');
        hint.id = 'new-event-hint';
        hint.className = 'new-event-hint';
        hint.setAttribute('role', 'status');
        hint.setAttribute('aria-live', 'polite');
        $eventList.parentNode.insertBefore(hint, $eventList);
        hint.addEventListener('click', function() {
          App.state.isUserScrolling = false;
          _flushPending();
        });
      }
      hint.textContent = I18n.t('events.newEventsHint', { count: App.state.pendingCount });
      hint.style.display = 'block';
    } else if (hint) {
      hint.style.display = 'none';
    }
  }

  function _createEventItem(ev) {
    var priorityClassMap = { critical: 'alert', high: 'alert', warning: 'warning', info: 'info' };
    var eventClass = priorityClassMap[ev.priority] || 'info';
    var item = document.createElement('div');
    item.className = 'event-item ' + eventClass;

    var time = new Date(ev.timestamp);
    var timeStr = time.toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit', second: '2-digit' });

    var typeLabel = (App.state.ruleTypes[ev.type] && App.state.ruleTypes[ev.type].label) || ev.type;

    var timeDiv = document.createElement('div');
    timeDiv.className = 'event-time';
    timeDiv.textContent = timeStr;

    var contentDiv = document.createElement('div');
    contentDiv.className = 'event-content';

    var channelSpan = document.createElement('span');
    channelSpan.className = 'event-channel';
    channelSpan.textContent = ev.channelId;
    contentDiv.appendChild(channelSpan);
    contentDiv.appendChild(document.createTextNode(' \u2192 '));
    contentDiv.appendChild(document.createTextNode(typeLabel));

    if (ev.polygonName) {
      contentDiv.appendChild(document.createTextNode(' [' + ev.polygonName + ']'));
    }

    var extraData = ev.data && ev.data.extra;
    var countVal = (extraData && extraData.count !== undefined) ? extraData.count : (ev.data && ev.data.count !== undefined ? ev.data.count : undefined);
    if (countVal !== undefined) {
      contentDiv.appendChild(document.createTextNode(' (' + countVal + ')'));
    }

    if (ev.priority === 'critical' || ev.priority === 'high') {
      var badge = document.createElement('span');
      badge.className = 'priority-badge';
      badge.textContent = ev.priority === 'critical' ? I18n.t('events.critical') : I18n.t('events.high');
      contentDiv.appendChild(document.createTextNode(' '));
      contentDiv.appendChild(badge);
    }

    item.appendChild(timeDiv);
    item.appendChild(contentDiv);

    // 点击查看详情
    item.style.cursor = 'pointer';
    item.addEventListener('click', function() {
      showEventDetail(ev);
    });

    return item;
  }

  function renderEventList() {
    if (App.state.eventHistory.length === 0) {
      $eventList.textContent = '';
      var p = document.createElement('p');
      p.className = 'no-data';
      p.textContent = I18n.t('events.noEvents');
      $eventList.appendChild(p);
      return;
    }

    var filtered = App.state.eventHistory.filter(_matchesFilter).slice(0, 20);
    $eventList.textContent = '';
    for (var i = 0; i < filtered.length; i++) {
      $eventList.appendChild(_createEventItem(filtered[i]));
    }
  }
  App.renderEventList = renderEventList;

  // ─── 事件详情 ──────────────────────────────────────────

  function showEventDetail(ev) {
    if (!$eventDetail || !$eventDetailBody) return;
    $eventDetail.style.display = 'block';
    Utils.clearElement($eventDetailBody);

    var rows = [
      { label: I18n.t('events.eventType'), value: ev.type },
      { label: I18n.t('events.channelLabel'), value: ev.channelId },
      { label: I18n.t('events.time'), value: ev.timestamp ? new Date(ev.timestamp).toLocaleString() : '-' },
      { label: I18n.t('events.priority'), value: ev.priority },
    ];

    if (ev.polygonId || ev.polygonName) {
      rows.push({ label: I18n.t('events.relatedZone'), value: ev.polygonName || ev.polygonId });
    }

    for (var i = 0; i < rows.length; i++) {
      var row = document.createElement('div');
      row.className = 'detail-row';
      var label = document.createElement('span');
      label.className = 'detail-label';
      label.textContent = rows[i].label;
      var value = document.createElement('span');
      value.className = 'detail-value';
      value.textContent = rows[i].value;
      row.appendChild(label);
      row.appendChild(value);
      $eventDetailBody.appendChild(row);
    }

    var data = ev.data || {};
    var isDSL = data.attributes && Object.keys(data.attributes).length > 0;

    if (isDSL) {
      var attrSection = document.createElement('div');
      attrSection.className = 'detail-section';
      var attrTitle = document.createElement('span');
      attrTitle.className = 'detail-section-title';
      attrTitle.textContent = I18n.t('events.dslAttributes');
      attrSection.appendChild(attrTitle);

      for (var key in data.attributes) {
        if (!data.attributes.hasOwnProperty(key)) continue;
        var attrRow = document.createElement('div');
        attrRow.className = 'detail-row';
        var attrLabel = document.createElement('span');
        attrLabel.className = 'detail-label';
        attrLabel.textContent = key;
        var attrValue = document.createElement('span');
        attrValue.className = 'detail-value';
        attrValue.textContent = typeof data.attributes[key] === 'object'
          ? JSON.stringify(data.attributes[key])
          : data.attributes[key];
        attrRow.appendChild(attrLabel);
        attrRow.appendChild(attrValue);
        attrSection.appendChild(attrRow);
      }
      $eventDetailBody.appendChild(attrSection);
    }

    if (data.triggerConditions) {
      var trigSection = document.createElement('div');
      trigSection.className = 'detail-section';
      var trigTitle = document.createElement('span');
      trigTitle.className = 'detail-section-title';
      trigTitle.textContent = I18n.t('events.triggerConditions');
      trigSection.appendChild(trigTitle);
      var trigPre = document.createElement('pre');
      trigPre.className = 'detail-json';
      trigPre.textContent = JSON.stringify(data.triggerConditions, null, 2);
      trigSection.appendChild(trigPre);
      $eventDetailBody.appendChild(trigSection);
    }

    if (data.target) {
      var tgtSection = document.createElement('div');
      tgtSection.className = 'detail-section';
      var tgtTitle = document.createElement('span');
      tgtTitle.className = 'detail-section-title';
      tgtTitle.textContent = I18n.t('events.relatedTarget');
      tgtSection.appendChild(tgtTitle);
      var tgtRows = [
        { label: 'ID', value: data.target.id || data.target.trackId || '-' },
        { label: I18n.t('events.classLabel'), value: data.target.clsName || data.target.className || '-' },
        { label: I18n.t('events.confidence'), value: data.target.conf !== undefined ? (data.target.conf * 100).toFixed(1) + '%' : '-' },
      ];
      for (var t = 0; t < tgtRows.length; t++) {
        var tgtRow = document.createElement('div');
        tgtRow.className = 'detail-row';
        var tgtLabel = document.createElement('span');
        tgtLabel.className = 'detail-label';
        tgtLabel.textContent = tgtRows[t].label;
        var tgtValue = document.createElement('span');
        tgtValue.className = 'detail-value';
        tgtValue.textContent = tgtRows[t].value;
        tgtRow.appendChild(tgtLabel);
        tgtRow.appendChild(tgtValue);
        tgtSection.appendChild(tgtRow);
      }
      $eventDetailBody.appendChild(tgtSection);
    }

    if (ev.data) {
      var section = document.createElement('div');
      section.className = 'detail-section';
      var title = document.createElement('span');
      title.className = 'detail-section-title';
      title.textContent = I18n.t('events.rawData');
      section.appendChild(title);
      var pre = document.createElement('pre');
      pre.className = 'detail-json';
      pre.textContent = JSON.stringify(ev.data, null, 2);
      section.appendChild(pre);
      $eventDetailBody.appendChild(section);
    }
  }
  App.showEventDetail = showEventDetail;

  // ─── 目标列表 ──────────────────────────────────────────

  var TARGET_LIST_THROTTLE = 2000;

  function updateTargetList(channelId, data) {
    if (!data.objects || data.objects.length === 0) return;

    var now = Date.now();
    if (now - App.state.lastTargetListUpdate < TARGET_LIST_THROTTLE) return;
    App.state.lastTargetListUpdate = now;

    var existingIds = new Set();
    var items = $targetList.querySelectorAll('.target-item');
    items.forEach(function(item) { existingIds.add(item.dataset.trackId); });

    for (var i = 0; i < data.objects.slice(0, 10).length; i++) {
      var obj = data.objects[i];
      var trackId = channelId + '-' + obj.id;
      if (existingIds.has(trackId)) continue;

      var item = document.createElement('div');
      item.className = 'target-item';
      item.dataset.trackId = trackId;

      var idSpan = document.createElement('span');
      idSpan.className = 'target-id';
      idSpan.textContent = '#' + obj.id;
      var clsSpan = document.createElement('span');
      clsSpan.className = 'target-class';
      clsSpan.textContent = obj.clsName || 'person';
      var confSpan = document.createElement('span');
      confSpan.className = 'target-conf';
      confSpan.textContent = (obj.conf * 100).toFixed(0) + '%';
      var statusSpan = document.createElement('span');
      statusSpan.className = 'target-status ' + (obj.isLive ? 'live' : 'scan');
      statusSpan.textContent = obj.isLive ? I18n.t('stats.liveTargets') : I18n.t('stats.scanning');

      item.appendChild(idSpan);
      item.appendChild(clsSpan);
      item.appendChild(confSpan);
      item.appendChild(statusSpan);

      var noDataEl = $targetList.querySelector('.no-data');
      if (noDataEl) {
        Utils.clearElement($targetList);
      }
      $targetList.insertBefore(item, $targetList.firstChild);

      if ($targetList.children.length > 20) {
        $targetList.removeChild($targetList.lastChild);
      }
    }
  }
  App.updateTargetList = updateTargetList;

  // ─── 事件列表滚动检测 ──────────────────────────────────

  $eventList.addEventListener('scroll', function() {
    var atTop = $eventList.scrollTop <= 5;
    if (!atTop && !App.state.isUserScrolling) {
      App.state.isUserScrolling = true;
    } else if (atTop && App.state.isUserScrolling) {
      App.state.isUserScrolling = false;
      _flushPending();
    }
  });

})(window);
