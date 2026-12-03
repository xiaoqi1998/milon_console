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
	if covered != 2 {
		t.Fatalf("covered=%d, want 2 (CreateSft/CreateSlot)", covered)
	}
}

func TestSeedCoverageReport_UncoveredFirst(t *testing.T) {
	apps := []idlAppMeta{
		{Name: "sftoken", AppID: 5, Instructions: []idlInstructionMeta{
			{Name: "CreateSft", Kind: "entry"},
			{Name: "Split", Kind: "entry"},
		}},
	}
	got := seedCoverageReport(apps)
	methods := got.Apps[0].Methods
	if methods[0].Covered {
		t.Fatal("未覆盖方法须排在前面")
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
