package handler

// 2026-11-30 批二：文档与元数据一致性（TDD 红）。
//
// 对应第三方评测指出的「文档与实现互相矛盾」硬伤。这些缺陷的共同危害：
// agent 照着文档/报错去读一个不存在的字段或错误的码，会拿到 undefined
// 然后开始瞎猜——比直接报错更糟。
//
// 本文件锁定三件事：
//  1. 签名序列化的 type 必须反映真实曲线（此前硬编码 "ed25519"，
//     secp256k1 签名也被标成 ed25519）；
//  2. tx summary 的 payer 语义必须可区分（它是签名索引 uint8，不是地址），
//     新增 payerIndex 同值字段并保留 payer 兼容；
//  3. 错误提示里的冷却字段名必须是实际存在的 faucetCooldownRemaining。

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	milon "github.com/milon-labs/milon-go-sdk"
	"github.com/milon-labs/milon-go-sdk/api"
	"github.com/milon-labs/milon-go-sdk/crypto"
	"github.com/milon-labs/milon-go-sdk/lib"
)

var errNoTokenIDL = errors.New("token IDL not loaded")

// TestSignatureTypeReflectsCurve：签名 type 必须按真实曲线标注。
//
// 评测实测：用 secp256k1 私钥签名，返回 {"type":"ed25519", "pubKey":"0x03..."}，
// 而 33 字节压缩公钥明显是 secp256k1。链端按长度推断能验通，但返回给客户端
// 的元数据是错的——任何基于该字段做校验的客户端都会误判。
func TestSignatureTypeReflectsCurve(t *testing.T) {
	cases := []struct {
		curve crypto.SignatureType
		want  string
	}{
		{crypto.SignatureTypeSecp256k1, "secp256k1"},
		{crypto.SignatureTypeEd25519, "ed25519"},
		{crypto.SignatureTypeBLS12381, "bls12381"},
		{crypto.SignatureTypeFnDsa512, "fndsa512"},
	}
	for _, c := range cases {
		got := signatureTypeName(c.curve)
		if got != c.want {
			t.Errorf("SignatureType %d -> %q, want %q", c.curve, got, c.want)
		}
	}
}

// TestSerializeTxSignatureType：端到端——secp256k1 交易序列化后 type 必须是 secp256k1。
func TestSerializeTxSignatureType(t *testing.T) {
	sk, err := crypto.SecretKeyerFromStringRelaxed(testSeedHex)
	if err != nil {
		t.Fatal(err)
	}
	pk, err := derivePublicKeyByType(sk, "secp256k1")
	if err != nil {
		t.Fatal(err)
	}
	addr, err := crypto.NewAddressFromPublicKey(pk)
	if err != nil {
		t.Fatal(err)
	}

	h, mc := newDeriveHandler(t)
	_ = h
	tx, err := buildSignedTxForTest(t, mc, sk, *addr, *pk)
	if err != nil {
		t.Fatalf("构建交易失败: %v", err)
	}
	raw := serializeTx(tx)
	if raw == nil || len(raw.TxSigs) == 0 {
		t.Fatal("序列化结果无签名")
	}
	for _, sig := range raw.TxSigs[0].AccountSignature.Signatures {
		if sig.Type != "secp256k1" {
			t.Fatalf("secp256k1 签名被标成 %q（评测指出的硬伤）", sig.Type)
		}
	}
}

// TestTxSummaryHasPayerIndex：summary 同时给 payer 与 payerIndex，且值一致。
//
// 评测把 rawTx.payer（地址串）与 tx_track.payer（签名索引 uint8）当成
// 「同一概念两种类型」，属误读。但它暴露了真问题：字段名叫 payer 却表示
// 索引，容易误读。方案：保留 payer 兼容，新增 payerIndex 明确语义。
func TestTxSummaryHasPayerIndex(t *testing.T) {
	idx := uint8(2)
	r := txHistoryResponse{
		Stamp: 123,
		Payer: &idx,
		Receipt: txReceiptResponse{
			GasCharged: 100,
		},
	}
	sum := summarizeTxHistory(r)

	b, err := json.Marshal(sum)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}

	if _, ok := m["payer"]; !ok {
		t.Error("应保留 payer 字段（兼容）")
	}
	got, ok := m["payerIndex"]
	if !ok {
		t.Fatal("应新增 payerIndex 字段（明确 payer 是签名索引而非地址）")
	}
	if v, _ := got.(float64); uint8(v) != idx {
		t.Errorf("payerIndex 应为 %d, got %v", idx, got)
	}
}

// TestFaucetCooldownHintFieldName：冷却提示必须用实际存在的字段名。
//
// 评测实测：报错让 agent 查 faucetCooldownRemainSecs，而 account_summary
// 实际返回的是 faucetCooldownRemaining（单位毫秒）。照提示去读会拿到
// undefined，比不提示更糟。
func TestFaucetCooldownHintFieldName(t *testing.T) {
	hint := faucetCooldownHint()
	if !strings.Contains(hint, "faucetCooldownRemaining") {
		t.Errorf("提示应指向实际字段 faucetCooldownRemaining: %s", hint)
	}
	if strings.Contains(hint, "faucetCooldownRemainSecs") {
		t.Errorf("提示含不存在的字段名 faucetCooldownRemainSecs（评测指出的硬伤）: %s", hint)
	}
}

// buildSignedTxForTest 构造一笔带真实 secp256k1 签名的交易（仅供序列化断言）。
func buildSignedTxForTest(t *testing.T, mc *milon.Client, sk crypto.SecretKeyer, addr crypto.Address, pk crypto.PublicKey) (*lib.Transaction, error) {
	t.Helper()
	// 用真实 IDL 编码的只读指令，保证 wire 合法（否则 IxHash 计算会 panic）
	pd, ok := mc.GetAllPd()["token"]
	if !ok {
		return nil, errNoTokenIDL
	}
	wire, err := encodeWithCoercion(pd, "BalanceOf", map[string]any{
		"account": addr.ToBase58(),
		"token":   addr.ToBase58(),
	})
	if err != nil {
		return nil, err
	}
	mode := lib.PubKeySignatureMode{PublicKey: pk}
	return lib.NewTransactionBuilder([]api.PackedInstruction{wire}).
		WithPayer(&addr).
		AddIxAndPayerSig(addr, sk, 0, mode).
		Build()
}
