// explorer_token.js — 链上浏览 · 代币列表页 / 代币详情页
// 数据源（scan 索引直连）：token_list?token=、token/{t}/holder_list|transfer_list|tx_list
(function () {
  'use strict';

  var _seq = 0;

  function amountText(raw, dec) {
    var a = explorerFmtAmount(raw, dec);
    return a === null ? explorerFmtNum(raw) : a;
  }

  function decimalsOf(meta) {
    if (meta && meta.decimals !== undefined && meta.decimals !== null && meta.decimals !== '') return meta.decimals;
    return null;
  }

  function metaOf(t) {
    return (t && t.rpc_token_metadata) || {};
  }

  // ---------- 列表 ----------
  function renderList(route, routeSeq) {
    var seq = ++_seq;
    var root = document.getElementById('explorerView');
    if (!root) return;
    function stale() { return seq !== _seq || !explorerIsCurrent(routeSeq); }
    var PAGE_SIZE = 20;
    var page = 1;

    root.innerHTML = explorerPageHeadHtml('代币', 'scan 索引中的全部代币：RPC 元数据、持有人与转账统计。') +
      '<div class="explorer-toolbar-row">' +
      '<input type="text" id="exTokAddrInput" class="seed-search" placeholder="按代币地址直达详情" spellcheck="false" autocomplete="off" />' +
      '<button type="button" class="btn btn-sm" id="exTokAddrBtn">查看代币</button>' +
      '</div>' +
      '<div id="exTokList">' + explorerSkeletonHtml(6) + '</div>';

    var addrInput = document.getElementById('exTokAddrInput');
    var addrBtn = document.getElementById('exTokAddrBtn');
    function goToken() {
      var v = String(addrInput && addrInput.value || '').trim();
      if (!v) {
        if (typeof showToast === 'function') showToast('请输入代币地址', 'warning');
        return;
      }
      explorerGo('#explorer/token/' + encodeURIComponent(v));
    }
    if (addrBtn) addrBtn.addEventListener('click', goToken);
    if (addrInput) addrInput.addEventListener('keydown', function (ev) { if (ev.key === 'Enter') { ev.preventDefault(); goToken(); } });

    function load() {
      var box = document.getElementById('exTokList');
      if (!box) return;
      box.innerHTML = explorerSkeletonHtml(6);
      scanFetch('/index/token_list', { page: page, page_size: PAGE_SIZE }).then(function (d) {
        if (stale()) return;
        var list = (d && d.list) || [];
        var total = (d && d.total !== undefined && d.total !== null) ? Number(d.total) : list.length;
        if (!list.length) { box.innerHTML = explorerEmptyHtml('暂无代币'); return; }
        var rows = '';
        list.forEach(function (it) {
          var meta = metaOf(it);
          rows += '<tr>' +
            '<td>' + explorerTokenLinkHtml(meta, it.token) +
            '<div class="explorer-sub"><span class="explorer-mono">' + explorerEsc(explorerAddrShort(it.token)) + '</span> ' +
            '<button type="button" class="explorer-copy" data-copy="' + explorerEsc(it.token) + '">复制</button></div></td>' +
            '<td class="num">' + explorerEsc(explorerFmtNum(it.holder_count)) + '</td>' +
            '<td class="num">' + explorerEsc(explorerFmtNum(it.total_transfer_count)) + '</td>' +
            '<td class="num">' + explorerEsc(explorerFmtNum(it.total_tx_count)) + '</td>' +
            '<td class="num">' + explorerEsc(explorerFmtNum(it.active_holders_24h)) + '</td>' +
            '<td>' + explorerBoolPill(!!it.verified, '已验证', '未验证') +
            (it.compliance_mode ? ' ' + explorerPill(String(it.compliance_mode), 'info') : '') + '</td>' +
            '</tr>';
        });
        box.innerHTML = explorerTableHtml([
          '代币', { label: '持有人数', num: true }, { label: '转账次数', num: true },
          { label: '交易次数', num: true }, { label: '24h 活跃持有人', num: true }, '验证 / 合规'
        ], rows) + explorerPagerHtml(total, page, PAGE_SIZE);
        explorerBindPager(box, function (dir) {
          if (stale()) return;
          var pages = Math.max(1, Math.ceil(total / PAGE_SIZE));
          var np = dir === 'next' ? page + 1 : page - 1;
          if (np < 1 || np > pages) return;
          page = np;
          load();
        });
      }).catch(function (err) {
        if (stale()) return;
        box.innerHTML = explorerDegradedHtml(err);
      });
    }
    load();
  }

  // ---------- 详情 ----------
  function renderDetail(route, routeSeq) {
    var seq = ++_seq;
    var root = document.getElementById('explorerView');
    if (!root) return;
    function stale() { return seq !== _seq || !explorerIsCurrent(routeSeq); }
    var token = String(route.token || '').trim();
    if (!token) { explorerGo('#explorer/tokens'); return; }
    var enc = encodeURIComponent(token);
    var activeTab = 'holders';
    var tabPage = 1;
    var PAGE_SIZE = 15;
    var tokenItem = null;

    root.innerHTML =
      '<div id="exTokTop">' + explorerPageHeadHtml('代币', '<span class="explorer-mono">' + explorerEsc(token) + '</span> ' +
        '<button type="button" class="explorer-copy" data-copy="' + explorerEsc(token) + '">复制</button>' +
        ' <span class="ex-ck-badge-host" id="exTokCheckupBadge"></span>') + '</div>' +
      '<div id="exTokDetail">' + explorerSkeletonHtml(3) + '</div>' +
      '<section class="seed-panel">' +
      '<div class="explorer-subtabs" id="exTokTabs">' +
      '<button type="button" class="explorer-subtab active" data-tok-tab="holders">持有人</button>' +
      '<button type="button" class="explorer-subtab" data-tok-tab="transfers">转账记录</button>' +
      '<button type="button" class="explorer-subtab" data-tok-tab="txs">交易</button>' +
      '</div><div id="exTokTabBody">' + explorerSkeletonHtml(5) + '</div></section>';
    explorerMountCheckupBadge(document.getElementById('exTokCheckupBadge'), 'token', token);

    document.getElementById('exTokTabs').addEventListener('click', function (ev) {
      var b = ev.target && ev.target.closest ? ev.target.closest('[data-tok-tab]') : null;
      if (!b || stale()) return;
      var k = b.getAttribute('data-tok-tab');
      if (k === activeTab) return;
      activeTab = k;
      tabPage = 1;
      document.querySelectorAll('#exTokTabs [data-tok-tab]').forEach(function (x) {
        x.classList.toggle('active', x.getAttribute('data-tok-tab') === activeTab);
      });
      loadTab();
    });

    function loadDetail() {
      scanFetch('/index/token_list', { token: token }).then(function (d) {
        if (stale()) return;
        var list = (d && d.list) || [];
        if (!list.length) {
          document.getElementById('exTokDetail').innerHTML = explorerEmptyHtml('未找到该代币', '代币地址：' + token);
          return;
        }
        tokenItem = list[0];
        var meta = metaOf(tokenItem);
        var dec = decimalsOf(meta);
        var ownerAcct = tokenItem.rpc_token_owner || {};
        var ownerAddr = ownerAcct.address || tokenItem.owner || '';
        var title = explorerTokenMetaTitle(meta, token);
        document.getElementById('exTokTop').innerHTML = explorerPageHeadHtml(
          '代币 · ' + title,
          '<span class="explorer-mono">' + explorerEsc(token) + '</span> ' +
          '<button type="button" class="explorer-copy" data-copy="' + explorerEsc(token) + '">复制</button>' +
          (ownerAddr ? ' · 发行者 ' + explorerAddrLinkHtml(ownerAddr, ownerAcct.alias) : '') +
          ' <span class="ex-ck-badge-host" id="exTokCheckupBadge"></span>',
          '<a class="btn btn-sm" href="#explorer/tokens">全部代币</a>' +
          (meta.uri ? '<a class="btn btn-sm" href="' + explorerEsc(meta.uri) + '" target="_blank" rel="noopener noreferrer">元数据 URI</a>' : '')
        );
        explorerMountCheckupBadge(document.getElementById('exTokCheckupBadge'), 'token', token);
        var reqs = tokenItem.compliance_requirements || [];
        var html = explorerKpisHtml([
          { label: '持有人数', value: explorerFmtNum(tokenItem.holder_count) },
          { label: '总供应', value: amountText(tokenItem.rpc_token_supply, dec), title: '原始值 ' + tokenItem.rpc_token_supply },
          { label: '累计转账', value: explorerFmtNum(tokenItem.total_transfer_count) },
          { label: '累计交易', value: explorerFmtNum(tokenItem.total_tx_count) },
          { label: '24h 活跃持有人', value: explorerFmtNum(tokenItem.active_holders_24h) },
          { label: '验证状态', value: tokenItem.verified ? '已验证' : '未验证' }
        ]);
        html += '<dl class="explorer-kv">' +
          '<dt>代币名称 / 符号</dt><dd>' + explorerEsc((meta.name || '—') + ' / ' + (meta.symbol || '—')) + '</dd>' +
          '<dt>精度</dt><dd>' + explorerEsc(dec === null ? '—' : dec) + '</dd>' +
          '<dt>发行者</dt><dd>' + (ownerAddr ? explorerAccountChipHtml(ownerAddr, ownerAcct.alias || null) : '—') + '</dd>' +
          '<dt>合规模式</dt><dd>' + explorerEsc(tokenItem.compliance_mode || '—') + '</dd>' +
          '<dt>合规要求</dt><dd>' + (reqs.length ? explorerEsc(reqs.join('、')) : '—') + '</dd>' +
          '<dt>归属计划</dt><dd>' + (tokenItem.vest_info ? '有（领取人 ' + ((tokenItem.vest_recipient_list || []).length) + '）' : '无') + '</dd>' +
          '</dl>';
        document.getElementById('exTokDetail').innerHTML = '<section class="seed-panel">' + html + '</section>';
      }).catch(function (err) {
        if (stale()) return;
        var el = document.getElementById('exTokDetail');
        if (el) el.innerHTML = explorerDegradedHtml(err);
      });
    }

    function loadTab() {
      var box = document.getElementById('exTokTabBody');
      if (!box) return;
      box.innerHTML = explorerSkeletonHtml(5);
      var page = tabPage;
      var path;
      if (activeTab === 'holders') path = '/index/token/' + enc + '/holder_list';
      else if (activeTab === 'transfers') path = '/index/token/' + enc + '/transfer_list';
      else path = '/index/token/' + enc + '/tx_list';

      scanFetch(path, { page: page, page_size: PAGE_SIZE }).then(function (d) {
        if (stale()) return;
        var list = (d && d.list) || [];
        var total = (d && d.total !== undefined && d.total !== null) ? Number(d.total) : list.length;
        if (!list.length) { box.innerHTML = explorerEmptyHtml('暂无记录'); return; }
        var meta = tokenItem ? metaOf(tokenItem) : {};
        var dec = decimalsOf(meta);
        var html = '';
        if (activeTab === 'holders') {
          var rows = '';
          list.forEach(function (it) {
            var acct = it.rpc_token_holder || {};
            var frozen = it.rpc_token_frozen;
            rows += '<tr>' +
              '<td>' + explorerAddrLinkHtml(it.account, acct.alias) + '</td>' +
              '<td class="num" title="' + explorerEsc(String(it.token_balance)) + '">' + explorerEsc(amountText(it.token_balance, dec)) + '</td>' +
              '<td class="num">' + explorerEsc(amountText(frozen, dec)) + '</td></tr>';
          });
          html = explorerTableHtml(['账户', { label: '余额', num: true }, { label: '冻结', num: true }], rows);
        } else if (activeTab === 'transfers') {
          var rows2 = '';
          list.forEach(function (it) {
            var ts = explorerStampMs(it.tx_stamp_ms);
            var snd = it.rpc_token_transfer_sender || {};
            var rcv = it.rpc_token_transfer_to || {};
            rows2 += '<tr>' +
              '<td>' + explorerTxLinkHtml(it.tx_hash, true) + '</td>' +
              '<td>' + explorerBlockLinkHtml(it.rpc_tx_block_height) + '</td>' +
              '<td>' + explorerEsc(explorerRelTime(ts)) + '<div class="explorer-sub">' + explorerEsc(explorerAbsTime(ts)) + '</div></td>' +
              '<td>' + explorerAddrLinkHtml(it.sender, snd.alias) + '</td>' +
              '<td>' + explorerAddrLinkHtml(it.to, rcv.alias) + '</td>' +
              '<td class="num" title="' + explorerEsc(String(it.amount)) + '">' + explorerEsc(amountText(it.amount, dec)) + '</td>' +
              '<td class="num">' + explorerEsc(explorerFmtNum(it.rpc_tx_gas_fee)) + '</td></tr>';
          });
          html = explorerTableHtml(['交易哈希', '区块', '时间', '发送方', '接收方', { label: '数量', num: true }, { label: 'Gas', num: true }], rows2);
        } else {
          html = explorerTxTableHtml(list);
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

    loadDetail();
    loadTab();
  }

  window.explorerRenderTokenView = function (route, routeSeq) {
    if (route && route.view === 'token') renderDetail(route, routeSeq);
    else renderList(route, routeSeq);
  };
})();