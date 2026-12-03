# -*- coding: utf-8 -*-
"""Verify the 1000x1 + 1x100 SFT distribution and emit the final dataset.

Usage:
  python tools/verify_sft_distribution.py [--workers 16]
"""
import argparse
import json
import time
import urllib.request
from concurrent.futures import ThreadPoolExecutor, as_completed

BASE = "http://127.0.0.1:18080"
SFT = "4T8N2EXrnQqc2gZV4LTTyfHoHbUH"
SLOT_ID = 1
SFT_PRIVATE_KEY = "3fb44e01411591f1e58dffe1585e4e51197a0fc80929a58f2402da4e7ef28dda"
SFT_TX = "f27514e97f63a136b48635a19514968e9ef8b1903a3a11d2ebcaec59420e0f45"
SLOT_TX = "95c0e10b42e7ef49e48a58dc2abe521f37c44f1e3373e1ba52b5644411cd42a7"


def post(path, payload, timeout=60):
    req = urllib.request.Request(
        BASE + path, data=json.dumps(payload).encode(), headers={"Content-Type": "application/json"}
    )
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        return json.loads(resp.read().decode())


def read(method, args, retries=3):
    last = None
    for attempt in range(retries):
        try:
            res = post("/api/read", {"appName": "sftoken", "methodName": method, "args": args})
            if res.get("success"):
                return res.get("data")
            last = res
        except Exception as exc:  # transient HTTP/RPC errors
            last = str(exc)
        time.sleep(0.2 * (attempt + 1))
    raise RuntimeError(f"{method} {args} failed: {last}")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--workers", type=int, default=16)
    ap.add_argument("--holders", default="sft_1000x1_holders.json")
    ap.add_argument("--mint", default="sft_1000x1_mint_result.json")
    ap.add_argument("--out", default="sft_1000x1_dataset.json")
    args = ap.parse_args()

    ds = json.load(open(args.holders, encoding="utf-8"))
    mint = json.load(open(args.mint, encoding="utf-8"))
    holders = ds["holders"]
    whale = ds["whale"]
    total = len(holders)

    checks = []

    def check(holder, token_id, expected):
        bal = read("BalanceOf", {"sft": SFT, "token_id": token_id, "owner": holder["address"]})
        slot = read("SlotOf", {"sft": SFT, "token_id": token_id})
        return {
            "name": holder["name"],
            "address": holder["address"],
            "tokenId": token_id,
            "expected": expected,
            "balance": bal,
            "slotId": slot,
            "ok": bal == expected and slot == SLOT_ID,
        }

    jobs = [(h, i + 1, 1) for i, h in enumerate(holders)]
    jobs.append((whale, total + 1, 100))

    with ThreadPoolExecutor(max_workers=args.workers) as pool:
        futures = [pool.submit(check, h, tid, exp) for h, tid, exp in jobs]
        for fut in as_completed(futures):
            checks.append(fut.result())

    checks.sort(key=lambda c: c["tokenId"])
    failed = [c for c in checks if not c["ok"]]
    holder_checks = checks[:total]
    whale_check = checks[total]

    meta = read("SftMetadata", {"sft": SFT})
    slot_info = read("SlotInfo", {"sft": SFT, "slot_id": SLOT_ID})
    owner = read("SftOwnerOf", {"sft": SFT})
    mint_authority = read("MintAuthority", {"sft": SFT})
    transferable = read("IsSlotTransferable", {"sft": SFT, "slot_id": SLOT_ID})

    balances = [c["balance"] for c in checks]
    histogram = {}
    for b in balances:
        histogram[str(b)] = histogram.get(str(b), 0) + 1

    result = {
        "network": "devNet",
        "chainId": 900000001,
        "createdAt": time.strftime("%Y-%m-%dT%H:%M:%S%z"),
        "sft": {
            "address": SFT,
            "privateKey": SFT_PRIVATE_KEY,
            "owner": owner,
            "mintAuthority": mint_authority,
            "metadata": meta,
            "slotId": SLOT_ID,
            "slotInfo": slot_info,
            "slotTransferable": transferable,
            "createTxHash": SFT_TX,
            "slotTxHash": SLOT_TX,
        },
        "distribution": {
            "holdersWith1": sum(1 for c in checks if c["balance"] == 1),
            "holdersWith100": sum(1 for c in checks if c["balance"] == 100),
            "distinctHolders": len(checks),
            "tokenIds": total + 1,
            "totalShares": sum(balances),
            "histogram": histogram,
        },
        "holders": [
            {
                "name": c["name"],
                "address": c["address"],
                "tokenId": c["tokenId"],
                "balance": c["balance"],
                "privateKey": holders[c["tokenId"] - 1]["privateKey"],
                "publicKey": holders[c["tokenId"] - 1]["publicKey"],
            }
            for c in holder_checks
        ],
        "whale": {
            "name": whale["name"],
            "address": whale["address"],
            "tokenId": whale_check["tokenId"],
            "balance": whale_check["balance"],
            "privateKey": whale["privateKey"],
            "publicKey": whale["publicKey"],
        },
        "mint": mint,
        "verification": {
            "checked": len(checks),
            "passed": len(checks) - len(failed),
            "failed": failed,
            "sampleFirst": checks[0],
            "sampleLastHolder": checks[total - 1],
            "whale": whale_check,
        },
    }

    json.dump(result, open(args.out, "w", encoding="utf-8"), ensure_ascii=False, indent=2)
    print(json.dumps({
        "sft": SFT,
        "distribution": result["distribution"],
        "verified": result["verification"]["passed"],
        "failed": len(failed),
        "whaleToken": whale_check["tokenId"],
        "whaleBalance": whale_check["balance"],
        "out": args.out,
    }, ensure_ascii=False, indent=2))
    if failed:
        print("FAILED SAMPLES:", json.dumps(failed[:10], ensure_ascii=False, indent=2))
        raise SystemExit(1)


if __name__ == "__main__":
    main()
