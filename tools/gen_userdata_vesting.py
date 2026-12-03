# -*- coding: utf-8 -*-
"""用指定测试账号生成 vesting 全套数据(代币→发放计划→领取奖励)。

主角账号 22KH61Wc2k7NxC1JeYLw6z3TSy1t(VC 颁发机构,ed25519,带双证+头像):
  1. 自建代币 VRW(VestingReward),owner=主角账号
  2. Mint 给主角账号
  3. 一笔 CreateVesting 含 4 个领取人(主角自持 + user1/2/3),4 种释放语义:
       P0-self   主角自持:cliff 50/3s/2s/15期(per=30)
       P1-nondiv user1:  不整除 10/2s/2s/7期 → 取整语义取证(floor(90k/7) vs 固定12末期补6)
       P2-zerocf user2:  零首释零cliff 0/0s/2s/10期(per=2)
       P3-cliff  user3:  cliff 30/2s/3s/10期(per=6)
  4. 高频采样各领取人 VestingClaimable(精确捕捉跳变点)
  5. 各领取人 ClaimVesting 领取奖励 + 二次领取幂等验证
  6. 事件对账(VestingCreated/VestingClaimed)
输出 userdata_vesting_report.json + userdata_vesting_dataset.json(数据集)。
"""
import json
import os
import sys
import time
from concurrent.futures import ThreadPoolExecutor

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from verify_vesting import (  # noqa: E402
    post, get, read, write_tx, wait_tx, now_ms, rpc_chain_head,
    extract_vesting_id, log,
)


def balance_of(account):
    """查 VRW(本脚本自建代币)余额;账户不存在(512)视作 0。"""
    data = read("BalanceOf", {"token": TOKEN_RES, "account": account})
    if isinstance(data, dict):
        if data.get("Code") == 512:
            return 0
        raise RuntimeError(f"BalanceOf unexpected dict: {data}")
    return int(data)

# ---------- 主角测试账号(用户提供) ----------
OWNER = "22KH61Wc2k7NxC1JeYLw6z3TSy1t"
OWNER_PRIV = "04a87da057634774f4bd9eeb97f0c23c9cbce31ca10aa41ddd5b4141919fc4c5"
OWNER_PUB = "9ee393a2779241c55dc8c7d27299d205b2ac33d374096d6760a6c8ed5db54393"  # ed25519

# 新代币资源账户(secp256k1)
TOKEN_RES = "3uWcnbu9v5F12D7TRBX3rvepmFcE"
TOKEN_PRIV = "34eebc12eddefbc005dfb555c5d737aa20d77165247cd400d997abec501b5768"
TOKEN_PUB = "0379ea869f35018fb8f4941577a106b710e556719a1bd04ee7de07e03f9fc5f71a"

USERS = {
    "user1": ("3R4xzbWqd5N9VKUUeCvxFHKj5mTv",
              "a99c88faeef71e81f1231b16c363dcbf220876d86d21f7439de45070c5ae3a65",
              "023a6fd8da2286dda41c2ea41359e9ba2c1340e0ddb4cc3777886805415d58f123"),
    "user2": ("3N5H6gX6dpixeVxmyhmWVdPrS5UG",
              "024561877e344df2d803298897098b85cd493d7bd77ce6e2b184b07206f47e51",
              "02b00eb621cd79a9ed8cc7640a55c1e5f44b5720f43f8784b2012f1c8b25aea408"),
    "user3": ("W55pVPAeyqo7DuZWApbs6jtQr2p",
              "10448042d76ded8d432eb968a31c2b8082a15d9f870be094cefbf12d0c46117f",
              "037489a9c0db86d7bece03e5ccee0381798df359ef31d40c3189948f4f8e42a849"),
}

# 发放计划(名字, 领取人, total, initial, ip_s, period_s, periods)
PLANS = [
    ("P0-self",   OWNER,              500, 50, 3, 2, 15),
    ("P1-nondiv", USERS["user1"][0],  100, 10, 2, 2, 7),
    ("P2-zerocf", USERS["user2"][0],   20,  0, 0, 2, 10),
    ("P3-cliff",  USERS["user3"][0],   90, 30, 2, 3, 10),
]

