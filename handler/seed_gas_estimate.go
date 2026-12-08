package handler

// ==================== gas / 耗时预估(纯函数,零 IO) ====================
// 常量来自 2026-12-08 devNet 逐笔回执实测(GasCharged)与 /api/simulate 模拟。
// 用途:① /plan 的 estimate 字段(预览与实跑同源);② acct.consolidate 算归集缺口。
// 链端规则漂移时改这里的常量即可,安全系数 1.3 兜住偏差。

const (
	seedGasTxBase         = uint64(4_000)  // 多指令打包的固定开销
	seedGasPerMintIx      = uint64(1_428)  // 打包里每条 Mint 指令的边际成本
	seedGasMilTransfer    = uint64(4_359)  // 单签 MIL 转账
	seedGasSftFreeze      = uint64(4_415)  // SFT / token 冻结
	seedGasCreateSlot     = uint64(4_606)  // SFT 建槽
	seedGasMintBatch      = uint64(4_399)  // token MintBatch(每多一个收款人 +85)
	seedGasMintBatchPerTo = uint64(85)
	seedGasSftMint        = uint64(5_307) // SFT 逐笔铸造
	seedGasDid            = uint64(9_593)
	seedGasTokenCreate    = uint64(9_891)  // 双签
	seedGasSftCreate      = uint64(10_038) // 双签
	seedGasVestingCreate  = uint64(5_000)  // 单签 CreateVesting(估)
	seedGasFaucet         = uint64(5_000)
)

// seedSftMaxIxPerTx 单笔打包的指令上限(链端单笔最多 62 条,留 2 条余量)。
const seedSftMaxIxPerTx = 60

// seedSftMintKnobs 读 sft.slot 的打包旋钮(batchMint 默认开,maxPerTx 默认 60)。
func seedSftMintKnobs(p seedParams) (bool, int) {
	per := int(p.Int("maxPerTx", seedSftMaxIxPerTx))
	if per < 1 {
		per = 1
	}
	if per > seedSftMaxIxPerTx {
		per = seedSftMaxIxPerTx
	}
	return p.Bool("batchMint", true), per
}

// seedSftMintPacks 把 n 张代币按 maxPerTx 切包,返回每包的 [起, 止) 下标。
func seedSftMintPacks(n, maxPerTx int) [][2]int {
	if n <= 0 {
		return nil
	}
	if maxPerTx < 1 {
		maxPerTx = 1
	}
	if maxPerTx > seedSftMaxIxPerTx {
		maxPerTx = seedSftMaxIxPerTx
	}
	out := [][2]int{}
	for i := 0; i < n; i += maxPerTx {
		end := i + maxPerTx
		if end > n {
			end = n
		}
		out = append(out, [2]int{i, end})
	}
	return out
}

// seedSftMintGas 一个槽的铸造 gas:打包 = 包数 × 4000 + 张数 × 1428;逐笔 = 张数 × 5307。
func seedSftMintGas(n int, batch bool, maxPerTx int) uint64 {
	if n <= 0 {
		return 0
	}
	if !batch {
		return uint64(n) * seedGasSftMint
	}
	packs := len(seedSftMintPacks(n, maxPerTx))
	return uint64(packs)*seedGasTxBase + uint64(n)*seedGasPerMintIx
}

