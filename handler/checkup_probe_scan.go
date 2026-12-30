package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ==================== 体检中心:L1 scan 索引探测表 ====================
// 43 条路径与 scan 的 openapi.json 一一对齐(实时路径前缀 /index/,
// openapi 文档里写的是 /api/index/...,实际服务去掉 /api)。
// 除 /index/token/batch_list 是 POST(JSON body {token_list:[...]})外全部 GET。
// 探测规则:失败或命中已知抖动模式 → 间隔 1s 重试 1 次;
//   - 首次成功 → pass
//   - 首次失败/抖动、重试成功 → warn/flaky
//   - 两次都失败但命中已知抖动模式 → warn/flaky
//   - 两次都失败且非已知抖动 → fail/api_error
//   - 缺少样本 → skip(证据写原因)

const (
	checkupDefaultScanBase  = "https://scan.milonlabs.com/scan-api"
	checkupScanMaxBody      = 8 << 20
	checkupScanProbeConc    = 6
	checkupScanProbeTimeout = 8 * time.Second
)

// checkupScanRetryDelay 失败重试间隔(var:测试可缩到 1ms)。
var checkupScanRetryDelay = 1 * time.Second

// checkupScanBase 取 scan 基址:MILON_SCAN_API_BASE 优先(与 mcpserver explorer 同源约定)。
func checkupScanBase() string {
	if v := strings.TrimSpace(os.Getenv("MILON_SCAN_API_BASE")); v != "" {
		return strings.TrimRight(v, "/")
	}
	return checkupDefaultScanBase
}

var checkupScanHTTPClient = &http.Client{Timeout: 12 * time.Second}

// checkupScanResp 单次探测结果。Code 为 scan 业务码(或 HTTP 状态码 / -1);
// Raw 是 data 字段的原始字节(未解成 float64,保留大整数原文)。
type checkupScanResp struct {
	HTTPStatus int
	Code       int
	ErrMsg     string
	Raw        json.RawMessage
	Transport  string // 传输层错误描述(空=无)
	LatencyMs  int64  // 耗时(由探测调用方回填)
}

func checkupSnippet(raw []byte) string {
	s := strings.TrimSpace(string(raw))
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}

// checkupScanRequest 发一次请求(不重试)。params 会自动附加 _t 时间戳防缓存。
func checkupScanRequest(ctx context.Context, base, method, path string, params url.Values, body []byte) checkupScanResp {
	u := base + path
	q := url.Values{}
	for k, vv := range params {
		for _, v := range vv {
			q.Add(k, v)
		}
	}
	q.Set("_t", strconv.FormatInt(checkupNow(), 10))
	u += "?" + q.Encode()

	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return checkupScanResp{HTTPStatus: 0, Code: -1, Transport: err.Error()}
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := checkupScanHTTPClient.Do(req)
	if err != nil {
		return checkupScanResp{HTTPStatus: 0, Code: -1, Transport: err.Error()}
	}
	defer resp.Body.Close()
	raw, rerr := io.ReadAll(io.LimitReader(resp.Body, checkupScanMaxBody))
	if rerr != nil {
		return checkupScanResp{HTTPStatus: resp.StatusCode, Code: -1, Transport: rerr.Error()}
	}
	out := checkupScanResp{HTTPStatus: resp.StatusCode, Raw: raw}
	var env struct {
		Code   int             `json:"code"`
		ErrMsg string          `json:"err_msg"`
		Data   json.RawMessage `json:"data"`
	}
	if json.Unmarshal(raw, &env) == nil {
		out.Code = env.Code
		out.ErrMsg = env.ErrMsg
		out.Raw = env.Data
	} else if resp.StatusCode >= 400 {
		out.Code = resp.StatusCode
		out.ErrMsg = checkupSnippet(raw)
	} else {
		out.Code = -1
		out.ErrMsg = "响应不是合法 JSON: " + checkupSnippet(raw)
	}
	return out
}

// scanProbeSpec 一条 scan 路径的探测定义。
type scanProbeSpec struct {
	Path   string            `json:"path"`
	Method string            `json:"method,omitempty"` // 空=GET
	Needs  []string          `json:"needs,omitempty"`  // account/token/sft/class/sft_token/tx/block/search
	Query  map[string]string `json:"query,omitempty"`
	Body   string            `json:"body,omitempty"` // POST body 模板,支持 {token}
}

func checkupListQuery() map[string]string {
	return map[string]string{"page": "1", "page_size": "10"}
}

func checkupListParams() url.Values {
	return url.Values{"page": {"1"}, "page_size": {"10"}}
}

