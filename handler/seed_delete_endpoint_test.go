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

func newTestSeedHandler(t *testing.T, statePath string) (*SeedJobHandler, *gin.Engine) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	h := &SeedJobHandler{statePath: statePath, jobs: map[string]*seedJob{}}
	r := gin.New()
	r.DELETE("/dataset/:id", h.SeedDeleteDataset)
	r.DELETE("/dataset/:id/stage/:stage", h.SeedResetStage)
	return h, r
}

func writeStateFile(t *testing.T, path string, data map[string]map[string]any) {
	t.Helper()
	raw, _ := json.MarshalIndent(data, "", " ")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSeedDeleteDataset_OnlyTargetPrefix(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "seed_state.json")
	writeStateFile(t, p, map[string]map[string]any{
		"aaa:actions": {"tok.create:ST01": map[string]any{"status": "ok"}},
		"bbb:actions": {"tok.create:ST02": map[string]any{"status": "ok"}},
	})
	_, r := newTestSeedHandler(t, p)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/dataset/aaa", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}

	st := LoadSeedState(p)
	if len(st.Data()["aaa:actions"]) != 0 {
		t.Fatal("目标前缀应已清空")
	}
	if len(st.Data()["bbb:actions"]) != 1 {
		t.Fatal("其他前缀不得受影响")
	}
}

func TestSeedResetStage_OnlyTargetStage(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "seed_state.json")
	writeStateFile(t, p, map[string]map[string]any{
		"aaa:actions": {
			"tok.create:ST01": map[string]any{"status": "ok"},
			"tok.mint:ST01":   map[string]any{"status": "ok"},
		},
	})
	_, r := newTestSeedHandler(t, p)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodDelete,
		"/dataset/aaa/stage/tok.create:ST01", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}

	st := LoadSeedState(p)
	stages := st.Data()["aaa:actions"]
	if _, ok := stages["tok.create:ST01"]; ok {
		t.Fatal("目标 stage 应已删除")
	}
	if _, ok := stages["tok.mint:ST01"]; !ok {
		t.Fatal("其他 stage 不得受影响")
	}
}

func TestSeedDeleteDataset_NotFound(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "seed_state.json")
	writeStateFile(t, p, map[string]map[string]any{"aaa:actions": {}})
	_, r := newTestSeedHandler(t, p)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/dataset/zzz", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("不存在应 404, got %d", w.Code)
	}
}

func TestSeedResetStage_UnknownStage(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "seed_state.json")
	writeStateFile(t, p, map[string]map[string]any{"aaa:actions": {}})
	_, r := newTestSeedHandler(t, p)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/dataset/aaa/stage/nope", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("未知 stage 应 404, got %d", w.Code)
	}
}
