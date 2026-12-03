package handler

import (
	"path/filepath"
	"testing"
)

// ==================== 数据集命名空间(仅由 seed 短语决定) ====================

func TestSeedDatasetID_Stable(t *testing.T) {
	a := seedDatasetID("milon-devnet-seed-v1")
	b := seedDatasetID("milon-devnet-seed-v1")
	if a != b {
		t.Fatalf("同短语须同 id: %s vs %s", a, b)
	}
	if len(a) != 16 {
		t.Fatalf("id 须 16 hex, got %d (%s)", len(a), a)
	}
}

func TestSeedDatasetID_Isolation(t *testing.T) {
	if seedDatasetID("phrase-a") == seedDatasetID("phrase-b") {
		t.Fatal("不同短语必须不同 id")
	}
}

func TestSeedDatasetID_IgnoresActions(t *testing.T) {
	// 命名空间只由短语决定:动作清单变化不得影响 id
	a, _ := seedResolveActions([]SeedActionConfig{{ID: "acct.faucet", Enabled: true}},
		seedDefaultRunOptions(), "p")
	b, _ := seedResolveActions([]SeedActionConfig{{ID: "acct.faucet", Enabled: true, Params: map[string]any{"count": 3}}},
		seedDefaultRunOptions(), "p")
	if a.DatasetID != b.DatasetID {
		t.Fatal("改参数不得改变 DatasetID")
	}
	if a.ConfigHash == b.ConfigHash {
		t.Fatal("改参数应改变 ConfigHash(指纹),否则指纹无意义")
	}
}

func TestSeedResolveActions_SetsDatasetID(t *testing.T) {
	ap, errs := seedResolveActions([]SeedActionConfig{{ID: "acct.faucet", Enabled: true}},
		seedDefaultRunOptions(), "my-phrase")
	if len(errs) > 0 {
		t.Fatalf("校验失败: %v", errs)
	}
	if ap.DatasetID != seedDatasetID("my-phrase") {
		t.Fatalf("DatasetID=%s, want %s", ap.DatasetID, seedDatasetID("my-phrase"))
	}
}

// ==================== 数据集登记表 ====================

func TestSeedDatasetRegistry_RoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "ds.json")
	if err := ensureSeedDatasetRegistered(p, "abc123", "phrase-a"); err != nil {
		t.Fatal(err)
	}
	reg := loadSeedDatasetRegistry(p)
	if reg["abc123"].SeedPhrase != "phrase-a" {
		t.Fatalf("登记失败: %+v", reg)
	}
	if reg["abc123"].CreatedAt == 0 {
		t.Fatal("CreatedAt 须写入")
	}
}

func TestSeedDatasetRegistry_Idempotent(t *testing.T) {
	p := filepath.Join(t.TempDir(), "ds.json")
	_ = ensureSeedDatasetRegistered(p, "abc", "p1")
	first := loadSeedDatasetRegistry(p)["abc"].CreatedAt
	_ = ensureSeedDatasetRegistered(p, "abc", "p1")
	second := loadSeedDatasetRegistry(p)["abc"].CreatedAt
	if first != second {
		t.Fatal("重复登记不得覆盖 CreatedAt")
	}
}

func TestSeedDatasetRegistry_MissingFileEmpty(t *testing.T) {
	p := filepath.Join(t.TempDir(), "nope.json")
	if got := loadSeedDatasetRegistry(p); len(got) != 0 {
		t.Fatalf("缺文件应返回空 map, got %v", got)
	}
}

func TestSeedDatasetRegistry_Remove(t *testing.T) {
	p := filepath.Join(t.TempDir(), "ds.json")
	_ = ensureSeedDatasetRegistered(p, "abc", "p1")
	_ = ensureSeedDatasetRegistered(p, "def", "p2")
	if err := removeSeedDatasetRegistered(p, "abc"); err != nil {
		t.Fatal(err)
	}
	reg := loadSeedDatasetRegistry(p)
	if _, ok := reg["abc"]; ok {
		t.Fatal("abc 应已删除")
	}
	if _, ok := reg["def"]; !ok {
		t.Fatal("def 不得受影响")
	}
}
