# MCP 执行效率 / 易用性 / 可靠性改进设计

- 日期：2026-11-30
- 起因：第三方对 milon MCP 的公开评测（ZCode 分享《评测 milon MCP 服务优劣》，评分 7.0/10）
- 目标：不是逐条照单修评测里的 8 条，而是系统性提升**执行效率、易用性、可靠性**；评测条目仅作证据来源

## 一、核实结论（评测可信度基线）

对评测的 10 条指控逐条核对代码，结论：

| # | 指控 | 核实结果 | 代码位置 |
|---|---|---|---|
| 1 | `contract_write` 三次失败、报错误导 | **属实，且是真 bug** | `handler/contract.go:167/546/567`、`handler/contract.go:1885` |
| 1b | `contract_multi` 同构 bug（自查补充，评测未提） | **属实** | `handler/contract.go:1494/1505/1521` |
| 2 | `guide(limits)` 写 `521=VcRequired` | 属实 | `mcpserver/guide.go:255` |
| 3 | 报错提示 `faucetCooldownRemainSecs` | 属实 | `handler/error_hints.go:19` |
| 4 | 签名 `type` 硬编码 `ed25519` | 属实 | `handler/contract.go:285` |
| 5 | `contract_read_multi` 回未解码 hex | 属实 | `handler/contract.go:163` |
| 6 | `idl_methods` 单方法仍回 types/errors/constants | 属实 | `handler/idl_handler.go:286` |
| 7 | CORS `*` + `AllowCredentials:true` | 属实 | `middleware/cors.go:23`、`config/config.go:29` |
| 8 | 无认证、私钥走请求体 | 属实（测试网设计选择） | `main.go:23-26` |
| 9 | `payer` 类型漂移 | **评测者误读**：`rawTx.payer` 是地址串，`tx_track.payer` 是签名索引 `*uint8`，语义本就不同 | `handler/contract.go:250`、`handler/transaction_handler.go:81` |
| 10 | `idl_metadata` 实测 296KB vs 文档 200KB | 待实测确认 | `mcpserver/guide.go:229` |

**核心根因**：`account_generate` 默认 `fndsa512`（commit `0fd81c2`），而 Go SDK 的 `FnDsa512Public` 未实现（`handler/util.go:334`），因此「有私钥即可自动派生公钥」对默认账户天然不成立。评测者三次失败全部撞在这堵墙上。

**已确认不采纳**：评测建议「把默认曲线改成 ed25519/secp256k1」与既有决定 `0fd81c2` 冲突，明确否决。

## 二、已确认的设计决策

| 决策点 | 结论 |
|---|---|
| 改造范围 | 不止评测 8 条，按「执行效率 / 易用性 / 可靠性」三主线系统推进 |
| fndsa512 政策 | **保留 fndsa512 为默认**，不推翻 `0fd81c2` |
| 公钥回查方式 | 从**链上签名者列表**回查（复用 `listOnchainSigners`） |
| 回查失败处理 | 返回**可自纠错误**（可复制 JSON 示例），绝不出现「自动派生」措辞 |
| 批次划分 | 按风险递增分四批 |
| `tx_track.payer` | 新增 `payerIndex` 同值字段，保留 `payer` 兼容 |
| `contract_multi` 同构 bug | **纳入批一**（与 `contract_write` 同源，一起修） |
| `contract_read_multi` 默认值 | **默认 `decoded`**（2026-11-30 用户拍板翻转，跳过观察期）；`view=raw` 保留原始字节出口 |
| 批四（长流程原子性） | **本期搁置**，待批一~三交付后单独立项 |

## 三、批一：主路径一次调通（可靠性 + 易用性核心）

