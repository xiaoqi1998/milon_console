// static/js/seed_gen.js
// 实体生成器:左栏按实体类型分组,右栏按动作参数 schema 渲染表单。
// 提交仍是 {seedPhrase, actions[], runOptions} —— 不新增实体级 API,
// 只是把「动作子集 + targets 收窄」包装成人能看懂的实体语义。

// 实体分组:label 给人看,actions 是构成该实体的原子动作(按顺序)。
var SEED_ENTITY_GROUPS = [
  { key: 'account',    label: '测试账号',  actions: ['acct.faucet', 'acct.did'] },
  { key: 'multisig',   label: '多签账户',  actions: ['ms.pq_owner', 'ms.faucet', 'ms.did', 'ms.create'] },
  { key: 'token',      label: '代币',      actions: ['tok.create', 'tok.mint'] },
  { key: 'sft',        label: 'SFT 集合',  actions: ['sft.create'] },
  { key: 'slot',       label: 'SFT 槽位',  actions: ['sft.slot'] },
  { key: 'vesting',    label: '分配计划',  actions: ['vest.mint_escrow', 'vest.create'] },
  { key: 'vc',         label: 'VC 凭证',   actions: ['vc.issue'] },
  { key: 'compliance', label: '合规代币',  actions: ['cmp.credential_id', 'cmp.create_token', 'cmp.set_mode', 'cmp.add_requirement'] },
];

// 危险(不可逆)动作:按钮红色,不弹确认(用户决策:只标红色)
var SEED_DANGEROUS_ACTIONS = {
  'token.Burn': true, 'token.TransferOwner': true, 'token.AbandonOwner': true,
  'token.Revoke': true, 'token.TransferFreezer': true,
  'sftoken.Burn': true, 'sftoken.TransferOwner': true,
  'sftoken.TransferMintAuthority': true, 'sftoken.TransferFreezeAuthority': true,
  'identity.Deactivate': true, 'identity.RevokeVcAttestation': true,
  'identity.DeactivateOrganization': true,
};

var seedGenCatalog = null;   // {actions: [...], defaults: [...]}
var seedGenSelected = null;  // 当前选中的 group key

function seedIsDangerous(actionId) {
  return !!SEED_DANGEROUS_ACTIONS[actionId];
}

function seedGenSeedPhrase() {
  var el = document.getElementById('seedPhrase');
  return el && el.value.trim() ? el.value.trim() : 'milon-devnet-seed-v1';
}

function seedGenSpec(actionId) {
  if (!seedGenCatalog) return null;
  var list = seedGenCatalog.actions || [];
  for (var i = 0; i < list.length; i++) {
    if (list[i].id === actionId) return list[i];
  }
  return null;
}

function seedLoadGenCatalog() {
  if (seedGenCatalog) { seedRenderEntityNav(); return; }
  apiFetch('/api/tool/seed/actions').then(function (r) { return r.json(); }).then(function (body) {
    seedGenCatalog = (body && body.data) || { actions: [], defaults: [] };
    seedRenderEntityNav();
  }).catch(function (err) {
    showToast('动作目录加载失败: ' + err.message, 'error');
  });
}

function seedRenderEntityNav() {
  var nav = document.getElementById('seedEntityNav');
  if (!nav) return;
  // 右侧读数 = 当前预设下这类实体的数量(来自 /seed/plan 的预取,seed.js 的 seedEntityCountsOf);
  // 计划还没取到时不显示,免得先出一个 0 再跳变
  var counts = (typeof seedEntityCountsOf === 'function') ? seedEntityCountsOf() : {};
  var html = '';
  SEED_ENTITY_GROUPS.forEach(function (g) {
    var n = counts[g.key];
    html += '<button data-entity="' + g.key + '">' + g.label +
      (n == null ? '' : '<span class="cnt">' + n + '</span>') + '</button>';
  });
  nav.innerHTML = html;
  nav.querySelectorAll('button').forEach(function (btn) {
    btn.addEventListener('click', function () {
      seedSelectEntity(btn.getAttribute('data-entity'));
    });
  });
}

function seedSelectEntity(groupKey) {
  seedGenSelected = groupKey;
  document.querySelectorAll('#seedEntityNav button').forEach(function (b) {
    b.classList.toggle('active', b.getAttribute('data-entity') === groupKey);
  });
  var group = null;
  SEED_ENTITY_GROUPS.forEach(function (g) { if (g.key === groupKey) group = g; });
  if (!group) return;
  var title = document.getElementById('seedGenTitle');
  var desc = document.getElementById('seedGenDesc');
  if (title) title.textContent = '生成:' + group.label;
  if (desc) desc.textContent = '动作:' + group.actions.join(' → ');
  seedRenderGenForm(group);
  seedLoadTargets(group);
  var runBtn = document.getElementById('seedGenRun');
  if (runBtn) runBtn.disabled = false;
}

