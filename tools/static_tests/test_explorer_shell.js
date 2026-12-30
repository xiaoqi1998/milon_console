// test_explorer_shell.js — 「链上浏览」壳层（explorer_shell.js）纯函数 + 页面锚点测试
// 运行: node tools/static_tests/test_explorer_shell.js
const fs = require('fs');
const path = require('path');
const ROOT = path.join(__dirname, '..', '..');
const jsSrc = fs.readFileSync(path.join(ROOT, 'static', 'js', 'explorer_shell.js'), 'utf8');
const htmlSrc = fs.readFileSync(path.join(ROOT, 'static', 'index.html'), 'utf8');
const appSrc = fs.readFileSync(path.join(ROOT, 'static', 'js', 'app.js'), 'utf8');
const cssSrc = fs.readFileSync(path.join(ROOT, 'static', 'css', 'style.css'), 'utf8');

let failed = 0;
function check(name, cond, detail) {
  if (cond) console.log('  ok  ' + name);
  else { failed++; console.log('FAIL  ' + name + (detail ? '\n      ' + detail : '')); }
}

// ---------- 1. 纯逻辑：node 里直接 eval（无 document，不触发 init） ----------
global.window = global;
eval(jsSrc);

// 大整数保护：>15 位整数字面量转字符串；字符串内数字不动；小数/小整数保持 Number
const big = explorerParseJson('{"code":0,"data":{"supply":60001004136000000,"small":12345,"f":1.5,"neg":-9007199254740993,"s":"12345678901234567890","arr":[1,2,3]}}');
check('parseJson code', big.code === 0);
check('parseJson 大整数转字符串', big.data.supply === '60001004136000000', String(big.data.supply));
check('parseJson 负大整数转字符串', big.data.neg === '-9007199254740993', String(big.data.neg));
check('parseJson 小整数仍为 number', big.data.small === 12345 && typeof big.data.small === 'number');
check('parseJson 小数仍为 number', big.data.f === 1.5 && typeof big.data.f === 'number');
check('parseJson 字符串内数字不动', big.data.s === '12345678901234567890');
check('parseJson 数组正常', Array.isArray(big.data.arr) && big.data.arr.length === 3);
const escCase = explorerParseJson('{"s":"a\\"b 1234567890123456789","n":123456789012345}');
check('parseJson 转义引号不误伤', escCase.s === 'a"b 1234567890123456789' && escCase.n === 123456789012345);

// 金额格式化（BigInt 精确）
check('fmtAmount 9 位', explorerFmtAmount('60001004136000000', 9) === '60,001,004.136', explorerFmtAmount('60001004136000000', 9));
check('fmtAmount 去尾零', explorerFmtAmount('1000', 2) === '10', explorerFmtAmount('1000', 2));
check('fmtAmount 小数', explorerFmtAmount('12345', 2) === '123.45', explorerFmtAmount('12345', 2));
check('fmtAmount 0 位', explorerFmtAmount('12345', 0) === '12,345', explorerFmtAmount('12345', 0));
check('fmtAmount 大整数负值', explorerFmtAmount('-123456789012345678901', 18) === '-123.4567', explorerFmtAmount('-123456789012345678901', 18));
check('fmtAmount 非法输入', explorerFmtAmount('abc', 2) === null && explorerFmtAmount('100', null) === null);
check('fmtAmount 超 4 位小数截断', explorerFmtAmount('123456789', 9) === '0.1234', explorerFmtAmount('123456789', 9));

// 数字格式化
check('fmtNum 千分位', explorerFmtNum('1234567') === '1,234,567', explorerFmtNum('1234567'));
check('fmtNum 空值', explorerFmtNum(null) === '—' && explorerFmtNum('') === '—');
check('compactNum 百万', explorerCompactNum(714570780) === '714.57M', explorerCompactNum(714570780));
check('compactNum 千', explorerCompactNum(1500) === '1.5K', explorerCompactNum(1500));
check('compactNum 小于千', explorerCompactNum(999) === '999', explorerCompactNum(999));

// 时间
const NOW = Date.UTC(2026, 11, 16, 4, 0, 0);
check('relTime 秒', explorerRelTime(NOW - 5000, NOW) === '5 秒前', explorerRelTime(NOW - 5000, NOW));
check('relTime 分', explorerRelTime(NOW - 2 * 60 * 1000, NOW) === '2 分钟前', explorerRelTime(NOW - 2 * 60 * 1000, NOW));
check('relTime 时', explorerRelTime(NOW - 3 * 3600 * 1000, NOW) === '3 小时前', explorerRelTime(NOW - 3 * 3600 * 1000, NOW));
check('relTime 未来按刚刚', explorerRelTime(NOW + 5000, NOW) === '刚刚');
check('relTime 非法', explorerRelTime(0, NOW) === '—');
check('stampMs 秒转毫秒', explorerStampMs(1700000000) === 1700000000000);
check('stampMs 毫秒不变', explorerStampMs(1700000000000) === 1700000000000);
check('absTime 格式', /^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$/.test(explorerAbsTime(NOW)), explorerAbsTime(NOW));

