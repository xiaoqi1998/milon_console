# Milon API Server 接口文档

## 概述

Milon API Server 将 Milon Go SDK 封装为一组 RESTful HTTP 接口，提供网络管理、账户管理、交易查询与提交、合约读写、RPC 访问、水龙头领水、密钥工具以及 IDL 元数据发现等能力，共计 **62** 个端点。

- **Base URL**: `http://localhost:8080`
- **默认端口**: `8080`（可通过环境变量 `SERVER_PORT` 修改）
- **默认网络**: `devNet`（可通过环境变量 `DEFAULT_NETWORK` 修改，支持 `devNet`、`dev-node1`..`dev-node4`）
- **Content-Type**: `application/json`（POST 请求需携带）
- **CORS**: 默认允许所有来源（可通过环境变量 `ALLOWED_ORIGINS` 配置）

### 环境变量配置

| 变量名 | 默认值 | 说明 |
| --- | --- | --- |
| `SERVER_PORT` | `8080` | 服务监听端口 |
| `ALLOWED_ORIGINS` | `*` | 允许的跨域来源 |
| `ENABLE_UTIL_SIGN` | `false` | 是否启用 `/api/util/sign` 签名接口 |
| `DEFAULT_NETWORK` | `devNet` | 默认网络 |
| `MILON_RPC_URL` | (空) | 自定义 RPC 地址 |
| `MILON_DEV_NODES` | (空) | 覆盖直连节点列表（逗号分隔）；第 i 项成为 `dev-node(i+1)` |
| `MILON_CHAIN_ID` | `0` | 覆盖全部内置网络的链 ID（`0` = 不覆盖，跟随 SDK 内置的 10010） |
| `MILON_ACCOUNTS` | (空) | 自托管兜底的操作账户（raw JSON 数组原文，非 base64）；请求头 `X-Milon-Accounts` 优先，详见「操作账户与地址即引用」 |

---

## 通用说明

### 网络选择（请求级）

除服务端默认网络外，任何链上端点都可通过请求头指定本次请求的网络：

```bash
curl -H 'X-Milon-Network: devNet' http://localhost:8080/api/chain-head
```

- 头缺失：走**服务端默认网络**（启动配置，或 `POST /api/network/switch` 最近所设）——与历史行为一致。
- 头为已知网络名（`devNet` / `dev-node1`..`dev-node4`，未来 `mainNet`）：该次请求路由到对应网络，client 按网缓存复用。
- 头为未知网络名：返回 400（`ERR_INVALID_PARAMETER`），message 指明未知名。
- 多用户共享同一 server 时各带各的头，互不影响；`network_switch` 只改默认网络，不再影响显式指定网络的请求。
- MCP 侧等价能力：对 /mcp 请求携带 X-Milon-Network 头（客户端在 mcpServers 配置的 headers 中设置），效果与 REST 相同。

### 操作账户与地址即引用（X-Milon-Accounts，请求级）

任何请求都可携带 `X-Milon-Accounts` 头声明一组操作账户；此后**全部需要私钥的入口都可以只传地址、免传私钥**（地址即引用）。

- **头格式**：`base64(JSON 数组)`，数组元素 `{name?, address, privateKey, keyType?, publicKey?}`（上限 64 条）：

```bash
curl -H 'X-Milon-Accounts: <base64>' -X POST http://localhost:8080/api/write -d '{...}'
```

- **字段**：`keyType` 四选一（`secp256k1` 缺省 / `ed25519` / `bls12381` / `fndsa512`）；`fndsa512`（抗量子）**必须显式携带 `publicKey`**（897 字节，`account_generate` 的返回里有；Go 无法从私钥派生）；其他曲线公钥可省，服务端从私钥派生。
- **校验**（任一失败整包拒绝，**所有端点**返回 400 且错误定位到条目，如 `X-Milon-Accounts[2]: ...`）：地址合法且数组内唯一（归一后比对）、keyType 受支持、私钥可解析、公钥↔地址一致、私钥↔公钥同曲线配对（fndsa512 豁免）。
- **地址即引用生效范围**：合约写/模拟七入口（`/api/write`、`/api/write/multi`、`/api/write-safe`、`/api/simulate`、`/api/simulate/multi`、`/api/write/multi-agent`、`/api/write/multisig` 的各签名角色）、`/api/tool/transfer-mil`（传 `fromAddress`）、`/api/faucet/claim`、DID 全系 10 个写端点、`/api/tool/sft-flow`、`/api/tool/vc-flow`、`/api/saved-instructions/{id}/execute`（send 模式）——私钥参数缺省且地址命中配置账户时自动回填私钥/公钥/keyType/签名模式；**显式传私钥优先**（单次意图覆盖常驻配置）；未命中则按既有必填校验报 400，错误文案附配置账户提示。
- **不接线的入口**：`/api/tool/bulk-transfer`（内部临时账户自管私钥）、`/api/util/vc-attestation`（subject 私钥/地址二选一语义，回填无增益）。
- **env 兜底**：自托管单用户可设 `MILON_ACCOUNTS`（raw JSON 数组原文，非 base64）；头与 env 同时存在时头优先，错误文案按真实来源定位（`X-Milon-Accounts[i]` / `MILON_ACCOUNTS[i]`）。
- **安全边界**：账户仅随单个请求过境解析——服务端**零持久化、零跨请求共享**（多用户共用一台服务互不串），日志不落账户头与私钥；该头等同于持有私钥的通道，请像保管私钥一样保管它。
- **脱敏核对**：`GET /api/accounts-config`（MCP 工具 `account_config_list` 同源）回显本请求携带的账户（name/address/keyType/公钥指纹/source），永不返回私钥。

### 统一响应格式

所有接口均返回统一的 JSON 结构，包含以下字段：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `success` | bool | 请求是否成功 |
| `code` | int | 业务状态码，`0` 表示成功，其余为错误码 |
| `message` | string | 状态描述信息 |
| `data` | any | 响应数据，失败时可能为错误详情 |
| `timestamp` | string | 服务器时间戳（RFC3339 格式） |

**成功响应示例：**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": {
    "chainId": 2,
    "blockHeight": 12345
  },
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

**失败响应示例：**

```json
{
  "success": false,
  "code": 400,
  "message": "invalid request body",
  "data": "EOF",
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

### 支付模式说明

合约模拟（`/api/simulate`）与写入（`/api/write`）接口支持 6 种支付模式，通过 `paymentMode` 字段指定：

| 支付模式 | 值 | 说明 | 适用场景 |
| --- | --- | --- | --- |
| 统一支付-全签 | `unified_payer_all` | 付款方支付 gas 并签署所有指令 | 单一账户支付并签名 |
| 统一支付-双签 | `unified_dual_sign` | 付款方支付 gas，指令账户单独签名 | 付款方与指令发起方不同 |
| 统一支付-仅 gas | `unified_payer_only_gas` | 付款方仅支付 gas，不签署指令 | 指令由其他方式签名 |
| 拆分支付 | `split` | 所有者（owner）同时支付 gas 并签署指令 | 多签账户场景 |
| 多签名者 | `multi_signer` | 同一指令被多个账户签 bit0（指令执行授权） | NFT CreateUnique/CreateBatch、Staking CreateValidator 等多签场景 |
| 赞助交易 | `sponsored` | 用于 IDL 中标记 `sponsor: true` 的方法，gas 由链上赞助池支付 | demo.SponsorWithoutRegister、demo.ClaimSponsoredScore 等 |

### signatureMode 格式

`signatureMode` 用于指定账户签名方式，支持以下两种格式：

**公钥签名模式（pubkey）：**

```json
{
  "type": "pubkey",
  "publicKey": "<base58 或 hex 公钥>"
}
```

**多签模式（multisig）：**

```json
{
  "type": "multisig",
  "index": 2,
  "publicKey": "<base58 或 hex 公钥>"
}
```

| 字段 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- |
| `type` | string | 缺省 `pubkey` | 签名类型：`pubkey` 或 `multisig`（缺省/空串按 `pubkey` 处理） |
| `publicKey` | string | 条件必填 | 公钥（hex 或 base58）；**缺省时服务端用对应私钥自动派生**（按 `keyType`，fndsa512 无法派生须显式传） |
| `index` | number | multisig 模式必填 | 多签账户中的索引位置 |

**宽容化解析（2026-10）**

- 对象被二次序列化成字符串再传（`"{\"type\":\"pubkey\",...}"`）会自动剥壳解析；
- 解析失败的报错统一附正确形态示例，可直接按示例自纠；
- **自动派生**：write/simulate/faucet 的地址与签名模式，在持有对应私钥时可缺省——
  地址从显式 `signatureMode.publicKey` 或对应私钥（`keyType` 声明曲线，缺省 `secp256k1`）推导；
  simulate（无私钥）时若账户已上链且唯一签名者，缺省用签名者列表模式（index 0）。

**⚠️ 公钥模式（pubkey）的使用限制**

`type: "pubkey"` 只在**账户尚未在链上注册**时可用（首笔交易 / 隐式开户）。账户一旦已在链上注册（`GET /api/accounts/:address` 能返回 `data.PublicKeysBs58`），链端会拒绝公钥模式签名：

```
API returned error status 6: {Message:Account <addr> exists; pubkey mode not allowed Code:<nil> Data:<nil>}
```

对应链上 account 模块错误 `285 PubkeyModeForbidden`。此时必须改用 **multisig（签名者列表模式）**：线格式只带 `SigBit = 1<<index`、不携带公钥，链端按账户登记的 signers 列表定位公钥。

- `index` = 该公钥在账户链上 signers 位图中的位置，**单密钥账户为 `0`**。
- 获取方式：`GET /api/accounts/:address` 返回的 `PublicKeysBs58` 数组下标，或 `account::list_signers` 返回的 `bitmap`/signers 列表（SDK：`client.AccountSignerBit(addr)`）。
- 该限制同时作用于 ix 签名者与 payer（gas 付款方），每个签名账户各自判定。

### Gas 费用说明

- 交易回执（`receipt`）中包含 `gasCharged` 字段，表示该笔交易实际消耗的 gas 费用。
- 模拟交易（`/api/simulate`、`/api/transactions/simulate`）的返回结果同样透传 `gasCharged`，供调用方预估费用。
- 对于 sponsored（赞助）交易，`gasCharged` 为 `0`。

### multi_signer 多签名者模式

多签名者模式 - 同一指令被多个账户签 bit0（指令执行授权）。适用于 NFT CreateUnique/CreateBatch（mint + owner 双签）和 Staking CreateValidator（operator + consensus_account 双签）等场景。

**请求字段**

| 字段 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- |
| `appName` | string | 是 | 应用名称 |
| `methodName` | string | 是 | 方法名称 |
| `args` | object | 否 | 方法参数键值对 |
| `paymentMode` | string | 是 | 必须为 `multi_signer` |
| `signers` | array | 是 | 签名者列表，每项含 `{address, privateKey, signatureMode, keyType?}` |
| `signers[].address` | string | 是 | 签名者地址（base58） |
| `signers[].privateKey` | string | 是 | 签名者私钥（hex 或 base58） |
| `signers[].signatureMode` | object | 否（有 privateKey 时自动派生） | 签名者签名模式 |
| `signers[].keyType` | string | 否 | 私钥曲线，缺省 `secp256k1`（1281 字节 fndsa512 私钥缺省时自动识别为 `fndsa512`），仅在自动派生时使用 |
| `gasPayer` | object | 否 | 独立 gas 付款方，含 `{address, privateKey, signatureMode, keyType?}` |
| `gasPayer.address` | string | gasPayer 存在时必填 | gas 付款方地址（base58） |
| `gasPayer.privateKey` | string | gasPayer 存在时必填 | gas 付款方私钥（hex 或 base58） |
| `gasPayer.signatureMode` | object | gasPayer 存在时必填 | gas 付款方签名模式 |

**签名规则**

- **提供 `gasPayer` 时**：gasPayer 签 bit63（gas），所有 `signers` 仅签 bit0。
- **未提供 `gasPayer` 时**：`signers[0]` 同时签 bit63 + bit0，其余 signers 仅签 bit0。

**请求示例（NFT CreateUnique，含独立 gasPayer）**

```json
{
  "appName": "nft",
  "methodName": "CreateUnique",
  "args": {
    "collection": "<base58 collection address>",
    "mint": "<base58 mint address>",
    "to": "<base58 recipient address>",
    "metadata": {...},
    "royalty": {...}
  },
  "paymentMode": "multi_signer",
  "signers": [
    {
      "address": "<base58 mint address>",
      "privateKey": "<hex mint private key>",
      "signatureMode": {"type": "pubkey", "publicKey": "<base58 mint public key>"}
    },
    {
      "address": "<base58 owner address>",
      "privateKey": "<hex owner private key>",
      "signatureMode": {"type": "pubkey", "publicKey": "<base58 owner public key>"}
    }
  ],
  "gasPayer": {
    "address": "<base58 gas payer address>",
    "privateKey": "<hex gas payer private key>",
    "signatureMode": {"type": "pubkey", "publicKey": "<base58 gas payer public key>"}
  }
}
```

### sponsored 赞助交易模式

赞助交易模式 - 用于 IDL 中标记 `sponsor: true` 的方法（如 demo.SponsorWithoutRegister、demo.ClaimSponsoredScore）。ix=0 被标记为赞助指令，gas 由链上赞助池支付。

**请求字段**

与 `unified_payer_all` 一致：

| 字段 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- |
| `appName` | string | 是 | 应用名称 |
| `methodName` | string | 是 | 方法名称（须为 IDL 中 `sponsor: true` 的方法） |
| `args` | object | 否 | 方法参数键值对 |
| `paymentMode` | string | 是 | 必须为 `sponsored` |
| `payerPrivateKey` | string | 是 | 付款方私钥（hex 或 base58） |
| `payerAddress` | string | 是 | 付款方地址（base58） |
| `signatureMode` | object | 是 | 付款方签名模式 |

**请求示例（Demo SponsorWithoutRegister）**

```json
{
  "appName": "demo",
  "methodName": "SponsorWithoutRegister",
  "args": {},
  "paymentMode": "sponsored",
  "payerPrivateKey": "<hex payer private key>",
  "payerAddress": "<base58 payer address>",
  "signatureMode": {"type": "pubkey", "publicKey": "<base58 payer public key>"}
}
```

### 赞助池注册前置流程

调用 `sponsor: true` 的方法（如 `SponsorWithoutRegister`）前，须先调用 `OpenGasSponsorPool` 注册 gas sponsor 地址。可通过 `/api/write` 接口调用：

```json
{
  "appName": "demo",
  "methodName": "OpenGasSponsorPool",
  "args": {
    "pool": "<base58 pool address>"
  },
  "paymentMode": "unified_payer_all",
  "payerPrivateKey": "<hex admin private key>",
  "payerAddress": "<base58 admin address>",
  "signatureMode": {"type": "pubkey", "publicKey": "<base58 admin public key>"}
}
```

> **注意**：`OpenGasSponsorPool` 的 `signer_lookups.admin` 会从 `pool` 参数解析管理员地址，该地址须与 payer 一致。

### 地址与编码说明

- **地址**：base58 编码字符串（如 `1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa`），部分接口也接受 hex 编码。
- **公钥/私钥**：支持 hex 或 base58 编码，由 `NewPublicKeyFromStringRelaxed` / `SecretKeyerFromStringRelaxed` 宽松解析。
- **交易哈希（TxHash）**：hex 编码字符串。
- **资源哈希（RsHash）**：hex 编码，固定 18 字节（36 个 hex 字符）。
- **Blob 哈希**：hex 编码，固定 32 字节（64 个 hex 字符）。
- **Postcard**：Milon 交易序列化格式，接口中以 base64 编码字符串传递。

---

## 接口列表

### 一、网络管理

#### 1. 获取网络列表

- **方法**: `GET`
- **路径**: `/api/network/list`
- **说明**: 返回所有可用网络配置，并标记当前激活的网络。

**请求参数**

无

**请求示例**

```bash
curl http://localhost:8080/api/network/list
```

**响应示例**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": [
    {
      "name": "devNet",
      "chainId": 10010,
      "rpcUrl": "https://dev-api.milonlabs.com/v1/rpc",
      "current": true
    },
    {
      "name": "dev-node1",
      "chainId": 10010,
      "rpcUrl": "http://dev-node1.milonlabs.com:6280/v1/rpc",
      "current": false
    },
    {
      "name": "dev-node2",
      "chainId": 10010,
      "rpcUrl": "http://dev-node2.milonlabs.com:6280/v1/rpc",
      "current": false
    },
    {
      "name": "dev-node3",
      "chainId": 10010,
      "rpcUrl": "http://dev-node3.milonlabs.com:6280/v1/rpc",
      "current": false
    },
    {
      "name": "dev-node4",
      "chainId": 10010,
      "rpcUrl": "http://dev-node4.milonlabs.com:6280/v1/rpc",
      "current": false
    }
  ],
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

---

#### 2. 获取当前网络

- **方法**: `GET`
- **路径**: `/api/network/current`
- **说明**: 返回当前激活网络的配置信息。

**请求参数**

无

**请求示例**

```bash
curl http://localhost:8080/api/network/current
```

**响应示例**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": {
    "name": "devNet",
    "chainId": 2,
    "rpcUrl": "https://devnet-rpc.milon.io",
    "inxUrl": "https://devnet-inx.milon.io",
    "current": true
  },
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

---

#### 3. 切换网络

- **方法**: `POST`
- **路径**: `/api/network/switch`
- **说明**: 切换当前激活的网络。支持 `devNet`（走代理）与 `dev-node1`..`dev-node4`（直连开发节点，同一集群）。方案 A 后语义为设置服务端默认网络——仅影响未携带 `X-Milon-Network` 头的请求。

**请求参数**

| 字段 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- |
| `network` | string | 是 | 目标网络名称 |

**请求示例**

```bash
curl -X POST http://localhost:8080/api/network/switch \
  -H "Content-Type: application/json" \
  -d '{"network":"devNet"}'
```

**响应示例**

```json
{
  "success": true,
  "code": 0,
  "message": "switched to devNet",
  "data": null,
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

---

### 二、系统

#### 4. 健康检查

- **方法**: `GET`
- **路径**: `/api/health`
- **说明**: 健康检查，返回当前链 ID 和区块高度。

**请求参数**

无

**请求示例**

```bash
curl http://localhost:8080/api/health
```

**响应示例**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": {
    "ok": true,
    "chainId": 2,
    "blockHeight": 12345,
    "timestamp": 1753230000000
  },
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

---

#### 5. 获取链头

- **方法**: `GET`
- **路径**: `/api/chain-head`
- **说明**: 获取当前链头信息，包括区块高度、区块哈希和时间戳。

**请求参数**

无

**请求示例**

```bash
curl http://localhost:8080/api/chain-head
```

**响应示例**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": {
    "chainId": 2,
    "blockHeight": 12345,
    "blockHash": "a1b2c3d4e5f6...",
    "timestampMsecs": 1753230000000
  },
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

---

#### 6. MCP 工具清单

- **方法**: `GET`
- **路径**: `/api/mcp/tools`
- **说明**: 返回全部 MCP 工具的清单（与 `/mcp` 端点注册表同源），含名称、描述、展示分组与对应 REST 映射。前端「MCP 接入」页面与外部集成方可用它程序化发现工具；服务端新增工具后本接口自动同步。

**请求参数**

无

**请求示例**

```bash
curl http://localhost:8080/api/mcp/tools
```

**响应示例**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": [
    {
      "name": "network_list",
      "description": "列出内置网络（devNet 走代理，dev-node1..dev-node4 直连节点）及当前网络",
      "group": "网络",
      "method": "GET",
      "path": "/api/network/list"
    }
  ],
  "timestamp": "2026-10-09T10:00:00+08:00"
}
```

---

#### 7. 版本指纹（开源核验）

- **方法**: `GET`
- **路径**: `/api/version`
- **说明**: 返回服务端自报的构建指纹：git commit、构建时工作区是否 dirty、构建时间、Go 版本与平台、二进制 SHA256（进程启动时对自身可执行文件计算）、开源仓库地址与推荐的可复现构建命令。前端页脚「开源」条展示该信息，并提供「克隆开源仓库 → checkout 同 commit → Docker 同构构建 → 比对 SHA256」的核验入口（含 cgo 依赖，跨工具链构建的哈希不具可比性）。可发现「部署了未开源/被改动的构建」等版本漂移；若服务端程序本身被篡改，自报信息同样不可信，完整核验以本地构建为准。
- **开源仓库**: 默认 `https://github.com/xiaoqi1998/milon_console`，可用环境变量 `OPEN_SOURCE_REPO_URL` 覆盖。
- **commit 来源**: 优先读 Go VCS stamping（`go build` 在 git 仓库内自动嵌入；Docker 构建靠上下文中的 `.git`，见 `.dockerignore` 注释）；从无 `.git` 的源码归档构建时回落 ldflags 注入（`-X milon-api-server/handler.buildGitCommit=...`，即 `docker build --build-arg GIT_COMMIT=...`）；均缺失时为 `"unknown"`。

**请求参数**

无

**请求示例**

```bash
curl http://localhost:8080/api/version
```

