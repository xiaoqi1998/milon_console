# 网页端「链上浏览」功能设计（接入 scan 索引接口）

> 状态：设计稿，待确认后实施
> 日期：2026-12-16
> 数据源：scan.milonlabs.com/scan-api（43 个只读索引接口，OpenAPI: `/scan-api/docs/openapi.json`）

## 1. 定位与设计原则

现有网页控制台（static/）的 7 个一级页签是：控制台（API 调试）、IDL 方法、接口文档、SDK 示例、错误码、MCP 接入、测试数据。全部是"协议导向 / 写数据导向"——知道地址才能查，没有列表、历史、统计。

scan 接口恰好补的是"**索引读**"。本设计新增一个一级页签 **「链上浏览」**，承载所有基于索引的浏览、检索、核对场景；写入与协议调试仍留在「控制台」，两个页签互相跳转。

设计原则：

1. **浏览与调试分离**：浏览页是任务导向（找代币、看持有人、查账户资产、翻区块），不堆参数表单；要看原始请求/响应/curl 就一键跳「控制台」。
2. **一切可点**：地址、交易哈希、区块高度、代币、SFT 在浏览页内互相可跳，形成"账号 ↔ 代币 ↔ 持有人 ↔ 交易 ↔ 区块"的闭环。
3. **索引时效透明**：索引数据天然滞后、且 scan-api 实测有间歇性错误。每个数据区块独立 loading / empty / degraded（降级）三态，失败的区块显示「索引暂不可用 · 重试」而不是整页白屏；页头固定显示数据源 + 更新时间。
4. **深链可分享**：所有页面状态写进 URL hash（`#explorer/...`），刷新不丢、可直接贴给同事。
5. **复用现有视觉与组件**：深色底 + 琥珀色主色（`--accent: #e0a458`）、`seed-shell` 三栏壳体、`seed-rail` 左栏、`seed-head` 页头、`seed-kpis`/`seed-kpi` KPI 条、`seed-sec`/`seed-panel` 卡片、`seed-table` 表格、`seed-pill b-ok/b-warn/b-err` 徽标、`seed-empty` 空态。不引入新框架/新字体，纯原生 JS（与现有一致）。

## 2. 信息架构

### 2.1 顶栏

`topbar-tabs` 新增第 8 个页签（放在「测试数据」之后）：

- `data-view="explorer"`，图标：罗盘/地球，文案「**链上浏览**」

### 2.2 页内壳体（仿 `seed-shell`）

```
┌─ seed-rail（208px，左） ─┬─ seed-main（中，自适应宽） ─────────────────────┐
│ 链上浏览                 │  页头：标题 + 说明 + 右侧操作（刷新 / 更新时间） │
│ [🔍 搜索 地址/别名/代币…] │  ──────────────────────────────────────────  │
│                          │                                                │
│ ● 概览                   │  （当前子视图）                                │
│ ● 区块                   │                                                │
│ ● 账户                   │                                                │
│ ● 代币                   │                                                │
│ ● SFT                    │                                                │
│ ● 验证者                 │                                                │
│ ● DID / VC               │                                                │
│ ────────────────────     │                                                │
│ 索引源 scan.milonlabs    │                                                │
│ 更新于 12:01:02  [刷新]  │                                                │
└──────────────────────────┴────────────────────────────────────────────────┘
```

- 左栏顶部常驻搜索框（固定在 rail 内，不随页面滚动），按回车进入搜索结果视图。
- 左栏底部：数据源状态行（绿点 正常 / 黄点 降级 / 红点 不可用）+「刷新」按钮 + 当前网络提示。
- 不设右栏（宽表需要空间；`seed-shell` 的右栏任务卡不适用）。
- 移动/窄屏：左栏收起为顶部横向滚动条（与现有一致即可，不额外投入）。

### 2.3 路由表（URL hash）

| 路由 | 页面 |
| --- | --- |
| `#explorer` / `#explorer/overview` | 概览 |
| `#explorer/block/{height}` | 区块详情（缺省取链头高度） |
| `#explorer/account/{address}` | 账户详情 |
| `#explorer/token/{token}` | 代币详情 |
| `#explorer/sft/{sft}` | SFT 详情 |
| `#explorer/sft/{sft}/class/{classId}` | SFT class 下钻 |
| `#explorer/sft/{sft}/token/{tokenId}` | SFT 份额（token）下钻 |
| `#explorer/validators` | 验证者 |
| `#explorer/did` | DID / VC |
| `#explorer/search/{keyword}` | 搜索结果 |

- 用 `location.hash` 监听 + 统一 `explorerRoute()` 解析；不认识的 hash 回落 `#explorer/overview`。
- 列表的 page 不写进 hash（用页面内状态），保证 URL 干净、可贴给同事。

### 2.4 数据源→页面映射一览

