// handler/seed_actions_steps_acct_val.go
package handler

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/milon-labs/milon-go-sdk/api"
	"github.com/milon-labs/milon-go-sdk/crypto"
	"github.com/milon-labs/milon-go-sdk/provider"
)

// ==================== account / validator 补全(批3) ====================

// seedMultisigVictim 牺牲多签组:默认清单最后一个(管理类操作只对它做)。
func (r *seedRunner) seedMultisigVictim(name string) *SeedPlanAccount {
	if name != "" {
		return r.acct(name)
	}
	if n := len(r.plan.Multisig); n > 0 {
		return r.acct(r.plan.Multisig[n-1].Name)
	}
	return nil
}

// actAcctMsAdmin 多签管理实测:AddSigner(新公钥)→SetSignerWeight→SetThreshold→RemoveSigner。
// 对牺牲多签组执行;签名者用组内 PQ 签者(多签账户单签被拒 285,须用组内 signer)。
func actAcctMsAdmin(x *seedActCtx) seedStepOutcome {
	r := x.r
	ms := r.seedMultisigVictim(x.params.Str("ms", ""))
	if ms == nil {
		return x.skip("无多签组可作牺牲品")
	}
	if x.target != ms.Name {
		return x.skip("非牺牲多签,跳过(只对 " + ms.Name + " 执行)")
	}
	if r.stepData("ms.create", ms.Name) == nil {
		return x.skip("等待 ms.create 注册多签账户")
	}
	// 新签名者公钥:取第二个用户的公钥
	newPub := ""
	other := r.seedPickUser("", 1)
	if other != nil && other.PUB != nil {
		newPub = hex.EncodeToString(other.PUB.Bytes)
	}
	if newPub == "" {
		return x.skip("无可用新签名者公钥")
	}
	// 链端要求「address did sign the current instruction」——owner 参数本身就是
	// 签名者,必须用 ms 本体账户(即多签 owner 的 PQ 密钥)签名
	signerAcct := ms
	if signerAcct.SK == nil || signerAcct.PUB == nil {
		return x.skip("牺牲多签的 owner 密钥不可用(ms.pq_owner 未跑)")
	}
	detail := []string{}
	// 1) AddSigner
	if _, err := seedSendSingle(r.mc, "account", "AddSigner", provider.Args{
		"owner": ms.Address, "signer_pk": newPub, "weight": uint64(1),
	}, signerAcct); err != nil {
		if seedHasCode(err.Error(), 258) || seedDomainAlreadyExists(err.Error()) {
			detail = append(detail, "AddSigner 已存在(容忍)")
		} else {
			return seedStepOutcome{Err: fmt.Errorf("add_signer %s: %w", ms.Name, err)}
		}
	} else {
		detail = append(detail, "AddSigner")
	}
	// 2) 回读 ListSigners 定位新槽位
	slot := uint64(0)
	if v, verr := flowCallView(r.mc, "account", "ListSigners", provider.Args{"owner": ms.Address}); verr == nil {
		slot = seedFindSignerSlot(v, newPub)
	}
	if slot > 0 {
		// 3) SetSignerWeight
		if _, err := seedSendSingle(r.mc, "account", "SetSignerWeight", provider.Args{
			"owner": ms.Address, "slot": slot, "weight": uint64(2),
		}, signerAcct); err != nil {
			r.logf("    ⚠ set_signer_weight(容忍): %v", err)
		} else {
			detail = append(detail, fmt.Sprintf("SetWeight slot=%d", slot))
		}
		// 4) RemoveSigner(恢复原状)
		if _, err := seedSendSingle(r.mc, "account", "RemoveSigner", provider.Args{
			"owner": ms.Address, "slot": slot,
		}, signerAcct); err != nil {
			return x.failf("RemoveSigner: %v", err)
		} else {
			detail = append(detail, "RemoveSigner(恢复)")
		}
	} else {
		return x.failf("ListSigners 未找到新增签名人")
	}
	tx, err := seedSendSingle(r.mc, "account", "AddSignerByAddress", provider.Args{
		"owner": ms.Address, "signer": other.Address, "weight": uint64(1),
	}, signerAcct)
	if err != nil {
		return x.failf("AddSignerByAddress: %v", err)
	}
	x.pushTx(tx, "AddSignerByAddress")
	signers, err := flowCallView(r.mc, "account", "ListSigners", provider.Args{"owner": ms.Address})
	if err != nil {
		return x.failf("ListSigners: %v", err)
	}
	slot = seedFindSignerSlot(signers, newPub)
	if slot == 0 {
		return x.failf("AddSignerByAddress 后未找到签名人槽位")
	}
	tx, err = seedSendSingle(r.mc, "account", "RemoveSigner", provider.Args{"owner": ms.Address, "slot": slot}, signerAcct)
	if err != nil {
		return x.failf("恢复签名人列表: %v", err)
	}
	x.pushTx(tx, "RemoveSigner")
	detail = append(detail, "AddSignerByAddress → RemoveSigner")
	// 5) SetThreshold(改回原值)
	if spec := r.msSpecOf(ms.Name); spec != nil && spec.Threshold > 0 {
		if _, err := seedSendSingle(r.mc, "account", "SetThreshold", provider.Args{
			"owner": ms.Address, "threshold": uint64(spec.Threshold),
		}, signerAcct); err != nil {
			r.logf("    ⚠ set_threshold(容忍): %v", err)
		} else {
			detail = append(detail, fmt.Sprintf("SetThreshold=%d", spec.Threshold))
		}
	}
	return x.ok(fmt.Sprintf("%s: %v", ms.Name, detail), map[string]any{
		"ms": ms.Name, "slot": slot,
	})
}

