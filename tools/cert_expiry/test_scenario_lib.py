# -*- coding: utf-8 -*-
"""证书过期场景纯逻辑单测(不碰链):有效期派生/前置校验/指令组装/结论归类。"""
import json
import os
import sys

import pytest

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
if ROOT not in sys.path:
    sys.path.insert(0, ROOT)

import scenario_lib as L  # noqa: E402

NOW = 1_800_000_000_000  # 13 位毫秒


class TestExpiryMs:
    def test_three_minutes_after_now(self):
        assert L.expiry_ms(NOW, 180) == NOW + 180_000

    def test_returns_millisecond_scale(self):
        val = L.expiry_ms(NOW, 60)
        assert val > L.SECONDS_TIMESTAMP_CEILING

    @pytest.mark.parametrize("seconds", [0, -1, -180])
    def test_rejects_non_positive(self, seconds):
        with pytest.raises(ValueError, match="1066"):
            L.expiry_ms(NOW, seconds)


class TestCheckValidUntil:
    def test_future_ms_passes(self):
        L.check_valid_until_ms(NOW + 180_000, NOW)

    def test_second_scale_rejected(self):
        with pytest.raises(ValueError, match="秒级"):
            L.check_valid_until_ms(1_800_000_000, NOW)

    def test_already_expired_rejected(self):
        with pytest.raises(ValueError, match="1066"):
            L.check_valid_until_ms(NOW - 1_000, NOW)

    def test_equal_to_now_rejected(self):
        with pytest.raises(ValueError, match="1066"):
            L.check_valid_until_ms(NOW, NOW)


class TestCredentialJson:
    def test_is_canonical_and_stable(self):
        a = L.credential_json("iss", "subj", "KycCert", "2026-11-04T00:00:00Z")
        b = L.credential_json("iss", "subj", "KycCert", "2026-11-04T00:00:00Z")
        assert a == b
        assert a == ('{"issuedAt":"2026-11-04T00:00:00Z","issuer":"iss",'
                     '"schema":"KycCert","subject":"subj"}')

    def test_round_trips_as_json(self):
        obj = json.loads(L.credential_json("i", "s", "X", "t"))
        assert obj["schema"] == "X"


class TestDisclosureRequest:
    def test_expiring_uses_ms_value(self):
        req = L.disclosure_request("pk", "addr", "KycCert", NOW + 180_000, "{}")
        assert req["validUntilMs"] == NOW + 180_000

    def test_long_lived_sends_zero(self):
        req = L.disclosure_request("pk", "addr", "KycCert", None, "{}")
        assert req["validUntilMs"] == 0

    def test_carries_subject_and_schema(self):
        req = L.disclosure_request("pk", "addr", "KycCert", None, '{"a":1}')
        assert req["subjectAddress"] == "addr"
        assert req["credentialSchema"] == "KycCert"
        assert req["credentialJson"] == '{"a":1}'


class TestInstructions:
    def test_did_key_label_is_explicit_null(self):
        ins = L.did_create_instruction("addr", "02ab", "https://x/y.png")
        key = ins["args"]["doc"]["keys"][0]
        assert "label" in key and key["label"] is None

    def test_did_instruction_shape(self):
        ins = L.did_create_instruction("addr", "02ab", "https://x/y.png")
        assert ins["appName"] == "identity"
        assert ins["methodName"] == "Create"
        assert ins["args"]["subject"] == "addr"
        assert ins["args"]["doc"]["services"] == []

    def test_disclose_passes_expiry_through(self):
        ins = L.disclose_instruction("subj", "iss", "KycCert", "ab" * 32,
                                     NOW + 180_000, "sig")
        a = ins["args"]
        assert a["valid_until_ms"] == NOW + 180_000
        assert a["credential_hash"] == "ab" * 32
        assert a["issuer_key_id"] == 0

    def test_disclose_long_lived_null(self):
        ins = L.disclose_instruction("subj", "iss", "KycCert", "ab" * 32, None, "sig")
        assert ins["args"]["valid_until_ms"] is None


class TestParseDisclosureDoc:
    def _doc(self, hash_bytes, valid_until=None):
        return {"format": "milon-vc-disclosure",
                "disclosure": {"args": {"credential_hash": hash_bytes,
                                        "issuer_signature": "deadbeef",
                                        "issuer_key_id": 0,
                                        "valid_until_ms": valid_until}}}

    def test_extracts_hex_hash_and_sig(self):
        out = L.parse_disclosure_doc(self._doc([0] * 31 + [255], NOW + 1000))
        assert out["credential_hash"] == "00" * 31 + "ff"
        assert out["issuer_signature"] == "deadbeef"
        assert out["valid_until_ms"] == NOW + 1000

    def test_wrong_format_raises(self):
        with pytest.raises(ValueError, match="格式"):
            L.parse_disclosure_doc({"format": "something-else"})

    def test_wrong_hash_length_raises(self):
        with pytest.raises(ValueError, match="32 字节"):
            L.parse_disclosure_doc(self._doc([1, 2, 3]))


class TestSimulateReceipt:
    def _resp(self, code=None, message="", state=0):
        return {"success": True, "data": {"receipt": {
            "State": state, "Error": ({"Code": code, "Message": message} if code else None)}}}

    def test_extracts_chain_error_despite_outer_success(self):
        got = L.simulate_receipt(self._resp(520, "VC `KycCert` required"))
        assert got["failed"] is True
        assert got["code"] == 520
        assert "KycCert" in got["message"]

    def test_no_error_means_passed(self):
        got = L.simulate_receipt(self._resp(None))
        assert got["failed"] is False and got["code"] is None

    def test_missing_receipt_is_tolerated(self):
        got = L.simulate_receipt({"success": True, "data": {}})
        assert got["failed"] is False


