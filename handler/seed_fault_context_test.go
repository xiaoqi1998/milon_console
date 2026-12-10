package handler

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// ==================== 包装上下文不得充当链端语义(2026-12-08 full 实跑回归) ====================
// 现象:full 实跑 SFT 只有 1603/2000 张,19 个 frozen 场景槽位没铸出来,之后 3 次重跑全部跳过。
// 根因:动作 handler 抛错时用 fmt.Errorf("slot %s: %w", target, err) 把目标名包进文案,
// execStep 却对**整条文案**分级 —— 目标名 "set02|frozen" 里的 frozen 命中幂等关键词,
// 余额不足被记成「链端幂等命中」并落幂等键,之后每次重跑都跳过。
// 对照组 set01|frozen 走逐笔路径(文案 "dist slot N → user: …" 不含目标名),
// 被正确记 failed 后重跑补齐 —— 同一场景、同一链端错误,只差包装文案。
//
// 同根因的其它入口:tok.freeze_demo 的查询前缀 "frozen %s: %w";落在 5xx/10xx/12xx 的
// token id / slot id(与链端码同一正则);x.failf 文案里的目标名;panic 值;
// 断言型动作的「期望错误码 N 不符」前缀。

// simErr 链端 simulate 错误的实跑形态(新版 SDK 只回 Message)。
const simErr = "submit_tx returned error status 6: {Message:simulate tx error: "

// TestSeedStepErrClass_WrappedContextNotChainSemantic 包装进来的目标名/计数不是链端语义:
// 整条判 deferred / idempotent 时,被包装的链端原始错误自己也得认。
func TestSeedStepErrClass_WrappedContextNotChainSemantic(t *testing.T) {
	cases := []struct {
		name     string
		spec     SeedActionSpec
		err      error
		want     seedErrClass
		wantCode int
	}{
		{
			// 19 个冻结槽位的实跑形态:建槽时 admin 余额不足
			name: "目标名含 frozen + 余额不足(修前判 idempotent)",
			err:  fmt.Errorf("slot %s: %w", "set02|frozen", errors.New(simErr+"insufficient balance (available: 2806, required: 5424)}")),
			want: seedErrBusiness,
		},
		{
			name: "目标名含 frozen + 链端 513",
			err:  fmt.Errorf("slot %s: %w", "set02|frozen", errors.New(simErr+"TxFailurePayload { code: 513 }}")),
			want: seedErrDeferred, wantCode: 513,
		},
		{
			// 整条判幂等会先于 transient 短路,复核须按原始错误重新分级而不是一律 business
			name: "handler 前缀 frozen(tok.freeze_demo 查 FrozenOf)+ 节点繁忙",
			err:  fmt.Errorf("frozen %s: %w", "TK1", errors.New("submit_tx returned error status 4: {Message:verify queue full}")),
			want: seedErrTransient,
		},
		{
			name: "token id 1290 不是链端码",
			err:  fmt.Errorf("burn token %d: %w", 1290, errors.New(simErr+"holder not found}")),
			want: seedErrBusiness,
		},
		{
			name: "slot id 513 不是延后码",
			err:  fmt.Errorf("dist slot %d → %s: %w", 513, "user03", errors.New(simErr+"nonce invalid}")),
			want: seedErrBusiness,
		},
		{
			// 对照:链端自己说的才算(sft.slot 动作白名单认 "already frozen")
			name: "链端真幂等(文案)",
			spec: SeedActionSpec{ID: "sft.slot"},
			err:  fmt.Errorf("slot %s: %w", "set02|frozen", errors.New(simErr+"token already frozen}")),
			want: seedErrIdempotent,
		},
		{
			name: "链端真幂等(码 1290)",
			err:  fmt.Errorf("slot %s: %w", "set02|frozen", errors.New(simErr+"TxFailurePayload { code: 1290 }}")),
			want: seedErrIdempotent, wantCode: 1290,
		},
		{
			// 包装里的 token id 不得抢在链端码前面
			name: "包装数字 + 链端码 1282:取码以链端为准",
			err:  fmt.Errorf("burn token %d: %w", 1290, errors.New(simErr+"TxFailurePayload { code: 1282 }}")),
			want: seedErrIdempotent, wantCode: 1282,
		},
		{
			name: "链端真延后(冷却文案)",
			err:  fmt.Errorf("faucet %s: %w", "kycorg", errors.New(simErr+"faucet cooldown active (86286000 ms remaining)}")),
			want: seedErrDeferred,
		},
		{
			// 未包装的链端原始错误:没有内层可复核,沿用整条判定(acct.did 白名单)
			name: "未包装的链端幂等保持原判",
			spec: SeedActionSpec{ID: "acct.did"},
			err:  errors.New("DID name alias occupied by another subject"),
			want: seedErrIdempotent,
		},
		{
			// 非 deferred / idempotent 类别不复核:fatal 的语义靠外层前缀承载
			name: "外层 fatal 前缀保留",
			err:  fmt.Errorf("derive accounts: %w", errors.New("bad seed phrase")),
			want: seedErrFatal,
		},
		{
			name: "外层 ambiguous 保留",
			err:  fmt.Errorf("wait tx abc: %w", errors.New("context deadline exceeded")),
			want: seedErrAmbiguous,
		},
	}
	for _, c := range cases {
		class, codeSrc := seedStepErrClassForAction(c.spec, seedStepOutcome{Err: c.err})
		if class != c.want {
			t.Errorf("%s: 分级 = %q, 期望 %q", c.name, class, c.want)
		}
		if got := firstCode(codeSrc); got != c.wantCode {
			t.Errorf("%s: 取码 = %d, 期望 %d(文案 %q)", c.name, got, c.wantCode, codeSrc)
		}
	}
}

