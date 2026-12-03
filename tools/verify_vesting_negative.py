# -*- coding: utf-8 -*-
"""vesting 负例批次(验证计划第 5 步):镜像链上错误码。

  537 InvalidVestingDefinition:定义不自洽(不整除/期数0/周期0/首释超总额/start 过去)
  538 VestingNotFound:查询/领取不存在的 vesting_id
  539 VestingAlreadyExists:同 seed 重复创建
  540 VestingNotEligible:非名单地址领取
  541 VestingNothingClaimable:当前无可领(用已领完的 vesting 触发)
输出 vesting_negative_report.json。全部为无状态读/预检,除 539 与 541 需真实交易。
"""
import json
import os
import sys
import time
import urllib.request

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from verify_vesting import (  # noqa: E402
    OWNER_ADDR, OWNER_PRIV, OWNER_PUB, TOKEN,
    create_vesting, write_tx, wait_tx, now_ms, rpc_chain_head,
    read, post, log, balance_of,
)
from vesting_oracle import VestingSchedule  # noqa: E402

OUT = os.environ.get("VESTING_NEG_OUT", "vesting_negative_report.json")
START_OFFSET_MS = 25000

USER1 = "3R4xzbWqd5N9VKUUeCvxFHKj5mTv"
USER1_PRIV = "a99c88faeef71e81f1231b16c363dcbf220876d86d21f7439de45070c5ae3a65"
USER1_PUB = "023a6fd8da2286dda41c2ea41359e9ba2c1340e0ddb4cc3777886805415d58f123"
USER2 = "3N5H6gX6dpixeVxmyhmWVdPrS5UG"
USER2_PRIV = "024561877e344df2d803298897098b85cd493d7bd77ce6e2b184b07206f47e51"
USER2_PUB = "02b00eb621cd79a9ed8cc7640a55c1e5f44b5720f43f8784b2012f1c8b25aea408"


def expect_error(name, resp, code):
    """断言响应含指定链上错误码。"""
    body = json.dumps(resp, ensure_ascii=False)
    ok = f"code: {code}" in body or f'"code":{code}' in body or f"Code:{code}" in body \
        or f'"Code": {code}' in body or f"code: {code}" in body
    # TxFailurePayload { code: NNN } 形态
    ok = ok or f"code: {code}," in body or f"code: {code} " in body
    result.append({"case": name, "expectCode": code, "ok": ok,
                   "resp": body[:250]})
    log(f"  {'✅' if ok else '❌'} {name}: expect {code}")
    return ok


def raw_create(start_at_ms, recipients):
    """裸 CreateVesting 调用(不经 oracle 预检),返回响应 dict。"""
    args_recipients = []
    for r in recipients:
        args_recipients.append(r)
    return post("/api/write", {
        "appName": "token", "methodName": "CreateVesting",
        "args": {"creator": OWNER_ADDR, "token": TOKEN,
                 "start_at_ms": start_at_ms, "recipients": args_recipients},
        "paymentMode": "unified_payer_all",
        "payerAddress": OWNER_ADDR, "payerPrivateKey": OWNER_PRIV,
        "signatureMode": {"type": "pubkey", "publicKey": OWNER_PUB}},
        timeout=120)


def base_recipient(**over):
    r = {"recipient": USER1, "name": "neg", "total_amount": 100,
         "initial_period_seconds": 2, "initial_amount": 10,
         "period_seconds": 3, "periods": 30}
    r.update(over)
    return r


