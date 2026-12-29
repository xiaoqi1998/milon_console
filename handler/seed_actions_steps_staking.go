// handler/seed_actions_steps_staking.go
package handler

import (
	"fmt"
	"time"

	"github.com/milon-labs/milon-go-sdk/provider"
)

// ==================== 质押域(staking) ====================
// pool_id 从 CreatePool 事件提取(第 1 个 32B 对齐值,实跑校准),落
// stepData("stk.create_pool", key)["poolId"];取不到时后续动作 skip——
// 链端无「按 owner 列池」的兜底 view。

const seedStakingApp = "staking"

func (r *seedRunner) stakingSpecOf(key string) *SeedStakingSpec {
	for i := range r.plan.Stakings {
		if r.plan.Stakings[i].Key == key {
			return &r.plan.Stakings[i]
		}
	}
	return nil
}

// stakingPoolID 读上游创建步落盘的 poolId(hex)。
func (r *seedRunner) stakingPoolID(key string) string {
	return r.stepStr("stk.create_pool", key, "poolId")
}

// seedEnsureTokenBalance 执行层资产自备:占位补建代币(如默认配置复用的 ST01)
// 在 plan.Tokens 里只建不铸,链上无人持有余额——holder 余额不足时由 admin 直接
// token.Mint 补铸(先例 vest.mint_escrow;同 seed 短语确定性同 token 重铸幂等)。
// 补铸失败只报错给调用方记警告,不中断:后续链上交易若确因余额不足失败,
// 会被分级成 513 延后(重跑再试)。
func seedEnsureTokenBalance(r *seedRunner, symbol string, holder *SeedPlanAccount, need uint64) error {
	tok := r.acct(symbol)
	admin := r.acct("admin")
	if tok == nil || admin == nil {
		return fmt.Errorf("代币 %q 或 admin 不在计划中", symbol)
	}
	have, err := seedViewU64(r.mc, seedTokenApp, "BalanceOf", provider.Args{
		"token": tok.Address, "account": holder.Address})
	if err != nil {
		return fmt.Errorf("balance %s: %w", symbol, err)
	}
	if have >= need {
		return nil
	}
	txHash, err := seedSendSingle(r.mc, seedTokenApp, "Mint", provider.Args{
		"token": tok.Address, "to": holder.Address, "amount": need - have,
	}, admin)
	if err != nil {
		return fmt.Errorf("mint %s to %s: %w", symbol, holder.Name, err)
	}
	r.logf("    + 自备补铸 %s → %s × %d tx=%s", symbol, holder.Name, need-have, shortHash(txHash))
	return nil
}

// seedCycleBasisValue 构造 CycleBasis 枚举的 wire 值(批1 实跑校准 2026-12-10):
// CycleBasis 是带字段枚举——裸字符串被 provider 拒(encode staking.CreatePool:
// CycleBasis.Time),Timestamp 变体需要 anchor_timestamp_ms+length_ms,
// Epoch 无字段,Block 需要 anchor_block+length_blocks。anchor 取当前时间,
// length 给 1 分钟(测试口径:cycle 轮转比激活延迟慢,不干扰质押/解押实测)。
func seedCycleBasisValue(basis string) map[string]any {
	switch basis {
	case "Epoch":
		return map[string]any{"variant": "Epoch"}
	case "Block":
		return map[string]any{"variant": "Block", "fields": map[string]any{
			"anchor_block": uint64(0), "length_blocks": uint64(10)}}
	default: // Timestamp
		return map[string]any{"variant": "Timestamp", "fields": map[string]any{
			"anchor_timestamp_ms": uint64(time.Now().UnixMilli()), "length_ms": uint64(60_000)}}
	}
}

