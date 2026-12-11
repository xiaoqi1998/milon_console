// tools/static_tests/test_seed_coverage_v4.js
// 用法: node tools/static_tests/test_seed_coverage_v4.js
// 方法覆盖 v4:汇总条 + 按 app 的进度行 + 左栏覆盖率读数。
const fs = require('fs');
const path = require('path');
const ROOT = path.join(__dirname, '..', '..');
const read = (p) => fs.readFileSync(path.join(ROOT, p), 'utf8');

let failed = 0;
function check(name, cond, detail) {
  if (cond) console.log('  ok  ' + name);
  else { failed++; console.error('FAIL  ' + name + (detail ? '\n      ' + detail : '')); }
}
let finished = false;
process.on('exit', (code) => { if (!finished && code === 0) process.exitCode = 1; });

const html = read('static/index.html');
const covSrc = read('static/js/seed_coverage.js');
eval(read('static/js/seed_shell.js'));      // seedEsc / seedRailCount
eval(covSrc);                               // document 未定义:末尾的初始化守卫不触发

// ---------- 纯函数 ----------
check('百分比:35/357 = 10%', seedPct(35, 357) === 10);
check('百分比:总数为 0 → 0', seedPct(0, 0) === 0 && seedPct(3, 0) === 0);
check('百分比:夹取上限', seedPct(5, 4) === 100 && seedPct(99, 1) === 100);
check('百分比:夹取下限', seedPct(-1, 10) === 0);
check('百分比:四舍五入', seedPct(1, 3) === 33 && seedPct(2, 3) === 67 && seedPct(1, 2) === 50);
check('百分比:缺值不报错', seedPct(undefined, undefined) === 0 && seedPct(null, 10) === 0);

const sum = seedCoverageSummaryHtml({ covered: 35, total: 357 });
check('汇总条:结构与读数', sum.indexOf('seed-covsum') >= 0 && sum.indexOf('35') >= 0 && sum.indexOf('357') >= 0 &&
  sum.indexOf('width:10%') >= 0 && sum.indexOf('已覆盖 10%') >= 0, sum);
check('汇总条:大数字在前', /class="big">35 <span class="muted">357<\/span>/.test(sum), sum);
check('汇总条:数值转义', seedCoverageSummaryHtml({ covered: '<b>', total: '<i>' }).indexOf('<b>') < 0 &&
  seedCoverageSummaryHtml({ covered: '<b>', total: '<i>' }).indexOf('<i>') < 0);
check('汇总条:空数据', seedCoverageSummaryHtml({ covered: 0, total: 0 }).indexOf('width:0%') >= 0 &&
  seedCoverageSummaryHtml({ covered: 0, total: 0 }).indexOf('已覆盖 0%') >= 0);

const row = seedCoverageRowHtml({ app: 'sftoken', covered: 7, total: 46, blocked: 0, methods: [] });
check('app 行:名字 + 进度条 + 覆盖数 + 徽标', row.indexOf('sftoken') >= 0 && row.indexOf('width:15%') >= 0 &&
  row.indexOf('7 / 46') >= 0 && row.indexOf('39 待归因') >= 0, row);
check('app 行:有 pending 用待归因徽标', row.indexOf('seed-badge seed-badge-todo') >= 0);
check('app 行:全覆盖徽标', seedCoverageRowHtml({ app: 'x', covered: 3, total: 3 }).indexOf('全覆盖') >= 0 &&
  seedCoverageRowHtml({ app: 'x', covered: 3, total: 3 }).indexOf('seed-badge-ok') >= 0);
check('app 行:待归因数 = 总数 - 已覆盖 - 已归因', seedCoverageRowHtml({ app: 'x', covered: 0, total: 15, blocked: 0 }).indexOf('15 待归因') >= 0);
check('app 行:只有已归因时显示不可达徽标', seedCoverageRowHtml({ app: 'x', covered: 2, total: 15, blocked: 13 }).indexOf('13 已归因不可达') >= 0);
check('app 行:app 名转义', seedCoverageRowHtml({ app: '<b>', covered: 0, total: 1 }).indexOf('<b>') < 0);
check('app 行:缺字段不出现 NaN / undefined', (() => {
  const h = seedCoverageRowHtml({});
  return h.indexOf('NaN') < 0 && h.indexOf('undefined') < 0 && h.indexOf('0 / 0') >= 0;
})());

