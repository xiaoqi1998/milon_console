// tools/static_tests/test_seed_gen_v4.js
// 用法: node tools/static_tests/test_seed_gen_v4.js
// 生成页 v4:预设卡片 / 计划预览 / 成本预估 / 实体导航读数 / 启动前二次确认。
// seed.js 体积大、依赖多:只抽「一键生成」一段求值,纯函数与渲染函数都能做行为测试。
const fs = require('fs');
const path = require('path');
const ROOT = path.join(__dirname, '..', '..');
const read = (p) => fs.readFileSync(path.join(ROOT, p), 'utf8');

let failed = 0;
function check(name, cond, detail) {
  if (cond) console.log('  ok  ' + name);
  else { failed++; console.error('FAIL  ' + name + (detail ? '\n      ' + detail : '')); }
}
// 挂起保护:async 流程没走到收尾时 node 会以 0 退出,断言失败了却报成功
let finished = false;
process.on('exit', (code) => { if (!finished && code === 0) process.exitCode = 1; });

const seedJs = read('static/js/seed.js');
const genJs = read('static/js/seed_gen.js');
const html = read('static/index.html');
const tick = () => new Promise((r) => setTimeout(r, 0));

// ---------- HTML 骨架 ----------
check('#seedBulkPreset 改成卡片容器(id 保留,不再是下拉框)',
  /id="seedBulkPreset"/.test(html) && !/<select[^>]*id="seedBulkPreset"/.test(html));
check('新增计划预览 / 成本 / 说明三个容器', ['seedBulkBrief', 'seedBulkCosts', 'seedBulkNote'].every((id) => html.indexOf('id="' + id + '"') >= 0));
check('移除旧的摘要行', html.indexOf('id="seedBulkSummary"') < 0);
for (const id of ['seedBulkBox', 'seedBulkReset', 'seedBulkDry', 'seedBulkPlan', 'seedBulkRun', 'seedBulkOut']) {
  check('保留 #' + id, html.indexOf('id="' + id + '"') >= 0);
}

// ---------- 求值:只抽「一键生成」一段 ----------
const bulkAt = seedJs.indexOf('// ==================== 一键生成(v4');
check('seed.js 含 v4 一键生成段', bulkAt >= 0);
const nodes = {};
const mkNode = () => ({ innerHTML: '', textContent: '', style: {}, value: '', checked: false, listeners: {}, addEventListener(t, fn) { this.listeners[t] = fn; } });
global.seedEl = (id) => nodes[id] || null;
global.showToast = () => {};
global.localStorage = { _d: {}, getItem(k) { return this._d[k] == null ? null : this._d[k]; }, setItem(k, v) { this._d[k] = String(v); } };
global.apiFetch = () => Promise.resolve({ json: async () => ({ success: false }) });
eval(read('static/js/seed_shell.js'));            // seedEsc
if (bulkAt >= 0) eval(seedJs.slice(bulkAt));

// 2026-12-09 实测:/seed/plan 三个预设的真实读数
const SUM_MIN = { accounts: 4, multisig: 0, tokens: 1, tokensCompliance: 0, sftSets: 1, sftSlots: 1, sftTokens: 3, vestings: 0, txEstimate: 23 };
const EST_MIN = { txCount: 12, adminGasSafe: 48714, consolidateAccounts: 0, durationSec: 42, waitSec: 0 };
const SUM_STD = { accounts: 9, multisig: 1, tokens: 2, tokensCompliance: 1, sftSets: 2, sftSlots: 10, sftTokens: 30, vestings: 0, txEstimate: 118 };
const EST_STD = { txCount: 90, adminGasSafe: 255769, consolidateAccounts: 0, durationSec: 359, waitSec: 0 };
const SUM_FULL = { accounts: 101, multisig: 5, tokens: 18, tokensCompliance: 2, sftSets: 10, sftSlots: 100, sftTokens: 2000, vestings: 1, txEstimate: 2731 };
const EST_FULL = { txCount: 736, adminGasSafe: 9435624, consolidateAccounts: 13, durationSec: 3421, waitSec: 240 };
const PLAN_STD = { multisig: [{ threshold: 3, signerNames: ['a', 'b', 'c', 'd', 'e'] }], vcIssuers: [{ certifies: new Array(9).fill({}), schemaCount: 2 }], txs: { milTransfers: [{}, {}], failures: [{}] } };
const PLAN_FULL = {
  vestings: [{}], multisig: [{ threshold: 3, signerNames: ['a', 'b', 'c', 'd', 'e'] }],
  vcIssuers: [{ certifies: new Array(100).fill({}), schemaCount: 2 }], txs: { milTransfers: new Array(8).fill({}), failures: [{}] },
};