> **实施后修正（2026-11-30 devNet 实测）**：链上公钥回查在本环境**不可用**——
> `account.ListSigners` 对**任意地址**（含存量账户 `22KH...` 与刚领水的新账户）
> 一律返回 `status 6: Account ... not found`。SDK 原生 `ListAccountSigners`
> 直连验证同样失败，故非封装层问题，而是 devNet 环境特性。
>
> **补充方案（已实施）：服务端账户缓存。** `account_generate` 时登记
> `sha256(私钥) → {publicKey, address, keyType}`，写工具缺 signatureMode 时
> 按私钥摘要查回自动补全。安全边界：**只存私钥摘要、绝不存私钥本身**；
> 仅进程内不落盘；未命中返回可自纠错误。
>
> **devNet 终极验证结果（2026-11-30 15:05）**：fndsa512 新账户，`write-safe`
> 全程**只传 payerPrivateKey + payerAddress + keyType，不传任何
> publicKey / signatureMode**，`EnsureAccount` 返回 `stage: submitted` 并上链
> （txHash `c40d63ab...`）。**评测者的「三次失败」降为「零次失败」。**
>
> 批一实际收益：
> - ✅ WriteSafe/contract_multi 模拟阶段丢私钥（真 bug）已修
> - ✅ faucet 支持直传 `publicKey`
> - ✅ 服务端缓存让 fndsa512 写操作真正一次调通（不依赖链上回查）
> - ⚠️ 链上回查代码保留（主网/修复后可用），当前仅作第二道兜底
> - ⚠️ 缓存进程内不落盘：服务重启后需重新 `account_generate` 或显式传公钥

### 问题链路

```
contract_write(safe 缺省 true)
  → POST /api/write-safe
  → WriteSafe 先构造 simReq 做模拟
  → simulateContractRequest 无 payerPrivateKey 字段（私钥在此丢失）
  → dispatchSimulate(parsePayerAndMode(..., sk=nil, ...))
  → 报「address is required…或提供私钥自动派生」   ← 用户正是照此传了私钥
  → 补 payerAddress 后仍 sk=nil
  → 报「signatureMode is required…无私钥可自动派生」 ← 仍是假话
  → 显式传 signatureMode.publicKey 才成功
```

对照 `transfer_mil`：走 `dispatchSubmit` 直通，不经模拟阶段，故一次成功。两工具行为不一致。

### 改动项

> **自查修正（2026-11-30）**：原 spec 只覆盖 `contract_write`，漏了 `contract_multi` 的同构 bug；
> 且 `transfer_mil` 不能整体复用（请求结构与缺省 keyType 不同）。以下为修正后版本。

1. **`simulateContractRequest` 补齐私钥字段**
   - 新增 `PayerPrivateKey`、`IxPrivateKey`、`OwnerPrivateKey`、`Signers[].PrivateKey`、`GasPayer.PrivateKey`
   - 位置：`handler/contract.go:167` 结构体定义
   - 注意：模拟阶段不签名上链，私钥仅用于派生公钥/地址，不参与落链

2. **`WriteSafe` 透传私钥**
   - `handler/contract.go:1885` 构造 `simReq` 时补齐上述字段

3. **`dispatchSimulate` 传入真实 `sk`**
   - `handler/contract.go:359` 起各 `paymentMode` 分支，把 `nil` 换成解析后的私钥
   - **关键约束**：私钥仅用于「派生公钥/地址」，签名路径不变，仍走
     `AddSimulateIxAndPayerSig` / `AddSimulatePayerSig`（模拟签名）。
     不得因为拿到私钥就改成真实签名，否则 `contract_simulate` 的「免私钥试跑」卖点被破坏。

4. **`contract_multi` 同构修复（原 spec 遗漏）**
   - `multiContractRequest` 已含 `PayerPrivateKey`（`handler/contract.go:942`），但
     `dispatchSimulateMulti`（`:1473`）在 `:1494/1505/1521` 仍传 `nil`。
   - `SimulateContractMulti`（`:1441`）与 `WriteContractMulti`（`:1602`）两条路径都要改为传入真实 `sk`。
   - `WriteContractMulti` 的 safe 语义若与 `WriteSafe` 对齐，需同步透传。

