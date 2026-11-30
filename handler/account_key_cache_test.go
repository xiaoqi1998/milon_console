package handler

// 2026-11-30 批一补充：服务端缓存 account_generate 产物。
//
// 背景：devNet 的 account.ListSigners 对任意地址一律返回 status 6 not found
// （SDK 原生直连同样失败），所以"链上回查公钥"这条路在当前环境不可用。
// fndsa512 又无法从私钥派生公钥（Go SDK 未实现 FnDsa512Public），结果是
// 用户拿到 account_generate 的 publicKey 后必须手工保管并在每次写操作里
// 重传，否则无法调用——这正是第三方评测"三次失败"的最后一道墙。
//
// 方案：account_generate 时把产物登记进进程内缓存，键为 sha256(私钥)，
// 值为 publicKey + keyType + address。
//
// 安全边界（重要）：
//   - **只存私钥的 sha256 摘要，绝不存私钥本身**——缓存泄漏也无法反推私钥；
//   - 摘要在内存里做常量时间比较，避免时序侧信道；
//   - 缓存仅进程内、不落盘，重启即失效（宁可让用户重传，也不落盘留密钥痕迹）；
//   - 查不到就返回可自纠错误，不静默降级。
//
// 用法：写工具收到 privateKey 但缺 signatureMode 时，先按 sha256(privateKey)
// 查缓存拿 publicKey，命中即自动补全——用户无需再手工传 publicKey。

import (
	"strings"
	"testing"

	"github.com/milon-labs/milon-go-sdk/crypto"
)

// TestAccountKeyCacheRegisterAndLookup：登记后可凭私钥查回公钥。
func TestAccountKeyCacheRegisterAndLookup(t *testing.T) {
	resetAccountKeyCache()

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

	registerAccountKey(testSeedHex, pk.ToBase58(), addr.ToBase58(), "secp256k1")

	got, keyType, ok := lookupAccountKey(testSeedHex)
	if !ok {
		t.Fatal("登记后应能查回公钥")
	}
	if got != pk.ToBase58() {
		t.Fatalf("公钥不符: got %s want %s", got, pk.ToBase58())
	}
	if keyType != "secp256k1" {
		t.Fatalf("keyType 不符: got %s", keyType)
	}
}

// TestAccountKeyCacheMiss：未登记的私钥查不到。
func TestAccountKeyCacheMiss(t *testing.T) {
	resetAccountKeyCache()
	if _, _, ok := lookupAccountKey("deadbeef"); ok {
		t.Fatal("未登记不应命中")
	}
}

// TestAccountKeyCacheNeverStoresPrivateKey：缓存里不得出现私钥明文。
//
// 这是安全不变量：缓存若被内存转储/日志泄漏，也不该暴露私钥。
func TestAccountKeyCacheNeverStoresPrivateKey(t *testing.T) {
	resetAccountKeyCache()
	sk, err := crypto.SecretKeyerFromStringRelaxed(testSeedHex)
	if err != nil {
		t.Fatal(err)
	}
	pk, _ := derivePublicKeyByType(sk, "secp256k1")
	addr, _ := crypto.NewAddressFromPublicKey(pk)
	registerAccountKey(testSeedHex, pk.ToBase58(), addr.ToBase58(), "secp256k1")

	for k, v := range snapshotAccountKeyCache() {
		if strings.Contains(k, testSeedHex) {
			t.Fatalf("缓存键含私钥明文: %s", k)
		}
		if strings.Contains(v.PublicKey, testSeedHex) || strings.Contains(v.Address, testSeedHex) {
			t.Fatalf("缓存值含私钥明文: %+v", v)
		}
	}
}

// TestDeriveOrLookupFallsBackToCache：链上查不到时，用缓存兜底补公钥。
//
// 这是本方案对 fndsa512 的核心价值：链上回查在 devNet 不可用，
// 缓存成为唯一能"自动补公钥"的路径。
func TestDeriveOrLookupFallsBackToCache(t *testing.T) {
	resetAccountKeyCache()
	h, mc := newDeriveHandler(t)
	_ = h

	// 构造一个 fndsa512 账户产物并登记
	sk, pk, err := crypto.NewFnDsa512SecretKey()
	if err != nil {
		t.Skip("本 SDK 版本不支持 fndsa512 生成")
	}
	addr, err := crypto.NewAddressFromPublicKey(pk)
	if err != nil {
		t.Fatal(err)
	}
	privHex := sk.ToHex()
	registerAccountKey(privHex, pk.ToBase58(), addr.ToBase58(), "fndsa512")

	// 链上必然查不到（假后端），应回落到缓存
	got, err := deriveOrLookupPublicKey(mc, sk, "fndsa512", *addr)
	if err != nil {
		t.Fatalf("链上查不到时应回落到缓存: %v", err)
	}
	if got.ToBase58() != pk.ToBase58() {
		t.Fatalf("缓存公钥不符: got %s want %s", got.ToBase58(), pk.ToBase58())
	}
}

// TestDeriveOrLookupCacheMissStillActionable：缓存也未命中时，错误必须可自纠。
func TestDeriveOrLookupCacheMissStillActionable(t *testing.T) {
	resetAccountKeyCache()
	_, mc := newDeriveHandler(t)

	sk, pk, err := crypto.NewFnDsa512SecretKey()
	if err != nil {
		t.Skip("本 SDK 版本不支持 fndsa512 生成")
	}
	addr, _ := crypto.NewAddressFromPublicKey(pk)
	// 故意不登记

	_, err = deriveOrLookupPublicKey(mc, sk, "fndsa512", *addr)
	if err == nil {
		t.Fatal("链上+缓存都查不到时应报错")
	}
	msg := err.Error()
	if !strings.Contains(msg, "fndsa512") {
		t.Errorf("错误应点明 fndsa512: %v", err)
	}
	if !strings.Contains(msg, "publicKey") {
		t.Errorf("错误应指引传 publicKey: %v", err)
	}
}

// TestAccountKeyCacheBounded：超上限时清空，不让缓存无限增长。
func TestAccountKeyCacheBounded(t *testing.T) {
	resetAccountKeyCache()
	for i := 0; i < accountKeyCacheMax+10; i++ {
		registerAccountKey(
			strings.Repeat("k", 8)+string(rune('a'+i%26))+string(rune('a'+i/26)),
			"pk", "addr", "fndsa512")
	}
	n := len(snapshotAccountKeyCache())
	if n > accountKeyCacheMax {
		t.Fatalf("缓存条数 %d 超上限 %d", n, accountKeyCacheMax)
	}
}
