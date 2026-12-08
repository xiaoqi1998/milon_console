package handler

import (
	"os"
	"path/filepath"
	"testing"
)

// ==================== 进度 + 中断续跑(D7) ====================

func TestSeedProgress_PercentAndEta(t *testing.T) {
	p := seedProgress{Total: 800, Done: 200, ElapsedMs: 600_000}
	p = p.withElapsed(0) // 不改 elapsed,只重算 percent/eta
	if p.Percent != 25 {
		t.Fatalf("percent 应为 25, got %d", p.Percent)
	}
	if p.EtaMs != 1_800_000 {
		t.Fatalf("eta 应为 600s × (800-200)/200 = 1800s, got %d", p.EtaMs)
	}
	// 未开始:percent 0、eta 0(不能除零)
	p = seedProgress{Total: 800, Done: 0, ElapsedMs: 0}
	p = p.withElapsed(0)
	if p.Percent != 0 || p.EtaMs != 0 {
		t.Fatalf("未开始应 percent=0 eta=0, got %d/%d", p.Percent, p.EtaMs)
	}
	// 总数 0:不炸
	p = seedProgress{Total: 0, Done: 0}
	p = p.withElapsed(0)
	if p.Percent != 0 {
		t.Fatalf("总数 0 应 percent=0, got %d", p.Percent)
	}
	// 超出总数:夹到 100
	p = seedProgress{Total: 10, Done: 12}
	p = p.withElapsed(0)
	if p.Percent != 100 {
		t.Fatalf("percent 须夹到 100, got %d", p.Percent)
	}
}

func TestSeedAutoConfig_LastJobRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "seed_auto.json")
	if err := saveSeedAutoConfig(path, seedAutoConfig{
		Enabled: true, Preset: "full",
		LastJob: &seedAutoJob{ID: "123", Preset: "full", GenesisHash: "abc",
			StartedAt: 42, ResumeCount: 2},
	}); err != nil {
		t.Fatal(err)
	}
	got := loadSeedAutoConfig(path)
	if !got.Enabled || got.Preset != "full" || got.LastJob == nil {
		t.Fatalf("读回不符: %+v", got)
	}
	if got.LastJob.ID != "123" || got.LastJob.ResumeCount != 2 || got.LastJob.GenesisHash != "abc" {
		t.Fatalf("lastJob 读回不符: %+v", got.LastJob)
	}
	// 旧文件(无 lastJob)仍可读
	if err := os.WriteFile(path, []byte(`{"enabled":false,"preset":"standard"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	old := loadSeedAutoConfig(path)
	if old.LastJob != nil || old.Preset != "standard" {
		t.Fatalf("旧格式应可读且无 lastJob: %+v", old)
	}
}

func TestSeedShouldResumeAuto(t *testing.T) {
	base := seedAutoConfig{Enabled: true, Preset: "full",
		LastJob: &seedAutoJob{ID: "j1", GenesisHash: "g1", ResumeCount: 0}}
	running := seedJobSnapshot{ID: "j1", Status: "running", FinishedAt: 0}

	if !seedShouldResumeAuto(base, "g1", running, true, false) {
		t.Fatal("快照仍 running 且无结束时间 → 应续跑")
	}
	// 开关关
	off := base
	off.Enabled = false
	if seedShouldResumeAuto(off, "g1", running, true, false) {
		t.Fatal("开关关不应续跑")
	}
	// 创世哈希变了(链重置)→ 走首次生成,不是续跑
	if seedShouldResumeAuto(base, "g2", running, true, false) {
		t.Fatal("创世哈希不同不应续跑")
	}
	// 已有任务在跑
	if seedShouldResumeAuto(base, "g1", running, true, true) {
		t.Fatal("有任务在跑不应续跑")
	}
	// 快照已结束
	done := seedJobSnapshot{ID: "j1", Status: "completed", FinishedAt: 99}
	if seedShouldResumeAuto(base, "g1", done, true, false) {
		t.Fatal("已结束不应续跑")
	}
	// 快照读不到
	if seedShouldResumeAuto(base, "g1", seedJobSnapshot{}, false, false) {
		t.Fatal("快照缺失不应续跑")
	}
	// 超过 5 次
	over := base
	over.LastJob = &seedAutoJob{ID: "j1", GenesisHash: "g1", ResumeCount: seedAutoResumeMax}
	if seedShouldResumeAuto(over, "g1", running, true, false) {
		t.Fatal("续跑次数用尽不应再续")
	}
	// 无 lastJob
	none := seedAutoConfig{Enabled: true, Preset: "full"}
	if seedShouldResumeAuto(none, "g1", running, true, false) {
		t.Fatal("无 lastJob 不应续跑")
	}
}

// 进度与续跑信息须出现在落盘快照里(前端与轮询器都靠它)。
func TestSeedJobSnapshot_CarriesProgress(t *testing.T) {
	snap := seedJobSnapshot{ID: "j1", Status: "running", Progress: &seedProgress{Total: 10, Done: 3}}
	dir := t.TempDir()
	if err := saveSeedJobSnapshotTo(dir, snap); err != nil {
		t.Fatal(err)
	}
	got, ok := loadSeedJobSnapshotFrom(dir, "j1")
	if !ok {
		t.Fatal("快照应可读回")
	}
	if got.Progress == nil || got.Progress.Done != 3 || got.Progress.Total != 10 {
		t.Fatalf("progress 未落盘: %+v", got.Progress)
	}
}
