# -*- coding: utf-8 -*-
"""证书过期场景的纯逻辑部分(无 IO)。

只负责三件事:
1. 计算各组证书的 valid_until_ms(过期组必须给未来短值,链端拒绝过期披露 1066);
2. 组装 /api/util/vc-attestation 请求体与 identity.DiscloseVcAttestation 指令参数;
3. 把实测结果归类成结论(受理/拦截/资产回收/视图一致)。

链上行为一律由 run.py 实测取证,本模块不做假设。
"""
from __future__ import annotations

EXPIRY_KIND = "expiring"
LONG_KIND = "long_lived"

# 链端 identity.DiscloseVcAttestation 上限语义:valid_until_ms 必须严格在未来,
# 10 位秒级时间戳会被解释成 1970 年,提交即报 1066 VcAttestationNotCurrentlyValid。
SECONDS_TIMESTAMP_CEILING = 100_000_000_000  # < 1e11 视为秒级时间戳


def expiry_ms(now_ms: int, seconds: int) -> int:
    """派生披露有效期(毫秒)。seconds 必须 > 0:过期态只能靠未来值自然到期造出来。"""
    if seconds <= 0:
        raise ValueError("seconds 必须大于 0:链端拒绝披露已过期凭证(1066)")
    return int(now_ms) + int(seconds) * 1000


def check_valid_until_ms(value: int, now_ms: int) -> None:
    """本地前置校验,提前复现链端 1066 的两种触发条件。"""
    if value < SECONDS_TIMESTAMP_CEILING:
        raise ValueError(f"valid_until_ms={value} 疑似秒级时间戳(应为 13 位毫秒)")
    if value <= now_ms:
        raise ValueError(f"valid_until_ms={value} 不晚于当前 {now_ms},链端会拒收(1066)")


def credential_json(issuer: str, subject: str, schema: str, issued_at: str) -> str:
    """凭证正文:规范化 JSON(sort_keys + 紧凑分隔符),sha256 即 credential_hash。"""
    import json

    return json.dumps(
        {
            "issuedAt": issued_at,
            "issuer": issuer,
            "schema": schema,
            "subject": subject,
        },
        separators=(",", ":"),
        sort_keys=True,
    )


def disclosure_request(issuer_private_key: str, subject_address: str, schema: str,
                       valid_until_ms: int | None, cred_json: str) -> dict:
    """POST /api/util/vc-attestation 的请求体。

    valid_until_ms=None 表示长期有效(端点按 0 透传),过期组必须显式给毫秒值。
    """
    payload = {
        "issuerPrivateKey": issuer_private_key,
        "subjectAddress": subject_address,
        "credentialSchema": schema,
        "credentialJson": cred_json,
    }
    if valid_until_ms is None:
        payload["validUntilMs"] = 0
    else:
        payload["validUntilMs"] = int(valid_until_ms)
    return payload


def did_create_instruction(subject_address: str, public_key: str, avatar_uri: str) -> dict:
    """identity.Create 指令。DidKeyInput.label 必须显式 null(缺省报 missing struct field)。"""
    return {
        "appName": "identity",
        "methodName": "Create",
        "args": {
            "subject": subject_address,
            "doc": {
                "subject_type": "Personal",
                "keys": [{"public_key": public_key, "label": None}],
                "services": [],
                "avatar_uri": avatar_uri,
            },
        },
    }


def disclose_instruction(subject_address: str, issuer: str, schema: str,
                         credential_hash: str, valid_until_ms: int | None,
                         issuer_signature: str, issuer_key_id: int = 0) -> dict:
    """identity.DiscloseVcAttestation 指令。hash 取披露文档里的 32 字节数组转 hex。"""
    return {
        "appName": "identity",
        "methodName": "DiscloseVcAttestation",
        "args": {
            "subject": subject_address,
            "issuer": issuer,
            "issuer_key_id": issuer_key_id,
            "credential_schema": schema,
            "credential_hash": credential_hash,
            "valid_until_ms": valid_until_ms,
            "issuer_signature": issuer_signature,
        },
    }


def parse_disclosure_doc(body: dict) -> dict:
    """从 /api/util/vc-attestation 响应里取出上链所需三件套。"""
    if body.get("format") != "milon-vc-disclosure":
        raise ValueError(f"意外的披露文档格式: {str(body)[:200]}")
    args = (body.get("disclosure") or {}).get("args") or {}
    raw_hash = args.get("credential_hash")
    if not isinstance(raw_hash, list) or len(raw_hash) != 32:
        raise ValueError(f"credential_hash 应为 32 字节数组, got {raw_hash!r}")
    return {
        "credential_hash": bytes(raw_hash).hex(),
        "issuer_signature": args["issuer_signature"],
        "issuer_key_id": args.get("issuer_key_id", 0),
        "valid_until_ms": args.get("valid_until_ms"),
    }


