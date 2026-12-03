// handler/seed_plan_test.go
package handler

import "testing"

// 旧 scale 包装(BuildSeedPlan)已随 2026-11-30 重构删除。
// 这里改为直接走预设动作 → 计划,确认两套预设都能出完整计划。

func TestBuildSeedPlanFromPresetSmoke(t *testing.T) {
	for _, key := range []string{"full", "minimal"} {
		list, err := SeedActionsForPreset(key)
		if err != nil {
			t.Fatalf("preset=%s: %v", key, err)
		}
		ap, errs := seedResolveActions(list, seedDefaultRunOptions(), "test-phrase")
		if len(errs) > 0 {
			t.Fatalf("preset=%s 归一失败: %v", key, errs)
		}
		p, err := BuildSeedPlanFromActions(SeedDefaultPhrase, ap.Actions)
		if err != nil {
			t.Fatalf("preset=%s: %v", key, err)
		}
		if len(p.Users) == 0 || p.Admin.Name != "admin" {
			t.Fatalf("preset=%s 计划不完整", key)
		}
	}
}
