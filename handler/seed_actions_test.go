// handler/seed_actions_test.go
package handler

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// ==================== 动作目录完整性 ====================

// TestSeedCatalogOrderStrictlyIncreasing order 必须严格递增:
// 执行器按目录顺序跑,顺序错乱会让 requires 的「前置先于后置」承诺失效。
func TestSeedCatalogOrderStrictlyIncreasing(t *testing.T) {
	cat := SeedActionCatalog()
	if len(cat) == 0 {
		t.Fatal("动作目录为空")
	}
	for i := 1; i < len(cat); i++ {
		if cat[i].Order <= cat[i-1].Order {
			t.Fatalf("order 未严格递增: %s(%d) 在 %s(%d) 之后",
				cat[i].ID, cat[i].Order, cat[i-1].ID, cat[i-1].Order)
		}
	}
}

// TestSeedCatalogIDsUnique 动作 id 必须唯一(幂等键与覆盖合并都依赖它)。
func TestSeedCatalogIDsUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, a := range SeedActionCatalog() {
		if a.ID == "" {
			t.Fatal("存在空 id 的动作")
		}
		if seen[a.ID] {
			t.Fatalf("动作 id 重复: %s", a.ID)
		}
		seen[a.ID] = true
	}
}

// TestSeedCatalogRequiresExistAndEarlier requires 必须指向存在的动作,且 order 更小:
// 勾后置动作时自动补前置,依赖方向一旦反了就会补出一个更晚执行的动作(等于没补)。
func TestSeedCatalogRequiresExistAndEarlier(t *testing.T) {
	idx := seedActionIndex()
	for _, a := range SeedActionCatalog() {
		for _, req := range a.Requires {
			r, ok := idx[req]
			if !ok {
				t.Fatalf("%s 依赖不存在的动作 %q", a.ID, req)
			}
			if r.Order >= a.Order {
				t.Fatalf("%s(%d) 依赖 %s(%d):前置 order 必须更小", a.ID, a.Order, req, r.Order)
			}
		}
	}
}

// TestSeedCatalogEveryActionHasHandler 目录里每个动作都必须有执行器实现,
// 否则运行期只会得到「尚未接入执行器」的失败条目。
func TestSeedCatalogEveryActionHasHandler(t *testing.T) {
	for _, a := range SeedActionCatalog() {
		if _, ok := seedActionHandlers[a.ID]; !ok {
			t.Errorf("动作 %s 未注册 handler", a.ID)
		}
	}
	// 反向:handler 不得注册目录之外的动作(避免死代码与拼写错误)
	idx := seedActionIndex()
	for id := range seedActionHandlers {
		if _, ok := idx[id]; !ok {
			t.Errorf("handler %s 不在动作目录中", id)
		}
	}
}

// TestSeedCatalogTargetsDeclared 每个动作都要声明作用目标域,且目标域合法。
func TestSeedCatalogTargetsDeclared(t *testing.T) {
	valid := map[string]bool{
		seedTargetAdmin: true, seedTargetIssuers: true, seedTargetUsers: true,
		seedTargetMultisig: true, seedTargetTokens: true, seedTargetSfts: true,
		seedTargetVestings: true, seedTargetCompliance: true, seedTargetCreds: true,
		seedTargetTxs: true, seedTargetStakings: true,
	}
	for _, a := range SeedActionCatalog() {
		if len(a.Targets) == 0 {
			t.Errorf("%s 未声明目标域", a.ID)
		}
		for _, tg := range a.Targets {
			if !valid[tg] {
				t.Errorf("%s 声明了非法目标域 %q", a.ID, tg)
			}
		}
	}
}

// TestSeedCatalogDefaultsRoundTrip 目录默认值必须能通过自身参数校验——
// 否则「什么都不填直接开跑」会在校验期被拒。
func TestSeedCatalogDefaultsRoundTrip(t *testing.T) {
	for _, a := range SeedActionCatalog() {
		params := seedParams{}
		for _, p := range a.Params {
			if p.Default != nil {
				params[p.Key] = p.Default
			}
		}
		if errs := seedValidateParams(a, params); len(errs) > 0 {
			t.Errorf("%s 默认值校验失败: %v", a.ID, errs)
		}
	}
}

