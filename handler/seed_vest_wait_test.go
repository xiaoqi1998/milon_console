package handler

import (
	"os"
	"testing"
)

// ==================== 托管领取等待(F6) ====================
// 可领时刻 = createdAt + (startDelaySeconds + 该领取人的 initialPeriodSeconds) × 1000。
// 距可领的差额 ≤ maxWaitSec 就等待后再领,否则照旧延后(重跑再试)。

func TestSeedVestingClaimWaitMs(t *testing.T) {
	now := seedNowMillis()

	// 已可领 → 不等
	if got := seedVestingClaimWaitMs(now-500_000, 120, 60, 240); got != 0 {
		t.Fatalf("已可领不应等待, got %d", got)
	}
	// 还差 100s,在上限内 → 等 100s
	got := seedVestingClaimWaitMs(now-80_000, 120, 60, 240)
	if got < 99_000 || got > 101_000 {
		t.Fatalf("应等待约 100s, got %dms", got)
	}
	// 还差 300s,超上限 240 → 不等(照旧延后)
	if got := seedVestingClaimWaitMs(now, 300, 60, 240); got != 0 {
		t.Fatalf("超上限不应等待, got %d", got)
	}
	// maxWaitSec=0 → 不等
	if got := seedVestingClaimWaitMs(now, 120, 60, 0); got != 0 {
		t.Fatalf("maxWaitSec=0 不应等待, got %d", got)
	}
	// 无 createdAt(旧数据)→ 不等
	if got := seedVestingClaimWaitMs(0, 120, 60, 240); got != 0 {
		t.Fatalf("无 createdAt 不应等待, got %d", got)
	}
	// 恰好等于上限 → 等待
	if got := seedVestingClaimWaitMs(now, 240, 0, 240); got < 239_000 {
		t.Fatalf("等于上限应等待, got %d", got)
	}
}

func TestSeedCatalog_VestClaimMaxWait(t *testing.T) {
	spec := seedActionCatalogEntry(t, "vest.claim")
	p, ok := seedActionParam(spec, "maxWaitSec")
	if !ok || p.Scope != seedScopeRun {
		t.Fatalf("maxWaitSec 须存在且 scope=run: %+v", p)
	}
	if n, ok := seedCoerceInt(p.Default); !ok || n != 240 {
		t.Fatalf("默认应为 240, got %v", p.Default)
	}
	if p.Max == nil || *p.Max != 900 || p.Min == nil || *p.Min != 0 {
		t.Fatalf("边界应为 0..900: %+v", p)
	}
}

// F3:批量转账出资方默认值不得覆盖计划值。
// 目录默认 "admin" 会把管理员余额的 98% 转走(P6:618k → 8,099)。
func TestSeedCatalog_BatchTransferFromEmpty(t *testing.T) {
	spec := seedActionCatalogEntry(t, "tx.batch_transfer")
	p, ok := seedActionParam(spec, "from")
	if !ok {
		t.Fatal("缺 from 参数")
	}
	if s, _ := p.Default.(string); s != "" {
		t.Fatalf("from 默认值须为空串(留空 = 用计划值), got %q", s)
	}
	// 空串在 seedParams.Str 下必须回落计划值
	params := seedParams{"from": ""}
	if got := params.Str("from", "test01"); got != "test01" {
		t.Fatalf("空串应回落计划值 test01, got %q", got)
	}
}

// F8:报告须能反查 gas——铸造/建集合/发证都要带 txHash。
func TestSeedTxHashBackfill_SourcesExist(t *testing.T) {
	// 测试运行时 CWD = handler 包目录,故用同目录相对名。
	src := mustReadFile(t, "seed_actions_steps.go")
	if !containsFold(src, "x.txOk(txHash, fmt.Sprintf(\"补铸") {
		t.Fatal("actTokMint 须回填 txHash")
	}
	if !containsFold(src, "txHash, err := sftFlowCreateSft(") {
		t.Fatal("actSftCreate 须回填 txHash")
	}
	if !containsFold(src, "IssueVcToAccountWithHashes(") {
		t.Fatal("actVcIssue 须用带哈希的发证变体")
	}
}

// mustReadFile 读仓库内文件(测试用;失败即 Fatal)。
func mustReadFile(t *testing.T, rel string) string {
	t.Helper()
	raw, err := os.ReadFile(rel)
	if err != nil {
		t.Fatalf("读 %s 失败: %v", rel, err)
	}
	return string(raw)
}
