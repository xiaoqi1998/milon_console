package handler

import (
	"fmt"

	milon "github.com/milon-labs/milon-go-sdk"
	"github.com/milon-labs/milon-go-sdk/api"
	"github.com/milon-labs/milon-go-sdk/crypto"
	"github.com/milon-labs/milon-go-sdk/provider"
)

// seedVcCredentialID 查 (issuer, credential_schema) 对应的凭证 ID（identity.CredentialId view）。
func seedVcCredentialID(mc *milon.Client, issuer, schema string) (string, error) {
	v, err := flowCallView(mc, vcFlowIdentityApp, "CredentialId", provider.Args{
		"issuer": issuer, "credential_schema": schema,
	})
	if err != nil {
		return "", err
	}
	if f, ok := v.(*api.ApiFailure); ok {
		return "", fmt.Errorf("credential id: %s", f.Message)
	}
	credID := credentialIDViewText(v)
	if credID == "" {
		return "", fmt.Errorf("credential id 为空(issuer=%s schema=%s)", issuer, schema)
	}
	return credID, nil
}

// seedVcLastSerial 读 VcLifecycle 的 last_serial（用于 RevokeVcThrough 全量撤销）。
func seedVcLastSerial(mc *milon.Client, subject, credID string) uint64 {
	if v, err := flowCallView(mc, vcFlowIdentityApp, "VcLifecycle", provider.Args{
		"subject": subject, "credential_id": credID,
	}); err == nil {
		if m, ok := v.(map[string]any); ok {
			if n, ok := seedCoerceInt(m["last_serial"]); ok && n > 0 {
				return uint64(n)
			}
		}
	}
	return 0
}

func parseSeedAddr(addrStr string) crypto.Address {
	addr, err := parseSeedAddress(addrStr)
	if err != nil {
		return crypto.Address{}
	}
	return *addr
}

// ==================== 播种器:sft / vc 模块 ====================
// sft 复用 sft_flow_handler.go 的自由函数内核;vc 按 vc_flow_handler.go
// 的七步链路拼装(领水/DID/组织/签发/披露/验证全为现成幂等函数)。

