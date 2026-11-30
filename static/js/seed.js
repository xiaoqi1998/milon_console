// ==================== 测试数据构造器 v2(模板 + 全局旋钮)====================
// 依赖 app.js 的全局:apiFetch / $ / el / showToast
// 数据流:DOM → buildSeedCfg() → POST /api/tool/seed/plan(防抖 500ms)→ 计划预览
//        → POST /api/tool/seed → GET /api/tool/seed/status/:id 轮询 → 地址表
// 配置结构与 handler.SeedConfig JSON tag 逐字段对齐(seedPhrase/accounts/multisig/tokens/sft)。
// node 直抽可加载:无顶层 await、无顶层 fetch;初始化由 DOMContentLoaded 守卫 + 元素存在检查。

var SEED_CFG_KEY = 'seedV2Cfg';
var SEED_DEFAULT_PHRASE = 'milon-devnet-seed-v1';
var seedState = { jobId: null, pollTimer: null };
var seedPreviewTimer = null;
var seedTemplateCache = null;

// chips 容器 → 字段映射(data-key 为配置原值,.on 为选中态)
var SEED_CHIPS = {
  seedCurvesChips: { list: ['fndsa512'], field: 'curves' }, // 只产出抗量子 fndsa512(2026-11-26 起经典曲线在校验层被拒)
  seedTiersChips: { list: ['one', 'hundred', 'thousand', 'ten_k'], field: 'balanceTiers' }, // one=1 MIL:2026-11-25 水龙头单次 1 MIL 后唯一零充值档
  seedDecimalsChips: { list: ['0', '1', '2', '3', '4', '5', '6', '7', '8', '9'], field: 'decimals' },
  seedScenariosChips: { list: ['transferable', 'frozen', 'merge', 'burn', 'reject_transfer'], field: 'scenarios' },
};

var SEED_CHIP_LABELS = {
  one: '1 MIL', hundred: '百 MIL', thousand: '千 MIL', ten_k: '万 MIL',
  transferable: '可转移', frozen: '冻结', merge: '合并', burn: '销毁', reject_transfer: '无证拒收',
};

var SEED_MODULE_LABELS = {
  accounts: '账户', multisig: '多签', tokens: '代币', vesting: '分配计划', sft: 'SFT',
  vc: 'VC', compliance: '合规', txs: '交易流',
};

// 初始默认 = 服务端 standard 模板内容(handler.SeedConfigDefaults)
var SEED_DEFAULT_CFG = {
  seedPhrase: SEED_DEFAULT_PHRASE,
  accounts: { count: 8, curves: ['fndsa512'], faucet: true, balanceTiers: ['one'], did: true, vcCert: true },
  multisig: { count: 1, signers: 5, threshold: 3, faucet: true, did: true },
  tokens: { count: 3, decimals: [0, 6, 9], complianceCount: 1, freezeDemo: true },
  sft: { count: 2, slotsPerSft: 2, tokensPerSlot: 3, scenarios: ['transferable', 'frozen', 'merge', 'burn', 'reject_transfer'], postOps: true },
  // 分配计划默认关闭(= 服务端 SeedConfigDefaults);同代币第二笔恒 539,每计划绑一个代币
  vesting: { plans: 0, recipients: 2, names: [], random: false, total: 1000000, initial: 100000, cliffSeconds: 60, periodSeconds: 60, periods: 10, startDelaySeconds: 120, claim: false },
};

// ---------- DOM 读取 ----------

// 本地 getElementById 封装:不依赖 app.js 的 $ —— node 直抽 eval 环境下仅 mock document
function seedEl(id) {
  return document.getElementById(id);
}

function seedInt(id, fallback) {
  var node = seedEl(id);
  var v = node ? parseInt(node.value, 10) : NaN;
  return isNaN(v) ? fallback : v;
}

function seedBool(id) {
  var node = seedEl(id);
  return !!(node && node.checked);
}

// chip 元素来源:浏览器走容器 querySelectorAll;node 直抽环境回退 __chips[id] 注入
function seedChipNodes(id) {
  var box = document.getElementById(id);
  if (box && box.querySelectorAll) {
    return box.querySelectorAll('.chip');
  }
  if (typeof __chips === 'object' && __chips && __chips[id]) {
    return __chips[id];
  }
  return [];
}

function seedChipsVals(id) {
  return Array.prototype.filter.call(seedChipNodes(id), function (n) {
    return n.classList && n.classList.contains('on');
  }).map(function (n) { return n.dataset.key; });
}

// DOM → SeedConfig(字段名与 handler.SeedConfig JSON tag 一致)
function buildSeedCfg() {
  var phrase = seedEl('seedPhrase') ? String(seedEl('seedPhrase').value || '').trim() : '';
  return {
    seedPhrase: phrase || SEED_DEFAULT_PHRASE,
    accounts: {
      count: seedInt('seedAcctCount', 8),
      curves: seedChipsVals('seedCurvesChips'),
      faucet: seedBool('seedAcctFaucet'),
      balanceTiers: seedChipsVals('seedTiersChips'),
      did: seedBool('seedAcctDid'),
      vcCert: seedBool('seedAcctVc'),
    },
    multisig: {
      count: seedInt('seedMsCount', 0),
      signers: seedInt('seedMsSigners', 5),
      threshold: seedInt('seedMsThreshold', 3),
      faucet: seedBool('seedMsFaucet'),
      did: seedBool('seedMsDid'),
    },
    tokens: {
      count: seedInt('seedTokCount', 3),
      decimals: seedChipsVals('seedDecimalsChips').map(Number),
      complianceCount: seedInt('seedCompCount', 0),
      freezeDemo: seedBool('seedFreezeDemo'),
    },
    sft: {
      count: seedInt('seedSftCount', 2),
      slotsPerSft: seedInt('seedSftSlots', 2),
      tokensPerSlot: seedInt('seedSftTokens', 3),
      scenarios: seedChipsVals('seedScenariosChips'),
      postOps: seedBool('seedPostOps'),
    },
    vesting: seedBuildVestCfg(),
  };
}

