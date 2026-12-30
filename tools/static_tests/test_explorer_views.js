// test_explorer_views.js — 「链上浏览」各子页脚本 + 测试数据「链上索引核对」静态测试
// 运行: node tools/static_tests/test_explorer_views.js
const fs = require('fs');
const path = require('path');
const ROOT = path.join(__dirname, '..', '..');
const read = (p) => fs.readFileSync(path.join(ROOT, p), 'utf8');

let failed = 0;
function check(name, cond, detail) {
  if (cond) console.log('  ok  ' + name);
  else { failed++; console.log('FAIL  ' + name + (detail ? '\n      ' + detail : '')); }
}

const htmlSrc = read('static/index.html');
const cssSrc = read('static/css/style.css');
const seedV4 = read('static/js/seed_overview_v4.js');

const viewFiles = [
  'explorer_overview.js', 'explorer_block.js', 'explorer_account.js', 'explorer_token.js',
  'explorer_sft.js', 'explorer_search.js', 'explorer_validator.js', 'explorer_check.js'
];
const sources = {};
for (const f of ['explorer_shell.js'].concat(viewFiles)) {
  sources[f] = read('static/js/' + f);
  let ok = true, err = '';
  try { new Function(sources[f]); } catch (e) { ok = false; err = e.message; }
  check('语法 ' + f, ok, err);
}

// 路由 dispatch 对应的全局渲染函数
const routes = {
  overview: 'explorerRenderOverview',
  block: 'explorerRenderBlock',
  account: 'explorerRenderAccount',
  token: 'explorerRenderTokenView',
  sft: 'explorerRenderSftView',
  search: 'explorerRenderSearch',
  validators: 'explorerRenderValidators',
  did: 'explorerRenderDid'
};
const allExplorerSrc = Object.values(sources).join('\n');
for (const [route, fn] of Object.entries(routes)) {
  check('route ' + route + ' → window.' + fn, allExplorerSrc.indexOf('window.' + fn + ' =') >= 0);
}

// scan 接口路径必须落在已确认的 43 个接口清单里（前缀白名单）
const allowedPrefixes = [
  '/index/home_overview', '/index/home_tps', '/index/block/', '/index/tx_list',
  '/index/account/overview', '/index/token/overview', '/index/sft/overview',
  '/index/validator/overview', '/index/did/overview', '/index/account/',
  '/index/token_list', '/index/token/', '/index/sft_list', '/index/sft/',
  '/index/search/', '/index/validator/active_list', '/index/validator/pending_list',
  '/index/did/vc_org_list'
];
const foundPaths = new Set();
const pathRe = /['"](\/index\/[^'"]*)['"]/g;
let m;
while ((m = pathRe.exec(allExplorerSrc))) {
  if (m[1].indexOf('?') >= 0) { failed++; console.log('FAIL  接口路径不应手写 query: ' + m[1]); continue; }
  foundPaths.add(m[1]);
}
for (const p of foundPaths) {
  // 动态拼接的路径（以 / 结尾）按前缀匹配，其余按完整前缀匹配
  const ok = allowedPrefixes.some((pre) => (pre.endsWith('/') ? p.startsWith(pre) : (p === pre || p.startsWith(pre + '/')) || p.startsWith(pre + '?')));
  check('接口路径白名单 ' + p, ok);
}

// 关键页面锚点
for (const id of ['explorerCheckBox', 'explorerCheckRunBtn', 'explorerCheckClearBtn', 'explorerCheckBody']) {
  check('index.html 含 #' + id, htmlSrc.indexOf('id="' + id + '"') >= 0);
}
const iCards = htmlSrc.indexOf('id="seedOverviewCards"');
const iCheck = htmlSrc.indexOf('id="explorerCheckBox"');
const iBook = htmlSrc.indexOf('id="accountBookBox"');
check('核对区块位于总览卡片与自定义账号之间', iCards >= 0 && iCheck > iCards && iBook > iCheck, `${iCards} / ${iCheck} / ${iBook}`);
check('seed_overview_v4 挂接核对刷新（无数据集分支）', seedV4.indexOf('seedOverviewModel(null, [], [], null)') >= 0 && seedV4.indexOf('explorerCheckOnSeedDataset') >= 0);
check('seed_overview_v4 挂接核对刷新（paint 分支）', (seedV4.match(/explorerCheckOnSeedDataset\(\)/g) || []).length >= 2);
check('index.html 先加载 shell 再加载子页', htmlSrc.indexOf('explorer_shell.js') < htmlSrc.indexOf('explorer_overview.js') && htmlSrc.indexOf('explorer_shell.js') < htmlSrc.indexOf('explorer_check.js'));
for (const cls of ['.explorer-toolbar-row', '.explorer-bar', '.explorer-quick-actions', '.explorer-subtabs', '.explorer-check-tbl']) {
  check('style.css 含 ' + cls, cssSrc.indexOf(cls) >= 0);
}

