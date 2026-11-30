package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// POST /api/tool/vc-issue:给派生账户发证书(复用播种器 vc 模块幂等函数链)。
// 网络 Executes 留给 devNet 集成实测;此处覆盖:派生解析(纯函数)+ 校验(400)+ 不变量(响应无私钥)。

func vcIssueDo(t *testing.T, h *SeedJobHandler, body string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/api/tool/vc-issue", h.VcIssue)
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/tool/vc-issue", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	var raw map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &raw)
	return w, raw
}

func validVcIssueBody() string {
	return `{"seedPhrase":"milon-devnet-seed-v1","actions":[
		{"id":"acct.faucet","enabled":true,"params":{"count":3}},
		{"id":"acct.did","enabled":true},
		{"id":"vc.issue","enabled":true}
	],"issuerName":"kycorg","subjectName":"test01","schemaPrefix":"SeedKyc","count":1}`
}

// resolveVcIssueAccounts(纯函数,离线):计划+名字 → 派生账户对。
func TestVcIssueResolve(t *testing.T) {
	plan, err := seedPlanForRequest(seedStartRequest{
		Actions: []SeedActionConfig{
			{ID: "acct.faucet", Enabled: true, Params: map[string]any{"count": 3}},
			{ID: "acct.did", Enabled: true},
			{ID: "vc.issue", Enabled: true},
		},
	})
	if err != nil {
		t.Fatalf("构建计划失败: %v", err)
	}
	seedPhrase := plan.SeedPhrase
	issuer, subject, err := resolveVcIssueAccounts(plan, "kycorg", "test01")
	if err != nil {
		t.Fatalf("合法输入应解析成功: %v", err)
	}
	if issuer.Role != "issuer" || issuer.Name != "kycorg" || issuer.Address == "" {
		t.Fatalf("issuer 解析异常: %+v", issuer)
	}
	if subject.Role != "user" || subject.Name != "test01" || subject.Address == "" {
		t.Fatalf("subject 解析异常: %+v", subject)
	}
	// issuer 为 fndsa512:私钥 = SeedDeriveFndsaKeyPair 确定性派生(1281 字节 hex)
	if issuer.Curve != "fndsa512" {
		t.Fatalf("issuer 曲线应为 fndsa512, got %s", issuer.Curve)
	}
	fpair, err := SeedDeriveFndsaKeyPair(seedPhrase, "issuer", "kycorg")
	if err != nil {
		t.Fatal(err)
	}
	if issuer.PrivateKey != fpair.PrivateKey || issuer.PublicKey == "" {
		t.Fatal("issuer fndsa512 派生口径漂移")
	}
	if subject.Curve != "fndsa512" {
		t.Fatalf("subject 曲线应为 fndsa512, got %s", subject.Curve)
	}
	fsub, err := SeedDeriveFndsaKeyPair(seedPhrase, "user", "test01")
	if err != nil {
		t.Fatal(err)
	}
	if subject.PrivateKey != fsub.PrivateKey || subject.PublicKey == "" {
		t.Fatal("subject fndsa512 派生口径漂移")
	}
	// 未知账户
	if _, _, err := resolveVcIssueAccounts(plan, "kycorg", "nope"); err == nil {
		t.Fatal("未知 subject 应报错")
	}
	if _, _, err := resolveVcIssueAccounts(plan, "admin", "test01"); err == nil {
		t.Fatal("非 issuer 角色不能签发(admin 不是签发方)")
	}
	// 不含 vc.issue 动作的计划没有签发方
	noIssuerPlan, err := seedPlanForRequest(seedStartRequest{
		Actions: []SeedActionConfig{
			{ID: "acct.faucet", Enabled: true, Params: map[string]any{"count": 3}},
		},
	})
	if err != nil {
		t.Fatalf("构建计划失败: %v", err)
	}
	if _, _, err := resolveVcIssueAccounts(noIssuerPlan, "kycorg", "test01"); err == nil {
		t.Fatal("无签发方计划应报错")
	}
}

func TestVcIssueEndpoint_Validation(t *testing.T) {
	h := NewSeedJobHandler(nil)
	cases := []struct {
		name, body string
	}{
		{"坏 JSON", `{not-json`},
		{"缺 schemaPrefix", `{"seedPhrase":"p","actions":[{"id":"acct.faucet","enabled":true,"params":{"count":3}},{"id":"vc.issue","enabled":true}],"issuerName":"kycorg","subjectName":"test01"}`},
		{"count 越界", `{"seedPhrase":"p","actions":[{"id":"acct.faucet","enabled":true,"params":{"count":3}},{"id":"vc.issue","enabled":true}],"issuerName":"kycorg","subjectName":"test01","schemaPrefix":"SeedKyc","count":99}`},
		{"未知 subject", `{"seedPhrase":"p","actions":[{"id":"acct.faucet","enabled":true,"params":{"count":3}},{"id":"vc.issue","enabled":true}],"issuerName":"kycorg","subjectName":"nope","schemaPrefix":"SeedKyc","count":1}`},
	}
	for _, c := range cases {
		w, raw := vcIssueDo(t, h, c.body)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%s: status = %d, want 400 (body=%s)", c.name, w.Code, w.Body.String())
		}
		if ok, _ := raw["success"].(bool); ok {
			t.Fatalf("%s: success 应为 false", c.name)
		}
	}
}

// 合法请求:校验通过后进入网络段(测试环境无客户端,预期 500 no current network)——
// 关键不变量:任何分支响应都不得含私钥。
func TestVcIssueEndpoint_NoPrivateKeyInResponse(t *testing.T) {
	h := NewSeedJobHandler(nil)
	w, _ := vcIssueDo(t, h, validVcIssueBody())
	if strings.Contains(w.Body.String(), "privateKey") || strings.Contains(w.Body.String(), "\"sk\"") {
		t.Fatalf("响应不得包含私钥: %s", w.Body.String())
	}
}