// ---------- 页面与渲染 ----------
check('HTML 有汇总容器', html.indexOf('id="seedCoverageSummary"') >= 0);
check('HTML 汇总容器在 app 列表之前', html.indexOf('id="seedCoverageSummary"') < html.indexOf('id="seedCoverageAppList"'));
check('HTML 不再有旧的统计行', html.indexOf('id="seedCoverageStat"') < 0);
check('源码不再写旧的统计元素', covSrc.indexOf("getElementById('seedCoverageStat')") < 0);

const mkCls = (init) => {
  const s = new Set(init);
  return { toggle(c, f) { if (f) s.add(c); else s.delete(c); }, contains(c) { return s.has(c); }, add(c) { s.add(c); }, remove(c) { s.delete(c); } };
};
const summary = { innerHTML: '' };
const box = { innerHTML: '', querySelectorAll: () => [] };
const rail = { textContent: '' };
const nodes = { seedCoverageSummary: summary, seedCoverageAppList: box, seedRailCntCoverage: rail, seedCoverageFilter: { value: '' } };
global.document = { getElementById: (id) => nodes[id] || null, addEventListener() {}, querySelectorAll: () => [] };
const toasts = [];
global.showToast = (m, t) => toasts.push([m, t]);
global.seedSwitchTab = () => {};

seedCoverageData = { total: 357, covered: 35, apps: [
  { app: 'system', covered: 0, total: 15, methods: [{ name: 'GetBlock', kind: 'view', covered: false, blocker: 'chain_bootstrap_only', actions: [] }] },
  { app: 'sftoken', covered: 7, total: 46, methods: [
    { name: 'CreateSft', kind: 'tx', covered: true, actions: ['sft.create'] },
    { name: 'Mint', kind: 'tx', covered: false, actions: [] },
    { name: 'Burn', kind: 'tx', covered: true, actions: ['sft.post_burn', 'unknown.action'] },
  ] },
  { app: 'allcovered', covered: 2, total: 2, methods: [{ name: 'A', kind: 'tx', covered: true, actions: [] }, { name: 'B', kind: 'tx', covered: true, actions: [] }] },
] };
seedRenderCoverage();
check('渲染:汇总条', summary.innerHTML.indexOf('35') >= 0 && summary.innerHTML.indexOf('357') >= 0 && summary.innerHTML.indexOf('width:10%') >= 0, summary.innerHTML);
check('渲染:左栏覆盖率读数', rail.textContent === '35/357', rail.textContent);
check('渲染:三个 app 各一段', (box.innerHTML.match(/<details class="seed-cov-app"/g) || []).length === 3);
check('渲染:app 行用进度条', box.innerHTML.indexOf('seed-cov-name') >= 0 && box.innerHTML.indexOf('width:15%') >= 0 && box.innerHTML.indexOf('7 / 46') >= 0);
check('渲染:未覆盖的 app 默认展开,全覆盖的收起', /<details class="seed-cov-app" open>[\s\S]{0,220}system/.test(box.innerHTML) &&
  !/<details class="seed-cov-app" open>[\s\S]{0,220}allcovered/.test(box.innerHTML), box.innerHTML.slice(0, 300));
check('渲染:方法表保留(方法 / 类型 / 状态 / 动作)', box.innerHTML.indexOf('<th>方法</th>') >= 0 && box.innerHTML.indexOf('CreateSft') >= 0 &&
  box.innerHTML.indexOf('不可达·') >= 0);
