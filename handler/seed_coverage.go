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
// 2026-12-03 基线:363 个方法中约 45 个被覆盖;10 个 app(207 方法)标「待建设」。

var seedCoverageMap = map[string][]string{
	// accounts
	"acct.faucet":              {"account.Create", "token.ClaimFaucet"},
	"acct.did":                 {"identity.Create", "identity.CreateWithAlias", "identity.SetAlias", "identity.AddService", "identity.SetAvatarUri"},
	"acct.balance_tiers":       {"token.Transfer", "token.BalanceOf"},
	"acct.consolidate":         {"token.Transfer", "token.BalanceOf"},
	"ms.pq_owner":              {},
	"ms.faucet":                {"token.ClaimFaucet"},
	"ms.did":                   {"identity.Create", "identity.SetAlias"},
	"ms.create":                {"account.CreateMultisig", "account.ListSigners"},
	// tokens
	"tok.create":               {"token.Create"},
	"tok.mint":                 {"token.Mint", "token.MintBatch"},
	"tok.freeze_demo":          {"token.Freeze", "token.FrozenOf"},
	// sft
	"sft.create":               {"sftoken.CreateSft"},
	"sft.slot":                 {"sftoken.CreateSlot", "sftoken.Mint"},
	"sft.post_burn":            {"sftoken.Burn"},
	"sft.post_transfer":        {"sftoken.Transfer"},
	"sft.post_reject_transfer": {"sftoken.Transfer"},
	"sft.post_freeze":          {"sftoken.Freeze"},
	"sft.post_merge":           {"sftoken.Merge"},
	// vesting
	"vest.mint_escrow":         {"token.Mint"},
	"vest.create":              {"token.CreateVesting"},
	"vest.claim":               {"token.ClaimVesting"},
	// vc
	"vc.issue":                 {"identity.RegisterOrganization", "identity.DiscloseVcAttestation"},
	"vc.freeze":                {"identity.FreezeVcAttestation"},
	"vc.revoke":                {"identity.RevokeVcAttestation"},
	// compliance
	"cmp.credential_id":        {"identity.CredentialId"},
	"cmp.create_token":         {"token.CreateWithCompliance"},
	"cmp.set_mode":             {"token.SetComplianceMode"},
	"cmp.add_requirement":      {"token.AddComplianceRequirement"},
	"cmp.mint_to_minter":       {"token.Mint"},
	"cmp.accept_transfer":      {"token.Transfer"},
	"cmp.reject_uncertified":   {"token.Transfer", "token.Compliance"},
	"cmp.verify_config":        {"token.Compliance"},
	// txs
	"tx.mil_transfer":          {},
	"tx.batch_transfer":        {"token.TransferBatch"},
	"tx.expect_fail":           {},
	// staking(2026-12-10 批1)
	"stk.create_pool": {"staking.CreatePool"},
	"stk.lifecycle":   {"staking.PausePool", "staking.ResumePool", "staking.ClosePool", "staking.SweepPoolResidual"},
	"stk.stake":       {"staking.StakeIntoPool", "staking.CancelPendingStake"},
	"stk.unstake":     {"staking.RequestUnstake", "staking.CancelUnstake", "staking.ClaimPrincipal"},
	"stk.rewards":     {"staking.AccruePoolReward", "staking.ClaimRewards", "staking.ClaimAssetRewards"},
	"stk.commission":  {"staking.ClaimPoolCommission", "staking.RequestPoolRewardConfig", "staking.ClaimCommission"},
	"stk.readback":    {"staking.Pool", "staking.TotalStake", "staking.Position", "staking.AssetRewards", "staking.PoolTreasuryBalance", "staking.CommissionBalance"},
}

type seedCoverageMethod struct {
	Name    string   `json:"name"`
	Kind    string   `json:"kind"`
	Covered bool     `json:"covered"`
	Actions []string `json:"actions"`
}

type seedCoverageApp struct {
	App     string               `json:"app"`
	AppID   uint8                `json:"appId"`
	Total   int                  `json:"total"`
	Covered int                  `json:"covered"`
	Methods []seedCoverageMethod `json:"methods"`
}

type seedCoverageResult struct {
	Total   int               `json:"total"`
	Covered int               `json:"covered"`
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

// seedCoverageReport 与 IDL 元数据做差集,未覆盖置顶。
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
			if covered {
				entry.Covered++
			}
			entry.Methods = append(entry.Methods, seedCoverageMethod{
				Name: ix.Name, Kind: ix.Kind, Covered: covered,
				Actions: append([]string{}, actions...),
			})
		}
		// 未覆盖置顶;同组内 entry 先于 view,再按名字
		sort.SliceStable(entry.Methods, func(i, j int) bool {
			a, b := entry.Methods[i], entry.Methods[j]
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
