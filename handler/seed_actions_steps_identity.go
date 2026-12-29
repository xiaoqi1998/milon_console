// handler/seed_actions_steps_identity.go
package handler

import (
	"fmt"
	"strings"

	"github.com/milon-labs/milon-go-sdk/provider"
)

// ==================== identity 补全(批3):keys/services/deactivate/org_admin/vc_admin/readback ====================

// seedVictimUser 牺牲用户:默认名单最后一个(不可逆操作只对它做)。
func (r *seedRunner) seedVictimUser(name string) *SeedPlanAccount {
	if name != "" {
		return r.acct(name)
	}
	if n := len(r.plan.Users); n > 0 {
		return r.acct(r.plan.Users[n-1].Name)
	}
	return nil
}

// actIdnKeys DID 密钥增删改闭环:AddKey(新演示公钥)→UpdateKey(换标签)→RemoveKey。
// 目标用户 = 名单第一个(有 DID 且可安全增删,不动 admin)。
func actIdnKeys(x *seedActCtx) seedStepOutcome {
	r := x.r
	who := r.seedPickUser(x.params.Str("user", ""), 0)
	if who == nil {
		return x.skip("用户不在计划中")
	}
	if x.target != who.Name {
		return x.skip("非目标用户,跳过(只对 " + who.Name + " 执行)")
	}
	// AnySigner 需要演示密钥账户共同签署。
	// 2026-12-23 SDK 同步：AddKey/UpdateKey 改为 (subject, key: AnySigner, label)，不再收 input{public_key}。
	other := r.seedPickUser("", 1)
	if other == nil || other.Address == who.Address {
		return x.skip("无可用演示密钥地址(需要第二个用户)")
	}
	// 1) AddKey
	txAdd, err := seedSendCoSigned(r.mc, vcFlowIdentityApp, "AddKey", provider.Args{
		"subject": who.Address, "key": other.Address, "label": "seed-demo-key",
	}, who, other)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("add_key %s: %w", who.Name, err)}
	}
	_ = txAdd
	// 回执无返回值:回读 Keys 找刚加的 label
	keyID := uint64(0)
	if keys, kerr := flowCallView(r.mc, vcFlowIdentityApp, "Keys", provider.Args{"subject": who.Address}); kerr == nil {
		keyID = seedFindKeyIDByLabel(keys, "seed-demo-key")
	}
	if keyID == 0 {
		return x.skip("AddKey 后回读不到新密钥 id(Keys view 形态待校准)")
	}
	detail := []string{fmt.Sprintf("AddKey id=%d", keyID)}
	// 2) UpdateKey(同密钥换标签；新版参数 subject/id/key/label)
	if _, err := seedSendCoSigned(r.mc, vcFlowIdentityApp, "UpdateKey", provider.Args{
		"subject": who.Address, "id": keyID, "key": other.Address, "label": "seed-demo-key-v2",
	}, who, other); err != nil {
		return seedStepOutcome{Err: fmt.Errorf("update_key %s: %w", who.Name, err)}
	}
	detail = append(detail, "UpdateKey")
	const label = "seed-demo-key-v3"
	txLabel, err := seedSendSingle(r.mc, vcFlowIdentityApp, "UpdateKeyLabel", provider.Args{
		"subject": who.Address, "id": keyID, "label": label,
	}, who)
	if err != nil {
		return x.failf("UpdateKeyLabel %s: %v", who.Name, err)
	}
	x.pushTx(txLabel, "UpdateKeyLabel")
	keys, err := flowCallView(r.mc, vcFlowIdentityApp, "Keys", provider.Args{"subject": who.Address})
	if err != nil || seedFindKeyIDByLabel(keys, label) != keyID {
		return x.failf("UpdateKeyLabel 回读未匹配密钥 %d: %v", keyID, err)
	}
	detail = append(detail, "UpdateKeyLabel")
	// 3) RemoveKey(恢复原状)
	if _, err := seedSendSingle(r.mc, vcFlowIdentityApp, "RemoveKey", provider.Args{
		"subject": who.Address, "id": keyID,
	}, who); err != nil {
		return seedStepOutcome{Err: fmt.Errorf("remove_key %s: %w", who.Name, err)}
	}
	detail = append(detail, "RemoveKey")
	return x.ok(fmt.Sprintf("%s: %v", who.Name, detail), x.txData(map[string]any{
		"user": who.Name, "keyId": keyID,
	}))
}

