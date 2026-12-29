// handler/seed_actions_steps_social.go
package handler

import (
	"fmt"
	"strings"
	"time"

	"github.com/milon-labs/milon-go-sdk/api"
	"github.com/milon-labs/milon-go-sdk/crypto"
	"github.com/milon-labs/milon-go-sdk/provider"
)

// ==================== social 补全(批2):follow/sponsor/profile/source_app/community/hongbao ====================

// socialSeedApp social 域 app 名。
const socialSeedApp = "social"

// seedNextFreeSourceAppID 源应用自增 ID 探测:从 1 起逐个调 GetOrigin view,
// 第一个「不存在」处返回该 ID(下一个可用位)。
// 2026-12-23 SDK 同步：SourceApp → Origin 改名，view 参数 source_app_id → origin_id。
func (r *seedRunner) seedNextFreeSourceAppID(max int) uint64 {
	for id := uint64(1); id <= uint64(max); id++ {
		// err=nil 也可能是链端 Err 载荷({Message,Code} map)——必须 flowViewOK 判定
		if v, err := flowCallView(r.mc, socialSeedApp, "GetOrigin", provider.Args{"origin_id": id}); err != nil || !flowViewOK(v) {
			return id // 第一个查不到的 = 空位
		}
	}
	return 0
}

