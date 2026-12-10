package handler

import (
	"testing"
)

// staking 域计划展开:资产复用普通代币,不足补建 SD01;stakers 按名单头部截取。
func TestSeedPlanStakings(t *testing.T) {
	cfg := SeedConfigDefaults()
	cfg.Tokens.Count = 1 // 只有一个普通代币 → 奖励资产须补建
	cfg.Staking = SeedStakingCfg{
		Pools: 2, Stakers: 2, StakeAmount: 100, RewardAmount: 1000,
		StakeDelaySec: 5, UnstakeDelaySec: 10, CommissionBps: 500,
	}
	plan, err := BuildSeedPlanV2(cfg)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if len(plan.Stakings) != 2 {
		t.Fatalf("pools=%d, want 2", len(plan.Stakings))
	}
	sp := plan.Stakings[0]
	if sp.Key != "sp01" || sp.Owner != "admin" {
		t.Fatalf("sp0 = %+v", sp)
	}
	if sp.StakeSymbol != "ST01" {
		t.Fatalf("stake = %q, want ST01", sp.StakeSymbol)
	}
	if sp.RewardSymbol != "SD01" {
		t.Fatalf("reward = %q, want SD01(补建)", sp.RewardSymbol)
	}
	// 补建代币进 plan.Tokens,admin 持有奖励注资额
	found := false
	for _, tk := range plan.Tokens {
		if tk.Symbol == "SD01" {
			found = true
			if tk.MintAmounts["admin"] != 1000 {
				t.Fatalf("SD01 admin mint = %d, want 1000", tk.MintAmounts["admin"])
			}
		}
	}
	if !found {
		t.Fatal("SD01 未并入 plan.Tokens")
	}
	if len(sp.Stakers) != 2 || sp.Stakers[0] != "test01" {
		t.Fatalf("stakers = %v", sp.Stakers)
	}
	if sp.CycleBasis != "Timestamp" {
		t.Fatalf("cycleBasis = %q, want Timestamp(秒级延迟)", sp.CycleBasis)
	}
	// 两个普通代币都齐时直接复用,无补建
	cfg.Tokens.Count = 2
	cfg.Staking.RewardSymbol = ""
	plan2, _ := BuildSeedPlanV2(cfg)
	if plan2.Stakings[0].RewardSymbol != "ST02" || len(plan2.Tokens) != 2 {
		t.Fatalf("两代币齐时应复用 ST02 不补建: %v", plan2.Stakings[0])
	}
}

// dex 域计划展开:base/quote 复用普通代币,authority/provider 均 admin。
func TestSeedPlanDexes(t *testing.T) {
	cfg := SeedConfigDefaults()
	cfg.Dex = SeedDexCfg{Markets: 2, AmmBase: 1000, AmmQuote: 800, SwapAmount: 10, OrderLots: 5}
	plan, err := BuildSeedPlanV2(cfg)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if len(plan.Dexes) != 2 {
		t.Fatalf("markets=%d, want 2", len(plan.Dexes))
	}
	dm := plan.Dexes[0]
	if dm.Key != "dm01" || dm.BaseSymbol != "ST01" || dm.QuoteSymbol != "ST02" {
		t.Fatalf("dm0 = %+v", dm)
	}
	if dm.Authority != "admin" || dm.Provider != "admin" {
		t.Fatalf("authority/provider 应为 admin: %+v", dm)
	}
	// client_order_id 确定性:同 key 同值
	if seedDexClientOrderID("dm01") == seedDexClientOrderID("dm02") {
		t.Fatal("不同市场的 client_order_id 不应相同")
	}
}

// commission 域计划展开:asset 复用普通代币,merchant/promoter 取名单前两名。
func TestSeedPlanCollections(t *testing.T) {
	cfg := SeedConfigDefaults()
	cfg.Commission = SeedCommissionCfg{Collections: 1, CommissionBps: 300, PayAmount: 50}
	plan, err := BuildSeedPlanV2(cfg)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if len(plan.Collections) != 1 {
		t.Fatalf("collections=%d, want 1", len(plan.Collections))
	}
	col := plan.Collections[0]
	if col.Key != "col01" || col.AssetSymbol != "ST01" || col.Merchant != "test01" || col.Promoter != "test02" {
		t.Fatalf("col0 = %+v", col)
	}
	if col.SettlementDelayMs < 3000 {
		t.Fatalf("结算延迟须 ≥3s 让一轮内可 settle: %d", col.SettlementDelayMs)
	}
}

// funds 域:开关进计划(无实体)。
func TestSeedPlanFunds(t *testing.T) {
	cfg := SeedConfigDefaults()
	cfg.Funds = SeedFundsCfg{ClaimReward: true, AssetSymbol: "ST01"}
	plan, err := BuildSeedPlanV2(cfg)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if !plan.Funds.ClaimReward || plan.Funds.AssetSymbol != "ST01" {
		t.Fatalf("funds = %+v", plan.Funds)
	}
}

