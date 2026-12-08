package handler

// ==================== 幂等命中回填 txHash(2026-12-08 实跑核对发现) ====================
// 核对实跑报告时发现:tok.create 18 步、sft.create 10 步都没有 txHash。
// 代码里两处都正确回填了(x.txOk(txHash, ...)),但这些步骤走的是**幂等命中**分支——
// 复用旧产物时没把产物里的 txHash 带进报告,导致事后无法反查 gas(F8 的目标落空)。

// seedIdempotentTxHash 从落盘产物里取 txHash(兼容 txHash 单值与 txHashes 列表)。
func seedIdempotentTxHash(data map[string]any) string {
	if data == nil {
		return ""
	}
	if s, ok := data["txHash"].(string); ok && s != "" {
		return s
	}
	// 打包铸造等会落 txHashes 列表:取第一个
	if raw, ok := data["txHashes"].([]any); ok && len(raw) > 0 {
		if s, ok := raw[0].(string); ok {
			return s
		}
	}
	if raw, ok := data["txHashes"].([]string); ok && len(raw) > 0 {
		return raw[0]
	}
	return ""
}
