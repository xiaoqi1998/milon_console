// ==================== 总览 v4:仪表台(模型 + 渲染,纯函数为主) ====================
// 数据主源:/api/tool/seed/dataset 的 entities(后端已按实体归类,前端不解析 stage 键)
//          + /api/tool/seed/account-snapshot(地址/私钥,不依赖动作目录)。
// /api/tool/seed/accounts(依赖动作目录)降级为补充信息:角色 / 别名 / 主体类型 ——
// 拿不到也照常出表(角色按名字推断)。
// 安全:私钥明文不进 DOM —— 存内存表 seedOv4.keys,点「显示」才写进单元格。
// node 直抽可加载:无顶层 await、无顶层 fetch;初始化由 DOMContentLoaded 守卫 + 元素存在检查。

var SEED_ACCOUNTS_FOLD = 30;   // 账号表默认显示的行数,其余折叠在「展开全部」后面
var SEED_ROLE_ORDER = { admin: 0, issuer: 1, user: 2 };   // 账号表排序:管理员 → 签发方 → 用户
var SEED_SCENARIO_LABELS = {
  transferable: '可转移', burn: '烧卡', frozen: '冻结', merge: '合并', reject_transfer: '拒收',
};

var seedOv4 = {
  snapshots: {},   // datasetId → 账号快照行
  keys: {},        // 账户名 → 私钥(只在内存,不进 DOM)
  addrOf: {},      // 账户名 → 地址
  reveal: {},      // 账户名 → 是否已点「显示」
  balances: {},    // 地址 → 余额(最小单位)或 null
  fold: true,      // 账号表是否折叠第 31 行起
  filter: '',      // 账号表筛选词(小写)
  openSft: {},     // SFT 集合键 → 是否展开槽位明细
  bound: false,    // 事件委托是否已绑定
  model: null,     // 最近一次渲染用的模型
  dsId: null,      // model 所属的数据集;换了数据集就重置 reveal / openSft / filter
};

// ---------- 纯函数 ----------

// seedNatCmp 自然排序:名字里的数字段按数值比较('test2' 排在 'test10' 前面)。
// 后端按字符串给账号名排序,字符串序会把 test100 排到 test10 前面。
function seedNatCmp(a, b) {
  var re = /(\d+)|(\D+)/g;
  var x = String(a == null ? '' : a).match(re) || [];
  var y = String(b == null ? '' : b).match(re) || [];
  for (var i = 0; i < Math.max(x.length, y.length); i++) {
    var p = x[i] || '', q = y[i] || '';
    if (p === q) continue;
    var pn = /^\d+$/.test(p), qn = /^\d+$/.test(q);
    if (pn && qn) return Number(p) - Number(q);
    return p < q ? -1 : 1;
  }
  return 0;
}

// seedRoleOf 账号名 → 角色(派生表的 role 拿不到时的兜底;派生命名固定:admin / kycorg / testNN)
function seedRoleOf(name) {
  var n = String(name || '');
  if (n === 'admin') return 'admin';
  if (n === 'kycorg') return 'issuer';
  if (/^test\d+$/.test(n)) return 'user';
  return '';
}

// seedSftScenarios 槽位按场景聚合:[{key,label,count}],按 key 升序(输出稳定)
function seedSftScenarios(slots) {
  var order = [], byKey = {};
  (slots || []).forEach(function (s) {
    var k = (s && s.scenario) || '';
    if (!byKey[k]) { byKey[k] = { key: k, label: SEED_SCENARIO_LABELS[k] || k, count: 0 }; order.push(k); }
    byKey[k].count++;
  });
  order.sort();
  return order.map(function (k) { return byKey[k]; });
}

// seedTokenIdsText tokenId 列表:连续区间折叠成 '50–69'(打包铸造的槽位都是连续段)
function seedTokenIdsText(ids) {
  var a = (ids || []).map(Number);
  if (!a.length) return '—';
  var s = a.slice().sort(function (p, q) { return p - q; });
  var contiguous = s.every(function (v, i) { return i === 0 || v === s[i - 1] + 1; });
  if (contiguous && s.length > 3) return s[0] + '–' + s[s.length - 1];
  if (s.length <= 6) return s.join(', ');
  return s.slice(0, 6).join(', ') + ' …共 ' + s.length + ' 个';
}

// seedFmtMil 最小单位 → MIL(6 位小数);非数值 → '—'
function seedFmtMil(v) {
  if (v == null || v === '' || isNaN(Number(v))) return '—';
  return (Number(v) / 1e6).toFixed(6);
}

// seedDidLabel 建 DID 的状态:skipped 多为「DID already exists」,同样算已建
function seedDidLabel(did) {
  if (did === 'ok') return '已建';
  if (did === 'skipped') return '已存在';
  return '—';
}

// seedShortAddr 表格里只显示前 10 位,完整地址放 title 与复制按钮
function seedShortAddr(a) {
  a = String(a || '');
  return a.length > 12 ? a.slice(0, 10) + '…' : a;
}

