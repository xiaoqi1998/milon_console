// static/js/seed_coverage.js
// 方法覆盖矩阵:363 个 IDL 方法 × 已覆盖/待建设。未覆盖置顶(后端已排序)。
// 点已覆盖方法的动作按钮 → 跳「生成」页并选中对应实体。

var seedCoverageData = null;

// 动作 → 实体分组 key,用于从覆盖页跳转到生成页。
var SEED_ACTION_TO_ENTITY = {
  'acct.faucet': 'account', 'acct.did': 'account', 'acct.balance_tiers': 'account',
  'ms.create': 'multisig', 'ms.pq_owner': 'multisig', 'ms.faucet': 'multisig', 'ms.did': 'multisig',
  'tok.create': 'token', 'tok.mint': 'token', 'tok.freeze_demo': 'token',
  'sft.create': 'sft', 'sft.slot': 'slot',
  'sft.post_burn': 'sft', 'sft.post_transfer': 'sft', 'sft.post_freeze': 'sft', 'sft.post_merge': 'sft',
  'sft.post_reject_transfer': 'sft',
  'vest.create': 'vesting', 'vest.mint_escrow': 'vesting', 'vest.claim': 'vesting',
  'vc.issue': 'vc', 'vc.freeze': 'vc', 'vc.revoke': 'vc',
  'cmp.create_token': 'compliance', 'cmp.credential_id': 'compliance',
  'cmp.set_mode': 'compliance', 'cmp.add_requirement': 'compliance',
};

function seedCoverageActionToEntity(actionId) {
  return SEED_ACTION_TO_ENTITY[actionId] || null;
}

// 返回 promise:调用方可以不等待,但测试 / 后续串接能等到结果落地
function seedLoadCoverage() {
  if (seedCoverageData) { seedRenderCoverage(); return Promise.resolve(seedCoverageData); }
  return apiFetch('/api/tool/seed/coverage').then(function (r) { return r.json(); }).then(function (body) {
    if (!body.success) { showToast(body.message || '覆盖矩阵加载失败', 'error'); return null; }
    seedCoverageData = body.data;
    seedRenderCoverage();
    return seedCoverageData;
  }).catch(function (err) {
    showToast('覆盖矩阵加载失败: ' + err.message, 'error');
    return null;
  });
}

function seedCoverageFilterValue() {
  var el = document.getElementById('seedCoverageFilter');
  return el ? el.value.trim().toLowerCase() : '';
}

// seedPct 整数百分比,夹取 0–100;总数为 0 → 0
function seedPct(n, total) {
  n = Number(n); total = Number(total);
  if (!(total > 0) || !(n > 0)) return 0;
  return Math.max(0, Math.min(100, Math.round((n / total) * 100)));
}

// seedCoverageSummaryHtml 汇总条:已覆盖 / 总数 + 进度条 + 覆盖率
function seedCoverageSummaryHtml(d) {
  d = d || {};
  var pct = seedPct(d.covered, d.total);
  return '<div class="seed-covsum"><span class="big">' + seedEsc(d.covered || 0) + ' <span class="muted">' + seedEsc(d.total || 0) + '</span></span>' +
    '<span class="seed-bar"><i style="width:' + pct + '%"></i></span><span class="muted small">已覆盖 ' + pct + '%</span></div>';
}

// seedCoverageRowHtml 每个 app 一行:名字 + 进度条 + 覆盖数 + 徽标;整行是 <details> 的 summary。
function seedCoverageRowHtml(app) {
  app = app || {};
  var covered = app.covered || 0, total = app.total || 0;
  var uncovered = total - covered;
  return '<span class="seed-cov-name"><span class="mono">' + seedEsc(app.app || '') + '</span></span>' +
    '<span class="seed-bar"><i style="width:' + seedPct(covered, total) + '%"></i></span>' +
    '<span class="muted small seed-cov-num">' + covered + ' / ' + total + '</span>' +
    '<span class="seed-badge ' + (uncovered > 0 ? 'seed-badge-todo' : 'seed-badge-ok') + '">' +
    (uncovered > 0 ? uncovered + ' 待建设' : '全覆盖') + '</span>';
}

function seedRenderCoverage() {
  var box = document.getElementById('seedCoverageAppList');
  var summary = document.getElementById('seedCoverageSummary');
  if (!box || !seedCoverageData) return;
  var d = seedCoverageData;
  if (summary) summary.innerHTML = seedCoverageSummaryHtml(d);
  // 左栏「方法覆盖」读数:全量口径,不随过滤变化
  if (typeof seedRailCount === 'function') seedRailCount('seedRailCntCoverage', (d.covered || 0) + '/' + (d.total || 0));

  var filter = seedCoverageFilterValue();
  var html = '';
  (d.apps || []).forEach(function (app) {
    var methods = (app.methods || []).filter(function (m) {
      return !filter || m.name.toLowerCase().indexOf(filter) >= 0;
    });
    if (methods.length === 0) return;
    var uncovered = app.total - app.covered;
    html += '<details class="seed-cov-app"' + (uncovered > 0 ? ' open' : '') + '>';
    html += '<summary>' + seedCoverageRowHtml(app) + '</summary>';
    html += '<table class="seed-tree-table"><thead><tr>' +
      '<th>方法</th><th>类型</th><th>状态</th><th>动作</th></tr></thead><tbody>';
    methods.forEach(function (m) {
      var badge = m.covered
        ? '<span class="seed-badge seed-badge-ok">已覆盖</span>'
        : '<span class="seed-badge seed-badge-todo">待建设</span>';
      var actionCell = '';
      if (m.covered && m.actions && m.actions.length > 0) {
        actionCell = m.actions.map(function (a) {
          var entity = seedCoverageActionToEntity(a);
          if (!entity) return '<code>' + seedEsc(a) + '</code>';
          return '<button class="btn btn-secondary btn-sm seed-cov-goto" data-entity="' +
            seedEsc(entity) + '">' + seedEsc(a) + '</button>';
        }).join(' ');
      }
      // 方法名 / 类型来自 IDL:过转义
      html += '<tr><td>' + seedEsc(m.name) + '</td><td>' + seedEsc(m.kind) + '</td><td>' +
        badge + '</td><td>' + actionCell + '</td></tr>';
    });
    html += '</tbody></table></details>';
  });
  box.innerHTML = html || '<div class="vc-card-desc">无匹配方法</div>';

  box.querySelectorAll('.seed-cov-goto').forEach(function (btn) {
    btn.addEventListener('click', function () {
      seedSwitchTab('generate');
      if (typeof seedSelectEntity === 'function') {
        seedSelectEntity(btn.getAttribute('data-entity'));
      }
    });
  });
}

if (typeof document !== 'undefined') {
  document.addEventListener('DOMContentLoaded', function () {
    var f = document.getElementById('seedCoverageFilter');
    if (f) f.addEventListener('input', seedRenderCoverage);
  });
}
