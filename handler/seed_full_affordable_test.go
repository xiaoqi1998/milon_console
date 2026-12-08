package handler

import "testing"

// ==================== full 的托管额须在链上现实内可行(2026-12-08 实跑回归) ====================
// 实跑:10 个托管计划每个要 admin 用 MIL 支付 330 万(3 人 × 110 万),
// 10 个计划共 3,300 万 —— 而链上 100 个用户余额合计仅约 1,218 万,
// admin 自己一次只能领 1 MIL。归集补不够,10 个 vest.create 全部 513。
//
// 设计文档「风险与对策」:不可达时 full 的规模下调并写入文档。
// 这里把 full 的每人 total 降到 10 万(出资 300 万),总需求约 884 万,在现实内。

// seedFullMaxAdminNeed 链上现实下 full 可承受的 admin MIL 需求上限。
// 依据:100 个用户余额合计约 1,218 万 + admin 自领 100 万,留一部分余量。
const seedFullMaxAdminNeed = uint64(13_000_000)

func TestSeedPreset_FullVestingTotalIsAffordable(t *testing.T) {
	ap, plan := seedEstimatePlanOf(t, "full")
	if len(plan.Vestings) != 10 {
		t.Fatalf("full 须有 10 个托管计划, got %d", len(plan.Vestings))
	}
	escrow := seedVestingEscrowNeed(plan)
	need := seedEstimateAdminNeedSafe(ap, plan, 130)
	if need > seedFullMaxAdminNeed {
		t.Fatalf("full 的 admin 需求 %d 超过链上现实上限 %d(托管出资 %d)——归集补不够,后段必然 513",
			need, seedFullMaxAdminNeed, escrow)
	}
	// 托管额仍须有意义(不是象征性的 1)
	if escrow < 1_000_000 {
		t.Errorf("托管出资 %d 过小,失去演示意义", escrow)
	}
}

// standard / minimal 不得受影响(它们没有托管计划)。
func TestSeedPreset_StandardVestingUnchanged(t *testing.T) {
	ap, plan := seedEstimatePlanOf(t, "standard")
	if len(plan.Vestings) != 0 {
		t.Fatalf("standard 不应有托管计划, got %d", len(plan.Vestings))
	}
	if seedEstimateAdminNeedSafe(ap, plan, 130) != seedEstimateAdminGas(ap, plan)*130/100 {
		t.Fatal("standard 无托管出资,需求应等于 gas × 1.3")
	}
}

// full 预设须显式声明 total(不靠目录默认的 100 万,那样出资 3,300 万不可达)。
func TestSeedPreset_FullDeclaresVestingTotal(t *testing.T) {
	acts, err := SeedActionsForPreset("full")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, a := range acts {
		if a.ID != "vest.create" {
			continue
		}
		found = true
		raw, ok := a.Params["total"]
		if !ok {
			t.Fatal("full 的 vest.create 须显式声明 total(默认 100 万会让出资 3,300 万,链上不可达)")
		}
		n, ok := seedCoerceInt(raw)
		if !ok {
			t.Fatalf("total 须为整数, got %v", raw)
		}
		if n > 100_000 {
			t.Fatalf("full 的每人 total=%d 过高:3 人 × 10 计划须 ≤ 300 万出资", n)
		}
	}
	if !found {
		t.Fatal("full 须启用 vest.create")
	}
}
