// tools/static_tests/test_seed_overview_v4.js
// 用法: node tools/static_tests/test_seed_overview_v4.js
// 总览 v4:模型(纯函数)与 HTML(纯函数)。
// 数据主源是数据集实体 + 账号快照;/accounts(依赖动作目录)只是补充信息。
const fs = require('fs');
const path = require('path');
const ROOT = path.join(__dirname, '..', '..');
const read = (p) => fs.readFileSync(path.join(ROOT, p), 'utf8');

let failed = 0;
function check(name, cond, detail) {
  if (cond) console.log('  ok  ' + name);
  else { failed++; console.error('FAIL  ' + name + (detail ? '\n      ' + detail : '')); }
}

// 挂起保护:async 流程没走到收尾(某个 await 永远不回来)时事件循环会空掉,node 以 0 退出 ——
// 断言已经失败了却报成功。没正常收尾一律按失败退出。
let finished = false;
process.on('exit', (code) => { if (!finished && code === 0) process.exitCode = 1; });

// v4 依赖 seed_overview.js 的全局:这里只注入最小桩
global.SEED_ROLE_LABELS = { admin: '管理员', user: '用户', issuer: '签发方' };
global.seedPrivKey = (phrase, role, name) => 'derived:' + role + ':' + name;
global.apiFetch = () => Promise.resolve({ json: async () => ({ success: true, data: [] }) });
eval(read('static/js/seed_shell.js'));
// SEED_V4_SRC:可指向一份被故意改坏的源码做变异抽查(确认断言有区分度),平时不设
const v4Src = process.env.SEED_V4_SRC ? fs.readFileSync(process.env.SEED_V4_SRC, 'utf8') : read('static/js/seed_overview_v4.js');
eval(v4Src);

const clone = (o) => JSON.parse(JSON.stringify(o));
const ds = {
  datasetId: 'd1', seedPhrase: 'ph', stageCount: 668, entities: {
    accounts: [
      { name: 'test10', status: 'ok', did: 'ok' },
      { name: 'admin', status: 'ok', did: 'ok' },
      { name: 'kycorg', status: 'skipped', did: 'skipped' },
      { name: 'test2', status: 'ok', did: 'ok' },
    ],
    multisig: [{ name: 'ms01', status: 'ok', address: 'MS1', threshold: 3, signers: 5 }],
    tokens: [{ symbol: 'ST01', name: 'Seed Token ST01', address: 'T1', decimals: 6 }],
    sfts: [{
      key: 'set01', address: 'S1', slots: [
        { scenario: 'transferable', index: 1, slotId: 1, tokenIds: [1, 2, 3] },
        { scenario: 'burn', index: 1, slotId: 2, tokenIds: [4] },
        { scenario: 'transferable', index: 2, slotId: 3, tokenIds: [5, 6] },
      ],
    }],
    vestings: [{ key: 'vp01', status: 'ok' }],
    credentials: [{ target: 'test2', status: 'ok' }, { target: 'test2', status: 'ok' }, { target: 'test10', status: 'ok' }],
    // 合规代币:旧后端的载荷可能不带 symbol(幂等命中分支),模型须容忍
    compliance: [{ symbol: 'SCUSD', address: 'C1' }],
  },
};
const KEY_ADMIN = 'a1b2c3d4'.repeat(8);   // 64 位 hex:遮蔽后明文不得出现在 HTML 任何位置
const KEY_USER = 'f620a61f'.repeat(8);
const snap = [
  { name: 'admin', address: 'A1', privateKey: KEY_ADMIN, keyType: 'fndsa512' },
  { name: 'test2', address: 'A3', privateKey: KEY_USER, keyType: 'fndsa512' },
];
const ADDR27 = 'hWLoJ6APAjPNoueZ7pdiaSJPpKb';   // 真实地址长度:表格里显示缩略,title 保留全量
const derived = [
  { name: 'kycorg', role: 'issuer', address: ADDR27, curve: 'fndsa512', alias: 'seed-kycorg', subjectType: 'Organization' },
  { name: 'admin', role: 'admin', address: 'A1', alias: 'seed-admin', subjectType: 'Personal' },
  { name: 'test2', role: 'user', address: 'A3', alias: '', subjectType: 'Personal' },
];

// ---------- 纯函数 ----------
check('自然排序 test2 < test10', JSON.stringify(['test10', 'test2', 'test01'].sort(seedNatCmp)) === JSON.stringify(['test01', 'test2', 'test10']));
check('非数字名字按字典序', seedNatCmp('admin', 'kycorg') < 0 && seedNatCmp('a', 'a') === 0);
check('tokenId 连续区间折叠', seedTokenIdsText([50, 51, 52, 53, 69 - 0].concat([54, 55, 56, 57, 58, 59, 60, 61, 62, 63, 64, 65, 66, 67, 68]).sort((a, b) => a - b)) === '50–69');
check('tokenId 零散列出', seedTokenIdsText([1, 5, 9]) === '1, 5, 9');
check('tokenId 超过 6 个且不连续', seedTokenIdsText([1, 3, 5, 7, 9, 11, 13, 15]) === '1, 3, 5, 7, 9, 11 …共 8 个');
check('tokenId 空', seedTokenIdsText([]) === '—' && seedTokenIdsText(null) === '—');
check('MIL 格式', seedFmtMil(9435624) === '9.435624' && seedFmtMil(8099) === '0.008099');
check('MIL 非数值', seedFmtMil(null) === '—' && seedFmtMil('x') === '—' && seedFmtMil('') === '—' && seedFmtMil(undefined) === '—');
check('DID 标签', seedDidLabel('ok') === '已建' && seedDidLabel('skipped') === '已存在' && seedDidLabel('') === '—' && seedDidLabel(undefined) === '—');
check('地址缩略', seedShortAddr('hWLoJ6APAjPNoueZ7pdiaSJPpKb') === 'hWLoJ6APAj…');
check('地址不缩略', seedShortAddr('hWLoJ6APAj') === 'hWLoJ6APAj' && seedShortAddr('') === '');
check('角色推断', seedRoleOf('admin') === 'admin' && seedRoleOf('kycorg') === 'issuer' &&
  seedRoleOf('test01') === 'user' && seedRoleOf('test100') === 'user' && seedRoleOf('ST01') === '');

