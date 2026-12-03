package handler

import "testing"

// ==================== 转账按余额百分比 ====================
// devNet 水龙头单次只给 1 MIL 且有 4h 冷却,跑完前置动作后余额不足转固定金额
// (日志:余额 958723 < 需要 1000000 全部跳过;批量转账 644694 < 5000000 失败)。
// 修法:按余额的 N%(默认 98)转账,留 2% 作 gas。

func TestSeedRatioAmount_Basic(t *testing.T) {
	// 余额 1_000_000,98% → 980_000
	if got := seedRatioAmount(1_000_000, 98); got != 980_000 {
		t.Fatalf("got %d want 980000", got)
	}
}

func TestSeedRatioAmount_ZeroRatioUsesDefault(t *testing.T) {
	// ratio 0 视为未设置 → 用默认 98
	if got := seedRatioAmount(1_000_000, 0); got != 980_000 {
		t.Fatalf("ratio=0 应回落默认 98, got %d", got)
	}
}

func TestSeedRatioAmount_ClampRange(t *testing.T) {
	// >100 钳到 100;负数视为未设置 → 默认 98(与 ratio=0 同语义)
	if got := seedRatioAmount(1_000_000, 150); got != 1_000_000 {
		t.Fatalf("ratio>100 应钳到 100, got %d", got)
	}
	if got := seedRatioAmount(1_000_000, -5); got != 980_000 {
		t.Fatalf("ratio<0 应回落默认 98, got %d", got)
	}
}

func TestSeedRatioAmount_ZeroBalance(t *testing.T) {
	if got := seedRatioAmount(0, 98); got != 0 {
		t.Fatalf("余额 0 应返回 0, got %d", got)
	}
}

func TestSeedRatioAmount_SmallBalance(t *testing.T) {
	// 余额 10,98% → 9(向下取整)
	if got := seedRatioAmount(10, 98); got != 9 {
		t.Fatalf("got %d want 9", got)
	}
}

// TestSeedRatioBatchAmounts_RespectsTotal 批量转账:总额不超过余额的 ratio%。
func TestSeedRatioBatchAmounts_RespectsTotal(t *testing.T) {
	balance := uint64(1_000_000)
	got := seedRatioBatchAmounts(balance, 98, 3)
	if len(got) != 3 {
		t.Fatalf("应 3 笔, got %d", len(got))
	}
	var sum uint64
	for _, a := range got {
		sum += a
	}
	if sum > balance*98/100 {
		t.Fatalf("总额 %d 超出余额 98%%(%d)", sum, balance*98/100)
	}
	if sum == 0 {
		t.Fatal("总额不应为 0")
	}
}

func TestSeedRatioBatchAmounts_ZeroRecipients(t *testing.T) {
	if got := seedRatioBatchAmounts(1_000_000, 98, 0); got != nil {
		t.Fatalf("无收款人应返回 nil, got %v", got)
	}
}
