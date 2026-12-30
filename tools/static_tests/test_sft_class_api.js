// 行为测试：Web 链上浏览消费 scan SFT class 契约（基于 OpenAPI 与线上实测响应字段，非字符串 grep）。
// 运行：node tools/static_tests/test_sft_class_api.js
'use strict';

const fs = require('fs');
const path = require('path');
const vm = require('vm');

const ROOT = path.resolve(__dirname, '../..');
let pass = 0;
let fail = 0;

function check(name, cond, detail) {
  if (cond) {
    pass++;
    console.log('  ok  ' + name);
  } else {
    fail++;
    console.log('  FAIL ' + name + (detail ? ' — ' + detail : ''));
  }
}

function flush() {
  return new Promise((resolve) => setImmediate(resolve)).then(() => new Promise((resolve) => setImmediate(resolve)));
}

function createElement(id) {
  return {
    id,
    innerHTML: '',
    value: '',
    scrollTop: 0,
    style: {},
    listeners: Object.create(null),
    addEventListener(ev, fn) {
      (this.listeners[ev] || (this.listeners[ev] = [])).push(fn);
    },
    querySelector() { return null; },
    querySelectorAll() { return []; },
    classList: { toggle() {}, add() {}, remove() {} },
    setAttribute() {},
    getAttribute() { return null; }
  };
}

function clickTab(el, attr, value) {
  const listeners = (el && el.listeners && el.listeners.click) || [];
  const target = { closest: () => ({ getAttribute: (name) => (name === attr ? value : null) }) };
  listeners.forEach((fn) => fn({ target, preventDefault() {} }));
}

async function boot(hash, routeData) {
  const els = Object.create(null);
  const document = {
    readyState: 'loading',
    getElementById(id) {
      if (!els[id]) els[id] = createElement(id);
      return els[id];
    },
    querySelectorAll() { return []; },
    querySelector() { return null; },
    addEventListener() {},
    removeEventListener() {}
  };
  const requested = [];
  const ctx = {
    console,
    JSON,
    Math,
    Number,
    String,
    Boolean,
    Array,
    Object,
    Promise,
    Date,
    BigInt,
    RegExp,
    Error,
    encodeURIComponent,
    decodeURIComponent,
    parseInt,
    parseFloat,
    isFinite,
    setTimeout,
    clearTimeout,
    setInterval: () => 0,
    clearInterval: () => {},
    document,
    location: { hash, protocol: 'https:', host: 'example.test' },
    navigator: {},
    localStorage: { getItem() { return null; }, setItem() {}, removeItem() {} },
    addEventListener() {},
    removeEventListener() {},
    fetch: undefined
  };
  ctx.window = ctx;
  vm.createContext(ctx);

  for (const f of ['explorer_shell.js', 'explorer_sft.js', 'explorer_account.js', 'explorer_overview.js', 'explorer_check.js', 'explorer_search.js']) {
    const code = fs.readFileSync(path.join(ROOT, 'static/js', f), 'utf8');
    vm.runInContext(code, ctx, { filename: f });
  }

  ctx.scanFetch = (p, params) => {
    requested.push({ path: p, params: params || {} });
    if (Object.prototype.hasOwnProperty.call(routeData, p)) {
      return Promise.resolve(routeData[p]);
    }
    if (/list$/.test(p)) return Promise.resolve({ list: [], total: 0 });
    return Promise.resolve({});
  };

  ctx.window.explorerRoute();
  await flush();
  ['exSftTop', 'exSftList', 'exSftDetail', 'exSftTabBody', 'exSftTabs', 'exSftSubTop', 'exSftSubDetail', 'exSftSubBody', 'exSftSubTabs', 'exAcctList', 'exAcctTabs', 'ovSfts', 'exSearchBody']
    .forEach((id) => document.getElementById(id));
  return { ctx, els, requested };
}

