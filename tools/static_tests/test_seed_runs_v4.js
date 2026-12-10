// tools/static_tests/test_seed_runs_v4.js
// 用法: node tools/static_tests/test_seed_runs_v4.js
// 执行记录表格化:耗时 / 步骤分组 / 行内展开明细 / 两行结构(主行 + 展开行)/ 点行展开与收起 / 列表刷新后恢复展开。
const fs = require('fs');
const path = require('path');
const ROOT = path.join(__dirname, '..', '..');
const read = (p) => fs.readFileSync(path.join(ROOT, p), 'utf8');

let failed = 0;
function check(name, cond, detail) {
  if (cond) console.log('  ok  ' + name);
  else { failed++; console.error('FAIL  ' + name + (detail ? '\n      ' + detail : '')); }
}
// 挂起保护:async 流程没走到收尾时 node 会以 0 退出,断言失败了却报成功
let finished = false;
process.on('exit', (code) => { if (!finished && code === 0) process.exitCode = 1; });

const html = read('static/index.html');
eval(read('static/js/seed_shell.js'));            // seedEsc / seedBadgeClass / seedPresetName / seedFmtDuration
const runsSrc = read('static/js/seed_runs.js');
eval(runsSrc);                                     // document 还没定义:末尾的初始化守卫不触发

// ---------- 纯函数 ----------
check('耗时:结束时间 - 开始时间', seedRunDurationMs({ startedAt: 1000, finishedAt: 5000 }) === 4000);
check('耗时:未结束 / 缺值 → null', seedRunDurationMs({ startedAt: 1000, finishedAt: 0 }) === null &&
  seedRunDurationMs({ startedAt: 1000 }) === null && seedRunDurationMs(null) === null);

const steps = [
  { status: 'ok', action: 'acct.faucet', target: 'test01' },
  { status: 'failed', action: 'sft.slot', target: 'set01|merge', error: 'x' },
  { status: 'fatal', action: 'acct.faucet', target: 'admin' },
  { status: 'deferred', action: 'vest.claim', target: 'vp01' },
  { status: 'expected', action: 'tx.expect_fail', target: 'f1' },
  { status: 'skipped', action: 'acct.faucet', target: 'test02', label: '领水', detail: '余额充足' },
  { status: 'skipped', action: 'acct.faucet', target: 'test03', label: '领水', detail: '余额充足' },
  { status: 'skipped', action: 'tok.create', target: 'ST01', label: '建代币', detail: '链端幂等命中' },
];
const g = seedGroupSteps(steps);
check('分组:failed 与 fatal 都进失败组', g.failed.length === 2 && g.failed[0].action === 'sft.slot' && g.failed[1].status === 'fatal', JSON.stringify(g.failed.map((s) => s.status)));
check('分组:延后', g.deferred.length === 1 && g.deferred[0].target === 'vp01');
check('分组:跳过按「标签(原因)」聚合并按数量降序', g.skipped.length === 2 && g.skipped[0].text === '领水(余额充足)' &&
  g.skipped[0].count === 2 && g.skipped[1].count === 1, JSON.stringify(g.skipped));
// 降序:先出现的是数量少的那条,聚合后必须排到后面
const gAsc = seedGroupSteps([
  { status: 'skipped', action: 'a', label: '甲', detail: 'x' },
  { status: 'skipped', action: 'b', label: '乙', detail: 'y' },
  { status: 'skipped', action: 'b', label: '乙', detail: 'y' },
  { status: 'skipped', action: 'b', label: '乙', detail: 'y' },
]);
check('分组:数量多的排前面(与出现顺序无关)', gAsc.skipped[0].text === '乙(y)' && gAsc.skipped[0].count === 3 && gAsc.skipped[1].count === 1,
  JSON.stringify(gAsc.skipped));
