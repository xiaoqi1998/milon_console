package mcpserver

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// 镜像 REST request struct 的输入类型（json tag 与 REST 逐字一致）。
// 无参数的工具统一用 emptyArgs。

// emptyArgs 对应无参数的 REST 调用。
type emptyArgs struct{}

// signatureModeSpec 类型化镜像 signatureMode 的 wire 格式（types/conversion.go
// ParseSignatureMode 支持的两种形态，JSON 序列化与原 any 完全等价）：
//   - {"type":"pubkey","publicKey":"base58_pk"}
//   - {"type":"multisig","index":N,"publicKey":"base58_pk"}
//
// 此前镜像为 any，schema 推断产出裸 true（无类型无描述），AI 宿主把 MCP schema
// 二次编译为模型函数格式时无法识别字段形态；结构体推断出显式 object schema。
// PublicKey/index 可缺省：handler 侧能拿到对应私钥时自动派生公钥（fndsa512
// 无从派生、须显式传）；multisig 显式传 index 时 publicKey 可省（链端按索引验签）。
type signatureModeSpec struct {
	Type      string `json:"type" jsonschema:"必填：pubkey（单公钥模式）/multisig（多签索引模式）"`
	PublicKey string `json:"publicKey,omitempty" jsonschema:"签名公钥（base58 或 hex）；缺省时服务端用对应私钥自动派生（fndsa512 必须显式传，account_generate 的返回里有）"`
	Index     *int   `json:"index,omitempty" jsonschema:"multisig 模式必填：签名人索引（0 起，对应链上 signers 列表顺序）"`
}

type networkSwitchArgs struct {
	Network string `json:"network" jsonschema:"目标网络名：devNet（走代理）或 dev-node1..dev-node4（直连节点）"`
}

type accountGenerateArgs struct {
	// keyType 可缺省（REST 侧 account_handler.go GenerateAccount 空值缺省
	// fndsa512 抗量子——2026-11-26 起；经典曲线须显式传），标 omitempty 使
	// MCP schema 不把它列入 required——Task 8 修复：此前缺 omitempty 导致
	// 客户端传 {} 被 schema 拒绝，与 REST 契约不一致。
	KeyType string `json:"keyType,omitempty" jsonschema:"可选：密钥曲线 fndsa512(缺省,抗量子)/secp256k1/ed25519/bls12381；经典曲线须显式指定"`
}

type addressArgs struct {
	Address string `json:"address" jsonschema:"账户地址（base58）"`
}

type faucetClaimArgs struct {
	// PrivateKey 放开必填（Task 5）：address 命中已配置操作账户时免私钥领水
	PrivateKey    string             `json:"privateKey,omitempty" jsonschema:"领款账户私钥（hex 或 base58；或地址为已配置操作账户时免传）"`
	Address       string             `json:"address" jsonschema:"领款账户地址"`
	SignatureMode *signatureModeSpec `json:"signatureMode,omitempty" jsonschema:"可选：领款签名模式；缺省时从 privateKey 自动派生公钥模式"`
	KeyType       string             `json:"keyType,omitempty" jsonschema:"可选：privateKey 的曲线 secp256k1(缺省)/ed25519/bls12381，仅在自动派生签名模式时使用"`
}

type txParseArgs struct {
	Hash   string `json:"hash" jsonschema:"交易哈希"`
	Remote bool   `json:"remote,omitempty" jsonschema:"可选：true 时附取各 inline 写入资源的链上现值与外部 blob 值"`
}

type txEventsArgs struct {
	Hash    string `json:"hash" jsonschema:"交易哈希"`
	TypeTag string `json:"typeTag,omitempty" jsonschema:"可选：按事件 typeTag 过滤（十进制整数）"`
}

type txWaitArgs struct {
	Hash        string `json:"hash" jsonschema:"交易哈希"`
	TimeoutSecs int    `json:"timeoutSecs,omitempty" jsonschema:"可选：等待超时秒数，缺省 60"`
	View        string `json:"view,omitempty" jsonschema:"可选：summary 只回状态/事件数/摘要（AI 推荐收尾用，省 token）；full=全量（缺省）"`
}

// txTrackArgs 镜像 TrackTransaction 的参数（hash 路径参数 + timeoutSecs/view query）。
type txTrackArgs struct {
	Hash        string `json:"hash" jsonschema:"必填：交易哈希（hex 或 base58）"`
	TimeoutSecs int    `json:"timeoutSecs,omitempty" jsonschema:"可选：等待确认超时秒数，缺省 60"`
	View        string `json:"view,omitempty" jsonschema:"可选：summary 只回状态/事件数/摘要（AI 推荐收尾用，省 token）；full=全量（缺省）"`
}

// txViewArgs 镜像 GetTransactionByHash 的参数（hash 路径 + view query）。
type txViewArgs struct {
	Hash string `json:"hash" jsonschema:"哈希（hex 或 base58）"`
	View string `json:"view,omitempty" jsonschema:"可选：summary 只回状态/事件数/摘要（AI 推荐收尾用，省 token）；full=全量（缺省）"`
}

// errorLookupArgs 镜像 Lookup 的路径参数。
type errorLookupArgs struct {
	Query string `json:"query" jsonschema:"必填：十进制错误码或名字子串（如 521 / Cooldown）"`
}

// accountSummaryArgs 镜像 Summary 的路径参数。
type accountSummaryArgs struct {
	Address string `json:"address" jsonschema:"必填：账户地址（base58）"`
}

// transferMilArgs 镜像 transferMilRequest（POST /api/tool/transfer-mil 纯 body）。
type transferMilArgs struct {
	To              string `json:"to" jsonschema:"必填：接收方地址（base58）"`
	Amount          uint64 `json:"amount" jsonschema:"必填：转账数量（最小单位，6 位精度下 1 MIL = 10^6）"`
	PrivateKey      string `json:"privateKey,omitempty" jsonschema:"与 fromAddress 二选一：转出方私钥（hex 或 base58）"`
	FromAddress     string `json:"fromAddress,omitempty" jsonschema:"可选：转出方地址（已配置操作账户时免传 privateKey）"`
	KeyType         string `json:"keyType,omitempty" jsonschema:"可选：私钥曲线 secp256k1(缺省)/ed25519/bls12381/fndsa512"`
	PublicKey       string `json:"publicKey,omitempty" jsonschema:"fndsa512 时必填（897 字节公钥，Go 无法从私钥派生；account_generate 的返回里有）"`
	Wait            bool   `json:"wait,omitempty" jsonschema:"可选：MCP 侧缺省 true（同请求等确认，响应带 confirmed——省一轮 tx_track）；不等待显式传 false"`
	WaitTimeoutSecs int    `json:"waitTimeoutSecs,omitempty" jsonschema:"可选：wait 等待超时秒数，缺省 60"`
}

// idlMetadataArgs 镜像 GetIDLMetadata 的 query 参数（apps 过滤，2026-10 AI 提速）。
type idlMetadataArgs struct {
	Apps string `json:"apps,omitempty" jsonschema:"可选：逗号分隔的 app 名（如 token,identity），只返回这些 app 的元数据——全量约 340KB 建议过滤；未知名会 400 报出可用清单"`
}

// idlMethodsArgs 镜像 AppMethods 的路径参数 + method/include query（2026-11 六刀刀3a）。
type idlMethodsArgs struct {
	AppName string `json:"appName" jsonschema:"必填：app 名（idl_apps 返回的 name，如 token）"`
	Method  string `json:"method,omitempty" jsonschema:"可选：只返回单个方法的明细（强烈建议传——省去全 app 几十个方法的返回量）；大小写宽容；未知名会 400 报出可用方法清单"`
	Include string `json:"include,omitempty" jsonschema:"可选：带 method 时默认只回 instructions；需辅助定义再点名 types/errors/constants（逗号分隔）"`
}

type hashArgs struct {
	Hash string `json:"hash" jsonschema:"哈希（hex 或 base58）"`
}

type heightArgs struct {
	Height string `json:"height" jsonschema:"区块高度（十进制）"`
}

type accessValueArgs struct {
	BlobHashes []string `json:"blobHashes" jsonschema:"blob 哈希列表"`
}

// ==================== Task 3：合约/视图/原始交易家族（13 个）====================
// 字段 json tag 逐字镜像 handler 侧 request struct（唯一事实源），注释标注来源行号。
// 注意：handler 侧的 json.RawMessage 字段（signatureMode 等）这里镜像为
// signatureModeSpec 结构体——any 会让 schema 推断产出裸 true（AI 宿主二次编译
// 无法识别），结构体的 wire 序列化与 RawMessage 完全等价（JSON 对象原样透传给
// REST handler），且 schema 是显式 object（见 signatureModeSpec 注释）。

// signerEntry 镜像 types.SignerEntry（types/request.go:17，multi_signer 模式的签名者）。
// address/signatureMode 保持 required（镜像 handler 的 binding:"required"）；
// privateKey 仅写交易需要（模拟走模拟签名），标 omitempty 允许省略。
type signerEntry struct {
	Address       string             `json:"address" jsonschema:"签名者地址"`
	PrivateKey    string             `json:"privateKey,omitempty" jsonschema:"签名者私钥（写交易必填；模拟走模拟签名可省）"`
	SignatureMode *signatureModeSpec `json:"signatureMode,omitempty" jsonschema:"签名者签名模式：{\"type\":\"pubkey\",\"publicKey\":\"...\"}；缺省时经典曲线(secp256k1/ed25519/bls12381)从 privateKey 派生，fndsa512 改为回查链上签名者公钥"`
	KeyType       string             `json:"keyType,omitempty" jsonschema:"可选：privateKey 的曲线 secp256k1(缺省)/ed25519/bls12381/fndsa512；fndsa512 无法从私钥派生公钥，缺 signatureMode 时回查链上"`
}

// contractReadArgs 镜像 readContractRequest（handler/contract.go:43，POST /api/read）。
type contractReadArgs struct {
	AppName      string         `json:"appName" jsonschema:"IDL 里的 app 名，先用 idl_metadata 查"`
	MethodName   string         `json:"methodName" jsonschema:"IDL 里的方法名"`
	Args         map[string]any `json:"args,omitempty" jsonschema:"方法参数对象（键名见 idl_metadata）"`
	PayerAddress string         `json:"payerAddress,omitempty" jsonschema:"可选：payer 地址（部分 entry 视图需要）"`
}

// readContractMultiItemArgs 镜像 readContractMultiItem（handler/contract.go:107）。
type readContractMultiItemArgs struct {
	AppName    string         `json:"appName" jsonschema:"IDL 里的 app 名"`
	MethodName string         `json:"methodName" jsonschema:"IDL 方法名，用 idl_methods 返回的 name（PascalCase，如 Transfer；小写也能自动解析）"`
	Args       map[string]any `json:"args,omitempty" jsonschema:"方法参数对象（键名见 idl_metadata）"`
}

// contractReadMultiArgs 镜像 readContractMultiRequest（handler/contract.go:103，POST /api/read/multi）。
type contractReadMultiArgs struct {
	Instructions []readContractMultiItemArgs `json:"instructions" jsonschema:"只读指令列表（多条打包，单条用 contract_read）"`
	View         string                      `json:"view,omitempty" jsonschema:"可选：decoded（缺省，按 IDL 逐条解码，AI 可直接用）/ raw（回裸 postcard hex，需自行解码时用）"`
}

// paymentMode 的字段描述分两级（2026-10 去重）：完整版（各模式字段组合）只在
// contractWriteArgs.PaymentMode 一处维护——TestSchemasHaveDescriptions 锁其
// 关键词；guide 的 chain 主题页为第二权威处。simulate/multi 等其余工具用短版
// （六个枚举名内联，选模式无需跳转；字段组合指向上述两处）。schema tag 内
// 禁用「WORD=」形态（go-sdk 解析为选项键直接 panic）。

