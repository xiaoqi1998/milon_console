// handler/seed_preset_actions_test.go
package handler

import "testing"

// ==================== 预设 = 动作清单 ====================
// 2026-12-08 起 full 重定义为「全覆盖 + 大量」(D1),standard 只修场景覆盖
// (slotsPerSft 2 → 5,让五种场景各有一个槽),minimal 不变。
// minimal 仍与旧模板固件逐字段等价;standard/full 改为钉死**新**规格快照。

func seedPresetSpec(t *testing.T, key string) seedPlanSpec {
	t.Helper()
	acts, err := SeedActionsForPreset(key)
	if err != nil {
		t.Fatalf("取预设 %s 失败: %v", key, err)
	}
	resolved, errs := seedNormalizeActions(acts, seedDefaultRunOptions())
	if len(errs) > 0 {
		t.Fatalf("预设 %s 归一失败: %v", key, errs)
	}
	return seedPlanSpecFromActions(resolved)
}

// TestSeedPresetActions_MinimalEquivalentToLegacy minimal 不得变(冒烟基线)。
func TestSeedPresetActions_MinimalEquivalentToLegacy(t *testing.T) {
	old, ok := seedLegacyPresetConfig("minimal")
	if !ok {
		t.Fatal("取旧模板固件失败: minimal")
	}
	got := seedPresetSpec(t, "minimal")
	if got.Accounts.Count != old.Accounts.Count {
		t.Errorf("accounts.count: 新 %d ≠ 旧 %d", got.Accounts.Count, old.Accounts.Count)
	}
	if got.Tokens.Count != old.Tokens.Count || got.SFT.Count != old.SFT.Count ||
		got.SFT.SlotsPerSft != old.SFT.SlotsPerSft || got.SFT.TokensPerSlot != old.SFT.TokensPerSlot {
		t.Errorf("minimal 规模变了: %+v / %+v", got.Tokens, got.SFT)
	}
	if got.Accounts.VcCert != old.Accounts.VcCert || got.Multisig.Count != old.Multisig.Count {
		t.Errorf("minimal 凭证/多签变了: %+v / %+v", got.Accounts, got.Multisig)
	}
}

// TestSeedPresetActions_StandardSpec standard:规模不变,槽数 2 → 5,退出余额档位。
func TestSeedPresetActions_StandardSpec(t *testing.T) {
	got := seedPresetSpec(t, "standard")
	if got.Accounts.Count != 8 || got.Multisig.Count != 1 {
		t.Errorf("standard 账号/多签规模变了: %+v / %+v", got.Accounts, got.Multisig)
	}
	if got.Tokens.Count != 3 || got.Tokens.ComplianceCount != 1 {
		t.Errorf("standard 代币规模变了: %+v", got.Tokens)
	}
	if got.SFT.Count != 2 || got.SFT.SlotsPerSft != 5 || got.SFT.TokensPerSlot != 3 {
		t.Errorf("standard SFT 应为 2 套 × 5 槽 × 3 张: %+v", got.SFT)
	}
	if got.Vesting.Plans != 0 {
		t.Errorf("standard 不应含托管计划: %+v", got.Vesting)
	}
	acts, _ := SeedActionsForPreset("standard")
	for _, a := range acts {
		if a.ID == "acct.balance_tiers" {
			t.Error("standard 不应再含 acct.balance_tiers(D8:档位在 devNet 水龙头经济下不可达)")
		}
	}
}

// TestSeedPresetActions_FullSpec full:规模优先·大量。
func TestSeedPresetActions_FullSpec(t *testing.T) {
	got := seedPresetSpec(t, "full")
	if got.Accounts.Count != 100 {
		t.Errorf("full 账号数 %d, want 100", got.Accounts.Count)
	}
	if got.Multisig.Count != 5 || got.Multisig.Signers != 5 || got.Multisig.Threshold != 3 {
		t.Errorf("full 多签应为 5 组 3-of-5: %+v", got.Multisig)
	}
	if got.Tokens.Count != 20 || got.Tokens.ComplianceCount != 2 {
		t.Errorf("full 代币应为 20(含 2 合规): %+v", got.Tokens)
	}
	if len(got.Tokens.Decimals) != 10 {
		t.Errorf("full 须 0~9 全精度, got %v", got.Tokens.Decimals)
	}
	if got.SFT.Count != 10 || got.SFT.SlotsPerSft != 10 || got.SFT.TokensPerSlot != 20 {
		t.Errorf("full SFT 应为 10 套 × 10 槽 × 20 张(2000 张): %+v", got.SFT)
	}
	if got.SFT.HolderMode != "rotate" {
		t.Errorf("full 持有人应为 rotate: %q", got.SFT.HolderMode)
	}
	// 托管:链端 CreateVesting 要求 creator 持有 370 万 MIL 固定门槛(与 total 无关),
	// devNet 上 admin 可用约 900 万,故 full 只保留 1 个计划(见 seed_full_affordable_test.go)
	if got.Vesting.Plans != 1 || got.Vesting.Recipients != 3 || !got.Vesting.Claim {
		t.Errorf("full 托管应为 1 计划 × 3 人 + 领取: %+v", got.Vesting)
	}
	if got.Accounts.LeaveUncertified != 1 {
		t.Errorf("full 应留 1 个无证用户: %d", got.Accounts.LeaveUncertified)
	}
}

// TestSeedPresetActions_FullCoversEveryAction full 须开满目录里的每个动作
// (含由 requires 自动补出的前置,如 ms.pq_owner / ms.faucet / ms.did)。
// 例外:acct.balance_tiers —— D8 明确规定它退出预设(档位在 devNet 水龙头
// 经济下不可达),动作本身保留在目录里供自定义配置使用。
func TestSeedPresetActions_FullCoversEveryAction(t *testing.T) {
	acts, err := SeedActionsForPreset("full")
	if err != nil {
		t.Fatal(err)
	}
	resolved, errs := seedNormalizeActions(acts, seedDefaultRunOptions())
	if len(errs) > 0 {
		t.Fatalf("归一失败: %v", errs)
	}
	on := map[string]bool{}
	for _, a := range resolved {
		on[a.Spec.ID] = true
	}
	exempt := map[string]bool{"acct.balance_tiers": true} // D8
	for _, spec := range SeedActionCatalog() {
		if exempt[spec.ID] {
			continue
		}
		if !on[spec.ID] {
			t.Errorf("full 未启用动作 %s", spec.ID)
		}
	}
	// 反向:full 归一后也不得多出目录之外的动作
	idx := seedActionIndex()
	for id := range on {
		if _, ok := idx[id]; !ok {
			t.Errorf("full 含目录外动作 %s", id)
		}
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

// TestSeedPresetActions_Descriptions 描述文案须与实际规模一致(页面直接展示)。
func TestSeedPresetActions_Descriptions(t *testing.T) {
	for _, p := range seedActionPresets() {
		if p.Description == "" {
			t.Errorf("预设 %s 缺描述", p.Key)
		}
		if p.Key == "full" && !containsFold(p.Description, "2000") {
			t.Errorf("full 描述须点明 2000 张: %q", p.Description)
		}
	}
}
