// tools/static_tests/test_seed_shell.js
// 用法: node tools/static_tests/test_seed_shell.js
// 仪表台外壳:hash 路由 / 状态徽标 / 时长与进度小组件 / 三区骨架锚点。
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

const html = read('static/index.html');
const css = read('static/css/style.css');
const seedSrc = read('static/js/seed.js');

// ---------- 纯函数(直抽 seed_shell.js) ----------
eval(read('static/js/seed_shell.js'));

check("hash '#seed/generate'", seedViewFromHash('#seed/generate') === 'generate');
check("hash '#seed/actions'", seedViewFromHash('#seed/actions') === 'actions');
check('hash 不带前缀不认', seedViewFromHash('#generate') === '' && seedViewFromHash('#idl') === '');
check('hash 未知视图不认', seedViewFromHash('#seed/nope') === '');
check('hash 空', seedViewFromHash('') === '' && seedViewFromHash(null) === '' && seedViewFromHash(undefined) === '');

check('徽标 运行中', seedBadgeClass('running', null) === 'b-run');
check('徽标 完成', seedBadgeClass('completed', { deferred: 0 }) === 'b-ok');
check('徽标 有延后(新语义为蓝「待补」)', seedBadgeClass('completed', { deferred: 5 }) === 'b-info');
check('徽标 旧枚举有失败(新语义归一为黄「未达成」)', seedBadgeClass('completed_with_errors', { failed: 2 }) === 'b-warn');
check('徽标 失败', seedBadgeClass('failed', null) === 'b-err');
check('徽标 未知', seedBadgeClass('idle', null) === 'b-mute' && seedBadgeClass('', undefined) === 'b-mute');

check('短状态 运行中', seedStatusShort('running', null) === '运行中');
check('短状态 完成', seedStatusShort('completed', {}) === '完成');
check('短状态 有延后(新语义为「待补」)', seedStatusShort('completed', { deferred: 1 }).indexOf('待补') >= 0);
check('短状态 旧枚举有失败(归一黄「未达成」)', seedStatusShort('completed_with_errors', { failed: 1 }).indexOf('未达成') >= 0);
check('短状态 失败', seedStatusShort('failed', {}) === '失败');

check('时长 53 秒', seedFmtDuration(53 * 1000) === '53 秒');
check('时长 6 分 46 秒', seedFmtDuration(406 * 1000) === '6 分 46 秒');
check('时长 1 小时 5 分', seedFmtDuration(3900 * 1000) === '1 小时 5 分');
check('时长 整分钟', seedFmtDuration(60 * 1000) === '1 分钟');
check('时长 空', seedFmtDuration(0) === '—' && seedFmtDuration(null) === '—' && seedFmtDuration(-5) === '—');

check('预设名', seedPresetName('full') === '全量' && seedPresetName('minimal') === '极简');
check('预设名 空=自定义', seedPresetName('') === '自定义' && seedPresetName('nope') === '自定义');

const ph = seedProgressHtml({ total: 200, done: 50, percent: 25, label: '领水', elapsedMs: 1000, etaMs: 3000 });
check('进度条含百分比宽度', ph.indexOf('width:25%') >= 0, ph);
check('进度条含动作名与读数', ph.indexOf('领水') >= 0 && ph.indexOf('50 / 200') >= 0, ph);
check('进度条 percentage 夹取上限', seedProgressHtml({ total: 10, done: 10, percent: 140 }).indexOf('width:100%') >= 0);
check('进度条 percentage 夹取下限', seedProgressHtml({ total: 10, done: 0, percent: -3 }).indexOf('width:0%') >= 0);
check('无 total 不出进度条', seedProgressHtml(null) === '' && seedProgressHtml({ total: 0 }) === '');
check('进度条转义', seedProgressHtml({ total: 1, done: 1, percent: 100, label: '<b>x</b>' }).indexOf('<b>') < 0);
check('ETA 文案', seedEtaText({ elapsedMs: 60000, etaMs: 120000 }) === '已用 1 分钟 · 预计还需 2 分钟');
check('ETA 无剩余', seedEtaText({ elapsedMs: 60000, etaMs: 0 }) === '已用 1 分钟' && seedEtaText(null) === '');

