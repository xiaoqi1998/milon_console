// test_pq_private_key.js — 抗量子 fndsa512 私钥支持静态测试（源码直抽纯函数 + 关键锚点）
// 运行: node test_pq_private_key.js
const fs = require('fs');
const path = require('path');
const ROOT = path.join(__dirname, '..', '..');
const appSrc = fs.readFileSync(path.join(ROOT, 'static', 'js', 'app.js'), 'utf8');
const bookSrc = fs.readFileSync(path.join(ROOT, 'static', 'js', 'account_book.js'), 'utf8');
const savedSrc = fs.readFileSync(path.join(ROOT, 'static', 'js', 'saved-instructions.js'), 'utf8');

let failed = 0;
function check(name, cond, detail) {
  if (cond) console.log('  ok  ' + name);
  else { failed++; console.log('FAIL  ' + name + (detail ? '\n      ' + detail : '')); }
}

// 抽取顶层函数文本（花括号配平）在沙箱中求值
function extractFn(src, name) {
  const start = src.indexOf('function ' + name + '(');
  if (start < 0) return '';
  let i = src.indexOf('{', start);
  let depth = 0;
  for (let j = i; j < src.length; j++) {
    if (src[j] === '{') depth++;
    else if (src[j] === '}') { depth--; if (depth === 0) return src.slice(start, j + 1); }
  }
  return '';
}

const fns = ['base58ToHex', 'guessPrivateKeyType', 'keyTypeNeedsPublicKey', 'accountKeyType']
  .map(n => extractFn(appSrc, n)).join('\n');
eval(fns);

// ---------- 1. 私钥识别纯函数 ----------
const hex2562 = 'a'.repeat(2562);
const hex64 = '6e2094268729669be15479216741c4f943203582810ecef2ae0a85b4fd6abef2';
check('2562 位 hex → fndsa512', guessPrivateKeyType(hex2562) === 'fndsa512');
check('0x 前缀 2562 位 hex → fndsa512', guessPrivateKeyType('0x' + hex2562) === 'fndsa512');
check('带空白 2562 位 hex → fndsa512', guessPrivateKeyType(hex2562.slice(0, 100) + '\n' + hex2562.slice(100)) === 'fndsa512');
check('32 字节 hex → secp256k1', guessPrivateKeyType(hex64) === 'secp256k1');
check('空串 → 空', guessPrivateKeyType('') === '');
// base58：1281 字节全 0x01 → 解码后 1281 字节
const b58Long = hexToBase58Local('01'.repeat(1281));
check('base58 1281 字节 → fndsa512', guessPrivateKeyType(b58Long) === 'fndsa512');
check('base58 32 字节 → secp256k1', guessPrivateKeyType(hexToBase58Local(hex64)) === 'secp256k1');
check('keyTypeNeedsPublicKey fndsa512', keyTypeNeedsPublicKey('fndsa512') === true && keyTypeNeedsPublicKey('secp256k1') === false);
check('accountKeyType 优先已存 keyType', accountKeyType({ keyType: 'ed25519', privateKey: hex2562 }) === 'ed25519');
check('accountKeyType 无 keyType 按私钥识别', accountKeyType({ privateKey: hex2562 }) === 'fndsa512');

function hexToBase58Local(hex) {
  const digits = '123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz';
  let num = BigInt('0x' + hex);
  let out = '';
  while (num > 0n) { out = digits[Number(num % 58n)] + out; num /= 58n; }
  return out;
}

// ---------- 2. IDL 执行配置表单锚点 ----------
check('IDL 私钥标签注明 fndsa512', /payer 私钥 \(hex\/base58，支持 fndsa512 抗量子\)/.test(appSrc));
check('IDL 增加 payerPublicKey 输入', appSrc.includes("'payerPublicKey'") && appSrc.includes("'payer 公钥 (fndsa512 必填, hex/base58)'"));
check('IDL 增加 ownerPublicKey 输入', appSrc.includes("'ownerPublicKey'") && appSrc.includes("'owner 公钥 (fndsa512 必填, hex/base58)'"));
check('IDL 增加 ixPublicKey 输入', appSrc.includes("'ixPublicKey'") && appSrc.includes("'ix 公钥 (fndsa512 必填, hex/base58)'"));
check('IDL sigRow 支持公钥联动', appSrc.includes('row.idlSetPublicKey = function'));
check('IDL 提交带 keyType=fndsa512', appSrc.includes("payload.keyType = 'fndsa512'"));
check('IDL 缺少公钥时给出明确报错', appSrc.includes('抗量子格式：请填写'));
check('idlAccountPublicKey 不再写死 secp256k1', !/body: JSON\.stringify\(\{ privateKey: acc\.privateKey\.replace\(\/\\s\/g, ''\), keyType: 'secp256k1' \}\)/.test(appSrc));

// ---------- 3. 账户管理 / 账号本 / 保存指令锚点 ----------
check('addAccount 保存 keyType', /function addAccount\(data\)[\s\S]*keyType: keyType/.test(appSrc));
check('账户管理保存前校验公钥', appSrc.includes('fndsa512 抗量子私钥必须填写公钥'));
check('importAccounts 校验 fndsa512 公钥', /function importAccounts[\s\S]*keyTypeNeedsPublicKey\(keyType\) && !publicKey/.test(appSrc));
check('账户详情显示曲线', appSrc.includes("buildAccountKeyRow('曲线'"));
check('账号本表单有公钥输入', bookSrc.includes('pkIn') && bookSrc.includes("panel.appendChild(mk('公钥', pkIn))"));
check('账号本归一识别 keyType', bookSrc.includes('accountBookGuessKeyType(e.privateKey)'));
check('账号本 fndsa512 校验公钥', bookSrc.includes('fndsa512 抗量子私钥必须同时提供 publicKey'));
check('保存指令 send 带 keyType/publicKey', savedSrc.includes('sendBody.keyType = opts.keyType') && savedSrc.includes('sendBody.publicKey = opts.publicKey'));
check('保存指令 send 取活跃账户签名材料', savedSrc.includes('activeAccountSendOpts(acc)'));
check('保存指令缺公钥阻止发送', savedSrc.includes('savedSigModeHasPublicKey'));

console.log(failed === 0 ? '\nALL PASS' : `\n${failed} FAILED`);
process.exit(failed === 0 ? 0 : 1);