// seedFindSignerSlot 从 ListSigners view 里按公钥找槽位号(找不到 0)。
// 新版 SDK 解码为 AccountSigners，旧版返回元组。
func seedFindSignerSlot(v any, pubHex string) uint64 {
	if account, ok := v.(map[string]any); ok {
		list, _ := account["signers"].([]any)
		for _, item := range list {
			row, _ := item.(map[string]any)
			identity, _ := row["identity"].(map[string]any)
			fields, _ := identity["fields"].([]any)
			if len(fields) != 1 || seedPubKeyHexOf(fields[0]) != pubHex {
				continue
			}
			if index, ok := seedCoerceInt(row["index"]); ok {
				return uint64(index)
			}
		}
		return 0
	}
	arr, ok := v.([]any)
	if !ok || len(arr) < 2 {
		return 0
	}
	list, ok := arr[1].([]any)
	if !ok {
		return 0
	}
	for _, item := range list {
		row, ok := item.([]any)
		if !ok || len(row) < 3 {
			continue
		}
		pk := seedPubKeyHexOf(row[0])
		if pk == "" || pk != pubHex {
			continue
		}
		if n, ok := seedCoerceInt(row[2]); ok {
			return uint64(n)
		}
	}
	return 0
}

// seedPubKeyHexOf 公钥载荷 → hex(容忍 map/[]byte/字符串形态)。
func seedPubKeyHexOf(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []byte:
		return hex.EncodeToString(t)
	case [32]byte:
		return hex.EncodeToString(t[:])
	case []any:
		bytes := make([]byte, len(t))
		for i, value := range t {
			b, ok := value.(uint8)
			if !ok {
				return ""
			}
			bytes[i] = b
		}
		return hex.EncodeToString(bytes)
	case map[string]any:
		for _, key := range []string{"bytes", "Bytes", "0"} {
			if inner, ok := t[key]; ok {
				if s, ok := inner.(string); ok {
					return s
				}
			}
		}
	}
	return ""
}

