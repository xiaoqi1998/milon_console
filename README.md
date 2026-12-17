# Milon API Server

Milon API Server 将 Milon Go SDK 封装成 RESTful HTTP API，并提供一个本地 Web 调试控制台。它适合用来快速调试链上账户、交易、合约调用、RPC 查询、faucet 领水，以及根据 IDL 动态发现可调用的 app 与方法。

## 功能概览

- 网络切换：内置 `devNet`（走代理）与 `dev-node1`..`dev-node4`（直连开发节点，同一集群），支持运行时切换当前网络。
- 合约读写：提供 `/api/read`、`/api/read/multi`、`/api/simulate`、`/api/write` 等通用合约接口。
- IDL 元数据发现：通过 `/api/idl/metadata` 暴露当前 SDK 已加载的 app、方法、参数、返回值与 signer 角色。
- 交易能力：支持交易查询、事件查询、等待确认、模拟、提交和 postcard 解析。
- 账户与密钥工具：支持账户生成、公钥派生、地址派生、签名与验签。
- 多种支付/签名模式：支持 `unified_payer_all`、`unified_dual_sign`、`unified_payer_only_gas`、`split`、`multi_signer`、`sponsored`。
- Faucet：支持领水和余额查询。
- MCP 端点：`/mcp` 提供 60 个 MCP 工具（50 个 REST 能力映射 + 9 个 scan 索引只读「链上浏览」工具 + 1 个「体检中心」`checkup` 路由工具），供 ZCode / Claude 等 AI 编程代理直连。
- 体检中心：控制台独立一级页签，六层体检（L0 环境 / L1 接口探测 / L2 链上 vs 索引三方对账 / L3 业务不变量 / L4 时间维回归 / L5 场景用例），支持手动与定时（默认 30 分钟）、历史保留 90 天；写模式须显式 `mode=write` 且仅用体检专用账户。
- Web 控制台：访问 `http://localhost:8080` 可打开调试页面。

## 快速开始

### 环境要求

- Go 1.25+
- CGO enabled
- C 编译器
  - Windows：安装 MinGW-w64，并将 `mingw64/bin` 加入 `PATH`
  - Linux：安装 `gcc`
  - macOS：执行 `xcode-select --install`

### 本地运行

```bash
go env -w CGO_ENABLED=1
go mod tidy
go run main.go
```

启动后访问：

- Web 控制台：`http://localhost:8080`
- 健康检查：`http://localhost:8080/api/health`

### Docker 运行

```bash
docker compose build
docker compose up -d
docker compose logs -f
```

停止服务：

```bash
docker compose down
```

### 更新已部署服务器

二进制与前端静态文件都烘焙在镜像里，拉取新代码后**必须重建镜像**才会生效：

```bash
git pull
docker compose build
docker compose up -d
```

更新后核对版本（页脚「开源」条与 `GET /api/version` 同源）：

```bash
curl http://localhost:8080/api/version
```

返回的 `gitCommit` 即构建所用 commit（Docker 构建靠上下文中的 `.git` 自动 VCS
戳记，见 `Dockerfile`；从无 `.git` 的源码归档构建时用
`--build-arg GIT_COMMIT=...` 兜底）。页面页脚展开「核验版本一致性」，按提示在
本地克隆开源仓库、checkout 同 commit、用 Docker 同构构建并比对 SHA256 即可验证
部署产物与开源代码一致（本项目含 cgo 依赖，跨工具链构建的哈希不具可比性，
故核验推荐走同构 Docker 构建）。

## 配置

