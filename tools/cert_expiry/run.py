# -*- coding: utf-8 -*-
"""证书过期场景执行器:合规代币 + 短有效期证书 → 等过期 → 四维取证。

流程(每步幂等,状态落盘 cert_expiry_state.json):
  [0] 生成/复用 3 个测试账户(A1/A2 短证,B1 长证对照组)
  [1] 一笔 multi_signer 批量上链:3×identity.Create + 3×DiscloseVcAttestation
  [2] 建 ExpiryToken(要求 KycCert)+ 建币后立即 MintBatch 给 A1/A2/B1
  [3] 守卫:过期前自检 HasValidVcFromIssuer 全 true,否则熔断
  [4] 等证书过期
  [5] 四维取证:recipient 拦截 / sender 转出 / 资产回收 / 视图一致
  [6] 写 cert_expiry_report.json

用法:
  python run.py --stage all          # 全流程(会阻塞等待过期)
  python run.py --stage setup        # 只造数+mint,打印过期时刻
  python run.py --stage probe        # 只做过期后取证(需已 setup)
"""
from __future__ import annotations

import argparse
import json
import sys
import time
import urllib.error
import urllib.request

import scenario_lib as L

BASE = "http://127.0.0.1:18080"
STATE_FILE = "cert_expiry_state.json"
REPORT_FILE = "cert_expiry_report.json"

ISSUER = {
    "address": "22KH61Wc2k7NxC1JeYLw6z3TSy1t",
    "privateKey": "04a87da057634774f4bd9eeb97f0c23c9cbce31ca10aa41ddd5b4141919fc4c5",
    "publicKey": "9ee393a2779241c55dc8c7d27299d205b2ac33d374096d6760a6c8ed5db54393",
    "keyType": "ed25519",
}
SCHEMA = "KycCert"
AVATAR = "https://www.2weima.com/static/images/touxiang/cover2.png"
EXPIRY_SECONDS = 180
CONTROL_SECONDS = 365 * 24 * 3600
MINT_AMOUNT = 1000

GROUPS = {
    L.EXPIRY_KIND: ["A1", "A2"],
    L.LONG_KIND: ["B1"],
}


# ---------- HTTP ----------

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


def get(path: str, timeout: int = 120) -> dict:
    with urllib.request.urlopen(BASE + path, timeout=timeout) as resp:
        return json.loads(resp.read().decode())


def read_view(app: str, method: str, args: dict):
    r = post("/api/read", {"appName": app, "methodName": method, "args": args})
    if not r.get("success"):
        raise RuntimeError(f"view {app}.{method} 失败: {str(r)[:300]}")
    return r.get("data")


def read_u64_tolerant(app: str, method: str, args: dict) -> int:
    """数值视图;链端 512(AccountNotFound)视为 0。"""
    try:
        v = read_view(app, method, args)
    except RuntimeError as e:
        if "512" in str(e) or "AccountNotFound" in str(e):
            return 0
        raise
    return int(v if not isinstance(v, dict) else v.get("value", 0))


def wait_tx(tx_hash: str, timeout_secs: int = 120) -> bool:
    try:
        return bool(get(f"/api/transactions/{tx_hash}/wait?timeoutSecs={timeout_secs}").get("success"))
    except urllib.error.HTTPError:
        return False


# ---------- 状态 ----------

def load_state() -> dict:
    try:
        with open(STATE_FILE, encoding="utf-8") as f:
            return json.load(f)
    except FileNotFoundError:
        return {"accounts": {}, "steps": {}}


def save_state(st: dict) -> None:
    with open(STATE_FILE, "w", encoding="utf-8") as f:
        json.dump(st, f, ensure_ascii=False, indent=2)


# ---------- [0] 账户 ----------

def ensure_accounts(st: dict) -> dict:
    for name in GROUPS[L.EXPIRY_KIND] + GROUPS[L.LONG_KIND]:
        if name in st["accounts"]:
            continue
        r = post("/api/accounts/generate", {"keyType": "secp256k1"})
        if not r.get("success"):
            raise RuntimeError(f"生成账户 {name} 失败: {str(r)[:300]}")
        acct = r["data"]
        kind = L.EXPIRY_KIND if name in GROUPS[L.EXPIRY_KIND] else L.LONG_KIND
        st["accounts"][name] = {
            "name": name, "group": kind,
            "address": acct["address"], "privateKey": acct["privateKey"],
            "publicKey": acct["publicKey"], "keyType": "secp256k1",
        }
        save_state(st)  # 即生成即落盘,崩溃可复用
        print(f"  新账户 {name}({kind}) = {acct['address']}")
    return st["accounts"]


