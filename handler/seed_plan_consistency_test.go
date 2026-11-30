// handler/seed_plan_consistency_test.go
package handler

import "testing"

// ==================== 动作编排 ↔ 计划 一致性护栏 ====================
// 背景:旧实现里 SeedConfig(模板/config)与 actions 是两套并行入参,
// 靠 seedActionsFromConfig(正向转译)+ seedApplyPlanParams(反向回写)两个
// 搬运工来回同步。搬运工只覆盖 21 个字段中的一部分、其中 5 个只能置 true,
// 于是「预览数字」与「实际执行」脱钩。本文件用测试把这条缝焊死:
// 动作清单是唯一真相源,计划必须完全由它派生。

// TestSeedCatalogPlanCountParams 计划规模(账户数/多签组数/合规代币数/代币数/SFT 数)
// 必须能由动作参数表达——否则这些规模无处配置,只能靠隐藏的 config 旁路。
func TestSeedCatalogPlanCountParams(t *testing.T) {
	cases := []struct {
		id  string
		key string
		def int64
	}{
		{"acct.faucet", "count", 8},      // 账户总数
		{"ms.create", "count", 1},        // 多签组数
		{"tok.create", "count", 3},       // 普通代币数
		{"sft.create", "count", 2},       // SFT 集合数
		{"cmp.create_token", "count", 1}, // 合规代币数
	}
	idx := seedActionIndex()
	for _, c := range cases {
		spec, ok := idx[c.id]
		if !ok {
			t.Fatalf("动作 %s 不存在", c.id)
		}
		p, ok := seedActionParam(spec, c.key)
		if !ok {
			t.Errorf("%s 缺参数 %s(计划规模无处配置)", c.id, c.key)
			continue
		}
		if p.Scope != seedScopePlan {
			t.Errorf("%s.%s scope=%q,须为 plan(改它会改变计划)", c.id, c.key, p.Scope)
		}
		if n, conv := seedCoerceInt(p.Default); !conv || n != c.def {
			t.Errorf("%s.%s 默认值 %v,期望 %d", c.id, c.key, p.Default, c.def)
		}
	}
}
