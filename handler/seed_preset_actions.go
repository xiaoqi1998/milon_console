// handler/seed_preset_actions.go
package handler

import "fmt"

// ==================== 预设 = 动作清单(2026-11-30) ====================
// preset 不再是 SeedConfig,而是一串动作配置。三套预设与旧模板等价
// (等价性由 seed_preset_actions_test.go 钉死),但表达模型单一:只有 actions。

// SeedActionPreset 一套动作预设(minimal/standard/full)。
type SeedActionPreset struct {
	Key         string              `json:"key"`
	Name        string              `json:"name"`
	Description string              `json:"description"`
	Actions     []SeedActionConfig `json:"actions"`
}

// SeedActionsForPreset 取预设的动作清单(副本)。
func SeedActionsForPreset(key string) ([]SeedActionConfig, error) {
	for _, p := range seedActionPresets() {
		if p.Key == key {
			out := make([]SeedActionConfig, len(p.Actions))
			copy(out, p.Actions)
			return out, nil
		}
	}
	return nil, fmt.Errorf("未知模板 %q(可选 minimal/standard/full)", key)
}

func seedActionPresets() []SeedActionPreset {
	// ---------- minimal:3 账号 · 1 代币 · 1 SFT,无 DID/凭证/多签/合规 ----------
	minimal := []SeedActionConfig{
		{ID: "acct.faucet", Enabled: true, Params: map[string]any{"count": 3}},
		{ID: "acct.balance_tiers", Enabled: true, Params: map[string]any{
			"tiers": []any{"one"},
		}},
		{ID: "tok.create", Enabled: true, Params: map[string]any{
			"count": 1, "decimals": []any{6},
		}},
		{ID: "tok.mint", Enabled: true},
		{ID: "sft.create", Enabled: true, Params: map[string]any{"count": 1}},
		{ID: "sft.slot", Enabled: true, Params: map[string]any{
			"slotsPerSft": 1, "tokensPerSlot": 3, "scenarios": []any{"transferable"},
		}},
	}

	// ---------- standard:8 账号 · 3 代币(1 合规) · 1 多签 · 2 SFT ----------
	standard := []SeedActionConfig{
		{ID: "acct.faucet", Enabled: true, Params: map[string]any{"count": 8}},
		{ID: "acct.did", Enabled: true},
		{ID: "acct.balance_tiers", Enabled: true, Params: map[string]any{
			"tiers": []any{"one"},
		}},
		{ID: "ms.create", Enabled: true, Params: map[string]any{
			"count": 1, "signers": 5, "threshold": 3,
		}},
		{ID: "ms.faucet", Enabled: true},
		{ID: "ms.did", Enabled: true},
		{ID: "tok.create", Enabled: true, Params: map[string]any{
			"count": 3, "decimals": []any{0, 6, 9},
		}},
		{ID: "tok.mint", Enabled: true},
		{ID: "tok.freeze_demo", Enabled: true},
		{ID: "vc.issue", Enabled: true},
		{ID: "cmp.credential_id", Enabled: true},
		{ID: "cmp.create_token", Enabled: true, Params: map[string]any{"count": 1}},
		{ID: "cmp.set_mode", Enabled: true},
		{ID: "cmp.add_requirement", Enabled: true},
		{ID: "cmp.mint_to_minter", Enabled: true},
		{ID: "cmp.accept_transfer", Enabled: true},
		{ID: "cmp.reject_uncertified", Enabled: true},
		{ID: "cmp.verify_config", Enabled: true},
		{ID: "sft.create", Enabled: true, Params: map[string]any{"count": 2}},
		{ID: "sft.slot", Enabled: true, Params: map[string]any{
			"slotsPerSft": 2, "tokensPerSlot": 3,
			"scenarios": []any{"transferable", "frozen", "merge", "burn", "reject_transfer"},
		}},
		{ID: "sft.post_burn", Enabled: true},
		{ID: "sft.post_transfer", Enabled: true},
		{ID: "sft.post_reject_transfer", Enabled: true},
		{ID: "sft.post_freeze", Enabled: true},
		{ID: "sft.post_merge", Enabled: true},
		{ID: "tx.mil_transfer", Enabled: true},
		{ID: "tx.batch_transfer", Enabled: true},
		{ID: "tx.expect_fail", Enabled: true},
	}

	// ---------- full:12 账号 · 10 代币(2 合规) · 2 多签 · 3 SFT ----------
	full := []SeedActionConfig{
		{ID: "acct.faucet", Enabled: true, Params: map[string]any{"count": 12}},
		{ID: "acct.did", Enabled: true},
		{ID: "acct.balance_tiers", Enabled: true, Params: map[string]any{
			"tiers": []any{"hundred", "thousand", "ten_k"},
		}},
		{ID: "ms.create", Enabled: true, Params: map[string]any{
			"count": 2, "signers": 5, "threshold": 3,
		}},
		{ID: "ms.faucet", Enabled: true},
		{ID: "ms.did", Enabled: true},
		{ID: "tok.create", Enabled: true, Params: map[string]any{
			"count": 10, "decimals": []any{0, 1, 2, 3, 4, 5, 6, 7, 8, 9},
		}},
		{ID: "tok.mint", Enabled: true},
		{ID: "tok.freeze_demo", Enabled: true},
		{ID: "vc.issue", Enabled: true},
		{ID: "cmp.credential_id", Enabled: true},
		{ID: "cmp.create_token", Enabled: true, Params: map[string]any{"count": 2}},
		{ID: "cmp.set_mode", Enabled: true},
		{ID: "cmp.add_requirement", Enabled: true},
		{ID: "cmp.mint_to_minter", Enabled: true},
		{ID: "cmp.accept_transfer", Enabled: true},
		{ID: "cmp.reject_uncertified", Enabled: true},
		{ID: "cmp.verify_config", Enabled: true},
		{ID: "sft.create", Enabled: true, Params: map[string]any{"count": 3}},
		{ID: "sft.slot", Enabled: true, Params: map[string]any{
			"slotsPerSft": 2, "tokensPerSlot": 3,
			"scenarios": []any{"transferable", "frozen", "merge", "burn", "reject_transfer"},
		}},
		{ID: "sft.post_burn", Enabled: true},
		{ID: "sft.post_transfer", Enabled: true},
		{ID: "sft.post_reject_transfer", Enabled: true},
		{ID: "sft.post_freeze", Enabled: true},
		{ID: "sft.post_merge", Enabled: true},
		{ID: "tx.mil_transfer", Enabled: true},
		{ID: "tx.batch_transfer", Enabled: true},
		{ID: "tx.expect_fail", Enabled: true},
	}

	return []SeedActionPreset{
		{Key: "minimal", Name: "极简", Description: "3 账号 · 1 代币 · 1 SFT —— 冒烟,分钟级", Actions: minimal},
		{Key: "standard", Name: "标准", Description: "8 账号 · 3 代币(含 1 合规) · 1 多签 · 2 SFT —— 日常开发", Actions: standard},
		{Key: "full", Name: "全量", Description: "12 账号 · 10 代币全精度(含 2 合规) · 2 多签 · 3 SFT —— 发布前回归", Actions: full},
	}
}