func actStkCreatePool(x *seedActCtx) seedStepOutcome {
	r := x.r
	s := r.stakingSpecOf(x.target)
	if s == nil {
		return x.failf("质押池 %q 不在计划中", x.target)
	}
	admin := r.acct(s.Owner)
	stake := r.acct(s.StakeSymbol)
	reward := r.acct(s.RewardSymbol)
	if admin == nil || stake == nil || reward == nil {
		return x.failf("质押池 %s 的 owner/资产不在计划中(owner=%s stake=%s reward=%s)",
			s.Key, s.Owner, s.StakeSymbol, s.RewardSymbol)
	}
	txHash, err := seedSendSingle(r.mc, seedStakingApp, "CreatePool", provider.Args{
		"owner": admin.Address, "nonce": s.Nonce,
		"stake_asset": stake.Address, "reward_asset": reward.Address,
		"cycle_config": map[string]any{
			"basis":                    seedCycleBasisValue(s.CycleBasis),
			"stake_activation_delay":   s.StakeDelaySec,
			"unstake_activation_delay": s.UnstakeDelaySec,
			"commission_change_delay":  s.StakeDelaySec,
		},
		"reward_config": map[string]any{
			"commission_rate_bps":  s.CommissionBps,
			"commission_recipient": admin.Address,
		},
	}, admin)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("create pool %s: %w", s.Key, err)}
	}
	// poolId 来源(批1 实跑校准 2026-12-10,Blocker 登记):CreatePool 的返回值
	// (IDL Returns B256)不进回执 TxReceipt,链端也没有 PoolCreated 事件——交易
	// 事件里只有 GasCharged(其 token 字段恰是 32B 对齐,曾把 admin 地址误当
	// poolId,下游全部 pool not found)。Pool 视图又必须拿 pool_id 才能查,
	// 派生算法未知 → poolId 当前不可程序化获取,登记 Blocker,等链端补创建
	// 事件或按 owner 枚举视图。run 参数 poolId 可人工注入兜底。
	poolID := x.params.Str("poolId", "")
	if poolID == "" {
		if ids := seedEventHex32s(seedEventsOf(r, txHash)); len(ids) > 0 {
			// 注:这是事件里第一个 32B 对齐值(实为 GasCharged 的地址字段),
			// 不是 poolId——保留提取仅为兼容旧键,不要新用。
			poolID = ""
		}
	}
	detail := fmt.Sprintf("stake=%s reward=%s 延迟=%d/%ds", s.StakeSymbol, s.RewardSymbol,
		s.StakeDelaySec, s.UnstakeDelaySec)
	if poolID == "" {
		detail += " ⚠ Blocker:链端未回 poolId(无创建事件/回执无返回值),后续动作跳过;可用 run 参数 poolId 注入"
	}
	return x.txOk(txHash, detail, map[string]any{
		"key": s.Key, "poolId": poolID, "blocker": poolID == "", "createdAt": seedNowMillis(),
	})
}

func actStkLifecycle(x *seedActCtx) seedStepOutcome {
	r := x.r
	s := r.stakingSpecOf(x.target)
	if s == nil {
		return x.failf("质押池 %q 不在计划中", x.target)
	}
	admin := r.acct(s.Owner)
	poolID := r.stakingPoolID(s.Key)
	if admin == nil || poolID == "" {
		return x.skip("poolId 未知(创建步未提取到)")
	}
	ops := []struct{ method, label string }{
		{"PausePool", "暂停"}, {"ResumePool", "恢复"},
	}
	last := r.plan.Stakings[len(r.plan.Stakings)-1].Key == s.Key
	if last && x.params.Bool("closeLast", true) {
		ops = append(ops,
			struct{ method, label string }{"ClosePool", "关闭"},
			struct{ method, label string }{"SweepPoolResidual", "清扫残值"})
	}
	for _, op := range ops {
		txHash, err := seedSendSingle(r.mc, seedStakingApp, op.method, provider.Args{
			"owner": admin.Address, "pool_id": poolID,
		}, admin)
		if err != nil {
			// 已关闭池再 Pause 会报状态类错误:整块按顺序做,失败即止(前面成功的已落报告)
			return seedStepOutcome{Err: fmt.Errorf("%s %s(%s): %w", op.method, s.Key, op.label, err)}
		}
		x.pushTx(txHash, op.label) // 中间哈希带回报告(审查 C5/D2)
	}
	// 非关闭池记录「保持可用」,关闭池记录收尾完成
	if last {
		return x.ok("生命周期收尾:Pause→Resume→Close→Sweep", x.txData(nil))
	}
	return x.ok("生命周期演示:Pause→Resume(池保持可用)", x.txData(nil))
}