// TestSeedCatalogParamScopes 每个参数都必须标 plan 或 run,前端据此区分「重建计划」与「仅执行期」。
func TestSeedCatalogParamScopes(t *testing.T) {
	for _, a := range SeedActionCatalog() {
		for _, p := range a.Params {
			if p.Scope != seedScopePlan && p.Scope != seedScopeRun {
				t.Errorf("%s.%s scope=%q(须 plan 或 run)", a.ID, p.Key, p.Scope)
			}
			if p.Label == "" {
				t.Errorf("%s.%s 缺 label(前端表单无法渲染)", a.ID, p.Key)
			}
		}
	}
}

// ==================== 错误分级 ====================

// TestSeedClassifyRealChainErrors 用真机抓到的文案回放,确保分级不误判。
func TestSeedClassifyRealChainErrors(t *testing.T) {
	cases := []struct {
		name string
		msg  string
		want seedErrClass
	}{
		{
			// 本次阻塞整轮播种的真实错误:节点校验队列打满,status 4 = Unavailable
			name: "verify queue full",
			msg:  "faucet test02: claim faucet: submit_tx returned error status 4: {Message:verify queue full Code:<nil> Data:<nil>}",
			want: seedErrTransient,
		},
		{
			name: "rate limit",
			msg:  "submit_tx returned error status 4: {Message:too many requests}",
			want: seedErrTransient,
		},
		{
			// 创世首轮实跑(2026-12-10):余额不足是 simulate 文案,不带数字码 513。
			// 保持 business failed(12-08 事故裁定:可见性优先,seed_fault_context_test
			// 钉死);动作层的 gas 预留问题在 Task 6 校准,不走全局分类器。
			name: "余额不足(simulate 文案无码)仍判 business",
			msg:  "batch: submit_tx returned error status 6: {Message:simulate tx error: insufficient balance (token: M11on1111111111111111111111, account: nG47akLzi5i4Q366, available: 305)}",
			want: seedErrBusiness,
		},
		{
			// 2026-12-09 部署实例实跑:网关返回 502(请求没进链),221 条失败里大半是它。
			// 修前判 business —— 一次都不重试。
			name: "网关 502(提交阶段)",
			msg:  "acct.did test38: submit_tx returned HTTP status 502, body: 6572726f7220636f64653a203530320a",
			want: seedErrTransient,
		},
		{
			name: "网关 502(无包装前缀)",
			msg:  "submit_tx returned HTTP status 502, body: 6572726f7220636f64653a203530320a",
			want: seedErrTransient,
		},
		{
			// 反向:交易已提交、查回执时才 502 —— 可能已上链,绝不能重发
			name: "查回执时 502 属模糊",
			msg:  "wait tx 3Xyz: submit_tx returned HTTP status 502, body: 6572726f72",
			want: seedErrAmbiguous,
		},
		{
			name: "token already exists",
			msg:  "submit_tx returned error status 6: {Message:simulate tx error: token already exists (token: CvgtVC7rg75XxAHDPXrZifay2D2)}",
			want: seedErrIdempotent,
		},
		{
			name: "vesting id already used",
			msg:  "submit_tx returned error status 6: {Message:simulate tx error: TxFailurePayload { code: 539, message: \"vesting id already used\" }}",
			want: seedErrIdempotent,
		},
		{
			// 2026-12-03 语义修正:冷却 = 当下做不了、稍后可做,属 deferred。
			// 原判 idempotent 会让 vc.issue 整步 skipped,掩盖组织注册/凭证披露。
			name: "faucet cooldown",
			msg:  "submit_tx returned error status 6: {Message:simulate tx error: faucet cooldown active}",
			want: seedErrDeferred,
		},
		{
			name: "cliff 未到(541)",
			msg:  "submit_tx returned error status 6: {Message:simulate tx error: TxFailurePayload { code: 541 }}",
			want: seedErrDeferred,
		},
		{
			name: "insufficient balance(513)",
			msg:  "submit_tx returned error status 6: {Message:simulate tx error: TxFailurePayload { code: 513 }}",
			want: seedErrDeferred,
		},
		{
			name: "超时属可能已上链,禁止自动重试",
			msg:  "wait tx abc: context deadline exceeded",
			want: seedErrAmbiguous,
		},
		{
			name: "连接重置属可能已上链",
			msg:  "Post \"http://node/submit\": read tcp: connection reset by peer",
			want: seedErrAmbiguous,
		},
		{
			name: "节点不可达属致命",
			msg:  "Post \"http://127.0.0.1:9944\": dial tcp 127.0.0.1:9944: connect: connection refused",
			want: seedErrFatal,
		},
		{
			name: "chain id 未配属致命",
			msg:  "chain id is not set: configure it from the network",
			want: seedErrFatal,
		},
		{
			name: "普通业务错",
			msg:  "submit_tx returned error status 6: {Message:simulate tx error: TxFailurePayload { code: 1056, message: \"schema count exceeds limit\" }}",
			want: seedErrBusiness,
		},
	}
	for _, c := range cases {
		if got := seedClassifyErr(c.msg); got != c.want {
			t.Errorf("%s: 分级 = %q, 期望 %q", c.name, got, c.want)
		}
	}
}

