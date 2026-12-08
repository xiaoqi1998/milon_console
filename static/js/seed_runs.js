// static/js/seed_runs.js
// 执行记录页:job 已落盘,服务重启后仍可查。点一条看 stages/logs/report。

function seedFmtTime(ms) {
  if (!ms) return '-';
  var d = new Date(ms);
  function p(n) { return n < 10 ? '0' + n : '' + n; }
  return d.getFullYear() + '-' + p(d.getMonth() + 1) + '-' + p(d.getDate()) +
    ' ' + p(d.getHours()) + ':' + p(d.getMinutes()) + ':' + p(d.getSeconds());
}

// seedStatusLabel 状态列按 counts 显示中文(后端状态枚举不再直接外露)。
// completed_with_errors 现在只表示「确有失败」;只有延后时是 completed + counts.deferred>0。
function seedStatusLabel(status, counts) {
  if (status === 'running') return '运行中';
  if (status === 'failed') return '失败';
  if (status === 'completed_with_errors') return '有失败';
  if (status === 'completed') {
    return (counts && counts.deferred > 0) ? '完成 · 有延后' : '完成';
  }
  return status || '-';
}

function seedLoadRuns() {
  apiFetch('/api/tool/seed/runs?limit=20').then(function (r) { return r.json(); }).then(function (body) {
    if (!body.success) { showToast(body.message || '执行记录加载失败', 'error'); return; }
    seedRenderRuns(body.data || []);
  }).catch(function (err) {
    showToast('执行记录加载失败: ' + err.message, 'error');
  });
}

function seedRenderRuns(list) {
  var box = document.getElementById('seedRunsList');
  var stat = document.getElementById('seedRunsStat');
  if (!box) return;
  if (stat) stat.textContent = list.length + ' 条(保留 7 天)';
  if (list.length === 0) {
    box.innerHTML = '<div class="vc-card-desc">暂无执行记录</div>';
    return;
  }
  var html = '<table class="seed-tree-table"><thead><tr>' +
    '<th>开始时间</th><th>状态</th><th>数据集</th><th>预设</th><th>操作</th>' +
    '</tr></thead><tbody>';
  list.forEach(function (r) {
    html += '<tr><td>' + seedFmtTime(r.startedAt) + '</td>' +
      '<td>' + seedStatusLabel(r.status, r.counts) + '</td>' +
      '<td><code>' + (r.datasetId || '-') + '</code></td>' +
      '<td>' + (r.preset || '-') + '</td>' +
      '<td><button class="btn btn-secondary btn-sm seed-run-open" data-job="' +
      r.jobId + '">查看</button></td></tr>';
  });
  html += '</tbody></table>';
  box.innerHTML = html;
  box.querySelectorAll('.seed-run-open').forEach(function (btn) {
    btn.addEventListener('click', function () {
      seedOpenRun(btn.getAttribute('data-job'));
    });
  });
}

function seedOpenRun(jobId) {
  var box = document.getElementById('seedRunDetail');
  if (!box) return;
  box.style.display = 'block';
  box.textContent = '加载中…';
  apiFetch('/api/tool/seed/status/' + encodeURIComponent(jobId))
    .then(function (r) { return r.json(); }).then(function (body) {
      if (!body.success) { box.textContent = '加载失败: ' + (body.message || ''); return; }
      var snap = body.data;
      var lines = [
        'job: ' + (snap.id || jobId),
        '状态: ' + (snap.status || '-'),
        '数据集: ' + (snap.datasetId || '-'),
        '开始: ' + seedFmtTime(snap.startedAt),
        '结束: ' + seedFmtTime(snap.finishedAt),
      ];
      if (snap.error) lines.push('错误: ' + snap.error);
      if (snap.stages) {
        lines.push('', '=== 已完成阶段 ===');
        Object.keys(snap.stages).forEach(function (mod) {
          lines.push(mod + ': ' + (snap.stages[mod] || []).join(', '));
        });
      }
      if (snap.logs && snap.logs.length) {
        lines.push('', '=== 日志 ===');
        lines.push.apply(lines, snap.logs);
      }
      if (snap.report && snap.report.steps) {
        lines.push('', '=== 步骤明细 ===');
        snap.report.steps.forEach(function (s) {
          lines.push((s.status || '') + ' ' + (s.action || '') +
            (s.target ? ':' + s.target : '') +
            (s.txHash ? ' tx=' + s.txHash : '') +
            (s.detail ? ' ' + s.detail : '') +
            (s.error ? ' ERR: ' + s.error : ''));
        });
      }
      box.textContent = lines.join('\n');
    }).catch(function (err) {
      box.textContent = '加载失败: ' + err.message;
    });
}

if (typeof document !== 'undefined') {
  document.addEventListener('DOMContentLoaded', function () {
    var btn = document.getElementById('seedRunsRefresh');
    if (btn) btn.addEventListener('click', seedLoadRuns);
  });
}
