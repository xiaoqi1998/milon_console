package handler

import (
	"bytes"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/milon-labs/milon-go-sdk/gen"
	"github.com/milon-labs/milon-go-sdk/provider"
)

func compatAppProvider(t *testing.T, appName string) *provider.Provider {
	t.Helper()
	for _, idl := range gen.DefaultIDLs {
		if idl.Metadata.Name == appName {
			return provider.NewProvider(idl)
		}
	}
	t.Fatalf("IDL app %q 不在 gen.DefaultIDLs 中", appName)
	return nil
}

func TestCoerceArrayU8EncodesCredentialArgs(t *testing.T) {
	raw16 := []byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 255}
	hexLower := "0x" + hex.EncodeToString(raw16)
	hexUpperNoPrefix := strings.ToUpper(strings.TrimPrefix(hexLower, "0x"))

	idPD := compatAppProvider(t, "identity")
	tokPD := compatAppProvider(t, "token")

	t.Run("coerceValue 支持 hex 字符串/字节数组/数字数组并拒绝错误长度", func(t *testing.T) {
		cases := []struct {
			name string
			in   any
		}{
			{"0x前缀小写hex", hexLower},
			{"无前缀大写hex", hexUpperNoPrefix},
			{"[]byte", append([]byte(nil), raw16...)},
			{"[16]byte", [16]byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 255}},
			{"数字数组", []any{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 255.0}},
		}
		for _, tc := range cases {
			got, err := coerceValue(idPD, "array<u8;16>", tc.in)
			if err != nil {
				t.Fatalf("%s 转换失败: %v", tc.name, err)
			}
			b, ok := got.([]byte)
			if !ok || !bytes.Equal(b, raw16) {
				t.Fatalf("%s 期望 []byte(%x), 实际 %T(%v)", tc.name, raw16, got, got)
			}
		}

		if _, err := coerceValue(idPD, "array<u8;16>", "0x0001"); err == nil {
			t.Fatal("长度不足的 hex 字符串应报错")
		}
		if _, err := coerceValue(idPD, "array<u8;16>", "zz"+strings.Repeat("00", 15)); err == nil {
			t.Fatal("非法 hex 字符应报错")
		}
		if _, err := coerceValue(idPD, "array<u8;16>", []any{1, 2, 3}); err == nil {
			t.Fatal("元素个数不为 16 的数组应报错")
		}
	})

	t.Run("identity.HasValidCredential 用 hex 字符串编码", func(t *testing.T) {
		wire, err := encodeWithCoercion(idPD, "HasValidCredential", provider.Args{
			"subject": realMILTokenAddr, "credential_id": hexLower,
		})
		if err != nil {
			t.Fatalf("HasValidCredential 编码失败: %v", err)
		}
		if len(wire) < 16 || !bytes.Equal(wire[len(wire)-16:], raw16) {
			t.Fatalf("编码尾部 16 字节与 credential_id 不符: %x", wire)
		}
	})

	t.Run("token.AddComplianceRequirement 用 vec<hex> 编码", func(t *testing.T) {
		wire, err := encodeWithCoercion(tokPD, "AddComplianceRequirement", provider.Args{
			"token": realMILTokenAddr, "credential_ids": []string{hexLower, hexUpperNoPrefix},
		})
		if err != nil {
			t.Fatalf("AddComplianceRequirement 编码失败: %v", err)
		}
		if len(wire) < 32 || !bytes.Equal(wire[len(wire)-32:len(wire)-16], raw16) || !bytes.Equal(wire[len(wire)-16:], raw16) {
			t.Fatalf("credential_ids 尾部 32 字节编码不符: %x", wire)
		}
	})

	t.Run("token.RemoveComplianceRequirement 用解码后的 []any([]byte) 编码", func(t *testing.T) {
		// Compliance view 的 requirements 解码结果为 []any, 每个元素是 []byte(16)。
		wire, err := encodeWithCoercion(tokPD, "RemoveComplianceRequirement", provider.Args{
			"token": realMILTokenAddr, "credential_ids": []any{append([]byte(nil), raw16...)},
		})
		if err != nil {
			t.Fatalf("RemoveComplianceRequirement 编码失败: %v", err)
		}
		if len(wire) < 16 || !bytes.Equal(wire[len(wire)-16:], raw16) {
			t.Fatalf("RemoveComplianceRequirement 尾部字节不符: %x", wire)
		}
	})
}

func TestTokenCreateMetadataMapEncodesNewIDL(t *testing.T) {
	tokPD := compatAppProvider(t, "token")
	metadata := tokenCreateMetadataMap("Demo Token", "DMO", 6, "https://example.com/icon.svg", "https://example.com/meta.json")

	v, exists := metadata["max_supply"]
	if !exists {
		t.Fatal("Metadata map 必须显式携带新 IDL 字段 max_supply(未限量为 nil), 否则 SDK 报 missing struct field")
	}
	if v != nil {
		t.Fatalf("未显式设置 max_supply 时默认应为 nil(不限量), 实际 %v", v)
	}

	if _, err := encodeWithCoercion(tokPD, "Create", provider.Args{
		"token": realMILTokenAddr, "owner": realMILTokenAddr, "metadata": metadata,
	}); err != nil {
		t.Fatalf("token.Create 编码失败: %v", err)
	}

	raw16 := []byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 255}
	credHex := "0x" + hex.EncodeToString(raw16)
	wire, err := encodeWithCoercion(tokPD, "CreateWithCompliance", provider.Args{
		"token": realMILTokenAddr, "owner": realMILTokenAddr, "metadata": metadata, "credential_id": credHex,
	})
	if err != nil {
		t.Fatalf("token.CreateWithCompliance 编码失败: %v", err)
	}
	if len(wire) < 16 || !bytes.Equal(wire[len(wire)-16:], raw16) {
		t.Fatalf("CreateWithCompliance 尾部 credential_id 编码不符: %x", wire)
	}
}

func TestCredentialIDViewTextNormalizesSDKOutput(t *testing.T) {
	idPD := compatAppProvider(t, "identity")
	raw16 := []byte{255, 238, 221, 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
	wantHex := "0x" + hex.EncodeToString(raw16)

	// CredentialId view 在链上按 array<u8;16> 返回 16 个裸字节(无长度前缀)。
	v, err := idPD.DecodeViewData("CredentialId", tokenMetadataBatchBody(t, raw16))
	if err != nil {
		t.Fatalf("CredentialId 真实字节解码失败: %v", err)
	}
	if _, ok := v.([]byte); !ok {
		t.Fatalf("预期 SDK 将 array<u8;16> 解码为 []byte, 实际 %T", v)
	}
	if got := credentialIDViewText(v); got != wantHex {
		t.Fatalf("SDK 解码值归一 hex 不符: got=%q want=%q", got, wantHex)
	}

	var arr16 [16]byte
	copy(arr16[:], raw16)
	if got := credentialIDViewText(arr16); got != wantHex {
		t.Fatalf("[16]byte 归一不符: got=%q want=%q", got, wantHex)
	}
	if got := credentialIDViewText(wantHex); got != wantHex {
		t.Fatalf("字符串透传不符: got=%q want=%q", got, wantHex)
	}
	if got := credentialIDViewText([]byte{1, 2, 3}); got != "" {
		t.Fatalf("非 16 字节切片应返回空串, 实际 %q", got)
	}
	if got := credentialIDViewText(nil); got != "" {
		t.Fatalf("nil 应返回空串, 实际 %q", got)
	}
}