// ---------- 模型 ----------
const m = seedOverviewModel(ds, snap, derived, null);
const kpi = (k) => m.kpis.filter((x) => x.key === k)[0];
check('KPI 顺序', JSON.stringify(m.kpis.map((x) => x.key)) === JSON.stringify(['accounts', 'tokens', 'multisig', 'sfts', 'vestings', 'credentials', 'did']));
check('KPI 账号', kpi('accounts').value === 4 && kpi('accounts').sub === '管理员 1 · 签发方 1', JSON.stringify(kpi('accounts')));
check('KPI 代币含合规', kpi('tokens').value === 2 && kpi('tokens').sub === '含合规 1', JSON.stringify(kpi('tokens')));
check('KPI 多签带阈值', kpi('multisig').value === 1 && kpi('multisig').sub === '3-of-5', JSON.stringify(kpi('multisig')));
check('KPI SFT 汇总', kpi('sfts').value === 1 && kpi('sfts').sub === '3 槽 · 6 张' && kpi('sfts').hi === true, JSON.stringify(kpi('sfts')));
check('KPI 托管', kpi('vestings').value === 1 && kpi('vestings').sub === '');
check('KPI 凭证按人计数', kpi('credentials').value === 3 && kpi('credentials').sub === '签发给 2 人', JSON.stringify(kpi('credentials')));
check('KPI DID', kpi('did').value === 4 && kpi('did').sub === '共 4 个账号', JSON.stringify(kpi('did')));

check('账号按角色排序 + 自然序', JSON.stringify(m.accounts.map((a) => a.name)) === JSON.stringify(['admin', 'kycorg', 'test2', 'test10']),
  JSON.stringify(m.accounts.map((a) => a.name)));
const row = (n) => m.accounts.filter((x) => x.name === n)[0];
check('账号行取快照地址/私钥', row('admin').address === 'A1' && row('admin').privateKey === KEY_ADMIN && row('admin').curve === 'fndsa512');
check('账号行角色标签', row('admin').roleLabel === '管理员' && row('kycorg').roleLabel === '签发方' && row('test2').roleLabel === '用户');
check('快照缺失时地址取派生表', row('kycorg').address === ADDR27);
check('快照缺失时非 legacy 不派生(59415d7:sha256 是种子非私钥)', row('kycorg').privateKey === '' && row('kycorg').keyMissing === true,
  JSON.stringify([row('kycorg').privateKey, row('kycorg').keyMissing]));
check('别名来自派生表', row('kycorg').alias === 'seed-kycorg' && row('admin').alias === 'seed-admin' && row('test2').alias === '');
check('DID 状态带到行上', row('kycorg').did === 'skipped' && row('admin').did === 'ok');
check('凭证计数落在行上', row('test2').certs === 2 && row('test10').certs === 1 && row('admin').certs === 0);
check('代币行:普通在前合规在后', m.tokens.length === 2 && m.tokens[0].compliance === false &&
  m.tokens[1].compliance === true && m.tokens[1].symbol === 'SCUSD' && m.tokens[1].address === 'C1');
{
  const sc = seedSftScenarios(ds.entities.sfts[0].slots);
  check('SFT 场景聚合', sc.length === 2 && sc[0].key === 'burn' && sc[0].label === '烧卡' && sc[0].count === 1 &&
    sc[1].key === 'transferable' && sc[1].label === '可转移' && sc[1].count === 2, JSON.stringify(sc));
}
check('SFT 集合行汇总', m.sfts[0].slotCount === 3 && m.sfts[0].tokenCount === 6 && m.sfts[0].scenarios.length === 2 && m.sfts[0].address === 'S1');
check('SFT 槽位行', m.sfts[0].slotRows.length === 3 && m.sfts[0].slotRows[2].scenario === 'transferable' &&
  m.sfts[0].slotRows[2].index === 2 && m.sfts[0].slotRows[2].count === 2 && m.sfts[0].slotRows[0].idsText === '1, 2, 3');
check('多签行带地址阈值', m.multisig[0].address === 'MS1' && m.multisig[0].threshold === 3 && m.multisig[0].signers === 5);
check('托管行', m.vestings[0].key === 'vp01' && m.vestings[0].status === 'ok');

// 降级:派生表拿不到(/accounts 400 或目录未加载)时,角色按名字推断,照样出表
const m2 = seedOverviewModel(ds, snap, null, null);
const r2 = (n) => m2.accounts.filter((x) => x.name === n)[0];
check('降级:仍有 4 行', m2.accounts.length === 4);
check('降级:角色按名字推断', r2('admin').roleLabel === '管理员' && r2('kycorg').roleLabel === '签发方' && r2('test2').roleLabel === '用户');
check('降级:多签副标仍带阈值(来自实体)', m2.kpis.filter((x) => x.key === 'multisig')[0].sub === '3-of-5');
check('降级:无派生表时 kycorg 地址为空', r2('kycorg').address === '');
check('降级:无派生表时别名为空', r2('kycorg').alias === '');

