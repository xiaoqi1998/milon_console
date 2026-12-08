package handler

import (
	"encoding/json"
	"testing"
)

// ==================== 打包铸造 + 槽位断点(D3) ====================
// 一槽 20 张:逐笔 106,140 gas / 20 笔;打包 32,560 gas / 1 笔。

func TestSeedSftMintPacks_Split(t *testing.T) {
	if got := seedSftMintPacks(20, 60); len(got) != 1 || got[0] != [2]int{0, 20} {
		t.Fatalf("20 张 / 60 上限 → 1 包, got %v", got)
	}
	got := seedSftMintPacks(100, 60)
	if len(got) != 2 || got[0] != [2]int{0, 60} || got[1] != [2]int{60, 100} {
		t.Fatalf("100 张 / 60 上限 → 60+40 两包, got %v", got)
	}
	if got := seedSftMintPacks(0, 60); got != nil {
		t.Fatalf("0 张应无包, got %v", got)
	}
	// 上限夹取:链端单笔最多 62 条指令
	if got := seedSftMintPacks(100, 200); len(got) != 2 {
		t.Fatalf("maxPerTx=200 须夹到 60, got %v", got)
	}
	if got := seedSftMintPacks(5, 0); len(got) != 5 {
		t.Fatalf("maxPerTx=0 须夹到 1, got %v", got)
	}
}

func TestSeedSlotProgressKey(t *testing.T) {
	if got := seedSlotProgressKey("set01|transferable#2"); got != "sft.slot.progress:set01|transferable#2" {
		t.Fatalf("断点键不符: %q", got)
	}
}

// 断点必须能穿过 JSON 往返(state 落盘后是 map[string]any / float64)。
func TestSeedSlotProgressLoad_AfterJSONRoundTrip(t *testing.T) {
	orig := seedSlotProgress{SlotId: 7, Minted: 20, TxHashes: []string{"aa", "bb"},
		TokenIds: []uint64{101, 102}}
	raw, err := json.Marshal(orig)
	if err != nil {
		t.Fatal(err)
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	got, ok := seedSlotProgressLoad(v)
	if !ok {
		t.Fatal("JSON 往返后应能读回")
	}
	if got.SlotId != 7 || got.Minted != 20 || len(got.TxHashes) != 2 || len(got.TokenIds) != 2 ||
		got.TokenIds[0] != 101 || got.TokenIds[1] != 102 {
		t.Fatalf("读回内容不符: %+v", got)
	}
}

func TestSeedSlotProgressLoad_RejectsEmpty(t *testing.T) {
	for _, v := range []any{nil, "x", map[string]any{}, map[string]any{"slotId": float64(0)}} {
		if _, ok := seedSlotProgressLoad(v); ok {
			t.Errorf("%v 不应被当作有效断点", v)
		}
	}
}

func TestSeedCatalog_SftSlotBatchParams(t *testing.T) {
	spec := seedActionCatalogEntry(t, "sft.slot")
	p, ok := seedActionParam(spec, "batchMint")
	if !ok || p.Scope != seedScopeRun {
		t.Fatalf("batchMint 须存在且 scope=run: %+v", p)
	}
	if b, ok := p.Default.(bool); !ok || !b {
		t.Fatalf("batchMint 默认应为 true, got %v", p.Default)
	}
	mp, ok := seedActionParam(spec, "maxPerTx")
	if !ok || mp.Scope != seedScopeRun {
		t.Fatalf("maxPerTx 须存在且 scope=run: %+v", mp)
	}
	if n, ok := seedCoerceInt(mp.Default); !ok || n != 60 {
		t.Fatalf("maxPerTx 默认应为 60, got %v", mp.Default)
	}
	if mp.Max == nil || *mp.Max != 62 || mp.Min == nil || *mp.Min != 1 {
		t.Fatalf("maxPerTx 边界应为 1..62: %+v", mp)
	}
}

// 完成主键时必须清掉断点键,否则状态文件里会残留一堆 progress。
func TestSeedState_DeleteStage(t *testing.T) {
	st := &SeedState{data: map[string]map[string]any{}}
	st.UsePrefix("ns1")
	st.Mark("actions", "sft.slot:set01|transferable", map[string]any{"status": "ok"})
	st.Mark("actions", "sft.slot.progress:set01|transferable", map[string]any{"slotId": 1})
	st.DeleteStage("actions", "sft.slot.progress:set01|transferable")
	if st.IsDone("actions", "sft.slot.progress:set01|transferable") {
		t.Fatal("断点键应被删除")
	}
	if !st.IsDone("actions", "sft.slot:set01|transferable") {
		t.Fatal("主键不得受影响")
	}
}
