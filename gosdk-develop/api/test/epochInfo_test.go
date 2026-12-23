package test

import (
	"bytes"
	"testing"

	"github.com/milon-labs/milon-go-sdk/api"
	"github.com/milon-labs/milon-go-sdk/crypto"
	"github.com/milon-labs/milon-go-sdk/postcard"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// decodeEpochInfoView decodes the get_epoch_info (35) response body, rejecting
// trailing bytes like the RPC response decoder does.
func decodeEpochInfoView(data []byte, allowTrailing bool) (api.EpochInfoView, error) {
	return postcard.DeserializePostcard(data, func(d *postcard.Deserializer) (api.EpochInfoView, error) {
		var v api.EpochInfoView
		if err := v.UnmarshalPostcard(d); err != nil {
			return v, err
		}
		return v, nil
	}, allowTrailing)
}

func newTestValidatorId(seed byte) api.ValidatorId {
	var id api.ValidatorId
	for i := range id {
		id[i] = seed + byte(i)
	}
	return id
}

func newTestEpochInfoView() api.EpochInfoView {
	var validatorSetHash [32]byte
	for i := range validatorSetHash {
		validatorSetHash[i] = byte(i + 1)
	}
	consensusAccount := crypto.Address{Bytes: [20]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20}}

	return api.EpochInfoView{
		Epoch:            3,
		StartBlock:       30,
		StartTimestampMs: 301000,
		MinDurationMs:    100000,
		BoundaryBlock:    40,
		ValidatorSetHash: validatorSetHash,
		Validators: []api.EpochValidatorView{
			{
				Validator:        newTestValidatorId(1),
				ConsensusAccount: consensusAccount,
				ConsensusPubkey:  []byte{1, 2, 3},
				BlsPubkey:        bytes.Repeat([]byte{0x02}, 48),
				Ed25519Pubkey:    bytes.Repeat([]byte{0x03}, 32),
			},
			{
				Validator:        newTestValidatorId(0x80),
				ConsensusAccount: crypto.Address{Bytes: [20]byte{21, 22, 23}},
				ConsensusPubkey:  []byte{4, 5},
				BlsPubkey:        []byte{6},
				Ed25519Pubkey:    []byte{7, 8, 9, 10},
			},
		},
	}
}

func TestEpochInfoView_RoundTrip(t *testing.T) {
	t.Run("round trip with all fields populated", func(t *testing.T) {
		original := newTestEpochInfoView()

		data, err := postcard.SerializePostcard(&original)
		require.NoError(t, err)

		deserialized, err := decodeEpochInfoView(data, false)
		require.NoError(t, err)
		assert.Equal(t, original, deserialized)

		serializer := postcard.NewSerializer()
		require.NoError(t, original.MarshalPostcard(serializer))
		assert.Equal(t, data, serializer.Bytes())
	})

	t.Run("round trip with empty validators", func(t *testing.T) {
		original := api.EpochInfoView{
			Epoch:            1,
			StartBlock:       10,
			StartTimestampMs: 1000,
			MinDurationMs:    100,
			BoundaryBlock:    20,
			Validators:       []api.EpochValidatorView{},
		}

		data, err := postcard.SerializePostcard(&original)
		require.NoError(t, err)

		deserialized, err := decodeEpochInfoView(data, false)
		require.NoError(t, err)
		assert.Equal(t, original.Epoch, deserialized.Epoch)
		assert.Equal(t, original.StartBlock, deserialized.StartBlock)
		assert.Equal(t, original.StartTimestampMs, deserialized.StartTimestampMs)
		assert.Equal(t, original.MinDurationMs, deserialized.MinDurationMs)
		assert.Equal(t, original.BoundaryBlock, deserialized.BoundaryBlock)
		assert.Equal(t, original.ValidatorSetHash, deserialized.ValidatorSetHash)
		assert.Empty(t, deserialized.Validators)
	})
}

