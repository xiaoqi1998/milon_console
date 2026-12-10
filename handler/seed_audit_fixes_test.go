package handler

import (
	"errors"
	"sync"
	"testing"
)

// P0-1 审查修复批:D1 断言误报 / C3 schemaCount 边界 / D-03 无锁读。

// ---------- D1:actSftPostReject 不得把瞬态错当「已确认拦截」 ----------

// TestSeedSftTransferBlockedErr 只有不可转移/冻结类错误才算断言通过;
// 瞬态错(queue full/超时/余额)裸错上抛交执行器分级。
func TestSeedSftTransferBlockedErr(t *testing.T) {
	expect := []int64{1287, 1290}
	cases := []struct {
		msg  string
		want bool
	}{
		{"transfer rejected: code 1287 non-transferable", true},
		{"slot frozen: code 1290", true},
		{"SFT slot is not transferable", true}, // 新版 SDK 只回文案无数字码
		{"token is frozen", true},
		{"verify queue full, please retry, status 4", false}, // 瞬态
		{"context deadline exceeded", false},                 // 模糊/超时
		{"insufficient balance: 513", false},                 // 余额类
		{"connection reset by peer", false},
	}
	for _, tc := range cases {
		if got := seedSftTransferBlockedErr(tc.msg, expect); got != tc.want {
			t.Errorf("seedSftTransferBlockedErr(%q)=%v, want %v", tc.msg, got, tc.want)
		}
	}
	// expectCodes 可由动作参数覆盖
	if !seedSftTransferBlockedErr("code 521", []int64{521}) {
		t.Errorf("自定义 expectCodes 未生效")
	}
}

// ---------- C3:vc.issue schemaCount 上限必须钉死为 1 ----------

// TestSeedCatalog_VcIssueSchemaCountBounded 链端 RegisterOrganization 不支持
// 追加 schema,多 schema 曾致 88 条假幂等(2026-12-10 创世首轮)——目录 bounds
// 与 handler clamp 双层钉死。
func TestSeedCatalog_VcIssueSchemaCountBounded(t *testing.T) {
	spec := seedActionCatalogEntry(t, "vc.issue")
	for _, p := range spec.Params {
		if p.Key != "schemaCount" {
			continue
		}
		if p.Max == nil || *p.Max > 1 {
			t.Fatalf("vc.issue schemaCount 上限必须 ≤1(链端不支持追加 schema), got Max=%v", p.Max)
		}
		return
	}
	t.Fatalf("vc.issue 缺 schemaCount 参数")
}

// TestSeedVcIssueClampSchemaCount handler 层 clamp:直接传 run 参数绕过目录
// 校验也不会重演多 schema 事故。
func TestSeedVcIssueClampSchemaCount(t *testing.T) {
	if got := clampSeedVcSchemaCount(20); got != 1 {
		t.Fatalf("clamp(20)=%d, want 1", got)
	}
	if got := clampSeedVcSchemaCount(0); got != 0 {
		t.Fatalf("clamp(0)=%d, want 0(0=用计划值,语义保留)", got)
	}
}

// ---------- D-03:SeedLatest 无锁读 job.Status ----------

// TestSeedLatestReadsUnderLock 第一分支(runningID 命中)读 Status/StartedAt/
// FinishedAt 必须与写侧(finish/panic 段)同一把 job.mu——并发跑 -race 不报。
func TestSeedLatestReadsUnderLock(t *testing.T) {
	h := &SeedJobHandler{jobs: map[string]*seedJob{}}
	job := &seedJob{ID: "j1", Status: "running", StartedAt: 123, DatasetID: "d1"}
	h.jobs["j1"] = job
	h.runningID = "j1"

	var wg sync.WaitGroup
	wg.Add(2)
	go func() { // 模拟 finish 段的写侧
		defer wg.Done()
		for i := 0; i < 200; i++ {
			job.mu.Lock()
			job.Status = "completed"
			job.FinishedAt = 456
			job.mu.Unlock()
		}
	}()
	go func() { // SeedLatest 的读路径
		defer wg.Done()
		for i := 0; i < 200; i++ {
			h.jobsMu.Lock()
			h.readSeedJobBasics()
			h.jobsMu.Unlock()
		}
	}()
	wg.Wait()
	h.jobsMu.Lock()
	_, status, _, _ := h.readSeedJobBasics()
	h.jobsMu.Unlock()
	if status != "completed" {
		t.Fatalf("status=%s", status)
	}
}