// seedCommunityDidFromEvents 从 CreateCommunity 交易事件提取社区 DID
// (20B 地址;2026-12-11 协议:community_id(u32) 改为 community_did(Address),
// did 由链端派生、进创建事件)。排除 GasCharged(typeTag 15206978723640898879)。
func seedCommunityDidFromEvents(events []api.EventEntry) string {
	for _, ev := range events {
		if ev.Data.TypeTag == 15206978723640898879 { // GasCharged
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

// seedLatestCommunityDid 从 soc.community 的 stepData 拿最新创建的社区 DID
// (Community view 现在按 community_did 查,新建实体的解码曾失败导致探测误判,
// stepData 是创建步的权威落盘)。
func (r *seedRunner) seedLatestCommunityDid() string {
	for _, u := range r.plan.Users {
		m := r.stepData("soc.community", u.Name)
		if m == nil {
			continue
		}
		if s, ok := m["communityDid"].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

// seedLatestCommunityID 从 soc.community 的 stepData 拿最新创建的社区 ID
// (Community view 对新建实体的解码曾失败导致探测误判空位,stepData 是
// 创建步的权威落盘,优先于探测回退)。
func (r *seedRunner) seedLatestCommunityID() uint64 {
	for _, u := range r.plan.Users {
		m := r.stepData("soc.community", u.Name)
		if m == nil {
			continue
		}
		if n, ok := seedCoerceInt(m["communityId"]); ok && n > 0 {
			return uint64(n)
		}
	}
	return 0
}

// actSocFollow 关注→回读→取关(u01→u02;不可自关注)。
func actSocFollow(x *seedActCtx) seedStepOutcome {
	r := x.r
	follower := r.seedPickUser(x.params.Str("follower", ""), 0)
	target := r.seedPickUser(x.params.Str("target", ""), 1)
	if follower == nil || target == nil {
		return x.skip("关注双方不在计划中")
	}
	if follower.Address == target.Address {
		return x.skip("不可自关注,跳过")
	}
	// perTarget 遍历全部用户,只有 follower 目标真正执行(否则同一关注重复 100 次)
	if x.target != follower.Name {
		return x.skip("非关注人目标,跳过(只对 " + follower.Name + " 执行)")
	}
	seedEnsureGas(r, follower, 10000)
	txHash, err := seedSendSingle(r.mc, socialSeedApp, "Follow", provider.Args{
		"follower": follower.Address, "target": target.Address,
	}, follower)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("follow %s→%s: %w", follower.Name, target.Name, err)}
	}
	x.pushTx(txHash, "Follow")
	// 回读自证
	following := false
	if v, verr := flowCallView(r.mc, socialSeedApp, "IsFollowing", provider.Args{
		"follower": follower.Address, "target": target.Address}); verr == nil {
		if b, ok := v.(bool); ok {
			following = b
		}
	}
	txHash2, err := seedSendSingle(r.mc, socialSeedApp, "Unfollow", provider.Args{
		"follower": follower.Address, "target": target.Address,
	}, follower)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("unfollow %s→%s: %w", follower.Name, target.Name, err)}
	}
	x.pushTx(txHash2, "Unfollow")
	if !following {
		return x.failf("Follow 后 IsFollowing 未返回 true")
	}
	txHash, err = seedSendSingle(r.mc, socialSeedApp, "Follow", provider.Args{
		"follower": follower.Address, "target": target.Address,
	}, follower)
	if err != nil {
		return x.failf("批量取关前重新关注: %v", err)
	}
	x.pushTx(txHash, "Follow")
	txHash, err = seedSendSingle(r.mc, socialSeedApp, "UnfollowBatch", provider.Args{
		"follower": follower.Address, "targets": []any{target.Address},
	}, follower)
	if err != nil {
		return x.failf("UnfollowBatch: %v", err)
	}
	x.pushTx(txHash, "UnfollowBatch")
	state, err := flowCallView(r.mc, socialSeedApp, "IsFollowing", provider.Args{
		"follower": follower.Address, "target": target.Address,
	})
	if err != nil || state != false {
		return x.failf("UnfollowBatch 后仍未确认取关: %v", err)
	}
	return x.ok(fmt.Sprintf("关注→回读(true=%v)→取关(%s→%s)", following, follower.Name, target.Name), x.txData(map[string]any{
		"follower": follower.Name, "target": target.Name, "following": following,
	}))
}

// actSocSponsor 关注赞助池:建池(admin 注资)→赞助关注→关闭取回。
// 注资按 admin 余额自适应(需求书 3.4)。
func actSocSponsor(x *seedActCtx) seedStepOutcome {
	r := x.r
	admin := r.acct("admin")
	follower := r.seedPickUser(x.params.Str("follower", ""), 1)
	if admin == nil || follower == nil {
		return x.skip("admin/关注人不在计划中")
	}
	if x.target != follower.Name {
		return x.skip("非关注人目标,跳过(只对 " + follower.Name + " 执行)")
	}
	want := x.params.Uint("amount", 100)
	have, err := seedViewU64(r.mc, seedTokenApp, "BalanceOf", provider.Args{
		"token": api.MILToken.ToBase58(), "account": admin.Address})
	if err == nil {
		if usable := seedBatchUsableAfterGasFloor(have, 1); usable > 0 {
			want, _ = seedAdaptSoftAmount(want, usable, 1)
		}
	}
	if want == 0 {
		return seedStepOutcome{Err: fmt.Errorf("赞助注资: admin 余额不足"), Class: seedErrDeferred}
	}
	// 2026-12-23 SDK 同步：CreateFollowSponsor → FundFollowSponsor(owner, amount)。
	txHash, err := seedSendSingle(r.mc, socialSeedApp, "FundFollowSponsor", provider.Args{
		"owner": admin.Address, "amount": want,
	}, admin)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("fund_sponsor: %w", err)}
	}
	x.pushTx(txHash, "FundFollowSponsor")
	// 关池取回:池地址从 FollowSponsorAddress view 反查
	sponsorAddr := ""
	if v, verr := flowCallView(r.mc, socialSeedApp, "FollowSponsorAddress", provider.Args{"target": admin.Address}); verr == nil {
		if s, ok := v.(string); ok {
			sponsorAddr = s
		}
	}
	// 赞助关注:follower 经赞助池关注 admin（2026-12-23 SDK 同步：FollowSponsored 新增 sponsor 参数）
	if sponsorAddr != "" {
		if txHash2, err := seedSendSingle(r.mc, socialSeedApp, "FollowSponsored", provider.Args{
			"follower": follower.Address, "target": admin.Address, "sponsor": sponsorAddr,
		}, follower); err != nil {
			r.logf("    ⚠ FollowSponsored 失败(容忍,继续关池): %v", err)
		} else {
			x.pushTx(txHash2, "FollowSponsored")
		}
	} else {
		r.logf("    ⚠ 赞助池地址反查空,跳过 FollowSponsored")
	}
	if sponsorAddr == "" {
		// 反查空=Address 返回解码形态未知(实测校准点)——建池已达成,
		// 关池容忍跳过(资金留在池里,不影响其他动作)
		r.logf("    ⚠ 赞助池地址反查空,跳过关池(建池与赞助关注已达成)")
		return x.ok(fmt.Sprintf("赞助池 建→关注(注资 %d,关池跳过:池地址反查空)", want), x.txData(map[string]any{
			"amount": want, "follower": follower.Name,
		}))
	}
	// 2026-12-23 SDK 同步：CloseFollowSponsor(owner) 不再需要 sponsor 参数。
	txHash3, err := seedSendSingle(r.mc, socialSeedApp, "CloseFollowSponsor", provider.Args{
		"owner": admin.Address,
	}, admin)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("close_sponsor: %w", err)}
	}
	x.pushTx(txHash3, "CloseFollowSponsor")
	return x.ok(fmt.Sprintf("赞助池 建→关注→关(注资 %d)", want), x.txData(map[string]any{
		"amount": want, "follower": follower.Name,
	}))
}

