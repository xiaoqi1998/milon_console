package handler

// ==================== 体检中心:L3 vesting 独立 oracle ====================
// 公式移植自 tools/vesting_oracle.py(2026-11-04 devNet 探针实测 + 2026-11-05 补测):
//
//	e = now - start - initial_period_seconds*1000   // 首释是 cliff: 到 start+initial 才放首释
//	e < 0  -> 0
//	e >= 0 -> initial + per × min(periods, e // (period_seconds*1000))
//	per = (total - initial) // periods                // 不整除时末期吸收余数,累计封顶 total
//
// 用于 L3 不变量:链上 VestingClaimable 必须落在 oracle 的时钟容差窗口内。

// vestingSchedule 单个领款人的释放计划(最小单位)。
type vestingSchedule struct {
	TotalAmount       uint64
	InitialAmount     uint64
	InitialPeriodSecs int64
	PeriodSecs        int64
	Periods           int64
}

// vestingPerPeriod 每期固定释放量 = floor((total-initial)/periods);非法定义返回 0。
func vestingPerPeriod(s vestingSchedule) uint64 {
	if s.Periods <= 0 || s.PeriodSecs <= 0 || s.TotalAmount < s.InitialAmount {
		return 0
	}
	return (s.TotalAmount - s.InitialAmount) / uint64(s.Periods)
}

// vestingClaimableAt 到 nowMs 时刻的累计应释放量(不含已领取);对应 oracle.cumulative。
func vestingClaimableAt(s vestingSchedule, startMs, nowMs int64) uint64 {
	if s.Periods <= 0 || s.PeriodSecs <= 0 || s.TotalAmount < s.InitialAmount {
		return 0
	}
	e := nowMs - startMs - s.InitialPeriodSecs*1000
	if e < 0 {
		return 0
	}
	tranches := e / (s.PeriodSecs * 1000)
	if tranches >= s.Periods {
		return s.TotalAmount
	}
	per := (s.TotalAmount - s.InitialAmount) / uint64(s.Periods)
	return s.InitialAmount + per*uint64(tranches)
}

// vestingOracleClaimable 当前可领 = max(0, 累计应放 - 已领)。
func vestingOracleClaimable(s vestingSchedule, startMs, nowMs int64, claimed uint64) uint64 {
	cum := vestingClaimableAt(s, startMs, nowMs)
	if cum <= claimed {
		return 0
	}
	return cum - claimed
}
