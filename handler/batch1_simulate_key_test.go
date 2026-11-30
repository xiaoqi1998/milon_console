package handler

// 2026-11-30 批一：主路径一次调通（TDD 红）。
//
// 背景（第三方评测实测）：contract_write 的 safe 缺省 true → /api/write-safe
// → WriteSafe 先做模拟，但 simulateContractRequest 结构体**没有 payerPrivateKey
// 字段**，私钥在构造 simReq 时被丢弃，dispatchSimulate 拿到的 sk 恒为 nil。
// 于是出现三次失败：
//
//	第 1 次 只传私钥        → "address is required…或提供对应私钥由服务端自动派生"
//	第 2 次 补 payerAddress → "signatureMode is required…无私钥可自动派生"
//	第 3 次 显式传 publicKey → 成功
//
// 前两条报错都在说"可以用私钥派生"，而私钥恰恰就在请求里——报错与事实相反。
// contract_multi 的 dispatchSimulateMulti 同样传 nil，是同一 bug 的第二处。
//
// 本文件锁定三件事：
//  1. WriteSafe 构造的 simReq 必须带上私钥（否则模拟阶段无从派生）；
//  2. dispatchSimulate / dispatchSimulateMulti 在有私钥时必须传出非 nil sk；
//  3. deriveOrLookupPublicKey 对 fndsa512 走链上回查，查不到时报可自纠错误。

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"milon-api-server/client"
	"milon-api-server/types"

	"github.com/milon-labs/milon-go-sdk/crypto"
	"github.com/milon-labs/milon-go-sdk/lib"
)

// TestWriteSafeCarriesPrivateKey：WriteSafe 转成模拟请求时不得丢弃私钥。
//
// 这是 bug 的根：simulateContractRequest 没有私钥字段，模拟阶段必然 sk=nil。
func TestWriteSafeCarriesPrivateKey(t *testing.T) {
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

	writeReq := &writeContractRequest{
		AppName:         "token",
		MethodName:      "Transfer",
		PaymentMode:     PaymentModeUnifiedPayerAll,
		PayerPrivateKey: testSeedHex,
		PayerAddress:    addr.ToBase58(),
	}

	simReq := toSimulateRequest(writeReq)

	if simReq.PayerPrivateKey != testSeedHex {
		t.Fatalf("模拟请求丢失 payerPrivateKey：got %q（这正是三次失败的根因）",
			simReq.PayerPrivateKey)
	}
	if simReq.PayerAddress != addr.ToBase58() {
		t.Fatalf("payerAddress 未透传：got %q", simReq.PayerAddress)
	}
	if simReq.PaymentMode != PaymentModeUnifiedPayerAll {
		t.Fatalf("paymentMode 未透传：got %q", simReq.PaymentMode)
	}
}

// TestWriteSafeCarriesAllRoleKeys：各角色私钥（ix/owner/signers/gasPayer）都要透传。
func TestWriteSafeCarriesAllRoleKeys(t *testing.T) {
	writeReq := &writeContractRequest{
		AppName:         "token",
		MethodName:      "Transfer",
		PaymentMode:     PaymentModeUnifiedDualSign,
		PayerPrivateKey: "payer-sk",
		PayerAddress:    "payer-addr",
		IxPrivateKey:    "ix-sk",
		IxAddress:       "ix-addr",
		OwnerPrivateKey: "owner-sk",
		OwnerAddress:    "owner-addr",
		Signers:         []types.SignerEntry{{Address: "s-addr", PrivateKey: "s-sk"}},
		GasPayer:        &types.SignerEntry{Address: "g-addr", PrivateKey: "g-sk"},
	}

	simReq := toSimulateRequest(writeReq)

	checks := []struct {
		name string
		got  string
		want string
	}{
		{"payerPrivateKey", simReq.PayerPrivateKey, "payer-sk"},
		{"ixPrivateKey", simReq.IxPrivateKey, "ix-sk"},
		{"ownerPrivateKey", simReq.OwnerPrivateKey, "owner-sk"},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s 未透传：got %q want %q", c.name, c.got, c.want)
		}
	}
	if len(simReq.Signers) != 1 || simReq.Signers[0].PrivateKey != "s-sk" {
		t.Errorf("signers 私钥未透传：%+v", simReq.Signers)
	}
	if simReq.GasPayer == nil || simReq.GasPayer.PrivateKey != "g-sk" {
		t.Errorf("gasPayer 私钥未透传：%+v", simReq.GasPayer)
	}
}

