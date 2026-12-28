// apiFetch：链上 API 的统一 fetch 封装——携带本地网络偏好（顶栏选择器
// 所选，存 localStorage['milonNetwork']）为 X-Milon-Network 头；无偏好不带头，
// 走服务端默认网络。网络管理/健康检查等服务元数据端点不走此封装。
function apiFetch(url, opt) {
  opt = opt || {};
  var net = localStorage.getItem('milonNetwork');
  if (net) {
    opt.headers = Object.assign({}, opt.headers, { 'X-Milon-Network': net });
  }
  return fetch(url, opt);
}

const ENDPOINTS = [
  { id: 'net-list', method: 'GET', path: '/api/network/list', summary: '获取网络列表', group: '网络管理' },
  { id: 'net-current', method: 'GET', path: '/api/network/current', summary: '获取当前网络', group: '网络管理' },
  { id: 'net-switch', method: 'POST', path: '/api/network/switch', summary: '切换网络', group: '网络管理',
    bodyTemplate: JSON.stringify({ network: 'devNet' }, null, 2) },
  { id: 'health', method: 'GET', path: '/api/health', summary: '健康检查', group: '系统' },
  { id: 'chain-head', method: 'GET', path: '/api/chain-head', summary: '获取链头', group: '系统' },
  { id: 'version', method: 'GET', path: '/api/version', summary: '版本指纹(开源地址+commit+二进制SHA256,支持本地构建核验)', group: '系统' },
  { id: 'mcp-tools', method: 'GET', path: '/api/mcp/tools', summary: 'MCP 工具清单（与 /mcp 注册表同源，含分组与 REST 映射）', group: '系统' },
  { id: 'acc-info', method: 'GET', path: '/api/accounts/:address', summary: '获取账户信息', group: '账户',
    pathParams: [{ name: 'address', ph: 'base58地址' }] },
  { id: 'acc-resources', method: 'GET', path: '/api/accounts/:address/resources', summary: '获取账户资源', group: '账户',
    pathParams: [{ name: 'address', ph: 'base58地址' }] },
  { id: 'acc-generate', method: 'POST', path: '/api/accounts/generate', summary: '生成账户', group: '账户',
    bodyTemplate: JSON.stringify({ keyType: 'fndsa512' }, null, 2) },
  { id: 'acc-summary', method: 'GET', path: '/api/accounts/:address/summary', summary: '地址全景(余额+冻结+冷却+DID聚合)', group: '账户',
    pathParams: [{ name: 'address', ph: 'base58地址' }] },
  { id: 'tx-hash', method: 'GET', path: '/api/transactions/:hash', summary: '按哈希查交易', group: '交易',
    pathParams: [{ name: 'hash', ph: 'hex或base58' }] },
  { id: 'tx-events', method: 'GET', path: '/api/transactions/:hash/events', summary: '获取交易事件', group: '交易',
    pathParams: [{ name: 'hash', ph: 'hex或base58' }],
    queryParams: [{ name: 'typeTag', ph: '可选' }] },
  { id: 'tx-wait', method: 'GET', path: '/api/transactions/:hash/wait', summary: '等待交易确认', group: '交易',
    pathParams: [{ name: 'hash', ph: 'hex或base58' }],
    queryParams: [{ name: 'timeoutSecs', ph: '60' }] },
  { id: 'idl-apps', method: 'GET', path: '/api/idl/apps', summary: 'IDL app 轻量清单(名称/简介/方法数)', group: 'IDL' },
  { id: 'idl-methods', method: 'GET', path: '/api/idl/apps/:appName/methods', summary: '单 app 全量方法明细', group: 'IDL',
    pathParams: [{ name: 'appName', ph: 'token' }] },
  { id: 'write-safe', method: 'POST', path: '/api/write-safe', summary: '安全版合约写(先模拟再上链)', group: '合约',
    bodyTemplate: JSON.stringify({ appName: 'token', methodName: 'Transfer', args: { to: 'base58地址', amount: 1000 }, paymentMode: 'unified_payer_all', payerPrivateKey: 'hex或base58私钥', payerAddress: 'base58地址', signatureMode: { type: 'pubkey', publicKey: '0x压缩公钥hex' } }, null, 2) },
  { id: 'error-lookup', method: 'GET', path: '/api/errors/:query', summary: '错误码翻译(API码表+IDL链上错误)', group: '系统',
    pathParams: [{ name: 'query', ph: '521或Cooldown' }] },
  { id: 'transfer-mil', method: 'POST', path: '/api/tool/transfer-mil', summary: 'MIL 转账快捷封装(内部派生地址+填固定参数)', group: '合约',
    bodyTemplate: JSON.stringify({ to: 'base58地址', amount: 1000000, privateKey: 'hex或base58私钥', keyType: 'secp256k1', wait: true, waitTimeoutSecs: 60 }, null, 2) },
  { id: 'tx-track', method: 'GET', path: '/api/transactions/:hash/track', summary: '交易全链路追踪(存在+等待+事件聚合,终态status; view=summary 轻量投影)', group: '交易',
    pathParams: [{ name: 'hash', ph: 'hex或base58' }],
    queryParams: [{ name: 'timeoutSecs', ph: '60' }, { name: 'view', ph: 'full|summary' }] },
  { id: 'tx-simulate', method: 'POST', path: '/api/transactions/simulate', summary: '底层模拟交易', group: '交易',
    bodyTemplate: JSON.stringify({ transactionPostcard: 'base64编码' }, null, 2) },
  { id: 'tx-submit', method: 'POST', path: '/api/transactions/submit', summary: '底层提交交易', group: '交易',
    bodyTemplate: JSON.stringify({ transactionPostcard: 'base64编码' }, null, 2) },
  { id: 'tx-inspect', method: 'POST', path: '/api/transactions/inspect', summary: '检测原始交易', group: '交易',
    bodyTemplate: JSON.stringify({ transactionPostcard: 'base64编码' }, null, 2) },
  { id: 'read', method: 'POST', path: '/api/read', summary: '读取视图函数', group: '合约',
    bodyTemplate: JSON.stringify({ appName: 'token', methodName: 'BalanceOf', args: { owner: 'base58地址' }, payerAddress: 'base58地址' }, null, 2) },
  { id: 'read-multi', method: 'POST', path: '/api/read/multi', summary: '多指令视图查询', group: '合约',
    bodyTemplate: JSON.stringify({ instructions: [{ appName: 'token', methodName: 'BalanceOf', args: { owner: 'base58地址' } }] }, null, 2),
    queryParams: [{ name: 'view', ph: 'decoded(缺省)|raw' }] },
  { id: 'simulate', method: 'POST', path: '/api/simulate', summary: '模拟合约调用', group: '合约',
    bodyTemplate: JSON.stringify({ appName: 'token', methodName: 'Transfer', args: { to: 'base58地址', amount: 1000 }, paymentMode: 'unified_payer_all', payerAddress: 'base58地址', signatureMode: { type: 'pubkey', publicKey: 'base58公钥' } }, null, 2) },
  { id: 'write', method: 'POST', path: '/api/write', summary: '写入交易', group: '合约',
    bodyTemplate: JSON.stringify({ appName: 'token', methodName: 'Transfer', args: { to: 'base58地址', amount: 1000 }, paymentMode: 'unified_payer_all', payerPrivateKey: 'hex或base58私钥', payerAddress: 'base58地址', signatureMode: { type: 'pubkey', publicKey: 'base58公钥' } }, null, 2) },
  { id: 'write-multi', method: 'POST', path: '/api/write/multi-agent', summary: '多方签名写入', group: '合约',
    bodyTemplate: JSON.stringify({ appName: 'token', methodName: 'Transfer', args: {}, paymentMode: 'unified_dual_sign', payerPrivateKey: '', payerAddress: '', ixPrivateKey: '', ixAddress: '', signatureMode: { type: 'pubkey', publicKey: '' } }, null, 2) },
  { id: 'write-multisig', method: 'POST', path: '/api/write/multisig', summary: '多签写入', group: '合约',
    bodyTemplate: JSON.stringify({ appName: 'token', methodName: 'Transfer', args: {}, paymentMode: 'split', ownerPrivateKey: '', ownerAddress: '', signatureMode: { type: 'pubkey', publicKey: '' } }, null, 2) },
  { id: 'block', method: 'GET', path: '/api/rpc/blocks/:height', summary: '获取区块', group: 'RPC',
    pathParams: [{ name: 'height', ph: '区块高度' }] },
  { id: 'resource', method: 'GET', path: '/api/rpc/resources/:hash', summary: '获取资源', group: 'RPC',
    pathParams: [{ name: 'hash', ph: 'hex 18字节' }] },
  { id: 'access-value', method: 'POST', path: '/api/rpc/access-value', summary: '获取访问值', group: 'RPC',
    bodyTemplate: JSON.stringify({ blobHashes: ['hex 32字节'] }, null, 2) },
  { id: 'derive-addr', method: 'POST', path: '/api/util/address/derive', summary: '从公钥派生地址', group: '工具',
    bodyTemplate: JSON.stringify({ publicKey: 'base58公钥', keyType: 'secp256k1' }, null, 2) },
  { id: 'derive-pub', method: 'POST', path: '/api/util/key/derive-public', summary: '从私钥派生公钥', group: '工具',
    bodyTemplate: JSON.stringify({ privateKey: 'hex或base58私钥', keyType: 'secp256k1' }, null, 2) },
  { id: 'sign', method: 'POST', path: '/api/util/sign', summary: '签名消息', group: '工具',
    bodyTemplate: JSON.stringify({ privateKey: 'hex或base58私钥', message: 'hex编码或明文', keyType: 'secp256k1' }, null, 2) },
  { id: 'verify', method: 'POST', path: '/api/util/verify', summary: '验签', group: '工具',
    bodyTemplate: JSON.stringify({ publicKey: 'base58公钥', message: 'hex编码或明文', signature: 'hex签名', keyType: 'secp256k1' }, null, 2) },
  { id: 'vc-attestation', method: 'POST', path: '/api/util/vc-attestation', summary: '生成VC凭证参数(DiscloseVcAttestation)', group: '工具',
    bodyTemplate: JSON.stringify({
      issuerPrivateKey: 'hex或base58私钥(32字节Ed25519 或 1281字节FN-DSA-512)',
      issuerPublicKey: 'hex或base58公钥(仅FN-DSA-512 issuer必填, /api/account/generate?keyType=fndsa512 生成)',
      // 可选 query: ?envelope=true 包统一信封返回(缺省回裸 milon-vc-disclosure 文档,MCP 已缺省携带),
      subjectPrivateKey: 'hex私钥(与subjectAddress二选一)',
      subjectAddress: 'base58地址(与subjectPrivateKey二选一)',
      credentialSchema: 'KycLevelCredential',
      credentialJson: '{"credentialSubject":{"id":"did:milon:subject","kycLevel":2},"id":"urn:uuid:12345678-1234-5678-1234-567812345678","issuer":"did:milon:issuer","type":["VerifiableCredential","KycLevelCredential"]}',
      validUntil: '2027-08-24T00:00:00.000Z(毫秒时间戳须 13 位;传 10 位秒级会被 400 拦截——链端按毫秒解释恒为 1970 年,披露报 1067 Invalid disclosed VC data);不传则缺省当前时间+1年',
      credentialName: 'KycLevel Credential',
      credentialDesc: 'A mock KYC credential for testing the DID web upload flow.'
    }, null, 2) },
  { id: 'mock-set', method: 'POST', path: '/api/util/mock/set', summary: '设置Mock返回内容,返回专属链接', group: '工具',
    bodyTemplate: JSON.stringify({ anyKey: '任意JSON，原样返回' }, null, 2) },
  { id: 'mock-get', method: 'GET', path: '/api/util/mock/:id', summary: '按ID获取Mock返回内容(原样返回)', group: '工具',
    pathParams: [{ name: 'id', ph: 'set 返回的 mock id' }] },
  { id: 'faucet-claim', method: 'POST', path: '/api/faucet/claim', summary: '领取水龙头代币', group: '水龙头',
    bodyTemplate: JSON.stringify({ privateKey: 'hex或base58私钥', address: 'base58地址', signatureMode: { type: 'pubkey', publicKey: 'base58公钥' } }, null, 2) },
  { id: 'faucet-balance', method: 'GET', path: '/api/faucet/balance/:address', summary: '查询MIL余额', group: '水龙头',
    pathParams: [{ name: 'address', ph: 'base58地址' }] },
  { id: 'bulk-transfer', method: 'POST', path: '/api/tool/bulk-transfer', summary: '批量生成账户并归集MIL', group: '工具',
    bodyTemplate: JSON.stringify({ count: 1000, toAddress: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA', concurrency: 16 }, null, 2) },
  { id: 'bulk-transfer-status', method: 'GET', path: '/api/tool/bulk-transfer/:id', summary: '查询归集任务进度', group: '工具',
    pathParams: [{ name: 'id', ph: '任务ID (jobId)' }] },
  { id: 'vc-by-account', method: 'GET', path: '/api/tool/vc-by-account', summary: '按地址查持有(已披露)证书(identity.DisclosedVcs;发布方视角由前端聚合)', group: '工具',
    queryParams: [{ name: 'address', ph: 'base58地址' }] },
  { id: 'vc-flow', method: 'POST', path: '/api/tool/vc-flow', summary: 'VC签发披露全流程(领水+DID+组织+凭证)', group: '工具',
    bodyTemplate: JSON.stringify({
      issuerPrivateKey: 'hex或base58私钥(颁发者,仅Ed25519/FN-DSA-512,可用 /api/accounts/generate?keyType=ed25519 生成)',
      issuerPublicKey: '颁发者公钥(仅FN-DSA-512私钥时必填,取账户生成返回的publicKey)',
      issuerAddress: 'base58地址(可选,与issuerPrivateKey派生地址一致)',
      userPrivateKey: 'hex或base58私钥(个人用户,任意类型)',
      userPublicKey: '用户公钥(仅FN-DSA-512私钥时必填,取账户生成返回的publicKey)',
      userAddress: 'base58地址(必填!取账户生成时返回的address,服务端按其匹配曲线,防止私钥曲线歧义派生错地址)',
      credentialPrefix: 'Test',
      credentialCount: 5,
      validUntilMs: '毫秒时间戳(必须为未来时间,链端拒绝披露过期凭证);null=永久',
      issuerDid: { alias: '别名主体(可选,缺省自动生成 org+地址前8位)', autoAlias: true, suffix: null, services: [{ label: 'portal', serviceEndpoint: 'https://org.example.com' }], avatarUri: '头像URI(可选)' },
      userDid: { alias: '别名主体(可选,缺省自动生成 user+地址前8位)', autoAlias: true, suffix: null, services: [], avatarUri: '头像URI(可选)' }
    }, null, 2) },
  { id: 'sft-flow', method: 'POST', path: '/api/tool/sft-flow', summary: 'SFT全流程(创建SFT+slot+分发+合并+转移,参数控制步骤)', group: '工具',
    bodyTemplate: JSON.stringify({
      ownerPrivateKey: 'hex或base58私钥(owner,签slot/mint/merge/transfer并付gas,可用 /api/accounts/generate 生成)',
      ownerPublicKey: 'owner公钥(仅FN-DSA-512私钥时必填)',
      ownerAddress: 'base58地址(必填!取账户生成时返回的address,服务端按其匹配曲线)',
      sft: { address: '(可选)已有SFT地址,链上存在则跳过创建;不传整个sft对象=服务端生成新资源账户', privateKey: '(条件必填)sft.address指向的SFT不存在时,需资源账户私钥签名create_sft', publicKey: '(仅FN-DSA-512私钥时必填)' },
      sftMetadata: { name: 'Demo SFT(1..=128字符,创建新SFT时必填)', symbol: 'DSFT(1..=32字符)', coverUrl: 'https://example.com/sft.png', metadata: 'https://example.com/sft.json', attribute: 'series=2026&grade=S(约定:键=值,多键用&连接)' },
      royaltyBps: 50,
      slot: { slotId: 0, metadata: { name: 'Level-1 VIP Card', attribute: 'level=1&vip=true' }, isTransferable: true },
      distributions: [
        { to: '接收者A地址(base58)', amount: 40, metadata: { attribute: 'batch=b1' } },
        { to: '接收者B地址(base58)', amount: 60 },
        { to: 'owner自己地址(base58)', amount: 30, comment: 'merge 需要 owner 自持份额,直发给接收者的 token owner 份额为 0' }
      ],
      merge: { fromTokenId: 3, toTokenId: 1 },
      transfer: { tokenId: 1, to: '接收者C地址(base58)', amount: '缺省=该token全额份额;显式传必须为正数' }
    }, null, 2) },
  { id: 'did-create', method: 'POST', path: '/api/tool/did/create', summary: 'DID一键创建(别名+服务+头像,幂等补齐)', group: 'DID',
    bodyTemplate: JSON.stringify({
      privateKey: 'hex或base58私钥(FN-DSA-512私钥须同时传publicKey)',
      publicKey: '公钥(仅FN-DSA-512私钥时必填)',
      address: 'base58地址(必填!32字节私钥不同曲线派生不同地址,取账户生成返回的address)',
      subjectType: 'Personal',
      alias: 'alice(可选,不含数字后缀;非空则创建即绑别名)',
      suffix: null,
      services: [{ label: 'website', serviceEndpoint: 'https://example.com' }],
      avatarUri: 'https://cdn.example.com/avatar.png(可选,缺省占位URI)'
    }, null, 2) },
  { id: 'did-set-alias', method: 'POST', path: '/api/tool/did/set-alias', summary: '设置/更换DID别名(suffix可代填+撞名重试)', group: 'DID',
    bodyTemplate: JSON.stringify({ privateKey: 'hex或base58私钥', publicKey: '公钥(仅FN-DSA-512必填)', address: 'base58地址(必填)', alias: 'bob(不含数字后缀)', suffix: null }, null, 2) },
  { id: 'did-add-service', method: 'POST', path: '/api/tool/did/add-service', summary: '添加DID服务端点', group: 'DID',
    bodyTemplate: JSON.stringify({ privateKey: 'hex或base58私钥', address: 'base58地址(必填)', label: 'api', serviceEndpoint: 'https://example.com/api/v1' }, null, 2) },
  { id: 'did-update-service', method: 'POST', path: '/api/tool/did/update-service', summary: '更新指定DID服务端点', group: 'DID',
    bodyTemplate: JSON.stringify({ privateKey: 'hex或base58私钥', address: 'base58地址(必填)', id: 0, label: 'api-v2', serviceEndpoint: 'https://example.com/api/v2' }, null, 2) },
  { id: 'did-remove-service', method: 'POST', path: '/api/tool/did/remove-service', summary: '移除指定DID服务端点', group: 'DID',
    bodyTemplate: JSON.stringify({ privateKey: 'hex或base58私钥', address: 'base58地址(必填)', id: 0 }, null, 2) },
  { id: 'did-set-avatar', method: 'POST', path: '/api/tool/did/set-avatar-uri', summary: '设置DID头像URI', group: 'DID',
    bodyTemplate: JSON.stringify({ privateKey: 'hex或base58私钥', address: 'base58地址(必填)', avatarUri: 'https://cdn.example.com/new.png' }, null, 2) },
  { id: 'did-add-key', method: 'POST', path: '/api/tool/did/add-key', summary: '添加DID密钥', group: 'DID',
    bodyTemplate: JSON.stringify({ privateKey: 'hex或base58私钥(交易签名者)', address: 'base58地址(必填)', newPublicKey: 'base58公钥(加入文档的新公钥)', label: 'backup(可选)' }, null, 2) },
  { id: 'did-update-key', method: 'POST', path: '/api/tool/did/update-key', summary: '更新指定DID密钥', group: 'DID',
    bodyTemplate: JSON.stringify({ privateKey: 'hex或base58私钥', address: 'base58地址(必填)', id: 0, newPublicKey: 'base58公钥', label: 'rotated' }, null, 2) },
  { id: 'did-remove-key', method: 'POST', path: '/api/tool/did/remove-key', summary: '移除指定DID密钥(最后一把不可移)', group: 'DID',
    bodyTemplate: JSON.stringify({ privateKey: 'hex或base58私钥', address: 'base58地址(必填)', id: 1 }, null, 2) },
  { id: 'did-deactivate', method: 'POST', path: '/api/tool/did/deactivate', summary: '停用DID(不可逆,写操作全拒)', group: 'DID',
    bodyTemplate: JSON.stringify({ privateKey: 'hex或base58私钥', address: 'base58地址(必填)' }, null, 2) },
  { id: 'did-document', method: 'GET', path: '/api/tool/did/:address/document', summary: '查询DID文档(未创建404)', group: 'DID',
    pathParams: [{ name: 'address', ph: 'base58地址' }] },
  { id: 'did-name-binding', method: 'GET', path: '/api/tool/did/name-binding', summary: '按别名反查DID绑定', group: 'DID',
    queryParams: [{ name: 'name', ph: 'alice-1024(alias-数字完整名)' }] },
  { id: 'view-single', method: 'POST', path: '/api/view/single', summary: '底层单指令视图', group: '合约',
    bodyTemplate: JSON.stringify({ transactionPostcard: 'base64编码' }, null, 2) },
  { id: 'view-multi', method: 'POST', path: '/api/view/multi', summary: '底层多指令视图', group: '合约',
    bodyTemplate: JSON.stringify({ transactionPostcard: 'base64编码' }, null, 2) },
  { id: 'resource-path', method: 'GET', path: '/api/rpc/resource-paths/:hash', summary: '按哈希查资源路径', group: 'RPC',
    pathParams: [{ name: 'hash', ph: 'hex 18字节' }] },
];

const SDK_EXAMPLES = [
  { id: 'acc-info', title: '查询账户信息', desc: '通过地址查询账户余额和状态',
    go: `package main

import (
    "context"
    "fmt"
    "log"
)

func main() {
    client := milon.NewClient("https://api.milon.dev")
    
    ctx := context.Background()
    address := "0x1234...abcd"
    
    account, err := client.GetAccount(ctx, address)
    if err != nil {
        log.Fatal(err)
    }
    
    fmt.Printf("账户: %s\n", account.Address)
    fmt.Printf("余额: %d\n", account.Balance)
    fmt.Printf("序号: %d\n", account.SequenceNumber)
}`,
    python: `from milon_sdk import MilonClient

client = MilonClient("https://api.milon.dev")

address = "0x1234...abcd"
account = client.get_account(address)

print(f"账户: {account.address}")
print(f"余额: {account.balance}")
print(f"序号: {account.sequence_number}")
`,
    js: `import { MilonClient } from '@milon/sdk';

const client = new MilonClient('https://api.milon.dev');

const address = '0x1234...abcd';
const account = await client.getAccount(address);

console.log('账户:', account.address);
console.log('余额:', account.balance);
console.log('序号:', account.sequenceNumber);
` },
  { id: 'tx-transfer', title: '转账交易', desc: '发起一笔代币转账交易',
    go: `package main

import (
    "context"
    "fmt"
    "log"
)

func main() {
    client := milon.NewClient("https://api.milon.dev")
    senderKey := "0x...private_key..."
    
    ctx := context.Background()
    
    tx := milon.NewTransaction().
        WithAppName("token").
        WithMethod("transfer").
        WithArgs(map[string]interface{}{
            "to":     "0x5678...efgh",
            "amount": uint64(1000000),
        }).
        WithPayer(senderKey)
    
    resp, err := client.WriteTransaction(ctx, tx)
    if err != nil {
        log.Fatal(err)
    }
    
    fmt.Printf("交易哈希: %s\n", resp.Hash)
    fmt.Printf("状态: %s\n", resp.Status)
}`,
    python: `from milon_sdk import MilonClient, Transaction

client = MilonClient("https://api.milon.dev")
sender_key = "0x...private_key..."

tx = Transaction()
tx.app_name = "token"
tx.method = "transfer"
tx.args = {
    "to": "0x5678...efgh",
    "amount": 1000000,
}
tx.set_payer(sender_key)

resp = client.write_transaction(tx)
print(f"交易哈希: {resp.hash}")
print(f"状态: {resp.status}")
`,
    js: `import { MilonClient, Transaction } from '@milon/sdk';

const client = new MilonClient('https://api.milon.dev');
const senderKey = '0x...private_key...';

const tx = new Transaction()
  .setAppName('token')
  .setMethod('transfer')
  .setArgs({
    to: '0x5678...efgh',
    amount: 1000000,
  })
  .setPayer(senderKey);

const resp = await client.writeTransaction(tx);
console.log('交易哈希:', resp.hash);
console.log('状态:', resp.status);
` },
  { id: 'contract-read', title: '读取合约视图', desc: '调用合约的 view 函数读取数据',
    go: `package main

import (
    "context"
    "fmt"
    "log"
)

func main() {
    client := milon.NewClient("https://api.milon.dev")
    
    ctx := context.Background()
    
    result, err := client.Read(ctx, &milon.ReadRequest{
        AppName:     "token",
        MethodName:  "balance_of",
        Args: map[string]interface{}{
            "owner": "0x1234...abcd",
        },
        PayerAddress: "0x1234...abcd",
    })
    if err != nil {
        log.Fatal(err)
    }
    
    fmt.Printf("余额: %d\n", result.Value)
}`,
    python: `from milon_sdk import MilonClient

client = MilonClient("https://api.milon.dev")

result = client.read(
    app_name="token",
    method_name="balance_of",
    args={"owner": "0x1234...abcd"},
    payer_address="0x1234...abcd",
)

print(f"余额: {result.value}")
`,
    js: `import { MilonClient } from '@milon/sdk';

const client = new MilonClient('https://api.milon.dev');

const result = await client.read({
  appName: 'token',
  methodName: 'BalanceOf',
  args: { owner: '0x1234...abcd' },
  payerAddress: '0x1234...abcd',
});

console.log('余额:', result.value);
` },
  { id: 'gen-account', title: '生成账户', desc: '生成新的密钥对和地址',
    go: `package main

import (
    "fmt"
    "log"
    
    "github.com/milon/milon-go-sdk/crypto"
)

func main() {
    keyPair, err := crypto.GenerateKeyPair(crypto.Secp256k1)
    if err != nil {
        log.Fatal(err)
    }
    
    fmt.Printf("私钥: %s\n", keyPair.PrivateKey.Hex())
    fmt.Printf("公钥: %s\n", keyPair.PublicKey.Base58())
    fmt.Printf("地址: %s\n", keyPair.Address)
}`,
    python: `from milon_sdk.crypto import generate_key_pair, KeyType

key_pair = generate_key_pair(KeyType.SECP256K1)

print(f"私钥: {key_pair.private_key.hex()}")
print(f"公钥: {key_pair.public_key.base58()}")
print(f"地址: {key_pair.address}")
`,
    js: `import { generateKeyPair, KeyType } from '@milon/sdk/crypto';

const keyPair = generateKeyPair(KeyType.Secp256k1);

console.log('私钥:', keyPair.privateKey.hex());
console.log('公钥:', keyPair.publicKey.base58());
console.log('地址:', keyPair.address);
` },
  { id: 'wait-tx', title: '等待交易确认', desc: '提交交易并等待确认',
    go: `package main

import (
    "context"
    "fmt"
    "log"
    "time"
)

func main() {
    client := milon.NewClient("https://api.milon.dev")
    
    ctx := context.Background()
    txHash := "0x...tx_hash..."
    
    resp, err := client.WaitForTransaction(ctx, txHash, 60*time.Second)
    if err != nil {
        log.Fatal(err)
    }
    
    if resp.Success {
        fmt.Println("交易已确认!")
        fmt.Printf("区块高度: %d\n", resp.BlockHeight)
    } else {
        fmt.Printf("交易失败: %s\n", resp.ErrorMessage)
    }
}`,
    python: `from milon_sdk import MilonClient

client = MilonClient("https://api.milon.dev")

tx_hash = "0x...tx_hash..."
resp = client.wait_for_transaction(tx_hash, timeout=60)

if resp.success:
    print("交易已确认!")
    print(f"区块高度: {resp.block_height}")
else:
    print(f"交易失败: {resp.error_message}")
`,
    js: `import { MilonClient } from '@milon/sdk';

const client = new MilonClient('https://api.milon.dev');

const txHash = '0x...tx_hash...';
const resp = await client.waitForTransaction(txHash, 60000);

if (resp.success) {
  console.log('交易已确认!');
  console.log('区块高度:', resp.blockHeight);
} else {
  console.log('交易失败:', resp.errorMessage);
}
` },
];

const ERROR_CODES = [
  { code: 0, name: 'SUCCESS', desc: '请求成功', solution: '操作已成功完成，无需额外处理。' },
  { code: 400, name: 'INVALID_ARGUMENT', desc: '请求参数无效或格式错误', solution: '请检查请求参数是否完整，格式是否正确。路径参数、查询参数和请求体都需要符合 API 规范。' },
  { code: 401, name: 'UNAUTHENTICATED', desc: '未认证，缺少有效的 API 密钥', solution: '请在请求头中添加有效的 Authorization 字段，或检查 API Key 是否正确。' },
  { code: 403, name: 'PERMISSION_DENIED', desc: '权限不足，无法访问该资源', solution: '请确认您的账户是否有访问该资源的权限，或联系管理员提升权限。' },
  { code: 404, name: 'NOT_FOUND', desc: '请求的资源不存在', solution: '请检查请求的 URL 和参数是否正确，确认资源确实存在。' },
  { code: 409, name: 'CONFLICT', desc: '资源冲突，例如账户已存在', solution: '资源已存在或状态冲突，请检查数据状态后重试。' },
  { code: 429, name: 'TOO_MANY_REQUESTS', desc: '请求频率超限', solution: 'API 调用次数已达到限制，请稍后重试或升级您的套餐。' },
  { code: 500, name: 'INTERNAL_ERROR', desc: '服务器内部错误', solution: '服务器出现未知错误，请稍后重试。如果问题持续存在，请联系技术支持。' },
  { code: 503, name: 'UNAVAILABLE', desc: '服务暂时不可用', solution: '服务正在维护或暂时不可用，请稍后重试。可查看状态页了解服务状态。' },
  { code: -32000, name: 'INVALID_PARAMS', desc: 'RPC 调用参数无效', solution: '检查 RPC 方法的参数是否正确，参数类型和数量需匹配方法定义。' },
  { code: -32601, name: 'METHOD_NOT_FOUND', desc: 'RPC 方法不存在', solution: '请检查 RPC 方法名是否正确，参考 API 文档确认方法名称。' },
  { code: -32602, name: 'INVALID_PARAMS_RPC', desc: 'RPC 参数格式错误', solution: 'RPC 请求参数格式不正确，请检查参数结构和类型。' },
];

const state = {
  currentEndpoint: null,
  currentView: 'console',
  activeRespTab: 'json',
  activeLang: 'go',
  currentSdkExample: null,
  currentDocId: null,
  history: [],
  loading: false,
  lastResponse: null,
  // IDL 方法 Tab 专用状态
  idlMetadata: [],
  idlLoaded: false,
  currentIdlApp: null,
  currentIdlMethod: null,
  idlExecMode: 'simulate', // entry 方法：simulate | submit
  idlBatchMode: false,     // IDL 批量打包模式（多指令打包成单笔交易）
  idlBatchItems: [],       // 批次指令列表 [{appName, methodName, uid}]，同一方法可重复加入
  idlBatchSeq: 0,          // 批次项 uid 自增序列（用于区分重复方法并承载参数快照）
  idlActiveRespTab: 'idl-json',
  idlLastResponse: null,
  idlCollapsedApps: {}, // appName -> true 表示折叠；默认全部折叠
  idlTypes: {},       // appName -> Map<typeName, typeDef>（struct/enum 定义缓存）
  idlConstants: {},   // appName -> Map<constName, value>（常量缓存）
  idlErrors: {},      // appName -> Map<code, errorMeta>（错误码缓存）
  // 账户管理
  accounts: [],
  currentAccountId: null,
  accountExpanded: {},   // accountId -> true 表示展开详情
  accountKeyVisible: {}, // accountId -> true 表示私钥明文显示
  // 请求集合（测试流程保存与一键重放）
  collections: [],
  historyTab: 'history',   // history | collections
  expandedCollections: {}, // collectionId -> true 表示展开条目
  diffSelection: [],       // 已加入对比的历史条目 id（最多 2 条）
  replaying: false,        // 集合重放进行中标记
};

const MAX_HISTORY = 50;
const HISTORY_STORAGE_KEY = 'milon_api_history';
const ACCOUNTS_STORAGE_KEY = 'milon_accounts';
const CURRENT_ACCOUNT_KEY = 'milon_current_account';
const COLLECTIONS_STORAGE_KEY = 'milon_api_collections';

function $(id) {
  return document.getElementById(id);
}

function el(tag, attrs) {
  var node = document.createElement(tag);
  if (attrs) {
    for (var k in attrs) {
      if (k === 'class') node.className = attrs[k];
      else if (k === 'text') node.textContent = attrs[k];
      else if (k === 'html') node.innerHTML = attrs[k];
      else if (k.indexOf('on') === 0 && typeof attrs[k] === 'function')
        node.addEventListener(k.slice(2).toLowerCase(), attrs[k]);
      else if (attrs[k] != null) node.setAttribute(k, attrs[k]);
    }
  }
  for (var i = 2; i < arguments.length; i++) {
    var c = arguments[i];
    if (c == null) continue;
    if (Array.isArray(c)) {
      for (var j = 0; j < c.length; j++) {
        var cc = c[j];
        if (cc == null) continue;
        node.appendChild(typeof cc === 'string' ? document.createTextNode(cc) : cc);
      }
    } else {
      node.appendChild(typeof c === 'string' ? document.createTextNode(c) : c);
    }
  }
  return node;
}

function escapeHTML(s) {
  return String(s).replace(/[&<>]/g, function (c) {
    return { '&': '&amp;', '<': '&lt;', '>': '&gt;' }[c];
  });
}

// 线性 SVG 图标（与页面视觉统一：1.8px stroke、currentColor）
function svgIcon(name, size) {
  var s = size || 12;
  var span = el('span', { style: 'display:inline-flex;line-height:0;' });
  span.innerHTML = '<svg width="' + s + '" height="' + s + '" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">' + SVG_PATHS[name] + '</svg>';
  return span;
}
var SVG_PATHS = {
  bookmark: '<path d="M19 21l-7-5-7 5V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2z"/>',
  compare: '<rect x="3" y="4" width="7" height="16" rx="1"/><rect x="14" y="4" width="7" height="16" rx="1"/>',
  download: '<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="7 10 12 15 17 10"/><line x1="12" y1="15" x2="12" y2="3"/>',
  upload: '<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="17 8 12 3 7 8"/><line x1="12" y1="3" x2="12" y2="15"/>',
  trash: '<polyline points="3 6 5 6 21 6"/><path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6m3 0V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"/>',
  folder: '<path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z"/>',
  signal: '<path d="M22 12h-4l-3 9L9 3l-3 9H2"/>',
  grid: '<rect x="3" y="3" width="7" height="7" rx="1"/><rect x="14" y="3" width="7" height="7" rx="1"/><rect x="3" y="14" width="7" height="7" rx="1"/><rect x="14" y="14" width="7" height="7" rx="1"/>',
};

function showToast(msg, type) {
  var container = $('toastContainer');
  var toast = el('div', { class: 'toast ' + (type || 'info') });
  var icons = { success: '\u2713', error: '\u2715', info: '\u00b7', warning: '\u0021' };
  toast.appendChild(el('span', { class: 'toast-icon', text: icons[type || 'info'] || '\u00b7' }));
  toast.appendChild(el('span', { text: msg }));
  container.appendChild(toast);
  requestAnimationFrame(function () {
    toast.classList.add('show');
  });
  setTimeout(function () {
    toast.classList.remove('show');
    setTimeout(function () {
      if (toast.parentNode) toast.parentNode.removeChild(toast);
    }, 300);
  }, 2800);
}

function switchView(viewName) {
  state.currentView = viewName;
  document.querySelectorAll('.nav-tab').forEach(function (tab) {
    tab.classList.toggle('active', tab.getAttribute('data-view') === viewName);
  });
  document.querySelectorAll('.view').forEach(function (view) {
    view.classList.toggle('active', view.id === 'view-' + viewName);
  });
  // 切到 IDL Tab 时懒加载元数据
  if (viewName === 'idl' && !state.idlLoaded) {
    loadIDLMetadata();
  }
  // 切到「链上浏览」Tab 时进入 explorer 路由（hash 路由见 explorer_shell.js）
  if (viewName === 'explorer' && typeof explorerEnter === 'function') {
    explorerEnter();
  }
  // 切到「体检中心」Tab 时进入 checkup 路由（hash 路由见 checkup_shell.js）
  if (viewName === 'checkup' && typeof checkupEnter === 'function') {
    checkupEnter();
  }
}

function renderEndpoints(filter) {
  var tree = $('endpointTree');
  tree.innerHTML = '';
  var keyword = (filter || '').trim().toLowerCase();
  var groups = {};
  ENDPOINTS.forEach(function (ep) {
    if (keyword) {
      var hay = (ep.method + ' ' + ep.path + ' ' + ep.summary + ' ' + ep.group).toLowerCase();
      if (hay.indexOf(keyword) < 0) return;
    }
    if (!groups[ep.group]) groups[ep.group] = [];
    groups[ep.group].push(ep);
  });
  var groupOrder = ['网络管理', '系统', '账户', '交易', '合约', 'RPC', '水龙头', '工具'];
  var keys = groupOrder
    .filter(function (g) {
      return groups[g];
    })
    .concat(
      Object.keys(groups).filter(function (g) {
        return groupOrder.indexOf(g) < 0;
      })
    );
  if (keys.length === 0) {
    tree.appendChild(el('div', { class: 'empty-state small', text: '无匹配端点' }));
    return;
  }
  var count = 0;
  keys.forEach(function (group) {
    var gw = el('div', { class: 'endpoint-group' });
    gw.appendChild(el('div', { class: 'group-title', text: group }));
    groups[group].forEach(function (ep) {
      count++;
      gw.appendChild(
        el(
          'div',
          {
            class: 'endpoint-item' + (state.currentEndpoint && state.currentEndpoint.id === ep.id ? ' active' : ''),
            'data-id': ep.id,
            onclick: function () {
              selectEndpoint(ep.id);
            },
          },
          el('span', { class: 'endpoint-method ' + ep.method, text: ep.method }),
          el(
            'div',
            { class: 'endpoint-text' },
            el('span', { class: 'endpoint-name', text: ep.path }),
            el('span', { class: 'endpoint-desc', text: ep.summary })
          )
        )
      );
    });
    tree.appendChild(gw);
  });
  if (typeof appendSavedGroupToConsole === 'function') {
    count += appendSavedGroupToConsole(tree, keyword) || 0;
  }
  $('endpointCount').textContent = String(count);
}

function selectEndpoint(id) {
  var ep = ENDPOINTS.find(function (e) {
    return e.id === id;
  });
  if (!ep) return;
  state.currentEndpoint = ep;
  renderEndpoints($('endpointSearch').value);
  var m = $('currentMethod');
  m.textContent = ep.method;
  m.className = 'method-badge ' + ep.method;
  $('currentPath').textContent = ep.path;
  $('currentSummary').textContent = ep.summary;
  renderParams(ep);
  if (typeof explorerSyncResponseJump === 'function') explorerSyncResponseJump();
  if (window.innerWidth <= 768) $('endpointSidebar').classList.remove('open');
}

function renderParams(ep) {
  var body = $('editorBody');
  body.innerHTML = '';
  var hasContent = false;
  var activeAcc = getCurrentAccount();
  if (ep.pathParams && ep.pathParams.length) {
    hasContent = true;
    var sec = el('div', { class: 'param-section' });
    sec.appendChild(el('div', { class: 'param-section-title', text: '路径参数' }));
    ep.pathParams.forEach(function (p) {
      var prefilled = '';
      if (activeAcc && /address/i.test(p.name)) {
        prefilled = activeAcc.address;
      }
      var input = el('input', {
        class: 'param-input',
        'data-pkind': 'path',
        'data-pname': p.name,
        placeholder: p.ph || '',
        type: 'text',
        value: prefilled,
      });
      var rowChildren = [
        el('label', { class: 'param-label', text: ':' + p.name }),
        input,
      ];
      if (/hash/i.test(p.name)) {
        rowChildren.push(makeBase58ToggleBtn(input));
      }
      sec.appendChild(
        el('div', { class: 'param-row' }, rowChildren)
      );
    });
    body.appendChild(sec);
  }
  if (ep.queryParams && ep.queryParams.length) {
    hasContent = true;
    var qs = el('div', { class: 'param-section' });
    qs.appendChild(el('div', { class: 'param-section-title', text: '查询参数' }));
    ep.queryParams.forEach(function (p) {
      qs.appendChild(
        el(
          'div',
          { class: 'param-row' },
          el('label', { class: 'param-label', text: p.name }),
          el('input', {
            class: 'param-input',
            'data-pkind': 'query',
            'data-pname': p.name,
            placeholder: p.ph || '',
            type: 'text',
          })
        )
      );
    });
    body.appendChild(qs);
  }
  if (ep.method === 'POST') {
    hasContent = true;
    var bs = el('div', { class: 'param-section' });
    bs.appendChild(
      el(
        'div',
        { class: 'body-toolbar' },
        el('div', { class: 'param-section-title', text: '请求体 (JSON)' }),
        el(
          'div',
          { class: 'body-actions' },
          el('button', { class: 'body-format-btn', text: '格式化', onclick: formatBody }),
          el('button', { class: 'body-format-btn', text: '清空', onclick: clearBody }),
          (typeof SAVED_CONSOLE_ENDPOINTS !== 'undefined' && SAVED_CONSOLE_ENDPOINTS.indexOf(ep.id) >= 0
            ? el('button', {
                class: 'body-format-btn saved-save-btn',
                text: '存为指令',
                onclick: function () { saveConsoleBodyAsInstruction(ep); },
              })
            : null)
        )
      )
    );
    var ta = el('textarea', {
      class: 'body-editor',
      id: 'bodyEditor',
      spellcheck: 'false',
      placeholder: '{\n  // JSON 请求体\n}',
    });
    var bodyTpl = ep.bodyTemplate || '';
    if (activeAcc && bodyTpl) {
      if (activeAcc.address) bodyTpl = bodyTpl.split('base58地址').join(activeAcc.address);
      if (activeAcc.privateKey) bodyTpl = bodyTpl.split('hex或base58私钥').join(activeAcc.privateKey);
      if (activeAcc.publicKey) bodyTpl = bodyTpl.split('base58公钥').join(activeAcc.publicKey);
      // 抗量子账户：模板里缺省的经典曲线占位改为 fndsa512，避免显式 secp256k1 与 1281 字节私钥冲突
      if (accountKeyType(activeAcc) === 'fndsa512') {
        bodyTpl = bodyTpl.split('"secp256k1"').join('"fndsa512"');
      }
    }
    ta.value = bodyTpl;
    // 模板仍需要公钥但活跃账户只有私钥（如手动导入未填公钥）时，异步派生公钥并回填
    // （fndsa512 无法从私钥派生公钥，跳过派生，由用户从 account_generate 返回值里补填）
    var deriveKeyType = activeAcc && activeAcc.privateKey ? (accountKeyType(activeAcc) || 'secp256k1') : '';
    if (activeAcc && activeAcc.privateKey && !activeAcc.publicKey && bodyTpl.indexOf('base58公钥') !== -1 && !keyTypeNeedsPublicKey(deriveKeyType)) {
      (function (acc, textarea) {
        apiFetch('/api/util/key/derive-public', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ privateKey: acc.privateKey.replace(/\s/g, ''), keyType: deriveKeyType })
        }).then(function (r) { return r.json(); }).then(function (resp) {
          if (resp && resp.success && resp.data && resp.data.publicKey) {
            acc.publicKey = resp.data.publicKey;
            if (textarea.value.indexOf('base58公钥') !== -1) {
              textarea.value = textarea.value.split('base58公钥').join(resp.data.publicKey);
            }
          }
        }).catch(function () {});
      })(activeAcc, ta);
    }
    bs.appendChild(ta);
    body.appendChild(bs);
  }
  if (!hasContent) {
    body.appendChild(
      el(
        'div',
        { class: 'empty-state' },
        el('div', { class: 'empty-icon-wrapper' }, el('div', { class: 'empty-glow' }), el('span', { class: 'empty-icon', text: '\u26a1' })),
        el('h3', { text: '无需参数' }),
        el('p', { text: '该端点无需参数\n直接点击「发送请求」按钮' })
      )
    );
  }
}

function formatBody() {
  var ta = $('bodyEditor');
  if (!ta) return;
  try {
    ta.value = JSON.stringify(JSON.parse(ta.value), null, 2);
    showToast('已格式化', 'success');
  } catch (e) {
    showToast('JSON 解析失败: ' + e.message, 'error');
  }
}

function clearBody() {
  var ta = $('bodyEditor');
  if (ta) ta.value = '';
  showToast('已清空', 'info');
}

function buildRequest() {
  var ep = state.currentEndpoint;
  if (!ep) return null;
  var url = ep.path;
  document.querySelectorAll('.param-input[data-pkind="path"]').forEach(function (inp) {
    var name = inp.getAttribute('data-pname');
    var val = inp.value.trim();
    url = url.replace(':' + name, encodeURIComponent(val));
  });
  var qs = [];
  document.querySelectorAll('.param-input[data-pkind="query"]').forEach(function (inp) {
    var name = inp.getAttribute('data-pname');
    var val = inp.value.trim();
    if (val !== '') qs.push(encodeURIComponent(name) + '=' + encodeURIComponent(val));
  });
  if (qs.length) url += '?' + qs.join('&');
  var body = null;
  if (ep.method === 'POST') {
    var ta = $('bodyEditor');
    if (ta && ta.value.trim()) body = ta.value.trim();
  }
  return { method: ep.method, url: url, body: body };
}

function buildCurl(req) {
  var origin = window.location.origin;
  var cmd = "curl -X " + req.method + " '" + origin + req.url + "'";
  if (req.body) {
    cmd += " \\\n  -H 'Content-Type: application/json'";
    cmd += " \\\n  -d '" + req.body.replace(/'/g, "'\\''") + "'";
  }
  return cmd;
}

async function sendRequest() {
  if (!state.currentEndpoint) {
    showToast('请先选择端点', 'error');
    return;
  }
  var req = buildRequest();
  if (!req) return;
  var missing = req.url.match(/:[^/?]+/);
  if (missing) {
    showToast('路径参数未填写: ' + missing[0], 'error');
    return;
  }
  state.loading = true;
  setSendLoading(true);
  showResponseLoading();
  // vc-flow 为同步全流程接口（约 10 笔交易逐笔等待确认），提前提示耗时避免误以为卡死
  if (state.currentEndpoint.id === 'vc-flow') {
    showToast('VC 全流程执行中：领水 + DID + 组织注册 + 凭证签发披露，约 30s~2min，请耐心等待', 'info');
  }
  // sft-flow 同样为同步全流程接口（每步一笔链上交易，逐笔等待确认）
  if (state.currentEndpoint.id === 'sft-flow') {
    showToast('SFT 全流程执行中：领水 + 创建SFT + 创建slot + 逐笔分发/合并/转移，每步一笔交易，请耐心等待', 'info');
  }
  var start = performance.now();
  try {
    var opt = { method: req.method, headers: {} };
    if (req.body) {
      opt.headers['Content-Type'] = 'application/json';
      opt.body = req.body;
    }
    var resp = await apiFetch(req.url, opt);
    var duration = Math.round(performance.now() - start);
    var text = await resp.text();
    var size = new Blob([text]).size;
    var data;
    try {
      data = JSON.parse(text);
    } catch (e) {
      data = text;
    }

    // bulk-transfer 为异步任务：POST 返回 jobId 后自动轮询进度，直到完成
    if (state.currentEndpoint.id === 'bulk-transfer' && data && data.data && data.data.jobId) {
      state.loading = false;
      setSendLoading(false);
      addToHistory(state.currentEndpoint, req, resp.status, duration, data);
      await pollBulkTransfer(data.data.jobId);
      return;
    }

    displayResponse(data, resp.status, duration, resp.headers, text, size);
    addToHistory(state.currentEndpoint, req, resp.status, duration, data);
  } catch (err) {
    var d2 = Math.round(performance.now() - start);
    displayError(err, d2);
    addToHistory(state.currentEndpoint, req, 0, d2, { error: String(err) });
  } finally {
    state.loading = false;
    setSendLoading(false);
  }
}

// sleep 毫秒级延迟。
function sleep(ms) {
  return new Promise(function (resolve) { setTimeout(resolve, ms); });
}

// pollBulkTransfer 轮询批量归集任务进度，实时刷新进度条，完成后展示最终结果。
async function pollBulkTransfer(jobId) {
  showToast('归集任务已启动: ' + jobId, 'info');
  var pollReq = { method: 'GET', url: '/api/tool/bulk-transfer/' + jobId, body: null };
  while (true) {
    await sleep(2000);
    var resp, data;
    try {
      resp = await apiFetch(pollReq.url);
      var text = await resp.text();
      try { data = JSON.parse(text); } catch (e) { data = text; }
    } catch (err) {
      // 网络抖动，继续轮询
      continue;
    }

    var job = data && data.data ? data.data : null;
    if (!job) continue;

    renderBulkProgress(job);

    if (job.status === 'completed') {
      showToast('归集完成: ' + job.success + '/' + job.count + ' 成功, ' + job.failed + ' 失败', job.failed ? 'warning' : 'success');
      var raw = JSON.stringify(data);
      displayResponse(data, resp.status, Math.round(job.finishedAt - job.startedAt), resp.headers, raw, new Blob([raw]).size);
      addToHistory(state.currentEndpoint, pollReq, resp.status, 0, data);
      return;
    }
  }
}

// renderBulkProgress 在响应区渲染任务进度条。
function renderBulkProgress(job) {
  var pct = job.count > 0 ? Math.round((job.done / job.count) * 100) : 0;
  var jp = $('tab-json');
  jp.innerHTML = '';
  var box = el('div', { class: 'bulk-progress-box' });
  var title = el('div', { class: 'bulk-progress-title', text: '批量归集进行中  ' + job.done + ' / ' + job.count + '  (' + pct + '%)' });
  var barWrap = el('div', { class: 'bulk-progress-bar-wrap' });
  var bar = el('div', { class: 'bulk-progress-bar', style: 'width:' + pct + '%' });
  barWrap.appendChild(bar);
  var meta = el('div', { class: 'bulk-progress-meta', text: '成功 ' + job.success + ' · 失败 ' + job.failed + ' · 已归集 ' + formatAmount(job.totalTransferred) + ' MIL' });
  box.appendChild(title);
  box.appendChild(barWrap);
  box.appendChild(meta);
  jp.appendChild(box);
  $('statusBadge').className = 'status-badge loading';
  $('statusBadge').textContent = 'RUN';
  $('respTime').textContent = '--';
  $('respSize').textContent = '--';
}

// formatAmount 将最小单位换算为 MIL 展示（decimals=6）。
function formatAmount(units) {
  if (units === undefined || units === null) return '0';
  var n = Number(units) / 1_000_000;
  return n.toLocaleString('zh-CN', { maximumFractionDigits: 2 });
}

function setSendLoading(loading) {
  var btn = $('sendBtn');
  btn.disabled = loading;
  btn.querySelector('span:last-child').textContent = loading ? '发送中...' : '发送请求';
}

function showResponseLoading() {
  $('statusBadge').className = 'status-badge loading';
  $('statusBadge').textContent = '请求中';
  $('respTime').textContent = '--';
  $('respSize').textContent = '--';
  var jp = $('tab-json');
  jp.innerHTML = '';
  var overlay = el('div', { class: 'loading-overlay' });
  overlay.appendChild(el('div', { class: 'spinner' }));
  jp.appendChild(overlay);
  $('tab-headers').innerHTML = '<div class="empty-state small"><p>请求中...</p></div>';
  $('tab-curl').innerHTML = '<div class="empty-state small"><p>请求中...</p></div>';
}

function extractGasInfo(data) {
  if (!data) return null;
  if (data.gasCharged !== undefined) return data.gasCharged;
  if (data.GasCharged !== undefined) return data.GasCharged;
  if (data.receipt && data.receipt.gasCharged !== undefined) return data.receipt.gasCharged;
  if (data.receipt && data.receipt.GasCharged !== undefined) return data.receipt.GasCharged;
  return null;
}

function queryTransactionStatus(txHash) {
  if (!txHash) return;
  selectEndpoint('tx-wait');
  var hashInput = document.querySelector('.param-input[data-pkind="path"][data-pname="hash"]');
  if (hashInput) hashInput.value = String(txHash);
  showToast('已切换到「等待交易确认」并填入交易哈希', 'success');
}

// hexToBase58 将 hex 编码的字节（可带 0x 前缀）转换为 Bitcoin 标准 base58 字符串。
function hexToBase58(hexStr) {
  if (!hexStr) return '';
  var hex = String(hexStr).trim();
  if (hex.startsWith('0x') || hex.startsWith('0X')) hex = hex.slice(2);
  hex = hex.replace(/[^0-9a-fA-F]/g, '');
  if (hex.length === 0) return '';
  // 前导 0 字节 -> 前导 '1'
  var leadingZeros = 0;
  for (var i = 0; i < hex.length; i += 2) {
    if (hex.substr(i, 2) === '00') leadingZeros++;
    else break;
  }
  var digits = '123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz';
  var bytes = [];
  for (var j = 0; j < hex.length; j += 2) {
    bytes.push(parseInt(hex.substr(j, 2), 16));
  }
  var b58 = [];
  var num = BigInt('0x' + hex);
  if (num === 0n) {
    return '1'.repeat(bytes.length);
  }
  while (num > 0n) {
    var rem = num % 58n;
    num = num / 58n;
    b58.unshift(digits[Number(rem)]);
  }
  var result = '1'.repeat(leadingZeros) + b58.join('');
  return result;
}

// base58ToHex 将 base58 字符串解码回 hex（带 0x 前缀）。
function base58ToHex(b58Str) {
  if (!b58Str) return '';
  var s = String(b58Str).trim();
  var digits = '123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz';
  var val = 0n;
  for (var i = 0; i < s.length; i++) {
    var c = s[i];
    var d = digits.indexOf(c);
    if (d < 0) return ''; // 非法 base58 字符
    val = val * 58n + BigInt(d);
  }
  // 前导 '1' 表示前导 0 字节
  var leadingOnes = 0;
  for (var j = 0; j < s.length; j++) {
    if (s[j] === '1') leadingOnes++;
    else break;
  }
  if (val === 0n) {
    return '0x' + '00'.repeat(leadingOnes);
  }
  var hex = val.toString(16);
  if (hex.length % 2) hex = '0' + hex;
  return '0x' + '00'.repeat(leadingOnes) + hex;
}

// guessPrivateKeyType 从私钥形状推断曲线：fndsa512 完整私钥为 1281 字节
// （hex 2562 位，可带 0x 前缀；或 base58 解码后 1281 字节），其余按 32 字节经典私钥处理。
function guessPrivateKeyType(priv) {
  var s = String(priv || '').replace(/\s/g, '');
  if (!s) return '';
  var hexPart = s;
  if (hexPart.indexOf('0x') === 0 || hexPart.indexOf('0X') === 0) hexPart = hexPart.slice(2);
  if (/^[0-9a-fA-F]+$/.test(hexPart)) {
    return hexPart.length === 2562 ? 'fndsa512' : 'secp256k1';
  }
  var decoded = base58ToHex(s); // '0x...' 或 ''（非法 base58）
  if (decoded && decoded.length - 2 === 2562) return 'fndsa512';
  return 'secp256k1';
}

// keyTypeNeedsPublicKey 判断该曲线是否必须显式提供公钥（fndsa512 无法从私钥派生）。
function keyTypeNeedsPublicKey(keyType) {
  return keyType === 'fndsa512';
}

// accountKeyType 推断账户曲线：优先已保存 keyType，其次按私钥形状识别。
function accountKeyType(acc) {
  if (!acc) return '';
  if (acc.keyType) return acc.keyType;
  return guessPrivateKeyType(acc.privateKey) || 'secp256k1';
}

// looksLikeHex 判断字符串是否像 hex（允许 0x 前缀，其余全为 hex 字符）。
function looksLikeHex(str) {
  var s = String(str).trim();
  if (s.startsWith('0x') || s.startsWith('0X')) s = s.slice(2);
  s = s.replace(/[^0-9a-fA-F]/g, '');
  return s.length > 0 && s === String(str).trim().replace(/^0x/i, '');
}

// makeBase58ToggleBtn 创建一个按钮，点击后把关联输入框的 hex/base58 互转。
function makeBase58ToggleBtn(input) {
  var btn = el('button', {
    class: 'base58-toggle-btn',
    type: 'button',
    title: 'hex ⇄ base58 互转',
    text: '⇄ base58',
  });
  btn.addEventListener('click', function () {
    var v = (input.value || '').trim();
    if (!v) {
      showToast('输入框为空', 'error');
      return;
    }
    var out;
    if (looksLikeHex(v)) {
      out = hexToBase58(v);
    } else {
      out = base58ToHex(v);
    }
    if (!out) {
      showToast('无法识别该格式（需为 hex 或 base58）', 'error');
      return;
    }
    input.value = out;
    showToast('已转换：' + out, 'success');
  });
  return btn;
}

function displayResponse(data, statusCode, duration, headers, rawText, size) {
  var sc = $('statusBadge');
  var statusClass = statusCode >= 200 && statusCode < 300 ? 'success' : statusCode >= 400 ? 'error' : 'warning';
  sc.className = 'status-badge ' + statusClass;
  sc.textContent = String(statusCode);
  $('respTime').textContent = String(duration);
  $('respSize').textContent = formatSize(size || rawText.length);
  var jp = $('tab-json');
  jp.innerHTML = '';
  var gasValue = extractGasInfo(data);
  if (gasValue !== null) {
    jp.appendChild(el('div', {
      class: 'gas-info-banner',
      style: 'display:flex;align-items:center;gap:8px;padding:10px 14px;margin-bottom:12px;border-radius:4px;background:rgba(224,164,88,0.08);border:1px solid rgba(224,164,88,0.45);color:#e0a458;font-weight:600;font-size:14px;'
    },
      el('span', { text: 'GAS' , style: 'font-family:Consolas,monospace;font-size:11px;font-weight:700;letter-spacing:1px;border:1px solid rgba(224,164,88,0.45);border-radius:3px;padding:1px 6px;' }),
      el('span', { text: '费用: ' }),
      el('span', { style: 'color:#ecebe6;font-weight:700;', text: String(gasValue) })
    ));
  }
  if (state.currentEndpoint && state.currentEndpoint.id === 'faucet-claim' && data && typeof data === 'object' && data.txHash) {
    jp.appendChild(el('div', {
      class: 'faucet-txhash-box',
      style: 'display:flex;align-items:center;flex-wrap:wrap;gap:8px;padding:10px 14px;margin-bottom:12px;border-radius:4px;background:rgba(224,164,88,0.06);border:1px solid rgba(224,164,88,0.4);'
    },
      el('span', { style: 'color:#e0a458;font-weight:600;', text: '领水交易哈希:' }),
      el('code', { style: 'color:#ecebe6;background:rgba(255,255,255,0.06);padding:2px 6px;border-radius:3px;word-break:break-all;', text: String(data.txHash) }),
      el('button', {
        class: 'btn btn-primary',
        style: 'padding:4px 12px;font-size:13px;',
        onclick: function () { queryTransactionStatus(data.txHash); }
      }, el('span', { text: '查询交易状态' }))
    ));
  }
  if (typeof data === 'string') {
    jp.appendChild(el('pre', { class: 'raw-viewer', text: data || '(空响应)' }));
  } else {
    var pre = el('pre', { class: 'json-viewer' });
    pre.innerHTML = formatJSON(data);
    jp.appendChild(pre);
  }
  // rawTx panel: toggle to view raw transaction structure
  // data is the full response envelope {success, data:{...}, message, code}; rawTx lives under data.data.rawTx.
  // Also support data.rawTx for endpoints that return rawTx at the top level.
  var rawTxData = null;
  if (data && typeof data === 'object') {
    if (data.data && data.data.rawTx) rawTxData = data.data.rawTx;
    else if (data.rawTx) rawTxData = data.rawTx;
  }
  if (rawTxData) {
    var rawTxBanner = el('div', {
      class: 'rawtx-banner',
      style: 'display:flex;align-items:center;gap:8px;padding:10px 14px;margin-top:12px;border-radius:4px;background:rgba(154,143,208,0.08);border:1px solid rgba(154,143,208,0.4);color:#9a8fd0;font-weight:600;font-size:14px;cursor:pointer;user-select:none;'
    },
      el('span', { text: 'rawTx' , style: 'font-family:Consolas,monospace;font-size:11px;font-weight:700;letter-spacing:0.5px;border:1px solid rgba(154,143,208,0.45);border-radius:3px;padding:1px 6px;' }),
      el('span', { text: '查看原始交易体' }),
      el('span', { style: 'margin-left:auto;color:#6c6a63;font-size:12px;', text: '点击展开' })
    );
    var rawTxContent = el('div', {
      class: 'rawtx-content',
      style: 'display:none;margin-top:8px;border-radius:4px;background:rgba(0,0,0,0.35);border:1px solid #34343c;padding:12px;'
    });
    var toggleRawTx = function () {
      var expanded = rawTxContent.style.display !== 'none';
      rawTxContent.style.display = expanded ? 'none' : 'block';
      rawTxBanner.querySelector('span:last-child').textContent = expanded ? '▶ 点击展开' : '▼ 点击折叠';
    };
    rawTxBanner.onclick = toggleRawTx;
    // Build a structured view of rawTx
    var rawTxPre = el('pre', { class: 'json-viewer', style: 'max-height:480px;overflow:auto;' });
    rawTxPre.innerHTML = formatJSON(rawTxData);
    rawTxContent.appendChild(rawTxPre);
    // AuthBit legend
    var legend = el('div', { style: 'margin-top:10px;padding:8px 10px;background:rgba(255,255,255,0.04);border-radius:6px;font-size:12px;color:#9aa3b2;line-height:1.6;' },
      el('div', { style: 'color:#e0a458;font-weight:600;margin-bottom:4px;', text: 'AuthBit 位含义' }),
      el('div', { text: 'bit0~bit61 = 签第 N 个 ix, bit63 = 付 gas (payer)' }),
      el('div', { text: '0x8000000000000000 = 只付 gas | 0x0000000000000001 = 只签 ix0 | 0x8000000000000001 = 付 gas + 签 ix0' })
    );
    rawTxContent.appendChild(legend);
    jp.appendChild(rawTxBanner);
    jp.appendChild(rawTxContent);
  }
  var hp = $('tab-headers');
  hp.innerHTML = '';
  if (headers) {
    var tbl = el(
      'table',
      { class: 'headers-table' },
      el('thead', {}, el('tr', {}, el('th', { text: 'Header' }), el('th', { text: 'Value' })))
    );
    var tb = el('tbody', {});
    var seen = {};
    headers.forEach(function (val, key) {
      var lk = key.toLowerCase();
      if (seen[lk]) return;
      seen[lk] = true;
      tb.appendChild(el('tr', {}, el('td', { text: key }), el('td', { text: val })));
    });
    tbl.appendChild(tb);
    hp.appendChild(tbl);
  } else {
    hp.appendChild(el('div', { class: 'empty-state small', text: '无响应头' }));
  }
  var cp = $('tab-curl');
  cp.innerHTML = '';
  var req = buildRequest();
  if (req) {
    var curlCmd = buildCurl(req);
    cp.appendChild(el('pre', { class: 'raw-viewer', text: curlCmd }));
  }
  state.lastResponse = { data: data, rawText: rawText, statusCode: statusCode };
  if (typeof explorerSyncResponseJump === 'function') explorerSyncResponseJump();
}

function displayError(err, duration) {
  var sc = $('statusBadge');
  sc.className = 'status-badge error';
  sc.textContent = 'ERR';
  $('respTime').textContent = String(duration);
  $('respSize').textContent = '--';
  var msg = err && err.message ? err.message : String(err);
  $('tab-json').innerHTML = '';
  $('tab-json').appendChild(
    el(
      'div',
      { class: 'error-box', text: '请求失败: ' + msg + '\n\n请检查:\n- 后端服务是否启动\n- 网络是否可达\n- 是否存在跨域问题' }
    )
  );
  $('tab-headers').innerHTML = '<div class="empty-state small"><p>无响应头</p></div>';
  $('tab-curl').innerHTML = '<div class="empty-state small"><p>无 cURL</p></div>';
}

function formatSize(bytes) {
  if (bytes < 1024) return bytes + ' B';
  if (bytes < 1024 * 1024) return (bytes / 1024).toFixed(1) + ' KB';
  return (bytes / (1024 * 1024)).toFixed(1) + ' MB';
}

function formatJSON(obj) {
  var json = JSON.stringify(obj, null, 2);
  return escapeHTML(json)
    .replace(
      /("(\\u[a-zA-Z0-9]{4}|\\[^u]|[^\\"])*"(\s*:)?|\b(true|false|null)\b|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?)/g,
      function (match) {
        var cls = 'json-number';
        if (/^"/.test(match)) {
          cls = /:$/.test(match) ? 'json-key' : 'json-string';
        } else if (/true|false/.test(match)) {
          cls = 'json-boolean';
        } else if (/null/.test(match)) {
          cls = 'json-null';
        }
        return '<span class="' + cls + '">' + match + '</span>';
      }
    )
    .replace(/([{}\[\],])/g, '<span class="json-punct">$1</span>')
    .replace(
      // 高亮 pass 的实际产物是 <span class="json-key">"txHash":</span>（冒号在 span 内），
      // 值 span 捕获组含 JSON 两侧引号——按钮正则须按此结构匹配，否则按钮永不生成（死代码）。
      /(<span class="json-key">"(?:txHash|tx_hash)":<\/span>\s*<span class="json-string">)([^<]*)(<\/span>)/g,
      function (_m, pre, val, post) {
        // 属性上下文转义：剥掉 JSON 字符串两侧引号后，把值内剩余引号实体化，
        // 防止值内 " 逃逸出 data-hash 属性注入事件处理器（XSS）。
        var attr = val.replace(/^"|"$/g, '').replace(/"/g, '&quot;');
        return pre + val + post +
          ' <button class="txhash-convert-btn" data-hash="' + attr + '" title="转换为 base58">⇄ base58</button>';
      }
    );
}

function copyCurl() {
  if (!state.currentEndpoint) {
    showToast('请先选择端点', 'error');
    return;
  }
  var req = buildRequest();
  if (!req) return;
  var cmd = buildCurl(req);
  copyToClipboard(cmd, function () {
    showToast('cURL 命令已复制', 'success');
  }, function () {
    showToast('复制失败', 'error');
  });
}

function copyResponse() {
  if (!state.lastResponse) {
    showToast('暂无响应数据', 'error');
    return;
  }
  var text = typeof state.lastResponse.data === 'string'
    ? state.lastResponse.data
    : JSON.stringify(state.lastResponse.data, null, 2);
  copyToClipboard(text, function () {
    showToast('响应已复制', 'success');
  }, function () {
    showToast('复制失败', 'error');
  });
}

function downloadResponse() {
  if (!state.lastResponse) {
    showToast('暂无响应数据', 'error');
    return;
  }
  var text = state.lastResponse.rawText || '';
  var blob = new Blob([text], { type: 'application/json' });
  var url = URL.createObjectURL(blob);
  var a = document.createElement('a');
  a.href = url;
  a.download = 'response.json';
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  URL.revokeObjectURL(url);
  showToast('响应已下载', 'success');
}

function copyToClipboard(text, onSuccess, onFail) {
  if (navigator.clipboard && navigator.clipboard.writeText) {
    navigator.clipboard.writeText(text).then(onSuccess, function () {
      fallbackCopy(text, onSuccess, onFail);
    });
  } else {
    fallbackCopy(text, onSuccess, onFail);
  }
}

function fallbackCopy(text, onSuccess, onFail) {
  var ta = document.createElement('textarea');
  ta.value = text;
  document.body.appendChild(ta);
  ta.select();
  try {
    document.execCommand('copy');
    onSuccess();
  } catch (e) {
    onFail();
  }
  document.body.removeChild(ta);
}

// MCP 接入卡片：/mcp 与页面同源同端口，跟随当前访问地址生成配置
// （与 buildCurl 的 window.location.origin 口径一致）。
// 三部分：客户端配置 tab（ZCode/Claude Code + Cursor）、鉴权配置示例、
// 工具清单（GET /api/mcp/tools 动态渲染 + 搜索过滤）。
var mcpState = { client: 'zcode', tools: null };

// buildAccountsConfig 把用户粘贴的账户数组 JSON 校验并编码为完整 mcpServers 配置。
// 纯本地：base64 编码在浏览器完成，私钥不发送到服务端。
// 返回 {ok:true, config} 或 {ok:false, error}；mcpUrl 缺省时配置里省略 url 字段。
// 校验口径与服务端 types.ParseConfiguredAccounts 对齐（结构级：必填/四曲线/fndsa512
// 公钥/地址唯一/上限 64；密钥派生级校验由服务端完成——浏览器无 SDK，不重复造轮子）。
function buildAccountsConfig(input, mcpUrl) {
  var text = (input || '').trim();
  if (!text) {
    return { ok: false, error: '请先粘贴账户数组 JSON' };
  }
  var arr;
  try {
    arr = JSON.parse(text);
  } catch (e) {
    return { ok: false, error: '不是合法 JSON：' + e.message };
  }
  if (!Array.isArray(arr)) {
    return { ok: false, error: '必须是 JSON 数组（形如 [{...},{...}]）' };
  }
  if (arr.length === 0) {
    return { ok: false, error: '数组为空：至少配置一个账户' };
  }
  if (arr.length > 64) {
    return { ok: false, error: '账户数 ' + arr.length + ' 超过上限 64' };
  }
  var KEY_TYPES = ['secp256k1', 'ed25519', 'bls12381', 'fndsa512'];
  var seen = {};
  for (var i = 0; i < arr.length; i++) {
    var a = arr[i] || {};
    var where = 'X-Milon-Accounts[' + i + ']';
    if (!a.address || typeof a.address !== 'string') {
      return { ok: false, error: where + ': address 必填（base58 地址）' };
    }
    if (seen[a.address]) {
      return { ok: false, error: where + ': 地址重复 ' + a.address };
    }
    seen[a.address] = true;
    if (!a.privateKey || typeof a.privateKey !== 'string') {
      return { ok: false, error: where + ': privateKey 必填（hex 或 base58）' };
    }
    if (a.keyType && KEY_TYPES.indexOf(a.keyType) < 0) {
      return { ok: false, error: where + ': keyType ' + a.keyType + ' 不支持（可选 secp256k1/ed25519/bls12381/fndsa512）' };
    }
    if (a.keyType === 'fndsa512' && !a.publicKey) {
      return { ok: false, error: where + ': keyType fndsa512 必须携带 publicKey（897 字节抗量子公钥，account_generate 返回里有；服务端无法从私钥派生）' };
    }
  }
  var milon = { headers: { 'X-Milon-Accounts': utf8ToBase64(JSON.stringify(arr)) } };
  if (mcpUrl) {
    milon.url = mcpUrl;
  }
  return { ok: true, config: { mcpServers: { milon: milon } } };
}

// utf8ToBase64:TextEncoder 先转 UTF-8 字节再编码，中文等非 Latin1 字符安全
//（直接 btoa(中文) 会抛 InvalidCharacterError）。
function utf8ToBase64(s) {
  var bytes = new TextEncoder().encode(s);
  var bin = '';
  for (var i = 0; i < bytes.length; i++) {
    bin += String.fromCharCode(bytes[i]);
  }
  return btoa(bin);
}

// initMcpAccountsGen 接线「配置操作账户」生成器：粘贴 JSON → 本地校验+base64 →
// 完整配置预览 + 一键复制；附带占位符示范配置。
function initMcpAccountsGen(mcpUrl) {
  var sample = {
    mcpServers: {
      milon: {
        url: mcpUrl,
        headers: { 'X-Milon-Accounts': '<base64(JSON数组)，用下方生成器或命令行产出>' }
      }
    }
  };
  $('mcpAccountsSample').textContent = JSON.stringify(sample, null, 2);

  $('mcpAccountsGenBtn').addEventListener('click', function () {
    var errEl = $('mcpAccountsErr');
    var result = buildAccountsConfig($('mcpAccountsInput').value, mcpUrl);
    if (!result.ok) {
      errEl.textContent = result.error;
      errEl.classList.remove('mcp-hidden');
      $('mcpAccountsPreviewWrap').classList.add('mcp-hidden');
      return;
    }
    errEl.classList.add('mcp-hidden');
    $('mcpAccountsPreview').textContent = JSON.stringify(result.config, null, 2);
    $('mcpAccountsPreviewWrap').classList.remove('mcp-hidden');
  });

  $('mcpAccountsCopyBtn').addEventListener('click', function () {
    copyToClipboard($('mcpAccountsPreview').textContent, function () {
      showToast('账户配置已复制', 'success');
    }, function () {
      showToast('复制失败', 'error');
    });
  });
}

function initMcpCard() {
  var mcpUrl = window.location.origin + '/mcp';
  var zcodeText = JSON.stringify(
    { mcpServers: { milon: { url: mcpUrl } } },
    null, 2
  );
  var cursorText = JSON.stringify(
    { mcpServers: { milon: { url: mcpUrl } } },
    null, 2
  );
  var authText = JSON.stringify(
    { mcpServers: { milon: { url: mcpUrl, headers: { Authorization: 'Bearer <your-token>' } } } },
    null, 2
  );
  $('mcpConfigJson').textContent = zcodeText;
  $('mcpCursorConfigJson').textContent = cursorText;
  $('mcpAuthConfigJson').textContent = authText;

  function activeConfig() {
    return mcpState.client === 'cursor' ? cursorText : zcodeText;
  }
  $('mcpCopyBtn').addEventListener('click', function () {
    copyToClipboard(activeConfig(), function () {
      showToast('MCP 配置已复制', 'success');
    }, function () {
      showToast('复制失败', 'error');
    });
  });
  $('mcpAuthCopyBtn').addEventListener('click', function () {
    copyToClipboard(authText, function () {
      showToast('鉴权配置已复制', 'success');
    }, function () {
      showToast('复制失败', 'error');
    });
  });

  initMcpAccountsGen(mcpUrl);

  // 客户端 tab 切换（配置 JSON 与复制按钮跟随）
  document.querySelectorAll('.mcp-tab').forEach(function (tab) {
    tab.addEventListener('click', function () {
      mcpState.client = tab.getAttribute('data-client');
      document.querySelectorAll('.mcp-tab').forEach(function (t) {
        t.classList.toggle('active', t === tab);
      });
      $('mcpPaneZcode').classList.toggle('mcp-hidden', mcpState.client !== 'zcode');
      $('mcpPaneCursor').classList.toggle('mcp-hidden', mcpState.client !== 'cursor');
      $('mcpCopyBtnLabel').textContent = mcpState.client === 'cursor' ? '复制 Cursor 配置' : '复制配置';
    });
  });

  $('mcpToolSearch').addEventListener('input', function () {
    if (mcpState.tools) renderMcpTools(mcpState.tools, this.value.trim().toLowerCase());
  });

  loadMcpTools();
}

// mcpEscapeHtml 转义工具清单文本（名称/描述/路径来自服务端，仍防注入）。
function mcpEscapeHtml(s) {
  return String(s).replace(/&/g, '&amp;').replace(/</g, '&lt;')
    .replace(/>/g, '&gt;').replace(/"/g, '&quot;');
}

// renderMcpTools 按 group 分组渲染工具清单；q 非空时对
// 名称/描述/REST 路径做大小写不敏感的包含匹配。
function renderMcpTools(tools, q) {
  var groups = {};
  tools.forEach(function (t) {
    if (q && (t.name + ' ' + t.description + ' ' + t.method + ' ' + t.path).toLowerCase().indexOf(q) < 0) return;
    (groups[t.group] = groups[t.group] || []).push(t);
  });
  var order = [];
  tools.forEach(function (t) {
    if (groups[t.group] && order.indexOf(t.group) < 0) order.push(t.group);
  });

  var shown = 0;
  var html = '';
  order.forEach(function (g) {
    var items = groups[g];
    shown += items.length;
    html += '<div class="mcp-tool-group">' +
      '<div class="mcp-tool-group-title">' + mcpEscapeHtml(g) +
      ' <span class="mcp-tool-group-count">' + items.length + '</span></div>';
    items.forEach(function (t) {
      html += '<div class="mcp-tool-row">' +
        '<div class="mcp-tool-name">' + mcpEscapeHtml(t.name) + '</div>' +
        '<div class="mcp-tool-desc">' + mcpEscapeHtml(t.description) + '</div>' +
        '<div class="mcp-tool-rest"><span class="mcp-method-badge mcp-method-' + t.method.toLowerCase() + '">' + t.method + '</span><code>' + mcpEscapeHtml(t.path) + '</code></div>' +
        '</div>';
    });
    html += '</div>';
  });
  if (!html) html = '<div class="mcp-tools-loading">没有匹配「' + mcpEscapeHtml(q) + '」的工具</div>';
  $('mcpToolGroups').innerHTML = html;
  $('mcpToolCount').textContent = q ? (shown + '/' + tools.length) : String(tools.length);
}

// loadMcpTools 拉取 /api/mcp/tools；失败时降级提示（不阻塞页面其他区块）。
function loadMcpTools() {
  fetch('/api/mcp/tools')
    .then(function (r) { return r.json(); })
    .then(function (resp) {
      if (!resp.success || !Array.isArray(resp.data)) throw new Error('bad response');
      mcpState.tools = resp.data;
      renderMcpTools(resp.data, '');
    })
    .catch(function () {
      $('mcpToolGroups').innerHTML = '<div class="mcp-tools-loading mcp-tools-error">工具清单加载失败（GET /api/mcp/tools 不可达），刷新页面重试</div>';
      $('mcpToolCount').textContent = '!';
    });
}

function switchRespTab(name) {
  state.activeRespTab = name;
  document.querySelectorAll('.resp-tab').forEach(function (t) {
    t.classList.toggle('active', t.getAttribute('data-tab') === name);
  });
  document.querySelectorAll('.tab-pane').forEach(function (p) {
    p.classList.toggle('active', p.id === 'tab-' + name);
  });
}

async function loadNetworks() {
  var sel = $('networkSelect');
  sel.innerHTML = '<option value="">加载中...</option>';
  try {
    var resp = await fetch('/api/network/list');
    var data = await resp.json();
    sel.innerHTML = '';
    var list = [];
    if (Array.isArray(data)) list = data;
    else if (data && Array.isArray(data.networks)) list = data.networks;
    else if (data && Array.isArray(data.data)) list = data.data;
    else if (data && typeof data === 'object') {
      ['networks', 'list', 'items', 'result'].forEach(function (k) {
        if (Array.isArray(data[k])) list = data[k];
      });
    }
    if (!list.length) {
      sel.innerHTML = '<option value="">（无网络）</option>';
      return;
    }
    var names = [];
    list.forEach(function (n) {
      var name = typeof n === 'string' ? n : n.name || n.network || n.id || JSON.stringify(n);
      names.push(name);
      sel.appendChild(el('option', { value: name, text: name }));
    });
    // 本地网络偏好优先：localStorage['milonNetwork'] 有值且在列表中 → 选中它，
    // 后续链上请求经 apiFetch 携带该偏好；否则沿用「服务器默认」回显。
    var pref = localStorage.getItem('milonNetwork');
    if (pref && names.indexOf(pref) !== -1) {
      sel.value = pref;
      return;
    }
    try {
      var cur = await fetch('/api/network/current');
      var cd = await cur.json();
      var cn = '';
      if (typeof cd === 'string') cn = cd;
      else if (cd) {
        ['network', 'name', 'current', 'id'].forEach(function (k) {
          if (!cn && cd[k]) cn = cd[k];
        });
        if (!cn && cd.data) {
          ['network', 'name', 'current', 'id'].forEach(function (k) {
            if (!cn && cd.data[k]) cn = cd.data[k];
          });
        }
      }
      if (cn) sel.value = cn;
    } catch (e) {}
  } catch (err) {
    sel.innerHTML = '<option value="">加载失败</option>';
    showToast('网络列表加载失败', 'error');
  }
}

async function switchNetwork(name) {
  if (!name) return;
  localStorage.setItem('milonNetwork', name);
  showToast('本地网络偏好已设为 ' + name + '（后续请求携带 X-Milon-Network 头）', 'success');
}

async function checkHealth() {
  var dot = $('healthDot');
  var text = $('healthText');
  dot.className = 'health-dot loading';
  text.textContent = '检查中';
  try {
    var resp = await fetch('/api/health');
    if (resp.ok) {
      dot.className = 'health-dot healthy';
      text.textContent = '服务正常';
    } else {
      dot.className = 'health-dot unhealthy';
      text.textContent = '服务异常';
    }
  } catch (err) {
    dot.className = 'health-dot unhealthy';
    text.textContent = '连接失败';
  }
}

function loadHistory() {
  try {
    var stored = localStorage.getItem(HISTORY_STORAGE_KEY);
    if (stored) {
      state.history = JSON.parse(stored) || [];
    }
  } catch (e) {
    state.history = [];
  }
  renderHistory();
}

function saveHistory() {
  try {
    localStorage.setItem(HISTORY_STORAGE_KEY, JSON.stringify(state.history));
  } catch (e) {}
}

// ===== 账户管理 =====
function loadAccounts() {
  try {
    var stored = localStorage.getItem(ACCOUNTS_STORAGE_KEY);
    if (stored) {
      state.accounts = JSON.parse(stored) || [];
    }
  } catch (e) { state.accounts = []; }
}

function saveAccounts() {
  try {
    localStorage.setItem(ACCOUNTS_STORAGE_KEY, JSON.stringify(state.accounts));
  } catch (e) {}
}

function loadCurrentAccount() {
  try {
    state.currentAccountId = localStorage.getItem(CURRENT_ACCOUNT_KEY) || null;
  } catch (e) { state.currentAccountId = null; }
}

function saveCurrentAccount() {
  try {
    if (state.currentAccountId) {
      localStorage.setItem(CURRENT_ACCOUNT_KEY, state.currentAccountId);
    } else {
      localStorage.removeItem(CURRENT_ACCOUNT_KEY);
    }
  } catch (e) {}
}

function getCurrentAccount() {
  if (!state.currentAccountId) return null;
  return state.accounts.find(function (a) { return a.id === state.currentAccountId; }) || null;
}

function genAccountId() {
  return 'acc_' + Date.now().toString(36) + Math.random().toString(36).slice(2, 6);
}

function updateAccountLabel() {
  var node = $('accountLabel');
  if (!node) return;
  var acc = getCurrentAccount();
  node.textContent = acc ? acc.label : '未选择';
}

function openAccountModal() {
  renderAccountModal();
  $('accountModal').classList.add('open');
}

function closeAccountModal() {
  $('accountModal').classList.remove('open');
}

// ============================================================
// 通用对话框（替代原生 prompt/confirm，兼容无原生对话框的自动化环境）
// uiConfirm(message, opts) => Promise<boolean>
// uiPrompt(message, defaultValue, opts) => Promise<string|null>
// uiDialog({pickList}) => Promise<string|null>，点击列表项直接返回对应序号
// ============================================================

var uiDialogState = { resolve: null, needInput: false };

function uiDialog(opts) {
  opts = opts || {};
  return new Promise(function (resolve) {
    uiDialogState.resolve = resolve;
    uiDialogState.needInput = !!opts.input;

    $('uiDialogTitle').textContent = opts.title || '确认';

    var msg = $('uiDialogMsg');
    msg.textContent = opts.message || '';
    msg.style.display = opts.message ? '' : 'none';

    var hint = $('uiDialogHint');
    hint.innerHTML = '';
    hint.style.display = 'none';
    if (opts.pickList && opts.pickList.length) {
      hint.style.display = '';
      opts.pickList.forEach(function (p) {
        var row = el('div', { class: 'ui-dialog-pick-row' },
          el('span', { class: 'ui-dialog-pick-idx', text: p.index }),
          el('span', { class: 'ui-dialog-pick-name', text: p.label })
        );
        row.addEventListener('click', function () {
          finishUiDialog(String(p.index));
        });
        hint.appendChild(row);
      });
    } else if (opts.hintText) {
      hint.style.display = '';
      hint.textContent = opts.hintText;
    }

    var input = $('uiDialogInput');
    if (opts.input) {
      input.style.display = '';
      input.value = opts.input.value || '';
      input.placeholder = opts.input.placeholder || '';
    } else {
      input.style.display = 'none';
    }

    var okBtn = $('uiDialogOkBtn');
    okBtn.textContent = opts.okText || '确定';
    okBtn.className = 'btn ' + (opts.danger ? 'btn-danger' : 'btn-primary');

    $('uiDialog').classList.add('open');
    if (opts.input) {
      setTimeout(function () {
        input.focus();
        input.select();
      }, 60);
    }
  });
}

function finishUiDialog(value) {
  if (!uiDialogState.resolve) return;
  var resolve = uiDialogState.resolve;
  uiDialogState.resolve = null;
  $('uiDialog').classList.remove('open');
  resolve(value);
}

function cancelUiDialog() {
  if (!uiDialogState.resolve) return;
  finishUiDialog(uiDialogState.needInput ? null : false);
}

function submitUiDialog() {
  if (!uiDialogState.resolve) return;
  if (uiDialogState.needInput) finishUiDialog($('uiDialogInput').value);
  else finishUiDialog(true);
}

function uiConfirm(message, opts) {
  opts = opts || {};
  opts.message = message;
  opts.input = null;
  return uiDialog(opts).then(function (v) { return v === true; });
}

function uiPrompt(message, defaultValue, opts) {
  opts = opts || {};
  opts.message = message;
  opts.input = { value: defaultValue || '' };
  return uiDialog(opts);
}

function renderAccountModal() {
  var body = $('accountModalBody');
  if (!body) return;
  body.innerHTML = '';

  // 账户列表
  var listTitle = el('div', { class: 'account-form-title', text: '已保存账户' });
  body.appendChild(listTitle);

  if (state.accounts.length === 0) {
    body.appendChild(el('div', { class: 'account-empty-hint', text: '暂无账户，在下方添加' }));
  } else {
    var list = el('div', { class: 'account-list' });
    state.accounts.forEach(function (acc) {
      var isActive = acc.id === state.currentAccountId;
      var isExpanded = !!state.accountExpanded[acc.id];
      var rowWrap = el('div', { class: 'account-row-wrap' });
      var row = el('div', { class: 'account-row' + (isActive ? ' active' : '') });

      // 展开/折叠切换按钮
      var toggleBtn = el('button', {
        class: 'account-expand-btn' + (isExpanded ? ' open' : ''),
        type: 'button',
        title: isExpanded ? '收起详情' : '展开私钥/公钥',
        text: isExpanded ? '▾' : '▸',
      });
      toggleBtn.addEventListener('click', function () {
        state.accountExpanded[acc.id] = !state.accountExpanded[acc.id];
        renderAccountModal();
      });
      row.appendChild(toggleBtn);

      var info = el('div', { class: 'account-info' },
        el('div', { class: 'account-name', text: acc.label }),
        el('div', { class: 'account-addr', text: acc.address })
      );
      var actions = el('div', { class: 'account-actions' });
      if (isActive) {
        actions.appendChild(el('span', { class: 'account-badge', text: '活跃' }));
      } else {
        var setActiveBtn = el('button', { class: 'btn btn-secondary btn-sm', text: '设为活跃' });
        setActiveBtn.addEventListener('click', function () { setCurrentAccount(acc.id); });
        actions.appendChild(setActiveBtn);
      }
      var delBtn = el('button', { class: 'btn btn-ghost btn-sm', text: '删除' });
      delBtn.addEventListener('click', function () {
        uiConfirm('确认删除账户 "' + acc.label + '"？', { title: '删除账户', okText: '删除', danger: true })
          .then(function (ok) {
            if (ok) removeAccount(acc.id);
          });
      });
      actions.appendChild(delBtn);
      row.appendChild(info);
      row.appendChild(actions);
      rowWrap.appendChild(row);

      // 展开详情面板：私钥（遮蔽+眼睛切换）+ 公钥（明文）
      if (isExpanded) {
        var detail = el('div', { class: 'account-detail' });

        // 私钥行
        var skVisible = !!state.accountKeyVisible[acc.id];
        detail.appendChild(buildAccountKeyRow(
          '私钥',
          acc.privateKey,
          true,
          skVisible,
          function (next) { state.accountKeyVisible[acc.id] = next; }
        ));

        // 公钥行
        detail.appendChild(buildAccountKeyRow('公钥', acc.publicKey || '', false, true, null));

        // 曲线行（fndsa512 = 抗量子）
        detail.appendChild(buildAccountKeyRow('曲线', accountKeyType(acc), false, true, null));

        // 地址行（可复制）
        detail.appendChild(buildAccountKeyRow('地址', acc.address, false, true, null));

        rowWrap.appendChild(detail);
      }

      list.appendChild(rowWrap);
    });
    body.appendChild(list);
  }

  // 批量导入区
  var importSection = el('div', { class: 'account-import-section' });
  importSection.appendChild(el('div', { class: 'account-form-title', text: '批量导入（粘贴 JSON 数组）' }));

  var importHint = el('div', { class: 'account-import-hint', text: '每项格式：{"address":"...","privateKey":"...","publicKey":"..."}，label 自动生成，同地址覆盖旧账户；fndsa512 抗量子私钥必须同时提供 publicKey（897 字节）' });
  importSection.appendChild(importHint);

  var importTa = el('textarea', {
    class: 'body-editor account-import-ta',
    spellcheck: 'false',
    placeholder: '[\n  {"address":"2Gqw...","privateKey":"..."},\n  {"address":"...","privateKey":"...","publicKey":"..."}\n]'
  });
  importSection.appendChild(importTa);

  var importActions = el('div', { class: 'account-import-actions' });
  var importBtn = el('button', { class: 'btn btn-primary btn-sm', text: '导入' });
  importBtn.addEventListener('click', function () {
    var text = importTa.value.trim();
    if (!text) { showToast('请先粘贴 JSON 数组文本', 'warning'); return; }
    var r = importAccounts(text);
    if (!r) return;
    if (r.added === 0 && r.updated === 0 && r.skipped === 0) {
      showToast('导入完成：无可导入的有效账户', 'warning');
      return;
    }
    saveAccounts();
    importTa.value = '';
    var parts = [];
    if (r.added > 0) parts.push('新增 ' + r.added + ' 个');
    if (r.updated > 0) parts.push('覆盖 ' + r.updated + ' 个');
    if (r.skipped > 0) parts.push('跳过 ' + r.skipped + ' 个非法项');
    showToast('导入完成：' + parts.join('，'), 'success');
    renderAccountModal();
  });
  importActions.appendChild(importBtn);
  importSection.appendChild(importActions);
  body.appendChild(importSection);

  // 新增表单
  var form = el('div', { class: 'account-form' });
  form.appendChild(el('div', { class: 'account-form-title', text: '添加账户' }));

  var labelRow = el('div', { class: 'param-row' },
    el('label', { class: 'param-label', text: '标签' })
  );
  var labelInput = el('input', { class: 'param-input', type: 'text', placeholder: '如：测试账户1' });
  labelRow.appendChild(labelInput);
  form.appendChild(labelRow);

  var addrRow = el('div', { class: 'param-row' },
    el('label', { class: 'param-label', text: '地址 (base58)' })
  );
  var addrInput = el('input', { class: 'param-input', type: 'text', placeholder: '2Gqw...' });
  addrRow.appendChild(addrInput);
  form.appendChild(addrRow);

  var skRow = el('div', { class: 'param-row' },
    el('label', { class: 'param-label', text: '私钥 (hex/base58，支持 fndsa512 抗量子)' })
  );
  var skInput = el('input', { class: 'param-input', type: 'password', placeholder: 'hex 或 base58（2562 位 hex = fndsa512）' });
  skRow.appendChild(skInput);
  form.appendChild(skRow);

  var keyTypeHint = el('div', { class: 'account-import-hint', text: '识别曲线：secp256k1（填私钥后自动识别）' });
  form.appendChild(keyTypeHint);
  var generatedKeyType = '';
  skInput.addEventListener('input', function () {
    generatedKeyType = '';
    var kt = guessPrivateKeyType(skInput.value.replace(/\s/g, '')) || 'secp256k1';
    keyTypeHint.textContent = '识别曲线：' + kt + (keyTypeNeedsPublicKey(kt) ? '（抗量子，公钥必填）' : '');
  });

  var pkRow = el('div', { class: 'param-row' },
    el('label', { class: 'param-label', text: '公钥 (fndsa512 必填)' })
  );
  var pkInput = el('input', { class: 'param-input', type: 'text', placeholder: 'hex 或 base58 公钥（fndsa512 为 897 字节 / 1794 位 hex）' });
  pkRow.appendChild(pkInput);
  form.appendChild(pkRow);

  var actions = el('div', { class: 'account-form-actions' });
  var genBtn = el('button', { class: 'btn btn-secondary btn-sm', text: '调用生成接口' });
  genBtn.addEventListener('click', function () {
    genBtn.disabled = true;
    genBtn.textContent = '生成中...';
    apiFetch('/api/accounts/generate', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ keyType: 'fndsa512' })
    }).then(function (r) { return r.json(); }).then(function (resp) {
      genBtn.disabled = false;
      genBtn.textContent = '调用生成接口';
      if (resp && resp.success && resp.data) {
        var d = resp.data;
        if (d.address) addrInput.value = d.address;
        if (d.privateKey) skInput.value = d.privateKey;
        if (d.publicKey) pkInput.value = d.publicKey;
        generatedKeyType = d.keyType || '';
        if (generatedKeyType) {
          keyTypeHint.textContent = '识别曲线：' + generatedKeyType + (keyTypeNeedsPublicKey(generatedKeyType) ? '（抗量子，公钥必填）' : '');
        }
        if (!labelInput.value) labelInput.value = '生成账户 ' + new Date().toLocaleTimeString();
        showToast('账户已生成，确认后请点保存', 'success');
      } else {
        showToast('生成失败：' + (resp && resp.message ? resp.message : '未知错误'), 'error');
      }
    }).catch(function (err) {
      genBtn.disabled = false;
      genBtn.textContent = '调用生成接口';
      showToast('请求失败：' + err.message, 'error');
    });
  });
  actions.appendChild(genBtn);

  var saveBtn = el('button', { class: 'btn btn-primary btn-sm', text: '保存账户' });
  saveBtn.addEventListener('click', function () {
    var label = labelInput.value.trim();
    var address = addrInput.value.trim();
    var privateKey = skInput.value.replace(/\s/g, '');
    var publicKey = pkInput.value.trim();
    if (!label) { showToast('请填写标签', 'warning'); return; }
    if (!address) { showToast('请填写地址', 'warning'); return; }
    if (!privateKey) { showToast('请填写私钥', 'warning'); return; }
    var keyType = guessPrivateKeyType(privateKey) || 'secp256k1';
    if (keyType === 'secp256k1' && generatedKeyType && generatedKeyType !== 'fndsa512') keyType = generatedKeyType;
    if (keyTypeNeedsPublicKey(keyType) && !publicKey) {
      showToast('fndsa512 抗量子私钥必须填写公钥（897 字节，account_generate 返回里有）', 'warning');
      return;
    }
    addAccount({ label: label, address: address, privateKey: privateKey, publicKey: publicKey, keyType: keyType });
  });
  actions.appendChild(saveBtn);
  form.appendChild(actions);

  body.appendChild(form);
}

// 构建账户详情中的一行密钥信息（label + value + 可选眼睛切换 + 复制按钮）
// mask: 是否默认遮蔽；visible: 初始是否明文；onToggle: 眼睛切换回调（可选）
function buildAccountKeyRow(label, value, mask, visible, onToggle) {
  var row = el('div', { class: 'account-key-row' });
  row.appendChild(el('span', { class: 'account-key-label', text: label }));

  var valText = value || '';
  var masked = mask && !visible;
  var displayText = masked ? '••••••••••••••••••••' : valText;

  var valEl = el('span', {
    class: 'account-key-value' + (masked ? ' masked' : ''),
    text: displayText,
    title: masked ? '点击眼睛图标显示明文' : valText,
  });
  row.appendChild(valEl);

  if (mask) {
    var eyeBtn = el('button', {
      class: 'account-eye-btn',
      type: 'button',
      title: masked ? '显示明文' : '隐藏明文',
      text: masked ? '显' : '隐',
    });
    eyeBtn.addEventListener('click', function () {
      var next = !visible;
      if (onToggle) onToggle(next);
      // 局部更新当前行的显示，避免整表重绘
      valEl.textContent = next ? valText : '••••••••••••••••••••';
      valEl.classList.toggle('masked', !next);
      valEl.title = next ? valText : '点击眼睛图标显示明文';
      eyeBtn.textContent = next ? '隐' : '显';
      eyeBtn.title = next ? '隐藏明文' : '显示明文';
      visible = next;
    });
    row.appendChild(eyeBtn);
  }

  var copyBtn = el('button', {
    class: 'account-copy-btn',
    type: 'button',
    title: '复制' + label,
    text: '复制',
  });
  copyBtn.addEventListener('click', function () {
    if (!valText) { showToast(label + '为空', 'warning'); return; }
    copyToClipboard(valText,
      function () { showToast(label + '已复制', 'success'); },
      function () { showToast('复制失败', 'error'); });
  });
  row.appendChild(copyBtn);

  return row;
}

function addAccount(data) {
  var keyType = data.keyType || guessPrivateKeyType(data.privateKey) || '';
  var acc = {
    id: genAccountId(),
    label: data.label,
    address: data.address,
    privateKey: data.privateKey,
    publicKey: data.publicKey || '',
    keyType: keyType,
    createdAt: Date.now()
  };
  state.accounts.push(acc);
  saveAccounts();
  showToast('账户已保存', 'success');
  renderAccountModal();
}

// 计算现有账户中「导入账户N」的最大序号，返回下一个可用序号。
function nextImportLabelSeq() {
  var max = 0;
  state.accounts.forEach(function (a) {
    var m = /^导入账户(\d+)$/.exec(a.label);
    if (m) {
      var n = parseInt(m[1], 10);
      if (n > max) max = n;
    }
  });
  return max + 1;
}

// 粘贴 JSON 文本批量导入账户。
// 每项 {address, privateKey}，可选 publicKey/keyType；fndsa512 抗量子私钥必须带 publicKey。
// label 自动生成；同地址覆盖旧账户。返回 {added, updated, skipped}；解析失败或非数组返回 null。
function importAccounts(jsonText) {
  var arr;
  try {
    arr = JSON.parse(jsonText);
  } catch (e) {
    showToast('导入失败：JSON 解析错误', 'error');
    return null;
  }
  if (!Array.isArray(arr)) {
    showToast('导入失败：请粘贴一个 JSON 数组（如 [{"address":"...","privateKey":"..."}]）', 'error');
    return null;
  }

  var result = { added: 0, updated: 0, skipped: 0 };
  var labelSeq = nextImportLabelSeq();

  arr.forEach(function (item) {
    if (!item || typeof item !== 'object') { result.skipped++; return; }
    var address = String(item.address || '').trim();
    var privateKey = String(item.privateKey || '').replace(/\s/g, '');
    if (!address || !privateKey) { result.skipped++; return; }
    var publicKey = String(item.publicKey || '').trim();
    var keyType = String(item.keyType || '').trim() || guessPrivateKeyType(privateKey) || 'secp256k1';
    if (keyTypeNeedsPublicKey(keyType) && !publicKey) { result.skipped++; return; }

    var label = '导入账户' + labelSeq;
    labelSeq++;

    var existing = null;
    for (var i = 0; i < state.accounts.length; i++) {
      if (state.accounts[i].address === address) { existing = state.accounts[i]; break; }
    }

    if (existing) {
      // 同地址覆盖：保留原 id 与 createdAt，更新 label/address/privateKey/publicKey/keyType
      existing.label = label;
      existing.address = address;
      existing.privateKey = privateKey;
      existing.publicKey = publicKey;
      existing.keyType = keyType;
      result.updated++;
    } else {
      state.accounts.push({
        id: genAccountId(),
        label: label,
        address: address,
        privateKey: privateKey,
        publicKey: publicKey,
        keyType: keyType,
        createdAt: Date.now()
      });
      result.added++;
    }
  });

  return result;
}

function removeAccount(id) {
  state.accounts = state.accounts.filter(function (a) { return a.id !== id; });
  if (state.currentAccountId === id) {
    state.currentAccountId = null;
    saveCurrentAccount();
    updateAccountLabel();
  }
  saveAccounts();
  showToast('账户已删除', 'info');
  renderAccountModal();
}

function setCurrentAccount(id) {
  state.currentAccountId = id;
  saveCurrentAccount();
  updateAccountLabel();
  closeAccountModal();
  showToast('已设为活跃账户', 'success');
  // 若当前在 IDL 视图，重新预填执行配置（signatureMode / payer 地址等带入新账户）
  if (state.view === 'idl' && state.currentIdlMethod) {
    renderIDLPaymentFields();
  }
}

function addToHistory(endpoint, req, statusCode, duration, data) {
  state.history.unshift({
    id: Date.now(),
    endpoint: { id: endpoint.id, method: endpoint.method, path: endpoint.path, summary: endpoint.summary },
    req: req,
    statusCode: statusCode,
    duration: duration,
    time: new Date().toLocaleTimeString('zh-CN', { hour12: false }),
    timestamp: Date.now(),
    respData: data,
    respSize: data ? new Blob([JSON.stringify(data)]).size : 0,
  });
  if (state.history.length > MAX_HISTORY) state.history.length = MAX_HISTORY;
  saveHistory();
  renderHistory();
}

function renderHistory() {
  var panel = $('historyList');
  $('historyCount').textContent = String(state.history.length);
  panel.innerHTML = '';
  if (state.history.length === 0) {
    panel.appendChild(
      el(
        'div',
        { class: 'empty-state small' },
        el('div', { class: 'empty-icon-wrapper small' }, el('span', { class: 'empty-icon', text: '\ud83d\udcdc' })),
        el('h4', { text: '暂无历史' }),
        el('p', { text: '发送请求后，历史记录将保存在这里' })
      )
    );
    return;
  }
  state.history.forEach(function (h) {
    var sc = h.statusCode === 0 ? 'error' : h.statusCode >= 200 && h.statusCode < 300 ? 'success' : 'error';
    var inDiff = state.diffSelection.indexOf(h.id) >= 0;
    panel.appendChild(
      el(
        'div',
        {
          class: 'history-item' + (inDiff ? ' diff-selected' : ''),
          'data-id': h.id,
          onclick: function () {
            reloadHistory(h.id);
          },
        },
        el(
          'div',
          { class: 'history-item-header' },
          el('span', { class: 'h-method ' + h.endpoint.method, text: h.endpoint.method }),
          el('span', { class: 'h-path', text: h.req.url }),
          el('span', { class: 'h-status ' + sc, text: h.statusCode === 0 ? 'ERR' : String(h.statusCode) }),
          el(
            'span',
            { class: 'history-item-actions' },
            el('button', {
              class: 'h-act-btn',
              type: 'button',
              title: '加入请求集合',
              onclick: function (e) {
                e.stopPropagation();
                addHistoryToCollection(h);
              },
            }, svgIcon('bookmark')),
            el('button', {
              class: 'h-act-btn' + (inDiff ? ' active' : ''),
              type: 'button',
              title: '加入响应对比（选 2 条）',
              onclick: function (e) {
                e.stopPropagation();
                toggleDiffSelection(h.id);
              },
            }, svgIcon('compare'))
          )
        ),
        el(
          'div',
          { class: 'history-item-footer' },
          el('span', { text: h.time }),
          el('span', { text: h.duration + 'ms' })
        )
      )
    );
  });
}

function reloadHistory(id) {
  var h = state.history.find(function (x) {
    return x.id === id;
  });
  if (!h) return;
  closeHistoryDrawer();

  // IDL 方法的历史记录单独处理
  if (h.endpoint.id && h.endpoint.id.indexOf('idl:') === 0) {
    reloadIDLHistory(h);
    return;
  }

  selectEndpoint(h.endpoint.id);

  // 恢复路径参数与查询参数
  if (h.req && h.req.url) {
    var urlStr = h.req.url;
    var queryStart = urlStr.indexOf('?');
    var pathPart = queryStart >= 0 ? urlStr.substring(0, queryStart) : urlStr;
    var queryPart = queryStart >= 0 ? urlStr.substring(queryStart + 1) : '';

    // 恢复路径参数
    if (h.endpoint.path) {
      var pathSegs = h.endpoint.path.split('/');
      var urlSegs = pathPart.split('/');
      for (var i = 0; i < pathSegs.length; i++) {
        if (pathSegs[i].charAt(0) === ':') {
          var paramName = pathSegs[i].substring(1);
          var paramVal = urlSegs[i] ? decodeURIComponent(urlSegs[i]) : '';
          var pathInput = document.querySelector('.param-input[data-pkind="path"][data-pname="' + paramName + '"]');
          if (pathInput) pathInput.value = paramVal;
        }
      }
    }

    // 恢复查询参数
    if (queryPart) {
      queryPart.split('&').forEach(function (pair) {
        var eqIdx = pair.indexOf('=');
        var qName = eqIdx >= 0 ? decodeURIComponent(pair.substring(0, eqIdx)) : decodeURIComponent(pair);
        var qVal = eqIdx >= 0 ? decodeURIComponent(pair.substring(eqIdx + 1)) : '';
        var queryInput = document.querySelector('.param-input[data-pkind="query"][data-pname="' + qName + '"]');
        if (queryInput) queryInput.value = qVal;
      });
    }
  }

  // 恢复请求体
  if (h.req && h.req.body) {
    var ta = $('bodyEditor');
    if (ta) ta.value = h.req.body;
  }

  // 恢复响应展示
  if (h.respData !== undefined) {
    var rawText = typeof h.respData === 'string' ? h.respData : JSON.stringify(h.respData, null, 2);
    displayResponse(h.respData, h.statusCode || 0, h.duration || 0, {}, rawText, h.respSize || rawText.length);
  }

  showToast('已恢复历史请求', 'success');
}

function clearHistory() {
  if (!state.history.length) return;
  uiConfirm('确定要清空所有历史记录吗？', { title: '清空历史', okText: '清空', danger: true })
    .then(function (ok) {
      if (!ok) return;
      state.history = [];
      saveHistory();
      renderHistory();
      showToast('历史记录已清空', 'success');
    });
}

function openHistoryDrawer() {
  $('historyDrawer').classList.add('open');
}

function closeHistoryDrawer() {
  $('historyDrawer').classList.remove('open');
}

function toggleHistoryDrawer() {
  $('historyDrawer').classList.toggle('open');
}

// ============================================================
// 请求集合：保存常用测试流程（如 领币 -> mint -> transfer），一键顺序重放
// ============================================================

function loadCollections() {
  try {
    var stored = localStorage.getItem(COLLECTIONS_STORAGE_KEY);
    if (stored) {
      state.collections = JSON.parse(stored) || [];
    }
  } catch (e) {
    state.collections = [];
  }
}

function saveCollections() {
  try {
    localStorage.setItem(COLLECTIONS_STORAGE_KEY, JSON.stringify(state.collections));
  } catch (e) {}
}

function genCollectionId() {
  return 'col_' + Date.now().toString(36) + Math.random().toString(36).slice(2, 6);
}

// addHistoryToCollection 将一条历史记录加入集合（列表点选已有集合，或输入新名称创建）。
function addHistoryToCollection(h) {
  var pickList = state.collections.map(function (c, i) {
    return { index: String(i + 1), label: c.name + '（' + c.items.length + ' 项）' };
  });
  uiDialog({
    title: '加入集合',
    message: pickList.length ? '点击下方集合直接加入，或在输入框输入序号 / 新集合名称：' : '输入新集合名称：',
    pickList: pickList,
    input: {
      value: pickList.length ? '' : '回归流程',
      placeholder: '序号或新集合名称',
    },
    okText: '加入',
  }).then(function (input) {
    if (input === null) return;
    input = input.trim();
    if (!input) return;

    var col = null;
    var idx = parseInt(input, 10);
    if (!isNaN(idx) && idx >= 1 && idx <= state.collections.length) {
      col = state.collections[idx - 1];
    } else {
      col = { id: genCollectionId(), name: input, items: [], createdAt: Date.now() };
      state.collections.push(col);
    }

    col.items.push({
      id: 'ci_' + Date.now().toString(36) + Math.random().toString(36).slice(2, 5),
      endpoint: h.endpoint,
      req: h.req,
      statusCode: h.statusCode,
      time: h.time,
    });
    saveCollections();
    renderCollections();
    showToast('已加入集合「' + col.name + '」（' + col.items.length + ' 项）', 'success');
  });
}

function deleteCollection(id) {
  var col = state.collections.find(function (c) { return c.id === id; });
  if (!col) return;
  uiConfirm('删除集合「' + col.name + '」？该操作不可恢复。', { title: '删除集合', okText: '删除', danger: true })
    .then(function (ok) {
      if (!ok) return;
      state.collections = state.collections.filter(function (c) { return c.id !== id; });
      saveCollections();
      renderCollections();
      showToast('集合已删除', 'success');
    });
}

function renameCollection(id) {
  var col = state.collections.find(function (c) { return c.id === id; });
  if (!col) return;
  uiPrompt('集合名称:', col.name, { title: '重命名集合', okText: '保存' })
    .then(function (name) {
      if (name === null) return;
      name = name.trim();
      if (!name) return;
      col.name = name;
      saveCollections();
      renderCollections();
      showToast('集合已重命名', 'success');
    });
}

function removeCollectionItem(colId, itemId) {
  var col = state.collections.find(function (c) { return c.id === colId; });
  if (!col) return;
  col.items = col.items.filter(function (it) { return it.id !== itemId; });
  saveCollections();
  renderCollections();
}

function moveCollectionItem(colId, itemId, dir) {
  var col = state.collections.find(function (c) { return c.id === colId; });
  if (!col) return;
  var i = col.items.findIndex(function (it) { return it.id === itemId; });
  var j = i + dir;
  if (i < 0 || j < 0 || j >= col.items.length) return;
  var tmp = col.items[i];
  col.items[i] = col.items[j];
  col.items[j] = tmp;
  saveCollections();
  renderCollections();
}

// replayCollection 顺序重放集合中的全部请求：结果逐条写入历史，最后展示汇总。
async function replayCollection(col) {
  if (state.replaying) {
    showToast('已有重放任务进行中', 'error');
    return;
  }
  if (!col.items.length) {
    showToast('集合为空，先在历史记录中点「收藏」添加请求', 'error');
    return;
  }
  state.replaying = true;
  var total = col.items.length;
  var ok = 0;
  var fail = 0;
  var lastShow = null;
  showToast('开始重放「' + col.name + '」共 ' + total + ' 个请求', 'info');

  for (var i = 0; i < total; i++) {
    var item = col.items[i];
    var ep = item.endpoint;
    var req = item.req;
    var opt = { method: req.method, headers: {} };
    if (req.body) {
      opt.headers['Content-Type'] = 'application/json';
      opt.body = req.body;
    }
    var start = performance.now();
    try {
      var resp = await apiFetch(req.url, opt);
      var duration = Math.round(performance.now() - start);
      var text = await resp.text();
      var size = new Blob([text]).size;
      var data;
      try { data = JSON.parse(text); } catch (e) { data = text; }
      if (resp.status >= 200 && resp.status < 300) ok++; else fail++;
      var histEntry = {
        id: Date.now(),
        endpoint: ep,
        req: req,
        statusCode: resp.status,
        duration: duration,
        time: new Date().toLocaleTimeString('zh-CN', { hour12: false }),
        timestamp: Date.now(),
        respData: data,
        respSize: size,
      };
      state.history.unshift(histEntry);
      if (state.history.length > MAX_HISTORY) state.history.length = MAX_HISTORY;
      lastShow = { isIdl: !!(ep.id && ep.id.indexOf('idl:') === 0), data: data, status: resp.status, duration: duration, headers: resp.headers, text: text, size: size };
    } catch (err) {
      fail++;
      var d2 = Math.round(performance.now() - start);
      state.history.unshift({
        id: Date.now(),
        endpoint: ep,
        req: req,
        statusCode: 0,
        duration: d2,
        time: new Date().toLocaleTimeString('zh-CN', { hour12: false }),
        timestamp: Date.now(),
        respData: { error: String(err) },
        respSize: 0,
      });
    }
  }

  saveHistory();
  renderHistory();

  // 展示最后一个成功请求的响应（不强制切换视图，结果已写入历史）
  if (lastShow) {
    if (lastShow.isIdl) {
      displayIDLResponse(lastShow.data, lastShow.status, lastShow.duration, lastShow.headers, lastShow.text, lastShow.size);
    } else {
      displayResponse(lastShow.data, lastShow.status, lastShow.duration, lastShow.headers, lastShow.text, lastShow.size);
    }
  }

  state.replaying = false;
  var t = fail === 0 ? 'success' : 'warning';
  showToast('重放完成: ' + ok + ' 成功 / ' + fail + ' 失败，结果已写入历史', t);
}

// exportCollectionFile 将集合导出为 JSON 文件（供其他环境导入）。
function exportCollectionFile(col) {
  var payload = {
    type: 'milon-api-collection',
    version: 1,
    name: col.name,
    items: col.items,
  };
  var blob = new Blob([JSON.stringify(payload, null, 2)], { type: 'application/json' });
  var url = URL.createObjectURL(blob);
  var a = document.createElement('a');
  a.href = url;
  a.download = 'collection-' + col.name.replace(/[\\/:*?"<>|\s]+/g, '_') + '.json';
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  URL.revokeObjectURL(url);
  showToast('集合已导出', 'success');
}

// importCollectionFile 从 JSON 文件导入集合。
function importCollectionFile(file) {
  var reader = new FileReader();
  reader.onload = function () {
    try {
      var payload = JSON.parse(reader.result);
      if (payload.type !== 'milon-api-collection' || !Array.isArray(payload.items)) {
        showToast('不是有效的集合文件', 'error');
        return;
      }
      var col = {
        id: genCollectionId(),
        name: (payload.name || '导入集合').slice(0, 50),
        items: payload.items.filter(function (it) { return it && it.req && it.req.url; }),
        createdAt: Date.now(),
      };
      if (!col.items.length) {
        showToast('文件中无有效请求', 'error');
        return;
      }
      state.collections.push(col);
      saveCollections();
      renderCollections();
      showToast('已导入集合「' + col.name + '」（' + col.items.length + ' 项）', 'success');
    } catch (e) {
      showToast('解析失败: ' + e.message, 'error');
    }
  };
  reader.readAsText(file);
}

// renderCollections 渲染「请求集合」Tab。
function renderCollections() {
  var panel = $('collectionsList');
  if (!panel) return;
  panel.innerHTML = '';

  // 顶部操作行：导入
  var topBar = el('div', { class: 'collections-topbar' });
  var importBtn = el('button', { class: 'btn btn-secondary btn-sm', type: 'button', text: '导入集合 JSON' });
  var fileInput = el('input', { type: 'file', accept: '.json,application/json', style: 'display:none' });
  fileInput.addEventListener('change', function () {
    if (fileInput.files && fileInput.files[0]) importCollectionFile(fileInput.files[0]);
    fileInput.value = '';
  });
  importBtn.addEventListener('click', function () { fileInput.click(); });
  topBar.appendChild(importBtn);
  topBar.appendChild(fileInput);
  panel.appendChild(topBar);

  if (state.collections.length === 0) {
    panel.appendChild(
      el('div',
        { class: 'empty-state small' },
        el('div', { class: 'empty-icon-wrapper small' }, svgIcon('folder', 16)),
        el('h4', { text: '暂无集合' }),
        el('p', { text: '在历史记录中点「收藏」把常用流程保存为集合，支持一键顺序重放' })
      )
    );
    return;
  }

  state.collections.forEach(function (col) {
    var expanded = !!state.expandedCollections[col.id];
    var card = el('div', { class: 'collection-card' + (expanded ? ' expanded' : '') });

    // 标题行
    var headRow = el('div', { class: 'collection-head' });
    var toggleBtn = el('button', { class: 'account-expand-btn' + (expanded ? ' open' : ''), type: 'button', text: expanded ? '▾' : '▸', title: expanded ? '收起条目' : '展开条目' });
    toggleBtn.addEventListener('click', function () {
      state.expandedCollections[col.id] = !expanded;
      renderCollections();
    });
    var nameBtn = el('button', { class: 'collection-name-btn', type: 'button', title: '重命名' });
    nameBtn.appendChild(el('span', { class: 'collection-name', text: col.name }));
    nameBtn.appendChild(el('span', { class: 'collection-count', text: col.items.length + ' 项' }));
    nameBtn.addEventListener('click', function () { renameCollection(col.id); });
    headRow.appendChild(toggleBtn);
    headRow.appendChild(nameBtn);

    var actions = el('span', { class: 'collection-actions' },
      el('button', { class: 'h-act-btn', type: 'button', title: '一键顺序重放', text: '▶', onclick: function () { replayCollection(col); } }),
      el('button', { class: 'h-act-btn', type: 'button', title: '导出 JSON', onclick: function () { exportCollectionFile(col); } }, svgIcon('download')),
      el('button', { class: 'h-act-btn', type: 'button', title: '删除集合', onclick: function () { deleteCollection(col.id); } }, svgIcon('trash'))
    );
    headRow.appendChild(actions);
    card.appendChild(headRow);

    // 条目列表
    if (expanded) {
      var list = el('div', { class: 'collection-items' });
      if (!col.items.length) {
        list.appendChild(el('div', { class: 'collection-empty-hint', text: '集合为空，从历史记录中收藏添加' }));
      }
      col.items.forEach(function (it, i) {
        list.appendChild(
          el('div', { class: 'collection-item' },
            el('span', { class: 'ci-index', text: String(i + 1) }),
            el('span', { class: 'h-method ' + it.req.method, text: it.req.method }),
            el('span', { class: 'h-path', text: it.req.url }),
            el('span', { class: 'collection-item-actions' },
              el('button', { class: 'h-act-btn', type: 'button', title: '上移', text: '↑', onclick: function () { moveCollectionItem(col.id, it.id, -1); } }),
              el('button', { class: 'h-act-btn', type: 'button', title: '下移', text: '↓', onclick: function () { moveCollectionItem(col.id, it.id, 1); } }),
              el('button', { class: 'h-act-btn', type: 'button', title: '移除', text: '✕', onclick: function () { removeCollectionItem(col.id, it.id); } })
            )
          )
        );
      });
      card.appendChild(list);
    }
    panel.appendChild(card);
  });
}

// switchHistoryTab 切换抽屉内的 历史/集合 Tab。
function switchHistoryTab(tab) {
  state.historyTab = tab;
  document.querySelectorAll('.drawer-tab').forEach(function (t) {
    t.classList.toggle('active', t.getAttribute('data-htab') === tab);
  });
  $('historyList').style.display = tab === 'history' ? '' : 'none';
  $('collectionsList').style.display = tab === 'collections' ? '' : 'none';
  $('clearHistoryBtn').style.display = tab === 'history' ? '' : 'none';
  $('exportPytestBtn').style.display = tab === 'history' ? '' : 'none';
  if (tab === 'collections') renderCollections();
}

// ============================================================
// 响应对比：选 2 条历史记录，对比响应 JSON 差异（自动忽略动态字段）
// ============================================================

// diff 忽略的动态字段（key 归一化：小写去下划线/连字符后匹配）
var DIFF_IGNORE_KEYS = [
  'timestamp', 'time', 'requestid', 'txhash', 'hash', 'blockhash',
  'blockheight', 'height', 'latency', 'duration', 'gascharged',
  'startedat', 'finishedat', 'date',
];

function isDiffIgnoredKey(key) {
  var norm = String(key).toLowerCase().replace(/[_-]/g, '');
  return DIFF_IGNORE_KEYS.indexOf(norm) >= 0;
}

// normalizeForDiff 递归剔除被忽略的动态字段。
function normalizeForDiff(value) {
  if (Array.isArray(value)) {
    return value.map(normalizeForDiff);
  }
  if (value && typeof value === 'object') {
    var out = {};
    Object.keys(value).forEach(function (k) {
      if (isDiffIgnoredKey(k)) return;
      out[k] = normalizeForDiff(value[k]);
    });
    return out;
  }
  return value;
}

// collectDiff 递归收集差异：[{path, left, right, kind: changed|left-only|right-only|type}]
function collectDiff(a, b, path, out) {
  var aIsObj = a && typeof a === 'object' && !Array.isArray(a);
  var bIsObj = b && typeof b === 'object' && !Array.isArray(b);
  if (aIsObj && bIsObj) {
    var keys = {};
    Object.keys(a).forEach(function (k) { keys[k] = true; });
    Object.keys(b).forEach(function (k) { keys[k] = true; });
    Object.keys(keys).sort().forEach(function (k) {
      var p = path ? path + '.' + k : k;
      if (!(k in a)) out.push({ path: p, left: undefined, right: b[k], kind: 'right-only' });
      else if (!(k in b)) out.push({ path: p, left: a[k], right: undefined, kind: 'left-only' });
      else collectDiff(a[k], b[k], p, out);
    });
    return;
  }
  if (Array.isArray(a) && Array.isArray(b)) {
    var n = Math.max(a.length, b.length);
    for (var i = 0; i < n; i++) {
      var p = path + '[' + i + ']';
      if (i >= a.length) out.push({ path: p, left: undefined, right: b[i], kind: 'right-only' });
      else if (i >= b.length) out.push({ path: p, left: a[i], right: undefined, kind: 'left-only' });
      else collectDiff(a[i], b[i], p, out);
    }
    return;
  }
  var sa = JSON.stringify(a);
  var sb = JSON.stringify(b);
  if (sa !== sb) {
    out.push({ path: path || '(root)', left: a, right: b, kind: 'changed' });
  }
}

function fmtDiffValue(v) {
  if (v === undefined) return '(不存在)';
  var s = typeof v === 'object' ? JSON.stringify(v) : String(v);
  return s.length > 120 ? s.slice(0, 117) + '...' : s;
}

function toggleDiffSelection(id) {
  var i = state.diffSelection.indexOf(id);
  if (i >= 0) {
    state.diffSelection.splice(i, 1);
  } else {
    if (state.diffSelection.length >= 2) {
      state.diffSelection.shift();
      showToast('已替换最早选中的一条', 'info');
    }
    state.diffSelection.push(id);
  }
  renderHistory();
  updateDiffBar();
}

function updateDiffBar() {
  var bar = $('diffBar');
  if (!bar) return;
  if (state.diffSelection.length === 0) {
    bar.style.display = 'none';
    return;
  }
  bar.style.display = '';
  var n = state.diffSelection.length;
  $('diffBarText').textContent = '已选 ' + n + '/2 条响应，选满 2 条即可对比';
  $('diffCompareBtn').disabled = n < 2;
}

function openDiffModal() {
  if (state.diffSelection.length < 2) {
    showToast('请在历史记录中点「对比」选择 2 条记录', 'error');
    return;
  }
  var h1 = state.history.find(function (x) { return x.id === state.diffSelection[0]; });
  var h2 = state.history.find(function (x) { return x.id === state.diffSelection[1]; });
  if (!h1 || !h2) {
    showToast('选中的记录已被清理', 'error');
    state.diffSelection = [];
    updateDiffBar();
    renderHistory();
    return;
  }

  var body = $('diffModalBody');
  body.innerHTML = '';

  // 左右两侧元信息
  var metaRow = el('div', { class: 'diff-meta-row' },
    el('div', { class: 'diff-meta-col' },
      el('div', { class: 'diff-meta-tag', text: '左侧 (基准)' }),
      el('div', { class: 'diff-meta-detail' },
        el('span', { class: 'h-method ' + h1.endpoint.method, text: h1.endpoint.method }),
        el('span', { class: 'diff-meta-url', text: h1.req.url }),
        el('span', { class: 'diff-meta-sub', text: h1.time + ' · ' + h1.statusCode + ' · ' + h1.duration + 'ms' })
      )
    ),
    el('div', { class: 'diff-meta-col' },
      el('div', { class: 'diff-meta-tag right', text: '右侧 (对比)' }),
      el('div', { class: 'diff-meta-detail' },
        el('span', { class: 'h-method ' + h2.endpoint.method, text: h2.endpoint.method }),
        el('span', { class: 'diff-meta-url', text: h2.req.url }),
        el('span', { class: 'diff-meta-sub', text: h2.time + ' · ' + h2.statusCode + ' · ' + h2.duration + 'ms' })
      )
    )
  );
  body.appendChild(metaRow);

  var a = normalizeForDiff(h1.respData);
  var b = normalizeForDiff(h2.respData);
  var diffs = [];
  collectDiff(a, b, '', diffs);

  if (!diffs.length) {
    body.appendChild(el('div', { class: 'diff-identical' },
      '✓ 响应一致（已自动忽略动态字段: ' + DIFF_IGNORE_KEYS.slice(0, 8).join(', ') + ' 等）'
    ));
  } else {
    body.appendChild(el('div', { class: 'diff-summary', text: '共发现 ' + diffs.length + ' 处差异：' }));
    var tbl = el('table', { class: 'diff-table' },
      el('thead', {}, el('tr', {},
        el('th', { text: '字段路径' }),
        el('th', { text: '左侧值' }),
        el('th', { text: '右侧值' }),
        el('th', { text: '差异类型' })
      ))
    );
    var tb = el('tbody', {});
    diffs.forEach(function (d) {
      var kindMap = { changed: ['值变化', 'changed'], 'left-only': ['左侧独有', 'left-only'], 'right-only': ['右侧独有', 'right-only'] };
      var k = kindMap[d.kind] || d.kind;
      tb.appendChild(el('tr', { class: 'diff-row ' + d.kind },
        el('td', { class: 'diff-path', text: d.path }),
        el('td', { class: 'diff-val left', text: fmtDiffValue(d.left) }),
        el('td', { class: 'diff-val right', text: fmtDiffValue(d.right) }),
        el('td', { text: k[0] })
      ));
    });
    tbl.appendChild(tb);
    var wrap = el('div', { class: 'diff-table-wrap' });
    wrap.appendChild(tbl);
    body.appendChild(wrap);
  }

  body.appendChild(el('div', { class: 'diff-ignore-hint', text: '提示: 忽略的动态字段列表可在 app.js 的 DIFF_IGNORE_KEYS 中调整' }));
  $('diffModal').classList.add('open');
}

function closeDiffModal() {
  $('diffModal').classList.remove('open');
}

function clearDiffSelection() {
  state.diffSelection = [];
  updateDiffBar();
  renderHistory();
}

// ============================================================
// 导出 pytest 用例骨架：将历史记录转为可执行的 pytest + allure 用例文件
// ============================================================

function pytestFuncName(h, i) {
  var base = (h.endpoint.id || h.endpoint.path || 'api').replace(/[^a-zA-Z0-9]+/g, '_').replace(/^_+|_+$/g, '').toLowerCase();
  if (!base) base = 'api';
  return 'test_' + String(i + 1).padStart(2, '0') + '_' + base;
}

function pyRepr(v) {
  if (v === undefined || v === null) return 'None';
  return JSON.stringify(v);
}

// exportPytest 生成 pytest 文件并触发下载。
function exportPytest() {
  if (!state.history.length) {
    showToast('暂无历史记录可导出', 'error');
    return;
  }
  // 倒序恢复为时间正序（history 是新的在前）
  var items = state.history.slice().reverse();

  var lines = [];
  lines.push('# -*- coding: utf-8 -*-');
  lines.push('"""');
  lines.push('Milon API 自动化用例（由控制台历史记录导出）');
  lines.push('导出时间: ' + new Date().toLocaleString('zh-CN', { hour12: false }));
  lines.push('共 ' + items.length + ' 条请求。请按业务流程补充断言后执行。');
  lines.push('"""');
  lines.push('import json');
  lines.push('');
  lines.push('import allure');
  lines.push('import pytest');
  lines.push('import requests');
  lines.push('');
  lines.push('BASE_URL = "' + window.location.origin + '"');
  lines.push('TIMEOUT = 30');
  lines.push('');
  lines.push('');
  items.forEach(function (h, i) {
    var fn = pytestFuncName(h, i);
    var url = h.req.url;
    var method = h.req.method.toUpperCase();
    lines.push('@allure.feature("milon-api")');
    lines.push('@allure.story(' + pyRepr(h.endpoint.summary || h.endpoint.path) + ')');
    lines.push('def ' + fn + '():');
    lines.push('    """' + method + ' ' + url + '（原状态码: ' + (h.statusCode === 0 ? 'ERR' : h.statusCode) + '）"""');

    // 请求
    var urlExpr = 'BASE_URL + ' + pyRepr(url);
    if (method === 'GET') {
      lines.push('    with allure.step("GET ' + url + '"):');
      lines.push('        resp = requests.get(' + urlExpr + ', timeout=TIMEOUT)');
    } else {
      lines.push('    with allure.step("' + method + ' ' + url + '"):');
      lines.push('        payload = ' + (h.req.body ? '(' + h.req.body.replace(/\n\s*/g, ' ') + ')' : '{}'));
      lines.push('        allure.attach(json.dumps(payload, ensure_ascii=False), "请求参数", allure.attachment_type.JSON)');
      lines.push('        resp = requests.' + method.toLowerCase() + '(' + urlExpr + ', json=payload, timeout=TIMEOUT)');
    }
    lines.push('');
    lines.push('    with allure.step("记录响应"):');
    lines.push('        allure.attach(resp.text, "响应数据", allure.attachment_type.JSON)');
    lines.push('');
    lines.push('    # TODO: 按业务预期补充断言（原响应: ' + fmtDiffValue(typeof h.respData === 'object' ? h.respData : { value: h.respData }).replace(/"/g, '\\"').slice(0, 100) + '）');
    lines.push('    assert resp.status_code == ' + (h.statusCode >= 200 && h.statusCode < 300 ? h.statusCode : '200') + ', resp.text');
    lines.push("    body = resp.json()");
    if (h.statusCode >= 200 && h.statusCode < 300) {
      lines.push('    assert body.get("success") is True, body');
    }
    lines.push('');
    lines.push('');
  });

  var content = lines.join('\n');
  var blob = new Blob([content], { type: 'text/x-python' });
  var url2 = URL.createObjectURL(blob);
  var a = document.createElement('a');
  a.href = url2;
  a.download = 'test_milon_api_console.py';
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  URL.revokeObjectURL(url2);
  showToast('已导出 ' + items.length + ' 条用例到 test_milon_api_console.py', 'success');
}

function renderSdkList(filter) {
  var list = $('sdkList');
  list.innerHTML = '';
  var keyword = (filter || '').trim().toLowerCase();
  SDK_EXAMPLES.forEach(function (ex) {
    if (keyword) {
      var hay = (ex.title + ' ' + ex.desc).toLowerCase();
      if (hay.indexOf(keyword) < 0) return;
    }
    list.appendChild(
      el(
        'div',
        {
          class: 'sdk-item' + (state.currentSdkExample && state.currentSdkExample.id === ex.id ? ' active' : ''),
          onclick: function () {
            selectSdkExample(ex.id);
          },
        },
        el('div', { class: 'sdk-item-title', text: ex.title }),
        el('div', { class: 'sdk-item-desc', text: ex.desc })
      )
    );
  });
}

function selectSdkExample(id) {
  var ex = SDK_EXAMPLES.find(function (e) {
    return e.id === id;
  });
  if (!ex) return;
  state.currentSdkExample = ex;
  renderSdkList($('sdkSearch').value);
  $('sdkTitle').textContent = ex.title;
  $('sdkSummary').textContent = ex.desc;
  renderSdkCode();
}

function renderSdkCode() {
  var ex = state.currentSdkExample;
  var code = $('sdkCode');
  if (!ex) {
    code.textContent = '// 选择左侧示例查看代码';
    return;
  }
  var lang = state.activeLang;
  code.textContent = ex[lang] || '// 暂无该语言的示例';
}

function switchLang(lang) {
  state.activeLang = lang;
  document.querySelectorAll('.lang-tab').forEach(function (t) {
    t.classList.toggle('active', t.getAttribute('data-lang') === lang);
  });
  renderSdkCode();
}

function renderErrorCodes(filter) {
  var grid = $('errorsGrid');
  grid.innerHTML = '';
  var keyword = (filter || '').trim().toLowerCase();
  var filtered = ERROR_CODES.filter(function (ec) {
    if (!keyword) return true;
    var hay = (ec.code + ' ' + ec.name + ' ' + ec.desc + ' ' + ec.solution).toLowerCase();
    return hay.indexOf(keyword) >= 0;
  });
  if (!filtered.length) {
    grid.appendChild(el('div', { class: 'empty-state small', style: 'grid-column: 1/-1;', text: '无匹配的错误码' }));
    return;
  }
  filtered.forEach(function (ec) {
    grid.appendChild(
      el(
        'div',
        { class: 'error-card' },
        el(
          'div',
          { class: 'error-card-header' },
          el('span', { class: 'error-code', text: String(ec.code) }),
          el('span', { class: 'error-name', text: ec.name })
        ),
        el('p', { class: 'error-desc', text: ec.desc }),
        el(
          'div',
          { class: 'error-solution', html: '<strong>解决方法:</strong> ' + escapeHTML(ec.solution) }
        )
      )
    );
  });
}

// ===== 接口文档数据（按端点 id 索引的详细说明）=====
var API_DOCS = {
  'net-list': {
    desc: '获取所有可用网络列表，返回每个网络的名称、链 ID、RPC 地址及是否为当前网络。',
    params: [],
    response: { success: true, code: 0, message: 'ok', data: [{ name: 'devNet', chainId: 10010, rpcUrl: 'http://...', current: true }] },
  },
  'net-current': {
    desc: '获取当前正在使用的网络配置。',
    params: [],
    response: { success: true, code: 0, message: 'ok', data: { name: 'devNet', chainId: 10010, rpcUrl: 'http://...', current: true } },
  },
  'net-switch': {
    desc: '切换当前网络。支持 devNet（走代理）与 dev-node1..dev-node4（直连节点，同一开发集群）。',
    params: [{ name: 'network', type: 'string', required: true, desc: '目标网络名称（devNet / dev-node1..dev-node4）' }],
    response: { success: true, code: 0, message: 'ok', data: { name: 'devNet', chainId: 10010, current: true } },
  },
  'health': {
    desc: '健康检查，返回当前链的最新区块高度与链 ID，可用于探活。',
    params: [],
    response: { success: true, code: 0, message: 'ok', data: { chainId: 10010, blockHeight: 655 } },
  },
  'chain-head': {
    desc: '获取当前链头信息（最新区块高度等）。',
    params: [],
    response: { success: true, code: 0, message: 'ok', data: { chainId: 10010, blockHeight: 655 } },
  },
  'acc-info': {
    desc: '按地址查询账户信息，包括资源、余额等链上状态。',
    params: [{ name: 'address', type: 'string', required: true, desc: 'Base58 编码的账户地址', in: 'path' }],
    response: { success: true, code: 0, message: 'ok', data: { address: '2L26F...', resources: [] } },
  },
  'acc-resources': {
    desc: '查询指定账户的资源列表（按地址过滤，非全局列表）。',
    params: [{ name: 'address', type: 'string', required: true, desc: 'Base58 编码的账户地址', in: 'path' }],
    response: { success: true, code: 0, message: 'ok', data: [{ resourceId: '...', typeTag: 1 }] },
  },
  'acc-generate': {
    desc: '生成新的账户密钥对与地址。支持 4 种密钥类型：secp256k1、ed25519、bls12381、fndsa512。',
    params: [{ name: 'keyType', type: 'string', required: false, desc: '密钥类型，默认 secp256k1。可选：secp256k1 / ed25519 / bls12381 / fndsa512' }],
    response: { success: true, code: 0, message: 'ok', data: { privateKey: '0x...', publicKey: '0x...', address: '2L26F...', keyType: 'secp256k1' } },
  },
  'tx-hash': {
    desc: '按交易哈希查询交易详情。回执中包含 gasCharged 字段（实际上链 gas 费用）。',
    params: [{ name: 'hash', type: 'string', required: true, desc: '交易哈希（hex 或 base58）', in: 'path' }],
    response: { success: true, code: 0, message: 'ok', data: { stamp: 123, payer: 0, receipt: { txHash: '...', state: 1, gasCharged: 0 } } },
  },
  'tx-events': {
    desc: '查询指定交易产生的所有事件，可按 typeTag 过滤。',
    params: [
      { name: 'hash', type: 'string', required: true, desc: '交易哈希', in: 'path' },
      { name: 'typeTag', type: 'uint64', required: false, desc: '事件类型标签过滤', in: 'query' },
    ],
    response: { success: true, code: 0, message: 'ok', data: { events: [{ blockHeight: 655, txHash: '...', eventIndex: 0, data: { typeTag: 1, value: '0x...' } }] } },
  },
  'tx-wait': {
    desc: '等待指定交易被确认。回执中包含 gasCharged 字段。',
    params: [
      { name: 'hash', type: 'string', required: true, desc: '交易哈希', in: 'path' },
      { name: 'timeoutSecs', type: 'uint64', required: false, desc: '超时时间（秒），默认 60', in: 'query' },
    ],
    response: { success: true, code: 0, message: 'ok', data: { stamp: 123, receipt: { state: 1, gasCharged: 0 } } },
  },
  'tx-simulate': {
    desc: '底层模拟接口，直接提交 base64 编码的 postcard 交易进行模拟。返回模拟回执，包含 gasCharged。',
    params: [{ name: 'transactionPostcard', type: 'string', required: true, desc: 'Base64 编码的 postcard 序列化交易' }],
    response: { success: true, code: 0, message: 'ok', data: { gasCharged: 0, state: 1 } },
  },
  'tx-submit': {
    desc: '底层提交接口，直接提交 base64 编码的 postcard 交易到链上。',
    params: [{ name: 'transactionPostcard', type: 'string', required: true, desc: 'Base64 编码的 postcard 序列化交易' }],
    response: { success: true, code: 0, message: 'ok', data: { txHash: 'abcdef...' } },
  },
  'tx-inspect': {
    desc: '检测原始交易（不提交），解析 base64 编码的 postcard 交易，返回交易哈希、指令哈希、付款人地址与校验结果。用于调试。',
    params: [{ name: 'transactionPostcard', type: 'string', required: true, desc: 'Base64 编码的 postcard 序列化交易' }],
    response: { success: true, code: 0, message: 'ok', data: { txHash: '...', ixHashes: ['...'], payer: '2L26F...', valid: true } },
  },
  'read': {
    desc: '读取合约视图函数（单返回值）。通过 appName + methodName 定位 IDL 方法，args 为参数键值对。',
    params: [
      { name: 'appName', type: 'string', required: true, desc: '应用名称（如 token）' },
      { name: 'methodName', type: 'string', required: true, desc: '方法名（如 balance_of）' },
      { name: 'args', type: 'object', required: false, desc: '方法参数键值对' },
      { name: 'payerAddress', type: 'string', required: false, desc: '付款人地址（视图查询可省略）' },
    ],
    response: { success: true, code: 0, message: 'ok', data: ['0x...'] },
  },
  'read-multi': {
    desc: '多指令视图查询，封装 SDK 的 BuildAndViewMultiIx，一次查询返回多个值。缺省逐条按 IDL 解码；需要原始字节时在路径后加 ?view=raw。',
    params: [
      { name: 'instructions', type: 'array', required: true, desc: '指令数组，每项含 appName/methodName/args' },
      { name: 'view', type: 'string', required: false, desc: 'query 参数：decoded（缺省，逐条解码）/ raw（裸 postcard hex）' },
    ],
    response: { success: true, code: 0, message: 'ok', data: { view: 'decoded', items: [{ value: 1000000 }], raw: '0x...' } },
  },
  'simulate': {
    desc: '模拟合约调用，支持 4 种支付模式。返回模拟回执，包含 gasCharged 字段。不实际修改链上状态。',
    params: [
      { name: 'appName', type: 'string', required: true, desc: '应用名称' },
      { name: 'methodName', type: 'string', required: true, desc: '方法名' },
      { name: 'args', type: 'object', required: false, desc: '方法参数' },
      { name: 'paymentMode', type: 'string', required: true, desc: '支付模式：unified_payer_all / unified_dual_sign / unified_payer_only_gas / split' },
      { name: 'payerAddress', type: 'string', required: true, desc: '付款人地址' },
      { name: 'signatureMode', type: 'object', required: true, desc: '签名模式：{"type":"pubkey","publicKey":"<base58>"}' },
    ],
    response: { success: true, code: 0, message: 'ok', data: { gasCharged: 0, state: 1 } },
  },
  'write': {
    desc: '写入交易（实际上链），支持 4 种支付模式。需要付款人私钥签名。',
    params: [
      { name: 'appName', type: 'string', required: true, desc: '应用名称' },
      { name: 'methodName', type: 'string', required: true, desc: '方法名' },
      { name: 'args', type: 'object', required: false, desc: '方法参数' },
      { name: 'paymentMode', type: 'string', required: true, desc: '支付模式' },
      { name: 'payerPrivateKey', type: 'string', required: true, desc: '付款人私钥（hex 或 base58）' },
      { name: 'payerAddress', type: 'string', required: true, desc: '付款人地址' },
      { name: 'signatureMode', type: 'object', required: true, desc: '签名模式' },
    ],
    response: { success: true, code: 0, message: 'ok', data: { txHash: 'abcdef...' } },
  },
  'write-multi': {
    desc: '多方签名写入，专用于 unified_dual_sign 模式。付款人付 gas，ix 签名者签名指令。',
    params: [
      { name: 'paymentMode', type: 'string', required: true, desc: '必须为 unified_dual_sign' },
      { name: 'payerPrivateKey', type: 'string', required: true, desc: '付款人私钥' },
      { name: 'payerAddress', type: 'string', required: true, desc: '付款人地址' },
      { name: 'ixPrivateKey', type: 'string', required: true, desc: '指令签名者私钥' },
      { name: 'ixAddress', type: 'string', required: true, desc: '指令签名者地址' },
      { name: 'signatureMode', type: 'object', required: true, desc: '付款人签名模式' },
      { name: 'ixSignatureMode', type: 'object', required: true, desc: '指令签名者签名模式' },
    ],
    response: { success: true, code: 0, message: 'ok', data: { txHash: 'abcdef...' } },
  },
  'write-multisig': {
    desc: '多签写入，专用于 split 模式。owner 自付 gas 并签名指令。',
    params: [
      { name: 'paymentMode', type: 'string', required: true, desc: '必须为 split' },
      { name: 'ownerPrivateKey', type: 'string', required: true, desc: 'owner 私钥' },
      { name: 'ownerAddress', type: 'string', required: true, desc: 'owner 地址' },
      { name: 'signatureMode', type: 'object', required: true, desc: '签名模式' },
    ],
    response: { success: true, code: 0, message: 'ok', data: { txHash: 'abcdef...' } },
  },
  'block': {
    desc: '按区块高度获取区块信息。',
    params: [{ name: 'height', type: 'uint64', required: true, desc: '区块高度', in: 'path' }],
    response: { success: true, code: 0, message: 'ok', data: { height: 1, hash: '...' } },
  },
  'resource': {
    desc: '按资源哈希获取资源内容。',
    params: [{ name: 'hash', type: 'string', required: true, desc: '资源哈希（hex 编码，18 字节）', in: 'path' }],
    response: { success: true, code: 0, message: 'ok', data: { hash: '...', data: '0x...' } },
  },
  'access-value': {
    desc: '批量获取访问值（按 blob 哈希数组查询）。',
    params: [{ name: 'blobHashes', type: 'array', required: true, desc: 'blob 哈希数组（hex 编码，每项 32 字节）' }],
    response: { success: true, code: 0, message: 'ok', data: [{ hash: '...', value: '0x...' }] },
  },
  'resource-path': {
    desc: '按哈希查询资源路径。',
    params: [{ name: 'hash', type: 'string', required: true, desc: '资源路径哈希（hex 编码，18 字节）', in: 'path' }],
    response: { success: true, code: 0, message: 'ok', data: { hash: '...', path: '...' } },
  },
  'faucet-claim': {
    desc: '从水龙头领取代币。领水交易本身消耗 gas（sponsored 交易，gasCharged=0）。成功后返回 txHash 可用于追踪交易状态。每个地址有 24 小时冷却期。',
    params: [
      { name: 'privateKey', type: 'string', required: true, desc: '领取者私钥（hex 或 base58）' },
      { name: 'address', type: 'string', required: true, desc: '领取者地址（base58）' },
      { name: 'signatureMode', type: 'object', required: true, desc: '签名模式：{"type":"pubkey","publicKey":"<base58>"}' },
    ],
    response: { success: true, code: 0, message: 'ok', data: { address: '2L26F...', claimed: true, txHash: 'abcdef...' } },
  },
  'faucet-balance': {
    desc: '查询指定地址的 MIL 代币余额。',
    params: [{ name: 'address', type: 'string', required: true, desc: 'Base58 编码的账户地址', in: 'path' }],
    response: { success: true, code: 0, message: 'ok', data: { address: '2L26F...', balance: 9989324 } },
  },
  'bulk-transfer': {
    desc: '批量生成账户、逐个领水，并把每个账户余额的指定百分比归集到指定地址（默认 98%，预留 2% 作 gas；2026-11-25 水龙头降为单次 1 MIL 后改为按实际余额百分比归集）。该接口为长任务，生成 count 个账户后并发处理（领水 → 转账），建议通过较小 count 先行验证。',
    params: [
      { name: 'count', type: 'int', required: true, desc: '要生成的账户数量（1-5000）' },
      { name: 'toAddress', type: 'string', required: true, desc: '归集目标地址（base58）' },
      { name: 'concurrency', type: 'int', required: false, desc: '并发数（默认 16，最大 128）' },
      { name: 'percent', type: 'int', required: false, desc: '归集百分比（缺省 98，可 1-100；100=全转不留 gas）' },
    ],
    response: { success: true, code: 0, message: 'ok', data: { count: 2, toAddress: 'RqcF...', percent: 98, successCount: 2, failedCount: 0, totalTransferred: 1960000, elapsedMs: 12345, results: [{ index: 0, address: '2xkQ...', balance: 1000000, transferTxHash: '0x...', transferred: 980000, reserved: 20000, success: true }] } },
  },
  'vc-flow': {
    desc: 'VC 签发披露全流程（同步，约 30s~2min）：双方领水（余额充足自动跳过）→ issuer 创建 Organization 型 DID → 注册 VcIssuer 组织角色并声明凭证 schema → user 创建 Personal 型 DID → issuer 链下签发 N 张键值对凭证（schema 名 prefix+序号，缺省 Test1~Test5）→ user 逐张披露上链（DiscloseVcAttestation）→ view 回读验证。全步骤幂等，已完成的步骤自动跳过，可重复调用。颁发者私钥仅支持 Ed25519（32字节）/ FN-DSA-512（1281字节，须同时传 issuerPublicKey）；userAddress 必填——同一 32 字节私钥按 ed25519/secp256k1/bls12381 解释会派生不同地址，必须显式传账户生成时返回的地址，服务端按其自动匹配曲线。',
    params: [
      { name: 'issuerPrivateKey', type: 'string', required: true, desc: '颁发者私钥（hex/base58），仅 Ed25519 / FN-DSA-512' },
      { name: 'issuerPublicKey', type: 'string', required: false, desc: '颁发者公钥，FN-DSA-512 私钥时必填' },
      { name: 'issuerAddress', type: 'string', required: false, desc: '颁发者地址，显式传入时须与私钥派生地址一致（自动尝试 ed25519/secp256k1/bls12381 曲线）' },
      { name: 'userPrivateKey', type: 'string', required: true, desc: '个人用户私钥（hex/base58）' },
      { name: 'userPublicKey', type: 'string', required: false, desc: '用户公钥，FN-DSA-512 私钥时必填' },
      { name: 'userAddress', type: 'string', required: true, desc: '用户地址（必填），取 /api/accounts/generate 返回的 address；服务端按其自动匹配曲线，防止私钥曲线歧义派生错地址' },
      { name: 'credentialPrefix', type: 'string', required: false, desc: '凭证 schema 前缀（缺省 Test）' },
      { name: 'credentialCount', type: 'int', required: false, desc: '凭证张数（缺省 5，上限 20）' },
      { name: 'validUntilMs', type: 'int', required: false, desc: '凭证有效期毫秒时间戳（13 位），必须为未来时间；10 位秒级时间戳会被 400 拦截（链端按毫秒解释恒为 1970 年→披露 1067→用户侧 Invalid disclosed VC data）；null/0=永久有效' },
      { name: 'issuerDid', type: 'object', required: false, desc: 'issuer DID 选项：{alias, autoAlias, suffix, services, avatarUri}。缺省走完整创建——自动生成全局唯一别名（org+地址前8位+随机数字后缀，撞名自动换号重试）+ 占位头像' },
      { name: 'userDid', type: 'object', required: false, desc: 'user DID 选项，同 issuerDid（自动别名前缀为 user）；autoAlias:false 且未给 alias 时该方不绑别名' },
    ],
    response: { success: true, code: 0, message: 'ok', data: {
      issuer: { address: '2pwKY...', faucet: { skipped: true, claimed: false, balanceBefore: '9980000000', balanceAfter: '9980000000', detail: 'balance is sufficient, skip faucet' }, did: { skipped: false, txHash: '0x3b3b...' }, organization: { skipped: false, txHash: '0xb7e8...' } },
      user: { address: '2MLJX...', faucet: { skipped: false, claimed: true, txHash: '0x...', balanceBefore: '0', balanceAfter: '10000000000' }, did: { skipped: false, txHash: '0x1758...' } },
      credentials: [
        { index: 1, schema: 'Test1', credentialJson: '{"credentialSubject":{"id":"did:milon:2MLJX...","name":"Test1","level":1},...}', credentialHash: '0x5fcf...', validUntilMs: null, issuerSignature: 'a1b2...', disclosed: true, alreadyDisclosed: false, discloseTxHash: '0x7a0d...' },
      ],
      verification: [
        { schema: 'Test1', onChain: true, valid: true },
      ],
    } },
  },
  'sft-flow': {
    desc: 'SFT 全流程（同步，每步一笔链上交易）：owner 领水（余额 ≥ 100 MIL 跳过）→ 创建 SFT（缺省服务端生成 FN-DSA-512 抗量子资源账户并在响应返回私钥+公钥；传 sft.address 且链上已存在则跳过）→ 创建 slot（slot_id 链上递增分配，从 SlotCreatedEvent 提取；传 slot.slotId 复用）→ 分发（对 distributions 逐笔 Mint 直发，每笔独立 token_id）→ 合并（fromTokenId → toTokenId，仅合并 owner 自己持有的份额）→ 转移（tokenId → to，amount 缺省全额）→ 回读验证。步骤开关 = 参数存在性：不传某步参数即跳过该步。注意：分发/合并/转移为链上状态变更操作，重复调用会重复生效；创建 SFT 与 slot 复用支持幂等重跑。',
    params: [
      { name: 'ownerPrivateKey', type: 'string', required: true, desc: 'owner 私钥（hex/base58）；slot/mint/merge/transfer 均由 owner 签名并支付 gas' },
      { name: 'ownerPublicKey', type: 'string', required: false, desc: 'owner 公钥，FN-DSA-512 私钥时必填' },
      { name: 'ownerAddress', type: 'string', required: true, desc: 'owner 地址（base58），曲线消歧（同 vc-flow 的 userAddress）' },
      { name: 'sft', type: 'object', required: false, desc: 'SFT 资源账户选项 {address, privateKey, publicKey}；缺省生成新资源账户（FN-DSA-512 抗量子，私钥+公钥随响应返回）。传 address 且链上已存在则跳过创建；不存在则须传 privateKey 签名 create_sft（gas 由 owner 代付）' },
      { name: 'sftMetadata', type: 'object', required: false, desc: '创建新 SFT 的元数据 {name(1..=128), symbol(1..=32), coverUrl, metadata, attribute}；name/symbol 链端强制必填，需要创建 SFT 时此处必填' },
      { name: 'royaltyBps', type: 'int', required: false, desc: '二级市场版税万分比（u16），缺省 0，版税接收人初始为 owner' },
      { name: 'slot', type: 'object', required: false, desc: 'slot 选项 {slotId, metadata, isTransferable}；slotId>0 复用已有 slot（与创建参数互斥），否则创建新 slot；isTransferable 缺省 true。缺省整个对象 = 跳过 slot 步骤' },
      { name: 'distributions', type: 'array', required: false, desc: '分发列表 [{to, amount, metadata?}]，每笔一次 Mint 直发（独立 token_id），上限 20 笔；依赖 slot（复用或新建）' },
      { name: 'merge', type: 'object', required: false, desc: '合并选项 {fromTokenId, toTokenId}，两字段必须同时提供且不能相同；仅合并 owner 自己持有的份额（链端语义）——分发直发给接收者的 token owner 份额为 0，不能作为 fromTokenId（链端 1286）' },
      { name: 'transfer', type: 'object', required: false, desc: '转移选项 {tokenId, to, amount?}；amount 缺省 = 该 token 在 owner 名下全额份额（链上回读），显式传必须为正数' },
    ],
    response: { success: true, code: 0, message: 'ok', data: {
      owner: '3pHqr...',
      faucet: { skipped: true, claimed: false, balanceBefore: '9800000000', balanceAfter: '9800000000', detail: 'balance is sufficient, skip faucet' },
      sft: { address: '5Fsde...', owner: '3pHqr...', privateKey: '0x…(仅新生成时返回)', created: true, skipped: false, txHash: '0x…', detail: 'generated new sft resource account (fndsa512)' },
      slot: { slotId: 1, created: true, reused: false, txHash: '0x…' },
      distributions: [
        { to: '5DhTh...', amount: 40, tokenId: 1, txHash: '0x…' },
        { to: '5Grwv...', amount: 60, tokenId: 2, txHash: '0x…' },
      ],
      merge: { fromTokenId: 2, toTokenId: 1, mergedAmount: 60, txHash: '0x…' },
      transfer: { tokenId: 1, to: '5DAQd...', amount: 100, txHash: '0x…' },
      verification: { sftMetadata: { name: 'Milon SFT Demo', symbol: 'MSFT' }, slotInfo: {}, balances: [{ tokenId: 1, holder: '5DhTh...', balance: 100 }] },
    } },
  },
  'did-create': {
    desc: 'DID 一键创建（聚合）：一步完成 创建 + 别名绑定(CreateWithAlias) + 服务登记 + 头像设置。幂等：链上已有 DID 则跳过创建、按请求补齐差异（别名不同→SetAlias、缺失服务→AddService、显式头像不同→SetAvatarUri，未传头像绝不覆盖链上值），可直接重跑。别名规则：链上别名为「alias-数字」格式且完整 DidName(alias+suffix 整体)全局唯一；suffix 缺省由服务端随机代填（4 位数字），撞上已占名（1028）自动换号重试至多 3 次。address 必填：32 字节私钥不同曲线派生不同地址，显式地址用于锁定正确公钥。',
    params: [
      { name: 'privateKey', type: 'string', required: true, desc: '私钥（hex/base58）；FN-DSA-512 私钥须同时传 publicKey' },
      { name: 'publicKey', type: 'string', required: false, desc: '公钥，FN-DSA-512 私钥时必填' },
      { name: 'address', type: 'string', required: true, desc: '账户地址（base58），曲线消歧' },
      { name: 'subjectType', type: 'string', required: false, desc: 'Personal（缺省）/ Organization（后续注册组织必须为 Organization）' },
      { name: 'alias', type: 'string', required: false, desc: '别名字符串（不含数字后缀），非空时创建即绑定' },
      { name: 'suffix', type: 'int', required: false, desc: '显式别名数字后缀，缺省服务端代填' },
      { name: 'services', type: 'array', required: false, desc: '服务端点列表 [{label, serviceEndpoint}]，endpoint 须为绝对 URI' },
      { name: 'avatarUri', type: 'string', required: false, desc: '头像 URI（1-512 字节），缺省占位 URI' },
    ],
    response: { success: true, code: 0, message: 'ok', data: {
      address: 'QffKfGk...', didId: 'did:milon:QffKfGk...', created: true,
      steps: { create: { skipped: false, txHash: '0x…', detail: 'created with alias' }, alias: null, services: null, avatar: null },
      document: { subject: { subject_type: { index: 0, variant: 'Personal' }, address: 'QffKfGk...' }, controller: 'QffKfGk...', keys: [{ id: 0, label: 'primary', public_key: 'GBW5RB...' }], services: [{ id: 0, label: 'website', service_endpoint: 'https://…' }], alias: { alias: 'alice', suffix: 9386 }, avatar_uri: 'https://…', updated_at_ms: 1790737882000, deactivated: false },
    } },
  },
  'did-set-alias': {
    desc: '为已有 DID 设置/更换全局唯一别名（链上 SetAlias）。suffix 缺省服务端随机代填（4 位数字），撞名（1028）自动换号重试至多 3 次；显式 suffix 撞名直接报错。响应带按名反查的 nameBinding。',
    params: [
      { name: 'privateKey', type: 'string', required: true, desc: '私钥' },
      { name: 'publicKey', type: 'string', required: false, desc: '公钥，FN-DSA-512 私钥时必填' },
      { name: 'address', type: 'string', required: true, desc: '账户地址' },
      { name: 'alias', type: 'string', required: true, desc: '别名字符串（不含数字后缀）' },
      { name: 'suffix', type: 'int', required: false, desc: '显式数字后缀，缺省随机代填' },
    ],
    response: { success: true, code: 0, message: 'ok', data: { address: 'QffKfGk...', txHash: '0x…', name: { alias: 'bob', suffix: 3028 }, nameBinding: { name: { alias: 'bob', suffix: 3028 }, subject: { subject_type: { index: 0, variant: 'Personal' }, address: 'QffKfGk...' } } } },
  },
  'did-add-service': {
    desc: '为 DID 添加服务端点（链上 AddService），service id 由链上分配；响应带最新文档，从 services[] 中取新 id。',
    params: [
      { name: 'privateKey', type: 'string', required: true, desc: '私钥' },
      { name: 'address', type: 'string', required: true, desc: '账户地址' },
      { name: 'label', type: 'string', required: true, desc: '服务标签（非空）' },
      { name: 'serviceEndpoint', type: 'string', required: true, desc: '绝对 URI（https://… 等）' },
    ],
    response: { success: true, code: 0, message: 'ok', data: { address: 'QffKfGk...', txHash: '0x…', document: { services: [{ id: 1, label: 'api', service_endpoint: 'https://…/api/v1' }] } } },
  },
  'did-update-service': {
    desc: '更新指定 id 的服务条目（链上 UpdateService）。',
    params: [
      { name: 'privateKey', type: 'string', required: true, desc: '私钥' },
      { name: 'address', type: 'string', required: true, desc: '账户地址' },
      { name: 'id', type: 'int', required: true, desc: '服务 id（从 document.services[] 获取）' },
      { name: 'label', type: 'string', required: true, desc: '新标签' },
      { name: 'serviceEndpoint', type: 'string', required: true, desc: '新绝对 URI' },
    ],
    response: { success: true, code: 0, message: 'ok', data: { address: 'QffKfGk...', txHash: '0x…', document: {} } },
  },
  'did-remove-service': {
    desc: '移除指定 id 的服务条目（链上 RemoveService）。',
    params: [
      { name: 'privateKey', type: 'string', required: true, desc: '私钥' },
      { name: 'address', type: 'string', required: true, desc: '账户地址' },
      { name: 'id', type: 'int', required: true, desc: '服务 id' },
    ],
    response: { success: true, code: 0, message: 'ok', data: { address: 'QffKfGk...', txHash: '0x…', document: {} } },
  },
  'did-set-avatar': {
    desc: '设置/更新 DID 头像 URI（链上 SetAvatarUri，长度 1-512 字节）。',
    params: [
      { name: 'privateKey', type: 'string', required: true, desc: '私钥' },
      { name: 'address', type: 'string', required: true, desc: '账户地址' },
      { name: 'avatarUri', type: 'string', required: true, desc: '头像 URI' },
    ],
    response: { success: true, code: 0, message: 'ok', data: { address: 'QffKfGk...', txHash: '0x…', document: {} } },
  },
  'did-add-key': {
    desc: '向 DID 文档添加一把新公钥（链上 AddKey），key id 由链上分配；响应带最新文档，从 keys[] 中取新 id。',
    params: [
      { name: 'privateKey', type: 'string', required: true, desc: '私钥（交易签名者）' },
      { name: 'address', type: 'string', required: true, desc: '账户地址' },
      { name: 'newPublicKey', type: 'string', required: true, desc: '要加入文档的新公钥（base58）' },
      { name: 'label', type: 'string', required: false, desc: '密钥标签，缺省 null' },
    ],
    response: { success: true, code: 0, message: 'ok', data: { address: 'QffKfGk...', txHash: '0x…', document: { keys: [{ id: 1, label: 'backup', public_key: '…' }] } } },
  },
  'did-update-key': {
    desc: '替换 DID 文档中指定 id 的密钥（链上 UpdateKey，密钥轮换用）。',
    params: [
      { name: 'privateKey', type: 'string', required: true, desc: '私钥' },
      { name: 'address', type: 'string', required: true, desc: '账户地址' },
      { name: 'id', type: 'int', required: true, desc: '密钥 id' },
      { name: 'newPublicKey', type: 'string', required: true, desc: '新公钥（base58）' },
      { name: 'label', type: 'string', required: false, desc: '新标签' },
    ],
    response: { success: true, code: 0, message: 'ok', data: { address: 'QffKfGk...', txHash: '0x…', document: {} } },
  },
  'did-remove-key': {
    desc: '移除指定 id 的密钥（链上 RemoveKey）。最后一把密钥链端拒绝（错误 1042 CannotRemoveLastKey）。',
    params: [
      { name: 'privateKey', type: 'string', required: true, desc: '私钥' },
      { name: 'address', type: 'string', required: true, desc: '账户地址' },
      { name: 'id', type: 'int', required: true, desc: '密钥 id' },
    ],
    response: { success: true, code: 0, message: 'ok', data: { address: 'QffKfGk...', txHash: '0x…', document: {} } },
  },
  'did-deactivate': {
    desc: '停用该 DID（链上 Deactivate）。停用后 identity 全部写操作被拒（错误 1026），不可逆，需谨慎。',
    params: [
      { name: 'privateKey', type: 'string', required: true, desc: '私钥' },
      { name: 'address', type: 'string', required: true, desc: '账户地址' },
    ],
    response: { success: true, code: 0, message: 'ok', data: { address: 'QffKfGk...', txHash: '0x…' } },
  },
  'did-document': {
    desc: '查询完整 DID 文档（链上 Document view）。未创建返回 404（DidNotFound/1025）。',
    params: [
      { name: 'address', type: 'string', required: true, desc: '路径参数：账户地址（base58）' },
    ],
    response: { success: true, code: 0, message: 'ok', data: { address: 'QffKfGk...', didId: 'did:milon:QffKfGk...', document: { subject: {}, controller: 'QffKfGk...', keys: [], services: [], alias: null, avatar_uri: '…', updated_at_ms: 1790737882000, deactivated: false } } },
  },
  'did-name-binding': {
    desc: '按完整 DidName（alias-数字）反查 DID 绑定（链上 NameBinding view）。未绑定返回 404（NameNotFound/1029）。',
    params: [
      { name: 'name', type: 'string', required: true, desc: 'query 参数：完整别名，如 alice-1024' },
    ],
    response: { success: true, code: 0, message: 'ok', data: { name: { alias: 'alice', suffix: 1024 }, binding: { name: { alias: 'alice', suffix: 1024 }, subject: { subject_type: { index: 0, variant: 'Personal' }, address: 'QffKfGk...' } } } },
  },
  'derive-addr': {
    desc: '从公钥派生账户地址。',
    params: [
      { name: 'publicKey', type: 'string', required: true, desc: '公钥（hex 或 base58）' },
      { name: 'keyType', type: 'string', required: false, desc: '密钥类型，默认自动识别' },
    ],
    response: { success: true, code: 0, message: 'ok', data: { address: '2L26F...', publicKey: '0x...', keyType: 'secp256k1' } },
  },
  'derive-pub': {
    desc: '从私钥派生公钥，支持 4 种密钥类型。',
    params: [
      { name: 'privateKey', type: 'string', required: true, desc: '私钥（hex 或 base58）' },
      { name: 'keyType', type: 'string', required: true, desc: '密钥类型：secp256k1 / ed25519 / bls12381 / fndsa512' },
    ],
    response: { success: true, code: 0, message: 'ok', data: { publicKey: '0x...', keyType: 'secp256k1', privateKey: '0x...' } },
  },
  'sign': {
    desc: '使用私钥对消息签名。需服务端启用 ENABLE_UTIL_SIGN=true，否则返回 403。',
    params: [
      { name: 'privateKey', type: 'string', required: true, desc: '私钥（hex 或 base58）' },
      { name: 'message', type: 'string', required: true, desc: '消息（hex 编码）' },
      { name: 'keyType', type: 'string', required: true, desc: '密钥类型' },
    ],
    response: { success: true, code: 0, message: 'ok', data: { signature: '0x...', publicKey: '0x...' } },
  },
  'verify': {
    desc: '验证签名是否有效。',
    params: [
      { name: 'publicKey', type: 'string', required: true, desc: '公钥（hex 或 base58）' },
      { name: 'message', type: 'string', required: true, desc: '原始消息（hex 编码）' },
      { name: 'signature', type: 'string', required: true, desc: '签名（hex 编码）' },
    ],
    response: { success: true, code: 0, message: 'ok', data: { valid: true } },
  },
  'view-single': {
    desc: '底层单指令视图查询，使用预构建的 base64 postcard。',
    params: [{ name: 'transactionPostcard', type: 'string', required: true, desc: 'Base64 编码的 postcard 序列化视图交易' }],
    response: { success: true, code: 0, message: 'ok', data: ['0x...'] },
  },
  'view-multi': {
    desc: '底层多指令视图查询，使用预构建的 base64 postcard。',
    params: [{ name: 'transactionPostcard', type: 'string', required: true, desc: 'Base64 编码的 postcard 序列化视图交易' }],
    response: { success: true, code: 0, message: 'ok', data: [['0x...'], ['0x...']] },
  },
};

function renderApiDocsNav(filter) {
  var nav = $('docsNav');
  nav.innerHTML = '';
  var keyword = (filter || '').trim().toLowerCase();
  var groups = {};
  ENDPOINTS.forEach(function (ep) {
    if (keyword) {
      var hay = (ep.method + ' ' + ep.path + ' ' + ep.summary + ' ' + ep.group).toLowerCase();
      if (hay.indexOf(keyword) < 0) return;
    }
    if (!groups[ep.group]) groups[ep.group] = [];
    groups[ep.group].push(ep);
  });
  var groupOrder = ['网络管理', '系统', '账户', '交易', '合约', 'RPC', '水龙头', '工具'];
  var keys = groupOrder
    .filter(function (g) { return groups[g]; })
    .concat(Object.keys(groups).filter(function (g) { return groupOrder.indexOf(g) < 0; }));
  if (keys.length === 0) {
    nav.appendChild(el('div', { class: 'empty-state small', text: '无匹配接口' }));
    return;
  }
  keys.forEach(function (group) {
    var gw = el('div', { class: 'docs-nav-group' });
    gw.appendChild(el('div', { class: 'docs-nav-group-title', text: group }));
    groups[group].forEach(function (ep) {
      gw.appendChild(
        el(
          'div',
          {
            class: 'docs-nav-item' + (state.currentDocId === ep.id ? ' active' : ''),
            'data-id': ep.id,
            onclick: function () { selectApiDoc(ep.id); },
          },
          el('span', { class: 'endpoint-method ' + ep.method, text: ep.method }),
          el('span', { class: 'docs-nav-item-text', text: ep.summary })
        )
      );
    });
    nav.appendChild(gw);
  });
}

function selectApiDoc(id) {
  state.currentDocId = id;
  var ep = ENDPOINTS.find(function (e) { return e.id === id; });
  if (!ep) return;
  renderApiDocsNav($('docsSearch').value);
  renderApiDocDetail(ep);
}

function renderApiDocDetail(ep) {
  var doc = API_DOCS[ep.id] || { desc: ep.summary, params: [], response: {} };
  $('docsTitle').textContent = ep.summary;
  $('docsSummary').textContent = ep.method + ' ' + ep.path;

  var body = $('docsBody');
  body.innerHTML = '';

  // 路径与方法
  body.appendChild(
    el('div', { class: 'docs-path-display' },
      el('span', { class: 'docs-method-badge ' + ep.method, text: ep.method }),
      el('span', { class: 'docs-path-text', text: ep.path })
    )
  );

  // 描述
  body.appendChild(el('p', { class: 'docs-desc', text: doc.desc }));

  // 请求参数
  var paramsSection = el('div', { class: 'docs-section' });
  paramsSection.appendChild(el('div', { class: 'docs-section-title', text: '请求参数' }));
  if (doc.params && doc.params.length > 0) {
    var table = el('table', { class: 'docs-table' });
    table.appendChild(
      el('tr', {},
        el('th', { text: '参数名' }),
        el('th', { text: '位置' }),
        el('th', { text: '类型' }),
        el('th', { text: '必填' }),
        el('th', { text: '说明' })
      )
    );
    doc.params.forEach(function (p) {
      table.appendChild(
        el('tr', {},
          el('td', { text: p.name }),
          el('td', { text: p.in || 'body' }),
          el('td', { text: p.type }),
          el('td', { class: p.required ? 'required' : 'optional', text: p.required ? '是' : '否' }),
          el('td', { text: p.desc })
        )
      );
    });
    paramsSection.appendChild(table);
  } else {
    paramsSection.appendChild(el('div', { class: 'docs-empty', text: '该接口无需请求参数' }));
  }
  body.appendChild(paramsSection);

  // 请求示例
  if (ep.bodyTemplate) {
    var reqSection = el('div', { class: 'docs-section' });
    reqSection.appendChild(el('div', { class: 'docs-section-title', text: '请求体示例' }));
    reqSection.appendChild(
      el('div', { class: 'docs-code-block' },
        el('pre', { text: ep.bodyTemplate })
      )
    );
    body.appendChild(reqSection);
  }

  // curl 示例
  var curlSection = el('div', { class: 'docs-section' });
  curlSection.appendChild(el('div', { class: 'docs-section-title', text: 'cURL 示例' }));
  var curlCmd = buildDocCurl(ep);
  curlSection.appendChild(
    el('div', { class: 'docs-code-block' },
      el('pre', { text: curlCmd })
    )
  );
  body.appendChild(curlSection);

  // 响应示例
  var respSection = el('div', { class: 'docs-section' });
  respSection.appendChild(el('div', { class: 'docs-section-title', text: '响应示例' }));
  respSection.appendChild(
    el('div', { class: 'docs-code-block' },
      el('pre', { text: JSON.stringify(doc.response, null, 2) })
    )
  );
  body.appendChild(respSection);
}

function buildDocCurl(ep) {
  var base = 'http://localhost:8080';
  var url = base + ep.path;
  if (ep.method === 'GET') {
    var queryParts = (ep.queryParams || []).map(function (q) {
      return q.name + '=' + (q.ph || 'value');
    });
    if (queryParts.length > 0) url += '?' + queryParts.join('&');
    return 'curl ' + url;
  }
  var body = ep.bodyTemplate ? ep.bodyTemplate : '{}';
  return 'curl -X POST ' + url + ' \\\n  -H "Content-Type: application/json" \\\n  -d \'' + body.replace(/\n/g, '\n  ') + '\'';
}

// ==================== IDL 方法 Tab ====================

// 标量类型集合：渲染为单行输入框；其余类型（含 vec/option/map/tuple/自定义结构）渲染为 JSON 文本域
var IDL_SCALAR_TYPES = {
  'u8': '0', 'u16': '0', 'u32': '0', 'u64': '0', 'u128': '0',
  'i8': '0', 'i16': '0', 'i32': '0', 'i64': '0',
  'bool': 'false', 'boolean': 'false',
  'String': '', 'string': '',
  'Address': '', 'PublicKey': '', 'Signer': '', 'AnySigner': '',
  'B96': '', 'B144': '', 'B160': '', 'B256': '', 'Bitmap64': '', 'bytes': ''
};

// 支付模式定义：每种模式对应的额外字段（submit 模式才需要 privateKey）
var IDL_PAYMENT_MODES = [
  { value: 'unified_payer_all', label: '统一付款（payer 签全部）', needIx: false },
  { value: 'unified_payer_only_gas', label: '统一付款（仅付 gas）', needIx: false },
  { value: 'unified_dual_sign', label: '双重签名（payer + ix）', needIx: true },
  { value: 'split', label: '拆分签名（owner 自付）', needIx: false },
  { value: 'multi_signer', label: '多 signer（bit0 多签）', needIx: false, needSigners: true },
  { value: 'sponsored', label: '赞助交易（sponsor pool 付 gas）', needIx: false },
];

// IDL 方法实例参数映射表：键为 appName.MethodName，值为该方法的 args 示例对象
// 数据来源：D:\pprojiect\Auto_test_new\test_cases\milon\ 下 6 个模块的测试用例
var IDL_EXAMPLE_ARGS = {
  // ==================== token 模块（app_id=2，48 个方法：35 entry + 13 view）====================
  'token.Create': {
    token: 'M11on1111111111111111111111',
    owner: '48A2Th5n4LoQ5LuwzxF7T27VYDZU',
    metadata: { name: 'IndependentToken', symbol: 'IND', decimals: 6, icon: 'https://example.com/ind.png' },
  },
  'token.AbandonOwner': {token: 'M11on1111111111111111111111'},
  'token.TransferOwner': {token: 'M11on1111111111111111111111', to: '3tamDhFSgAdAAFZP7pwoCpNAZzFH'},
  'token.AbandonFreezer': {token: 'M11on1111111111111111111111'},
  'token.TransferFreezer': {token: 'M11on1111111111111111111111', to: '3tamDhFSgAdAAFZP7pwoCpNAZzFH'},
  'token.Mint': {token: 'M11on1111111111111111111111', to: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', amount: 1000000000},
  'token.MintBatch': {
    token: 'M11on1111111111111111111111',
    to: ['2T2u6f4znq3ps3XvBPQYUtNH4DKx', '3tamDhFSgAdAAFZP7pwoCpNAZzFH'],
    amount: [500000000, 300000000],
  },
  'token.Burn': {holder: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', token: 'M11on1111111111111111111111', amount: 1000000},
  'token.Transfer': {
    from: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    token: 'M11on1111111111111111111111',
    to: '3tamDhFSgAdAAFZP7pwoCpNAZzFH',
    amount: 500000000,
  },
  'token.TransferBatch': {
    from: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    token: 'M11on1111111111111111111111',
    to: ['2T2u6f4znq3ps3XvBPQYUtNH4DKx', '3tamDhFSgAdAAFZP7pwoCpNAZzFH'],
    amount: [1000000, 2000000],
  },
  'token.Freeze': {token: 'M11on1111111111111111111111', holder: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', amount: 1000000},
  'token.Unfreeze': {token: 'M11on1111111111111111111111', holder: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', amount: 500000},
  'token.Approve': {
    owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    token: 'M11on1111111111111111111111',
    spender: '3tamDhFSgAdAAFZP7pwoCpNAZzFH',
    amount: 1000000000,
  },
  'token.Revoke': {
    owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    token: 'M11on1111111111111111111111',
    spender: '3tamDhFSgAdAAFZP7pwoCpNAZzFH',
  },
  'token.TransferFrom': {
    spender: '3tamDhFSgAdAAFZP7pwoCpNAZzFH',
    token: 'M11on1111111111111111111111',
    from: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    amount: 500000000,
  },
  'token.SetIcon': {token: 'M11on1111111111111111111111', icon_url: 'https://example.com/new_icon.png'},
  'token.SetUri': {token: 'M11on1111111111111111111111', uri: 'https://example.com/token.json'},
  'token.BalanceOf': {token: 'M11on1111111111111111111111', account: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'token.FrozenOf': {token: 'M11on1111111111111111111111', account: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'token.ApprovalOf': {
    token: 'M11on1111111111111111111111',
    owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    spender: '3tamDhFSgAdAAFZP7pwoCpNAZzFH',
  },
  'token.TotalSupply': {token: 'M11on1111111111111111111111'},
  'token.Metadata': {token: 'M11on1111111111111111111111'},
  'token.CreateWithCompliance': {
    token: 'M11on1111111111111111111111',
    owner: '48A2Th5n4LoQ5LuwzxF7T27VYDZU',
    metadata: { name: 'ComplianceToken', symbol: 'CMP', decimals: 6, icon: 'https://example.com/cmp.png' },
    credential_id: 'schema_id_xxx',
  },
  'token.SetComplianceMode': {token: 'M11on1111111111111111111111', mode: 'Any'},
  'token.AddComplianceRequirement': {token: 'M11on1111111111111111111111', credential_ids: ['schema_id_xxx']},
  'token.RemoveComplianceRequirement': {token: 'M11on1111111111111111111111', credential_ids: ['schema_id_xxx']},
  'token.ClearComplianceRequirements': {token: 'M11on1111111111111111111111'},
  'token.DiscloseTokenVcAttestation': {
    token: 'M11on1111111111111111111111',
    issuer: '2MKpJ2Zzi8Fetx7t3TFi2jNGvv19',
    issuer_key_id: 0,
    credential_schema: 'TestSchemaV1',
    credential_hash: '0xff28df938225836a641fd7e3e2b0fc5b1d3f601ece678dea3d8e457018f9969c',
    valid_until_ms: 1893456000000,
    issuer_signature: '0x9a8b7c6d5e4f30291a2b3c4d5e6f7081920a3b4c5d6e7f8091a2b3c4d5e6f7081a2b3c4d5e6f7081920a3b4c5d6e7f8091a2b3c4d5e6f7081920a3b4c5d6e7f8091',
  },
  'token.ClaimFaucet': {claimer: 'gKzpjpfWVvwgDs26DTCFFA9eRxb'},
  'token.CreateEqualHongbao': {
    creator: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    token: 'M11on1111111111111111111111',
    total_amount: 1000000000,
    claim_count: 10,
    rules: { credential_id: 'schema_id_xxx', recipients: ['2T2u6f4znq3ps3XvBPQYUtNH4DKx'], expires_at_ms: 1893456000000 },
    message: 'message-value',
  },
  'token.CreateLuckyHongbao': {
    creator: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    token: 'M11on1111111111111111111111',
    total_amount: 1000000000,
    claim_count: 10,
    rules: { credential_id: 'schema_id_xxx', recipients: ['2T2u6f4znq3ps3XvBPQYUtNH4DKx'], expires_at_ms: 1893456000000 },
    message: 'message-value',
  },
  'token.CreateCredentialHongbao': {
    creator: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    token: 'M11on1111111111111111111111',
    total_amount: 1000000000,
    claim_count: 10,
    allocation: 'Equal',
    credential_ids: ['credential-ids-value'],
    expires_at_ms: 1893456000000,
    message: 'message-value',
  },
  'token.CreateSftHongbao': {
    creator: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    token: 'M11on1111111111111111111111',
    total_amount: 1000000000,
    claim_count: 10,
    allocation: 'Equal',
    sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    min_amount: 1000,
    expires_at_ms: 1893456000000,
    message: 'message-value',
  },
  'token.ClaimHongbao': {claimant: 'gKzpjpfWVvwgDs26DTCFFA9eRxb', hongbao_id: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'token.RefundHongbao': {hongbao_id: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'token.RunHongbaoCleanup': {hongbao_id: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'token.CreateVesting': {
    creator: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    token: 'M11on1111111111111111111111',
    start_at_ms: 1794476425407,
    recipients: [{ recipient: '48A2Th5n4LoQ5LuwzxF7T27VYDZU', name: 'seed-round-1', total_amount: 1000000000, initial_period_seconds: 1000, initial_amount: 1000, period_seconds: 1000, periods: 1000 }],
  },
  'token.ClaimVesting': {claimant: 'gKzpjpfWVvwgDs26DTCFFA9eRxb', vesting_id: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'token.Compliance': {token: 'M11on1111111111111111111111'},
  'token.FaucetCooldownRemaining': {account: '48A2Th5n4LoQ5LuwzxF7T27VYDZU'},
  'token.HongbaoMessage': {hongbao_id: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'token.HongbaoInfo': {hongbao_id: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'token.HongbaoSettlement': {hongbao_id: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'token.CanClaimHongbao': {hongbao_id: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', claimant: 'gKzpjpfWVvwgDs26DTCFFA9eRxb'},
  'token.VestingInfo': {vesting_id: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'token.VestingClaimable': {vesting_id: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', recipient: '48A2Th5n4LoQ5LuwzxF7T27VYDZU'},
  'token.RunHongbaoRefund': {hongbao_id: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'token.ScheduleHongbaoRefund': {hongbao_id: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  // ==================== account 模块（app_id=1，18 个方法：13 entry + 5 view）====================
  'account.Create': { owner_pk: '0x03a34b2f5d9c0e1a8e4f2b1d6a3c5e7d9f0b2a4c6e8d0f1a3c5e7d9f0b2a4c6e' },
  'account.EnsureAccount': { owner_pk: '0x03a34b2f5d9c0e1a8e4f2b1d6a3c5e7d9f0b2a4c6e8d0f1a3c5e7d9f0b2a4c6e' },
  'account.CreateMultisig': {
    owner: '0x1234567890abcdef1234567890abcdef12345678',
    signers: ['0x03a34b2f5d9c0e1a8e4f2b1d6a3c5e7d9f0b2a4c6e8d0f1a3c5e7d9f0b2a4c6e', '0x03b45c3f6e0d1f2b9e5a3c7b8d4e6f0a2c4b6d8e0f2a4c6b8d0e2f4a6c8b0d2e4f'],
    weights: [1, 1],
    threshold: 2
  },
  'account.AddSigner': { owner: '0x1234567890abcdef1234567890abcdef12345678', signer_pk: '0x03a34b2f5d9c0e1a8e4f2b1d6a3c5e7d9f0b2a4c6e8d0f1a3c5e7d9f0b2a4c6e', weight: 1 },
  'account.AddSigners': {
    owner: '0x1234567890abcdef1234567890abcdef12345678',
    signers: ['0x03a34b2f5d9c0e1a8e4f2b1d6a3c5e7d9f0b2a4c6e8d0f1a3c5e7d9f0b2a4c6e', '0x03c56d4f7e1f2a3b0c4d6e8f0a2b4c6d8e0f2a4b6c8d0e2f4a6b8c0d2e4f6a0b2c'],
    weights: [1, 1],
    threshold: 2
  },
  'account.RemoveSigner': { owner: '0x1234567890abcdef1234567890abcdef12345678', index: 2, threshold: 2 },
  'account.SetThreshold': { owner: '0x1234567890abcdef1234567890abcdef12345678', threshold: 3 },
  'account.SetSignerWeight': { owner: '0x1234567890abcdef1234567890abcdef12345678', index: 2, weight: 2 },
  'account.VoteInit': {
    owner: '0x1234567890abcdef1234567890abcdef12345678',
    intent_hash: '0x0000000000000000000000000000000000000000000000000000000000000001',
    proposal: { instructions: ['00'], auth_bit: '1' }
  },
  'account.Vote': { owner: '0x1234567890abcdef1234567890abcdef12345678', intent_hash: '0x0000000000000000000000000000000000000000000000000000000000000001' },
  'account.GetAccount': { owner: '0x1234567890abcdef1234567890abcdef12345678' },
  'account.ListSigners': { owner: '0x1234567890abcdef1234567890abcdef12345678' },
  'account.ResolveSigners': { owner: '0x1234567890abcdef1234567890abcdef12345678', sig_bit: '1', policy: { min_signers: 1 } },
  'account.GetVote': { owner: '0x1234567890abcdef1234567890abcdef12345678', intent_hash: '0x0000000000000000000000000000000000000000000000000000000000000001' },
  'account.ListActiveVotes': { owner: '0x1234567890abcdef1234567890abcdef12345678' },

  'account.AddSignerByAddress': {owner: '0x1234567890abcdef1234567890abcdef12345678', signer: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', weight: 1},
  'account.AddSignersByAddress': {
    owner: '0x1234567890abcdef1234567890abcdef12345678',
    signers: ['2T2u6f4znq3ps3XvBPQYUtNH4DKx'],
    weights: [1, 2],
    threshold: 2,
  },
  'account.SweepExpiredVotes': {},
  // ==================== demo 模块（app_id=254，32 个方法：19 entry + 13 view）====================
  'demo.OpenOrder': { operator: '2MKpJ2Zzi8Fetx7t3TFi2jNGvv19', order_id: 'order-a1b2c3d4e5f6' },
  'demo.PayOrder': { payer: '2MKpJ2Zzi8Fetx7t3TFi2jNGvv19', order_id: 'order-a1b2c3d4e5f6', token: 'M11on1111111111111111111111', amount: 1000 },
  'demo.SettleOrder': { operator: '2MKpJ2Zzi8Fetx7t3TFi2jNGvv19', order_id: 'order-a1b2c3d4e5f6', token: 'M11on1111111111111111111111', to: 'SYsZAfKGTthBZBLXrZSXVWvSgLo', amount: 400 },
  'demo.OrderBalance': { order_id: 'order-a1b2c3d4e5f6', token: 'M11on1111111111111111111111' },
  'demo.OpenGasSponsorPool': { pool: '3v2p43BUhFjE9fwouSsgcaySL9ej' },
  'demo.ClaimSponsoredScore': { claimer: '2MKpJ2Zzi8Fetx7t3TFi2jNGvv19', pool: '3v2p43BUhFjE9fwouSsgcaySL9ej', sponsor_seed: 42, amount: 500 },
  'demo.SponsorPoolOf': { sponsor_seed: 42 },
  'demo.InitPool': { pool: '3v2p43BUhFjE9fwouSsgcaySL9ej', label: 'demo-pool-label' },
  'demo.InitDex': { dex: '3v2p43BUhFjE9fwouSsgcaySL9ej', label: 'demo-dex-label' },
  'demo.SetLabel': { pool: '3v2p43BUhFjE9fwouSsgcaySL9ej', label: 'updated-pool-label' },
  'demo.BatchCredit': { pool: '3v2p43BUhFjE9fwouSsgcaySL9ej', recipients: ['SYsZAfKGTthBZBLXrZSXVWvSgLo'], amount: 1000 },
  'demo.LabelOf': { pool: '3v2p43BUhFjE9fwouSsgcaySL9ej' },
  'demo.ScoreOf': { pool: '3v2p43BUhFjE9fwouSsgcaySL9ej', account: 'SYsZAfKGTthBZBLXrZSXVWvSgLo' },
  'demo.SetTierCap': { pool: '3v2p43BUhFjE9fwouSsgcaySL9ej', tier: 1, cap: 1000 },
  'demo.TierCapOf': { pool: '3v2p43BUhFjE9fwouSsgcaySL9ej', tier: 1 },
  'demo.EchoMode': { mode: { variant: 'Two', value: { val: 32 } } },
  'demo.LabelTotal': { labels: { alpha: 10, beta: 20, gamma: 30 } },
  'demo.SpecialTypes': {
    mode: { variant: 'Two', value: { val: 32 } },
    maybe_note: 'optional-note-string',
    tags: ['tag1', 'tag2', 'tag3'],
    labels: { alpha: 10, beta: 20 },
    pair: [1, 2]
  },

  'demo.SetScore': {pool: '3v2p43BUhFjE9fwouSsgcaySL9ej', account: 'SYsZAfKGTthBZBLXrZSXVWvSgLo', score: 1000},
  'demo.RejectOrderInbound': {operator: '2MKpJ2Zzi8Fetx7t3TFi2jNGvv19', order_id: 'order-a1b2c3d4e5f6'},
  'demo.ForwardOrderInbound': {operator: '2MKpJ2Zzi8Fetx7t3TFi2jNGvv19', order_id: 'order-a1b2c3d4e5f6', forward_seed: 1000},
  'demo.SplitOrderInbound': {
    operator: '2MKpJ2Zzi8Fetx7t3TFi2jNGvv19',
    order_id: 'order-a1b2c3d4e5f6',
    first: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    second: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    first_bps: 2,
  },
  'demo.DrawU64': {caller: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', tag: 'tag-value'},
  'demo.DrawBytes32': {caller: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', tag: 'tag-value'},
  'demo.DrawRange': {caller: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', tag: 'tag-value', lo: 1000, hi: 1000},
  'demo.ScheduleWake': {caller: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', due_ms: 1000},
  'demo.RunScheduledWake': {},
  'demo.TierCapDetail': {pool: '3v2p43BUhFjE9fwouSsgcaySL9ej', tier: 1},
  'demo.LabelChangesOf': {pool: '3v2p43BUhFjE9fwouSsgcaySL9ej'},
  'demo.OrderVault': {order_id: 'order-a1b2c3d4e5f6'},
  'demo.OrderLastInbound': {order_id: 'order-a1b2c3d4e5f6'},
  'demo.ScheduledWakeCount': {},
  // ==================== identity 模块（app_id=4，44 个方法：19 entry + 25 view）====================
  'identity.Create': {
    subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA',
    doc: {
      subject_type: 'Personal',
      keys: [{ public_key: '0x02a3b4c5d6e7f8091a2b3c4d5e6f7081920a3b4c5d6e7f8091a2b3c4d5e6f70819', label: null }],
      services: [],
      avatar_uri: 'https://milon.test/avatar.png'
    }
  },
  'identity.CreateWithAlias': {
    subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA',
    doc: {
      subject_type: 'Personal',
      keys: [{ public_key: '0x02a3b4c5d6e7f8091a2b3c4d5e6f7081920a3b4c5d6e7f8091a2b3c4d5e6f70819', label: null }],
      services: [],
      avatar_uri: 'https://milon.test/avatar.png'
    },
    name: { alias: 'newuser3847', suffix: 2002 }
  },
  'identity.AddKey': {
    subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA',
    input: { public_key: '0x02a3b4c5d6e7f8091a2b3c4d5e6f7081920a3b4c5d6e7f8091a2b3c4d5e6f70819', label: 'test-key-1' }
  },
  'identity.UpdateKey': {
    subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA',
    id: 1,
    input: { public_key: '0x02a3b4c5d6e7f8091a2b3c4d5e6f7081920a3b4c5d6e7f8091a2b3c4d5e6f70819', label: 'test-key-1-updated' }
  },
  'identity.RemoveKey': { subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA', id: 1 },
  'identity.AddService': {
    subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA',
    input: { label: 'service-1', service_endpoint: 'https://milon.test/service/hub' }
  },
  'identity.UpdateService': {
    subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA',
    id: 0,
    input: { label: 'service-1-updated', service_endpoint: 'https://milon.test/service/vault' }
  },
  'identity.RemoveService': { subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA', id: 0 },
  'identity.SetAvatarUri': { subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA', avatar_uri: 'https://milon.test/avatar-v2.png' },
  'identity.Deactivate': { subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA' },
  'identity.SetAlias': {
    subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA',
    name: { alias: 'testuser3847', suffix: 1001 }
  },
  'identity.RegisterOrganization': {
    subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA',
    roles: ['VcIssuer'],
    credential_schemas: ['OrgSchemaV1']
  },
  'identity.UpdateOrganizationCapabilities': {
    subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA',
    roles: ['VcIssuer', 'KycProvider'],
    credential_schemas: ['OrgSchemaV1', 'OrgSchemaV2']
  },
  'identity.DeactivateOrganization': { subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA' },
  'identity.DiscloseVcAttestation': {
    subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA',
    issuer: '2MKpJ2Zzi8Fetx7t3TFi2jNGvv19',
    issuer_key_id: 0,
    credential_schema: 'TestSchemaV1',
    credential_hash: '0x1234567890abcdef1234567890abcdef1234567890abcdef1234567890abcdef',
    valid_until_ms: 1893456000000,
    issuer_signature: '0x9a8b7c6d5e4f30291a2b3c4d5e6f7081920a3b4c5d6e7f8091a2b3c4d5e6f7081a2b3c4d5e6f7081920a3b4c5d6e7f8091a2b3c4d5e6f7081920a3b4c5d6e7f8091'
  },
  'identity.RemoveVcDisclosure': {
    subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA',
    issuer: '2MKpJ2Zzi8Fetx7t3TFi2jNGvv19',
    credential_schema: 'TestSchemaV1'
  },
  'identity.RevokeVcAttestation': {
    issuer: '2MKpJ2Zzi8Fetx7t3TFi2jNGvv19',
    subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA',
    credential_schema: 'TestSchemaV1'
  },
  'identity.FreezeVcAttestation': {
    issuer: '2MKpJ2Zzi8Fetx7t3TFi2jNGvv19',
    subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA',
    credential_id: 'TestSchemaV1',
  },
  'identity.UnfreezeVcAttestation': {
    issuer: '2MKpJ2Zzi8Fetx7t3TFi2jNGvv19',
    subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA',
    credential_id: 'TestSchemaV1',
  },
  'identity.Core': { subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA' },
  'identity.Document': { subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA' },
  'identity.KeyIndex': { subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA' },
  'identity.Keys': { subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA' },
  'identity.Key': { subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA', id: 1 },
  'identity.ServiceIndex': { subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA' },
  'identity.Services': { subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA' },
  'identity.Service': { subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA', id: 0 },
  'identity.Alias': { subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA' },
  'identity.Avatar': { subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA' },
  'identity.UpdatedAt': { subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA' },
  'identity.Deactivated': { subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA' },
  'identity.NameBinding': { name: { alias: 'testuser', suffix: 1001 } },
  'identity.CredentialDefinition': { credential_id: 'TestSchemaV1' },
  'identity.OrganizationCapabilities': { subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA' },
  'identity.OrganizationStatus': { subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA' },
  'identity.OrganizationUpdatedAt': { subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA' },
  'identity.AcceptedVcIssuerIndexMeta': { subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA', credential_schema: 'TestSchemaV1' },
  'identity.AcceptedVcIssuers': { subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA', credential_schema: 'TestSchemaV1' },
  'identity.HasValidVcFromIssuer': {
    subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA',
    issuer: '2MKpJ2Zzi8Fetx7t3TFi2jNGvv19',
    credential_schema: 'TestSchemaV1'
  },
  'identity.VcAttestationCore': {
    subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA',
    credential_schema: 'TestSchemaV1',
    issuer: '2MKpJ2Zzi8Fetx7t3TFi2jNGvv19'
  },
  'identity.VcAttestationLifecycle': {
    subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA',
    credential_schema: 'TestSchemaV1',
    issuer: '2MKpJ2Zzi8Fetx7t3TFi2jNGvv19'
  },
  'identity.DisclosedVcSchemas': {subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA'},
  'identity.DisclosedVcs': {subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA', offset: 0, limit: 10},
  'identity.CredentialId': { issuer: '2MKpJ2Zzi8Fetx7t3TFi2jNGvv19', credential_schema: 'TestSchemaV1' },


  // ==================== sftoken 模块（app_id=5，46 个方法：28 entry + 18 view）====================
  'sftoken.CreateSft': {
    sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    metadata: { name: 'sft-name', symbol: 'SNFT', cover_url: 'https://example.com/cover.png', metadata: 'https://example.com/meta.json', attribute: 'series=2026&grade=S' },
    royalty_bps: 500,
  },
  'sftoken.CreateSlot': {
    creator: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    slot: { metadata: null },
    is_transferable: true,
  },
  'sftoken.TransferOwner': {
    current_owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    new_owner: '48A2Th5n4LoQ5LuwzxF7T27VYDZU',
  },
  'sftoken.SetCoverUrl': {
    owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    cover_url: 'cover-uri-value',
  },
  'sftoken.SetUri': {owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', uri: 'uri-value'},
  'sftoken.TransferMintAuthority': {
    current: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    new: '48A2Th5n4LoQ5LuwzxF7T27VYDZU',
  },
  'sftoken.TransferUpdateAuthor': {
    current: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    new: '48A2Th5n4LoQ5LuwzxF7T27VYDZU',
  },
  'sftoken.TransferFreezeAuthority': {
    current: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    new: '48A2Th5n4LoQ5LuwzxF7T27VYDZU',
  },
  'sftoken.TransferRoyaltyRecipient': {
    current: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    new_recipient: '48A2Th5n4LoQ5LuwzxF7T27VYDZU',
  },
  'sftoken.SetSlotTransferable': {
    owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    slot_id: 1000,
    transferable: true,
  },
  'sftoken.SetSlotAttribute': {
    author: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    slot_id: 1000,
    attribute: 'level=1&vip=true',
  },
  'sftoken.SetSlotCoverUrl': {
    author: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    slot_id: 1000,
    cover_url: 'cover-uri-value',
  },
  'sftoken.SetSlotUri': {
    author: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    slot_id: 1000,
    uri: 'uri-value',
  },
  'sftoken.Mint': {
    minter: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    slot_id: 1000,
    to: '3tamDhFSgAdAAFZP7pwoCpNAZzFH',
    amount: 1000,
    metadata: null,
  },
  'sftoken.Burn': {
    owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    token_id: 1000,
    amount: 100,
  },
  'sftoken.Freeze': {
    freezer: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    token_id: 1000,
    owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
  },
  'sftoken.Unfreeze': {
    freezer: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    token_id: 1000,
    owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
  },
  'sftoken.SetTokenAttribute': {
    author: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    token_id: 1000,
    attribute: 'grade=A&batch=b1',
  },
  'sftoken.SetTokenCoverUrl': {
    author: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    token_id: 1000,
    cover_url: 'cover-uri-value',
  },
  'sftoken.SetTokenUri': {
    author: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    token_id: 1000,
    uri: 'uri-value',
  },
  'sftoken.Approve': {
    owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    token_id: 1000,
    spender: '3tamDhFSgAdAAFZP7pwoCpNAZzFH',
    amount: 1000000000,
  },
  'sftoken.RevokeApproval': {
    owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    token_id: 1000,
    spender: '3tamDhFSgAdAAFZP7pwoCpNAZzFH',
  },
  'sftoken.Split': {
    owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    from_token_id: 1000,
    to: '3tamDhFSgAdAAFZP7pwoCpNAZzFH',
    amount: 100,
  },
  'sftoken.Merge': {
    owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    from_token_id: 1000,
    to_token_id: 1001,
  },
  'sftoken.Transfer': {
    owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    token_id: 1000,
    to: '3tamDhFSgAdAAFZP7pwoCpNAZzFH',
    amount: 100,
  },
  'sftoken.TransferFrom': {
    spender: '3tamDhFSgAdAAFZP7pwoCpNAZzFH',
    sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    token_id: 1000,
    from: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    to: '3tamDhFSgAdAAFZP7pwoCpNAZzFH',
    amount: 100,
  },
  'sftoken.BackfillTotalBalance': {sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'sftoken.BackfillTotalSupply': {sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'sftoken.SftOwnerOf': {sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'sftoken.SftMetadata': {sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'sftoken.SlotInfo': {sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', slot_id: 1000},
  'sftoken.SlotMetadata': {sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', slot_id: 1000},
  'sftoken.IsSlotTransferable': {sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', slot_id: 1000},
  'sftoken.Token': {sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', token_id: 1000},
  'sftoken.SlotOf': {sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', token_id: 1000},
  'sftoken.BalanceOf': {sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', token_id: 1000, owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'sftoken.FrozenOf': {sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', token_id: 1000, owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'sftoken.ApprovalOf': {
    sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    token_id: 1000,
    owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    spender: '3tamDhFSgAdAAFZP7pwoCpNAZzFH',
  },
  'sftoken.RoyaltyInfo': {sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'sftoken.MintAuthority': {sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'sftoken.UpdateAuthor': {sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'sftoken.FreezeAuthority': {sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'sftoken.TotalBalanceOf': {sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'sftoken.TotalBalanceStatus': {sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'sftoken.TotalSupply': {sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'sftoken.TotalSupplyStatus': {sft: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  // ==================== staking 模块（app_id=3，22 个方法：16 entry + 6 view）====================
  'staking.CreatePool': {
    owner: '0x3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d',
    nonce: 1000,
    stake_asset: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    reward_asset: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    cycle_config: { basis: 'Epoch', stake_activation_delay: 1000, unstake_activation_delay: 1000, reward_distribution_delay: 1000, commission_change_delay: 1000 },
    reward_config: { commission_rate_bps: 100, commission_recipient: '2T2u6f4znq3ps3XvBPQYUtNH4DKx' },
  },
  'staking.PausePool': {owner: '0x3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d', pool_id: '3v2p43BUhFjE9fwouSsgcaySL9ej'},
  'staking.ResumePool': {owner: '0x3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d', pool_id: '3v2p43BUhFjE9fwouSsgcaySL9ej'},
  'staking.ClosePool': {owner: '0x3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d', pool_id: '3v2p43BUhFjE9fwouSsgcaySL9ej'},
  'staking.SweepPoolResidual': {owner: '0x3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d', pool_id: '3v2p43BUhFjE9fwouSsgcaySL9ej'},
  'staking.StakeIntoPool': {
    owner: '0x3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d',
    pool_id: '3v2p43BUhFjE9fwouSsgcaySL9ej',
    amount: 1000,
  },
  'staking.CancelPendingStake': {
    owner: '0x3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d',
    pool_id: '3v2p43BUhFjE9fwouSsgcaySL9ej',
    effective_cycle: 1000,
  },
  'staking.RequestUnstake': {
    owner: '0x3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d',
    pool_id: '3v2p43BUhFjE9fwouSsgcaySL9ej',
    amount: 1000,
  },
  'staking.CancelUnstake': {
    owner: '0x3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d',
    pool_id: '3v2p43BUhFjE9fwouSsgcaySL9ej',
    effective_cycle: 1000,
  },
  'staking.ClaimPrincipal': {owner: '0x3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d', pool_id: '3v2p43BUhFjE9fwouSsgcaySL9ej'},
  'staking.ClaimRewards': {owner: '0x3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d', pool_id: '3v2p43BUhFjE9fwouSsgcaySL9ej'},
  'staking.AccruePoolReward': {
    funder: '0x9a8b7c6d5e4f3a2b1c0d9e8f7a6b5c4d3e2f1a0b',
    pool_id: '3v2p43BUhFjE9fwouSsgcaySL9ej',
    amount: 1000,
  },
  'staking.ClaimCommission': {recipient: '48A2Th5n4LoQ5LuwzxF7T27VYDZU', pool_id: '3v2p43BUhFjE9fwouSsgcaySL9ej'},
  'staking.ClaimPoolCommission': {owner: '0x3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d', pool_id: '3v2p43BUhFjE9fwouSsgcaySL9ej'},
  'staking.RequestPoolRewardConfig': {
    owner: '0x3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d',
    pool_id: '3v2p43BUhFjE9fwouSsgcaySL9ej',
    config: { commission_rate_bps: 100, commission_recipient: '2T2u6f4znq3ps3XvBPQYUtNH4DKx' },
  },
  'staking.Pool': {pool_id: '3v2p43BUhFjE9fwouSsgcaySL9ej'},
  'staking.TotalStake': {pool_id: '3v2p43BUhFjE9fwouSsgcaySL9ej'},
  'staking.Position': {owner: '0x3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d', pool_id: '3v2p43BUhFjE9fwouSsgcaySL9ej'},
  'staking.PoolTreasuryBalance': {pool_id: '3v2p43BUhFjE9fwouSsgcaySL9ej'},
  'staking.CommissionBalance': {pool_id: '3v2p43BUhFjE9fwouSsgcaySL9ej', recipient: '48A2Th5n4LoQ5LuwzxF7T27VYDZU'},
  'staking.AssetRewards': {owner: '0x3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d', pool_id: '0x3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d'},
  'staking.ClaimAssetRewards': {
    owner: '0x3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d',
    pool_id: '0x3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d',
    asset: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
  },
  // ==================== system 模块（app_id=0，15 个方法：11 entry + 4 view）====================
  'system.Noop': {},
  'system.BootstrapEpochClock': { start_timestamp_ms: 0, min_duration_ms: 60000 },
  'system.BootstrapValidatorSetConfig': { max_validator_set_size: 100, group_threshold_ratio_num: 2, group_threshold_ratio_den: 3, block_threshold_ratio_num: 2, block_threshold_ratio_den: 3, batch_committee_ratio_num: 2, batch_committee_ratio_den: 3 },
  'system.BootstrapRegisteredValidatorSet': {validators: ['0x4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e']},
  'system.CommitBlockSeed': {},

  'system.BootstrapChainParams': {params: [[1, '0x00ff']]},
  'system.Propose': {feature_id: 3, kind: 'Normal'},
  'system.ProposeParams': {params: [[1, '0x00ff']], kind: 'Normal'},
  'system.Vote': {feature_id: 3},
  'system.Cancel': {feature_id: 3},
  'system.CloseVote': {feature_id: 3},
  'system.UpgradeStatus': {},
  'system.ProposalHistory': {start: 1000, limit: 10},
  'system.AvailableMethods': {},
  'system.ProposalOutcome': {feature_id: 3, proposed_height: 1000},
  // ==================== dex 模块（app_id=6，23 个方法：14 entry + 9 view）====================
  'dex.CreateMarket': {
    authority: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    base_token: 'M11on1111111111111111111111',
    quote_token: '48A2Th5n4LoQ5LuwzxF7T27VYDZU',
    base_lot_atoms: 1000000,
    quote_atoms_per_lot_tick: 1000,
    min_tick: 0,
    max_tick: 1000,
    max_order_lots: 1000,
    max_fills_per_action: 4,
  },
  'dex.InitializeMarketDid': {
    authority: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    market_id: '3v2p43BUhFjE9fwouSsgcaySL9ej',
    doc: {
      subject_type: 'Personal',
      keys: [
        {
          public_key: '0x02a3b4c5d6e7f8091a2b3c4d5e6f7081920a3b4c5d6e7f8091a2b3c4d5e6f70819',
          label: 'milon-test-label',
        },
      ],
      services: [],
      avatar_uri: 'https://milon.test/avatar.png',
    },
  },
  'dex.DiscloseMarketVcAttestation': {
    authority: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    market_id: '3v2p43BUhFjE9fwouSsgcaySL9ej',
    issuer: '2MKpJ2Zzi8Fetx7t3TFi2jNGvv19',
    issuer_key_id: 0,
    credential_schema: 'TestSchemaV1',
    credential_hash: '0xff28df938225836a641fd7e3e2b0fc5b1d3f601ece678dea3d8e457018f9969c',
    valid_until_ms: 1893456000000,
    issuer_signature: '0x9a8b7c6d5e4f30291a2b3c4d5e6f7081920a3b4c5d6e7f8091a2b3c4d5e6f7081a2b3c4d5e6f7081920a3b4c5d6e7f8091a2b3c4d5e6f7081920a3b4c5d6e7f8091',
  },
  'dex.PlaceLimitOrder': {
    owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    market_id: '3v2p43BUhFjE9fwouSsgcaySL9ej',
    client_order_id: 1001,
    side: 'Bid',
    price_tick: 0,
    base_lots: 100,
    time_in_force: 'GoodTilCancel',
    self_trade_policy: 'CancelTaker',
    max_fills: 2,
    promoter: '3tamDhFSgAdAAFZP7pwoCpNAZzFH',
  },
  'dex.CancelOrder': {owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', market_id: '3v2p43BUhFjE9fwouSsgcaySL9ej', order_id: 1},
  'dex.CancelByClientOrderId': {owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', market_id: '3v2p43BUhFjE9fwouSsgcaySL9ej', client_order_id: 1001},
  'dex.BatchCancel': {owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', market_id: '3v2p43BUhFjE9fwouSsgcaySL9ej', order_ids: [1000]},
  'dex.SetMarketStatus': {authority: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', market_id: '3v2p43BUhFjE9fwouSsgcaySL9ej', status: 'Active'},
  'dex.MarketInfo': {market_id: '3v2p43BUhFjE9fwouSsgcaySL9ej'},
  'dex.OrderInfoView': {market_id: '3v2p43BUhFjE9fwouSsgcaySL9ej', order_id: 1},
  'dex.BestBidAsk': {market_id: '3v2p43BUhFjE9fwouSsgcaySL9ej'},
  'dex.OrderbookDepth': {market_id: '3v2p43BUhFjE9fwouSsgcaySL9ej', depth: 5},
  'dex.OrdersAtLevel': {market_id: '3v2p43BUhFjE9fwouSsgcaySL9ej', side: 'Bid', tick: 0, cursor_order_id: 0, limit: 10},
  'dex.VaultLiability': {market_id: '3v2p43BUhFjE9fwouSsgcaySL9ej', token: 'M11on1111111111111111111111'},

  'dex.CreateAmmPool': {
    authority: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    provider: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    market_id: '3v2p43BUhFjE9fwouSsgcaySL9ej',
    base_amount: 1000,
    quote_amount: 1000,
  },
  'dex.InitializeAmmPool': {
    authority: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    provider: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    market_id: '3v2p43BUhFjE9fwouSsgcaySL9ej',
    base_amount: 1000,
    quote_amount: 1000,
  },
  'dex.SetAmmStatus': {authority: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', market_id: '3v2p43BUhFjE9fwouSsgcaySL9ej', status: 'Active'},
  'dex.AddLiquidity': {
    owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    market_id: '3v2p43BUhFjE9fwouSsgcaySL9ej',
    base_max: 1000,
    quote_max: 1000,
    min_lp_shares: 1000,
  },
  'dex.RemoveLiquidity': {
    owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    market_id: '3v2p43BUhFjE9fwouSsgcaySL9ej',
    lp_shares: 1000,
    min_base_out: 1000,
    min_quote_out: 1000,
  },
  'dex.AmmPoolInfo': {market_id: '3v2p43BUhFjE9fwouSsgcaySL9ej'},
  'dex.AmmLpBalance': {market_id: '3v2p43BUhFjE9fwouSsgcaySL9ej', owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'dex.SwapExactIn': {
    owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    market_id: '3v2p43BUhFjE9fwouSsgcaySL9ej',
    input_token: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    amount_in: 1000,
    min_amount_out: 1000,
    worst_tick: 3,
    max_book_makers: 2,
    max_amm_segments: 2,
    promoter: '3tamDhFSgAdAAFZP7pwoCpNAZzFH',
  },
  'dex.AmmSwapEnabled': {market_id: '3v2p43BUhFjE9fwouSsgcaySL9ej'},
  // ==================== validator 模块（app_id=7，18 个方法：11 entry + 7 view）====================
  'validator.RecordValidatorActivity': {},
  'validator.BootstrapValidatorRules': {minimum_self_stake: 1000},
  'validator.FreezeValidatorEpoch': {start_slot: 1000},
  'validator.JoinValidator': {owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', validator: '0x4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e'},
  'validator.ExitValidator': {owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', validator: '0x4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e'},
  'validator.TopUpSelfStake': {owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', validator: '0x4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e', amount: 1000},
  'validator.RequestPoolRewardConfig': {
    owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    validator: '0x4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e',
    config: { commission_rate_bps: 100, commission_recipient: '2T2u6f4znq3ps3XvBPQYUtNH4DKx' },
  },
  'validator.ClaimPoolCommission': {owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', validator: '0x4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e'},
  'validator.SweepPoolResidual': {owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', validator: '0x4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e'},
  'validator.RegisterValidator': {
    owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    consensus_account: '0x7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b',
    consensus_pubkey: '0x0d5c7fd5c67c2e20c43d1fbebe52e3cb92c2c1cc8f3b3eff13ee1ee126b2c699',
    bls_pubkey: '0xedd27cce7f53b5513c11cf326c41713807465b68d8c9935be6d3e1b75a3ac674',
    bls_proof: '0xa3f10b5c9e27d84f1a6b3c8e5d2f7049b6a1c3e8d5f2047a9c6b1e3d8f50a247c9e1b4d6f8a3c5e7b9d1f3a5c7e9b1d3f5',
    ed25519_pubkey: '0x45b91b018a92e84093c49ba2758680643250911b5a0a1a2f42fc9c903412eebd',
    self_stake: 1000,
    commission_rate_bps: 100,
  },
  'validator.SettleValidatorEpoch': {},
  'validator.ValidatorMemberships': {},
  'validator.CurrentValidatorPools': {},
  'validator.ValidatorProfile': {validator: '0x4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e'},
  'validator.ValidatorForOwner': {owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'validator.ValidatorSelfStake': {validator: '0x4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e', target_epoch: 0},
  'validator.RegisteredValidators': {},
  'validator.ValidatorProposalActivity': {epoch: 1000},
  // ==================== keyless 模块（app_id=8，23 个方法：12 entry + 11 view）====================
  'keyless.BootstrapKeyless': {},
  'keyless.InstallZkCircuit': {
    circuit_id: 3,
    verifying_key: '0xe7d2272057ae0f490a291c5d93959bc0a00a09817af66ca25e4ceafb558c7b99',
    constraint_hash: '0x07a8a3a94a1e1fad7129d64bd340bcc14b32c7a6ade38ae903459ae3310a8c09',
    max_public_inputs: 2,
    supported_algs: ['ES256'],
    authentication_enabled: true,
  },
  'keyless.UpdateJwkReport': {
    provider_id: '0x26f5416a8b0fc9b04792c35e2f370f2b41b14523d13caaf8b3d4324dff947561',
    jwks: ['{"kty":"EC","crv":"P-256"}'],
  },
  'keyless.UpdateVersionedJwkReport': {
    provider_id: '0x26f5416a8b0fc9b04792c35e2f370f2b41b14523d13caaf8b3d4324dff947561',
    issuer: '2MKpJ2Zzi8Fetx7t3TFi2jNGvv19',
    report_version: 1,
    jwks: ['{"kty":"EC","crv":"P-256"}'],
  },
  'keyless.PruneInactiveJwkReports': {},
  'keyless.Authenticate': {auth: null},
  'keyless.Bind': {auth: null, owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'keyless.Unbind': {keyless_addr: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA', owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'keyless.RevokeSession': {
    session_id: '0x4bd3f199091e8bb891c8e5ee702be5c6a2d4b9e27b0b2fd84cca3a9d38dd90a3',
    owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
  },
  'keyless.RegisterAudience': {
    provider_id: '0x26f5416a8b0fc9b04792c35e2f370f2b41b14523d13caaf8b3d4324dff947561',
    audience: 'audience-value',
    registrant: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
  },
  'keyless.CreateStaticProvider': {
    display_name: 'Test Keyless Provider',
    issuer: '2MKpJ2Zzi8Fetx7t3TFi2jNGvv19',
    salt: '0x63479ad69a090b258277ec8fba6f99419a2ffb248981510657c944ccd1148e97',
    keys: [{ kid: 'kid-value', algorithm: 'Rs256', material: { variant: 'Rsa', value: { modulus: '0x6aa905bf176b6d2a989a835f4c11c2a61bd8c35268258f17f169ee0755fdc628', exponent: '0x27189634949e0591dd2decdf4607680f6eb3f30992949230ac110e9fff61a1f8' } } }],
    owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
  },
  'keyless.UpdateStaticProviderKeys': {
    provider_id: '0x26f5416a8b0fc9b04792c35e2f370f2b41b14523d13caaf8b3d4324dff947561',
    keys: [{ kid: 'kid-value', algorithm: 'Rs256', material: { variant: 'Rsa', value: { modulus: '0x6aa905bf176b6d2a989a835f4c11c2a61bd8c35268258f17f169ee0755fdc628', exponent: '0x27189634949e0591dd2decdf4607680f6eb3f30992949230ac110e9fff61a1f8' } } }],
    invalidate_sessions: true,
    owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
  },
  'keyless.GetSessions': {owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'keyless.GetBinding': {keyless_addr: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA'},
  'keyless.ListProviders': {},
  'keyless.GetProvider': {provider_id: '0x26f5416a8b0fc9b04792c35e2f370f2b41b14523d13caaf8b3d4324dff947561'},
  'keyless.GetProviderStatus': {provider_id: '0x26f5416a8b0fc9b04792c35e2f370f2b41b14523d13caaf8b3d4324dff947561'},
  'keyless.GetJwkReport': {
    validator: '0x4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e',
    provider_id: '0x26f5416a8b0fc9b04792c35e2f370f2b41b14523d13caaf8b3d4324dff947561',
  },
  'keyless.GetVersionedJwkReport': {
    validator: '0x4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e',
    provider_id: '0x26f5416a8b0fc9b04792c35e2f370f2b41b14523d13caaf8b3d4324dff947561',
  },
  'keyless.GetSelectedJwk': {
    provider_id: '0x26f5416a8b0fc9b04792c35e2f370f2b41b14523d13caaf8b3d4324dff947561',
    issuer: '2MKpJ2Zzi8Fetx7t3TFi2jNGvv19',
    kid: 'test-kid-1',
    algorithm: 'ES256',
  },
  'keyless.GetAudience': {
    provider_id: '0x26f5416a8b0fc9b04792c35e2f370f2b41b14523d13caaf8b3d4324dff947561',
    audience: 'audience-value',
  },
  'keyless.GetParams': {},
  'keyless.IsKeylessAccount': {owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  // ==================== lucky_box 模块（app_id=9，6 个方法：4 entry + 2 view）====================
  'lucky_box.CreateEqual': {
    creator: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    box_id: 1,
    token: 'M11on1111111111111111111111',
    total_amount: 1000000000,
    claim_count: 10,
    rules: null,
  },
  'lucky_box.CreateLucky': {
    creator: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    box_id: 1,
    token: 'M11on1111111111111111111111',
    total_amount: 1000000000,
    claim_count: 10,
    rules: null,
  },
  'lucky_box.Claim': {claimant: 'gKzpjpfWVvwgDs26DTCFFA9eRxb', box_id: 1},
  'lucky_box.Refund': {box_id: 1},
  'lucky_box.BoxView': {box_id: 1},
  'lucky_box.AssetPool': {box_id: 1},
  // ==================== social 模块（app_id=10，46 个方法：32 entry + 14 view）====================
  'social.Follow': {follower: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', target: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'social.Unfollow': {follower: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', target: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'social.CreateFollowSponsor': {owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', amount: 1000000000},
  'social.CloseFollowSponsor': {owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', sponsor: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'social.FollowSponsored': {
    follower: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    target: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    sponsor: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
  },
  'social.IsFollowing': {follower: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', target: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'social.FollowSponsorAddress': {target: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'social.FollowSponsor': {sponsor: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'social.UpsertSocialProfile': {subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA', uri: 'uri-value'},
  'social.RegisterSourceApp': {owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'social.AddSourceAppPublisher': {owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', source_app_id: 3, publisher: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'social.RemoveSourceAppPublisher': {owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', source_app_id: 3, publisher: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'social.TransferSourceAppOwner': {owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', source_app_id: 3, new_owner: '48A2Th5n4LoQ5LuwzxF7T27VYDZU'},
  'social.DeactivateSourceApp': {owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', source_app_id: 3},
  'social.ReactivateSourceApp': {owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', source_app_id: 3},
  'social.UpsertReference': {
    publisher: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    source_app_id: 3,
    object_type: 'Profile',
    object_id: 'object-id-value',
    subject: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    content_hash: '0x1234567890abcdef1234567890abcdef1234567890abcdef1234567890abcdef',
    uri: 'uri-value',
  },
  'social.RetireReference': {
    publisher: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    source_app_id: 3,
    object_type: 'Profile',
    object_id: 'object-id-value',
  },
  'social.CreateCommunity': {creator: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', join_mode: 'Open', uri: 'uri-value'},
  'social.UpdateCommunityUri': {owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', community_id: 3, uri: 'uri-value'},
  'social.SetCommunityJoinMode': {owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', community_id: 3, join_mode: 'Open'},
  'social.TransferCommunityOwner': {owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', community_id: 3, new_owner: '48A2Th5n4LoQ5LuwzxF7T27VYDZU'},
  'social.DeactivateCommunity': {owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', community_id: 3},
  'social.DissolveCommunity': {owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', community_id: 3},
  'social.AddCommunityMember': {admin: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', community_id: 3, member: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'social.GrantCommunityAdmin': {owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', community_id: 3, admin: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'social.RevokeCommunityAdmin': {owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', community_id: 3, admin: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'social.JoinCommunity': {member: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', community_id: 3},
  'social.RequestJoinCommunity': {member: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', community_id: 3},
  'social.CancelJoinRequest': {member: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', community_id: 3},
  'social.ApproveJoinRequest': {admin: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', community_id: 3, member: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'social.RejectJoinRequest': {admin: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', community_id: 3, member: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'social.LeaveCommunity': {member: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', community_id: 3},
  'social.RemoveCommunityMember': {admin: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', community_id: 3, member: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'social.CreateHongbao': {
    creator: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    community_id: 3,
    token: 'M11on1111111111111111111111',
    total_amount: 1000000000,
    claim_count: 10,
    allocation: 'Equal',
    expires_at_ms: 1893456000000,
    message: 'message-value',
  },
  'social.ClaimHongbao': {claimant: 'gKzpjpfWVvwgDs26DTCFFA9eRxb', hongbao_id: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'social.SocialProfile': {subject: 'RqcF3s4kzLQ4cJGWhsMxbJa1xMA'},
  'social.SourceApp': {source_app_id: 3},
  'social.IsSourceAppPublisher': {source_app_id: 3, publisher: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'social.GetReference': {source_app_id: 3, object_type: 'Profile', object_id: 'object-id-value'},
  'social.Community': {community_id: 3},
  'social.IsCommunityDissolved': {community_id: 3},
  'social.IsCommunityAdmin': {community_id: 3, admin: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'social.JoinRequest': {community_id: 3, member: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'social.CommunityMembership': {community_id: 3, member: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  'social.CanClaimCommunityHongbao': {hongbao_id: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', claimant: 'gKzpjpfWVvwgDs26DTCFFA9eRxb'},
  'social.HongbaoCommunity': {hongbao_id: '2T2u6f4znq3ps3XvBPQYUtNH4DKx'},
  // ==================== commission 模块（app_id=12，17 个方法：9 entry + 8 view）====================

  'commission.ClaimMerchant': {order_id: '2MKpJ2Zzi8Fetx7t3TFi2jNGvv19'},
  'commission.ClaimPromoter': {order_id: '2MKpJ2Zzi8Fetx7t3TFi2jNGvv19'},
  'commission.CollectionOrder': {order_id: '2MKpJ2Zzi8Fetx7t3TFi2jNGvv19'},
  'commission.CollectionOrderId': {collection_address: '2MKpJ2Zzi8Fetx7t3TFi2jNGvv19', order_key: '0xabababababababababababababababababababababababab'},
  'commission.CollectionScheme': {scheme_id: 1},
  'commission.CreateCollection': {
    owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    rules: {
      asset: 'M11on1111111111111111111111',
      merchant_recipient: '3tamDhFSgAdAAFZP7pwoCpNAZzFH',
      promoter: '48A2Th5n4LoQ5LuwzxF7T27VYDZU',
      commission_bps: 100,
      refund_mode: 1,
      refund_window_ms: 86400000,
      settlement_delay_ms: 3600000,
      refund_authority: '3tamDhFSgAdAAFZP7pwoCpNAZzFH',
      max_order_validity_secs: 604800,
      min_amount: 1000000,
      fixed_amount: 0,
    },
  },
  'commission.DestroyCollection': {owner_signer: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', scheme_id: 1},
  'commission.Order': {order_id: '2MKpJ2Zzi8Fetx7t3TFi2jNGvv19'},
  'commission.OrderId': {source: {app: 1, owner: '3tamDhFSgAdAAFZP7pwoCpNAZzFH'}, order_key: '0xabababababababababababababababababababababababab'},
  'commission.OrderOverview': {order_id: '2MKpJ2Zzi8Fetx7t3TFi2jNGvv19'},
  'commission.PayCollection': {
    payer: '2T2u6f4znq3ps3XvBPQYUtNH4DKx',
    collection_address: '2MKpJ2Zzi8Fetx7t3TFi2jNGvv19',
    order_key: '0xabababababababababababababababababababababababab',
    amount: 1000000000,
  },
  'commission.QuoteCommission': {amount: 1000000000, bps: 100},
  'commission.RefundOrder': {
    authority: '3tamDhFSgAdAAFZP7pwoCpNAZzFH',
    order_id: '2MKpJ2Zzi8Fetx7t3TFi2jNGvv19',
    refund_key: '0xcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcd',
    target_refunded: 1000000000,
  },
  'commission.RefundReceipt': {order_id: '2MKpJ2Zzi8Fetx7t3TFi2jNGvv19', refund_key: '0xcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcd'},
  'commission.RunCollectionTask': {order_id: '2MKpJ2Zzi8Fetx7t3TFi2jNGvv19', gas_address: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', step: 0},
  'commission.SettleOrder': {order_id: '2MKpJ2Zzi8Fetx7t3TFi2jNGvv19'},
  'commission.StopCollection': {owner_signer: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', scheme_id: 1},
  // ==================== funds 模块（app_id=11，5 个方法：1 entry + 4 view）====================

  'funds.ApplicationRewardBudget': {epoch: 1000},
  'funds.ClaimOperatorReward': {owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', asset: 'M11on1111111111111111111111'},
  'funds.OperatorReward': {owner: '2T2u6f4znq3ps3XvBPQYUtNH4DKx', asset: 'M11on1111111111111111111111'},
  'funds.RewardReserve': {asset: 'M11on1111111111111111111111'},
  'funds.StandardFeeSplit': {
    app: 1,
    asset: 'M11on1111111111111111111111',
    total: 1000000,
    policy: {foundation_bps: 4000, staking_bps: 4000, promotion_bps: 2000},
    promoted: true,
  },
};

// IDL Entry 方法支付配置映射表：键为 appName.MethodName
// paymentMode: 测试用例使用的支付模式；payerRole: 付款角色提示；signerHint: 多签名场景提示
var IDL_EXAMPLE_PAYMENT = {
  // token 模块（35 entry）
  'token.Create': {paymentMode: 'unified_payer_all', payerRole: 'token'},
  'token.AbandonOwner': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'token.TransferOwner': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'token.AbandonFreezer': {paymentMode: 'unified_payer_all', payerRole: 'freezer'},
  'token.TransferFreezer': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'token.Mint': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'token.MintBatch': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'token.Burn': {paymentMode: 'unified_payer_all', payerRole: 'holder'},
  'token.Transfer': {paymentMode: 'unified_payer_all', payerRole: 'from'},
  'token.TransferBatch': {paymentMode: 'unified_payer_all', payerRole: 'from'},
  'token.Freeze': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'token.Unfreeze': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'token.Approve': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'token.Revoke': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'token.TransferFrom': {paymentMode: 'unified_payer_all', payerRole: 'spender'},
  'token.SetIcon': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'token.SetUri': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'token.CreateWithCompliance': {paymentMode: 'unified_payer_all', payerRole: 'token'},
  'token.SetComplianceMode': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'token.AddComplianceRequirement': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'token.RemoveComplianceRequirement': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'token.ClearComplianceRequirements': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'token.DiscloseTokenVcAttestation': {paymentMode: 'unified_payer_all', payerRole: 'issuer'},
  'token.ClaimFaucet': {paymentMode: 'unified_payer_all', payerRole: 'claimer'},
  'token.CreateEqualHongbao': {paymentMode: 'unified_payer_all', payerRole: 'creator'},
  'token.CreateLuckyHongbao': {paymentMode: 'unified_payer_all', payerRole: 'creator'},
  'token.CreateCredentialHongbao': {paymentMode: 'unified_payer_all', payerRole: 'creator'},
  'token.CreateSftHongbao': {paymentMode: 'unified_payer_all', payerRole: 'creator'},
  'token.ClaimHongbao': {paymentMode: 'unified_payer_all', payerRole: 'claimant'},
  'token.RefundHongbao': {paymentMode: 'unified_payer_all'},
  'token.RunHongbaoCleanup': {paymentMode: 'unified_payer_all'},
  'token.CreateVesting': {paymentMode: 'unified_payer_all', payerRole: 'creator'},
  'token.ClaimVesting': {paymentMode: 'unified_payer_all', payerRole: 'claimant'},
  'token.RunHongbaoRefund': {paymentMode: 'unified_payer_all'},
  'token.ScheduleHongbaoRefund': {paymentMode: 'unified_payer_all'},
  // account 模块（13 entry）
  'account.Create': { paymentMode: 'unified_payer_all', payerRole: 'owner' },
  'account.EnsureAccount': { paymentMode: 'unified_payer_all', payerRole: 'owner' },
  'account.CreateMultisig': { paymentMode: 'unified_payer_all', payerRole: 'owner' },
  'account.AddSigner': { paymentMode: 'split', payerRole: 'owner（多签账户地址）' },
  'account.AddSigners': { paymentMode: 'split', payerRole: 'owner（多签账户地址）' },
  'account.RemoveSigner': { paymentMode: 'split', payerRole: 'owner（多签账户地址）' },
  'account.SetThreshold': { paymentMode: 'split', payerRole: 'owner（多签账户地址）' },
  'account.SetSignerWeight': { paymentMode: 'split', payerRole: 'owner（多签账户地址）' },
  'account.VoteInit': { paymentMode: 'split', payerRole: 'owner（多签账户地址）' },
  'account.Vote': { paymentMode: 'split', payerRole: 'owner（多签账户地址）' },

  'account.AddSignerByAddress': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'account.AddSignersByAddress': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'account.SweepExpiredVotes': {paymentMode: 'unified_payer_all'},
  // demo 模块（19 entry）
  'demo.OpenOrder': { paymentMode: 'unified_payer_all', payerRole: 'operator' },
  'demo.PayOrder': { paymentMode: 'unified_payer_all', payerRole: 'payer' },
  'demo.SettleOrder': { paymentMode: 'unified_payer_all', payerRole: 'operator' },
  'demo.OpenGasSponsorPool': { paymentMode: 'unified_payer_all', payerRole: 'pool' },
  'demo.ClaimSponsoredScore': { paymentMode: 'unified_payer_all', payerRole: 'claimer' },
  'demo.InitPool': { paymentMode: 'unified_payer_all', payerRole: 'pool' },
  'demo.InitDex': { paymentMode: 'unified_payer_all', payerRole: 'dex' },
  'demo.SetLabel': { paymentMode: 'unified_payer_all', payerRole: 'pool' },
  'demo.BatchCredit': { paymentMode: 'unified_payer_all', payerRole: 'pool' },
  'demo.SetTierCap': { paymentMode: 'unified_payer_all', payerRole: 'pool' },

  'demo.SetScore': {paymentMode: 'unified_payer_all', payerRole: 'pool'},
  'demo.RejectOrderInbound': {paymentMode: 'unified_payer_all', payerRole: 'operator'},
  'demo.ForwardOrderInbound': {paymentMode: 'unified_payer_all', payerRole: 'operator'},
  'demo.SplitOrderInbound': {paymentMode: 'unified_payer_all', payerRole: 'operator'},
  'demo.DrawU64': {paymentMode: 'unified_payer_all', payerRole: 'caller'},
  'demo.DrawBytes32': {paymentMode: 'unified_payer_all', payerRole: 'caller'},
  'demo.DrawRange': {paymentMode: 'unified_payer_all', payerRole: 'caller'},
  'demo.ScheduleWake': {paymentMode: 'unified_payer_all', payerRole: 'caller'},
  'demo.RunScheduledWake': {paymentMode: 'unified_payer_all'},
  // identity 模块（19 entry）
  'identity.Create': { paymentMode: 'unified_payer_all', payerRole: 'subject' },
  'identity.CreateWithAlias': { paymentMode: 'unified_payer_all', payerRole: 'subject' },
  'identity.AddKey': { paymentMode: 'unified_payer_all', payerRole: 'subject' },
  'identity.UpdateKey': { paymentMode: 'unified_payer_all', payerRole: 'subject' },
  'identity.RemoveKey': { paymentMode: 'unified_payer_all', payerRole: 'subject' },
  'identity.AddService': { paymentMode: 'unified_payer_all', payerRole: 'subject' },
  'identity.UpdateService': { paymentMode: 'unified_payer_all', payerRole: 'subject' },
  'identity.RemoveService': { paymentMode: 'unified_payer_all', payerRole: 'subject' },
  'identity.SetAvatarUri': { paymentMode: 'unified_payer_all', payerRole: 'subject' },
  'identity.Deactivate': { paymentMode: 'unified_payer_all', payerRole: 'subject' },
  'identity.SetAlias': { paymentMode: 'unified_payer_all', payerRole: 'subject' },
  'identity.RegisterOrganization': { paymentMode: 'unified_payer_all', payerRole: 'subject' },
  'identity.UpdateOrganizationCapabilities': { paymentMode: 'unified_payer_all', payerRole: 'subject' },
  'identity.DeactivateOrganization': { paymentMode: 'unified_payer_all', payerRole: 'subject' },
  'identity.DiscloseVcAttestation': { paymentMode: 'unified_payer_all', payerRole: 'subject' },
  'identity.RemoveVcDisclosure': { paymentMode: 'unified_payer_all', payerRole: 'subject' },
  'identity.RevokeVcAttestation': { paymentMode: 'unified_payer_all', payerRole: 'issuer' },
  'identity.FreezeVcAttestation': { paymentMode: 'unified_payer_all', payerRole: 'issuer' },
  'identity.UnfreezeVcAttestation': { paymentMode: 'unified_payer_all', payerRole: 'issuer' },


  // sftoken 模块（28 entry）
  'sftoken.CreateSft': {paymentMode: 'unified_payer_all', payerRole: 'sft'},
  'sftoken.CreateSlot': {paymentMode: 'unified_payer_all', payerRole: 'creator'},
  'sftoken.TransferOwner': {paymentMode: 'unified_payer_all', payerRole: 'current_owner'},
  'sftoken.SetCoverUrl': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'sftoken.SetUri': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'sftoken.TransferMintAuthority': {paymentMode: 'unified_payer_all', payerRole: 'current'},
  'sftoken.TransferUpdateAuthor': {paymentMode: 'unified_payer_all', payerRole: 'current'},
  'sftoken.TransferFreezeAuthority': {paymentMode: 'unified_payer_all', payerRole: 'current'},
  'sftoken.TransferRoyaltyRecipient': {paymentMode: 'unified_payer_all', payerRole: 'current'},
  'sftoken.SetSlotTransferable': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'sftoken.SetSlotAttribute': {paymentMode: 'unified_payer_all', payerRole: 'author'},
  'sftoken.SetSlotCoverUrl': {paymentMode: 'unified_payer_all', payerRole: 'author'},
  'sftoken.SetSlotUri': {paymentMode: 'unified_payer_all', payerRole: 'author'},
  'sftoken.Mint': {paymentMode: 'unified_payer_all', payerRole: 'minter'},
  'sftoken.Burn': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'sftoken.Freeze': {paymentMode: 'unified_payer_all', payerRole: 'freezer'},
  'sftoken.Unfreeze': {paymentMode: 'unified_payer_all', payerRole: 'freezer'},
  'sftoken.SetTokenAttribute': {paymentMode: 'unified_payer_all', payerRole: 'author'},
  'sftoken.SetTokenCoverUrl': {paymentMode: 'unified_payer_all', payerRole: 'author'},
  'sftoken.SetTokenUri': {paymentMode: 'unified_payer_all', payerRole: 'author'},
  'sftoken.Approve': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'sftoken.RevokeApproval': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'sftoken.Split': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'sftoken.Merge': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'sftoken.Transfer': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'sftoken.TransferFrom': {paymentMode: 'unified_payer_all', payerRole: 'spender'},
  'sftoken.BackfillTotalBalance': {paymentMode: 'unified_payer_all'},
  'sftoken.BackfillTotalSupply': {paymentMode: 'unified_payer_all'},
  // staking 模块（16 entry）
  'staking.CreatePool': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'staking.PausePool': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'staking.ResumePool': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'staking.ClosePool': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'staking.SweepPoolResidual': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'staking.StakeIntoPool': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'staking.CancelPendingStake': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'staking.RequestUnstake': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'staking.CancelUnstake': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'staking.ClaimPrincipal': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'staking.ClaimRewards': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'staking.AccruePoolReward': {paymentMode: 'unified_payer_all', payerRole: 'funder'},
  'staking.ClaimCommission': {paymentMode: 'unified_payer_all', payerRole: 'recipient'},
  'staking.ClaimPoolCommission': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'staking.RequestPoolRewardConfig': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'staking.ClaimAssetRewards': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  // system 模块（11 entry）
  'system.Noop': {paymentMode: 'unified_payer_all'},
  'system.BootstrapEpochClock': {paymentMode: 'unified_payer_all'},
  'system.BootstrapValidatorSetConfig': {paymentMode: 'unified_payer_all'},
  'system.BootstrapRegisteredValidatorSet': {paymentMode: 'unified_payer_all'},
  'system.CommitBlockSeed': {paymentMode: 'unified_payer_all'},

  'system.BootstrapChainParams': {paymentMode: 'unified_payer_all'},
  'system.Propose': {paymentMode: 'unified_payer_all'},
  'system.ProposeParams': {paymentMode: 'unified_payer_all'},
  'system.Vote': {paymentMode: 'unified_payer_all'},
  'system.Cancel': {paymentMode: 'unified_payer_all'},
  'system.CloseVote': {paymentMode: 'unified_payer_all'},
  // dex 模块（14 entry）
  'dex.CreateMarket': {paymentMode: 'unified_payer_all', payerRole: 'authority'},
  'dex.InitializeMarketDid': {paymentMode: 'unified_payer_all', payerRole: 'authority'},
  'dex.DiscloseMarketVcAttestation': {paymentMode: 'unified_payer_all', payerRole: 'authority'},
  'dex.PlaceLimitOrder': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'dex.CancelOrder': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'dex.CancelByClientOrderId': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'dex.BatchCancel': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'dex.SetMarketStatus': {paymentMode: 'unified_payer_all', payerRole: 'authority'},

  'dex.CreateAmmPool': {
    paymentMode: 'multi_signer',
    payerRole: 'authority',
    signerHint: '该方法需 authority + provider 多签，使用 multi_signer 模式通过 /api/simulate 或 /api/write 调用',
  },
  'dex.InitializeAmmPool': {
    paymentMode: 'multi_signer',
    payerRole: 'authority',
    signerHint: '该方法需 authority + provider 多签，使用 multi_signer 模式通过 /api/simulate 或 /api/write 调用',
  },
  'dex.SetAmmStatus': {paymentMode: 'unified_payer_all', payerRole: 'authority'},
  'dex.AddLiquidity': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'dex.RemoveLiquidity': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'dex.SwapExactIn': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  // validator 模块（11 entry）
  'validator.RecordValidatorActivity': {paymentMode: 'unified_payer_all'},
  'validator.BootstrapValidatorRules': {paymentMode: 'unified_payer_all'},
  'validator.FreezeValidatorEpoch': {paymentMode: 'unified_payer_all'},
  'validator.JoinValidator': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'validator.ExitValidator': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'validator.TopUpSelfStake': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'validator.RequestPoolRewardConfig': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'validator.ClaimPoolCommission': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'validator.SweepPoolResidual': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'validator.RegisterValidator': {
    paymentMode: 'multi_signer',
    payerRole: 'owner',
    signerHint: '该方法需 owner + consensus_account 双签名，使用 multi_signer 模式通过 /api/simulate 或 /api/write 调用',
  },
  'validator.SettleValidatorEpoch': {paymentMode: 'unified_payer_all'},
  // keyless 模块（12 entry）
  'keyless.BootstrapKeyless': {paymentMode: 'unified_payer_all'},
  'keyless.InstallZkCircuit': {paymentMode: 'unified_payer_all'},
  'keyless.UpdateJwkReport': {paymentMode: 'unified_payer_all'},
  'keyless.UpdateVersionedJwkReport': {paymentMode: 'unified_payer_all'},
  'keyless.PruneInactiveJwkReports': {paymentMode: 'unified_payer_all'},
  'keyless.Authenticate': {paymentMode: 'unified_payer_all'},
  'keyless.Bind': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'keyless.Unbind': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'keyless.RevokeSession': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'keyless.RegisterAudience': {paymentMode: 'unified_payer_all', payerRole: 'registrant'},
  'keyless.CreateStaticProvider': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'keyless.UpdateStaticProviderKeys': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  // lucky_box 模块（4 entry）
  'lucky_box.CreateEqual': {paymentMode: 'unified_payer_all', payerRole: 'creator'},
  'lucky_box.CreateLucky': {paymentMode: 'unified_payer_all', payerRole: 'creator'},
  'lucky_box.Claim': {paymentMode: 'unified_payer_all', payerRole: 'claimant'},
  'lucky_box.Refund': {paymentMode: 'unified_payer_all'},
  // social 模块（32 entry）
  'social.Follow': {paymentMode: 'unified_payer_all', payerRole: 'follower'},
  'social.Unfollow': {paymentMode: 'unified_payer_all', payerRole: 'follower'},
  'social.CreateFollowSponsor': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'social.CloseFollowSponsor': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'social.FollowSponsored': {paymentMode: 'unified_payer_all', payerRole: 'follower'},
  'social.UpsertSocialProfile': {paymentMode: 'unified_payer_all', payerRole: 'subject'},
  'social.RegisterSourceApp': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'social.AddSourceAppPublisher': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'social.RemoveSourceAppPublisher': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'social.TransferSourceAppOwner': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'social.DeactivateSourceApp': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'social.ReactivateSourceApp': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'social.UpsertReference': {paymentMode: 'unified_payer_all', payerRole: 'publisher'},
  'social.RetireReference': {paymentMode: 'unified_payer_all', payerRole: 'publisher'},
  'social.CreateCommunity': {paymentMode: 'unified_payer_all', payerRole: 'creator'},
  'social.UpdateCommunityUri': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'social.SetCommunityJoinMode': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'social.TransferCommunityOwner': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'social.DeactivateCommunity': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'social.DissolveCommunity': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'social.AddCommunityMember': {paymentMode: 'unified_payer_all', payerRole: 'admin'},
  'social.GrantCommunityAdmin': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'social.RevokeCommunityAdmin': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'social.JoinCommunity': {paymentMode: 'unified_payer_all', payerRole: 'member'},
  'social.RequestJoinCommunity': {paymentMode: 'unified_payer_all', payerRole: 'member'},
  'social.CancelJoinRequest': {paymentMode: 'unified_payer_all', payerRole: 'member'},
  'social.ApproveJoinRequest': {paymentMode: 'unified_payer_all', payerRole: 'admin'},
  'social.RejectJoinRequest': {paymentMode: 'unified_payer_all', payerRole: 'admin'},
  'social.LeaveCommunity': {paymentMode: 'unified_payer_all', payerRole: 'member'},
  'social.RemoveCommunityMember': {paymentMode: 'unified_payer_all', payerRole: 'admin'},
  'social.CreateHongbao': {paymentMode: 'unified_payer_all', payerRole: 'creator'},
  'social.ClaimHongbao': {paymentMode: 'unified_payer_all', payerRole: 'claimant'},
  // commission 模块（9 entry）

  'commission.ClaimMerchant': {paymentMode: 'unified_payer_all'},
  'commission.ClaimPromoter': {paymentMode: 'unified_payer_all'},
  'commission.CreateCollection': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
  'commission.DestroyCollection': {paymentMode: 'unified_payer_all', payerRole: 'owner_signer'},
  'commission.PayCollection': {paymentMode: 'unified_payer_all', payerRole: 'payer'},
  'commission.RefundOrder': {paymentMode: 'unified_payer_all', payerRole: 'authority'},
  'commission.RunCollectionTask': {paymentMode: 'unified_payer_all'},
  'commission.SettleOrder': {paymentMode: 'unified_payer_all'},
  'commission.StopCollection': {paymentMode: 'unified_payer_all', payerRole: 'owner_signer'},
  // funds 模块（1 entry）

  'funds.ClaimOperatorReward': {paymentMode: 'unified_payer_all', payerRole: 'owner'},
};

function idlIsScalarType(typeStr) {
  return Object.prototype.hasOwnProperty.call(IDL_SCALAR_TYPES, typeStr);
}

// 根据加载的元数据构建类型/常量/错误缓存，供表单渲染与默认值填充使用。
function buildIDLCaches(apps) {
  state.idlTypes = {};
  state.idlConstants = {};
  state.idlErrors = {};
  apps.forEach(function (app) {
    var typeMap = new Map();
    (app.types || []).forEach(function (t) { typeMap.set(t.name, t); });
    state.idlTypes[app.name] = typeMap;

    var constMap = new Map();
    (app.constants || []).forEach(function (c) {
      // 解析常量值：字符串值去除首尾引号，数字/布尔保持原类型
      var v = c.value;
      if (typeof v === 'string') {
        var s = v.trim();
        if ((s[0] === '"' && s[s.length - 1] === '"') || (s[0] === "'" && s[s.length - 1] === "'")) {
          v = s.slice(1, -1);
        }
      }
      constMap.set(c.name, v);
    });
    state.idlConstants[app.name] = constMap;

    var errMap = new Map();
    (app.errors || []).forEach(function (e) { errMap.set(e.code, e); });
    state.idlErrors[app.name] = errMap;
  });
}

// 解析类型字符串，返回 { base, generic }。
// 如 "vec<Address>" -> { base: "vec", generic: "Address" }；"Address" -> { base: "Address", generic: "" }
function idlParseType(typeStr) {
  var s = (typeStr || '').trim();
  var lt = s.indexOf('<');
  if (lt > 0 && s[s.length - 1] === '>') {
    return { base: s.slice(0, lt), generic: s.slice(lt + 1, -1) };
  }
  return { base: s, generic: '' };
}

// 根据 app 名称查询类型定义（struct/enum），返回 typeDef 或 null。
function idlGetTypeDef(appName, typeName) {
  if (!appName || !typeName) return null;
  var map = state.idlTypes[appName];
  if (!map) return null;
  return map.get(typeName) || null;
}

async function loadIDLMetadata() {
  var tree = $('idlTree');
  tree.innerHTML = '';
  tree.appendChild(el('div', { class: 'empty-state small', text: '加载 IDL 元数据中...' }));
  try {
    var resp = await apiFetch('/api/idl/metadata');
    var data = await resp.json();
    var apps = data && data.data ? data.data : [];
    state.idlMetadata = apps;
    state.idlLoaded = true;
    // 默认全部折叠
    state.idlCollapsedApps = {};
    apps.forEach(function (a) { state.idlCollapsedApps[a.name] = true; });
    buildIDLCaches(apps);
    renderIDLAppList();
  } catch (err) {
    tree.innerHTML = '';
    tree.appendChild(el('div', { class: 'empty-state small', text: '加载失败: ' + (err.message || String(err)) }));
  }
}

function renderIDLAppList(filter) {
  var tree = $('idlTree');
  tree.innerHTML = '';
  var keyword = (filter || $('idlSearch').value || '').trim().toLowerCase();
  var totalCount = 0;
  var hasAny = false;

  state.idlMetadata.forEach(function (app) {
    var matched = app.instructions.filter(function (ix) {
      if (!keyword) return true;
      var hay = (app.name + ' ' + ix.name + ' ' + ix.handler + ' ' + ix.kind).toLowerCase();
      return hay.indexOf(keyword) >= 0;
    });
    if (matched.length === 0) return;
    hasAny = true;
    totalCount += matched.length;

    // 搜索时自动展开；否则按折叠状态
    var collapsed = !keyword && state.idlCollapsedApps[app.name];

    // 按 kind 分组：entry 在前，view 在后
    var entries = matched.filter(function (ix) { return ix.kind === 'entry'; });
    var views = matched.filter(function (ix) { return ix.kind === 'view'; });

    var gw = el('div', { class: 'endpoint-group idl-app-group' + (collapsed ? ' collapsed' : '') });
    var title = el('div', {
      class: 'group-title idl-app-title' + (collapsed ? '' : ' expanded'),
      text: app.name + ' (app_id=' + app.appId + ' · ' + matched.length + ')',
      onclick: function () { toggleIDLApp(app.name); },
    });
    gw.appendChild(title);

    if (!collapsed) {
      if (entries.length) {
        gw.appendChild(el('div', { class: 'idl-kind-label', text: 'entry (' + entries.length + ')' }));
        entries.forEach(function (ix) { gw.appendChild(buildIDLMethodItem(app, ix)); });
      }
      if (views.length) {
        gw.appendChild(el('div', { class: 'idl-kind-label', text: 'view (' + views.length + ')' }));
        views.forEach(function (ix) { gw.appendChild(buildIDLMethodItem(app, ix)); });
      }
    }
    tree.appendChild(gw);
  });

  if (!hasAny) {
    tree.appendChild(el('div', { class: 'empty-state small', text: '无匹配方法' }));
  }
  $('idlMethodCount').textContent = String(totalCount);
}

function toggleIDLApp(appName) {
  state.idlCollapsedApps[appName] = !state.idlCollapsedApps[appName];
  renderIDLAppList();
}

function buildIDLMethodItem(app, ix) {
  var isActive = state.currentIdlMethod &&
    state.currentIdlApp === app.name &&
    state.currentIdlMethod.name === ix.name;
  // 批量打包模式下显示该方法已被加入批次的次数（同一方法允许重复加入）
  var batchCount = 0;
  if (state.idlBatchMode) {
    batchCount = state.idlBatchItems.filter(function (it) {
      return it.appName === app.name && it.methodName === ix.name;
    }).length;
  }
  return el(
    'div',
    {
      class: 'endpoint-item idl-method-item' + (isActive ? ' active' : '') + (batchCount ? ' in-batch' : ''),
      'data-idlapp': app.name,
      'data-idlmethod': ix.name,
      onclick: function () { selectIDLMethod(app.name, ix.name); },
    },
    el('span', { class: 'idl-kind-badge ' + ix.kind, text: ix.kind }),
    (typeof savedBadgeFor === 'function' ? savedBadgeFor(app.name, ix.name) : null),
    el(
      'div',
      { class: 'endpoint-text' },
      el('span', { class: 'endpoint-name', text: ix.name }),
      el('span', { class: 'endpoint-desc', text: ix.handler + (ix.sponsor ? ' · sponsored' : '') })
    ),
    (batchCount ? el('span', { class: 'idl-batch-count', title: '已加入批次 ' + batchCount + ' 次（可重复添加）', text: '×' + batchCount }) : null)
  );
}

function selectIDLMethod(appName, methodName) {
  var app = state.idlMetadata.find(function (a) { return a.name === appName; });
  if (!app) return;
  var ix = app.instructions.find(function (i) { return i.name === methodName; });
  if (!ix) return;
  // 批量打包模式：点选方法即加入批次，不切换右侧单方法表单
  if (state.idlBatchMode) {
    addIDLBatchItem(appName, methodName);
    return;
  }
  state.currentIdlApp = appName;
  state.currentIdlMethod = ix;
  // 选中方法时自动展开对应 app
  state.idlCollapsedApps[appName] = false;
  renderIDLAppList();
  renderIDLHeader(app, ix);
  renderIDLForm(ix);
  if (window.innerWidth <= 768) $('idlSidebar').classList.remove('open');
}

function renderIDLHeader(app, ix) {
  var badge = $('idlKindBadge');
  badge.textContent = ix.kind;
  badge.className = 'method-badge idl-kind-badge ' + ix.kind;
  $('idlMethodTitle').textContent = ix.name;
  $('idlAppLabel').textContent = app.name;
  $('idlMethodPath').textContent = '::' + ix.name + (ix.returns ? ' → ' + ix.returns.type : '');
}


function renderIDLForm(ix) {
  var body = $('idlEditorBody');
  body.innerHTML = '';

  // 保存的指令区（saved-instructions.js 提供）：同一方法可挂多条指令
  if (typeof renderSavedSectionForIDL === 'function') renderSavedSectionForIDL(body, ix);

  // 中文备注区（来自 IDL 数据里的 description）
  if (ix.description) {
    var descSec = el('div', { class: 'param-section idl-doc-section' });
    descSec.appendChild(el('div', { class: 'param-section-title', text: '说明' }));
    descSec.appendChild(el('div', { class: 'idl-doc-desc', text: ix.description || '' }));
    body.appendChild(descSec);
  }

  // 方法说明区
  var infoSec = el('div', { class: 'param-section' });
  infoSec.appendChild(el('div', { class: 'param-section-title', text: '方法信息' }));
  var infoRows = [
    ['app', state.currentIdlApp],
    ['handler', ix.handler],
    ['kind', ix.kind],
    ['discriminator', String(ix.discriminator)],
  ];
  if (ix.returns) infoRows.push(['returns', ix.returns.type]);
  if (ix.sponsor) infoRows.push(['sponsor', 'true（gas 由赞助者代付）']);
  infoRows.forEach(function (r) {
    infoSec.appendChild(el('div', { class: 'idl-info-row' },
      el('span', { class: 'idl-info-key', text: r[0] }),
      el('span', { class: 'idl-info-val', text: r[1] })
    ));
  });
  body.appendChild(infoSec);

  // IDL 编码参数。后端 pd.NormalizeArgs / Encode 会校验完整 args，
  // 所以 signer / any_signer 也需要作为 args 提交。
  var inputArgs = ix.args.filter(function (a) {
    return a.role === 'input' || a.role === 'signer' || a.role === 'any_signer';
  });
  var signerArgs = ix.args.filter(function (a) { return a.role === 'signer' || a.role === 'any_signer'; });

  if (inputArgs.length) {
    var argSec = el('div', { class: 'param-section' });
    argSec.appendChild(el('div', { class: 'param-section-title', text: '参数 (args，含 signer 地址参数)' }));
    inputArgs.forEach(function (a) { argSec.appendChild(buildIDLArgInput(a, state.currentIdlApp, ix.name)); });
    body.appendChild(argSec);
  } else {
    body.appendChild(el('div', { class: 'param-section' },
      el('div', { class: 'param-section-title', text: '参数 (args)' }),
      el('div', { class: 'empty-state small', text: '该方法无 input 参数' })
    ));
  }

  // signer 参数提示（结合 signerLookups 展示签名者角色与参数映射）
  if (signerArgs.length) {
    var hintSec = el('div', { class: 'param-section' });
    hintSec.appendChild(el('div', { class: 'param-section-title', text: '签名者说明' }));
    signerArgs.forEach(function (a) {
      hintSec.appendChild(el('div', { class: 'idl-signer-hint' },
        el('span', { class: 'idl-arg-name', text: a.name }),
        el('span', { class: 'idl-arg-type', text: a.type }),
        el('span', { class: 'idl-signer-note', text: 'role=' + a.role + '，需要在 args 中传地址，同时在下方签名配置里提供对应签名' })
      ));
    });
    // 展示 signerLookups 的角色 -> 参数映射
    if (ix.signerLookups) {
      Object.keys(ix.signerLookups).forEach(function (role) {
        var lk = ix.signerLookups[role];
        hintSec.appendChild(el('div', { class: 'idl-signer-hint lookup' },
          el('span', { class: 'idl-signer-note', text: '签名者角色「' + role + '」→ 取参数「' + (lk.arg || '—') + '」(' + (lk.type || 'Address') + ')' + (lk.res ? '，资源 res=' + lk.res : '') })
        ));
      });
    }
    body.appendChild(hintSec);
  }

  // entry 方法：支付模式 + 执行模式
  if (ix.kind === 'entry') {
    body.appendChild(buildIDLPaymentSection());
  }

  // 默认执行模式
  state.idlExecMode = 'simulate';
}

// ==================== IDL 批量打包模式（多指令打包成单笔交易）====================

// 切换 IDL 面板模式：single | batch
function setIDLBatchMode(mode) {
  state.idlBatchMode = (mode === 'batch');
  $('idlModeSingle').classList.toggle('active', !state.idlBatchMode);
  $('idlModeBatch').classList.toggle('active', state.idlBatchMode);
  // 清空右侧响应区，避免残留上一次的结果
  var body = $('idlEditorBody');
  body.innerHTML = '';
  var badge = $('idlKindBadge');
  badge.textContent = state.idlBatchMode ? 'batch' : '—';
  badge.className = 'method-badge idl-kind-badge' + (state.idlBatchMode ? ' batch' : '');
  $('idlMethodTitle').textContent = state.idlBatchMode ? '批量打包（多指令）' : '请选择 IDL 方法';
  $('idlAppLabel').textContent = state.idlBatchMode ? 'multi' : 'app';
  $('idlMethodPath').textContent = state.idlBatchMode ? ':: 打包为单笔交易' : '::method';
  resetIDLResponseArea();
  if (state.idlBatchMode) {
    renderIDLBatchForm();
  } else if (state.currentIdlMethod) {
    renderIDLForm(state.currentIdlMethod);
  }
  refreshAllIDLBatchCountBadges();
}

// 就地刷新左侧某个方法的"已加入批次 N 次"角标。
// 注意：不能调用 renderIDLAppList() 整树重建，否则每加一条指令侧栏滚动位置都会丢。
function updateIDLBatchCountBadge(appName, methodName) {
  if (!appName || !methodName) return;
  var node = document.querySelector(
    '#idlTree .idl-method-item[data-idlapp="' + appName + '"][data-idlmethod="' + methodName + '"]'
  );
  if (!node) return;
  var old = node.querySelector('.idl-batch-count');
  var count = 0;
  if (state.idlBatchMode) {
    count = state.idlBatchItems.filter(function (it) {
      return it.appName === appName && it.methodName === methodName;
    }).length;
  }
  if (!count) {
    if (old) old.parentNode.removeChild(old);
    node.classList.remove('in-batch');
    return;
  }
  node.classList.add('in-batch');
  if (!old) {
    old = el('span', { class: 'idl-batch-count' });
    node.appendChild(old);
  }
  old.textContent = '×' + count;
  old.title = '已加入批次 ' + count + ' 次（可重复添加）';
}

// 全量就地刷新角标（进入/退出批量模式时用）
function refreshAllIDLBatchCountBadges() {
  var nodes = document.querySelectorAll('#idlTree .idl-method-item');
  for (var i = 0; i < nodes.length; i++) {
    updateIDLBatchCountBadge(nodes[i].getAttribute('data-idlapp'), nodes[i].getAttribute('data-idlmethod'));
  }
}

// 生成批次项 uid：同一个方法可以重复加入批次，靠 uid 区分卡片并承载各自的参数快照。
function nextIDLBatchUid() {
  state.idlBatchSeq = (state.idlBatchSeq || 0) + 1;
  return state.idlBatchSeq;
}

// 向批次追加一个方法（同一方法可重复加入，各卡片独立填参）
function addIDLBatchItem(appName, methodName) {
  state.idlBatchItems.push({
    appName: appName,
    methodName: methodName,
    uid: nextIDLBatchUid(),
  });
  renderIDLBatchForm(state.idlBatchItems.length - 1);
  updateIDLBatchCountBadge(appName, methodName); // 刷新"已加入 N 次"角标
  if (window.innerWidth <= 768) $('idlSidebar').classList.remove('open');
}

function removeIDLBatchItem(i) {
  var removed = state.idlBatchItems[i];
  state.idlBatchItems.splice(i, 1);
  renderIDLBatchForm();
  if (removed) updateIDLBatchCountBadge(removed.appName, removed.methodName);
}

function moveIDLBatchItem(i, dir) {
  var j = i + dir;
  if (j < 0 || j >= state.idlBatchItems.length) return;
  var t = state.idlBatchItems[i];
  state.idlBatchItems[i] = state.idlBatchItems[j];
  state.idlBatchItems[j] = t;
  renderIDLBatchForm(j);
}

// 读取当前批次卡片里已填写的参数，key 为批次项 uid。
// renderIDLBatchForm 会整块重建 DOM（innerHTML=''），必须在重建前抓取快照、重建后回填，
// 否则添加/删除/排序任意一张卡片都会把其它卡片里已输入的参数冲成默认值。
function snapshotIDLBatchValues() {
  var map = {};
  var cards = document.querySelectorAll('#idlEditorBody .idl-batch-card');
  for (var ci = 0; ci < cards.length; ci++) {
    var uid = cards[ci].getAttribute('data-batchuid');
    if (!uid) continue;
    var vals = {};
    var inputs = cards[ci].querySelectorAll('[data-argname]');
    for (var ii = 0; ii < inputs.length; ii++) {
      vals[inputs[ii].getAttribute('data-argname')] = inputs[ii].value;
    }
    map[uid] = vals;
  }
  return map;
}

// 渲染批量打包表单：指令卡片列表 + 共享执行配置
// opts.reset = true 时忽略快照、全部回落默认值（用于"重置参数"）
function renderIDLBatchForm(focusIdx, opts) {
  var body = $('idlEditorBody');
  var restore = (opts && opts.reset) ? null : snapshotIDLBatchValues();
  body.innerHTML = '';

  if (!state.idlBatchItems.length) {
    var empty = el('div', { class: 'empty-state' },
      el('div', { class: 'empty-icon-wrapper' }, svgIcon('grid', 20)),
      el('h3', { text: '批量打包模式' }),
      el('p', { text: '在左侧按 app 分组点击方法，可逐个加入批次（同一方法可重复加入，各自独立填参），\n最终打包成单笔交易原子执行（全部成功或全部失败）' }),
      el('div', { class: 'empty-hint' },
        el('span', { text: '提示' }),
        el('span', { text: '指令按顺序执行，卡片上的 ↑↓ 可调整顺序；标题上的「第 k/n 个」用于区分重复方法' })
      )
    );
    body.appendChild(empty);
    return;
  }

  // 指令卡片区
  state.idlBatchItems.forEach(function (item, i) {
    if (item.uid === undefined || item.uid === null) item.uid = nextIDLBatchUid();
    var preset = restore ? restore[String(item.uid)] : null;
    body.appendChild(buildIDLBatchCard(item, i, preset));
  });

  // 共享执行配置（paymentMode / payer / 签名等，与单指令一致）
  body.appendChild(buildIDLPaymentSection());
  state.idlExecMode = 'simulate';

  if (focusIdx !== undefined && focusIdx >= 0 && focusIdx < state.idlBatchItems.length) {
    var card = body.querySelector('[data-batchix="' + focusIdx + '"]');
    if (card) {
      card.scrollIntoView({ behavior: 'smooth', block: 'start' });
      card.classList.add('flash');
      setTimeout(function () { card.classList.remove('flash'); }, 900);
    }
  }
}

// 渲染单张指令卡片（参数表单复用 buildIDLArgInput）
// preset: 重建表单时从快照恢复的参数原始值 {argName: 原始字符串}，无则用示例/默认值
function buildIDLBatchCard(item, i, preset) {
  var app = state.idlMetadata.find(function (a) { return a.name === item.appName; });
  var ix = app && app.instructions.find(function (x) { return x.name === item.methodName; });

  var card = el('div', {
    class: 'idl-batch-card',
    'data-batchix': String(i),
    'data-batchuid': String(item.uid),
  });
  // 同一方法被重复加入时，标题上标注第几个，便于区分各张卡片的参数
  var dupes = state.idlBatchItems.filter(function (it) {
    return it.appName === item.appName && it.methodName === item.methodName;
  });
  var dupTag = '';
  if (dupes.length > 1) {
    var ord = dupes.indexOf(item) + 1;
    dupTag = ' · 第 ' + ord + '/' + dupes.length + ' 个';
  }
  var header = el('div', { class: 'idl-batch-card-header' },
    el('span', { class: 'idl-batch-idx', text: '#' + (i + 1) }),
    el('span', { class: 'idl-batch-title' },
      el('span', { text: item.appName + '::' + item.methodName }),
      (dupTag ? el('span', { class: 'idl-batch-dup', text: dupTag }) : null)
    ),
    el('span', { class: 'idl-batch-tools' },
      el('button', { type: 'button', class: 'btn btn-ghost btn-sm', title: '上移', onclick: function () { moveIDLBatchItem(i, -1); } }, '↑'),
      el('button', { type: 'button', class: 'btn btn-ghost btn-sm', title: '下移', onclick: function () { moveIDLBatchItem(i, 1); } }, '↓'),
      el('button', { type: 'button', class: 'btn btn-ghost btn-sm danger', title: '移除', onclick: function () { removeIDLBatchItem(i); } }, '✕')
    )
  );
  card.appendChild(header);

  if (!ix) {
    card.appendChild(el('div', { class: 'empty-state small', text: '方法不存在，请移除后重新添加' }));
    return card;
  }

  // 方法中文说明（只取【功能】首段保持紧凑，完整【限制】见单方法表单）
  if (ix.description) {
    card.appendChild(el('div', { class: 'idl-batch-desc', text: String(ix.description).split('\n')[0] }));
  }

  var inputArgs = ix.args.filter(function (a) {
    return a.role === 'input' || a.role === 'signer' || a.role === 'any_signer';
  });
  var argSec = el('div', { class: 'idl-batch-args' });
  if (inputArgs.length) {
    inputArgs.forEach(function (a) {
      argSec.appendChild(buildIDLArgInput(a, item.appName, ix.name, preset ? preset[a.name] : undefined));
    });
  } else {
    argSec.appendChild(el('div', { class: 'idl-batch-noargs', text: '（无参数）' }));
  }
  card.appendChild(argSec);
  return card;
}

// 参数名像"签名者/账户"的地址参数（仅在指令未显式声明 signer 时用于兜底预填活跃账户）。
var IDL_SIGNER_LIKE_NAME_RE = /^(from|owner|holder|claimer|sender|payer|spender|subject|admin|freezer|to|recipient|account)$/i;

// 该指令是否在 IDL 里显式声明了 signer/any_signer 参数。
function idlInstructionHasExplicitSigner(appName, methodName) {
  var app = state.idlMetadata && state.idlMetadata.find(function (a) { return a.name === appName; });
  if (!app) return false;
  var ix = app.instructions && app.instructions.find(function (i) { return i.name === methodName; });
  if (!ix || !ix.args) return false;
  return ix.args.some(function (a) { return a.role === 'signer' || a.role === 'any_signer'; });
}

// presetRaw: 批量打包重建表单时回填的历史输入值（原始字符串），undefined 表示无回填、走默认/示例值
function buildIDLArgInput(arg, appName, methodName, presetRaw) {
  var typeDef = idlGetTypeDef(appName, arg.type);
  // 该指令是否已显式声明签名者（决定地址类参数是否可用"参数名兜底预填活跃账户"）
  var ixHasExplicitSigner = idlInstructionHasExplicitSigner(appName, methodName);
  var paramDesc = arg.description;
  var row = el('div', { class: 'param-row idl-arg-row' },
    el('label', { class: 'param-label' },
      el('span', { class: 'idl-arg-name', text: arg.name }),
      el('span', { class: 'idl-arg-type', text: arg.type }),
      paramDesc ? el('span', { class: 'idl-arg-cn', text: paramDesc }) : null
    )
  );

  // 枚举类型：渲染为下拉选择
  if (typeDef && typeDef.kind === 'enum') {
    row.appendChild(buildIDLEnumInput(arg, appName, methodName, typeDef, presetRaw));
    return row;
  }

  // struct 类型：渲染为字段级子表单
  if (typeDef && typeDef.kind === 'struct') {
    row.appendChild(buildIDLStructInput(arg, appName, methodName, typeDef, presetRaw));
    return row;
  }

  var isScalar = idlIsScalarType(arg.type);
  if (isScalar) {
    var defaultVal = IDL_SCALAR_TYPES[arg.type];
    var activeAcc = getCurrentAccount();
    var activeAddr = (activeAcc && activeAcc.address) ? activeAcc.address : '';
    var exampleVal = idlArgExampleValue(appName, methodName, arg);
    var hasExample = exampleVal !== undefined;
    var val;
    if (arg.type === 'Address' || arg.type === 'Signer' || arg.type === 'AnySigner') {
      // 地址类参数分两类：
      // 1) 签名者/账户类参数（role=signer 或参数名像 from/owner/holder/claimer/account 等）：
      //    预填活跃账户地址，避免示例假地址导致链端报 requires signer。
      // 2) 资源地址类参数（如 token 等代币/合约资源地址）：优先示例值（如 MIL token 地址），
      //    绝不预填账户地址——否则 BalanceOf.token 会被填成账户自己，链端报"账户不存在"。
      //
      // 注意：参数名兜底只在指令**没有**显式 signer 参数时生效。若 IDL 已声明签名者
      //（如 sftoken.CreateSft 的 sft、token.Transfer 的 from），说明该指令的签名职责已有明确
      //  归属，此时把同为 Address 的 owner/to/spender 也填成活跃账户，会让两个地址取值相同，
      //  链端直接拒绝，例如 sftoken.CreateSft 会报
      //  "Invalid SFT parameters: sft resource account must differ from owner"。
      var isSignerLike = arg.role === 'signer' || arg.role === 'any_signer'
        || (!ixHasExplicitSigner && IDL_SIGNER_LIKE_NAME_RE.test(arg.name));
      if (isSignerLike) {
        val = activeAddr || (hasExample ? String(exampleVal) : defaultVal);
      } else {
        var constAddr = idlConstantForArg(appName, arg);
        if (hasExample) {
          val = String(exampleVal);
        } else if (constAddr !== undefined) {
          val = String(constAddr);
        } else if (/^token$/i.test(arg.name)) {
          // token 资源地址兜底：默认填 MIL token 地址（M11on + 27 个 1），可手动改
          val = 'M11on1111111111111111111111';
        } else {
          val = defaultVal;
        }
        // 保险：该指令已有显式签名者时，名字像账户的 input 地址不得与签名者预填的活跃账户
        // 同值，否则链端必然拒绝（资源账户与持有者/来源不能是同一个地址）。清空交由用户填写。
        if (ixHasExplicitSigner && activeAddr && val === activeAddr
          && IDL_SIGNER_LIKE_NAME_RE.test(arg.name)) {
          val = '';
        }
      }
    } else if (arg.type === 'PublicKey') {
      // 公钥类参数：优先填活跃账户公钥（避免示例假公钥导致链端 invalid base58 string）
      var activePk = (activeAcc && activeAcc.publicKey) ? activeAcc.publicKey : '';
      val = activePk || (hasExample ? String(exampleVal) : defaultVal);
    } else {
      // 非地址类：优先常量默认值 -> 示例值 -> 类型默认
      var constVal = idlConstantForArg(appName, arg);
      if (constVal !== undefined) {
        val = String(constVal);
      } else if (hasExample) {
        val = String(exampleVal);
      } else {
        val = defaultVal;
      }
    }
    // 批量打包重建时的回填值优先于示例/默认值
    if (presetRaw !== undefined && presetRaw !== null) val = presetRaw;
    var inp = el('input', {
      class: 'param-input',
      'data-argname': arg.name,
      placeholder: (hasExample && exampleVal !== '' ? '如 ' + exampleVal + '（可修改）' : '如 ' + defaultVal),
      type: 'text',
    });
    inp.value = val;
    row.appendChild(inp);
    if (arg.type === 'Address' || arg.type === 'Signer' || arg.type === 'AnySigner' || /hash/i.test(arg.name)) {
      row.appendChild(makeBase58ToggleBtn(inp));
    }
    return row;
  }

  // 其它复合类型（vec/map/tuple/option/未知 struct）：JSON textarea
  var parsed = idlParseType(arg.type);
  var genericHint = parsed.generic ? '元素类型 ' + parsed.generic : '';
  var defaultComplex = idlDefaultComplexValue(arg.type);
  var complexVal;
  var exampleComplex = idlArgExampleValue(appName, methodName, arg);
  if (exampleComplex !== undefined) {
    // 复合类型：注入当前活跃账户的真实公钥，替换示例里的假/占位公钥
    var activeAccForComplex = getCurrentAccount();
    var injected = idlInjectAccountPublicKey(exampleComplex, activeAccForComplex);
    complexVal = JSON.stringify(injected, null, 2);
  } else {
    complexVal = defaultComplex;
  }
  var ta = el('textarea', {
    class: 'body-editor idl-arg-editor',
    'data-argname': arg.name,
    spellcheck: 'false',
    placeholder: (genericHint ? genericHint + '；' : '') + 'JSON，如 ' + defaultComplex,
  });
  // 批量打包重建时的回填值优先于示例/默认值
  if (presetRaw !== undefined && presetRaw !== null) complexVal = presetRaw;
  ta.value = complexVal;
  row.appendChild(ta);
  return row;
}

// 获取某个参数在 IDL_EXAMPLE_ARGS 中的示例值（优先），否则返回 undefined。
function idlArgExampleValue(appName, methodName, arg) {
  var exampleArgs = IDL_EXAMPLE_ARGS[appName + '.' + methodName];
  if (exampleArgs && exampleArgs[arg.name] !== undefined) {
    return exampleArgs[arg.name];
  }
  return undefined;
}

// 从 IDL constants 中推断参数的默认值（按参数名模糊匹配常量名）。
function idlConstantForArg(appName, arg) {
  var constMap = state.idlConstants[appName];
  if (!constMap || !constMap.size) return undefined;
  var name = arg.name.toLowerCase();
  var candidates = [
    arg.name.toUpperCase(),
    arg.name.toUpperCase() + '_ADDRESS',
    arg.name.toUpperCase() + '_ID',
    name + '_address',
    name + '_id',
  ];
  for (var i = 0; i < candidates.length; i++) {
    if (constMap.has(candidates[i])) {
      var v = constMap.get(candidates[i]);
      if (typeof v === 'string' && /^M11on/i.test(v)) return v;
    }
  }
  return undefined;
}

// 枚举参数：渲染为 select，选项值为合法的 JSON 编码（unit variant 用字符串，带字段 variant 用对象）。
function buildIDLEnumInput(arg, appName, methodName, typeDef, presetRaw) {
  var exampleVal = idlArgExampleValue(appName, methodName, arg);
  var selectedVariant = '';
  if (typeof exampleVal === 'string') {
    selectedVariant = exampleVal;
  } else if (exampleVal && typeof exampleVal === 'object' && exampleVal.variant) {
    selectedVariant = exampleVal.variant;
  }

  var sel = el('select', { class: 'param-input idl-enum-select', 'data-argname': arg.name });
  // 空占位项
  sel.appendChild(el('option', { value: '', text: '— 选择枚举值 —' }));

  typeDef.variants.forEach(function (v) {
    var optVal;
    if (v.kind === 'unit' || (v.fields && v.fields.length === 0)) {
      // unit 变体：直接是字符串
      optVal = JSON.stringify(v.name);
    } else if (v.kind === 'tuple') {
      // tuple 变体：{"variant":"X","value":[...]}
      optVal = JSON.stringify({ variant: v.name, value: v.fields.map(function () { return null; }) });
    } else {
      // struct 变体：{"variant":"X","value":{...}}
      var fieldsObj = {};
      v.fields.forEach(function (f) {
        fieldsObj[f.name] = idlDefaultForType(appName, f.type);
      });
      optVal = JSON.stringify({ variant: v.name, value: fieldsObj });
    }
    var opt = el('option', { value: optVal, text: v.name });
    sel.appendChild(opt);
  });

  if (selectedVariant) {
    for (var i = 0; i < sel.options.length; i++) {
      var o = sel.options[i];
      if (o.textContent === selectedVariant) { sel.selectedIndex = i; break; }
    }
  }
  // 批量打包重建时的回填值优先：按原始 option.value 精确匹配，失败再按变体名匹配
  if (presetRaw) {
    var matched = false;
    for (var pi = 0; pi < sel.options.length; pi++) {
      if (sel.options[pi].value === presetRaw) { sel.selectedIndex = pi; matched = true; break; }
    }
    if (!matched) {
      var presetName = '';
      try {
        var pj = JSON.parse(presetRaw);
        presetName = (typeof pj === 'string') ? pj : ((pj && pj.variant) || '');
      } catch (e) { presetName = ''; }
      if (presetName) {
        for (var pj2 = 0; pj2 < sel.options.length; pj2++) {
          if (sel.options[pj2].textContent === presetName) { sel.selectedIndex = pj2; break; }
        }
      }
    }
  }
  return sel;
}

// struct 参数：渲染为字段级子表单，隐藏 textarea 保存完整 JSON，字段变化时同步。
// presetRaw: 批量打包重建时回填的完整 struct JSON 字符串；有值时整段字段级子表单按它还原。
function buildIDLStructInput(arg, appName, methodName, typeDef, presetRaw) {
  var container = el('div', { class: 'idl-struct-input' });

  // 回填值（来自批次卡片快照）优先，其次示例值，最后按字段类型生成默认值
  var presetObj = null;
  if (presetRaw !== undefined && presetRaw !== null && presetRaw !== '') {
    try {
      var parsedPreset = JSON.parse(presetRaw);
      if (parsedPreset && typeof parsedPreset === 'object' && !Array.isArray(parsedPreset)) {
        presetObj = parsedPreset;
      }
    } catch (e) { presetObj = null; }
  }

  var exampleVal = idlArgExampleValue(appName, methodName, arg);
  var initial;
  if (presetObj) {
    initial = presetObj;
    // 回填对象若缺字段，补默认值，避免字段级子表单出现空值/漏字段
    typeDef.fields.forEach(function (f) {
      if (initial[f.name] === undefined) initial[f.name] = idlDefaultForType(appName, f.type);
    });
  } else {
    initial = (exampleVal && typeof exampleVal === 'object' && !Array.isArray(exampleVal))
      ? exampleVal
      : {};
    if (!exampleVal || typeof exampleVal !== 'object') {
      typeDef.fields.forEach(function (f) { initial[f.name] = idlDefaultForType(appName, f.type); });
    }
    if (Object.keys(initial).length === 0) {
      typeDef.fields.forEach(function (f) { initial[f.name] = idlDefaultForType(appName, f.type); });
    }
    // struct 子表单同样注入当前活跃账户的真实公钥，替换示例里的假/占位公钥（回填时不覆盖用户值）
    initial = idlInjectAccountPublicKey(initial, getCurrentAccount());
  }

  // 隐藏 textarea 承载完整 JSON，供 buildIDLRequest 统一收集
  var hidden = el('textarea', {
    class: 'idl-struct-hidden',
    'data-argname': arg.name,
    style: 'display:none;',
  });
  hidden.value = JSON.stringify(initial, null, 2);
  container.appendChild(hidden);

  function sync() {
    hidden.value = JSON.stringify(initial, null, 2);
  }

  var fieldsBox = el('div', { class: 'idl-struct-fields' });
  typeDef.fields.forEach(function (f) {
    var fTypeDef = idlGetTypeDef(appName, f.type);
    var fRow = el('div', { class: 'idl-struct-field-row' },
      el('label', { class: 'idl-struct-field-label' },
        el('span', { class: 'idl-arg-name', text: f.name }),
        el('span', { class: 'idl-arg-type', text: f.type })
      )
    );

    if (fTypeDef && fTypeDef.kind === 'enum') {
      var sel = el('select', { class: 'param-input idl-enum-select' });
      sel.appendChild(el('option', { value: '', text: '— 选择 —' }));
      fTypeDef.variants.forEach(function (v) {
        var optVal;
        if (v.kind === 'unit' || (v.fields && v.fields.length === 0)) {
          optVal = JSON.stringify(v.name);
        } else {
          var fieldsObj = {};
          v.fields.forEach(function (vf) { fieldsObj[vf.name] = idlDefaultForType(appName, vf.type); });
          optVal = JSON.stringify({ variant: v.name, value: fieldsObj });
        }
        sel.appendChild(el('option', { value: optVal, text: v.name }));
      });
      // 选中当前值对应的变体
      var cur = initial[f.name];
      if (cur !== undefined && cur !== null && cur !== '') {
        var curName = typeof cur === 'string' ? cur : cur.variant;
        for (var si = 0; si < sel.options.length; si++) {
          if (sel.options[si].textContent === curName) { sel.selectedIndex = si; break; }
        }
      }
      sel.addEventListener('change', function () {
        try { initial[f.name] = JSON.parse(sel.value); } catch (e) { initial[f.name] = ''; }
        sync();
      });
      fRow.appendChild(sel);
    } else if (idlIsScalarType(f.type)) {
      var inp = el('input', { class: 'param-input', type: 'text' });
      var fVal = initial[f.name];
      // 地址/公钥类字段：示例/默认为空时预填活跃账户的地址或公钥
      if ((fVal === undefined || fVal === null || fVal === '') &&
          (f.type === 'Address' || f.type === 'PublicKey' || f.type === 'Signer' || f.type === 'AnySigner')) {
        var act = getCurrentAccount();
        if (act) {
          var fill = (f.type === 'PublicKey') ? (act.publicKey || '') : (act.address || '');
          if (fill) { fVal = fill; initial[f.name] = fill; sync(); }
        }
      }
      inp.value = (fVal === undefined || fVal === null) ? '' : String(fVal);
      inp.addEventListener('input', function () {
        initial[f.name] = idlCoerceScalar(f.type, inp.value);
        sync();
      });
      fRow.appendChild(inp);
    } else {
      // 嵌套复合字段：textarea JSON
      var ta = el('textarea', { class: 'body-editor idl-struct-nested', spellcheck: 'false' });
      ta.value = JSON.stringify(initial[f.name], null, 2);
      ta.addEventListener('input', function () {
        try { initial[f.name] = JSON.parse(ta.value || 'null'); } catch (e) {}
        sync();
      });
      fRow.appendChild(ta);
    }
    fieldsBox.appendChild(fRow);
  });
  container.appendChild(fieldsBox);
  return container;
}

// 根据类型名生成默认值（用于 struct 字段、enum 变体字段等）。
function idlDefaultForType(appName, typeStr) {
  var typeDef = idlGetTypeDef(appName, typeStr);
  if (typeDef && typeDef.kind === 'enum') {
    if (typeDef.variants && typeDef.variants.length) {
      var v0 = typeDef.variants[0];
      if (v0.kind === 'unit' || !v0.fields || v0.fields.length === 0) {
        return v0.name; // 字符串
      }
      var obj = {};
      v0.fields.forEach(function (f) { obj[f.name] = idlDefaultForType(appName, f.type); });
      return { variant: v0.name, value: obj };
    }
    return '';
  }
  if (typeDef && typeDef.kind === 'struct') {
    var o = {};
    typeDef.fields.forEach(function (f) { o[f.name] = idlDefaultForType(appName, f.type); });
    return o;
  }
  if (idlIsScalarType(typeStr)) return IDL_SCALAR_TYPES[typeStr];
  return idlDefaultComplexValue(typeStr);
}

// 将输入框文本按标量类型转换为合适的 JS 值。
function idlCoerceScalar(typeStr, raw) {
  if (typeStr === 'bool' || typeStr === 'boolean') {
    return raw === 'true' || raw === '1';
  }
  return raw;
}

// 判断字符串是否形如 secp256k1 压缩公钥（33 字节，02/03 开头，共 66 个 hex 字符）
function idlLooksLikeSecpPk(v) {
  if (typeof v !== 'string') return false;
  var s = v.replace(/^0x/i, '').replace(/\s/g, '');
  return /^(02|03)[0-9a-fA-F]{64}$/.test(s);
}

// 递归把复合参数示例里的 secp256k1 公钥字段替换为当前活跃账户的真实公钥，
// 避免示例里的假/占位公钥导致链端 "invalid base58 string" 报错。
function idlInjectAccountPublicKey(val, activeAcc) {
  if (!val || typeof val !== 'object') return val;
  if (Array.isArray(val)) {
    return val.map(function (v) { return idlInjectAccountPublicKey(v, activeAcc); });
  }
  var pk = (activeAcc && activeAcc.publicKey) ? activeAcc.publicKey : '';
  var out = {};
  Object.keys(val).forEach(function (k) {
    var v = val[k];
    // 公钥字段名（public_key / pubkey / *_pk），但排除 fndsa512/bls 等特殊曲线字段
    var isPkField = /(public_key|pubkey|pub_key|_pk)$/i.test(k) && !/(bls|consensus|fndsa|ed25519)/i.test(k);
    if (isPkField && idlLooksLikeSecpPk(v) && pk) {
      out[k] = pk;
    } else {
      out[k] = idlInjectAccountPublicKey(v, activeAcc);
    }
  });
  return out;
}

function idlDefaultComplexValue(typeStr) {
  if (typeStr.indexOf('vec<') === 0) return '[]';
  if (typeStr.indexOf('option<') === 0) return 'null';
  if (typeStr.indexOf('map<') === 0) return '{}';
  if (typeStr.indexOf('tuple<') === 0) return '[]';
  // 自定义 struct/enum：返回空对象
  return '{}';
}

// 从 signerLookups 推导支付/签名角色与对应参数。
// 返回 { role, argName }：role 为签名者角色名（如 owner/freezer），argName 为该角色对应的参数名（如 token）。
// 若当前方法没有 signerLookups，返回 null。
function idlDerivePayerRole(ix) {
  if (!ix || !ix.signerLookups) return null;
  var keys = Object.keys(ix.signerLookups);
  if (keys.length === 0) return null;
  // 取第一个 signer 角色（通常即为主要付款/签名者）
  var role = keys[0];
  var lookup = ix.signerLookups[role];
  return { role: role, argName: lookup ? lookup.arg : '' };
}

// 计算 entry 方法的付款/签名者角色提示（优先 signerLookups 推导，回退硬编码 payerRole）。
function idlPayerRoleLabel(ix, examplePay) {
  var derived = idlDerivePayerRole(ix);
  if (derived && derived.role) {
    return derived.role + '（signer）';
  }
  return (examplePay && examplePay.payerRole) ? examplePay.payerRole : '';
}

function buildIDLPaymentSection() {
  var sec = el('div', { class: 'param-section' });
  sec.appendChild(el('div', { class: 'param-section-title', text: '执行配置' }));
  var activeAcc = getCurrentAccount();
  if (activeAcc) {
    sec.appendChild(el('div', { class: 'idl-active-account-hint', text: '当前账户: ' + activeAcc.label + ' (' + activeAcc.address.slice(0, 10) + '...)' }));
  }

  // 执行模式切换
  var modeRow = el('div', { class: 'param-row idl-exec-mode-row' },
    el('label', { class: 'param-label', text: '执行模式' })
  );
  var simulateRadio = el('label', { class: 'idl-radio-label' },
    el('input', { type: 'radio', name: 'idlExecMode', value: 'simulate', checked: 'checked', onchange: function () { onIDLExecModeChange('simulate'); } }),
    el('span', { text: ' 模拟（不上链）' })
  );
  var submitRadio = el('label', { class: 'idl-radio-label' },
    el('input', { type: 'radio', name: 'idlExecMode', value: 'submit', onchange: function () { onIDLExecModeChange('submit'); } }),
    el('span', { text: ' 上链提交' })
  );
  modeRow.appendChild(simulateRadio);
  modeRow.appendChild(submitRadio);
  sec.appendChild(modeRow);

  // 支付模式选择
  var pmRow = el('div', { class: 'param-row' },
    el('label', { class: 'param-label', text: 'paymentMode' })
  );
  var pmSelect = el('select', { class: 'param-input', id: 'idlPaymentMode', onchange: renderIDLPaymentFields });
  IDL_PAYMENT_MODES.forEach(function (m) {
    pmSelect.appendChild(el('option', { value: m.value, text: m.label }));
  });
  // 根据实例支付配置自动选择支付模式
  var examplePay = state.currentIdlApp && state.currentIdlMethod
    ? IDL_EXAMPLE_PAYMENT[state.currentIdlApp + '.' + state.currentIdlMethod.name]
    : null;
  if (examplePay && examplePay.paymentMode) {
    pmSelect.value = examplePay.paymentMode;
  }
  if (state.currentIdlMethod && state.currentIdlMethod.sponsor) {
    pmSelect.value = 'sponsored';
  }
  pmRow.appendChild(pmSelect);
  sec.appendChild(pmRow);

  // signerHint 提示（多签名场景）
  if (examplePay && examplePay.signerHint) {
    sec.appendChild(el('div', { class: 'idl-signer-hint-box', text: examplePay.signerHint }));
  }

  // 动态字段容器
  sec.appendChild(el('div', { id: 'idlPaymentFields' }));
  // 初始渲染
  setTimeout(renderIDLPaymentFields, 0);
  return sec;
}

function onIDLExecModeChange(mode) {
  state.idlExecMode = mode;
  renderIDLPaymentFields();
}

// ==================== 执行配置：签名模式（公钥 / 签名者列表） ====================
//
// 链上 account 模块错误 285（PubkeyModeForbidden："Account X exists; pubkey mode not allowed"）：
// 账户一旦已在链上注册（存在 Account 资源 + signers 列表），交易就不能再用「公钥模式」签名
// （线格式 SigBit=0 且携带 PubKey），必须改用「签名者列表模式」：SigBit = 1<<index
// （index 为该公钥在链上 signers 位图中的位置，单密钥账户为 0），且不携带公钥。
// 只有尚未上链的账户才能用公钥模式（首笔交易 / 隐式开户）。
// 这里在渲染执行配置时探测账户状态，自动选择正确模式。

var idlSigModeCache = {};   // "address|pk" → {ts, mode}，20 秒内复用（账户可能刚被注册，缓存必须短）
var idlPkDeriveCache = {};  // address → Promise<publicKey>
var IDL_SIG_MODE_TTL = 20000;

// 简单防抖：地址输入框逐字触发探测时避免刷请求。
function idlDebounce(fn, ms) {
  var timer = null;
  return function () {
    var args = arguments;
    if (timer) clearTimeout(timer);
    timer = setTimeout(function () {
      timer = null;
      fn.apply(null, args);
    }, ms);
  };
}

// 账户公钥：优先取已保存的；只有私钥时按私钥曲线派生并回填到账户对象。
// fndsa512 抗量子私钥无法在服务端派生公钥，返回空串（由表单公钥输入/signatureMode 显式提供）。
function idlAccountPublicKey(acc) {
  if (!acc) return Promise.resolve('');
  if (acc.publicKey) return Promise.resolve(acc.publicKey);
  if (!acc.privateKey) return Promise.resolve('');
  var keyType = acc.keyType || guessPrivateKeyType(acc.privateKey) || 'secp256k1';
  if (keyTypeNeedsPublicKey(keyType)) return Promise.resolve('');
  var cacheKey = (acc.address || acc.privateKey) + '|' + keyType;
  if (idlPkDeriveCache[cacheKey]) return idlPkDeriveCache[cacheKey];
  var p = apiFetch('/api/util/key/derive-public', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ privateKey: acc.privateKey.replace(/\s/g, ''), keyType: keyType })
  }).then(function (r) { return r.json(); }).then(function (resp) {
    if (resp && resp.success && resp.data && resp.data.publicKey) {
      acc.publicKey = resp.data.publicKey;
      return acc.publicKey;
    }
    return '';
  }).catch(function () { return ''; });
  idlPkDeriveCache[cacheKey] = p;
  return p;
}

// 探测账户是否已上链，返回应使用的签名模式对象。
// 已上链 → {type:'multisig', index:N}（签名者列表模式）；未上链/探测失败 → {type:'pubkey'}。
function idlProbeSigMode(addr, pk) {
  var a = (addr || '').trim();
  var k = (pk || '').trim();
  if (!a) return Promise.resolve({ type: 'pubkey', publicKey: k });
  var cacheKey = a + '|' + k;
  var cached = idlSigModeCache[cacheKey];
  if (cached && (Date.now() - cached.ts) < IDL_SIG_MODE_TTL) return Promise.resolve(cached.mode);
  return apiFetch('/api/accounts/' + encodeURIComponent(a))
    .then(function (r) { return r.json(); })
    .then(function (resp) {
      var d = resp && resp.data;
      var keys = d ? (d.PublicKeysBs58 || d.publicKeysBs58) : null;
      var out;
      if (resp && resp.success && keys && keys.length > 0) {
        var idx = k ? keys.indexOf(k) : -1;
        out = { type: 'multisig', index: idx < 0 ? 0 : idx, publicKey: k || keys[0], onchain: true };
      } else {
        out = { type: 'pubkey', publicKey: k, onchain: false };
      }
      idlSigModeCache[cacheKey] = { ts: Date.now(), mode: out };
      return out;
    })
    .catch(function () { return { type: 'pubkey', publicKey: k }; });
}

// 签名模式 JSON 文本（对齐 API 的 signatureMode 字段格式）。
function idlSigModeText(mode) {
  if (mode && mode.type === 'multisig') {
    return '{\n  "type": "multisig",\n  "index": ' + mode.index + ',\n  "publicKey": "' + (mode.publicKey || '') + '"\n}';
  }
  return '{\n  "type": "pubkey",\n  "publicKey": "' + ((mode && mode.publicKey) || 'base58公钥') + '"\n}';
}

function idlSigModeHintText(mode, addr) {
  if (!addr) {
    return '账户已上链时必须用「签名者列表模式」（index 取该账户 signers 位图位置，单密钥账户为 0）。';
  }
  if (mode && mode.type === 'multisig') {
    return '账户已上链 → 签名者列表模式：SigBit = 1<<' + mode.index + '，不带公钥。（链端错误 285 只允许这种写法）';
  }
  return '账户尚未上链 → 公钥模式可用（首笔交易）。账户注册后需改用签名者列表模式。';
}

// 签名模式输入行：textarea + 两个手动切换按钮 + 自动探测提示。
// 返回的 DOM 节点带 idlSetAddress(addr) 方法，供外部（payerAddress / ixAddress 变化时）重新探测。
function buildIDLSigModeRow(fieldName, label, addr, pk) {
  var row = el('div', { class: 'param-row' });
  var head = el('div', { class: 'param-label' });
  head.appendChild(el('span', { text: label }));
  var btnPub = el('button', { type: 'button', class: 'base58-toggle-btn', text: '⇄ 公钥模式', title: 'SigBit=0 且携带公钥；仅账户未上链时链端接受' });
  var btnList = el('button', { type: 'button', class: 'base58-toggle-btn', text: '⇄ 签名者列表模式', title: 'SigBit=1<<index 且不带公钥；账户已上链时必须使用' });
  head.appendChild(btnPub);
  head.appendChild(btnList);
  head.style.display = 'flex';
  head.style.alignItems = 'center';
  head.style.gap = '6px';
  row.appendChild(head);

  var ta = el('textarea', { class: 'body-editor idl-field-editor', spellcheck: 'false' });
  ta.setAttribute('data-field', fieldName);
  ta.value = idlSigModeText({ type: 'pubkey', publicKey: pk });
  ta.addEventListener('input', function () { ta.dataset.userEdited = '1'; });
  row.appendChild(ta);

  var hint = el('div', { class: 'idl-signer-hint-box', text: '正在检测账户链上状态…' });
  row.appendChild(hint);

  var curAddr = (addr || '').trim();
  var curPk = (pk || '').trim();

  function apply(mode, pinned) {
    ta.value = idlSigModeText(mode);
    ta.dataset.userEdited = pinned ? '1' : '';
  }
  function refresh() {
    return idlProbeSigMode(curAddr, curPk).then(function (mode) {
      if (!ta.dataset.userEdited) apply(mode, false);
      hint.textContent = idlSigModeHintText(mode, curAddr);
      return mode;
    });
  }

  btnPub.addEventListener('click', function () {
    apply({ type: 'pubkey', publicKey: curPk || (getCurrentAccount() || {}).publicKey || '' }, true);
    hint.textContent = '已切到公钥模式：仅当该账户尚未上链时链端才接受。';
  });
  btnList.addEventListener('click', function () {
    var pkNow = curPk || (getCurrentAccount() || {}).publicKey || '';
    idlProbeSigMode(curAddr, pkNow).then(function (m) {
      var idx = (m.type === 'multisig') ? m.index : 0;
      apply({ type: 'multisig', index: idx, publicKey: pkNow || m.publicKey || '' }, true);
      hint.textContent = '已切到签名者列表模式：SigBit = 1<<' + idx + '，不带公钥。若该账户是多签，index 请按链上 signers 位图调整。';
    });
  });

  row.idlSetAddress = function (nextAddr, nextPk) {
    curAddr = (nextAddr || '').trim();
    if (nextPk !== undefined) curPk = (nextPk || '').trim();
    return refresh();
  };

  // idlSetPublicKey：表单公钥输入变化时同步刷新 signatureMode（用户未手改 textarea 时）。
  row.idlSetPublicKey = function (nextPk) {
    curPk = (nextPk || '').trim();
    if (!curAddr) {
      if (!ta.dataset.userEdited) apply({ type: 'pubkey', publicKey: curPk }, false);
      return Promise.resolve({ type: 'pubkey', publicKey: curPk });
    }
    return refresh();
  };

  if (curAddr) {
    idlAccountPublicKey(getCurrentAccount()).then(function (pkNow) {
      if (pkNow && !curPk) curPk = pkNow;
      return refresh();
    }).catch(function () { hint.textContent = idlSigModeHintText(null, curAddr); });
  } else {
    hint.textContent = idlSigModeHintText(null, '');
  }

  return row;
}

// multi_signer 模式下 signers 数组里的单个签名者条目模板。
function buildIDLSignerEntryTpl(addr, sk, mode, isSubmit) {
  var kt = sk ? guessPrivateKeyType(sk) : '';
  return '{\n  "address": "' + (addr || 'base58地址') + '",\n'
    + (isSubmit ? '  "privateKey": "' + (sk || 'hex或base58私钥，支持 fndsa512') + '",\n' : '')
    + (kt === 'fndsa512' ? '  "keyType": "fndsa512",\n' : '')
    + '  "signatureMode": ' + idlSigModeText(mode).replace(/\n/g, '\n  ') + '\n}';
}

function renderIDLPaymentFields() {
  var container = $('idlPaymentFields');
  if (!container) return;
  container.innerHTML = '';
  var pm = $('idlPaymentMode') ? $('idlPaymentMode').value : 'unified_payer_all';
  var isSubmit = state.idlExecMode === 'submit';
  var modeDef = IDL_PAYMENT_MODES.find(function (m) { return m.value === pm; }) || IDL_PAYMENT_MODES[0];
  var activeAcc = getCurrentAccount();
  var prefilledAddr = activeAcc ? activeAcc.address : '';
  var prefilledSk = activeAcc ? activeAcc.privateKey : '';
  var prefilledPk = (activeAcc && activeAcc.publicKey) ? activeAcc.publicKey : '';
  // 先按公钥模式渲染占位值；账户链上状态探测完成后由 buildIDLSigModeRow 自动改写
  var defaultMode = { type: 'pubkey', publicKey: prefilledPk };

  // 通用：payer/owner 地址（优先用 signerLookups 推导签名角色，回退实例支付配置）
  var examplePay = state.currentIdlApp && state.currentIdlMethod
    ? IDL_EXAMPLE_PAYMENT[state.currentIdlApp + '.' + state.currentIdlMethod.name]
    : null;
  if (pm === 'multi_signer') {
    container.appendChild(buildIDLFieldRow('signers', 'signers (JSON 数组)', '[\n' + buildIDLSignerEntryTpl(prefilledAddr, prefilledSk, defaultMode, isSubmit) + '\n]', 'textarea', 'data-field', 'signers'));
    container.appendChild(buildIDLFieldRow('gasPayer', 'gasPayer (JSON，可选)', '', 'textarea', 'data-field', 'gasPayer'));
    // signers 里的 signatureMode 同样受错误 285 约束：账户已上链时自动换成签名者列表模式
    var signersNode = container.querySelector('[data-field="signers"]');
    if (signersNode) {
      signersNode.addEventListener('input', function () { signersNode.dataset.userEdited = '1'; });
      idlAccountPublicKey(activeAcc).then(function (pkNow) {
        return idlProbeSigMode(prefilledAddr, pkNow);
      }).then(function (m) {
        if (!signersNode.dataset.userEdited) {
          signersNode.value = '[\n' + buildIDLSignerEntryTpl(prefilledAddr, prefilledSk, m, isSubmit) + '\n]';
        }
      }).catch(function () {});
    }
    return;
  }

  var payerRoleLabel = idlPayerRoleLabel(state.currentIdlMethod, examplePay);
  var payerLabel = payerRoleLabel
    ? payerRoleLabel + ' 地址 (base58)'
    : '付款/所有者地址 (base58)';
  container.appendChild(buildIDLFieldRow('payerAddress', payerLabel, prefilledAddr, 'text', 'data-field', 'payerAddress'));

  var pkFieldName = '';
  if (pm === 'split') {
    // split 模式用 owner 概念，复用 payerAddress 作为 owner 地址
    if (isSubmit) {
      container.appendChild(buildIDLFieldRow('ownerPrivateKey', 'owner 私钥 (hex/base58，支持 fndsa512 抗量子)', prefilledSk, 'password', 'data-field', 'ownerPrivateKey'));
      container.appendChild(buildIDLFieldRow('ownerPublicKey', 'owner 公钥 (fndsa512 必填, hex/base58)', prefilledPk, 'text', 'data-field', 'ownerPublicKey'));
      pkFieldName = 'ownerPublicKey';
    }
  } else {
    if (isSubmit) {
      container.appendChild(buildIDLFieldRow('payerPrivateKey', 'payer 私钥 (hex/base58，支持 fndsa512 抗量子)', prefilledSk, 'password', 'data-field', 'payerPrivateKey'));
      container.appendChild(buildIDLFieldRow('payerPublicKey', 'payer 公钥 (fndsa512 必填, hex/base58)', prefilledPk, 'text', 'data-field', 'payerPublicKey'));
      pkFieldName = 'payerPublicKey';
    }
  }

  // dual_sign 需要 ix 字段
  if (modeDef && modeDef.needIx) {
    container.appendChild(buildIDLFieldRow('ixAddress', 'ix 签名者地址 (base58)', '', 'text', 'data-field', 'ixAddress'));
    if (isSubmit) {
      container.appendChild(buildIDLFieldRow('ixPrivateKey', 'ix 私钥 (hex/base58，支持 fndsa512 抗量子)', '', 'password', 'data-field', 'ixPrivateKey'));
      container.appendChild(buildIDLFieldRow('ixPublicKey', 'ix 公钥 (fndsa512 必填, hex/base58)', '', 'text', 'data-field', 'ixPublicKey'));
    }
  }

  // signatureMode（JSON）— 自动探测账户是否已上链，选择公钥模式 / 签名者列表模式
  var sigRow = buildIDLSigModeRow('signatureMode', 'signatureMode (JSON)', prefilledAddr, prefilledPk);
  container.appendChild(sigRow);
  var payerNode = container.querySelector('[data-field="payerAddress"]');
  if (payerNode) {
    payerNode.addEventListener('input', idlDebounce(function () { sigRow.idlSetAddress(payerNode.value.trim()); }, 400));
  }
  if (pkFieldName) {
    var pkNode = container.querySelector('[data-field="' + pkFieldName + '"]');
    if (pkNode) {
      pkNode.addEventListener('input', idlDebounce(function () { sigRow.idlSetPublicKey(pkNode.value.trim()); }, 300));
    }
    if (activeAcc && !prefilledPk && pkNode) {
      idlAccountPublicKey(activeAcc).then(function (pkNow) {
        if (pkNow && !pkNode.value.trim()) {
          pkNode.value = pkNow;
          sigRow.idlSetPublicKey(pkNow);
        }
      }).catch(function () {});
    }
  }
  if (modeDef && modeDef.needIx) {
    var ixSigRow = buildIDLSigModeRow('ixSignatureMode', 'ixSignatureMode (JSON)', '', '');
    container.appendChild(ixSigRow);
    var ixAddrNode = container.querySelector('[data-field="ixAddress"]');
    if (ixAddrNode) {
      ixAddrNode.addEventListener('input', idlDebounce(function () { ixSigRow.idlSetAddress(ixAddrNode.value.trim()); }, 400));
    }
    var ixPkNode = container.querySelector('[data-field="ixPublicKey"]');
    if (ixPkNode) {
      ixPkNode.addEventListener('input', idlDebounce(function () { ixSigRow.idlSetPublicKey(ixPkNode.value.trim()); }, 300));
    }
  }
}

function buildIDLFieldRow(name, label, value, inputType, attrKey, attrVal) {
  var row = el('div', { class: 'param-row' },
    el('label', { class: 'param-label', text: label })
  );
  if (inputType === 'textarea') {
    var ta = el('textarea', { class: 'body-editor idl-field-editor', spellcheck: 'false' });
    ta.setAttribute(attrKey, attrVal);
    ta.value = value;
    row.appendChild(ta);
  } else {
    var inp = el('input', { class: 'param-input', type: inputType || 'text' });
    inp.setAttribute(attrKey, attrVal);
    inp.value = value;
    row.appendChild(inp);
  }
  return row;
}

function buildIDLRequest() {
  // 批量打包模式：构建多指令请求（/api/write/multi 或 /api/simulate/multi）
  if (state.idlBatchMode) {
    return buildIDLBatchRequest();
  }
  var ix = state.currentIdlMethod;
  if (!ix) return null;
  var appName = state.currentIdlApp;
  // 占位：用于参数 JSON 解析失败时短路返回
  var args = {};

  // 收集所有参数（input + signer）
  var exampleArgs = IDL_EXAMPLE_ARGS[appName + '.' + ix.name];
  var examplePay = IDL_EXAMPLE_PAYMENT[appName + '.' + ix.name];
  var payerRole = (examplePay && examplePay.payerRole) ? examplePay.payerRole : '';
  var payerAddress = '';
  var payerAddressNode = document.querySelector('#idlPaymentFields [data-field="payerAddress"]');
  if (payerAddressNode) payerAddress = payerAddressNode.value.trim();

  // input 参数：从输入框获取
  var argInputs = document.querySelectorAll('#idlEditorBody [data-argname]');
  argInputs.forEach(function (inp) {
    var name = inp.getAttribute('data-argname');
    var raw = inp.value.trim();
    if (raw === '') return;
    // 标量尝试原值，复合类型解析 JSON
    var typeStr = '';
    if (ix.args) {
      var def = ix.args.find(function (a) { return a.name === name; });
      if (def) typeStr = def.type;
    }
    if (idlIsScalarType(typeStr)) {
      // 数值与布尔尝试转换
      if (typeStr === 'bool' || typeStr === 'boolean') {
        args[name] = raw === 'true' || raw === '1';
      } else if (typeStr.indexOf('u') === 0 || typeStr.indexOf('i') === 0 || typeStr === 'Bitmap64' || typeStr === 'bytes') {
        args[name] = raw;
      } else {
        args[name] = raw;
      }
    } else {
      try { args[name] = JSON.parse(raw); }
      catch (e) {
        showToast('参数 ' + name + ' 的 JSON 解析失败：' + e.message + '（请检查语法，特别是字符串是否带引号）', 'error', 6000);
        delete args.__invalidJson;
        args.__invalidJson = name;
      }
    }
  });
  if (args.__invalidJson) {
    return null; // 调用方会通过 if (!req) return; 终止
  }

  // signer / any_signer 参数：优先从 payerAddress 获取（signerLookups 推导的角色参数或仅有一个 signer 参数时），
  // 否则回退到示例值。输入框通常已预填活跃账户地址，此处为兜底逻辑。
  var derivedRole = idlDerivePayerRole(ix);
  if (ix.args) {
    var signerArgs2 = ix.args.filter(function (a) { return a.role === 'signer' || a.role === 'any_signer'; });
    signerArgs2.forEach(function (arg) {
      if (!args.hasOwnProperty(arg.name)) {
        var val = '';
        // 优先：payerRole（signerLookups 推导或硬编码）与参数名匹配时用 payerAddress
        if (payerRole === arg.name && payerAddress) {
          val = payerAddress;
        } else if (derivedRole && derivedRole.argName === arg.name && payerAddress) {
          // signerLookups 指明了该签名者对应的参数名，直接用 payerAddress
          val = payerAddress;
        } else if (signerArgs2.length === 1 && payerAddress) {
          // 兜底：只有一个 signer 参数时直接用 payerAddress（常见于 from/holder/owner 场景）
          val = payerAddress;
        } else if (exampleArgs && exampleArgs[arg.name]) {
          val = exampleArgs[arg.name];
        }
        if (val !== '') args[arg.name] = val;
      }
    });
  }

  if (ix.kind === 'view') {
    // view: POST /api/read
    return {
      method: 'POST',
      url: '/api/read',
      body: JSON.stringify({ appName: appName, methodName: ix.name, args: args }, null, 2),
    };
  }

  // entry: simulate 或 submit
  var pm = $('idlPaymentMode') ? $('idlPaymentMode').value : 'unified_payer_all';
  var isSubmit = state.idlExecMode === 'submit';
  var payload = { appName: appName, methodName: ix.name, args: args, paymentMode: pm };
  fillIDLPaymentPayload(payload);

  var url = isSubmit ? '/api/write' : '/api/simulate';
  return { method: 'POST', url: url, body: JSON.stringify(payload, null, 2) };
}

// 收集执行配置（paymentMode 已写入 payload）：payer/owner/ix/signers/signatureMode 等。
// 单指令与批量打包共用，保证两者请求体结构一致。
function fillIDLPaymentPayload(payload) {
  var pm = payload.paymentMode;
  var isSubmit = state.idlExecMode === 'submit';
  var suppliedKeyTypes = [];

  function readField(field) {
    var node = document.querySelector('#idlPaymentFields [' + 'data-field' + '="' + field + '"]');
    return node ? node.value.trim() : '';
  }

  function readKeyField(field) {
    var node = document.querySelector('#idlPaymentFields [' + 'data-field' + '="' + field + '"]');
    return node ? node.value.replace(/\s/g, '') : '';
  }

  function parseSigModeField(field) {
    var raw = readField(field);
    if (!raw) return null;
    try {
      var obj = JSON.parse(raw);
      payload[field] = obj;
      return obj;
    } catch (e) {
      throw new Error(field + ' JSON 解析失败: ' + e.message);
    }
  }

  if (pm !== 'multi_signer') {
    payload.payerAddress = readField('payerAddress');
  }

  // 先解析签名模式，再按私钥曲线补 publicKey / keyType
  parseSigModeField('signatureMode');
  var modeDef = IDL_PAYMENT_MODES.find(function (m) { return m.value === pm; });
  if (modeDef && modeDef.needIx) parseSigModeField('ixSignatureMode');

  // applyPQKey：识别 fndsa512 抗量子私钥 → 设 payload.keyType=fndsa512，
  // 并把表单公钥写入对应的 signatureMode.publicKey（服务端无法从私钥派生公钥）。
  function applyPQKey(skField, pkField, label, sigField) {
    var sk = readKeyField(skField);
    if (!sk) return;
    var kt = guessPrivateKeyType(sk);
    suppliedKeyTypes.push(kt);
    if (kt !== 'fndsa512') return;
    var pk = readKeyField(pkField);
    var existing = (payload[sigField] && typeof payload[sigField] === 'object') ? payload[sigField] : null;
    if (!pk && existing && typeof existing.publicKey === 'string' && existing.publicKey && existing.publicKey !== 'base58公钥') {
      pk = existing.publicKey.trim();
    }
    if (!pk) {
      throw new Error(label + ' 私钥为 fndsa512 抗量子格式：请填写「' + label + ' 公钥」(hex/base58，897 字节，account_generate 返回里有；服务端无法从私钥派生)');
    }
    if (!existing) {
      payload[sigField] = { type: 'pubkey', publicKey: pk };
    } else {
      existing.publicKey = pk;
    }
  }

  if (pm === 'multi_signer') {
    // multi_signer uses signers/gasPayer instead of payerPrivateKey fields.
  } else if (pm === 'split') {
    if (isSubmit) {
      var ownerSk = readKeyField('ownerPrivateKey');
      if (ownerSk) payload.ownerPrivateKey = ownerSk;
      applyPQKey('ownerPrivateKey', 'ownerPublicKey', 'owner', 'signatureMode');
    }
  } else {
    if (isSubmit) {
      var payerSk = readKeyField('payerPrivateKey');
      if (payerSk) payload.payerPrivateKey = payerSk;
      applyPQKey('payerPrivateKey', 'payerPublicKey', 'payer', 'signatureMode');
    }
  }

  if (pm === 'multi_signer') {
    var signersRaw = readField('signers');
    if (!signersRaw) {
      throw new Error('multi_signer 模式需要填写 signers（JSON 数组）');
    }
    try {
      payload.signers = JSON.parse(signersRaw);
    } catch (e) {
      throw new Error('signers JSON 解析失败: ' + e.message);
    }
    // signers 里的 fndsa512 私钥：自动补 keyType，并校验 signatureMode.publicKey 已填
    if (Array.isArray(payload.signers)) {
      payload.signers.forEach(function (s, i) {
        if (!s || !s.privateKey || guessPrivateKeyType(s.privateKey) !== 'fndsa512') return;
        if (!s.keyType) s.keyType = 'fndsa512';
        var sm = s.signatureMode;
        if (!sm || typeof sm !== 'object' || !sm.publicKey || sm.publicKey === 'base58公钥') {
          throw new Error('signers[' + i + '] 私钥为 fndsa512 抗量子格式：需在 signatureMode.publicKey 填公钥(hex/base58，897 字节)');
        }
      });
    }
    var gasPayerRaw = readField('gasPayer');
    if (gasPayerRaw) {
      try {
        payload.gasPayer = JSON.parse(gasPayerRaw);
      } catch (e) {
        throw new Error('gasPayer JSON 解析失败: ' + e.message);
      }
      if (payload.gasPayer && payload.gasPayer.privateKey && guessPrivateKeyType(payload.gasPayer.privateKey) === 'fndsa512') {
        if (!payload.gasPayer.keyType) payload.gasPayer.keyType = 'fndsa512';
      }
    }
  }
  if (modeDef && modeDef.needIx) {
    payload.ixAddress = readField('ixAddress');
    if (isSubmit) {
      var ixSk = readKeyField('ixPrivateKey');
      if (ixSk) payload.ixPrivateKey = ixSk;
      applyPQKey('ixPrivateKey', 'ixPublicKey', 'ix', 'ixSignatureMode');
    }
  }

  // 全局 keyType 仅在本次提供的私钥全部为 fndsa512 时声明；
  // 混合曲线（如经典 payer + 抗量子 ix）不传全局值，由后端按私钥形态自动识别。
  if (suppliedKeyTypes.length && suppliedKeyTypes.every(function (kt) { return kt === 'fndsa512'; })) {
    payload.keyType = 'fndsa512';
  }
}

// 收集批次中第 batchIdx 张卡片的参数（类型转换规则与单指令一致）
function collectBatchArgs(batchIdx, ix) {
  var args = {};
  var inputs = document.querySelectorAll('#idlEditorBody .idl-batch-card[data-batchix="' + batchIdx + '"] [data-argname]');
  inputs.forEach(function (inp) {
    var name = inp.getAttribute('data-argname');
    var raw = inp.value.trim();
    if (raw === '') return;
    var typeStr = '';
    if (ix.args) {
      var def = ix.args.find(function (a) { return a.name === name; });
      if (def) typeStr = def.type;
    }
    if (idlIsScalarType(typeStr)) {
      if (typeStr === 'bool' || typeStr === 'boolean') {
        args[name] = raw === 'true' || raw === '1';
      } else {
        args[name] = raw;
      }
    } else {
      try { args[name] = JSON.parse(raw); }
      catch (e) {
        throw new Error('指令 #' + (batchIdx + 1) + ' 参数 ' + name + ' 的 JSON 解析失败：' + e.message + '（请检查语法，特别是字符串是否带引号）');
      }
    }
  });
  return args;
}

// 构建多指令请求体：{ instructions: [{appName, methodName, args}...], paymentMode, ... }
function buildIDLBatchRequest() {
  if (!state.idlBatchItems.length) {
    throw new Error('批次为空，请先在左侧选择方法加入批次');
  }
  var instructions = [];
  for (var i = 0; i < state.idlBatchItems.length; i++) {
    var item = state.idlBatchItems[i];
    var app = state.idlMetadata.find(function (a) { return a.name === item.appName; });
    var ix = app && app.instructions.find(function (x) { return x.name === item.methodName; });
    if (!ix) {
      throw new Error('指令 #' + (i + 1) + ' (' + item.appName + '::' + item.methodName + ') 不存在');
    }
    instructions.push({
      appName: item.appName,
      methodName: item.methodName,
      args: collectBatchArgs(i, ix),
    });
  }
  var pm = $('idlPaymentMode') ? $('idlPaymentMode').value : 'unified_payer_all';
  var isSubmit = state.idlExecMode === 'submit';
  var payload = { instructions: instructions, paymentMode: pm };
  fillIDLPaymentPayload(payload);

  var url = isSubmit ? '/api/write/multi' : '/api/simulate/multi';
  return { method: 'POST', url: url, body: JSON.stringify(payload, null, 2) };
}

async function sendIDLRequest() {
  if (state.idlBatchMode) {
    if (!state.idlBatchItems.length) {
      showToast('批次为空，请先在左侧选择方法加入批次', 'error');
      return;
    }
  } else if (!state.currentIdlMethod) {
    showToast('请先选择 IDL 方法', 'error');
    return;
  }
  var req;
  try {
    req = buildIDLRequest();
  } catch (e) {
    showToast(e.message, 'error');
    return;
  }
  if (!req) return;
  state.loading = true;
  setIDLSendLoading(true);
  showIDLResponseLoading();
  var start = performance.now();
  try {
    var opt = { method: req.method, headers: { 'Content-Type': 'application/json' }, body: req.body };
    var resp = await apiFetch(req.url, opt);
    var duration = Math.round(performance.now() - start);
    var text = await resp.text();
    var size = new Blob([text]).size;
    var data;
    try { data = JSON.parse(text); } catch (e) { data = text; }
    displayIDLResponse(data, resp.status, duration, resp.headers, text, size);
    addIDLToHistory(req, resp.status, duration, data);
  } catch (err) {
    var d2 = Math.round(performance.now() - start);
    displayIDLError(err, d2);
    addIDLToHistory(req, 0, d2, { error: String(err) });
  } finally {
    state.loading = false;
    setIDLSendLoading(false);
  }
}

function setIDLSendLoading(loading) {
  var btn = $('idlSendBtn');
  btn.disabled = loading;
  btn.querySelector('span:last-child').textContent = loading ? '发送中...' : '发送请求';
}

function showIDLResponseLoading() {
  var sc = $('idlStatusBadge');
  sc.className = 'status-badge loading';
  sc.textContent = '请求中';
  $('idlRespTime').textContent = '--';
  $('idlRespSize').textContent = '--';
  var jp = $('tab-idl-json');
  jp.innerHTML = '';
  var overlay = el('div', { class: 'loading-overlay' });
  overlay.appendChild(el('div', { class: 'spinner' }));
  jp.appendChild(overlay);
  $('tab-idl-headers').innerHTML = '<div class="empty-state small"><p>请求中...</p></div>';
  $('tab-idl-curl').innerHTML = '<div class="empty-state small"><p>请求中...</p></div>';
}

function displayIDLResponse(data, statusCode, duration, headers, rawText, size) {
  var sc = $('idlStatusBadge');
  var statusClass = statusCode >= 200 && statusCode < 300 ? 'success' : statusCode >= 400 ? 'error' : 'warning';
  sc.className = 'status-badge ' + statusClass;
  sc.textContent = String(statusCode);
  $('idlRespTime').textContent = String(duration);
  $('idlRespSize').textContent = formatSize(size || rawText.length);

  var jp = $('tab-idl-json');
  jp.innerHTML = '';
  // Gas 信息横幅
  var gasValue = extractGasInfo(data);
  if (gasValue !== null) {
    jp.appendChild(el('div', {
      class: 'gas-info-banner',
      style: 'display:flex;align-items:center;gap:8px;padding:10px 14px;margin-bottom:12px;border-radius:4px;background:rgba(224,164,88,0.08);border:1px solid rgba(224,164,88,0.45);color:#e0a458;font-weight:600;font-size:14px;'
    },
      el('span', { text: 'GAS' , style: 'font-family:Consolas,monospace;font-size:11px;font-weight:700;letter-spacing:1px;border:1px solid rgba(224,164,88,0.45);border-radius:3px;padding:1px 6px;' }),
      el('span', { text: '费用: ' }),
      el('span', { style: 'color:#ecebe6;font-weight:700;', text: String(gasValue) })
    ));
  }
  if (typeof data === 'string') {
    jp.appendChild(el('pre', { class: 'raw-viewer', text: data || '(空响应)' }));
  } else {
    var pre = el('pre', { class: 'json-viewer' });
    pre.innerHTML = formatJSON(data);
    jp.appendChild(pre);
  }
  // rawTx panel: toggle to view raw transaction structure
  var rawTxData = null;
  if (data && typeof data === 'object') {
    if (data.data && data.data.rawTx) rawTxData = data.data.rawTx;
    else if (data.rawTx) rawTxData = data.rawTx;
  }
  if (rawTxData) {
    var rawTxBanner = el('div', {
      class: 'rawtx-banner',
      style: 'display:flex;align-items:center;gap:8px;padding:10px 14px;margin-top:12px;border-radius:4px;background:rgba(154,143,208,0.08);border:1px solid rgba(154,143,208,0.4);color:#9a8fd0;font-weight:600;font-size:14px;cursor:pointer;user-select:none;'
    },
      el('span', { text: 'rawTx' , style: 'font-family:Consolas,monospace;font-size:11px;font-weight:700;letter-spacing:0.5px;border:1px solid rgba(154,143,208,0.45);border-radius:3px;padding:1px 6px;' }),
      el('span', { text: '查看原始交易体' }),
      el('span', { style: 'margin-left:auto;color:#6c6a63;font-size:12px;', text: '点击展开' })
    );
    var rawTxContent = el('div', {
      class: 'rawtx-content',
      style: 'display:none;margin-top:8px;border-radius:4px;background:rgba(0,0,0,0.35);border:1px solid #34343c;padding:12px;'
    });
    var toggleRawTx = function () {
      var expanded = rawTxContent.style.display !== 'none';
      rawTxContent.style.display = expanded ? 'none' : 'block';
      rawTxBanner.querySelector('span:last-child').textContent = expanded ? '▶ 点击展开' : '▼ 点击折叠';
    };
    rawTxBanner.onclick = toggleRawTx;
    var rawTxPre = el('pre', { class: 'json-viewer', style: 'max-height:480px;overflow:auto;' });
    rawTxPre.innerHTML = formatJSON(rawTxData);
    rawTxContent.appendChild(rawTxPre);
    var legend = el('div', { style: 'margin-top:10px;padding:8px 10px;background:rgba(255,255,255,0.04);border-radius:6px;font-size:12px;color:#9aa3b2;line-height:1.6;' },
      el('div', { style: 'color:#e0a458;font-weight:600;margin-bottom:4px;', text: 'AuthBit 位含义' }),
      el('div', { text: 'bit0~bit61 = 签第 N 个 ix, bit63 = 付 gas (payer)' }),
      el('div', { text: '0x8000000000000000 = 只付 gas | 0x0000000000000001 = 只签 ix0 | 0x8000000000000001 = 付 gas + 签 ix0' })
    );
    rawTxContent.appendChild(legend);
    jp.appendChild(rawTxBanner);
    jp.appendChild(rawTxContent);
  }

  // Headers
  var hp = $('tab-idl-headers');
  hp.innerHTML = '';
  if (headers) {
    var tbl = el('table', { class: 'headers-table' },
      el('thead', {}, el('tr', {}, el('th', { text: 'Header' }), el('th', { text: 'Value' })))
    );
    var tb = el('tbody', {});
    var seen = {};
    headers.forEach(function (val, key) {
      var lk = key.toLowerCase();
      if (seen[lk]) return;
      seen[lk] = true;
      tb.appendChild(el('tr', {}, el('td', { text: key }), el('td', { text: val })));
    });
    tbl.appendChild(tb);
    hp.appendChild(tbl);
  } else {
    hp.appendChild(el('div', { class: 'empty-state small', text: '无响应头' }));
  }

  // cURL
  var cp = $('tab-idl-curl');
  cp.innerHTML = '';
  var req = buildIDLRequest();
  if (req) {
    cp.appendChild(el('pre', { class: 'raw-viewer', text: buildCurl(req) }));
  }

  state.idlLastResponse = { data: data, rawText: rawText, statusCode: statusCode };
}

function displayIDLError(err, duration) {
  var sc = $('idlStatusBadge');
  sc.className = 'status-badge error';
  sc.textContent = 'ERR';
  $('idlRespTime').textContent = String(duration);
  $('idlRespSize').textContent = '--';
  var msg = err && err.message ? err.message : String(err);
  $('tab-idl-json').innerHTML = '';
  $('tab-idl-json').appendChild(
    el('div', { class: 'error-box', text: '请求失败: ' + msg + '\n\n请检查:\n- 后端服务是否启动\n- 网络是否可达\n- 参数是否正确' })
  );
  $('tab-idl-headers').innerHTML = '<div class="empty-state small"><p>无响应头</p></div>';
  $('tab-idl-curl').innerHTML = '<div class="empty-state small"><p>无 cURL</p></div>';
}

// 重置 IDL 响应区（模式切换时调用）
function resetIDLResponseArea() {
  var sc = $('idlStatusBadge');
  sc.className = 'status-badge idle';
  sc.textContent = '待发送';
  $('idlRespTime').textContent = '--';
  $('idlRespSize').textContent = '--';
  $('tab-idl-json').innerHTML = '';
  $('tab-idl-json').appendChild(el('div', { class: 'empty-state small' },
    el('div', { class: 'empty-icon-wrapper small' }, svgIcon('signal', 16)),
    el('h4', { text: '等待请求' }),
    el('p', { text: '发送请求后响应结果将在此展示' })
  ));
  $('tab-idl-headers').innerHTML = '<div class="empty-state small"><p>暂无响应头数据</p></div>';
  $('tab-idl-curl').innerHTML = '<div class="empty-state small"><p>发送请求后可查看 cURL 命令</p></div>';
  state.idlLastResponse = null;
}

function switchIDLRespTab(name) {
  state.idlActiveRespTab = name;
  // 仅在 IDL 视图内切换
  var idlView = $('view-idl');
  idlView.querySelectorAll('.resp-tab').forEach(function (t) {
    t.classList.toggle('active', t.getAttribute('data-tab') === name);
  });
  idlView.querySelectorAll('.tab-pane').forEach(function (p) {
    p.classList.toggle('active', p.id === 'tab-' + name);
  });
}

function copyIDLCurl() {
  if (state.idlBatchMode) {
    if (!state.idlBatchItems.length) { showToast('批次为空，请先选择方法', 'error'); return; }
  } else if (!state.currentIdlMethod) { showToast('请先选择方法', 'error'); return; }
  var req = buildIDLRequest();
  if (!req) return;
  copyToClipboard(buildCurl(req), function () { showToast('cURL 命令已复制', 'success'); }, function () { showToast('复制失败', 'error'); });
}

function copyIDLResponse() {
  if (!state.idlLastResponse) { showToast('暂无响应数据', 'error'); return; }
  var text = typeof state.idlLastResponse.data === 'string'
    ? state.idlLastResponse.data
    : JSON.stringify(state.idlLastResponse.data, null, 2);
  copyToClipboard(text, function () { showToast('响应已复制', 'success'); }, function () { showToast('复制失败', 'error'); });
}

function downloadIDLResponse() {
  if (!state.idlLastResponse) { showToast('暂无响应数据', 'error'); return; }
  var text = state.idlLastResponse.rawText || '';
  var blob = new Blob([text], { type: 'application/json' });
  var url = URL.createObjectURL(blob);
  var a = document.createElement('a');
  a.href = url;
  a.download = 'idl-response.json';
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  URL.revokeObjectURL(url);
  showToast('响应已下载', 'success');
}

function resetIDLForm() {
  if (state.idlBatchMode) {
    // 重置：忽略快照，全部卡片回到示例/默认值
    renderIDLBatchForm(undefined, { reset: true });
    showToast('参数已重置', 'success');
    return;
  }
  if (state.currentIdlMethod) {
    renderIDLForm(state.currentIdlMethod);
    showToast('参数已重置', 'success');
  }
}

// IDL 历史记录：用合成 endpoint 对象，id 以 "idl:" 前缀标识
function addIDLToHistory(req, statusCode, duration, data) {
  var ix = state.currentIdlMethod;
  var appName = state.currentIdlApp;
  var epId, summary;
  if (state.idlBatchMode) {
    epId = 'idl-batch';
    summary = '批量打包(' + state.idlBatchItems.length + ' 条指令) ' + state.idlBatchItems.map(function (it) { return it.appName; }).filter(function (v, i, arr) { return arr.indexOf(v) === i; }).join(',');
  } else {
    epId = 'idl:' + appName + ':' + ix.name;
    summary = appName + '::' + ix.name;
  }
  state.history.unshift({
    id: Date.now(),
    endpoint: { id: epId, method: req.method, path: req.url, summary: summary },
    req: req,
    statusCode: statusCode,
    duration: duration,
    time: new Date().toLocaleTimeString('zh-CN', { hour12: false }),
    timestamp: Date.now(),
    respData: data,
    respSize: data ? new Blob([JSON.stringify(data)]).size : 0,
  });
  if (state.history.length > MAX_HISTORY) state.history.length = MAX_HISTORY;
  saveHistory();
  renderHistory();
}

// 从历史记录恢复 IDL 方法调用
function reloadIDLHistory(h) {
  var parts = h.endpoint.id.split(':');
  if (parts.length < 3) return;
  var appName = parts[1];
  var methodName = parts[2];
  switchView('idl');
  // 等待元数据加载后选中方法并恢复表单
  function restore() {
    if (!state.idlLoaded || !state.idlMetadata.length) {
      setTimeout(restore, 100);
      return;
    }
    selectIDLMethod(appName, methodName);
    // 恢复请求体到表单
    if (h.req && h.req.body) {
      try {
        var payload = JSON.parse(h.req.body);
        // 恢复 args
        if (payload.args) {
          Object.keys(payload.args).forEach(function (k) {
            var inp = document.querySelector('#idlEditorBody [data-argname="' + k + '"]');
            if (inp) {
              inp.value = typeof payload.args[k] === 'string' ? payload.args[k] : JSON.stringify(payload.args[k], null, 2);
            }
          });
        }
        // 恢复支付字段
        if (payload.paymentMode && $('idlPaymentMode')) {
          $('idlPaymentMode').value = payload.paymentMode;
          renderIDLPaymentFields();
          // 延迟填充动态生成的字段
          setTimeout(function () {
            ['payerAddress', 'payerPrivateKey', 'ownerPrivateKey', 'ixAddress', 'ixPrivateKey', 'signatureMode', 'ixSignatureMode', 'signers', 'gasPayer'].forEach(function (f) {
              if (payload[f] !== undefined) {
                var node = document.querySelector('#idlPaymentFields [data-field="' + f + '"]');
                if (node) node.value = typeof payload[f] === 'string' ? payload[f] : JSON.stringify(payload[f], null, 2);
              }
            });
            // 恢复执行模式
            if (h.req.url === '/api/write') {
              var submitRadio = document.querySelector('input[name="idlExecMode"][value="submit"]');
              if (submitRadio) { submitRadio.checked = true; onIDLExecModeChange('submit'); }
            }
          }, 50);
        }
      } catch (e) {}
    }
    // 恢复响应展示
    if (h.respData !== undefined) {
      var rawText = typeof h.respData === 'string' ? h.respData : JSON.stringify(h.respData, null, 2);
      displayIDLResponse(h.respData, h.statusCode || 0, h.duration || 0, {}, rawText, h.respSize || rawText.length);
    }
    showToast('已恢复历史请求', 'success');
  }
  restore();
}

// ===== 开源核验页脚 =====
// /api/version 自报构建指纹（commit/构建时间/二进制 SHA256/开源仓库地址），
// 仅在服务端确认仓库公开时展示核验页脚。
// 所有来自接口的字符串一律用 DOM API（textContent 等）写入，不走 innerHTML。
var ossVersionData = null;

function ossShortCommit(c) {
  return (c && c !== 'unknown') ? c.slice(0, 8) : 'unknown';
}

// 从 repoURL 提取 clone 后的目录名（末段去 .git）。
function ossRepoDirName(url) {
  try {
    var u = new URL(url);
    var segs = u.pathname.split('/').filter(Boolean);
    return segs.length ? segs[segs.length - 1].replace(/\.git$/, '') : 'repo';
  } catch (e) {
    return 'repo';
  }
}

// 指纹表的一行：dt + dd(text) + 可选复制按钮。
function ossFpRow(dl, term, value, copyable) {
  var dt = document.createElement('dt');
  dt.textContent = term;
  var dd = document.createElement('dd');
  dd.textContent = value;
  if (copyable && value && value !== 'unknown' && value !== '--') {
    var btn = document.createElement('button');
    btn.type = 'button';
    btn.className = 'oss-copy-btn';
    btn.textContent = '复制';
    btn.title = '复制 ' + term;
    btn.addEventListener('click', function () {
      copyToClipboard(value, function () {
        showToast(term + ' 已复制', 'success');
      });
    });
    dd.appendChild(document.createTextNode(' '));
    dd.appendChild(btn);
  }
  dl.appendChild(dt);
  dl.appendChild(dd);
}

// 核验步骤的一条命令行：文本 + 复制按钮（按平台注释标注）。
function ossStepCmd(li, text) {
  var code = document.createElement('code');
  code.textContent = text;
  li.appendChild(code);
  li.appendChild(document.createTextNode(' '));
  var btn = document.createElement('button');
  btn.type = 'button';
  btn.className = 'oss-copy-btn';
  btn.textContent = '复制';
  btn.addEventListener('click', function () {
    copyToClipboard(text, function () {
      showToast('命令已复制', 'success');
    });
  });
  li.appendChild(btn);
}

function renderOssFingerprint(d) {
  var dl = $('ossFingerprint');
  dl.textContent = '';
  ossFpRow(dl, 'gitCommit', d.gitCommit, true);
  ossFpRow(dl, 'gitDirty', d.gitDirty ? 'true（构建时工作区有未提交修改）' : 'false');
  ossFpRow(dl, 'buildDate', d.buildDate, false);
  ossFpRow(dl, 'goVersion', d.goVersion, false);
  ossFpRow(dl, '平台', (d.goos || '?') + '/' + (d.goarch || '?'));
  ossFpRow(dl, 'binarySHA256', d.binarySHA256, true);
  ossFpRow(dl, 'repoURL', d.repoURL, true);
}

function renderOssSteps(d) {
  var ol = $('ossSteps');
  ol.textContent = '';
  var repo = (d.repoURL && d.repoURL !== 'unknown') ? d.repoURL : '<开源仓库地址>';
  var dir = ossRepoDirName(repo);
  var commit = (d.gitCommit && d.gitCommit !== 'unknown') ? d.gitCommit : '<commit>';
  // 哈希命令按访问者浏览器所在平台给（服务端构建在容器里，与访问者平台无关）
  var isWinUser = /Win/i.test(navigator.platform || navigator.userAgent || '');

  var steps = [];
  steps.push([
    '克隆开源仓库并切换到服务端所报 commit：',
    'git clone ' + repo + ' && cd ' + dir + ' && git checkout ' + commit
  ]);
  if (d.gitDirty) {
    steps.push(['注意：服务端构建时工作区是 dirty 状态，本地按该 commit 构建的哈希可能与服务端不一致。', null]);
  }
  steps.push([
    '用与部署同构的 Docker 构建（推荐：本项目含 cgo/BLS 依赖，需相同 C 工具链产物哈希才可比对；Dockerfile 会自动戳记同一 commit）：',
    'docker compose build'
  ]);
  steps.push([
    '从镜像提取产物并计算 SHA256：',
    isWinUser
      ? 'docker create --name milon-verify milon-api-server:latest && docker cp milon-verify:/app/milon-api-server . && docker rm milon-verify && certutil -hashfile milon-api-server SHA256'
      : 'docker run --rm --entrypoint cat milon-api-server:latest /app/milon-api-server | sha256sum'
  ]);

  steps.forEach(function (s) {
    var li = document.createElement('li');
    var p = document.createElement('p');
    p.textContent = s[0];
    li.appendChild(p);
    if (s[1]) {
      ossStepCmd(li, s[1]);
    }
    ol.appendChild(li);
  });
}

async function loadVersionFooter() {
  var footer = $('ossFooter');
  var refreshMs = 300000;
  try {
    var check = await fetch('/api/repo-visibility', {cache:'no-store'});
    if (!check.ok) throw new Error('仓库状态查询失败');
    var visibility = (await check.json()).data;
    if (Number.isFinite(visibility.refreshMs)) {
      refreshMs = Math.max(1000, Math.min(refreshMs, visibility.refreshMs));
    }
    if (visibility.public !== true) {
      footer.hidden = true;
      return;
    }
    if (!footer.hidden) return;
    var resp = await fetch('/api/version');
    if (!resp.ok) throw new Error('版本查询失败');
    var body = await resp.json();
    var d = body && body.data;
    if (!d) throw new Error('响应缺少 data');
    ossVersionData = d;

    var link = $('ossRepoLink');
    if (/^https?:\/\//.test(d.repoURL)) {
      link.href = d.repoURL;
      link.textContent = d.repoURL.replace(/^https?:\/\//, '');
    } else {
      link.textContent = d.repoURL || 'unknown';
      link.removeAttribute('href');
      link.className = 'oss-repo oss-repo-plain';
    }
    $('ossCommitShort').textContent = 'commit ' + ossShortCommit(d.gitCommit);
    if (d.gitDirty) {
      $('ossDirtyBadge').style.display = '';
    }
    if (d.buildDate && d.buildDate !== 'unknown') {
      $('ossBuildDate').textContent = '构建于 ' + d.buildDate;
    }
    renderOssFingerprint(d);
    renderOssSteps(d);
    footer.hidden = false;
  } catch (err) {
    footer.hidden = true;
  } finally {
    if (footer.hidden) {
      $('ossPanel').style.display = 'none';
      $('ossToggleBtn').classList.remove('open');
    }
    setTimeout(loadVersionFooter, refreshMs);
  }
}

function toggleOssPanel() {
  var panel = $('ossPanel');
  var open = panel.style.display !== 'none';
  panel.style.display = open ? 'none' : 'block';
  $('ossToggleBtn').classList.toggle('open', !open);
}

function ossVerify() {
  var el = $('ossVerifyResult');
  el.className = 'oss-verify-result';
  if (!ossVersionData) {
    el.textContent = '✕ 版本信息未加载';
    el.classList.add('bad');
    return;
  }
  var input = ($('ossHashInput').value || '').trim().toLowerCase();
  if (!/^[0-9a-f]{64}$/.test(input)) {
    el.textContent = '✕ 请输入 64 位十六进制 SHA256';
    el.classList.add('bad');
    return;
  }
  if (ossVersionData.binarySHA256.toLowerCase() === input) {
    el.textContent = '✓ 一致：服务端二进制与你本地构建的哈希相同';
    el.classList.add('ok');
  } else {
    el.textContent = '✕ 不一致：服务端运行的可能不是该开源构建（或构建平台/环境不同）';
    el.classList.add('bad');
  }
}

function initApp() {
  $('endpointCount').textContent = String(ENDPOINTS.length);
  $('docsCount').textContent = String(ENDPOINTS.length);
  renderEndpoints();
  renderApiDocsNav();
  document.querySelectorAll('.nav-tab').forEach(function (tab) {
    tab.addEventListener('click', function () {
      switchView(tab.getAttribute('data-view'));
    });
  });
  $('endpointSearch').addEventListener('input', function (e) {
    renderEndpoints(e.target.value);
  });
  $('docsSearch').addEventListener('input', function (e) {
    renderApiDocsNav(e.target.value);
  });
  $('sdkSearch').addEventListener('input', function (e) {
    renderSdkList(e.target.value);
  });
  $('errorSearch').addEventListener('input', function (e) {
    renderErrorCodes(e.target.value);
  });
  $('sendBtn').addEventListener('click', sendRequest);
  $('resetBtn').addEventListener('click', function () {
    if (state.currentEndpoint) {
      renderParams(state.currentEndpoint);
      showToast('参数已重置', 'success');
    }
  });
  $('copyCurlBtn').addEventListener('click', copyCurl);
  $('copyRespBtn').addEventListener('click', copyResponse);
  $('downloadRespBtn').addEventListener('click', downloadResponse);
  document.querySelectorAll('.resp-tab').forEach(function (t) {
    t.addEventListener('click', function () {
      // IDL 视图内的 resp-tab 单独处理
      if (t.closest('#view-idl')) {
        switchIDLRespTab(t.getAttribute('data-tab'));
      } else {
        switchRespTab(t.getAttribute('data-tab'));
      }
    });
  });
  $('refreshBtn').addEventListener('click', function () {
    loadNetworks();
    checkHealth();
  });
  $('networkSelect').addEventListener('change', function (e) {
    switchNetwork(e.target.value);
  });
  $('historyToggle').addEventListener('click', toggleHistoryDrawer);
  $('drawerOverlay').addEventListener('click', closeHistoryDrawer);
  $('clearHistoryBtn').addEventListener('click', clearHistory);
  document.querySelectorAll('.drawer-tab').forEach(function (t) {
    t.addEventListener('click', function () {
      switchHistoryTab(t.getAttribute('data-htab'));
    });
  });
  $('exportPytestBtn').addEventListener('click', exportPytest);
  $('diffCompareBtn').addEventListener('click', openDiffModal);
  $('diffClearBtn').addEventListener('click', clearDiffSelection);
  $('diffModalCloseBtn').addEventListener('click', closeDiffModal);
  $('diffModalOverlay').addEventListener('click', closeDiffModal);
  $('uiDialogOkBtn').addEventListener('click', submitUiDialog);
  $('uiDialogCancelBtn').addEventListener('click', cancelUiDialog);
  $('uiDialogCloseBtn').addEventListener('click', cancelUiDialog);
  $('uiDialogOverlay').addEventListener('click', cancelUiDialog);
  $('uiDialogInput').addEventListener('keydown', function (e) {
    if (e.key === 'Enter') {
      e.preventDefault();
      submitUiDialog();
    }
  });
  document.querySelectorAll('.lang-tab').forEach(function (t) {
    t.addEventListener('click', function () {
      switchLang(t.getAttribute('data-lang'));
    });
  });
  // IDL Tab 事件绑定
  $('idlSearch').addEventListener('input', function (e) {
    renderIDLAppList(e.target.value);
  });
  // MCP 接入卡片（配置 JSON 填充 + 复制按钮）
  initMcpCard();
  $('idlModeSingle').addEventListener('click', function () { setIDLBatchMode('single'); });
  $('idlModeBatch').addEventListener('click', function () { setIDLBatchMode('batch'); });
  $('idlSendBtn').addEventListener('click', sendIDLRequest);
  $('idlResetBtn').addEventListener('click', resetIDLForm);
  $('idlCopyCurlBtn').addEventListener('click', copyIDLCurl);
  $('idlCopyRespBtn').addEventListener('click', copyIDLResponse);
  $('idlDownloadRespBtn').addEventListener('click', downloadIDLResponse);
  // 保存指令层初始化（saved-instructions.js）
  if (typeof initSavedInstructions === 'function') initSavedInstructions();
  document.addEventListener('keydown', function (e) {
    if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') {
      e.preventDefault();
      if (state.currentView === 'idl') {
        sendIDLRequest();
      } else {
        sendRequest();
      }
    }
    if (e.key === 'Escape') {
      if ($('uiDialog').classList.contains('open')) {
        cancelUiDialog();
      } else if ($('diffModal').classList.contains('open')) {
        closeDiffModal();
      } else if ($('historyDrawer').classList.contains('open')) {
        closeHistoryDrawer();
      }
    }
  });
  // 响应面板里 tx_hash 行的「⇄ base58」按钮（事件委托，覆盖控制台与 IDL 视图）
  document.addEventListener('click', function (e) {
    var btn = e.target.closest && e.target.closest('.txhash-convert-btn');
    if (!btn) return;
    var raw = btn.getAttribute('data-hash') || '';
    var b58 = hexToBase58(raw);
    if (!b58) {
      showToast('无法转换该哈希', 'error');
      return;
    }
    copyToClipboard(b58, function () {
      showToast('base58: ' + b58 + ' （已复制）', 'success');
    }, function () {
      showToast('base58: ' + b58, 'success');
    });
  });
  loadHistory();
  loadCollections();
  updateDiffBar();
  loadAccounts();
  loadCurrentAccount();
  updateAccountLabel();
  $('accountBtn').addEventListener('click', openAccountModal);
  $('accountModalCloseBtn').addEventListener('click', closeAccountModal);
  $('accountModalOverlay').addEventListener('click', closeAccountModal);
  loadNetworks();
  checkHealth();
  loadVersionFooter();
  $('ossToggleBtn').addEventListener('click', toggleOssPanel);
  $('ossVerifyBtn').addEventListener('click', ossVerify);
  $('ossHashInput').addEventListener('keydown', function (e) {
    if (e.key === 'Enter') ossVerify();
  });
  renderSdkList();
  renderErrorCodes();
  if (SDK_EXAMPLES.length > 0) {
    selectSdkExample(SDK_EXAMPLES[0].id);
  }
  if (ENDPOINTS.length > 0) {
    selectEndpoint(ENDPOINTS[0].id);
    selectApiDoc(ENDPOINTS[0].id);
  }
  setInterval(checkHealth, 30000);
}

document.addEventListener('DOMContentLoaded', initApp);