// seedEstimateAdminGas 管理员(付 gas 的一方)在本轮的支出预估。
// 只算 admin 付钱的动作:代币创建/铸造/冻结、SFT 创建/建槽/铸造、后置冻结、
// 托管出资补铸与创建计划。DID / 领水 / VC 披露 / 多签注册 / 合规链路由当事人自付。
func seedEstimateAdminGas(ap seedActionPlan, plan SeedPlan) uint64 {
	byID := map[string]seedResolvedAction{}
	for _, a := range ap.Actions {
		byID[a.Spec.ID] = a
	}
	has := func(id string) bool { _, ok := byID[id]; return ok }

	var g uint64
	if has("tok.create") {
		g += uint64(len(plan.Tokens)) * seedGasTokenCreate
	}
	if has("tok.mint") {
		for _, tk := range plan.Tokens {
			g += seedGasMintBatch + uint64(len(tk.MintAmounts))*seedGasMintBatchPerTo
		}
	}
	if has("tok.freeze_demo") {
		for _, tk := range plan.Tokens {
			if tk.FreezeDemoUser != "" {
				g += seedGasSftFreeze
			}
		}
	}
	if has("sft.create") {
		g += uint64(len(plan.Sfts)) * seedGasSftCreate
	}
	if has("sft.slot") {
		batch, per := seedSftMintKnobs(byID["sft.slot"].Params)
		for _, s := range plan.Sfts {
			for _, sc := range s.Scenarios {
				g += seedGasCreateSlot + seedSftMintGas(len(sc.Dists), batch, per)
			}
		}
	}
	if has("sft.post_freeze") {
		for _, s := range plan.Sfts {
			for _, sc := range s.Scenarios {
				if seedScenarioHasPostOp(sc, "freeze") {
					g += seedGasSftFreeze
				}
			}
		}
	}
	if has("vest.mint_escrow") {
		g += uint64(len(plan.Vestings)) * seedGasMintBatch
	}
	if has("vest.create") {
		g += uint64(len(plan.Vestings)) * seedGasVestingCreate
	}
	return g
}

// seedVestingCreatorMinBalance 链端 CreateVesting 要求 creator 持有的 MIL 下限。
// 2026-12-08 实测两轮:total=110 万与 total=10 万的 required 都是 3,700,000
// —— 与参数无关,是固定门槛。故托管需求按「计划数 × 门槛」计,不按 Σtotal。
const seedVestingCreatorMinBalance = uint64(3_700_000)

// seedVestingEscrowNeed 托管出资需求:每个计划按链端固定门槛计。
// 回归:曾按 Σ recipients.total 算,漏算了这个门槛,导致归集补的缺口不对、
// 后段 vest.create 全部 513。
func seedVestingEscrowNeed(plan SeedPlan) uint64 {
	return uint64(len(plan.Vestings)) * seedVestingCreatorMinBalance
}

// seedEstimateAdminNeed admin 本轮需要的 MIL 总量 = gas 支出 + 托管出资本金。
// 归集按这个口径补缺口(不是纯 gas)。
func seedEstimateAdminNeed(ap seedActionPlan, plan SeedPlan) uint64 {
	need := seedEstimateAdminGas(ap, plan)
	if act, ok := seedActionByID(ap, "vest.create"); ok && act.Params.Int("plans", 0) > 0 {
		need += seedVestingEscrowNeed(plan)
	}
	return need
}

// seedActionByID 从已解析动作清单取一个动作。
func seedActionByID(ap seedActionPlan, id string) (seedResolvedAction, bool) {
	for _, a := range ap.Actions {
		if a.Spec.ID == id {
			return a, true
		}
	}
	return seedResolvedAction{}, false
}

// seedConsolidationPlan 归集方案:返回每个用户应转出的金额(与 balances 等长)。
//   - adminBal ≥ need → 全 0
//   - 单户可转出 = 余额 − keep − 自付预留 − 一笔转账的 gas
//   - reserves 与 balances 等长;nil = 无自付预留
//   - maxAccounts ≤ 0 表示不限户数
func seedConsolidationPlan(need, adminBal uint64, balances []uint64, keep uint64, maxAccounts int, reserves []uint64) []uint64 {
	out := make([]uint64, len(balances))
	if need <= adminBal {
		return out
	}
	gap := need - adminBal
	used := 0
	for i, bal := range balances {
		if gap == 0 {
			break
		}
		if maxAccounts > 0 && used >= maxAccounts {
			break
		}
		var reserve uint64
		if i < len(reserves) {
			reserve = reserves[i]
		}
		// 该户自己后面还要自付:留够 keep + reserve + gas,不够就跳过(不收成负数)
		if bal <= keep+reserve+seedGasMilTransfer {
			continue
		}
		give := bal - keep - reserve - seedGasMilTransfer
		if give > gap {
			give = gap
		}
		out[i] = give
		gap -= give
		used++
	}
	return out
}

