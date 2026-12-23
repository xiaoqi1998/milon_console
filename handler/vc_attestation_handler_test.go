package handler

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/milon-labs/milon-go-sdk/crypto"
)

func TestVcAttestationVector(t *testing.T) {
	issuerSK := &crypto.ClassicalSecretKey{}
	if err := issuerSK.FromStringRelaxed("000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"); err != nil {
		t.Fatal(err)
	}
	issuerPub := issuerSK.Ed25519Public()
	issuerAddr, err := crypto.NewAddressFromPublicKey(issuerPub)
	if err != nil {
		t.Fatal(err)
	}

	subjectSK := &crypto.ClassicalSecretKey{}
	if err := subjectSK.FromStringRelaxed("202122232425262728292a2b2c2d2e2f303132333435363738393a3b3c3d3e3f"); err != nil {
		t.Fatal(err)
	}
	subjectAddr, err := crypto.NewAddressFromPublicKey(subjectSK.Ed25519Public())
	if err != nil {
		t.Fatal(err)
	}

	credentialJSON := `{"credentialSubject":{"id":"did:milon:subject","kycLevel":2},"id":"urn:uuid:12345678-1234-5678-1234-567812345678","issuer":"did:milon:issuer","type":["VerifiableCredential","KycLevelCredential"]}`
	credentialHash := sha256.Sum256([]byte(credentialJSON))

	validUntilMs := int64(1_900_000_000_000)
	digest := vcAttestationDigest(900_000_001, subjectAddr.Bytes[:], issuerAddr.Bytes[:], 0, "KycLevelCredential", 1, credentialHash[:], &validUntilMs)

	sig := issuerSK.SignEd25519(digest[:])
	if err := sig.Verify(digest[:], issuerPub); err != nil {
		t.Fatal(err)
	}

	fmt.Println("subject:        ", subjectAddr.ToBase58())
	fmt.Println("issuer:         ", issuerAddr.ToBase58())
	fmt.Println("credential_hash:", credentialHash[:])
	fmt.Println("signature:      ", hex.EncodeToString(sig.Bytes))

	if subjectAddr.ToBase58() != "48QWpGsZpXJV3rdRvsiQb4iGzBW" {
		t.Errorf("subject mismatch: %s", subjectAddr.ToBase58())
	}
	if issuerAddr.ToBase58() != "3pHqrfVpw4ziiWZ2S6graADk8sXu" {
		t.Errorf("issuer mismatch: %s", issuerAddr.ToBase58())
	}
	// 2026-12-23 SDK 同步：摘要升级 v2（域 milon.identity.vc-attestation.v2，含 serial=1），向量随之更新。
	if hex.EncodeToString(sig.Bytes) != "3d41451a59e58db9c1bf4742ec7c8f256214333207605837f67c0abc33ca04cc345c080ae873d9610028cc9d217e331fba47dd1ab21a36cba510a9b3d94cdc08" {
		t.Errorf("signature mismatch: %s", hex.EncodeToString(sig.Bytes))
	}
}

// TestResolveIssuerIdentityEd25519BackwardCompat 验证 32 字节经典私钥在不传 issuerPublicKey 时仍走 Ed25519 旧路径。
func TestResolveIssuerIdentityEd25519BackwardCompat(t *testing.T) {
	sk, pub, addr, err := resolveIssuerIdentity(
		"000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f",
		"",
	)
	if err != nil {
		t.Fatal(err)
	}
	if crypto.AsFnDsa512SecretKey(sk) != nil {
		t.Fatal("expected classical secret key")
	}
	if !pub.IsEd25519() {
		t.Fatalf("expected ed25519 public key, got variant %d", pub.Variant)
	}
	if addr.ToBase58() != "3pHqrfVpw4ziiWZ2S6graADk8sXu" {
		t.Errorf("issuer address mismatch: %s", addr.ToBase58())
	}
}