// actStkStake 目标 "<poolKey>|<stakerName>":先质押一笔即取消(覆盖
// CancelPendingStake),再质押正式份额。effective_cycle 从事件 u64 兜底取 1。
func actStkStake(x *seedActCtx) seedStepOutcome {
	r := x.r
	key, who := seedSplitSceneTarget(x.target)
	s := r.stakingSpecOf(key)
	if s == nil {
		return x.failf("质押池 %q 不在计划中", key)
	}
	staker := r.acct(who)
	if staker == nil {
		return x.failf("质押人 %q 不在计划中", who)
	}
	poolID := r.stakingPoolID(key)
	if poolID == "" {
		return x.skip("poolId 不可得(链端 Blocker:无创建事件/回执无返回值);可用 stk.create_pool 的 poolId 参数注入")
	}
	// 占位补建代币只建不铸:执行前按余额自备(失败记警告,链上 513 分级延后兜底)
	if err := seedEnsureTokenBalance(r, s.StakeSymbol, staker, s.StakeAmount); err != nil {
		r.logf("    ⚠ 质押资产自备失败(%s for %s): %v", s.StakeSymbol, who, err)
	}
	// 软约束自适应(需求书 3.4):计划值只是建议起点,实持余额不足就按实持收缩
	// (留 1 单位 gas 余量);付不起最小值时延后,重跑自愈。
	stakeAmt := s.StakeAmount
	if tok := r.acct(s.StakeSymbol); tok != nil {
		if have, berr := seedViewU64(r.mc, seedTokenApp, "BalanceOf", provider.Args{
			"token": tok.Address, "account": staker.Address}); berr == nil {
			if usable := seedBatchUsableAfterGasFloor(have, 1); usable > 0 {
				stakeAmt, _ = seedAdaptSoftAmount(s.StakeAmount, usable, 1)
			}
		}
	}
	if stakeAmt == 0 {
		// 显式 deferred:当下付不起,重跑自愈(自备补铸后余额可能就位)
		return seedStepOutcome{
			Err:   fmt.Errorf("质押 %s by %s: 余额付不起最小质押量", key, who),
			Class: seedErrDeferred,
		}
	}
	if stakeAmt != s.StakeAmount {
		r.logf("    ↘ %s 质押量自适应 %d → %d(按实持余额)", who, s.StakeAmount, stakeAmt)
	}
	if x.params.Bool("cancelPending", true) {
		txHash, err := seedSendSingle(r.mc, seedStakingApp, "StakeIntoPool", provider.Args{
			"owner": staker.Address, "pool_id": poolID, "amount": stakeAmt,
		}, staker)
		if err != nil {
			return seedStepOutcome{Err: fmt.Errorf("stake(试单) %s by %s: %w", key, who, err)}
		}
		cycle := seedEventEffectiveCycle(seedEventsOf(r, txHash)) // 金额过滤+校准注释(审查 K8)
		if cHash, cerr := seedSendSingle(r.mc, seedStakingApp, "CancelPendingStake", provider.Args{
			"owner": staker.Address, "pool_id": poolID, "effective_cycle": cycle,
		}, staker); cerr != nil {
			// 取消失败不致命,继续正式质押:cycle 推断可能不准,孤儿 pending
			// 由重跑的取消实测兜底,只记警告不中断本目标
			r.logf("    ⚠ 试单取消失败(%s by %s): %v——继续正式质押", key, who, cerr)
		} else {
			x.pushTx(cHash, "待生效质押已取消") // 中间哈希带回报告(审查 C5/D3)
		}
	}
	txHash, err := seedSendSingle(r.mc, seedStakingApp, "StakeIntoPool", provider.Args{
		"owner": staker.Address, "pool_id": poolID, "amount": stakeAmt,
	}, staker)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("stake %s by %s: %w", key, who, err)}
	}
	x.pushTx(txHash, "正式质押")
	return x.ok(fmt.Sprintf("质押 %d(最小单位)", stakeAmt), x.txData(map[string]any{
		"key": key, "staker": who, "amount": stakeAmt, "createdAt": seedNowMillis()}))
}