**响应示例**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": {
    "gitCommit": "872d950a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e",
    "gitDirty": false,
    "buildDate": "unknown",
    "goVersion": "go1.25.9",
    "goos": "windows",
    "goarch": "amd64",
    "binarySHA256": "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
    "repoURL": "https://github.com/xiaoqi1998/milon_console",
    "buildCommand": "CGO_ENABLED=1 go build -trimpath -ldflags=\"-s -w\" -o milon-api-server ."
  },
  "timestamp": "2026-10-13T10:00:00+08:00"
}
```

**本地核验步骤（与页脚展示一致）**

本项目含 cgo 依赖（BLS/blst），跨工具链构建的哈希不具可比性——推荐用与部署
同构的 Docker 构建：

```bash
git clone https://github.com/xiaoqi1998/milon_console && cd milon_console
git checkout <gitCommit>                      # 与 /api/version 所报一致
docker compose build                          # 与部署同构（同基础镜像/工具链）
# 从镜像提取产物并算哈希（Linux/macOS）：
docker run --rm --entrypoint cat milon-api-server:latest /app/milon-api-server | sha256sum
# Windows：
docker create --name milon-verify milon-api-server:latest && docker cp milon-verify:/app/milon-api-server . && docker rm milon-verify && certutil -hashfile milon-api-server SHA256
```

哈希与 `binarySHA256` 一致即核验通过。非 Docker 部署时退化为源码级核验：在
与服务端相同的 GOOS/GOARCH、Go 版本与 C 工具链下 `CGO_ENABLED=1 go build
-trimpath -ldflags="-s -w"` 后比对 `sha256sum`/`certutil`。

---

### 三、账户

#### 6. 获取账户信息

- **方法**: `GET`
- **路径**: `/api/accounts/:address`
- **说明**: 根据地址获取账户信息。

**请求参数**

| 字段 | 位置 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- | --- |
| `address` | path | string | 是 | 账户地址（base58） |

**请求示例**

```bash
curl http://localhost:8080/api/accounts/1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa
```

**响应示例**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": {
    "address": "1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa",
    "balance": "1000000000"
  },
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

---

#### 7. 获取账户资源列表

- **方法**: `GET`
- **路径**: `/api/accounts/:address/resources`
- **说明**: 获取指定账户的资源列表。

**请求参数**

| 字段 | 位置 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- | --- |
| `address` | path | string | 是 | 账户地址（base58） |

**请求示例**

```bash
curl http://localhost:8080/api/accounts/1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa/resources
```

**响应示例**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": {
    "address": "1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa",
    "balance": "1000000000"
  },
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

---

#### 8. 生成账户

- **方法**: `POST`
- **路径**: `/api/accounts/generate`
- **说明**: 生成新的密钥对和地址。支持 4 种密钥算法，**缺省 fndsa512 抗量子**（2026-11-26 起）。

**请求参数**

| 字段 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- |
| `keyType` | string | 否 | 密钥类型：`fndsa512`（默认，抗量子）、`secp256k1`、`ed25519`、`bls12381`；经典曲线须显式声明 |

**请求示例**

```bash
curl -X POST http://localhost:8080/api/accounts/generate \
  -H "Content-Type: application/json" \
  -d '{}'
```

**响应示例**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": {
    "privateKey": "a1b2c3d4e5f6...",
    "publicKey": "04a1b2c3d4e5f6...",
    "address": "1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa"
  },
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

---

### 四、交易

#### 9. 按哈希查询交易

- **方法**: `GET`
- **路径**: `/api/transactions/:hash`
- **说明**: 根据交易哈希查询交易历史。返回的回执（receipt）中包含 `gasCharged` 字段。

**请求参数**

| 字段 | 位置 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- | --- |
| `hash` | path | string | 是 | 交易哈希（hex 或 base58 编码） |

**请求示例**

```bash
curl http://localhost:8080/api/transactions/a1b2c3d4e5f6...
```

**响应示例**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": {
    "stamp": 1753230000,
    "payer": 1,
    "signatures": [
      {
        "signer": "1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa",
        "authBit": 0,
        "sigBit": 1
      }
    ],
    "instructions": ["a1b2c3..."],
    "receipt": {
      "txId": "a1b2c3d4e5f6...",
      "txHash": "a1b2c3d4e5f6...",
      "state": 2,
      "access": [],
      "events": [],
      "error": null,
      "gasCharged": 1000
    }
  },
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

---

#### 10. 解析交易输出（IDL 解码）

- **方法**: `GET`
- **路径**: `/api/transactions/:hash/parse`
- **说明**: 按哈希查询交易，并复刻 SDK `helper.DisplayTxHistory` 的解析逻辑，返回人类可读的解码结果：指令（instruction）按 IDL 解码为方法名与参数、访问记录快照按 `typeTag` 解码为 IDL 类型值、事件按 `typeTag` 解码。解码失败不会导致整包失败，单项通过 `decodeError` 字段报告。`?remote=true` 时会额外调用 RPC 获取每个 inline 写入资源的当前链上值（`current`）与 external blob 值（`accessValue`）并解码。

**请求参数**

| 字段 | 位置 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- | --- |
| `hash` | path | string | 是 | 交易哈希（hex 或 base58 编码） |
| `remote` | query | bool | 否 | 是否拉取链上当前值并解码，默认 `false` |

**请求示例**

```bash
curl "http://localhost:8080/api/transactions/a1b2c3d4e5f6.../parse?remote=true"
```

**响应示例**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": {
    "tx": {
      "stamp": 1753230000,
      "payer": 1,
      "signatures": [],
      "instructions": ["a1b2c3..."],
      "receipt": {
        "txId": "a1b2c3d4e5f6...",
        "txHash": "a1b2c3d4e5f6...",
        "state": 2,
        "access": [],
        "events": [],
        "error": null,
        "gasCharged": 1000
      }
    },
    "instructions": [
      {
        "index": 0,
        "hex": "0201a1b2c3...",
        "decoded": {
          "app_id": 2,
          "app_name": "demo",
          "instruction_name": "transfer",
          "discriminator": 1,
          "args": { "to": "Base58地址", "amount": "1000000" }
        },
        "formatted": "[demo] transfer\nStruct { ... }"
      }
    ],
    "access": [
      {
        "index": 0,
        "resourceId": "a1b2c3d4e5f6...",
        "firstSnapshot": null,
        "lastWritten": {
          "variant": 0,
          "variantName": "inline",
          "typeTag": 1001,
          "idlType": "Counter",
          "dataHex": "deadbeef",
          "decoded": { "value": "42" },
          "current": {
            "typeTag": 1001,
            "dataHex": "deadbeef",
            "idlType": "Counter",
            "decoded": { "value": "43" }
          }
        }
      }
    ],
    "events": [
      {
        "index": 0,
        "typeTag": 2001,
        "valueHex": "deadbeef",
        "decoded": {
          "app_id": 2,
          "app_name": "demo",
          "event_name": "Transferred",
          "data": { "from": "Base58地址", "to": "Base58地址", "amount": "1000000" }
        },
        "formatted": "[demo] Transferred\nStruct { ... }"
      }
    ]
  },
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

**响应字段说明**

| 字段 | 说明 |
| --- | --- |
| `tx` | 原始交易历史，结构与 `/api/transactions/:hash` 的 `data` 相同 |
| `instructions[].decoded` | 解码后的指令：`app_id`/`app_name`/`instruction_name`/`discriminator`/`args` |
| `instructions[].formatted` | 与 SDK `FormatDecodedInstruction` 输出一致的格式化文本 |
| `access[].firstSnapshot` / `lastWritten` | 快照解码结果；`variantName` 为 `inline` 或 `external`，`decoded` 为按 IDL 类型解码后的值（`u128`/`big.Int` 转十进制字符串，`Address`/`PublicKey` 转 base58，字节转 hex） |
| `lastWritten.current` | 仅 `remote=true`：该资源当前链上值及其解码结果 |
| `lastWritten.accessValue` | 仅 `remote=true`：external blob 的取回值及其解码结果 |
| `events[].decoded` | 解码后的事件：`app_id`/`app_name`/`event_name`/`data` |
| `*.decodeError` | 单项解码失败原因（如未加载对应 IDL、数据损坏），不影响其他字段 |

---

#### 11. 获取交易事件

- **方法**: `GET`
- **路径**: `/api/transactions/:hash/events`
- **说明**: 获取指定交易产生的事件列表，可按 `typeTag` 过滤。

**请求参数**

| 字段 | 位置 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- | --- |
| `hash` | path | string | 是 | 交易哈希（hex 或 base58 编码） |
| `typeTag` | query | number | 否 | 事件类型标签，用于过滤 |

**请求示例**

```bash
curl "http://localhost:8080/api/transactions/a1b2c3d4e5f6.../events?typeTag=1"
```

**响应示例**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": {
    "events": [
      {
        "blockHeight": 12345,
        "txHash": "a1b2c3d4e5f6...",
        "txIndex": 0,
        "eventIndex": 0,
        "data": {
          "typeTag": 1,
          "value": "deadbeef"
        }
      }
    ]
  },
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

---

#### 12. 等待交易确认

- **方法**: `GET`
- **路径**: `/api/transactions/:hash/wait`
- **说明**: 阻塞等待指定交易被确认，返回交易历史。回执中包含 `gasCharged`。

**请求参数**

| 字段 | 位置 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- | --- |
| `hash` | path | string | 是 | 交易哈希（hex 或 base58 编码） |
| `timeoutSecs` | query | number | 否 | 超时时间（秒），默认 60 |

**请求示例**

```bash
curl "http://localhost:8080/api/transactions/a1b2c3d4e5f6.../wait?timeoutSecs=30"
```

**响应示例**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": {
    "stamp": 1753230000,
    "payer": 1,
    "signatures": [],
    "instructions": [],
    "receipt": {
      "txId": "a1b2c3d4e5f6...",
      "txHash": "a1b2c3d4e5f6...",
      "state": 2,
      "access": [],
      "events": [],
      "error": null,
      "gasCharged": 1000
    }
  },
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

---

#### 13. 模拟交易（底层）

- **方法**: `POST`
- **路径**: `/api/transactions/simulate`
- **说明**: 使用预构建的 postcard 交易进行底层模拟（不落链），返回模拟回执（含 `gasCharged`）。

**请求参数**

| 字段 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- |
| `transactionPostcard` | string | 是 | base64 编码的 postcard 交易数据 |

**请求示例**

```bash
curl -X POST http://localhost:8080/api/transactions/simulate \
  -H "Content-Type: application/json" \
  -d '{"transactionPostcard":"ZXhhbXBsZXBvc3RjYXJkZGF0YQ=="}'
```

**响应示例**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": {
    "gasCharged": 1000,
    "result": "0x..."
  },
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

---

#### 14. 提交交易（底层）

- **方法**: `POST`
- **路径**: `/api/transactions/submit`
- **说明**: 使用预构建的 postcard 交易进行底层提交并落链。

**请求参数**

| 字段 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- |
| `transactionPostcard` | string | 是 | base64 编码的 postcard 交易数据 |

**请求示例**

```bash
curl -X POST http://localhost:8080/api/transactions/submit \
  -H "Content-Type: application/json" \
  -d '{"transactionPostcard":"ZXhhbXBsZXBvc3RjYXJkZGF0YQ=="}'
```

**响应示例**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": {
    "txHash": "a1b2c3d4e5f6..."
  },
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

---

#### 15. 检测交易

- **方法**: `POST`
- **路径**: `/api/transactions/inspect`
- **说明**: 解析 base64 编码的 postcard 交易，返回交易哈希、指令哈希、付款方及有效性，**不会提交**交易。

**请求参数**

| 字段 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- |
| `transactionPostcard` | string | 是 | base64 编码的 postcard 交易数据 |

**请求示例**

```bash
curl -X POST http://localhost:8080/api/transactions/inspect \
  -H "Content-Type: application/json" \
  -d '{"transactionPostcard":"ZXhhbXBsZXBvc3RjYXJkZGF0YQ=="}'
```

**响应示例**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": {
    "txHash": "a1b2c3d4e5f6...",
    "ixHashes": ["f6e5d4c3b2a1..."],
    "payer": "1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa",
    "valid": true
  },
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

---

### 五、合约

#### 16. 读取视图函数（单返回值）

- **方法**: `POST`
- **路径**: `/api/read`
- **说明**: 读取合约视图函数，封装 SDK 的 `BuildAndViewSingleIx`，返回单条视图结果。

**请求参数**

| 字段 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- |
| `appName` | string | 是 | 应用名称（如 `token`） |
| `methodName` | string | 是 | 方法名称（如 `balance_of`） |
| `args` | object | 否 | 方法参数键值对 |
| `payerAddress` | string | 否 | 付款方地址（base58） |

**请求示例**

```bash
curl -X POST http://localhost:8080/api/read \
  -H "Content-Type: application/json" \
  -d '{
    "appName": "token",
    "methodName": "balance_of",
    "args": {"owner": "1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa"},
    "payerAddress": "1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa"
  }'
```

**响应示例**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": {
    "value": "1000000000"
  },
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

**说明：链上载荷与 IDL 返回类型不匹配时的降级响应**

当链上部署的程序版本旧于 IDL（Ok 载荷实际形状与 `returns.type` 声明不一致）时，
`/api/read` 不再返回 500，而是返回结构化降级数据，便于调用方诊断版本漂移：

```json
{
  "success": true,
  "code": 0,
  "message": "ok (raw fallback: view payload does not match IDL return type)",
  "data": {
    "raw": "0x01000100",
    "decodeError": "failed to decode result[0]: failed to deserialize Ok value: unexpected end of input"
  },
  "timestamp": "2026-09-04T14:00:00+08:00"
}
```

典型场景：devNet `staking.EpochState`（部署程序按旧签名返回单字节 Epoch，IDL 声明 3 字段结构）。

**说明：bytes / B96 / B144 / B160 / B256 / Signature 类型参数的 JSON 传法**

args 中的字节类参数支持三种 JSON 形态（服务端自动编码为 postcard 线格式）：

| IDL 类型 | JSON 写法 | 示例 |
| --- | --- | --- |
| `bytes` | 数字数组 或 hex 字符串 | `[1,2,255]` / `"0x0102ff"` |
| `B96`/`B144`/`B160`/`B256` | hex 字符串（可带 `0x`） | `"0xab.."`（32 字节） |
| `Signature` | hex 签名字节（按长度自动识别方案：64B=Ed25519, 65B=Secp256k1, 96B=BLS12-381, 666B=FnDsa-512），线格式为 `varint(variant) + 原始字节` | `"0x..."` |

---

#### 17. 多指令视图查询

- **方法**: `POST`
- **路径**: `/api/read/multi`
- **说明**: 在单次请求中执行多个视图查询，封装 SDK 的 `BuildAndViewMultiIx`。

**请求参数**

| 字段 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- |
| `instructions` | array | 是 | 指令列表，不可为空 |
| `instructions[].appName` | string | 是 | 应用名称 |
| `instructions[].methodName` | string | 是 | 方法名称 |
| `instructions[].args` | object | 否 | 方法参数键值对 |
| `view` | string | 否 | query 参数。`decoded`（缺省）逐条按 IDL 解码成可直接用的值；`raw` 返回裸 postcard hex。非法值回落 `decoded` |

**请求示例**

```bash
curl -X POST "http://localhost:8080/api/read/multi" \
  -H "Content-Type: application/json" \
  -d '{
    "instructions": [
      {
        "appName": "token",
        "methodName": "BalanceOf",
        "args": {"account": "1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa", "token": "..."}
      },
      {
        "appName": "token",
        "methodName": "TotalSupply",
        "args": {"token": "..."}
      }
    ]
  }'
```

**响应示例（缺省 `view=decoded`）**

`items` 与 `instructions` 按顺序一一对应。每项为 `{value}`（解码成功）、`{failure}`（链上该项失败，原样透出链端消息）或 `{error}`（IDL 与链上版本漂移导致解码失败）。`raw` 字段始终附带原始 hex，便于排查。

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": {
    "view": "decoded",
    "items": [
      {"value": 1000000},
      {"value": 50000000}
    ],
    "raw": "0x0100000002000000a0860100..."
  },
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

**响应示例（显式 `view=raw`）**

`data` 为 `0x` 前缀的 hex 字符串，内容是 postcard 编码的原始返回值（可用 IDL 工具离线解码）。此形态与翻转默认值之前保持一致，供需要原始字节的调用方使用。

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": "0x0100000002000000a0860100...",
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

---

#### 18. 模拟合约调用

- **方法**: `POST`
- **路径**: `/api/simulate`
- **说明**: 构建并模拟合约调用（不落链），返回模拟回执（含 `gasCharged`）。支持 6 种支付模式。

**请求参数**

| 字段 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- |
| `appName` | string | 是 | 应用名称 |
| `methodName` | string | 是 | 方法名称 |
| `args` | object | 否 | 方法参数键值对 |
| `paymentMode` | string | 是 | 支付模式：`unified_payer_all` / `unified_dual_sign` / `unified_payer_only_gas` / `split` / `multi_signer` / `sponsored` |
| `payerAddress` | string | 有 payerPrivateKey 时可缺省（自动派生） | 付款方地址（base58） |
| `signatureMode` | object | 可自动派生（见 signatureMode 格式） | 付款方签名模式；缺省时从对应私钥派生公钥模式 |
| `keyType` | string | 否 | 各私钥曲线，缺省 `secp256k1`；若私钥为 1281 字节 fndsa512（抗量子）且未传则自动识别为 `fndsa512`，仅在自动派生/回查公钥时使用（fndsa512 无法派生公钥，须显式传 `signatureMode.publicKey`） |
| `ixAddress` | object | dual_sign 模式必填 | 指令账户地址（base58） |
| `ixSignatureMode` | object | dual_sign 模式必填 | 指令账户签名模式 |
| `ownerAddress` | string | split 模式可选 | 所有者地址（默认同 payerAddress） |
| `signers` | array | multi_signer 模式必填 | 签名者列表，详见 [multi_signer 多签名者模式](#multi_signer-多签名者模式) |
| `gasPayer` | object | multi_signer 模式可选 | 独立 gas 付款方，详见 [multi_signer 多签名者模式](#multi_signer-多签名者模式) |

**请求示例**

```bash
curl -X POST http://localhost:8080/api/simulate \
  -H "Content-Type: application/json" \
  -d '{
    "appName": "token",
    "methodName": "transfer",
    "args": {"to": "1Bz2Qk4R9pHn...","amount": 1000},
    "paymentMode": "unified_payer_all",
    "payerAddress": "1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa",
    "signatureMode": {
      "type": "pubkey",
      "publicKey": "04a1b2c3d4e5f6..."
    }
  }'
```

**响应示例**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": {
    "gasCharged": 1000,
    "result": "0x..."
  },
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

---

#### 19. 写入交易

- **方法**: `POST`
- **路径**: `/api/write`
- **说明**: 构建并提交真实签名的合约交易。支持 6 种支付模式。需提供付款方私钥。

**请求参数**

| 字段 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- |
| `appName` | string | 是 | 应用名称 |
| `methodName` | string | 是 | 方法名称 |
| `args` | object | 否 | 方法参数键值对 |
| `paymentMode` | string | 是 | 支付模式：`unified_payer_all` / `unified_dual_sign` / `unified_payer_only_gas` / `split` / `multi_signer` / `sponsored` |
| `payerPrivateKey` | string | 除 split/multi_signer 外必填 | 付款方私钥（hex 或 base58） |
| `payerAddress` | string | 有 payerPrivateKey 时可缺省（自动派生） | 付款方地址（base58） |
| `signatureMode` | object | 可自动派生（见 signatureMode 格式） | 付款方签名模式；缺省时从对应私钥派生公钥模式 |
| `keyType` | string | 否 | 各私钥曲线，缺省 `secp256k1`；若私钥为 1281 字节 fndsa512（抗量子）且未传则自动识别为 `fndsa512`，仅在自动派生/回查公钥时使用（fndsa512 无法派生公钥，须显式传 `signatureMode.publicKey`） |
| `ixPrivateKey` | string | dual_sign 模式必填 | 指令账户私钥 |
| `ixAddress` | string | dual_sign 模式必填 | 指令账户地址 |
| `ixSignatureMode` | object | dual_sign 模式必填 | 指令账户签名模式 |
| `ownerPrivateKey` | string | split 模式可选 | 所有者私钥（默认同 payerPrivateKey） |
| `ownerAddress` | string | split 模式可选 | 所有者地址（默认同 payerAddress） |
| `signers` | array | multi_signer 模式必填 | 签名者列表，详见 [multi_signer 多签名者模式](#multi_signer-多签名者模式) |
| `gasPayer` | object | multi_signer 模式可选 | 独立 gas 付款方，详见 [multi_signer 多签名者模式](#multi_signer-多签名者模式) |

**请求示例**

```bash
curl -X POST http://localhost:8080/api/write \
  -H "Content-Type: application/json" \
  -d '{
    "appName": "token",
    "methodName": "transfer",
    "args": {"to": "1Bz2Qk4R9pHn...","amount": 1000},
    "paymentMode": "unified_payer_all",
    "payerPrivateKey": "a1b2c3d4e5f6...",
    "payerAddress": "1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa",
    "signatureMode": {
      "type": "pubkey",
      "publicKey": "04a1b2c3d4e5f6..."
    }
  }'
```

**响应示例**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": {
    "txHash": "a1b2c3d4e5f6..."
  },
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

---

#### 20. 多方签名写入

- **方法**: `POST`
- **路径**: `/api/write/multi-agent`
- **说明**: 专为 `unified_dual_sign` 模式设计的多方签名写入端点。付款方与指令账户为不同账户。

**请求参数**

| 字段 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- |
| `appName` | string | 是 | 应用名称 |
| `methodName` | string | 是 | 方法名称 |
| `args` | object | 否 | 方法参数键值对 |
| `paymentMode` | string | 否（缺省 `unified_dual_sign`） | 端点已隐含模式；显式传其他值会被拒 |
| `payerPrivateKey` | string | 是 | 付款方私钥 |
| `payerAddress` | string | 否（从私钥自动派生） | 付款方地址（base58） |
| `signatureMode` | object | 否（从私钥自动派生） | 付款方签名模式 |
| `ixPrivateKey` | string | 是 | 指令账户私钥 |
| `ixAddress` | string | 否（从私钥自动派生） | 指令账户地址（base58） |
| `ixSignatureMode` | object | 否（从私钥自动派生） | 指令账户签名模式 |
| `keyType` | string | 否 | 各私钥曲线，缺省 `secp256k1`；若私钥为 1281 字节 fndsa512（抗量子）且未传则自动识别为 `fndsa512`，仅在自动派生/回查公钥时使用（fndsa512 无法派生公钥，须显式传 `signatureMode.publicKey`） |

**请求示例**

```bash
curl -X POST http://localhost:8080/api/write/multi-agent \
  -H "Content-Type: application/json" \
  -d '{
    "appName": "token",
    "methodName": "transfer",
    "args": {"to": "1Bz2Qk4R9pHn...","amount": 1000},
    "paymentMode": "unified_dual_sign",
    "payerPrivateKey": "a1b2c3d4e5f6...",
    "payerAddress": "1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa",
    "signatureMode": {"type": "pubkey","publicKey": "04a1b2c3d4e5f6..."},
    "ixPrivateKey": "f6e5d4c3b2a1...",
    "ixAddress": "1Bz2Qk4R9pHn...",
    "ixSignatureMode": {"type": "pubkey","publicKey": "04f6e5d4c3b2a1..."}
  }'
