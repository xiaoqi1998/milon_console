package handler

// ==================== 体检中心:L3 业务不变量(只读) ====================
// 不变量检查不依赖 scan 索引的字段对账,而是校验「数据自身必须成立的恒等式」:
//   - token  守恒:总供应 == Σ 持仓(holder_list 全量分页 ≤ 50)
//   - vesting 恒等式:VestingInfo 会计恒等式 + 链上 VestingClaimable vs 独立 oracle
//   - sft    聚合:TotalSupply == Σ holder_list 的 total_value
//   - compliance 配置:合规代币必须有有效 mode(All/Any) 且 requirements 非空
//   - event  状态抽样:抽检交易在链上处于合法状态(终态 success/failed;pending 记警告)
//   - approval 读一致性:ApprovalOf 视图可读且解码为 u64
// 所有项 Category=invariant,evidence 统一包含 formula / left / right / diff。

import (
	"encoding/json"
	"fmt"
	"math/big"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/milon-labs/milon-go-sdk/api"
)

const (
	checkupInvTokenHolderPageSize = 50
	checkupInvVestingMaxTargets   = 10
	checkupInvVestingMaxRecips    = 20
	checkupInvComplianceMax       = 10
	checkupInvApprovalMaxTokens   = 3
	checkupInvOracleWindowMs      = 2000
)

// checkupInvClockSkewMs 链上 view 时钟相对本机墙钟的容差(测试可调)。
var checkupInvClockSkewMs int64 = checkupInvOracleWindowMs

// checkupSeedAssetsPath 播种资产清单(含 vestings / compliance 地址);测试可注入。
var checkupSeedAssetsPath = "data/seed_assets.json"

// checkupInvSeedAssets 只解码 L3 需要的两部分资产清单。
type checkupInvSeedAssets struct {
	Vestings   []SeedAssetVesting    `json:"vestings"`
	Compliance []SeedAssetCompliance `json:"compliance"`
}

func loadCheckupInvSeedAssets() checkupInvSeedAssets {
	var a checkupInvSeedAssets
	raw, err := os.ReadFile(checkupSeedAssetsPath)
	if err != nil || len(raw) == 0 {
		return a
	}
	_ = json.Unmarshal(raw, &a)
	return a
}

func checkupInvBigStr(n *big.Int) string {
	if n == nil {
		return "0"
	}
	return n.String()
}

func checkupInvNewItem(group, targetID, field string, target map[string]any) CheckupItem {
	if targetID == "" {
		targetID = "none"
	}
	if target == nil {
		target = map[string]any{}
	}
	return CheckupItem{
		ID:     "L3." + group + "." + targetID + "." + field,
		Layer:  "L3",
		Group:  group,
		Title:  group + "." + field,
		Target: target,
	}
}

// checkupInvEqItem 构造一条恒等式检查项(左==右 → pass;否则 fail · invariant)。
func checkupInvEqItem(group, targetID, field string, target map[string]any, formula string,
	left, right *big.Int, extra map[string]any, passMsg, failMsg string) CheckupItem {
	it := checkupInvNewItem(group, targetID, field, target)
	if left == nil {
		left = big.NewInt(0)
	}
	if right == nil {
		right = big.NewInt(0)
	}
	diff := new(big.Int).Sub(left, right)
	ev := map[string]any{
		"formula":   formula,
		"left":      checkupInvBigStr(left),
		"right":     checkupInvBigStr(right),
		"diff":      checkupInvBigStr(diff),
		"checkedAt": checkupNow(),
	}
	for k, v := range extra {
		ev[k] = v
	}
	it.Category = CheckupCatInvariant
	it.Evidence = ev
	if diff.Sign() == 0 {
		it.Status = CheckupStatusPass
		it.Conclusion = passMsg
	} else {
		it.Status = CheckupStatusFail
		it.Conclusion = fmt.Sprintf("%s(差 %s)", failMsg, checkupInvBigStr(diff))
	}
	return it
}