// TestSeedStepErrClass_ExplicitClassWins handler 自己的断言与 panic 不是链端语义:
// 显式 Class 直接采用,文案里的目标名不参与分级。
func TestSeedStepErrClass_ExplicitClassWins(t *testing.T) {
	got := (&seedActCtx{}).failf("SFT 场景 %q 不在计划中", "set02|frozen")
	if got.Class != seedErrBusiness {
		t.Fatalf("failf 须声明 business, got %q", got.Class)
	}
	if class, _ := seedStepErrClassForAction(SeedActionSpec{}, got); class != seedErrBusiness {
		t.Fatalf("业务断言被判成 %q(目标名里的 frozen 命中幂等关键词)", class)
	}
	// 显式分级优先于文案:即使文案看着像链端幂等
	forced := seedStepOutcome{Err: errors.New(simErr + "token already frozen}"), Class: seedErrBusiness}
	if class, _ := seedStepErrClassForAction(SeedActionSpec{}, forced); class != seedErrBusiness {
		t.Fatalf("显式 Class 应优先, got %q", class)
	}
}

// TestSeedActionWrapsKeepChainErrorUnwrappable handler 抛出的链端错误须用 %w 包装:
// seedStepErrClass 靠 errors.Unwrap 取回原始错误,%v / %s 包装会让复核落空。
// 白名单是透传链端消息的文案,前缀不含关键词与数字码。
func TestSeedActionWrapsKeepChainErrorUnwrappable(t *testing.T) {
	re := regexp.MustCompile(`seedStepOutcome\{((?:Class:\s*seedErr\w+,\s*)?)Err: fmt\.Errorf\("((?:[^"\\]|\\.)*)"`)
	allow := map[string]bool{
		"领水被拒且未允许跳过冷却: %s":  true,
		"credential id: %s": true,
	}
	for _, f := range []string{"seed_actions_steps.go", "seed_actions_runner.go"} {
		src := mustReadFile(t, f)
		for _, m := range re.FindAllStringSubmatch(src, -1) {
			if m[1] != "" || strings.HasSuffix(m[2], "%w") || allow[m[2]] {
				continue
			}
			t.Errorf("%s: 包装「%s」须以 %%w 结尾(业务断言请用 x.failf)", f, m[2])
		}
	}
}

// TestSeedAssertMismatchUsesFailf 断言型动作的「期望码不符」是业务失败:
// 文案前缀里的期望码(如 1283)此前会被当成链端返回码,判幂等后落键静默跳过。
func TestSeedAssertMismatchUsesFailf(t *testing.T) {
	src := mustReadFile(t, "seed_actions_steps.go")
	for _, want := range []string{
		`return x.failf("无证拦截错误码异常(期望 %v): %v", expect, truncateErr(err))`,
		`return x.failf("预期错误码 %d 不符: %v", expect, truncateErr(err))`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("断言码不符须用 x.failf 抛出(恒 business):缺 %s", want)
		}
	}
}

