// tools/static_tests/test_seed_gen_targets.js
// targets 收窄:只加给 perTarget 动作,且仅在选中具体实体时加。
// 回归:曾无条件加到所有动作 → sft.create(targetKind=sfts) 被塞 set01 → 400。
const fs = require('fs');
const path = require('path');
const src = fs.readFileSync(path.join(__dirname, '../../static/js/seed_gen.js'), 'utf8');

let failed = 0;

if (!src.includes('spec.perTarget')) {
  console.error('缺少 spec.perTarget 判定');
  failed++;
}

const lines = src.split('\n');
const idx = lines.findIndex(function (l) { return /item\.targets\s*=\s*\[target\]/.test(l); });
if (idx < 0) {
  console.error('未找到 item.targets 赋值');
  failed++;
} else if (!/perTarget/.test(lines[idx])) {
  console.error('item.targets 未被 perTarget 条件包裹: ' + lines[idx].trim());
  failed++;
}

if (!src.includes('seedTargetSel')) {
  console.error('缺少作用范围选择器');
  failed++;
}

if (failed) { console.error('\n' + failed + ' 项失败'); process.exit(1); }
console.log('test_seed_gen_targets: 全部通过');