func checkupInvSkipItem(group, targetID, field string, target map[string]any, formula, conclusion string, extra map[string]any) CheckupItem {
	it := checkupInvNewItem(group, targetID, field, target)
	it.Status = CheckupStatusSkip
	it.Conclusion = conclusion
	ev := map[string]any{"formula": formula, "checkedAt": checkupNow()}
	for k, v := range extra {
		ev[k] = v
	}
	it.Evidence = ev
	return it
}

func checkupInvFailItem(group, targetID, field string, target map[string]any, formula, conclusion string, extra map[string]any) CheckupItem {
	it := checkupInvNewItem(group, targetID, field, target)
	it.Status = CheckupStatusFail
	it.Category = CheckupCatAPIError
	it.Conclusion = conclusion
	ev := map[string]any{"formula": formula, "checkedAt": checkupNow()}
	for k, v := range extra {
		ev[k] = v
	}
	it.Evidence = ev
	return it
}

// checkupViewFailureCode 提取 view 失败载荷里的链端错误码;非失败或无法解析返回 0。
func checkupViewFailureCode(v any) int {
	if f, ok := v.(*api.ApiFailure); ok {
		if f.Code != nil {
			return int(*f.Code)
		}
		return 0
	}
	if m, ok := v.(map[string]any); ok {
		if c := checkupMapGetFold(m, "Code"); c != nil {
			if code, err := checkupAnyU64(c); err == nil {
				return int(code)
			}
		}
	}
	return 0
}

// checkupInvParseU64 宽松解析 JSON 数字/字符串为 u64。
func checkupInvParseU64(v any) (uint64, bool) {
	u, err := checkupAnyU64(v)
	if err != nil {
		return 0, false
	}
	return u, true
}

func checkupInvDecimal(v any) *big.Int {
	s := checkupScalarText(v)
	if s == "" {
		return nil
	}
	n, ok := checkupNormNumber(s)
	if !ok {
		return nil
	}
	return n
}

// fetchCheckupTokenHoldersPaged 取 token holder_list(page_size=50),返回列表与 total。
func fetchCheckupTokenHoldersPaged(cc *checkupCtx, token string) ([]map[string]any, *big.Int, error) {
	q := url.Values{"page": {"1"}, "page_size": {strconv.Itoa(checkupInvTokenHolderPageSize)}}
	raw, resp := checkupScanGet(cc, "/index/token/"+url.PathEscape(token)+"/holder_list", q)
	if err := checkupScanRespError(resp); err != nil {
		return nil, nil, err
	}
	d := checkupDecodeObject(raw)
	list := checkupScanListToMaps(d)
	var total *big.Int
	if t := checkupInvDecimal(checkupMapGetFold(d, "total")); t != nil {
		total = t
	}
	return list, total, nil
}

