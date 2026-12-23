package handler

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/milon-labs/milon-go-sdk/gen"
	"github.com/milon-labs/milon-go-sdk/provider"
)

// 2026-12-23 实测 devNet(dev-node1~4 与 dev-api 一致) token.Metadata(M11on1111111111111111111111)
// 的 Ok 载荷原文,共 80 字节:
//
//	name="Milon", symbol="MIL", decimals=6, icon="https://scan.milonlabs.com/imgs/logo.svg",
//	uri="https://milon.dev/mil.json", max_supply=None(末尾 0x00)
const realTokenMetadataOkHex = "054d696c6f6e034d494c062868747470733a2f2f7363616e2e6d696c6f6e6c6162732e636f6d2f696d67732f6c6f676f2e7376671a68747470733a2f2f6d696c6f6e2e6465762f6d696c2e6a736f6e00"

const realMILTokenAddr = "M11on1111111111111111111111"

// tokenMetadataBatchBody 把单条 Ok 载荷包成 BatchView 的 Vec<Result<bytes>> 响应体。
func tokenMetadataBatchBody(t *testing.T, okPayload []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	buf.WriteByte(0x01) // vec 长度 = 1(LEB128)
	buf.WriteByte(0x00) // Result::Ok variant = 0
	var lenBuf [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(lenBuf[:], uint64(len(okPayload)))
	buf.Write(lenBuf[:n])
	buf.Write(okPayload)
	return buf.Bytes()
}

func testTokenIDLCopy(t *testing.T) provider.IDL {
	t.Helper()
	for _, idl := range gen.DefaultIDLs {
		if idl.Metadata.Name != "token" {
			continue
		}
		cp := idl
		cp.Types = make([]provider.IDLType, len(idl.Types))
		copy(cp.Types, idl.Types)
		for i := range cp.Types {
			cp.Types[i].Fields = append([]provider.StructField(nil), cp.Types[i].Fields...)
		}
		return cp
	}
	t.Fatal("token IDL 不在 gen.DefaultIDLs 中")
	return provider.IDL{}
}

func TestTokenMetadataRealChainPayloadDecodes(t *testing.T) {
	okRaw, err := hex.DecodeString(realTokenMetadataOkHex)
	if err != nil {
		t.Fatalf("hex decode: %v", err)
	}
	if len(okRaw) != 80 {
		t.Fatalf("实测 Ok 载荷长度应为 80 字节, 实际 %d", len(okRaw))
	}
	body := tokenMetadataBatchBody(t, okRaw)

	// 负面对照:把本地 IDL 退回 ff4eaf5 之前的 5 字段 Metadata(无 max_supply),
	// 必须精确复现线上报过的 "1 trailing bytes after decoding Ok value"。
	oldIDL := testTokenIDLCopy(t)
	removed := false
	for i := range oldIDL.Types {
		if oldIDL.Types[i].Name != "Metadata" {
			continue
		}
		fields := make([]provider.StructField, 0, len(oldIDL.Types[i].Fields))
		for _, f := range oldIDL.Types[i].Fields {
			if f.Name == "max_supply" {
				removed = true
				continue
			}
			fields = append(fields, f)
		}
		oldIDL.Types[i].Fields = fields
	}
	if !removed {
		t.Fatal("当前 token IDL 的 Metadata 应包含 max_supply 字段(ff4eaf5 起)")
	}
	oldPD := provider.NewProvider(oldIDL)
	if _, err := oldPD.DecodeViewData("Metadata", body); err == nil ||
		!strings.Contains(err.Error(), "1 trailing bytes after decoding Ok value") {
		t.Fatalf("5 字段旧 IDL 应报 1 trailing bytes, 实际 err=%v", err)
	}

	// 当前运行时 IDL 必须完整解码(含 max_supply=None)。
	pd := provider.NewProvider(testTokenIDLCopy(t))
	v, err := pd.DecodeViewData("Metadata", body)
	if err != nil {
		t.Fatalf("新版 IDL 解码实测 Metadata 失败: %v", err)
	}
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("Metadata 应解码为 map[string]any, 实际 %T", v)
	}
	if m["name"] != "Milon" || m["symbol"] != "MIL" || checkupScalarText(m["decimals"]) != "6" {
		t.Fatalf("核心字段不符: name=%v symbol=%v decimals=%v", m["name"], m["symbol"], m["decimals"])
	}
	if m["icon"] != "https://scan.milonlabs.com/imgs/logo.svg" || m["uri"] != "https://milon.dev/mil.json" {
		t.Fatalf("icon/uri 解码不符: icon=%v uri=%v", m["icon"], m["uri"])
	}
	if m["max_supply"] != nil {
		t.Fatalf("max_supply=None 应解码为 nil, 实际 %v", m["max_supply"])
	}

	// max_supply=Some(12345): 去掉末尾 None 标记(0x00), 改为 Some 标记(0x01)+varint(12345)。
	somePayload := append(append([]byte(nil), okRaw[:len(okRaw)-1]...), 0x01)
	var nBuf [binary.MaxVarintLen64]byte
	somePayload = append(somePayload, nBuf[:binary.PutUvarint(nBuf[:], 12345)]...)
	vs, err := pd.DecodeViewData("Metadata", tokenMetadataBatchBody(t, somePayload))
	if err != nil {
		t.Fatalf("max_supply=Some 解码失败: %v", err)
	}
	ms, ok := vs.(map[string]any)
	if !ok || checkupScalarText(ms["max_supply"]) != "12345" {
		t.Fatalf("max_supply=Some(12345) 解码不符: %v", vs)
	}
}

