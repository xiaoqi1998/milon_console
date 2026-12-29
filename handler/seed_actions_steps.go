// handler/seed_actions_steps.go
package handler

import (
	"fmt"
	"strings"
	"time"

	"github.com/milon-labs/milon-go-sdk/api"
	"github.com/milon-labs/milon-go-sdk/provider"
)

// ==================== 动作实现:目录条目 → 链上调用 ====================
//
// 每条 handler 只负责「一个动作 × 一个目标」的链上语义,**不做容错判定**——
// 错误分级、重试、幂等落键、报告记录全部在 seed_actions_runner.go 统一处理。
// 因此这里可以放心 return 原始链端错误,由执行器按码/文案分流。
//
// 幂等由两种手段共同保证:
//   1. 执行器的动作级幂等键(actions:<id>:<target>)——已完成的步骤不再重复执行
//   2. 各动作自身的链上预读(余额充足、已存在、已持证…),覆盖「状态键与链脱节」

// seedActionHandlers 动作 id → 实现。缺注册的动作在执行器里报「尚未接入」。
var seedActionHandlers = map[string]seedActionFn{
	"acct.faucet":              actFaucet,
	"acct.did":                 actDid,
	"acct.balance_tiers":       actBalanceTiers,
	"acct.consolidate":         actConsolidate,
	"ms.pq_owner":              actMsPqOwner,
	"ms.faucet":                actMsFaucet,
	"ms.did":                   actMsDid,
	"ms.create":                actMsCreate,
	"tok.create":               actTokCreate,
	"tok.mint":                 actTokMint,
	"tok.freeze_demo":          actTokFreezeDemo,
	"sft.create":               actSftCreate,
	"sft.slot":                 actSftSlot,
	"sft.post_burn":            actSftPostBurn,
	"sft.post_transfer":        actSftPostTransfer,
	"sft.post_reject_transfer": actSftPostReject,
	"sft.post_freeze":          actSftPostFreeze,
	"sft.post_merge":           actSftPostMerge,
	"vest.mint_escrow":         actVestMintEscrow,
	"vest.create":              actVestCreate,
	"vest.claim":               actVestClaim,
	"vc.issue":                 actVcIssue,
	"vc.freeze":                actVcFreeze,
	"vc.revoke":                actVcRevoke,
	"cmp.credential_id":        actCmpCredentialID,
	"cmp.create_token":         actCmpCreateToken,
	"cmp.set_mode":             actCmpSetMode,
	"cmp.add_requirement":      actCmpAddRequirement,
	"cmp.mint_to_minter":       actCmpMintToMinter,
	"cmp.accept_transfer":      actCmpAcceptTransfer,
	"cmp.reject_uncertified":   actCmpRejectUncertified,
	"cmp.verify_config":        actCmpVerifyConfig,
	"tx.mil_transfer":          actTxMilTransfer,
	"tx.batch_transfer":        actTxBatchTransfer,
	"tx.expect_fail":           actTxExpectFail,
	"stk.create_pool":          actStkCreatePool,
	"stk.lifecycle":            actStkLifecycle,
	"stk.stake":                actStkStake,
	"stk.unstake":              actStkUnstake,
	"stk.rewards":              actStkRewards,
	"stk.commission":           actStkCommission,
	"stk.readback":             actStkReadback,

	// 批2 token 补全
	"tok.approve":          actTokApprove,
	"tok.burn":             actTokBurn,
	"tok.metadata":         actTokMetadata,
	"tok.owner_transfer":   actTokOwnerTransfer,
	"tok.compliance_admin": actTokComplianceAdmin,
	"tok.hongbao_create":   actTokHongbaoCreate,
	"tok.hongbao_life":     actTokHongbaoLife,
	"tok.readback_rest":    actTokReadbackRest,
	"tok.schedule_cancel":  actTokScheduleCancel,
	"dex.market":           actDexMarket,
	"commission.scheme":    actCommissionScheme,

	// 批2 sftoken 补全
	"sft.split":              actSftSplit,
	"sft.approve":            actSftApprove,
	"sft.attributes":         actSftAttributes,
	"sft.meta":               actSftMeta,
	"sft.authority_transfer": actSftAuthorityTransfer,
	"sft.backfill":           actSftBackfill,
	"sft.readback_slot":      actSftReadbackSlot,
	"sft.readback_rest":      actSftReadbackRest,

	// 批2 social 补全
	"soc.follow":          actSocFollow,
	"soc.sponsor":         actSocSponsor,
	"soc.profile":         actSocProfile,
	"soc.source_app":      actSocSourceApp,
	"soc.community":       actSocCommunity,
	"soc.community_admin": actSocCommunityAdmin,
	"soc.hongbao":         actSocHongbao,
	"soc.request_join":    actSocRequestJoin,
	"soc.readback":        actSocReadback,

	// 批3 identity 补全
	"idn.keys":          actIdnKeys,
	"idn.services":      actIdnServices,
	"idn.deactivate":    actIdnDeactivate,
	"idn.org_admin":     actIdnOrgAdmin,
	"idn.vc_admin":      actIdnVcAdmin,
	"idn.readback_rest": actIdnReadbackRest,

	// 批3 account/validator/system 补全
	"acct.ms_admin":      actAcctMsAdmin,
	"acct.vote_init":     actAcctVoteInit,
	"acct.readback_rest": actAcctReadbackRest,
	"val.register":       actValRegister,
	"val.lifecycle":      actValLifecycle,
	"val.readback":       actValReadback,
	"sys.readback":       actSysReadback,
	"sys.noop":           actSysNoop,
}

// ---------- 计划查询辅助 ----------

// sftSpecOf 按 key 取 SFT 计划。
func (r *seedRunner) sftSpecOf(key string) *SeedSftSpec {
	for i := range r.plan.Sfts {
		if r.plan.Sfts[i].Key == key {
			return &r.plan.Sfts[i]
		}
	}
	return nil
}

// scenarioOf 按场景段取 SFT 场景(场景段可带 #序号;不带 = 第一个)。
func (r *seedRunner) scenarioOf(sftKey, scene string) *SeedScenario {
	s := r.sftSpecOf(sftKey)
	if s == nil {
		return nil
	}
	key, idx := seedParseSlotScene(scene)
	for i := range s.Scenarios {
		if idx == 0 {
			// 非法序号:按场景名原样匹配(交给上层报错)
			if s.Scenarios[i].Key == key {
				return &s.Scenarios[i]
			}
			continue
		}
		if seedScenarioMatches(s.Scenarios[i], key, idx) {
			return &s.Scenarios[i]
		}
	}
	return nil
}

// tokenSpecOf 按符号取代币计划。
func (r *seedRunner) tokenSpecOf(symbol string) *SeedTokenSpec {
	for i := range r.plan.Tokens {
		if r.plan.Tokens[i].Symbol == symbol {
			return &r.plan.Tokens[i]
		}
	}
	return nil
}

// vestSpecOf 按 key 取分配计划。
func (r *seedRunner) vestSpecOf(key string) *SeedVestingSpec {
	for i := range r.plan.Vestings {
		if r.plan.Vestings[i].Key == key {
			return &r.plan.Vestings[i]
		}
	}
	return nil
}

// cmpSpecOf 按符号取合规代币计划。
func (r *seedRunner) cmpSpecOf(symbol string) *SeedComplianceSpec {
	for i := range r.plan.Compliance {
		if r.plan.Compliance[i].Symbol == symbol {
			return &r.plan.Compliance[i]
		}
	}
	return nil
}

// msSpecOf 按名取多签计划。
func (r *seedRunner) msSpecOf(name string) *SeedMultisigSpec {
	for i := range r.plan.Multisig {
		if r.plan.Multisig[i].Name == name {
			return &r.plan.Multisig[i]
		}
	}
	return nil
}

// vcIssuerOf 找签发该用户的 issuer 计划。
func (r *seedRunner) vcIssuerOf(user string) *SeedVcIssuerSpec {
	for i := range r.plan.VcIssuers {
		for _, u := range r.plan.VcIssuers[i].Certifies {
			if u == user {
				return &r.plan.VcIssuers[i]
			}
		}
	}
	return nil
}

// stepData 读已完成步骤的产物 map(供后续动作取 credentialId / vid 等)。
// stepData 读某步骤的产物数据。
// 优先本次运行的 report(内存,新鲜);找不到才回落 state(断点续跑的历史记录)。
// 顺序很重要:state 跨任务持久化,链重置后会残留旧链的值(如已失效的
// credentialId),直接用会让下游动作读到脏数据。
func (r *seedRunner) stepData(actionID, target string) map[string]any {
	if r.rep != nil {
		for i := len(r.rep.rep.Steps) - 1; i >= 0; i-- {
			st := r.rep.rep.Steps[i]
			if st.Action == actionID && st.Target == target && st.Data != nil {
				return st.Data
			}
		}
	}
	key := actionID
	if target != "" {
		key = actionID + ":" + target
	}
	m, _ := r.state.Get(seedActionsModule, key).(map[string]any)
	return m
}

// stepStr 读已完成步骤产物里的字符串字段。
func (r *seedRunner) stepStr(actionID, target, field string) string {
	m := r.stepData(actionID, target)
	if m == nil {
		return ""
	}
	s, _ := m[field].(string)
	return s
}

// ---------- accounts ----------

// actFaucet 领水。flowEnsureFaucet 自带余额预读与冷却容忍;
// adminMustSucceed 决定「admin 领不到」是否升级为致命(后续所有动作都要 admin 付 gas)。
func actFaucet(x *seedActCtx) seedStepOutcome {
	acct := x.acct
	if acct == nil {
		return x.failf("账户 %q 不在计划中", x.target)
	}
	minBal := x.params.Uint("minBalance", 2) * seedMil
	before, err := x.r.mc.BalanceOf(acct.ADR)
	if err != nil && !isAccountNotFoundErr(err.Error()) {
		return seedStepOutcome{Err: fmt.Errorf("查余额 %s: %w", x.target, err)}
	}
	if before >= minBal {
		return x.skip(fmt.Sprintf("余额充足 %d", before))
	}
	step, err := flowEnsureFaucet(x.r.mc, *acct.ADR, acct.SK, acct.PUB)
	if err != nil {
		if x.target == x.r.plan.Admin.Name && x.params.Bool("adminMustSucceed", true) {
			// admin 无 gas → 后续全部动作必然失败,升级为致命
			return seedStepOutcome{Err: fmt.Errorf("admin 领水失败(后续动作无法付 gas): %w", err)}
		}
		return seedStepOutcome{Err: err}
	}
	if step.Skipped {
		// skipCooldown=false 时「被链端拒绝但余额足够」升级为失败(用户要求严格)
		if !x.params.Bool("skipCooldown", true) && containsFaucetRejected(step.Detail) {
			return seedStepOutcome{Err: fmt.Errorf("领水被拒且未允许跳过冷却: %s", step.Detail)}
		}
		return x.skip(step.Detail)
	}
	return x.txOk(step.TxHash, fmt.Sprintf("领水 → %s", step.BalanceAfter),
		map[string]any{"balanceBefore": step.BalanceBefore, "balanceAfter": step.BalanceAfter})
}