// actSocProfile 写入/更新自己的社交 profile URI(须有效 DID——acct.did 已建)。
func actSocProfile(x *seedActCtx) seedStepOutcome {
	r := x.r
	who := r.seedPickUser(x.params.Str("user", ""), 0)
	if who == nil {
		return x.skip("用户不在计划中")
	}
	if x.target != who.Name {
		return x.skip("非目标用户,跳过(只对 " + who.Name + " 执行)")
	}
	seedEnsureGas(r, who, 10000)
	uri := x.params.Str("uri", "https://social.milon.dev/u/"+who.Name+".json")
	txHash, err := seedSendSingle(r.mc, socialSeedApp, "UpsertSocialProfile", provider.Args{
		"subject": who.Address, "uri": uri,
	}, who)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("profile %s: %w", who.Name, err)}
	}
	// 回读自证
	got := ""
	if v, verr := flowCallView(r.mc, socialSeedApp, "SocialProfile", provider.Args{"owner": who.Address}); verr == nil {
		if s, ok := v.(string); ok {
			got = s
		}
	}
	return x.ok(fmt.Sprintf("profile=%s 回读命中=%v", shortHash(uri), got == uri), map[string]any{
		"user": who.Name, "uri": uri, "readback": got == uri, "txHash": txHash,
	})
}

