# Milon devNet 链上操作 Playbook(2026-10-21 实战经验)

> 来源:一次完整实操 —— 用户私钥 → 建两个同质化代币 → 机构签发 VC → 证书绑定代币合规 → 证书直接发给代币本体。全部交易已上链验证。
> 网络:devNet(chainId 900000001),RPC `https://devnet.milonlabs.com/v1/rpc`,console API `https://milon.chuan.click`

## 0. 一页速查(遇到问题先看这里)

| 症状 | 原因 | 解法 |
|---|---|---|
| `token.Create` 报 `icon length must be 1..=512` | metadata 的 icon/uri 传了空串 | icon/uri 必须是非空字符串,填 URL |
| `AddComplianceRequirement` 报 `credential ID must decode to 16 bytes` | 传了 schema 名(如 "TokenCert1") | 必须传 `identity.CredentialId(issuer, schema)` 派生的 16 字节 base58 ID |
| 派生出的凭证 ID 仍报 `credential definition not found` | 该 schema 的定义在注册表映射失败 | 换新 schema 名,`UpdateOrganizationCapabilities` 重新登记后用新 ID(实测 TokenCert1 死活不行、TokenCert2 正常,确定性失败别硬试) |
| `vc_attestation` MCP 工具返回 `did not return structured content` | MCP 包装层输出 schema 损坏 | 直接 curl console HTTP 接口(见 §3) |
| `unified_dual_sign` 报 `duplicate signature owner` | payer 和 ix 是同一账户 | Signer 参数(subject 等)直接放进 args,用 `unified_payer_all` 单签 |
| MCP 报 `missing IDL arguments: subject (Signer)` | Signer 角色参数没显式传 | 把 subject 地址作为普通参数传进 args |
| `signatureMode.publicKey is required` | pubkey 模式没带公钥 | `{"type":"pubkey","publicKey":"<hex公钥>"}`,secp256k1 带 02/03 前缀压缩公钥 |
| `vc_flow` 30s 超时 | MCP 客户端超时,服务端仍在跑 | 等 30-60s 再重跑(幂等,已存在的自动跳过);**别**立即重试——新账户领水失败会续期 24h 冷却 |
| faucet 报 `FaucetCooldownActive` | 24h 冷却期内(失败也计时) | 只能等;先 `account_summary` 看余额,够用就跳过领水 |

## 1. 账户与密钥

- 私钥 → 地址:`util_derive_public_key`(secp256k1)→ `util_derive_address`。32 字节私钥在不同曲线派生不同地址。
- 动手前先 `account_summary`:老账户可能已有余额和 DID,免领水。
- **VC 签发方(issuer)必须用 ed25519 密钥**(链上 VC 签名只认 ed25519 / FN-DSA-512),普通用户账户 secp256k1 没问题。

本次实例(测试密钥,可复用):
- 用户(secp256k1):`b8df85…2555` → `RqcF3s4kzLQ4cJGWhsMxbJa1xMA`(DID alias chain-1221)
- 机构(ed25519):`bd9f8da6…c052b` → `3LnZY5er3p79q8ZXFFMg4XtcTZHh`(Organization,alias org3lnzy5er-2518)

## 2. 发同质化代币(token app)

每个代币一个独立密钥对(地址由它派生,该私钥必须参与交易签名):

1. `account_generate`(ed25519)× 2 → 得 token 地址 + 私钥
2. `token.Create`,**unified_dual_sign**:payer=用户(付 gas),ix=token 密钥对(签名);metadata:icon/uri 非空,decimals=6
3. `token.Mint`,unified_payer_all(owner=用户签名即可),amount 最小单位(1 token = 10^6)
4. `contract_read_multi` 批量回读 Metadata / TotalSupply / BalanceOf 验证

实例:ETN `33rCU8c1txj6cFtLwCCkPhwZaBDY`(100 万)、PIER `25k4k2nBBmJ87qRcXdWshBR6BT7A`(50 万),owner 均为用户。

## 3. VC 证书签发(机构 → 用户)

**一次到位用 `vc_flow`**(幂等,可重跑):双方领水 → 双方建 DID → issuer 注册组织(VcIssuer 角色 + schema 声明)→ 链下签发 N 张 → user 逐张披露上链 → 回读验证。

