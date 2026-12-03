// tools/static_tests/test_seed_dataset_pick.js
// 锁定 P0-2:前端不得硬取 datasets[0],须按选中 datasetId 挑。
const fs = require('fs');
const path = require('path');
const overview = fs.readFileSync(path.join(__dirname, '../../static/js/seed_overview.js'), 'utf8');
const gen = fs.readFileSync(path.join(__dirname, '../../static/js/seed_gen.js'), 'utf8');

let failed = 0;

if (!overview.includes('function seedPickDataset')) {
  console.error('seed_overview 缺 seedPickDataset'); failed++;
}
if (!overview.includes('seedCurrentDatasetId')) {
  console.error('seed_overview 缺当前数据集读取'); failed++;
}
// 渲染处不得再直接取 [0]
const lines = overview.split('\n');
lines.forEach(function (l, i) {
  if (/var ds = datasets\[0\]/.test(l)) {
    console.error('seed_overview:' + (i + 1) + ' 仍硬取 datasets[0]'); failed++;
  }
});
// seed_gen 不再读 dataset(targets 选择器已移除),但若读则必须用 seedPickDataset
if (/api\/tool\/seed\/dataset/.test(gen) && !/seedPickDataset/.test(gen)) {
  console.error('seed_gen 读 dataset 却未用 seedPickDataset'); failed++;
}

if (failed) { console.error('\n' + failed + ' 项失败'); process.exit(1); }
console.log('test_seed_dataset_pick: 全部通过');
