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

// 高级模式默认折叠
if (!/id="seedAdvanced"[^>]*data-collapsed="true"/.test(html)) {
  console.error('seedAdvanced 须默认折叠');
  failed++;
}

// 四个 tab 按钮
for (const t of ['overview', 'generate', 'coverage', 'runs']) {
  if (!html.includes(`data-seedtab="${t}"`)) {
    console.error(`缺失 tab: ${t}`);
    failed++;
  }
}

// 危险按钮须红色
if (!/id="seedDatasetDelete"[^>]*|class="btn btn-danger btn-sm" id="seedDatasetDelete"/.test(html)) {
  console.error('删除按钮须用 btn-danger');
  failed++;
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