// contractSimulateArgs 镜像 simulateContractRequest（handler/contract.go:165，POST /api/simulate）。
type contractSimulateArgs struct {
	AppName         string             `json:"appName" jsonschema:"IDL 里的 app 名，先用 idl_metadata 查"`
	MethodName      string             `json:"methodName" jsonschema:"IDL 方法名，用 idl_methods 返回的 name（PascalCase，如 Transfer；小写也能自动解析）"`
	Args            map[string]any     `json:"args,omitempty" jsonschema:"方法参数对象（键名见 idl_metadata）"`
	PaymentMode     string             `json:"paymentMode" jsonschema:"unified_payer_all / unified_dual_sign / unified_payer_only_gas / split / multi_signer / sponsored 六选一；各模式字段组合详见 contract_write.paymentMode 或 guide(chain)"`
	PayerAddress    string             `json:"payerAddress,omitempty" jsonschema:"payer 地址（模拟无私钥场景必填）"`
	SignatureMode   *signatureModeSpec `json:"signatureMode,omitempty" jsonschema:"payer 签名模式；缺省时：经典曲线从 payerPrivateKey 派生，fndsa512 回查链上签名者公钥；未上链且查不到则须显式传"`
	IxAddress       string             `json:"ixAddress,omitempty" jsonschema:"unified_dual_sign 专用：指令执行账户地址"`
	IxSignatureMode *signatureModeSpec `json:"ixSignatureMode,omitempty" jsonschema:"unified_dual_sign 专用：ix 账户签名模式，规则同 signatureMode"`
	OwnerAddress    string             `json:"ownerAddress,omitempty" jsonschema:"split 专用：owner 地址，缺省取 payerAddress"`
	Signers         []signerEntry      `json:"signers,omitempty" jsonschema:"multi_signer 专用：签名者列表"`
	GasPayer        *signerEntry       `json:"gasPayer,omitempty" jsonschema:"multi_signer 可选：独立 gas 代付账户"`
	KeyType         string             `json:"keyType,omitempty" jsonschema:"可选：各私钥的曲线 secp256k1(缺省)/ed25519/bls12381/fndsa512，用于派生地址/签名模式；fndsa512 无法派生公钥，缺 signatureMode 时回查链上"`
}

// multiInstructionItemArgs 镜像 multiInstructionItem（handler/contract.go:1125）。
type multiInstructionItemArgs struct {
	AppName    string         `json:"appName" jsonschema:"IDL 里的 app 名"`
	MethodName string         `json:"methodName" jsonschema:"IDL 方法名，用 idl_methods 返回的 name（PascalCase，如 Transfer；小写也能自动解析）"`
	Args       map[string]any `json:"args,omitempty" jsonschema:"方法参数对象（键名见 idl_metadata）"`
}

// contractMultiArgs 镜像 multiContractRequest（handler/contract.go:1132，
// POST /api/simulate/multi 与 /api/write/multi 共用）。
type contractMultiArgs struct {
	Instructions    []multiInstructionItemArgs `json:"instructions" jsonschema:"指令列表（多条打包单笔交易）"`
	PaymentMode     string                     `json:"paymentMode" jsonschema:"unified_payer_all / unified_dual_sign / unified_payer_only_gas / split / multi_signer / sponsored 六选一；各模式字段组合详见 contract_write.paymentMode 或 guide(chain)"`
	PayerPrivateKey string                     `json:"payerPrivateKey,omitempty" jsonschema:"payer 私钥（hex 或 base58；unified_* 模式必填）"`
	PayerAddress    string                     `json:"payerAddress,omitempty" jsonschema:"payer 地址；有 payerPrivateKey 时可缺省自动派生"`
	SignatureMode   *signatureModeSpec         `json:"signatureMode,omitempty" jsonschema:"规则同 contract_write.signatureMode：经典曲线有私钥则派生，fndsa512 回查链上"`
	IxAddress       string                     `json:"ixAddress,omitempty" jsonschema:"unified_dual_sign 专用：指令执行账户"`
	IxPrivateKey    string                     `json:"ixPrivateKey,omitempty" jsonschema:"unified_dual_sign 专用：指令执行账户私钥"`
	IxSignatureMode *signatureModeSpec         `json:"ixSignatureMode,omitempty" jsonschema:"unified_dual_sign 专用：ix 账户签名模式，规则同 signatureMode"`
	OwnerPrivateKey string                     `json:"ownerPrivateKey,omitempty" jsonschema:"split 专用：owner 私钥，缺省取 payerPrivateKey"`
	OwnerAddress    string                     `json:"ownerAddress,omitempty" jsonschema:"split 专用：owner 地址，缺省取 payerAddress"`
	Signers         []signerEntry              `json:"signers,omitempty" jsonschema:"multi_signer 专用：签名者列表（≥1 个，地址不可重复）"`
	GasPayer        *signerEntry               `json:"gasPayer,omitempty" jsonschema:"multi_signer 可选：独立 gas 代付账户"`
	Wait            *bool                      `json:"wait,omitempty" jsonschema:"可选：MCP 侧缺省 true（同请求等确认，响应带 confirmed——省一轮 tx_track）；不等待显式传 false"`
	WaitTimeoutSecs int                        `json:"waitTimeoutSecs,omitempty" jsonschema:"可选：wait 等待超时秒数，缺省 60"`
}

// contractWriteArgs 镜像 writeContractRequest（handler/contract.go:789，
// POST /api/write；/api/write-safe（WriteSafe）经 writeSafeArgs 别名共用）。
// paymentMode 描述为全量权威版（各模式字段组合），simulate/multi 等其余
// 工具的 paymentMode 描述指向本字段（见 contractSimulateArgs 上方说明）。
type contractWriteArgs struct {
	AppName         string             `json:"appName" jsonschema:"IDL 里的 app 名，先用 idl_metadata 查"`
	MethodName      string             `json:"methodName" jsonschema:"IDL 方法名，用 idl_methods 返回的 name（PascalCase，如 Transfer；小写也能自动解析）"`
	Args            map[string]any     `json:"args,omitempty" jsonschema:"方法参数对象（键名见 idl_metadata）"`
	PaymentMode     string             `json:"paymentMode" jsonschema:"unified_payer_all：payerPrivateKey（经典曲线可派生 payerAddress/signatureMode，fndsa512 回查链上）；unified_dual_sign：另加 ixAddress/ixPrivateKey(/ixSignatureMode)；unified_payer_only_gas：payerPrivateKey+payerAddress+signatureMode；split：ownerPrivateKey(/ownerAddress)；multi_signer：signers[]（可加 gasPayer）；sponsored：payerAddress+signatureMode"`
	PayerPrivateKey string             `json:"payerPrivateKey,omitempty" jsonschema:"payer 私钥（hex 或 base58；unified_* 模式必填）"`
	PayerAddress    string             `json:"payerAddress,omitempty" jsonschema:"payer 地址；有 payerPrivateKey 时可缺省自动派生"`
	SignatureMode   *signatureModeSpec `json:"signatureMode,omitempty" jsonschema:"缺省时：有 payerPrivateKey 且为经典曲线则派生公钥模式；fndsa512 回查链上签名者公钥；均不可得则须显式传"`
	IxAddress       string             `json:"ixAddress,omitempty" jsonschema:"unified_dual_sign 专用：指令执行账户"`
	IxPrivateKey    string             `json:"ixPrivateKey,omitempty" jsonschema:"unified_dual_sign 专用：指令执行账户私钥"`
	IxSignatureMode *signatureModeSpec `json:"ixSignatureMode,omitempty" jsonschema:"unified_dual_sign 专用：ix 账户签名模式，规则同 signatureMode"`
	OwnerPrivateKey string             `json:"ownerPrivateKey,omitempty" jsonschema:"split 专用：owner 私钥，缺省取 payerPrivateKey"`
	OwnerAddress    string             `json:"ownerAddress,omitempty" jsonschema:"split 专用：owner 地址，缺省取 payerAddress"`
	Signers         []signerEntry      `json:"signers,omitempty" jsonschema:"multi_signer 专用：签名者列表"`
	GasPayer        *signerEntry       `json:"gasPayer,omitempty" jsonschema:"multi_signer 可选：独立 gas 代付账户"`
	KeyType         string             `json:"keyType,omitempty" jsonschema:"可选：各私钥的曲线 secp256k1(缺省)/ed25519/bls12381/fndsa512，用于派生地址/签名模式；fndsa512 无法派生公钥，缺 signatureMode 时回查链上"`
	// Safe 缺省 true（2026-11 刀5c 用户确认的防呆翻转）：先模拟再上链，
	// 模拟失败不上链只耗一次模拟；显式 false 直接提交。
	Safe            *bool `json:"safe,omitempty" jsonschema:"可选：缺省 true 先模拟再上链（失败不上链，stage=simulate_failed）；显式 false 直接提交"`
	Wait            *bool `json:"wait,omitempty" jsonschema:"可选：MCP 侧缺省 true（同请求等确认，响应带 confirmed——省一轮 tx_track）；不等待显式传 false"`
	WaitTimeoutSecs int   `json:"waitTimeoutSecs,omitempty" jsonschema:"可选：wait 等待超时秒数，缺省 60"`
}

// txRawArgs 三合一（2026-11 六刀刀5c）：action 路由 simulate/submit/inspect，
// 参数镜像 rawTransactionRequest（handler/transaction_handler.go:293，三端点共用）。
type txRawArgs struct {
	Action              string `json:"action" jsonschema:"必填：三选一——simulate（干跑不耗 gas，无副作用）/ submit（真实上链）/ inspect（解析返回 txHash/ixHashes/payer/valid，不上链）"`
	TransactionPostcard string `json:"transactionPostcard" jsonschema:"base64 编码的交易 postcard 原文"`
}

// viewCallArgs 二合一：mode 路由 single/multi，参数镜像 rawViewRequest
// （handler/view_handler.go:48，两端点共用）。
type viewCallArgs struct {
	Mode                string `json:"mode" jsonschema:"必填：二选一——single（单条 wire）/ multi（多条打包）"`
	TransactionPostcard string `json:"transactionPostcard" jsonschema:"base64 编码的视图 postcard 原文（单条或多条 wire 打包）"`
}

// contractMultiActionArgs 二合一：action 路由 simulate/write，body 镜像
// multiContractRequest（handler/contract.go:1132，两端点共用同一参数 struct）。
type contractMultiActionArgs struct {
	contractMultiArgs
	Action string `json:"action" jsonschema:"必填：二选一——simulate（多指令原子 dry-run，不耗 gas）/ write（真实上链；wait 缺省 true 同请求等确认）"`
}

// txRawRoute / viewCallRoute / contractMultiRoute / contractWriteRoute。
func txRawRoute(a txRawArgs) (RESTMapping, map[string]any, error) {
	body := map[string]any{"transactionPostcard": a.TransactionPostcard}
	switch strings.ToLower(strings.TrimSpace(a.Action)) {
	case "simulate":
		return RESTMapping{Method: "POST", PathTemplate: "/api/transactions/simulate"}, body, nil
	case "submit":
		return RESTMapping{Method: "POST", PathTemplate: "/api/transactions/submit"}, body, nil
	case "inspect":
		return RESTMapping{Method: "POST", PathTemplate: "/api/transactions/inspect"}, body, nil
	}
	return RESTMapping{}, nil, fmt.Errorf("未知 action %q；可用：simulate / submit / inspect", a.Action)
}

func viewCallRoute(a viewCallArgs) (RESTMapping, map[string]any, error) {
	body := map[string]any{"transactionPostcard": a.TransactionPostcard}
	switch strings.ToLower(strings.TrimSpace(a.Mode)) {
	case "single":
		return RESTMapping{Method: "POST", PathTemplate: "/api/view/single"}, body, nil
	case "multi":
		return RESTMapping{Method: "POST", PathTemplate: "/api/view/multi"}, body, nil
	}
	return RESTMapping{}, nil, fmt.Errorf("未知 mode %q；可用：single / multi", a.Mode)
}

func contractMultiRoute(a contractMultiActionArgs) (RESTMapping, map[string]any, error) {
	body := map[string]any{
		"instructions":    a.Instructions,
		"paymentMode":     a.PaymentMode,
		"payerPrivateKey": a.PayerPrivateKey,
		"payerAddress":    a.PayerAddress,
		"signatureMode":   a.SignatureMode,
		"ixAddress":       a.IxAddress,
		"ixPrivateKey":    a.IxPrivateKey,
		"ixSignatureMode": a.IxSignatureMode,
		"ownerPrivateKey": a.OwnerPrivateKey,
		"ownerAddress":    a.OwnerAddress,
		"signers":         a.Signers,
		"gasPayer":        a.GasPayer,
		"wait":            a.Wait,
	}
	if a.WaitTimeoutSecs > 0 {
		body["waitTimeoutSecs"] = a.WaitTimeoutSecs
	}
	m := RESTMapping{}
	switch strings.ToLower(strings.TrimSpace(a.Action)) {
	case "simulate":
		// simulate 不等待：REST 端点不读 wait，不注入缺省
		m.Method, m.PathTemplate = "POST", "/api/simulate/multi"
		return m, mergeBody(body), nil
	case "write":
		m.Method, m.PathTemplate = "POST", "/api/write/multi"
		m.DefaultArgs = map[string]any{"wait": true}
		return m, mergeBody(body), nil
	}
	return RESTMapping{}, nil, fmt.Errorf("未知 action %q；可用：simulate / write", a.Action)
}

