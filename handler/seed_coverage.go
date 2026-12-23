package handler

import (
	"net/http"
	"sort"
	"strings"

	"milon-api-server/middleware"
	"milon-api-server/types"

	"github.com/gin-gonic/gin"
)

// ==================== 播种器:合约方法覆盖矩阵 ====================
// 静态登记「哪个动作真实调用了哪个 IDL 方法」,与 /api/idl/metadata 实时做差集。
// 只登记实际调用,不乐观登记;单元测试校验动作名与格式,防拼写漂移。
// 验收口径(规格书 7.1):每个方法要么被动作覆盖,要么在 seedCoverageBlockers
// 里写明为什么跑不通;blocker == "pending" 必须为 0。

var seedCoverageMap = map[string][]string{
	// accounts
	"acct.faucet":        {"account.Create", "token.ClaimFaucet"},
	"acct.did":           {"identity.Create", "identity.CreateWithAlias", "identity.SetAlias", "identity.AddService", "identity.SetAvatarUri"},
	"acct.balance_tiers": {"token.Transfer", "token.BalanceOf"},
	"acct.consolidate":   {"token.Transfer", "token.BalanceOf"},
	"ms.pq_owner":        {},
	"ms.faucet":          {"token.ClaimFaucet"},
	"ms.did":             {"identity.Create", "identity.SetAlias"},
	"ms.create":          {"account.CreateMultisig", "account.ListSigners"},
	// tokens
	"tok.create":      {"token.Create"},
	"tok.mint":        {"token.Mint", "token.MintBatch"},
	"tok.freeze_demo": {"token.Freeze", "token.FrozenOf"},
	// sft
	"sft.create":               {"sftoken.CreateSft"},
	"sft.slot":                 {"sftoken.CreateSlot", "sftoken.Mint"},
	"sft.post_burn":            {"sftoken.Burn"},
	"sft.post_transfer":        {"sftoken.Transfer"},
	"sft.post_reject_transfer": {"sftoken.Transfer"},
	"sft.post_freeze":          {"sftoken.Freeze"},
	"sft.post_merge":           {},
	// vesting
	"vest.mint_escrow": {"token.Mint"},
	"vest.create":      {"token.CreateVesting"},
	"vest.claim":       {"token.ClaimVesting"},
	// vc
	"vc.issue":  {"identity.AddCredentialSchema", "identity.DiscloseVcAttestation"},
	"vc.freeze": {"identity.FreezeVcAttestation"},
	"vc.revoke": {"identity.RevokeVcThrough"},
	// compliance
	"cmp.credential_id":      {"identity.CredentialId"},
	"cmp.create_token":       {"token.CreateWithCompliance"},
	"cmp.set_mode":           {"token.SetComplianceMode"},
	"cmp.add_requirement":    {"token.AddComplianceRequirement"},
	"cmp.mint_to_minter":     {"token.Mint"},
	"cmp.accept_transfer":    {"token.Transfer"},
	"cmp.reject_uncertified": {"token.Transfer", "token.Compliance"},
	"cmp.verify_config":      {"token.Compliance"},
	// txs
	"tx.mil_transfer":   {},
	"tx.batch_transfer": {"token.TransferBatch"},
	"tx.expect_fail":    {},
	// staking(2026-12-10 批1)
	"stk.create_pool": {"staking.CreatePool"},
	"stk.lifecycle":   {"staking.PausePool", "staking.ResumePool", "staking.ClosePool", "staking.SweepPoolResidual"},
	"stk.stake":       {"staking.StakeIntoPool", "staking.CancelPendingStake"},
	"stk.unstake":     {"staking.RequestUnstake", "staking.CancelUnstake", "staking.ClaimPrincipal"},
	"stk.rewards":     {"staking.AccruePoolReward", "staking.ClaimDefaultRewards", "staking.ClaimAssetRewards"},
	"stk.commission":  {"staking.ClaimPoolCommission", "staking.RequestPoolRewardConfig", "staking.ClaimCommission"},
	"stk.readback":    {"staking.Pool", "staking.TotalStake", "staking.Position", "staking.AssetRewards", "staking.PoolTreasuryBalance", "staking.CommissionBalance"},

	// ===== 批2 token 补全(2026-12-10) =====
	"tok.approve":          {"token.Approve", "token.TransferFrom", "token.Revoke", "token.BalanceOf"},
	"tok.burn":             {"token.Burn", "token.BalanceOf", "token.FrozenOf"},
	"tok.metadata":         {"token.SetIcon", "token.SetUri", "token.Metadata"},
	"tok.owner_transfer":   {"token.TransferOwner", "token.AbandonOwner", "token.TransferFreezer", "token.AbandonFreezer"},
	"tok.compliance_admin": {"token.RemoveComplianceRequirement", "token.ClearComplianceRequirements", "token.Compliance"},
	"tok.hongbao_create":   {"hongbao.CreateHongbao"},
	"tok.hongbao_life":     {"hongbao.ClaimHongbao", "hongbao.RefundHongbao"},
	"tok.readback_rest":    {"token.TotalSupply", "token.Metadata", "token.Compliance", "token.ApprovalOf", "token.FaucetCooldownRemaining", "hongbao.HongbaoInfo", "hongbao.HongbaoTaskDueMs", "hongbao.HasClaimed", "hongbao.CanClaimHongbao", "hongbao.HongbaoMessage"},

	// ===== 批2 sftoken 补全 =====
	"sft.split":              {"sftoken.Split"},
	"sft.approve":            {"sftoken.Approve", "sftoken.RevokeApproval"},
	"sft.attributes":         {"sftoken.SetSlotMetadata"},
	"sft.meta":               {"sftoken.SetCoverUrl", "sftoken.SetUri"},
	"sft.authority_transfer": {"sftoken.TransferOwner", "sftoken.TransferMintAuthority", "sftoken.TransferUpdateAuthor", "sftoken.TransferFreezeAuthority", "sftoken.TransferRoyaltyRecipient"},
	"sft.backfill":           {}, // Blocker: 指令拒绝用户签名(expected 0 authorizing accounts)
	"sft.readback_slot":      {"sftoken.SlotInfo", "sftoken.SlotMetadata", "sftoken.IsSlotTransferable", "sftoken.SlotOf", "sftoken.BalanceOf", "sftoken.FrozenOf"},
	"sft.readback_rest":      {"sftoken.Token", "sftoken.SftMetadata", "sftoken.RoyaltyInfo", "sftoken.MintAuthority", "sftoken.UpdateAuthor", "sftoken.FreezeAuthority", "sftoken.TotalBalanceOf", "sftoken.TotalSupply"},

	// ===== 批2 social 补全 =====
	"soc.follow":          {"social.Follow", "social.Unfollow", "social.IsFollowing"},
	"soc.sponsor":         {"social.FundFollowSponsor", "social.FollowSponsored", "social.CloseFollowSponsor", "social.FollowSponsorAddress"},
	"soc.profile":         {"social.UpsertSocialProfile", "social.SocialProfile"},
	"soc.source_app":      {"social.RegisterOrigin", "social.AddOriginPublisher", "social.IsOriginPublisher", "social.RemoveOriginPublisher"},
	"soc.community":       {"social.CreateCommunity", "social.JoinCommunity", "social.IsCommunityMember", "social.Community"},
	"soc.community_admin": {"social.UpdateCommunityUri", "social.GrantCommunityAdmin", "social.RevokeCommunityAdmin"},
	"soc.hongbao":         {"hongbao.CreateHongbao", "hongbao.ClaimHongbao"},
	"soc.request_join":    {"social.SetCommunityJoinMode", "social.RequestJoinCommunity", "social.ApproveJoinRequest", "social.LeaveCommunity"},
	"soc.readback":        {"social.IsFollowing", "social.SocialProfile", "social.FollowSponsorAddress", "social.Community", "social.IsCommunityDissolved", "social.IsCommunityAdmin", "social.IsCommunityMember", "social.HasPendingJoinRequest", "social.GetOrigin", "social.IsOriginPublisher", "social.GetReference"},

	// ===== 批3 identity 补全(2026-12-11) =====
	"idn.keys":          {"identity.AddKey", "identity.UpdateKey", "identity.RemoveKey", "identity.Keys"},
	"idn.services":      {"identity.AddService", "identity.UpdateService", "identity.RemoveService", "identity.Services"},
	"idn.deactivate":    {},
	"idn.org_admin":     {},
	"idn.vc_admin":      {"identity.UnfreezeVcAttestation", "identity.RemoveVcDisclosure"},
	"idn.readback_rest": {"identity.Core", "identity.Document", "identity.KeyIndex", "identity.Keys", "identity.ServiceIndex", "identity.Services", "identity.Alias", "identity.Avatar", "identity.UpdatedAt", "identity.CredentialId", "identity.CredentialDefinition", "identity.NameBinding"},

	// ===== 批3 account 补全 =====
	"acct.ms_admin":      {"account.AddSigner", "account.SetSignerWeight", "account.RemoveSigner", "account.SetThreshold", "account.ListSigners"},
	"acct.vote_init":     {"account.VoteInit", "account.Vote", "account.GetVote"},
	"acct.readback_rest": {"account.GetAccount", "account.ResolveSigners", "account.ListActiveVotes", "account.ListSigners"},

	// ===== 批3 validator / system =====
	"val.register":  {"validator.RegisterValidator"}, // Blocker: 须经典曲线 BLS 密钥
	"val.lifecycle": {"validator.TopUpSelfStake", "validator.ExitValidator", "validator.RequestPoolRewardConfig", "validator.ClaimPoolCommission", "validator.SweepPoolResidual"},
	"val.readback":  {"validator.ValidatorProfile", "validator.ValidatorForOwner", "validator.RegisteredValidators", "validator.CurrentValidatorPools", "validator.ValidatorMemberships", "validator.ValidatorSelfStake", "validator.ValidatorProposalActivity"},
	"sys.readback":  {"system.UpgradeStatus", "system.ProposalHistory", "system.AvailableMethods"},
	"sys.noop":      {}, // Blocker: 指令拒绝用户签名
}

