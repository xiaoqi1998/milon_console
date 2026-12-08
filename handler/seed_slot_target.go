package handler

import (
	"fmt"
	"strconv"
	"strings"
)

// ==================== 槽位目标键:集合|场景[#序号] ====================
// 回归(P12):目标键原先只有「集合|场景」,同场景第 2 个槽与第 1 个同键,
// 执行器的目标去重把它吞掉 → 目录声明 slotsPerSft ≤20,实际每集合最多 5 槽。
// 序号 1 不带 #,旧状态键与旧目标键因此不用迁移。

// seedSlotTarget 槽位目标键:Index ≤ 1 → "set01|transferable",否则 "set01|transferable#2"。
func seedSlotTarget(sftKey string, sc SeedScenario) string {
	if sc.Index <= 1 {
		return sftKey + "|" + sc.Key
	}
	return fmt.Sprintf("%s|%s#%d", sftKey, sc.Key, sc.Index)
}

// seedParseSlotScene 解析场景段:无 # → (scene, 1);#n(n≥1) → (key, n);非法 → (scene, 0)。
func seedParseSlotScene(scene string) (string, int) {
	i := strings.LastIndex(scene, "#")
	if i < 0 {
		return scene, 1
	}
	key := scene[:i]
	n, err := strconv.Atoi(scene[i+1:])
	if err != nil || n < 1 || key == "" {
		return scene, 0
	}
	return key, n
}

// seedScenarioMatches 场景是否匹配 (key, index)。index ≤ 1 视为「第一个」(旧数据 Index=0 同理)。
func seedScenarioMatches(sc SeedScenario, key string, index int) bool {
	if sc.Key != key {
		return false
	}
	if index <= 1 {
		return sc.Index <= 1
	}
	return sc.Index == index
}

// seedScenarioHasPostOp 场景的计划后置里是否含指定操作(后置归位用)。
func seedScenarioHasPostOp(sc SeedScenario, op string) bool {
	for _, p := range sc.PostOps {
		if p.Op == op {
			return true
		}
	}
	return false
}

// seedSftPostOpOf 动作 id → 计划里的 postOp 名(后置归位用)。
var seedSftPostOpOf = map[string]string{
	"sft.post_burn":            "burn",
	"sft.post_transfer":        "transfer",
	"sft.post_reject_transfer": "reject_transfer",
	"sft.post_freeze":          "freeze",
	"sft.post_merge":           "merge",
}