// ==================== execStep 端到端(假 handler,不触链) ====================

// newExecStepRunner 只够跑 execStep 的 runner:不触链,状态文件落在临时目录。
func newExecStepRunner(t *testing.T) *seedRunner {
	t.Helper()
	st := &SeedState{data: map[string]map[string]any{}, path: filepath.Join(t.TempDir(), "state.json")}
	st.UsePrefix("ns")
	return &seedRunner{
		state: st,
		accts: map[string]*SeedPlanAccount{},
		logf:  func(string, ...any) {},
		rep:   newSeedReportCollector("job", "cfg"),
	}
}

// withActionHandler 测试期内替换已注册动作的 handler,结束后还原。
func withActionHandler(t *testing.T, id string, fn seedActionFn) {
	t.Helper()
	old, ok := seedActionHandlers[id]
	if !ok {
		t.Fatalf("动作 %s 未注册", id)
	}
	seedActionHandlers[id] = fn
	t.Cleanup(func() { seedActionHandlers[id] = old })
}

func lastStep(t *testing.T, r *seedRunner) SeedStepResult {
	t.Helper()
	steps := r.rep.rep.Steps
	if len(steps) != 1 {
		t.Fatalf("报告应恰好 1 条, got %d: %+v", len(steps), steps)
	}
	return steps[len(steps)-1]
}

// TestSeedExecStep_WrappedTargetNotIdempotent 复现 19 个冻结槽位。
func TestSeedExecStep_WrappedTargetNotIdempotent(t *testing.T) {
	r := newExecStepRunner(t)
	withActionHandler(t, "sft.slot", func(x *seedActCtx) seedStepOutcome {
		return seedStepOutcome{Err: fmt.Errorf("slot %s: %w", x.target,
			errors.New(simErr+"insufficient balance (available: 2806, required: 5424)}"))}
	})
	r.execStep(seedResolvedAction{Spec: seedActionCatalogEntry(t, "sft.slot")}, "set02|frozen")

	s := lastStep(t, r)
	// 修前:skipped + class=idempotent —— 余额不足被记成「目标状态已达成」
	if s.Status != seedStepFailed || s.Class != string(seedErrBusiness) {
		t.Fatalf("status/class = %s/%s, 期望 failed/business", s.Status, s.Class)
	}
	if r.state.IsDone(seedActionsModule, "sft.slot:set02|frozen") {
		t.Fatal("失败不得落幂等键:落了之后每次重跑都跳过,槽位永远补不上")
	}
	if r.fatal != nil {
		t.Fatalf("单条业务失败不应中止整轮, fatal = %v", r.fatal)
	}
}

// TestSeedExecStep_ChainIdempotentStillSkipsAndKeys 对照:链端自己说的幂等照旧跳过并落键。
func TestSeedExecStep_ChainIdempotentStillSkipsAndKeys(t *testing.T) {
	for _, chainMsg := range []string{
		simErr + "token already frozen}",
		simErr + "TxFailurePayload { code: 1290 }}",
	} {
		r := newExecStepRunner(t)
		withActionHandler(t, "sft.slot", func(x *seedActCtx) seedStepOutcome {
			return seedStepOutcome{Err: fmt.Errorf("slot %s: %w", x.target, errors.New(chainMsg))}
		})
		r.execStep(seedResolvedAction{Spec: seedActionCatalogEntry(t, "sft.slot")}, "set02|frozen")

		s := lastStep(t, r)
		if s.Status != seedStepSkipped || s.Class != "" {
			t.Fatalf("%s: status/class = %s/%s, 期望 skipped/空", chainMsg, s.Status, s.Class)
		}
		if !r.state.IsDone(seedActionsModule, "sft.slot:set02|frozen") {
			t.Fatalf("%s: 链端幂等应落键", chainMsg)
		}
	}
}

