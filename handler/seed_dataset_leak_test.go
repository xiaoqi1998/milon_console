package handler

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// D-01（需求书九・代码审查）：数据集总览端点曾把 state 里 pqsigners:/pqowner:
// 阶段的明文 FN-DSA-512 私钥（2562 hex）原样透给 HTTP。state 文件存私钥是
// 运行时签名所需（seed_pq_signers.go），但 dataset 端点是展示出口，前端不
// 消费私钥——必须在出口剥离，publicKey/address 保留供排查。

// fakePqSk 短假私钥：断言只关心字符串是否出现在响应里，无需真 2562 位长度。
const fakePqSk = "f0e1d2c3f0e1d2c3f0e1d2c3f0e1d2c3f0e1d2c3f0e1d2c3f0e1d2c3f0e1d2c3"

func seedStateWithPqStages() map[string]map[string]any {
	return map[string]map[string]any{
		"aaa:multisig": {
			// owner stage：单对象载体
			"pqowner:ms01": map[string]any{
				"privateKey": fakePqSk,
				"publicKey":  "pub-aaa",
				"address":    "addr-owner",
			},
			// signers stage：数组载体
			"pqsigners:ms01": []any{
				map[string]any{"name": "ms01-pq1", "privateKey": fakePqSk, "publicKey": "pub-1", "address": "addr-1"},
				map[string]any{"name": "ms01-pq2", "privateKey": fakePqSk, "publicKey": "pub-2", "address": "addr-2"},
			},
			// 同模块普通 stage 不该被误伤
			"create:ms01": map[string]any{"txHash": "tx-create", "address": "addr-ms01"},
		},
	}
}

// TestSeedDataset_PqStagesRedactedPrivateKey 私钥不得出现在 dataset 响应里；
// publicKey/address 保留，state 文件本身不动。
func TestSeedDataset_PqStagesRedactedPrivateKey(t *testing.T) {
	dir := t.TempDir()
	p := dir + string(os.PathSeparator) + "seed_state.json"
	writeDatasetState(t, p, seedStateWithPqStages())
	h := newDatasetHandlerAt(t, p)

	w, raw := seedDatasetGet(t, h, "")
	if w.Code != 200 {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if strings.Contains(body, fakePqSk) {
		t.Fatalf("响应泄漏了 pq 私钥: %s", body)
	}
	if strings.Contains(body, `"privateKey"`) {
		t.Fatalf("响应含 privateKey 字段: %s", body)
	}

	// publicKey/address 仍在（保留排查能力）
	data, _ := raw["data"].(map[string]any)
	ds, _ := data["datasets"].([]any)
	if len(ds) != 1 {
		t.Fatalf("datasets=%d", len(ds))
	}
	modules, _ := ds[0].(map[string]any)["modules"].(map[string]any)
	ms, _ := modules["multisig"].(map[string]any)
	if ms == nil {
		t.Fatalf("multisig 模块缺失: %s", body)
	}
	owner, _ := ms["pqowner:ms01"].(map[string]any)
	if owner == nil || owner["publicKey"] != "pub-aaa" || owner["address"] != "addr-owner" {
		t.Fatalf("pqowner 应保留 publicKey/address, got %#v", owner)
	}
	signers, _ := ms["pqsigners:ms01"].([]any)
	if len(signers) != 2 {
		t.Fatalf("pqsigners 应保留 2 项, got %d", len(signers))
	}
	s1, _ := signers[0].(map[string]any)
	if s1["publicKey"] != "pub-1" || s1["address"] != "addr-1" || s1["name"] != "ms01-pq1" {
		t.Fatalf("pqsigners[0] 应保留公开字段, got %#v", s1)
	}
	// 普通 stage 原样
	create, _ := ms["create:ms01"].(map[string]any)
	if create == nil || create["txHash"] != "tx-create" {
		t.Fatalf("create stage 不该被脱敏, got %#v", create)
	}

	// state 文件不动（出口脱敏，不删落盘私钥——运行时签名还要用）
	rawState, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawState), fakePqSk) {
		t.Fatalf("state 文件里的私钥不该被删")
	}
	var after map[string]map[string]any
	if json.Unmarshal(rawState, &after) != nil || after["aaa:multisig"] == nil {
		t.Fatalf("state 文件损坏: %s", rawState)
	}
}