// 分配计划 DOM → SeedVestingCfg(names 逗号分隔文本 → 数组,空项剔除)
function seedBuildVestCfg() {
  var namesRaw = seedEl('seedVestNames') ? String(seedEl('seedVestNames').value || '') : '';
  var names = namesRaw.split(/[,，\s]+/).filter(function (s) { return s.length > 0; });
  return {
    plans: seedInt('seedVestPlans', 0),
    recipients: seedInt('seedVestRecipients', 2),
    names: names,
    random: seedBool('seedVestRandom'),
    total: seedNum('seedVestTotal', 1000000),
    initial: seedNum('seedVestInitial', 100000),
    cliffSeconds: seedNum('seedVestCliff', 60),
    periodSeconds: seedNum('seedVestPeriodS', 60),
    periods: seedNum('seedVestPeriods', 10),
    startDelaySeconds: seedNum('seedVestStartDelay', 120),
    claim: seedBool('seedVestClaim'),
  };
}

// 大金额输入解析(整数;非法回退默认)
function seedNum(id, fallback) {
  var node = seedEl(id);
  var v = node ? parseInt(node.value, 10) : NaN;
  return isNaN(v) ? fallback : v;
}

// 随机构造勾选 → 金额/周期参数框禁用(服务端走安全范围随机)
function seedVestRandomToggle() {
  var on = seedBool('seedVestRandom');
  ['seedVestTotal', 'seedVestInitial', 'seedVestCliff', 'seedVestPeriodS', 'seedVestPeriods', 'seedVestStartDelay']
    .forEach(function (id) {
      var node = seedEl(id);
      if (node) node.disabled = on;
    });
}

// ---------- DOM 写入(模板/回填) ----------

function seedSetChips(id, values) {
  var box = seedEl(id);
  if (!box) return;
  var set = {};
  (values || []).forEach(function (v) { set[String(v)] = true; });
  Array.prototype.forEach.call(box.querySelectorAll('.chip'), function (chip) {
    chip.classList.toggle('on', !!set[chip.dataset.key]);
  });
}

// SeedConfig 对象 → 填充全部旋钮
function seedFillForm(cfg) {
  if (!cfg) return;
  var a = cfg.accounts || {}, m = cfg.multisig || {}, t = cfg.tokens || {}, s = cfg.sft || {};
  var v = cfg.vesting || {};
  if (seedEl('seedPhrase')) seedEl('seedPhrase').value = cfg.seedPhrase || '';
  if (seedEl('seedAcctCount')) seedEl('seedAcctCount').value = a.count != null ? a.count : 8;
  // 旧缓存里可能存着 secp256k1/ed25519——播种器已只出抗量子,加载时归一到 fndsa512
  var curveVals = (a.curves || []).filter(function (c) {
    return SEED_CHIPS.seedCurvesChips.list.indexOf(c) >= 0;
  });
  if (!curveVals.length) curveVals = ['fndsa512'];
  seedSetChips('seedCurvesChips', curveVals);
  if (seedEl('seedAcctFaucet')) seedEl('seedAcctFaucet').checked = !!a.faucet;
  seedSetChips('seedTiersChips', a.balanceTiers);
  if (seedEl('seedAcctDid')) seedEl('seedAcctDid').checked = !!a.did;
  if (seedEl('seedAcctVc')) seedEl('seedAcctVc').checked = !!a.vcCert;
  if (seedEl('seedMsCount')) seedEl('seedMsCount').value = m.count != null ? m.count : 0;
  if (seedEl('seedMsSigners')) seedEl('seedMsSigners').value = m.signers != null ? m.signers : 5;
  if (seedEl('seedMsThreshold')) seedEl('seedMsThreshold').value = m.threshold != null ? m.threshold : 3;
  if (seedEl('seedMsFaucet')) seedEl('seedMsFaucet').checked = !!m.faucet;
  if (seedEl('seedMsDid')) seedEl('seedMsDid').checked = !!m.did;
  if (seedEl('seedTokCount')) seedEl('seedTokCount').value = t.count != null ? t.count : 3;
  seedSetChips('seedDecimalsChips', seedDecimalsToArr(t.decimals));
  if (seedEl('seedCompCount')) seedEl('seedCompCount').value = t.complianceCount != null ? t.complianceCount : 0;
  if (seedEl('seedFreezeDemo')) seedEl('seedFreezeDemo').checked = !!t.freezeDemo;
  if (seedEl('seedSftCount')) seedEl('seedSftCount').value = s.count != null ? s.count : 2;
  if (seedEl('seedSftSlots')) seedEl('seedSftSlots').value = s.slotsPerSft != null ? s.slotsPerSft : 2;
  if (seedEl('seedSftTokens')) seedEl('seedSftTokens').value = s.tokensPerSlot != null ? s.tokensPerSlot : 3;
  seedSetChips('seedScenariosChips', s.scenarios);
  if (seedEl('seedPostOps')) seedEl('seedPostOps').checked = !!s.postOps;
  if (seedEl('seedVestPlans')) seedEl('seedVestPlans').value = v.plans != null ? v.plans : 0;
  if (seedEl('seedVestRecipients')) seedEl('seedVestRecipients').value = v.recipients != null ? v.recipients : 2;
  if (seedEl('seedVestNames')) seedEl('seedVestNames').value = Array.isArray(v.names) ? v.names.join(',') : '';
  if (seedEl('seedVestRandom')) seedEl('seedVestRandom').checked = !!v.random;
  if (seedEl('seedVestTotal')) seedEl('seedVestTotal').value = v.total != null ? v.total : 1000000;
  if (seedEl('seedVestInitial')) seedEl('seedVestInitial').value = v.initial != null ? v.initial : 100000;
  if (seedEl('seedVestCliff')) seedEl('seedVestCliff').value = v.cliffSeconds != null ? v.cliffSeconds : 60;
  if (seedEl('seedVestPeriodS')) seedEl('seedVestPeriodS').value = v.periodSeconds != null ? v.periodSeconds : 60;
  if (seedEl('seedVestPeriods')) seedEl('seedVestPeriods').value = v.periods != null ? v.periods : 10;
  if (seedEl('seedVestStartDelay')) seedEl('seedVestStartDelay').value = v.startDelaySeconds != null ? v.startDelaySeconds : 120;
  if (seedEl('seedVestClaim')) seedEl('seedVestClaim').checked = !!v.claim;
  seedVestRandomToggle();
}