// TestVcAttestationFnDsa512Vector 验证 FN-DSA-512 issuer 产出 666 字节（1332 hex）签名且本地验签通过。
func TestVcAttestationFnDsa512Vector(t *testing.T) {
	// 模拟 /api/account/generate?keyType=fndsa512 产物：私钥 + 公钥成对返回
	issuerSker, issuerPub, err := crypto.NewFnDsa512SecretKey()
	if err != nil {
		t.Fatal(err)
	}
	expectedAddr, err := crypto.NewAddressFromPublicKey(issuerPub)
	if err != nil {
		t.Fatal(err)
	}

	sk, pub, addr, err := resolveIssuerIdentity(issuerSker.ToHex(), issuerPub.ToHex())
	if err != nil {
		t.Fatal(err)
	}
	if crypto.AsFnDsa512SecretKey(sk) == nil {
		t.Fatal("expected FN-DSA-512 secret key")
	}
	if !pub.IsFnDsa512() {
		t.Fatalf("expected FN-DSA-512 public key, got variant %d", pub.Variant)
	}
	if addr.ToBase58() != expectedAddr.ToBase58() {
		t.Errorf("issuer address mismatch: got %s, want %s", addr.ToBase58(), expectedAddr.ToBase58())
	}

	subjectSK := &crypto.ClassicalSecretKey{}
	if err := subjectSK.FromStringRelaxed("202122232425262728292a2b2c2d2e2f303132333435363738393a3b3c3d3e3f"); err != nil {
		t.Fatal(err)
	}
	subjectAddr, err := crypto.NewAddressFromPublicKey(subjectSK.Ed25519Public())
	if err != nil {
		t.Fatal(err)
	}

	credentialJSON := `{"credentialSubject":{"id":"did:milon:subject","kycLevel":2},"id":"urn:uuid:12345678-1234-5678-1234-567812345678","issuer":"did:milon:issuer","type":["VerifiableCredential","KycLevelCredential"]}`
	credentialHash := sha256.Sum256([]byte(credentialJSON))
	validUntilMs := int64(1_900_000_000_000)
	digest := vcAttestationDigest(900_000_001, subjectAddr.Bytes[:], addr.Bytes[:], 0, "Change", 1, credentialHash[:], &validUntilMs)

	sig, err := signVcAttestationDigest(sk, pub, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	if len(sig.Bytes) != crypto.SignatureFnDsa512Size {
		t.Fatalf("expected %d-byte FN-DSA-512 signature, got %d", crypto.SignatureFnDsa512Size, len(sig.Bytes))
	}
	if sig.Variant != crypto.SignatureTypeFnDsa512 {
		t.Fatalf("expected signature variant FN-DSA-512 (%d), got %d", crypto.SignatureTypeFnDsa512, sig.Variant)
	}
	sigHex := hex.EncodeToString(sig.Bytes)
	if len(sigHex) != 1332 {
		t.Errorf("expected 1332 hex chars, got %d", len(sigHex))
	}
}

// TestResolveIssuerIdentityFnDsa512MissingPublicKey 验证 FN-DSA-512 私钥缺公钥时必须报错。
func TestResolveIssuerIdentityFnDsa512MissingPublicKey(t *testing.T) {
	issuerSker, _, err := crypto.NewFnDsa512SecretKey()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := resolveIssuerIdentity(issuerSker.ToHex(), ""); err == nil {
		t.Fatal("expected error when issuerPublicKey is missing for FN-DSA-512 key")
	}
}

// TestResolveIssuerIdentityFnDsa512WrongPublicKeyType 验证私钥/公钥算法不匹配时必须报错。
func TestResolveIssuerIdentityFnDsa512WrongPublicKeyType(t *testing.T) {
	issuerSker, _, err := crypto.NewFnDsa512SecretKey()
	if err != nil {
		t.Fatal(err)
	}
	// 32 字节 ed25519 公钥（与既有向量私钥配对）
	ed25519PubHex := "9d61b19deffb63bbd326eef7a6572727e1e6a3a3a3a3a3a3a3a3a3a3a3a3a3a"
	if _, _, _, err := resolveIssuerIdentity(issuerSker.ToHex(), ed25519PubHex); err == nil {
		t.Fatal("expected error when FN-DSA-512 private key is paired with a non-FN-DSA-512 public key")
	}
}

// TestValidateVcAttestationValidUntil 校验披露有效期参数:
// 0=不过期放行;秒级时间戳(10 位,按毫秒解释必为 1970 年)按「疑似秒级」硬拦;
// 毫秒但已过期按「已过期」硬拦;未来毫秒放行。
// 背景:用户应用传秒级 validUntilMs 导致链端恒报 1067,用户侧恒显
// "Invalid disclosed VC data."(2026-09-30 devNet 实测复现)。
func TestValidateVcAttestationValidUntil(t *testing.T) {
	nowMs := int64(1_790_000_000_000) // 2026-09-30 前后

	// 0 = 不过期,放行
	if err := validateVcAttestationValidUntil(0, nowMs); err != nil {
		t.Errorf("0 应视为不过期: %v", err)
	}
	// 未来毫秒,放行
	if err := validateVcAttestationValidUntil(nowMs+3_600_000, nowMs); err != nil {
		t.Errorf("未来毫秒应放行: %v", err)
	}
	// 秒级时间戳(10 位)→ 疑似秒级,硬拦且提示必须包含换算指引
	err := validateVcAttestationValidUntil(1_800_000_000, nowMs)
	if err == nil {
		t.Fatal("秒级时间戳应被拦截")
	}
	for _, want := range []string{"秒级", "毫秒"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("秒级报错应包含 %q: %s", want, err.Error())
		}
	}
	// 更小的秒级值同样拦截
	if err := validateVcAttestationValidUntil(999_999_999, nowMs); err == nil {
		t.Errorf("秒级下界应拦截")
	}
	// 毫秒但已过期 → 拦截(不误报为秒级)
	err = validateVcAttestationValidUntil(nowMs-1_000, nowMs)
	if err == nil {
		t.Fatal("已过期毫秒应被拦截")
	}
	if strings.Contains(err.Error(), "秒级") {
		t.Errorf("过去毫秒不应误报为秒级: %s", err.Error())
	}
	// 恰为 nowMs 的边界(不可能永不过期的凭证亦无意义,视为过期)
	if err := validateVcAttestationValidUntil(nowMs, nowMs); err == nil {
		t.Errorf("等于当前时间的有效期应视为过期拦截")
	}
}

