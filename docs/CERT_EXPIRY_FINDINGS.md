# 合规代币：证书过期后的行为实测（devNet）

- **日期**：2026-11-04
- **网络**：devNet（chainId=900000001，经本地 `http://127.0.0.1:18080`）
- **问题**：一个代币要求持有证书；owner `22KH61Wc2k7NxC1JeYLw6z3TSy1t` 把币 mint 给很多人；后来这个证书过期了，这个代币会怎么样？
- **结论**：**已 mint 出去的币不会消失、不会被冻结，持有人仍能自由转出；但证书失效的地址不再能作为接收方收币（520）。且过期不可原地续期（1071）。**

复现脚本：`tools/cert_expiry/run.py`（纯逻辑与单测在 `scenario_lib.py` / `test_scenario_lib.py`，46 个用例）。

## 一、场景构造

链端有两条硬约束决定了怎么造这个场景：

1. **拒绝披露已过期凭证**（identity 1066 `VcAttestationNotCurrentlyValid`）——无法直接上链一张过期证书；
2. **同一 `(subject, schema, issuer)` 只允许一条披露，内容不可变**（1071）——过期后不能续期。

所以"过期态"只能靠：**首披露就给一个很短的未来有效期，再等它自然到期**。

| 角色 | 地址 | 证书有效期 |
|---|---|---|
| issuer / 代币 owner | `22KH61Wc2k7NxC1JeYLw6z3TSy1t` | KycCert，永久 |
| 过期组 A1 | `5nb8TEaq4JU1izWm2jvwMG7Yr8u` | KycCert，**180 秒** |
| 过期组 A2 | `345CRVcyjt6ARsQtdTU2yqBiWqrL` | KycCert，**180 秒** |
| 对照组 B1 | `KLvU9Zi7n3gYF7cw6ruNvSsmz8A` | KycCert，1 年 |

资产：新建合规代币 **ExpiryToken (EXP1)** `2dZLaUfNGk4e4RonBM2U6HrYp1x7`，
`CreateWithCompliance(credential_id = Ujj6ySUQcvNbM3Uo1wBALa)`（即 `22KH61` 签发的 KycCert）。

### 关键交易

| 步骤 | tx |
|---|---|
| 批量上链（3×DID + 3×证书披露，单笔 6 指令） | `ad1f4a52…398d` |
| 建代币 CreateWithCompliance | `19db2fa0…906c` |
| MintBatch 给 A1/A2/B1 各 1000 | `995bdc76…79ac9` |

过期前守卫（mint 成功且 `HasValidVcFromIssuer` 全为 true）通过：
A1/A2/B1 均 `vc✓ 余额 1000`。证书于 **2026-11-04 13:55:15** 到期。

> 造数细节：`CreateWithCompliance` 的 `token` 参数是 **Signer 角色**，token 账户与 owner 都要签，
> 必须用 `unified_dual_sign`（issuer 付 gas + token 签指令）；`unified_payer_all` 会报
> `instruction 0 requires signer <token地址>`。

## 二、过期后的五项实测

### A. 过期者作为接收方 → 被拦（520）

| 操作 | 结果 |
|---|---|
| owner `Mint` → A1（已过期） | **520** `VC 'KycCert' from issuer 22KH61… required for token recipient` |
| B1（有效）`Transfer` → A1（已过期） | **520**，同上 |
| owner `Mint` → B1（对照组） | 通过，`Error = null` |

**判定**：合规校验看的是**接收方当下的持证状态**，证书一过期即失去收款资格。对照组通过，
排除了"这个代币/这个 owner 本来就收不了"的干扰——因果成立。

### B. 过期者作为 sender → 仍可转出（资产未被冻结）

A1（证书已过期）把 1 枚转给 B1，**真实上链成功**：tx `397809ea…6935`。

> 该验证用 `multi_signer`（A1 签指令、issuer 付 gas）。若让 A1 当 payer，只会撞
> MIL 余额不足 513（新账户没领水），验不出合规语义——这是一个容易误判的坑。

**判定**：过期**不等于**冻结。合规策略只约束"谁能收"，不约束"谁能花"。

### C. 资产没有被回收

| 账户 | 过期前 | 过期后 | Frozen |
|---|---|---|---|
| A1 | 1000 | 998（转出 2 次各 1 枚） | 0 |
| A2 | 1000 | 1000 | 0 |
| B1 | 1000 | 1002 | 0 |

`TotalSupply`：3000 → 3000，未变化。

