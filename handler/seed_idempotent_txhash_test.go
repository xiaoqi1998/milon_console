package handler

import "testing"

// ==================== 幂等命中须回填 txHash(2026-12-08 实跑核对发现) ====================
// 核对实跑报告时发现:tok.create 18 步、sft.create 10 步都没有 txHash。
// 代码里两处都正确回填了(x.txOk(txHash, ...)),但这些步骤走的是**幂等命中**分支——
// 复用旧产物时没把产物里的 txHash 带进报告,导致事后无法反查 gas(F8 的目标落空)。

// seedIdempotentTxHash 的实现见 seed_idempotent_txhash.go。
// 从落盘产物取 txHash:兼容 txHash 单值与 txHashes 列表。

func TestSeedIdempotentTxHash_Single(t *testing.T) {
	if got := seedIdempotentTxHash(map[string]any{"txHash": "abc"}); got != "abc" {
		t.Fatalf("got %q, want abc", got)
	}
}

func TestSeedIdempotentTxHash_List(t *testing.T) {
	// JSON 往返后是 []any
	if got := seedIdempotentTxHash(map[string]any{"txHashes": []any{"h1", "h2"}}); got != "h1" {
		t.Fatalf("[]any: got %q, want h1", got)
	}
	// 内存里可能是 []string
	if got := seedIdempotentTxHash(map[string]any{"txHashes": []string{"h1", "h2"}}); got != "h1" {
		t.Fatalf("[]string: got %q, want h1", got)
	}
}

func TestSeedIdempotentTxHash_Missing(t *testing.T) {
	for _, d := range []map[string]any{
		nil, {}, {"txHash": ""}, {"txHashes": []any{}}, {"txHash": 123},
	} {
		if got := seedIdempotentTxHash(d); got != "" {
			t.Errorf("%v 应返回空串, got %q", d, got)
		}
	}
}

// 单值优先于列表(单笔交易动作的产物只有 txHash)。
func TestSeedIdempotentTxHash_SingleWins(t *testing.T) {
	d := map[string]any{"txHash": "one", "txHashes": []any{"many"}}
	if got := seedIdempotentTxHash(d); got != "one" {
		t.Fatalf("got %q, want one", got)
	}
}

// 幂等命中分支须把 txHash 填进报告(源码断言,防止回退)。
func TestExecStep_IdempotentBranchFillsTxHash(t *testing.T) {
	src := mustReadFile(t, "seed_actions_runner.go")
	if !containsFold(src, "TxHash: seedIdempotentTxHash(data)") {
		t.Fatal("幂等命中分支须用 seedIdempotentTxHash 回填报告的 TxHash")
	}
}
