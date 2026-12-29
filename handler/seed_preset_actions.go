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

	// ---------- standard:8 账号 · 3 代币(1 合规) · 1 多签 · 2 SFT×5 槽 ----------
	standard := []SeedActionConfig{
		{ID: "acct.faucet", Enabled: true, Params: map[string]any{"count": 8}},
		{ID: "acct.did", Enabled: true},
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
		// slotsPerSft 2 → 5:五种场景各有一个槽(原先只有 2 种场景能成为槽位)
		{ID: "sft.slot", Enabled: true, Params: map[string]any{
			"slotsPerSft": 5, "tokensPerSlot": 3,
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

	// ---------- full:规模优先·大量 —— 100 账号 / 20 代币(2 合规) / 5 多签 /
	// 10 SFT×10 槽×20 张(2000 张) / 1 托管计划,目录动作全开 ----------
	full := []SeedActionConfig{
		{ID: "acct.faucet", Enabled: true, Params: map[string]any{"count": 100}},
		{ID: "acct.did", Enabled: true},
		{ID: "acct.consolidate", Enabled: true, Params: map[string]any{
			"keepPerAccount": 30000, "maxAccounts": 100, "safetyPercent": 130,
		}},
		{ID: "ms.create", Enabled: true, Params: map[string]any{
			"count": 5, "signers": 5, "threshold": 3,
		}},
		{ID: "ms.faucet", Enabled: true},
		{ID: "ms.did", Enabled: true},
		{ID: "tok.create", Enabled: true, Params: map[string]any{
			"count": 20, "decimals": []any{0, 1, 2, 3, 4, 5, 6, 7, 8, 9},
		}},
		{ID: "tok.mint", Enabled: true},
		{ID: "tok.freeze_demo", Enabled: true},
		{ID: "sft.create", Enabled: true, Params: map[string]any{"count": 10}},
		{ID: "sft.slot", Enabled: true, Params: map[string]any{
			"slotsPerSft": 10, "tokensPerSlot": 20,
			"scenarios": []any{"transferable", "frozen", "merge", "burn", "reject_transfer"},
			"holderMode": "rotate",
		}},
		{ID: "sft.post_burn", Enabled: true},
		{ID: "sft.post_transfer", Enabled: true},
		{ID: "sft.post_reject_transfer", Enabled: true},
		{ID: "sft.post_freeze", Enabled: true},
		{ID: "sft.post_merge", Enabled: true},
		{ID: "vest.mint_escrow", Enabled: true},
		// 托管计划数降到 1:链端 CreateVesting 要求 creator 持有 370 万 MIL 固定门槛
		// (与 total 无关,2026-12-08 两轮实测:total 110 万与 10 万的 required 都是 370 万)。
		// 10 个计划需 3,700 万,而链上 100 个用户余额合计仅约 1,218 万、admin 单次只能
		// 领 1 MIL —— 不可达。1 个计划需 955 万,与归集实测可达的 914 万同量级
		// (设计文档「风险与对策」:不可达时规模下调并写入文档)。
		{ID: "vest.create", Enabled: true, Params: map[string]any{
			"plans": 1, "recipients": 3, "total": 100000, "initial": 20000,
		}},
		{ID: "vest.claim", Enabled: true},
		{ID: "vc.issue", Enabled: true, Params: map[string]any{"leaveUncertified": 1}},
		{ID: "vc.freeze", Enabled: true},
		{ID: "vc.revoke", Enabled: true},
		{ID: "cmp.credential_id", Enabled: true},
		{ID: "cmp.create_token", Enabled: true, Params: map[string]any{"count": 2}},
		{ID: "cmp.set_mode", Enabled: true},
		{ID: "cmp.add_requirement", Enabled: true},
		{ID: "cmp.mint_to_minter", Enabled: true},
		{ID: "cmp.accept_transfer", Enabled: true},
		{ID: "cmp.reject_uncertified", Enabled: true},
		{ID: "cmp.verify_config", Enabled: true},
		{ID: "tx.mil_transfer", Enabled: true},
		{ID: "tx.batch_transfer", Enabled: true},
		{ID: "tx.expect_fail", Enabled: true},
		// staking(2026-12-10 批1):TestSeedPresetActions_FullCoversEveryAction 要求
		// 目录每个动作都被 full 覆盖——每批自带启用条目(规模:pools 1 / stakers 2)
		{ID: "stk.create_pool", Enabled: true, Params: map[string]any{
			"pools": 1, "stakers": 2, "stakeAmount": 100, "rewardAmount": 1000,
		}},
		{ID: "stk.stake", Enabled: true},
		{ID: "stk.unstake", Enabled: true},
		{ID: "stk.rewards", Enabled: true},
		{ID: "stk.commission", Enabled: true},
		{ID: "stk.readback", Enabled: true},
		// lifecycle 收尾放最后:closeLast 会 Close+Sweep 名单最后一个池,先关后质押必炸
		{ID: "stk.lifecycle", Enabled: true},
		// token 补全(2026-12-10 批2):approve/burn/metadata/owner_transfer
		{ID: "tok.approve", Enabled: true},
		{ID: "tok.burn", Enabled: true},
		{ID: "tok.metadata", Enabled: true},
		{ID: "tok.owner_transfer", Enabled: true},
		{ID: "tok.compliance_admin", Enabled: true},
		{ID: "tok.hongbao_create", Enabled: true},
		{ID: "tok.hongbao_life", Enabled: true},
		{ID: "tok.readback_rest", Enabled: true},
		{ID: "tok.schedule_cancel", Enabled: true},
		{ID: "dex.market", Enabled: true},
		{ID: "commission.scheme", Enabled: true},
		// sftoken 补全(2026-12-10 批2)
		{ID: "sft.split", Enabled: true},
		{ID: "sft.approve", Enabled: true},
		{ID: "sft.attributes", Enabled: true},
		{ID: "sft.meta", Enabled: true},
		{ID: "sft.authority_transfer", Enabled: true},
		{ID: "sft.backfill", Enabled: true},
		{ID: "sft.readback_slot", Enabled: true},
		{ID: "sft.readback_rest", Enabled: true},
		// social 补全(2026-12-10 批2)
		{ID: "soc.follow", Enabled: true},
		{ID: "soc.sponsor", Enabled: true},
		{ID: "soc.profile", Enabled: true},
		{ID: "soc.source_app", Enabled: true},
		{ID: "soc.community", Enabled: true},
		{ID: "soc.community_admin", Enabled: true},
		{ID: "soc.hongbao", Enabled: true},
		{ID: "soc.request_join", Enabled: true},
		{ID: "soc.readback", Enabled: true},
		// identity 补全(2026-12-11 批3)
		{ID: "idn.keys", Enabled: true},
		{ID: "idn.services", Enabled: true},
		{ID: "idn.deactivate", Enabled: true},
		{ID: "idn.org_admin", Enabled: true},
		{ID: "idn.vc_admin", Enabled: true},
		{ID: "idn.readback_rest", Enabled: true},
		// account/validator/system 补全(2026-12-11 批3)
		{ID: "acct.ms_admin", Enabled: true},
		{ID: "acct.vote_init", Enabled: true},
		{ID: "acct.readback_rest", Enabled: true},
		{ID: "val.register", Enabled: true},
		{ID: "val.lifecycle", Enabled: true},
		{ID: "val.readback", Enabled: true},
		{ID: "sys.readback", Enabled: true},
		{ID: "sys.noop", Enabled: true},
	}

	return []SeedActionPreset{
		{Key: "minimal", Name: "极简", Description: "3 账号 · 1 代币 · 1 SFT —— 冒烟,分钟级", Actions: minimal},
		{Key: "standard", Name: "标准", Description: "8 账号 · 3 代币(含 1 合规) · 1 多签 · 2 SFT×5 槽 —— 日常开发", Actions: standard},
		{Key: "full", Name: "全量", Description: "100 账号 · 20 代币(含 2 合规) · 5 多签 · 10 SFT×10 槽×20 张(2000 张) · 1 托管计划 —— 新链全量,约 57 分钟", Actions: full},
	}
}