// TestEpochInfoView_MatchesChainWireFixture pins the field order to Rust
// EpochInfoView / EpochValidatorView (api/rpc/wire/src/payload.rs): five u64
// clock fields, the fixed 32-byte validator_set_hash, then the validator count
// and per-member validator id, consensus account and length-prefixed public
// keys.
func TestEpochInfoView_MatchesChainWireFixture(t *testing.T) {
	validatorID := bytes.Repeat([]byte{0xAA}, 32)
	consensusAccount := bytes.Repeat([]byte{0xBB}, crypto.AddressRawLen)
	validatorSetHash := bytes.Repeat([]byte{0xCC}, 32)

	var fixture []byte
	fixture = append(fixture, 0x02, 0x0a, 0x78, 0x64, 0x14) // epoch, start_block, start_timestamp_ms, min_duration_ms, boundary_block
	fixture = append(fixture, validatorSetHash...)
	fixture = append(fixture, 0x01) // validators len
	fixture = append(fixture, validatorID...)
	fixture = append(fixture, consensusAccount...)
	fixture = append(fixture, 0x02, 0x01, 0x02)             // consensus_pubkey
	fixture = append(fixture, 0x03, 0x03, 0x04, 0x05)       // bls_pubkey
	fixture = append(fixture, 0x04, 0x06, 0x07, 0x08, 0x09) // ed25519_pubkey

	view := api.EpochInfoView{
		Epoch:            2,
		StartBlock:       10,
		StartTimestampMs: 120,
		MinDurationMs:    100,
		BoundaryBlock:    20,
		Validators: []api.EpochValidatorView{{
			ConsensusPubkey: []byte{0x01, 0x02},
			BlsPubkey:       []byte{0x03, 0x04, 0x05},
			Ed25519Pubkey:   []byte{0x06, 0x07, 0x08, 0x09},
		}},
	}
	copy(view.ValidatorSetHash[:], validatorSetHash)
	copy(view.Validators[0].Validator[:], validatorID)
	copy(view.Validators[0].ConsensusAccount.Bytes[:], consensusAccount)

	decoded, err := decodeEpochInfoView(fixture, false)
	require.NoError(t, err)
	assert.Equal(t, view, decoded)

	data, err := postcard.SerializePostcard(&view)
	require.NoError(t, err)
	assert.Equal(t, fixture, data)
}

func TestEpochInfoView_DeserializeErrors(t *testing.T) {
	t.Run("empty data", func(t *testing.T) {
		_, err := decodeEpochInfoView([]byte{}, false)
		assert.Error(t, err)
	})

	t.Run("truncated validator set hash", func(t *testing.T) {
		data := []byte{0x01, 0x02, 0x03, 0x04, 0x05}
		data = append(data, bytes.Repeat([]byte{0xAA}, 10)...)

		_, err := decodeEpochInfoView(data, false)
		assert.ErrorContains(t, err, "failed to deserialize ValidatorSetHash")
	})

	t.Run("truncated validator member", func(t *testing.T) {
		data := []byte{0x01, 0x02, 0x03, 0x04, 0x05}
		data = append(data, bytes.Repeat([]byte{0xAA}, 32)...)
		data = append(data, 0x01) // validators len
		data = append(data, bytes.Repeat([]byte{0xBB}, 10)...)

		_, err := decodeEpochInfoView(data, false)
		assert.ErrorContains(t, err, "failed to deserialize Validator")
	})

	t.Run("truncated public key", func(t *testing.T) {
		original := newTestEpochInfoView()
		data, err := postcard.SerializePostcard(&original)
		require.NoError(t, err)

		_, err = decodeEpochInfoView(data[:len(data)-1], false)
		assert.Error(t, err)
	})

	t.Run("trailing bytes not allowed", func(t *testing.T) {
		original := newTestEpochInfoView()
		data, err := postcard.SerializePostcard(&original)
		require.NoError(t, err)

		_, err = decodeEpochInfoView(append(data, 0xFF), false)
		assert.Error(t, err)
	})

	t.Run("trailing bytes allowed", func(t *testing.T) {
		original := newTestEpochInfoView()
		data, err := postcard.SerializePostcard(&original)
		require.NoError(t, err)

		decoded, err := decodeEpochInfoView(append(data, 0xFF), true)
		require.NoError(t, err)
		assert.Equal(t, original, decoded)
	})
}