// actStkUnstake 目标 "<poolKey>|<stakerName>":RequestUnstake →(可选)CancelUnstake→
// 重新 Request → 等激活延迟 → ClaimPrincipal。等不起就走「延后」(重跑再试)。
func actStkUnstake(x *seedActCtx) seedStepOutcome {
	r := x.r
	key, who := seedSplitSceneTarget(x.target)
	s := r.stakingSpecOf(key)
	if s == nil {
		return x.failf("质押池 %q 不在计划中", key)
	}
	staker := r.acct(who)
	poolID := r.stakingPoolID(key)
	if staker == nil || poolID == "" {
		return x.skip("poolId 不可得或质押人不在计划中(链端 Blocker;可用 stk.create_pool 的 poolId 参数注入)")
	}
	stakedAt := int64(0)
	if m := r.stepData("stk.stake", x.target); m != nil {
		if n, ok := seedCoerceInt(m["createdAt"]); ok {
			stakedAt = n
		}
	}
	// 解押量优先读 stake 步的「实际质押量」(自适应后可能小于计划值)
	unstakeAmt := s.StakeAmount
	if m := r.stepData("stk.stake", x.target); m != nil {
		if n, ok := seedCoerceInt(m["amount"]); ok && n > 0 {
			unstakeAmt = uint64(n)
		}
	}
	request := func() (string, error) {
		return seedSendSingle(r.mc, seedStakingApp, "RequestUnstake", provider.Args{
			"owner": staker.Address, "pool_id": poolID, "amount": unstakeAmt,
		}, staker)
	}
	txHash, err := request()
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("request unstake %s by %s: %w", key, who, err)}
	}
	if x.params.Bool("cancelFirst", true) {
		cycle := seedEventEffectiveCycle(seedEventsOf(r, txHash)) // 金额过滤+校准注释(审查 K8)
		if _, cerr := seedSendSingle(r.mc, seedStakingApp, "CancelUnstake", provider.Args{
			"owner": staker.Address, "pool_id": poolID, "effective_cycle": cycle,
		}, staker); cerr != nil {
			return seedStepOutcome{Err: fmt.Errorf("cancel unstake %s by %s: %w", key, who, cerr)}
		}
		if txHash, err = request(); err != nil {
			return seedStepOutcome{Err: fmt.Errorf("re-request unstake %s by %s: %w", key, who, err)}
		}
	}
	// 解押激活:质押发生时刻 + 激活延迟;等不起延后。
	delayMs := int64(s.UnstakeDelaySec) * 1000
	if stakedAt == 0 {
		stakedAt = seedNowMillis()
	}
	waitMs := stakedAt + delayMs - seedNowMillis()
	maxWait := x.params.Int("maxWaitSec", 120)
	if waitMs > maxWait*1000 {
		return seedStepOutcome{Status: seedStepDeferred,
			Err: fmt.Errorf("解押激活还需 %ds(>%ds 上限),延后重跑再试", waitMs/1000, maxWait)}
	}
	if waitMs > 0 {
		time.Sleep(time.Duration(waitMs) * time.Millisecond)
	}
	cHash, cerr := seedSendSingle(r.mc, seedStakingApp, "ClaimPrincipal", provider.Args{
		"owner": staker.Address, "pool_id": poolID,
	}, staker)
	if cerr != nil {
		if seedHasCode(cerr.Error(), 512) || seedHasCode(cerr.Error(), 541) {
			return seedStepOutcome{Status: seedStepDeferred,
				Err: fmt.Errorf("本金未到可领状态: %w", cerr)}
		}
		return seedStepOutcome{Err: fmt.Errorf("claim principal %s by %s: %w", key, who, cerr)}
	}
	return x.txOk(cHash, "本金已取", map[string]any{"key": key, "staker": who})
}

