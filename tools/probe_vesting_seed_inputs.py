# -*- coding: utf-8 -*-
"""探针 2:确定 vesting_id / seed 的派生输入(539 的触发条件)。

已知(探针 1):
  - 同笔内 name 可重复,跨交易 name 可重复(start 不同 → 不同 vesting_id)
  - start_at_ms 及其余参数全同 → 第二笔 539 "vesting id already used"

本轮细分:固定 start_at_ms,逐项改一个输入,看是否 539:
  E1 name 不同、其余同        → name 参与 seed?
  E2 total/initial 不同、其余同
  E3 领取人地址不同、其余同
  E4 recipients 顺序调换
  E5 periods 不同
每次都用全新 start(除同一组内),避免互相污染。

输出 probe_vesting_seed_inputs_report.json。
"""
import json
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from verify_vesting import (  # noqa: E402
    read, write_tx, wait_tx, now_ms, rpc_chain_head,
    extract_vesting_id, log,
)
from probe_vesting_plan_name import (  # noqa: E402
    OWNER, OWNER_PRIV, OWNER_PUB, TOKEN_RES, USER1, USER2,
)

OUT = os.environ.get("PROBE_SEED_OUT", "probe_vesting_seed_inputs_report.json")
# 每次实验间隔 60s,确保不同组之间 start 唯一
GAP_MS = 60000


def future_start(extra_ms=0):
    head = (rpc_chain_head() or {}).get("timestampMsecs") or 0
    return max(head, now_ms()) + 30000 + extra_ms


def rec(addr, name, total=100, initial=10, ip=1, period=1, periods=90):
    # (total-initial)//periods = 1 > 0,满足 537 的 "period amount must be positive"
    return {"recipient": addr, "name": name, "total_amount": total,
            "initial_period_seconds": ip, "initial_amount": initial,
            "period_seconds": period, "periods": periods}


def attempt(start_at_ms, recs, tag):
    r, txh = write_tx("CreateVesting", {
        "creator": OWNER, "token": TOKEN_RES,
        "start_at_ms": start_at_ms, "recipients": recs},
        OWNER, OWNER_PRIV, OWNER_PUB)
    body = json.dumps(r, ensure_ascii=False)
    if r.get("success"):
        vid = extract_vesting_id(wait_tx(txh))
        log(f"[{tag}] ✅ vesting_id={vid}")
        return {"ok": True, "vesting_id": vid}
    code = None
    for c in (539, 537):
        if f"code: {c}" in body:
            code = c
    log(f"[{tag}] ❌ code={code} {body[:150]}")
    return {"ok": False, "code": code, "resp": body[:300]}


def main():
    out = {"cases": {}}
    base_start = future_start()

    log("=== E1 固定 start,仅改 name ===")
    a = attempt(base_start, [rec(USER1, "E1-a")], "E1-first")
    b = attempt(base_start, [rec(USER1, "E1-b")], "E1-name-diff")
    out["cases"]["E1_name_diff_only"] = {"first": a, "second": b}

    log("=== E2 固定 start,仅改金额 ===")
    s = future_start(GAP_MS)
    a = attempt(s, [rec(USER1, "E2")], "E2-first")
    b = attempt(s, [rec(USER1, "E2", total=200, initial=10, periods=190)], "E2-amount-diff")
    out["cases"]["E2_amount_diff_only"] = {"first": a, "second": b}

    log("=== E3 固定 start,仅改领取人地址 ===")
    s = future_start(GAP_MS * 2)
    a = attempt(s, [rec(USER1, "E3")], "E3-first")
    b = attempt(s, [rec(USER2, "E3")], "E3-recipient-diff")
    out["cases"]["E3_recipient_diff_only"] = {"first": a, "second": b}

    log("=== E4 固定 start,领取人顺序调换 ===")
    s = future_start(GAP_MS * 3)
    a = attempt(s, [rec(USER1, "E4-1"), rec(USER2, "E4-2")], "E4-ab")
    b = attempt(s, [rec(USER2, "E4-2"), rec(USER1, "E4-1")], "E4-ba")
    out["cases"]["E4_order_swapped"] = {"ab": a, "ba": b}

    log("=== E5 固定 start,仅改 periods ===")
    s = future_start(GAP_MS * 4)
    a = attempt(s, [rec(USER1, "E5", periods=90)], "E5-first")
    b = attempt(s, [rec(USER1, "E5", periods=45, total=55, initial=10)], "E5-periods-diff")
    out["cases"]["E5_periods_diff_only"] = {"first": a, "second": b}

    json.dump(out, open(OUT, "w", encoding="utf-8"), ensure_ascii=False, indent=1)
    log(f"报告已写 {OUT}")


if __name__ == "__main__":
    main()
