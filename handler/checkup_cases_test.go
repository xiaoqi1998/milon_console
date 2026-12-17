package handler

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateCheckupCase(t *testing.T) {
	// 内置 5 个用例必须全部合法
	builtins := checkupBuiltinCases()
	if len(builtins) != 5 {
		t.Fatalf("内置用例应为 5 个, got %d", len(builtins))
	}
	for _, c := range builtins {
		if err := validateCheckupCase(c); err != nil {
			t.Fatalf("内置用例 %s 校验失败: %v", c.ID, err)
		}
	}
	readonlyCount, writeCount := 0, 0
	for _, c := range builtins {
		if checkupCaseRequiresWrite(c) {
			writeCount++
		} else {
			readonlyCount++
		}
	}
	if readonlyCount != 1 || writeCount != 4 {
		t.Fatalf("内置用例应 1 只读 + 4 写, got %d/%d", readonlyCount, writeCount)
	}
	// 非法 op
	bad := checkupCase{ID: "case.bad.op", Title: "x", Steps: []checkupCaseStep{{Kind: "assert", Op: "ne", Target: "a"}}}
	if err := validateCheckupCase(bad); err == nil || !strings.Contains(err.Error(), "未知断言 op") {
		t.Fatalf("非法 op 应校验失败, got %v", err)
	}
	// 非法 action
	bad2 := checkupCase{ID: "case.bad.action", Title: "x", Steps: []checkupCaseStep{{Kind: "call", Action: "shell.exec"}}}
	if err := validateCheckupCase(bad2); err == nil || !strings.Contains(err.Error(), "未知 action") {
		t.Fatalf("非法 action 应校验失败, got %v", err)
	}
	// 非法 id
	if err := validateCheckupCase(checkupCase{ID: "../x", Title: "x", Steps: []checkupCaseStep{{Kind: "assert", Op: "exists", Target: "a"}}}); err == nil {
		t.Fatalf("非法 id 应校验失败")
	}
	// 无 step
	if err := validateCheckupCase(checkupCase{ID: "case.empty", Title: "x"}); err == nil {
		t.Fatalf("无步骤应校验失败")
	}
	// view.call 缺 method
	bad3 := checkupCase{ID: "case.bad.view", Title: "x", Steps: []checkupCaseStep{{Kind: "call", Action: "view.call", App: "token"}}}
	if err := validateCheckupCase(bad3); err == nil {
		t.Fatalf("view.call 缺 method 应校验失败")
	}
}

func TestCheckupCaseAssertOps(t *testing.T) {
	cases := []struct {
		name     string
		op       string
		actual   any
		expected any
		want     bool
	}{
		{"eq 字符串相等", "eq", "100", "100", true},
		{"eq 数值等价", "eq", uint64(100), "100", true},
		{"eq 不等", "eq", "100", "101", false},
		{"in 命中", "in", "a", []any{"a", "b"}, true},
		{"in 未命中", "in", "c", []any{"a", "b"}, false},
		{"in 非数组", "in", "a", "a", false},
		{"gte 大于", "gte", "10", "9", true},
		{"gte 等于", "gte", "10", "10", true},
		{"gte 小于", "gte", "8", "9", false},
		{"gte 非数值", "gte", "abc", "9", false},
		{"contains 命中", "contains", "hello world", "world", true},
		{"contains 未命中", "contains", "hello", "world", false},
		{"exists 非空", "exists", "x", nil, true},
		{"exists 空值", "exists", nil, nil, false},
		{"未知 op", "ne", "a", "a", false},
	}
	for _, tc := range cases {
		got, _ := checkupCaseEvalAssert(tc.op, tc.actual, tc.expected)
		if got != tc.want {
			t.Fatalf("%s: op=%s actual=%v expected=%v want=%v got=%v", tc.name, tc.op, tc.actual, tc.expected, tc.want, got)
		}
	}
}

