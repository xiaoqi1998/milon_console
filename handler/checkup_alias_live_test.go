package handler

import (
	"context"
	"os"
	"testing"

	milon "github.com/milon-labs/milon-go-sdk"
)

// TestLiveDidAliasFullNameAgainstChain 用真实链上 Document view 验证:
// 1) SDK 解码后 alias 结构里 suffix 的真实 Go 类型;
// 2) didDocumentFullName 还原出的完整名与 scan 索引 rpc_account.alias 相等。
//
// 需要外网(链 + scan),默认跳过;设 MILON_LIVE_ALIAS=1 开启。
func TestLiveDidAliasFullNameAgainstChain(t *testing.T) {
	if os.Getenv("MILON_LIVE_ALIAS") != "1" {
		t.Skip("需外网,设 MILON_LIVE_ALIAS=1 开启")
	}
	const addr = "hWLoJ6APAjPNoueZ7pdiaSJPpKb"

	mc, err := milon.NewClient(milon.DevNet)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	r := &checkupMilonReader{mc: mc}
	v, err := r.CallView(vcFlowIdentityApp, "Document", map[string]any{"subject": addr})
	if err != nil {
		t.Fatalf("链上 Document view 失败: %v", err)
	}
	doc, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("Document 非 map: %T", v)
	}
	am, ok := doc["alias"].(map[string]any)
	if !ok {
		t.Fatalf("alias 非 map: %T", doc["alias"])
	}
	t.Logf("SDK 解码: alias.alias=%T(%v) alias.suffix=%T(%v)",
		am["alias"], am["alias"], am["suffix"], am["suffix"])

	full := didDocumentFullName(doc)
	t.Logf("didDocumentFullName = %q", full)
	if full == "" {
		t.Fatalf("完整名不应为空")
	}

	// 与真实 scan 索引比
	cc := &checkupCtx{Ctx: context.Background()}
	mi, err := fetchCheckupScanAccount(cc, addr)
	if err != nil {
		t.Fatalf("scan 取数失败: %v", err)
	}
	rpc, _ := mi["rpc_account"].(map[string]any)
	idxAlias := checkupScalarText(checkupMapGetFold(rpc, "alias"))
	t.Logf("scan rpc_account.alias = %q", idxAlias)
	if full != idxAlias {
		t.Fatalf("完整名与索引不一致: 链上=%q 索引=%q", full, idxAlias)
	}
}