// ---------- 纯函数 ----------
check('预设卡读数:账号 / 代币(含合规) / SFT 张数 / 托管',
  JSON.stringify(seedPlanScale(SUM_FULL, PLAN_FULL)) === JSON.stringify([{ k: '账号', v: '101' }, { k: '代币', v: '20' }, { k: 'SFT', v: '2000 张' }, { k: '托管', v: '1' }]),
  JSON.stringify(seedPlanScale(SUM_FULL, PLAN_FULL)));
check('计划未取到时读数为 …', seedPlanScale(null, null).every((r) => r.v === '…'));
check('托管为 0 时读数是 0 而不是 …', seedPlanScale(SUM_STD, { vestings: [] }).filter((r) => r.k === '托管')[0].v === '0');

const cnt = seedEntityCounts(PLAN_FULL, SUM_FULL);
check('实体读数:全部八类', JSON.stringify(cnt) === JSON.stringify({ account: 101, multisig: 5, token: 20, sft: 10, slot: 100, vesting: 1, vc: 200, compliance: 2 }), JSON.stringify(cnt));
check('实体读数:凭证 = 持证人数 × schema 数(两个签发方相加)',
  seedEntityCounts({ vcIssuers: [{ certifies: [{}, {}, {}], schemaCount: 2 }, { certifies: [{}, {}], schemaCount: 1 }] }, {}).vc === 8);
check('实体读数:没有凭证动作时为 0', seedEntityCounts({}, {}).vc === 0);

const cost = seedCostHtml(EST_FULL);
check('成本三格:笔数 / 分钟 / 管理员 gas', cost.indexOf('~736') >= 0 && cost.indexOf('57') >= 0 && cost.indexOf('9.4') >= 0 &&
  (cost.match(/class="seed-cost"/g) || []).length === 3, cost);
check('成本:不足 1 分钟按 1 分钟', seedCostHtml({ txCount: 5, durationSec: 10, adminGasSafe: 1 }).indexOf('~1<em> 分钟') >= 0);
check('成本:没有预估时不渲染', seedCostHtml(null) === '');

check('说明:需要归集时写明账号数', seedCostNote(EST_FULL).indexOf('13 个账号归集') >= 0, seedCostNote(EST_FULL));
check('说明:归集与等待同时存在时都写到', seedCostNote(EST_FULL).indexOf('等待') >= 0);
check('说明:只需等待', seedCostNote({ consolidateAccounts: 0, waitSec: 240 }).indexOf('等待') >= 0 && seedCostNote({ consolidateAccounts: 0, waitSec: 240 }).indexOf('归集') < 0);
check('说明:都不需要时为空', seedCostNote(EST_STD) === '' && seedCostNote(null) === '');
// 自留额因账号而异(后端 seedSelfPayReserve 按后续自付操作数算),不能写死成一个数
check('说明不写死「自留 20 万」', seedCostNote(EST_FULL).indexOf('20 万') < 0);

const brief = seedPlanBrief(PLAN_FULL, Object.assign({}, SUM_FULL, { warnings: ['水龙头冷却中', '托管释放需等待'] }));
check('计划预览:六行固定条目', JSON.stringify(brief.slice(0, 6).map((r) => r.k)) === JSON.stringify(['账号', '多签', '代币', 'SFT', '托管', '交易']),
  JSON.stringify(brief.map((r) => r.k)));