func TestRunCheckupCaseReadonly(t *testing.T) {
	// 1) 纯 setup + assert,不碰网络
	c := checkupCase{ID: "case.const.eq", Title: "常量断言", Mode: "readonly", Steps: []checkupCaseStep{
		{Kind: "setup", Action: "const", As: "n", Value: "5"},
		{Kind: "assert", Op: "eq", Target: "n", Value: "5"},
		{Kind: "assert", Op: "gte", Target: "n", Value: "4"},
		{Kind: "assert", Op: "in", Target: "n", Value: []any{"4", "5"}},
		{Kind: "assert", Op: "exists", Target: "n"},
	}}
	cc := &checkupCtx{Ctx: context.Background(), Mode: CheckupModeReadonly}
	it := runCheckupCase(cc, c)
	if it.Status != CheckupStatusPass || it.Layer != "L5" || it.ID != "L5.case.case.const.eq" {
		t.Fatalf("只读用例应通过: %+v", it)
	}
	steps, _ := it.Evidence["steps"].([]checkupCaseStepResult)
	if len(steps) != 5 || !steps[0].OK || !steps[4].OK {
		t.Fatalf("步骤时间线应 5 步全 ok: %+v", it.Evidence["steps"])
	}

	// 2) view.call + scan.get + 断言,走 fake reader / fake scan
	cc2 := &checkupCtx{Ctx: context.Background(), Mode: CheckupModeReadonly}
	cc2.reader = &fakeCheckupReader{viewFn: func(app, method string, args map[string]any) (any, error) {
		if app == "token" && method == "TotalSupply" && args["token"] == "T1" {
			return uint64(100), nil
		}
		return nil, fmt.Errorf("unexpected %s.%s", app, method)
	}}
	newFakeCheckupScan(t, map[string]any{
		"/index/token_list": map[string]any{"list": []any{map[string]any{"token": "T1"}}, "total": 1},
	})
	c2 := checkupCase{ID: "case.read.net", Title: "读链与索引", Mode: "readonly", Steps: []checkupCaseStep{
		{Kind: "call", Action: "view.call", App: "token", Method: "TotalSupply", Args: map[string]any{"token": "T1"}, As: "sup"},
		{Kind: "assert", Op: "eq", Target: "sup", Value: "100"},
		{Kind: "call", Action: "scan.get", Path: "/index/token_list", As: "list"},
		{Kind: "assert", Op: "gte", Target: "list.total", Value: 1},
		{Kind: "assert", Op: "contains", Target: "list.list.0.token", Value: "T1"},
	}}
	it2 := runCheckupCase(cc2, c2)
	if it2.Status != CheckupStatusPass {
		t.Fatalf("读链/索引用例应通过: %+v evidence=%+v", it2, it2.Evidence)
	}

	// 3) 断言失败 → fail/case
	c3 := checkupCase{ID: "case.fail.assert", Title: "断言失败", Steps: []checkupCaseStep{
		{Kind: "setup", Action: "const", As: "n", Value: "5"},
		{Kind: "assert", Op: "eq", Target: "n", Value: "6"},
	}}
	it3 := runCheckupCase(cc, c3)
	if it3.Status != CheckupStatusFail || it3.Category != CheckupCatCase || !strings.Contains(it3.Conclusion, "断言失败") {
		t.Fatalf("断言失败应 fail/case: %+v", it3)
	}

	// 4) 内置只读用例 case.idl.metadata 不碰网络即可通过
	it4 := runCheckupCase(cc, checkupBuiltinCases()[0])
	if it4.Status != CheckupStatusPass {
		t.Fatalf("case.idl.metadata 应通过: %+v evidence=%+v", it4, it4.Evidence)
	}
}

