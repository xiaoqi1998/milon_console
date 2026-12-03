package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
)

func newDatasetHandlerAt(t *testing.T, statePath string) *SeedJobHandler {
	t.Helper()
	return &SeedJobHandler{statePath: statePath, jobs: map[string]*seedJob{}}
}

func seedDatasetGet(t *testing.T, h *SeedJobHandler, query string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/dataset", h.SeedDataset)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/dataset"+query, nil))
	var raw map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &raw)
	return w, raw
}

func writeDatasetState(t *testing.T, path string, data map[string]map[string]any) {
	t.Helper()
	raw, _ := json.MarshalIndent(data, "", " ")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestSeedDataset_FilterByDatasetID 支持 ?datasetId= 只返回指定数据集。
// 前端不应硬取 datasets[0]——多数据集并存时字典序第一个不是"当前正在用的"。
func TestSeedDataset_FilterByDatasetID(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "seed_state.json")
	writeDatasetState(t, p, map[string]map[string]any{
		"aaa:actions": {"tok.create:ST01": map[string]any{"symbol": "ST01", "address": "A1"}},
		"bbb:actions": {"tok.create:ST02": map[string]any{"symbol": "ST02", "address": "A2"}},
	})
	h := newDatasetHandlerAt(t, p)

	w, raw := seedDatasetGet(t, h, "?datasetId=bbb")
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	data, _ := raw["data"].(map[string]any)
	ds, _ := data["datasets"].([]any)
	if len(ds) != 1 {
		t.Fatalf("过滤后应只剩 1 个, got %d: %s", len(ds), w.Body.String())
	}
	m, _ := ds[0].(map[string]any)
	if m["datasetId"] != "bbb" {
		t.Fatalf("datasetId=%v, want bbb", m["datasetId"])
	}
	toks, _ := m["entities"].(map[string]any)["tokens"].([]any)
	if len(toks) != 1 {
		t.Fatalf("tokens=%d", len(toks))
	}
	tok, _ := toks[0].(map[string]any)
	if tok["symbol"] != "ST02" {
		t.Fatalf("symbol=%v, want ST02", tok["symbol"])
	}
}

// TestSeedDataset_FilterUnknownReturnsEmpty 未知 datasetId 返回空列表(不是 404)。
func TestSeedDataset_FilterUnknownReturnsEmpty(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "seed_state.json")
	writeDatasetState(t, p, map[string]map[string]any{
		"aaa:actions": {"tok.create:ST01": map[string]any{"symbol": "ST01"}},
	})
	h := newDatasetHandlerAt(t, p)

	w, raw := seedDatasetGet(t, h, "?datasetId=zzz")
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d", w.Code)
	}
	data, _ := raw["data"].(map[string]any)
	ds, _ := data["datasets"].([]any)
	if len(ds) != 0 {
		t.Fatalf("未知 id 应返回空, got %d", len(ds))
	}
}

// TestSeedDataset_NoFilterReturnsAll 不传 datasetId 时行为不变(全量)。
func TestSeedDataset_NoFilterReturnsAll(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "seed_state.json")
	writeDatasetState(t, p, map[string]map[string]any{
		"aaa:actions": {"tok.create:ST01": map[string]any{"symbol": "ST01"}},
		"bbb:actions": {"tok.create:ST02": map[string]any{"symbol": "ST02"}},
	})
	h := newDatasetHandlerAt(t, p)

	w, raw := seedDatasetGet(t, h, "")
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d", w.Code)
	}
	data, _ := raw["data"].(map[string]any)
	ds, _ := data["datasets"].([]any)
	if len(ds) != 2 {
		t.Fatalf("应返回全部 2 个, got %d", len(ds))
	}
}
