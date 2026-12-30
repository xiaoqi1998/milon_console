package mcpserver

// explorer_test.go —— scan 索引只读工具组（explorer_*）的映射/信封/重试/参数校验测试。
// 用 MILON_SCAN_API_BASE 把 explorer 工具指向 httptest 假 scan 服务，不触外网。

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func setupScanFake(t *testing.T, h http.HandlerFunc) (string, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	scan := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.URL.RequestURI())
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		h(w, r)
	}))
	t.Cleanup(scan.Close)
	t.Setenv("MILON_SCAN_API_BASE", scan.URL+"/scan-api")
	front := mcpHTTPServer(t, "")
	return front.URL, &seen
}

func callExplorerTool(t *testing.T, frontURL, name string, args map[string]any) map[string]any {
	t.Helper()
	out := rpcCall(t, frontURL, "tools/call", map[string]any{"name": name, "arguments": args})
	res, _ := out["result"].(map[string]any)
	if res == nil {
		t.Fatalf("%s: 无 result: %v", name, out)
	}
	return res
}

func resultText(t *testing.T, res map[string]any) string {
	t.Helper()
	content, _ := res["content"].([]any)
	if len(content) == 0 {
		t.Fatalf("无 content: %v", res)
	}
	first, _ := content[0].(map[string]any)
	txt, _ := first["text"].(string)
	return txt
}

func resultEnvelope(t *testing.T, res map[string]any) map[string]any {
	t.Helper()
	env, _ := res["structuredContent"].(map[string]any)
	if env == nil {
		t.Fatalf("缺 structuredContent: %v", res)
	}
	return env
}

const (
	testScanToken = "M11on1111111111111111111111"
	testScanSft   = "mcHTkjhFRxzEUDMd7rwB6yNVkwA"
	testScanAcct  = "hWLoJ6APAjPNoueZ7pdiaSJPpKb"
)

// defaultScanHandler：token_list/sft_list 带过滤参数时返回含诱饵项的列表（测精确匹配），
// 其余路径回带大整数的固定 data（测字节透传不丢精度）。
func defaultScanHandler(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	q := r.URL.Query()
	if strings.HasSuffix(path, "/index/token_list") && q.Get("token") != "" {
		_, _ = w.Write([]byte(`{"code":0,"data":{"total":2,"list":[` +
			`{"token":"OtherTokenAddr","rpc_token_metadata":{"name":"Decoy"}},` +
			`{"token":"` + testScanToken + `","rpc_token_metadata":{"name":"Milon","symbol":"MIL","decimals":6},"rpc_token_supply":60001004136000000}]}}`))
		return
	}
	if strings.HasSuffix(path, "/index/sft_list") && q.Get("sft") != "" {
		_, _ = w.Write([]byte(`{"code":0,"data":{"total":2,"list":[` +
			`{"sft":"OtherSftAddr","sft_metadata":{"name":"Decoy"}},` +
			`{"sft":"` + testScanSft + `","sft_metadata":{"name":"Seed Set 10","symbol":"SS10"},"class_count":10,"token_count":203,"big":60001004136000000}]}}`))
		return
	}
	_, _ = w.Write([]byte(`{"code":0,"data":{"ok":true,"big":60001004136000000}}`))
}

func TestScanAPIBase(t *testing.T) {
	t.Setenv("MILON_SCAN_API_BASE", "")
	if got := scanAPIBase(); got != defaultScanAPIBase {
		t.Fatalf("默认基址=%q want %q", got, defaultScanAPIBase)
	}
	t.Setenv("MILON_SCAN_API_BASE", "http://example.test/scan-api/")
	if got := scanAPIBase(); got != "http://example.test/scan-api" {
		t.Fatalf("env 覆盖后=%q（尾部斜杠应裁掉）", got)
	}
}

