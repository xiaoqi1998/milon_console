package handler

// ==================== 自付账户的余额预留(2026-12-08 实跑回归) ====================
// 实跑:合规链路(set_mode / add_requirement / mint_to_minter / accept / reject)
// 由合规代币 owner(CertifiedReceiver = names[0])付费,MIL 互转与批量转账由出资方
// 付费,SFT 后置由持有人自付。归集只按 keepPerAccount 留钱,没考虑这些账户
// 后面还要自付 → test01 被收成 1,380 / 28,后段 11 条 513。

// seedSelfPayGasPerTx 单笔自付交易的 gas 上界。
// 实测最贵的自付动作是 DID 创建约 9.6k,留 2.5 倍余量。
const seedSelfPayGasPerTx = uint64(25_000)

// seedTxDemoPayerReserve 交易演示出资方的预留:足够大以阻止归集。
// tx.mil_transfer / tx.batch_transfer 是**演示动作**,作用就是把钱转出去;
// 归集把出资方的钱收走(只留 keepPerAccount 作 gas),演示就没余额可转
// (2026-12-08 实跑:test01 余额只剩 303,批量转账报 513)。
const seedTxDemoPayerReserve = uint64(1_000_000_000)

// seedIsTxDemoPayer 该账户是否是交易演示的出资方(互转 / 批量转账)。
func seedIsTxDemoPayer(plan SeedPlan, name string) bool {
	for _, tr := range plan.Txs.MilTransfers {
		if tr.From == name {
			return true
		}
	}
	return plan.Txs.BatchFrom == name
}

// seedSelfPayReserve 账户后续自付操作需要的 MIL 预留(向上取整到 10 万)。
// 交易演示出资方直接给极大预留 → 归集跳过它。
func seedSelfPayReserve(plan SeedPlan, name string) uint64 {
	// 交易演示出资方:钱要留着演示转账,不参与归集
	if seedIsTxDemoPayer(plan, name) {
		return seedTxDemoPayerReserve
	}

	need := uint64(0)

	// 合规链路:owner / minter / victim 各自要签若干笔
	for _, c := range plan.Compliance {
		if c.CertifiedReceiver == name || c.MinterUser == name || c.UncertifiedVictim == name {
			need += 6 * seedSelfPayGasPerTx
		}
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
