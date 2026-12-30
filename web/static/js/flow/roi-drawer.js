var ROIDrawer = (function() {
    var _modal = null;
    var _canvas = null;
    var _ctx = null;
    var _loadingEl = null;
    var _hintEl = null;
    var _pointCountEl = null;
    var _finishBtn = null;

    var _points = [];
    var _isLineMode = false;
    var _channelId = null;
    var _frameWidth = 0;
    var _frameHeight = 0;
    var _bgImage = null;
    var _onComplete = null;
    var _clickTimer = null;

    function init() {
        _modal = document.getElementById('roi-drawer-modal');
        _canvas = document.getElementById('roi-drawer-canvas');
        _ctx = _canvas.getContext('2d');
        _loadingEl = document.getElementById('roi-drawer-loading');
        _hintEl = document.getElementById('roi-drawer-hint');
        _pointCountEl = document.getElementById('roi-drawer-point-count');
        _finishBtn = document.getElementById('btn-roi-finish');

        document.getElementById('btn-close-roi-drawer').addEventListener('click', close);
        _modal.querySelector('.modal-overlay').addEventListener('click', close);
        document.getElementById('btn-roi-undo').addEventListener('click', undoPoint);
        document.getElementById('btn-roi-clear').addEventListener('click', clearPoints);
        _finishBtn.addEventListener('click', finishDrawing);

        _canvas.addEventListener('click', onCanvasClick);
        _canvas.addEventListener('dblclick', onCanvasDblClick);
        _canvas.addEventListener('mousemove', onCanvasMouseMove);

        document.addEventListener('keydown', function(e) {
            if (!_modal || _modal.classList.contains('hidden')) return;
            if (e.key === 'Escape') close();
            if (e.key === 'z' && (e.ctrlKey || e.metaKey)) { e.preventDefault(); undoPoint(); }
        });
    }

    function open(channelId, options) {
        if (!_modal) init();

        _channelId = channelId;
        _isLineMode = !!(options && options.isLineMode);
        _onComplete = options && options.onComplete;
        _points = [];
        _bgImage = null;

        var titleEl = document.getElementById('roi-drawer-title');
        if (titleEl) {
            titleEl.textContent = _isLineMode ? I18n.t('roi.drawLine') : I18n.t('roi.drawZone');
        }
        if (_hintEl) {
            _hintEl.textContent = _isLineMode ? I18n.t('roi.lineHint') : I18n.t('roi.zoneHint');
        }

        _loadingEl.classList.remove('hidden');
        _modal.classList.remove('hidden');

        updateUI();
        loadSnapshot();
    }

    function close() {
        if (_modal) _modal.classList.add('hidden');
        _points = [];
        _bgImage = null;
        _onComplete = null;
    }

    function loadSnapshot() {
        if (!_channelId) {
            _loadingEl.classList.add('hidden');
            drawEmptyCanvas();
            return;
        }

        var img = new Image();
        img.crossOrigin = 'anonymous';
        img.onload = function() {
            _bgImage = img;
            _frameWidth = parseInt(img.naturalWidth) || 960;
            _frameHeight = parseInt(img.naturalHeight) || 540;

            _canvas.width = _frameWidth;
            _canvas.height = _frameHeight;

            _loadingEl.classList.add('hidden');
            redraw();
        };
        img.onerror = function() {
            _loadingEl.classList.add('hidden');
            drawEmptyCanvas();
        };

        var ts = Date.now();
        img.src = '/api/v1/channels/' + encodeURIComponent(_channelId) + '/snapshot?t=' + ts;
    }

    function drawEmptyCanvas() {
        _canvas.width = 960;
        _canvas.height = 540;
        _frameWidth = 960;
        _frameHeight = 540;

        _ctx.fillStyle = '#1a1a2e';
        _ctx.fillRect(0, 0, 960, 540);

        _ctx.fillStyle = '#4b5563';
        _ctx.font = '14px sans-serif';
        _ctx.textAlign = 'center';
        _ctx.fillText(I18n.t('roi.noVideoFrame'), 480, 270);
    }

    function getCanvasCoords(e) {
        var rect = _canvas.getBoundingClientRect();
        var scaleX = _canvas.width / rect.width;
        var scaleY = _canvas.height / rect.height;
        return {
            x: (e.clientX - rect.left) * scaleX,
            y: (e.clientY - rect.top) * scaleY
        };
    }

    function onCanvasClick(e) {
        if (_clickTimer) {
            clearTimeout(_clickTimer);
            _clickTimer = null;
            return;
        }

        _clickTimer = setTimeout(function() {
            _clickTimer = null;
            var coords = getCanvasCoords(e);

            if (_isLineMode && _points.length >= 2) {
                _points = [_points[_points.length - 1]];
            }

            _points.push([coords.x / _frameWidth, coords.y / _frameHeight]);
            updateUI();
            redraw();
        }, 200);
    }

    function onCanvasDblClick(e) {
        if (_clickTimer) {
            clearTimeout(_clickTimer);
            _clickTimer = null;
        }

        if (!_isLineMode && _points.length >= 3) {
            finishDrawing();
        }
    }

    function onCanvasMouseMove(e) {
        if (_points.length === 0) return;

        var coords = getCanvasCoords(e);
        redraw();

        var lastPt = _points[_points.length - 1];
        var x = lastPt[0] * _frameWidth;
        var y = lastPt[1] * _frameHeight;

        _ctx.beginPath();
        _ctx.moveTo(x, y);
        _ctx.lineTo(coords.x, coords.y);
        _ctx.strokeStyle = 'rgba(0, 255, 128, 0.5)';
        _ctx.lineWidth = 2;
        _ctx.setLineDash([6, 4]);
        _ctx.stroke();
        _ctx.setLineDash([]);

        if (!_isLineMode && _points.length >= 3) {
            var firstPt = _points[0];
            _ctx.beginPath();
            _ctx.moveTo(coords.x, coords.y);
            _ctx.lineTo(firstPt[0] * _frameWidth, firstPt[1] * _frameHeight);
            _ctx.strokeStyle = 'rgba(0, 255, 128, 0.3)';
            _ctx.lineWidth = 1;
            _ctx.setLineDash([4, 4]);
            _ctx.stroke();
            _ctx.setLineDash([]);
        }
    }

    function redraw() {
        _ctx.clearRect(0, 0, _canvas.width, _canvas.height);

        if (_bgImage) {
            _ctx.drawImage(_bgImage, 0, 0, _canvas.width, _canvas.height);
            _ctx.fillStyle = 'rgba(0, 0, 0, 0.15)';
            _ctx.fillRect(0, 0, _canvas.width, _canvas.height);
        }

        if (_points.length === 0) return;

        var color = _isLineMode ? '#f59e0b' : '#00ff80';
        var fillColor = _isLineMode ? 'rgba(245, 158, 11, 0.1)' : 'rgba(0, 255, 128, 0.15)';

        if (_isLineMode) {
            if (_points.length >= 2) {
                _ctx.beginPath();
                _ctx.moveTo(_points[0][0] * _frameWidth, _points[0][1] * _frameHeight);
                _ctx.lineTo(_points[1][0] * _frameWidth, _points[1][1] * _frameHeight);
                _ctx.strokeStyle = color;
                _ctx.lineWidth = 3;
                _ctx.stroke();

                var dx = (_points[1][0] - _points[0][0]) * _frameWidth;
                var dy = (_points[1][1] - _points[0][1]) * _frameHeight;
                var angle = Math.atan2(dy, dx);
                var midX = ((_points[0][0] + _points[1][0]) / 2) * _frameWidth;
                var midY = ((_points[0][1] + _points[1][1]) / 2) * _frameHeight;

                _ctx.save();
                _ctx.translate(midX, midY);
                _ctx.rotate(angle);
                _ctx.beginPath();
                _ctx.moveTo(8, 0);
                _ctx.lineTo(-4, -5);
                _ctx.lineTo(-4, 5);
                _ctx.closePath();
                _ctx.fillStyle = color;
                _ctx.fill();
                _ctx.restore();
            }
        } else {
            if (_points.length >= 3) {
                _ctx.beginPath();
                _ctx.moveTo(_points[0][0] * _frameWidth, _points[0][1] * _frameHeight);
                for (var i = 1; i < _points.length; i++) {
                    _ctx.lineTo(_points[i][0] * _frameWidth, _points[i][1] * _frameHeight);
                }
                _ctx.closePath();
                _ctx.fillStyle = fillColor;
                _ctx.fill();
                _ctx.strokeStyle = color;
                _ctx.lineWidth = 2;
                _ctx.stroke();
            }

            if (_points.length >= 2) {
                _ctx.beginPath();
                _ctx.moveTo(_points[0][0] * _frameWidth, _points[0][1] * _frameHeight);
                for (var j = 1; j < _points.length; j++) {
                    _ctx.lineTo(_points[j][0] * _frameWidth, _points[j][1] * _frameHeight);
                }
                _ctx.strokeStyle = color;
                _ctx.lineWidth = 2;
                _ctx.stroke();
            }
        }

        _points.forEach(function(pt, idx) {
            var px = pt[0] * _frameWidth;
            var py = pt[1] * _frameHeight;

            _ctx.beginPath();
            _ctx.arc(px, py, 5, 0, Math.PI * 2);
            _ctx.fillStyle = idx === 0 ? '#fff' : color;
            _ctx.fill();
            _ctx.strokeStyle = '#000';
            _ctx.lineWidth = 1.5;
            _ctx.stroke();

            if (idx === 0 && !_isLineMode) {
                _ctx.font = '10px sans-serif';
                _ctx.fillStyle = '#fff';
                _ctx.textAlign = 'left';
                _ctx.fillText(I18n.t('roi.startPoint'), px + 8, py + 4);
            }
        });
    }

    function undoPoint() {
        if (_points.length > 0) {
            _points.pop();
            updateUI();
            redraw();
        }
    }

    function clearPoints() {
        _points = [];
        updateUI();
        redraw();
    }

    function updateUI() {
        if (_pointCountEl) {
            _pointCountEl.textContent = _points.length + ' ' + I18n.t('roi.points');
        }
        if (_finishBtn) {
            var minPts = _isLineMode ? 2 : 3;
            _finishBtn.disabled = _points.length < minPts;
        }
    }

    function finishDrawing() {
        var minPts = _isLineMode ? 2 : 3;
        if (_points.length < minPts) return;

        var roiId = (_isLineMode ? 'line_' : 'zone_') + Date.now();
        var defaultNames = {
            zone: I18n.t('roi.zonePrefix') + '_' + Date.now().toString().slice(-4),
            line: I18n.t('roi.linePrefix') + '_' + Date.now().toString().slice(-4)
        };
        var name = prompt(I18n.t('roi.enterName') + ':', _isLineMode ? defaultNames.line : defaultNames.zone);
        if (!name) return;

        var roi = {
            id: roiId,
            name: name,
            points: _points.slice(),
            rule: _isLineMode ? 'crossing' : 'intrusion',
            config: {},
            isLine: _isLineMode
        };

        // M36: 使用 window.channels（app.js 挂载的 channelTiles Map），不再裸引用 channels
        if (_channelId && typeof window.channels !== 'undefined' && window.channels.get) {
            var ch = window.channels.get(_channelId);
            if (ch) {
                ch.savedPolygons.push(roi);
                syncROIToBackend(_channelId);
            }
        }

        if (typeof FlowEditor !== 'undefined' && FlowEditor.loadROIForPanel) {
            FlowEditor.loadROIForPanel(_channelId);
        }

        if (_onComplete) {
            _onComplete(roi);
        }

        close();
    }

    function syncROIToBackend(channelId) {
        // M36: 此前 typeof channels === 'undefined' 永真导致函数体永不执行；
        // 现改用 window.channels，app.js 已挂载 channelTiles Map，函数可正常工作。
        if (typeof window.channels === 'undefined' || !window.channels.get) return;
        var ch = window.channels.get(channelId);
        if (!ch) return;
        // Use the new quick-roi API (same as raven-console)
        var unsynced = (ch.savedPolygons || []).filter(function(p) { return !p._synced; });
        if (unsynced.length === 0) return;

        var presetMap = {
            'intrusion': 'intrusion',
            'stay': 'dwell',
            'loitering': 'dwell',
            'dwell': 'dwell',
            'exclusion': 'exclusion',
            'blacklist': 'exclusion',
            'BL': 'exclusion',
            'count': 'intrusion',
            'crossing': 'cross_line',
            'cross_line': 'cross_line',
            'dsl_line': 'cross_line',
        };

        var promises = unsynced.map(function(p) {
            var roiType = p.isLine ? 'line' : (p.rule === 'exclusion' || p.rule === 'blacklist' || p.rule === 'BL' ? 'exclusion' : 'polygon');
            var preset = presetMap[p.rule] || 'intrusion';
            var dwellSec = 0;
            if (p.config && p.config.duration) dwellSec = Math.round(p.config.duration);
            if (p.config && p.config.dwell_sec) dwellSec = p.config.dwell_sec;
            var points = (p.points || []).map(function(pt) {
                return { x: pt[0], y: pt[1] };
            });
            return Auth.authFetch('/api/v1/scenarios/quick-roi/' + channelId, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({
                    id: p.id,
                    name: p.name,
                    type: roiType,
                    points: points,
                    dwell_sec: dwellSec,
                    preset: preset,
                }),
            }).then(function(r) {
                if (!r.ok) return r.text().then(function(t) { throw new Error(t); });
                return r.json();
            }).then(function() {
                p._synced = true;
                p.rule = preset;
            });
        });

        Promise.all(promises).catch(function(e) { console.error('[ROIDrawer] sync failed:', e); });
    }

    return {
        init: init,
        open: open,
        close: close
    };
})();

// Expose to App namespace
window.App = window.App || {};
window.App.ROIDrawer = ROIDrawer;