// seedOverviewModel 数据集实体 + 账号快照 + 派生账户表 → 页面模型。
// snapshotRows:/account-snapshot 的 accounts;derived:/accounts 的 accounts(可为 null);plan:计划预览(可为 null)。
function seedOverviewModel(ds, snapshotRows, derived, plan) {
  var e = (ds && ds.entities) || {};
  var snap = {}, deriv = {};
  (snapshotRows || []).forEach(function (a) { if (a && a.name) snap[a.name] = a; });
  (derived || []).forEach(function (a) { if (a && a.name) deriv[a.name] = a; });
  var phrase = (ds && ds.seedPhrase) || '';
  var labels = (typeof SEED_ROLE_LABELS !== 'undefined' && SEED_ROLE_LABELS) || {};

  var certs = {}, certPeople = {};
  (e.credentials || []).forEach(function (c) {
    if (!c || !c.target) return;
    certs[c.target] = (certs[c.target] || 0) + 1;
    certPeople[c.target] = true;
  });

  var accounts = (e.accounts || []).map(function (a) {
    a = a || {};
    var s = snap[a.name] || {}, d = deriv[a.name] || {};
    var role = d.role || seedRoleOf(a.name);
    var curve = s.keyType || d.curve || '';
    var key = s.privateKey || d.privateKey || '';
    // 快照与派生表都没有私钥时:仅 legacy 数据集(经典曲线纪元,sha256 产物=真实私钥)
    // 允许前端派生;2026-11-24 起全角色 fndsa512,sha256 产物是「种子摘要」而非签名
    // 私钥(2562hex),展示出来会让用户复制去钱包导入必然错位(2026-12-10 实锤)——
    // 非 legacy 一律不派生,缺快照就标 keyMissing 显示「快照缺失」。
    if (!key && phrase && ds && ds.legacy && curve !== 'fndsa512' &&
        role && typeof seedPrivKey === 'function') {
      key = seedPrivKey(phrase, role, a.name);
    }
    return {
      name: a.name || '', role: role, roleLabel: labels[role] || role || '—',
      address: s.address || d.address || '', privateKey: key, curve: curve,
      keyMissing: !key,
      alias: d.alias || '', subjectType: d.subjectType || '', did: a.did || '', certs: certs[a.name] || 0,
    };
  });
  accounts.sort(function (p, q) {
    var ro = (SEED_ROLE_ORDER[p.role] == null ? 9 : SEED_ROLE_ORDER[p.role]) -
      (SEED_ROLE_ORDER[q.role] == null ? 9 : SEED_ROLE_ORDER[q.role]);
    return ro || seedNatCmp(p.name, q.name);
  });

  var plainTokens = (e.tokens || []).map(function (t) {
    t = t || {};
    return { symbol: t.symbol || '', name: t.name || '', address: t.address || '', decimals: t.decimals, compliance: false };
  });
  // 合规代币:幂等命中分支落盘的载荷可能不带 symbol/address(旧后端),一律按空串处理
  var compTokens = (e.compliance || []).map(function (c) {
    c = c || {};
    return { symbol: c.symbol || '', name: '', address: c.address || '', decimals: null, compliance: true };
  });

  var slotTotal = 0, tokenTotal = 0;
  var sfts = (e.sfts || []).map(function (sf) {
    sf = sf || {};
    var slots = sf.slots || [];
    var mine = 0;
    var slotRows = slots.map(function (s) {
      s = s || {};
      var ids = s.tokenIds || [];
      mine += ids.length;
      return {
        slotId: s.slotId, scenario: s.scenario || '', index: s.index || 1,
        label: SEED_SCENARIO_LABELS[s.scenario] || s.scenario || '',
        count: ids.length, idsText: seedTokenIdsText(ids), transferable: !!s.transferable,
      };
    });
    slotTotal += slots.length;
    tokenTotal += mine;
    return {
      key: sf.key || '', address: sf.address || '', symbol: sf.symbol || '',
      scenarios: seedSftScenarios(slots), slotCount: slots.length, tokenCount: mine, slotRows: slotRows,
    };
  });

  var multisig = (e.multisig || []).map(function (m) {
    m = m || {};
    return { name: m.name || '', address: m.address || '', status: m.status || '', threshold: m.threshold || 0, signers: m.signers || 0 };
  });
  var vestings = (e.vestings || []).map(function (v) {
    v = v || {};
    return { key: v.key || '', status: v.status || '' };
  });

  // ---------- KPI 读数 ----------
  var nAdmin = 0, nIssuer = 0;
  accounts.forEach(function (a) {
    if (a.role === 'admin') nAdmin++;
    else if (a.role === 'issuer') nIssuer++;
  });
  var acctSub = '';
  if (nAdmin || nIssuer) {
    var parts = [];
    if (nAdmin) parts.push('管理员 ' + nAdmin);
    if (nIssuer) parts.push('签发方 ' + nIssuer);
    acctSub = parts.join(' · ');
  } else if (accounts.length) {
    acctSub = accounts.length + ' 个用户';
  }

  // 多签阈值:实体自带的优先,其次计划;都没有只报组数
  var msSub = '';
  if (multisig.length) {
    var m0 = multisig[0];
    var pm = ((plan && plan.multisig) || [])[0];
    var t = m0.threshold || (pm ? pm.threshold : 0) || 0;
    var n = m0.signers || (pm ? (pm.signerNames || []).length : 0) || 0;
    msSub = (t && n) ? (t + '-of-' + n) : (multisig.length + ' 组');
    if (t && n && multisig.length > 1) msSub += ' · 共 ' + multisig.length + ' 组';
  }

  var credentials = e.credentials || [];
  // DID:老版本服务端的实体没有 did 字段 —— 那是「没有数据」,读数显示 — 而不是误导性的 0。
  // 没有账号时数据是已知的(就是 0),不适用这条降级。
  var hasDid = accounts.some(function (a) { return a.did != null && a.did !== ''; });
  var didKnown = accounts.length === 0 || hasDid;
  var didCount = accounts.filter(function (a) { return a.did === 'ok' || a.did === 'skipped'; }).length;
  var kpis = [
    { key: 'accounts', label: '账号', value: accounts.length, sub: acctSub },
    { key: 'tokens', label: '代币', value: plainTokens.length + compTokens.length, sub: compTokens.length ? ('含合规 ' + compTokens.length) : '' },
    { key: 'multisig', label: '多签', value: multisig.length, sub: msSub },
    { key: 'sfts', label: 'SFT 集合', value: sfts.length, sub: slotTotal + ' 槽 · ' + tokenTotal + ' 张', hi: true },
    { key: 'vestings', label: '托管计划', value: vestings.length, sub: vestings.length ? '' : '预设未包含' },
    { key: 'credentials', label: '凭证', value: credentials.length, sub: credentials.length ? ('签发给 ' + Object.keys(certPeople).length + ' 人') : '' },
    { key: 'did', label: 'DID', value: didKnown ? didCount : '—', sub: didKnown ? ('共 ' + accounts.length + ' 个账号') : '当前服务端未提供' },
  ];

  return {
    dsId: (ds && ds.datasetId) || '',
    kpis: kpis, accounts: accounts, tokens: plainTokens.concat(compTokens),
    sfts: sfts, multisig: multisig, vestings: vestings,
  };
}