// Go []uint8 经 encoding/json 序列化为 base64 字符串(如 [0,6] → "AAY="):
// 服务端下发的模板/回显 config 须还原为数字数组再填 chips
function seedDecimalsToArr(v) {
  if (Array.isArray(v)) return v;
  if (typeof v === 'string' && v.length) {
    try {
      var bin = atob(v);
      var out = [];
      for (var i = 0; i < bin.length; i++) out.push(bin.charCodeAt(i));
      return out;
    } catch (e) { return []; }
  }
  return [];
}

function seedRenderChips() {
  Object.keys(SEED_CHIPS).forEach(function (id) {
    var box = seedEl(id);
    if (!box) return;
    box.innerHTML = '';
    SEED_CHIPS[id].list.forEach(function (key) {
      var chip = el('button', { class: 'chip', type: 'button', 'data-key': key, text: SEED_CHIP_LABELS[key] || key });
      chip.addEventListener('click', function () {
        chip.classList.toggle('on');
        refreshSeedPreview();
      });
      box.appendChild(chip);
    });
  });
}

// ---------- 模板条 ----------

function seedRenderTemplateBtns(templates) {
  var box = seedEl('seedTemplateBtns');
  if (!box) return;
  box.innerHTML = '';
  (templates || []).forEach(function (t) {
    var btn = el('button', { class: 'btn btn-secondary btn-sm', type: 'button', title: t.description, text: t.name });
    btn.addEventListener('click', function () { applySeedTemplate(t.key); });
    box.appendChild(btn);
  });
}

function seedLoadTemplates() {
  return apiFetch('/api/tool/seed/templates')
    .then(function (r) { return r.json(); })
    .then(function (body) {
      if (!body.success) { showToast(body.message || '模板拉取失败', 'error'); return null; }
      seedTemplateCache = body.data || [];
      seedRenderTemplateBtns(seedTemplateCache);
      return seedTemplateCache;
    })
    .catch(function (e) { showToast('模板拉取失败: ' + e, 'error'); return null; });
}

// GET templates → 填充 DOM → 立即刷新预览
function applySeedTemplate(key) {
  var use = function (list) {
    var tpl = null;
    (list || []).forEach(function (t) { if (t.key === key) tpl = t; });
    if (!tpl) { showToast('未找到模板: ' + key, 'error'); return; }
    seedFillForm(tpl.config);
    showToast('已应用模板「' + tpl.name + '」', 'success');
    refreshSeedPreview();
  };
  if (seedTemplateCache) { use(seedTemplateCache); return; }
  seedLoadTemplates().then(function (list) { if (list) use(list); });
}

// ---------- 计划预览(防抖 500ms) ----------

function refreshSeedPreview() {
  if (seedPreviewTimer) clearTimeout(seedPreviewTimer);
  seedPreviewTimer = setTimeout(seedPreviewNow, 500);
}

function seedShowErrors(message, errs) {
  var box = seedEl('seedPreview');
  var sumBox = seedEl('seedSummary');
  if (sumBox) sumBox.textContent = '✗ ' + message;
  if (!box) return;
  box.classList.add('is-error');
  var lines = Array.isArray(errs) && errs.length
    ? errs.map(function (e, i) { return (i + 1) + '. ' + e; })
    : [message];
  box.textContent = '✗ ' + message + (Array.isArray(errs) && errs.length ? '(' + errs.length + ' 项)' : '') +
    '\n' + lines.join('\n');
}

function seedRenderSummary(s) {
  var sumBox = seedEl('seedSummary');
  if (!sumBox || !s) return;
  var line = '账号 ' + s.accounts + ' · 多签 ' + s.multisig + ' · 代币 ' + s.tokens + '(合规 ' + s.tokensCompliance + ')' +
    ' · SFT ' + s.sftSets + ' 套 / ' + s.sftSlots + ' slot / ' + s.sftTokens + ' 枚 · 预估交易 ≈ ' + s.txEstimate;
  var warns = s.warnings || [];
  if (seedActionsMode()) {
    line += '\nℹ 动作模式:上述账号/代币/SFT 数是「模板规模」(由旋钮决定),实际执行以动作清单为准';
  }
  if (warns.length) line += '\n⚠ ' + warns.join('\n⚠ ');
  sumBox.textContent = line;
}