// scanProbeCatalog 43 条,与 scan openapi.json 对齐(测试断言条数)。
var scanProbeCatalog = []scanProbeSpec{
	{Path: "/index/account/overview"},
	{Path: "/index/account/{account}", Needs: []string{"account"}},
	{Path: "/index/account/{account}/holder_sft_list", Needs: []string{"account"}, Query: checkupListQuery()},
	{Path: "/index/account/{account}/owned_sft_list", Needs: []string{"account"}, Query: checkupListQuery()},
	{Path: "/index/account/{account}/owned_token_list", Needs: []string{"account"}, Query: checkupListQuery()},
	{Path: "/index/account/{account}/sft/{sft}/holder_token_list", Needs: []string{"account", "sft"}, Query: checkupListQuery()},
	{Path: "/index/account/{account}/token_allocation_list", Needs: []string{"account"}, Query: checkupListQuery()},
	{Path: "/index/account/{account}/token_list", Needs: []string{"account"}, Query: checkupListQuery()},
	{Path: "/index/account/{account}/tx_list", Needs: []string{"account"}, Query: checkupListQuery()},
	{Path: "/index/block/{block}", Needs: []string{"block"}},
	{Path: "/index/did/overview"},
	{Path: "/index/did/vc_org_list", Query: checkupListQuery()},
	{Path: "/index/home_overview"},
	{Path: "/index/home_tps"},
	{Path: "/index/mil_holder_list", Query: checkupListQuery()},
	{Path: "/index/on_chain_account_list", Query: checkupListQuery()},
	{Path: "/index/search/{search}", Needs: []string{"search"}},
	{Path: "/index/sft/token_amount_date_stats"},
	{Path: "/index/sft/overview"},
	{Path: "/index/sft/{sft}/activity_list", Needs: []string{"sft"}, Query: checkupListQuery()},
	{Path: "/index/sft/{sft}/holder_list", Needs: []string{"sft"}, Query: checkupListQuery()},
	{Path: "/index/sft/{sft}/holder_stats", Needs: []string{"sft"}},
	{Path: "/index/sft/{sft}/class/{class}/holder_list", Needs: []string{"sft", "class"}, Query: checkupListQuery()},
	{Path: "/index/sft/{sft}/class/{class}/token_list", Needs: []string{"sft", "class"}, Query: checkupListQuery()},
	{Path: "/index/sft/{sft}/class_list", Needs: []string{"sft"}, Query: checkupListQuery()},
	{Path: "/index/sft/{sft}/token/{sft_token}/activity_list", Needs: []string{"sft", "sft_token"}, Query: checkupListQuery()},
	{Path: "/index/sft/{sft}/token/{sft_token}/holder_list", Needs: []string{"sft", "sft_token"}, Query: checkupListQuery()},
	{Path: "/index/sft/{sft}/token_list", Needs: []string{"sft"}, Query: checkupListQuery()},
	{Path: "/index/sft_list", Query: checkupListQuery()},
	{Path: "/index/token/batch_list", Method: "POST", Needs: []string{"token"}, Body: `{"token_list":["{token}"]}`},
	{Path: "/index/token/date_stats"},
	{Path: "/index/token/overview"},
	{Path: "/index/token/transfer_date_stats"},
	{Path: "/index/token/{token}/holder_list", Needs: []string{"token"}, Query: checkupListQuery()},
	{Path: "/index/token/{token}/transfer_list", Needs: []string{"token"}, Query: checkupListQuery()},
	{Path: "/index/token/{token}/tx_list", Needs: []string{"token"}, Query: checkupListQuery()},
	{Path: "/index/token_list", Query: checkupListQuery()},
	{Path: "/index/tx/date_stats"},
	{Path: "/index/tx/overview"},
	{Path: "/index/tx_list", Query: checkupListQuery()},
	{Path: "/index/validator/active_list", Query: checkupListQuery()},
	{Path: "/index/validator/overview"},
	{Path: "/index/validator/pending_list", Query: checkupListQuery()},
}

// checkupProbeSamples 探测用的样本对象(来自本地播种账号本 + scan 自举)。
type checkupProbeSamples struct {
	Account  string
	Token    string
	SFT      string
	Class    string
	SFTToken string
	Tx       string
	Block    string
	Search   string
}

func (s checkupProbeSamples) value(kind string) string {
	switch kind {
	case "account":
		return s.Account
	case "token":
		return s.Token
	case "sft":
		return s.SFT
	case "class":
		return s.Class
	case "sft_token":
		return s.SFTToken
	case "tx":
		return s.Tx
	case "block":
		return s.Block
	case "search":
		return s.Search
	}
	return ""
}