# ---------- [1] 批量上链 ----------

def disclose_doc(acct: dict, valid_until_ms: int | None) -> dict:
    cred = L.credential_json(ISSUER["address"], acct["address"], SCHEMA,
                             "2026-11-04T00:00:00Z")
    payload = L.disclosure_request(ISSUER["privateKey"], acct["address"], SCHEMA,
                                   valid_until_ms, cred)
    r = post("/api/util/vc-attestation", payload)
    if r.get("format") != "milon-vc-disclosure":
        raise RuntimeError(f"披露文档生成失败 {acct['name']}: {str(r)[:300]}")
    out = L.parse_disclosure_doc(r)
    out["credentialJson"] = cred
    return out


def build_batch(st: dict, now_ms: int) -> list:
    """组装 6 条指令:每人一条 Create + 一条 DiscloseVcAttestation。"""
    instructions = []
    for kind, names in GROUPS.items():
        for name in names:
            acct = st["accounts"][name]
            seconds = EXPIRY_SECONDS if kind == L.EXPIRY_KIND else CONTROL_SECONDS
            valid_until = L.expiry_ms(now_ms, seconds)
            L.check_valid_until_ms(valid_until, now_ms)
            doc = disclose_doc(acct, valid_until)
            acct["credential"] = {
                "schema": SCHEMA, "validUntilMs": valid_until,
                "credential_hash": doc["credential_hash"],
                "issuer_signature": doc["issuer_signature"],
                "expiresAtMs": valid_until if kind == L.EXPIRY_KIND else None,
            }
            instructions.append(L.did_create_instruction(
                acct["address"], acct["publicKey"], AVATAR))
            instructions.append(L.disclose_instruction(
                acct["address"], ISSUER["address"], SCHEMA,
                doc["credential_hash"], valid_until, doc["issuer_signature"]))
    save_state(st)
    return instructions


def submit_batch(st: dict, instructions: list) -> str:
    """multi_signer 打包:每人签自己的指令,issuer 统一付 gas。"""
    signers = [{"address": a["address"], "privateKey": a["privateKey"],
                "keyType": a["keyType"],
                "signatureMode": {"type": "pubkey", "publicKey": a["publicKey"]}}
               for a in st["accounts"].values()]
    r = post("/api/write/multi", {
        "instructions": instructions,
        "paymentMode": "multi_signer",
        "signers": signers,
        "gasPayer": {"address": ISSUER["address"],
                     "privateKey": ISSUER["privateKey"],
                     "keyType": ISSUER["keyType"],
                     "signatureMode": {"type": "pubkey",
                                       "publicKey": ISSUER["publicKey"]}},
        "wait": True, "waitTimeoutSecs": 180,
    })
    if not r.get("success"):
        raise RuntimeError(f"批量上链失败: {str(r)[:800]}")
    tx = (r.get("data") or {}).get("txHash")
    print(f"  批量上链 tx = {tx} confirmed={((r.get('data') or {}).get('confirmed'))}")
    return tx


# ---------- [2] 代币 ----------

def token_address(st: dict) -> str | None:
    return (st.get("token") or {}).get("address")