// checkTokenConservation token 守恒:TotalSupply(onchain) == Σ holder.token_balance。
func checkTokenConservation(cc *checkupCtx, tokens []checkupTarget) []CheckupItem {
	const formula = "token.TotalSupply == Σ holder_list[].token_balance"
	if len(tokens) == 0 {
		return []CheckupItem{checkupInvSkipItem("token", "none", "supply_conservation", nil, formula, "无代币目标,跳过守恒检查", nil)}
	}
	r := cc.chainReader()
	items := make([]CheckupItem, 0, len(tokens))
	for _, t := range tokens {
		addr := t.Address
		if addr == "" {
			continue
		}
		tgt := map[string]any{"kind": "token", "address": addr, "label": t.Label}
		if r == nil {
			items = append(items, checkupInvFailItem("token", addr, "supply_conservation", tgt, formula, "链上客户端不可用", nil))
			continue
		}
		v, err := r.CallView("token", "TotalSupply", map[string]any{"token": addr})
		if err != nil {
			items = append(items, checkupInvFailItem("token", addr, "supply_conservation", tgt, formula, "链上 TotalSupply 失败: "+checkupSnippet([]byte(err.Error())), nil))
			continue
		}
		supply, err := checkupViewU64(v)
		if err != nil {
			items = append(items, checkupInvFailItem("token", addr, "supply_conservation", tgt, formula, "链上 TotalSupply 解析失败: "+checkupSnippet([]byte(err.Error())), map[string]any{"raw": checkupEvidenceVal(v)}))
			continue
		}
		holders, total, err := fetchCheckupTokenHoldersPaged(cc, addr)
		if err != nil {
			items = append(items, checkupInvFailItem("token", addr, "supply_conservation", tgt, formula, "scan holder_list 失败: "+checkupSnippet([]byte(err.Error())), nil))
			continue
		}
		if len(holders) == 0 {
			items = append(items, checkupInvSkipItem("token", addr, "supply_conservation", tgt, formula, "holder_list 为空,无法校验守恒(索引可能尚未同步)", map[string]any{"supply": strconv.FormatUint(supply, 10)}))
			continue
		}
		if total != nil && total.Cmp(big.NewInt(int64(len(holders)))) > 0 {
			items = append(items, checkupInvSkipItem("token", addr, "supply_conservation", tgt, formula,
				fmt.Sprintf("holder_list 超过样本上限(total=%s > 样本 %d),无法完整求和", total.String(), len(holders)),
				map[string]any{"supply": strconv.FormatUint(supply, 10), "sampleLimit": checkupInvTokenHolderPageSize}))
			continue
		}
		sum := new(big.Int)
		bad := ""
		for _, h := range holders {
			bal := checkupInvDecimal(checkupMapGetFold(h, "token_balance", "balance", "amount"))
			if bal == nil {
				bal = big.NewInt(0)
			}
			sum.Add(sum, bal)
		}
		if bad != "" {
			items = append(items, checkupInvSkipItem("token", addr, "supply_conservation", tgt, formula, bad, nil))
			continue
		}
		left := new(big.Int).SetUint64(supply)
		items = append(items, checkupInvEqItem("token", addr, "supply_conservation", tgt, formula, left, sum,
			map[string]any{"sampleCount": len(holders), "sampleLimit": checkupInvTokenHolderPageSize},
			"守恒:总供应 == Σ 持仓", "不守恒:总供应 != Σ 持仓"))
	}
	return items
}