// TestGenerateVcAttestationDefaultValidUntil 验证不传有效期时,
// 缺省 valid_until_ms 为「当前时间 + 1 年」(动态值,替代原固定
// 1900000000000=2030 的写死缺省,避免固定值随时间失去意义)。
func TestGenerateVcAttestationDefaultValidUntil(t *testing.T) {
	gin.SetMode(gin.TestMode)
	before := time.Now()
	body := `{"issuerPrivateKey":"000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f","subjectPrivateKey":"202122232425262728292a2b2c2d2e2f303132333435363738393a3b3c3d3e3f"}`
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/util/vc-attestation", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	NewVcAttestationHandler().GenerateVcAttestation(c)

	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var resp generateVcAttestationResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Disclosure.Args.ValidUntilMs == nil {
		t.Fatal("缺省应输出 valid_until_ms, got null")
	}
	after := time.Now()
	got := *resp.Disclosure.Args.ValidUntilMs
	lo := before.AddDate(1, 0, 0).Add(-2 * time.Minute).UnixMilli()
	hi := after.AddDate(1, 0, 0).Add(2 * time.Minute).UnixMilli()
	if got < lo || got > hi {
		t.Fatalf("缺省有效期 = %d (%s), 期望当前时间+1年 ∈ [%d, %d]", got, time.UnixMilli(got).UTC().Format(time.RFC3339), lo, hi)
	}
}

// ==================== envelope 查询参数（2026-11 六刀刀2：MCP 静默失败修复） ====================

// newVcAttestationRouter 组装 POST /api/util/vc-attestation 路由（纯本地计算，无需 RPC）。
func newVcAttestationRouter(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/api/util/vc-attestation", NewVcAttestationHandler().GenerateVcAttestation)
	return r
}

// TestVcAttestationEnvelopeQuery：缺省回裸文档（现状不变，脚本依赖）；
// envelope=true 包统一信封（success/data 骨架——MCP parseEnvelope 命中，
// structuredContent 与错误信号恢复）。
func TestVcAttestationEnvelopeQuery(t *testing.T) {
	r := newVcAttestationRouter(t)
	body := `{"issuerPrivateKey":"04a87da057634774f4bd9eeb97f0c23c9cbce31ca10aa41ddd5b4141919fc4c5","subjectAddress":"22KH61Wc2k7NxC1JeYLw6z3TSy1t"}`

	// 缺省：裸 milon-vc-disclosure（无 success 字段）
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/util/vc-attestation", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	var bare map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &bare)
	if _, has := bare["success"]; has {
		t.Errorf("缺省应回裸文档（无 success 字段）, got %s", w.Body.String()[:min(200, w.Body.Len())])
	}
	if bare["format"] != "milon-vc-disclosure" {
		t.Errorf("缺省应是 milon-vc-disclosure 裸文档, got %v", bare["format"])
	}

	// envelope=true：统一信封，data 为完整裸文档
	w2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/api/util/vc-attestation?envelope=true", strings.NewReader(body))
	req2.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w2, req2)
	var env map[string]any
	_ = json.Unmarshal(w2.Body.Bytes(), &env)
	if env["success"] != true {
		t.Errorf("envelope=true 应包信封 success:true, got %.200s", w2.Body.String())
	}
	data, _ := env["data"].(map[string]any)
	if data == nil || data["format"] != "milon-vc-disclosure" {
		t.Errorf("信封 data 应为完整披露文档, got %v", env["data"])
	}
}