def ensure_token(st: dict) -> dict:
    if token_address(st):
        print(f"  代币复用 {token_address(st)}")
        return st["token"]
    r = post("/api/accounts/generate", {"keyType": "ed25519"})
    if not r.get("success"):
        raise RuntimeError(f"生成代币地址失败: {str(r)[:300]}")
    tok = r["data"]

    cred_id = read_view("identity", "CredentialId",
                        {"issuer": ISSUER["address"], "credential_schema": SCHEMA})
    if not isinstance(cred_id, str):
        raise RuntimeError(f"CredentialId 返回异常: {cred_id!r}")
    print(f"  KycCert credential_id = {cred_id}")

    # CreateWithCompliance 的 token 参数是 Signer 角色:token 账户与 owner 都要签,
    # 故走 unified_dual_sign(payer=issuer 付 gas,ix=token 签指令)。
    r = post("/api/write", {
        "appName": "token", "methodName": "CreateWithCompliance",
        "paymentMode": "unified_dual_sign",
        "args": {
            "token": tok["address"], "owner": ISSUER["address"],
            "metadata": {"name": "ExpiryToken", "symbol": "EXP1", "decimals": 0,
                         "icon": AVATAR, "uri": ""},
            "credential_id": cred_id,
        },
        "payerPrivateKey": ISSUER["privateKey"],
        "payerAddress": ISSUER["address"],
        "signatureMode": {"type": "pubkey", "publicKey": ISSUER["publicKey"]},
        "ixAddress": tok["address"],
        "ixPrivateKey": tok["privateKey"],
        "ixSignatureMode": {"type": "pubkey", "publicKey": tok["publicKey"]},
        "wait": True, "waitTimeoutSecs": 120,
    })
    if not r.get("success"):
        raise RuntimeError(f"建币失败: {str(r)[:800]}")
    st["token"] = {"address": tok["address"], "privateKey": tok["privateKey"],
                   "owner": ISSUER["address"], "credentialId": cred_id,
                   "createTx": (r.get("data") or {}).get("txHash"),
                   "confirmed": (r.get("data") or {}).get("confirmed")}
    save_state(st)
    print(f"  ExpiryToken = {tok['address']} tx={st['token']['createTx']} "
          f"confirmed={st['token']['confirmed']}")
    return st["token"]


def ensure_mint(st: dict) -> dict:
    if (st["steps"].get("mint") or {}).get("txHash"):
        print(f"  已 mint tx={st['steps']['mint']['txHash']}")
        return st["steps"]["mint"]
    tok = st["token"]["address"]
    addrs = [st["accounts"][n]["address"] for n in GROUPS[L.EXPIRY_KIND] + GROUPS[L.LONG_KIND]]
    r = post("/api/write", {
        "appName": "token", "methodName": "MintBatch",
        "paymentMode": "unified_payer_all",
        "args": {"token": tok, "to": addrs, "amount": [MINT_AMOUNT] * len(addrs)},
        "payerPrivateKey": ISSUER["privateKey"],
        "payerAddress": ISSUER["address"],
        "signatureMode": {"type": "pubkey", "publicKey": ISSUER["publicKey"]},
        "wait": True, "waitTimeoutSecs": 120,
    })
    if not r.get("success"):
        raise RuntimeError(f"MintBatch 失败(过期前必须成功): {str(r)[:800]}")
    out = {"txHash": (r.get("data") or {}).get("txHash"),
           "confirmed": (r.get("data") or {}).get("confirmed"),
           "recipients": dict(zip(GROUPS[L.EXPIRY_KIND] + GROUPS[L.LONG_KIND],
                                  addrs)),
           "amounts": [MINT_AMOUNT] * len(addrs),
           "mintedAtMs": int(time.time() * 1000)}
    st["steps"]["mint"] = out
    save_state(st)
    print(f"  MintBatch tx={out['txHash']} confirmed={out['confirmed']}")
    return out


# ---------- [3] 守卫 ----------

def guard_all_valid(st: dict) -> dict:
    """过期前自检:mint 已成功 + 每人都 HasValidVcFromIssuer=true,否则熔断。"""
    out = {}
    bad = []
    for name, acct in st["accounts"].items():
        ok = bool(read_view("identity", "HasValidVcFromIssuer",
                            {"subject": acct["address"], "issuer": ISSUER["address"],
                             "credential_schema": SCHEMA}))
        bal = read_u64_tolerant("token", "BalanceOf",
                                {"token": st["token"]["address"],
                                 "account": acct["address"]})
        out[name] = {"hasValidVc": ok, "balance": bal}
        if not ok or bal < MINT_AMOUNT:
            bad.append(name)
    st["steps"]["guard"] = out
    save_state(st)
    if bad:
        raise RuntimeError(
            f"守卫失败 {bad}:证书已失效或未收到币 —— 有效期窗口不够,请重跑 setup")
    print("  守卫通过: " + ", ".join(
        f"{k}(vc✓ 余额{v['balance']})" for k, v in out.items()))
    return out


def expire_at(st: dict) -> int:
    """过期组的统一到期时刻(取最晚那张,保证都过期)。"""
    vals = [a["credential"]["validUntilMs"] for a in st["accounts"].values()
            if a["group"] == L.EXPIRY_KIND]
    return max(vals)


# ---------- [4] 等待 ----------

def wait_until(target_ms: int) -> None:
    while True:
        left = (target_ms - int(time.time() * 1000)) / 1000
        if left <= 0:
            print("  证书已过期")
            return
        print(f"  距过期 {left:.0f}s ...")
        time.sleep(min(30, max(1, int(left))))


