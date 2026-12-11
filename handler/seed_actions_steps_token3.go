// handler/seed_actions_steps_token3.go
package handler

import (
	"fmt"
	"strings"
	"time"

	"github.com/milon-labs/milon-go-sdk/api"
	"github.com/milon-labs/milon-go-sdk/crypto"
	"github.com/milon-labs/milon-go-sdk/provider"
)

// ==================== token 补全(批2):compliance/hongbao/readback ====================

// seedHongbaoApp 红包独立 app(2026-12-11 gosdk 同步:provider/IDL 新增
// hongbao.idl.json,app_id=8 替代原 keyless——tok.hongbao_* 的 Blocker 解锁)。
const seedHongbaoApp = "hongbao"

// actTokComplianceAdmin 合规配置管理实测:RemoveRequirement→Clear→Disclose。
// 只对牺牲合规代币执行(默认 SCUSD2;清空后该代币不再有合规门槛,不可自动复原)。
func actTokComplianceAdmin(x *seedActCtx) seedStepOutcome {
	r := x.r
	victim := x.params.Str("victim", "SCUSD2")
	if x.target != victim {
		return x.skip("非牺牲合规代币,跳过(实测只对 " + victim + " 执行)")
	}
	tok := r.acct(victim)
	admin := r.acct("admin")
	if tok == nil || admin == nil {
		return x.skip("牺牲合规代币/admin 不在计划中")
	}
	// 现有要求列表 → 移除第一个 → 清空
	comp, verr := flowCallView(r.mc, seedTokenApp, "Compliance", provider.Args{"token": tok.Address})
	ids := []any{}
	if verr == nil {
		if m, ok := comp.(map[string]any); ok {
			if arr, ok := m["requirements"].([]any); ok {
				ids = arr
			}
		}
	}
	detail := fmt.Sprintf("合规要求 %v", ids)
	if len(ids) > 0 {
		txHash, err := seedSendSingle(r.mc, seedTokenApp, "RemoveComplianceRequirement", provider.Args{
			"token": tok.Address, "credential_ids": ids[:1],
		}, admin)
		if err != nil {
			return seedStepOutcome{Err: fmt.Errorf("remove_requirement %s: %w", victim, err)}
		}
		x.pushTx(txHash, "RemoveComplianceRequirement")
	}
	txHash, err := seedSendSingle(r.mc, seedTokenApp, "ClearComplianceRequirements", provider.Args{
		"token": tok.Address,
	}, admin)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("clear_compliance %s: %w", victim, err)}
	}
	x.pushTx(txHash, "ClearComplianceRequirements")
	detail += " → 已清空(该代币不再有合规门槛)"
	// Disclose:发行方披露 VC 认证(材料缺失时容忍失败,kycorg 签)
	issuer := r.acct("kycorg")
	if issuer != nil {
		txHash, err = seedSendSingle(r.mc, seedTokenApp, "DiscloseTokenVcAttestation", provider.Args{
			"token": tok.Address, "issuer_signature": "", "issuer_key_id": uint64(0),
		}, issuer)
		if err == nil {
			x.pushTx(txHash, "DiscloseTokenVcAttestation")
			detail += " → 已披露 VC 认证"
		} else if seedHasCode(err.Error(), 516) || strings.Contains(strings.ToLower(err.Error()), "not found") {
			x.pushTx("", "DiscloseTokenVcAttestation(材料缺失跳过)")
		} else {
			r.logf("    ⚠ disclose %s: %v(容忍,继续)", victim, err)
		}
	}
	return x.ok(detail, x.txData(map[string]any{"victim": victim}))
}

// seedHongbaoHongbaoCreatedTag hongbao.HongbaoCreated 事件
// (IDL 实证 2026-12-11:字段 hongbao_id/creator/prize 均 Indexed,
// value 前 20B 即 hongbao_id)。
const seedHongbaoCreatedTag = 4232758973818914431