```

**响应示例**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": {
    "txHash": "a1b2c3d4e5f6..."
  },
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

---

#### 21. 多签写入

- **方法**: `POST`
- **路径**: `/api/write/multisig`
- **说明**: 专为 `split` 模式设计的多签写入端点。所有者（owner）同时支付 gas 并签署指令。

**请求参数**

| 字段 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- |
| `appName` | string | 是 | 应用名称 |
| `methodName` | string | 是 | 方法名称 |
| `args` | object | 否 | 方法参数键值对 |
| `paymentMode` | string | 否（缺省 `split`） | 端点已隐含模式；显式传其他值会被拒 |
| `ownerPrivateKey` | string | 是 | 所有者私钥（未提供时回退到 `payerPrivateKey`） |
| `ownerAddress` | string | 是 | 所有者地址（未提供时回退到 `payerAddress`） |
| `signatureMode` | object | 是 | 所有者签名模式 |

**请求示例**

```bash
curl -X POST http://localhost:8080/api/write/multisig \
  -H "Content-Type: application/json" \
  -d '{
    "appName": "token",
    "methodName": "transfer",
    "args": {"to": "1Bz2Qk4R9pHn...","amount": 1000},
    "paymentMode": "split",
    "ownerPrivateKey": "a1b2c3d4e5f6...",
    "ownerAddress": "1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa",
    "signatureMode": {
      "type": "multisig",
      "index": 2,
      "publicKey": "04a1b2c3d4e5f6..."
    }
  }'
```

**响应示例**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": {
    "txHash": "a1b2c3d4e5f6..."
  },
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

---

#### 22. 多指令模拟调用（打包）

- **方法**: `POST`
- **路径**: `/api/simulate/multi`
- **说明**: 一次请求携带多条指令，打包成单笔交易做链上模拟（dry-run，不落链），返回模拟回执（含 `gasCharged`）。支持 6 种支付模式。指令按数组顺序编号，签名账户默认对**全部指令**授权，与 multi_ix_demo 的多指令打包逻辑一致。

**请求参数**

| 字段 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- |
| `instructions` | array | 是 | 指令数组，每条含 `appName` / `methodName` / `args` |
| `paymentMode` | string | 是 | 支付模式：`unified_payer_all` / `unified_dual_sign` / `unified_payer_only_gas` / `split` / `multi_signer` / `sponsored` |
| `payerAddress` | string | 有 payerPrivateKey 时可缺省（自动派生） | 付款方地址（base58） |
| `signatureMode` | object | 可自动派生（见 signatureMode 格式） | 付款方签名模式；缺省时从对应私钥派生公钥模式 |
| `keyType` | string | 否 | 各私钥曲线，缺省 `secp256k1`；若私钥为 1281 字节 fndsa512（抗量子）且未传则自动识别为 `fndsa512`，仅在自动派生/回查公钥时使用（fndsa512 无法派生公钥，须显式传 `signatureMode.publicKey`） |
| `ixAddress` | object | dual_sign 模式必填 | 指令账户地址（base58） |
| `ixSignatureMode` | object | dual_sign 模式必填 | 指令账户签名模式 |
| `ownerAddress` | string | split 模式可选 | 所有者地址（默认同 payerAddress） |
| `signers` | array | multi_signer 模式必填 | 签名者列表，详见 [multi_signer 多签名者模式](#multi_signer-多签名者模式) |
| `gasPayer` | object | multi_signer 模式可选 | 独立 gas 付款方，详见 [multi_signer 多签名者模式](#multi_signer-多签名者模式) |

**请求示例**

```bash
curl -X POST http://localhost:8080/api/simulate/multi \
  -H "Content-Type: application/json" \
  -d '{
    "instructions": [
      {"appName": "token", "methodName": "transfer", "args": {"to": "1Bz2Qk4R9pHn...", "amount": 1000}},
      {"appName": "token", "methodName": "transfer", "args": {"to": "1C3fWm7aKpXv...", "amount": 2000}},
      {"appName": "demo", "methodName": "batch_credit", "args": {"recipients": ["1Bz2Qk4R9pHn..."], "amount": 42}}
    ],
    "paymentMode": "unified_payer_all",
    "payerAddress": "1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa",
    "signatureMode": {
      "type": "pubkey",
      "publicKey": "04a1b2c3d4e5f6..."
    }
  }'
```

**响应示例**：与 [`/api/simulate`](#17-模拟合约调用) 相同，返回模拟回执（含 `gasCharged`）。

---

#### 23. 多指令打包写入

- **方法**: `POST`
- **路径**: `/api/write/multi`
- **说明**: 一次请求携带多条指令，打包成**单笔交易**签名后提交上链，多条指令原子执行（全部成功或全部失败）。支持 6 种支付模式。实现方式与 multi_ix_demo 相同：每条指令独立 Encode 为 `PackedInstruction`，再通过 `lib.NewTransactionBuilder` 装入同一交易，按支付模式分配签名。

**请求参数**

| 字段 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- |
| `instructions` | array | 是 | 指令数组，每条含 `appName` / `methodName` / `args` |
| `paymentMode` | string | 是 | 支付模式（同 `/api/write`） |
| `payerPrivateKey` | string | 除 split/multi_signer 外必填 | 付款方私钥（hex 或 base58） |
| `payerAddress` | string | 有 payerPrivateKey 时可缺省（自动派生） | 付款方地址（base58） |
| `signatureMode` | object | 可自动派生（见 signatureMode 格式） | 付款方签名模式；缺省时从对应私钥派生公钥模式 |
| `keyType` | string | 否 | 各私钥曲线，缺省 `secp256k1`；若私钥为 1281 字节 fndsa512（抗量子）且未传则自动识别为 `fndsa512`，仅在自动派生/回查公钥时使用（fndsa512 无法派生公钥，须显式传 `signatureMode.publicKey`） |
| `ixPrivateKey` | string | dual_sign 模式必填 | 指令账户私钥 |
| `ixAddress` | string | dual_sign 模式必填 | 指令账户地址 |
| `ixSignatureMode` | object | dual_sign 模式必填 | 指令账户签名模式 |
| `ownerPrivateKey` | string | split 模式可选 | 所有者私钥（默认同 payerPrivateKey） |
| `ownerAddress` | string | split 模式可选 | 所有者地址（默认同 payerAddress） |
| `signers` | array | multi_signer 模式必填 | 签名者列表，详见 [multi_signer 多签名者模式](#multi_signer-多签名者模式) |
| `gasPayer` | object | multi_signer 模式可选 | 独立 gas 付款方，详见 [multi_signer 多签名者模式](#multi_signer-多签名者模式) |

**请求示例**

```bash
curl -X POST http://localhost:8080/api/write/multi \
  -H "Content-Type: application/json" \
  -d '{
    "instructions": [
      {"appName": "token", "methodName": "transfer", "args": {"to": "1Bz2Qk4R9pHn...", "amount": 1000}},
      {"appName": "token", "methodName": "transfer", "args": {"to": "1C3fWm7aKpXv...", "amount": 2000}}
    ],
    "paymentMode": "unified_payer_all",
    "payerPrivateKey": "a1b2c3d4e5f6...",
    "payerAddress": "1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa",
    "signatureMode": {
      "type": "pubkey",
      "publicKey": "04a1b2c3d4e5f6..."
    }
  }'
```

**响应示例**：与 [`/api/write`](#18-写入交易) 相同，返回 `txHash`。

---

#### 24. 底层单指令视图

- **方法**: `POST`
- **路径**: `/api/view/single`
- **说明**: 使用预构建的 postcard 执行底层单指令视图查询。

**请求参数**

| 字段 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- |
| `transactionPostcard` | string | 是 | base64 编码的 postcard 数据 |

**请求示例**

```bash
curl -X POST http://localhost:8080/api/view/single \
  -H "Content-Type: application/json" \
  -d '{"transactionPostcard":"ZXhhbXBsZXBvc3RjYXJkZGF0YQ=="}'
```

**响应示例**

`data` 为 `0x` 前缀的 hex 字符串，内容是 postcard 编码的原始返回值。

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": "0x0100000002000000a0860100...",
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

---

#### 25. 底层多指令视图

- **方法**: `POST`
- **路径**: `/api/view/multi`
- **说明**: 使用预构建的 postcard 执行底层多指令视图查询。

**请求参数**

| 字段 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- |
| `transactionPostcard` | string | 是 | base64 编码的 postcard 数据 |

**请求示例**

```bash
curl -X POST http://localhost:8080/api/view/multi \
  -H "Content-Type: application/json" \
  -d '{"transactionPostcard":"ZXhhbXBsZXBvc3RjYXJkZGF0YQ=="}'
```

**响应示例**

`data` 为 `0x` 前缀的 hex 字符串，内容是 postcard 编码的原始返回值（多条指令的结果按序拼接）。

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": "0x0100000002000000a0860100...",
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

---

### 六、RPC

#### 26. 获取区块

- **方法**: `GET`
- **路径**: `/api/rpc/blocks/:height`
- **说明**: 根据区块高度获取区块信息。

**请求参数**

| 字段 | 位置 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- | --- |
| `height` | path | number | 是 | 区块高度 |

**请求示例**

```bash
curl http://localhost:8080/api/rpc/blocks/12345
```

**响应示例**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": {
    "number": 12345,
    "hash": "a1b2c3d4e5f6...",
    "prevHash": "f6e5d4c3b2a1...",
    "stateHash": "c3d4e5f6a1b2...",
    "txRoot": "d4e5f6a1b2c3...",
    "txCount": 12,
    "timestamp": 1753230000000
  },
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

---

#### 27. 获取资源

- **方法**: `GET`
- **路径**: `/api/rpc/resources/:hash`
- **说明**: 根据资源哈希获取资源内容。

**请求参数**

| 字段 | 位置 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- | --- |
| `hash` | path | string | 是 | 资源哈希（hex 编码，固定 18 字节 / 36 字符） |

**请求示例**

```bash
curl http://localhost:8080/api/rpc/resources/a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6
```

**响应示例**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": {
    "typeTag": 1,
    "value": "deadbeef"
  },
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

---

#### 28. 获取访问值

- **方法**: `POST`
- **路径**: `/api/rpc/access-value`
- **说明**: 根据 Blob 哈希列表批量获取访问值。

**请求参数**

| 字段 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- |
| `blobHashes` | string[] | 是 | Blob 哈希列表（每个为 hex 编码，固定 32 字节 / 64 字符） |

**请求示例**

```bash
curl -X POST http://localhost:8080/api/rpc/access-value \
  -H "Content-Type: application/json" \
  -d '{
    "blobHashes": [
      "a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2",
      "f6e5d4c3b2a1f6e5d4c3b2a1f6e5d4c3b2a1f6e5d4c3b2a1f6e5d4c3b2a1f6e5"
    ]
  }'
```

**响应示例**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": [
    {
      "blobHash": "a1b2c3d4e5f6...",
      "data": {
        "typeTag": 1,
        "value": "deadbeef"
      }
    },
    {
      "blobHash": "f6e5d4c3b2a1...",
      "data": null
    }
  ],
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

---

#### 29. 按哈希查询资源路径

- **方法**: `GET`
- **路径**: `/api/rpc/resource-paths/:hash`
- **说明**: 根据资源哈希查询其资源路径。

**请求参数**

| 字段 | 位置 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- | --- |
| `hash` | path | string | 是 | 资源哈希（hex 编码，固定 18 字节 / 36 字符） |

**请求示例**

```bash
curl http://localhost:8080/api/rpc/resource-paths/a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6
```

**响应示例**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": {
    "rsHash": "a1b2c3d4e5f6...",
    "path": "token.balance_of.owner"
  },
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

---

### 七、水龙头

#### 30. 领水

- **方法**: `POST`
- **路径**: `/api/faucet/claim`
- **说明**: 从水龙头领取 gas 代币。会提交交易并等待确认，返回领取地址、是否成功及交易哈希。

**请求参数**

| 字段 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- |
| `privateKey` | string | 是 | 领取方私钥（hex 或 base58） |
| `address` | string | 是 | 领取方地址（base58） |
| `signatureMode` | object | 否（缺省从 privateKey 自动派生） | 签名模式 |
| `keyType` | string | 否 | 私钥曲线，缺省 `secp256k1`（1281 字节 fndsa512 私钥缺省时自动识别为 `fndsa512`），仅在自动派生时使用 |

**请求示例**

```bash
curl -X POST http://localhost:8080/api/faucet/claim \
  -H "Content-Type: application/json" \
  -d '{
    "privateKey": "a1b2c3d4e5f6...",
    "address": "1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa",
    "signatureMode": {
      "type": "pubkey",
      "publicKey": "04a1b2c3d4e5f6..."
    }
  }'
```

**响应示例（领取成功）：**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": {
    "address": "1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa",
    "claimed": true,
    "txHash": "a1b2c3d4e5f6..."
  },
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

**响应示例（已提交但等待确认失败）：**

```json
{
  "success": true,
  "code": 0,
  "message": "submitted",
  "data": {
    "address": "1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa",
    "claimed": false,
    "txHash": "a1b2c3d4e5f6...",
    "error": "transaction submitted but wait failed: timeout"
  },
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

---

#### 31. 查询 MIL 余额

- **方法**: `GET`
- **路径**: `/api/faucet/balance/:address`
- **说明**: 查询指定地址的 MIL 代币余额。

**请求参数**

| 字段 | 位置 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- | --- |
| `address` | path | string | 是 | 账户地址（base58） |

**请求示例**

```bash
curl http://localhost:8080/api/faucet/balance/1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa
```

**响应示例**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": {
    "address": "1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa",
    "balance": "1000000000"
  },
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

---

### 八、工具

#### 32. 从公钥派生地址

- **方法**: `POST`
- **路径**: `/api/util/address/derive`
- **说明**: 从公钥派生出对应地址。

**请求参数**

| 字段 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- |
| `publicKey` | string | 是 | 公钥（hex 或 base58） |
| `keyType` | string | 否 | 密钥类型，未提供时自动识别 |

**请求示例**

```bash
curl -X POST http://localhost:8080/api/util/address/derive \
  -H "Content-Type: application/json" \
  -d '{"publicKey":"04a1b2c3d4e5f6...","keyType":"secp256k1"}'
```

**响应示例**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": {
    "address": "1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa",
    "publicKey": "04a1b2c3d4e5f6...",
    "keyType": "secp256k1"
  },
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

---

#### 33. 从私钥派生公钥

- **方法**: `POST`
- **路径**: `/api/util/key/derive-public`
- **说明**: 从私钥派生出对应公钥。

**请求参数**

| 字段 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- |
| `privateKey` | string | 是 | 私钥（hex 或 base58） |
| `keyType` | string | 条件必填 | 密钥类型：`secp256k1`、`ed25519`、`bls12381`、`fndsa512`；fndsa512 私钥缺省时自动识别（该曲线无法从私钥派生公钥，返回明确指引） |

**请求示例**

```bash
curl -X POST http://localhost:8080/api/util/key/derive-public \
  -H "Content-Type: application/json" \
  -d '{"privateKey":"a1b2c3d4e5f6...","keyType":"secp256k1"}'
```

**响应示例**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": {
    "publicKey": "04a1b2c3d4e5f6...",
    "keyType": "secp256k1",
    "privateKey": "a1b2c3d4e5f6..."
  },
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

---

#### 34. 签名消息

- **方法**: `POST`
- **路径**: `/api/util/sign`
- **说明**: 使用私钥对消息进行签名。**需要环境变量 `ENABLE_UTIL_SIGN=true` 才会启用。**

**请求参数**

| 字段 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- |
| `privateKey` | string | 是 | 私钥（hex 或 base58） |
| `message` | string | 是 | 待签名消息：优先按 hex 解码；若 hex 解析失败则按 UTF-8 明文处理（支持中文等非 ASCII 文本） |
| `keyType` | string | 条件必填 | 密钥类型：`secp256k1`、`ed25519`、`bls12381`、`fndsa512`；fndsa512 私钥缺省时自动识别（该曲线无法从私钥派生公钥，返回明确指引） |

> **注意**：`message` 同时支持 **hex 编码** 与 **明文** 两种形式。服务端先尝试 hex 解码，失败则回退为 UTF-8 字节直接签名。因此纯 hex 字符组成的明文（如 `"deadbeef"`）存在歧义，会被当作 hex 处理。

**请求示例（hex 编码）**

```bash
curl -X POST http://localhost:8080/api/util/sign \
  -H "Content-Type: application/json" \
  -d '{
    "privateKey":"a1b2c3d4e5f6...",
    "message":"deadbeef",
    "keyType":"secp256k1"
  }'
```

**请求示例（明文，含中文）**

```bash
curl -X POST http://localhost:8080/api/util/sign \
  -H "Content-Type: application/json" \
  -d '{
    "privateKey":"a1b2c3d4e5f6...",
    "message":"编码",
    "keyType":"secp256k1"
  }'
```

**响应示例**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": {
    "signature": "3045...",
    "publicKey": "04a1b2c3d4e5f6..."
  },
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

> 若未启用 `ENABLE_UTIL_SIGN`，返回 `401` 错误：`{"success":false,"code":401,"message":"sign endpoint is disabled","data":null,"timestamp":"..."}`

---

#### 35. 验签

- **方法**: `POST`
- **路径**: `/api/util/verify`
- **说明**: 验证签名是否有效。

**请求参数**

| 字段 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- |
| `publicKey` | string | 是 | 公钥（hex 或 base58） |
| `message` | string | 是 | 原始消息（hex 编码或明文，解码规则同 `/api/util/sign`） |
| `signature` | string | 是 | 签名（hex 编码） |

**请求示例**

```bash
curl -X POST http://localhost:8080/api/util/verify \
  -H "Content-Type: application/json" \
  -d '{
    "publicKey":"04a1b2c3d4e5f6...",
    "message":"deadbeef",
    "signature":"3045..."
  }'
```

**响应示例**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": {
    "valid": true
  },
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

---

#### 36. 生成 VC 凭证参数（DiscloseVcAttestation）

- **方法**: `POST`
- **路径**: `/api/util/vc-attestation`
- **说明**: 生成 Milon KYC 认证凭证（DiscloseVcAttestation）参数。算法与 TS 参考实现（`examples/identity/disclose_vc_attestation.ts`）及 `scripts/generate_vc_attestation.py` 严格一致，可直接用于构造链上 `/api/write` 的凭证上传参数。返回 `milon-vc-disclosure` 包装格式。

**请求参数**

| 字段 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- |
| `issuerPrivateKey` | string | 是 | issuer 私钥（hex/base58）：32 字节为经典 Ed25519 密钥；1281 字节为 FN-DSA-512 后量子密钥，按长度自动识别 |
| `envelope`（query） | string | 否 | `true` 时包统一信封（`success`/`data` 骨架，data 为完整披露文档）返回；缺省回裸 `milon-vc-disclosure` 文档（既有脚本/console 依赖）。MCP 工具 `vc_attestation` 缺省自动携带（修复 MCP 宿主「声明 outputSchema 却无 structuredContent」的静默失败，2026-11） |
| `issuerPublicKey` | string | 条件必填 | issuer 公钥（hex/base58，897 字节）。issuer 为 FN-DSA-512 密钥时必填（SDK 无法从签名密钥反推公钥），可用 `/api/account/generate?keyType=fndsa512` 与私钥成对生成；Ed25519 时无需传 |
| `subjectPrivateKey` | string | 条件必填 | subject 私钥（hex），与 `subjectAddress` 二选一 |
| `subjectAddress` | string | 条件必填 | subject 地址（base58，20 字节），与 `subjectPrivateKey` 二选一 |
| `chainId` | number | 否 | 链 ID，缺省 `10010` |
| `issuerKeyId` | number | 否 | issuer 密钥索引，缺省 `0` |
| `credentialSchema` | string | 否 | 凭证 schema，缺省 `KycLevelCredential` |
| `credentialJson` | string | 否 | 凭证规范化 JSON 字符串（对其做 sha256 得到 `credential_hash`），缺省为内置 KYC 测试凭证 |
| `validUntilMs` | number | 否 | 有效期**毫秒**时间戳（13 位），显式传入时优先于 `validUntil`（传 `0` 表示不过期）。**必须为未来毫秒值**：传 10 位秒级时间戳会被 400 拦截（提示疑似秒级——链端按毫秒解释恒为 1970 年，披露报 1067，用户侧显示 Invalid disclosed VC data）；毫秒但已过期同样 400 拦截 |
| `validUntil` | string | 否 | 有效期 ISO8601（如 `2027-08-24T00:00:00.000Z`），与 `validUntilMs` 二选一；两者都不传时缺省为**当前时间 + 1 年**（动态计算） |
| `credentialName` | string | 否 | 凭证展示名称（写入 `credential.name`） |
| `credentialDesc` | string | 否 | 凭证描述（写入 `credential.description`） |
| `issuedAt` | string | 否 | 签发时间 ISO8601，缺省取当前 UTC |

