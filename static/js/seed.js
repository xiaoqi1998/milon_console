// ==================== 测试数据构造器 v2(动作清单 = 唯一真相源)====================
// 依赖 app.js 的全局:apiFetch / $ / el / showToast
// 数据流:动作面板 → seedPlanPayload() → POST /api/tool/seed/plan(防抖 500ms)→ 计划预览
//        → POST /api/tool/seed → GET /api/tool/seed/status/:id 轮询 → 地址表
//        刷新后 GET /api/tool/seed/latest 找回最近任务,自动恢复轮询/报告
// 2026-11-30 契约:服务端只认 actions(规模/开关全在动作参数里),不再有 config 表单。
// node 直抽可加载:无顶层 await、无顶层 fetch;初始化由 DOMContentLoaded 守卫 + 元素存在检查。

var SEED_DEFAULT_PHRASE = 'milon-devnet-seed-v1';
var SEED_JOB_KEY = 'seedV2JobId'; // jobId 落 localStorage:刷新后据此恢复进度
var seedState = { jobId: null, pollTimer: null };
var seedPreviewTimer = null;
var seedTemplateCache = null;

// 保留模块中文名(报告/日志分组用)
var SEED_MODULE_LABELS = {
  actions: '动作执行',
  accounts: '账户', multisig: '多签', tokens: '代币', vesting: '分配计划', sft: 'SFT',
  vc: 'VC', compliance: '合规', txs: '交易流',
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

// 预设 = 动作清单:灌进动作面板(未声明的动作一律关闭)
function applySeedTemplate(key) {
  var use = function (list) {
    var tpl = null;
    (list || []).forEach(function (t) { if (t.key === key) tpl = t; });
    if (!tpl) { showToast('未找到预设: ' + key, 'error'); return; }
    if (typeof seedApplyPreset === 'function') {
      seedApplyPreset(tpl.actions || []);
    } else {
      showToast('动作面板尚未就绪,稍后重试', 'warning');
      return;
    }
    showToast('已应用预设「' + tpl.name + '」', 'success');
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

function seedRenderSummary(s, est) {
  var sumBox = seedEl('seedSummary');
  if (!sumBox || !s) return;
  var line = '账号 ' + s.accounts + ' · 多签 ' + s.multisig + ' · 代币 ' + s.tokens + '(合规 ' + s.tokensCompliance + ')' +
    ' · SFT ' + s.sftSets + ' 套 / ' + s.sftSlots + ' slot / ' + s.sftTokens + ' 枚 · 预估交易 ≈ ' + s.txEstimate;
  if (est) {
    line += '\n预估 ≈ ' + est.txCount + ' 笔 · 约 ' + Math.max(1, Math.round(est.durationSec / 60)) +
      ' 分钟 · 管理员 gas ' + (est.adminGasSafe / 1e6).toFixed(2) + ' MIL(需归集 ' +
      est.consolidateAccounts + ' 户)' +
      (est.waitSec > 0 ? ' · 托管等待 ' + est.waitSec + 's' : '');
  }
  var warns = s.warnings || [];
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
    // 同场景多个槽聚合计数(槽位目标键带序号后,一个场景可有 #1/#2…)
    var counts = {};
    var perSlot = {};
    var postOps = {};
    (s.scenarios || []).forEach(function (sc) {
      counts[sc.key] = (counts[sc.key] || 0) + 1;
      perSlot[sc.key] = (sc.dists || []).length;
      postOps[sc.key] = (sc.postOps || []).length;
    });
    var parts = Object.keys(counts).map(function (k) {
      return k + (counts[k] > 1 ? ' ×' + counts[k] : '') + '(' + perSlot[k] + ' 枚' +
        (postOps[k] ? ',' + postOps[k] + ' 后置' : '') + ')';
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
  if (typeof seedSaveActState === 'function') seedSaveActState();
  apiFetch('/api/tool/seed/plan', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(seedPlanPayload()),
  }).then(function (r) { return r.json(); })
    .then(function (body) {
      if (!body.success) {
        seedShowErrors(body.message || '计划生成失败', body.data);
        return;
      }
      var box = seedEl('seedPreview');
      if (box) box.classList.remove('is-error');
      seedRenderSummary(body.data.summary, body.data.estimate);
      seedRenderPlanTree(body.data.plan);
      seedRenderActionTrace(body.data.actions);
      // 计划缓存给总览 VC/多签/代币卡补规格信息(seed_overview.js 加载时存在)
      if (typeof seedOverviewState === 'object' && seedOverviewState) {
        seedOverviewState.plan = body.data.plan;
      }
    })
    .catch(function (e) { seedShowErrors('预览请求失败: ' + e, null); });
}

// 预览/启动共用请求体:动作清单 + 执行策略(不再有 config)
function seedPlanPayload() {
  var payload = {
    seedPhrase: seedSeedPhrase(),
    actions: seedCollectActions(),
    runOptions: seedCollectRunOptions(),
  };
  return payload;
}

// seed 短语(决定派生命名空间)
function seedSeedPhrase() {
  var node = seedEl('seedPhrase');
  var v = node ? String(node.value || '').trim() : '';
  return v || SEED_DEFAULT_PHRASE;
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

// seedBeginJob 启动轮询。preset:预设键(动作编排启动的自定义任务为空)—— 第一个快照里没有它,
// 右栏任务卡靠它显示预设名;之后轮询回来的快照自带 preset。
function seedBeginJob(jobId, preset) {
  seedState.jobId = jobId;
  try { localStorage.setItem(SEED_JOB_KEY, jobId); } catch (e) { /* 隐私模式不阻塞 */ }
  if (seedEl('seedJobId')) seedEl('seedJobId').textContent = jobId;
  if (seedEl('seedStatus')) seedEl('seedStatus').textContent = 'running';
  if (seedEl('seedStages')) seedEl('seedStages').textContent = '启动中…';
  var log = seedEl('seedLog');
  if (log) { log.textContent = ''; log.classList.remove('is-error'); }
  if (seedEl('seedAddrBox')) seedEl('seedAddrBox').style.display = 'none';
  if (seedEl('seedReport')) seedEl('seedReport').style.display = 'none';
  if (typeof seedOnJobSnapshot === 'function') {
    seedOnJobSnapshot({ id: jobId, status: 'running', preset: preset || '', startedAt: Date.now(), progress: null });
  }
  seedPoll();
}

// seedClearJob 任务结束:清内存与 localStorage,避免下次刷新又去找旧任务
function seedClearJob() {
  seedState.jobId = null;
  try { localStorage.removeItem(SEED_JOB_KEY); } catch (e) { /* 忽略 */ }
  if (seedEl('seedJobId')) seedEl('seedJobId').textContent = '—';
}

// seedResumeJob 页面加载时恢复进度:先看 localStorage,再问服务端最近任务。
// 旧实现 jobId 只存内存,刷新即丢,而服务端任务仍在跑——这是「刷新看不到进度」的根因。
function seedResumeJob() {
  var saved = null;
  try { saved = localStorage.getItem(SEED_JOB_KEY); } catch (e) { saved = null; }
  var apply = function (id, status) {
    if (!id) return false;
    // 已完成的任务:仍走一次 status 拉报告,但不恢复轮询
    seedState.jobId = id;
    if (seedEl('seedJobId')) seedEl('seedJobId').textContent = id;
    if (seedEl('seedStatus')) seedEl('seedStatus').textContent = status || 'running';
    if (status === 'running' || !status) {
      if (seedEl('seedStages')) seedEl('seedStages').textContent = '恢复中…';
      seedPoll();
    } else {
      // 已结束:拉一次快照把日志/报告/地址表补上
      seedFetchOnce(id);
    }
    return true;
  };
  if (saved) {
    apply(saved, null);
    return;
  }
  apiFetch('/api/tool/seed/latest')
    .then(function (r) { return r.json(); })
    .then(function (body) {
      if (!body.success) return;
      var d = body.data || {};
      apply(d.jobId, d.status);
    })
    .catch(function () { /* 服务端不可达:保持空白,不打扰用户 */ });
}

// seedFetchOnce 拉一次状态快照并渲染(不排下一次轮询)
function seedFetchOnce(jobId) {
  apiFetch('/api/tool/seed/status/' + encodeURIComponent(jobId))
    .then(function (r) { return r.json(); })
    .then(function (body) {
      if (!body.success) { seedClearJob(); return; }
      var d = body.data;
      if (seedEl('seedStatus')) seedEl('seedStatus').textContent = d.status || '';
      if (typeof seedOnJobSnapshot === 'function') seedOnJobSnapshot(d);
      seedRenderStages(d.stages);
      seedRenderLogs(d.logs);
      seedRenderReport(d.report, d.assets, d.actions);
      if (d.status === 'completed' || d.status === 'completed_with_errors') {
        seedRenderAddrTable(d.accounts || {});
      }
      seedClearJob();
    })
    .catch(function () { seedClearJob(); });
}

function seedRenderStages(stages) {
  var stageBox = seedEl('seedStages');
  if (!stageBox) return;
  stageBox.textContent = Object.keys(stages || {}).sort().map(function (m) {
    var names = stages[m] || [];
    return (SEED_MODULE_LABELS[m] || m) + ': ' + names.length + ' 阶段 — ' + names.join(' / ');
  }).join('\n') || '(尚未落盘)';
}

function seedRenderLogs(logs) {
  var logBox = seedEl('seedLog');
  if (!logBox) return;
  var text = (logs || []).join('\n');
  if (logBox.textContent !== text) {
    logBox.textContent = text;
    logBox.scrollTop = logBox.scrollHeight;
  }
}

function seedPoll() {
  if (!seedState.jobId) return;
  apiFetch('/api/tool/seed/status/' + encodeURIComponent(seedState.jobId))
    .then(function (r) { return r.json(); })
    .then(function (body) {
      if (!body.success) {
        showToast(body.message || '进度查询失败', 'error');
        seedClearJob();
        return;
      }
      var d = body.data;
      if (seedEl('seedStatus')) seedEl('seedStatus').textContent = d.status || '';
      if (typeof seedOnJobSnapshot === 'function') seedOnJobSnapshot(d);
      seedRenderStages(d.stages);
      seedRenderLogs(d.logs);
      if (d.status === 'completed' || d.status === 'completed_with_errors' || d.status === 'failed') {
        seedClearJob();
        seedRenderReport(d.report, d.assets, d.actions);
        var counts = (d.report && d.report.counts) || {};
        if (d.status === 'failed') {
          showToast('播种中止: ' + (d.error || ''), 'error');
          var lb = seedEl('seedLog');
          if (lb) lb.classList.add('is-error');
        } else {
          // 新语义(2026-12-10):completed 含任意 counts;「未达成」数 = failed+fatal。
          // completed_with_errors 是旧落盘兼容值,经 seedFinishLabel 归一后同走此分支。
          var fin = (typeof seedFinishLabel === 'function')
            ? seedFinishLabel(d.status, counts) : 'ok';
          var undone = (counts.failed || 0) + (counts.fatal || 0);
          if (fin === 'failed_partial') {
            showToast('播种完成,但 ' + undone + ' 项未达成(数据已尽量写入,详见报告)', 'warning');
          } else if (fin === 'deferred') {
            showToast('播种完成 · ' + (counts.deferred || 0) + ' 项待补(重跑可自动补齐)', 'info');
          } else {
            showToast('播种完成 ✓', 'success');
          }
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
  L.push('状态: ' + (typeof seedStatusLabel === 'function'
    ? seedStatusLabel(rep.status, c) : (rep.status || '-')) +
    (dur ? '  耗时 ' + dur + 's' : '') + '  configHash ' + (rep.configHash || '-'));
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
  apiFetch('/api/tool/seed/plan', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(seedPlanPayload()),
  }).then(function (r) { return r.json(); })
    .then(function (body) {
      if (!body.success) {
        seedShowErrors(body.message || '配置校验失败', body.data);
        showToast('配置校验失败,详见计划预览错误列表', 'error');
        return null;
      }
      var summary = (body.data && body.data.summary) || {};
      // 以「实跑动作数」为准(计划规模已由动作派生,txEstimate 与之一致)
      var actCount = ((body.data && body.data.actions) || []).length;
      if (actCount > 20 &&
          !window.confirm('将执行 ' + actCount + ' 项动作(含自动补前置),确认开始播种?')) {
        return null;
      }
      var payload = seedPlanPayload();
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
            // 实时进度在「执行记录」页(2026-12-09 从本页搬走):启动后切过去,否则这里什么都看不到
            seedSwitchTab('runs');
            // 账号固定保护:记住本次成功启动的短语(总览回填 + 短语漂移警告的基准)
            if (typeof seedRememberPhrase === 'function') seedRememberPhrase(seedSeedPhrase());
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
// 目录加载 promise:总览取数(seedFetchAccounts)必须等它 —— seedCollectActions 依赖 seedCatalog,
// 否则首次加载必发 actions:null → 400「须指定 actions 或 preset」(2026-12-09 首屏实测)
var seedCatalogReady = null;

function seedActBox() { return seedEl('seedActionList'); }

// 动作清单是唯一执行模型(2026-11-30),不再有"是否用动作清单"开关
function seedActionsMode() { return true; }

// 参数输入框 id(动作 id 含 '.'，换成 '_' 才能当 DOM id)
function seedParamId(actionId, key) {
  return 'seedP_' + String(actionId).replace(/[^a-zA-Z0-9]/g, '_') + '_' + key;
}

function seedLoadCatalog() {
  var p = apiFetch('/api/tool/seed/actions')
    .then(function (r) { return r.json(); })
    .then(function (body) {
      if (!body.success) { showToast(body.message || '动作目录拉取失败', 'error'); return null; }
      seedCatalog = body.data || {};
      seedInitActState();
      seedRenderActionList();
      return seedCatalog;
    })
    .catch(function (e) { showToast('动作目录拉取失败: ' + e, 'error'); return null; });
  seedCatalogReady = p;
  return p;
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
  // 左栏「动作编排」旁的读数(seed_shell.js 提供;加载顺序在后,运行期才调用)
  if (typeof seedRailCount === 'function') seedRailCount('seedRailCntActions', on + '/' + total);
}

// 本地动作态 → 请求体 actions(全量下发,enabled=false 的由服务端过滤)
function seedCollectActions() {
  if (!seedCatalog) return null;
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

// 预设(动作清单)→ 本地动作态:未声明的动作一律关闭,参数取预设值
function seedApplyPreset(actions) {
  if (!seedCatalog) { showToast('动作目录尚未加载', 'warning'); return; }
  var byId = {};
  (actions || []).forEach(function (a) { byId[a.id] = a; });
  ((seedCatalog.actions) || []).forEach(function (spec) {
    var hit = byId[spec.id];
    var st = seedActState[spec.id] || { params: {} };
    st.enabled = !!(hit && hit.enabled);
    // 参数以目录默认值为底,预设显式给的值覆盖
    st.params = Object.assign({}, spec.defaults || {}, (hit && hit.params) || {});
    seedActState[spec.id] = st;
  });
  seedRenderActionList();
  seedSaveActState();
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

// 恢复默认 = 服务端下发的 defaults(即 standard 预设的动作清单)
function seedInitActStateFromDefaults() {
  var defs = {};
  ((seedCatalog && seedCatalog.defaults) || []).forEach(function (d) { defs[d.id] = d; });
  seedActState = {};
  ((seedCatalog && seedCatalog.actions) || []).forEach(function (spec) {
    var d = defs[spec.id] || {};
    // 参数底 = 目录默认值;预设显式给了的覆盖
    var params = Object.assign({}, spec.defaults || {});
    if (d.params) params = Object.assign(params, d.params);
    seedActState[spec.id] = { enabled: !!d.enabled, params: params };
  });
}

function seedInitActionPanel() {
  if (seedEl('seedActionsAll')) seedEl('seedActionsAll').addEventListener('click', function () { seedSetAllActions(true); });
  if (seedEl('seedActionsNone')) seedEl('seedActionsNone').addEventListener('click', function () { seedSetAllActions(false); });
  if (seedEl('seedActionsPreset')) seedEl('seedActionsPreset').addEventListener('click', seedResetActionsToDefaults);
  ['seedOnError', 'seedRetries', 'seedThrottle', 'seedDryRun'].forEach(function (id) {
    var n = seedEl(id);
    if (n) n.addEventListener('change', refreshSeedPreview);
  });
  seedLoadCatalog();
}

// ---------- localStorage 保存/回填 ----------
// 动作态由 seedSaveActState / seedInitActState 管理(键 SEED_ACT_KEY),这里不再有 config 缓存。

// ---------- 初始化(DOMContentLoaded 守卫,node eval 下无锚点则不绑定) ----------

function initSeedView() {
  seedInitActionPanel();
  // 账号固定保护:优先回填上次成功播种的短语(同短语 = 同账号)
  if (typeof seedPreferredPhrase === 'function') {
    var lastPhrase = seedPreferredPhrase();
    if (lastPhrase && seedEl('seedPhrase') && seedEl('seedPhrase').value !== lastPhrase) {
      seedEl('seedPhrase').value = lastPhrase;
    }
  }
  seedLoadTemplates();
  // 短语 / 执行策略 → 防抖预览(规模参数在动作面板里,由 seedInitActState 绑事件)
  ['seedPhrase', 'seedOnError', 'seedRetries', 'seedThrottle', 'seedDryRun', 'seedReset'].forEach(function (id) {
    var node = seedEl(id);
    if (node) node.addEventListener(id === 'seedPhrase' ? 'input' : 'change', function () {
      refreshSeedPreview();
      // 短语决定派生命名空间:三个预设的规模 / 成本读数要按新短语重取
      if (id === 'seedPhrase' && typeof seedBulkInvalidatePlans === 'function') seedBulkInvalidatePlans();
    });
  });
  if (seedEl('seedStartBtn')) seedEl('seedStartBtn').addEventListener('click', startSeedJob);
  if (seedEl('seedAddrCopy')) seedEl('seedAddrCopy').addEventListener('click', seedCopyTable);
  refreshSeedPreview();
  // 刷新后恢复进度:localStorage 里的 jobId 或服务端最近任务
  seedResumeJob();
}

if (typeof document !== 'undefined' && seedEl('seedStartBtn')) {
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', initSeedView);
  } else {
    initSeedView();
  }
}

// ==================== 视图切换(v4:左栏五视图) ====================
var SEED_TAB_PANELS = {
  overview: 'seedTabOverview', generate: 'seedTabGenerate',
  coverage: 'seedTabCoverage', runs: 'seedTabRuns', actions: 'seedTabActions',
};

function seedCurrentTab() {
  var el = document.querySelector('[data-seedtab].active');
  return el ? el.getAttribute('data-seedtab') : 'overview';
}

// seedSwitchTab 切换子视图;切走前把主区滚回顶部(否则新视图停在上一视图的滚动位置)
function seedSwitchTab(name) {
  document.querySelectorAll('[data-seedtab]').forEach(function (t) {
    t.classList.toggle('active', t.getAttribute('data-seedtab') === name);
  });
  Object.keys(SEED_TAB_PANELS).forEach(function (k) {
    var p = seedEl(SEED_TAB_PANELS[k]);
    if (p) p.classList.toggle('active', k === name);
  });
  var main = seedEl('seedMain');
  if (main) main.scrollTop = 0;
  // 子视图写进 hash:不论从左栏点还是程序化跳转(启动后跳执行记录 / 右栏点最近任务),
  // 刷新都能回到同一视图。此前只在左栏按钮的监听里写,程序化跳转后 hash 停在旧视图(2026-12-09 实测)
  if (typeof seedApplyHash === 'function') seedApplyHash(name);
  if (name === 'overview' && typeof refreshSeedOverview === 'function') refreshSeedOverview();
  if (name === 'generate' && typeof seedLoadGenCatalog === 'function') seedLoadGenCatalog();
  if (name === 'coverage' && typeof seedLoadCoverage === 'function') seedLoadCoverage();
  if (name === 'runs' && typeof seedLoadRuns === 'function') seedLoadRuns();
}

if (typeof document !== 'undefined') {
  document.querySelectorAll('[data-seedtab]').forEach(function (t) {
    t.addEventListener('click', function () {
      seedSwitchTab(t.getAttribute('data-seedtab'));
    });
  });
}

// ==================== 一键生成(v4:预设卡片 + 计划预览 + 成本预估) ====================
// 预设来自 GET /api/tool/seed/templates;规模与成本来自 POST /api/tool/seed/plan(不上链,dry-run)。
// 三个预设的计划在页面初始化时并发预取:预设卡上的读数、计划预览、成本预估、单实体导航读数都用它。
// 模板接口拿不到时降级成内置的「标准」,保证这一页不会空着。

var SEED_BULK_PRESET_KEY = 'seedV4BulkPreset';   // localStorage:上次选的预设
var SEED_BULK_CONFIRM_TX = 100;                  // 预估超过这么多笔,启动前二次确认
var seedBulkPresets = null;                      // /seed/templates
var seedBulkPlans = {};                          // preset key → /seed/plan 的 data
var seedBulkPresetKey = '';                      // 当前选中;空 = 标准
var seedBulkPlanSeq = 0;                         // 预取批次:短语连改时丢弃旧批次的响应

function seedBulkPresetOf() { return seedBulkPresetKey || 'standard'; }

// seedEntityCounts 当前计划下每类实体的数量(单实体导航右侧的读数)。
// 凭证 = 持证人数 × schema 数;多签 / 合规代币的组数只在 summary 里有。
function seedEntityCounts(plan, summary) {
  var s = summary || {};
  var vc = 0;
  ((plan && plan.vcIssuers) || []).forEach(function (v) { vc += ((v.certifies || []).length) * (v.schemaCount || 1); });
  return {
    account: s.accounts || 0, multisig: s.multisig || 0,
    token: (s.tokens || 0) + (s.tokensCompliance || 0),
    sft: s.sftSets || 0, slot: s.sftSlots || 0,
    vesting: ((plan && plan.vestings) || []).length, vc: vc, compliance: s.tokensCompliance || 0,
  };
}

function seedEntityCountsOf() {
  var d = seedBulkPlans[seedBulkPresetOf()];
  return d ? seedEntityCounts(d.plan, d.summary) : {};
}

// seedPlanScale 预设卡上的四个读数;计划还没取到时全是 …
function seedPlanScale(summary, plan) {
  var s = summary || {};
  if (!plan) return [{ k: '账号', v: '…' }, { k: '代币', v: '…' }, { k: 'SFT', v: '…' }, { k: '托管', v: '…' }];
  return [
    { k: '账号', v: String(s.accounts || 0) },
    { k: '代币', v: String((s.tokens || 0) + (s.tokensCompliance || 0)) },
    { k: 'SFT', v: (s.sftTokens || 0) + ' 张' },
    { k: '托管', v: String(((plan.vestings || []).length)) },
  ];
}

// seedPlanBrief 计划预览的条目:六行固定条目 + 每条警告一行;计划还没取到时全是 …
function seedPlanBrief(plan, summary) {
  if (!plan) return ['账号', '多签', '代币', 'SFT', '托管', '交易'].map(function (k) { return { k: k, v: '…' }; });
  var s = summary || {}, p = plan;
  var users = (p.users || []).length, issuers = (p.issuers || []).length;
  var c = seedEntityCounts(plan, summary);
  var acct = (s.accounts || 0) + ' 个账号(' + users + ' 个用户 + 管理员' + (issuers ? ' + ' + issuers + ' 个签发方' : '') + ')';
  if (c.vc) acct += ' · 签 ' + c.vc + ' 张凭证';
  var m0 = (p.multisig || [])[0];
  var ms = c.multisig
    ? (c.multisig + ' 组' + (m0 ? ' · ' + m0.threshold + '-of-' + (m0.signerNames || []).length : ''))
    : '不含';
  var tok = c.token ? ((s.tokens || 0) + ' 个普通代币' + ((s.tokensCompliance || 0) ? ' + ' + s.tokensCompliance + ' 个合规代币' : '')) : '不含';
  var sft = c.sft ? (c.sft + ' 个集合 · ' + c.slot + ' 槽 · ' + (s.sftTokens || 0) + ' 张') : '不含';
  var vest = c.vesting ? (c.vesting + ' 个计划') : '不含';
  var txs = p.txs || {}, mil = (txs.milTransfers || []).length, fail = (txs.failures || []).length;
  var tx = (mil || fail) ? (mil + ' 笔互转 + 批量分发' + (fail ? ' + ' + fail + ' 笔预期失败实测' : '')) : '不含';
  var rows = [{ k: '账号', v: acct }, { k: '多签', v: ms }, { k: '代币', v: tok },
    { k: 'SFT', v: sft }, { k: '托管', v: vest }, { k: '交易', v: tx }];
  (s.warnings || []).forEach(function (w) { rows.push({ k: '⚠', v: String(w) }); });
  return rows;
}

// seedCostHtml 成本预估三格:交易笔数 / 时长 / 管理员 gas(都是 /seed/plan 按回执实测的估算)
function seedCostHtml(est) {
  if (!est) return '';
  var mins = Math.max(1, Math.round((est.durationSec || 0) / 60));
  return '<div class="seed-cost"><div class="v">~' + seedEsc(est.txCount) + '</div><div class="l">笔交易</div></div>' +
    '<div class="seed-cost"><div class="v">~' + mins + '<em> 分钟</em></div><div class="l">顺序执行</div></div>' +
    '<div class="seed-cost"><div class="v">' + (est.adminGasSafe / 1e6).toFixed(1) + '<em> MIL</em></div><div class="l">管理员 gas</div></div>';
}

// seedCostNote 成本旁的说明:要归集(管理员一天只能领 1 MIL)、要等托管释放时如实写出来。
// 各账号的自留额因后续自付操作数而异(后端 seedSelfPayReserve),这里不写具体的数。
function seedCostNote(est) {
  if (!est) return '';
  var parts = [];
  if (est.consolidateAccounts > 0) {
    parts.push('管理员 gas 不够:开工前会从 ' + est.consolidateAccounts + ' 个账号归集差额(各账号按后续自付所需预留)。');
  }
  if (est.waitSec > 0) {
    parts.push('托管释放需等待约 ' + Math.max(1, Math.round(est.waitSec / 60)) + ' 分钟,任务会自动等待。');
  }
  return parts.join('');
}

// seedLoadBulkPresets 拉模板 → 恢复上次选的预设 → 渲染卡片 → 并发预取三个预设的计划。
function seedLoadBulkPresets() {
  if (!seedEl('seedBulkPreset')) return;
  apiFetch('/api/tool/seed/templates').then(function (r) { return r.json(); }).then(function (body) {
    if (!body.success || !Array.isArray(body.data) || !body.data.length) {
      throw new Error((body && body.message) || '模板为空');
    }
    seedBulkPresets = body.data;
    var saved = null;
    try { saved = localStorage.getItem(SEED_BULK_PRESET_KEY); } catch (e) { /* 隐私模式不阻塞 */ }
    // 记忆的预设不在模板里(改名 / 下线)就忽略,回落到标准
    seedBulkPresetKey = seedBulkPresets.some(function (p) { return p.key === saved; }) ? saved : '';
    seedRenderBulkPresets();
    seedRenderBulkPreview();
    if (typeof seedRenderEntityNav === 'function') seedRenderEntityNav();
    seedBulkPresets.forEach(function (p) { seedPrefetchPresetPlan(p.key); });
  }).catch(function () {
    seedBulkPresets = [{ key: 'standard', name: '标准', description: '模板接口不可用:按标准预设执行' }];
    seedBulkPresetKey = 'standard';
    seedRenderBulkPresets();
    seedRenderBulkPreview();
  });
}

// seedSelectBulkPreset 选中一张预设卡:记忆 + 重渲读数(只认模板里有的 key)
function seedSelectBulkPreset(key) {
  if (!(seedBulkPresets || []).some(function (p) { return p.key === key; })) return;
  seedBulkPresetKey = key;
  try { localStorage.setItem(SEED_BULK_PRESET_KEY, key); } catch (e) { /* 隐私模式不阻塞 */ }
  seedRenderBulkPresets();
  seedRenderBulkPreview();
  if (typeof seedRenderEntityNav === 'function') seedRenderEntityNav();
}

// seedPresetCardHtml 一张预设卡:名称 + 一句描述 + 四个规模读数。全量是新链的首选,带推荐标。
function seedPresetCardHtml(p, summary, plan) {
  p = p || {};
  var on = p.key === seedBulkPresetOf();
  return '<button type="button" class="seed-preset' + (on ? ' on' : '') + '" data-preset="' + seedEsc(p.key || '') + '">' +
    '<h3>' + seedEsc(p.name || p.key || '') + (p.key === 'full' ? ' <span class="seed-pill b-run">新链推荐</span>' : '') + '</h3>' +
    '<p>' + seedEsc(p.description || '') + '</p><dl>' +
    seedPlanScale(summary, plan).map(function (r) {
      return '<div><dt>' + seedEsc(r.k) + '</dt><dd>' + seedEsc(r.v) + '</dd></div>';
    }).join('') + '</dl></button>';
}

// 预设卡的点击走事件委托:卡片每次切换都重渲,不能把监听挂在卡片上
function seedBindBulkPresetClick() {
  var box = seedEl('seedBulkPreset');
  if (!box || seedBindBulkPresetClick.done) return;
  seedBindBulkPresetClick.done = true;
  box.addEventListener('click', function (ev) {
    var btn = ev.target && ev.target.closest ? ev.target.closest('[data-preset]') : null;
    if (btn) seedSelectBulkPreset(btn.getAttribute('data-preset'));
  });
}

function seedRenderBulkPresets() {
  var box = seedEl('seedBulkPreset');
  if (!box) return;
  seedBindBulkPresetClick();
  box.innerHTML = (seedBulkPresets || []).map(function (p) {
    var d = seedBulkPlans[p.key];
    return seedPresetCardHtml(p, d && d.summary, d && d.plan);
  }).join('');
}

// seedRenderBulkPreview 当前预设的计划预览与成本预估;计划没取到时读数是 …、成本为空
function seedRenderBulkPreview() {
  var brief = seedEl('seedBulkBrief'), costs = seedEl('seedBulkCosts'), note = seedEl('seedBulkNote');
  var d = seedBulkPlans[seedBulkPresetOf()];
  if (brief) {
    brief.innerHTML = seedPlanBrief(d && d.plan, d && d.summary).map(function (r) {
      return '<dt>' + seedEsc(r.k) + '</dt><dd>' + seedEsc(r.v) + '</dd>';
    }).join('');
  }
  if (costs) costs.innerHTML = seedCostHtml(d && d.estimate);
  if (note) note.textContent = seedCostNote(d && d.estimate);
}

// seedPrefetchPresetPlan 预取某预设的计划(不上链)。成功写入后重渲;失败留空,读数保持 …。
// 批次号:短语连改时会有多批预取在途,旧批次的响应晚到也不能覆盖新短语的数据。
function seedPrefetchPresetPlan(key) {
  var seq = seedBulkPlanSeq;
  var payload = seedBulkPayload();
  payload.preset = key;
  payload.runOptions.dryRun = true;
  payload.runOptions.reset = false;
  return apiFetch('/api/tool/seed/plan', {
    method: 'POST', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  }).then(function (r) { return r.json(); }).then(function (body) {
    if (seq !== seedBulkPlanSeq) return;
    if (!body.success || !body.data || !body.data.plan) return;
    seedBulkPlans[key] = body.data;
    if (seedBulkPresetOf() === key) seedRenderBulkPreview();
    seedRenderBulkPresets();
    if (typeof seedRenderEntityNav === 'function') seedRenderEntityNav();
  }).catch(function () { /* 读数保持 … */ });
}

// seedBulkInvalidatePlans 短语变了:计划、成本、读数全部按新短语重取
function seedBulkInvalidatePlans() {
  seedBulkPlanSeq++;
  seedBulkPlans = {};
  seedRenderBulkPresets();
  seedRenderBulkPreview();
  if (typeof seedRenderEntityNav === 'function') seedRenderEntityNav();
  (seedBulkPresets || []).forEach(function (p) { seedPrefetchPresetPlan(p.key); });
}

function seedBulkPayload() {
  return {
    seedPhrase: seedEl('seedPhrase') && seedEl('seedPhrase').value.trim()
      ? seedEl('seedPhrase').value.trim() : 'milon-devnet-seed-v1',
    preset: seedBulkPresetOf(),
    runOptions: {
      onError: seedEl('seedOnError') ? seedEl('seedOnError').value : 'continue',
      transientRetries: seedEl('seedRetries') ? Number(seedEl('seedRetries').value) : 3,
      throttleMs: seedEl('seedThrottle') ? Number(seedEl('seedThrottle').value) : 0,
      dryRun: !!(seedEl('seedBulkDry') && seedEl('seedBulkDry').checked),
      reset: !!(seedEl('seedBulkReset') && seedEl('seedBulkReset').checked),
    },
  };
}

// seedBulkRun 先按当前预设校验计划(/plan 不上链),再启动。预估超过 100 笔的任务先二次确认:
// 全量要几十分钟、几百笔交易,点错了代价高;干跑不上链,不用确认。返回 promise 便于测试。
function seedBulkRun() {
  var out = seedEl('seedBulkOut');
  var payload = seedBulkPayload();
  if (out) { out.style.display = 'block'; out.textContent = '校验计划…'; }
  return apiFetch('/api/tool/seed/plan', {
    method: 'POST', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  }).then(function (r) { return r.json(); }).then(function (body) {
    if (!body.success || !body.data) throw new Error(body.message || '计划校验失败');
    var est = body.data.estimate || {};
    var tx = est.txCount || 0;
    if (!payload.runOptions.dryRun && tx > SEED_BULK_CONFIRM_TX) {
      var mins = Math.max(1, Math.round((est.durationSec || 0) / 60));
      if (!confirm('即将按「' + payload.preset + '」预设生成:约 ' + tx + ' 笔交易、约 ' + mins + ' 分钟。\n\n' +
        '所有动作可重入,中断后重跑只补没做完的步骤。确认开始?')) {
        if (out) out.textContent = '已取消';
        return null;
      }
    }
    if (out) out.textContent = '启动任务…';
    return apiFetch('/api/tool/seed', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
    }).then(function (r) { return r.json(); });
  }).then(function (body) {
    if (!body) return;   // 用户取消了
    if (!body.success) throw new Error(body.message || '启动失败');
    var jobId = body.data.jobId;
    if (out) out.textContent = '任务 ' + jobId + ' 运行中…(进度见「执行记录」)';
    // 复用现有轮询:把 jobId 塞进 seedState 再启动
    if (typeof seedBeginJob === 'function') seedBeginJob(jobId, payload.preset);
    seedSwitchTab('runs');
    if (typeof seedLoadRuns === 'function') seedLoadRuns();
  }).catch(function (err) {
    if (out) out.textContent = '失败: ' + err.message;
    showToast('全量生成失败: ' + err.message, 'error');
  });
}

// seedBulkPlan 「查看完整计划」:原始 plan JSON(调试用);人读的摘要在页面上的计划预览卡里
function seedBulkPlan() {
  var out = seedEl('seedBulkOut');
  if (out) { out.style.display = 'block'; out.textContent = '生成计划预览…'; }
  apiFetch('/api/tool/seed/plan', {
    method: 'POST', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(seedBulkPayload()),
  }).then(function (r) { return r.json(); }).then(function (body) {
    if (out) out.textContent = JSON.stringify(body, null, 2);
  }).catch(function (err) {
    if (out) out.textContent = '失败: ' + err.message;
  });
}

if (typeof document !== 'undefined') {
  document.addEventListener('DOMContentLoaded', function () {
    if (!seedEl('seedBulkRun')) return;
    seedLoadBulkPresets();
    seedEl('seedBulkRun').addEventListener('click', seedBulkRun);
    if (seedEl('seedBulkPlan')) seedEl('seedBulkPlan').addEventListener('click', seedBulkPlan);
  });
}
