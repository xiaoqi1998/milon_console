package handler

import "testing"

// ==================== stepData 不得读到旧链残留 ====================
// 回归:stepData 只读 r.state(跨任务持久化的断点记录)。链重置后旧 state 未清,
// cmp.create_token 读到旧链的 credentialId(TTBccL6fXr…),而本任务
// cmp.credential_id 明明刚查到新值(Hdigxk4U…) → 「credential definition not found」。
//
// 修法:stepData 优先读本次运行的 report(内存),找不到才回落 state。

func TestSeedRunnerStepData_PrefersCurrentRun(t *testing.T) {
	r := &seedRunner{
		state: &SeedState{data: map[string]map[string]any{
			// 旧链残留
			"abc:actions": {"cmp.credential_id:SCUSD": map[string]any{
				"credentialId": "OLD-STALE-ID",
			}},
		}, prefix: "abc"},
		rep: newSeedReportCollector("t", "h"),
	}
	// 本次运行刚记录的新值
	r.rep.add(SeedStepResult{
		Action: "cmp.credential_id", Target: "SCUSD", Status: seedStepOK,
		Data: map[string]any{"credentialId": "NEW-FRESH-ID"},
	})

	got := r.stepStr("cmp.credential_id", "SCUSD", "credentialId")
	if got != "NEW-FRESH-ID" {
		t.Fatalf("应优先读本次运行结果, got %q", got)
	}
}

func TestSeedRunnerStepData_FallsBackToState(t *testing.T) {
	r := &seedRunner{
		state: &SeedState{data: map[string]map[string]any{
			"abc:actions": {"tok.create:ST01": map[string]any{"address": "ADDR-FROM-STATE"}},
		}, prefix: "abc"},
		rep: newSeedReportCollector("t", "h"),
	}
	// 本次运行没有该步骤 → 回落 state(断点续跑场景)
	got := r.stepStr("tok.create", "ST01", "address")
	if got != "ADDR-FROM-STATE" {
		t.Fatalf("应回落 state, got %q", got)
	}
}

func TestSeedRunnerStepData_MissingReturnsEmpty(t *testing.T) {
	r := &seedRunner{
		state: &SeedState{data: map[string]map[string]any{}, prefix: "abc"},
		rep:   newSeedReportCollector("t", "h"),
	}
	if got := r.stepStr("cmp.credential_id", "SCUSD", "credentialId"); got != "" {
		t.Fatalf("不存在应返回空, got %q", got)
	}
}

// TestSeedRunnerStepData_NoReport 无 report 时不 panic(纯 state 模式)。
func TestSeedRunnerStepData_NoReport(t *testing.T) {
	r := &seedRunner{
		state: &SeedState{data: map[string]map[string]any{
			"abc:actions": {"tok.create:ST01": map[string]any{"address": "A"}},
		}, prefix: "abc"},
	}
	if got := r.stepStr("tok.create", "ST01", "address"); got != "A" {
		t.Fatalf("无 report 应回落 state, got %q", got)
	}
}