// contractWriteRoute：safe 缺省 true（防呆翻转）——nil/true 走 /api/write-safe
// （先模拟再上链），显式 false 走 /api/write。body 剥路由键 safe。
func contractWriteRoute(a contractWriteArgs) (RESTMapping, map[string]any, error) {
	body := map[string]any{
		"appName":         a.AppName,
		"methodName":      a.MethodName,
		"args":            a.Args,
		"paymentMode":     a.PaymentMode,
		"payerPrivateKey": a.PayerPrivateKey,
		"payerAddress":    a.PayerAddress,
		"signatureMode":   a.SignatureMode,
		"ixAddress":       a.IxAddress,
		"ixPrivateKey":    a.IxPrivateKey,
		"ixSignatureMode": a.IxSignatureMode,
		"ownerPrivateKey": a.OwnerPrivateKey,
		"ownerAddress":    a.OwnerAddress,
		"signers":         a.Signers,
		"gasPayer":        a.GasPayer,
		"keyType":         a.KeyType,
		"wait":            a.Wait,
	}
	if a.WaitTimeoutSecs > 0 {
		body["waitTimeoutSecs"] = a.WaitTimeoutSecs
	}
	m := RESTMapping{DefaultArgs: map[string]any{"wait": true}}
	if a.Safe == nil || *a.Safe {
		m.Method, m.PathTemplate = "POST", "/api/write-safe"
	} else {
		m.Method, m.PathTemplate = "POST", "/api/write"
	}
	return m, mergeBody(body), nil
}

// ==================== Task 4：密钥与签名工具（5 个）====================
// 字段 json tag 逐字镜像 handler 侧 request struct（唯一事实源），注释标注来源行号。
// 已逐个核对 5 个 handler（DeriveAddress/DerivePublicKey/SignMessage/
// VerifySignature/GenerateVcAttestation）：全部只读 JSON body，
// 无 c.Query/c.Param，故 RESTMapping 均不带 PathParams/QueryParams。
// 本批 handler 无 json.RawMessage 字段，不涉及 any 镜像规则。

// utilDeriveAddressArgs 镜像 deriveAddressRequest（handler/util.go:25，
// POST /api/util/address/derive）。publicKey 必填（handler 空值 400）；
// keyType 可选（缺省按公钥自身曲线推断），标 omitempty。
type utilDeriveAddressArgs struct {
	PublicKey string `json:"publicKey" jsonschema:"公钥（hex 或 base58）"`
	KeyType   string `json:"keyType,omitempty" jsonschema:"可选：secp256k1/ed25519/fndsa512，缺省按公钥自身曲线推断"`
}

// utilDerivePublicKeyArgs 镜像 derivePublicKeyRequest（handler/util.go:81，
// POST /api/util/key/derive-public）。两字段均被 handler 强校验非空，必填不标 omitempty。
type utilDerivePublicKeyArgs struct {
	PrivateKey string `json:"privateKey" jsonschema:"32 字节私钥（hex 或 base58）"`
	KeyType    string `json:"keyType" jsonschema:"必填：secp256k1/ed25519/bls12381（fndsa512 无法从私钥派生公钥，不支持——公钥用 account_generate 的返回）"`
}

// utilSignArgs 镜像 signMessageRequest（handler/util.go:138，POST /api/util/sign）。
// 三字段均被 handler 强校验非空；服务端还需 ENABLE_UTIL_SIGN 开启，否则 403。
type utilSignArgs struct {
	PrivateKey string `json:"privateKey" jsonschema:"签名私钥（hex 或 base58）"`
	Message    string `json:"message" jsonschema:"被签消息：优先按 hex 解码，失败则按 UTF-8 文本"`
	KeyType    string `json:"keyType" jsonschema:"必填：secp256k1/ed25519/bls12381/fndsa512"`
	PublicKey  string `json:"publicKey,omitempty" jsonschema:"fndsa512 时必填（897 字节公钥，Go 无法从私钥派生；account_generate 返回里有）"`
}

// utilVerifyArgs 镜像 verifySignatureRequest（handler/util.go:214，POST /api/util/verify）。
// 三字段均被 handler 强校验非空。
type utilVerifyArgs struct {
	PublicKey string `json:"publicKey" jsonschema:"公钥（hex 或 base58）"`
	Message   string `json:"message" jsonschema:"验签消息（解码规则与 util_sign 一致：优先 hex，失败按 UTF-8）"`
	Signature string `json:"signature" jsonschema:"签名 hex"`
}

// vcAttestationArgs 镜像 generateVcAttestationRequest（handler/vc_attestation_handler.go:39，
// POST /api/util/vc-attestation）。issuerPrivateKey 必填；subjectPrivateKey 与
// subjectAddress 二选一（同时传以 subjectAddress 为准）；其余可选（handler 均有缺省）。
// 指针字段 chainId/issuerKeyId/validUntilMs 镜像 handler 的 *int64/*int 语义：
// 不传 = 缺省；显式传 0 有业务含义（validUntilMs=0 表示不过期）——omitempty 只吞
// nil 指针、不吞指向 0 的指针，0 值照常透传，与 handler 的判 nil 逻辑一致。
type vcAttestationArgs struct {
	// Envelope 由 DefaultArgs 缺省注入 true（2026-11 六刀刀2）：REST 缺省回裸
	// milon-vc-disclosure（console/脚本依赖），信封形态供 MCP parseEnvelope 命中
	// （structuredContent/错误信号恢复——「MCP 静默失败」修复）。
	Envelope          string `json:"envelope,omitempty" jsonschema:"可选：缺省自动 true（统一信封返回）；显式 false 回裸文档"`
	IssuerPrivateKey  string `json:"issuerPrivateKey" jsonschema:"必填：issuer 私钥（32 字节 Ed25519 或 1281 字节 FN-DSA-512，hex/base58）"`
	IssuerPublicKey   string `json:"issuerPublicKey,omitempty" jsonschema:"issuer 为 FN-DSA-512 密钥时必填（897 字节公钥，hex/base58）"`
	ChainID           *int64 `json:"chainId,omitempty" jsonschema:"可选：链 ID，缺省 10010（与开发集群一致）"`
	SubjectPrivateKey string `json:"subjectPrivateKey,omitempty" jsonschema:"subject 私钥（hex）——与 subjectAddress 二选一"`
	SubjectAddress    string `json:"subjectAddress,omitempty" jsonschema:"subject 地址（bs58，20 字节）——与 subjectPrivateKey 二选一，同时传以本字段为准"`
	IssuerKeyID       *int   `json:"issuerKeyId,omitempty" jsonschema:"可选：issuer 密钥索引，缺省 0"`
	CredentialSchema  string `json:"credentialSchema,omitempty" jsonschema:"可选：凭证 schema，缺省 KycLevelCredential"`
	CredentialJson    string `json:"credentialJson,omitempty" jsonschema:"凭证规范化 JSON 字符串（sha256 作为 credential_hash；缺省用内置示例凭证）"`
	ValidUntilMs      *int64 `json:"validUntilMs,omitempty" jsonschema:"可选：有效期 13 位毫秒时间戳；0 表示不过期（与 validUntil 二选一，显式传入优先）"`
	ValidUntil        string `json:"validUntil,omitempty" jsonschema:"可选：有效期 ISO8601（如 2027-08-24T00:00:00.000Z），与 validUntilMs 二选一"`
	CredentialName    string `json:"credentialName,omitempty" jsonschema:"可选：凭证展示名称，缺省 KycLevel Credential"`
	CredentialDesc    string `json:"credentialDesc,omitempty" jsonschema:"可选：凭证描述"`
	IssuedAt          string `json:"issuedAt,omitempty" jsonschema:"可选：签发时间 ISO8601，缺省当前 UTC"`
}

// ==================== Task 5：DID 全生命周期（12 个）+ 保存指令（6 个）====================
// 字段 json tag 逐字镜像 handler 侧 request struct（唯一事实源），注释标注来源行号。
// 已逐个核对 12+6 个 handler：
//   - DID 细粒度端点（SetAlias/AddService/.../Deactivate）均为 POST 纯 JSON body，
//     公共字段经匿名嵌入 didMutateBase（handler/did_handler.go:60）绑定；
//   - Document 读 c.Param("address")（did_handler.go:804）、NameBinding 读
//     c.Query("name")（did_handler.go:835），分别进 PathParams/QueryParams；
//   - 保存指令：list 不读任何参数（saved_instruction_handler.go:278-281）、
//     get 读 c.Param("id")（:285）、update 读 c.Param("id") + JSON body
//     （updateSavedInstructionRequest:195，全字段 nil-able 部分更新）、
//     delete 只读 c.Param("id")（:364，无 body）、execute 读 c.Param("id") +
//     c.DefaultQuery "mode"（:395）/"wait"（:515）且不读 body。
// handler 侧 json.RawMessage 字段（signatureMode 等）按 Task 3 规则镜像为 signatureModeSpec。

// didCreateArgs 镜像 didCreateRequest（handler/did_handler.go:48，POST /api/tool/did/create）。
// privateKey/address 被 validateDidCreateRequest（:188-194）校验必填，不标 omitempty；
// services 元素结构为 {label, serviceEndpoint}（didServiceSpec，did_handler.go:42），
// 按任务简报镜像为 []any 透传；suffix 为 *uint32 可选指针（覆盖服务端代填后缀）。
type didCreateArgs struct {
	PrivateKey  string  `json:"privateKey" jsonschema:"必填：私钥（hex 或 base58）"`
	PublicKey   string  `json:"publicKey,omitempty" jsonschema:"FN-DSA-512 私钥时必填（897 字节公钥）"`
	Address     string  `json:"address" jsonschema:"必填：32 字节私钥不同曲线派生不同地址，传 account_generate 返回的地址"`
	SubjectType string  `json:"subjectType,omitempty" jsonschema:"可选：Personal（缺省）/Organization"`
	Alias       string  `json:"alias,omitempty" jsonschema:"可选：非空时创建即绑定别名；「alias-数字」格式且全局唯一"`
	Suffix      *uint32 `json:"suffix,omitempty" jsonschema:"可选：覆盖服务端代填的数字后缀"`
	Services    []any   `json:"services,omitempty" jsonschema:"可选：创建时一并登记的服务端点，元素形如 {\"label\":\"...\",\"serviceEndpoint\":\"https://...\"}"`
	AvatarURI   string  `json:"avatarUri,omitempty" jsonschema:"可选：头像 URI；链上已有 DID 时仅在显式传入且不同才更新"`
}

// didMutateArgs 镜像 didMutateBase（handler/did_handler.go:60）：DID 细粒度
// 管理端点的公共身份字段。privateKey/address 被 bindMutate（:881-889）校验必填；
// publicKey 仅 FN-DSA-512 私钥时需要。did_deactivate 直接以本结构为入参。
type didMutateArgs struct {
	PrivateKey string `json:"privateKey" jsonschema:"必填：私钥（hex 或 base58）"`
	PublicKey  string `json:"publicKey,omitempty" jsonschema:"FN-DSA-512 私钥时必填（897 字节公钥）"`
	Address    string `json:"address" jsonschema:"必填：32 字节私钥在不同曲线下派生不同地址，传账户生成时返回的地址"`
}