5. **新增 `deriveOrLookupPublicKey(sk, keyType, addr) (*crypto.PublicKey, error)` 纯函数**
   - 只负责「从私钥派生公钥，fndsa512 时回查链上」这一件事，不碰请求结构、不碰签名模式组装
   - 逻辑：
     - `secp256k1`/`ed25519`/`bls12381` → `derivePublicKeyByType`（`handler/util.go:313`）
     - `fndsa512` → `listOnchainSigners(mc, addr)` 回查：
       - 查到 1 个 → 返回该公钥
       - 查到多个 → 返回错误并列出可选 index
       - 查不到 → 返回可自纠错误
   - **不整体复用**：`transfer_mil`（`handler/transfer_mil_handler.go:23-34`）有独立
     `PublicKey` 字段、keyType 缺省 `secp256k1`（`:61`）；`contract_write` 缺省走 fndsa512 账户。
     两者请求结构不同，只共享本纯函数，各自保留原请求结构。

6. **签名模式组装复用现有 `normalizeSignatureModeForAccount`**（`handler/contract.go:735`），
   不新造并行的模式归一化逻辑。

7. **报错文案去谎言化**
   - `handler/contract.go:546`：不再暗示「有私钥即可自动派生」
   - `handler/contract.go:567`：fndsa512 场景直接给 `signatureMode` 可复制示例
   - `mcpserver/tools.go:151/190/215` schema 描述同步修正

8. **缓存 TTL 评估（风险项）**
   - `listOnchainSigners` 的 `onchainSignersTTL = 60s`（`handler/contract.go:672`），且只缓存
     「已上链」正向结果、不缓存「未上链」。
   - 刚领水（刚上链）的账户在 60s 内可能仍被判未上链——正是评测者场景。
   - **处理**：回查路径若因「未上链」失败，**绕过缓存直查一次**（或对该路径用独立短 TTL），
     避免新上链账户被缓存误判。此项须在实施时验证。

### 验证

- 单测：`handler/derive_test.go` 扩为表驱动，覆盖「只传私钥」「补地址」「显式 publicKey」「链上回查成功/失败」四类
- 单测：`WriteSafe` 模拟阶段私钥透传断言（新增 `handler/write_safe_test.go`）
- 单测：`contract_multi` 同构修复断言（`dispatchSimulateMulti` 各分支 `sk != nil`）
- 单测：`deriveOrLookupPublicKey` 纯函数单测（四曲线 × 回查三态）
- 单测：**签名仍走模拟路径**——断言 `WriteSafe` 的 `simReq` 不含真实签名产物
- 集成：devNet 真跑 `contract_write`（fndsa512 账户，`safe` 缺省），断言一次成功
- 集成：devNet 真跑 `contract_multi`（同条件）
- 回归：`contract_simulate` 不带私钥的合法路径不被破坏
- 回归：`transfer_mil` 现有 fndsa512 / secp256k1 两条用例不变
- 回归：新上链账户 60s 内回查可成功（验证缓存 TTL 修正）

## 四、批二：文档与元数据一致性

1. `mcpserver/guide.go:255` → `520=VcRequired · 521=VcPolicyRequired`
2. `handler/error_hints.go:19` → `faucetCooldownRemaining`，并注明单位毫秒
3. `mcpserver/guide.go:229`、`mcpserver/tools.go:1176` → 「约 200KB」改为实测值（起服务实测后填）
4. `handler/contract.go:285` → 签名 `type` 改用 `sig.Variant` 映射（`gosdk-develop/crypto/signature.go:96` 有 `Variant` 字段），不再硬编码
5. `handler/transaction_handler.go:81` → `txSummaryResponse` 新增 `PayerIndex *uint8`（同值），保留 `Payer` 兼容；`guide` 与 schema 补充语义说明

### 验证

- `mcpserver/guide_test.go` 增断言：guide 文本不含 `521=VcRequired`
- 新增单测：secp256k1 签名序列化后 `type == "secp256k1"`
- 新增单测：`txSummaryResponse` 同时含 `payer` 与 `payerIndex` 且值一致

## 五、批三：上下文经济性

