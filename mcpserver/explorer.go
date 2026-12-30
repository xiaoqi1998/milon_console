package mcpserver

// explorer.go —— Milon MCP 的「链上浏览」只读工具组（2026-12）。
//
// 数据源不是本项目 REST，而是 scan 索引服务（https://scan.milonlabs.com/scan-api，
// 统一回包 {code,data,err_msg}，code=0 成功，无鉴权、允许跨域）。这批工具是
// 只读浏览器视角：统计总览、搜索、区块、账户画像、代币、SFT、验证者、DID/VC、
// 全局列表——与网页端「链上浏览」页签同一套 scan 索引。
//
// 设计要点：
//   - base 可用 env MILON_SCAN_API_BASE 覆盖（测试用 httptest 注入）；默认
//     https://scan.milonlabs.com/scan-api。
//   - 统一输出与本服务 REST 同款信封 {success,message,code,timestamp,data}，
//     data 为 scan 原始 JSON 字节透传（json.RawMessage，大整数不经 float64）。
//   - scan 索引实测偶发 5xx/连接失败，GET 只读：传输错误与 5xx 自动重试 1 次。
//   - scan 业务错误（code!=0）→ 信封 success=false + isError=true，code 取
//     scan 原始错误码，message 带 "scan 索引错误" 前缀便于 AI 区分来源。
//   - 每个工具按 view/part/type 路由到一个 scan 端点（token/sft 的 info 视图
//     先按列表精确匹配再回单条），未知取值回可发现的错误文案。

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	defaultScanAPIBase = "https://scan.milonlabs.com/scan-api"
	scanMaxBodyBytes   = 8 << 20
	scanRetryDelay     = 150 * time.Millisecond
)

var scanHTTPClient = &http.Client{Timeout: 12 * time.Second}

// scanAPIBase 取 scan 索引基址：MILON_SCAN_API_BASE 优先（每调用读取，便于测试注入）。
func scanAPIBase() string {
	if v := strings.TrimSpace(os.Getenv("MILON_SCAN_API_BASE")); v != "" {
		return strings.TrimRight(v, "/")
	}
	return defaultScanAPIBase
}

// scanAPIResponse 是 scan 索引统一回包。
type scanAPIResponse struct {
	Code   int             `json:"code"`
	ErrMsg string          `json:"err_msg"`
	Data   json.RawMessage `json:"data"`
}

func scanSnippet(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}

// scanFetch 调 scan 索引 GET 接口；成功返回 data 原始字节（ok=true）。
// 失败返回 (nil, code, message, false)：code 为 scan 业务码 / HTTP 状态码 / -1。
func scanFetch(ctx context.Context, path string, params url.Values) (json.RawMessage, int, string, bool) {
	if ctx == nil {
		ctx = context.Background()
	}
	u := scanAPIBase() + path
	if len(params) > 0 {
		u += "?" + params.Encode()
	}
	var lastCode int
	var lastMsg string
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			select {
			case <-time.After(scanRetryDelay):
			case <-ctx.Done():
				return nil, -1, "请求 scan 索引超时: " + ctx.Err().Error(), false
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, -1, "构造 scan 请求失败: " + err.Error(), false
		}
		req.Header.Set("Accept", "application/json")
		resp, err := scanHTTPClient.Do(req)
		if err != nil {
			lastCode, lastMsg = -1, "请求 scan 索引失败: "+err.Error()
			continue
		}
		body, rerr := io.ReadAll(io.LimitReader(resp.Body, scanMaxBodyBytes))
		resp.Body.Close()
		if rerr != nil {
			lastCode, lastMsg = -1, "读取 scan 响应失败: "+rerr.Error()
			continue
		}
		if resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests {
			lastCode, lastMsg = resp.StatusCode, fmt.Sprintf("scan 索引 HTTP %d", resp.StatusCode)
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, resp.StatusCode, fmt.Sprintf("scan 索引 HTTP %d: %s", resp.StatusCode, scanSnippet(body)), false
		}
		var parsed scanAPIResponse
		if err := json.Unmarshal(body, &parsed); err != nil {
			return nil, -1, "scan 索引响应不是合法 JSON: " + scanSnippet(body), false
		}
		if parsed.Code != 0 {
			msg := strings.TrimSpace(parsed.ErrMsg)
			if msg == "" {
				msg = "未知错误"
			}
			return nil, parsed.Code, fmt.Sprintf("scan 索引错误 (code %d): %s", parsed.Code, msg), false
		}
		return parsed.Data, 0, "ok", true
	}
	return nil, lastCode, lastMsg + "（已重试 1 次）", false
}