check('计划预览:每条警告各占一行', brief.length === 8 && brief[6].k === '⚠' && brief[6].v === '水龙头冷却中' && brief[7].v === '托管释放需等待', JSON.stringify(brief.slice(6)));
const bv = (k) => brief.filter((r) => r.k === k)[0].v;
check('计划预览:账号含凭证张数', bv('账号').indexOf('101') >= 0 && bv('账号').indexOf('200') >= 0, bv('账号'));
check('计划预览:多签带阈值', bv('多签').indexOf('5 组') >= 0 && bv('多签').indexOf('3-of-5') >= 0, bv('多签'));
check('计划预览:代币区分普通与合规', bv('代币').indexOf('18') >= 0 && bv('代币').indexOf('2') >= 0 && bv('代币').indexOf('合规') >= 0, bv('代币'));
check('计划预览:SFT 集合 / 槽 / 张', bv('SFT').indexOf('10') >= 0 && bv('SFT').indexOf('100') >= 0 && bv('SFT').indexOf('2000') >= 0, bv('SFT'));
check('计划预览:交易含互转与预期失败笔数', bv('交易').indexOf('8') >= 0 && bv('交易').indexOf('1') >= 0, bv('交易'));
const briefStd = seedPlanBrief(PLAN_STD, SUM_STD);
const bvs = (k) => briefStd.filter((r) => r.k === k)[0].v;
check('计划预览:没有托管 / 签发方 / 警告时不硬凑', bvs('托管') === '不含' && bvs('多签').indexOf('3-of-5') >= 0 && bvs('账号').indexOf('签发方') < 0, JSON.stringify(briefStd));
check('计划未取到时预览全是 …', seedPlanBrief(null, null).every((r) => r.v === '…'));

// ---------- 预设卡与选择 ----------
const card = seedPresetCardHtml({ key: 'full', name: '全量', description: '100 账号 · 20 代币' }, SUM_FULL, PLAN_FULL);
check('预设卡:data-preset / 推荐 / 样式类', card.indexOf('data-preset="full"') >= 0 && card.indexOf('新链推荐') >= 0 &&
  card.indexOf('class="seed-pill b-run"') >= 0 && card.indexOf('class="seed-preset') >= 0, card);
check('预设卡:带规模读数', card.indexOf('<dt>账号</dt><dd>101</dd>') >= 0 && card.indexOf('<dd>2000 张</dd>') >= 0, card);
check('预设卡:非全量不带「新链推荐」', seedPresetCardHtml({ key: 'minimal', name: '极简', description: 'x' }, SUM_MIN, {}).indexOf('新链推荐') < 0);
const evilCard = seedPresetCardHtml({ key: 'a"b', name: '<b>x</b>', description: '<img src=x onerror=alert(1)>' }, null, null);
check('预设卡:转义名称 / 描述 / 属性', evilCard.indexOf('<img') < 0 && evilCard.indexOf('<b>x</b>') < 0 && evilCard.indexOf('data-preset="a&quot;b"') >= 0, evilCard);

check('默认预设是标准', seedBulkPresetOf() === 'standard');
seedBulkPresets = [{ key: 'minimal' }, { key: 'standard' }, { key: 'full' }];
seedSelectBulkPreset('full');
check('选全量:生效并记忆', seedBulkPresetOf() === 'full' && localStorage.getItem('seedV4BulkPreset') === 'full');
seedSelectBulkPreset('nope');
check('未知预设不改变选择', seedBulkPresetOf() === 'full');

nodes.seedPhrase = { value: 'ph-x' };
check('请求体带当前预设与短语', seedBulkPayload().preset === 'full' && seedBulkPayload().seedPhrase === 'ph-x');
check('干跑 / 重播默认关闭', seedBulkPayload().runOptions.dryRun === false && seedBulkPayload().runOptions.reset === false);
nodes.seedBulkDry = { checked: true }; nodes.seedBulkReset = { checked: true };
check('勾选后请求体生效', seedBulkPayload().runOptions.dryRun === true && seedBulkPayload().runOptions.reset === true);
nodes.seedBulkDry = { checked: false }; nodes.seedBulkReset = { checked: false };