// seedHongbaoIdFromEvents 按 HongbaoCreated typeTag 精确提取红包地址。
// 前实现「取第一个非 GasCharged 事件的 20B」实跑翻车:托管转入事件
// (token.Transfer 型)排在前头,其前 20B 是 creator 地址——两个红包提取出
// 同一个值(都是 admin)。精确匹配 typeTag 后不会再吃错事件。
func seedHongbaoIdFromEvents(events []api.EventEntry) string {
	for _, ev := range events {
		if ev.Data.TypeTag != seedHongbaoCreatedTag {
			continue
		}
		if len(ev.Data.Value) >= 20 {
			if addr, err := crypto.NewAddressFromBytes(ev.Data.Value[:20]); err == nil {
				return addr.ToBase58()
			}
		}
	}
	return ""
}

// actTokHongbaoCreate 创建均分+拼手气红包(admin 出资,金额按余额自适应)。
// expires 默认 2s:给 hongbao_life 的 claim→过期→清算链路留时间。
func actTokHongbaoCreate(x *seedActCtx) seedStepOutcome {
	r := x.r
	victim := x.params.Str("token", "")
	if victim == "" {
		if n := len(r.plan.Tokens); n > 0 {
			victim = r.plan.Tokens[0].Symbol
		}
	}
	if x.target != victim {
		return x.skip("非红包代币,跳过(实测只对 " + victim + " 执行)")
	}
	tok := r.acct(victim)
	admin := r.acct("admin")
	if tok == nil || admin == nil {
		return x.skip("红包代币/admin 不在计划中")
	}
	// admin 通常不在 mint 矩阵里:先自备补铸(staking 同款),失败容忍(余额检查兜底)
	if err := seedEnsureTokenBalance(r, victim, admin, 40000); err != nil {
		r.logf("    ⚠ 红包资产自备失败(%s): %v", victim, err)
	}
	have, err := seedViewU64(r.mc, seedTokenApp, "BalanceOf", provider.Args{
		"token": tok.Address, "account": admin.Address})
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("balance %s: %w", victim, err)}
	}
	// 两个红包:可用额度的一半给均分,一半给拼手气(代币动作不留 MIL floor)
	total, _ := seedAdaptSoftAmount(20000, have/2, 2)
	if total == 0 {
		return seedStepOutcome{Err: fmt.Errorf("红包 %s: admin 余额付不起最小红包", victim), Class: seedErrDeferred}
	}
	expires := uint64(time.Now().UnixMilli()) + x.params.Uint("expiresInSec", 2)*1000
	// HongbaoRules 三字段显式给(option 传 nil);资格模式(credential_id/
	// recipients)必须恰好填一个(2026-12-11 实跑:全空报 "exactly one
	// eligibility mode required")——用 recipients 名单资格(前两个用户)
	rules := map[string]any{"credential_id": nil, "recipients": []any{}, "expires_at_ms": expires}
	if u1 := r.seedPickUser("", 0); u1 != nil {
		recips := []any{u1.Address}
		if u2 := r.seedPickUser("", 1); u2 != nil {
			recips = append(recips, u2.Address)
		}
		rules["recipients"] = recips
	}
	msg := "seed-hongbao"
	ids := map[string]string{}
	for _, kind := range []string{"Equal", "Lucky"} {
		method := "CreateEqualHongbao"
		if kind == "Lucky" {
			method = "CreateLuckyHongbao"
		}
		// prize 是带字段枚举 HongbaoPrize.Token{asset}(gosdk 同步 2026-12-11)
		txHash, err := seedSendSingle(r.mc, seedHongbaoApp, method, provider.Args{
			"creator": admin.Address,
			"prize":   map[string]any{"variant": "Token", "fields": map[string]any{"asset": tok.Address}},
			"total_amount": total, "claim_count": uint64(2),
			"rules": rules, "message": msg,
		}, admin)
		if err != nil {
			return seedStepOutcome{Err: fmt.Errorf("%s %s: %w", method, victim, err)}
		}
		x.pushTx(txHash, method)
		// hongbao_id 提取(见 seedHongbaoIdFromEvents 注)
		id := ""
		if res, evErr := r.mc.EventsByTxHash(txHash, nil); evErr == nil && res != nil && res.BodyEventsByTxHash != nil {
			id = seedHongbaoIdFromEvents(res.BodyEventsByTxHash.Events)
		}
		ids[kind] = id
	}
	detail := fmt.Sprintf("Equal=%s Lucky=%s(各 %d)", shortHash(ids["Equal"]), shortHash(ids["Lucky"]), total)
	if ids["Equal"] == "" || ids["Lucky"] == "" {
		detail += " ⚠ Blocker:红包 ID 未从事件提取到,生命周期动作将跳过"
	}
	return x.ok(detail, x.txData(map[string]any{
		"token": victim, "total": total,
		"equalId": ids["Equal"], "luckyId": ids["Lucky"],
		"expiresAtMs": expires,
	}))
}