function seedRenderPlanTree(plan) {
  var box = seedEl('seedPreview');
  if (!box || !plan) return;
  var L = [];
  L.push('configHash: ' + (plan.configHash || '-') + '   seed 短语: ' + (plan.seedPhrase || ''));
  var accts = ['admin(' + (plan.admin ? plan.admin.curve : '-') + ')'];
  (plan.users || []).forEach(function (u) { accts.push(u.name + '(' + u.curve + ')'); });
  (plan.issuers || []).forEach(function (u) { accts.push(u.name + '(' + u.curve + ')'); });
  L.push('账号(' + accts.length + '): ' + accts.join(', '));
  (plan.multisig || []).forEach(function (m) {
    L.push('多签 ' + m.name + ': 签名者 ' + (m.signerNames || []).join(',') +
      ' 阈值 ' + m.threshold + '/' + (m.signerNames || []).length +
      (m.faucet ? ' 领水✓' : '') + (m.did ? ' DID✓' : ''));
  });
  (plan.tokens || []).forEach(function (t) {
    L.push('代币 ' + t.symbol + '(' + t.name + ') 精度 ' + t.decimals + (t.freezeDemoUser ? ' 冻结演示→' + t.freezeDemoUser : ''));
  });
  (plan.sfts || []).forEach(function (s) {
    var parts = (s.scenarios || []).map(function (sc) {
      return sc.key + '(' + (sc.dists || []).length + ' 枚' + ((sc.postOps || []).length ? ',' + sc.postOps.length + ' 后置' : '') + ')';
    });
    L.push('SFT ' + s.key + '(' + s.symbol + '): ' + parts.join(' / '));
  });
  (plan.vcIssuers || []).forEach(function (v) {
    L.push('VC ' + v.issuerName + ': ' + v.schemaPrefix + '1~' + v.schemaCount + ' → ' + (v.certifies || []).length + ' 人持证');
  });
  if ((plan.vcLifecycle || []).length) {
    L.push('VC 生命周期: ' + plan.vcLifecycle.length + ' 笔(冻结/吊销)');
  }
  (plan.compliance || []).forEach(function (c) {
    L.push('合规 ' + c.symbol + '@' + c.issuerName + ' schema=' + c.schema + ' mode=' + c.mode +
      ';持证 ' + c.certifiedReceiver + ' 可收,无证 ' + c.uncertifiedVictim + ' 拦截实测');
  });
  var txs = plan.txs || {};
  L.push('交易 ' + ((txs.milTransfers || []).length) + ' 笔互转 + 批量分发 + ' + ((txs.failures || []).length) + ' 笔预期失败');
  box.textContent = L.join('\n');
}

function seedPreviewNow() {
  seedPreviewTimer = null;
  var cfg = buildSeedCfg();
  try { localStorage.setItem(SEED_CFG_KEY, JSON.stringify(cfg)); } catch (e) { /* 隐私模式/配额满不阻塞 */ }
  apiFetch('/api/tool/seed/plan', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(seedPlanPayload(cfg)),
  }).then(function (r) { return r.json(); })
    .then(function (body) {
      if (!body.success) {
        seedShowErrors(body.message || '计划生成失败', body.data);
        return;
      }
      var box = seedEl('seedPreview');
      if (box) box.classList.remove('is-error');
      seedRenderSummary(body.data.summary);
      seedRenderPlanTree(body.data.plan);
      seedRenderActionTrace(body.data.actions);
      // 计划缓存给总览 VC/多签/代币卡补规格信息(seed_overview.js 加载时存在)
      if (typeof seedOverviewState === 'object' && seedOverviewState) {
        seedOverviewState.plan = body.data.plan;
      }
    })
    .catch(function (e) { seedShowErrors('预览请求失败: ' + e, null); });
}

// 预览/启动共用请求体:动作模式下附带全量动作态与执行策略
function seedPlanPayload(cfg) {
  var payload = { config: cfg };
  var acts = seedCollectActions();
  if (acts) {
    payload.actions = acts;
    payload.runOptions = seedCollectRunOptions();
  }
  return payload;
}

// 服务端回传的「实际会执行」的动作清单(已补前置/已排序),与本地勾选对比后提示差异
function seedRenderActionTrace(actions) {
  var box = seedEl('seedActionsStat');
  if (!box || !Array.isArray(actions)) return;
  var total = seedCatalog && seedCatalog.actions ? seedCatalog.actions.length : 0;
  var picked = Object.keys(seedActState).filter(function (k) { return seedActState[k].enabled; }).length;
  var auto = actions.filter(function (a) { return seedActState[a.id] && !seedActState[a.id].enabled; })
    .map(function (a) { return a.id; });
  var line = '实跑 ' + actions.length + ' 项 / 已勾 ' + picked + ' 项 / 共 ' + total + ' 项';
  if (auto.length) line += ' · 自动补前置 ' + auto.length + ' 项: ' + auto.join(', ');
  box.textContent = line;
}

// ---------- 启动 + 轮询 ----------

function seedBeginJob(jobId) {
  seedState.jobId = jobId;
  if (seedEl('seedJobId')) seedEl('seedJobId').textContent = jobId;
  if (seedEl('seedStatus')) seedEl('seedStatus').textContent = 'running';
  if (seedEl('seedStages')) seedEl('seedStages').textContent = '启动中…';
  var log = seedEl('seedLog');
  if (log) { log.textContent = ''; log.classList.remove('is-error'); }
  if (seedEl('seedAddrBox')) seedEl('seedAddrBox').style.display = 'none';
  if (seedEl('seedReport')) seedEl('seedReport').style.display = 'none';
  seedPoll();
}

