package handler

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"milon-api-server/client"

	"github.com/milon-labs/milon-go-sdk/crypto"

	"github.com/gin-gonic/gin"
)

// TestVcAttestationDefaultChainID 锁定 VC 签发缺省 chain id。
//
// chain id 是 VC 签名摘要的组成部分（见 vcAttestationDigest）：链端按自己
// 的 chain id 重算摘要校验，缺省值与链不一致时签发的凭证链端不认。
//
// 开发集群的 chain id 是 10010（client.DevNetChainId，与 SDK 内置
// milon.DevNet.ChainId 一致）。旧缺省值 900000001 属于迁移前的链，链端换链后
// 没同步，导致缺省签发的凭证摘要对不上。
func TestVcAttestationDefaultChainID(t *testing.T) {
	if defaultChainID != int(client.DevNetChainId) {
		t.Fatalf("缺省 chain id 应为 %d（与开发集群一致）, got %d", client.DevNetChainId, defaultChainID)
	}
}

// TestVcAttestationChainIDOverride 验证显式传入 chainId 时按传入值计算摘要，
// 不被缺省值覆盖。
func TestVcAttestationChainIDOverride(t *testing.T) {
	gin.SetMode(gin.TestMode)

	issuer := "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
	subject := "202122232425262728292a2b2c2d2e2f303132333435363738393a3b3c3d3e3f"

	digestFor := func(chainID string) string {
		// 固定有效期：缺省有效期是「当前时间+1年」，两次调用相差几毫秒，
		// 摘要随之不同、签名也就不同，无法用来比对。
		body := `{"issuerPrivateKey":"` + issuer + `","subjectPrivateKey":"` + subject + `","validUntilMs":1900000000000`
		if chainID != "" {
			body += `,"chainId":` + chainID
		}
		body += `}`

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/util/vc-attestation", strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")

		NewVcAttestationHandler().GenerateVcAttestation(c)
		if w.Code != http.StatusOK {
			t.Fatalf("chainId=%s status=%d body=%s", chainID, w.Code, w.Body.String())
		}
		var resp generateVcAttestationResponse
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		return resp.Disclosure.Args.IssuerSignature
	}

	// 缺省与显式传 10010 必须产生同样的签名——证明缺省值确实是链的 id。
	def := digestFor("")
	explicit := digestFor("10010")
	if def != explicit {
		t.Fatalf("缺省签名应与显式 chainId=10010 一致\n缺省: %x\n显式: %x", def, explicit)
	}

	// 换一个 chain id 必须产生不同的签名——证明 chain id 确实进了摘要。
	other := digestFor("900000001")
	if other == def {
		t.Fatal("不同 chain id 应产生不同签名: chain id 似乎没进摘要")
	}
}

// TestVcAttestationDefaultChainIDVector 锁定缺省 chain id 下的签名向量。
//
// 与 TestVcAttestationVector（显式传旧 chain id，验证摘要算法本身）互补：
// 本用例走缺省路径，锁住「不传 chainId 时签出的凭证」这一实际产物。
func TestVcAttestationDefaultChainIDVector(t *testing.T) {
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
	digest := vcAttestationDigest(defaultChainID, subjectAddr.Bytes[:], issuerAddr.Bytes[:], 0, "KycLevelCredential", 1, credentialHash[:], &validUntilMs)

	sig := issuerSK.SignEd25519(digest[:])
	if err := sig.Verify(digest[:], issuerPub); err != nil {
		t.Fatal(err)
	}

	// 向量取自缺省 chain id = 10010 时的签名（2026-12-23 SDK 同步：摘要升级 v2，含 serial=1）；
	// 改缺省值会让本用例失败，提示需要同步更新向量（链换 id 时凭证摘要随之变化）。
	const wantSig = "9f49a20f8bf683400275a88797bc23a436ee7d477a3bf4e5bef86094a729ce5f1521c8a2e46cbaa13d4f9427e057152596e5e09740869a6a3f468aa123fc690f"
	gotSig := hex.EncodeToString(sig.Bytes)
	if gotSig != wantSig {
		t.Errorf("缺省 chain id 下的签名向量不匹配\n got: %s\nwant: %s", gotSig, wantSig)
	}
}