(async () => {
  // ---------- 渲染 ----------
  for (const id of ['seedBulkPreset', 'seedBulkBrief', 'seedBulkCosts', 'seedBulkNote']) nodes[id] = mkNode();
  seedBulkPlans = { full: { plan: PLAN_FULL, summary: SUM_FULL, estimate: EST_FULL } };
  seedRenderBulkPresets();
  check('渲染三张预设卡', (nodes.seedBulkPreset.innerHTML.match(/class="seed-preset[ "]/g) || []).length === 3, nodes.seedBulkPreset.innerHTML.slice(0, 200));
  check('选中的预设高亮', nodes.seedBulkPreset.innerHTML.indexOf('class="seed-preset on" data-preset="full"') >= 0);
  seedRenderBulkPreview();
  check('预览卡渲染六行 + 警告', (nodes.seedBulkBrief.innerHTML.match(/<dt>/g) || []).length === 6 && nodes.seedBulkBrief.innerHTML.indexOf('101') >= 0);
  check('成本卡渲染三个读数', nodes.seedBulkCosts.innerHTML.indexOf('~736') >= 0 && nodes.seedBulkCosts.innerHTML.indexOf('57') >= 0);
  // 说明走 textContent(纯文本,不当 HTML 解析)
  check('说明渲染', nodes.seedBulkNote.textContent.indexOf('13 个账号归集') >= 0, nodes.seedBulkNote.textContent);
  seedSelectBulkPreset('minimal');                 // 这个预设的计划还没取到
  check('计划未取到的预设:读数回到 …,成本与说明清空',
    nodes.seedBulkCosts.innerHTML === '' && nodes.seedBulkNote.textContent === '' && nodes.seedBulkBrief.innerHTML.indexOf('…') >= 0);
  check('卡片点击选预设', typeof nodes.seedBulkPreset.listeners.click === 'function');
  // 计划预览里的警告是服务端文案:和其它动态文本一样必须转义
  seedBulkPlans = { standard: { plan: PLAN_STD, summary: Object.assign({}, SUM_STD, { warnings: ['<img src=x onerror=alert(1)>'] }), estimate: EST_STD } };
  seedSelectBulkPreset('standard');
  check('计划预览转义警告文案', nodes.seedBulkBrief.innerHTML.indexOf('<img') < 0 && nodes.seedBulkBrief.innerHTML.indexOf('&lt;img') >= 0,
    nodes.seedBulkBrief.innerHTML.slice(-140));
  check('成本预估里的数值也过转义函数(源码)', /function seedCostHtml\(est\)[\s\S]{0,400}seedEsc\(est\.txCount\)/.test(seedJs));

  // ---------- 预取与失效 ----------
  const calls = [];
  global.apiFetch = (url, init) => {
    const body = JSON.parse(init.body);
    calls.push([url, body.preset, body.runOptions.dryRun]);
    return Promise.resolve({ json: async () => (body.preset === 'minimal' ? { success: false, message: 'x' } : { success: true, data: { plan: PLAN_FULL, summary: SUM_FULL, estimate: EST_FULL } }) });
  };
  seedBulkPlans = {};
  await seedPrefetchPresetPlan('standard');
  check('预取:带 dryRun 且写入计划', calls.length === 1 && calls[0][0] === '/api/tool/seed/plan' && calls[0][1] === 'standard' && calls[0][2] === true && !!seedBulkPlans.standard, JSON.stringify(calls));
  await seedPrefetchPresetPlan('minimal');
  check('预取失败不留计划(卡片读数保持 …)', !seedBulkPlans.minimal);
  seedBulkInvalidatePlans();
  check('短语变化:立即清掉全部预设的计划', Object.keys(seedBulkPlans).length === 0);
  await tick(); await tick(); await tick();
  check('短语变化:重新预取三个预设', calls.length === 5 && !!seedBulkPlans.standard && !!seedBulkPlans.full, JSON.stringify(calls.map((c) => c[1])));

  // 批次竞态:短语连改时会有多批预取在途,旧批次的响应晚到不得覆盖新短语的数据
  {
    const resolvers = [];                               // 每个请求的放行句柄,按发出顺序
    const planOf = (accounts) => ({ json: async () => ({ success: true, data: { plan: PLAN_FULL, summary: Object.assign({}, SUM_FULL, { accounts }), estimate: EST_FULL } }) });
    global.apiFetch = () => new Promise((r) => { resolvers.push(r); });
    seedBulkPlans = {};
    const stale = seedPrefetchPresetPlan('full');        // 旧短语批次:挂起
    seedBulkInvalidatePlans();                            // 短语改了:批次号 +1,并发重新预取三个
    resolvers[3](planOf(7));                              // 新批次的 full 先回:按新短语是 7 个账号
    await tick(); await tick();
    check('新批次的数据写入', seedBulkPlans.full && seedBulkPlans.full.summary.accounts === 7, JSON.stringify(seedBulkPlans.full && seedBulkPlans.full.summary.accounts));
    resolvers[0](planOf(101));                            // 旧批次的 full 后到:不能覆盖
    await stale; await tick();
    check('旧批次的响应晚到被丢弃', seedBulkPlans.full && seedBulkPlans.full.summary.accounts === 7, JSON.stringify(seedBulkPlans.full && seedBulkPlans.full.summary.accounts));
  }

  // seedLoadBulkPresets:恢复记忆的预设 / 记忆的预设已下线 / 模板接口失败
  {
    const tpl = [{ key: 'minimal', name: '极简', description: 'a' }, { key: 'standard', name: '标准', description: 'b' }, { key: 'full', name: '全量', description: 'c' }];
    global.apiFetch = (url) => (url === '/api/tool/seed/templates'
      ? Promise.resolve({ json: async () => ({ success: true, data: tpl }) })
      : new Promise(() => {}));                           // 预取请求挂起:这里只看模板回来后的同步结果
    localStorage.setItem('seedV4BulkPreset', 'full');
    seedBulkPresetKey = '';
    seedLoadBulkPresets();
    await tick(); await tick();
    check('恢复上次选的预设', seedBulkPresetOf() === 'full' && nodes.seedBulkPreset.innerHTML.indexOf('data-preset="full"') >= 0);
    localStorage.setItem('seedV4BulkPreset', 'retired-preset');
    seedLoadBulkPresets();
    await tick(); await tick();
    check('记忆的预设已下线 → 回落标准', seedBulkPresetOf() === 'standard');
    global.apiFetch = () => Promise.reject(new Error('down'));
    seedLoadBulkPresets();
    await tick(); await tick();
    check('模板接口失败 → 降级成一张标准卡', seedBulkPresets.length === 1 && seedBulkPresetOf() === 'standard' &&
      nodes.seedBulkPreset.innerHTML.indexOf('data-preset="standard"') >= 0 && nodes.seedBulkPreset.innerHTML.indexOf('模板接口不可用') >= 0,
      nodes.seedBulkPreset.innerHTML.slice(0, 160));
    global.apiFetch = () => Promise.resolve({ json: async () => ({ success: true, data: [] }) });
    seedLoadBulkPresets();
    await tick(); await tick();
    check('模板为空同样降级', seedBulkPresets.length === 1 && seedBulkPresetOf() === 'standard');
  }

  // ---------- 启动前二次确认 ----------
  const run = async (est, dryRun, answer) => {
    let confirmText = null; const sent = [], toasts = [];
    nodes.seedBulkDry = { checked: dryRun };
    global.confirm = (t) => { confirmText = t; return answer; };
    global.showToast = (m) => toasts.push(m);
    global.apiFetch = (url) => {
      sent.push(url);
      return Promise.resolve({ json: async () => (url === '/api/tool/seed/plan'
        ? { success: true, data: { estimate: est } } : { success: true, data: { jobId: 'j1' } }) });
    };
    let begun = null;
    global.seedBeginJob = (id) => { begun = id; };
    global.seedSwitchTab = () => {}; global.seedLoadRuns = () => {};
    nodes.seedBulkOut = mkNode();
    seedBulkPlans = {};
    await seedBulkRun();
    global.showToast = () => {};
    return { confirmText, sent, begun, toasts, out: nodes.seedBulkOut.textContent };
  };
  const started = (x) => x.sent.filter((u) => u === '/api/tool/seed').length;   // 精确匹配:/seed/plan 也含这个子串
  let r = await run(EST_FULL, false, false);
  check('大额任务:启动前确认,文案含笔数与分钟', !!r.confirmText && r.confirmText.indexOf('736') >= 0 && r.confirmText.indexOf('57') >= 0, r.confirmText);
  check('大额任务:取消后不启动', started(r) === 0 && r.begun === null, JSON.stringify(r.sent));
  check('取消是正常操作:不弹错误提示', r.toasts.length === 0 && r.out.indexOf('已取消') >= 0, JSON.stringify([r.toasts, r.out]));
  r = await run(EST_FULL, false, true);
  check('大额任务:确认后启动', started(r) === 1 && r.begun === 'j1', JSON.stringify(r.sent));
  r = await run(EST_STD, false, true);
  check('小额任务(≤100 笔):不弹确认', r.confirmText === null && r.begun === 'j1');
  r = await run(EST_FULL, true, false);
  check('干跑(不上链):不弹确认', r.confirmText === null && r.begun === 'j1');

  // ---------- 实体导航读数 ----------
  const gAt = genJs.indexOf('var SEED_ENTITY_GROUPS'), gEnd = genJs.indexOf('var seedGenCatalog');
  eval(genJs.slice(gAt, gEnd));
  const navNode = { innerHTML: '', querySelectorAll: () => [{ addEventListener() {} }] };
  global.document = { getElementById: (id) => (id === 'seedEntityNav' ? navNode : null) };
  const navAt = genJs.indexOf('function seedRenderEntityNav()'), navEnd = genJs.indexOf('function seedSelectEntity');
  check('seed_gen.js 保留 seedRenderEntityNav', navAt >= 0 && navEnd > navAt);
  if (navAt >= 0 && navEnd > navAt) eval(genJs.slice(navAt, navEnd));
  seedBulkPresetKey = 'standard';
  seedBulkPlans = { standard: { plan: PLAN_STD, summary: SUM_STD } };
  seedRenderEntityNav();
  check('实体导航带规模读数', navNode.innerHTML.indexOf('data-entity="account">测试账号<span class="cnt">9</span>') >= 0 &&
    navNode.innerHTML.indexOf('data-entity="token">代币<span class="cnt">3</span>') >= 0 &&
    navNode.innerHTML.indexOf('data-entity="slot">SFT 槽位<span class="cnt">10</span>') >= 0 &&
    navNode.innerHTML.indexOf('data-entity="vc">VC 凭证<span class="cnt">18</span>') >= 0, navNode.innerHTML);
  check('实体导航不再显示「N 动作」', navNode.innerHTML.indexOf('动作') < 0);
  seedBulkPlans = {};
  seedRenderEntityNav();
  check('计划未就绪时导航不带数字', navNode.innerHTML.indexOf('class="cnt">') < 0, navNode.innerHTML);
  check('预设切换后导航跟着刷新(源码)', /function seedSelectBulkPreset[\s\S]{0,500}seedRenderEntityNav\(\)/.test(seedJs));

  // 短语变化让三个预设的计划失效(源码:initSeedView 的 input 监听)
  check('短语 input 监听触发计划失效', /id === 'seedPhrase' \? 'input' : 'change'[\s\S]{0,260}seedBulkInvalidatePlans\(\)/.test(seedJs));

  finished = true;
  console.log(failed === 0 ? 'test_seed_gen_v4: 全部通过' : '\n' + failed + ' 项断言失败');
  process.exit(failed === 0 ? 0 : 1);
})();
