# -*- coding: utf-8 -*-
"""vesting_oracle 的 TDD 测试(红→绿→重构)。

期望值来源:2026-11-04 devNet 探针实测语义(vesting_probe_report.json):
  claimable(now):
    e = now - start - initial_period_seconds
    e < 0              -> 0                      (首释是 cliff:start 不放款)
    e >= 0             -> initial + per × min(periods, e // period_seconds)
    per = (total - initial) / periods             (定义须整除自洽)
"""
import os
import sys

import pytest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

from vesting_oracle import VestingSchedule, validate_recipient  # noqa: E402

S = 1000  # 毫秒/秒
T0 = 1_793_783_478_833  # 探针实测 start_at_ms,仅作任意基准

# 探针三组真实参数(与 vesting_probe_report.json 的 recipients 一致)
R1 = VestingSchedule(total_amount=250, initial_amount=10,
                     initial_period_seconds=5, period_seconds=3, periods=8)
R2 = VestingSchedule(total_amount=100, initial_amount=0,
                     initial_period_seconds=2, period_seconds=4, periods=25)
R3 = VestingSchedule(total_amount=60, initial_amount=10,
                     initial_period_seconds=0, period_seconds=10, periods=5)


class TestCumulativeReleaseFormula:
    """cumulative(start, now):到 now 时刻累计应释放量(oracle 核心公式)。"""

    def test_before_start_releases_zero(self):
        assert R1.cumulative(T0, T0 - 1) == 0

    def test_cliff_period_is_strictly_before_first_release(self):
        # e = 4.999s < 0? no — e = now-start-5s, 首释前 1ms 仍为 0
        assert R1.cumulative(T0, T0 + 5 * S - 1) == 0

    def test_cliff_boundary_releases_initial_exactly(self):
        # e = 0 整点:首释 initial(边界含端点)
        assert R1.cumulative(T0, T0 + 5 * S) == 10

    def test_mid_period_floors_to_previous_tranche(self):
        # e = 2.999s:⌊2999/3000⌋ = 0 → 只有首释
        assert R1.cumulative(T0, T0 + 5 * S + 3 * S - 1) == 10

    def test_period_boundary_inclusive_releases_next_tranche(self):
        # e = 3s 整点:第 1 期到账
        assert R1.cumulative(T0, T0 + 5 * S + 3 * S) == 10 + 30

    def test_full_schedule_reaches_total(self):
        # e = periods×period = 24s:全部释放 10+30×8 = 250
        assert R1.cumulative(T0, T0 + 5 * S + 24 * S) == 250

    def test_saturates_beyond_schedule(self):
        # 超期不再增长(不能超发)
        assert R1.cumulative(T0, T0 + 1000 * S) == 250

    def test_zero_initial_first_tranche_after_one_period(self):
        # 零首释:cliff 处放 0,第一期在 e = period 处
        assert R2.cumulative(T0, T0 + 2 * S) == 0
        assert R2.cumulative(T0, T0 + 2 * S + 4 * S) == 4

    def test_zero_cliff_initial_releases_at_start(self):
        # 零 cliff:start 整点即放首释
        assert R3.cumulative(T0, T0) == 10
        assert R3.cumulative(T0, T0 + 10 * S) == 20

    def test_probe_final_states_match_report(self):
        # 报告最后一行采样(t=+32.9s,本地钟)实测:R1=250、R2=28、R3=40
        now = T0 + 32_900
        assert R1.cumulative(T0, now) == 250
        assert R2.cumulative(T0, now) == 28
        assert R3.cumulative(T0, now) == 40

    def test_nondivisible_last_tranche_absorbs_remainder(self):
        # 2026-11-04 实测(P1-nondiv):total=100/initial=10/periods=7 不整除,
        # 每期固定 floor(90/7)=12,末期补余数 → 跳变 22,34,46,58,70,82,100
        sch = VestingSchedule(total_amount=100, initial_amount=10,
                              initial_period_seconds=2, period_seconds=2, periods=7)
        t = T0 + 2 * S  # e=0:首释
        assert sch.cumulative(T0, t) == 10
        expected = [22, 34, 46, 58, 70, 82, 100]
        for k, exp in enumerate(expected, start=1):
            assert sch.cumulative(T0, t + k * 2 * S) == exp, f"period {k}"

    def test_nondivisible_full_release_equals_total(self):
        sch = VestingSchedule(total_amount=100, initial_amount=10,
                              initial_period_seconds=2, period_seconds=2, periods=7)
        # 放满后必须恰好 total,不允许余数滞留(代币经济学:超发/滞留风险)
        assert sch.cumulative(T0, T0 + 1000 * S) == 100


