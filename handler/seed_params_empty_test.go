package handler

import "testing"

// ==================== 空串默认值不得吃掉 fallback ====================
// 回归:目录里 pStr("issuer", "签发方", "") 声明空串默认值,归一化时把 "" 写进
// params,于是 x.params.Str("issuer", c.IssuerName) 拿到 "" 而不是回落 "kycorg"
// → 整条合规链路 14 条失败。
//
// 修法:Str(key, def) 在取到空串时回落 def(空串语义 = 未设置)。

func TestSeedParamsStr_EmptyFallsBackToDefault(t *testing.T) {
	p := seedParams{"issuer": ""}
	if got := p.Str("issuer", "kycorg"); got != "kycorg" {
		t.Fatalf("空串应回落默认值, got %q", got)
	}
}

func TestSeedParamsStr_NonEmptyWins(t *testing.T) {
	p := seedParams{"issuer": "orgissuer"}
	if got := p.Str("issuer", "kycorg"); got != "orgissuer" {
		t.Fatalf("非空值应优先, got %q", got)
	}
}

func TestSeedParamsStr_MissingKeyUsesDefault(t *testing.T) {
	p := seedParams{}
	if got := p.Str("issuer", "kycorg"); got != "kycorg" {
		t.Fatalf("缺键应回落默认值, got %q", got)
	}
}

func TestSeedParamsStr_WhitespaceOnlyFallsBack(t *testing.T) {
	p := seedParams{"issuer": "   "}
	if got := p.Str("issuer", "kycorg"); got != "kycorg" {
		t.Fatalf("纯空白应回落默认值, got %q", got)
	}
}

// TestSeedParamsStrList_EmptyFallsBack 同语义适用于列表。
func TestSeedParamsStrList_EmptyFallsBack(t *testing.T) {
	p := seedParams{"credentialIds": []string{}}
	got := p.StrList("credentialIds", []string{"c1"})
	if len(got) != 1 || got[0] != "c1" {
		t.Fatalf("空列表应回落默认值, got %v", got)
	}
}

// TestCmpSetMode_EmptyModeFallsBackToPlan mode 留空须用计划里的 Any。
func TestCmpSetMode_EmptyModeFallsBackToPlan(t *testing.T) {
	c := &SeedComplianceSpec{Symbol: "SCUSD", IssuerName: "kycorg", Schema: "SeedKyc1", Mode: "Any"}
	p := seedParams{"mode": ""}
	mode := p.Str("mode", c.Mode)
	if mode != "Any" {
		t.Fatalf("mode 应回落计划的 Any, got %q", mode)
	}
}