// 动作清单 → 规格派生:勾动作即开域,参数单向流入。
// (新域目录条目属 Task 2-4;此处直接构造已解析动作,专测派生规则本身——
//
//	seedPlanSpecFromActions 只按动作 id 索引,不依赖目录。)
func TestSeedPlanSpecFromActionsDomains(t *testing.T) {
	spec := seedPlanSpecFromActions([]seedResolvedAction{
		{Spec: SeedActionSpec{ID: "acct.faucet"}, Params: seedParams{"count": 4}},
		{Spec: SeedActionSpec{ID: "tok.create"}, Params: seedParams{"count": 3}},
		{Spec: SeedActionSpec{ID: "tok.mint"}},
		{Spec: SeedActionSpec{ID: "stk.create_pool"}, Params: seedParams{
			"pools": 1, "stakers": 2, "stakeAmount": 100,
		}},
		{Spec: SeedActionSpec{ID: "dex.create_market"}, Params: seedParams{"markets": 1}},
		{Spec: SeedActionSpec{ID: "col.create"}, Params: seedParams{"count": 1}},
		{Spec: SeedActionSpec{ID: "fnd.claim_reward"}},
	})
	if spec.Staking.Pools != 1 || spec.Staking.Stakers != 2 {
		t.Fatalf("staking 派生: %+v", spec.Staking)
	}
	if spec.Dex.Markets != 1 {
		t.Fatalf("dex 派生: %+v", spec.Dex)
	}
	if spec.Commission.Collections != 1 {
		t.Fatalf("commission 派生: %+v", spec.Commission)
	}
	if !spec.Funds.ClaimReward {
		t.Fatalf("funds 派生: %+v", spec.Funds)
	}
}

// 摘要与预估覆盖新域。
func TestSeedSummaryDomains(t *testing.T) {
	plan, err := BuildSeedPlanV2(SeedConfigDefaults())
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	s := SeedPlanSummary(plan)
	base := s.TxEstimate
	plan.Stakings = []SeedStakingSpec{{Key: "sp01", Stakers: []string{"u01", "u02"}}}
	plan.Dexes = []SeedDexSpec{{Key: "dm01"}}
	plan.Collections = []SeedCollectionSpec{{Key: "col01"}}
	s2 := SeedPlanSummary(plan)
	if s2.Stakings != 1 || s2.Dexes != 1 || s2.Collections != 1 {
		t.Fatalf("summary 计数: %+v", s2)
	}
	if s2.TxEstimate <= base {
		t.Fatalf("预估须增长: %d → %d", base, s2.TxEstimate)
	}
}

// 新实体 key 在计划内可校验。
func TestSeedEntityKeyInPlanDomains(t *testing.T) {
	plan, _ := BuildSeedPlanV2(SeedConfigDefaults())
	plan.Stakings = []SeedStakingSpec{{Key: "sp01"}}
	plan.Dexes = []SeedDexSpec{{Key: "dm01"}}
	plan.Collections = []SeedCollectionSpec{{Key: "col01"}}
	for _, key := range []string{"sp01", "dm01", "col01"} {
		if !seedEntityKeyInPlan(key, plan) {
			t.Fatalf("%s 应在计划内", key)
		}
	}
	if seedEntityKeyInPlan("sp99", plan) {
		t.Fatal("sp99 不应命中")
	}
}

// targetKind 域名注册。
func TestSeedTargetKindDomains(t *testing.T) {
	for _, kind := range []string{seedTargetStakings, seedTargetDexes, seedTargetCollections} {
		if !seedIsTargetKind(kind) {
			t.Fatalf("%s 应是 targetKind", kind)
		}
	}
}

// TestSeedPlanVcSchemaCountOne 创世首轮实跑回归(2026-12-10):链端 RegisterOrganization
// 不支持追加 schema(vc_flow_handler 1032 分支),组织一旦以部分 schema 注册,后续
// 补挂必然 1032「already registered」并被分类器判幂等假跳过 → 全量凭证没签发。
// SchemaCount 恒 1(下游 vi.Schema/cmp/freeze/revoke 只消费 SeedKyc1),一次注册到位。
func TestSeedPlanVcSchemaCountOne(t *testing.T) {
	cfg := SeedConfigDefaults()
	plan, err := BuildSeedPlanV2(cfg)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if len(plan.VcIssuers) != 1 {
		t.Fatalf("VcIssuers=%d, want 1", len(plan.VcIssuers))
	}
	if plan.VcIssuers[0].SchemaCount != 1 {
		t.Fatalf("SchemaCount=%d, want 1(多 schema 在链端 1032 下是定时炸弹)", plan.VcIssuers[0].SchemaCount)
	}
}

// TestSeedStaleIdempotentDataVcIssue 创世首轮实跑回归(2026-12-10):vc.issue 被分类器
// 假跳过的幂等键没有 Data(actVcIssue 成功必带 count/invalid/txHashes)——判陈旧,
// 重跑自愈,不必人工 reset。
func TestSeedStaleIdempotentDataVcIssue(t *testing.T) {
	vc := seedActionIndex()["vc.issue"]
	if vc.ID == "" {
		t.Fatal("目录缺 vc.issue")
	}
	if !seedStaleIdempotentData(vc, nil) {
		t.Fatal("vc.issue 无载荷应判陈旧")
	}
	if seedStaleIdempotentData(vc, map[string]any{"count": 2, "invalid": []any{}}) {
		t.Fatal("带 count 的正常载荷不陈旧")
	}
	sft := seedActionIndex()["sft.slot"]
	if !seedStaleIdempotentData(sft, map[string]any{"status": "skipped"}) {
		t.Fatal("sft.slot 缺 slotId 应判陈旧(既有语义)")
	}
	other := seedActionIndex()["tok.mint"]
	if seedStaleIdempotentData(other, nil) {
		t.Fatal("未登记动作不参与陈旧判定")
	}
}