服务通过环境变量配置。

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `SERVER_PORT` | `8080` | HTTP 服务端口 |
| `ALLOWED_ORIGINS` | `*` | CORS 允许来源 |
| `ENABLE_UTIL_SIGN` | `false` | 是否启用 `/api/util/sign` 服务端签名接口 |
| `SIGNER_PRIVATE_KEY` | 空 | 服务端签名私钥，按需使用 |
| `DEFAULT_NETWORK` | `devNet` | 默认网络，支持 `devNet`（走代理）、`dev-node1`..`dev-node4`（直连节点） |
| `MILON_RPC_URL` | 空 | 覆盖 `devNet`（代理）的 RPC 地址 |
| `MILON_DEV_NODES` | 空 | 覆盖直连节点列表，逗号分隔；第 i 项成为 `dev-node(i+1)`，条目数随列表长度变化 |
| `MILON_CHAIN_ID` | `0` | 覆盖全部内置网络的 chain id（`0` = 不覆盖，跟随 SDK 内置的 10010）。链 id 混进每笔交易/指令/授权哈希，必须与实际对话的链一致 |
| `ENABLE_BODY_LOG` | `false` | 是否记录请求体与响应体（脱敏后输出，见下方说明） |
| `MCP_AUTH_TOKEN` | 空 | `/mcp` 端点的 Bearer 鉴权令牌；为空时不鉴权 |
| `MILON_ACCOUNTS` | 空 | 自托管兜底的操作账户（raw JSON 数组，非 base64）；`X-Milon-Accounts` 请求头优先，详见 MCP 章「客户端配置操作账户」 |

示例：

```env
SERVER_PORT=8080
DEFAULT_NETWORK=devNet
ALLOWED_ORIGINS=https://your-domain.com
ENABLE_UTIL_SIGN=false
# ENABLE_BODY_LOG=true   # 开启请求/响应体日志（敏感字段自动脱敏）
# SIGNER_PRIVATE_KEY=base58_or_hex_private_key
# MILON_RPC_URL=https://dev-api.milonlabs.com/v1/rpc
# MILON_DEV_NODES=http://dev-node1.milonlabs.com:6280/v1/rpc,http://dev-node2.milonlabs.com:6280/v1/rpc
# MILON_CHAIN_ID=2
```

### 请求/响应体日志

默认日志只记录请求元数据（`requestId`、`method`、`path`、`status`、耗时等），不包含入参和返参。
设置 `ENABLE_BODY_LOG=true` 后，每条 POST/PUT/PATCH 请求会额外输出 `reqBody` 与 `respBody` 字段，方便排查参数编码、地址格式等问题。

- 敏感字段自动脱敏：`privateKey`、`private_key`、`mnemonic`、`secret`、`password`（含大小写变体）的值统一替换为 `***`。
- 每个 body 最多缓存 16KB、输出 4096 字符，超出部分截断并标注 `...(truncated)`。
- GET 请求与静态资源不记录 body。

## IDL 元数据

IDL 是这套 API 里最重要的动态发现能力。前端或调用方不需要把每个合约方法的参数写死在页面里，可以先调用 `/api/idl/metadata`，拿到当前网络 SDK 已加载的所有 IDL app，然后根据返回的 schema 动态生成表单、校验参数，并决定调用 `/api/read`、`/api/simulate` 还是 `/api/write`。

### 获取 IDL

```bash
curl http://localhost:8080/api/idl/metadata
```

返回值使用统一响应结构，核心数据在 `data` 字段中：

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": [
    {
      "appId": 1,
      "name": "demo",
      "description": "Demo app",
      "instructions": [
        {
          "name": "GetScore",
          "kind": "view",
          "handler": "get_score",
          "discriminator": 1001,
          "args": [
            {
              "name": "account",
              "type": "PublicKey",
              "role": "input"
            }
          ],
          "returns": {
            "type": "u64"
          }
        }
      ]
    }
  ],
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

### 字段说明