| 页面 | scan 接口（相对 `/scan-api`） |
| --- | --- |
| 概览 | `/index/home_overview`、`/index/home_tps?min=30`、`/index/{account,token,tx,sft,did}/overview`、`/index/validator/overview`、`/index/token_list`、`/index/sft_list` |
| 区块 | `/index/block/{block}`、`/index/tx_list?block_height=`、回退 `/api/rpc/blocks/:height`（本地） |
| 账户 | `/index/account/{account}`、`/account/{account}/token_list`、`owned_token_list`、`holder_sft_list`、`owned_sft_list`、`token_allocation_list`、`tx_list` |
| 代币 | `/index/token_list?token=`、`/token/{token}/holder_list`、`/transfer_list`、`/tx_list` |
| SFT | `/index/sft_list?sft=`、`/sft/{sft}/class_list`、`holder_list`、`holder_stats`、`activity_list`、`token_list`、`class/{class}/token_list`、`class/{class}/holder_list`、`token/{token}/holder_list`、`token/{token}/activity_list` |
| 验证者 | `/index/validator/overview`、`active_list`、`pending_list` |
| DID / VC | `/index/did/overview`、`/index/did/vc_org_list` |
| 搜索 | `/index/search/{search}` |
| 测试数据核对（P2） | `/index/token_list`、`/index/sft_list`、`/index/account/{account}`、`/index/token/{token}/holder_list` 等 |

## 3. 页面详设

### 3.1 概览（`#explorer/overview`）

目的：进「链上浏览」的第一屏，先看清整条链的体量，再一键进到任意对象。

```
┌ 搜索 地址 / 别名 / 代币名 / SFT / 交易哈希 / 区块高度 ─────────────── [搜索] ┐
└──────────────────────────────────────────────────────────────┘
 总交易 714.57M   add24h +595M      总区块 119,353   add24h +36,627
 总账户 2,023     add24h +8         当前 TPS 7,852   历史峰值 91,527 @ #2093
 MIL 持有人 2,152                   代币 27（24h 转账 +…）  SFT 13（203 tokens / 13 holders）
 DID 2,023                           验证者 4 活跃 · epoch 87 · 总质押 4,001.6 MIL

┌ TPS 趋势（近 30 分钟，每分钟一个柱）───────────────────────────┐
│  ▁▂▅▇▅▂▁▁▃▅▆▇█▇▆▅▃▂▁▁▂▃▅▆▇                                  │
└──────────────────────────────────────────────────────────┘

代币（前 5，查看全部 →）                 SFT（前 5，查看全部 →）
 symbol 名称 | 持有人 | 转账 | 总量      名称 | Class | tokens | 持有人
```

- KPI 全部是**可点击的卡片**：点"总账户"进 `#explorer` 里对应的列表（账户列表可用 `/index/on_chain_account_list`，见 3.7 备注）；点"代币"进代币页；点"验证者"进验证者页。
- KPI 结构：左上小标签（`.l`）、大数字（`.v`）、下方副信息（`.s`，24h 增量/环比，正绿负红）。
- 12 个数据块各自独立请求聚合端点 `/api/explorer/overview`（后端一次并行拉完，任一子项失败只影响对应卡片：显示 `—` + 小叹号，悬停显示错误）。
- TPS 柱状用纯 CSS/SVG 画（`home_tps` 返回 `time[]` + `data[]`），不引入图表库。
- 页头右侧：「索引数据 · 12:01:02 更新」+「刷新」。概览页可选 30s 自动刷新（仅在该页可见时）。
- 首次加载用骨架条占位（`seed-bar` 同款脉冲）。

### 3.2 区块（`#explorer/block/{height}`）

目的：看一个区块的产出情况 + 块内交易，排障时第一站。也是用户给的示例接口 `GET /index/block/{block}` 的落地页。

```
区块 [ 高度 119353 ] [上一块] [下一块] [最新]
────────────────────────────────────────────────────────
#119353   hash ELm6FAnx…Ft5J2 [复制]    epoch 87 · slot 1073
2026-12-16 09:23:48（3 分钟前）            ← 悬停显示完整时间
┌ 交易 2       ┐┌ 成功 2      ┐┌ 失败 0      ┐┌ 转账 0      ┐┌ gas_used 4,420 ┐
块内交易                                    第 1 / 1 页 · 每页 50
┌ tx_hash ──────────────┬ 状态 ────┬ payer ──────────┬ 指令 ───────────────────┬ fee ┐
│ BwaKuX…J6Uw  [复制]   │ 成功 b-ok│ czhk…VaEnq →    │ Token.Transfer  (chip)  │ 4,357│
└───────────────────────┴──────────┴─────────────────┴─────────────────────────┴─────┘
▸ 原始区块 JSON（rpc_block_height：block_height/epoch/slot/hash/prev_hash/state_hash/tx_root/timestamp）
```