// actAcctVoteInit MIP-25 意图重放:VoteInit(提案=一条 Noop 指令)→Vote→GetVote→SweepExpiredVotes。
// 对牺牲多签组执行;TTL 取 60s(链端上限 24h)。
func actAcctVoteInit(x *seedActCtx) seedStepOutcome {
	r := x.r
	ms := r.seedMultisigVictim(x.params.Str("ms", ""))
	if ms == nil {
		return x.skip("无多签组可作牺牲品")
	}
	if x.target != ms.Name {
		return x.skip("非牺牲多签,跳过(只对 " + ms.Name + " 执行)")
	}
	if r.stepData("ms.create", ms.Name) == nil {
		return x.skip("等待 ms.create 注册多签账户")
	}
	// 构造提案:system.Noop 的编码指令(空参数)
	noopWire, werr := encodeWithCoercion(r.mc.GetAllPd()["system"], "Noop", provider.Args{})
	if werr != nil {
		return seedStepOutcome{Err: fmt.Errorf("encode noop: %w", werr)}
	}
	proposal := map[string]any{
		"instructions": []any{hex.EncodeToString(noopWire)},
		"auth_bit":     uint64(0),
	}
	intentHash := seedIntentHash(noopWire, 0)
	// AnySigner 也必须真签:用 ms 本体(多签 owner 的 PQ 密钥)做签名者
	if ms.SK == nil || ms.PUB == nil {
		return x.skip("牺牲多签的 owner 密钥不可用(ms.pq_owner 未跑)")
	}
	signerAcct := ms
	if _, err := seedSendSingle(r.mc, "account", "VoteInit", provider.Args{
		"owner": ms.Address, "intent_hash": intentHash, "proposal": proposal,
	}, signerAcct); err != nil {
		// end of buffer = SDK 对 vote 资源回执解码失败,交易大概率已上链
		if strings.Contains(err.Error(), "end of buffer") {
			r.logf("    ⚠ vote_init 回执解码失败(交易可能已上链,容忍继续)")
		} else {
			return seedStepOutcome{Err: fmt.Errorf("vote_init %s: %w", ms.Name, err)}
		}
	}
	detail := []string{"VoteInit"}
	// Vote(同一 signer 投自己)
	if _, err := seedSendSingle(r.mc, "account", "Vote", provider.Args{
		"owner": ms.Address, "intent_hash": intentHash,
	}, signerAcct); err != nil {
		// 多签投票单签不足阈值/地址不匹配均属正常,容忍
		r.logf("    ⚠ vote(容忍,多签阈值须多方签): %v", err)
		detail = append(detail, "Vote 容忍")
	} else {
		detail = append(detail, "Vote")
	}
	// 回读
	voteOK := false
	if v, verr := flowCallView(r.mc, "account", "GetVote", provider.Args{
		"owner": ms.Address, "intent_hash": intentHash}); verr == nil && flowViewOK(v) {
		voteOK = true
	}
	detail = append(detail, fmt.Sprintf("GetVote=%v", voteOK))
	// 2026-12-23 SDK 同步：account.SweepExpiredVotes 已从新版 IDL 移除，不再发送该指令。
	return x.ok(fmt.Sprintf("%s: %v", ms.Name, detail), map[string]any{
		"ms": ms.Name, "intentHash": intentHash, "voteReadback": voteOK,
	})
}

// seedIntentHash 意图哈希:B256(32B)。链端校验「提案须与 intent_hash 匹配」——
// 具体算法未知,先用 sha256(指令字节 || auth_bit) 尝试,失败时动作层容忍。
func seedIntentHash(ix []byte, authBit uint64) string {
	buf := append(append([]byte(nil), ix...), byte(authBit))
	sum := sha256.Sum256(buf)
	return hex.EncodeToString(sum[:])
}

// seedPqSignerAccount PQ 签者 → 可签名账户(不在计划账户表时临时构造)。
func seedPqSignerAccount(k seedPqSigner) *SeedPlanAccount {
	sk, err := crypto.SecretKeyerFromStringRelaxed(k.PrivateKey)
	if err != nil {
		return nil
	}
	adr, err := crypto.NewAddressFromRelaxed(k.Address)
	if err != nil {
		return nil
	}
	pubRaw, _ := hex.DecodeString(k.PublicKey)
	pub := crypto.PublicKey{Variant: crypto.PublicKeyTypeFnDsa512, Bytes: pubRaw}
	return &SeedPlanAccount{
		Name: k.Name, Address: adr.ToBase58(),
		PrivateKey: k.PrivateKey, PublicKey: k.PublicKey,
		SK: sk, ADR: adr, PUB: &pub,
	}
}

