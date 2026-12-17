// test_checkup_shell.js — 「体检中心」壳层（checkup_shell.js）纯函数 + 页面锚点测试
// 运行: node tools/static_tests/test_checkup_shell.js
const fs = require('fs');
const path = require('path');
const ROOT = path.join(__dirname, '..', '..');
const jsSrc = fs.readFileSync(path.join(ROOT, 'static', 'js', 'checkup_shell.js'), 'utf8');
const overviewSrc = fs.readFileSync(path.join(ROOT, 'static', 'js', 'checkup_overview.js'), 'utf8');
const probeSrc = fs.readFileSync(path.join(ROOT, 'static', 'js', 'checkup_probe.js'), 'utf8');
const htmlSrc = fs.readFileSync(path.join(ROOT, 'static', 'index.html'), 'utf8');
const appSrc = fs.readFileSync(path.join(ROOT, 'static', 'js', 'app.js'), 'utf8');
const cssSrc = fs.readFileSync(path.join(ROOT, 'static', 'css', 'checkup.css'), 'utf8');

let failed = 0;
function check(name, cond, detail) {
  if (cond) console.log('  ok  ' + name);
  else { failed++; console.log('FAIL  ' + name + (detail ? '\n      ' + detail : '')); }
}

// ---------- 1. 纯逻辑：node 里直接 eval（无 document，不触发 init） ----------
global.window = global;
eval(jsSrc);

check('healthScore 8/2/0 = 90', checkupHealthScore({ pass: 8, warn: 2, fail: 0 }) === 90, String(checkupHealthScore({ pass: 8, warn: 2, fail: 0 })));
check('healthScore 3/1/1 = 70', checkupHealthScore({ pass: 3, warn: 1, fail: 1 }) === 70, String(checkupHealthScore({ pass: 3, warn: 1, fail: 1 })));
check('healthScore 空 = 0', checkupHealthScore({ pass: 0, warn: 0, fail: 0 }) === 0);
check('healthScore 忽略 skip/blind 分母', checkupHealthScore({ pass: 1, warn: 0, fail: 0, skip: 9, blind: 5 }) === 100);
check('healthScore 0/0/1 = 0', checkupHealthScore({ pass: 0, warn: 0, fail: 1 }) === 0);
check('healthScore null = 0', checkupHealthScore(null) === 0);

check('parseRoute overview', checkupParseRoute('#checkup/overview') === 'overview');
check('parseRoute probe 带 query', checkupParseRoute('#checkup/probe?x=1') === 'probe');
check('parseRoute 空子路由回 overview', checkupParseRoute('#checkup/') === 'overview');
check('parseRoute 未知子路由空串', checkupParseRoute('#checkup/nope') === '');
check('parseRoute 非 checkup 前缀 null', checkupParseRoute('#explorer/overview') === null);

check('fmtMs 毫秒', checkupFmtMs(850) === '850ms', checkupFmtMs(850));
check('fmtMs 秒', checkupFmtMs(1234) === '1.2s', checkupFmtMs(1234));
check('fmtMs 分秒', checkupFmtMs(125000) === '2m 5s', checkupFmtMs(125000));
check('fmtMs 空', checkupFmtMs(undefined) === '—');

check('esc 转义尖括号引号', checkupEsc('<a href="x">&\'') === '&lt;a href=&quot;x&quot;&gt;&amp;&#39;');
check('itemBadge blind 优先', checkupItemBadgeHtml({ status: 'warn', category: 'blind' }).indexOf('盲区') >= 0);
check('itemBadge fail', checkupItemBadgeHtml({ status: 'fail', category: 'dirty' }).indexOf('失败') >= 0);
check('itemBadge pass', checkupItemBadgeHtml({ status: 'pass' }).indexOf('通过') >= 0);
check('catLabel 未知回原文', checkupCatLabel('weird') === 'weird' && checkupCatLabel('flaky') === '抖动');

const flat = checkupCollectItems({ layersData: [{ layer: 'L0', title: '环境', items: [{ id: 'a' }, { id: 'b' }] }, { layer: 'L1', title: '接口', items: [{ id: 'c' }] }] });
check('collectItems 扁平化', flat.length === 3 && flat[2].layer === 'L1' && flat[2].item.id === 'c');
check('collectItems 容错', checkupCollectItems(null).length === 0 && checkupCollectItems({}).length === 0);

// ---------- 2. 页面锚点 ----------
check('index.html 有体检中心页签', htmlSrc.indexOf('data-view="checkup"') >= 0 && htmlSrc.indexOf('体检中心') >= 0);
check('index.html 有 view-checkup 容器', htmlSrc.indexOf('id="view-checkup"') >= 0 && htmlSrc.indexOf('id="checkupView"') >= 0);
check('index.html 引入 checkup.css', htmlSrc.indexOf('/static/css/checkup.css') >= 0);
check('index.html 引入 checkup 脚本', htmlSrc.indexOf('/static/js/checkup_shell.js') >= 0 && htmlSrc.indexOf('/static/js/checkup_overview.js') >= 0 && htmlSrc.indexOf('/static/js/checkup_probe.js') >= 0);
check('index.html 有定时设置弹窗', htmlSrc.indexOf('id="checkupScheduleModal"') >= 0 && htmlSrc.indexOf('id="ckSchedSaveBtn"') >= 0);
check('app.js switchView 调 checkupEnter', appSrc.indexOf("viewName === 'checkup'") >= 0 && appSrc.indexOf('checkupEnter()') >= 0);
check('overview 有一键体检与定时按钮', overviewSrc.indexOf('ckRunBtn') >= 0 && overviewSrc.indexOf('ckScheduleBtn') >= 0);
check('probe 有 L1 按钮', probeSrc.indexOf('ckProbeRunBtn') >= 0);
check('checkup.css 定义关键类', cssSrc.indexOf('.ck-badge') >= 0 && cssSrc.indexOf('.ck-pre') >= 0 && cssSrc.indexOf('.checkup-shell') >= 0);

if (failed) {
  console.error('\n' + failed + ' check(s) failed');
  process.exit(1);
}
console.log('\nall checkup shell checks passed');