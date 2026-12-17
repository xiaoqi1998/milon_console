// explorer_sft.js — 链上浏览 · SFT 列表 / 集合详情 / Slot 与 Token 子页
// 数据源（scan 索引直连）：sft_list?sft=、sft/{s}/slot_list|holder_list|holder_stats|activity_list|token_list、
// sft/{s}/slot/{n}/holder_list|token_list、sft/{s}/token/{id}/holder_list|activity_list
(function () {
  'use strict';

  var _seq = 0;

  function metaOf(it) {
    return (it && it.rpc_sft_metadata) || {};
  }

  function sftTimeCell(ms) {
    var t = explorerStampMs(ms);
    return explorerEsc(explorerRelTime(t)) + '<div class="explorer-sub">' + explorerEsc(explorerAbsTime(t)) + '</div>';
  }

  // 授权 / 持有人这类“账号或地址”字段：兼容对象 {address, alias} 与纯字符串
  function partyHtml(v) {
    if (!v) return '<span class="muted">—</span>';
    if (typeof v === 'string') return explorerAddrLinkHtml(v, null);
    if (v.address) return explorerAddrLinkHtml(v.address, v.alias || null);
    return '<span class="muted">—</span>';
  }

  function sftPartyHtml(tokenId, addr, rpcAcct) {
    var parts = [];
    if (tokenId !== undefined && tokenId !== null && Number(tokenId) > 0) {
      parts.push('<span class="explorer-sub">Token #' + explorerEsc(tokenId) + '</span>');
    }
    if (addr) {
      var alias = (rpcAcct && rpcAcct.alias) ? rpcAcct.alias : null;
      parts.push(explorerAddrLinkHtml(addr, alias));
    }
    return parts.length ? parts.join(' ') : '<span class="muted">—</span>';
  }

  // ---------- 列表 ----------
  function renderList(route, routeSeq) {
    var seq = ++_seq;
    var root = document.getElementById('explorerView');
    if (!root) return;
    function stale() { return seq !== _seq || !explorerIsCurrent(routeSeq); }
    var PAGE_SIZE = 20;
    var page = 1;

    root.innerHTML = explorerPageHeadHtml('SFT', 'scan 索引中的全部 SFT 集合：Slot、Token、持有人与转账统计。') +
      '<div class="explorer-toolbar-row">' +
      '<input type="text" id="exSftAddrInput" class="seed-search" placeholder="按 SFT 地址直达详情" spellcheck="false" autocomplete="off" />' +
      '<button type="button" class="btn btn-sm" id="exSftAddrBtn">查看 SFT</button>' +
      '</div>' +
      '<div id="exSftList">' + explorerSkeletonHtml(6) + '</div>';

    var addrInput = document.getElementById('exSftAddrInput');
    var addrBtn = document.getElementById('exSftAddrBtn');
    function goSft() {
      var v = String(addrInput && addrInput.value || '').trim();
      if (!v) {
        if (typeof showToast === 'function') showToast('请输入 SFT 地址', 'warning');
        return;
      }
      explorerGo('#explorer/sft/' + encodeURIComponent(v));
    }
    if (addrBtn) addrBtn.addEventListener('click', goSft);
    if (addrInput) addrInput.addEventListener('keydown', function (ev) { if (ev.key === 'Enter') { ev.preventDefault(); goSft(); } });

    function load() {
      var box = document.getElementById('exSftList');
      if (!box) return;
      box.innerHTML = explorerSkeletonHtml(6);
      scanFetch('/index/sft_list', { page: page, page_size: PAGE_SIZE }).then(function (d) {
        if (stale()) return;
        var list = (d && d.list) || [];
        var total = (d && d.total !== undefined && d.total !== null) ? Number(d.total) : list.length;
        if (!list.length) { box.innerHTML = explorerEmptyHtml('暂无 SFT'); return; }
        var rows = '';
        list.forEach(function (it) {
          var meta = metaOf(it);
          rows += '<tr>' +
            '<td>' + explorerSftLinkHtml(meta, it.sft) +
            '<div class="explorer-sub"><span class="explorer-mono">' + explorerEsc(explorerAddrShort(it.sft)) + '</span> ' +
            '<button type="button" class="explorer-copy" data-copy="' + explorerEsc(it.sft) + '">复制</button></div></td>' +
            '<td>' + partyHtml(it.rpc_sft_owner || it.owner) + '</td>' +
            '<td class="num">' + explorerEsc(explorerFmtNum(it.holders)) + '</td>' +
            '<td class="num">' + explorerEsc(explorerFmtNum(it.slots)) + '</td>' +
            '<td class="num">' + explorerEsc(explorerFmtNum(it.token_count)) + '</td>' +
            '<td class="num">' + explorerEsc(explorerFmtNum(it.total_value)) + '</td>' +
            '<td class="num">' + explorerEsc(explorerFmtNum(it.transfers)) + '</td>' +
            '<td>' + sftTimeCell(it.created_stamp_ms) + '</td>' +
            '</tr>';
        });
        box.innerHTML = explorerTableHtml([
          'SFT', '创建者', { label: '持有人', num: true }, { label: 'Slots', num: true },
          { label: 'Token 数', num: true }, { label: '总价值', num: true }, { label: '转账次数', num: true }, '创建时间'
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

  // ---------- 集合详情 ----------
  function renderDetail(route, routeSeq) {
    var seq = ++_seq;
    var root = document.getElementById('explorerView');
    if (!root) return;
    function stale() { return seq !== _seq || !explorerIsCurrent(routeSeq); }
    var sft = String(route.sft || '').trim();
    if (!sft) { explorerGo('#explorer/sfts'); return; }
    var enc = encodeURIComponent(sft);
    var activeTab = 'slots';
    var tabPage = 1;
    var PAGE_SIZE = 15;
    var statSeq = 0;

    root.innerHTML =
      '<div id="exSftTop">' + explorerPageHeadHtml('SFT', '<span class="explorer-mono">' + explorerEsc(sft) + '</span> ' +
        '<button type="button" class="explorer-copy" data-copy="' + explorerEsc(sft) + '">复制</button>' +
        ' <span class="ex-ck-badge-host" id="exSftCheckupBadge"></span>',
        '<a class="btn btn-sm" href="#explorer/sfts">全部 SFT</a>') + '</div>' +
      '<div id="exSftDetail">' + explorerSkeletonHtml(3) + '</div>' +
      '<section class="seed-panel">' +
      '<div class="explorer-subtabs" id="exSftTabs">' +
      '<button type="button" class="explorer-subtab active" data-sft-tab="slots">Slots</button>' +
      '<button type="button" class="explorer-subtab" data-sft-tab="holders">持有人</button>' +
      '<button type="button" class="explorer-subtab" data-sft-tab="stats">持仓分布</button>' +
      '<button type="button" class="explorer-subtab" data-sft-tab="activity">活动</button>' +
      '<button type="button" class="explorer-subtab" data-sft-tab="tokens">Token</button>' +
      '</div><div id="exSftTabBody">' + explorerSkeletonHtml(5) + '</div></section>';
    explorerMountCheckupBadge(document.getElementById('exSftCheckupBadge'), 'sft', sft);

    document.getElementById('exSftTabs').addEventListener('click', function (ev) {
      var b = ev.target && ev.target.closest ? ev.target.closest('[data-sft-tab]') : null;
      if (!b || stale()) return;
      var k = b.getAttribute('data-sft-tab');
      if (k === activeTab) return;
      activeTab = k;
      tabPage = 1;
      document.querySelectorAll('#exSftTabs [data-sft-tab]').forEach(function (x) {
        x.classList.toggle('active', x.getAttribute('data-sft-tab') === activeTab);
      });
      loadTab();
    });

    function loadDetail() {
      scanFetch('/index/sft_list', { sft: sft }).then(function (d) {
        if (stale()) return;
        var list = (d && d.list) || [];
        if (!list.length) {
          document.getElementById('exSftDetail').innerHTML = explorerEmptyHtml('未找到该 SFT', 'SFT 地址：' + sft);
          return;
        }
        var it = list[0];
        var meta = metaOf(it);
        var title = explorerSftMetaTitle(meta, sft);
        var ownerAcct = it.rpc_sft_owner || {};
        var ownerAddr = ownerAcct.address || it.owner || '';
        document.getElementById('exSftTop').innerHTML = explorerPageHeadHtml(
          'SFT · ' + title,
          '<span class="explorer-mono">' + explorerEsc(sft) + '</span> ' +
          '<button type="button" class="explorer-copy" data-copy="' + explorerEsc(sft) + '">复制</button>' +
          (ownerAddr ? ' · 创建者 ' + explorerAddrLinkHtml(ownerAddr, ownerAcct.alias) : '') +
          ' <span class="ex-ck-badge-host" id="exSftCheckupBadge"></span>',
          '<a class="btn btn-sm" href="#explorer/sfts">全部 SFT</a>'
        );
        explorerMountCheckupBadge(document.getElementById('exSftCheckupBadge'), 'sft', sft);
        var royalty = it.rpc_sft_royalty;
        var royText = (royalty && royalty.bps !== undefined && royalty.bps !== null) ? (Number(royalty.bps) / 100).toFixed(2) + '%' : '—';
        var html = explorerKpisHtml([
          { label: '持有人数', value: explorerFmtNum(it.holders) },
          { label: 'Slots', value: explorerFmtNum(it.slots) },
          { label: 'Token 数', value: explorerFmtNum(it.token_count) },
          { label: '总价值', value: explorerFmtNum(it.total_value) },
          { label: '转账次数', value: explorerFmtNum(it.transfers) },
          { label: '累计转账量', value: explorerFmtNum(it.total_transfer_amounts) }
        ]);
        html += '<dl class="explorer-kv">' +
          '<dt>名称 / 符号</dt><dd>' + explorerEsc((meta.name || '—') + ' / ' + (meta.symbol || '—')) + '</dd>' +
          '<dt>属性</dt><dd>' + explorerEsc(meta.attribute || '—') + '</dd>' +
          '<dt>创建时间</dt><dd>' + explorerEsc(explorerAbsTime(explorerStampMs(it.created_stamp_ms))) + ' <span class="muted">(' + explorerEsc(explorerRelTime(explorerStampMs(it.created_stamp_ms))) + ')</span></dd>' +
          '<dt>版税</dt><dd>' + explorerEsc(royText) + (royalty && royalty.recipient ? ' → ' + partyHtml(royalty.recipient) : '') + '</dd>' +
          '<dt>Mint 权限</dt><dd>' + partyHtml(it.rpc_sft_mint_authority) + '</dd>' +
          '<dt>Update 权限</dt><dd>' + partyHtml(it.rpc_sft_update_authority) + '</dd>' +
          '<dt>Freeze 权限</dt><dd>' + partyHtml(it.rpc_sft_freeze_authority) + '</dd>' +
          '</dl>';
        document.getElementById('exSftDetail').innerHTML = '<section class="seed-panel">' + html + '</section>';
      }).catch(function (err) {
        if (stale()) return;
        var el = document.getElementById('exSftDetail');
        if (el) el.innerHTML = explorerDegradedHtml(err);
      });
    }

    function renderStatsBody(box, stats) {
      var buckets = [
        ['one', '1 个'], ['two_to_three', '2–3 个'], ['four_to_ten', '4–10 个'],
        ['eleven_to_fifty', '11–50 个'], ['fifty_one_to_hundred', '51–100 个'], ['over_hundred', '100 个以上']
      ];
      var total = 0;
      buckets.forEach(function (b) { total += Number(stats[b[0]] || 0); });
      var rows = '';
      buckets.forEach(function (b) {
        var n = Number(stats[b[0]] || 0);
        var pct = total > 0 ? Math.round(n / total * 1000) / 10 : 0;
        rows += '<tr><td>' + b[1] + '</td><td class="num">' + explorerEsc(explorerFmtNum(n)) + '</td>' +
          '<td><div class="explorer-bar"><i style="width:' + pct + '%"></i></div></td>' +
          '<td class="num">' + pct + '%</td></tr>';
      });
      box.innerHTML = explorerTableHtml(['持有档位（按持有 Token 数）', { label: '持有人数', num: true }, '占比', { label: '%', num: true }], rows);
    }

    function loadTab() {
      var box = document.getElementById('exSftTabBody');
      if (!box) return;
      var myStat = ++statSeq;
      box.innerHTML = explorerSkeletonHtml(5);
      if (activeTab === 'stats') {
        scanFetch('/index/sft/' + enc + '/holder_stats').then(function (st) {
          if (stale() || myStat !== statSeq) return;
          if (!st) { box.innerHTML = explorerEmptyHtml('暂无分布数据'); return; }
          renderStatsBody(box, st);
        }).catch(function (err) {
          if (stale() || myStat !== statSeq) return;
          box.innerHTML = explorerDegradedHtml(err);
        });
        return;
      }
      var page = tabPage;
      var path;
      if (activeTab === 'slots') path = '/index/sft/' + enc + '/slot_list';
      else if (activeTab === 'holders') path = '/index/sft/' + enc + '/holder_list';
      else if (activeTab === 'activity') path = '/index/sft/' + enc + '/activity_list';
      else path = '/index/sft/' + enc + '/token_list';

      scanFetch(path, { page: page, page_size: PAGE_SIZE }).then(function (d) {
        if (stale() || myStat !== statSeq) return;
        var list = (d && d.list) || [];
        var total = (d && d.total !== undefined && d.total !== null) ? Number(d.total) : list.length;
        if (!list.length) { box.innerHTML = explorerEmptyHtml('暂无记录'); return; }
        var html = '';
        if (activeTab === 'slots') {
          var rows = '';
          list.forEach(function (sl) {
            var sm = sl.rpc_sft_slot_metadata || {};
            var slotLink = '<a class="explorer-link" href="#explorer/sft/' + enc + '/slot/' + encodeURIComponent(sl.slot_id) + '">Slot #' + explorerEsc(sl.slot_id) + '</a>';
            rows += '<tr>' +
              '<td>' + slotLink + '</td>' +
              '<td>' + (sm.name ? explorerEsc(sm.name) : '<span class="muted">—</span>') +
              (sm.attribute ? '<div class="explorer-sub">' + explorerEsc(sm.attribute) + '</div>' : '') + '</td>' +
              '<td>' + explorerBoolPill(!!sl.rpc_sft_slot_transferable, '可转让', '不可转让') + '</td>' +
              '<td class="num">' + explorerEsc(explorerFmtNum(sl.holders)) + '</td>' +
              '<td class="num">' + explorerEsc(explorerFmtNum(sl.token_count)) + '</td>' +
              '<td class="num">' + explorerEsc(explorerFmtNum(sl.total_value)) + '</td>' +
              '<td>' + sftTimeCell(sl.created_stamp_ms) + '</td></tr>';
          });
          html = explorerTableHtml(['Slot', '名称 / 属性', '转让', { label: '持有人', num: true }, { label: 'Token 数', num: true }, { label: '总价值', num: true }, '创建时间'], rows);
        } else if (activeTab === 'holders') {
          var rows2 = '';
          list.forEach(function (hd) {
            var acct = hd.rpc_sft_holder || {};
            rows2 += '<tr>' +
              '<td>' + explorerAddrLinkHtml(hd.holder, acct.alias) + '</td>' +
              '<td class="num">' + explorerEsc(explorerFmtNum(hd.slots)) + '</td>' +
              '<td class="num">' + explorerEsc(explorerFmtNum(hd.token_count)) + '</td>' +
              '<td class="num">' + explorerEsc(explorerFmtNum(hd.total_value)) + '</td>' +
              '<td class="num">' + explorerEsc(hd.percentage !== undefined && hd.percentage !== null ? hd.percentage : '—') + '</td></tr>';
          });
          html = explorerTableHtml(['持有人', { label: 'Slots', num: true }, { label: 'Token 数', num: true }, { label: '总价值', num: true }, { label: '占比', num: true }], rows2);
        } else if (activeTab === 'activity') {
          var rows3 = '';
          list.forEach(function (ac) {
            var ts = explorerStampMs(ac.tx_stamp_ms);
            var kind = explorerPill(String(ac.kind || '—'), 'info') +
              (ac.transfer_kind ? ' <span class="explorer-sub">' + explorerEsc(ac.transfer_kind) + '</span>' : '');
            rows3 += '<tr>' +
              '<td>' + kind + '</td>' +
              '<td>' + explorerTxLinkHtml(ac.tx_hash, true) + '</td>' +
              '<td>' + explorerBlockLinkHtml(ac.block_height) + '</td>' +
              '<td>' + explorerEsc(explorerRelTime(ts)) + '<div class="explorer-sub">' + explorerEsc(explorerAbsTime(ts)) + '</div></td>' +
              '<td>' + sftPartyHtml(ac.from_token_id, ac.from, ac.rpc_sft_activity_from) + '</td>' +
              '<td>' + sftPartyHtml(ac.to_token_id, ac.to, ac.rpc_sft_activity_to) + '</td>' +
              '<td class="num">' + explorerEsc(explorerFmtNum(ac.amount)) + '</td></tr>';
          });
          html = explorerTableHtml(['类型', '交易', '区块', '时间', '从', '到', { label: '数量', num: true }], rows3);
        } else {
          var rows4 = '';
          list.forEach(function (tk) {
            var tm = tk.rpc_sft_token_metadata || {};
            var tokenLink = '<a class="explorer-link" href="#explorer/sft/' + enc + '/token/' + encodeURIComponent(tk.token_id) + '">Token #' + explorerEsc(tk.token_id) + '</a>';
            var slotLink2 = tk.slot_id !== undefined && tk.slot_id !== null && tk.slot_id !== ''
              ? '<a class="explorer-link" href="#explorer/sft/' + enc + '/slot/' + encodeURIComponent(tk.slot_id) + '">Slot #' + explorerEsc(tk.slot_id) + '</a>'
              : '<span class="muted">—</span>';
            rows4 += '<tr>' +
              '<td>' + tokenLink + '</td>' +
              '<td>' + slotLink2 + '</td>' +
              '<td>' + (tm.name ? explorerEsc(tm.name) : '<span class="muted">—</span>') + '</td>' +
              '<td class="num">' + explorerEsc(explorerFmtNum(tk.holders)) + '</td>' +
              '<td class="num">' + explorerEsc(explorerFmtNum(tk.total_value)) + '</td></tr>';
          });
          html = explorerTableHtml(['Token', 'Slot', '名称', { label: '持有人', num: true }, { label: '总价值', num: true }], rows4);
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
        if (stale() || myStat !== statSeq) return;
        box.innerHTML = explorerDegradedHtml(err);
      });
    }

    loadDetail();
    loadTab();
  }

  // ---------- Slot / Token 子页 ----------
  function renderSub(route, routeSeq) {
    var seq = ++_seq;
    var root = document.getElementById('explorerView');
    if (!root) return;
    function stale() { return seq !== _seq || !explorerIsCurrent(routeSeq); }
    var sft = String(route.sft || '').trim();
    var enc = encodeURIComponent(sft);
    var subId = String(route.subId || '').trim();
    var isSlot = route.sub === 'slot';
    var isToken = route.sub === 'token';
    if (!sft || (!isSlot && !isToken) || !subId) { explorerGo('#explorer/sft/' + enc); return; }
    var activeTab = isSlot ? 'tokens' : 'holders';
    var tabPage = 1;
    var PAGE_SIZE = 15;
    var backHref = '#explorer/sft/' + enc;

    var tabsHtml = isSlot
      ? '<button type="button" class="explorer-subtab active" data-sftsub-tab="tokens">Slot 内 Token</button>' +
        '<button type="button" class="explorer-subtab" data-sftsub-tab="holders">Slot 持有人</button>'
      : '<button type="button" class="explorer-subtab active" data-sftsub-tab="holders">持有人</button>' +
        '<button type="button" class="explorer-subtab" data-sftsub-tab="activity">活动</button>';

    root.innerHTML =
      '<div id="exSftSubTop">' + explorerPageHeadHtml(
        (isSlot ? 'Slot #' : 'Token #') + subId,
        'SFT <a class="explorer-link" href="' + backHref + '">' + explorerEsc(explorerAddrShort(sft)) + '</a>',
        '<a class="btn btn-sm" href="' + backHref + '">← 返回 SFT 详情</a>'
      ) + '</div>' +
      '<div id="exSftSubDetail">' + (isSlot ? explorerSkeletonHtml(2) : '') + '</div>' +
      '<section class="seed-panel"><div class="explorer-subtabs" id="exSftSubTabs">' + tabsHtml + '</div>' +
      '<div id="exSftSubBody">' + explorerSkeletonHtml(5) + '</div></section>';

    document.getElementById('exSftSubTabs').addEventListener('click', function (ev) {
      var b = ev.target && ev.target.closest ? ev.target.closest('[data-sftsub-tab]') : null;
      if (!b || stale()) return;
      var k = b.getAttribute('data-sftsub-tab');
      if (k === activeTab) return;
      activeTab = k;
      tabPage = 1;
      document.querySelectorAll('#exSftSubTabs [data-sftsub-tab]').forEach(function (x) {
        x.classList.toggle('active', x.getAttribute('data-sftsub-tab') === activeTab);
      });
      loadTab();
    });

    // Slot 信息：在 slot_list 里找对应 slot_id（单集合 slot 通常不超过一页）
    if (isSlot) {
      scanFetch('/index/sft/' + enc + '/slot_list', { page: 1, page_size: 100 }).then(function (d) {
        if (stale()) return;
        var list = (d && d.list) || [];
        var sl = null;
        list.forEach(function (x) { if (String(x.slot_id) === subId) sl = x; });
        var el = document.getElementById('exSftSubDetail');
        if (!el) return;
        if (!sl) { el.innerHTML = ''; return; }
        var sm = sl.rpc_sft_slot_metadata || {};
        document.getElementById('exSftSubTop').innerHTML = explorerPageHeadHtml(
          'Slot #' + sl.slot_id + (sm.name ? ' · ' + sm.name : ''),
          'SFT <a class="explorer-link" href="' + backHref + '">' + explorerEsc(explorerAddrShort(sft)) + '</a>',
          '<a class="btn btn-sm" href="' + backHref + '">← 返回 SFT 详情</a>'
        );
        el.innerHTML = '<section class="seed-panel">' +
          explorerKpisHtml([
            { label: '持有人', value: explorerFmtNum(sl.holders) },
            { label: 'Token 数', value: explorerFmtNum(sl.token_count) },
            { label: '总价值', value: explorerFmtNum(sl.total_value) },
            { label: '可转让', value: sl.rpc_sft_slot_transferable ? '是' : '否' }
          ]) +
          '<dl class="explorer-kv">' +
          '<dt>Slot 名称</dt><dd>' + explorerEsc(sm.name || '—') + '</dd>' +
          '<dt>属性</dt><dd>' + explorerEsc(sm.attribute || '—') + '</dd>' +
          '<dt>创建时间</dt><dd>' + explorerEsc(explorerAbsTime(explorerStampMs(sl.created_stamp_ms))) + ' <span class="muted">(' + explorerEsc(explorerRelTime(explorerStampMs(sl.created_stamp_ms))) + ')</span></dd>' +
          '</dl></section>';
      }).catch(function (err) {
        if (stale()) return;
        var el = document.getElementById('exSftSubDetail');
        if (el) el.innerHTML = explorerDegradedHtml(err);
      });
    }

    function loadTab() {
      var box = document.getElementById('exSftSubBody');
      if (!box) return;
      box.innerHTML = explorerSkeletonHtml(5);
      var page = tabPage;
      var path;
      if (isSlot) path = activeTab === 'tokens'
        ? '/index/sft/' + enc + '/slot/' + encodeURIComponent(subId) + '/token_list'
        : '/index/sft/' + enc + '/slot/' + encodeURIComponent(subId) + '/holder_list';
      else path = activeTab === 'holders'
        ? '/index/sft/' + enc + '/token/' + encodeURIComponent(subId) + '/holder_list'
        : '/index/sft/' + enc + '/token/' + encodeURIComponent(subId) + '/activity_list';

      scanFetch(path, { page: page, page_size: PAGE_SIZE }).then(function (d) {
        if (stale()) return;
        var list = (d && d.list) || [];
        var total = (d && d.total !== undefined && d.total !== null) ? Number(d.total) : list.length;
        if (!list.length) { box.innerHTML = explorerEmptyHtml('暂无记录'); return; }
        var html = '';
        if (isSlot && activeTab === 'tokens') {
          var rows = '';
          list.forEach(function (tk) {
            var tm = tk.rpc_sft_token_metadata || {};
            rows += '<tr>' +
              '<td><a class="explorer-link" href="#explorer/sft/' + enc + '/token/' + encodeURIComponent(tk.token_id) + '">Token #' + explorerEsc(tk.token_id) + '</a></td>' +
              '<td>' + (tm.name ? explorerEsc(tm.name) : '<span class="muted">—</span>') + '</td>' +
              '<td class="num">' + explorerEsc(explorerFmtNum(tk.holders)) + '</td>' +
              '<td class="num">' + explorerEsc(explorerFmtNum(tk.total_value)) + '</td></tr>';
          });
          html = explorerTableHtml(['Token', '名称', { label: '持有人', num: true }, { label: '总价值', num: true }], rows);
        } else if (isSlot && activeTab === 'holders') {
          var rows2 = '';
          list.forEach(function (hd) {
            var acct = hd.rpc_sft_slot_holder || {};
            rows2 += '<tr>' +
              '<td>' + explorerAddrLinkHtml(hd.holder, acct.alias) + '</td>' +
              '<td class="num">' + explorerEsc(explorerFmtNum(hd.token_count)) + '</td>' +
              '<td class="num">' + explorerEsc(explorerFmtNum(hd.total_value)) + '</td></tr>';
          });
          html = explorerTableHtml(['持有人', { label: 'Token 数', num: true }, { label: '总价值', num: true }], rows2);
        } else if (!isSlot && activeTab === 'holders') {
          var rows3 = '';
          list.forEach(function (hd) {
            var acct = hd.rpc_sft_token_holder || {};
            rows3 += '<tr>' +
              '<td>' + (hd.slot_id !== undefined && hd.slot_id !== null
                ? '<a class="explorer-link" href="#explorer/sft/' + enc + '/slot/' + encodeURIComponent(hd.slot_id) + '">Slot #' + explorerEsc(hd.slot_id) + '</a>'
                : '<span class="muted">—</span>') + '</td>' +
              '<td>' + explorerAddrLinkHtml(hd.holder, acct.alias) + '</td>' +
              '<td class="num">' + explorerEsc(explorerFmtNum(hd.amount)) + '</td>' +
              '<td class="num">' + explorerEsc(hd.percentage !== undefined && hd.percentage !== null ? hd.percentage : '—') + '</td></tr>';
          });
          html = explorerTableHtml(['Slot', '持有人', { label: '数量', num: true }, { label: '占比', num: true }], rows3);
        } else {
          var rows4 = '';
          list.forEach(function (ac) {
            var ts = explorerStampMs(ac.tx_stamp_ms);
            var kind = explorerPill(String(ac.kind || '—'), 'info') +
              (ac.transfer_kind ? ' <span class="explorer-sub">' + explorerEsc(ac.transfer_kind) + '</span>' : '');
            rows4 += '<tr>' +
              '<td>' + kind + '</td>' +
              '<td>' + explorerTxLinkHtml(ac.tx_hash, true) + '</td>' +
              '<td>' + explorerBlockLinkHtml(ac.block_height) + '</td>' +
              '<td>' + explorerEsc(explorerRelTime(ts)) + '<div class="explorer-sub">' + explorerEsc(explorerAbsTime(ts)) + '</div></td>' +
              '<td>' + sftPartyHtml(ac.from_token_id, ac.from, ac.rpc_sft_activity_from) + '</td>' +
              '<td>' + sftPartyHtml(ac.to_token_id, ac.to, ac.rpc_sft_activity_to) + '</td>' +
              '<td class="num">' + explorerEsc(explorerFmtNum(ac.amount)) + '</td></tr>';
          });
          html = explorerTableHtml(['类型', '交易', '区块', '时间', '从', '到', { label: '数量', num: true }], rows4);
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
  }

  window.explorerRenderSftView = function (route, routeSeq) {
    if (!route) { renderList(route, routeSeq); return; }
    if (route.view === 'sft' && route.sub && route.subId) renderSub(route, routeSeq);
    else if (route.view === 'sft' && route.sft) renderDetail(route, routeSeq);
    else renderList(route, routeSeq);
  };
})();