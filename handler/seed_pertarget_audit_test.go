package handler

import "testing"

// ==================== 声明了 targets 的动作必须 perTarget ====================
// 回归:cmp.verify_config 声明 targets=[compliance] 但漏了 .perTarget(),
// 执行时 target 恒为空 → 计划里明明有 SCUSD 却报「合规代币 "" 不在计划中」。
//
// 规则:凡 Targets 非空且需要按目标逐个执行的动作,必须 PerTarget=true。

func TestSeedCatalog_TargetsImpliesPerTarget(t *testing.T) {
	// 这些动作是「整块执行」的,允许 targets 非空但非 perTarget
	bulkAllowed := map[string]bool{
		"acct.balance_tiers": true, // 整块补差,内部自行遍历
		"acct.consolidate":   true, // 整块归集,内部自行遍历用户
		"tx.batch_transfer":  true, // 一笔批量交易
	}
	for _, spec := range seedActionCatalog() {
		if len(spec.Targets) == 0 || spec.PerTarget || bulkAllowed[spec.ID] {
			continue
		}
		t.Errorf("%s 声明了 targets %v 但未 .perTarget():执行时 target 恒为空",
			spec.ID, spec.Targets)
	}
}

// TestSeedCatalog_VerifyConfigIsPerTarget 单列锁定本次修复。
func TestSeedCatalog_VerifyConfigIsPerTarget(t *testing.T) {
	for _, spec := range seedActionCatalog() {
		if spec.ID != "cmp.verify_config" {
			continue
		}
		if !spec.PerTarget {
			t.Fatal("cmp.verify_config 必须 perTarget(按代币逐个回读)")
		}
		return
	}
	t.Fatal("目录缺 cmp.verify_config")
}