// seedFindKeyIDByLabel 从 Keys view 结果里按 label 找 key id(找不到 0)。
func seedFindKeyIDByLabel(v any, label string) uint64 {
	arr, ok := v.([]any)
	if !ok {
		return 0
	}
	for _, item := range arr {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if s, _ := m["label"].(string); s == label {
			if n, ok := seedCoerceInt(m["id"]); ok {
				return uint64(n)
			}
		}
	}
	return 0
}

// actIdnServices DID 服务端点增改删:AddService→UpdateService→RemoveService。
func actIdnServices(x *seedActCtx) seedStepOutcome {
	r := x.r
	who := r.seedPickUser(x.params.Str("user", ""), 0)
	if who == nil {
		return x.skip("用户不在计划中")
	}
	if x.target != who.Name {
		return x.skip("非目标用户,跳过(只对 " + who.Name + " 执行)")
	}
	txAdd, err := seedSendSingle(r.mc, vcFlowIdentityApp, "AddService", provider.Args{
		"subject": who.Address,
		"input": map[string]any{
			"label":            "seed-api",
			"service_endpoint": "https://api.milon.dev/seed/" + who.Name,
		},
	}, who)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("add_service %s: %w", who.Name, err)}
	}
	_ = txAdd
	// Services view 返回形态未校准(批3 冒烟回读不到)——service id 是 u8 自增,
	// 直接按「已有服务数」推断新 id(空列表 → 0)
	svcID := uint64(0)
	if svcs, serr := flowCallView(r.mc, vcFlowIdentityApp, "Services", provider.Args{"subject": who.Address}); serr == nil {
		if arr, ok := svcs.([]any); ok {
			svcID = uint64(len(arr) - 1)
			if len(arr) == 0 {
				svcID = 0
			}
		}
	}
	detail := []string{fmt.Sprintf("AddService id≈%d", svcID)}
	if _, err := seedSendSingle(r.mc, vcFlowIdentityApp, "UpdateService", provider.Args{
		"subject": who.Address, "id": svcID,
		"input": map[string]any{
			"label":            "seed-api-v2",
			"service_endpoint": "https://api.milon.dev/seed/" + who.Name + "/v2",
		},
	}, who); err != nil {
		if seedHasCode(err.Error(), 1050) {
			detail = append(detail, "UpdateService 容忍(服务不存在)")
		} else {
			return seedStepOutcome{Err: fmt.Errorf("update_service %s: %w", who.Name, err)}
		}
	} else {
		detail = append(detail, "UpdateService")
	}
	if _, err := seedSendSingle(r.mc, vcFlowIdentityApp, "RemoveService", provider.Args{
		"subject": who.Address, "id": svcID,
	}, who); err != nil {
		if seedHasCode(err.Error(), 1051) {
			detail = append(detail, "RemoveService 容忍(服务不存在)")
		} else {
			return seedStepOutcome{Err: fmt.Errorf("remove_service %s: %w", who.Name, err)}
		}
	} else {
		detail = append(detail, "RemoveService")
	}
	return x.ok(fmt.Sprintf("%s: %v", who.Name, detail), map[string]any{
		"user": who.Name, "serviceId": svcID,
	})
}

// actIdnDeactivate DID 停用：2026-12-23 SDK 同步后新版 identity IDL 已移除 Deactivate 指令与 Deactivated view
// （DID 不再支持停用）。本动作保留为显式 skip 并在步骤结果里标注 Block。
func actIdnDeactivate(x *seedActCtx) seedStepOutcome {
	who := x.r.seedVictimUser(x.params.Str("user", ""))
	name := "?"
	if who != nil {
		name = who.Name
	}
	return x.skip("Block:identity.Deactivate 已随 2026-12-23 SDK 同步下线（新版 DID 不再支持停用），" + name + " 的 DID 停用动作不可执行")
}

// actIdnOrgAdmin 组织管理：2026-12-23 SDK 同步后新版 identity IDL 移除组织层
// （UpdateOrganizationCapabilities / OrganizationStatus / DeactivateOrganization 等全部删除），
// 本动作保留为显式 skip。
func actIdnOrgAdmin(x *seedActCtx) seedStepOutcome {
	return x.skip("Block:identity 组织层指令（UpdateOrganizationCapabilities/OrganizationStatus/DeactivateOrganization）已随 2026-12-23 SDK 同步下线，组织管理动作不可执行")
}