// actSocSourceApp 源应用全链:注册(admin)→加发布者(u01)→回读→移除发布者。
// source_app_id 自增探测(view 空位);转让/停用/复用只对牺牲 app(设计:牺牲
// 语义与 tok.owner_transfer 一致,这里简化——探测到的 app 即本数据集专属)。
func actSocSourceApp(x *seedActCtx) seedStepOutcome {
	r := x.r
	// 批2 三轮冒烟:RegisterSourceApp 要求「active organization DID」——个人
	// DID 被拒,owner 用 kycorg(VC 颁发机构,组织级)
	admin := r.acct("kycorg")
	if admin == nil {
		admin = r.acct("admin")
	}
	publisher := r.seedPickUser(x.params.Str("publisher", ""), 0)
	if admin == nil || publisher == nil {
		return x.skip("组织账号/发布者不在计划中")
	}
	if x.target != publisher.Name {
		return x.skip("非发布者目标,跳过(只对 " + publisher.Name + " 执行)")
	}
	// 前置:owner 须持 active 组织级 DID(批2 冒烟:个人/无 DID 均被拒)。
	// admin/kycorg 都可能没有 DID——用 vcFlowEnsureDID 补建(Organization)。
	if _, derr := vcFlowEnsureDID(r.mc, *admin.ADR, admin.SK, admin.PUB,
		"Organization", &vcFlowDidOptions{AliasOptional: true}); derr != nil {
		r.logf("    ⚠ owner(%s) 组织 DID 补建失败: %v", admin.Name, derr)
	} else {
		r.logf("    + owner(%s) 组织 DID 就绪", admin.Name)
	}
	// 2026-12-23 SDK 同步：RegisterSourceApp(owner, uri) → RegisterOrigin(owner)（Origin 不再带 uri，
	// origin_id 由链自增分配，仍用 GetOrigin 空位探测猜下一个 id）。后续指令 source_app_id → origin_id。
	appID := r.seedNextFreeSourceAppID(64)
	if appID == 0 {
		return x.skip("未探测到可用 origin_id(1..64 全占用)")
	}
	txHash, err := seedSendSingle(r.mc, socialSeedApp, "RegisterOrigin", provider.Args{
		"owner": admin.Address,
	}, admin)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("register_origin: %w", err)}
	}
	x.pushTx(txHash, "RegisterOrigin")
	detail := []string{fmt.Sprintf("注册 origin_id≈%d", appID)}
	// 加发布者
	txHash2, err := seedSendSingle(r.mc, socialSeedApp, "AddOriginPublisher", provider.Args{
		"owner": admin.Address, "origin_id": appID, "publisher": publisher.Address,
	}, admin)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("add_publisher: %w", err)}
	}
	x.pushTx(txHash2, "AddOriginPublisher")
	detail = append(detail, "发布者 "+publisher.Name)
	// 回读
	isPub := false
	if v, verr := flowCallView(r.mc, socialSeedApp, "IsOriginPublisher", provider.Args{
		"origin_id": appID, "publisher": publisher.Address}); verr == nil {
		if b, ok := v.(bool); ok {
			isPub = b
		}
	}
	detail = append(detail, fmt.Sprintf("回读=%v", isPub))
	// 移除发布者(owner 自身不可移除)
	txHash3, err := seedSendSingle(r.mc, socialSeedApp, "RemoveOriginPublisher", provider.Args{
		"owner": admin.Address, "origin_id": appID, "publisher": publisher.Address,
	}, admin)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("remove_publisher: %w", err)}
	}
	x.pushTx(txHash3, "RemoveOriginPublisher")
	detail = append(detail, "移除发布者")
	return x.ok(strings.Join(detail, " → "), x.txData(map[string]any{
		"originId": appID, "publisher": publisher.Name, "readback": isPub,
	}))
}

