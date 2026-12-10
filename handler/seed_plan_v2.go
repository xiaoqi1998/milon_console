package handler

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"strings"
)

// ==================== 播种器 v2:计划生成(纯函数,零 IO) ====================
// 同 seedPhrase + config → 逐字段相同。地址在执行期由密钥派生,计划只含
// 规格矩阵 + 计数 + 预估交易数(规格 §4)。

type SeedSummary struct {
	Accounts         int      `json:"accounts"`
	Multisig         int      `json:"multisig"`
	Tokens           int      `json:"tokens"`
	TokensCompliance int      `json:"tokensCompliance"`
	SftSets          int      `json:"sftSets"`
	SftSlots         int      `json:"sftSlots"`
	SftTokens        int      `json:"sftTokens"`
	Vestings         int      `json:"vestings"`
	Stakings         int      `json:"stakings"`
	Dexes            int      `json:"dexes"`
	Collections      int      `json:"collections"`
	TxEstimate       int      `json:"txEstimate"`
	Warnings         []string `json:"warnings,omitempty"`
}

func seedMultisigName(i int) string { return fmt.Sprintf("ms%02d", i+1) }

// seedAttr 拼接造数用 attribute 字符串,约定:键=值,多个键用 & 连接。
// 裸标记(不含 '=')按 "标记=true" 补齐;空片段丢弃,便于调用方按需省略。
// 例:seedAttr("scenario=transferable", "multi-holder") → "scenario=transferable&multi-holder=true"
func seedAttr(parts ...string) string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if !strings.Contains(p, "=") {
			p += "=true"
		}
		out = append(out, p)
	}
	return strings.Join(out, "&")
}

// seedPrng splitmix64 确定性伪随机(跨版本稳定,不依赖 math/rand 全局实现)。
// 用于 vesting 随机构造:同 seedPhrase+config → 同随机序列。
type seedPrng struct{ s uint64 }

func newSeedPrng(seed string) *seedPrng {
	sum := sha256.Sum256([]byte(seed))
	return &seedPrng{s: binary.LittleEndian.Uint64(sum[:8])}
}

