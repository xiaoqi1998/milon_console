package handler

import "testing"

// ==================== gas / 耗时预估(纯函数,零 IO) ====================
// 常量来自 2026-12-08 devNet 逐笔回执实测,不得凭印象改。

func seedEstimatePlanOf(t *testing.T, preset string) (seedActionPlan, SeedPlan) {
	t.Helper()
	list, err := SeedActionsForPreset(preset)
	if err != nil {
		t.Fatal(err)
	}
	ap, errs := seedResolveActions(list, seedDefaultRunOptions(), SeedDefaultPhrase)
	if len(errs) > 0 {
		t.Fatalf("归一失败: %v", errs)
	}
	plan, err := BuildSeedPlanFromActions(SeedDefaultPhrase, ap.Actions)
	if err != nil {
		t.Fatal(err)
	}
	return ap, plan
}

// 打包公式 gas = 4000 + 1428 × 指令数(2/5/9/10/20/40 条实测严丝合缝)。
func TestSeedSftMintGas_BatchFormula(t *testing.T) {
	if got := seedSftMintGas(20, true, 60); got != 4000+1428*20 {
		t.Fatalf("20 条打包 = %d, want %d", got, 4000+1428*20)
	}
	if got := seedSftMintGas(20, false, 60); got != 5307*20 {
		t.Fatalf("逐笔 20 张 = %d, want %d", got, 5307*20)
	}
	// 100 张 / 每笔 60 条 → 2 包(60 + 40)
	if got := seedSftMintGas(100, true, 60); got != 2*4000+1428*100 {
		t.Fatalf("100 张分 2 包 = %d, want %d", got, 2*4000+1428*100)
	}
	// 每笔上限夹到 60(链端单笔最多 62 条指令)
	if got := seedSftMintGas(100, true, 200); got != seedSftMintGas(100, true, 60) {
		t.Fatal("maxPerTx 须夹到 60")
	}
	if got := seedSftMintGas(0, true, 60); got != 0 {
		t.Fatalf("0 张应为 0, got %d", got)
	}
}

func TestSeedSftMintKnobs_Defaults(t *testing.T) {
	batch, per := seedSftMintKnobs(seedParams{})
	if !batch || per != 60 {
		t.Fatalf("缺省应为 batch=true / maxPerTx=60, got %v/%d", batch, per)
	}
	batch, per = seedSftMintKnobs(seedParams{"batchMint": false, "maxPerTx": 20})
	if batch || per != 20 {
		t.Fatalf("参数未生效: %v/%d", batch, per)
	}
}

// 归集:缺口计算、自留额、户数上限、余额充足返回空。
func TestSeedConsolidationPlan(t *testing.T) {
	const keep = uint64(200_000)
	const gas = uint64(4359)

	// 管理员已够 → 全 0
	got := seedConsolidationPlan(1_000_000, 1_500_000, []uint64{1_000_000, 1_000_000}, keep, 0, nil)
	if got[0] != 0 || got[1] != 0 {
		t.Fatalf("余额充足应返回空: %v", got)
	}

	// 缺口 800k:第一户可转 1_000_000 − keep − gas = 795,641,不足部分由第二户补
	got = seedConsolidationPlan(1_800_000, 1_000_000, []uint64{1_000_000, 1_000_000}, keep, 0, nil)
	if got[0] != 1_000_000-keep-gas {
		t.Fatalf("第一户应转 %d, got %d", 1_000_000-keep-gas, got[0])
	}
	if got[1] != 800_000-(1_000_000-keep-gas) {
		t.Fatalf("第二户应补足剩余缺口, got %d", got[1])
	}

	// 户数上限
	got = seedConsolidationPlan(5_000_000, 0, []uint64{1_000_000, 1_000_000, 1_000_000}, keep, 2, nil)
	if got[2] != 0 {
		t.Fatalf("maxAccounts=2 时第三户不得被收: %v", got)
	}

	// 余额不足自留额 + gas 的户跳过
	got = seedConsolidationPlan(500_000, 0, []uint64{keep + gas, 1_000_000}, keep, 0, nil)
	if got[0] != 0 {
		t.Fatalf("不够自留额的户应跳过: %v", got)
	}
	if got[1] == 0 {
		t.Fatalf("第二户应被收: %v", got)
	}
}

// 预估须随预设规模单调变化(这里只断言结构,不钉死旧 full 的具体数值——
// Task 8 会把 full 换成规模优先·大量,届时按新规模核对区间)。
func TestSeedEstimateRun_ScalesWithPlan(t *testing.T) {
	ap, plan := seedEstimatePlanOf(t, "minimal")
	mini := seedEstimateRun(ap, plan)

	apS, planS := seedEstimatePlanOf(t, "standard")
	std := seedEstimateRun(apS, planS)

	if mini.TxCount <= 0 || mini.AdminGas == 0 {
		t.Fatalf("minimal 预估异常: %+v", mini)
	}
	if mini.WaitSec != 0 {
		t.Fatalf("minimal 无托管计划,等待应为 0: %+v", mini)
	}
	if std.TxCount <= mini.TxCount || std.AdminGas <= mini.AdminGas {
		t.Fatalf("standard 应大于 minimal: mini=%+v std=%+v", mini, std)
	}
	// 安全值恒 = 管理员 gas × 1.3
	if std.AdminGasSafe != std.AdminGas*130/100 {
		t.Fatalf("安全值须 = 管理员 gas × 1.3: %d vs %d", std.AdminGasSafe, std.AdminGas)
	}
}

// 关掉打包铸造 → 管理员 gas 明显变大(逐笔 5,307 vs 打包 1,428)。
func TestSeedEstimateRun_BatchMintSwitch(t *testing.T) {
	ap, plan := seedEstimatePlanOf(t, "standard")
	on := seedEstimateRun(ap, plan)
	for i := range ap.Actions {
		if ap.Actions[i].Spec.ID == "sft.slot" {
			ap.Actions[i].Params = seedParams{"batchMint": false, "maxPerTx": 60}
		}
	}
	off := seedEstimateRun(ap, plan)
	if off.AdminGas <= on.AdminGas {
		t.Fatalf("关掉打包后 gas 应变大: on=%d off=%d", on.AdminGas, off.AdminGas)
	}
	if off.TxCount <= on.TxCount {
		t.Fatalf("关掉打包后交易数应变大: on=%d off=%d", on.TxCount, off.TxCount)
	}
}

// 关掉某个动作 → 预估必须跟着变(否则预览数字与实跑脱钩)。
func TestSeedEstimateRun_DisableActionChanges(t *testing.T) {
	ap, plan := seedEstimatePlanOf(t, "standard")
	base := seedEstimateRun(ap, plan)
	kept := ap.Actions[:0]
	for _, a := range ap.Actions {
		if a.Spec.ID == "sft.slot" {
			continue
		}
		kept = append(kept, a)
	}
	ap.Actions = kept
	less := seedEstimateRun(ap, plan)
	if less.AdminGas >= base.AdminGas {
		t.Fatalf("关掉 sft.slot 后 gas 应变小: base=%d less=%d", base.AdminGas, less.AdminGas)
	}
	if less.TxCount >= base.TxCount {
		t.Fatalf("关掉 sft.slot 后交易数应变小: base=%d less=%d", base.TxCount, less.TxCount)
	}
}
