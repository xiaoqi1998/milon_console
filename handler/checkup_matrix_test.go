package handler

import (
	"strings"
	"testing"
)

func TestCheckupFieldMatrixShape(t *testing.T) {
	if len(checkupFieldMatrix) < 20 {
		t.Fatalf("矩阵行数 = %d, 期望覆盖四张表全部字段(>=20)", len(checkupFieldMatrix))
	}
	allowedObj := map[string]bool{"account": true, "token": true, "sft": true, "block": true, "tx": true}
	seen := map[string]bool{}
	blindFields := map[string]bool{}
	for _, r := range checkupFieldMatrix {
		if !allowedObj[r.Object] {
			t.Errorf("非法 object: %q (%s)", r.Object, r.Field)
		}
		if r.Field == "" || r.Onchain == "" || r.Index == "" || r.Compare == "" {
			t.Errorf("行字段不完整: %+v", r)
		}
		key := r.Object + "." + r.Field
		if seen[key] {
			t.Errorf("重复行: %s", key)
		}
		seen[key] = true
		if !r.Comparable {
			if strings.TrimSpace(r.BlindReason) == "" {
				t.Errorf("盲区行必须写 blindReason: %s", key)
			}
			blindFields[r.Field] = true
		}
	}
	for _, want := range []string{"token.total_supply", "account.balance", "sft.total_supply", "block.hash", "tx.status"} {
		if !seen[want] {
			t.Errorf("缺少关键行: %s", want)
		}
	}
	if len(blindFields) < 3 {
		t.Fatalf("盲区清单应非空且至少 3 行, got %v", blindFields)
	}
	for _, bf := range []string{"tx_count", "holder_count", "transfer_count"} {
		if !blindFields[bf] {
			t.Errorf("盲区清单缺少 %s", bf)
		}
	}
}

func TestCheckupMatrixAPI(t *testing.T) {
	r, _ := setupCheckupAPITest(t, checkupLayerDef{Layer: "LX", Title: "临时层", Fn: func(*checkupCtx) []CheckupItem { return nil }})
	code, out := doCheckupJSON(t, r, "GET", "/api/checkup/matrix", "")
	if code != 200 {
		t.Fatalf("matrix code = %d", code)
	}
	data := checkupRespData(t, out)
	rows, _ := data["rows"].([]any)
	blind, _ := data["blind"].([]any)
	if len(rows) != len(checkupFieldMatrix) {
		t.Errorf("rows = %d, want %d", len(rows), len(checkupFieldMatrix))
	}
	if len(blind) == 0 {
		t.Error("blind 清单不应为空")
	}
	first, _ := blind[0].(map[string]any)
	if first["reason"] == nil || first["reason"] == "" {
		t.Errorf("blind 行应带 reason: %v", first)
	}
	if data["comparableCount"].(float64) != float64(len(rows)-len(blind)) {
		t.Errorf("comparableCount 不对: %v", data["comparableCount"])
	}
}