// SeedRunEstimate 一轮播种的预估(预览与归集共用)。
type SeedRunEstimate struct {
	TxCount             int    `json:"txCount"`
	AdminGas            uint64 `json:"adminGas"`
	AdminGasSafe        uint64 `json:"adminGasSafe"`
	ConsolidateAccounts int    `json:"consolidateAccounts"`
	DurationSec         int    `json:"durationSec"`
	WaitSec             int    `json:"waitSec"`
}

// seedEstimateTxs 按**已启用动作**统计交易数(与实跑同源)。
// SeedEstimateTxs(plan) 只看计划、不看动作是否启用,关掉某动作后它仍会把
// 该动作的交易算进去——预览数字就会与实跑脱钩。这里逐项门控。
func seedEstimateTxs(ap seedActionPlan, plan SeedPlan) int {
	byID := map[string]seedResolvedAction{}
	for _, a := range ap.Actions {
		byID[a.Spec.ID] = a
	}
	has := func(id string) bool { _, ok := byID[id]; return ok }

	n := 0
	// accounts:admin + 用户 + 签发方领水;余额档补差;DID
	n += 1 + len(plan.Users) + len(plan.Issuers)
	if has("acct.balance_tiers") {
		n += len(plan.Users)
	}
	if has("acct.did") {
		n += 1 + len(plan.Users) + len(plan.Issuers)
	}
	// multisig
	for _, ms := range plan.Multisig {
		if ms.Faucet && has("ms.faucet") {
			n++
		}
		if has("ms.create") {
			n++
		}
		if ms.DID && has("ms.did") {
			n++
		}
	}
	// tokens
	if has("tok.create") {
		n += len(plan.Tokens)
	}
	if has("tok.mint") {
		n += len(plan.Tokens)
	}
	if has("tok.freeze_demo") {
		for _, tk := range plan.Tokens {
			if tk.FreezeDemoUser != "" {
				n++
			}
		}
	}
	// sft:create + 每槽 1 + 铸造(打包时按包计)+ 后置
	if has("sft.create") {
		n += len(plan.Sfts)
	}
	if slotAct, ok := byID["sft.slot"]; ok {
		batch, per := seedSftMintKnobs(slotAct.Params)
		for _, s := range plan.Sfts {
			for _, sc := range s.Scenarios {
				n++
				if batch {
					n += len(seedSftMintPacks(len(sc.Dists), per))
				} else {
					n += len(sc.Dists)
				}
			}
		}
	}
	for id, op := range seedSftPostOpOf {
		if !has(id) {
			continue
		}
		for _, s := range plan.Sfts {
			for _, sc := range s.Scenarios {
				for _, p := range sc.PostOps {
					if p.Op == op {
						n++
					}
				}
			}
		}
	}
	// vc
	if has("vc.issue") {
		for _, vi := range plan.VcIssuers {
			n += len(vi.Certifies)
		}
	}
	if has("vc.freeze") || has("vc.revoke") {
		n += len(plan.VcLifecycle)
	}
	// compliance:逐动作各一笔(按合规代币数)
	for _, id := range []string{
		"cmp.credential_id", "cmp.create_token", "cmp.set_mode", "cmp.add_requirement",
		"cmp.mint_to_minter", "cmp.accept_transfer", "cmp.reject_uncertified", "cmp.verify_config",
	} {
		if has(id) {
			n += len(plan.Compliance)
		}
	}
	// vesting
	if has("vest.mint_escrow") {
		n += len(plan.Vestings)
	}
	if has("vest.create") {
		n += len(plan.Vestings)
	}
	if has("vest.claim") {
		for _, v := range plan.Vestings {
			if v.Claim {
				n += len(v.Recipients)
			}
		}
	}
	// txs
	if has("tx.mil_transfer") {
		n += len(plan.Txs.MilTransfers)
	}
	if has("tx.batch_transfer") && plan.Txs.BatchFrom != "" {
		n++
	}
	if has("tx.expect_fail") {
		n += len(plan.Txs.Failures)
	}
	return n
}

