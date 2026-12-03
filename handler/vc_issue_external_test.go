package handler

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/milon-labs/milon-go-sdk/crypto"
)

// ==================== 给任意地址发证(调用方自带 subject 私钥) ====================
// 链端约束:签发只需 issuer 私钥,但披露(DiscloseVcAttestation)必须 subject 私钥签名。
// 故「任意地址」路径要求调用方把 subject 私钥带进来,不能靠服务端派生。

// extTestKey 用固定种子造一对 ed25519 私钥/地址,避免依赖随机源。
func extTestKey(t *testing.T) (privHex, addr string) {
	t.Helper()
	sum := sha256.Sum256([]byte("external-subject-test-key"))
	privHex = hex.EncodeToString(sum[:])
	sk, err := SeedParseSecretKey(privHex, "ed25519")
	if err != nil {
		t.Fatalf("解析测试私钥失败: %v", err)
	}
	pub, err := derivePublicKeyByType(sk, "ed25519")
	if err != nil {
		t.Fatalf("派生公钥失败: %v", err)
	}
	adr, err := crypto.NewAddressFromPublicKey(pub)
	if err != nil {
		t.Fatalf("派生地址失败: %v", err)
	}
	return privHex, adr.ToBase58()
}

// TestSeedAccountFromExternalKey_OK 私钥+地址匹配时能构造出可用的运行期账户。
func TestSeedAccountFromExternalKey_OK(t *testing.T) {
	priv, addr := extTestKey(t)
	acct, err := seedAccountFromExternalKey(addr, priv, "ed25519", "")
	if err != nil {
		t.Fatalf("匹配的私钥/地址应成功: %v", err)
	}
	if acct.Address != addr {
		t.Fatalf("地址漂移: got %s want %s", acct.Address, addr)
	}
	if acct.SK == nil || acct.PUB == nil || acct.ADR == nil {
		t.Fatal("SK/PUB/ADR 必须全部就绪(披露要签名)")
	}
	if acct.Role != "user" || acct.SubjectType != "Personal" {
		t.Fatalf("外部 subject 角色/主体类型异常: %+v", acct)
	}
}

// TestSeedAccountFromExternalKey_Mismatch 地址与私钥不匹配必须报错。
// 防「用 A 的私钥给 B 发证」——否则签发内容与实际持有者不符。
func TestSeedAccountFromExternalKey_Mismatch(t *testing.T) {
	priv, _ := extTestKey(t)
	_, otherAddr := extTestKeyOther(t)
	_, err := seedAccountFromExternalKey(otherAddr, priv, "ed25519", "")
	if err == nil {
		t.Fatal("地址与私钥不匹配应报错")
	}
	if !strings.Contains(err.Error(), "不匹配") {
		t.Fatalf("错误文案须说明不匹配, got: %v", err)
	}
}

func extTestKeyOther(t *testing.T) (privHex, addr string) {
	t.Helper()
	sum := sha256.Sum256([]byte("another-external-key"))
	privHex = hex.EncodeToString(sum[:])
	sk, _ := SeedParseSecretKey(privHex, "ed25519")
	pub, _ := derivePublicKeyByType(sk, "ed25519")
	adr, _ := crypto.NewAddressFromPublicKey(pub)
	return privHex, adr.ToBase58()
}

// TestSeedAccountFromExternalKey_BadKey 非法私钥须报错且不 panic。
func TestSeedAccountFromExternalKey_BadKey(t *testing.T) {
	if _, err := seedAccountFromExternalKey("5DhThCgzEw3qTQNTGwcgpPWyQmEMGcB3", "zzzz", "ed25519", ""); err == nil {
		t.Fatal("非法私钥应报错")
	}
}

// TestSeedAccountFromExternalKey_DefaultCurve 缺省曲线为 ed25519。
func TestSeedAccountFromExternalKey_DefaultCurve(t *testing.T) {
	priv, addr := extTestKey(t)
	acct, err := seedAccountFromExternalKey(addr, priv, "", "")
	if err != nil {
		t.Fatalf("缺省曲线应可用: %v", err)
	}
	if acct.Curve != "ed25519" {
		t.Fatalf("缺省曲线应为 ed25519, got %s", acct.Curve)
	}
}

