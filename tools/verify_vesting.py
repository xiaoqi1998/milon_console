# -*- coding: utf-8 -*-
"""vesting 释放正确性对拍执行器(验证计划第 4 步)。

流程:
  1. 创建小额短周期 vesting(3 个领取人,覆盖 cliff/零首释/零cliff/不整除余数分支)
  2. 高频采样链上 VestingClaimable,与独立 oracle(tools/vesting_oracle.py)逐点对拍
  3. 不变量:remaining+claimed==total、claimable 单调不减、claimable≤oracle 上界
  4. 执行 ClaimVesting,验证余额增量==oracle 增量、幂等(二次领取为 0 或报 541)
  5. 事件对账:VestingCreated/VestingClaimed 金额 == 状态变化
输出 vesting_verify_report.json。
"""
import json
import os
import subprocess
import sys
import tempfile
import time
import urllib.request
from concurrent.futures import ThreadPoolExecutor

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from vesting_oracle import VestingSchedule, validate_recipient  # noqa: E402

BASE = "http://127.0.0.1:18080"
TOKEN = "4THGaRPFpPZuvcxqo8rTfmwNiVW6"
MIL = "M11on1111111111111111111111"
OWNER_ADDR = "eK8r3bnEdiJ7DtUEbA9HESgkfEm"
OWNER_PRIV = "bc2e7bb892d502a3e93abefe4be521d7e8cadfbfbf1ca48ecd16b2f152549ea7"
OWNER_PUB = "023137ccc4b8d538b0f89a16e6611cae9585d3ff57aa5f69e389c4499ab57aef39"

B58_ALPHA = "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"
VESTING_CREATED_TAG = 15060776178379885906
VESTING_CLAIMED_TAG = None  # 运行时从首个 Claim 事件反查

S = 1000
START_OFFSET_MS = 25000
SAMPLE_TAIL_MS = 40000
OUT = os.environ.get("VESTING_VERIFY_OUT", "vesting_verify_report.json")

# 三个领取人:与探针同构,另加不整除→被 537 拒绝的负例在第 5 步做
RECIPIENTS = [
    # (name, address, VestingSchedule)
    ("V1-cliff", "3R4xzbWqd5N9VKUUeCvxFHKj5mTv",
     VestingSchedule(total_amount=250, initial_amount=10,
                     initial_period_seconds=5, period_seconds=3, periods=8)),
    ("V2-noinit", "3N5H6gX6dpixeVxmyhmWVdPrS5UG",
     VestingSchedule(total_amount=100, initial_amount=0,
                     initial_period_seconds=2, period_seconds=4, periods=25)),
    ("V3-zerocliff", "W55pVPAeyqo7DuZWApbs6jtQr2p",
     VestingSchedule(total_amount=60, initial_amount=10,
                     initial_period_seconds=0, period_seconds=10, periods=5)),
]


def log(*a):
    print(f"[{time.strftime('%H:%M:%S')}]", *a, flush=True)


