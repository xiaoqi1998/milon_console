package handler

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
)

// ==================== 账号本按数据集快照 ====================
// 每个 datasetId 一份 data/account_book/<datasetId>.json,含地址/私钥/公钥。
// 任务完成后自动写入;前端按当前数据集下拉联动读取。
// 私钥由 seedPhrase 确定性派生,写盘供控制台复制使用(账号本本就是密钥库)。

func TestAccountSnapshot_SaveAndLoad(t *testing.T) {
	dir := t.TempDir()
	rows := []AccountBookEntry{
		{Name: "admin", Address: "A1", PrivateKey: "k1", PublicKey: "p1", KeyType: "fndsa512", Note: "owner"},
		{Name: "test01", Address: "A2", PrivateKey: "k2", PublicKey: "p2", KeyType: "fndsa512"},
	}
	if err := saveAccountSnapshot(dir, "d51200000000000a", rows); err != nil {
		t.Fatal(err)
	}
	got := loadAccountSnapshot(dir, "d51200000000000a")
	if len(got) != 2 {
		t.Fatalf("应读回 2 条, got %d", len(got))
	}
	if got[0].Name != "admin" || got[0].PrivateKey != "k1" {
		t.Fatalf("字段不符: %+v", got[0])
	}
}

func TestAccountSnapshot_MissingReturnsEmpty(t *testing.T) {
	if got := loadAccountSnapshot(t.TempDir(), "nope"); len(got) != 0 {
		t.Fatalf("缺文件应返回空, got %d", len(got))
	}
}

func TestAccountSnapshot_ListDatasets(t *testing.T) {
	dir := t.TempDir()
	_ = saveAccountSnapshot(dir, "aaa0000000000000", []AccountBookEntry{{Name: "a"}})
	_ = saveAccountSnapshot(dir, "bbb0000000000000", []AccountBookEntry{{Name: "b"}})
	got := listAccountSnapshotIDs(dir)
	if len(got) != 2 {
		t.Fatalf("应列出 2 个数据集, got %v", got)
	}
}

// TestAccountSnapshot_OverwriteIdempotent 同数据集重跑覆盖(不是追加)。
func TestAccountSnapshot_OverwriteIdempotent(t *testing.T) {
	dir := t.TempDir()
	_ = saveAccountSnapshot(dir, "d50000000000000a", []AccountBookEntry{{Name: "a"}, {Name: "b"}})
	_ = saveAccountSnapshot(dir, "d50000000000000a", []AccountBookEntry{{Name: "a"}})
	if got := loadAccountSnapshot(dir, "d50000000000000a"); len(got) != 1 {
		t.Fatalf("重跑应覆盖为 1 条, got %d", len(got))
	}
}

// TestAccountSnapshot_DeleteWithDataset 数据集删除时快照一并清理。
func TestAccountSnapshot_DeleteWithDataset(t *testing.T) {
	dir := t.TempDir()
	_ = saveAccountSnapshot(dir, "d50000000000000a", []AccountBookEntry{{Name: "a"}})
	if err := removeAccountSnapshot(dir, "d50000000000000a"); err != nil {
		t.Fatal(err)
	}
	if got := loadAccountSnapshot(dir, "d50000000000000a"); len(got) != 0 {
		t.Fatalf("删除后应为空, got %d", len(got))
	}
}

// TestAccountSnapshot_FromPlanAccounts 由计划账户构造快照条目(含私钥)。
func TestAccountSnapshot_FromPlanAccounts(t *testing.T) {
	accts := map[string]*SeedPlanAccount{
		"admin": {Name: "admin", Role: "admin", Curve: "fndsa512",
			Address: "A1", PrivateKey: "k1", PublicKey: "p1"},
		"test01": {Name: "test01", Role: "user", Curve: "fndsa512",
			Address: "A2", PrivateKey: "k2", PublicKey: "p2"},
	}
	rows := accountSnapshotFromPlan(accts)
	if len(rows) != 2 {
		t.Fatalf("应 2 条, got %d", len(rows))
	}
	// admin 应排在前
	if rows[0].Name != "admin" {
		t.Fatalf("admin 应排首位, got %s", rows[0].Name)
	}
	for _, r := range rows {
		if r.Address == "" || r.PrivateKey == "" || r.PublicKey == "" {
			t.Fatalf("条目须含地址/私钥/公钥: %+v", r)
		}
	}
}

var _ = os.Stat
var _ = filepath.Join

// TestAccountSnapshot_NoStoreHeader 快照接口必须带 Cache-Control: no-store——
// 2026-12-10 实锤:浏览器缓存陈旧空响应后,前端拿 sha256 种子摘要冒充私钥展示,
// 用户复制去钱包导入必然错位。私钥类响应绝不许进 HTTP 缓存。
func TestAccountSnapshot_NoStoreHeader(t *testing.T) {
	dir := t.TempDir()
	old := seedAccountBookDir
	seedAccountBookDir = dir
	defer func() { seedAccountBookDir = old }()
	if err := saveAccountSnapshot(dir, "d5cafe0000000001", []AccountBookEntry{{Name: "admin", PrivateKey: "k"}}); err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/tool/seed/account-snapshot?datasetId=d5cafe0000000001", nil)
	(&SeedJobHandler{}).SeedAccountSnapshot(c)
	if w.Code != 200 {
		t.Fatalf("code=%d", w.Code)
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control=%q, want no-store", got)
	}
}
