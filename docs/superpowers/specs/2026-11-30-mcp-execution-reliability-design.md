# MCP 执行效率 / 易用性 / 可靠性改进设计

- 日期：2026-11-30
- 起因：第三方对 milon MCP 的公开评测（ZCode 分享《评测 milon MCP 服务优劣》，评分 7.0/10）
- 目标：不是逐条照单修评测里的 8 条，而是系统性提升**执行效率、易用性、可靠性**；评测条目仅作证据来源

## 一、核实结论（评测可信度基线）

对评测的 10 条指控逐条核对代码，结论：

| # | 指控 | 核实结果 | 代码位置 |
|---|---|---|---|
| 1 | `contract_write` 三次失败、报错误导 | **属实，且是真 bug** | `handler/contract.go:167/546/567`、`handler/contract.go:1885` |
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

## 三、批一：主路径一次调通（可靠性 + 易用性核心）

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

1. **`simulateContractRequest` 补齐私钥字段**
   - 新增 `PayerPrivateKey`、`IxPrivateKey`、`OwnerPrivateKey`、`Signers[].PrivateKey`、`GasPayer.PrivateKey`
   - 位置：`handler/contract.go:167` 结构体定义
   - 注意：模拟阶段不签名上链，私钥仅用于派生公钥/地址，不参与落链

2. **`WriteSafe` 透传私钥**
   - `handler/contract.go:1885` 构造 `simReq` 时补齐上述字段

3. **`dispatchSimulate` 传入真实 `sk`**
   - `handler/contract.go:359` 起各 `paymentMode` 分支，把 `nil` 换成解析后的私钥
   - 保留「simulate 无私钥」的合法场景（`contract_simulate` 工具仍允许不传私钥）

4. **新增 `resolveSignatureModeWithFallback`**
   - 输入：`sk`、`keyType`、`addr`、显式 `sigMode`
   - 逻辑：
     - 显式 `sigMode` 优先
     - 私钥可派生（secp256k1/ed25519/bls12381）→ 派生
     - 私钥为 fndsa512 → `listOnchainSigners` 回查：
       - 查到 1 个签名者 → `MultisigKeySignatureMode{Index:0, PublicKey}`
       - 查到多个 → 明确报错并列出可选 index
       - 查不到 → 可自纠错误
   - 复用现有 `normalizeSignatureModeForAccount`（`handler/contract.go:735`）

5. **报错文案去谎言化**
   - `handler/contract.go:546`：不再暗示「有私钥即可自动派生」
   - `handler/contract.go:567`：fndsa512 场景直接给 `signatureMode` 可复制示例
   - `mcpserver/tools.go:151/190/215` schema 描述同步修正

6. **`transfer_mil` 复用同一函数**（`handler/transfer_mil_handler.go:74`），消除双路径

### 验证

- 单测：`handler/derive_test.go` 扩为表驱动，覆盖「只传私钥」「补地址」「显式 publicKey」「链上回查成功/失败」四类
- 单测：`WriteSafe` 模拟阶段私钥透传断言（新增 `handler/write_safe_test.go`）
- 集成：devNet 真跑 `contract_write`（fndsa512 账户，`safe` 缺省），断言一次成功
- 回归：`contract_simulate` 不带私钥的合法路径不被破坏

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
   - 新增 `view=decoded|raw`，默认 `decoded`
   - 按 `BatchView` 返回体逐条按 IDL 解码（参考单条 `contract_read` 的 `DecodeView` 路径 `handler/contract.go:101`）
   - 保留 `raw` 兜底（解码失败时降级，同单条逻辑）
   - 位置：`handler/contract.go:117` `ReadContractMulti`

### 验证

- 单测：`idl_methods(token, BalanceOf)` 响应体 < 2KB
- 单测：`contract_read_multi` decoded 返回与逐条 `contract_read` 结果一致
- 回归：`view=raw` 行为与现状一致

## 六、批四：长流程原子性

1. **`sft_flow` / `vc_flow` / `bulk_transfer` 加 `dryRun`**
   - 只算计划、不落链，返回将执行的指令列表
2. **幂等键 / 断点续跑**
   - 重跑不重复扣款（当前 `sft_flow` 手册自承重跑会重复生效）

> 批四需求边界尚未细化，实施前需单独澄清一轮。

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