**MCP 的 vc_attestation 坏了,手动生成签名文档走 console HTTP:**

```bash
curl -sS -X POST "https://milon.chuan.click/api/util/vc-attestation" \
  -H "Content-Type: application/json" -d '{
  "issuerPrivateKey": "<ed25519私钥hex>",
  "subjectAddress": "<持证人地址base58>",
  "credentialSchema": "<schema名,须在机构声明列表里>",
  "validUntilMs": 0,
  "credentialJson": "<规范化JSON,其sha256即credential_hash>"
}'
```

响应即 `milon-vc-disclosure` 文档,取 `credential_hash`(32 字节数组转 hex)+ `issuer_signature`(hex)上链:

`identity.DiscloseVcAttestation`:subject=持证人(Signer),issuer、issuer_key_id=0、credential_schema、credential_hash、valid_until_ms、issuer_signature。链上 Ed25519 验签,签名错了报 1069。

**注意:issuer 签名的不是 hash 原文也不是 JSON 原文**(util_verify 两个都试过 invalid),必须走 console 接口生成——别自己拼签名。

## 4. 证书绑定代币(合规:收款人须持证)

1. 取正式凭证 ID:`identity.CredentialId(issuer, schema)` 视图 → 16 字节 base58
2. 若报 definition not found:机构 `UpdateOrganizationCapabilities` 重新声明 schema(会写凭证定义资源),再试;仍不行就**换新 schema 名**(已知有确定性失败的坑)
3. `token.AddComplianceRequirement`(owner 签名,unified_payer_all),credential_ids 传 base58 ID 数组
4. 验证:`token.Compliance` 视图 → `{requirements: [...]}`

语义:该代币每笔转账,链强制校验收款方持有指定 issuer + schema 的**当前有效** VC,否则 VcRequired(520)。issuer 可 `RevokeVcAttestation` / `FreezeVcAttestation` 远程掐断持证人资格。

实例:ETN、PIER 均挂 TokenCert2(`RK49YTyCLaoy5PQhaS74Qb`),用户持证可正常收付。

## 5. 证书直接发给代币本体(subject = 代币地址)

代币地址是资源账户,拿发币密钥对就能当 subject:

1. **给代币建 DID**:`identity.Create`,subject=代币(Signer,用发币密钥对),unified_dual_sign(payer=用户),subject_type="Organization",keys 放代币公钥
2. 机构先 `UpdateOrganizationCapabilities` 登记新 schema(本次用 `TokenAssetCert`)
3. console 接口生成证书:subjectAddress=**代币地址**,credentialJson 写代币身份(name/symbol/decimals/合约地址/owner)
4. `DiscloseVcAttestation`:subject=代币签名(发币密钥对),payer=用户
5. 验证:`HasValidVcFromIssuer` = true,`VcAttestationLifecycle` = Active

实例:ETN 证书 hash `b17942…71c7`(tx bf5ad668…)、PIER 证书 hash `cd55fa…041e`(tx c38a002e…),均 Active。

## 6. 交易签名模式速查

| 场景 | paymentMode | 要点 |
|---|---|---|
| 普通写(owner 自己) | `unified_payer_all` | Signer 参数放 args;signatureMode 带 hex 公钥 |
| 付 gas ≠ 执行(token.Create、代币当 subject) | `unified_dual_sign` | ix* = 执行账户,payer* = 付费账户;**两者不能相同** |
| issuer 机构操作 | `unified_payer_all` | 机构自己付 gas(机构账户要有余额,先领水) |

回读批量用 `contract_read_multi`(一次打包,返回 postcard hex 自己解码);写交易默认 `contract_write_safe`(先模拟,失败不上链)。

## 7. 实操顺序模板(复制即用)

```
account_summary(查状态,别急着领水)
→ 发币:generate×N → Create(dual_sign) → Mint(payer_all) → read_multi 验证
→ 机构:vc_flow(一次全办)/ 手动:Create DID → RegisterOrganization → console 生成签名 → Disclose
→ 合规绑定:CredentialId 派生 → AddComplianceRequirement → Compliance 回读
→ 代币本体证书:代币建 DID(dual_sign)→ UpdateOrgCapabilities 加 schema → console 生成 → 代币签名披露 → HasValidVc 回读
```
