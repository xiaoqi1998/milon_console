package handler

import "testing"

// ==================== 槽位编号:同场景多槽不再被去重吞掉 ====================
// 回归(P12):槽位目标键是「集合|场景」,同场景第 2 个槽与第 1 个同键,
// resolveTargets 的 seen 去重把它吞了 → 目录声明 slotsPerSft ≤20 实际最多 5 槽。

func TestSeedSlotTarget_FirstWithoutSuffix(t *testing.T) {
	if got := seedSlotTarget("set01", SeedScenario{Key: "transferable", Index: 1}); got != "set01|transferable" {
		t.Fatalf("序号 1 不带 #, got %q", got)
	}
	if got := seedSlotTarget("set01", SeedScenario{Key: "transferable", Index: 0}); got != "set01|transferable" {
		t.Fatalf("旧数据 Index=0 按 1 处理, got %q", got)
	}
}

func TestSeedSlotTarget_SecondWithSuffix(t *testing.T) {
	if got := seedSlotTarget("set01", SeedScenario{Key: "transferable", Index: 2}); got != "set01|transferable#2" {
		t.Fatalf("序号 2 须带 #2, got %q", got)
	}
}

func TestSeedParseSlotScene(t *testing.T) {
	cases := []struct {
		in    string
		key   string
		index int
	}{
		{"transferable", "transferable", 1},
		{"transferable#2", "transferable", 2},
		{"transferable#10", "transferable", 10},
		{"transferable#0", "transferable#0", 0},
		{"transferable#x", "transferable#x", 0},
		{"#2", "#2", 0},
	}
	for _, c := range cases {
		k, i := seedParseSlotScene(c.in)
		if k != c.key || i != c.index {
			t.Errorf("seedParseSlotScene(%q)=(%q,%d), want (%q,%d)", c.in, k, i, c.key, c.index)
		}
	}
}

// 10 槽 5 场景 → 10 个互不相同的目标键(每场景 2 个)。
func TestSeedResolveTargets_TenSlotsDistinct(t *testing.T) {
	scenKeys := []string{"transferable", "frozen", "merge", "burn", "reject_transfer"}
	spec := SeedSftSpec{Key: "set01"}
	for k := 0; k < 10; k++ {
		spec.Scenarios = append(spec.Scenarios, SeedScenario{
			Key: scenKeys[k%5], Index: k/5 + 1,
		})
	}
	plan := SeedPlan{Sfts: []SeedSftSpec{spec}}
	r := &seedRunner{plan: plan}
	specAct := seedActionCatalogEntry(t, "sft.slot")
	got := r.resolveTargets(seedResolvedAction{Spec: specAct, Targets: []string{"sfts"}})
	if len(got) != 10 {
		t.Fatalf("10 槽须展开成 10 个目标, got %d: %v", len(got), got)
	}
	seen := map[string]bool{}
	for _, g := range got {
		if seen[g] {
			t.Fatalf("目标键重复: %s", g)
		}
		seen[g] = true
	}
	if !seen["set01|transferable"] || !seen["set01|transferable#2"] {
		t.Fatalf("缺序号 1 / 2 的键: %v", got)
	}
}

// 显式 key 两种粒度:不带 # = 该场景全部槽;带 #n = 只那一个槽。
func TestSeedMatchExplicitTargets_SlotGranularity(t *testing.T) {
	plan := SeedPlan{Sfts: []SeedSftSpec{{Key: "set01", Scenarios: []SeedScenario{
		{Key: "transferable", Index: 1},
		{Key: "transferable", Index: 2},
		{Key: "frozen", Index: 1},
	}}}}
	r := &seedRunner{plan: plan}
	spec := seedActionCatalogEntry(t, "sft.slot")

	all := r.matchExplicitTargets(spec, []string{"set01|transferable"})
	if len(all) != 2 || all[0] != "set01|transferable" || all[1] != "set01|transferable#2" {
		t.Fatalf("不带 # 应展开该场景全部槽, got %v", all)
	}
	one := r.matchExplicitTargets(spec, []string{"set01|transferable#2"})
	if len(one) != 1 || one[0] != "set01|transferable#2" {
		t.Fatalf("带 #2 应只指向那一个槽, got %v", one)
	}
}

