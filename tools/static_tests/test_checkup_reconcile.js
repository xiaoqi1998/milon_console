// test_checkup_reconcile.js — 「体检中心 · 三方对账」子视图与链上浏览详情页嵌入徽标的纯函数 / 锚点测试
// 运行: node tools/static_tests/test_checkup_reconcile.js
const fs = require('fs');
const path = require('path');
const ROOT = path.join(__dirname, '..', '..');
const js = (name) => fs.readFileSync(path.join(ROOT, 'static', 'js', name), 'utf8');
const shellSrc = js('checkup_shell.js');
const recSrc = js('checkup_reconcile.js');
const explorerShellSrc = js('explorer_shell.js');
const htmlSrc = fs.readFileSync(path.join(ROOT, 'static', 'index.html'), 'utf8');
const acctSrc = js('explorer_account.js');
const tokSrc = js('explorer_token.js');
const sftSrc = js('explorer_sft.js');
const blkSrc = js('explorer_block.js');

let failed = 0;
function check(name, cond, detail) {
  if (cond) console.log('  ok  ' + name);
  else { failed++; console.log('FAIL  ' + name + (detail ? '\n      ' + detail : '')); }
}

global.window = global;
eval(shellSrc);
eval(recSrc);
eval(explorerShellSrc);

const run = {
  id: 'ck_test', status: 'done', mode: 'readonly', startedAt: 1000, finishedAt: 2000,
  layersData: [{
    layer: 'L2', title: '三方对账', items: [
      { id: 'L2.account.A1.balance', layer: 'L2', group: 'account', title: 'account.balance', status: 'pass', category: 'match', conclusion: '一致',
        target: { kind: 'account', address: 'A1', label: 'Alice' }, evidence: { onchain: '100', index: '100' } },
      { id: 'L2.token.T1.total_supply', layer: 'L2', group: 'token', title: 'token.total_supply', status: 'fail', category: 'dirty', conclusion: '链上 100 != 索引 99',
        target: { kind: 'token', address: 'T1', label: 'MIL' }, evidence: { onchain: '100', index: '99' } },
      { id: 'L2.block.10.hash', layer: 'L2', group: 'block', title: 'block.hash', status: 'warn', category: 'lag', conclusion: '重读后一致',
        target: { kind: 'block', address: '10' }, evidence: { onchain: 'abc', index: 'def' } },
      { id: 'L2.blind.account.tx_count', layer: 'L2', group: 'account', title: 'account.tx_count', status: 'skip', category: 'blind', conclusion: '盲区: 索引未暴露', evidence: {} }
    ]
  }]
};

const empty = checkupReconcileBodyHtml(null);
check('无 run 给出空态', empty.indexOf('尚无体检记录') >= 0);
const running = checkupReconcileBodyHtml({ id: 'x', status: 'running' });
check('运行中给出空态', running.indexOf('运行中') >= 0);
const noL2 = checkupReconcileBodyHtml({ id: 'x', status: 'done', layersData: [{ layer: 'L1', items: [] }] });
check('无 L2 给出引导', noL2.indexOf('未包含 L2') >= 0);

const body = checkupReconcileBodyHtml(run);
check('计数汇总 pass/fail/warn/blind', body.indexOf('通过 1') >= 0 && body.indexOf('失败 1') >= 0 && body.indexOf('警告 1') >= 0 && body.indexOf('盲区 1') >= 0, body.slice(0, 600));
check('分组渲染 账户/代币/区块', body.indexOf('data-group="account"') >= 0 && body.indexOf('data-group="token"') >= 0 && body.indexOf('data-group="block"') >= 0);
check('分组不渲染空组 SFT/交易', body.indexOf('data-group="sft"') < 0 && body.indexOf('data-group="tx"') < 0);
check('盲区折叠条独立', body.indexOf('ck-blind-fold') >= 0 && body.indexOf('盲区: 索引未暴露') >= 0);
check('对账表含链上值/索引值与证据行', body.indexOf('链上 100 != 索引 99') >= 0 && body.indexOf('ck-ev-row') >= 0 && body.indexOf('title="100"') >= 0);
check('账户行带浏览器链接', body.indexOf('#explorer/account/A1') >= 0);
check('代币行带浏览器链接', body.indexOf('#explorer/token/T1') >= 0);
check('区块行带浏览器链接', body.indexOf('#explorer/block/10') >= 0);
check('目标标签展示', body.indexOf('Alice') >= 0 && body.indexOf('MIL') >= 0);
check('XSS 转义', checkupReconcileBodyHtml({ id: 'x', status: 'done', layersData: [{ layer: 'L2', items: [
  { id: 'i1', group: 'account', title: 'account.x', status: 'fail', category: 'dirty', conclusion: '<script>', target: { kind: 'account', address: 'a', label: '<img>' }, evidence: { onchain: '<b>', index: 'x' } }
] }] }).indexOf('<script>') < 0);

// 仅盲区项时给出「未产出对账项」提示
const blindOnly = checkupReconcileBodyHtml({ id: 'x', status: 'done', layersData: [{ layer: 'L2', items: [run.layersData[0].items[3]] }] });
check('仅盲区时提示未产出对账项', blindOnly.indexOf('未产出对账项') >= 0 && blindOnly.indexOf('ck-blind-fold') >= 0);

// ---------- 链上浏览详情页徽标 ----------
const counts = explorerCheckupCounts(run, 'account', 'a1');
check('badge 计数聚合(大小写不敏感)', counts.total === 1 && counts.pass === 1, JSON.stringify(counts));
const tcounts = explorerCheckupCounts(run, 'token', 'T1');
check('badge 计失败', tcounts.total === 1 && tcounts.fail === 1);
check('badge 无匹配返回空串', explorerCheckupBadgeHtml(explorerCheckupCounts(run, 'sft', 'x'), run) === '');
const bhtml = explorerCheckupBadgeHtml(tcounts, run);
check('badge HTML 含链接与失败徽标', bhtml.indexOf('#checkup/reconcile') >= 0 && bhtml.indexOf('对账失败 1') >= 0 && bhtml.indexOf('链上 vs 索引') >= 0);

// ---------- 锚点 ----------
check('index.html 引入 checkup_reconcile.js', htmlSrc.indexOf('/static/js/checkup_reconcile.js') >= 0);
check('account 页面挂载徽标', acctSrc.indexOf('exAcctCheckupBadge') >= 0 && acctSrc.indexOf("explorerMountCheckupBadge") >= 0);
check('token 页面挂载徽标', tokSrc.indexOf('exTokCheckupBadge') >= 0 && tokSrc.indexOf('explorerMountCheckupBadge') >= 0);
check('sft 页面挂载徽标', sftSrc.indexOf('exSftCheckupBadge') >= 0 && sftSrc.indexOf('explorerMountCheckupBadge') >= 0);
check('block 页面挂载徽标', blkSrc.indexOf('exBlockCheckupBadge') >= 0 && blkSrc.indexOf('explorerMountCheckupBadge') >= 0);
check('tx 详情挂载徽标', explorerShellSrc.indexOf("explorerMountCheckupBadge(document.getElementById('exTxCheckupBadge'), 'tx', hash)") >= 0);
check('explorer_shell 导出徽标函数', explorerShellSrc.indexOf('window.explorerMountCheckupBadge') >= 0 && explorerShellSrc.indexOf('window.explorerCheckupBadgeHtml') >= 0);

if (failed) {
  console.error('\n' + failed + ' check(s) failed');
  process.exit(1);
}
console.log('\nall checkup reconcile checks passed');