// ---------- 右栏:当前任务卡 / 最近任务(纯函数) ----------
check('短时间', seedFmtTimeShort(new Date(2026, 11, 7, 18, 10).getTime()) === '12-07 18:10');
check('短时间 空', seedFmtTimeShort(0) === '—' && seedFmtTimeShort(null) === '—' && seedFmtTimeShort(undefined) === '—');
const T0 = new Date(2026, 11, 7, 18, 10).getTime();
const running = { id: 'j1', status: 'running', preset: 'full', startedAt: T0 - 180000,
  progress: { total: 212, done: 50, percent: 23, label: '领水', elapsedMs: 180000, etaMs: 600000 } };
const runHtml = seedJobCardHtml(running);
check('任务卡 运行中有进度条', runHtml.indexOf('seed-bar') >= 0 && runHtml.indexOf('width:23%') >= 0, runHtml);
check('任务卡 预设名', runHtml.indexOf('全量') >= 0 && runHtml.indexOf('预计还需') >= 0);
check('任务卡 首行是状态徽标 + 开始时间', runHtml.indexOf('seed-pill b-run') >= 0 && runHtml.indexOf('12-07 18:07') >= 0, runHtml);
check('任务卡 空快照', seedJobCardHtml(null) === '' && seedJobCardHtml({}) === '');
check('任务卡 刚启动(无进度)不出进度条', seedJobCardHtml({ id: 'j0', status: 'running', preset: 'full', startedAt: T0 }).indexOf('seed-bar') < 0);
const done = { id: 'j2', status: 'completed', preset: 'standard', startedAt: 1, finishedAt: 406000,
  report: { counts: { total: 110, ok: 90, skipped: 19, deferred: 1, failed: 0 } } };
const doneHtml = seedJobCardHtml(done);
check('任务卡 完成态耗时', doneHtml.indexOf('6 分 46 秒') >= 0 && doneHtml.indexOf('110 步') >= 0, doneHtml);
check('任务卡 完成态只列非零项', doneHtml.indexOf('延后 1') >= 0 && doneHtml.indexOf('失败') < 0, doneHtml);
check('任务卡 全部成功', seedJobCardHtml({ id: 'j5', status: 'completed', preset: 'minimal', startedAt: 1, finishedAt: 2000,
  report: { counts: { total: 5, ok: 5, deferred: 0, failed: 0 } } }).indexOf('全部成功') >= 0);
const failHtml = seedJobCardHtml({ id: 'j3', status: 'completed_with_errors', preset: '', startedAt: 1, finishedAt: 2000,
  report: { counts: { total: 10, failed: 2, deferred: 0 } } });
check('任务卡 无预设=自定义(旧枚举归一黄)', failHtml.indexOf('自定义') >= 0 && failHtml.indexOf('b-warn') >= 0 && failHtml.indexOf('2项未达成') >= 0, failHtml);
check('任务卡 有失败列出条数', failHtml.indexOf('失败 2') >= 0, failHtml);
const deadHtml = seedJobCardHtml({ id: 'j6', status: 'failed', preset: 'standard', startedAt: 1, error: '节点不可达' });
check('任务卡 失败且无报告:只显示预设与错误', deadHtml.indexOf('标准') >= 0 && deadHtml.indexOf('节点不可达') >= 0 && deadHtml.indexOf('步') < 0, deadHtml);
check('任务卡 转义', seedJobCardHtml({ id: 'j4', status: 'failed', preset: '<x>', error: '<script>' }).indexOf('<script') < 0);
check('任务卡 进度文案转义', seedJobCardHtml({ id: 'j7', status: 'running', preset: 'full', startedAt: T0,
  progress: { total: 1, done: 1, percent: 50, label: '<img src=x onerror=alert(1)>' } }).indexOf('<img') < 0);

