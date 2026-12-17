package handler

import (
	"context"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// ---------- vesting oracle:向量对照 tools/vesting_oracle.py 实时计算 ----------

func TestVestingClaimableAtOracleVectors(t *testing.T) {
	// 向量 1..5 全部由 tools/vesting_oracle.py 的 VestingSchedule.cumulative 现算:
	//   s=V(1000,100,10,10,9) start=0
	//     cumulative(0)=0  cumulative(9999)=0  cumulative(10000)=100  cumulative(20000)=200  cumulative(100000)=1000
	//   s=V(1001,100,5,7,3) start=1000000 (不整除,末期补余数)
	//     cumulative(1004999)=0  cumulative(1005000)=100  cumulative(1012000)=400  cumulative(1019000)=700  cumulative(1026000)=1001
	//   s=V(501,0,0,3,10) start=0
	//     cumulative(0)=0  cumulative(3000)=50
	s := vestingSchedule{TotalAmount: 1000, InitialAmount: 100, InitialPeriodSecs: 10, PeriodSecs: 10, Periods: 9}
	cases := []struct {
		now  int64
		want uint64
	}{
		{0, 0}, {9999, 0}, {10000, 100}, {20000, 200}, {100000, 1000},
		// 封顶:远超最后一个周期仍是 total
		{9_999_999, 1000},
	}
	for _, c := range cases {
		if got := vestingClaimableAt(s, 0, c.now); got != c.want {
			t.Fatalf("vector1 now=%d want=%d got=%d", c.now, c.want, got)
		}
	}

	// 不整除:total-initial=901, periods=3 → per=300, 末期补 1
	s2 := vestingSchedule{TotalAmount: 1001, InitialAmount: 100, InitialPeriodSecs: 5, PeriodSecs: 7, Periods: 3}
	cases2 := []struct {
		now  int64
		want uint64
	}{
		{1_004_999, 0}, {1_005_000, 100}, {1_012_000, 400}, {1_019_000, 700}, {1_026_000, 1001},
	}
	for _, c := range cases2 {
		if got := vestingClaimableAt(s2, 1_000_000, c.now); got != c.want {
			t.Fatalf("vector2 now=%d want=%d got=%d", c.now, c.want, got)
		}
	}

	// 无 cliff(initial_period_seconds=0)
	s3 := vestingSchedule{TotalAmount: 501, InitialAmount: 0, InitialPeriodSecs: 0, PeriodSecs: 3, Periods: 10}
	if got := vestingClaimableAt(s3, 0, 0); got != 0 {
		t.Fatalf("vector3 cliff 0 want=0 got=%d", got)
	}
	if got := vestingClaimableAt(s3, 0, 3000); got != 50 {
		t.Fatalf("vector3 3000 want=50 got=%d", got)
	}

	// cliff 前一律 0
	c4 := vestingSchedule{TotalAmount: 1000, InitialAmount: 1000, InitialPeriodSecs: 1, PeriodSecs: 1, Periods: 1}
	if got := vestingClaimableAt(c4, 0, 999); got != 0 {
		t.Fatalf("cliff 前应为 0, got=%d", got)
	}

	// oracle claimable = max(0, cumulative - claimed)
	if got := vestingOracleClaimable(s, 0, 20000, 50); got != 150 {
		t.Fatalf("oracleClaimable want=150 got=%d", got)
	}
	if got := vestingOracleClaimable(s, 0, 20000, 500); got != 0 {
		t.Fatalf("已领超过累计应下限 0, got=%d", got)
	}
}

// ---------- token 守恒 ----------

func TestCheckTokenConservation(t *testing.T) {
	cc := &checkupCtx{Ctx: context.Background(), RunID: "r1"}
	// supply=100, Σ holders=60+40 → pass
	newFakeCheckupScan(t, map[string]any{
		"/index/token/T1/holder_list": map[string]any{
			"list":  []any{map[string]any{"account": "A", "token_balance": "60"}, map[string]any{"account": "B", "token_balance": "40"}},
			"total": 2,
		},
	})
	cc.reader = &fakeCheckupReader{viewFn: func(app, method string, args map[string]any) (any, error) {
		if app == "token" && method == "TotalSupply" {
			return uint64(100), nil
		}
		return nil, fmt.Errorf("unexpected %s.%s", app, method)
	}}
	items := checkTokenConservation(cc, []checkupTarget{{Kind: "token", Address: "T1"}})
	it := findCheckupItem(items, "L3.token.T1.supply_conservation")
	if it == nil || it.Status != CheckupStatusPass || it.Category != CheckupCatInvariant {
		t.Fatalf("守恒应通过: %+v", it)
	}
	if it.Evidence["formula"] == nil || it.Evidence["left"] != "100" || it.Evidence["right"] != "100" || it.Evidence["diff"] != "0" {
		t.Fatalf("evidence 不完整: %+v", it.Evidence)
	}

	// supply != Σ → fail/invariant,diff 可读
	cc2 := &checkupCtx{Ctx: context.Background(), RunID: "r2"}
	cc2.reader = &fakeCheckupReader{viewFn: func(app, method string, args map[string]any) (any, error) {
		return uint64(130), nil
	}}
	items2 := checkTokenConservation(cc2, []checkupTarget{{Kind: "token", Address: "T1"}})
	it2 := findCheckupItem(items2, "L3.token.T1.supply_conservation")
	if it2 == nil || it2.Status != CheckupStatusFail || it2.Category != CheckupCatInvariant {
		t.Fatalf("不守恒应 fail/invariant: %+v", it2)
	}
	if it2.Evidence["diff"] != "30" {
		t.Fatalf("diff 应为 30, got %v", it2.Evidence["diff"])
	}

	// holder 列表为空 → skip
	newFakeCheckupScan(t, map[string]any{
		"/index/token/T1/holder_list": map[string]any{"list": []any{}, "total": 0},
	})
	items3 := checkTokenConservation(cc2, []checkupTarget{{Kind: "token", Address: "T1"}})
	it3 := findCheckupItem(items3, "L3.token.T1.supply_conservation")
	if it3 == nil || it3.Status != CheckupStatusSkip {
		t.Fatalf("空持仓列表应 skip: %+v", it3)
	}

	// 无目标 → skip 占位
	items4 := checkTokenConservation(cc2, nil)
	if len(items4) != 1 || items4[0].Status != CheckupStatusSkip {
		t.Fatalf("无目标应有 skip 占位: %+v", items4)
	}
}

// ---------- SFT 聚合 ----------

func TestCheckSftAggregates(t *testing.T) {
	cc := &checkupCtx{Ctx: context.Background()}
	cc.reader = &fakeCheckupReader{viewFn: func(app, method string, args map[string]any) (any, error) {
		if app == "sftoken" && method == "TotalSupply" {
			return uint64(100), nil
		}
		return nil, fmt.Errorf("unexpected %s.%s", app, method)
	}}
	newFakeCheckupScan(t, map[string]any{
		"/index/sft/S1/holder_list": map[string]any{
			"list":  []any{map[string]any{"holder": "A", "total_value": "60"}, map[string]any{"holder": "B", "total_value": "40"}},
			"total": 2,
		},
	})
	items := checkSftAggregates(cc, []checkupTarget{{Kind: "sft", Address: "S1"}})
	it := findCheckupItem(items, "L3.sft.S1.supply_aggregate")
	if it == nil || it.Status != CheckupStatusPass {
		t.Fatalf("SFT 聚合应 pass: %+v", it)
	}
}

// ---------- vesting 不变量 + oracle ----------

func TestCheckVestingInvariants(t *testing.T) {
	oldNow := checkupNow
	oldSeed := checkupSeedAssetsPath
	oldSkew := checkupInvClockSkewMs
	t.Cleanup(func() {
		checkupNow = oldNow
		checkupSeedAssetsPath = oldSeed
		checkupInvClockSkewMs = oldSkew
	})
	dir := t.TempDir()
	checkupSeedAssetsPath = filepath.Join(dir, "seed_assets.json")
	if err := os.WriteFile(checkupSeedAssetsPath, []byte(`{"vestings":[{"key":"v1","vestingId":"VID1","recipients":1}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	fixedNow := int64(1_000_000_020_000) // start=1e12, period 10s → 2 期: 100 + 2*100 = 300
	checkupNow = func() int64 { return fixedNow }
	checkupInvClockSkewMs = 0

	cc := &checkupCtx{Ctx: context.Background()}
	cc.reader = &fakeCheckupReader{viewFn: func(app, method string, args map[string]any) (any, error) {
		if app != "token" {
			return nil, fmt.Errorf("unexpected app %s", app)
		}
		switch method {
		case "VestingInfo":
			return map[string]any{
				"total_amount":     uint64(1000),
				"remaining_amount": uint64(950),
				"start_at_ms":      int64(1_000_000_000_000),
				"recipients":       []any{map[string]any{"recipient": "R1", "total_amount": uint64(1000), "initial_amount": uint64(100), "periods": uint64(9), "period_seconds": uint64(10), "amount_per_period": uint64(100)}},
				"claimed_amounts":  []any{uint64(50)},
			}, nil
		case "VestingClaimable":
			return uint64(250), nil // oracle: cumulative=300 - claimed 50 = 250
		}
		return nil, fmt.Errorf("unexpected token.%s", method)
	}}
	items := checkVestingInvariants(cc)
	acct := findCheckupItem(items, "L3.vesting.VID1.accounting")
	if acct == nil || acct.Status != CheckupStatusPass || acct.Category != CheckupCatInvariant {
		t.Fatalf("Vesting 会计恒等式应 pass: %+v", acct)
	}
	cl := findCheckupItem(items, "L3.vesting.VID1.R1.claimable_oracle")
	if cl == nil || cl.Status != CheckupStatusPass {
		t.Fatalf("VestingClaimable 应落在 oracle 窗口内: %+v", cl)
	}
	if cl.Evidence["oracleAtNow"] != "250" || cl.Evidence["left"] != "250" {
		t.Fatalf("oracle evidence 不对: %+v", cl.Evidence)
	}

	// 链上可领偏离 oracle → fail/invariant
	cc.reader = &fakeCheckupReader{viewFn: func(app, method string, args map[string]any) (any, error) {
		switch method {
		case "VestingInfo":
			return map[string]any{
				"total_amount":     uint64(1000),
				"remaining_amount": uint64(950),
				"start_at_ms":      int64(1_000_000_000_000),
				"recipients":       []any{map[string]any{"recipient": "R1", "total_amount": uint64(1000), "initial_amount": uint64(100), "periods": uint64(9), "period_seconds": uint64(10), "amount_per_period": uint64(100)}},
				"claimed_amounts":  []any{uint64(50)},
			}, nil
		case "VestingClaimable":
			return uint64(999), nil
		}
		return nil, fmt.Errorf("unexpected")
	}}
	items2 := checkVestingInvariants(cc)
	cl2 := findCheckupItem(items2, "L3.vesting.VID1.R1.claimable_oracle")
	if cl2 == nil || cl2.Status != CheckupStatusFail || cl2.Category != CheckupCatInvariant {
		t.Fatalf("偏离 oracle 应 fail/invariant: %+v", cl2)
	}

	// 无 vesting 目标 → skip
	checkupSeedAssetsPath = filepath.Join(dir, "missing.json")
	items3 := checkVestingInvariants(cc)
	if len(items3) != 1 || items3[0].Status != CheckupStatusSkip {
		t.Fatalf("无 vesting 目标应 skip: %+v", items3)
	}
}

// ---------- compliance / event / approval ----------

func TestCheckComplianceConsistency(t *testing.T) {
	oldSeed := checkupSeedAssetsPath
	t.Cleanup(func() { checkupSeedAssetsPath = oldSeed })
	dir := t.TempDir()
	checkupSeedAssetsPath = filepath.Join(dir, "seed_assets.json")
	if err := os.WriteFile(checkupSeedAssetsPath, []byte(`{"compliance":[{"symbol":"C","address":"CT1"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cc := &checkupCtx{Ctx: context.Background()}
	cc.reader = &fakeCheckupReader{viewFn: func(app, method string, args map[string]any) (any, error) {
		if app == "token" && method == "Compliance" {
			return map[string]any{"mode": "All", "requirements": []any{"cred1"}}, nil
		}
		return nil, fmt.Errorf("unexpected")
	}}
	items := checkComplianceConsistency(cc, nil)
	it := findCheckupItem(items, "L3.compliance.CT1.requirements")
	if it == nil || it.Status != CheckupStatusPass || it.Category != CheckupCatInvariant {
		t.Fatalf("合规配置应 pass: %+v", it)
	}
	// requirements 为空 → fail
	cc.reader = &fakeCheckupReader{viewFn: func(app, method string, args map[string]any) (any, error) {
		return map[string]any{"mode": "All", "requirements": []any{}}, nil
	}}
	items2 := checkComplianceConsistency(cc, nil)
	if it2 := findCheckupItem(items2, "L3.compliance.CT1.requirements"); it2 == nil || it2.Status != CheckupStatusFail {
		t.Fatalf("空 requirements 应 fail: %+v", it2)
	}
}

func TestCheckEventStateSample(t *testing.T) {
	cc := &checkupCtx{Ctx: context.Background()}
	cc.reader = &fakeCheckupReader{txFn: func(hash string) (checkupChainTx, error) {
		if hash == "h1" {
			return checkupChainTx{Found: true, Hash: hash, State: "success", GasCharged: 21}, nil
		}
		if hash == "h2" {
			return checkupChainTx{Found: true, Hash: hash, State: "pending"}, nil
		}
		return checkupChainTx{Found: false, Hash: hash}, nil
	}}
	items := checkEventStateSample(cc, []checkupTarget{{Address: "h1"}, {Address: "h2"}, {Address: "h3"}})
	if it := findCheckupItem(items, "L3.event.h1.state"); it == nil || it.Status != CheckupStatusPass {
		t.Fatalf("success 应 pass: %+v", it)
	}
	if it := findCheckupItem(items, "L3.event.h2.state"); it == nil || it.Status != CheckupStatusWarn {
		t.Fatalf("pending 应 warn: %+v", it)
	}
	if it := findCheckupItem(items, "L3.event.h3.state"); it == nil || it.Status != CheckupStatusSkip {
		t.Fatalf("未找到应 skip: %+v", it)
	}
}

func TestCheckApprovalConsistency(t *testing.T) {
	cc := &checkupCtx{Ctx: context.Background()}
	cc.targetsOnce.Do(func() {
		cc.targets = checkupTargets{
			Tokens:   []checkupTarget{{Kind: "token", Address: "T1"}},
			Accounts: []checkupTarget{{Kind: "account", Address: "A1"}, {Kind: "account", Address: "A2"}},
		}
	})
	cc.reader = &fakeCheckupReader{viewFn: func(app, method string, args map[string]any) (any, error) {
		if app == "token" && method == "ApprovalOf" {
			if args["owner"] != "A1" || args["spender"] != "A2" {
				return nil, fmt.Errorf("args 不对: %+v", args)
			}
			return uint64(5), nil
		}
		return nil, fmt.Errorf("unexpected")
	}}
	items := checkApprovalConsistency(cc)
	it := findCheckupItem(items, "L3.approval.T1.A1.A2.read")
	if it == nil || it.Status != CheckupStatusPass {
		t.Fatalf("ApprovalOf 读一致应 pass: %+v", it)
	}
	if it.Evidence["allowance"] != "5" {
		t.Fatalf("allowance evidence 不对: %+v", it.Evidence)
	}
}

func TestRunCheckupL3AndLayerRegistered(t *testing.T) {
	if getCheckupLayer("L3") == nil || getCheckupLayer("L3").Title != "业务不变量" {
		t.Fatalf("L3 层未注册或标题不对: %+v", getCheckupLayer("L3"))
	}
	oldDir := seedAccountBookDir
	oldReg := seedDatasetRegistryPath
	oldSeed := checkupSeedAssetsPath
	t.Cleanup(func() {
		seedAccountBookDir = oldDir
		seedDatasetRegistryPath = oldReg
		checkupSeedAssetsPath = oldSeed
	})
	seedAccountBookDir = t.TempDir()
	seedDatasetRegistryPath = filepath.Join(t.TempDir(), "registry.json")
	checkupSeedAssetsPath = filepath.Join(t.TempDir(), "none.json")
	newFakeCheckupScan(t, map[string]any{})
	items := runCheckupL3(&checkupCtx{Ctx: context.Background()})
	if len(items) == 0 {
		t.Fatalf("目标为空也应输出 skip 占位项")
	}
	for _, it := range items {
		if it.Layer != "L3" {
			t.Fatalf("L3 产出 item 的 Layer 应为 L3: %+v", it)
		}
		if it.Category != "" && it.Category != CheckupCatInvariant && it.Category != CheckupCatAPIError {
			t.Fatalf("L3 item 分类不合法: %+v", it)
		}
	}
}

var _ = big.NewInt
var _ = sync.Once{}