**判定**：证书过期不触发任何资产回收/销毁/冻结。已经发出去的币**仍归持有人所有**。

### D. 视图一致

过期组 A1：

- `DisclosedVcs.is_valid = false`，`valid_until_ms = 1793771715893`（已过）
- `HasValidVcFromIssuer = false`
- `VcAttestationCore.valid_until_ms = 1793771715893`（不可变，仍可查到原始有效期）

对照组 B1：`is_valid = true`、`HasValidVc = true`、`valid_until_ms` 在一年后。

**判定**：三处视图互相自洽，没有出现"列表说失效、校验说有效"的漂移。

### E. 过期不可原地续期（1071）

用同一 issuer、同一 schema、同 hash 重新 `DiscloseVcAttestation`（有效期改为 1 天后）：

```
1071  VC attestation already exists with different immutable content
```

**判定**：续期只能**换 schema**（新证书名）或**换 issuer**。线上运维必须提前规划：
要么给足有效期，要么预留"新 schema 轮换"通道，否则用户会卡在"过期且无法自救"。

### F. owner 可清空合规要求给存量用户解套（已实测通过）

这是过期后**唯一的链上解套手段**——owner 把代币降级为普通代币，过期者即可恢复收款。

| 步骤 | tx | 结果 |
|---|---|---|
| `ClearComplianceRequirements` | `f43a5497…1712` | 成功，`Compliance.requirements = []` |
| 回读合规策略 | — | `{mode: All, requirements: []}` |
| `Mint` → A2（过期者）→ 真实上链 | `210ed18d…b49f` | **成功确认**，A2 余额 1000 → **1007** |
| `AddComplianceRequirement` 加回 | `279b6e9a…1ed2` | 成功，`requirements` 恢复为 `[Ujj6ySUQ…]` |
| 再 `Mint` → A1（过期者） | — | **重新被拦 520** |
| A2 把清空期间收到的 5 枚转给 B1（要求已加回，A2 证书仍过期） | `77c8e9ab…888c` | **成功上链** |

**判定**：合规策略是**运行时可改、可逆**的。`Clear` → 全员放行 → `Add` 加回 → 立即恢复拦截。
所以"证书过期导致用户收不到币"在链上是**可运营**的：owner 可以临时放开、或永久降级。

⚠️ 但注意语义代价：`Clear` 是**全局**放开，所有地址都不再校验，不只是过期者；
且清空期间发出的币，加回要求后**不会被追溯**——A2 在加回后仍能把那 5 枚转出去（见上表最后一行）。
也就是说：**合规校验只发生在收款那一刻，事后不会回溯清算**。

## 三、对生产语义的启示

1. **过期不是没收资产，而是切断流入。** 持有人的存量币安全，但再也收不到这个代币；
   他要恢复收款，必须拿到新凭证（新 schema / 新 issuer）。
2. **合规只卡 recipient。** 若业务上希望"过期后也不能转出"（例如限制受监管资产外流），
   当前链端**不提供**这个能力，需要业务层自行加冻结（`token.Freeze`）或换设计。
3. **有效期是签发时的不可变属性。** 短有效期意味着一次性，无法续期。想要可续期的证书体系，
   应当给不同批次用不同 schema 名，或走 issuer 轮换。
4. **owner 有全局开关。** `ClearComplianceRequirements` / `AddComplianceRequirement` /
   `SetComplianceMode` 都可运行时改（仅 owner 签名），是给存量用户解套的唯一链上手段（F 项已实测）。
   代价是全局放开、且不追溯已发放的币。
5. **合规是「关口」不是「状态机」。** 校验只发生在 epoch 收款的那一瞬间；一旦币到账，
   后续凭证失效、策略收紧都不会回溯清算。设计受监管资产时若需要"持续合格"，必须叠加
   `Freeze` 等主动手段，不能指望合规策略自动兜底。

## 四、复现方式

```bash
cd tools/cert_expiry
python -m pytest test_scenario_lib.py -q      # 46 个纯逻辑用例
python run.py --stage all                     # 全流程（会阻塞等待 3 分钟过期）
python run.py --stage setup                   # 只造数+mint，打印过期时刻
python run.py --stage probe                   # 只做过期后取证
```

状态落盘 `cert_expiry_state.json`（幂等可重跑），报告写 `cert_expiry_report.json`。
`scenario_lib` 的 `check_valid_until_ms` 会在提交前本地复现链端 1066 的两种触发条件
（10 位秒级时间戳、已过期时间），避免把无效交易发上链。