// checkVestingInvariants vesting 会计恒等式 + 链上可领 vs 独立 oracle。
func checkVestingInvariants(cc *checkupCtx) []CheckupItem {
	assets := loadCheckupInvSeedAssets()
	seen := map[string]bool{}
	vids := make([]string, 0, len(assets.Vestings))
	for _, v := range assets.Vestings {
		id := strings.TrimSpace(v.Vid)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		vids = append(vids, id)
		if len(vids) >= checkupInvVestingMaxTargets {
			break
		}
	}
	if len(vids) == 0 {
		return []CheckupItem{checkupInvSkipItem("vesting", "none", "accounting", nil,
			"total_amount == Σ recipients.total && remaining + Σ claimed == total",
			"无已知 Vesting 目标(seed_assets.json 无 vestingId 或文件不存在)", nil)}
	}
	r := cc.chainReader()
	nowMs := checkupNow()
	items := []CheckupItem{}
	for _, vid := range vids {
		tgt := map[string]any{"kind": "vesting", "address": vid}
		const acctFormula = "total_amount == Σ recipients.total_amount && remaining_amount + Σ claimed_amounts == total_amount"
		if r == nil {
			items = append(items, checkupInvFailItem("vesting", vid, "accounting", tgt, acctFormula, "链上客户端不可用", nil))
			continue
		}
		v, err := r.CallView("token", "VestingInfo", map[string]any{"vesting_id": vid})
		if err != nil {
			items = append(items, checkupInvFailItem("vesting", vid, "accounting", tgt, acctFormula, "链上 VestingInfo 失败: "+checkupSnippet([]byte(err.Error())), nil))
			continue
		}
		if code := checkupViewFailureCode(v); code == 538 {
			items = append(items, checkupInvSkipItem("vesting", vid, "accounting", tgt, acctFormula, "链上 Vesting 不存在(538),可能已清理或未创建", nil))
			continue
		}
		info, ok := v.(map[string]any)
		if !ok || info == nil {
			items = append(items, checkupInvFailItem("vesting", vid, "accounting", tgt, acctFormula, "VestingInfo 返回异常: "+checkupSnippet([]byte(checkupViewFailureMsg(v))), map[string]any{"raw": checkupEvidenceVal(v)}))
			continue
		}
		total, _ := checkupInvParseU64(checkupMapGetFold(info, "total_amount"))
		remaining, _ := checkupInvParseU64(checkupMapGetFold(info, "remaining_amount"))
		startAt := checkupStampMs(checkupMapGetFold(info, "start_at_ms"))
		recips, _ := checkupMapGetFold(info, "recipients").([]any)
		claimedArr, _ := checkupMapGetFold(info, "claimed_amounts").([]any)

		sumTotal := new(big.Int)
		sumClaimed := new(big.Int)
		for _, rv := range recips {
			rm, _ := rv.(map[string]any)
			if n := checkupInvDecimal(checkupMapGetFold(rm, "total_amount")); n != nil {
				sumTotal.Add(sumTotal, n)
			}
		}
		for _, cv := range claimedArr {
			if n := checkupInvDecimal(cv); n != nil {
				sumClaimed.Add(sumClaimed, n)
			}
		}
		totalBig := new(big.Int).SetUint64(total)
		right := new(big.Int).SetUint64(remaining)
		right.Add(right, sumClaimed)
		it := checkupInvEqItem("vesting", vid, "accounting", tgt, acctFormula, totalBig, right,
			map[string]any{"sumRecipients": sumTotal.String(), "sumClaimed": sumClaimed.String(), "remaining": strconv.FormatUint(remaining, 10), "recipientCount": len(recips)},
			"Vesting 会计恒等式成立", "Vesting 会计恒等式被破坏")
		// 同时要求 total == Σ recipients.total;不成立则记 fail
		if sumTotal.Cmp(totalBig) != 0 && it.Status == CheckupStatusPass {
			it.Status = CheckupStatusFail
			it.Evidence["recipsDiff"] = new(big.Int).Sub(totalBig, sumTotal).String()
			it.Conclusion = "不变量被破坏:total_amount != Σ recipients.total_amount(差 " + it.Evidence["recipsDiff"].(string) + ")"
		}
		items = append(items, it)

		// 每个领款人:定义自洽 + 链上可领 vs oracle(±时钟容差)
		for i, rv := range recips {
			if i >= checkupInvVestingMaxRecips {
				break
			}
			rm, _ := rv.(map[string]any)
			if rm == nil {
				continue
			}
			recipient := checkupScalarText(checkupMapGetFold(rm, "recipient", "address"))
			rtotal, _ := checkupInvParseU64(checkupMapGetFold(rm, "total_amount"))
			rinitial, _ := checkupInvParseU64(checkupMapGetFold(rm, "initial_amount"))
			rperiods, _ := checkupInvParseU64(checkupMapGetFold(rm, "periods"))
			rperiodSecs, _ := checkupInvParseU64(checkupMapGetFold(rm, "period_seconds"))
			ramtPer, hasPer := checkupInvParseU64(checkupMapGetFold(rm, "amount_per_period"))
			sch := vestingSchedule{
				TotalAmount: rtotal, InitialAmount: rinitial,
				InitialPeriodSecs: 0,
				PeriodSecs:        int64(rperiodSecs),
				Periods:           int64(rperiods),
			}
			rid := vid + "." + recipient
			if recipient == "" {
				rid = vid + ".r" + strconv.Itoa(i)
			}
			rt := map[string]any{"kind": "vesting", "address": vid, "recipient": recipient}
			const defFormula = "periods>0 && period_seconds>0 && initial<=total && amount_per_period == floor((total-initial)/periods)"
			perWant := vestingPerPeriod(sch)
			defOK := rperiods > 0 && rperiodSecs > 0 && rinitial <= rtotal
			if hasPer && ramtPer != perWant {
				defOK = false
			}
			def := checkupInvEqItem("vesting", rid, "schedule", rt, defFormula, new(big.Int).SetUint64(ramtPer), new(big.Int).SetUint64(perWant), nil, "", "")
			if defOK {
				def.Status = CheckupStatusPass
				def.Conclusion = "领款人释放计划定义自洽"
			} else {
				def.Status = CheckupStatusFail
				def.Conclusion = fmt.Sprintf("领款人释放计划定义不自洽(periods=%d period_seconds=%d initial=%d total=%d amount_per_period=%d 期望=%d)",
					rperiods, rperiodSecs, rinitial, rtotal, ramtPer, perWant)
			}
			// 链上可领 vs oracle
			const clFormula = "token.VestingClaimable ∈ oracle.cumulative(now±skew) - claimed"
			cv, cerr := r.CallView("token", "VestingClaimable", map[string]any{"vesting_id": vid, "recipient": recipient})
			if cerr != nil {
				items = append(items, def, checkupInvFailItem("vesting", rid, "claimable_oracle", rt, clFormula, "链上 VestingClaimable 失败: "+checkupSnippet([]byte(cerr.Error())), nil))
				continue
			}
			chainClaim, uerr := checkupViewU64(cv)
			if uerr != nil {
				items = append(items, def, checkupInvFailItem("vesting", rid, "claimable_oracle", rt, clFormula, "链上 VestingClaimable 解析失败: "+checkupSnippet([]byte(uerr.Error())), nil))
				continue
			}
			var claimed uint64
			if i < len(claimedArr) {
				if n, ok := checkupInvParseU64(claimedArr[i]); ok {
					claimed = n
				}
			}
			skew := checkupInvClockSkewMs
			if skew < 0 {
				skew = 0
			}
			lo := vestingOracleClaimable(sch, startAt, nowMs-skew, claimed)
			hi := vestingOracleClaimable(sch, startAt, nowMs+skew, claimed)
			if chainClaim < lo || chainClaim > hi {
				ev := map[string]any{
					"formula": clFormula, "left": strconv.FormatUint(chainClaim, 10),
					"oracleAtNow": strconv.FormatUint(vestingOracleClaimable(sch, startAt, nowMs, claimed), 10),
					"windowLo":    strconv.FormatUint(lo, 10), "windowHi": strconv.FormatUint(hi, 10),
					"claimed": strconv.FormatUint(claimed, 10), "startAtMs": startAt, "nowMs": nowMs,
					"skewMs": skew, "checkedAt": checkupNow(),
				}
				diff := int64(chainClaim) - int64(vestingOracleClaimable(sch, startAt, nowMs, claimed))
				ev["right"] = ev["oracleAtNow"]
				ev["diff"] = strconv.FormatInt(diff, 10)
				bad := checkupInvNewItem("vesting", rid, "claimable_oracle", rt)
				bad.Status = CheckupStatusFail
				bad.Category = CheckupCatInvariant
				bad.Evidence = ev
				bad.Conclusion = fmt.Sprintf("链上可领 %d 超出 oracle 窗口 [%d,%d]", chainClaim, lo, hi)
				items = append(items, def, bad)
				continue
			}
			ev := map[string]any{
				"formula": clFormula, "left": strconv.FormatUint(chainClaim, 10),
				"oracleAtNow": strconv.FormatUint(vestingOracleClaimable(sch, startAt, nowMs, claimed), 10),
				"windowLo":    strconv.FormatUint(lo, 10), "windowHi": strconv.FormatUint(hi, 10),
				"right": strconv.FormatUint(lo, 10), "diff": "0", "claimed": strconv.FormatUint(claimed, 10),
				"startAtMs": startAt, "nowMs": nowMs, "skewMs": skew, "checkedAt": checkupNow(),
			}
			okIt := checkupInvNewItem("vesting", rid, "claimable_oracle", rt)
			okIt.Status = CheckupStatusPass
			okIt.Category = CheckupCatInvariant
			okIt.Evidence = ev
			okIt.Conclusion = "链上可领落在 oracle 窗口内"
			items = append(items, def, okIt)
		}
	}
	return items
}

