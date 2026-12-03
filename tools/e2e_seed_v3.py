#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""测试数据 v3 单实体生成 E2E。

前置: 服务已在 18080 端口运行(devNet)。
运行: /d/miniconda/python.exe -I tools/e2e_seed_v3.py
"""
import json
import sys
import time
import urllib.error
import urllib.request

BASE = "http://127.0.0.1:18080"
PHRASE = "e2e-seed-v3-" + str(int(time.time()))


def post(path, payload):
    req = urllib.request.Request(
        BASE + path,
        data=json.dumps(payload).encode(),
        headers={"Content-Type": "application/json"},
        method="POST",
    )
    with urllib.request.urlopen(req, timeout=180) as r:
        return json.loads(r.read())


def get(path):
    with urllib.request.urlopen(BASE + path, timeout=60) as r:
        return json.loads(r.read())


def delete(path):
    req = urllib.request.Request(BASE + path, method="DELETE")
    with urllib.request.urlopen(req, timeout=60) as r:
        return json.loads(r.read())


def wait_job(job_id, timeout=300):
    deadline = time.time() + timeout
    while time.time() < deadline:
        body = get("/api/tool/seed/status/" + job_id)
        if not body.get("success"):
            raise RuntimeError("status 查询失败: " + str(body))
        snap = body["data"]
        if snap["status"] != "running":
            return snap
        time.sleep(2)
    raise TimeoutError("job " + job_id + " 超时")


def main():
    failures = []

    # 1. 单实体建一个 SFT
    r = post("/api/tool/seed", {
        "seedPhrase": PHRASE,
        "actions": [{"id": "sft.create", "enabled": True, "params": {"count": 1}}],
        "runOptions": {"onError": "continue"},
    })
    if not r.get("success"):
        print("启动失败:", r)
        return 1
    job_id = r["data"]["jobId"]
    snap = wait_job(job_id)
    if snap["status"] not in ("completed", "completed_with_errors"):
        failures.append("SFT 创建任务状态: " + snap["status"])
    ds_id = snap.get("datasetId")
    if not ds_id:
        failures.append("响应缺 datasetId")

    # 2. /dataset 应能看到该 SFT
    data = get("/api/tool/seed/dataset")["data"]
    ds = [d for d in data["datasets"] if d["datasetId"] == ds_id]
    if not ds:
        failures.append("数据集未出现在 /dataset: " + str(ds_id))
    else:
        sfts = ds[0]["entities"]["sfts"]
        if not sfts:
            failures.append("entities.sfts 为空")
        elif not sfts[0].get("address"):
            failures.append("SFT 缺地址")

    # 3. 覆盖矩阵
    cov = get("/api/tool/seed/coverage")["data"]
    if cov["total"] < 300:
        failures.append("覆盖矩阵 total 异常: " + str(cov["total"]))
    if cov["covered"] < 30:
        failures.append("covered 过低: " + str(cov["covered"]))

    # 4. 执行记录
    runs = get("/api/tool/seed/runs?limit=5")["data"]
    if not any(x["jobId"] == job_id for x in runs):
        failures.append("执行记录里找不到刚跑的任务")

    # 5. 另一个短语 → 不同 datasetId
    r2 = post("/api/tool/seed", {
        "seedPhrase": PHRASE + "-b",
        "actions": [{"id": "sft.create", "enabled": True, "params": {"count": 1}}],
        "runOptions": {"onError": "continue"},
    })
    snap2 = wait_job(r2["data"]["jobId"])
    if snap2.get("datasetId") == ds_id:
        failures.append("不同短语产生了相同 datasetId")

    # 6. 删除本地记录
    try:
        del_res = delete("/api/tool/seed/dataset/" + ds_id)
        if not del_res.get("success"):
            failures.append("删除数据集失败: " + str(del_res))
    except urllib.error.HTTPError as e:
        failures.append("删除数据集 HTTP " + str(e.code))

    if failures:
        print("E2E 失败:")
        for f in failures:
            print("  -", f)
        return 1
    print("E2E 全部通过 (datasetId=%s)" % ds_id)
    return 0


if __name__ == "__main__":
    sys.exit(main())
