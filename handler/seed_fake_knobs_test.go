package handler

import (
	"errors"
	"strings"
	"testing"
)

// ==================== 假旋钮清理 ====================

func TestSeedCatalog_NoFakeKnobs(t *testing.T) {
	// 已删除的欺骗性参数不得再出现在目录里
	banned := map[string][]string{
		"ms.create":        {"weights"},
		"vest.claim":       {"who"},
		"cmp.create_token": {"decimals"},
	}
	for _, spec := range seedActionCatalog() {
		keys, ok := banned[spec.ID]
		if !ok {
			continue
		}
		for _, p := range spec.Params {
			for _, b := range keys {
				if p.Key == b {
					t.Fatalf("%s 仍声明假旋钮 %s", spec.ID, b)
				}
			}
		}
	}
}

func TestSeedCatalog_SkipCooldownStillDeclared(t *testing.T) {
	for _, spec := range seedActionCatalog() {
		if spec.ID != "acct.faucet" {
			continue
		}
		for _, p := range spec.Params {
			if p.Key == "skipCooldown" {
				return
			}
		}
		t.Fatal("acct.faucet.skipCooldown 应保留(本轮接通而非删除)")
	}
	t.Fatal("目录缺 acct.faucet")
}

// TestContainsFaucetRejected 领水「被拒但余额足够」的文案判定。
func TestContainsFaucetRejected(t *testing.T) {
	if !containsFaucetRejected("faucet rejected but balance is sufficient: 冷却中") {
		t.Fatal("须识别被拒文案")
	}
	if containsFaucetRejected("balance is sufficient, skip faucet") {
		t.Fatal("正常余额充足跳过不得判为被拒")
	}
}

// ==================== Tolerable 动作级容忍码 ====================

func TestTolerable_OverridesGlobal(t *testing.T) {
	// 用真实码段:seedCodesIn 只提取 285|5xx|10xx|12xx。
	// 1283 不在全局幂等表(seedIdempotentCodes 无 1283),故只能靠动作级 Tolerable 命中。
	spec := SeedActionSpec{ID: "x.test", Tolerable: []int{1283}}
	err := errors.New("chain error: 1283 token not found")
	if got := seedClassifyWithTolerable(spec, err); got != seedErrIdempotent {
		t.Fatalf("动作级容忍码应判 idempotent, got %v", got)
	}
	// 未声明的码仍按全局规则
	if got := seedClassifyWithTolerable(spec, errors.New("chain error: 1282")); got != seedErrIdempotent {
		t.Fatalf("全局幂等码仍须生效, got %v", got)
	}
}

func TestTolerable_EmptyFallsBackToGlobal(t *testing.T) {
	spec := SeedActionSpec{ID: "x.test"}
	if got := seedClassifyWithTolerable(spec, errors.New("chain error: 1282")); got != seedErrIdempotent {
		t.Fatalf("空 Tolerable 应回落全局, got %v", got)
	}
}

func TestTolerable_NilErr(t *testing.T) {
	spec := SeedActionSpec{ID: "x.test", Tolerable: []int{1}}
	if got := seedClassifyWithTolerable(spec, nil); got != seedErrBusiness {
		t.Fatalf("nil err 应为 business, got %v", got)
	}
}

var _ = strings.Contains
