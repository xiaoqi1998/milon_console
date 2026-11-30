package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestSeedNormalizeModules(t *testing.T) {
	got, err := seedNormalizeModules(nil)
	if err != nil {
		t.Fatalf("nil modules: %v", err)
	}
	if len(got) != len(SeedModuleOrder) {
		t.Fatalf("nil → 全模块, got %v", got)
	}
	got, _ = seedNormalizeModules([]string{"compliance"})
	if len(got) != 2 || got[0] != "vc" || got[1] != "compliance" {
		t.Fatalf("compliance 应自动补 vc 且有序: %v", got)
	}
	got, _ = seedNormalizeModules([]string{"vesting"})
	if got[0] != "tokens" || got[1] != "vesting" {
		t.Fatalf("vesting 应自动补 tokens(复用其代币)且有序: %v", got)
	}
	got, _ = seedNormalizeModules([]string{"txs", "tokens"})
	if got[0] != "tokens" || got[1] != "txs" {
		t.Fatalf("应按依赖顺序输出: %v", got)
	}
	if _, err := seedNormalizeModules([]string{"nope"}); err == nil {
		t.Fatal("未知模块应报错")
	}
}

func TestSeedPlanPreviewEndpoint(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewSeedJobHandler(nil)
	r := gin.New()
	r.GET("/api/tool/seed/plan", h.SeedPlanPreview)

	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/tool/seed/plan?scale=small", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", w.Code, w.Body.String())
	}
	var body struct {
		Success bool `json:"success"`
		Data    struct {
			Scale string `json:"scale"`
			Users []struct {
				Name string `json:"name"`
			} `json:"users"`
			Tokens []struct {
				Decimals uint8 `json:"decimals"`
			} `json:"tokens"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	// v2 兼容映射:small → minimal 模板(3 账号/1 代币,规格 §3)
	if !body.Success || body.Data.Scale != "small" || len(body.Data.Users) != 3 || len(body.Data.Tokens) != 1 {
		t.Fatalf("plan 响应异常: success=%v scale=%s users=%d tokens=%d",
			body.Success, body.Data.Scale, len(body.Data.Users), len(body.Data.Tokens))
	}

	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, httptest.NewRequest("GET", "/api/tool/seed/plan?scale=huge", nil))
	if w2.Code != http.StatusBadRequest {
		t.Fatalf("非法 scale 应 400, got %d", w2.Code)
	}
}

// TestSeedResolveActionList_Priority 预设键与显式 actions 的优先级
// (2026-11-30:config/overrides/scale 已移除,只剩 preset 与 actions)。
func TestSeedResolveActionList_Priority(t *testing.T) {
	// preset 映射到动作预设
	list, err := seedResolveActionList(seedStartRequest{Preset: "minimal"})
	if err != nil {
		t.Fatalf("preset=minimal 应可用: %v", err)
	}
	resolved, errs := seedNormalizeActions(list, seedDefaultRunOptions())
	if len(errs) > 0 {
		t.Fatalf("归一失败: %v", errs)
	}
	spec := seedPlanSpecFromActions(resolved)
	if spec.Accounts.Count != 3 {
		t.Fatalf("minimal 应 3 账号, got %d", spec.Accounts.Count)
	}

	// 显式 actions 优先于 preset
	list, err = seedResolveActionList(seedStartRequest{
		Preset: "full",
		Actions: []SeedActionConfig{
			{ID: "acct.faucet", Enabled: true, Params: map[string]any{"count": 5}},
		},
	})
	if err != nil {
		t.Fatalf("显式 actions 应可用: %v", err)
	}
	if len(list) != 1 || list[0].ID != "acct.faucet" {
		t.Fatalf("显式 actions 应覆盖 preset, got %+v", list)
	}

	// 两者都没有 → 报错(不再静默落 standard)
	if _, err := seedResolveActionList(seedStartRequest{}); err == nil {
		t.Fatal("空请求应报错,不得静默跑整套数据")
	}

	// 未知 preset → 报错
	if _, err := seedResolveActionList(seedStartRequest{Preset: "nope"}); err == nil {
		t.Fatal("未知 preset 应报错")
	}
}

// TestSeedLegacyFieldsRejected 已移除字段必须显式报错,不静默忽略。
func TestSeedLegacyFieldsRejected(t *testing.T) {
	cases := []seedStartRequest{
		{LegacyConfig: json.RawMessage(`{"accounts":{"count":5}}`)},
		{LegacyOverrides: json.RawMessage(`{"accounts":{"count":5}}`)},
		{LegacyScale: "full"},
		{LegacyModules: []string{"tokens"}},
	}
	for i, req := range cases {
		if err := seedLegacyFieldError(req); err == nil {
			t.Errorf("case %d 应报错", i)
		}
	}
	if err := seedLegacyFieldError(seedStartRequest{Preset: "minimal"}); err != nil {
		t.Errorf("新口径不应报错: %v", err)
	}
}

func TestSeedPlanEndpoint_RejectsLegacyConfig(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/tool/seed/plan",
		strings.NewReader(`{"config":{"accounts":{"count":0}}}`))
	c.Request.Header.Set("Content-Type", "application/json")
	h := NewSeedJobHandler(nil)
	h.SeedPlanV2(c)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("应 400, got %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "actions") {
		t.Fatalf("错误须指引改用 actions: %s", w.Body.String())
	}
}

func TestSeedJobLogRing(t *testing.T) {
	j := &seedJob{ID: "t"}
	for i := 0; i < seedLogRingSize+50; i++ {
		j.addLog("line %d", i)
	}
	tail := j.logTail()
	if len(tail) != seedLogTailSize {
		t.Fatalf("tail = %d, want %d", len(tail), seedLogTailSize)
	}
	if tail[len(tail)-1] == "" {
		t.Fatal("最新日志不应为空")
	}
}

// TestSeedJobFinishUnderLock 回归:finish 内部持 job.mu 时补日志不得死锁。
// 旧实现 job.mu.Lock() 后调 job.addLog(),而 addLog 内部再次 Lock 同一把
// 非重入 mutex → 任务收尾永久自锁,status 端点随之卡死。
func TestSeedJobFinishUnderLock(t *testing.T) {
	j := &seedJob{ID: "t"}

	done := make(chan struct{})
	go func() {
		defer close(done)
		j.finish(false, SeedReport{}, nil, nil)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("finish 死锁:收尾段不得在持锁临界区内调用会二次取锁的 addLog")
	}

	if j.Status != "completed" {
		t.Fatalf("status = %q, want completed", j.Status)
	}
	if j.FinishedAt == 0 {
		t.Fatal("FinishedAt 未落定")
	}
	tail := j.logTail()
	if len(tail) == 0 || !strings.Contains(tail[len(tail)-1], "播种完成") {
		t.Fatalf("收尾日志未写入: %v", tail)
	}
}

// TestSeedJobFinishNoDeadlockWithReport 回归:带失败条目的报告收尾,同样不得死锁且状态正确。
func TestSeedJobFinishNoDeadlockWithReport(t *testing.T) {
	j := &seedJob{ID: "t"}
	rep := &SeedReport{Status: seedRunCompletedErrors, Counts: SeedReportCounts{Failed: 2}}
	assets := &SeedAssets{Accounts: map[string]SeedAssetAccount{}}

	done := make(chan struct{})
	go func() {
		defer close(done)
		j.finish(true, *rep, assets, nil)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("带报告收尾时 addLog 死锁")
	}
	if j.Status != seedRunCompletedErrors {
		t.Fatalf("status = %q, want %q", j.Status, seedRunCompletedErrors)
	}
	if j.report == nil || j.report.Counts.Failed != 2 {
		t.Fatal("report 未回显")
	}
	if j.assets == nil {
		t.Fatal("assets 未回显")
	}
}

// TestSeedJobFinishFailure 失败收尾:状态 failed、Error 落定、仍不死锁。
func TestSeedJobFinishFailure(t *testing.T) {
	j := &seedJob{ID: "t"}

	done := make(chan struct{})
	go func() {
		defer close(done)
		j.finish(false, SeedReport{}, nil, fmt.Errorf("boom"))
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("失败收尾死锁")
	}
	if j.Status != "failed" || j.Error != "boom" {
		t.Fatalf("status=%q error=%q", j.Status, j.Error)
	}
}