func TestReconcileTokensMetadataRealChainDecode(t *testing.T) {
	okRaw, err := hex.DecodeString(realTokenMetadataOkHex)
	if err != nil {
		t.Fatalf("hex decode: %v", err)
	}
	body := tokenMetadataBatchBody(t, okRaw)
	pd := provider.NewProvider(testTokenIDLCopy(t))
	shrinkCheckupReconcileDelay(t)

	run := func(t *testing.T, scanSymbol string) CheckupItem {
		newFakeCheckupScan(t, map[string]any{
			"/index/token_list": map[string]any{"list": []any{
				map[string]any{
					"token":            realMILTokenAddr,
					"rpc_token_supply": uint64(1000000),
					"rpc_token_metadata": map[string]any{
						"name": "Milon", "symbol": scanSymbol, "decimals": 6,
					},
				},
			}},
			"/index/token/" + realMILTokenAddr + "/holder_list": map[string]any{"list": []any{}},
		})
		reader := &fakeCheckupReader{viewFn: func(app, method string, args map[string]any) (any, error) {
			if app == "token" && method == "Metadata" {
				// 不预造 map, 直接走真实 SDK 解码链上返回字节。
				return pd.DecodeViewData("Metadata", body)
			}
			if app == "token" && method == "TotalSupply" {
				return uint64(1000000), nil
			}
			return nil, nil
		}}
		cc := &checkupCtx{Ctx: context.Background(), RunID: "test-metadata-regress", reader: reader}
		tg := checkupTargets{Tokens: []checkupTarget{{Kind: "token", Address: realMILTokenAddr}}}
		items := reconcileTokens(cc, tg)
		wantID := "L2.token." + realMILTokenAddr + ".metadata"
		for _, it := range items {
			if it.ID == wantID {
				return it
			}
		}
		t.Fatalf("未产出体检项 %s (共 %d 项)", wantID, len(items))
		return CheckupItem{}
	}

	t.Run("一致时通过且非取数失败", func(t *testing.T) {
		it := run(t, "MIL")
		if it.Status != CheckupStatusPass {
			t.Fatalf("期望 pass, 实际 status=%s category=%s conclusion=%s err=%v",
				it.Status, it.Category, it.Conclusion, it.Evidence["error"])
		}
	})

	t.Run("真实差异仍判 dirty 而非 api_error", func(t *testing.T) {
		it := run(t, "WRONG")
		if it.Status != CheckupStatusFail || it.Category != CheckupCatDirty {
			t.Fatalf("期望 fail/dirty, 实际 status=%s category=%s conclusion=%s",
				it.Status, it.Category, it.Conclusion)
		}
	})
}