// scanToolEnvelope 是本服务 REST 同款统一信封（与 envelopeOutputSchema 对齐）。
type scanToolEnvelope struct {
	Success   bool            `json:"success"`
	Message   string          `json:"message"`
	Code      int             `json:"code"`
	Timestamp string          `json:"timestamp"`
	Data      json.RawMessage `json:"data"`
}

// scanToolResult 把 scan 调用结果包成 MCP CallToolResult：
// content 与 structuredContent 同帧（机器读 success/code，人读同一段 JSON）。
func scanToolResult(success bool, code int, message string, data json.RawMessage) (*mcp.CallToolResult, any, error) {
	if data == nil {
		data = json.RawMessage("null")
	}
	env := scanToolEnvelope{
		Success:   success,
		Message:   message,
		Code:      code,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
		Data:      data,
	}
	body, _ := json.Marshal(env)
	return &mcp.CallToolResult{
		IsError: !success,
		Content: []mcp.Content{&mcp.TextContent{Text: string(body)}},
	}, json.RawMessage(body), nil
}

// scanBadArgs 是参数校验失败的快捷返回（code=400，与 REST 参数错误语义一致）。
func scanBadArgs(message string) (json.RawMessage, int, string, bool) {
	return nil, 400, message, false
}

// registerScanTool 注册直连 scan 索引的只读工具：进 ToolInventory（Method=SCAN），
// annotations 走 toolAnnotationsFor（SCAN 视为只读+幂等），outputSchema 复用信封。
func registerScanTool[In any](srv *mcp.Server, name, desc, pathTemplate string,
	fn func(ctx context.Context, args In) (json.RawMessage, int, string, bool)) {
	if !inventorySeen[name] {
		inventorySeen[name] = true
		inventory = append(inventory, ToolInfo{
			Name:        name,
			Description: desc,
			Group:       toolGroupOf(name),
			Method:      "SCAN",
			Path:        pathTemplate,
		})
	}
	mcp.AddTool[In, any](srv, &mcp.Tool{
		Name:         name,
		Title:        toolTitleOf(name, desc),
		Description:  desc,
		Annotations:  toolAnnotationsFor(name, RESTMapping{Method: "SCAN"}),
		OutputSchema: envelopeOutputSchema,
	},
		func(ctx context.Context, req *mcp.CallToolRequest, args In) (*mcp.CallToolResult, any, error) {
			data, code, msg, ok := fn(ctx, args)
			return scanToolResult(ok, code, msg, data)
		})
}

func scanPageParams(page, pageSize int) url.Values {
	q := url.Values{}
	if page > 0 {
		q.Set("page", strconv.Itoa(page))
	}
	if pageSize > 0 {
		q.Set("page_size", strconv.Itoa(pageSize))
	}
	return q
}

func scanDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// scanPickExact 从分页对象 {total,list} 里按 key 字段精确匹配 want，返回该条原始 JSON。
func scanPickExact(data json.RawMessage, key, want string) (json.RawMessage, bool, error) {
	var page struct {
		List []json.RawMessage `json:"list"`
	}
	if err := json.Unmarshal(data, &page); err != nil {
		return nil, false, err
	}
	for _, it := range page.List {
		var probe map[string]json.RawMessage
		if err := json.Unmarshal(it, &probe); err != nil {
			continue
		}
		raw, ok := probe[key]
		if !ok {
			continue
		}
		var v string
		if json.Unmarshal(raw, &v) == nil && v == want {
			return it, true, nil
		}
	}
	return nil, false, nil
}

// ==================== 1. explorer_overview ====================

type explorerOverviewArgs struct {
	Part string `json:"part,omitempty" jsonschema:"统计口径（缺省 home）：home 全链概览（交易/区块/账户/TPS 峰值/24h 新增） | tps TPS 曲线 | token 代币统计 | sft SFT 统计 | tx 交易统计 | account 账户统计 | validator 验证者概览 | did DID 概览 | tx_daily 交易日增 | token_daily 代币日增 | transfer_daily 转账日增 | sft_token_daily SFT token 日增统计（token_amount_date_stats）"`
	Min  int    `json:"min,omitempty" jsonschema:"可选：part 为 tps 时的时间范围（分钟），缺省由索引决定"`
	Day  string `json:"day,omitempty" jsonschema:"可选：*_daily 口径的日期 YYYY-MM-DD，缺省由索引决定"`
}

