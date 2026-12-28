package handler

import (
	"strings"
	"testing"
)

func TestSeedGenesisDidOptions(t *testing.T) {
	for _, file := range []string{"seed_actions_steps.go", "vc_issue.go"} {
		if strings.Contains(mustReadFile(t, file), "Suffix:") {
			t.Errorf("%s 仍传入链上分配的 DID 后缀", file)
		}
	}
}

func TestSeedGenesisSftApproval(t *testing.T) {
	src := mustReadFile(t, "seed_actions_steps_sft2.go")
	_, args, ok := strings.Cut(src, `"Approve", provider.Args{`)
	if !ok || !strings.Contains(strings.SplitN(args, "}", 2)[0], `"expires_at_ms"`) {
		t.Fatal("SFT 授权缺少到期时间")
	}
}

func TestSeedGenesisSteps(t *testing.T) {
	for _, tc := range []struct{ file, fn, required string }{
		{"seed_actions_steps_sft2.go", "actSftSplit", "sft.post_burn"},
		{"seed_actions_steps.go", "actMsCreate", "seedEnsureGas"},
		{"seed_actions_steps.go", "actVcLifecycle", "serial == 0"},
		{"seed_actions_steps_identity.go", "actIdnKeys", "seedSendCoSigned"},
		{"seed_actions_steps_token3.go", "actTokComplianceAdmin", "cmpOwner"},
		{"seed_actions_steps_token3.go", "actTokHongbaoCreate", "TxHash: txHash"},
		{"seed_chain_poll.go", "", "interrupted"},
		{"seed_handler.go", "(h *SeedJobHandler) SeedLatest", "counts"},
	} {
		src := mustReadFile(t, tc.file)
		if tc.fn != "" {
			_, src, _ = strings.Cut(src, "func "+tc.fn+"(")
			src, _, _ = strings.Cut(src, "\n}")
		}
		if !strings.Contains(src, tc.required) {
			t.Errorf("%s %s 缺少 %s", tc.file, tc.fn, tc.required)
		}
	}
}

func TestSeedGenesisPrerequisites(t *testing.T) {
	r := &seedRunner{
		plan:  SeedPlan{Compliance: []SeedComplianceSpec{{Symbol: "SCUSD2", CertifiedReceiver: "test01"}}},
		accts: map[string]*SeedPlanAccount{"SCUSD2": {}, "test01": {}},
		state: LoadSeedState(t.TempDir() + "/state.json"),
	}
	r.state.Mark(seedActionsModule, "cmp.credential_id:SCUSD2", map[string]any{"credentialId": "example"})
	out := actCmpCreateToken(&seedActCtx{r: r, target: "SCUSD2"})
	if out.Status != seedStepSkipped || !strings.Contains(out.Detail, "vc.issue") {
		t.Errorf("凭证未签发时应等待 vc.issue: %+v", out)
	}
	for _, action := range []string{"cmp.set_mode", "cmp.add_requirement", "cmp.mint_to_minter", "cmp.accept_transfer"} {
		out := seedActionHandlers[action](&seedActCtx{r: r, target: "SCUSD2"})
		if out.Status != seedStepSkipped || !strings.Contains(out.Detail, "cmp.create_token") {
			t.Errorf("%s 未等待合规代币创建: %+v", action, out)
		}
	}
	for _, action := range []string{"ms.pq_owner", "ms.faucet"} {
		if !seedActionCatalogEntry(t, action).SkipIdempotentKey {
			t.Errorf("%s 续跑时必须恢复账户或重新检查余额", action)
		}
	}
}

func TestSeedGenesisPqResume(t *testing.T) {
	r := &seedRunner{
		plan:  SeedPlan{Multisig: []SeedMultisigSpec{{Name: "ms01"}}},
		accts: map[string]*SeedPlanAccount{"ms01": {}},
		state: LoadSeedState(t.TempDir() + "/state.json"),
	}
	x := &seedActCtx{r: r, target: "ms01"}
	first := actMsPqOwner(x)
	if first.Err != nil {
		t.Fatal(first.Err)
	}
	r.accts["ms01"] = &SeedPlanAccount{}
	second := actMsPqOwner(x)
	if second.Err != nil || r.acct("ms01").SK == nil || r.acct("ms01").Address != first.Data["address"] {
		t.Fatal("续跑没有恢复原多签账户")
	}
}
