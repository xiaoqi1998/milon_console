package handler

import "testing"

// ==================== 预估漏算托管出资本金(2026-12-08 实跑回归) ====================
// 实跑:10 个托管计划全部失败(required 3,700,000 / available 1,776,609)。
// 根因:CreateVesting 要 admin 用 MIL 一次性支付「托管总额」(Σ recipients.total),
// 10 个计划共 3,300 万 MIL —— 这不是 gas,seedEstimateAdminGas 完全没算。

// seedVestingEscrowNeed 的实现见 seed_gas_estimate.go。
// 托管出资总额 = Σ 计划 Σ 领取人 total。

// TestSeedVestingEscrowNeed 托管出资按「计划数 × 链端固定门槛」计。
// 门槛与 recipients/total 无关(2026-12-08 两轮实测:total 差 11 倍,required 都是 370 万)。
func TestSeedVestingEscrowNeed(t *testing.T) {
	one := SeedPlan{Vestings: []SeedVestingSpec{{
		Recipients: []SeedVestingRecipientSpec{{Total: 100_000}, {Total: 110_000}, {Total: 120_000}},
	}}}
	if got := seedVestingEscrowNeed(one); got != seedVestingCreatorMinBalance {
		t.Fatalf("1 个计划需求 = %d, want 门槛 %d", got, seedVestingCreatorMinBalance)
	}
	if got := seedVestingEscrowNeed(SeedPlan{}); got != 0 {
		t.Fatalf("无托管计划应为 0, got %d", got)
	}
	three := SeedPlan{Vestings: []SeedVestingSpec{{}, {}, {}}}
	if got := seedVestingEscrowNeed(three); got != 3*seedVestingCreatorMinBalance {
		t.Fatalf("3 个计划需求 = %d, want %d", got, 3*seedVestingCreatorMinBalance)
	}
	// 门槛与 total 无关:同样 1 个计划,total 差 11 倍 → 需求相同
	big := SeedPlan{Vestings: []SeedVestingSpec{{
		Recipients: []SeedVestingRecipientSpec{{Total: 1_100_000}, {Total: 1_210_000}, {Total: 1_320_000}},
	}}}
	if seedVestingEscrowNeed(one) != seedVestingEscrowNeed(big) {
		t.Fatalf("门槛须与 total 无关: %d vs %d",
			seedVestingEscrowNeed(one), seedVestingEscrowNeed(big))
	}
}

// TestSeedEstimateAdminGas_IncludesVestingEscrow 预估须把托管出资本金算进 admin 需求。
// 出资规模由预设决定(full 为 10 计划 × 3 人 × 10 万 = 300 万,见
// TestSeedPreset_FullVestingTotalIsAffordable 为什么不取更大的值)。
func TestSeedEstimateAdminGas_IncludesVestingEscrow(t *testing.T) {
	ap, plan := seedEstimatePlanOf(t, "full")
	gasOnly := seedEstimateAdminGas(ap, plan)
	escrow := seedVestingEscrowNeed(plan)
	if escrow == 0 {
		t.Fatal("full 须有托管计划")
	}
	need := seedEstimateAdminNeed(ap, plan)
	if need != gasOnly+escrow {
		t.Fatalf("admin 需求 = %d, want gas(%d) + 托管出资(%d) = %d",
			need, gasOnly, escrow, gasOnly+escrow)
	}
	// 回归:旧的 gas 预估只有 450 万左右,必须显著小于含出资的口径
	if gasOnly >= need {
		t.Fatal("含托管出资的需求须大于纯 gas 预估")
	}
	// 出资须与计划数 × 链端门槛对得上
	if want := uint64(len(plan.Vestings)) * seedVestingCreatorMinBalance; escrow != want {
		t.Fatalf("托管出资 %d 与 计划数×门槛 %d 不一致", escrow, want)
	}
}

// TestSeedEstimateAdminNeed_NoVesting 无关计划时需求 = 纯 gas。
func TestSeedEstimateAdminNeed_NoVesting(t *testing.T) {
	ap, plan := seedEstimatePlanOf(t, "minimal")
	if seedVestingEscrowNeed(plan) != 0 {
		t.Fatal("minimal 不应有托管计划")
	}
	if got, want := seedEstimateAdminNeed(ap, plan), seedEstimateAdminGas(ap, plan); got != want {
		t.Fatalf("无托管时需求 %d 应等于 gas %d", got, want)
	}
}

// TestSeedEstimateRun_AdminGasSafeCoversEscrow 归集目标须覆盖托管出资,
// 否则归集会「补足」一个错误的缺口,后段必然 513。
func TestSeedEstimateRun_AdminGasSafeCoversEscrow(t *testing.T) {
	ap, plan := seedEstimatePlanOf(t, "full")
	est := seedEstimateRun(ap, plan)
	escrow := seedVestingEscrowNeed(plan)
	if est.AdminGasSafe <= escrow {
		t.Fatalf("安全值 %d 必须大于托管出资 %d,否则归集补不够", est.AdminGasSafe, escrow)
	}
}
