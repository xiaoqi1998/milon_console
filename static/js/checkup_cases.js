// checkup_cases.js — 体检中心 · 场景用例子视图（L5）：用例列表 / JSON 编辑抽屉 / 单条运行 / 步骤时间线。
(function () {
  'use strict';

  function casesHeadHtml() {
    return '<div class="ck-head">' +
      '<div><h2>场景用例 <span class="ck-sub-inline">L5</span></h2>' +
      '<p class="ck-sub">声明式用例存放于 <code>data/checkup/cases/*.json</code>：步骤分 setup（const / account.forRole）、call（view.call / scan.get / idl.method / sdk.transfer / sdk.approve）、assert（eq / in / gte / contains / exists）。写用例只在 <code>mode=write</code> 时执行，只读运行会直接跳过。保存前服务端会重新校验，非法用例返回 400。</p></div>' +
      '<div class="ck-actions">' +
      '<select id="ckCasesRunMode" class="ck-hist-select" title="运行模式"><option value="readonly">只读运行</option><option value="write">写模式运行</option></select>' +
      '<button class="btn" id="ckCasesRefreshBtn" type="button">刷新</button>' +
      '<button class="btn btn-primary" id="ckCaseNewBtn" type="button">新建用例</button>' +
      '</div></div>' +
      '<div id="ckRunningBanner" class="ck-banner" style="display:none"></div>';
  }

  function casesModeBadge(mode) {
    var m = String(mode || 'readonly');
    var cls = m === 'write' ? 'ck-b-warn' : 'ck-b-pass';
    return '<span class="ck-badge ' + cls + '">' + checkupEsc(m === 'write' ? '写模式' : '只读') + '</span>';
  }

  function casesStepSummary(c) {
    var steps = (c && c.steps) || [];
    var parts = [];
    for (var i = 0; i < steps.length; i++) {
      var s = steps[i] || {};
      if (s.kind === 'setup') parts.push('setup:' + (s.action || ''));
      else if (s.kind === 'assert') parts.push('assert:' + (s.op || ''));
      else parts.push('call:' + (s.action || ''));
    }
    return parts;
  }

  // 用例列表 HTML（纯函数，便于静态测试）
  function casesListHtml(data) {
    var cases = (data && data.cases) || [];
    var errors = (data && data.errors) || [];
    var html = '';
    if (errors.length) {
      html += '<div class="ck-card ck-err-card"><h4>非法用例文件（' + errors.length + '）</h4><ul class="ck-err-list">';
      errors.forEach(function (e) { html += '<li class="ck-mono">' + checkupEsc(e) + '</li>'; });
      html += '</ul></div>';
    }
    if (!cases.length) {
      html += '<div class="ck-empty">暂无场景用例。点击右上角「新建用例」创建第一条；内置只读用例 <code>case.idl.metadata</code> 会在首次加载时自动种入。</div>';
      return html;
    }
    html += '<div class="ck-card"><table class="ck-table"><thead><tr>' +
      '<th>用例 ID</th><th>标题</th><th>模式</th><th>步骤</th><th>操作</th>' +
      '</tr></thead><tbody>';
    cases.forEach(function (c) {
      var id = String(c.id || '');
      var stepText = casesStepSummary(c).join(' → ');
      if (stepText.length > 72) stepText = stepText.slice(0, 70) + '…';
      html += '<tr data-ck-case-row="' + checkupEsc(id) + '">' +
        '<td class="ck-mono">' + checkupEsc(id) + '</td>' +
        '<td>' + checkupEsc(c.title || '') + '</td>' +
        '<td>' + casesModeBadge(c.mode) + '</td>' +
        '<td class="ck-mono muted" title="' + checkupEsc(casesStepSummary(c).join(' → ')) + '">' +
        checkupEsc(((c.steps || []).length) + ' 步 · ' + stepText) + '</td>' +
        '<td class="ck-row-acts">' +
        '<button class="btn btn-sm btn-primary" type="button" data-ck-run="' + checkupEsc(id) + '">运行</button>' +
        '<button class="btn btn-sm" type="button" data-ck-edit="' + checkupEsc(id) + '">编辑</button>' +
        '<button class="btn btn-sm" type="button" data-ck-del="' + checkupEsc(id) + '">删除</button>' +
        '</td></tr>';
    });
    html += '</tbody></table></div>';
    return html;
  }

  function casesValidateText(text) {
    var obj;
    try {
      obj = JSON.parse(String(text || ''));
    } catch (e) {
      return { ok: false, error: 'JSON 解析失败: ' + ((e && e.message) || e) };
    }
    if (!obj || typeof obj !== 'object' || Array.isArray(obj)) {
      return { ok: false, error: '用例必须是 JSON 对象' };
    }
    if (!obj.id || !String(obj.id).trim()) return { ok: false, error: '缺少 id' };
    if (!/^[A-Za-z0-9._-]{1,80}$/.test(String(obj.id))) return { ok: false, error: 'id 只能含字母数字 . _ - 且 ≤80 字符' };
    if (!obj.title || !String(obj.title).trim()) return { ok: false, error: '缺少 title' };
    if (!Array.isArray(obj.steps) || !obj.steps.length) return { ok: false, error: 'steps 必须是非空数组' };
    var allowedOps = { eq: 1, in: 1, gte: 1, contains: 1, exists: 1 };
    var allowedRead = { 'view.call': 1, 'scan.get': 1, 'idl.method': 1 };
    var allowedWrite = { 'sdk.transfer': 1, 'sdk.approve': 1 };
    for (var i = 0; i < obj.steps.length; i++) {
      var s = obj.steps[i] || {};
      var kind = s.kind || 'call';
      if (kind === 'assert') {
        if (!allowedOps[String(s.op || '')]) return { ok: false, error: '步骤 ' + (i + 1) + ': 未知断言 op "' + (s.op || '') + '"' };
        if (!s.target) return { ok: false, error: '步骤 ' + (i + 1) + ': assert 缺少 target' };
      } else if (kind === 'setup') {
        var sa = String(s.action || '').toLowerCase();
        if (sa !== 'const' && sa !== 'account.forrole') return { ok: false, error: '步骤 ' + (i + 1) + ': setup 未知 action "' + (s.action || '') + '"' };
        if (!s.as) return { ok: false, error: '步骤 ' + (i + 1) + ': setup 缺少 as' };
      } else if (kind === 'call') {
        var act = String(s.action || '');
        if (!allowedRead[act] && !allowedWrite[act]) return { ok: false, error: '步骤 ' + (i + 1) + ': 未知 action "' + act + '"' };
      } else {
        return { ok: false, error: '步骤 ' + (i + 1) + ': 未知 kind "' + kind + '"' };
      }
    }
    return { ok: true, value: obj };
  }

  function casesEditorHtml(c) {
    var preset = c || { id: '', title: '', mode: 'readonly', steps: [{ kind: 'setup', action: 'const', as: 'n', value: '1' }, { kind: 'assert', op: 'eq', target: 'n', value: '1' }] };
    var json = '';
    try { json = JSON.stringify(preset, null, 2); } catch (e) { json = '{}'; }
    return '<div class="ck-card ck-case-editor" id="ckCaseEditor">' +
      '<div class="ck-case-editor-head"><h4>' + (c ? '编辑用例 <span class="ck-mono">' + checkupEsc(c.id) + '</span>' : '新建用例') + '</h4>' +
      '<div class="ck-actions"><button class="btn btn-sm" type="button" id="ckCaseCancelBtn">取消</button>' +
      '<button class="btn btn-sm btn-primary" type="button" id="ckCaseSaveBtn">校验并保存</button></div></div>' +
      '<textarea id="ckCaseEditorText" class="ck-case-textarea" spellcheck="false" rows="16">' + checkupEsc(json) + '</textarea>' +
      '<div id="ckCaseEditorMsg" class="ck-case-msg muted">JSON 会在浏览器侧先做基础校验，保存时服务端再做完整校验。</div>' +
      '</div>';
  }

  function casesStepRowHtml(s, i) {
    var mark = s.Skipped ? '⏭' : (s.OK ? '✓' : '✗');
    var cls = s.Skipped ? 'ck-step-skip' : (s.OK ? 'ck-step-ok' : 'ck-step-bad');
    var name = s.Kind === 'assert'
      ? ('assert ' + (s.Op || '') + ' ' + (s.Target || ''))
      : (s.Kind + ' ' + (s.Action || ''));
    var detail = s.Detail || s.Error || '';
    var actual = s.Actual !== undefined && s.Actual !== null ? String(s.Actual) : '';
    var expected = s.Expected !== undefined && s.Expected !== null ? String(s.Expected) : '';
    var out = '<li class="ck-step ' + cls + '">' +
      '<span class="ck-step-mark">' + mark + '</span>' +
      '<span class="ck-step-idx">#' + (s.Index || (i + 1)) + '</span>' +
      '<span class="ck-step-name ck-mono">' + checkupEsc(name) + '</span>';
    if (actual) out += '<span class="ck-step-kv">实际 <b class="ck-mono">' + checkupEsc(actual.length > 80 ? actual.slice(0, 78) + '…' : actual) + '</b></span>';
    if (expected) out += '<span class="ck-step-kv">期望 <b class="ck-mono">' + checkupEsc(expected) + '</b></span>';
    if (detail) out += '<span class="ck-step-detail">' + checkupEsc(detail) + '</span>';
    if (s.DurationMs) out += '<span class="ck-step-ms muted">' + checkupEsc(checkupFmtMs(s.DurationMs)) + '</span>';
    out += '</li>';
    return out;
  }

  // 单条用例运行结果 → 步骤时间线（纯函数）
  function casesTimelineHtml(item) {
    if (!item || !item.id) return '<div class="ck-empty">尚未运行任何用例。</div>';
    var ev = item.evidence || {};
    var steps = ev.steps || [];
    var html = '<div class="ck-card ck-case-result">' +
      '<div class="ck-case-result-head">' + checkupItemBadgeHtml(item) +
      '<span class="ck-mono">' + checkupEsc(item.id) + '</span>' +
      '<span>' + checkupEsc(item.title || '') + '</span>' +
      '<span class="muted">' + checkupEsc(item.conclusion || '') + '</span></div>';
    if (!steps.length) {
      html += '<div class="ck-empty">' + checkupEsc(item.conclusion || '无可展示步骤') + '</div>';
      if (ev.reason) html += '<div class="muted">原因: ' + checkupEsc(ev.reason) + '</div>';
    } else {
      html += '<ol class="ck-steps">';
      steps.forEach(function (s, i) { html += casesStepRowHtml(s, i); });
      html += '</ol>';
      html += '<div class="ck-case-result-foot muted">用时 ' + checkupEsc(checkupFmtMs(ev.durationMs || 0)) +
        ' · 检查时间 ' + checkupEsc(checkupFmtTime(ev.checkedAt)) +
        ' · <button class="btn btn-sm ck-ev-toggle" type="button">证据 JSON</button></div>';
      html += '<div class="ck-ev-row" style="display:none"><pre class="ck-pre">' + checkupEsc(JSON.stringify(ev, null, 2)) + '</pre></div>';
    }
    html += '</div>';
    return html;
  }

  var casesState = { list: [], editingId: '' };

  function casesShowEditor(c) {
    var host = document.getElementById('ckCaseEditorHost');
    if (!host) return;
    casesState.editingId = c ? String(c.id || '') : '';
    host.innerHTML = casesEditorHtml(c);
    var cancel = document.getElementById('ckCaseCancelBtn');
    if (cancel) cancel.addEventListener('click', function () { host.innerHTML = ''; casesState.editingId = ''; });
    var save = document.getElementById('ckCaseSaveBtn');
    if (save) save.addEventListener('click', function () {
      var ta = document.getElementById('ckCaseEditorText');
      var msg = document.getElementById('ckCaseEditorMsg');
      var res = casesValidateText(ta ? ta.value : '');
      if (!res.ok) {
        if (msg) { msg.textContent = res.error; msg.className = 'ck-case-msg ck-err'; }
        return;
      }
      var isNew = !casesState.editingId;
      var url = isNew ? '/cases' : '/cases/' + encodeURIComponent(res.value.id);
      save.disabled = true;
      checkupApi(url, {
        method: isNew ? 'POST' : 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(res.value)
      }).then(function () {
        if (typeof showToast === 'function') showToast('用例已保存', 'success');
        host.innerHTML = '';
        casesState.editingId = '';
        loadCases();
      }).catch(function (err) {
        save.disabled = false;
        var m = (err && err.body && err.body.message) || (err && err.message) || String(err);
        if (msg) { msg.textContent = '保存失败: ' + m; msg.className = 'ck-case-msg ck-err'; }
      });
    });
    var ta = document.getElementById('ckCaseEditorText');
    if (ta) ta.focus();
  }

  function casesRunOne(id) {
    var host = document.getElementById('ckCaseRunHost');
    var modeSel = document.getElementById('ckCasesRunMode');
    var mode = (modeSel && modeSel.value) || 'readonly';
    if (host) host.innerHTML = '<div class="ck-empty">正在运行 ' + checkupEsc(id) + '…</div>';
    checkupApi('/cases/' + encodeURIComponent(id) + '/run', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ mode: mode })
    }).then(function (body) {
      var data = body && body.data;
      var item = (data && data.item) ? data.item : data;
      if (host) host.innerHTML = casesTimelineHtml(item);
    }).catch(function (err) {
      var m = (err && err.body && err.body.message) || (err && err.message) || String(err);
      if (host) host.innerHTML = '<div class="ck-empty ck-err">运行失败: ' + checkupEsc(m) + '</div>';
    });
  }

  function casesRenderList(data) {
    var body = document.getElementById('ckCasesBody');
    if (body) body.innerHTML = casesListHtml(data);
    casesState.list = (data && data.cases) || [];
    var root = document.getElementById('ckCasesBody');
    if (!root) return;
    root.querySelectorAll('[data-ck-run]').forEach(function (btn) {
      btn.addEventListener('click', function () { casesRunOne(btn.getAttribute('data-ck-run')); });
    });
    root.querySelectorAll('[data-ck-edit]').forEach(function (btn) {
      btn.addEventListener('click', function () {
        var id = btn.getAttribute('data-ck-edit');
        var c = casesState.list.filter(function (x) { return String(x.id) === id; })[0];
        if (c) casesShowEditor(c);
      });
    });
    root.querySelectorAll('[data-ck-del]').forEach(function (btn) {
      btn.addEventListener('click', function () {
        var id = btn.getAttribute('data-ck-del');
        if (typeof confirm === 'function' && !confirm('确认删除用例 ' + id + ' ?')) return;
        checkupApi('/cases/' + encodeURIComponent(id), { method: 'DELETE' }).then(function () {
          if (typeof showToast === 'function') showToast('用例已删除', 'success');
          loadCases();
        }).catch(function (err) {
          if (typeof showToast === 'function') showToast('删除失败: ' + ((err && err.message) || err), 'error');
        });
      });
    });
  }

  function loadCases() {
    var body = document.getElementById('ckCasesBody');
    if (body && !body.innerHTML) body.innerHTML = '<div class="ck-empty">正在加载用例列表…</div>';
    return checkupApi('/cases').then(function (resp) {
      casesRenderList((resp && resp.data) || {});
    }).catch(function (err) {
      if (body) body.innerHTML = '<div class="ck-empty ck-err">加载失败: ' + checkupEsc((err && err.message) || err) + '</div>';
    });
  }

  function checkupRenderCases(route, seq) {
    var viewEl = document.getElementById('checkupView');
    if (!viewEl) return;
    viewEl.innerHTML = casesHeadHtml() +
      '<div id="ckCasesBody"></div>' +
      '<div id="ckCaseRunHost"></div>' +
      '<div id="ckCaseEditorHost"></div>';
    var refresh = document.getElementById('ckCasesRefreshBtn');
    if (refresh) refresh.addEventListener('click', function () { loadCases(); });
    var neu = document.getElementById('ckCaseNewBtn');
    if (neu) neu.addEventListener('click', function () { casesShowEditor(null); });
    var timer = setInterval(function () { if (seq !== checkupState.seq) clearInterval(timer); }, 2000);
    loadCases();
    if (checkupState.activeMeta) checkupSetRunning(checkupState.activeMeta);
  }

  window.checkupRenderCases = checkupRenderCases;
  window.checkupCasesListHtml = casesListHtml;
  window.checkupCasesEditorHtml = casesEditorHtml;
  window.checkupCasesTimelineHtml = casesTimelineHtml;
  window.checkupCasesValidateText = casesValidateText;
})();