package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func setupCheckupAPITest(t *testing.T, def checkupLayerDef) (*gin.Engine, *CheckupHandler) {
	t.Helper()
	oldDir := checkupDir
	checkupDir = t.TempDir()
	t.Cleanup(func() { checkupDir = oldDir })
	gin.SetMode(gin.TestMode)
	registerCheckupLayer(def)
	t.Cleanup(func() { unregisterCheckupLayer(def.Layer) })
	h := NewCheckupHandler(nil)
	r := gin.New()
	api := r.Group("/api")
	RegisterCheckupRoutes(api, h)
	return r, h
}

func doCheckupJSON(t *testing.T, r *gin.Engine, method, path, body string) (int, map[string]any) {
	t.Helper()
	var req *http.Request
	if body != "" {
		req = httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
	} else {
		req = httptest.NewRequest(method, path, nil)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func checkupRespData(t *testing.T, out map[string]any) map[string]any {
	t.Helper()
	d, _ := out["data"].(map[string]any)
	if d == nil {
		t.Fatalf("response has no data object: %v", out)
	}
	return d
}

func waitCheckupStatus(t *testing.T, r *gin.Engine, id string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		code, out := doCheckupJSON(t, r, "GET", "/api/checkup/status/"+id, "")
		if code == 200 {
			data := checkupRespData(t, out)
			if data["status"] == CheckupRunDone || data["status"] == CheckupRunInterrupted {
				return data
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("checkup run %s did not finish in time", id)
	return nil
}

func TestCheckupRunAPI(t *testing.T) {
	def := checkupLayerDef{Layer: "LX", Title: "测试层", Fn: func(cc *checkupCtx) []CheckupItem {
		return []CheckupItem{
			{ID: "LX.a", Layer: "LX", Status: CheckupStatusPass},
			{ID: "LX.b", Layer: "LX", Status: CheckupStatusFail, Category: CheckupCatDirty},
		}
	}}
	r, _ := setupCheckupAPITest(t, def)

	// mode=bogus 必须落为只读
	code, out := doCheckupJSON(t, r, "POST", "/api/checkup/run", `{"layers":["LX"],"mode":"bogus"}`)
	if code != 200 {
		t.Fatalf("POST run code=%d out=%v", code, out)
	}
	data := checkupRespData(t, out)
	runID, _ := data["runId"].(string)
	if runID == "" {
		t.Fatalf("no runId: %v", out)
	}
	run := waitCheckupStatus(t, r, runID)
	if run["mode"] != CheckupModeReadonly {
		t.Errorf("mode = %v, want readonly", run["mode"])
	}
	sum, _ := run["summary"].(map[string]any)
	// T13 起运行结束钩子会并入 L4 覆盖漂移(skip), T16 起 L3 写模式项只读时 skip
	if sum["fail"] != float64(1) || sum["pass"] != float64(1) {
		t.Errorf("summary = %v", sum)
	}
	layers, _ := run["layersData"].([]any)
	if len(layers) != 1 && len(layers) != 2 {
		t.Errorf("layersData = %v", run["layersData"])
	}

	// latest / runs / run/:id
	code, out = doCheckupJSON(t, r, "GET", "/api/checkup/latest", "")
	if code != 200 {
		t.Fatalf("latest code=%d", code)
	}
	latestRun, _ := checkupRespData(t, out)["run"].(map[string]any)
	if latestRun == nil || latestRun["id"] != runID {
		t.Errorf("latest = %v", latestRun)
	}
	_, out = doCheckupJSON(t, r, "GET", "/api/checkup/runs", "")
	if checkupRespData(t, out)["count"] != float64(1) {
		t.Errorf("runs = %v", out)
	}
	if code, _ := doCheckupJSON(t, r, "GET", "/api/checkup/run/"+runID, ""); code != 200 {
		t.Errorf("run/:id code=%d", code)
	}
	if code, _ := doCheckupJSON(t, r, "GET", "/api/checkup/status/not-exist-id", ""); code != 404 {
		t.Errorf("missing status code=%d, want 404", code)
	}

	// 删除 before 缺失 → 400;带 before 删光
	if code, _ := doCheckupJSON(t, r, "DELETE", "/api/checkup/runs", ""); code != 400 {
		t.Errorf("delete without before code=%d, want 400", code)
	}
	code, out = doCheckupJSON(t, r, "DELETE", "/api/checkup/runs?before=9999999999999", "")
	if code != 200 {
		t.Fatalf("delete code=%d out=%v", code, out)
	}
	// T13 起同时清理 runs 与 snapshots(各 1 份)
	if removed := checkupRespData(t, out)["removed"]; removed != float64(2) && removed != float64(1) {
		t.Errorf("removed = %v", out)
	}
	_, out = doCheckupJSON(t, r, "GET", "/api/checkup/latest", "")
	if checkupRespData(t, out)["run"] != nil {
		t.Errorf("latest after delete should be nil: %v", out)
	}
}

func TestCheckupRunConcurrent409(t *testing.T) {
	block := make(chan struct{})
	started := make(chan struct{})
	def := checkupLayerDef{Layer: "LX", Title: "阻塞层", Fn: func(cc *checkupCtx) []CheckupItem {
		close(started)
		<-block
		return []CheckupItem{{ID: "LX.a", Layer: "LX", Status: CheckupStatusPass}}
	}}
	r, _ := setupCheckupAPITest(t, def)

	code, out := doCheckupJSON(t, r, "POST", "/api/checkup/run", `{"layers":["LX"]}`)
	if code != 200 {
		t.Fatalf("first run code=%d out=%v", code, out)
	}
	firstID := checkupRespData(t, out)["runId"].(string)
	<-started

	code2, out2 := doCheckupJSON(t, r, "POST", "/api/checkup/run", `{"layers":["LX"]}`)
	if code2 != 409 {
		t.Fatalf("second run code=%d, want 409 (out=%v)", code2, out2)
	}
	if d := checkupRespData(t, out2); d["runId"] != firstID {
		t.Errorf("409 runId = %v, want %s", d["runId"], firstID)
	}
	close(block)
	waitCheckupStatus(t, r, firstID)
}

func TestCheckupUnknownLayerRejected(t *testing.T) {
	def := checkupLayerDef{Layer: "LX", Title: "测试层", Fn: func(cc *checkupCtx) []CheckupItem { return nil }}
	r, _ := setupCheckupAPITest(t, def)
	code, out := doCheckupJSON(t, r, "POST", "/api/checkup/run", `{"layers":["L9"]}`)
	if code != 400 {
		t.Fatalf("unknown layer code=%d, want 400 (out=%v)", code, out)
	}
	if msg, _ := out["message"].(string); !strings.Contains(msg, "L9") {
		t.Errorf("error message should mention L9: %v", msg)
	}
}

func TestCheckupMarkInterruptedRuns(t *testing.T) {
	oldDir := checkupDir
	checkupDir = t.TempDir()
	t.Cleanup(func() { checkupDir = oldDir })

	run := &CheckupRun{ID: "20261217-120000-dead", Status: CheckupRunRunning, StartedAt: 100}
	if err := saveCheckupRun(checkupDir, run); err != nil {
		t.Fatal(err)
	}
	h := NewCheckupHandler(nil)
	got, ok := loadCheckupRun(checkupDir, run.ID)
	if !ok || got.Status != CheckupRunInterrupted || got.Error == "" {
		t.Fatalf("interrupted mark failed: %+v ok=%v", got, ok)
	}
	// 已完成的不受影响
	done := &CheckupRun{ID: "20261217-120001-live", Status: CheckupRunDone, StartedAt: 200}
	if err := saveCheckupRun(checkupDir, done); err != nil {
		t.Fatal(err)
	}
	if n := h.markInterruptedRuns(checkupDir); n != 0 {
		t.Errorf("markInterruptedRuns re-run = %d, want 0", n)
	}
}
