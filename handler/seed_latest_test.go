// handler/seed_latest_test.go
package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

// ==================== 最近任务查询(刷新页面后恢复进度) ====================
// 旧实现:前端把 jobId 只存在内存变量里,刷新即丢,而服务端任务仍在跑。
// 本端点让前端在无 jobId 时问"最近有任务吗",据此恢复轮询。

func seedLatestRouter(h *SeedJobHandler) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/api/tool/seed/latest", h.SeedLatest)
	return r
}

func seedGetLatest(t *testing.T, r *gin.Engine) (int, map[string]any) {
	t.Helper()
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/api/tool/seed/latest", nil))
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	return w.Code, body
}

// TestSeedLatest_Empty 没有任务时返回 success 且 data.jobId 为空。
func TestSeedLatest_Empty(t *testing.T) {
	h := NewSeedJobHandler(nil)
	code, body := seedGetLatest(t, seedLatestRouter(h))
	if code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", code, body)
	}
	if ok, _ := body["success"].(bool); !ok {
		t.Fatal("success 应为 true(空是正常状态,不是错误)")
	}
	data, _ := body["data"].(map[string]any)
	if data == nil {
		t.Fatal("data 不应为 nil")
	}
	if id, _ := data["jobId"].(string); id != "" {
		t.Errorf("无任务时 jobId 应为空, got %q", id)
	}
}

// TestSeedLatest_ReturnsRunningJob 有任务时返回其 id 与状态。
func TestSeedLatest_ReturnsRunningJob(t *testing.T) {
	h := NewSeedJobHandler(nil)
	h.jobs["job-1"] = &seedJob{
		ID: "job-1", Status: "running", StartedAt: time.Now().UnixMilli(),
	}
	h.runningID = "job-1"

	code, body := seedGetLatest(t, seedLatestRouter(h))
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	data, _ := body["data"].(map[string]any)
	if id, _ := data["jobId"].(string); id != "job-1" {
		t.Errorf("jobId = %q, want job-1", id)
	}
	if st, _ := data["status"].(string); st != "running" {
		t.Errorf("status = %q, want running", st)
	}
}

// TestSeedLatest_ReturnsFinishedJob 任务已结束也返回(前端据此展示报告,
// 而不是刷新后一片空白)。runningID 已清空,靠任务表里最新一条找回。
func TestSeedLatest_ReturnsFinishedJob(t *testing.T) {
	h := NewSeedJobHandler(nil)
	h.jobs["job-done"] = &seedJob{
		ID: "job-done", Status: "completed",
		StartedAt: time.Now().UnixMilli(), FinishedAt: time.Now().UnixMilli(),
	}
	// runningID 为空:模拟任务已收尾

	code, body := seedGetLatest(t, seedLatestRouter(h))
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	data, _ := body["data"].(map[string]any)
	if id, _ := data["jobId"].(string); id != "job-done" {
		t.Errorf("jobId = %q, want job-done", id)
	}
	if st, _ := data["status"].(string); st != "completed" {
		t.Errorf("status = %q, want completed", st)
	}
}

// TestSeedLatest_PrefersRunning 同时存在运行中与已结束时,优先返回运行中的。
func TestSeedLatest_PrefersRunning(t *testing.T) {
	h := NewSeedJobHandler(nil)
	now := time.Now().UnixMilli()
	h.jobs["old-done"] = &seedJob{ID: "old-done", Status: "completed",
		StartedAt: now - 100000, FinishedAt: now - 90000}
	h.jobs["new-run"] = &seedJob{ID: "new-run", Status: "running", StartedAt: now}
	h.runningID = "new-run"

	_, body := seedGetLatest(t, seedLatestRouter(h))
	data, _ := body["data"].(map[string]any)
	if id, _ := data["jobId"].(string); id != "new-run" {
		t.Errorf("应优先返回运行中任务, got %q", id)
	}
}
