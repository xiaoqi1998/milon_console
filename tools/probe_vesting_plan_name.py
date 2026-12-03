# -*- coding: utf-8 -*-
"""探针:CreateVesting 的"计划名称"(recipients[].name)能否重复。

问题:创建代币经济学(Vesting 释放计划)时,每次的计划名称可以重复吗?

四组对照(金额都为 1,只验证语义,不关心释放):
  A. 同一笔 CreateVesting 内,两个领取人用同一个 name   → 能否创建?
  B. 两笔 CreateVesting,名称/参数全同,仅 start_at_ms 不同(隔 1s)→ 都能创建吗?
  C. 两笔 CreateVesting,含 start_at_ms 在内完全同参       → 第二笔报 539 吗?
  D. name 传空串 / 超长串                                → 是否有校验?

输出 probe_vesting_plan_name_report.json。
"""
import json
import os
import sys
import time

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from verify_vesting import (  # noqa: E402
    post, read, write_tx, wait_tx, now_ms, rpc_chain_head,
    extract_vesting_id, log,
)

OWNER = "22KH61Wc2k7NxC1JeYLw6z3TSy1t"
OWNER_PRIV = "04a87da057634774f4bd9eeb97f0c23c9cbce31ca10aa41ddd5b4141919fc4c5"
OWNER_PUB = "9ee393a2779241c55dc8c7d27299d205b2ac33d374096d6760a6c8ed5db54393"  # ed25519
TOKEN_RES = "3uWcnbu9v5F12D7TRBX3rvepmFcE"  # VRW
USER1 = "3R4xzbWqd5N9VKUUeCvxFHKj5mTv"
USER2 = "3N5H6gX6dpixeVxmyhmWVdPrS5UG"

OUT = os.environ.get("PROBE_PLAN_NAME_OUT", "probe_vesting_plan_name_report.json")
START_OFFSET_MS = 20000


def future_start(extra_ms=0):
    head = (rpc_chain_head() or {}).get("timestampMsecs") or 0
    return max(head, now_ms()) + START_OFFSET_MS + extra_ms


def recipient(addr, name, total=2, initial=1, ip=1, period=1, periods=1):
    # 注意:链上 537 要求 "period and remaining amount must be positive",
    # 即 (total-initial)//periods 必须 > 0,total==initial 会被拒。
    return {"recipient": addr, "name": name, "total_amount": total,
            "initial_period_seconds": ip, "initial_amount": initial,
            "period_seconds": period, "periods": periods}


def create(start_at_ms, recs, tag):
    """返回 (响应, vesting_id 或 None)。start 过期自动顺延重试。"""
    for attempt in range(1, 4):
        r, txh = write_tx("CreateVesting", {
            "creator": OWNER, "token": TOKEN_RES,
            "start_at_ms": start_at_ms, "recipients": recs},
            OWNER, OWNER_PRIV, OWNER_PUB)
        msg = json.dumps(r, ensure_ascii=False)
        if r.get("success"):
            w = wait_tx(txh)
            vid = extract_vesting_id(w)
            log(f"[{tag}] ✅ 创建成功 tx={txh[:14]}… vesting_id={vid}")
            return {"ok": True, "resp": r, "tx": txh, "vesting_id": vid,
                    "start_at_ms": start_at_ms, "event": "VestingCreated"}
        if "start is in the past" in msg and attempt < 3:
            start_at_ms = future_start()
            log(f"[{tag}] ⚠ start 过期,顺延到 {start_at_ms} 重试#{attempt}")
            continue
        log(f"[{tag}] ❌ 失败: {msg[:220]}")
        return {"ok": False, "resp": r, "start_at_ms": start_at_ms}
    return {"ok": False, "resp": r, "start_at_ms": start_at_ms}


def main():
    results = {"owner": OWNER, "token": TOKEN_RES, "cases": {}}
    bal = read("BalanceOf", {"token": TOKEN_RES, "account": OWNER})
    log(f"VRW 余额 = {bal}")
    results["ownerBalance"] = bal

    # ---------- A. 同一笔内 name 重复 ----------
    log("=== A. 同一笔 CreateVesting 内两个领取人同名 ===")
    start_a = future_start()
    a = create(start_a, [recipient(USER1, "same-plan-name"),
                         recipient(USER2, "same-plan-name")], "A")
    results["cases"]["A_same_name_in_one_tx"] = a
    if a.get("vesting_id"):
        info = read("VestingInfo", {"vesting_id": a["vesting_id"]})
        names = [r.get("name") for r in (info or {}).get("recipients") or []]
        results["cases"]["A_onchain_names"] = names
        log(f"[A] 链上回读 names={names}")

    # ---------- B. 跨交易同名(仅 start 不同) ----------
    log("=== B. 两笔交易同名同参,仅 start_at_ms 不同 ===")
    start_b1 = future_start(4000)
    b1 = create(start_b1, [recipient(USER1, "cross-tx-name")], "B1")
    start_b2 = future_start(9000)
    b2 = create(start_b2, [recipient(USER1, "cross-tx-name")], "B2")
    results["cases"]["B_cross_tx_same_name"] = {"first": b1, "second": b2}
    if b1.get("vesting_id") and b2.get("vesting_id"):
        results["cases"]["B_distinct_ids"] = b1["vesting_id"] != b2["vesting_id"]
        log(f"[B] 两次 vesting_id 是否不同: {results['cases']['B_distinct_ids']}")

    # ---------- C. 完全同参(含 start) ----------
    log("=== C. 两笔完全同参(含 start_at_ms),测 539 ===")
    start_c = future_start(14000)
    c1 = create(start_c, [recipient(USER1, "exact-dup")], "C1")
    c2 = create(start_c, [recipient(USER1, "exact-dup")], "C2")
    results["cases"]["C_exact_duplicate"] = {"first": c1, "second": c2}
    code2 = None
    msg2 = json.dumps(c2.get("resp") or {}, ensure_ascii=False)
    for cand in ("539", "VestingAlreadyExists"):
        if cand in msg2:
            code2 = cand
    results["cases"]["C_second_error_marker"] = code2 or "none"
    log(f"[C] 第二笔错误标记: {code2 or '无(两次都成功)'}")

    # ---------- D. name 边界 ----------
    log("=== D. name 空串 / 超长 ===")
    start_d = future_start(19000)
    d1 = create(start_d, [recipient(USER1, "")], "D1-empty")
    start_d2 = future_start(24000)
    long_name = "x" * 200
    d2 = create(start_d2, [recipient(USER2, long_name)], "D2-长200")
    results["cases"]["D_name_bounds"] = {"empty": d1, "long200": d2}
    if d1.get("vesting_id"):
        info = read("VestingInfo", {"vesting_id": d1["vesting_id"]})
        results["cases"]["D_empty_onchain_name"] = [
            r.get("name") for r in (info or {}).get("recipients") or []]

    json.dump(results, open(OUT, "w", encoding="utf-8"), ensure_ascii=False, indent=1)
    log(f"报告已写 {OUT}")


if __name__ == "__main__":
    main()
