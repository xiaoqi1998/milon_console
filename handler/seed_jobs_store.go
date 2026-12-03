package handler

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ==================== 播种器:job 落盘 ====================
// 任务快照写 data/seed_jobs/<jobId>.json,进程重启后仍可查。
// 内存 map 仍是运行时权威源;磁盘只用于「重启后回看」与「执行记录页」。

const seedJobRetention = 7 * 24 * time.Hour

func seedJobDir() string { return filepath.Join("data", "seed_jobs") }

func seedJobFile(dir, jobID string) string {
	return filepath.Join(dir, jobID+".json")
}

func saveSeedJobSnapshotTo(dir string, snap seedJobSnapshot) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(snap, "", " ")
	if err != nil {
		return err
	}
	dst := seedJobFile(dir, snap.ID)
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

func saveSeedJobSnapshot(snap seedJobSnapshot) error {
	return saveSeedJobSnapshotTo(seedJobDir(), snap)
}

func loadSeedJobSnapshotFrom(dir, jobID string) (seedJobSnapshot, bool) {
	var snap seedJobSnapshot
	raw, err := os.ReadFile(seedJobFile(dir, jobID))
	if err != nil || len(raw) == 0 {
		return snap, false
	}
	if json.Unmarshal(raw, &snap) != nil {
		return snap, false
	}
	return snap, true
}

func loadSeedJobSnapshot(jobID string) (seedJobSnapshot, bool) {
	return loadSeedJobSnapshotFrom(seedJobDir(), jobID)
}

func listSeedJobSnapshotsFrom(dir string, limit int) []seedJobSnapshot {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := []seedJobSnapshot{}
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(e.Name(), ".json")
		if snap, ok := loadSeedJobSnapshotFrom(dir, id); ok {
			out = append(out, snap)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StartedAt > out[j].StartedAt })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func listSeedJobSnapshots(limit int) []seedJobSnapshot {
	return listSeedJobSnapshotsFrom(seedJobDir(), limit)
}

// pruneSeedJobsIn 删除 finishedAt 早于 maxAge 的记录;运行中(FinishedAt=0)不删。
func pruneSeedJobsIn(dir string, maxAge time.Duration) int {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	cutoff := time.Now().Add(-maxAge).UnixMilli()
	n := 0
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(e.Name(), ".json")
		snap, ok := loadSeedJobSnapshotFrom(dir, id)
		if !ok || snap.FinishedAt == 0 {
			continue
		}
		if snap.FinishedAt < cutoff {
			if os.Remove(seedJobFile(dir, id)) == nil {
				n++
			}
		}
	}
	return n
}

func pruneSeedJobs(maxAge time.Duration) int {
	return pruneSeedJobsIn(seedJobDir(), maxAge)
}