// ---------- HTML ----------

function seedKpiHtml(kpis) {
  return '<div class="seed-kpis">' + (kpis || []).map(function (k) {
    return '<div class="seed-kpi' + (k.hi ? ' hi' : '') + '"><div class="l">' + seedEsc(k.label) + '</div>' +
      '<div class="v">' + seedEsc(k.value) + '</div><div class="s">' + seedEsc(k.sub) + '</div></div>';
  }).join('') + '</div>';
}

// 地址单元格:显示缩略、title 放全量;旁边带复制按钮。
// 按钮自带地址(地址不是秘密):代币 / SFT / 多签表的地址不在 seedOv4.addrOf 里,也能复制。
function seedAddrCellHtml(name, addr) {
  if (!addr) return '<span class="muted">—</span>';
  return '<span class="mono" title="' + seedEsc(addr) + '">' + seedEsc(seedShortAddr(addr)) + '</span>' +
    '<button class="seed-mini" type="button" data-act="copy" data-kind="addr" data-name="' + seedEsc(name) +
    '" data-addr="' + seedEsc(addr) + '">复制</button>';
}

// 账号行。私钥默认只放遮蔽文本;用户点过「显示」的账号(reveal)才把内存表 seedOv4.keys 里的明文写进单元格。
function seedAcctRowHtml(a, i) {
  var more = i >= SEED_ACCOUNTS_FOLD ? ' seed-more-row' : '';
  var show = !!seedOv4.reveal[a.name];
  var masked = a.privateKey ? (String(a.privateKey).slice(0, 10) + '…') : '';
  // 余额:有值显示数值;在途显示 …(102 个地址限并发查要 5–11 秒);没查到 / 失败显示 —
  var bal = a.address ? seedOv4.balances[a.address] : null;
  var balLoading = !!a.address && !!seedOv4BalLoading[a.address];
  var balText = bal != null ? seedEsc(seedFmtMil(bal)) : (balLoading ? '…' : '—');
  return '<tr class="seed-acc-row' + more + '" data-name="' + seedEsc(a.name) + '" data-q="' +
    seedEsc(String(a.name + ' ' + a.address).toLowerCase()) + '">' +
    '<td class="mono">' + seedEsc(a.name) + '</td>' +
    '<td><span class="seed-role">' + seedEsc(a.roleLabel) + '</span></td>' +
    '<td>' + seedAddrCellHtml(a.name, a.address) + '</td>' +
    '<td>' + (masked
      ? '<span class="mono seed-key">' + seedEsc(show ? a.privateKey : masked) + '</span>' +
        '<button class="seed-mini" type="button" data-act="key" data-name="' + seedEsc(a.name) + '">' + (show ? '隐藏' : '显示') + '</button>' +
        '<button class="seed-mini" type="button" data-act="copy" data-kind="key" data-name="' + seedEsc(a.name) + '">复制</button>'
      : (a.keyMissing
        ? '<span class="muted" title="该数据集的账号快照缺失:重跑一轮播种(任意成功轮)自动补齐真实私钥;sha256 摘要不是私钥,不可导入钱包">快照缺失</span>'
        : '<span class="muted">—</span>')) +
    '</td>' +
    '<td class="num seed-bal" data-addr="' + seedEsc(a.address) + '">' + balText + '</td>' +
    '<td>' + seedDidLabel(a.did) + '</td>' +
    '<td class="num">' + (a.certs || 0) + '</td>' +
    '<td class="muted small">' + seedEsc(a.alias) + '</td>' +
    '<td><button class="seed-mini" type="button" data-act="vc-issue" data-name="' + seedEsc(a.name) + '">发证书</button>' +
      '<button class="seed-mini" type="button" data-act="vc-view" data-name="' + seedEsc(a.name) + '">证书</button></td>' +
    '</tr>';
}