func TestExplorerScanRouting(t *testing.T) {
	front, seen := setupScanFake(t, defaultScanHandler)

	cases := []struct {
		tool string
		args map[string]any
		want string
	}{
		// 总览：part 路由 + min/day 透传
		{"explorer_overview", map[string]any{}, "/scan-api/index/home_overview"},
		{"explorer_overview", map[string]any{"part": "tps", "min": 15}, "/scan-api/index/home_tps?min=15"},
		{"explorer_overview", map[string]any{"part": "token"}, "/scan-api/index/token/overview"},
		{"explorer_overview", map[string]any{"part": "sft"}, "/scan-api/index/sft/overview"},
		{"explorer_overview", map[string]any{"part": "tx"}, "/scan-api/index/tx/overview"},
		{"explorer_overview", map[string]any{"part": "account"}, "/scan-api/index/account/overview"},
		{"explorer_overview", map[string]any{"part": "validator"}, "/scan-api/index/validator/overview"},
		{"explorer_overview", map[string]any{"part": "did"}, "/scan-api/index/did/overview"},
		{"explorer_overview", map[string]any{"part": "tx_daily", "day": "2026-12-15"}, "/scan-api/index/tx/date_stats?day=2026-12-15"},
		{"explorer_overview", map[string]any{"part": "token_daily"}, "/scan-api/index/token/date_stats"},
		{"explorer_overview", map[string]any{"part": "transfer_daily"}, "/scan-api/index/token/transfer_date_stats"},
		{"explorer_overview", map[string]any{"part": "sft_token_daily", "day": "2026-12-30"}, "/scan-api/index/sft/token_amount_date_stats?day=2026-12-30"},
		// 搜索 / 区块
		{"explorer_search", map[string]any{"q": "seed-admin"}, "/scan-api/index/search/seed-admin"},
		{"explorer_block", map[string]any{"height": "123"}, "/scan-api/index/block/123"},
		// 账户画像与子列表
		{"explorer_account", map[string]any{"address": testScanAcct}, "/scan-api/index/account/" + testScanAcct},
		{"explorer_account", map[string]any{"address": testScanAcct, "view": "token_list", "token": testScanToken, "page": 2, "page_size": 10},
			"/scan-api/index/account/" + testScanAcct + "/token_list?page=2&page_size=10&token=" + testScanToken},
		{"explorer_account", map[string]any{"address": testScanAcct, "view": "owned_token_list"}, "/scan-api/index/account/" + testScanAcct + "/owned_token_list"},
		{"explorer_account", map[string]any{"address": testScanAcct, "view": "holder_sft_list", "sft": testScanSft},
			"/scan-api/index/account/" + testScanAcct + "/holder_sft_list?sft=" + testScanSft},
		{"explorer_account", map[string]any{"address": testScanAcct, "view": "owned_sft_list"}, "/scan-api/index/account/" + testScanAcct + "/owned_sft_list"},
		{"explorer_account", map[string]any{"address": testScanAcct, "view": "token_allocation_list", "token": testScanToken},
			"/scan-api/index/account/" + testScanAcct + "/token_allocation_list?token=" + testScanToken},
		{"explorer_account", map[string]any{"address": testScanAcct, "view": "tx_list", "page": 3}, "/scan-api/index/account/" + testScanAcct + "/tx_list?page=3"},
		{"explorer_account", map[string]any{"address": testScanAcct, "view": "sft_holder_tokens", "sft": testScanSft, "token_id": "215"},
			"/scan-api/index/account/" + testScanAcct + "/sft/" + testScanSft + "/holder_token_list?token_id=215"},
		// 代币
		{"explorer_token", map[string]any{}, "/scan-api/index/token_list"},
		{"explorer_token", map[string]any{"view": "list", "token": testScanToken, "page": 1}, "/scan-api/index/token_list?page=1&token=" + testScanToken},
		{"explorer_token", map[string]any{"token": testScanToken}, "/scan-api/index/token_list?token=" + testScanToken},
		{"explorer_token", map[string]any{"token": testScanToken, "view": "holders", "account": testScanAcct},
			"/scan-api/index/token/" + testScanToken + "/holder_list?account=" + testScanAcct},
		{"explorer_token", map[string]any{"token": testScanToken, "view": "transfers"}, "/scan-api/index/token/" + testScanToken + "/transfer_list"},
		{"explorer_token", map[string]any{"token": testScanToken, "view": "txs"}, "/scan-api/index/token/" + testScanToken + "/tx_list"},
		// SFT
		{"explorer_sft", map[string]any{}, "/scan-api/index/sft_list"},
		{"explorer_sft", map[string]any{"view": "list", "sft": testScanSft, "page": 1}, "/scan-api/index/sft_list?page=1&sft=" + testScanSft},
		{"explorer_sft", map[string]any{"sft": testScanSft}, "/scan-api/index/sft_list?sft=" + testScanSft},
		{"explorer_sft", map[string]any{"sft": testScanSft, "view": "classes", "class": "2"}, "/scan-api/index/sft/" + testScanSft + "/class_list?class_id=2"},
		{"explorer_sft", map[string]any{"sft": testScanSft, "view": "holders", "holder": testScanAcct},
			"/scan-api/index/sft/" + testScanSft + "/holder_list?holder=" + testScanAcct},
		{"explorer_sft", map[string]any{"sft": testScanSft, "view": "holder_stats"}, "/scan-api/index/sft/" + testScanSft + "/holder_stats"},
		{"explorer_sft", map[string]any{"sft": testScanSft, "view": "activities"}, "/scan-api/index/sft/" + testScanSft + "/activity_list"},
		{"explorer_sft", map[string]any{"sft": testScanSft, "view": "tokens", "class": "1", "token_id": "215"},
			"/scan-api/index/sft/" + testScanSft + "/token_list?class_id=1&token_id=215"},
		{"explorer_sft", map[string]any{"sft": testScanSft, "view": "class_holders", "class": "3", "holder": testScanAcct},
			"/scan-api/index/sft/" + testScanSft + "/class/3/holder_list?holder=" + testScanAcct},
		{"explorer_sft", map[string]any{"sft": testScanSft, "view": "class_tokens", "class": "3"}, "/scan-api/index/sft/" + testScanSft + "/class/3/token_list"},
		{"explorer_sft", map[string]any{"sft": testScanSft, "view": "token_holders", "token_id": "215"},
			"/scan-api/index/sft/" + testScanSft + "/token/215/holder_list"},
		{"explorer_sft", map[string]any{"sft": testScanSft, "view": "token_activities", "token_id": "215"},
			"/scan-api/index/sft/" + testScanSft + "/token/215/activity_list"},
		// 验证者
		{"explorer_validators", map[string]any{}, "/scan-api/index/validator/overview"},
		{"explorer_validators", map[string]any{"view": "active", "page": 2}, "/scan-api/index/validator/active_list?page=2"},
		{"explorer_validators", map[string]any{"view": "pending"}, "/scan-api/index/validator/pending_list"},
		// DID / VC 组织
		{"explorer_did", map[string]any{}, "/scan-api/index/did/overview"},
		{"explorer_did", map[string]any{"view": "vc_orgs", "account": testScanAcct, "page": 1},
			"/scan-api/index/did/vc_org_list?account=" + testScanAcct + "&page=1"},
		// 全局列表
		{"explorer_list", map[string]any{}, "/scan-api/index/tx_list"},
		{"explorer_list", map[string]any{"type": "tx", "block_height": "9", "page": 1}, "/scan-api/index/tx_list?block_height=9&page=1"},
		{"explorer_list", map[string]any{"type": "onchain_accounts", "account": testScanAcct},
			"/scan-api/index/on_chain_account_list?account=" + testScanAcct},
		{"explorer_list", map[string]any{"type": "mil_holders", "page": 2}, "/scan-api/index/mil_holder_list?page=2"},
	}

	for i, c := range cases {
		before := len(*seen)
		res := callExplorerTool(t, front, c.tool, c.args)
		if v, _ := res["isError"].(bool); v {
			t.Errorf("case %d %s %v: 意外 isError: %s", i, c.tool, c.args, resultText(t, res))
			continue
		}
		if len(*seen) != before+1 {
			t.Errorf("case %d %s: scan 收到 %d 个请求, want 1", i, c.tool, len(*seen)-before)
			continue
		}
		if got := (*seen)[len(*seen)-1]; got != c.want {
			t.Errorf("case %d %s: 请求=%q want %q", i, c.tool, got, c.want)
		}
		env := resultEnvelope(t, res)
		if env["success"] != true || env["code"] != float64(0) || env["message"] != "ok" {
			t.Errorf("case %d %s: 信封字段不符: %v", i, c.tool, env)
		}
		if ts, _ := env["timestamp"].(string); ts == "" {
			t.Errorf("case %d %s: 缺 timestamp", i, c.tool)
		}
		// 大整数原文透传（不经 float64 变指数形态）
		if !strings.Contains(resultText(t, res), "60001004136000000") {
			t.Errorf("case %d %s: 大整数应原样保留，got=%s", i, c.tool, resultText(t, res))
		}
	}
}