// 控制台响应面板「在链上浏览打开」联动
const appSrc = read('static/js/app.js');
check('index.html 含响应面板跳转按钮', htmlSrc.indexOf('id="openInExplorerBtn"') >= 0);
check('app.js 展示响应/切换端点时同步跳转按钮', (appSrc.match(/explorerSyncResponseJump/g) || []).length >= 2);
check('shell 导出 explorerSyncResponseJump', sources['explorer_shell.js'].indexOf('window.explorerSyncResponseJump = explorerSyncResponseJump') >= 0);
check('shell 跳转目标覆盖 block/account/tx', sources['explorer_shell.js'].indexOf("ep.id === 'block'") >= 0 && sources['explorer_shell.js'].indexOf("ep.id === 'acc-info'") >= 0 && sources['explorer_shell.js'].indexOf("ep.id === 'tx-track'") >= 0);

// 核对纯比对函数（node 里 eval explorer_check.js）
global.window = global;
eval(sources['explorer_check.js']);
check('核对-账户 一致', explorerCheckCompareAccount({ alias: 'a1' }, { rpc_account: { alias: 'a1' }, tx_count: 3 }).status === 'ok');
check('核对-账户 别名差异', explorerCheckCompareAccount({ alias: 'a1' }, { rpc_account: { alias: 'a2' }, tx_count: 3 }).status === 'warn');
check('核对-账户 未收录', explorerCheckCompareAccount({ alias: 'a1' }, null).status === 'miss');
check('核对-代币 一致', explorerCheckCompareToken({ symbol: 'ST01', name: 'T', decimals: 6 }, { rpc_token_metadata: { symbol: 'ST01', name: 'T', decimals: 6 }, holder_count: 2 }).status === 'ok');
check('核对-代币 精度差异', explorerCheckCompareToken({ symbol: 'ST01', decimals: 6 }, { rpc_token_metadata: { symbol: 'ST01', decimals: 2 } }).status === 'warn');
check('核对-代币 元数据缺符号', explorerCheckCompareToken({ symbol: 'ST01', decimals: 6 }, { rpc_token_metadata: {} }).status === 'warn');
check('核对-代币 合规代币 decimals 为空不误报', explorerCheckCompareToken({ symbol: 'C1', name: '', decimals: null }, { rpc_token_metadata: { symbol: 'C1', decimals: 6 } }).status === 'ok');
check('核对-代币 未收录', explorerCheckCompareToken({ symbol: 'ST01' }, null).status === 'miss');
check('核对-SFT 一致', explorerCheckCompareSft({ symbol: 'SS10', slotCount: 10, tokenCount: 203 }, { sft_metadata: { symbol: 'SS10' }, class_count: 10, token_count: 203 }).status === 'ok');
check('核对-SFT class_count 差异', explorerCheckCompareSft({ symbol: 'SS10', slotCount: 9, tokenCount: 203 }, { sft_metadata: { symbol: 'SS10' }, class_count: 10, token_count: 203 }).status === 'warn');
check('核对-SFT token 数差异', explorerCheckCompareSft({ symbol: 'SS10', slotCount: 10, tokenCount: 200 }, { sft_metadata: { symbol: 'SS10' }, class_count: 10, token_count: 203 }).status === 'warn');
check('核对-SFT 未收录', explorerCheckCompareSft({ symbol: 'SS10' }, null).status === 'miss');

// 并发池：全部任务都执行且结果按序
explorerCheckRunPool([
  () => Promise.resolve(1),
  () => Promise.reject(new Error('boom')),
  () => Promise.resolve(3)
], 2, () => {}).then((res) => {
  check('并发池 结果顺序保留', res[0] === 1 && res[2] === 3, JSON.stringify(res));
  check('并发池 异常捕获为 err', res[1] && res[1].status === 'err', JSON.stringify(res[1]));
  if (failed) { console.log('\n' + failed + ' 项失败'); process.exit(1); }
  console.log('\n全部通过');
});