function seedAcctSecHtml(accounts) {
  var fold = accounts.length > SEED_ACCOUNTS_FOLD;
  var head = '<div class="seed-sec-head"><h3>账号</h3><span class="muted">' + accounts.length + ' 个,管理员在前</span>' +
    '<input type="text" class="seed-search" id="seedAcctFilter" placeholder="筛选名称 / 地址" value="' + seedEsc(seedOv4.filter) + '" />' +
    (fold ? '<button class="seed-mini seed-more-toggle" type="button" data-act="fold">' +
      (seedOv4.fold ? ('展开全部 ' + accounts.length + ' 个') : '只看前 30 个') + '</button>' : '') +
    '</div>';
  if (!accounts.length) {
    return '<section class="seed-sec">' + head + '<div class="seed-empty">这个数据集还没有账号</div></section>';
  }
  var rows = accounts.map(seedAcctRowHtml).join('');
  return '<section class="seed-sec">' + head +
    '<div class="seed-tbl-wrap"><table class="seed-tbl seed-acct-tbl' + (fold && seedOv4.fold ? ' folded' : '') + '">' +
    '<thead><tr><th>名称</th><th>角色</th><th>地址</th><th>私钥</th><th class="num">余额 (MIL)</th><th>DID</th>' +
    '<th class="num">凭证</th><th>别名</th><th>操作</th></tr></thead><tbody>' + rows + '</tbody></table></div></section>';
}

function seedTokenSecHtml(tokens) {
  var body = tokens.length ? tokens.map(function (t) {
    return '<tr><td class="mono">' + seedEsc(t.symbol) + '</td><td>' + seedEsc(t.name || '—') + '</td>' +
      '<td>' + seedAddrCellHtml(t.symbol, t.address) + '</td>' +
      '<td class="num">' + (t.decimals == null ? '—' : seedEsc(t.decimals)) + '</td>' +
      '<td>' + (t.compliance ? '<span class="seed-pill b-warn">持证可转</span>' : '<span class="muted">—</span>') + '</td></tr>';
  }).join('') : '<tr><td colspan="5" class="muted">暂无</td></tr>';
  var nComp = tokens.filter(function (t) { return t.compliance; }).length;
  return '<section class="seed-sec"><div class="seed-sec-head"><h3>代币</h3><span class="muted">' + tokens.length + ' 个' +
    (nComp ? ',其中合规代币 ' + nComp + ' 个' : '') + '</span></div>' +
    '<div class="seed-tbl-wrap"><table class="seed-tbl"><thead><tr><th>符号</th><th>名称</th><th>地址</th><th class="num">精度</th><th>类型</th></tr></thead>' +
    '<tbody>' + body + '</tbody></table></div></section>';
}

function seedSftSecHtml(sfts) {
  var body = sfts.length ? sfts.map(function (sf) {
    var open = !!seedOv4.openSft[sf.key];
    var tags = sf.scenarios.map(function (sc) { return '<span class="seed-role">' + seedEsc(sc.label) + '</span>'; }).join(' ');
    var row = '<tr><td><button class="seed-mini" type="button" data-act="sft-toggle" data-sft="' + seedEsc(sf.key) + '" title="' +
      (open ? '收起槽位明细' : '展开槽位明细') + '"><span class="seed-caret' + (open ? ' seed-caret-open' : '') + '">▶</span></button>' +
      '<span class="mono">' + seedEsc(sf.key) + '</span>' + (sf.symbol ? ' <span class="muted small">' + seedEsc(sf.symbol) + '</span>' : '') + '</td>' +
      '<td>' + seedAddrCellHtml(sf.key, sf.address) + '</td>' +
      '<td>' + (tags || '<span class="muted">—</span>') + '</td>' +
      '<td class="num">' + sf.slotCount + '</td><td class="num">' + sf.tokenCount + '</td></tr>';
    if (!open) return row;
    return row + '<tr class="seed-detail"><td colspan="5">' + sf.slotRows.map(function (s) {
      return '<div class="seed-slot-row">槽 ' + seedEsc(s.slotId == null ? '?' : s.slotId) + ' · ' + seedEsc(s.label) +
        (s.index > 1 ? ' #' + s.index : '') + ' · ' + s.count + ' 枚 · tokenIds ' + seedEsc(s.idsText) + '</div>';
    }).join('') + '</td></tr>';
  }).join('') : '<tr><td colspan="5" class="muted">暂无</td></tr>';
  var slots = sfts.reduce(function (n, sf) { return n + sf.slotCount; }, 0);
  var toks = sfts.reduce(function (n, sf) { return n + sf.tokenCount; }, 0);
  return '<section class="seed-sec"><div class="seed-sec-head"><h3>SFT 集合</h3><span class="muted">' + sfts.length + ' 个集合 · ' +
    slots + ' 个槽位 · ' + toks + ' 张</span></div>' +
    '<div class="seed-tbl-wrap"><table class="seed-tbl"><thead><tr><th>集合</th><th>地址</th><th>场景</th><th class="num">槽位</th><th class="num">代币</th></tr></thead>' +
    '<tbody>' + body + '</tbody></table></div></section>';
}

