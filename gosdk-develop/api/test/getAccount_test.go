package test

import (
	"bytes"
	"github.com/milon-labs/milon-go-sdk/api"
	"testing"

	"github.com/milon-labs/milon-go-sdk/crypto"
	"github.com/milon-labs/milon-go-sdk/postcard"
	"github.com/stretchr/testify/assert"
)

func newTestAccountView() api.AccountView {
	return api.AccountView{
		Address:   crypto.Address{Bytes: [20]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20}},
		Threshold: 2,
		Signers: []api.AccountSignerView{
			{Index: 0, Weight: 1, Identity: api.SignerIdentityView{Variant: api.SignerIdentitySecp256k1, Bytes: bytes.Repeat([]byte{7}, crypto.PublicKeySecp256k1Size)}},
			{Index: 1, Weight: 2, Identity: api.SignerIdentityView{Variant: api.SignerIdentityEd25519, Bytes: bytes.Repeat([]byte{7}, crypto.PublicKeyEd25519Size)}},
			{Index: 4, Weight: 3, Identity: api.SignerIdentityView{Variant: api.SignerIdentityBls12381, Bytes: bytes.Repeat([]byte{7}, crypto.PublicKeyBLS12381Size)}},
		},
	}
}

func decodeAccountView(data []byte, allowTrailing bool) (api.AccountView, error) {
	return postcard.DeserializePostcard(data, func(d *postcard.Deserializer) (api.AccountView, error) {
		var ac api.AccountView
		if err := ac.UnmarshalPostcard(d); err != nil {
			return ac, err
		}
		return ac, nil
	}, allowTrailing)
}

func TestAccountView_MarshalPostcard(t *testing.T) {
	t.Run("round trip with all fields populated", func(t *testing.T) {
		original := newTestAccountView()

		//demo1
		data, err := postcard.SerializePostcard(&original)
		assert.NoError(t, err)

		deserialized, err := decodeAccountView(data, false)
		assert.NoError(t, err)
		assert.Equal(t, original, deserialized)

		//demo2
		serializer := postcard.NewSerializer()
		err = original.MarshalPostcard(serializer)
		assert.NoError(t, err)
		assert.Equal(t, data, serializer.Bytes())

		deserialized, err = decodeAccountView(serializer.Bytes(), false)
		assert.NoError(t, err)
		assert.Equal(t, original.Address.Bytes, deserialized.Address.Bytes)
		assert.Equal(t, original.Threshold, deserialized.Threshold)
		assert.Equal(t, original.Signers, deserialized.Signers)
	})

	t.Run("round trip with empty signers", func(t *testing.T) {
		original := api.AccountView{
			Address:   crypto.Address{Bytes: [20]byte{0xAA, 0xBB, 0xCC}},
			Threshold: 1,
			Signers:   []api.AccountSignerView{},
		}

		data, err := postcard.SerializePostcard(&original)
		assert.NoError(t, err)

		deserialized, err := decodeAccountView(data, false)
		assert.NoError(t, err)
		assert.Equal(t, original.Address.Bytes, deserialized.Address.Bytes)
		assert.Equal(t, original.Threshold, deserialized.Threshold)
		assert.Empty(t, deserialized.Signers)
	})

	t.Run("round trip with threshold at max uint8", func(t *testing.T) {
		original := api.AccountView{
			Address:   crypto.Address{Bytes: [20]byte{0xFF, 0xFF, 0xFF}},
			Threshold: 255,
			Signers: []api.AccountSignerView{
				{Index: 63, Weight: 255, Identity: api.SignerIdentityView{Variant: api.SignerIdentityFnDsa512, Bytes: bytes.Repeat([]byte{7}, crypto.PublicKeyFnDsa512Size)}},
			},
		}

		data, err := postcard.SerializePostcard(&original)
		assert.NoError(t, err)

		deserialized, err := decodeAccountView(data, false)
		assert.NoError(t, err)
		assert.Equal(t, uint8(255), deserialized.Threshold)
		assert.Len(t, deserialized.Signers, 1)
		assert.Equal(t, original.Signers[0], deserialized.Signers[0])
	})

	t.Run("round trip with nil signers", func(t *testing.T) {
		original := api.AccountView{
			Address:   crypto.Address{Bytes: [20]byte{1, 2, 3}},
			Threshold: 1,
			Signers:   nil,
		}

		data, err := postcard.SerializePostcard(&original)
		assert.NoError(t, err)

		deserialized, err := decodeAccountView(data, false)
		assert.NoError(t, err)
		assert.Equal(t, original.Address.Bytes, deserialized.Address.Bytes)
		assert.Equal(t, original.Threshold, deserialized.Threshold)
		assert.Empty(t, deserialized.Signers)
	})

	t.Run("serialized data is deterministic", func(t *testing.T) {
		ac1 := newTestAccountView()
		ac2 := newTestAccountView()

		data1, err := postcard.SerializePostcard(&ac1)
		assert.NoError(t, err)

		data2, err := postcard.SerializePostcard(&ac2)
		assert.NoError(t, err)

		assert.Equal(t, data1, data2)
	})
}