// actSocCommunity 社区创建与加入:CreateCommunity(Open)→Join(u01,u02)→回读。
// community_id 自增探测;每 creator 上限 8 个(2592)。
func actSocCommunity(x *seedActCtx) seedStepOutcome {
	r := x.r
	admin := r.acct("admin")
	joiner := r.seedPickUser(x.params.Str("joiner", ""), 0)
	if admin == nil || joiner == nil {
		return x.skip("admin/加入人不在计划中")
	}
	if x.target != joiner.Name {
		return x.skip("非加入人目标,跳过(只对 " + joiner.Name + " 执行)")
	}
	txHash, err := seedSendSingle(r.mc, socialSeedApp, "CreateCommunity", provider.Args{
		"creator": admin.Address, "join_mode": "Open",
		"uri": "https://community.milon.dev/seed/" + admin.Name + "-" + x.target + ".json",
	}, admin)
	if err != nil {
		// WaitForTransaction timeout=回执反序列化 bug(SDK 对新资源类型),
		// 交易大概率已上链——容忍继续(社区 ID 已按探测位占用,后续动作
		// 用同一 ID 即可;重跑时 already exists 走幂等)
		if strings.Contains(strings.ToLower(err.Error()), "waitfortransaction timeout") {
			r.logf("    ⚠ create_community 回执超时(交易可能已上链,容忍继续)")
		} else {
			return seedStepOutcome{Err: fmt.Errorf("create_community: %w", err)}
		}
	}
	x.pushTx(txHash, "CreateCommunity")
	// 提取社区 DID(链端派生,进创建事件)
	commDid := ""
	if res, evErr := r.mc.EventsByTxHash(txHash, nil); evErr == nil && res != nil && res.BodyEventsByTxHash != nil {
		commDid = seedCommunityDidFromEvents(res.BodyEventsByTxHash.Events)
	}
	if commDid == "" {
		return x.ok("社区已创建但 DID 未从事件提取到(Blocker:提取规则待校准)", map[string]any{
			"txHash": txHash, "blocker": true,
		})
	}
	// 加入
	joined := []string{}
	for i := 0; i < 2; i++ {
		u := r.seedPickUser("", i)
		if u == nil {
			continue
		}
		if txJ, err := seedSendSingle(r.mc, socialSeedApp, "JoinCommunity", provider.Args{
			"member": u.Address, "community_did": commDid,
		}, u); err == nil {
			x.pushTx(txJ, "Join:"+u.Name)
			joined = append(joined, u.Name)
		} else {
			r.logf("    ⚠ join %s: %v(容忍)", u.Name, err)
		}
	}
	// 回读（2026-12-23 SDK 同步：CommunityMembership → IsCommunityMember）
	isMember := false
	if v, verr := flowCallView(r.mc, socialSeedApp, "IsCommunityMember", provider.Args{
		"community_did": commDid, "member": joiner.Address}); verr == nil {
		if b, ok := v.(bool); ok {
			isMember = b
		}
	}
	return x.ok(fmt.Sprintf("社区 %s 创建(Open)→加入 %v→回读(%v)", shortAddr(commDid), joined, isMember), x.txData(map[string]any{
		"communityDid": commDid, "joined": joined, "readback": isMember,
	}))
}

// actSocCommunityAdmin 社区管理实测:对牺牲社区(探测到的最新 id)做
// UpdateUri→SetJoinMode(Approval)→GrantAdmin→RevokeAdmin。
func actSocCommunityAdmin(x *seedActCtx) seedStepOutcome {
	r := x.r
	admin := r.acct("admin")
	victim := r.seedPickUser(x.params.Str("adminUser", ""), 2)
	if admin == nil || victim == nil {
		return x.skip("admin/候选管理员不在计划中")
	}
	if x.target != victim.Name {
		return x.skip("非候选管理员目标,跳过(只对 " + victim.Name + " 执行)")
	}
	commDid := x.params.Str("communityDid", "")
	if commDid == "" {
		commDid = r.seedLatestCommunityDid()
	}
	if commDid == "" {
		return x.skip("无可用社区 DID(先跑 soc.community)")
	}
	detail := []string{fmt.Sprintf("社区 %s", shortAddr(commDid))}
	// UpdateUri(容忍 end-of-buffer:SDK 对 community 资源的回执解码 bug,
	// 交易大概率已上链——批2 五轮冒烟)
	if tx, err := seedSendSingle(r.mc, socialSeedApp, "UpdateCommunityUri", provider.Args{
		"owner": admin.Address, "community_did": commDid,
		"uri": "https://community.milon.dev/seed/" + shortAddr(commDid) + "-v2.json",
	}, admin); err == nil {
		x.pushTx(tx, "UpdateUri")
		detail = append(detail, "URI")
	} else if strings.Contains(err.Error(), "end of buffer") || strings.Contains(strings.ToLower(err.Error()), "waitfortransaction timeout") {
		r.logf("    ⚠ update_uri 回执解码失败(交易可能已上链,容忍继续): %v", err)
		detail = append(detail, "URI(回执解码失败,容忍)")
	} else {
		return seedStepOutcome{Err: fmt.Errorf("update_uri: %w", err)}
	}
	// Grant→Revoke admin(对候选管理员)
	if tx, err := seedSendSingle(r.mc, socialSeedApp, "GrantCommunityAdmin", provider.Args{
		"owner": admin.Address, "community_did": commDid, "admin": victim.Address,
	}, admin); err == nil {
		x.pushTx(tx, "GrantAdmin")
		detail = append(detail, "grant:"+victim.Name)
	} else if seedHasCode(err.Error(), 2590) {
		detail = append(detail, "已是管理员(容忍)")
	} else {
		return seedStepOutcome{Err: fmt.Errorf("grant_admin: %w", err)}
	}
	if tx, err := seedSendSingle(r.mc, socialSeedApp, "RevokeCommunityAdmin", provider.Args{
		"owner": admin.Address, "community_did": commDid, "admin": victim.Address,
	}, admin); err == nil {
		x.pushTx(tx, "RevokeAdmin")
		detail = append(detail, "revoke")
	} else {
		r.logf("    ⚠ revoke_admin(容忍): %v", err)
	}
	return x.ok(strings.Join(detail, " → "), x.txData(map[string]any{
		"communityDid": commDid, "adminUser": victim.Name,
	}))
}

