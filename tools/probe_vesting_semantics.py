# -*- coding: utf-8 -*-
"""vesting 释放语义探测(验证计划第 2 步)。

创建小额短周期 vesting,高频采样 VestingClaimable,反推释放曲线公式:
  - 首释(initial_amount)在 start 生效,还是 start+initial_period_seconds 才生效
  - 每期释放的时刻表(start + initial_period + k*period ?)
  - 多领取人独立性 / 零首释(initial_amount=0)/ 零首释周期(initial_period=0)边界行为
不做任何 Claim(只读采样),金额极小,残留无害。

输出 vesting_probe_report.json。
"""
import json
import os
import subprocess
import tempfile
import time
import urllib.request
from concurrent.futures import ThreadPoolExecutor

BASE = "http://127.0.0.1:18080"
# 自建测试代币 VPRB(MIL 不归测试 owner 所有,CreateVesting 报 542 creator must be token owner)
TOKEN = "4THGaRPFpPZuvcxqo8rTfmwNiVW6"
OWNER_ADDR = "eK8r3bnEdiJ7DtUEbA9HESgkfEm"
OWNER_PRIV = "bc2e7bb892d502a3e93abefe4be521d7e8cadfbfbf1ca48ecd16b2f152549ea7"
OWNER_PUB = "023137ccc4b8d538b0f89a16e6611cae9585d3ff57aa5f69e389c4499ab57aef39"
USERS = {
    "user1": "3R4xzbWqd5N9VKUUeCvxFHKj5mTv",
    "user2": "3N5H6gX6dpixeVxmyhmWVdPrS5UG",
    "user3": "W55pVPAeyqo7DuZWApbs6jtQr2p",
}

START_OFFSET_MS = 20000   # start_at_ms = 链头时间 + 20s(留足上链确认时间)
SAMPLE_TAIL_MS = 35000    # start 之后再采样 35s,覆盖 R1 全程(s0+29s 完全释放)

# 三个领取人,故意覆盖不同语义分支(每期量 = (total-initial)/periods,均整除):
#   R1 cliff 情形: 首释 10 在 s0+5,之后 s0+5+3k 每期 30,共 8 期,总 250
#   R2 零首释:     initial=0,首释周期 2s,每期 4,共 25 期,总 100
#   R3 零首释周期: initial_period=0,首释 10,每期 10,共 5 期,总 60(可能被 537 拒绝,本身也是语义数据)
RECIPIENTS_A = [
    {"recipient": USERS["user1"], "name": "P1-cliff", "total_amount": 250,
     "initial_period_seconds": 5, "initial_amount": 10, "period_seconds": 3, "periods": 8},
    {"recipient": USERS["user2"], "name": "P2-noinit", "total_amount": 100,
     "initial_period_seconds": 2, "initial_amount": 0, "period_seconds": 4, "periods": 25},
]
RECIPIENTS_B = [
    {"recipient": USERS["user3"], "name": "P3-zerocliff", "total_amount": 60,
     "initial_period_seconds": 0, "initial_amount": 10, "period_seconds": 10, "periods": 5},
]


def log(*a):
    print(f"[{time.strftime('%H:%M:%S')}]", *a, flush=True)


def post(path, payload, timeout=60):
    req = urllib.request.Request(
        BASE + path, data=json.dumps(payload).encode(),
        headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=timeout) as r:
        return json.loads(r.read().decode())


def get(path, timeout=60):
    with urllib.request.urlopen(BASE + path, timeout=timeout) as r:
        return json.loads(r.read().decode())


# ---------- 直连 devnet RPC 取链头(postcard, method=1),照搬 rebuild_sft_1000.py ----------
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
    _, i = _read_varint(raw, i)           # request id
    if i >= len(raw):
        return None
    status = raw[i]; i += 1               # status 是单字节,不是 varint
    if status != 0:
        return None
    blen, i = _read_varint(raw, i)        # body length
    body = raw[i:i + blen]
    i = 0
    _, i = _read_varint(body, i)          # chainId
    height, i = _read_varint(body, i)     # blockHeight
    i += 32                               # blockHash
    ts, i = _read_varint(body, i)         # timestampMsecs
    return {"blockHeight": height, "timestampMsecs": ts}


B58_ALPHA = "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"
VESTING_CREATED_TAG = 15060776178379885906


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
    """REST wait 回包事件是原始 postcard hex;
    VestingCreated(typeTag 固定)value 前 20 字节 = vesting_id 地址。"""
    events = (((wait_resp or {}).get("data") or {}).get("receipt") or {}).get("events") or []
    for ev in events:
        if ev.get("typeTag") == VESTING_CREATED_TAG:
            raw = bytes.fromhex(ev.get("value", ""))
            return b58(raw[:20])
    return None