// checkupSampleSeedAccount 从最新播种数据集的账号本里取一个账户地址(优先 admin)。
func checkupSampleSeedAccount() string {
	reg := loadSeedDatasetRegistry(seedDatasetRegistryPath)
	if len(reg) == 0 {
		return ""
	}
	ids := make([]string, 0, len(reg))
	for id := range reg {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		if reg[ids[i]].CreatedAt != reg[ids[j]].CreatedAt {
			return reg[ids[i]].CreatedAt > reg[ids[j]].CreatedAt
		}
		return ids[i] < ids[j]
	})
	for _, id := range ids {
		rows := loadAccountSnapshot(seedAccountBookDir, id)
		fallback := ""
		for _, r := range rows {
			if r.Address == "" {
				continue
			}
			if strings.Contains(strings.ToLower(r.Name), "admin") {
				return r.Address
			}
			if fallback == "" {
				fallback = r.Address
			}
		}
		if fallback != "" {
			return fallback
		}
	}
	return ""
}

// collectProbeSamples 组装样本:账号优先取本地账号本,其余从 scan 列表自举。
func collectProbeSamples(ctx context.Context, cc *checkupCtx) checkupProbeSamples {
	s := checkupProbeSamples{}
	s.Account = checkupSampleSeedAccount()
	if cc != nil && cc.MC != nil {
		if _, h, _, _, err := chainHeadInfo(cc.MC); err == nil && h > 0 {
			s.Block = strconv.FormatUint(h, 10)
		}
	}
	base := checkupScanBase()

	if r := checkupScanRequest(ctx, base, "GET", "/index/token_list", checkupListParams(), nil); r.Code == 0 {
		var d struct {
			List []struct {
				Token string `json:"token"`
				Owner string `json:"owner"`
			} `json:"list"`
		}
		if json.Unmarshal(r.Raw, &d) == nil {
			for _, it := range d.List {
				if s.Token == "" && it.Token != "" {
					s.Token = it.Token
				}
				if s.Account == "" && it.Owner != "" {
					s.Account = it.Owner
				}
			}
		}
	}
	if r := checkupScanRequest(ctx, base, "GET", "/index/sft_list", checkupListParams(), nil); r.Code == 0 {
		var d struct {
			List []struct {
				SFT   string `json:"sft"`
				Owner string `json:"owner"`
			} `json:"list"`
		}
		if json.Unmarshal(r.Raw, &d) == nil {
			for _, it := range d.List {
				if s.SFT == "" && it.SFT != "" {
					s.SFT = it.SFT
				}
				if s.Account == "" && it.Owner != "" {
					s.Account = it.Owner
				}
			}
		}
	}
	if s.SFT != "" {
		esc := url.PathEscape(s.SFT)
		if r := checkupScanRequest(ctx, base, "GET", "/index/sft/"+esc+"/class_list", checkupListParams(), nil); r.Code == 0 {
			var d struct {
				List []struct {
					ClassID int64 `json:"class_id"`
				} `json:"list"`
			}
			if json.Unmarshal(r.Raw, &d) == nil && len(d.List) > 0 {
				s.Class = strconv.FormatInt(d.List[0].ClassID, 10)
			}
		}
		if r := checkupScanRequest(ctx, base, "GET", "/index/sft/"+esc+"/token_list", checkupListParams(), nil); r.Code == 0 {
			var d struct {
				List []struct {
					TokenID int64 `json:"token_id"`
				} `json:"list"`
			}
			if json.Unmarshal(r.Raw, &d) == nil && len(d.List) > 0 {
				s.SFTToken = strconv.FormatInt(d.List[0].TokenID, 10)
			}
		}
	}
	if s.Search == "" {
		s.Search = s.Account
	}
	return s
}