const row = seedAsideRunRowHtml({ jobId: 'j2', status: 'completed', preset: 'standard', startedAt: T0, counts: { deferred: 1 } }, 0);
check('最近任务行(新语义蓝「待补」)', row.indexOf('data-job="j2"') >= 0 && row.indexOf('待补') >= 0 && row.indexOf('b-info') >= 0, row);
check('最近任务行 预设名与短时间', row.indexOf('标准') >= 0 && row.indexOf('12-07 18:10') >= 0, row);
check('最近任务行 转义', seedAsideRunRowHtml({ jobId: 'a"b', status: 'failed', preset: '<x>', startedAt: 0 }, 0).indexOf('<x>') < 0);
check('最近任务行 jobId 进属性前转义', seedAsideRunRowHtml({ jobId: 'a"b', status: 'failed', preset: 'full', startedAt: 0 }, 0).indexOf('data-job="a&quot;b"') >= 0);
check('最近任务行 整行可点', /^<li><button[^>]*data-job="j2"/.test(row), row.slice(0, 60));

// ---------- 左栏联动:短语输入 → 「当前数据集」读数;动作清单已勾数 → 左栏计数 ----------
const nodes = {
  seedPhrase: { value: '  my-phrase  ' }, seedRailPhrase: { textContent: '' },
  seedRailCntAccounts: { textContent: '9' },
};
global.document = { getElementById: (id) => nodes[id] || null, addEventListener() {}, querySelectorAll() { return []; } };
check('有 seedSyncRailPhrase', typeof seedSyncRailPhrase === 'function');
seedSyncRailPhrase();
check('左栏数据集跟随短语', nodes.seedRailPhrase.textContent === 'my-phrase', nodes.seedRailPhrase.textContent);
nodes.seedPhrase.value = '   ';
seedSyncRailPhrase();
check('短语为空回落默认', nodes.seedRailPhrase.textContent === 'milon-devnet-seed-v1', nodes.seedRailPhrase.textContent);
seedRailCount('seedRailCntAccounts', null);
check('左栏读数可清空', nodes.seedRailCntAccounts.textContent === '');
{
  const at = seedSrc.indexOf('function seedUpdateActStat()');
  const body = at >= 0 ? seedSrc.slice(at, at + 700) : '';
  check('动作清单已勾数同步到左栏', body.indexOf("seedRailCount('seedRailCntActions'") >= 0);
}

// ---------- 右栏链状态卡:就绪时「建议」行与徽标重复,不占行;未就绪/已重置才显示 ----------
nodes.seedChainBar = { classList: { toggle() {} } };
nodes.seedChainDot = {};
nodes.seedChainText = {};
nodes.seedChainSub = {};
eval(read('static/js/seed_chain.js'));
seedRenderChainStatus({ hasSeedData: true, chainId: 10010, blockHeight: 932, genesisTimeMs: 0,
  genesisHash: 'b31bf1730ae6e492dad', suggestion: '本链数据已就绪,无需重建' });
check('链状态 就绪徽标', nodes.seedChainDot.textContent === '数据已就绪' && nodes.seedChainDot.className === 'seed-pill b-ok');
check('链状态 就绪时不显示建议行', nodes.seedChainSub.innerHTML.indexOf('建议') < 0 &&
  nodes.seedChainSub.innerHTML.indexOf('无需重建') < 0, nodes.seedChainSub.innerHTML);
check('链状态 四行键值', (nodes.seedChainSub.innerHTML.match(/<dt>/g) || []).length === 4, nodes.seedChainSub.innerHTML);
check('链状态 哈希缩略', nodes.seedChainSub.innerHTML.indexOf('b31bf1730ae6e492…') >= 0);
seedRenderChainStatus({ hasSeedData: false, chainId: 10010, blockHeight: 1, genesisTimeMs: 0,
  genesisHash: 'x', suggestion: '建议先播种' });
