// tools/static_tests/test_seed_v3.js
// 用法: node tools/static_tests/test_seed_v3.js
const fs = require('fs');
const path = require('path');

const html = fs.readFileSync(path.join(__dirname, '../../static/index.html'), 'utf8');

const required = [
  'seedTabs', 'seedTabOverview', 'seedTabGenerate', 'seedTabCoverage', 'seedTabRuns',
  'seedAdvanced', 'seedRiskNote',
  'seedEntityNav', 'seedEntityPanel', 'seedTargetPicker',
  'seedGenForm', 'seedGenPreview', 'seedGenRun', 'seedGenCurl',
  'seedCoverageAppList', 'seedRunsList',
  'seedBulkPreset', 'seedBulkRun', 'seedBulkPlan',
  'seedDatasetDelete', 'seedOverviewExport',
];
let failed = 0;
for (const id of required) {
  if (!html.includes(`id="${id}"`)) {
    console.error(`缺失 DOM id: ${id}`);
    failed++;
  }
}

// 旧 id 必须已移除
const removed = ['seedAcctCount', 'seedVestPlans', 'seedDecimalsChips'];
for (const id of removed) {
  if (html.includes(`id="${id}"`)) {
    console.error(`旧 DOM id 仍存在: ${id}`);
    failed++;
  }
}

// 动作编排是左栏第 5 个一级视图(2026-12-09 仪表台改造:不再是折叠区)
if (!html.includes('data-seedtab="actions"') || !html.includes('id="seedTabActions"')) {
  console.error('动作编排须是左栏一级视图(data-seedtab="actions" + #seedTabActions)');
  failed++;
}

// 五个子视图(总览 / 生成 / 方法覆盖 / 执行记录 / 动作编排)
for (const t of ['overview', 'generate', 'coverage', 'runs', 'actions']) {
  if (!html.includes(`data-seedtab="${t}"`)) {
    console.error(`缺失 tab: ${t}`);
    failed++;
  }
}

// 危险按钮须红色(两个删除本地记录的按钮都在右栏「危险操作」卡里)
for (const id of ['seedDatasetDelete', 'seedChainReset']) {
  if (!new RegExp('class="[^"]*btn-danger[^"]*"[^>]*id="' + id + '"|id="' + id + '"[^>]*class="[^"]*btn-danger').test(html)) {
    console.error(`${id} 须用 btn-danger`);
    failed++;
  }
}

if (failed > 0) {
  console.error(`\n${failed} 项断言失败`);
  process.exit(1);
}
console.log('test_seed_v3: 全部通过');

// 链重置检测 UI(2026-12-03 追加)
const chainIds = ['seedChainBar', 'seedChainDot', 'seedChainText', 'seedChainRefresh',
  'seedChainReset', 'seedAutoEnabled', 'seedAutoPreset'];
let chainFailed = 0;
for (const id of chainIds) {
  if (!html.includes(`id="${id}"`)) {
    console.error(`缺失链状态 DOM id: ${id}`);
    chainFailed++;
  }
}
if (chainFailed) { console.error(`\n${chainFailed} 项链状态断言失败`); process.exit(1); }
console.log('链状态条断言: 通过');
