package handler

// 批三辅助：IDL 元数据按需裁剪 + 批量视图逐条解码（2026-11-30）。
//
// 解决的问题（第三方评测「上下文经济性 4/10」）：
//   - idl_methods 带 method 时仍回整个 app 的 types/errors/constants，
//     单方法响应 8~18KB，而方法本身只占 2~5%；
//   - contract_read_multi 回未解码的 postcard hex，AI 无法直接使用，
//     "批量读省往返"的设计意图被废掉。
//
// 设计要点：
//   - 裁剪默认关闭全量以外的字段，但**不传 method 时保持全量**（向后兼容）；
//   - include= 显式点名要哪些辅助定义，避免"要么全给要么全不给"；
//   - 批量解码复用 BatchView 已切好的 BodyBatchViewItems（每项 Data 即单条
//     载荷），逐条走 DecodeViewValue（无 Vec<Result> 信封）——注意不能
//     用 DecodeViewData（那是单条 contract_read 的带信封路径）。

import (
	"strings"

	"github.com/milon-labs/milon-go-sdk/provider"
)

// filterInstructions 按方法名过滤（大小写宽容），未命中返回空切片。
func filterInstructions(ins []idlInstructionMeta, method string) []idlInstructionMeta {
	if method == "" {
		return ins
	}
	want := strings.ToLower(strings.TrimSpace(method))
	out := make([]idlInstructionMeta, 0, 1)
	for _, m := range ins {
		if strings.ToLower(m.Name) == want {
			out = append(out, m)
		}
	}
	return out
}

// applyIncludeFilter 按 include 清单裁剪辅助定义。
//
// include 为空（且调用方处于单方法模式）→ 三类全清，只留 instructions。
// include="types,errors" → 只保留点名的类别，其余清空。
// 类别名大小写不敏感，逗号/空格分隔都接受。
func applyIncludeFilter(meta *idlAppMeta, include string) {
	if meta == nil {
		return
	}
	keep := map[string]bool{}
	for _, part := range strings.FieldsFunc(include, func(r rune) bool {
		return r == ',' || r == ' ' || r == ';'
	}) {
		keep[strings.ToLower(strings.TrimSpace(part))] = true
	}
	if !keep["types"] {
		meta.Types = nil
	}
	if !keep["constants"] {
		meta.Constants = nil
	}
	if !keep["errors"] {
		meta.Errors = nil
	}
}

// multiDecodeSpec 描述一条待解码的批量视图项。
type multiDecodeSpec struct {
	MethodName string
	Data       []byte // BatchViewItem.Data（Ok 载荷，无信封）
	Failure    string // 非空表示该项本身失败，原样透出
}

// multiDecodedItem 是逐条解码结果。
type multiDecodedItem struct {
	Value   any    `json:"value,omitempty"`
	Failure string `json:"failure,omitempty"`
	Error   string `json:"error,omitempty"` // 解码失败原因（IDL 与链上版本漂移时出现）
}

// decodeBatchItemsByIDL 按每条指令自己的 IDL 方法逐条解码（批三）。
//
// 注意解码器选择：批量项是**无信封**的 Ok 载荷，必须用 DecodeViewValue；
// 单条 contract_read 用的是 DecodeViewData（带 Vec<Result> 信封），二者不可互换。
func decodeBatchItemsByIDL(pd *provider.Provider, specs []multiDecodeSpec) ([]multiDecodedItem, error) {
	out := make([]multiDecodedItem, 0, len(specs))
	for _, s := range specs {
		if s.Failure != "" {
			out = append(out, multiDecodedItem{Failure: s.Failure})
			continue
		}
		v, err := pd.DecodeViewValue(s.MethodName, s.Data)
		if err != nil {
			// 解码失败不整体失败：单项标错，其余照常（与单条 read 的降级策略一致）
			out = append(out, multiDecodedItem{Error: err.Error()})
			continue
		}
		out = append(out, multiDecodedItem{Value: v})
	}
	return out, nil
}