| 字段 | 说明 |
| --- | --- |
| `appId` | IDL app 的链上应用编号 |
| `name` | app 名称，也就是调用合约接口时的 `appName` |
| `description` | app 描述 |
| `instructions` | 当前 app 暴露的方法列表 |
| `instructions[].name` | 方法名，也就是调用合约接口时的 `methodName` |
| `instructions[].kind` | 方法类型：`view` 表示只读查询，`entry` 表示会构造交易的写入方法 |
| `instructions[].handler` | SDK/链上 handler 名称 |
| `instructions[].discriminator` | 方法判别码，用于底层指令识别 |
| `instructions[].args` | 方法参数列表 |
| `instructions[].args[].name` | 参数名，对应请求体 `args` 对象里的 key |
| `instructions[].args[].type` | 参数类型，例如 `u64`、`string`、`PublicKey`、`vec<PublicKey>` |
| `instructions[].args[].role` | 参数角色：`input` 普通入参，`signer` 签名账户，`any_signer` 多签/任一签名账户 |
| `instructions[].returns` | `view` 方法的返回类型；写入方法通常没有该字段 |
| `instructions[].sponsor` | 是否为 sponsored 方法；为 `true` 时可配合 `paymentMode: "sponsored"` |

### 如何根据 IDL 调用接口

1. 先调用 `GET /api/idl/metadata` 获取 app 和方法列表。
2. 用户选择一个 `appName` 和 `methodName`。
3. 根据 `args` 生成请求参数表单。
4. 如果 `kind` 是 `view`，调用 `/api/read` 或 `/api/read/multi`。
5. 如果 `kind` 是 `entry`，先调用 `/api/simulate` 预估执行结果和 gas，再调用 `/api/write` 提交交易。
6. 如果方法标记了 `sponsor: true`，可以使用 `paymentMode: "sponsored"`。

只读调用示例：

```json
{
  "appName": "demo",
  "methodName": "GetScore",
  "args": {
    "account": "<base58 account address>"
  }
}
```

写入调用示例：

```json
{
  "appName": "demo",
  "methodName": "SetScore",
  "args": {
    "account": "<base58 account address>",
    "score": 100
  },
  "paymentMode": "unified_payer_all",
  "payerPrivateKey": "<hex or base58 private key>",
  "payerAddress": "<base58 payer address>",
  "signatureMode": {
    "type": "pubkey",
    "publicKey": "<base58 public key>"
  }
}
```

> 私钥同时支持抗量子 **fndsa512** 格式（1281 字节完整私钥：hex 2562 位或长 base58；`/api/accounts/generate` 缺省即返回该曲线）。`keyType` 缺省时服务端会按私钥形态自动识别为 `fndsa512`；fndsa512 无法从私钥派生公钥，须显式提供 `publicKey`（897 字节，hex 或 base58，通常在 `signatureMode.publicKey` 或控制台表单的「公钥」输入框里填写）。

## API 列表

### 网络

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/network/list` | 获取可用网络列表 |
| `GET` | `/api/network/current` | 获取当前网络 |
| `POST` | `/api/network/switch` | 切换当前网络 |

### 系统

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/health` | 健康检查 |
| `GET` | `/api/chain-head` | 获取链头信息 |

### 账户

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `POST` | `/api/accounts/generate` | 生成账户 |
| `GET` | `/api/accounts/:address` | 获取账户信息 |
| `GET` | `/api/accounts/:address/resources` | 获取账户资源列表 |

### 交易

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/transactions/:hash` | 按 hash 查询交易 |
| `GET` | `/api/transactions/:hash/events` | 查询交易事件 |
| `GET` | `/api/transactions/:hash/wait` | 等待交易确认 |
| `POST` | `/api/transactions/simulate` | 模拟底层 postcard 交易 |
| `POST` | `/api/transactions/submit` | 提交底层 postcard 交易 |
| `POST` | `/api/transactions/inspect` | 解析和检查底层 postcard 交易 |

### 合约

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `POST` | `/api/read` | 调用单返回值 view 方法 |
| `POST` | `/api/read/multi` | 调用多返回值 view 方法 |
| `POST` | `/api/simulate` | 模拟合约写入交易 |
| `POST` | `/api/write` | 提交合约写入交易 |
| `POST` | `/api/write/multi-agent` | 多方签名写入 |
| `POST` | `/api/write/multisig` | 多签写入 |
| `POST` | `/api/view/single` | 底层单指令 view |
| `POST` | `/api/view/multi` | 底层多指令 view |

### RPC

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/rpc/blocks/:height` | 获取区块 |
| `GET` | `/api/rpc/resources/:hash` | 获取资源 |
| `POST` | `/api/rpc/access-value` | 获取 access value |
| `GET` | `/api/rpc/resource-paths/:hash` | 按资源 hash 查询资源路径 |

