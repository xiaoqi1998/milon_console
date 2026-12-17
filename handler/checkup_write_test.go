package handler

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func checkupWriteTestCtx(mode string, token string) *checkupCtx {
	cc := &checkupCtx{Ctx: context.Background(), Mode: mode}
	cc.targetsOnce.Do(func() {})
	if token != "" {
		cc.targets.Tokens = []checkupTarget{{Kind: "token", Address: token}}
	}
	return cc
}

func checkupWriteSetupAccounts(t *testing.T) string {
	t.Helper()
	oldPath, oldFaucet, oldExec := checkupAccountsPath, checkupWriteFaucet, checkupWriteExecute
	dir := t.TempDir()
	checkupAccountsPath = dir + "/accounts.json"
	faucetCalls := 0
	checkupWriteFaucet = func(cc *checkupCtx, acct AccountBookEntry) (string, error) {
		faucetCalls++
		return "ok", nil
	}
	t.Cleanup(func() {
		checkupAccountsPath, checkupWriteFaucet, checkupWriteExecute = oldPath, oldFaucet, oldExec
		_ = faucetCalls
	})
	return dir
}

func TestEnsureCheckupAccounts(t *testing.T) {
	dir := checkupWriteSetupAccounts(t)
	rows, err := ensureCheckupAccounts(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("应派生 2 个账户, got %d", len(rows))
	}
	if rows[0].Name != "checkup:sender" || rows[1].Name != "checkup:receiver" {
		t.Fatalf("账户名不对: %+v", rows)
	}
	if rows[0].Address == "" || rows[0].Address == rows[1].Address {
		t.Fatalf("地址应非空且互不相同: %+v", rows)
	}
	raw, err := os.ReadFile(dir + "/accounts.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) == 0 || !strings.Contains(string(raw), "checkup:sender") {
		t.Fatalf("账户文件应落盘")
	}
	// 第二次读盘复用,不再派生新地址
	rows2, err := ensureCheckupAccounts(nil)
	if err != nil || len(rows2) != 2 || rows2[0].Address != rows[0].Address {
		t.Fatalf("二次读取应稳定不变: %v %+v", err, rows2)
	}
	// 公开视图绝不含 privateKey
	view := checkupWriteAccountView(rows[0])
	if _, has := view["privateKey"]; has {
		t.Fatalf("视图不应含 privateKey")
	}
	if rows[0].PrivateKey == "" {
		t.Fatalf("落盘账户应含私钥(0600 本地文件)")
	}
}

func TestWriteModeReadonlyZeroCalls(t *testing.T) {
	var dir string
	dir = checkupWriteSetupAccounts(t)
	if _, err := ensureCheckupAccounts(nil); err != nil {
		t.Fatal(err)
	}
	_ = dir
	calls := 0
	checkupWriteExecute = func(cc *checkupCtx, call checkupWriteCall) (checkupWriteResult, error) {
		calls++
		return checkupWriteResult{TxHash: "0xok"}, nil
	}
	cc := checkupWriteTestCtx(CheckupModeReadonly, "T1")
	items := append(checkWriteIdempotentReplay(cc), checkWriteNegativeCases(cc)...)
	items = append(items, checkWriteBoundarySimulate(cc)...)
	if len(items) != 3 {
		t.Fatalf("只读应返回 3 个 skip 占位, got %d", len(items))
	}
	for _, it := range items {
		if it.Status != CheckupStatusSkip || it.Conclusion != "write mode off" {
			t.Fatalf("只读写检查应 skip write mode off: %+v", it)
		}
		if it.Evidence["reason"] != "write mode off" {
			t.Fatalf("evidence.reason 应为 write mode off: %+v", it.Evidence)
		}
	}
	// 缺省 Mode 也视为只读
	ccNone := checkupWriteTestCtx("", "T1")
	_ = checkWriteBoundarySimulate(ccNone)
	if calls != 0 {
		t.Fatalf("只读 run 不应调用写执行器, got %d", calls)
	}
}

