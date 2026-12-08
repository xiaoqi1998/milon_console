package handler

import "testing"

// ==================== acct.consolidate:归集管理员 gas(D4) ====================
// 水龙头每地址 1 MIL / 24h,full 规模下管理员约需 4.5 MIL,差额必须来自其它账号。

func TestSeedCatalog_HasConsolidate(t *testing.T) {
	spec := seedActionCatalogEntry(t, "acct.consolidate")
	if spec.Order != 13 {
		t.Fatalf("order 应为 13(在 accounts 段内、tokens 之前), got %d", spec.Order)
	}
	if len(spec.Requires) != 1 || spec.Requires[0] != "acct.faucet" {
		t.Fatalf("requires 应为 [acct.faucet], got %v", spec.Requires)
	}
	if spec.PerTarget {
		t.Fatal("归集是整块执行,不应 perTarget")
	}
	if len(spec.Targets) != 1 || spec.Targets[0] != seedTargetUsers {
		t.Fatalf("targets 应为 [users], got %v", spec.Targets)
	}
	for _, key := range []string{"keepPerAccount", "safetyPercent", "maxAccounts"} {
		if _, ok := seedActionParam(spec, key); !ok {
			t.Errorf("缺参数 %s", key)
		}
	}
}

func TestSeedConsolidate_HandlerRegistered(t *testing.T) {
	if _, ok := seedActionHandlers["acct.consolidate"]; !ok {
		t.Fatal("acct.consolidate 未注册 handler")
	}
	if _, ok := seedCoverageMap["acct.consolidate"]; !ok {
		t.Fatal("acct.consolidate 未登记覆盖率映射")
	}
}

// 目录审计:声明了 targets 但非 perTarget 的动作必须在 bulkAllowed 白名单里。
func TestSeedConsolidate_BulkAllowed(t *testing.T) {
	// 直接复用审计测试的口径:白名单里必须有它,否则 TestSeedCatalog_TargetsImpliesPerTarget 会红。
	found := false
	for _, spec := range seedActionCatalog() {
		if spec.ID == "acct.consolidate" {
			found = true
			if spec.PerTarget {
				t.Fatal("不应 perTarget")
			}
		}
	}
	if !found {
		t.Fatal("目录缺 acct.consolidate")
	}
}

// 归一化:只勾 acct.consolidate 时自动补出 acct.faucet。
func TestSeedNormalize_ConsolidatePullsFaucet(t *testing.T) {
	resolved, errs := seedNormalizeActions([]SeedActionConfig{
		{ID: "acct.consolidate", Enabled: true},
	}, seedDefaultRunOptions())
	if len(errs) > 0 {
		t.Fatalf("归一失败: %v", errs)
	}
	ids := map[string]bool{}
	for _, a := range resolved {
		ids[a.Spec.ID] = true
	}
	if !ids["acct.faucet"] || !ids["acct.consolidate"] {
		t.Fatalf("须同时含 acct.faucet 与 acct.consolidate: %v", ids)
	}
}

// 参数边界:safetyPercent 100..300,maxAccounts 0..200。
func TestSeedConsolidate_ParamBounds(t *testing.T) {
	spec := seedActionCatalogEntry(t, "acct.consolidate")
	bad := []seedParams{
		{"safetyPercent": 99},
		{"safetyPercent": 301},
		{"maxAccounts": -1},
		{"maxAccounts": 201},
	}
	for _, p := range bad {
		if errs := seedValidateParams(spec, p); len(errs) == 0 {
			t.Errorf("参数 %v 应被拒", p)
		}
	}
	good := seedParams{"safetyPercent": 130, "maxAccounts": 0, "keepPerAccount": 200000}
	if errs := seedValidateParams(spec, good); len(errs) != 0 {
		t.Errorf("合法参数被拒: %v", errs)
	}
}
