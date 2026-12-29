// handler/seed_actions_steps_sft2.go
package handler

import (
	"fmt"
	"strings"

	"github.com/milon-labs/milon-go-sdk/provider"
)

// ==================== sftoken 补全(批2):split/approve/attributes/authority/backfill/readback ====================

// sftSlotCtx 批2 sft 动作的槽位上下文:集合地址/槽位号/持有人/tokenId。
// 复用 sft.slot 落盘的 stepData;缺任何一项返回 ok=false(调用方 skip)。
type sftSlotCtx struct {
	sftAddr string
	holder  *SeedPlanAccount
	tokenID uint64
	slotID  uint64
}

func (r *seedRunner) sftSlotCtxOf(x *seedActCtx) (sftSlotCtx, bool) {
	var c sftSlotCtx
	sftKey, _ := seedSplitSceneTarget(x.target)
	spec := r.acct(sftKey)
	if spec == nil {
		return c, false
	}
	c.sftAddr = spec.Address
	m := r.stepData("sft.slot", x.target)
	if m == nil {
		return c, false
	}
	if n, ok := seedCoerceInt(m["slotId"]); ok {
		c.slotID = uint64(n)
	}
	ids := r.sftTokenIds(x.target)
	if len(ids) > 0 {
		c.tokenID = ids[len(ids)-1]
	}
	// 持有人:slot store 的 holder 名;缺省用第一个用户
	holderName, _ := m["holder"].(string)
	c.holder = r.seedPickUser(holderName, 0)
	if c.holder == nil || c.tokenID == 0 {
		return c, false
	}
	return c, true
}

// actSftSplit 拆份额:源持有人拆 1 份给第二个用户(新 token_id 派生实测)。
// 链端约束:amount>0(1286)、<源余额(1288)、≤持有量(1282)、接收者非本人(1287)。
func actSftSplit(x *seedActCtx) seedStepOutcome {
	r := x.r
	c, ok := r.sftSlotCtxOf(x)
	if !ok {
		return x.skip("槽位上下文不全(sft.slot 未跑或无持有人)")
	}
	spender := r.seedPickUser("", 1)
	if spender == nil || spender.Address == c.holder.Address {
		return x.skip("接收人不可用(须非持有人本人)")
	}
	seedEnsureGas(r, c.holder, 10000)
	seedEnsureGas(r, spender, 10000)
	// Split 要求 amount < 源余额(1288 FullBalanceSplit),即源 token 必须持 ≥2 份。
	// 批3 full 实跑(2026-12-11)实证:slot 每 token 各 1 份,先 Merge 两条同槽
	// token 再拆——但 Merge 需两条都在同一 slot 且都未冻结,reject_transfer 槽
	// 直接拒(transfer disabled)。改为:先读实际余额,≥2 才拆,否则用 Mint 铸
	// 一条新 token 到同槽再 Merge(admin 是 mint authority)。
	bal, berr := seedViewU64(r.mc, sftFlowIdentityApp, "BalanceOf", provider.Args{
		"sft": c.sftAddr, "token_id": c.tokenID, "owner": c.holder.Address})
	if berr != nil {
		burn := r.stepData("sft.post_burn", x.target)
		if id, ok := seedCoerceInt(burn["tokenId"]); ok && uint64(id) == c.tokenID &&
			strings.Contains(strings.ToLower(berr.Error()), "token not found") {
			return x.skip(fmt.Sprintf("token %d 已销毁，无法拆分", c.tokenID))
		}
		return seedStepOutcome{Err: fmt.Errorf("balance token %d: %w", c.tokenID, berr)}
	}
	if bal < 2 {
		// 2026-12-23 SDK 同步：新版 sftoken IDL 已移除 Merge 指令，无法再把补铸的新 token
		// 并入源 token 凑够 ≥2 份；直接跳过拆分（不再补铸）。
		return x.skip(fmt.Sprintf("源 token 余额 %d 不足 2 份；新版 sftoken IDL 已移除 Merge，无法合并凑份，跳过拆分", bal))
	}
	txHash, err := seedSendSingle(r.mc, sftFlowIdentityApp, "Split", provider.Args{
		"owner": c.holder.Address, "sft": c.sftAddr,
		"from_token_id": c.tokenID, "to": spender.Address, "amount": uint64(1),
	}, c.holder)
	if err != nil {
		// 不可转移槽:链端明确拒拆分,属预期(不是缺陷)
		if strings.Contains(strings.ToLower(err.Error()), "transfer is disabled") {
			return x.skip("该槽位不可转移(链端拒拆),预期行为")
		}
		return seedStepOutcome{Err: fmt.Errorf("split %s: %w", x.target, err)}
	}
	x.pushTx(txHash, "Split")
	return x.ok(fmt.Sprintf("拆 1 份 token%d → %s", c.tokenID, spender.Name), x.txData(map[string]any{
		"holder": c.holder.Name, "to": spender.Name, "tokenId": c.tokenID,
	}))
}