- 进入页面未带 height 时，先调本地 `/api/chain-head` 取当前高度再加载。
- 「上一块 / 下一块」只做 `height ± 1`，不依赖 hash 反查；夹紧到 `[0, chainHead]`。
- 区块头：height 大号等宽字体；hash 用地址 chip 组件（缩略 + 点击复制）；epoch、slot、时间作为 meta chips。
- 统计条来自 `/index/block/{block}` 的 `tx_count / succeeded_tx_count / failed_tx_count / transfer_count / gas_used`；失败数 > 0 时红色高亮，数字后跟"去看失败交易"（过滤块内交易列表 status=Failed）。
- 块内交易：`/index/tx_list?block_height={h}&page=&page_size=`。行字段：`tx_hash`（缩略，点击 → 交易抽屉）、`status`（Succeeded 绿 / 其他红）、`payer.address`（点击 → 账户页；有 alias 显示 alias）、`instructions[]` 渲染为 `app_name.instruction_name` chips（最多 3 个 + "+n"）、`fee`。
- **交易抽屉**（右侧滑出，不离开区块页）：交易哈希、状态、区块、时间、payer、fee、指令列表；底部三个按钮：「在控制台跟踪」→ `#console` 里 `/api/transactions/:hash/track`、「解析交易」→ `/api/transactions/:hash/parse`、「看原始 JSON」（调本地 `/api/transactions/:hash`）。
- **降级**：
  - `/index/block` 失败但本地 `/api/rpc/blocks/:height` 成功 → 区块头与「原始区块 JSON」照常显示，统计条置灰并提示「索引统计暂不可用」。
  - `/index/tx_list` 返回 `total>0` 而 `list=[]`（实测中出现的抖动）→ 显示提示条「索引交易列表暂时为空（total=11947），可重试」+「重试」按钮 +「改去 RPC 看整块 →」。
- 区块不存在（高度超出范围或 `code != 0`）：空态「未找到该区块」+ 返回最新块按钮。

### 3.3 账户（`#explorer/account/{address}`）

目的：把一个地址的资产、持仓、SFT、vesting、交易历史一屏看全——即现有 `/api/accounts/:address/summary`（余额+冻结+冷却+DID）的"索引增强版"。

```
[ 地址或别名 ______________________________ ] [查询]
 最近访问:  seed-admin-3001 · 3moqYL2x…          （localStorage 最近 8 条，可清空）

┌ (avatar) seed-admin-3001        did:milon:seed-admin-3001
│ hWLoJ6APAjPNoueZ7pdiaSJPpKb [复制]          [在控制台看 summary] [DID 文档]
│ 余额 974.16 MIL*  │ 交易数 559 │ 首笔 12-11 10:16 ↗ │ 末笔 12-16 09:13 ↗ │ 有效凭证 0
└─────────────────────────────────────────────────────────
[持仓 Token 3] [管理代币 19] [SFT 持有/拥有 1/11] [分配/归属 0] [交易历史 559]
┌ 持仓 Token ────────────────────────────────
│ 代币（名称/符号，缺则缩略地址） │ 余额 │ 操作
│ Seed Token ST03 (ST03) →       │ 40,000 │ 查看代币 →
```

- 入参支持地址；若输入的不是 27–28 位地址形态，先走搜索接口按别名解析出账户（取 account_list[0]），再进入账户页。
- 头部来自 `/index/account/{address}` 的 `mil_info`（`rpc_account.alias/avatar_uri/did_name/did`、`balance`、`tx_count`、`first_tx_*`、`last_tx_*`、`holder_valid_compliance_list`）。
  - 首笔/末笔的 `first_tx_hash / last_tx_hash` 点击开交易抽屉。
  - 余额按原生代币 6 位精度格式化；原始值放在悬停 tooltip（`*` 标注"原始值"）。
- 下方是 5 个页签（带数量角标），每个页签首次点开才加载、单独缓存，各自 loading/empty/error：

| 页签 | 数据源 | 列 / 表现 |
| --- | --- | --- |
| 持仓 Token | `account/{a}/token_list` | 名称/符号（`rpc_token_metadata`，空则缩略地址）、代币地址（→ 代币页）、余额（`token_balance`） |
| 管理代币 | `account/{a}/owned_token_list` | 名称/符号、地址、总供应 `rpc_token_supply`、合规模式标签、持有人数 `holders` → 代币页 |
| SFT | `holder_sft_list` + `owned_sft_list` | 「持有」SFT 卡片行（名称/符号、class_count、token_count、total_value → SFT 页）；「拥有/管理」读 class_count、token_count、total_supply（原 total_value）+ holders、版税、created_stamp_ms |
| 分配/归属 | `account/{a}/token_allocation_list` | 计划名 `name`、代币、总额 `total_amount`、已领 `claimed_amount`（进度条：claimed / initial_amount）、周期 `periods × period_seconds`、「可领取」徽标（`rpc_vesting_claimable > 0`） |
| 交易历史 | `account/{a}/tx_list` | 与区块页同款交易表（hash/状态/时间/指令/fee），分页；`total` 来自响应 |

