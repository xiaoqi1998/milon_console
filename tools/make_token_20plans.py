# -*- coding: utf-8 -*-
"""建新代币 PLN,给 2rHKRGW4vftL9rtWFnJSj7vhWNwJ 挂 20 个分配计划(一笔 CreateVesting)。

背景:新链同 (creator,token) 只能建一个 vesting(539 回归),但一笔交易的
recipients 是 vec<VestingRecipient>,同一 vesting 内可挂多行领取配置——
20 个"分配计划"以 20 行 recipients 呈现,全部指向同一领取人,配置梯度化:
全立释 / 零首释线性 / cliff / 长短周期 等。
start_at_ms 取 max(链头,墙钟)+30s(不能在过去,537)。
输出 token_20plans_report.json。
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

# user3 账户作代币资源账户(此前仅当过领取人,不影响)
TOKEN_RES = "W55pVPAeyqo7DuZWApbs6jtQr2p"
TOKEN_PRIV = "10448042d76ded8d432eb968a31c2b8082a15d9f870be094cefbf12d0c46117f"
TOKEN_PUB = "037489a9c0db86d7bece03e5ccee0381798df359ef31d40c3189948f4f8e42a849"

RECIPIENT = "2rHKRGW4vftL9rtWFnJSj7vhWNwJ"   # 唯一领取人,20 个计划全给它
RECIPIENT_PRIV = "f7c4b028d203b290184688a08f5e726c8db284e4e7c9fc30d0a842801fc143b9"  # secp256k1(用户提供)
SYMBOL = "PLN"
OUT = "token_20plans_report.json"

# 20 个分配计划:(total, initial, initial_period_s, period_s, periods)
# 每期量 = (total-initial)//periods 均 >0;覆盖 立释/零首释/cliff/长周期 梯度
PLANS = [
    (1_000_000,   999_990, 1,  1, 10),    # 01 近似全立释(remaining 须>0,每期 1)
    (2_000_000,         0, 5,  5, 10),    # 02 零首释线性
    (3_000_000,   300_000, 10, 10,  9),    # 03 10% 首释
    (1_500_000,   500_000, 1, 30, 10),    # 04 短cliff长周期
    (5_000_000, 1_000_000, 60, 60,  8),    # 05 分钟级
    (4_000_000,   400_000, 3,  7, 16),    # 06 不整除(余数末期补)
    (2_500_000, 1_250_000, 2,  4, 10),    # 07 半数首释
    (6_000_000,         0, 1,  2, 30),    # 08 密集线性
    (8_000_000, 2_000_000, 15, 15, 12),    # 09 大额
    (3_500_000,   700_000, 8, 12, 14),    # 10
    (7_000_000, 3_500_000, 4,  4, 10),    # 11
    (9_000_000,   900_000, 20, 20,  9),    # 12
    (2_200_000, 1_100_000, 1,  1, 11),    # 13 秒级短周期
    (4_400_000,   440_000, 6,  6, 22),    # 14
    (5_500_000, 2_750_000, 2,  8, 10),    # 15
    (6_600_000,   660_000, 12, 18, 11),    # 16
    (8_800_000, 4_400_000, 5,  5, 11),    # 17
    (1_200_000,   120_000, 9,  9,  9),    # 18
    (9_900_000, 4_950_000, 3,  6, 20),    # 19
    (5_000_000, 2_500_000, 1, 10, 10),    # 20
]
MINT = 100_000_000  # 锁定总和约 9300 万,铸 1 亿


def main():
    import ecdsa
    pub = ecdsa.SigningKey.from_string(bytes.fromhex(RECIPIENT_PRIV),
                                       curve=ecdsa.SECP256k1
                                       ).get_verifying_key().to_string("compressed").hex()
    report = {"recipient": {"address": RECIPIENT, "privateKey": RECIPIENT_PRIV,
                            "publicKey": pub, "keyType": "secp256k1"},
              "owner": OWNER, "token": None, "vesting_id": None, "plans": []}

    # 1. 建代币(幂等:已存在则跳过)
    meta = None
    try:
        meta = read("Metadata", {"token": TOKEN_RES})
    except Exception:
        pass
    if not meta or isinstance(meta, dict):
        log(f"建代币 {SYMBOL}(owner=22KH,资源={TOKEN_RES})")
        r, txh = write_multi("Create", {
            "token": TOKEN_RES, "owner": OWNER,
            "metadata": {"name": "PlanToken20", "symbol": SYMBOL, "decimals": 6,
                         "icon": "https://scan.milonlabs.com/imgs/logo.svg",
                         "uri": "https://milon.dev/pln.json"}},
            [(OWNER, OWNER_PRIV, OWNER_PUB), (TOKEN_RES, TOKEN_PRIV, TOKEN_PUB)])
        if not txh:
            msg = json.dumps(r, ensure_ascii=False)
            if "516" not in msg and "已存在" not in msg:
                log(f"代币创建失败: {msg[:300]}")
                json.dump(report, open(OUT, "w", encoding="utf-8"), ensure_ascii=False, indent=1)
                return
            log("代币已存在,跳过")
        else:
            wait_tx(txh)
        meta = read("Metadata", {"token": TOKEN_RES})
    log(f"代币: {meta}")

    # 2. Mint
    bal = read("BalanceOf", {"token": TOKEN_RES, "account": OWNER})
    bal = 0 if isinstance(bal, dict) else int(bal)
    need = sum(p[0] for p in PLANS)
    if bal < need:
        log(f"owner 余额 {bal},需 {need},Mint {MINT}")
        r, txh = write_tx("Mint", {"token": TOKEN_RES, "to": OWNER, "amount": MINT},
                          OWNER, OWNER_PRIV, OWNER_PUB)
        if not txh:
            log(f"Mint 失败: {json.dumps(r, ensure_ascii=False)[:300]}")
            return
        wait_tx(txh)

    # 3. 一笔 CreateVesting 挂 20 个计划
    head = rpc_chain_head()
    start = max((head or {}).get("timestampMsecs") or 0, now_ms()) + 30_000
    recipients = [
        {"recipient": RECIPIENT, "name": f"plan-{i+1:02d}",
         "total_amount": t, "initial_period_seconds": ip,
         "initial_amount": ia, "period_seconds": ps, "periods": n}
        for i, (t, ia, ip, ps, n) in enumerate(PLANS)]
    log(f"CreateVesting: start={start} (+30s), 20 计划, 锁定 {need}")
    r, txh = write_tx("CreateVesting", {
        "creator": OWNER, "token": TOKEN_RES,
        "start_at_ms": start, "recipients": recipients},
        OWNER, OWNER_PRIV, OWNER_PUB)
    if not txh:
        log(f"CreateVesting 失败: {json.dumps(r, ensure_ascii=False)[:400]}")
        report["create_error"] = json.dumps(r, ensure_ascii=False)[:800]
        json.dump(report, open(OUT, "w", encoding="utf-8"), ensure_ascii=False, indent=1)
        return
    w = wait_tx(txh)
    vid = extract_vesting_id(w)
    log(f"✅ tx={txh[:20]}… vesting_id={vid}")
    report.update({"token": TOKEN_RES, "symbol": SYMBOL, "start_at_ms": start,
                   "txHash": txh, "vesting_id": vid})

    # 4. 回读验证
    info = read("VestingInfo", {"vesting_id": vid})
    report["info"] = info
    if isinstance(info, dict):
        recs = info.get("recipients") or []
        log(f"链上 recipients 行数={len(recs)} total_amount={info.get('total_amount')} "
            f"remaining={info.get('remaining_amount')}")
        ok = (len(recs) == 20
              and all(x.get("recipient") == RECIPIENT for x in recs)
              and info.get("total_amount") == need)
        report["verify_20_plans_for_recipient"] = ok
        log(f"校验 20 计划且全部指向领取人: {'✅' if ok else '❌'}")

    json.dump(report, open(OUT, "w", encoding="utf-8"), ensure_ascii=False, indent=1)
    log(f"报告已写 {OUT}")


if __name__ == "__main__":
    main()