func actStkRewards(x *seedActCtx) seedStepOutcome {
	r := x.r
	s := r.stakingSpecOf(x.target)
	if s == nil {
		return x.failf("质押池 %q 不在计划中", x.target)
	}
	admin := r.acct(s.Owner)
	poolID := r.stakingPoolID(s.Key)
	if admin == nil || poolID == "" {
		return x.skip("poolId 未知(创建步未提取到)")
	}
	// 注资资产自备(补建 SD* 只铸了注资额;复用普通代币时 admin 也可能无量)
	if err := seedEnsureTokenBalance(r, s.RewardSymbol, admin, s.RewardAmount); err != nil {
		r.logf("    ⚠ 注资资产自备失败(%s): %v", s.RewardSymbol, err)
	}
	txHash, err := seedSendSingle(r.mc, seedStakingApp, "AccruePoolReward", provider.Args{
		"funder": admin.Address, "pool_id": poolID, "amount": s.RewardAmount,
	}, admin)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("accrue %s: %w", s.Key, err)}
	}
	x.pushTx(txHash, fmt.Sprintf("注资 %d", s.RewardAmount))
	// 每个 staker 领一次奖励
	for _, who := range s.Stakers {
		staker := r.acct(who)
		if staker == nil {
			continue
		}
		// 2026-12-23 SDK 同步：staking.ClaimRewards 改名为 staking.ClaimDefaultRewards（池默认奖励代币领取）
		cHash, cerr := seedSendSingle(r.mc, seedStakingApp, "ClaimDefaultRewards", provider.Args{
			"owner": staker.Address, "pool_id": poolID,
		}, staker)
		if cerr != nil {
			if seedHasCode(cerr.Error(), 512) {
				continue // 无可领奖励(新池刚注资)属正常
			}
			return seedStepOutcome{Err: fmt.Errorf("claim rewards %s by %s: %w", s.Key, who, cerr)}
		}
		x.pushTx(cHash, who+" 领奖")
	}
	if x.params.Bool("claimAsset", true) && len(s.Stakers) > 0 {
		staker := r.acct(s.Stakers[0])
		reward := r.acct(s.RewardSymbol)
		if staker != nil && reward != nil {
			aHash, aErr := seedSendSingle(r.mc, seedStakingApp, "ClaimAssetRewards", provider.Args{
				"owner": staker.Address, "pool_id": poolID, "asset": reward.Address,
			}, staker)
			if aErr != nil && !seedHasCode(aErr.Error(), 512) {
				return seedStepOutcome{Err: fmt.Errorf("claim asset rewards %s: %w", s.Key, aErr)}
			}
			if aErr == nil {
				x.pushTx(aHash, "按资产领奖")
			}
		}
	}
	return x.ok("注资+领奖完成", x.txData(nil))
}