// 多签阈值:实体优先,其次计划,都没有 → N 组
const dsNoMsMeta = clone(ds);
dsNoMsMeta.entities.multisig = [{ name: 'ms01', status: 'ok' }, { name: 'ms02', status: 'ok' }];
check('多签无阈值元数据 → N 组', seedOverviewModel(dsNoMsMeta, [], [], null).kpis.filter((x) => x.key === 'multisig')[0].sub === '2 组');
const planMs = { multisig: [{ name: 'ms01', threshold: 2, signerNames: ['a', 'b', 'c'] }] };
check('多签阈值取计划', seedOverviewModel(dsNoMsMeta, [], [], planMs).kpis.filter((x) => x.key === 'multisig')[0].sub === '2-of-3 · 共 2 组');
const manyMs = clone(ds);
manyMs.entities.multisig = [1, 2, 3].map((i) => ({ name: 'ms0' + i, status: 'ok', address: 'M' + i, threshold: 3, signers: 5 }));
check('多签多组标注组数', seedOverviewModel(manyMs, [], [], null).kpis.filter((x) => x.key === 'multisig')[0].sub === '3-of-5 · 共 3 组');

// 旧后端:合规代币实体不带 symbol(幂等命中分支)时不得显示 undefined/null
const dsOldCmp = clone(ds);
dsOldCmp.entities.compliance = [{ symbol: null, address: null }];
const mOld = seedOverviewModel(dsOldCmp, [], [], null);
check('旧后端合规代币字段为空不报错', mOld.tokens.length === 2 && mOld.tokens[1].symbol === '' && mOld.tokens[1].address === '');

// 空数据集
const m0 = seedOverviewModel({ datasetId: 'd0', entities: {} }, [], [], null);
check('空数据集 KPI 全 0', m0.kpis.every((x) => x.value === 0) && m0.accounts.length === 0 && m0.tokens.length === 0);
check('空数据集托管副标', m0.kpis.filter((x) => x.key === 'vestings')[0].sub === '预设未包含');
check('无合规时副标为空', seedOverviewModel({ datasetId: 'x', entities: { tokens: [{ symbol: 'A' }] } }, [], [], null)
  .kpis.filter((x) => x.key === 'tokens')[0].sub === '');
check('只有用户时副标', seedOverviewModel({ datasetId: 'x', entities: { accounts: [{ name: 'test01' }, { name: 'test02' }, { name: 'test03' }] } }, [], [], null)
  .kpis.filter((x) => x.key === 'accounts')[0].sub === '3 个用户');
check('无凭证时副标为空', m0.kpis.filter((x) => x.key === 'credentials')[0].sub === '');

// 旧后端(实体没有 did 字段):DID 读数显示 — 而不是误导性的 0
const dsNoDid = { datasetId: 'x', entities: { accounts: [{ name: 'test01' }, { name: 'test02' }] } };
const didOld = seedOverviewModel(dsNoDid, [], [], null).kpis.filter((x) => x.key === 'did')[0];
check('旧后端无 DID 数据 → 读数为 —', didOld.value === '—' && didOld.sub === '当前服务端未提供', JSON.stringify(didOld));
const didNone = seedOverviewModel({ datasetId: 'x', entities: { accounts: [{ name: 'test01', did: null }, { name: 'test02', did: 'failed' }] } }, [], [], null)
  .kpis.filter((x) => x.key === 'did')[0];
check('有 DID 数据但都没建 → 读数为 0', didNone.value === 0 && didNone.sub === '共 2 个账号', JSON.stringify(didNone));
check('旧后端 DID 列显示 —', seedOverviewHtml(seedOverviewModel(dsNoDid, [], [], null)).indexOf('>—</td><td class="num">0</td>') >= 0);

// ---------- HTML ----------
const html = seedOverviewHtml(m);
check('HTML 有 KPI 条', html.indexOf('class="seed-kpis"') >= 0 && (html.match(/class="seed-kpi[ "]/g) || []).length === 7);
check('HTML SFT 格高亮', /class="seed-kpi hi"/.test(html));
check('HTML 五张表', ['账号', '代币', 'SFT 集合', '多签', '托管计划'].every((t) => html.indexOf('<h3>' + t + '</h3>') >= 0));
check('HTML 账号表头', ['名称', '角色', '地址', '私钥', '余额 (MIL)', 'DID', '凭证', '别名', '操作']
  .every((h) => html.indexOf('>' + h + '</th>') >= 0));
check('HTML 表格可横向滚动', html.indexOf('seed-tbl-wrap') >= 0);
check('HTML 合规代币带标记', html.indexOf('持证可转') >= 0 && html.indexOf('SCUSD') >= 0);
check('HTML DID 标签', html.indexOf('已建') >= 0 && html.indexOf('已存在') >= 0);
check('HTML 多签阈值', html.indexOf('3-of-5') >= 0 && html.indexOf('MS1') >= 0);
check('HTML 场景标签', html.indexOf('>可转移') >= 0 && html.indexOf('>烧卡') >= 0 && html.indexOf('>合并') < 0);
check('HTML 长地址显示缩略、title 保留全量', html.indexOf('title="' + ADDR27 + '"') >= 0 && html.indexOf('>hWLoJ6APAj…<') >= 0 &&
  html.indexOf('>' + ADDR27 + '<') < 0);
check('HTML 行数不超过阈值时不折叠', html.indexOf('seed-more-row') < 0 && html.indexOf(' folded') < 0);

// 私钥:默认遮蔽,明文不进 HTML(任何位置,包括属性)
check('HTML 私钥默认遮蔽', html.indexOf(KEY_ADMIN) < 0 && html.indexOf(KEY_USER) < 0 &&
  html.indexOf('derived:issuer:kycorg') < 0, 'privateKey leaked');
