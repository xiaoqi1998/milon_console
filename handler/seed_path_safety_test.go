package handler

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// P0-1 审查修复批:D12/D13/D14 —— 路径穿越与密钥文件权限。

// ---------- D12:datasetId 校验(16 hex),堵任意读原语 ----------

func TestSeedValidDatasetID(t *testing.T) {
	if !seedValidDatasetID("0123456789abcdef") {
		t.Fatalf("16 hex 应通过")
	}
	for _, bad := range []string{"", "../evil", `..\evil`, "0123456789abcdeG", "short", "0123456789abcdef0", "a/b/c"} {
		if seedValidDatasetID(bad) {
			t.Errorf("seedValidDatasetID(%q) 应拒绝", bad)
		}
	}
}

// TestAccountSnapshotPathTraversal datasetId 未清洗直接拼路径曾是可达的
// 任意读原语(?datasetId=../account_book/xxx);非法 id 一律短路。
func TestAccountSnapshotPathTraversal(t *testing.T) {
	dir := t.TempDir()
	if err := saveAccountSnapshot(dir, "../evil", []AccountBookEntry{{Name: "x"}}); err == nil {
		t.Fatalf("非法 datasetId 保存应报错")
	}
	if rows := loadAccountSnapshot(dir, "../evil"); rows != nil {
		t.Fatalf("非法 datasetId 读取应返回 nil")
	}
	// 合法 id 正常存取
	id := "fedcba9876543210"
	if err := saveAccountSnapshot(dir, id, []AccountBookEntry{{Name: "ok"}}); err != nil {
		t.Fatal(err)
	}
	if rows := loadAccountSnapshot(dir, id); len(rows) != 1 || rows[0].Name != "ok" {
		t.Fatalf("合法 id 存取被误伤: %v", rows)
	}
	// 穿越目标文件没有被写到上级目录
	if _, err := os.Stat(filepath.Dir(dir) + string(os.PathSeparator) + "evil.json"); err == nil {
		t.Fatalf("穿越文件被创建在了目录外")
	}
}

// ---------- D13:密钥文件权限 0600 ----------

// TestSeedSecretFilesPerm0600 seed_state.json(含 PQ 明文私钥)与账号本
// (全部派生私钥)落盘权限收紧 0600。Windows 的权限位不生效,只在非
// Windows 断言(部署环境是 Linux docker)。
func TestSeedSecretFilesPerm0600(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 文件权限位不生效,部署环境为 Linux")
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "seed_state.json")
	st := &SeedState{data: map[string]map[string]any{"m:s": {"k": "v"}}, path: p}
	if err := st.Save(); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(p); err != nil {
		t.Fatal(err)
	} else if fi.Mode().Perm() != 0o600 {
		t.Fatalf("seed_state.json 权限 %v, want 0600", fi.Mode().Perm())
	}

	abDir := filepath.Join(dir, "account_book")
	if err := saveAccountSnapshot(abDir, "0123456789abcdef", []AccountBookEntry{{Name: "x"}}); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(accountSnapshotPath(abDir, "0123456789abcdef")); err != nil {
		t.Fatal(err)
	} else if fi.Mode().Perm() != 0o600 {
		t.Fatalf("账号本快照权限 %v, want 0600", fi.Mode().Perm())
	}
}

// ---------- D14:jobID 校验(纯数字),堵 Windows 反斜杠穿越 ----------

func TestSeedValidJobID(t *testing.T) {
	if !seedValidJobID("1733827200123456789") {
		t.Fatalf("纯数字应通过")
	}
	for _, bad := range []string{"", `..\evil`, "../x", "j1", "123abc"} {
		if seedValidJobID(bad) {
			t.Errorf("seedValidJobID(%q) 应拒绝", bad)
		}
	}
}