check('分组:ok 与 expected(预期失败实测)不进任何组', g.other === 0 && !g.failed.concat(g.deferred).some((s) => s.status === 'expected'));
check('分组:未知状态计入 other', seedGroupSteps([{ status: 'weird' }, { status: 'ok' }]).other === 1);
check('分组:空输入', JSON.stringify(seedGroupSteps(null)) === JSON.stringify({ failed: [], deferred: [], skipped: [], other: 0 }));

const snap = {
  id: 'j1', datasetId: 'd1', startedAt: 1000, finishedAt: 5000, configHash: 'c1',
  error: '<img src=x onerror=alert(1)>',
  report: { counts: { total: 9, ok: 1, skipped: 3, deferred: 1, expected: 1, failed: 2 }, steps: steps.concat([{ status: 'failed', action: 'tok.mint', target: 'ST01', error: '<script>alert(1)</script>' }]) },
};
const dh = seedRunDetailHtml(snap);
check('明细:失败的 N 步', dh.indexOf('失败的 3 步') >= 0, dh.slice(0, 200));
check('明细:延后的 N 步', dh.indexOf('延后的 1 步') >= 0);
check('明细:跳过原因聚合', dh.indexOf('领水(余额充足)') >= 0 && dh.indexOf('×2') >= 0);
check('明细:任务概览', dh.indexOf('job <span class="mono">j1</span>') >= 0 && dh.indexOf('数据集 <span class="mono">d1</span>') >= 0 && dh.indexOf('共 9 步') >= 0, dh.slice(0, 260));
check('明细:错误信息与任务级错误都转义', dh.indexOf('<img') < 0 && dh.indexOf('<script') < 0 &&
  dh.indexOf('&lt;img') >= 0 && dh.indexOf('&lt;script') >= 0);
check('明细:失败行带动作与目标', dh.indexOf('set01|merge') >= 0 && dh.indexOf('tok.mint') >= 0);
const clean = seedRunDetailHtml({ id: 'j2', report: { steps: [{ status: 'ok', action: 'a' }, { status: 'expected', action: 'b' }] } });
check('明细:没有失败 / 延后 / 跳过时不出这些小节', clean.indexOf('失败的') < 0 && clean.indexOf('延后的') < 0 && clean.indexOf('跳过的') < 0, clean);
check('明细:总步数 ≤ 60 不折叠', dh.indexOf('<details') < 0);
const many = seedRunDetailHtml({ id: 'j3', report: { steps: Array.from({ length: 80 }, (_, i) => ({ status: 'ok', action: 'a' + i })) } });
check('明细:总步数 > 60 时全部步骤折叠起来', many.indexOf('<details') >= 0 && many.indexOf('全部 80 步') >= 0);
check('明细:空快照', seedRunDetailHtml(null) === '');

const T0 = new Date(2026, 11, 8, 18, 34).getTime();
const list = [
  { jobId: 'j1', status: 'completed', preset: 'standard', startedAt: T0, finishedAt: T0 + 4000, datasetId: 'd1',
    counts: { total: 10, ok: 6, skipped: 1, deferred: 2, expected: 1, failed: 0 } },
  { jobId: 'j2', status: 'completed_with_errors', preset: '', startedAt: T0, finishedAt: T0 + 314000, datasetId: 'd1',
    counts: { total: 212, ok: 103, skipped: 93, deferred: 15, expected: 0, failed: 1 } },
];
const row = seedRunsRowHtml(list[0], 0);
check('行:data-job + 展开箭头', row.indexOf('class="seed-run-main" data-job="j1"') >= 0 && row.indexOf('seed-caret') >= 0, row.slice(0, 120));
check('行:耗时', row.indexOf('4 秒') >= 0, row);
check('行:6 个数值单元格(成功 / 跳过 / 延后 / 预期失败 / 失败 / 耗时)', (row.match(/<td class="num/g) || []).length === 6, String((row.match(/<td class="num/g) || []).length));
check('行:计数各就各位', row.indexOf('<td class="num">6</td><td class="num">1</td><td class="num">2</td><td class="num">1</td><td class="num">0</td>') >= 0, row);
check('行:状态文案与徽标按 counts(completed+deferred>0 → 蓝「待补」)', row.indexOf('完成 · 2 项待补') >= 0 && row.indexOf('seed-pill b-info') >= 0, row);
check('行:预设名', row.indexOf('>标准</td>') >= 0);
const row2 = seedRunsRowHtml(list[1], 1);
check('行:无预设显示自定义', row2.indexOf('>自定义</td>') >= 0);
check('行:失败数非零时标红', row2.indexOf('seed-num-bad') >= 0 && row.indexOf('seed-num-bad') < 0);
check('行:失败列 = failed + fatal', seedRunsRowHtml({ jobId: 'j4', status: 'completed_with_errors', preset: 'full', startedAt: T0, finishedAt: T0 + 1000,
  datasetId: 'd', counts: { failed: 2, fatal: 3 } }, 0).indexOf('<td class="num seed-num-bad">5</td>') >= 0);
