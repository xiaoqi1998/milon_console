// static/js/seed_runs.js
// 执行记录页:job 已落盘,服务重启后仍可查。
// 表格化(2026-12-09):成功 / 跳过 / 延后 / 预期失败 / 失败分列,状态徽标;点一行展开失败、延后、跳过原因。
// 实时进度面板(#seedLivePanel:阶段 / 日志 / 报告)由 seed.js 的轮询经 seedOnJobSnapshot 更新。

function seedFmtTime(ms) {
  if (!ms) return '-';
  var d = new Date(ms);
  function p(n) { return n < 10 ? '0' + n : '' + n; }
  return d.getFullYear() + '-' + p(d.getMonth() + 1) + '-' + p(d.getDate()) +
    ' ' + p(d.getHours()) + ':' + p(d.getMinutes()) + ':' + p(d.getSeconds());
}

// seedStatusLabel 状态列按 counts 显示中文(后端状态枚举不再直接外露)。
// 2026-12-10 新语义:任务级只有 failed(根基级)/completed 两态;「未达成」数=failed+fatal,
// 有未达成→黄「完成 · N 项未达成」,只有延后→蓝「完成 · N 项待补」;completed_with_errors
// 是旧落盘兼容值,按 completed+failed>0 归一(不再显示「有失败」)。
function seedStatusLabel(status, counts) {
  var fin = (typeof seedFinishLabel === 'function') ? seedFinishLabel(status, counts) : 'other';
  var c = counts || {};
  if (fin === 'running') return '运行中';
  if (fin === 'failed') return '失败';
  if (fin === 'failed_partial') return '完成 · ' + ((c.failed || 0) + (c.fatal || 0)) + ' 项未达成';
  if (fin === 'deferred') return '完成 · ' + (c.deferred || 0) + ' 项待补';
  if (fin === 'ok') return '完成';
  return seedEsc(seedNormStatus(status) || '-');
}

// ---------- 表格 ----------

// seedRunDurationMs 耗时(毫秒);未结束 / 缺值 → null
function seedRunDurationMs(r) {
  if (!r || !r.finishedAt || !r.startedAt) return null;
  return r.finishedAt - r.startedAt;
}

// seedGroupSteps 把步骤分到「失败 / 延后 / 跳过(按原因聚合)」三组。
// expected(预期失败实测)是正常结果,不进任何组。
function seedGroupSteps(steps) {
  var out = { failed: [], deferred: [], skipped: [], other: 0 };
  var byText = {};
  (steps || []).forEach(function (s) {
    s = s || {};
    if (s.status === 'failed' || s.status === 'fatal') out.failed.push(s);
    else if (s.status === 'deferred') out.deferred.push(s);
    else if (s.status === 'skipped') {
      var text = (s.label || s.action || '') + (s.detail ? '(' + s.detail + ')' : '');
      if (!byText[text]) { byText[text] = { text: text, count: 0 }; out.skipped.push(byText[text]); }
      byText[text].count++;
    } else if (s.status !== 'ok' && s.status !== 'expected') out.other++;
  });
  out.skipped.sort(function (a, b) { return b.count - a.count; });
  return out;
}

// 一行步骤(失败 / 延后):动作 · 目标 · 错误
function seedRunStepRowHtml(s) {
  s = s || {};
  return '<div class="seed-run-step"><span class="mono">' + seedEsc(s.action || '') + '</span>' +
    (s.target ? '<span class="mono">' + seedEsc(s.target) + '</span>' : '') +
    (s['class'] ? '<span class="muted small">' + seedEsc(s['class']) + '</span>' : '') +
    (s.error ? '<span class="seed-run-err">' + seedEsc(s.error) + '</span>' : '') +
    (s.detail ? '<span class="muted">' + seedEsc(s.detail) + '</span>' : '') + '</div>';
}

