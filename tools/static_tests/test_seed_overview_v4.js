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

// v4 依赖 seed_overview.js 的全局:这里只注入最小桩
global.SEED_ROLE_LABELS = { admin: '管理员', user: '用户', issuer: '签发方' };
global.seedPrivKey = (phrase, role, name) => 'derived:' + role + ':' + name;
global.apiFetch = () => Promise.resolve({ json: async () => ({ success: true, data: [] }) });
eval(read('static/js/seed_shell.js'));
// SEED_V4_SRC:可指向一份被故意改坏的源码做变异抽查(确认断言有区分度),平时不设
eval(process.env.SEED_V4_SRC ? fs.readFileSync(process.env.SEED_V4_SRC, 'utf8') : read('static/js/seed_overview_v4.js'));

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
check('快照缺失时私钥前端派生兜底', row('kycorg').privateKey === 'derived:issuer:kycorg', row('kycorg').privateKey);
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
check('HTML 无携带私钥的属性', !/data-priv|data-private/i.test(html));
check('HTML 复制私钥的按钮只带账户名、每个有私钥的账号一个',
  (html.match(/data-kind="key" data-name="/g) || []).length === m.accounts.filter((a) => a.privateKey).length &&
  m.accounts.every((a) => html.indexOf('data-kind="key" data-name="' + seedEsc(a.name) + '"') >= 0));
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

  console.log(failed === 0 ? 'test_seed_overview_v4: 全部通过' : '\n' + failed + ' 项断言失败');
  process.exit(failed === 0 ? 0 : 1);
})();
