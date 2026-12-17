// test_checkup_cases.js — 「体检中心 · 场景用例」子视图（checkup_cases.js）纯函数 + 页面锚点测试
// 运行: node tools/static_tests/test_checkup_cases.js
const fs = require('fs');
const path = require('path');
const ROOT = path.join(__dirname, '..', '..');
const shellSrc = fs.readFileSync(path.join(ROOT, 'static', 'js', 'checkup_shell.js'), 'utf8');
const casesSrc = fs.readFileSync(path.join(ROOT, 'static', 'js', 'checkup_cases.js'), 'utf8');
const recSrc = fs.readFileSync(path.join(ROOT, 'static', 'js', 'checkup_reconcile.js'), 'utf8');
const htmlSrc = fs.readFileSync(path.join(ROOT, 'static', 'index.html'), 'utf8');
const cssSrc = fs.readFileSync(path.join(ROOT, 'static', 'css', 'checkup.css'), 'utf8');

let failed = 0;
function check(name, cond, detail) {
  if (cond) console.log('  ok  ' + name);
  else { failed++; console.log('FAIL  ' + name + (detail ? '\n      ' + detail : '')); }
}

global.window = global;
eval(shellSrc);
eval(casesSrc);

// ---------- 校验函数 ----------
let r = checkupCasesValidateText('{bad json');
check('非法 JSON 校验失败', !r.ok && r.error.indexOf('JSON 解析失败') >= 0);
r = checkupCasesValidateText(JSON.stringify({ id: 'ok.id', title: 't', steps: [{ kind: 'assert', op: 'ne', target: 'x' }] }));
check('非法 op 校验失败', !r.ok && r.error.indexOf('未知断言 op') >= 0);
r = checkupCasesValidateText(JSON.stringify({ id: 'ok.id', title: 't', steps: [{ kind: 'call', action: 'shell.exec' }] }));
check('未知 action 校验失败', !r.ok && r.error.indexOf('未知 action') >= 0);
r = checkupCasesValidateText(JSON.stringify({ id: 'ok.id', title: 't', steps: [] }));
check('空 steps 校验失败', !r.ok && r.error.indexOf('steps') >= 0);
r = checkupCasesValidateText(JSON.stringify({ id: '../bad', title: 't', steps: [{ kind: 'assert', op: 'exists', target: 'x' }] }));
check('非法 id 校验失败', !r.ok && r.error.indexOf('id') >= 0);
r = checkupCasesValidateText(JSON.stringify({
  id: 'case.demo', title: '演示', mode: 'readonly',
  steps: [
    { kind: 'setup', action: 'const', as: 'n', value: '1' },
    { kind: 'call', action: 'view.call', app: 'token', method: 'TotalSupply', as: 'sup' },
    { kind: 'call', action: 'sdk.transfer', from: '{{sender}}', to: '{{receiver}}', amount: '1' },
    { kind: 'assert', op: 'eq', target: 'n', value: '1' }
  ]
}));
check('合法用例校验通过', r.ok && r.value && r.value.id === 'case.demo');

// ---------- 列表 HTML ----------
const listHtml = checkupCasesListHtml({
  cases: [
    { id: 'case.idl.metadata', title: 'IDL 元数据', mode: 'readonly', steps: [{ kind: 'call', action: 'idl.method' }, { kind: 'assert', op: 'eq' }] },
    { id: 'case.transfer.ok', title: '正常转账', mode: 'write', steps: [{ kind: 'setup', action: 'account.forRole' }, { kind: 'call', action: 'sdk.transfer' }] }
  ],
  errors: ['bad.json: 用例坏 缺少 title']
});
check('列表含两个用例 ID 与标题', listHtml.indexOf('case.idl.metadata') >= 0 && listHtml.indexOf('IDL 元数据') >= 0 && listHtml.indexOf('case.transfer.ok') >= 0);
check('列表含只读/写模式徽标', listHtml.indexOf('只读') >= 0 && listHtml.indexOf('写模式') >= 0);
check('列表含运行/编辑/删除按钮', listHtml.indexOf('data-ck-run="case.idl.metadata"') >= 0 && listHtml.indexOf('data-ck-edit="case.transfer.ok"') >= 0 && listHtml.indexOf('data-ck-del="case.idl.metadata"') >= 0);
check('列表展示非法用例文件错误', listHtml.indexOf('非法用例文件') >= 0 && listHtml.indexOf('bad.json') >= 0);
check('空列表给出空态', checkupCasesListHtml({ cases: [] }).indexOf('暂无场景用例') >= 0);