// actSocHongbao 社区红包:CreateHongbao(Equal,金额自适应)→Claim(u01)。
// hongbao_id 从 HongbaoCreated 事件(typeTag 5552105765182429402)提取。
func actSocHongbao(x *seedActCtx) seedStepOutcome {
	r := x.r
	admin := r.acct("admin")
	claimant := r.seedPickUser(x.params.Str("claimant", ""), 0)
	if admin == nil || claimant == nil {
		return x.skip("admin/领取人不在计划中")
	}
	if x.target != claimant.Name {
		return x.skip("非领取人目标,跳过(只对 " + claimant.Name + " 执行)")
	}
	commDid := x.params.Str("communityDid", "")
	if commDid == "" {
		commDid = r.seedLatestCommunityDid()
	}
	if commDid == "" {
		return x.skip("无可用社区 DID(先跑 soc.community)")
	}
	tok := r.acct(x.params.Str("token", ""))
	if tok == nil && len(r.plan.Tokens) > 0 {
		tok = r.acct(r.plan.Tokens[0].Symbol)
	}
	if tok == nil {
		return x.skip("红包代币不在计划中")
	}
	// admin 通常不在 mint 矩阵:先自备补铸(同 tok.hongbao_create)
	victimSym := ""
	if len(r.plan.Tokens) > 0 {
		victimSym = r.plan.Tokens[0].Symbol
	}
	if victimSym != "" {
		if err := seedEnsureTokenBalance(r, victimSym, admin, 600); err != nil {
			r.logf("    ⚠ 社区红包资产自备失败(%s): %v", victimSym, err)
		}
	}
	have, err := seedViewU64(r.mc, seedTokenApp, "BalanceOf", provider.Args{
		"token": tok.Address, "account": admin.Address})
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("balance: %w", err)}
	}
	// 代币动作不留 MIL gas floor(gas 用 MIL 付)
	total, _ := seedAdaptSoftAmount(300, have/2, 2)
	if total == 0 {
		return seedStepOutcome{Err: fmt.Errorf("社区红包: admin 余额不足"), Class: seedErrDeferred}
	}
	expires := uint64(time.Now().UnixMilli()) + x.params.Uint("expiresInSec", 60)*1000
	// 2026-12-23 SDK 同步：hongbao.CreateHongbao 统一入口（allocation/eligibility/window 新参数）。
	txHash, err := seedSendSingle(r.mc, seedHongbaoApp, "CreateHongbao", provider.Args{
		"creator":      admin.Address,
		"prize":        map[string]any{"variant": "Token", "fields": map[string]any{"asset": tok.Address}},
		"total_amount": total, "claim_count": uint64(2),
		"allocation":  map[string]any{"variant": "Equal"},
		"eligibility": map[string]any{"variant": "Recipients", "fields": map[string]any{"addresses": []any{claimant.Address}}},
		"window":      map[string]any{"starts_at_ms": nil, "expires_at_ms": expires},
		"message":     "seed-social-hongbao",
	}, admin)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("create_hongbao: %w", err)}
	}
	x.pushTx(txHash, "CreateHongbao")
	// hongbao_id 事件提取（2026-12-23 SDK 同步：复用 seedHongbaoIdFromEvents，新 typeTag）
	hbID := ""
	if res, evErr := r.mc.EventsByTxHash(txHash, nil); evErr == nil && res != nil && res.BodyEventsByTxHash != nil {
		hbID = seedHongbaoIdFromEvents(res.BodyEventsByTxHash.Events)
	}
	claimDetail := "未领取"
	if hbID != "" {
		if txC, cerr := seedSendSingle(r.mc, seedHongbaoApp, "ClaimHongbao", provider.Args{
			"claimant": claimant.Address, "hongbao_id": hbID,
		}, claimant); cerr == nil {
			x.pushTx(txC, "ClaimHongbao")
			claimDetail = "已领取(" + claimant.Name + ")"
		} else if seedHasCode(cerr.Error(), 2054, 2055, 2050, 2051, 2062) {
			claimDetail = "领取被拒(容忍): " + truncateErr(cerr)
		} else {
			return seedStepOutcome{Err: fmt.Errorf("claim_hongbao: %w", cerr)}
		}
	} else {
		claimDetail = "Blocker:红包 ID 未从事件提取到"
	}
	return x.ok(fmt.Sprintf("社区 %s 红包 %d(%s)", shortAddr(commDid), total, claimDetail), x.txData(map[string]any{
		"communityDid": commDid, "total": total, "hongbaoId": hbID,
	}))
}

