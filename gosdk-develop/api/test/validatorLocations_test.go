package test

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/milon-labs/milon-go-sdk/api"
	"github.com/milon-labs/milon-go-sdk/crypto"
	"github.com/milon-labs/milon-go-sdk/postcard"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func decodeValidatorLocationView(data []byte, allowTrailing bool) (api.ValidatorLocationView, error) {
	return postcard.DeserializePostcard(data, func(d *postcard.Deserializer) (api.ValidatorLocationView, error) {
		var view api.ValidatorLocationView
		if err := view.UnmarshalPostcard(d); err != nil {
			return view, err
		}
		return view, nil
	}, allowTrailing)
}

func stringPtr(value string) *string {
	return &value
}

func float64Ptr(value float64) *float64 {
	return &value
}

func newTestValidatorLocationView() api.ValidatorLocationView {
	return api.ValidatorLocationView{
		AccountAddress: crypto.Address{Bytes: [20]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20}},
		Country:        stringPtr("US"),
		City:           stringPtr("San Francisco"),
		Latitude:       float64Ptr(37.7749),
		Longitude:      float64Ptr(-122.4194),
	}
}

func TestValidatorLocationView_RoundTrip(t *testing.T) {
	t.Run("round trip with all fields populated", func(t *testing.T) {
		original := newTestValidatorLocationView()

		data, err := postcard.SerializePostcard(&original)
		require.NoError(t, err)

		deserialized, err := decodeValidatorLocationView(data, false)
		require.NoError(t, err)
		assert.Equal(t, original, deserialized)
	})

	t.Run("round trip with all optional fields nil", func(t *testing.T) {
		original := api.ValidatorLocationView{
			AccountAddress: crypto.Address{Bytes: [20]byte{0xAA, 0xBB, 0xCC}},
		}

		data, err := postcard.SerializePostcard(&original)
		require.NoError(t, err)

		// address (20B) followed by four Option tags, all None (0x00).
		expected := make([]byte, 0, crypto.AddressRawLen+4)
		expected = append(expected, original.AccountAddress.Bytes[:]...)
		expected = append(expected, 0x00, 0x00, 0x00, 0x00)
		assert.Equal(t, expected, data)

		deserialized, err := decodeValidatorLocationView(data, false)
		require.NoError(t, err)
		assert.Equal(t, original.AccountAddress.Bytes, deserialized.AccountAddress.Bytes)
		assert.Nil(t, deserialized.Country)
		assert.Nil(t, deserialized.City)
		assert.Nil(t, deserialized.Latitude)
		assert.Nil(t, deserialized.Longitude)
	})

	t.Run("serialized data is deterministic", func(t *testing.T) {
		v1 := newTestValidatorLocationView()
		v2 := newTestValidatorLocationView()

		data1, err := postcard.SerializePostcard(&v1)
		require.NoError(t, err)
		data2, err := postcard.SerializePostcard(&v2)
		require.NoError(t, err)

		assert.Equal(t, data1, data2)
	})
}

// TestValidatorLocationView_MatchesChainWireFixture pins the layout to Rust's
// ValidatorLocationView in api/rpc/wire/src/payload.rs: account address,
// Option<String> country, Option<String> city, Option<f64> latitude,
// Option<f64> longitude. Options are one tag byte (0x00/0x01), strings are a
// u32 length prefix plus UTF-8, and f64 is 8-byte little-endian IEEE 754.
func TestValidatorLocationView_MatchesChainWireFixture(t *testing.T) {
	addressBytes := make([]byte, crypto.AddressRawLen)
	for i := range addressBytes {
		addressBytes[i] = byte(i + 1)
	}
	latitude := 37.7749
	latitudeBytes := make([]byte, 8)
	binary.LittleEndian.PutUint64(latitudeBytes, math.Float64bits(latitude))

	var fixture []byte
	fixture = append(fixture, addressBytes...) // account_address
	fixture = append(fixture, 0x01, 0x02, 'U', 'S')
	fixture = append(fixture, 0x00) // city: None
	fixture = append(fixture, 0x01)
	fixture = append(fixture, latitudeBytes...)
	fixture = append(fixture, 0x00) // longitude: None

	expected := api.ValidatorLocationView{
		AccountAddress: crypto.Address{Bytes: [20]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20}},
		Country:        stringPtr("US"),
		Latitude:       float64Ptr(latitude),
	}

	decoded, err := decodeValidatorLocationView(fixture, false)
	require.NoError(t, err)
	assert.Equal(t, expected, decoded)

	data, err := postcard.SerializePostcard(&expected)
	require.NoError(t, err)
	assert.Equal(t, fixture, data)
}