// 地址 / 哈希缩写
check('addrShort', explorerAddrShort('1234567890abcdef') === '123456…cdef', explorerAddrShort('1234567890abcdef'));
check('addrShort 短串原样', explorerAddrShort('abc') === 'abc');
check('hashShort', explorerHashShort('0x' + 'a'.repeat(64), 8, 6) === '0xaaaaaa…aaaaaa', explorerHashShort('0x' + 'a'.repeat(64), 8, 6));

// 路由解析
let r = explorerParseRoute('#explorer');
check('route 默认 overview', r && r.view === 'overview');
r = explorerParseRoute('#explorer/block/123');
check('route block', r.view === 'block' && r.height === '123');
r = explorerParseRoute('#explorer/account/ABC123');
check('route account', r.view === 'account' && r.address === 'ABC123');
r = explorerParseRoute('#explorer/token/TK1');
check('route token', r.view === 'token' && r.token === 'TK1');
r = explorerParseRoute('#explorer/sft/SF1/class/2');
check('route sft class', r.view === 'sft' && r.sft === 'SF1' && r.sub === 'class' && r.subId === '2');
r = explorerParseRoute('#explorer/search/hello%20world');
check('route search 解码', r.view === 'search' && r.query === 'hello world');
r = explorerParseRoute('#explorer/search/a%2Fb');
check('route search 含斜杠', r.view === 'search' && r.query === 'a/b', JSON.stringify(r));
check('route 非 explorer 返回 null', explorerParseRoute('#seed/overview') === null);
check('route 未知视图回落 overview', explorerParseRoute('#explorer/whatever').view === 'overview');
check('navForRoute token→tokens', explorerNavForRoute({ view: 'token' }) === 'tokens');
check('navForRoute sft→sfts', explorerNavForRoute({ view: 'sft' }) === 'sfts');
check('navForRoute search→search', explorerNavForRoute({ view: 'search' }) === 'search');

// 转义 & chip
check('esc 五字符', explorerEsc('<a href="x">&\'') === '&lt;a href=&quot;x&quot;&gt;&amp;&#39;', explorerEsc('<a href="x">&\''));
check('esc null', explorerEsc(null) === '');
const chip = explorerAccountChipHtml('ABC123', null);
check('accountChip 链接 + 复制', chip.indexOf('href="#explorer/account/ABC123"') >= 0 && chip.indexOf('data-copy="ABC123"') >= 0, chip);
const txChip = explorerTxLinkHtml('0x' + 'b'.repeat(64), true);
check('txLink 带 data-tx + 缩写', txChip.indexOf('data-tx="0x' + 'b'.repeat(64) + '"') >= 0 && txChip.indexOf('…') >= 0, txChip);
check('blockLink', explorerBlockLinkHtml(88).indexOf('href="#explorer/block/88"') >= 0);
check('tokenLink 标题', explorerTokenLinkHtml({ name: 'Seed Token', symbol: 'ST03' }, 'TADDR').indexOf('Seed Token (ST03)') >= 0);
check('tokenLink 无元数据回退地址', explorerTokenLinkHtml(null, 'TADDR123456789').indexOf('TADDR1…6789') >= 0);
check('sftLink', explorerSftLinkHtml({ name: 'Seed Set' }, 'SADDR').indexOf('#explorer/sft/SADDR') >= 0);

// 分页 & 降级
const pg0 = explorerPagerHtml(0, 1, 20);
check('pager 空列表禁用两侧', pg0.indexOf('第 1 / 1 页') >= 0 && (pg0.match(/disabled/g) || []).length === 2, pg0);
const pg = explorerPagerHtml(100, 2, 20);
check('pager 第 2 页', pg.indexOf('第 2 / 5 页') >= 0 && pg.indexOf('共 100 条') >= 0 && (pg.match(/disabled/g) || []).length === 0, pg);
check('degraded 含 err message + 重试按钮', explorerDegradedHtml(new Error('HTTP 502')).indexOf('HTTP 502') >= 0 && explorerDegradedHtml(new Error('x')).indexOf('data-exp-retry="1"') >= 0);