// ---------- 编辑器 HTML ----------
const edHtml = checkupCasesEditorHtml(null);
check('编辑器含文本域与保存/取消按钮', edHtml.indexOf('id="ckCaseEditorText"') >= 0 && edHtml.indexOf('id="ckCaseSaveBtn"') >= 0 && edHtml.indexOf('id="ckCaseCancelBtn"') >= 0);
check('新建模板含默认 readonly steps', edHtml.indexOf('&quot;readonly&quot;') >= 0 && edHtml.indexOf('&quot;steps&quot;') >= 0);
const edEdit = checkupCasesEditorHtml({ id: 'case.demo', title: '演示', mode: 'write', steps: [{ kind: 'assert', op: 'exists', target: 'x' }] });
check('编辑模式显示用例 id', edEdit.indexOf('case.demo') >= 0 && edEdit.indexOf('编辑用例') >= 0);

// ---------- 步骤时间线 ----------
check('无结果给空态', checkupCasesTimelineHtml(null).indexOf('尚未运行任何用例') >= 0);
const tl = checkupCasesTimelineHtml({
  id: 'L5.case.case.demo', title: '演示', status: 'fail', category: 'case', conclusion: '用例失败: 断言失败',
  evidence: {
    checkedAt: 1700000000000, durationMs: 1234,
    steps: [
      { Index: 1, Kind: 'setup', Action: 'const', OK: true, Detail: '变量 n 已赋值', DurationMs: 1 },
      { Index: 2, Kind: 'call', Action: 'view.call', OK: true, Actual: '100', DurationMs: 20 },
      { Index: 3, Kind: 'assert', Op: 'eq', Target: 'sup', OK: false, Actual: '100', Expected: '200', Error: '期望 200 实际 100', DurationMs: 2 },
      { Index: 4, Kind: 'call', Action: 'sdk.transfer', Skipped: true, Detail: '写动作执行器未就绪', DurationMs: 0 }
    ]
  }
});
check('时间线渲染三条状态与跳过标记', tl.indexOf('ck-step-ok') >= 0 && tl.indexOf('ck-step-bad') >= 0 && tl.indexOf('ck-step-skip') >= 0);
check('时间线显示断言实际/期望与错误', tl.indexOf('实际') >= 0 && tl.indexOf('期望') >= 0 && tl.indexOf('期望 200 实际 100') >= 0);
check('时间线显示步骤名与耗时', tl.indexOf('assert eq sup') >= 0 && tl.indexOf('1.2s') >= 0);
check('时间线含证据 JSON 折叠', tl.indexOf('证据 JSON') >= 0 && tl.indexOf('ck-ev-row') >= 0);
check('时间线 skip 结果展示原因', checkupCasesTimelineHtml({ id: 'L5.case.x', title: 'x', status: 'skip', conclusion: 'write case', evidence: { reason: 'write case', steps: [] } }).indexOf('write case') >= 0);

// ---------- 页面锚点 ----------
check('index.html 引入 checkup_cases.js', htmlSrc.indexOf('/static/js/checkup_cases.js') >= 0);
check('shell dispatch 指向 checkupRenderCases', shellSrc.indexOf('cases: \'checkupRenderCases\'') >= 0);
check('对账页含验收报告按钮与面板', recSrc.indexOf('id="ckAcceptanceBtn"') >= 0 && recSrc.indexOf('id="ckAcceptancePanel"') >= 0 && recSrc.indexOf("checkupApi('/acceptance'") >= 0);
check('对账页 head 不再只有 L2 按钮', recSrc.indexOf('验收报告') >= 0 && recSrc.indexOf('bindAcceptanceButton') >= 0);
check('用例子视图导出渲染函数', typeof checkupRenderCases === 'function');
check('css 含用例编辑器与时间线样式', cssSrc.indexOf('.ck-case-textarea') >= 0 && cssSrc.indexOf('.ck-steps') >= 0 && cssSrc.indexOf('.ck-accept-md') >= 0);
check('JS 端运行请求打到 /cases/:id/run 并带 mode', casesSrc.indexOf("'/cases/' + encodeURIComponent(id) + '/run'") >= 0 && casesSrc.indexOf('JSON.stringify({ mode: mode })') >= 0);

console.log(failed ? ('\nFAILED: ' + failed) : '\nALL PASS');
process.exit(failed ? 1 : 0);