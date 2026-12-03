# 证书过期后「更新有效期」：三条路径实测（devNet）

- **日期**：2026-11-04
- **前置**：`docs/CERT_EXPIRY_FINDINGS.md` 已证「同 (subject, schema, issuer) 披露内容不可变，过期无法原地续期(1071)」
- **问题**：证书过期了，代币 owner 想给用户**更新证书有效期**，链上到底怎么做？
- **结论**：**没有「续期」这个操作，只有「换一张证」**。而换证受两条硬约束夹击——同 issuer 加不了新 schema（满 16），所以只能**换 issuer**；且换证**只对新代币生效，旧代币必须 owner 另行改合规要求**。

复现脚本：`tools/cert_expiry/renewal.py`（判据在 `test_renewal.py` 钉死，共 15 个用例）。

## 三条路径对比

| 路径 | 做法 | 结果 |
|---|---|---|
| **A 原地续期** | 同 issuer(`22KH61`) + 同 schema(`KycCert`) 重发，只改 `valid_until_ms` | ❌ **1071** `VC attestation already exists with different immutable content` |
| **B 换 schema，同 issuer** | 给 `22KH61` 追加第 17 个 schema (`KycCertR`) | ❌ **1056** `Organization credential schema count exceeds the limit`（硬限 16，当前已 16） |
| **C 换 issuer** | 第二组织 `2ng8SSLh…` 声明新 schema `KycCert2` 并签发 1 年有效期的证 | ✅ **成功**，过期用户恢复收款资格 |

### A：为什么不能续期

`valid_until_ms` 属于「披露内容的不可变部分」。同一三元组（subject, schema, issuer）在链上只有一条记录，
任何字段变化——包括只是把有效期往后推——都被判为「内容不同」，直接 1071 拒绝。

**这不是参数问题，是模型设计**：证书一旦签发，有效期就固化。

### B：为什么同 issuer 换 schema 也走不通

组织声明的 `credential_schemas` 有 **16 个硬上限**。`22KH61` 已经是 16 个满配
（KycCert / LicenseCert / Cert01~Cert14），追加第 17 个必然 1056。

脚本在提交前就按容量预判并拦下（`preflightBlocked: true`），不发注定被拒的交易。
`UpdateOrganizationCapabilities` 是**全量替换**语义，若已满配，没有任何办法腾出空间又不丢已有 schema。

> 注意：第二个组织 `2ng8SSLh` 只有 6 个 schema（Cert15~20），有充足余量——这正是路径 C 的前提。

### C：换 issuer 才是可行解

第二组织 `2ng8SSLh…` 追加 `KycCert2` 后（现 7 个 schema，未超限），给过期用户 A1 签发 1 年有效期的
`KycCert2`：**签发成功，`HasValidVcFromIssuer = true`**，A1 重新具备收款资格。

新证书的 `CredentialId = H9u8znd644rBTLsm67Wzi`（与旧的 `Ujj6ySUQ…` 不同）。

## 关键坑：换证不等于「旧代币恢复」

新建 **ExpiryToken2 (EXP2)** `4XxSmnknTbQNUE6H2L57iF3NkegT`，合规要求设为新 `CredentialId`：

| 验证 | 结果 |
|---|---|
| A1（持新证）在 ExpiryToken2 上收款 | ✅ 模拟通过，真实 mint 成功 `15aefd18…f7d6`，余额 100 |
| A2（只持旧证，已过期）在 ExpiryToken2 上收款 | ❌ **520** 被拦 |
| **A1 在旧的 ExpiryToken 上收款** | ❌ **仍被 520 拦** |

最后一行是重点：**合规要求认的是「具体某个 CredentialId」，不是「某个人当前有没有有效证书」**。
旧代币 `ExpiryToken` 里写死的还是旧 `Ujj6ySUQ…`，新证 `H9u8znd6…` 顶替不了。

所以换 issuer 只解决了**新代币**。存量代币要跟着放开，必须 owner 显式改要求：
`AddComplianceRequirement([new_cred_id])` + 视情况 `SetComplianceMode(Any)`，
或直接 `ClearComplianceRequirements`（全局放开，见 CERT_EXPIRY_FINDINGS F 项）。

## 两个实操坑（已固化进脚本）

1. **建合规代币时 owner 自己也要持证。** 用 `KycCert2` 建 ExpiryToken2 时，owner `22KH61` 若未持该证，
   预模拟直接报 `520 VC 'KycCert2' required ... recipient: 22KH61…`。必须先给 owner 自签一张。
2. **owner 给自己发证不能用 `multi_signer`。** signer 与 gasPayer 同一地址会报
   `transaction validation failed: duplicate signature owner`；改用 `unified_payer_all` 单签即可。

## 运维决策表

证书过期后的可选动作，按代价从低到高：

| 动作 | 链上操作 | 代价 / 限制 |
|---|---|---|
| 临时放行所有人 | `ClearComplianceRequirements` | 全局放开，不追溯已发放的币 |
| 只让新证持有人收款 | `AddComplianceRequirement([new_cred_id])` + `SetComplianceMode(Any)` | 旧证仍有效的人也能收；需逐个代币改 |
| 新老证都要 | `AddComplianceRequirement([new_cred_id])` + 保持 `All` | 要求两证齐全，过渡期用户会被卡 |
| 彻底换代 | 新 issuer + 新代币 | 存量代币与余额需要迁移方案 |

**根治建议**：签发时不要用短有效期做「临时授权」；若业务需要周期续期，应**预留 schema 名额**或
**按批使用不同 schema 名**，否则 issuer 满配后只能靠轮换组织来续命。

## 复现方式

```bash
cd tools/cert_expiry
python -m pytest test_renewal.py test_scenario_lib.py -q   # 62 个用例
python renewal.py                                          # A/B/C/D 四条路径
```

状态落盘 `renewal_state.json`，报告 `renewal_report.json`。
脚本对 1071 做了幂等处理：重跑时若链上凭证已有效，判为「已签发（复用上轮结果）」，不会把成功改判成失败。