// didUpdateArgs 合并 DID 八个细粒度写操作（2026-11 六刀刀5a：action 路由）。
// 公共身份字段镜像 didMutateBase；各 action 专属字段如下，handler 侧校验规则
// 不变（来源标注沿用各端点原注释）。label 在 set_alias 语义外复用于密钥标签
// （add_key/update_key 的可选 *string——空串不透传 = 不设，与原 omitempty 等效）。
type didUpdateArgs struct {
	didMutateArgs
	Action string `json:"action" jsonschema:"必填：八选一——set_alias 绑定/换别名 / add_service 加服务 / update_service 改服务 / remove_service 删服务（不可逆）/ set_avatar_uri 换头像 / add_key 加公钥 / update_key 换公钥 / remove_key 删公钥（最后一把链端拒绝 1042）"`
	// set_alias 专用（SetAlias handler/did_handler.go:465；alias 必填、suffix 缺省代填撞名换号）
	Alias  string  `json:"alias,omitempty" jsonschema:"set_alias 必填：别名主体；最终「alias-数字」全局唯一"`
	Suffix *uint32 `json:"suffix,omitempty" jsonschema:"可选（set_alias）：数字后缀；缺省服务端代填，撞名自动换号重试"`
	// service 专用（AddService/UpdateService；label/endpoint 必填，链端 1047/1048）
	Label           string `json:"label,omitempty" jsonschema:"add_service/update_service 必填：服务标签（add_key/update_key 复用为可选密钥标签）"`
	ServiceEndpoint string `json:"serviceEndpoint,omitempty" jsonschema:"add_service/update_service 必填：服务端点绝对 URI（如 https://example.com）"`
	// id 定位（UpdateService :549 / RemoveService / UpdateKey :708 / RemoveKey；0 是合法 id）
	Id *uint8 `json:"id,omitempty" jsonschema:"update_service/remove_service/update_key/remove_key 必填：目标 id（从 did_document 的对应列表取）"`
	// 头像（SetAvatarUri :619；1-512 字节，链端 1045）
	AvatarURI string `json:"avatarUri,omitempty" jsonschema:"set_avatar_uri 必填：头像 URI（1-512 字节）"`
	// 公钥（AddKey :655 newPublicKey 必填 / UpdateKey :698 id+newPublicKey 必填）
	NewPublicKey string `json:"newPublicKey,omitempty" jsonschema:"add_key/update_key 必填：新公钥（base58）"`
}

// didUpdateRoute 按 action 把合并参数路由到原八个 REST 端点（REST 全部保留，
// 只删 MCP 壳）。mergeBody 跳过零值键——各端点 handler 校验规则不变。
func didUpdateRoute(a didUpdateArgs) (RESTMapping, map[string]any, error) {
	base := map[string]any{"privateKey": a.PrivateKey, "address": a.Address}
	if a.PublicKey != "" {
		base["publicKey"] = a.PublicKey
	}
	alias := map[string]any{"alias": a.Alias, "suffix": a.Suffix}
	service := map[string]any{"label": a.Label, "serviceEndpoint": a.ServiceEndpoint}
	keyLbl := map[string]any{}
	if a.Label != "" {
		keyLbl["label"] = a.Label
	}
	switch strings.ToLower(strings.TrimSpace(a.Action)) {
	case "set_alias":
		return RESTMapping{Method: "POST", PathTemplate: "/api/tool/did/set-alias"}, mergeBody(base, alias), nil
	case "add_service":
		return RESTMapping{Method: "POST", PathTemplate: "/api/tool/did/add-service"}, mergeBody(base, service), nil
	case "update_service":
		return RESTMapping{Method: "POST", PathTemplate: "/api/tool/did/update-service"},
			mergeBody(base, service, map[string]any{"id": a.Id}), nil
	case "remove_service":
		return RESTMapping{Method: "POST", PathTemplate: "/api/tool/did/remove-service"},
			mergeBody(base, map[string]any{"id": a.Id}), nil
	case "set_avatar_uri":
		return RESTMapping{Method: "POST", PathTemplate: "/api/tool/did/set-avatar-uri"},
			mergeBody(base, map[string]any{"avatarUri": a.AvatarURI}), nil
	case "add_key":
		return RESTMapping{Method: "POST", PathTemplate: "/api/tool/did/add-key"},
			mergeBody(base, keyLbl, map[string]any{"newPublicKey": a.NewPublicKey}), nil
	case "update_key":
		return RESTMapping{Method: "POST", PathTemplate: "/api/tool/did/update-key"},
			mergeBody(base, keyLbl, map[string]any{"id": a.Id, "newPublicKey": a.NewPublicKey}), nil
	case "remove_key":
		return RESTMapping{Method: "POST", PathTemplate: "/api/tool/did/remove-key"},
			mergeBody(base, map[string]any{"id": a.Id}), nil
	}
	return RESTMapping{}, nil, fmt.Errorf(
		"未知 action %q；可用：set_alias / add_service / update_service / remove_service / set_avatar_uri / add_key / update_key / remove_key", a.Action)
}

// mergeBody 依次合并多个 body 片段，跳过零值键（nil/空串不透传，交各端点
// handler 缺省与校验——与原 args 的 omitempty 语义等效）。注意 nil map/slice/
// 指针装进 any 后 != nil（Go interface 经典坑），须反射判 IsNil。
func mergeBody(parts ...map[string]any) map[string]any {
	out := map[string]any{}
	for _, p := range parts {
		for k, v := range p {
			if v == nil || v == "" {
				continue
			}
			if rv := reflect.ValueOf(v); (rv.Kind() == reflect.Map || rv.Kind() == reflect.Slice ||
				rv.Kind() == reflect.Ptr || rv.Kind() == reflect.Interface) && rv.IsNil() {
				continue
			}
			out[k] = v
		}
	}
	return out
}

// didNameBindingArgs 镜像 NameBinding 的 query 参数（handler/did_handler.go:835
// 读 c.Query("name")，空值 400）。
type didNameBindingArgs struct {
	Name string `json:"name" jsonschema:"必填：完整别名，「alias-数字」格式，如 alice-1024"`
}

// savedInstructionUpsertArgs 合并 create（createSavedInstructionRequest，
// handler/saved_instruction_handler.go:176）与 update（updateSavedInstructionRequest
// :195，全字段 nil-able 部分更新）——id 不传=新建、传=部分更新（2026-11 六刀
// 刀5b）。json tag 逐字镜像两者共有字段；必填性由 handler 按模式分流校验
// （新建 name/appName/methodName 必填），MCP 侧 required 集为空。
// 安全不变量不变：私钥字段刻意不镜像（scrubSecrets，私钥永不落盘）。
type savedInstructionUpsertArgs struct {
	Id              string             `json:"id,omitempty" jsonschema:"可选：传入则部分更新既有指令（未传字段保持不变）；缺省为新建"`
	Name            string             `json:"name,omitempty" jsonschema:"新建必填：展示名称；更新可选（不传不变）"`
	Description     string             `json:"description,omitempty" jsonschema:"可选：指令描述；更新不传不变"`
	AppName         string             `json:"appName,omitempty" jsonschema:"新建必填：IDL app 名（先用 idl_metadata 查）；不支持改（换方法删除重建）"`
	MethodName      string             `json:"methodName,omitempty" jsonschema:"新建必填：IDL 方法名；不支持改"`
	Args            map[string]any     `json:"args,omitempty" jsonschema:"方法参数对象（键名见 idl_metadata）；更新不传不变"`
	PaymentMode     string             `json:"paymentMode,omitempty" jsonschema:"unified_payer_all/unified_dual_sign/unified_payer_only_gas/split/multi_signer/sponsored；entry 新建缺省 unified_payer_all"`
	PayerAddress    string             `json:"payerAddress,omitempty" jsonschema:"可选：payer 地址（私钥不保存，send 执行时另行提供）"`
	SignatureMode   *signatureModeSpec `json:"signatureMode,omitempty" jsonschema:"规则同 contract_write.signatureMode"`
	IxAddress       string             `json:"ixAddress,omitempty" jsonschema:"unified_dual_sign 专用：指令执行账户地址"`
	IxSignatureMode *signatureModeSpec `json:"ixSignatureMode,omitempty" jsonschema:"unified_dual_sign 专用：ix 账户签名模式，规则同 signatureMode"`
	OwnerAddress    string             `json:"ownerAddress,omitempty" jsonschema:"split 专用：owner 地址，缺省取 payerAddress"`
	Signers         []signerEntry      `json:"signers,omitempty" jsonschema:"multi_signer 专用：签名者列表（仅地址/签名模式入库，privateKey 不落盘）"`
	GasPayer        *signerEntry       `json:"gasPayer,omitempty" jsonschema:"multi_signer 可选：独立 gas 代付账户（仅地址/签名模式入库）"`
}

// savedInstructionUpsertRoute：id 空 → POST /api/saved-instructions（新建）；
// 非空 → PUT /api/saved-instructions/{id}（部分更新）。id 不进 body。
func savedInstructionUpsertRoute(a savedInstructionUpsertArgs) (RESTMapping, map[string]any, error) {
	body := map[string]any{
		"name": a.Name, "description": a.Description, "appName": a.AppName,
		"methodName": a.MethodName, "args": a.Args, "paymentMode": a.PaymentMode,
		"payerAddress": a.PayerAddress, "signatureMode": a.SignatureMode,
		"ixAddress": a.IxAddress, "ixSignatureMode": a.IxSignatureMode,
		"ownerAddress": a.OwnerAddress, "signers": a.Signers, "gasPayer": a.GasPayer,
	}
	if id := strings.TrimSpace(a.Id); id != "" {
		return RESTMapping{Method: "PUT", PathTemplate: "/api/saved-instructions/" + url.PathEscape(id)}, mergeBody(body), nil
	}
	return RESTMapping{Method: "POST", PathTemplate: "/api/saved-instructions"}, mergeBody(body), nil
}

// savedInstructionQueryArgs 合并 list 与 get：id 不传=列全部，传=查单条。
type savedInstructionQueryArgs struct {
	Id string `json:"id,omitempty" jsonschema:"可选：传则查单条（含绑定的账户与签名信息）；缺省列全部"`
}

// savedInstructionQueryRoute：GET 无 body（route 返回 nil body）。
func savedInstructionQueryRoute(a savedInstructionQueryArgs) (RESTMapping, map[string]any, error) {
	if id := strings.TrimSpace(a.Id); id != "" {
		return RESTMapping{Method: "GET", PathTemplate: "/api/saved-instructions/" + url.PathEscape(id)}, nil, nil
	}
	return RESTMapping{Method: "GET", PathTemplate: "/api/saved-instructions"}, nil, nil
}

// savedInstructionIdArgs 镜像 GetSavedInstruction 的路径参数
// （handler/saved_instruction_handler.go:285 读 c.Param("id")）。
type savedInstructionIdArgs struct {
	Id string `json:"id" jsonschema:"必填：保存指令 ID"`
}

// savedInstructionExecuteArgs 镜像 ExecuteSavedInstruction 的参数
// （handler/saved_instruction_handler.go：c.Param("id") + DefaultQuery
// "mode"（缺省 auto：view→read、entry→simulate）/"wait"（仅 send 模式读取，
// 缺省 true））。send 模式额外读 body 的一次性签名材料（过境即焚，不落盘）：
// 按 paymentMode 提供 payerPrivateKey（unified_*/sponsored）、
// ixPrivateKey（unified_dual_sign 另加）、ownerPrivateKey（split）、
// signers[].privateKey（multi_signer）。
type savedInstructionExecuteArgs struct {
	Id              string        `json:"id" jsonschema:"必填：保存指令 ID"`
	Mode            string        `json:"mode,omitempty" jsonschema:"可选：read/simulate/send；缺省 auto（view→read、entry→simulate）"`
	Wait            *bool         `json:"wait,omitempty" jsonschema:"可选：send 模式是否等待确认，缺省 true"`
	PayerPrivateKey string        `json:"payerPrivateKey,omitempty" jsonschema:"send 模式一次性 payer 私钥（hex/base58，过境即焚不落盘；unified_*/sponsored 必填）"`
	IxPrivateKey    string        `json:"ixPrivateKey,omitempty" jsonschema:"send+unified_dual_sign 一次性 ix 私钥"`
	OwnerPrivateKey string        `json:"ownerPrivateKey,omitempty" jsonschema:"send+split 一次性 owner 私钥（或以 payerPrivateKey 代）"`
	Signers         []signerEntry `json:"signers,omitempty" jsonschema:"send+multi_signer 一次性签名者列表（按地址匹配已存 signer 注入 privateKey）"`
	GasPayer        *signerEntry  `json:"gasPayer,omitempty" jsonschema:"send+multi_signer 可选：一次性独立 gas 代付（含 privateKey）"`
}

// ==================== Task 6：高层 flow 工具（4 个）====================
// 字段 json tag 逐字镜像 handler 侧 request struct（唯一事实源），注释标注来源行号。
// 已逐个核对 3 个 handler：
//   - VcFlow（handler/vc_flow_handler.go:184）与 SftFlow（handler/sft_flow_handler.go:290）
//     均为 POST 纯 JSON body，无 c.Query/c.Param；
//   - GetBulkTransferStatus（handler/bulk_transfer_handler.go:196）读 c.Param("id")
//     进 PathParams，不读 query；BulkTransfer（:90）为 POST 纯 JSON body。
// 嵌套 options struct 同样逐字镜像（指针保持指针、json tag 一致）；
// 本批 handler 无 json.RawMessage 字段，不涉及 any 镜像规则。