def create_vesting(label, start_at_ms, recipients):
    log(f"创建 {label}: start_at_ms={start_at_ms} 人数={len(recipients)}")
    out = {"label": label}
    # devNet 链头可能停滞,交易执行时时间戳又跳回真实时间 → 537 "start is in the past"。
    # 用 max(链头, 墙钟) 作基准,失败自动重取时间重试。
    for attempt in range(1, 4):
        r = post("/api/write", {
            "appName": "token", "methodName": "CreateVesting",
            "args": {"creator": OWNER_ADDR, "token": TOKEN,
                     "start_at_ms": start_at_ms, "recipients": recipients},
            "paymentMode": "unified_payer_all",
            "payerAddress": OWNER_ADDR, "payerPrivateKey": OWNER_PRIV,
            "signatureMode": {"type": "pubkey", "publicKey": OWNER_PUB}},
            timeout=120)
        out["write"] = r
        if r.get("success"):
            break
        msg = json.dumps(r, ensure_ascii=False)
        if "start is in the past" in msg and attempt < 3:
            wall = int(time.time() * 1000)
            head = rpc_chain_head() or {}
            start_at_ms = max(head.get("timestampMsecs") or 0, wall) + START_OFFSET_MS
            out["retried_start_at_ms"] = start_at_ms
            log(f"  ⚠ start 已过期(链头停滞跳变),重试#{attempt}: 新 start_at_ms={start_at_ms}")
            continue
        log(f"  ❌ 写入失败: {msg[:300]}")
        return out
    out["start_at_ms_used"] = start_at_ms
    txh = (r.get("data") or {}).get("txHash")
    if not (r.get("success") and txh):
        log(f"  ❌ 写入失败: {json.dumps(r, ensure_ascii=False)[:300]}")
        return out
    out["txHash"] = txh
    w = get(f"/api/transactions/{txh}/wait?timeoutSecs=60")
    out["wait"] = w
    vid = extract_vesting_id(w)
    out["vesting_id"] = vid
    log(f"  ✅ tx={txh[:16]}… vesting_id={vid}")
    return out


def read_claimable(vesting_id, recipient):
    res = post("/api/read", {"appName": "token", "methodName": "VestingClaimable",
                             "args": {"vesting_id": vesting_id, "recipient": recipient}})
    return res.get("data") if res.get("success") else None


def read_info(vesting_id):
    res = post("/api/read", {"appName": "token", "methodName": "VestingInfo",
                             "args": {"vesting_id": vesting_id}})
    return res if not res.get("success") else res.get("data")


def main():
    head = rpc_chain_head()
    if not head:
        log("❌ 链头不可达,终止")
        return
    chain_ts = head["timestampMsecs"]
    # devNet 链头可能停滞,取 max(链头, 墙钟) 保证 start 在真实未来
    start_at_ms = max(chain_ts, int(time.time() * 1000)) + START_OFFSET_MS
    log(f"链头: height={head['blockHeight']} ts={chain_ts} wall={int(time.time()*1000)} → start_at_ms={start_at_ms}")

    created = []
    va = create_vesting("A(R1 cliff + R2 零首释)", start_at_ms, RECIPIENTS_A)
    created.append(va)
    vb = create_vesting("B(R3 零首释周期)", start_at_ms, RECIPIENTS_B)
    created.append(vb)

    targets = []   # (label, vesting_id, recipient_addr, 期望每期量描述)
    if va.get("vesting_id"):
        targets.append(("R1-cliff", va["vesting_id"], USERS["user1"]))
        targets.append(("R2-noinit", va["vesting_id"], USERS["user2"]))
    if vb.get("vesting_id"):
        targets.append(("R3-zerocliff", vb["vesting_id"], USERS["user3"]))
    # 若发生过重试,采样窗口对齐到实际生效的最晚 start
    eff_starts = [c.get("start_at_ms_used") for c in created if c.get("start_at_ms_used")]
    if eff_starts:
        start_at_ms = max(eff_starts)
    if not targets:
        log("❌ 没有拿到任何 vesting_id,终止(原始回包已入报告)")
        json.dump({"chain": head, "start_at_ms": start_at_ms, "created": created,
                   "samples": []}, open(OUT, "w", encoding="utf-8"),
                  ensure_ascii=False, indent=1)
        return

    # 采样窗口:从现在到 start+TAIL(墙钟折算;链头可能停滞,不能用 chain_ts 基准)
    deadline = time.time() + max(0.0, (start_at_ms - time.time() * 1000.0) / 1000.0) + SAMPLE_TAIL_MS / 1000.0
    samples = []
    it = 0
    log(f"开始采样 {len(targets)} 条曲线,直至 start+{SAMPLE_TAIL_MS//1000}s …")
    with ThreadPoolExecutor(max_workers=4) as pool:
        while time.time() < deadline:
            it += 1
            t_local = time.time() * 1000.0
            futs = [(t[0], pool.submit(read_claimable, t[1], t[2])) for t in targets]
            row = {"t_local_ms": round(t_local, 1), "vals": {}}
            for name, fut in futs:
                try:
                    row["vals"][name] = fut.result(timeout=10)
                except Exception as e:
                    row["vals"][name] = f"err:{e}"
            if it % 3 == 1:
                try:
                    row["chain_ts"] = (rpc_chain_head() or {}).get("timestampMsecs")
                except Exception:
                    pass
            samples.append(row)
            time.sleep(0.6)

    final = {}
    for label, vid, addr in targets:
        final[label] = {"claimable": read_claimable(vid, addr), "info": read_info(vid)}

    report = {"chain_at_create": head, "start_at_ms": start_at_ms,
              "created": created, "samples": samples, "final": final,
              "recipientsA": RECIPIENTS_A, "recipientsB": RECIPIENTS_B,
              "note": "只读采样,未执行任何 Claim"}
    json.dump(report, open(OUT, "w", encoding="utf-8"), ensure_ascii=False, indent=1)
    log(f"✅ 报告已写 {OUT},采样 {len(samples)} 行")
    for label in final:
        log(f"  {label}: 末态 claimable={final[label]['claimable']}")


OUT = os.environ.get("VESTING_PROBE_OUT", "vesting_probe_report.json")

if __name__ == "__main__":
    main()
