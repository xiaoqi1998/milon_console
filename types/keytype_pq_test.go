package types

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestNormalizeKeyTypeForKeyFndsa512 缺省 keyType 时 1281 字节抗量子私钥自动识别为
// fndsa512；32 字节经典私钥保持原样（由调用方按既有约定缺省 secp256k1）。
func TestNormalizeKeyTypeForKeyFndsa512(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "fndsa_acc.json"))
	if err != nil {
		t.Skip("fndsa_acc.json 不存在，跳过 fndsa 用例")
	}
	var acc struct {
		PrivateKey string `json:"privateKey"`
	}
	if err := json.Unmarshal(b, &acc); err != nil {
		t.Fatal(err)
	}
	sk, err := ParseSecretKey(acc.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	if got := NormalizeKeyTypeForKey(sk, ""); got != "fndsa512" {
		t.Fatalf("缺省 keyType 应识别为 fndsa512，got %q", got)
	}
	if got := NormalizeKeyTypeForKey(sk, "secp256k1"); got != "secp256k1" {
		t.Fatalf("显式 keyType 不应被覆盖，got %q", got)
	}
	if _, err := derivePubKeyByType(sk, ""); err == nil || !strings.Contains(err.Error(), "无法从该私钥派生公钥") || !strings.Contains(err.Error(), "fndsa512") {
		t.Fatalf("缺省 keyType 的 fndsa512 派生应报明确指引，got %v", err)
	}
	// 经典 32 字节私钥：缺省保持空串，不误判为抗量子
	classic := "6e2094268729669be15479216741c4f943203582810ecef2ae0a85b4fd6abef2"
	csk, err := ParseSecretKey(classic)
	if err != nil {
		t.Fatal(err)
	}
	if got := NormalizeKeyTypeForKey(csk, ""); got != "" {
		t.Fatalf("经典私钥缺省 keyType 不应被改为 fndsa512，got %q", got)
	}
}