// vcFlowServiceSpecArgs 镜像 didServiceSpec（handler/did_handler.go:42，
// vcFlowDidOptions.Services 的元素）。label/serviceEndpoint 在细粒度 AddService
// 端点被校验必填；嵌入可选上下文，标 omitempty 由 handler 统一校验。
type vcFlowServiceSpecArgs struct {
	Label           string `json:"label,omitempty" jsonschema:"服务标签"`
	ServiceEndpoint string `json:"serviceEndpoint,omitempty" jsonschema:"服务端点绝对 URI（如 https://example.com）"`
}

// vcFlowDidOptionsArgs 镜像 vcFlowDidOptions（handler/did_handler.go:76，
// vc-flow 透传给某一方 DID 创建的可选项）。
type vcFlowDidOptionsArgs struct {
	Alias     string                  `json:"alias,omitempty" jsonschema:"可选：DID 别名主体；缺省服务端按角色自动生成（org-/user- + 地址片段）"`
	Suffix    *uint32                 `json:"suffix,omitempty" jsonschema:"可选：覆盖服务端代填的数字后缀"`
	Services  []vcFlowServiceSpecArgs `json:"services,omitempty" jsonschema:"可选：创建时一并登记的服务端点，元素形如 {\"label\":\"...\",\"serviceEndpoint\":\"https://...\"}"`
	AvatarURI string                  `json:"avatarUri,omitempty" jsonschema:"可选：头像 URI"`
	AutoAlias *bool                   `json:"autoAlias,omitempty" jsonschema:"可选：缺省 true；false 且未给别名时不绑定"`
}

// vcFlowArgs 镜像 vcFlowRequest（handler/vc_flow_handler.go:43，
// POST /api/tool/vc-flow）。issuerPrivateKey/userPrivateKey/userAddress 被
// validateVcFlowRequest（:65-79）校验必填，不标 omitempty；其余可选
// （credentialCount<=0 缺省 5、上限 20；validUntilMs 为 *int64：null/0=永久，
// omitempty 只吞 nil 指针、不吞指向 0 的指针，0 值照常透传）。
type vcFlowArgs struct {
	IssuerPrivateKey string                `json:"issuerPrivateKey" jsonschema:"必填：颁发者私钥（hex 或 base58）；VC 凭证签名仅支持 Ed25519/FN-DSA-512"`
	IssuerPublicKey  string                `json:"issuerPublicKey,omitempty" jsonschema:"颁发者为 FN-DSA-512 私钥时必填（897 字节公钥）"`
	IssuerAddress    string                `json:"issuerAddress,omitempty" jsonschema:"可选；显式传入时须与私钥派生地址一致"`
	UserPrivateKey   string                `json:"userPrivateKey" jsonschema:"必填：个人用户私钥（hex 或 base58）"`
	UserPublicKey    string                `json:"userPublicKey,omitempty" jsonschema:"用户为 FN-DSA-512 私钥时必填"`
	UserAddress      string                `json:"userAddress" jsonschema:"必填：32 字节私钥在不同曲线下派生不同地址，传 account_generate 返回的地址"`
	CredentialPrefix string                `json:"credentialPrefix,omitempty" jsonschema:"可选：凭证 schema 前缀，缺省 Test"`
	CredentialCount  int                   `json:"credentialCount,omitempty" jsonschema:"可选：签发凭证张数，缺省 5，上限 20"`
	ValidUntilMs     *int64                `json:"validUntilMs,omitempty" jsonschema:"可选：凭证有效期 13 位毫秒时间戳（须为未来值）；null 或 0 表示永久"`
	IssuerDid        *vcFlowDidOptionsArgs `json:"issuerDid,omitempty" jsonschema:"可选：issuer DID 的别名/服务/头像透传"`
	UserDid          *vcFlowDidOptionsArgs `json:"userDid,omitempty" jsonschema:"可选：user DID 的别名/服务/头像透传"`
}

// sftFlowSftOptionsArgs 镜像 sftFlowSftOptions（handler/sft_flow_handler.go:59，
// SFT 资源账户选项）。
type sftFlowSftOptionsArgs struct {
	Address    string `json:"address,omitempty" jsonschema:"可选：已有 SFT 地址；链上已存在则跳过创建"`
	PrivateKey string `json:"privateKey,omitempty" jsonschema:"传 address 且链上不存在时必填：SFT 资源账户私钥（签名 create_sft，gas 由 owner 代付）"`
	PublicKey  string `json:"publicKey,omitempty" jsonschema:"SFT 资源账户为 FN-DSA-512 私钥时必填"`
}

// sftFlowMetadataArgs 镜像 sftFlowMetadata（handler/sft_flow_handler.go:66，
// IDL Metadata）。name/symbol 链端强制（创建新 SFT 时必填，validateSftFlowRequest:125-131
// 前置拦截；复用已有 SFT 时不校验），交由 handler 统一校验，镜像侧标 omitempty。
type sftFlowMetadataArgs struct {
	Name      string  `json:"name,omitempty" jsonschema:"SFT 名称；创建新 SFT 时必填（链端 1 到 128 字符）"`
	Symbol    string  `json:"symbol,omitempty" jsonschema:"SFT 符号；创建新 SFT 时必填（链端 1 到 32 字符）"`
	CoverUrl  string  `json:"coverUrl,omitempty" jsonschema:"可选：封面 URL"`
	Metadata  string  `json:"metadata,omitempty" jsonschema:"可选：自由元数据"`
	Attribute *string `json:"attribute,omitempty" jsonschema:"可选：属性（option<String>；缺省不设）"`
}

// sftFlowMetadataOverrideArgs 镜像 sftFlowMetadataOverride
// （handler/sft_flow_handler.go:76，IDL MetadataOverride，全可选指针；
// 未提供的字段动态继承 SFT metadata）。
type sftFlowMetadataOverrideArgs struct {
	Name      *string `json:"name,omitempty" jsonschema:"可选：名称覆盖"`
	Symbol    *string `json:"symbol,omitempty" jsonschema:"可选：符号覆盖"`
	CoverUrl  *string `json:"coverUrl,omitempty" jsonschema:"可选：封面 URL 覆盖"`
	Metadata  *string `json:"metadata,omitempty" jsonschema:"可选：自由元数据覆盖"`
	Attribute *string `json:"attribute,omitempty" jsonschema:"可选：属性（option<String>）覆盖"`
}

// sftFlowSlotOptionsArgs 镜像 sftFlowSlotOptions（handler/sft_flow_handler.go:85）。
// slotId=0（或缺省）表示新建 slot，无独立业务含义，标 omitempty；
// 与 metadata/isTransferable 互斥（validateSftFlowRequest:133-137）。
type sftFlowSlotOptionsArgs struct {
	SlotId         uint64                       `json:"slotId,omitempty" jsonschema:"复用已有 slot 的 id；缺省/0 = 新建 slot"`
	Metadata       *sftFlowMetadataOverrideArgs `json:"metadata,omitempty" jsonschema:"可选：仅新建 slot 时的元数据覆盖（未提供字段动态继承 SFT metadata）"`
	IsTransferable *bool                        `json:"isTransferable,omitempty" jsonschema:"可选：仅新建 slot 时生效，缺省 true"`
}

// sftFlowDistributionArgs 镜像 sftFlowDistribution（handler/sft_flow_handler.go:92，
// 一笔分发 = 一次 Mint）。to/amount 被 validateSftFlowRequest（:145-155）校验必填，
// 不标 omitempty；单次最多 20 笔（每笔一笔链上交易）。
type sftFlowDistributionArgs struct {
	To       string                       `json:"to" jsonschema:"必填：接收方地址"`
	Amount   uint64                       `json:"amount" jsonschema:"必填：铸出份额（正数），每笔铸出独立 token_id"`
	Metadata *sftFlowMetadataOverrideArgs `json:"metadata,omitempty" jsonschema:"可选：token 级元数据覆盖"`
}

// sftFlowMergeOptionsArgs 镜像 sftFlowMergeOptions（handler/sft_flow_handler.go:99）。
// 两字段都传（>0）才执行合并；0 = 跳过（与缺省等价，标 omitempty）。
type sftFlowMergeOptionsArgs struct {
	FromTokenId uint64 `json:"fromTokenId,omitempty" jsonschema:"合并源 token id（须持有份额）"`
	ToTokenId   uint64 `json:"toTokenId,omitempty" jsonschema:"合并目标 token id（同 slot）"`
}

// sftFlowTransferOptionsArgs 镜像 sftFlowTransferOptions
// （handler/sft_flow_handler.go:105）。tokenId/to 被 validateSftFlowRequest
// （:166-175）校验必填，不标 omitempty；amount 为 *uint64：nil=该 token 全额份额，
// omitempty 只吞 nil、不吞指向 0 的指针（显式 0 照常透传并被 handler 拒绝）。
type sftFlowTransferOptionsArgs struct {
	TokenId uint64  `json:"tokenId" jsonschema:"必填：转移的 token id"`
	To      string  `json:"to" jsonschema:"必填：接收方地址"`
	Amount  *uint64 `json:"amount,omitempty" jsonschema:"可选：转移份额；缺省 = 该 token 全额份额"`
}

// sftFlowArgs 镜像 sftFlowRequest（handler/sft_flow_handler.go:45，
// POST /api/tool/sft-flow）。ownerPrivateKey/ownerAddress 被
// validateSftFlowRequest（:116-121）校验必填，不标 omitempty；
// 步骤开关 = 参数存在性：不传某步的参数即跳过该步。
type sftFlowArgs struct {
	OwnerPrivateKey string                      `json:"ownerPrivateKey" jsonschema:"必填：owner 私钥（hex 或 base58）"`
	OwnerPublicKey  string                      `json:"ownerPublicKey,omitempty" jsonschema:"owner 为 FN-DSA-512 私钥时必填"`
	OwnerAddress    string                      `json:"ownerAddress" jsonschema:"必填：32 字节私钥在不同曲线下派生不同地址，传 account_generate 返回的地址"`
	Sft             *sftFlowSftOptionsArgs      `json:"sft,omitempty" jsonschema:"可选：SFT 资源账户；缺省服务端生成新 Ed25519 资源账户（私钥随响应返回）"`
	SftMetadata     *sftFlowMetadataArgs        `json:"sftMetadata,omitempty" jsonschema:"创建 SFT 时的元数据（新 SFT 时 name/symbol 必填）"`
	RoyaltyBps      uint16                      `json:"royaltyBps,omitempty" jsonschema:"可选：二级市场版税万分比，缺省 0"`
	Slot            *sftFlowSlotOptionsArgs     `json:"slot,omitempty" jsonschema:"可选：slot 步骤；缺省跳过"`
	Distributions   []sftFlowDistributionArgs   `json:"distributions,omitempty" jsonschema:"可选：分发列表（逐笔 Mint 直发，最多 20 笔；需要 slot）"`
	Merge           *sftFlowMergeOptionsArgs    `json:"merge,omitempty" jsonschema:"可选：合并（fromTokenId→toTokenId，仅合并自己持有的份额）"`
	Transfer        *sftFlowTransferOptionsArgs `json:"transfer,omitempty" jsonschema:"可选：转移（tokenId→to，amount 缺省全额）"`
}

// bulkTransferArgs 镜像 bulkTransferRequest（handler/bulk_transfer_handler.go，
// POST /api/tool/bulk-transfer）。count/toAddress 带 binding:"required"
// （count 限 1..=5000），不标 omitempty；concurrency/percent 可选。
type bulkTransferArgs struct {
	Count       int    `json:"count" jsonschema:"必填：批量生成账户数（1 到 5000）"`
	ToAddress   string `json:"toAddress" jsonschema:"必填：归集目标地址（每账户按余额百分比转出，缺省 98%、留 2% gas）"`
	Concurrency int    `json:"concurrency,omitempty" jsonschema:"可选：并发数，缺省 16，上限 128"`
	Percent     int    `json:"percent,omitempty" jsonschema:"可选：归集百分比，缺省 98，可 1-100（100=全转不留 gas）"`
}

