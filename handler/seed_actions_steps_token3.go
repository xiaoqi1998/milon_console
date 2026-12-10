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

// seedHongbaoIdFromEvents 从创建交易事件提取红包地址(HongbaoCreated 的
// Address 字段)。校准假设(批2 实跑再验):红包创建事件的 value 以 20B 地址
// 开头;GasCharged(typeTag 15206978723640898879)排除——它的 32B token 字段
// 曾被误当实体 ID(staking poolId 教训)。
func seedHongbaoIdFromEvents(events []api.EventEntry) string {
	for _, ev := range events {
		if ev.Data.TypeTag == 15206978723640898879 { // GasCharged
			continue
		}
		if len(ev.Data.Value) >= 20 {
			// 20B Address 直接解码(base58);非法字节跳过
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
	// Blocker(批2 四轮冒烟实证 2026-12-10):链端红包是独立 app(app_id=8
	// "hongbao",AvailableMethods 实证 create_equal_hongbao disc=18087 等 13
	// 方法),不在 token 域;而 SDK 的 gen.DefaultIDLs 与 provider/IDL 目录均无
	// hongbao 定义,LoadIDLsFromData 无米下锅——本地 IDL 的 disc 56849 链端报
	// unknown method discriminator。等 SDK 补 hongbao.idl.json 后把本文件
	// seedTokenApp 的红包调用切 "hongbao" app 即可恢复。
	return x.skip("Blocker:链端 hongbao 独立 app(app_id=8)的 IDL 未进 SDK(gen.DefaultIDLs 缺),编码不可达;等 SDK 补 hongbao.idl.json")
}

func actTokHongbaoCreateBlocked(x *seedActCtx) seedStepOutcome {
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
	if err := seedEnsureTokenBalance(r, victim, admin, 4000); err != nil {
		r.logf("    ⚠ 红包资产自备失败(%s): %v", victim, err)
	}
	have, err := seedViewU64(r.mc, seedTokenApp, "BalanceOf", provider.Args{
		"token": tok.Address, "account": admin.Address})
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("balance %s: %w", victim, err)}
	}
	// 两个红包:可用额度的一半给均分,一半给拼手气(代币动作不留 MIL floor)
	total, _ := seedAdaptSoftAmount(2000, have/2, 2)
	if total == 0 {
		return seedStepOutcome{Err: fmt.Errorf("红包 %s: admin 余额付不起最小红包", victim), Class: seedErrDeferred}
	}
	expires := uint64(time.Now().UnixMilli()) + x.params.Uint("expiresInSec", 2)*1000
	// HongbaoRules 结构体三字段都要显式给(批2 二轮冒烟:缺 credential_id
	// 被拒 missing struct field;option 字段传 nil 表示 None)
	rules := map[string]any{"credential_id": nil, "recipients": []any{}, "expires_at_ms": expires}
	msg := "seed-hongbao"
	ids := map[string]string{}
	for _, kind := range []string{"Equal", "Lucky"} {
		method := "CreateEqualHongbao"
		if kind == "Lucky" {
			method = "CreateLuckyHongbao"
		}
		txHash, err := seedSendSingle(r.mc, seedTokenApp, method, provider.Args{
			"creator": admin.Address, "token": tok.Address,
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
	// 同 tok.hongbao_create 的 Blocker:hongbao app IDL 未进 SDK
	return x.skip("Blocker:链端 hongbao 独立 app 的 IDL 未进 SDK,见 tok.hongbao_create")
}

func actTokHongbaoLifeBlocked(x *seedActCtx) seedStepOutcome {
	r := x.r
	claimant := r.seedPickUser(x.params.Str("claimant", ""), 0)
	if claimant == nil {
		return x.skip("领取人不在计划中")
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
	hb, err := cryptoAddrFromResourceID(ids["equal"])
	if err != nil {
		return x.skip("红包 ID 非法: " + ids["equal"])
	}
	txHash, err := seedSendSingle(r.mc, seedTokenApp, "ClaimHongbao", provider.Args{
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
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		info, verr := flowCallView(r.mc, seedTokenApp, "HongbaoInfo", provider.Args{"hongbao_id": hb})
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
	if txHash, err = seedSendSingle(r.mc, seedTokenApp, "RunHongbaoCleanup", provider.Args{
		"hongbao_id": hb,
	}, claimant); err == nil {
		x.pushTx(txHash, "RunHongbaoCleanup")
		detail = append(detail, "cleanup")
	} else if !seedHasCode(err.Error(), 528, 524) {
		return seedStepOutcome{Err: fmt.Errorf("cleanup: %w", err)}
	}
	// 退款:直接 Refund 或 Schedule+Run(已在 claim 内过期,通常 Refund 可直接成)
	if txHash, err = seedSendSingle(r.mc, seedTokenApp, "RefundHongbao", provider.Args{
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

// cryptoAddrFromResourceID 资源 ID(20B hex)→ base58 地址字符串。
func cryptoAddrFromResourceID(hexID string) (string, error) {
	if len(hexID) != 40 {
		return "", fmt.Errorf("resource id len=%d, want 40 hex", len(hexID))
	}
	// 交给 provider 编码层做 Address 语义校验(hex 解码 20B 合法即可)
	for _, c := range hexID {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return "", fmt.Errorf("non-hex char %q", c)
		}
	}
	return hexID, nil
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
	if false { // 红包 view 在 hongbao app(IDL 未进 SDK),见 tok.hongbao_create 的 Blocker
		for _, name := range []string{"HongbaoInfo", "HongbaoSettlement", "HongbaoMessage"} {
			a := provider.Args{"hongbao_id": hbID}
			if name == "HongbaoMessage" {
				a = provider.Args{"hongbao_id": hbID}
			}
			if _, err := flowCallView(r.mc, seedTokenApp, name, a); err == nil {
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