func TestExplorerInfoExactMatch(t *testing.T) {
	front, seen := setupScanFake(t, defaultScanHandler)

	// token 详情：从列表里精确匹配 token，不得返回诱饵项
	res := callExplorerTool(t, front, "explorer_token", map[string]any{"token": testScanToken})
	if v, _ := res["isError"].(bool); v {
		t.Fatalf("token info 失败: %s", resultText(t, res))
	}
	txt := resultText(t, res)
	if !strings.Contains(txt, `"name":"Milon"`) || strings.Contains(txt, "Decoy") || strings.Contains(txt, "OtherTokenAddr") {
		t.Errorf("token info 应只返回精确匹配项: %s", txt)
	}
	if !strings.Contains(txt, "60001004136000000") {
		t.Errorf("token info 供应量大整数应原样保留: %s", txt)
	}

	// sft 详情：同上
	res = callExplorerTool(t, front, "explorer_sft", map[string]any{"sft": testScanSft})
	if v, _ := res["isError"].(bool); v {
		t.Fatalf("sft info 失败: %s", resultText(t, res))
	}
	txt = resultText(t, res)
	if !strings.Contains(txt, `"name":"Seed Set 10"`) || strings.Contains(txt, "Decoy") || strings.Contains(txt, "OtherSftAddr") {
		t.Errorf("sft info 应只返回精确匹配项: %s", txt)
	}
	if len(*seen) != 2 || !strings.Contains((*seen)[0], "/index/token_list?token="+testScanToken) {
		t.Errorf("info 应走列表精确匹配: %v", *seen)
	}
}