### Faucet

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `POST` | `/api/faucet/claim` | 领水 |
| `GET` | `/api/faucet/balance/:address` | 查询 MIL 余额 |

### 工具

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `POST` | `/api/util/address/derive` | 从公钥派生地址 |
| `POST` | `/api/util/key/derive-public` | 从私钥派生公钥 |
| `POST` | `/api/util/sign` | 服务端签名，需启用 `ENABLE_UTIL_SIGN=true` |
| `POST` | `/api/util/verify` | 验证签名 |
| `POST` | `/api/util/vc-attestation` | 生成 VC 凭证参数（DiscloseVcAttestation） |
| `POST` | `/api/util/mock/set` | 设置 Mock 返回内容，返回专属链接（测试用，任意 JSON） |
| `GET` | `/api/util/mock/:id` | 按 ID 返回 Mock 内容（原样返回） |

### IDL

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/idl/metadata` | 获取当前 SDK 已加载的 IDL app、方法、参数和返回值 schema |

### 体检中心（Checkup Center）

控制台「体检中心」页签对应的服务端编排接口，结果落盘 `data/checkup/`（runs/snapshots/index/schedule/cases），历史保留 3 个月（90 天），每次运行结束自动清理过期数据。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `POST` | `/api/checkup/run` | 触发一次体检 `{mode?, layers?}`；`mode` 缺省 `readonly`，写检查须显式 `write`；并发触发返回 409 及当前 runId |
| `GET` | `/api/checkup/status/:id` | 查询运行状态（running/done/interrupted）与当前层信息 |
| `GET` | `/api/checkup/latest` | 最近一次体检完整结果 |
| `GET` | `/api/checkup/runs` | 历史运行摘要列表（`?limit=20`） |
| `GET` | `/api/checkup/run/:id` | 指定运行完整结果 |
| `DELETE` | `/api/checkup/runs?before=<ms>` | 清理指定毫秒时间戳之前的运行与快照 |
| `GET` / `POST` | `/api/checkup/schedule` | 读取/设置定时体检（默认 30 分钟，只读 L0/L1/L2） |
| `GET` | `/api/checkup/matrix` | 字段级对账矩阵与盲区声明 |
| `GET` | `/api/checkup/trend` | 最近 N 次健康度趋势（`?limit=30`） |
| `GET` | `/api/checkup/snapshots` | 快照列表（`?limit=50`） |
| `GET` | `/api/checkup/diff` | 两份快照 diff（`?from&to`，缺省取最新两份） |
| `POST` | `/api/checkup/baseline` | 将某次运行设为基线 `{runId}` |
| `POST` | `/api/checkup/acceptance` | 一键验收报告 `{datasetId?}`（复用 L2 对账 + L3 不变量 + L1 抽样，返回 `{summary,sections,markdown}`） |
| `GET` / `POST` | `/api/checkup/cases` | 列出 / 新建场景用例（首次自动种入 5 条模板） |
| `PUT` / `DELETE` | `/api/checkup/cases/:id` | 更新 / 删除场景用例 |
| `POST` | `/api/checkup/cases/:id/run` | 单条运行场景用例 `{mode?}` |

六层说明：L0 环境（配置/目录/网络/SDK/时间偏移）、L1 接口（scan 探测表与本地端点/MCP 冒烟）、L2 三方对账（链上 RPC 为准对比 scan 索引，本地为第三参照，不一致等 200ms 重读一次再判脏数据/滞后）、L3 业务不变量（代币守恒、vesting oracle、SFT 聚合、合规、事件状态、授权读取；写模式含幂等重放/负例/边界 simulate，仅用 `data/checkup/accounts.json` 体检专用账户）、L4 时间维回归（快照 diff、趋势、基线、覆盖漂移）、L5 场景用例（声明式 JSON：`setup`/`call`/`assert`，用例文件在 `data/checkup/cases/`）。

## MCP

服务在同一端口内置 MCP（Model Context Protocol）端点 `/mcp`，共 **60 个 MCP 工具**：50 个把 REST 能力映射为工具，9 个 `explorer_*`「链上浏览」只读工具直连 scan 索引（`https://scan.milonlabs.com/scan-api`，可用 `MILON_SCAN_API_BASE` 覆盖），另有 1 个「体检中心」路由工具 `checkup`（`action=run/status/report/matrix/acceptance/diff/cases/trend`，对应本服务 `/api/checkup/*`）。供 ZCode、Claude 等 AI 编程代理直接以自然语言驱动链上操作。REST 映射类工具与 REST 端点一一对应，行为完全一致，完整对照表见 [API.md](API.md) 的「MCP 端点」章节；也可经 `GET /api/mcp/tools` 程序化获取工具清单（含名称/描述/分组/REST 映射，与注册表同源），或直接在 Web 控制台的「MCP 接入」页查看配置方法与可搜索的工具总览。全部 REST 类工具调用随 /mcp 请求的 X-Milon-Network 头选择网络（缺省走服务端默认网络），多用户各带各的头互不干扰；REST 侧为同名请求头。