// checkSftAggregates SFT 聚合:TotalSupply(onchain) == Σ holder.total_value。
func checkSftAggregates(cc *checkupCtx, sfts []checkupTarget) []CheckupItem {
	const formula = "sft.TotalSupply == Σ holder_list[].total_value"
	if len(sfts) == 0 {
		return []CheckupItem{checkupInvSkipItem("sft", "none", "supply_aggregate", nil, formula, "无 SFT 目标,跳过聚合检查", nil)}
	}
	r := cc.chainReader()
	items := make([]CheckupItem, 0, len(sfts))
	for _, t := range sfts {
		addr := t.Address
		if addr == "" {
			continue
		}
		tgt := map[string]any{"kind": "sft", "address": addr, "label": t.Label}
		if r == nil {
			items = append(items, checkupInvFailItem("sft", addr, "supply_aggregate", tgt, formula, "链上客户端不可用", nil))
			continue
		}
		v, err := r.CallView(sftFlowAppName, "TotalSupply", map[string]any{"sft": addr})
		if err != nil {
			items = append(items, checkupInvFailItem("sft", addr, "supply_aggregate", tgt, formula, "链上 TotalSupply 失败: "+checkupSnippet([]byte(err.Error())), nil))
			continue
		}
		if why := checkupSftNotReady(v); why != "" {
			items = append(items, checkupInvSkipItem("sft", addr, "supply_aggregate", tgt, formula, "链端聚合尚未就绪: "+why, nil))
			continue
		}
		supply, err := checkupViewU64(v)
		if err != nil {
			items = append(items, checkupInvFailItem("sft", addr, "supply_aggregate", tgt, formula, "链上 TotalSupply 解析失败: "+checkupSnippet([]byte(err.Error())), nil))
			continue
		}
		holders, total, err := fetchCheckupSftHolderList(cc, addr)
		if err != nil {
			items = append(items, checkupInvFailItem("sft", addr, "supply_aggregate", tgt, formula, "scan holder_list 失败: "+checkupSnippet([]byte(err.Error())), nil))
			continue
		}
		if len(holders) == 0 {
			items = append(items, checkupInvSkipItem("sft", addr, "supply_aggregate", tgt, formula, "holder_list 为空,无法校验聚合", map[string]any{"supply": strconv.FormatUint(supply, 10)}))
			continue
		}
		if tn := checkupInvDecimal(total); tn != nil && tn.Cmp(big.NewInt(int64(len(holders)))) > 0 {
			items = append(items, checkupInvSkipItem("sft", addr, "supply_aggregate", tgt, formula,
				fmt.Sprintf("holder_list 超过样本上限(total=%s > 样本 %d),无法完整求和", tn.String(), len(holders)),
				map[string]any{"supply": strconv.FormatUint(supply, 10), "sampleLimit": 100}))
			continue
		}
		sum := new(big.Int)
		for _, h := range holders {
			n := checkupInvDecimal(checkupMapGetFold(h, "total_value", "total_balance", "amount"))
			if n == nil {
				n = big.NewInt(0)
			}
			sum.Add(sum, n)
		}
		items = append(items, checkupInvEqItem("sft", addr, "supply_aggregate", tgt, formula,
			new(big.Int).SetUint64(supply), sum,
			map[string]any{"sampleCount": len(holders), "sampleLimit": 100},
			"聚合:TotalSupply == Σ holder.total_value", "聚合不一致:TotalSupply != Σ holder.total_value"))
	}
	return items
}