func TestWriteCaseSkippedInReadonly(t *testing.T) {
	c := checkupCase{ID: "case.transfer.x", Title: "转账", Mode: "write", Steps: []checkupCaseStep{
		{Kind: "call", Action: "sdk.transfer", From: "A", To: "B", Amount: "1", As: "tx"},
		{Kind: "assert", Op: "exists", Target: "tx"},
	}}
	cc := &checkupCtx{Ctx: context.Background(), Mode: CheckupModeReadonly}
	it := runCheckupCase(cc, c)
	if it.Status != CheckupStatusSkip {
		t.Fatalf("只读 run 中写用例应 skip: %+v", it)
	}
	if !strings.Contains(it.Conclusion, "write case") || it.Evidence["reason"] != "write case" {
		t.Fatalf("skip 原因应含 write case: %+v", it)
	}
	// 没有显式 Mode=write 的 cc 也 skip
	it2 := runCheckupCase(&checkupCtx{Ctx: context.Background()}, c)
	if it2.Status != CheckupStatusSkip {
		t.Fatalf("缺省模式应视为只读 skip: %+v", it2)
	}
	// 即使 mode 没写 write,只要含 sdk.transfer 也算写用例
	c2 := c
	c2.Mode = ""
	if !checkupCaseRequiresWrite(c2) {
		t.Fatalf("含 sdk.transfer 的用例应识别为写用例")
	}
	it3 := runCheckupCase(cc, c2)
	if it3.Status != CheckupStatusSkip {
		t.Fatalf("含写动作用例在只读 run 应 skip: %+v", it3)
	}
	// mode=write 但执行器未注册 → skip(不炸)
	tr, tk := checkupCaseWriteHandlers["sdk.transfer"], checkupCaseWriteHandlers["sdk.approve"]
	delete(checkupCaseWriteHandlers, "sdk.transfer")
	delete(checkupCaseWriteHandlers, "sdk.approve")
	defer func() {
		checkupCaseWriteHandlers["sdk.transfer"] = tr
		checkupCaseWriteHandlers["sdk.approve"] = tk
	}()
	ccw := &checkupCtx{Ctx: context.Background(), Mode: CheckupModeWrite}
	it4 := runCheckupCase(ccw, c)
	if it4.Status != CheckupStatusSkip || !strings.Contains(it4.Conclusion, "执行器未就绪") {
		t.Fatalf("写模式无执行器应 skip: %+v", it4)
	}
}

