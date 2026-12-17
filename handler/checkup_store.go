package handler

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ==================== 体检中心:落盘存储 ====================
// 目录布局(data/checkup):
//   index.json            运行摘要索引(列表/趋势用)
//   runs/<runId>.json     单次体检全量结果
//   snapshots/<runId>.json L4 真相快照
//   cases/*.json          L5 断言用例
//   schedule.json         定时配置
// 所有写盘走 .tmp + rename 原子替换。

// checkupDir 可用测试注入临时目录。
var checkupDir = "data/checkup"

func checkupRunsDir(dir string) string      { return filepath.Join(dir, "runs") }
func checkupSnapshotsDir(dir string) string { return filepath.Join(dir, "snapshots") }
func checkupIndexPath(dir string) string    { return filepath.Join(dir, "index.json") }
func checkupCasesDir(dir string) string     { return filepath.Join(dir, "cases") }
func checkupSchedulePath(dir string) string { return filepath.Join(dir, "schedule.json") }

// checkupRunPath 校验 id 后再拼路径,非法 id 返回空串。
func checkupRunPath(dir, id string) string {
	if !checkupValidRunID(id) {
		return ""
	}
	return filepath.Join(checkupRunsDir(dir), id+".json")
}

// checkupWriteJSONAtomic 原子写 JSON(无 HTML 转义,与播种器一致)。
func checkupWriteJSONAtomic(path string, v any) error {
	raw, err := seedMarshalIndent(v)
	if err != nil {
		return err
	}
	return checkupWriteFileAtomic(path, raw, 0o644)
}

func checkupWriteFileAtomic(path string, raw []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, perm); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// loadCheckupIndex 读 index.json;缺失或损坏返回空(不 panic、不报错)。
func loadCheckupIndex(dir string) []CheckupIndexEntry {
	raw, err := os.ReadFile(checkupIndexPath(dir))
	if err != nil || len(raw) == 0 {
		return nil
	}
	var entries []CheckupIndexEntry
	if json.Unmarshal(raw, &entries) != nil {
		return nil
	}
	checkupSortIndexEntries(entries)
	return entries
}

func checkupSortIndexEntries(entries []CheckupIndexEntry) {
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].StartedAt != entries[j].StartedAt {
			return entries[i].StartedAt > entries[j].StartedAt
		}
		return entries[i].ID > entries[j].ID
	})
}

func saveCheckupIndex(dir string, entries []CheckupIndexEntry) error {
	if entries == nil {
		entries = []CheckupIndexEntry{}
	}
	checkupSortIndexEntries(entries)
	return checkupWriteJSONAtomic(checkupIndexPath(dir), entries)
}

// saveCheckupRun 全量写 runs/<id>.json 并更新 index.json(同 id 覆盖)。
func saveCheckupRun(dir string, run *CheckupRun) error {
	if run == nil || !checkupValidRunID(run.ID) {
		return os.ErrInvalid
	}
	if err := checkupWriteJSONAtomic(checkupRunPath(dir, run.ID), run); err != nil {
		return err
	}
	entries := loadCheckupIndex(dir)
	out := make([]CheckupIndexEntry, 0, len(entries)+1)
	replaced := false
	for _, e := range entries {
		if e.ID == run.ID {
			out = append(out, checkupRunToIndexEntry(run))
			replaced = true
			continue
		}
		out = append(out, e)
	}
	if !replaced {
		out = append(out, checkupRunToIndexEntry(run))
	}
	return saveCheckupIndex(dir, out)
}

// loadCheckupRun 读单次全量结果;缺失或损坏返回 false。
func loadCheckupRun(dir, id string) (*CheckupRun, bool) {
	path := checkupRunPath(dir, id)
	if path == "" {
		return nil, false
	}
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return nil, false
	}
	var run CheckupRun
	if json.Unmarshal(raw, &run) != nil {
		return nil, false
	}
	return &run, true
}

// listCheckupRuns 按 StartedAt 倒序返回摘要;limit<=0 返回全部。
func listCheckupRuns(dir string, limit int) []CheckupIndexEntry {
	entries := loadCheckupIndex(dir)
	if entries == nil {
		return []CheckupIndexEntry{}
	}
	if limit > 0 && len(entries) > limit {
		entries = entries[:limit]
	}
	return entries
}

// pruneCheckupRuns 清理 cutoffMs 之前的 runs 与 snapshots(严格小于才删,
// 等于 cutoff 的保留),并同步裁剪 index.json。返回删除的文件总数。
func pruneCheckupRuns(dir string, cutoffMs int64) int {
	n := 0
	// 1) runs
	if ents, err := os.ReadDir(checkupRunsDir(dir)); err == nil {
		for _, e := range ents {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
				continue
			}
			path := filepath.Join(checkupRunsDir(dir), e.Name())
			raw, rerr := os.ReadFile(path)
			if rerr != nil {
				continue
			}
			var head struct {
				StartedAt int64 `json:"startedAt"`
			}
			if json.Unmarshal(raw, &head) != nil {
				continue
			}
			if head.StartedAt < cutoffMs {
				if os.Remove(path) == nil {
					n++
				}
			}
		}
	}
	// 2) snapshots
	if ents, err := os.ReadDir(checkupSnapshotsDir(dir)); err == nil {
		for _, e := range ents {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
				continue
			}
			path := filepath.Join(checkupSnapshotsDir(dir), e.Name())
			raw, rerr := os.ReadFile(path)
			if rerr != nil {
				continue
			}
			var head struct {
				StartedAt int64 `json:"startedAt"`
			}
			startedAt := int64(0)
			if json.Unmarshal(raw, &head) == nil {
				startedAt = head.StartedAt
			}
			if startedAt == 0 {
				if info, serr := e.Info(); serr == nil {
					startedAt = info.ModTime().UnixMilli()
				}
			}
			if startedAt < cutoffMs {
				if os.Remove(path) == nil {
					n++
				}
			}
		}
	}
	// 3) 裁剪 index:条目 < cutoff 或 run 文件已不存在 → 丢弃
	entries := loadCheckupIndex(dir)
	if len(entries) > 0 {
		kept := make([]CheckupIndexEntry, 0, len(entries))
		for _, e := range entries {
			if e.StartedAt < cutoffMs {
				continue
			}
			if path := checkupRunPath(dir, e.ID); path != "" {
				if _, err := os.Stat(path); err != nil {
					continue
				}
			}
			kept = append(kept, e)
		}
		if len(kept) != len(entries) {
			_ = saveCheckupIndex(dir, kept)
		}
	}
	return n
}