// seedEstimateRun 由动作清单 + 计划推导预估。全部从计划自身与动作参数推导,
// 不读任何隐藏配置(否则预览数字与实跑脱钩)。
func seedEstimateRun(ap seedActionPlan, plan SeedPlan) SeedRunEstimate {
	byID := map[string]seedResolvedAction{}
	for _, a := range ap.Actions {
		byID[a.Spec.ID] = a
	}
	has := func(id string) bool { _, ok := byID[id]; return ok }

	tx := seedEstimateTxs(ap, plan)

	// admin 需求 = gas + 托管出资本金(后者是 2026-12-08 实跑漏算的大头)
	adminGas := seedEstimateAdminGas(ap, plan)
	adminNeed := seedEstimateAdminNeed(ap, plan)
	safety, keep, maxAccounts := int64(130), uint64(200_000), 20
	if act, ok := seedActionByID(ap, "acct.consolidate"); ok {
		safety = act.Params.Int("safetyPercent", 130)
		keep = act.Params.Uint("keepPerAccount", 200_000)
		maxAccounts = int(act.Params.Int("maxAccounts", 20))
	}
	// 安全系数只乘 gas(出资是确定金额,不需要余量)
	adminSafe := adminGas*uint64(safety)/100 + (adminNeed - adminGas)

	// 归集户数:假设管理员领到 1 MIL、每个用户领到 1 MIL 并已付 DID;
	// 自付预留同 actConsolidate 口径。
	balances := make([]uint64, len(plan.Users))
	reserves := make([]uint64, len(plan.Users))
	for i, u := range plan.Users {
		if seedMil > seedGasDid {
			balances[i] = seedMil - seedGasDid
		}
		reserves[i] = seedSelfPayReserve(plan, u.Name)
	}
	consolidate := 0
	for _, give := range seedConsolidationPlan(adminSafe, seedMil, balances, keep, maxAccounts, reserves) {
		if give > 0 {
			consolidate++
		}
	}

	// 耗时:领水 4.5s、DID 3.2s、其余交易 3s、发证每用户 8s、托管等待只计一次。
	people := 1 + len(plan.Users) + len(plan.Issuers)
	dur := float64(people) * (4.5 + 3.2)
	if tx > people*2 {
		dur += float64(tx-people*2) * 3
	}
	if has("vc.issue") {
		for _, vi := range plan.VcIssuers {
			dur += float64(len(vi.Certifies)) * 8
		}
	}
	wait := 0
	if has("vest.claim") && len(plan.Vestings) > 0 {
		maxWait := int(byID["vest.claim"].Params.Int("maxWaitSec", 240))
		if maxWait > 900 {
			maxWait = 900
		}
		for _, v := range plan.Vestings {
			// 可领时刻 = createdAt + (startDelay + cliff):保守取 startDelay 的两倍 + 每人 cliff 上界
			need := int(v.StartDelaySeconds)
			for _, rr := range v.Recipients {
				if int(rr.InitialPeriodSeconds) > need {
					need = int(rr.InitialPeriodSeconds)
				}
			}
			need += int(v.StartDelaySeconds)
			if need > maxWait {
				need = maxWait
			}
			if need > wait {
				wait = need
			}
		}
	}
	dur += float64(wait)

	return SeedRunEstimate{
		TxCount: tx, AdminGas: adminGas, AdminGasSafe: adminSafe,
		ConsolidateAccounts: consolidate, DurationSec: int(dur), WaitSec: wait,
	}
}

// seedEstimateAdminNeedSafe 与 actConsolidate 同口径的归集目标:
// gas × 安全系数 + 托管出资本金(出资是确定金额,不放大)。
func seedEstimateAdminNeedSafe(ap seedActionPlan, plan SeedPlan, safetyPercent int64) uint64 {
	gas := seedEstimateAdminGas(ap, plan)
	escrow := seedEstimateAdminNeed(ap, plan) - gas
	return gas*uint64(safetyPercent)/100 + escrow
}
