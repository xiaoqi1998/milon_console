package handler

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestDiffCheckupSnapshots(t *testing.T) {
	a := CheckupSnapshot{
		RunID: "old", StartedAt: 1000,
		Facts: map[string]string{"chainHead.height": "10", "network": "devnet"},
		Items: []CheckupSnapshotItem{
			{ID: "L2.token.T1.total_supply", Layer: "L2", Group: "token", Title: "token.total_supply", Status: "pass", Value: "100"},
			{ID: "L2.token.T1.metadata", Layer: "L2", Group: "token", Title: "token.metadata", Status: "pass", Value: "MIL"},
			{ID: "L2.account.A1.balance", Layer: "L2", Group: "account", Title: "account.balance", Status: "pass", Value: "50"},
			{ID: "L2.account.A1.old", Layer: "L2", Group: "account", Status: "pass", Value: "x"},
		},
	}
	b := CheckupSnapshot{
		RunID: "new", StartedAt: 2000,
		Facts: map[string]string{"chainHead.height": "12", "network": "devnet"},
		Items: []CheckupSnapshotItem{
			{ID: "L2.token.T1.total_supply", Layer: "L2", Group: "token", Title: "token.total_supply", Status: "pass", Value: "150"},
			{ID: "L2.token.T1.metadata", Layer: "L2", Group: "token", Title: "token.metadata", Status: "fail", Value: "MIL"},    // 同值但状态变
			{ID: "L2.account.A1.balance", Layer: "L2", Group: "account", Title: "account.balance", Status: "pass", Value: "50"}, // 同值不列
			{ID: "L2.account.A1.new", Layer: "L2", Group: "account", Status: "warn", Value: "y"},
		},
	}
	rows := diffCheckupSnapshots(a, b)
	byID := map[string]CheckupDiffRow{}
	for _, r := range rows {
		byID[r.ID] = r
	}
	if _, ok := byID["L2.account.A1.balance"]; ok {
		t.Fatalf("同值同状态项不应列出: %+v", byID["L2.account.A1.balance"])
	}
	if r := byID["L2.token.T1.total_supply"]; r.Change != "value_changed" || r.Delta != "50" || !r.Expected || r.OldValue != "100" || r.NewValue != "150" {
		t.Fatalf("数值变化行不对: %+v", r)
	}
	if r := byID["L2.token.T1.metadata"]; r.Change != "status_changed" || r.OldStatus != "pass" || r.NewStatus != "fail" {
		t.Fatalf("状态变化行不对: %+v", r)
	}
	if r := byID["L2.account.A1.new"]; r.Change != "added" || r.NewStatus != "warn" {
		t.Fatalf("新增行不对: %+v", r)
	}
	if r := byID["L2.account.A1.old"]; r.Change != "removed" || r.OldValue != "x" {
		t.Fatalf("移除行不对: %+v", r)
	}
	if r := byID["fact.chainHead.height"]; r.Change != "value_changed" || r.Delta != "2" || !r.Expected {
		t.Fatalf("fact 高度变化行不对: %+v", r)
	}
	if _, ok := byID["fact.network"]; ok {
		t.Fatalf("同值 fact 不应列出")
	}
	// 相同快照 diff 为空
	if same := diffCheckupSnapshots(b, b); len(same) != 0 {
		t.Fatalf("相同快照 diff 应为空, got %d", len(same))
	}
}

