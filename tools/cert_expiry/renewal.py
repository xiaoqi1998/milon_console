# -*- coding: utf-8 -*-
"""证书「更新有效期」的三条现实路径对比。

背景:同一 (subject, schema, issuer) 的披露内容不可变,过期后无法原地续期(1071)。
本脚本实测三条替代路径,回答"证书过期了,owner 想让用户重新能收款,该怎么办":

  路径 A(原地续期)      —— 同 issuer 同 schema 重发,预期 1071 拒绝
  路径 B(换 schema,同 issuer) —— 22KH61 加新 schema,预期撞 16 个上限(1056)
  路径 C(换 issuer)     —— 第二组织 2ng8SSLh 发新证,代币改认新 CredentialId

依赖 cert_expiry 场景已跑过(A1/A2 证书已过期)。
状态落盘 renewal_state.json,幂等可重跑。
"""
from __future__ import annotations

import json
import os
import sys
import time
import urllib.error
import urllib.request

BASE = "http://127.0.0.1:18080"
SCENARIO_DIR = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
SCENARIO_STATE = os.path.join(SCENARIO_DIR, "cert_expiry", "cert_expiry_state.json")
STATE_FILE = "renewal_state.json"
REPORT_FILE = "renewal_report.json"

# 主组织:16 个 schema 已满配
ORG_A = {
    "address": "22KH61Wc2k7NxC1JeYLw6z3TSy1t",
    "privateKey": "04a87da057634774f4bd9eeb97f0c23c9cbce31ca10aa41ddd5b4141919fc4c5",
    "publicKey": "9ee393a2779241c55dc8c7d27299d205b2ac33d374096d6760a6c8ed5db54393",
    "keyType": "ed25519",
}
# 备用组织:仅 6 个 schema,有空间容纳新证书
ORG_B = {
    "address": "2ng8SSLhsgL28ihJ5f64mZWYQD91",
    "privateKey": "7780bfb57cc47604d759fa71a1390fa47b84af093f703ba72be6b3a4ce600d61",
    "publicKey": "53cae3a46a19614ea916082fca26826066a81eee6d0ede176ab4917e52665aa3",
    "keyType": "ed25519",
}
NEW_SCHEMA = "KycCert2"
NEW_SCHEMA_FOR_ORG_A = "KycCertR"      # 路径 B 尝试给满配组织加的第 17 个
LONG_VALID_MS_FROM_NOW = 365 * 24 * 3600 * 1000
AVATAR = "https://www.2weima.com/static/images/touxiang/cover2.png"
ORG_SCHEMA_LIMIT = 16