// TestSeedExecStep_CodeComesFromChainError 报告里的错误码取自链端原始错误:
// 修前包装里的 slot id 513 被当成延后码,失败被记成「延后」。
func TestSeedExecStep_CodeComesFromChainError(t *testing.T) {
	r := newExecStepRunner(t)
	withActionHandler(t, "sft.slot", func(x *seedActCtx) seedStepOutcome {
		return seedStepOutcome{Err: fmt.Errorf("dist slot %d → %s: %w", 513, "user03",
			errors.New(simErr+"nonce invalid}"))}
	})
	r.execStep(seedResolvedAction{Spec: seedActionCatalogEntry(t, "sft.slot")}, "set02|merge")

	s := lastStep(t, r)
	if s.Status != seedStepFailed || s.Class != string(seedErrBusiness) || s.Code != 0 {
		t.Fatalf("status/class/code = %s/%s/%d, 期望 failed/business/0", s.Status, s.Class, s.Code)
	}
	if r.state.IsDone(seedActionsModule, "sft.slot:set02|merge") {
		t.Fatal("失败不得落幂等键")
	}
}

// TestSeedExecStep_FailfNotClassifiedByText 业务断言失败按 business,不因文案判幂等。
func TestSeedExecStep_FailfNotClassifiedByText(t *testing.T) {
	cases := []struct {
		name string
		fn   seedActionFn
	}{
		{"目标名含 frozen", func(x *seedActCtx) seedStepOutcome {
			return x.failf("SFT 场景 %q 不在计划中", x.target)
		}},
		{"断言期望码在幂等码表里", func(x *seedActCtx) seedStepOutcome {
			return x.failf("预期错误码 %d 不符: %v", 1283, errors.New("status 6: other"))
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newExecStepRunner(t)
			withActionHandler(t, "sft.slot", c.fn)
			r.execStep(seedResolvedAction{Spec: seedActionCatalogEntry(t, "sft.slot")}, "set02|frozen")

			s := lastStep(t, r)
			if s.Status != seedStepFailed || s.Class != string(seedErrBusiness) {
				t.Fatalf("status/class = %s/%s, 期望 failed/business", s.Status, s.Class)
			}
			if r.state.IsDone(seedActionsModule, "sft.slot:set02|frozen") {
				t.Fatal("业务断言失败不得落幂等键")
			}
		})
	}
}

// TestSeedExecStep_PanicIsBusinessFailure panic 值不是链端语义:
// 修前 "panic: runtime error: index out of range [1290]" 含 1290 被判幂等落键。
func TestSeedExecStep_PanicIsBusinessFailure(t *testing.T) {
	r := newExecStepRunner(t)
	withActionHandler(t, "sft.post_burn", func(x *seedActCtx) seedStepOutcome {
		panic(errors.New("runtime error: index out of range [1290]"))
	})
	r.execStep(seedResolvedAction{Spec: seedActionCatalogEntry(t, "sft.post_burn")}, "set02|frozen")

	s := lastStep(t, r)
	if s.Status != seedStepFailed || s.Class != string(seedErrBusiness) {
		t.Fatalf("status/class = %s/%s, 期望 failed/business", s.Status, s.Class)
	}
	if r.state.IsDone(seedActionsModule, "sft.post_burn:set02|frozen") {
		t.Fatal("panic 不得落幂等键")
	}
}

// ==================== 已落下的坏键在下次重跑时自愈 ====================

// TestSeedExecStep_StaleSlotKeyIsRedone 修复前落下的键只有 {"status":"skipped"},
// 没有任何槽位产物:再跑必须作废重做,否则那 19 个槽位永远补不上。
func TestSeedExecStep_StaleSlotKeyIsRedone(t *testing.T) {
	r := newExecStepRunner(t)
	r.state.Mark(seedActionsModule, "sft.slot:set02|frozen",
		map[string]any{"status": "skipped", "detail": "链端幂等命中"})
	calls := 0
	withActionHandler(t, "sft.slot", func(x *seedActCtx) seedStepOutcome {
		calls++
		return x.txOk("tx1", "slot 7 transferable=false tokens=20",
			map[string]any{"slotId": 7, "tokenIds": []any{uint64(1)}})
	})
	r.execStep(seedResolvedAction{Spec: seedActionCatalogEntry(t, "sft.slot")}, "set02|frozen")

	if calls != 1 {
		t.Fatalf("无槽位产物的幂等键应作废重做:handler 调用 %d 次", calls)
	}
	s := lastStep(t, r)
	if s.Status != seedStepOK || s.TxHash != "tx1" {
		t.Fatalf("status/txHash = %s/%s, 期望 ok/tx1", s.Status, s.TxHash)
	}
	if _, ok := r.state.Get(seedActionsModule, "sft.slot:set02|frozen").(map[string]any)["slotId"]; !ok {
		t.Fatal("重做后键里应带回槽位产物")
	}
}