// ---------- C5/D2/D3:staking 中间交易哈希带回报告 ----------

// TestSeedActCtxPushTx 中间 txOk 曾被 _ = 丢弃,报告/幂等键无任何 txHash;
// pushTx+txData 保证动作内多笔交易全部可反查。
func TestSeedActCtxPushTx(t *testing.T) {
	x := &seedActCtx{}
	x.pushTx("h1", "Pause")
	x.pushTx("h2", "Resume")
	x.pushTx("", "空哈希忽略")
	data := x.txData(map[string]any{"k": "v"})
	hashes, _ := data["txHashes"].([]map[string]any)
	if len(hashes) != 2 || hashes[0]["txHash"] != "h1" || hashes[1]["op"] != "Resume" {
		t.Fatalf("txHashes=%v", hashes)
	}
	if data["txHash"] != "h2" {
		t.Fatalf("顶层 txHash 应取最后一笔, got %v", data["txHash"])
	}
	if data["k"] != "v" {
		t.Fatalf("extra 应保留: %v", data)
	}
	// 无中间交易时 Data 即 extra(不塞空数组)
	x2 := &seedActCtx{}
	d2 := x2.txData(nil)
	if len(d2) != 0 {
		t.Fatalf("无交易应返回空/原 extra: %v", d2)
	}
}

// ---------- C4/K4:spec.Tolerable 接入运行时 ----------

// TestTolerableWiredIntoRuntime 目录 24 处 .tolerable() 声明曾是装饰品
// (seedClassifyWithTolerable 零调用);接入后声明必须生效,但断言动作与
// 513 余额不足除外。用 1099(10xx 段但不在任何全局表)才能区分
// 「声明短路」与「全局兜底」。
func TestTolerableWiredIntoRuntime(t *testing.T) {
	spec := SeedActionSpec{ID: "x.test", Tolerable: []int{1099}}

	// 命中容忍码 → idempotent(1099 不在全局幂等表,只能靠声明)
	out := seedStepOutcome{Err: errors.New("chain error: 1099")}
	if got, _ := seedStepErrClassTolerant(spec, out); got != seedErrIdempotent {
		t.Fatalf("容忍码应短路为 idempotent, got %v", got)
	}
	// 未声明码回落全局(1282 全局幂等)
	out2 := seedStepOutcome{Err: errors.New("chain error: 1282")}
	if got, _ := seedStepErrClassTolerant(spec, out2); got != seedErrIdempotent {
		t.Fatalf("全局幂等应保留, got %v", got)
	}
	// 全局不认的未声明码保持 business
	out2b := seedStepOutcome{Err: errors.New("chain error: 1098")}
	if got, _ := seedStepErrClassTolerant(spec, out2b); got != seedErrBusiness {
		t.Fatalf("未声明且全局不认应 business, got %v", got)
	}
	// handler 显式分类(failf)不被容忍码覆盖
	out3 := seedStepOutcome{Err: errors.New("1099 in assertion text"), Class: seedErrBusiness}
	if got, _ := seedStepErrClassTolerant(spec, out3); got != seedErrBusiness {
		t.Fatalf("显式分类应优先, got %v", got)
	}
	// 断言动作不走短路:裸 err 是断言素材(285 不在全局表,短路即暴露)
	aspec := SeedActionSpec{ID: "x.assert", Tolerable: []int{1099}, Assertion: true}
	if got, _ := seedStepErrClassTolerant(aspec, out); got != seedErrBusiness {
		t.Fatalf("断言动作不应被容忍码短路, got %v", got)
	}
	// 513 余额不足永不短路:维持全局 deferred(12-08 裁定,判幂等会落键永久跳过)
	bspec := SeedActionSpec{ID: "x.fund", Tolerable: []int{513}}
	out513 := seedStepOutcome{Err: errors.New("chain error: 513 insufficient balance")}
	if got, _ := seedStepErrClassTolerant(bspec, out513); got != seedErrDeferred {
		t.Fatalf("513 应保持全局 deferred, got %v", got)
	}
}
