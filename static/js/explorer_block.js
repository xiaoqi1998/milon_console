// explorer_block.js — 链上浏览 · 区块页
// 数据源（scan 索引直连）：block/{height}、tx_list?block_height=&page=&page_size=
(function () {
  'use strict';

  var _seq = 0;

  function kvRow(k, v) {
    return '<dt>' + explorerEsc(k) + '</dt><dd>' + v + '</dd>';
  }

  function hashCell(h) {
    if (!h) return '—';
    return '<span class="explorer-mono">' + explorerEsc(h) + '</span> ' +
      '<button type="button" class="explorer-copy" data-copy="' + explorerEsc(h) + '">复制</button>';
  }

  function bindHeightForm() {
    var inp = document.getElementById('exBlockHeightInput');
    var btn = document.getElementById('exBlockGoBtn');
    if (!inp || !btn) return;
    function go() {
      var v = String(inp.value || '').replace(/^#/, '').trim();
      if (!/^\d+$/.test(v)) {
        if (typeof showToast === 'function') showToast('请输入数字区块高度', 'warning');
        return;
      }
      explorerGo('#explorer/block/' + v);
    }
    btn.addEventListener('click', go);
    inp.addEventListener('keydown', function (ev) {
      if (ev.key === 'Enter') { ev.preventDefault(); go(); }
    });
  }

  function heightFormHtml(value) {
    return '<div class="explorer-quick-row" style="max-width:420px">' +
      '<input type="text" id="exBlockHeightInput" class="seed-search" placeholder="输入区块高度，如 12345" ' +
      'value="' + explorerEsc(value || '') + '" spellcheck="false" autocomplete="off" />' +
      '<button type="button" class="btn btn-sm" id="exBlockGoBtn">查看</button>' +
      '</div>';
  }

  window.explorerRenderBlock = function (route, routeSeq) {
    var seq = ++_seq;
    var root = document.getElementById('explorerView');
    if (!root) return;
    function stale() { return seq !== _seq || !explorerIsCurrent(routeSeq); }
    var raw = String(route.height || '').replace(/^#/, '').trim();

    if (!raw) {
      root.innerHTML = explorerPageHeadHtml('区块', '按高度查看区块头、交易与执行摘要。') +
        '<div id="exBlockBody">' + explorerSkeletonHtml(4) + '</div>';
      scanFetch('/index/home_overview').then(function (d) {
        if (stale()) return;
        var latest = d && d.total_block;
        if (!latest) {
          document.getElementById('exBlockBody').innerHTML = explorerEmptyHtml('无法获取最新区块高度');
          return;
        }
        renderBlock(String(latest), true);
      }).catch(function (err) {
        if (stale()) return;
        var el = document.getElementById('exBlockBody');
        if (el) el.innerHTML = explorerDegradedHtml(err);
      });
      return;
    }
    if (!/^\d+$/.test(raw)) {
      root.innerHTML = explorerPageHeadHtml('区块', '按高度查看区块头、交易与执行摘要。') +
        '<section class="seed-panel"><div class="seed-panel-h"><h3>查区块</h3></div>' + heightFormHtml('') + '</section>' +
        explorerEmptyHtml('区块高度必须是数字', '收到：' + raw);
      bindHeightForm();
      return;
    }
    renderBlock(raw, false);

    function renderBlock(height, isLatest) {
      var page = 1;
      var pageSize = 20;
      var total = 0;
      var hNum = Number(height);
      var acts = '';
      if (hNum > 1) acts += '<a class="btn btn-sm" href="#explorer/block/' + (hNum - 1) + '">← #' + (hNum - 1) + '</a>';
      acts += '<a class="btn btn-sm" href="#explorer/block/' + (hNum + 1) + '">#' + (hNum + 1) + ' →</a>';
      root.innerHTML =
        explorerPageHeadHtml('区块 #' + height + (isLatest ? '（最新）' : ''), '区块头来自 RPC 区块，统计与交易列表来自 scan 索引。 <span class="ex-ck-badge-host" id="exBlockCheckupBadge"></span>', acts) +
        '<section class="seed-panel"><div class="seed-panel-h"><h3>查区块</h3></div>' + heightFormHtml(height) + '</section>' +
        '<div id="exBlockSummary">' + explorerSkeletonHtml(2) + '</div>' +
        '<section class="seed-panel"><div class="seed-panel-h"><h3>区块头（RPC）</h3>' +
        '<span style="margin-left:auto"><button type="button" class="btn btn-sm" id="exBlockConsoleBtn">控制台查看 RPC 区块</button></span></div>' +
        '<div id="exBlockHeader">' + explorerSkeletonHtml(3) + '</div></section>' +
        '<section class="seed-panel"><div class="seed-panel-h"><h3>区块内交易</h3><span class="explorer-sub" style="margin-left:auto" id="exBlockTxMeta"></span></div>' +
        '<div id="exBlockTxs">' + explorerSkeletonHtml(4) + '</div></section>';
      explorerMountCheckupBadge(document.getElementById('exBlockCheckupBadge'), 'block', String(hNum));
      bindHeightForm();
      var cbtn = document.getElementById('exBlockConsoleBtn');
      if (cbtn) {
        cbtn.addEventListener('click', function () {
          explorerOpenConsole('block', { height: height });
        });
      }

      scanFetch('/index/block/' + height).then(function (b) {
        if (stale()) return;
        b = b || {};
        var hdr = b.rpc_block_height || {};
        var sumEl = document.getElementById('exBlockSummary');
        if (sumEl) {
          sumEl.innerHTML = explorerKpisHtml([
            { label: '交易数', value: explorerFmtNum(b.tx_count) },
            { label: '成功交易', value: explorerFmtNum(b.succeeded_tx_count) },
            { label: '失败交易', value: explorerFmtNum(b.failed_tx_count) },
            { label: '转账数', value: explorerFmtNum(b.transfer_count) },
            { label: 'Gas 使用', value: explorerFmtNum(b.gas_used) }
          ]);
        }
        var hdrEl = document.getElementById('exBlockHeader');
        if (hdrEl) {
          var ts = explorerStampMs(hdr.timestamp);
          hdrEl.innerHTML = '<dl class="explorer-kv">' +
            kvRow('区块高度', explorerEsc(hdr.block_height !== undefined && hdr.block_height !== null ? hdr.block_height : height)) +
            kvRow('时间', explorerEsc(explorerAbsTime(ts)) + ' <span class="muted">(' + explorerEsc(explorerRelTime(ts)) + ')</span>') +
            kvRow('Epoch / Slot', explorerEsc(hdr.epoch !== undefined && hdr.epoch !== null ? hdr.epoch : '—') + ' / ' + explorerEsc(hdr.slot !== undefined && hdr.slot !== null ? hdr.slot : '—')) +
            kvRow('区块哈希', hashCell(hdr.hash)) +
            kvRow('父区块哈希', hashCell(hdr.prev_hash)) +
            kvRow('状态根', hashCell(hdr.state_hash)) +
            kvRow('交易根', hashCell(hdr.tx_root)) +
            '</dl>';
        }
      }).catch(function (err) {
        if (stale()) return;
        var sumEl = document.getElementById('exBlockSummary');
        if (sumEl) sumEl.innerHTML = explorerDegradedHtml(err);
        var hdrEl = document.getElementById('exBlockHeader');
        if (hdrEl) hdrEl.innerHTML = explorerEmptyHtml('区块头暂不可用');
      });

      function loadTxs() {
        var box = document.getElementById('exBlockTxs');
        if (!box) return;
        box.innerHTML = explorerSkeletonHtml(4);
        var meta = document.getElementById('exBlockTxMeta');
        if (meta) meta.textContent = '';
        scanFetch('/index/tx_list', { block_height: height, page: page, page_size: pageSize }).then(function (d) {
          if (stale()) return;
          var list = (d && d.list) || [];
          total = (d && d.total !== undefined && d.total !== null) ? Number(d.total) : list.length;
          if (!list.length) {
            box.innerHTML = explorerEmptyHtml(total > 0 ? '本页暂无交易' : '该区块暂无交易',
              total > 0 ? '可回到上一页' : '区块可能只有系统交易，或索引同步有延迟');
            if (meta) meta.textContent = '共 ' + explorerFmtNum(total) + ' 条';
            return;
          }
          if (meta) meta.textContent = '共 ' + explorerFmtNum(total) + ' 条';
          box.innerHTML = explorerTxTableHtml(list) + explorerPagerHtml(total, page, pageSize);
          explorerBindPager(box, function (dir) {
            if (stale()) return;
            var pages = Math.max(1, Math.ceil(total / pageSize));
            var np = dir === 'next' ? page + 1 : page - 1;
            if (np < 1 || np > pages) return;
            page = np;
            loadTxs();
          });
        }).catch(function (err) {
          if (stale()) return;
          box.innerHTML = explorerDegradedHtml(err);
        });
      }
      loadTxs();
    }
  };
})();