class TestErrorClassification:
    def test_vc_required_code(self):
        assert L.extract_error_code("chain error 520: VC `KycCert` required") == 520

    def test_no_code_returns_none(self):
        assert L.extract_error_code("timeout") is None

    def test_recipient_blocked_on_520(self):
        got = L.classify_recipient_block(
            {"success": True, "data": {"receipt": {
                "State": 2, "Error": {"Code": 520, "Message": "VcRequired"}}}})
        assert got["blocked"] is True and got["code"] == 520

    def test_recipient_not_blocked_when_receipt_clean(self):
        got = L.classify_recipient_block(
            {"success": True, "data": {"receipt": {"State": 1, "Error": None}}})
        assert got["blocked"] is False

    def test_recipient_not_fooled_by_success_flag(self):
        """外层 success=true 不代表链端执行成功,必须看回执。"""
        got = L.classify_recipient_block({"success": True, "data": {}})
        assert got["blocked"] is False

    def test_sender_allowed_verdict(self):
        got = L.classify_sender_transfer(True, "")
        assert got["allowed"] is True
        assert "未被冻结" in got["verdict"]

    def test_sender_blocked_verdict_has_code(self):
        got = L.classify_sender_transfer(False, "chain error 520 VcRequired")
        assert got["allowed"] is False and got["code"] == 520


class TestAssets:
    def test_not_reclaimed_when_balance_kept(self):
        got = L.assets_reclaimed(1000, 1000, 0, 3000, 3000)
        assert got["reclaimed"] is False

    def test_reclaimed_when_balance_zeroed(self):
        assert L.assets_reclaimed(1000, 0, 0, 3000, 3000)["reclaimed"] is True

    def test_reclaimed_when_supply_burned(self):
        assert L.assets_reclaimed(1000, 1000, 0, 3000, 2000)["reclaimed"] is True


class TestViews:
    def test_consistent_when_both_false(self):
        got = L.summarize_views({"disclosed": {"is_valid": False,
                                               "valid_until_ms": NOW - 1},
                                 "hasValidVc": False}, now_ms=NOW)
        assert got["consistent"] is True

    def test_consistent_when_both_true(self):
        """长期有效组:两处都 true 同样是一致的(不能判成矛盾)。"""
        got = L.summarize_views({"disclosed": {"is_valid": True,
                                               "valid_until_ms": NOW + 10**9},
                                 "hasValidVc": True}, now_ms=NOW)
        assert got["consistent"] is True

    def test_inconsistent_when_view_disagrees(self):
        got = L.summarize_views({"disclosed": {"is_valid": False,
                                               "valid_until_ms": NOW - 1},
                                 "hasValidVc": True}, now_ms=NOW)
        assert got["consistent"] is False

    def test_inconsistent_when_expired_but_reported_valid(self):
        got = L.summarize_views({"disclosed": {"is_valid": True,
                                               "valid_until_ms": NOW - 1},
                                 "hasValidVc": True}, now_ms=NOW)
        assert got["expiryConsistent"] is False
        assert got["consistent"] is False

    def test_consistent_when_future_valid_and_valid(self):
        got = L.summarize_views({"disclosed": {"is_valid": True,
                                               "valid_until_ms": NOW + 1000},
                                 "hasValidVc": True}, now_ms=NOW)
        assert got["expiryConsistent"] is True
        assert got["consistent"] is True

    def test_missing_view_values_are_not_consistent(self):
        got = L.summarize_views({"disclosed": {}, "hasValidVc": None})
        assert got["consistent"] is False


class TestVerdict:
    def _report(self, exp_blocked=True, ctrl_blocked=False, sender_ok=True,
                reclaimed=False, consistent=True, renewed=False,
                unblocked=True, no_clawback=True):
        return {
            "groups": {"expiring": {"accounts": [1, 2]},
                       "long_lived": {"accounts": [3]}},
            "afterExpiry": {
                "recipient": {"expiring": {"blocked": exp_blocked},
                              "control": {"blocked": ctrl_blocked}},
                "sender": {"expiring": {"allowed": sender_ok}},
                "assets": {"expiring": {"reclaimed": reclaimed}},
                "views": {"expiring": {"consistent": consistent}},
                "renewal": {"renewed": renewed},
                "ownerOverride": {"cleared": unblocked,
                                  "backdatedClawback": {"ok": no_clawback}},
            },
        }

    def test_survived_when_all_signals_align(self):
        out = L.verdict(self._report())
        assert out["survived"] is True
        assert out["groupSizes"] == {"expiring": 2, "control": 1}

    def test_renewal_flag_surfaces_in_verdict(self):
        assert L.verdict(self._report(renewed=True))["renewableInPlace"] is True

    def test_owner_switch_flags_surface_in_verdict(self):
        out = L.verdict(self._report(unblocked=True, no_clawback=True))
        assert out["ownerCanUnblock"] is True
        assert out["noBackdatedClawback"] is True

    @pytest.mark.parametrize("kw", [
        {"exp_blocked": False}, {"ctrl_blocked": True},
        {"reclaimed": True}, {"consistent": False},
    ])
    def test_not_survived_on_any_mismatch(self, kw):
        assert L.verdict(self._report(**kw))["survived"] is False