def main():
    global result
    result = []
    future = max((rpc_chain_head() or {}).get("timestampMsecs") or 0, now_ms()) + START_OFFSET_MS

    log("负例 1:537 定义不自洽")
    expect_error("537 不整除(initial+periods×per≠total)",
                 raw_create(future, [base_recipient(total_amount=100, initial_amount=10,
                                                    periods=7)]), 537)
    expect_error("537 periods=0",
                 raw_create(future, [base_recipient(periods=0)]), 537)
    expect_error("537 period_seconds=0",
                 raw_create(future, [base_recipient(period_seconds=0)]), 537)
    expect_error("537 initial>total",
                 raw_create(future, [base_recipient(initial_amount=101, total_amount=100)]), 537)
    expect_error("537 start 在过去",
                 raw_create(now_ms() - 60000, [base_recipient()]), 537)

    log("负例 2:538 VestingNotFound")
    fake_vid = "11111111111111111111"  # 不存在的 vesting(全 1 地址)
    expect_error("538 VestingInfo 不存在",
                 post("/api/read", {"appName": "token", "methodName": "VestingInfo",
                                    "args": {"vesting_id": fake_vid}}), 538)
    r, _ = write_tx("ClaimVesting", {"claimant": USER1, "vesting_id": fake_vid},
                    USER1, USER1_PRIV, USER1_PUB)
    expect_error("538 ClaimVesting 不存在", r, 538)

    log("负例 3:539 VestingAlreadyExists(同 seed)")
    # seed 由 creator+token+start_at_ms 等派生:同参数连续创建两次
    rec = [base_recipient()]
    r1 = raw_create(future + 5000, rec)
    ok1 = r1.get("success")
    r2 = raw_create(future + 5000, rec)
    expect_error("539 重复创建", r2, 539)

    log("负例 4:540 VestingNotEligible(非名单领取)")
    if ok1:
        # r1 的 vesting 需要从事件取 id
        import verify_vesting as vv
        txh = (r1.get("data") or {}).get("txHash")
        w = vv.wait_tx(txh)
        vid = vv.extract_vesting_id(w)
        if vid:
            r, _ = write_tx("ClaimVesting", {"claimant": USER2, "vesting_id": vid},
                            USER2, USER2_PRIV, USER2_PUB)
            expect_error("540 非名单 user2 领取", r, 540)

    log("负例 5:541 VestingNothingClaimable(已领完再领)")
    # 创建一个立即全部释放的小 vesting(total=initial,cliff=0),领完后再领
    tiny_start = max((rpc_chain_head() or {}).get("timestampMsecs") or 0, now_ms()) + 8000
    tiny = [{"recipient": USER1, "name": "tiny", "total_amount": 10,
             "initial_period_seconds": 0, "initial_amount": 10,
             "period_seconds": 1, "periods": 1}]
    # periods=1 且 (10-10)%1==0 → per=0,定义自洽(total=initial)
    cr = create_vesting(tiny_start, [("tiny", USER1, VestingSchedule(
        total_amount=10, initial_amount=10,
        initial_period_seconds=0, period_seconds=1, periods=1))])
    if cr.get("vesting_id"):
        time.sleep(max(0.0, (tiny_start - now_ms()) / 1000.0) + 1.5)
        r, txh = write_tx("ClaimVesting", {"claimant": USER1, "vesting_id": cr["vesting_id"]},
                          USER1, USER1_PRIV, USER1_PUB)
        first_ok = r.get("success")
        result.append({"case": "541 前置:首次领取", "expectCode": "tx",
                       "ok": bool(first_ok), "resp": json.dumps(r, ensure_ascii=False)[:200]})
        if first_ok:
            time.sleep(2)
            r2, _ = write_tx("ClaimVesting", {"claimant": USER1, "vesting_id": cr["vesting_id"]},
                             USER1, USER1_PRIV, USER1_PUB)
            expect_error("541 已领完再领", r2, 541)

    report = {"cases": result,
              "summary": {"total": len(result),
                          "passed": sum(1 for c in result if c["ok"]),
                          "failed": sum(1 for c in result if not c["ok"])}}
    json.dump(report, open(OUT, "w", encoding="utf-8"), ensure_ascii=False, indent=1)
    s = report["summary"]
    log(f"✅ 报告已写 {OUT}: {s['passed']}/{s['total']} 通过, {s['failed']} 失败")


result = []

if __name__ == "__main__":
    main()
