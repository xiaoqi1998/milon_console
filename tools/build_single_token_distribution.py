# -*- coding: utf-8 -*-
"""Build a clean SFT whose holder list is one token_id with 1001 holders:
1000 addresses x 1 share + 1 whale x 100 shares.

Flow:
  1. sft-flow: create SFT + transferable slot (no distributions)
  2. Mint 1100 shares into one token_id (token 1) to owner
  3. Transfer 1 share to each of 1000 holder addresses, 100 to whale
  4. Verify every balance and write the final dataset

Usage:
  python tools/build_single_token_distribution.py [--batch 50]
"""
import argparse
import json
import time
import urllib.error
import urllib.request
from concurrent.futures import ThreadPoolExecutor, as_completed

BASE = "http://127.0.0.1:18080"
OWNER = {
    "address": "eK8r3bnEdiJ7DtUEbA9HESgkfEm",
    "privateKey": "bc2e7bb892d502a3e93abefe4be521d7e8cadfbfbf1ca48ecd16b2f152549ea7",
    "publicKey": "023137ccc4b8d538b0f89a16e6611cae9585d3ff57aa5f69e389c4499ab57aef39",
}
SFT_METADATA = {
    "name": "Holder Distribution Demo",
    "symbol": "HDD",
    "coverUrl": "https://milon.test/sft.png",
    "metadata": "https://milon.test/sft.json",
    "attribute": "demo=single-token-1000x1+1x100",
}
SLOT_METADATA = {
    "name": "Holder Slot",
    "attribute": "holders=1000x1+1x100&single-token=true",
}


def post(path, payload, timeout=180):
    req = urllib.request.Request(
        BASE + path, data=json.dumps(payload).encode(), headers={"Content-Type": "application/json"}
    )
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            return json.loads(resp.read().decode())
    except urllib.error.HTTPError as e:
        raise SystemExit(f"HTTP {e.code} {path}: {e.read().decode()}")


def get(path, timeout=180):
    req = urllib.request.Request(BASE + path)
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            return json.loads(resp.read().decode())
    except urllib.error.HTTPError as e:
        raise SystemExit(f"HTTP {e.code} {path}: {e.read().decode()}")


def read(method, args, retries=3):
    last = None
    for attempt in range(retries):
        try:
            res = post("/api/read", {"appName": "sftoken", "methodName": method, "args": args})
            if res.get("success"):
                return res.get("data")
            last = res
        except Exception as exc:
            last = str(exc)
        time.sleep(0.2 * (attempt + 1))
    raise RuntimeError(f"{method} {args} failed: {last}")


def mint_ix(sft, slot_id, to, amount):
    return {
        "appName": "sftoken",
        "methodName": "Mint",
        "args": {
            "minter": OWNER["address"],
            "sft": sft,
            "slot_id": slot_id,
            "to": to,
            "amount": amount,
            "metadata": None,
        },
    }


def transfer_ix(sft, token_id, to, amount):
    return {
        "appName": "sftoken",
        "methodName": "Transfer",
        "args": {
            "owner": OWNER["address"],
            "sft": sft,
            "token_id": token_id,
            "to": to,
            "amount": amount,
        },
    }