# ---------- [5] 取证 ----------

def simulate_transfer(token: str, frm: str, to: str, amount: int) -> dict:
    r = post("/api/simulate", {
        "appName": "token", "methodName": "Transfer",
        "paymentMode": "unified_payer_all",
        "args": {"from": frm, "token": token, "to": to, "amount": amount},
        "payerAddress": frm,
        "signatureMode": {"type": "pubkey",
                          "publicKey": _pub_of(frm)},
    })
    return r


def _pub_of(address: str) -> str:
    for acct in _ACCTS.values():
        if acct["address"] == address:
            return acct["publicKey"]
    return ISSUER["publicKey"]


_ACCTS: dict = {}


def simulate_mint(token: str, to: str) -> dict:
    r = post("/api/simulate", {
        "appName": "token", "methodName": "Mint",
        "paymentMode": "unified_payer_all",
        "args": {"token": token, "to": to, "amount": 100},
        "payerAddress": ISSUER["address"],
        "signatureMode": {"type": "pubkey", "publicKey": ISSUER["publicKey"]},
    })
    return r


def probe_recipient(st: dict) -> dict:
    """A 项:过期者作为接收方是否被拦。

    判定一律走 simulate_receipt:该端点外层 success 恒 true,链端错误在
    data.receipt.Error 里。
    """
    tok = st["token"]["address"]
    a1 = st["accounts"]["A1"]["address"]
    b1 = st["accounts"]["B1"]["address"]

    exp_mint = simulate_mint(tok, a1)                       # owner → 过期者
    exp_xfer = simulate_transfer(tok, b1, a1, 1)            # 合规者 → 过期者
    ctrl_mint = simulate_mint(tok, b1)                       # owner → 对照组

    cls = L.classify_recipient_block
    exp_mint_c = cls(exp_mint)
    exp_xfer_c = cls(exp_xfer)
    ctrl_c = cls(ctrl_mint)
    return {
        "expiring": {
            "mintToExpired": {"simulate": exp_mint, **exp_mint_c},
            "transferToExpired": {"simulate": exp_xfer, **exp_xfer_c},
            # 两个口径任一被 520/521 拦即算成立
            "blocked": exp_mint_c["blocked"] or exp_xfer_c["blocked"],
        },
        "control": {
            "mintToControl": {"simulate": ctrl_mint, **ctrl_c},
            "blocked": ctrl_c["blocked"],
        },
    }


def probe_sender(st: dict) -> dict:
    """B 项:过期者作为 sender 能否转出(真实上链)。

    过期者是新建账户,没有 MIL 付 gas。若让它当 payer 只会撞 513 余额不足,
    验不出合规语义;故用 multi_signer:过期者签自己的指令,issuer 统一付 gas。
    """
    tok = st["token"]["address"]
    a1 = st["accounts"]["A1"]
    b1 = st["accounts"]["B1"]
    r = post("/api/write", {
        "appName": "token", "methodName": "Transfer",
        "paymentMode": "multi_signer",
        "args": {"from": a1["address"], "token": tok,
                 "to": b1["address"], "amount": 1},
        "signers": [{"address": a1["address"], "privateKey": a1["privateKey"],
                     "keyType": a1["keyType"],
                     "signatureMode": {"type": "pubkey",
                                       "publicKey": a1["publicKey"]}}],
        "gasPayer": {"address": ISSUER["address"],
                     "privateKey": ISSUER["privateKey"],
                     "keyType": ISSUER["keyType"],
                     "signatureMode": {"type": "pubkey",
                                       "publicKey": ISSUER["publicKey"]}},
        "wait": True, "waitTimeoutSecs": 120,
    })
    ok = bool(r.get("success"))
    err = "" if ok else json.dumps(r, ensure_ascii=False)
    out = L.classify_sender_transfer(ok, err)
    out["txHash"] = (r.get("data") or {}).get("txHash") if ok else None
    out["from"] = a1["address"]
    out["to"] = b1["address"]
    out["gasPaidBy"] = ISSUER["address"]
    return {"expiring": out}