check('渲染:已覆盖动作仍可跳生成页', box.innerHTML.indexOf('class="btn btn-secondary btn-sm seed-cov-goto" data-entity="sft"') >= 0);
check('渲染:未知动作只显示代码', box.innerHTML.indexOf('<code>unknown.action</code>') >= 0);
check('渲染:动作名转义(按钮与代码两种)', (() => {
  // 按钮分支:临时给映射表加一条带标签的动作名,看它是否被转义;结束后还原
  SEED_ACTION_TO_ENTITY['<img src=x onerror=alert(1)>'] = 'sft';
  seedCoverageData = { total: 1, covered: 1, apps: [{ app: 'x', covered: 1, total: 1, methods: [{ name: 'M', kind: 'tx', covered: true,
    actions: ['sft.create', '<img src=x onerror=alert(1)>', 'unknown<b>'] }] }] };
  seedRenderCoverage();
  const html = box.innerHTML;
  delete SEED_ACTION_TO_ENTITY['<img src=x onerror=alert(1)>'];
  return html.indexOf('<img') < 0 && html.indexOf('<b>') < 0 &&
    html.indexOf('&lt;img') >= 0 && html.indexOf('&lt;b&gt;') >= 0 &&
    html.indexOf('data-entity="sft">&lt;img') >= 0;     // 走的是按钮分支(不是 <code>)
})());
check('渲染:方法名转义', (() => {
  seedCoverageData = { total: 1, covered: 0, apps: [{ app: 'x', covered: 0, total: 1, methods: [{ name: '<img src=x onerror=alert(1)>', kind: '<i>', covered: false, actions: [] }] }] };
  seedRenderCoverage();
  return box.innerHTML.indexOf('<img') < 0 && box.innerHTML.indexOf('&lt;img') >= 0 && box.innerHTML.indexOf('<i>') < 0;
})());
seedCoverageData = { total: 2, covered: 0, apps: [{ app: 'x', covered: 0, total: 2, methods: [{ name: 'Mint', kind: 'tx', covered: false, actions: [] }, { name: 'CreateSft', kind: 'tx', covered: true, actions: [] }] }] };
nodes.seedCoverageFilter.value = 'mint';
seedRenderCoverage();
check('过滤:只留匹配的方法', box.innerHTML.indexOf('Mint') >= 0 && box.innerHTML.indexOf('CreateSft') < 0);
check('过滤:左栏读数不受过滤影响(仍是全量)', rail.textContent === '0/2', rail.textContent);
nodes.seedCoverageFilter.value = 'zzz';
seedRenderCoverage();
check('过滤:无匹配给出空态', box.innerHTML.indexOf('无匹配方法') >= 0);
nodes.seedCoverageFilter.value = '';
seedRenderCoverage();

// 保留的接口
for (const fn of ['seedCoverageActionToEntity', 'seedLoadCoverage', 'seedCoverageFilterValue', 'seedRenderCoverage']) {
  check('保留 ' + fn, typeof eval(fn) === 'function');
}
check('动作→实体映射仍在', seedCoverageActionToEntity('sft.create') === 'sft' && seedCoverageActionToEntity('nope') === null);

(async () => {
  // 取数:失败提示;成功渲染(汇总条与左栏)。进入前先清缓存 —— 有缓存时 seedLoadCoverage 直接渲染不发请求
  let calls = 0;
  global.apiFetch = () => { calls++; return Promise.reject(new Error('down')); };
  seedCoverageData = null;
  await seedLoadCoverage();
  check('取数失败:提示错误', calls === 1 && toasts.some((t) => /覆盖矩阵加载失败/.test(t[0]) && t[1] === 'error'), JSON.stringify(toasts));
  toasts.length = 0;
  seedCoverageData = null;
  global.apiFetch = () => { calls++; return Promise.resolve({ json: async () => ({ success: true, data: { total: 4, covered: 1, apps: [] } }) }); };
  await seedLoadCoverage();
  check('取数成功:渲染并缓存', calls === 2 && summary.innerHTML.indexOf('width:25%') >= 0 && rail.textContent === '1/4' && seedCoverageData.total === 4, summary.innerHTML);
  await seedLoadCoverage();
  check('有缓存不再请求', calls === 2, String(calls));

  finished = true;
  console.log(failed === 0 ? 'test_seed_coverage_v4: 全部通过' : '\n' + failed + ' 项断言失败');
  process.exit(failed === 0 ? 0 : 1);
})();
