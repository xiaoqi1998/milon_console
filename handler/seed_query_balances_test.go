package handler

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// ==================== tok.mint 余额查询并发化(2026-12-08 实跑瓶颈) ====================
// 实测:单次 token.BalanceOf view 约 557ms,tok.mint 每个代币要串行查 ~105 个
// 持有人余额 = 58 秒,18 个代币累计 17 分钟纯查询 —— 远高于链上交易本身。
// 这些查询互不依赖且只读,可以并发。实现见 seed_query_balances.go。

func TestSeedQueryBalances_SameAsSerial(t *testing.T) {
	addrs := []string{"a1", "a2", "a3", "a4", "a5", "a6", "a7", "a8"}
	want := map[string]uint64{"a1": 1, "a2": 2, "a3": 3, "a4": 4, "a5": 5, "a6": 6, "a7": 7, "a8": 8}
	probe := func(a string) (uint64, error) { return want[a], nil }

	got, err := seedQueryBalances(addrs, 4, probe)
	if err != nil {
		t.Fatalf("不应出错: %v", err)
	}
	if len(got) != len(want) {
		t.Fatalf("结果数 %d, want %d", len(got), len(want))
	}
	for a, w := range want {
		if got[a] != w {
			t.Errorf("%s = %d, want %d", a, got[a], w)
		}
	}
}

func TestSeedQueryBalances_Empty(t *testing.T) {
	got, err := seedQueryBalances(nil, 8, func(string) (uint64, error) { return 0, nil })
	if err != nil || len(got) != 0 {
		t.Fatalf("空输入应返回空 map 且无错, got %v / %v", got, err)
	}
}

// 任一查询出错 → 整体报错(不猜余额:对账失败时猜 0 会导致重复铸造)。
func TestSeedQueryBalances_PropagatesError(t *testing.T) {
	boom := errors.New("view failed")
	got, err := seedQueryBalances([]string{"a1", "a2", "a3"},
		3, func(a string) (uint64, error) {
			if a == "a2" {
				return 0, boom
			}
			return 1, nil
		})
	if err == nil {
		t.Fatal("应报错")
	}
	if !errors.Is(err, boom) {
		t.Fatalf("应返回原始错误, got %v", err)
	}
	if got != nil {
		t.Fatalf("出错时不得返回部分结果(会漏铸), got %v", got)
	}
}

// 并发度生效:同时在跑的查询数不得超过上限。
func TestSeedQueryBalances_RespectsConcurrency(t *testing.T) {
	var cur, peak atomic.Int64
	// 用 channel 屏障制造真实并发窗口:每个查询进来后等满 5 个再放行,
	// 这样只有真并发才能通过(串行会永久阻塞 → 超时)。
	gate := make(chan struct{})
	var arrived atomic.Int64
	probe := func(string) (uint64, error) {
		n := cur.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		if arrived.Add(1) == 5 {
			close(gate) // 第 5 个到达 → 全部放行
		}
		select {
		case <-gate:
		case <-time.After(3 * time.Second):
			// 串行实现会走到这里
		}
		cur.Add(-1)
		return 1, nil
	}
	addrs := make([]string, 20)
	for i := range addrs {
		addrs[i] = fmt.Sprintf("a%d", i)
	}
	if _, err := seedQueryBalances(addrs, 5, probe); err != nil {
		t.Fatal(err)
	}
	if peak.Load() > 5 {
		t.Fatalf("峰值并发 %d 超过上限 5", peak.Load())
	}
	if peak.Load() < 5 {
		t.Fatalf("应真的并发(峰值 %d, 期望达到上限 5)", peak.Load())
	}
}

// 并发度非法值夹取:0 / 负数 → 1;超总数 → 总数。
func TestSeedQueryBalances_ClampsConcurrency(t *testing.T) {
	addrs := []string{"a1", "a2", "a3"}
	for _, c := range []int{0, -1} {
		got, err := seedQueryBalances(addrs, c, func(string) (uint64, error) { return 7, nil })
		if err != nil || len(got) != 3 {
			t.Fatalf("concurrency=%d 应夹到 1 且正常返回, got %v / %v", c, got, err)
		}
	}
	got, err := seedQueryBalances(addrs, 999, func(string) (uint64, error) { return 7, nil })
	if err != nil || len(got) != 3 {
		t.Fatalf("concurrency 超总数应夹住, got %v / %v", got, err)
	}
}

// 每个地址恰好查一次(不重不漏)。
func TestSeedQueryBalances_QueriesEachOnce(t *testing.T) {
	var mu sync.Mutex
	seen := map[string]int{}
	_, err := seedQueryBalances([]string{"x", "y", "z"}, 3, func(a string) (uint64, error) {
		mu.Lock()
		seen[a]++
		mu.Unlock()
		return 1, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []string{"x", "y", "z"} {
		if seen[a] != 1 {
			t.Errorf("%s 查询 %d 次, want 1", a, seen[a])
		}
	}
}

// actTokMint 须走并发查询(防止有人改回串行)。
func TestActTokMint_UsesConcurrentQuery(t *testing.T) {
	src := mustReadFile(t, "seed_actions_steps.go")
	if !containsFold(src, "seedQueryBalances(") {
		t.Fatal("actTokMint 须用 seedQueryBalances 并发查余额")
	}
}