def probe_assets(st: dict, bal_before: dict, supply_before: int) -> dict:
    """C 项:余额/总量/冻结量是否被回收。"""
    tok = st["token"]["address"]
    out = {}
    for name, acct in st["accounts"].items():
        bal = read_u64_tolerant("token", "BalanceOf",
                                {"token": tok, "account": acct["address"]})
        frozen = read_u64_tolerant("token", "FrozenOf",
                                   {"token": tok, "account": acct["address"]})
        out[name] = {"address": acct["address"], "balance": bal, "frozen": frozen,
                     "balanceBefore": bal_before.get(name)}
    supply = read_u64_tolerant("token", "TotalSupply", {"token": tok})
    exp = out["A1"]
    return {
        "expiring": {**L.assets_reclaimed(exp["balanceBefore"] or 0, exp["balance"],
                                          exp["frozen"], supply_before, supply),
                     "perAccount": out},
        "supply": {"before": supply_before, "after": supply},
    }


def probe_views(st: dict) -> dict:
    """D 项:三个视图在过期后是否一致。"""
    now_ms = int(time.time() * 1000)
    out = {}
    for name, acct in st["accounts"].items():
        listed = read_view("identity", "DisclosedVcs",
                           {"subject": acct["address"], "offset": 0, "limit": 10})
        item = next((x for x in (listed or []) if x.get("credential_schema") == SCHEMA), {})
        if item.get("valid_until_ms") is not None:
            item["valid_until_ms"] = int(item["valid_until_ms"])
        try:
            core = read_view("identity", "VcAttestationCore",
                             {"subject": acct["address"], "credential_schema": SCHEMA,
                              "issuer": ISSUER["address"]})
        except RuntimeError as e:
            core = {"error": str(e)[:200]}
        has = bool(read_view("identity", "HasValidVcFromIssuer",
                             {"subject": acct["address"], "issuer": ISSUER["address"],
                              "credential_schema": SCHEMA}))
        out[name] = {**L.summarize_views({"disclosed": item, "hasValidVc": has},
                                         now_ms=now_ms),
                     "core": core}
    return {"expiring": out["A1"], "control": out["B1"], "perAccount": out}


def probe_renewal(st: dict) -> dict:
    """E 项:过期后能否重新披露(续期)。

    同一 (subject, schema, issuer) 只允许一条披露且内容不可变,故预期 1071。
    这条决定线上运维方式:过期只能换 schema/换 issuer,不能原地续期。
    """
    a1 = st["accounts"]["A1"]
    now = int(time.time() * 1000)
    cred = L.credential_json(ISSUER["address"], a1["address"], SCHEMA,
                             "2026-11-04T00:00:00Z")
    payload = L.disclosure_request(ISSUER["privateKey"], a1["address"], SCHEMA,
                                   L.expiry_ms(now, 86400), cred)
    doc = post("/api/util/vc-attestation", payload)
    if doc.get("format") != "milon-vc-disclosure":
        return {"attempted": True, "renewed": False,
                "error": f"披露文档生成失败: {str(doc)[:300]}"}
    parsed = L.parse_disclosure_doc(doc)
    r = post("/api/write", {
        "appName": "identity", "methodName": "DiscloseVcAttestation",
        "paymentMode": "multi_signer",
        "args": {"subject": a1["address"], "issuer": ISSUER["address"],
                 "issuer_key_id": parsed["issuer_key_id"],
                 "credential_schema": SCHEMA,
                 "credential_hash": parsed["credential_hash"],
                 "valid_until_ms": parsed["valid_until_ms"],
                 "issuer_signature": parsed["issuer_signature"]},
        "signers": [{"address": a1["address"], "privateKey": a1["privateKey"],
                     "keyType": a1["keyType"],
                     "signatureMode": {"type": "pubkey",
                                       "publicKey": a1["publicKey"]}}],
        "gasPayer": {"address": ISSUER["address"],
                     "privateKey": ISSUER["privateKey"],
                     "keyType": ISSUER["keyType"],
                     "signatureMode": {"type": "pubkey",
                                       "publicKey": ISSUER["publicKey"]}},
        "wait": True, "waitTimeoutSecs": 120,
    })
    ok = bool(r.get("success"))
    err = "" if ok else json.dumps(r, ensure_ascii=False)
    code = L.extract_error_code(err)
    return {
        "attempted": True,
        "renewed": ok,
        "code": code,
        "error": err[:500] if not ok else None,
        "conclusion": ("可原地续期" if ok else
                       f"不可原地续期(错误码 {code}:内容不可变,须换 schema 或 issuer)"),
    }