- 另：如果账户页还要看"在某个 SFT 里持有哪些 token_id"，放 SFT 页的 token 下钻，不在账户页重复。
- **空态**：`mil_info == null` → 页面显示「该地址暂无交易记录（尚未被索引收录）」+ 提示核对地址（保留输入框）。
- **已知抖动**：`tx_list` 实测多次 `total>0` 而 `list=[]` → 显示与区块页相同的提示条 + 重试。
- 入口：浏览页内所有 address chip；控制台 summary 结果里的地址；测试数据总览的账号（P2 可加行内入口）。

### 3.4 代币（`#explorer/tokens` 列表，`#explorer/token/{token}` 详情）

**列表页**

```
代币  共 27 个    [过滤 名称/符号/地址 ____________ ] [刷新]
┌ icon ┬ 名称 / 符号 ──────┬ 代币地址 ────────┬ Owner ──────────┬ 持有人 ┬ 转账 ┬ 交易 ┬ 总量 ┬ 合规 ┐
│  ◯   │ Seed Token ST03   │ CvgtVC7r…y2D2 [复制]│ seed-admin-3001→│ 106   │ 7    │ 12   │ 5,059,999 │ — │
```

- 行点击 → 代币详情。`verified` 为 true 时名称后加小徽标。
- 过滤：前端过滤（共 27 个，量小），匹配 name / symbol / token / alias；无结果给空态。
- 数字用千分位；大数直接按后端给的字符串显示。

**详情页**

```
[icon] Seed Token ST03 (ST03) · 精度 2
 CvgtVC7rg75XxAHDPXrZifay2D2 [复制]   Owner hWLoJ6…pKb → seed-admin-3001   uri ↗
 总量 5,059,999 │ 持有人 106 │ 累计转账 7 │ 累计交易 12 │ 合规模式 —
 （vest_info 存在时展示：归属计划 …；compliance_requirements 展示为 chips）
[持有人 106] [转账记录 7] [交易 12]
┌ 持有人 ─────────────────────────────────── [按地址过滤 ________ ] ─┐
│ 账户（alias/短地址 → 账户页） │ 代币余额 │ 冻结 │ 占比（可选，后端算） │
│ 3moqYL2x… → seed-test03-1003   │ 90,000  │ 0    │ 84.9%              │
转账记录：
│ 时间 │ from → to（→ 账户页） │ 数量 │ tx_hash（→ 交易抽屉） │
```

- 详情数据：`/index/token_list?token={token}` 取第一项（`TokenPageListItem` 含 `holder_count / total_tx_count / total_transfer_count / compliance_* / vest_* / holder_valid_compliance_list / active_holders_24h`）。
- 列表项的 `rpc_token_metadata` 在部分接口会返回空 name/symbol（实测账户 token_list 如此）→ UI 统一兜底：`symbol || 缩略地址`，名称空则不占位。
- 持有人表：`holder_list` 返回 `account / token_balance / rpc_token_frozen / rpc_token_holder(alias…)`；占比列由后端聚合端点算 `balance/total`（没有 total 字段就省掉占比列）。
- 转账表：`transfer_list` 返回 `tx_hash / sender / to / amount / tx_stamp_ms / rpc_token_transfer_*`；`rpc_tx_block_height` 为 0 时显示「—」。
- 交易页签：`token/{token}/tx_list`（同款交易表）。
- 交互：持有人行的地址 → 账户页；转账行的 tx_hash → 交易抽屉；Owner → 账户页。

### 3.5 SFT（`#explorer/sfts` 列表，`#explorer/sft/{sft}` 详情）

**列表页**

```
SFT  共 13 个   [过滤 名称/符号/地址 _________ ] [刷新]
┌ cover ┬ 名称 / 符号 ─────┬ SFT 地址 ─────────┬ Owner ─────────┬ Class ┬ Token ┬ 持有人 ┬ 转移 ┬ 总供应 ┬ 创建时间 ┐
│  🖼   │ Seed Set 10 (SS10)│ mcHTkjhF…kwA [复制]│ seed-admin-3001→│ 10   │ 203  │ 13     │ 18   │ 207  │ 12-12  │
```

**详情页**

```
[cover] Seed Set 10 (SS10)
 mcHTkjhFRxzEUDMd7rwB6yNVkwA [复制]   Owner hWLoJ6… → seed-admin-3001   metadata ↗
 Class 7 │ Token 203 │ 持有人 13 │ 转移 18（18） │ 总供应 207 │ 创建 12-12 10:06
 持有人分布  ▁▂▃▅▂▁  1 | 2–3 | 4–10 | 11–50 | 51–100 | >100  （hover 显示人数）
[Class] [持有人] [持仓分布] [活动] [Token]
┌ Class 表 ───────────────────────────────────────────────────► 点击行 ↓
│ Class #1 │ 可转让 │ 名称 │ 22 tokens │ total 22 │ 4 holders │ 创建 12-12 10:15 │
└──────────────────────────────────────────────────────────
  ↓ Class 下钻（#explorer/sft/{sft}/class/1）
  ┌ token 列表：token_id │ 持有人数 │ total_value │ metadata（name/symbol） │ 点 token_id ↓
  └ token 下钻（#explorer/sft/{sft}/token/1）：[持有人（amount/percentage）] [活动]
```