func TestWriteIdempotentReplay(t *testing.T) {
	checkupWriteSetupAccounts(t)
	if _, err := ensureCheckupAccounts(nil); err != nil {
		t.Fatal(err)
	}
	// 同 txHash → pass
	calls := 0
	checkupWriteExecute = func(cc *checkupCtx, call checkupWriteCall) (checkupWriteResult, error) {
		calls++
		return checkupWriteResult{TxHash: "0xabc"}, nil
	}
	cc := checkupWriteTestCtx(CheckupModeWrite, "T1")
	items := checkWriteIdempotentReplay(cc)
	if len(items) != 1 || items[0].Status != CheckupStatusPass {
		t.Fatalf("同 txHash 幂等重放应 pass: %+v", items)
	}
	if calls != 2 {
		t.Fatalf("幂等重放应调用 2 次, got %d", calls)
	}
	if items[0].Evidence["sameTxHash"] != true {
		t.Fatalf("evidence 应标 sameTxHash=true")
	}
	// 不同 txHash → fail/invariant
	seq := 0
	checkupWriteExecute = func(cc *checkupCtx, call checkupWriteCall) (checkupWriteResult, error) {
		seq++
		if seq == 1 {
			return checkupWriteResult{TxHash: "0xaaa"}, nil
		}
		return checkupWriteResult{TxHash: "0xbbb"}, nil
	}
	items = checkWriteIdempotentReplay(cc)
	if items[0].Status != CheckupStatusWarn || items[0].Category != CheckupCatObserved {
		t.Fatalf("不同 txHash 应 warn/observed(Transfer 非幂等操作): %+v", items[0])
	}
	// 首次执行 error → fail/api_error
	checkupWriteExecute = func(cc *checkupCtx, call checkupWriteCall) (checkupWriteResult, error) {
		return checkupWriteResult{}, context.DeadlineExceeded
	}
	items = checkWriteIdempotentReplay(cc)
	if items[0].Status != CheckupStatusFail || items[0].Category != CheckupCatAPIError {
		t.Fatalf("执行异常应 fail/api_error: %+v", items[0])
	}
}

func TestWriteNegativeCases(t *testing.T) {
	checkupWriteSetupAccounts(t)
	if _, err := ensureCheckupAccounts(nil); err != nil {
		t.Fatal(err)
	}
	cc := checkupWriteTestCtx(CheckupModeWrite, "T1")
	// 余额不足(合法 u64 上限)返回 513 → pass
	checkupWriteExecute = func(cc *checkupCtx, call checkupWriteCall) (checkupWriteResult, error) {
		return checkupWriteResult{Rejected: true, Code: 513, Message: "InsufficientBalance"}, nil
	}
	items := checkWriteNegativeCases(cc)
	if len(items) != 1 {
		t.Fatalf("负例应 1 项, got %d", len(items))
	}
	if items[0].Status != CheckupStatusPass {
		t.Fatalf("负例被拒应按预期 pass: %+v", items[0])
	}
	// 错误码不同 → warn/observed
	checkupWriteExecute = func(cc *checkupCtx, call checkupWriteCall) (checkupWriteResult, error) {
		return checkupWriteResult{Rejected: true, Code: 999, Message: "other"}, nil
	}
	items = checkWriteNegativeCases(cc)
	if items[0].Status != CheckupStatusWarn || items[0].Category != CheckupCatObserved {
		t.Fatalf("错误码不同应 warn/observed: %+v", items[0])
	}
	// 本应拒绝却成功 → fail
	checkupWriteExecute = func(cc *checkupCtx, call checkupWriteCall) (checkupWriteResult, error) {
		return checkupWriteResult{TxHash: "0x1"}, nil
	}
	items = checkWriteNegativeCases(cc)
	if items[0].Status != CheckupStatusFail || items[0].Category != CheckupCatInvariant {
		t.Fatalf("本应拒绝却成功应 fail/invariant: %+v", items[0])
	}
	// 崩溃 → fail/api_error
	checkupWriteExecute = func(cc *checkupCtx, call checkupWriteCall) (checkupWriteResult, error) {
		return checkupWriteResult{}, context.DeadlineExceeded
	}
	items = checkWriteNegativeCases(cc)
	if items[0].Status != CheckupStatusFail || items[0].Category != CheckupCatAPIError {
		t.Fatalf("崩溃应 fail/api_error: %+v", items[0])
	}
}

