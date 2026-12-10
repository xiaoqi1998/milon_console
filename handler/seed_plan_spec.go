// handler/seed_plan_spec.go
package handler

// ==================== 动作清单 → 计划规格(唯一派生路径) ====================
// 2026-11-30 重构:SeedConfig 不再是对外入参,而是由已解析动作清单**派生**的内部
// 规格。方向单一(actions → spec → plan),不再有反向回写,「预览数字」与
// 「实际执行」由此不可能脱钩。
//
// 派生规则一律遵循 enabled ⇒ true / disabled ⇒ false 的双向语义:
// 旧实现里 seedApplyPlanParams 只置 true(单向阀门),导致「动作没勾但计划里还有」。

// seedPlanSpecFromActions 从已解析动作清单派生计划规格。
// 未被任何动作声明的字段取零值(即"不造"),不再从模板继承。
func seedPlanSpecFromActions(actions []seedResolvedAction) seedPlanSpec {
	byID := map[string]seedResolvedAction{}
	for _, a := range actions {
		byID[a.Spec.ID] = a
	}
	get := func(id string) (seedParams, bool) {
		a, ok := byID[id]
		return a.Params, ok
	}

	var s seedPlanSpec

	// ---------- accounts ----------
	if p, ok := get("acct.faucet"); ok {
		s.Accounts.Count = int(p.Int("count", int64(seedDefaultAccountCount)))
		s.Accounts.Faucet = true
		s.Accounts.BalanceTiers = []string{"one"} // 领水即选档;档位由 balance_tiers 覆盖
	}
	if _, ok := byID["acct.did"]; ok {
		s.Accounts.DID = true
	}
	if p, ok := get("acct.balance_tiers"); ok {
		if tiers := p.StrList("tiers", nil); len(tiers) > 0 {
			s.Accounts.BalanceTiers = tiers
		}
	}
	if p, ok := get("vc.issue"); ok {
		s.Accounts.VcCert = true
		s.Accounts.LeaveUncertified = int(p.Int("leaveUncertified", 0))
	}
	s.Accounts.Curves = []string{"fndsa512"}

	// ---------- multisig ----------
	if p, ok := get("ms.create"); ok {
		s.Multisig.Count = int(p.Int("count", 1))
		s.Multisig.Signers = int(p.Int("signers", 5))
		s.Multisig.Threshold = int(p.Int("threshold", 3))
	}
	if _, ok := byID["ms.faucet"]; ok {
		s.Multisig.Faucet = true
	}
	if _, ok := byID["ms.did"]; ok {
		s.Multisig.DID = true
	}

	// ---------- tokens ----------
	if p, ok := get("tok.create"); ok {
		s.Tokens.Count = int(p.Int("count", 3))
		if ds := p.IntList("decimals", nil); len(ds) > 0 {
			out := make([]uint8, 0, len(ds))
			for _, d := range ds {
				if d >= 0 && d <= 9 {
					out = append(out, uint8(d))
				}
			}
			if len(out) > 0 {
				s.Tokens.Decimals = out
			}
		}
	}
	if _, ok := byID["tok.freeze_demo"]; ok {
		s.Tokens.FreezeDemo = true
	}
	if p, ok := get("cmp.create_token"); ok {
		s.Tokens.ComplianceCount = int(p.Int("count", 1))
		// 合规代币是从 tok.create 的 count 里划走前 N 个;只勾合规动作(单实体造
		// 合规代币)时 Tokens.Count 为 0 会校验失败,故至少抬到 ComplianceCount。
		if s.Tokens.Count < s.Tokens.ComplianceCount {
			s.Tokens.Count = s.Tokens.ComplianceCount
		}
		// 同理:count>0 时 decimals 不能为空,合规代币固定 6dp。
		if len(s.Tokens.Decimals) == 0 {
			s.Tokens.Decimals = []uint8{6}
		}
	}

	// ---------- sft ----------
	if p, ok := get("sft.create"); ok {
		s.SFT.Count = int(p.Int("count", 2))
		// 只勾 sft.create(单实体造一个集合)时没有 sft.slot 动作,
		// 但 SeedConfig 校验要求 slotsPerSft/tokensPerSlot ≥1 且 scenarios 非空。
		// 给最小合法值,使「单独造一个 SFT」能通过校验(槽位/代币由后续动作决定)。
		s.SFT.SlotsPerSft = 1
		s.SFT.TokensPerSlot = 1
		s.SFT.Scenarios = []string{"transferable"}
	}
	if p, ok := get("sft.slot"); ok {
		s.SFT.SlotsPerSft = int(p.Int("slotsPerSft", 2))
		s.SFT.TokensPerSlot = int(p.Int("tokensPerSlot", 3))
		if sc := p.StrList("scenarios", nil); len(sc) > 0 {
			s.SFT.Scenarios = sc
		}
		s.SFT.HolderMode = p.Str("holderMode", "rotate")
	}
	// 后置:任一 sft.post_* 启用即需要计划生成后置记录(双向:全关则为 false)
	for _, id := range seedSftPostActionIDs {
		if _, ok := byID[id]; ok {
			s.SFT.PostOps = true
			break
		}
	}

	// ---------- vesting ----------
	if p, ok := get("vest.create"); ok {
		s.Vesting.Plans = int(p.Int("plans", 0))
		s.Vesting.Recipients = int(p.Int("recipients", 2))
		s.Vesting.Random = p.Bool("random", false)
		s.Vesting.Names = p.StrList("names", nil)
		s.Vesting.Total = p.Uint("total", 1_000_000)
		s.Vesting.Initial = p.Uint("initial", 100_000)
		s.Vesting.CliffSeconds = p.Uint("cliffSeconds", 60)
		s.Vesting.PeriodSeconds = p.Uint("periodSeconds", 60)
		s.Vesting.Periods = p.Uint("periods", 10)
		s.Vesting.StartDelaySeconds = p.Uint("startDelaySeconds", 120)
	}
	if _, ok := byID["vest.claim"]; ok {
		s.Vesting.Claim = true
	}

	// ---------- staking ----------
	if p, ok := get("stk.create_pool"); ok {
		s.Staking.Pools = int(p.Int("pools", 1))
		s.Staking.StakeSymbol = p.Str("stakeToken", "")
		s.Staking.RewardSymbol = p.Str("rewardToken", "")
		s.Staking.Stakers = int(p.Int("stakers", 2))
		s.Staking.StakeAmount = p.Uint("stakeAmount", 100)
		s.Staking.RewardAmount = p.Uint("rewardAmount", 1000)
		s.Staking.StakeDelaySec = p.Uint("stakeDelaySec", 5)
		s.Staking.UnstakeDelaySec = p.Uint("unstakeDelaySec", 10)
		s.Staking.CommissionBps = p.Uint("commissionBps", 500)
	}

	// ---------- dex ----------
	if p, ok := get("dex.create_market"); ok {
		s.Dex.Markets = int(p.Int("markets", 1))
		s.Dex.BaseSymbol = p.Str("baseToken", "")
		s.Dex.QuoteSymbol = p.Str("quoteToken", "")
	}
	if p, ok := get("dex.amm"); ok {
		s.Dex.AmmBase = p.Uint("initBase", 1000)
		s.Dex.AmmQuote = p.Uint("initQuote", 1000)
	}
	if p, ok := get("dex.swap"); ok {
		s.Dex.SwapAmount = p.Uint("amount", 10)
		if dir := p.Str("direction", "base"); dir == "quote" {
			s.Dex.SwapIn = "quote"
		} else {
			s.Dex.SwapIn = "base"
		}
	}
	if p, ok := get("dex.orders"); ok {
		s.Dex.OrderLots = p.Uint("lots", 5)
		s.Dex.PriceTick = p.Uint("priceTick", 1)
	}

	// ---------- commission ----------
	if p, ok := get("col.create"); ok {
		s.Commission.Collections = int(p.Int("count", 1))
		s.Commission.AssetSymbol = p.Str("assetToken", "")
		s.Commission.CommissionBps = p.Uint("commissionBps", 500)
		s.Commission.PayAmount = p.Uint("payAmount", 50)
	}

	// ---------- funds ----------
	if p, ok := get("fnd.claim_reward"); ok {
		s.Funds.ClaimReward = true
		s.Funds.AssetSymbol = p.Str("assetToken", "")
	}

	s.SeedPhrase = SeedDefaultPhrase
	return NormalizeSeedPlanSpec(s)
}