- 详情数据来自 `/index/sft_list?sft={sft}` 第一项（2026-12-30 对照 OpenAPI/线上实测：`sft_metadata.name/symbol/cover_url/metadata/attribute`、`owner` + `owner_did`、`royalty`、`mint_authority_did / update_authority_did / freeze_authority_did`、`class_count`、`token_count`、`holders`、`transfers`、`total_supply`、`total_transfer_amounts`、`created_stamp_ms`）；`total_supply` 已取代旧 `total_value`。
- 「持有人分布」来自 `/sft/{sft}/holder_stats` 的 6 个桶（`one / two_to_three / four_to_ten / eleven_to_fifty / fifty_one_to_hundred / over_hundred`），用 6 根竖条/横条（纯 CSS 宽度百分比）画，无图表库。
- Class 表：`class_list` → `class_id / transferable / token_count / holders / created_stamp_ms / rpc_sft_class_metadata`（2026-12-30 对照 OpenAPI/线上实测：`class_list` 另含 `supply / remaining_supply / max_supply / expires_at_ms / locked`，无 `total_value`；UI 该列展示「供应量」并读 `supply`）；`transferable=false` 显示「不可转让」徽标。
- Class 下钻：`class/{class}/token_list`（`token_id / holders / supply / remaining_supply / rpc_sft_token_metadata`）+ `class/{class}/holder_list`（`holder / token_count / total_value`，别名对象实测为 `holder_did`）。
- 持有人页签：`sft/{sft}/holder_list` → 每个 holder 的 `holder / class_count / token_count / total_value / percentage` + alias（`holder_did`）。
- 活动页签：`sft/{sft}/activity_list` → `kind / transfer_kind` 徽标、`from(from_token_id) → to(to_token_id)`、`amount`、`block_height`（→ 区块页）、`tx_hash`（→ 交易抽屉）、`tx_stamp_ms`。分页每页 20/50。
- 面包屑：`SFT / Seed Set 10 / Class #1`，点前级可返回。
- 空态/降级同全局约定。

### 3.6 搜索（`#explorer/search/{keyword}`）

```
[ 地址全称 / 别名 / 代币名或符号 / SFT 名 / 交易哈希 / 区块高度 ____________ ] [搜索]
 支持：27–28 位地址精确优先；其余按 代币名 / DID 别名 / SFT 名 模糊匹配；纯数字查区块

账户 (2)
  seed-test03-1003   3moqYL2x…Zfns   余额 14,757   did:milon:seed-test03-1003   →
代币 (1)
  ◯ 名称 / 符号       CvgtVC7r…y2D2   持有人 106                              →
SFT (0)   — 不显示
交易  8M9ZjF1A…HVL5  → 交易抽屉（在控制台 track / 解析）
区块  #119353        → 区块页
```

- 一次请求 `/api/explorer/search?q=...`（代理 `/index/search/{search}`），响应字段：`account_list[]`（`account/balance/rpc_account`）、`token_list[]`（`token/holder_count/rpc_token_metadata`）、`sft_list[]`（`sft/holders/sft_metadata`）、`tx_hash`、`rpc_block_height`。
- 分节展示，空的分节不显示；全部为空 → 空态「没有找到"xxx"」+ 搜索语法提示 + 「在控制台调试」。
- 搜索框在左栏常驻；进入搜索结果页后输入框保持关键词。回车即搜；hash 写入 `#explorer/search/{encodeURIComponent(q)}`（可直接分享）。
- 注意：`search` 返回的代币元数据也可能为空（实测 `ST03` 命中项的 `rpc_token_metadata` 为空）→ 兜底显示缩略地址 + 持有人数。

### 3.7 验证者（`#explorer/validators`）

```
活跃验证者 4 │ 待生效 0 │ 当前 epoch 87 │ 轮换倒计时 00:47 │ 总质押 4,001.6 MIL（资产 M11on…）
┌ 活跃验证者 ─────────────────────────────────────────────
│ #id │ owner(alias) → │ consensus_account │ 状态 │ 总质押 │ 委托人/仓位 │ APY │ 佣金 │ 加入 epoch │
│ 1   │ …              │ …                 │ Active│ …    │ 3 / 5       │ 8.2%│ 5.0% │ 12         │
待生效（Pending Activation / Pending Exit）同表；状态列用 seed-pill
```