// 创建类实体的状态徽标:ok=已建,skipped=已存在(链端已有),其余=—
function seedStatusPillHtml(status) {
  if (status === 'ok') return '<span class="seed-pill b-ok">已建</span>';
  if (status === 'skipped') return '<span class="seed-pill b-warn">已存在</span>';
  return '<span class="muted">—</span>';
}

function seedMultisigSecHtml(multisig) {
  var body = multisig.length ? multisig.map(function (m) {
    return '<tr><td class="mono">' + seedEsc(m.name) + '</td><td>' + seedAddrCellHtml(m.name, m.address) + '</td>' +
      '<td class="num">' + (m.threshold ? seedEsc(m.threshold + '-of-' + m.signers) : '—') + '</td>' +
      '<td>' + seedStatusPillHtml(m.status) + '</td></tr>';
  }).join('') : '<tr><td colspan="4" class="muted">暂无</td></tr>';
  return '<section class="seed-sec"><div class="seed-sec-head"><h3>多签</h3><span class="muted">' + multisig.length + ' 组</span></div>' +
    '<div class="seed-tbl-wrap"><table class="seed-tbl"><thead><tr><th>名称</th><th>地址</th><th class="num">阈值</th><th>状态</th></tr></thead>' +
    '<tbody>' + body + '</tbody></table></div></section>';
}

function seedVestingSecHtml(vestings) {
  var body = vestings.length ? vestings.map(function (v) {
    return '<tr><td class="mono">' + seedEsc(v.key) + '</td><td>' + seedStatusPillHtml(v.status) + '</td></tr>';
  }).join('') : '<tr><td colspan="2" class="muted">暂无</td></tr>';
  return '<section class="seed-sec"><div class="seed-sec-head"><h3>托管计划</h3><span class="muted">' + vestings.length + ' 个</span></div>' +
    '<div class="seed-tbl-wrap"><table class="seed-tbl"><thead><tr><th>计划</th><th>状态</th></tr></thead>' +
    '<tbody>' + body + '</tbody></table></div></section>';
}

// seedOverviewHtml 模型 → KPI 条 + 五张表。没有数据集时只出全 0 的 KPI 条 + 去生成的引导。
function seedOverviewHtml(model) {
  var html = seedKpiHtml(model.kpis);
  if (!model.dsId) {
    return html + '<div class="seed-empty">暂无数据集。到「生成」页造第一个实体。' +
      '<button class="btn btn-primary btn-sm" type="button" data-goto="generate">去生成</button></div>';
  }
  return html + seedAcctSecHtml(model.accounts) + seedTokenSecHtml(model.tokens) +
    seedSftSecHtml(model.sfts) + seedMultisigSecHtml(model.multisig) + seedVestingSecHtml(model.vestings);
}

// ---------- 入口与取数 ----------

// seedEnsureSnapshot 取某数据集的账号快照(含私钥)。
// 成功(含空)缓存;网络失败不缓存,下次刷新重试;在途请求合并(连点刷新/来回切视图不重复拉)。
var seedOv4Inflight = {};
function seedEnsureSnapshot(datasetId) {
  if (!datasetId) return Promise.resolve([]);
  if (seedOv4.snapshots[datasetId]) return Promise.resolve(seedOv4.snapshots[datasetId]);
  if (seedOv4Inflight[datasetId]) return seedOv4Inflight[datasetId];
  var p = apiFetch('/api/tool/seed/account-snapshot?datasetId=' + encodeURIComponent(datasetId))
    .then(function (r) { return r.json(); })
    .then(function (body) {
      var rows = (body && body.success && body.data && body.data.accounts) || [];
      seedOv4.snapshots[datasetId] = rows;
      return rows;
    })
    .catch(function () { return []; });
  // 请求结束后清掉在途标记:成功的走缓存,失败的下次重试
  var tracked = p.then(function (rows) { delete seedOv4Inflight[datasetId]; return rows; });
  seedOv4Inflight[datasetId] = tracked;
  return tracked;
}

// seedBindOverview 总览容器的事件委托(只绑一次)。交互处理在 seedOv4Action。
function seedBindOverview(box) {
  if (seedOv4.bound) return;
  seedOv4.bound = true;
  box.addEventListener('click', function (ev) {
    var btn = ev.target && ev.target.closest ? ev.target.closest('[data-act],[data-goto]') : null;
    if (!btn) return;
    if (btn.getAttribute('data-goto')) {
      if (typeof seedSwitchTab === 'function') seedSwitchTab(btn.getAttribute('data-goto'));
      return;
    }
    if (typeof seedOv4Action === 'function') seedOv4Action(btn.getAttribute('data-act'), btn);
  });
  box.addEventListener('input', function (ev) {
    if (!ev.target || ev.target.id !== 'seedAcctFilter') return;
    seedOv4.filter = String(ev.target.value || '').trim().toLowerCase();
    if (typeof seedApplyFilter === 'function') seedApplyFilter(box);
  });
}

// seedRepaintOverview 用最近一次的模型重渲(折叠/展开 SFT 明细后调用)
function seedRepaintOverview() {
  var box = document.getElementById('seedOverviewCards');
  if (!box || !seedOv4.model) return;
  box.innerHTML = seedOverviewHtml(seedOv4.model);
  if (typeof seedApplyFilter === 'function') seedApplyFilter(box);
}

