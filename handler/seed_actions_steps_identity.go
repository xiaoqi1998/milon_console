// handler/seed_actions_steps_identity.go
package handler

import (
	"encoding/hex"
	"strings"
	"fmt"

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
	// 演示公钥:取另一个用户的公钥(增删闭环;签名者仍是 who,不影响他人 DID)
	demoPub := ""
	if other := r.seedPickUser("", 1); other != nil && other.Address != who.Address && other.PUB != nil {
		demoPub = hex.EncodeToString(other.PUB.Bytes)
	}
	if demoPub == "" {
		return x.skip("无可用演示公钥(需要第二个用户)")
	}
	// 1) AddKey
	txAdd, err := seedSendSingle(r.mc, vcFlowIdentityApp, "AddKey", provider.Args{
		"subject": who.Address,
		"input":   map[string]any{"public_key": demoPub, "label": "seed-demo-key"},
	}, who)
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
	// 2) UpdateKey(同公钥换标签)
	if _, err := seedSendSingle(r.mc, vcFlowIdentityApp, "UpdateKey", provider.Args{
		"subject": who.Address, "id": keyID,
		"input": map[string]any{"public_key": demoPub, "label": "seed-demo-key-v2"},
	}, who); err != nil {
		return seedStepOutcome{Err: fmt.Errorf("update_key %s: %w", who.Name, err)}
	}
	detail = append(detail, "UpdateKey")
	// 3) RemoveKey(恢复原状)
	if _, err := seedSendSingle(r.mc, vcFlowIdentityApp, "RemoveKey", provider.Args{
		"subject": who.Address, "id": keyID,
	}, who); err != nil {
		return seedStepOutcome{Err: fmt.Errorf("remove_key %s: %w", who.Name, err)}
	}
	detail = append(detail, "RemoveKey")
	return x.ok(fmt.Sprintf("%s: %v", who.Name, detail), map[string]any{
		"user": who.Name, "keyId": keyID,
	})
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

// actIdnDeactivate 停用牺牲用户的 DID(不可逆——停用后 identity 写操作全拒)。
func actIdnDeactivate(x *seedActCtx) seedStepOutcome {
	r := x.r
	who := r.seedVictimUser(x.params.Str("user", ""))
	if who == nil {
		return x.skip("无用户可作牺牲品")
	}
	if x.target != who.Name {
		return x.skip("非牺牲用户,跳过(只对 " + who.Name + " 执行)")
	}
	// 已停用则幂等跳过
	if v, err := flowCallView(r.mc, vcFlowIdentityApp, "Deactivated", provider.Args{"subject": who.Address}); err == nil {
		if b, ok := v.(bool); ok && b {
			return x.skip(who.Name + " 的 DID 已停用(不可逆),跳过")
		}
	}
	txHash, err := seedSendSingle(r.mc, vcFlowIdentityApp, "Deactivate", provider.Args{
		"subject": who.Address,
	}, who)
	if err != nil {
		return seedStepOutcome{Err: fmt.Errorf("deactivate %s: %w", who.Name, err)}
	}
	// 回读自证
	deactivated := false
	if v, verr := flowCallView(r.mc, vcFlowIdentityApp, "Deactivated", provider.Args{"subject": who.Address}); verr == nil {
		if b, ok := v.(bool); ok {
			deactivated = b
		}
	}
	return x.ok(fmt.Sprintf("%s DID 已停用(不可逆) 回读=%v", who.Name, deactivated), map[string]any{
		"user": who.Name, "txHash": txHash, "readback": deactivated,
	})
}

// actIdnOrgAdmin 组织管理实测:UpdateOrganizationCapabilities→(牺牲组织)DeactivateOrganization。
// 只对牺牲组织(第二个 issuer,如 kycorg2)执行;不存在则 skip。
func actIdnOrgAdmin(x *seedActCtx) seedStepOutcome {
	r := x.r
	orgName := x.params.Str("org", "")
	if orgName == "" {
		// 找第二个 issuer 作牺牲组织(第一个 kycorg 是合规主线,不动)
		if len(r.plan.VcIssuers) >= 2 {
			orgName = r.plan.VcIssuers[1].IssuerName
		}
	}
	if orgName == "" {
		return x.skip("无第二组织可作牺牲品(计划只有 1 个 issuer)")
	}
	if x.target != orgName {
		return x.skip("非牺牲组织,跳过(只对 " + orgName + " 执行)")
	}
	org := r.acct(orgName)
	if org == nil {
		return x.skip("牺牲组织不在计划中")
	}
	schema := "SeedKyc1"
	for _, vi := range r.plan.VcIssuers {
		if vi.IssuerName == orgName && vi.Schema != "" {
			schema = vi.Schema
		}
	}
	detail := []string{}
	// 1) 更新能力(roles/schemas 保持原语义,只验证入口可达)
	if _, err := seedSendSingle(r.mc, vcFlowIdentityApp, "UpdateOrganizationCapabilities", provider.Args{
		"subject": org.Address, "roles": []any{"VcIssuer"}, "credential_schemas": []any{schema},
	}, org); err != nil {
		return seedStepOutcome{Err: fmt.Errorf("update_org_caps %s: %w", orgName, err)}
	}
	detail = append(detail, "UpdateCapabilities")
	// 2) 回读
	status := ""
	if v, verr := flowCallView(r.mc, vcFlowIdentityApp, "OrganizationStatus", provider.Args{"subject": org.Address}); verr == nil {
		if s, ok := v.(string); ok {
			status = s
		}
	}
	detail = append(detail, "Status="+status)
	// 3) 停用(不可逆,牺牲组织专用)
	if x.params.Bool("deactivate", true) {
		if _, err := seedSendSingle(r.mc, vcFlowIdentityApp, "DeactivateOrganization", provider.Args{
			"subject": org.Address,
		}, org); err != nil {
			return seedStepOutcome{Err: fmt.Errorf("deactivate_org %s: %w", orgName, err)}
		}
		detail = append(detail, "DeactivateOrganization(不可逆)")
	}
	return x.ok(fmt.Sprintf("%s: %v", orgName, detail), map[string]any{
		"org": orgName, "schema": schema, "status": status,
	})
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
	if user != nil {
		vi := r.vcIssuerOf(user.Name)
		if vi != nil {
			issuer := r.acct(vi.IssuerName)
			schema := vi.Schema
			if schema == "" {
				schema = "SeedKyc1"
			}
			if issuer != nil {
				if _, err := seedSendSingle(r.mc, vcFlowIdentityApp, "RemoveVcDisclosure", provider.Args{
					"subject": user.Address, "issuer": issuer.Address, "credential_schema": schema,
				}, user); err != nil {
					// 1032 无披露记录 / issuer 不匹配(该用户凭证来自另一 issuer 或被 vc.revoke 过)
					if seedHasCode(err.Error(), 1032) || seedDomainAlreadyExists(err.Error()) ||
						strings.Contains(strings.ToLower(err.Error()), "issuer is not") {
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
	views := []struct {
		name string
		args provider.Args
	}{
		{"Core", provider.Args{"subject": who.Address}},
		{"Document", provider.Args{"subject": who.Address}},
		{"KeyIndex", provider.Args{"subject": who.Address}},
		{"Keys", provider.Args{"subject": who.Address}},
		{"ServiceIndex", provider.Args{"subject": who.Address}},
		{"Services", provider.Args{"subject": who.Address}},
		{"Alias", provider.Args{"subject": who.Address}},
		{"Avatar", provider.Args{"subject": who.Address}},
		{"UpdatedAt", provider.Args{"subject": who.Address}},
		{"Deactivated", provider.Args{"subject": who.Address}},
		{"DisclosedVcSchemas", provider.Args{"subject": who.Address}},
	}
	if issuer != nil {
		views = append(views,
			struct {
				name string
				args provider.Args
			}{"HasValidVcFromIssuer", provider.Args{
				"subject": who.Address, "issuer": issuer.Address, "credential_schema": schema}},
			struct {
				name string
				args provider.Args
			}{"AcceptedVcIssuers", provider.Args{"subject": who.Address, "credential_schema": schema}},
			struct {
				name string
				args provider.Args
			}{"AcceptedVcIssuerIndexMeta", provider.Args{"subject": who.Address, "credential_schema": schema}},
			struct {
				name string
				args provider.Args
			}{"VcAttestationCore", provider.Args{
				"subject": who.Address, "issuer": issuer.Address, "credential_schema": schema}},
			struct {
				name string
				args provider.Args
			}{"VcAttestationLifecycle", provider.Args{
				"subject": who.Address, "issuer": issuer.Address, "credential_schema": schema}},
			struct {
				name string
				args provider.Args
			}{"CredentialId", provider.Args{
				"issuer": issuer.Address, "credential_schema": schema}},
			struct {
				name string
				args provider.Args
			}{"CredentialDefinition", provider.Args{
				"credential_id": mustCredentialID(r, issuer.Address, schema)}},
			struct {
				name string
				args provider.Args
			}{"OrganizationCapabilities", provider.Args{"subject": issuer.Address}},
			struct {
				name string
				args provider.Args
			}{"OrganizationStatus", provider.Args{"subject": issuer.Address}},
			struct {
				name string
				args provider.Args
			}{"OrganizationUpdatedAt", provider.Args{"subject": issuer.Address}},
			struct {
				name string
				args provider.Args
			}{"NameBinding", provider.Args{"name": "seed-" + who.Name}},
		)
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
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}
