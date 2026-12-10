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
			"basis":                    s.CycleBasis,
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
	poolID := ""
	if ids := seedEventHex32s(seedEventsOf(r, txHash)); len(ids) > 0 {
		poolID = ids[0]
	}
	detail := fmt.Sprintf("stake=%s reward=%s 延迟=%d/%ds", s.StakeSymbol, s.RewardSymbol,
		s.StakeDelaySec, s.UnstakeDelaySec)
	if poolID == "" {
		detail += " ⚠ 事件未提取到 poolId,后续动作将跳过"
	}
	return x.txOk(txHash, detail, map[string]any{
		"key": s.Key, "poolId": poolID, "createdAt": seedNowMillis(),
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
	done := 0
	for _, op := range ops {
		txHash, err := seedSendSingle(r.mc, seedStakingApp, op.method, provider.Args{
			"owner": admin.Address, "pool_id": poolID,
		}, admin)
		if err != nil {
			// 已关闭池再 Pause 会报状态类错误:整块按顺序做,失败即止(前面成功的已落报告)
			return seedStepOutcome{Err: fmt.Errorf("%s %s(%s): %w", op.method, s.Key, op.label, err)}
		}
		done++
		_ = x.txOk(txHash, op.label, map[string]any{"op": op.method})
	}
	_ = done
	// 非关闭池记录「保持可用」,关闭池记录收尾完成
	if last {
		return x.ok("生命周期收尾:Pause→Resume→Close→Sweep", nil)
	}
	return x.ok("生命周期演示:Pause→Resume(池保持可用)", nil)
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
		return x.skip("poolId 未知(创建步未提取到)")
	}
	// 占位补建代币只建不铸:执行前按余额自备(失败记警告,链上 513 分级延后兜底)
	if err := seedEnsureTokenBalance(r, s.StakeSymbol, staker, s.StakeAmount); err != nil {
		r.logf("    ⚠ 质押资产自备失败(%s for %s): %v", s.StakeSymbol, who, err)
	}
	if x.params.Bool("cancelPending", true) {
		txHash, err := seedSendSingle(r.mc, seedStakingApp, "StakeIntoPool", provider.Args{
			"owner": staker.Address, "pool_id": poolID, "amount": s.StakeAmount,
		}, staker)
		if err != nil {
			return seedStepOutcome{Err: fmt.Errorf("stake(试单) %s by %s: %w", key, who, err)}
		}
		cycle := uint64(1)
		if u64s := seedEventU64s(seedEventsOf(r, txHash)); len(u64s) > 0 {
			cycle = u64s[len(u64s)-1]
		}
		if cHash, cerr := seedSendSingle(r.mc, seedStakingApp, "CancelPendingStake", provider.Args{
			"owner": staker.Address, "pool_id": poolID, "effective_cycle": cycle,
		}, staker); cerr != nil {
			// 试单取消失败:试单份额已入池待生效、正式份额未质押——整步按失败
			// 落报告(不落幂等键,重跑自动重试),避免双重质押撑爆解押口径
			_ = x.txOk(cHash, "试单取消失败", map[string]any{"warn": cerr.Error()})
			return seedStepOutcome{Err: fmt.Errorf("cancel pending %s by %s: %w(试单已质押,正式份额未质押)", key, who, cerr)}
		} else {
			_ = x.txOk(cHash, "待生效质押已取消", map[string]any{"cycle": cycle})
		}
	}
	txHash, err := seedSendSingle(r.mc, seedStakingApp, "StakeIntoPool", provider.Args{
		"owner": staker.Address, "pool_id": poolID, "amount": s.StakeAmount,
	}, staker)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("stake %s by %s: %w", key, who, err)}
	}
	return x.txOk(txHash, fmt.Sprintf("质押 %d(最小单位)", s.StakeAmount),
		map[string]any{"key": key, "staker": who, "amount": s.StakeAmount, "createdAt": seedNowMillis()})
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
		return x.skip("poolId 未知或质押人不在计划中")
	}
	stakedAt := int64(0)
	if m := r.stepData("stk.stake", x.target); m != nil {
		if n, ok := seedCoerceInt(m["createdAt"]); ok {
			stakedAt = n
		}
	}
	request := func() (string, error) {
		return seedSendSingle(r.mc, seedStakingApp, "RequestUnstake", provider.Args{
			"owner": staker.Address, "pool_id": poolID, "amount": s.StakeAmount,
		}, staker)
	}
	txHash, err := request()
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("request unstake %s by %s: %w", key, who, err)}
	}
	if x.params.Bool("cancelFirst", true) {
		cycle := uint64(1)
		if u64s := seedEventU64s(seedEventsOf(r, txHash)); len(u64s) > 0 {
			cycle = u64s[len(u64s)-1]
		}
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
	_ = x.txOk(txHash, fmt.Sprintf("注资 %d", s.RewardAmount), map[string]any{"amount": s.RewardAmount})
	// 每个 staker 领一次奖励
	for _, who := range s.Stakers {
		staker := r.acct(who)
		if staker == nil {
			continue
		}
		cHash, cerr := seedSendSingle(r.mc, seedStakingApp, "ClaimRewards", provider.Args{
			"owner": staker.Address, "pool_id": poolID,
		}, staker)
		if cerr != nil {
			if seedHasCode(cerr.Error(), 512) {
				continue // 无可领奖励(新池刚注资)属正常
			}
			return seedStepOutcome{Err: fmt.Errorf("claim rewards %s by %s: %w", s.Key, who, cerr)}
		}
		_ = x.txOk(cHash, fmt.Sprintf("%s 领奖", who), map[string]any{"staker": who})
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
				_ = x.txOk(aHash, "按资产领奖", map[string]any{"asset": s.RewardSymbol})
			}
		}
	}
	return x.ok("注资+领奖完成", nil)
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
		_ = x.txOk(txHash, "池佣金已认领", nil)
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
	_ = x.txOk(rHash, fmt.Sprintf("佣金率→%d(延迟生效)", newBps), map[string]any{"newBps": newBps})
	// recipient 级认领(ClaimCommission)
	if reward != nil {
		cHash, cErr := seedSendSingle(r.mc, seedStakingApp, "ClaimCommission", provider.Args{
			"recipient": admin.Address, "pool_id": poolID,
		}, admin)
		if cErr != nil && !seedHasCode(cErr.Error(), 512) {
			return seedStepOutcome{Err: fmt.Errorf("claim commission %s: %w", s.Key, cErr)}
		}
		if cErr == nil {
			_ = x.txOk(cHash, "recipient 佣金已认领", nil)
		}
	}
	return x.ok("佣金实测完成", nil)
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
