// handler/seed_param_consumers_test.go
package handler

import "testing"

// ==================== 参数消费点契约 ====================
// 目录里的每个参数都必须有且只有一个消费点,并显式登记在 seedParamConsumers:
//   plan:xxx  → 由 seedPlanSpecFromActions 写进规格,再被 BuildSeedPlanV2 消费
//   run:xxx   → 由对应动作 handler 在执行期直接读
// 没登记 = 前端渲染了输入框但填了不生效(假控件),必须删掉或补实现。
//
// 2026-11-30 新增本测试的动机:目录里曾有 10 个参数声明了却无人读取,
// 用户填了值既不生效也不报错,属于最坏的一类不一致。

// seedParamConsumers 参数 → 消费点说明。新增参数必须同时在此登记。
var seedParamConsumers = map[string]string{
	// ---------- accounts ----------
	"acct.faucet.count":              "plan:spec.Accounts.Count",
	"acct.faucet.minBalance":         "run:actFaucet",
	"acct.faucet.skipCooldown":       "run:actFaucet",
	"acct.faucet.adminMustSucceed":   "run:actFaucet",
	"acct.did.aliasOptional":         "run:actDid",
	"acct.did.subjectType":           "run:actDid",
	"acct.balance_tiers.tiers":       "plan:spec.Accounts.BalanceTiers",
	"acct.balance_tiers.strategy":    "run:actBalanceTiers",
	"acct.balance_tiers.adminReserve": "run:actBalanceTiers",
	"acct.balance_tiers.onShortfall":  "run:actBalanceTiers",
	"acct.consolidate.keepPerAccount": "run:actConsolidate",
	"acct.consolidate.safetyPercent":  "run:actConsolidate",
	"acct.consolidate.maxAccounts":    "run:actConsolidate",

	// ---------- multisig ----------
	"ms.faucet.minBalance":  "run:actMsFaucet",
	"ms.did.aliasOptional":  "run:actMsDid",
	"ms.create.count":       "plan:spec.Multisig.Count",
	"ms.create.signers":     "plan:spec.Multisig.Signers",
	"ms.create.threshold":   "plan:spec.Multisig.Threshold",
	"ms.create.weightsCustom": "run:actMsCreate",

	// ---------- tokens ----------
	"tok.create.count":    "plan:spec.Tokens.Count",
	"tok.create.decimals": "plan:spec.Tokens.Decimals",
	"tok.mint.mode":       "run:actTokMint",
	"tok.mint.amountPerHolder": "run:actTokMint",
	"tok.mint.totalSupply":     "run:actTokMint",
	"tok.mint.retryMax":        "run:actTokMint",
	"tok.mint.retryWaitSec":    "run:actTokMint",
	"tok.freeze_demo.holder":       "run:actTokFreezeDemo",
	"tok.freeze_demo.ratioPercent": "run:actTokFreezeDemo",
	"tok.freeze_demo.minBalance":   "run:actTokFreezeDemo",

	// ---------- sft ----------
	"sft.create.count": "plan:spec.SFT.Count",
	"sft.slot.slotsPerSft":   "plan:spec.SFT.SlotsPerSft",
	"sft.slot.tokensPerSlot": "plan:spec.SFT.TokensPerSlot",
	"sft.slot.scenarios":     "plan:spec.SFT.Scenarios",
	"sft.slot.holderMode":    "plan:spec.SFT.HolderMode",
	"sft.slot.batchMint":     "run:actSftSlot",
	"sft.slot.maxPerTx":      "run:actSftSlot",
	"sft.post_burn.tokenIndex": "run:actSftPostBurn",
	"sft.post_burn.amount":     "run:actSftPostBurn",
	"sft.post_transfer.tokenIndex": "run:actSftPostTransfer",
	"sft.post_transfer.to":         "run:actSftPostTransfer",
	"sft.post_transfer.amount":     "run:actSftPostTransfer",
	"sft.post_reject_transfer.requireBlocked": "run:actSftPostReject",
	"sft.post_reject_transfer.expectCodes":     "run:actSftPostReject",
	"sft.post_freeze.tokenIndex": "run:actSftPostFreeze",
	"sft.post_merge.fromIndex":   "run:actSftPostMerge",
	"sft.post_merge.toIndex":     "run:actSftPostMerge",

	// ---------- vesting ----------
	"vest.mint_escrow.topUpAdmin": "run:actVestMintEscrow",
	"vest.create.plans":             "plan:spec.Vesting.Plans",
	"vest.create.recipients":        "plan:spec.Vesting.Recipients",
	"vest.create.random":            "plan:spec.Vesting.Random",
	"vest.create.names":             "plan:spec.Vesting.Names",
	"vest.create.total":             "plan:spec.Vesting.Total",
	"vest.create.initial":           "plan:spec.Vesting.Initial",
	"vest.create.cliffSeconds":      "plan:spec.Vesting.CliffSeconds",
	"vest.create.periodSeconds":     "plan:spec.Vesting.PeriodSeconds",
	"vest.create.periods":           "plan:spec.Vesting.Periods",
	"vest.create.startDelaySeconds": "plan:spec.Vesting.StartDelaySeconds",
	"vest.claim.tolerateNoClaimable": "run:actVestClaim",
	"vest.claim.maxWaitSec":           "run:actVestClaim",

	// ---------- vc ----------
	"vc.issue.schemaPrefix":  "run:actVcIssue",
	"vc.issue.schemaCount":   "run:actVcIssue",
	"vc.issue.leaveUncertified": "plan:spec.Accounts.LeaveUncertified",
	"vc.freeze.user":         "run:actVcLifecycle",
	"vc.freeze.schema":       "run:actVcLifecycle",
	"vc.revoke.user":         "run:actVcLifecycle",
	"vc.revoke.schema":       "run:actVcLifecycle",

	// ---------- compliance ----------
	"cmp.credential_id.issuer": "run:actCmpCredentialId",
	"cmp.credential_id.schema": "run:actCmpCredentialId",
	"cmp.create_token.count":   "plan:spec.Tokens.ComplianceCount",
	"cmp.set_mode.mode":         "run:actCmpSetMode",
	"cmp.add_requirement.credentialIds": "run:actCmpAddRequirement",
	"cmp.mint_to_minter.amountHuman":    "run:actCmpMintToMinter",
	"cmp.accept_transfer.amountHuman":   "run:actCmpAcceptTransfer",
	"cmp.accept_transfer.receiver":      "run:actCmpAcceptTransfer",
	"cmp.reject_uncertified.amount":     "run:actCmpRejectUncertified",
	"cmp.reject_uncertified.autoSwapVictim": "run:actCmpRejectUncertified",
	"cmp.reject_uncertified.expectCodes":    "run:actCmpRejectUncertified",

	// ---------- txs ----------
	"tx.mil_transfer.ratioPercent":  "run:actTxMilTransfer",
	"tx.batch_transfer.from":      "run:actTxBatchTransfer",
	"tx.batch_transfer.toCount":   "run:actTxBatchTransfer",
	"tx.batch_transfer.ratioPercent": "run:actTxBatchTransfer",
	"tx.expect_fail.by":         "run:actTxExpectFail",
	"tx.expect_fail.amountMIL":  "run:actTxExpectFail",
	"tx.expect_fail.expectCode": "run:actTxExpectFail",

	// ---------- staking(2026-12-10 批1;stk.readback 无参数) ----------
	"stk.create_pool.pools":           "plan:spec.Staking.Pools",
	"stk.create_pool.poolId":                 "run:actStkCreatePool",

	"tok.approve.from":              "run:actTokApprove",
	"tok.approve.spender":           "run:actTokApprove",
	"tok.approve.amount":            "run:actTokApprove",
	"tok.burn.holder":               "run:actTokBurn",
	"tok.burn.amount":               "run:actTokBurn",
	"tok.metadata.icon":             "run:actTokMetadata",
	"tok.metadata.uri":              "run:actTokMetadata",
	"tok.owner_transfer.victim":     "run:actTokOwnerTransfer",
	"tok.owner_transfer.newOwner":   "run:actTokOwnerTransfer",
	"tok.owner_transfer.abandon":    "run:actTokOwnerTransfer",

	"tok.compliance_admin.victim":   "run:actTokComplianceAdmin",
	"tok.hongbao_create.token":      "run:actTokHongbaoCreate",
	"tok.hongbao_create.expiresInSec": "run:actTokHongbaoCreate",
	"tok.hongbao_life.claimant":     "run:actTokHongbaoLife",
	"tok.schedule_cancel.token":       "run:actTokScheduleCancel",
	"commission.scheme.orderKey":      "run:actCommissionScheme",

	"sft.approve.spender":           "run:actSftApprove",
	"sft.attributes.attribute":      "run:actSftAttributes",
	"sft.authority_transfer.victim": "run:actSftAuthorityTransfer",
	"sft.authority_transfer.newOwner": "run:actSftAuthorityTransfer",

	"soc.follow.follower":           "run:actSocFollow",
	"soc.follow.target":             "run:actSocFollow",
	"soc.sponsor.follower":          "run:actSocSponsor",
	"soc.sponsor.amount":            "run:actSocSponsor",
	"soc.profile.user":              "run:actSocProfile",
	"soc.profile.uri":               "run:actSocProfile",
	"soc.source_app.publisher":      "run:actSocSourceApp",
	"soc.community.joiner":          "run:actSocCommunity",
	"soc.community_admin.adminUser": "run:actSocCommunityAdmin",
	"soc.community_admin.communityDid": "run:actSocCommunityAdmin",
	"soc.hongbao.claimant":          "run:actSocHongbao",
	"soc.hongbao.token":             "run:actSocHongbao",
	"soc.hongbao.expiresInSec":      "run:actSocHongbao",
	"soc.hongbao.communityDid":       "run:actSocHongbao",
	"soc.request_join.applicant":    "run:actSocRequestJoin",
	"soc.request_join.communityDid":  "run:actSocRequestJoin",
	"soc.readback.communityDid":      "run:actSocReadback",

	"idn.keys.user":            "run:actIdnKeys",
	"idn.services.user":        "run:actIdnServices",
	"idn.deactivate.user":      "run:actIdnDeactivate",
	"idn.org_admin.org":        "run:actIdnOrgAdmin",
	"idn.org_admin.deactivate": "run:actIdnOrgAdmin",
	"idn.vc_admin.user":        "run:actIdnVcAdmin",
	"idn.readback_rest.user":   "run:actIdnReadbackRest",

	"acct.ms_admin.ms":        "run:actAcctMsAdmin",
	"acct.vote_init.ms":       "run:actAcctVoteInit",
	"acct.readback_rest.user": "run:actAcctReadbackRest",
	"acct.readback_rest.ms":   "run:actAcctReadbackRest",
	"val.register.consensus":  "run:actValRegister",
	"val.register.selfStake":  "run:actValRegister",
	"val.lifecycle.topUp":     "run:actValLifecycle",
	"val.lifecycle.exit":      "run:actValLifecycle",

	"val.readback.user":       "run:actValReadback",
	"sys.readback.user":       "run:actSysReadback",
	"sys.noop.user":           "run:actSysNoop",
	"stk.create_pool.stakeToken":      "plan:spec.Staking.StakeSymbol",
	"stk.create_pool.rewardToken":     "plan:spec.Staking.RewardSymbol",
	"stk.create_pool.stakers":         "plan:spec.Staking.Stakers",
	"stk.create_pool.stakeAmount":     "plan:spec.Staking.StakeAmount",
	"stk.create_pool.rewardAmount":    "plan:spec.Staking.RewardAmount",
	"stk.create_pool.stakeDelaySec":   "plan:spec.Staking.StakeDelaySec",
	"stk.create_pool.unstakeDelaySec": "plan:spec.Staking.UnstakeDelaySec",
	"stk.create_pool.commissionBps":   "plan:spec.Staking.CommissionBps",
	"stk.lifecycle.closeLast":         "run:actStkLifecycle",
	"stk.stake.cancelPending":         "run:actStkStake",
	"stk.unstake.cancelFirst":         "run:actStkUnstake",
	"stk.unstake.maxWaitSec":          "run:actStkUnstake",
	"stk.rewards.claimAsset":          "run:actStkRewards",
	"stk.commission.newCommissionBps": "run:actStkCommission",
}