// actDid 建 DID。别名被占时按 aliasOptional 决定跳过绑定(别名是装饰性数据)。
func actDid(x *seedActCtx) seedStepOutcome {
	acct := x.acct
	if acct == nil {
		return x.failf("账户 %q 不在计划中", x.target)
	}
	opts := &vcFlowDidOptions{
		Alias:         acct.Alias,
		AvatarURI:     acct.AvatarURL,
		AliasOptional: x.params.Bool("aliasOptional", true),
	}
	subjectType := x.params.Str("subjectType", acct.SubjectType)
	if subjectType == "" {
		subjectType = "Personal"
	}
	step, err := vcFlowEnsureDID(x.r.mc, *acct.ADR, acct.SK, acct.PUB, subjectType, opts)
	if err != nil && opts.AliasOptional && strings.Contains(err.Error(), "Invalid or reserved DID alias") {
		opts.Alias = strings.ToLower(strings.ReplaceAll(acct.Alias, "-", ""))
		step, err = vcFlowEnsureDID(x.r.mc, *acct.ADR, acct.SK, acct.PUB, subjectType, opts)
	}
	if err != nil {
		return seedStepOutcome{Err: err}
	}
	if strings.Contains(step.Detail, "alias occupied") {
		return x.skip("别名 " + acct.Alias + " 已被占用,DID 本体已建成")
	}
	if step.Skipped {
		return x.skip(seedOr(step.Detail, "DID 已存在"))
	}
	return x.txOk(step.TxHash, "DID 已创建", map[string]any{"alias": opts.Alias})
}

// actBalanceTiers 余额档位补差(整块执行:先算 admin 可用额度再统一分配)。
func actBalanceTiers(x *seedActCtx) seedStepOutcome {
	r := x.r
	admin := r.acct("admin")
	tiers := x.params.StrList("tiers", nil)
	if len(tiers) == 0 {
		return x.skip("未选档位")
	}
	adminBal, err := r.mc.BalanceOf(admin.ADR)
	if err != nil {
		adminBal = 0
	}
	reserve := x.params.Uint("adminReserve", 2) * seedMil
	var avail uint64
	if adminBal > reserve {
		avail = adminBal - reserve
	}
	users := r.plan.Users
	targets := make([]uint64, len(users))
	gaps := make([]uint64, len(users))
	for i, spec := range users {
		targets[i] = seedTierTargetMIL(tiers[i%len(tiers)]) * seedMil
		if targets[i] == 0 {
			continue
		}
		a := r.acct(spec.Name)
		bal, berr := r.mc.BalanceOf(a.ADR)
		if berr != nil {
			bal = 0
		}
		if bal < targets[i] {
			gaps[i] = targets[i] - bal
		}
	}
	strategy := x.params.Str("strategy", "sequential")
	var topups []uint64
	if strategy == "even" {
		topups = seedTierSplitEven(avail, gaps)
	} else {
		topups = seedTierSplit(avail, gaps)
	}
	onShort := x.params.Str("onShortfall", "warn_skip")
	shortNotes := []string{}
	var firstErr error
	done := 0
	for i, spec := range users {
		if gaps[i] == 0 {
			continue
		}
		a := r.acct(spec.Name)
		if topups[i] == 0 {
			shortNotes = append(shortNotes, fmt.Sprintf("%s 差 %d", spec.Name, gaps[i]))
			if onShort == "fail" && firstErr == nil {
				firstErr = fmt.Errorf("%s 差额 %d,admin 可用 %d 不足", spec.Name, gaps[i], avail)
			}
			continue
		}
		// 单笔失败不影响其他人:记下来继续
		if _, err := seedSendSingle(r.mc, seedTokenApp, "Transfer", provider.Args{
			"from": admin.Address, "token": api.MILToken.ToBase58(),
			"to": a.Address, "amount": topups[i],
		}, admin); err != nil {
			if seedHasCode(err.Error(), 513) {
				shortNotes = append(shortNotes, spec.Name+" 补差时 513(admin 余额不足)")
				continue
			}
			if firstErr == nil {
				firstErr = fmt.Errorf("补差 %s: %w", spec.Name, err)
			}
			continue
		}
		done++
	}
	if firstErr != nil {
		return seedStepOutcome{Err: firstErr}
	}
	detail := fmt.Sprintf("补差 %d 户", done)
	if len(shortNotes) > 0 {
		detail += fmt.Sprintf(";%d 户额度不足已跳过(%s…)", len(shortNotes), shortNotes[0])
	}
	return x.ok(detail, map[string]any{"toppedUp": done, "shortfall": len(shortNotes)})
}

// seedTierSplitEven 均分:可用额度在缺口户之间平均,取整到最小缺口与额度较小者。
func seedTierSplitEven(avail uint64, gaps []uint64) []uint64 {
	out := make([]uint64, len(gaps))
	need := 0
	for _, g := range gaps {
		if g > 0 {
			need++
		}
	}
	if need == 0 {
		return out
	}
	share := avail / uint64(need)
	for i, g := range gaps {
		if g == 0 {
			continue
		}
		if share >= g {
			out[i] = g
			avail -= g
			continue
		}
		if share < avail {
			out[i] = share
			avail -= share
		}
	}
	return out
}

// actConsolidate 归集管理员 gas(整块执行)。
// 水龙头每地址 1 MIL / 24h,full 规模下管理员约需 4.5 MIL,差额从前几个用户收取,
// 每个用户自留 keepPerAccount。按实时余额计算 → 重跑不会重复收。
func actConsolidate(x *seedActCtx) seedStepOutcome {
	r := x.r
	admin := r.acct("admin")
	if admin == nil {
		return x.failf("admin 账户未派生")
	}
	keep := x.params.Uint("keepPerAccount", 200_000)
	safety := x.params.Int("safetyPercent", 130)
	maxAccounts := int(x.params.Int("maxAccounts", 20))

	// admin 需求 = gas × 安全系数 + 托管出资本金(后者是 2026-12-08 实跑漏算的大头:
	// CreateVesting 要 admin 用 MIL 支付托管总额,10 个计划共 3,300 万)。
	// 安全系数只乘 gas:出资是确定金额,放大只会多收用户的钱。
	need := seedEstimateAdminNeedSafe(r.actPlan, r.plan, safety)
	adminBal, err := r.mc.BalanceOf(admin.ADR)
	if err != nil && !isAccountNotFoundErr(err.Error()) {
		return seedStepOutcome{Err: fmt.Errorf("查 admin 余额: %w", err)}
	}
	if adminBal >= need {
		return x.skip(fmt.Sprintf("管理员 gas 充足(%d ≥ 需 %d)", adminBal, need))
	}

	balances := make([]uint64, len(r.plan.Users))
	for i, u := range r.plan.Users {
		a := r.acct(u.Name)
		if a == nil {
			continue
		}
		if b, berr := r.mc.BalanceOf(a.ADR); berr == nil {
			balances[i] = b
		}
	}
	// 自付预留:合规 owner/minter/victim、互转与批量出资方、SFT 后置持有人
	// 后面还要自己付 gas,归集不能把他们的钱收空(2026-12-08 实跑回归)
	reserves := make([]uint64, len(r.plan.Users))
	for i, u := range r.plan.Users {
		reserves[i] = seedSelfPayReserve(r.plan, u.Name)
	}
	plan := seedConsolidationPlan(need, adminBal, balances, keep, maxAccounts, reserves)

	collected := uint64(0)
	failed := 0
	from := []string{}
	for i, give := range plan {
		if give == 0 {
			continue
		}
		name := r.plan.Users[i].Name
		u := r.acct(name)
		if u == nil {
			continue
		}
		if _, serr := seedSendSingle(r.mc, seedTokenApp, "Transfer", provider.Args{
			"from": u.Address, "token": api.MILToken.ToBase58(),
			"to": admin.Address, "amount": give,
		}, u); serr != nil {
			// 单户失败不影响其它户
			failed++
			r.logf("    ⚠ 归集 %s 失败(跳过): %v", name, truncateErr(serr))
			continue
		}
		collected += give
		from = append(from, name)
	}

	shortfall := uint64(0)
	if need > adminBal+collected {
		shortfall = need - adminBal - collected
		r.logf("    ⚠ 归集后仍缺 %d gas;后续动作会在余额不足时各自延后", shortfall)
	}
	detail := fmt.Sprintf("需 %d / 管理员 %d / 归集 %d(来自 %d 户)", need, adminBal, collected, len(from))
	if failed > 0 {
		detail += fmt.Sprintf(" / %d 户失败", failed)
	}
	if shortfall > 0 {
		detail += fmt.Sprintf(" / 仍缺 %d", shortfall)
	}
	return x.ok(detail, map[string]any{
		"need": need, "adminBalance": adminBal, "collected": collected,
		"from": from, "shortfall": shortfall, "failed": failed,
	})
}

// ---------- multisig ----------

// actMsPqOwner 准备多签账户的 PQ 密钥(链端 2026-11-12 起全 PQ 化)。
func actMsPqOwner(x *seedActCtx) seedStepOutcome {
	if x.r.msSpecOf(x.target) == nil {
		return x.failf("多签 %q 不在计划中", x.target)
	}
	sk, pub, adr, err := seedEnsurePqAccount(x.r.state, x.target)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("pq owner %s: %w", x.target, err)}
	}
	// 每次运行都从持久化密钥恢复账户，保留原计划的 DID 元数据。
	a := seedMergePqAccount(x.r.accts[x.target], x.target, "fndsa512")
	a.SK, a.PUB, a.ADR = sk, &pub, &adr
	a.PublicKey, a.Address = pub.ToBase58(), adr.ToBase58()
	x.r.accts[x.target] = a
	return x.ok("PQ 密钥就绪", map[string]any{"address": a.Address, "publicKey": a.PublicKey})
}