func actStkCommission(x *seedActCtx) seedStepOutcome {
	r := x.r
	s := r.stakingSpecOf(x.target)
	if s == nil {
		return x.failf("质押池 %q 不在计划中", x.target)
	}
	admin := r.acct(s.Owner)
	reward := r.acct(s.RewardSymbol)
	poolID := r.stakingPoolID(s.Key)
	if admin == nil || poolID == "" {
		return x.skip("poolId 未知(创建步未提取到)")
	}
	// owner 级佣金认领 + 佣金率变更(变更经 RequestPoolRewardConfig,延迟生效)
	txHash, err := seedSendSingle(r.mc, seedStakingApp, "ClaimPoolCommission", provider.Args{
		"owner": admin.Address, "pool_id": poolID,
	}, admin)
	if err != nil && !seedHasCode(err.Error(), 512) {
		return seedStepOutcome{Err: fmt.Errorf("claim pool commission %s: %w", s.Key, err)}
	}
	if err == nil {
		x.pushTx(txHash, "池佣金已认领")
	}
	newBps := x.params.Uint("newCommissionBps", 400)
	rHash, rErr := seedSendSingle(r.mc, seedStakingApp, "RequestPoolRewardConfig", provider.Args{
		"owner": admin.Address, "pool_id": poolID,
		"config": map[string]any{
			"commission_rate_bps":  newBps,
			"commission_recipient": admin.Address,
		},
	}, admin)
	if rErr != nil {
		return seedStepOutcome{Err: fmt.Errorf("request pool reward config %s: %w", s.Key, rErr)}
	}
	x.pushTx(rHash, fmt.Sprintf("佣金率→%d(延迟生效)", newBps))
	// recipient 级认领(ClaimCommission)
	if reward != nil {
		cHash, cErr := seedSendSingle(r.mc, seedStakingApp, "ClaimCommission", provider.Args{
			"recipient": admin.Address, "pool_id": poolID,
		}, admin)
		if cErr != nil && !seedHasCode(cErr.Error(), 512) {
			return seedStepOutcome{Err: fmt.Errorf("claim commission %s: %w", s.Key, cErr)}
		}
		if cErr == nil {
			x.pushTx(cHash, "recipient 佣金已认领")
		}
	}
	return x.ok("佣金实测完成", x.txData(nil))
}

func actStkReadback(x *seedActCtx) seedStepOutcome {
	r := x.r
	s := r.stakingSpecOf(x.target)
	if s == nil {
		return x.failf("质押池 %q 不在计划中", x.target)
	}
	admin := r.acct(s.Owner)
	poolID := r.stakingPoolID(s.Key)
	if admin == nil || poolID == "" {
		return x.skip("poolId 未知(创建步未提取到)")
	}
	probes := []seedViewProbe{
		{Name: "OwnerPools", Args: provider.Args{"owner": admin.Address, "start": nil, "limit": 10}, Required: true},
		{Name: "PoolMembers", Args: provider.Args{"pool_id": poolID, "start": nil, "limit": 10}, Required: true},
		{Name: "PoolAssetRewards", Args: provider.Args{"pool_id": poolID}, Required: true},
		{Name: "CloseProgress", Args: provider.Args{"pool_id": poolID}},
		{Name: "CommissionSchedule", Args: provider.Args{"pool_id": poolID, "recipient": admin.Address}},
		{Name: "Pool", Args: provider.Args{"pool_id": poolID}, Required: true},
		{Name: "TotalStake", Args: provider.Args{"pool_id": poolID}, Required: true},
		{Name: "PoolTreasuryBalance", Args: provider.Args{"pool_id": poolID}},
		{Name: "CommissionBalance", Args: provider.Args{"pool_id": poolID, "recipient": admin.Address}},
	}
	if len(s.Stakers) > 0 {
		if staker := r.acct(s.Stakers[0]); staker != nil {
			probes = append(probes,
				seedViewProbe{Name: "Position", Args: provider.Args{"owner": staker.Address, "pool_id": poolID}},
				seedViewProbe{Name: "AssetRewards", Args: provider.Args{"owner": staker.Address, "pool_id": poolID}},
			)
		}
	}
	return x.probeViews(seedStakingApp, probes)
}

// seedAdaptSoftAmount 软约束金额自适应(需求书 3.2/3.3):目录默认值只是
// 建议起点,实际值 = min(计划值, 可用额度)。「生成成功优先」——付得起就缩着
// 也要造出来;可用额度连最小值都付不起时返回 0,调用方记 deferred。
// how: planned(原值) / adapted(已收缩,调用方把收缩写进明细) / deferred。
func seedAdaptSoftAmount(want, usable, minMeaningful uint64) (uint64, string) {
	if usable < minMeaningful || usable == 0 {
		return 0, "deferred"
	}
	if want <= usable {
		return want, "planned"
	}
	return usable, "adapted"
}
