# -*- coding: utf-8 -*-
"""批量建 PLN 系代币(02..20),每个各挂 1 个 vesting,领取人全部 2rHKRG…。

链端约束(2026-11-17 实测):一 token 只能一个 vesting(539 回归)、vesting 内
recipient 地址不可重复(duplicate recipient)、start_at_ms 不能在过去(537)、
remaining=(total-initial) 须为正且每期量>0、icon 长度 1..=512。
→ "同一地址 20 个计划" = 20 个代币各 1 计划。PLN(01) 已建,本脚本建 02..20。
断点续跑:每完成一个代币立即落盘 token_20plans_report.json。
"""
import json
import os
import sys
import time

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
sys.stdout.reconfigure(encoding="utf-8", errors="replace")
from verify_vesting import read, write_tx, wait_tx, now_ms, rpc_chain_head, log  # noqa: E402
from probe_vesting_semantics import extract_vesting_id  # noqa: E402
from probe_vesting_start_past import write_multi, OWNER, OWNER_PRIV, OWNER_PUB  # noqa: E402

RECIPIENT = "2rHKRGW4vftL9rtWFnJSj7vhWNwJ"
RECIPIENT_PRIV = "f7c4b028d203b290184688a08f5e726c8db284e4e7c9fc30d0a842801fc143b9"
OUT = "token_20plans_report.json"
ICON = "https://scan.milonlabs.com/imgs/logo.svg"

# 19 个新资源账户(make_pln20 前置生成)
RES = json.load(open(os.path.join(os.path.dirname(__file__), "_pln20_res_accounts.json"),
                    encoding="utf-8"))

# 计划 02..20 的配置(total, initial, ip_s, per_s, periods);01 已在 PLN 链上
# (实际生效:total=1_000_000 initial=100_000 ip=1 per=1 periods=9)
PLANS = [
    (2_000_000,         0, 5,  5, 10),    # 02 零首释线性
    (3_000_000,   300_000, 10, 10,  9),    # 03 10% 首释
    (1_500_000,   500_000, 1, 30, 10),    # 04 短cliff长周期
    (5_000_000, 1_000_000, 60, 60,  8),    # 05 分钟级
    (4_000_000,   400_000, 3,  7, 16),    # 06 不整除
    (2_500_000, 1_250_000, 2,  4, 10),    # 07 半数首释
    (6_000_000,         0, 1,  2, 30),    # 08 密集线性
    (8_000_000, 2_000_000, 15, 15, 12),    # 09 大额
    (3_500_000,   700_000, 8, 12, 14),    # 10
    (7_000_000, 3_500_000, 4,  4, 10),    # 11
    (9_000_000,   900_000, 20, 20,  9),    # 12
    (2_200_000, 1_100_000, 1,  1, 11),    # 13 秒级
    (4_400_000,   440_000, 6,  6, 22),    # 14
    (5_500_000, 2_750_000, 2,  8, 10),    # 15
    (6_600_000,   660_000, 12, 18, 11),    # 16
    (8_800_000, 4_400_000, 5,  5, 11),    # 17
    (1_200_000,   120_000, 9,  9,  9),    # 18
    (9_900_000, 4_950_000, 3,  6, 20),    # 19
    (5_000_000, 2_500_000, 1, 10, 10),    # 20
]

PLN01 = {"no": 1, "symbol": "PLN", "token": "W55pVPAeyqo7DuZWApbs6jtQr2p",
         "vesting_id": "2ciQQVibWkj66Yumz6nXWeKCTtMd",
         "plan": [1_000_000, 100_000, 1, 1, 9]}


def load_report():
    if os.path.exists(OUT):
        try:
            return json.load(open(OUT, encoding="utf-8"))
        except Exception:
            pass
    return {"recipient": {"address": RECIPIENT, "privateKey": RECIPIENT_PRIV,
                          "keyType": "secp256k1"},
            "owner": OWNER, "tokens": [], "note": "PLN=01 已建;02..20 各一 token 一 vesting"}