// bulkTransferStatusArgs 镜像 GetBulkTransferStatus 的路径参数
// （handler/bulk_transfer_handler.go:196 读 c.Param("id")，不读 query）。
type bulkTransferStatusArgs struct {
	Id string `json:"id" jsonschema:"必填：批量转账任务 ID（bulk_transfer 返回的 jobId）"`
}

// ==================== 工具清单导出（GET /api/mcp/tools 数据源）====================

// ToolInfo 是单个 MCP 工具的清单条目；由 registerTool 在注册时单点收集，
// 供前端「MCP 接入」页面渲染工具总览——新增工具自动进入清单，无需手动同步。
type ToolInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Group       string `json:"group"`
	Method      string `json:"method"`
	Path        string `json:"path"`
}

// inventory / inventorySeen 只在 RegisterTools（进程启动或测试）串行调用时
// 写入，无需加锁；同名去重保证多次构建 server 不重复累积。
var (
	inventory     []ToolInfo
	inventorySeen = map[string]bool{}
	inventoryOnce sync.Once
)

// ToolInventory 返回已注册工具的清单副本（按注册顺序）。若进程尚未构建过
// MCP server（例如仅以 REST 方式部署、/mcp 从未挂载），惰性构建一次以填充
// 清单——BuildServer/NewExecutor 均无副作用、不发网络请求。
func ToolInventory() []ToolInfo {
	inventoryOnce.Do(func() {
		if len(inventory) == 0 {
			BuildServer("http://127.0.0.1:1")
		}
	})
	out := make([]ToolInfo, len(inventory))
	copy(out, inventory)
	return out
}

// toolGroupOf 按工具名前缀推导展示分组；case 顺序敏感（_raw 与 flow 类
// 须先于通用 tx_/vc_ 前缀匹配）。未匹配返回「其他」兜底——新工具忘加
// 前缀只会归组变粗，不会从清单消失（有 TestToolInventory 空字段断言兜底）。
func toolGroupOf(name string) string {
	switch {
	case name == "guide":
		return "快速手册"
	case name == "checkup":
		return "体检中心"
	case strings.HasPrefix(name, "explorer_"):
		return "链上浏览"
	case name == "vc_flow", name == "sft_flow", strings.HasPrefix(name, "bulk_transfer"):
		return "高层编排"
	case name == "error_lookup" || strings.HasPrefix(name, "error_"):
		return "错误参考"
	case strings.HasPrefix(name, "transfer_"):
		return "高层编排"
	case strings.HasPrefix(name, "saved_instruction_"):
		return "保存指令"
	case strings.HasPrefix(name, "did_"):
		return "DID"
	case strings.HasPrefix(name, "vc_"):
		return "VC 凭证"
	case strings.HasPrefix(name, "util_"):
		return "密钥与签名"
	case strings.HasPrefix(name, "contract_"), strings.HasPrefix(name, "view_"):
		return "合约调用"
	case strings.HasPrefix(name, "tx_") && strings.HasSuffix(name, "_raw"):
		return "原始交易"
	case strings.HasPrefix(name, "tx_"):
		return "交易查询"
	case strings.HasPrefix(name, "idl_"):
		return "IDL"
	case strings.HasPrefix(name, "rpc_"):
		return "RPC 底层"
	case strings.HasPrefix(name, "faucet_"):
		return "水龙头"
	case strings.HasPrefix(name, "account_"):
		return "账户"
	case strings.HasPrefix(name, "network_"):
		return "网络"
	default:
		return "其他"
	}
}

// ==================== 2025-06-18 规范字段（审计整改第 1 刀）====================

// envelopeOutputSchema 是 REST 统一信封（types.Response）的宽松出参 schema：
// 只描述公共骨架，data 结构随工具而异不约束；不带 required / 不限
// additionalProperties——SDK 会对声明了 outputSchema 的出参做校验（校验失败
// 整个调用报错），任何真实信封回包都必须能通过。
var envelopeOutputSchema = json.RawMessage(`{
	"type": "object",
	"description": "Milon REST 统一信封；data 结构随工具而异",
	"properties": {
		"success":   {"type": "boolean", "description": "业务成败（机器读这个，不读散文）"},
		"message":   {"type": "string",  "description": "人类可读信息"},
		"code":      {"type": "integer", "description": "业务码，0=成功"},
		"timestamp": {"type": "string",  "description": "服务端时间戳（RFC3339）"},
		"data":      {"description": "REST 载荷；结构随工具而异，不在此约束"}
	}
}`)

// postButReadOnly 列出 HTTP POST 但零状态副作用的工具：视图调用 / dry-run
// 模拟 / 本地计算——对 agent 而言与 GET 同为只读。
var postButReadOnly = map[string]bool{
	"contract_read": true, "contract_read_multi": true,
	"contract_simulate": true,
	// tx_raw 含 submit（写），按最危险 action 计不入；simulate/inspect 无副作用在描述注明
	"view_call":           true, // 2026-11 刀5c：view_single/view_multi 合并，纯只读
	"util_derive_address": true, "util_derive_public_key": true,
	"util_sign": true, "util_verify": true,
	"vc_attestation": true,
	// account_generate 本地生成密钥对、零链上/服务端状态，只读成立；但每次
	// 产出新密钥，非幂等——幂等例外在 toolAnnotationsFor 里显式扣除。
	"account_generate": true,
}

// idempotentWrites 是写类工具中「同参重放终态不变」的例外白名单。
var idempotentWrites = map[string]bool{
	"did_create":               true, // 幂等聚合：链上已有则按请求补差异
	"network_switch":           true, // 同参重复设置同一网络，终态不变
	"saved_instruction_update": true, // 部分更新，同参重放等价
}

// destructiveWrites 是移除 / 停用 / 不可逆操作——destructiveHint=true。
var destructiveWrites = map[string]bool{
	"did_deactivate": true, "did_remove_key": true,
	"did_remove_service": true, "saved_instruction_delete": true,
}

// toolAnnotationsFor 按方法与工具名单派生 annotations：GET / LOCAL / 零副作用
// POST → 只读 + 幂等；写类默认增量写（destructiveHint=false），白名单覆盖幂等
// 与破坏性两维。效果域封闭于 milon 单链（openWorldHint=false）。
func toolAnnotationsFor(name string, m RESTMapping) *mcp.ToolAnnotations {
	// SCAN 方法 = 直连 scan 索引的只读查询（explorer.go），同样视为只读+幂等。
	readOnly := m.Method == "GET" || m.Method == "LOCAL" || m.Method == "SCAN" || postButReadOnly[name]
	idempotent := readOnly || idempotentWrites[name]
	if name == "account_generate" {
		// 本地生成密钥对无状态副作用（只读成立），但每次产出新密钥，非幂等。
		idempotent = false
	}
	ann := &mcp.ToolAnnotations{
		ReadOnlyHint:   readOnly,
		IdempotentHint: idempotent,
		OpenWorldHint:  new(bool), // false：效果域 = milon devNet/localNet，封闭
	}
	if !readOnly {
		ann.DestructiveHint = new(bool)
		if destructiveWrites[name] {
			*ann.DestructiveHint = true
		}
	}
	return ann
}

// toolTitleOf 从描述首段截人类可读短标题：取到第一个分隔符（括号 / 冒号 /
// 逗号 / 句号）为止，超 40 rune 截断，空则回退工具名。工具描述均以「一句话
// 功能概括（细节……）」起笔，此规则零维护——新工具不用登记 title。
func toolTitleOf(name, desc string) string {
	if i := strings.IndexFunc(desc, func(r rune) bool {
		switch r {
		case '(', '（', ':', '：', ',', '，', ';', '；', '。':
			return true
		}
		return false
	}); i > 0 {
		desc = desc[:i]
	}
	if r := []rune(strings.TrimSpace(desc)); len(r) > 0 {
		if len(r) > 40 {
			r = r[:40]
		}
		return string(r)
	}
	return name
}

// parseEnvelope 判定 REST 回包是否为统一信封（types.Response）：JSON 对象且
// 含布尔 success 字段时返回其值。非信封回包（无 success 的旧端点 / 裸文本）
// ok=false：isError 退回 HTTP 状态码判定，structuredContent 不出（防撞出参
// 校验——SDK 校验失败会废掉整个调用）。
func parseEnvelope(body []byte) (success bool, ok bool) {
	var probe struct {
		Success *bool `json:"success"`
	}
	if err := json.Unmarshal(body, &probe); err != nil || probe.Success == nil {
		return false, false
	}
	return *probe.Success, true
}

// registerTool 把"输入结构 → REST 映射"注册为 MCP 工具。
func registerTool[In any](srv *mcp.Server, exec *Executor, name, desc string, m RESTMapping) {
	if !inventorySeen[name] {
		inventorySeen[name] = true
		inventory = append(inventory, ToolInfo{
			Name:        name,
			Description: desc,
			Group:       toolGroupOf(name),
			Method:      m.Method,
			Path:        m.PathTemplate,
		})
	}
	mcp.AddTool[In, any](srv, &mcp.Tool{
		Name:         name,
		Title:        toolTitleOf(name, desc),
		Description:  desc,
		Annotations:  toolAnnotationsFor(name, m),
		OutputSchema: envelopeOutputSchema,
	},
		func(ctx context.Context, req *mcp.CallToolRequest, args In) (*mcp.CallToolResult, any, error) {
			raw, err := json.Marshal(args)
			if err != nil {
				return nil, nil, err
			}
			out, err := exec.Call(ctx, m, raw)
			if err != nil {
				// 传输层错误：SDK 会把普通 error 包成 isError=true 的
				// CallToolResult（协议错误与工具执行错误分流）。
				return nil, nil, err
			}
			isError := out.IsError
			var structured any
			if success, ok := parseEnvelope(out.Body); ok {
				// REST 层业务失败的典型形态是 HTTP 200 + success:false——
				// 信封解析补上 isError 判定，错误信号不再藏在散文里。
				isError = isError || !success
				// 原字节透传：json.RawMessage 避免大整数经 map[string]any
				// 的 float64 往返（9.8e10 会变指数形态丢精度观感）。
				structured = json.RawMessage(out.Body)
			}
			return &mcp.CallToolResult{
				IsError: isError,
				Content: []mcp.Content{&mcp.TextContent{Text: string(out.Body)}},
			}, structured, nil
		})
}

// registerRoutedTool 注册「按参数路由到不同 REST 端点」的合并工具（2026-11
// 六刀刀5）：route 回调依据 args 产出目标映射与 body（body 不含路由键）。
// inventory/annotations/outputSchema 与 registerTool 同规则；Method 记 ROUTED。
// route 返回 error 时折叠为 isError=true 的可读结果（未知 action 即发现路径）。
func registerRoutedTool[In any](srv *mcp.Server, exec *Executor, name, desc string,
	route func(args In) (RESTMapping, map[string]any, error)) {
	if !inventorySeen[name] {
		inventorySeen[name] = true
		inventory = append(inventory, ToolInfo{
			Name:        name,
			Description: desc,
			Group:       toolGroupOf(name),
			Method:      "ROUTED",
			Path:        "(multi)",
		})
	}
	mcp.AddTool[In, any](srv, &mcp.Tool{
		Name:         name,
		Title:        toolTitleOf(name, desc),
		Description:  desc,
		Annotations:  toolAnnotationsFor(name, RESTMapping{Method: "POST"}),
		OutputSchema: envelopeOutputSchema,
	},
		func(ctx context.Context, req *mcp.CallToolRequest, args In) (*mcp.CallToolResult, any, error) {
			m, body, err := route(args)
			if err != nil {
				return &mcp.CallToolResult{
					IsError: true,
					Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}},
				}, nil, nil
			}
			raw, merr := json.Marshal(body)
			if merr != nil {
				return nil, nil, merr
			}
			out, cerr := exec.Call(ctx, m, raw)
			if cerr != nil {
				return nil, nil, cerr
			}
			isError := out.IsError
			var structured any
			if success, ok := parseEnvelope(out.Body); ok {
				isError = isError || !success
				structured = json.RawMessage(out.Body)
			}
			return &mcp.CallToolResult{
				IsError: isError,
				Content: []mcp.Content{&mcp.TextContent{Text: string(out.Body)}},
			}, structured, nil
		})
}

