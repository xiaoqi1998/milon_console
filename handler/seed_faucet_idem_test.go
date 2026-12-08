package handler

import "testing"

// ==================== 领水不得被幂等键锁死(2026-12-08 实跑回归) ====================
// 实跑:tx.batch_transfer 失败(test01 余额 303,需 4,704 gas)。
// test01 的余额是被**上一轮(修复前)的归集**收空的,但它领水走「幂等命中」被跳过
// —— 幂等键把「余额已损坏」的状态锁死,永远补不回来。
//
// 领水的语义是「确保余额够」:余额不足就该重新尝试,不该被幂等键跳过。
// 修法:领水动作声明 SkipIdempotentKey,由 handler 自己按实时余额判断。

func TestSeedCatalog_FaucetNotIdempotentKeyed(t *testing.T) {
	spec := seedActionCatalogEntry(t, "acct.faucet")
	if !spec.SkipIdempotentKey {
		t.Fatal("acct.faucet 须声明 SkipIdempotentKey:按实时余额判断,余额不足要重试领水")
	}
}

// actFaucet 自身已有余额判断:低于 minBalance 就领水。
// 声明 SkipIdempotentKey 后每次都会走到这段逻辑(不被幂等键挡)。
func TestActFaucet_ChecksBalanceItself(t *testing.T) {
	src := mustReadFile(t, "seed_actions_steps.go")
	if !containsFold(src, "if before >= minBal {") {
		t.Fatal("actFaucet 须按实时余额判断是否需要领水")
	}
	if !containsFold(src, "return x.skip(fmt.Sprintf(\"余额充足 %d\", before))") {
		t.Fatal("余额充足时应记 skipped(保留原有语义)")
	}
}