check('链状态 未就绪徽标', nodes.seedChainDot.textContent === '本链尚无数据' && nodes.seedChainDot.className === 'seed-pill b-warn');
check('链状态 未就绪时显示建议行', nodes.seedChainSub.innerHTML.indexOf('建议') >= 0 &&
  nodes.seedChainSub.innerHTML.indexOf('建议先播种') >= 0, nodes.seedChainSub.innerHTML);
seedRenderChainStatus({ hasSeedData: true, resetDetected: true, clearedStages: 7, chainId: 10010, blockHeight: 1,
  genesisTimeMs: 0, genesisHash: 'new', lastSeenGenesisHash: 'old', suggestion: '已清空' });
check('链状态 重置徽标', nodes.seedChainDot.textContent === '链已重置' && nodes.seedChainDot.className === 'seed-pill b-warn');
check('链状态 重置时显示上次创世', nodes.seedChainSub.innerHTML.indexOf('上次创世') >= 0);
check('链状态 重置文案含清理条数', nodes.seedChainText.textContent.indexOf('7 条') >= 0, nodes.seedChainText.textContent);
// 最近任务卡:Task 7 起由 seedRenderAsideRuns 填充(空列表显示占位),不再默认隐藏;
// 当前任务卡仍在有任务时才出现
check('最近任务卡默认可见(空列表有占位)', !/class="seed-card seed-hide" id="seedAsideRunsBox"/.test(html));
check('当前任务卡在出现前隐藏', /class="seed-card seed-hide" id="seedJobCard"/.test(html));

// ---------- 三区骨架 ----------
check('有 .seed-shell 容器', html.indexOf('class="seed-shell"') >= 0);
check('左栏是 #seedTabs', /<nav class="seed-rail" id="seedTabs"/.test(html));
check('中栏是 .seed-main', html.indexOf('class="seed-main"') >= 0);
check('右栏是 .seed-aside', html.indexOf('class="seed-aside"') >= 0);

for (const v of ['overview', 'generate', 'coverage', 'runs', 'actions']) {
  check('左栏视图 ' + v, html.indexOf('data-seedtab="' + v + '"') >= 0);
}
for (const id of ['seedTabOverview', 'seedTabGenerate', 'seedTabCoverage', 'seedTabRuns', 'seedTabActions']) {
  check('面板 #' + id, html.indexOf('id="' + id + '"') >= 0);
}
check('动作编排不再折叠', !/<details[^>]*id="seedAdvanced"/.test(html));
check('动作编排没有 data-collapsed', html.indexOf('data-collapsed="true"') < 0);

// 右栏必须承载:链状态 / 自动生成 / 当前任务 / 最近任务 / 危险操作
const asideAt = html.indexOf('class="seed-aside"');
const aside = html.slice(asideAt, html.indexOf('</aside>', asideAt));
for (const id of ['seedChainBar', 'seedAutoEnabled', 'seedAutoPreset', 'seedJobCard', 'seedAsideRuns',
  'seedRiskNote', 'seedChainReset', 'seedDatasetDelete']) {
  check('右栏 #' + id, aside.indexOf('id="' + id + '"') >= 0);
}
// seed 短语挪到左栏
const railAt = html.indexOf('id="seedTabs"');
check('seed 短语在左栏', html.slice(railAt, html.indexOf('</nav>', railAt)).indexOf('id="seedPhrase"') >= 0);
// 旧的横向 tab 必须消失
check('旧 .seed-tab 按钮已移除', !/class="seed-tab(\s|")/.test(html));
check('测试数据页不再用居中旧页头', html.indexOf('<h2>测试数据</h2>') < 0);

// seed.js:切换面板表含 actions,选择器用 data-seedtab
check('seed.js 面板表含 actions', /actions:\s*'seedTabActions'/.test(seedSrc));
check('seed.js 用 [data-seedtab] 找 tab', seedSrc.indexOf("querySelectorAll('[data-seedtab]')") >= 0);
check('seed.js 不再依赖 .seed-tab', seedSrc.indexOf("querySelectorAll('.seed-tab')") < 0 &&
  seedSrc.indexOf("querySelector('.seed-tab.active')") < 0);

