// handler/seed_plan_from_actions_test.go
package handler

import "testing"

// ==================== 计划由动作清单派生 ====================
// 动作清单是唯一真相源:计划里的每个对象都必须能追溯到某个已启用动作,
// 反之未启用的动作不得在计划里留下任何痕迹(旧实现的双向脱钩正是这条失守)。

// seedTestActions 从一组"启用 id + 参数覆盖"构造已解析动作清单。
// 未启用的条目只要带了 params 也要下发——用户常先填参数再勾选,
// 归一化必须保住这些值(旧实现会在自动补前置时把 params 丢掉)。
func seedTestActions(t *testing.T, enabled []string, params map[string]map[string]any) []seedResolvedAction {
	t.Helper()
	on := map[string]bool{}
	for _, id := range enabled {
		on[id] = true
	}
	ids := make([]string, 0, len(params)+len(enabled))
	seen := map[string]bool{}
	for _, id := range enabled {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	for id := range params {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	list := make([]SeedActionConfig, 0, len(ids))
	for _, id := range ids {
		list = append(list, SeedActionConfig{ID: id, Enabled: on[id], Params: params[id]})
	}
	resolved, errs := seedNormalizeActions(list, seedDefaultRunOptions())
	if len(errs) > 0 {
		t.Fatalf("归一失败: %v", errs)
	}
	return resolved
}

// TestSeedPlanFromActions_NoSftWhenDisabled 只勾 tok.mint 时,计划里不得出现
// SFT / 凭证 / 多签 / 分配计划——这些是旧实现最容易漏掉的"虚高"来源。
func TestSeedPlanFromActions_NoSftWhenDisabled(t *testing.T) {
	acts := seedTestActions(t, []string{"tok.mint"}, map[string]map[string]any{
		"acct.faucet": {"count": 3},
		"tok.create":  {"count": 1, "decimals": []any{6}},
	})
	plan, err := BuildSeedPlanFromActions(SeedDefaultPhrase, acts)
	if err != nil {
		t.Fatalf("构建计划失败: %v", err)
	}
	if len(plan.Sfts) != 0 {
		t.Errorf("未启用 sft.create,计划却有 %d 个 SFT 集合", len(plan.Sfts))
	}
	if len(plan.VcIssuers) != 0 {
		t.Errorf("未启用 vc.issue,计划却有 %d 个签发方", len(plan.VcIssuers))
	}
	if len(plan.Multisig) != 0 {
		t.Errorf("未启用 ms.create,计划却有 %d 个多签组", len(plan.Multisig))
	}
	if len(plan.Vestings) != 0 {
		t.Errorf("未启用 vest.create,计划却有 %d 个分配计划", len(plan.Vestings))
	}
	if len(plan.Compliance) != 0 {
		t.Errorf("未启用 cmp.create_token,计划却有 %d 个合规代币", len(plan.Compliance))
	}
}

// TestSeedPlanFromActions_CountParams 规模参数必须来自动作参数,而非隐藏配置。
func TestSeedPlanFromActions_CountParams(t *testing.T) {
	acts := seedTestActions(t, []string{"tok.create"}, map[string]map[string]any{
		"acct.faucet": {"count": 5},
		"tok.create":  {"count": 4, "decimals": []any{0, 6}},
	})
	plan, err := BuildSeedPlanFromActions(SeedDefaultPhrase, acts)
	if err != nil {
		t.Fatalf("构建计划失败: %v", err)
	}
	if got := len(plan.Users); got != 5 {
		t.Errorf("账户数 %d,期望 5(acct.faucet.count)", got)
	}
	if got := len(plan.Tokens); got != 4 {
		t.Errorf("代币数 %d,期望 4(tok.create.count)", got)
	}
}

// TestSeedPlanFromActions_EveryObjectTraceable 计划里的每类对象都必须有对应动作,
// 反过来未启用动作不得留下对象(双向)。
func TestSeedPlanFromActions_EveryObjectTraceable(t *testing.T) {
	cases := []struct {
		name     string
		enabled  []string
		params   map[string]map[string]any
		wantSft  int
		wantVest int
		wantMs   int
	}{
		{
			name:    "只建 SFT",
			enabled: []string{"sft.slot"},
			params: map[string]map[string]any{
				"acct.faucet": {"count": 3},
				"sft.create":  {"count": 2},
				"sft.slot":    {"slotsPerSft": 1, "tokensPerSlot": 2, "scenarios": []any{"transferable"}},
			},
			wantSft: 2,
		},
		{
			name:    "只建分配计划",
			enabled: []string{"vest.create"},
			params: map[string]map[string]any{
				"acct.faucet": {"count": 4},
				"tok.create":  {"count": 2},
				"vest.create": {"plans": 2, "recipients": 2},
			},
			wantVest: 2,
		},
		{
			name:    "只建多签",
			enabled: []string{"ms.create"},
			params: map[string]map[string]any{
				"acct.faucet": {"count": 6},
				"ms.create":   {"count": 3, "signers": 3, "threshold": 2},
			},
			wantMs: 3,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			acts := seedTestActions(t, tc.enabled, tc.params)
			plan, err := BuildSeedPlanFromActions(SeedDefaultPhrase, acts)
			if err != nil {
				t.Fatalf("构建计划失败: %v", err)
			}
			if len(plan.Sfts) != tc.wantSft {
				t.Errorf("SFT 集合数 %d,期望 %d", len(plan.Sfts), tc.wantSft)
			}
			if len(plan.Vestings) != tc.wantVest {
				t.Errorf("分配计划数 %d,期望 %d", len(plan.Vestings), tc.wantVest)
			}
			if len(plan.Multisig) != tc.wantMs {
				t.Errorf("多签组数 %d,期望 %d", len(plan.Multisig), tc.wantMs)
			}
		})
	}
}

// TestSeedPlanFromActions_SftPostOpsBidirectional 五个 sft.post_* 各自独立:
// 勾任意一个 → 计划生成后置;一个都不勾 → 计划无后置。
func TestSeedPlanFromActions_SftPostOpsBidirectional(t *testing.T) {
	base := map[string]map[string]any{
		"acct.faucet": {"count": 3},
		"sft.create":  {"count": 1},
		"sft.slot":    {"slotsPerSft": 1, "tokensPerSlot": 3,
			"scenarios": []any{"transferable", "frozen", "merge", "burn", "reject_transfer"}},
	}

	// 一个后置都不勾 → 无后置
	acts := seedTestActions(t, []string{"sft.slot"}, base)
	plan, err := BuildSeedPlanFromActions(SeedDefaultPhrase, acts)
	if err != nil {
		t.Fatalf("构建计划失败: %v", err)
	}
	for _, sft := range plan.Sfts {
		for _, sc := range sft.Scenarios {
			if len(sc.PostOps) > 0 {
				t.Errorf("未勾任何 sft.post_*,场景 %s 却有计划后置 %v", sc.Key, sc.PostOps)
			}
		}
	}

	// 逐个单独勾 → 必须生成后置
	for _, id := range seedSftPostActionIDs {
		t.Run(id, func(t *testing.T) {
			acts := seedTestActions(t, []string{"sft.slot", id}, base)
			plan, err := BuildSeedPlanFromActions(SeedDefaultPhrase, acts)
			if err != nil {
				t.Fatalf("构建计划失败: %v", err)
			}
			total := 0
			for _, sft := range plan.Sfts {
				for _, sc := range sft.Scenarios {
					total += len(sc.PostOps)
				}
			}
			if total == 0 {
				t.Errorf("勾了 %s,计划里却没有任何后置记录", id)
			}
		})
	}
}
