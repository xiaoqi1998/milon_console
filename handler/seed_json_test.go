package handler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// attribute 约定用 & 连接键值对(见 seedAttr),序列化不得做 HTML 转义(& → \u0026),
// 否则落盘的测试数据与 API 原文里出现 \u0026,破坏可 grep 性与展示。
const seedAttrSample = "scenario=transferable&multi-holder=true"

func TestSeedMarshalIndentNoHTMLEscape(t *testing.T) {
	raw, err := seedMarshalIndent(map[string]string{"attribute": seedAttrSample})
	if err != nil {
		t.Fatalf("seedMarshalIndent: %v", err)
	}
	s := string(raw)
	if strings.Contains(s, `u0026`) || strings.Contains(s, `u003c`) || strings.Contains(s, `u003e`) {
		t.Fatalf("序列化仍发生 HTML 转义:\n%s", s)
	}
	if !strings.Contains(s, seedAttrSample) {
		t.Fatalf("attribute 字面量丢失,期望包含 %q,got:\n%s", seedAttrSample, s)
	}
	// 与原 MarshalIndent(v, "", " ") 缩进格式保持一致(单空格每层),避免落盘文件格式漂移。
	if !strings.Contains(s, "{\n \"attribute\":") {
		t.Fatalf("缩进格式异常,期望两空格缩进:\n%s", s)
	}
}

// 端到端:任务快照落盘后,文件字节里 attribute 必须保持字面 &。
func TestSeedJobSnapshotAttributeNotEscaped(t *testing.T) {
	dir := t.TempDir()
	snap := seedJobSnapshot{ID: "job-attr-test"}
	snap.Logs = append(snap.Logs, "attribute="+seedAttrSample)
	if err := saveSeedJobSnapshotTo(dir, snap); err != nil {
		t.Fatalf("saveSeedJobSnapshotTo: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "job-attr-test.json"))
	if err != nil {
		t.Fatalf("read snapshot: %v", err)
	}
	if strings.Contains(string(raw), `u0026`) {
		t.Fatalf("落盘快照仍含 HTML 转义:\n%s", raw)
	}
	if !strings.Contains(string(raw), seedAttrSample) {
		t.Fatalf("落盘快照 attribute 字面量丢失:\n%s", raw)
	}
}

// 端到端:账号本落盘同样不得转义(Note 可承载 attribute 约定串)。
func TestAccountSnapshotNotEscaped(t *testing.T) {
	dir := t.TempDir()
	rows := []AccountBookEntry{{Name: "admin", Address: "A1", Note: "attr=" + seedAttrSample}}
	if err := saveAccountSnapshot(dir, "deadbeefcafe0123", rows); err != nil {
		t.Fatalf("saveAccountSnapshot: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "deadbeefcafe0123.json"))
	if err != nil {
		t.Fatalf("read account snapshot: %v", err)
	}
	if strings.Contains(string(raw), `u0026`) {
		t.Fatalf("账号本落盘仍含 HTML 转义:\n%s", raw)
	}
	if !strings.Contains(string(raw), seedAttrSample) {
		t.Fatalf("账号本落盘 attribute 字面量丢失:\n%s", raw)
	}
}