// CSS
check('CSS 有 .seed-shell 三列', /\.seed-shell\s*\{[^}]*grid-template-columns/.test(css));
check('#view-seed 自身不滚动', /#view-seed\s*\{[^}]*overflow:\s*hidden/.test(css));
const v4 = css.slice(css.indexOf('测试数据 v4'));
check('CSS 有窄屏两行布局', /@media \(max-width:\s*1180px\)/.test(v4));
check('CSS 有单列布局', /@media \(max-width:\s*860px\)/.test(v4));
// 手机宽度(≤860):固定高度的三行堆叠会把主区压成一行(2026-12-09 在 760×900 实测主区只剩 219px),
// 改为整页滚动 —— 三块按内容高度自然堆叠
const m860 = v4.match(/@media \(max-width:\s*860px\)\s*\{([\s\S]*?)\r?\n\}/);
check('手机宽度整页滚动', !!m860 && /#view-seed\s*\{[^}]*overflow:\s*auto/.test(m860[1]) &&
  /\.seed-shell\s*\{[^}]*height:\s*auto/.test(m860[1]), m860 ? m860[1].slice(0, 200) : '未找到 860 断点');
check('手机宽度主区不内滚', !!m860 && /\.seed-main\s*\{[^}]*overflow:\s*visible/.test(m860[1]));
check('手机宽度右栏不限高', !!m860 && /\.seed-aside\s*\{[^}]*max-height:\s*none/.test(m860[1]));
// 平板宽度(≤1180):两行布局,右栏落在主区下方且自身可滚
const m1180 = v4.match(/@media \(max-width:\s*1180px\)\s*\{([\s\S]*?)\r?\n\}/);
check('平板宽度右栏跨整行', !!m1180 && /\.seed-aside\s*\{[^}]*grid-column:\s*1\s*\/\s*-1/.test(m1180[1]));

// 脚本引入与版本
check('seed_shell.js 在 seed.js 之后',
  html.indexOf('/static/js/seed.js?v=') < html.indexOf('/static/js/seed_shell.js?v='));
for (const f of ['style.css', 'seed.js', 'seed_shell.js', 'seed_gen.js', 'seed_chain.js', 'seed_coverage.js',
  'seed_runs.js', 'seed_overview.js', 'account_book.js']) {
  const m = html.match(new RegExp(f.replace('.', '\\.') + '\\?v=(\\d+)'));
  check(f + ' 版本 >= SEED_ASSET_VERSION(集中一处,bump 只改这里)', !!m && Number(m[1]) >= 20261210, m ? m[0] : '未找到');
}

// ---------- Task 7:实时面板归位到执行记录页 + 轮询接线 ----------
const runsAt = html.indexOf('id="seedTabRuns"'), runsEnd = html.indexOf('</section>', runsAt);
const runsPanel = html.slice(runsAt, runsEnd);
const actionsAt = html.indexOf('id="seedTabActions"'), actionsEnd = html.indexOf('</section>', actionsAt);
const actionsPanel = html.slice(actionsAt, actionsEnd);
check('执行记录页有实时面板', runsPanel.indexOf('id="seedLivePanel"') >= 0 && runsPanel.indexOf('id="seedLiveProgress"') >= 0);
check('实时 job / 状态 / 阶段 / 日志 / 报告都在执行记录页',
  ['seedJobId', 'seedStatus', 'seedStages', 'seedLog', 'seedReport'].every((id) => runsPanel.indexOf('id="' + id + '"') >= 0));
check('动作编排页不再有执行进度面板', actionsPanel.indexOf('执行进度') < 0 && actionsPanel.indexOf('id="seedStages"') < 0);
check('动作编排页仍有开始播种与计划预览', actionsPanel.indexOf('id="seedStartBtn"') >= 0 && actionsPanel.indexOf('id="seedSummary"') >= 0);
check('seed.js 轮询把快照交给任务卡', (seedSrc.match(/seedOnJobSnapshot\(/g) || []).length >= 3,
  String((seedSrc.match(/seedOnJobSnapshot\(/g) || []).length));
check('seedBeginJob 接收预设', /function seedBeginJob\(jobId, preset\)/.test(seedSrc));
check('seedBeginJob 的首个快照带预设', /seedOnJobSnapshot\(\{ id: jobId, status: 'running', preset: preset \|\| ''/.test(seedSrc));
check('预设生成把预设传给 seedBeginJob', /seedBeginJob\(jobId, payload\.preset\)/.test(seedSrc));
{
  const at = seedSrc.indexOf('function startSeedJob()');
  const body = at >= 0 ? seedSrc.slice(at, seedSrc.indexOf('// ==================== 动作编排', at)) : '';
  check('动作编排启动后跳到执行记录页(进度面板已搬过去)', body.indexOf("seedSwitchTab('runs')") >= 0);
}
check('右栏最近任务行样式存在', /\.seedAsideRun\s*\{/.test(css));
check('初始化时加载最近任务', /function seedInitShell\(\)[\s\S]*seedLoadAsideRuns\(\);/.test(read('static/js/seed_shell.js')));

(async () => {
  const tick = () => new Promise((r) => setTimeout(r, 0));
  // ---------- 右栏:当前任务卡 / 最近任务(渲染与接线) ----------
  const mk = () => ({ innerHTML: '', textContent: '', style: {}, listeners: {}, addEventListener(t, fn) { this.listeners[t] = fn; } });
  const cls = (init) => {
    const s = new Set(init);
    return {
      toggle(c, f) { if (f) s.add(c); else s.delete(c); }, contains(c) { return s.has(c); },
      add(c) { s.add(c); }, remove(c) { s.delete(c); },
    };
  };
  nodes.seedJobBody = mk(); nodes.seedLivePanel = Object.assign(mk(), { style: { display: 'none' } }); nodes.seedLiveProgress = mk();
  nodes.seedAsideRuns = mk();
  nodes.seedAsideRunsBox = { classList: cls(['seed-hide']) };
  nodes.seedJobCard = { classList: cls(['seed-hide']) };
  nodes.seedRailCntRuns = { textContent: '' };
  let switched = null, opened = null, openedForce = null, loadedRuns = 0, asideFetch = 0;
  global.seedSwitchTab = (name) => { switched = name; };
  global.seedOpenRun = (id, force) => { opened = id; openedForce = force; };
  global.seedLoadRuns = () => { loadedRuns++; };
  const list = [{ jobId: 'j2', status: 'completed', preset: 'standard', startedAt: T0, counts: { deferred: 1 } },
    { jobId: 'j1', status: 'completed_with_errors', preset: 'full', startedAt: T0, counts: { failed: 2 } }];
  global.apiFetch = (url) => { asideFetch++; return Promise.resolve({ json: async () => ({ success: true, data: list }) }); };
  await seedLoadAsideRuns();
  check('最近任务:两条', (nodes.seedAsideRuns.innerHTML.match(/<li>/g) || []).length === 2, nodes.seedAsideRuns.innerHTML);
  check('最近任务:左栏计数 + 卡片显示', nodes.seedRailCntRuns.textContent === '2' && !nodes.seedAsideRunsBox.classList.contains('seed-hide'));
  check('最近任务:整行可点(事件委托)', typeof nodes.seedAsideRuns.listeners.click === 'function');
  nodes.seedAsideRuns.listeners.click({ target: { closest: () => ({ getAttribute: (k) => (k === 'data-job' ? 'j2' : null) }) } });
  check('点最近任务:切到执行记录页并打开该条', switched === 'runs' && opened === 'j2', switched + '/' + opened);
  // 右栏是「要看这条」:已展开的也保持展开,不能被当成切换而收起(2026-12-09 回归)
  check('点最近任务:强制展开', openedForce === true);
  seedRenderAsideRuns([]);
  check('最近任务:空列表占位 + 左栏清空', nodes.seedAsideRuns.innerHTML.indexOf('暂无执行记录') >= 0 && nodes.seedRailCntRuns.textContent === '');
  global.apiFetch = () => Promise.reject(new Error('down'));
  let toasts = 0; global.showToast = () => { toasts++; };
  await seedLoadAsideRuns();
  check('最近任务接口失败:静默,不弹错误', toasts === 0);
  global.showToast = () => {};

  seedOnJobSnapshot(running);
  check('任务卡:运行中显示进度', !nodes.seedJobCard.classList.contains('seed-hide') && nodes.seedJobBody.innerHTML.indexOf('width:23%') >= 0);
  check('实时面板:显示进度条与 ETA', nodes.seedLivePanel.style.display === '' &&
    nodes.seedLiveProgress.innerHTML.indexOf('seed-bar') >= 0 && nodes.seedLiveProgress.innerHTML.indexOf('预计还需') >= 0);
  check('运行中:不反复刷新列表', loadedRuns === 0);
  global.apiFetch = () => { asideFetch++; return Promise.resolve({ json: async () => ({ success: true, data: [] }) }); };
  const fetchBefore = asideFetch;
  seedOnJobSnapshot(done);
  await tick();
  check('任务卡:完成态', !nodes.seedJobCard.classList.contains('seed-hide') && nodes.seedJobBody.innerHTML.indexOf('6 分 46 秒') >= 0);
  check('实时面板:结束后收起进度条', nodes.seedLiveProgress.innerHTML === '');
  check('任务结束:刷新执行记录与最近任务', loadedRuns === 1 && asideFetch === fetchBefore + 1, loadedRuns + '/' + (asideFetch - fetchBefore));
  seedOnJobSnapshot(done);
  await tick();
  check('同一个结束态重复送达(恢复流程会重复):不再刷新列表', loadedRuns === 1 && asideFetch === fetchBefore + 1,
    loadedRuns + '/' + (asideFetch - fetchBefore));
  seedRenderJobCard(null);
  check('任务卡:清空后隐藏', nodes.seedJobCard.classList.contains('seed-hide') && nodes.seedJobBody.innerHTML === '');
  seedOnJobSnapshot(null); seedOnJobSnapshot({});
  check('空快照不改动任务卡', nodes.seedJobCard.classList.contains('seed-hide'));

  // 程序化切换(启动后跳执行记录 / 右栏点最近任务)也要同步 hash:否则刷新后回到旧视图
  {
    let hashNow = null;
    global.history = { replaceState(s, t, url) { hashNow = url; } };
    global.location = { hash: '' };
    const a = seedSrc.indexOf('var SEED_TAB_PANELS = {'), fnAt = seedSrc.indexOf('function seedSwitchTab(name) {');
    const b = seedSrc.indexOf('\n}', fnAt) + 2;
    global.seedEl = (id) => nodes[id] || null;
    for (const v of ['overview', 'generate', 'coverage', 'runs', 'actions']) nodes['seedTab' + v.charAt(0).toUpperCase() + v.slice(1)] = { classList: cls([]) };
    nodes.seedMain = {};
    check('seed.js 的视图切换段可定位', a >= 0 && fnAt > a && b > fnAt);
    if (a >= 0 && fnAt > a && b > fnAt) eval(seedSrc.slice(a, b));
    seedSwitchTab('runs');
    check('切到执行记录页时 hash 同步', hashNow === '#seed/runs', hashNow);
    check('执行记录面板激活、其余不激活', nodes.seedTabRuns.classList.contains('active') && !nodes.seedTabOverview.classList.contains('active'));
    seedSwitchTab('generate');
    check('再切到生成页时 hash 同步', hashNow === '#seed/generate', hashNow);
  }

  finished = true;
  if (failed) { console.error('\n' + failed + ' 项断言失败'); process.exit(1); }
  console.log('test_seed_shell: 全部通过');
})();