// 数据集下拉:显示可读短语(登记表),查不到则显示 id + legacy(自 seed_overview.js 的 v3 原样迁入)
function seedRenderDatasetSelect(datasets) {
  var sel = document.getElementById('seedDatasetSel');
  if (!sel) return;
  var html = '';
  (datasets || []).forEach(function (d) {
    var label = d.seedPhrase
      ? d.seedPhrase + (d.legacy ? ' (legacy)' : '')
      : '数据集 ' + (d.datasetId || 'v1遗留');
    html += '<option value="' + seedEsc(d.datasetId || '') + '">' + seedEsc(label) + '</option>';
  });
  sel.innerHTML = html || '<option value="">(无数据集)</option>';
}

// seedRenderDatasetEntities 总览入口(由 refreshSeedOverview 调用)。
// 先用已有数据立即渲染一次(快照未知时私钥列显示遮蔽占位),快照到了再渲染一次。
function seedRenderDatasetEntities(datasets) {
  var box = document.getElementById('seedOverviewCards');
  if (!box) return;
  datasets = datasets || [];
  seedRenderDatasetSelect(datasets);
  seedBindOverview(box);
  var ds = seedPickDataset(datasets);
  // 换了数据集:上一个数据集的「已显示私钥」/ SFT 展开 / 筛选词不带过来
  // (同名账号在不同数据集下是不同的私钥,不能沿用「已显示」)
  if (seedOv4.dsId !== ((ds && ds.datasetId) || '')) {
    seedOv4.dsId = (ds && ds.datasetId) || '';
    seedOv4.reveal = {};
    seedOv4.openSft = {};
    seedOv4.filter = '';
  }
  var st = (typeof seedOverviewState !== 'undefined' && seedOverviewState) || {};
  var derived = st.accounts || [];
  var plan = st.plan || null;
  // 数据集说明:下拉里已经是短语,这里补 id 与规模
  var info = document.getElementById('seedDatasetInfo');
  if (info) {
    info.textContent = ds
      ? ('数据集 ' + (ds.datasetId || '—') + ' · ' + (ds.stageCount || 0) + ' 个阶段' + (ds.legacy ? ' · legacy 只读' : ''))
      : '尚未播种:选好预设后到「生成」页一键生成';
  }
  if (!ds) {
    seedOv4.model = seedOverviewModel(null, [], [], null);
    box.innerHTML = seedOverviewHtml(seedOv4.model);
    seedRailCount('seedRailCntAccounts', 0);
    if (typeof explorerCheckOnSeedDataset === 'function') explorerCheckOnSeedDataset();
    return;
  }
  var paint = function (rows) {
    var model = seedOv4.model = seedOverviewModel(ds, rows || [], derived, plan);
    // 私钥与地址的内存表:行内按钮按账户名从这里取,私钥明文不进 DOM
    seedOv4.keys = {};
    seedOv4.addrOf = {};
    model.accounts.forEach(function (a) {
      seedOv4.keys[a.name] = a.privateKey;
      seedOv4.addrOf[a.name] = a.address;
    });
    box.innerHTML = seedOverviewHtml(model);
    seedRailCount('seedRailCntAccounts', model.accounts.length);
    if (typeof seedApplyFilter === 'function') seedApplyFilter(box);
    if (typeof seedLoadOverviewBalances === 'function') seedLoadOverviewBalances(model.accounts);
    if (typeof explorerCheckOnSeedDataset === 'function') explorerCheckOnSeedDataset();
  };
  var snap = seedOv4.snapshots[ds.datasetId];
  if (snap) { paint(snap); return; }
  paint([]);
  seedEnsureSnapshot(ds.datasetId).then(paint);
}

// ---------- 交互 ----------

// seedApplyFilter 账号表筛选:按名称 / 地址片段显隐(行上的 data-q 已是小写)。
// 折叠靠 .folded 类隐藏第 31 行起;筛选命中的行要显式写 table-row 才盖得过它。
// 行下方的证书 / 发证书面板不是账号行,跟着它的目标行显隐。
function seedApplyFilter(box) {
  if (!box || !box.querySelectorAll) return;
  // 自己转小写,不依赖调用方先规范化(行上的 data-q 是小写)
  var f = String(seedOv4.filter || '').toLowerCase();
  var lastShown = false;
  var trs = box.querySelectorAll('.seed-acct-tbl tbody tr');
  for (var i = 0; i < trs.length; i++) {
    var tr = trs[i];
    var cls = String(tr.className || '');
    if (cls.indexOf('seed-acc-row') < 0) {
      tr.style.display = lastShown ? '' : 'none';
      continue;
    }
    var more = cls.indexOf('seed-more-row') >= 0;
    var hit = !f || String(tr.getAttribute('data-q') || '').indexOf(f) >= 0;
    var show = hit && (!f ? (!more || !seedOv4.fold) : true);
    tr.style.display = show ? (f && more ? 'table-row' : '') : 'none';
    lastShown = show;
  }
}