func explorerOverviewCall(ctx context.Context, a explorerOverviewArgs) (json.RawMessage, int, string, bool) {
	part := strings.ToLower(strings.TrimSpace(a.Part))
	if part == "" {
		part = "home"
	}
	q := url.Values{}
	var path string
	switch part {
	case "home":
		path = "/index/home_overview"
	case "tps":
		path = "/index/home_tps"
		if a.Min > 0 {
			q.Set("min", strconv.Itoa(a.Min))
		}
	case "token":
		path = "/index/token/overview"
	case "sft":
		path = "/index/sft/overview"
	case "tx":
		path = "/index/tx/overview"
	case "account":
		path = "/index/account/overview"
	case "validator":
		path = "/index/validator/overview"
	case "did":
		path = "/index/did/overview"
	case "tx_daily":
		path = "/index/tx/date_stats"
	case "token_daily":
		path = "/index/token/date_stats"
	case "transfer_daily":
		path = "/index/token/transfer_date_stats"
	case "sft_token_daily":
		path = "/index/sft/token_amount_date_stats"
	default:
		return scanBadArgs("未知 part「" + a.Part + "」，可用：home/tps/token/sft/tx/account/validator/did/tx_daily/token_daily/transfer_daily/sft_token_daily")
	}
	if strings.HasSuffix(part, "_daily") && strings.TrimSpace(a.Day) != "" {
		q.Set("day", strings.TrimSpace(a.Day))
	}
	return scanFetch(ctx, path, q)
}

// ==================== 2. explorer_search ====================

type explorerSearchArgs struct {
	Q string `json:"q" jsonschema:"必填：搜索关键词——地址/别名/代币或 SFT 地址/交易哈希/区块高度等"`
}

func explorerSearchCall(ctx context.Context, a explorerSearchArgs) (json.RawMessage, int, string, bool) {
	q := strings.TrimSpace(a.Q)
	if q == "" {
		return scanBadArgs("q 必填：搜索关键词")
	}
	return scanFetch(ctx, "/index/search/"+url.PathEscape(q), nil)
}

// ==================== 3. explorer_block ====================

type explorerBlockArgs struct {
	Height string `json:"height" jsonschema:"必填：区块高度（十进制整数）"`
}

func explorerBlockCall(ctx context.Context, a explorerBlockArgs) (json.RawMessage, int, string, bool) {
	h := strings.TrimSpace(a.Height)
	if h == "" {
		return scanBadArgs("height 必填：区块高度")
	}
	if !scanDigits(h) {
		return scanBadArgs("height 须为十进制非负整数")
	}
	return scanFetch(ctx, "/index/block/"+h, nil)
}

// ==================== 4. explorer_account ====================

type explorerAccountArgs struct {
	Address  string `json:"address" jsonschema:"必填：账户地址"`
	View     string `json:"view,omitempty" jsonschema:"视图（缺省 info）：info 账户概况（余额/交易数/首末交易/合规/RPC 别名头像 DID） | token_list 持有代币 | owned_token_list 发行或管理的代币 | holder_sft_list 持有的 SFT | owned_sft_list 发行或拥有的 SFT | token_allocation_list 代币归属/锁仓 | tx_list 交易记录 | sft_holder_tokens 某 SFT 下持有的 token（需 sft）"`
	Sft      string `json:"sft,omitempty" jsonschema:"可选：view 为 sft_holder_tokens 必填目标 SFT 地址；holder_sft_list/owned_sft_list 可作过滤"`
	Token    string `json:"token,omitempty" jsonschema:"可选：token_list/owned_token_list/token_allocation_list 按代币地址过滤"`
	TokenId  string `json:"token_id,omitempty" jsonschema:"可选：view 为 sft_holder_tokens 按 token id 过滤"`
	Page     int    `json:"page,omitempty" jsonschema:"可选：页码（从 1 起，缺省 1）"`
	PageSize int    `json:"page_size,omitempty" jsonschema:"可选：每页条数（缺省 20，建议 ≤100）"`
}

