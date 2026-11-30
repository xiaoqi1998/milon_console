// handler/seed_templates_test.go
package handler

import "testing"

// 旧 seed_templates.go(SeedConfig 版模板 + 深合并)已随 2026-11-30 重构删除。
// 预设现在是动作清单,等价性由 seed_preset_actions_test.go 覆盖;
// 这里保留矩阵断言,确认三套预设的规模仍然正确。

func TestSeedPresets_ThreeValid(t *testing.T) {
	tpl := seedActionPresets()
	if len(tpl) != 3 {
		t.Fatalf("须三个预设, got %d", len(tpl))
	}
	keys := map[string]bool{}
	idx := seedActionIndex()
	for _, p := range tpl {
		keys[p.Key] = true
		for _, a := range p.Actions {
			if _, ok := idx[a.ID]; !ok {
				t.Errorf("预设 %s 含未知动作 %s", p.Key, a.ID)
			}
		}
	}
	for _, want := range []string{"minimal", "standard", "full"} {
		if !keys[want] {
			t.Errorf("缺预设 %s", want)
		}
	}
}

func TestSeedPresets_Matrix(t *testing.T) {
	specOf := func(k string) seedPlanSpec {
		list, err := SeedActionsForPreset(k)
		if err != nil {
			t.Fatal(err)
		}
		resolved, errs := seedNormalizeActions(list, seedDefaultRunOptions())
		if len(errs) > 0 {
			t.Fatalf("预设 %s 归一失败: %v", k, errs)
		}
		return seedPlanSpecFromActions(resolved)
	}
	mini, full := specOf("minimal"), specOf("full")
	if mini.Accounts.Count != 3 || mini.Multisig.Count != 0 || mini.Accounts.VcCert {
		t.Errorf("minimal 矩阵不符: %+v", mini)
	}
	if mini.Tokens.Count != 1 || len(mini.Tokens.Decimals) != 1 || mini.Tokens.Decimals[0] != 6 {
		t.Errorf("minimal 代币矩阵不符: %+v", mini.Tokens)
	}
	if full.Accounts.Count != 12 || full.Multisig.Count != 2 || full.Tokens.Count != 10 ||
		full.Tokens.ComplianceCount != 2 || full.SFT.Count != 3 || !full.SFT.PostOps {
		t.Errorf("full 矩阵不符: %+v", full)
	}
	if len(full.Tokens.Decimals) != 10 {
		t.Error("full 须 0~9 全精度")
	}
}

func TestSeedActionsForPreset_Unknown(t *testing.T) {
	if _, err := SeedActionsForPreset("huge"); err == nil {
		t.Fatal("未知预设应报错")
	}
}
