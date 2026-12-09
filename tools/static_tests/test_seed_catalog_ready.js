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
// 挂起保护:async 流程没走到收尾时 node 会以 0 退出,断言失败了却报成功
let finished = false;
process.on('exit', (code) => { if (!finished && code === 0) process.exitCode = 1; });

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

  // 4. accounts 失败、dataset 成功:降级渲染(不报错)
  let rendered = null;
  seedRenderDatasetEntities = function (list) { rendered = list; };
  const box4 = { innerHTML: '', appendChild() {} };
  global.document = { getElementById: (id) => (id === 'seedOverviewCards' ? box4 : null), addEventListener() {} };
  let failAccounts = true;
  global.apiFetch = (url) => Promise.resolve({ json: async () => (url === '/api/tool/seed/dataset'
    ? { success: true, data: { datasets: [{ datasetId: 'd1' }], updatedAt: 1 } }
    : (failAccounts ? { success: false, message: '须指定 actions 或 preset' } : { success: true, data: { accounts: [], seedPhrase: 'p' } })) });
  refreshSeedOverview();
  await new Promise((r) => setTimeout(r, 20));
  check('accounts 失败时仍按数据集渲染', Array.isArray(rendered) && rendered.length === 1, JSON.stringify(rendered));

  // 5. 连点刷新:过期响应不得覆盖新数据
  let resolveOld;
  global.apiFetch = (url) => {
    if (url === '/api/tool/seed/dataset') {
      return new Promise((r) => { resolveOld = r; });   // 第一次(旧)请求挂起
    }
    return Promise.resolve({ json: async () => ({ success: false }) });
  };
  rendered = null;
  refreshSeedOverview();                                 // 旧请求:挂起
  global.apiFetch = (url) => Promise.resolve({ json: async () => (url === '/api/tool/seed/dataset'
    ? { success: true, data: { datasets: [{ datasetId: 'new' }], updatedAt: 2 } }
    : { success: false }) });
  refreshSeedOverview();                                 // 新请求:立即返回
  await new Promise((r) => setTimeout(r, 20));
  check('新响应先到:渲染新数据', !!rendered && rendered[0].datasetId === 'new', JSON.stringify(rendered));
  resolveOld({ json: async () => ({ success: true, data: { datasets: [{ datasetId: 'old' }], updatedAt: 1 } }) });
  await new Promise((r) => setTimeout(r, 20));
  check('旧响应后到:被丢弃,不覆盖', !!rendered && rendered[0].datasetId === 'new', JSON.stringify(rendered));

  // 6. dataset 也失败:渲染空态错误卡,不再回落 v2 的 seedRenderOverview(它会按 configHash 重建下拉,与 v4 打架)
  const cards = { innerHTML: 'stale', children: [], appendChild(c) { this.children.push(c); } };
  global.document = { getElementById: (id) => (id === 'seedOverviewCards' ? cards : null), addEventListener() {} };
  global.el = (tag, attrs) => ({ tag, attrs });
  let v2Called = 0;
  seedRenderOverview = function () { v2Called++; };
  global.apiFetch = () => Promise.resolve({ json: async () => ({ success: false, message: 'dataset down' }) });
  refreshSeedOverview();
  await new Promise((r) => setTimeout(r, 20));
  check('加载失败显示空态错误卡', cards.innerHTML === '' && cards.children.length === 1 &&
    cards.children[0].attrs.class === 'seed-empty' && String(cards.children[0].attrs.text).indexOf('总览加载失败') >= 0,
    JSON.stringify(cards));
  check('加载失败不再回落 v2 渲染', v2Called === 0);

  // 7. 账号固定保护黄条:v4 刷新路径也要更新。
  //    两处回归(2026-12-09 发现):① 黄条唯一的写入点在 v2 的 seedRenderOverview 里,v4 刷新流程从不调它,
  //    页面加载后黄条永远隐藏;② 「当前配置有没有数据集」比的是 configHash,而 v3 起数据集条目不再带
  //    这个字段 —— 判定恒为「孤儿」,黄条常驻。现在按 datasetId(由页面 seed 短语派生的命名空间)判断。
  {
    const warn = { style: { display: 'none' }, textContent: '' };
    global.document = {
      getElementById: (id) => ({ seedOverviewCards: box4, seedPhraseWarn: warn })[id] || null,
      addEventListener() {},
    };
    seedPhraseMismatch = () => true;
    seedPreferredPhrase = () => 'ph-A';
    seedOverviewState.seedPhrase = 'ph-B';
    seedOverviewState.datasetId = 'd1';                    // 当前短语的命名空间下有数据集
    seedOverviewState.configHash = 'whatever';             // 旧口径的字段:不再参与判定
    global.apiFetch = (url) => Promise.resolve({ json: async () => (url === '/api/tool/seed/dataset'
      ? { success: true, data: { datasets: [{ datasetId: 'd1', seedPhrase: 'ph-A' }], updatedAt: 1 } }
      : { success: false }) });
    const v2Before = v2Called;
    refreshSeedOverview();
    await new Promise((r) => setTimeout(r, 20));
    check('刷新后黄条按短语不一致显示', warn.style.display === '' && String(warn.textContent).indexOf('ph-A') >= 0,
      warn.textContent + ' | display=' + warn.style.display);

    seedPhraseMismatch = () => false;
    refreshSeedOverview();                                 // 短语一致、当前命名空间下有数据集
    await new Promise((r) => setTimeout(r, 20));
    check('短语一致且有对应数据集 → 黄条隐藏', warn.style.display === 'none', 'display=' + warn.style.display);

    seedOverviewState.datasetId = 'nope';                  // 当前短语下还没有数据集
    refreshSeedOverview();
    await new Promise((r) => setTimeout(r, 20));
    check('当前短语下没有数据集 → 黄条列出已有数据集的短语',
      warn.style.display === '' && String(warn.textContent).indexOf('还没有链上数据集') >= 0 && String(warn.textContent).indexOf('ph-A') >= 0,
      warn.textContent);

    seedOverviewState.datasetId = '';                      // /accounts 拿不到(降级):无从判断,不误报
    refreshSeedOverview();
    await new Promise((r) => setTimeout(r, 20));
    check('拿不到当前命名空间时不误报', warn.style.display === 'none', warn.textContent);
    check('黄条更新不依赖 v2 渲染', v2Called === v2Before, 'v2Called=' + v2Called);
  }

  // 8. 切换数据集:不得再调 v2 渲染。
  //    回归:v2 的 seedRenderOverview 会按 configHash 重建同一个下拉框,随后 v4 按 datasetId 找不到
  //    用户选的项 → 被打回第一个数据集(只有一个数据集时暴露不出来)。
  {
    const selEl = {
      value: 'd1', onChange: null,
      addEventListener(t, fn) { if (t === 'change') this.onChange = fn; },
    };
    const plain = () => ({ addEventListener() {} });
    global.document = {
      getElementById: (id) => ({ seedOverviewCards: box4, seedPhraseWarn: { style: {} }, seedDatasetSel: selEl,
        seedOverviewRefresh: plain(), seedOverviewCopy: plain() })[id] || null,
      addEventListener() {},
    };
    const v2Before = v2Called;
    initSeedOverview();
    await new Promise((r) => setTimeout(r, 20));
    check('init 绑定了数据集下拉的 change', typeof selEl.onChange === 'function');
    selEl.value = 'd2';
    selEl.onChange();
    check('切换数据集:更新当前配置,且不调 v2 渲染', seedOverviewState.configHash === 'd2' && v2Called === v2Before,
      'configHash=' + seedOverviewState.configHash + ' v2Called=' + v2Called);
  }

  // 9. 刷新入口丢掉查失败的余额:失败的地址在这次渲染时重查(查到的沿用会话缓存)
  {
    let forgot = 0;
    global.seedForgetFailedBalances = () => { forgot++; };
    refreshSeedOverview();
    await new Promise((r) => setTimeout(r, 20));
    check('刷新入口清掉失败的余额', forgot === 1, 'forgot=' + forgot);
    delete global.seedForgetFailedBalances;
  }

  finished = true;
  console.log(failed === 0 ? 'test_seed_catalog_ready: 全部通过' : '\n' + failed + ' 项断言失败');
  process.exit(failed === 0 ? 0 : 1);
})();
