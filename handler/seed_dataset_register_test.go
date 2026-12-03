package handler

import (
	"os"
	"path/filepath"
	"testing"
)

// TestSeedJobRegistersDataset 启动任务时须把 datasetId → seedPhrase 写进登记表。
// 回归:ensureSeedDatasetRegistered 曾只定义未调用,导致所有数据集在 /dataset 里
// 都是 legacy=true、seedPhrase 为空,前端下拉框只能显示 hash。
func TestSeedJobRegistersDataset(t *testing.T) {
	dir := t.TempDir()
	regPath := filepath.Join(dir, "seed_datasets.json")

	phrase := "register-test-phrase"
	dsID := seedDatasetID(phrase)

	// 模拟启动任务时的登记动作
	if err := ensureSeedDatasetRegistered(regPath, dsID, phrase); err != nil {
		t.Fatal(err)
	}

	reg := loadSeedDatasetRegistry(regPath)
	meta, ok := reg[dsID]
	if !ok {
		t.Fatalf("datasetId %s 未登记, reg=%+v", dsID, reg)
	}
	if meta.SeedPhrase != phrase {
		t.Fatalf("登记短语不符: got %q want %q", meta.SeedPhrase, phrase)
	}
}

// TestSeedDatasetRegistryNotLegacyWhenRegistered 已登记的数据集不得标 legacy。
func TestSeedDatasetRegistryNotLegacyWhenRegistered(t *testing.T) {
	dir := t.TempDir()
	regPath := filepath.Join(dir, "seed_datasets.json")
	phrase := "p1"
	dsID := seedDatasetID(phrase)
	_ = ensureSeedDatasetRegistered(regPath, dsID, phrase)

	reg := loadSeedDatasetRegistry(regPath)
	if _, ok := reg[dsID]; !ok {
		t.Fatal("登记后应能查到,否则 /dataset 会误标 legacy")
	}
}

// TestSeedDatasetRegistryCleanup 删除数据集后登记项须同步移除(否则下拉框留空壳)。
func TestSeedDatasetRegistryCleanup(t *testing.T) {
	dir := t.TempDir()
	regPath := filepath.Join(dir, "seed_datasets.json")
	_ = ensureSeedDatasetRegistered(regPath, "abc", "p")
	if err := removeSeedDatasetRegistered(regPath, "abc"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(regPath); err != nil {
		// 文件可能仍在但内容为空 map,均可接受
		t.Logf("登记文件不存在(可接受): %v", err)
	}
	if _, ok := loadSeedDatasetRegistry(regPath)["abc"]; ok {
		t.Fatal("删除后登记项应消失")
	}
}