class TestClaimableAfterClaim:
    """claimable(start, now, claimed):当前可领 = 累计应放 − 已领,下限 0。"""

    def test_claimable_is_cumulative_minus_claimed(self):
        now = T0 + 5 * S + 3 * S  # 累计 40
        assert R1.claimable(T0, now, claimed=10) == 30

    def test_claimable_zero_when_fully_claimed(self):
        now = T0 + 5 * S + 3 * S  # 累计 40
        assert R1.claimable(T0, now, claimed=40) == 0

    def test_claimable_never_negative_on_overclaim(self):
        # 已领超过应放(不该发生,但 oracle 不能返回负数)
        now = T0 + 5 * S
        assert R1.claimable(T0, now, claimed=999) == 0


class TestValidateRecipient:
    """validate_recipient:镜像链上 537 InvalidVestingDefinition 定义自洽校验。"""

    def test_valid_schedule_passes(self):
        validate_recipient(R1)  # 不抛异常即通过

    def test_rejects_zero_periods(self):
        bad = VestingSchedule(total_amount=100, initial_amount=100,
                              initial_period_seconds=5, period_seconds=3, periods=0)
        with pytest.raises(ValueError):
            validate_recipient(bad)

    def test_rejects_zero_period_seconds(self):
        bad = VestingSchedule(total_amount=100, initial_amount=100,
                              initial_period_seconds=5, period_seconds=0, periods=1)
        with pytest.raises(ValueError):
            validate_recipient(bad)

    def test_rejects_initial_exceeding_total(self):
        bad = VestingSchedule(total_amount=100, initial_amount=101,
                              initial_period_seconds=5, period_seconds=3, periods=1)
        with pytest.raises(ValueError):
            validate_recipient(bad)

    def test_nondivisible_is_valid_onchain(self):
        # 实测:链接受不整除定义(100-10)/7,余数末期补——537 不拦取整
        validate_recipient(VestingSchedule(total_amount=100, initial_amount=10,
                                           initial_period_seconds=2,
                                           period_seconds=2, periods=7))

    def test_zero_initial_and_zero_cliff_are_valid(self):
        # 探针 R2(零首释)/ R3(零 cliff)均被链接受
        validate_recipient(R2)
        validate_recipient(R3)

    def test_rejects_zero_per_period_initial_equals_total(self):
        # 2026-11-05 实测:total==initial(首释即全部释放)被 537 拒,
        # 报 "period and remaining amount must be positive"
        bad = VestingSchedule(total_amount=10, initial_amount=10,
                              initial_period_seconds=1, period_seconds=1, periods=1)
        with pytest.raises(ValueError):
            validate_recipient(bad)

    def test_rejects_zero_per_period_periods_too_large(self):
        # 2026-11-05 实测:(total−initial)//periods == 0 同样被 537 拒
        bad = VestingSchedule(total_amount=10, initial_amount=10,
                              initial_period_seconds=1, period_seconds=1, periods=100)
        with pytest.raises(ValueError):
            validate_recipient(bad)

    def test_minimal_per_period_one_is_valid(self):
        # 2026-11-05 实测:total=11, initial=10, periods=1 → per=1,链接受
        validate_recipient(VestingSchedule(total_amount=11, initial_amount=10,
                                           initial_period_seconds=1,
                                           period_seconds=1, periods=1))