// seedOv4Action 行内按钮(data-act)分发。私钥只从内存表取,不读 DOM。
function seedOv4Action(act, btn) {
  if (!btn) return;
  var name = btn.getAttribute('data-name') || '';
  // 地址复制以按钮自带的地址为准(代币 / SFT / 多签表);账号行回落内存表
  var addr = btn.getAttribute('data-addr') || seedOv4.addrOf[name] || '';
  var key = seedOv4.keys[name] || '';
  if (act === 'copy') {
    var isKey = btn.getAttribute('data-kind') === 'key';
    seedCopyText(isKey ? key : addr, (isKey ? '私钥' : '地址') + '已复制: ' + name);
  } else if (act === 'key') {
    if (!key) return;
    seedOv4.reveal[name] = !seedOv4.reveal[name];
    var span = btn.parentElement ? btn.parentElement.querySelector('.seed-key') : null;
    if (span) span.textContent = seedOv4.reveal[name] ? key : (String(key).slice(0, 10) + '…');
    btn.textContent = seedOv4.reveal[name] ? '隐藏' : '显示';
  } else if (act === 'vc-issue') {
    if (typeof openVcIssuePanel === 'function') openVcIssuePanel({ name: name, address: addr }, btn);
  } else if (act === 'vc-view') {
    if (typeof seedToggleCertsPanel === 'function') seedToggleCertsPanel({ name: name, address: addr }, btn);
  } else if (act === 'fold') {
    seedOv4.fold = !seedOv4.fold;
    seedRepaintOverview();
  } else if (act === 'sft-toggle') {
    var k = btn.getAttribute('data-sft') || '';
    seedOv4.openSft[k] = !seedOv4.openSft[k];
    seedRepaintOverview();
  }
}

// seedLoadBalances 限并发查余额。fetchOne(addr) → Promise<数值|字符串|null>;
// 失败或非数值 → null(单元格显示 —),单点失败不阻塞其余;onOne 每出一个回调一次(渐进填充)。
function seedLoadBalances(addrs, concurrency, fetchOne, onOne) {
  var out = {};
  var queue = (addrs || []).slice();
  var limit = Math.max(1, concurrency || 6);
  return new Promise(function (resolve) {
    var active = 0;
    function pump() {
      if (!queue.length && active === 0) return resolve(out);
      while (active < limit && queue.length) {
        active++;
        // 地址用实参捕获:var 是函数作用域,直接在闭包里读会被后续迭代覆盖
        start(queue.shift());
      }
    }
    function start(addr) {
      var settle = function (v) {
        var n = (v == null || v === '') ? NaN : Number(v);
        out[addr] = isNaN(n) ? null : n;
        if (onOne) onOne(addr, out[addr]);
        active--;
        pump();
      };
      Promise.resolve().then(function () { return fetchOne(addr); }).then(settle, function () { settle(null); });
    }
    pump();
  });
}

// 余额在途表:同一个地址不重复入队(快照到达前后会渲染两次)
var seedOv4BalLoading = {};

// seedLoadOverviewBalances 账号表余额列:会话内缓存,限并发 6,查到一个填一个。
// 查过的地址(含失败的 null)不自动重查 —— 失败的等用户点「刷新」(seedForgetFailedBalances)。
function seedLoadOverviewBalances(accounts) {
  var todo = [];
  (accounts || []).forEach(function (a) {
    var addr = a && a.address;
    if (!addr || seedOv4.balances[addr] !== undefined || seedOv4BalLoading[addr]) return;
    seedOv4BalLoading[addr] = true;
    todo.push(addr);
  });
  if (!todo.length) return Promise.resolve({});
  var cell = function (addr) { return document.querySelectorAll('.seed-bal[data-addr="' + addr + '"]'); };
  // 已渲染出来的单元格先标成在途(渲染时这些地址还没入队)
  todo.forEach(function (addr) {
    var tds = cell(addr);
    for (var i = 0; i < tds.length; i++) tds[i].textContent = '…';
  });
  return seedLoadBalances(todo, 6, function (addr) {
    return apiFetch('/api/faucet/balance/' + encodeURIComponent(addr))
      .then(function (r) { return r.json(); })
      .then(function (body) { return (body && body.success && body.data) ? body.data.balance : null; });
  }, function (addr, v) {
    seedOv4.balances[addr] = v;
    delete seedOv4BalLoading[addr];
    var tds = cell(addr);
    for (var i = 0; i < tds.length; i++) {
      tds[i].textContent = v == null ? '—' : seedFmtMil(v);
      tds[i].title = v == null ? '余额查询失败:点「刷新」重试' : '';
    }
  });
}

// seedForgetFailedBalances 丢掉查失败的余额(null),下次渲染时重查
function seedForgetFailedBalances() {
  Object.keys(seedOv4.balances).forEach(function (a) {
    if (seedOv4.balances[a] == null) delete seedOv4.balances[a];
  });
}

// ---------- 导出与删除 ----------

