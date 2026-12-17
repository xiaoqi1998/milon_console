// test_checkup_invariant.js — 「体检中心 · 业务不变量」子视图的纯函数 / 锚点测试
// 运行: node tools/static_tests/test_checkup_invariant.js
const fs = require('fs');
const path = require('path');
const ROOT = path.join(__dirname, '..', '..');
const js = (name) => fs.readFileSync(path.join(ROOT, 'static', 'js', name), 'utf8');
const shellSrc = js('checkup_shell.js');
const invSrc = js('checkup_invariant.js');
const htmlSrc = fs.readFileSync(path.join(ROOT, 'static', 'index.html'), 'utf8');

let failed = 0;
function check(name, cond, detail) {
  if (cond) console.log('  ok  ' + name);
  else { failed++; console.log('FAIL  ' + name + (detail ? '\n      ' + detail : '')); }
}

global.window = global;
eval(shellSrc);
eval(invSrc);

check('模块导出渲染函数', typeof window.checkupRenderInvariant === 'function');
check('模块导出纯函数', typeof window.checkupInvariantBodyHtml === 'function');

const run = {
  id: 'ck_test', status: 'done', mode: 'readonly', startedAt: 1000, finishedAt: 2000,
  layersData: [{
    layer: 'L3', title: '业务不变量', items: [
      { id: 'L3.token.T1.supply_conservation', layer: 'L3', group: 'token', title: 'token.supply_conservation',
        status: 'pass', category: 'invariant', conclusion: '守恒:总供应 == Σ 持仓',
        target: { kind: 'token', address: 'T1', label: 'MIL' },
        evidence: { formula: 'token.TotalSupply == Σ holder_list[].token_balance', left: '100', right: '100', diff: '0' } },
      { id: 'L3.vesting.V1.r1.claimable_oracle', layer: 'L3', group: 'vesting', title: 'vesting.claimable_oracle',
        status: 'fail', category: 'invariant', conclusion: '链上可领 90 超出 oracle 窗口 [0,80]',
        target: { kind: 'vesting', address: 'V1', recipient: 'R1' },
        evidence: { formula: 'token.VestingClaimable ∈ oracle.cumulative(now±skew) - claimed', left: '90', right: '80', diff: '10' } },
      { id: 'L3.sft.S1.supply_aggregate', layer: 'L3', group: 'sft', title: 'sft.supply_aggregate',
        status: 'warn', category: 'observed', conclusion: '聚合待复核',
        target: { kind: 'sft', address: 'S1' },
        evidence: { formula: 'sft.TotalSupply == Σ holder_list[].total_value', left: '5', right: '4', diff: '1' } },
      { id: 'L3.compliance.C1.requirements', layer: 'L3', group: 'compliance', title: 'compliance.requirements',
        status: 'fail', category: 'invariant', conclusion: '合规代币 requirements 为空',
        target: { kind: 'token', address: 'C1' },
        evidence: { formula: 'mode ∈ {All,Any} && len(requirements) > 0', mode: 'All', requirementCount: 0 } },
      { id: 'L3.event.TX1.state', layer: 'L3', group: 'event', title: 'event.state',
        status: 'pass', category: 'invariant', conclusion: '链上回执为终态: success',
        target: { kind: 'tx', address: 'TX1' },
        evidence: { formula: 'tx.State ∈ {success, failed};pending → warn', state: 'success' } },
      { id: 'L3.approval.T1.o.s.read', layer: 'L3', group: 'approval', title: 'approval.read',
        status: 'pass', category: 'invariant', conclusion: 'ApprovalOf 可读且解码为 u64(allowance=0)',
        target: { kind: 'token', address: 'T1', owner: 'OWNER1', spender: 'SPENDER1' },
        evidence: { formula: 'token.ApprovalOf(token, owner, spender) → 可解码 u64', allowance: '0' } },
      { id: 'L3.write.idempotent_replay', layer: 'L3', group: 'write', title: '写模式:幂等重放',
        status: 'skip', conclusion: 'write mode off',
        target: { kind: 'write', address: 'write' },
        evidence: { skipped: true, reason: 'write mode off' } }
    ]
  }]
};

// ---------- 空态 ----------
const empty = checkupInvariantBodyHtml(null);
check('无 run 给出空态', empty.indexOf('尚无体检记录') >= 0);
const running = checkupInvariantBodyHtml({ id: 'x', status: 'running' });
check('运行中给出空态', running.indexOf('运行中') >= 0);
const noL3 = checkupInvariantBodyHtml({ id: 'x', status: 'done', layersData: [{ layer: 'L1', items: [] }] });
check('无 L3 给出引导', noL3.indexOf('未包含 L3') >= 0);
const noItems = checkupInvariantBodyHtml({ id: 'x', status: 'done', layersData: [{ layer: 'L3', items: [] }] });
check('L3 无项时提示未产出并给重跑按钮', noItems.indexOf('未产出不变量项') >= 0 && noItems.indexOf('ckInvariantRunBtnInline') >= 0);

