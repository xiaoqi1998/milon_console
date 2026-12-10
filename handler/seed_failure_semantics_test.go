package handler

import (
	"errors"
	"fmt"
	"testing"
)

// ==================== P0-2 失败语义重定义(规格书第二节 2.3 判据) ====================

// TestSeedFinish_BusinessFailureNotTaskFailure 仅一条业务失败 → completed,不算任务失败。
func TestSeedFinish_BusinessFailureNotTaskFailure(t *testing.T) {
	c := newSeedReportCollector("j1", "h1")
	c.add(SeedStepResult{Action: "tok.mint", Status: seedStepOK})
	c.add(SeedStepResult{Action: "sft.slot", Status: seedStepFailed, Class: string(seedErrBusiness)})
	rep := c.finish("")
	if rep.Status != seedRunCompleted {
		t.Fatalf("business 失败不得判任务失败: %s", rep.Status)
	}
	if rep.Counts.Failed != 1 {
		t.Fatalf("failed 计数 = %d, want 1(仍如实统计)", rep.Counts.Failed)
	}
}

// TestSeedFinish_ObservedNotFailure 断言不符(observed)→ completed,observed 计数。
func TestSeedFinish_ObservedNotFailure(t *testing.T) {
	c := newSeedReportCollector("j1", "h1")
	c.add(SeedStepResult{Action: "tx.expect_fail", Status: seedStepObserved, Class: string(seedErrBusiness)})
	rep := c.finish("")
	if rep.Status != seedRunCompleted {
		t.Fatalf("observed 不得判任务失败: %s", rep.Status)
	}
	if rep.Counts.Observed != 1 {
		t.Fatalf("observed 计数 = %d, want 1", rep.Counts.Observed)
	}
	if rep.Counts.Failed != 0 {
		t.Fatalf("observed 不得计入 failed: %d", rep.Counts.Failed)
	}
}

// TestSeedFinish_FatalIsTaskFailure fatal → failed(整轮无意义)。
func TestSeedFinish_FatalIsTaskFailure(t *testing.T) {
	c := newSeedReportCollector("j1", "h1")
	c.add(SeedStepResult{Action: "preflight", Status: seedStepFatal, Class: string(seedErrFatal)})
	rep := c.finish("节点不可达")
	if rep.Status != seedRunFailed {
		t.Fatalf("fatal 应判 failed: %s", rep.Status)
	}
}

// TestSeedFinish_CompletedWithErrorsNeverProduced completed_with_errors 不再产生。
func TestSeedFinish_CompletedWithErrorsNeverProduced(t *testing.T) {
	c := newSeedReportCollector("j1", "h1")
	for i := 0; i < 10; i++ {
		c.add(SeedStepResult{Action: "tok.mint", Status: seedStepFailed, Class: string(seedErrBusiness)})
	}
	c.add(SeedStepResult{Action: "acct.faucet", Status: seedStepDeferred})
	rep := c.finish("")
	if rep.Status == "completed_with_errors" {
		t.Fatal("completed_with_errors 应永远不再产生")
	}
	if rep.Status != seedRunCompleted {
		t.Fatalf("大量 business 失败仍是 completed: %s", rep.Status)
	}
	if rep.Health.Failed != 10 || rep.Health.Deferred != 1 {
		t.Fatalf("health = %+v", rep.Health)
	}
	// rate = ok/(total-skipped-expected) = 0/(12-0-0) = 0
	if rep.Health.Rate != 0 {
		t.Fatalf("rate = %d, want 0", rep.Health.Rate)
	}
}

// TestSeedExecStep_AssertionMismatchIsObserved 断言型动作 failf → observed(不是 failed)。
func TestSeedExecStep_AssertionMismatchIsObserved(t *testing.T) {
	r := newExecStepRunner(t)
	withActionHandler(t, "tx.expect_fail", func(x *seedActCtx) seedStepOutcome {
		return x.failf("预期错误码 513 不符: 竟然成功") // handler 显式断言不符
	})
	spec := seedActionCatalogEntry(t, "tx.expect_fail")
	if !spec.Assertion {
		t.Fatal("tx.expect_fail 应是断言型")
	}
	r.execStep(seedResolvedAction{Spec: spec}, "insufficient:0")
	s := lastStep(t, r)
	if s.Status != seedStepObserved {
		t.Fatalf("断言不符应记 observed, got %s", s.Status)
	}
	if r.state.IsDone(seedActionsModule, "tx.expect_fail:insufficient:0") {
		t.Fatal("observed 不得落幂等键:环境可能变化,重跑应再探")
	}
}

// TestSeedExecStep_AssertionEnvErrorStillFailed 断言型动作的环境错误(裸错)仍走分级,非 observed。
func TestSeedExecStep_AssertionEnvErrorStillFailed(t *testing.T) {
	r := newExecStepRunner(t)
	withActionHandler(t, "tx.expect_fail", func(x *seedActCtx) seedStepOutcome {
		return seedStepOutcome{Err: fmt.Errorf("send tx: %w", errors.New(simErr + "verify queue full"))}
	})
	spec := seedActionCatalogEntry(t, "tx.expect_fail")
	r.execStep(seedResolvedAction{Spec: spec}, "insufficient:0")
	s := lastStep(t, r)
	// 环境瞬态错 → transient → 重试耗尽后 failed(不是 observed:这不是断言不符)
	if s.Status == seedStepObserved {
		t.Fatal("环境错误不得记 observed")
	}
}