- 顶部 5 个 KPI 来自 `/index/validator/overview`（`active_validators / pending_validators / current_epoch / rotation_time_ms / total_staking / stake_asset`）；「轮换倒计时」按 `rotation_time_ms` 本地换算。
- 两个表来自 `active_list` / `pending_list`（`ValidatorListItem` 全字段：`validator_id / owner / consensus_account / status / total_stake / total_principal / stakers / position_count / apy / commission_rate_bps / join_epoch / exit_epoch / elapsed_days / accrued_reward / pool_id / stake_asset / allowed_staking`）。
- 佣金 `commission_rate_bps / 100` 转百分比；APY 若为小数按原样显示。
- **重要**：此接口实测最不稳（三次探测连续 7011/7021/7031）→ 整页允许"空壳 + 大号重试按钮"降级态；侧栏/概览里的验证者卡片同样允许 `—`。
- 用途：核对 staking / val.* 播种动作后的链上状态。

### 3.8 DID / VC（`#explorer/did`）

```
DID 总数 2,023    信用/凭证验证统计：schema × N …
VC 组织 1
┌ account(alias →) ─────────┬ roles ────────┬ credential_schemas ──┬ status ──┬ subject ┐
```

- 数据：`/index/did/overview`（`total_dids`、`verified_totals`）+ `/index/did/vc_org_list`（`account / roles / credential_schemas / status / rpc_did / idx_did_vc_organization.subject`）。
- `verified_totals` 是 schema 级统计对象，前端渲染为 `schema 名 → 数量` 的小表/标签云（结构未固定时按 key/value 兜底）。
- `vc_org_list` 支持 `account` 过滤 → 表上方放一个账号过滤输入框。
- 用途：看组织在不在册、角色与凭证 schema、状态；与现有 DID/VC 工具（控制台 `#did`、`/api/tool/vc-by-account`）互补。

## 4. 对现有页面的增强（不是新页签）

1. **控制台 → API 端点侧栏**新增分组「链上浏览（explorer）」，列出我们自己的 `/api/explorer/*` 代理端点（约 15 个），自动获得现有表单/发送/复制 cURL/响应 JSON 视图——方便开发者直接调、看原始返回。**不**把 scan 的 43 个原始路径全部搬进端点树（浏览页已经任务化）。
2. **`GET /api/accounts/:address/summary`** 增加 `indexed` 子对象：`tx_count / first_tx / last_tx / token_count / token_preview(前 3 个) / vesting_count / valid_vc_count`。子项失败置 null + `errors`（沿用 summary 现有约定）。控制台的 summary 返回与浏览页账户头部同源。
3. **测试数据 · 总览**新增「链上索引核对」区（P2）：按钮「核对本数据集」→ 用索引做独立断言：
   - 每个 seed 代币：本地期望持有人数（分发目标数） vs `token_list` 的 `holder_count`、`total_transfer_count`；
   - 每个 seed SFT：本地 `slotCount/tokenCount` vs `sft_list` 的 `class_count/token_count`；
   - 管理员/测试用户：`account/{a}` 的 `tx_count` > 0、余额 > 0。
   - 表现：`实体 | 类型 | 本地期望 | 索引读数 | 结果 ✅/⚠️` 表格，不符项给「去浏览页看」链接；顶部一行总结「N 项一致 / M 项有差异 / K 项索引不可用」。
4. **交叉链接**：浏览页的交易行/区块行提供「在控制台跟踪」；控制台 `/api/transactions/:hash/track`、`/api/rpc/blocks/:height` 的响应面板顶部加一个「在链上浏览打开」按钮（有 hash/height 时可见）。测试数据总览里的地址列可点击进账户页（P2 顺手）。

## 5. 后端代理设计（`/api/explorer/*`）

前端**不直连** scan-api（避免 CORS/错误形态不统一/大整数精度丢失/无缓存），统一走本地代理：

- 新文件：`client/scan_client.go`（HTTP 客户端：base URL、超时 3s、GET 1 次重试、响应 envelope 解析、`code != 0` 转错误）、`handler/explorer_handler.go`（聚合 + 透传）、`handler/explorer_handler_test.go`（httptest 打桩 scan 响应）。
- 配置：环境变量 `MILON_SCAN_API_BASE`，默认 `https://scan.milonlabs.com/scan-api`；空字符串=禁用（浏览页显示"索引未配置"）。
- 对外路径规则：scan 对外路径 = `base + 去掉 /api 的规范路径`（例：`/scan-api/index/block/1`）。
- 统一响应沿用本地 `{code, message, data}`；每个响应带 `data.meta = {source, fetchedAt, degraded, errors:[{section, code, msg}], networkMismatch}`。
- **聚合端点**（一个页面 1–2 次请求，而不是前端并发 8 个）：
  - `GET /api/explorer/overview`
  - `GET /api/explorer/block/:height?txPage=&txPageSize=` → `{block:{...BlockDetailRsp}, txs:{total,list}, rpcBlock}`（rpcBlock 走本地 RPC，失败可空）
  - `GET /api/explorer/account/:address` → `{account:{mil_info}, counts:{tokens,ownedTokens,sfts,vestings,txs}}`；列表页签走 `GET /api/explorer/account/:address/:section?page=&page_size=`，`section ∈ tokens|owned-tokens|held-sfts|owned-sfts|vestings|txs`
  - `GET /api/explorer/tokens?page=&page_size=&token=`、`GET /api/explorer/token/:token`、`.../holders`、`.../transfers`、`.../txs`
  - `GET /api/explorer/sfts?page=&page_size=&sft=`、`GET /api/explorer/sft/:sft`、`.../classes`、`.../holders`、`.../holder-stats`、`.../activities`、`.../class/:class`（tokens+holders）、`.../token/:tokenId`（holders+activities）
  - `GET /api/explorer/validators` → `{overview, active:{total,list}, pending:{total,list}}`
  - `GET /api/explorer/did?page=&page_size=&account=` → `{overview, orgs}`
  - `GET /api/explorer/search?q=`
  - `POST /api/explorer/tokens/batch`（P2，1–200 地址，代币元数据补齐）
