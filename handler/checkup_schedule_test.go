package handler

import (
	"context"
	"testing"
	"time"
)

func TestCheckupScheduleDefaults(t *testing.T) {
	path := t.TempDir() + "/schedule.json"
	cfg := loadCheckupSchedule(path)
	if !cfg.Enabled || cfg.IntervalSecs != 1800 || cfg.Mode != CheckupModeReadonly {
		t.Fatalf("缺省配置不对: %+v", cfg)
	}
	if len(cfg.Layers) != 3 || cfg.Layers[0] != "L0" || cfg.Layers[1] != "L1" || cfg.Layers[2] != "L2" {
		t.Fatalf("缺省层不对: %v", cfg.Layers)
	}
	if cfg.LastRunID != "" || cfg.LastRunAt != 0 {
		t.Fatalf("缺省不应有 LastRun: %+v", cfg)
	}
}

func TestCheckupScheduleRoundTripClamp(t *testing.T) {
	path := t.TempDir() + "/schedule.json"

	in := checkupScheduleConfig{Enabled: false, IntervalSecs: 5, Mode: "garbage", Layers: []string{"l0", " L1 ", "l1", ""}}
	if err := saveCheckupSchedule(path, in); err != nil {
		t.Fatal(err)
	}
	got := loadCheckupSchedule(path)
	if got.Enabled {
		t.Error("enabled=false 应保留")
	}
	if got.IntervalSecs != 60 {
		t.Errorf("interval = %d, want 60(钳到下限)", got.IntervalSecs)
	}
	if got.Mode != CheckupModeReadonly {
		t.Errorf("非法 mode 应回只读, got %q", got.Mode)
	}
	if len(got.Layers) != 2 || got.Layers[0] != "L0" || got.Layers[1] != "L1" {
		t.Errorf("layers 规范化不对: %v", got.Layers)
	}

	// write 模式在 schedule 中是允许的(显式配置),缺省仍是只读
	if err := saveCheckupSchedule(path, checkupScheduleConfig{Enabled: true, IntervalSecs: 900, Mode: "write", Layers: []string{"L0"}}); err != nil {
		t.Fatal(err)
	}
	got = loadCheckupSchedule(path)
	if !got.Enabled || got.Mode != CheckupModeWrite || got.IntervalSecs != 900 {
		t.Errorf("write 配置未按原样保存: %+v", got)
	}

	// JSON 缺 enabled 字段视为 true
	if err := checkupWriteFileAtomic(path, []byte(`{"intervalSecs":120,"layers":["L0"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := loadCheckupSchedule(path); !got.Enabled || got.IntervalSecs != 120 || got.Mode != CheckupModeReadonly {
		t.Errorf("缺 enabled 字段应默认 true: %+v", got)
	}
}

func TestCheckupScheduleAPIGetSet(t *testing.T) {
	r, _ := setupCheckupAPITest(t, checkupLayerDef{Layer: "LX", Title: "临时层", Fn: func(*checkupCtx) []CheckupItem { return nil }})

	code, out := doCheckupJSON(t, r, "GET", "/api/checkup/schedule", "")
	if code != 200 {
		t.Fatalf("GET schedule code = %d", code)
	}
	data := checkupRespData(t, out)
	if data["enabled"] != true || data["intervalSecs"] != float64(1800) || data["mode"] != "readonly" {
		t.Errorf("GET 缺省值不对: %v", data)
	}

	code, out = doCheckupJSON(t, r, "POST", "/api/checkup/schedule", `{"enabled":false,"intervalSecs":10,"mode":"write","layers":["l0","L1","l1"]}`)
	if code != 200 {
		t.Fatalf("POST schedule code = %d, out = %v", code, out)
	}
	data = checkupRespData(t, out)
	if data["enabled"] != false || data["intervalSecs"] != float64(60) || data["mode"] != "write" {
		t.Errorf("POST 规范化结果不对: %v", data)
	}
	layers, _ := data["layers"].([]any)
	if len(layers) != 2 || layers[0] != "L0" || layers[1] != "L1" {
		t.Errorf("POST layers = %v, want [L0 L1]", layers)
	}

	code, out = doCheckupJSON(t, r, "POST", "/api/checkup/schedule", `{"layers":["NOPE"]}`)
	if code != 400 {
		t.Errorf("未知层应 400, got %d (%v)", code, out)
	}

	// 只改 enabled,其它字段沿用
	code, out = doCheckupJSON(t, r, "POST", "/api/checkup/schedule", `{"enabled":true}`)
	if code != 200 {
		t.Fatalf("POST enabled code = %d", code)
	}
	data = checkupRespData(t, out)
	if data["enabled"] != true || data["intervalSecs"] != float64(60) || data["mode"] != "write" {
		t.Errorf("部分更新应沿用原值: %v", data)
	}
}

// waitCheckupIdle 等异步体检 executeRun 协程完全退出: running/active 由该协程
// 收尾时在 h.mu 下清空,返回 true 即它与 cleanup 对全局变量的访问有锁同步。
func waitCheckupIdle(h *CheckupHandler, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		h.mu.Lock()
		idle := h.running == "" && h.active == nil
		h.mu.Unlock()
		if idle {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestStartCheckupScheduleFirstRun(t *testing.T) {
	oldDir := checkupDir
	checkupDir = t.TempDir()
	t.Cleanup(func() { checkupDir = oldDir })
	oldDelay := checkupScheduleFirstDelay
	checkupScheduleFirstDelay = 20 * time.Millisecond
	t.Cleanup(func() { checkupScheduleFirstDelay = oldDelay })

	registerCheckupLayer(checkupLayerDef{Layer: "LX", Title: "临时层", Fn: func(*checkupCtx) []CheckupItem {
		return []CheckupItem{{ID: "LX.one", Layer: "LX", Status: CheckupStatusPass, Conclusion: "ok"}}
	}})
	t.Cleanup(func() { unregisterCheckupLayer("LX") })

	if err := saveCheckupSchedule(checkupSchedulePath(checkupDir), checkupScheduleConfig{
		Enabled: true, IntervalSecs: 60, Mode: CheckupModeReadonly, Layers: []string{"LX"},
	}); err != nil {
		t.Fatal(err)
	}

	h := NewCheckupHandler(nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := StartCheckupSchedule(ctx, nil, h)
	// 最后注册(按 LIFO 最先执行): 先停定时协程并等它和异步体检协程都退出,
	// 再让其它 cleanup 还原 checkupDir 等全局变量,避免与协程读并发。
	t.Cleanup(func() {
		cancel()
		<-done
		waitCheckupIdle(h, 3*time.Second)
	})

	deadline := time.Now().Add(3 * time.Second)
	var entry CheckupIndexEntry
	found := false
	for time.Now().Before(deadline) {
		entries := loadCheckupIndex(checkupDir)
		if len(entries) > 0 && entries[0].Status == CheckupRunDone {
			entry = entries[0]
			found = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !found {
		t.Fatalf("定时首跑未在期限内完成, index=%+v", loadCheckupIndex(checkupDir))
	}
	if entry.Trigger != "schedule" || entry.Mode != CheckupModeReadonly {
		t.Errorf("首跑元信息不对: %+v", entry)
	}
	run, ok := loadCheckupRun(checkupDir, entry.ID)
	if !ok || run.Summary.Pass != 1 {
		t.Errorf("首跑结果不对: ok=%v run=%+v", ok, run)
	}
	cfg := loadCheckupSchedule(checkupSchedulePath(checkupDir))
	if cfg.LastRunID != entry.ID || cfg.LastRunAt == 0 {
		t.Errorf("LastRun 未回写: %+v", cfg)
	}
}