func explorerAccountCall(ctx context.Context, a explorerAccountArgs) (json.RawMessage, int, string, bool) {
	addr := strings.TrimSpace(a.Address)
	if addr == "" {
		return scanBadArgs("address 必填：账户地址")
	}
	enc := url.PathEscape(addr)
	view := strings.ToLower(strings.TrimSpace(a.View))
	if view == "" {
		view = "info"
	}
	q := scanPageParams(a.Page, a.PageSize)
	switch view {
	case "info":
		return scanFetch(ctx, "/index/account/"+enc, nil)
	case "token_list", "owned_token_list", "token_allocation_list":
		if strings.TrimSpace(a.Token) != "" {
			q.Set("token", strings.TrimSpace(a.Token))
		}
		return scanFetch(ctx, "/index/account/"+enc+"/"+view, q)
	case "holder_sft_list", "owned_sft_list":
		if strings.TrimSpace(a.Sft) != "" {
			q.Set("sft", strings.TrimSpace(a.Sft))
		}
		return scanFetch(ctx, "/index/account/"+enc+"/"+view, q)
	case "tx_list":
		return scanFetch(ctx, "/index/account/"+enc+"/tx_list", q)
	case "sft_holder_tokens":
		sft := strings.TrimSpace(a.Sft)
		if sft == "" {
			return scanBadArgs("view 为 sft_holder_tokens 须传 sft（SFT 地址）")
		}
		if strings.TrimSpace(a.TokenId) != "" {
			q.Set("token_id", strings.TrimSpace(a.TokenId))
		}
		return scanFetch(ctx, "/index/account/"+enc+"/sft/"+url.PathEscape(sft)+"/holder_token_list", q)
	default:
		return scanBadArgs("未知 view「" + a.View + "」，可用：info/token_list/owned_token_list/holder_sft_list/owned_sft_list/token_allocation_list/tx_list/sft_holder_tokens")
	}
}

// ==================== 5. explorer_token ====================

type explorerTokenArgs struct {
	Token    string `json:"token,omitempty" jsonschema:"代币地址：除 view 为 list 外必填"`
	View     string `json:"view,omitempty" jsonschema:"视图（缺省：传了 传入 token 取 info，否则 list）：list 代币分页列表 | info 代币详情（名称/符号/精度/供应/持有人数/验证/合规，按列表精确匹配） | holders 持有人列表 | transfers 转账记录 | txs 交易记录"`
	Account  string `json:"account,omitempty" jsonschema:"可选：view 为 holders 按持有人地址过滤"`
	Page     int    `json:"page,omitempty" jsonschema:"可选：页码（从 1 起，缺省 1）"`
	PageSize int    `json:"page_size,omitempty" jsonschema:"可选：每页条数（缺省 20，建议 ≤100）"`
}

func explorerTokenCall(ctx context.Context, a explorerTokenArgs) (json.RawMessage, int, string, bool) {
	token := strings.TrimSpace(a.Token)
	view := strings.ToLower(strings.TrimSpace(a.View))
	if view == "" {
		if token == "" {
			view = "list"
		} else {
			view = "info"
		}
	}
	q := scanPageParams(a.Page, a.PageSize)
	switch view {
	case "list":
		if token != "" {
			q.Set("token", token)
		}
		return scanFetch(ctx, "/index/token_list", q)
	case "info":
		if token == "" {
			return scanBadArgs("view=info 须传 token（代币地址）")
		}
		raw, code, msg, ok := scanFetch(ctx, "/index/token_list", url.Values{"token": {token}})
		if !ok {
			return nil, code, msg, false
		}
		item, found, err := scanPickExact(raw, "token", token)
		if err != nil {
			return nil, -1, "解析 scan 响应失败: " + err.Error(), false
		}
		if !found {
			return nil, 404, "scan 索引未找到该代币（可能尚未被索引）: " + token, false
		}
		return item, 0, "ok", true
	case "holders", "transfers", "txs":
		if token == "" {
			return scanBadArgs("view=" + view + " 须传 token（代币地址）")
		}
		suffix := map[string]string{"holders": "holder_list", "transfers": "transfer_list", "txs": "tx_list"}[view]
		if view == "holders" && strings.TrimSpace(a.Account) != "" {
			q.Set("account", strings.TrimSpace(a.Account))
		}
		return scanFetch(ctx, "/index/token/"+url.PathEscape(token)+"/"+suffix, q)
	default:
		return scanBadArgs("未知 view「" + a.View + "」，可用：list/info/holders/transfers/txs")
	}
}

// ==================== 6. explorer_sft ====================