function seedPoll() {
  if (!seedState.jobId) return;
  apiFetch('/api/tool/seed/status/' + encodeURIComponent(seedState.jobId))
    .then(function (r) { return r.json(); })
    .then(function (body) {
      if (!body.success) {
        showToast(body.message || '进度查询失败', 'error');
        seedState.jobId = null;
        return;
      }
      var d = body.data;
      if (seedEl('seedStatus')) seedEl('seedStatus').textContent = d.status || '';
      var stageBox = seedEl('seedStages');
      if (stageBox) {
        stageBox.textContent = Object.keys(d.stages || {}).sort().map(function (m) {
          var names = d.stages[m] || [];
          return (SEED_MODULE_LABELS[m] || m) + ': ' + names.length + ' 阶段 — ' + names.join(' / ');
        }).join('\n') || '(尚未落盘)';
      }
      var logBox = seedEl('seedLog');
      if (logBox) {
        var logs = (d.logs || []).join('\n');
        if (logBox.textContent !== logs) {
          logBox.textContent = logs;
          logBox.scrollTop = logBox.scrollHeight;
        }
      }
      if (d.status === 'completed' || d.status === 'completed_with_errors' || d.status === 'failed') {
        seedState.jobId = null;
        if (seedEl('seedJobId')) seedEl('seedJobId').textContent = '—';
        seedRenderReport(d.report, d.assets, d.actions);
        if (d.status === 'failed') {
          showToast('播种中止: ' + (d.error || ''), 'error');
          if (logBox) logBox.classList.add('is-error');
        } else if (d.status === 'completed_with_errors') {
          showToast('播种完成,但有 ' + ((d.report && d.report.counts && d.report.counts.failed) || 0) +
            ' 项失败(数据已尽量写入,详见报告)', 'warning');
          seedRenderAddrTable(d.accounts || {});
          if (typeof refreshSeedOverview === 'function') refreshSeedOverview();
        } else {
          showToast('播种完成 ✓', 'success');
          seedRenderAddrTable(d.accounts || {});
          if (typeof refreshSeedOverview === 'function') refreshSeedOverview();
        }
        return;
      }
      seedState.pollTimer = setTimeout(seedPoll, 2000);
    })
    .catch(function () { seedState.pollTimer = setTimeout(seedPoll, 3000); });
}

// 执行报告 + 链上资产清单(report.json / assets.json 的页面镜像)
function seedRenderReport(rep, assets, actions) {
  var box = seedEl('seedReport');
  if (!box || !rep) return;
  var L = [];
  var c = rep.counts || {};
  var dur = (rep.finishedAt && rep.startedAt) ? Math.round((rep.finishedAt - rep.startedAt) / 1000) : 0;
  L.push('状态: ' + rep.status + (dur ? '  耗时 ' + dur + 's' : '') + '  configHash ' + (rep.configHash || '-'));
  L.push('明细: ok ' + (c.ok || 0) + ' · 跳过 ' + (c.skipped || 0) + ' · 延后 ' + (c.deferred || 0) +
    ' · 预期失败 ' + (c.expected || 0) + ' · 失败 ' + (c.failed || 0) +
    (c.fatal ? ' · 致命 ' + c.fatal : '') + ' / 共 ' + (c.total || 0) + ' 项');

  var fails = (rep.steps || []).filter(function (s) { return s.status === 'failed' || s.status === 'fatal'; });
  if (fails.length) {
    L.push('');
    L.push('失败条目(其余见 data/seed_report.json):');
    fails.slice(0, 20).forEach(function (s) {
      L.push('  ✗ ' + s.action + (s.target ? '(' + s.target + ')' : '') +
        ' [' + (s['class'] || '-') + (s.attempts > 1 ? ' x' + s.attempts + ' 次' : '') + '] ' +
        (s.error || ''));
    });
    if (fails.length > 20) L.push('  … 另 ' + (fails.length - 20) + ' 条');
  }

  if (assets) {
    var slotCount = 0, tokenCount = 0;
    (assets.sfts || []).forEach(function (s) {
      slotCount += (s.slots || []).length;
      (s.slots || []).forEach(function (sl) { tokenCount += (sl.tokenIds || []).length; });
    });
    L.push('');
    L.push('链上资产: 账号 ' + Object.keys(assets.accounts || {}).length +
      ' · 多签 ' + (assets.multisig || []).length +
      ' · 代币 ' + (assets.tokens || []).length +
      ' · SFT ' + (assets.sfts || []).length + ' 套 / ' + slotCount + ' slot / ' + tokenCount + ' 枚' +
      ' · 计划 ' + (assets.vestings || []).length +
      ' · 凭证 ' + (assets.credentials || []).length +
      ' · 合规 ' + (assets.compliance || []).length +
      ' · 交易 ' + (assets.txCount || 0) + ' 笔');
  }
  if (actions && actions.length) L.push('执行动作 ' + actions.length + ' 项');
  L.push('');
  L.push('产物: data/seed_report.json · data/seed_assets.json');
  box.textContent = L.join('\n');
  box.style.display = '';
}

function seedRenderAddrTable(accounts) {
  var box = seedEl('seedAddrTable');
  var card = seedEl('seedAddrBox');
  if (!box || !card) return;
  var keys = Object.keys(accounts);
  box.textContent = keys.length
    ? keys.map(function (k) { return String(k).padEnd(24, ' ') + ' ' + accounts[k]; }).join('\n')
    : '(无地址返回)';
  card.style.display = '';
}

function seedCopyTable() {
  var box = seedEl('seedAddrTable');
  var text = box ? box.textContent : '';
  if (!text || text === '-' || text === '(无地址返回)') { showToast('暂无地址表', 'warning'); return; }
  if (navigator.clipboard) {
    navigator.clipboard.writeText(text).then(function () { showToast('已复制', 'success'); });
  } else {
    showToast('浏览器不支持剪贴板', 'warning');
  }
}

