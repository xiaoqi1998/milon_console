// ==================== 测试数据 v4:仪表台外壳 ====================
// 职责:1) 子视图 hash 路由(#seed/<view>);
//       2) 右栏任务卡(当前任务 / 最近任务,见文件后半);
//       3) 徽标 / 进度条 / 时长等小组件(纯函数,seed_runs / seed_overview_v4 复用)。
// 依赖 app.js 的全局:apiFetch / showToast;依赖 seed.js 的全局:seedSwitchTab。
// node 直抽可加载:无顶层 await、无顶层 fetch;初始化由 DOMContentLoaded 守卫 + 元素存在检查。

var SEED_HASH_PREFIX = '#seed/';
var SEED_VIEWS = ['overview', 'generate', 'coverage', 'runs', 'actions'];
var SEED_PRESET_NAMES = { minimal: '极简', standard: '标准', full: '全量' };
var seedShellState = { runs: [], runsAt: 0, current: null, doneKey: '' };

// ---------- 纯函数 ----------

// seedEsc HTML 转义(所有动态文本进 innerHTML 前必须过它)
function seedEsc(s) {
  return String(s == null ? '' : s)
    .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;').replace(/'/g, '&#39;');
}

// seedViewFromHash '#seed/generate' → 'generate';不认识的一律回 ''(回总览)。
// 用 replaceState 写、不监听 hashchange:子视图切换不该在浏览器历史里堆记录。
function seedViewFromHash(hash) {
  var h = String(hash == null ? '' : hash);
  if (h.indexOf(SEED_HASH_PREFIX) !== 0) return '';
  var v = h.slice(SEED_HASH_PREFIX.length);
  return SEED_VIEWS.indexOf(v) >= 0 ? v : '';
}

function seedApplyHash(view) {
  try { history.replaceState(null, '', SEED_HASH_PREFIX + view); } catch (e) { /* file:// 等场景会抛,忽略 */ }
}

// 左栏读数;text 传 null 清空
function seedRailCount(id, text) {
  if (typeof document === 'undefined') return;
  var n = document.getElementById(id);
  if (n) n.textContent = text == null ? '' : String(text);
}

function seedPresetName(key) {
  return SEED_PRESET_NAMES[key] || '自定义';
}

// 旧落盘兼容:completed_with_errors 在新语义(2026-12-10)下后端不再产生,
// 但历史 job 还带着这个值——统一归一为 completed,失败明细由 counts 表达。
function seedNormStatus(status) {
  return status === 'completed_with_errors' ? 'completed' : status;
}

// 任务级收尾档位:'ok' 绿 | 'deferred' 蓝(有待补) | 'failed_partial' 黄(有未达成) |
// 'failed' 红(根基级失败) | 'running' | 'other'。
// 「未达成」数 = failed + fatal;这是 job 级语义,step 级分组(seedGroupSteps)不适用。
function seedFinishLabel(status, counts) {
  var c = counts || {};
  if (status === 'running') return 'running';
  if (status === 'failed') return 'failed';
  if (seedNormStatus(status) === 'completed') {
    // 旧枚举 completed_with_errors 在旧 finish 语义里只由 failed>0 触发——
    // counts 缺失时按「有过失败」保守显示黄,有 counts 则按数字算。
    if ((c.failed || 0) + (c.fatal || 0) > 0) return 'failed_partial';
    if (status === 'completed_with_errors' && !counts) return 'failed_partial';
    if ((c.deferred || 0) > 0) return 'deferred';
    return 'ok';
  }
  return 'other';
}

// 状态 → 徽标配色:完成=绿,待补=蓝,有未达成=黄,根基级失败=红,运行中=琥珀,其余灰
function seedBadgeClass(status, counts) {
  var fin = seedFinishLabel(status, counts);
  if (fin === 'running') return 'b-run';
  if (fin === 'failed') return 'b-err';
  if (fin === 'failed_partial') return 'b-warn';
  if (fin === 'deferred') return 'b-info';
  if (fin === 'ok') return 'b-ok';
  return 'b-mute';
}

// 状态 → 右栏用的短标签(完整文案见 seed_runs.js 的 seedStatusLabel)
function seedStatusShort(status, counts) {
  var fin = seedFinishLabel(status, counts);
  if (fin === 'running') return '运行中';
  if (fin === 'failed') return '失败';
  if (fin === 'failed_partial') {
    var c = counts || {};
    return '完成·' + ((c.failed || 0) + (c.fatal || 0)) + '项未达成';
  }
  if (fin === 'deferred') {
    var c2 = counts || {};
    return '完成·' + (c2.deferred || 0) + '项待补';
  }
  if (fin === 'ok') return '完成';
  return '-';
}