// actSftApprove 份额授权实测:Approve(spender)→RevokeApproval。
func actSftApprove(x *seedActCtx) seedStepOutcome {
	r := x.r
	c, ok := r.sftSlotCtxOf(x)
	if !ok {
		return x.skip("槽位上下文不全(sft.slot 未跑或无持有人)")
	}
	spender := r.seedPickUser(x.params.Str("spender", ""), 1)
	if spender == nil || spender.Address == c.holder.Address {
		return x.skip("被授权人不可用(须非持有人本人)")
	}
	seedEnsureGas(r, c.holder, 10000)
	txHash, err := seedSendSingle(r.mc, sftFlowIdentityApp, "Approve", provider.Args{
		"owner": c.holder.Address, "sft": c.sftAddr,
		"token_id": c.tokenID, "spender": spender.Address, "amount": uint64(1),
		"expires_at_ms": uint64(seedNowMillis() + 24*60*60*1000),
	}, c.holder)
	if err != nil {
		// burn 场景的 token 已销毁,授权必然 not found(预期)
		if seedHasCode(err.Error(), 1283) || strings.Contains(strings.ToLower(err.Error()), "token not found") {
			return x.skip(fmt.Sprintf("token %d 已销毁(burn 场景),授权不适用", c.tokenID))
		}
		return seedStepOutcome{Err: fmt.Errorf("approve %s: %w", x.target, err)}
	}
	x.pushTx(txHash, "Approve")
	approval, readErr := flowCallView(r.mc, sftFlowIdentityApp, "ApprovalOf", provider.Args{
		"sft": c.sftAddr, "token_id": c.tokenID, "owner": c.holder.Address, "spender": spender.Address,
	})
	txHash2, err := seedSendSingle(r.mc, sftFlowIdentityApp, "RevokeApproval", provider.Args{
		"owner": c.holder.Address, "sft": c.sftAddr,
		"token_id": c.tokenID, "spender": spender.Address,
	}, c.holder)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("revoke %s: %w", x.target, err)}
	}
	x.pushTx(txHash2, "RevokeApproval")
	if readErr != nil || !flowViewOK(approval) {
		return x.failf("ApprovalOf 未确认授权: %v", readErr)
	}
	return x.ok(fmt.Sprintf("份额 token%d 授权→撤销(%s→%s)", c.tokenID, c.holder.Name, spender.Name), x.txData(map[string]any{
		"holder": c.holder.Name, "spender": spender.Name, "tokenId": c.tokenID,
	}))
}

