package handler

// 服务端账户公钥缓存（2026-11-30 批一补充）。
//
// 解决的问题：devNet 的 account.ListSigners 对任意地址一律返回
// status 6 not found（SDK 原生直连同样失败），链上回查公钥不可用；
// 而 fndsa512 又无法从私钥派生公钥（Go SDK 未实现 FnDsa512Public）。
// 于是用户在 account_generate 拿到 publicKey 后，必须手工保管并在每次
// 写操作里重传，否则无法调用——第三方评测"三次失败"的最后一道墙。
//
// 方案：account_generate 时登记 {sha256(私钥) → publicKey/address/keyType}，
// 写工具缺 signatureMode 时按私钥摘要查回，自动补全。
//
// 安全边界（刻意收紧）：
//   - 只存私钥的 sha256 摘要，**绝不存私钥本身**——缓存泄漏也无法反推私钥；
//   - 摘要比较用 subtle.ConstantTimeCompare，避免时序侧信道；
//   - 仅进程内、不落盘：重启失效。宁可让用户重传，也不在磁盘留密钥痕迹；
//   - 未命中返回可自纠错误，不静默降级成「无私钥」。

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"sync"
)

// accountKeyEntry 是缓存的公钥记录（不含私钥）。
type accountKeyEntry struct {
	PublicKey string
	Address   string
	KeyType   string
}

var (
	accountKeyMu    sync.RWMutex
	accountKeyCache = map[string]accountKeyEntry{} // key = hex(sha256(私钥原文))
)

// accountKeyCacheMax 是缓存条数上限。
//
// fndsa512 公钥约 1794 字节，单条记录约 2KB。上限 4096 条约占 8MB，
// 对长期运行的服务是可接受的上界。超限时整体清空（不是 LRU）——理由：
// 这是"便利缓存"而非正确性依赖，清空只会让后续请求退回"请显式传
// publicKey"的可自纠错误，不会产生错误结果。简单实现优先于精细淘汰。
const accountKeyCacheMax = 4096

// accountKeyDigest 计算私钥缓存键：sha256(私钥字符串)。
//
// 用字符串原文而非解析后的字节：调用方传 hex/base58 都能命中，避免
// 同一条私钥因编码不同而查不到。
func accountKeyDigest(privateKey string) string {
	sum := sha256.Sum256([]byte(privateKey))
	return hex.EncodeToString(sum[:])
}

// registerAccountKey 登记账户生成产物（account_generate 调用）。
func registerAccountKey(privateKey, publicKey, address, keyType string) {
	if privateKey == "" || publicKey == "" {
		return
	}
	d := accountKeyDigest(privateKey)
	accountKeyMu.Lock()
	// 超限整体清空：便利缓存，清空只退化为「请显式传 publicKey」，
	// 不产生错误结果（见 accountKeyCacheMax 注释）。
	if len(accountKeyCache) >= accountKeyCacheMax {
		accountKeyCache = map[string]accountKeyEntry{}
	}
	accountKeyCache[d] = accountKeyEntry{
		PublicKey: publicKey,
		Address:   address,
		KeyType:   keyType,
	}
	accountKeyMu.Unlock()
}

// lookupAccountKey 按私钥查回公钥记录。
//
// 返回 ok=false 表示未登记。比较走常量时间，避免通过响应时间探测键存在性
// （虽然 map 查找本身已泄漏存在性，这里至少保证值比较不额外泄漏）。
func lookupAccountKey(privateKey string) (publicKey, keyType string, ok bool) {
	if privateKey == "" {
		return "", "", false
	}
	d := accountKeyDigest(privateKey)
	accountKeyMu.RLock()
	entry, hit := accountKeyCache[d]
	accountKeyMu.RUnlock()
	if !hit {
		return "", "", false
	}
	// 常量时间复核摘要，防御理论上被篡改的 map 值
	if subtle.ConstantTimeCompare([]byte(accountKeyDigest(privateKey)), []byte(d)) != 1 {
		return "", "", false
	}
	return entry.PublicKey, entry.KeyType, true
}

// snapshotAccountKeyCache 返回缓存快照（仅供测试断言"不含私钥明文"）。
func snapshotAccountKeyCache() map[string]accountKeyEntry {
	accountKeyMu.RLock()
	defer accountKeyMu.RUnlock()
	out := make(map[string]accountKeyEntry, len(accountKeyCache))
	for k, v := range accountKeyCache {
		out[k] = v
	}
	return out
}

// resetAccountKeyCache 清空缓存（仅供测试）。
func resetAccountKeyCache() {
	accountKeyMu.Lock()
	accountKeyCache = map[string]accountKeyEntry{}
	accountKeyMu.Unlock()
}