**请求示例（私钥模式）**

```bash
curl -X POST http://localhost:8080/api/util/vc-attestation \
  -H "Content-Type: application/json" \
  -d '{
    "issuerPrivateKey":"000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f",
    "subjectPrivateKey":"202122232425262728292a2b2c2d2e2f303132333435363738393a3b3c3d3e3f",
    "credentialSchema":"KycLevelCredential",
    "validUntil":"2027-08-24T00:00:00.000Z",
    "credentialName":"KycLevel Credential",
    "credentialDesc":"A mock KYC credential for testing the DID web upload flow."
  }'
```

**请求示例（地址模式）**

```bash
curl -X POST http://localhost:8080/api/util/vc-attestation \
  -H "Content-Type: application/json" \
  -d '{
    "issuerPrivateKey":"b8df85948dbd37335d137f6772b3c90bf1868d5e3288ce2242f3357624422555",
    "subjectAddress":"48QWpGsZpXJV3rdRvsiQb4iGzBW",
    "credentialSchema":"asdasd"
  }'
```

**请求示例（FN-DSA-512 后量子 issuer）**

issuer 组织使用后量子密钥时，`issuerPrivateKey` 为 1281 字节（hex 2562 字符），且必须同时传 `issuerPublicKey`（897 字节，hex 1794 字符），两者由 `/api/account/generate?keyType=fndsa512` 成对生成：

```bash
curl -X POST http://localhost:8080/api/util/vc-attestation \
  -H "Content-Type: application/json" \
  -d '{
    "issuerPrivateKey":"<1281字节 FN-DSA-512 私钥 hex>",
    "issuerPublicKey":"<897字节 FN-DSA-512 公钥 hex>",
    "subjectAddress":"3pbWorV6iS7Mv8iCs36JUi18RfFy",
    "credentialSchema":"Change",
    "credentialName":"Change Credential",
    "credentialDesc":"A mock Credential credential for testing the DID web upload flow.",
    "validUntil":"2027-08-31T00:00:00.000Z"
  }'
```

**响应示例**

成功响应为**裸 JSON 文档**（无 `success/code/data` 包装），结构与 `milon-vc-disclosure` 产物文件完全一致，可将响应体直接保存为 `.json` 文件使用：

```json
{
  "format": "milon-vc-disclosure",
  "version": 1,
  "credential": {
    "name": "asdasd Credential",
    "description": "A mock asdasd credential for testing the DID web upload flow.",
    "issued_at": "2026-08-24T00:00:00.000Z",
    "valid_until": "2027-08-24T00:00:00.000Z"
  },
  "disclosure": {
    "app": "Identity",
    "method": "DiscloseVcAttestation",
    "args": {
      "subject": "yCinBpqBNjzNtpcdzh9WApHYne6",
      "issuer": "3pbWorV6iS7Mv8iCs36JUi18RfFy",
      "issuer_key_id": 0,
      "credential_schema": "asdasd",
      "credential_hash": [207, 192, 54, 52, 222, 3, 142, 255, 94, 254, 101, 124, 255, 7, 166, 9, 151, 50, 145, 56, 67, 0, 99, 177, 66, 93, 145, 212, 221, 53, 128, 127],
      "valid_until_ms": 1819065600000,
      "issuer_signature": "a33e6bdc66a19dbc822adb39104ce21480ef934130856ada56fbe76ed02fc4b8bde810db0cb4bf1b89931328b35c6e94f692bcf30ba7d28c739d1d5a6980650e"
    }
  }
}
```

> 注：`valid_until` / `valid_until_ms` 为 `null` 表示凭证永不过期（请求传 `validUntilMs: 0` 时）。`issuer_signature` 长度随 issuer 密钥算法而定：Ed25519 为 64 字节（128 hex 字符），FN-DSA-512 为 666 字节（1332 hex 字符）。错误响应仍为统一的 `success/code/message` 包装结构。

---

#### 37. 设置 Mock 返回内容

- **方法**: `POST`
- **路径**: `/api/util/mock/set`
- **说明**: 测试用接口。请求体携带任意合法 JSON，服务端**字节级原样保存**（字段顺序、数字格式、缩进均保留），成功后返回一个**专属链接**（路径携带唯一 `id`），访问该链接即可原样获取本次设置的 JSON。内容保存在进程内存中，服务重启后失效。

**请求参数**

请求体为任意合法 JSON（对象、数组、字符串、数字、布尔、`null` 均可），无固定字段。

**请求示例**

```bash
curl -X POST http://localhost:8080/api/util/mock/set \
  -H "Content-Type: application/json" \
  -d '{"anyKey":"任意JSON，原样返回","nested":{"a":1}}'
```

**响应示例**

```json
{
  "id": "1f2a3b4c5d6e7f8090a1b2c3d4e5f6070",
  "url": "http://localhost:8080/api/util/mock/1f2a3b4c5d6e7f8090a1b2c3d4e5f6070"
}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | string | 本次设置的唯一标识（32 位 hex） |
| `url` | string | 专属访问链接，GET 该链接原样返回本次设置的 JSON |

> 错误响应（如请求体为空或非法 JSON）仍为统一的 `success/code/message` 包装结构。

---

#### 38. 获取 Mock 返回内容

- **方法**: `GET`
- **路径**: `/api/util/mock/:id`
- **说明**: 测试用接口。通过 `POST /api/util/mock/set` 返回的专属链接（或 `id`）获取对应的内容，**字节级原样返回**（与设置时一致，无 `success/code/data` 包装）。

**路径参数**

| 参数 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `id` | string | 是 | `POST /api/util/mock/set` 返回的唯一标识 |

**请求示例**

```bash
curl http://localhost:8080/api/util/mock/1f2a3b4c5d6e7f8090a1b2c3d4e5f6070
```

**响应示例**

即对应 id 设置的原始 JSON，例如：

```json
{"anyKey":"任意JSON，原样返回","nested":{"a":1}}
```

> 若 `id` 不存在，返回 `404`，响应为 `{"success":false,"code":404,"message":"mock response \"xxx\" not found: call POST /api/util/mock/set first"}`。

---

### 九、IDL 元数据

#### 39. 获取 IDL 元数据

- **方法**: `GET`
- **路径**: `/api/idl/metadata`
- **说明**: 返回当前网络下所有已加载 IDL app 的元数据，包括 app 列表、每个 app 的方法（指令）清单、参数 schema、返回值类型等。前端 IDL Tab 据此动态渲染方法树与参数表单，新增 IDL 方法无需修改前后端代码。

**请求参数**

| 字段 | 位置 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- | --- |
| `apps` | query | string | 否 | 逗号分隔的 app 名（如 `token,identity`），只返回这些 app 的元数据——全量约 200KB，建议过滤；含未知名返回 400 并附全部可用名 |

**请求示例**

```bash
curl http://localhost:8080/api/idl/metadata
curl "http://localhost:8080/api/idl/metadata?apps=token"
```

**响应结构**

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `data` | array | app 元数据列表，按 `appId` 升序排列 |
| `data[].appId` | number | app 的数字 ID（u8） |
| `data[].name` | string | app 名称（如 `token`、`nft`、`staking`） |
| `data[].description` | string | app 描述 |
| `data[].instructions` | array | 方法（指令）列表 |
| `data[].instructions[].name` | string | 方法名（PascalCase，如 `Transfer`） |
| `data[].instructions[].exampleArgs` | object | 按参数类型生成的调用模板（数值 0/地址占位/vec 数组/option null），可直接填空作为 args |
| `data[].instructions[].kind` | string | 方法类型：`entry`（写入）或 `view`（只读） |
| `data[].instructions[].handler` | string | 方法处理器名（snake_case，如 `transfer`、`balance_of`） |
| `data[].instructions[].discriminator` | number | 方法判别符（u16） |
| `data[].instructions[].args` | array | 参数列表 |
| `data[].instructions[].args[].name` | string | 参数名 |
| `data[].instructions[].args[].type` | string | 参数类型（原始 IDL 类型字符串，如 `Address`、`u64`、`vec<PublicKey>`） |
| `data[].instructions[].args[].role` | string | 参数角色：`input`（普通输入）、`signer`（必需签名者）、`any_signer`（任意签名者） |
| `data[].instructions[].returns` | object | 返回值类型（仅 `view` 方法存在） |
| `data[].instructions[].returns.type` | string | 返回值类型字符串 |
| `data[].instructions[].sponsor` | bool | 是否为赞助交易（仅 `entry` 方法可能存在） |

**响应示例**

```json
{
  "success": true,
  "code": 0,
  "message": "ok",
  "data": [
    {
      "appId": 1,
      "name": "account",
      "description": "Milon account app IDL",
      "instructions": [
        {
          "name": "Create",
          "kind": "entry",
          "handler": "create",
          "discriminator": 1234,
          "args": [
            {"name": "owner", "type": "Address", "role": "input"}
          ],
          "sponsor": true
        }
      ]
    },
    {
      "appId": 2,
      "name": "token",
      "description": "Milon token app IDL",
      "instructions": [
        {
          "name": "Transfer",
          "kind": "entry",
          "handler": "transfer",
          "discriminator": 18518,
          "args": [
            {"name": "token", "type": "Address", "role": "input"},
            {"name": "to", "type": "Address", "role": "input"},
            {"name": "amount", "type": "u64", "role": "input"}
          ]
        },
        {
          "name": "BalanceOf",
          "kind": "view",
          "handler": "balance_of",
          "discriminator": 25810,
          "args": [
            {"name": "owner", "type": "Address", "role": "input"}
          ],
          "returns": {"type": "u64"}
        }
      ]
    }
  ],
  "timestamp": "2026-07-23T10:00:00+08:00"
}
```

**使用说明**

- 前端 IDL Tab 加载此端点后，按 `name` 分组展示方法列表，选中方法时根据 `args` 动态渲染参数表单。
- `kind=view` 的方法通过 `/api/read`（单指令）或 `/api/read/multi`（多指令）调用，`methodName` 使用 `handler` 字段。
- `kind=entry` 的方法通过 `/api/simulate`（模拟）或 `/api/write`（落链）调用，需额外提供付款方与签名信息。
- `role=signer` 的参数需在 `signatureMode` 中提供对应签名模式；`role=any_signer` 表示可由任一签名者代签。

---

### 十、VC 全流程工具

#### 40. VC 签发披露全流程

- **方法**: `POST`
- **路径**: `/api/tool/vc-flow`
- **说明**: 给定证书颁发者（issuer）与个人用户（user）两方的私钥，**同步**自动完成整个 VC 链路：双方领水 → issuer 创建 Organization 型 DID → issuer 注册组织（`VcIssuer` 角色 + 声明凭证 schema）→ user 创建 Personal 型 DID → issuer 链下签发 N 张键值对凭证（schema 名 `prefix+序号`，缺省 `Test1~Test5`）→ user 逐张披露上链（`identity.DiscloseVcAttestation`）→ view 回读验证（`DisclosedVcs` + `HasValidVcFromIssuer`）。全流程约 10 笔交易，devNet 上预计 30 秒~2 分钟。**所有步骤幂等**：DID 已创建 / 组织已注册 / 凭证已披露时自动跳过（余额充足也跳过领水），可直接重跑。

**请求参数**

| 字段 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- |
| `issuerPrivateKey` | string | 是 | 颁发者私钥（hex/base58）：32 字节为经典 Ed25519；1281 字节为 FN-DSA-512（须同时传 `issuerPublicKey`） |
| `issuerPublicKey` | string | 条件必填 | 颁发者公钥，issuer 为 FN-DSA-512 私钥时必填 |
| `issuerAddress` | string | 否 | 颁发者地址；显式传入时须与私钥派生地址一致（防呆校验） |
| `userPrivateKey` | string | 是 | 个人用户私钥，格式同 issuer |
| `userPublicKey` | string | 条件必填 | 用户公钥，FN-DSA-512 私钥时必填 |
| `userAddress` | string | 是 | 用户地址（base58），取 `/api/accounts/generate` 返回的 `address`。必填：同一 32 字节私钥按 ed25519/secp256k1/bls12381 解释会派生**不同地址**，服务端按显式地址自动匹配曲线并锁定正确公钥；与私钥任何曲线派生都不一致时报 400 |
| `credentialPrefix` | string | 否 | 凭证 schema 前缀，缺省 `Test`（生成 `Test1`、`Test2`…） |
| `credentialCount` | number | 否 | 凭证张数，缺省 `5`，上限 `20` |
| `validUntilMs` | number | 否 | 凭证有效期毫秒时间戳，**必须为未来时间**——链端拒绝披露已过期凭证（错误 1067 Only a currently valid VC attestation can be accepted），过期值在开工前即被 400 拦截；`null`/`0`/不传 = 永久有效 |

**请求示例**

```bash
curl -X POST http://localhost:8080/api/tool/vc-flow \
  -H "Content-Type: application/json" \
  -d '{
    "issuerPrivateKey":"<颁发者私钥 hex>",
    "userPrivateKey":"<用户私钥 hex>",
    "userAddress":"<用户地址 base58,取账户生成接口返回的 address>"
  }'
```

**响应示例（data 字段）**

```json
{
  "issuer": {
    "address": "3pHqrfVpw4ziiWZ2S6graADk8sXu",
    "faucet": { "skipped": false, "claimed": true, "txHash": "0x…", "balanceBefore": "0", "balanceAfter": "10000000000" },
    "did":    { "skipped": false, "txHash": "0x…" },
    "organization": { "skipped": false, "txHash": "0x…" }
  },
  "user": {
    "address": "48QWpGsZpXJV3rdRvsiQb4iGzBW",
    "faucet": { "skipped": true, "claimed": false, "balanceBefore": "9800000000", "balanceAfter": "9800000000", "detail": "balance is sufficient, skip faucet" },
    "did":    { "skipped": false, "txHash": "0x…" }
  },
  "credentials": [
    {
      "index": 1,
      "schema": "Test1",
      "credentialJson": "{\"credentialSubject\":{\"id\":\"did:milon:…\",\"name\":\"Test1\",\"level\":1},…}",
      "credentialHash": "0x…",
      "validUntilMs": null,
      "issuerSignature": "…",
      "alreadyDisclosed": false,
      "disclosed": true,
      "discloseTxHash": "0x…"
    }
  ],
  "verification": [
    { "schema": "Test1", "onChain": true, "valid": true }
  ]
}
```

**使用说明**

- 幂等重跑：任一步已完成时对应步骤返回 `skipped: true` 并附 `detail`；链端报 `DidAlreadyExists(1024)` / `OrganizationAlreadyExists(1032)` / `VcAttestationAlreadyExists(1072)` 亦视为已完成。
- 领水策略：余额 ≥ 100 MIL 直接跳过；24h 冷却被拒但余额足够时放行并在 `detail` 说明。
- 中途失败：返回 500，`message` 标明失败阶段（如 `disclose credential Test3: …`），`data` 携带已完成步骤明细，可修复后直接重跑（幂等）。
- 凭证内容为确定性 JSON（不含时间戳），同参数重跑生成的 `credentialHash` 一致，满足链上幂等披露。
- 验证结果 `verification[]` 中 `onChain` 表示出现在 `DisclosedVcs` 列表，`valid` 为 `HasValidVcFromIssuer` 当前判定；验证失败不中断流程。
- **DID 默认完整创建**：双方建 DID 默认走 `CreateWithAlias` 完整创建——未显式给别名时服务端自动生成全局唯一别名（issuer 为 `org+地址前8位`、user 为 `user+地址前8位`，数字后缀随机代填，撞名自动换号重试），头像使用占位 URI；即**不传任何 DID 参数，产出的也是带别名的完整 DID**。
- **DID 选项透传**（可选）：请求体可带 `issuerDid` / `userDid` 对象覆盖默认行为——`alias` 显式指定别名主体；`autoAlias: false` 关闭自动别名；`services` 登记服务端点；`avatarUri` 自定义头像。幂等重跑时按差异补齐。示例：

```json
{
  "issuerPrivateKey": "<hex>",
  "userPrivateKey": "<hex>",
  "userAddress": "<base58>",
  "issuerDid": { "alias": "myorg", "services": [{ "label": "portal", "serviceEndpoint": "https://org.example.com" }] },
  "userDid": { "autoAlias": true, "avatarUri": "https://cdn.example.com/me.png" }
}
```

**DID 选项字段**

| 字段 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- |
| `alias` | string | 否 | 别名主体（不含数字后缀）；缺省自动生成（`org/user`+地址前 8 位） |
| `autoAlias` | bool | 否 | 缺省 `true`；显式 `false` 且未给 `alias` 时该方 DID 不绑定别名 |
| `suffix` | number | 否 | 显式数字后缀，缺省随机代填（撞名自动换号重试至多 3 次） |
| `services` | array | 否 | 服务端点列表 `[{ "label", "serviceEndpoint" }]` |
| `avatarUri` | string | 否 | 头像 URI（1-512 字节），缺省占位 URI |

---

### 十一、SFT 全流程工具

#### 41. SFT 创建-分发-合并-转移全流程

- **方法**: `POST`
- **路径**: `/api/tool/sft-flow`
- **说明**: 给定 owner 私钥，**同步**自动完成 sftoken 全生命周期：owner 领水（余额 ≥ 100 MIL 跳过；SFT 资源账户与份额接收者无需 gas）→ 创建 SFT（缺省服务端生成 FN-DSA-512 抗量子资源账户并在响应中返回私钥+公钥；传 `sft.address` 且链上已存在则跳过创建）→ 创建 slot（slot_id 链上递增分配，从 `SlotCreatedEvent` 回执提取；传 `slot.slotId` 则复用已有 slot）→ 分发（对 `distributions` 逐笔 Mint 直发，每笔 `(to, amount)` 铸出独立 token_id，从 `TokenMintedEvent` 回执提取）→ 合并（`merge.fromTokenId → toTokenId`，仅合并 owner 自己持有的份额，合并数量从 `TokenTransferredEvent` 提取）→ 转移（`transfer.tokenId → to`，`amount` 缺省为该 token 全额份额）→ 回读验证（`SftMetadata` / `SlotInfo` / `BalanceOf`）。**步骤开关 = 参数存在性**：不传某步参数即跳过该步，可自由组合（如仅对已有 SFT 做一次转移）。

**请求参数**

| 字段 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- |
| `ownerPrivateKey` | string | 是 | owner 私钥（hex/base58）：32 字节为经典 Ed25519；1281 字节为 FN-DSA-512（须同时传 `ownerPublicKey`）。slot/mint/merge/transfer 均由 owner 签名并支付 gas |
| `ownerPublicKey` | string | 条件必填 | owner 公钥，owner 为 FN-DSA-512 私钥时必填 |
| `ownerAddress` | string | 是 | owner 地址（base58）。必填：同一 32 字节私钥按 ed25519/secp256k1/bls12381 解释会派生**不同地址**，服务端按显式地址自动匹配曲线并锁定正确公钥 |
| `sft` | object | 否 | SFT 资源账户选项；缺省由服务端生成新资源账户（FN-DSA-512 抗量子，私钥+公钥随响应返回） |
| `sft.address` | string | 否 | 已有 SFT 地址：链上已存在（`SftOwnerOf` 可读）则跳过创建；不存在则须传 `sft.privateKey` 签名创建 |
| `sft.privateKey` | string | 条件必填 | SFT 资源账户私钥——仅在 `sft.address` 指向的 SFT 链上不存在时必填；资源账户仅签 `create_sft` 指令，gas 由 owner 代付 |
| `sft.publicKey` | string | 条件必填 | SFT 资源账户公钥，其为 FN-DSA-512 私钥时必填 |
| `sftMetadata` | object | 条件必填 | 创建新 SFT 时的元数据（需要创建时必填）；`name`（1..=128 字符）与 `symbol`（1..=32 字符）链端强制必填；`coverUrl` / `metadata` 为 URI 字符串；`attribute` 可选字符串（书写约定：`键=值`，多个键用 `&` 连接，如 `series=2026&grade=S`；链端不解析该串，原样存储）。复用已有 SFT 时可省略 |
| `royaltyBps` | number | 否 | 二级市场版税万分比（u16），缺省 `0`；版税接收人初始为 owner |
| `slot` | object | 否 | slot 选项；缺省跳过 slot 步骤。`slotId > 0` 表示复用已有 slot（与 `metadata`/`isTransferable` 互斥）；否则创建新 slot |
| `slot.slotId` | number | 否 | 复用的 slot_id |
| `slot.metadata` | object | 否 | slot 元数据覆盖 `{ "name", "symbol", "coverUrl", "metadata", "attribute" }`，全可选；未提供的字段动态继承 SFT metadata |
| `slot.isTransferable` | bool | 否 | slot 下 token 是否可转移，缺省 `true` |
| `distributions` | array | 否 | 分发列表，每笔 `{ "to", "amount", "metadata?" }` 一次 Mint 直发（独立 token_id），上限 20 笔。依赖 slot（复用或新建） |
| `merge` | object | 否 | 合并选项 `{ "fromTokenId", "toTokenId" }`，两字段必须同时提供；源与目标不能相同。**仅合并 owner 自己持有的份额**（链端语义） |
| `transfer` | object | 否 | 转移选项 `{ "tokenId", "to", "amount?" }`；`amount` 缺省（不传）= 该 token 在 owner 名下的全额份额（链上回读），显式传必须为正数 |
| `steps` | - | - | 无此参数——步骤开关即各参数是否存在：不传 `sft` 建新 SFT、传 `sft.address` 复用；不传 `slot` 跳过 slot；`distributions` 空不分发；`merge`/`transfer` 缺省不执行 |

**请求示例（全流程一把梭）**

```bash
curl -X POST http://localhost:8080/api/tool/sft-flow   -H "Content-Type: application/json"   -d '{
    "ownerPrivateKey": "<owner 私钥 hex>",
    "ownerAddress": "<owner 地址 base58>",
    "sftMetadata": { "name": "Milon SFT Demo", "symbol": "MSFT", "coverUrl": "https://milon.test/sft.png", "attribute": "series=2026&grade=S" },
    "royaltyBps": 50,
    "slot": { "metadata": { "name": "Level-1 VIP Card", "attribute": "level=1&vip=true" }, "isTransferable": true },
    "distributions": [
      { "to": "<接收者A地址>", "amount": 40 },
      { "to": "<接收者B地址>", "amount": 60, "metadata": { "attribute": "batch=b1" } },
      { "to": "<owner自己地址>", "amount": 30 }
    ],
    "merge": { "fromTokenId": 3, "toTokenId": 1 },
    "transfer": { "tokenId": 1, "to": "<接收者C地址>" }
  }'
