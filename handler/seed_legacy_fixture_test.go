// handler/seed_legacy_fixture_test.go
package handler

// ==================== 旧模板固件(仅测试用) ====================
// 2026-11-30 重构把 SeedConfig 版模板(seed_templates.go)整体删除,预设改为
// 动作清单。为防「升级后悄悄造出不同规模的数据」,这里冻结一份旧模板快照,
// 由 seed_preset_actions_test.go 逐字段对照新预设派生结果。
// 这份固件只读、不参与生产代码;旧行为一旦改动即视为回归。

func seedLegacyPresetConfig(key string) (SeedConfig, bool) {
	base := SeedConfigDefaults()
	switch key {
	case "minimal":
		base.Accounts = SeedAccountsCfg{Count: 3, Curves: []string{"fndsa512"},
			Faucet: true, BalanceTiers: []string{"one"}, DID: false, VcCert: false}
		base.Multisig = SeedMultisigCfg{Count: 0, Signers: 5, Threshold: 3, Faucet: false, DID: false}
		base.Tokens = SeedTokensCfg{Count: 1, Decimals: []uint8{6}, ComplianceCount: 0, FreezeDemo: false}
		base.SFT = SeedSftCfg{Count: 1, SlotsPerSft: 1, TokensPerSlot: 3,
			Scenarios: []string{"transferable"}, PostOps: false}
		return base, true
	case "standard":
		return base, true
	case "full":
		base.Accounts = SeedAccountsCfg{Count: 12, Curves: []string{"fndsa512"},
			Faucet: true, BalanceTiers: []string{"hundred", "thousand", "ten_k"}, DID: true, VcCert: true}
		base.Multisig = SeedMultisigCfg{Count: 2, Signers: 5, Threshold: 3, Faucet: true, DID: true}
		base.Tokens = SeedTokensCfg{Count: 10, Decimals: []uint8{0, 1, 2, 3, 4, 5, 6, 7, 8, 9},
			ComplianceCount: 2, FreezeDemo: true}
		base.SFT = SeedSftCfg{Count: 3, SlotsPerSft: 2, TokensPerSlot: 3,
			Scenarios: []string{"transferable", "frozen", "merge", "burn", "reject_transfer"}, PostOps: true}
		return base, true
	}
	return SeedConfig{}, false
}
