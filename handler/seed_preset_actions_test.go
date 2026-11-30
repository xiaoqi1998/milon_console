// handler/seed_preset_actions_test.go
package handler

import "testing"

// ==================== 预设 = 动作清单 ====================
// preset 不再是一份 SeedConfig,而是一串动作配置。新预设必须与旧模板
// (minimal/standard/full)造出相同的计划规模,否则老用户升级后数据悄悄变了。

// TestSeedPresetActions_EquivalentToLegacyConfig 三套预设的派生规格 =
// 旧 SeedTemplates 里的 config,逐字段相等。
func TestSeedPresetActions_EquivalentToLegacyConfig(t *testing.T) {
	for _, key := range []string{"minimal", "standard", "full"} {
		t.Run(key, func(t *testing.T) {
			old, ok := seedLegacyPresetConfig(key)
			if !ok {
				t.Fatalf("取旧模板固件失败: %s", key)
			}
			acts, err := SeedActionsForPreset(key)
			if err != nil {
				t.Fatalf("取新预设失败: %v", err)
			}
			resolved, errs := seedNormalizeActions(acts, seedDefaultRunOptions())
			if len(errs) > 0 {
				t.Fatalf("预设归一失败: %v", errs)
			}
			got := seedPlanSpecFromActions(resolved)

			if got.Accounts.Count != old.Accounts.Count {
				t.Errorf("accounts.count: 新 %d ≠ 旧 %d", got.Accounts.Count, old.Accounts.Count)
			}
			if got.Multisig.Count != old.Multisig.Count {
				t.Errorf("multisig.count: 新 %d ≠ 旧 %d", got.Multisig.Count, old.Multisig.Count)
			}
			// Count=0 时 Signers/Threshold 不参与计划(旧模板里留着无意义的默认值)
			if old.Multisig.Count > 0 && (got.Multisig.Signers != old.Multisig.Signers ||
				got.Multisig.Threshold != old.Multisig.Threshold) {
				t.Errorf("multisig: 新 %+v ≠ 旧 %+v", got.Multisig, old.Multisig)
			}
			if got.Tokens.Count != old.Tokens.Count ||
				got.Tokens.ComplianceCount != old.Tokens.ComplianceCount ||
				got.Tokens.FreezeDemo != old.Tokens.FreezeDemo {
				t.Errorf("tokens: 新 %+v ≠ 旧 %+v", got.Tokens, old.Tokens)
			}
			if got.SFT.Count != old.SFT.Count ||
				got.SFT.SlotsPerSft != old.SFT.SlotsPerSft ||
				got.SFT.TokensPerSlot != old.SFT.TokensPerSlot ||
				got.SFT.PostOps != old.SFT.PostOps {
				t.Errorf("sft: 新 %+v ≠ 旧 %+v", got.SFT, old.SFT)
			}
			if got.Vesting.Plans != old.Vesting.Plans ||
				got.Vesting.Claim != old.Vesting.Claim {
				t.Errorf("vesting: 新 %+v ≠ 旧 %+v", got.Vesting, old.Vesting)
			}
			if got.Accounts.VcCert != old.Accounts.VcCert {
				t.Errorf("vcCert: 新 %v ≠ 旧 %v", got.Accounts.VcCert, old.Accounts.VcCert)
			}
		})
	}
}

// TestSeedPresetActions_AllKnownIDs 预设里出现的动作 id 必须在目录中存在。
func TestSeedPresetActions_AllKnownIDs(t *testing.T) {
	idx := seedActionIndex()
	for _, key := range []string{"minimal", "standard", "full"} {
		acts, err := SeedActionsForPreset(key)
		if err != nil {
			t.Fatalf("预设 %s: %v", key, err)
		}
		for _, a := range acts {
			if _, ok := idx[a.ID]; !ok {
				t.Errorf("预设 %s 含未知动作 %s", key, a.ID)
			}
		}
	}
}
