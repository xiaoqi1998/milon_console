# -*- coding: utf-8 -*-
"""为 10 个测试账号生成 12 张 VC 披露文档(console HTTP /api/util/vc-attestation).

读取 vc_holders_batch10_testdata.json 的 holders[].certs,
输出披露参数追加回该文件 progress.attestations 字段。
"""
import json
import sys
import urllib.request

CONSOLE = "https://milon.chuan.click/api/util/vc-attestation"
DATA_FILE = "vc_holders_batch10_testdata.json"


def gen_disclosure(issuer_pk, subject, schema):
    cred_json = json.dumps(
        {
            "issuedAt": "2026-11-03T00:00:00Z",
            "issuer": "22KH61Wc2k7NxC1JeYLw6z3TSy1t",
            "schema": schema,
            "subject": subject,
        },
        separators=(",", ":"),
        sort_keys=True,
    )
    payload = {
        "issuerPrivateKey": issuer_pk,
        "subjectAddress": subject,
        "credentialSchema": schema,
        "validUntilMs": 0,
        "credentialJson": cred_json,
    }
    req = urllib.request.Request(
        CONSOLE,
        data=json.dumps(payload).encode(),
        headers={"Content-Type": "application/json"},
        method="POST",
    )
    with urllib.request.urlopen(req, timeout=30) as resp:
        body = json.loads(resp.read().decode())
    if body.get("format") != "milon-vc-disclosure":
        raise RuntimeError(f"{subject}/{schema}: {json.dumps(body)[:300]}")
    args = body["disclosure"]["args"]
    return {
        "schema": schema,
        "credentialJson": cred_json,
        "credential_hash": bytes(args["credential_hash"]).hex(),
        "issuer_signature": args["issuer_signature"],
        "issuer_key_id": args["issuer_key_id"],
        "valid_until_ms": args.get("valid_until_ms"),
    }


def main():
    with open(DATA_FILE, encoding="utf-8") as f:
        data = json.load(f)
    issuer_pk = data["issuer"]["privateKey"]
    ok, fail = 0, 0
    for h in data["holders"]:
        h.setdefault("attestations", [])
        for schema in h["certs"]:
            try:
                att = gen_disclosure(issuer_pk, h["address"], schema)
                h["attestations"] = [a for a in h["attestations"] if a["schema"] != schema] + [att]
                ok += 1
                print(f"OK  {h['name']}/{schema}: {att['credential_hash'][:16]}...")
            except Exception as e:  # noqa: BLE001
                fail += 1
                print(f"FAIL {h['name']}/{schema}: {e}", file=sys.stderr)
    with open(DATA_FILE, "w", encoding="utf-8") as f:
        json.dump(data, f, ensure_ascii=False, indent=2)
    print(f"done: {ok} ok, {fail} fail")
    sys.exit(1 if fail else 0)


if __name__ == "__main__":
    main()