// checkComplianceConsistency 合规代币配置:mode ∈ {All,Any} 且 requirements 非空。
func checkComplianceConsistency(cc *checkupCtx, tokens []checkupTarget) []CheckupItem {
	const formula = "token.Compliance(complianceToken) → mode ∈ {All,Any} && len(requirements) > 0"
	assets := loadCheckupInvSeedAssets()
	seen := map[string]bool{}
	addrs := []string{}
	for _, c := range assets.Compliance {
		a := strings.TrimSpace(c.Address)
		if a == "" || seen[a] {
			continue
		}
		seen[a] = true
		addrs = append(addrs, a)
		if len(addrs) >= checkupInvComplianceMax {
			break
		}
	}
	if len(addrs) == 0 {
		return []CheckupItem{checkupInvSkipItem("compliance", "none", "requirements", nil, formula,
			"无已知合规代币目标(seed_assets.json 无 compliance 地址)", nil)}
	}
	r := cc.chainReader()
	items := make([]CheckupItem, 0, len(addrs))
	for _, addr := range addrs {
		tgt := map[string]any{"kind": "token", "address": addr}
		if r == nil {
			items = append(items, checkupInvFailItem("compliance", addr, "requirements", tgt, formula, "链上客户端不可用", nil))
			continue
		}
		v, err := r.CallView("token", "Compliance", map[string]any{"token": addr})
		if err != nil {
			items = append(items, checkupInvFailItem("compliance", addr, "requirements", tgt, formula, "链上 Compliance 失败: "+checkupSnippet([]byte(err.Error())), nil))
			continue
		}
		cm, ok := v.(map[string]any)
		if !ok || cm == nil {
			items = append(items, checkupInvFailItem("compliance", addr, "requirements", tgt, formula, "Compliance 返回异常: "+checkupSnippet([]byte(checkupViewFailureMsg(v))), map[string]any{"raw": checkupEvidenceVal(v)}))
			continue
		}
		mode := checkupScalarText(checkupMapGetFold(cm, "mode"))
		reqs, _ := checkupMapGetFold(cm, "requirements").([]any)
		modeOK := strings.EqualFold(mode, "All") || strings.EqualFold(mode, "Any")
		it := checkupInvNewItem("compliance", addr, "requirements", tgt)
		it.Category = CheckupCatInvariant
		it.Evidence = map[string]any{"formula": formula, "mode": mode, "requirementCount": len(reqs), "checkedAt": checkupNow()}
		if modeOK && len(reqs) > 0 {
			it.Status = CheckupStatusPass
			it.Conclusion = fmt.Sprintf("合规配置有效(mode=%s,requirements=%d)", mode, len(reqs))
		} else if !modeOK {
			it.Status = CheckupStatusFail
			it.Conclusion = fmt.Sprintf("合规模式非法: %q(期望 All/Any)", mode)
		} else {
			it.Status = CheckupStatusFail
			it.Conclusion = "合规代币 requirements 为空(合规策略形同虚设)"
		}
		items = append(items, it)
	}
	return items
}