// serverInstructions 是 initialize 响应里的 instructions——AI 连接时看到的
// 第一段话（2026-10-13 用户要求：告诉 AI 源代码在哪、不懂可以去看）。
// 与 guide overview 页「源代码」小节、/api/version 的 repoURL 三处同源。
const serverInstructions = `本服务（milon-api-server）完全开源，源代码：` + sourceRepoURL + `。
高频三招：查合约状态 = idl_methods(app, method 单方法过滤) → contract_read；
转账 = transfer_mil（自动等确认，confirmed=true 即到账）；
写合约 = contract_write（safe 缺省开：先模拟再上链；wait 缺省开：同请求等确认）。
拿不准用法先调 guide 取主题页（overview/chain/workflows/limits/performance/keys），
看链上公开数据（区块/地址画像/代币/SFT/验证者/DID/搜索）用 explorer_* 只读工具组；
多数链端错误已内联对照提示，错误码查询用 error_lookup；
手册或工具描述仍没讲清的（参数语义/链上行为/错误成因），可到上述仓库读源码对照——
REST 端点在 handler/、MCP 壳与手册在 mcpserver/、链 SDK 在 gosdk-develop/`

// BuildServer 构造注册了全部工具、资源与 prompts 的 MCP Server。
// Task 7 的 server.go 会复用；当前先放 tools.go。
func BuildServer(baseURL string) *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: "milon-api-server", Version: "1.0"},
		&mcp.ServerOptions{Instructions: serverInstructions})
	exec := NewExecutor(baseURL, nil)
	RegisterTools(srv, exec)
	RegisterResources(srv, exec)
	RegisterPrompts(srv)
	return srv
}

// NewMCPHandler 构造挂到 gin 的 /mcp handler；token 为空则不鉴权。
// 回环基地址优先取 MILON_REST_BASE_URL（测试注入），缺省 http://127.0.0.1:$SERVER_PORT。
func NewMCPHandler(token string) http.Handler {
	baseURL := os.Getenv("MILON_REST_BASE_URL")
	if baseURL == "" {
		port := os.Getenv("SERVER_PORT")
		if port == "" {
			port = "8080"
		}
		baseURL = "http://127.0.0.1:" + port
	}
	srv := BuildServer(baseURL)
	// Stateless：免 initialize、每请求临时会话；JSONResponse：POST 响应用
	// application/json 而非 SSE 流（协议 §2.1.5 允许，便于非流式客户端直读）。
	inner := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	// 请求级网络（Task 4）：X-Milon-Network 头注入 request context，工具回调
	// 的 ctx（go-sdk 从 r.Context() 传播）→ Executor.Call 回环透传同名头。
	// 注入层放最外（先注入再鉴权）：401 路径响应不受影响，行为不变。
	// 配置账户头（Task 8）同款注入：X-Milon-Accounts 原文进 ctx，回环由 REST
	// 侧 ResolveAccounts 中间件解析；MCP 层不落任何账户状态（逐请求无残留）。
	withNetwork := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if net := r.Header.Get("X-Milon-Network"); net != "" {
			r = r.WithContext(context.WithValue(r.Context(), ctxKeyNetwork{}, net))
		}
		if acc := r.Header.Get("X-Milon-Accounts"); acc != "" {
			r = r.WithContext(context.WithValue(r.Context(), ctxKeyAccounts{}, acc))
		}
		inner.ServeHTTP(w, r)
	})
	if token == "" {
		return withNetwork
	}
	return bearerAuth(token, withNetwork)
}

