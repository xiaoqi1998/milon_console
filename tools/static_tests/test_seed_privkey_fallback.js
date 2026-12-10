// tools/static_tests/test_seed_privkey_fallback.js
// 用法: node tools/static_tests/test_seed_privkey_fallback.js
// 2026-12-10 钱包导入事故回归:fndsa512 账号的 sha256 产物是种子摘要(64hex),
// 不是签名私钥(2562hex)——非 legacy 数据集禁止前端派生冒充私钥显示,
// 缺快照显示「快照缺失」;legacy(经典曲线纪元)维持派生。
const fs = require('fs');
const path = require('path');
const ROOT = path.join(__dirname, '..', '..');
const read = (p) => fs.readFileSync(path.join(ROOT, p), 'utf8');

let failed = 0;
function check(name, cond, detail) {
  if (cond) console.log('  ok  ' + name);
  else { failed++; console.error('FAIL  ' + name + (detail ? '\n      ' + detail : '')); }
}
let finished = false;
process.on('exit', (code) => { if (!finished && code === 0) process.exitCode = 1; });

eval(read('static/js/seed_shell.js'));      // seedEsc
eval(read('static/js/seed_overview.js'));   // seedSha256 / seedPrivKey / seedAttachKeys
eval(read('static/js/seed_overview_v4.js')); // seedOverviewModel / seedAcctRowHtml

const PHRASE = 'milon-devnet-seed-v1';
// sha256("milon-devnet-seed-v1:admin:admin") —— 与 Go SeedDeriveKey 一致
const SEED_SUMMARY = seedPrivKey(PHRASE, 'admin', 'admin');
const REAL_KEY_2562 = 'aa'.repeat(1281); // 真 Falcon 私钥形状(1281B hex)

function mkDs(legacy) {
  return {
    datasetId: '7737adb2bd490965', seedPhrase: PHRASE, legacy: !!legacy,
    entities: { accounts: [{ name: 'admin', did: '', status: 'ok' },
                            { name: 'test01', did: '', status: 'ok' }] },
  };
}

// ---------- v4 模型 ----------
let m = seedOverviewModel(mkDs(false), [
  { name: 'admin', keyType: 'fndsa512', privateKey: REAL_KEY_2562, address: 'ADDR1' },
], [], null);
let adm = m.accounts.find((a) => a.name === 'admin');
check('快照在:fndsa512 用快照真私钥(2562hex)', adm.privateKey === REAL_KEY_2562);
check('快照在:不标 keyMissing', !adm.keyMissing);

m = seedOverviewModel(mkDs(false), [], [], null);
adm = m.accounts.find((a) => a.name === 'admin');
check('非 legacy+缺快照:不得用 sha256 种子摘要冒充私钥', adm.privateKey === '' &&
  adm.privateKey !== SEED_SUMMARY, '得到 ' + String(adm.privateKey).slice(0, 16));
check('非 legacy+缺快照:标 keyMissing', adm.keyMissing === true);

m = seedOverviewModel(mkDs(true), [
  { name: 'admin', keyType: 'ed25519', address: 'ADDR1' },
], [], null);
adm = m.accounts.find((a) => a.name === 'admin');
check('legacy+经典曲线缺私钥:维持前端派生(64hex 即真私钥)', adm.privateKey === SEED_SUMMARY);

m = seedOverviewModel(mkDs(true), [
  { name: 'admin', keyType: 'fndsa512', address: 'ADDR1' },
], [], null);
adm = m.accounts.find((a) => a.name === 'admin');
check('legacy+fndsa512 缺私钥:同样不得派生', adm.privateKey === '');

// ---------- v1 seedAttachKeys ----------
let v1 = seedAttachKeys([{ name: 'admin', role: 'admin', curve: 'ed25519' },
                          { name: 'test01', role: 'user', curve: 'fndsa512' }], PHRASE);
check('v1:经典曲线行仍派生', v1[0].privateKey === SEED_SUMMARY);
check('v1:fndsa512 行不得派生种子摘要', !v1[1].privateKey, '得到 ' + String(v1[1].privateKey || '').slice(0, 16));

// ---------- 渲染:缺快照行给「快照缺失」提示 ----------
if (typeof seedOv4BalLoading === 'undefined') { global.seedOv4BalLoading = {}; }
seedOv4.reveal = {}; seedOv4.balances = {}; seedOv4.filter = ''; seedOv4.fold = false;
let rowHtml = seedAcctRowHtml({ name: 'admin', role: 'admin', roleLabel: '管理员',
  address: 'ADDR1', privateKey: '', keyMissing: true, alias: '', did: '', certs: 0 }, 0);
check('缺快照行渲染「快照缺失」提示', rowHtml.indexOf('快照缺失') >= 0);
let rowOk = seedAcctRowHtml({ name: 'admin', role: 'admin', roleLabel: '管理员',
  address: 'ADDR1', privateKey: REAL_KEY_2562, alias: '', did: '', certs: 0 }, 0);
check('有私钥行仍是遮蔽+显示/复制按钮', rowOk.indexOf('快照缺失') < 0 && rowOk.indexOf("data-kind=\"key\"") >= 0);

finished = true;
if (failed) { console.error('\n' + failed + ' 项失败'); process.exit(1); }
console.log('\n全部通过');