// checkEventStateSample 交易状态抽样:链上回执必须为终态(success/failed);pending 记警告。
func checkEventStateSample(cc *checkupCtx, txs []checkupTarget) []CheckupItem {
	const formula = "tx.State ∈ {success, failed};pending → warn"
	if len(txs) == 0 {
		return []CheckupItem{checkupInvSkipItem("event", "none", "state", nil, formula, "无交易目标,跳过状态抽样", nil)}
	}
	r := cc.chainReader()
	items := make([]CheckupItem, 0, len(txs))
	for _, t := range txs {
		hash := t.Address
		if hash == "" {
			continue
		}
		tgt := map[string]any{"kind": "tx", "address": hash}
		if r == nil {
			items = append(items, checkupInvFailItem("event", hash, "state", tgt, formula, "链上客户端不可用", nil))
			continue
		}
		tx, err := r.Tx(hash)
		if err != nil {
			items = append(items, checkupInvFailItem("event", hash, "state", tgt, formula, "链上 Tx 失败: "+checkupSnippet([]byte(err.Error())), nil))
			continue
		}
		it := checkupInvNewItem("event", hash, "state", tgt)
		it.Category = CheckupCatInvariant
		it.Evidence = map[string]any{"formula": formula, "found": tx.Found, "state": tx.State, "gasCharged": tx.GasCharged, "stampMs": tx.StampMs, "checkedAt": checkupNow()}
		switch {
		case !tx.Found:
			it.Status = CheckupStatusSkip
			it.Conclusion = "链上回执未找到,跳过状态判定"
		case tx.State == "success" || tx.State == "failed":
			it.Status = CheckupStatusPass
			it.Conclusion = "链上回执为终态: " + tx.State
		case tx.State == "pending":
			it.Status = CheckupStatusWarn
			it.Conclusion = "链上回执状态 pending(可能尚未落块终态)"
		default:
			it.Status = CheckupStatusWarn
			it.Conclusion = "链上回执状态未知: " + tx.State
		}
		items = append(items, it)
	}
	return items
}

