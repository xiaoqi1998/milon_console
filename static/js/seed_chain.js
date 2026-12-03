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

// seedRenderChainStatus 渲染状态条。
function seedRenderChainStatus(st) {
  var bar = document.getElementById('seedChainBar');
  var dot = document.getElementById('seedChainDot');
  var text = document.getElementById('seedChainText');
  var sub = document.getElementById('seedChainSub');
  if (!bar || !text) return;

  var cls = 'ok';
  var msg = '';
  if (st.resetDetected) {
    cls = 'warn';
    msg = '检测到链已重置(创世哈希变化),本地旧记录已清空(' +
      (st.clearedStages || 0) + ' 条)';
  } else if (!st.hasSeedData) {
    cls = 'warn';
    msg = '本链尚无测试数据';
  } else {
    msg = '本链数据已就绪';
  }
  bar.classList.toggle('reset', !!st.resetDetected);
  if (dot) dot.className = 'seed-chain-dot ' + cls;
  if (text) text.textContent = msg;

  if (sub) {
    var parts = [
      'chainId ' + st.chainId,
      '高度 ' + st.blockHeight,
      '创世 ' + seedShortHash(st.genesisHash),
      '创世时间 ' + seedChainFmtTime(st.genesisTimeMs),
    ];
    if (st.resetDetected && st.lastSeenGenesisHash) {
      parts.push('上次创世 ' + seedShortHash(st.lastSeenGenesisHash));
    }
    parts.push(st.suggestion || '');
    sub.textContent = parts.filter(Boolean).join(' · ');
  }
}

// seedLoadChainStatus 拉取 /chain-status 并渲染。
function seedLoadChainStatus() {
  var text = document.getElementById('seedChainText');
  if (text) text.textContent = '检测链状态中…';
  apiFetch('/api/tool/seed/chain-status').then(function (r) { return r.json(); }).then(function (body) {
    if (!body.success) {
      var dot = document.getElementById('seedChainDot');
      if (dot) dot.className = 'seed-chain-dot err';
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
    var dot = document.getElementById('seedChainDot');
    if (dot) dot.className = 'seed-chain-dot err';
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
  }).catch(function () {});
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
      if (en && en.checked) seedSaveAutoConfig();
    });
    seedLoadAutoConfig();
    seedLoadChainStatus();
  });
}
