package handler

import (
	"sync"
	"sync/atomic"
)

// ==================== 只读余额查询并发化(2026-12-08 实跑瓶颈) ====================
// 实测:单次 token.BalanceOf view 约 557ms,而 tok.mint 每个代币要串行查
// ~105 个持有人余额 = 58 秒,18 个代币累计约 17 分钟纯查询 —— 远高于链上交易本身。
//
// 这些查询互不依赖且**只读**,可以并发。注意:全局约束「不做并发提交」针对的是
// 写交易(并发 submit 会撞 verify queue full / 重复执行),只读 view 不受影响。

// seedBalanceProbe 余额查询函数(便于单测注入)。
type seedBalanceProbe func(addr string) (uint64, error)

// seedQueryBalances 并发查询多个地址的余额,返回 addr → 余额。
//   - 并发度有上限(避免打爆节点 view 队列);
//   - 任一查询出错 → 整体返回错误且不返回部分结果:
//     对账失败时猜余额会导致「该补的没补」或「重复铸造」,宁可整步失败;
//   - 结果与串行完全一致(与查询顺序无关)。
func seedQueryBalances(addrs []string, concurrency int, probe seedBalanceProbe) (map[string]uint64, error) {
	out := make(map[string]uint64, len(addrs))
	if len(addrs) == 0 {
		return out, nil
	}
	if concurrency < 1 {
		concurrency = 1
	}
	if concurrency > len(addrs) {
		concurrency = len(addrs)
	}

	var mu sync.Mutex
	var firstErr error
	var failed atomic.Bool
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup

	for _, addr := range addrs {
		wg.Add(1)
		go func(a string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if failed.Load() {
				return
			}
			bal, err := probe(a)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if firstErr == nil {
					firstErr = err
					failed.Store(true)
				}
				return
			}
			out[a] = bal
		}(addr)
	}
	wg.Wait()

	if firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

// seedBalanceQueryConcurrency 只读余额查询的并发度。
// 20 是实测折中:单次 view 约 557ms,20 并发把 105 个查询从 58 秒压到约 3 秒,
// 同时不至于打爆节点 view 队列(链端 verify queue full 是写提交才有的问题,
// view 只读,但仍留余量)。
const seedBalanceQueryConcurrency = 20

// seedMapKeys 取 map 的键(顺序不保证;调用方不依赖顺序)。
func seedMapKeys(m map[string]uint64) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