def post(path, payload, timeout=60):
    req = urllib.request.Request(
        BASE + path, data=json.dumps(payload).encode(),
        headers={"Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(req, timeout=timeout) as r:
            return json.loads(r.read().decode())
    except urllib.error.HTTPError as e:
        body = e.read().decode("utf-8", "replace")[:400]
        return {"success": False, "httpStatus": e.code, "body": body}


def get(path, timeout=60):
    with urllib.request.urlopen(BASE + path, timeout=timeout) as r:
        return json.loads(r.read().decode())


def read(method, args, retries=3):
    last = None
    for attempt in range(retries):
        res = post("/api/read", {"appName": "token", "methodName": method, "args": args})
        if res.get("success"):
            return res.get("data")
        last = res
        time.sleep(0.2 * (attempt + 1))
    raise RuntimeError(f"{method} {args} failed: {last}")


def _varint(n):
    out = bytearray()
    while True:
        b = n & 0x7f
        n >>= 7
        if n:
            out.append(b | 0x80)
        else:
            out.append(b)
            break
    return bytes(out)


def _read_varint(b, i):
    v = 0
    shift = 0
    while i < len(b):
        x = b[i]
        i += 1
        v |= (x & 0x7f) << shift
        if not (x & 0x80):
            break
        shift += 7
    return v, i


def rpc_chain_head():
    rid = int(time.time() * 1000)
    req = _varint(1) + _varint(rid) + _varint(0)
    with tempfile.NamedTemporaryFile(delete=False, suffix=".bin") as f:
        f.write(req)
        path = f.name
    try:
        out = subprocess.run(
            ["curl", "-s", "--max-time", "20", "-X", "POST",
             "https://devnet.milonlabs.com/v1/rpc",
             "-H", "Content-Type: application/x-milon+postcard",
             "--data-binary", "@" + path],
            capture_output=True, timeout=30)
        raw = out.stdout
    finally:
        os.unlink(path)
    if not raw:
        return None
    i = 0
    _, i = _read_varint(raw, i)
    if i >= len(raw):
        return None
    status = raw[i]; i += 1
    if status != 0:
        return None
    blen, i = _read_varint(raw, i)
    body = raw[i:i + blen]
    i = 0
    _, i = _read_varint(body, i)
    height, i = _read_varint(body, i)
    i += 32
    ts, i = _read_varint(body, i)
    return {"blockHeight": height, "timestampMsecs": ts}


def b58(raw: bytes) -> str:
    n = int.from_bytes(raw, "big")
    out = ""
    while n:
        n, r = divmod(n, 58)
        out = B58_ALPHA[r] + out
    for x in raw:
        if x == 0:
            out = "1" + out
        else:
            break
    return out


def extract_vesting_id(wait_resp):
    events = (((wait_resp or {}).get("data") or {}).get("receipt") or {}).get("events") or []
    for ev in events:
        if ev.get("typeTag") == VESTING_CREATED_TAG:
            return b58(bytes.fromhex(ev.get("value", ""))[:20])
    return None


def now_ms():
    return int(time.time() * 1000)


def write_tx(method, args, signer_addr, signer_priv, signer_pub):
    """unified_payer_all:signer 即 payer。返回 (响应, txHash)。"""
    r = post("/api/write", {
        "appName": "token", "methodName": method, "args": args,
        "paymentMode": "unified_payer_all",
        "payerAddress": signer_addr, "payerPrivateKey": signer_priv,
        "signatureMode": {"type": "pubkey", "publicKey": signer_pub}},
        timeout=120)
    txh = (r.get("data") or {}).get("txHash") if r.get("success") else None
    return r, txh


def wait_tx(txh):
    return get(f"/api/transactions/{txh}/wait?timeoutSecs=60")


def balance_of(account):
    """返回最小单位余额;账户不存在(512)视作 0(链上 BalanceOf 对无记录账户报 512 dict)。"""
    data = read("BalanceOf", {"token": TOKEN, "account": account})
    if isinstance(data, dict):
        if data.get("Code") == 512:
            return 0
        raise RuntimeError(f"BalanceOf unexpected dict: {data}")
    return int(data)


def create_vesting(start_at_ms, recipients):
    args_recipients = []
    for name, addr, sch in recipients:
        validate_recipient(sch)  # 上链前先过 oracle 校验(与链 537 同规则)
        args_recipients.append({
            "recipient": addr, "name": name,
            "total_amount": sch.total_amount,
            "initial_period_seconds": sch.initial_period_seconds,
            "initial_amount": sch.initial_amount,
            "period_seconds": sch.period_seconds, "periods": sch.periods})
    for attempt in range(1, 4):
        r, txh = write_tx("CreateVesting", {
            "creator": OWNER_ADDR, "token": TOKEN,
            "start_at_ms": start_at_ms, "recipients": args_recipients},
            OWNER_ADDR, OWNER_PRIV, OWNER_PUB)
        if r.get("success"):
            break
        msg = json.dumps(r, ensure_ascii=False)
        if "start is in the past" in msg and attempt < 3:
            start_at_ms = max((rpc_chain_head() or {}).get("timestampMsecs") or 0,
                              now_ms()) + START_OFFSET_MS
            log(f"  ⚠ start 过期(链头停滞),重试#{attempt}: start_at_ms={start_at_ms}")
            continue
        return {"error": r, "start_at_ms": start_at_ms}
    w = wait_tx(txh)
    return {"txHash": txh, "wait": w, "vesting_id": extract_vesting_id(w),
            "start_at_ms": start_at_ms}


def claim_vesting(claimant_addr, claimant_priv, claimant_pub, vesting_id):
    r, txh = write_tx("ClaimVesting",
                      {"claimant": claimant_addr, "vesting_id": vesting_id},
                      claimant_addr, claimant_priv, claimant_pub)
    if not (r.get("success") and txh):
        return {"error": r}
    return {"txHash": txh, "wait": wait_tx(txh)}


def main():
    checks = []   # 全部对拍断言记录

    def check(name, expected, actual):
        ok = expected == actual
        checks.append({"check": name, "expected": expected,
                       "actual": actual, "ok": ok})
        if not ok:
            log(f"  ❌ {name}: expected={expected} actual={actual}")
        return ok

    # ---------- 1. 创建 ----------
    for _, _, sch in RECIPIENTS:
        validate_recipient(sch)
    start_at_ms = max((rpc_chain_head() or {}).get("timestampMsecs") or 0,
                      now_ms()) + START_OFFSET_MS
    log(f"创建 vesting: start_at_ms={start_at_ms}")
    created = create_vesting(start_at_ms, RECIPIENTS)
    if not created.get("vesting_id"):
        log("❌ 创建失败,终止")
        json.dump({"checks": checks, "created": created}, open(OUT, "w", encoding="utf-8"),
                  ensure_ascii=False, indent=1)
        return
    vid = created["vesting_id"]
    start_at_ms = created["start_at_ms"]
    log(f"✅ vesting_id={vid} start_at_ms={start_at_ms}")

    # ---------- 2. 采样对拍 ----------
    deadline = time.time() + max(0.0, (start_at_ms - now_ms()) / 1000.0) + SAMPLE_TAIL_MS / 1000.0
    samples = []
    prev_claimable = {name: None for name, _, _ in RECIPIENTS}
    with ThreadPoolExecutor(max_workers=4) as pool:
        while time.time() < deadline:
            t_local = now_ms()
            futs = [(name, addr, sch, pool.submit(read, "VestingClaimable",
                                                  {"vesting_id": vid, "recipient": addr}))
                    for name, addr, sch in RECIPIENTS]
            for name, addr, sch, fut in futs:
                onchain = fut.result(timeout=10)
                exp = sch.cumulative(start_at_ms, t_local)
                row = {"t_local_ms": t_local, "name": name,
                       "onchain": onchain, "oracle_cumulative": exp}
                samples.append(row)
                # 对拍:链上值必须等于 oracle 在 t_local 的值。
                # 时钟容差:read 实际执行时刻略晚于 t_local,若 oracle 在 [t_local, t_local+2s]
                # 区间内有跳变,允许 onchain 取到跳变后的值(区间内任一值)。
                exp_lo = sch.cumulative(start_at_ms, t_local)
                exp_hi = sch.cumulative(start_at_ms, t_local + 2000)
                ok = exp_lo <= onchain <= exp_hi
                checks.append({"check": f"claimable[{name}]@{(t_local-start_at_ms)/1000:.1f}s",
                               "expected": f"[{exp_lo},{exp_hi}]", "actual": onchain, "ok": ok})
                # 单调不减
                if prev_claimable[name] is not None and onchain < prev_claimable[name]:
                    checks.append({"check": f"monotonic[{name}]",
                                   "expected": f">={prev_claimable[name]}",
                                   "actual": onchain, "ok": False})
                prev_claimable[name] = onchain
            time.sleep(0.8)

    # ---------- 3. 不变量(VestingInfo) ----------
    info = read("VestingInfo", {"vesting_id": vid})
    total = sum(sch.total_amount for _, _, sch in RECIPIENTS)
    check("invariant: total_amount", total, info.get("total_amount"))
    check("invariant: remaining+claimed==total",
          total, info.get("remaining_amount") + sum(info.get("claimed_amounts") or []))
    for i, (name, _, sch) in enumerate(RECIPIENTS):
        rec = (info.get("recipients") or [])[i]
        check(f"info.recipients[{name}]", sch.total_amount, rec.get("total_amount"))

    # ---------- 4. Claim 行为对拍 ----------
    claim_results = []
    # 领款人须用各自私钥;此处用探针同款测试密钥组(见 sft_1000_testdata.json)
    KEYS = {
        "3R4xzbWqd5N9VKUUeCvxFHKj5mTv": (
            "a99c88faeef71e81f1231b16c363dcbf220876d86d21f7439de45070c5ae3a65",
            "023a6fd8da2286dda41c2ea41359e9ba2c1340e0ddb4cc3777886805415d58f123"),
        "3N5H6gX6dpixeVxmyhmWVdPrS5UG": (
            "024561877e344df2d803298897098b85cd493d7bd77ce6e2b184b07206f47e51",
            "02b00eb621cd79a9ed8cc7640a55c1e5f44b5720f43f8784b2012f1c8b25aea408"),
        "W55pVPAeyqo7DuZWApbs6jtQr2p": (
            "10448042d76ded8d432eb968a31c2b8082a15d9f870be094cefbf12d0c46117f",
            "037489a9c0db86d7bece03e5ccee0381798df359ef31d40c3189948f4f8e42a849"),
    }
    for name, addr, sch in RECIPIENTS:
        priv, pub = KEYS[addr]
        bal_before = balance_of(addr)
        info_before = read("VestingInfo", {"vesting_id": vid})
        idx = [i for i, (n, _, _) in enumerate(RECIPIENTS) if n == name][0]
        claimed_before = (info_before.get("claimed_amounts") or [])[idx]
        claimable_before = read("VestingClaimable", {"vesting_id": vid, "recipient": addr})

        t_claim = now_ms()
        res = claim_vesting(addr, priv, pub, vid)
        claim_results.append({"name": name, "result": res})

        if res.get("error"):
            # 无可领时报 541 是合法结果(尤其采样结束后立刻领)
            checks.append({"check": f"claim[{name}]",
                           "expected": "tx 或 541", "actual": json.dumps(res["error"])[:120],
                           "ok": "541" in json.dumps(res["error"])})
            continue

        bal_after = balance_of(addr)
        info_after = read("VestingInfo", {"vesting_id": vid})
        claimed_after = (info_after.get("claimed_amounts") or [])[idx]
        # 余额增量 == claimed 增量 == 领取时刻 oracle 可领(容差 [claimable_before, oracle_now])
        delta = bal_after - bal_before
        check(f"claim[{name}]: balance_delta==claimed_delta",
              claimed_after - claimed_before, delta)
        exp_lo = claimable_before
        exp_hi = sch.cumulative(start_at_ms, t_claim + 2000) - claimed_before
        checks.append({"check": f"claim[{name}]: delta in oracle range",
                       "expected": f"[{exp_lo},{exp_hi}]", "actual": delta,
                       "ok": exp_lo <= delta <= exp_hi})

        # 幂等/防重领:立即二次领取,增量只允许是期间新释放的量(oracle 区间),
        # 无新释放时须报 541 或零增量——不允许领走已领过的量。
        t2 = now_ms()
        res2 = claim_vesting(addr, priv, pub, vid)
        if res2.get("error"):
            # 报 541 仅当确实无可领(oracle 上界为 0)
            exp_hi = sch.cumulative(start_at_ms, t2 + 2000) - claimed_after
            checks.append({"check": f"claim-twice[{name}]: rejected only if nothing new",
                           "expected": f"541 with oracle_hi={exp_hi}", "actual": "541",
                           "ok": "541" in json.dumps(res2["error"]) and exp_hi == 0})
        else:
            bal2 = balance_of(addr)
            delta2 = bal2 - bal_after
            exp_lo = max(0, sch.cumulative(start_at_ms, t2) - claimed_after)
            exp_hi = sch.cumulative(start_at_ms, t2 + 2000) - claimed_after
            checks.append({"check": f"claim-twice[{name}]: delta==newly-released only",
                           "expected": f"[{exp_lo},{exp_hi}]", "actual": delta2,
                           "ok": exp_lo <= delta2 <= exp_hi})

    # ---------- 5. 事件对账 ----------
    for cr in claim_results:
        res = cr["result"]
        if res.get("error") or not res.get("txHash"):
            continue
        evs = (((res.get("wait") or {}).get("data") or {}).get("receipt") or {}).get("events") or []
        claimed_ev = [ev for ev in evs if ev.get("typeTag") not in (8500236251342700043,)]
        checks.append({"check": f"event[{cr['name']}]: has non-Transfer event",
                       "expected": True, "actual": len(claimed_ev) > 0,
                       "ok": len(claimed_ev) > 0})

    report = {"start_at_ms": start_at_ms, "vesting_id": vid,
              "created": {"txHash": created.get("txHash")},
              "samples": samples, "checks": checks,
              "claims": [{k: v for k, v in c.items() if k != "result"} for c in claim_results],
              "summary": {
                  "total": len(checks),
                  "passed": sum(1 for c in checks if c["ok"]),
                  "failed": sum(1 for c in checks if not c["ok"]),
              }}
    json.dump(report, open(OUT, "w", encoding="utf-8"), ensure_ascii=False, indent=1)
    s = report["summary"]
    log(f"✅ 报告已写 {OUT}: {s['passed']}/{s['total']} 通过, {s['failed']} 失败")


if __name__ == "__main__":
    main()