// seedRunDetailHtml 行内展开内容:概览 + 失败 + 延后 + 跳过原因 + 全部步骤(超 60 步时折叠)。
// seedRunAllStepsHtml 全部步骤的明细行(>60 步时懒渲染:点开 <details> 才生成,不在展开时一次塞几百个节点)
function seedRunAllStepsHtml(steps) {
  return '<h4 class="seed-run-h">全部 ' + steps.length + ' 步</h4>' + steps.map(function (s) {
    s = s || {};
    return '<div class="seed-run-step"><span class="seed-run-st seed-st-' + seedEsc(s.status || '') + '">' + seedEsc(s.status || '') + '</span>' +
      '<span class="mono">' + seedEsc(s.action || '') + '</span>' +
      (s.target ? '<span class="mono">' + seedEsc(s.target) + '</span>' : '') +
      (s.txHash ? '<span class="mono muted" title="' + seedEsc(s.txHash) + '">tx=' + seedEsc(String(s.txHash).slice(0, 10)) + '…</span>' : '') +
      (s.error ? '<span class="seed-run-err">' + seedEsc(s.error) + '</span>' : '') +
      (s.detail ? '<span class="muted">' + seedEsc(s.detail) + '</span>' : '') + '</div>';
  }).join('');
}

function seedRunDetailHtml(snap) {
  if (!snap) return '';
  var rep = snap.report || {};
  var steps = rep.steps || [];
  var c = rep.counts || {};
  var g = seedGroupSteps(steps);
  var html = '<div class="seed-run-meta">job <span class="mono">' + seedEsc(snap.id || '') + '</span>' +
    (snap.datasetId ? ' · 数据集 <span class="mono">' + seedEsc(snap.datasetId) + '</span>' : '') +
    (snap.configHash ? ' · 配置 <span class="mono">' + seedEsc(snap.configHash) + '</span>' : '') +
    ' · 共 ' + (c.total == null ? steps.length : c.total) + ' 步</div>';
  if (snap.error) html += '<div class="seed-run-err">' + seedEsc(snap.error) + '</div>';
  if (g.failed.length) {
    html += '<h4 class="seed-run-h">失败的 ' + g.failed.length + ' 步</h4>' + g.failed.map(seedRunStepRowHtml).join('');
  }
  if (g.deferred.length) {
    html += '<h4 class="seed-run-h">延后的 ' + g.deferred.length + ' 步</h4>' + g.deferred.map(seedRunStepRowHtml).join('');
  }
  if (g.skipped.length) {
    html += '<h4 class="seed-run-h">跳过的 ' + g.skipped.reduce(function (n, x) { return n + x.count; }, 0) + ' 步</h4>' +
      g.skipped.map(function (x) {
        return '<div class="seed-run-step"><span>' + seedEsc(x.text) + '</span><span class="mono muted">×' + x.count + '</span></div>';
      }).join('');
  }
  if (g.other) html += '<div class="muted small">另有 ' + g.other + ' 步状态未知</div>';
  if (steps.length) {
    // 步骤多时只出一个占位:点开 <details> 时由 seedRunsLazyAll 按快照补齐(见 seedRunsSetOpen)
    html += steps.length > 60
      ? '<details class="seed-run-all" data-all-steps="1"><summary>全部 ' + steps.length + ' 步(点击展开)</summary></details>'
      : seedRunAllStepsHtml(steps);
  }
  return html;
}

// 懒渲染「全部步骤」:展开 <details> 时才把全部步骤写进去(展开行里已缓存快照)
function seedRunsLazyAll(details) {
  if (!details || details.getAttribute('data-all-steps') !== '1') return;
  var tr = details.closest ? details.closest('tr[data-detail-for]') : null;
  var id = tr ? tr.getAttribute('data-detail-for') : '';
  var snap = seedRunsSnaps[id];
  var steps = snap && snap.report && snap.report.steps;
  if (!steps || !steps.length) return;
  details.innerHTML = '<summary>全部 ' + steps.length + ' 步(点击收起)</summary>' + seedRunAllStepsHtml(steps);
  details.removeAttribute('data-all-steps');
}

