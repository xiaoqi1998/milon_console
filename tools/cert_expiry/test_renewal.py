# -*- coding: utf-8 -*-
"""续期路径的纯逻辑单测:组织 schema 容量判定 / 路径结论归类。

链上行为由 renewal.py 实测,这里只钉死判据,避免把"数量没超"写成"能加"。
"""
import os
import sys

import pytest

HERE = os.path.dirname(os.path.abspath(__file__))
if HERE not in sys.path:
    sys.path.insert(0, HERE)

import renewal as R  # noqa: E402


class TestOrgSchemaCapacity:
    def test_org_b_has_room(self):
        assert R.org_has_room(6) is True

    def test_org_a_at_limit(self):
        assert R.org_has_room(16) is False

    def test_one_below_limit_has_room(self):
        assert R.org_has_room(15) is True

    def test_over_limit_has_no_room(self):
        assert R.org_has_room(17) is False


class TestPlanNewSchemaCount:
    def test_appending_grows_by_one(self):
        assert R.plan_new_schema_count(6) == 7

    def test_at_limit_exceeds(self):
        assert R.plan_new_schema_count(16) == 17
        assert R.plan_new_schema_count(16) > R.ORG_SCHEMA_LIMIT


class TestClassifyInplaceRenewal:
    def test_1071_means_not_renewable(self):
        got = R.classify_inplace_renewal(False, 1071)
        assert got["renewed"] is False
        assert "1071" in got["conclusion"]

    def test_success_means_renewable(self):
        got = R.classify_inplace_renewal(True, None)
        assert got["renewed"] is True


class TestClassifySchemaAdd:
    def test_1056_is_limit_hit(self):
        got = R.classify_schema_add(False, 1056, before=16, after=16)
        assert got["atLimit"] is True
        assert "上限" in got["conclusion"]

    def test_success_reports_new_count(self):
        got = R.classify_schema_add(True, None, before=6, after=7)
        assert got["atLimit"] is False
        assert "7" in got["conclusion"]


class TestClassifyNewIssuer:
    def test_success_means_recovered(self):
        got = R.classify_new_issuer(True, None, True, reused=False)
        assert "重新具备收款资格" in got["conclusion"]

    def test_idempotent_reuse_still_counts_as_issued(self):
        """重跑撞 1071 但链上有效 => 判为已签发,不把成功改判成失败。"""
        got = R.classify_new_issuer(True, 1071, True, reused=True)
        assert "复用上轮" in got["conclusion"]

    def test_real_failure_reports_code(self):
        got = R.classify_new_issuer(False, 1071, False, reused=False)
        assert "1071" in got["conclusion"]


class TestClassifyCrossAccept:
    def test_new_cert_not_accepted_by_old_token(self):
        got = R.classify_cross_accept(old_token_blocked=True)
        assert got["requiresOwnerAction"] is True

    def test_new_cert_accepted(self):
        got = R.classify_cross_accept(old_token_blocked=False)
        assert got["requiresOwnerAction"] is False
