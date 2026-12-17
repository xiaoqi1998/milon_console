// test_checkup_history.js — 「体检中心 · 时间维回归」子视图（checkup_history.js）纯函数 + 页面锚点测试
// 运行: node tools/static_tests/test_checkup_history.js
const fs = require('fs');
const path = require('path');
const ROOT = path.join(__dirname, '..', '..');
const shellSrc = fs.readFileSync(path.join(ROOT, 'static', 'js', 'checkup_shell.js'), 'utf8');
const histSrc = fs.readFileSync(path.join(ROOT, 'static', 'js', 'checkup_history.js'), 'utf8');
const htmlSrc = fs.readFileSync(path.join(ROOT, 'static', 'index.html'), 'utf8');
const cssSrc = fs.readFileSync(path.join(ROOT, 'static', 'css', 'checkup.css'), 'utf8');

let failed = 0;
function check(name, cond, detail) {
  if (cond) console.log('  ok  ' + name);
  else { failed++; console.log('FAIL  ' + name + (detail ? '\n      ' + detail : '')); }
}

global.window = global;
eval(shellSrc);
eval(histSrc);

// ---------- sparkline ----------
check('空趋势返回空串', checkupHistorySparklineSvg(null) === '' && checkupHistorySparklineSvg([]) === '');
const pts = [
  { runId: 'r1', startedAt: 1, pass: 8, warn: 1, fail: 1, health: 85 },
  { runId: 'r2', startedAt: 2, pass: 9, warn: 1, fail: 0, health: 95 }
];
const svg = checkupHistorySparklineSvg(pts);
check('sparkline 输出 svg', svg.indexOf('<svg') === 0 && svg.indexOf('</svg>') > 0);
check('sparkline 含三色柱与健康度折线/点', svg.indexOf('ck-sp-pass') >= 0 && svg.indexOf('ck-sp-warn') >= 0 && svg.indexOf('ck-sp-fail') >= 0 && svg.indexOf('<polyline') >= 0 && svg.indexOf('<circle') >= 0);
check('sparkline 单点不画折线', checkupHistorySparklineSvg([pts[0]]).indexOf('<polyline') < 0);
check('sparkline tooltip 含 runId 与健康度', svg.indexOf('<title>r1') >= 0 && svg.indexOf('健康度 85') >= 0);

// ---------- 主体 HTML ----------
const data = {
  snapshots: [
    { runId: 'r2', startedAt: 2000, mode: 'readonly', itemCount: 9, summary: { pass: 9, warn: 1, fail: 0, blind: 2 } },
    { runId: 'r1', startedAt: 1000, mode: 'readonly', itemCount: 12, summary: { pass: 8, warn: 1, fail: 1, blind: 2 } }
  ],
  baselineRunId: 'r1',
  trend: pts,
  diff: {
    from: { runId: 'r1' }, to: { runId: 'r2' },
    changes: [
      { id: 'L2.token.T1.total_supply', title: 'token.total_supply', change: 'value_changed', oldStatus: 'pass', newStatus: 'pass', oldValue: '100', newValue: '150', delta: '50', expected: true },
      { id: 'L2.token.T1.metadata', change: 'status_changed', oldStatus: 'fail', newStatus: 'pass' },
      { id: 'L2.account.A1.balance', change: 'removed', oldValue: '9' }
    ]
  },
  latestRun: {
    id: 'r2', layersData: [{ layer: 'L4', items: [{ id: 'L4.coverage.drift', status: 'warn', category: 'config', conclusion: '覆盖漂移: pending 抬头 0→2', evidence: { pendingBefore: 0, pendingAfter: 2, removedChecks: [], addedBlind: ['token.holder_count'] } }] }],
    baselineDiff: { baselineRunId: 'r1', passDelta: 1, warnDelta: 0, failDelta: -1, newFails: ['L2.vesting.V1.accounting'], fixed: ['L2.token.T1.metadata'], newWarns: [] }
  }
};
const html = checkupHistoryBodyHtml(data);
check('含趋势区', html.indexOf('ck-spark') >= 0 && html.indexOf('最近 2 次') >= 0);
check('含快照选择与对比按钮', html.indexOf('id="ckHistFrom"') >= 0 && html.indexOf('id="ckHistTo"') >= 0 && html.indexOf('id="ckHistDiffBtn"') >= 0);
check('快照表列出两份并标记基线', html.indexOf('>r1<') >= 0 && html.indexOf('>r2<') >= 0 && html.indexOf('当前基线') >= 0 && html.indexOf('data-ck-baseline="r2"') >= 0);
check('diff 表渲染值变化/幅度/预期内', html.indexOf('值变化') >= 0 && html.indexOf('>50<') >= 0 && html.indexOf('预期内') >= 0);
check('diff 表渲染状态变化与需关注', html.indexOf('状态变化') >= 0 && html.indexOf('需关注') >= 0 && html.indexOf('fail → pass') >= 0);
check('diff 表渲染移除', html.indexOf('移除') >= 0);
check('基线对比渲染新增失败与已修复', html.indexOf('L2.vesting.V1.accounting') >= 0 && html.indexOf('L2.token.T1.metadata') >= 0 && html.indexOf('+1') >= 0);
check('覆盖漂移渲染 pending 前后', html.indexOf('pending 抬头 0→2') >= 0 && html.indexOf('pending 0 → 2') >= 0);

// 空态
check('无数据主体不抛错且为空态', checkupHistoryBodyHtml({}).indexOf('尚无趋势数据') >= 0 && checkupHistoryBodyHtml({}).indexOf('尚无快照') >= 0);
check('diff from/to 缺省且 changes 空时提示一致', checkupHistoryBodyHtml({ snapshots: data.snapshots, diff: { from: { runId: 'a' }, to: { runId: 'b' }, changes: [] } }).indexOf('完全一致') >= 0);
check('diff 为 null 给引导文案', checkupHistoryBodyHtml({ snapshots: data.snapshots }).indexOf('选择两份快照') >= 0);

// XSS 转义
const xss = checkupHistoryBodyHtml({
  snapshots: [{ runId: '<img src=x>', startedAt: 1, mode: 'readonly', summary: {} }],
  trend: [], diff: { from: { runId: 'a' }, to: { runId: 'b' }, changes: [{ id: '<script>', change: 'added', newValue: '<b>' }] },
  latestRun: { layersData: [{ layer: 'L4', items: [{ id: 'L4.coverage.drift', status: 'warn', conclusion: '<script>alert(1)</script>', evidence: {} }] }] }
});
check('XSS 转义', xss.indexOf('<script>') < 0 && xss.indexOf('<img src=x>') < 0);

// ---------- 锚点 ----------
check('index.html 引入 checkup_history.js', htmlSrc.indexOf('/static/js/checkup_history.js') >= 0);
check('checkup.css 定义 sparkline 样式', cssSrc.indexOf('.ck-spark') >= 0 && cssSrc.indexOf('.ck-hist-pick') >= 0);
check('history 导出渲染函数', histSrc.indexOf('window.checkupRenderHistory') >= 0 && histSrc.indexOf('window.checkupHistoryBodyHtml') >= 0);

if (failed) {
  console.error('\n' + failed + ' check(s) failed');
  process.exit(1);
}
console.log('\nall checkup history checks passed');