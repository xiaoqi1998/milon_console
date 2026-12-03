# -*- coding: utf-8 -*-
"""一个代币 + 一个 vesting 内 20 条分配计划(owner=2rHKRG…)。

用户澄清后的正确形态:代币归 2rHKRG…(用户私钥,secp256k1),它名下唯一
vesting 的 recipients 挂 20 行(链端:同 vesting 内地址不可重复 → 20 个
不同领取地址;一 token 只能一个 vesting → 全部 20 行进这一笔)。
流程:22KH 转 MIL → 建币(owner=2rHKRG)→ Mint → CreateVesting(20 行)。
输出 one_token_20plans_report.json。
"""
import json
import os
import sys
import urllib.request

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
sys.stdout.reconfigure(encoding="utf-8", errors="replace")
import ecdsa  # noqa: E402
from verify_vesting import read, write_tx, wait_tx, now_ms, rpc_chain_head, log, post  # noqa: E402
from probe_vesting_semantics import extract_vesting_id  # noqa: E402
from probe_vesting_start_past import write_multi, OWNER, OWNER_PRIV, OWNER_PUB  # noqa: E402

BOSS = "2rHKRGW4vftL9rtWFnJSj7vhWNwJ"
BOSS_PRIV = "f7c4b028d203b290184688a08f5e726c8db284e4e7c9fc30d0a842801fc143b9"  # secp256k1
BOSS_PUB = ecdsa.SigningKey.from_string(bytes.fromhex(BOSS_PRIV), curve=ecdsa.SECP256k1
                                        ).get_verifying_key().to_string("compressed").hex()
MIL = "M11on1111111111111111111111"
ICON = "https://scan.milonlabs.com/imgs/logo.svg"
OUT = "one_token_20plans_report.json"

# 20 条分配计划配置(total, initial, ip_s, per_s, periods),每期量>0 均已核算
PLANS = [
    (1_000_000,   100_000, 1,  1,  9),
    (2_000_000,         0, 5,  5, 10),
    (3_000_000,   300_000, 10, 10,  9),
    (1_500_000,   500_000, 1, 30, 10),
    (5_000_000, 1_000_000, 60, 60,  8),
    (4_000_000,   400_000, 3,  7, 16),
    (2_500_000, 1_250_000, 2,  4, 10),
    (6_000_000,         0, 1,  2, 30),
    (8_000_000, 2_000_000, 15, 15, 12),
    (3_500_000,   700_000, 8, 12, 14),
    (7_000_000, 3_500_000, 4,  4, 10),
    (9_000_000,   900_000, 20, 20,  9),
    (2_200_000, 1_100_000, 1,  1, 11),
    (4_400_000,   440_000, 6,  6, 22),
    (5_500_000, 2_750_000, 2,  8, 10),
    (6_600_000,   660_000, 12, 18, 11),
    (8_800_000, 4_400_000, 5,  5, 11),
    (1_200_000,   120_000, 9,  9,  9),
    (9_900_000, 4_950_000, 3,  6, 20),
    (5_000_000, 2_500_000, 1, 10, 10),
]
MINT = 100_000_000


def gen_account():
    req = urllib.request.Request("http://127.0.0.1:18080/api/accounts/generate",
                                 data=b"{}", headers={"Content-Type": "application/json"})
    return json.loads(urllib.request.urlopen(req, timeout=15).read())["data"]