check('行:只有 fatal 也标红', seedRunsRowHtml({ jobId: 'j4', status: 'completed_with_errors', preset: 'full', startedAt: T0, finishedAt: T0 + 1000,
  datasetId: 'd', counts: { failed: 0, fatal: 1 } }, 0).indexOf('<td class="num seed-num-bad">1</td>') >= 0);
check('行:长耗时', row2.indexOf('5 分 14 秒') >= 0);
check('行:一个任务两行(主行 + 占位的展开行)', /^<tr class="seed-run-main"[\s\S]*<\/tr><tr class="seed-detail seed-hide" data-detail-for="j1"><td colspan="11"><\/td><\/tr>$/.test(row), row.slice(-120));
check('行:运行中没有耗时', seedRunsRowHtml({ jobId: 'j3', status: 'running', preset: 'full', startedAt: T0, datasetId: 'd', counts: {} }, 0).indexOf('进行中') >= 0);
const evilRow = seedRunsRowHtml({ jobId: 'a"b', status: 'failed', preset: '<x>', datasetId: '<y>', startedAt: T0, counts: {} }, 0);
check('行:转义预设 / 数据集 / 属性', evilRow.indexOf('<x>') < 0 && evilRow.indexOf('<y>') < 0 && evilRow.indexOf('data-job="a&quot;b"') >= 0);

// ---------- 渲染与展开 ----------
const mkCls = (init) => {
  const s = new Set(init);
  return { toggle(c, f) { if (f) s.add(c); else s.delete(c); }, contains(c) { return s.has(c); }, add(c) { s.add(c); }, remove(c) { s.delete(c); } };
};
const mkDetail = (jobId) => {
  const td = { innerHTML: '' };
  return { jobId, classList: mkCls(['seed-detail', 'seed-hide']), td, querySelector: (s) => (s === 'td' ? td : null) };
};
const mkMain = (jobId) => {
  const d = mkDetail(jobId);
  return { jobId, classList: mkCls(['seed-run-main']), detail: d, nextElementSibling: d, getAttribute: (k) => (k === 'data-job' ? jobId : null) };
};
// 容器行列表:与 document.querySelectorAll 一致,返回当前数组的快照(重渲后是新节点,不是同一个数组对象)
const runRows = [];
const mkBox = () => ({
  innerHTML: '', listeners: {}, addEventListener(t, fn) { this.listeners[t] = fn; },
  querySelectorAll: (s) => (s === '.seed-run-main' ? runRows.slice() : []),
});
const nodes = {
  seedRunsList: mkBox(),
  seedRunsStat: { textContent: '' },
  seedRunDetail: { style: { display: 'none' }, textContent: '' },
};
global.document = {
  getElementById: (id) => nodes[id] || null,
  addEventListener() {},
  querySelectorAll: (s) => (s === '.seed-run-main' ? runRows.slice() : []),
};
const toasts = [];
global.showToast = (m, t) => toasts.push([m, t]);

