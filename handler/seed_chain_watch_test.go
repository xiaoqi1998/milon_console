package handler

import (
	"os"
	"path/filepath"
	"testing"
)

// ==================== 链重置检测 ====================
// 信号:genesisHash(block 0 哈希)。链每次重置都会产生新哈希,
// 与本地记录的上次值比对即可判定「是否新创世」。

func TestChainSeenStore_RoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "chain_seen.json")
	// genesisTimeMs = 链上 block 0 的 timestamp(创世时间)
	if err := recordChainSeen(p, 10010, "aaaa1111", 500, 1000); err != nil {
		t.Fatal(err)
	}
	rec, ok := loadChainSeen(p, 10010)
	if !ok {
		t.Fatal("应能读回")
	}
	if rec.GenesisHash != "aaaa1111" {
		t.Fatalf("genesisHash=%s", rec.GenesisHash)
	}
	if rec.GenesisTimeMs != 500 {
		t.Fatalf("创世时间应为 500, got %d", rec.GenesisTimeMs)
	}
	if rec.FirstSeenAt != 1000 || rec.LastSeenAt != 1000 {
		t.Fatalf("时间戳不符: %+v", rec)
	}
}

func TestChainSeenStore_DetectsReset(t *testing.T) {
	p := filepath.Join(t.TempDir(), "chain_seen.json")
	_ = recordChainSeen(p, 10010, "old-hash", 500, 1000)

	// 同一哈希 → 未重置
	rec, _ := loadChainSeen(p, 10010)
	if chainResetDetected(rec, "old-hash") {
		t.Fatal("同哈希不应判重置")
	}
	// 新哈希 → 重置
	if !chainResetDetected(rec, "new-hash") {
		t.Fatal("新哈希应判重置")
	}
}

func TestChainSeenStore_FirstTimeNoReset(t *testing.T) {
	// 首次见到该 chainId:没有历史记录,不算"重置"(只是首次)
	rec := chainSeenRecord{}
	if chainResetDetected(rec, "any-hash") {
		t.Fatal("首次记录不应判重置")
	}
}

// TestChainSeenStore_SameHashKeepsFirstSeen 同哈希重复观测:FirstSeenAt 不变。
func TestChainSeenStore_SameHashKeepsFirstSeen(t *testing.T) {
	p := filepath.Join(t.TempDir(), "chain_seen.json")
	_ = recordChainSeen(p, 10010, "h1", 500, 1000)
	_ = recordChainSeen(p, 10010, "h1", 500, 2000)
	rec, _ := loadChainSeen(p, 10010)
	if rec.FirstSeenAt != 1000 {
		t.Fatalf("同哈希 FirstSeenAt 应保持 1000, got %d", rec.FirstSeenAt)
	}
	if rec.LastSeenAt != 2000 {
		t.Fatalf("LastSeenAt 应更新 2000, got %d", rec.LastSeenAt)
	}
	if rec.GenesisTimeMs != 500 {
		t.Fatalf("创世时间应保持 500, got %d", rec.GenesisTimeMs)
	}
}

// TestChainSeenStore_HashChangeResetsFirstSeen 哈希变化 = 链重置:FirstSeenAt 与创世时间都要换。
func TestChainSeenStore_HashChangeResetsFirstSeen(t *testing.T) {
	p := filepath.Join(t.TempDir(), "chain_seen.json")
	_ = recordChainSeen(p, 10010, "h1", 500, 1000)
	_ = recordChainSeen(p, 10010, "h2", 600, 2000)
	rec, _ := loadChainSeen(p, 10010)
	if rec.GenesisHash != "h2" {
		t.Fatalf("哈希应更新为 h2: %s", rec.GenesisHash)
	}
	if rec.FirstSeenAt != 2000 {
		t.Fatalf("重置后 FirstSeenAt 应更新为 2000, got %d", rec.FirstSeenAt)
	}
	if rec.GenesisTimeMs != 600 {
		t.Fatalf("创世时间应更新为 600, got %d", rec.GenesisTimeMs)
	}
}

// TestChainSeenStore_MultiChain 不同 chainId 互不干扰。
func TestChainSeenStore_MultiChain(t *testing.T) {
	p := filepath.Join(t.TempDir(), "chain_seen.json")
	_ = recordChainSeen(p, 10010, "h-dev", 500, 1000)
	_ = recordChainSeen(p, 10011, "h-other", 500, 1000)
	a, _ := loadChainSeen(p, 10010)
	b, _ := loadChainSeen(p, 10011)
	if a.GenesisHash == b.GenesisHash {
		t.Fatal("不同 chainId 应独立记录")
	}
}

// TestSeedAutoConfig_DefaultOff 自动生成默认关闭。
func TestSeedAutoConfig_DefaultOff(t *testing.T) {
	p := filepath.Join(t.TempDir(), "auto.json")
	cfg := loadSeedAutoConfig(p)
	if cfg.Enabled {
		t.Fatal("默认须关闭")
	}
	if cfg.Preset == "" {
		t.Fatal("预设须有默认值")
	}
}

func TestSeedAutoConfig_RoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "auto.json")
	if err := saveSeedAutoConfig(p, seedAutoConfig{Enabled: true, Preset: "minimal"}); err != nil {
		t.Fatal(err)
	}
	cfg := loadSeedAutoConfig(p)
	if !cfg.Enabled || cfg.Preset != "minimal" {
		t.Fatalf("配置不符: %+v", cfg)
	}
}

// TestClearStaleSeedData 链重置后须清空旧数据(链上已不存在,留着是脏数据)。
func TestClearStaleSeedData(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "seed_state.json")
	regPath := filepath.Join(dir, "seed_datasets.json")
	jobsDir := filepath.Join(dir, "seed_jobs")

	// 造点旧数据
	if err := os.MkdirAll(jobsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(jobsDir, "old.json"), []byte("{}"), 0o644)
	_ = os.WriteFile(statePath, []byte(`{"abc:actions":{"tok.create:ST01":{}}}`), 0o644)
	_ = saveSeedDatasetRegistry(regPath, map[string]seedDatasetMeta{
		"abc": {SeedPhrase: "p", CreatedAt: 1},
	})

	n, err := clearStaleSeedData(statePath, regPath, jobsDir)
	if err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Fatal("应报告清理条数")
	}
	st := LoadSeedState(statePath)
	if len(st.Data()) != 0 {
		t.Fatalf("状态文件应已清空: %+v", st.Data())
	}
	if reg := loadSeedDatasetRegistry(regPath); len(reg) != 0 {
		t.Fatalf("登记表应已清空: %+v", reg)
	}
	if ents, _ := os.ReadDir(jobsDir); len(ents) != 0 {
		t.Fatalf("job 目录应已清空: %d", len(ents))
	}
}

// TestClearStaleSeedData_KeepsChainSeen 清空不得删链标识记录(否则每次轮询都当首次)。
func TestClearStaleSeedData_KeepsChainSeen(t *testing.T) {
	dir := t.TempDir()
	seenPath := filepath.Join(dir, "seed_chain_seen.json")
	_ = recordChainSeen(seenPath, 10010, "h", 500, 1000)

	_, err := clearStaleSeedData(
		filepath.Join(dir, "seed_state.json"),
		filepath.Join(dir, "seed_datasets.json"),
		filepath.Join(dir, "seed_jobs"))
	if err != nil {
		t.Fatal(err)
	}
	if rec, ok := loadChainSeen(seenPath, 10010); !ok || rec.GenesisHash != "h" {
		t.Fatal("链标识记录不得被清空")
	}
}