func TestWriteBoundarySimulate(t *testing.T) {
	checkupWriteSetupAccounts(t)
	if _, err := ensureCheckupAccounts(nil); err != nil {
		t.Fatal(err)
	}
	cc := checkupWriteTestCtx(CheckupModeWrite, "T1")
	submits := 0
	checkupWriteExecute = func(cc *checkupCtx, call checkupWriteCall) (checkupWriteResult, error) {
		if call.Submit {
			submits++
		}
		return checkupWriteResult{Simulated: true, SimulateOK: true, Receipt: map[string]any{"status": "ok"}}, nil
	}
	items := checkWriteBoundarySimulate(cc)
	if len(items) != 3 {
		t.Fatalf("边界应 3 项(0/1/max), got %d", len(items))
	}
	for _, it := range items {
		if it.Status != CheckupStatusPass {
			t.Fatalf("边界 simulate 正常应 pass: %+v", it)
		}
		if it.Evidence["submit"] != false || it.Evidence["simulateOnly"] != true {
			t.Fatalf("边界默认只 simulate: %+v", it.Evidence)
		}
		// evidence 不含 privateKey 字段
		raw, _ := json.Marshal(it.Evidence)
		if strings.Contains(string(raw), "privateKey") || strings.Contains(string(raw), "PrivateKey") {
			t.Fatalf("evidence 不应泄露私钥字段: %s", raw)
		}
	}
	if submits != 0 {
		t.Fatalf("边界默认不应 submit, got %d", submits)
	}
	// 崩溃/500 → fail
	checkupWriteExecute = func(cc *checkupCtx, call checkupWriteCall) (checkupWriteResult, error) {
		return checkupWriteResult{}, context.DeadlineExceeded
	}
	items = checkWriteBoundarySimulate(cc)
	if items[0].Status != CheckupStatusFail || items[0].Category != CheckupCatAPIError {
		t.Fatalf("边界崩溃应 fail/api_error: %+v", items[0])
	}
}

func TestRunCheckupL3ReadonlyWriteOff(t *testing.T) {
	checkupWriteSetupAccounts(t)
	calls := 0
	checkupWriteExecute = func(cc *checkupCtx, call checkupWriteCall) (checkupWriteResult, error) {
		calls++
		return checkupWriteResult{}, nil
	}
	oldDir := checkupDir
	checkupDir = t.TempDir()
	t.Cleanup(func() { checkupDir = oldDir })
	cc := checkupWriteTestCtx(CheckupModeReadonly, "")
	newFakeCheckupScan(t, map[string]any{})
	items := runCheckupL3(cc)
	found := 0
	for _, it := range items {
		if strings.HasPrefix(it.ID, "L3.write.") {
			found++
			if it.Status != CheckupStatusSkip {
				t.Fatalf("只读 L3 写项应 skip: %+v", it)
			}
		}
	}
	if found != 3 {
		t.Fatalf("L3 应包含 3 个写模式 skip 占位, got %d", found)
	}
	if calls != 0 {
		t.Fatalf("只读 L3 不应调用写执行器, got %d", calls)
	}
	// 写模式用例执行器已注册
	if checkupCaseWriteHandlers["sdk.transfer"] == nil || checkupCaseWriteHandlers["sdk.approve"] == nil {
		t.Fatalf("sdk.transfer / sdk.approve 写执行器应已注册")
	}
}