其中 7 个为面向 AI 高频工作流的高层封装：`tx_track`（交易全链路追踪）、`idl_apps`/`idl_methods`（IDL 分页查询，避免 200KB 上下文爆炸）、`transfer_mil`（转账快捷封装）、`account_summary`（地址全景聚合）、`contract_write_safe`（先模拟再上链）、`error_lookup`（错误码翻译）。

### 启用方式

无需额外配置，`/mcp` 随服务自动可用（Streamable HTTP 传输、stateless、JSON 响应模式）：

```
http://127.0.0.1:8080/mcp
```

### 客户端配置

ZCode / Claude 通用配置片段（加入 `mcpServers` 配置后重连即可）：

```json
{
  "mcpServers": {
    "milon": { "url": "http://127.0.0.1:8080/mcp" }
  }
}
```

需要按请求指定网络时，在同一 `headers` 中携带 `X-Milon-Network`（与下方鉴权头的用法同款；缺省走服务端默认网络）：

```json
{
  "mcpServers": {
    "milon": {
      "url": "http://127.0.0.1:8080/mcp",
      "headers": { "X-Milon-Network": "devNet" }
    }
  }
}
```

连接后建议先调用 `idl_metadata` 工具发现当前可用的 app 与方法，再按需调用合约读写、账户、交易等工具。

### 客户端配置操作账户（地址即引用）

把操作账户常驻在 MCP 客户端配置里，之后所有写工具**只传地址、免传私钥**：`X-Milon-Accounts` 头的值是 `base64(JSON 数组)`，数组元素为 `{name?, address, privateKey, keyType?, publicKey?}`（上限 64 条）。

```json
{
  "mcpServers": {
    "milon": {
      "url": "http://127.0.0.1:8080/mcp",
      "headers": {
        "X-Milon-Accounts": "<base64(JSON数组)，生成方式见下>"
      }
    }
  }
}
```

base64 值由账户数组原文编码而来（bash 与 PowerShell 各一行，输出直接粘贴到上面的占位处）：

```bash
echo -n '[{"name":"main","address":"<地址>","privateKey":"<hex或base58私钥>","keyType":"ed25519"},{"name":"quantum","address":"<地址>","privateKey":"<1281字节fndsa512私钥>","keyType":"fndsa512","publicKey":"<897字节公钥>"}]' | base64 -w0
```