// actMsFaucet 多签账户领水;链上已注册多签时单签被拒(285)→ 交给执行器按幂等分流。
func actMsFaucet(x *seedActCtx) seedStepOutcome {
	acct := x.acct
	if acct == nil {
		return x.failf("多签账户 %q 尚未准备(ms.pq_owner 未跑)", x.target)
	}
	ms := x.r.msSpecOf(x.target)
	if ms != nil && !ms.Faucet {
		return x.skip("计划未开启多签领水")
	}
	minBal := x.params.Uint("minBalance", 2) * seedMil
	if bal, err := x.r.mc.BalanceOf(acct.ADR); err == nil && bal >= minBal {
		return x.skip(fmt.Sprintf("余额充足 %d", bal))
	}
	step, err := flowEnsureFaucet(x.r.mc, *acct.ADR, acct.SK, acct.PUB)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("faucet %s: %w", x.target, err)}
	}
	if step.Skipped {
		return x.skip(step.Detail)
	}
	return x.txOk(step.TxHash, "多签账户领水 → "+step.BalanceAfter, nil)
}

// actMsDid 多签账户建 DID。必须在 ms.create 之前(顺序由目录 requires 保证)。
func actMsDid(x *seedActCtx) seedStepOutcome {
	acct := x.acct
	if acct == nil {
		return x.failf("多签账户 %q 尚未准备(ms.pq_owner 未跑)", x.target)
	}
	ms := x.r.msSpecOf(x.target)
	if ms != nil && !ms.DID {
		return x.skip("计划未开启多签 DID")
	}
	opts := &vcFlowDidOptions{
		Alias:         acct.Alias,
		AliasOptional: x.params.Bool("aliasOptional", true),
	}
	step, err := vcFlowEnsureDID(x.r.mc, *acct.ADR, acct.SK, acct.PUB, "Personal", opts)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("did %s: %w", x.target, err)}
	}
	if strings.Contains(step.Detail, "alias occupied") {
		return x.skip("别名已被占用,DID 本体已建成")
	}
	if step.Skipped {
		return x.skip(seedOr(step.Detail, "DID 已存在"))
	}
	return x.txOk(step.TxHash, "多签 DID 已创建", nil)
}

// actMsCreate 注册多签。先读 ListSigners 判幂等,再建 PQ 签者并提交。
func actMsCreate(x *seedActCtx) seedStepOutcome {
	r := x.r
	acct := r.acct(x.target)
	if acct == nil {
		return x.failf("多签账户 %q 尚未准备(ms.pq_owner 未跑)", x.target)
	}
	ms := r.msSpecOf(x.target)
	if ms == nil {
		return x.failf("多签 %q 不在计划中", x.target)
	}
	/* 参数可覆盖计划的 signers/threshold */
	signers := int(x.params.Int("signers", int64(len(ms.SignerNames))))
	if signers < 2 {
		signers = 2
	}
	threshold := int(x.params.Int("threshold", int64(ms.Threshold)))
	if threshold < 1 {
		threshold = 1
	}
	if threshold > signers {
		threshold = signers
	}

	// 幂等预读:签名者条数与期望一致视为已注册
	if v, err := flowCallView(r.mc, "account", "ListSigners", provider.Args{"owner": acct.Address}); err == nil {
		if seedMultisigSignersReady(signers, seedMultisigViewSigners(v)) {
			return x.skip(fmt.Sprintf("已注册多签(%d 签者)", signers))
		}
	}

	pqKeys, err := seedEnsurePqSigners(r.state, x.target, signers)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("pq signers %s: %w", x.target, err)}
	}
	pubs, err := seedPqSignerPublicKeys(pqKeys)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("pq signers %s: %w", x.target, err)}
	}
	list := make([]any, len(pubs))
	for i := range pubs {
		list[i] = &pubs[i]
	}
	weights := seedMultisigWeights(len(pubs))
	if custom := x.params.IntList("weightsCustom", nil); len(custom) == len(pubs) {
		for i, w := range custom {
			if w >= 1 && w <= 255 {
				weights[i] = uint8(w)
			}
		}
	}
	// 续跑时上轮领水记录可能仍在，但账户余额已耗尽。
	seedEnsureGas(r, acct, seedMil)
	txHash, err := seedSendSingle(r.mc, "account", "CreateMultisig", provider.Args{
		"owner": acct.Address, "signers": map[string]any{"keys": list, "weights": weights}, "threshold": threshold,
	}, acct)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("create multisig %s: %w", x.target, err)}
	}
	names := make([]string, 0, len(pqKeys))
	for _, k := range pqKeys {
		names = append(names, k.Name)
	}
	return x.txOk(txHash, fmt.Sprintf("多签注册 %d-of-%d", threshold, signers), map[string]any{
		"address": acct.Address, "threshold": threshold, "signers": names,
	})
}

// ---------- tokens ----------

// tokenCreateMetadataMap 构造 token.Create / CreateWithCompliance 的 metadata 入参。
func tokenCreateMetadataMap(name, symbol string, decimals uint32, icon, uri string) map[string]any {
	return map[string]any{
		"name": name, "symbol": symbol,
		"decimals": decimals, "icon": icon, "uri": uri,
		"max_supply": nil, // 2026-12-23 起 Metadata 新增必填键 option<u64>,nil 表示不限量
	}
}

// actTokCreate 创建代币(资源账户签指令,admin 付 gas)。
func actTokCreate(x *seedActCtx) seedStepOutcome {
	r := x.r
	spec := r.tokenSpecOf(x.target)
	tok := r.acct(x.target)
	admin := r.acct("admin")
	if spec == nil || tok == nil {
		return x.failf("代币 %q 不在计划中", x.target)
	}
	metadata := tokenCreateMetadataMap(spec.Name, spec.Symbol, uint32(spec.Decimals), spec.IconURL, spec.URI)
	txHash, err := seedSendDual(r.mc, seedTokenApp, "Create", provider.Args{
		"token": tok.Address, "owner": admin.Address, "metadata": metadata,
	}, tok, admin)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("create %s: %w", spec.Symbol, err)}
	}
	return x.txOk(txHash, fmt.Sprintf("%ddp 已创建", spec.Decimals), map[string]any{
		"symbol": spec.Symbol, "name": spec.Name, "address": tok.Address,
		"decimals": spec.Decimals,
	})
}

// actTokMint 铸造分发。按计划持有矩阵预读余额,只补差额(对账式幂等);
// mode 覆盖为 equal/total 时按参数重算目标额度。
func actTokMint(x *seedActCtx) seedStepOutcome {
	r := x.r
	spec := r.tokenSpecOf(x.target)
	tok := r.acct(x.target)
	admin := r.acct("admin")
	if spec == nil || tok == nil {
		return x.failf("代币 %q 不在计划中", x.target)
	}
	want := map[string]uint64{}
	nameOf := map[string]string{}
	mode := x.params.Str("mode", "matrix")
	switch mode {
	case "equal":
		per := x.params.Uint("amountPerHolder", 0)
		if per == 0 {
			return x.skip("mode=equal 但未给 amountPerHolder")
		}
		for name := range spec.MintAmounts {
			a := r.acct(name)
			if a == nil {
				continue
			}
			want[a.Address] = per
			nameOf[a.Address] = name
		}
	case "total":
		raw := x.params.Uint("totalSupply", 0)
		n := uint64(len(spec.MintAmounts))
		if raw == 0 || n == 0 {
			return x.skip("mode=total 但未给 totalSupply 或没有持有人")
		}
		per := raw / n
		if per == 0 {
			return x.skip("总量不足以人均 1")
		}
		for name := range spec.MintAmounts {
			a := r.acct(name)
			if a == nil {
				continue
			}
			want[a.Address] = per
			nameOf[a.Address] = name
		}
	default:
		for name, amount := range spec.MintAmounts {
			a := r.acct(name)
			if a == nil {
				continue
			}
			want[a.Address] = amount
			nameOf[a.Address] = name
		}
	}
	if len(want) == 0 {
		return x.skip("无持有目标")
	}

	// 对账:并发查各持有人链上余额(只读 view,互不依赖)。
	// 串行时每个代币要 ~105 × 557ms ≈ 58 秒,18 个代币累计约 17 分钟纯查询。
	have, err := seedQueryBalances(seedMapKeys(want), seedBalanceQueryConcurrency, func(addr string) (uint64, error) {
		return seedViewU64(r.mc, seedTokenApp, "BalanceOf",
			provider.Args{"token": tok.Address, "account": addr})
	})
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("balance %s: %w", spec.Symbol, err)}
	}
	addrs, amounts := seedMintDiffs(want, have)
	if len(addrs) == 0 {
		return x.skip("余额均已到位")
	}
	retryMax := int(x.params.Int("retryMax", 3))
	retryWait := x.params.Int("retryWaitSec", 5)
	var lastErr error
	var txHash string
	for attempt := 0; attempt <= retryMax; attempt++ {
		if attempt > 0 {
			seedSleepSeconds(retryWait)
		}
		if txHash, lastErr = seedSendSingle(r.mc, seedTokenApp, "MintBatch", provider.Args{
			"token": tok.Address, "recipients": map[string]any{"addresses": addrs, "amounts": amounts},
		}, admin); lastErr == nil {
			minted := map[string]any{}
			for i, a := range addrs {
				n := nameOf[a]
				if n == "" {
					n = shortAddr(a)
				}
				minted[n] = amounts[i]
			}
			return x.txOk(txHash, fmt.Sprintf("补铸 %d 人(合计 %d)", len(addrs), sumU64(amounts)),
				map[string]any{"symbol": spec.Symbol, "holders": minted,
					"amount": sumU64(amounts), "attempts": attempt + 1})
		}
		// 只对瞬态背压重试,其余立即抛出交给执行器分级
		if seedClassifyErr(lastErr.Error()) != seedErrTransient {
			break
		}
		x.r.logf("    ↻ MintBatch 瞬态失败(%d/%d): %v", attempt+1, retryMax, truncateErr(lastErr))
	}
	return seedStepOutcome{Err: fmt.Errorf("mint %s: %w", spec.Symbol, lastErr)}
}

// actTokFreezeDemo 冻结演示:持有量的 ratioPercent% 冻结,已冻结则跳过。
func actTokFreezeDemo(x *seedActCtx) seedStepOutcome {
	r := x.r
	spec := r.tokenSpecOf(x.target)
	tok := r.acct(x.target)
	admin := r.acct("admin")
	if spec == nil || tok == nil {
		return x.failf("代币 %q 不在计划中", x.target)
	}
	holderName := x.params.Str("holder", spec.FreezeDemoUser)
	if holderName == "" {
		return x.skip("未指定冻结演示持币人")
	}
	holder := r.acct(holderName)
	if holder == nil {
		return x.failf("持币人 %q 不在计划中", holderName)
	}
	bal, err := seedViewU64(r.mc, seedTokenApp, "BalanceOf",
		provider.Args{"token": tok.Address, "account": holder.Address})
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("balance %s: %w", spec.Symbol, err)}
	}
	frozen, err := seedViewU64(r.mc, seedTokenApp, "FrozenOf",
		provider.Args{"token": tok.Address, "account": holder.Address})
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("frozen %s: %w", spec.Symbol, err)}
	}
	if frozen > 0 {
		return x.skip(fmt.Sprintf("已冻结 %d", frozen))
	}
	pct := x.params.Int("ratioPercent", 33)
	amt := bal
	if pct > 0 && pct <= 100 {
		amt = bal * uint64(pct) / 100
	}
	minBal := x.params.Uint("minBalance", 3)
	if amt == 0 || bal < minBal {
		return x.skip(fmt.Sprintf("持有量 %d 不足,跳过冻结演示", bal))
	}
	txHash, err := seedSendSingle(r.mc, seedTokenApp, "Freeze", provider.Args{
		"token": tok.Address, "holder": holder.Address, "amount": amt,
	}, admin)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("freeze %s: %w", spec.Symbol, err)}
	}
	return x.txOk(txHash, fmt.Sprintf("冻结 %s %d", holderName, amt),
		map[string]any{"symbol": spec.Symbol, "amount": amt, "holder": holderName})
}