func (p *seedPrng) next() uint64 {
	p.s += 0x9e3779b97f4a7c15
	z := p.s
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

// uintn 均匀取 [0,n);n≤1 恒 0。
func (p *seedPrng) uintn(n uint64) uint64 {
	if n <= 1 {
		return 0
	}
	return p.next() % n
}

// seedTokenSymbol 普通代币符号:ST01..ST20(确定性,与合规代币 SCUSD* 不冲突)。
func seedTokenSymbol(i int) string { return fmt.Sprintf("ST%02d", i+1) }

// seedUserSpecsV2 用户规格:曲线按 cfg 轮转。
func seedUserSpecsV2(names []string, suffixBase int, curves []string) []SeedAccountSpec {
	out := make([]SeedAccountSpec, len(names))
	for i, name := range names {
		out[i] = SeedAccountSpec{Name: name, Role: "user", Curve: curves[i%len(curves)],
			SubjectType: "Personal", Alias: "seed-" + name,
			AliasSuffix: uint32(suffixBase + i), AvatarURL: seedAvatarURL(name)}
	}
	return out
}

// seedMintMatrix 每代币铸造矩阵:base*(holder序+1)*10^d,轮转覆盖全部分发对象。
func seedMintMatrix(d uint8, distNames []string) map[string]uint64 {
	base := seedHumanBase[d]
	mint := map[string]uint64{}
	for i, name := range distNames {
		mint[name] = base * uint64(i%8+1) * pow10u64(uint64(d))
	}
	return mint
}

// seedOtherHolders 取与 hold 不同的账号名(顺序稳定),供转移/拒绝实测选目标。
// 账号数不足时返回空切片:调用方按剩余名额减笔或直接跳过,避免 SelfTransfer 1287。
func seedOtherHolders(names []string, hold string) []string {
	out := make([]string, 0, len(names))
	for _, n := range names {
		if n != hold {
			out = append(out, n)
		}
	}
	return out
}

// seedScenarioV2 单场景规格:key 决定行为族,tokensPerSlot 决定分发笔数,
// ordinal 是全局槽序号(rotate 轮流用),holderMode 决定持有人。
func seedScenarioV2(sftKey, key string, names []string, tokensPerSlot int, postOps bool, ordinal int, holderMode string) SeedScenario {
	hold := names[0]
	if holderMode == "rotate" && len(names) > 0 {
		hold = names[ordinal%len(names)]
	}
	slotAttr := func(extra string) string {
		return seedAttr("scenario="+key, extra)
	}
	meta := func(transferable bool, extra string) map[string]any {
		return map[string]any{
			"name": "Slot-" + key, "coverUrl": seedSlotCoverURL(sftKey, key),
			"attribute": slotAttr(extra),
		}
	}
	dists := make([]SeedDist, tokensPerSlot)
	for i := range dists {
		dists[i] = SeedDist{To: hold, Amount: 1,
			Override: map[string]any{"name": fmt.Sprintf("%s-%02d", strings.ToUpper(key[:3]), i+1)}}
	}
	sc := SeedScenario{Key: key, Name: "Slot-" + key, Dists: dists}
	switch key {
	case "transferable":
		sc.Transferable = true
		sc.SlotMeta = meta(true, "multi-holder")
		if postOps && tokensPerSlot >= 3 {
			// 每笔转移各动一枚独立 token(holder 持有多枚单份额 token):
			// Index 指定 tokenIds 下标,同一枚 token 连续转两次第二笔必然份额为 0。
			// 目标须避开持有人本人(链端 SelfTransfer 1287)——账号只有 1~2 个时
			// 按可用人数减笔,1 个账号则不给转移后置。
			others := seedOtherHolders(names, hold)
			ops := []SeedPostOp{}
			for i := 0; i < len(others) && i < 2; i++ {
				ops = append(ops, SeedPostOp{Op: "transfer", By: hold, To: others[i], Amount: 1, Index: i})
			}
			sc.PostOps = ops
		}
	case "frozen":
		sc.Transferable = true
		sc.SlotMeta = meta(true, "minted-then-frozen")
		if postOps {
			sc.PostOps = []SeedPostOp{{Op: "freeze", By: hold}}
		}
	case "merge":
		sc.Transferable = true
		sc.SlotMeta = meta(true, "merge-two-into-one")
		if postOps && tokensPerSlot >= 2 {
			sc.PostOps = []SeedPostOp{{Op: "merge", By: hold}}
		}
	case "burn":
		sc.Transferable = true
		sc.SlotMeta = meta(true, fmt.Sprintf("%d-minted-1-burned", tokensPerSlot))
		if postOps {
			sc.PostOps = []SeedPostOp{{Op: "burn", By: hold, Index: -1}}
		}
	case "reject_transfer":
		sc.Transferable = false
		sc.SlotMeta = meta(false, "transferable=false")
		if postOps {
			// 拦截实测同样不能转给自己(SelfTransfer 1287 会被误判成"拦截成功")
			if others := seedOtherHolders(names, hold); len(others) > 0 {
				sc.PostOps = []SeedPostOp{{Op: "reject_transfer", By: hold, To: others[0]}}
			}
		}
	}
	return sc
}

// seedDomainTokenPool 新域(staking/dex/commission)资产池:普通代币符号全集
// ST01..ST{Count}。与 vesting 的合规偏移池不同——测试口径「第一个普通代币=ST01」;
// 合规占位序号(<ComplianceCount)的符号 tokens 模块不建,复用到时由
// seedEnsureDomainToken 补实体。
func seedDomainTokenPool(count int) []string {
	pool := make([]string, 0, count)
	for i := 0; i < count; i++ {
		pool = append(pool, seedTokenSymbol(i))
	}
	return pool
}

// seedEnsureDomainToken 确保复用符号在 plan.Tokens 里有实体:普通代币循环跳过
// 合规占位序号,序号 0..ComplianceCount-1 的符号(如默认配置的 ST01)没有代币条目,
// 新域复用该符号时在此补建(只建不铸,stake/支付余量由执行层动作自备)。
// 已有实体时零开销返回(commission 的兜底复用与 staking/dex 的复用同走此路径)。
func seedEnsureDomainToken(p *SeedPlan, symbol string) {
	for i := range p.Tokens {
		if p.Tokens[i].Symbol == symbol {
			return
		}
	}
	p.Tokens = append(p.Tokens, SeedTokenSpec{
		Symbol: symbol, Decimals: 6,
		Name:    "Seed Domain Token " + symbol + " 6dp",
		IconURL: seedTokenIconURL(symbol), URI: seedTokenURI(symbol),
	})
}

// seedDomainAssetSlot 新域缺省资产的某一位:want 显式则用之;否则取普通代币池的
// 第 slot 位(0=第一个,1=第二个,对应 cfg 注释「空 = 第一个/第二个普通代币」);
// 池不足该位时补建 SD*(序号流跨段共用 sd 计数,保证同一位恒同符号——所有池/市场
// 共用同一缺省资产对)。补建的代币只建不铸,余量由执行层动作自备。
func seedDomainAssetSlot(p *SeedPlan, pool []string, slot int, want string, sd *int) string {
	if want != "" {
		return want
	}
	if slot >= 0 && slot < len(pool) {
		sym := pool[slot]
		seedEnsureDomainToken(p, sym)
		return sym
	}
	*sd++
	sym := fmt.Sprintf("SD%02d", *sd)
	p.Tokens = append(p.Tokens, SeedTokenSpec{
		Symbol: sym, Decimals: 6, Name: "Seed Supplemental Token " + sym + " 6dp",
		IconURL: seedTokenIconURL(sym), URI: seedTokenURI(sym),
	})
	return sym
}

// BuildSeedPlanV2 由 SeedConfig 构建确定性播种计划。
func BuildSeedPlanV2(cfg SeedConfig) (SeedPlan, error) {
	cfg = NormalizeSeedConfig(cfg)
	if errs := ValidateSeedConfig(cfg); len(errs) > 0 {
		return SeedPlan{}, fmt.Errorf("配置校验失败: %s", strings.Join(errs, "; "))
	}
	names := seedTestNames(cfg.Accounts.Count)
	msNames := make([]string, cfg.Multisig.Count)
	for i := range msNames {
		msNames[i] = seedMultisigName(i)
	}
	distNames := append(append([]string{}, names...), msNames...)

	p := SeedPlan{
		Scale:      "custom",
		ConfigHash: SeedConfigHash(cfg),
		SeedPhrase: cfg.SeedPhrase,
		Config:     &cfg,
	}
	p.Admin = SeedAccountSpec{Name: "admin", Role: "admin", Curve: "fndsa512",
		SubjectType: "Personal", Alias: "seed-admin", AliasSuffix: 3001,
		AvatarURL: seedAvatarURL("admin")}
	p.Users = seedUserSpecsV2(names, 1001, cfg.Accounts.Curves)

	// 签发方:vcCert 或合规代币需要时才建
	needIssuers := cfg.Accounts.VcCert || cfg.Tokens.ComplianceCount > 0
	if needIssuers {
		p.Issuers = []SeedAccountSpec{
			{Name: "kycorg", Role: "issuer", Curve: "fndsa512", SubjectType: "Organization",
				Alias: "seed-kycorg", AliasSuffix: 2011, AvatarURL: seedAvatarURL("kycorg")},
		}
	}

	// 多签组:签名者从普通账号头部轮取,等权 1,阈值 m
	for i := 0; i < cfg.Multisig.Count; i++ {
		signers := make([]string, cfg.Multisig.Signers)
		for j := range signers {
			signers[j] = names[j%len(names)]
		}
		p.Multisig = append(p.Multisig, SeedMultisigSpec{
			Name: msNames[i], Curve: "fndsa512",
			Alias: "seed-" + msNames[i], AliasSuffix: uint32(4001 + i),
			SignerNames: signers, Threshold: uint8(cfg.Multisig.Threshold),
			Faucet: cfg.Multisig.Faucet, DID: cfg.Multisig.DID,
		})
	}

	// 普通代币:跳过前 complianceCount 个序号(合规代币由 compliance 模块创建,规格 §4)
	for i := 0; i < cfg.Tokens.Count; i++ {
		if i < cfg.Tokens.ComplianceCount {
			continue
		}
		d := cfg.Tokens.Decimals[i%len(cfg.Tokens.Decimals)]
		symbol := seedTokenSymbol(i)
		spec := SeedTokenSpec{
			Symbol: symbol, Name: fmt.Sprintf("Seed Token %s %ddp", symbol, d), Decimals: d,
			IconURL: seedTokenIconURL(symbol), URI: seedTokenURI(symbol),
			MintAmounts: seedMintMatrix(d, distNames),
		}
		// 冻结演示覆盖每个普通代币(F4:曾只给第一个代币配冻结人,8 个里 7 个被跳过)
		if cfg.Tokens.FreezeDemo {
			spec.FreezeDemoUser = names[(i+4)%len(names)]
		}
		p.Tokens = append(p.Tokens, spec)
	}

	// 合规代币:固定精度 6,挂 kycorg/SeedKyc1,模式 Any;角色按账号序确定化
	for i := 0; i < cfg.Tokens.ComplianceCount; i++ {
		symbol := "SCUSD"
		if i > 0 {
			symbol = fmt.Sprintf("SCUSD%d", i+1)
		}
		p.Compliance = append(p.Compliance, SeedComplianceSpec{
			Symbol: symbol, Name: fmt.Sprintf("Seed Compliant USD %d", i+1), Decimals: 6,
			IconURL: seedTokenIconURL(symbol), URI: seedTokenURI(symbol),
			IssuerName: "kycorg", Schema: "SeedKyc1", Mode: "Any",
			MinterUser: names[1], CertifiedReceiver: names[0], UncertifiedVictim: names[len(names)-1],
		})
	}

	// 分配计划(Vesting):每计划绑一个非合规代币——复用 tokens 模块建的非合规代币
	// (池不足补建 VT01..,mint 给 admin 作托管出资);同 token 第二笔恒 539。
	// 取人:names 名单优先(trim,计划间循环),否则 users 接续轮转。
	// 参数:非 random 按 index 轮转去重并 sanitize 到 537 合法;random 由
	// seedPhrase+configHash 派生 PRNG,同配置结果可复现。
	if cfg.Vesting.Plans > 0 {
		pool := make([]string, 0, cfg.Tokens.Count)
		for i := cfg.Tokens.ComplianceCount; i < cfg.Tokens.Count; i++ {
			pool = append(pool, seedTokenSymbol(i))
		}
		recNames := cfg.Vesting.Names
		m := cfg.Vesting.Recipients
		if len(recNames) > 0 {
			m = len(recNames)
		}
		prng := newSeedPrng(cfg.SeedPhrase + "|vesting|" + SeedConfigHash(cfg))
		supplemented := 0
		for i := 0; i < cfg.Vesting.Plans; i++ {
			spec := SeedVestingSpec{
				Key:               fmt.Sprintf("vp%02d", i+1),
				StartDelaySeconds: cfg.Vesting.StartDelaySeconds,
				Claim:             cfg.Vesting.Claim,
			}
			if len(pool) > 0 {
				spec.ReuseToken = pool[0]
				pool = pool[1:]
				spec.Symbol = spec.ReuseToken
			} else {
				// 补建代币直接进 plan.Tokens:tokens 模块统一创建+mint,
				// 资源账户由 SeedBuildAccounts 按符号派生,执行层零特判
				supplemented++
				symbol := fmt.Sprintf("VT%02d", supplemented)
				d := uint8(6)
				p.Tokens = append(p.Tokens, SeedTokenSpec{
					Symbol: symbol, Decimals: d,
					Name:    "Seed Vesting Token " + symbol + " 6dp",
					IconURL: seedTokenIconURL(symbol), URI: seedTokenURI(symbol),
				})
				spec.Symbol = symbol
			}
			recs := make([]SeedVestingRecipientSpec, m)
			for j := 0; j < m; j++ {
				if len(recNames) > 0 {
					recs[j].Name = recNames[j%len(recNames)]
				} else {
					recs[j].Name = names[(i*m+j)%len(names)]
				}
				if cfg.Vesting.Random {
					// 安全范围:total 1万..50万、首释 0..20%、cliff 0..300s、每期 30..120s、3..12 期
					recs[j].Total = 10_000 + prng.uintn(490_001)
					recs[j].Initial = prng.uintn(recs[j].Total/5 + 1)
					recs[j].InitialPeriodSeconds = prng.uintn(301)
					recs[j].PeriodSeconds = 30 + prng.uintn(91)
					recs[j].Periods = 3 + prng.uintn(10)
				} else {
					total := cfg.Vesting.Total + cfg.Vesting.Total/10*uint64(j)
					init := cfg.Vesting.Initial * (uint64(j)%3 + 1)
					cliff := cfg.Vesting.CliffSeconds * (uint64(j)%2 + 1)
					ps := cfg.Vesting.PeriodSeconds + 15*uint64(j)
					pd := cfg.Vesting.Periods + uint64(j)
					// sanitize 到链端 537 合法:首释≤总额半数、每期释放 floor≥1
					if init > total/2 {
						init = total / 2
					}
					if total-init < pd {
						pd = (total - init) / 2
						if pd < 1 {
							pd = 1
						}
					}
					recs[j].Total, recs[j].Initial, recs[j].InitialPeriodSeconds =
						total, init, cliff
					recs[j].PeriodSeconds, recs[j].Periods = ps, pd
				}
			}
			spec.Recipients = recs
			if spec.ReuseToken == "" {
				// 补建代币的 admin 铸额 = Σ 每人 total(托管出资),改写刚 append 的 tokens 条目
				var sum uint64
				for _, r := range recs {
					sum += r.Total
				}
				vt := p.Tokens[len(p.Tokens)-1]
				vt.MintAmounts = map[string]uint64{"admin": sum}
				p.Tokens[len(p.Tokens)-1] = vt
			}
			p.Vestings = append(p.Vestings, spec)
		}
		if cfg.Vesting.Random {
			// random 模式起始延迟也在安全范围(60..600s);非 random 用旋钮值
			for i := range p.Vestings {
				p.Vestings[i].StartDelaySeconds = 60 + prng.uintn(541)
			}
		}
	}

	// SFT:场景按 cfg 轮转铺满 slotsPerSft;tokensPerSlot 决定每 slot 分发笔数
	// (merge 场景配 tokensPerSlot<2 的警告由 SeedPlanSummary 重算,此处无需标记)
	for s := 0; s < cfg.SFT.Count; s++ {
		key := fmt.Sprintf("set%02d", s+1)
		symbol := fmt.Sprintf("SS%d", s+1)
		spec := SeedSftSpec{
			Key: key, Name: fmt.Sprintf("Seed Set %d", s+1), Symbol: symbol,
			RoyaltyBps: uint16((s * 125) % 1000),
			CoverURL:   seedSftCoverURL(key), MetadataURL: seedPicsum("milon-meta-sft-"+key, 400, 400),
		}
		for k := 0; k < cfg.SFT.SlotsPerSft; k++ {
			scKey := cfg.SFT.Scenarios[k%len(cfg.SFT.Scenarios)]
			ordinal := s*cfg.SFT.SlotsPerSft + k
			sc := seedScenarioV2(key, scKey, names, cfg.SFT.TokensPerSlot,
				cfg.SFT.PostOps, ordinal, cfg.SFT.HolderMode)
			sc.Index = k/len(cfg.SFT.Scenarios) + 1
			spec.Scenarios = append(spec.Scenarios, sc)
		}
		p.Sfts = append(p.Sfts, spec)
	}

	// ---------- 新域(staking/dex/commission/funds):资产复用普通代币,不足补建 ----------
	// 池口径与 vesting 不同:含合规占位序号(测试口径「第一个普通代币=ST01」),
	// 占位符号无实体时由 seedEnsureDomainToken 补建。
	// 缺省资产对全局恒定(所有池/市场共用同一对,对应 cfg 注释「空 = 第一个/第二个
	// 普通代币」);SD* 补建序号流跨段共用,防止各段从 SD01 起编撞符号。
	sdSupplemented := 0           // SD* 补建序号(staking/dex/commission 共用)
	stakingRewardSupplement := "" // staking 补建的奖励代币符号(空 = 奖励位未补建)

	// 质押池:stake/reward 资产复用普通代币,不足补建 SD01..(6dp,admin 持有注资额)。
	// 每池独立 nonce(确定性 key 序号),owner 恒 admin;stakers 按用户名单头部截取。
	if cfg.Staking.Pools > 0 {
		pool := seedDomainTokenPool(cfg.Tokens.Count)
		stakeSym := seedDomainAssetSlot(&p, pool, 0, cfg.Staking.StakeSymbol, &sdSupplemented)
		rewardSym := seedDomainAssetSlot(&p, pool, 1, cfg.Staking.RewardSymbol, &sdSupplemented)
		// 奖励位是补建代币时按注资额配 mint(尾部统一循环)
		if cfg.Staking.RewardSymbol == "" && strings.HasPrefix(rewardSym, "SD") {
			stakingRewardSupplement = rewardSym
		}
		stakers := cfg.Staking.Stakers
		if stakers > len(names) {
			stakers = len(names)
		}
		for i := 0; i < cfg.Staking.Pools; i++ {
			sp := SeedStakingSpec{
				Key: fmt.Sprintf("sp%02d", i+1), Owner: "admin", Nonce: uint64(i + 1),
				StakeSymbol: stakeSym, RewardSymbol: rewardSym,
				StakeAmount: cfg.Staking.StakeAmount, RewardAmount: cfg.Staking.RewardAmount,
				CycleBasis:    "Timestamp",
				StakeDelaySec: cfg.Staking.StakeDelaySec, UnstakeDelaySec: cfg.Staking.UnstakeDelaySec,
				CommissionBps: cfg.Staking.CommissionBps,
			}
			for j := 0; j < stakers; j++ {
				sp.Stakers = append(sp.Stakers, names[j])
			}
			p.Stakings = append(p.Stakings, sp)
		}
	}

	// 交易市场:base/quote 复用普通代币(不足补建 SD01..,与 staking 共用 SD 序号流);
	// authority/provider 恒 admin(同账户双角色——链端对双 Signer 槽同地址签名
	// 是否接受在批1实跑校验,不行再拆双签 helper);换币/挂单用户取名单头部。
	if cfg.Dex.Markets > 0 {
		pool := seedDomainTokenPool(cfg.Tokens.Count)
		base := seedDomainAssetSlot(&p, pool, 0, cfg.Dex.BaseSymbol, &sdSupplemented)
		quote := seedDomainAssetSlot(&p, pool, 1, cfg.Dex.QuoteSymbol, &sdSupplemented)
		if base == quote {
			// base/quote 同币无意义:quote 侧强制走补建
			quote = seedDomainAssetSlot(&p, pool, -1, "", &sdSupplemented)
		}
		liq := names[0]
		swapIn := cfg.Dex.SwapIn
		if swapIn != "quote" {
			swapIn = "base" // 空/非法值兜底 base 侧(SwapExactIn 的 input_token)
		}
		for i := 0; i < cfg.Dex.Markets; i++ {
			p.Dexes = append(p.Dexes, SeedDexSpec{
				Key: fmt.Sprintf("dm%02d", i+1), Authority: "admin", Provider: "admin",
				BaseSymbol: base, QuoteSymbol: quote,
				AmmBase: cfg.Dex.AmmBase, AmmQuote: cfg.Dex.AmmQuote,
				SwapAmount: cfg.Dex.SwapAmount, SwapIn: swapIn,
				LiquidityUser: liq,
				OrderLots:     cfg.Dex.OrderLots, PriceTick: cfg.Dex.PriceTick, MaxTick: 10000,
			})
		}
	}

	// 收款集合:asset 复用普通代币;merchant/promoter 取用户名单前两名。
	if cfg.Commission.Collections > 0 {
		pool := seedDomainTokenPool(cfg.Tokens.Count)
		asset := seedDomainAssetSlot(&p, pool, 0, cfg.Commission.AssetSymbol, &sdSupplemented)
		for i := 0; i < cfg.Commission.Collections; i++ {
			promoter := ""
			if len(names) > 1 {
				promoter = names[1]
			}
			p.Collections = append(p.Collections, SeedCollectionSpec{
				Key: fmt.Sprintf("col%02d", i+1), Owner: "admin",
				AssetSymbol: asset,
				Merchant:    names[0], Promoter: promoter,
				CommissionBps:  cfg.Commission.CommissionBps,
				PayAmount:      cfg.Commission.PayAmount,
				RefundWindowMs: 3_600_000, SettlementDelayMs: 5_000, RefundMode: 1,
			})
		}
	}

	// 运营者奖励实测:资产复用普通代币(无实体,只记开关与符号)。
	if cfg.Funds.ClaimReward {
		asset := cfg.Funds.AssetSymbol
		if asset == "" && cfg.Tokens.Count > cfg.Tokens.ComplianceCount {
			asset = seedTokenSymbol(cfg.Tokens.ComplianceCount)
		}
		p.Funds = SeedFundsCfg{ClaimReward: true, AssetSymbol: asset}
	}

	// 补建代币(SD*)统一配 mint:staking 奖励注资归 admin;dex 流动性给 admin+流动性用户。
	if sdSupplemented > 0 {
		for i := range p.Tokens {
			sym := p.Tokens[i].Symbol
			if !strings.HasPrefix(sym, "SD") || p.Tokens[i].MintAmounts != nil {
				continue
			}
			if sym == stakingRewardSupplement && cfg.Staking.RewardAmount > 0 {
				p.Tokens[i].MintAmounts = map[string]uint64{"admin": cfg.Staking.RewardAmount}
				continue
			}
			p.Tokens[i].MintAmounts = map[string]uint64{"admin": 10_000}
			if len(names) > 0 {
				p.Tokens[i].MintAmounts[names[0]] = 10_000
			}
		}
	}

	// VC 证书链:kycorg 双 schema 给 admin+全员(末尾留 N 个无证用户供合规拦截实测);
	// 生命周期演示取「持证名单」的末尾两人(避开无证用户,冻结/撤销要求 subject 持证)。
	if cfg.Accounts.VcCert {
		n := len(names)
		leave := cfg.Accounts.LeaveUncertified
		if leave > n-1 {
			leave = n - 1 // 至少保留 1 个持证用户
		}
		if leave < 0 {
			leave = 0
		}
		certNames := names[:n-leave]
		certifies := append([]string{"admin"}, certNames...)
		p.VcIssuers = []SeedVcIssuerSpec{
			// SchemaCount 恒 1:链端 RegisterOrganization 不支持追加 schema(vc_flow
			// 1032 分支),首轮以部分 schema 注册后,后续补挂必撞「already registered」
			// 并被分类器判幂等假跳过(2026-12-10 创世首轮:88 人没签成,合规线全崩)。
			// 下游 vi.Schema/cmp/freeze/revoke 只消费 SeedKyc1,多 schema 纯属风险。
			{IssuerName: "kycorg", SchemaPrefix: "SeedKyc", SchemaCount: 1, Schema: "SeedKyc1",
				Certifies: certifies},
		}
		if n >= 3 && len(certNames) >= 2 {
			p.VcLifecycle = []SeedLifecycleOp{
				{IssuerName: "kycorg", Kind: "freeze", User: certNames[len(certNames)-2]},
				{IssuerName: "kycorg", Kind: "revoke", User: certNames[len(certNames)-1]},
			}
		}
	}

	// 交易演示:互转链 + 批量 + 预期失败(账号 ≥2 时)
	txAmts := []uint64{137, 89, 45, 200, 64, 100, 33, 21}
	if len(names) >= 2 {
		n := len(names)
		if n > 8 {
			n = 8
		}
		for i := 0; i < n; i++ {
			p.Txs.MilTransfers = append(p.Txs.MilTransfers, SeedMilTransfer{
				From: names[i], To: names[(i+2)%len(names)], Amount: txAmts[i%len(txAmts)] * seedMil,
			})
		}
		p.Txs.BatchFrom = names[0]
		batchN := len(names) - 1
		if batchN > 5 {
			batchN = 5
		}
		for i := 1; i <= batchN; i++ {
			p.Txs.BatchTo = append(p.Txs.BatchTo, names[i])
			p.Txs.BatchAmounts = append(p.Txs.BatchAmounts, 10*seedMil)
		}
		p.Txs.Failures = append(p.Txs.Failures, SeedFailureSpec{
			Kind: "insufficient", ExpectCode: 513, By: names[len(names)-1], Amount: math2Pow62(),
			Detail: "超额转账触发 InsufficientBalance(513)",
		})
	}
	return p, nil
}

// SeedPlanSummary 计划 → 计数摘要(预览页顶部横条)。
// 警告也全部从计划自身推导(不读 plan.Config,该字段已废弃)。
func SeedPlanSummary(p SeedPlan) SeedSummary {
	s := SeedSummary{Accounts: len(p.Users) + 1, Multisig: len(p.Multisig),
		Tokens: len(p.Tokens), TokensCompliance: len(p.Compliance), SftSets: len(p.Sfts),
		Vestings: len(p.Vestings), Stakings: len(p.Stakings),
		Dexes: len(p.Dexes), Collections: len(p.Collections)}
	needMultiHolder := false
	for _, sft := range p.Sfts {
		s.SftSlots += len(sft.Scenarios)
		for _, sc := range sft.Scenarios {
			s.SftTokens += len(sc.Dists)
			if sc.Key == "transferable" || sc.Key == "reject_transfer" {
				needMultiHolder = true
			}
			// merge 需要 ≥2 枚 tokenId 才谈得上合并
			if sc.Key == "merge" && len(sc.Dists) < 2 {
				s.Warnings = append(s.Warnings, "merge 场景需每槽 ≥2 枚代币,该 slot 将只分发不合并")
			}
		}
	}
	s.TxEstimate = SeedEstimateTxs(p)
	// 转移类后置需要"持有人以外"的收款人:账号不足时按可用人数减笔或跳过
	if needMultiHolder && len(p.Users) < 3 {
		s.Warnings = append(s.Warnings, "账号数<3:转移类后置按可用人数减笔(1 个账号时跳过),无法演示多持有人")
	}
	return s
}

// SeedEstimateTxs 预估链上交易数(上界口径:领水/补差按每人一笔)。
// 全部从计划自身推导,不依赖 plan.Config——2026-11-30 起计划不再回带内部规格,
// 估算若读 Config 会恒得 0(预览数字与实跑脱钩)。
func SeedEstimateTxs(p SeedPlan) int {
	n := 0
	// accounts:admin 领水 + 每个用户/签发方领水
	n++ // admin 领水
	n += len(p.Users)
	n += len(p.Issuers)
	// 余额档补差:用户各一笔(上界)
	n += len(p.Users)
	// DID:admin + 用户 + 签发方
	n += 1 + len(p.Users) + len(p.Issuers)
	// multisig
	for _, ms := range p.Multisig {
		if ms.Faucet {
			n++
		}
		n++ // CreateMultisig
		if ms.DID {
			n++
		}
	}
	// tokens
	n += len(p.Tokens) * 2 // create + mint
	for _, tk := range p.Tokens {
		if tk.FreezeDemoUser != "" {
			n++ // 冻结演示
		}
	}
	// sft:create + 每 slot 1 + 每分发 1 + 后置
	for _, sft := range p.Sfts {
		n++
		for _, sc := range sft.Scenarios {
			n += 1 + len(sc.Dists) + len(sc.PostOps)
		}
	}
	// vc + compliance + txs
	for _, vi := range p.VcIssuers {
		n += len(vi.Certifies)
	}
	n += len(p.VcLifecycle)
	n += len(p.Compliance) * 6 // credential/create/mode/requirements/mint/accept
	// vesting:每计划 CreateVesting 1;claim 开启每人领 1
	// (补建代币已并入 p.Tokens,其 create+mint 计入上方 tokens 段)
	for _, v := range p.Vestings {
		n++
		if v.Claim {
			n += len(v.Recipients)
		}
	}
	n += len(p.Txs.MilTransfers) + 1 + len(p.Txs.Failures)
	// staking:建池1+生命周期4+每人 stake/unstake/claim 主线约 6+佣金2+注资1
	for _, sp := range p.Stakings {
		n += 11
		n += len(sp.Stakers) * 4 // stake/cancel-pending/request-unstake/claim-principal
	}
	// dex:建市场1+披露2+AMM3+流动性2+换币1+挂撤4
	for range p.Dexes {
		n += 13
	}
	// commission:建1+停/销2+支付1+任务2+结算/认领3+退款1
	for range p.Collections {
		n += 10
	}
	if p.Funds.ClaimReward {
		n++
	}
	return n
}

// seedDexClientOrderID 挂单的 client_order_id:sha256(marketKey)[:8] 大端。
// 确定性:同市场恒同 id,CancelByClientOrderId 可复现。
func seedDexClientOrderID(marketKey string) uint64 {
	sum := sha256.Sum256([]byte("dexorder\x00" + marketKey))
	return binary.BigEndian.Uint64(sum[:8])
}