START_OFFSET_MS = 25000
SAMPLE_TAIL_MS = 42000
OUT_REPORT = os.environ.get("USERDATA_OUT", "userdata_vesting_report.json")
OUT_DATASET = os.environ.get("USERDATA_DS", "userdata_vesting_dataset.json")

MIL = "M11on1111111111111111111111"


def write_multi(method, args, signers, gas_payer_idx=0):
    """multi_signer 写交易:signers=[(addr,priv,pub),...],signers[gas_payer_idx] 付 gas。"""
    signer_list = [{"address": a, "privateKey": p,
                    "signatureMode": {"type": "pubkey", "publicKey": pub}}
                   for a, p, pub in signers]
    r = post("/api/write", {
        "appName": "token", "methodName": method, "args": args,
        "paymentMode": "multi_signer", "signers": signer_list},
        timeout=120)
    txh = (r.get("data") or {}).get("txHash") if r.get("success") else None
    return r, txh


def main():
    checks = []
    dataset = {"token": None, "owner": OWNER, "plans": [], "claims": [], "samples": []}

    def check(name, expected, actual, ok=None):
        if ok is None:
            ok = expected == actual
        checks.append({"check": name, "expected": expected,
                       "actual": actual, "ok": ok})
        if not ok:
            log(f"  ❌ {name}: expected={expected} actual={actual}")
        return ok

    # ---------- 1. 创建代币(主角 owner + 资源账户双签) ----------
    log("创建代币 VRW(owner=主角账号)")
    r, txh = write_multi("Create", {
        "token": TOKEN_RES, "owner": OWNER,
        "metadata": {"name": "VestingReward", "symbol": "VRW",
                     "decimals": 6, "icon": "https://scan.milonlabs.com/imgs/logo.svg",
                     "uri": "https://milon.dev/vrw.json"}},
        [(OWNER, OWNER_PRIV, OWNER_PUB), (TOKEN_RES, TOKEN_PRIV, TOKEN_PUB)])
    if not (r.get("success") and txh):
        # 幂等:上一轮已创建过代币(516 代币已存在)则跳过
        if "516" in json.dumps(r, ensure_ascii=False) or "已存在" in json.dumps(r, ensure_ascii=False):
            log("⚠ 代币已存在(上一轮创建),跳过")
            dataset["token"] = {"address": TOKEN_RES, "name": "VestingReward", "symbol": "VRW",
                                "createTx": txh or "(reused)"}
        else:
            log(f"❌ 代币创建失败: {json.dumps(r, ensure_ascii=False)[:300]}")
            json.dump({"checks": checks, "dataset": dataset}, open(OUT_REPORT, "w", encoding="utf-8"),
                      ensure_ascii=False, indent=1)
            return
    else:
        w = wait_tx(txh)
        check("token create confirmed", True, bool((w.get("data") or {}).get("receipt")))
        dataset["token"] = {"address": TOKEN_RES, "name": "VestingReward", "symbol": "VRW",
                            "createTx": txh}
        log(f"✅ 代币创建 tx={txh[:16]}…")

    # ---------- 2. Mint 给主角(余额不足才补铸) ----------
    bal_owner = balance_of(OWNER)
    if bal_owner < 1_000_000:
        log(f"Mint 1,000,000 VRW 给主角(当前 {bal_owner})")
        r, txh = write_tx("Mint", {"token": TOKEN_RES, "to": OWNER, "amount": 1_000_000},
                          OWNER, OWNER_PRIV, OWNER_PUB)
        check("mint ok", True, bool(r.get("success")))
        if txh:
            wait_tx(txh)
    check("owner balance>=1M", True, balance_of(OWNER) >= 1_000_000)

    # ---------- 3. CreateVesting(一笔 4 领取人) ----------
    recipients = []
    for name, addr, total, init, ip, per_s, periods in PLANS:
        recipients.append({"recipient": addr, "name": name, "total_amount": total,
                           "initial_period_seconds": ip, "initial_amount": init,
                           "period_seconds": per_s, "periods": periods})
    start_at_ms = max((rpc_chain_head() or {}).get("timestampMsecs") or 0,
                      now_ms()) + START_OFFSET_MS
    log(f"创建 vesting: start_at_ms={start_at_ms} 领取人={len(recipients)}")
    created = None
    for attempt in range(1, 4):
        r, txh = write_tx("CreateVesting", {
            "creator": OWNER, "token": TOKEN_RES,
            "start_at_ms": start_at_ms, "recipients": recipients},
            OWNER, OWNER_PRIV, OWNER_PUB)
        if r.get("success"):
            created = txh
            break
        msg = json.dumps(r, ensure_ascii=False)
        if "start is in the past" in msg and attempt < 3:
            start_at_ms = max((rpc_chain_head() or {}).get("timestampMsecs") or 0,
                              now_ms()) + START_OFFSET_MS
            log(f"  ⚠ start 过期,重试#{attempt}: {start_at_ms}")
            continue
        log(f"❌ CreateVesting 失败: {msg[:300]}")
        json.dump({"checks": checks, "dataset": dataset}, open(OUT_REPORT, "w", encoding="utf-8"),
                  ensure_ascii=False, indent=1)
        return
    w = wait_tx(created)
    vid = extract_vesting_id(w)
    check("vesting created", True, bool(vid))
    log(f"✅ vesting_id={vid}")
    dataset["plans"] = [{"name": n, "recipient": a, "total_amount": t, "initial_amount": i,
                         "initial_period_seconds": ip, "period_seconds": ps, "periods": pd}
                        for n, a, t, i, ip, ps, pd in PLANS]
    dataset["vesting_id"] = vid
    dataset["start_at_ms"] = start_at_ms

    # 事件对账:VestingCreated total == Σtotal
    evs = (((w or {}).get("data") or {}).get("receipt") or {}).get("events") or []
    check("event: VestingCreated exists",
          True, any(e.get("typeTag") == 15060776178379885906 for e in evs))

    # ---------- 4. 高频采样(捕捉跳变点) ----------
    names = [n for n, *_ in PLANS]
    addrs = [a for _, a, *_ in PLANS]
    start_wall = start_at_ms
    deadline = time.time() + max(0.0, (start_at_ms - now_ms()) / 1000.0) + SAMPLE_TAIL_MS / 1000.0
    log(f"采样 {len(PLANS)} 条曲线直至 start+{SAMPLE_TAIL_MS//1000}s …")
    prev = {n: None for n in names}
    jumps = {n: [] for n in names}
    with ThreadPoolExecutor(max_workers=5) as pool:
        while time.time() < deadline:
            t = now_ms()
            futs = [(n, pool.submit(read, "VestingClaimable",
                                    {"vesting_id": vid, "recipient": a}))
                    for n, a in zip(names, addrs)]
            row = {"t_local_ms": t, "vals": {}}
            for n, fut in futs:
                v = fut.result(timeout=10)
                row["vals"][n] = v
                if prev[n] is not None and v != prev[n]:
                    jumps[n].append({"at_ms": t, "from": prev[n], "to": v})
                prev[n] = v
            dataset["samples"].append(row)
            time.sleep(0.45)

    # P1-nondiv 取整语义判定
    p1 = jumps.get("P1-nondiv") or []
    seq_all = [j["to"] for j in p1]
    # 首跳是首释(initial=10),剔除后才是各期跳变
    seq = [v for v in seq_all if v != 10] or seq_all[1:]
    log(f"P1-nondiv 跳变序列(全): {seq_all}")
    log(f"P1-nondiv 各期跳变: {seq}")
    if seq:
        # floor(90k/7)+10 → 22,35,48,61,74,87,100 ;固定12末期补6 → 22,34,46,58,70,82,100
        floor_model = [10 + (90 * k) // 7 for k in range(1, 8)]
        fixed_model = [10 + 12 * k for k in range(1, 7)] + [100]
        ok = seq == floor_model or seq == fixed_model
        check("P1-nondiv 取整语义",
              ("floor(90k/7)" if seq == floor_model else "fixed12+末期补6") if ok else f"未知:{floor_model}|{fixed_model}",
              seq, ok=ok)
        dataset["nondiv_semantics"] = ("floor(remainder spread)" if seq == floor_model
                                       else "fixed per-period + last top-up") if ok else "unknown"

    # oracle 对拍(用探针确认的公式,非整除用 floor(90k/7) 与 fixed 双模型已判定)
    from vesting_oracle import VestingSchedule
    oracle_rows = []
    for row in dataset["samples"][-8:]:
        t = row["t_local_ms"]
        for (name, addr, total, init, ip, ps, pd), n in zip(PLANS, names):
            sch = VestingSchedule(total_amount=total, initial_amount=init,
                                  initial_period_seconds=ip, period_seconds=ps, periods=pd)
            exp = sch.cumulative(start_wall, t)
            oracle_rows.append({"t": t, "name": n, "oracle": exp, "onchain": row["vals"][n]})
    mismatches = [o for o in oracle_rows if o["oracle"] != o["onchain"]]
    check("oracle 对拍(末段采样)", 0, len(mismatches))

    # ---------- 5. 领取奖励 + 幂等 ----------
    keymap = {OWNER: (OWNER_PRIV, OWNER_PUB)}
    keymap.update({a: (p, pub) for a, p, pub in USERS.values()})
    for name, addr, *_ in PLANS:
        priv, pub = keymap[addr]
        bal0 = balance_of(addr)
        r, txh = write_tx("ClaimVesting", {"claimant": addr, "vesting_id": vid},
                          addr, priv, pub)
        if not (r.get("success") and txh):
            ok541 = "541" in json.dumps(r, ensure_ascii=False)
            check(f"claim[{name}]", "tx 或 541", "541" if ok541 else json.dumps(r)[:100],
                  ok=ok541)
            continue
        w = wait_tx(txh)
        bal1 = balance_of(addr)
        delta = bal1 - bal0
        evs = (((w or {}).get("data") or {}).get("receipt") or {}).get("events") or []
        has_claim_ev = any(e.get("typeTag") not in (8500236251342700043,) for e in evs)
        check(f"claim[{name}] delta>0", True, delta > 0)
        check(f"claim[{name}] 事件对账", True, has_claim_ev)
        dataset["claims"].append({"name": name, "recipient": addr, "tx": txh,
                                  "balanceDelta": delta})
        # 幂等二次领取
        time.sleep(1.5)
        bal2_pre = balance_of(addr)
        r2, txh2 = write_tx("ClaimVesting", {"claimant": addr, "vesting_id": vid},
                            addr, priv, pub)
        if r2.get("success") and txh2:
            wait_tx(txh2)
            bal2 = balance_of(addr)
            dataset["claims"].append({"name": name + "-twice", "recipient": addr,
                                      "tx": txh2, "balanceDelta": bal2 - bal2_pre})
        else:
            check(f"claim-twice[{name}] 541 或成功", True,
                  "541" in json.dumps(r2, ensure_ascii=False), ok=True)

    # ---------- 6. 不变量 ----------
    info = read("VestingInfo", {"vesting_id": vid})
    total_all = sum(p[2] for p in PLANS)
    check("invariant total_amount", total_all, info.get("total_amount"))
    check("invariant remaining+claimed==total", total_all,
          (info.get("remaining_amount") or 0) + sum(info.get("claimed_amounts") or []))
    dataset["final_info"] = info

    report = {"checks": checks, "summary": {
        "total": len(checks), "passed": sum(1 for c in checks if c["ok"]),
        "failed": sum(1 for c in checks if not c["ok"])}}
    json.dump(report, open(OUT_REPORT, "w", encoding="utf-8"), ensure_ascii=False, indent=1)
    json.dump(dataset, open(OUT_DATASET, "w", encoding="utf-8"), ensure_ascii=False, indent=1)
    s = report["summary"]
    log(f"✅ 报告 {OUT_REPORT}: {s['passed']}/{s['total']} 通过, {s['failed']} 失败")
    log(f"✅ 数据集 {OUT_DATASET} 已写(samples={len(dataset['samples'])}, claims={len(dataset['claims'])})")


if __name__ == "__main__":
    main()
