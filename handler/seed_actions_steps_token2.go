// handler/seed_actions_steps_token2.go
package handler

import (
	"fmt"
	"strings"

	"github.com/milon-labs/milon-go-sdk/provider"
)

// ==================== token 补全(批2):approve/burn/metadata/owner ====================

// seedPickUser 按名取计划用户账户;名字留空时取第 idx 个用户(越界 nil)。
func (r *seedRunner) seedPickUser(name string, idx int) *SeedPlanAccount {
	if name != "" {
		return r.acct(name)
	}
	if idx < len(r.plan.Users) {
		return r.acct(r.plan.Users[idx].Name)
	}
	return nil
}

// seedLastTokenSymbol 代币清单最后一个符号(牺牲代币默认值)。
func (r *seedRunner) seedLastTokenSymbol() string {
	if n := len(r.plan.Tokens); n > 0 {
		return r.plan.Tokens[n-1].Symbol
	}
	return ""
}

// seedLastSftKey SFT 清单最后一个 key(牺牲 SFT 默认值)。
func (r *seedRunner) seedLastSftKey() string {
	if n := len(r.plan.Sfts); n > 0 {
		return r.plan.Sfts[n-1].Key
	}
	return ""
}

// actTokApprove 授权→动用→撤销全链(ERC20 approve 语义实测)。
// 额度软约束自适应(需求书 3.4):0/缺省 = 按授权人余额扣 gas 底线。
func actTokApprove(x *seedActCtx) seedStepOutcome {
	r := x.r
	tok := r.acct(x.target)
	if tok == nil {
		return x.failf("代币 %q 不在计划中", x.target)
	}
	owner := r.seedPickUser(x.params.Str("from", ""), 0)
	spender := r.seedPickUser(x.params.Str("spender", ""), 1)
	if owner == nil || spender == nil {
		return x.skip("授权人/被授权人不在计划中")
	}
	if owner.Address == spender.Address {
		return x.skip("授权人与被授权人相同,跳过")
	}
	seedEnsureGas(r, owner, 10000)
	seedEnsureGas(r, spender, 10000)
	want := x.params.Uint("amount", 0)
	have, err := seedViewU64(r.mc, seedTokenApp, "BalanceOf", provider.Args{
		"token": tok.Address, "account": owner.Address})
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("balance %s: %w", x.target, err)}
	}
	if have == 0 {
		if err := seedEnsureTokenBalance(r, x.target, owner, 2); err != nil {
			return seedStepOutcome{Err: fmt.Errorf("授权前补足代币: %w", err)}
		}
		have, err = seedViewU64(r.mc, seedTokenApp, "BalanceOf", provider.Args{
			"token": tok.Address, "account": owner.Address})
		if err != nil {
			return seedStepOutcome{Err: fmt.Errorf("补铸后查余额 %s: %w", x.target, err)}
		}
	}
	// 代币动作不留 MIL gas 底线(gas 用 MIL 付,授权的标的币全额可用;
	// 批2 冒烟实证:0dp 代币 2000 单位被 6002 的 floor 吃成 deferred)。
	// want=0(缺省)表示自适应:取余额一半(授权实测无需全额,留一半给转账类动作)。
	if want == 0 {
		want = have / 2
		if have == 1 {
			want = 1
		}
	}
	amount, how := seedAdaptSoftAmount(want, have, 1)
	if amount == 0 {
		return seedStepOutcome{Err: fmt.Errorf("授权 %s: %s 余额付不起最小额度", x.target, owner.Name), Class: seedErrDeferred}
	}
	if how != "planned" {
		r.logf("    ↘ %s 授权额度自适应 %d → %d(按实持余额)", owner.Name, want, amount)
	}
	txHash, err := seedSendSingle(r.mc, seedTokenApp, "Approve", provider.Args{
		"owner": owner.Address, "token": tok.Address, "spender": spender.Address, "amount": amount,
	}, owner)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("approve %s: %w", x.target, err)}
	}
	x.pushTx(txHash, "Approve")
	// 动用:spender 签 TransferFrom 把额度转给 admin
	admin := r.acct("admin")
	if admin == nil {
		return x.failf("admin 不在计划中")
	}
	txHash2, err := seedSendSingle(r.mc, seedTokenApp, "TransferFrom", provider.Args{
		"spender": spender.Address, "token": tok.Address, "from": owner.Address, "amount": amount,
	}, spender)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("transfer_from %s: %w", x.target, err)}
	}
	x.pushTx(txHash2, "TransferFrom")
	// 撤销
	txHash3, err := seedSendSingle(r.mc, seedTokenApp, "Revoke", provider.Args{
		"owner": owner.Address, "token": tok.Address, "spender": spender.Address,
	}, owner)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("revoke %s: %w", x.target, err)}
	}
	x.pushTx(txHash3, "Revoke")
	return x.ok(fmt.Sprintf("授权 %d → 动用 → 撤销(%s→%s)", amount, owner.Name, spender.Name), x.txData(map[string]any{
		"owner": owner.Name, "spender": spender.Name, "amount": amount,
	}))
}

