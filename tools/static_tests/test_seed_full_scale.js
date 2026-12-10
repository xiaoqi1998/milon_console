// tools/static_tests/test_seed_full_scale.js
// 用法: node tools/static_tests/test_seed_full_scale.js
// 断言 full 扩量相关的前端最小改动(源码直抽,无浏览器依赖)。
const fs = require('fs');
const path = require('path');
const ROOT = path.join(__dirname, '..', '..');
const read = (p) => fs.readFileSync(path.join(ROOT, p), 'utf8');

const seedJs = read('static/js/seed.js');
const runsJs = read('static/js/seed_runs.js');
const ovJs = read('static/js/seed_overview.js');
const genJs = read('static/js/seed_gen.js');
const html = read('static/index.html');

let failed = 0;
function check(name, cond, detail) {
  if (cond) console.log('  ok  ' + name);
  else { failed++; console.error('FAIL  ' + name + (detail ? '\n      ' + detail : '')); }
}

// 1. 一键生成的摘要行追加预估
check('seedRenderSummary 接收 estimate', /function seedRenderSummary\(s,\s*est\)/.test(seedJs));
check('摘要行渲染 txCount', seedJs.includes('est.txCount'));
check('摘要行渲染 durationSec', seedJs.includes('est.durationSec'));
check('摘要行渲染 adminGasSafe', seedJs.includes('est.adminGasSafe'));
check('摘要行渲染 consolidateAccounts', seedJs.includes('est.consolidateAccounts'));
check('预览调用传入 estimate', /seedRenderSummary\(body\.data\.summary,\s*body\.data\.estimate\)/.test(seedJs));

// 2. 计划树:带序号的槽位显示为 transferable ×2
check('计划树按场景聚合计数', seedJs.includes('counts[sc.key]'));

// 3. 执行记录:状态按 counts 显示中文,不再直接显示原始枚举
check('seed_runs 有 seedStatusLabel', runsJs.includes('function seedStatusLabel'));
check('状态文案 新语义四档(未达成/待补/完成)', runsJs.includes('项未达成') && runsJs.includes('项待补') && runsJs.includes("'完成'"));
check('状态文案 有失败', runsJs.includes('有失败'));
check('状态列调用 seedStatusLabel', runsJs.includes('seedStatusLabel(r.status, r.counts)'));

// 4. 总览实体视图:槽位行显示 scenario + index
// 2026-12-09 实体渲染迁到 seed_overview_v4.js(仪表台改造),断言跟着指向新文件
const ovV4 = read('static/js/seed_overview_v4.js');
check('总览槽位行用 s.scenario', ovV4.includes('s.scenario'));
check('总览槽位行用 s.index', ovV4.includes('s.index'));
check('总览已引入 v4 脚本', /seed_overview_v4\.js\?v=\d+/.test(html));
check('v4 脚本在 seed_overview.js 之后', html.indexOf('seed_overview.js?v=') < html.indexOf('seed_overview_v4.js?v='));

// 5. 实体生成器:槽位级候选带 #n
check('生成器产出槽位级候选', genJs.includes("'|' + s.scenario"));
check('生成器按 index 拼 #n', genJs.includes("'#' + s.index"));

// 6. 脚本版本号已上调(避免浏览器吃旧缓存)
for (const f of ['seed.js', 'seed_gen.js', 'seed_runs.js', 'seed_overview.js']) {
  const m = html.match(new RegExp(f.replace('.', '\\.') + '\\?v=(\\d+)'));
  check(f + ' 版本 ≥ 20261208', !!m && Number(m[1]) >= 20261208, m ? m[0] : '未找到');
}

if (failed > 0) {
  console.error('\n' + failed + ' 项断言失败');
  process.exit(1);
}
console.log('test_seed_full_scale: 全部通过');