// actTokHongbaoLife 领取→等过期→清算→退款调度/执行。
// 全程容错:资格不符(530)/重复领取(531)按容忍处理;过期类(527/528)重试语义。
func actTokHongbaoLife(x *seedActCtx) seedStepOutcome {
	r := x.r
	claimant := r.seedPickUser(x.params.Str("claimant", ""), 0)
	if claimant == nil {
		return x.skip("领取人不在计划中")
	}
	// 红包只有一份,恒由首个目标领取;其余目标路过(重复领取必 531)
	if x.target != claimant.Name {
		return x.skip("非领取人目标,跳过(只对 " + claimant.Name + " 执行)")
	}
	// 从 hongbao_create 的 stepData 拿两个红包 ID
	ids := map[string]string{}
	for i := range r.plan.Tokens {
		if m := r.stepData("tok.hongbao_create", r.plan.Tokens[i].Symbol); m != nil {
			for _, k := range []string{"equalId", "luckyId"} {
				if v, ok := m[k].(string); ok && v != "" && k == "equalId" { // 只 claim 均分红包(拼手气留给重复领取实测)
					ids["equal"] = v
				}
			}
		}
	}
	if ids["equal"] == "" {
		return x.skip("无可用红包 ID(创建步未提取到,见 tok.hongbao_create 的 Blocker 说明)")
	}
	// Claim(均分红包,claimant 签;hongbao_id 是 Address=base58)
	hb := ids["equal"] // seedHongbaoIdFromEvents 产物已是 base58 地址
	txHash, err := seedSendSingle(r.mc, seedHongbaoApp, "ClaimHongbao", provider.Args{
		"claimant": claimant.Address, "hongbao_id": hb,
	}, claimant)
	if err != nil {
		if seedHasCode(err.Error(), 530, 531, 526) {
			return x.skip("领取被拒(资格/重复/过期): " + truncateErr(err))
		}
		return seedStepOutcome{Err: fmt.Errorf("claim %s by %s: %w", ids["equal"], claimant.Name, err)}
	}
	x.pushTx(txHash, "ClaimHongbao")
	// 等过期(expires 2s,最多等 15s)
	deadline := time.Now().Add(40 * time.Second)
	for time.Now().Before(deadline) {
		info, verr := flowCallView(r.mc, seedHongbaoApp, "HongbaoInfo", provider.Args{"hongbao_id": hb})
		if verr == nil {
			if m, ok := info.(map[string]any); ok {
				if exp, ok := seedCoerceInt(m["expires_at_ms"]); ok && exp > 0 && int64(seedNowMillis()) > exp {
					break
				}
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	detail := []string{"claimed"}
	// 清算推进(StillActive 528 容忍:还没过期就跳过)
	// RunHongbaoCleanup 是 sponsor 指令(gas 由链上赞助池代付,IDL 实证
	// 无 Signer 槽)——用 payer-only 发送;拒绝签名者的报错是 sixth 类
	// 「expected 0 authorizing accounts」
	if txHash, err = seedSendPayerOnly(r.mc, seedHongbaoApp, "RunHongbaoCleanup", provider.Args{
		"hongbao_id": hb,
	}, claimant); err == nil {
		x.pushTx(txHash, "RunHongbaoCleanup")
		detail = append(detail, "cleanup")
	} else if !seedHasCode(err.Error(), 528, 524) && !strings.Contains(err.Error(), "queue head") {
		// queue head = 清算队列时序(必须从最早过期的红包清起,前面轮次的
		// 过期红包排队中)——链端队列约束,不是缺陷,容忍
		return seedStepOutcome{Err: fmt.Errorf("cleanup: %w", err)}
	} else {
		detail = append(detail, "cleanup 容忍(未到队列头/已清算)")
	}
	// 退款:直接 Refund 或 Schedule+Run(已在 claim 内过期,通常 Refund 可直接成)
	if txHash, err = seedSendPayerOnly(r.mc, seedHongbaoApp, "RefundHongbao", provider.Args{
		"hongbao_id": hb,
	}, claimant); err == nil {
		x.pushTx(txHash, "RefundHongbao")
		detail = append(detail, "refunded")
	} else if seedHasCode(err.Error(), 528, 527, 532) {
		detail = append(detail, "refund 容忍:"+truncateErr(err))
	} else {
		return seedStepOutcome{Err: fmt.Errorf("refund: %w", err)}
	}
	_ = txHash
	return x.ok(strings.Join(detail, " → "), x.txData(map[string]any{
		"claimant": claimant.Name, "hongbaoId": ids["equal"],
	}))
}

// actTokReadbackRest token 域剩余 view 回读。
func actTokReadbackRest(x *seedActCtx) seedStepOutcome {
	r := x.r
	tok := r.acct(x.target)
	if tok == nil {
		return x.skip("代币不在计划中")
	}
	admin := r.acct("admin")
	args := provider.Args{"token": tok.Address}
	type view struct {
		name string
		args provider.Args
	}
	views := []view{
		{"TotalSupply", args},
		{"Metadata", args},
		{"Compliance", args},
		{"ApprovalOf", provider.Args{"token": tok.Address, "owner": admin.Address, "spender": admin.Address}},
	}
	if admin != nil {
		views = append(views, view{"FaucetCooldownRemaining", provider.Args{"account": admin.Address}})
	}
	okViews, failViews := 0, 0
	for _, v := range views {
		if _, err := flowCallView(r.mc, seedTokenApp, v.name, v.args); err == nil {
			okViews++
		} else {
			failViews++
		}
	}
	// 红包三 view:有 ID 才查(从 stepData)
	hbID := ""
	for i := range r.plan.Tokens {
		if m := r.stepData("tok.hongbao_create", r.plan.Tokens[i].Symbol); m != nil {
			if v, ok := m["equalId"].(string); ok && v != "" {
				hbID = v
				break
			}
		}
	}
	if hbID != "" { // 红包 view 在 hongbao app(gosdk 同步 2026-12-11 解锁)
		for _, name := range []string{"HongbaoInfo", "HongbaoSettlement", "HongbaoMessage"} {
			a := provider.Args{"hongbao_id": hbID}
			if name == "HongbaoMessage" {
				a = provider.Args{"hongbao_id": hbID}
			}
			if _, err := flowCallView(r.mc, seedHongbaoApp, name, a); err == nil {
				okViews++
			} else {
				failViews++
			}
		}
	}
	return x.ok(fmt.Sprintf("views ok=%d fail=%d", okViews, failViews), map[string]any{
		"okViews": okViews, "failViews": failViews,
	})
}