// ---------- sft ----------

// actSftCreate 创建 SFT 集合。先读 SftOwnerOf 判已存在,基线不一致时重建。
func actSftCreate(x *seedActCtx) seedStepOutcome {
	r := x.r
	spec := r.sftSpecOf(x.target)
	res := r.acct(x.target)
	admin := r.acct("admin")
	if spec == nil || res == nil {
		return x.failf("SFT %q 不在计划中", x.target)
	}
	attr := fmt.Sprintf("collection=%s", spec.Key)
	meta := &sftFlowMetadata{
		Name: spec.Name, Symbol: spec.Symbol,
		CoverUrl: spec.CoverURL, Metadata: spec.MetadataURL, Attribute: &attr,
	}
	existing := false
	if v, err := flowCallView(r.mc, sftFlowIdentityApp, "SftOwnerOf",
		provider.Args{"sft": res.Address}); err == nil && flowViewOK(v) {
		existing = true
	}
	if existing {
		return x.skip("链上已存在,复用")
	}
	txHash, err := sftFlowCreateSft(r.mc, *res.ADR, res.SK, res.PUB,
		meta, spec.RoyaltyBps, *admin.ADR, admin.SK, admin.PUB)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("create sft %s: %w", spec.Key, err)}
	}
	return x.txOk(txHash, "SFT 集合已创建", map[string]any{
		"key": spec.Key, "address": res.Address, "sftSymbol": spec.Symbol,
		"royaltyBps": spec.RoyaltyBps,
	})
}

// actSftSlot 建槽位并分发。target 形如 "<sftKey>|<scenarioKey>[#n]"。
// 三段式带断点:①建槽或复用(立即落盘)②从 minted 偏移继续铸造(每笔交易落盘)
// ③收尾返回 tokenIds / txHashes / holder。打包铸造在提交阶段被拒(未落链)时,
// 该包回退逐笔并告警;可能已落链的模糊错不重试。
func actSftSlot(x *seedActCtx) seedStepOutcome {
	r := x.r
	sftKey, scene := seedSplitSceneTarget(x.target)
	spec := r.sftSpecOf(sftKey)
	sc := r.scenarioOf(sftKey, scene)
	admin := r.acct("admin")
	res := r.acct(sftKey)
	if spec == nil || sc == nil || res == nil {
		return x.failf("SFT 场景 %q 不在计划中", x.target)
	}
	sftAddr := parseSeedAddr(res.Address)
	batch, maxPerTx := seedSftMintKnobs(x.params)

	// ① 建槽或复用(有断点则复用断点里的 slotId)
	progKey := seedSlotProgressKey(x.target)
	prog, hasProg := seedSlotProgressLoad(r.state.Get(seedActionsModule, progKey))
	if !hasProg {
		isTransferable := sc.Transferable
		slotRes, err := sftFlowEnsureSlot(r.mc, &sftFlowSlotOptions{
			SlotId:         0,
			Metadata:       seedOverrideFromMap(sc.SlotMeta),
			IsTransferable: &isTransferable,
		}, sftAddr, *admin.ADR, admin.SK, admin.PUB)
		if err != nil {
			return seedStepOutcome{Err: fmt.Errorf("slot %s: %w", x.target, err)}
		}
		if slotRes == nil {
			return x.failf("slot %s: 建槽无返回", x.target)
		}
		prog = seedSlotProgress{SlotId: slotRes.SlotId}
		if slotRes.TxHash != "" {
			prog.TxHashes = append(prog.TxHashes, slotRes.TxHash)
		}
		r.state.Mark(seedActionsModule, progKey, prog)
		r.state.Save()
	}

	// ② 铸造(从断点偏移继续,每笔交易落盘)
	dists := make([]sftFlowDistribution, 0, len(sc.Dists))
	for _, d := range sc.Dists {
		to := r.acct(d.To)
		if to == nil {
			return x.failf("分发对象 %q 不在计划中", d.To)
		}
		dists = append(dists, sftFlowDistribution{To: to.Address, Amount: d.Amount,
			Metadata: seedOverrideFromMap(d.Override)})
	}
	if prog.Minted > len(dists) {
		return x.failf("断点偏移 %d 超出分发数 %d", prog.Minted, len(dists))
	}
	fallback := false
	for _, pk := range seedSftMintPacks(len(dists)-prog.Minted, maxPerTx) {
		lo, hi := prog.Minted+pk[0], prog.Minted+pk[1]
		pack := dists[lo:hi]
		var minted []sftFlowMintResult
		var txHash string
		if batch && !fallback {
			var err error
			minted, txHash, err = sftFlowMintBatch(r.mc, sftAddr, prog.SlotId, pack,
				*admin.ADR, admin.SK, admin.PUB)
			if err != nil {
				// 已提交(txHash 非空)或模糊错 → 可能已落链,不重试,交执行器分级
				if txHash != "" || seedClassifyErr(err.Error()) == seedErrAmbiguous {
					return seedStepOutcome{Err: fmt.Errorf("batch mint %s[%d:%d]: %w", x.target, lo, hi, err)}
				}
				r.logf("    ⚠ 打包铸造被拒,本包回退逐笔: %v", truncateErr(err))
				fallback = true
			}
		}
		if !batch || fallback {
			minted = make([]sftFlowMintResult, 0, len(pack))
			for _, d := range pack {
				one, merr := sftFlowMintOne(r.mc, sftAddr, prog.SlotId, d,
					*admin.ADR, admin.SK, admin.PUB)
				if merr != nil {
					return seedStepOutcome{Err: fmt.Errorf("dist slot %d → %s: %w", prog.SlotId, d.To, merr)}
				}
				minted = append(minted, one)
				txHash = one.TxHash
			}
		}
		for _, m := range minted {
			prog.TokenIds = append(prog.TokenIds, m.TokenId)
		}
		if txHash != "" {
			prog.TxHashes = append(prog.TxHashes, txHash)
		}
		prog.Minted = hi
		r.state.Mark(seedActionsModule, progKey, prog)
		r.state.Save()
	}

	// ③ 收尾
	ids := make([]any, 0, len(prog.TokenIds))
	for _, id := range prog.TokenIds {
		ids = append(ids, id)
	}
	scenKey, scenIdx := seedParseSlotScene(scene)
	holder := ""
	if len(sc.Dists) > 0 {
		holder = sc.Dists[0].To
	}
	first := ""
	if len(prog.TxHashes) > 0 {
		first = prog.TxHashes[0]
	}
	return x.txOk(first, fmt.Sprintf("slot %d transferable=%v tokens=%d", prog.SlotId, sc.Transferable, len(prog.TokenIds)),
		map[string]any{"key": sftKey, "scenario": scenKey, "index": scenIdx,
			"slotId": prog.SlotId, "tokenIds": ids, "transferable": sc.Transferable,
			"holder": holder, "txHashes": prog.TxHashes, "batchMint": batch && !fallback})
}

// actSftPostBurn 烧卡。默认取该槽位最后一个 tokenId(负数下标),与原实现一致。
func actSftPostBurn(x *seedActCtx) seedStepOutcome {
	sftKey, _ := seedSplitSceneTarget(x.target)
	ids := x.r.sftTokenIds(x.target)
	if len(ids) == 0 {
		return x.skip("该槽位无 tokenId,跳过烧卡")
	}
	holder, op := x.r.sftOpAccount(x.target, "burn")
	if holder == nil {
		return x.skip("该槽位无烧卡后置,跳过")
	}
	tid := seedPickTokenId(ids, int(x.params.Int("tokenIndex", -1)))
	amount := x.params.Uint("amount", 1)
	addr := x.r.acct(sftKey).Address
	txHash, err := seedSendSingle(x.r.mc, sftFlowIdentityApp, "Burn", provider.Args{
		"owner": holder.Address, "sft": addr, "token_id": tid, "amount": amount,
	}, holder)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("burn token %d: %w", tid, err)}
	}
	return x.txOk(txHash, fmt.Sprintf("burn token %d by %s", tid, holder.Name),
		map[string]any{"key": sftKey, "tokenId": tid, "by": holder.Name, "op": seedOr(op, "burn")})
}

// actSftPostTransfer 转移:持有人是分发对象(不是 admin);已完成则凭接收方持有作旁证跳过。
func actSftPostTransfer(x *seedActCtx) seedStepOutcome {
	r := x.r
	sftKey, _ := seedSplitSceneTarget(x.target)
	ids := r.sftTokenIds(x.target)
	if len(ids) == 0 {
		return x.skip("该槽位无 tokenId,跳过转移")
	}
	holders, op := r.sftOpAccount(x.target, "transfer")
	if holders == nil {
		return x.skip("该槽位无转移后置,跳过")
	}
	sftAddr := r.acct(sftKey).Address
	holder := holders
	toName := x.params.Str("to", op)
	if toName == "" {
		return x.skip("未指定接收人")
	}
	to := r.acct(toName)
	if to == nil {
		return x.failf("接收人 %q 不在计划中", toName)
	}
	tid := seedPickTokenId(ids, int(x.params.Int("tokenIndex", 0)))
	amount := x.params.Uint("amount", 1)

	// 幂等:持有人份额 0 且接收方已持有 → 上次已转成功
	if bal, err := seedViewU64(r.mc, sftFlowIdentityApp, "BalanceOf", provider.Args{
		"sft": sftAddr, "token_id": tid, "owner": holder.Address,
	}); err == nil && bal == 0 {
		if toBal, terr := seedViewU64(r.mc, sftFlowIdentityApp, "BalanceOf", provider.Args{
			"sft": sftAddr, "token_id": tid, "owner": to.Address,
		}); terr == nil && toBal > 0 {
			return x.skip(fmt.Sprintf("已完成(%s 份额 0、%s 持有)", holder.Name, toName))
		}
	}
	txHash, err := seedSendSingle(r.mc, sftFlowIdentityApp, "Transfer", provider.Args{
		"owner": holder.Address, "sft": sftAddr, "token_id": tid,
		"to": to.Address, "amount": amount,
	}, holder)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("transfer token %d: %w", tid, err)}
	}
	return x.txOk(txHash, fmt.Sprintf("transfer token %d %s→%s ×%d", tid, holder.Name, toName, amount),
		map[string]any{"key": sftKey, "tokenId": tid, "to": toName})
}