// TestSeedClassifyAmbiguousNotRetried 模糊错(可能已上链)绝不能自动重试,
// 否则 MintBatch 会重复铸币污染测试数据。
func TestSeedClassifyAmbiguousNotRetried(t *testing.T) {
	calls := 0
	p := seedDefaultRetryPolicy()
	p.Sleep = func(time.Duration) {}
	attempts, err := seedSubmitRetry(p, nil, func() error {
		calls++
		return errString("submit: i/o timeout")
	})
	if calls != 1 {
		t.Fatalf("模糊错被重试了 %d 次(必须只尝试 1 次)", calls)
	}
	if attempts != 1 {
		t.Fatalf("attempts = %d, 期望 1", attempts)
	}
	if err == nil {
		t.Fatal("应返回原始错误")
	}
}

// TestSeedSubmitRetryTransientRecovers 瞬态错退避重试,第二次成功后返回成功。
func TestSeedSubmitRetryTransientRecovers(t *testing.T) {
	calls := 0
	p := seedDefaultRetryPolicy()
	p.MaxAttempts = 3
	p.Sleep = func(time.Duration) {}
	attempts, err := seedSubmitRetry(p, nil, func() error {
		calls++
		if calls == 1 {
			return errString("submit_tx returned error status 4: {Message:verify queue full}")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("重试后应成功, got %v", err)
	}
	if attempts != 2 || calls != 2 {
		t.Fatalf("attempts=%d calls=%d, 期望 2/2", attempts, calls)
	}
}

// TestSeedSubmitRetryBusinessNoRetry 业务错直接抛出,不浪费重试。
func TestSeedSubmitRetryBusinessNoRetry(t *testing.T) {
	calls := 0
	p := seedDefaultRetryPolicy()
	p.MaxAttempts = 5
	p.Sleep = func(time.Duration) {}
	if _, err := seedSubmitRetry(p, nil, func() error {
		calls++
		return errString("simulate tx error: TxFailurePayload { code: 1056 }")
	}); err == nil {
		t.Fatal("应返回业务错")
	}
	if calls != 1 {
		t.Fatalf("业务错重试了 %d 次, 期望 1", calls)
	}
}

// TestSeedSubmitRetryExhausted 持续瞬态错最终抛出,尝试次数不超过策略上限。
func TestSeedSubmitRetryExhausted(t *testing.T) {
	calls := 0
	p := seedDefaultRetryPolicy()
	p.MaxAttempts = 3
	p.Sleep = func(time.Duration) {}
	attempts, err := seedSubmitRetry(p, nil, func() error {
		calls++
		return errString("submit_tx returned error status 4: {Message:verify queue full}")
	})
	if err == nil {
		t.Fatal("应返回错误")
	}
	if calls != 3 || attempts != 3 {
		t.Fatalf("calls=%d attempts=%d, 期望 3/3", calls, attempts)
	}
}

// TestSeedBackoffGrowsAndCaps 退避递增且封顶,避免长尾等待。
func TestSeedBackoffGrowsAndCaps(t *testing.T) {
	p := seedRetryPolicy{Base: 800 * time.Millisecond, Max: 8 * time.Second}
	if d := p.backoff(2); d != 800*time.Millisecond {
		t.Fatalf("第 2 次退避 = %v, 期望 800ms", d)
	}
	if d := p.backoff(3); d != 1600*time.Millisecond {
		t.Fatalf("第 3 次退避 = %v, 期望 1.6s", d)
	}
	if d := p.backoff(10); d != 8*time.Second {
		t.Fatalf("第 10 次退避 = %v, 期望封顶 8s", d)
	}
}

// ==================== 动作清单归一 ====================

// TestSeedStandardPresetCoversModules standard 预设必须覆盖全部模块的关键动作。
func TestSeedStandardPresetCoversModules(t *testing.T) {
	list, err := SeedActionsForPreset("standard")
	if err != nil {
		t.Fatalf("取预设失败: %v", err)
	}
	on := map[string]bool{}
	for _, a := range list {
		if a.Enabled {
			on[a.ID] = true
		}
	}
	for _, id := range []string{
		"acct.faucet", "acct.did", "ms.create", "tok.create", "tok.mint",
		"sft.create", "sft.slot", "sft.post_burn", "vc.issue", "tx.mil_transfer",
	} {
		if !on[id] {
			t.Errorf("standard 预设下动作 %s 应为启用", id)
		}
	}
	if on["vest.create"] {
		t.Error("standard 预设不含 vesting,vest.create 不应启用")
	}
}

// TestSeedVestingActionsAutoPull 勾 vest.create 应自动补出前置链。
func TestSeedVestingActionsAutoPull(t *testing.T) {
	resolved, errs := seedNormalizeActions([]SeedActionConfig{
		{ID: "acct.faucet", Enabled: true, Params: map[string]any{"count": 4}},
		{ID: "tok.create", Enabled: true, Params: map[string]any{"count": 2, "decimals": []any{6}}},
		{ID: "vest.create", Enabled: true, Params: map[string]any{"plans": 3}},
	}, seedDefaultRunOptions())
	if len(errs) > 0 {
		t.Fatalf("归一失败: %v", errs)
	}
	on := map[string]bool{}
	for _, a := range resolved {
		on[a.Spec.ID] = true
	}
	for _, id := range []string{"vest.mint_escrow", "vest.create"} {
		if !on[id] {
			t.Errorf("勾 vest.create 时 %s 应被自动补出", id)
		}
	}
}

// TestSeedPostActionsIndependent 五个 sft.post_* 是独立动作:不勾就不启用。
func TestSeedPostActionsIndependent(t *testing.T) {
	resolved, errs := seedNormalizeActions([]SeedActionConfig{
		{ID: "acct.faucet", Enabled: true, Params: map[string]any{"count": 3}},
		{ID: "sft.create", Enabled: true, Params: map[string]any{"count": 1}},
		{ID: "sft.slot", Enabled: true},
	}, seedDefaultRunOptions())
	if len(errs) > 0 {
		t.Fatalf("归一失败: %v", errs)
	}
	on := map[string]bool{}
	for _, a := range resolved {
		on[a.Spec.ID] = true
	}
	for _, id := range []string{"sft.post_burn", "sft.post_transfer",
		"sft.post_reject_transfer", "sft.post_freeze", "sft.post_merge"} {
		if on[id] {
			t.Errorf("未勾 %s,不应启用", id)
		}
	}
}

// TestSeedAutoPullRequires 只勾后置动作时自动补出全部前置(含传递依赖)。
func TestSeedAutoPullRequires(t *testing.T) {
	cfg := SeedConfigDefaults()
	cfg.Tokens.Count = 1
	cfg.Vesting.Plans = 0
	cfg.SFT.Count = 0
	cfg.Multisig.Count = 0
	cfg.Accounts.Count = 2
	cfg.Accounts.VcCert = false
	cfg.Accounts.Faucet = true
	cfg.Accounts.DID = false
	cfg.Accounts.BalanceTiers = nil

	// 只勾 vest.create;其前置链 vest.mint_escrow → tok.create → acct.faucet 均应被补出
	list := []SeedActionConfig{
		{ID: "vest.create", Enabled: true, Params: map[string]any{"plans": 2}},
	}

	resolved, errs := seedNormalizeActions(list, seedDefaultRunOptions())
	if len(errs) > 0 {
		t.Fatalf("归一失败: %v", errs)
	}
	got := map[string]bool{}
	for _, a := range resolved {
		got[a.Spec.ID] = true
	}
	for _, id := range []string{"vest.create", "vest.mint_escrow", "tok.create", "acct.faucet"} {
		if !got[id] {
			t.Errorf("勾 vest.create 后应自动补出 %s", id)
		}
	}
	// 未触碰的无关动作不应被带出
	if got["cmp.create_token"] {
		t.Error("不应补出无关的合规动作")
	}
}

// TestSeedNormalizeOrderByCatalog 归一后的执行顺序必须严格按目录 order。
func TestSeedNormalizeOrderByCatalog(t *testing.T) {
	list := []SeedActionConfig{
		{ID: "tx.mil_transfer", Enabled: true},
		{ID: "acct.did", Enabled: true},
		{ID: "tok.create", Enabled: true},
	}
	resolved, errs := seedNormalizeActions(list, seedDefaultRunOptions())
	if len(errs) > 0 {
		t.Fatalf("归一失败: %v", errs)
	}
	for i := 1; i < len(resolved); i++ {
		if resolved[i].Spec.Order <= resolved[i-1].Spec.Order {
					t.Fatalf("归一后顺序错乱: %s 在 %s 之后",
				resolved[i].Spec.ID, resolved[i-1].Spec.ID)
		}
	}
}

// TestSeedNormalizeUnknownAction 未知动作 id 报错而不是静默忽略。
func TestSeedNormalizeUnknownAction(t *testing.T) {
	_, errs := seedNormalizeActions([]SeedActionConfig{{ID: "no.such.action", Enabled: true}},
		seedDefaultRunOptions())
	if len(errs) == 0 {
		t.Fatal("未知动作应报错")
	}
	if !strings.Contains(strings.Join(errs, "\n"), "no.such.action") {
		t.Fatalf("错误信息应包含动作 id: %v", errs)
	}
}

// TestSeedNormalizeUnknownParam 未知参数报错(防止拼错旋钮名却静默生效)。
func TestSeedNormalizeUnknownParam(t *testing.T) {
	_, errs := seedNormalizeActions([]SeedActionConfig{
		{ID: "acct.faucet", Enabled: true, Params: map[string]any{"minBalans": 5}},
	}, seedDefaultRunOptions())
	if len(errs) == 0 {
		t.Fatal("未知参数应报错")
	}
}

// TestSeedNormalizeParamRangeAndEnum 范围与枚举校验。
func TestSeedNormalizeParamRangeAndEnum(t *testing.T) {
	_, errs := seedNormalizeActions([]SeedActionConfig{
		{ID: "ms.create", Enabled: true, Params: map[string]any{"threshold": 99}},
		{ID: "tok.mint", Enabled: true, Params: map[string]any{"mode": "nonsense"}},
	}, seedDefaultRunOptions())
	joined := strings.Join(errs, "\n")
	if !strings.Contains(joined, "threshold") {
		t.Errorf("应报 threshold 超范围: %v", errs)
	}
	if !strings.Contains(joined, "mode") {
		t.Errorf("应报 mode 枚举非法: %v", errs)
	}
}

// TestSeedNormalizeTargetsRejected 动作不接受的目标域必须报错。
func TestSeedNormalizeTargetsRejected(t *testing.T) {
	_, errs := seedNormalizeActions([]SeedActionConfig{
		{ID: "tok.create", Enabled: true, Targets: []string{seedTargetUsers}},
	}, seedDefaultRunOptions())
	if len(errs) == 0 {
		t.Fatal("tok.create 不接受 users 目标域,应报错")
	}
}

// TestSeedResolveActionsPlanParamsReachSpec plan 级参数必须进入派生规格,
// 否则用户改的数量/精度根本进不了计划(计划仍按旧默认造数据)。
// 2026-11-30 起不再"回写配置",而是由 seedPlanSpecFromActions 单向派生。
func TestSeedResolveActionsPlanParamsReachSpec(t *testing.T) {
	ap, errs := seedResolveActions([]SeedActionConfig{
		{ID: "tok.create", Enabled: true, Params: map[string]any{
			"count": 5, "decimals": []any{2, 8},
		}},
	}, seedDefaultRunOptions(), "test-phrase")
	if len(errs) > 0 {
		t.Fatalf("解析失败: %v", errs)
	}
	spec := seedPlanSpecFromActions(ap.Actions)
	if spec.Tokens.Count != 5 {
		t.Errorf("tokens.count 未进规格: %d", spec.Tokens.Count)
	}
	if len(spec.Tokens.Decimals) != 2 || spec.Tokens.Decimals[0] != 2 || spec.Tokens.Decimals[1] != 8 {
		t.Errorf("tokens.decimals 未进规格: %v", spec.Tokens.Decimals)
	}
}

// TestSeedResolveActionsSameConfigSameHash 同配置必须同哈希(断点续跑的前提)。
func TestSeedResolveActionsSameConfigSameHash(t *testing.T) {
	list, _ := SeedActionsForPreset("standard")
	a1, errs1 := seedResolveActions(list, seedDefaultRunOptions(), "test-phrase")
	a2, errs2 := seedResolveActions(list, seedDefaultRunOptions(), "test-phrase")
	if len(errs1) > 0 || len(errs2) > 0 {
		t.Fatalf("解析失败: %v %v", errs1, errs2)
	}
	if a1.ConfigHash != a2.ConfigHash {
		t.Fatalf("同配置哈希不一致: %s vs %s", a1.ConfigHash, a2.ConfigHash)
	}
}

// TestSeedRunOptionsNormalize 执行旋钮归一:非法值回落到安全默认。
func TestSeedRunOptionsNormalize(t *testing.T) {
	o := SeedRunOptions{OnError: "explode", TransientRetries: 99, ThrottleMs: -1, BackoffBaseMs: -5}
	n := o.normalize()
	if n.OnError != "continue" {
			t.Errorf("非法 onError 应回落 continue, got %q", n.OnError)
	}
	if n.TransientRetries != 10 {
		t.Errorf("重试次数应封顶 10, got %d", n.TransientRetries)
	}
	if n.ThrottleMs != 0 {
		t.Errorf("负节流应归零, got %d", n.ThrottleMs)
	}
	if n.BackoffBaseMs != 800 {
		t.Errorf("负退避基数应回落默认 800, got %d", n.BackoffBaseMs)
	}
	if n.ReportPath == "" || n.AssetsPath == "" {
		t.Error("产物路径应有默认值")
	}
}

// TestSeedRunOptionsOnErrorStopTurnsCritical onError=stop 时所有动作都变 critical
// (任一失败即中止),这是用户显式要求的 fail-fast 模式。
func TestSeedRunOptionsOnErrorStopTurnsCritical(t *testing.T) {
	opts := seedDefaultRunOptions()
	opts.OnError = "stop"
	resolved, errs := seedNormalizeActions([]SeedActionConfig{
		{ID: "tok.create", Enabled: true},
	}, opts)
	if len(errs) > 0 {
		t.Fatalf("归一失败: %v", errs)
	}
	for _, a := range resolved {
		if !a.Critical {
			t.Fatalf("%s 在 onError=stop 下应为 critical", a.Spec.ID)
		}
	}
}

// ==================== 报告与资产清单 ====================

// TestSeedReportCountsAndStatus 报告计数与整体状态推导。
func TestSeedReportCountsAndStatus(t *testing.T) {
	c := newSeedReportCollector("job1", "hash1")
	c.add(SeedStepResult{Action: "a", Status: seedStepOK})
	c.add(SeedStepResult{Action: "b", Status: seedStepSkipped})
	c.add(SeedStepResult{Action: "c", Status: seedStepFailed, Error: "boom"})
	c.add(SeedStepResult{Action: "d", Status: seedStepDeferred})
	rep := c.finish("")
	if rep.Counts.Ok != 1 || rep.Counts.Skipped != 1 || rep.Counts.Failed != 1 || rep.Counts.Deferred != 1 {
		t.Fatalf("计数错误: %+v", rep.Counts)
	}
	// 2026-12-10 失败语义重定义:business 失败不再把整轮标成 completed_with_errors
	if rep.Status != seedRunCompleted {
		t.Fatalf("有 failed 但无 fatal 应仍为 completed, got %q", rep.Status)
	}
	// 分母 = total(4) - skipped(1) - expected(0) = 3;ok=1 → 33%
	if rep.Health.Failed != 1 || rep.Health.Rate != 33 {
		t.Fatalf("健康度错误: %+v(ok=1/有效分母=3)", rep.Health)
	}
}

// TestSeedReportAllGreenIsCompleted 全绿才是 completed。
func TestSeedReportAllGreenIsCompleted(t *testing.T) {
	c := newSeedReportCollector("job1", "hash1")
	c.add(SeedStepResult{Action: "a", Status: seedStepOK})
	c.add(SeedStepResult{Action: "b", Status: seedStepSkipped})
	c.add(SeedStepResult{Action: "c", Status: seedStepExpected})
	c.add(SeedStepResult{Action: "d", Status: seedStepOK})
	rep := c.finish("")
	if rep.Status != seedRunCompleted {
		t.Fatalf("全绿应为 completed, got %q", rep.Status)
	}
}

// TestSeedReportDeferredOnlyIsCompleted 只有延后不算错误(P7):
// 延后是「当下做不了、重跑可续」,不是失败。
func TestSeedReportDeferredOnlyIsCompleted(t *testing.T) {
	c := newSeedReportCollector("job1", "hash1")
	c.add(SeedStepResult{Action: "a", Status: seedStepOK})
	c.add(SeedStepResult{Action: "b", Status: seedStepDeferred, Error: "faucet cooldown"})
	rep := c.finish("")
	if rep.Counts.Deferred != 1 {
		t.Fatalf("延后计数应保留: %+v", rep.Counts)
	}
	if rep.Status != seedRunCompleted {
		t.Fatalf("只有延后应为 completed, got %q", rep.Status)
	}
}

// TestSeedReportFatalIsFailed 出现 fatal 必须整体 failed。
func TestSeedReportFatalIsFailed(t *testing.T) {
	c := newSeedReportCollector("job1", "hash1")
	c.add(SeedStepResult{Action: "a", Status: seedStepOK})
	c.add(SeedStepResult{Action: "b", Status: seedStepFatal, Error: "node down"})
	rep := c.finish("node down")
	if rep.Status != seedRunFailed {
		t.Fatalf("应为 failed, got %q", rep.Status)
	}
	if rep.Fatal != "node down" {
		t.Fatalf("fatal 原因未记录: %q", rep.Fatal)
	}
}

// TestSeedAssetsExcludePrivateKeys 资产清单只能出地址/公钥,绝不带私钥。
func TestSeedAssetsExcludePrivateKeys(t *testing.T) {
	steps := []SeedStepResult{
		{Action: "acct.derive", Target: "user01", Status: seedStepOK, Data: map[string]any{
			"address": "2DSTxAj1h6JtrhyayNFo4heZBa29", "role": "user",
			"publicKey": "pk-b64", "privateKey": "MUST-NOT-LEAK",
		}},
		{Action: "tok.create", Target: "ST01", Status: seedStepOK, TxHash: "abc",
			Data: map[string]any{"symbol": "ST01", "address": "tokaddr", "decimals": uint8(6)}},
		{Action: "sft.slot", Target: "k1|transferable", Status: seedStepOK,
			Data: map[string]any{"key": "k1", "scenario": "transferable",
				"slotId": uint64(0), "tokenIds": []any{uint64(1), uint64(2)}, "transferable": true}},
	}
	a := seedBuildAssets("hash1", steps)
	if _, ok := a.Accounts["user01"]; !ok {
		t.Fatal("账户未进资产清单")
	}
	if a.Accounts["user01"].Address == "" {
		t.Fatal("地址缺失")
	}
	// 资产结构本身没有 privateKey 字段;确认产出 JSON 里不含私钥明文
	raw, err := json.Marshal(a)
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}
	if strings.Contains(string(raw), "MUST-NOT-LEAK") {
		t.Fatal("资产清单泄漏了私钥")
	}
	if strings.Contains(string(raw), "privateKey") {
		t.Fatal("资产清单出现了 privateKey 字段")
	}
	if len(a.Tokens) != 1 || a.Tokens[0].Symbol != "ST01" {
		t.Fatalf("代币清单错误: %+v", a.Tokens)
	}
	if a.TxCount != 1 {
		t.Fatalf("交易计数 = %d, 期望 1", a.TxCount)
	}
}

// TestSeedAssetsSkipFailedSteps 失败步骤的产物不能进清单(没上链的东西不算资产)。
func TestSeedAssetsSkipFailedSteps(t *testing.T) {
	a := seedBuildAssets("h", []SeedStepResult{
		{Action: "tok.create", Target: "ST01", Status: seedStepFailed,
			Data: map[string]any{"symbol": "ST01", "address": "ghost"}},
	})
	if len(a.Tokens) != 0 {
		t.Fatalf("失败步骤不应产生资产: %+v", a.Tokens)
	}
}

// TestSeedExplicitActionsAreSourceOfTruth 显式传动作清单时,base 里未声明的动作必须关闭:
// 否则「只勾 tok.mint」会因 base 默认全开而顺手跑完整个模板。
func TestSeedExplicitActionsAreSourceOfTruth(t *testing.T) {
	resolved, errs := seedNormalizeActions([]SeedActionConfig{
		{ID: "tok.mint", Enabled: true},
	}, seedDefaultRunOptions())
	if len(errs) > 0 {
		t.Fatalf("归一失败: %v", errs)
	}
	got := map[string]bool{}
	for _, a := range resolved {
		got[a.Spec.ID] = true
	}
	if !got["tok.mint"] || !got["tok.create"] {
		t.Fatalf("应只跑 tok.mint 与其前置 tok.create, got %v", got)
	}
	for _, id := range []string{"sft.create", "vc.issue", "tx.mil_transfer", "cmp.create_token"} {
		if got[id] {
			t.Errorf("未声明的 %s 不应被跑起来", id)
		}
	}
}

// ==================== 参数取值容错 ====================

// TestSeedParamsCoercion JSON 来回一趟后数字变 float64、布尔可能是字符串,
// 取值层必须全部兜住(否则手填 JSON 会静默取默认值)。
func TestSeedParamsCoercion(t *testing.T) {
	p := seedParams{
		"n":  float64(42),
		"s":  "abc",
		"b":  "true",
		"ls": []any{"x", "y"},
		"il": []any{float64(1), "2"},
	}
	if got := p.Int("n", 0); got != 42 {
		t.Errorf("float64 → int: %d", got)
	}
	if got := p.Uint("n", 0); got != 42 {
		t.Errorf("float64 → uint: %d", got)
	}
	if got := p.Str("s", ""); got != "abc" {
		t.Errorf("string: %q", got)
	}
	if !p.Bool("b", false) {
		t.Error("字符串 true 应转布尔")
	}
	if got := p.StrList("ls", nil); len(got) != 2 {
		t.Errorf("stringList: %v", got)
	}
	if got := p.IntList("il", nil); len(got) != 2 || got[1] != 2 {
		t.Errorf("intList 混合类型: %v", got)
	}
	// 缺省与空值都回落到默认
	if got := p.Str("missing", "def"); got != "def" {
		t.Errorf("缺省应回落默认: %q", got)
	}
	if got := p.Int("missing", 7); got != 7 {
		t.Errorf("缺省应回落默认: %d", got)
	}
}

// ==================== 辅助 ====================

type errString string

func (e errString) Error() string { return string(e) }