// actIdnVcAdmin 凭证管理实测:RemoveVcDisclosure(subject 侧撤披露)→UnfreezeVcAttestation(issuer 侧解冻)。
// 对 vc.freeze 冻结过的用户做解冻;对已披露用户做撤披露。
func actIdnVcAdmin(x *seedActCtx) seedStepOutcome {
	r := x.r
	detail := []string{}
	// 1) 解冻:找 vcLifecycle 里 freeze 过的那条(由 vc.freeze 步骤落盘)
	for _, op := range r.plan.VcLifecycle {
		if op.Kind != "freeze" {
			continue
		}
		if r.stepData("vc.freeze", op.IssuerName+"|"+op.User) == nil {
			continue
		}
		issuer := r.acct(op.IssuerName)
		subject := r.acct(op.User)
		if issuer == nil || subject == nil {
			continue
		}
		vi := r.vcIssuerOf(op.User)
		schema := "SeedKyc1"
		if vi != nil && vi.Schema != "" {
			schema = vi.Schema
		}
		credID := mustCredentialID(r, issuer.Address, schema)
		if _, err := seedSendSingle(r.mc, vcFlowIdentityApp, "UnfreezeVcAttestation", provider.Args{
			"issuer": issuer.Address, "subject": subject.Address, "credential_id": credID,
		}, issuer); err != nil {
			if seedHasCode(err.Error(), 1032, 1074) || seedDomainAlreadyExists(err.Error()) ||
				strings.Contains(strings.ToLower(err.Error()), "not frozen") {
				detail = append(detail, "unfreeze 容忍(状态不符:未被冻结)")
			} else {
				return seedStepOutcome{Err: fmt.Errorf("unfreeze vc: %w", err)}
			}
		} else {
			detail = append(detail, fmt.Sprintf("Unfreeze %s→%s", op.IssuerName, op.User))
		}
		break
	}
	// 2) 撤披露:对第一个持证用户
	user := r.seedPickUser("", 0)
	if user != nil && r.stepData("vc.issue", user.Name) != nil {
		vi := r.vcIssuerOf(user.Name)
		if vi != nil {
			issuer := r.acct(vi.IssuerName)
			schema := vi.Schema
			if schema == "" {
				schema = "SeedKyc1"
			}
			if issuer != nil {
				// 2026-12-23 SDK 同步：RemoveVcDisclosure 改为 (subject, credential_id)，不再按 issuer/schema 定位。
				credID := mustCredentialID(r, issuer.Address, schema)
				if _, err := seedSendSingle(r.mc, vcFlowIdentityApp, "RemoveVcDisclosure", provider.Args{
					"subject": user.Address, "credential_id": credID,
				}, user); err != nil {
					// 1068 无披露记录 / 1032 凭证不存在
					if seedHasCode(err.Error(), 1032, 1068) || seedDomainAlreadyExists(err.Error()) ||
						strings.Contains(strings.ToLower(err.Error()), "not disclosed") {
						detail = append(detail, "撤披露容忍(无记录/issuer 不符)")
					} else {
						return seedStepOutcome{Err: fmt.Errorf("remove_disclosure: %w", err)}
					}
				} else {
					detail = append(detail, "RemoveVcDisclosure "+user.Name)
				}
			}
		}
	}
	if len(detail) == 0 {
		return x.skip("无凭证生命周期记录可操作(先跑 vc.issue/vc.freeze)")
	}
	return x.ok(fmt.Sprintf("%v", detail), map[string]any{"ops": detail})
}