- **容错语义**：聚合内每个子调用独立超时（3s）；失败的子项 `null` + 写进 `errors[]`，HTTP 仍 200；全部失败才 `degraded=true`。前端按 section 渲染降级。
- **缓存**：进程内极简 TTL map（overview 15s、列表 5s、详情/区块 3s）；带 `?fresh=1` 绕过（页头"刷新"按钮传）。同一 key 并发请求合并（singleflight 或简单锁）。
- **大整数**：decode 用 `json.Decoder.UseNumber`；`code` 数字与所有 > 2^53-1 的整数序列化为字符串（递归处理），前端按字符串显示/千分位，不参与 Number 运算。
- **网络**：scan 索引的是 devNet 的数据；若当前网络不是 devNet（`/api/network/current`），响应 `meta.networkMismatch=true`，浏览页顶部黄条提示「当前网络 dev-nodeX，浏览页展示的是 devNet 索引数据」。
- **MCP**（顺带）：复用同批客户端函数注册 5 个只读 MCP 工具 `explorer_account / explorer_token / explorer_sft / explorer_block / explorer_search`（不需要，可后置）。

## 6. 前端结构与组件规范

新增文件（与 seed_*.js 同风格：全局函数、无构建步骤、node 可直接加载纯函数）：

| 文件 | 职责 |
| --- | --- |
| `static/js/explorer_shell.js` | hash 路由（`explorerApplyHash / explorerRoute`）、左栏渲染与激活、子页初始化调度；共享纯函数：`explorerNum()` 千分位/大数、`explorerTime()` 相对+绝对、`explorerAddrChip()` 地址缩略+复制、`explorerPill()` 状态徽标、`explorerPager()` 分页器、`explorerDegraded()` 降级条、`explorerBig()` 精度格式化、`explorerTokenTitle()` 元数据兜底 |
| `static/js/explorer_overview.js` | 概览：KPI、TPS 柱、代币/SFT 前 5 表 |
| `static/js/explorer_block.js` | 区块页 + 交易抽屉 |
| `static/js/explorer_account.js` | 账户页 + 5 个页签 |
| `static/js/explorer_token.js` | 代币列表 + 详情 + 持有人/转账/交易页签 |
| `static/js/explorer_sft.js` | SFT 列表 + 详情 + class/持有人/活动/下钻 |
| `static/js/explorer_search.js` | 搜索结果 |
| `static/js/explorer_validator.js` | 验证者 + DID/VC（同文件两个渲染函数即可） |
| `static/js/explorer_misc` — 不建，直接并入 shell | |

- `static/index.html`：topbar 加一个 `nav-tab`；新增 `<section class="view" id="view-explorer">`（内含 rail + main 骨架，空容器由 JS 渲染）。
- `static/css/style.css`：新增 `explorer-*` 类（约 30 条规则：rail、kpi 复用 seed-kpi、table、pager、drawer、chips、banner）。
- `app.js`：`switchView('explorer')` 分支里调用 `explorerEnter()`（懒加载首屏）；全局点击地址 chip 用事件委托统一跳转。

共享交互约定：

- **加载态**：卡片/表格显示 2–3 行骨架（`@keyframes` 脉冲），不抖动布局。
- **空态**：`seed-empty` 同款，带一句原因 + 可行动按钮（重试 / 回列表）。
- **降级态**：黄色小条「索引暂不可用 · 重试」+ 灰色 `—` 占位；不弹全局 toast 打断。
- **时间**：列表显示相对时间（"3 分钟前"），hover 显示 `YYYY-MM-DD HH:mm:ss`；绝对时间用于区块头。
- **数字**：千分位；>= 1e9 的统计数用 714.57M 之类的紧凑写法（hover 全量）。余额/金额等资产数值一律完整千分位，不用紧凑写法。
- **复制**：地址 chip 点击复制并 toast「已复制」，与现有复制交互一致。
- **表单**：搜索框回车提交；区块高度输入仅接受非负整数，非法输入红边 + 提示。
- **刷新**：页头刷新按钮只重拉当前页数据（带 `fresh=1`），不整页 reload。

