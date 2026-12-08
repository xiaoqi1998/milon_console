package handler

import "testing"

// ==================== 归集须为「后续自付的账户」留够钱(2026-12-08 实跑回归) ====================
// 实跑:cmp.set_mode / cmp.add_requirement / cmp.mint_to_minter / cmp.reject_uncertified
// 由合规代币的 owner(CertifiedReceiver = names[0] = test01)付费,
// tx.mil_transfer / tx.batch_transfer 由出资方付费。
// 归集按 keepPerAccount=20 万收钱,没考虑这些账户后面还要自付 →
// test01 余额只剩 1,380 / 28,后段 11 条 513。

// seedSelfPayReserve 的实现见 seed_self_pay_reserve.go。
// 预留 = 该账户要自付的动作笔数 × 单笔 gas 上界,向上取整到 10 万。

// TestSeedSelfPayReserve_FullOwner 合规 owner / minter 须有预留。
func TestSeedSelfPayReserve_FullOwner(t *testing.T) {
	_, plan := seedEstimatePlanOf(t, "full")
	// names[0] = test01 是合规 CertifiedReceiver + 批量转账出资方
	got := seedSelfPayReserve(plan, "test01")
	if got == 0 {
		t.Fatal("test01(合规 owner + 批量出资方)须有自付预留")
	}
	if got < 200_000 {
		t.Fatalf("预留 %d 应 ≥ 20 万(合规 6 笔 + 批量 1 笔 + 互转)", got)
	}
	// minter 也须有预留
	if seedSelfPayReserve(plan, plan.Compliance[0].MinterUser) == 0 {
		t.Fatal("合规 minter 须有自付预留")
	}
	// rotate 轮流下每个用户都持 1 个槽、都有自付后置 → 预留 > 0 是对的
	if seedSelfPayReserve(plan, "test50") == 0 {
		t.Fatal("full 里每个用户都是某槽持有人(后置自付),预留不应为 0")
	}
	// 预留必须是 10 万的整数倍(向上取整,给足余量)
	if got%100_000 != 0 {
		t.Fatalf("预留 %d 应为 10 万的整数倍", got)
	}
}

// TestSeedSelfPayReserve_NoRoles 什么都不参与的账户预留为 0。
func TestSeedSelfPayReserve_NoRoles(t *testing.T) {
	plan := SeedPlan{
		Users: []SeedAccountSpec{{Name: "u1"}},
		Compliance: []SeedComplianceSpec{
			{CertifiedReceiver: "other", MinterUser: "other2", UncertifiedVictim: "other3"},
		},
		Txs: SeedTxsSpec{MilTransfers: []SeedMilTransfer{{From: "x", To: "y", Amount: 1}}},
	}
	if got := seedSelfPayReserve(plan, "u1"); got != 0 {
		t.Fatalf("无自付动作应预留 0, got %d", got)
	}
}

// TestSeedConsolidationPlan_KeepsSelfPayReserve 归集时自付预留须叠加在 keep 之上。
func TestSeedConsolidationPlan_KeepsSelfPayReserve(t *testing.T) {
	// 余额 100 万,keep 20 万,自付预留 20 万 → 最多可转 100万 - 20万 - 20万 - gas
	const bal = uint64(1_000_000)
	const keep = uint64(200_000)
	const reserve = uint64(200_000)
	got := seedConsolidationPlan(1_500_000, 0, []uint64{bal}, keep, 0, []uint64{reserve})
	if len(got) != 1 {
		t.Fatalf("应返回 1 项, got %d", len(got))
	}
	want := bal - keep - reserve - seedGasMilTransfer
	if got[0] != want {
		t.Fatalf("可转出 %d, want %d(须扣 keep + 自付预留 + gas)", got[0], want)
	}
}

// 自付预留大于余额时不得把账户收成负数(直接跳过该户)。
func TestSeedConsolidationPlan_SkipsWhenReserveExceedsBalance(t *testing.T) {
	got := seedConsolidationPlan(1_000_000, 0,
		[]uint64{210_000}, 200_000, 0, []uint64{200_000})
	if got[0] != 0 {
		t.Fatalf("余额不足 keep+预留+gas 时应跳过, got %d", got[0])
	}
}
