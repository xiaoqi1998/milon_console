package handler

import "testing"

// ==================== 水龙头冷却应判 deferred,不是 idempotent ====================
// 回归:seedIdempotentNeedles 含 "cooldown",导致
// 「faucet cooldown active (86286000 ms remaining)」被判幂等 →
// vc.issue 整步 skipped,组织注册/凭证披露全被掩盖(实测合规链路 4 条连带失败)。
//
// 冷却 = 当下做不了、稍后可做,属 deferred(不落幂等键,下轮重试)。

func TestSeedClassifyErr_FaucetCooldownIsDeferred(t *testing.T) {
	msg := `issuer faucet: claim faucet: submit_tx returned error status 6: ` +
		`{Message:simulate tx error: faucet cooldown active (86286000 ms remaining)}`
	got := seedClassifyErr(msg)
	if got != seedErrDeferred {
		t.Fatalf("水龙头冷却应判 deferred, got %v", got)
	}
}

// TestSeedClassifyErr_OtherCooldownStillIdempotent 其它场景的冷却仍按原语义
// (如 SFT 冻结后的冷却),这里只锁定水龙头这一种。
func TestSeedClassifyErr_AliasOccupiedStillIdempotent(t *testing.T) {
	// K1 后宽词归动作白名单:acct.did 认 "alias occupied",别的动作不认
	got := seedClassifyErrForAction("acct.did", "DID name alias occupied by another subject")
	if got != seedErrIdempotent {
		t.Fatalf("别名被占仍应判 idempotent, got %v", got)
	}
	if other := seedClassifyErrForAction("tok.mint", "DID name alias occupied"); other != seedErrBusiness {
		t.Fatalf("白名单外动作不应认领宽词, got %v", other)
	}
}