## 7. 已实测的风险与对策（2026-12-16 现场探测）

| 现象 | 对策 |
| --- | --- |
| `tx_list`（全局 / 按块 / 按账户）多次 `code=0`、`total` 正常但 `list=[]` | 代理层识别「total>0 且 list 空」→ 前端显示"列表暂空 + 重试"提示条；区块页同时给「回退 RPC 原始块」入口；不把它当真的空数据 |
| `POST /index/token/batch_list` 返回 `code 2082 server error` | 首版不用它做元数据补全；P2 再视修复情况接入 |
| `validator/overview|active_list|pending_list` 三次探测连续报 7011/7021/7031（此前曾成功） | 验证者页与概览卡片强降级；概览 KPI 置 `—` |
| 索引滞后于链（秒级~分钟级） | 写路径确认仍走 RPC `/transactions/:hash/track`；索引只做展示与最终核对；页头展示数据时间 |
| `rpc_token_supply` 等大整数超 JS 2^53（如 `60001004136000000`） | 代理层把超范围整数转字符串；前端按字符串处理 |
| 部分接口的 `rpc_token_metadata` 返回空 name/symbol（账户 token_list、search 命中项实测如此） | `explorerTokenTitle()` 统一兜底为缩略地址；不显示空白名 |
| scan 索引数据属于 devNet；切到 dev-node1..4 时不匹配 | `meta.networkMismatch` + 页面黄条提示；不阻断浏览 |
| scan 是公网服务，可能慢/抖 | 代理超时 3s + 重试 1 次 + 短缓存；`MILON_SCAN_API_BASE` 可配可关 |

## 8. 分期

- **P0（首版）**：代理层（scan_client + explorer_handler + 路由 + 缓存/容错）+ 一级页签「链上浏览」+ 概览、区块、账户、代币、SFT 五个页面 + 搜索 + 交易抽屉 + 全部空/降级态 + 单测。
- **P1**：验证者页、DID/VC 页；`/api/accounts/:address/summary` 增加 `indexed`；控制台端点组「链上浏览（explorer）」；控制台 ↔ 浏览页双向跳转按钮。
- **P2**：测试数据总览「链上索引核对」；`token/batch_list` 元数据补全；概览 30s 自动刷新；MCP explorer_* 工具；地址 chip 进测试数据总览。

## 9. 待确认点

1. **入口形态**：新增一级页签「链上浏览」（推荐），还是并入「测试数据」或「控制台」的一个分组？
2. **数据通路**：走本地服务端代理 `/api/explorer/*`（推荐），还是前端直连 scan-api？
3. **首版范围**：按 P0（概览+区块+账户+代币+SFT+搜索）先做（推荐），还是首版就带上验证者 / DID·VC / 测试数据核对？
## 10. 最终实施裁决与补充（2026-12-16 已落地）

- **入口**：新增一级页签「链上浏览」（位于测试数据之后）；确认「全做」，概览/区块/账户/代币/SFT/搜索/验证者/DID·VC/测试数据核对全部纳入首版（上文 P0/P1/P2 分期与代理层、待确认点均已被此裁决取代）。
- **数据通路**：前端直连 scan-api（`https://scan.milonlabs.com/scan-api`），不做 `/api/explorer/*` 服务端代理、不加控制台 explorer 代理端点组；`explorer_shell.js` 内做 5s 缓存、9s 超时、失败重试 1 次、大整数文本级解析与降级重试 UI。
- **Milon MCP 同步加强**：`mcpserver/explorer.go` 新增 9 个只读工具（分组「链上浏览」、Method=SCAN、只读+幂等、统一信封出参，scan 业务错误 code!=0 与传输失败回 `success=false`+`isError=true`，传输错误/5xx 自动重试 1 次；基址可用 `MILON_SCAN_API_BASE` 覆盖，默认 `https://scan.milonlabs.com/scan-api`）：
  - `explorer_overview`（part=home/tps/token/sft/tx/account/validator/did/tx_daily/token_daily/transfer_daily/sft_token_daily）
  - `explorer_search`（q）
  - `explorer_block`（height）
  - `explorer_account`（address + view=info/token_list/owned_token_list/holder_sft_list/owned_sft_list/token_allocation_list/tx_list/sft_holder_tokens）
  - `explorer_token`（view=list/info/holders/transfers/txs；info 从 token_list 精确匹配）
  - `explorer_sft`（view=list/info/classes/holders/holder_stats/activities/tokens/class_holders/class_tokens/token_holders/token_activities；info 从 sft_list 精确匹配）
  - `explorer_validators`（view=overview/active/pending）
  - `explorer_did`（view=overview/vc_orgs）
  - `explorer_list`（type=tx/onchain_accounts/mil_holders）
- MCP 工具总数 50 → 59；`tools/list` 红线随之上调为 ≤62 个 / ≤110000B（实测 105,582B）；`guide` overview 页同步补充「链上浏览」小节并递增手册版本至 `2026.12.16`。
