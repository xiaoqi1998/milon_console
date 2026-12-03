package handler

import (
	"strings"
	"testing"
)

// ==================== 只勾 cmp.create_token 时的 tokens.count ====================
// 回归:cmp.create_token 默认 count=1 设置 ComplianceCount=1,但没勾 tok.create
// 时 Tokens.Count=0 → 校验失败「complianceCount: 须在 0..tokens.count(0), got 1」
// → 「单实体造合规代币」完全不可用。
//
// 修法:合规代币是从 tok.create 的 count 里划走前 N 个,故 Tokens.Count 至少等于
// ComplianceCount。

func TestSeedPlanSpec_ComplianceOnlyRaisesTokenCount(t *testing.T) {
	spec := seedPlanSpecFromActions([]seedResolvedAction{
		{Spec: seedActionCatalogEntry(t, "cmp.create_token"),
			Params: seedParams{"count": 2}},
	})
	if spec.Tokens.Count < 2 {
		t.Fatalf("Tokens.Count 须 ≥ ComplianceCount(2), got %d", spec.Tokens.Count)
	}
	if spec.Tokens.ComplianceCount != 2 {
		t.Fatalf("ComplianceCount 应为 2, got %d", spec.Tokens.ComplianceCount)
	}
	// 单勾合规动作仍缺账号/VC 前置(由归一阶段自动补),这里只校验
	// 「complianceCount 不得超出 tokens.count」这条被修好。
	for _, e := range ValidateSeedConfig(spec) {
		if strings.Contains(e, "complianceCount: 须在") {
			t.Fatalf("complianceCount 与 tokens.count 仍不一致: %s", e)
		}
	}
}

// TestSeedPlanSpec_ComplianceWithTokens 已有 tok.create 时不得缩水。
func TestSeedPlanSpec_ComplianceWithTokens(t *testing.T) {
	spec := seedPlanSpecFromActions([]seedResolvedAction{
		{Spec: seedActionCatalogEntry(t, "tok.create"), Params: seedParams{"count": 5}},
		{Spec: seedActionCatalogEntry(t, "cmp.create_token"), Params: seedParams{"count": 2}},
	})
	if spec.Tokens.Count != 5 {
		t.Fatalf("Tokens.Count 应保持 5, got %d", spec.Tokens.Count)
	}
}
