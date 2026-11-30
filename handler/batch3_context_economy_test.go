package handler

// 2026-11-30 批三：上下文经济性（TDD 红）。
//
// 对应第三方评测的「上下文经济性 4/10」——最严重的工程短板。
//
// 实测痛点：
//   - idl_methods(token, BalanceOf) 响应 8290 字节，其中方法本身只占几百字节，
//     其余是 types/constants/errors（AI 查一个方法根本不需要整 app 的辅助定义）；
//   - contract_read_multi 返回未解码的 postcard hex（0x0200039af...），
//     AI 拿到手无法直接用——"批量读省往返"的设计意图被废掉。
//
// 本文件锁定：
//  1. idl_methods 带 method 时默认只回 instructions，types/errors/constants
//     按需用 include= 拉取；
//  2. contract_read_multi 支持 view=decoded 逐条解码，默认仍 raw（过渡期兼容）。

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/milon-labs/milon-go-sdk/provider"
)

// TestIDLMethodsSingleMethodIsLean：单方法查询默认不返回 types/errors/constants。
//
// 评测实测单方法查询 17978 字节、其中方法本身仅 425 字节（2.4%）。
// 裁剪后应显著变小。
func TestIDLMethodsSingleMethodIsLean(t *testing.T) {
	h, mc := newDeriveHandler(t)
	_ = h

	pd, ok := mc.GetAllPd()["token"]
	if !ok {
		t.Skip("token IDL 未加载")
	}

	lean := buildAppMeta("token", pd)
	// 模拟 AppMethods 的 method= 过滤 + 默认裁剪
	lean.Instructions = filterInstructions(lean.Instructions, "BalanceOf")
	applyIncludeFilter(&lean, "")

	leanBytes, err := json.Marshal(lean)
	if err != nil {
		t.Fatal(err)
	}
	if len(lean.Types) != 0 {
		t.Errorf("默认不应返回 types（%d 条）", len(lean.Types))
	}
	if len(lean.Errors) != 0 {
		t.Errorf("默认不应返回 errors（%d 条）", len(lean.Errors))
	}
	if len(lean.Constants) != 0 {
		t.Errorf("默认不应返回 constants（%d 条）", len(lean.Constants))
	}
	if len(lean.Instructions) != 1 {
		t.Fatalf("应只回 1 个方法, got %d", len(lean.Instructions))
	}
	// 目标：单方法响应应压到 2KB 以内（评测原始 18KB）
	if len(leanBytes) > 2048 {
		t.Errorf("单方法响应 %d 字节，超过 2048 目标（原始约 18KB）", len(leanBytes))
	}
	t.Logf("单方法裁剪后 %d 字节", len(leanBytes))
}

// TestIDLMethodsIncludeRestoresFull：include=types,errors 时按需带回。
func TestIDLMethodsIncludeRestoresFull(t *testing.T) {
	_, mc := newDeriveHandler(t)
	pd, ok := mc.GetAllPd()["token"]
	if !ok {
		t.Skip("token IDL 未加载")
	}

	meta := buildAppMeta("token", pd)
	meta.Instructions = filterInstructions(meta.Instructions, "BalanceOf")
	applyIncludeFilter(&meta, "types,errors")

	if len(meta.Types) == 0 {
		t.Error("include=types 应带回 types")
	}
	if len(meta.Errors) == 0 {
		t.Error("include=errors 应带回 errors")
	}
	if len(meta.Constants) != 0 {
		t.Error("未请求 constants 时不应带回")
	}
}

// TestIDLMethodsNoMethodKeepsFull：不传 method 时保持全量（现状不变）。
func TestIDLMethodsNoMethodKeepsFull(t *testing.T) {
	_, mc := newDeriveHandler(t)
	pd, ok := mc.GetAllPd()["token"]
	if !ok {
		t.Skip("token IDL 未加载")
	}
	meta := buildAppMeta("token", pd)
	// 不传 method → 不裁剪
	if len(meta.Types) == 0 || len(meta.Errors) == 0 {
		t.Error("不传 method 时应保持全量返回（向后兼容）")
	}
}

