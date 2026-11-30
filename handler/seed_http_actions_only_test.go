// handler/seed_http_actions_only_test.go
package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

// ==================== HTTP 层:只认动作清单 ====================
// 2026-11-30 契约变更:POST /tool/seed 与 /tool/seed/plan 不再接受
// config / overrides / scale。旧字段必须返回 400 并明确告知替代写法,
// 而不是静默忽略——静默忽略会让老调用方以为参数生效了。

// seedHTTPTestRouter 只挂计划预览端点(不需要网络)。
func seedHTTPTestRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	h := NewSeedJobHandler(nil)
	r := gin.New()
	r.POST("/api/tool/seed/plan", h.SeedPlanV2)
	return r
}

func seedPostJSON(t *testing.T, r *gin.Engine, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	return w
}

// TestSeedPlanRejectsLegacyConfig 传 config 必须 400,提示改用 actions。
func TestSeedPlanRejectsLegacyConfig(t *testing.T) {
	r := seedHTTPTestRouter()
	w := seedPostJSON(t, r, "/api/tool/seed/plan", `{"config":{"accounts":{"count":5}}}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("config 入参应 400, got %d body=%s", w.Code, w.Body.String())
	}
	if !bytes.Contains(w.Body.Bytes(), []byte("actions")) {
		t.Errorf("错误信息应指引改用 actions: %s", w.Body.String())
	}
}

// TestSeedPlanRejectsLegacyPresetOverrides scale/overrides 同样拒绝。
func TestSeedPlanRejectsLegacyPresetOverrides(t *testing.T) {
	r := seedHTTPTestRouter()
	for _, body := range []string{
		`{"scale":"full"}`,
		`{"overrides":{"accounts":{"count":5}}}`,
	} {
		w := seedPostJSON(t, r, "/api/tool/seed/plan", body)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s 应 400, got %d body=%s", body, w.Code, w.Body.String())
		}
	}
}

// TestSeedPlanAcceptsPresetKey preset 作为"动作预设键"仍然可用。
func TestSeedPlanAcceptsPresetKey(t *testing.T) {
	r := seedHTTPTestRouter()
	w := seedPostJSON(t, r, "/api/tool/seed/plan", `{"preset":"minimal"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("preset 应可用, got %d body=%s", w.Code, w.Body.String())
	}
	var body struct {
		Success bool `json:"success"`
		Data    struct {
			Summary struct {
				Accounts int `json:"accounts"`
			} `json:"summary"`
			Actions []map[string]any `json:"actions"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if !body.Success {
		t.Fatalf("success=false: %s", w.Body.String())
	}
	// minimal = 3 账号 + admin
	if body.Data.Summary.Accounts != 4 {
		t.Errorf("minimal 账户数 %d,期望 4(3 user + admin)", body.Data.Summary.Accounts)
	}
	if len(body.Data.Actions) == 0 {
		t.Error("响应应回显生效动作清单")
	}
}

// TestSeedPlanActionsOnly 只传 actions 也能出计划(不需要 config/preset)。
func TestSeedPlanActionsOnly(t *testing.T) {
	r := seedHTTPTestRouter()
	body := `{"seedPhrase":"x","actions":[
		{"id":"acct.faucet","enabled":true,"params":{"count":4}},
		{"id":"tok.create","enabled":true,"params":{"count":2,"decimals":[6]}},
		{"id":"tok.mint","enabled":true}
	]}`
	w := seedPostJSON(t, r, "/api/tool/seed/plan", body)
	if w.Code != http.StatusOK {
		t.Fatalf("actions 入参应可用, got %d body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		Data struct {
			Summary struct {
				Accounts int `json:"accounts"`
				Tokens   int `json:"tokens"`
				SftSets  int `json:"sftSets"`
			} `json:"summary"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if resp.Data.Summary.Accounts != 5 {
		t.Errorf("账户数 %d,期望 5(4 user + admin)", resp.Data.Summary.Accounts)
	}
	if resp.Data.Summary.Tokens != 2 {
		t.Errorf("代币数 %d,期望 2", resp.Data.Summary.Tokens)
	}
	if resp.Data.Summary.SftSets != 0 {
		t.Errorf("未勾 SFT,计划却有 %d 个集合", resp.Data.Summary.SftSets)
	}
}