// clampSeedVcSchemaCount schemaCount 上限钉死为 1(审查 C3):链端
// RegisterOrganization 不支持追加 schema,>1 会重演 88 条假幂等事故;
// 0/负数原样返回(0 = 用计划值)。双保险:run 参数绕过目录 bounds 也拦得住。
func clampSeedVcSchemaCount(n int) int {
	if n > 1 {
		return 1
	}
	return n
}

// actSftPostReject 断言:不可转移槽位的转移必须被链端拦截。
// 只在计划配了 reject_transfer 后置的槽位上跑(后置归位 F5):
// 曾经对可转移槽也跑并报「已确认被拦截」——假阳性。
func actSftPostReject(x *seedActCtx) seedStepOutcome {
	r := x.r
	sftKey, _ := seedSplitSceneTarget(x.target)
	ids := r.sftTokenIds(x.target)
	if len(ids) == 0 {
		return x.skip("该槽位无 tokenId,跳过拦截实测")
	}
	by, opTo := r.sftOpAccount(x.target, "reject_transfer")
	if by == nil {
		return x.skip("该槽位无拦截后置,跳过")
	}
	toName := x.params.Str("to", opTo)
	if toName == "" {
		return x.skip("未指定接收人")
	}
	to := r.acct(toName)
	if to == nil {
		return x.failf("接收人 %q 不在计划中", toName)
	}
	seedEnsureGas(r, by, 10000)
	sftAddr := r.acct(sftKey).Address
	_, err := seedSendSingle(r.mc, sftFlowIdentityApp, "Transfer", provider.Args{
		"owner": by.Address, "sft": sftAddr, "token_id": ids[0],
		"to": to.Address, "amount": uint64(1),
	}, by)
	if err == nil {
		if x.params.Bool("requireBlocked", true) {
			return x.failf("[%s] 不可转移槽位竟然转移成功——环境异常", x.target)
		}
		return x.ok("转移成功(requireBlocked=false,不视为异常)", nil)
	}
	// 只有不可转移/冻结类错误才算断言通过(审查 D1:曾把任何 err 都当
	// 「已确认拦截」,瞬态错如 verify queue full 也会记成假阳性);
	// 其余裸错上抛,交执行器按错误分级处理(瞬态可重试)。
	expect := x.params.IntList("expectCodes", []int64{1287, 1290})
	if !seedSftTransferBlockedErr(err.Error(), expect) {
		return x.failf("拦截错误码异常(期望 %v): %v", expect, truncateErr(err))
	}
	return x.expected("已确认被链端拦截", map[string]any{
		"key": sftKey, "blocked": true, "code": firstCode(err.Error()),
	})
}

// seedSftTransferBlockedErr 判定 SFT 转移被「不可转移/冻结」类链端规则拦截。
// expectCodes 可由动作参数覆盖(默认 1287 非转移 / 1290 冻结);新版 SDK 的
// simulate 错误可能只有文案无数字码,按文案兜底。
func seedSftTransferBlockedErr(msg string, expectCodes []int64) bool {
	if seedHasCode(msg, seedCodesInt(expectCodes)...) {
		return true
	}
	low := strings.ToLower(msg)
	// 链端实测文案(2026-12-11 full):"amount transfer is disabled for this slot"
	for _, needle := range []string{"not transferable", "non-transferable", "frozen",
		"transfer is disabled", "transfer disabled"} {
		if strings.Contains(low, needle) {
			return true
		}
	}
	return false
}

// actSftPostFreeze 冻结 token(admin 作 freezer)。
func actSftPostFreeze(x *seedActCtx) seedStepOutcome {
	r := x.r
	sftKey, _ := seedSplitSceneTarget(x.target)
	ids := r.sftTokenIds(x.target)
	if len(ids) == 0 {
		return x.skip("该槽位无 tokenId,跳过冻结")
	}
	owner, op := r.sftOpAccount(x.target, "freeze")
	if owner == nil {
		return x.skip("该槽位无冻结后置,跳过")
	}
	admin := r.acct("admin")
	tid := seedPickTokenId(ids, int(x.params.Int("tokenIndex", 0)))
	txHash, err := seedSendSingle(r.mc, sftFlowIdentityApp, "Freeze", provider.Args{
		"freezer": admin.Address, "sft": r.acct(sftKey).Address,
		"token_id": tid, "owner": owner.Address,
	}, admin)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("freeze token %d: %w", tid, err)}
	}
	return x.txOk(txHash, fmt.Sprintf("freeze token %d (owner=%s)", tid, seedOr(op, owner.Name)),
		map[string]any{"key": sftKey, "tokenId": tid})
}

// actSftPostMerge 合并两个 tokenId。
// 2026-12-23 SDK 同步：新版 sftoken IDL 已移除 Merge 指令，本动作直接跳过。
func actSftPostMerge(x *seedActCtx) seedStepOutcome {
	return x.skip("新版 sftoken IDL 已移除 Merge 指令，sft.post_merge 动作跳过")
}

// actSftPostMergeLegacy 旧实现（保留备查，不再被目录引用）。
func actSftPostMergeLegacy(x *seedActCtx) seedStepOutcome {
	sftKey, _ := seedSplitSceneTarget(x.target)
	ids := x.r.sftTokenIds(x.target)
	if len(ids) < 2 {
		return x.skip(fmt.Sprintf("merge 需 ≥2 token,该槽位仅 %d", len(ids)))
	}
	holder, _ := x.r.sftOpAccount(x.target, "merge")
	if holder == nil {
		return x.skip("该槽位无合并后置,跳过")
	}
	from := seedPickTokenId(ids, int(x.params.Int("fromIndex", 0)))
	to := seedPickTokenId(ids, int(x.params.Int("toIndex", 1)))
	txHash, err := seedSendSingle(x.r.mc, sftFlowIdentityApp, "Merge", provider.Args{
		"owner": holder.Address, "sft": x.r.acct(sftKey).Address,
		"from_token_id": from, "to_token_id": to,
	}, holder)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("merge %d→%d: %w", from, to, err)}
	}
	return x.txOk(txHash, fmt.Sprintf("merge %d → %d", from, to),
		map[string]any{"key": sftKey, "from": from, "to": to})
}

// seedSplitSceneTarget 解析 "<sftKey>|<scenarioKey>" 形式的场景级目标。
func seedSplitSceneTarget(target string) (string, string) {
	if i := strings.Index(target, "|"); i >= 0 {
		return target[:i], target[i+1:]
	}
	return target, ""
}

// sftTokenIds 从槽位步骤产物里取该槽的 tokenId 列表(target = "set01|transferable#2")。
func (r *seedRunner) sftTokenIds(target string) []uint64 {
	m := r.stepData("sft.slot", target)
	if m == nil {
		return nil
	}
	raw, _ := m["tokenIds"].([]any)
	// 同一进程内存里的写法也可能是 []any（JSON 往返后一定是 []any）
	out := make([]uint64, 0, len(raw))
	for _, v := range raw {
		if n, ok := seedCoerceInt(v); ok {
			out = append(out, uint64(n))
		}
	}
	return out
}

// sftOpAccount 在槽位的 postOps 里找指定类型的第一条,返回执行账户与配套名(接收人/持有者)。
// 计划里没有该类型 → 返回 nil(调用方记跳过)。不再回退到第一个分发对象:
// 回退会让后置操作跑到不该跑的场景上(F5)。
func (r *seedRunner) sftOpAccount(target, opKind string) (*SeedPlanAccount, string) {
	sftKey, scene := seedSplitSceneTarget(target)
	sc := r.scenarioOf(sftKey, scene)
	if sc == nil {
		return nil, ""
	}
	for _, op := range sc.PostOps {
		if op.Op != opKind {
			continue
		}
		by := r.acct(op.By)
		if by == nil {
			continue
		}
		return by, op.To
	}
	return nil, ""
}

// firstCode 取错误文案里的第一个链端码(无则 0)。
func firstCode(msg string) int {
	if codes := seedCodesIn(msg); len(codes) > 0 {
		return codes[0]
	}
	return 0
}

// seedNowMillis 当前毫秒时间戳(抽出便于测试替换)。
func seedNowMillis() int64 { return time.Now().UnixMilli() }

// seedSleepSeconds 秒级等待(0 或负值立即返回)。
func seedSleepSeconds(sec int64) {
	if sec > 0 {
		time.Sleep(time.Duration(sec) * time.Second)
	}
}

// ---------- vesting ----------

// actVestMintEscrow 托管出资补铸:admin 持币不足 Σ total 时补铸差额。
func actVestMintEscrow(x *seedActCtx) seedStepOutcome {
	r := x.r
	v := r.vestSpecOf(x.target)
	admin := r.acct("admin")
	if v == nil {
		return x.failf("分配计划 %q 不在计划中", x.target)
	}
	tok := r.acct(v.Symbol)
	if tok == nil {
		return x.failf("代币 %q 不在计划中", v.Symbol)
	}
	need := uint64(0)
	for _, rr := range v.Recipients {
		need += rr.Total
	}
	have, err := seedViewU64(r.mc, seedTokenApp, "BalanceOf",
		provider.Args{"token": tok.Address, "account": admin.Address})
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("balance %s: %w", v.Symbol, err)}
	}
	if have >= need {
		return x.skip(fmt.Sprintf("admin 持币 %d 已足额(需 %d)", have, need))
	}
	if !x.params.Bool("topUpAdmin", true) {
		return x.skip(fmt.Sprintf("admin 持币 %d < 需 %d,补铸已关闭", have, need))
	}
	txHash, err := seedSendSingle(r.mc, seedTokenApp, "Mint", provider.Args{
		"token": tok.Address, "to": admin.Address, "amount": need - have,
	}, admin)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("mint %s for vesting: %w", v.Symbol, err)}
	}
	return x.txOk(txHash, fmt.Sprintf("补铸 admin %d", need-have),
		map[string]any{"symbol": v.Symbol, "amount": need - have})
}