// TestSeedCatalogEveryParamHasConsumer 目录里每个参数都必须登记消费点。
func TestSeedCatalogEveryParamHasConsumer(t *testing.T) {
	for _, a := range SeedActionCatalog() {
		for _, p := range a.Params {
			key := a.ID + "." + p.Key
			if _, ok := seedParamConsumers[key]; !ok {
				t.Errorf("%s 未登记消费点——前端会渲染控件但填了不生效;要么补实现,要么删参数", key)
			}
		}
	}
}

// TestSeedParamConsumersNoStale 登记表不得残留目录里已不存在的参数。
func TestSeedParamConsumersNoStale(t *testing.T) {
	idx := seedActionIndex()
	for key := range seedParamConsumers {
		id, pk := seedSplitParamKey(key)
		spec, ok := idx[id]
		if !ok {
			t.Errorf("登记表含未知动作 %q(来自 %s)", id, key)
			continue
		}
		if _, ok := seedActionParam(spec, pk); !ok {
			t.Errorf("登记表含已删除参数 %s", key)
		}
	}
}

// TestSeedParamScopeMatchesConsumer scope 声明必须与消费点一致:
// plan 参数必须由规格派生,run 参数不得出现在规格派生里。
func TestSeedParamScopeMatchesConsumer(t *testing.T) {
	for _, a := range SeedActionCatalog() {
		for _, p := range a.Params {
			key := a.ID + "." + p.Key
			consumer, ok := seedParamConsumers[key]
			if !ok {
				continue // 由上面的测试报
			}
			isPlan := len(consumer) > 5 && consumer[:5] == "plan:"
			if p.Scope == seedScopePlan && !isPlan {
				t.Errorf("%s scope=plan 但消费点是 %q(须为 plan:spec.*)", key, consumer)
			}
			if p.Scope == seedScopeRun && isPlan {
				t.Errorf("%s scope=run 但消费点是 %q(须为 run:*)", key, consumer)
			}
		}
	}
}

// seedSplitParamKey "动作id.参数键" → (动作id, 参数键)。
// 动作 id 里有点(acct.faucet),故按最后一个点切分。
func seedSplitParamKey(key string) (string, string) {
	for i := len(key) - 1; i >= 0; i-- {
		if key[i] == '.' {
			return key[:i], key[i+1:]
		}
	}
	return key, ""
}
