package handler

import (
	"strings"
	"testing"

	"github.com/milon-labs/milon-go-sdk/api"
)

// 事件提取:32B 对齐值、首地址(20B)、u64 序列。
func TestSeedEventExtractors(t *testing.T) {
	val32 := make([]byte, 32)
	for i := range val32 {
		val32[i] = byte(i)
	}
	events := []api.EventEntry{
		{Data: api.TypeTagWithData{Value: append(append([]byte{}, val32...), make([]byte, 20)...)}},
	}
	ids := seedEventHex32s(events)
	if len(ids) != 1 || len(ids[0]) != 64 {
		t.Fatalf("hex32: %v", ids)
	}
	if seedEventAddr0(events) == "" {
		t.Fatal("addr0 应从 32B 值的前 20B 解出地址")
	}
	u64s := seedEventU64s([]api.EventEntry{{Data: api.TypeTagWithData{Value: []byte{1, 2, 3, 4, 5, 6, 7, 8, 9}}}})
	if len(u64s) != 1 || u64s[0] == 0 {
		t.Fatalf("u64: %v", u64s)
	}
}

// 覆盖映射:7 个 stk 动作 ↔ 22 个 staking 方法(16 entry + 6 view 全覆盖)。
func TestSeedCoverageStaking(t *testing.T) {
	catalog := map[string]bool{}
	for _, s := range seedActionCatalog() {
		catalog[s.ID] = true
	}
	want := map[string][]string{
		"stk.create_pool": {"staking.CreatePool"},
		"stk.lifecycle":   {"staking.PausePool", "staking.ResumePool", "staking.ClosePool", "staking.SweepPoolResidual"},
		"stk.stake":       {"staking.StakeIntoPool", "staking.CancelPendingStake"},
		"stk.unstake":     {"staking.RequestUnstake", "staking.CancelUnstake", "staking.ClaimPrincipal"},
		"stk.rewards":     {"staking.AccruePoolReward", "staking.ClaimDefaultRewards", "staking.ClaimAssetRewards"},
		"stk.commission":  {"staking.ClaimPoolCommission", "staking.RequestPoolRewardConfig", "staking.ClaimCommission"},
		"stk.readback":    {"staking.Pool", "staking.TotalStake", "staking.Position", "staking.AssetRewards", "staking.PoolTreasuryBalance", "staking.CommissionBalance"},
	}
	for action, methods := range want {
		if !catalog[action] {
			t.Fatalf("目录缺动作 %s", action)
		}
		for _, m := range methods {
			found := false
			for _, registered := range seedCoverageMap[action] {
				if registered == m {
					found = true
				}
			}
			if !found {
				t.Fatalf("%s 未登记 %s", action, m)
			}
		}
	}
}

// resolveTargets:stk.stake/unstake 按「池|人」细分,其余按池。
func TestSeedStakingTargets(t *testing.T) {
	plan, _ := BuildSeedPlanV2(SeedConfigDefaults())
	plan.Stakings = []SeedStakingSpec{
		{Key: "sp01", Stakers: []string{"test01", "test02"}},
		{Key: "sp02", Stakers: []string{"test01"}},
	}
	r := &seedRunner{plan: plan}
	targetsOf := func(id string) []string {
		spec, ok := seedActionIndex()[id]
		if !ok {
			t.Fatalf("目录缺 %s", id)
		}
		return r.resolveTargets(seedResolvedAction{Spec: spec, Targets: spec.Targets})
	}
	if got := targetsOf("stk.create_pool"); len(got) != 2 || got[0] != "sp01" {
		t.Fatalf("create_pool targets: %v", got)
	}
	stake := targetsOf("stk.stake")
	if len(stake) != 3 || stake[0] != "sp01|test01" || stake[2] != "sp02|test01" {
		t.Fatalf("stake targets: %v", stake)
	}
	if got := targetsOf("stk.lifecycle"); len(got) != 2 {
		t.Fatalf("lifecycle targets: %v", got)
	}
}

// 目录不变量在含新动作时依旧成立(order 严格递增/前置存在且更早)。
func TestSeedCatalogStakingInvariants(t *testing.T) {
	last := -1
	seen := map[string]int{}
	for i, a := range seedActionCatalog() {
		if a.Order <= last {
			t.Fatalf("order 不递增: %s(%d) after %d", a.ID, a.Order, last)
		}
		last = a.Order
		seen[a.ID] = i
	}
	for _, a := range seedActionCatalog() {
		for _, req := range a.Requires {
			if _, ok := seen[req]; !ok || seen[req] >= seen[a.ID] {
				t.Fatalf("%s 的前置 %s 须存在且更早", a.ID, req)
			}
		}
	}
	if !strings.Contains(seedActionIndex()["stk.create_pool"].Label, "质押") {
		t.Fatal("stk.create_pool label 应含「质押」")
	}
}