// TestAccountView_MatchesChainWireFixture pins the layout to the Rust test
// account_response_preserves_identity_tags_and_signer_metadata in
// api/rpc/wire/src/payload.rs: address, threshold, signer count, then per
// signer index, weight, identity variant and the fixed-size identity payload.
func TestAccountView_MatchesChainWireFixture(t *testing.T) {
	lens := []int{
		crypto.PublicKeySecp256k1Size,
		crypto.PublicKeyEd25519Size,
		crypto.PublicKeyBLS12381Size,
		crypto.PublicKeyFnDsa512Size,
	}
	variants := []api.SignerIdentityType{
		api.SignerIdentitySecp256k1,
		api.SignerIdentityEd25519,
		api.SignerIdentityBls12381,
		api.SignerIdentityFnDsa512,
	}

	var fixture []byte
	fixture = append(fixture, bytes.Repeat([]byte{9}, crypto.AddressRawLen)...)
	fixture = append(fixture, 3, byte(len(lens))) // threshold, signer count

	view := api.AccountView{Threshold: 3}
	copy(view.Address.Bytes[:], bytes.Repeat([]byte{9}, crypto.AddressRawLen))

	for tag, n := range lens {
		index := uint8(2 * tag)
		weight := uint8(tag + 1)
		fixture = append(fixture, index, weight, byte(tag))
		fixture = append(fixture, bytes.Repeat([]byte{7}, n)...)
		view.Signers = append(view.Signers, api.AccountSignerView{
			Index:    index,
			Weight:   weight,
			Identity: api.SignerIdentityView{Variant: variants[tag], Bytes: bytes.Repeat([]byte{7}, n)},
		})
	}

	decoded, err := decodeAccountView(fixture, false)
	assert.NoError(t, err)
	assert.Equal(t, view, decoded)

	data, err := postcard.SerializePostcard(&view)
	assert.NoError(t, err)
	assert.Equal(t, fixture, data)
}

func TestSignerIdentityView_ToPublicKey(t *testing.T) {
	t.Run("ed25519 identity keeps the public key variant", func(t *testing.T) {
		id := api.SignerIdentityView{Variant: api.SignerIdentityEd25519, Bytes: bytes.Repeat([]byte{7}, crypto.PublicKeyEd25519Size)}

		pk, err := id.ToPublicKey()
		assert.NoError(t, err)
		assert.Equal(t, crypto.PublicKeyTypeEd25519, pk.Variant)
		assert.Equal(t, id.Bytes, pk.Bytes)
	})

	t.Run("unknown variant is rejected", func(t *testing.T) {
		id := api.SignerIdentityView{Variant: api.SignerIdentityType(9), Bytes: []byte{1}}
		_, err := id.ToPublicKey()
		assert.Error(t, err)
	})

	t.Run("payload length must match the variant", func(t *testing.T) {
		id := api.SignerIdentityView{Variant: api.SignerIdentitySecp256k1, Bytes: bytes.Repeat([]byte{7}, crypto.PublicKeyEd25519Size)}
		_, err := id.ToPublicKey()
		assert.Error(t, err)

		serializer := postcard.NewSerializer()
		assert.Error(t, id.MarshalPostcard(serializer))
	})
}

func TestAccountView_DeserializeErrors(t *testing.T) {
	t.Run("empty data", func(t *testing.T) {
		_, err := decodeAccountView([]byte{}, false)
		assert.Error(t, err)
	})

	t.Run("truncated data - only address bytes", func(t *testing.T) {
		data := make([]byte, crypto.AddressRawLen)
		_, err := decodeAccountView(data, false)
		assert.Error(t, err)
	})

	t.Run("truncated identity payload", func(t *testing.T) {
		original := newTestAccountView()
		data, err := postcard.SerializePostcard(&original)
		assert.NoError(t, err)

		_, err = decodeAccountView(data[:len(data)-10], false)
		assert.Error(t, err)
	})

	t.Run("unknown identity variant", func(t *testing.T) {
		// address + threshold + one signer whose variant tag is not declared
		data := bytes.Repeat([]byte{9}, crypto.AddressRawLen)
		data = append(data, 1, 1, 0, 0, 9)
		_, err := decodeAccountView(data, false)
		assert.ErrorContains(t, err, "unknown signer identity variant")
	})

	t.Run("trailing bytes not allowed", func(t *testing.T) {
		data, err := postcard.SerializePostcard(&api.AccountView{
			Address:   crypto.Address{Bytes: [20]byte{1, 2, 3}},
			Threshold: 1,
			Signers:   []api.AccountSignerView{},
		})
		assert.NoError(t, err)

		dataWithTrailing := append(data, 0xFF, 0xFF)

		_, err = decodeAccountView(dataWithTrailing, false)
		assert.Error(t, err)
	})

	t.Run("trailing bytes allowed", func(t *testing.T) {
		data, err := postcard.SerializePostcard(&api.AccountView{
			Address:   crypto.Address{Bytes: [20]byte{1, 2, 3}},
			Threshold: 1,
			Signers:   []api.AccountSignerView{},
		})
		assert.NoError(t, err)

		dataWithTrailing := append(data, 0xFF, 0xFF)

		_, err = decodeAccountView(dataWithTrailing, true)
		assert.NoError(t, err)
	})
}