// checkApprovalConsistency 授权视图读一致性:ApprovalOf 可读且解码为 u64。
func checkApprovalConsistency(cc *checkupCtx) []CheckupItem {
	const formula = "token.ApprovalOf(token, owner, spender) → 可解码 u64"
	tg := resolveCheckupTargets(cc)
	if len(tg.Tokens) == 0 || len(tg.Accounts) < 2 {
		return []CheckupItem{checkupInvSkipItem("approval", "none", "read", nil, formula, "代币或账户目标不足(需 ≥1 代币、≥2 账户),跳过授权读一致性", nil)}
	}
	r := cc.chainReader()
	if r == nil {
		return []CheckupItem{checkupInvFailItem("approval", "none", "read", nil, formula, "链上客户端不可用", nil)}
	}
	owner := tg.Accounts[0].Address
	spender := tg.Accounts[1].Address
	if spender == "" || spender == owner {
		for _, a := range tg.Accounts {
			if a.Address != "" && a.Address != owner {
				spender = a.Address
				break
			}
		}
	}
	if spender == "" || spender == owner {
		return []CheckupItem{checkupInvSkipItem("approval", "none", "read", nil, formula, "无两个不同账户可作为 owner/spender,跳过", nil)}
	}
	items := []CheckupItem{}
	for i, t := range tg.Tokens {
		if i >= checkupInvApprovalMaxTokens {
			break
		}
		addr := t.Address
		if addr == "" {
			continue
		}
		id := addr + "." + owner + "." + spender
		tgt := map[string]any{"kind": "token", "address": addr, "owner": owner, "spender": spender}
		v, err := r.CallView("token", "ApprovalOf", map[string]any{"token": addr, "owner": owner, "spender": spender})
		if err != nil {
			items = append(items, checkupInvFailItem("approval", id, "read", tgt, formula, "链上 ApprovalOf 失败: "+checkupSnippet([]byte(err.Error())), nil))
			continue
		}
		amt, err := checkupViewU64(v)
		if err != nil {
			items = append(items, checkupInvFailItem("approval", id, "read", tgt, formula, "链上 ApprovalOf 解析失败: "+checkupSnippet([]byte(err.Error())), map[string]any{"raw": checkupEvidenceVal(v)}))
			continue
		}
		it := checkupInvNewItem("approval", id, "read", tgt)
		it.Status = CheckupStatusPass
		it.Category = CheckupCatInvariant
		it.Evidence = map[string]any{"formula": formula, "token": addr, "owner": owner, "spender": spender, "allowance": strconv.FormatUint(amt, 10), "checkedAt": checkupNow()}
		it.Conclusion = fmt.Sprintf("ApprovalOf 可读且解码为 u64(allowance=%d)", amt)
		items = append(items, it)
	}
	if len(items) == 0 {
		items = append(items, checkupInvSkipItem("approval", "none", "read", nil, formula, "无有效代币目标", nil))
	}
	return items
}

// runCheckupL3 L3 业务不变量。
func runCheckupL3(cc *checkupCtx) []CheckupItem {
	tg := resolveCheckupTargets(cc)
	items := []CheckupItem{}
	items = append(items, checkTokenConservation(cc, tg.Tokens)...)
	items = append(items, checkVestingInvariants(cc)...)
	items = append(items, checkSftAggregates(cc, tg.SFTs)...)
	items = append(items, checkComplianceConsistency(cc, tg.Tokens)...)
	items = append(items, checkEventStateSample(cc, tg.Txs)...)
	items = append(items, checkApprovalConsistency(cc)...)
	// T16 写模式:只在显式 mode=write 时执行;只读返回 skip 占位且零写调用。
	if cc.AllowWrite() {
		items = append(items, checkWriteIdempotentReplay(cc)...)
		items = append(items, checkWriteNegativeCases(cc)...)
		items = append(items, checkWriteBoundarySimulate(cc)...)
	} else {
		items = append(items, checkupWriteOffItems()...)
	}
	// 稳定排序:按 ID,方便 diff / 快照对比
	sort.SliceStable(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	return items
}

func init() {
	registerCheckupLayer(checkupLayerDef{
		Layer: "L3", Title: "业务不变量", DefaultScheduled: true,
		Fn: runCheckupL3,
	})
}