// 后置操作归位(F5):五个 sft.post_* 的目标只落在「该场景 PostOps 含此操作」的槽上。
func TestSeedResolveTargets_PostOpsOnlyOnMatchingScenes(t *testing.T) {
	plan := SeedPlan{Sfts: []SeedSftSpec{{Key: "set01", Scenarios: []SeedScenario{
		{Key: "transferable", Index: 1, PostOps: []SeedPostOp{{Op: "transfer", By: "test01", To: "test02"}}},
		{Key: "burn", Index: 1, PostOps: []SeedPostOp{{Op: "burn", By: "test01", Index: -1}}},
		{Key: "frozen", Index: 1, PostOps: []SeedPostOp{{Op: "freeze", By: "test01"}}},
	}}}}
	r := &seedRunner{plan: plan}
	for id, want := range map[string][]string{
		"sft.post_burn":     {"set01|burn"},
		"sft.post_transfer": {"set01|transferable"},
		"sft.post_freeze":   {"set01|frozen"},
	} {
		spec := seedActionCatalogEntry(t, id)
		got := r.resolveTargets(seedResolvedAction{Spec: spec, Targets: []string{"sfts"}})
		if len(got) != len(want) || got[0] != want[0] {
			t.Errorf("%s 目标应只落 %v, got %v", id, want, got)
		}
	}
	// 计划里没有 reject_transfer / merge 后置 → 无目标
	for _, id := range []string{"sft.post_reject_transfer", "sft.post_merge"} {
		spec := seedActionCatalogEntry(t, id)
		if got := r.resolveTargets(seedResolvedAction{Spec: spec, Targets: []string{"sfts"}}); len(got) != 0 {
			t.Errorf("%s 无匹配后置应无目标, got %v", id, got)
		}
	}
}

// 实体 key 校验:场景段不带 # 匹配任意序号,带 #n 匹配精确序号。
func TestSeedEntityKeyInPlan_SlotIndex(t *testing.T) {
	plan := SeedPlan{Sfts: []SeedSftSpec{{Key: "set01", Scenarios: []SeedScenario{
		{Key: "transferable", Index: 1}, {Key: "transferable", Index: 2},
	}}}}
	for _, k := range []string{"set01", "set01|transferable", "set01|transferable#2"} {
		if !seedEntityKeyInPlan(k, plan) {
			t.Errorf("%q 应合法", k)
		}
	}
	for _, k := range []string{"set01|transferable#3", "set01|nope"} {
		if seedEntityKeyInPlan(k, plan) {
			t.Errorf("%q 应非法", k)
		}
	}
}

// 数据集实体视图:槽位条目拆 scenario / index,不再把 "transferable#2" 整串当场景名。
func TestDeriveSeedEntities_SlotIndexField(t *testing.T) {
	stages := map[string]any{
		"sft.create:set01": map[string]any{"address": "S1"},
		"sft.slot:set01|transferable#2": map[string]any{
			"slotId": float64(7), "transferable": true,
			"tokenIds": []any{float64(21), float64(22)},
		},
	}
	e := deriveSeedEntities(stages)
	if len(e.Sfts) != 1 {
		t.Fatalf("SFT 数 %d", len(e.Sfts))
	}
	slots, _ := e.Sfts[0]["slots"].([]map[string]any)
	if len(slots) != 1 {
		t.Fatalf("slot 数 %d", len(slots))
	}
	if slots[0]["scenario"] != "transferable" {
		t.Fatalf("scenario 应为 transferable, got %v", slots[0]["scenario"])
	}
	if slots[0]["index"] != 2 {
		t.Fatalf("index 应为 2, got %v", slots[0]["index"])
	}
}