def main():
    report = load_report()
    done_syms = {t.get("symbol") for t in report["tokens"] if t.get("vesting_id")}
    log(f"已完成: {sorted(done_syms) or '无'},领取人={RECIPIENT}")
    for i, (total, init, ip, per, n) in enumerate(PLANS):
        no = i + 2
        sym = f"P{no:02d}"
        if sym in done_syms:
            continue
        res = RES[i]
        meta = {"name": f"PlanToken-{no}", "symbol": sym, "decimals": 6,
                "icon": ICON, "uri": f"https://milon.dev/pln{no:02d}.json"}
        entry = {"no": no, "symbol": sym, "token": res["address"],
                 "plan": {"total": total, "initial": init,
                          "initial_period_s": ip, "period_s": per, "periods": n}}
        log(f"--- {sym} token={res['address'][:10]}… plan={total}/{init}/{ip}s/{per}s×{n}")
        # 1. Create(幂等)
        try:
            r, txh = write_multi("Create", {"token": res["address"], "owner": OWNER,
                                            "metadata": meta},
                                 [(OWNER, OWNER_PRIV, OWNER_PUB),
                                  (res["address"], res["privateKey"], res["publicKey"])])
            if not txh:
                msg = json.dumps(r, ensure_ascii=False)
                if "516" not in msg and "已存在" not in msg:
                    entry["error_create"] = msg[:200]
                    report["tokens"].append(entry)
                    json.dump(report, open(OUT, "w", encoding="utf-8"),
                              ensure_ascii=False, indent=1)
                    log(f"  ❌ create: {msg[:150]}")
                    continue
                log("  代币已存在,跳过")
            else:
                wait_tx(txh)
        except Exception as e:
            entry["error_create"] = str(e)[:200]
            log(f"  ❌ create ex: {e}")
            continue
        # 2. Mint(total)
        try:
            r, txh = write_tx("Mint", {"token": res["address"], "to": OWNER, "amount": total},
                              OWNER, OWNER_PRIV, OWNER_PUB)
            if not txh:
                entry["error_mint"] = json.dumps(r, ensure_ascii=False)[:200]
                report["tokens"].append(entry)
                json.dump(report, open(OUT, "w", encoding="utf-8"),
                          ensure_ascii=False, indent=1)
                log(f"  ❌ mint: {entry['error_mint'][:120]}")
                continue
            wait_tx(txh)
        except Exception as e:
            entry["error_mint"] = str(e)[:200]
            log(f"  ❌ mint ex: {e}")
            continue
        # 3. CreateVesting(1 行领取人;start 过期自动重试)
        recipients = [{"recipient": RECIPIENT, "name": f"plan-{no:02d}",
                       "total_amount": total, "initial_period_seconds": ip,
                       "initial_amount": init, "period_seconds": per, "periods": n}]
        start = max((rpc_chain_head() or {}).get("timestampMsecs") or 0, now_ms()) + 30_000
        vid = None
        for attempt in range(3):
            try:
                r, txh = write_tx("CreateVesting", {
                    "creator": OWNER, "token": res["address"],
                    "start_at_ms": start, "recipients": recipients},
                    OWNER, OWNER_PRIV, OWNER_PUB)
            except Exception as e:
                entry["error_vesting"] = str(e)[:200]
                log(f"  ❌ vesting ex: {e}")
                break
            if r.get("success") and txh:
                w = wait_tx(txh)
                vid = extract_vesting_id(w)
                entry.update({"txHash": txh, "vesting_id": vid, "start_at_ms": start})
                log(f"  ✅ vesting_id={vid}")
                break
            body = json.dumps(r, ensure_ascii=False)
            if "start is in the past" in body and attempt < 2:
                start = max((rpc_chain_head() or {}).get("timestampMsecs") or 0,
                            now_ms()) + 30_000
                log(f"  ⚕ start 过期,重试 start={start}")
                continue
            entry["error_vesting"] = body[:250]
            log(f"  ❌ vesting: {body[:150]}")
            break
        if vid:
            done_syms.add(sym)
        report["tokens"].append(entry)
        json.dump(report, open(OUT, "w", encoding="utf-8"), ensure_ascii=False, indent=1)
        time.sleep(0.5)
    # 汇总
    ok = [t for t in report["tokens"] if t.get("vesting_id")]
    log(f"=== 完成 {len(ok)} 个 vesting(含 PLN-01 共 {len(ok)+1 if any(t.get('symbol')=='PLN' for t in ok) else len(ok)})")
    json.dump(report, open(OUT, "w", encoding="utf-8"), ensure_ascii=False, indent=1)


if __name__ == "__main__":
    main()
