package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/milon-labs/milon-go-sdk/api"
)

// ---------- 测试辅助 ----------

type fakeCheckupReader struct {
	head      uint64
	balanceFn func(addr string) (uint64, error)
	viewFn    func(app, method string, args map[string]any) (any, error)
	blockFn   func(h uint64) (checkupChainBlock, error)
	txFn      func(hash string) (checkupChainTx, error)
}

func (f *fakeCheckupReader) HeadHeight() (uint64, error) { return f.head, nil }
func (f *fakeCheckupReader) MILBalance(addr string) (uint64, error) {
	if f.balanceFn != nil {
		return f.balanceFn(addr)
	}
	return 0, nil
}
func (f *fakeCheckupReader) CallView(app, method string, args map[string]any) (any, error) {
	if f.viewFn != nil {
		return f.viewFn(app, method, args)
	}
	return nil, fmt.Errorf("unexpected view %s.%s", app, method)
}
func (f *fakeCheckupReader) Block(h uint64) (checkupChainBlock, error) {
	if f.blockFn != nil {
		return f.blockFn(h)
	}
	return checkupChainBlock{}, fmt.Errorf("unexpected block %d", h)
}
func (f *fakeCheckupReader) Tx(hash string) (checkupChainTx, error) {
	if f.txFn != nil {
		return f.txFn(hash)
	}
	return checkupChainTx{}, fmt.Errorf("unexpected tx %s", hash)
}