check('HTML 私钥遮蔽形式', html.indexOf(KEY_ADMIN.slice(0, 10) + '…') >= 0 && html.indexOf(KEY_USER.slice(0, 10) + '…') >= 0);
// fndsa512 的私钥是 2562 位 hex(2026-12-09 实测),签发方是 64 位:遮蔽逻辑不能依赖私钥长度
const KEY_LONG = 'ab12cd34'.repeat(320) + '56';
const htmlLong = seedOverviewHtml(seedOverviewModel(ds, [{ name: 'admin', address: 'A1', privateKey: KEY_LONG, keyType: 'fndsa512' }], null, null));
check('HTML 长私钥同样遮蔽', KEY_LONG.length === 2562 && htmlLong.indexOf(KEY_LONG) < 0 && htmlLong.indexOf(KEY_LONG.slice(0, 10) + '…') >= 0 &&
  htmlLong.indexOf(KEY_LONG.slice(0, 11)) < 0, 'privateKey leaked');
check('HTML 无携带私钥的属性', !/data-priv|data-private/i.test(html));
check('HTML 复制私钥的按钮只带账户名、每个有私钥的账号一个(59415d7 后无私钥账号无按钮)',
  (html.match(/data-kind="key" data-name="/g) || []).length === m.accounts.filter((a) => a.privateKey).length &&
  m.accounts.filter((a) => a.privateKey).every((a) => html.indexOf('data-kind="key" data-name="' + seedEsc(a.name) + '"') >= 0));
check('HTML 余额列占位', html.indexOf('class="num seed-bal" data-addr="A1"') >= 0 && html.indexOf('data-addr="A1">—<') >= 0);
check('HTML 有筛选框', html.indexOf('id="seedAcctFilter"') >= 0);
check('不超过阈值时没有展开按钮', html.indexOf('data-act="fold"') < 0);
check('HTML SFT 可展开', html.indexOf('data-act="sft-toggle" data-sft="set01"') >= 0);
check('HTML SFT 默认收起槽位明细', html.indexOf('seed-detail') < 0);

// 折叠:超过 30 个账号时第 31 行起隐藏
const dsMany = { datasetId: 'dm', seedPhrase: 'ph', entities: { accounts: Array.from({ length: 32 }, (_, i) => ({ name: 'test' + (i + 1), did: 'ok' })) } };
const htmlMany = seedOverviewHtml(seedOverviewModel(dsMany, [], [], null));
check('超过 30 行时折叠', htmlMany.indexOf('seed-acct-tbl folded') >= 0 && (htmlMany.match(/seed-more-row/g) || []).length === 2, String((htmlMany.match(/seed-more-row/g) || []).length));
check('展开按钮文案含总数', htmlMany.indexOf('展开全部 32 个') >= 0);

// 转义:实体字段来自链上/用户输入,一律不得当 HTML 执行
const evil = clone(ds);
evil.entities.accounts.push({ name: '<img src=x onerror=alert(1)>', did: 'ok' });
const evilHtml = seedOverviewHtml(seedOverviewModel(evil, [], null, null));
check('HTML 转义账号名', evilHtml.indexOf('<img') < 0 && evilHtml.indexOf('&lt;img') >= 0);
const evilTok = clone(ds);
evilTok.entities.tokens[0].symbol = '<script>1</script>';
const evilTokHtml = seedOverviewHtml(seedOverviewModel(evilTok, [], null, null));
check('HTML 转义代币符号', evilTokHtml.indexOf('<script') < 0 && evilTokHtml.indexOf('&lt;script') >= 0);
const evilSft = clone(ds);
evilSft.entities.sfts[0].key = '"><b>';
check('HTML 转义 SFT 集合键(属性内)', seedOverviewHtml(seedOverviewModel(evilSft, [], null, null)).indexOf('"><b>') < 0);
const evilSnap = [{ name: 'admin', address: '"><i>', privateKey: '"><u>' }];
const evilSnapHtml = seedOverviewHtml(seedOverviewModel(ds, evilSnap, null, null));
check('HTML 转义地址(属性内)', evilSnapHtml.indexOf('"><i>') < 0 && evilSnapHtml.indexOf('>&quot;&gt;&lt;i&gt;<') >= 0);

// 空态:没有数据集时给引导而不是报错
const emptyHtml = seedOverviewHtml(seedOverviewModel(null, [], [], null));
check('空态引导去生成页', emptyHtml.indexOf('暂无数据集') >= 0 && emptyHtml.indexOf('data-goto="generate"') >= 0);
check('空态仍出 KPI 条(全 0)', emptyHtml.indexOf('class="seed-kpis"') >= 0);
check('空态不出五张空表', emptyHtml.indexOf('<h3>账号</h3>') < 0);

// ---------- 入口与取数 ----------
check('入口函数存在', typeof seedRenderDatasetEntities === 'function' && typeof seedEnsureSnapshot === 'function' &&
  typeof seedRenderDatasetSelect === 'function' && typeof seedRepaintOverview === 'function');

(async () => {
  // 快照:网络失败不缓存(下次重试),成功(含空)缓存
  let calls = 0;
  global.apiFetch = () => {
    calls++;
    return calls === 1 ? Promise.reject(new Error('net')) : Promise.resolve({ json: async () => ({ success: true, data: { accounts: [{ name: 'a' }] } }) });
  };
  const s1 = await seedEnsureSnapshot('d9');
  check('快照网络失败返回空且不缓存', s1.length === 0 && !seedOv4.snapshots.d9 && calls === 1);
  const s2 = await seedEnsureSnapshot('d9');
  check('快照重试成功并缓存', s2.length === 1 && seedOv4.snapshots.d9.length === 1 && calls === 2);
  const s3 = await seedEnsureSnapshot('d9');
  check('快照命中缓存不再请求', s3.length === 1 && calls === 2);
  let called = false;
  global.apiFetch = () => { called = true; return Promise.resolve({ json: async () => ({}) }); };
  check('无 datasetId 不请求', (await seedEnsureSnapshot('')).length === 0 && !called);
  global.apiFetch = () => Promise.resolve({ json: async () => ({ success: false, message: 'not found' }) });
  check('404(无快照)缓存为空,不反复请求', (await seedEnsureSnapshot('d404')).length === 0 && Array.isArray(seedOv4.snapshots.d404) && seedOv4.snapshots.d404.length === 0);

  // 下拉框(v3 原样迁入):显示可读短语
  const sel = { innerHTML: '' };
  global.document = { getElementById: (id) => (id === 'seedDatasetSel' ? sel : null), addEventListener() {}, querySelectorAll() { return []; } };
  seedRenderDatasetSelect([{ datasetId: 'a1', seedPhrase: 'ph-a' }, { datasetId: 'b2', seedPhrase: 'ph-b', legacy: true }]);
  check('数据集下拉', (sel.innerHTML.match(/<option /g) || []).length === 2 && sel.innerHTML.indexOf('value="a1"') >= 0 &&
    sel.innerHTML.indexOf('ph-b (legacy)') >= 0, sel.innerHTML);
  seedRenderDatasetSelect([]);
  check('无数据集时下拉给占位', sel.innerHTML.indexOf('无数据集') >= 0);

  // ---------- 入口:下拉 → 选数据集 → 取快照 → 渲染 ----------
  const cards = { innerHTML: '', listeners: [], addEventListener(t) { this.listeners.push(t); } };
  const info = { textContent: '' };
  const railCnt = { textContent: '' };
  global.document = {
    getElementById: (id) => ({ seedOverviewCards: cards, seedDatasetSel: sel, seedDatasetInfo: info, seedRailCntAccounts: railCnt })[id] || null,
    addEventListener() {}, querySelectorAll() { return []; },
  };
  global.seedPickDataset = (list) => list[0] || null;
  global.seedOverviewState = { accounts: [], plan: null };
  let fetched = 0;
  global.apiFetch = (url) => {
    fetched++;
    return Promise.resolve({ json: async () => ({ success: true, data: { accounts: snap } }) });
  };
  seedOv4.snapshots = {};
  seedOv4.bound = false;
  cards.innerHTML = '';
  info.textContent = '';
  seedRenderDatasetEntities([ds]);
  check('入口立即渲染一次(不等快照)', cards.innerHTML.indexOf('class="seed-kpis"') >= 0 && fetched === 1);
  check('入口更新数据集说明(id + 阶段数)', info.textContent === '数据集 d1 · 668 个阶段', info.textContent);
  check('入口更新左栏账号读数', railCnt.textContent === '4', railCnt.textContent);
  check('入口绑定 click 与 input 委托', cards.listeners.indexOf('click') >= 0 && cards.listeners.indexOf('input') >= 0);
  const listenersAfter = cards.listeners.length;
  seedRenderDatasetEntities([ds]);
  check('入口重复调用不重复绑定', cards.listeners.length === listenersAfter && fetched === 1);
  await new Promise((r) => setTimeout(r, 20));
  check('快照到了之后内存表有私钥', seedOv4.keys.admin === KEY_ADMIN && seedOv4.addrOf.admin === 'A1');
  check('快照已缓存', Array.isArray(seedOv4.snapshots.d1) && seedOv4.snapshots.d1.length === 2);
  check('内存表的私钥不进 DOM', cards.innerHTML.indexOf(KEY_ADMIN) < 0 && cards.innerHTML.indexOf(KEY_ADMIN.slice(0, 10) + '…') >= 0);
  seedRenderDatasetEntities([]);
  check('无数据集 → 空态 + 左栏归零', cards.innerHTML.indexOf('暂无数据集') >= 0 && railCnt.textContent === '0');

  // 在途合并:上一次请求还没回来时再调,不重复发请求
  let inflightCalls = 0, releaseFetch = null;
  global.apiFetch = () => { inflightCalls++; return new Promise((r) => { releaseFetch = r; }); };
  const pa = seedEnsureSnapshot('dinflight');
  const pb = seedEnsureSnapshot('dinflight');
  check('在途请求合并为一个', inflightCalls === 1 && pa === pb, 'calls=' + inflightCalls);
  releaseFetch({ json: async () => ({ success: true, data: { accounts: [] } }) });
  await pa;
  check('在途结束后空结果已缓存', inflightCalls === 1 && Array.isArray(seedOv4.snapshots.dinflight) && seedOv4.snapshots.dinflight.length === 0);

  // ==================== 交互:余额 / 筛选 / 行内按钮 / 导出 ====================

  // seedLoadBalances 限并发:峰值恰好等于并发数;乱序回来仍按地址归位;单点失败不拖累其余
  {
    let active = 0, peak = 0, ones = 0;
    const addrs = Array.from({ length: 10 }, (_, i) => 'A' + i);
    const out = await seedLoadBalances(addrs, 3, (a) => {
      active++; peak = Math.max(peak, active);
      const odd = Number(a.slice(1)) % 2 === 1;      // 奇数地址慢一点,且返回非数值
      return new Promise((r) => setTimeout(() => { active--; r(odd ? '查询失败' : 100 + Number(a.slice(1))); }, odd ? 12 : 2));
    }, () => { ones++; });
    check('余额:峰值并发 = 3', peak === 3, 'peak=' + peak);
    check('余额:乱序返回仍按地址归位', out.A0 === 100 && out.A8 === 108 && Object.keys(out).length === 10, JSON.stringify(out));
    check('余额:非数值 → null', out.A1 === null && out.A9 === null);
    check('余额:onOne 每个地址回调一次', ones === 10, 'ones=' + ones);
    const out2 = await seedLoadBalances(['a', 'b', 'c'], 6, (x) => (x === 'b' ? Promise.reject(new Error('500')) : Promise.resolve(5)), null);
    check('余额:单点 reject 不阻塞其余', out2.a === 5 && out2.b === null && out2.c === 5, JSON.stringify(out2));
    check('余额:空输入立即完成', Object.keys(await seedLoadBalances([], 6, () => Promise.resolve(1), null)).length === 0);
  }

  // seedLoadOverviewBalances:会话内缓存 + 在途去重 + 查到一个填一个;失败只在刷新后重查
  {
    const cells = {};
    const cell = (addr) => { const c = { textContent: '—' }; (cells[addr] = cells[addr] || []).push(c); return c; };
    global.document = {
      getElementById: () => null,
      querySelectorAll: (q) => { const mm = /^\.seed-bal\[data-addr="(.*)"\]$/.exec(q); return mm ? (cells[mm[1]] || []) : []; },
    };
    // 请求手动放行:不依赖定时器精度(Windows 上 setTimeout(0) 可能十几毫秒,在途窗口抓不住)
    const asked = [], resolvers = {};
    global.apiFetch = (url) => {
      const addr = decodeURIComponent(url.split('/').pop());
      asked.push(addr);
      return new Promise((r) => { resolvers[addr] = r; });
    };
    seedOv4.balances = {};
    const accts = [{ name: 'u1', address: 'X' }, { name: 'u2', address: 'Y' }];
    cell('X'); cell('Y');
    const pb = seedLoadOverviewBalances(accts);
    await new Promise((r) => setTimeout(r, 0));       // 首批请求已发出,仍挂在 resolvers 上
    seedLoadOverviewBalances(accts);                 // 在途:不得重复入队
    await new Promise((r) => setTimeout(r, 0));
    check('余额列:在途不重复请求', asked.length === 2, JSON.stringify(asked));
    check('余额列:在途显示 …(与「没查到」的 — 区分)', cells.X[0].textContent === '…' && cells.Y[0].textContent === '…',
      cells.X[0].textContent + '|' + cells.Y[0].textContent);
    seedOv4BalLoading.Q = true;
    check('余额列:重渲时在途仍是 …', seedAcctRowHtml({ name: 'q', address: 'Q', privateKey: '' }, 0).indexOf('data-addr="Q">…<') >= 0);
    delete seedOv4BalLoading.Q;
    resolvers.X({ json: async () => ({ success: true, data: { balance: 1000000 } }) });
    resolvers.Y({ json: async () => ({ success: false, message: '512' }) });
    await pb;
    check('余额列:成功回填 6 位小数', cells.X[0].textContent === '1.000000' && seedOv4.balances.X === 1000000, cells.X[0].textContent);
    check('余额列:失败显示 — 且记为 null', cells.Y[0].textContent === '—' && seedOv4.balances.Y === null);
    check('余额列:失败带悬停提示,成功不带', String(cells.Y[0].title).indexOf('查询失败') >= 0 && cells.X[0].title === '',
      cells.Y[0].title + '|' + cells.X[0].title);
    seedLoadOverviewBalances(accts);
    await new Promise((r) => setTimeout(r, 0));
    check('余额列:查过的(含失败)不自动重查', asked.length === 2, JSON.stringify(asked));
    seedForgetFailedBalances();
    const pc = seedLoadOverviewBalances(accts);
    await new Promise((r) => setTimeout(r, 0));
    check('余额列:刷新后只重查失败的', asked.length === 3 && asked[2] === 'Y', JSON.stringify(asked));
    resolvers.Y({ json: async () => ({ success: true, data: { balance: 1000000 } }) });
    await pc;
    check('余额列:重查成功回填', cells.Y[0].textContent === '1.000000');
  }

  // seedApplyFilter:按筛选词显隐(名称/地址,大小写不敏感);有筛选词时被折叠的行也要能露出来
  {
    const mkRow = (name, i, n) => ({
      className: i >= 30 ? 'seed-acc-row seed-more-row' : 'seed-acc-row', style: {},
      getAttribute: (k) => (k === 'data-q' ? (name + ' addr' + n).toLowerCase() : null),
    });
    const rows = Array.from({ length: 40 }, (_, i) => mkRow('test' + (i + 1), i, i + 1));
    // 第 3 行下方挂着证书面板行(不是账号行)
    rows.splice(3, 0, { className: '', style: {}, getAttribute: () => null });
    const box = { querySelectorAll: (q) => (q === '.seed-acct-tbl tbody tr' ? rows : []) };
    const shown = () => rows.filter((x) => x.style.display !== 'none').length;
    seedOv4.filter = '';
    seedOv4.fold = true;
    seedApplyFilter(box);
    check('筛选:无筛选词时只显示前 30 行', shown() === 31 && rows[0].style.display === '' && rows[31].style.display === 'none', 'shown=' + shown());
    seedOv4.fold = false;
    seedApplyFilter(box);
    check('筛选:展开后全部显示', shown() === 41);
    seedOv4.fold = true;
    seedOv4.filter = 'TEST3';                          // 大写:函数自己转小写
    seedApplyFilter(box);
    // test3、test30–test39 共 11 行(其中 test31 起是折叠行),加上 test3 行下方的面板行
    check('筛选:大小写不敏感,命中的折叠行也显示',
      shown() === 12 && rows[38].style.display === 'table-row' && rows[0].style.display === 'none', 'shown=' + shown());
    seedOv4.filter = 'test5';                          // test3 不再命中 → 它下方的面板行跟着隐藏
    seedApplyFilter(box);
    check('筛选:目标行隐藏时面板行跟着隐藏', rows[3].style.display === 'none' && rows[5].style.display !== 'none');
    seedOv4.filter = 'addr3';
    seedApplyFilter(box);
    // addr3、addr30–addr39 共 11 行,加上 test3 行下方的面板行
    check('筛选:可按地址片段匹配', shown() === 12, 'shown=' + shown());
    seedOv4.filter = 'zzz';
    seedApplyFilter(box);
    check('筛选:无匹配时全部隐藏', shown() === 0);
    seedOv4.filter = '';
  }

  // seedOv4Action:私钥显隐 / 复制 / 证书面板 / 折叠 / SFT 明细
  {
    const keySpan = { textContent: '' }, keyBtn = { textContent: '显示' };
    keyBtn.parentElement = { querySelector: (q) => (q === '.seed-key' ? keySpan : null) };
    keyBtn.getAttribute = (k) => ({ 'data-act': 'key', 'data-name': 'test2' })[k];
    const mkBtn = (attrs) => ({ getAttribute: (k) => (attrs[k] == null ? null : attrs[k]), parentElement: { querySelector: () => null }, textContent: '' });
    seedOv4.keys = { test2: KEY_USER, admin: KEY_ADMIN };
    seedOv4.addrOf = { test2: 'A3' };
    seedOv4.reveal = {};
    seedOv4Action('key', keyBtn);
    check('显示私钥:明文写入单元格', keySpan.textContent === KEY_USER && keyBtn.textContent === '隐藏');
    check('已显示的账号重渲后保持显示', seedAcctRowHtml(row('test2'), 0).indexOf(KEY_USER) >= 0);
    seedOv4Action('key', keyBtn);
    check('隐藏私钥:恢复遮蔽', keySpan.textContent === KEY_USER.slice(0, 10) + '…' && keyBtn.textContent === '显示');
    check('未点显示的账号重渲后仍是遮蔽', seedAcctRowHtml(row('test2'), 0).indexOf(KEY_USER) < 0);

    let copied = null;
    global.seedCopyText = (t, msg) => { copied = [t, msg]; };
    seedOv4Action('copy', mkBtn({ 'data-kind': 'key', 'data-name': 'test2' }));
    check('复制私钥取内存表', copied[0] === KEY_USER && copied[1] === '私钥已复制: test2');
    seedOv4Action('copy', mkBtn({ 'data-kind': 'addr', 'data-name': 'test2' }));
    check('复制账号地址', copied[0] === 'A3' && copied[1] === '地址已复制: test2');
    seedOv4Action('copy', mkBtn({ 'data-kind': 'addr', 'data-name': 'ST01', 'data-addr': 'T1' }));
    check('复制非账号实体地址:以按钮自带地址为准', copied[0] === 'T1' && copied[1] === '地址已复制: ST01');
    check('HTML 地址复制按钮自带地址(代币/多签/SFT 都能复制)',
      html.indexOf('data-kind="addr" data-name="ST01" data-addr="T1"') >= 0 && html.indexOf('data-name="ms01" data-addr="MS1"') >= 0 &&
      html.indexOf('data-name="set01" data-addr="S1"') >= 0);

    let panelArg = null;
    global.openVcIssuePanel = (r) => { panelArg = r; };
    seedOv4Action('vc-issue', mkBtn({ 'data-name': 'test2' }));
    check('发证书带账号名与地址', panelArg && panelArg.name === 'test2' && panelArg.address === 'A3', JSON.stringify(panelArg));
    global.seedToggleCertsPanel = (r) => { panelArg = r; };
    panelArg = null;
    seedOv4Action('vc-view', mkBtn({ 'data-name': 'test2' }));
    check('证书面板带账号名与地址', panelArg && panelArg.name === 'test2' && panelArg.address === 'A3', JSON.stringify(panelArg));

    const box2 = { innerHTML: '', querySelectorAll: () => [] };
    global.document.getElementById = (id) => (id === 'seedOverviewCards' ? box2 : null);
    seedOv4.model = seedOverviewModel(dsMany, [], [], null);       // 32 个账号:会折叠
    seedOv4.fold = false;
    seedOv4Action('fold', mkBtn({}));
    check('折叠开关翻转并重渲', seedOv4.fold === true && box2.innerHTML.indexOf(' folded') >= 0);
    seedOv4.openSft = {};
    seedOv4.model = m;
    seedOv4Action('sft-toggle', mkBtn({ 'data-sft': 'set01' }));
    check('SFT 明细展开并重渲', seedOv4.openSft.set01 === true && box2.innerHTML.indexOf('seed-detail') >= 0);
  }

  // 导出:复制与下载共用同一份文本;账号表 = 快照行 ∪ 页面模型里多出来的账号
  {
    const pay = seedExportPayload(Object.assign({}, ds, { modules: { actions: { 'sft.slot:a': { slotId: 1 } } } }), snap);
    check('导出字段', ['seedPhrase', 'datasetId', 'exportedAt', 'note', 'accounts', 'entities', 'stages'].every((k) => k in pay));
    check('导出带入实体与阶段', pay.stages.actions['sft.slot:a'].slotId === 1 && pay.entities.tokens.length === 1);
    check('导出注明含私钥', pay.note.indexOf('私钥') >= 0);
    check('导出:快照未取到时在备注里说明', seedExportPayload(ds, [], false).note.indexOf('快照') >= 0);
    // 模型不属于这个数据集(或还没渲染):原样带快照行,且不改动原行
    seedOv4.model = seedOverviewModel(dsMany, [], [], null);        // dsId = dm
    const snapOnly = seedExportPayload(ds, snap, true);
    check('导出:只有快照时原样带入', JSON.stringify(snapOnly.accounts) === JSON.stringify(snap) && snapOnly.accounts !== snap);
    // 模型属于这个数据集:快照只有 admin / test2,模型还有 kycorg / test10 —— 并进来,一个账号都不少
    // (2026-12-09 实测:full 数据集 102 个账号,快照 101 行,签发方缺席)
    seedOv4.model = m;                                               // dsId = d1
    const merged = seedExportPayload(ds, snap, true);
    check('导出并上快照里没有的账号', merged.accounts.map((a) => a.name).join() === 'admin,kycorg,test2,test10',
      JSON.stringify(merged.accounts.map((a) => a.name)));
    const ea = (n) => merged.accounts.filter((a) => a.name === n)[0];
    check('导出:快照行保留服务端字段,并补上角色 / DID', ea('admin').keyType === 'fndsa512' && ea('admin').privateKey === KEY_ADMIN &&
      ea('admin').role === 'admin' && ea('admin').did === 'ok');
    check('导出:补进来的账号带地址不造私钥(59415d7)', ea('kycorg').address === ADDR27 && !ea('kycorg').privateKey && ea('kycorg').role === 'issuer');
    check('导出文件名', seedExportFileName('milon-devnet-seed-v1', '7737') === 'seed-milon-devnet-seed-v1-7737.json');
    check('导出文件名替换非法字符', seedExportFileName('a/b:c*d e.f', 'x1') === 'seed-a_b_c_d_e_f-x1.json');
    check('导出文件名 tolerate 空值', seedExportFileName('', 'x1') === 'seed-seed-x1.json' && seedExportFileName('ph', '') === 'seed-ph-dataset.json');
  }
  {
    seedOv4.snapshots = { d1: snap };
    seedPickDataset = (list) => list[0] || null;
    global.seedOverviewState = { datasets: [ds] };
    const text = seedExportDatasetText();
    const parsed = JSON.parse(text);
    check('导出文本含账号快照与实体', parsed.accounts[0].privateKey === KEY_ADMIN && parsed.entities.tokens.length === 1 && parsed.datasetId === 'd1');
    global.seedOverviewState = { datasets: [] };
    check('没有数据集时导出文本为空', seedExportDatasetText() === '');
  }

  // 切换数据集:不沿用上一个数据集的「已显示私钥」/ SFT 展开 / 筛选词
  {
    global.seedPickDataset = (list) => list[0] || null;
    global.seedOverviewState = { accounts: [], plan: null };
    seedOv4.snapshots = { d1: snap };
    global.apiFetch = () => Promise.resolve({ json: async () => ({ success: true, data: { accounts: [] } }) });
    seedOv4.reveal = { admin: true }; seedOv4.openSft = { set01: true }; seedOv4.filter = 'test'; seedOv4.dsId = 'someone-else';
    const box3 = { innerHTML: '', addEventListener() {}, querySelectorAll: () => [] };
    global.document.getElementById = (id) => (id === 'seedOverviewCards' ? box3 : null);
    seedRenderDatasetEntities([ds]);
    check('切换数据集后重置显示状态', !seedOv4.reveal.admin && !seedOv4.openSft.set01 && seedOv4.filter === '' && box3.innerHTML.indexOf(KEY_ADMIN) < 0,
      JSON.stringify([seedOv4.reveal, seedOv4.openSft, seedOv4.filter]));
  }

  // 源码守卫:接线与账号本分离
  {
    const ovSrc = read('static/js/seed_overview.js'), bookSrc = read('static/js/account_book.js'), htmlSrc = read('static/index.html');
    check('接线:导出与删除两个按钮', v4Src.indexOf("getElementById('seedOverviewExport')") >= 0 && v4Src.indexOf("getElementById('seedDatasetDelete')") >= 0);
    check('删除走已有的本地记录删除接口', v4Src.indexOf("'/api/tool/seed/dataset/' + encodeURIComponent(id), { method: 'DELETE' })") >= 0);
    check('账号本不再按数据集快照', bookSrc.indexOf('refreshAccountBookByDataset') < 0 && bookSrc.indexOf('account-snapshot') < 0);
    check('账号本仍保留证书入口与导入按钮', bookSrc.indexOf("text: '证书'") >= 0 && bookSrc.indexOf('seedToggleCertsPanel') >= 0 && bookSrc.indexOf('renderAccountBookFromAccounts') >= 0);
    check('页面不再有快照提示,导入入口仍在', htmlSrc.indexOf('accountBookSnapshotHint') < 0 && htmlSrc.indexOf('accountBookFromAccountsBtn') >= 0);
    check('账号本空态指向总览', bookSrc.indexOf('播种账号见上方总览') >= 0);
    check('「复制全部 JSON」复制导出文本', ovSrc.indexOf("seedCopyText(seedExportDatasetText(), '总览已复制(JSON)')") >= 0);
  }

  finished = true;
  console.log(failed === 0 ? 'test_seed_overview_v4: 全部通过' : '\n' + failed + ' 项断言失败');
  process.exit(failed === 0 ? 0 : 1);
})();