function seedRenderGenForm(group) {
  var box = document.getElementById('seedGenForm');
  if (!box) return;
  var html = '<div class="seed-form-grid">';
  group.actions.forEach(function (actionId) {
    var spec = seedGenSpec(actionId);
    if (!spec) return;
    (spec.params || []).forEach(function (p) {
      if (p.scope && p.scope !== 'plan') return; // 单实体只暴露 plan 级参数
      html += '<div class="seed-form-field">';
      html += '<label>' + p.label + ' <span style="opacity:.6">(' + spec.label + ')</span></label>';
      html += seedParamInputHtml(actionId, p);
      if (p.desc) html += '<span class="hint">' + p.desc + '</span>';
      html += '</div>';
    });
  });
  html += '</div>';
  box.innerHTML = html;
}

function seedParamInputHtml(actionId, p) {
  var id = 'gen_' + actionId.replace(/\./g, '_') + '_' + p.key;
  var val = (p.default !== undefined && p.default !== null) ? p.default : '';
  if (p.type === 'bool') {
    return '<input type="checkbox" id="' + id + '"' + (val ? ' checked' : '') + '>';
  }
  if (p.type === 'enum') {
    var opts = (p.enum || []).map(function (o) {
      return '<option value="' + o + '"' + (o === val ? ' selected' : '') + '>' + o + '</option>';
    }).join('');
    return '<select id="' + id + '">' + opts + '</select>';
  }
  if (p.type === 'stringList' || p.type === 'intList') {
    var txt = Array.isArray(val) ? val.join(',') : val;
    return '<input type="text" id="' + id + '" value="' + txt + '" placeholder="逗号分隔">';
  }
  var type = (p.type === 'string') ? 'text' : 'number';
  return '<input type="' + type + '" id="' + id + '" value="' + val + '">';
}

// seedLoadTargets perTarget 动作可收窄到具体已有实体(2026-12-03 后端支持)。
// 候选来自 /dataset 的 entities;不选 = 作用于计划内全部同类目标。
function seedLoadTargets(group) {
  var box = document.getElementById('seedTargetPicker');
  if (!box) return;
  var perTargetActions = group.actions.filter(function (id) {
    var spec = seedGenSpec(id);
    return spec && spec.perTarget;
  });
  if (perTargetActions.length === 0) { box.style.display = 'none'; box.innerHTML = ''; return; }

  apiFetch('/api/tool/seed/dataset').then(function (r) { return r.json(); }).then(function (body) {
    var datasets = (body && body.data && body.data.datasets) || [];
    var cands = [];
    var ds = (typeof seedPickDataset === 'function') ? seedPickDataset(datasets) : (datasets[0] || null);
    if (ds && ds.entities) {
      var e = ds.entities;
      if (group.key === 'slot') {
        (e.sfts || []).forEach(function (x) {
          if (!x.key) return;
          cands.push(x.key);
          // 槽位级候选:带序号的键原样透传(后端支持 set01|transferable#2)
          (x.slots || []).forEach(function (s) {
            if (!s.scenario) return;
            cands.push(x.key + '|' + s.scenario + (s.index > 1 ? '#' + s.index : ''));
          });
        });
      } else if (group.key === 'vesting') {
        (e.vestings || []).forEach(function (x) { if (x.key) cands.push(x.key); });
      }
    }
    var html = '<label class="vc-card-desc">作用范围</label>' +
      '<select id="seedTargetSel"><option value="">全部同类目标(默认)</option>';
    cands.forEach(function (c) {
      html += '<option value="' + c + '">仅 ' + c + '</option>';
    });
    html += '</select>';
    html += '<div class="vc-card-desc" style="margin-top:4px;font-size:10px">' +
      '不选 = 作用于计划内全部' + group.label + ';选中则只对那一个执行。</div>';
    box.style.display = 'block';
    box.innerHTML = html;
  }).catch(function () { box.style.display = 'none'; });
}