func TestExplorerScanErrors(t *testing.T) {
	// 1) scan 业务错误 code!=0 → isError + success=false + code 取 scan 原始码
	front, _ := setupScanFake(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":2082,"err_msg":"token not indexed","data":null}`))
	})
	res := callExplorerTool(t, front, "explorer_overview", map[string]any{})
	if v, _ := res["isError"].(bool); !v {
		t.Fatalf("scan code!=0 应 isError=true: %s", resultText(t, res))
	}
	env := resultEnvelope(t, res)
	if env["success"] != false || env["code"] != float64(2082) {
		t.Errorf("scan 错误信封不符: %v", env)
	}
	if msg, _ := env["message"].(string); !strings.Contains(msg, "scan 索引错误") || !strings.Contains(msg, "token not indexed") {
		t.Errorf("错误 message 应带 scan 前缀与 err_msg: %q", msg)
	}

	// 2) HTTP 5xx 连续失败 → 自动重试 1 次（共 2 次请求）后报错
	attempts := 0
	front, seen := setupScanFake(t, func(w http.ResponseWriter, r *http.Request) {
		attempts++
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("bad gateway"))
	})
	res = callExplorerTool(t, front, "explorer_block", map[string]any{"height": "1"})
	if v, _ := res["isError"].(bool); !v {
		t.Fatalf("5xx 应 isError=true: %s", resultText(t, res))
	}
	if attempts != 2 || len(*seen) != 2 {
		t.Errorf("5xx 应重试 1 次共 2 次请求, attempts=%d seen=%d", attempts, len(*seen))
	}
	if msg, _ := resultEnvelope(t, res)["message"].(string); !strings.Contains(msg, "已重试 1 次") || !strings.Contains(msg, "502") {
		t.Errorf("重试耗尽 message 应说明: %q", msg)
	}

	// 3) 首次 500、重试成功 → 成功返回
	attempts = 0
	front, seen = setupScanFake(t, func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("oops"))
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"tx_count":1}}`))
	})
	res = callExplorerTool(t, front, "explorer_block", map[string]any{"height": "1"})
	if v, _ := res["isError"].(bool); v {
		t.Fatalf("重试后应成功: %s", resultText(t, res))
	}
	if attempts != 2 || len(*seen) != 2 {
		t.Errorf("首败重试应共 2 次请求, attempts=%d", attempts)
	}

	// 4) HTTP 4xx 不重试
	attempts = 0
	front, _ = setupScanFake(t, func(w http.ResponseWriter, r *http.Request) {
		attempts++
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte("bad req"))
	})
	res = callExplorerTool(t, front, "explorer_block", map[string]any{"height": "1"})
	if v, _ := res["isError"].(bool); !v {
		t.Fatalf("4xx 应 isError=true")
	}
	if attempts != 1 {
		t.Errorf("4xx 不应重试, attempts=%d", attempts)
	}
	if msg, _ := resultEnvelope(t, res)["message"].(string); !strings.Contains(msg, "HTTP 400") {
		t.Errorf("4xx message 应带 HTTP 状态: %q", msg)
	}
}

func TestExplorerArgValidation(t *testing.T) {
	front, seen := setupScanFake(t, defaultScanHandler)

	bad := []struct {
		tool    string
		args    map[string]any
		wantMsg string
	}{
		{"explorer_overview", map[string]any{"part": "nope"}, "未知 part"},
		{"explorer_overview", map[string]any{"part": "sft_slot_daily"}, "未知 part"},
		{"explorer_block", map[string]any{"height": "abc"}, "十进制非负整数"},
		{"explorer_account", map[string]any{"address": testScanAcct, "view": "nope"}, "未知 view"},
		{"explorer_account", map[string]any{"address": testScanAcct, "view": "sft_holder_tokens"}, "须传 sft"},
		{"explorer_token", map[string]any{"view": "holders"}, "须传 token"},
		{"explorer_token", map[string]any{"view": "info"}, "须传 token"},
		{"explorer_sft", map[string]any{"view": "class_holders", "sft": testScanSft}, "须传 class"},
		{"explorer_sft", map[string]any{"view": "class_tokens", "sft": testScanSft, "class": "abc"}, "十进制 class 编号"},
		{"explorer_sft", map[string]any{"view": "slots", "sft": testScanSft}, "未知 view"},
		{"explorer_sft", map[string]any{"view": "token_holders", "sft": testScanSft, "token_id": "x"}, "须传 token_id"},
		{"explorer_sft", map[string]any{"view": "holders"}, "须传 sft"},
		{"explorer_validators", map[string]any{"view": "nope"}, "未知 view"},
		{"explorer_did", map[string]any{"view": "nope"}, "未知 view"},
		{"explorer_list", map[string]any{"type": "nope"}, "未知 type"},
		{"explorer_list", map[string]any{"type": "tx", "block_height": "1;drop"}, "十进制非负整数"},
	}
	for _, c := range bad {
		before := len(*seen)
		res := callExplorerTool(t, front, c.tool, c.args)
		if v, _ := res["isError"].(bool); !v {
			t.Errorf("%s %v: 应 isError=true: %s", c.tool, c.args, resultText(t, res))
			continue
		}
		env := resultEnvelope(t, res)
		if env["code"] != float64(400) || env["success"] != false {
			t.Errorf("%s %v: 参数错误应 code=400/success=false: %v", c.tool, c.args, env)
		}
		if msg, _ := env["message"].(string); c.wantMsg != "" && !strings.Contains(msg, c.wantMsg) {
			t.Errorf("%s %v: message=%q 应含 %q", c.tool, c.args, msg, c.wantMsg)
		}
		if len(*seen) != before {
			t.Errorf("%s %v: 参数校验失败不应请求 scan", c.tool, c.args)
		}
	}
}

func TestExplorerInfoNotFound(t *testing.T) {
	// 列表里没有精确匹配项 → 404 信封，不拿 list[0] 冒充
	front, _ := setupScanFake(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"data":{"total":1,"list":[{"token":"OtherTokenAddr","rpc_token_metadata":{"name":"Decoy"}}]}}`))
	})
	res := callExplorerTool(t, front, "explorer_token", map[string]any{"token": testScanToken})
	if v, _ := res["isError"].(bool); !v {
		t.Fatalf("未命中应 isError=true: %s", resultText(t, res))
	}
	env := resultEnvelope(t, res)
	if env["code"] != float64(404) || env["success"] != false {
		t.Errorf("未命中应 code=404/success=false: %v", env)
	}
	if msg, _ := env["message"].(string); !strings.Contains(msg, "未找到") {
		t.Errorf("未命中 message 不符: %q", msg)
	}

	// sft 同理
	res = callExplorerTool(t, front, "explorer_sft", map[string]any{"sft": testScanSft})
	if v, _ := res["isError"].(bool); !v || resultEnvelope(t, res)["code"] != float64(404) {
		t.Errorf("sft 未命中应 404 信封: %s", resultText(t, res))
	}
}