(async () => {
  // 1. SFT 列表：sft_metadata、owner_did、class_count、total_supply
  {
    const { els } = await boot('#explorer/sfts', {
      '/index/sft_list': {
        total: 1,
        list: [{
          sft: 'SFT1', sft_metadata: { name: 'Alpha', symbol: 'AL' },
          owner: 'OwnerAddr1', owner_did: { address: 'OwnerAddr1', alias: 'ownerAlice' },
          class_count: 7, token_count: 2, holders: 3,
          total_supply: '432', transfers: 1
        }]
      }
    });
    const html = els.exSftList.innerHTML;
    check('SFT 列表从 sft_metadata 渲染名称/符号', html.includes('Alpha') && html.includes('AL'), html);
    check('SFT 列表从 owner_did 渲染创建者别名', html.includes('ownerAlice'), html);
    check('SFT 列表读 class_count', html.includes('<td class="num">7</td>'), html);
    check('SFT 列表读 total_supply', html.includes('<td class="num">432</td>') && html.includes('总供应'), html);
  }

  // 2. SFT 详情：royalty、权限 *_authority_did、class_list supply、holders holder_did、activity *_did
  {
    const { els, requested } = await boot('#explorer/sft/SFT1', {
      '/index/sft_list': {
        list: [{
          sft: 'SFT1', sft_metadata: { name: 'Alpha', symbol: 'AL' },
          owner: 'OwnerAddr1', owner_did: { address: 'OwnerAddr1', alias: 'ownerAlice' },
          royalty: { bps: 50, recipient: { address: 'RecAddr1', alias: 'royRecv' } },
          mint_authority_did: { address: 'MintAddr1', alias: 'mintAuth' },
          update_authority_did: { address: 'UpdAddr1', alias: 'updAuth' },
          freeze_authority_did: { address: 'FrzAddr1', alias: 'frzAuth' },
          class_count: 7, holders: 3, token_count: 2, total_supply: '90'
        }]
      },
      '/index/sft/SFT1/class_list': {
        total: 1,
        list: [{
          class_id: 3, holders: 2, token_count: 5, supply: '90', remaining_supply: '0', transferable: true,
          rpc_sft_class_metadata: { name: 'Gold Class', attribute: 'rare' }
        }]
      },
      '/index/sft/SFT1/token_list': {
        total: 1,
        list: [{ token_id: 11, class_id: 3, holders: 1, supply: '60', remaining_supply: '0' }]
      },
      '/index/sft/SFT1/holder_list': {
        total: 1,
        list: [{ holder: 'H1', holder_did: { address: 'H1', alias: 'mainHolder' }, class_count: 1, token_count: 2, total_value: '70', percentage: '77.78%' }]
      },
      '/index/sft/SFT1/activity_list': {
        total: 1,
        list: [{
          kind: 'TokenTransferred', transfer_kind: 'Transfer', tx_hash: 'Tx1', block_height: 12, tx_stamp_ms: 1798613973712,
          from: 'From1', from_did: { address: 'From1', alias: 'fromAlias' },
          to: 'To1', to_did: { address: 'To1', alias: 'toAlias' },
          from_token_id: 1, to_token_id: 2, amount: '5'
        }]
      }
    });
    check('详情标题读 sft_metadata 且创建者读 owner_did',
      els.exSftTop.innerHTML.includes('Alpha (AL)') && els.exSftTop.innerHTML.includes('ownerAlice'), els.exSftTop.innerHTML);
    check('详情 KPI 读 class_count 与 total_supply', els.exSftDetail.innerHTML.includes('<div class="v">7</div>') && els.exSftDetail.innerHTML.includes('<div class="v">90</div>'), els.exSftDetail.innerHTML);
    check('详情版税读 royalty 及其 recipient 对象',
      els.exSftDetail.innerHTML.includes('0.50%') && els.exSftDetail.innerHTML.includes('royRecv'), els.exSftDetail.innerHTML);
    check('详情权限读 *_authority_did',
      els.exSftDetail.innerHTML.includes('mintAuth') && els.exSftDetail.innerHTML.includes('updAuth') && els.exSftDetail.innerHTML.includes('frzAuth'), els.exSftDetail.innerHTML);

    const classHtml = els.exSftTabBody.innerHTML;
    check('默认请求 class_list 且 Class 表读 supply',
      requested.some((r) => r.path === '/index/sft/SFT1/class_list') &&
      classHtml.includes('Gold Class') && classHtml.includes('<td class="num">90</td>') && classHtml.includes('供应量') && !classHtml.includes('总价值'), classHtml);

    clickTab(els.exSftTabs, 'data-sft-tab', 'tokens');
    await flush();
    check('Token 页签链接到 /class/ 且供应量读 supply',
      els.exSftTabBody.innerHTML.includes('href="#explorer/sft/SFT1/class/3"') &&
      els.exSftTabBody.innerHTML.includes('<td class="num">60</td>') && !els.exSftTabBody.innerHTML.includes('总价值'), els.exSftTabBody.innerHTML);

    clickTab(els.exSftTabs, 'data-sft-tab', 'holders');
    await flush();
    check('持有人页签别名读 holder_did', els.exSftTabBody.innerHTML.includes('mainHolder'), els.exSftTabBody.innerHTML);

    clickTab(els.exSftTabs, 'data-sft-tab', 'activity');
    await flush();
    check('活动页签双方别名读 from_did / to_did',
      els.exSftTabBody.innerHTML.includes('fromAlias') && els.exSftTabBody.innerHTML.includes('toAlias'), els.exSftTabBody.innerHTML);
  }

  // 3. Class 下钻页：supply KPI、token supply、holder_did
  {
    const { els, requested } = await boot('#explorer/sft/SFT1/class/3', {
      '/index/sft/SFT1/class_list': {
        list: [{ class_id: 3, holders: 2, token_count: 5, supply: '90', transferable: true, rpc_sft_class_metadata: { name: 'Gold Class' } }]
      },
      '/index/sft/SFT1/class/3/token_list': { total: 1, list: [{ token_id: 11, holders: 2, supply: '60', rpc_sft_token_metadata: { name: 'No11' } }] },
      '/index/sft/SFT1/class/3/holder_list': { total: 1, list: [{ holder: 'H1', token_count: 2, total_value: '4', holder_did: { address: 'H1', alias: 'alphaHolder' } }] }
    });
    check('class 下钻页请求新 URL 且详情读 class 的 supply',
      requested.some((r) => r.path === '/index/sft/SFT1/class_list') &&
      els.exSftSubDetail.innerHTML.includes('<div class="v">90</div>') && els.exSftSubDetail.innerHTML.includes('供应量'), els.exSftSubDetail.innerHTML);
    check('class 内 Token 列表读 supply',
      els.exSftSubBody.innerHTML.includes('<td class="num">60</td>') && !els.exSftSubBody.innerHTML.includes('总价值'), els.exSftSubBody.innerHTML);

    clickTab(els.exSftSubTabs, 'data-sftsub-tab', 'holders');
    await flush();
    check('class 持有人页签请求新 URL 并从 holder_did 渲染别名',
      requested.some((r) => r.path === '/index/sft/SFT1/class/3/holder_list') && els.exSftSubBody.innerHTML.includes('alphaHolder'), els.exSftSubBody.innerHTML);
  }

  // 4. Token 下钻页：class_id 链接、holder_did、token activity from_did/to_did
  {
    const { els } = await boot('#explorer/sft/SFT1/token/11', {
      '/index/sft/SFT1/token/11/holder_list': { total: 1, list: [{ holder: 'H1', holder_did: { address: 'H1', alias: 'tokHolder' }, class_id: 3, amount: '40', percentage: '66.67%' }] },
      '/index/sft/SFT1/token/11/activity_list': {
        total: 1,
        list: [{ kind: 'TokenTransferred', tx_hash: 'Tx9', block_height: 3, tx_stamp_ms: 1798613973712, from: 'F2', to: 'T2', from_did: { address: 'F2', alias: 'tFrom' }, to_did: { address: 'T2', alias: 'tTo' }, amount: '1' }]
      }
    });
    check('Token 持有人表使用 class_id 链接并读 holder_did',
      els.exSftSubBody.innerHTML.includes('href="#explorer/sft/SFT1/class/3"') && els.exSftSubBody.innerHTML.includes('tokHolder'), els.exSftSubBody.innerHTML);

    clickTab(els.exSftSubTabs, 'data-sftsub-tab', 'activity');
    await flush();
    check('Token 活动页签读 from_did / to_did',
      els.exSftSubBody.innerHTML.includes('tFrom') && els.exSftSubBody.innerHTML.includes('tTo'), els.exSftSubBody.innerHTML);
  }

  // 5. 账户页：owned_sft_list total_supply/class_count/sft_metadata/royalty，holder_sft_list sft_metadata
  {
    const { els } = await boot('#explorer/account/ACC1', {
      '/index/account/ACC1': { mil_info: {} },
      '/index/account/ACC1/owned_sft_list': {
        total: 1,
        list: [{ sft: 'SFT1', sft_metadata: { name: 'AlphaOwned' }, class_count: 7, total_supply: '432', holders: 2, royalty: { bps: 50 }, created_stamp_ms: 1798613936297 }]
      },
      '/index/account/ACC1/holder_sft_list': {
        total: 1,
        list: [{ sft: 'SFT2', sft_metadata: { name: 'BetaHold' }, class_count: 6, token_count: 2, total_value: '10' }]
      }
    });
    clickTab(els.exAcctTabs, 'data-acc-tab', 'ownedSft');
    await flush();
    const html = els.exAcctList.innerHTML;
    check('账户 owned_sft_list 读 class_count 与 total_supply', html.includes('<td class="num">7</td>') && html.includes('<td class="num">432</td>') && html.includes('总供应'), html);
    check('账户 owned_sft_list 读 sft_metadata 与 royalty', html.includes('AlphaOwned') && html.includes('0.50%'), html);

    clickTab(els.exAcctTabs, 'data-acc-tab', 'holderSft');
    await flush();
    check('账户 holder_sft_list 读 class_count 与 sft_metadata', els.exAcctList.innerHTML.includes('<td class="num">6</td>') && els.exAcctList.innerHTML.includes('BetaHold'), els.exAcctList.innerHTML);
  }

  // 6. 概览：sft/overview total_class
  {
    const { els } = await boot('#explorer/overview', {
      '/index/sft/overview': { total_sfts: 1, total_class: 4321, total_tokens: 2, total_holders: 3, total_transfers: 4, total_value: 5 }
    });
    const html = els.ovSfts.innerHTML;
    check('SFT 概览读 total_class', html.includes('4,321') && html.includes('Class 总数'), html);
  }

  // 7. 测试数据核对：sft_list.class_count 与 sft_metadata.symbol
  {
    const { ctx } = await boot('#explorer/overview', {});
    const compare = ctx.window.explorerCheckCompareSft;
    const ok = compare({ symbol: 'AL', slotCount: 10, tokenCount: 2 }, { sft_metadata: { symbol: 'AL' }, class_count: 10, token_count: 2 });
    const diff = compare({ symbol: 'AL', slotCount: 9, tokenCount: 2 }, { sft_metadata: { symbol: 'AL' }, class_count: 10, token_count: 2 });
    const symDiff = compare({ symbol: 'ZZ', slotCount: 10, tokenCount: 2 }, { sft_metadata: { symbol: 'AL' }, class_count: 10, token_count: 2 });
    check('索引核对读取 sft_list.class_count', ok.status === 'ok' && diff.status === 'warn', JSON.stringify({ ok, diff }));
    check('索引核对从 sft_metadata 比较 symbol 差异', symDiff.status === 'warn' && symDiff.detail.includes('ZZ'), JSON.stringify(symDiff));
  }

  // 8. 全局搜索：sft_list[].sft_metadata
  {
    const { els } = await boot('#explorer/search/Alpha', {
      '/index/search/Alpha': { sft_list: [{ sft: 'SFT1', holders: 2, sft_metadata: { name: 'SearchAlpha', symbol: 'SA' } }] }
    });
    check('全局搜索 SFT 结果从 sft_metadata 渲染名称', els.exSearchBody.innerHTML.includes('SearchAlpha'), els.exSearchBody.innerHTML);
  }

  console.log('\n通过 ' + pass + ' 项，失败 ' + fail + ' 项');
  process.exitCode = fail ? 1 : 0;
})().catch((err) => {
  console.error(err);
  process.exit(1);
});