// URL 拼装
check('buildUrl 过滤空参数', explorerBuildUrl('/index/block/1', { a: 1, b: '', c: null }) === EXPLORER_SCAN_BASE + '/index/block/1?a=1');
check('scan 基址', EXPLORER_SCAN_BASE === 'https://scan.milonlabs.com/scan-api');
check('tokenMetaTitle 同名不重复', explorerTokenMetaTitle({ name: 'MIL', symbol: 'MIL' }) === 'MIL');

// 交易抽屉渲染（纯函数，不触网）
const txHtml = explorerRenderTxDetail({
  stamp: NOW, payer: 0,
  signatures: [{ signer: 'SIGNERADDR1234567890', authBit: 1, sigBit: 1 }],
  instructions: ['0xdeadbeef'],
  receipt: { error: null, gasCharged: 1234, events: [{ typeTag: 7, value: '0xcafe' }] }
}, 'TXHASH');
check('tx 详情：成功状态', txHtml.indexOf('执行成功') >= 0);
check('tx 详情：字段', txHtml.indexOf('1234') >= 0 && txHtml.indexOf('typeTag 7') >= 0 && txHtml.indexOf('SIGNERADDR1234567890') >= 0);
check('tx 详情：控制台按钮', txHtml.indexOf('data-exp-console="tx-track"') >= 0 && txHtml.indexOf('data-exp-console-hash="TXHASH"') >= 0);
const txFail = explorerRenderTxDetail({ receipt: { error: 5, gasCharged: 0, events: [] } }, 'H');
check('tx 详情：失败状态', txFail.indexOf('执行失败 · error 5') >= 0);

// ---------- 2. 页面锚点 ----------
for (const id of ['view-explorer', 'explorerRail', 'explorerSearchInput', 'explorerSearchBtn',
  'explorerRefreshBtn', 'explorerNetBanner', 'explorerView', 'explorerUpdatedAt',
  'explorerQuickBlock', 'explorerQuickBlockBtn', 'explorerQuickAccount', 'explorerQuickAccountBtn',
  'explorerQuickTx', 'explorerQuickTxBtn', 'explorerDrawer', 'explorerDrawerMask', 'explorerDrawerBody',
  'explorerDrawerClose']) {
  check('index.html 含 #' + id, htmlSrc.indexOf('id="' + id + '"') >= 0);
}
check('顶栏含「链上浏览」页签', /data-view="explorer"[\s\S]*?链上浏览/.test(htmlSrc));
for (const nav of ['overview', 'block', 'account', 'tokens', 'sfts', 'validators', 'did']) {
  check('左栏含 data-exnav=' + nav, htmlSrc.indexOf('data-exnav="' + nav + '"') >= 0);
}
check('所有 explorer 脚本已引入', ['explorer_shell.js', 'explorer_overview.js', 'explorer_block.js',
  'explorer_account.js', 'explorer_token.js', 'explorer_sft.js', 'explorer_search.js',
  'explorer_validator.js', 'explorer_check.js'].every(n => htmlSrc.indexOf('/static/js/' + n) >= 0));
check('app.js switchView 调 explorerEnter', appSrc.indexOf("viewName === 'explorer' && typeof explorerEnter === 'function'") >= 0);
check('style.css 含 explorer 样式', cssSrc.indexOf('.explorer-kpis') >= 0 && cssSrc.indexOf('.explorer-drawer') >= 0);
const goRegion = jsSrc.slice(jsSrc.indexOf('function explorerGo'), jsSrc.indexOf('function explorerNavTarget'));
check('explorerGo 同 hash 且非 explorer 视图时先切视图（修复控制台回跳按钮无效）',
  goRegion.indexOf('location.hash === h') >= 0 && goRegion.indexOf("currentView !== 'explorer'") >= 0 && goRegion.indexOf("switchView('explorer')") >= 0);
const scanRegion = jsSrc.slice(jsSrc.indexOf('function explorerFetchOnce'), jsSrc.indexOf('function explorerTouchUpdated'));
check('scan 直连区域不经过 apiFetch', scanRegion.indexOf('apiFetch') < 0 && scanRegion.indexOf('explorerFetchOnce(') >= 0 && scanRegion.indexOf('explorerBuildUrl(') >= 0);

// 浏览器加载顺序：脚本都在 app.js 之后
check('explorer 脚本在 app.js 之后', htmlSrc.indexOf('/static/js/explorer_shell.js') > htmlSrc.indexOf('/static/js/app.js'));

if (failed) {
  console.log('\n' + failed + ' 项失败');
  process.exit(1);
}
console.log('\n全部通过');