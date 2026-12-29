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
	spec := r.cmpSpecOf(victim)
	if tok == nil || spec == nil || r.stepData("cmp.create_token", victim) == nil {
		return x.skip("等待合规代币创建完成")
	}
	admin := r.cmpOwner(spec)
	if admin == nil {
		return x.skip("合规代币所有者不在计划中")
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
	// 披露需要完整签名凭证，当前播种步骤只提供代币地址。
	x.pushTx("", "DiscloseTokenVcAttestation(材料缺失跳过)")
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
	// 2026-12-23 SDK 同步：CreateEqualHongbao/CreateLuckyHongbao 合并为 hongbao.CreateHongbao 统一入口
	// （allocation: Equal|Lucky；eligibility 枚举；window 结构体）。
	recips := []any{}
	if u1 := r.seedPickUser("", 0); u1 != nil {
		recips = append(recips, u1.Address)
	}
	if u2 := r.seedPickUser("", 1); u2 != nil {
		recips = append(recips, u2.Address)
	}
	eligibility := map[string]any{"variant": "Recipients", "fields": map[string]any{"addresses": recips}}
	window := map[string]any{"starts_at_ms": nil, "expires_at_ms": expires}
	msg := "seed-hongbao"
	ids := map[string]string{}
	for _, kind := range []string{"Equal", "Lucky"} {
		// 每种红包独立登记已提交的交易，回执解码失败时按哈希查事件。
		checkpoint := "hongbao.submit:" + victim + ":" + kind
		txHash, _ := r.state.Get(seedActionsModule, checkpoint).(string)
		var submitErr error
		if txHash == "" {
			txHash, submitErr = seedSendSingle(r.mc, seedHongbaoApp, "CreateHongbao", provider.Args{
				"creator":      admin.Address,
				"prize":        map[string]any{"variant": "Token", "fields": map[string]any{"asset": tok.Address}},
				"total_amount": total, "claim_count": uint64(2),
				"allocation":  map[string]any{"variant": kind},
				"eligibility": eligibility,
				"window":      window,
				"message":     msg,
			}, admin)
			if txHash == "" {
				return seedStepOutcome{Err: fmt.Errorf("CreateHongbao(%s) %s: %w", kind, victim, submitErr)}
			}
			r.state.Mark(seedActionsModule, checkpoint, txHash)
			if err := r.state.SaveMerged(); err != nil {
				return seedStepOutcome{TxHash: txHash, Err: fmt.Errorf("保存红包交易哈希: %w", err)}
			}
		}
		x.pushTx(txHash, "CreateHongbao:"+kind)
		// hongbao_id 提取(见 seedHongbaoIdFromEvents 注)
		id := ""
		if res, evErr := r.mc.EventsByTxHash(txHash, nil); evErr == nil && res != nil && res.BodyEventsByTxHash != nil {
			id = seedHongbaoIdFromEvents(res.BodyEventsByTxHash.Events)
		}
		if id == "" {
			if submitErr == nil {
				submitErr = fmt.Errorf("未查到红包创建事件，需核对交易 %s", txHash)
			}
			return seedStepOutcome{TxHash: txHash, Class: seedErrAmbiguous, Err: fmt.Errorf("CreateHongbao(%s) %s: %w", kind, victim, submitErr)}
		}
		ids[kind] = id
	}
	detail := fmt.Sprintf("Equal=%s Lucky=%s(各 %d)", shortHash(ids["Equal"]), shortHash(ids["Lucky"]), total)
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
		// 2026-12-23 SDK 同步：新版 hongbao 错误码 —— 2054 资格不符 / 2055 已领 / 2050 已过期 / 2051 未过期 / 2052 仍进行中
		if seedHasCode(err.Error(), 2054, 2055, 2050) {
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
	// 2026-12-23 SDK 同步：RunHongbaoCleanup/RunHongbaoRefund/ScheduleHongbaoRefund 已随新版 hongbao IDL 下线，
	// 过期清理由链上定时任务自动完成，这里只直接尝试 RefundHongbao。
	if txHash, err = seedSendPayerOnly(r.mc, seedHongbaoApp, "RefundHongbao", provider.Args{
		"hongbao_id": hb,
	}, claimant); err == nil {
		x.pushTx(txHash, "RefundHongbao")
		detail = append(detail, "refunded")
	} else if seedHasCode(err.Error(), 2051, 2052, 2048) {
		detail = append(detail, "refund 容忍:"+truncateErr(err))
	} else {
		return seedStepOutcome{Err: fmt.Errorf("refund: %w", err)}
	}
	_ = txHash
	return x.ok(strings.Join(detail, " → "), x.txData(map[string]any{
		"claimant": claimant.Name, "hongbaoId": ids["equal"],
	}))
}

// 定时转账事件的首个索引字段是 transfer_id，不能使用同笔交易的其他地址。
func seedScheduledTransferID(events []api.EventEntry, tag uint64) string {
	for _, event := range events {
		if event.Data.TypeTag == tag {
			return seedEventAddr0([]api.EventEntry{event})
		}
	}
	return ""
}

func actTokScheduleCancel(x *seedActCtx) seedStepOutcome {
	r := x.r
	if len(r.plan.Tokens) == 0 || x.target != x.params.Str("token", r.plan.Tokens[0].Symbol) {
		return x.skip("非定时转账测试代币")
	}
	token := r.acct(x.target)
	from, to := r.seedPickUser("", 0), r.seedPickUser("", 1)
	if token == nil || from == nil || to == nil || from.Address == to.Address {
		return x.skip("需要代币和两个不同的测试用户")
	}
	if err := seedEnsureTokenBalance(r, x.target, from, 1); err != nil {
		return x.failf("定时转账准备余额: %v", err)
	}
	pd := r.mc.GetAllPd()[seedTokenApp]
	if pd == nil {
		return x.failf("缺少 token IDL")
	}
	tags := make(map[string]uint64)
	for _, event := range pd.IDL.Events {
		tags[event.Name] = event.TypeTag
	}
	created, closed := tags["ScheduledTransferCreated"], tags["ScheduledTransferClosed"]
	if created == 0 || closed == 0 {
		return x.failf("缺少定时转账事件定义")
	}
	due := uint64(time.Now().Add(10 * time.Minute).UnixMilli())
	tx, err := seedSendSingle(r.mc, seedTokenApp, "ScheduleTransfer", provider.Args{
		"from": from.Address, "to": to.Address, "token": token.Address, "amount": uint64(1), "execute_at_ms": due,
	}, from)
	if err != nil && tx == "" {
		return x.failf("ScheduleTransfer: %v", err)
	}
	x.pushTx(tx, "ScheduleTransfer")
	id := seedScheduledTransferID(seedEventsOf(r, tx), created)
	if id == "" {
		return x.failf("交易 %s 未提取到 transfer_id，计划执行时间 %d，回执错误: %v", tx, due, err)
	}
	view, readErr := flowCallView(r.mc, seedTokenApp, "ScheduledTransfer", provider.Args{"transfer_id": id})
	// 回读失败也要尝试取消，避免留下待执行的转账。
	cancel, err := seedSendSingle(r.mc, seedTokenApp, "CancelScheduledTransfer", provider.Args{
		"from": from.Address, "transfer_id": id,
	}, from)
	if err != nil && cancel == "" {
		return x.failf("CancelScheduledTransfer %s: %v", id, err)
	}
	x.pushTx(cancel, "CancelScheduledTransfer")
	if seedScheduledTransferID(seedEventsOf(r, cancel), closed) != id {
		return x.failf("未确认定时转账 %s 的关闭事件", id)
	}
	info, _ := view.(map[string]any)
	if readErr != nil || info["amount"] != uint64(1) || info["execute_at_ms"] != due {
		return x.failf("ScheduledTransfer %s 回读不匹配: %v", id, readErr)
	}
	return x.ok("定时转账已回读并取消", x.txData(map[string]any{"transferId": id, "executeAtMs": due}))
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
	if admin == nil {
		return x.skip("admin 不在计划中")
	}
	extended := []seedViewProbe{
		{Name: "CumulativeSupply", Args: provider.Args{"token": tok.Address}},
		{Name: "BalanceInfo", Args: provider.Args{"token": tok.Address, "account": admin.Address}, Required: true},
		{Name: "PendingBalance", Args: provider.Args{"token": tok.Address, "owner": admin.Address}},
		{Name: "FreezeLimit", Args: provider.Args{"token": tok.Address, "account": admin.Address}},
	}
	if result := x.probeViews(seedTokenApp, extended); result.Err != nil {
		return result
	}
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
	if hbID != "" { // 红包 view 在 hongbao app；2026-12-23 SDK 同步：HongbaoSettlement 下线，补新版 5 个 view
		for _, name := range []string{"HongbaoInfo", "HongbaoTaskDueMs", "HasClaimed", "HongbaoMessage", "CanClaimHongbao"} {
			var a provider.Args
			switch name {
			case "HasClaimed", "CanClaimHongbao":
				a = provider.Args{"hongbao_id": hbID, "claimant": admin.Address}
			default:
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