// TestDispatchSimulatePassesSecretKey：有私钥时模拟分支必须传出非 nil sk。
//
// 现状：dispatchSimulate 各分支硬编码传 nil，导致「传了私钥仍报无私钥」。
func TestDispatchSimulatePassesSecretKey(t *testing.T) {
	h, mc := newDeriveHandler(t)
	sk, err := crypto.SecretKeyerFromStringRelaxed(testSeedHex)
	if err != nil {
		t.Fatal(err)
	}
	pk, _ := derivePublicKeyByType(sk, "secp256k1")
	addr, _ := crypto.NewAddressFromPublicKey(pk)

	// 只传私钥，不给地址与签名模式——只有 sk 真传进去才可能成功。
	req := &simulateContractRequest{
		AppName:         "token",
		MethodName:      "Transfer",
		Args:            map[string]any{"from": addr.ToBase58(), "token": "t", "to": "u", "amount": 1},
		PaymentMode:     PaymentModeUnifiedPayerAll,
		PayerPrivateKey: testSeedHex,
	}

	_, _, err = h.dispatchSimulate(mc, req, 0)
	if err != nil && strings.Contains(err.Error(), "address is required") {
		t.Fatalf("私钥已传却报 address is required——sk 在模拟阶段丢失（bug 复现）: %v", err)
	}
	if err != nil && strings.Contains(err.Error(), "无私钥可自动派生") {
		t.Fatalf("私钥已传却报无私钥可派生（bug 复现）: %v", err)
	}
}

// TestDeriveOrLookupPublicKeyClassical：经典曲线直接从私钥派生，不查链。
func TestDeriveOrLookupPublicKeyClassical(t *testing.T) {
	_, mc := newDeriveHandler(t)
	sk, err := crypto.SecretKeyerFromStringRelaxed(testSeedHex)
	if err != nil {
		t.Fatal(err)
	}

	for _, keyType := range []string{"secp256k1", "ed25519", "bls12381"} {
		t.Run(keyType, func(t *testing.T) {
			wantPk, err := derivePublicKeyByType(sk, keyType)
			if err != nil {
				t.Fatal(err)
			}
			addr, err := crypto.NewAddressFromPublicKey(wantPk)
			if err != nil {
				t.Fatal(err)
			}
			got, err := deriveOrLookupPublicKey(mc, sk, keyType, *addr)
			if err != nil {
				t.Fatalf("%s 应可直接派生: %v", keyType, err)
			}
			if got.ToBase58() != wantPk.ToBase58() {
				t.Fatalf("%s 派生公钥不符: got %s want %s", keyType, got.ToBase58(), wantPk.ToBase58())
			}
		})
	}
}

// TestDeriveOrLookupPublicKeyFndsa512NoOnchain：fndsa512 且链上查不到 → 可自纠错误。
//
// 错误必须：① 明确说 fndsa512 无法派生；② 给出 signatureMode 可复制示例；
// ③ 不得出现会误导的「可自动派生」措辞。
func TestDeriveOrLookupPublicKeyFndsa512NoOnchain(t *testing.T) {
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":1,"message":"fake","body":""}`))
	}))
	t.Cleanup(fake.Close)
	nm := client.NewNetworkManager("devNet", fake.URL, nil)
	mc, _, err := nm.ClientFor("devNet")
	if err != nil {
		t.Fatal(err)
	}

	sk, err := crypto.SecretKeyerFromStringRelaxed(testSeedHex)
	if err != nil {
		t.Fatal(err)
	}

	_, err = deriveOrLookupPublicKey(mc, sk, "fndsa512", crypto.Address{})
	if err == nil {
		t.Fatal("fndsa512 链上查不到时应报错")
	}
	msg := err.Error()
	if !strings.Contains(msg, "fndsa512") {
		t.Errorf("错误应点明 fndsa512: %v", err)
	}
	if !strings.Contains(msg, "signatureMode") || !strings.Contains(msg, "publicKey") {
		t.Errorf("错误应给 signatureMode.publicKey 示例: %v", err)
	}
	if strings.Contains(msg, "自动派生") && !strings.Contains(msg, "无法") {
		t.Errorf("错误不得误导为可自动派生: %v", err)
	}
}