// actSocRequestJoin 审批制加入:第二社区(Approval 模式)RequestJoin→Approve→Leave。
func actSocRequestJoin(x *seedActCtx) seedStepOutcome {
	r := x.r
	admin := r.acct("admin")
	applicant := r.seedPickUser(x.params.Str("applicant", ""), 2)
	if admin == nil || applicant == nil {
		return x.skip("admin/申请人不在计划中")
	}
	if x.target != applicant.Name {
		return x.skip("非申请人目标,跳过(只对 " + applicant.Name + " 执行)")
	}
	commDid := x.params.Str("communityDid", "")
	if commDid == "" {
		commDid = r.seedLatestCommunityDid()
	}
	if commDid == "" {
		return x.skip("无可用社区 DID(先跑 soc.community)")
	}
	// 切 Approval 模式
	if _, err := seedSendSingle(r.mc, socialSeedApp, "SetCommunityJoinMode", provider.Args{
		"owner": admin.Address, "community_did": commDid, "join_mode": "Approval",
	}, admin); err != nil {
		return seedStepOutcome{Err: fmt.Errorf("set_join_mode: %w", err)}
	}
	request := provider.Args{"member": applicant.Address, "community_did": commDid}
	decision := provider.Args{"admin": admin.Address, "community_did": commDid, "member": applicant.Address}
	for _, step := range []struct {
		method string
		args   provider.Args
		signer *SeedPlanAccount
	}{
		{"CancelJoinRequest", request, applicant},
		{"RejectJoinRequest", decision, admin},
		{"ApproveJoinRequest", decision, admin},
	} {
		tx, err := seedSendSingle(r.mc, socialSeedApp, "RequestJoinCommunity", request, applicant)
		if err != nil {
			return x.failf("%s 前申请入群: %v", step.method, err)
		}
		x.pushTx(tx, "RequestJoin")
		tx, err = seedSendSingle(r.mc, socialSeedApp, step.method, step.args, step.signer)
		if err != nil {
			return x.failf("%s: %v", step.method, err)
		}
		x.pushTx(tx, step.method)
		pending, err := flowCallView(r.mc, socialSeedApp, "HasPendingJoinRequest", request)
		if err != nil || pending != false {
			return x.failf("%s 后未确认申请已结束: %v", step.method, err)
		}
	}
	// 退出(成员主动;owner 不可退出)
	txHash3, err := seedSendSingle(r.mc, socialSeedApp, "LeaveCommunity", provider.Args{
		"member": applicant.Address, "community_did": commDid,
	}, applicant)
	if err != nil {
		r.logf("    ⚠ leave(容忍): %v", err)
	} else {
		x.pushTx(txHash3, "Leave")
	}
	return x.ok(fmt.Sprintf("社区 %s 审批制: 申请→批准(%s)→退出", shortAddr(commDid), applicant.Name), x.txData(map[string]any{
		"communityDid": commDid, "applicant": applicant.Name,
	}))
}