func TestCheckCoverageDrift(t *testing.T) {
	prev := map[string]any{
		"layers":  []any{"L0", "L1", "L2"},
		"checks":  []any{"L0.env", "L1.local", "L2.token"},
		"blind":   []any{"account.tx_count"},
		"pending": float64(1),
	}
	cur := map[string]any{
		"layers":  []string{"L0", "L1", "L2"},
		"checks":  []string{"L0.env", "L1.local"},
		"blind":   []string{"account.tx_count", "token.holder_count"},
		"pending": 3,
	}
	items := checkCoverageDrift(prev, cur)
	if len(items) != 1 {
		t.Fatalf("应输出 1 条漂移项, got %d", len(items))
	}
	it := items[0]
	if it.ID != "L4.coverage.drift" || it.Layer != "L4" || it.Status != CheckupStatusWarn || it.Category != CheckupCatConfig {
		t.Fatalf("漂移项字段不对: %+v", it)
	}
	if it.Evidence["pendingDelta"] != 2 || it.Evidence["pendingBefore"] != 1 || it.Evidence["pendingAfter"] != 3 {
		t.Fatalf("pending 证据不对: %+v", it.Evidence)
	}
	for _, want := range []string{"检查项减少", "pending 抬头 1→3", "新增盲区"} {
		if !containsStr(it.Conclusion, want) {
			t.Fatalf("结论应包含 %q: %s", want, it.Conclusion)
		}
	}
	if want := checkupCoverageStringSet(it.Evidence["removedChecks"]); !want["L2.token"] {
		t.Fatalf("removedChecks 应含 L2.token: %v", it.Evidence["removedChecks"])
	}
	// 无漂移 → pass
	same := checkCoverageDrift(prev, prev)
	if len(same) != 1 || same[0].Status != CheckupStatusPass || same[0].Conclusion != "覆盖无漂移" {
		t.Fatalf("同覆盖应 pass: %+v", same)
	}
	// 首次 → skip
	first := checkCoverageDrift(nil, cur)
	if len(first) != 1 || first[0].Status != CheckupStatusSkip {
		t.Fatalf("首次应 skip: %+v", first)
	}
}

func containsStr(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 || indexOfStr(s, sub) >= 0)
}

