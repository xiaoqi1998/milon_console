package handler

import "testing"

// ==================== 归集不得收走「交易演示出资方」的钱(2026-12-08 实跑回归) ====================
// 实跑:tx.batch_transfer 失败,test01 余额只剩 303,而单笔 gas 需 4,704。
// 根因:tx.mil_transfer / tx.batch_transfer 是**演示动作**,作用就是把钱转出去;
// 归集把它们出资方的钱收走(只留 keepPerAccount=20 万作 gas),演示就没余额可转。
//
// 修法:出资方不参与归集(预留 = 全部余额),让它们保持能演示的状态。

// seedIsTxDemoPayer 的实现见 seed_self_pay_reserve.go:
// 判断账户是否是交易演示(互转 / 批量转账)的出资方。

func TestSeedIsTxDemoPayer(t *testing.T) {
	plan := SeedPlan{Txs: SeedTxsSpec{
		MilTransfers: []SeedMilTransfer{
			{From: "test01", To: "test03"},
			{From: "test02", To: "test04"},
		},
		BatchFrom: "test01",
	}}
	if !seedIsTxDemoPayer(plan, "test01") {
		t.Fatal("test01 是互转与批量出资方 → 应识别")
	}
	if !seedIsTxDemoPayer(plan, "test02") {
		t.Fatal("test02 是互转出资方 → 应识别")
	}
	if seedIsTxDemoPayer(plan, "test50") {
		t.Fatal("test50 不出资 → 不应识别")
	}
	// 空计划
	if seedIsTxDemoPayer(SeedPlan{}, "x") {
		t.Fatal("空计划不应识别任何人")
	}
}

// 出资方的自付预留须是「全部余额」——归集不收它的钱。
func TestSeedSelfPayReserve_TxDemoPayerKeepsAll(t *testing.T) {
	plan := SeedPlan{
		Users: []SeedAccountSpec{{Name: "test01"}, {Name: "test50"}},
		Txs: SeedTxsSpec{
			MilTransfers: []SeedMilTransfer{{From: "test01", To: "test03"}},
			BatchFrom:    "test01",
		},
	}
	// 出资方:预留须极大(归集实际跳过它)
	if got := seedSelfPayReserve(plan, "test01"); got < 10_000_000 {
		t.Fatalf("交易演示出资方预留 %d 应足够大以阻止归集(它的钱要留着演示转账)", got)
	}
	// 非出资方且无其它自付角色:预留 0
	if got := seedSelfPayReserve(plan, "test50"); got != 0 {
		t.Fatalf("test50 无自付角色,预留应为 0, got %d", got)
	}
}

// full 预设下 test01 既是合规 owner 又是交易演示出资方 → 必须跳过归集。
func TestSeedConsolidationPlan_SkipsTxDemoPayer(t *testing.T) {
	_, plan := seedEstimatePlanOf(t, "full")
	if !seedIsTxDemoPayer(plan, "test01") {
		t.Fatal("full 里 test01 应是交易演示出资方")
	}
	reserves := make([]uint64, len(plan.Users))
	for i, u := range plan.Users {
		reserves[i] = seedSelfPayReserve(plan, u.Name)
	}
	// 给 test01 一个大余额,验证归集不收它
	balances := make([]uint64, len(plan.Users))
	for i := range balances {
		balances[i] = 5_000_000
	}
	got := seedConsolidationPlan(50_000_000, 0, balances, 200_000, 0, reserves)
	// test01 = names[0] = 下标 0
	if got[0] != 0 {
		t.Fatalf("交易演示出资方 test01 不得被归集, got %d", got[0])
	}
	// 其它账户仍可被归集(证明归集本身没坏)
	collected := uint64(0)
	for _, g := range got {
		collected += g
	}
	if collected == 0 {
		t.Fatal("其它账户仍应可归集")
	}
}
