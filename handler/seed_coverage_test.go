package handler

import (
	"testing"
)

func TestSeedCoverageMap_KeysExistInCatalog(t *testing.T) {
	catalog := map[string]bool{}
	for _, s := range seedActionCatalog() {
		catalog[s.ID] = true
	}
	for action := range seedCoverageMap {
		if !catalog[action] {
			t.Fatalf("映射表引用了不存在的动作: %s", action)
		}
	}
}

func TestSeedCoverageMap_MethodFormat(t *testing.T) {
	for action, methods := range seedCoverageMap {
		for _, m := range methods {
			parts := splitMethodRef(m)
			if parts[0] == "" || parts[1] == "" {
				t.Fatalf("%s 的方法引用格式错误: %q", action, m)
			}
		}
	}
}

func TestSeedCoverageReport_Counts(t *testing.T) {
	apps := []idlAppMeta{
		{Name: "sftoken", AppID: 5, Instructions: []idlInstructionMeta{
			{Name: "CreateSft", Kind: "entry"},
			{Name: "CreateSlot", Kind: "entry"},
			{Name: "Split", Kind: "entry"},
		}},
	}
	got := seedCoverageReport(apps)
	if got.Total != 3 {
		t.Fatalf("total=%d", got.Total)
	}
	covered := 0
	for _, a := range got.Apps {
		for _, m := range a.Methods {
			if m.Covered {
				covered++
			}
		}
	}
	// 批2 起 sft.split 也覆盖 Split,三个都 covered
	if covered != 3 {
		t.Fatalf("covered=%d, want 3 (CreateSft/CreateSlot/Split)", covered)
	}
}

// TestSeedCoverageReport_UncoveredFirst 排序优先级(验收 7.1):
// pending(未覆盖且无归因)> 已归因 blocker > 已覆盖。
func TestSeedCoverageReport_UncoveredFirst(t *testing.T) {
	apps := []idlAppMeta{
		{Name: "sftoken", AppID: 5, Instructions: []idlInstructionMeta{
			{Name: "CreateSft", Kind: "entry"},              // covered(sft.create)
			{Name: "BackfillTotalBalance", Kind: "entry"},   // blocker=no_signer_accepted
			{Name: "SomeFutureMethod", Kind: "entry"},       // pending(无归因)
		}},
	}
	got := seedCoverageReport(apps)
	methods := got.Apps[0].Methods
	if methods[0].Name != "SomeFutureMethod" {
		t.Fatalf("pending 方法须排最前, got %s", methods[0].Name)
	}
	if methods[1].Blocker == "" {
		t.Fatalf("第二位应是已归因 blocker, got %s", methods[1].Name)
	}
	if !methods[2].Covered {
		t.Fatalf("末位应是已覆盖, got %s", methods[2].Name)
	}
	if got.Pending != 1 {
		t.Fatalf("pending=%d, want 1", got.Pending)
	}
	if got.Blocked != 1 {
		t.Fatalf("blocked=%d, want 1", got.Blocked)
	}
}

func TestSeedCoverageReport_AppsSortedByID(t *testing.T) {
	apps := []idlAppMeta{
		{Name: "z", AppID: 9, Instructions: []idlInstructionMeta{{Name: "X", Kind: "entry"}}},
		{Name: "a", AppID: 1, Instructions: []idlInstructionMeta{{Name: "Y", Kind: "entry"}}},
	}
	got := seedCoverageReport(apps)
	if got.Apps[0].App != "a" {
		t.Fatalf("app 须按 appId 升序, got %s", got.Apps[0].App)
	}
}
