package handler

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSeedJobsStore_RoundTrip(t *testing.T) {
	dir := t.TempDir()
	snap := seedJobSnapshot{ID: "123", Status: "completed", StartedAt: 1000, FinishedAt: 2000}
	if err := saveSeedJobSnapshotTo(dir, snap); err != nil {
		t.Fatal(err)
	}
	got, ok := loadSeedJobSnapshotFrom(dir, "123")
	if !ok {
		t.Fatal("读回失败")
	}
	if got.Status != "completed" || got.FinishedAt != 2000 {
		t.Fatalf("字段不符: %+v", got)
	}
}

func TestSeedJobsStore_ListSorted(t *testing.T) {
	dir := t.TempDir()
	for _, id := range []string{"a", "b", "c"} {
		_ = saveSeedJobSnapshotTo(dir, seedJobSnapshot{ID: id, StartedAt: int64(id[0])})
	}
	list := listSeedJobSnapshotsFrom(dir, 2)
	if len(list) != 2 {
		t.Fatalf("limit 未生效: %d", len(list))
	}
	if list[0].ID != "c" {
		t.Fatalf("须按 StartedAt 降序, got %s", list[0].ID)
	}
}

func TestSeedJobsStore_Prune(t *testing.T) {
	dir := t.TempDir()
	old := seedJobSnapshot{ID: "old", FinishedAt: time.Now().Add(-8 * 24 * time.Hour).UnixMilli()}
	fresh := seedJobSnapshot{ID: "new", FinishedAt: time.Now().UnixMilli()}
	_ = saveSeedJobSnapshotTo(dir, old)
	_ = saveSeedJobSnapshotTo(dir, fresh)
	if n := pruneSeedJobsIn(dir, 7*24*time.Hour); n != 1 {
		t.Fatalf("应删 1 条, got %d", n)
	}
	if _, err := os.Stat(filepath.Join(dir, "new.json")); err != nil {
		t.Fatal("新记录不得被删")
	}
	if _, err := os.Stat(filepath.Join(dir, "old.json")); !os.IsNotExist(err) {
		t.Fatal("旧记录应已删除")
	}
}

// TestSeedJobsStore_PruneKeepsRunning 运行中(FinishedAt=0)的记录不得被清理。
func TestSeedJobsStore_PruneKeepsRunning(t *testing.T) {
	dir := t.TempDir()
	_ = saveSeedJobSnapshotTo(dir, seedJobSnapshot{ID: "running", Status: "running", StartedAt: 1})
	if n := pruneSeedJobsIn(dir, time.Nanosecond); n != 0 {
		t.Fatalf("运行中记录不得被删, deleted=%d", n)
	}
	if _, ok := loadSeedJobSnapshotFrom(dir, "running"); !ok {
		t.Fatal("运行中记录应仍在")
	}
}

// TestSeedJobsStore_MissingDir 目录不存在时列表为空且不报错。
func TestSeedJobsStore_MissingDir(t *testing.T) {
	if list := listSeedJobSnapshotsFrom(filepath.Join(t.TempDir(), "nope"), 10); len(list) != 0 {
		t.Fatalf("缺目录应返回空, got %d", len(list))
	}
}