// seedGenPayload 把表单态转成 {seedPhrase, actions[], runOptions}。
function seedGenPayload() {
  var group = null;
  SEED_ENTITY_GROUPS.forEach(function (g) { if (g.key === seedGenSelected) group = g; });
  if (!group) return null;
  var targetSel = document.getElementById('seedTargetSel');
  var target = targetSel ? targetSel.value : '';
  var actions = group.actions.map(function (actionId) {
    var spec = seedGenSpec(actionId);
    var params = {};
    ((spec && spec.params) || []).forEach(function (p) {
      if (p.scope && p.scope !== 'plan') return;
      var el = document.getElementById('gen_' + actionId.replace(/\./g, '_') + '_' + p.key);
      if (!el) return;
      if (p.type === 'bool') { params[p.key] = el.checked; return; }
      if (p.type === 'stringList' || p.type === 'intList') {
        params[p.key] = el.value.split(',').map(function (s) { return s.trim(); }).filter(Boolean);
        return;
      }
      if (p.type === 'string') { params[p.key] = el.value; return; }
      var n = Number(el.value);
      params[p.key] = isNaN(n) ? el.value : n;
    });
    var item = { id: actionId, enabled: true, params: params };
    // 只有 perTarget 动作接受具体实体 key 收窄;不选则走计划内全部同类目标。
    if (target && spec && spec.perTarget) item.targets = [target];
    return item;
  });
  return {
    seedPhrase: seedGenSeedPhrase(),
    actions: actions,
    runOptions: { onError: 'continue', throttleMs: 0 },
  };
}

// seedGenCurlText 生成可复制 curl(含真实私钥由调用方决定,这里只做请求体)。
function seedGenCurlText() {
  var payload = seedGenPayload();
  if (!payload) return '';
  return 'curl -X POST ' + location.origin + '/api/tool/seed \\\n' +
    '  -H "Content-Type: application/json" \\\n' +
    "  -d '" + JSON.stringify(payload) + "'";
}

function seedRunGenJob() {
  var payload = seedGenPayload();
  if (!payload) { showToast('请先选择实体', 'error'); return; }
  var resBox = document.getElementById('seedGenResult');
  apiFetch('/api/tool/seed/plan', {
    method: 'POST', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  }).then(function (r) { return r.json(); }).then(function (planBody) {
    if (!planBody.success) throw new Error(planBody.message || '计划校验失败');
    var planned = (planBody.data && planBody.data.actions) || [];
    if (planned.length > payload.actions.length) {
      showToast('将额外执行 ' + (planned.length - payload.actions.length) + ' 个前置动作', 'info');
    }
    return apiFetch('/api/tool/seed', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
    });
  }).then(function (r) { return r.json(); }).then(function (body) {
    if (!body.success) throw new Error(body.message || '启动失败');
    var jobId = body.data.jobId;
    if (resBox) { resBox.style.display = 'block'; resBox.textContent = '任务 ' + jobId + ' 运行中…'; }
    seedPollGen(jobId, resBox);
  }).catch(function (err) {
    showToast('生成失败: ' + err.message, 'error');
    if (resBox) { resBox.style.display = 'block'; resBox.textContent = '失败: ' + err.message; }
  });
}

function seedPollGen(jobId, resBox) {
  var tries = 0;
  var timer = setInterval(function () {
    tries++;
    apiFetch('/api/tool/seed/status/' + encodeURIComponent(jobId))
      .then(function (r) { return r.json(); }).then(function (body) {
        if (!body.success) { clearInterval(timer); return; }
        var snap = body.data;
        if (snap.status === 'running') {
          if (resBox) resBox.textContent = '任务 ' + jobId + ' 运行中…(' + tries * 2 + 's)';
          return;
        }
        clearInterval(timer);
        var lines = ['状态: ' + snap.status];
        if (snap.error) lines.push('错误: ' + snap.error);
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
        if (resBox) resBox.textContent = lines.join('\n');
        if (typeof refreshSeedOverview === 'function') refreshSeedOverview();
      }).catch(function (err) {
        clearInterval(timer);
        if (resBox) resBox.textContent = '轮询失败: ' + err.message;
      });
  }, 2000);
}

if (typeof document !== 'undefined') {
  document.addEventListener('DOMContentLoaded', function () {
    if (!document.getElementById('seedEntityNav')) return;
    seedLoadGenCatalog();
    var runBtn = document.getElementById('seedGenRun');
    if (runBtn) runBtn.addEventListener('click', seedRunGenJob);
    var previewBtn = document.getElementById('seedGenPreviewBtn');
    if (previewBtn) previewBtn.addEventListener('click', function () {
      var p = seedGenPayload(); if (!p) return;
      var box = document.getElementById('seedGenPreview');
      apiFetch('/api/tool/seed/plan', {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(p),
      }).then(function (r) { return r.json(); }).then(function (b) {
        box.style.display = 'block';
        box.textContent = JSON.stringify(b, null, 2);
      }).catch(function (e) { showToast('预览失败: ' + e.message, 'error'); });
    });
    var curlBtn = document.getElementById('seedGenCurlBtn');
    if (curlBtn) curlBtn.addEventListener('click', function () {
      var box = document.getElementById('seedGenCurl');
      box.style.display = 'block';
      box.textContent = seedGenCurlText();
    });
  });
}