// actSftAttributes 槽位属性/封面/URI 更新(update author 签,即 admin)。
// attribute 约定:键=值,& 连接(SFT attribute 书写约定)。
func actSftAttributes(x *seedActCtx) seedStepOutcome {
	r := x.r
	c, ok := r.sftSlotCtxOf(x)
	if !ok {
		return x.skip("槽位上下文不全(sft.slot 未跑)")
	}
	author := r.acct("admin")
	if author == nil {
		return x.skip("admin 不在计划中")
	}
	attr := x.params.Str("attribute", "batch2=true&updated=seed")
	prefix := fmt.Sprintf("slot%d", c.slotID)
	steps := []struct {
		method string
		args   provider.Args
		label  string
	}{
		// author 是显式 Signer 参数(IDL 实参名,缺了编码层直接拒)
		// 2026-12-23 SDK 同步：SetSlotAttribute/SetSlotCoverUrl/SetSlotUri 三指令已合并为
		// SetClassMetadata(field: CoverUrl|Uri|Attribute, value)。
		{"SetClassMetadata", provider.Args{"author": author.Address, "sft": c.sftAddr, "class_id": c.slotID, "field": map[string]any{"variant": "Attribute"}, "value": attr}, "Attribute"},
		{"SetTokenMetadata", provider.Args{"author": author.Address, "sft": c.sftAddr, "token_id": c.tokenID, "field": map[string]any{"variant": "Attribute"}, "value": attr}, "TokenAttribute"},
		{"SetClassMetadata", provider.Args{"author": author.Address, "sft": c.sftAddr, "class_id": c.slotID, "field": map[string]any{"variant": "CoverUrl"}, "value": "https://picsum.photos/seed/" + prefix + "/96"}, "CoverUrl"},
		{"SetClassMetadata", provider.Args{"author": author.Address, "sft": c.sftAddr, "class_id": c.slotID, "field": map[string]any{"variant": "Uri"}, "value": "https://meta.milon.dev/slot/" + prefix + ".json"}, "Uri"},
	}
	detail := []string{}
	for _, s := range steps {
		txHash, err := seedSendSingle(r.mc, sftFlowIdentityApp, s.method, s.args, author)
		if err != nil {
			return seedStepOutcome{Err: fmt.Errorf("%s %s: %w", s.method, x.target, err)}
		}
		x.pushTx(txHash, s.label)
		detail = append(detail, s.label)
	}
	metadata, err := flowCallView(r.mc, sftFlowIdentityApp, "TokenMetadata", provider.Args{"sft": c.sftAddr, "token_id": c.tokenID})
	if err != nil || !flowViewOK(metadata) || !strings.Contains(fmt.Sprint(metadata), attr) {
		return x.failf("TokenMetadata 回读未匹配 token %d 的属性: %v", c.tokenID, err)
	}
	return x.ok(strings.Join(detail, " → ")+"("+attr+")", x.txData(map[string]any{
		"slotId": c.slotID, "attribute": attr,
	}))
}

// actSftMeta 集合级元数据:SetCoverUrl/SetUri(集合 owner=admin)。
func actSftMeta(x *seedActCtx) seedStepOutcome {
	r := x.r
	sftKey, _ := seedSplitSceneTarget(x.target)
	tok := r.acct(sftKey)
	author := r.acct("admin")
	if tok == nil || author == nil {
		return x.skip("SFT/admin 不在计划中")
	}
	txHash, err := seedSendSingle(r.mc, sftFlowIdentityApp, "SetCoverUrl", provider.Args{
		"owner": author.Address, "sft": tok.Address, "cover_url": "https://picsum.photos/seed/" + sftKey + "/128",
	}, author)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("set_cover %s: %w", sftKey, err)}
	}
	x.pushTx(txHash, "SetCoverUrl")
	txHash2, err := seedSendSingle(r.mc, sftFlowIdentityApp, "SetUri", provider.Args{
		"owner": author.Address, "sft": tok.Address, "uri": "https://meta.milon.dev/sft/" + sftKey + ".json",
	}, author)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("set_uri %s: %w", sftKey, err)}
	}
	x.pushTx(txHash2, "SetUri")
	return x.ok(fmt.Sprintf("集合 %s 封面/URI 已更新", sftKey), x.txData(map[string]any{"sft": sftKey}))
}

