// checkup_overview.js — 体检中心 · 总览子视图：健康度分、最近体检概况、各层计数、当前问题列表、
// 「一键体检」与「定时设置」弹窗。
(function () {
  'use strict';

  function checkupOverviewHeadHtml() {
    return '<div class="ck-head">' +
      '<div><h2>体检中心</h2><p class="ck-sub">六层体检：L0 环境 / L1 接口 / L2 三方对账 / L3 业务不变量 / L4 时间维回归 / L5 场景用例</p></div>' +
      '<div class="ck-actions">' +
      '<button class="btn btn-primary" id="ckRunBtn" type="button">一键体检</button>' +
      '<button class="btn btn-ghost" id="ckScheduleBtn" type="button">定时设置</button>' +
      '</div></div>' +
      '<div id="ckRunningBanner" class="ck-banner" style="display:none"></div>';
  }

  function checkupTargetBrief(tg) {
    if (!tg) return '';
    var addr = tg.address || tg.label || '';
    if (!addr) return '';
    if (addr.length > 18) addr = addr.slice(0, 8) + '…' + addr.slice(-6);
    return (tg.kind ? tg.kind + ' ' : '') + addr;
  }

  function checkupOverviewBodyHtml(run) {
    if (!run) {
      return '<div class="ck-empty ck-empty-lg"><h3>尚无体检记录</h3><p>点击右上角「一键体检」开始。默认只读模式，不写链、不动任何账户。</p></div>';
    }
    if (run.status === 'running') {
      return '<div class="ck-empty ck-empty-lg"><h3>体检运行中…</h3><p>开始于 ' + checkupEsc(checkupFmtTime(run.startedAt)) +
        ' · 层 ' + checkupEsc((run.layers || []).join(', ')) + ' · 模式 ' + checkupEsc(run.mode || 'readonly') + '</p></div>';
    }
    var s = run.summary || {};
    var score = checkupHealthScore(s);
    var scoreCls = checkupScoreClass(score);
    var ch = run.chainHead || {};
    var headText = (ch.height !== undefined && ch.height !== null)
      ? ('高度 ' + checkupEsc(ch.height) + (ch.chainId ? ' · chainId ' + checkupEsc(ch.chainId) : ''))
      : '—';

    var html = '';
    html += '<div class="ck-cards">';
    html += '<div class="ck-card ck-score-card"><div class="ck-score-num ' + scoreCls + '">' + score + '</div>' +
      '<div class="ck-score-label">健康度</div>' +
      '<div class="ck-score-hint muted">round(100 × (通过 + 0.5×警告) ÷ (通过+警告+失败))，跳过/盲区不计分母</div></div>';

    html += '<div class="ck-card"><div class="ck-card-title">检查项计数</div><div class="ck-count-grid">' +
      '<div class="ck-count ck-c-pass"><b>' + (s.pass || 0) + '</b><span>通过</span></div>' +
      '<div class="ck-count ck-c-warn"><b>' + (s.warn || 0) + '</b><span>警告</span></div>' +
      '<div class="ck-count ck-c-fail"><b>' + (s.fail || 0) + '</b><span>失败</span></div>' +
      '<div class="ck-count ck-c-skip"><b>' + (s.skip || 0) + '</b><span>跳过</span></div>' +
      '<div class="ck-count ck-c-blind"><b>' + (s.blind || 0) + '</b><span>盲区</span></div>' +
      '<div class="ck-count"><b>' + (s.total || 0) + '</b><span>总计</span></div>' +
      '</div></div>';

    html += '<div class="ck-card"><div class="ck-card-title">最近一次体检</div><div class="ck-kv">' +
      '<div><span>时间</span><b>' + checkupEsc(checkupFmtTime(run.finishedAt || run.startedAt)) + '</b></div>' +
      '<div><span>耗时</span><b>' + checkupEsc(checkupFmtMs(run.durationMs)) + '</b></div>' +
      '<div><span>触发</span><b>' + (run.trigger === 'schedule' ? '定时' : '手动') + ' · ' + (run.mode === 'write' ? '写模式' : '只读') + '</b></div>' +
      '<div><span>网络</span><b>' + checkupEsc(run.network || '当前默认') + '</b></div>' +
      '<div><span>链头</span><b>' + headText + '</b></div>' +
      '</div></div>';
    html += '</div>';

    // 各层概览
    var byLayer = s.byLayer || {};
    var layerKeys = Object.keys(byLayer).sort();
    if (layerKeys.length) {
      html += '<div class="ck-section"><h3>各层概览</h3><table class="ck-table"><thead><tr>' +
        '<th>层</th><th class="ck-num">通过</th><th class="ck-num">警告</th><th class="ck-num">失败</th><th class="ck-num">跳过</th><th class="ck-num">盲区</th></tr></thead><tbody>';
      layerKeys.forEach(function (k) {
        var c = byLayer[k] || {};
        var titles = (run.layersData || []).filter(function (L) { return L.layer === k; }).map(function (L) { return L.title; });
        html += '<tr><td><span class="ck-code">' + checkupEsc(k) + '</span> <span class="muted">' + checkupEsc(titles[0] || '') + '</span></td>' +
          '<td class="ck-num ck-t-pass">' + (c.pass || 0) + '</td>' +
          '<td class="ck-num ck-t-warn">' + (c.warn || 0) + '</td>' +
          '<td class="ck-num ck-t-fail">' + (c.fail || 0) + '</td>' +
          '<td class="ck-num">' + (c.skip || 0) + '</td>' +
          '<td class="ck-num">' + (c.blind || 0) + '</td></tr>';
      });
      html += '</tbody></table></div>';
    }

    // 当前问题（fail + 非盲区 warn），fail 在前
    var all = checkupCollectItems(run);
    var issues = all.filter(function (x) {
      var it = x.item || {};
      return it.status === 'fail' || (it.status === 'warn' && it.category !== 'blind');
    });
    issues.sort(function (a, b) {
      var sa = a.item.status === 'fail' ? 0 : 1;
      var sb = b.item.status === 'fail' ? 0 : 1;
      return sa - sb;
    });
    html += '<div class="ck-section"><h3>当前问题 <span class="ck-count-pill">' + issues.length + '</span></h3>';
    if (!issues.length) {
      html += '<div class="ck-empty">没有失败或警告项。</div>';
    } else {
      html += '<div class="ck-issues">';
      issues.forEach(function (x) {
        var it = x.item || {};
        var brief = checkupTargetBrief(it.target);
        html += '<div class="ck-item ck-issue">' +
          '<div class="ck-issue-head">' +
          checkupItemBadgeHtml(it) +
          '<span class="ck-code">' + checkupEsc(x.layer || it.layer || '') + '</span>' +
          (it.category ? '<span class="ck-cat ck-cat-' + checkupEsc(it.category) + '">' + checkupEsc(checkupCatLabel(it.category)) + '</span>' : '') +
          '<span class="ck-issue-title">' + checkupEsc(it.title || it.id || '') + '</span>' +
          (brief ? '<span class="ck-issue-target muted">' + checkupEsc(brief) + '</span>' : '') +
          '<button class="ck-ev-toggle btn btn-ghost btn-sm" type="button">证据</button>' +
          '</div>' +
          '<div class="ck-issue-conclusion">' + checkupEsc(it.conclusion || '') + '</div>' +
          '<div class="ck-ev-row" style="display:none"><pre class="ck-pre">' + checkupEsc(JSON.stringify({ id: it.id, target: it.target || null, evidence: it.evidence || {} }, null, 2)) + '</pre></div>' +
          '</div>';
      });
      html += '</div>';
    }
    html += '</div>';

    if (run.baselineDiff) {
      html += '<div class="ck-section"><h3>与基线对比</h3><pre class="ck-pre">' + checkupEsc(JSON.stringify(run.baselineDiff, null, 2)) + '</pre></div>';
    }
    return html;
  }

  function bindOverviewButtons(seq) {
    var runBtn = document.getElementById('ckRunBtn');
    if (runBtn) {
      runBtn.addEventListener('click', function () {
        if (checkupState.pollTimer) {
          if (typeof showToast === 'function') showToast('已有体检任务在运行', 'info');
          return;
        }
        runBtn.disabled = true;
        checkupApi('/run', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ mode: 'readonly', layers: ['all'] })
        }).then(function (body) {
          var runId = body && body.data && body.data.runId;
          if (typeof showToast === 'function') showToast('体检已启动', 'success');
          if (runId) checkupStartPoll(runId);
          runBtn.disabled = false;
        }).catch(function (err) {
          runBtn.disabled = false;
          var data = (err && err.body && err.body.data) || {};
          if (err && err.status === 409 && data.runId) {
            if (typeof showToast === 'function') showToast('已有体检任务在运行，已接入进度', 'warning');
            checkupStartPoll(data.runId);
            return;
          }
          if (typeof showToast === 'function') showToast('启动体检失败: ' + ((err && err.message) || err), 'error');
        });
      });
    }
    var schedBtn = document.getElementById('ckScheduleBtn');
    if (schedBtn) schedBtn.addEventListener('click', checkupOpenScheduleModal);
  }

  function checkupBindScheduleModalOnce() {
    var modal = document.getElementById('checkupScheduleModal');
    if (!modal || modal.getAttribute('data-bound') === '1') return;
    modal.setAttribute('data-bound', '1');
    var close = function () { modal.classList.remove('open'); };
    var overlay = document.getElementById('checkupScheduleOverlay');
    if (overlay) overlay.addEventListener('click', close);
    var x = document.getElementById('checkupScheduleCloseBtn');
    if (x) x.addEventListener('click', close);
    var cancel = document.getElementById('ckSchedCancelBtn');
    if (cancel) cancel.addEventListener('click', close);
    var save = document.getElementById('ckSchedSaveBtn');
    if (save) save.addEventListener('click', checkupSaveScheduleModal);
  }

  function checkupOpenScheduleModal() {
    var modal = document.getElementById('checkupScheduleModal');
    if (!modal) return;
    checkupBindScheduleModalOnce();
    checkupApi('/schedule').then(function (body) {
      var cfg = (body && body.data) || {};
      var en = document.getElementById('ckSchedEnabled');
      var iv = document.getElementById('ckSchedInterval');
      var md = document.getElementById('ckSchedMode');
      var hint = document.getElementById('ckSchedHint');
      if (en) en.checked = cfg.enabled !== false;
      if (iv) iv.value = cfg.intervalSecs || 1800;
      if (md) md.value = cfg.mode === 'write' ? 'write' : 'readonly';
      var layers = cfg.layers || ['L0', 'L1', 'L2'];
      document.querySelectorAll('#ckSchedLayers input[type=checkbox]').forEach(function (cb) {
        cb.checked = layers.indexOf(cb.value) >= 0;
      });
      if (hint) {
        hint.textContent = (cfg.lastRunId ? ('上次定时体检: ' + checkupFmtTime(cfg.lastRunAt) + ' · ' + cfg.lastRunId) : '尚未跑过定时体检') +
          ' · 历史保留 90 天';
      }
      modal.classList.add('open');
    }).catch(function (err) {
      if (typeof showToast === 'function') showToast('读取定时配置失败: ' + ((err && err.message) || err), 'error');
    });
  }

  function checkupSaveScheduleModal() {
    var modal = document.getElementById('checkupScheduleModal');
    var en = document.getElementById('ckSchedEnabled');
    var iv = document.getElementById('ckSchedInterval');
    var md = document.getElementById('ckSchedMode');
    var layers = [];
    document.querySelectorAll('#ckSchedLayers input[type=checkbox]').forEach(function (cb) {
      if (cb.checked) layers.push(cb.value);
    });
    if (!layers.length) {
      if (typeof showToast === 'function') showToast('至少选择一个检查层', 'warning');
      return;
    }
    var payload = {
      enabled: !!(en && en.checked),
      intervalSecs: parseInt(iv && iv.value, 10) || 1800,
      mode: md ? md.value : 'readonly',
      layers: layers
    };
    checkupApi('/schedule', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload)
    }).then(function (body) {
      var cfg = (body && body.data) || {};
      if (modal) modal.classList.remove('open');
      if (typeof showToast === 'function') {
        showToast('定时设置已保存（' + (cfg.enabled ? '已启用，间隔 ' + cfg.intervalSecs + ' 秒' : '已暂停') + '）', 'success');
      }
    }).catch(function (err) {
      if (typeof showToast === 'function') showToast('保存失败: ' + ((err && err.message) || err), 'error');
    });
  }

  function checkupRenderOverview(route, seq) {
    var viewEl = document.getElementById('checkupView');
    if (!viewEl) return;
    viewEl.innerHTML = checkupOverviewHeadHtml() + '<div id="ckOverviewBody"><div class="ck-empty">正在加载体检结果…</div></div>';
    bindOverviewButtons(seq);
    checkupLoadLatest(seq).then(function (run) {
      if (seq !== checkupState.seq) return;
      var body = document.getElementById('ckOverviewBody');
      if (!body) return;
      body.innerHTML = checkupOverviewBodyHtml(run);
      if (checkupState.activeMeta) checkupSetRunning(checkupState.activeMeta);
    }).catch(function (err) {
      if (seq !== checkupState.seq) return;
      var body = document.getElementById('ckOverviewBody');
      if (body) body.innerHTML = '<div class="ck-empty ck-err">加载失败: ' + checkupEsc((err && err.message) || err) + '</div>';
    });
  }

  window.checkupRenderOverview = checkupRenderOverview;
  window.checkupOverviewBodyHtml = checkupOverviewBodyHtml;
  window.checkupOpenScheduleModal = checkupOpenScheduleModal;
})();