func indexOfStr(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func TestCheckupHistoryHookSnapshotBaselineAndDrift(t *testing.T) {
	oldDir := checkupDir
	checkupDir = t.TempDir()
	t.Cleanup(func() { checkupDir = oldDir })

	run1 := &CheckupRun{
		ID: "20261217-100000-aaaa", Mode: "readonly", Trigger: "manual", Status: CheckupRunDone,
		StartedAt: 1000, FinishedAt: 2000, DurationMs: 1000,
		ChainHead: map[string]any{"height": uint64(10), "chainId": uint64(1)},
		LayersData: []CheckupLayer{{Layer: "L2", Title: "三方对账", Items: []CheckupItem{
			{ID: "L2.token.T1.total_supply", Layer: "L2", Group: "token", Status: "pass", Evidence: map[string]any{"onchain": "100"}},
			{ID: "L2.token.T1.metadata", Layer: "L2", Group: "token", Status: "fail", Evidence: map[string]any{"onchain": "MIL"}},
		}}},
	}
	run1.Summary = summarizeCheckup(run1.LayersData)
	checkupHistoryAfterRun(run1)
	// 快照已落盘
	if _, ok := loadCheckupSnapshot(checkupDir, run1.ID); !ok {
		t.Fatalf("run1 快照应已落盘")
	}
	// 首份快照:覆盖漂移为 skip 占位,并已并入 L4 层
	var drift1 *CheckupItem
	for i := range run1.LayersData {
		if run1.LayersData[i].Layer == "L4" {
			for j := range run1.LayersData[i].Items {
				if run1.LayersData[i].Items[j].ID == "L4.coverage.drift" {
					drift1 = &run1.LayersData[i].Items[j]
				}
			}
		}
	}
	if drift1 == nil || drift1.Status != CheckupStatusSkip {
		t.Fatalf("首份快照漂移项应为 skip: %+v", drift1)
	}
	if err := saveCheckupBaseline(checkupDir, run1.ID); err != nil {
		t.Fatal(err)
	}

	run2 := &CheckupRun{
		ID: "20261217-110000-bbbb", Mode: "readonly", Trigger: "manual", Status: CheckupRunDone,
		StartedAt: 3000, FinishedAt: 4000, DurationMs: 1000,
		ChainHead: map[string]any{"height": uint64(11), "chainId": uint64(1)},
		LayersData: []CheckupLayer{{Layer: "L2", Title: "三方对账", Items: []CheckupItem{
			{ID: "L2.token.T1.total_supply", Layer: "L2", Group: "token", Status: "pass", Evidence: map[string]any{"onchain": "120"}},
			{ID: "L2.token.T1.metadata", Layer: "L2", Group: "token", Status: "pass", Evidence: map[string]any{"onchain": "MIL"}},  // 修复
			{ID: "L2.vesting.V1.accounting", Layer: "L2", Group: "vesting", Status: "fail", Evidence: map[string]any{"left": "1"}}, // 新增失败
			{ID: "L2.token.T2.holder", Layer: "L2", Group: "token", Status: "skip"},                                                // pending 抬头
		}}},
	}
	run2.Summary = summarizeCheckup(run2.LayersData)
	checkupHistoryAfterRun(run2)

	// 基线对比:新增失败 c、修复 metadata,计数变化
	if run2.BaselineDiff == nil {
		t.Fatalf("run2 应有 BaselineDiff")
	}
	if run2.BaselineDiff["baselineRunId"] != run1.ID {
		t.Fatalf("baselineRunId 不对: %v", run2.BaselineDiff["baselineRunId"])
	}
	newFails, _ := run2.BaselineDiff["newFails"].([]string)
	fixed, _ := run2.BaselineDiff["fixed"].([]string)
	if len(newFails) != 1 || newFails[0] != "L2.vesting.V1.accounting" {
		t.Fatalf("newFails 应含新增失败项: %v", run2.BaselineDiff["newFails"])
	}
	if len(fixed) != 1 || fixed[0] != "L2.token.T1.metadata" {
		t.Fatalf("fixed 应含修复项: %v", run2.BaselineDiff["fixed"])
	}

	// 覆盖漂移:run2 多出 skip pending 从 0→1 → warn 项并入 L4 层
	var drift2 *CheckupItem
	for i := range run2.LayersData {
		if run2.LayersData[i].Layer == "L4" {
			for j := range run2.LayersData[i].Items {
				if run2.LayersData[i].Items[j].ID == "L4.coverage.drift" {
					drift2 = &run2.LayersData[i].Items[j]
				}
			}
		}
	}
	if drift2 == nil || drift2.Status != CheckupStatusWarn {
		t.Fatalf("run2 覆盖漂移应为 warn: %+v", drift2)
	}
	if !containsStr(drift2.Conclusion, "pending 抬头 0→1") {
		t.Fatalf("漂移结论应提示 pending 抬头: %s", drift2.Conclusion)
	}
	// summary 已把 drift 计入
	if run2.Summary.Fail != 1 || run2.Summary.Warn != 1 || run2.Summary.Skip != 1 {
		t.Fatalf("run2 summary 重算不对: %+v", run2.Summary)
	}

	// 快照列表倒序
	list := listCheckupSnapshots(checkupDir)
	if len(list) != 2 || list[0].RunID != run2.ID || list[1].RunID != run1.ID {
		t.Fatalf("快照列表顺序不对: %+v", list)
	}
	// 落盘 JSON 可读且含 coverage
	raw, err := os.ReadFile(filepath.Join(checkupSnapshotsDir(checkupDir), run2.ID+".json"))
	if err != nil || len(raw) == 0 {
		t.Fatalf("快照文件读取失败: %v", err)
	}
	var snap CheckupSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil || snap.RunID != run2.ID || snap.Coverage == nil {
		t.Fatalf("快照 JSON 不对: %v %+v", err, snap)
	}
}

func TestCheckupHistoryREST(t *testing.T) {
	r, _ := setupCheckupAPITest(t, checkupLayerDef{Layer: "L9", Title: "临时", Fn: func(cc *checkupCtx) []CheckupItem { return nil }})
	mk := func(id string, start int64, status string, val string) *CheckupRun {
		run := &CheckupRun{
			ID: id, Mode: "readonly", Trigger: "manual", Status: CheckupRunDone,
			StartedAt: start, FinishedAt: start + 100, DurationMs: 100,
			LayersData: []CheckupLayer{{Layer: "L1", Title: "接口", Items: []CheckupItem{{ID: "L1.local.health", Layer: "L1", Group: "local", Status: status, Evidence: map[string]any{"onchain": val}}}}},
		}
		run.Summary = summarizeCheckup(run.LayersData)
		return run
	}
	run1 := mk("20261217-100000-aaaa", 1000, "fail", "1")
	checkupHistoryAfterRun(run1)
	_ = saveCheckupRun(checkupDir, run1)
	run2 := mk("20261217-110000-bbbb", 2000, "pass", "2")
	checkupHistoryAfterRun(run2)
	_ = saveCheckupRun(checkupDir, run2)

	// snapshots
	code, out := doCheckupJSON(t, r, "GET", "/api/checkup/snapshots", "")
	if code != 200 {
		t.Fatalf("snapshots HTTP %d %v", code, out)
	}
	sdata := checkupRespData(t, out)
	if n, _ := sdata["count"].(float64); n != 2 {
		t.Fatalf("snapshots count want 2 got %v", sdata["count"])
	}
	// diff 默认最新两份
	code, out = doCheckupJSON(t, r, "GET", "/api/checkup/diff", "")
	if code != 200 {
		t.Fatalf("diff HTTP %d", code)
	}
	ddata := checkupRespData(t, out)
	changes, _ := ddata["changes"].([]any)
	if len(changes) == 0 {
		t.Fatalf("diff 应有变化行: %v", ddata)
	}
	found := false
	for _, ch := range changes {
		row, _ := ch.(map[string]any)
		if row["id"] == "L1.local.health" && row["change"] == "status_changed" {
			found = true
		}
	}
	if !found {
		t.Fatalf("diff 应含 L1.local.health 状态变化: %v", changes)
	}
	// baseline 设置
	code, out = doCheckupJSON(t, r, "POST", "/api/checkup/baseline", `{"runId":"`+run1.ID+`"}`)
	if code != 200 {
		t.Fatalf("baseline HTTP %d %v", code, out)
	}
	if b, ok := loadCheckupBaseline(checkupDir); !ok || b.RunID != run1.ID {
		t.Fatalf("基线未保存: %+v", b)
	}
	// trend: 时间升序 + health 字段
	code, out = doCheckupJSON(t, r, "GET", "/api/checkup/trend?limit=10", "")
	if code != 200 {
		t.Fatalf("trend HTTP %d", code)
	}
	tdata := checkupRespData(t, out)
	pts, _ := tdata["points"].([]any)
	if len(pts) != 2 {
		t.Fatalf("trend points want 2 got %d", len(pts))
	}
	first, _ := pts[0].(map[string]any)
	second, _ := pts[1].(map[string]any)
	if first["runId"] != run1.ID || second["runId"] != run2.ID {
		t.Fatalf("trend 应时间升序: %v", pts)
	}
	if first["health"] == nil || second["health"] == nil || tdata["baselineRunId"] != run1.ID {
		t.Fatalf("trend 字段缺失: %v", tdata)
	}
	// baseline 校验:不存在的 run → 404;非法 runId → 400
	if code, _ := doCheckupJSON(t, r, "POST", "/api/checkup/baseline", `{"runId":"20261217-100000-ffff"}`); code != 404 {
		t.Fatalf("不存在 run 应 404, got %d", code)
	}
	if code, _ := doCheckupJSON(t, r, "POST", "/api/checkup/baseline", `{"runId":"../bad"}`); code != 400 {
		t.Fatalf("非法 runId 应 400, got %d", code)
	}
}
