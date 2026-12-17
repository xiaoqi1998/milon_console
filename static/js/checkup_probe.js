// checkup_probe.js — 体检中心 · 接口探测子视图：L1 层结果（scan 43 路径 / 本地端点 / MCP 冒烟）。
(function () {
  'use strict';

  function probeHeadHtml() {
    return '<div class="ck-head">' +
      '<div><h2>接口探测 <span class="ck-sub-inline">L1</span></h2>' +
      '<p class="ck-sub">scan 索引 43 条路径 + 本地只读端点 + MCP 工具清单冒烟。失败或命中已知抖动会间隔 1s 重试一次；命中抖动模式（空列表 / 7011 / 2082 / 空元数据 / 大整数 / 超时 / 5xx）记为「警告 · 抖动」，不算真错。</p></div>' +
      '<div class="ck-actions"><button class="btn btn-primary" id="ckProbeRunBtn" type="button">只跑 L1</button></div>' +
      '</div>' +
      '<div id="ckRunningBanner" class="ck-banner" style="display:none"></div>';
  }

  function probePathOf(it) {
    var p = it && it.evidence && it.evidence.path;
    if (p) return p;
    var t = String((it && it.title) || '');
    var idx = t.indexOf('/index/');
    if (idx >= 0) return t.slice(idx);
    return t.replace(/^scan\s+(GET|POST)\s+/, '').replace(/^本地\s+/, '');
  }

  function probeCodeOf(it) {
    var ev = (it && it.evidence) || {};
    var parts = [];
    if (ev.httpStatus !== undefined && ev.httpStatus !== null) parts.push('HTTP ' + ev.httpStatus);
    if (ev.code !== undefined && ev.code !== null) parts.push('code ' + ev.code);
    if (ev.pattern) parts.push(String(ev.pattern));
    return parts.join(' · ') || '—';
  }

  function probeLatencyOf(it) {
    var ev = (it && it.evidence) || {};
    if (ev.latencyMs === undefined || ev.latencyMs === null) return '—';
    return checkupFmtMs(ev.latencyMs);
  }

  function probeCountsHtml(items) {
    var c = { pass: 0, warn: 0, fail: 0, skip: 0 };
    items.forEach(function (it) {
      var k = it.status;
      if (c[k] === undefined) c[k] = 0;
      c[k]++;
    });
    return '<div class="ck-chips">' +
      '<span class="ck-chip ck-c-pass">通过 ' + c.pass + '</span>' +
      '<span class="ck-chip ck-c-warn">警告 ' + c.warn + '</span>' +
      '<span class="ck-chip ck-c-fail">失败 ' + c.fail + '</span>' +
      '<span class="ck-chip ck-c-skip">跳过 ' + c.skip + '</span>' +
      '<span class="ck-chip">合计 ' + items.length + '</span></div>';
  }

  function probeScanTableHtml(items) {
    var html = '<div class="ck-table-wrap"><table class="ck-table ck-probe-table"><thead><tr>' +
      '<th>路径</th><th>结果</th><th class="ck-num">耗时</th><th>分类</th><th>状态码 / 模式</th><th>结论</th><th></th>' +
      '</tr></thead><tbody>';
    items.forEach(function (it) {
      html += '<tr class="ck-item">' +
        '<td class="ck-mono ck-path">' + checkupEsc(probePathOf(it)) + '</td>' +
        '<td>' + checkupItemBadgeHtml(it) + '</td>' +
        '<td class="ck-num">' + checkupEsc(probeLatencyOf(it)) + '</td>' +
        '<td>' + (it.category ? '<span class="ck-cat ck-cat-' + checkupEsc(it.category) + '">' + checkupEsc(checkupCatLabel(it.category)) + '</span>' : '—') + '</td>' +
        '<td class="ck-mono ck-code-cell">' + checkupEsc(probeCodeOf(it)) + '</td>' +
        '<td class="ck-conclusion">' + checkupEsc(it.conclusion || '') + '</td>' +
        '<td><button class="ck-ev-toggle btn btn-ghost btn-sm" type="button">证据</button></td>' +
        '</tr>' + checkupEvidenceRowHtml(it.evidence, 7);
    });
    html += '</tbody></table></div>';
    return html;
  }

  function probeSimpleTableHtml(items) {
    var html = '<div class="ck-table-wrap"><table class="ck-table"><thead><tr>' +
      '<th>检查项</th><th>结果</th><th class="ck-num">耗时</th><th>分类</th><th>结论</th><th></th>' +
      '</tr></thead><tbody>';
    items.forEach(function (it) {
      html += '<tr class="ck-item">' +
        '<td><span class="ck-probe-title">' + checkupEsc(it.title || it.id || '') + '</span>' +
        '<div class="ck-id-line muted">' + checkupEsc(it.id || '') + '</div></td>' +
        '<td>' + checkupItemBadgeHtml(it) + '</td>' +
        '<td class="ck-num">' + checkupEsc(probeLatencyOf(it)) + '</td>' +
        '<td>' + (it.category ? '<span class="ck-cat ck-cat-' + checkupEsc(it.category) + '">' + checkupEsc(checkupCatLabel(it.category)) + '</span>' : '—') + '</td>' +
        '<td class="ck-conclusion">' + checkupEsc(it.conclusion || '') + '</td>' +
        '<td><button class="ck-ev-toggle btn btn-ghost btn-sm" type="button">证据</button></td>' +
        '</tr>' + checkupEvidenceRowHtml(it.evidence, 6);
    });
    html += '</tbody></table></div>';
    return html;
  }

  function probeBodyHtml(run) {
    if (!run) {
      return '<div class="ck-empty ck-empty-lg"><h3>尚无体检记录</h3><p>点击右上角「只跑 L1」开始接口探测，或先到「总览」跑一次全量体检。</p></div>';
    }
    if (run.status === 'running') {
      return '<div class="ck-empty ck-empty-lg"><h3>体检运行中…</h3><p>完成后自动刷新。</p></div>';
    }
    var layer = null;
    (run.layersData || []).forEach(function (L) {
      if (L.layer === 'L1') layer = L;
    });
    if (!layer) {
      return '<div class="ck-empty ck-empty-lg"><h3>最近一次体检未包含 L1</h3><p>点击「只跑 L1」单独探测接口层。</p></div>';
    }
    var items = layer.items || [];
    var scan = [], local = [], mcp = [], other = [];
    items.forEach(function (it) {
      if (it.group === 'scan') scan.push(it);
      else if (it.group === 'local') local.push(it);
      else if (it.group === 'mcp') mcp.push(it);
      else other.push(it);
    });
    var html = '';
    html += '<div class="ck-runmeta muted">最近体检 ' + checkupEsc(run.id) + ' · ' + checkupEsc(checkupFmtTime(run.finishedAt || run.startedAt)) +
      ' · ' + checkupEsc(run.mode === 'write' ? '写模式' : '只读') + '</div>';
    html += probeCountsHtml(items);
    html += '<div class="ck-section"><h3>scan 索引路径 <span class="ck-count-pill">' + scan.length + '</span></h3>' +
      (scan.length ? probeScanTableHtml(scan) : '<div class="ck-empty">本次未产出 scan 探测项</div>') + '</div>';
    html += '<div class="ck-section"><h3>本地只读端点 <span class="ck-count-pill">' + local.length + '</span></h3>' +
      (local.length ? probeSimpleTableHtml(local) : '<div class="ck-empty">无</div>') + '</div>';
    html += '<div class="ck-section"><h3>MCP 冒烟 <span class="ck-count-pill">' + mcp.length + '</span></h3>' +
      (mcp.length ? probeSimpleTableHtml(mcp) : '<div class="ck-empty">无</div>') + '</div>';
    if (other.length) {
      html += '<div class="ck-section"><h3>其它 <span class="ck-count-pill">' + other.length + '</span></h3>' + probeSimpleTableHtml(other) + '</div>';
    }
    return html;
  }

  function bindProbeButtons() {
    var btn = document.getElementById('ckProbeRunBtn');
    if (!btn) return;
    btn.addEventListener('click', function () {
      if (checkupState.pollTimer) {
        if (typeof showToast === 'function') showToast('已有体检任务在运行', 'info');
        return;
      }
      btn.disabled = true;
      checkupApi('/run', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ mode: 'readonly', layers: ['L1'] })
      }).then(function (body) {
        var runId = body && body.data && body.data.runId;
        if (typeof showToast === 'function') showToast('L1 接口探测已启动', 'success');
        if (runId) checkupStartPoll(runId);
        btn.disabled = false;
      }).catch(function (err) {
        btn.disabled = false;
        var data = (err && err.body && err.body.data) || {};
        if (err && err.status === 409 && data.runId) {
          if (typeof showToast === 'function') showToast('已有体检任务在运行，已接入进度', 'warning');
          checkupStartPoll(data.runId);
          return;
        }
        if (typeof showToast === 'function') showToast('启动失败: ' + ((err && err.message) || err), 'error');
      });
    });
  }

  function checkupRenderProbe(route, seq) {
    var viewEl = document.getElementById('checkupView');
    if (!viewEl) return;
    viewEl.innerHTML = probeHeadHtml() + '<div id="ckProbeBody"><div class="ck-empty">正在加载接口探测结果…</div></div>';
    bindProbeButtons();
    // 轮询完成时会调 checkupRoute() 重新渲染本视图；加载后按最新 run 渲染
    var finish = function (run) {
      if (seq !== checkupState.seq) return;
      var body = document.getElementById('ckProbeBody');
      if (!body) return;
      body.innerHTML = probeBodyHtml(run);
      if (checkupState.activeMeta) checkupSetRunning(checkupState.activeMeta);
    };
    // 避免重复渲染：loadLatest 更新 checkupState.run 后直接渲染
    checkupLoadLatest(seq).then(finish).catch(function (err) {
      if (seq !== checkupState.seq) return;
      var body = document.getElementById('ckProbeBody');
      if (body) body.innerHTML = '<div class="ck-empty ck-err">加载失败: ' + checkupEsc((err && err.message) || err) + '</div>';
    });
  }

  window.checkupRenderProbe = checkupRenderProbe;
  window.checkupProbeBodyHtml = probeBodyHtml;
})();