// seedRunsRowHtml 一个任务的两行:主行 + 占位的展开行(点击主行时填充并显示)。
// 展开行始终存在:列表重渲后仍能按 data-detail-for 找到它恢复展开状态。
function seedRunsRowHtml(r) {
  r = r || {};
  var c = r.counts || {};
  var dur = seedRunDurationMs(r);
  var bad = (c.failed || 0) + (c.fatal || 0);
  var num = function (n, isBad) {
    return '<td class="num' + (isBad ? ' seed-num-bad' : '') + '">' + (n || 0) + '</td>';
  };
  return '<tr class="seed-run-main" data-job="' + seedEsc(r.jobId || '') + '">' +
    '<td class="seed-run-caret"><span class="seed-caret">▶</span></td>' +
    '<td class="mono">' + seedEsc(seedFmtTime(r.startedAt)) + '</td>' +
    '<td>' + seedEsc(seedPresetName(r.preset)) + '</td>' +
    '<td><span class="seed-pill ' + seedBadgeClass(r.status, c) + '">' + seedStatusLabel(r.status, r.counts) + '</span></td>' +
    num(c.ok) + num(c.skipped) + num(c.deferred) + num(c.expected) + num(bad, bad > 0) +
    '<td class="num">' + (dur == null ? (r.status === 'running' ? '进行中' : '—') : seedEsc(seedFmtDuration(dur))) + '</td>' +
    '<td class="mono muted">' + seedEsc(r.datasetId || '—') + '</td></tr>' +
    '<tr class="seed-detail seed-hide" data-detail-for="' + seedEsc(r.jobId || '') + '"><td colspan="11"></td></tr>';
}

// 已展开的任务(jobId → 快照)与待展开的任务(右栏点进来、列表里还没有这一条)
var seedRunsOpen = {};
var seedRunsPending = '';
var seedRunsSnaps = {};

function seedRunsMainRow(jobId) {
  var rows = document.querySelectorAll('.seed-run-main');
  for (var i = 0; i < rows.length; i++) {
    if (rows[i].getAttribute('data-job') === jobId) return rows[i];
  }
  return null;
}

function seedRunsSetOpen(main, open, html) {
  if (!main) return;
  var detail = main.nextElementSibling;
  main.classList.toggle('seed-open', !!open);
  if (!detail) return;
  if (html != null) { var td = detail.querySelector('td'); if (td) td.innerHTML = html; }
  detail.classList.toggle('seed-hide', !open);
}

// seedRenderRuns 渲染表格;并恢复仍然展开的行(列表刷新 / 从右栏点进来时)
function seedRenderRuns(list) {
  var box = document.getElementById('seedRunsList');
  var stat = document.getElementById('seedRunsStat');
  if (!box) return;
  list = list || [];
  if (stat) stat.textContent = list.length + ' 条(保留 7 天)';
  if (list.length === 0) {
    box.innerHTML = '<div class="vc-card-desc">暂无执行记录</div>';
    return;
  }
  var html = '<div class="seed-tbl-wrap"><table class="seed-tbl seed-runs-tbl"><thead><tr>' +
    '<th class="seed-run-caret"></th><th>开始时间</th><th>预设</th><th>状态</th>' +
    '<th class="num">成功</th><th class="num">跳过</th><th class="num">延后</th><th class="num">预期失败</th><th class="num">失败</th>' +
    '<th class="num">耗时</th><th>数据集</th></tr></thead><tbody>' +
    list.map(seedRunsRowHtml).join('') + '</tbody></table></div>';
  box.innerHTML = html;
  if (typeof seedBindRunsClick === 'function') seedBindRunsClick();
  // 恢复展开:有缓存的快照直接填;任务已不在列表里 / 还没有快照的复位(否则下次要点击两次)
  Object.keys(seedRunsOpen).forEach(function (id) {
    if (!seedRunsOpen[id]) return;
    var main = seedRunsMainRow(id);
    if (!main || !seedRunsSnaps[id]) { seedRunsOpen[id] = false; return; }
    seedRunsSetOpen(main, true, seedRunDetailHtml(seedRunsSnaps[id]));
  });
  if (seedRunsPending) {
    var pend = seedRunsPending;
    seedRunsPending = '';
    if (seedRunsMainRow(pend)) seedOpenRun(pend, true);
  }
}

function seedBindRunsClick() {
  var box = document.getElementById('seedRunsList');
  if (!box || seedBindRunsClick.done) return;
  seedBindRunsClick.done = true;
  box.addEventListener('click', function (ev) {
    var main = ev.target && ev.target.closest ? ev.target.closest('.seed-run-main') : null;
    if (!main) return;
    seedOpenRun(main.getAttribute('data-job'));
  });
  // 「全部步骤」懒渲染:toggle 事件在展开状态变化后触发,不冒泡,所以监听挂在容器上
  box.addEventListener('toggle', function (ev) {
    if (ev.target && ev.target.open) seedRunsLazyAll(ev.target);
  }, true);
}