// probeOneScanSpec 探测单条 scan 路径(含 1 次重试与抖动分类)。
func probeOneScanSpec(ctx context.Context, base string, spec scanProbeSpec, s checkupProbeSamples) CheckupItem {
	method := spec.Method
	if method == "" {
		method = "GET"
	}
	it := CheckupItem{
		ID:    "L1.probe." + spec.Path,
		Layer: "L1",
		Group: "scan",
		Title: "scan " + method + " " + spec.Path,
	}

	path := spec.Path
	var missing []string
	for _, need := range spec.Needs {
		val := s.value(need)
		if val == "" {
			missing = append(missing, need)
			continue
		}
		path = strings.ReplaceAll(path, "{"+need+"}", url.PathEscape(val))
	}
	if len(missing) > 0 {
		it.Status = CheckupStatusSkip
		it.Conclusion = "缺少样本(" + strings.Join(missing, ",") + "),跳过探测"
		it.Evidence = map[string]any{"path": spec.Path, "missing": missing}
		return it
	}

	params := url.Values{}
	for k, v := range spec.Query {
		params.Set(k, v)
	}
	var body []byte
	if spec.Body != "" {
		body = []byte(strings.ReplaceAll(spec.Body, "{token}", s.Token))
	}

	pctx, cancel := context.WithTimeout(ctx, checkupScanProbeTimeout)
	defer cancel()

	isOK := func(r checkupScanResp) bool {
		return r.HTTPStatus >= 200 && r.HTTPStatus < 300 && r.Code == 0 && r.Transport == "" &&
			detectFlakyPattern(spec.Path, r.HTTPStatus, r.Code, r.Raw) == ""
	}
	respEvidence := func(r checkupScanResp, pattern string) map[string]any {
		ev := map[string]any{
			"path": spec.Path, "method": method, "httpStatus": r.HTTPStatus,
			"code": r.Code, "latencyMs": r.LatencyMs, "pattern": pattern,
		}
		msg := r.ErrMsg
		if r.Transport != "" {
			msg = r.Transport
		}
		if msg != "" {
			ev["errMsg"] = checkupSnippet([]byte(msg))
		}
		return ev
	}

	start := time.Now()
	r1 := checkupScanRequest(pctx, base, method, path, params, body)
	p1 := detectFlakyPattern(spec.Path, r1.HTTPStatus, r1.Code, r1.Raw)
	r1.LatencyMs = time.Since(start).Milliseconds()
	ev := respEvidence(r1, p1)
	it.Evidence = ev

	if isOK(r1) {
		it.Status = CheckupStatusPass
		it.Conclusion = "正常"
		return it
	}

	// 首次失败/抖动 → 间隔 1s 重试 1 次
	select {
	case <-time.After(checkupScanRetryDelay):
	case <-pctx.Done():
	}
	r2 := checkupScanRequest(pctx, base, method, path, params, body)
	p2 := detectFlakyPattern(spec.Path, r2.HTTPStatus, r2.Code, r2.Raw)
	r2.LatencyMs = time.Since(start).Milliseconds()
	firstCopy := map[string]any{}
	for k, v := range ev {
		firstCopy[k] = v
	}
	it.Evidence["attempts"] = 2
	it.Evidence["latencyMs"] = r2.LatencyMs
	it.Evidence["first"] = firstCopy
	if msg := r2.ErrMsg; msg != "" {
		it.Evidence["errMsg"] = checkupSnippet([]byte(msg))
	}
	if r2.Transport != "" {
		it.Evidence["errMsg"] = r2.Transport
	}
	it.Evidence["httpStatus"] = r2.HTTPStatus
	it.Evidence["code"] = r2.Code
	it.Evidence["pattern"] = p2

	if isOK(r2) {
		it.Status = CheckupStatusWarn
		it.Category = CheckupCatFlaky
		it.Conclusion = "首次异常、重试通过(抖动)"
		return it
	}
	pattern := p2
	if pattern == "" {
		pattern = p1
	}
	if pattern != "" {
		it.Status = CheckupStatusWarn
		it.Category = CheckupCatFlaky
		it.Conclusion = "命中已知抖动模式: " + pattern
		return it
	}
	it.Status = CheckupStatusFail
	it.Category = CheckupCatAPIError
	if r2.Transport != "" {
		it.Conclusion = "请求失败: " + r2.Transport
	} else {
		it.Conclusion = "HTTP " + strconv.Itoa(r2.HTTPStatus) + " / code=" + strconv.Itoa(r2.Code) + " " + checkupSnippet([]byte(r2.ErrMsg))
	}
	return it
}

// probeScanCatalog 并发探测目录全部 43 条(并发 6,结果按目录顺序返回)。
func probeScanCatalog(ctx context.Context, cc *checkupCtx) []CheckupItem {
	base := checkupScanBase()
	samples := collectProbeSamples(ctx, cc)
	items := make([]CheckupItem, len(scanProbeCatalog))
	sem := make(chan struct{}, checkupScanProbeConc)
	var wg sync.WaitGroup
	for i, spec := range scanProbeCatalog {
		wg.Add(1)
		go func(i int, spec scanProbeSpec) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			items[i] = probeOneScanSpec(ctx, base, spec, samples)
		}(i, spec)
	}
	wg.Wait()
	return items
}

// runCheckupL1 L1 接口体检:scan 43 路径 + 本地关键端点 + MCP 冒烟。
func runCheckupL1(cc *checkupCtx) []CheckupItem {
	ctx := context.Background()
	if cc != nil && cc.Ctx != nil {
		ctx = cc.Ctx
	}
	items := probeScanCatalog(ctx, cc)
	items = append(items, probeLocalEndpoints(ctx)...)
	items = append(items, probeMCPTools(ctx)...)
	return items
}

func init() {
	registerCheckupLayer(checkupLayerDef{
		Layer: "L1", Title: "接口体检", DefaultScheduled: true,
		Fn: runCheckupL1,
	})
}