func TestExplorerNonJSONBody(t *testing.T) {
	front, _ := setupScanFake(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html>gateway</html>"))
	})
	res := callExplorerTool(t, front, "explorer_overview", map[string]any{})
	if v, _ := res["isError"].(bool); !v {
		t.Fatalf("非 JSON 回包应 isError=true: %s", resultText(t, res))
	}
	if msg, _ := resultEnvelope(t, res)["message"].(string); !strings.Contains(msg, "不是合法 JSON") {
		t.Errorf("非 JSON message 不符: %q", msg)
	}
}

// 保证 json.RawMessage 结果可再次解析（structuredContent 与 content 同源）。
func TestExplorerContentStructuredSame(t *testing.T) {
	front, _ := setupScanFake(t, defaultScanHandler)
	res := callExplorerTool(t, front, "explorer_overview", map[string]any{})
	var fromText, fromStructured map[string]any
	if err := json.Unmarshal([]byte(resultText(t, res)), &fromText); err != nil {
		t.Fatalf("content 非 JSON: %v", err)
	}
	sc, _ := res["structuredContent"].(map[string]any)
	fromStructured = sc
	if fromText["success"] != fromStructured["success"] || fromText["code"] != fromStructured["code"] {
		t.Errorf("content 与 structuredContent 不一致: %v vs %v", fromText, fromStructured)
	}
}
