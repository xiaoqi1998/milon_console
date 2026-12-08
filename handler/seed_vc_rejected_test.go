package handler

import "testing"

// ==================== 无证拦截的文案兜底(2026-12-08 实跑回归) ====================
// 实跑:cmp.reject_uncertified 两条都失败,链端只回文案
// 「VC policy required for token recipient」,没有数字码 521/522 ——
// seedHasCode 永远不命中,断言型动作被判失败。
// 与 tx.expect_fail(513 → insufficient balance)是同一类问题。

func TestSeedVcRejected_TextAlias(t *testing.T) {
	cases := []struct {
		name string
		msg  string
		want bool
	}{
		{"数字码 521", "TxFailurePayload { code: 521, message: \"VcRequired\" }", true},
		{"数字码 522", "TxFailurePayload { code: 522 }", true},
		{"文案 VcPolicyRequired", "simulate tx error: VcPolicyRequired", true},
		{"文案 VC policy required(实跑原文)",
			"submit_tx returned error status 6: {Message:simulate tx error: VC policy required for token recipient (token: 2Dtts, recipient: 2jYF)}", true},
		{"文案 vc required", "simulate tx error: vc required for recipient", true},
		{"无关错误", "simulate tx error: insufficient balance", false},
		{"空串", "", false},
	}
	for _, c := range cases {
		if got := seedVcRejected(c.msg); got != c.want {
			t.Errorf("%s: seedVcRejected(%q) = %v, want %v", c.name, c.msg, got, c.want)
		}
	}
}

// actCmpRejectUncertified 须用 seedVcRejected(含文案兜底),不能只认数字码。
func TestActCmpRejectUncertified_UsesTextFallback(t *testing.T) {
	src := mustReadFile(t, "seed_actions_steps.go")
	if !containsFold(src, "seedVcRejected(err.Error())") {
		t.Fatal("actCmpRejectUncertified 须用 seedVcRejected(含文案兜底),否则链端只回文案时永远判失败")
	}
}
