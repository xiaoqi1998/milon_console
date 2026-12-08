package handler

// ==================== 托管领取等待(F6) ====================
// 可领时刻 = createdAt + (startDelaySeconds + 该领取人的 initialPeriodSeconds) × 1000。
// 距可领的差额 ≤ maxWaitSec 就等待后再领;超出上限或无 createdAt(旧数据)则不等,
// 照旧由链端 541 判「延后」,重跑再试。

// seedVestingClaimWaitMs 距可领时刻的毫秒数;不需要等(或不该等)返回 0。
func seedVestingClaimWaitMs(createdAtMs int64, startDelaySec, initialPeriodSec uint64, maxWaitSec int64) int64 {
	if createdAtMs <= 0 || maxWaitSec <= 0 {
		return 0
	}
	ready := createdAtMs + int64(startDelaySec+initialPeriodSec)*1000
	wait := ready - seedNowMillis()
	if wait <= 0 {
		return 0
	}
	if wait > maxWaitSec*1000 {
		return 0
	}
	return wait
}
