package handler

import "testing"

// ==================== reject_transfer 目标自动选取 ====================
// 回归:目录只声明 requireBlocked,没有 to 参数;计划里也只有 scenario=reject_transfer
// 才生成 PostOps。于是 transferable/frozen 场景跑 sft.post_reject_transfer 时
// toName="" → 「接收人 "" 不在计划中」6 条失败。
//
// 修法:未指定接收人时自动挑一个「非持有人」账号;全数据集只有 1 个账号时跳过。

func TestSeedPickRejectTarget_AvoidsHolder(t *testing.T) {
	plan := SeedPlan{
		Users: []SeedAccountSpec{
			{Name: "test01"}, {Name: "test02"}, {Name: "test03"},
		},
	}
	got := seedPickRejectTarget(plan, "test01")
	if got == "" {
		t.Fatal("应能挑到非持有人")
	}
	if got == "test01" {
		t.Fatalf("不得挑持有人本人(SelfTransfer 1287), got %s", got)
	}
}

func TestSeedPickRejectTarget_SingleUserReturnsEmpty(t *testing.T) {
	plan := SeedPlan{Users: []SeedAccountSpec{{Name: "test01"}}}
	if got := seedPickRejectTarget(plan, "test01"); got != "" {
		t.Fatalf("只有持有人时无可用目标,应返回空, got %s", got)
	}
}

func TestSeedPickRejectTarget_SkipsHolderAmongMany(t *testing.T) {
	plan := SeedPlan{
		Users: []SeedAccountSpec{
			{Name: "test02"}, {Name: "test01"}, {Name: "test03"},
		},
	}
	got := seedPickRejectTarget(plan, "test01")
	if got == "test01" || got == "" {
		t.Fatalf("应挑非持有人, got %q", got)
	}
}
