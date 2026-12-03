package handler

import "testing"

// ==================== targets 支持具体实体 key ====================
// 背景:2026-12-03 前 Targets 只接受 targetKind 域名(sfts/vestings...),
// 无法表达「只给 set01 加 slot」。现支持混写:
//   targets:["sfts"]        → 全部 SFT(原行为)
//   targets:["set01"]       → 只 set01(按计划内实体 key 收窄)
//   targets:["set01","set02"] → 指定多个
// 具体 key 必须存在于计划,否则校验报错(归一阶段不知道计划,故在 plan 构建后校验)。

func TestSeedTargetKindOrEntityKey(t *testing.T) {
	// targetKind 域名必须被识别
	for _, k := range []string{"admin", "issuers", "users", "multisig",
		"tokens", "sfts", "vestings", "compliance", "credentials", "txs"} {
		if !seedIsTargetKind(k) {
			t.Fatalf("%q 应被识别为 targetKind", k)
		}
	}
	// 实体 key 不是 targetKind
	for _, k := range []string{"set01", "ST01", "vp01", "test01", "ms01"} {
		if seedIsTargetKind(k) {
			t.Fatalf("%q 不应被识别为 targetKind", k)
		}
	}
}

// TestSeedValidateTargetsAgainstPlan 具体 key 必须存在于计划。
func TestSeedValidateTargetsAgainstPlan(t *testing.T) {
	plan := SeedPlan{
		Sfts: []SeedSftSpec{{Key: "set01", Scenarios: []SeedScenario{{Key: "transferable"}}}},
		Tokens: []SeedTokenSpec{{Symbol: "ST01"}},
	}

	ok := []string{"sfts", "set01", "set01|transferable"}
	for _, tgt := range ok {
		if err := seedValidateTargetsAgainstPlan("sft.slot", []string{tgt}, plan); err != nil {
			t.Fatalf("%q 应合法: %v", tgt, err)
		}
	}

	bad := []string{"set99", "set01|nope", "NOPE"}
	for _, tgt := range bad {
		if err := seedValidateTargetsAgainstPlan("sft.slot", []string{tgt}, plan); err == nil {
			t.Fatalf("%q 应报错", tgt)
		}
	}
}

// TestSeedResolveTargets_NarrowedByEntityKey 指定 key 时只展开该实体。
func TestSeedResolveTargets_NarrowedByEntityKey(t *testing.T) {
	plan := SeedPlan{
		Sfts: []SeedSftSpec{
			{Key: "set01", Scenarios: []SeedScenario{{Key: "transferable"}}},
			{Key: "set02", Scenarios: []SeedScenario{{Key: "frozen"}}},
		},
	}
	r := &seedRunner{plan: plan}
	spec := seedActionCatalogEntry(t, "sft.slot")

	// 全量:两个集合的场景都展开
	all := r.resolveTargets(seedResolvedAction{Spec: spec, Targets: []string{"sfts"}})
	if len(all) != 2 {
		t.Fatalf("全量应 2 个场景, got %v", all)
	}

	// 收窄到 set01
	one := r.resolveTargets(seedResolvedAction{Spec: spec, Targets: []string{"set01"}})
	if len(one) != 1 || one[0] != "set01|transferable" {
		t.Fatalf("收窄应只剩 set01|transferable, got %v", one)
	}

	// 指定场景级 key
	sc := r.resolveTargets(seedResolvedAction{Spec: spec, Targets: []string{"set02|frozen"}})
	if len(sc) != 1 || sc[0] != "set02|frozen" {
		t.Fatalf("场景级收窄失败, got %v", sc)
	}
}

// TestSeedResolveTargets_MixedKindAndKey kind 与具体 key 混写时取并集去重。
func TestSeedResolveTargets_MixedKindAndKey(t *testing.T) {
	plan := SeedPlan{
		Sfts: []SeedSftSpec{
			{Key: "set01", Scenarios: []SeedScenario{{Key: "transferable"}}},
			{Key: "set02", Scenarios: []SeedScenario{{Key: "frozen"}}},
		},
	}
	r := &seedRunner{plan: plan}
	spec := seedActionCatalogEntry(t, "sft.slot")

	got := r.resolveTargets(seedResolvedAction{
		Spec: spec, Targets: []string{"sfts", "set01"},
	})
	if len(got) != 2 {
		t.Fatalf("混写应去重后 2 个, got %v", got)
	}
}

// seedActionCatalogEntry 从目录取指定动作(测试辅助)。
func seedActionCatalogEntry(t *testing.T, id string) SeedActionSpec {
	t.Helper()
	for _, s := range seedActionCatalog() {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("目录缺动作 %s", id)
	return SeedActionSpec{}
}
