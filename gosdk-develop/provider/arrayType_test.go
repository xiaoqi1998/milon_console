package provider

import (
	"bytes"
	"testing"

	"github.com/milon-labs/milon-go-sdk/postcard"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// account's SignerIdentity carries its Secp256k1/Bls12381/FnDsa512 payloads as
// Rust fixed-size arrays (array<u8;33> / array<u8;48> / array<u8;897>), which
// have no length prefix on the wire. These tests pin the parse helper, both
// directions of the generic codec and the byte cursor used by the read-only
// address scanner.

func TestParseArrayType(t *testing.T) {
	t.Run("recognized shapes", func(t *testing.T) {
		for _, tc := range []struct {
			in   string
			elem string
			size int
		}{
			{"array<u8;33>", "u8", 33},
			{"array<u8; 897 >", "u8", 897},
			{"array<Address;2>", "Address", 2},
			{"array<vec<u8>;4>", "vec<u8>", 4},
			{"array<u8;0>", "u8", 0},
		} {
			elem, size, ok, err := parseArrayType(tc.in)
			assert.NoError(t, err, tc.in)
			assert.True(t, ok, tc.in)
			assert.Equal(t, tc.elem, elem, tc.in)
			assert.Equal(t, tc.size, size, tc.in)
		}
	})

	t.Run("non-array types are not arrays", func(t *testing.T) {
		for _, in := range []string{"vec<u8>", "tuple<u8,u8>", "B256", "array<u8", ""} {
			_, _, ok, err := parseArrayType(in)
			assert.NoError(t, err, in)
			assert.False(t, ok, in)
		}
	})

	t.Run("malformed arrays are reported", func(t *testing.T) {
		for _, in := range []string{"array<u8>", "array<>", "array<u8;abc>", "array<u8;-1>", "array<u8;1,2>"} {
			_, _, ok, err := parseArrayType(in)
			assert.Error(t, err, in)
			assert.False(t, ok, in)
		}
	})
}

func TestSerializeValue_FixedArray(t *testing.T) {
	pd := NewProvider(IDL{Metadata: Metadata{AppID: 99, Name: "arraytmp"}})

	t.Run("u8 array is one blob with no length prefix", func(t *testing.T) {
		serializer := postcard.NewSerializer()
		require.NoError(t, pd.serializeValue(serializer, "array<u8;4>", []byte{1, 2, 3, 4}))
		assert.Equal(t, []byte{1, 2, 3, 4}, serializer.Bytes())
	})

	t.Run("non-u8 array writes each element", func(t *testing.T) {
		serializer := postcard.NewSerializer()
		require.NoError(t, pd.serializeValue(serializer, "array<u16;3>", []any{uint16(1), uint16(2), uint16(3)}))
		// u16 is varint, so three small values are three single bytes
		assert.Equal(t, []byte{1, 2, 3}, serializer.Bytes())
	})

	t.Run("element count must match the declaration", func(t *testing.T) {
		serializer := postcard.NewSerializer()
		assert.ErrorContains(t, pd.serializeValue(serializer, "array<u8;4>", []byte{1, 2, 3}), "expects exactly 4 bytes")

		serializer = postcard.NewSerializer()
		assert.ErrorContains(t, pd.serializeValue(serializer, "array<u16;3>", []any{uint16(1)}), "expects 3 elements")
	})

	t.Run("round trip through deserializeValue", func(t *testing.T) {
		for _, typeName := range []string{"array<u8;33>", "array<u8;48>", "array<u8;897>"} {
			size := arraySizeOf(t, typeName)
			payload := bytes.Repeat([]byte{0x5A}, size)

			serializer := postcard.NewSerializer()
			require.NoError(t, pd.serializeValue(serializer, typeName, payload), typeName)
			assert.Equal(t, payload, serializer.Bytes(), typeName)

			offset := 0
			decoded, err := pd.deserializeValue(typeName, serializer.Bytes(), &offset)
			require.NoError(t, err, typeName)
			assert.Equal(t, size, offset, typeName)
			// 33/48/897 have no Go fixed-array type, so a byte array decodes to []byte
			assert.Equal(t, payload, decoded, typeName)
		}
	})
}

func TestDeserializeValue_SignerIdentity(t *testing.T) {
	pd := loadProviders(t, "account")["account"]

	t.Run("secp256k1 payload decodes as array<u8;33>", func(t *testing.T) {
		body := append([]byte{0x00}, bytes.Repeat([]byte{7}, 33)...)
		value, offset := decodeIdentity(t, pd, body)
		assert.Equal(t, len(body), offset)

		record := value.(map[string]any)
		assert.Equal(t, "Secp256k1", record["variant"])
		assert.Equal(t, []any{bytes.Repeat([]byte{7}, 33)}, record["fields"])
	})

	t.Run("ed25519 payload keeps the B256 shape", func(t *testing.T) {
		body := append([]byte{0x01}, bytes.Repeat([]byte{7}, 32)...)
		value, offset := decodeIdentity(t, pd, body)
		assert.Equal(t, len(body), offset)

		record := value.(map[string]any)
		assert.Equal(t, "Ed25519", record["variant"])
		assert.Equal(t, bytes.Repeat([]byte{7}, 32), fixed32(record["fields"].([]any)[0]))
	})

	t.Run("fn-dsa-512 payload decodes as array<u8;897>", func(t *testing.T) {
		body := append([]byte{0x03}, bytes.Repeat([]byte{7}, 897)...)
		value, offset := decodeIdentity(t, pd, body)
		assert.Equal(t, len(body), offset)

		record := value.(map[string]any)
		assert.Equal(t, "FnDsa512", record["variant"])
		assert.Equal(t, bytes.Repeat([]byte{7}, 897), record["fields"].([]any)[0])
	})

	t.Run("truncated array is rejected", func(t *testing.T) {
		_, err := pd.DecodeDataByIDLTypeName("SignerIdentity", append([]byte{0x00}, bytes.Repeat([]byte{7}, 32)...))
		assert.ErrorContains(t, err, "insufficient data for array<u8;33>")
	})
}

// TestConsumeType_MatchesDeserializeValue_Array asserts the read-only address
// scanner advances over SignerIdentity exactly like deserializeValue, on every
// variant and on every truncation of the longest payload.
func TestConsumeType_MatchesDeserializeValue_Array(t *testing.T) {
	pd := loadProviders(t, "account")["account"]
	reg, err := NewIDLRegistry(map[string]*Provider{"account": pd})
	require.NoError(t, err)

	fixtures := map[string][]byte{
		"secp256k1":  append([]byte{0x00}, bytes.Repeat([]byte{7}, 33)...),
		"ed25519":    append([]byte{0x01}, bytes.Repeat([]byte{7}, 32)...),
		"bls12381":   append([]byte{0x02}, bytes.Repeat([]byte{7}, 48)...),
		"fn-dsa-512": append([]byte{0x03}, bytes.Repeat([]byte{7}, 897)...),
	}

	for name, body := range fixtures {
		for cut := 0; cut <= len(body); cut++ {
			part := body[:cut]

			valueOffset := 0
			_, valueErr := pd.deserializeValue("SignerIdentity", part, &valueOffset)

			consumeOffset := 0
			consumeErr := consumeType(pd, "SignerIdentity", part, &consumeOffset)

			assert.Equal(t, valueErr == nil, consumeErr == nil, "%s cut=%d", name, cut)
			if valueErr == nil && consumeErr == nil {
				assert.Equal(t, valueOffset, consumeOffset, "%s cut=%d", name, cut)
			}
		}
	}

	// The full vec<SignerIdentity> return of ResolveSigners must decode through
	// the public view path with no trailing bytes.
	vec := []byte{byte(len(fixtures))}
	for _, name := range []string{"secp256k1", "ed25519", "bls12381", "fn-dsa-512"} {
		vec = append(vec, fixtures[name]...)
	}
	values, err := reg.DecodeViewValue("account::ResolveSigners", vec)
	require.NoError(t, err)
	require.Len(t, values.([]any), len(fixtures))
}

// TestDecodeViewValue_ListSigners decodes the AccountSigners shape the SDK's
// Client.ListAccountSigners relies on:
// struct { account: Account, signers: vec<SignerInfo> }.
func TestDecodeViewValue_ListSigners(t *testing.T) {
	pd := loadProviders(t, "account")["account"]

	body := []byte{1, 1, 1, 7} // Account: bitmap, weight, threshold, last_modified_block
	body = append(body, 2)     // two signers
	body = append(body, 0)     // Secp256k1
	body = append(body, bytes.Repeat([]byte{7}, 33)...)
	body = append(body, 0, 1) // index, weight
	body = append(body, 2)    // Bls12381
	body = append(body, bytes.Repeat([]byte{8}, 48)...)
	body = append(body, 1, 1)

	value, err := pd.DecodeViewValue("ListSigners", body)
	require.NoError(t, err)

	out := value.(map[string]any)

	accountMap := out["account"].(map[string]any)
	assert.Equal(t, uint64(1), accountMap["bitmap"])

	signers := out["signers"].([]any)
	require.Len(t, signers, 2)

	first := signers[0].(map[string]any)
	assert.Equal(t, "Secp256k1", first["identity"].(map[string]any)["variant"])
	assert.Equal(t, bytes.Repeat([]byte{7}, 33), first["identity"].(map[string]any)["fields"].([]any)[0])
	assert.Equal(t, uint8(0), first["index"])
	assert.Equal(t, uint8(1), first["weight"])

	second := signers[1].(map[string]any)
	assert.Equal(t, "Bls12381", second["identity"].(map[string]any)["variant"])
	assert.Equal(t, bytes.Repeat([]byte{8}, 48), second["identity"].(map[string]any)["fields"].([]any)[0])
	assert.Equal(t, uint8(1), second["index"])
	assert.Equal(t, uint8(1), second["weight"])
}

// TestDecodeResourceDataByTag_AccountSigner decodes the persisted _AccountSigner
// struct, whose only non-trivial field is a SignerIdentity array payload.
func TestDecodeResourceDataByTag_AccountSigner(t *testing.T) {
	pd := loadProviders(t, "account")["account"]
	reg, err := NewIDLRegistry(map[string]*Provider{"account": pd})
	require.NoError(t, err)

	// AccountSigner: identity (variant 0 + 33 bytes) then weight (u8)
	body := append([]byte{0x00}, bytes.Repeat([]byte{7}, 33)...)
	body = append(body, 9)

	decoded, err := reg.DecodeResourceDataByTag(typeTagOf(t, pd, "AccountSigner"), body)
	require.NoError(t, err)
	assert.Equal(t, "AccountSigner", decoded["resource_type"])

	record := decoded["data"].(map[string]any)
	assert.Equal(t, uint8(9), record["weight"])
	assert.Equal(t, "Secp256k1", record["identity"].(map[string]any)["variant"])
}

// fixed32 copies a decoded B256 ([32]byte) into a slice so it can be compared
// with assert.Equal against []byte; an array value is not sliceable in place.
func fixed32(value any) []byte {
	buf, ok := value.([32]byte)
	if !ok {
		return nil
	}
	return buf[:]
}

// decodeIdentity runs the bare-value decode of one SignerIdentity and returns
// the value plus the consumed offset.
func decodeIdentity(t *testing.T, pd *Provider, body []byte) (any, int) {
	t.Helper()
	offset := 0
	value, err := pd.deserializeValue("SignerIdentity", body, &offset)
	require.NoError(t, err)
	return value, offset
}

// arraySizeOf reads the element count out of an array<T;N> type string.
func arraySizeOf(t *testing.T, typeName string) int {
	t.Helper()
	_, size, ok, err := parseArrayType(typeName)
	require.NoError(t, err)
	require.True(t, ok)
	return size
}