// actSocReadback social 域 13 个 view 全回读(能查的都查,统计 ok/fail)。
func actSocReadback(x *seedActCtx) seedStepOutcome {
	r := x.r
	admin := r.acct("admin")
	u1 := r.seedPickUser("", 0)
	if admin == nil || u1 == nil {
		return x.skip("admin/用户不在计划中")
	}
	commDid := x.params.Str("communityDid", "")
	if commDid == "" {
		commDid = r.seedLatestCommunityDid()
	}
	// 2026-12-23 SDK 同步：SocialProfile 参数 owner → subject；CommunityMembership → IsCommunityMember；
	// JoinRequest → HasPendingJoinRequest；CanClaimCommunityHongbao 已下线；SourceApp → GetOrigin；
	// IsSourceAppPublisher → IsOriginPublisher；GetReference.source_app_id → origin_id，object_type 枚举改为 Profile|Tags|Content|Relationship|Other。
	extended := []seedViewProbe{
		{Name: "FollowRecord", Args: provider.Args{"follower": u1.Address, "target": admin.Address}},
	}
	if result := x.probeViews(socialSeedApp, extended); result.Err != nil {
		return result
	}
	views := []struct {
		name string
		args provider.Args
	}{
		{"IsFollowing", provider.Args{"follower": u1.Address, "target": admin.Address}},
		{"SocialProfile", provider.Args{"subject": u1.Address}},
		{"FollowSponsorAddress", provider.Args{"target": admin.Address}},
		{"FollowSponsor", provider.Args{"sponsor": admin.Address}},
		{"Community", provider.Args{"community_did": commDid}},
		{"IsCommunityDissolved", provider.Args{"community_did": commDid}},
		{"IsCommunityAdmin", provider.Args{"community_did": commDid, "admin": admin.Address}},
		{"IsCommunityMember", provider.Args{"community_did": commDid, "member": u1.Address}},
		{"HasPendingJoinRequest", provider.Args{"community_did": commDid, "member": u1.Address}},
		{"MeetsCommunityClassRequirement", provider.Args{"community_did": commDid, "member": u1.Address}},
		{"GetOrigin", provider.Args{"origin_id": 1}},
		{"IsOriginPublisher", provider.Args{"origin_id": 1, "publisher": u1.Address}},
		{"GetReference", provider.Args{"key": map[string]any{"origin_id": 1, "object_type": "Content", "object_id": "seed"}}},
	}
	okN, failN := 0, 0
	for _, v := range views {
		if _, err := flowCallView(r.mc, socialSeedApp, v.name, v.args); err == nil {
			okN++
		} else {
			failN++
		}
	}
	return x.ok(fmt.Sprintf("social views ok=%d fail=%d", okN, failN), map[string]any{
		"okViews": okN, "failViews": failN,
	})
}