// seedCoverageBlockers 未覆盖方法的归因登记(验收 7.1:blocker == "pending" 必须为 0)。
// 键为 "app.Method";每个方法要么被动作覆盖,要么在此写明为什么跑不通。
// 分类:chain_bootstrap_only / requires_validator_role / requires_zk_circuit /
// sdk_idl_missing / no_signer_accepted / pq_key_required / env_not_supported / not_implemented
var seedCoverageBlockers = map[string]string{
	// system:引导阶段专用(链创世时一次性,运行期不可调)
	"system.BootstrapChainParams":            "chain_bootstrap_only",
	"system.BootstrapEpochClock":             "chain_bootstrap_only",
	"system.BootstrapRegisteredValidatorSet": "chain_bootstrap_only",
	"system.BootstrapValidatorSetConfig":     "chain_bootstrap_only",
	"system.CommitBlockSeed":                 "chain_bootstrap_only",
	// system:治理须验证人签名授权
	"system.Propose":       "requires_validator_role",
	"system.ProposeParams": "requires_validator_role",
	"system.Vote":          "requires_validator_role",
	"system.Cancel":        "requires_validator_role",
	"system.CloseVote":     "requires_validator_role",
	"system.Noop":          "no_signer_accepted",
	// validator:须经典曲线 BLS/ed25519 公钥(播种器账户恒 fndsa512)
	"validator.RegisterValidator": "pq_key_required",
	// keyless:devNet 未开放(2125 ZkAuthenticationDisabled)
	// funds:奖励预算由治理划拨,普通账户无入口
	"funds.ClaimOperatorReward": "requires_validator_role",
	"funds.OperatorReward":      "requires_validator_role",
	"funds.RewardReserve":       "requires_validator_role",
	"funds.StandardFeeSplit":    "requires_validator_role",
	// commission:商家/催收角色语义,devNet 无商家主体
	"commission.ClaimPromoter": "env_not_supported",
	"commission.PayCollection": "env_not_supported",
	// token:红包方法已随 2026-12-11 gosdk 同步迁到独立 hongbao app
	// token:未实现(需持证人或 SFT 前置,批4)
	"token.CreateWithCompliance":       "not_implemented",
	"token.DiscloseTokenVcAttestation": "not_implemented",
	"token.Unfreeze":                   "not_implemented",
	// sftoken:未实现(批4)
	"sftoken.SetSlotTransferable": "not_implemented",
	"sftoken.TransferFrom":        "not_implemented",
	"sftoken.Unfreeze":            "not_implemented",
	"sftoken.ApprovalOf":          "not_implemented",
	"sftoken.CreateSlot":          "not_implemented",
	// social:复数移除方法(IDL 改名,批4);红包 view 挂 hongbao app
	"social.RemoveCommunityMembers": "not_implemented",
	// hongbao:凭证/SFT 红包与资格查询(批4)
	"hongbao.CanClaimHongbao": "not_implemented",
	// ===== 批4 未实现动作的方法归因(规格书 7.1:每个方法必须有归属) =====
	"dex.AddLiquidity":                  "not_implemented",
	"dex.BatchCancel":                   "not_implemented",
	"dex.CancelByClientOrderId":         "not_implemented",
	"dex.CancelOrder":                   "not_implemented",
	"dex.CreateAmmPool":                 "not_implemented",
	"dex.CreateMarket":                  "not_implemented",
	"dex.DiscloseMarketVcAttestation":   "not_implemented",
	"dex.InitializeAmmPool":             "not_implemented",
	"dex.InitializeMarketDid":           "not_implemented",
	"dex.PlaceLimitOrder":               "not_implemented",
	"dex.RemoveLiquidity":               "not_implemented",
	"dex.SetAmmStatus":                  "not_implemented",
	"dex.SetMarketStatus":               "not_implemented",
	"dex.SwapExactIn":                   "not_implemented",
	"dex.AmmLpBalance":                  "not_implemented",
	"dex.AmmPoolInfo":                   "not_implemented",
	"dex.AmmSwapEnabled":                "not_implemented",
	"dex.BestBidAsk":                    "not_implemented",
	"dex.MarketInfo":                    "not_implemented",
	"dex.OrderInfoView":                 "not_implemented",
	"dex.OrderbookDepth":                "not_implemented",
	"dex.OrdersAtLevel":                 "not_implemented",
	"dex.VaultLiability":                "not_implemented",
	"demo.BatchCredit":                  "not_implemented",
	"demo.ClaimSponsoredScore":          "not_implemented",
	"demo.DrawBytes32":                  "not_implemented",
	"demo.DrawRange":                    "not_implemented",
	"demo.DrawU64":                      "not_implemented",
	"demo.ForwardOrderInbound":          "not_implemented",
	"demo.InitDex":                      "not_implemented",
	"demo.InitPool":                     "not_implemented",
	"demo.OpenGasSponsorPool":           "not_implemented",
	"demo.OpenOrder":                    "not_implemented",
	"demo.PayOrder":                     "not_implemented",
	"demo.RejectOrderInbound":           "not_implemented",
	"demo.ScheduleWake":                 "not_implemented",
	"demo.SetLabel":                     "not_implemented",
	"demo.SetScore":                     "not_implemented",
	"demo.SetTierCap":                   "not_implemented",
	"demo.SettleOrder":                  "not_implemented",
	"demo.SplitOrderInbound":            "not_implemented",
	"demo.EchoMode":                     "not_implemented",
	"demo.LabelChangesOf":               "not_implemented",
	"demo.LabelOf":                      "not_implemented",
	"demo.LabelTotal":                   "not_implemented",
	"demo.OrderBalance":                 "not_implemented",
	"demo.OrderLastInbound":             "not_implemented",
	"demo.OrderVault":                   "not_implemented",
	"demo.ScheduledWakeCount":           "not_implemented",
	"demo.ScoreOf":                      "not_implemented",
	"demo.SpecialTypes":                 "not_implemented",
	"demo.SponsorPoolOf":                "not_implemented",
	"demo.TierCapDetail":                "not_implemented",
	"demo.TierCapOf":                    "not_implemented",
	"commission.CreateCollection":       "not_implemented",
	"commission.DestroyCollection":      "not_implemented",
	"commission.RefundOrder":            "not_implemented",
	"commission.SettleOrder":            "not_implemented",
	"commission.StopCollection":         "not_implemented",
	"commission.CollectionOrder":        "not_implemented",
	"commission.CollectionOrderId":      "not_implemented",
	"commission.CollectionScheme":       "not_implemented",
	"commission.Order":                  "not_implemented",
	"commission.OrderId":                "not_implemented",
	"commission.OrderOverview":          "not_implemented",
	"commission.QuoteCommission":        "not_implemented",
	"system.ProposalOutcome":            "env_not_supported",
	"account.AddSignerByAddress":        "not_implemented",
	"account.AddSigners":                "not_implemented",
	"account.AddSignersByAddress":       "not_implemented",
	"account.EnsureAccount":             "not_implemented",
	"token.VestingClaimable":            "not_implemented",
	"token.VestingInfo":                 "not_implemented",
	"identity.DisclosedVcs":             "not_implemented",
	"identity.Key":                      "not_implemented",
	"identity.Service":                  "not_implemented",
	"sftoken.SftOwnerOf":                "not_implemented",
	"validator.BootstrapValidatorRules": "chain_bootstrap_only",
	"validator.FreezeValidatorEpoch":    "requires_validator_role",
	"validator.RecordValidatorActivity": "requires_validator_role",
	"validator.SettleValidatorEpoch":    "requires_validator_role",
	"social.CancelJoinRequest":          "not_implemented",
	"social.DissolveCommunity":          "not_implemented",
	"social.RejectJoinRequest":          "not_implemented",
	"social.RetireReference":            "not_implemented",
	"social.TransferCommunityOwner":     "not_implemented",
	"social.UpsertReference":            "not_implemented",
	"social.FollowSponsor":              "not_implemented",
	// ===== 2026-12-23 SDK 同步：新版 IDL 新增方法(暂未接播种动作) =====
	"commission.BindCollectionSft":         "not_implemented",
	"commission.ClaimRecipient":            "not_implemented",
	"commission.CollectionSftReceived":     "not_implemented",
	"dex.AddMarketDidKey":                  "not_implemented",
	"funds.AppRewardBudget":                "requires_validator_role",
	"identity.CredentialMetadata":          "not_implemented",
	"identity.CredentialSchemas":           "not_implemented",
	"identity.DisclosedCredentialIds":      "not_implemented",
	"identity.HasValidCredential":          "not_implemented",
	"identity.RemoveAlias":                 "not_implemented",
	"identity.UpdateCredentialSchema":      "not_implemented",
	"identity.UpdateKeyLabel":              "not_implemented",
	"identity.VcAttestation":               "not_implemented",
	"identity.VcLifecycle":                 "not_implemented",
	"sftoken.AbandonFreezeAuthority":       "not_implemented",
	"sftoken.AbandonMintAuthority":         "not_implemented",
	"sftoken.AbandonUpdateAuthority":       "not_implemented",
	"sftoken.ActiveSlotBalanceOf":          "not_implemented",
	"sftoken.IsSlotActive":                 "not_implemented",
	"sftoken.LockSlotPolicy":               "not_implemented",
	"sftoken.MintBatch":                    "not_implemented",
	"sftoken.MintMore":                     "not_implemented",
	"sftoken.SetSlotMintLimit":             "not_implemented",
	"sftoken.SetTokenMetadata":             "not_implemented",
	"sftoken.SlotBalanceOf":                "not_implemented",
	"sftoken.SlotPolicy":                   "not_implemented",
	"sftoken.SlotTotalMinted":              "not_implemented",
	"sftoken.SlotTotalSupply":              "not_implemented",
	"sftoken.TokenInfo":                    "not_implemented",
	"social.CleanupJoinRequests":           "not_implemented",
	"social.CloseCommunityFollowSponsor":   "not_implemented",
	"social.DisableOriginPublishing":       "not_implemented",
	"social.EnableOriginPublishing":        "not_implemented",
	"social.EnsureFollowerCredential":      "not_implemented",
	"social.FreezeCommunity":               "not_implemented",
	"social.FundCommunityFollowSponsor":    "not_implemented",
	"social.JoinByInvitation":              "not_implemented",
	"social.MeetsCommunitySlotRequirement": "not_implemented",
	"social.SetCommunitySlotRequirement":   "not_implemented",
	"social.TransferOriginOwner":           "not_implemented",
	"staking.PoolAssetRewards":             "not_implemented",
	"system.DeliverEvent":                  "not_implemented",
	"system.EpochClock":                    "not_implemented",
	"system.RunScheduledTask":              "not_implemented",
	"token.CancelScheduledTransfer":        "not_implemented",
	"token.ClaimPendingBalance":            "not_implemented",
	"token.CumulativeSupply":               "not_implemented",
	"token.FreezeLimit":                    "not_implemented",
	"token.PendingBalance":                 "not_implemented",
	"token.RemoveTokenVcDisclosure":        "not_implemented",
	"token.ScheduleTransfer":               "not_implemented",
	"token.ScheduledTransfer":              "not_implemented",
	"validator.FinalizeRetiredPool":        "not_implemented",
}