// actSftAuthorityTransfer 权限移交实测(牺牲 SFT 模式,同 tok.owner_transfer):
// TransferOwner/MintAuthority/UpdateAuthor/FreezeAuthority/RoyaltyRecipient 五笔,
// 接盘人=名单最后一个用户,不可逆,只对牺牲 SFT 执行。
func actSftAuthorityTransfer(x *seedActCtx) seedStepOutcome {
	r := x.r
	victim := x.params.Str("victim", r.seedLastSftKey())
	if victim == "" {
		return x.skip("无 SFT 可作牺牲品")
	}
	if x.target != victim {
		return x.skip("非牺牲 SFT,跳过(实测只对 " + victim + " 执行)")
	}
	tok := r.acct(victim)
	owner := r.acct("admin")
	newOwner := r.seedPickUser(x.params.Str("newOwner", ""), len(r.plan.Users)-1)
	if tok == nil || owner == nil || newOwner == nil {
		return x.skip("牺牲 SFT/admin/接盘人不在计划中")
	}
	if newOwner.Address == owner.Address {
		return x.skip("接盘人与 owner 相同,跳过")
	}
	steps := []struct {
		method string
		extra  provider.Args
		label  string
	}{
		{"TransferOwner", provider.Args{"new_owner": newOwner.Address}, "Owner"},
		{"TransferMintAuthority", provider.Args{"new_authority": newOwner.Address}, "MintAuthority"},
		{"TransferUpdateAuthor", provider.Args{"new_author": newOwner.Address}, "UpdateAuthor"},
		{"TransferFreezeAuthority", provider.Args{"new_authority": newOwner.Address}, "FreezeAuthority"},
		{"TransferRoyaltyRecipient", provider.Args{"new_recipient": newOwner.Address}, "RoyaltyRecipient"},
	}
	detail := []string{}
	for _, s := range steps {
		args := provider.Args{"sft": tok.Address}
		for k, v := range s.extra {
			args[k] = v
		}
		txHash, err := seedSendSingle(r.mc, sftFlowIdentityApp, s.method, args, owner)
		if err != nil {
			return seedStepOutcome{Err: fmt.Errorf("%s %s: %w", s.method, victim, err)}
		}
		x.pushTx(txHash, s.label)
		detail = append(detail, s.label+"→"+newOwner.Name)
	}
	return x.ok(fmt.Sprintf("牺牲 SFT %s: %s", victim, strings.Join(detail, " → ")), x.txData(map[string]any{
		"victim": victim, "newOwner": newOwner.Name,
	}))
}

// actSftBackfill 记账索引回填(链升级补偿操作,admin 执行)。
func actSftBackfill(x *seedActCtx) seedStepOutcome {
	r := x.r
	sftKey, _ := seedSplitSceneTarget(x.target)
	tok := r.acct(sftKey)
	admin := r.acct("admin")
	holder := r.seedPickUser("", 0)
	if tok == nil || admin == nil || holder == nil {
		return x.skip("SFT/admin/持有人不在计划中")
	}
	// 批2 冒烟实证:两条 Backfill 指令「expected 0 authorizing accounts」——
	// 不接受任何用户签名(链端迁移工具语义),普通交易不可达,登记 Blocker。
	return x.skip(fmt.Sprintf("Blocker:%s 的 Backfill 指令拒绝用户签名(expected 0 authorizing accounts),等链端开放或治理通道", sftKey))
}