// bearerAuth 校验 Authorization: Bearer <token> 后转发给 MCP handler。
// M-3（Task 2 审查遗留）：token 比较改用 subtle.ConstantTimeCompare，
// 避免逐字节短路比较的时序侧信道泄露正确 token 的前缀；长度不等时
// ConstantTimeCompare 直接返回 0（仅泄露长度，token 长度非秘密，可接受）。
func bearerAuth(token string, next http.Handler) http.Handler {
	want := []byte("Bearer " + token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1 {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":401,"message":"invalid MCP token"}`))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RegisterTools 注册全部工具（共 60 个：REST 映射 50 个 + scan 索引只读 explorer 9 个 + 体检中心 checkup 1 个）。
// 2026-10 瘦身：multi_agent/multisig 两壳并入 contract_write 的 paymentMode。
// 2026-11 刀5：DID 细粒度 8→1（did_update）、saved_instruction 6→4、
// raw 3→1 + view 2→1 + simulate_multi/write_multi 2→1、write_safe 并入
// contract_write（safe 缺省 true）。REST 端点全部保留，只删 MCP 壳。
func RegisterTools(srv *mcp.Server, exec *Executor) {
	// 第一站：快速手册（本地工具，不触后端）。常驻描述只有两行，重内容按主题页
	// 渐进披露——AI 不确定用法/链特性/限制时一次调用取整页（guide.go）。
	// 描述常驻 AI 上下文：源码地址在这里出现一次，「不懂看源码」每次可见。
	registerLocalTool[guideArgs](srv, "guide",
		"Milon MCP 快速手册（本地返回，不触后端）：一次调用返回 topic 整页——overview=工具地图、chain=链特性与 paymentMode 六模式、workflows=典型调用流程、limits=限制与不可逆清单、performance=提速技巧、keys=密钥曲线与 fndsa512；q 可按关键词过滤行。首次使用先取 overview；查错误码用 error_lookup；本服务开源，源码 "+sourceRepoURL+"，手册没讲清的可读源码",
		func(args guideArgs) (string, bool) {
			text, ok := guidePage(args.Topic, args.Q)
			return text, !ok // guidePage 第二返回值=命中；isError=未命中
		})

	registerTool[emptyArgs](srv, exec, "network_list", "列出内置网络（devNet/localNet）及当前网络", RESTMapping{Method: "GET", PathTemplate: "/api/network/list"})
	// Task 8：配置账户脱敏回显（与 REST GET /api/accounts-config 同源）。
	registerTool[emptyArgs](srv, exec, "account_config_list",
		"列出当前客户端配置的操作账户（mcp.json headers X-Milon-Accounts 携带；脱敏回显地址/曲线/公钥指纹，永不回私钥）；写工具私钥缺省时按地址自动引用这些账户",
		RESTMapping{Method: "GET", PathTemplate: "/api/accounts-config"})
	registerTool[emptyArgs](srv, exec, "network_current", "查询当前网络", RESTMapping{Method: "GET", PathTemplate: "/api/network/current"})
	registerTool[networkSwitchArgs](srv, exec, "network_switch", "设置服务端默认网络（仅影响未携带 X-Milon-Network 头的请求；devNet/localNet）", RESTMapping{Method: "POST", PathTemplate: "/api/network/switch"})
	registerTool[accountGenerateArgs](srv, exec, "account_generate", "生成新账户（返回私钥/公钥/地址）", RESTMapping{Method: "POST", PathTemplate: "/api/accounts/generate"})
	registerTool[addressArgs](srv, exec, "account_info", "查询账户信息", RESTMapping{Method: "GET", PathTemplate: "/api/accounts/{address}", PathParams: []string{"address"}})
	registerTool[addressArgs](srv, exec, "account_resources", "查询账户链上资源", RESTMapping{Method: "GET", PathTemplate: "/api/accounts/{address}/resources", PathParams: []string{"address"}})
	registerTool[accountSummaryArgs](srv, exec, "account_summary",
		"地址全景聚合：MIL 余额 + 冻结量 + faucet 冷却剩余 + DID 文档一站返回；子项失败不整体失败（字段置 null 并在 errors 说明，DID 未创建属正常态记 did:null）",
		RESTMapping{Method: "GET", PathTemplate: "/api/accounts/{address}/summary", PathParams: []string{"address"}})
	registerTool[faucetClaimArgs](srv, exec, "faucet_claim", "从 faucet 领取代币（需私钥签名，或地址为已配置操作账户时免私钥领水；等待确认后返回 txHash）", RESTMapping{Method: "POST", PathTemplate: "/api/faucet/claim"})
	registerTool[addressArgs](srv, exec, "faucet_balance", "查询账户余额（faucet 口径）", RESTMapping{Method: "GET", PathTemplate: "/api/faucet/balance/{address}", PathParams: []string{"address"}})
	registerTool[txViewArgs](srv, exec, "tx_get", "按哈希查询交易（view=summary 回轻量摘要，AI 收尾推荐）", RESTMapping{Method: "GET", PathTemplate: "/api/transactions/{hash}", PathParams: []string{"hash"}, QueryParams: []string{"view"}})
	registerTool[txParseArgs](srv, exec, "tx_parse", "解析交易（结构化 postcard）", RESTMapping{Method: "GET", PathTemplate: "/api/transactions/{hash}/parse", PathParams: []string{"hash"}, QueryParams: []string{"remote"}})
	registerTool[txEventsArgs](srv, exec, "tx_events", "查询交易事件", RESTMapping{Method: "GET", PathTemplate: "/api/transactions/{hash}/events", PathParams: []string{"hash"}, QueryParams: []string{"typeTag"}})
	registerTool[txWaitArgs](srv, exec, "tx_wait", "等待交易确认（可能长轮询；view=summary 回轻量摘要）", RESTMapping{Method: "GET", PathTemplate: "/api/transactions/{hash}/wait", PathParams: []string{"hash"}, QueryParams: []string{"timeoutSecs", "view"}})
	registerTool[txTrackArgs](srv, exec, "tx_track",
		"交易全链路追踪（tx_get+tx_wait+tx_events 聚合）：查存在→等确认（缺省 60s）→返回 status（not_found/timeout/confirmed）+ 交易摘要 + 事件，AI 发完交易后的收尾一步到位",
		RESTMapping{Method: "GET", PathTemplate: "/api/transactions/{hash}/track", PathParams: []string{"hash"}, QueryParams: []string{"timeoutSecs", "view"}})
	registerTool[heightArgs](srv, exec, "rpc_block", "按高度查区块头", RESTMapping{Method: "GET", PathTemplate: "/api/rpc/blocks/{height}", PathParams: []string{"height"}})
	registerTool[hashArgs](srv, exec, "rpc_resource", "按哈希查链上资源原文", RESTMapping{Method: "GET", PathTemplate: "/api/rpc/resources/{hash}", PathParams: []string{"hash"}})
	registerTool[accessValueArgs](srv, exec, "rpc_access_value", "按 blob 哈希批量取 access value", RESTMapping{Method: "POST", PathTemplate: "/api/rpc/access-value"})
	registerTool[hashArgs](srv, exec, "rpc_resource_path", "按哈希查资源路径", RESTMapping{Method: "GET", PathTemplate: "/api/rpc/resource-paths/{hash}", PathParams: []string{"hash"}})
	registerTool[idlMetadataArgs](srv, exec, "idl_metadata",
		"IDL 元数据发现：列出 app/方法/参数/返回值/signer 角色/错误码（调用合约工具前的第一站）。全量约 340KB，建议只传 apps 过滤所需 app（如 apps=token），或先调 idl_apps 看清单",
		RESTMapping{Method: "GET", PathTemplate: "/api/idl/metadata", QueryParams: []string{"apps"}})
	registerTool[emptyArgs](srv, exec, "idl_apps",
		"IDL app 轻量清单（名称/简介/方法数）——idl_metadata 全量约 340KB 易撑爆上下文，建议先调本工具看有什么，再按需调 idl_methods",
		RESTMapping{Method: "GET", PathTemplate: "/api/idl/apps"})
	registerTool[idlMethodsArgs](srv, exec, "idl_methods",
		"查单个 app 的方法明细（参数/返回值/signer 角色/错误码）；强烈建议传 method 只取单方法（省 token——全 app 几十个方法一次全回很重）；contract_read/write 的 methodName 直接用返回的 name（PascalCase，如 Transfer；传小写也会被自动解析，但优先用原样）",
		RESTMapping{Method: "GET", PathTemplate: "/api/idl/apps/{appName}/methods", PathParams: []string{"appName"}, QueryParams: []string{"method", "include"}})

	// ---- Task 3：合约/视图/原始交易家族（13 个，全部 POST 纯 JSON body，无 query/path 参数）----

	// 合约只读（view）
	registerTool[contractReadArgs](srv, exec, "contract_read", "只读合约调用（按 IDL 方法名查询链上状态）", RESTMapping{Method: "POST", PathTemplate: "/api/read"})
	registerTool[contractReadMultiArgs](srv, exec, "contract_read_multi", "批量只读合约调用（多指令打包单次查询）；缺省 view=decoded 逐条解码成可直接用的值，view=raw 回裸 hex", RESTMapping{Method: "POST", PathTemplate: "/api/read/multi", QueryParams: []string{"view"}})

	// 合约模拟（dry-run，不消耗 gas）
	registerTool[contractSimulateArgs](srv, exec, "contract_simulate", "模拟执行合约写调用（dry-run，模拟签名，无需私钥）", RESTMapping{Method: "POST", PathTemplate: "/api/simulate"})

	// 合约写（真实上链）。multi-agent / multisig 两个专用端点不再单独开 MCP 壳
	// （2026-10 瘦身）：二者只是 paymentMode 预填的便捷变体，MCP 侧统一走
	// contract_write 显式传 paymentMode=unified_dual_sign / split；REST 端点保留。
	// 2026-11 刀5c：write_safe 并入 contract_write（safe 缺省 true 先模拟再上链，
	// 显式 safe:false 直接提交）；simulate_multi+write_multi 合并为 contract_multi
	registerRoutedTool[contractWriteArgs](srv, exec, "contract_write",
		"构建并提交合约写交易（按 paymentMode 签名，真实上链）：safe 缺省 true 先模拟再上链（失败返回 stage=simulate_failed 不上链，防呆）——显式 safe:false 直接提交；wait 缺省 true 同请求等确认，省一轮 tx_track",
		contractWriteRoute)
	registerRoutedTool[contractMultiActionArgs](srv, exec, "contract_multi",
		"多指令打包单笔交易（原子：要么全成要么全不入）：action=simulate 干跑不耗 gas / write 真实上链（wait 缺省 true 同请求等确认）",
		contractMultiRoute)

	// 原始 postcard 交易（simulate/submit/inspect 共用 rawTransactionRequest）
	// 2026-11 刀5c：raw 三合一（simulate/submit/inspect）、view 二合一
	registerRoutedTool[txRawArgs](srv, exec, "tx_raw",
		"postcard 原始交易通道（action 三选一）：simulate 干跑不耗 gas · submit 真实上链 · inspect 解析（txHash/ixHashes/payer/valid，不上链）",
		txRawRoute)
	registerRoutedTool[viewCallArgs](srv, exec, "view_call",
		"低层视图调用（预构建 postcard wire；mode：single 单条 / multi 多条打包）",
		viewCallRoute)

	// ---- Task 4：密钥与签名（5 个，全部 POST 纯 JSON body，无 query/path 参数）----

	// 密钥/地址派生
	registerTool[utilDeriveAddressArgs](srv, exec, "util_derive_address",
		"由公钥派生链上地址（bs58）。注意：32 字节私钥在 secp256k1/ed25519/fn-dsa-512 下派生出不同地址（fndsa512 完整私钥为 1281 字节，不适用本规则），地址计算必须用本工具（或 account_generate 的返回），不要本地臆造；keyType 可选，缺省按公钥自身曲线推断",
		RESTMapping{Method: "POST", PathTemplate: "/api/util/address/derive"})
	registerTool[utilDerivePublicKeyArgs](srv, exec, "util_derive_public_key",
		"由 32 字节私钥按指定曲线派生公钥（keyType 必填：secp256k1/ed25519/bls12381；fndsa512 无法从私钥派生公钥，不支持——公钥用 account_generate 的返回）",
		RESTMapping{Method: "POST", PathTemplate: "/api/util/key/derive-public"})

	// 签名/验签（util_sign 受服务端 ENABLE_UTIL_SIGN 开关控制）
	registerTool[utilSignArgs](srv, exec, "util_sign",
		"用私钥对消息签名，返回签名 hex 与公钥（keyType 必填；message 优先按 hex 解码、失败按 UTF-8 文本；服务端需开启 ENABLE_UTIL_SIGN，否则 403）",
		RESTMapping{Method: "POST", PathTemplate: "/api/util/sign"})
	registerTool[utilVerifyArgs](srv, exec, "util_verify",
		"验证签名是否匹配指定公钥与消息（signature 为 hex，message 解码规则与 util_sign 一致）",
		RESTMapping{Method: "POST", PathTemplate: "/api/util/verify"})

	// VC 凭证披露
	registerTool[vcAttestationArgs](srv, exec, "vc_attestation",
		"生成 DiscloseVcAttestation 可验证凭证披露文档（统一信封包裹 milon-vc-disclosure：issuer 私钥签名并本地验签，data 可直接用于链上披露；issuer 为 FN-DSA-512 密钥时须同时提供 issuerPublicKey）",
		RESTMapping{Method: "POST", PathTemplate: "/api/util/vc-attestation", QueryParams: []string{"envelope"},
			DefaultArgs: map[string]any{"envelope": "true"}})

	// ---- Task 5：DID 全生命周期（12 个）----

	// 创建（幂等聚合：链上已有则按请求补齐差异，可直接重跑）
	registerTool[didCreateArgs](srv, exec, "did_create",
		"创建 DID（幂等）：一步完成 创建（+可选别名）+服务+头像；链上已有 DID 时按请求补齐差异（缺别名 SetAlias/缺服务 AddService/头像不同 SetAvatarUri），不覆盖已有",
		RESTMapping{Method: "POST", PathTemplate: "/api/tool/did/create"})

	// 细粒度更新（2026-11 六刀刀5a：八合一，action 路由到原 REST 端点——
	// REST 全部保留，只删 MCP 壳）
	registerRoutedTool[didUpdateArgs](srv, exec, "did_update",
		"DID 文档细粒度更新（action 八选一，路由到对应链上端点）：set_alias 绑定/换别名（全局唯一，撞名自动换号）· add_service/update_service/remove_service 服务端点管理 · set_avatar_uri 换头像（1-512 字节）· add_key/update_key/remove_key 公钥管理；id 从 did_document 对应列表取；remove 系不可逆（remove_key 最后一把链端拒绝 1042）；响应均带最新文档",
		didUpdateRoute)

	// 停用
	registerTool[didMutateArgs](srv, exec, "did_deactivate",
		"停用 DID（不可逆；停用后 identity 写操作均被拒，错误 1026）",
		RESTMapping{Method: "POST", PathTemplate: "/api/tool/did/deactivate"})

	// 查询
	registerTool[didNameBindingArgs](srv, exec, "did_name_binding",
		"按别名反查 DID 绑定（完整别名「alias-数字」，如 alice-1024；未绑定时 404）",
		RESTMapping{Method: "GET", PathTemplate: "/api/tool/did/name-binding", QueryParams: []string{"name"}})
	registerTool[addressArgs](srv, exec, "did_document",
		"查询完整 DID 文档（含 keys/services/avatar/alias；未创建时 404）",
		RESTMapping{Method: "GET", PathTemplate: "/api/tool/did/{address}/document", PathParams: []string{"address"}})

	// ---- Task 5：保存指令（6 个）----

	// 2026-11 六刀刀5b：create+update → upsert、list+get → query（四合二）
	registerRoutedTool[savedInstructionUpsertArgs](srv, exec, "saved_instruction_upsert",
		"保存/更新一条可反复执行的 IDL 方法调用：id 不传=新建（name/appName/methodName 必填，kind 由 IDL 自动检测，entry 方法 paymentMode 缺省 unified_payer_all）；传 id=部分更新（只改传入字段，如只换 args；appName/methodName 不支持改，换方法删除重建）。安全不变量：私钥永不落盘，send 执行时另行临时提供",
		savedInstructionUpsertRoute)
	registerRoutedTool[savedInstructionQueryArgs](srv, exec, "saved_instruction_query",
		"查询保存的指令：id 不传=列全部；传=单条明细（含绑定的账户与签名信息）",
		savedInstructionQueryRoute)
	registerTool[savedInstructionIdArgs](srv, exec, "saved_instruction_delete",
		"按 ID 删除保存的指令（不可恢复）",
		RESTMapping{Method: "DELETE", PathTemplate: "/api/saved-instructions/{id}", PathParams: []string{"id"}})
	registerTool[savedInstructionExecuteArgs](srv, exec, "saved_instruction_execute",
		"执行保存的指令（mode 缺省 auto：view→read、entry→simulate；send 真实上链，可用 wait 控制是否等待确认；服务器不存密钥——send 模式须在参数临时提供签名私钥（过境即焚）：unified_*/sponsored 传 payerPrivateKey，dual_sign 另加 ixPrivateKey，split 传 ownerPrivateKey，multi_signer 传 signers[].privateKey）",
		RESTMapping{Method: "POST", PathTemplate: "/api/saved-instructions/{id}/execute", PathParams: []string{"id"}, QueryParams: []string{"mode", "wait"},
			DefaultArgs: map[string]any{"wait": true}})

	// ---- Task 6：高层 flow 工具（4 个）----

	// VC 全流程（服务端多步编排，同步执行；幂等可重跑）
	registerTool[vcFlowArgs](srv, exec, "vc_flow",
		"VC 签发全流程编排（服务端多步编排，一次调用完成）：双方领水 → issuer/user 创建 DID → issuer 注册组织（VcIssuer 角色 + schema 声明）→ 链下签发 N 张键值对凭证 → user 逐张披露上链 → 回读验证；每步幂等（DID/组织/凭证已存在自动跳过），可直接重跑",
		RESTMapping{Method: "POST", PathTemplate: "/api/tool/vc-flow"})

	// SFT 全流程（服务端多步编排，同步执行；步骤开关 = 参数存在性）
	registerTool[sftFlowArgs](srv, exec, "sft_flow",
		"SFT 全生命周期编排（服务端多步编排，一次调用完成）：owner 领水 → 创建/复用 SFT（缺省生成新资源账户并返回私钥）→ 创建/复用 slot → 逐笔 Mint 分发 → 合并 → 转移 → 回读验证；不传某步参数即跳过该步；注意分发/合并/转移是链上状态变更，重跑会重复生效",
		RESTMapping{Method: "POST", PathTemplate: "/api/tool/sft-flow"})

	// 批量转账（异步任务，返回 jobId 轮询）
	registerTool[bulkTransferArgs](srv, exec, "bulk_transfer",
		"批量生成账户 → 逐个领水 → 按余额百分比归集到目标地址（异步任务：立即返回 jobId，用 bulk_transfer_status 轮询进度；percent 缺省 98——按领水后实际余额转出 98%、留 2% 作 gas；2026-11-25 水龙头降为单次 1 MIL 后不再固定转出额）",
		RESTMapping{Method: "POST", PathTemplate: "/api/tool/bulk-transfer", DefaultArgs: map[string]any{"percent": 98}})

	// 批量转账进度查询（GET + 路径参数 id）
	registerTool[errorLookupArgs](srv, exec, "error_lookup",
		"错误码翻译：按十进制错误码或名字子串查 API 层码表与全部 IDL app 的链上错误码（如 521=VcRequired / Cooldown=FaucetCooldownActive），返回来源(api/app:名)+码+名字+说明+处置建议",
		RESTMapping{Method: "GET", PathTemplate: "/api/errors/{query}", PathParams: []string{"query"}})
	registerTool[transferMilArgs](srv, exec, "transfer_mil",
		"MIL 转账快捷封装：只给 to/amount/privateKey（或 fromAddress 引用已配置操作账户免传私钥），内部完成密钥派生地址 + 填充 token.Transfer 全部固定参数（MIL 代币地址/unified_payer_all/pubkey 签名模式自动修正），复用与 contract_write 完全相同的提交路径；wait 缺省 true（同请求等确认，confirmed=true 即到账——一步到位）",
		RESTMapping{Method: "POST", PathTemplate: "/api/tool/transfer-mil", DefaultArgs: map[string]any{"wait": true}})
	registerTool[bulkTransferStatusArgs](srv, exec, "bulk_transfer_status",
		"查询批量转账任务进度与结果（含 done/success/failed 计数、归集总额与逐账户明细；jobId 来自 bulk_transfer 的返回）",
		RESTMapping{Method: "GET", PathTemplate: "/api/tool/bulk-transfer/{id}", PathParams: []string{"id"}})

	// ---- 链上浏览（scan 索引只读工具组，9 个，2026-12；explorer.go）----
	registerExplorerTools(srv)

	// ---- 体检中心（1 个路由工具，2026-12-17；checkup.go）----
	registerRoutedTool[checkupArgs](srv, exec, "checkup",
		"体检中心路由工具（action 八选一）：run 触发体检（mode 缺省 readonly，layers 可选 L0-L5，写模式须显式 mode=write）· status 查运行状态 · report 取完整报告（id 缺省取最新）· matrix 字段级对账矩阵与盲区声明 · acceptance 一键验收报告（datasetId 可选）· diff 任选两份快照对比 · cases 列出场景用例（带 id 则运行该用例）· trend 历史趋势；结果落盘 data/checkup，保留 90 天",
		checkupRoute)
}