// 先 GET plan 校验(失败显示错误列表);txEstimate 超阈值弹确认;POST 启动 + 轮询
// 阈值 100:实测内置模板预估 极简 19 / 标准 87 / 全量 136——须让全量触发确认
function startSeedJob() {
  if (seedState.jobId) { showToast('已有任务在跑: ' + seedState.jobId, 'warning'); return; }
  var cfg = buildSeedCfg();
  apiFetch('/api/tool/seed/plan', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(seedPlanPayload(cfg)),
  }).then(function (r) { return r.json(); })
    .then(function (body) {
      if (!body.success) {
        seedShowErrors(body.message || '配置校验失败', body.data);
        showToast('配置校验失败,详见计划预览错误列表', 'error');
        return null;
      }
      var summary = (body.data && body.data.summary) || {};
      // 动作模式下以「实跑动作数」为准:summary.txEstimate 是按模板规模算的,只作参考,
      // 拿它当阈值会误拦(只勾 3 个动作却提示 87 笔)。
      var actMode = !!seedActionsMode();
      var actCount = ((body.data && body.data.actions) || []).length;
      var est = actMode ? actCount : (summary.txEstimate || 0);
      var threshold = actMode ? 20 : 100;
      if (est > threshold &&
          !window.confirm(actMode
            ? '将执行 ' + est + ' 项动作(含自动补前置),确认开始播种?'
            : '预计 ' + est + ' 笔链上交易,写入数据量大且耗时较长。确认开始播种?')) {
        return null;
      }
      var payload = seedPlanPayload(cfg);
      if (seedBool('seedReset')) payload.reset = true;
      if (payload.runOptions) payload.runOptions.reset = payload.runOptions.reset || seedBool('seedReset');
      return apiFetch('/api/tool/seed', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload),
      }).then(function (r) { return r.json().then(function (b) { return { code: r.status, body: b }; }); })
        .then(function (res) {
          if (res.code === 202 && res.body.success) {
            seedBeginJob(res.body.data.jobId);
            // 账号固定保护:记住本次成功启动的短语(总览回填 + 短语漂移警告的基准)
            if (typeof seedRememberPhrase === 'function') seedRememberPhrase(cfg.seedPhrase);
            if (typeof refreshSeedOverview === 'function') refreshSeedOverview();
            showToast('播种任务已启动', 'success');
          } else {
            // 409(已有任务在跑)等失败:服务端 409 的 data 为 nil,直接显示错误 message
            showToast(res.body.message || '启动失败', 'error');
            if (Array.isArray(res.body.data) && res.body.data.length) {
              seedShowErrors(res.body.message || '启动失败', res.body.data);
            }
          }
        });
    })
    .catch(function (e) { showToast('启动失败: ' + e, 'error'); });
}

// ==================== 动作编排(有序目录 + 开关 + 参数)====================
// 数据来源:GET /api/tool/seed/actions → {actions:[spec], defaults:[{id,enabled,params}], ...}
// 页面只做三件事:按 order 列清单、每行一个开关、参数按 schema 自动长输入框——
// 新增动作时后端注册一条,前端无需改动。
// 执行时把全量动作态发给服务端,由 seedNormalizeActions 补前置/校验/排序。

var SEED_ACT_KEY = 'seedV3Actions';
var seedCatalog = null;   // GET /actions 原始响应
var seedActState = {};    // id → { enabled:bool, params:object }

function seedActBox() { return seedEl('seedActionList'); }

function seedActionsMode() {
  var n = seedEl('seedUseActions');
  return !!(n && n.checked);
}

// 参数输入框 id(动作 id 含 '.'，换成 '_' 才能当 DOM id)
function seedParamId(actionId, key) {
  return 'seedP_' + String(actionId).replace(/[^a-zA-Z0-9]/g, '_') + '_' + key;
}

function seedLoadCatalog() {
  return apiFetch('/api/tool/seed/actions')
    .then(function (r) { return r.json(); })
    .then(function (body) {
      if (!body.success) { showToast(body.message || '动作目录拉取失败', 'error'); return null; }
      seedCatalog = body.data || {};
      seedInitActState();
      seedRenderActionList();
      return seedCatalog;
    })
    .catch(function (e) { showToast('动作目录拉取失败: ' + e, 'error'); return null; });
}

// 初始动作态:优先本地缓存(用户上次的勾选),否则用服务端 defaults(等价于 standard 模板)
function seedInitActState() {
  var cached = null;
  try { cached = JSON.parse(localStorage.getItem(SEED_ACT_KEY) || 'null'); } catch (e) { cached = null; }
  var defs = {};
  ((seedCatalog && seedCatalog.defaults) || []).forEach(function (d) { defs[d.id] = d; });
  seedActState = {};
  ((seedCatalog && seedCatalog.actions) || []).forEach(function (spec) {
    var c = cached && cached[spec.id];
    var d = defs[spec.id] || {};
    seedActState[spec.id] = {
      enabled: c && typeof c.enabled === 'boolean' ? c.enabled : !!d.enabled,
      params: Object.assign({}, d.params || {}, (c && c.params) || {}),
    };
  });
}

function seedSaveActState() {
  try { localStorage.setItem(SEED_ACT_KEY, JSON.stringify(seedActState)); } catch (e) { /* 存不下不阻塞 */ }
}

// 勾某动作时递归勾上它的前置(前端即时反馈;服务端 normalize 仍会二次补全并校验)
function seedCheckWithRequires(id, seen) {
  if (!seedActState[id] || (seen && seen[id])) return;
  seen = seen || {};
  seen[id] = true;
  (seedCatalog.actions || []).forEach(function (spec) {
    if (spec.id === id) (spec.requires || []).forEach(function (req) {
      if (seedActState[req]) { seedActState[req].enabled = true; seedCheckWithRequires(req, seen); }
    });
  });
}

// 参数控件:类型直接决定控件形态(这是「页面难度不大」的实现点——一枚通用渲染器)
function seedParamInput(spec, p) {
  var id = seedParamId(spec.id, p.key);
  var val = seedActState[spec.id].params[p.key];
  if (val === undefined || val === null) val = p['default'];
  var attrs = { id: id, 'data-act': spec.id, 'data-key': p.key };
  if (p.type === 'bool') {
    var ba = Object.assign({ type: 'checkbox' }, attrs);
    if (val) ba.checked = 'checked'; // 注意:setAttribute('checked','false') 仍算勾选,只能在真时写
    return el('input', ba);
  }
  if (p.type === 'enum') {
    var sel = el('select', attrs);
    (p.enum || []).forEach(function (opt) {
      var o = el('option', { value: opt, text: opt });
      if (String(val) === String(opt)) o.selected = true;
      sel.appendChild(o);
    });
    return sel;
  }
  if (p.type === 'int' || p.type === 'uint') {
    return el('input', Object.assign({ type: 'number', step: '1', value: val == null ? '' : val }, attrs,
      p.min != null ? { min: p.min } : {}, p.max != null ? { max: p.max } : {}));
  }
  if (p.type === 'intList' || p.type === 'stringList') {
    var txt = Array.isArray(val) ? val.join(',') : (val == null ? '' : String(val));
    return el('input', Object.assign({ type: 'text', value: txt, placeholder: '逗号分隔' }, attrs));
  }
  return el('input', Object.assign({ type: 'text', value: val == null ? '' : String(val) }, attrs));
}

