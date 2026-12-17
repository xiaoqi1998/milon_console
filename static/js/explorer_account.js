// explorer_account.js — 链上浏览 · 账户页
// 数据源（scan 索引直连）：account/{a} 及 token_list / owned_token_list / holder_sft_list /
// owned_sft_list / token_allocation_list / tx_list
(function () {
  'use strict';

  var _seq = 0;
  var TABS = [
    { key: 'tokens', label: '持有代币' },
    { key: 'ownedTokens', label: '创建的代币' },
    { key: 'holderSft', label: '持有 SFT' },
    { key: 'ownedSft', label: '创建的 SFT' },
    { key: 'allocs', label: '分配计划' },
    { key: 'txs', label: '交易' }
  ];

  function amountText(raw, dec) {
    var a = explorerFmtAmount(raw, dec);
    return a === null ? explorerFmtNum(raw) : a;
  }

  function decimalsOf(meta) {
    if (meta && meta.decimals !== undefined && meta.decimals !== null && meta.decimals !== '') return meta.decimals;
    return null;
  }

  function tokenBalanceCell(raw, meta) {
    return '<td class="num" title="' + explorerEsc(raw === null || raw === undefined ? '' : String(raw)) + '">' +
      explorerEsc(amountText(raw, decimalsOf(meta))) + '</td>';
  }

  function sftTimeCell(ms) {
    var t = explorerStampMs(ms);
    return explorerEsc(explorerRelTime(t)) + '<div class="explorer-sub">' + explorerEsc(explorerAbsTime(t)) + '</div>';
  }

  window.explorerRenderAccount = function (route, routeSeq) {
    var seq = ++_seq;
    var root = document.getElementById('explorerView');
    if (!root) return;
    function stale() { return seq !== _seq || !explorerIsCurrent(routeSeq); }
    var addr = String(route.address || '').trim();

    if (!addr) {
      root.innerHTML = explorerPageHeadHtml('账户', '输入 base58 地址查看 MIL 余额、交易统计与资产。') +
        '<section class="seed-panel"><div class="seed-panel-h"><h3>查账户</h3></div>' +
        '<div class="explorer-quick-row" style="max-width:520px">' +
        '<input type="text" id="exAcctAddrInput" class="seed-search" placeholder="base58 地址" spellcheck="false" autocomplete="off" />' +
        '<button type="button" class="btn btn-sm" id="exAcctAddrBtn">查看</button></div>' +
        '<p class="hint">也可以直接用左上角搜索框：scan 会同时匹配地址、别名、代币与 SFT。</p></section>';
      var inp = document.getElementById('exAcctAddrInput');
      var btn = document.getElementById('exAcctAddrBtn');
      function go() {
        var v = String(inp && inp.value || '').trim();
        if (!v) {
          if (typeof showToast === 'function') showToast('请输入地址', 'warning');
          return;
        }
        explorerGo('#explorer/account/' + encodeURIComponent(v));
      }
      if (btn) btn.addEventListener('click', go);
      if (inp) inp.addEventListener('keydown', function (ev) { if (ev.key === 'Enter') { ev.preventDefault(); go(); } });
      return;
    }

    var activeTab = 'tokens';
    var tabPage = 1;
    var PAGE_SIZE = 15;

    function headHtml(info) {
      info = info || {};
      var acct = info.rpc_account || {};
      var alias = acct.alias || '';
      var title = alias ? ('账户 · ' + alias) : '账户';
      var desc = '<span class="explorer-mono">' + explorerEsc(addr) + '</span> ' +
        '<button type="button" class="explorer-copy" data-copy="' + explorerEsc(addr) + '">复制</button>' +
        (acct.did ? ' · <a class="explorer-link" href="#explorer/search/' + encodeURIComponent(acct.did) + '" title="DID">' + explorerEsc(acct.did) + '</a>' : '') +
        ' <span class="ex-ck-badge-host" id="exAcctCheckupBadge"></span>';
      var acts = '<button type="button" class="btn btn-sm" id="exAcctConsoleBtn">控制台 · 账户信息</button>' +
        '<button type="button" class="btn btn-sm" id="exAcctSummaryBtn">控制台 · 地址全景</button>';
      return explorerPageHeadHtml(title, desc, acts);
    }

    function bindHeadActions() {
      var b1 = document.getElementById('exAcctConsoleBtn');
      if (b1) b1.addEventListener('click', function () { explorerOpenConsole('acc-info', { address: addr }); });
      var b2 = document.getElementById('exAcctSummaryBtn');
      if (b2) b2.addEventListener('click', function () { explorerOpenConsole('acc-summary', { address: addr }); });
    }

    var tabsHtml = TABS.map(function (t) {
      return '<button type="button" class="explorer-subtab' + (t.key === activeTab ? ' active' : '') + '" data-acc-tab="' + t.key + '">' + t.label + '</button>';
    }).join('');

    root.innerHTML =
      '<div id="exAcctTop">' + headHtml(null) + '</div>' +
      '<section class="seed-panel"><div id="exAcctDetail">' + explorerSkeletonHtml(2) + '</div></section>' +
      '<section class="seed-panel"><div class="explorer-subtabs" id="exAcctTabs">' + tabsHtml + '</div>' +
      '<div id="exAcctList">' + explorerSkeletonHtml(5) + '</div></section>';
    bindHeadActions();
    explorerMountCheckupBadge(document.getElementById('exAcctCheckupBadge'), 'account', addr);

    document.getElementById('exAcctTabs').addEventListener('click', function (ev) {
      var b = ev.target && ev.target.closest ? ev.target.closest('[data-acc-tab]') : null;
      if (!b || stale()) return;
      var k = b.getAttribute('data-acc-tab');
      if (k === activeTab) return;
      activeTab = k;
      tabPage = 1;
      document.querySelectorAll('#exAcctTabs [data-acc-tab]').forEach(function (x) {
        x.classList.toggle('active', x.getAttribute('data-acc-tab') === activeTab);
      });
      loadTab();
    });

    // ---- 账户概览 ----
    scanFetch('/index/account/' + encodeURIComponent(addr)).then(function (d) {
      if (stale()) return;
      var info = (d && (d.mil_info || d)) || {};
      var top = document.getElementById('exAcctTop');
      if (top) { top.innerHTML = headHtml(info); bindHeadActions(); explorerMountCheckupBadge(document.getElementById('exAcctCheckupBadge'), 'account', addr); }
      var det = document.getElementById('exAcctDetail');
      if (!det) return;
      var firstTs = explorerStampMs(info.first_tx_stamp_ms);
      var lastTs = explorerStampMs(info.last_tx_stamp_ms);
      var acct = info.rpc_account || {};
      det.innerHTML = explorerKpisHtml([
        { label: 'MIL 余额', value: amountText(info.balance, 6), title: '原始值 ' + info.balance },
        { label: '交易数', value: explorerFmtNum(info.tx_count) },
        { label: '首次交易', value: explorerRelTime(firstTs), sub: explorerAbsTime(firstTs) },
        { label: '最近交易', value: explorerRelTime(lastTs), sub: explorerAbsTime(lastTs) }
      ]) +
        '<dl class="explorer-kv">' +
        '<dt>首次交易</dt><dd>' + explorerTxLinkHtml(info.first_tx_hash, true) + '</dd>' +
        '<dt>最近交易</dt><dd>' + explorerTxLinkHtml(info.last_tx_hash, true) + '</dd>' +
        '<dt>DID</dt><dd>' + (acct.did ? explorerEsc(acct.did) : '—') + '</dd>' +
        '</dl>';
    }).catch(function (err) {
      if (stale()) return;
      var det = document.getElementById('exAcctDetail');
      if (det) det.innerHTML = explorerDegradedHtml(err);
    });

    // ---- 资产 / 交易分页列表 ----
    function loadTab() {
      var box = document.getElementById('exAcctList');
      if (!box) return;
      box.innerHTML = explorerSkeletonHtml(5);
      var enc = encodeURIComponent(addr);
      var page = tabPage;
      var base = '/index/account/' + enc;
      var path;
      if (activeTab === 'tokens') path = base + '/token_list';
      else if (activeTab === 'ownedTokens') path = base + '/owned_token_list';
      else if (activeTab === 'holderSft') path = base + '/holder_sft_list';
      else if (activeTab === 'ownedSft') path = base + '/owned_sft_list';
      else if (activeTab === 'allocs') path = base + '/token_allocation_list';
      else path = base + '/tx_list';

      scanFetch(path, { page: page, page_size: PAGE_SIZE }).then(function (d) {
        if (stale()) return;
        var list = (d && d.list) || [];
        var total = (d && d.total !== undefined && d.total !== null) ? Number(d.total) : list.length;
        if (!list.length) {
          box.innerHTML = explorerEmptyHtml('暂无记录');
          return;
        }
        var html = '';
        if (activeTab === 'txs') {
          html = explorerTxTableHtml(list);
        } else if (activeTab === 'tokens') {
          var rows = '';
          list.forEach(function (it) {
            var meta = it.rpc_token_metadata || {};
            rows += '<tr><td>' + explorerTokenLinkHtml(meta, it.token) + '</td>' + tokenBalanceCell(it.token_balance, meta) + '</tr>';
          });
          html = explorerTableHtml(['代币', { label: '余额', num: true }], rows);
        } else if (activeTab === 'ownedTokens') {
          var rows2 = '';
          list.forEach(function (it) {
            var meta = it.rpc_token_metadata || {};
            rows2 += '<tr><td>' + explorerTokenLinkHtml(meta, it.token) + '</td>' +
              '<td class="num">' + explorerEsc(explorerFmtNum(it.holders)) + '</td>' +
              tokenBalanceCell(it.rpc_token_supply, meta) +
              '<td>' + explorerEsc(it.compliance_mode || '—') + '</td></tr>';
          });
          html = explorerTableHtml(['代币', { label: '持有人数', num: true }, { label: '总供应', num: true }, '合规模式'], rows2);
        } else if (activeTab === 'holderSft') {
          var rows3 = '';
          list.forEach(function (it) {
            var meta = it.rpc_sft_metadata || {};
            rows3 += '<tr><td>' + explorerSftLinkHtml(meta, it.sft) + '</td>' +
              '<td class="num">' + explorerEsc(explorerFmtNum(it.slots)) + '</td>' +
              '<td class="num">' + explorerEsc(explorerFmtNum(it.token_count)) + '</td>' +
              '<td class="num">' + explorerEsc(explorerFmtNum(it.total_value)) + '</td></tr>';
          });
          html = explorerTableHtml(['SFT', { label: 'Slots', num: true }, { label: 'Token 数', num: true }, { label: '总价值', num: true }], rows3);
        } else if (activeTab === 'ownedSft') {
          var rows4 = '';
          list.forEach(function (it) {
            var meta = it.rpc_sft_metadata || {};
            var roy = it.rpc_sft_royalty;
            var royText = (roy && roy.bps !== undefined && roy.bps !== null) ? (Number(roy.bps) / 100).toFixed(2) + '%' : '—';
            rows4 += '<tr><td>' + explorerSftLinkHtml(meta, it.sft) + '</td>' +
              '<td class="num">' + explorerEsc(explorerFmtNum(it.slots)) + '</td>' +
              '<td class="num">' + explorerEsc(explorerFmtNum(it.token_count)) + '</td>' +
              '<td class="num">' + explorerEsc(explorerFmtNum(it.holders)) + '</td>' +
              '<td class="num">' + explorerEsc(explorerFmtNum(it.total_value)) + '</td>' +
              '<td class="num">' + explorerEsc(royText) + '</td>' +
              '<td>' + sftTimeCell(it.created_stamp_ms) + '</td></tr>';
          });
          html = explorerTableHtml(['SFT', { label: 'Slots', num: true }, { label: 'Token 数', num: true }, { label: '持有人', num: true }, { label: '总价值', num: true }, { label: '版税', num: true }, '创建时间'], rows4);
        } else if (activeTab === 'allocs') {
          var rows5 = '';
          list.forEach(function (it) {
            var meta = it.rpc_token_metadata || {};
            var dec = decimalsOf(meta);
            rows5 += '<tr><td>' + explorerEsc(it.name || '—') + '</td>' +
              '<td>' + explorerTokenLinkHtml(meta, it.token) + '</td>' +
              '<td class="num">' + explorerEsc(amountText(it.total_amount, dec)) + '</td>' +
              '<td class="num">' + explorerEsc(amountText(it.claimed_amount, dec)) + '</td>' +
              '<td class="num">' + explorerEsc(explorerFmtNum(it.periods)) + '</td>' +
              '<td class="num">' + explorerEsc(explorerFmtNum(it.period_seconds)) + '</td>' +
              '<td class="num">' + explorerEsc(it.rpc_vesting_claimable !== undefined && it.rpc_vesting_claimable !== null ? amountText(it.rpc_vesting_claimable, dec) : '—') + '</td></tr>';
          });
          html = explorerTableHtml(['名称', '代币', { label: '总量', num: true }, { label: '已领取', num: true }, { label: '周期数', num: true }, { label: '周期(秒)', num: true }, { label: '可领取', num: true }], rows5);
        }
        box.innerHTML = html + explorerPagerHtml(total, page, PAGE_SIZE);
        explorerBindPager(box, function (dir) {
          if (stale()) return;
          var pages = Math.max(1, Math.ceil(total / PAGE_SIZE));
          var np = dir === 'next' ? tabPage + 1 : tabPage - 1;
          if (np < 1 || np > pages) return;
          tabPage = np;
          loadTab();
        });
      }).catch(function (err) {
        if (stale()) return;
        box.innerHTML = explorerDegradedHtml(err);
      });
    }
    loadTab();
  };
})();