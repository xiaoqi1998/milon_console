package handler

import "testing"

// ==================== 归集不得被幂等键永久挡住(2026-12-08 实跑回归) ====================
// 回归:devNet 实跑时归集第一次「收到 0 户、仍缺 5.21 MIL」并落了幂等键,
// 之后管理员余额仍不够,归集却永远「幂等命中」被跳过 —— 缺口再也不会被补。
//
// 归集的语义是「按实时余额补足缺口」,天然幂等(重算不会重复收),
// 因此它**不应该落幂等键**;每次跑都按当时的余额重新判断。

// TestSeedConsolidate_NotIdempotentKeyed 归集动作不得落幂等键。
func TestSeedConsolidate_NotIdempotentKeyed(t *testing.T) {
	// 目录里用 seedIdempotentSkip 标记「执行器不落幂等键」的动作
	spec := seedActionCatalogEntry(t, "acct.consolidate")
	if !spec.SkipIdempotentKey {
		t.Fatal("acct.consolidate 须声明 SkipIdempotentKey:按实时余额重算,不落幂等键")
	}
	// 对照:普通动作不得误标。
	// (acct.faucet 也声明了 SkipIdempotentKey —— 余额被抽干后须能重新领水,
	//  见 seed_faucet_idem_test.go,故不在对照列表里)
	for _, id := range []string{"tok.create", "sft.slot", "vest.create"} {
		s := seedActionCatalogEntry(t, id)
		if s.SkipIdempotentKey {
			t.Errorf("%s 不应声明 SkipIdempotentKey", id)
		}
	}
}

// TestSeedExecStep_SkipsIdempotentKeyForFlagged 声明了 SkipIdempotentKey 的动作
// 执行成功后不得写幂等键(否则下一轮永远跳过)。
func TestSeedExecStep_SkipsIdempotentKeyForFlagged(t *testing.T) {
	st := &SeedState{data: map[string]map[string]any{}}
	st.UsePrefix("ns1")

	// 模拟 recordSuccess 的落键判定
	spec := seedActionCatalogEntry(t, "acct.consolidate")
	if !spec.SkipIdempotentKey {
		t.Fatal("前置:须声明 SkipIdempotentKey")
	}
	if !seedShouldMarkIdempotent(spec) {
		// 期望:不落键
	} else {
		t.Fatal("SkipIdempotentKey 的动作不应落幂等键")
	}

	// 对照:普通动作须落键
	normal := seedActionCatalogEntry(t, "tok.create")
	if !seedShouldMarkIdempotent(normal) {
		t.Fatal("普通动作应落幂等键")
	}
	_ = st
}