// seedSftPostActionIDs 五个 SFT 后置动作(计划侧只看"是否需要后置记录")。
var seedSftPostActionIDs = []string{
	"sft.post_burn", "sft.post_transfer", "sft.post_reject_transfer",
	"sft.post_freeze", "sft.post_merge",
}

// seedDefaultAccountCount 账户数缺省值(动作未声明 count 时)。
const seedDefaultAccountCount = 8

// seedPlanSpec 是计划的内部规格类型(改名过渡:旧 SeedConfig 不再对外暴露,
// 仅作为 plan 构建的中间结构保留)。对外入参只有动作清单。
type seedPlanSpec = SeedConfig

func NormalizeSeedPlanSpec(c seedPlanSpec) seedPlanSpec { return NormalizeSeedConfig(c) }

// BuildSeedPlanFromActions 由已解析动作清单构建确定性计划(唯一对外入口)。
// 方向单一:actions → seedPlanSpec → SeedPlan,没有任何反向回写。
func BuildSeedPlanFromActions(seedPhrase string, actions []seedResolvedAction) (SeedPlan, error) {
	spec := seedPlanSpecFromActions(actions)
	if seedPhrase != "" {
		spec.SeedPhrase = seedPhrase
	}
	plan, err := BuildSeedPlanV2(spec)
	if err != nil {
		return SeedPlan{}, err
	}
	// 具体实体 key 的 targets 须在计划内存在(归一阶段拿不到计划,故在此校验)。
	for _, a := range actions {
		if err := seedValidateTargetsAgainstPlan(a.Spec.ID, a.Targets, plan); err != nil {
			return SeedPlan{}, err
		}
	}
	// 哈希口径必须与执行器命名空间一致(seedActionPlanHash):否则 status 回显的
	// configHash 与实际幂等键前缀不同源,前端按哈希查数据集会查不到。
	plan.ConfigHash = seedActionPlanHash(actions)
	plan.Config = nil // 计划不再回带内部规格,避免前端误以为那是可写入参
	return plan, nil
}
