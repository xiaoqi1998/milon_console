package handler

import "testing"

// ==================== 组织注册幂等须校验 schema ====================
// 回归:vcFlowEnsureOrganization 只看 OrganizationCapabilities 是否存在就跳过,
// 不校验目标 schema 是否真的注册了。链上组织已存在但缺 SeedKyc1 时,
// CredentialId 查不到 → 合规链路 credential definition not found(1062)。
//
// 修法:解析已注册的 credential_schemas,缺的补注册(不能整体跳过)。

func TestSeedMissingSchemas_AllPresent(t *testing.T) {
	caps := map[string]any{
		"roles":              []any{"VcIssuer"},
		"credential_schemas": []any{"SeedKyc1", "SeedKyc2"},
	}
	got := seedMissingSchemas(caps, []string{"SeedKyc1", "SeedKyc2"})
	if len(got) != 0 {
		t.Fatalf("全部已注册时应返回空, got %v", got)
	}
}

func TestSeedMissingSchemas_SomeMissing(t *testing.T) {
	caps := map[string]any{
		"credential_schemas": []any{"SeedKyc2"},
	}
	got := seedMissingSchemas(caps, []string{"SeedKyc1", "SeedKyc2"})
	if len(got) != 1 || got[0] != "SeedKyc1" {
		t.Fatalf("应识别出 SeedKyc1 缺失, got %v", got)
	}
}

func TestSeedMissingSchemas_EmptyCaps(t *testing.T) {
	got := seedMissingSchemas(map[string]any{}, []string{"SeedKyc1"})
	if len(got) != 1 {
		t.Fatalf("空能力声明应全部视为缺失, got %v", got)
	}
}

func TestSeedMissingSchemas_StringSlice(t *testing.T) {
	// SDK 解码可能是 []string 而非 []any
	caps := map[string]any{"credential_schemas": []string{"SeedKyc1"}}
	got := seedMissingSchemas(caps, []string{"SeedKyc1", "SeedKyc2"})
	if len(got) != 1 || got[0] != "SeedKyc2" {
		t.Fatalf("应识别出 SeedKyc2 缺失, got %v", got)
	}
}
