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

// ==================== reset pending 标记(2026-12-17) ====================
// 背景:「链重置」信号原本是一次性消费的——谁先观测到新创世,recordChainSeen 就把新
// 哈希写进盘,之后 chainResetDetected 恒为 false。前端页面加载即调 GET /chain-status,
// 该端点只清数据 + 记录、不起任务,于是 watcher 再也看不到 reset,只能靠「本链无测试
// 数据」兜底。pending 把信号留在盘上,直到自动任务真的起起来才消费。

// TestRecordChainSeen_MarksPendingOnHashChange 哈希变化(链重置)须落 pending 标记。
func TestRecordChainSeen_MarksPendingOnHashChange(t *testing.T) {
	p := filepath.Join(t.TempDir(), "chain_seen.json")
	_ = recordChainSeen(p, 10010, "h1", 500, 1000)
	_ = recordChainSeen(p, 10010, "h2", 600, 2000)

	rec, ok := loadChainSeen(p, 10010)
	if !ok {
		t.Fatal("应能读回")
	}
	if !rec.PendingReset {
		t.Fatal("哈希变化须置 pendingReset")
	}
	if rec.PendingGenesisHash != "h2" {
		t.Fatalf("pendingGenesisHash 应为新哈希 h2, got %q", rec.PendingGenesisHash)
	}
	if rec.PendingSince != 2000 {
		t.Fatalf("pendingSince 应为观测时刻 2000, got %d", rec.PendingSince)
	}
}

// TestRecordChainSeen_FirstSightingNoPending 首次见到该 chainId 不算重置,不得置 pending。
func TestRecordChainSeen_FirstSightingNoPending(t *testing.T) {
	p := filepath.Join(t.TempDir(), "chain_seen.json")
	_ = recordChainSeen(p, 10010, "h1", 500, 1000)
	rec, _ := loadChainSeen(p, 10010)
	if rec.PendingReset {
		t.Fatal("首次观测不应置 pending")
	}
}

// TestRecordChainSeen_KeepsPendingOnSameHash 同哈希重复观测不得清掉已有 pending。
func TestRecordChainSeen_KeepsPendingOnSameHash(t *testing.T) {
	p := filepath.Join(t.TempDir(), "chain_seen.json")
	_ = recordChainSeen(p, 10010, "h1", 500, 1000)
	_ = recordChainSeen(p, 10010, "h2", 600, 2000) // 置 pending
	_ = recordChainSeen(p, 10010, "h2", 600, 3000) // 同哈希再观测

	rec, _ := loadChainSeen(p, 10010)
	if !rec.PendingReset || rec.PendingGenesisHash != "h2" {
		t.Fatalf("同哈希重复观测不得丢 pending: %+v", rec)
	}
	if rec.PendingSince != 2000 {
		t.Fatalf("pendingSince 应保持首次置位时刻 2000, got %d", rec.PendingSince)
	}
}

// TestConsumeChainPending 哈希匹配才消费;不匹配须保留。
func TestConsumeChainPending(t *testing.T) {
	p := filepath.Join(t.TempDir(), "chain_seen.json")
	_ = recordChainSeen(p, 10010, "h1", 500, 1000)
	_ = recordChainSeen(p, 10010, "h2", 600, 2000)

	// 哈希不匹配(读到的是另一条链)→ 不得消费
	if err := consumeChainPending(p, 10010, "other-hash"); err != nil {
		t.Fatal(err)
	}
	if rec, _ := loadChainSeen(p, 10010); !rec.PendingReset {
		t.Fatal("哈希不匹配不得消费 pending")
	}

	// 哈希匹配 → 消费
	if err := consumeChainPending(p, 10010, "h2"); err != nil {
		t.Fatal(err)
	}
	rec, _ := loadChainSeen(p, 10010)
	if rec.PendingReset {
		t.Fatalf("哈希匹配应消费 pending: %+v", rec)
	}
	if rec.PendingGenesisHash != "" || rec.PendingSince != 0 {
		t.Fatalf("消费后须清空 pending 字段: %+v", rec)
	}
	// 消费不得动观测记录本身
	if rec.GenesisHash != "h2" || rec.FirstSeenAt != 2000 {
		t.Fatalf("消费不得改动观测记录: %+v", rec)
	}
}