```

**响应示例（data 字段）**

```json
{
  "owner": "3pHqrfVpw4ziiWZ2S6graADk8sXu",
  "faucet": { "skipped": true, "claimed": false, "balanceBefore": "9800000000", "balanceAfter": "9800000000", "detail": "balance is sufficient, skip faucet" },
  "sft": {
    "address": "5FsdeLbnTcHmYpqT8ubYb5yLpYjmaxrfVPyD7Ky3ky6rKxgN",
    "owner": "3pHqrfVpw4ziiWZ2S6graADk8sXu",
    "privateKey": "0x…",
    "created": true,
    "skipped": false,
    "txHash": "0x…",
    "detail": "generated new sft resource account (fndsa512)"
  },
  "slot": { "slotId": 1, "created": true, "reused": false, "txHash": "0x…" },
  "distributions": [
    { "to": "5DhThCgzEw3qTQNTGwcgpPWyQmEMGcB3mcLqMsZRE4AcdSUf", "amount": 40, "tokenId": 1, "txHash": "0x…" },
    { "to": "5GrwvaEF5zXb26Fz9rcQpDWS57CtERHpNehXCPcNoHGKutQY", "amount": 60, "tokenId": 2, "txHash": "0x…" },
    { "to": "3pHqrfVpw4ziiWZ2S6graADk8sXu", "amount": 30, "tokenId": 3, "txHash": "0x…" }
  ],
  "merge": { "fromTokenId": 3, "toTokenId": 1, "mergedAmount": 30, "txHash": "0x…" },
  "transfer": { "tokenId": 1, "to": "5DAQdpPavkNQAwj4p7cYRmH3DmZVJVk9RW5L8cEYdPvWbpHKmQL5", "amount": 30, "txHash": "0x…" },
  "verification": {
    "sftMetadata": { "name": "Milon SFT Demo", "symbol": "MSFT", "cover_url": "https://milon.test/sft.png", "metadata": "", "attribute": "series=2026&grade=S" },
    "slotInfo": { "metadata": { "name": "Level-1 VIP Card", "attribute": "level=1&vip=true" } },
    "balances": [
      { "tokenId": 1, "holder": "5DhThCgzEw3qTQNTGwcgpPWyQmEMGcB3mcLqMsZRE4AcdSUf", "balance": 100 },
      { "tokenId": 2, "holder": "5GrwvaEF5zXb26Fz9rcQpDWS57CtERHpNehXCPcNoHGKutQY", "balance": 0 }
    ]
  }
}
```

**使用说明**

- **步骤组合**：参数存在性即开关——只传 `sft.address` + `transfer` 即是对存量 SFT 的一次转移；只传 `sftMetadata` + `slot` 则只建 SFT 和 slot 不分发。
- **幂等边界**：`sft.address` 链上已存在则跳过创建、`slot.slotId` 复用、领水余额充足跳过，可幂等重跑；**分发/合并/转移是链上状态变更操作，重复调用会重复生效**，重跑前须确认（merge 的源 token 份额并空后链端会报错兜底）。
- **资源账户私钥**：服务端新生成的 SFT 资源账户私钥在 `sft.privateKey` 返回，请妥善保存——后续对该 SFT 重跑创建（如链上回滚后）需要它；仅复用已有 SFT 时无需私钥。
- **分发语义**：每笔 Mint 直发产生独立 token_id（份额按 `(token_id, owner)` 独立记账，同一 token_id 可被多地址同时持有）；如需「先整铸再拆分」请用 `/api/write` 直接调用 `Split` 指令（拆出量必须严格小于签名者份额）。
- **合并方向**：`merge` 把 owner 在 `fromTokenId` 的**全部**份额并入 `toTokenId`（同 slot），链端执行后源 token 份额归零。注意：分发直发给其他接收者的 token，owner 在其上份额为 0，无法作为 `fromTokenId`（链端报 1286 amount must be greater than zero）——请让 `distributions` 里包含一笔发给 owner 自己，或对存量 token 操作。
- **中途失败**：返回 500，`message` 标明失败阶段（如 `distributions[1]: …`），`data` 携带已完成步骤明细（含各步 txHash 与已生成的 `sft.privateKey` / `slotId`），修复后把 `sft.address`、`slot.slotId` 显式传回即可续跑，无需重复已完成步骤。
- **gas**：全程仅 owner 支付 gas（领水/创建 SFT/slot/mint/merge/transfer），SFT 资源账户与份额接收者均无需余额。

---

### 十二、DID 工具

把「建 DID」补成一整套：创建 + 别名（`identity.CreateWithAlias`/`SetAlias`）+ 服务 URI（`AddService` 等）+ 头像（`SetAvatarUri`）+ 密钥管理（`AddKey` 等）+ 停用（`Deactivate`）+ 文档查询（`Document`/`NameBinding`）。

**别名规则**：链上别名为「`alias-数字`」格式（如 `alice-1024`），**完整 DidName（alias+suffix 整体）全局唯一**；`suffix` 未指定时由服务端随机代填（4 位数字），代填撞上已占名（链端 1028）时自动换号重试至多 3 次，显式 `suffix` 撞名则直接报错。`address` 一律必填：同一 32 字节私钥按不同曲线解释会派生不同地址，显式地址用于锁定正确公钥（与 vc-flow 的 `userAddress` 同理）。

#### 42. DID 一键创建（聚合）

- **方法**: `POST`
- **路径**: `/api/tool/did/create`
- **说明**: 一步完成 DID 创建 + 别名绑定 + 服务登记 + 头像设置（有别名走链上 `CreateWithAlias`，否则 `Create`）。**幂等**：链上已有 DID 则跳过创建，按请求**补齐差异**——别名不同→`SetAlias`、缺失服务→逐条 `AddService`、显式头像与链上不同→`SetAvatarUri`（未传头像绝不覆盖链上值），可直接重跑。

**请求参数**

| 字段 | 类型 | 是否必填 | 说明 |
| --- | --- | --- | --- |
| `privateKey` | string | 是 | 私钥（hex/base58）；FN-DSA-512 私钥须同时传 `publicKey` |
| `publicKey` | string | 条件必填 | 公钥，FN-DSA-512 私钥时必填 |
| `address` | string | 是 | 账户地址（base58），曲线消歧 |
| `subjectType` | string | 否 | `Personal`（缺省）/ `Organization`（后续注册组织必须为 Organization） |
| `alias` | string | 否 | 别名字符串（不含数字后缀）；非空时创建即绑定别名 |
| `suffix` | number | 否 | 显式指定别名数字后缀；缺省服务端随机代填 |
| `services` | array | 否 | 服务端点列表，元素 `{ "label": "website", "serviceEndpoint": "https://…" }`，endpoint 须为绝对 URI |
| `avatarUri` | string | 否 | 头像 URI（1-512 字节）；创建时缺省用占位 URI，补齐时空值不覆盖链上 |

**请求示例**

```bash
curl -X POST http://localhost:8080/api/tool/did/create \
  -H "Content-Type: application/json" \
  -d '{
    "privateKey": "<私钥 hex>",
    "address": "<账户地址 base58>",
    "subjectType": "Personal",
    "alias": "alice",
    "services": [{ "label": "website", "serviceEndpoint": "https://alice.example.com" }],
    "avatarUri": "https://cdn.example.com/alice.png"
  }'
```

**响应示例（data 字段）**

```json
{
  "address": "QffKfGk3Jnp4k4qHJtbA8fwrW8E",
  "didId": "did:milon:QffKfGk3Jnp4k4qHJtbA8fwrW8E",
  "created": true,
  "steps": {
    "create":   { "skipped": false, "txHash": "0x…", "detail": "created with alias" },
    "alias":    null,
    "services": null,
    "avatar":   null
  },
  "document": { "subject": { "subject_type": {"index":0,"variant":"Personal"}, "address": "…" }, "keys": [], "services": [], "alias": {"alias":"alice","suffix":9386}, "avatar_uri": "…", "deactivated": false }
}
```

> `steps.alias`/`steps.services`/`steps.avatar` 仅在「已存在→补齐差异」路径出现；`document` 为创建/补齐后的链上最新文档。

#### 43. 设置/更换 DID 别名

- **方法**: `POST`；**路径**: `/api/tool/did/set-alias`
- **说明**: 为已有 DID 设置或更换全局唯一别名（链上 `SetAlias`）。代填 suffix 撞名自动换号重试。

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `privateKey`/`publicKey`/`address` | string | 是 | 同上 |
| `alias` | string | 是 | 别名字符串（不含后缀） |
| `suffix` | number | 否 | 显式数字后缀，缺省随机代填 |

```bash
curl -X POST http://localhost:8080/api/tool/did/set-alias \
  -H "Content-Type: application/json" \
  -d '{"privateKey":"<hex>","address":"<base58>","alias":"bob"}'
```

响应 `data`：`{ "address", "txHash", "name": {"alias","suffix"}, "nameBinding" }`（`nameBinding` 为按名反查结果，失败时 `null`）。

#### 44. 添加 DID 服务端点

- **方法**: `POST`；**路径**: `/api/tool/did/add-service`
- **说明**: 为 DID 添加服务端点（链上 `AddService`），service id 由链上分配。

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `privateKey`/`publicKey`/`address` | string | 是 | 同上 |
| `label` | string | 是 | 服务标签（非空） |
| `serviceEndpoint` | string | 是 | 绝对 URI（`https://…` 等） |

响应 `data`：`{ "address", "txHash", "document" }`——`document` 为最新文档，从 `services[]` 中取链上分配的 `id`。

#### 45. 更新 DID 服务端点

- **方法**: `POST`；**路径**: `/api/tool/did/update-service`

在 43 的基础上增加：`id`（number，必填，待更新的服务 id）。响应同 43。

#### 46. 移除 DID 服务端点

- **方法**: `POST`；**路径**: `/api/tool/did/remove-service`

请求仅 `privateKey`/`publicKey`/`address` + `id`（number，必填）。响应同 43。

#### 47. 设置 DID 头像 URI

- **方法**: `POST`；**路径**: `/api/tool/did/set-avatar-uri`

请求为公共字段 + `avatarUri`（string，必填，1-512 字节）。响应同 43。

#### 48. 添加 DID 密钥

- **方法**: `POST`；**路径**: `/api/tool/did/add-key`

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `privateKey`/`publicKey`/`address` | string | 是 | 同上 |
| `newPublicKey` | string | 是 | 要加入文档的新公钥（base58） |
| `label` | string | 否 | 密钥标签，缺省 `null` |

响应 `data`：`{ "address", "txHash", "document" }`，从 `keys[]` 中取链上分配的 `id`。

#### 49. 更新 DID 密钥

- **方法**: `POST`；**路径**: `/api/tool/did/update-key`

在 47 的基础上增加：`id`（number，必填，待更新的密钥 id）。

#### 50. 移除 DID 密钥

- **方法**: `POST`；**路径**: `/api/tool/did/remove-key`

请求为公共字段 + `id`（number，必填）。最后一把密钥链端拒绝（错误 1042 CannotRemoveLastKey）。

#### 51. 停用 DID

- **方法**: `POST`；**路径**: `/api/tool/did/deactivate`
- **说明**: 停用该 DID（链上 `Deactivate`），停用后 identity 全部写操作被拒（错误 1026），**不可逆恢复需谨慎**。请求仅公共字段，响应 `{ "address", "txHash" }`。

#### 52. 查询 DID 文档

- **方法**: `GET`；**路径**: `/api/tool/did/:address/document`
- **说明**: 查询完整 DID 文档（链上 `Document` view）。未创建返回 404（`DidNotFound`/1025）。

```bash
curl http://localhost:8080/api/tool/did/QffKfGk3Jnp4k4qHJtbA8fwrW8E/document
```

响应 `data`：`{ "address", "didId", "document": { subject, controller, keys[], services[], alias, avatar_uri, updated_at_ms, deactivated } }`。

#### 53. 按别名反查绑定

- **方法**: `GET`；**路径**: `/api/tool/did/name-binding?name=alice-1024`
- **说明**: 按完整 DidName 反查绑定（链上 `NameBinding` view）。未绑定返回 404（`NameNotFound`/1029）。

响应 `data`：`{ "name": {"alias","suffix"}, "binding": { "name": …, "subject": {"subject_type","address"} } }`。

---

## 十三、AI 辅助工具（聚合与快捷）

面向 AI 代理高频工作流的高层封装：多步组合压成一步、易错参数内部化。与 MCP 端点的 8 个同名工具一一对应。

#### 62. 交易全链路追踪

- **方法**: `GET`　**路径**: `/api/transactions/:hash/track?timeoutSecs=60`
- **说明**: tx_get + tx_wait + tx_events 聚合。先查存在，存在则等待确认（缺省 60s），返回 `data.status`（`not_found` / `timeout` / `confirmed`）+ 交易摘要 + 事件；子步骤失败折叠为终态而非 500。

```bash
curl "http://localhost:8080/api/transactions/<hash>/track?timeoutSecs=30"
```

#### 63. IDL app 轻量清单

- **方法**: `GET`　**路径**: `/api/idl/apps`
- **说明**: 返回全部 app 的 `{appId, name, description, instructionCount}`——`/api/idl/metadata` 全量约 200KB 易撑爆 AI 上下文，先调本端点再按需查下一个。

#### 64. 单 app 方法明细

- **方法**: `GET`　**路径**: `/api/idl/apps/:appName/methods`
- **说明**: 返回单个 app 的全量方法（参数/返回值/signer 角色/错误码）。注意 `name` 为 PascalCase（如 `Transfer`），合约调用的 `methodName` 用它；`handler` 字段是 snake_case 仅供对照。

#### 65. MIL 转账快捷封装

- **方法**: `POST`　**路径**: `/api/tool/transfer-mil`
- **说明**: 只需 `to` / `amount`（最小单位）/ `privateKey`（`keyType` 缺省 secp256k1），内部完成密钥派生地址、填充 token.Transfer 全部固定参数（MIL 代币地址、unified_payer_all、pubkey 签名模式自动修正），复用与 `/api/write` 完全相同的提交路径。**免私钥用法**：不传 `privateKey` 改传 `fromAddress`（转出方地址）——地址命中 `X-Milon-Accounts` 配置账户时自动回填私钥（见「操作账户与地址即引用」）；fndsa512 账户此时 `keyType` 也按配置回填。

```bash
curl -X POST http://localhost:8080/api/tool/transfer-mil -H 'Content-Type: application/json'   -d '{"to":"<base58地址>","amount":1000000,"privateKey":"<hex私钥>"}'
# 地址即引用（需 X-Milon-Accounts 已配置该地址）：
curl -X POST http://localhost:8080/api/tool/transfer-mil -H 'Content-Type: application/json' -H 'X-Milon-Accounts: <base64>' -d '{"to":"<base58地址>","amount":1000000,"fromAddress":"<转出方地址>"}'
```

#### 66. 地址全景聚合

- **方法**: `GET`　**路径**: `/api/accounts/:address/summary`
- **说明**: MIL 余额 + 冻结量 + faucet 冷却剩余 + DID 文档一站返回；子项失败不整体失败（字段置 null，`errors` 说明；DID 未创建属正常态，`did` 为 null）。

#### 67. 安全版合约写

- **方法**: `POST`　**路径**: `/api/write-safe`
- **说明**: 请求体与 `/api/write` 一致。先按 `/api/simulate` 路径模拟（不消耗 gas）：失败 → 返回 `stage=simulate_failed` 与错误并**阻止上链**；通过 → 与 `/api/write` 同路径真签提交（`stage=submitted`）。

#### 68. 错误码翻译

- **方法**: `GET`　**路径**: `/api/errors/:query`
- **说明**: `query` 为十进制错误码或名字子串（大小写不敏感），聚合 API 层码表与全部 IDL app 的链上错误码，返回 `[{source: "api"|"app:<名>", code, name, message, solution?}]`。

```bash
curl http://localhost:8080/api/errors/521   # → token.VcRequired
curl http://localhost:8080/api/errors/Cooldown
```

#### 69. 客户端配置账户脱敏回显

- **方法**: `GET`　**路径**: `/api/accounts-config`
- **说明**: 回显**当前请求**携带的操作账户（`X-Milon-Accounts` 头或 `MILON_ACCOUNTS` 兜底，即当前用户客户端配置的那份）。每条返回 `{name, address, keyType, publicKeyFingerprint, source}`——公钥只回 sha256 指纹前 8 hex、`source` 为 `"header"` / `"env"`，**永不返回 privateKey 与公钥全文**。未携带账户时 `data` 为空数组，`message` 提示配置方法。与 MCP 工具 `account_config_list` 同源。

```bash
curl -H 'X-Milon-Accounts: <base64>' http://localhost:8080/api/accounts-config
```

---

## 十四、测试数据播种器（seed v2）

一键在 devNet 重建全套测试数据：账户（领水/DID/VC 证书/余额档）、多签、普通+合规代币、SFT 多场景、VC 生命周期、交易演示。

**唯一真相源是动作清单 `actions`（2026-11-30 契约）**：规模（账户数、代币数与精度、槽位数、分配计划数）和开关全部在动作参数里，计划由 `seedPlanSpecFromActions` 单向派生，不存在第二套配置。确定性：同 seed 短语 + 同动作清单 → 每次重建的地址/代币/SFT/证书矩阵完全一致；进度按动作清单哈希命名空间写入 `data/seed_state.json`，中断后重跑同清单自动跳过已完成阶段。

> **破坏性变更（2026-11-30）**：`config` / `overrides` / `scale` / `modules` 入参已移除，传入会返回 400 并提示改用 `actions` 或 `preset`。旧的 `SeedConfig` 表单（控制台旋钮）已下线，改由动作面板统一配置。

#### 70. 播种端点总览

| 端点 | 方法 | 说明 |
| --- | --- | --- |
| `/api/tool/seed/templates` | `GET` | 内置动作预设（minimal/standard/full），每项是一整套 `actions` |
| `/api/tool/seed/actions` | `GET` | 动作目录：34 个有序原子动作（开关/前置/参数 schema/幂等码），前端据此自动渲染表单 |
| `/api/tool/seed/plan` | `POST` | 计划预览，不上链；body 为 `{seedPhrase?, preset?, actions?, runOptions?}`（`actions` 优先于 `preset`） |
| `/api/tool/seed/accounts` | `POST` | 派生账户总表（不上链）：名称/角色/曲线/地址/公钥，**不含私钥**——总览页私钥列由前端本地 sha256(短语:角色:名字) 得出 |
| `/api/tool/seed/dataset` | `GET` | 断点状态文件只读视图：按 configHash 命名空间汇总各模块阶段产物（代币/SFT 地址等） |
| `/api/tool/seed` | `POST` | 启动播种任务（异步，202 返回 `jobId`；**同刻仅一个**，重复返回 409） |
| `/api/tool/seed/status/:id` | `GET` | 任务进度快照（模块阶段/日志 tail/动作清单/执行报告/链上资产） |
| `/api/tool/seed/latest` | `GET` | 最近一次任务 `{jobId, status, startedAt, finishedAt}`；无任务时 `jobId` 为空。前端刷新后用它在无 jobId 时恢复进度 |

#### 71. GET /api/tool/seed/templates

响应 `data`：三预设数组，元素 `{key, name, description, actions: [{id, enabled, params?}]}`。前端点击即把整套动作灌进动作面板；API 直调方也可直接取用。

三预设矩阵（内容取自 `handler/seed_preset_actions.go`，等价性由 `seed_preset_actions_test.go` 对照旧模板快照钉死）：

| 旋钮 | minimal 极简 | standard 标准（=默认配置） | full 全量 |
| --- | --- | --- | --- |
| accounts.count | 3 | 8 | 100 |
| accounts.curves | fndsa512 | fndsa512 | fndsa512 |
| accounts.faucet / did / vcCert | true / false / false | true / true / true | true / true / true |
| accounts.balanceTiers | one | one（`acct.faucet` 内部给） | one（`acct.faucet` 内部给） |
| accounts.leaveUncertified | 0 | 0 | 1 |
| multisig.count（signers/threshold，faucet/did） | 0 | 1（5/3，true/true） | 5（5/3，true/true） |
| tokens.count / decimals / complianceCount | 1 / [6] / 0 | 3 / [0,6,9] / 1 | 20 / [0..9] / 2 |
| tokens.freezeDemo | false | true | true（覆盖全部普通代币） |
| sft.count / slotsPerSft / tokensPerSlot | 1 / 1 / 3 | 2 / 5 / 3 | 10 / 10 / 20（2000 张） |
| sft.scenarios | transferable | 全部五场景 | 全部五场景 |
| sft.postOps | false | true | true |
| sft.holderMode | first | rotate | rotate |
| vesting.plans（recipients） | 0（关闭） | 0（关闭） | 10（3 人 + 领取） |

> 场景五键：`transferable`（可转+后置互转）/ `frozen`（铸后冻结）/ `merge`（两枚合一）/ `burn`（销毁一枚）/ `reject_transfer`（不可转 slot，转账预期被拒）。

#### 71z. 2026-12-08 full 扩量（规模优先·大量）

