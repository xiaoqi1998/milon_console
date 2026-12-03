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

function seedLoadCoverage() {
  if (seedCoverageData) { seedRenderCoverage(); return; }
  apiFetch('/api/tool/seed/coverage').then(function (r) { return r.json(); }).then(function (body) {
    if (!body.success) { showToast(body.message || '覆盖矩阵加载失败', 'error'); return; }
    seedCoverageData = body.data;
    seedRenderCoverage();
  }).catch(function (err) {
    showToast('覆盖矩阵加载失败: ' + err.message, 'error');
  });
}

function seedCoverageFilterValue() {
  var el = document.getElementById('seedCoverageFilter');
  return el ? el.value.trim().toLowerCase() : '';
}

function seedRenderCoverage() {
  var box = document.getElementById('seedCoverageAppList');
  var stat = document.getElementById('seedCoverageStat');
  if (!box || !seedCoverageData) return;
  var d = seedCoverageData;
  if (stat) {
    var pct = d.total > 0 ? Math.round(d.covered / d.total * 100) : 0;
    stat.textContent = '覆盖 ' + d.covered + ' / ' + d.total + '（' + pct + '%）';
  }

  var filter = seedCoverageFilterValue();
  var html = '';
  (d.apps || []).forEach(function (app) {
    var methods = (app.methods || []).filter(function (m) {
      return !filter || m.name.toLowerCase().indexOf(filter) >= 0;
    });
    if (methods.length === 0) return;
    var uncovered = app.total - app.covered;
    html += '<details class="seed-cov-app"' + (uncovered > 0 ? ' open' : '') + '>';
    html += '<summary><span>' + app.app +
      ' <span class="appmeta">' + app.covered + '/' + app.total + ' 已覆盖</span></span>' +
      '<span class="seed-badge ' + (uncovered > 0 ? 'seed-badge-todo' : 'seed-badge-ok') + '">' +
      (uncovered > 0 ? uncovered + ' 待建设' : '全覆盖') + '</span></summary>';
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
          if (!entity) return '<code>' + a + '</code>';
          return '<button class="btn btn-secondary btn-sm seed-cov-goto" data-entity="' +
            entity + '">' + a + '</button>';
        }).join(' ');
      }
      html += '<tr><td>' + m.name + '</td><td>' + m.kind + '</td><td>' +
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
