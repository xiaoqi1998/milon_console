package handler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestScanProbeCatalogShape(t *testing.T) {
	if len(scanProbeCatalog) != 43 {
		t.Fatalf("scanProbeCatalog 条数 = %d, want 43(与 openapi 对齐)", len(scanProbeCatalog))
	}
	allowed := map[string]bool{"account": true, "token": true, "sft": true, "class": true, "sft_token": true, "tx": true, "block": true, "search": true}
	seen := map[string]bool{}
	ph := regexp.MustCompile(`\{([a-z_]+)\}`)
	postCount := 0
	for _, sp := range scanProbeCatalog {
		if !strings.HasPrefix(sp.Path, "/index/") {
			t.Errorf("路径必须以 /index/ 开头: %s", sp.Path)
		}
		if strings.HasPrefix(sp.Path, "/api/") {
			t.Errorf("路径不应带 /api 前缀: %s", sp.Path)
		}
		if seen[sp.Path] {
			t.Errorf("重复路径: %s", sp.Path)
		}
		seen[sp.Path] = true
		if strings.Contains(sp.Path, "slot") {
			t.Errorf("SFT 探测路径仍含 slot: %s", sp.Path)
		}
		needSet := map[string]bool{}
		for _, n := range sp.Needs {
			if !allowed[n] {
				t.Errorf("%s: 未知 needs %q", sp.Path, n)
			}
			needSet[n] = true
		}
		for _, m := range ph.FindAllStringSubmatch(sp.Path, -1) {
			if !needSet[m[1]] {
				t.Errorf("%s: 占位符 {%s} 未出现在 Needs 里", sp.Path, m[1])
			}
		}
		if sp.Method == "POST" {
			postCount++
			if sp.Path != "/index/token/batch_list" {
				t.Errorf("只有 batch_list 是 POST, 发现: %s", sp.Path)
			}
			if !strings.Contains(sp.Body, "{token}") {
				t.Errorf("batch_list body 模板应含 {token}: %s", sp.Body)
			}
		}
	}
	if !seen["/index/sft/token_amount_date_stats"] {
		t.Errorf("缺少新统计接口探测 /index/sft/token_amount_date_stats")
	}
	if postCount != 1 {
		t.Errorf("POST 条数 = %d, want 1", postCount)
	}
}