// actSftReadbackSlot 槽位维度 view 回读。
func actSftReadbackSlot(x *seedActCtx) seedStepOutcome {
	r := x.r
	c, ok := r.sftSlotCtxOf(x)
	if !ok {
		return x.skip("槽位上下文不全(sft.slot 未跑)")
	}
	base := provider.Args{"sft": c.sftAddr}
	extended := []seedViewProbe{
		{Name: "ClassBalanceOf", Args: provider.Args{"sft": c.sftAddr, "class_id": c.slotID, "owner": c.holder.Address}, Required: true},
		{Name: "ActiveClassBalanceOf", Args: provider.Args{"sft": c.sftAddr, "class_id": c.slotID, "owner": c.holder.Address}, Required: true},
		{Name: "ClassTotalSupply", Args: provider.Args{"sft": c.sftAddr, "class_id": c.slotID}, Required: true},
		{Name: "ClassTotalMinted", Args: provider.Args{"sft": c.sftAddr, "class_id": c.slotID}, Required: true},
		{Name: "IsClassActive", Args: provider.Args{"sft": c.sftAddr, "class_id": c.slotID}, Required: true},
		{Name: "ClassMetadataOverride", Args: provider.Args{"sft": c.sftAddr, "class_id": c.slotID}},
		{Name: "TokenMetadata", Args: provider.Args{"sft": c.sftAddr, "token_id": c.tokenID}},
		{Name: "TokenInfo", Args: provider.Args{"sft": c.sftAddr, "token_id": c.tokenID}, Required: true},
	}
	if result := x.probeViews(sftFlowIdentityApp, extended); result.Err != nil {
		return result
	}
	views := []struct {
		name string
		args provider.Args
	}{
		{"ClassPolicy", provider.Args{"sft": c.sftAddr, "class_id": c.slotID}},
		{"ClassMetadata", provider.Args{"sft": c.sftAddr, "class_id": c.slotID}},
		{"IsClassTransferable", provider.Args{"sft": c.sftAddr, "class_id": c.slotID}},
		{"ClassOf", provider.Args{"sft": c.sftAddr, "token_id": c.tokenID}},
		{"BalanceOf", provider.Args{"sft": c.sftAddr, "token_id": c.tokenID, "owner": c.holder.Address}},
		{"FrozenOf", provider.Args{"sft": c.sftAddr, "token_id": c.tokenID, "owner": c.holder.Address}},
	}
	if base["account"] == nil {
		base["account"] = c.holder.Address
	}
	okN, failN := 0, 0
	for _, v := range views {
		if _, err := flowCallView(r.mc, sftFlowIdentityApp, v.name, v.args); err == nil {
			okN++
		} else {
			failN++
		}
	}
	return x.ok(fmt.Sprintf("slot views ok=%d fail=%d", okN, failN), map[string]any{
		"okViews": okN, "failViews": failN,
	})
}

// actSftReadbackRest 集合/总量维度 view 回读(牺牲 SFT 上另查权限四 view)。
func actSftReadbackRest(x *seedActCtx) seedStepOutcome {
	r := x.r
	sftKey, _ := seedSplitSceneTarget(x.target)
	tok := r.acct(sftKey)
	admin := r.acct("admin")
	holder := r.seedPickUser("", 0)
	if tok == nil || admin == nil || holder == nil {
		return x.skip("SFT/admin/持有人不在计划中")
	}
	extended := []seedViewProbe{
		{Name: "SftOwnerOf", Args: provider.Args{"sft": tok.Address}, Required: true},
	}
	if result := x.probeViews(sftFlowIdentityApp, extended); result.Err != nil {
		return result
	}
	views := []struct {
		name string
		args provider.Args
	}{
		{"SftMetadata", provider.Args{"sft": tok.Address}},
		{"RoyaltyInfo", provider.Args{"sft": tok.Address}},
		{"MintAuthority", provider.Args{"sft": tok.Address}},
		{"UpdateAuthor", provider.Args{"sft": tok.Address}},
		{"FreezeAuthority", provider.Args{"sft": tok.Address}},
		{"TotalBalanceOf", provider.Args{"sft": tok.Address, "owner": holder.Address}},
		{"TotalSupply", provider.Args{"sft": tok.Address}},
	}
	okN, failN := 0, 0
	for _, v := range views {
		if _, err := flowCallView(r.mc, sftFlowIdentityApp, v.name, v.args); err == nil {
			okN++
		} else {
			failN++
		}
	}
	return x.ok(fmt.Sprintf("token views ok=%d fail=%d", okN, failN), map[string]any{
		"okViews": okN, "failViews": failN,
	})
}
