package handler

import (
	"testing"
	"time"
)

// ==================== 轮询器判定与周期(2026-12-17) ====================

// TestSeedAutoNeedFirst 重置 / 未消费的 pending / 本链无数据,任一成立即需首次生成。
// pending 优先于 hasSeedData:新链创世若给 admin 预分了余额,余额兜底会把
// hasSeedData 判成 true,此时仍须按 pending 造数(否则永远不造)。
func TestSeedAutoNeedFirst(t *testing.T) {
	cases := []struct {
		name                        string
		reset, pending, hasSeedData bool
		want                        bool
	}{
		{"检测到重置", true, false, true, true},
		{"pending 未消费(本链已有数据也要造)", false, true, true, true},
		{"本链无数据", false, false, false, true},
		{"数据就绪且无 pending", false, false, true, false},
	}
	for _, c := range cases {
		if got := seedAutoNeedFirst(c.reset, c.pending, c.hasSeedData); got != c.want {
			t.Fatalf("%s: seedAutoNeedFirst(%v,%v,%v)=%v, want %v",
				c.name, c.reset, c.pending, c.hasSeedData, got, c.want)
		}
	}
}

// TestSeedChainPollInterval_Default 默认 1 分钟(原 10 分钟,创世后空窗太长)。
func TestSeedChainPollInterval_Default(t *testing.T) {
	t.Setenv("SEED_CHAIN_POLL_INTERVAL", "")
	if got := seedChainPollInterval(); got != time.Minute {
		t.Fatalf("默认应为 1 分钟, got %v", got)
	}
}

// TestSeedChainPollInterval_EnvOverride 环境变量覆盖。
func TestSeedChainPollInterval_EnvOverride(t *testing.T) {
	t.Setenv("SEED_CHAIN_POLL_INTERVAL", "30s")
	if got := seedChainPollInterval(); got != 30*time.Second {
		t.Fatalf("env 应生效, got %v", got)
	}
}

// TestSeedChainPollInterval_InvalidFallsBack 非法值 / 非正数一律回落默认。
func TestSeedChainPollInterval_InvalidFallsBack(t *testing.T) {
	for _, v := range []string{"abc", "0", "-5m", "10"} {
		t.Setenv("SEED_CHAIN_POLL_INTERVAL", v)
		if got := seedChainPollInterval(); got != time.Minute {
			t.Fatalf("非法值 %q 应回落默认 1 分钟, got %v", v, got)
		}
	}
}