// TestDispatchSimulateMultiPassesSecretKey：contract_multi 同构修复。
func TestDispatchSimulateMultiPassesSecretKey(t *testing.T) {
	h, mc := newDeriveHandler(t)
	sk, err := crypto.SecretKeyerFromStringRelaxed(testSeedHex)
	if err != nil {
		t.Fatal(err)
	}
	pk, _ := derivePublicKeyByType(sk, "secp256k1")
	addr, _ := crypto.NewAddressFromPublicKey(pk)

	req := &multiContractRequest{
		Instructions: []multiInstructionItem{{
			AppName:    "token",
			MethodName: "Transfer",
			Args:       map[string]any{"from": addr.ToBase58(), "token": "t", "to": "u", "amount": 1},
		}},
		PaymentMode:     PaymentModeUnifiedPayerAll,
		PayerPrivateKey: testSeedHex,
	}

	_, _, err = h.dispatchSimulateMulti(mc, req, 0)
	if err != nil && strings.Contains(err.Error(), "address is required") {
		t.Fatalf("contract_multi 私钥丢失（同构 bug）: %v", err)
	}
	if err != nil && strings.Contains(err.Error(), "无私钥可自动派生") {
		t.Fatalf("contract_multi 私钥丢失（同构 bug）: %v", err)
	}
}

// TestDispatchSimulateMultiSignerWithoutKey：multi_signer 模拟允许不带私钥。
//
// 2026-11-30 自查回归：批一曾把 ParseSignerList 的第二参从 false 改成 true，
// 而该参是 requirePrivateKey（强制要求私钥），不是"允许派生"。改动后
// 不带私钥、仅传 signatureMode 的合法模拟用法会被直接拒绝——破坏了
// contract_simulate 的"免私钥试跑"卖点。本用例锁住该语义。
func TestDispatchSimulateMultiSignerWithoutKey(t *testing.T) {
	sk, err := crypto.SecretKeyerFromStringRelaxed(testSeedHex)
	if err != nil {
		t.Fatal(err)
	}
	pk, _ := derivePublicKeyByType(sk, "secp256k1")
	addr, _ := crypto.NewAddressFromPublicKey(pk)

	// 不带 privateKey，只给 signatureMode —— 模拟阶段的合法用法
	signers := []types.SignerEntry{{
		Address:       addr.ToBase58(),
		SignatureMode: json.RawMessage(`{"type":"pubkey","publicKey":"` + pk.ToBase58() + `"}`),
	}}
	if _, _, _, err := types.ParseSignerList(signers, false); err != nil {
		t.Fatalf("无签名私钥但显式传 signatureMode 应被接受: %v", err)
	}
}

// TestDispatchSimulateMultiSignerDerivesFromKey：signers 带私钥时应自动派生模式。
func TestDispatchSimulateMultiSignerDerivesFromKey(t *testing.T) {
	sk, err := crypto.SecretKeyerFromStringRelaxed(testSeedHex)
	if err != nil {
		t.Fatal(err)
	}
	pk, _ := derivePublicKeyByType(sk, "secp256k1")
	addr, _ := crypto.NewAddressFromPublicKey(pk)

	signers := []types.SignerEntry{{
		Address:    addr.ToBase58(),
		PrivateKey: testSeedHex,
		KeyType:    "secp256k1",
	}}
	_, _, modes, err := types.ParseSignerList(signers, false)
	if err != nil {
		t.Fatalf("带私钥应可派生签名模式: %v", err)
	}
	pub, ok := modes[0].(lib.PubKeySignatureMode)
	if !ok || pub.PublicKey.ToBase58() != pk.ToBase58() {
		t.Fatalf("应从私钥派生公钥模式, got %T", modes[0])
	}
}
