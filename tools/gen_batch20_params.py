# -*- coding: utf-8 -*-
"""批量 20 张证书: console 生成披露文档 + 组装 contract_write_multi 完整参数.

输出: vc_batch20_params.json = {instructions(40条), signers(20), gasPayer, paymentMode}
"""
import json
import io
import urllib.request

CONSOLE = "https://milon.chuan.click/api/util/vc-attestation"
ISSUER_PK = "04a87da057634774f4bd9eeb97f0c23c9cbce31ca10aa41ddd5b4141919fc4c5"
ISSUER = "22KH61Wc2k7NxC1JeYLw6z3TSy1t"
AVATAR = "https://www.2weima.com/static/images/touxiang/cover2.png"

users = json.load(io.open("vc_batch20_users.json", encoding="utf-8"))
assert len(users) == 20, len(users)


def gen_doc(user):
    cred = json.dumps(
        {
            "issuedAt": "2026-11-03T00:00:00Z",
            "issuer": ISSUER,
            "schema": user["schema"],
            "subject": user["address"],
            "userName": user["name"],
        },
        separators=(",", ":"),
        sort_keys=True,
    )
    payload = {
        "issuerPrivateKey": ISSUER_PK,
        "subjectAddress": user["address"],
        "credentialSchema": user["schema"],
        "validUntilMs": 0,
        "credentialJson": cred,
    }
    req = urllib.request.Request(
        CONSOLE,
        data=json.dumps(payload).encode(),
        headers={"Content-Type": "application/json"},
        method="POST",
    )
    with urllib.request.urlopen(req, timeout=30) as resp:
        body = json.loads(resp.read().decode())
    args = body["disclosure"]["args"]
    return {
        "credentialJson": cred,
        "hash": bytes(args["credential_hash"]).hex(),
        "sig": args["issuer_signature"],
    }


instructions = []
signers = []
ok = 0
for u in users:
    doc = gen_doc(u)
    # 1) 建 DID
    instructions.append(
        {
            "appName": "identity",
            "methodName": "Create",
            "args": {
                "subject": u["address"],
                "doc": {
                    "subject_type": "Personal",
                    "keys": [{"public_key": u["publicKey"], "label": None}],
                    "services": [],
                    "avatar_uri": AVATAR,
                },
            },
        }
    )
    # 2) 披露证书
    instructions.append(
        {
            "appName": "identity",
            "methodName": "DiscloseVcAttestation",
            "args": {
                "subject": u["address"],
                "issuer": ISSUER,
                "issuer_key_id": 0,
                "credential_schema": u["schema"],
                "credential_hash": doc["hash"],
                "valid_until_ms": None,
                "issuer_signature": doc["sig"],
            },
        }
    )
    signers.append({"address": u["address"], "privateKey": u["privateKey"], "keyType": "secp256k1"})
    u["credential_hash"] = doc["hash"]
    u["issuer_signature"] = doc["sig"]
    ok += 1

params = {
    "instructions": instructions,
    "paymentMode": "multi_signer",
    "signers": signers,
    "gasPayer": {"address": ISSUER, "privateKey": ISSUER_PK},
    "wait": True,
    "waitTimeoutSecs": 120,
}
json.dump(params, io.open("vc_batch20_params.json", "w", encoding="utf-8"), ensure_ascii=False)
json.dump(users, io.open("vc_batch20_users.json", "w", encoding="utf-8"), ensure_ascii=False, indent=1)
print(f"docs {ok}/20, instructions {len(instructions)}, signers {len(signers)} -> vc_batch20_params.json")