type explorerSftArgs struct {
	Sft      string `json:"sft,omitempty" jsonschema:"SFT 地址：除 view 为 list 外必填"`
	View     string `json:"view,omitempty" jsonschema:"视图（缺省：传了 sft 取 info，否则 list）：list SFT 分页列表 | info SFT 详情（名称/符号/持有人/class/token/总量/转账/版税/权限，按列表精确匹配） | classes class 列表 | holders 持有人列表 | holder_stats 持有人分布 | activities 活动记录 | tokens token 列表 | class_holders 某 class 持有人（需 class） | class_tokens 某 class token 列表（需 class） | token_holders 某 token 持有人（需 token_id） | token_activities 某 token 活动（需 token_id）"`
	Class    string `json:"class,omitempty" jsonschema:"可选：class 编号（class_holders/class_tokens 必填路径参数；classes/tokens 作 class_id 过滤）"`
	TokenId  string `json:"token_id,omitempty" jsonschema:"可选：token id（token_holders/token_activities 必填路径参数；tokens/class_tokens 作过滤）"`
	Holder   string `json:"holder,omitempty" jsonschema:"可选：按持有人地址过滤（holders/class_holders/token_holders）"`
	Page     int    `json:"page,omitempty" jsonschema:"可选：页码（从 1 起，缺省 1）"`
	PageSize int    `json:"page_size,omitempty" jsonschema:"可选：每页条数（缺省 20，建议 ≤100）"`
}

func explorerSftCall(ctx context.Context, a explorerSftArgs) (json.RawMessage, int, string, bool) {
	sft := strings.TrimSpace(a.Sft)
	view := strings.ToLower(strings.TrimSpace(a.View))
	if view == "" {
		if sft == "" {
			view = "list"
		} else {
			view = "info"
		}
	}
	classID := strings.TrimSpace(a.Class)
	tokenID := strings.TrimSpace(a.TokenId)
	holder := strings.TrimSpace(a.Holder)
	q := scanPageParams(a.Page, a.PageSize)
	escSft := url.PathEscape(sft)
	base := "/index/sft/" + escSft
	switch view {
	case "list":
		if sft != "" {
			q.Set("sft", sft)
		}
		return scanFetch(ctx, "/index/sft_list", q)
	case "info":
		if sft == "" {
			return scanBadArgs("view=info 须传 sft（SFT 地址）")
		}
		raw, code, msg, ok := scanFetch(ctx, "/index/sft_list", url.Values{"sft": {sft}})
		if !ok {
			return nil, code, msg, false
		}
		item, found, err := scanPickExact(raw, "sft", sft)
		if err != nil {
			return nil, -1, "解析 scan 响应失败: " + err.Error(), false
		}
		if !found {
			return nil, 404, "scan 索引未找到该 SFT（可能尚未被索引）: " + sft, false
		}
		return item, 0, "ok", true
	case "classes", "holders", "holder_stats", "activities", "tokens":
		if sft == "" {
			return scanBadArgs("view=" + view + " 须传 sft（SFT 地址）")
		}
		switch view {
		case "classes":
			if classID != "" {
				q.Set("class_id", classID)
			}
			return scanFetch(ctx, base+"/class_list", q)
		case "holders":
			if holder != "" {
				q.Set("holder", holder)
			}
			return scanFetch(ctx, base+"/holder_list", q)
		case "holder_stats":
			return scanFetch(ctx, base+"/holder_stats", nil)
		case "activities":
			return scanFetch(ctx, base+"/activity_list", q)
		case "tokens":
			if classID != "" {
				q.Set("class_id", classID)
			}
			if tokenID != "" {
				q.Set("token_id", tokenID)
			}
			return scanFetch(ctx, base+"/token_list", q)
		}
	case "class_holders", "class_tokens":
		if sft == "" {
			return scanBadArgs("view=" + view + " 须传 sft（SFT 地址）")
		}
		if classID == "" || !scanDigits(classID) {
			return scanBadArgs("view=" + view + " 须传 class（十进制 class 编号）")
		}
		sub := map[string]string{"class_holders": "holder_list", "class_tokens": "token_list"}[view]
		if view == "class_holders" && holder != "" {
			q.Set("holder", holder)
		}
		if view == "class_tokens" && tokenID != "" {
			q.Set("token_id", tokenID)
		}
		return scanFetch(ctx, base+"/class/"+classID+"/"+sub, q)
	case "token_holders", "token_activities":
		if sft == "" {
			return scanBadArgs("view=" + view + " 须传 sft（SFT 地址）")
		}
		if tokenID == "" || !scanDigits(tokenID) {
			return scanBadArgs("view=" + view + " 须传 token_id（十进制 token 编号）")
		}
		sub := map[string]string{"token_holders": "holder_list", "token_activities": "activity_list"}[view]
		if view == "token_holders" && holder != "" {
			q.Set("holder", holder)
		}
		return scanFetch(ctx, base+"/token/"+tokenID+"/"+sub, q)
	}
	return scanBadArgs("未知 view「" + a.View + "」，可用：list/info/classes/holders/holder_stats/activities/tokens/class_holders/class_tokens/token_holders/token_activities")
}