**预设**
- `full`：100 账号 · 20 代币（含 2 合规）· 5 多签（3-of-5）· 10 SFT × 10 槽 × 20 张（2000 张）· **1 个托管计划**（3 人 + 领取，每人 `total=100000` / `initial=20000`）；目录动作全开（含 `acct.consolidate`）；约 57 分钟（736 笔，2026-12-09 `/seed/plan` 实测预估）。
- `standard`：规模不变，`sft.slot.slotsPerSft` 2 → 5（五种场景各有一个槽），不再含 `acct.balance_tiers`。
- `minimal`：不变。

> **托管计划为何只留 1 个**（2026-12-08 两轮实跑实测）：链端 `CreateVesting` 要求 creator 持有 **370 万 MIL 固定门槛**，与 `total` 无关 —— 实测 `total=110 万` 与 `total=10 万` 的 `required` 都是 `3,700,000`。10 个计划需 3,700 万，而链上 100 个用户余额合计仅约 1,218 万、admin 单次只能领 1 MIL，归集补不够。按设计文档「风险与对策」下调规模：1 个计划需 955 万，与归集实测可达的 914 万同量级。

> **归集口径**：`estimate.adminGasSafe` = gas × 安全系数 + 托管门槛（每计划 370 万）。归集按它补缺口，并为**后续要自付的账户**留预留：
> - 合规 owner / minter / victim、SFT 后置持有人：按动作笔数 × 单笔 gas 上界（2.5 万）留，向上取整到 10 万；
> - **交易演示出资方**（`tx.mil_transfer` / `tx.batch_transfer` 的 from）：不参与归集 —— 这些动作的作用就是把钱转出去，收走就没余额可演示（实测 test01 只剩 303、批量转账报 513）。
>
> 归集**不落幂等键**（`SkipIdempotentKey`）：它按实时余额重算，落了键会让上次没补上的缺口永远补不上。

**新增动作**
- `acct.consolidate`（order 13，整块执行）：按实测成本表估算本轮管理员 gas 缺口，从用户归集补足。参数 `keepPerAccount`（默认 200000）、`safetyPercent`（默认 130，100..300）、`maxAccounts`（默认 20，0 = 不限）。产物 `{need, adminBalance, collected, from, shortfall, failed}`。

**新增参数**
- `sft.slot.batchMint`（默认 true）、`sft.slot.maxPerTx`（默认 60，1..62）：一槽的代币打包进尽量少的交易；`gas = 4000 + 1428 × 指令数`。提交阶段被拒自动回退逐笔并告警。
- `sft.slot.holderMode`（`rotate` 默认 / `first`）：每槽代币全给同一持有人，槽位在账号间轮流。
- `vest.claim.maxWaitSec`（默认 240，0..900）：距可领时刻不超过该值就等待后再领。
- `vc.issue.leaveUncertified`（默认 0，0..5）：从签发名单末尾留 N 个无证用户供合规拦截实测。

**槽位目标键**
- 同场景第 n 个槽的目标键为 `set01|transferable#n`（第 1 个不带 `#`）。`targets` 里写 `set01|transferable` = 该场景全部槽；写 `set01|transferable#2` = 只那一个槽。旧键向后兼容。

**响应新增字段（只追加）**
- `POST/GET /api/tool/seed/plan`：`estimate {txCount, adminGas, adminGasSafe, consolidateAccounts, durationSec, waitSec}`。
- `GET /api/tool/seed/status/:id`：`progress {total, done, action, label, percent, elapsedMs, etaMs}`。
- `GET /api/tool/seed/runs`：每条追加 `counts`（`SeedReportCounts`）。
- `GET /api/tool/seed/auto`：`lastJob {id, preset, genesisHash, startedAt, resumeCount}`（服务端写入，`POST` 入参不接受）。
- `GET /api/tool/seed/chain-watch`：`autoJob {id, status, counts, progress}`。

**状态语义**
- 2026-12-10 失败语义重定义：任务级只有 `failed`（根基级故障：节点不可达/派生失败/admin 无 gas/用户中止）与 `completed`（其余一切，含步骤级失败/延后/断言不符）两态；`completed_with_errors` 不再产生（旧落盘数据前端按 completed+failed>0 归一显示「完成 · N 项未达成」）。健康度见 `health` 字段（total/ok/skipped/deferred/expected/observed/failed/rate），断言型动作结果不符预期记 `observed` 观察项不算失败。
- 任务启动时与每个动作结束后落盘 running 态快照；进程重启后轮询器发现上一个自动任务仍 running 且无结束时间，会用同一预设续跑（幂等键直接跳过已完成步骤），最多 5 次。
- 目录动作数由 34 增至 35（新增 `acct.consolidate`）。

#### 71a. GET /api/tool/seed/actions（动作目录）

把原先写死在六大模块里的「造什么数据」拆成 **34 个有序、可开关、可配参数的原子动作**。目录是唯一真相源：前端按 `order` 渲染列表 + 每行一个开关 + 按 `params` schema 自动长输入框，**新增动作只需后端注册一条，页面自动长出该项**。

响应 `data`：

| 字段 | 说明 |
| --- | --- |
| `actions` | 有序动作数组（按 `order` 升序），见下表 |
| `defaults` | 旧口径 `standard` 模板转译出的默认清单 `[{id, enabled, targets, params}]`，前端「恢复标准预设」用 |
| `presets` | 三内置模板（同 `/templates`） |
| `runOptions` | 执行旋钮默认值（同 `SeedRunOptions`） |
| `modules` | 模块执行顺序 `accounts/multisig/tokens/vesting/sft/vc/compliance/txs` |
| `targetKinds` | 目标域枚举：`admin/issuers/users/multisig/tokens/sfts/vestings/compliance/credentials/txs` |

单个动作条目：

| 字段 | 说明 |
| --- | --- |
| `id` / `order` / `module` / `label` / `desc` | 标识、执行序（10/20/30… 留空档便于插新）、所属模块、中文名与说明 |
| `requires` | 前置动作 id：勾选后置动作时前端联动勾上、服务端 `normalize` 二次补全（双保险） |
| `targetKinds` | 作用目标域，决定「逐目标执行」的对象集合 |
| `perTarget` | true = 每个目标一条结果（条目级容错，单条失败不拖累同动作其他目标） |
| `assertion` / `expectCode` | 断言型动作：命中预期错误码才算通过，竟然成功则记环境异常 |
| `critical` | true = 失败即中止整轮（如 `acct.faucet`，admin 没 gas 后续全废） |
| `params` | 参数 schema 数组 `{key,type,label,desc,scope,default,enum,min,max,unit}`；`type` ∈ `int/uint/string/bool/enum/stringList/intList`；`scope` ∈ `plan`（改它会重建计划）/ `run`（执行期直接读） |
| `defaults` | 由 `params` 派生的默认值表，便于前端一次取全 |
| `tolerableCodes` | 链端幂等码，命中记 `skipped` 不算失败 |

34 个动作按模块分组（`handler/seed_actions_catalog.go`）：

| order | id | 模块 | 说明 |
| --- | --- | --- | --- |
| 10 | `acct.faucet` | accounts | 领水（gas），关键动作；2026-11-25 起水龙头单次仅 1 MIL |
| 11 | `acct.did` | accounts | 创建 DID（别名/头像/主体类型） |
| 12 | `acct.balance_tiers` | accounts | 余额档位补差（`sequential`/`even` 策略、`warn_skip`/`fail` 短缺处理） |
| 20 | `ms.pq_owner` | multisig | 多签账户 PQ 密钥准备（链端 2026-11-12 起多签授权全 PQ 化） |
| 21 | `ms.faucet` | multisig | 多签账户领水 |
| 22 | `ms.did` | multisig | 多签账户 DID（必须在 `ms.create` 前，否则链端拒单公钥签名 285） |
| 23 | `ms.create` | multisig | 注册多签（signers/threshold/权重） |
| 30 | `tok.create` | tokens | 创建代币（数量/精度轮转/符号前缀） |
| 31 | `tok.mint` | tokens | 铸造分发（`matrix`/`equal`/`total` 三种分配方式） |
| 32 | `tok.freeze_demo` | tokens | 冻结演示 |
| 40 | `sft.create` | sft | 创建 SFT 集合 |
| 41 | `sft.slot` | sft | 建槽位并分发（五场景） |
| 42 | `sft.post_burn` | sft | 后置：烧卡 |
| 43 | `sft.post_transfer` | sft | 后置：转移（持有人签名） |
| 44 | `sft.post_reject_transfer` | sft | 后置：不可转移拦截实测（断言型） |
| 45 | `sft.post_freeze` | sft | 后置：冻结 |
| 46 | `sft.post_merge` | sft | 后置：合并 |
| 50 | `vest.mint_escrow` | vesting | 托管出资补铸 |
| 51 | `vest.create` | vesting | 创建分配计划（`plans:0` = 整块关闭；`reuseTokens` 关则每计划独立建代币） |
| 52 | `vest.claim` | vesting | 领取释放（541 cliff 未到记 `deferred`，不落幂等键） |
| 60 | `vc.issue` | vc | 签发凭证（含建 schema 七步） |
| 61 | `vc.freeze` | vc | 冻结凭证 |
| 62 | `vc.revoke` | vc | 撤销凭证 |
| 70 | `cmp.credential_id` | compliance | 取合规凭证 ID |
| 71 | `cmp.create_token` | compliance | 创建合规代币 |
| 72 | `cmp.set_mode` | compliance | 设置合规模式 |
| 73 | `cmp.add_requirement` | compliance | 添加凭证要求 |
| 74 | `cmp.mint_to_minter` | compliance | 铸给 minter |
| 75 | `cmp.accept_transfer` | compliance | 持证用户转账（应成功） |
| 76 | `cmp.reject_uncertified` | compliance | 无证用户拦截实测（断言型，521/522） |
| 77 | `cmp.verify_config` | compliance | 回读链上合规配置 |
| 80 | `tx.mil_transfer` | txs | MIL 互转 |
| 81 | `tx.batch_transfer` | txs | MIL 批量转账 |
| 82 | `tx.expect_fail` | txs | 预期失败实测（断言型，默认 513） |

#### 71b. 动作清单请求字段（`/plan` 与 `/seed` 共用）

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `actions` | `[{id, enabled, params?, targets?, critical?}]` | 动作清单。只覆盖个别动作的 `enabled`/`params`/`targets`/`critical`，**未出现的动作沿用旧 config 转译结果**。`enabled=false` 的动作由服务端过滤掉 |
| `runOptions` | object | 执行旋钮，见下表 |

`runOptions`（`SeedRunOptions`）：

| 字段 | 类型 | 默认 | 说明 |
| --- | --- | --- | --- |
| `onError` | string | `continue` | `continue` = 记错继续；`stop` = 任一失败即中止（等价把所有动作标 critical） |
| `transientRetries` | int | 3 | 瞬态背压重试次数（不含首次），夹在 0..10；治 `verify queue full` status 4 |
| `backoffBaseMs` / `backoffMaxMs` | int | 800 / 8000 | 指数退避基数与封顶 |
| `throttleMs` | int | 0 | 每笔提交后固定间隔，夹在 0..60000 |
| `dryRun` | bool | false | 只解析/校验/出报告，**不提交任何交易** |
| `reset` | bool | false | 清空本 configHash 命名空间幂等状态后重跑 |
| `modules` | string[] | — | 兼容旧 modules 过滤 |
| `reportPath` / `assetsPath` | string | `data/seed_report.json` / `data/seed_assets.json` | 产物落盘路径 |

示例（只跑领水 + 建代币，干跑）：

```bash
curl -X POST http://localhost:8080/api/tool/seed -H 'Content-Type: application/json' -d '{
  "preset": "minimal",
  "runOptions": {"dryRun": true, "onError": "continue"},
  "actions": [
    {"id":"acct.faucet","enabled":true},
    {"id":"acct.did","enabled":true},
    {"id":"tok.create","enabled":true,"params":{"count":1}}
  ]
}'
```

响应额外带 `actions`（已解析清单，含自动补的前置与合并后的参数）与 `configHash`。

#### 71c. 执行产物：报告与链上资产

执行器按目录顺序跑动作，逐条记录结果，收尾落两个文件：

- **`data/seed_report.json`**（`SeedReport`）：`{jobId, configHash, status, startedAt, finishedAt, fatal?, counts{total,ok,skipped,deferred,expected,failed,fatal}, steps[]}`。`steps[]` 每项 `{action,label,module,target,status,class,code,error?,txHash?,data?,ms,at}`；`status` ∈ `ok/skipped/deferred/expected/failed/fatal`，`class` 为错误分类（`business/transient/idempotent/deferred/fatal/ambiguous`）。
- **`data/seed_assets.json`**（`SeedAssets`）：按报告汇总的链上资产清单 `{configHash, generatedAt, accounts, multisig, tokens, sfts, vestings, credentials, compliance, txCount}`。**只出地址/公钥/别名，私钥永不入报告**（有单测 `TestSeedAssetsExcludePrivateKeys` 钉死）。

任务状态语义（2026-12-10 重定义）：`failed` 仅根基级故障；`onError=continue` 下步骤级失败不再改变任务状态（恒 `completed`），失败明细在 `report.counts` 与 `report.health`。

#### 72. POST /api/tool/seed 与 POST /api/tool/seed/plan

两端点共用同一请求体，解析优先级：**显式 `actions` > `preset` 动作预设**。两者都没有则返回 400（不再静默落 standard 模板——空请求跑出整套数据是旧实现的坑）。

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `preset` | string | 否 | 动作预设键 `minimal` / `standard` / `full`（仅在未传 `actions` 时生效） |
| `seedPhrase` | string | 否 | 种子短语，缺省 `milon-devnet-seed-v1` |
| `reset` | bool | 否 | true 时清空 seed_state 后再跑（仅 POST /api/tool/seed 生效） |
| `actions` | `[{id,enabled,params?,targets?,critical?}]` | 否 | **动作清单（唯一真相源）**；未声明的动作一律不执行（详见 §71b） |
| `runOptions` | object | 否 | 执行旋钮：`onError`/`transientRetries`/`backoffBaseMs`/`backoffMaxMs`/`throttleMs`/`dryRun`/`reset`（详见 §71b） |

校验失败返回 400，`data` 为带字段路径的错误数组（如 `actions[acct.faucet].params.count: 须 ≤ 200, got 0`）；`/plan` 预览与 `/seed` 启动共享同一校验。校验通过时 `/plan` 返回 `{plan, summary}`：`plan` 为确定性播种计划（scale=custom/configHash/seedPhrase/admin/users/issuers/multisig/tokens/sfts/vcIssuers/vcLifecycle/compliance/vestings/txs；`vestings` 每项 `{key, symbol, reuseToken?, startDelaySeconds, recipients[{name,total,initial,initialPeriodSeconds,periodSeconds,periods}], claim?}`——每计划绑定独立代币，非合规代币池不足时补建 `VT01..` 并入 `plan.tokens`（admin 铸额=Σ托管）），`summary` 为 `{accounts, multisig, tokens, tokensCompliance, sftSets, sftSlots, sftTokens, vestings, txEstimate, warnings?}`。

`POST /api/tool/seed` 校验通过后立即返回 202 `{jobId, status:"running", preset, modules, actions, configHash}`（`actions` 为已解析动作清单摘要，含自动补的前置与合并后参数）；已有任务在运行时返回 409（message 附运行中任务的 id 与状态）。执行器任何 panic 转为任务失败，不拖垮进程。

#### 73. GET /api/tool/seed/status/:id

响应 `data` 快照：

| 字段 | 说明 |
| --- | --- |
| `id` / `status` | 任务 id；`running` / `completed` / `failed`（旧落盘可能仍带 `completed_with_errors`，按 completed 处理） |
| `error` | 失败原因（仅 failed） |
| `preset` / `configHash` | 模板键；配置命名空间哈希（sha256(seedPhrase+规范 JSON) 前 16 hex，同配置同哈希→断点续跑，改任一旋钮→新命名空间） |
| `modules` / `startedAt` / `finishedAt` | 模块列表与毫秒时间戳 |
| `config` / `summary` | 生效配置与计数摘要（计划已构建并发布，状态回显直接读） |
| `stages` | 模块 → 已完成阶段名列表（剥 configHash 前缀显示；仅本任务命名空间） |
| `logs` | 日志 tail（最多 120 行） |
| `accounts` | completed 后的关键地址表（admin/用户/代币符号/SFT，仅展示，**私钥永不返回**） |
| `actions` | 本次执行的动作清单摘要 `[{id,label,module,targets,critical,params}]` |
| `report` | 执行报告（同 `data/seed_report.json`，见 §71c） |
| `assets` | 链上资产清单（同 `data/seed_assets.json`，见 §71c） |

> 步骤级失败（2026-12-10 语义）：`onError=continue` 下失败条目如实记入 `counts.failed`，但任务状态仍为 `completed`。前端按 counts 显示「完成 · N 项未达成」（黄），并展示失败条目摘要（最多 20 条，其余提示查 `data/seed_report.json`）。

#### 74. POST /api/tool/seed/accounts

派生账户总表（控制台「当前数据集总览」的数据源，不上链）。请求体与 §72 同构：`{seedPhrase?, preset?, actions?}`，动作归一与校验同款（非法 → 400 带字段路径错误数组）。

响应 `data`：`{seedPhrase, configHash, accounts: [{name, role, curve, subjectType?, alias?, address, publicKey}]}`。顺序确定：admin → users → issuers → multisig → tokens（含合规）→ sfts。地址/公钥走 SDK 派生，与执行器 `SeedBuildAccounts` 同一函数（逐字段一致，同请求确定性重复）；**响应不含私钥**——私钥 = `sha256(短语:角色:名字)`，由前端本地派生显示，服务端「永不返回私钥」不变量保持（`/status` 地址表、`accounts-config` 同款）。

```bash
curl -X POST http://localhost:8080/api/tool/seed/accounts -H 'Content-Type: application/json' \
  -d '{"scale":"full"}'
```

#### 75. GET /api/tool/seed/dataset

断点状态文件（`data/seed_state.json`）只读视图，供总览页展示「当前生效数据集」（哪个 configHash 有哪些模块完成到什么阶段、代币/SFT 链上地址等产物）。

响应 `data`：`{datasets: [{configHash, modules: {模块: {阶段: 产物}}, stageCount}], updatedAt}`。

- 命名空间按 `configHash` 升序；v1 遗留键（无前缀）归 `configHash: ""`
- 文件缺失/损坏返回空 `datasets`（200，非报错，与 LoadSeedState 容错口径一致）
- `updatedAt` 为状态文件 mtime（毫秒；缺失为 0）

```bash
curl http://localhost:8080/api/tool/seed/dataset
```

#### 计划内部规格字段表（**不再是对外入参**，仅供阅读计划构建逻辑）

> 2026-11-30 起这些字段由动作参数派生（`handler/seed_plan_spec.go`），HTTP 层已不接受 `config`。下表保留用于理解计划规模从哪来，以及各字段的合法范围（动作参数的 `bounds()` 与之一致）。

| 路径 | 类型 | 缺省（standard） | 约束（校验错误带字段路径） |
| --- | --- | --- | --- |
| `seedPhrase` | string | `milon-devnet-seed-v1` | 空 → 请求级 `seedPhrase` 兜底 |
| `accounts.count` | int | 8 | 1..200 |
| `accounts.curves` | string[] | `["fndsa512"]` | 非空、无重复；**仅 fndsa512（抗量子）**——2026-11-26 起 secp256k1/ed25519 在校验层直接拒绝（链端 owner/signer 已 PQ 化，经典曲线账户不可用） |
| `accounts.faucet` | bool | true | faucet=true 时 balanceTiers 须至少一档 |
| `accounts.balanceTiers` | string[] | `["one"]` | 取值 `one`(1) / `hundred`(100) / `thousand`(1000) / `ten_k`(10000)，无重复；2026-11-25 水龙头降为单次 1 MIL，one 为唯一零充值可达成档，补差不足时警告跳过不中止 |
| `accounts.did` | bool | true | 建 DID 需账户有 gas（开 faucet 或选档位） |
| `accounts.vcCert` | bool | true | 隐含规则：vcCert ⇒ did（Normalize 自动置位） |
| `multisig.count` | int | 1 | 0..20 |
| `multisig.signers` | int | 5 | count>0 时 2..20，且 ≤ accounts.count（签名者从普通账号头部轮取） |
| `multisig.threshold` | int | 3 | count>0 时 1..signers |
| `multisig.faucet` | bool | true | — |
| `multisig.did` | bool | true | 须 multisig.faucet=true（多签账户自身付 gas） |
| `tokens.count` | int | 3 | 1..20 |
| `tokens.decimals` | uint8[] | `[0,6,9]` | 非空、无重复、每个 0..9；POST 请求侧接受数组，GET 响应为 base64 字符串（Go `[]uint8` 经 `encoding/json` 线上序列化为 base64，前端 `seedDecimalsToArr` 已兼容） |
| `tokens.complianceCount` | int | 1 | 0..tokens.count；>0 时须 accounts.vcCert=true 且 accounts.count≥3 |
| `tokens.freezeDemo` | bool | true | — |
| `sft.count` | int | 2 | 0..10 |
| `sft.slotsPerSft` | int | 2 | count>0 时 1..20 |
| `sft.tokensPerSlot` | int | 3 | count>0 时 1..100 |
| `sft.scenarios` | string[] | 五场景全选 | count>0 时非空、无重复（键见 71） |
| `sft.postOps` | bool | true | — |
| `vesting.plans` | int | 0 | 0..20；**0 = 整块关闭**（默认，三模板均关） |
| `vesting.recipients` | int | 2 | plans>0 时 1..20 |
| `vesting.names` | string[] | `[]` | 可选名单（账号名）；非空时按名单取人并循环复用（recipients 失效）；random=true 时被 Normalize 清空 |
| `vesting.random` | bool | false | 随机构造：挑人+金额/周期走服务端安全范围（splitmix64 PRNG，同 seedPhrase+config 结果可复现）；true 时跳过下列参数范围校验 |
| `vesting.total` | uint64 | 1000000 | 每人总额，random 时忽略；须 ≥1 |
| `vesting.initial` | uint64 | 100000 | 首释量，须 0..total（链端 537） |
| `vesting.cliffSeconds` | uint64 | 60 | 首释等待（cliff），≥0 |
| `vesting.periodSeconds` | uint64 | 60 | 每期秒数，须 ≥1（537） |
| `vesting.periods` | uint64 | 10 | 期数，须 ≥1（537）；每期释放 floor((total−initial)/periods) 须 ≥1，不满足报 `vesting.release` |
| `vesting.startDelaySeconds` | uint64 | 120 | start = 执行时 now+延迟；须 ≥1（start 在过去报 537） |
| `vesting.claim` | bool | false | postOps：计划建成后各领款人自签 `ClaimVesting` 领一次；无可领（541，cliff 未到）不落盘、续跑重试 |