// TestConsumeChainPending_NoRecord 无记录时消费是幂等空操作。
func TestConsumeChainPending_NoRecord(t *testing.T) {
	p := filepath.Join(t.TempDir(), "chain_seen.json")
	if err := consumeChainPending(p, 10010, "h2"); err != nil {
		t.Fatalf("无记录应无错: %v", err)
	}
}

// TestChainSeenStore_LegacyFileWithoutPending 旧格式(无 pending 字段)须照常读。
func TestChainSeenStore_LegacyFileWithoutPending(t *testing.T) {
	p := filepath.Join(t.TempDir(), "chain_seen.json")
	legacy := `{"10010":{"genesisHash":"h1","genesisTimeMs":500,"firstSeenAt":1000,"lastSeenAt":1000}}`
	if err := os.WriteFile(p, []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	rec, ok := loadChainSeen(p, 10010)
	if !ok || rec.GenesisHash != "h1" {
		t.Fatalf("旧格式应可读: %+v ok=%v", rec, ok)
	}
	if rec.PendingReset {
		t.Fatal("旧格式无 pending 字段 → 视为无 pending")
	}
}

// TestClearChainPendingAll 手动造数成功后清掉全部 pending(防 watcher 再起一个任务)。
func TestClearChainPendingAll(t *testing.T) {
	p := filepath.Join(t.TempDir(), "chain_seen.json")
	_ = recordChainSeen(p, 10010, "h1", 500, 1000)
	_ = recordChainSeen(p, 10010, "h2", 600, 2000)
	_ = recordChainSeen(p, 10011, "x1", 500, 1000)
	_ = recordChainSeen(p, 10011, "x2", 600, 2000)

	if err := clearChainPendingAll(p); err != nil {
		t.Fatal(err)
	}
	for _, id := range []uint64{10010, 10011} {
		rec, ok := loadChainSeen(p, id)
		if !ok {
			t.Fatalf("chainId %d 记录应保留", id)
		}
		if rec.PendingReset {
			t.Fatalf("chainId %d 的 pending 应被清", id)
		}
		if rec.GenesisHash == "" {
			t.Fatalf("chainId %d 的观测记录不得被清", id)
		}
	}
}

// TestPending_SurvivesHttpObservation 回归:前端 /chain-status 先看到新创世(只记录、不起
// 任务),watcher 下一轮 reset 已为 false —— 这正是 2026-12-17「创世后没自动造数」的根因。
// pending 必须仍在,且即使本链已有数据也必须触发首次生成。
func TestPending_SurvivesHttpObservation(t *testing.T) {
	p := filepath.Join(t.TempDir(), "chain_seen.json")
	_ = recordChainSeen(p, 10010, "old", 500, 1000)
	// 前端 /chain-status 观测:recordChainSeen 把新哈希写盘,reset 信号被"看一眼"消费掉
	_ = recordChainSeen(p, 10010, "new", 600, 2000)

	prev, hadPrev := loadChainSeen(p, 10010)
	if !hadPrev {
		t.Fatal("应有记录")
	}
	reset := chainResetDetected(prev, "new")
	if reset {
		t.Fatal("哈希已被记录,reset 应为 false(原缺陷就出在这里)")
	}
	pending := prev.PendingReset && prev.PendingGenesisHash == "new"
	if !pending {
		t.Fatal("pending 必须仍在,否则前端抢消费后 watcher 永远看不到重置")
	}
	if !seedAutoNeedFirst(reset, pending, true) {
		t.Fatal("即使 hasSeedData=true,pending 也必须触发首次生成")
	}
}