func (r *seedRunner) seedSftPostOps(sftSpec SeedSftSpec, sc SeedScenario, rec map[string]any) error {
	if len(sc.PostOps) == 0 || rec == nil {
		return nil
	}
	rawIds, _ := rec["tokenIds"].([]any)
	tokenIds := make([]uint64, 0, len(rawIds))
	for _, id := range rawIds {
		switch v := id.(type) {
		case float64:
			tokenIds = append(tokenIds, uint64(v))
		case uint64:
			tokenIds = append(tokenIds, v)
		}
	}
	if len(tokenIds) == 0 {
		return nil
	}
	admin := r.acct("admin")
	sftAddr := r.acct(sftSpec.Key).Address
	for i, op := range sc.PostOps {
		stage := fmt.Sprintf("post:%s:%s:%d", sftSpec.Key, sc.Key, i)
		if r.state.IsDone("sft", stage) {
			continue
		}
		switch op.Op {
		case "burn":
			holder := r.acct(op.By)
			tid := seedPickTokenId(tokenIds, op.Index)
			if _, err := seedSendSingle(r.mc, sftFlowIdentityApp, "Burn", provider.Args{
				"owner": holder.Address, "sft": sftAddr, "token_id": tid, "amount": uint64(1),
			}, holder); err != nil {
				if !seedHasCode(err.Error(), 1282, 1283) {
					return fmt.Errorf("burn: %w", err)
				}
				r.logf("  [%s/%s] burn token %d 已完成,跳过", sftSpec.Key, sc.Key, tid)
			} else {
				r.logf("  [%s/%s] burn token %d by %s ✓", sftSpec.Key, sc.Key, tid, op.By)
			}
			r.state.Mark("sft", stage, map[string]any{"op": "burn", "tokenId": tid})
		case "transfer":
			// 持有人是分发对象(op.By),不是 admin:admin 只是铸造签名方,
			// 代币份额初始落在各 dists 的 to 上。用 admin 作 owner 会恒报
			// insufficient token amount(token: N, available: 0)。
			holder := r.acct(op.By)
			tid := seedPickTokenId(tokenIds, op.Index)
			to := r.acct(op.To)
			// 幂等:持有者份额已为 0 且接收方已持有该 token(前次转出成功)则跳过,
			// 续跑不再把「已完成的转移」当成余额不足失败。仅凭持有者 0 不跳过——
			// 视图瞬断也会读成 0,须有接收方持有作旁证。
			if bal, berr := seedViewU64(r.mc, sftFlowIdentityApp, "BalanceOf", provider.Args{
				"sft": sftAddr, "token_id": tid, "owner": holder.Address,
			}); berr == nil && bal == 0 {
				if toBal, terr := seedViewU64(r.mc, sftFlowIdentityApp, "BalanceOf", provider.Args{
					"sft": sftAddr, "token_id": tid, "owner": to.Address,
				}); terr == nil && toBal > 0 {
					r.logf("  [%s/%s] transfer token %d 已完成(%s 份额 0、%s 持有),跳过",
						sftSpec.Key, sc.Key, tid, op.By, op.To)
					r.state.Mark("sft", stage, map[string]any{"op": "transfer", "tokenId": tid, "to": op.To, "skipped": "already"})
					break
				}
			}
			if _, err := seedSendSingle(r.mc, sftFlowIdentityApp, "Transfer", provider.Args{
				"owner": holder.Address, "sft": sftAddr, "token_id": tid,
				"to": to.Address, "amount": op.Amount,
			}, holder); err != nil {
				if !seedHasCode(err.Error(), 1282, 1283) {
					return fmt.Errorf("transfer: %w", err)
				}
				r.logf("  [%s/%s] transfer token %d 已完成,跳过", sftSpec.Key, sc.Key, tid)
			} else {
				r.logf("  [%s/%s] transfer token %d %s→%s ×%d ✓", sftSpec.Key, sc.Key, tid, op.By, op.To, op.Amount)
			}
			r.state.Mark("sft", stage, map[string]any{"op": "transfer", "tokenId": tid, "to": op.To})
		case "reject_transfer":
			by := r.acct(op.By)
			to := r.acct(op.To)
			tid := tokenIds[0]
			_, err := seedSendSingle(r.mc, sftFlowIdentityApp, "Transfer", provider.Args{
				"owner": by.Address, "sft": sftAddr, "token_id": tid,
				"to": to.Address, "amount": uint64(1),
			}, by)
			if err == nil {
				return fmt.Errorf("[%s/%s] 不可转移槽位竟然转移成功——环境异常!", sftSpec.Key, sc.Key)
			}
			r.logf("  [%s/%s] 拒绝转移实测 ✓ 被链端拦截", sftSpec.Key, sc.Key)
			r.state.Mark("sft", stage, map[string]any{"op": "reject_transfer"})
		case "freeze":
			holder := r.acct(op.By)
			tid := tokenIds[0]
			_, err := seedSendSingle(r.mc, sftFlowIdentityApp, "Freeze", provider.Args{
				"freezer": admin.Address, "sft": sftAddr, "token_id": tid, "owner": holder.Address,
			}, admin)
			// 1290=TokenFrozen(已冻结再冻结,幂等);1283=TokenNotFound(已完成销账)
			if err != nil && !seedHasCode(err.Error(), 1290, 1283) {
				return fmt.Errorf("freeze token: %w", err)
			}
			if err != nil {
				r.logf("  [%s/%s] freeze token %d 已完成,跳过", sftSpec.Key, sc.Key, tid)
			} else {
				r.logf("  [%s/%s] freeze token %d ✓ (owner=%s)", sftSpec.Key, sc.Key, tid, op.By)
			}
			r.state.Mark("sft", stage, map[string]any{"op": "freeze", "tokenId": tid})
		case "merge":
			// 2026-12-23 SDK 同步：新版 sftoken IDL 已移除 Merge 指令，后置合并操作跳过。
			r.logf("  [%s/%s] 新版 sftoken IDL 已移除 Merge，跳过 merge 后置操作", sftSpec.Key, sc.Key)
			r.state.Mark("sft", stage, map[string]any{"op": "merge", "skipped": "idl-merge-removed"})
		default:
			return fmt.Errorf("未知后置操作 %q", op.Op)
		}
		r.state.Save()
	}
	return nil
}

func seedPickTokenId(ids []uint64, index int) uint64 {
	if index < 0 {
		index = len(ids) + index
	}
	if index < 0 || index >= len(ids) {
		if len(ids) == 0 {
			return 0
		}
		return ids[0]
	}
	return ids[index]
}

// seedOverrideFromMap 把计划里的覆盖项 map 转 sftFlowMetadataOverride。
func seedOverrideFromMap(m map[string]any) *sftFlowMetadataOverride {
	if m == nil {
		return nil
	}
	out := &sftFlowMetadataOverride{}
	strPtr := func(key string) *string {
		if v, ok := m[key].(string); ok && v != "" {
			return &v
		}
		return nil
	}
	out.Name = strPtr("name")
	out.Symbol = strPtr("symbol")
	out.CoverUrl = strPtr("coverUrl")
	out.Metadata = strPtr("metadata")
	out.Attribute = strPtr("attribute")
	return out
}