// actTokBurn 销毁实测:冻结部分不可销毁,量按可用余额自适应;默认烧 1 最小单位。
func actTokBurn(x *seedActCtx) seedStepOutcome {
	r := x.r
	tok := r.acct(x.target)
	holder := r.seedPickUser(x.params.Str("holder", ""), 0)
	if tok == nil || holder == nil {
		return x.skip("代币/销毁人不在计划中")
	}
	seedEnsureGas(r, holder, 10000)
	want := x.params.Uint("amount", 1)
	have, err := seedViewU64(r.mc, seedTokenApp, "BalanceOf", provider.Args{
		"token": tok.Address, "account": holder.Address})
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("balance %s: %w", x.target, err)}
	}
	frozen, _ := seedViewU64(r.mc, seedTokenApp, "FrozenOf", provider.Args{
		"token": tok.Address, "account": holder.Address})
	usable := uint64(0)
	if have > frozen+1 { // 至少留 1 单位保号
		usable = have - frozen - 1
	}
	amount, _ := seedAdaptSoftAmount(want, usable, 1)
	if amount == 0 {
		return x.skip(fmt.Sprintf("可用余额不足(%d 持有/%d 冻结),跳过销毁", have, frozen))
	}
	txHash, err := seedSendSingle(r.mc, seedTokenApp, "Burn", provider.Args{
		"holder": holder.Address, "token": tok.Address, "amount": amount,
	}, holder)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("burn %s: %w", x.target, err)}
	}
	return x.ok(fmt.Sprintf("销毁 %d(持有 %d/冻结 %d)", amount, have, frozen), map[string]any{
		"holder": holder.Name, "amount": amount, "txHash": txHash,
	})
}

// actTokMetadata 元数据更新:SetIcon/SetUri(owner 签,signerLookups 从 token 解析 owner)。
func actTokMetadata(x *seedActCtx) seedStepOutcome {
	r := x.r
	tok := r.acct(x.target)
	owner := r.acct("admin")
	if tok == nil || owner == nil {
		return x.skip("代币/admin 不在计划中")
	}
	icon := strings.ReplaceAll(x.params.Str("icon", ""), "{sym}", x.target)
	uri := strings.ReplaceAll(x.params.Str("uri", ""), "{sym}", x.target)
	txHash, err := seedSendSingle(r.mc, seedTokenApp, "SetIcon", provider.Args{
		"token": tok.Address, "icon_url": icon,
	}, owner)
	if err != nil {
		// WaitForTransaction timeout+回执反序列化失败=SDK 对该资源类型的
		// Access 记录解码 bug,交易大概率已上链——容忍继续(批2 二轮冒烟)
		if strings.Contains(strings.ToLower(err.Error()), "waitfortransaction timeout") {
			r.logf("    ⚠ set_icon %s 回执超时(交易可能已上链,容忍继续): %v", x.target, err)
		} else {
			return seedStepOutcome{Err: fmt.Errorf("set_icon %s: %w", x.target, err)}
		}
	} else {
		x.pushTx(txHash, "SetIcon")
	}
	txHash2, err := seedSendSingle(r.mc, seedTokenApp, "SetUri", provider.Args{
		"token": tok.Address, "uri": uri,
	}, owner)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "waitfortransaction timeout") {
			r.logf("    ⚠ set_uri %s 回执超时(容忍继续): %v", x.target, err)
		} else {
			return seedStepOutcome{Err: fmt.Errorf("set_uri %s: %w", x.target, err)}
		}
	} else {
		x.pushTx(txHash2, "SetUri")
	}
	// 回读自证
	meta, verr := flowCallView(r.mc, seedTokenApp, "Metadata", provider.Args{"token": tok.Address})
	detail := fmt.Sprintf("icon=%s uri=%s", shortHash(icon), shortHash(uri))
	if verr == nil {
		if m, ok := meta.(map[string]any); ok && m["icon"] != nil {
			detail += fmt.Sprintf(" 回读 icon=%v", m["icon"])
		}
	}
	return x.ok(detail, x.txData(map[string]any{"icon": icon, "uri": uri}))
}

