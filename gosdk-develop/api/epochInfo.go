package api

import (
	"fmt"

	"github.com/milon-labs/milon-go-sdk/crypto"
	"github.com/milon-labs/milon-go-sdk/postcard"
)

/*
	rust (api/rpc/wire/src/payload.rs)
	pub struct EpochInfoView {
		pub epoch: u64,
		pub start_block: u64,
		pub start_timestamp_ms: u64,
		pub min_duration_ms: u64,
		pub boundary_block: u64,
		pub validator_set_hash: [u8; 32],
		/// Ordered by consensus validator index.
		pub validators: Vec<EpochValidatorView>,
	}

	pub struct EpochValidatorView {
		pub validator: milon_resource::ValidatorId,
		pub consensus_account: Address,
		pub consensus_pubkey: Vec<u8>,
		pub bls_pubkey: Vec<u8>,
		pub ed25519_pubkey: Vec<u8>,
	}
*/

// ValidatorId is the chain-allocated 32-byte validator registration identity
// (milon_resource::ValidatorId, serde transparent over [u8; 32]).
type ValidatorId [32]byte

// EpochInfoView is the response body of get_epoch_info (method 35): the
// committed epoch clock plus the validator set ordered by consensus validator
// index. The request body is Postcard Option<u64>: None queries the current
// committed epoch and Some(epoch) queries that committed epoch.
type EpochInfoView struct {
	Epoch            uint64
	StartBlock       uint64
	StartTimestampMs uint64
	MinDurationMs    uint64
	BoundaryBlock    uint64
	ValidatorSetHash [32]byte
	Validators       []EpochValidatorView
}

// EpochValidatorView is one member of an epoch validator set. The three public
// keys are raw byte strings whose lengths depend on the key algorithm.
type EpochValidatorView struct {
	Validator        ValidatorId
	ConsensusAccount crypto.Address
	ConsensusPubkey  []byte
	BlsPubkey        []byte
	Ed25519Pubkey    []byte
}

func (v *EpochInfoView) MarshalPostcard(s *postcard.Serializer) error {
	if err := s.SerializeU64(v.Epoch); err != nil {
		return fmt.Errorf("failed to serialize Epoch: %w", err)
	}

	if err := s.SerializeU64(v.StartBlock); err != nil {
		return fmt.Errorf("failed to serialize StartBlock: %w", err)
	}

	if err := s.SerializeU64(v.StartTimestampMs); err != nil {
		return fmt.Errorf("failed to serialize StartTimestampMs: %w", err)
	}

	if err := s.SerializeU64(v.MinDurationMs); err != nil {
		return fmt.Errorf("failed to serialize MinDurationMs: %w", err)
	}

	if err := s.SerializeU64(v.BoundaryBlock); err != nil {
		return fmt.Errorf("failed to serialize BoundaryBlock: %w", err)
	}

	s.SerializeFixedBytes(v.ValidatorSetHash[:])

	if err := postcard.SerializeSeq(s, v.Validators, func(se *postcard.Serializer, validator EpochValidatorView) error {
		return validator.MarshalPostcard(se)
	}); err != nil {
		return fmt.Errorf("failed to serialize Validators: %w", err)
	}

	return nil
}

func (v *EpochInfoView) UnmarshalPostcard(d *postcard.Deserializer) error {
	var err error

	v.Epoch, err = d.DeserializeU64()
	if err != nil {
		return fmt.Errorf("failed to deserialize Epoch: %w", err)
	}

	v.StartBlock, err = d.DeserializeU64()
	if err != nil {
		return fmt.Errorf("failed to deserialize StartBlock: %w", err)
	}

	v.StartTimestampMs, err = d.DeserializeU64()
	if err != nil {
		return fmt.Errorf("failed to deserialize StartTimestampMs: %w", err)
	}

	v.MinDurationMs, err = d.DeserializeU64()
	if err != nil {
		return fmt.Errorf("failed to deserialize MinDurationMs: %w", err)
	}

	v.BoundaryBlock, err = d.DeserializeU64()
	if err != nil {
		return fmt.Errorf("failed to deserialize BoundaryBlock: %w", err)
	}

	validatorSetHash, err := d.DeserializeFixedBytes(32)
	if err != nil {
		return fmt.Errorf("failed to deserialize ValidatorSetHash: %w", err)
	}
	copy(v.ValidatorSetHash[:], validatorSetHash)

	validators, err := postcard.DeserializeSeq(d, func(se *postcard.Deserializer) (EpochValidatorView, error) {
		var validator EpochValidatorView
		if err := validator.UnmarshalPostcard(se); err != nil {
			return validator, err
		}
		return validator, nil
	})
	if err != nil {
		return fmt.Errorf("failed to deserialize Validators: %w", err)
	}
	v.Validators = validators

	return nil
}

func (v *EpochValidatorView) MarshalPostcard(s *postcard.Serializer) error {
	s.SerializeFixedBytes(v.Validator[:])

	if err := v.ConsensusAccount.MarshalPostcard(s); err != nil {
		return fmt.Errorf("failed to serialize ConsensusAccount: %w", err)
	}

	if err := s.SerializeBytes(v.ConsensusPubkey); err != nil {
		return fmt.Errorf("failed to serialize ConsensusPubkey: %w", err)
	}

	if err := s.SerializeBytes(v.BlsPubkey); err != nil {
		return fmt.Errorf("failed to serialize BlsPubkey: %w", err)
	}

	if err := s.SerializeBytes(v.Ed25519Pubkey); err != nil {
		return fmt.Errorf("failed to serialize Ed25519Pubkey: %w", err)
	}

	return nil
}

func (v *EpochValidatorView) UnmarshalPostcard(d *postcard.Deserializer) error {
	validatorID, err := d.DeserializeFixedBytes(32)
	if err != nil {
		return fmt.Errorf("failed to deserialize Validator: %w", err)
	}
	copy(v.Validator[:], validatorID)

	if err := v.ConsensusAccount.UnmarshalPostcard(d); err != nil {
		return fmt.Errorf("failed to deserialize ConsensusAccount: %w", err)
	}

	v.ConsensusPubkey, err = d.DeserializeBytes()
	if err != nil {
		return fmt.Errorf("failed to deserialize ConsensusPubkey: %w", err)
	}

	v.BlsPubkey, err = d.DeserializeBytes()
	if err != nil {
		return fmt.Errorf("failed to deserialize BlsPubkey: %w", err)
	}

	v.Ed25519Pubkey, err = d.DeserializeBytes()
	if err != nil {
		return fmt.Errorf("failed to deserialize Ed25519Pubkey: %w", err)
	}

	return nil
}
