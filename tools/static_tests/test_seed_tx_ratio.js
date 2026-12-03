// tools/static_tests/test_seed_tx_ratio.js
// 锁定:tx.mil_transfer / tx.batch_transfer 按余额比例(默认 98%),不再用固定 amountMIL。
// 原因:devNet 水龙头单次 1 MIL + 4h 冷却,固定金额恒失败。
// 注意:tx.expect_fail 的 amountMIL 是「故意超额触发 513」,属正常用途,不在检查范围。
const fs = require('fs');
const path = require('path');
const cat = fs.readFileSync(path.join(__dirname, '../../handler/seed_actions_catalog.go'), 'utf8');

// 截取到 tx.expect_fail 之前,只检查前两个转账动作
const cut = cat.indexOf('"tx.expect_fail"');
const head = cut > 0 ? cat.slice(0, cut) : cat;

let failed = 0;
if (!/tx\.mil_transfer[\s\S]{0,300}ratioPercent/.test(head)) {
  console.error('tx.mil_transfer 缺 ratioPercent'); failed++;
}
if (!/tx\.batch_transfer[\s\S]{0,400}ratioPercent/.test(head)) {
  console.error('tx.batch_transfer 缺 ratioPercent'); failed++;
}
if (/pUint\("amountMIL"/.test(head)) {
  console.error('前两个转账动作仍残留 amountMIL'); failed++;
}
if (failed) { console.error('\n' + failed + ' 项失败'); process.exit(1); }
console.log('test_seed_tx_ratio: 全部通过');