type seedCoverageMethod struct {
	Name    string   `json:"name"`
	Kind    string   `json:"kind"`
	Covered bool     `json:"covered"`
	Blocker string   `json:"blocker,omitempty"`
	Actions []string `json:"actions"`
}

type seedCoverageApp struct {
	App     string               `json:"app"`
	AppID   uint8                `json:"appId"`
	Total   int                  `json:"total"`
	Covered int                  `json:"covered"`
	Blocked int                  `json:"blocked"`
	Methods []seedCoverageMethod `json:"methods"`
}

type seedCoverageResult struct {
	Total   int               `json:"total"`
	Covered int               `json:"covered"`
	Blocked int               `json:"blocked"`
	Pending int               `json:"pending"` // 未覆盖且无 blocker 归因(验收要求 0)
	Apps    []seedCoverageApp `json:"apps"`
}

// splitMethodRef 把 "app.Method" 拆成两段。
func splitMethodRef(s string) [2]string {
	if i := strings.Index(s, "."); i >= 0 {
		return [2]string{s[:i], s[i+1:]}
	}
	return [2]string{s, ""}
}

// seedCoverageIndex 反查:app → method → 覆盖它的动作列表。
func seedCoverageIndex() map[string]map[string][]string {
	idx := map[string]map[string][]string{}
	for action, methods := range seedCoverageMap {
		for _, m := range methods {
			ref := splitMethodRef(m)
			if idx[ref[0]] == nil {
				idx[ref[0]] = map[string][]string{}
			}
			idx[ref[0]][ref[1]] = append(idx[ref[0]][ref[1]], action)
		}
	}
	for _, byMethod := range idx {
		for m := range byMethod {
			sort.Strings(byMethod[m])
		}
	}
	return idx
}