// TestVcIssueEndpoint_ExternalSubject 外部地址模式:校验通过后进入网络段,
// 且响应绝不回显私钥。
func TestVcIssueEndpoint_ExternalSubject(t *testing.T) {
	priv, addr := extTestKey(t)
	h := NewSeedJobHandler(nil)
	body := `{"seedPhrase":"milon-devnet-seed-v1","actions":[
		{"id":"acct.faucet","enabled":true,"params":{"count":3}},
		{"id":"vc.issue","enabled":true}
	],"issuerName":"kycorg","schemaPrefix":"SeedKyc","count":1,
	"subjectAddress":"` + addr + `","subjectPrivateKey":"` + priv + `"}`
	w, raw := vcIssueDo(t, h, body)
	// 无网络客户端 → 500,但必须已通过参数校验(不能是 400)
	if w.Code == http.StatusBadRequest {
		t.Fatalf("合法外部地址请求不应 400: %s", w.Body.String())
	}
	if strings.Contains(w.Body.String(), priv) {
		t.Fatalf("响应泄漏私钥: %s", w.Body.String())
	}
	_ = raw
}

// TestVcIssueEndpoint_ExternalSubjectMismatch 外部地址与私钥不匹配 → 400。
func TestVcIssueEndpoint_ExternalSubjectMismatch(t *testing.T) {
	priv, _ := extTestKey(t)
	_, otherAddr := extTestKeyOther(t)
	h := NewSeedJobHandler(nil)
	body := `{"seedPhrase":"p","actions":[{"id":"vc.issue","enabled":true}],
	"issuerName":"kycorg","schemaPrefix":"SeedKyc","count":1,
	"subjectAddress":"` + otherAddr + `","subjectPrivateKey":"` + priv + `"}`
	w, _ := vcIssueDo(t, h, body)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("地址私钥不匹配应 400, got %d: %s", w.Code, w.Body.String())
	}
}

// TestVcIssueEndpoint_ExternalNeedsPrivateKey 只给地址不给私钥 → 400 且提示需要私钥。
func TestVcIssueEndpoint_ExternalNeedsPrivateKey(t *testing.T) {
	_, addr := extTestKey(t)
	h := NewSeedJobHandler(nil)
	body := `{"seedPhrase":"p","actions":[{"id":"vc.issue","enabled":true}],
	"issuerName":"kycorg","schemaPrefix":"SeedKyc","count":1,
	"subjectAddress":"` + addr + `"}`
	w, _ := vcIssueDo(t, h, body)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("缺私钥应 400, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "subjectPrivateKey") {
		t.Fatalf("错误提示须说明需要 subjectPrivateKey: %s", w.Body.String())
	}
}

// TestVcIssueEndpoint_OnlySign 只签发不上链:走 /api/util/vc-attestation 口径,
// 返回可交给对方自行披露的 VC 文档。
func TestVcIssueEndpoint_OnlySign(t *testing.T) {
	_, addr := extTestKey(t)
	h := NewSeedJobHandler(nil)
	body := `{"seedPhrase":"milon-devnet-seed-v1","actions":[
		{"id":"vc.issue","enabled":true}
	],"issuerName":"kycorg","schemaPrefix":"SeedKyc","count":1,
	"subjectAddress":"` + addr + `","onlySign":true}`
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/api/tool/vc-issue", h.VcIssue)
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/tool/vc-issue", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("只签发不应依赖网络, got %d: %s", w.Code, w.Body.String())
	}
	var raw map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &raw); err != nil {
		t.Fatalf("响应不是 JSON: %v", err)
	}
	data, _ := raw["data"].(map[string]any)
	docs, _ := data["documents"].([]any)
	if len(docs) != 1 {
		t.Fatalf("应返回 1 份 VC 文档, got %d", len(docs))
	}
	doc, _ := docs[0].(map[string]any)
	if doc["format"] != "milon-vc-disclosure" {
		t.Fatalf("文档格式异常: %+v", doc)
	}
	if strings.Contains(w.Body.String(), "privateKey") {
		t.Fatal("只签发响应不得含私钥字段")
	}
	// 只签发不需要 subject 私钥(签发只需 issuer 私钥)
}

// TestVcIssueEndpoint_OnlySignRequiresAddress 只签发模式必须给 subjectAddress。
func TestVcIssueEndpoint_OnlySignRequiresAddress(t *testing.T) {
	h := NewSeedJobHandler(nil)
	body := `{"seedPhrase":"p","actions":[{"id":"vc.issue","enabled":true}],
	"issuerName":"kycorg","schemaPrefix":"SeedKyc","count":1,"onlySign":true}`
	w, _ := vcIssueDo(t, h, body)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("只签发缺地址应 400, got %d: %s", w.Code, w.Body.String())
	}
}