function seedRenderActionList() {
  var box = seedActBox();
  if (!box || !seedCatalog) return;
  box.innerHTML = '';
  var specs = (seedCatalog.actions || []).slice().sort(function (a, b) { return a.order - b.order; });
  var moduleLabel = {};
  ((seedCatalog.modules) || []).forEach(function (m) { moduleLabel[m.key || m] = m.label || m.key || m; });

  specs.forEach(function (spec) {
    var st = seedActState[spec.id] || { enabled: false, params: {} };
    var params = spec.params || [];

    var row = el('div', { style: 'padding:2px 0' });
    var head = el('div', { style: 'display:flex;gap:8px;align-items:center;padding:7px 2px;flex-wrap:wrap' });
    var chkAttrs = { type: 'checkbox', style: 'width:16px;height:16px;flex:0 0 auto' };
    if (st.enabled) chkAttrs.checked = 'checked'; // 同上:false 不能写成属性
    var chk = el('input', chkAttrs);
    chk.addEventListener('change', function () {
      seedActState[spec.id].enabled = chk.checked;
      if (chk.checked) seedCheckWithRequires(spec.id, {});
      seedSaveActState();
      seedRenderActionList();
      refreshSeedPreview();
    });
    head.appendChild(chk);
    head.appendChild(el('span', { text: String(spec.order).padStart(2, '0'), style: 'opacity:.5;font-variant-numeric:tabular-nums;font-size:12px' }));
    head.appendChild(el('span', {
      text: (SEED_MODULE_LABELS[spec.module] || spec.module),
      style: 'font-size:11px;padding:1px 6px;border-radius:9px;background:rgba(120,140,180,.18);flex:0 0 auto',
    }));
    head.appendChild(el('span', { text: spec.label, style: 'font-weight:600' + (st.enabled ? '' : ';opacity:.55') }));
    head.appendChild(el('code', { text: spec.id, style: 'font-size:11px;opacity:.5' }));
    if ((spec.targetKinds || []).length) {
      head.appendChild(el('span', { text: '→ ' + spec.targetKinds.join('/'), style: 'font-size:11px;opacity:.6' }));
    }
    if (spec.assertion) head.appendChild(el('span', { text: '断言', style: 'font-size:11px;color:#e0a94a' }));
    if (spec.critical) head.appendChild(el('span', { text: '关键', style: 'font-size:11px;color:#e06c6c' }));
    row.appendChild(head);

    if (spec.desc) {
      row.appendChild(el('div', { text: spec.desc, style: 'font-size:11px;opacity:.55;padding:0 2px 0 26px' }));
    }

    if (params.length) {
      var grid = el('div', { style: 'display:none;gap:10px;flex-wrap:wrap;padding:4px 2px 8px 26px' });
      params.forEach(function (p) {
        var field = el('label', { style: 'display:flex;gap:5px;align-items:center;font-size:12px;opacity:.85' });
        field.appendChild(el('span', { text: p.label }));
        var input = seedParamInput(spec, p);
        input.addEventListener('change', function () {
          var v = seedReadParamValue(p, input);
          if (v === undefined) delete seedActState[spec.id].params[p.key];
          else seedActState[spec.id].params[p.key] = v;
          seedSaveActState();
          refreshSeedPreview();
        });
        field.appendChild(input);
        if (p.unit) field.appendChild(el('span', { text: p.unit, style: 'opacity:.6' }));
        if (p.min != null || p.max != null) {
          field.appendChild(el('span', {
            text: '(' + (p.min != null ? p.min : '') + '~' + (p.max != null ? p.max : '') + ')',
            style: 'font-size:10px;opacity:.45',
          }));
        }
        grid.appendChild(field);
      });
      row.appendChild(grid);

      var toggle = el('button', { class: 'btn btn-secondary btn-sm', type: 'button', text: '参数 ' + params.length, style: 'margin-left:auto' });
      toggle.addEventListener('click', function () {
        var open = grid.style.display !== 'none' && grid.style.display !== '';
        grid.style.display = open ? 'none' : 'flex';
        toggle.textContent = (open ? '参数 ' : '收起参数 ') + params.length;
      });
      head.appendChild(toggle);
    }

    row.appendChild(el('div', { style: 'border-bottom:1px dashed rgba(120,140,180,.18)' }));
    box.appendChild(row);
  });
  seedUpdateActStat();
}

function seedReadParamValue(p, node) {
  if (p.type === 'bool') return !!node.checked;
  if (p.type === 'int' || p.type === 'uint') {
    var n = parseInt(node.value, 10);
    return isNaN(n) ? undefined : n;
  }
  if (p.type === 'intList') {
    var il = String(node.value || '').split(/[,，\s]+/).filter(function (s) { return s.length; });
    var nums = il.map(Number).filter(function (x) { return !isNaN(x); });
    return nums.length ? nums : undefined;
  }
  if (p.type === 'stringList') {
    var sl = String(node.value || '').split(/[,，\s]+/).filter(function (s) { return s.length; });
    return sl.length ? sl : undefined;
  }
  return String(node.value == null ? '' : node.value);
}

function seedUpdateActStat() {
  var box = seedEl('seedActionsStat');
  if (!box || !seedCatalog) return;
  var total = (seedCatalog.actions || []).length;
  var on = Object.keys(seedActState).filter(function (k) { return seedActState[k].enabled; }).length;
  box.textContent = '已勾 ' + on + ' / ' + total + ' 项' + (on === 0 ? '（全关 = 不会执行任何动作）' : '');
}