// seedExportAccounts 导出用的账号表:服务端快照行为主,再并上页面模型里有、快照里没有的账号。
// 两者可能对不上(2026-12-09 实测:full 数据集 102 个账号,快照只有 101 行,签发方 kycorg 缺席 ——
// 它的私钥来自派生表,页面上能显示能复制),只导快照会悄悄少一个账号的私钥。
function seedExportAccounts(ds, snapshotRows) {
  var by = {}, order = [];
  (snapshotRows || []).forEach(function (r) {
    if (!r || !r.name) return;
    var copy = {};
    Object.keys(r).forEach(function (k) { copy[k] = r[k]; });
    by[r.name] = copy;
    order.push(r.name);
  });
  var m = seedOv4.model;
  if (m && m.dsId === ((ds && ds.datasetId) || '')) {
    m.accounts.forEach(function (a) {
      var row = by[a.name];
      if (!row) { row = by[a.name] = { name: a.name }; order.push(a.name); }
      // 快照是服务端落盘的权威数据:它没有的才用模型补
      if (!row.address && a.address) row.address = a.address;
      if (!row.privateKey && a.privateKey) row.privateKey = a.privateKey;
      row.role = a.role || '';
      if (a.did) row.did = a.did;
      if (a.certs) row.certs = a.certs;
      if (a.alias) row.alias = a.alias;
    });
  }
  order.sort(seedNatCmp);
  return order.map(function (n) { return by[n]; });
}

// seedExportPayload 导出对象:账号(含私钥)+ 数据集实体 + 各阶段产物。
// snapshotOk = false 表示快照没取到(网络失败),账号只剩页面上已渲染出来的 —— 如实写进备注。
function seedExportPayload(ds, snapshotRows, snapshotOk) {
  return {
    seedPhrase: (ds && ds.seedPhrase) || '', datasetId: (ds && ds.datasetId) || '',
    exportedAt: new Date().toISOString(),
    note: snapshotOk === false
      ? '账号快照未取到,accounts 只有页面已加载的账号。含真实私钥,仅本地开发环境使用'
      : '含真实私钥,仅本地开发环境使用',
    accounts: seedExportAccounts(ds, snapshotRows), entities: (ds && ds.entities) || {}, stages: (ds && ds.modules) || {},
  };
}

// seedExportFileName 只保留文件名安全字符;短语可能含空格或标点。
function seedExportFileName(phrase, datasetId) {
  var safe = String(phrase || 'seed').replace(/[^a-zA-Z0-9_-]+/g, '_').replace(/^_+|_+$/g, '') || 'seed';
  return 'seed-' + safe + '-' + (datasetId || 'dataset') + '.json';
}

// seedExportDatasetText 当前数据集的导出 JSON(「复制全部 JSON」与「导出」共用);没有数据集返回 ''
function seedExportDatasetText() {
  var ds = seedPickDataset((typeof seedOverviewState !== 'undefined' && seedOverviewState.datasets) || []);
  if (!ds) return '';
  var snap = seedOv4.snapshots[ds.datasetId];
  return JSON.stringify(seedExportPayload(ds, snap || [], !!snap), null, 2);
}

// seedExportDatasetFile 下载当前数据集的 JSON
function seedExportDatasetFile() {
  var text = seedExportDatasetText();
  if (!text) { if (typeof showToast === 'function') showToast('没有可导出的数据集', 'warning'); return; }
  var ds = seedPickDataset((typeof seedOverviewState !== 'undefined' && seedOverviewState.datasets) || []);
  var blob = new Blob([text], { type: 'application/json' });
  var a = document.createElement('a');
  a.href = URL.createObjectURL(blob);
  a.download = seedExportFileName(ds && ds.seedPhrase, ds && ds.datasetId);
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(function () { URL.revokeObjectURL(a.href); }, 1000);
}

// seedDeleteCurrentDataset 删当前数据集的本地记录(幂等状态 / 登记表 / 账号快照),链上数据不动,
// 执行记录保留。后端:有任务在跑 409、没有本地记录 404,都走 success:false + message。
function seedDeleteCurrentDataset() {
  var id = (typeof seedCurrentDatasetId === 'function' && seedCurrentDatasetId()) || '';
  if (!id) { if (typeof showToast === 'function') showToast('先选择一个数据集', 'warning'); return; }
  if (!confirm('删除数据集 ' + id + ' 的本地记录?\n\n' +
    '只删本地记录(幂等状态 / 登记表 / 账号快照),链上数据不受影响,不可撤销。\n' +
    '账号快照(含私钥)会一并删除 —— 需要留存请先点「导出」。\n' +
    '下次播种时这些步骤会重新执行一遍(链上已存在的会被跳过)。')) return;
  apiFetch('/api/tool/seed/dataset/' + encodeURIComponent(id), { method: 'DELETE' })
    .then(function (r) { return r.json(); })
    .then(function (body) {
      if (!body.success) throw new Error(body.message || '删除失败');
      delete seedOv4.snapshots[id];
      if (typeof showToast === 'function') showToast('已删除 ' + ((body.data && body.data.removedStages) || 0) + ' 条本地记录', 'success');
      if (typeof refreshSeedOverview === 'function') refreshSeedOverview();
    })
    .catch(function (e) { if (typeof showToast === 'function') showToast('删除失败: ' + (e && e.message || e), 'error'); });
}

// 顶部「导出」与右栏「删除当前数据集的本地记录」:两个按钮此前都没有绑定(2026-12-09 调研实测)
function seedInitOverviewActions() {
  var exp = document.getElementById('seedOverviewExport');
  if (exp) exp.addEventListener('click', seedExportDatasetFile);
  var del = document.getElementById('seedDatasetDelete');
  if (del) del.addEventListener('click', seedDeleteCurrentDataset);
}

if (typeof document !== 'undefined' && document && typeof document.addEventListener === 'function' &&
    typeof document.getElementById === 'function') {
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', seedInitOverviewActions);
  else seedInitOverviewActions();
}
