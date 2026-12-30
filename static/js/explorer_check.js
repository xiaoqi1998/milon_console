// explorer_check.js — 测试数据总览 · 「链上索引核对」
// 把当前种子数据集（seedOv4.model）与 scan 索引直连比对：账户 / 代币 / SFT。
// 纯比对函数 explorerCheckCompare* 供静态测试直抽断言。
(function () {
  'use strict';

  var checkState = { dsId: null, running: false, results: null, at: 0, progress: { done: 0, total: 0 } };

  // ---------------- 纯比对函数 ----------------

  // local: {name, alias, address}；remote: {rpc_account, tx_count} 或 null
  function explorerCheckCompareAccount(local, remote) {
    if (!remote || !remote.rpc_account) return { status: 'miss', detail: 'scan 索引未收录该账户' };
    var ra = remote.rpc_account || {};
    var diffs = [];
    if (local && local.alias && ra.alias && String(local.alias) !== String(ra.alias)) {
      diffs.push('别名 本地 ' + local.alias + ' ≠ 索引 ' + ra.alias);
    }
    if (diffs.length) return { status: 'warn', detail: diffs.join('；') };
    return {
      status: 'ok',
      detail: '已收录 · 交易数 ' + (remote.tx_count !== undefined && remote.tx_count !== null ? remote.tx_count : '—')
    };
  }

  // local: {symbol, name, decimals, address}；remoteItem: token_list 的 list[0] 或 null
  function explorerCheckCompareToken(local, remoteItem) {
    if (!remoteItem) return { status: 'miss', detail: 'scan 索引未收录该代币地址' };
    var meta = remoteItem.rpc_token_metadata || {};
    var diffs = [];
    if (local.symbol && !meta.symbol) diffs.push('索引元数据缺少符号');
    else if (local.symbol && meta.symbol && String(local.symbol) !== String(meta.symbol)) {
      diffs.push('符号 本地 ' + local.symbol + ' ≠ 索引 ' + meta.symbol);
    }
    if (local.name && meta.name && String(local.name) !== String(meta.name)) {
      diffs.push('名称 本地 ' + local.name + ' ≠ 索引 ' + meta.name);
    }
    if (local.decimals !== null && local.decimals !== undefined && local.decimals !== '' &&
      meta.decimals !== undefined && meta.decimals !== null && Number(local.decimals) !== Number(meta.decimals)) {
      diffs.push('精度 本地 ' + local.decimals + ' ≠ 索引 ' + meta.decimals);
    }
    if (diffs.length) return { status: 'warn', detail: diffs.join('；') };
    return {
      status: 'ok',
      detail: '已收录 · 持有人 ' + (remoteItem.holder_count !== undefined && remoteItem.holder_count !== null ? remoteItem.holder_count : '—')
    };
  }

  // local: {symbol, slotCount, tokenCount, address}；remoteItem: sft_list 的 list[0] 或 null
  function explorerCheckCompareSft(local, remoteItem) {
    if (!remoteItem) return { status: 'miss', detail: 'scan 索引未收录该 SFT 地址' };
    var meta = remoteItem.sft_metadata || {};
    var diffs = [];
    if (local.symbol && !meta.symbol) diffs.push('索引元数据缺少符号');
    else if (local.symbol && meta.symbol && String(local.symbol) !== String(meta.symbol)) {
      diffs.push('符号 本地 ' + local.symbol + ' ≠ 索引 ' + meta.symbol);
    }
    if (local.slotCount !== undefined && remoteItem.class_count !== undefined && remoteItem.class_count !== null &&
      Number(local.slotCount) !== Number(remoteItem.class_count)) {
      diffs.push('Class 本地 ' + local.slotCount + ' ≠ 索引 ' + remoteItem.class_count);
    }
    if (local.tokenCount !== undefined && remoteItem.token_count !== undefined && remoteItem.token_count !== null &&
      Number(local.tokenCount) !== Number(remoteItem.token_count)) {
      diffs.push('Token 数 本地 ' + local.tokenCount + ' ≠ 索引 ' + remoteItem.token_count);
    }
    if (diffs.length) return { status: 'warn', detail: diffs.join('；') };
    return {
      status: 'ok',
      detail: '已收录 · classes ' + remoteItem.class_count + ' · token ' + remoteItem.token_count
    };
  }

  // ---------------- 并发池 ----------------

  function runPool(tasks, limit, onProgress) {
    return new Promise(function (resolve) {
      var n = tasks.length;
      if (!n) { resolve([]); return; }
      var results = new Array(n);
      var idx = 0;
      var done = 0;
      var running = 0;
      var finished = false;
      function next() {
        if (finished) return;
        if (done === n) { finished = true; resolve(results); return; }
        while (running < limit && idx < n) {
          (function (i) {
            var task = tasks[i];
            running++;
            Promise.resolve().then(function () { return task(); }).then(function (r) {
              results[i] = r;
            }).catch(function (e) {
              results[i] = { status: 'err', detail: '任务异常：' + String((e && e.message) || e) };
            }).then(function () {
              running--;
              done++;
              if (onProgress) onProgress(done, n);
              next();
            });
          })(idx++);
        }
      }
      next();
    });
  }

  // ---------------- 渲染 ----------------

  function statusPill(status) {
    if (status === 'ok') return explorerPill('一致', 'ok');
    if (status === 'warn') return explorerPill('有差异', 'warn');
    if (status === 'miss') return explorerPill('未收录', 'err');
    return explorerPill('请求失败', 'err');
  }

  function renderCheck() {
    var body = document.getElementById('explorerCheckBody');
    if (!body) return;
    var runBtn = document.getElementById('explorerCheckRunBtn');
    var clearBtn = document.getElementById('explorerCheckClearBtn');
    var dsId = (typeof seedOv4 !== 'undefined' && seedOv4) ? (seedOv4.dsId || '') : '';
    var model = (typeof seedOv4 !== 'undefined' && seedOv4) ? seedOv4.model : null;
    if (clearBtn) clearBtn.style.display = checkState.results ? '' : 'none';
    if (runBtn) {
      runBtn.disabled = !!checkState.running;
      runBtn.textContent = checkState.running ? '核对中…' : '核对';
    }
    if (!dsId || !model) {
      body.innerHTML = explorerEmptyHtml('尚无活跃数据集', '先到「生成」页播种一个数据集，再回到这里核对 scan 索引是否已收录。');
      return;
    }
    if (checkState.running) {
      body.innerHTML = '<div class="explorer-check-sum"><span id="explorerCheckProgress" class="muted small">核对中 ' +
        checkState.progress.done + ' / ' + checkState.progress.total + '…</span></div>' + explorerSkeletonHtml(3);
      return;
    }
    if (!checkState.results) {
      var counts = (model.accounts ? model.accounts.length : 0) + ' 账号 · ' +
        (model.tokens ? model.tokens.length : 0) + ' 代币 · ' +
        (model.sfts ? model.sfts.length : 0) + ' SFT';
      body.innerHTML = '<p class="hint" style="margin:0">当前数据集（' + explorerEsc(dsId) + '）：' + explorerEsc(counts) +
        '。点右上角「核对」，抽样账户并逐个核对代币 / SFT 是否已被 scan 索引收录、元数据是否一致。</p>';
      return;
    }
    var res = checkState.results;
    var cnt = { ok: 0, warn: 0, miss: 0, err: 0 };
    res.forEach(function (r) { if (cnt[r.status] === undefined) cnt[r.status] = 0; cnt[r.status]++; });
    var rows = '';
    res.forEach(function (r) {
      var addrHtml = r.address
        ? '<span class="explorer-mono">' + explorerEsc(explorerAddrShort(r.address)) + '</span> ' +
          '<button type="button" class="explorer-copy" data-copy="' + explorerEsc(r.address) + '">复制</button>'
        : '—';
      rows += '<tr>' +
        '<td>' + explorerEsc(r.kind) + '</td>' +
        '<td>' + explorerEsc(r.name || '—') + '</td>' +
        '<td>' + addrHtml + '</td>' +
        '<td>' + statusPill(r.status) + '</td>' +
        '<td>' + explorerEsc(r.detail || '') + '</td>' +
        '</tr>';
    });
    var at = new Date(checkState.at);
    function p2(x) { return x < 10 ? '0' + x : '' + x; }
    body.innerHTML = '<div class="explorer-check-sum">' +
      explorerPill('一致 ' + cnt.ok, 'ok') +
      explorerPill('有差异 ' + cnt.warn, cnt.warn ? 'warn' : 'mute') +
      explorerPill('未收录 ' + cnt.miss, cnt.miss ? 'err' : 'mute') +
      explorerPill('请求失败 ' + cnt.err, cnt.err ? 'err' : 'mute') +
      '<span class="muted small">核对时间 ' + p2(at.getHours()) + ':' + p2(at.getMinutes()) + ':' + p2(at.getSeconds()) + '</span>' +
      '<button type="button" class="btn btn-sm" id="explorerCheckOpenExplorer">去「链上浏览」概览 →</button>' +
      '</div>' +
      explorerTableHtml(['类型', '对象', '地址', '结果', '说明'], rows, 'explorer-check-tbl');
  }

  // ---------------- 执行核对 ----------------

  function buildTasks(model) {
    var tasks = [];
    var accts = (model.accounts || []).filter(function (a) { return a && a.address; }).slice(0, 8);
    accts.forEach(function (a) {
      tasks.push(function () {
        return scanFetch('/index/account/' + encodeURIComponent(a.address)).then(function (d) {
          var info = (d && (d.mil_info || d)) || null;
          var r = explorerCheckCompareAccount(a, info ? { rpc_account: info.rpc_account, tx_count: info.tx_count } : null);
          return { kind: '账户', name: a.name + (a.alias ? ' (' + a.alias + ')' : ''), address: a.address, status: r.status, detail: r.detail };
        }).catch(function (err) {
          return { kind: '账户', name: a.name, address: a.address, status: 'err', detail: '请求失败：' + ((err && err.message) || err) };
        });
      });
    });
    (model.tokens || []).forEach(function (t) {
      if (!t || !t.address) return;
      tasks.push(function () {
        return scanFetch('/index/token_list', { token: t.address }).then(function (d) {
          var item = (d && d.list && d.list[0]) || null;
          var r = explorerCheckCompareToken(t, item);
          return { kind: '代币', name: (t.symbol || t.name || '—') + (t.name && t.symbol ? ' · ' + t.name : ''), address: t.address, status: r.status, detail: r.detail };
        }).catch(function (err) {
          return { kind: '代币', name: t.symbol || t.name || '—', address: t.address, status: 'err', detail: '请求失败：' + ((err && err.message) || err) };
        });
      });
    });
    (model.sfts || []).forEach(function (s) {
      if (!s || !s.address) return;
      tasks.push(function () {
        return scanFetch('/index/sft_list', { sft: s.address }).then(function (d) {
          var item = (d && d.list && d.list[0]) || null;
          var r = explorerCheckCompareSft(s, item);
          return { kind: 'SFT', name: s.symbol || s.key || '—', address: s.address, status: r.status, detail: r.detail };
        }).catch(function (err) {
          return { kind: 'SFT', name: s.symbol || s.key || '—', address: s.address, status: 'err', detail: '请求失败：' + ((err && err.message) || err) };
        });
      });
    });
    return tasks;
  }

  function runCheck() {
    if (checkState.running) return;
    var model = (typeof seedOv4 !== 'undefined' && seedOv4) ? seedOv4.model : null;
    if (!model || !((model.accounts && model.accounts.length) || (model.tokens && model.tokens.length) || (model.sfts && model.sfts.length))) {
      if (typeof showToast === 'function') showToast('当前数据集没有可核对的对象', 'warning');
      return;
    }
    var tasks = buildTasks(model);
    if (!tasks.length) {
      if (typeof showToast === 'function') showToast('当前数据集缺少地址，暂无可核对项', 'warning');
      return;
    }
    checkState.running = true;
    checkState.results = null;
    checkState.progress = { done: 0, total: tasks.length };
    renderCheck();
    runPool(tasks, 5, function (done, total) {
      checkState.progress.done = done;
      var el = document.getElementById('explorerCheckProgress');
      if (el) el.textContent = '核对中 ' + done + ' / ' + total + '…';
    }).then(function (results) {
      checkState.results = results;
      checkState.at = Date.now();
      checkState.running = false;
      renderCheck();
      if (typeof explorerTouchUpdated === 'function') explorerTouchUpdated();
    });
  }

  function explorerCheckOnSeedDataset() {
    var dsId = (typeof seedOv4 !== 'undefined' && seedOv4) ? (seedOv4.dsId || '') : '';
    if (checkState.dsId !== dsId) {
      checkState.dsId = dsId;
      checkState.results = null;
      checkState.at = 0;
    }
    renderCheck();
  }

  function initCheck() {
    var runBtn = document.getElementById('explorerCheckRunBtn');
    if (runBtn) runBtn.addEventListener('click', runCheck);
    var clearBtn = document.getElementById('explorerCheckClearBtn');
    if (clearBtn) {
      clearBtn.addEventListener('click', function () {
        checkState.results = null;
        checkState.at = 0;
        renderCheck();
      });
    }
    var body = document.getElementById('explorerCheckBody');
    if (body) {
      body.addEventListener('click', function (ev) {
        var t = ev.target;
        if (t && t.id === 'explorerCheckOpenExplorer') explorerGo('#explorer/overview');
      });
    }
    renderCheck();
  }

  window.explorerCheckCompareAccount = explorerCheckCompareAccount;
  window.explorerCheckCompareToken = explorerCheckCompareToken;
  window.explorerCheckCompareSft = explorerCheckCompareSft;
  window.explorerCheckOnSeedDataset = explorerCheckOnSeedDataset;
  window.explorerCheckRender = renderCheck;
  window.explorerCheckRun = runCheck;
  window.explorerCheckRunPool = runPool;

  if (typeof document !== 'undefined') {
    if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', initCheck);
    else initCheck();
  }
})();