// seedOpenRun 切换某任务的展开。已展开则收起(force 时保持展开);未展开则取快照(有缓存用缓存)填充展开行。
// 同时把原始文本写进 #seedRunDetail(完整日志 / 步骤文本,便于复制排查)。
// 列表里还没有这一条(右栏点最近任务 / 列表刚被刷新冲掉):记为待展开并触发列表加载,渲染出来后自动展开。
function seedOpenRun(jobId, force) {
  if (!jobId) return;
  var raw = document.getElementById('seedRunDetail');
  var main = seedRunsMainRow(jobId);
  if (!main) {
    seedRunsPending = jobId;
    if (typeof seedLoadRuns === 'function') seedLoadRuns();
    return;
  }
  if (seedRunsOpen[jobId] && !force) {
    seedRunsOpen[jobId] = false;
    seedRunsSetOpen(main, false);
    return;
  }
  seedRunsOpen[jobId] = true;
  seedRunsSetOpen(main, true, '<span class="muted">加载中…</span>');
  var done = function (snap) {
    seedRunsSnaps[jobId] = snap;
    // 加载期间用户可能已收起
    if (seedRunsOpen[jobId]) seedRunsSetOpen(seedRunsMainRow(jobId), true, seedRunDetailHtml(snap));
    seedRunsWriteRaw(raw, snap, jobId);
  };
  if (seedRunsSnaps[jobId]) { done(seedRunsSnaps[jobId]); return; }
  apiFetch('/api/tool/seed/status/' + encodeURIComponent(jobId))
    .then(function (r) { return r.json(); }).then(function (body) {
      if (!body.success) throw new Error(body.message || '加载失败');
      done(body.data);
    }).catch(function (err) {
      seedRunsOpen[jobId] = false;
      seedRunsSetOpen(seedRunsMainRow(jobId), false);
      if (typeof showToast === 'function') showToast('加载失败: ' + (err && err.message || err), 'error');
    });
}

// 原始文本(完整日志与步骤,沿用表格化之前的拼装口径)
function seedRunsWriteRaw(box, snap, jobId) {
  if (!box || !snap) return;
  var lines = [
    'job: ' + (snap.id || jobId),
    '状态: ' + (snap.status || '-'),
    '数据集: ' + (snap.datasetId || '-'),
    '开始: ' + seedFmtTime(snap.startedAt),
    '结束: ' + seedFmtTime(snap.finishedAt),
  ];
  if (snap.error) lines.push('错误: ' + snap.error);
  if (snap.stages) {
    lines.push('', '=== 已完成阶段 ===');
    Object.keys(snap.stages).forEach(function (mod) {
      lines.push(mod + ': ' + (snap.stages[mod] || []).join(', '));
    });
  }
  if (snap.logs && snap.logs.length) {
    lines.push('', '=== 日志 ===');
    lines.push.apply(lines, snap.logs);
  }
  if (snap.report && snap.report.steps) {
    lines.push('', '=== 步骤明细 ===');
    snap.report.steps.forEach(function (s) {
      lines.push((s.status || '') + ' ' + (s.action || '') +
        (s.target ? ':' + s.target : '') +
        (s.txHash ? ' tx=' + s.txHash : '') +
        (s.detail ? ' ' + s.detail : '') +
        (s.error ? ' ERR: ' + s.error : ''));
    });
  }
  box.textContent = lines.join('\n');
  box.style.display = 'block';
}

function seedLoadRuns() {
  apiFetch('/api/tool/seed/runs?limit=20').then(function (r) { return r.json(); }).then(function (body) {
    if (!body.success) { showToast(body.message || '执行记录加载失败', 'error'); return; }
    seedRenderRuns(body.data || []);
  }).catch(function (err) {
    showToast('执行记录加载失败: ' + err.message, 'error');
  });
}

if (typeof document !== 'undefined') {
  document.addEventListener('DOMContentLoaded', function () {
    var btn = document.getElementById('seedRunsRefresh');
    if (btn) btn.addEventListener('click', seedLoadRuns);
  });
}
