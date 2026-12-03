# -*- coding: utf-8 -*-
"""CreateVesting start_at_ms 早于当前时间是否可创建——边界探测(自建代币版)。

准备:用主角账号 22KH(owner)+ 资源账户重建测试代币 VRW 并 Mint。
四档:
  ctrl_future   now+60s   对照组,应成功
  past_3s       now-3s    刚刚过去
  past_10min    now-10min 明显过去
  past_24h      now-24h   远过去
记录本地墙钟/链头时间/每档写入结果(本地模拟拦截 or 链上执行回执)。
输出 start_past_report.json。
"""
import json
import os
import sys
import time

sys.stdout.reconfigure(encoding="utf-8", errors="replace")

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from verify_vesting import post, get, read, write_tx, wait_tx, now_ms, rpc_chain_head, log  # noqa: E402

OWNER = "22KH61Wc2k7NxC1JeYLw6z3TSy1t"
OWNER_PRIV = "04a87da057634774f4bd9eeb97f0c23c9cbce31ca10aa41ddd5b4141919fc4c5"
OWNER_PUB = "9ee393a2779241c55dc8c7d27299d205b2ac33d374096d6760a6c8ed5db54393"  # ed25519

TOKEN_RES = "3uWcnbu9v5F12D7TRBX3rvepmFcE"
TOKEN_PRIV = "34eebc12eddefbc005dfb555c5d737aa20d77165247cd400d997abec501b5768"
TOKEN_PUB = "0379ea869f35018fb8f4941577a106b710e556719a1bd04ee7de07e03f9fc5f71a"

RECIPIENT = "3R4xzbWqd5N9VKUUeCvxFHKj5mTv"
OUT = "start_past_report.json"

RECIPIENTS_TPL = [{"recipient": RECIPIENT, "name": "start-past-probe",
                   "total_amount": 1000, "initial_period_seconds": 1,
                   "initial_amount": 100, "period_seconds": 1, "periods": 9}]


def write_multi(method, args, signers, gas_payer_idx=0):
    signer_list = [{"address": a, "privateKey": p,
                    "signatureMode": {"type": "pubkey", "publicKey": pub}}
                   for a, p, pub in signers]
    r = post("/api/write", {
        "appName": "token", "methodName": method, "args": args,
        "paymentMode": "multi_signer", "signers": signer_list}, timeout=120)
    txh = (r.get("data") or {}).get("txHash") if r.get("success") else None
    return r, txh


def token_metadata():
    d = read("Metadata", {"token": TOKEN_RES})
    if isinstance(d, dict):
        return None  # 515 代币不存在
    return d


def create_vesting(start_at_ms, uniq):
    # seed 派生不含 start_at_ms,name 必须每笔唯一,否则 539 vesting id already used
    recipients = [dict(r, name=f"start-past-probe-{uniq}")
                  for r in RECIPIENTS_TPL]
    r, txh = write_tx("CreateVesting", {
        "creator": OWNER, "token": TOKEN_RES,
        "start_at_ms": start_at_ms, "recipients": recipients},
        OWNER, OWNER_PRIV, OWNER_PUB)
    out = {"write": r}
    if txh:
        w = wait_tx(txh)
        out["wait"] = w
    return out


def brief(res):
    """提取 write 失败摘要(本地拦截 or 链端回执)。"""
    w = res.get("write", {})
    if not isinstance(w, dict):
        return str(w)[:300]
    if w.get("success"):
        return f"success txHash={((w.get('data') or {}).get('txHash') or '')[:20]}"
    msg = json.dumps(w, ensure_ascii=False)
    return msg[:300]


def wait_summary(res):
    w = res.get("wait") or {}
    d = w.get("data") or {}
    rc = (d.get("receipt") or {})
    status = rc.get("status", w.get("status"))
    err = rc.get("error") or rc.get("executionError") or ""
    return f"onchain status={status} err={json.dumps(err, ensure_ascii=False)[:200] if err else ''}"


def main():
    report = {"token": TOKEN_RES, "owner": OWNER}

    # ---- 准备:代币不存在则重建 + mint ----
    meta = token_metadata()
    if not meta:
        log("代币不存在,重建 VRW(owner=22KH)")
        r, txh = write_multi("Create", {
            "token": TOKEN_RES, "owner": OWNER,
            "metadata": {"name": "VestingReward", "symbol": "VRW", "decimals": 6,
                         "icon": "https://scan.milonlabs.com/imgs/logo.svg",
                         "uri": "https://milon.dev/vrw.json"}},
            [(OWNER, OWNER_PRIV, OWNER_PUB), (TOKEN_RES, TOKEN_PRIV, TOKEN_PUB)])
        if not txh:
            msg = json.dumps(r, ensure_ascii=False)
            if "516" in msg or "已存在" in msg:
                log("⚠ 代币已存在(上一轮已建),继续")
            else:
                log(f"代币创建失败: {msg[:300]}")
                return
        else:
            wait_tx(txh)
            log(f"代币已建: {token_metadata()}")
    else:
        log(f"代币已存在: {meta}")

    bal = read("BalanceOf", {"token": TOKEN_RES, "account": OWNER})
    bal = 0 if isinstance(bal, dict) else int(bal)
    if bal < 100_000:
        log(f"owner 余额 {bal},Mint 1,000,000")
        r, txh = write_tx("Mint", {"token": TOKEN_RES, "to": OWNER, "amount": 1_000_000},
                          OWNER, OWNER_PRIV, OWNER_PUB)
        if not txh:
            log(f"❌ Mint 失败: {json.dumps(r, ensure_ascii=False)[:300]}")
            return
        wait_tx(txh)

    # ---- 四档探测 ----
    now = now_ms()
    head = rpc_chain_head()
    cases = [("ctrl_future", now + 60_000),
             ("past_3s", now - 3_000),
             ("past_10min", now - 600_000),
             ("past_24h", now - 86_400_000)]
    report["wall_now_ms"] = now
    report["chain_head_at_start"] = head
    report["cases"] = {}
    log(f"wall now={now} 链头={head}")
    for name, s in cases:
        log(f"--- {name}: start_at_ms={s}")
        try:
            res = create_vesting(s, f"{name}-{now}")
        except Exception as e:
            res = {"write": {"exception": str(e)}}
        report["cases"][name] = {"start_at_ms": s, "result": res}
        log(f"  write: {brief(res)}")
        if "wait" in res:
            log(f"  {wait_summary(res)}")
        json.dump(report, open(OUT, "w", encoding="utf-8"), ensure_ascii=False, indent=1)
    log(f"报告已写 {OUT}")


if __name__ == "__main__":
    main()
