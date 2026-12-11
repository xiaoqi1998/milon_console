// static/js/seed_coverage.js
// 方法覆盖矩阵:每方法三态——已覆盖 / 已归因不可达(blocker:链端能力或 SDK 缺口,
// 写明为什么) / 待归因(pending,真待建设)。pending 置顶(后端已排序)。
// 点已覆盖方法的动作按钮 → 跳「生成」页并选中对应实体。

// blocker 归因类别的中文标签(与 handler/seed_coverage.go 的八类对齐)
var SEED_COV_BLOCKER_LABELS = {
  'chain_bootstrap_only': '仅链引导期', 'requires_validator_role': '须验证人角色',
  'requires_zk_circuit': 'ZK 电路未开放', 'sdk_idl_missing': 'SDK IDL 缺失',
  'no_signer_accepted': '不收签名者', 'pq_key_required': '须经典曲线密钥',
  'env_not_supported': '环境不支持', 'not_implemented': '待建设',
};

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
  var extra = '';
  if (d.blocked > 0) extra += ' · 已归因不可达 ' + seedEsc(d.blocked);
  if (d.pending > 0) extra += ' · <span class="seed-badge seed-badge-todo">待归因 ' + seedEsc(d.pending) + '</span>';
  return '<div class="seed-covsum"><span class="big">' + seedEsc(d.covered || 0) + ' <span class="muted">' + seedEsc(d.total || 0) + '</span></span>' +
    '<span class="seed-bar"><i style="width:' + pct + '%"></i></span><span class="muted small">已覆盖 ' + pct + '%' + extra + '</span></div>';
}

// seedCoverageRowHtml 每个 app 一行:名字 + 进度条 + 覆盖数 + 徽标;整行是 <details> 的 summary。
function seedCoverageRowHtml(app) {
  app = app || {};
  var covered = app.covered || 0, total = app.total || 0;
  var blocked = app.blocked || 0;
  var pending = total - covered - blocked;
  var badge;
  if (pending > 0) {
    badge = '<span class="seed-badge seed-badge-todo">' + pending + ' 待归因</span>';
  } else if (covered === total) {
    badge = '<span class="seed-badge seed-badge-ok">全覆盖</span>';
  } else {
    badge = '<span class="seed-badge seed-badge-todo">' + blocked + ' 已归因不可达</span>';
  }
  return '<span class="seed-cov-name"><span class="mono">' + seedEsc(app.app || '') + '</span></span>' +
    '<span class="seed-bar"><i style="width:' + seedPct(covered, total) + '%"></i></span>' +
    '<span class="muted small seed-cov-num">' + covered + ' / ' + total + '</span>' + badge;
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
    var pendingN = app.total - app.covered - (app.blocked || 0);
    html += '<details class="seed-cov-app"' + (pendingN > 0 ? ' open' : '') + '>';
    html += '<summary>' + seedCoverageRowHtml(app) + '</summary>';
    html += '<table class="seed-tree-table"><thead><tr>' +
      '<th>方法</th><th>类型</th><th>状态</th><th>动作</th></tr></thead><tbody>';
    methods.forEach(function (m) {
      var badge;
      if (m.covered) {
        badge = '<span class="seed-badge seed-badge-ok">已覆盖</span>';
      } else if (m.blocker) {
        var label = SEED_COV_BLOCKER_LABELS[m.blocker] || m.blocker;
        badge = '<span class="seed-badge seed-badge-todo" title="' + seedEsc(m.blocker) + '">不可达·' + seedEsc(label) + '</span>';
      } else {
        badge = '<span class="seed-badge seed-badge-todo">待归因</span>';
      }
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
