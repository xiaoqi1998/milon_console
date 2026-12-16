// explorer_validator.js — 链上浏览 · 验证者页 & DID / VC 页
// 数据源（scan 索引直连）：validator/overview、validator/active_list、validator/pending_list、
// did/overview、did/vc_org_list
(function () {
  'use strict';

  var _seq = 0;

  function durationText(ms) {
    var n = Number(ms);
    if (!isFinite(n) || n < 0) return '—';
    if (n < 60000) return Math.round(n / 1000) + ' 秒';
    if (n < 3600000) return Math.round(n / 60000) + ' 分钟';
    if (n < 86400000) return (n / 3600000).toFixed(1) + ' 小时';
    return (n / 86400000).toFixed(1) + ' 天';
  }

  function amountText(raw, dec) {
    var a = explorerFmtAmount(raw, dec);
    return a === null ? explorerFmtNum(raw) : a;
  }

  function stakeAmount(v) {
    var a = explorerFmtAmount(v, 6);
    return a === null ? explorerFmtNum(v) : a;
  }

  function accountFromObj(o) {
    if (!o) return null;
    if (typeof o === 'string') return { address: o };
    return o;
  }

  // ---------- 验证者 ----------
  function renderValidators(route, routeSeq) {
    var seq = ++_seq;
    var root = document.getElementById('explorerView');
    if (!root) return;
    function stale() { return seq !== _seq || !explorerIsCurrent(routeSeq); }
    var PAGE_SIZE = 10;
    var activeTab = 'active';
    var page = 1;

    root.innerHTML =
      explorerPageHeadHtml('验证者', '活跃与待加入验证者、质押与收益（scan 索引，数据随 Epoch 轮换更新）。') +
      '<div id="exValOverview">' + explorerSkeletonHtml(2) + '</div>' +
      '<section class="seed-panel">' +
      '<div class="explorer-subtabs" id="exValTabs">' +
      '<button type="button" class="explorer-subtab active" data-val-tab="active">活跃验证者</button>' +
      '<button type="button" class="explorer-subtab" data-val-tab="pending">待加入</button>' +
      '</div><div id="exValList">' + explorerSkeletonHtml(5) + '</div></section>';

    document.getElementById('exValTabs').addEventListener('click', function (ev) {
      var b = ev.target && ev.target.closest ? ev.target.closest('[data-val-tab]') : null;
      if (!b || stale()) return;
      var k = b.getAttribute('data-val-tab');
      if (k === activeTab) return;
      activeTab = k;
      page = 1;
      document.querySelectorAll('#exValTabs [data-val-tab]').forEach(function (x) {
        x.classList.toggle('active', x.getAttribute('data-val-tab') === activeTab);
      });
      loadList();
    });

    scanFetch('/index/validator/overview').then(function (d) {
      if (stale()) return;
      d = d || {};
      var el = document.getElementById('exValOverview');
      if (!el) return;
      el.innerHTML = explorerKpisHtml([
        { label: '活跃验证者', value: explorerFmtNum(d.active_validators) },
        { label: '待加入验证者', value: explorerFmtNum(d.pending_validators) },
        { label: '当前 Epoch', value: explorerFmtNum(d.current_epoch) },
        { label: '距下次轮换', value: durationText(d.rotation_time_ms), title: 'rotation_time_ms = ' + d.rotation_time_ms },
        { label: '总质押', value: stakeAmount(d.total_staking), title: '原始值 ' + d.total_staking }
      ]);
    }).catch(function (err) {
      if (stale()) return;
      var el = document.getElementById('exValOverview');
      if (el) el.innerHTML = explorerDegradedHtml(err);
    });

    function loadList() {
      var box = document.getElementById('exValList');
      if (!box) return;
      box.innerHTML = explorerSkeletonHtml(5);
      var path = activeTab === 'active' ? '/index/validator/active_list' : '/index/validator/pending_list';
      scanFetch(path, { page: page, page_size: PAGE_SIZE }).then(function (d) {
        if (stale()) return;
        var list = (d && d.list) || [];
        var total = (d && d.total !== undefined && d.total !== null) ? Number(d.total) : list.length;
        if (!list.length) {
          box.innerHTML = explorerEmptyHtml(activeTab === 'pending' ? '当前没有待加入的验证者' : '暂无验证者');
          return;
        }
        var rows = '';
        list.forEach(function (v) {
          var owner = accountFromObj(v.owner);
          var st = String(v.status || '');
          var comm = (v.commission_rate_bps !== undefined && v.commission_rate_bps !== null)
            ? (Number(v.commission_rate_bps) / 100).toFixed(2) + '%' : '—';
          var apy = (v.apy !== undefined && v.apy !== null && v.apy !== '') ? v.apy + '%' : '—';
          rows += '<tr>' +
            '<td><span class="explorer-mono" title="' + explorerEsc(v.validator_id || '') + '">' + explorerEsc(explorerHashShort(v.validator_id, 8, 6)) + '</span> ' +
            (v.validator_id ? '<button type="button" class="explorer-copy" data-copy="' + explorerEsc(v.validator_id) + '">复制</button>' : '') + '</td>' +
            '<td>' + (owner && owner.address ? explorerAddrLinkHtml(owner.address, owner.alias) : '<span class="muted">—</span>') + '</td>' +
            '<td>' + explorerPill(st || '未知', st === 'Active' ? 'ok' : 'warn') + '</td>' +
            '<td class="num" title="' + explorerEsc(v.total_stake === undefined || v.total_stake === null ? '' : String(v.total_stake)) + '">' + explorerEsc(stakeAmount(v.total_stake)) + '</td>' +
            '<td class="num">' + explorerEsc(explorerFmtNum(v.stakers)) + '</td>' +
            '<td class="num">' + explorerEsc(apy) + '</td>' +
            '<td class="num">' + explorerEsc(comm) + '</td>' +
            '<td class="num">' + explorerEsc(v.join_epoch !== undefined && v.join_epoch !== null ? v.join_epoch : '—') + '</td>' +
            '<td class="num">' + explorerEsc(v.exit_epoch !== undefined && v.exit_epoch !== null ? v.exit_epoch : '—') + '</td>' +
            '<td class="num">' + explorerEsc(v.elapsed_days !== undefined && v.elapsed_days !== null ? v.elapsed_days : '—') + '</td>' +
            '<td class="num">' + explorerEsc(stakeAmount(v.accrued_reward)) + '</td>' +
            '</tr>';
        });
        box.innerHTML = explorerTableHtml([
          '验证者', '所有者', '状态', { label: '总质押', num: true }, { label: '质押人数', num: true },
          { label: 'APY', num: true }, { label: '佣金', num: true }, { label: '加入 Epoch', num: true },
          { label: '退出 Epoch', num: true }, { label: '已运行(天)', num: true }, { label: '累计奖励', num: true }
        ], rows) + explorerPagerHtml(total, page, PAGE_SIZE);
        explorerBindPager(box, function (dir) {
          if (stale()) return;
          var pages = Math.max(1, Math.ceil(total / PAGE_SIZE));
          var np = dir === 'next' ? page + 1 : page - 1;
          if (np < 1 || np > pages) return;
          page = np;
          loadList();
        });
      }).catch(function (err) {
        if (stale()) return;
        box.innerHTML = explorerDegradedHtml(err);
      });
    }
    loadList();
  }

  // ---------- DID / VC ----------
  function renderDid(route, routeSeq) {
    var seq = ++_seq;
    var root = document.getElementById('explorerView');
    if (!root) return;
    function stale() { return seq !== _seq || !explorerIsCurrent(routeSeq); }
    var PAGE_SIZE = 10;
    var page = 1;

    root.innerHTML =
      explorerPageHeadHtml('DID / VC', 'DID 总量与验证统计，以及 VC 发行组织（含角色与凭证 Schema）。') +
      '<div id="exDidOverview">' + explorerSkeletonHtml(2) + '</div>' +
      '<section class="seed-panel"><div class="seed-panel-h"><h3>VC 发行组织</h3><span class="explorer-sub" style="margin-left:auto" id="exDidOrgMeta"></span></div>' +
      '<div id="exDidOrgs">' + explorerSkeletonHtml(5) + '</div></section>';

    scanFetch('/index/did/overview').then(function (d) {
      if (stale()) return;
      d = d || {};
      var el = document.getElementById('exDidOverview');
      if (!el) return;
      el.innerHTML = explorerKpisHtml([
        { label: 'DID 总数', value: explorerFmtNum(d.total_dids) },
        { label: '已验证总数', value: explorerFmtNum(d.verified_totals) }
      ]);
    }).catch(function (err) {
      if (stale()) return;
      var el = document.getElementById('exDidOverview');
      if (el) el.innerHTML = explorerDegradedHtml(err);
    });

    function loadOrgs() {
      var box = document.getElementById('exDidOrgs');
      if (!box) return;
      box.innerHTML = explorerSkeletonHtml(5);
      scanFetch('/index/did/vc_org_list', { page: page, page_size: PAGE_SIZE }).then(function (d) {
        if (stale()) return;
        var list = (d && d.list) || [];
        var total = (d && d.total !== undefined && d.total !== null) ? Number(d.total) : list.length;
        var meta = document.getElementById('exDidOrgMeta');
        if (meta) meta.textContent = '共 ' + explorerFmtNum(total) + ' 个组织';
        if (!list.length) {
          box.innerHTML = explorerEmptyHtml('暂无 VC 发行组织');
          return;
        }
        var rows = '';
        list.forEach(function (o) {
          var rd = o.rpc_did || {};
          var idx = o.idx_did_vc_organization || {};
          var subj = idx.subject || {};
          var alias = rd.alias || subj.alias || '';
          var didStr = rd.did || '';
          var roles = (o.roles || []).map(function (r) { return explorerPill(String(r), 'info'); }).join(' ');
          var st = String(o.status || '');
          var schemas = o.credential_schemas || [];
          var schemaHtml = schemas.length ? schemas.map(function (sc) {
            return '<div><span class="explorer-mono">' + explorerEsc(sc.name || '未命名') + '</span> ' +
              '<span class="explorer-sub">' + explorerEsc(sc.id || '') + '</span> ' +
              (sc.id ? '<button type="button" class="explorer-copy" data-copy="' + explorerEsc(sc.id) + '">复制</button>' : '') + '</div>';
          }).join('') : '<span class="muted">—</span>';
          rows += '<tr>' +
            '<td>' + explorerAddrLinkHtml(o.account, alias) +
            (didStr ? '<div class="explorer-sub">' + explorerEsc(didStr) + '</div>' : '') + '</td>' +
            '<td>' + (roles || '<span class="muted">—</span>') + '</td>' +
            '<td>' + explorerPill(st || '未知', st === 'Active' ? 'ok' : 'warn') + '</td>' +
            '<td>' + schemaHtml + '</td>' +
            '<td><a class="btn btn-sm" href="' + explorerEsc(explorerAccountHref(o.account)) + '">查看账户</a></td>' +
            '</tr>';
        });
        box.innerHTML = explorerTableHtml(['组织账户 / DID', '角色', '状态', '凭证 Schema', ''], rows) +
          explorerPagerHtml(total, page, PAGE_SIZE);
        explorerBindPager(box, function (dir) {
          if (stale()) return;
          var pages = Math.max(1, Math.ceil(total / PAGE_SIZE));
          var np = dir === 'next' ? page + 1 : page - 1;
          if (np < 1 || np > pages) return;
          page = np;
          loadOrgs();
        });
      }).catch(function (err) {
        if (stale()) return;
        box.innerHTML = explorerDegradedHtml(err);
      });
    }
    loadOrgs();
  }

  window.explorerRenderValidators = renderValidators;
  window.explorerRenderDid = renderDid;
})();