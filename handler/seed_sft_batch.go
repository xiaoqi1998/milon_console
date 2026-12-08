package handler

// ==================== 槽位断点 + 打包铸造的纯函数部分 ====================
// 断点键:actions / sft.slot.progress:<目标键>,存 {slotId, minted, txHashes, tokenIds}。
// 建槽后立即落盘,每铸完一笔交易就把 minted 写回,进程重启后续跑从偏移接着铸。

// seedSlotProgress 槽位断点。
type seedSlotProgress struct {
	SlotId   uint64   `json:"slotId"`
	Minted   int      `json:"minted"`
	TxHashes []string `json:"txHashes,omitempty"`
	TokenIds []uint64 `json:"tokenIds,omitempty"`
}

// seedSlotProgressKey 断点键(与主键 sft.slot:<目标> 同命名空间)。
func seedSlotProgressKey(target string) string {
	return "sft.slot.progress:" + target
}

// seedSlotProgressLoad 从状态里读断点(容忍 JSON 往返后的 map[string]any / float64)。
// slotId 为 0 视为无断点(建槽尚未成功)。
func seedSlotProgressLoad(v any) (seedSlotProgress, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return seedSlotProgress{}, false
	}
	p := seedSlotProgress{}
	if n, ok := seedCoerceInt(m["slotId"]); ok {
		p.SlotId = uint64(n)
	}
	if n, ok := seedCoerceInt(m["minted"]); ok {
		p.Minted = int(n)
	}
	if raw, ok := m["txHashes"].([]any); ok {
		for _, x := range raw {
			if s, ok := x.(string); ok {
				p.TxHashes = append(p.TxHashes, s)
			}
		}
	}
	if raw, ok := m["tokenIds"].([]any); ok {
		for _, x := range raw {
			if n, ok := seedCoerceInt(x); ok {
				p.TokenIds = append(p.TokenIds, uint64(n))
			}
		}
	}
	if p.SlotId == 0 {
		return seedSlotProgress{}, false
	}
	return p, true
}