// actIdnReadbackRest identity 域剩余 view 回读(24 个,能查的都查)。
func actIdnReadbackRest(x *seedActCtx) seedStepOutcome {
	r := x.r
	who := r.seedPickUser(x.params.Str("user", ""), 0)
	if who == nil {
		return x.skip("用户不在计划中")
	}
	if x.target != who.Name {
		return x.skip("非目标用户,跳过(只对 " + who.Name + " 执行)")
	}
	issuer := r.acct("kycorg")
	if issuer == nil {
		issuer = r.acct("admin")
	}
	schema := "SeedKyc1"
	// 2026-12-23 SDK 同步：新版 identity IDL 移除 Deactivated / DisclosedVcSchemas / HasValidVcFromIssuer /
	// AcceptedVcIssuers / AcceptedVcIssuerIndexMeta / VcAttestationCore / VcAttestationLifecycle / Organization* 等 view，
	// 改为 DisclosedCredentialIds / DisclosedVcs / HasValidCredential / CredentialMetadata / CredentialSchemas /
	// CredentialDefinition / CredentialId / VcLifecycle / VcAttestation / Key / Service。
	extended := []seedViewProbe{
		{Name: "Resolve", Args: provider.Args{"reference": map[string]any{"variant": "Address", "fields": []any{who.Address}}}, Required: true},
	}
	alias, err := flowCallView(r.mc, vcFlowIdentityApp, "Alias", provider.Args{"subject": who.Address})
	if err == nil && flowViewOK(alias) {
		extended = append(extended, seedViewProbe{Name: "AddressByName", Args: provider.Args{"name": alias}, Required: true})
	}
	if result := x.probeViews(vcFlowIdentityApp, extended); result.Err != nil {
		return result
	}
	did, err := flowCallView(r.mc, vcFlowIdentityApp, "Did", provider.Args{"subject": who.Address})
	record, _ := did.(map[string]any)
	number, ok := record["number"].(uint64)
	if err != nil || !ok {
		return x.failf("Did 未返回编号: %v", err)
	}
	address, err := flowCallView(r.mc, vcFlowIdentityApp, "AddressByNumber", provider.Args{"number": number})
	resolved, ok := address.(interface{ ToBase58() string })
	if err != nil || !ok || resolved.ToBase58() != who.Address {
		return x.failf("AddressByNumber 未匹配 DID %d 的账号: %v", number, err)
	}
	views := []struct {
		name string
		args provider.Args
	}{
		{"Did", provider.Args{"subject": who.Address}},
		{"Document", provider.Args{"subject": who.Address}},
		{"KeyIndex", provider.Args{"subject": who.Address}},
		{"Keys", provider.Args{"subject": who.Address}},
		{"Key", provider.Args{"subject": who.Address, "id": 0}},
		{"ServiceIndex", provider.Args{"subject": who.Address}},
		{"Services", provider.Args{"subject": who.Address}},
		{"Service", provider.Args{"subject": who.Address, "id": 0}},
		{"Alias", provider.Args{"subject": who.Address}},
		{"Avatar", provider.Args{"subject": who.Address}},
		{"UpdatedAt", provider.Args{"subject": who.Address}},
		{"DisclosedCredentialIds", provider.Args{"subject": who.Address}},
		{"DisclosedVcs", provider.Args{"subject": who.Address, "offset": 0, "limit": 10}},
	}
	if issuer != nil {
		credID := mustCredentialID(r, issuer.Address, schema)
		views = append(views,
			struct {
				name string
				args provider.Args
			}{"CredentialSchemas", provider.Args{"issuer": issuer.Address}},
			struct {
				name string
				args provider.Args
			}{"CredentialId", provider.Args{"issuer": issuer.Address, "credential_schema": schema}},
		)
		if credID != "" {
			views = append(views,
				struct {
					name string
					args provider.Args
				}{"HasValidCredential", provider.Args{"subject": who.Address, "credential_id": credID}},
				struct {
					name string
					args provider.Args
				}{"VcLifecycle", provider.Args{"subject": who.Address, "credential_id": credID}},
				struct {
					name string
					args provider.Args
				}{"VcAttestation", provider.Args{"subject": who.Address, "credential_id": credID}},
				struct {
					name string
					args provider.Args
				}{"CredentialMetadata", provider.Args{"credential_id": credID}},
				struct {
					name string
					args provider.Args
				}{"CredentialDefinition", provider.Args{"credential_id": credID}},
			)
		}
	}
	okN, failN := 0, 0
	for _, v := range views {
		if vv, err := flowCallView(r.mc, vcFlowIdentityApp, v.name, v.args); err == nil && flowViewOK(vv) {
			okN++
		} else {
			failN++
		}
	}
	return x.ok(fmt.Sprintf("identity views ok=%d fail=%d", okN, failN), map[string]any{
		"okViews": okN, "failViews": failN, "user": who.Name,
	})
}

// mustCredentialID 尽力取凭证 ID(失败返回空串,view 调用自然失败计入 fail)。
func mustCredentialID(r *seedRunner, issuerAddr, schema string) string {
	v, err := flowCallView(r.mc, vcFlowIdentityApp, "CredentialId", provider.Args{
		"issuer": issuerAddr, "credential_schema": schema,
	})
	if err != nil {
		return ""
	}
	return credentialIDViewText(v)
}
