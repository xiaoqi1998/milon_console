// explorer_overview.js — 链上浏览 · 概览页
// 数据源（scan 索引直连）：home_overview / home_tps / block/{h} / tx_list /
// token/overview / sft/overview / validator/overview / did/overview
(function () {
  'use strict';

  var _seq = 0;

  function kvRow(k, v) {
    return '<dt>' + explorerEsc(k) + '</dt><dd>' + v + '</dd>';
  }

  function renderRecentBlocks(seq, routeSeq, totalBlock) {
    var base = Number(totalBlock);
    var heights = [];
    if (isFinite(base) && base > 0) {
      for (var i = 0; i < 5; i++) {
        var h = base - i;
        if (h > 0) heights.push(h);
      }
    }
    var box = document.getElementById('ovBlocks');
    if (!box) return;
    if (!heights.length) {
      box.innerHTML = explorerEmptyHtml('暂无区块数据');
      return;
    }
    Promise.all(heights.map(function (h) {
      return scanFetch('/index/block/' + h).then(function (b) {
        return { height: h, block: b };
      }).catch(function (err) {
        return { height: h, error: err };
      });
    })).then(function (arr) {
      if (seq !== _seq || !explorerIsCurrent(routeSeq)) return;
      var okCount = 0;
      var rows = '';
      arr.forEach(function (r) {
        if (r.error || !r.block) {
          rows += '<tr><td>' + explorerBlockLinkHtml(r.height) + '</td><td colspan="4" class="muted">加载失败：' +
            explorerEsc(r.error && r.error.message ? r.error.message : '未知错误') + '</td></tr>';
          return;
        }
        okCount++;
        var b = r.block;
        var ts = explorerStampMs(b.rpc_block_height && b.rpc_block_height.timestamp);
        var failed = Number(b.failed_tx_count || 0);
        rows += '<tr>' +
          '<td>' + explorerBlockLinkHtml(r.height) + '</td>' +
          '<td>' + explorerEsc(explorerRelTime(ts)) + '<div class="explorer-sub">' + explorerEsc(explorerAbsTime(ts)) + '</div></td>' +
          '<td class="num">' + explorerEsc(explorerFmtNum(b.tx_count)) + '</td>' +
          '<td>' + (failed > 0 ? explorerPill('失败 ' + failed, 'err') : explorerPill('全部成功', 'ok')) + '</td>' +
          '<td class="num">' + explorerEsc(explorerFmtNum(b.gas_used)) + '</td>' +
          '</tr>';
      });
      if (okCount === 0) {
        box.innerHTML = explorerDataBrokenHtml('最近区块加载失败');
        return;
      }
      box.innerHTML = '<div class="explorer-tbl-wrap"><table class="explorer-tbl"><thead><tr>' +
        '<th>高度</th><th>时间</th><th class="num">交易数</th><th>状态</th><th class="num">Gas</th>' +
        '</tr></thead><tbody>' + rows + '</tbody></table></div>';
    });
  }

  function render(route, routeSeq) {
    var seq = ++_seq;
    var root = document.getElementById('explorerView');
    if (!root) return;
    function stale() { return seq !== _seq || !explorerIsCurrent(routeSeq); }

    root.innerHTML =
      explorerPageHeadHtml('链上概览', '数据来自 scan 索引服务（devNet 测试网，只读）。索引有秒级延迟，刚提交的交易可能尚未出现。') +
      '<div id="ovHome">' + explorerSkeletonHtml(2) + '</div>' +
      '<section class="seed-panel"><div class="seed-panel-h"><h3>TPS 趋势</h3><span id="ovTpsBtns" class="explorer-subtabs" style="margin-left:auto"></span></div><div id="ovTps">' + explorerSkeletonHtml(4) + '</div></section>' +
      '<div class="explorer-grid2">' +
        '<section class="seed-panel"><div class="seed-panel-h"><h3>最近区块</h3><span class="explorer-sub" style="margin-left:auto"><a class="explorer-link" href="#explorer/block">按高度查区块 →</a></span></div><div id="ovBlocks">' + explorerSkeletonHtml(3) + '</div></section>' +
        '<section class="seed-panel"><div class="seed-panel-h"><h3>最新交易</h3><span class="explorer-sub" style="margin-left:auto">点哈希看详情</span></div><div id="ovTxs">' + explorerSkeletonHtml(3) + '</div></section>' +
      '</div>' +
      '<div class="explorer-grid2">' +
        '<section class="seed-panel"><div class="seed-panel-h"><h3>代币</h3><span class="explorer-sub" style="margin-left:auto"><a class="explorer-link" href="#explorer/tokens">全部代币 →</a></span></div><div id="ovTokens">' + explorerSkeletonHtml(2) + '</div></section>' +
        '<section class="seed-panel"><div class="seed-panel-h"><h3>SFT</h3><span class="explorer-sub" style="margin-left:auto"><a class="explorer-link" href="#explorer/sfts">全部 SFT →</a></span></div><div id="ovSfts">' + explorerSkeletonHtml(2) + '</div></section>' +
      '</div>' +
      '<section class="seed-panel"><div class="seed-panel-h"><h3>验证者与 DID</h3><span class="explorer-sub" style="margin-left:auto"><a class="explorer-link" href="#explorer/validators">验证者 →</a> · <a class="explorer-link" href="#explorer/did">DID / VC →</a></span></div><div id="ovValDid">' + explorerSkeletonHtml(2) + '</div></section>';

    // ---- 顶部 KPI + 最近区块 ----
    scanFetch('/index/home_overview').then(function (d) {
      if (stale()) return;
      var el = document.getElementById('ovHome');
      if (!el) return;
      d = d || {};
      var maxHeights = (d.max_tps_block_heights || []).map(function (h) { return '#' + h; }).join(' / ');
      var maxSub = (maxHeights ? maxHeights + ' · ' : '') + explorerRelTime(explorerStampMs(d.max_tps_stamp_ms));
      el.innerHTML = explorerKpisHtml([
        { label: '总交易数', value: explorerCompactNum(d.total_tx), title: explorerFmtNum(d.total_tx) },
        { label: '总区块数', value: explorerCompactNum(d.total_block), title: explorerFmtNum(d.total_block) },
        { label: '总账户数', value: explorerCompactNum(d.total_account), title: explorerFmtNum(d.total_account) },
        { label: '当前 TPS', value: explorerFmtNum(d.current_tps) },
        { label: '峰值 TPS', value: explorerFmtNum(d.max_tps), sub: maxSub },
        { label: '24h 新增交易', value: explorerCompactNum(d.add_tx_24h), title: explorerFmtNum(d.add_tx_24h) },
        { label: '24h 新增区块', value: explorerCompactNum(d.add_block_24h), title: explorerFmtNum(d.add_block_24h) },
        { label: '24h 新增账户', value: explorerFmtNum(d.add_account_24h) }
      ]);
      renderRecentBlocks(seq, routeSeq, d.total_block);
    }).catch(function (err) {
      if (stale()) return;
      var el = document.getElementById('ovHome');
      if (el) el.innerHTML = explorerDegradedHtml(err);
      var bx = document.getElementById('ovBlocks');
      if (bx) bx.innerHTML = explorerDegradedHtml(err);
    });

    // ---- TPS 趋势 ----
    loadTps(60);

    function loadTps(min) {
      var btns = document.getElementById('ovTpsBtns');
      if (btns) {
        btns.innerHTML = [[10, '10 分钟'], [60, '1 小时'], [180, '3 小时']].map(function (p) {
          return '<button type="button" class="explorer-subtab' + (p[0] === min ? ' active' : '') + '" data-ov-min="' + p[0] + '">' + p[1] + '</button>';
        }).join('');
        btns.querySelectorAll('[data-ov-min]').forEach(function (b) {
          b.addEventListener('click', function () {
            if (stale()) return;
            loadTps(Number(b.getAttribute('data-ov-min')));
          });
        });
      }
      var box = document.getElementById('ovTps');
      if (!box) return;
      box.innerHTML = explorerSkeletonHtml(4);
      scanFetch('/index/home_tps', { min: min }).then(function (d) {
        if (stale()) return;
        var times = (d && d.time) || [];
        var vals = (d && d.data) || [];
        if (!vals.length) {
          box.innerHTML = explorerEmptyHtml('暂无 TPS 数据');
          return;
        }
        var maxV = 0;
        vals.forEach(function (v) { if (Number(v) > maxV) maxV = Number(v); });
        var lastV = vals[vals.length - 1];
        box.innerHTML = explorerSparklineSvg(vals) +
          '<div class="explorer-chart-legend">' +
          '<span>最近 ' + explorerEsc(min) + ' 分钟</span>' +
          '<span>峰值 ' + explorerEsc(explorerFmtNum(maxV)) + '</span>' +
          '<span>最新 ' + explorerEsc(explorerFmtNum(lastV)) + '</span>' +
          (times.length ? '<span>' + explorerEsc(explorerAbsTime(explorerStampMs(times[0]))) + ' ~ ' + explorerEsc(explorerAbsTime(explorerStampMs(times[times.length - 1]))) + '</span>' : '') +
          '</div>';
      }).catch(function (err) {
        if (stale()) return;
        box.innerHTML = explorerDegradedHtml(err);
      });
    }

    // ---- 最新交易 ----
    scanFetch('/index/tx_list', { page: 1, page_size: 8 }).then(function (d) {
      if (stale()) return;
      var el = document.getElementById('ovTxs');
      if (!el) return;
      var list = (d && d.list) || [];
      if (!list.length) {
        el.innerHTML = explorerEmptyHtml('索引暂未返回交易列表', 'tx_list 接口偶发空列表，可稍后点左下角「刷新」重试');
        return;
      }
      el.innerHTML = explorerTxTableHtml(list);
    }).catch(function (err) {
      if (stale()) return;
      var el = document.getElementById('ovTxs');
      if (el) el.innerHTML = explorerDegradedHtml(err);
    });

    // ---- 代币概览 ----
    scanFetch('/index/token/overview').then(function (d) {
      if (stale()) return;
      var el = document.getElementById('ovTokens');
      if (!el) return;
      d = d || {};
      el.innerHTML = '<dl class="explorer-kv">' +
        kvRow('代币总数', explorerEsc(explorerFmtNum(d.total_tokens))) +
        kvRow('已验证代币', explorerEsc(explorerFmtNum(d.verified_tokens))) +
        kvRow('累计转账', explorerEsc(explorerFmtNum(d.total_transfers))) +
        kvRow('24h 转账', explorerEsc(explorerFmtNum(d.transfer_24h)) + ' ' + explorerDeltaPill(d.transfer_24h_change)) +
        kvRow('前 24h 转账', explorerEsc(explorerFmtNum(d.transfer_prev_24h))) +
        '</dl>';
    }).catch(function (err) {
      if (stale()) return;
      var el = document.getElementById('ovTokens');
      if (el) el.innerHTML = explorerDegradedHtml(err);
    });

    // ---- SFT 概览 ----
    scanFetch('/index/sft/overview').then(function (d) {
      if (stale()) return;
      var el = document.getElementById('ovSfts');
      if (!el) return;
      d = d || {};
      el.innerHTML = '<dl class="explorer-kv">' +
        kvRow('SFT 集合数', explorerEsc(explorerFmtNum(d.total_sfts))) +
        kvRow('Class 总数', explorerEsc(explorerFmtNum(d.total_class))) +
        kvRow('Token 总数', explorerEsc(explorerFmtNum(d.total_tokens))) +
        kvRow('持有人数', explorerEsc(explorerFmtNum(d.total_holders))) +
        kvRow('总转账次数', explorerEsc(explorerFmtNum(d.total_transfers)) + ' / 数量 ' + explorerEsc(explorerFmtNum(d.total_transfer_amounts))) +
        kvRow('总价值', explorerEsc(explorerFmtNum(d.total_value))) +
        '</dl>';
    }).catch(function (err) {
      if (stale()) return;
      var el = document.getElementById('ovSfts');
      if (el) el.innerHTML = explorerDegradedHtml(err);
    });

    // ---- 验证者 + DID ----
    Promise.all([
      scanFetch('/index/validator/overview').catch(function (e) { return { __err: e }; }),
      scanFetch('/index/did/overview').catch(function (e) { return { __err: e }; })
    ]).then(function (res) {
      if (stale()) return;
      var el = document.getElementById('ovValDid');
      if (!el) return;
      var v = res[0] || {};
      var did = res[1] || {};
      var html = '<div class="explorer-grid2">';
      html += '<dl class="explorer-kv">';
      if (v.__err) html += '<div class="explorer-degraded"><div class="explorer-degraded-msg">验证者概览暂不可用：' + explorerEsc(v.__err.message || '') + '</div></div>';
      else {
        html += kvRow('活跃验证者', explorerEsc(explorerFmtNum(v.active_validators))) +
          kvRow('待加入验证者', explorerEsc(explorerFmtNum(v.pending_validators))) +
          kvRow('当前 Epoch', explorerEsc(explorerFmtNum(v.current_epoch))) +
          kvRow('下次轮换', explorerEsc(explorerStampMs(v.rotation_time_ms) ? explorerAbsTime(explorerStampMs(v.rotation_time_ms)) : (v.rotation_time_ms !== undefined ? '剩余 ' + explorerEsc(v.rotation_time_ms) + ' ms' : '—'))) +
          kvRow('总质押', explorerEsc(explorerFmtNum(v.total_staking))) +
          kvRow('质押资产', v.stake_asset ? explorerTokenLinkHtml(null, v.stake_asset) : '—');
      }
      html += '</dl><dl class="explorer-kv">';
      if (did.__err) html += '<div class="explorer-degraded"><div class="explorer-degraded-msg">DID 概览暂不可用：' + explorerEsc(did.__err.message || '') + '</div></div>';
      else {
        html += kvRow('DID 总数', explorerEsc(explorerFmtNum(did.total_dids))) +
          kvRow('已验证总数', explorerEsc(explorerFmtNum(did.verified_totals)));
      }
      html += '</dl></div>';
      el.innerHTML = html;
    });
  }

  // 降级兜底：整块数据都拿不到时的占位（附重试）
  function explorerDataBrokenHtml(msg) {
    return '<div class="explorer-degraded"><div class="explorer-degraded-msg">⚠ ' + explorerEsc(msg) + '</div>' +
      '<button type="button" class="btn btn-sm" data-exp-retry="1">重试</button></div>';
  }

  window.explorerRenderOverview = function (route, routeSeq) {
    render(route, routeSeq);
  };
})();