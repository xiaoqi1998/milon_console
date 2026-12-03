# -*- coding: utf-8 -*-
"""Vesting 释放期望值计算(独立 oracle)。

公式来源:2026-11-04 devNet 探针实测(vesting_probe_report.json)反推:
    e = now - start - initial_period_seconds        # 首释是 cliff:start 不放款
    e < 0  -> 0
    e >= 0 -> initial + per × min(periods, e // period_seconds)   [放满=total]
    per = (total - initial) // periods               # 不整除时末期吸收余数(2026-11-04 实测)
"""
from dataclasses import dataclass


@dataclass(frozen=True)
class VestingSchedule:
    total_amount: int
    initial_amount: int
    initial_period_seconds: int
    period_seconds: int
    periods: int

    @property
    def per_period(self) -> int:
        """每期固定量 = ⌊(total−initial)/periods⌋(不整除时末期吸收余数)。"""
        return (self.total_amount - self.initial_amount) // self.periods

    def cumulative(self, start_at_ms: int, now_ms: int) -> int:
        """到 now_ms 时刻累计应释放量(最小单位),不含已领取状态。

        实测语义(2026-11-04 devNet):不整除时每期固定 per,
        末期补余数使累计恰好等于 total——余数不滞留、不超发。
        """
        e = now_ms - start_at_ms - self.initial_period_seconds * 1000
        if e < 0:
            return 0
        tranches = min(self.periods, e // (self.period_seconds * 1000))
        if tranches >= self.periods:
            return self.total_amount
        return self.initial_amount + self.per_period * tranches

    def claimable(self, start_at_ms: int, now_ms: int, claimed: int) -> int:
        """当前可领 = 累计应放 − 已领,下限 0。"""
        return max(0, self.cumulative(start_at_ms, now_ms) - claimed)


def validate_recipient(r: VestingSchedule) -> None:
    """镜像链上 537 InvalidVestingDefinition 校验(实测范围),违规抛 ValueError。

    实测:不整除定义被链接受(末期吸收余数),537 拦
    periods=0 / period_seconds=0 / initial∉[0,total] / start 在过去 /
    (total−initial)//periods == 0(报 "period and remaining amount must be positive")。
    最后一条是 2026-11-05 补测:total==initial(首释即全部释放)与
    periods 过大导致 per 取整为 0,都会被拒。
    (start 与 name 不属于单行定义,由调用方各自校验。)
    """
    if r.periods <= 0:
        raise ValueError("periods must be > 0")
    if r.period_seconds <= 0:
        raise ValueError("period_seconds must be > 0")
    if not (0 <= r.initial_amount <= r.total_amount):
        raise ValueError("initial_amount must be in [0, total_amount]")
    if r.per_period <= 0:
        raise ValueError("per_period must be > 0 (period and remaining amount must be positive)")
