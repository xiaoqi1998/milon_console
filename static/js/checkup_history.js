// checkup_history.js — 体检中心 · 回归子视图（L4）：快照列表 / 双选 diff / 趋势 sparkline / 基线 / 覆盖漂移。
(function () {
  'use strict';

  function histHeadHtml() {
    return '<div class="ck-head">' +
      '<div><h2>时间维回归 <span class="ck-sub-inline">L4</span></h2>' +
      '<p class="ck-sub">每次体检结束自动落一份真相快照（检查项状态 + 链上真值 + 链头高度 + 覆盖摘要）。这里可看趋势 sparkline、任选两份快照 diff（同值不列出）、设置基线并查看新增失败/已修复项，以及相邻两轮的覆盖漂移（覆盖收缩 / pending 抬头 / 新增盲区）。快照与体检历史保留 90 天。</p></div>' +
      '<div class="ck-actions"><button class="btn btn-primary" id="ckHistRefreshBtn" type="button">刷新</button></div>' +
      '</div>' +
      '<div id="ckRunningBanner" class="ck-banner" style="display:none"></div>';
  }

  // ---------- 趋势 sparkline（内联 SVG，不引库） ----------
  // points: [{runId, startedAt, pass, warn, fail, health}] 时间升序
  function histSparklineSvg(points) {
    if (!points || !points.length) return '';
    var n = points.length;
    var barW = 12, gap = 4, padL = 4, padR = 4, padT = 6, padB = 14;
    var chartH = 48;
    var w = padL + padR + n * barW + (n - 1) * gap;
    var h = chartH + padT + padB;
    var maxTotal = 1;
    points.forEach(function (p) {
      var t = (Number(p.pass) || 0) + (Number(p.warn) || 0) + (Number(p.fail) || 0);
      if (t > maxTotal) maxTotal = t;
    });
    var svg = '<svg class="ck-spark" viewBox="0 0 ' + w + ' ' + h + '" width="' + w + '" height="' + h + '" role="img" aria-label="体检趋势">';
    points.forEach(function (p, i) {
      var x = padL + i * (barW + gap);
      var pass = Number(p.pass) || 0, warn = Number(p.warn) || 0, fail = Number(p.fail) || 0;
      var y = padT + chartH;
      var scale = chartH / maxTotal;
      var seg = [
        { v: pass, cls: 'ck-sp-pass' },
        { v: warn, cls: 'ck-sp-warn' },
        { v: fail, cls: 'ck-sp-fail' }
      ];
      seg.forEach(function (s) {
        if (s.v <= 0) return;
        var sh = Math.max(1, s.v * scale);
        y -= sh;
        svg += '<rect class="' + s.cls + '" x="' + x + '" y="' + y.toFixed(1) + '" width="' + barW + '" height="' + sh.toFixed(1) + '" rx="1"></rect>';
      });
      var title = (p.runId || '') + ' · 通过 ' + pass + ' / 警告 ' + warn + ' / 失败 ' + fail + ' · 健康度 ' + (p.health === undefined ? '—' : p.health);
      svg += '<rect class="ck-sp-hit" x="' + x + '" y="' + padT + '" width="' + barW + '" height="' + chartH + '" fill="transparent"><title>' + checkupEsc(title) + '</title></rect>';
    });
    // 健康度折线（0–100 映射到图表高度）
    var pts = points.map(function (p, i) {
      var hv = Number(p.health);
      if (!isFinite(hv)) hv = 0;
      if (hv < 0) hv = 0;
      if (hv > 100) hv = 100;
      var cx = padL + i * (barW + gap) + barW / 2;
      var cy = padT + chartH - (hv / 100) * chartH;
      return cx.toFixed(1) + ',' + cy.toFixed(1);
    }).join(' ');
    if (n > 1) {
      svg += '<polyline class="ck-sp-line" fill="none" points="' + pts + '"></polyline>';
    }
    points.forEach(function (p, i) {
      var hv = Number(p.health);
      if (isFinite(hv)) {
        if (hv < 0) hv = 0;
        if (hv > 100) hv = 100;
        var cx = padL + i * (barW + gap) + barW / 2;
        var cy = padT + chartH - (hv / 100) * chartH;
        svg += '<circle class="ck-sp-dot" cx="' + cx.toFixed(1) + '" cy="' + cy.toFixed(1) + '" r="1.8"></circle>';
      }
    });
    svg += '</svg>';
    return svg;
  }

  function histTrendHtml(points) {
    if (!points || !points.length) return '<div class="ck-empty">尚无趋势数据（至少完成一次体检后出现）</div>';
    var first = points[0], last = points[points.length - 1];
    var avgH = 0;
    points.forEach(function (p) { avgH += Number(p.health) || 0; });
    avgH = Math.round(avgH / points.length);
    return '<div class="ck-hist-trend-wrap">' +
      '<div class="ck-hist-spark">' + histSparklineSvg(points) + '</div>' +
      '<div class="ck-hist-trend-meta">' +
      '<div><span class="muted">最近 ' + points.length + ' 次</span> · 健康度 ' + checkupEsc(first.health) + ' → <b>' + checkupEsc(last.health) + '</b> · 均值 ' + avgH + '</div>' +
      '<div class="muted">最新：通过 ' + checkupEsc(last.pass) + ' / 警告 ' + checkupEsc(last.warn) + ' / 失败 ' + checkupEsc(last.fail) + ' / 耗时 ' + checkupEsc(checkupFmtMs(last.durationMs)) + '</div>' +
      '<div class="ck-hist-legend"><span><i class="ck-lg ck-lg-pass"></i>通过</span><span><i class="ck-lg ck-lg-warn"></i>警告</span><span><i class="ck-lg ck-lg-fail"></i>失败</span><span><i class="ck-lg ck-lg-line"></i>健康度</span></div>' +
      '</div></div>';
  }

  // ---------- 快照列表 ----------
  function histSnapshotsTableHtml(snaps, baselineRunId) {
    if (!snaps || !snaps.length) return '<div class="ck-empty">尚无快照</div>';
    var html = '<div class="ck-table-wrap"><table class="ck-table ck-hist-snap-table"><thead><tr>' +
      '<th>快照 / 体检</th><th>时间</th><th>模式</th><th>通过</th><th>警告</th><th>失败</th><th>盲区</th><th>项数</th><th></th>' +
      '</tr></thead><tbody>';
    snaps.forEach(function (s) {
      var sm = s.summary || {};
      var isBase = s.runId === baselineRunId;
      html += '<tr data-run-id="' + checkupEsc(s.runId) + '">' +
        '<td class="ck-mono">' + checkupEsc(s.runId) + (isBase ? ' <span class="ck-badge ck-b-base">基线</span>' : '') + '</td>' +
        '<td>' + checkupEsc(checkupFmtTime(s.startedAt)) + '</td>' +
        '<td>' + checkupEsc(s.mode === 'write' ? '写模式' : '只读') + '</td>' +
        '<td class="ck-num">' + checkupEsc(sm.pass || 0) + '</td>' +
        '<td class="ck-num">' + checkupEsc(sm.warn || 0) + '</td>' +
        '<td class="ck-num">' + checkupEsc(sm.fail || 0) + '</td>' +
        '<td class="ck-num">' + checkupEsc(sm.blind || 0) + '</td>' +
        '<td class="ck-num">' + checkupEsc(s.itemCount || 0) + '</td>' +
        '<td class="ck-row-acts">' +
        (isBase ? '<span class="muted">当前基线</span>' : '<button type="button" class="btn btn-ghost btn-sm" data-ck-baseline="' + checkupEsc(s.runId) + '">设为基线</button>') +
        '</td></tr>';
    });
    html += '</tbody></table></div>';
    return html;
  }

  // ---------- diff 表 ----------
  var HIST_CHANGE_LABELS = { status_changed: '状态变化', value_changed: '值变化', added: '新增', removed: '移除' };

  function histDiffTableHtml(data) {
    if (!data) return '<div class="ck-empty">选择两份快照后点击「对比」</div>';
    var changes = data.changes || [];
    var fromId = (data.from && data.from.runId) || '';
    var toId = (data.to && data.to.runId) || '';
    if (!fromId && !toId) return '<div class="ck-empty">' + checkupEsc(data.message || '快照不足两份，暂无可对比') + '</div>';
    var html = '<div class="ck-hist-diff-meta muted">' + checkupEsc(fromId) + ' → ' + checkupEsc(toId) + ' · 变化 ' + changes.length + ' 项</div>';
    if (!changes.length) return html + '<div class="ck-empty">两份快照完全一致（同值不列出）</div>';
    html += '<div class="ck-table-wrap"><table class="ck-table ck-hist-diff-table"><thead><tr>' +
      '<th>检查项</th><th>变化</th><th>状态</th><th>旧值</th><th>新值</th><th class="ck-num">幅度</th><th>预期内</th>' +
      '</tr></thead><tbody>';
    changes.forEach(function (c) {
      var cls = c.change === 'status_changed' ? 'ck-cwarn' : (c.change === 'removed' ? 'ck-cbad' : 'ck-cok');
      var st = '';
      if (c.oldStatus || c.newStatus) {
        st = checkupEsc(c.oldStatus || '—') + (c.oldStatus !== c.newStatus ? ' → ' : ' ') + (c.newStatus && c.newStatus !== c.oldStatus ? checkupEsc(c.newStatus) : '');
      } else st = '—';
      var oldV = c.oldValue === undefined || c.oldValue === '' ? '—' : c.oldValue;
      var newV = c.newValue === undefined || c.newValue === '' ? '—' : c.newValue;
      html += '<tr class="ck-hist-diff-row ' + cls + '">' +
        '<td><span class="ck-mono">' + checkupEsc(c.id) + '</span>' + (c.title ? '<div class="ck-id-line muted">' + checkupEsc(c.title) + '</div>' : '') + '</td>' +
        '<td><span class="ck-badge ' + (c.change === 'status_changed' ? 'ck-b-warn' : (c.change === 'removed' ? 'ck-b-fail' : 'ck-b-pass')) + '">' + checkupEsc(HIST_CHANGE_LABELS[c.change] || c.change) + '</span></td>' +
        '<td class="ck-mono">' + st + '</td>' +
        '<td class="ck-mono ck-rec-val" title="' + checkupEsc(String(oldV)) + '">' + checkupEsc(String(oldV)) + '</td>' +
        '<td class="ck-mono ck-rec-val" title="' + checkupEsc(String(newV)) + '">' + checkupEsc(String(newV)) + '</td>' +
        '<td class="ck-num ck-mono">' + checkupEsc(c.delta || '—') + '</td>' +
        '<td>' + (c.expected ? '<span class="ck-badge ck-b-pass">预期内</span>' : '<span class="ck-badge ck-b-warn">需关注</span>') + '</td>' +
        '</tr>';
    });
    html += '</tbody></table></div>';
    return html;
  }

  // ---------- 基线对比（来自最新 run.BaselineDiff） ----------
  function histBaselineHtml(bd) {
    if (!bd) return '<div class="ck-empty">尚未设置基线，或最新体检即基线本身。可在快照列表点「设为基线」。</div>';
    var newFails = bd.newFails || [];
    var fixed = bd.fixed || [];
    var newWarns = bd.newWarns || [];
    function list(ids) {
      if (!ids.length) return '<span class="muted">无</span>';
      return ids.map(function (id) { return '<span class="ck-mono ck-hist-id-chip">' + checkupEsc(id) + '</span>'; }).join(' ');
    }
    return '<div class="ck-runmeta muted">基线 ' + checkupEsc(bd.baselineRunId || '') + ' · 通过 ' + signedNum(bd.passDelta) + ' · 警告 ' + signedNum(bd.warnDelta) + ' · 失败 ' + signedNum(bd.failDelta) + '</div>' +
      '<div class="ck-hist-base-grid">' +
      '<div><h4>新增失败 <span class="ck-count-pill ck-pill-fail">' + newFails.length + '</span></h4><div>' + list(newFails) + '</div></div>' +
      '<div><h4>已修复 <span class="ck-count-pill ck-pill-pass">' + fixed.length + '</span></h4><div>' + list(fixed) + '</div></div>' +
      '<div><h4>新增警告 <span class="ck-count-pill">' + newWarns.length + '</span></h4><div>' + list(newWarns) + '</div></div>' +
      '</div>';
  }

  function signedNum(v) {
    var n = Number(v) || 0;
    return (n > 0 ? '+' : '') + n;
  }

  // ---------- 覆盖漂移（最新 run 的 L4.coverage.drift） ----------
  function histDriftItemsFromRun(run) {
    var out = [];
    (run && run.layersData || []).forEach(function (L) {
      if (!L || L.layer !== 'L4') return;
      (L.items || []).forEach(function (it) {
        if (it && it.id === 'L4.coverage.drift') out.push(it);
      });
    });
    return out;
  }

  function histDriftHtml(run) {
    if (!run) return '<div class="ck-empty">尚无体检记录</div>';
    var items = histDriftItemsFromRun(run);
    if (!items.length) return '<div class="ck-empty">最新体检未生成覆盖漂移项</div>';
    var html = '';
    items.forEach(function (it) {
      var ev = it.evidence || {};
      html += '<div class="ck-hist-drift-row">' +
        '<div>' + checkupItemBadgeHtml(it) + ' <span class="muted">' + checkupEsc(it.conclusion || '') + '</span></div>' +
        '<div class="ck-hist-drift-ev muted">' +
        'pending ' + checkupEsc(ev.pendingBefore === undefined ? '—' : ev.pendingBefore) + ' → ' + checkupEsc(ev.pendingAfter === undefined ? '—' : ev.pendingAfter) +
        ' · 检查项减少 ' + checkupEsc((ev.removedChecks || []).length) +
        ' · 新增盲区 ' + checkupEsc((ev.addedBlind || []).length) +
        '</div></div>';
    });
    return html;
  }

  function histBodyHtml(data) {
    data = data || {};
    var snaps = data.snapshots || [];
    var trend = data.trend || [];
    var diff = data.diff || null;
    var run = data.latestRun || null;
    var baselineRunId = data.baselineRunId || '';
    var opts = '<option value="">（选择快照）</option>';
    snaps.forEach(function (s) {
      opts += '<option value="' + checkupEsc(s.runId) + '">' + checkupEsc(s.runId) + ' · ' + checkupEsc(checkupFmtTime(s.startedAt)) + '</option>';
    });
    var defFrom = (diff && diff.from && diff.from.runId) || (snaps[1] && snaps[1].runId) || '';
    var defTo = (diff && diff.to && diff.to.runId) || (snaps[0] && snaps[0].runId) || '';
    function sel(id, val) {
      return '<select id="' + id + '" class="ck-hist-select">' + opts.replace('value="' + checkupEsc(val) + '"', 'value="' + checkupEsc(val) + '" selected') + '</select>';
    }
    var html = '';
    html += '<div class="ck-section"><h3>趋势 <span class="ck-count-pill">' + trend.length + '</span></h3>' + histTrendHtml(trend) + '</div>';
    html += '<div class="ck-section"><h3>基线对比 <span class="ck-count-pill">' + (baselineRunId ? checkupEsc(baselineRunId) : '未设置') + '</span></h3>' + histBaselineHtml(run && run.baselineDiff) + '</div>';
    html += '<div class="ck-section"><h3>覆盖漂移</h3>' + histDriftHtml(run) + '</div>';
    html += '<div class="ck-section"><h3>快照对比</h3>' +
      '<div class="ck-hist-pick">' +
      '<label>旧 <span>' + sel('ckHistFrom', defFrom) + '</span></label>' +
      '<label>新 <span>' + sel('ckHistTo', defTo) + '</span></label>' +
      '<button type="button" class="btn btn-primary btn-sm" id="ckHistDiffBtn">对比</button>' +
      '</div><div id="ckHistDiff">' + histDiffTableHtml(diff) + '</div></div>';
    html += '<div class="ck-section"><h3>快照列表 <span class="ck-count-pill">' + snaps.length + '</span></h3>' + histSnapshotsTableHtml(snaps, baselineRunId) + '</div>';
    return html;
  }

  function checkupRenderHistory(route, seq) {
    var viewEl = document.getElementById('checkupView');
    if (!viewEl) return;
    viewEl.innerHTML = histHeadHtml() + '<div id="ckHistBody"><div class="ck-empty">正在加载时间维回归数据…</div></div>';

    function loadDiff(fromId, toId) {
      var q = '';
      if (fromId || toId) q = '?from=' + encodeURIComponent(fromId) + '&to=' + encodeURIComponent(toId);
      return checkupApi('/diff' + q).then(function (body) {
        var data = (body && body.data) || {};
        data.message = (body && body.message) || '';
        var box = document.getElementById('ckHistDiff');
        if (box && seq === checkupState.seq) box.innerHTML = histDiffTableHtml(data);
      }).catch(function (err) {
        var box = document.getElementById('ckHistDiff');
        if (box) box.innerHTML = '<div class="ck-empty ck-err">diff 失败: ' + checkupEsc((err && err.message) || err) + '</div>';
      });
    }

    function loadAll() {
      Promise.all([
        checkupApi('/snapshots?limit=50').catch(function () { return { data: {} }; }),
        checkupApi('/trend?limit=30').catch(function () { return { data: {} }; }),
        checkupApi('/diff').catch(function () { return { data: null }; }),
        checkupLoadLatest(seq).catch(function () { return null; })
      ]).then(function (arr) {
        if (seq !== checkupState.seq) return;
        var body = document.getElementById('ckHistBody');
        if (!body) return;
        var snapData = (arr[0] && arr[0].data) || {};
        var trendData = (arr[1] && arr[1].data) || {};
        var diffData = (arr[2] && arr[2].data) || null;
        var run = arr[3] || null;
        body.innerHTML = histBodyHtml({
          snapshots: snapData.snapshots || [],
          baselineRunId: snapData.baselineRunId || trendData.baselineRunId || '',
          trend: trendData.points || [],
          diff: diffData,
          latestRun: run
        });
        bindHist();
      });
    }

    function bindHist() {
      var diffBtn = document.getElementById('ckHistDiffBtn');
      if (diffBtn) {
        diffBtn.addEventListener('click', function () {
          var fromEl = document.getElementById('ckHistFrom');
          var toEl = document.getElementById('ckHistTo');
          loadDiff(fromEl ? fromEl.value : '', toEl ? toEl.value : '');
        });
      }
      var body = document.getElementById('ckHistBody');
      if (body) {
        body.querySelectorAll('[data-ck-baseline]').forEach(function (btn) {
          btn.addEventListener('click', function () {
            var id = btn.getAttribute('data-ck-baseline');
            if (!id) return;
            btn.disabled = true;
            checkupApi('/baseline', {
              method: 'POST', headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify({ runId: id })
            }).then(function () {
              if (typeof showToast === 'function') showToast('已设为基线: ' + id, 'success');
              loadAll();
            }).catch(function (err) {
              btn.disabled = false;
              if (typeof showToast === 'function') showToast('设基线失败: ' + ((err && err.message) || err), 'error');
            });
          });
        });
      }
    }

    var refresh = document.getElementById('ckHistRefreshBtn');
    if (refresh) refresh.addEventListener('click', loadAll);
    loadAll();
    if (checkupState.activeMeta) checkupSetRunning(checkupState.activeMeta);
  }

  window.checkupRenderHistory = checkupRenderHistory;
  window.checkupHistoryBodyHtml = histBodyHtml;
  window.checkupHistorySparklineSvg = histSparklineSvg;
})();