// checkup_shell.js — 「体检中心」壳层：hash 路由(#checkup/<view>)、API 封装、状态徽标/健康度等共享组件、
// 1s 轮询体检进度与证据展开交互。子视图模块(checkup_overview.js / checkup_probe.js / ...)挂 window 渲染函数。
(function () {
  'use strict';

  var CHECKUP_VIEWS = ['overview', 'probe', 'reconcile', 'invariant', 'history', 'cases'];
  var CHECKUP_VIEW_TITLES = {
    overview: '总览',
    probe: '接口探测',
    reconcile: '三方对账',
    invariant: '业务不变量',
    history: '回归对比',
    cases: '场景用例'
  };
  var CHECKUP_CAT_LABELS = {
    flaky: '抖动',
    lag: '索引滞后',
    precision: '精度差异',
    missing: '缺失',
    dirty: '脏数据',
    blind: '盲区',
    api_error: '接口错误',
    upstream: '上游异常',
    invariant: '不变量',
    config: '配置漂移',
    observed: '观察项',
    case: '用例'
  };

  var checkupState = {
    inited: false,
    seq: 0,
    route: 'overview',
    run: null,
    pollTimer: null,
    pollRunId: '',
    activeMeta: null
  };

  // ---------------- 纯格式化函数 ----------------

  function checkupEsc(s) {
    if (s === null || s === undefined) return '';
    return String(s)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;')
      .replace(/'/g, '&#39;');
  }

  function checkupPad2(n) {
    return n < 10 ? '0' + n : '' + n;
  }

  // 毫秒时间戳 → 本地 'YYYY-MM-DD HH:mm:ss'；空值 → '—'
  function checkupFmtTime(ms) {
    if (!ms) return '—';
    var d = new Date(Number(ms));
    if (isNaN(d.getTime())) return '—';
    return d.getFullYear() + '-' + checkupPad2(d.getMonth() + 1) + '-' + checkupPad2(d.getDate()) +
      ' ' + checkupPad2(d.getHours()) + ':' + checkupPad2(d.getMinutes()) + ':' + checkupPad2(d.getSeconds());
  }

  // 耗时毫秒 → '850ms' / '1.2s' / '2m 5s'
  function checkupFmtMs(ms) {
    var n = Number(ms);
    if (!isFinite(n) || n < 0) return '—';
    if (n < 1000) return Math.round(n) + 'ms';
    if (n < 60000) return (n / 1000).toFixed(1) + 's';
    var m = Math.floor(n / 60000);
    var s = Math.round((n % 60000) / 1000);
    return m + 'm ' + s + 's';
  }

  // 健康度：round(100 * (pass + 0.5*warn) / max(1, pass+warn+fail))；skip/blind 不计分母
  function checkupHealthScore(summary) {
    if (!summary) return 0;
    var p = Number(summary.pass) || 0;
    var w = Number(summary.warn) || 0;
    var f = Number(summary.fail) || 0;
    var denom = Math.max(1, p + w + f);
    return Math.round(100 * (p + 0.5 * w) / denom);
  }

  function checkupScoreClass(score) {
    if (score >= 90) return 'ck-s-ok';
    if (score >= 70) return 'ck-s-warn';
    return 'ck-s-bad';
  }

  // '#checkup/probe' → 'probe'；空子路由 → 'overview'；未知 → ''
  function checkupParseRoute(hash) {
    var h = String(hash === null || hash === undefined ? '' : hash);
    if (h.indexOf('#checkup/') !== 0) return null;
    var v = h.slice('#checkup/'.length).split('?')[0];
    if (!v) return 'overview';
    return CHECKUP_VIEWS.indexOf(v) >= 0 ? v : '';
  }

  function checkupStatusLabel(status) {
    var map = { pass: '通过', warn: '警告', fail: '失败', skip: '跳过', blind: '盲区', running: '运行中', done: '完成', interrupted: '中断' };
    return map[status] || status || '—';
  }

  // 状态徽标（按 item.category==='blind' 优先显示盲区）
  function checkupItemBadgeHtml(it) {
    if (it && it.category === 'blind') {
      return '<span class="ck-badge ck-b-blind">盲区</span>';
    }
    var st = it && it.status;
    var cls = { pass: 'ck-b-pass', warn: 'ck-b-warn', fail: 'ck-b-fail', skip: 'ck-b-skip' }[st] || 'ck-b-skip';
    return '<span class="ck-badge ' + cls + '">' + checkupEsc(checkupStatusLabel(st)) + '</span>';
  }

  function checkupRunBadgeHtml(status) {
    var cls = { running: 'ck-b-run', done: 'ck-b-pass', interrupted: 'ck-b-fail' }[status] || 'ck-b-skip';
    return '<span class="ck-badge ' + cls + '">' + checkupEsc(checkupStatusLabel(status)) + '</span>';
  }

  function checkupCatLabel(cat) {
    if (!cat) return '—';
    return CHECKUP_CAT_LABELS[cat] || cat;
  }

  // 扁平化 run.layersData → [{layer, title, item}]
  function checkupCollectItems(run) {
    var out = [];
    if (!run || !run.layersData) return out;
    for (var i = 0; i < run.layersData.length; i++) {
      var L = run.layersData[i] || {};
      var items = L.items || [];
      for (var j = 0; j < items.length; j++) {
        out.push({ layer: L.layer, layerTitle: L.title, item: items[j] });
      }
    }
    return out;
  }

  function checkupEvidenceRowHtml(ev, colSpan) {
    var json;
    try {
      json = JSON.stringify(ev || {}, null, 2);
    } catch (e) {
      json = String(ev);
    }
    return '<tr class="ck-ev-row" style="display:none"><td colspan="' + (colSpan || 6) + '"><pre class="ck-pre">' +
      checkupEsc(json) + '</pre></td></tr>';
  }

  // ---------------- API 封装 ----------------

  function checkupApi(path, opt) {
    opt = opt || {};
    var url = '/api/checkup' + path;
    var p = (typeof apiFetch === 'function') ? apiFetch(url, opt) : fetch(url, opt);
    return p.then(function (r) {
      return r.json().catch(function () { return {}; }).then(function (body) {
        if (!r.ok || (body && body.success === false)) {
          var err = new Error((body && body.message) || ('HTTP ' + r.status));
          err.body = body;
          err.status = r.status;
          throw err;
        }
        return body;
      });
    });
  }

  // ---------------- 运行中状态 ----------------

  function checkupSetRunning(meta) {
    checkupState.activeMeta = meta || null;
    var b = document.getElementById('ckRunningBanner');
    if (!b || typeof document === 'undefined') return;
    if (!meta) {
      b.style.display = 'none';
      b.innerHTML = '';
      return;
    }
    b.style.display = '';
    var layers = (meta.layers || []).join(',');
    b.innerHTML = '<span class="ck-spin"></span><span>体检运行中… ' +
      (meta.mode ? '模式 ' + checkupEsc(meta.mode) + ' · ' : '') +
      (layers ? '层 ' + checkupEsc(layers) + ' · ' : '') +
      '开始于 ' + checkupEsc(checkupFmtTime(meta.startedAt)) + '</span>';
  }

  function checkupStopPoll() {
    if (checkupState.pollTimer) {
      clearTimeout(checkupState.pollTimer);
      checkupState.pollTimer = null;
    }
    checkupState.pollRunId = '';
  }

  // 每 1s 轮询 /api/checkup/status/:id 直到 done/interrupted，然后刷新当前子视图
  function checkupStartPoll(runId) {
    if (!runId) return;
    if (checkupState.pollRunId === runId && checkupState.pollTimer) return;
    checkupStopPoll();
    checkupState.pollRunId = runId;
    function tick() {
      if (checkupState.pollRunId !== runId) return;
      checkupApi('/status/' + encodeURIComponent(runId)).then(function (body) {
        if (checkupState.pollRunId !== runId) return;
        var data = (body && body.data) || {};
        if (data.status === 'running') {
          checkupSetRunning(data);
          checkupState.pollTimer = setTimeout(tick, 1000);
          return;
        }
        checkupStopPoll();
        checkupSetRunning(null);
        if (typeof showToast === 'function') showToast('体检完成', 'success');
        checkupRoute();
      }).catch(function () {
        if (checkupState.pollRunId !== runId) return;
        checkupState.pollTimer = setTimeout(tick, 1500);
      });
    }
    tick();
  }

  function checkupLoadLatest(seq) {
    return checkupApi('/latest').then(function (body) {
      var run = (body && body.data && body.data.run) || null;
      if (seq === checkupState.seq) {
        checkupState.run = run;
        checkupRenderRailLast(run);
        if (run && run.status === 'running' && !checkupState.pollTimer) {
          checkupStartPoll(run.id);
        }
      }
      return run;
    });
  }

  function checkupRenderRail() {
    if (typeof document === 'undefined') return;
    document.querySelectorAll('#checkupRail [data-cknav]').forEach(function (btn) {
      btn.classList.toggle('active', btn.getAttribute('data-cknav') === checkupState.route);
    });
  }

  function checkupRenderRailLast(run) {
    if (typeof document === 'undefined') return;
    var n = document.getElementById('checkupRailLast');
    if (!n) return;
    if (!run) {
      n.textContent = '尚未体检';
      return;
    }
    if (run.status === 'running') {
      n.textContent = '体检运行中…';
      return;
    }
    var s = run.summary || {};
    n.textContent = '得分 ' + checkupHealthScore(s) + ' · 通过 ' + (s.pass || 0) + ' / 警告 ' + (s.warn || 0) + ' / 失败 ' + (s.fail || 0);
  }

  // ---------------- 路由 ----------------

  function checkupGo(view) {
    var v = CHECKUP_VIEWS.indexOf(view) >= 0 ? view : 'overview';
    var h = '#checkup/' + v;
    if (typeof location === 'undefined') return;
    if (location.hash === h) {
      if (typeof state !== 'undefined' && state && state.currentView && state.currentView !== 'checkup' && typeof switchView === 'function') {
        switchView('checkup');
      } else {
        checkupRoute();
      }
      return;
    }
    location.hash = h;
  }

  function checkupRoute() {
    if (typeof document === 'undefined') return;
    var hash = (typeof location !== 'undefined') ? location.hash : '';
    var r = checkupParseRoute(hash);
    var view = r || 'overview';
    checkupState.route = view;
    var seq = ++checkupState.seq;
    checkupRenderRail();
    var viewEl = document.getElementById('checkupView');
    if (!viewEl) return;
    var main = document.getElementById('checkupMain');
    if (main) main.scrollTop = 0;
    var dispatch = {
      overview: 'checkupRenderOverview',
      probe: 'checkupRenderProbe',
      reconcile: 'checkupRenderReconcile',
      invariant: 'checkupRenderInvariant',
      history: 'checkupRenderHistory',
      cases: 'checkupRenderCases'
    };
    var fn = window[dispatch[view] || 'checkupRenderOverview'];
    if (typeof fn !== 'function') {
      viewEl.innerHTML = '<div class="ck-card ck-placeholder"><h3>' + checkupEsc(CHECKUP_VIEW_TITLES[view] || view) +
        '</h3><p class="muted">该子视图模块尚未加载。</p></div>';
      return;
    }
    try {
      fn(view, seq);
    } catch (e) {
      viewEl.innerHTML = '<div class="ck-card"><p class="ck-err">渲染失败: ' + checkupEsc((e && e.message) || e) + '</p></div>';
    }
  }

  function checkupEnter() {
    if (typeof location === 'undefined') return;
    if (location.hash.indexOf('#checkup') !== 0) {
      location.hash = '#checkup/overview';
      return;
    }
    checkupRoute();
  }

  // ---------------- 初始化 ----------------

  function checkupInit() {
    if (checkupState.inited || typeof document === 'undefined') return;
    checkupState.inited = true;

    var rail = document.getElementById('checkupRail');
    if (rail) {
      rail.addEventListener('click', function (ev) {
        var nav = ev.target && ev.target.closest ? ev.target.closest('[data-cknav]') : null;
        if (nav) checkupGo(nav.getAttribute('data-cknav'));
      });
    }

    // 证据展开：点击 .ck-ev-toggle 切换同一 item 后紧跟的 .ck-ev-row
    document.addEventListener('click', function (ev) {
      var t = ev.target;
      if (!t || !t.closest) return;
      var btn = t.closest('.ck-ev-toggle');
      if (!btn) return;
      ev.preventDefault();
      var host = btn.closest('.ck-item');
      if (!host) return;
      var evRow = host.nextElementSibling;
      if (!evRow || !evRow.classList || !evRow.classList.contains('ck-ev-row')) {
        // overview 的 div 列表：证据块在 item 内部
        var inner = host.querySelector('.ck-ev-row');
        if (!inner) return;
        evRow = inner;
      }
      var open = evRow.style.display !== 'none';
      evRow.style.display = open ? 'none' : '';
      btn.classList.toggle('open', !open);
    });

    window.addEventListener('hashchange', function () {
      if (location.hash.indexOf('#checkup') !== 0) return;
      if (typeof state !== 'undefined' && state && state.currentView && state.currentView !== 'checkup') {
        if (typeof switchView === 'function') switchView('checkup');
        return;
      }
      checkupRoute();
    });

    if (location.hash.indexOf('#checkup') === 0) {
      if (typeof switchView === 'function') switchView('checkup');
    }
  }

  // 对外暴露
  window.checkupState = checkupState;
  window.checkupEsc = checkupEsc;
  window.checkupFmtTime = checkupFmtTime;
  window.checkupFmtMs = checkupFmtMs;
  window.checkupHealthScore = checkupHealthScore;
  window.checkupScoreClass = checkupScoreClass;
  window.checkupParseRoute = checkupParseRoute;
  window.checkupStatusLabel = checkupStatusLabel;
  window.checkupItemBadgeHtml = checkupItemBadgeHtml;
  window.checkupRunBadgeHtml = checkupRunBadgeHtml;
  window.checkupCatLabel = checkupCatLabel;
  window.checkupCollectItems = checkupCollectItems;
  window.checkupEvidenceRowHtml = checkupEvidenceRowHtml;
  window.checkupApi = checkupApi;
  window.checkupGo = checkupGo;
  window.checkupRoute = checkupRoute;
  window.checkupEnter = checkupEnter;
  window.checkupStartPoll = checkupStartPoll;
  window.checkupStopPoll = checkupStopPoll;
  window.checkupSetRunning = checkupSetRunning;
  window.checkupLoadLatest = checkupLoadLatest;
  window.checkupRenderRailLast = checkupRenderRailLast;
  window.checkupInit = checkupInit;
  window.CHECKUP_VIEW_TITLES = CHECKUP_VIEW_TITLES;

  if (typeof document !== 'undefined') {
    if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', checkupInit);
    else checkupInit();
  }
})();