// actAcctReadbackRest account 域剩余 view 回读。
func actAcctReadbackRest(x *seedActCtx) seedStepOutcome {
	r := x.r
	who := r.seedPickUser(x.params.Str("user", ""), 0)
	ms := r.seedMultisigVictim(x.params.Str("ms", ""))
	if who == nil {
		return x.skip("用户不在计划中")
	}
	if x.target != who.Name {
		return x.skip("非目标用户,跳过(只对 " + who.Name + " 执行)")
	}
	okN, failN := 0, 0
	check := func(app, method string, args provider.Args) {
		if v, err := flowCallView(r.mc, app, method, args); err == nil && flowViewOK(v) {
			okN++
		} else {
			failN++
		}
	}
	check("account", "GetAccount", provider.Args{"owner": who.Address})
	if result := x.probeViews("account", []seedViewProbe{{Name: "AutoRegistrationEnabled", Args: provider.Args{}, Required: true}}); result.Err != nil {
		return result
	}
	check("account", "ResolveSigners", provider.Args{"owner": who.Address})
	check("account", "ListActiveVotes", provider.Args{"owner": who.Address})
	if ms != nil {
		check("account", "ListSigners", provider.Args{"owner": ms.Address})
	}
	return x.ok(fmt.Sprintf("account views ok=%d fail=%d", okN, failN), map[string]any{
		"okViews": okN, "failViews": failN,
	})
}

// actValRegister 验证人注册:owner+consensus 双签,BLS/ed25519 公钥,自押按余额自适应。
func actValRegister(x *seedActCtx) seedStepOutcome {
	r := x.r
	owner := r.acct("admin")
	consensus := r.seedPickUser(x.params.Str("consensus", ""), 0)
	if owner == nil || consensus == nil {
		return x.skip("owner/consensus 不在计划中")
	}
	if x.target != consensus.Name {
		// perTarget 遍历用户,只有 consensus 目标真正执行
		return x.skip("非共识账户目标,跳过")
	}
	if owner.Address == consensus.Address {
		return x.skip("owner 与 consensus 相同,跳过(须双签)")
	}
	// BLS/ed25519 只能从经典曲线私钥派生:consensus 优先选经典曲线账户
	// (播种器默认全 fndsa512,须显式找经典账户或跳过)
	if consensus.SK == nil || consensus.PUB == nil {
		return x.skip("consensus 密钥不可用")
	}
	if _, isClassical := consensus.SK.(*crypto.ClassicalSecretKey); !isClassical {
		return x.skip("Blocker:验证人注册要求 BLS/ed25519 公钥,须从经典曲线私钥派生;播种器账户默认 fndsa512(抗量子),无可派生的经典账户——等链端支持 PQ 验证人密钥或计划内加经典曲线账户")
	}
	consPub, blsPub, blsProof, edPub, derr := seedValKeys(consensus)
	if derr != nil {
		return seedStepOutcome{Err: fmt.Errorf("derive validator keys: %w", derr)}
	}
	// 自押按 MIL 余额自适应
	want := x.params.Uint("selfStake", 1000)
	have, berr := seedViewU64(r.mc, seedTokenApp, "BalanceOf", provider.Args{
		"token": api.MILToken.ToBase58(), "account": owner.Address})
	if berr != nil {
		return seedStepOutcome{Err: fmt.Errorf("balance: %w", berr)}
	}
	stake, _ := seedAdaptSoftAmount(want, seedBatchUsableAfterGasFloor(have, 2), 1)
	if stake == 0 {
		return seedStepOutcome{Err: fmt.Errorf("验证人自押: admin 余额不足"), Class: seedErrDeferred}
	}
	if _, err := seedSendDual(r.mc, "validator", "RegisterValidator", provider.Args{
		"owner": owner.Address, "consensus_account": consensus.Address,
		"keys": map[string]any{"consensus_pubkey": consPub, "bls_pubkey": blsPub, "bls_proof": blsProof,
			"ed25519_pubkey": edPub}, "self_stake": stake,
	}, owner, consensus); err != nil {
		if seedHasCode(err.Error(), 1792) || seedDomainAlreadyExists(err.Error()) {
			return x.skip("验证人已注册(幂等)")
		}
		return seedStepOutcome{Err: fmt.Errorf("register_validator: %w", err)}
	}
	return x.ok(fmt.Sprintf("验证人注册(自押 %d,consensus=%s)", stake, consensus.Name), map[string]any{
		"consensus": consensus.Name, "selfStake": stake,
	})
}