func TestLoadCheckupCasesAndSeed(t *testing.T) {
	dir := t.TempDir()
	ensureCheckupSeedCases(dir)
	cases, errs := loadCheckupCases(dir)
	if len(cases) != 5 || len(errs) != 0 {
		t.Fatalf("种子后应 5 个用例无错误, got %d / %v", len(cases), errs)
	}
	if cases[0].ID > cases[1].ID {
		t.Fatalf("用例应按 ID 排序: %+v", cases[0].ID)
	}
	// 再次 ensure 不覆盖已有(写一个标记用例后调用)
	custom := checkupCase{ID: "case.custom.zzz", Title: "自定义", Steps: []checkupCaseStep{{Kind: "assert", Op: "exists", Target: "x"}}}
	if err := writeCheckupCase(dir, custom); err != nil {
		t.Fatal(err)
	}
	ensureCheckupSeedCases(dir)
	cases2, _ := loadCheckupCases(dir)
	if len(cases2) != 6 {
		t.Fatalf("已有用例后 ensure 不应重复写入, got %d", len(cases2))
	}
	// 坏文件进 errors
	if err := os.WriteFile(filepath.Join(checkupCasesDir(dir), "bad.json"), []byte(`{"id":"bad","title":"坏用例","steps":[{"kind":"assert","op":"nope","target":"x"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	_, errs2 := loadCheckupCases(dir)
	if len(errs2) != 1 || !strings.Contains(errs2[0], "未知断言 op") {
		t.Fatalf("坏用例应进入 errors: %v", errs2)
	}
}

func TestRunCheckupL5Layer(t *testing.T) {
	if getCheckupLayer("L5") == nil || getCheckupLayer("L5").Title != "场景用例" {
		t.Fatalf("L5 层未注册或标题不对: %+v", getCheckupLayer("L5"))
	}
	oldDir := checkupDir
	checkupDir = t.TempDir()
	t.Cleanup(func() { checkupDir = oldDir })
	cc := &checkupCtx{Ctx: context.Background(), Mode: CheckupModeReadonly}
	items := runCheckupL5(cc)
	if len(items) != 5 {
		t.Fatalf("L5 应产出 5 项(1 只读通过 + 4 写跳过), got %d", len(items))
	}
	pass, skip := 0, 0
	for _, it := range items {
		if it.Layer != "L5" {
			t.Fatalf("Layer 应为 L5: %+v", it)
		}
		switch it.Status {
		case CheckupStatusPass:
			pass++
		case CheckupStatusSkip:
			skip++
		default:
			t.Fatalf("只读 run 不应出现其它状态: %+v", it)
		}
	}
	if pass != 1 || skip != 4 {
		t.Fatalf("应为 1 pass + 4 skip, got %d/%d", pass, skip)
	}
}

func TestCheckupCasesREST(t *testing.T) {
	r, _ := setupCheckupAPITest(t, checkupLayerDef{Layer: "L9", Title: "临时", Fn: func(cc *checkupCtx) []CheckupItem { return nil }})
	// 列表自动种子 5 个
	code, out := doCheckupJSON(t, r, "GET", "/api/checkup/cases", "")
	if code != 200 {
		t.Fatalf("cases list HTTP %d", code)
	}
	data := checkupRespData(t, out)
	if n, _ := data["count"].(float64); n != 5 {
		t.Fatalf("应种子 5 个用例, got %v", data["count"])
	}
	// 创建非法 op → 400
	badBody := `{"id":"case.bad","title":"bad","steps":[{"kind":"assert","op":"ne","target":"x"}]}`
	if code, _ := doCheckupJSON(t, r, "POST", "/api/checkup/cases", badBody); code != 400 {
		t.Fatalf("非法用例应 400, got %d", code)
	}
	// 创建合法用例
	goodBody := `{"id":"case.rest.demo","title":"REST 演示","mode":"readonly","steps":[{"kind":"setup","action":"const","as":"n","value":"7"},{"kind":"assert","op":"eq","target":"n","value":"7"}]}`
	if code, out := doCheckupJSON(t, r, "POST", "/api/checkup/cases", goodBody); code != 200 {
		t.Fatalf("创建用例应 200, got %d %v", code, out)
	}
	// 重复创建 → 409
	if code, _ := doCheckupJSON(t, r, "POST", "/api/checkup/cases", goodBody); code != 409 {
		t.Fatalf("重复创建应 409, got %d", code)
	}
	// 更新
	updBody := `{"id":"case.rest.demo","title":"REST 演示 v2","mode":"readonly","steps":[{"kind":"setup","action":"const","as":"n","value":"8"},{"kind":"assert","op":"gte","target":"n","value":"8"}]}`
	if code, out := doCheckupJSON(t, r, "PUT", "/api/checkup/cases/case.rest.demo", updBody); code != 200 {
		t.Fatalf("更新用例应 200, got %d %v", code, out)
	}
	// 执行
	code, out = doCheckupJSON(t, r, "POST", "/api/checkup/cases/case.rest.demo/run", `{"mode":"readonly"}`)
	if code != 200 {
		t.Fatalf("执行用例 HTTP %d %v", code, out)
	}
	itemData := checkupRespData(t, out)
	if itemData["status"] != "pass" {
		t.Fatalf("执行自定义用例应 pass: %v", itemData)
	}
	// 执行内置只读用例
	code, out = doCheckupJSON(t, r, "POST", "/api/checkup/cases/case.idl.metadata/run", `{}`)
	if code != 200 || checkupRespData(t, out)["status"] != "pass" {
		t.Fatalf("内置只读用例应 pass: %d %v", code, out)
	}
	// 执行写用例(默认只读)→ skip
	code, out = doCheckupJSON(t, r, "POST", "/api/checkup/cases/case.transfer.ok/run", `{}`)
	if code != 200 || checkupRespData(t, out)["status"] != "skip" {
		t.Fatalf("只读执行写用例应 skip: %d %v", code, out)
	}
	// 删除
	if code, _ := doCheckupJSON(t, r, "DELETE", "/api/checkup/cases/case.rest.demo", ""); code != 200 {
		t.Fatalf("删除用例应 200, got %d", code)
	}
	if code, _ := doCheckupJSON(t, r, "DELETE", "/api/checkup/cases/case.rest.demo", ""); code != 404 {
		t.Fatalf("重复删除应 404, got %d", code)
	}
}