def owner_write(method: str, args: dict) -> dict:
    """owner 单独签名的 token 写调用(合规策略开关均以 owner 为 signer_lookup)。"""
    r = post("/api/write", {
        "appName": "token", "methodName": method,
        "paymentMode": "unified_payer_all",
        "args": args,
        "payerPrivateKey": ISSUER["privateKey"],
        "payerAddress": ISSUER["address"],
        "signatureMode": {"type": "pubkey", "publicKey": ISSUER["publicKey"]},
        "wait": True, "waitTimeoutSecs": 120,
    })
    return r


def probe_owner_override(st: dict) -> dict:
    """F 项:owner 清空合规要求能否给过期者解套,以及加回后是否追溯。

    这是过期后唯一的链上解套手段。跑完必须把要求加回,恢复场景原状。
    """
    tok = st["token"]["address"]
    a1 = st["accounts"]["A1"]
    a2 = st["accounts"]["A2"]
    b1 = st["accounts"]["B1"]
    cred_id = st["token"]["credentialId"]

    def reqs():
        v = read_view("token", "Compliance", {"token": tok})
        return (v or {}).get("requirements") or []

    before = reqs()

    clr = owner_write("ClearComplianceRequirements", {"token": tok})
    cleared = bool(clr.get("success"))
    after_clear = reqs() if cleared else None

    # 清空后:过期者能否收款(真实 mint)
    mint_out = {"ok": False, "txHash": None, "error": None}
    if cleared:
        r = post("/api/write", {
            "appName": "token", "methodName": "Mint",
            "paymentMode": "unified_payer_all",
            "args": {"token": tok, "to": a2["address"], "amount": 7},
            "payerPrivateKey": ISSUER["privateKey"],
            "payerAddress": ISSUER["address"],
            "signatureMode": {"type": "pubkey", "publicKey": ISSUER["publicKey"]},
            "wait": True, "waitTimeoutSecs": 120,
        })
        mint_out = {"ok": bool(r.get("success")),
                    "txHash": (r.get("data") or {}).get("txHash"),
                    "error": None if r.get("success") else json.dumps(r, ensure_ascii=False)[:300]}

    # 加回要求,恢复原状
    restored = False
    if cleared and before:
        add = owner_write("AddComplianceRequirement",
                          {"token": tok, "credential_ids": before})
        restored = bool(add.get("success")) and reqs() == before

    # 加回后:过期者是否重新被拦
    reblocked = None
    if restored:
        sim = L.classify_recipient_block(simulate_mint(tok, a1["address"]))
        reblocked = sim["blocked"]

    # 加回后:清空期间收到的币能否转出(是否追溯清算)
    transfer_after_restore = None
    if restored and mint_out["ok"]:
        r = post("/api/write", {
            "appName": "token", "methodName": "Transfer",
            "paymentMode": "multi_signer",
            "args": {"from": a2["address"], "token": tok,
                     "to": b1["address"], "amount": 5},
            "signers": [{"address": a2["address"], "privateKey": a2["privateKey"],
                         "keyType": a2["keyType"],
                         "signatureMode": {"type": "pubkey",
                                           "publicKey": a2["publicKey"]}}],
            "gasPayer": {"address": ISSUER["address"],
                         "privateKey": ISSUER["privateKey"],
                         "keyType": ISSUER["keyType"],
                         "signatureMode": {"type": "pubkey",
                                           "publicKey": ISSUER["publicKey"]}},
            "wait": True, "waitTimeoutSecs": 120,
        })
        transfer_after_restore = {"ok": bool(r.get("success")),
                                  "txHash": (r.get("data") or {}).get("txHash"),
                                  "error": None if r.get("success")
                                  else json.dumps(r, ensure_ascii=False)[:300]}

    return {
        "requirementsBefore": before,
        "clearTx": (clr.get("data") or {}).get("txHash") if cleared else None,
        "cleared": cleared,
        "requirementsAfterClear": after_clear,
        "expiredCanReceiveWhenCleared": mint_out,
        "requirementsRestored": restored,
        "expiredReblockedAfterRestore": reblocked,
        "backdatedClawback": transfer_after_restore,
        "conclusion": (
            "owner 可清空合规要求给过期者解套(全局放开);加回后立即恢复拦截,"
            "但清空期间到账的币不被追溯"
            if cleared and restored else "解套实验未完整成立,详见各字段"
        ),
    }


