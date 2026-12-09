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
check('徽标 有延后', seedBadgeClass('completed', { deferred: 5 }) === 'b-warn');
check('徽标 有失败', seedBadgeClass('completed_with_errors', { failed: 2 }) === 'b-err');
check('徽标 失败', seedBadgeClass('failed', null) === 'b-err');
check('徽标 未知', seedBadgeClass('idle', null) === 'b-mute' && seedBadgeClass('', undefined) === 'b-mute');

check('短状态 运行中', seedStatusShort('running', null) === '运行中');
check('短状态 完成', seedStatusShort('completed', {}) === '完成');
check('短状态 有延后', seedStatusShort('completed', { deferred: 1 }) === '有延后');
check('短状态 有失败', seedStatusShort('completed_with_errors', {}) === '有失败');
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
check('最近任务卡在填充前隐藏(避免空壳)', /class="seed-card[^"]*seed-hide[^"]*" id="seedAsideRuns"|id="seedAsideRuns"[^>]*seed-hide/.test(html) ||
  /<div class="seed-card seed-hide"[^>]*>\s*<div class="seed-card-h"><h4>最近任务<\/h4><\/div>\s*<ul[^>]*id="seedAsideRuns"/.test(html));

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
  check(f + ' 版本 = 20261209', !!m && m[1] === '20261209', m ? m[0] : '未找到');
}

if (failed) { console.error('\n' + failed + ' 项断言失败'); process.exit(1); }
console.log('test_seed_shell: 全部通过');