// actVestCreate 创建分配计划(start = now + 延迟;同 token 第二笔恒 539 由执行器按幂等分流)。
func actVestCreate(x *seedActCtx) seedStepOutcome {
	r := x.r
	v := r.vestSpecOf(x.target)
	admin := r.acct("admin")
	if v == nil {
		return x.failf("分配计划 %q 不在计划中", x.target)
	}
	tok := r.acct(v.Symbol)
	if tok == nil {
		return x.failf("代币 %q 不在计划中", v.Symbol)
	}
	addrOf := func(name string) string {
		if a := r.acct(name); a != nil {
			return a.Address
		}
		return ""
	}
	recs, _ := seedVestingRecipientsArgs(*v, addrOf)
	startAt := uint64(seedNowMillis()) + v.StartDelaySeconds*1000
	txHash, err := seedSendSingle(r.mc, seedTokenApp, "CreateVesting", provider.Args{
		"creator": admin.Address, "token": tok.Address,
		"start_at_ms": startAt, "recipients": recs,
	}, admin)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("create vesting %s: %w", v.Key, err)}
	}
	vid := ""
	if res, evErr := r.mc.EventsByTxHash(txHash, nil); evErr == nil && res != nil &&
		res.BodyEventsByTxHash != nil {
		vid = seedVestingIdFromEventEntries(res.BodyEventsByTxHash.Events)
	}
	return x.txOk(txHash, fmt.Sprintf("%s × %d 人 vid=%s start=now+%ds",
		v.Symbol, len(v.Recipients), shortAddr(vid), v.StartDelaySeconds), map[string]any{
		"key": v.Key, "symbol": v.Symbol, "token": tok.Address,
		"vid": vid, "recipients": len(v.Recipients),
		"createdAt": seedNowMillis(),
	})
}

// actVestClaim 领取释放。target 形如 "<vestingKey>|<recipientName>"。
func actVestClaim(x *seedActCtx) seedStepOutcome {
	r := x.r
	key, who := seedSplitSceneTarget(x.target)
	v := r.vestSpecOf(key)
	if v == nil {
		return x.failf("分配计划 %q 不在计划中", key)
	}
	if !v.Claim {
		return x.skip("计划未开启领取")
	}
	holder := r.acct(who)
	if holder == nil {
		return x.failf("领取人 %q 不在计划中", who)
	}
	vid := r.stepStr("vest.create", key, "vid")
	if vid == "" {
		return x.skip("vesting_id 未知(创建被 539 容忍且无落盘 vid)")
	}
	// F6:距可领时刻不远就等一下再领,避免每次都落「延后」
	var cliff uint64
	for _, rr := range v.Recipients {
		if rr.Name == who {
			cliff = rr.InitialPeriodSeconds
			break
		}
	}
	createdAt := int64(0)
	if m := r.stepData("vest.create", key); m != nil {
		if n, ok := seedCoerceInt(m["createdAt"]); ok {
			createdAt = n
		}
	}
	maxWait := x.params.Int("maxWaitSec", 240)
	if maxWait > 900 {
		maxWait = 900
	}
	if waitMs := seedVestingClaimWaitMs(createdAt, v.StartDelaySeconds, cliff, maxWait); waitMs > 0 {
		r.logf("    ⏳ %s 等待 %ds 后领取(cliff 未到)", who, waitMs/1000)
		time.Sleep(time.Duration(waitMs) * time.Millisecond)
	}
	claimArgs := provider.Args{"vesting_id": vid, "recipient": holder.Address}
	claimable, err := seedViewU64(r.mc, seedTokenApp, "VestingClaimable", claimArgs)
	if err != nil {
		return x.failf("VestingClaimable: %v", err)
	}
	if claimable == 0 && x.params.Bool("tolerateNoClaimable", true) {
		return seedStepOutcome{Status: seedStepDeferred, Err: fmt.Errorf("VestingClaimable 为 0，等待下个领取窗口")}
	}
	txHash, err := seedSendSingle(r.mc, seedTokenApp, "ClaimVesting", provider.Args{
		"claimant": holder.Address, "vesting_id": vid,
	}, holder)
	if err != nil {
		if seedHasCode(err.Error(), 541) && x.params.Bool("tolerateNoClaimable", true) {
			return seedStepOutcome{Status: seedStepDeferred,
				Err: fmt.Errorf("无可领(cliff 未到): %w", err)}
		}
		return seedStepOutcome{Err: fmt.Errorf("claim vesting %s by %s: %w", key, who, err)}
	}
	x.pushTx(txHash, "ClaimVesting")
	state, err := flowCallView(r.mc, seedTokenApp, "VestingInfo", provider.Args{"vesting_id": vid})
	record, _ := state.(map[string]any)
	remaining, ok := record["remaining_amount"].(uint64)
	if err != nil || !ok {
		return x.failf("VestingInfo 未返回剩余金额: %v", err)
	}
	return x.txOk(txHash, "领取成功", map[string]any{"key": key, "vid": vid, "claimableBefore": claimable, "remainingAfter": remaining})
}

// ---------- vc ----------

// actVcIssue 签发凭证(七步幂等链路,与 /api/tool/vc-issue 共用实现)。
func actVcIssue(x *seedActCtx) seedStepOutcome {
	r := x.r
	vi := r.vcIssuerOf(x.target)
	if vi == nil {
		return x.skip("该用户不在任何 issuer 的签发名单")
	}
	issuer := r.acct(vi.IssuerName)
	user := r.acct(x.target)
	if issuer == nil || user == nil {
		return x.failf("签发方/持证方不在计划中")
	}
	prefix := x.params.Str("schemaPrefix", vi.SchemaPrefix)
	// schemaCount 0/缺省 → 用计划值(与 schemaPrefix 同语义)
	count := clampSeedVcSchemaCount(int(x.params.Int("schemaCount", 0)))
	if count < 1 {
		count = vi.SchemaCount
	}
	if count < 1 {
		count = 1
	}
	seedEnsureGas(r, issuer, seedFaucetMinGas)
	seedEnsureGas(r, user, seedFaucetMinGas)
	items, hashes, err := IssueVcToAccountWithHashes(r.mc, issuer, user, prefix, count, r.logf)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("vc %s→%s: %w", vi.IssuerName, x.target, err)}
	}
	invalid := []string{}
	for _, it := range items {
		if !it.Valid {
			invalid = append(invalid, it.Schema)
		}
	}
	return x.ok(fmt.Sprintf("%d 张凭证(非有效 %v)", len(items), invalid), map[string]any{
		"issuer": vi.IssuerName, "schema": vi.Schema,
		"count": len(items), "invalid": invalid, "txHashes": hashes,
	})
}

// actVcFreeze 冻结凭证。target 形如 "<issuer>|<user>"。
func actVcFreeze(x *seedActCtx) seedStepOutcome {
	return actVcLifecycle(x, "freeze")
}

// actVcRevoke 撤销凭证。target 形如 "<issuer>|<user>"。
func actVcRevoke(x *seedActCtx) seedStepOutcome {
	return actVcLifecycle(x, "revoke")
}

// actVcLifecycle 冻结/撤销共用实现(参数可覆盖计划里 vcLifecycle 的配置)。
func actVcLifecycle(x *seedActCtx, kind string) seedStepOutcome {
	r := x.r
	if x.target == "" {
		return x.skip("计划无生命周期记录")
	}
	issuerName, userName := seedSplitSceneTarget(x.target)
	user := x.params.Str("user", userName)
	issuer := r.acct(issuerName)
	subject := r.acct(user)
	if issuer == nil || subject == nil {
		return x.failf("issuer/subject 不在计划中")
	}
	vi := r.vcIssuerOf(user)
	if vi == nil {
		return x.skip("该用户不在任何 issuer 的签发名单")
	}
	schema := x.params.Str("schema", vi.Schema)
	if r.stepData("vc.issue", user) == nil {
		return x.skip("等待 vc.issue 签发 " + user + " 的凭证")
	}
	switch kind {
	case "freeze":
		credID, cerr := seedVcCredentialID(r.mc, issuer.Address, schema)
		if cerr != nil {
			return seedStepOutcome{Err: cerr}
		}
		txHash, err := seedSendSingle(r.mc, vcFlowIdentityApp, "FreezeVcAttestation", provider.Args{
			"issuer": issuer.Address, "subject": subject.Address, "credential_id": credID,
		}, issuer)
		if err != nil {
			return seedStepOutcome{Err: fmt.Errorf("freeze vc %s→%s: %w", issuerName, user, err)}
		}
		return x.txOk(txHash, "凭证已冻结", map[string]any{
			"issuer": issuerName, "schema": schema, "credentialId": credID,
		})
	case "revoke":
		// 2026-12-23 SDK 同步：RevokeVcAttestation(按 schema) → RevokeVcThrough(按 credential_id + through_serial)。
		credID, cerr := seedVcCredentialID(r.mc, issuer.Address, schema)
		if cerr != nil {
			return seedStepOutcome{Err: cerr}
		}
		serial := seedVcLastSerial(r.mc, subject.Address, credID)
		if serial == 0 {
			return x.skip("未取得有效凭证序列号，等待签发及生命周期回读")
		}
		txHash, err := seedSendSingle(r.mc, vcFlowIdentityApp, "RevokeVcThrough", provider.Args{
			"issuer": issuer.Address, "subject": subject.Address, "credential_id": credID, "through_serial": serial,
		}, issuer)
		if err != nil {
			return seedStepOutcome{Err: fmt.Errorf("revoke vc %s→%s: %w", issuerName, user, err)}
		}
		return x.txOk(txHash, "凭证已撤销", map[string]any{
			"issuer": issuerName, "schema": schema, "credentialId": credID, "throughSerial": serial,
		})
	}
	return x.failf("未知生命周期操作 %q", kind)
}

// ---------- compliance ----------

// actCmpCredentialID 取合规凭证 ID(后续动作据此挂证)。
func actCmpCredentialID(x *seedActCtx) seedStepOutcome {
	r := x.r
	c := r.cmpSpecOf(x.target)
	if c == nil {
		return x.failf("合规代币 %q 不在计划中", x.target)
	}
	issuerName := x.params.Str("issuer", c.IssuerName)
	schema := x.params.Str("schema", c.Schema)
	issuer := r.acct(issuerName)
	if issuer == nil {
		return x.failf("签发方 %q 不在计划中", issuerName)
	}
	v, err := flowCallView(r.mc, vcFlowIdentityApp, "CredentialId", provider.Args{
		"issuer": issuer.Address, "credential_schema": schema,
	})
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("credential id: %w", err)}
	}
	if f, ok := v.(*api.ApiFailure); ok {
		return seedStepOutcome{Err: fmt.Errorf("credential id: %s", f.Message)}
	}
	credID := credentialIDViewText(v)
	if credID == "" {
		return x.failf("credential id: 意外返回或无效 %T", v)
	}
	return x.ok("凭证 ID = "+shortAddr(credID), map[string]any{
		"symbol": c.Symbol, "credentialId": credID, "issuer": issuerName, "schema": schema,
	})
}

