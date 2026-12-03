package handler

import "testing"

// ==================== flowViewOK 须识别 map 形式的链端错误 ====================
// 回归:flowViewOK 只判 *api.ApiFailure。而 view 失败时常返回
// map[string]any{"Message":..., "Code":1030},被误判为「有值」→
// vcFlowEnsureOrganization 以为组织已注册而整体跳过 →
// 合规链路 credential definition not found(1062)。
//
// 修法:识别带 Code/Message 的 map 形式失败。

func TestFlowViewOK_Nil(t *testing.T) {
	if flowViewOK(nil) {
		t.Fatal("nil 应视为失败")
	}
}

func TestFlowViewOK_MapWithCode(t *testing.T) {
	bad := map[string]any{"Message": "Organization profile not found", "Code": 1030}
	if flowViewOK(bad) {
		t.Fatal("带 Code 的 map 应视为失败")
	}
}

func TestFlowViewOK_MapWithMessageOnly(t *testing.T) {
	bad := map[string]any{"Message": "something failed"}
	if flowViewOK(bad) {
		t.Fatal("带 Message 的 map 应视为失败")
	}
}

func TestFlowViewOK_RealValue(t *testing.T) {
	good := map[string]any{"roles": []any{"VcIssuer"}, "credential_schemas": []any{"SeedKyc1"}}
	if !flowViewOK(good) {
		t.Fatal("正常数据应视为成功")
	}
}

func TestFlowViewOK_String(t *testing.T) {
	if !flowViewOK("Hdigxk4UP24o2icxfNyL6C") {
		t.Fatal("字符串返回值应视为成功")
	}
}

func TestFlowViewOK_EmptyMap(t *testing.T) {
	// 空 map 无 Code/Message,视为成功(可能是合法的空结构)
	if !flowViewOK(map[string]any{}) {
		t.Fatal("空 map 应视为成功")
	}
}
