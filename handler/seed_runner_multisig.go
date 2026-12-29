// handler/seed_runner_multisig.go
package handler

import (
	"sort"
	"strconv"
)

// ==================== 播种器:multisig 模块 ====================
// 语义对齐 gosdk example/create_multisig_demo:创建者 = 多签账户自身;
// 先领水,再建 DID,最后 CreateMultisig(owner=自身, signers=普通账号公钥,
// 等权 1, threshold=m)。幂等:ListSigners 视图签名者数一致 → 跳过注册。

// seedMultisigStageOrder 多签模块阶段执行顺序:faucet → did → create。
// DID 必须在 CreateMultisig 注册**之前**:注册后账户转为多签签名模式,
// 链端拒绝单公钥签名(error 285 PubkeyModeForbidden),DID 步骤会失败。
// 阶段状态键固定为 faucet:/did:/create: 前缀,调整顺序不改键名。
var seedMultisigStageOrder = []string{"faucet", "did", "create"}

// seedMultisigSigForbidden 判断多签账户单签失败(faucet/DID 两阶段共用)是否属于
// 「多签已激活,单公钥签名被拒」:链端 285 PubkeyModeForbidden,或消息含
// pubkey mode / signers list(大小写不敏感)。
// 语义取 "signers list" 而非裸 "signer":避免 ListSigners 视图的网络错误被误判可跳过。
// 命中即降级为跳过,不再看 state 门槛——285 的报文本身就是链端宣告
// "the account is registered on chain":同 seed 短语换配置 = 新命名空间状态为空
// 而链上已注册,正是真机踩过的坑(20261020),状态门槛在这种场景会漏放行。
func seedMultisigSigForbidden(errMsg string) bool {
	if seedHasCode(errMsg, 285) {
		return true
	}
	return containsFold(errMsg, "pubkey mode") || containsFold(errMsg, "signers list")
}

// seedMultisigSignersReady 幂等判定:视图返回的签名者条数与计划一致。
func seedMultisigSignersReady(want int, view []any) bool {
	return view != nil && len(view) == want && want > 0
}

// seedMultisigViewSigners 从 ListSigners 视图结果中取签名者 vec。
// 链端返回 tuple<Account, vec<tuple<PublicKey,u8,u8>>>——postcard 解码后
// 外层 tuple 是 []any(下标 1)或 map(键 "1"),签名者 vec 自身也有这两种形态。
// 解析失败返回 nil(预检退化,走注册路径)。
func seedMultisigViewSigners(view any) []any {
	if view == nil {
		return nil
	}
	outer := view
	switch v := view.(type) {
	case []any:
		if len(v) < 2 {
			return nil
		}
		outer = v[1]
	case map[string]any:
		outer = v["1"]
		if signers, ok := v["signers"]; ok {
			outer = signers
		}
	}
	switch v := outer.(type) {
	case []any:
		return v
	case map[string]any:
		return seedTupleMapToSlice(v)
	}
	return nil
}

// seedTupleMapToSlice 把 postcard 序列/元组解码出的 map(键 "0","1",...)还原为有序切片。
func seedTupleMapToSlice(m map[string]any) []any {
	idx := make([]int, 0, len(m))
	for k := range m {
		n, err := strconv.Atoi(k)
		if err != nil {
			return nil
		}
		idx = append(idx, n)
	}
	sort.Ints(idx)
	out := make([]any, len(idx))
	for i, n := range idx {
		out[i] = m[strconv.Itoa(n)]
	}
	return out
}

// seedMultisigWeights 等权 bytes:每个签名者权重 1。
func seedMultisigWeights(n int) []uint8 {
	w := make([]uint8, n)
	for i := range w {
		w[i] = 1
	}
	return w
}