// actCmpCreateToken 创建合规代币(挂证创建)。
func actCmpCreateToken(x *seedActCtx) seedStepOutcome {
	r := x.r
	c := r.cmpSpecOf(x.target)
	if c == nil {
		return x.failf("合规代币 %q 不在计划中", x.target)
	}
	tok := r.acct(x.target)
	if tok == nil {
		return x.failf("合规代币账户 %q 不在计划中", x.target)
	}
	// owner 必须是持证用户:链端 CreateWithCompliance 要求 owner(作为接收方)
	// 持有该 schema 的 VC,用 admin 会报
	// 「VC `SeedKyc1` from issuer ... required for token recipient」。
	owner := r.acct(c.CertifiedReceiver)
	if owner == nil {
		return x.failf("合规代币持证所有者 %q 不在计划中", c.CertifiedReceiver)
	}
	if r.stepData("vc.issue", owner.Name) == nil {
		return x.skip("等待 vc.issue 签发 " + c.CertifiedReceiver + " 的凭证")
	}
	credID := r.stepStr("cmp.credential_id", x.target, "credentialId")
	if credID == "" {
		return x.failf("凭证 ID 未知(cmp.credential_id 未完成)")
	}
	metadata := tokenCreateMetadataMap(c.Name, c.Symbol, uint32(c.Decimals), c.IconURL, c.URI)
	txHash, err := seedSendDual(r.mc, seedTokenApp, "CreateWithCompliance", provider.Args{
		"token": tok.Address, "owner": owner.Address,
		"metadata": metadata, "credential_id": credID,
	}, tok, owner)
	if err != nil {
		// 链端把「token(Signer) 地址」当接收方做 VC 校验(错误里 recipient 恒
		// 等于 token 地址),而代币资源账户不可能持证——该指令在 devNet 上
		// 对播种器不可达。登记 Blocker,后续合规链动作(create_token 之后的
		// set_mode/add_requirement/mint_to_minter/accept_transfer)自然级联 skip。
		if strings.Contains(err.Error(), "required for token recipient") {
			return x.skip("Blocker:CreateWithCompliance 把 token(Signer) 地址当接收方做 VC 校验," +
				"代币资源账户不可能持证——该指令 devNet 不可达;后续合规链动作级联跳过")
		}
		return seedStepOutcome{Err: fmt.Errorf("create %s: %w", c.Symbol, err)}
	}
	return x.txOk(txHash, "合规代币已创建(挂证 "+shortAddr(credID)+")", map[string]any{
		"symbol": c.Symbol, "name": c.Name, "address": tok.Address, "decimals": c.Decimals,
	})
}

// actCmpSetMode 设置合规模式。
func actCmpSetMode(x *seedActCtx) seedStepOutcome {
	r := x.r
	c := r.cmpSpecOf(x.target)
	tok := r.acct(x.target)
	if c == nil || tok == nil {
		return x.failf("合规代币 %q 不在计划中", x.target)
	}
	mode := x.params.Str("mode", c.Mode)
	if r.stepData("cmp.create_token", x.target) == nil {
		return x.skip("等待 cmp.create_token 创建合规代币")
	}
	// owner 须是持证收款人(链端校验 role owner signer)
	txHash, err := seedSendSingle(r.mc, seedTokenApp, "SetComplianceMode", provider.Args{
		"token": tok.Address, "mode": mode,
	}, r.cmpOwner(c))
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("set mode %s: %w", mode, err)}
	}
	return x.txOk(txHash, "模式 = "+mode, map[string]any{"symbol": c.Symbol, "mode": mode})
}

// actCmpAddRequirement 添加凭证要求。
func actCmpAddRequirement(x *seedActCtx) seedStepOutcome {
	r := x.r
	c := r.cmpSpecOf(x.target)
	tok := r.acct(x.target)
	if c == nil || tok == nil {
		return x.failf("合规代币 %q 不在计划中", x.target)
	}
	ids := x.params.StrList("credentialIds", nil)
	if r.stepData("cmp.create_token", x.target) == nil {
		return x.skip("等待 cmp.create_token 创建合规代币")
	}
	if len(ids) == 0 {
		if id := r.stepStr("cmp.credential_id", x.target, "credentialId"); id != "" {
			ids = []string{id}
		}
	}
	if len(ids) == 0 {
		return x.failf("凭证 ID 未知(cmp.credential_id 未完成)")
	}
	txHash, err := seedSendSingle(r.mc, seedTokenApp, "AddComplianceRequirement", provider.Args{
		"token": tok.Address, "credential_ids": ids,
	}, r.cmpOwner(c))
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("add requirement: %w", err)}
	}
	return x.txOk(txHash, "凭证要求已添加", map[string]any{
		"symbol": c.Symbol, "credentialIds": ids,
	})
}

// actCmpMintToMinter 铸给合规 minter(按余额对账只补差额)。
func actCmpMintToMinter(x *seedActCtx) seedStepOutcome {
	r := x.r
	c := r.cmpSpecOf(x.target)
	tok := r.acct(x.target)
	if c == nil || tok == nil {
		return x.failf("合规代币 %q 不在计划中", x.target)
	}
	amount := x.params.Uint("amountHuman", 1000) * pow10u64(uint64(c.Decimals))
	holderName := c.MinterUser
	if r.stepData("cmp.create_token", x.target) == nil {
		return x.skip("等待 cmp.create_token 创建合规代币")
	}
	holder := r.acct(holderName)
	if holder == nil {
		return x.failf("minter %q 不在计划中", holderName)
	}
	bal, err := seedViewU64(r.mc, seedTokenApp, "BalanceOf",
		provider.Args{"token": tok.Address, "account": holder.Address})
	if err != nil {
		return seedStepOutcome{Err: err}
	}
	if bal >= amount {
		return x.skip(fmt.Sprintf("minter 余额 %d 已充足", bal))
	}
	// 合规代币的 Mint 须 owner 签名(链端校验 role owner signer)
	txHash, err := seedSendSingle(r.mc, seedTokenApp, "MintBatch", provider.Args{
		"token": tok.Address, "recipients": map[string]any{"addresses": []string{holder.Address}, "amounts": []uint64{amount - bal}},
	}, r.cmpOwner(c))
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("compliance mint: %w", err)}
	}
	return x.txOk(txHash, fmt.Sprintf("铸给 %s %d", holderName, amount-bal), map[string]any{
		"symbol": c.Symbol, "amount": amount - bal, "target": holderName,
	})
}

// actCmpAcceptTransfer 持证用户收款(断言:必须成功)。
func actCmpAcceptTransfer(x *seedActCtx) seedStepOutcome {
	r := x.r
	c := r.cmpSpecOf(x.target)
	tok := r.acct(x.target)
	if c == nil || tok == nil {
		return x.failf("合规代币 %q 不在计划中", x.target)
	}
	receiverName := x.params.Str("receiver", c.CertifiedReceiver)
	if r.stepData("cmp.create_token", x.target) == nil {
		return x.skip("等待 cmp.create_token 创建合规代币")
	}
	receiver := r.acct(receiverName)
	minter := r.acct(c.MinterUser)
	if receiver == nil || minter == nil {
		return x.failf("minter/持证收款人不在计划中")
	}
	bal, err := seedViewU64(r.mc, seedTokenApp, "BalanceOf",
		provider.Args{"token": tok.Address, "account": receiver.Address})
	if err != nil {
		return seedStepOutcome{Err: err}
	}
	if bal > 0 {
		return x.skip(fmt.Sprintf("接收方已有余额 %d", bal))
	}
	amount := x.params.Uint("amountHuman", 100) * pow10u64(uint64(c.Decimals))
	txHash, err := seedSendSingle(r.mc, seedTokenApp, "Transfer", provider.Args{
		"from": minter.Address, "token": tok.Address,
		"to": receiver.Address, "amount": amount,
	}, minter)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("持证用户转账失败(应当成功!): %w", err)}
	}
	return x.txOk(txHash, "持证收款成功", map[string]any{
		"symbol": c.Symbol, "amount": amount, "to": receiverName,
	})
}

// actCmpRejectUncertified 断言:无证用户必须被合规拦截。
// victim 已持证时自动换一个真正无证的用户;全员持证则跳过(记录而非失败)。
func actCmpRejectUncertified(x *seedActCtx) seedStepOutcome {
	r := x.r
	c := r.cmpSpecOf(x.target)
	tok := r.acct(x.target)
	if c == nil || tok == nil {
		return x.failf("合规代币 %q 不在计划中", x.target)
	}
	issuer := r.acct(c.IssuerName)
	minter := r.acct(c.MinterUser)
	if issuer == nil || minter == nil {
		return x.failf("issuer/minter 不在计划中")
	}
	victimName := c.UncertifiedVictim
	hasVc, herr := seedHasValidVc(r.mc, r.acct(victimName).Address, issuer.Address, c.Schema)
	if herr == nil && hasVc {
		if !x.params.Bool("autoSwapVictim", true) {
			return x.failf("victim %s 已持证,autoSwapVictim=false", victimName)
		}
		alt := ""
		for _, u := range r.plan.Users {
			uh, e := seedHasValidVc(r.mc, r.acct(u.Name).Address, issuer.Address, c.Schema)
			if e == nil && !uh {
				alt = u.Name
				break
			}
		}
		if alt == "" {
			return x.skip("全员持证,无法实测无证拦截")
		}
		// 换人重测
		victimName = alt
	}
	victim := r.acct(victimName)
	amount := x.params.Uint("amount", 10)
	_, err := seedSendSingle(r.mc, seedTokenApp, "Transfer", provider.Args{
		"from": minter.Address, "token": tok.Address,
		"to": victim.Address, "amount": amount,
	}, minter)
	if err == nil {
		return x.failf("无证用户 %s 竟然收到合规代币——环境异常!", victimName)
	}
	expect := x.params.IntList("expectCodes", []int64{521, 522})
	// 链端只回文案时数字码提取不到,须用 seedVcRejected 的文案兜底
	// (2026-12-08 实跑:「VC policy required for token recipient」无数字码)
	if !seedHasCode(err.Error(), seedCodesInt(expect)...) && !seedVcRejected(err.Error()) {
		return x.failf("无证拦截错误码异常(期望 %v): %v", expect, truncateErr(err))
	}
	return x.expected(fmt.Sprintf("无证用户 %s 被拦截", victimName), map[string]any{
		"symbol": c.Symbol, "victim": victimName, "code": firstCode(err.Error()), "blocked": true,
	})
}

