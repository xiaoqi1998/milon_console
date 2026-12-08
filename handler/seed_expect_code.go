package handler

// ==================== 预期失败断言:数字码 + 文案别名 ====================
// devNet 新版 SDK 的 simulate 错误常常只回 Message 文本(Code 字段是 Go 指针),
// seedCodesIn 提取不到数字码 → 断言型动作永远对不上,每次都落「延后」。
// 这里给已知码配文案别名,两者任一命中即算断言通过。

// seedExpectCodeAliases 链端码 → 报错文案里可识别的别名(大小写不敏感匹配)。
var seedExpectCodeAliases = map[int][]string{
	513:  {"insufficient balance"},
	1287: {"self transfer"},
}

// seedExpectCodeMatched 断言型动作的判定:数字码命中或文案别名命中。
func seedExpectCodeMatched(expect int, msg string) bool {
	if seedHasCode(msg, expect) {
		return true
	}
	for _, alias := range seedExpectCodeAliases[expect] {
		if containsFold(msg, alias) {
			return true
		}
	}
	return false
}
