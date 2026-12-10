// handler/seed_actions_steps_probe.go
package handler

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"

	"github.com/milon-labs/milon-go-sdk/api"
	"github.com/milon-labs/milon-go-sdk/crypto"
	"github.com/milon-labs/milon-go-sdk/provider"
)

// ==================== 跨域共享辅助:事件提取 / view 探针 ====================
// 新域(staking/dex/commission/funds)的实体 ID(pool_id/market_id/scheme_id/
// order_id)由创建交易的事件携带;此处提供通用提取,不依赖事件 TypeTag
// (批1 实跑校准各域取第几个值,见计划 Task 6)。

// seedEventHex32s 事件数据里全部 32 字节对齐值(B256 池/市场 ID),hex 编码去重。
func seedEventHex32s(events []api.EventEntry) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, ev := range events {
		v := ev.Data.Value
		for i := 0; i+32 <= len(v); i += 32 {
			h := hex.EncodeToString(v[i : i+32])
			if !seen[h] {
				seen[h] = true
				out = append(out, h)
			}
		}
	}
	return out
}

// seedEventU64s 事件数据里全部 8 字节对齐值(u64:scheme_id/order_id/lp_shares/effective_cycle)。
func seedEventU64s(events []api.EventEntry) []uint64 {
	out := []uint64{}
	for _, ev := range events {
		v := ev.Data.Value
		for i := 0; i+8 <= len(v); i += 8 {
			out = append(out, binary.BigEndian.Uint64(v[i:i+8]))
		}
	}
	return out
}

// seedEventAddr0 第一个事件值的头 20 字节按地址解码(collection_address 等)。
func seedEventAddr0(events []api.EventEntry) string {
	for _, ev := range events {
		v := ev.Data.Value
		if len(v) < 20 {
			continue
		}
		if addr, err := crypto.NewAddressFromBytes(v[:20]); err == nil {
			return addr.ToBase58()
		}
	}
	return ""
}

// seedEventEffectiveCycle 从 stake/unstake 事件提取 effective_cycle(审查 K8 校准)。
// 三个调用点曾共用「取全部 u64 的最后一个」:事件尾部追加金额类字段就会取错,
// 拿着金额当 cycle 去 Cancel 会撞 effective_cycle 不匹配。校准假设:
//   - cycle 是小整数;金额(≥ 1<<40,即百万 MIL 级)被排除——质押金额字段
//     无论排前排后都不会再冒充 cycle;
//   - 取最后一个合法值(事件字段追加在尾部);
//   - 全被排除/无事件 → 1(与原兜底一致;cycle=1 的取消失败走「继续正式质押」
//     分支,孤儿 pending 由重跑兜底)。
// 事件结构变化时优先查这里,再校 seedEventU64s 的对齐扫描。
func seedEventEffectiveCycle(events []api.EventEntry) uint64 {
	const amountLike = uint64(1) << 40
	cycle := uint64(1)
	for _, v := range seedEventU64s(events) {
		if v == 0 || v >= amountLike {
			continue
		}
		cycle = v
	}
	return cycle
}

// seedEventsOf 拉取交易事件;失败返回 nil(调用方按「提取不到 → skip/兜底」处理)。
func seedEventsOf(r *seedRunner, txHash string) []api.EventEntry {
	if txHash == "" || r == nil || r.mc == nil {
		return nil
	}
	res, err := r.mc.EventsByTxHash(txHash, nil)
	if err != nil || res == nil || res.BodyEventsByTxHash == nil {
		return nil
	}
	return res.BodyEventsByTxHash.Events
}

// seedViewProbe 单个 view 探针。Required=true 时探不通记失败;
// false 时只把结果记进 data(链端 512 类「无记录」属正常数据形态)。
type seedViewProbe struct {
	Name     string
	Args     provider.Args
	Required bool
}

// probeViews 批量回读:断言返回结构可解码且非链端 Err 载荷。
// 命中 *api.ApiFailure:Required 探针失败;可选探针记 absent。
func (x *seedActCtx) probeViews(app string, probes []seedViewProbe) seedStepOutcome {
	okList, absent := []string{}, []string{}
	for _, p := range probes {
		v, err := flowCallView(x.r.mc, app, p.Name, p.Args)
		switch {
		case err != nil:
			if p.Required {
				return x.failf("view %s.%s: %v", app, p.Name, err)
			}
			absent = append(absent, p.Name)
		case flowViewOK(v):
			okList = append(okList, p.Name)
		default:
			if p.Required {
				return x.failf("view %s.%s 返回链端 Err 载荷", app, p.Name)
			}
			absent = append(absent, p.Name)
		}
	}
	return x.ok(fmt.Sprintf("回读 %d 项(无记录 %d)", len(okList), len(absent)),
		map[string]any{"okViews": okList, "absentViews": absent})
}