func seedCodesInt(v []int64) []int {
	out := make([]int, 0, len(v))
	for _, n := range v {
		out = append(out, int(n))
	}
	return out
}

// actCmpVerifyConfig 回读链上合规配置(只读,失败不阻断)。
func actCmpVerifyConfig(x *seedActCtx) seedStepOutcome {
	r := x.r
	c := r.cmpSpecOf(x.target)
	tok := r.acct(x.target)
	if c == nil || tok == nil {
		return x.failf("合规代币 %q 不在计划中", x.target)
	}
	v, err := flowCallView(r.mc, seedTokenApp, "Compliance", provider.Args{"token": tok.Address})
	if err != nil {
		return x.skip("配置回读失败(不影响数据): " + truncateErr(err))
	}
	return x.ok(fmt.Sprintf("链上配置: %v", v), map[string]any{
		"symbol": c.Symbol, "compliance": fmt.Sprint(v),
	})
}

// ---------- txs ----------

// actTxMilTransfer MIL 互转。target 形如 "<from>><to>"。
func actTxMilTransfer(x *seedActCtx) seedStepOutcome {
	r := x.r
	var tr *SeedMilTransfer
	fromName, toName := seedSplitSceneTarget(strings.Replace(x.target, ">", "|", 1))
	for i := range r.plan.Txs.MilTransfers {
		t := &r.plan.Txs.MilTransfers[i]
		if t.From == fromName && t.To == toName {
			tr = t
			break
		}
	}
	if tr == nil {
		return x.skip("该转账对不在计划中")
	}
	src, dst := r.acct(tr.From), r.acct(tr.To)
	if src == nil || dst == nil {
		return x.failf("转账双方不在计划中")
	}
	seedEnsureGas(r, src, 10000)
	bal, err := seedViewU64(r.mc, seedTokenApp, "BalanceOf",
		provider.Args{"token": api.MILToken.ToBase58(), "account": src.Address})
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("查余额 %s: %w", tr.From, err)}
	}
	// 按余额比例转(默认 98%),留 2% 作 gas——devNet 水龙头单次 1 MIL 且有冷却,
	// 转固定 1 MIL 会因前置动作消耗 gas 而恒失败。
	amount := seedRatioAmount(bal, int(x.params.Int("ratioPercent", seedDefaultTransferRatio)))
	if amount == 0 {
		return x.skip(fmt.Sprintf("余额 %d 不足比例转账,跳过", bal))
	}
	txHash, err := seedSendSingle(r.mc, seedTokenApp, "Transfer", provider.Args{
		"from": src.Address, "token": api.MILToken.ToBase58(),
		"to": dst.Address, "amount": amount,
	}, src)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("mil %s→%s: %w", tr.From, tr.To, err)}
	}
	return x.txOk(txHash, fmt.Sprintf("%d MIL", amount/seedMil),
		map[string]any{"from": tr.From, "to": tr.To, "amount": amount})
}

// actTxBatchTransfer MIL 批量转账。
func actTxBatchTransfer(x *seedActCtx) seedStepOutcome {
	r := x.r
	from := x.params.Str("from", r.plan.Txs.BatchFrom)
	src := r.acct(from)
	if src == nil {
		return x.failf("出资方 %q 不在计划中", from)
	}
	tos := []string{}
	count := int(x.params.Int("toCount", 0))
	if count > 0 {
		for i := 0; i < count && i < len(r.plan.Users); i++ {
			tos = append(tos, r.acct(r.plan.Users[i].Name).Address)
		}
	} else {
		for _, n := range r.plan.Txs.BatchTo {
			a := r.acct(n)
			if a != nil {
				tos = append(tos, a.Address)
			}
		}
	}
	if len(tos) == 0 {
		return x.skip("无收款人")
	}
	// 按出资方余额比例均分(默认 98%),留 2% 作 gas;再扣绝对 gas 底线
	// (审查 K9:余额刚够时 2% < 单笔 gas,金额+gas>余额 整批 513)。
	// 原实现固定每笔 1 MIL,余额不足时整批失败(日志:644694 < 5000000)。
	bal, berr := seedViewU64(r.mc, seedTokenApp, "BalanceOf",
		provider.Args{"token": api.MILToken.ToBase58(), "account": src.Address})
	if berr != nil {
		return seedStepOutcome{Err: fmt.Errorf("查余额 %s: %w", from, berr)}
	}
	usable := seedBatchUsableAfterGasFloor(bal, len(tos))
	amounts := seedRatioBatchAmounts(usable,
		int(x.params.Int("ratioPercent", seedDefaultTransferRatio)), len(tos))
	if sumU64(amounts) == 0 {
		return x.skip(fmt.Sprintf("余额 %d 不足批量转账,跳过", bal))
	}
	txHash, err := seedSendSingle(r.mc, seedTokenApp, "TransferBatch", provider.Args{
		"from": src.Address, "token": api.MILToken.ToBase58(),
		"recipients": map[string]any{"addresses": tos, "amounts": amounts},
	}, src)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("batch: %w", err)}
	}
	return x.txOk(txHash, fmt.Sprintf("%s → %d 人", from, len(tos)),
		map[string]any{"from": from, "count": len(tos), "amount": sumU64(amounts)})
}

// actTxExpectFail 断言:该笔交易必须失败且错误码符合预期。
func actTxExpectFail(x *seedActCtx) seedStepOutcome {
	r := x.r
	kind, idx := "", 0
	if i := strings.LastIndex(x.target, ":"); i >= 0 {
		kind = x.target[:i]
		fmt.Sscanf(x.target[i+1:], "%d", &idx)
	}
	var f *SeedFailureSpec
	for i := range r.plan.Txs.Failures {
		cand := &r.plan.Txs.Failures[i]
		// 用 kind 与序号匹配(计划里同 kind 可能多条)
		if cand.Kind == kind {
			if idx < 0 || idx >= len(r.plan.Txs.Failures) {
				f = cand
				break
			}
			if i == idx || f == nil {
				f = cand
			}
			if i == idx {
				break
			}
		}
	}
	if f == nil {
		return x.skip("该预期失败用例不在计划中")
	}
	srcName := x.params.Str("by", f.By)
	src := r.acct(srcName)
	if src == nil {
		return x.failf("发起方 %q 不在计划中", srcName)
	}
	amount := f.Amount
	if a := x.params.Uint("amountMIL", 0); a > 0 {
		amount = a * seedMil
	}
	expect := int(x.params.Int("expectCode", int64(f.ExpectCode)))
	_, err := seedSendSingle(r.mc, seedTokenApp, "Transfer", provider.Args{
		"from": src.Address, "token": api.MILToken.ToBase58(),
		"to": r.acct("admin").Address, "amount": amount,
	}, src)
	if err == nil {
		return x.failf("预期失败交易(%s)竟然成功——环境异常!", f.Detail)
	}
	if !seedExpectCodeMatched(expect, err.Error()) {
		return x.failf("预期错误码 %d 不符: %v", expect, truncateErr(err))
	}
	return x.expected(fmt.Sprintf("预期失败实测 ✓ %s", f.Detail), map[string]any{
		"kind": f.Kind, "expect": expect,
	})
}

// seedPickRejectTarget 为「不可转移拦截实测」挑一个非持有人账号。
// 计划里通常只有 scenario=reject_transfer 才生成 PostOps,其它场景跑该动作时
// 没有现成目标,须自动挑;只有一个账号时无可用目标(转给自己会被 1287 误判)。
func seedPickRejectTarget(plan SeedPlan, holder string) string {
	for _, u := range plan.Users {
		if u.Name != holder {
			return u.Name
		}
	}
	return ""
}

// seedMergePqAccount 用 PQ 密钥更新多签账户,保留原账户的元数据
// (Alias/AliasSuffix/SubjectType/AvatarURL)。
// 回归:曾整体覆盖 r.accts[target] 导致 ms.did 拿到 alias="" suffix=0 → 链端 1037。
func seedMergePqAccount(orig *SeedPlanAccount, name, curve string) *SeedPlanAccount {
	a := &SeedPlanAccount{Name: name, Role: "multisig", Curve: curve}
	if orig != nil {
		a.Role = orig.Role
		if a.Role == "" {
			a.Role = "multisig"
		}
		a.SubjectType = orig.SubjectType
		a.Alias = orig.Alias
		a.AliasSuffix = orig.AliasSuffix
		a.AvatarURL = orig.AvatarURL
	}
	return a
}

// ==================== 转账金额:按余额百分比 ====================
// devNet 水龙头单次 1 MIL + 4h 冷却,跑完前置动作后余额不足以转固定金额。
// 改为按余额的 N%(默认 98)转账,留 2% 作 gas。

// seedRatioAmount 余额 × ratio% (向下取整)。ratio<=0 用默认 98,>100 钳到 100。
func seedRatioAmount(balance uint64, ratio int) uint64 {
	if ratio <= 0 {
		ratio = seedDefaultTransferRatio
	}
	if ratio > 100 {
		ratio = 100
	}
	return balance * uint64(ratio) / 100
}

// seedBatchGasFloor 批量转账的 gas 底线:按打包公式 4000+1428×指令数估,
// 乘 2 倍安全余量(2026-12-08 逐笔回执实测口径)。
func seedBatchGasFloor(recipients int) uint64 {
	return (uint64(4000) + 1428*uint64(recipients)) * 2
}

// seedBatchUsableAfterGasFloor 余额扣除绝对 gas 底线后的可分配金额;
// 余额不足底线时返回 0(不硬抠——发了也 513,不如留给归集)。
func seedBatchUsableAfterGasFloor(balance uint64, recipients int) uint64 {
	floor := seedBatchGasFloor(recipients)
	if balance <= floor {
		return 0
	}
	return balance - floor
}

// seedRatioBatchAmounts 把余额的 ratio% 均分给 n 个收款人。
func seedRatioBatchAmounts(balance uint64, ratio, n int) []uint64 {
	if n <= 0 {
		return nil
	}
	total := seedRatioAmount(balance, ratio)
	out := make([]uint64, n)
	per := total / uint64(n)
	if per == 0 {
		return out
	}
	for i := range out {
		out[i] = per
	}
	// 余数给第一个,避免总额浪费
	out[0] += total - per*uint64(n)
	return out
}

// seedDefaultTransferRatio 默认转账比例(%):留 2% 作 gas。
const seedDefaultTransferRatio = 98

// cmpOwner 合规代币的 owner = 持证收款人(链端要求 owner 持 VC)。
// 用 admin 会报「requires role owner signer」。
func (r *seedRunner) cmpOwner(c *SeedComplianceSpec) *SeedPlanAccount {
	if c != nil {
		if a := r.acct(c.CertifiedReceiver); a != nil {
			return a
		}
	}
	return r.acct("admin")
}