// 本地动作态 → 请求体 actions(全量下发,enabled=false 的由服务端过滤)
function seedCollectActions() {
  if (!seedCatalog || !seedActionsMode()) return null;
  var out = [];
  ((seedCatalog.actions) || []).forEach(function (spec) {
    var st = seedActState[spec.id];
    if (!st) return;
    var item = { id: spec.id, enabled: !!st.enabled };
    var keys = Object.keys(st.params || {});
    if (keys.length) item.params = st.params;
    if (spec.critical) item.critical = true;
    out.push(item);
  });
  return out;
}

function seedCollectRunOptions() {
  var o = {};
  if (seedEl('seedOnError')) o.onError = seedEl('seedOnError').value === 'stop' ? 'stop' : 'continue';
  if (seedEl('seedRetries')) o.transientRetries = seedInt('seedRetries', 3);
  if (seedEl('seedThrottle')) o.throttleMs = seedInt('seedThrottle', 0);
  if (seedEl('seedDryRun')) o.dryRun = seedBool('seedDryRun');
  if (seedBool('seedReset')) o.reset = true;
  return o;
}

// 快捷操作:全开 / 全关 / 恢复标准预设
function seedSetAllActions(on) {
  Object.keys(seedActState).forEach(function (k) { seedActState[k].enabled = !!on; });
  seedSaveActState();
  seedRenderActionList();
  refreshSeedPreview();
}

function seedResetActionsToDefaults() {
  seedInitActStateFromDefaults();
  seedSaveActState();
  seedRenderActionList();
  refreshSeedPreview();
  showToast('已恢复标准预设', 'success');
}

function seedInitActStateFromDefaults() {
  var defs = {};
  ((seedCatalog && seedCatalog.defaults) || []).forEach(function (d) { defs[d.id] = d; });
  seedActState = {};
  ((seedCatalog && seedCatalog.actions) || []).forEach(function (spec) {
    var d = defs[spec.id] || {};
    seedActState[spec.id] = { enabled: !!d.enabled, params: Object.assign({}, d.params || {}) };
  });
}

function seedInitActionPanel() {
  if (seedEl('seedActionsAll')) seedEl('seedActionsAll').addEventListener('click', function () { seedSetAllActions(true); });
  if (seedEl('seedActionsNone')) seedEl('seedActionsNone').addEventListener('click', function () { seedSetAllActions(false); });
  if (seedEl('seedActionsPreset')) seedEl('seedActionsPreset').addEventListener('click', seedResetActionsToDefaults);
  if (seedEl('seedUseActions')) seedEl('seedUseActions').addEventListener('change', function () {
    refreshSeedPreview();
  });
  ['seedOnError', 'seedRetries', 'seedThrottle', 'seedDryRun'].forEach(function (id) {
    var n = seedEl(id);
    if (n) n.addEventListener('change', refreshSeedPreview);
  });
  seedLoadCatalog();
}

// ---------- localStorage 保存/回填 ----------

function seedRestoreLast() {
  var raw = null;
  try { raw = localStorage.getItem(SEED_CFG_KEY); } catch (e) { return false; }
  if (!raw) return false;
  try {
    var cfg = JSON.parse(raw);
    if (cfg && cfg.accounts && cfg.tokens && cfg.sft) {
      seedFillForm(cfg);
      return true;
    }
  } catch (e) { /* 坏 JSON 走默认 */ }
  return false;
}

// ---------- 初始化(DOMContentLoaded 守卫,node eval 下无锚点则不绑定) ----------

function initSeedView() {
  seedRenderChips();
  if (!seedRestoreLast()) seedFillForm(SEED_DEFAULT_CFG);
  seedInitActionPanel();
  // 账号固定保护:优先回填上次成功播种的短语(同短语 = 同账号,避免 localStorage 旧旋钮把短语带偏)
  if (typeof seedPreferredPhrase === 'function') {
    var lastPhrase = seedPreferredPhrase();
    if (lastPhrase && seedEl('seedPhrase') && seedEl('seedPhrase').value !== lastPhrase) {
      seedEl('seedPhrase').value = lastPhrase;
    }
  }
  seedLoadTemplates();
  // 数字/短语输入 → 防抖预览
  ['seedAcctCount', 'seedMsCount', 'seedMsSigners', 'seedMsThreshold',
    'seedTokCount', 'seedCompCount', 'seedSftCount', 'seedSftSlots', 'seedSftTokens', 'seedPhrase',
    'seedVestPlans', 'seedVestRecipients', 'seedVestTotal', 'seedVestInitial',
    'seedVestCliff', 'seedVestPeriodS', 'seedVestPeriods', 'seedVestStartDelay'
  ].forEach(function (id) {
    var node = seedEl(id);
    if (node) node.addEventListener('input', refreshSeedPreview);
  });
  // 开关 → 防抖预览
  ['seedAcctFaucet', 'seedAcctDid', 'seedAcctVc', 'seedMsFaucet', 'seedMsDid', 'seedFreezeDemo', 'seedPostOps', 'seedReset',
    'seedVestRandom', 'seedVestClaim']
    .forEach(function (id) {
      var node = seedEl(id);
      if (node) node.addEventListener('change', refreshSeedPreview);
    });
  // 随机构造勾选 → 参数框禁用切换
  if (seedEl('seedVestRandom')) seedEl('seedVestRandom').addEventListener('change', seedVestRandomToggle);
  if (seedEl('seedStartBtn')) seedEl('seedStartBtn').addEventListener('click', startSeedJob);
  if (seedEl('seedAddrCopy')) seedEl('seedAddrCopy').addEventListener('click', seedCopyTable);
  refreshSeedPreview();
}

if (typeof document !== 'undefined' && seedEl('seedStartBtn')) {
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', initSeedView);
  } else {
    initSeedView();
  }
}
