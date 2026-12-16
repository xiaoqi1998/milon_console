// explorer_search.js — 链上浏览 · 搜索页
// 数据源（scan 索引直连）：search/{q}
(function () {
  'use strict';

  var _seq = 0;

  window.explorerRenderSearch = function (route, routeSeq) {
    var seq = ++_seq;
    var root = document.getElementById('explorerView');
    if (!root) return;
    function stale() { return seq !== _seq || !explorerIsCurrent(routeSeq); }
    var q = String(route.query || '').trim();

    if (!q) {
      root.innerHTML = explorerPageHeadHtml('搜索', '按地址、别名、代币、SFT、交易哈希或区块高度检索 scan 索引。') +
        '<section class="seed-panel"><div class="seed-panel-h"><h3>搜索链上数据</h3></div>' +
        '<div class="explorer-quick-row" style="max-width:560px">' +
        '<input type="text" id="exSearchInput" class="seed-search" placeholder="地址 / 别名 / 代币 / SFT / 交易哈希 / 区块高度" spellcheck="false" autocomplete="off" />' +
        '<button type="button" class="btn btn-sm" id="exSearchBtn">搜索</button></div>' +
        '<p class="hint">示例：账户别名（如 seed-admin）、base58 地址、代币地址、SFT 地址、交易哈希；纯数字会额外提供“按区块高度查看”。</p></section>';
      var inp = document.getElementById('exSearchInput');
      var btn = document.getElementById('exSearchBtn');
      function go() {
        var v = String(inp && inp.value || '').trim();
        if (!v) {
          if (typeof showToast === 'function') showToast('请输入搜索关键词', 'warning');
          return;
        }
        explorerGo('#explorer/search/' + encodeURIComponent(v));
      }
      if (btn) btn.addEventListener('click', go);
      if (inp) inp.addEventListener('keydown', function (ev) { if (ev.key === 'Enter') { ev.preventDefault(); go(); } });
      return;
    }

    root.innerHTML = explorerPageHeadHtml('搜索', '关键词：<span class="explorer-mono">' + explorerEsc(q) + '</span>') +
      '<div id="exSearchBody">' + explorerSkeletonHtml(5) + '</div>';

    scanFetch('/index/search/' + encodeURIComponent(q)).then(function (d) {
      if (stale()) return;
      d = d || {};
      var accounts = d.account_list || [];
      var tokens = d.token_list || [];
      var sfts = d.sft_list || [];
      var blockH = d.rpc_block_height;
      if (blockH && typeof blockH === 'object') blockH = blockH.block_height;
      var txHash = d.tx_hash;
      if (txHash && typeof txHash === 'object') txHash = txHash.tx_hash || '';
      var body = document.getElementById('exSearchBody');
      if (!body) return;

      var quick = '';
      if (blockH !== null && blockH !== undefined && blockH !== '') {
        quick += '<a class="btn btn-sm" href="' + explorerEsc(explorerBlockHref(blockH)) + '">查看区块 #' + explorerEsc(blockH) + '</a>';
      }
      if (txHash) {
        quick += '<button type="button" class="btn btn-sm" data-tx="' + explorerEsc(txHash) + '">打开交易 ' + explorerEsc(explorerHashShort(txHash, 10, 6)) + '</button>';
      }
      if (!quick) {
        if (/^\d+$/.test(q)) quick += '<a class="btn btn-sm" href="#explorer/block/' + encodeURIComponent(q) + '">按区块高度查看 #' + explorerEsc(q) + '</a>';
        if (/^[0-9a-zA-Z_-]{32,}$/.test(q)) quick += '<button type="button" class="btn btn-sm" data-tx="' + explorerEsc(q) + '">按交易哈希打开详情</button>';
      }

      var html = '';
      if (quick) html += '<div class="explorer-quick-actions">' + quick + '</div>';

      if (accounts.length) {
        var rows = '';
        accounts.forEach(function (a) {
          var ra = a.rpc_account || {};
          rows += '<tr>' +
            '<td>' + explorerAddrLinkHtml(a.account, ra.alias) + '</td>' +
            '<td>' + (ra.did ? explorerEsc(ra.did) : '<span class="muted">—</span>') + '</td>' +
            '<td class="num">' + explorerEsc(explorerFmtAmount(a.balance, 6) === null ? explorerFmtNum(a.balance) : explorerFmtAmount(a.balance, 6)) + '</td>' +
            '<td><a class="btn btn-sm" href="' + explorerEsc(explorerAccountHref(a.account)) + '">查看账户</a></td></tr>';
        });
        html += '<section class="seed-panel"><div class="seed-panel-h"><h3>账户（' + accounts.length + '）</h3></div>' +
          explorerTableHtml(['账户', 'DID', { label: '余额 (MIL)', num: true }, ''], rows) + '</section>';
      }
      if (tokens.length) {
        var rows2 = '';
        tokens.forEach(function (t) {
          rows2 += '<tr>' +
            '<td>' + explorerTokenLinkHtml(t.rpc_token_metadata || {}, t.token) + '</td>' +
            '<td class="num">' + explorerEsc(explorerFmtNum(t.holder_count)) + '</td>' +
            '<td><a class="btn btn-sm" href="' + explorerEsc(explorerTokenHref(t.token)) + '">查看代币</a></td></tr>';
        });
        html += '<section class="seed-panel"><div class="seed-panel-h"><h3>代币（' + tokens.length + '）</h3></div>' +
          explorerTableHtml(['代币', { label: '持有人数', num: true }, ''], rows2) + '</section>';
      }
      if (sfts.length) {
        var rows3 = '';
        sfts.forEach(function (s) {
          rows3 += '<tr>' +
            '<td>' + explorerSftLinkHtml(s.rpc_sft_metadata || {}, s.sft) + '</td>' +
            '<td class="num">' + explorerEsc(explorerFmtNum(s.holders)) + '</td>' +
            '<td><a class="btn btn-sm" href="' + explorerEsc(explorerSftHref(s.sft)) + '">查看 SFT</a></td></tr>';
        });
        html += '<section class="seed-panel"><div class="seed-panel-h"><h3>SFT（' + sfts.length + '）</h3></div>' +
          explorerTableHtml(['SFT', { label: '持有人', num: true }, ''], rows3) + '</section>';
      }

      if (!accounts.length && !tokens.length && !sfts.length && !blockH && !txHash) {
        html += explorerEmptyHtml('未找到匹配结果',
          '可尝试：账户别名 / base58 完整地址 / 代币或 SFT 地址 / 交易哈希；区块请用区块页按高度查。');
      }
      body.innerHTML = html;
    }).catch(function (err) {
      if (stale()) return;
      var body = document.getElementById('exSearchBody');
      if (body) body.innerHTML = explorerDegradedHtml(err);
    });
  };
})();