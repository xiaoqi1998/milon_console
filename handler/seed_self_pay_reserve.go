package handler

// ==================== 自付账户的余额预留(2026-12-08 实跑回归) ====================
// 实跑:合规链路(set_mode / add_requirement / mint_to_minter / accept / reject)
// 由合规代币 owner(CertifiedReceiver = names[0])付费,MIL 互转与批量转账由出资方
// 付费,SFT 后置由持有人自付。归集只按 keepPerAccount 留钱,没考虑这些账户
// 后面还要自付 → test01 被收成 1,380 / 28,后段 11 条 513。

// seedSelfPayGasPerTx 单笔自付交易的 gas 上界。
// 实测最贵的自付动作是 DID 创建约 9.6k,留 2.5 倍余量。
const seedSelfPayGasPerTx = uint64(25_000)

// seedSelfPayReserve 账户后续自付操作需要的 MIL 预留(向上取整到 10 万)。
// 与该账户无关时不返回 0 之外的任何值 —— 避免过度保留导致归集收不到钱。
func seedSelfPayReserve(plan SeedPlan, name string) uint64 {
	need := uint64(0)

	// 合规链路:owner / minter / victim 各自要签若干笔
	for _, c := range plan.Compliance {
		if c.CertifiedReceiver == name || c.MinterUser == name || c.UncertifiedVictim == name {
			need += 6 * seedSelfPayGasPerTx
		}
	}
	// MIL 互转:出资方付费
	for _, tr := range plan.Txs.MilTransfers {
		if tr.From == name {
			need += seedSelfPayGasPerTx
		}
	}
	// 批量转账:出资方付费
	if plan.Txs.BatchFrom == name {
		need += seedSelfPayGasPerTx
	}
	// SFT 后置:持有人自付
	for _, s := range plan.Sfts {
		for _, sc := range s.Scenarios {
			for _, op := range sc.PostOps {
				if op.By == name {
					need += seedSelfPayGasPerTx
				}
			}
		}
	}
	if need == 0 {
		return 0
	}
	const unit = uint64(100_000)
	return (need + unit - 1) / unit * unit
}