// TestSeedExecStep_ValidSlotKeyStillSkipped 对照:带 slotId 的键(含 JSON 往返后的形态)照旧幂等命中。
func TestSeedExecStep_ValidSlotKeyStillSkipped(t *testing.T) {
	r := newExecStepRunner(t)
	// 真实形态是落盘后重新加载:slotId 是 float64
	st := LoadSeedState(filepath.Join(t.TempDir(), "seed_state.json"))
	st.UsePrefix("ns")
	st.Mark(seedActionsModule, "sft.slot:set02|frozen", map[string]any{
		"status": "ok", "slotId": 7, "txHash": "tx1", "tokenIds": []any{uint64(1)},
	})
	if err := st.Save(); err != nil {
		t.Fatalf("写状态失败: %v", err)
	}
	r.state = LoadSeedState(st.path)
	r.state.UsePrefix("ns")

	calls := 0
	withActionHandler(t, "sft.slot", func(x *seedActCtx) seedStepOutcome {
		calls++
		return x.txOk("tx2", "不应被调用", nil)
	})
	r.execStep(seedResolvedAction{Spec: seedActionCatalogEntry(t, "sft.slot")}, "set02|frozen")

	if calls != 0 {
		t.Fatalf("有效键不应重做:handler 调用 %d 次", calls)
	}
	s := lastStep(t, r)
	if s.Status != seedStepSkipped || s.TxHash != "tx1" {
		t.Fatalf("status/txHash = %s/%s, 期望 skipped/tx1", s.Status, s.TxHash)
	}
}

// TestSeedExecStep_StaleCheckOnlyForSlots K3 声明式后的两面:已声明产物键的
// 动作(tok.create→address)假键自愈重做;未声明动作(tok.mint)不参与判定。
func TestSeedExecStep_StaleCheckOnlyForSlots(t *testing.T) {
	// tok.create 已声明 address:无产物假键应作废重做(K3 扩展的自愈面)
	r := newExecStepRunner(t)
	r.state.Mark(seedActionsModule, "tok.create:TK1",
		map[string]any{"status": "skipped", "detail": "链端幂等命中"})
	calls := 0
	withActionHandler(t, "tok.create", func(x *seedActCtx) seedStepOutcome {
		calls++
		return x.txOk("tx2", "假键已作废,重做", nil)
	})
	r.execStep(seedResolvedAction{Spec: seedActionCatalogEntry(t, "tok.create")}, "TK1")

	if calls != 1 {
		t.Fatalf("tok.create 假键应被作废重做:handler 调用 %d 次", calls)
	}
	if s := lastStep(t, r); s.Status != seedStepOK {
		t.Fatalf("status = %s, 期望 ok(重做成功)", s.Status)
	}

	// 未声明动作(tok.mint)不误伤:假键原样跳过
	r2 := newExecStepRunner(t)
	r2.state.Mark(seedActionsModule, "tok.mint:MK1",
		map[string]any{"status": "skipped", "detail": "链端幂等命中"})
	calls2 := 0
	withActionHandler(t, "tok.mint", func(x *seedActCtx) seedStepOutcome {
		calls2++
		return x.txOk("tx3", "不应被调用", nil)
	})
	r2.execStep(seedResolvedAction{Spec: seedActionCatalogEntry(t, "tok.mint")}, "MK1")
	if calls2 != 0 {
		t.Fatalf("未声明动作的键不应被作废:handler 调用 %d 次", calls2)
	}
	if s := lastStep(t, r2); s.Status != seedStepSkipped {
		t.Fatalf("status = %s, 期望 skipped", s.Status)
	}
}