```powershell
[Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes('[{"name":"main","address":"<地址>","privateKey":"<hex或base58私钥>","keyType":"ed25519"},{"name":"quantum","address":"<地址>","privateKey":"<1281字节fndsa512私钥>","keyType":"fndsa512","publicKey":"<897字节公钥>"}]'))
```

字段与校验规则：

| 字段 | 必填 | 说明 |
| --- | --- | --- |
| `name` | 否 | 展示名，`account_config_list` 回显用 |
| `address` | 是 | base58 地址；数组内不可重复 |
| `privateKey` | 是 | hex 或 base58 |
| `keyType` | 否 | `secp256k1`（缺省）/ `ed25519` / `bls12381` / `fndsa512` |
| `publicKey` | fndsa512 必填 | **抗量子曲线公钥无法从私钥派生，必须显式携带**（`account_generate` 的返回里有，897 字节）；其他曲线可省，服务端派生并校验与地址、私钥的配对 |

配置有误时**所有请求**返回 400，错误信息定位到具体条目（如 `X-Milon-Accounts[2]: privateKey 与 publicKey 不配对`）。

生效行为：

- **地址即引用**：合约写/模拟七类 REST 入口（`/api/write`、`/api/write/multi`、`/api/write-safe`、`/api/simulate`、`/api/simulate/multi`、`/api/write/multi-agent`、`/api/write/multisig` 的各签名角色；MCP 侧统一经 `contract_write` 系工具的 paymentMode 覆盖），以及 `transfer_mil`（传 `fromAddress`）、`faucet_claim`、DID 全系（`did_create` 等 10 个）、`sft_flow` / `vc_flow`、`saved_instruction_execute`（send 模式）——私钥缺省时按地址自动回填对应账户私钥；**显式传私钥优先**；地址未命中则按既有错误报出并附配置账户提示。
- **脱敏核对**：MCP 工具 `account_config_list`（同源 REST 端点 `GET /api/accounts-config`）回显 name / address / keyType / 公钥指纹（sha256 前 8 hex）/ source，**永不返回私钥**。
- 不接线的入口：`bulk_transfer`（内部临时账户）、`vc_attestation`（subject 二选一语义）。

自托管单用户兜底：不配 header 时可设环境变量 `MILON_ACCOUNTS`（**raw JSON 数组原文，非 base64**）；两者同时存在时 header 优先。

安全边界：

- **零持久化**：账户只随单个请求过境解析，服务端不落盘、不跨请求共享——多用户共用一台服务互不干扰。
- **日志不落**：账户头与解析结果不进任何请求日志（`ENABLE_BODY_LOG` 记录的是请求体，不含该头）。
- **能带 header 即能签名**：该头等同于持有私钥的通道——任何能向该服务发送此头的主体都能以配置账户签名上链，请像保管私钥一样保管 mcp.json。

### 鉴权（MCP_AUTH_TOKEN）

默认不鉴权（与 REST 现状一致，适合本机/内网使用，对外暴露请设置 `MCP_AUTH_TOKEN`）。设置环境变量后，`/mcp` 要求携带 `Authorization: Bearer <token>`，不匹配返回 401：

```env
MCP_AUTH_TOKEN=your-secret-token
```

对应客户端配置需带 `headers`：

```json
{
  "mcpServers": {
    "milon": {
      "url": "http://127.0.0.1:8080/mcp",
      "headers": { "Authorization": "Bearer your-secret-token" }
    }
  }
}
```

### 日志风险提示

开启 `ENABLE_BODY_LOG=true` 后，`/mcp` 的 JSON-RPC 请求体（即工具入参）会随请求日志输出。内置脱敏只覆盖 `privateKey` / `private_key` / `mnemonic` / `secret` / `password` 等字段名，**带前缀的私钥参数（如 `payerPrivateKey`、`ownerPrivateKey`、`issuerPrivateKey`）不会被脱敏，会明文写入日志**。该特性仅供 devNet 调试排查使用，生产环境务必保持关闭，也建议 agent 只使用临时测试账户私钥。