> **分配计划挂载约束（2026-11-20 链上实测）**：`vesting_id` 只由 token 派生——**同代币第二笔 CreateVesting 恒报 539**（start/recipients/name 均不参与派生，官方文档描述过时）。故每计划绑定独立代币：优先复用 `tokens` 模块建的非合规代币，池不足自动补建 `VT01..`（tokens 模块统一创建+mint，admin 持有作托管出资）；`plans` 上限受可用代币数约束（超出自建）。创建时 creator 须持有 Σ(每人 total) 进托管（不足由执行器自动补铸）。

> merge 场景配 `tokensPerSlot<2` 时 summary 附加 warning「该 slot 将只分发不合并」。

#### 规格偏差的最终语义

1. **密钥曲线仅 `secp256k1` / `ed25519`**：链端合法三选一中的 `fndsa512` 在播种器配置校验中**直接拒绝**（错误文案：`播种器确定性派生不支持 fndsa512(Go SDK 无法从种子派生公钥)——请用 secp256k1/ed25519,fndsa512 账号请走配置账户路径`）——Go SDK 无法从种子确定性派生 fndsa512 公钥，该曲线账户请走 `X-Milon-Accounts` 配置账户路径。
2. **控制台启动确认阈值**：前端 `txEstimate > 100` 时弹 `window.confirm`（极简/标准模板预估约 19/87 笔不弹，全量约 136 笔弹）；REST 直调不做确认拦截。

#### 旧接口兼容：GET /api/tool/seed/plan?scale=

- **方法**: `GET`　**路径**: `/api/tool/seed/plan?scale=full|small&seedPhrase=`
- v1 口径的计划预览，**兼容保留一个小版本**；映射：`full`→full 模板、`small`→minimal 模板（scale 取值仅此二，其他返回 400）。响应为单个 plan 对象（`scale` 字段回显原值 full/small，其余结构与 v2 plan 相同）。新集成请改用 `POST /api/tool/seed/plan`。

> v1 Python CLI（`tools/seeder/seed.py`）自 2026-10-19 起标注 DEPRECATED，不再维护，仅作历史参考。

---

## 十五、账号本（自定义测试账号）

用户自有的密钥库（如历史脚本产出的 `sft_1000_testdata.json` 那批账户），与播种派生账号并列在控制台「测试数据」页总览展示、复制使用。存储 `data/custom_accounts.json`（已 gitignore）；私钥为用户主动录入（与 `X-Milon-Accounts` 头 / `MILON_ACCOUNTS` 环境变量同性质），本组端点回显含私钥供复制；播种器与 `accounts-config` 的「永不返回私钥」不变量不受影响。条目以 `name` 为 ID，同名 upsert 覆盖；仅给私钥的条目按 `keyType`（缺省 secp256k1）走 SDK 派生补地址（与 `SeedEnsureAccount` 同口径；fndsa512 无法从种子派生，须自带 publicKey/address，导入时按原样保留）。

#### 76. GET / POST / DELETE /api/tool/account-book

| 方法 | 说明 |
| --- | --- |
| `GET` | 全量条目（按落盘顺序）；空库返回 `[]` |
| `POST` | 批量/单条 upsert（name 为 ID，同名覆盖），返回全量。body 四种形态：平铺数组 / `{accounts:[…]}` / `{owner,users,newUsers}`（sft_1000_testdata.json 三段式可直接粘）/ 单对象 |
| `DELETE /:name` | 删除单条，返回剩余全量；不存在返回 404 |

条目字段：`{name(必填), address?, privateKey?, publicKey?, keyType?(缺省 secp256k1), note?}`。校验：name 缺失、私钥与地址均缺、私钥无法解析 → 400（错误信息带条目名）。fndsa512 条目公钥无法从私钥派生——自带 `publicKey+address` 直接收录；仅给私钥则 400 提示须带公钥/地址。控制台「账号本」页提供表单逐条录入（含公钥输入框，fndsa512 必填；曲线缺省 fndsa512，私钥形状自动启发）与「从账户管理导入」勾选,粘贴 JSON 通道保留。

```bash
# 导入 sft_1000_testdata.json 三段式(owner/users/newUsers 一次进)
curl -X POST http://localhost:8080/api/tool/account-book -H 'Content-Type: application/json' \
  -d @sft_1000_testdata.json

# 仅私钥条目:服务端自动补地址
curl -X POST http://localhost:8080/api/tool/account-book -H 'Content-Type: application/json' \
  -d '[{"name":"u1","privateKey":"<hex私钥>"}]'

curl http://localhost:8080/api/tool/account-book
curl -X DELETE http://localhost:8080/api/tool/account-book/u1
```

#### 76a. GET /api/tool/vc-by-account

查某地址持有（已披露）的证书摘要（控制台总览/账号本账户行「证书」展开的后端）。走 `identity.DisclosedVcs(subject, 0, 100)` 视图。

| 参数 | 必填 | 说明 |
| --- | --- | --- |
| `address` | 是 | base58 地址，非法返回 400 |

响应 `data`：`{address, held: [{schema, issuer, credentialHash(32B hex), validUntilMs?, status(Active/Revoked/Frozen), isValid}]}`。**发布方视角链端无按 issuer 枚举视图**——前端对各账户 held 结果聚合 `issuer==该地址` 得出；未披露上链的证书无法枚举（链端硬限制）。

```bash
curl 'http://localhost:8080/api/tool/vc-by-account?address=3uo5PfaRw8oMD8sZP6CC9j9E1Nzn'
```

> 播种器曲线（2026-11-26 起只产出抗量子）：默认/模板/全部角色（admin/users/issuers/multisig/token/sft）统一 **fndsa512 抗量子**确定性派生——`privkey = fndsa.KeyGen(seed=sha256(短语:角色:名))`（KeyGen 从 rng 恰读 32 字节种子且对种子确定性），同短语同配置可复现同一密钥组。`accounts.curves` 已**不再接受 secp256k1/ed25519**（链端 69 PqSignatureRequired / 273 InvalidPublicKey，经典曲线账户在链上不可用），传了直接 400 字段级报错。fndsa512 私钥 1281 字节 hex，断点状态与 dataset 中私钥回显变长属预期。

#### 77. POST /api/tool/vc-issue

给派生账户发证书（控制台「测试数据」页账户卡行操作「发证书」的后端）。复用播种器 vc 模块的幂等七步链（双方领水 → 签发方 Organization DID + schema 注册 → 目标方 Personal DID（需要时自动建）→ 链下签发 → 逐张披露 → 回读验证），与播种器共用 `IssueVcToAccount`。幂等：重复发同一 schema 自动跳过（already）。

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `preset` | string | 否 | 动作预设键（`minimal`/`standard`/`full`）；缺省回落 `standard` |
| `actions` | array | 否 | 动作清单，决定派生命名空间（需含 `vc.issue` 才有签发方） |
| `seedPhrase` | string | 否 | 种子短语，缺省 `milon-devnet-seed-v1` |
| `issuerName` | string | 是 | 签发方账户名，须为 role=issuer（未启用 `vc.issue` 时无签发方）。固定用 `kycorg` |
| `subjectName` | string | 条件 | 目标账户名（派生账户路径）。与 `subjectAddress` 二选一 |
| `subjectAddress` | string | 条件 | **任意地址**（base58）。与 `subjectName` 二选一；同时传时以 `subjectAddress` 为准 |
| `subjectPrivateKey` | string | 条件 | 外部地址私钥（hex/base58）。**非 `onlySign` 时必填**——链端要求披露由 subject 本人签名 |
| `subjectCurve` | string | 否 | `secp256k1`/`ed25519`/`fndsa512`，缺省 `ed25519` |
| `subjectPublicKey` | string | 条件 | 仅 `fndsa512` 必填（Go SDK 无法从私钥反推公钥） |
| `onlySign` | bool | 否 | `true` = 只签发不上链，返回可交给对方自行披露的 VC 文档；不需要 `subjectPrivateKey`，不依赖网络 |
| `schemaPrefix` | string | 是 | 如 `SeedKyc` → 签发 SeedKyc1..count |
| `count` | int | 否 | 1..10，缺省 1 |

响应 `data`：`{issuer: {name, address}, subject: {name, address}, schemaPrefix, credentials: [{schema, onChain, valid}]}`。`valid=false` 是冻结/撤销的正常生命周期状态，不算失败。校验失败（未知账户名/越界 count/空 schemaPrefix）返回 400；链端失败返回 500。**响应不含私钥**——派生路径双方私钥由 seedPhrase 按 `sha256(短语:角色:名)` 派生；外部路径的私钥只在本次请求内使用，不落盘、不回显。

**给任意地址发证（两种模式）**

```bash
# 模式 A：全自动（需带 subject 私钥，服务端代做披露上链）
curl -X POST http://localhost:8080/api/tool/vc-issue -H 'Content-Type: application/json' \
  -d '{"issuerName":"kycorg","subjectAddress":"<目标地址 base58>",
       "subjectPrivateKey":"<目标地址私钥 hex>","subjectCurve":"ed25519",
       "schemaPrefix":"SeedKyc","count":1}'

# 模式 B：只签发不上链（不需要 subject 私钥；返回 milon-vc-disclosure 文档，对方自行披露）
curl -X POST http://localhost:8080/api/tool/vc-issue -H 'Content-Type: application/json' \
  -d '{"issuerName":"kycorg","subjectAddress":"<目标地址 base58>",
       "schemaPrefix":"SeedKyc","count":1,"onlySign":true}'
```

模式 B 响应 `data` 额外含 `onlySign: true` 与 `documents: [{format, version, schema, credentialJson, disclosure: {app, method, args}}]`；`args` 可直接作为 `identity.DiscloseVcAttestation` 的参数由目标地址签名提交。地址与私钥不匹配返回 400。

```bash
curl -X POST http://localhost:8080/api/tool/vc-issue -H 'Content-Type: application/json' \
  -d '{"issuerName":"kycorg","subjectName":"test02","schemaPrefix":"SeedKyc","count":1}'
```

#### 78. 测试数据 v3：数据集 / 执行记录 / 覆盖矩阵

2026-12-03 重构。核心变化：**数据集命名空间改由 seed 短语唯一决定**（`datasetId = sha256("dataset\0"+phrase)[:16]`），不再用动作清单哈希——否则改任一参数就换命名空间，旧数据变孤儿。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/tool/seed/runs?limit=20` | 执行记录列表（落盘 `data/seed_jobs/`，保留 7 天） |
| GET | `/api/tool/seed/dataset` | 数据集总览，含**结构化实体视图** `entities` |
| DELETE | `/api/tool/seed/dataset/:id` | 删除本地数据集记录（链上不动） |
| DELETE | `/api/tool/seed/dataset/:id/stage/:stage` | 重置单个动作的幂等记录 |
| GET | `/api/tool/seed/coverage` | 合约方法覆盖矩阵（363 方法 × 已覆盖/待建设） |

**数据集总览响应**

```json
{
  "datasets": [{
    "datasetId": "163f02ba024c32d2",
    "seedPhrase": "milon-devnet-seed-v1",
    "legacy": false,
    "entities": {
      "accounts":   [{"name": "test01", "status": "ok", "did": "ok"}],
      "multisig":   [{"name": "ms01", "status": "ok", "address": "2EaVXv...", "threshold": 3, "signers": 5}],
      "tokens":     [{"symbol": "ST01", "address": "49F6zi...", "decimals": 6, "name": "..."}],
      "sfts":       [{"key": "set01", "address": "4Wa7DE...", "slots": [{"slotId": 5, "transferable": true, "tokenIds": [13,14,15], "scenario": "transferable", "index": 1}]}],
      "vestings":   [{"key": "vp01", "status": "ok"}],
      "credentials":[{"target": "test01", "status": "ok"}],
      "compliance": [{"symbol": "SCUSD", "address": "5DhThC...", "status": "ok"}]
    },
    "modules": {"actions": {"tok.create:ST01": {...}}},
    "stageCount": 42
  }]
}
```

`entities` 由 `actions` 模块的 stage 键派生（`handler/seed_dataset_view.go`，纯函数）。前端不再自己解析 stage 键——那是 v2 总览长期失效的根因。`legacy: true` 表示登记表 `data/seed_datasets.json` 里查不到该 id（口径变更前的旧数据），只读展示。

**实体字段口径**（2026-12-09 补全，供测试数据页总览使用）：

| 实体 | 字段 | 来源 stage | 说明 |
| --- | --- | --- | --- |
| `accounts[]` | `name` / `status` / `did` | `acct.faucet:<name>`、`acct.did:<name>` | 名单 = 领水 ∪ 建 DID，按名字升序；`status` 是领水状态，`did` 是建 DID 状态（`skipped` 多为「DID already exists」）。没跑过对应动作时该键存在、值为 `null` |
| `multisig[]` | `name` / `status` / `address` / `threshold` / `signers` | `ms.create:<name>` | `signers` 是签者人数 |
| `compliance[]` | `symbol` / `address` / `status` | `cmp.create_token:<symbol>` | 该动作**幂等命中**时落盘的载荷不带 `symbol`/`address`，`symbol` 回落为 target，`address` 为 `null` |
| `credentials[]` | `target` / `status` | `vc.issue:<账户名>` | 一条 = 给某账户签发一次（可含多张） |

**执行记录**：job 快照落盘 `data/seed_jobs/<jobId>.json`，进程重启后 `/status/:id` 与 `/runs` 仍可查。启动时清理 `finishedAt` 早于 7 天的记录；运行中的不删。

**覆盖矩阵响应**

```json
{
  "total": 363, "covered": 45,
  "apps": [{
    "app": "sftoken", "appId": 5, "total": 46, "covered": 11,
    "methods": [
      {"name": "Split", "kind": "entry", "covered": false, "actions": []},
      {"name": "CreateSft", "kind": "entry", "covered": true, "actions": ["sft.create"]}
    ]
  }]
}
```

未覆盖方法置顶，同组内 entry 先于 view。映射表 `seedCoverageMap` 只登记真实调用的方法，单元测试校验动作名存在与格式。

**单实体生成**（不需要新 API，用动作子集即可）

```bash
# 只造一个 SFT 集合(自动补 acct.faucet 前置)
curl -X POST http://localhost:8080/api/tool/seed -H 'Content-Type: application/json' -d '{
  "seedPhrase": "milon-devnet-seed-v1",
  "actions": [{"id":"sft.create","enabled":true,"params":{"count":1}}],
  "runOptions": {"onError":"continue"}
}'

# 在已有 SFT 上加一个槽位(targets 收窄到具体实体)
curl -X POST http://localhost:8080/api/tool/seed -H 'Content-Type: application/json' -d '{
  "seedPhrase": "milon-devnet-seed-v1",
  "actions": [
    {"id":"sft.create","enabled":true,"params":{"count":2}},
    {"id":"sft.slot","enabled":true,"targets":["set02"],
     "params":{"slotsPerSft":1,"tokensPerSlot":3,"scenarios":["transferable"]}}
  ],
  "runOptions": {"onError":"continue"}
}'
```

**targets 语义**：元素既可以是目标域域名（`sfts` / `tokens` / `vestings` / `compliance` / `credentials` / `txs` / `admin` / `issuers` / `users` / `multisig`，表示全部同类目标），也可以是计划内实体 key（`set02`、`set02|transferable`、`vp01`、`ST01`、`test01`），表示只对那一个执行。具体 key 必须存在于计划（由上游动作的 `count` 决定），否则 400「计划内不存在该实体」。域名与具体 key 混写时取并集。

**删除语义**：`DELETE /dataset/:id` 只清 `data/seed_state.json` 里该前缀的键，链上资产一律不动，响应带 `note: "仅删除本地记录，链上数据保持不变"`。任务运行中返回 409。

---

## MCP 端点（/mcp）

除 REST API 外，服务在同一端口内置 MCP（Model Context Protocol）端点，共 **59 个 MCP 工具**（50 个 REST 能力映射 + 9 个「链上浏览」scan 索引只读工具），供 ZCode、Claude 等 AI 编程代理直接调用。

- **端点**: `http://127.0.0.1:8080/mcp`（端口随 `SERVER_PORT`）
- **传输**: Streamable HTTP（`POST /mcp`，JSON-RPC），stateless 无会话状态，JSON 响应模式
- **启用**: 无需额外配置，随服务自动可用
- **鉴权**: 默认不鉴权；设置环境变量 `MCP_AUTH_TOKEN` 后要求 `Authorization: Bearer <token>`，不匹配返回 401
- **行为**: 工具与 REST 端点一一对应，参数经校验后回环调用同进程 REST handler，响应 JSON 原样作为工具结果返回；REST 非 2xx 时工具结果标记 `isError=true` 并保留错误 JSON 原文
- **超时**: 回环请求超时 300s（2026-10 由 120s 提升，覆盖 sft_flow 最多 20 笔分发的同步等待）；`bulk_transfer` 为异步 jobId 轮询不受影响；超时错误与后端不可达分开措辞
- **排除**: `mock`（前端调试辅助）与 `health` / `chain-head`（运维探活）4 个端点不映射
- **工具清单**: `GET /api/mcp/tools` 返回全部工具的名称/描述/分组/REST 映射（与注册表同源），供程序化发现与前端展示
- **网络选择**: 请求携带 X-Milon-Network 头即按该网络执行全部工具回环（缺省走服务端默认网络），与 REST 同构
- **链上浏览（explorer_\* 9 个，2026-12）**: 直连 scan 索引服务（缺省 `https://scan.milonlabs.com/scan-api`，可用环境变量 `MILON_SCAN_API_BASE` 覆盖），只读零副作用；回包同样是统一信封（`data` 为 scan 原始 JSON 字节透传），scan 业务错误（`code != 0`）与传输失败返回 `success=false` + `isError=true`，传输错误/5xx 自动重试 1 次

### AI 易用性约定（2026-10）

为让 AI 宿主可靠调用，MCP 工具 schema 与 REST 契约做了如下对齐，调用侧按此约定即可：

1. **签名自动派生**：`contract_write` / `contract_write_safe` 只传 `payerPrivateKey` 即可——`payerAddress` 与 `signatureMode`（含公钥）由服务端按 `keyType`（缺省 secp256k1）自动派生；`contract_simulate` 无私钥，传 `payerAddress` 即可（账户已上链且唯一签名者时签名模式自动缺省）。`faucet_claim` 与 `signers[]` 免传 `signatureMode`。
2. **类型保真**：`timeoutSecs` 是数字、`wait`/`remote` 是布尔——按 schema 类型传，不要包字符串。
3. **paymentMode 单壳覆盖（2026-10 瘦身）**：双账户、owner、多签、赞助等全部场景都由 `contract_write` / `contract_write_safe` 显式传 `paymentMode` 覆盖——`unified_dual_sign`（双签：payer\* + ixAddress/ixPrivateKey）、`split`（owner 模式）、`multi_signer`、`sponsored`；不再单独开 multi-agent / multisig 的 MCP 壳。旧名对应 REST 端点仍保留（`POST /api/write/multi-agent` 隐含 unified_dual_sign、`POST /api/write/multisig` 隐含 split，可免传 paymentMode），供直连 REST 的调用方使用。
4. **signatureMode 形态**：必须是对象 `{"type":"pubkey","publicKey":"..."}`（REST 侧兼容字符串化与 type 缺省，但 MCP schema 按对象传）；`publicKey` 缺省时服务端自动派生（fndsa512 必须显式传）。
5. **报错自纠**：签名模式解析失败、multisig 索引越界、pubkey 模式被拒（285）等错误的报文都附正确形态示例或签名者列表，按示例重试即可；链上错误码用 `error_lookup` 工具翻译；水龙头冷却/余额不足的错误消息已内联下一步动作提示。
6. **提速约定（2026-10）**：缺参会一次性全部列出（带类型与已提供参数），一轮修对；`idl_methods` 每方法带 `exampleArgs` 调用模板；`idl_metadata` 传 `apps=token` 只取所需 app（全量约 200KB）；写交易传 `wait: true`（可配 `waitTimeoutSecs`，缺省 60s）同请求等确认，响应带 `confirmed`/`waitError`，省一次 `tx_track`。
7. **地址即引用（2026-10-14）**：客户端在 mcpServers 的 milon.headers 配 `X-Milon-Accounts`（base64(JSON 数组)，fndsa512 须带 publicKey，详见「操作账户与地址即引用」）后，全部写工具的私钥参数都可缺省——只传对应地址（如 `contract_write` 的 `payerAddress`、`transfer_mil` 的 `fromAddress`）即自动引用配置账户签名；显式私钥优先；`account_config_list` 可脱敏核对已配置账户。

### 客户端配置

ZCode / Claude 通用片段：

```json
{
  "mcpServers": {
    "milon": { "url": "http://127.0.0.1:8080/mcp" }
  }
}
```

设置 `MCP_AUTH_TOKEN` 时需携带 Bearer 头：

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