def snapshot_before_expiry(st: dict) -> dict:
    """过期前基线:余额 + 总量。"""
    tok = st["token"]["address"]
    bal = {n: read_u64_tolerant("token", "BalanceOf",
                                {"token": tok, "account": a["address"]})
           for n, a in st["accounts"].items()}
    supply = read_u64_tolerant("token", "TotalSupply", {"token": tok})
    return {"balances": bal, "supply": supply}


# ---------- 主流程 ----------

def stage_setup(st: dict) -> dict:
    print("[0] 账户")
    global _ACCTS
    _ACCTS = ensure_accounts(st)

    print("[1] 批量上链(DID + 证书披露)")
    if not (st["steps"].get("batch") or {}).get("txHash"):
        now = int(time.time() * 1000)
        ins = build_batch(st, now)
        tx = submit_batch(st, ins)
        st["steps"]["batch"] = {"txHash": tx, "instructionCount": len(ins),
                               "submittedAtMs": now}
        save_state(st)
    else:
        print(f"  已上链 tx={st['steps']['batch']['txHash']}")
    expire_at(st)

    print("[2] 代币")
    ensure_token(st)
    ensure_mint(st)

    print("[3] 守卫")
    guard_all_valid(st)
    before = snapshot_before_expiry(st)
    st["steps"]["snapshotBefore"] = before
    save_state(st)
    ea = expire_at(st)
    print(f"  过期时刻 {time.strftime('%H:%M:%S', time.localtime(ea / 1000))}")
    return st


def stage_probe(st: dict) -> dict:
    global _ACCTS
    _ACCTS = st["accounts"]
    print("[4] 等待过期")
    wait_until(expire_at(st))

    before = st["steps"]["snapshotBefore"]
    print("[5] 取证")
    print("  - recipient 拦截")
    recipient = probe_recipient(st)
    print(f"    过期组 blocked={recipient['expiring']['blocked']} "
          f"对照组 blocked={recipient['control']['blocked']}")
    print("  - sender 转出")
    sender = probe_sender(st)
    print(f"    {sender['expiring']['verdict']}")
    print("  - 资产回收")
    assets = probe_assets(st, before["balances"], before["supply"])
    print(f"    reclaimed={assets['expiring']['reclaimed']} "
          f"余额 {before['balances']['A1']}→{assets['expiring']['perAccount']['A1']['balance']}")
    print("  - 视图一致性")
    views = probe_views(st)
    print(f"    过期组 consistent={views['expiring']['consistent']} "
          f"对照组 consistent={views['control']['consistent']}")
    print("  - 续期能力")
    renewal = probe_renewal(st)
    print(f"    {renewal['conclusion']}")
    print("  - owner 解套开关")
    override = probe_owner_override(st)
    print(f"    清空={override['cleared']} 恢复={override['requirementsRestored']} "
          f"加回后重拦={override['expiredReblockedAfterRestore']}")

    report = {
        "task": "合规代币 + 证书过期场景",
        "network": BASE,
        "issuer": ISSUER["address"],
        "schema": SCHEMA,
        "groups": {
            L.EXPIRY_KIND: {"validForSeconds": EXPIRY_SECONDS,
                            "accounts": [st["accounts"][n] for n in GROUPS[L.EXPIRY_KIND]]},
            L.LONG_KIND: {"validForSeconds": CONTROL_SECONDS,
                          "accounts": [st["accounts"][n] for n in GROUPS[L.LONG_KIND]]},
        },
        "token": st["token"],
        "batch": st["steps"]["batch"],
        "mint": st["steps"]["mint"],
        "snapshotBefore": before,
        "afterExpiry": {"recipient": recipient, "sender": sender,
                        "assets": assets, "views": views, "renewal": renewal,
                        "ownerOverride": override},
        "probedAtMs": int(time.time() * 1000),
    }
    report["verdict"] = L.verdict(report)
    with open(REPORT_FILE, "w", encoding="utf-8") as f:
        json.dump(report, f, ensure_ascii=False, indent=2)
    st["steps"]["probe"] = report["verdict"]
    save_state(st)
    print(f"\n报告已写入 {REPORT_FILE}")
    return report


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--stage", choices=["setup", "probe", "all"], default="all")
    args = ap.parse_args()
    st = load_state()
    try:
        if args.stage in ("setup", "all"):
            stage_setup(st)
        if args.stage in ("probe", "all"):
            stage_probe(st)
    except RuntimeError as e:
        print(f"\n中止: {e}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