def main():
    total_lock = sum(p[0] for p in PLANS)
    report = {"owner": {"address": BOSS, "privateKey": BOSS_PRIV,
                        "publicKey": BOSS_PUB, "keyType": "secp256k1"},
              "plans": [{"total": t, "initial": ia, "initial_period_s": ip,
                         "period_s": ps, "periods": n} for t, ia, ip, ps, n in PLANS],
              "totalLock": total_lock}
    json.dump(report, open(OUT, "w", encoding="utf-8"), ensure_ascii=False, indent=1)

    # 0. BOSS 的 MIL 余额(付 gas),不足则 22KH 转 1 MIL
    bal = read("BalanceOf", {"token": MIL, "account": BOSS})
    bal = 0 if isinstance(bal, dict) else int(bal)
    if bal < 10_000_000:
        log(f"BOSS MIL={bal},22KH 转 1 MIL")
        r, txh = write_tx("Transfer", {"token": MIL, "from": OWNER, "to": BOSS,
                                       "amount": 1_000_000_000}, OWNER, OWNER_PRIV, OWNER_PUB)
        if not txh:
            log(f"❌ 转 MIL 失败: {json.dumps(r, ensure_ascii=False)[:200]}")
            return
        wait_tx(txh)

    # 1. 资源账户(幂等:报告已有则复用)+ 预付 gas(multi_signer 下 ix signer 付 gas)
    if report.get("token", {}).get("address"):
        res = {"address": report["token"]["address"],
               "privateKey": report["token"]["resourcePrivateKey"],
               "publicKey": report["token"]["resourcePublicKey"]}
        log(f"复用资源账户 {res['address']}")
    else:
        res = gen_account()
        report["token"] = {"address": res["address"], "resourcePrivateKey": res["privateKey"],
                           "resourcePublicKey": res["publicKey"]}
        json.dump(report, open(OUT, "w", encoding="utf-8"), ensure_ascii=False, indent=1)
    res_bal = read("BalanceOf", {"token": MIL, "account": res["address"]})
    res_bal = 0 if isinstance(res_bal, dict) else int(res_bal)
    if res_bal < 100_000_000:
        log(f"资源账户 MIL={res_bal},22KH 转 0.2 MIL 作 gas")
        r, txh = write_tx("Transfer", {"token": MIL, "from": OWNER, "to": res["address"],
                                       "amount": 200_000_000}, OWNER, OWNER_PRIV, OWNER_PUB)
        if not txh:
            log(f"❌ 资源账户 gas 转账失败: {json.dumps(r, ensure_ascii=False)[:200]}")
            return
        wait_tx(txh)
    log(f"建币 PLN-X(owner={BOSS},资源={res['address']})")
    r, txh = write_multi("Create", {
        "token": res["address"], "owner": BOSS,
        "metadata": {"name": "PlanToken20X", "symbol": "PLNX", "decimals": 6,
                     "icon": ICON, "uri": "https://milon.dev/plnx.json"}},
        [(res["address"], res["privateKey"], res["publicKey"]), (BOSS, BOSS_PRIV, BOSS_PUB)])
    if not txh:
        log(f"❌ 建币失败: {json.dumps(r, ensure_ascii=False)[:300]}")
        report["error_create"] = json.dumps(r, ensure_ascii=False)[:400]
        json.dump(report, open(OUT, "w", encoding="utf-8"), ensure_ascii=False, indent=1)
        return
    wait_tx(txh)
    log("✅ 建币确认")

    # 2. Mint 给 BOSS
    r, txh = write_tx("Mint", {"token": res["address"], "to": BOSS, "amount": MINT},
                      BOSS, BOSS_PRIV, BOSS_PUB)
    if not txh:
        log(f"❌ Mint 失败: {json.dumps(r, ensure_ascii=False)[:300]}")
        report["error_mint"] = json.dumps(r, ensure_ascii=False)[:400]
        json.dump(report, open(OUT, "w", encoding="utf-8"), ensure_ascii=False, indent=1)
        return
    wait_tx(txh)
    log(f"✅ Mint {MINT} 确认")

    # 3. 20 个领取人地址
    recipients_addrs = []
    for i in range(20):
        a = gen_account()
        recipients_addrs.append({"address": a["address"], "privateKey": a["privateKey"],
                                 "publicKey": a["publicKey"]})
    report["recipients"] = recipients_addrs

    # 4. 一笔 CreateVesting 挂 20 行
    start = max((rpc_chain_head() or {}).get("timestampMsecs") or 0, now_ms()) + 30_000
    recs = [{"recipient": recipients_addrs[i]["address"], "name": f"plan-{i+1:02d}",
             "total_amount": t, "initial_period_seconds": ip,
             "initial_amount": ia, "period_seconds": ps, "periods": n}
            for i, (t, ia, ip, ps, n) in enumerate(PLANS)]
    log(f"CreateVesting: start={start}(+30s), 20 行领取人,锁定 {total_lock}")
    for attempt in range(3):
        r, txh = write_tx("CreateVesting", {"creator": BOSS, "token": res["address"],
                                            "start_at_ms": start, "recipients": recs},
                          BOSS, BOSS_PRIV, BOSS_PUB)
        if r.get("success") and txh:
            break
        body = json.dumps(r, ensure_ascii=False)
        if "start is in the past" in body and attempt < 2:
            start = max((rpc_chain_head() or {}).get("timestampMsecs") or 0,
                        now_ms()) + 30_000
            log(f"  ⚕ start 过期,重试 start={start}")
            continue
        log(f"❌ CreateVesting 失败: {body[:300]}")
        report["error_vesting"] = body[:500]
        json.dump(report, open(OUT, "w", encoding="utf-8"), ensure_ascii=False, indent=1)
        return
    w = wait_tx(txh)
    vid = extract_vesting_id(w)
    report.update({"txHash": txh, "vesting_id": vid, "start_at_ms": start})
    log(f"✅ vesting_id={vid}")

    # 5. 回读验证
    info = read("VestingInfo", {"vesting_id": vid})
    report["vestingInfo"] = info
    if isinstance(info, dict):
        rows = info.get("recipients") or []
        want = {a["address"] for a in recipients_addrs}
        got = {x.get("recipient") for x in rows}
        ok = (len(rows) == 20 and got == want
              and info.get("total_amount") == total_lock
              and info.get("creator") == BOSS)
        report["verify"] = {"rows": len(rows), "all_recipients_match": got == want,
                            "total_lock_ok": info.get("total_amount") == total_lock,
                            "creator_ok": info.get("creator") == BOSS, "PASS": ok}
        log(f"验证: rows={len(rows)} 领取人全对={got == want} "
            f"total={info.get('total_amount')}/{total_lock} creator_ok={info.get('creator') == BOSS} → {'✅ PASS' if ok else '❌'}")
    json.dump(report, open(OUT, "w", encoding="utf-8"), ensure_ascii=False, indent=1)
    log(f"报告已写 {OUT}")


if __name__ == "__main__":
    main()
