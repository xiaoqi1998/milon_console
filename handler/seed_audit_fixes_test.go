package handler

import (
	"encoding/binary"
	"time"
	"errors"
	"fmt"

	"github.com/milon-labs/milon-go-sdk/api"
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
		// 2026-12-11 full 实跑实测文案
		{"invalid SFT parameters: amount transfer is disabled for this slot", true},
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

// ---------- K1:幂等宽词收进「动作×文案」二维表 ----------

// TestK1_ActionScopedIdempotentPhrases 全局宽词("frozen"/"already exists" 等)
// 曾把目标名、包装文案误判成幂等命中并落键(2026-12-08 full 19 个冻结槽位、
// 2026-12-10 创世首轮 88 人假跳过)。宽词只归所列动作认领,其余动作只认码。
func TestK1_ActionScopedIdempotentPhrases(t *testing.T) {
	cases := []struct {
		actionID, msg string
		want          seedErrClass
	}{
		// 宽词只在白名单动作内生效
		{"acct.did", "chain error: alias occupied by someone", seedErrIdempotent},
		{"acct.did", "did already exists: 22KH...", seedErrIdempotent},
		{"tok.create", "seed error: token already exists (token: 0x1)", seedErrIdempotent},
		{"vc.issue", "Organization already registered: SeedKyc2", seedErrIdempotent},
		{"ms.create", "multisig already exists", seedErrIdempotent},
		// 同样的宽词换了动作不认(12-08 事故:场景 key "frozen" 被全局宽词吃掉)
		{"tok.mint", "burn slot for scene frozen failed: 513", seedErrDeferred},
		{"tok.create", "alias occupied somewhere", seedErrBusiness},
		{"sft.split", "already registered somewhere", seedErrBusiness},
		{"tok.mint", "duplicate entry", seedErrBusiness},
		// 结构化判定器(域专属文案+码)保持全局
		{"tok.mint", "chain error: 516", seedErrIdempotent},
		{"ms.create", "chain error: 285", seedErrIdempotent},
	}
	for _, tc := range cases {
		if got := seedClassifyErrForAction(tc.actionID, tc.msg); got != tc.want {
			t.Errorf("ForAction(%q, %q)=%v, want %v", tc.actionID, tc.msg, got, tc.want)
		}
	}
	// 包装复核也走动作级:vc.issue 的包装错误,原始错误命中白名单
	wrapped := fmt.Errorf("vc SeedKyc2→u01: %w", errors.New("Organization already registered"))
	if got := seedClassifyErrForAction("vc.issue", wrapped.Error()); got != seedErrIdempotent {
		t.Errorf("vc.issue 包装文案应兜底, got %v", got)
	}
}

// TestK3_RequiredArtifactDeclarations 目录声明式自愈:5 个产物明确动作
// 必须声明 RequiredArtifact,且判定只认声明(审查 K3)。
func TestK3_RequiredArtifactDeclarations(t *testing.T) {
	for aid, key := range map[string]string{
		"tok.create": "address", "sft.create": "address", "acct.did": "alias",
		"sft.slot": "slotId", "vc.issue": "count",
	} {
		spec := seedActionCatalogEntry(t, aid)
		if spec.RequiredArtifact != key {
			t.Errorf("%s RequiredArtifact=%q, want %q", aid, spec.RequiredArtifact, key)
		}
	}
	// 未声明动作不判陈旧
	if seedStaleIdempotentData(seedActionCatalogEntry(t, "tok.mint"), map[string]any{"status": "ok"}) {
		t.Errorf("tok.mint 未声明,不应判陈旧")
	}
	// 带产物的正常键不陈旧
	spec := seedActionCatalogEntry(t, "tok.create")
	if seedStaleIdempotentData(spec, map[string]any{"status": "ok", "address": "0x1"}) {
		t.Errorf("带 address 的正常键不应判陈旧")
	}
}

// ---------- K9:批量转账扣绝对 gas 底线 ----------

// TestSeedBatchUsableAfterGasFloor 98% 比例分配曾不留绝对 gas 底线:余额刚够
// 时金额+gas>余额,整批 513(2026-12-08 full「转账按 98% 比例」教训)。
// 底线按打包公式 4000+1428×n 估再乘 2 倍余量;余额低于底线时不分钱。
func TestSeedBatchUsableAfterGasFloor(t *testing.T) {
	// 100 个收款人:底线 = (4000+1428*100)*2 = 293600
	floor := seedBatchGasFloor(100)
	if floor != (4000+1428*100)*2 {
		t.Fatalf("gasFloor=%d", floor)
	}
	// 余额刚好等于底线 → 可分金额 0,不产生转账
	if got := seedBatchUsableAfterGasFloor(293600, 100); got != 0 {
		t.Fatalf("usable=%d, want 0(余额只够 gas)", got)
	}
	// 正常余额:扣除底线后分配
	if got := seedBatchUsableAfterGasFloor(10_000_000, 100); got != 10_000_000-293600 {
		t.Fatalf("usable=%d", got)
	}
	// 余额低于底线:0(不硬抠)
	if got := seedBatchUsableAfterGasFloor(1000, 100); got != 0 {
		t.Fatalf("usable=%d, want 0", got)
	}
}

// ---------- K8:事件 effective_cycle 提取加金额过滤 ----------

// TestSeedEventEffectiveCycle 三个调用点曾「取全部 u64 的最后一个」:
// 事件追加金额字段就会取错。cycle 是小整数,MIL 级金额(≥10^12)应被排除;
// 全部被排除时回落 1(与原兜底一致)。
func TestSeedEventEffectiveCycle(t *testing.T) {
	mk := func(vals ...uint64) []api.EventEntry {
		ev := api.EventEntry{}
		v := []byte{}
		for _, x := range vals {
			b := make([]byte, 8)
			binary.BigEndian.PutUint64(b, x)
			v = append(v, b...)
		}
		ev.Data.Value = v
		return []api.EventEntry{ev}
	}
	// 正常:cycle 5 → 5
	if got := seedEventEffectiveCycle(mk(5)); got != 5 {
		t.Fatalf("cycle=%d, want 5", got)
	}
	// 尾部是金额:排除后取前面的 cycle
	if got := seedEventEffectiveCycle(mk(3, 2_000_000_000_000)); got != 3 {
		t.Fatalf("cycle=%d, want 3(金额字段被排除)", got)
	}
	// 全是金额 → 回落 1
	if got := seedEventEffectiveCycle(mk(2_000_000_000_000)); got != 1 {
		t.Fatalf("cycle=%d, want 1(兜底)", got)
	}
	// 空事件 → 1
	if got := seedEventEffectiveCycle(nil); got != 1 {
		t.Fatalf("cycle=%d, want 1", got)
	}
}

// ---------- P0-3:软约束金额自适应(需求书 3.2/3.3) ----------

// TestSeedAdaptSoftAmount 目录默认值是建议起点:实际值 = min(计划值, 可用额度);
// 可用额度付不起最小值时返回 0(deferred)。
func TestSeedAdaptSoftAmount(t *testing.T) {
	// 计划值付得起 → 原值
	if v, how := seedAdaptSoftAmount(100, 200, 1); v != 100 || how != "planned" {
		t.Fatalf("v=%d how=%s, want 100/planned", v, how)
	}
	// 计划值超可用 → 降到可用
	if v, how := seedAdaptSoftAmount(100, 80, 1); v != 80 || how != "adapted" {
		t.Fatalf("v=%d how=%s, want 80/adapted", v, how)
	}
	// 可用为 0 或低于最小值 → 0(deferred)
	if v, _ := seedAdaptSoftAmount(100, 0, 1); v != 0 {
		t.Fatalf("v=%d, want 0", v)
	}
	if v, how := seedAdaptSoftAmount(100, 5, 10); v != 0 || how != "deferred" {
		t.Fatalf("v=%d how=%s, want 0/deferred(低于最小值)", v, how)
	}
	// 可用刚好等于最小值:给最小值(能成总比不做好)
	if v, how := seedAdaptSoftAmount(100, 10, 10); v != 10 || how != "adapted" {
		t.Fatalf("v=%d how=%s, want 10/adapted", v, how)
	}
}

// ---------- 批1 实跑发现:CycleBasis 是带字段枚举 ----------

// TestSeedCycleBasisValue 冒烟实测(2026-12-10):裸字符串 "Timestamp" 被
// provider 拒(encode staking.CreatePool: CycleBasis.Time),全线级联 skip。
// 枚举变体按 IDL 带全字段:Timestamp→anchor_timestamp_ms+length_ms,
// Epoch 无字段,Block→anchor_block+length_blocks。
func TestSeedCycleBasisValue(t *testing.T) {
	ts := seedCycleBasisValue("Timestamp")
	if ts["variant"] != "Timestamp" {
		t.Fatalf("variant=%v", ts["variant"])
	}
	f, _ := ts["fields"].(map[string]any)
	if f == nil || f["anchor_timestamp_ms"] == nil || f["length_ms"] == nil {
		t.Fatalf("Timestamp fields 不全: %v", ts)
	}
	if v := seedCycleBasisValue("Epoch"); v["variant"] != "Epoch" || v["fields"] != nil {
		t.Fatalf("Epoch=%v", v)
	}
	b := seedCycleBasisValue("Block")
	bf, _ := b["fields"].(map[string]any)
	if b["variant"] != "Block" || bf == nil || bf["anchor_block"] == nil || bf["length_blocks"] == nil {
		t.Fatalf("Block=%v", b)
	}
	// 未知变体按 Timestamp 兜底
	if v := seedCycleBasisValue(""); v["variant"] != "Timestamp" {
		t.Fatalf("unknown 应兜底 Timestamp, got %v", v["variant"])
	}
}

// TestSeedSkipKeyPolicy 两类 skip 的落键区分:链端幂等命中落键(状态已达成,
// 避免重复探测);handler 前置不满足的 skip 不落键(前置成熟后重跑要能补上——
// 批1 实跑:第一轮 create_pool 失败,stk.stake 因 poolId 未知 skip 落键,
// 第二轮 create_pool 成功后全线被旧 skip 键挡死,待补永远补不上)。
func TestSeedSkipKeyPolicy(t *testing.T) {
	r := newExecStepRunner(t)
	// tok.mint 非 skipIdem(acct.faucet 是 skipIdem 动作,永不落键)
	spec := seedActionCatalogEntry(t, "tok.mint")
	if spec.SkipIdempotentKey {
		t.Fatal("tok.mint 不该是 skipIdem")
	}
	ra := seedResolvedAction{Spec: spec}
	stage := func(name string) string { return spec.ID + ":" + name }
	// handler 内 x.skip(通用尾部路径):不落键
	r.recordSuccess(ra, "admin", seedStepSkipped, "", "poolId 未知", nil, false, time.Now())
	if r.state.IsDone(seedActionsModule, stage("admin")) {
		t.Fatal("handler 前置 skip 不应落键")
	}
	// 链端幂等命中(execStep 分级路径):落键
	r.recordSuccess(ra, "admin", seedStepSkipped, "tx1", "链端幂等命中", nil, true, time.Now())
	if !r.state.IsDone(seedActionsModule, stage("admin")) {
		t.Fatal("幂等命中 skip 应落键")
	}
	// ok/expected 走通用尾部照旧落键
	r.recordSuccess(ra, "u1", seedStepOK, "tx2", "done", nil, true, time.Now())
	if !r.state.IsDone(seedActionsModule, stage("u1")) {
		t.Fatal("ok 应落键")
	}
}

// TestK1_DomainAlreadyExists 批1 实跑(2026-12-10 第三轮):链端对已注册实体
// 的回执无数字码,只有 "pool already exists" 这类文本(IDL 错误名
// XxxAlreadyExists 小写化),曾判 business failed。域名词前置的组合不误伤
// (通用宽词 "already exists" 仍只归动作白名单)。
func TestK1_DomainAlreadyExists(t *testing.T) {
	yes := []string{
		"simulate tx error: Invalid parameters: pool already exists Code:0xc403",
		"market already exists for pair",
		"community already exists: foo",
		"create hongbao: hongbao already exists",
		"order already exists",
		"provider already registered", // AlreadyRegistered 族
	}
	for _, m := range yes {
		if !seedDomainAlreadyExists(m) {
			t.Errorf("应判已存在: %q", m)
		}
	}
	no := []string{
		"already exists somewhere without domain", // 无域名词前置(动作白名单管)
		"token already exists",                    // seedTokenAlreadyExists 已管,不冲突
		"insufficient balance 513",
		"pool not found",
	}
	for _, m := range no {
		if seedDomainAlreadyExists(m) {
			t.Errorf("不应判已存在: %q", m)
		}
	}
	if got := seedClassifyErr("create pool sp01: submit_tx returned error status 6: {Message:simulate tx error: Invalid parameters: pool already exists}"); got != seedErrIdempotent {
		t.Fatalf("pool already exists 应全局判 idempotent, got %v", got)
	}
}