// 毫秒 → '53 秒' | '6 分 46 秒' | '12 分钟' | '1 小时 5 分';非正数 → '—'
function seedFmtDuration(ms) {
  if (!(ms > 0)) return '—';
  var s = Math.round(ms / 1000);
  if (s < 60) return s + ' 秒';
  var m = Math.floor(s / 60), r = s % 60;
  if (m < 60) return r ? (m + ' 分 ' + r + ' 秒') : (m + ' 分钟');
  var h = Math.floor(m / 60);
  m %= 60;
  return h + ' 小时 ' + m + ' 分';
}

// 进度条 + 读数行。p = 快照的 progress:{total,done,percent,action,label,elapsedMs,etaMs}
function seedProgressHtml(p) {
  if (!p || !p.total) return '';
  var pct = Math.max(0, Math.min(100, Number(p.percent) || 0));
  return '<div class="seed-bar"><i style="width:' + pct + '%"></i></div>' +
    '<div class="seed-job-read">' + seedEsc(p.label || p.action || '') + ' · ' +
    (p.done || 0) + ' / ' + p.total + ' · ' + pct + '%</div>';
}

function seedEtaText(p) {
  if (!p) return '';
  var used = '已用 ' + seedFmtDuration(p.elapsedMs);
  return p.etaMs > 0 ? (used + ' · 预计还需 ' + seedFmtDuration(p.etaMs)) : used;
}

// ---------- 右栏:当前任务 / 最近任务 ----------
// 右栏只放摘要;完整的阶段 / 日志 / 报告在「执行记录」页顶部的实时面板里(seedOnJobSnapshot 一并更新)。

// seedFmtTimeShort 'MM-DD HH:mm'(右栏与最近任务用;完整时间见 seed_runs.js 的 seedFmtTime)
function seedFmtTimeShort(ms) {
  if (!ms) return '—';
  var d = new Date(Number(ms));
  function p(n) { return n < 10 ? '0' + n : '' + n; }
  return p(d.getMonth() + 1) + '-' + p(d.getDate()) + ' ' + p(d.getHours()) + ':' + p(d.getMinutes());
}

// seedJobCardHtml 当前任务卡的摘要。运行中:进度条 + 已用/预计;已结束:预设 · 耗时 · 步数,只列非零的延后/失败。
function seedJobCardHtml(snap) {
  if (!snap || !snap.id) return '';
  var counts = (snap.report && snap.report.counts) || null;
  var html = '<div class="seed-job-head"><span class="seed-pill ' + seedBadgeClass(snap.status, counts) + '">' +
    seedStatusShort(snap.status, counts) + '</span><span class="seed-job-preset">' + seedEsc(seedPresetName(snap.preset)) + '</span>' +
    '<span class="mono muted small">' + seedEsc(seedFmtTimeShort(snap.startedAt)) + '</span></div>';
  if (snap.status === 'running') {
    if (snap.progress && snap.progress.total) {
      return html + seedProgressHtml(snap.progress) + '<div class="seed-job-read">' + seedEsc(seedEtaText(snap.progress)) + '</div>';
    }
    return html + '<div class="seed-job-read">启动中…</div>';
  }
  if (!snap.report) {
    // 没有报告(多半是 fatal):只报错误
    return html + (snap.error ? '<div class="seed-job-read">' + seedEsc(snap.error) + '</div>' : '');
  }
  var c = snap.report.counts || {};
  html += '<div class="seed-job-read">' + seedEsc(seedFmtDuration((snap.finishedAt || 0) - (snap.startedAt || 0))) + ' · ' + (c.total || 0) + ' 步<br>';
  var extra = [];
  if (c.deferred > 0) extra.push('延后 ' + c.deferred);
  if (c.failed > 0) extra.push('失败 ' + c.failed);
  if (c.fatal > 0) extra.push('致命 ' + c.fatal);
  html += (extra.length ? extra.join(' · ') : '全部成功') + '</div>';
  if (snap.error) html += '<div class="seed-job-read">' + seedEsc(snap.error) + '</div>';
  return html;
}

function seedRenderJobCard(snap) {
  if (typeof document === 'undefined') return;
  var card = document.getElementById('seedJobCard');
  var body = document.getElementById('seedJobBody');
  var html = seedJobCardHtml(snap);
  if (body) body.innerHTML = html;
  if (card) card.classList.toggle('seed-hide', !html);
}

// seedAsideRunRowHtml 最近任务的一行:状态徽标 + 预设名 + 开始时间,整行可点
function seedAsideRunRowHtml(r) {
  r = r || {};
  return '<li><button type="button" class="seedAsideRun" data-job="' + seedEsc(r.jobId || '') + '">' +
    '<span class="seed-pill ' + seedBadgeClass(r.status, r.counts) + '">' + seedStatusShort(r.status, r.counts) + '</span>' +
    '<span class="seedAsideRun-name">' + seedEsc(seedPresetName(r.preset)) + '</span>' +
    '<span class="mono muted small">' + seedEsc(seedFmtTimeShort(r.startedAt)) + '</span></button></li>';
}

