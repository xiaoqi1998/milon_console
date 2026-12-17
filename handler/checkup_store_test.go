package handler

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCheckupSummarize(t *testing.T) {
	layers := []CheckupLayer{
		{Layer: "L0", Title: "环境", Items: []CheckupItem{
			{ID: "L0.a", Layer: "L0", Status: CheckupStatusPass},
			{ID: "L0.b", Layer: "L0", Status: CheckupStatusWarn},
		}},
		{Layer: "L2", Title: "对账", Items: []CheckupItem{
			{ID: "L2.a", Layer: "L2", Status: CheckupStatusFail, Category: CheckupCatDirty},
			{ID: "L2.b", Layer: "L2", Status: CheckupStatusSkip},
			// blind 项状态虽是 warn,但只计入 Blind,不应再计入 Warn
			{ID: "L2.c", Layer: "L2", Status: CheckupStatusWarn, Category: CheckupCatBlind},
		}},
	}
	s := summarizeCheckup(layers)
	if s.Total != 5 || s.Pass != 1 || s.Warn != 1 || s.Fail != 1 || s.Skip != 1 || s.Blind != 1 {
		t.Fatalf("summary = %+v, want total=5 pass=1 warn=1 fail=1 skip=1 blind=1", s)
	}
	if s.Pass+s.Warn+s.Fail+s.Skip+s.Blind != s.Total {
		t.Fatalf("partition broken: %+v", s)
	}
	l0 := s.ByLayer["L0"]
	if l0.Pass != 1 || l0.Warn != 1 {
		t.Errorf("byLayer L0 = %+v", l0)
	}
	l2 := s.ByLayer["L2"]
	if l2.Fail != 1 || l2.Skip != 1 || l2.Blind != 1 || l2.Warn != 0 {
		t.Errorf("byLayer L2 = %+v", l2)
	}
}

func TestCheckupStoreRoundTripAndIndex(t *testing.T) {
	dir := t.TempDir()
	r1 := &CheckupRun{ID: "20261217-100000-aaaa", Mode: CheckupModeReadonly, Trigger: "manual",
		Status: CheckupRunDone, StartedAt: 1000, Summary: CheckupSummary{Total: 2, Pass: 2}}
	r2 := &CheckupRun{ID: "20261217-110000-bbbb", Mode: CheckupModeReadonly, Trigger: "schedule",
		Status: CheckupRunDone, StartedAt: 2000, Summary: CheckupSummary{Total: 3, Fail: 1}}
	if err := saveCheckupRun(dir, r1); err != nil {
		t.Fatal(err)
	}
	if err := saveCheckupRun(dir, r2); err != nil {
		t.Fatal(err)
	}
	got, ok := loadCheckupRun(dir, r2.ID)
	if !ok || got.Summary.Fail != 1 || got.Mode != CheckupModeReadonly {
		t.Fatalf("loadCheckupRun = %+v ok=%v", got, ok)
	}
	runs := listCheckupRuns(dir, 10)
	if len(runs) != 2 || runs[0].ID != r2.ID || runs[1].ID != r1.ID {
		t.Fatalf("list order = %+v", runs)
	}
	if one := listCheckupRuns(dir, 1); len(one) != 1 || one[0].ID != r2.ID {
		t.Fatalf("limit 1 = %+v", one)
	}
	// 同 id 覆盖不产生重复条目
	r2.Summary.Fail = 5
	if err := saveCheckupRun(dir, r2); err != nil {
		t.Fatal(err)
	}
	runs = listCheckupRuns(dir, 10)
	if len(runs) != 2 || runs[0].Summary.Fail != 5 {
		t.Fatalf("overwrite index = %+v", runs)
	}
	// 路径穿越 id 被拒绝
	if _, ok := loadCheckupRun(dir, "../evil"); ok {
		t.Fatal("traversal id must not load")
	}
	if err := saveCheckupRun(dir, &CheckupRun{ID: "../evil"}); err == nil {
		t.Fatal("save invalid id should fail")
	}
}

func TestCheckupPruneRunsBoundary(t *testing.T) {
	dir := t.TempDir()
	cutoff := int64(1_000_000)
	mk := func(id string, startedAt int64) *CheckupRun {
		r := &CheckupRun{ID: id, Status: CheckupRunDone, StartedAt: startedAt}
		if err := saveCheckupRun(dir, r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	mk("old", cutoff-1)
	mk("exact", cutoff) // 等于 cutoff 必须保留
	mk("new", cutoff+1)
	// 快照:一个旧一个在边界
	snap := func(name string, startedAt int64) {
		p := filepath.Join(checkupSnapshotsDir(dir), name+".json")
		raw := []byte(`{"runId":"` + name + `","startedAt":` + itoa64(startedAt) + `}`)
		if err := os.MkdirAll(checkupSnapshotsDir(dir), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	snap("snap-old", cutoff-5)
	snap("snap-exact", cutoff)

	n := pruneCheckupRuns(dir, cutoff)
	if n != 2 { // old run + snap-old
		t.Fatalf("pruned = %d, want 2", n)
	}
	if _, ok := loadCheckupRun(dir, "old"); ok {
		t.Error("old run should be removed")
	}
	if _, ok := loadCheckupRun(dir, "exact"); !ok {
		t.Error("exact-cutoff run must be kept")
	}
	if _, ok := loadCheckupRun(dir, "new"); !ok {
		t.Error("new run must be kept")
	}
	if _, err := os.Stat(filepath.Join(checkupSnapshotsDir(dir), "snap-exact.json")); err != nil {
		t.Error("exact-cutoff snapshot must be kept")
	}
	runs := listCheckupRuns(dir, 0)
	if len(runs) != 2 || runs[0].ID != "new" || runs[1].ID != "exact" {
		t.Fatalf("index after prune = %+v", runs)
	}
}

func TestCheckupStoreCorruptJSON(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(checkupRunsDir(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(checkupIndexPath(dir), []byte("{not json"), 0o644)
	_ = os.WriteFile(filepath.Join(checkupRunsDir(dir), "bad.json"), []byte("garbage"), 0o644)
	if got := listCheckupRuns(dir, 10); len(got) != 0 {
		t.Errorf("corrupt index should list empty, got %v", got)
	}
	if _, ok := loadCheckupRun(dir, "bad"); ok {
		t.Error("corrupt run should not load")
	}
	if _, ok := loadCheckupRun(dir, "missing"); ok {
		t.Error("missing run should not load")
	}
	if n := pruneCheckupRuns(dir, 1); n != 0 {
		t.Errorf("prune on corrupt dir = %d, want 0", n)
	}
}

func TestCheckupValidRunID(t *testing.T) {
	for _, id := range []string{"20261217-100000-ab12", "abc_DEF-1"} {
		if !checkupValidRunID(id) {
			t.Errorf("%q should be valid", id)
		}
	}
	for _, id := range []string{"", "../x", "a/b", `a\b`, "a b"} {
		if checkupValidRunID(id) {
			t.Errorf("%q should be invalid", id)
		}
	}
}

// itoa64 测试小工具(避免为拼 JSON 引 strconv 到生产代码)。
func itoa64(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