def simulate_receipt(resp: dict) -> dict:
    """从 /api/simulate 响应里取链端回执错误。

    该端点即使链端执行失败也返回 success=true,真实结果在 data.receipt.Error,
    故不能拿外层 success 当判定依据;也不宜在整串 JSON 里正则抓码(rawTx 的
    hex 里可能撞出 "520")。
    """
    data = resp.get("data") or {}
    receipt = data.get("receipt") or {}
    err = receipt.get("Error") or {}
    code = err.get("Code")
    return {
        "failed": bool(code),
        "code": int(code) if code else None,
        "message": err.get("Message") or "",
        "state": receipt.get("State"),
    }


def extract_error_code(err_text: str) -> int | None:
    """从链端报错文本里取错误码;520=VcRequired(合规拦截)。"""
    import re

    m = re.search(r"\b(5\d\d|10\d\d|12\d\d)\b", err_text or "")
    return int(m.group(1)) if m else None


def classify_recipient_block(sim: dict) -> dict:
    """接收方被拦的判定:回执出现 520/521 即视为合规拦截成立。

    入参是 /api/simulate 的完整响应,不是错误文本——外层 success 恒 true。
    """
    r = simulate_receipt(sim)
    return {"blocked": r["code"] in (520, 521), "code": r["code"],
            "raw": r["message"][:500]}


def classify_sender_transfer(ok: bool, err_text: str) -> dict:
    """过期者作为 sender 的判定:成功=过期不冻结资产;510 段错误=被链端拦。

    真实写交易的失败在 message/正文里,故这里按文本抓码。
    """
    code = extract_error_code(err_text)
    return {
        "allowed": bool(ok),
        "code": code,
        "verdict": "过期仍可转出(资产未被冻结)" if ok else f"转出被拦(错误码 {code})",
        "raw": (err_text or "")[:500],
    }


def assets_reclaimed(bal_before: int, bal_after: int, frozen: int,
                     supply_before: int, supply_after: int) -> dict:
    """资产是否被回收:余额归零或总量减少 = 被回收。"""
    return {
        "balanceBefore": bal_before,
        "balanceAfter": bal_after,
        "frozen": frozen,
        "totalSupplyBefore": supply_before,
        "totalSupplyAfter": supply_after,
        "reclaimed": (bal_after == 0 and bal_before > 0) or supply_after < supply_before,
    }


def summarize_views(views: dict, now_ms: int | None = None) -> dict:
    """视图一致性:DisclosedVcs.is_valid 与 HasValidVcFromIssuer 是否互相吻合。

    一致性 ≠ 都失效:长期有效组两处都为 true 同样是一致的。给了 now_ms 时
    额外核对 valid_until_ms 是否与 is_valid 自洽(过期却仍 valid 即矛盾)。
    """
    disclosed = views.get("disclosed") or {}
    is_valid = disclosed.get("is_valid")
    has_valid = views.get("hasValidVc")
    consistent = is_valid is not None and has_valid is not None and is_valid == has_valid

    valid_until = disclosed.get("valid_until_ms")
    expiry_consistent = None
    if now_ms is not None and valid_until is not None:
        expired = int(valid_until) <= int(now_ms)
        expiry_consistent = (expired == (is_valid is False))

    return {
        "disclosedIsValid": is_valid,
        "hasValidVc": has_valid,
        "validUntilMs": valid_until,
        "consistent": consistent and (expiry_consistent is not False),
        "expiryConsistent": expiry_consistent,
    }


def verdict(report: dict) -> dict:
    """把各观测项压成一句话结论(不含推测,只描述实测)。"""
    expiry = report.get("groups", {}).get(EXPIRY_KIND, {})
    control = report.get("groups", {}).get(LONG_KIND, {})
    after = report.get("afterExpiry", {})
    rec = after.get("recipient", {})
    sender = after.get("sender", {})
    assets = after.get("assets", {})
    views = after.get("views", {})
    renewal = after.get("renewal", {})
    override = after.get("ownerOverride", {})
    return {
        "expiringRecipientBlocked": rec.get("expiring", {}).get("blocked"),
        "controlRecipientBlocked": rec.get("control", {}).get("blocked"),
        "expiringSenderAllowed": sender.get("expiring", {}).get("allowed"),
        "assetsReclaimed": assets.get("expiring", {}).get("reclaimed"),
        "viewsConsistent": views.get("expiring", {}).get("consistent"),
        "renewableInPlace": renewal.get("renewed"),
        "ownerCanUnblock": override.get("cleared"),
        "noBackdatedClawback": (override.get("backdatedClawback") or {}).get("ok"),
        "survived": (
            rec.get("expiring", {}).get("blocked") is True
            and rec.get("control", {}).get("blocked") is False
            and assets.get("expiring", {}).get("reclaimed") is False
            and views.get("expiring", {}).get("consistent") is True
        ),
        "groupSizes": {"expiring": len(expiry.get("accounts") or []),
                       "control": len(control.get("accounts") or [])},
    }