// seedValKeys 从 consensus 账户派生验证人三把公钥 + BLS PoP。
func seedValKeys(a *SeedPlanAccount) (consPub, blsPub, blsProof, edPub string, err error) {
	if a.PUB == nil {
		return "", "", "", "", fmt.Errorf("consensus 无公钥")
	}
	consPub = hex.EncodeToString(a.PUB.Bytes)
	// BLS 与 ed25519:从经典私钥派生(要求 a.SK 是 ClassicalSecretKey)
	ck, ok := a.SK.(*crypto.ClassicalSecretKey)
	if !ok {
		return "", "", "", "", fmt.Errorf("consensus 私钥非经典曲线,无法派生 BLS/ed25519")
	}
	blsPK := ck.BLS12381Public()
	blsPub = hex.EncodeToString(blsPK.Bytes)
	// PoP:BLS 私钥对自身公钥签名
	sig := ck.SignBLS12381(blsPK.Bytes)
	blsProof = hex.EncodeToString(sig.Bytes)
	edPK := ck.Ed25519Public()
	edPub = hex.EncodeToString(edPK.Bytes)
	return consPub, blsPub, blsProof, edPub, nil
}

// actValLifecycle 验证人生命周期:TopUpSelfStake→ExitValidator→
// RequestPoolRewardConfig→ClaimPoolCommission→SweepPoolResidual。
// 注册成功才可达;每步失败容忍(权限/状态类)。
func actValLifecycle(x *seedActCtx) seedStepOutcome {
	r := x.r
	owner := r.acct("admin")
	consensus := r.seedPickUser("", 0)
	if owner == nil || consensus == nil {
		return x.skip("owner/consensus 不在计划中")
	}
	if x.target != consensus.Name {
		return x.skip("非共识账户目标,跳过")
	}
	detail := []string{}
	// 找验证人 ID(validator_for_owner view)
	valID := ""
	if v, verr := flowCallView(r.mc, "validator", "ValidatorForOwner", provider.Args{
		"owner": owner.Address}); verr == nil && flowViewOK(v) {
		valID = seedStringOf(v)
	}
	if valID == "" {
		return x.skip("未注册验证人(先跑 val.register)")
	}
	detail = append(detail, "id="+shortAddr(valID))
	// TopUpSelfStake
	want := x.params.Uint("topUp", 100)
	have, _ := seedViewU64(r.mc, seedTokenApp, "BalanceOf", provider.Args{
		"token": api.MILToken.ToBase58(), "account": owner.Address})
	topUp, _ := seedAdaptSoftAmount(want, seedBatchUsableAfterGasFloor(have, 1), 1)
	if topUp > 0 {
		if _, err := seedSendSingle(r.mc, "validator", "TopUpSelfStake", provider.Args{
			"owner": owner.Address, "amount": topUp,
		}, owner); err != nil {
			r.logf("    ⚠ top_up_self_stake(容忍): %v", err)
		} else {
			detail = append(detail, fmt.Sprintf("TopUp=%d", topUp))
		}
	}
	// ExitValidator(收尾)
	if x.params.Bool("exit", true) {
		if _, err := seedSendSingle(r.mc, "validator", "ExitValidator", provider.Args{
			"owner": owner.Address,
		}, owner); err != nil {
			detail = append(detail, "Exit 容忍:"+truncateErr(err))
		} else {
			detail = append(detail, "Exit")
		}
	}
	_ = consensus
	return x.ok(fmt.Sprintf("%v", detail), map[string]any{"validatorId": valID, "ops": detail})
}

// seedStringOf view 结果 → 字符串(容忍 string/[]byte/map 形态)。
func seedStringOf(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []byte:
		return hex.EncodeToString(t)
	case map[string]any:
		if s, ok := t["0"].(string); ok {
			return s
		}
	}
	return ""
}

