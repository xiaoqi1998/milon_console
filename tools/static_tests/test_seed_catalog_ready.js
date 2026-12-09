// tools/static_tests/test_seed_catalog_ready.js
// 用法: node tools/static_tests/test_seed_catalog_ready.js
// 回归(2026-12-09 首屏实测):initSeedOverview 在动作目录回来之前就发 /accounts,
// 请求体 actions:null → 400「须指定 actions 或 preset」→ 首屏永远显示「总览加载失败」。
const fs = require('fs');
const path = require('path');
const ROOT = path.join(__dirname, '..', '..');
const read = (p) => fs.readFileSync(path.join(ROOT, p), 'utf8');

let failed = 0;
function check(name, cond, detail) {
  if (cond) console.log('  ok  ' + name);
  else { failed++; console.error('FAIL  ' + name + (detail ? '\n      ' + detail : '')); }
}

// 1. seed.js 必须把「目录加载」暴露成 promise
const seedJs = read('static/js/seed.js');
check('seed.js 声明 seedCatalogReady', /var seedCatalogReady\b/.test(seedJs));
const at = seedJs.indexOf('function seedLoadCatalog()');
const loadFn = at >= 0 ? seedJs.slice(at, at + 1100) : '';
check('seedLoadCatalog 写入 seedCatalogReady', /seedCatalogReady\s*=\s*p\b/.test(loadFn));

// 2. seed_overview.js:accounts 请求必须等目录就绪
eval(read('static/js/seed_overview.js'));
check('有 seedAccountsReady', typeof seedAccountsReady === 'function');

(async () => {
  // 受控的目录 promise:不 resolve 之前,accounts 请求不许发出
  let release;
  global.seedCatalogReady = new Promise((r) => { release = r; });
  global.seedCollectActions = () => [{ id: 'acct.faucet', enabled: true }];
  let sent = null;
  global.apiFetch = (url, init) => {
    sent = { url, body: JSON.parse(init.body) };
    return Promise.resolve({ json: async () => ({ success: true, data: { accounts: [], seedPhrase: 'p' } }) });
  };
  const pending = seedFetchAccounts();
  await new Promise((r) => setTimeout(r, 20));
  check('目录未就绪时不发 accounts 请求', sent === null, JSON.stringify(sent));
  release(null);
  await pending;
  check('目录就绪后发出 accounts 请求', !!sent && sent.url === '/api/tool/seed/accounts');
  check('请求体 actions 为数组', !!sent && Array.isArray(sent.body.actions), JSON.stringify(sent && sent.body));

  // 3. 目录加载失败(catch 后 resolve null)也不卡死:照样发请求,由调用方降级
  let release2;
  global.seedCatalogReady = new Promise((r) => { release2 = r; });
  let sent2 = 0;
  global.apiFetch = () => { sent2++; return Promise.resolve({ json: async () => ({ success: true, data: { accounts: [] } }) }); };
  const p2 = seedFetchAccounts();
  await new Promise((r) => setTimeout(r, 10));
  release2(null);
  await p2;
  check('目录失败后 accounts 请求仍会发出(可降级)', sent2 === 1);

  console.log(failed === 0 ? 'test_seed_catalog_ready: 全部通过' : '\n' + failed + ' 项断言失败');
  process.exit(failed === 0 ? 0 : 1);
})();