def submit_batch(instructions):
    body = {
        "instructions": instructions,
        "paymentMode": "unified_payer_all",
        "payerPrivateKey": OWNER["privateKey"],
        "payerAddress": OWNER["address"],
        "signatureMode": {"type": "pubkey", "publicKey": OWNER["publicKey"]},
    }
    res = post("/api/write/multi", body, timeout=300)
    if not res.get("success"):
        raise SystemExit(f"submit failed: {json.dumps(res, ensure_ascii=False)[:800]}")
    tx_hash = res["data"]["txHash"]
    waited = get(f"/api/transactions/{tx_hash}/wait?timeoutSecs=90", timeout=120)
    if not waited.get("success"):
        raise SystemExit(f"wait failed {tx_hash}: {json.dumps(waited, ensure_ascii=False)[:800]}")
    receipt = (waited.get("data") or {}).get("receipt") or {}
    if receipt.get("state") != 1:
        raise SystemExit(f"tx {tx_hash} state={receipt.get('state')} error={receipt.get('error')}")
    return tx_hash, receipt.get("gasCharged")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--holders", default="sft_1000x1_holders.json")
    ap.add_argument("--batch", type=int, default=50)
    ap.add_argument("--out", default="sft_single_token_1001_holders_dataset.json")
    args = ap.parse_args()

    ds = json.load(open(args.holders, encoding="utf-8"))
    holders = ds["holders"]
    whale = ds["whale"]
    total = len(holders)

    # 1. Create SFT + slot
    create = post(
        "/api/tool/sft-flow",
        {
            "ownerPrivateKey": OWNER["privateKey"],
            "ownerAddress": OWNER["address"],
            "sftMetadata": SFT_METADATA,
            "royaltyBps": 50,
            "slot": {"metadata": SLOT_METADATA, "isTransferable": True},
        },
        timeout=300,
    )
    if not create.get("success"):
        raise SystemExit(f"sft create failed: {json.dumps(create, ensure_ascii=False)[:800]}")
    cd = create["data"]
    sft = cd["sft"]["address"]
    sft_pk = cd["sft"]["privateKey"]
    slot_id = cd["slot"]["slotId"]
    print(f"[create] sft={sft} slot={slot_id} tx={cd['sft']['txHash']} slotTx={cd['slot']['txHash']}", flush=True)

    # 2. Mint 1100 shares into token 1
    mint_tx, gas = submit_batch([mint_ix(sft, slot_id, OWNER["address"], 1000 + 100)])
    token_id = 1
    bal = read("BalanceOf", {"sft": sft, "token_id": token_id, "owner": OWNER["address"]})
    if bal != 1100:
        raise SystemExit(f"mint balance mismatch: owner has {bal}, expected 1100")
    print(f"[mint] token={token_id} owner=1100 tx={mint_tx} gas={gas}", flush=True)

    # 3. Transfer 1 to each holder, 100 to whale
    batches = []
    idx = 0
    while idx < total:
        end = min(idx + args.batch, total)
        chunk = holders[idx:end]
        t0 = time.time()
        tx, gas = submit_batch(
            [transfer_ix(sft, token_id, h["address"], 1) for h in chunk]
        )
        batches.append(
            {
                "kind": "holders",
                "fromIndex": idx + 1,
                "toIndex": end,
                "count": len(chunk),
                "txHash": tx,
                "gasCharged": gas,
                "elapsedSec": round(time.time() - t0, 2),
            }
        )
        print(
            f"[transfer {idx+1:04d}-{end:04d}] token {token_id} x1 tx={tx} gas={gas} "
            f"{time.time()-t0:.1f}s",
            flush=True,
        )
        idx = end

    t0 = time.time()
    tx, gas = submit_batch([transfer_ix(sft, token_id, whale["address"], 100)])
    batches.append(
        {
            "kind": "whale",
            "holder": whale["address"],
            "amount": 100,
            "txHash": tx,
            "gasCharged": gas,
            "elapsedSec": round(time.time() - t0, 2),
        }
    )
    print(f"[transfer whale] token {token_id} x100 tx={tx} gas={gas}", flush=True)

    # 4. Verify
    checks = []

    def check(holder, expected):
        b = read("BalanceOf", {"sft": sft, "token_id": token_id, "owner": holder["address"]})
        return {
            "name": holder["name"],
            "address": holder["address"],
            "tokenId": token_id,
            "expected": expected,
            "balance": b,
            "ok": b == expected,
        }

    jobs = [(h, 1) for h in holders] + [(whale, 100)]
    with ThreadPoolExecutor(max_workers=16) as pool:
        futures = [pool.submit(check, h, exp) for h, exp in jobs]
        for fut in as_completed(futures):
            checks.append(fut.result())
    checks.sort(key=lambda c: (c["expected"], c["name"]))
    failed = [c for c in checks if not c["ok"]]
    if failed:
        raise SystemExit(f"verification failed: {json.dumps(failed[:10], ensure_ascii=False)}")

    owner_bal = read("BalanceOf", {"sft": sft, "token_id": token_id, "owner": OWNER["address"]})
    slot_of = read("SlotOf", {"sft": sft, "token_id": token_id})
    token2 = read("Token", {"sft": sft, "token_id": 2})
    meta = read("SftMetadata", {"sft": sft})
    slot_info = read("SlotInfo", {"sft": sft, "slot_id": slot_id})
    owner = read("SftOwnerOf", {"sft": sft})
    mint_auth = read("MintAuthority", {"sft": sft})
    transferable = read("IsSlotTransferable", {"sft": sft, "slot_id": slot_id})

    hist = {}
    for c in checks:
        hist[str(c["balance"])] = hist.get(str(c["balance"]), 0) + 1

    by_name = {h["name"]: h for h in holders}
    by_name[whale["name"]] = whale

    out = {
        "network": "devNet",
        "chainId": 900000001,
        "createdAt": time.strftime("%Y-%m-%dT%H:%M:%S%z"),
        "sft": {
            "address": sft,
            "privateKey": sft_pk,
            "owner": owner,
            "mintAuthority": mint_auth,
            "metadata": meta,
            "slotId": slot_id,
            "slotInfo": slot_info,
            "slotTransferable": transferable,
            "createTxHash": cd["sft"]["txHash"],
            "slotTxHash": cd["slot"]["txHash"],
            "mintTxHash": mint_tx,
        },
        "token": {
            "tokenId": token_id,
            "totalShares": 1100,
            "ownerRemaining": owner_bal,
            "slotId": slot_of,
            "token2Exists": not (isinstance(token2, dict) and token2.get("Code") == 1283),
        },
        "distribution": {
            "holdersWith1": sum(1 for c in checks if c["balance"] == 1),
            "holdersWith100": sum(1 for c in checks if c["balance"] == 100),
            "holdersTotal": len(checks),
            "histogram": hist,
        },
        "holders": [
            {
                "name": c["name"],
                "address": c["address"],
                "tokenId": c["tokenId"],
                "balance": c["balance"],
                "privateKey": by_name[c["name"]]["privateKey"],
                "publicKey": by_name[c["name"]]["publicKey"],
            }
            for c in checks
            if c["name"] != whale["name"]
        ],
        "whale": {
            "name": whale["name"],
            "address": whale["address"],
            "tokenId": token_id,
            "balance": 100,
            "privateKey": whale["privateKey"],
            "publicKey": whale["publicKey"],
        },
        "transfers": batches,
        "mintTxHash": mint_tx,
        "verification": {
            "checked": len(checks),
            "passed": len(checks) - len(failed),
            "failed": failed,
        },
    }
    json.dump(out, open(args.out, "w", encoding="utf-8"), ensure_ascii=False, indent=2)
    print(
        json.dumps(
            {
                "sft": sft,
                "tokenId": token_id,
                "holdersTotal": len(checks),
                "histogram": hist,
                "ownerRemaining": owner_bal,
                "token2Exists": out["token"]["token2Exists"],
                "verified": len(checks),
                "failed": len(failed),
                "out": args.out,
            },
            ensure_ascii=False,
            indent=2,
        ),
        flush=True,
    )


if __name__ == "__main__":
    main()