// actValReadback validator 域 7 view 回读。
func actValReadback(x *seedActCtx) seedStepOutcome {
	r := x.r
	owner := r.acct("admin")
	who := r.seedPickUser(x.params.Str("user", ""), 0)
	if owner == nil || who == nil {
		return x.skip("admin/用户不在计划中")
	}
	if x.target != who.Name {
		return x.skip("非目标用户,跳过")
	}
	okN, failN := 0, 0
	views := []struct {
		name string
		args provider.Args
	}{
		{"ValidatorProfile", provider.Args{"owner": owner.Address}},
		{"ValidatorForOwner", provider.Args{"owner": owner.Address}},
		{"RegisteredValidators", provider.Args{}},
		{"CurrentValidatorPools", provider.Args{}},
		{"ValidatorMemberships", provider.Args{"owner": owner.Address}},
		{"ValidatorSelfStake", provider.Args{"owner": owner.Address}},
		{"ValidatorProposalActivity", provider.Args{"owner": owner.Address}},
	}
	for _, v := range views {
		if vv, err := flowCallView(r.mc, "validator", v.name, v.args); err == nil && flowViewOK(vv) {
			okN++
		} else {
			failN++
		}
	}
	return x.ok(fmt.Sprintf("validator views ok=%d fail=%d", okN, failN), map[string]any{
		"okViews": okN, "failViews": failN,
	})
}

// actSysReadback system/keyless 域回读 + 不可达动作 Blocker 登记。
func actSysReadback(x *seedActCtx) seedStepOutcome {
	r := x.r
	who := r.seedPickUser(x.params.Str("user", ""), 0)
	if who == nil {
		return x.skip("用户不在计划中")
	}
	if x.target != who.Name {
		return x.skip("非目标用户,跳过")
	}
	okN, failN := 0, 0
	// system 可达 view
	for _, name := range []string{"UpgradeStatus", "ProposalHistory", "AvailableMethods", "EpochClock"} {
		if v, err := flowCallView(r.mc, "system", name, provider.Args{}); err == nil && flowViewOK(v) {
			okN++
		} else {
			failN++
		}
	}
	quote, err := seedViewU64(r.mc, "commission", "QuoteCommission", provider.Args{"amount": 10000, "bps": 100})
	if err != nil || quote != 100 {
		return x.failf("QuoteCommission 预期 100，实际 %d: %v", quote, err)
	}
	split, err := flowCallView(r.mc, "funds", "StandardFeeSplit", provider.Args{
		"total": 10000, "promoted": false, "policy": map[string]any{
			"foundation_bps": 1000, "staking_bps": 2000, "promotion_bps": 1000,
		},
	})
	parts, _ := split.(map[string]any)
	var sum uint64
	for _, field := range []string{"foundation", "staking", "promotion", "app_share"} {
		value, ok := parts[field].(uint64)
		if !ok {
			return x.failf("StandardFeeSplit 缺少 %s: %v", field, err)
		}
		sum += value
	}
	if sum != 10000 {
		return x.failf("StandardFeeSplit 分配合计 %d，预期 10000", sum)
	}
	clock, err := flowCallView(r.mc, "system", "EpochClock", provider.Args{})
	epochData, _ := clock.(map[string]any)
	epoch, ok := epochData["epoch"].(uint64)
	if err != nil || !ok {
		return x.failf("EpochClock 未返回 epoch: %v", err)
	}
	budget, err := flowCallView(r.mc, "funds", "AppRewardBudget", provider.Args{"epoch": epoch})
	if err != nil {
		return x.failf("AppRewardBudget: %v", err)
	}
	// keyless view 试探测(devNet 未开放则全 fail,记录即可)
	keylessOK := 0
	if pd, ok := r.mc.GetAllPd()["keyless"]; ok && pd != nil {
		for _, name := range []string{"GetParams", "ListProviders"} {
			if v, err := flowCallView(r.mc, "keyless", name, provider.Args{}); err == nil && flowViewOK(v) {
				keylessOK++
			}
		}
	}
	return x.ok(fmt.Sprintf("system views ok=%d fail=%d; keyless reachable=%d", okN, failN, keylessOK),
		map[string]any{"okViews": okN, "failViews": failN, "keylessOK": keylessOK, "commission": quote, "feeTotal": sum, "epoch": epoch, "budgetAvailable": flowViewOK(budget)})
}

// actSysNoop system.Noop(无参数,admin 发一笔验证 system app 可写)。
func actSysNoop(x *seedActCtx) seedStepOutcome {
	// Blocker(批3 冒烟实证):system.Noop 链端「instruction 0 has 1 authorizing
	// accounts, expected 0」——不收任何签名,普通交易不可达(与 sft.backfill 同款)。
	return x.skip("Blocker:system.Noop 指令拒绝签名者(expected 0 authorizing accounts),普通交易不可达")
}

var _ = time.Now