### 超时限制

MCP 端点侧单次工具调用的回环超时为 **120s**：

- `vc_flow` 全流程需同步完成约 20 张凭证的签发与披露，devNet 上可能超过 120s 而报超时，属预期限制；
- `bulk_transfer` 为异步任务（先返回 `jobId`，再用 `bulk_transfer_status` 轮询），不受该超时影响。

## 支付模式

`/api/simulate` 和 `/api/write` 通过 `paymentMode` 指定 gas 支付与签名方式。

| paymentMode | 说明 | 适用场景 |
| --- | --- | --- |
| `unified_payer_all` | payer 支付 gas，并签署 payer 与指令权限 | 单账户支付并签名 |
| `unified_dual_sign` | payer 支付 gas，指令 signer 单独签名 | gas 支付方和业务账户不同 |
| `unified_payer_only_gas` | payer 只支付 gas，不签署指令权限 | 指令已由其他方式签名 |
| `split` | owner 自付 gas 并签署指令 | 独立账户或多签拆分场景 |
| `multi_signer` | 同一指令需要多个 signer 签署 bit0 | NFT、staking 等多 signer 场景 |
| `sponsored` | gas 由链上 sponsor pool 支付 | IDL 中标记 `sponsor: true` 的方法 |

`signatureMode` 常用格式：

```json
{
  "type": "pubkey",
  "publicKey": "<base58 or hex public key>"
}
```

多签格式：

```json
{
  "type": "multisig",
  "index": 2,
  "publicKey": "<base58 or hex public key>"
}
```

## Gas 费用

模拟和交易回执相关接口会透传 `gasCharged` 字段：

- `/api/simulate`
- `/api/transactions/simulate`
- `/api/transactions/:hash`
- `/api/transactions/:hash/wait`

对于 sponsored 交易，`gasCharged` 通常为 `0`，因为 gas 由 sponsor pool 支付。

## 项目结构

```text
milon-api-server/
├── main.go                       # 服务入口和路由注册
├── go.mod                        # Go 模块依赖，本地 replace 到 gosdk-develop
├── Dockerfile
├── docker-compose.yml
├── API.md                        # 更完整的接口文档
├── client/
│   └── network_manager.go        # 网络和 SDK client 管理
├── config/
│   └── config.go                 # 环境变量配置
├── handler/                      # API handler
│   ├── account_handler.go
│   ├── contract.go
│   ├── faucet_handler.go
│   ├── idl_handler.go
│   ├── network.go
│   ├── resource_path_handler.go
│   ├── rpc_read.go
│   ├── system_handler.go
│   ├── transaction_handler.go
│   ├── util.go
│   └── view_handler.go
├── middleware/                   # CORS 和请求日志
├── mcpserver/                    # MCP 端点（/mcp，59 个工具：50 REST 映射 + 9 scan 索引只读）
├── types/                        # 请求、响应和转换辅助类型
├── static/                       # Web 调试控制台
├── tools/
│   ├── seeder/                   # 测试数据播种器（Python）
│   ├── static_tests/             # 前端源码直抽测试（node）
│   └── ...                       # 各类探针与运维脚本
└── gosdk-develop/                # 内置 Milon Go SDK
```

## 备注

- `gosdk-develop/` 是当前项目直接依赖的本地 SDK 源码目录，`go.mod` 通过 `replace` 指向它。
- 前端测试位于 `tools/static_tests/`，运行 `node tools/static_tests/test_seed_overview.js` 之类即可；它们直接从 `static/` 抽取真实源码做断言，无需构建。
- 生产环境建议关闭 `ENABLE_UTIL_SIGN`，并将 `ALLOWED_ORIGINS` 配置为明确域名。

## 许可证

[MIT](LICENSE)

## 相关仓库

- [milon-python-sdk](https://github.com/xiaoqi1998/milon-python-sdk) — Milon Python SDK