// ==================== 7. explorer_validators ====================

type explorerValidatorsArgs struct {
	View     string `json:"view,omitempty" jsonschema:"视图（缺省 overview）：overview 概览（活跃/待定数量、当前 epoch、轮换倒计时、质押总量） | active 活跃验证者分页列表 | pending 待定验证者分页列表"`
	Page     int    `json:"page,omitempty" jsonschema:"可选：页码（从 1 起，缺省 1）"`
	PageSize int    `json:"page_size,omitempty" jsonschema:"可选：每页条数（缺省 20，建议 ≤100）"`
}

func explorerValidatorsCall(ctx context.Context, a explorerValidatorsArgs) (json.RawMessage, int, string, bool) {
	view := strings.ToLower(strings.TrimSpace(a.View))
	if view == "" {
		view = "overview"
	}
	switch view {
	case "overview":
		return scanFetch(ctx, "/index/validator/overview", nil)
	case "active":
		return scanFetch(ctx, "/index/validator/active_list", scanPageParams(a.Page, a.PageSize))
	case "pending":
		return scanFetch(ctx, "/index/validator/pending_list", scanPageParams(a.Page, a.PageSize))
	default:
		return scanBadArgs("未知 view「" + a.View + "」，可用：overview/active/pending")
	}
}

// ==================== 8. explorer_did ====================

type explorerDidArgs struct {
	View     string `json:"view,omitempty" jsonschema:"视图（缺省 overview）：overview DID 统计（总量/已验证） | vc_orgs VC 组织分页列表（角色、凭证 schema、DID 状态）"`
	Account  string `json:"account,omitempty" jsonschema:"可选：view 为 vc_orgs 按账户地址过滤"`
	Page     int    `json:"page,omitempty" jsonschema:"可选：页码（从 1 起，缺省 1）"`
	PageSize int    `json:"page_size,omitempty" jsonschema:"可选：每页条数（缺省 20，建议 ≤100）"`
}

func explorerDidCall(ctx context.Context, a explorerDidArgs) (json.RawMessage, int, string, bool) {
	view := strings.ToLower(strings.TrimSpace(a.View))
	if view == "" {
		view = "overview"
	}
	switch view {
	case "overview":
		return scanFetch(ctx, "/index/did/overview", nil)
	case "vc_orgs":
		q := scanPageParams(a.Page, a.PageSize)
		if strings.TrimSpace(a.Account) != "" {
			q.Set("account", strings.TrimSpace(a.Account))
		}
		return scanFetch(ctx, "/index/did/vc_org_list", q)
	default:
		return scanBadArgs("未知 view「" + a.View + "」，可用：overview/vc_orgs")
	}
}

// ==================== 9. explorer_list ====================

type explorerListArgs struct {
	Type        string `json:"type,omitempty" jsonschema:"列表类型（缺省 tx）：tx 交易分页列表（可按 block_height 过滤） | onchain_accounts 链上账户分页列表（可按 account 过滤） | mil_holders MIL 持有人分页列表（可按 account 过滤）"`
	BlockHeight string `json:"block_height,omitempty" jsonschema:"可选：type 为 tx 按区块高度过滤（十进制整数）"`
	Account     string `json:"account,omitempty" jsonschema:"可选：type 为 onchain_accounts/mil_holders 按账户地址过滤"`
	Page        int    `json:"page,omitempty" jsonschema:"可选：页码（从 1 起，缺省 1）"`
	PageSize    int    `json:"page_size,omitempty" jsonschema:"可选：每页条数（缺省 20，建议 ≤100）"`
}