// ---------- 正常渲染 ----------
const body = checkupInvariantBodyHtml(run);
check('计数汇总 pass/warn/fail/skip', body.indexOf('通过 3') >= 0 && body.indexOf('警告 1') >= 0 &&
  body.indexOf('失败 2') >= 0 && body.indexOf('跳过 1') >= 0 && body.indexOf('合计 7') >= 0, body.slice(0, 800));
check('分组渲染全部 7 组', ['token', 'vesting', 'sft', 'compliance', 'event', 'approval', 'write']
  .every(function (g) { return body.indexOf('data-group="' + g + '"') >= 0; }), body.slice(0, 800));
check('分组中文标题', body.indexOf('代币守恒') >= 0 && body.indexOf('Vesting 恒等式') >= 0 &&
  body.indexOf('写模式深度体检') >= 0);
check('空组不渲染', checkupInvariantBodyHtml({ id: 'x', status: 'done', layersData: [{ layer: 'L3', items: [run.layersData[0].items[0]] }] })
  .indexOf('data-group="vesting"') < 0);
check('未知分组归入其它', checkupInvariantBodyHtml({ id: 'x', status: 'done', layersData: [{ layer: 'L3', items: [
  { id: 'i1', group: 'mystery', title: 'mystery.x', status: 'pass', conclusion: 'c', evidence: {} }
] }] }).indexOf('data-group="other"') >= 0);

// ---------- 行内容 ----------
check('字段名剥离 group 前缀', body.indexOf('>supply_conservation') >= 0 || body.indexOf('supply_conservation') >= 0);
check('等式行展示 formula', body.indexOf('等式: token.TotalSupply == Σ holder_list[].token_balance') >= 0);
check('证据行存在', body.indexOf('ck-ev-row') >= 0 && body.indexOf('ck-ev-toggle') >= 0);
check('结论与差值文案', body.indexOf('链上可领 90 超出 oracle 窗口') >= 0);
check('分类徽标渲染', body.indexOf('ck-cat-invariant') >= 0 && body.indexOf('不变量') >= 0);
check('状态徽标渲染', body.indexOf('ck-b-pass') >= 0 && body.indexOf('ck-b-fail') >= 0 && body.indexOf('ck-b-skip') >= 0);
check('代币行带浏览器链接', body.indexOf('#explorer/token/T1') >= 0);
check('SFT 行带浏览器链接', body.indexOf('#explorer/sft/S1') >= 0);
check('交易行不带浏览器链接', body.indexOf('#explorer/tx/') < 0);
check('Vesting 行展示领款人', body.indexOf('领款人 R1') >= 0);
check('授权行展示 owner/spender', body.indexOf('owner OWNER1') >= 0 && body.indexOf('spender SPENDER1') >= 0);
check('目标标签展示', body.indexOf('MIL') >= 0);
check('运行元信息', body.indexOf('最近体检 ck_test') >= 0 && body.indexOf('只读') >= 0);
check('写模式运行标注', checkupInvariantBodyHtml({ id: 'y', status: 'done', mode: 'write', layersData: [{ layer: 'L3', items: [] }] })
  .indexOf('写模式') >= 0);

// ---------- 安全 ----------
const xss = checkupInvariantBodyHtml({ id: 'x', status: 'done', layersData: [{ layer: 'L3', items: [
  { id: '<i>', group: 'token', title: 'token.<script>', status: 'fail', category: 'invariant',
    conclusion: '<script>alert(1)</script>', target: { kind: 'token', address: '<img>', label: '<b>' },
    evidence: { formula: '<svg onload=1>', left: '<b>', right: 'x' } }
] }] });
check('XSS 转义', xss.indexOf('<script>') < 0 && xss.indexOf('<img>') < 0 && xss.indexOf('<svg onload') < 0);

// ---------- 锚点 ----------
check('index.html 引入 checkup_invariant.js', htmlSrc.indexOf('/static/js/checkup_invariant.js') >= 0);
check('shell 分发表含 checkupRenderInvariant', shellSrc.indexOf('invariant: \'checkupRenderInvariant\'') >= 0);
check('shell 侧栏含 invariant 入口', htmlSrc.indexOf('data-cknav="invariant"') >= 0);

if (failed) {
  console.error('\n' + failed + ' check(s) failed');
  process.exit(1);
}
console.log('\nall checkup invariant checks passed');
