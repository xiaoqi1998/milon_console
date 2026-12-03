// tools/static_tests/test_seed_gen_targets.js
// 锁定:前端不得发具体实体 key 作为 targets。
// 后端 seedTargetAllowed 只接受 targetKind 域名(sfts/vestings...),
// 传 set01 会 400「该动作不作用于此目标域」。
const fs = require('fs');
const path = require('path');
const src = fs.readFileSync(path.join(__dirname, '../../static/js/seed_gen.js'), 'utf8');

let failed = 0;

if (/item\.targets\s*=/.test(src)) {
  console.error('仍在构造 item.targets(会 400)');
  failed++;
}
if (!src.includes('seedTargetAllowed') && !src.includes('targetKind')) {
  console.error('缺少为何不发 targets 的说明注释');
  failed++;
}
// payload 里不得出现 targets 字段赋值
if (/\btargets\s*:\s*\[/.test(src)) {
  console.error('payload 仍含 targets 数组');
  failed++;
}

if (failed) { console.error('\n' + failed + ' 项失败'); process.exit(1); }
console.log('test_seed_gen_targets: 全部通过');