func explorerListCall(ctx context.Context, a explorerListArgs) (json.RawMessage, int, string, bool) {
	typ := strings.ToLower(strings.TrimSpace(a.Type))
	if typ == "" {
		typ = "tx"
	}
	q := scanPageParams(a.Page, a.PageSize)
	switch typ {
	case "tx":
		if bh := strings.TrimSpace(a.BlockHeight); bh != "" {
			if !scanDigits(bh) {
				return scanBadArgs("block_height 须为十进制非负整数")
			}
			q.Set("block_height", bh)
		}
		return scanFetch(ctx, "/index/tx_list", q)
	case "onchain_accounts":
		if acc := strings.TrimSpace(a.Account); acc != "" {
			q.Set("account", acc)
		}
		return scanFetch(ctx, "/index/on_chain_account_list", q)
	case "mil_holders":
		if acc := strings.TrimSpace(a.Account); acc != "" {
			q.Set("account", acc)
		}
		return scanFetch(ctx, "/index/mil_holder_list", q)
	default:
		return scanBadArgs("未知 type「" + a.Type + "」，可用：tx/onchain_accounts/mil_holders")
	}
}

// registerExplorerTools 注册「链上浏览」scan 索引工具组（9 个，只读）。
func registerExplorerTools(srv *mcp.Server) {
	registerScanTool[explorerOverviewArgs](srv, "explorer_overview",
		"链上数据总览（scan 索引，只读）：全链交易/区块/账户统计与 TPS 峰值、TPS 曲线、代币/SFT/交易/账户/验证者/DID 概览及日增统计；按 part 选口径，缺省 home",
		"/index/home_overview", explorerOverviewCall)
	registerScanTool[explorerSearchArgs](srv, "explorer_search",
		"链上全局搜索（scan 索引，只读）：按地址/别名/代币或 SFT 地址/交易哈希/区块高度等关键词，一次返回命中的代币、账户、SFT、区块高度与交易哈希",
		"/index/search/{search}", explorerSearchCall)
	registerScanTool[explorerBlockArgs](srv, "explorer_block",
		"区块详情（scan 索引，只读）：交易数/成功失败数/转账数/gas 用量 + 区块头（高度、epoch、slot、hash、父哈希、时间）；区块内交易用 explorer_list（type 传 tx、block_height 传同高度）",
		"/index/block/{block}", explorerBlockCall)
	registerScanTool[explorerAccountArgs](srv, "explorer_account",
		"账户链上画像（scan 索引，只读）：概况（余额、交易数、首末交易、合规、RPC 别名/头像/DID）及子列表——持有或发行的代币与 SFT、代币归属锁仓、交易记录、某 SFT 下持有的 token；按 view 切换",
		"/index/account/{account}", explorerAccountCall)
	registerScanTool[explorerTokenArgs](srv, "explorer_token",
		"代币浏览（scan 索引，只读）：代币分页列表、单代币详情（元数据/供应/持有人数/验证/合规）、持有人列表、转账记录、交易记录；按 view 切换（传 token 缺省 info，不传缺省 list）",
		"/index/token/{token}/*", explorerTokenCall)
	registerScanTool[explorerSftArgs](srv, "explorer_sft",
		"SFT 浏览（scan 索引，只读）：SFT 分页列表与详情（元数据/版税/权限）、class 与 token 列表、持有人及分布、活动记录、class/token 维度下钻；按 view 切换（传 sft 缺省 info，不传缺省 list）",
		"/index/sft/{sft}/*", explorerSftCall)
	registerScanTool[explorerValidatorsArgs](srv, "explorer_validators",
		"验证者浏览（scan 索引，只读）：验证者概览（活跃/待定数量、当前 epoch、轮换倒计时、质押总量）及活跃/待定验证者分页列表（质押量、委托人数、APY、佣金率、加入 epoch 等）",
		"/index/validator/*", explorerValidatorsCall)
	registerScanTool[explorerDidArgs](srv, "explorer_did",
		"DID 与 VC 组织浏览（scan 索引，只读）：DID 统计概览（总量/已验证）及 VC 组织分页列表（角色、凭证 schema、DID 状态）",
		"/index/did/*", explorerDidCall)
	registerScanTool[explorerListArgs](srv, "explorer_list",
		"链上全局分页列表（scan 索引，只读）：交易列表（可按区块高度）、链上账户列表、MIL 持有人列表；按 type 切换，缺省 tx",
		"/index/tx_list", explorerListCall)
}