// newFakeCheckupScan 起一个假 scan 服务并注入 MILON_SCAN_API_BASE。
// routes: path → data(或 int 表示直接返回该 HTTP 状态码)。
func newFakeCheckupScan(t *testing.T, routes map[string]any) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v, ok := routes[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"error":"bad gateway"}`))
			return
		}
		if code, isInt := v.(int); isInt && code >= 400 {
			w.WriteHeader(code)
			_, _ = w.Write([]byte(fmt.Sprintf(`{"code":%d,"err_msg":"injected"}`, code)))
			return
		}
		raw, _ := json.Marshal(map[string]any{"code": 0, "err_msg": "", "data": v})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(raw)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("MILON_SCAN_API_BASE", srv.URL)
	return srv
}

func shrinkCheckupReconcileDelay(t *testing.T) {
	t.Helper()
	old := checkupReconcileRetryDelay
	checkupReconcileRetryDelay = time.Millisecond
	t.Cleanup(func() { checkupReconcileRetryDelay = old })
}

func findCheckupItem(items []CheckupItem, id string) *CheckupItem {
	for i := range items {
		if items[i].ID == id {
			return &items[i]
		}
	}
	return nil
}

func assertItem(t *testing.T, items []CheckupItem, id, status, category string) *CheckupItem {
	t.Helper()
	it := findCheckupItem(items, id)
	if it == nil {
		ids := make([]string, 0, len(items))
		for _, x := range items {
			ids = append(ids, x.ID)
		}
		t.Fatalf("缺少 item %s(现有: %v)", id, ids)
	}
	if it.Status != status || it.Category != category {
		t.Fatalf("%s: got status=%q category=%q, want %q/%q(conclusion=%q)", id, it.Status, it.Category, status, category, it.Conclusion)
	}
	return it
}

// ---------- 分类器 ----------

func TestClassifyCheckupDiff(t *testing.T) {
	cases := []struct {
		name                string
		onchain, index      any
		wantStatus, wantCat string
	}{
		{"相等-uint vs Number", uint64(1000), json.Number("1000"), CheckupStatusPass, ""},
		{"相等-字符串", "abc", "abc", CheckupStatusPass, ""},
		{"精度-decimals 偏移", uint64(1000000), json.Number("1000000000000000000"), CheckupStatusWarn, CheckupCatPrecision},
		{"精度-float64 舍入", uint64(9007199254740993), json.Number("9007199254740992"), CheckupStatusWarn, CheckupCatPrecision},
		{"索引缺失", uint64(5), nil, CheckupStatusWarn, CheckupCatMissing},
		{"索引空串", uint64(5), "", CheckupStatusWarn, CheckupCatMissing},
		{"不等-脏数据", uint64(10), json.Number("12"), CheckupStatusFail, CheckupCatDirty},
		{"字符串不等-脏数据", "alice-1", "bob-2", CheckupStatusFail, CheckupCatDirty},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st, cat, concl := classifyCheckupDiff(c.onchain, c.index, nil)
			if st != c.wantStatus || cat != c.wantCat {
				t.Fatalf("got %s/%s (%s), want %s/%s", st, cat, concl, c.wantStatus, c.wantCat)
			}
			if concl == "" {
				t.Fatalf("conclusion 不应为空")
			}
		})
	}
}

func TestCompareCheckupFieldBuildsItem(t *testing.T) {
	it := compareCheckupField(nil, "token", "TOKADDR", "total_supply", uint64(10), json.Number("10"), nil)
	if it.ID != "L2.token.TOKADDR.total_supply" || it.Layer != "L2" || it.Group != "token" {
		t.Fatalf("item 元数据不对: %+v", it)
	}
	if it.Status != CheckupStatusPass {
		t.Fatalf("应为 pass: %+v", it)
	}
	if it.Evidence["onchain"] != "10" || it.Evidence["index"] != "10" {
		t.Fatalf("evidence 大整数应以字符串保存: %+v", it.Evidence)
	}
}

// ---------- 重读确认:lag / dirty / api_error ----------

func TestReconcileL2FieldLagThenPass(t *testing.T) {
	shrinkCheckupReconcileDelay(t)
	calls := 0
	it := reconcileL2Field(nil, "token", checkupTarget{Kind: "token", Address: "TOK"}, "total_supply", func() (any, any, error) {
		calls++
		if calls == 1 {
			return uint64(100), json.Number("99"), nil
		}
		return uint64(100), json.Number("100"), nil
	})
	if calls != 2 {
		t.Fatalf("不一致应重读一次, calls=%d", calls)
	}
	if it.Status != CheckupStatusWarn || it.Category != CheckupCatLag {
		t.Fatalf("应判 lag: %s/%s %s", it.Status, it.Category, it.Conclusion)
	}
	if it.Evidence["retried"] != true {
		t.Fatalf("evidence 应标 retried: %+v", it.Evidence)
	}
}

func TestReconcileL2FieldStillDirty(t *testing.T) {
	shrinkCheckupReconcileDelay(t)
	calls := 0
	it := reconcileL2Field(nil, "token", checkupTarget{Kind: "token", Address: "TOK"}, "total_supply", func() (any, any, error) {
		calls++
		return uint64(100), json.Number("99"), nil
	})
	if calls != 2 {
		t.Fatalf("应重读一次, calls=%d", calls)
	}
	if it.Status != CheckupStatusFail || it.Category != CheckupCatDirty {
		t.Fatalf("仍不一致应判 dirty: %s/%s %s", it.Status, it.Category, it.Conclusion)
	}
	retry, _ := it.Evidence["retry"].(map[string]any)
	if retry == nil || retry["status"] != CheckupStatusFail {
		t.Fatalf("evidence 应有重试记录: %+v", it.Evidence)
	}
}

func TestReconcileL2FieldAPIError(t *testing.T) {
	it := reconcileL2Field(nil, "account", checkupTarget{Kind: "account", Address: "ACC"}, "balance", func() (any, any, error) {
		return nil, nil, fmt.Errorf("scan HTTP 502: bad gateway")
	})
	if it.Status != CheckupStatusFail || it.Category != CheckupCatAPIError {
		t.Fatalf("取数失败应判 api_error: %s/%s", it.Status, it.Category)
	}
	if it.Evidence["error"] == nil {
		t.Fatalf("evidence 应带 error: %+v", it.Evidence)
	}
}

// ---------- 目标解析 ----------

func TestResolveCheckupTargetsNoPanic(t *testing.T) {
	oldDir := seedAccountBookDir
	oldReg := seedDatasetRegistryPath
	seedAccountBookDir = t.TempDir()
	seedDatasetRegistryPath = filepath.Join(t.TempDir(), "registry.json")
	t.Cleanup(func() {
		seedAccountBookDir = oldDir
		seedDatasetRegistryPath = oldReg
	})
	newFakeCheckupScan(t, map[string]any{}) // 全部 502
	cc := &checkupCtx{Ctx: context.Background()}
	tg := resolveCheckupTargets(cc)
	if len(tg.Accounts) != 0 || len(tg.Tokens) != 0 || len(tg.SFTs) != 0 || len(tg.Blocks) != 0 || len(tg.Txs) != 0 {
		t.Fatalf("空环境应得空目标: %+v", tg)
	}
	// 缓存生效:再调一次返回同一份
	tg2 := resolveCheckupTargets(cc)
	if len(tg2.Accounts) != len(tg.Accounts) {
		t.Fatalf("二次调用应命中缓存")
	}
}

func TestResolveCheckupTargetsFromScanAndHead(t *testing.T) {
	oldDir := seedAccountBookDir
	oldReg := seedDatasetRegistryPath
	seedAccountBookDir = t.TempDir()
	seedDatasetRegistryPath = filepath.Join(t.TempDir(), "registry.json")
	t.Cleanup(func() {
		seedAccountBookDir = oldDir
		seedDatasetRegistryPath = oldReg
	})
	newFakeCheckupScan(t, map[string]any{
		"/index/mil_holder_list": map[string]any{"list": []any{
			map[string]any{"account": "AccA"}, map[string]any{"account": "AccB"}, map[string]any{"account": "AccA"},
		}},
		"/index/token_list": map[string]any{"list": []any{
			map[string]any{"token": "TokA", "rpc_token_metadata": map[string]any{"symbol": "TA"}},
		}},
		"/index/sft_list": map[string]any{"list": []any{
			map[string]any{"sft": "SftA", "sft_metadata": map[string]any{"name": "Set A"}},
		}},
		"/index/tx_list": map[string]any{"list": []any{
			map[string]any{"tx_hash": "TxA", "block_height": 100},
		}},
	})
	reader := &fakeCheckupReader{head: 100}
	cc := &checkupCtx{Ctx: context.Background(), reader: reader}
	tg := resolveCheckupTargets(cc)
	if len(tg.Accounts) != 2 || tg.Accounts[0].Address != "AccA" {
		t.Fatalf("账户自举/去重不对: %+v", tg.Accounts)
	}
	if len(tg.Tokens) != 1 || tg.Tokens[0].Label != "TA" {
		t.Fatalf("代币自举不对: %+v", tg.Tokens)
	}
	if len(tg.SFTs) != 1 || tg.SFTs[0].Address != "SftA" || tg.SFTs[0].Label != "Set A" {
		t.Fatalf("SFT 自举不对: %+v", tg.SFTs)
	}
	wantBlocks := []uint64{100, 99, 98, 50}
	if len(tg.Blocks) != len(wantBlocks) {
		t.Fatalf("区块目标不对: %+v", tg.Blocks)
	}
	for i, b := range wantBlocks {
		if tg.Blocks[i] != b {
			t.Fatalf("区块目标[%d]=%d want %d", i, tg.Blocks[i], b)
		}
	}
	if len(tg.Txs) != 1 || tg.Txs[0].Address != "TxA" || tg.Txs[0].Label != "100" {
		t.Fatalf("交易自举不对: %+v", tg.Txs)
	}
}

func TestResolveCheckupTargetsSeedDatasetFirst(t *testing.T) {
	dir := t.TempDir()
	oldDir := seedAccountBookDir
	oldReg := seedDatasetRegistryPath
	seedAccountBookDir = dir
	seedDatasetRegistryPath = filepath.Join(dir, "registry.json")
	t.Cleanup(func() {
		seedAccountBookDir = oldDir
		seedDatasetRegistryPath = oldReg
	})
	dsID := "0123456789abcdef"
	if err := saveAccountSnapshot(dir, dsID, []AccountBookEntry{
		{Name: "seed-admin-3001", Address: "SeedAcc1"},
		{Name: "seed-user-1", Address: "SeedAcc2"},
	}); err != nil {
		t.Fatalf("saveAccountSnapshot: %v", err)
	}
	reg := map[string]seedDatasetMeta{dsID: {CreatedAt: 123}}
	if err := saveSeedDatasetRegistry(seedDatasetRegistryPath, reg); err != nil {
		t.Fatalf("saveSeedDatasetRegistry: %v", err)
	}
	newFakeCheckupScan(t, map[string]any{
		"/index/mil_holder_list": map[string]any{"list": []any{map[string]any{"account": "ScanAcc"}}},
	})
	cc := &checkupCtx{Ctx: context.Background()}
	tg := resolveCheckupTargets(cc)
	if len(tg.Accounts) != 2 || tg.Accounts[0].Address != "SeedAcc1" || tg.Accounts[0].Label != "seed-admin-3001" {
		t.Fatalf("应优先取播种数据集账号本: %+v", tg.Accounts)
	}
}

// ---------- 账户对账 ----------

func TestReconcileAccounts(t *testing.T) {
	shrinkCheckupReconcileDelay(t)
	newFakeCheckupScan(t, map[string]any{
		"/index/account/Acc1": map[string]any{
			"mil_info": map[string]any{
				"balance":                      json.Number("1000"),
				"rpc_account":                  map[string]any{"alias": "alice-1"},
				"holder_valid_compliance_list": []any{},
			},
		},
	})
	reader := &fakeCheckupReader{
		balanceFn: func(addr string) (uint64, error) { return 1000, nil },
		viewFn: func(app, method string, args map[string]any) (any, error) {
			switch method {
			case "FrozenOf":
				// 账户无冻结记录 → 链端 512 视为 0;scan 无 frozen 字段 → skip
				code := uint16(512)
				return &api.ApiFailure{Code: &code, Message: "AccountNotFound"}, nil
			case "Document":
				return map[string]any{"alias": map[string]any{"alias": "alice-1"}}, nil
			}
			return nil, fmt.Errorf("unexpected %s.%s", app, method)
		},
	}
	cc := &checkupCtx{Ctx: context.Background(), reader: reader}
	items := reconcileAccounts(cc, checkupTargets{Accounts: []checkupTarget{{Kind: "account", Address: "Acc1", Label: "alice"}}})

	assertItem(t, items, "L2.account.Acc1.balance", CheckupStatusPass, "")
	assertItem(t, items, "L2.account.Acc1.frozen", CheckupStatusSkip, "")
	assertItem(t, items, "L2.account.Acc1.did_alias", CheckupStatusPass, "")
	vc := assertItem(t, items, "L2.account.Acc1.vc_compliance", CheckupStatusSkip, "")
	if vc.Evidence["index"] == nil {
		t.Fatalf("vc_compliance 应带索引摘要 evidence: %+v", vc.Evidence)
	}
}

func TestReconcileAccountsBalanceDirty(t *testing.T) {
	shrinkCheckupReconcileDelay(t)
	newFakeCheckupScan(t, map[string]any{
		"/index/account/Acc1": map[string]any{
			"mil_info": map[string]any{
				"balance":     json.Number("999"),
				"rpc_account": map[string]any{"alias": ""},
			},
		},
	})
	reader := &fakeCheckupReader{
		balanceFn: func(addr string) (uint64, error) { return 1000, nil },
		viewFn: func(app, method string, args map[string]any) (any, error) {
			if method == "FrozenOf" {
				return uint64(0), nil
			}
			// DID 未创建
			code := uint16(1025)
			return &api.ApiFailure{Code: &code, Message: "DidNotFound"}, nil
		},
	}
	cc := &checkupCtx{Ctx: context.Background(), reader: reader}
	items := reconcileAccounts(cc, checkupTargets{Accounts: []checkupTarget{{Kind: "account", Address: "Acc1"}}})
	it := assertItem(t, items, "L2.account.Acc1.balance", CheckupStatusFail, CheckupCatDirty)
	if it.Evidence["onchain"] != "1000" || it.Evidence["index"] != "999" {
		t.Fatalf("evidence 原值不对: %+v", it.Evidence)
	}
	assertItem(t, items, "L2.account.Acc1.did_alias", CheckupStatusPass, "")
}

// TestReconcileAccountsDidAliasSuffix 复现线上脏数据误报:
// 链上 DID 文档 alias = {alias:"seed-admin", suffix:3001},scan 索引
// rpc_account.alias = "seed-admin-3001"(完整名)。二者其实一致,
// 但只取 alias 主体会得到 "seed-admin" ≠ "seed-admin-3001" → 误判脏数据。
func TestReconcileAccountsDidAliasSuffix(t *testing.T) {
	shrinkCheckupReconcileDelay(t)
	newFakeCheckupScan(t, map[string]any{
		"/index/account/Acc1": map[string]any{
			"mil_info": map[string]any{
				"balance": json.Number("1000"),
				"rpc_account": map[string]any{
					"alias":    "seed-admin-3001",
					"did_name": map[string]any{"alias": "seed-admin", "suffix": json.Number("3001")},
				},
			},
		},
	})
	reader := &fakeCheckupReader{
		balanceFn: func(addr string) (uint64, error) { return 1000, nil },
		viewFn: func(app, method string, args map[string]any) (any, error) {
			switch method {
			case "FrozenOf":
				return uint64(0), nil
			case "Document":
				// 链上真实解码形态:alias 为 DidName{alias,suffix} 结构
				return map[string]any{
					"alias": map[string]any{"alias": "seed-admin", "suffix": uint32(3001)},
				}, nil
			}
			return nil, fmt.Errorf("unexpected %s.%s", app, method)
		},
	}
	cc := &checkupCtx{Ctx: context.Background(), reader: reader}
	items := reconcileAccounts(cc, checkupTargets{Accounts: []checkupTarget{{Kind: "account", Address: "Acc1"}}})
	it := assertItem(t, items, "L2.account.Acc1.did_alias", CheckupStatusPass, "")
	if it.Evidence["onchain"] != "seed-admin-3001" {
		t.Fatalf("链上侧应归一化为完整名, got %v", it.Evidence["onchain"])
	}
}

// TestReconcileAccountsDidAliasSuffixMismatch 后缀真不一致时应报脏数据
// (而不是被「忽略后缀」的口径掩盖)。
func TestReconcileAccountsDidAliasSuffixMismatch(t *testing.T) {
	shrinkCheckupReconcileDelay(t)
	newFakeCheckupScan(t, map[string]any{
		"/index/account/Acc1": map[string]any{
			"mil_info": map[string]any{
				"balance":     json.Number("1000"),
				"rpc_account": map[string]any{"alias": "seed-admin-9999"},
			},
		},
	})
	reader := &fakeCheckupReader{
		balanceFn: func(addr string) (uint64, error) { return 1000, nil },
		viewFn: func(app, method string, args map[string]any) (any, error) {
			switch method {
			case "FrozenOf":
				return uint64(0), nil
			case "Document":
				return map[string]any{
					"alias": map[string]any{"alias": "seed-admin", "suffix": uint32(3001)},
				}, nil
			}
			return nil, fmt.Errorf("unexpected %s.%s", app, method)
		},
	}
	cc := &checkupCtx{Ctx: context.Background(), reader: reader}
	items := reconcileAccounts(cc, checkupTargets{Accounts: []checkupTarget{{Kind: "account", Address: "Acc1"}}})
	it := assertItem(t, items, "L2.account.Acc1.did_alias", CheckupStatusFail, CheckupCatDirty)
	if it.Evidence["onchain"] != "seed-admin-3001" || it.Evidence["index"] != "seed-admin-9999" {
		t.Fatalf("evidence 应保留两侧原值: %+v", it.Evidence)
	}
}

func TestReconcileAccountsScanDownAPIError(t *testing.T) {
	newFakeCheckupScan(t, map[string]any{})
	reader := &fakeCheckupReader{
		balanceFn: func(addr string) (uint64, error) { return 1000, nil },
		viewFn:    func(app, method string, args map[string]any) (any, error) { return uint64(0), nil },
	}
	cc := &checkupCtx{Ctx: context.Background(), reader: reader}
	items := reconcileAccounts(cc, checkupTargets{Accounts: []checkupTarget{{Kind: "account", Address: "Acc1"}}})
	// scan 502 属上游索引异常,归 upstream(不算脏数据)
	it := assertItem(t, items, "L2.account.Acc1.balance", CheckupStatusFail, CheckupCatUpstream)
	if it.Evidence["error"] == nil {
		t.Fatalf("upstream 应带 error: %+v", it.Evidence)
	}
}

// ---------- 代币对账 ----------

func TestReconcileTokens(t *testing.T) {
	shrinkCheckupReconcileDelay(t)
	newFakeCheckupScan(t, map[string]any{
		"/index/token_list": map[string]any{"list": []any{
			map[string]any{
				"token":              "Tok1",
				"rpc_token_supply":   json.Number("5000000"),
				"rpc_token_metadata": map[string]any{"name": "Seed Token", "symbol": "ST03", "decimals": json.Number("2")},
			},
		}},
		"/index/token/Tok1/holder_list": map[string]any{"list": []any{
			map[string]any{"account": "Acc1", "token_balance": json.Number("40000")},
			map[string]any{"account": "Acc2", "token_balance": json.Number("12345")},
		}},
	})
	reader := &fakeCheckupReader{
		viewFn: func(app, method string, args map[string]any) (any, error) {
			switch method {
			case "TotalSupply":
				return uint64(5000000), nil
			case "Metadata":
				return map[string]any{"name": "Seed Token", "symbol": "ST03", "decimals": uint64(2)}, nil
			case "BalanceOf":
				acct, _ := args["account"].(string)
				if acct == "Acc1" {
					return uint64(40000), nil
				}
				return uint64(99999), nil // 与索引 12345 不一致 → dirty
			}
			return nil, fmt.Errorf("unexpected %s.%s", app, method)
		},
	}
	cc := &checkupCtx{Ctx: context.Background(), reader: reader}
	items := reconcileTokens(cc, checkupTargets{Tokens: []checkupTarget{{Kind: "token", Address: "Tok1"}}})

	assertItem(t, items, "L2.token.Tok1.total_supply", CheckupStatusPass, "")
	assertItem(t, items, "L2.token.Tok1.metadata", CheckupStatusPass, "")
	assertItem(t, items, "L2.token.Tok1.holder_balance.Acc1", CheckupStatusPass, "")
	assertItem(t, items, "L2.token.Tok1.holder_balance.Acc2", CheckupStatusFail, CheckupCatDirty)
}

func TestReconcileTokensHolderListScanDown(t *testing.T) {
	shrinkCheckupReconcileDelay(t)
	// 只有 token_list 正常,holder_list 502
	newFakeCheckupScan(t, map[string]any{
		"/index/token_list": map[string]any{"list": []any{
			map[string]any{"token": "Tok1", "rpc_token_supply": json.Number("10"), "rpc_token_metadata": map[string]any{"name": "T", "symbol": "T", "decimals": json.Number("0")}},
		}},
	})
	reader := &fakeCheckupReader{
		viewFn: func(app, method string, args map[string]any) (any, error) {
			switch method {
			case "TotalSupply":
				return uint64(10), nil
			case "Metadata":
				return map[string]any{"name": "T", "symbol": "T", "decimals": uint64(0)}, nil
			}
			return nil, fmt.Errorf("unexpected %s.%s", app, method)
		},
	}
	cc := &checkupCtx{Ctx: context.Background(), reader: reader}
	items := reconcileTokens(cc, checkupTargets{Tokens: []checkupTarget{{Kind: "token", Address: "Tok1"}}})
	hb := assertItem(t, items, "L2.token.Tok1.holder_balance", CheckupStatusFail, CheckupCatUpstream)
	if hb.Evidence["error"] == nil {
		t.Fatalf("应带 error evidence: %+v", hb.Evidence)
	}
}

// ---------- 区块对账 ----------

func TestReconcileBlocks(t *testing.T) {
	shrinkCheckupReconcileDelay(t)
	newFakeCheckupScan(t, map[string]any{
		"/index/block/10": map[string]any{
			"rpc_block_height": map[string]any{
				"hash":      "AABB",
				"prev_hash": "ccdd",
				"timestamp": json.Number("1700000000"), // 秒 → 归一成毫秒
			},
			"tx_count": json.Number("2"),
		},
	})
	reader := &fakeCheckupReader{
		blockFn: func(h uint64) (checkupChainBlock, error) {
			return checkupChainBlock{
				Height:      10,
				Hash:        "aabb",
				PrevHash:    "CCDD",
				TxCount:     2,
				TimestampMs: 1700000000000,
			}, nil
		},
	}
	cc := &checkupCtx{Ctx: context.Background(), reader: reader}
	items := reconcileBlocks(cc, checkupTargets{Blocks: []uint64{10}})

	assertItem(t, items, "L2.block.10.hash", CheckupStatusPass, "")
	assertItem(t, items, "L2.block.10.prev_hash", CheckupStatusPass, "")
	assertItem(t, items, "L2.block.10.timestamp", CheckupStatusPass, "")
	assertItem(t, items, "L2.block.10.tx_count", CheckupStatusPass, "")
	txh := assertItem(t, items, "L2.block.10.tx_hashes", CheckupStatusSkip, CheckupCatBlind)
	if txh.Conclusion == "" {
		t.Fatalf("盲区条目应有结论说明")
	}
}

func TestReconcileBlocksHashMismatchDirty(t *testing.T) {
	shrinkCheckupReconcileDelay(t)
	newFakeCheckupScan(t, map[string]any{
		"/index/block/10": map[string]any{
			"rpc_block_height": map[string]any{
				"hash": "deadbeef", "prev_hash": "ccdd", "timestamp": json.Number("1700000000"),
			},
			"tx_count": json.Number("2"),
		},
	})
	reader := &fakeCheckupReader{
		blockFn: func(h uint64) (checkupChainBlock, error) {
			return checkupChainBlock{Height: 10, Hash: "aabb", PrevHash: "ccdd", TxCount: 2, TimestampMs: 1700000000000}, nil
		},
	}
	cc := &checkupCtx{Ctx: context.Background(), reader: reader}
	items := reconcileBlocks(cc, checkupTargets{Blocks: []uint64{10}})
	assertItem(t, items, "L2.block.10.hash", CheckupStatusFail, CheckupCatDirty)
}

// ---------- 交易对账 ----------

func TestReconcileTxs(t *testing.T) {
	shrinkCheckupReconcileDelay(t)
	newFakeCheckupScan(t, map[string]any{
		"/index/tx_list": map[string]any{"list": []any{
			map[string]any{
				"tx_hash":      "TXHASH1",
				"block_height": json.Number("10"),
				"status":       "Succeeded",
				"payer":        map[string]any{"address": "Payer1"},
				"time":         json.Number("1700000000"),
				"fee":          json.Number("4357"),
			},
		}},
	})
	reader := &fakeCheckupReader{
		txFn: func(hash string) (checkupChainTx, error) {
			if hash != "TXHASH1" {
				return checkupChainTx{Found: false}, nil
			}
			return checkupChainTx{
				Found: true, Hash: hash, Payer: "Payer1",
				State: "success", StampMs: 1700000000000, GasCharged: 4357,
			}, nil
		},
	}
	cc := &checkupCtx{Ctx: context.Background(), reader: reader}
	items := reconcileTxs(cc, checkupTargets{Txs: []checkupTarget{{Kind: "tx", Address: "TXHASH1", Label: "10"}}})

	assertItem(t, items, "L2.tx.TXHASH1.status", CheckupStatusPass, "")
	assertItem(t, items, "L2.tx.TXHASH1.payer", CheckupStatusPass, "")
	assertItem(t, items, "L2.tx.TXHASH1.timestamp", CheckupStatusPass, "")
	assertItem(t, items, "L2.tx.TXHASH1.fee", CheckupStatusPass, "")
	assertItem(t, items, "L2.tx.TXHASH1.block_height", CheckupStatusSkip, CheckupCatBlind)
	assertItem(t, items, "L2.tx.TXHASH1.block_hash", CheckupStatusSkip, CheckupCatBlind)
}

func TestReconcileTxsStatusMismatchDirty(t *testing.T) {
	shrinkCheckupReconcileDelay(t)
	newFakeCheckupScan(t, map[string]any{
		"/index/tx_list": map[string]any{"list": []any{
			map[string]any{
				"tx_hash": "TX1", "status": "Failed",
				"payer": map[string]any{"address": "P1"}, "time": json.Number("1700000000"), "fee": json.Number("1"),
			},
		}},
	})
	reader := &fakeCheckupReader{
		txFn: func(hash string) (checkupChainTx, error) {
			return checkupChainTx{Found: true, Hash: hash, Payer: "P1", State: "success", StampMs: 1700000000000, GasCharged: 1}, nil
		},
	}
	cc := &checkupCtx{Ctx: context.Background(), reader: reader}
	items := reconcileTxs(cc, checkupTargets{Txs: []checkupTarget{{Kind: "tx", Address: "TX1"}}})
	assertItem(t, items, "L2.tx.TX1.status", CheckupStatusFail, CheckupCatDirty)
	assertItem(t, items, "L2.tx.TX1.payer", CheckupStatusPass, "")
}

// ---------- 盲区 / L2 层注册 ----------

func TestCheckupBlindItems(t *testing.T) {
	items := checkupBlindItems()
	if len(items) < 3 {
		t.Fatalf("盲区声明项应 ≥3, got %d", len(items))
	}
	for _, it := range items {
		if it.Layer != "L2" || it.Category != CheckupCatBlind || it.Status != CheckupStatusSkip {
			t.Fatalf("盲区 item 字段不对: %+v", it)
		}
	}
	it := findCheckupItem(items, "L2.blind.token.holder_count")
	if it == nil {
		t.Fatalf("应包含 token.holder_count 盲区声明")
	}
}

func TestRunCheckupL2AndLayerRegistered(t *testing.T) {
	if getCheckupLayer("L2") == nil {
		t.Fatalf("L2 层未注册")
	}
	if getCheckupLayer("L2").Title != "三方对账" {
		t.Fatalf("L2 标题不对: %s", getCheckupLayer("L2").Title)
	}
	oldDir := seedAccountBookDir
	oldReg := seedDatasetRegistryPath
	seedAccountBookDir = t.TempDir()
	seedDatasetRegistryPath = filepath.Join(t.TempDir(), "registry.json")
	t.Cleanup(func() {
		seedAccountBookDir = oldDir
		seedDatasetRegistryPath = oldReg
	})
	newFakeCheckupScan(t, map[string]any{})
	items := runCheckupL2(&checkupCtx{Ctx: context.Background()})
	if len(items) < 3 {
		t.Fatalf("即便目标为空也应输出盲区声明项, got %d", len(items))
	}
	for _, it := range items {
		if it.Layer != "L2" {
			t.Fatalf("L2 产出 item 的 Layer 应为 L2: %+v", it)
		}
	}
}

// 防止 os 导入未用(临时目录清理依赖)
var _ = os.Getenv

// ---------- 哈希规范化:链上 hex vs 索引小写 base58 ----------

// TestCheckupCanonHash 复现 2026-12-21 体检误报:链上给 32 字节 hex,
// 索引给 base58 且已小写化,直接比字符串必然不等 → 曾被判脏数据。
// 两组数据取自当时的真实 run(block 955 / block 831)。
func TestCheckupCanonHash(t *testing.T) {
	hexHash := "f3890711cc19f4658f6e1c5fcf6bfcf4c850cd111f3dbd14050ee107e41f2c7e"
	b58Lower := "hpffzwjc6g2ygku27vplaa8cbbn6n7f8fsyal6zrvybs"
	b58Mixed := "HPfFzWJc6G2yGKu27VPLAA8cBbN6n7f8FsYaL6zRvyBs"
	hexOther := "356bd2c26652202bdc71eb0601eba327d6769a1d3d78d497c84dba5e4b34a5b8"

	if a, b := checkupCanonHash(hexHash), checkupCanonHash(b58Lower); a != b {
		t.Fatalf("hex 与小写 base58 应规范成同一形式: %q vs %q", a, b)
	}
	if a, b := checkupCanonHash(hexHash), checkupCanonHash(b58Mixed); a != b {
		t.Fatalf("hex 与规范 base58 应一致: %q vs %q", a, b)
	}
	if a, b := checkupCanonHash("0x"+hexHash), checkupCanonHash(b58Lower); a != b {
		t.Fatalf("0x 前缀应被剥离: %q vs %q", a, b)
	}
	if a, b := checkupCanonHash(hexHash), checkupCanonHash(hexOther); a == b {
		t.Fatalf("不同哈希不应被判等: %q", a)
	}
	if got := checkupCanonHash(nil); got != "" {
		t.Fatalf("空值应规范成空串, got %q", got)
	}
	if got := checkupCanonHash("AABB"); got != "aabb" {
		t.Fatalf("非 64 位 hex 应原样小写, got %q", got)
	}
}

func TestReconcileBlocksHashIndexBase58Lowercase(t *testing.T) {
	shrinkCheckupReconcileDelay(t)
	hexHash := "f3890711cc19f4658f6e1c5fcf6bfcf4c850cd111f3dbd14050ee107e41f2c7e"
	b58Lower := "hpffzwjc6g2ygku27vplaa8cbbn6n7f8fsyal6zrvybs"
	hexPrev := "356bd2c26652202bdc71eb0601eba327d6769a1d3d78d497c84dba5e4b34a5b8"
	b58Prev := "4bxy7tkrm8zeenz4rahyvfef3dkzta5f5tqw2w7p97iw"
	newFakeCheckupScan(t, map[string]any{
		"/index/block/10": map[string]any{
			"rpc_block_height": map[string]any{
				"hash": b58Lower, "prev_hash": b58Prev, "timestamp": json.Number("1700000000"),
			},
			"tx_count": json.Number("2"),
		},
	})
	reader := &fakeCheckupReader{
		blockFn: func(h uint64) (checkupChainBlock, error) {
			return checkupChainBlock{
				Height: 10, Hash: hexHash, PrevHash: hexPrev, TxCount: 2, TimestampMs: 1700000000000,
			}, nil
		},
	}
	cc := &checkupCtx{Ctx: context.Background(), reader: reader}
	items := reconcileBlocks(cc, checkupTargets{Blocks: []uint64{10}})
	assertItem(t, items, "L2.block.10.hash", CheckupStatusPass, "")
	assertItem(t, items, "L2.block.10.prev_hash", CheckupStatusPass, "")
	assertItem(t, items, "L2.block.10.timestamp", CheckupStatusPass, "")
}

// ---------- 上游 scan 异常单独归类(不算脏数据) ----------

func TestCheckupScanRespErrorUpstream(t *testing.T) {
	cases := []struct {
		name     string
		resp     *checkupScanResp
		wantUp   bool
		wantNoEr bool
	}{
		{"scan 内部错误码 8013", &checkupScanResp{HTTPStatus: 200, Code: 8013, ErrMsg: "server error"}, true, false},
		{"HTTP 500", &checkupScanResp{HTTPStatus: 500, ErrMsg: "boom"}, true, false},
		{"传输失败", &checkupScanResp{Transport: "connection refused"}, true, false},
		{"HTTP 404", &checkupScanResp{HTTPStatus: 404, ErrMsg: "not found"}, false, false},
		{"正常响应", &checkupScanResp{HTTPStatus: 200, Code: 0}, false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := checkupScanRespError(c.resp)
			if c.wantNoEr {
				if err != nil {
					t.Fatalf("正常响应不应报错: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("应报错")
			}
			if got := errors.Is(err, errCheckupScanUpstream); got != c.wantUp {
				t.Fatalf("upstream 判定=%v, want %v (err=%v)", got, c.wantUp, err)
			}
		})
	}
}

func TestReconcileL2FieldUpstreamNotDirty(t *testing.T) {
	it := reconcileL2Field(nil, "block", checkupTarget{Kind: "block", Address: "1908"}, "hash", func() (any, any, error) {
		return nil, nil, fmt.Errorf("%w: scan code=8013: server error", errCheckupScanUpstream)
	})
	if it.Status != CheckupStatusFail || it.Category != CheckupCatUpstream {
		t.Fatalf("scan 8013 应归 upstream: %s/%s %s", it.Status, it.Category, it.Conclusion)
	}
	if it.Evidence["upstream"] != true {
		t.Fatalf("evidence 应标 upstream: %+v", it.Evidence)
	}
}

// ---------- 账号本:过滤旧链快照 ----------

func TestCheckupSeedDatasetAccountsFiltersPreGenesis(t *testing.T) {
	dir := t.TempDir()
	oldDir, oldReg := seedAccountBookDir, seedDatasetRegistryPath
	seedAccountBookDir = dir
	seedDatasetRegistryPath = filepath.Join(dir, "registry.json")
	t.Cleanup(func() { seedAccountBookDir, seedDatasetRegistryPath = oldDir, oldReg })

	const genesis = int64(1797476773000) // 2026-12-17 11:06:13
	oldID, newID := "0123456789abcdef", "fedcba9876543210"
	if err := saveAccountSnapshot(dir, oldID, []AccountBookEntry{{Name: "old", Address: "OldAcc"}}); err != nil {
		t.Fatalf("saveAccountSnapshot: %v", err)
	}
	if err := saveAccountSnapshot(dir, newID, []AccountBookEntry{{Name: "new", Address: "NewAcc"}}); err != nil {
		t.Fatalf("saveAccountSnapshot: %v", err)
	}
	if err := saveSeedDatasetRegistry(seedDatasetRegistryPath, map[string]seedDatasetMeta{
		oldID: {CreatedAt: genesis - 86400000}, // 旧链残留
		newID: {CreatedAt: genesis + 3600000},  // 当前链
	}); err != nil {
		t.Fatalf("saveSeedDatasetRegistry: %v", err)
	}

	got := checkupSeedDatasetAccounts(genesis)
	if len(got) != 1 || got[0].Address != "NewAcc" {
		t.Fatalf("旧链快照应被过滤, got %+v", got)
	}
	if all := checkupSeedDatasetAccounts(0); len(all) != 2 {
		t.Fatalf("notBeforeMs=0 应不过滤(兼容旧行为), got %+v", all)
	}
}

func TestResolveCheckupTargetsSkipsStaleAccountBook(t *testing.T) {
	dir := t.TempDir()
	oldDir, oldReg := seedAccountBookDir, seedDatasetRegistryPath
	seedAccountBookDir = dir
	seedDatasetRegistryPath = filepath.Join(dir, "registry.json")
	t.Cleanup(func() { seedAccountBookDir, seedDatasetRegistryPath = oldDir, oldReg })

	const genesis = int64(1797476773000)
	dsID := "0123456789abcdef"
	if err := saveAccountSnapshot(dir, dsID, []AccountBookEntry{{Name: "old", Address: "OldAcc"}}); err != nil {
		t.Fatalf("saveAccountSnapshot: %v", err)
	}
	if err := saveSeedDatasetRegistry(seedDatasetRegistryPath, map[string]seedDatasetMeta{
		dsID: {CreatedAt: genesis - 86400000},
	}); err != nil {
		t.Fatalf("saveSeedDatasetRegistry: %v", err)
	}
	newFakeCheckupScan(t, map[string]any{
		"/index/mil_holder_list": map[string]any{"list": []any{map[string]any{"account": "ScanAcc"}}},
	})
	reader := &fakeCheckupReader{
		head: 100,
		blockFn: func(h uint64) (checkupChainBlock, error) {
			if h == 0 {
				return checkupChainBlock{Height: 0, TimestampMs: genesis}, nil
			}
			return checkupChainBlock{}, fmt.Errorf("unexpected block %d", h)
		},
	}
	cc := &checkupCtx{Ctx: context.Background(), reader: reader}
	tg := resolveCheckupTargets(cc)
	if len(tg.Accounts) != 1 || tg.Accounts[0].Address != "ScanAcc" {
		t.Fatalf("旧链账号本应被过滤并回落 scan: %+v", tg.Accounts)
	}
}

// ---------- 区块目标:只取索引已收录的高度 ----------

func TestCheckupBlockCandidates(t *testing.T) {
	got := checkupBlockCandidates(100)
	want := []uint64{100, 99, 98, 50, 97, 96, 95, 94, 93, 92}
	if len(got) != len(want) {
		t.Fatalf("候选数量不对: %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("候选[%d]=%d want %d (%v)", i, got[i], want[i], got)
		}
	}
	// 小高度不越界、不出现 0
	for _, h := range checkupBlockCandidates(1) {
		if h == 0 {
			t.Fatalf("候选不应包含 0: %v", checkupBlockCandidates(1))
		}
	}
}

func TestResolveCheckupTargetsPrefersIndexedBlocks(t *testing.T) {
	oldDir, oldReg := seedAccountBookDir, seedDatasetRegistryPath
	seedAccountBookDir = t.TempDir()
	seedDatasetRegistryPath = filepath.Join(t.TempDir(), "registry.json")
	t.Cleanup(func() { seedAccountBookDir, seedDatasetRegistryPath = oldDir, oldReg })
	// 链头附近区块索引还没落库(502),只有 50 和 97 可查
	newFakeCheckupScan(t, map[string]any{
		"/index/block/97": map[string]any{"tx_count": json.Number("1")},
		"/index/block/50": map[string]any{"tx_count": json.Number("1")},
	})
	reader := &fakeCheckupReader{
		head: 100,
		blockFn: func(h uint64) (checkupChainBlock, error) {
			return checkupChainBlock{}, fmt.Errorf("unexpected block %d", h)
		},
	}
	cc := &checkupCtx{Ctx: context.Background(), reader: reader}
	tg := resolveCheckupTargets(cc)
	want := []uint64{50, 97}
	if len(tg.Blocks) != len(want) {
		t.Fatalf("应只保留索引已收录的区块: %+v", tg.Blocks)
	}
	for i := range want {
		if tg.Blocks[i] != want[i] {
			t.Fatalf("区块目标[%d]=%d want %d (%v)", i, tg.Blocks[i], want[i], tg.Blocks)
		}
	}
}