func TestProbeScanCatalogInjected(t *testing.T) {
	var homeCalls int32
	var batchOK int32
	mux := http.NewServeMux()
	writeEnvelope := func(w http.ResponseWriter, code int, data any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "err_msg": "", "data": data})
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/index/token_list":
			writeEnvelope(w, 0, map[string]any{"total": 1, "list": []map[string]any{{"token": "TOK1", "owner": "ACC1"}}})
		case "/index/sft_list":
			writeEnvelope(w, 0, map[string]any{"total": 1, "list": []map[string]any{{"sft": "SFT1", "owner": "ACC1"}}})
		case "/index/sft/SFT1/class_list":
			writeEnvelope(w, 0, map[string]any{"total": 1, "list": []map[string]any{{"class_id": 7}}})
		case "/index/sft/SFT1/token_list":
			writeEnvelope(w, 0, map[string]any{"total": 1, "list": []map[string]any{{"token_id": 3}}})
		case "/index/home_overview":
			if atomic.AddInt32(&homeCalls, 1) == 1 {
				http.Error(w, "boom", http.StatusInternalServerError)
				return
			}
			writeEnvelope(w, 0, map[string]any{"ok": true})
		case "/index/did/overview":
			writeEnvelope(w, 8012, nil)
		case "/index/tx_list":
			writeEnvelope(w, 0, map[string]any{"total": 5, "list": []any{}})
		case "/index/token/batch_list":
			if r.Method != http.MethodPost {
				http.Error(w, "method", http.StatusMethodNotAllowed)
				return
			}
			b, _ := io.ReadAll(r.Body)
			if strings.Contains(string(b), "TOK1") {
				atomic.StoreInt32(&batchOK, 1)
			}
			writeEnvelope(w, 0, []any{})
		default:
			writeEnvelope(w, 0, map[string]any{"ok": true})
		}
	})
	mux.HandleFunc("/", handler)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	oldDelay := checkupScanRetryDelay
	checkupScanRetryDelay = time.Millisecond
	defer func() { checkupScanRetryDelay = oldDelay }()
	t.Setenv("MILON_SCAN_API_BASE", srv.URL)

	items := probeScanCatalog(context.Background(), nil)
	if len(items) != 43 {
		t.Fatalf("items = %d, want 43", len(items))
	}
	byID := map[string]CheckupItem{}
	for _, it := range items {
		byID[it.ID] = it
	}
	get := func(path string) CheckupItem {
		it, ok := byID["L1.probe."+path]
		if !ok {
			t.Fatalf("缺少 item L1.probe.%s", path)
		}
		return it
	}
	if it := get("/index/token_list"); it.Status != CheckupStatusPass {
		t.Errorf("token_list 应 pass: %+v", it)
	}
	if it := get("/index/home_overview"); it.Status != CheckupStatusWarn || it.Category != CheckupCatFlaky {
		t.Errorf("home_overview 首次 500 重试通过应 warn/flaky: %+v", it)
	} else if it.Evidence["attempts"] != 2 {
		t.Errorf("home_overview attempts = %v, want 2", it.Evidence["attempts"])
	}
	if it := get("/index/did/overview"); it.Status != CheckupStatusFail || it.Category != CheckupCatAPIError {
		t.Errorf("did/overview 连续 code=8012(非已知抖动)应 fail/api_error: %+v", it)
	}
	if it := get("/index/validator/overview"); it.Status != CheckupStatusPass {
		t.Errorf("validator/overview 默认返回 code=0 应 pass: %+v", it)
	}
	if it := get("/index/tx_list"); it.Status != CheckupStatusWarn || it.Category != CheckupCatFlaky {
		t.Errorf("tx_list 空列表应 warn/flaky: %+v", it)
	}
	if it := get("/index/token/batch_list"); it.Status != CheckupStatusPass {
		t.Errorf("batch_list 应 pass: %+v", it)
	}
	if atomic.LoadInt32(&batchOK) != 1 {
		t.Error("batch_list 未以 POST 携带 token 模板请求")
	}
	if it := get("/index/block/{block}"); it.Status != CheckupStatusSkip {
		t.Errorf("无区块样本应 skip: %+v", it)
	}
	if it := get("/index/token/{token}/holder_list"); it.Status != CheckupStatusPass {
		t.Errorf("token 占位符应被 TOK1 替换并 pass: %+v", it)
	} else if it.Evidence["path"] != "/index/token/{token}/holder_list" {
		t.Errorf("evidence.path 应保留模板: %v", it.Evidence["path"])
	}
	if it := get("/index/sft/{sft}/class/{class}/token_list"); it.Status != CheckupStatusPass {
		t.Errorf("sft/class 占位符应替换并 pass: %+v", it)
	}
}

func TestProbeOneScanSpecSkip(t *testing.T) {
	it := probeOneScanSpec(context.Background(), "http://127.0.0.1:1", scanProbeSpec{
		Path: "/index/account/{account}", Needs: []string{"account"},
	}, checkupProbeSamples{})
	if it.Status != CheckupStatusSkip {
		t.Fatalf("status = %s, want skip", it.Status)
	}
	if !strings.Contains(it.Conclusion, "account") {
		t.Errorf("conclusion 应说明缺失样本: %s", it.Conclusion)
	}
	if it.ID != "L1.probe./index/account/{account}" {
		t.Errorf("id = %s", it.ID)
	}
}

func TestCollectProbeSamplesFromScan(t *testing.T) {
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/index/token_list":
			_, _ = w.Write([]byte(`{"code":0,"data":{"total":1,"list":[{"token":"T2","owner":"O2"}]}}`))
		case "/index/sft_list":
			_, _ = w.Write([]byte(`{"code":0,"data":{"total":1,"list":[{"sft":"S2","owner":"O2"}]}}`))
		case "/index/sft/S2/class_list":
			_, _ = w.Write([]byte(`{"code":0,"data":{"total":1,"list":[{"class_id":9}]}}`))
		case "/index/sft/S2/token_list":
			_, _ = w.Write([]byte(`{"code":0,"data":{"total":1,"list":[{"token_id":11}]}}`))
		default:
			_, _ = w.Write([]byte(`{"code":0,"data":{}}`))
		}
	}))
	defer srv.Close()
	t.Setenv("MILON_SCAN_API_BASE", srv.URL)
	s := collectProbeSamples(context.Background(), nil)
	for k, want := range map[string]string{"token": "T2", "sft": "S2", "class": "9", "sft_token": "11"} {
		if got := s.value(k); got != want {
			t.Errorf("sample %s = %q, want %q", k, got, want)
		}
	}
}
