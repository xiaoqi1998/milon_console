package handler

import "testing"

// ==================== 持有人轮流(D2)+ 冻结演示全覆盖(F4)+ 留无证用户 ====================

func seedFullCfg() SeedConfig {
	c := SeedConfigDefaults()
	c.Accounts.Count = 100
	c.Multisig.Count = 5
	c.Tokens.Count = 20
	c.Tokens.ComplianceCount = 2
	c.SFT.Count = 10
	c.SFT.SlotsPerSft = 10
	c.SFT.TokensPerSlot = 20
	c.SFT.HolderMode = "rotate"
	c.Accounts.LeaveUncertified = 1
	return c
}

// 100 槽 100 个不同持有人;每槽 20 张全给同一个人。
func TestBuildSeedPlanV2_HolderRotate(t *testing.T) {
	p, err := BuildSeedPlanV2(seedFullCfg())
	if err != nil {
		t.Fatal(err)
	}
	holders := map[string]int{}
	slots := 0
	for _, s := range p.Sfts {
		for _, sc := range s.Scenarios {
			slots++
			if len(sc.Dists) != 20 {
				t.Fatalf("%s/%s 分发数 %d, want 20", s.Key, sc.Key, len(sc.Dists))
			}
			for _, d := range sc.Dists {
				if d.To != sc.Dists[0].To {
					t.Fatalf("%s/%s 一槽的代币须同一持有人", s.Key, sc.Key)
				}
			}
			holders[sc.Dists[0].To]++
		}
	}
	if slots != 100 {
		t.Fatalf("槽位数 %d, want 100", slots)
	}
	if len(holders) != 100 {
		t.Fatalf("100 槽须 100 个不同持有人, got %d", len(holders))
	}
}

// first 模式(与空串等价)回到 test01。
func TestBuildSeedPlanV2_HolderFirst(t *testing.T) {
	for _, mode := range []string{"first", ""} {
		c := seedFullCfg()
		c.SFT.HolderMode = mode
		p, err := BuildSeedPlanV2(c)
		if err != nil {
			t.Fatalf("mode=%q: %v", mode, err)
		}
		for _, s := range p.Sfts {
			for _, sc := range s.Scenarios {
				if sc.Dists[0].To != "test01" {
					t.Fatalf("mode=%q 持有人应恒为 test01, got %s", mode, sc.Dists[0].To)
				}
			}
		}
	}
}

// 后置接收人不得是持有人本人(链端 SelfTransfer 1287)。
func TestBuildSeedPlanV2_PostOpTargetsNotHolder(t *testing.T) {
	p, err := BuildSeedPlanV2(seedFullCfg())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range p.Sfts {
		for _, sc := range s.Scenarios {
			hold := sc.Dists[0].To
			for _, op := range sc.PostOps {
				if op.To != "" && op.To == hold {
					t.Fatalf("%s/%s 后置目标 = 持有人 %s", s.Key, sc.Key, hold)
				}
			}
		}
	}
}

// 冻结演示覆盖全部普通代币(P5:曾 8 个里 7 个被跳过)。
func TestBuildSeedPlanV2_FreezeDemoEveryToken(t *testing.T) {
	p, err := BuildSeedPlanV2(seedFullCfg())
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Tokens) != 18 {
		t.Fatalf("普通代币数 %d, want 18(20 − 2 合规)", len(p.Tokens))
	}
	for _, tk := range p.Tokens {
		if tk.FreezeDemoUser == "" {
			t.Fatalf("代币 %s 缺冻结演示持币人", tk.Symbol)
		}
	}
}

// 留无证用户:签发名单去掉末尾 N 个;生命周期用户避开无证者。
func TestBuildSeedPlanV2_LeaveUncertified(t *testing.T) {
	p, err := BuildSeedPlanV2(seedFullCfg())
	if err != nil {
		t.Fatal(err)
	}
	if len(p.VcIssuers) != 1 {
		t.Fatalf("签发方数 %d", len(p.VcIssuers))
	}
	cert := p.VcIssuers[0].Certifies
	if len(cert) != 100 { // admin + 99 个用户(test100 留作无证)
		t.Fatalf("持证人数 %d, want 100", len(cert))
	}
	for _, u := range cert {
		if u == "test100" {
			t.Fatal("test100 应留作无证用户")
		}
	}
	if len(p.VcLifecycle) != 2 {
		t.Fatalf("生命周期记录 %d, want 2", len(p.VcLifecycle))
	}
	for _, op := range p.VcLifecycle {
		if op.User == "test100" {
			t.Fatalf("生命周期用户不得是无证用户: %+v", op)
		}
	}
	if p.VcLifecycle[0].User != "test98" || p.VcLifecycle[1].User != "test99" {
		t.Fatalf("生命周期用户应为 test98/test99, got %+v", p.VcLifecycle)
	}
}

// 非法取值须被配置校验拒绝。
func TestValidateSeedConfig_HolderModeAndLeaveUncertified(t *testing.T) {
	c := seedFullCfg()
	c.SFT.HolderMode = "random"
	if errs := ValidateSeedConfig(c); len(errs) == 0 {
		t.Fatal("非法 holderMode 应报错")
	}
	c = seedFullCfg()
	c.Accounts.LeaveUncertified = 6
	if errs := ValidateSeedConfig(c); len(errs) == 0 {
		t.Fatal("leaveUncertified 越界应报错")
	}
}

// 规格派生:目录参数必须落进内部规格(否则前端填了不生效)。
func TestSeedPlanSpec_HolderModeAndLeaveUncertified(t *testing.T) {
	acts := seedTestActions(t, []string{"sft.slot", "vc.issue"}, map[string]map[string]any{
		"acct.faucet": {"count": 8},
		"sft.create":  {"count": 1},
		"sft.slot":    {"slotsPerSft": 2, "tokensPerSlot": 3,
			"scenarios": []any{"transferable"}, "holderMode": "rotate"},
		"vc.issue":    {"leaveUncertified": 1},
	})
	spec := seedPlanSpecFromActions(acts)
	if spec.SFT.HolderMode != "rotate" {
		t.Fatalf("holderMode 未派生: %q", spec.SFT.HolderMode)
	}
	if spec.Accounts.LeaveUncertified != 1 {
		t.Fatalf("leaveUncertified 未派生: %d", spec.Accounts.LeaveUncertified)
	}
}
