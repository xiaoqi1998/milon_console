# -*- coding: utf-8 -*-
"""生成 6 张 VC 披露文档(console HTTP /api/util/vc-attestation)并提取上链字段.

输出: vc_attestations.json  [{key, subject, schema, credential_hash, issuer_signature, ...}]
"""
import json
import subprocess
import sys
import urllib.request

CONSOLE = "https://milon.chuan.click/api/util/vc-attestation"
ISSUER_PK = "04a87da057634774f4bd9eeb97f0c23c9cbce31ca10aa41ddd5b4141919fc4c5"
ISSUER_ADDR = "22KH61Wc2k7NxC1JeYLw6z3TSy1t"
AVATAR = "https://www.2weima.com/static/images/touxiang/cover2.png"

USERS = {
    "user1": "4CzhqiZnMriRwZT5E76gjKHPPKHx",
    "user2": "2kbbrHVcWh4Mpe8mes8DoBbuu4VR",
    "user3": "43mtHXQuxY8vNULnAG6ch62u3DQT",
}

# 6 张证书: issuer 自持 2 张(合规代币 owner/mint 也须持证) + 用户 4 张
JOBS = [
    ("issuer-KycCert", ISSUER_ADDR, "KycCert", {"role": "token-issuer"}),
    ("issuer-LicenseCert", ISSUER_ADDR, "LicenseCert", {"role": "token-issuer"}),
    ("user1-KycCert", USERS["user1"], "KycCert", {"userName": "user1"}),
    ("user2-LicenseCert", USERS["user2"], "LicenseCert", {"userName": "user2"}),
    ("user3-KycCert", USERS["user3"], "KycCert", {"userName": "user3"}),
    ("user3-LicenseCert", USERS["user3"], "LicenseCert", {"userName": "user3"}),
]


def gen(key, subject, schema, extra):
    cred_json = json.dumps(
        {
            "schema": schema,
            "subject": subject,
            "issuer": ISSUER_ADDR,
            "issuedAt": "2026-11-03T00:00:00Z",
            **extra,
        },
        separators=(",", ":"),
        sort_keys=True,
    )
    payload = {
        "issuerPrivateKey": ISSUER_PK,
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
        raise RuntimeError(f"{key}: console 返回失败 {json.dumps(body)[:300]}")
    args = body["disclosure"]["args"]
    return {
        "key": key,
        "subject": subject,
        "schema": schema,
        "credentialJson": cred_json,
        # 32 字节数组 → hex(不带 0x), 上链 credential_hash 用
        "credential_hash": bytes(args["credential_hash"]).hex(),
        "issuer_signature": args["issuer_signature"],
        "credential_schema": args["credential_schema"],
        "issuer_key_id": args["issuer_key_id"],
        "valid_until_ms": args.get("valid_until_ms"),  # null = 长期有效
        "avatar": AVATAR,
    }


def main():
    out = []
    for job in JOBS:
        try:
            item = gen(*job)
            out.append(item)
            print(f"OK  {job[0]}: hash={item['credential_hash'][:16]}... sig={item['issuer_signature'][:16]}...")
        except Exception as e:  # noqa: BLE001
            print(f"FAIL {job[0]}: {e}", file=sys.stderr)
            out.append({"key": job[0], "error": str(e)})
    with open("vc_attestations.json", "w", encoding="utf-8") as f:
        json.dump(out, f, ensure_ascii=False, indent=2)
    failed = [x for x in out if "error" in x]
    print(f"done: {len(out) - len(failed)}/{len(out)} ok -> vc_attestations.json")
    sys.exit(1 if failed else 0)


if __name__ == "__main__":
    main()