// 点最近任务的一行:切到执行记录页并展开该条。列表每次刷新都重渲,监听挂在容器上
function seedBindAsideRunClick() {
  var box = document.getElementById('seedAsideRuns');
  if (!box || seedBindAsideRunClick.done) return;
  seedBindAsideRunClick.done = true;
  box.addEventListener('click', function (ev) {
    var btn = ev.target && ev.target.closest ? ev.target.closest('[data-job]') : null;
    if (!btn) return;
    if (typeof seedSwitchTab === 'function') seedSwitchTab('runs');
    // force:右栏点进来是「要看这条」,已展开时保持展开而不是收起
    if (typeof seedOpenRun === 'function') seedOpenRun(btn.getAttribute('data-job'), true);
  });
}

function seedRenderAsideRuns(list) {
  list = list || [];
  var box = document.getElementById('seedAsideRuns');
  var card = document.getElementById('seedAsideRunsBox');
  if (card) card.classList.toggle('seed-hide', false);
  if (box) box.innerHTML = list.length ? list.map(seedAsideRunRowHtml).join('') : '<li class="muted">暂无执行记录</li>';
  seedRailCount('seedRailCntRuns', list.length || null);
  seedShellState.runs = list;
  seedBindAsideRunClick();
}

// seedLoadAsideRuns 最近 5 条执行记录。右栏的辅助信息:失败不打扰用户
function seedLoadAsideRuns() {
  return apiFetch('/api/tool/seed/runs?limit=5').then(function (r) { return r.json(); }).then(function (body) {
    if (!body.success || !Array.isArray(body.data)) throw new Error((body && body.message) || 'runs');
    seedShellState.runsAt = Date.now();
    seedRenderAsideRuns(body.data);
  }).catch(function () { /* 静默 */ });
}

// seedOnJobSnapshot 任务快照回调(seed.js 的启动 / 轮询 / 恢复都会调):更新当前任务卡与执行记录页的实时面板。
// 任务结束时刷新两个列表 —— 用户可能正停在执行记录页;同一个结束态只刷一次(恢复流程会重复送达)。
function seedOnJobSnapshot(snap) {
  if (!snap || !snap.id) return;
  seedShellState.current = snap;
  seedRenderJobCard(snap);
  var panel = document.getElementById('seedLivePanel');
  if (panel) panel.style.display = '';
  var prog = document.getElementById('seedLiveProgress');
  if (prog) {
    prog.innerHTML = (snap.status === 'running')
      ? seedProgressHtml(snap.progress) + '<div class="muted small">' + seedEsc(seedEtaText(snap.progress)) + '</div>'
      : '';
  }
  if (snap.status === 'running') return;
  var key = snap.id + '|' + snap.status;
  if (seedShellState.doneKey === key) return;
  seedShellState.doneKey = key;
  if (typeof seedLoadRuns === 'function') seedLoadRuns();
  seedLoadAsideRuns();
}

// ---------- 初始化:hash 路由 + 左栏联动 ----------

// seedSyncRailPhrase 左栏「当前数据集」跟随短语输入框(空 = 默认短语)。
// 短语输入框本身归 seed.js 管(改短语会重算计划),这里只负责读数。
function seedSyncRailPhrase() {
  if (typeof document === 'undefined') return;
  var input = document.getElementById('seedPhrase');
  var out = document.getElementById('seedRailPhrase');
  if (!input || !out) return;
  var v = String(input.value || '').trim();
  out.textContent = v || 'milon-devnet-seed-v1';
}

function seedInitShell() {
  // 打开页面时带 #seed/<view> 就直接进对应子视图(顶层是否在「测试数据」由顶栏决定,这里不切顶层)。
  // 之后子视图切换统一走 seed.js 的 seedSwitchTab,hash 也由它写(左栏点击 / 程序化跳转都一样)
  var v = seedViewFromHash(location.hash);
  if (v && typeof seedSwitchTab === 'function') seedSwitchTab(v);
  // 短语变化 → 左栏读数(seed.js 已另有监听负责重算计划,这里是叠加的第二个监听)
  var phrase = document.getElementById('seedPhrase');
  if (phrase) phrase.addEventListener('input', seedSyncRailPhrase);
  seedSyncRailPhrase();
  // 最近任务(当前任务卡由 seed.js 的任务恢复流程经 seedOnJobSnapshot 提供)
  seedLoadAsideRuns();
}

if (typeof document !== 'undefined' && document.getElementById('seedTabs')) {
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', seedInitShell);
  } else {
    seedInitShell();
  }
}
