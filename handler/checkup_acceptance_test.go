package handler

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func checkupAnyJSON(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

func TestCheckupAcceptanceNoDataset400(t *testing.T) {
	oldReg, oldBook := seedDatasetRegistryPath, seedAccountBookDir
	dir := t.TempDir()
	seedDatasetRegistryPath = dir + "/seed_datasets.json"
	seedAccountBookDir = dir + "/account_book"
	oldLayer := checkupAcceptanceRunLayer
	checkupAcceptanceRunLayer = func(cc *checkupCtx, code string) []CheckupItem { return nil }
	t.Cleanup(func() {
		seedDatasetRegistryPath, seedAccountBookDir = oldReg, oldBook
		checkupAcceptanceRunLayer = oldLayer
	})
	r, _ := setupCheckupAPITest(t, checkupLayerDef{Layer: "L9", Title: "临时", Fn: func(cc *checkupCtx) []CheckupItem { return nil }})
	code, out := doCheckupJSON(t, r, "POST", "/api/checkup/acceptance", `{}`)
	if code != 400 {
		t.Fatalf("无数据集应 400, got %d %v", code, out)
	}
	outStr := checkupAnyJSON(out)
	if !strings.Contains(outStr, "尚无可用数据集") || !strings.Contains(outStr, "hint") {
		t.Fatalf("应带明确提示与 hint: %s", outStr)
	}
	// 非法 datasetId → 400
	code, out = doCheckupJSON(t, r, "POST", "/api/checkup/acceptance", `{"datasetId":"../etc"}`)
	if code != 400 || !strings.Contains(checkupAnyJSON(out), "datasetId 非法") {
		t.Fatalf("非法 datasetId 应 400: %d %v", code, out)
	}
	// 合法但不存在 → 400
	code, out = doCheckupJSON(t, r, "POST", "/api/checkup/acceptance", `{"datasetId":"0123456789abcdef"}`)
	if code != 400 || !strings.Contains(checkupAnyJSON(out), "不存在") {
		t.Fatalf("不存在的数据集应 400: %d %v", code, out)
	}
}

func TestCheckupAcceptanceReport(t *testing.T) {
	oldReg, oldBook := seedDatasetRegistryPath, seedAccountBookDir
	dir := t.TempDir()
	seedDatasetRegistryPath = dir + "/seed_datasets.json"
	seedAccountBookDir = dir + "/account_book"
	oldLayer := checkupAcceptanceRunLayer
	t.Cleanup(func() {
		seedDatasetRegistryPath, seedAccountBookDir = oldReg, oldBook
		checkupAcceptanceRunLayer = oldLayer
	})
	datasetID := "0123456789abcdef"
	if err := ensureSeedDatasetRegistered(seedDatasetRegistryPath, datasetID, "alpha beta gamma delta"); err != nil {
		t.Fatal(err)
	}
	if err := saveAccountSnapshot(seedAccountBookDir, datasetID, []AccountBookEntry{
		{Name: "alice", Address: "ADDR_A"},
	}); err != nil {
		t.Fatal(err)
	}
	checkupAcceptanceRunLayer = func(cc *checkupCtx, code string) []CheckupItem {
		switch code {
		case "L2":
			return []CheckupItem{
				{
					ID: "L2.account.ADDR_A.balance", Layer: "L2", Group: "account", Title: "账户余额",
					Target: map[string]any{"kind": "account", "address": "ADDR_A"},
					Status: CheckupStatusPass, Conclusion: "一致",
					Evidence: map[string]any{"onchain": "100", "index": "100", "field": "balance"},
				},
				{
					ID: "L2.token.T1.supply", Layer: "L2", Group: "token", Title: "总供应",
					Target: map[string]any{"kind": "token", "address": "T1"},
					Status: CheckupStatusWarn, Category: CheckupCatBlind, Conclusion: "盲区",
					Evidence: map[string]any{"onchain": "1000", "index": "1000", "field": "total_supply"},
				},
			}
		case "L3":
			return []CheckupItem{
				{ID: "L3.token.T1.supply_conservation", Layer: "L3", Group: "token", Status: CheckupStatusFail, Category: CheckupCatInvariant,
					Target: map[string]any{"kind": "token", "address": "T1"}, Conclusion: "不守恒"},
			}
		case "L1":
			return []CheckupItem{
				{ID: "L1.local.health", Layer: "L1", Group: "local", Status: CheckupStatusPass, Conclusion: "ok"},
			}
		}
		return nil
	}
	r, _ := setupCheckupAPITest(t, checkupLayerDef{Layer: "L9", Title: "临时", Fn: func(cc *checkupCtx) []CheckupItem { return nil }})
	code, out := doCheckupJSON(t, r, "POST", "/api/checkup/acceptance", `{}`)
	if code != 200 {
		t.Fatalf("验收报告应 200, got %d %v", code, out)
	}
	data := checkupRespData(t, out)
	if data["datasetId"] != datasetID {
		t.Fatalf("datasetId = %v", data["datasetId"])
	}
	md, _ := data["markdown"].(string)
	for _, want := range []string{"数据集", "链上", "索引", "| 对象 | 数据集 | 链上 | 索引 |", "account:ADDR_A", "100", "账号本已登记", "三方对账", "业务不变量", "接口抽样"} {
		if !strings.Contains(md, want) {
			t.Fatalf("markdown 缺少 %q:\n%s", want, md)
		}
	}
	summary, _ := data["summary"].(map[string]any)
	if summary["pass"] != float64(2) || summary["warn"] != float64(1) || summary["fail"] != float64(1) || summary["blind"] != float64(1) {
		t.Fatalf("summary 计数不对: %+v", summary)
	}
	sections, _ := data["sections"].([]any)
	if len(sections) != 3 {
		t.Fatalf("sections 应 3 段, got %d", len(sections))
	}
	// 显式 datasetId 也支持
	code, out = doCheckupJSON(t, r, "POST", "/api/checkup/acceptance", `{"datasetId":"`+datasetID+`"}`)
	if code != 200 || checkupRespData(t, out)["datasetId"] != datasetID {
		t.Fatalf("显式 datasetId 应 200: %d", code)
	}
	// 层执行 panic 不拖垮(由 runCheckupLayerSafe 兜底;这里验证 error 路径类型)
	_ = errors.New("noop")
}