func TestValidatorLocationsSequence_RoundTrip(t *testing.T) {
	t.Run("populated list round trips", func(t *testing.T) {
		first := newTestValidatorLocationView()
		second := api.ValidatorLocationView{
			AccountAddress: crypto.Address{Bytes: [20]byte{9, 8, 7}},
			Country:        stringPtr("JP"),
			City:           stringPtr("Tokyo"),
			Latitude:       float64Ptr(35.6762),
			Longitude:      float64Ptr(139.6503),
		}
		original := []api.ValidatorLocationView{first, second}

		serializer := postcard.NewSerializer()
		require.NoError(t, postcard.SerializeSeq(serializer, original, func(s *postcard.Serializer, view api.ValidatorLocationView) error {
			return view.MarshalPostcard(s)
		}))

		d := postcard.NewDeserializer(serializer.Bytes())
		decoded, err := postcard.DeserializeSeq(d, func(d *postcard.Deserializer) (api.ValidatorLocationView, error) {
			var view api.ValidatorLocationView
			if err := view.UnmarshalPostcard(d); err != nil {
				return view, err
			}
			return view, nil
		})
		require.NoError(t, err)
		require.NoError(t, d.AssertEnd())
		assert.Equal(t, original, decoded)
	})

	t.Run("empty list is a single zero length prefix", func(t *testing.T) {
		serializer := postcard.NewSerializer()
		require.NoError(t, postcard.SerializeSeq(serializer, []api.ValidatorLocationView{}, func(s *postcard.Serializer, view api.ValidatorLocationView) error {
			return view.MarshalPostcard(s)
		}))
		assert.Equal(t, []byte{0x00}, serializer.Bytes())

		d := postcard.NewDeserializer(serializer.Bytes())
		decoded, err := postcard.DeserializeSeq(d, func(d *postcard.Deserializer) (api.ValidatorLocationView, error) {
			var view api.ValidatorLocationView
			if err := view.UnmarshalPostcard(d); err != nil {
				return view, err
			}
			return view, nil
		})
		require.NoError(t, err)
		require.NoError(t, d.AssertEnd())
		assert.Empty(t, decoded)
	})
}

func TestValidatorLocationView_DeserializeErrors(t *testing.T) {
	t.Run("empty data", func(t *testing.T) {
		_, err := decodeValidatorLocationView([]byte{}, false)
		assert.Error(t, err)
	})

	t.Run("truncated address", func(t *testing.T) {
		_, err := decodeValidatorLocationView(make([]byte, crypto.AddressRawLen-1), false)
		assert.ErrorContains(t, err, "failed to deserialize AccountAddress")
	})

	t.Run("truncated country string", func(t *testing.T) {
		data := make([]byte, crypto.AddressRawLen)
		data = append(data, 0x01, 0x05, 'U')
		_, err := decodeValidatorLocationView(data, false)
		assert.ErrorContains(t, err, "failed to deserialize Country")
	})

	t.Run("invalid option tag", func(t *testing.T) {
		data := make([]byte, crypto.AddressRawLen)
		data = append(data, 0x02)
		_, err := decodeValidatorLocationView(data, false)
		assert.ErrorContains(t, err, "failed to deserialize Country")
	})

	t.Run("truncated latitude f64", func(t *testing.T) {
		data := make([]byte, crypto.AddressRawLen)
		data = append(data, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00) // country, city None; latitude Some with 3 bytes
		_, err := decodeValidatorLocationView(data, false)
		assert.ErrorContains(t, err, "failed to deserialize Latitude")
	})

	t.Run("trailing bytes not allowed", func(t *testing.T) {
		original := newTestValidatorLocationView()
		data, err := postcard.SerializePostcard(&original)
		require.NoError(t, err)

		_, err = decodeValidatorLocationView(append(data, 0xFF), false)
		assert.Error(t, err)
	})

	t.Run("trailing bytes allowed", func(t *testing.T) {
		original := newTestValidatorLocationView()
		data, err := postcard.SerializePostcard(&original)
		require.NoError(t, err)

		decoded, err := decodeValidatorLocationView(append(data, 0xFF), true)
		require.NoError(t, err)
		assert.Equal(t, original, decoded)
	})
}
