// ==================== 测试数据 v4:仪表台外壳 ====================
// 职责:1) 子视图 hash 路由(#seed/<view>);
//       2) 右栏任务卡(当前任务 / 最近任务,见文件后半);
//       3) 徽标 / 进度条 / 时长等小组件(纯函数,seed_runs / seed_overview_v4 复用)。
// 依赖 app.js 的全局:apiFetch / showToast;依赖 seed.js 的全局:seedSwitchTab。
// node 直抽可加载:无顶层 await、无顶层 fetch;初始化由 DOMContentLoaded 守卫 + 元素存在检查。

var SEED_HASH_PREFIX = '#seed/';
var SEED_VIEWS = ['overview', 'generate', 'coverage', 'runs', 'actions'];
var SEED_PRESET_NAMES = { minimal: '极简', standard: '标准', full: '全量' };
var seedShellState = { runs: [], runsAt: 0 };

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

// 状态 → 徽标配色:完成=绿,有延后=黄,有失败/失败=红,运行中=琥珀(信号色),其余灰
function seedBadgeClass(status, counts) {
  if (status === 'running') return 'b-run';
  if (status === 'failed' || status === 'completed_with_errors') return 'b-err';
  if (status === 'completed') return (counts && counts.deferred > 0) ? 'b-warn' : 'b-ok';
  return 'b-mute';
}

// 状态 → 右栏用的短标签(完整文案见 seed_runs.js 的 seedStatusLabel)
function seedStatusShort(status, counts) {
  if (status === 'running') return '运行中';
  if (status === 'failed') return '失败';
  if (status === 'completed_with_errors') return '有失败';
  if (status === 'completed') return (counts && counts.deferred > 0) ? '有延后' : '完成';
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
  // 打开页面时带 #seed/<view> 就直接进对应子视图(顶层是否在「测试数据」由顶栏决定,这里不切顶层)
  var v = seedViewFromHash(location.hash);
  if (v && typeof seedSwitchTab === 'function') seedSwitchTab(v);
  // 左栏点选后把子视图写进 hash,刷新/分享链接能回到同一视图
  document.querySelectorAll('#seedTabs [data-seedtab]').forEach(function (b) {
    b.addEventListener('click', function () { seedApplyHash(b.getAttribute('data-seedtab')); });
  });
  // 短语变化 → 左栏读数(seed.js 已另有监听负责重算计划,这里是叠加的第二个监听)
  var phrase = document.getElementById('seedPhrase');
  if (phrase) phrase.addEventListener('input', seedSyncRailPhrase);
  seedSyncRailPhrase();
}

if (typeof document !== 'undefined' && document.getElementById('seedTabs')) {
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', seedInitShell);
  } else {
    seedInitShell();
  }
}
