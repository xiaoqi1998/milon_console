// static/js/seed_chain.js
// 链重置检测 UI:显示创世哈希/创世时间,检测到新创世时提示并支持自动生成。

var seedChainLastStatus = null;

function seedChainFmtTime(ms) {
  if (!ms) return '未知';
  var d = new Date(ms);
  function p(n) { return n < 10 ? '0' + n : '' + n; }
  return d.getFullYear() + '-' + p(d.getMonth() + 1) + '-' + p(d.getDate()) +
    ' ' + p(d.getHours()) + ':' + p(d.getMinutes()) + ':' + p(d.getSeconds());
}

function seedShortHash(h) {
  if (!h) return '未知(节点不提供)';
  return h.length > 16 ? h.slice(0, 16) + '…' : h;
}

// seedChainBadge 链状态徽标:检测中 / 失败 / 就绪都走它(#seedChainDot 原来是圆点,现在整枚当徽标用)
function seedChainBadge(cls, msg) {
  var dot = document.getElementById('seedChainDot');
  if (dot) { dot.className = 'seed-pill ' + cls; dot.textContent = msg; }
}

// seedRenderChainStatus 渲染右栏「链状态」卡:徽标 + 键值行(键值行沿用 #seedChainSub)。
function seedRenderChainStatus(st) {
  var bar = document.getElementById('seedChainBar');
  var text = document.getElementById('seedChainText');
  var sub = document.getElementById('seedChainSub');
  if (!bar || !text) return;

  var cls = 'b-ok';
  var msg = '数据已就绪';
  if (st.resetDetected) {
    cls = 'b-warn';
    msg = '链已重置';
  } else if (!st.hasSeedData) {
    cls = 'b-warn';
    msg = '本链尚无数据';
  }
  bar.classList.toggle('reset', !!st.resetDetected);
  seedChainBadge(cls, msg);
  text.textContent = st.resetDetected
    ? '检测到链已重置(创世哈希变化),本地旧记录已清空(' + (st.clearedStages || 0) + ' 条)'
    : (st.hasSeedData ? '本链数据已就绪' : '本链尚无测试数据');

  if (sub) {
    var rows = [
      ['网络', 'chainId ' + seedEsc(st.chainId)],
      ['高度', seedEsc(st.blockHeight)],
      ['创世', seedEsc(seedChainFmtTime(st.genesisTimeMs))],
      ['创世哈希', '<span class="mono">' + seedEsc(seedShortHash(st.genesisHash)) + '</span>'],
    ];
    if (st.resetDetected && st.lastSeenGenesisHash) {
      rows.push(['上次创世', '<span class="mono">' + seedEsc(seedShortHash(st.lastSeenGenesisHash)) + '</span>']);
    }
    // 「建议」行只在未就绪 / 已重置时显示:就绪时它就是「无需重建」,与徽标重复
    if ((!st.hasSeedData || st.resetDetected) && st.suggestion) rows.push(['建议', seedEsc(st.suggestion)]);
    sub.innerHTML = rows.map(function (r) { return '<dt>' + r[0] + '</dt><dd>' + r[1] + '</dd>'; }).join('');
  }
}

// seedLoadChainStatus 拉取 /chain-status 并渲染。
function seedLoadChainStatus() {
  var text = document.getElementById('seedChainText');
  if (text) text.textContent = '检测链状态中…';
  seedChainBadge('b-mute', '检测中…');
  apiFetch('/api/tool/seed/chain-status').then(function (r) { return r.json(); }).then(function (body) {
    if (!body.success) {
      seedChainBadge('b-err', '检测失败');
      if (text) text.textContent = '检测失败: ' + (body.message || '未知错误');
      return;
    }
    seedChainLastStatus = body.data;
    seedRenderChainStatus(body.data);
    if (body.data.resetDetected) {
      showToast('检测到链已重置,本地旧数据已清空', 'warning');
      if (typeof refreshSeedOverview === 'function') refreshSeedOverview();
    }
  }).catch(function (err) {
    seedChainBadge('b-err', '检测失败');
    if (text) text.textContent = '检测失败: ' + err.message;
  });
}

