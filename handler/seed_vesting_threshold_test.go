package handler

import "testing"

// ==================== CreateVesting 的链端固定余额门槛(2026-12-08 实跑) ====================
// 实测两轮:
//   total=110 万 → required 3,700,000
//   total=10 万  → required 3,700,000  ← 与参数无关
// 结论:370 万是链端 CreateVesting 对 creator 的**固定余额门槛**,不是托管额。
// 因此 full 的 10 个托管计划在 devNet 不可行(需 3,700 万,实有约 900 万),
// 只能下调计划数 —— 设计文档「风险与对策」:不可达时规模下调并写入文档。

// seedVestingCreatorMinBalance 的定义见 seed_gas_estimate.go(链端固定门槛 370 万)。

// seedVestingEscrowNeed 的实现见 seed_gas_estimate.go:
// 每计划按链端固定门槛 seedVestingCreatorMinBalance 计(与 recipients/total 无关)。

// TestSeedVestingEscrowNeed_FixedThreshold 门槛与 recipients/total 无关,只与计划数有关。
func TestSeedVestingEscrowNeed_FixedThreshold(t *testing.T) {
	// 同样 1 个计划,total 差 11 倍 → 需求必须相同
	small := SeedPlan{Vestings: []SeedVestingSpec{{
		Recipients: []SeedVestingRecipientSpec{{Total: 100_000}, {Total: 110_000}, {Total: 120_000}},
	}}}
	big := SeedPlan{Vestings: []SeedVestingSpec{{
		Recipients: []SeedVestingRecipientSpec{{Total: 1_100_000}, {Total: 1_210_000}, {Total: 1_320_000}},
	}}}
	if seedVestingEscrowNeed(small) != seedVestingEscrowNeed(big) {
		t.Fatalf("门槛须与 total 无关: %d vs %d",
			seedVestingEscrowNeed(small), seedVestingEscrowNeed(big))
	}
	if got := seedVestingEscrowNeed(small); got != seedVestingCreatorMinBalance {
		t.Fatalf("1 个计划需求 = %d, want %d", got, seedVestingCreatorMinBalance)
	}
	if got := seedVestingEscrowNeed(SeedPlan{}); got != 0 {
		t.Fatalf("无托管计划应为 0, got %d", got)
	}
	// 3 个计划 → 3 倍门槛
	three := SeedPlan{Vestings: []SeedVestingSpec{{}, {}, {}}}
	if got := seedVestingEscrowNeed(three); got != 3*seedVestingCreatorMinBalance {
		t.Fatalf("3 个计划需求 = %d, want %d", got, 3*seedVestingCreatorMinBalance)
	}
}

// full 的托管计划数须在链上现实内可达(每计划 370 万,admin 可用约 900 万 → 2 个)。
func TestSeedPreset_FullVestingPlansAffordable(t *testing.T) {
	ap, plan := seedEstimatePlanOf(t, "full")
	need := seedEstimateAdminNeedSafe(ap, plan, 130)
	if need > seedFullMaxAdminNeed {
		t.Fatalf("full 的 admin 需求 %d 超过链上现实上限 %d(托管 %d 个计划 × %d 门槛)",
			need, seedFullMaxAdminNeed, len(plan.Vestings), seedVestingCreatorMinBalance)
	}
	if len(plan.Vestings) == 0 {
		t.Fatal("full 仍应保留托管计划(演示价值),只是数量降到可达")
	}
	if len(plan.Vestings) > 1 {
		t.Fatalf("full 托管计划数 %d 超出可达范围(每计划 %d 门槛,admin 可用约 900 万)",
			len(plan.Vestings), seedVestingCreatorMinBalance)
	}
}
