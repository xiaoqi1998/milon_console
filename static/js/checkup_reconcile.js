// checkup_reconcile.js — 体检中心 · 三方对账子视图：L2 层结果（链上 RPC vs scan 索引，本地仅作第三参照）。
(function () {
  'use strict';

  var GROUP_ORDER = ['account', 'token', 'sft', 'block', 'tx'];
  var GROUP_LABELS = { account: '账户', token: '代币', sft: 'SFT', block: '区块', tx: '交易' };

  function recGroupLabel(g) {
    return GROUP_LABELS[g] || g || '其它';
  }

  function recHeadHtml() {
    return '<div class="ck-head">' +
      '<div><h2>三方对账 <span class="ck-sub-inline">L2</span></h2>' +
      '<p class="ck-sub">以链上 RPC 为准，逐字段对比 scan 索引（本地数据仅作第三参照）。目标取自播种数据集账户、scan 列表（代币 / SFT / 区块 / 交易）各抽样若干；不一致时等 200ms 重读一次，仍不一致才判「失败 · 脏数据」，一次后一致判「警告 · 滞后」。索引侧未暴露或无法逐条链上复核的字段列为「盲区」。</p></div>' +
      '<div class="ck-actions"><button class="btn" id="ckAcceptanceBtn" type="button" title="复用 L2+L3+L1 生成可复制验收报告">验收报告</button><button class="btn btn-primary" id="ckReconcileRunBtn" type="button">只跑 L2</button></div>' +
      '</div>' +
      '<div id="ckRunningBanner" class="ck-banner" style="display:none"></div>' +
      '<div id="ckAcceptancePanel"></div>';
  }

  function recValText(v) {
    if (v === null || v === undefined || v === '') return '—';
    if (typeof v === 'object') {
      try { return JSON.stringify(v); } catch (e) { return String(v); }
    }
    return String(v);
  }

  function recIsEmptyVal(v) {
    return v === null || v === undefined || v === '';
  }

  function recValCellHtml(v) {
    if (recIsEmptyVal(v)) return '<td class="ck-mono ck-rec-val muted">—</td>';
    var full = recValText(v);
    var shown = full.length > 44 ? full.slice(0, 24) + '…' + full.slice(-14) : full;
    return '<td class="ck-mono ck-rec-val" title="' + checkupEsc(full) + '">' + checkupEsc(shown) + '</td>';
  }

  function recFieldOf(it) {
    var title = String((it && it.title) || '');
    var g = String((it && it.group) || '');
    if (g && title.indexOf(g + '.') === 0) return title.slice(g.length + 1);
    return title || (it && it.id) || '';
  }

  function recExplorerHref(it) {
    var t = (it && it.target) || {};
    var kind = String(t.kind || '');
    var addr = String(t.address || '');
    if (!addr) return '';
    if (kind === 'account') return '#explorer/account/' + encodeURIComponent(addr);
    if (kind === 'token') return '#explorer/token/' + encodeURIComponent(addr);
    if (kind === 'sft') return '#explorer/sft/' + encodeURIComponent(addr);
    if (kind === 'block') return '#explorer/block/' + encodeURIComponent(addr);
    return '';
  }

  function recTargetCellHtml(it) {
    var t = (it && it.target) || {};
    var label = t.label ? String(t.label) : '';
    var addr = t.address ? String(t.address) : '';
    var short = addr.length > 18 ? addr.slice(0, 9) + '…' + addr.slice(-6) : addr;
    if (label) {
      return '<span class="ck-rec-label">' + checkupEsc(label) + '</span> ' +
        '<span class="ck-mono muted">' + checkupEsc(short) + '</span>';
    }
    return '<span class="ck-mono">' + checkupEsc(short || '—') + '</span>';
  }

  function recCountsHtml(items) {
    var c = { pass: 0, warn: 0, fail: 0, skip: 0, blind: 0 };
    items.forEach(function (it) {
      if (it && it.category === 'blind') { c.blind++; return; }
      var k = it && it.status;
      if (c[k] === undefined) c[k] = 0;
      c[k]++;
    });
    return '<div class="ck-chips">' +
      '<span class="ck-chip ck-c-pass">通过 ' + c.pass + '</span>' +
      '<span class="ck-chip ck-c-warn">警告 ' + c.warn + '</span>' +
      '<span class="ck-chip ck-c-fail">失败 ' + c.fail + '</span>' +
      '<span class="ck-chip ck-c-skip">跳过 ' + c.skip + '</span>' +
      '<span class="ck-chip ck-c-blind">盲区 ' + c.blind + '</span>' +
      '<span class="ck-chip">合计 ' + items.length + '</span></div>';
  }

  function recTableHtml(items) {
    var cols = 8;
    var html = '<div class="ck-table-wrap"><table class="ck-table ck-rec-table"><thead><tr>' +
      '<th>对象</th><th>字段</th><th>结果</th><th>分类</th><th>链上值</th><th>索引值</th><th>结论</th><th></th>' +
      '</tr></thead><tbody>';
    // 组内按「对象 address」聚合: 先保持稳定顺序
    items.forEach(function (it) {
      var ev = (it && it.evidence) || {};
      var href = recExplorerHref(it);
      var acts = '<button class="ck-ev-toggle btn btn-ghost btn-sm" type="button">证据</button>' +
        (href ? ' <a class="btn btn-ghost btn-sm ck-rec-go" href="' + checkupEsc(href) + '" title="在链上浏览器查看该对象">去链上</a>' : '');
      var cat = it.category
        ? '<span class="ck-cat ck-cat-' + checkupEsc(it.category) + '">' + checkupEsc(checkupCatLabel(it.category)) + '</span>'
        : '—';
      var field = recFieldOf(it);
      var idLine = (it && it.id) ? '<div class="ck-id-line muted">' + checkupEsc(it.id) + '</div>' : '';
      html += '<tr class="ck-item" data-ck-id="' + checkupEsc((it && it.id) || '') + '">' +
        '<td class="ck-rec-target">' + recTargetCellHtml(it) + '</td>' +
        '<td class="ck-mono ck-rec-field" title="' + checkupEsc((it && it.title) || '') + '">' + checkupEsc(field) + idLine + '</td>' +
        '<td>' + checkupItemBadgeHtml(it) + '</td>' +
        '<td>' + cat + '</td>' +
        recValCellHtml(ev.onchain) +
        recValCellHtml(ev.index) +
        '<td class="ck-conclusion">' + checkupEsc((it && it.conclusion) || '') + '</td>' +
        '<td class="ck-row-acts">' + acts + '</td>' +
        '</tr>' + checkupEvidenceRowHtml(ev, cols);
    });
    html += '</tbody></table></div>';
    return html;
  }

  function recBlindFoldHtml(items) {
    if (!items.length) return '';
    var html = '<details class="ck-blind-fold">' +
      '<summary>盲区声明 <span class="ck-count-pill">' + items.length + '</span>' +
      '<span class="muted"> — 这些字段当前索引侧未暴露或无法逐条链上复核，体检不判失败，仅登记为可见盲区</span></summary>' +
      '<div class="ck-table-wrap"><table class="ck-table ck-rec-blind-table"><thead><tr>' +
      '<th>对象</th><th>字段</th><th>说明</th>' +
      '</tr></thead><tbody>';
    items.forEach(function (it) {
      html += '<tr>' +
        '<td class="ck-mono">' + checkupEsc((it && it.group) || '—') + '</td>' +
        '<td class="ck-mono">' + checkupEsc(recFieldOf(it)) + '</td>' +
        '<td class="ck-conclusion">' + checkupEsc((it && it.conclusion) || '') + '</td>' +
        '</tr>';
    });
    html += '</tbody></table></div></details>';
    return html;
  }

  function recGroupItems(items) {
    var buckets = {};
    GROUP_ORDER.forEach(function (g) { buckets[g] = []; });
    var other = [];
    items.forEach(function (it) {
      var g = String((it && it.group) || '');
      if (buckets[g]) buckets[g].push(it);
      else other.push(it);
    });
    var out = [];
    GROUP_ORDER.forEach(function (g) {
      if (buckets[g].length) out.push({ key: g, label: recGroupLabel(g), items: buckets[g] });
    });
    if (other.length) out.push({ key: 'other', label: '其它', items: other });
    return out;
  }

  function reconcileBodyHtml(run) {
    if (!run) {
      return '<div class="ck-empty ck-empty-lg"><h3>尚无体检记录</h3><p>点击右上角「只跑 L2」开始三方对账，或先到「总览」跑一次全量体检。</p></div>';
    }
    if (run.status === 'running') {
      return '<div class="ck-empty ck-empty-lg"><h3>体检运行中…</h3><p>完成后自动刷新。</p></div>';
    }
    var layer = null;
    (run.layersData || []).forEach(function (L) {
      if (L && L.layer === 'L2') layer = L;
    });
    if (!layer) {
      return '<div class="ck-empty ck-empty-lg"><h3>最近一次体检未包含 L2</h3><p>点击「只跑 L2」单独执行三方对账。</p></div>';
    }
    var items = layer.items || [];
    var blind = [], normal = [];
    items.forEach(function (it) {
      if (it && it.category === 'blind') blind.push(it);
      else normal.push(it);
    });
    var html = '';
    html += '<div class="ck-runmeta muted">最近体检 ' + checkupEsc(run.id) + ' · ' +
      checkupEsc(checkupFmtTime(run.finishedAt || run.startedAt)) + ' · ' +
      checkupEsc(run.mode === 'write' ? '写模式' : '只读') + '</div>';
    html += recCountsHtml(items);
    html += recBlindFoldHtml(blind);
    if (!normal.length) {
      html += '<div class="ck-empty">本次 L2 未产出对账项：目标列表为空（scan 列表不可用且无播种账户）或取数全部失败。<button class="btn btn-sm" type="button" id="ckReconcileRunBtnInline">重新只跑 L2</button></div>';
      return html;
    }
    var groups = recGroupItems(normal);
    groups.forEach(function (g) {
      var gc = { pass: 0, warn: 0, fail: 0, skip: 0 };
      g.items.forEach(function (it) { if (gc[it.status] !== undefined) gc[it.status]++; });
      var chip = [];
      if (gc.fail) chip.push('<span class="ck-chip ck-c-fail">失败 ' + gc.fail + '</span>');
      if (gc.warn) chip.push('<span class="ck-chip ck-c-warn">警告 ' + gc.warn + '</span>');
      if (gc.pass) chip.push('<span class="ck-chip ck-c-pass">通过 ' + gc.pass + '</span>');
      if (gc.skip) chip.push('<span class="ck-chip ck-c-skip">跳过 ' + gc.skip + '</span>');
      html += '<div class="ck-section ck-rec-group" data-group="' + checkupEsc(g.key) + '">' +
        '<h3>' + checkupEsc(g.label) + ' <span class="ck-count-pill">' + g.items.length + '</span>' +
        ' <span class="ck-chips ck-chips-inline">' + chip.join('') + '</span></h3>' +
        recTableHtml(g.items) + '</div>';
    });
    return html;
  }

  function bindReconcileButtons() {
    var btns = [];
    var main = document.getElementById('ckReconcileRunBtn');
    if (main) btns.push(main);
    var inline = document.getElementById('ckReconcileRunBtnInline');
    if (inline) btns.push(inline);
    btns.forEach(function (btn) {
      btn.addEventListener('click', function () {
        if (checkupState.pollTimer) {
          if (typeof showToast === 'function') showToast('已有体检任务在运行', 'info');
          return;
        }
        btn.disabled = true;
        checkupApi('/run', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ mode: 'readonly', layers: ['L2'] })
        }).then(function (body) {
          var runId = body && body.data && body.data.runId;
          if (typeof showToast === 'function') showToast('L2 三方对账已启动', 'success');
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
    });
  }

  function bindAcceptanceButton() {
    var btn = document.getElementById('ckAcceptanceBtn');
    if (!btn || btn.__ckBound) return;
    btn.__ckBound = true;
    btn.addEventListener('click', function () {
      var panel = document.getElementById('ckAcceptancePanel');
      if (!panel) return;
      btn.disabled = true;
      panel.innerHTML = '<div class="ck-empty">正在生成验收报告（L2 对账 + L3 不变量 + L1 抽样）…</div>';
      checkupApi('/acceptance', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({})
      }).then(function (body) {
        btn.disabled = false;
        var data = (body && body.data) || {};
        var s = data.summary || {};
        panel.innerHTML = '<div class="ck-card ck-accept-card">' +
          '<div class="ck-case-result-head"><b>验收报告</b>' +
          '<span class="muted">数据集 ' + checkupEsc(data.datasetId || '—') + ' · 通过 ' + (s.pass || 0) + ' / 警告 ' + (s.warn || 0) + ' / 失败 ' + (s.fail || 0) + ' / 健康度 ' + (s.health === undefined ? '—' : s.health) + '</span>' +
          '<button class="btn btn-sm" type="button" id="ckAcceptanceCopyBtn">复制 Markdown</button>' +
          '<button class="btn btn-sm" type="button" id="ckAcceptanceCloseBtn">收起</button></div>' +
          '<pre class="ck-pre ck-accept-md">' + checkupEsc(data.markdown || '') + '</pre></div>';
        var close = document.getElementById('ckAcceptanceCloseBtn');
        if (close) close.addEventListener('click', function () { panel.innerHTML = ''; });
        var copy = document.getElementById('ckAcceptanceCopyBtn');
        if (copy) copy.addEventListener('click', function () {
          var md = String(data.markdown || '');
          if (navigator.clipboard && navigator.clipboard.writeText) {
            navigator.clipboard.writeText(md).then(function () {
              if (typeof showToast === 'function') showToast('Markdown 已复制', 'success');
            }).catch(function () {
              if (typeof showToast === 'function') showToast('复制失败，请手动选择文本复制', 'warning');
            });
          } else if (typeof showToast === 'function') {
            showToast('当前环境不支持剪贴板，请手动选择文本复制', 'info');
          }
        });
      }).catch(function (err) {
        btn.disabled = false;
        var m = (err && err.body && err.body.message) || (err && err.message) || String(err);
        panel.innerHTML = '<div class="ck-card"><p class="ck-err">验收报告生成失败: ' + checkupEsc(m) + '</p></div>';
      });
    });
  }

  function checkupRenderReconcile(route, seq) {
    var viewEl = document.getElementById('checkupView');
    if (!viewEl) return;
    viewEl.innerHTML = recHeadHtml() + '<div id="ckReconcileBody"><div class="ck-empty">正在加载三方对账结果…</div></div>';
    bindReconcileButtons();
    bindAcceptanceButton();
    var finish = function (run) {
      if (seq !== checkupState.seq) return;
      var body = document.getElementById('ckReconcileBody');
      if (!body) return;
      body.innerHTML = reconcileBodyHtml(run);
      bindReconcileButtons();
      if (checkupState.activeMeta) checkupSetRunning(checkupState.activeMeta);
    };
    checkupLoadLatest(seq).then(finish).catch(function (err) {
      if (seq !== checkupState.seq) return;
      var body = document.getElementById('ckReconcileBody');
      if (body) body.innerHTML = '<div class="ck-empty ck-err">加载失败: ' + checkupEsc((err && err.message) || err) + '</div>';
    });
  }

  window.checkupRenderReconcile = checkupRenderReconcile;
  window.checkupReconcileBodyHtml = reconcileBodyHtml;
})();