配置操作账户（地址即引用）：headers 加 `X-Milon-Accounts`（base64(JSON 数组)，完整契约见通用说明「操作账户与地址即引用」），配置后写工具只传地址即可：

```json
{
  "mcpServers": {
    "milon": {
      "url": "http://127.0.0.1:8080/mcp",
      "headers": { "X-Milon-Accounts": "<base64(JSON数组)>" }
    }
  }
}
```

> **日志风险**：`ENABLE_BODY_LOG=true` 时 `/mcp` 的工具入参会进入请求日志，且脱敏只覆盖裸 `privateKey` 等字段名——`payerPrivateKey` 等带前缀私钥参数会明文落日志，仅供 devNet 调试，生产勿开。`X-Milon-Accounts` 头本身不进任何日志（零持久化、逐请求过境）。

### 工具对照表（59 个：50 REST 映射 + 9 链上浏览）

#### 网络（3）

| 工具 | REST 端点 |
|---|---|
| `network_list` | GET /api/network/list |
| `network_current` | GET /api/network/current |
| `network_switch` | POST /api/network/switch |

#### 账户（5）

| 工具 | REST 端点 |
|---|---|
| `account_generate` | POST /api/accounts/generate |
| `account_info` | GET /api/accounts/{address} |
| `account_resources` | GET /api/accounts/{address}/resources |
| `account_summary` | GET /api/accounts/{address}/summary |
| `account_config_list` | GET /api/accounts-config（配置账户脱敏回显，永不回私钥） |

#### 交易查询（5）

| 工具 | REST 端点 |
|---|---|
| `tx_get` | GET /api/transactions/{hash} |
| `tx_parse` | GET /api/transactions/{hash}/parse |
| `tx_events` | GET /api/transactions/{hash}/events |
| `tx_wait` | GET /api/transactions/{hash}/wait |
| `tx_track` | GET /api/transactions/{hash}/track |

#### 原始交易（3）

| 工具 | REST 端点 |
|---|---|
| `tx_simulate_raw` | POST /api/transactions/simulate |
| `tx_submit_raw` | POST /api/transactions/submit |
| `tx_inspect_raw` | POST /api/transactions/inspect |

#### RPC 底层查询（4）

| 工具 | REST 端点 |
|---|---|
| `rpc_block` | GET /api/rpc/blocks/{height} |
| `rpc_resource` | GET /api/rpc/resources/{hash} |
| `rpc_access_value` | POST /api/rpc/access-value |
| `rpc_resource_path` | GET /api/rpc/resource-paths/{hash} |

#### 合约与 IDL 发现（10）

| 工具 | REST 端点 |
|---|---|
| `idl_metadata` | GET /api/idl/metadata（agent 的发现入口：app/方法/参数/返回/signer） |
| `idl_apps` | GET /api/idl/apps |
| `idl_methods` | GET /api/idl/apps/{appName}/methods |
| `contract_read` | POST /api/read |
| `contract_read_multi` | POST /api/read/multi |
| `contract_simulate` | POST /api/simulate |
| `contract_simulate_multi` | POST /api/simulate/multi |
| `contract_write` | POST /api/write（multi-agent / multisig 端点 2026-10 起不再单独开 MCP 壳，由 paymentMode 显式传参覆盖；两 REST 端点保留） |
| `contract_write_multi` | POST /api/write/multi |
| `contract_write_safe` | POST /api/write-safe |

#### 高层 flow 工具（6）

| 工具 | REST 端点 |
|---|---|
| `vc_flow` | POST /api/tool/vc-flow |
| `sft_flow` | POST /api/tool/sft-flow |
| `bulk_transfer` | POST /api/tool/bulk-transfer |
| `bulk_transfer_status` | GET /api/tool/bulk-transfer/{id} |
| `transfer_mil` | POST /api/tool/transfer-mil |
| `error_lookup` | GET /api/errors/{query} |

#### DID（12）

| 工具 | REST 端点 |
|---|---|
| `did_create` | POST /api/tool/did/create |
| `did_set_alias` | POST /api/tool/did/set-alias |
| `did_add_service` | POST /api/tool/did/add-service |
| `did_update_service` | POST /api/tool/did/update-service |
| `did_remove_service` | POST /api/tool/did/remove-service |
| `did_set_avatar_uri` | POST /api/tool/did/set-avatar-uri |
| `did_add_key` | POST /api/tool/did/add-key |
| `did_update_key` | POST /api/tool/did/update-key |
| `did_remove_key` | POST /api/tool/did/remove-key |
| `did_deactivate` | POST /api/tool/did/deactivate |
| `did_name_binding` | GET /api/tool/did/name-binding |
| `did_document` | GET /api/tool/did/{address}/document |

#### 保存的指令（6）

| 工具 | REST 端点 |
|---|---|
| `saved_instruction_create` | POST /api/saved-instructions |
| `saved_instruction_list` | GET /api/saved-instructions |
| `saved_instruction_get` | GET /api/saved-instructions/{id} |
| `saved_instruction_update` | PUT /api/saved-instructions/{id}（部分更新：只改传入字段） |
| `saved_instruction_delete` | DELETE /api/saved-instructions/{id} |
| `saved_instruction_execute` | POST /api/saved-instructions/{id}/execute |

> send 模式请求体除 `payerPrivateKey` / `ixPrivateKey` / `ownerPrivateKey` 外，还接受 `keyType` 与 `publicKey`（fndsa512 抗量子私钥无法从私钥派生公钥，可由执行方临时提供 `publicKey` 补齐 `signatureMode` 中缺失的公钥；已有有效公钥不覆盖）；保存指令的 `keyType` 字段随配置持久化（不含任何私钥）。

#### Faucet（2）

| 工具 | REST 端点 |
|---|---|
| `faucet_claim` | POST /api/faucet/claim |
| `faucet_balance` | GET /api/faucet/balance/{address} |

#### 密钥与签名工具（5）

| 工具 | REST 端点 |
|---|---|
| `util_derive_address` | POST /api/util/address/derive（32 字节私钥三曲线派生不同地址，地址派生必须走本口径） |
| `util_derive_public_key` | POST /api/util/key/derive-public |
| `util_sign` | POST /api/util/sign |
| `util_verify` | POST /api/util/verify |
| `vc_attestation` | POST /api/util/vc-attestation |

#### 视图查询（2）

| 工具 | REST 端点 |
|---|---|
| `view_single` | POST /api/view/single |
| `view_multi` | POST /api/view/multi |

#### 链上浏览（scan 索引只读，9）

数据源为 scan 索引服务（`MILON_SCAN_API_BASE` 可覆盖基址），不映射本服务 REST，全部只读+幂等（annotations `readOnlyHint=true`、`idempotentHint=true`）。

| 工具 | scan 端点（`/scan-api` 下） | 说明 |
|---|---|---|
| `explorer_overview` | `/index/home_overview` 等 | 统计总览：part=home（缺省）/tps/token/sft/tx/account/validator/did/tx_daily/token_daily/transfer_daily/sft_token_daily |
| `explorer_search` | `GET /index/search/{search}` | 全局搜索（地址/别名/代币/SFT/交易哈希/区块高度） |
| `explorer_block` | `GET /index/block/{block}` | 区块详情（交易数/成功失败/转账/gas + 区块头） |
| `explorer_account` | `GET /index/account/{account}` 及子列表 | 账户画像：view=info（缺省）/token_list/owned_token_list/holder_sft_list/owned_sft_list/token_allocation_list/tx_list/sft_holder_tokens |
| `explorer_token` | `GET /index/token_list` 等 | 代币浏览：view=list/info/holders/transfers/txs（传 token 缺省 info，不传缺省 list） |
| `explorer_sft` | `GET /index/sft_list`、`/class_list` 等 | SFT 浏览：view=list/info/classes/holders/holder_stats/activities/tokens/class_holders/class_tokens/token_holders/token_activities；`class` 入参传类别编号（转成查询参数 `class_id` 或路径 `/class/{class}`） |
| `explorer_validators` | `GET /index/validator/*` | 验证者：view=overview（缺省）/active/pending |
| `explorer_did` | `GET /index/did/*` | DID 概览（view=overview）与 VC 组织列表（view=vc_orgs） |
| `explorer_list` | `GET /index/tx_list` 等 | 全局列表：type=tx（缺省，可按 block_height）/onchain_accounts/mil_holders |

> SFT scan 接口已完成 `slot → class` 硬切换（不保留旧 URL/字段兼容）：路径为 `class_list`、`class/{class}/token_list`、`class/{class}/holder_list`；响应字段替换为 `class_count`（原 `slots`）、`class_id`（原 `slot_id`）、`total_class`（原 `total_slots`）、`class_expires_at_ms`（原 `slot_expires_at_ms`；2026-12-30 实测上游 `token_list` 返回 `class_expires_at_ms`，而 `class_list` 的到期字段为 `expires_at_ms`）、`rpc_sft_class_metadata`（原 `rpc_sft_slot_metadata`）；可转让标志读顶层 `transferable`；`class/{class}/holder_list` 持有人别名对象实测为 `holder_did`。仅 `/index/sft_list`（含详情）与 `/index/account/{account}/owned_sft_list` 的 `total_value` 改为 `total_supply`。原 `sft_slot_daily` 已硬切为 `sft_token_daily` → `/index/sft/token_amount_date_stats`（旧 part 报「未知 part」，体检探测目录同步改到新路径；旧 `new_slot_date_stats` 线上已 404）。2026-12-30 另对照线上 OpenAPI 与真实响应修正了既有字段偏差：SFT 元数据/版税/创建者/权限在 `sft_list` 中实际为 `sft_metadata` / `royalty` / `owner` + `owner_did` / `*_authority_did`（全局搜索、索引核对与体检目标自举也同步读 `sft_metadata`）；持有人别名统一为 `holder_did`，活动双方为 `from_did` / `to_did`；`class_list` 与 `token_list` 供应量字段为 `supply`（无 `total_value`），对应 Web 列展示「供应量」并读 `supply`。

#### 本地工具（1）

| 工具 | REST 端点 |
|---|---|
| `guide` | （本地，不触后端）快速手册：topic 六选一取整页（overview/chain/workflows/limits/performance/keys），q 可过滤行 |

---

## 错误码

| 错误码 | 常量名 | HTTP 状态码 | 说明 |
| --- | --- | --- | --- |
| `0` | - | 200 | 成功 |
| `400` | `ERR_INVALID_PARAMETER` | 400 | 请求参数错误（如必填字段缺失、格式不合法、body 解析失败） |
| `401` | `ERR_UNAUTHORIZED` | 403 | 未授权（如 `/api/util/sign` 未启用时调用） |
| `404` | `ERR_NOT_FOUND` | 404 | 资源不存在（如资源路径未找到） |
| `500` | `ERR_INTERNAL` | 500 | 服务器内部错误 |
| `5001` | `ERR_SDK_ERROR` | 500 | Milon SDK 调用错误（如链上请求失败、签名/派生失败） |
| `5002` | `ERR_NETWORK_ERROR` | 400 | 网络错误（如切换到不存在的网络） |
| `5003` | `ERR_TRANSACTION_FAILED` | 500 | 交易失败 |

> **说明**：业务错误码 `code` 与 HTTP 状态码通常对应（参数类错误返回 400，未授权返回 403，未找到返回 404，SDK/内部错误返回 500）。所有错误响应的 `success` 字段为 `false`，`message` 字段包含具体错误描述，`data` 字段可能携带额外错误详情。

---

## 端点总览

| 序号 | 方法 | 路径 | 说明 |
| --- | --- | --- | --- |
| 1 | GET | `/api/network/list` | 获取网络列表 |
| 2 | GET | `/api/network/current` | 获取当前网络 |
| 3 | POST | `/api/network/switch` | 切换网络 |
| 4 | GET | `/api/health` | 健康检查 |
| 5 | GET | `/api/chain-head` | 获取链头 |
| 6 | GET | `/api/version` | 版本指纹（开源地址 + commit + 二进制 SHA256，本地构建核验） |
| 6 | GET | `/api/accounts/:address` | 获取账户信息 |
| 7 | GET | `/api/accounts/:address/resources` | 获取账户资源列表 |
| 8 | POST | `/api/accounts/generate` | 生成账户 |
| 9 | GET | `/api/transactions/:hash` | 按哈希查询交易 |
| 10 | GET | `/api/transactions/:hash/parse` | 解析交易输出（IDL 解码） |
| 11 | GET | `/api/transactions/:hash/events` | 获取交易事件 |
| 12 | GET | `/api/transactions/:hash/wait` | 等待交易确认 |
| 13 | POST | `/api/transactions/simulate` | 模拟交易（底层） |
| 14 | POST | `/api/transactions/submit` | 提交交易（底层） |
| 15 | POST | `/api/transactions/inspect` | 检测交易 |
| 16 | POST | `/api/read` | 读取视图函数 |
| 17 | POST | `/api/read/multi` | 多指令视图查询 |
| 18 | POST | `/api/simulate` | 模拟合约调用 |
| 19 | POST | `/api/write` | 写入交易 |
| 20 | POST | `/api/write/multi-agent` | 多方签名写入 |
| 21 | POST | `/api/write/multisig` | 多签写入 |
| 22 | POST | `/api/simulate/multi` | 多指令模拟调用（打包） |
| 23 | POST | `/api/write/multi` | 多指令打包写入 |
| 24 | POST | `/api/view/single` | 底层单指令视图 |
| 25 | POST | `/api/view/multi` | 底层多指令视图 |
| 26 | GET | `/api/rpc/blocks/:height` | 获取区块 |
| 27 | GET | `/api/rpc/resources/:hash` | 获取资源 |
| 28 | POST | `/api/rpc/access-value` | 获取访问值 |
| 29 | GET | `/api/rpc/resource-paths/:hash` | 按哈希查询资源路径 |
| 30 | POST | `/api/faucet/claim` | 领水 |
| 31 | GET | `/api/faucet/balance/:address` | 查询 MIL 余额 |
| 32 | POST | `/api/util/address/derive` | 从公钥派生地址 |
| 33 | POST | `/api/util/key/derive-public` | 从私钥派生公钥 |
| 34 | POST | `/api/util/sign` | 签名消息 |
| 35 | POST | `/api/util/verify` | 验签 |
| 36 | POST | `/api/util/vc-attestation` | 生成 VC 凭证参数（DiscloseVcAttestation） |
| 37 | POST | `/api/util/mock/set` | 设置 Mock 返回内容，返回专属链接（测试用） |
| 38 | GET | `/api/util/mock/:id` | 按 ID 返回 Mock 内容（原样返回） |
| 39 | GET | `/api/idl/metadata` | 获取 IDL 元数据 |
| 40 | POST | `/api/tool/vc-flow` | VC 签发披露全流程（领水+DID+组织+凭证+披露，同步幂等） |
| 41 | POST | `/api/tool/sft-flow` | SFT 全流程（创建SFT+slot+分发+合并+转移，参数控制步骤） |
| 42 | POST | `/api/tool/did/create` | DID 一键创建（别名+服务+头像聚合，幂等补齐） |
| 43 | POST | `/api/tool/did/set-alias` | 设置/更换 DID 别名（suffix 可代填+撞名重试） |
| 44 | POST | `/api/tool/did/add-service` | 添加 DID 服务端点 |
| 45 | POST | `/api/tool/did/update-service` | 更新 DID 服务端点 |
| 46 | POST | `/api/tool/did/remove-service` | 移除 DID 服务端点 |
| 47 | POST | `/api/tool/did/set-avatar-uri` | 设置 DID 头像 URI |
| 48 | POST | `/api/tool/did/add-key` | 添加 DID 密钥 |
| 49 | POST | `/api/tool/did/update-key` | 更新 DID 密钥 |
| 50 | POST | `/api/tool/did/remove-key` | 移除 DID 密钥 |
| 51 | POST | `/api/tool/did/deactivate` | 停用 DID |
| 52 | GET | `/api/tool/did/:address/document` | 查询 DID 文档 |
| 53 | GET | `/api/tool/did/name-binding` | 按别名反查 DID 绑定 |
| 54 | GET | `/api/mcp/tools` | MCP 工具清单（与 /mcp 注册表同源） |
| 55 | GET | `/api/transactions/:hash/track` | 交易全链路追踪（存在+等待+事件聚合，终态 status） |
| 56 | GET | `/api/idl/apps` | IDL app 轻量清单（名称/简介/方法数） |
| 57 | GET | `/api/idl/apps/:appName/methods` | 单 app 全量方法明细 |
| 58 | POST | `/api/tool/transfer-mil` | MIL 转账快捷封装（内部派生地址+填固定参数） |
| 59 | GET | `/api/accounts/:address/summary` | 地址全景聚合（余额+冻结+冷却+DID） |
| 60 | POST | `/api/write-safe` | 安全版合约写（先模拟阻上链再真签提交） |
| 61 | GET | `/api/errors/:query` | 错误码翻译（API 码表+IDL 链上错误） |
| 62 | GET | `/api/accounts-config` | 客户端配置账户脱敏回显（MCP 工具 account_config_list 同源，永不回私钥） |
| 63 | POST | `/api/tool/seed/accounts` | 播种派生账户总表（不上链；不含私钥，前端本地 sha256 派生私钥列） |
| 64 | GET | `/api/tool/seed/dataset` | 播种断点状态只读视图（configHash 命名空间汇总） |
| 65 | GET | `/api/tool/account-book` | 账号本列表（自定义测试账号；用户主动录入的密钥库） |
| 66 | POST | `/api/tool/account-book` | 账号本批量/单条 upsert（name 为 ID；仅私钥条目自动补地址） |
| 67 | DELETE | `/api/tool/account-book/:name` | 账号本删除条目 |
| 68 | POST | `/api/tool/vc-issue` | 发证书：派生账户全自动 / 任意地址（自带私钥或 onlySign 只签发）；响应不含私钥 |
| 69 | GET | `/api/tool/seed/actions` | 播种动作目录（34 个可开关原子动作 + 参数 schema + 幂等码） |

**统计**：共 69 个端点，分布于 14 个功能组（网络管理 3、系统 4、账户 5、交易 8、合约 10、RPC 4、水龙头 2、工具 21、IDL 元数据 3、VC 全流程 1、SFT 全流程 1、DID 12、AI 辅助 8、账号本 3；另有播种器 7 端点与发证书 1 端点见第十四/十五章）。此外提供 Web 控制台（`GET /`）与静态资源（`GET /static/*`）。

#### 79. 链重置检测与自动生成

链上没有「创世完成」标志位，但**每次重建都会产生新的 `genesisHash`（block 0 哈希）**。拿它与本地记录的上一次值比对即可判定链是否被重置。创世时间取自 `block 0` 的 `timestamp`。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/chain-head` | 已新增 `genesisHash` 字段（老节点不提供时省略） |
| GET | `/api/tool/seed/chain-status` | 检测链状态：重置判定 + 创世时间 + 是否已造数 + 建议 |
| GET | `/api/tool/seed/chain-watch` | 后台轮询器最近一次结果 |
| POST | `/api/tool/seed/chain-reset` | 手动清空本地旧记录（不动链上） |
| GET | `/api/tool/seed/auto` | 读自动生成配置 |
| POST | `/api/tool/seed/auto` | 改自动生成配置 `{enabled, preset}` |

**`/chain-status` 响应**

```json
{
  "chainId": 10010,
  "blockHeight": 3162,
  "genesisHash": "cd283cb5...",
  "genesisTimeMs": 1796272202000,
  "genesisTimeIso": "2026-12-03T12:30:02+08:00",
  "lastSeenGenesisHash": "deadbeef...",
  "resetDetected": true,
  "firstSeenAt": 1796276052267,
  "hasSeedData": false,
  "clearedStages": 40,
  "autoEnabled": false,
  "autoPreset": "standard",
  "suggestion": "检测到链已重置(创世哈希变化),本地旧记录已清空;建议生成全套测试数据"
}
```

**重置时的自动清空**：`resetDetected=true` 时，服务端会清空 `data/seed_state.json`、`data/seed_datasets.json`、`data/seed_jobs/`——链上已不存在，留着是脏数据。**不清 `data/seed_chain_seen.json`**（否则每次轮询都当首次，永远检测不到重置）。

**自动生成**：`POST /api/tool/seed/auto {"enabled":true,"preset":"standard"}`。开关**默认关闭**（会消耗水龙头额度）。开启后，服务端每 10 分钟检测一次，发现新创世或本链无数据时自动按预设起一个全量任务；失败只记录，下周期重试。

**判定「已造数」**：先看本地 `seed_state.json` 是否有非空记录；没有则抽查默认短语派生的 admin 地址余额是否 > 0。

---

#### 80. 账号本按数据集快照

播种任务完成后，本次派生的**全部账户**（admin / issuer / users / multisig / 代币资源账户 / SFT 资源账户）会自动写入该数据集的账号本快照，含**地址、私钥、公钥**——切数据集即切账号本，旧链账号仍可查。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/tool/seed/account-snapshot?datasetId=xxx` | 取该数据集快照（含私钥）；不带参数时列出可用快照 |

存储：`data/account_book/<datasetId>.json`（已 gitignore）。同数据集重跑覆盖，不追加。删除数据集时快照一并清理。

**响应**

```json
{
  "datasetId": "cd4910f9ff04100a",
  "count": 5,
  "accounts": [
    {"name": "admin", "address": "46TJCbc5...", "privateKey": "...", "publicKey": "...", "keyType": "fndsa512", "note": "owner/admin"},
    {"name": "test01", "address": "4Ae6cMM4...", "privateKey": "...", "publicKey": "...", "keyType": "fndsa512", "note": "普通测试账号"}
  ],
  "note": "含真实私钥,仅本地开发环境使用"
}
```

私钥是 seedPhrase 确定性派生的结果，写盘供控制台复制使用——与账号本（`data/custom_accounts.json`）同一性质。前端账号本区域会跟随「总览」的数据集下拉自动切换。

---