// ---------- vc ----------

func (r *seedRunner) seedVcFlow(issuer, user *SeedPlanAccount, vi SeedVcIssuerSpec) error {
	items, err := IssueVcToAccount(r.mc, issuer, user, vi.SchemaPrefix, vi.SchemaCount, r.logf)
	if err != nil {
		return err
	}
	invalid := []string{}
	for _, it := range items {
		if !it.Valid {
			invalid = append(invalid, it.Schema)
		}
	}
	if len(invalid) > 0 {
		r.logf("  %s → %s: %d 张上链 ✓,%v 状态非有效(冻结/撤销,正常生命周期数据)",
			vi.IssuerName, user.Name, len(items), invalid)
	} else {
		r.logf("  %s → %s: %d 张凭证 全部有效 ✓", vi.IssuerName, user.Name, len(items))
	}
	return nil
}

// seedVcLifecycle 冻结(FreezeVcAttestation 按 credential_id)/撤销(RevokeVcAttestation 按 schema)。
func (r *seedRunner) seedVcLifecycle(op SeedLifecycleOp) error {
	issuer := r.acct(op.IssuerName)
	subject := r.acct(op.User)
	var vi *SeedVcIssuerSpec
	for i := range r.plan.VcIssuers {
		if r.plan.VcIssuers[i].IssuerName == op.IssuerName {
			vi = &r.plan.VcIssuers[i]
		}
	}
	if vi == nil {
		return fmt.Errorf("issuer %s 不在 VC 计划中", op.IssuerName)
	}
	switch op.Kind {
	case "freeze":
		credID, cerr := seedVcCredentialID(r.mc, issuer.Address, vi.Schema)
		if cerr != nil {
			return cerr
		}
		_, err := seedSendSingle(r.mc, vcFlowIdentityApp, "FreezeVcAttestation", provider.Args{
			"issuer": issuer.Address, "subject": subject.Address, "credential_id": credID,
		}, issuer)
		// 新节点码表与老 IDL 文档不一致(实测重复冻结报 1073),按消息语义容忍
		if err != nil && !containsFold(err.Error(), "frozen") && !seedHasCode(err.Error(), 1073, 1074, 1033) {
			return err
		}
	case "revoke":
		// 2026-12-23 SDK 同步：RevokeVcAttestation(按 schema) → RevokeVcThrough(按 credential_id + through_serial)。
		credID, cerr := seedVcCredentialID(r.mc, issuer.Address, vi.Schema)
		if cerr != nil {
			return cerr
		}
		serial := seedVcLastSerial(r.mc, subject.Address, credID)
		_, err := seedSendSingle(r.mc, vcFlowIdentityApp, "RevokeVcThrough", provider.Args{
			"issuer": issuer.Address, "subject": subject.Address, "credential_id": credID, "through_serial": serial,
		}, issuer)
		if err != nil && !containsFold(err.Error(), "revoked") && !seedHasCode(err.Error(), 1033, 1083, 1084) {
			return err
		}
	default:
		return fmt.Errorf("未知生命周期操作 %q", op.Kind)
	}
	// 链上状态回读（2026-12-23 SDK 同步：VcAttestationLifecycle → VcLifecycle(subject, credential_id)）
	if credID, cerr := seedVcCredentialID(r.mc, issuer.Address, vi.Schema); cerr == nil {
		if v, err := flowCallView(r.mc, vcFlowIdentityApp, "VcLifecycle", provider.Args{
			"subject": subject.Address, "credential_id": credID,
		}); err == nil {
			r.logf("  %s %s→%s ✓ 链上状态=%v", op.Kind, op.IssuerName, op.User, v)
		} else {
			r.logf("  %s %s→%s ✓(状态回读失败: %v)", op.Kind, op.IssuerName, op.User, err)
		}
	} else {
		r.logf("  %s %s→%s ✓(状态回读失败: %v)", op.Kind, op.IssuerName, op.User, cerr)
	}
	return nil
}

func containsFold(s, sub string) bool {
	a, b := []byte(s), []byte(sub)
	for i := 0; i+len(b) <= len(a); i++ {
		match := true
		for j := range b {
			ca, cb := a[i+j], b[j]
			if ca >= 'A' && ca <= 'Z' {
				ca += 'a' - 'A'
			}
			if cb >= 'A' && cb <= 'Z' {
				cb += 'a' - 'A'
			}
			if ca != cb {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}