seedRenderRuns([]);
check('空列表:暂无执行记录', nodes.seedRunsList.innerHTML.indexOf('暂无执行记录') >= 0);
seedRenderRuns(list);
const rh = nodes.seedRunsList.innerHTML;
check('列表:表头 11 列', (rh.match(/<th[ >]/g) || []).length === 11, String((rh.match(/<th[ >]/g) || []).length));
check('列表:每个任务两行', (rh.match(/class="seed-run-main"/g) || []).length === 2 && (rh.match(/class="seed-detail seed-hide"/g) || []).length === 2);
check('列表:统计文案', nodes.seedRunsStat.textContent === '2 条(保留 7 天)', nodes.seedRunsStat.textContent);
check('列表:不再有「查看」按钮', rh.indexOf('seed-run-open') < 0);
check('列表:点击走事件委托', typeof nodes.seedRunsList.listeners.click === 'function');
check('列表:「全部步骤」懒渲染走 toggle 事件委托', typeof nodes.seedRunsList.listeners.toggle === 'function');
{
  const before = Object.keys(nodes.seedRunsList.listeners).length;
  seedRenderRuns(list); seedRenderRuns(list);
  check('列表重渲不重复绑定', Object.keys(nodes.seedRunsList.listeners).length === before && before === 2,
    JSON.stringify(Object.keys(nodes.seedRunsList.listeners)));
}
check('展开行 colspan 覆盖整行', rh.indexOf('colspan="11"') >= 0);

// 「全部步骤」懒渲染:>60 步时展开行里只有占位,点开 <details> 才把全部步骤写进去
{
  const big = { id: 'jbig', datasetId: 'd', report: { counts: { total: 80 }, steps: Array.from({ length: 80 }, (_, i) => ({ status: 'ok', action: 'a' + i })) } };
  const bigHtml = seedRunDetailHtml(big);
  check('懒渲染:>60 步时只出占位,不预先生成全部步骤',
    bigHtml.indexOf('data-all-steps="1"') >= 0 && bigHtml.indexOf('全部 80 步(点击展开)') >= 0 && bigHtml.indexOf('a79') < 0, bigHtml.slice(-160));
  check('懒渲染:≤60 步时直接渲染', seedRunDetailHtml({ id: 'js', report: { steps: [{ status: 'ok', action: 'only-one' }] } }).indexOf('only-one') >= 0);
  seedRunsSnaps.jbig = big;
  const details = {
    attrs: { 'data-all-steps': '1' }, innerHTML: '<summary>全部 80 步(点击展开)</summary>',
    getAttribute(k) { return this.attrs[k] == null ? null : this.attrs[k]; },
    removeAttribute(k) { delete this.attrs[k]; },
    closest: (s) => (s === 'tr[data-detail-for]' ? { getAttribute: () => 'jbig' } : null),
  };
  seedRunsLazyAll(details);
  check('懒渲染:点开后补齐全部步骤', details.innerHTML.indexOf('a0') >= 0 && details.innerHTML.indexOf('a79') >= 0 &&
    details.innerHTML.indexOf('全部 80 步(点击收起)') >= 0 && details.getAttribute('data-all-steps') === null);
  const before2 = details.innerHTML;
  seedRunsLazyAll(details);
  check('懒渲染:已渲染过不再重复', details.innerHTML === before2);
  seedRunsLazyAll({ getAttribute: () => null });
  seedRunsLazyAll({ getAttribute: () => '1', closest: () => ({ getAttribute: () => 'unknown' }) });
  check('懒渲染:没有缓存快照的任务不出错', true);
  delete seedRunsSnaps.jbig;
}

