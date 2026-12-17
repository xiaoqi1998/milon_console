// explorer_shell.js — 「链上浏览」壳层：scan 索引直连层、hash 路由、共享组件与交易抽屉。
// 约束：本页所有 scan 数据由浏览器直接请求 https://scan.milonlabs.com/scan-api（不经本地 API），
// 不走 apiFetch（避免带 X-Milon-Network 头触发非简单请求）；交易抽屉才会用本地 /api/transactions。
// 纯函数集中在文件前半段，tools/static_tests/test_explorer_shell.js 会在 node 里直接 eval 断言。
(function () {
  'use strict';

  var EXPLORER_SCAN_BASE = 'https://scan.milonlabs.com/scan-api';

  var explorerState = {
    inited: false,
    seq: 0,
    route: null,
    lastDataAt: 0,
    txSeq: 0,
    netChecked: false
  };
  var explorerCache = {};

  // ---------------- 转义 / 纯格式化函数 ----------------

  function explorerEsc(s) {
    if (s === null || s === undefined) return '';
    return String(s)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;')
      .replace(/'/g, '&#39;');
  }

  // explorerParseJson：文本级大整数保护。scan 返回的 rpc_token_supply / rpc_sft_royalty 等
  // 大整数会超过 JS Number 安全整数（2^53-1，约 9e15），直接 JSON.parse 会静默丢精度。
  // 这里扫描字符串之外的数字 token，整数字面量位数 > 15 时转成 JSON 字符串再 parse，
  // 调用方用 explorerFmtAmount 按 decimals 精确格式化。
  function explorerParseJson(text) {
    if (typeof text !== 'string') text = String(text);
    var out = '';
    var i = 0;
    var n = text.length;
    function isDigit(ch) { return ch >= '0' && ch <= '9'; }
    while (i < n) {
      var ch = text.charAt(i);
      if (ch === '"') {
        var j = i + 1;
        while (j < n) {
          var c = text.charAt(j);
          if (c === '\\') { j += 2; continue; }
          if (c === '"') { j++; break; }
          j++;
        }
        out += text.slice(i, j);
        i = j;
        continue;
      }
      if (ch === '-' || isDigit(ch)) {
        var start = i;
        var k = i;
        if (text.charAt(k) === '-') k++;
        while (k < n && isDigit(text.charAt(k))) k++;
        var isInt = true;
        if (text.charAt(k) === '.') {
          isInt = false;
          k++;
          while (k < n && isDigit(text.charAt(k))) k++;
        }
        if (text.charAt(k) === 'e' || text.charAt(k) === 'E') {
          isInt = false;
          k++;
          if (text.charAt(k) === '+' || text.charAt(k) === '-') k++;
          while (k < n && isDigit(text.charAt(k))) k++;
        }
        var numStr = text.slice(start, k);
        var digits = numStr.charAt(0) === '-' ? numStr.slice(1) : numStr;
        if (isInt && digits.length > 15) {
          out += '"' + numStr + '"';
        } else {
          out += numStr;
        }
        i = k;
        continue;
      }
      out += ch;
      i++;
    }
    return JSON.parse(out);
  }

  // explorerFmtNum：千分位（支持字符串大整数；不转 Number，避免精度丢失）
  function explorerFmtNum(v) {
    if (v === null || v === undefined || v === '') return '—';
    var s = String(v).trim();
    if (!/^-?\d+(\.\d+)?$/.test(s)) return s;
    var neg = s.charAt(0) === '-';
    if (neg) s = s.slice(1);
    var parts = s.split('.');
    parts[0] = parts[0].replace(/\B(?=(\d{3})+(?!\d))/g, ',');
    return (neg ? '-' : '') + parts.join('.');
  }

  // explorerCompactNum：KPI 数字缩写（K/M/B/T）
  function explorerCompactNum(v) {
    if (v === null || v === undefined || v === '') return '—';
    var n = Number(v);
    if (!isFinite(n)) return String(v);
    var neg = n < 0;
    n = Math.abs(n);
    var units = [[1e12, 'T'], [1e9, 'B'], [1e6, 'M'], [1e3, 'K']];
    for (var i = 0; i < units.length; i++) {
      if (n >= units[i][0]) {
        var x = (n / units[i][0]).toFixed(2);
        x = x.replace(/\.?0+$/, '');
        return (neg ? '-' : '') + x + units[i][1];
      }
    }
    return explorerFmtNum(String(v));
  }

  // explorerFmtAmount：原始最小单位整数 + decimals → 人类可读（BigInt 精确，最多保留 4 位小数，截断不四舍五入）
  function explorerFmtAmount(raw, decimals) {
    if (raw === null || raw === undefined || raw === '') return null;
    if (decimals === null || decimals === undefined || decimals === '' || isNaN(Number(decimals))) return null;
    var s = String(raw).trim();
    if (!/^-?\d+$/.test(s)) return null;
    try {
      var neg = s.charAt(0) === '-';
      if (neg) s = s.slice(1);
      var d = Math.max(0, Math.min(36, Math.floor(Number(decimals))));
      var bi = BigInt(s);
      var base = BigInt(10) ** BigInt(d);
      var whole = bi / base;
      var frac = bi % base;
      var wholeStr = whole.toString().replace(/\B(?=(\d{3})+(?!\d))/g, ',');
      if (d === 0) return (neg ? '-' : '') + wholeStr;
      var fracStr = frac.toString().padStart(d, '0').slice(0, Math.min(d, 4));
      fracStr = fracStr.replace(/0+$/, '');
      return (neg ? '-' : '') + wholeStr + (fracStr ? '.' + fracStr : '');
    } catch (e) {
      return null;
    }
  }

  // 时间戳统一成毫秒：部分接口给秒，部分给毫秒
  function explorerStampMs(v) {
    var n = Number(v);
    if (!isFinite(n) || n <= 0) return 0;
    if (n < 1e11) return n * 1000;
    return n;
  }

  function explorerAbsTime(ms) {
    ms = Number(ms);
    if (!isFinite(ms) || ms <= 0) return '—';
    var d = new Date(ms);
    function p2(x) { return x < 10 ? '0' + x : '' + x; }
    return d.getFullYear() + '-' + p2(d.getMonth() + 1) + '-' + p2(d.getDate()) + ' ' +
      p2(d.getHours()) + ':' + p2(d.getMinutes()) + ':' + p2(d.getSeconds());
  }

  function explorerRelTime(ms, now) {
    ms = Number(ms);
    if (!isFinite(ms) || ms <= 0) return '—';
    var diff = (now === undefined ? Date.now() : now) - ms;
    if (diff < 0) diff = 0;
    if (diff < 1000) return '刚刚';
    var s = Math.floor(diff / 1000);
    if (s < 60) return s + ' 秒前';
    var m = Math.floor(s / 60);
    if (m < 60) return m + ' 分钟前';
    var h = Math.floor(m / 60);
    if (h < 24) return h + ' 小时前';
    var d = Math.floor(h / 24);
    if (d < 30) return d + ' 天前';
    return explorerAbsTime(ms);
  }

  function explorerAddrShort(a) {
    if (!a) return '—';
    var s = String(a);
    if (s.length <= 12) return s;
    return s.slice(0, 6) + '…' + s.slice(-4);
  }

  function explorerHashShort(h, head, tail) {
    if (!h) return '—';
    var s = String(h);
    var hd = head || 10;
    var tl = tail || 6;
    if (s.length <= hd + tl + 1) return s;
    return s.slice(0, hd) + '…' + s.slice(-tl);
  }

  function explorerPill(text, kind) {
    return '<span class="seed-pill b-' + (kind || 'mute') + '">' + explorerEsc(text) + '</span>';
  }

  // ---------------- 链接 / chip 组件 ----------------

  function explorerAccountHref(a) { return '#explorer/account/' + encodeURIComponent(a); }
  function explorerTokenHref(t) { return '#explorer/token/' + encodeURIComponent(t); }
  function explorerSftHref(s) { return '#explorer/sft/' + encodeURIComponent(s); }
  function explorerBlockHref(h) { return '#explorer/block/' + encodeURIComponent(h); }

  function explorerAccountChipHtml(addr, label) {
    if (!addr) return '<span class="muted">—</span>';
    var a = String(addr);
    var text = label ? label : explorerAddrShort(a);
    return '<span class="explorer-addr">' +
      '<a class="explorer-link" href="' + explorerEsc(explorerAccountHref(a)) + '" title="' + explorerEsc(a) + '">' + explorerEsc(text) + '</a>' +
      '<button type="button" class="explorer-copy" data-copy="' + explorerEsc(a) + '" title="复制地址" aria-label="复制地址">复制</button>' +
      '</span>';
  }

  // explorerAddrLinkHtml：带别名时显示 "别名 (短地址)"，无别名显示短地址
  function explorerAddrLinkHtml(addr, alias) {
    if (!addr) {
      if (alias) return '<span class="explorer-alias">' + explorerEsc(alias) + '</span>';
      return '<span class="muted">—</span>';
    }
    var short = explorerAddrShort(addr);
    var text = alias ? (alias + ' (' + short + ')') : short;
    return '<a class="explorer-link" href="' + explorerEsc(explorerAccountHref(addr)) + '" title="' + explorerEsc(addr) + '">' + explorerEsc(text) + '</a>';
  }

  function explorerBlockLinkHtml(h) {
    if (h === null || h === undefined || h === '') return '<span class="muted">—</span>';
    return '<a class="explorer-link mono" href="' + explorerEsc(explorerBlockHref(h)) + '" title="区块 ' + explorerEsc(h) + '">#' + explorerEsc(h) + '</a>';
  }

  function explorerTxLinkHtml(hash, short) {
    if (!hash) return '<span class="muted">—</span>';
    var h = String(hash);
    var text = short ? explorerHashShort(h, 8, 6) : h;
    return '<button type="button" class="explorer-linkbtn mono" data-tx="' + explorerEsc(h) + '" title="' + explorerEsc(h) + '">' + explorerEsc(text) + '</button>';
  }

  function explorerTokenMetaTitle(meta, fallback) {
    if (meta && (meta.name || meta.symbol)) {
      var name = meta.name ? String(meta.name) : '';
      var sym = meta.symbol ? String(meta.symbol) : '';
      if (name && sym && name !== sym) return name + ' (' + sym + ')';
      return name || sym;
    }
    return fallback ? explorerAddrShort(fallback) : '未知代币';
  }

  function explorerTokenLinkHtml(meta, addr) {
    if (!addr && !(meta && (meta.name || meta.symbol))) return '<span class="muted">—</span>';
    if (!addr) return '<span>' + explorerEsc(explorerTokenMetaTitle(meta)) + '</span>';
    var title = explorerTokenMetaTitle(meta, addr);
    return '<a class="explorer-link" href="' + explorerEsc(explorerTokenHref(addr)) + '" title="' + explorerEsc(addr) + '">' + explorerEsc(title) + '</a>';
  }

  function explorerSftMetaTitle(meta, fallback) {
    if (meta && (meta.name || meta.symbol)) {
      var name = meta.name ? String(meta.name) : '';
      var sym = meta.symbol ? String(meta.symbol) : '';
      if (name && sym && name !== sym) return name + ' (' + sym + ')';
      return name || sym;
    }
    return fallback ? explorerAddrShort(fallback) : '未知 SFT';
  }

  function explorerSftLinkHtml(meta, addr) {
    if (!addr && !(meta && (meta.name || meta.symbol))) return '<span class="muted">—</span>';
    if (!addr) return '<span>' + explorerEsc(explorerSftMetaTitle(meta)) + '</span>';
    var title = explorerSftMetaTitle(meta, addr);
    return '<a class="explorer-link" href="' + explorerEsc(explorerSftHref(addr)) + '" title="' + explorerEsc(addr) + '">' + explorerEsc(title) + '</a>';
  }

  // ---------------- 状态 / 骨架 / 分页 ----------------

  function explorerSkeletonHtml(rows) {
    var n = rows || 4;
    var s = '<div class="explorer-skel">';
    for (var i = 0; i < n; i++) s += '<div class="explorer-skel-row"></div>';
    return s + '</div>';
  }

  function explorerEmptyHtml(title, sub) {
    return '<div class="explorer-empty"><b>' + explorerEsc(title || '暂无数据') + '</b>' +
      (sub ? '<span>' + explorerEsc(sub) + '</span>' : '') + '</div>';
  }

  function explorerDegradedHtml(err) {
    var msg = (err && err.message) ? err.message : String(err || '未知错误');
    return '<div class="explorer-degraded"><div class="explorer-degraded-msg">⚠ 索引数据暂不可用：' + explorerEsc(msg) + '</div>' +
      '<button type="button" class="btn btn-sm" data-exp-retry="1">重试</button></div>';
  }

  function explorerPagerHtml(total, page, pageSize) {
    total = Number(total);
    if (!isFinite(total) || total < 0) total = 0;
    page = Number(page) || 1;
    pageSize = Number(pageSize) || 20;
    var pages = Math.max(1, Math.ceil(total / pageSize));
    return '<div class="explorer-pager">' +
      '<button type="button" class="btn btn-sm" data-exp-page="prev"' + (page <= 1 ? ' disabled' : '') + '>上一页</button>' +
      '<span class="muted small">第 ' + page + ' / ' + pages + ' 页 · 共 ' + explorerFmtNum(total) + ' 条</span>' +
      '<button type="button" class="btn btn-sm" data-exp-page="next"' + (page >= pages ? ' disabled' : '') + '>下一页</button>' +
      '</div>';
  }

  function explorerBindPager(root, cb) {
    if (!root) return;
    root.querySelectorAll('.explorer-pager [data-exp-page]').forEach(function (btn) {
      btn.addEventListener('click', function () {
        if (btn.disabled) return;
        cb(btn.getAttribute('data-exp-page'));
      });
    });
  }

  function explorerPageHeadHtml(title, descHtml, rightHtml) {
    return '<div class="seed-head"><div><h2>' + explorerEsc(title) + '</h2>' +
      (descHtml ? '<p>' + descHtml + '</p>' : '') + '</div>' +
      (rightHtml ? '<div class="seed-acts">' + rightHtml + '</div>' : '') + '</div>';
  }

  // ---- 体检中心：详情页「链上 vs 索引」徽标 ----
  // 读取最新一次体检(run)的 L2 对账项，按 target(kind+address) 聚合计数；
  // 无匹配项（或尚无体检记录 / 正在运行）时容器保持为空，不占位。
  function explorerCheckupCounts(run, kind, key) {
    var counts = { total: 0, pass: 0, warn: 0, fail: 0, skip: 0, blind: 0 };
    var layers = (run && run.layersData) || [];
    var k = String(kind || '').toLowerCase();
    var want = String(key === null || key === undefined ? '' : key).toLowerCase();
    if (!k || !want) return counts;
    for (var i = 0; i < layers.length; i++) {
      if (!layers[i] || layers[i].layer !== 'L2') continue;
      var items = layers[i].items || [];
      for (var j = 0; j < items.length; j++) {
        var it = items[j] || {};
        var t = it.target || {};
        if (String(t.kind || '').toLowerCase() !== k) continue;
        if (String(t.address || '').toLowerCase() !== want) continue;
        counts.total++;
        if (it.category === 'blind') counts.blind++;
        else if (counts[it.status] !== undefined) counts[it.status]++;
        else counts.skip++;
      }
    }
    return counts;
  }

  function explorerCheckupBadgeHtml(counts, run) {
    if (!counts || !counts.total) return '';
    var parts = [];
    if (counts.fail) parts.push('<span class="ck-badge ck-b-fail">对账失败 ' + counts.fail + '</span>');
    if (counts.warn) parts.push('<span class="ck-badge ck-b-warn">警告 ' + counts.warn + '</span>');
    if (counts.blind) parts.push('<span class="ck-badge ck-b-blind">盲区 ' + counts.blind + '</span>');
    if (counts.pass) parts.push('<span class="ck-badge ck-b-pass">通过 ' + counts.pass + '</span>');
    if (counts.skip && !counts.blind) parts.push('<span class="ck-badge ck-b-skip">跳过 ' + counts.skip + '</span>');
    var when = '';
    if (run && (run.finishedAt || run.startedAt)) when = explorerAbsTime(explorerStampMs(run.finishedAt || run.startedAt));
    return '<a class="ex-ck-badge" href="#checkup/reconcile" title="最近体检 ' + explorerEsc(run && run.id || '') +
      ' · ' + explorerEsc(when) + ' · 点击打开体检中心三方对账">' +
      '<span class="ex-ck-label">链上 vs 索引</span> ' + parts.join(' ') + '</a>';
  }

  function explorerMountCheckupBadge(el, kind, key) {
    if (!el || typeof fetch !== 'function') return;
    el.innerHTML = '';
    var url = '/api/checkup/latest';
    var p = (typeof apiFetch === 'function') ? apiFetch(url) : fetch(url);
    p.then(function (r) { return r.json().catch(function () { return {}; }); }).then(function (body) {
      var run = body && body.data && body.data.run;
      if (!run || run.status === 'running') return;
      var c = explorerCheckupCounts(run, kind, key);
      if (!c.total) return;
      el.innerHTML = explorerCheckupBadgeHtml(c, run);
    }).catch(function () {});
  }

  function explorerPanelHtml(title, bodyHtml, rightHtml) {
    return '<section class="seed-panel"><div class="seed-panel-h"><h3>' + explorerEsc(title) + '</h3>' +
      (rightHtml || '') + '</div>' + bodyHtml + '</section>';
  }

  // KPI 栅格：items = [{label, value, subHtml, title}]
  function explorerKpisHtml(items) {
    var s = '<div class="explorer-kpis">';
    (items || []).forEach(function (it) {
      s += '<div class="explorer-kpi"' + (it.title ? ' title="' + explorerEsc(it.title) + '"' : '') + '>' +
        '<div class="v">' + (it.value === null || it.value === undefined ? '—' : explorerEsc(it.value)) + '</div>' +
        '<div class="l">' + explorerEsc(it.label || '') + '</div>' +
        (it.subHtml ? '<div class="s">' + it.subHtml + '</div>' : (it.sub ? '<div class="s">' + explorerEsc(it.sub) + '</div>' : '')) +
        '</div>';
    });
    return s + '</div>';
  }

  // 简易折线/面积图（纯 SVG 字符串；无依赖）
  function explorerSparklineSvg(values) {
    var nums = (values || []).map(function (v) { var x = Number(v); return isFinite(x) ? x : 0; });
    if (!nums.length) return '<div class="explorer-empty"><b>暂无趋势数据</b></div>';
    var max = 0;
    nums.forEach(function (v) { if (v > max) max = v; });
    if (max <= 0) max = 1;
    var W = 600, H = 150, pad = 6;
    var n = nums.length;
    var step = n > 1 ? (W - pad * 2) / (n - 1) : 0;
    var pts = [];
    for (var i = 0; i < n; i++) {
      var x = pad + i * step;
      var y = H - pad - (nums[i] / max) * (H - pad * 2);
      pts.push(x.toFixed(1) + ',' + y.toFixed(1));
    }
    var lastX = (pad + (n - 1) * step).toFixed(1);
    var areaPath = 'M' + pad + ',' + (H - pad) + ' L' + pts.join(' L') + ' L' + lastX + ',' + (H - pad) + ' Z';
    return '<svg class="explorer-chart" viewBox="0 0 ' + W + ' ' + H + '" preserveAspectRatio="none" role="img" aria-label="趋势图">' +
      '<path d="' + areaPath + '" fill="rgba(224,164,88,0.12)"/>' +
      '<polyline points="' + pts.join(' ') + '" fill="none" stroke="#e0a458" stroke-width="2" vector-effect="non-scaling-stroke"/>' +
      '</svg>';
  }

  // 交易列表行/表格（概览、账户、代币、SFT 共用）
  function explorerTxRowsHtml(list) {
    var rows = '';
    (list || []).forEach(function (tx) {
      var ix = (tx.instructions || []).map(function (it) {
        return (it.app_name || '') + (it.instruction_name ? '.' + it.instruction_name : '');
      }).join('、');
      var t = explorerStampMs(tx.time);
      var st = String(tx.status || '');
      var stPill = st && st.toLowerCase().indexOf('suc') === 0 ? explorerPill('成功', 'ok') : explorerPill(st || '未知', st ? 'warn' : 'mute');
      rows += '<tr>' +
        '<td>' + explorerTxLinkHtml(tx.tx_hash, true) + '</td>' +
        '<td>' + explorerBlockLinkHtml(tx.block_height) + '</td>' +
        '<td>' + explorerEsc(explorerRelTime(t)) + '<div class="explorer-sub">' + explorerEsc(explorerAbsTime(t)) + '</div></td>' +
        '<td>' + stPill + '</td>' +
        '<td>' + explorerEsc(ix || '—') + '</td>' +
        '<td class="num">' + explorerEsc(tx.fee !== undefined && tx.fee !== null ? explorerFmtNum(tx.fee) : '—') + '</td>' +
        '</tr>';
    });
    return rows;
  }

  // 通用表格：headers = ['列', {label:'列', num:true}]；rowsHtml 为 <tr> 拼好的字符串
  function explorerTableHtml(headers, rowsHtml, extraCls) {
    var h = '<div class="explorer-tbl-wrap"><table class="explorer-tbl ' + (extraCls || '') + '"><thead><tr>';
    (headers || []).forEach(function (x) {
      if (typeof x === 'string') h += '<th>' + explorerEsc(x) + '</th>';
      else h += '<th' + (x.num ? ' class="num"' : '') + '>' + explorerEsc(x.label || '') + '</th>';
    });
    h += '</tr></thead><tbody>' + (rowsHtml || '') + '</tbody></table></div>';
    return h;
  }

  function explorerTxTableHtml(list) {
    return '<div class="explorer-tbl-wrap"><table class="explorer-tbl"><thead><tr>' +
      '<th>交易哈希</th><th>区块</th><th>时间</th><th>状态</th><th>指令</th><th class="num">Fee</th>' +
      '</tr></thead><tbody>' + explorerTxRowsHtml(list) + '</tbody></table></div>';
  }

  // 小节标题（带右侧操作插槽）
  function explorerSecHeadHtml(title, rightHtml) {
    return '<div class="seed-sec-head"><h3>' + explorerEsc(title) + '</h3>' + (rightHtml || '') + '</div>';
  }

  function explorerDeltaPill(v) {
    var n = Number(v);
    if (!isFinite(n)) return '';
    if (n > 0) return explorerPill('+' + n + '%', 'ok');
    if (n < 0) return explorerPill(n + '%', 'err');
    return explorerPill('0%', 'mute');
  }

  function explorerBoolPill(ok, yesText, noText) {
    return ok ? explorerPill(yesText || '是', 'ok') : explorerPill(noText || '否', 'mute');
  }

  // ---------------- 路由 ----------------

  function explorerDecode(s) {
    try { return decodeURIComponent(s); } catch (e) { return s; }
  }

  function explorerParseRoute(hash) {
    var h = String(hash || '');
    if (h.indexOf('#explorer') !== 0) return null;
    var rest = h.slice('#explorer'.length);
    if (rest.charAt(0) === '/') rest = rest.slice(1);
    var parts = rest ? rest.split('/') : [];
    var view = parts[0] || 'overview';
    switch (view) {
      case 'overview': return { view: 'overview' };
      case 'block': return { view: 'block', height: parts[1] ? explorerDecode(parts[1]) : '' };
      case 'account': return { view: 'account', address: parts[1] ? explorerDecode(parts[1]) : '' };
      case 'tokens': return { view: 'tokens' };
      case 'token': return { view: 'token', token: parts[1] ? explorerDecode(parts[1]) : '' };
      case 'sfts': return { view: 'sfts' };
      case 'sft': return {
        view: 'sft',
        sft: parts[1] ? explorerDecode(parts[1]) : '',
        sub: parts[2] || '',
        subId: parts[3] ? explorerDecode(parts[3]) : ''
      };
      case 'validators': return { view: 'validators' };
      case 'did': return { view: 'did' };
      case 'search': return { view: 'search', query: parts.length > 1 ? explorerDecode(parts.slice(1).join('/')) : '' };
      default: return { view: 'overview' };
    }
  }

  function explorerNavForRoute(route) {
    if (!route) return 'overview';
    if (route.view === 'token') return 'tokens';
    if (route.view === 'sft') return 'sfts';
    if (route.view === 'search') return 'search';
    return route.view;
  }

  function explorerIsCurrent(seq) { return seq === explorerState.seq; }

  function explorerRoute() {
    if (typeof document === 'undefined') return;
    var hash = (typeof location !== 'undefined') ? location.hash : '';
    var route = explorerParseRoute(hash) || { view: 'overview' };
    var seq = ++explorerState.seq;
    explorerState.route = route;
    var viewEl = document.getElementById('explorerView');
    if (!viewEl) return;
    var main = document.getElementById('explorerMain');
    if (main) main.scrollTop = 0;
    var activeNav = explorerNavForRoute(route);
    document.querySelectorAll('#explorerRail [data-exnav]').forEach(function (btn) {
      btn.classList.toggle('active', btn.getAttribute('data-exnav') === activeNav);
    });
    var si = document.getElementById('explorerSearchInput');
    if (si && route.view === 'search' && si.value !== route.query) si.value = route.query;
    var dispatch = {
      overview: 'explorerRenderOverview',
      block: 'explorerRenderBlock',
      account: 'explorerRenderAccount',
      tokens: 'explorerRenderTokenView',
      token: 'explorerRenderTokenView',
      sfts: 'explorerRenderSftView',
      sft: 'explorerRenderSftView',
      validators: 'explorerRenderValidators',
      did: 'explorerRenderDid',
      search: 'explorerRenderSearch'
    };
    var fnName = dispatch[route.view] || 'explorerRenderOverview';
    var fn = (typeof window !== 'undefined') ? window[fnName] : null;
    if (typeof fn !== 'function') {
      viewEl.innerHTML = explorerEmptyHtml('页面模块未加载', '缺少 ' + fnName + '，请确认 explorer 系列脚本已加载');
      return;
    }
    try {
      fn(route, seq);
    } catch (e) {
      viewEl.innerHTML = explorerDegradedHtml(e);
    }
  }

  function explorerGo(hash) {
    var h = String(hash || '#explorer/overview');
    if (typeof location === 'undefined') return;
    if (location.hash === h) {
      // 同 hash 不会再触发 hashchange：若当前不在「链上浏览」视图（例如控制台
      // 响应面板点「在链上浏览打开账户/区块」回到先前看过的同一目标），必须先
      // 切视图，否则只在隐藏的 explorer 容器里渲染，表现为按钮点击无效。
      if (typeof state !== 'undefined' && state && state.currentView && state.currentView !== 'explorer' && typeof switchView === 'function') {
        switchView('explorer');
      } else {
        explorerRoute();
      }
      return;
    }
    location.hash = h;
  }

  function explorerNavTarget(name) {
    return '#explorer/' + name;
  }

  function explorerSubmitSearch(raw) {
    var q = String(raw || '').trim();
    if (!q) {
      if (typeof showToast === 'function') showToast('请输入要搜索的地址 / 别名 / 代币 / SFT / 交易哈希 / 区块高度', 'warning');
      return;
    }
    explorerGo('#explorer/search/' + encodeURIComponent(q));
  }

  // ---------------- scan 直连请求 ----------------

  function explorerBuildUrl(path, params) {
    var q = [];
    if (params) {
      Object.keys(params).forEach(function (k) {
        var v = params[k];
        if (v === undefined || v === null || v === '') return;
        q.push(encodeURIComponent(k) + '=' + encodeURIComponent(v));
      });
    }
    return EXPLORER_SCAN_BASE + path + (q.length ? '?' + q.join('&') : '');
  }

  function explorerFetchOnce(url, timeoutMs) {
    return new Promise(function (resolve, reject) {
      if (typeof fetch !== 'function') { reject(new Error('浏览器不支持 fetch')); return; }
      var ctrl = (typeof AbortController !== 'undefined') ? new AbortController() : null;
      var timer = null;
      var done = false;
      function finish(err, data) {
        if (done) return;
        done = true;
        if (timer) clearTimeout(timer);
        if (err) reject(err); else resolve(data);
      }
      if (ctrl && timeoutMs > 0) {
        timer = setTimeout(function () {
          try { ctrl.abort(); } catch (e) {}
          finish(new Error('请求超时（' + Math.round(timeoutMs / 1000) + ' 秒）'));
        }, timeoutMs);
      }
      var opt = { method: 'GET', headers: { 'Accept': 'application/json' } };
      if (ctrl) opt.signal = ctrl.signal;
      fetch(url, opt).then(function (res) {
        if (!res.ok) { finish(new Error('HTTP ' + res.status)); return; }
        return res.text().then(function (text) {
          var body;
          try { body = explorerParseJson(text); } catch (e) { finish(new Error('响应解析失败')); return; }
          if (!body || typeof body.code === 'undefined') { finish(new Error('响应格式异常')); return; }
          if (Number(body.code) !== 0) {
            var e2 = new Error((body.err_msg || '索引服务错误') + '（code ' + body.code + '）');
            e2.code = body.code;
            finish(e2);
            return;
          }
          finish(null, body.data);
        });
      }).catch(function (err) {
        if (err && err.name === 'AbortError') { finish(new Error('请求超时')); return; }
        finish(new Error('网络错误：' + ((err && err.message) ? err.message : '请求失败')));
      });
    });
  }

  // scanFetch(path, params, opts)：统一请求并缓存；失败自动重试一次（scan 实测有偶发空列表/5xx）
  function scanFetch(path, params, opts) {
    opts = opts || {};
    var url = explorerBuildUrl(path, params);
    var ttl = (opts.ttl === undefined) ? 5000 : opts.ttl;
    var now = Date.now();
    if (ttl > 0 && explorerCache[url] && (now - explorerCache[url].at) < ttl) {
      return Promise.resolve(explorerCache[url].data);
    }
    var retries = (opts.retries === undefined) ? 1 : opts.retries;
    var timeoutMs = opts.timeoutMs || 9000;
    function attempt(n) {
      return explorerFetchOnce(url, timeoutMs).catch(function (err) {
        if (n < retries) {
          return new Promise(function (res) { setTimeout(res, 350); }).then(function () { return attempt(n + 1); });
        }
        throw err;
      });
    }
    return attempt(0).then(function (data) {
      explorerCache[url] = { at: Date.now(), data: data };
      explorerTouchUpdated();
      return data;
    });
  }

  function explorerTouchUpdated() {
    explorerState.lastDataAt = Date.now();
    if (typeof document === 'undefined') return;
    var el = document.getElementById('explorerUpdatedAt');
    if (el) {
      var d = new Date(explorerState.lastDataAt);
      function p2(x) { return x < 10 ? '0' + x : '' + x; }
      el.textContent = '更新于 ' + p2(d.getHours()) + ':' + p2(d.getMinutes()) + ':' + p2(d.getSeconds());
    }
  }

  function explorerRefresh() {
    explorerCache = {};
    explorerRoute();
  }

  // ---------------- 复制 & 控制台联动 ----------------

  function explorerCopy(text) {
    if (!text) return;
    if (typeof copyToClipboard === 'function') {
      copyToClipboard(String(text), function () {
        if (typeof showToast === 'function') showToast('已复制', 'success');
      }, function () {
        if (typeof showToast === 'function') showToast('复制失败', 'error');
      });
      return;
    }
    if (typeof navigator !== 'undefined' && navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(String(text));
    }
  }

  // 跳到控制台并选中端点、填好路径参数
  function explorerOpenConsole(endpointId, params) {
    explorerCloseTx();
    if (typeof switchView === 'function') switchView('console');
    if (typeof selectEndpoint === 'function') selectEndpoint(endpointId);
    if (!params) return;
    setTimeout(function () {
      Object.keys(params).forEach(function (name) {
        var inp = document.querySelector('.param-input[data-pkind="path"][data-pname="' + name + '"]');
        if (inp) inp.value = params[name];
      });
    }, 0);
  }

  // ---------------- 网络提示条 ----------------

  function explorerUpdateNetBanner(netName) {
    var banner = document.getElementById('explorerNetBanner');
    if (!banner) return;
    var name = String(netName || '').trim();
    if (!name || name.toLowerCase() === 'devnet') {
      banner.style.display = 'none';
      banner.innerHTML = '';
      return;
    }
    banner.style.display = 'flex';
    banner.innerHTML = '<span>当前选择的网络是 <b>' + explorerEsc(name) + '</b>；「链上浏览」展示的是 scan 索引服务的 devNet 测试网数据，与当前网络无关。</span>';
  }

  function explorerSetNetBanner() {
    var localNet = '';
    try { localNet = localStorage.getItem('milonNetwork') || ''; } catch (e) {}
    if (localNet) { explorerUpdateNetBanner(localNet); return; }
    if (explorerState.netChecked) return;
    explorerState.netChecked = true;
    if (typeof apiFetch !== 'function') return;
    apiFetch('/api/network/current', { headers: { 'Accept': 'application/json' } })
      .then(function (r) { return r.json(); })
      .then(function (body) {
        var info = (body && body.data) ? body.data : body;
        explorerUpdateNetBanner(info && info.name ? info.name : '');
      })
      .catch(function () { /* 网络信息拿不到就不提示 */ });
  }

  // ---------------- 交易抽屉 ----------------

  function explorerTxStatePill(receipt) {
    if (!receipt) return explorerPill('未知', 'mute');
    if (receipt.error !== null && receipt.error !== undefined) {
      return explorerPill('执行失败 · error ' + receipt.error, 'err');
    }
    return explorerPill('执行成功', 'ok');
  }

  function explorerTxHeadlineHtml(hash) {
    return '<div class="explorer-tx-headline"><span class="mono">' + explorerEsc(hash) + '</span>' +
      '<button type="button" class="explorer-copy" data-copy="' + explorerEsc(hash) + '">复制</button></div>';
  }

  function explorerTxActionsHtml(hash) {
    var h = explorerEsc(hash);
    return '<div class="explorer-tx-actions">' +
      '<button type="button" class="btn btn-sm" data-exp-console="tx-hash" data-exp-console-hash="' + h + '">控制台 · 查交易</button>' +
      '<button type="button" class="btn btn-sm" data-exp-console="tx-track" data-exp-console-hash="' + h + '">控制台 · 全链路追踪</button>' +
      '<button type="button" class="btn btn-sm" data-exp-console="tx-events" data-exp-console-hash="' + h + '">控制台 · 交易事件</button>' +
      '</div>';
  }

  function explorerRenderTxDetail(data, hash) {
    data = data || {};
    var receipt = data.receipt || {};
    var html = explorerTxHeadlineHtml(hash) + explorerTxActionsHtml(hash);
    var sigs = data.signatures || [];
    var instrs = data.instructions || [];
    var events = receipt.events || [];
    var stamp = explorerStampMs(data.stamp);
    html += '<div class="explorer-tx-grid">';
    html += '<div><span class="k">状态</span><span class="v">' + explorerTxStatePill(receipt) + '</span></div>';
    html += '<div><span class="k">时间</span><span class="v">' + explorerEsc(explorerAbsTime(stamp)) + ' <span class="muted">(' + explorerEsc(explorerRelTime(stamp)) + ')</span></span></div>';
    html += '<div><span class="k">Gas</span><span class="v mono">' + explorerEsc(receipt.gasCharged !== undefined ? receipt.gasCharged : '—') + '</span></div>';
    html += '<div><span class="k">签名者索引</span><span class="v mono">' + explorerEsc(data.payer !== undefined && data.payer !== null ? data.payer : '—') + '</span></div>';
    html += '<div><span class="k">签名数</span><span class="v">' + sigs.length + '</span></div>';
    html += '<div><span class="k">指令数</span><span class="v">' + instrs.length + '</span></div>';
    html += '<div><span class="k">事件数</span><span class="v">' + events.length + '</span></div>';
    html += '</div>';

    html += '<div class="explorer-tx-sec"><h4>签名者</h4>';
    if (!sigs.length) {
      html += '<div class="muted small">无</div>';
    } else {
      html += '<ul class="explorer-tx-list">';
      sigs.forEach(function (s) {
        html += '<li>' + explorerAccountChipHtml(s.signer) +
          ' <span class="muted small">authBit=' + explorerEsc(s.authBit) + ' sigBit=' + explorerEsc(s.sigBit) + '</span></li>';
      });
      html += '</ul>';
    }
    html += '</div>';

    html += '<div class="explorer-tx-sec"><h4>指令（' + instrs.length + '）</h4>';
    if (!instrs.length) {
      html += '<div class="muted small">无</div>';
    } else {
      html += '<ul class="explorer-tx-list">';
      instrs.slice(0, 6).forEach(function (ix, idx) {
        var hex = String(ix || '');
        var shown = hex.length > 96 ? hex.slice(0, 96) + '…' : hex;
        html += '<li><span class="muted small">#' + idx + '</span> <span class="explorer-hex" title="' + explorerEsc(hex) + '">' + explorerEsc(shown) + '</span></li>';
      });
      if (instrs.length > 6) html += '<li class="muted small">… 其余 ' + (instrs.length - 6) + ' 条请在控制台查看完整响应</li>';
      html += '</ul>';
    }
    html += '</div>';

    html += '<div class="explorer-tx-sec"><h4>事件（' + events.length + '）</h4>';
    if (!events.length) {
      html += '<div class="muted small">无</div>';
    } else {
      html += '<ul class="explorer-tx-list">';
      events.slice(0, 8).forEach(function (ev) {
        var val = String(ev.value || '');
        var shown = val.length > 72 ? val.slice(0, 72) + '…' : val;
        html += '<li><span class="mono">typeTag ' + explorerEsc(ev.typeTag !== undefined ? ev.typeTag : '—') + '</span> <span class="muted small">' + explorerEsc(shown) + '</span></li>';
      });
      if (events.length > 8) html += '<li class="muted small">… 其余 ' + (events.length - 8) + ' 条请在控制台查看完整响应</li>';
      html += '</ul>';
    }
    html += '</div>';

    html += '<p class="hint">交易详情来自本地节点 <span class="mono">GET /api/transactions/{hash}</span>；区块高度、索引时间等索引字段可在控制台「全链路追踪」中查看。</p>';
    return html;
  }

  function explorerOpenTx(hash) {
    if (!hash) return;
    hash = String(hash).trim();
    var drawer = document.getElementById('explorerDrawer');
    var mask = document.getElementById('explorerDrawerMask');
    var body = document.getElementById('explorerDrawerBody');
    if (!drawer || !body) return;
    drawer.classList.add('open');
    drawer.setAttribute('aria-hidden', 'false');
    if (mask) mask.classList.add('open');
    body.innerHTML = explorerTxHeadlineHtml(hash) + explorerSkeletonHtml(4);
    var my = ++explorerState.txSeq;
    var url = '/api/transactions/' + encodeURIComponent(hash);
    var fetchOpt = { headers: { 'Accept': 'application/json' } };
    var p = (typeof apiFetch === 'function') ? apiFetch(url, fetchOpt) : fetch(url, fetchOpt);
    p.then(function (r) {
      return r.text().then(function (t) { return { ok: r.ok, status: r.status, text: t }; });
    }).then(function (res) {
      if (my !== explorerState.txSeq) return;
      var json = null;
      try { json = JSON.parse(res.text); } catch (e) {}
      if (!res.ok || !json || json.success === false) {
        var msg = (json && (json.message || json.err_msg)) ? (json.message || json.err_msg) : ('HTTP ' + res.status);
        body.innerHTML = explorerTxHeadlineHtml(hash) + explorerTxActionsHtml(hash) +
          '<div class="explorer-degraded"><div class="explorer-degraded-msg">本地节点未能查到该交易：' + explorerEsc(msg) + '</div></div>' +
          '<p class="hint">可能是交易尚未落到当前所选网络节点，或哈希格式不正确。可点上方按钮到控制台继续排查。</p>';
        return;
      }
      body.innerHTML = explorerRenderTxDetail(json.data, hash) + '<div id="exTxCheckupBadge" class="ex-ck-badge-host"></div>';
      explorerMountCheckupBadge(document.getElementById('exTxCheckupBadge'), 'tx', hash);
    }).catch(function (err) {
      if (my !== explorerState.txSeq) return;
      body.innerHTML = explorerTxHeadlineHtml(hash) + explorerTxActionsHtml(hash) +
        '<div class="explorer-degraded"><div class="explorer-degraded-msg">请求本地节点失败：' + explorerEsc(err && err.message ? err.message : String(err)) + '</div></div>';
    });
  }

  function explorerCloseTx() {
    if (typeof document === 'undefined') return;
    var drawer = document.getElementById('explorerDrawer');
    var mask = document.getElementById('explorerDrawerMask');
    if (!drawer) return;
    if (drawer.classList.contains('open')) {
      explorerState.txSeq++;
      drawer.classList.remove('open');
      drawer.setAttribute('aria-hidden', 'true');
      if (mask) mask.classList.remove('open');
    }
  }

  // 控制台响应面板的「在链上浏览打开」：按当前端点 + 路径参数判断跳转目标
  function explorerResponseJumpTarget() {
    if (typeof state === 'undefined' || !state || !state.currentEndpoint) return null;
    var ep = state.currentEndpoint;
    function pathVal(name) {
      var inp = document.querySelector('.param-input[data-pkind="path"][data-pname="' + name + '"]');
      return inp ? String(inp.value || '').trim() : '';
    }
    if (ep.id === 'block') {
      var h = pathVal('height');
      return h ? { label: '在链上浏览打开区块', hash: '#explorer/block/' + encodeURIComponent(h) } : null;
    }
    if (ep.id === 'acc-info' || ep.id === 'acc-summary') {
      var a = pathVal('address');
      return a ? { label: '在链上浏览打开账户', hash: '#explorer/account/' + encodeURIComponent(a) } : null;
    }
    if (ep.id === 'tx-hash' || ep.id === 'tx-track' || ep.id === 'tx-events') {
      var tx = pathVal('hash');
      return tx ? { label: '在链上浏览打开交易', tx: tx } : null;
    }
    return null;
  }

  function explorerSyncResponseJump() {
    var btn = document.getElementById('openInExplorerBtn');
    if (!btn) return;
    var t = explorerResponseJumpTarget();
    if (!t) {
      btn.style.display = 'none';
      btn.onclick = null;
      return;
    }
    btn.style.display = '';
    btn.textContent = t.label;
    btn.onclick = function () {
      if (t.tx) {
        if (typeof switchView === 'function') switchView('explorer');
        explorerOpenTx(t.tx);
      } else if (t.hash) {
        explorerGo(t.hash);
      }
    };
  }

  // ---------------- 入口 & 事件绑定 ----------------

  function explorerEnter() {
    explorerSetNetBanner();
    if (typeof location === 'undefined') return;
    if (location.hash.indexOf('#explorer') !== 0) {
      location.hash = '#explorer/overview';
      return;
    }
    explorerRoute();
  }

  function explorerBindQuick(inputId, btnId, fn) {
    var inp = document.getElementById(inputId);
    var btn = document.getElementById(btnId);
    if (!inp || !btn) return;
    function go() {
      var v = String(inp.value || '').trim();
      if (!v) {
        if (typeof showToast === 'function') showToast('请输入内容', 'warning');
        return;
      }
      fn(v);
    }
    btn.addEventListener('click', go);
    inp.addEventListener('keydown', function (ev) {
      if (ev.key === 'Enter') { ev.preventDefault(); go(); }
    });
  }

  function explorerInit() {
    if (explorerState.inited || typeof document === 'undefined') return;
    explorerState.inited = true;

    var rail = document.getElementById('explorerRail');
    if (rail) {
      rail.addEventListener('click', function (ev) {
        var nav = ev.target && ev.target.closest ? ev.target.closest('[data-exnav]') : null;
        if (nav) explorerGo(explorerNavTarget(nav.getAttribute('data-exnav')));
      });
    }
    var si = document.getElementById('explorerSearchInput');
    if (si) {
      si.addEventListener('keydown', function (ev) {
        if (ev.key === 'Enter') { ev.preventDefault(); explorerSubmitSearch(si.value); }
      });
    }
    var sb = document.getElementById('explorerSearchBtn');
    if (sb) {
      sb.addEventListener('click', function () { explorerSubmitSearch(si ? si.value : ''); });
    }
    var rb = document.getElementById('explorerRefreshBtn');
    if (rb) rb.addEventListener('click', explorerRefresh);

    explorerBindQuick('explorerQuickBlock', 'explorerQuickBlockBtn', function (v) {
      explorerGo('#explorer/block/' + encodeURIComponent(v.replace(/^#/, '')));
    });
    explorerBindQuick('explorerQuickAccount', 'explorerQuickAccountBtn', function (v) {
      explorerGo('#explorer/account/' + encodeURIComponent(v));
    });
    explorerBindQuick('explorerQuickTx', 'explorerQuickTxBtn', function (v) {
      explorerOpenTx(v);
    });

    var closeBtn = document.getElementById('explorerDrawerClose');
    if (closeBtn) closeBtn.addEventListener('click', explorerCloseTx);
    var mask = document.getElementById('explorerDrawerMask');
    if (mask) mask.addEventListener('click', explorerCloseTx);

    document.addEventListener('click', function (ev) {
      var t = ev.target;
      if (!t || !t.closest) return;
      var cp = t.closest('.explorer-copy[data-copy]');
      if (cp) { ev.preventDefault(); explorerCopy(cp.getAttribute('data-copy')); return; }
      var tx = t.closest('[data-tx]');
      if (tx) { ev.preventDefault(); explorerOpenTx(tx.getAttribute('data-tx')); return; }
      var rt = t.closest('[data-exp-retry]');
      if (rt) { ev.preventDefault(); explorerRoute(); return; }
      var cb = t.closest('[data-exp-console]');
      if (cb) {
        ev.preventDefault();
        var id = cb.getAttribute('data-exp-console');
        var h = cb.getAttribute('data-exp-console-hash');
        explorerOpenConsole(id, { hash: h });
      }
    });

    document.addEventListener('keydown', function (ev) {
      if (ev.key === 'Escape') explorerCloseTx();
    });

    window.addEventListener('hashchange', function () {
      if (location.hash.indexOf('#explorer') !== 0) return;
      if (typeof state !== 'undefined' && state && state.currentView && state.currentView !== 'explorer') {
        if (typeof switchView === 'function') switchView('explorer');
        return;
      }
      explorerRoute();
    });

    if (location.hash.indexOf('#explorer') === 0) {
      if (typeof switchView === 'function') switchView('explorer');
    }
  }

  // 对外暴露（全局作用域）
  window.explorerState = explorerState;
  window.explorerEsc = explorerEsc;
  window.explorerParseJson = explorerParseJson;
  window.explorerFmtNum = explorerFmtNum;
  window.explorerCompactNum = explorerCompactNum;
  window.explorerFmtAmount = explorerFmtAmount;
  window.explorerStampMs = explorerStampMs;
  window.explorerAbsTime = explorerAbsTime;
  window.explorerRelTime = explorerRelTime;
  window.explorerAddrShort = explorerAddrShort;
  window.explorerHashShort = explorerHashShort;
  window.explorerPill = explorerPill;
  window.explorerAccountHref = explorerAccountHref;
  window.explorerTokenHref = explorerTokenHref;
  window.explorerSftHref = explorerSftHref;
  window.explorerBlockHref = explorerBlockHref;
  window.explorerAccountChipHtml = explorerAccountChipHtml;
  window.explorerAddrLinkHtml = explorerAddrLinkHtml;
  window.explorerBlockLinkHtml = explorerBlockLinkHtml;
  window.explorerTxLinkHtml = explorerTxLinkHtml;
  window.explorerTokenMetaTitle = explorerTokenMetaTitle;
  window.explorerTokenLinkHtml = explorerTokenLinkHtml;
  window.explorerSftMetaTitle = explorerSftMetaTitle;
  window.explorerSftLinkHtml = explorerSftLinkHtml;
  window.explorerSkeletonHtml = explorerSkeletonHtml;
  window.explorerEmptyHtml = explorerEmptyHtml;
  window.explorerDegradedHtml = explorerDegradedHtml;
  window.explorerPagerHtml = explorerPagerHtml;
  window.explorerBindPager = explorerBindPager;
  window.explorerPageHeadHtml = explorerPageHeadHtml;
  window.explorerCheckupCounts = explorerCheckupCounts;
  window.explorerCheckupBadgeHtml = explorerCheckupBadgeHtml;
  window.explorerMountCheckupBadge = explorerMountCheckupBadge;
  window.explorerPanelHtml = explorerPanelHtml;
  window.explorerKpisHtml = explorerKpisHtml;
  window.explorerSecHeadHtml = explorerSecHeadHtml;
  window.explorerDeltaPill = explorerDeltaPill;
  window.explorerBoolPill = explorerBoolPill;
  window.explorerSparklineSvg = explorerSparklineSvg;
  window.explorerTxRowsHtml = explorerTxRowsHtml;
  window.explorerTxTableHtml = explorerTxTableHtml;
  window.explorerTableHtml = explorerTableHtml;
  window.explorerParseRoute = explorerParseRoute;
  window.explorerNavForRoute = explorerNavForRoute;
  window.explorerIsCurrent = explorerIsCurrent;
  window.explorerRoute = explorerRoute;
  window.explorerGo = explorerGo;
  window.explorerSubmitSearch = explorerSubmitSearch;
  window.explorerBuildUrl = explorerBuildUrl;
  window.scanFetch = scanFetch;
  window.explorerRefresh = explorerRefresh;
  window.explorerCopy = explorerCopy;
  window.explorerOpenConsole = explorerOpenConsole;
  window.explorerOpenTx = explorerOpenTx;
  window.explorerCloseTx = explorerCloseTx;
  window.explorerSyncResponseJump = explorerSyncResponseJump;
  window.explorerEnter = explorerEnter;
  window.explorerInit = explorerInit;
  window.explorerUpdateNetBanner = explorerUpdateNetBanner;
  window.explorerRenderTxDetail = explorerRenderTxDetail;
  window.EXPLORER_SCAN_BASE = EXPLORER_SCAN_BASE;

  if (typeof document !== 'undefined') {
    if (document.readyState === 'loading') {
      document.addEventListener('DOMContentLoaded', explorerInit);
    } else {
      explorerInit();
    }
  }
})();