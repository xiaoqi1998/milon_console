# -*- coding: utf-8 -*-
"""给一个新地址颁发全部 22 张证书: 生成披露文档 + 组装一笔打包交易参数.

全部证书 = KycCert/LicenseCert/Cert01~14 (issuer A) + Cert15~20 (issuer B)
输出: vc_fullcert_params.json = {instructions(23条), signers, gasPayer, paymentMode}
"""
import json
import io
import urllib.request

CONSOLE = "https://milon.chuan.click/api/util/vc-attestation"
A_PK = "04a87da057634774f4bd9eeb97f0c23c9cbce31ca10aa41ddd5b4141919fc4c5"
A = "22KH61Wc2k7NxC1JeYLw6z3TSy1t"
B_PK = "7780bfb57cc47604d759fa71a1390fa47b84af093f703ba72be6b3a4ce600d61"
B = "2ng8SSLhsgL28ihJ5f64mZWYQD91"

SUBJ = "2SYmtgVQ9sJx6w2eV6AiqJthJnU3"
SUBJ_PK = "f31a3be0f6da7a383bfe9990dcc9956b5ccf87192ff5a7fb087239583e842243"
SUBJ_PUB = "02ef357b98f73fdfe0aec51d2bd53a44e72b5b97fd80e1fe42c3f8f17af9a17b60"
AVATAR = "https://www.2weima.com/static/images/touxiang/cover2.png"

ALL_CERTS = [("KycCert", A, A_PK), ("LicenseCert", A, A_PK)] + [
    (f"Cert{i:02d}", A, A_PK) for i in range(1, 15)
] + [(f"Cert{i:02d}", B, B_PK) for i in range(15, 21)]
assert len(ALL_CERTS) == 22


def gen_doc(schema, issuer, issuer_pk):
    cred = json.dumps(
        {
            "issuedAt": "2026-11-03T00:00:00Z",
            "issuer": issuer,
            "schema": schema,
            "subject": SUBJ,
            "userName": "fullcert-user",
        },
        separators=(",", ":"),
        sort_keys=True,
    )
    payload = {
        "issuerPrivateKey": issuer_pk,
        "subjectAddress": SUBJ,
        "credentialSchema": schema,
        "validUntilMs": 0,
        "credentialJson": cred,
    }
    req = urllib.request.Request(
        CONSOLE, data=json.dumps(payload).encode(),
        headers={"Content-Type": "application/json"}, method="POST")
    with urllib.request.urlopen(req, timeout=30) as r:
        body = json.loads(r.read().decode())
    args = body["disclosure"]["args"]
    return bytes(args["credential_hash"]).hex(), args["issuer_signature"]


instructions = [{
    "appName": "identity", "methodName": "Create",
    "args": {
        "subject": SUBJ,
        "doc": {
            "subject_type": "Personal",
            "keys": [{"public_key": SUBJ_PUB, "label": None}],
            "services": [], "avatar_uri": AVATAR,
        },
    },
}]
records = []
for schema, issuer, ipk in ALL_CERTS:
    h, sig = gen_doc(schema, issuer, ipk)
    instructions.append({
        "appName": "identity", "methodName": "DiscloseVcAttestation",
        "args": {
            "subject": SUBJ, "issuer": issuer, "issuer_key_id": 0,
            "credential_schema": schema, "credential_hash": h,
            "valid_until_ms": None, "issuer_signature": sig,
        },
    })
    records.append({"schema": schema, "issuer": issuer,
                    "credential_hash": h, "issuer_signature": sig})
    print(schema, issuer[:8], h[:12])

params = {
    "instructions": instructions,
    "paymentMode": "multi_signer",
    "signers": [{"address": SUBJ, "privateKey": SUBJ_PK, "keyType": "secp256k1"}],
    "gasPayer": {"address": A, "privateKey": A_PK, "keyType": "ed25519"},
    "wait": True, "waitTimeoutSecs": 120,
}
json.dump(params, io.open("vc_fullcert_params.json", "w", encoding="utf-8"))
json.dump({"subject": SUBJ, "privateKey": SUBJ_PK, "publicKey": SUBJ_PUB,
           "keyType": "secp256k1", "certs": records},
          io.open("vc_fullcert_user.json", "w", encoding="utf-8"), indent=1)
print(f"{len(instructions)} instructions -> vc_fullcert_params.json")