1. **`idl_methods` 加 `include=` 参数**
   - 默认（带 `method` 时）只回 `instructions`
   - `include=types,errors,constants` 按需展开
   - 位置：`handler/idl_handler.go:565` `AppMethods`、`mcpserver/tools.go:119` `idlMethodsArgs`
   - 预期：单方法查询 18KB → ~1KB

2. **`contract_read_multi` 解码返回**
   - 新增 `view=decoded|raw`，**默认已翻转为 `decoded`（2026-11-30 用户决定）**
   - 翻转理由：裸 postcard hex 是评测认定的**功能性缺陷**而非可选风格（同一语义
     `contract_read` 回 `1000000`、`contract_read_multi` 回 `0x0200039af...`，
     AI 拿到手无法使用）。原计划的"观察一轮再翻转"由用户直接拍板跳过。
   - 兼容出口：显式 `view=raw` 保留原始字节（返回形态不变，仍是裸 hex 字符串，
     不额外包一层）；非法 view 值回落默认 `decoded` 而非报错——view 是呈现选项，
     拼错不该让整次查询失败。
   - **实现路径（自查修正）**：`BatchView` 已返回 `ViewResult.BodyBatchViewItems []*api.BatchViewItem`
     （`gosdk-develop/rpcClientV1.go:36-41`），每项 `Data []byte` 就是按请求顺序切好的单条载荷
     （`gosdk-develop/api/batchView.go:18`）。**无需自行解析 postcard 切分**，逐条调
     `pd.DecodeViewValue(methodName, item.Data)`（`gosdk-develop/provider/provider.go:1015`）即可。
   - **解码器差异（原 spec 表述不准）**：单条 `contract_read` 用 `DecodeViewData`（`:1001`，
     带 `Vec<Result>` 信封）；批量项是**无信封**载荷，必须用 `DecodeViewValue`。二者不可互换。
   - `Failure != nil` 的项原样返回错误信息，不当作解码失败
   - 保留 `view=raw` 兜底；解码失败时降级为 raw（同单条逻辑 `handler/contract.go:92-98`）
   - 位置：`handler/contract.go:117` `ReadContractMulti`、`mcpserver/tools.go:172` `contractReadMultiArgs`

### 验证

- 单测：`idl_methods(token, BalanceOf)` 响应体 < 2KB
- 单测：`contract_read_multi` decoded 返回与逐条 `contract_read` 结果一致
- 回归：`view=raw` 行为与现状一致

## 六、批四：长流程原子性（2026-11-30 定稿：先搁置）

**定稿决策：批四暂不实施**，待批一~三交付后再单独立项。

搁置理由：

- `sft_flow` 的「重跑重复生效」是**链上语义决定**（无幂等），不是应用层疏漏。
  dryRun 好做，但真正的幂等需要链端配合或本地状态机，成本远高于前三批。
- 需求边界（哪些动作算幂等单元、状态机放哪、失败续跑粒度）尚未澄清。
- 强行塞进本 spec 会让前三批的高价值改动被拖慢。

以下仅作未来立项时的备忘，本期不实现：

1. `sft_flow` / `vc_flow` / `bulk_transfer` 加 `dryRun`（只算计划、不落链）
2. 幂等键 / 断点续跑（需先与链端确认可行性）

## 七、明确不做的项

- 不改默认曲线（否决评测第 3 条建议）
- 批一~三不动鉴权 / CORS / `util_sign`（测试网设计选择；若上主网需另立专项）
- 不做无关重构

## 八、测试策略（全局）

遵循 TDD：红 → 绿 → 重构。每批：

1. 先写失败用例（断言当前 bug 行为）
2. 最小实现转绿
3. 重构 + 跑全量 `go test ./...`
4. devNet 集成验证（`SERVER_PORT=18080`，注意清 `HTTPS_PROXY` 测直连）
5. MCP 层回归：`go test ./mcpserver/`（含 `TestToolsListBudget` 红线：≤52 工具 / ≤92000 字节）