// TestReadMultiDecodedView：view=decoded 应逐条解码，与单条 contract_read 一致。
//
// 评测实测：contract_read 回 1000000（解码后），contract_read_multi 回
// 0x0200039af53c0003cbae1e（裸 postcard），同一语义两种形态。
func TestReadMultiDecodedView(t *testing.T) {
	// 构造两个 BatchViewItem：都是 Ok，Data 是 BalanceOf 的编码值
	pd := mustLoadTokenProvider(t)

	// BalanceOf 返回 u64；编码 1000000 的最小 postcard 表示
	data := encodeU64ForTest(1000000)

	decoded, err := decodeBatchItemsByIDL(pd, []multiDecodeSpec{
		{MethodName: "BalanceOf", Data: data},
		{MethodName: "BalanceOf", Data: data},
	})
	if err != nil {
		t.Fatalf("解码失败: %v", err)
	}
	if len(decoded) != 2 {
		t.Fatalf("应解码 2 项, got %d", len(decoded))
	}
	for i, v := range decoded {
		if v.Error != "" {
			t.Fatalf("第 %d 项解码报错: %s", i, v.Error)
		}
		if num, ok := v.Value.(uint64); !ok || num != 1000000 {
			t.Fatalf("第 %d 项应为 1000000, got %T %v", i, v.Value, v.Value)
		}
	}
}

// TestReadMultiDecodedFailureItem：BatchViewItem 带 Failure 时原样透出错误，不当作解码失败。
func TestReadMultiDecodedFailureItem(t *testing.T) {
	pd := mustLoadTokenProvider(t)
	decoded, err := decodeBatchItemsByIDL(pd, []multiDecodeSpec{
		{MethodName: "BalanceOf", Failure: "account not found"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(decoded) != 1 {
		t.Fatalf("got %d", len(decoded))
	}
	if !strings.Contains(decoded[0].Failure, "account not found") {
		t.Errorf("Failure 应原样透出, got %q", decoded[0].Failure)
	}
}

// mustLoadTokenProvider 取 token 的 Provider（测试用）。
func mustLoadTokenProvider(t *testing.T) *provider.Provider {
	t.Helper()
	_, mc := newDeriveHandler(t)
	pd, ok := mc.GetAllPd()["token"]
	if !ok {
		t.Skip("token IDL 未加载")
	}
	return pd
}

// encodeU64ForTest 把 uint64 编成 postcard 变长整数（1_000_000 = 0xC0 0x84 0x3D）。
func encodeU64ForTest(v uint64) []byte {
	var out []byte
	for {
		b := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			out = append(out, b|0x80)
			continue
		}
		out = append(out, b)
		return out
	}
}

// TestReadMultiDefaultIsDecoded：默认视图已翻转为 decoded（2026-11-30 定稿）。
//
// 过渡期（默认 raw）已结束：批量读返回裸 postcard hex 是评测认定的功能性缺陷
// （AI 拿到手用不了），故翻转为 decoded。显式 view=raw 仍保留，供需要原始
// 字节的调用方使用。
func TestReadMultiDefaultIsDecoded(t *testing.T) {
	h, _ := newDeriveHandler(t)
	_ = h

	cases := []struct {
		name  string
		query string // 原样传入 view 参数值（空串 = 未传）
		want  string
	}{
		{"不传 view", "", "decoded"},
		{"显式 decoded", "decoded", "decoded"},
		{"显式 raw", "raw", "raw"},
		{"非法值回落默认", "whatever", "decoded"},
		{"大小写宽容", "RAW", "raw"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := resolveReadMultiView(c.query); got != c.want {
				t.Errorf("resolveReadMultiView(%q) = %q, want %q", c.query, got, c.want)
			}
		})
	}
}
