package mcpserver

import (
	"context"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// guide.go —— 「文档即工具」：一次调用返回指定主题的整页使用手册。
// 与其它工具不同，guide 不映射任何 REST 端点：内容是本地常量、零 IO 秒回
// （TestGuideToolCallLocal 用不可达后端证明这一点）。六个主题页各自独立成页，
// AI 按需取一页而不是把 340KB 文档常驻上下文——与 idl_apps→idl_methods 的
// 渐进披露同构。
//
// 内容事实源：各工具 schema 描述与 handler 校验（tools.go 的 jsonschema 注释）。
// 改链参数/限制时同步改对应页并递增 guideDocVersion。

// guideDocVersion 手册内容版本（内容变更时递增，每页首行携带）。
// 2026.10.14：新增「客户端配置账户（地址即引用）」——keys/workflows 页。
// 2026.11.25：水龙头单次降为 1 MIL；bulk_transfer 改按余额百分比归集（缺省 98%）。
// 2026.12.16：新增「链上浏览」scan 索引只读工具组（explorer_* 9 个）。
// 2026.12.17：新增「体检中心」路由工具 checkup + checkup 主题页。
const guideDocVersion = "2026.12.30"

// sourceRepoURL 本服务开源仓库地址（2026-10-13：告知 AI「不懂可看源码」）。
// 与 handler 包 buildRepoURL（/api/version 的 repoURL）同值同源——那边可被
// OPEN_SOURCE_REPO_URL 覆盖，这里作为写进文档文本的常量不跟随 env。
const sourceRepoURL = "https://github.com/xiaoqi1998/milon_console"

// guideArgs 是 guide 的输入。topic 必填六选一；q 可选关键词过滤。
type guideArgs struct {
	Topic string `json:"topic" jsonschema:"必填：七选一——overview 工具地图 / chain 链特性与 paymentMode 六模式 / workflows 典型调用流程 / limits 限制与不可逆清单 / performance 提速技巧 / keys 密钥曲线与 fndsa512 / checkup 体检中心；不确定先取 overview"`
	Q     string `json:"q,omitempty" jsonschema:"可选：关键词过滤（大小写不敏感），只返回包含该词的行；缺省返回整页"`
}

// guidePage 取主题页；q 非空时只保留命中行。未知 topic 返回 ok=false 且
// 附可用清单（错误路径即发现路径，与 idl_metadata 传未知名报可用 app 同构）。
func guidePage(topic, q string) (string, bool) {
	page, ok := guideTopics[strings.ToLower(strings.TrimSpace(topic))]
	if !ok {
		return "未知 topic「" + topic + "」。可用主题：overview / chain / workflows / limits / performance / keys / checkup（各主题说明见 guide 工具描述）", false
	}
	q = strings.TrimSpace(q)
	if q == "" {
		return page, true
	}
	needle := strings.ToLower(q)
	var kept []string
	for _, ln := range strings.Split(page, "\n") {
		if strings.Contains(strings.ToLower(ln), needle) {
			kept = append(kept, ln)
		}
	}
	if len(kept) == 0 {
		return "topic=" + topic + " 中无关键词「" + q + "」命中；换关键词或去掉 q 取整页", true
	}
	return strings.Join(kept, "\n"), true
}

// registerLocalTool 注册不经 REST 的本地工具：与 registerTool 同样进
// ToolInventory（Method=LOCAL / Path=(local)，满足清单五字段非空断言），
// 但回调直接返回 fn 结果，不构造回环请求。
func registerLocalTool[In any](srv *mcp.Server, name, desc string, fn func(args In) (text string, isErr bool)) {
	if !inventorySeen[name] {
		inventorySeen[name] = true
		inventory = append(inventory, ToolInfo{
			Name:        name,
			Description: desc,
			Group:       toolGroupOf(name),
			Method:      "LOCAL",
			Path:        "(local)",
		})
	}
	mcp.AddTool[In, any](srv, &mcp.Tool{
		Name:        name,
		Title:       toolTitleOf(name, desc),
		Description: desc,
		// 本地手册：LOCAL 方法 → 只读 + 幂等；返回 markdown 文本，不带
		// outputSchema / structuredContent（无 JSON 出参）。
		Annotations: toolAnnotationsFor(name, RESTMapping{Method: "LOCAL"}),
	},
		func(ctx context.Context, req *mcp.CallToolRequest, args In) (*mcp.CallToolResult, any, error) {
			text, isErr := fn(args)
			return &mcp.CallToolResult{
				IsError: isErr,
				Content: []mcp.Content{&mcp.TextContent{Text: text}},
			}, nil, nil
		})
}

// guideTopics 六个主题页。注意：内容在 Go 反引号原始字符串里，页内禁用反引号。
var guideTopics = map[string]string{

	"overview": `# Milon MCP 工具地图 (doc_version ` + guideDocVersion + `)

口诀：查合约先 idl_apps → idl_methods（带 method 只回单方法）；读状态 contract_read（批量
contract_read_multi）；写合约 contract_write（safe/wait 均缺省开：先模拟再上链 + 同请求等确认）；
转账 transfer_mil（自动等确认，一步到位）；整段流程直接用编排工具（sft_flow / vc_flow / bulk_transfer）。

## 账户与余额
account_generate 生成账户（缺省 fndsa512 抗量子，经典曲线须显式 keyType）· account_info / account_resources 单查 ·
account_summary 一站聚合（余额+冻结+faucet 冷却+DID，子项失败不整体失败）

## 转账
transfer_mil 一行转账（自动补全部固定参数）· bulk_transfer 批量生成+领水+按余额百分比归集
（异步 jobId，bulk_transfer_status 轮询；percent 缺省 98，留 2% gas）

## 交易查询与收尾
tx_get / tx_events / tx_parse 查询解析（view=summary 轻量投影，AI 收尾推荐）·
tx_wait 等确认 · tx_track 收尾一步到位（get+wait+events 聚合，同样支持 summary）

## 合约调用
idl_apps / idl_methods(带 method 单方法) / idl_metadata 元数据三级（先清单后明细）·
contract_read(_multi) 只读 · contract_simulate dry-run ·
contract_write（safe 缺省开）真实上链 · contract_multi 多指令原子（action=simulate/write）

## DID（5 个）
did_create 幂等创建（已有则补齐差异）· did_update 细粒度管理（action 八选一：别名/服务/头像/公钥）·
did_document 查文档 · did_name_binding 别名反查 · did_deactivate 不可逆停用

## VC / SFT / 编排
vc_flow 签发全流程（幂等可重跑）· vc_attestation 披露文档生成 ·
sft_flow SFT 全周期一次调用 · error_lookup 错误码翻译（API 层+全部 IDL app）

## 保存指令（重复操作复用）
saved_instruction_upsert 绑定/更新（id 不传=新建）→ saved_instruction_execute 反复执行（send 默认等确认）·
query（id 不传=清单）/ delete

## 密钥 / 网络 / 底层
util_derive_address（地址派生唯一正道）/ util_derive_public_key / util_sign / util_verify ·
network_list / network_current / network_switch ·
rpc_block / rpc_resource / rpc_resource_path / rpc_access_value ·
view_call（预构建 wire，mode=single/multi）· tx_raw（postcard 原始通道，action=simulate/submit/inspect）

## 链上浏览（scan 索引，只读 9 个 explorer_*）
explorer_overview 统计总览（part=home/tps/token/sft/tx/account/validator/did/*_daily）·
explorer_search 全局搜索 · explorer_block 区块详情 · explorer_list 全局列表（tx/onchain_accounts/mil_holders）·
explorer_account 账户画像（view=info/token_list/owned_token_list/holder_sft_list/owned_sft_list/token_allocation_list/tx_list/sft_holder_tokens）·
explorer_token 代币（view=list/info/holders/transfers/txs）·
explorer_sft SFT（view=list/info/classes/holders/holder_stats/activities/tokens/class_holders/class_tokens/token_holders/token_activities）·
explorer_validators 验证者（view=overview/active/pending）· explorer_did DID/VC 组织（view=overview/vc_orgs）
这批工具直连 scan 索引（MILON_SCAN_API_BASE 可覆盖基址），只读、零链上副作用

## 体检中心（1 个路由工具）
checkup 按 action 路由：run 触发体检（mode 缺省 readonly，layers 可选 L0–L5，写模式须显式 mode=write）·
status 查运行状态 · report 取完整报告（id 缺省取最新）· matrix 字段级对账矩阵与盲区声明 ·
acceptance 一键验收报告（datasetId 可选）· diff 任选两份快照对比 · cases 列出/运行场景用例 · trend 历史趋势；
六层：L0 环境 / L1 接口 / L2 三方对账 / L3 业务不变量 / L4 时间维回归 / L5 场景用例，结果保留 90 天

## 源代码
本服务完全开源：` + sourceRepoURL + `
手册或工具描述没讲清的（参数语义/链上行为/错误成因），可到该仓库读源码对照——
REST 端点在 handler/、MCP 壳与本手册在 mcpserver/、链 SDK 在 gosdk-develop/`,

	"chain": `# Milon 链特性 (doc_version ` + guideDocVersion + `)

## 基础
- 网络：devNet（走代理 https://dev-api.milonlabs.com/v1/rpc）+ dev-node1..dev-node4（直连节点，同链可互换）
  network_switch 改服务端默认；X-Milon-Network 请求头按请求覆盖
- chainId：10010（开发集群；vc_attestation 缺省值同此）
- 代币：MIL，6 位精度 → 1 MIL = 1,000,000 最小单位；所有 amount 参数一律最小单位
- 地址：base58，20 字节。派生必须用 util_derive_address 或 account_generate 的返回，勿本地计算
- 交易：postcard 格式；交易哈希 hex 或 base58 均可作为查询参数
- 密码曲线：fndsa512（缺省，抗量子；公钥 897 字节、完整私钥 1281 字节，公钥无法从私钥派生
  ——必须显式传，详见 keys 主题）/ secp256k1 / ed25519 / bls12381（后三者须显式 keyType）
- 同一 32 字节私钥在不同曲线下派生不同地址——address 永远以 account_generate 返回为准

## paymentMode 六模式（各模式字段组合的唯一权威来源=contract_write.paymentMode 描述）
- unified_payer_all：payerPrivateKey（payerAddress/signatureMode 可自动派生）——一个账户付 gas 并执行，最常用
- unified_dual_sign：另加 ixAddress/ixPrivateKey(/ixSignatureMode)——付 gas 与指令执行账户不同
- unified_payer_only_gas：payerPrivateKey + payerAddress + signatureMode——只代付 gas
- split：ownerPrivateKey(/ownerAddress)——owner 付 gas 并签指令
- multi_signer：signers[]（≥1 个且地址不重复，可加 gasPayer 独立代付）——多签者分别签名
- sponsored：payerAddress + signatureMode——赞助模式

## 账户模型
- 普通账户：一把私钥一个地址；链上可有签名者列表（multisig 模式按 index 签）
- SFT 资源账户：独立密钥对持有 SFT 合约资源；创建时 gas 由 owner 代付；
  每笔 Mint 产出独立 token_id，同 slot 可 merge/transfer
- DID 文档：keys / services / 头像 / 别名（「alias-数字」格式全局唯一）；
  key 与 service 的 id 由链上分配，从 did_document 取

## Gas 与确认
- faucet 领水有冷却（FaucetCooldownActive，冷却剩余见 account_summary）；批量归集按余额百分比转出（percent 缺省 98，留 2% gas）
- 写交易 MCP 侧 wait 缺省 true（同请求等确认，缺省 60s，waitTimeoutSecs 可调；REST 缺省 false 不变）；事后补查用 tx_track
- 服务端单次调用总超时 300s——超长任务用 bulk_transfer 异步或拆小步骤`,

	"workflows": `# 典型调用流程 (doc_version ` + guideDocVersion + `)

## 1. 普通转账
account_generate（或已有私钥）→ faucet_claim 领水 → transfer_mil(to, amount, privateKey[, keyType])——
自动等确认（confirmed=true 即到账，一步到位；ed25519 私钥必须显式 keyType）

## 2. 合约只读（查状态）
idl_apps 看清单 → idl_methods(appName, method=单方法) 拿参数名 → contract_read；
多条查询一次打包 contract_read_multi（省往返；缺省已逐条解码成可直接用的值）

## 3. 安全写合约（推荐默认，就是 contract_write 的缺省行为）
idl_methods(app, method=单方法) 拿参数 → contract_write：safe 缺省开（先 simulate，
失败返回 stage=simulate_failed 不上链）+ wait 缺省开（同请求等确认）；显式 safe:false 直接提交

## 4. 直接写（参数已确定，跳过模拟）
contract_write（paymentMode + 对应签名字段，safe:false）——wait 仍缺省开，同请求拿 confirmed

## 5. 多指令原子写
contract_multi(action=write)（instructions[] 打包单笔交易，要么全成要么全不入；action=simulate 干跑）

## 6. 双账户写（付 gas ≠ 执行）
contract_write，paymentMode=unified_dual_sign + payer* 字段 + ixAddress/ixPrivateKey

## 7. owner 付 gas / 多签
contract_write，paymentMode=split + owner* 字段；或 paymentMode=multi_signer + signers[]（可加 gasPayer）

## 8. SFT 全周期
sft_flow 一次调用：owner 领水 → 创建/复用 SFT（缺省生成新资源账户，私钥随响应返回）→
创建/复用 slot → 逐笔 Mint 分发（≤20 笔）→ 合并 → 转移 → 回读验证。
不传某步参数即跳过；注意分发/合并/转移是链上状态变更，重跑会重复生效

## 9. VC 签发
vc_flow 一次调用：双方领水 → 双方建 DID → issuer 注册组织 → 链下签发 N 张 → user 逐张披露上链 →
回读验证。每步幂等（已存在自动跳过），可直接重跑

## 10. 批量空投/归集
bulk_transfer(count, toAddress) 立即返回 jobId → bulk_transfer_status(id) 轮询进度与明细

## 11. 重复执行某调用
saved_instruction_upsert 绑定方法+账户+签名（id 不传=新建，传=更新）→
saved_instruction_execute(id, mode=send) 反复上链（send 默认等确认）

## 12. postcard 高级通道
tx_raw(action=inspect) 解析（不上链）→ tx_raw(action=simulate) 干跑 → tx_raw(action=submit) 提交；
view_call（mode=single/multi）走预构建 wire

## 13. DID 细粒度管理
did_create 建档（幂等，已有则补齐差异）→ did_update(action 八选一) 改别名/服务/头像/公钥 →
did_document 回读（service/key 的 id 从这里取，remove 系不可逆）

## 14. 配置账户（地址即引用）
mcp.json 的 milon.headers 配 X-Milon-Accounts（详见 keys 主题「客户端配置账户」）→
account_config_list 脱敏核对 → contract_write 等写工具只传地址免私钥`,

	"limits": `# 限制与不可逆清单 (doc_version ` + guideDocVersion + `)

## 体量与分页
- idl_metadata 全量约 340KB——必须 apps= 过滤或先走 idl_apps；未知名 400 报可用清单
- sft_flow distributions 单次最多 20 笔（每笔一笔链上交易）
- vc_flow credentialCount 缺省 5、上限 20；validUntilMs 须为未来值，0/null=永久
- bulk_transfer count 1..5000；concurrency 缺省 16、上限 128
- 服务端单次调用总超时 300s；tx_wait / tx_track 等待缺省 60s

## faucet
- 单次领 1 MIL（2026-11-25 起，原 10000）；有冷却（FaucetCooldownActive，剩余时间看 account_summary）
- 批量归集每账户按余额百分比转出（bulk_transfer percent 缺省 98，留 2% gas）

## 不可逆 / 不可覆盖
- did_deactivate 不可逆；停用后全部 identity 写操作被拒（错误 1026）
- did_remove_key 最后一把密钥被链端拒绝（错误 1042）
- saved_instruction_delete 不可恢复
- sft_flow 的分发/合并/转移重跑会重复生效（链上状态变更，无幂等）
- vc_flow / did_create 幂等可重跑（已存在自动跳过/补齐差异，不覆盖已有）

## 格式与长度
- DID 头像 URI 1-512 字节（错误 1045）；服务 label 与绝对 URI 必填（1047/1048）
- DID 别名「alias-数字」全局唯一，撞名自动换号重试（suffix 可显式指定）
- SFT name 1-128 字符、symbol 1-32 字符；DID key/service id 由链上分配（≤255）
- util_sign 需服务端开启 ENABLE_UTIL_SIGN，否则 403
- VC 凭证签名仅支持 Ed25519 / FN-DSA-512

## 错误排查
错误码一律 error_lookup（query=十进制码或名字子串），返回来源+说明+处置建议；
常见：520=VcRequired · 521=VcPolicyRequired · 1026=DID 已停用 · 1042=最后一柄密钥 · Cooldown=领水冷却`,

	"performance": `# 提速技巧 (doc_version ` + guideDocVersion + `)

## 少跑往返
- 批量读：contract_read_multi（IDL 方法级打包，缺省逐条解码；要原始字节传 view=raw）或 view_multi（预构建 wire 打包），别循环单发
- 聚合读：account_summary 一次顶四查（余额/冻结/冷却/DID）
- 元数据：先 idl_apps（轻清单）再 idl_methods(app, method=单方法)；单方法默认只回该方法，需 types/errors/constants 时加 include=，别拉 idl_metadata 全量

## 少等一轮
- contract_write / contract_multi / transfer_mil 的 wait 均缺省 true —— 同请求内
  等确认（缺省 60s，waitTimeoutSecs 可调），响应直接带 confirmed/waitError，省一次 tx_track
- 收尾只调一次 tx_track（get+wait+events 聚合；view=summary 更省），别三连发

## 少拼参数
- 转账用 transfer_mil（自动补 token 地址与签名模式、自动等确认），别手组 contract_write
- 重复操作 saved_instruction_create 绑一次，之后 execute 反复跑；改参 update 只动 args

## 少走弯路
- 写前先 contract_write_safe：simulate 失败不上链，白省一笔 gas 与一轮等待
- 整段流程直接编排：sft_flow / vc_flow 一次调用顶十几步（内部并行领水、幂等跳过）
- 批量场景 bulk_transfer 异步化，主线程不阻塞，jobId 轮询即可
- 拿不准用法先调 guide（本工具）取对应主题页；错误码一步 error_lookup，避免盲试

## 长任务
单次调用总超时 300s；超长任务拆小步骤或走 bulk_transfer 异步通道`,

	"keys": `# 密钥与曲线 (doc_version ` + guideDocVersion + `)

## 四曲线对照
- fndsa512（抗量子）：完整私钥 1281 字节、公钥 897 字节；公钥无法从私钥派生——
  必须显式传 publicKey（account_generate 的返回里有）；**account_generate 缺省曲线**
- secp256k1：32 字节私钥（hex/base58），须显式 keyType
- ed25519：32 字节私钥；VC 凭证签名支持
- bls12381：32 字节私钥；仅 util 层派生用

## 三条铁律
1. 地址派生只用 util_derive_address（或直接取 account_generate 返回），不要本地计算
2. 同一 32 字节私钥在 secp256k1/ed25519/fn-dsa-512 下派生出不同地址——
   传 address 时永远用生成时返回的那个，fndsa512 完整私钥不适用本规则
3. fndsa512 场景任何「自动派生公钥」都不成立：util_derive_public_key 不支持该曲线，
   transfer_mil / util_sign / did / vc 系列的 publicKey 字段此时必填

## signatureMode（签名模式对象）
- pubkey 模式：type=pubkey + publicKey；缺省时服务端有私钥就自动派生公钥模式
  （fndsa512 除外，必须显式传）
- multisig 模式：type=multisig + index（0 起对应链上 signers 列表顺序），
  显式传 index 时 publicKey 可省（链端按索引验签）
- keyType 参数只在「自动派生」路径用到；显式给了公钥就不用传

## VC 特例
凭证签名仅支持 Ed25519 / FN-DSA-512；issuer 为 fndsa512 时 issuerPublicKey 必填

## 客户端配置账户（地址即引用）
- mcp.json 的 milon.headers 加 X-Milon-Accounts：base64(JSON数组)，
  元素 {name?, address, privateKey, keyType?, publicKey?}；env MILON_ACCOUNTS（raw JSON）
  自托管兜底；header 优先；上限 64 条
- fndsa512（抗量子）必须带 publicKey（Go 无法从私钥派生；account_generate 的返回里有）；
  其他曲线可省，服务端派生并校验公钥↔地址、私钥↔公钥、地址唯一
- 坏配置所有请求 400，错误定位到 X-Milon-Accounts[i] / MILON_ACCOUNTS[i] 条目
- 写工具（contract_write 系/transfer_mil/faucet_claim/did/sft_flow/vc_flow/
  saved_instruction send 等）私钥缺省时按地址自动引用回填；显式私钥优先；
  未命中错误文案带配置账户 hint
- account_config_list 脱敏核对：只回 name/address/keyType/公钥指纹/source，永不回私钥
- 服务端零存储：账户随每个请求过境（日志不落），多用户共用一台服务也不会互串`,

	"checkup": `# 体检中心 checkup (doc_version ` + guideDocVersion + `)

## 工具入口
checkup 一个路由工具覆盖全部体检接口，action 八选一：
- run：触发一次体检（POST /api/checkup/run）；mode 缺省 readonly，写检查须显式 mode=write；
  layers 可选，缺省全部已注册层（L0–L5），例：{action:"run", mode:"readonly", layers:["L0","L1","L2"]}
- status：查运行状态/汇总，必填 id（runId）
- report：取完整报告，带 id 取指定运行，缺省取最新一次
- matrix：字段级对账矩阵 + 盲区声明
- acceptance：一键验收报告（复用 L2 对账 + L3 不变量 + L1 抽样），datasetId 可选（缺省取最新播种数据集）
- diff：任选两份快照对比，from/to 可选（都缺省取最新两份）
- cases：列出 data/checkup/cases 下的场景用例；带 id 则运行该条用例（mode 可选，写用例须 mode=write）
- trend：最近 30 次健康度趋势

## 六层体检
- L0 环境：配置/数据目录/网络/SDK 连接/时间偏差
- L1 接口：scan 索引探测表（抖动分类）+ 本地端点/MCP 冒烟
- L2 三方对账：链上 RPC vs scan 索引 vs 本地播种快照，逐字段比对，重读一次再判脏数据
- L3 业务不变量：代币守恒 / vesting oracle / SFT 聚合 / 合规一致性 / 事件状态 / 授权读取；写模式（幂等重放 / 负例 / 边界 simulate）仅在 mode=write 时执行，使用体检专用账户 data/checkup/accounts.json，不碰播种数据集
- L4 时间维回归：快照 diff、趋势、基线对比、覆盖漂移（相邻两轮覆盖收缩/pending 抬头/新增盲区）
- L5 场景用例：声明式 JSON 用例（setup/call/assert），内置 5 条模板，可增删改与单条运行

## 结果与保留
- 运行落盘 data/checkup/runs/<runId>.json，快照落盘 data/checkup/snapshots/
- 历史保留 3 个月（90 天），每次运行结束自动清理过期数据
- 定时体检可经 REST /api/checkup/schedule 配置（默认 30 分钟，只读 L0/L1/L2）
- 告警通道不做；本工具只负责发现问题、给出证据与回归对比`,
}
