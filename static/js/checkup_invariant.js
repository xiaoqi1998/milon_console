// checkup_invariant.js — 体检中心 · 业务不变量子视图：L3 层结果（数据自身必须成立的恒等式）。
// 只读展示 /api/checkup/latest 的 layersData[layer==='L3']；证据统一含 formula / left / right / diff。
(function () {
  'use strict';

  var GROUP_ORDER = ['token', 'vesting', 'sft', 'compliance', 'event', 'approval', 'write'];
  var GROUP_LABELS = {
    token: '代币守恒',
    vesting: 'Vesting 恒等式',
    sft: 'SFT 聚合',
    compliance: '合规配置',
    event: '交易状态抽样',
    approval: '授权读一致性',
    write: '写模式深度体检'
  };

  function invGroupLabel(g) {
    return GROUP_LABELS[g] || g || '其它';
  }

  function invHeadHtml() {
    return '<div class="ck-head">' +
      '<div><h2>业务不变量 <span class="ck-sub-inline">L3</span></h2>' +
      '<p class="ck-sub">不依赖索引字段对账，而是校验数据自身必须成立的恒等式：代币守恒（TotalSupply == Σ 持仓）、Vesting 会计恒等式与链上可领 vs 独立 oracle、SFT 聚合（TotalSupply == Σ holder.total_value）、合规代币配置有效性、交易终态抽样、授权视图读一致性。恒等式左右值与差值见每行「证据」；写模式项在只读体检下以「跳过」占位。</p></div>' +
      '<div class="ck-actions"><button class="btn btn-primary" id="ckInvariantRunBtn" type="button">只跑 L3</button></div>' +
      '</div>' +
      '<div id="ckRunningBanner" class="ck-banner" style="display:none"></div>';
  }

  function invShort(s) {
    var v = String(s === null || s === undefined ? '' : s);
    return v.length > 18 ? v.slice(0, 9) + '…' + v.slice(-6) : v;
  }

  function invFieldOf(it) {
    var title = String((it && it.title) || '');
    var g = String((it && it.group) || '');
    if (g && title.indexOf(g + '.') === 0) return title.slice(g.length + 1);
    return title || (it && it.id) || '';
  }

  function invExplorerHref(it) {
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

  function invTargetCellHtml(it) {
    var t = (it && it.target) || {};
    var label = t.label ? String(t.label) : '';
    var addr = t.address ? String(t.address) : '';
    var html = '';
    if (label) {
      html += '<span class="ck-rec-label">' + checkupEsc(label) + '</span> ' +
        '<span class="ck-mono muted">' + checkupEsc(invShort(addr)) + '</span>';
    } else {
      html += '<span class="ck-mono">' + checkupEsc(invShort(addr) || '—') + '</span>';
    }
    if (t.recipient) {
      html += '<div class="ck-id-line muted">领款人 ' + checkupEsc(invShort(t.recipient)) + '</div>';
    }
    if (t.owner && t.spender) {
      html += '<div class="ck-id-line muted">owner ' + checkupEsc(invShort(t.owner)) +
        ' → spender ' + checkupEsc(invShort(t.spender)) + '</div>';
    }
    return html;
  }

  function invCountsHtml(items) {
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

  function invTableHtml(items) {
    var cols = 6;
    var html = '<div class="ck-table-wrap"><table class="ck-table ck-rec-table"><thead><tr>' +
      '<th>对象</th><th>字段</th><th>结果</th><th>分类</th><th>结论</th><th></th>' +
      '</tr></thead><tbody>';
    items.forEach(function (it) {
      var ev = (it && it.evidence) || {};
      var href = invExplorerHref(it);
      var acts = '<button class="ck-ev-toggle btn btn-ghost btn-sm" type="button">证据</button>' +
        (href ? ' <a class="btn btn-ghost btn-sm ck-rec-go" href="' + checkupEsc(href) + '" title="在链上浏览器查看该对象">去链上</a>' : '');
      var cat = it && it.category
        ? '<span class="ck-cat ck-cat-' + checkupEsc(it.category) + '">' + checkupEsc(checkupCatLabel(it.category)) + '</span>'
        : '—';
      var formula = ev.formula ? String(ev.formula) : '';
      var idLine = (it && it.id) ? '<div class="ck-id-line muted">' + checkupEsc(it.id) + '</div>' : '';
      var formulaLine = formula
        ? '<div class="ck-id-line muted" title="' + checkupEsc(formula) + '">等式: ' + checkupEsc(formula) + '</div>'
        : '';
      html += '<tr class="ck-item" data-ck-id="' + checkupEsc((it && it.id) || '') + '">' +
        '<td class="ck-rec-target">' + invTargetCellHtml(it) + '</td>' +
        '<td class="ck-mono ck-rec-field" title="' + checkupEsc((it && it.title) || '') + '">' +
        checkupEsc(invFieldOf(it)) + idLine + formulaLine + '</td>' +
        '<td>' + checkupItemBadgeHtml(it) + '</td>' +
        '<td>' + cat + '</td>' +
        '<td class="ck-conclusion">' + checkupEsc((it && it.conclusion) || '') + '</td>' +
        '<td class="ck-row-acts">' + acts + '</td>' +
        '</tr>' + checkupEvidenceRowHtml(ev, cols);
    });
    html += '</tbody></table></div>';
    return html;
  }

  function invGroupItems(items) {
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
      if (buckets[g].length) out.push({ key: g, label: invGroupLabel(g), items: buckets[g] });
    });
    if (other.length) out.push({ key: 'other', label: '其它', items: other });
    return out;
  }

  function invariantBodyHtml(run) {
    if (!run) {
      return '<div class="ck-empty ck-empty-lg"><h3>尚无体检记录</h3><p>点击右上角「只跑 L3」开始业务不变量检查，或先到「总览」跑一次全量体检。</p></div>';
    }
    if (run.status === 'running') {
      return '<div class="ck-empty ck-empty-lg"><h3>体检运行中…</h3><p>完成后自动刷新。</p></div>';
    }
    var layer = null;
    (run.layersData || []).forEach(function (L) {
      if (L && L.layer === 'L3') layer = L;
    });
    if (!layer) {
      return '<div class="ck-empty ck-empty-lg"><h3>最近一次体检未包含 L3</h3><p>点击「只跑 L3」单独执行业务不变量检查。</p></div>';
    }
    var items = layer.items || [];
    var html = '';
    html += '<div class="ck-runmeta muted">最近体检 ' + checkupEsc(run.id) + ' · ' +
      checkupEsc(checkupFmtTime(run.finishedAt || run.startedAt)) + ' · ' +
      checkupEsc(run.mode === 'write' ? '写模式' : '只读') + '</div>';
    html += invCountsHtml(items);
    if (!items.length) {
      html += '<div class="ck-empty">本次 L3 未产出不变量项：目标列表为空（无播种数据集 / scan 列表不可用）或取数全部失败。<button class="btn btn-sm" type="button" id="ckInvariantRunBtnInline">重新只跑 L3</button></div>';
      return html;
    }
    invGroupItems(items).forEach(function (g) {
      var gc = { pass: 0, warn: 0, fail: 0, skip: 0 };
      g.items.forEach(function (it) { if (gc[it.status] !== undefined) gc[it.status]++; });
      var chip = [];
      if (gc.fail) chip.push('<span class="ck-chip ck-c-fail">失败 ' + gc.fail + '</span>');
      if (gc.warn) chip.push('<span class="ck-chip ck-c-warn">警告 ' + gc.warn + '</span>');
      if (gc.pass) chip.push('<span class="ck-chip ck-c-pass">通过 ' + gc.pass + '</span>');
      if (gc.skip) chip.push('<span class="ck-chip ck-c-skip">跳过 ' + gc.skip + '</span>');
      html += '<div class="ck-section ck-inv-group" data-group="' + checkupEsc(g.key) + '">' +
        '<h3>' + checkupEsc(g.label) + ' <span class="ck-count-pill">' + g.items.length + '</span>' +
        ' <span class="ck-chips ck-chips-inline">' + chip.join('') + '</span></h3>' +
        invTableHtml(g.items) + '</div>';
    });
    return html;
  }

  function bindInvariantButtons() {
    var btns = [];
    var main = document.getElementById('ckInvariantRunBtn');
    if (main) btns.push(main);
    var inline = document.getElementById('ckInvariantRunBtnInline');
    if (inline) btns.push(inline);
    btns.forEach(function (btn) {
      if (btn.__ckBound) return;
      btn.__ckBound = true;
      btn.addEventListener('click', function () {
        if (checkupState.pollTimer) {
          if (typeof showToast === 'function') showToast('已有体检任务在运行', 'info');
          return;
        }
        btn.disabled = true;
        checkupApi('/run', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ mode: 'readonly', layers: ['L3'] })
        }).then(function (body) {
          var runId = body && body.data && body.data.runId;
          if (typeof showToast === 'function') showToast('L3 业务不变量已启动', 'success');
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

  function checkupRenderInvariant(route, seq) {
    var viewEl = document.getElementById('checkupView');
    if (!viewEl) return;
    viewEl.innerHTML = invHeadHtml() + '<div id="ckInvariantBody"><div class="ck-empty">正在加载业务不变量结果…</div></div>';
    bindInvariantButtons();
    var finish = function (run) {
      if (seq !== checkupState.seq) return;
      var body = document.getElementById('ckInvariantBody');
      if (!body) return;
      body.innerHTML = invariantBodyHtml(run);
      bindInvariantButtons();
      if (checkupState.activeMeta) checkupSetRunning(checkupState.activeMeta);
    };
    checkupLoadLatest(seq).then(finish).catch(function (err) {
      if (seq !== checkupState.seq) return;
      var body = document.getElementById('ckInvariantBody');
      if (body) body.innerHTML = '<div class="ck-empty ck-err">加载失败: ' + checkupEsc((err && err.message) || err) + '</div>';
    });
  }

  window.checkupRenderInvariant = checkupRenderInvariant;
  window.checkupInvariantBodyHtml = invariantBodyHtml;
})();