function seedLoadAutoConfig() {
  apiFetch('/api/tool/seed/auto').then(function (r) { return r.json(); }).then(function (body) {
    if (!body.success) return;
    var en = document.getElementById('seedAutoEnabled');
    var pr = document.getElementById('seedAutoPreset');
    if (en) en.checked = !!body.data.enabled;
    if (pr && body.data.preset) pr.value = body.data.preset;
    seedSyncAutoSeg();
  }).catch(function () {});
}

var SEED_AUTO_HINTS = {
  minimal: '检测到创世哈希变化 → 清空本地记录 → 按极简重建(约 1 分钟)。',
  standard: '检测到创世哈希变化 → 清空本地记录 → 按标准重建(约 6 分钟)。',
  full: '检测到创世哈希变化 → 清空本地记录 → 按全量重建(约 57 分钟,736 笔)。',
};

// seedSyncAutoSeg 分段按钮 ↔ 原生 select(#seedAutoPreset 仍是值的来源,只是不再直接露出)
function seedSyncAutoSeg() {
  var pr = document.getElementById('seedAutoPreset');
  if (!pr) return;
  document.querySelectorAll('#seedAutoSeg button').forEach(function (b) {
    b.classList.toggle('active', b.getAttribute('data-preset') === pr.value);
  });
  var hint = document.getElementById('seedAutoHint');
  if (hint) hint.textContent = SEED_AUTO_HINTS[pr.value] || '';
}

function seedSaveAutoConfig() {
  var en = document.getElementById('seedAutoEnabled');
  var pr = document.getElementById('seedAutoPreset');
  var payload = {
    enabled: !!(en && en.checked),
    preset: pr ? pr.value : 'standard',
  };
  apiFetch('/api/tool/seed/auto', {
    method: 'POST', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  }).then(function (r) { return r.json(); }).then(function (body) {
    if (!body.success) throw new Error(body.message || '保存失败');
    showToast(payload.enabled
      ? '已开启自动生成(检测到新创世时按 ' + payload.preset + ' 重建)'
      : '已关闭自动生成', 'success');
  }).catch(function (err) {
    showToast('保存失败: ' + err.message, 'error');
  });
}

function seedChainResetLocal() {
  if (!confirm('确定清空本地测试数据记录?\n\n只删本地记录(状态/登记表/执行记录),链上数据不受影响。')) return;
  apiFetch('/api/tool/seed/chain-reset', { method: 'POST' }).then(function (r) { return r.json(); }).then(function (body) {
    if (!body.success) throw new Error(body.message || '清空失败');
    showToast('已清空 ' + (body.data.clearedStages || 0) + ' 条本地记录', 'success');
    seedLoadChainStatus();
    if (typeof refreshSeedOverview === 'function') refreshSeedOverview();
  }).catch(function (err) {
    showToast('清空失败: ' + err.message, 'error');
  });
}

if (typeof document !== 'undefined') {
  document.addEventListener('DOMContentLoaded', function () {
    if (!document.getElementById('seedChainBar')) return;
    var refresh = document.getElementById('seedChainRefresh');
    if (refresh) refresh.addEventListener('click', seedLoadChainStatus);
    var reset = document.getElementById('seedChainReset');
    if (reset) reset.addEventListener('click', seedChainResetLocal);
    var en = document.getElementById('seedAutoEnabled');
    if (en) en.addEventListener('change', seedSaveAutoConfig);
    var pr = document.getElementById('seedAutoPreset');
    if (pr) pr.addEventListener('change', function () {
      seedSyncAutoSeg();
      if (en && en.checked) seedSaveAutoConfig();
    });
    document.querySelectorAll('#seedAutoSeg button').forEach(function (b) {
      b.addEventListener('click', function () {
        pr.value = b.getAttribute('data-preset');
        seedSyncAutoSeg();
        if (en && en.checked) seedSaveAutoConfig();
      });
    });
    seedSyncAutoSeg();
    seedLoadAutoConfig();
    seedLoadChainStatus();
  });
}