(async () => {
  const tick = () => new Promise((r) => setTimeout(r, 0));
  let fetches = [];
  let failNext = false;
  global.apiFetch = (url) => {
    fetches.push(url);
    return Promise.resolve({ json: async () => (failNext ? { success: false, message: '任务不存在' } : { success: true, data: snap }) });
  };
  runRows.length = 0; runRows.push(mkMain('j1'), mkMain('j2'));
  const main1 = runRows[0];

  seedOpenRun('j1');
  await tick(); await tick();
  check('点行展开:取快照并填充展开行', fetches.length === 1 && fetches[0].indexOf('/status/j1') >= 0 &&
    main1.detail.td.innerHTML.indexOf('失败的 3 步') >= 0 && !main1.detail.classList.contains('seed-hide') && main1.classList.contains('seed-open'), JSON.stringify(fetches));
  check('点行展开:原始文本同步到 #seedRunDetail', nodes.seedRunDetail.style.display === 'block' && nodes.seedRunDetail.textContent.indexOf('job: j1') >= 0);

  seedOpenRun('j1');
  check('再点一次收起', main1.detail.classList.contains('seed-hide') && !main1.classList.contains('seed-open'));
  seedOpenRun('j1');
  await tick();
  check('再展开:用缓存的快照,不再请求', !main1.detail.classList.contains('seed-hide') && fetches.length === 1, String(fetches.length));

  // 列表刷新(切到本页 / 任务结束)会重渲:仍应展开的那一条要自动恢复
  runRows.length = 0; runRows.push(mkMain('j1'), mkMain('j2'));
  seedRenderRuns(list);
  const main1b = runRows[0];
  await tick();
  check('列表重渲后恢复展开(有缓存,不再请求)', !main1b.detail.classList.contains('seed-hide') && main1b.detail.td.innerHTML.indexOf('失败的 3 步') >= 0 && fetches.length === 1);
  seedOpenRun('j1');                                   // 收起后重渲不应再自己弹开
  runRows.length = 0; runRows.push(mkMain('j1'), mkMain('j2'));
  seedRenderRuns(list);
  await tick();
  check('收起后列表重渲不再自动弹开', runRows[0].detail.classList.contains('seed-hide') && fetches.length === 1);

  // 右栏点最近任务:列表里还没有这一条(没加载 / 被刷新冲掉)→ 先拉列表,渲染后自动展开
  {
    const realLoad = seedLoadRuns;
    const realRender = seedRenderRuns;
    let loadCalls = 0;
    // 像真实渲染那样:每次 seedRenderRuns 都按列表生成新的行节点
    const renderWithRows = (l) => {
      runRows.length = 0; l.forEach((r) => runRows.push(mkMain(r.jobId)));
      realRender(l);
    };
    global.apiFetch = (url) => {
      fetches.push(url);
      return Promise.resolve({ json: async () => (url.indexOf('/runs') >= 0
        ? { success: true, data: [{ jobId: 'j9', status: 'failed', preset: 'full', startedAt: T0, datasetId: 'd', counts: {} }] }
        : { success: true, data: snap }) });
    };
    // seedLoadRuns 的函数体直接引用全局 seedRenderRuns(非 this),所以这里替换全局的即可,
    // 列表数据由 /runs 桩返回,流程走的是真实代码路径
    seedRenderRuns = renderWithRows;
    seedLoadRuns = () => {
      loadCalls++;
      return apiFetch('/api/tool/seed/runs?limit=20').then(function (r) { return r.json(); }).then(function (body) {
        if (!body.success) throw new Error(body.message);
        seedRenderRuns(body.data || []);
      });
    };
    fetches = [];
    seedOpenRun('j9');
    check('列表里没有该条:记住待展开并触发列表加载(不直接取快照)', loadCalls === 1 && fetches.length === 1 && fetches[0].indexOf('/runs') >= 0, JSON.stringify(fetches));
    await tick(); await tick(); await tick();
    check('列表渲染后自动展开待展开的那条', fetches.length === 2 && fetches[1].indexOf('/status/j9') >= 0 &&
      !runRows[0].detail.classList.contains('seed-hide'), JSON.stringify(fetches));
    // 回归(2026-12-09):右栏点进来时任务已被标记为「已展开」,渲染后若再按切换处理会被收起 ——
    // 右栏是「要看这条」,必须展开
    seedOpenRun('j9', true);
    await tick();
    check('右栏点进来:已展开时保持展开', !runRows[0].detail.classList.contains('seed-hide'));
    seedOpenRun('j9', true);
    await tick();
    check('右栏 force 展开:用缓存,不再请求', fetches.length === 2 && !runRows[0].detail.classList.contains('seed-hide'));
    // 任务已不在列表里(记录过期):复位,免得下次要点击两次
    // 先把 j9 标记成「已展开」,再渲染一份不含它的列表 —— 复位后它的状态必须是关的
    seedRunsOpen.j9 = true;
    renderWithRows([{ jobId: 'other', status: 'completed', preset: 'minimal', startedAt: T0, datasetId: 'd', counts: {} }]);
    await tick();
    check('任务已不在列表里:展开状态复位', seedRunsOpen.j9 === false && runRows[0].detail.classList.contains('seed-hide'));
    seedOpenRun('j9');
    check('复位后点它:又走「待展开 + 加载列表」,不需要点两次', loadCalls === 2 && seedRunsPending === 'j9');
    seedLoadRuns = realLoad; seedRenderRuns = realRender;
    // 还原成统一的取数桩(只认 /status)
    global.apiFetch = (url) => { fetches.push(url); return Promise.resolve({ json: async () => (failNext ? { success: false, message: '任务不存在' } : { success: true, data: snap }) }); };
  }
  // 上一段 j9 场景的 seedLoadRuns 可能还在途:等它落地,免得串到下一段
  await tick(); await tick(); await tick();

  failNext = true;
  const main2 = mkMain('j2');
  runRows.length = 0; runRows.push(main2);
  // 隔离:取快照失败时列表不得重渲(重渲的复位循环会把「不在列表里」的任务一并复位,掩盖 catch 的问题)。
  // 只记录不抛:上一段遗留的异步链(j9 场景的 seedLoadRuns)可能刚好在这时落地。
  let rerendered = 0;
  const renderGuard = seedRenderRuns;
  seedRenderRuns = () => { rerendered++; };
  seedOpenRun('j2');
  await tick(); await tick();
  check('取快照失败:提示错误,不展开,不抛异常', main2.detail.classList.contains('seed-hide') && toasts.some((t) => /加载失败/.test(t[0]) && t[1] === 'error'), JSON.stringify(toasts));
  check('取快照失败:展开状态复位(不留「已展开」标记)', seedRunsOpen.j2 === false && !main2.classList.contains('seed-open'),
    'open=' + seedRunsOpen.j2);
  check('取快照失败:不缓存快照(重试要重新取)', !seedRunsSnaps.j2);
  check('取快照失败:期间列表没有重渲', rerendered === 0, String(rerendered));
  seedRenderRuns = renderGuard;
  toasts.length = 0;
  failNext = false;
  seedOpenRun('j2');
  await tick(); await tick();
  check('失败后再点可重试成功', !main2.detail.classList.contains('seed-hide'));

  // 绑定只挂一次:重复渲染不叠加监听(否则点一行会切换多次)
  let addCalls = 0;
  const realAdd = nodes.seedRunsList.addEventListener;
  nodes.seedRunsList.addEventListener = function (t, fn) { addCalls++; return realAdd.call(this, t, fn); };
  seedRenderRuns(list); seedRenderRuns(list); seedRenderRuns(list);
  check('多次重渲只绑定一次监听', addCalls === 0, String(addCalls));
  nodes.seedRunsList.addEventListener = realAdd;

  check('页面保留 #seedRunsStat 与 #seedRunDetail', html.indexOf('id="seedRunsStat"') >= 0 && html.indexOf('id="seedRunDetail"') >= 0);
  check('seedLoadRuns / seedFmtTime / seedStatusLabel 仍在', /function seedLoadRuns\(/.test(runsSrc) && /function seedFmtTime\(/.test(runsSrc) &&
    /function seedStatusLabel\(/.test(runsSrc) && runsSrc.indexOf('seedStatusLabel(r.status, r.counts)') >= 0);

  finished = true;
  console.log(failed === 0 ? 'test_seed_runs_v4: 全部通过' : '\n' + failed + ' 项断言失败');
  process.exit(failed === 0 ? 0 : 1);
})();

// ---------- P0-2 失败语义重定义:任务级四档(规格书 2.2) ----------
// failed 红「失败」;completed+failed>0 黄「完成·N 项未达成」;completed+deferred>0 蓝「完成·N 项待补」;
// completed 全零 绿「完成」。completed_with_errors(旧落盘)归一为 completed+failed>0。

check('新语义:completed+failed>0 → 黄「完成 · N 项未达成」',
  seedStatusLabel('completed', { failed: 15, deferred: 12 }) === '完成 · 15 项未达成',
  seedStatusLabel('completed', { failed: 15, deferred: 12 }));
check('新语义:completed+failed>0 徽标黄(b-warn)而非红',
  seedBadgeClass('completed', { failed: 15 }) === 'b-warn',
  seedBadgeClass('completed', { failed: 15 }));
check('新语义:completed+deferred>0+failed=0 → 蓝「完成 · N 项待补」',
  seedStatusLabel('completed', { failed: 0, deferred: 12 }) === '完成 · 12 项待补' &&
  seedBadgeClass('completed', { failed: 0, deferred: 12 }) === 'b-info',
  seedStatusLabel('completed', { failed: 0, deferred: 12 }));
check('新语义:completed 全零 → 绿「完成」',
  seedStatusLabel('completed', { failed: 0, deferred: 0 }) === '完成' &&
  seedBadgeClass('completed', { failed: 0, deferred: 0 }) === 'b-ok');
check('新语义:failed → 红「失败」',
  seedStatusLabel('failed', {}) === '失败' && seedBadgeClass('failed', {}) === 'b-err');
check('兼容:completed_with_errors(旧落盘)按 completed+failed>0 归一(黄)',
  (seedStatusLabel('completed_with_errors', { failed: 3 }) || '').indexOf('未达成') >= 0 &&
  seedBadgeClass('completed_with_errors', { failed: 3 }) === 'b-warn' &&
  (seedStatusLabel('completed_with_errors', { failed: 3 }) || '').indexOf('有失败') < 0,
  seedStatusLabel('completed_with_errors', { failed: 3 }));
check('兼容:completed_with_errors 无 counts 时也归一为黄',
  seedBadgeClass('completed_with_errors', null) === 'b-warn');
check('短标签:completed+failed>0 → 「完成·N 项未达成」短文案',
  (seedStatusShort('completed', { failed: 15 }) || '').indexOf('未达成') >= 0,
  seedStatusShort('completed', { failed: 15 }));
check('短标签:completed+deferred>0 → 「完成·N 项待补」',
  (seedStatusShort('completed', { failed: 0, deferred: 3 }) || '').indexOf('待补') >= 0,
  seedStatusShort('completed', { failed: 0, deferred: 3 }));
check('fatal 计入「未达成」数(failed+fatal 合并计)',
  seedStatusLabel('completed', { failed: 2, fatal: 1, deferred: 0 }).indexOf('3 项') >= 0,
  seedStatusLabel('completed', { failed: 2, fatal: 1, deferred: 0 }));

finished = true;
if (failed) { console.error('\n' + failed + ' 项失败'); process.exit(1); }
console.log('\n全部通过');
