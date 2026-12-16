package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestDerivePublicKeyFndsa512AutoDetectKeyType 缺省 keyType 时，fndsa512 私钥
// 应被自动识别并给出「无法从私钥派生公钥」的明确指引（而不是误报 keyType is required）。
func TestDerivePublicKeyFndsa512AutoDetectKeyType(t *testing.T) {
	r := newUtilRouter(t)
	priv, _ := fndsaAcc(t)
	body := `{"privateKey":"` + priv + `"}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/util/key/derive-public", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("want 400 got %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "fndsa512 无法从私钥派生公钥") {
		t.Fatalf("缺省 keyType 应自动识别为 fndsa512: %s", w.Body.String())
	}
}

// TestSignFndsa512AutoDetectKeyType 缺省 keyType 时 util_sign 自动识别 fndsa512，
// 配合显式 publicKey 可完成签名。
func TestSignFndsa512AutoDetectKeyType(t *testing.T) {
	r := newUtilRouter(t)
	priv, pub := fndsaAcc(t)
	body := `{"privateKey":"` + priv + `","message":"48656c6c6f","publicKey":"` + pub + `"}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/util/sign", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("sign want 200 got %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"signature"`) {
		t.Fatalf("签名响应缺 signature: %s", w.Body.String())
	}
}

// TestInjectSigModePublicKey send 请求体带 publicKey 时补齐 signatureMode。
func TestInjectSigModePublicKey(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		pk   string
		want string
	}{
		{"空 signatureMode 生成 pubkey", "", "0xABCD", `{"type":"pubkey","publicKey":"0xABCD"}`},
		{"占位符替换", `{"type":"pubkey","publicKey":"base58公钥"}`, "0xABCD", `{"publicKey":"0xABCD","type":"pubkey"}`},
		{"已有公钥不覆盖", `{"type":"pubkey","publicKey":"0xKEEP"}`, "0xABCD", `{"type":"pubkey","publicKey":"0xKEEP"}`},
		{"multisig 补公钥", `{"type":"multisig","index":1}`, "0xABCD", `{"index":1,"publicKey":"0xABCD","type":"multisig"}`},
		{"空 publicKey 不改", `{"type":"pubkey","publicKey":"0xKEEP"}`, "", `{"type":"pubkey","publicKey":"0xKEEP"}`},
	}
	for _, c := range cases {
		got := string(injectSigModePublicKey(json.RawMessage(c.raw), c.pk))
		if got != c.want {
			t.Errorf("%s: got %s want %s", c.name, got, c.want)
		}
	}
}

// TestSavedInstructionKeyTypePersisted 保存指令的 keyType 字段可落盘并回读。
func TestSavedInstructionKeyTypePersisted(t *testing.T) {
	path := t.TempDir() + "/saved_instructions.json"
	st, err := NewSavedInstructionStore(path)
	if err != nil {
		t.Fatal(err)
	}
	item := &SavedInstruction{
		ID:            "pq1",
		Name:          "pq",
		AppName:       "sfToken",
		MethodName:    "TransferUpdateAuthor",
		Kind:          "entry",
		PaymentMode:   PaymentModeUnifiedPayerAll,
		PayerAddress:  "addr",
		SignatureMode: json.RawMessage(`{"type":"pubkey","publicKey":"0xPK"}`),
		KeyType:       "fndsa512",
	}
	if err := st.Create(item); err != nil {
		t.Fatal(err)
	}
	st2, err := NewSavedInstructionStore(path)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := st2.Get("pq1")
	if !ok || got.KeyType != "fndsa512" {
		t.Fatalf("keyType 未持久化: %+v", got)
	}
}