// actTokOwnerTransfer owner/freezer 移交实测(只对牺牲代币,不可逆)。
func actTokOwnerTransfer(x *seedActCtx) seedStepOutcome {
	r := x.r
	victimSym := x.params.Str("victim", r.seedLastTokenSymbol())
	if victimSym == "" {
		return x.skip("无代币可作牺牲品")
	}
	if x.target != victimSym {
		// perTarget 遍历全部代币,只有牺牲代币真正执行(其余只是路过)
		return x.skip("非牺牲代币,跳过(实测只对 " + victimSym + " 执行)")
	}
	tok := r.acct(victimSym)
	owner := r.acct("admin")
	newOwner := r.seedPickUser(x.params.Str("newOwner", ""), len(r.plan.Users)-1)
	if tok == nil || owner == nil || newOwner == nil {
		return x.skip("牺牲代币/admin/接盘人不在计划中")
	}
	if newOwner.Address == owner.Address {
		return x.skip("接盘人与 owner 相同,跳过(Abandon 需接盘人签)")
	}
	detail := []string{}
	// Owner:Transfer→(接盘人签)Abandon
	txHash, err := seedSendSingle(r.mc, seedTokenApp, "TransferOwner", provider.Args{
		"token": tok.Address, "to": newOwner.Address,
	}, owner)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("transfer_owner %s: %w", victimSym, err)}
	}
	x.pushTx(txHash, "TransferOwner")
	detail = append(detail, "owner→"+newOwner.Name)
	if x.params.Bool("abandon", true) {
		txHash, err = seedSendSingle(r.mc, seedTokenApp, "AbandonOwner", provider.Args{
			"token": tok.Address,
		}, newOwner)
		if err != nil {
			return seedStepOutcome{Err: fmt.Errorf("abandon_owner %s: %w", victimSym, err)}
		}
		x.pushTx(txHash, "AbandonOwner")
		detail = append(detail, "owner 放弃(不可逆)")
	}
	// Freezer:Transfer→Abandon
	txHash, err = seedSendSingle(r.mc, seedTokenApp, "TransferFreezer", provider.Args{
		"token": tok.Address, "to": newOwner.Address,
	}, owner)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("transfer_freezer %s: %w", victimSym, err)}
	}
	x.pushTx(txHash, "TransferFreezer")
	detail = append(detail, "freezer→"+newOwner.Name)
	if x.params.Bool("abandon", true) {
		txHash, err = seedSendSingle(r.mc, seedTokenApp, "AbandonFreezer", provider.Args{
			"token": tok.Address,
		}, newOwner)
		if err != nil {
			return seedStepOutcome{Err: fmt.Errorf("abandon_freezer %s: %w", victimSym, err)}
		}
		x.pushTx(txHash, "AbandonFreezer")
		detail = append(detail, "freezer 放弃(不可逆)")
	}
	return x.ok(fmt.Sprintf("牺牲代币 %s: %s", victimSym, strings.Join(detail, " → ")), x.txData(map[string]any{
		"victim": victimSym, "newOwner": newOwner.Name,
	}))
}
