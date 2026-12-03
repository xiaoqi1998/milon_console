package handler

import "testing"

// ==================== ms.pq_owner 不得丢账户元数据 ====================
// 回归:actMsPqOwner 用 &SeedPlanAccount{Name,Role,Curve,SK,PUB,ADR,...} 整体覆盖
// r.accts[target],把 SeedBuildAccounts 注册时带的 Alias/AliasSuffix/SubjectType/
// AvatarURL 全丢了 → ms.did 拿到 alias="" suffix=0 → 链端 1037
// 「DID name suffix must contain the required number of digits」。
//
// 修法:覆盖时保留原账户的元数据,只更新密钥字段。

func TestSeedMergePqAccount_KeepsMetadata(t *testing.T) {
	plan := SeedPlan{
		Multisig: []SeedMultisigSpec{{
			Name: "ms01", Curve: "fndsa512",
			Alias: "seed-ms01", AliasSuffix: 4001,
		}},
	}
	plan.Multisig[0].Name = "ms01"

	// 原账户(SeedBuildAccounts 注册的)
	orig := &SeedPlanAccount{
		Name: "ms01", Role: "multisig", Curve: "fndsa512",
		SubjectType: "Personal", Alias: "seed-ms01", AliasSuffix: 4001,
		AvatarURL: "https://example.com/a.jpg",
	}

	// 模拟 ms.pq_owner 得到的新密钥(只关心元数据保留)
	got := seedMergePqAccount(orig, "ms01", "fndsa512")

	if got.Alias != "seed-ms01" {
		t.Fatalf("Alias 丢失: %q", got.Alias)
	}
	if got.AliasSuffix != 4001 {
		t.Fatalf("AliasSuffix 丢失: %d", got.AliasSuffix)
	}
	if got.SubjectType != "Personal" {
		t.Fatalf("SubjectType 丢失: %q", got.SubjectType)
	}
	if got.AvatarURL != "https://example.com/a.jpg" {
		t.Fatalf("AvatarURL 丢失: %q", got.AvatarURL)
	}
	if got.Name != "ms01" || got.Curve != "fndsa512" || got.Role != "multisig" {
		t.Fatalf("基础字段异常: %+v", got)
	}
}

// TestSeedMergePqAccount_NilOrig 无原账户时也能构造(不 panic)。
func TestSeedMergePqAccount_NilOrig(t *testing.T) {
	got := seedMergePqAccount(nil, "ms01", "fndsa512")
	if got == nil {
		t.Fatal("应返回新账户")
	}
	if got.Name != "ms01" || got.Role != "multisig" {
		t.Fatalf("基础字段异常: %+v", got)
	}
}
