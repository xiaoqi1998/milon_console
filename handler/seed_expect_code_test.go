package handler

import "testing"

// ==================== 预期失败断言:数字码 + 文案别名 ====================
// 回归:devNet 模拟阶段报错文案里没有数字码 513(只有
// "insufficient balance"),seedHasCode 永远不命中 → tx.expect_fail 每次必延后,
// 任务永远拿不到干净的 completed。

func TestSeedExpectCodeMatched_NumericCode(t *testing.T) {
	if !seedExpectCodeMatched(513, "TxFailurePayload { code: 513 }") {
		t.Fatal("数字码 513 应命中")
	}
	if seedExpectCodeMatched(513, "TxFailurePayload { code: 541 }") {
		t.Fatal("541 不应命中 513")
	}
}

func TestSeedExpectCodeMatched_TextAlias(t *testing.T) {
	if !seedExpectCodeMatched(513, "simulate tx error: insufficient balance") {
		t.Fatal("513 应命中文案别名 insufficient balance")
	}
	if !seedExpectCodeMatched(1287, "SelfTransfer: self transfer is not allowed") {
		t.Fatal("1287 应命中文案别名 self transfer")
	}
	if seedExpectCodeMatched(513, "simulate tx error: self transfer") {
		t.Fatal("self transfer 不应命中 513")
	}
	if seedExpectCodeMatched(1287, "insufficient balance") {
		t.Fatal("insufficient balance 不应命中 1287")
	}
}

func TestSeedExpectCodeMatched_UnknownCodeOnlyNumeric(t *testing.T) {
	if seedExpectCodeMatched(1056, "schema count exceeds limit") {
		t.Fatal("无别名映射的码只认数字码")
	}
	if !seedExpectCodeMatched(1056, "TxFailurePayload { code: 1056 }") {
		t.Fatal("数字码仍须命中")
	}
}