def post(path: str, payload: dict, timeout: int = 300) -> dict:
    req = urllib.request.Request(
        BASE + path, data=json.dumps(payload).encode(), method="POST",
        headers={"Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            return json.loads(resp.read().decode())
    except urllib.error.HTTPError as e:
        return {"success": False, "message": e.read().decode(errors="replace"),
                "_httpStatus": e.code}


def read_view(app: str, method: str, args: dict):
    r = post("/api/read", {"appName": app, "methodName": method, "args": args})
    if not r.get("success"):
        raise RuntimeError(f"view {app}.{method} 失败: {str(r)[:300]}")
    return r.get("data")


def scenario_schema(scn: dict) -> str:
    """过期场景用的 schema(从账户 credential 里取,状态文件不单存 schema)。"""
    for acct in (scn.get("accounts") or {}).values():
        schema = ((acct.get("credential") or {}).get("schema"))
        if schema:
            return schema
    raise RuntimeError("场景状态里找不到 schema,请确认 cert_expiry_state.json 完整")


def load_json(path: str) -> dict:
    with open(path, encoding="utf-8") as f:
        return json.load(f)


def save_state(st: dict) -> None:
    with open(STATE_FILE, "w", encoding="utf-8") as f:
        json.dump(st, f, ensure_ascii=False, indent=2)


def err_code(resp: dict) -> int | None:
    import re
    m = re.search(r"\b(5\d\d|10\d\d|12\d\d)\b", json.dumps(resp, ensure_ascii=False))
    return int(m.group(1)) if m else None


# ---------- 判据(纯逻辑,由 test_renewal.py 钉死) ----------

def org_has_room(schema_count: int) -> bool:
    """组织能否再声明一个 schema。链端硬限 16(超出报 1056 TooManyCredentialSchemas)。"""
    return int(schema_count) < ORG_SCHEMA_LIMIT


def plan_new_schema_count(current_count: int) -> int:
    """追加一个 schema 后的数量——用于提交前预判是否会撞上限。"""
    return int(current_count) + 1


def classify_inplace_renewal(ok: bool, code: int | None) -> dict:
    """原地续期判定。1071 = 内容不可变,是"这条路本身不存在"而非"参数写错"。"""
    if ok:
        return {"renewed": True, "code": None, "conclusion": "可原地续期"}
    return {
        "renewed": False, "code": code,
        "conclusion": f"不可原地续期(错误码 {code}:披露内容不可变,只能换 schema 或 issuer)",
    }


def classify_schema_add(ok: bool, code: int | None, before: int, after: int) -> dict:
    """追加 schema 判定。1056 = 组织已达 16 个上限。"""
    if ok:
        return {"atLimit": False, "code": None,
                "conclusion": f"可加新 schema(现 {after} 个)"}
    at_limit = code == 1056
    return {
        "atLimit": at_limit, "code": code,
        "conclusion": (f"撞组织上限 {ORG_SCHEMA_LIMIT}(错误码 1056);"
                       f"该组织已无法容纳新证书名" if at_limit else
                       f"追加 schema 失败(错误码 {code})"),
    }


def classify_new_issuer(issued: bool, code: int | None,
                        has_valid_vc: bool | None, reused: bool) -> dict:
    """换 issuer 签发判定。

    1071 在重跑时是幂等信号而非失败:只要链上 HasValidVcFromIssuer 为真,
    说明该凭证本轮之前已成功落链。
    """
    if issued:
        return {"conclusion": ("新证书签发成功,过期用户重新具备收款资格"
                               + ("(复用上轮已上链结果)" if reused else ""))}
    return {"conclusion": f"新证书签发失败(错误码 {code})"}


def classify_cross_accept(old_token_blocked: bool) -> dict:
    """新证持有人能否在旧代币上收款。拦 = 换 issuer 不能顶替旧代币的要求。"""
    if old_token_blocked:
        return {"requiresOwnerAction": True,
                "conclusion": "换 issuer 只对新代币生效;旧代币仍按旧 CredentialId 校验,"
                              "新证顶替不了,存量代币必须由 owner 另行改合规要求"}
    return {"requiresOwnerAction": False,
            "conclusion": "旧代币放行了新证持有人(需复核该代币当前 requirements)"}


# ---------- 披露文档 ----------

def make_disclosure(org: dict, subject: str, schema: str,
                    valid_until_ms: int | None) -> dict:
    import json as _json

    cred = _json.dumps(
        {"issuedAt": "2026-11-04T00:00:00Z", "issuer": org["address"],
         "schema": schema, "subject": subject},
        separators=(",", ":"), sort_keys=True)
    payload = {"issuerPrivateKey": org["privateKey"],
               "subjectAddress": subject, "credentialSchema": schema,
               "credentialJson": cred,
               "validUntilMs": 0 if valid_until_ms is None else int(valid_until_ms)}
    r = post("/api/util/vc-attestation", payload)
    if r.get("format") != "milon-vc-disclosure":
        raise RuntimeError(f"披露文档生成失败({org['address'][:8]}/{schema}): {str(r)[:300]}")
    args = r["disclosure"]["args"]
    return {
        "credentialJson": cred,
        "credential_hash": bytes(args["credential_hash"]).hex(),
        "issuer_signature": args["issuer_signature"],
        "issuer_key_id": args.get("issuer_key_id", 0),
        "valid_until_ms": args.get("valid_until_ms"),
        "schema": schema,
        "issuer": org["address"],
    }


def disclose_write(subject: dict, doc: dict, gas_payer: dict) -> dict:
    """subject 签指令、gas_payer 付 gas。"""
    r = post("/api/write", {
        "appName": "identity", "methodName": "DiscloseVcAttestation",
        "paymentMode": "multi_signer",
        "args": {"subject": subject["address"], "issuer": doc["issuer"],
                 "issuer_key_id": doc["issuer_key_id"],
                 "credential_schema": doc["schema"],
                 "credential_hash": doc["credential_hash"],
                 "valid_until_ms": doc["valid_until_ms"],
                 "issuer_signature": doc["issuer_signature"]},
        "signers": [{"address": subject["address"],
                     "privateKey": subject["privateKey"],
                     "keyType": subject["keyType"],
                     "signatureMode": {"type": "pubkey",
                                       "publicKey": subject["publicKey"]}}],
        "gasPayer": {"address": gas_payer["address"],
                     "privateKey": gas_payer["privateKey"],
                     "keyType": gas_payer["keyType"],
                     "signatureMode": {"type": "pubkey",
                                       "publicKey": gas_payer["publicKey"]}},
        "wait": True, "waitTimeoutSecs": 150,
    })
    return {"ok": bool(r.get("success")),
            "txHash": (r.get("data") or {}).get("txHash"),
            "code": err_code(r), "raw": json.dumps(r, ensure_ascii=False)[:600]}


# ---------- 路径 A:原地续期(预期失败) ----------

def path_a_inplace(scn: dict, st: dict) -> dict:
    """同 issuer(22KH61) + 同 schema(KycCert) 重发。预期 1071。"""
    a1 = scn["accounts"]["A1"]
    now = int(time.time() * 1000)
    doc = make_disclosure(ORG_A, a1["address"], scenario_schema(scn), now + LONG_VALID_MS_FROM_NOW)
    res = disclose_write(a1, doc, ORG_A)
    judged = classify_inplace_renewal(res["ok"], res["code"])
    return {
        "path": "A 原地续期",
        "description": "同 issuer + 同 schema 重新披露,只改 valid_until_ms",
        "issuer": ORG_A["address"], "schema": scenario_schema(scn),
        **res, **judged,
    }


# ---------- 路径 B:同 issuer 加新 schema(预期撞上限) ----------

def path_b_new_schema_same_issuer(scn: dict, st: dict) -> dict:
    """给 16 满配的 22KH61 追加第 17 个 schema。预期 1056。"""
    caps = read_view("identity", "OrganizationCapabilities",
                     {"subject": ORG_A["address"]})
    current = (caps or {}).get("credential_schemas") or []
    roles = [r.get("variant") if isinstance(r, dict) else r
             for r in ((caps or {}).get("roles") or [])]

    if NEW_SCHEMA_FOR_ORG_A in current:
        return {"path": "B 同 issuer 换 schema", "skipped": True,
                "reason": f"{NEW_SCHEMA_FOR_ORG_A} 已在声明列表内",
                "schemaCountBefore": len(current),
                **classify_schema_add(True, None, len(current),
                                      plan_new_schema_count(len(current)))}

    # 提交前先按容量预判,避免发一笔必然被拒的交易
    planned = plan_new_schema_count(len(current))
    if not org_has_room(len(current)):
        caps_after = current
        judged = classify_schema_add(False, 1056, len(current), planned)
        return {
            "path": "B 同 issuer 换 schema",
            "description": f"给已声明 {len(current)} 个 schema 的组织追加第 {planned} 个",
            "issuer": ORG_A["address"],
            "schemaCountBefore": len(current),
            "attemptedCount": planned,
            "limit": ORG_SCHEMA_LIMIT,
            "ok": False, "code": 1056, "preflightBlocked": True,
            "schemaCountAfter": len(caps_after),
            **judged,
        }

    attempted = current + [NEW_SCHEMA_FOR_ORG_A]
    r = post("/api/write", {
        "appName": "identity", "methodName": "UpdateOrganizationCapabilities",
        "paymentMode": "unified_payer_all",
        "args": {"subject": ORG_A["address"], "roles": roles,
                 "credential_schemas": attempted},
        "payerPrivateKey": ORG_A["privateKey"],
        "payerAddress": ORG_A["address"],
        "signatureMode": {"type": "pubkey", "publicKey": ORG_A["publicKey"]},
        "wait": True, "waitTimeoutSecs": 120,
    })
    ok = bool(r.get("success"))
    code = err_code(r)
    after = read_view("identity", "OrganizationCapabilities",
                      {"subject": ORG_A["address"]})
    after_schemas = (after or {}).get("credential_schemas") or []
    return {
        "path": "B 同 issuer 换 schema",
        "description": f"给已声明 {len(current)} 个 schema 的组织追加第 {planned} 个"
                       f"({NEW_SCHEMA_FOR_ORG_A})",
        "issuer": ORG_A["address"],
        "schemaCountBefore": len(current),
        "attemptedCount": planned,
        "limit": ORG_SCHEMA_LIMIT,
        "ok": ok, "code": code,
        "txHash": (r.get("data") or {}).get("txHash"),
        "raw": json.dumps(r, ensure_ascii=False)[:600],
        "schemaCountAfter": len(after_schemas),
        **classify_schema_add(ok, code, len(current), len(after_schemas)),
    }


# ---------- 路径 C:换 issuer(第二组织) ----------

def ensure_org_b_ready(st: dict) -> dict:
    """确认第二组织可用:账户在链上 + 有余额付 gas + 已声明 NEW_SCHEMA。"""
    out = {"org": ORG_B["address"]}

    info = post("/api/read", {"appName": "identity", "methodName": "OrganizationStatus",
                              "args": {"subject": ORG_B["address"]}})
    out["organizationRegistered"] = bool(info.get("success"))

    bal = post("/api/read", {"appName": "token", "methodName": "BalanceOf",
                             "args": {"token": "M11on1111111111111111111111",
                                      "account": ORG_B["address"]}})
    out["milBalance"] = bal.get("data") if bal.get("success") else None

    caps = read_view("identity", "OrganizationCapabilities",
                     {"subject": ORG_B["address"]})
    schemas = (caps or {}).get("credential_schemas") or []
    out["schemasBefore"] = schemas

    if NEW_SCHEMA not in schemas:
        roles = [r.get("variant") if isinstance(r, dict) else r
                 for r in ((caps or {}).get("roles") or [])] or ["VcIssuer"]
        r = post("/api/write", {
            "appName": "identity", "methodName": "UpdateOrganizationCapabilities",
            "paymentMode": "unified_payer_all",
            "args": {"subject": ORG_B["address"], "roles": roles,
                     "credential_schemas": schemas + [NEW_SCHEMA]},
            "payerPrivateKey": ORG_B["privateKey"],
            "payerAddress": ORG_B["address"],
            "signatureMode": {"type": "pubkey", "publicKey": ORG_B["publicKey"]},
            "wait": True, "waitTimeoutSecs": 120,
        })
        out["addSchemaOk"] = bool(r.get("success"))
        out["addSchemaCode"] = err_code(r)
        out["addSchemaTx"] = (r.get("data") or {}).get("txHash")
        out["addSchemaRaw"] = None if r.get("success") else json.dumps(r, ensure_ascii=False)[:400]
        caps = read_view("identity", "OrganizationCapabilities",
                         {"subject": ORG_B["address"]})
        out["schemasAfter"] = (caps or {}).get("credential_schemas") or []
    else:
        out["addSchemaOk"] = True
        out["schemasAfter"] = schemas
    return out


def path_c_new_issuer(scn: dict, st: dict) -> dict:
    """第二组织给过期用户发新证(1 年),验证能否恢复收款。"""
    a1 = scn["accounts"]["A1"]
    orgb = ensure_org_b_ready(st)
    if NEW_SCHEMA not in (orgb.get("schemasAfter") or []):
        return {"path": "C 换 issuer", "orgReady": orgb,
                "issued": False,
                "conclusion": f"第二组织未能声明 {NEW_SCHEMA},{orgb.get('addSchemaRaw')}"}

    now = int(time.time() * 1000)
    valid_until = now + LONG_VALID_MS_FROM_NOW
    doc = make_disclosure(ORG_B, a1["address"], NEW_SCHEMA, valid_until)
    res = disclose_write(a1, doc, ORG_A)  # gas 由主组织代付(A1 无 MIL)

    has_valid = post("/api/read", {
        "appName": "identity", "methodName": "HasValidVcFromIssuer",
        "args": {"subject": a1["address"], "issuer": ORG_B["address"],
                 "credential_schema": NEW_SCHEMA}})
    cred_id = post("/api/read", {
        "appName": "identity", "methodName": "CredentialId",
        "args": {"issuer": ORG_B["address"], "credential_schema": NEW_SCHEMA}})
    has_val = has_valid.get("data") if has_valid.get("success") else None

    # 幂等:上轮已签发成功时,重跑会撞 1071(内容不可变)。只要链上凭证确实有效,
    # 就按"已签发"对待,不让重试把成功改判成失败。
    issued = res["ok"] or (res["code"] == 1071 and has_val is True)
    reused = (not res["ok"]) and res["code"] == 1071 and has_val is True
    judged = classify_new_issuer(issued, res["code"], has_val, reused)

    return {
        "path": "C 换 issuer",
        "description": f"第二组织 {ORG_B['address']} 签发 {NEW_SCHEMA},有效期 1 年",
        "orgReady": orgb,
        "issuer": ORG_B["address"], "schema": NEW_SCHEMA,
        "validUntilMs": valid_until,
        **res,
        "issued": issued,
        "reusedFromEarlierRun": reused,
        "credentialId": cred_id.get("data") if cred_id.get("success") else None,
        "hasValidVcAfter": has_val,
        **judged,
    }


# ---------- 代币侧:ExpiryToken2 认新证 ----------

def ensure_owner_holds_new_cert(scn: dict, st: dict) -> dict:
    """合规代币对 owner 也校验持证 —— 建 ExpiryToken2 前,owner(22KH61) 必须先持 KycCert2。

    这是链端行为(2026-11-03 已实测):CreateWithCompliance 会连 issuer 一起校验。
    """
    if (st.get("ownerSelfCert") or {}).get("ok"):
        return st["ownerSelfCert"]

    now = int(time.time() * 1000)
    doc = make_disclosure(ORG_B, ORG_A["address"], NEW_SCHEMA,
                          now + LONG_VALID_MS_FROM_NOW)
    # owner 给自己发:signer 与 payer 同一地址,multi_signer 会报 duplicate signature,
    # 这里用 unified_payer_all 一笔签名即可覆盖指令+gas。
    r = post("/api/write", {
        "appName": "identity", "methodName": "DiscloseVcAttestation",
        "paymentMode": "unified_payer_all",
        "args": {"subject": ORG_A["address"], "issuer": doc["issuer"],
                 "issuer_key_id": doc["issuer_key_id"],
                 "credential_schema": doc["schema"],
                 "credential_hash": doc["credential_hash"],
                 "valid_until_ms": doc["valid_until_ms"],
                 "issuer_signature": doc["issuer_signature"]},
        "payerPrivateKey": ORG_A["privateKey"],
        "payerAddress": ORG_A["address"],
        "signatureMode": {"type": "pubkey", "publicKey": ORG_A["publicKey"]},
        "wait": True, "waitTimeoutSecs": 150,
    })
    res = {"ok": bool(r.get("success")),
           "txHash": (r.get("data") or {}).get("txHash"),
           "code": err_code(r), "raw": json.dumps(r, ensure_ascii=False)[:600]}
    has = post("/api/read", {"appName": "identity", "methodName": "HasValidVcFromIssuer",
                             "args": {"subject": ORG_A["address"],
                                      "issuer": ORG_B["address"],
                                      "credential_schema": NEW_SCHEMA}})
    has_val = has.get("data") if has.get("success") else None
    # 1071 + 链上有效 = 上轮已成功(幂等)
    ok = res["ok"] or (res["code"] == 1071 and has_val is True)
    out = {**res, "ok": ok, "hasValidVc": has_val,
           "note": "owner 自持新证(合规代币对 owner 同样校验持证)"}
    st["ownerSelfCert"] = out
    save_state(st)
    return out


def ensure_token2(scn: dict, st: dict, new_cred_id: str) -> dict:
    """新建 ExpiryToken2,合规要求 = 新证书的 CredentialId。"""
    if (st.get("token2") or {}).get("address"):
        return st["token2"]

    owner_cert = ensure_owner_holds_new_cert(scn, st)
    if not owner_cert.get("ok"):
        raise RuntimeError(f"owner 自持新证失败: {owner_cert.get('raw')}")

    gen = post("/api/accounts/generate", {"keyType": "ed25519"})
    if not gen.get("success"):
        raise RuntimeError(f"生成代币地址失败: {str(gen)[:300]}")
    tok = gen["data"]

    r = post("/api/write", {
        "appName": "token", "methodName": "CreateWithCompliance",
        "paymentMode": "unified_dual_sign",   # token 是 Signer,必须双签
        "args": {"token": tok["address"], "owner": ORG_A["address"],
                 "metadata": {"name": "ExpiryToken2", "symbol": "EXP2", "decimals": 0,
                              "icon": AVATAR, "uri": ""},
                 "credential_id": new_cred_id},
        "payerPrivateKey": ORG_A["privateKey"],
        "payerAddress": ORG_A["address"],
        "signatureMode": {"type": "pubkey", "publicKey": ORG_A["publicKey"]},
        "ixAddress": tok["address"],
        "ixPrivateKey": tok["privateKey"],
        "ixSignatureMode": {"type": "pubkey", "publicKey": tok["publicKey"]},
        "wait": True, "waitTimeoutSecs": 120,
    })
    if not r.get("success"):
        raise RuntimeError(f"建 ExpiryToken2 失败: {str(r)[:600]}")
    st["token2"] = {"address": tok["address"], "owner": ORG_A["address"],
                    "credentialId": new_cred_id,
                    "createTx": (r.get("data") or {}).get("txHash")}
    save_state(st)
    return st["token2"]


def probe_token2(scn: dict, st: dict, token2: dict) -> dict:
    """ExpiryToken2 上验证:A1(新证) 应能收款,A2(仍旧证) 应被拦。"""
    a1 = scn["accounts"]["A1"]
    a2 = scn["accounts"]["A2"]
    tok = token2["address"]

    def simulate_mint(to: str) -> dict:
        r = post("/api/simulate", {
            "appName": "token", "methodName": "Mint",
            "paymentMode": "unified_payer_all",
            "args": {"token": tok, "to": to, "amount": 100},
            "payerAddress": ORG_A["address"],
            "signatureMode": {"type": "pubkey", "publicKey": ORG_A["publicKey"]},
        })
        receipt = ((r.get("data") or {}).get("receipt") or {})
        err = receipt.get("Error") or {}
        return {"failed": bool(err.get("Code")), "code": err.get("Code"),
                "message": (err.get("Message") or "")[:300]}

    a1_sim = simulate_mint(a1["address"])
    a2_sim = simulate_mint(a2["address"])

    # A1 真实收款
    real = {"ok": False, "txHash": None, "error": None}
    if not a1_sim["failed"]:
        r = post("/api/write", {
            "appName": "token", "methodName": "Mint",
            "paymentMode": "unified_payer_all",
            "args": {"token": tok, "to": a1["address"], "amount": 100},
            "payerPrivateKey": ORG_A["privateKey"],
            "payerAddress": ORG_A["address"],
            "signatureMode": {"type": "pubkey", "publicKey": ORG_A["publicKey"]},
            "wait": True, "waitTimeoutSecs": 120,
        })
        real = {"ok": bool(r.get("success")),
                "txHash": (r.get("data") or {}).get("txHash"),
                "error": None if r.get("success") else json.dumps(r, ensure_ascii=False)[:300]}

    bal = post("/api/read", {"appName": "token", "methodName": "BalanceOf",
                             "args": {"token": tok, "account": a1["address"]}})
    return {
        "token": tok,
        "newCertHolderCanReceive": not a1_sim["failed"],
        "newCertHolderSimulate": a1_sim,
        "newCertHolderRealMint": real,
        "newCertHolderBalance": bal.get("data") if bal.get("success") else None,
        "oldCertHolderBlocked": a2_sim["failed"],
        "oldCertHolderSimulate": a2_sim,
        "crossAccepted": None,   # 见 probe_cross_accept
    }


def probe_cross_accept(scn: dict, st: dict, token2: dict, old_cred: str) -> dict:
    """关键:A1 同时持新证(有效)与旧证(过期),ExpiryToken2 认新证 —— 是否互相打通?

    两个代币各自的 requirements 不同:ExpiryToken 认旧 CredentialId,
    ExpiryToken2 认新 CredentialId。A1 在新币上收得到,在旧币上仍收不到 —— 说明
    "换 issuer" 只解决了新代币,存量代币必须由 owner 改要求才能同步放开。
    """
    a1 = scn["accounts"]["A1"]
    old_tok = scn["token"]["address"]

    def simulate_mint(tok: str, to: str) -> dict:
        r = post("/api/simulate", {
            "appName": "token", "methodName": "Mint",
            "paymentMode": "unified_payer_all",
            "args": {"token": tok, "to": to, "amount": 10},
            "payerAddress": ORG_A["address"],
            "signatureMode": {"type": "pubkey", "publicKey": ORG_A["publicKey"]},
        })
        receipt = ((r.get("data") or {}).get("receipt") or {})
        err = receipt.get("Error") or {}
        return {"failed": bool(err.get("Code")), "code": err.get("Code"),
                "message": (err.get("Message") or "")[:200]}

    old_tok_sim = simulate_mint(old_tok, a1["address"])

    add = post("/api/write", {
        "appName": "token", "methodName": "AddComplianceRequirement",
        "paymentMode": "unified_payer_all",
        "args": {"token": old_tok, "credential_ids": [old_cred]},
        "payerPrivateKey": ORG_A["privateKey"],
        "payerAddress": ORG_A["address"],
        "signatureMode": {"type": "pubkey", "publicKey": ORG_A["publicKey"]},
        "wait": True, "waitTimeoutSecs": 120,
    })
    judged = classify_cross_accept(old_tok_sim["failed"])
    return {
        "oldToken": old_tok,
        "newCertHolderOnOldTokenBlocked": old_tok_sim["failed"],
        "oldTokenSimulate": old_tok_sim,
        "noteAddOldCredBack": add.get("success"),
        **judged,
    }


def main() -> int:
    scn = load_json(SCENARIO_STATE)
    st = {"startedAt": int(time.time() * 1000), "token2": {}}
    if os.path.exists(STATE_FILE):
        try:
            st.update(load_json(STATE_FILE))
        except Exception:  # noqa: BLE001
            pass

    print("[A] 原地续期(预期失败)")
    pa = path_a_inplace(scn, st)
    print(f"    {pa['conclusion']}")

    print("[B] 同 issuer 加新 schema(预期撞上限)")
    pb = path_b_new_schema_same_issuer(scn, st)
    print(f"    {pb['conclusion']}")

    print("[C] 换 issuer 发新证")
    pc = path_c_new_issuer(scn, st)
    print(f"    {pc['conclusion']}")
    st["pathC"] = pc
    save_state(st)

    report = {"pathA": pa, "pathB": pb, "pathC": pc}

    if pc.get("issued") and pc.get("credentialId"):
        print("[D] 新建 ExpiryToken2 认新证")
        token2 = ensure_token2(scn, st, pc["credentialId"])
        print(f"    ExpiryToken2 = {token2['address']} tx={token2.get('createTx')}")
        d = probe_token2(scn, st, token2)
        print(f"    新证持有人可收={d['newCertHolderCanReceive']} "
              f"旧证持有人被拦={d['oldCertHolderBlocked']}")
        e = probe_cross_accept(scn, st, token2, scn["token"]["credentialId"])
        print(f"    旧代币上仍被拦={e['newCertHolderOnOldTokenBlocked']}")
        report["token2"] = d
        report["crossAccept"] = e

    with open(REPORT_FILE, "w", encoding="utf-8") as f:
        json.dump(report, f, ensure_ascii=False, indent=2)
    print(f"\n报告已写入 {REPORT_FILE}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
