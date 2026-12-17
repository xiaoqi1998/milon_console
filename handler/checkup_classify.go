package handler

import (
	"encoding/json"
	"strings"
)

// ==================== 体检中心:抖动模式识别与差异分类 ====================
// scan 索引存在已知抖动(设计文档已记录):
//   - 列表接口 total>0 但 list 为空(tx_list 实测)
//   - validator 连续返回 7011/7021/7031
//   - token/batch_list 返回 2082
//   - rpc_token_metadata 有地址但 name/symbol 为空
//   - 大整数超过 2^53-1(JSON number 精度丢失风险)
// 这些模式命中时不应当作「真错」——分类为 flaky(warn),避免误报。

const (
	CheckupFlakyEmptyList     = "flaky.empty_list"
	CheckupFlakyBusiness7xxx  = "flaky.business_7xxx"
	CheckupFlakyBatch2082     = "flaky.batch_2082"
	CheckupFlakyEmptyMetadata = "flaky.empty_metadata"
	CheckupFlakyBigInt        = "flaky.big_int"
	CheckupFlakyTimeout       = "flaky.timeout"
	CheckupFlakyHTTP5xx       = "flaky.http_5xx"
)

// checkupBigIntSafeMax 2^53 - 1(JS Number 安全整数上限)。
const checkupBigIntSafeMax uint64 = 9007199254740991

// detectFlakyPattern 已知抖动模式识别。返回 "" 表示未命中。
//   - httpStatus==0 表示传输失败/超时 → flaky.timeout
//   - httpStatus>=500 → flaky.http_5xx
//   - code==2082 且路径含 batch_list → flaky.batch_2082
//   - code ∈ {7011,7021,7031} 且路径含 validator → flaky.business_7xxx
//   - code==0 且 total>0 而 list 为空 → flaky.empty_list
//   - code==0 且 token 元数据 name/symbol 全空 → flaky.empty_metadata
//   - code==0 且原始 JSON 含超 2^53-1 的整数字面量 → flaky.big_int
func detectFlakyPattern(path string, httpStatus int, code int, raw []byte) string {
	if httpStatus == 0 {
		return CheckupFlakyTimeout
	}
	if httpStatus >= 500 {
		return CheckupFlakyHTTP5xx
	}
	if code == 2082 && strings.Contains(path, "batch_list") {
		return CheckupFlakyBatch2082
	}
	if (code == 7011 || code == 7021 || code == 7031) && strings.Contains(path, "validator") {
		return CheckupFlakyBusiness7xxx
	}
	if code == 0 {
		if total, n, ok := checkupScanTotalAndList(raw); ok && total > 0 && n == 0 {
			return CheckupFlakyEmptyList
		}
		if strings.Contains(path, "/token") && !strings.Contains(path, "/sft/") && checkupHasEmptyTokenMetadata(raw) {
			return CheckupFlakyEmptyMetadata
		}
		if hasBigIntBeyond2p53(raw) {
			return CheckupFlakyBigInt
		}
	}
	return ""
}

// checkupScanTotalAndList 解析分页回包 {total, list}。
func checkupScanTotalAndList(raw []byte) (total int64, listLen int, ok bool) {
	var d struct {
		Total *int64            `json:"total"`
		List  []json.RawMessage `json:"list"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &d) != nil || d.Total == nil {
		return 0, 0, false
	}
	return *d.Total, len(d.List), true
}

// checkupHasEmptyTokenMetadata 递归查找 rpc_token_metadata 且 name/symbol 均空。
func checkupHasEmptyTokenMetadata(raw []byte) bool {
	if len(raw) == 0 {
		return false
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return false
	}
	var walk func(any) bool
	walk = func(x any) bool {
		switch t := x.(type) {
		case map[string]any:
			if md, ok := t["rpc_token_metadata"].(map[string]any); ok {
				name, _ := md["name"].(string)
				sym, _ := md["symbol"].(string)
				if strings.TrimSpace(name) == "" && strings.TrimSpace(sym) == "" {
					return true
				}
			}
			for _, c := range t {
				if walk(c) {
					return true
				}
			}
		case []any:
			for _, c := range t {
				if walk(c) {
					return true
				}
			}
		}
		return false
	}
	return walk(v)
}

// hasBigIntBeyond2p53 扫描 JSON 原文,检测引号外的整数字面量是否超过 2^53-1。
// 只看整数字面量(后面紧跟 . / e / E 的浮点不算)。
func hasBigIntBeyond2p53(raw []byte) bool {
	inStr, esc := false, false
	i := 0
	for i < len(raw) {
		c := raw[i]
		if inStr {
			if esc {
				esc = false
			} else if c == '\\' {
				esc = true
			} else if c == '"' {
				inStr = false
			}
			i++
			continue
		}
		if c == '"' {
			inStr = true
			i++
			continue
		}
		if c >= '0' && c <= '9' {
			j := i
			for j < len(raw) && raw[j] >= '0' && raw[j] <= '9' {
				j++
			}
			isFloat := false
			if j < len(raw) && (raw[j] == '.' || raw[j] == 'e' || raw[j] == 'E') {
				isFloat = true
			}
			if !isFloat {
				var v uint64
				overflow := false
				for k := i; k < j; k++ {
					d := uint64(raw[k] - '0')
					if v > (checkupBigIntSafeMax-d)/10 {
						overflow = true
						break
					}
					v = v*10 + d
				}
				if overflow || v > checkupBigIntSafeMax {
					return true
				}
			}
			i = j
			continue
		}
		i++
	}
	return false
}