// seedCoverageReport 与 IDL 元数据做差集:covered / blocker 归因 / pending。
func seedCoverageReport(idlApps []idlAppMeta) seedCoverageResult {
	idx := seedCoverageIndex()
	out := seedCoverageResult{Apps: make([]seedCoverageApp, 0, len(idlApps))}
	for _, app := range idlApps {
		entry := seedCoverageApp{
			App: app.Name, AppID: app.AppID,
			Total:   len(app.Instructions),
			Methods: make([]seedCoverageMethod, 0, len(app.Instructions)),
		}
		for _, ix := range app.Instructions {
			actions := idx[app.Name][ix.Name]
			covered := len(actions) > 0
			blocker := ""
			if covered {
				entry.Covered++
			} else {
				blocker = seedCoverageBlockers[app.Name+"."+ix.Name]
				if blocker != "" {
					entry.Blocked++
				} else {
					out.Pending++
				}
			}
			entry.Methods = append(entry.Methods, seedCoverageMethod{
				Name: ix.Name, Kind: ix.Kind, Covered: covered,
				Blocker: blocker,
				Actions: append([]string{}, actions...),
			})
		}
		// 未覆盖且无归因置顶,再按 covered/kind/name
		sort.SliceStable(entry.Methods, func(i, j int) bool {
			a, b := entry.Methods[i], entry.Methods[j]
			aPending := !a.Covered && a.Blocker == ""
			bPending := !b.Covered && b.Blocker == ""
			if aPending != bPending {
				return aPending
			}
			if a.Covered != b.Covered {
				return !a.Covered
			}
			if a.Kind != b.Kind {
				return a.Kind == "entry"
			}
			return a.Name < b.Name
		})
		out.Total += entry.Total
		out.Covered += entry.Covered
		out.Blocked += entry.Blocked
		out.Apps = append(out.Apps, entry)
	}
	sort.Slice(out.Apps, func(i, j int) bool { return out.Apps[i].AppID < out.Apps[j].AppID })
	return out
}

// SeedCoverage 返回覆盖矩阵(GET /api/tool/seed/coverage)。
func (h *SeedJobHandler) SeedCoverage(c *gin.Context) {
	mc := middleware.ClientFrom(c)
	if mc == nil {
		c.PureJSON(http.StatusInternalServerError, types.ErrorResponse(types.ERR_SDK_ERROR, "no active network client", nil))
		return
	}
	allPd := mc.GetAllPd()
	apps := make([]idlAppMeta, 0, len(allPd))
	for name, pd := range allPd {
		apps = append(apps, buildAppMeta(name, pd))
	}
	c.PureJSON(http.StatusOK, types.SuccessResponse(seedCoverageReport(apps), "ok"))
}
