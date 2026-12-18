package api

import (
	"fmt"
	"github.com/milon-labs/milon-go-sdk/postcard"
)

type ChainHead struct {
	ChainId        uint64
	BlockHeight    uint64
	BlockHash      TxHash
	TimestampMsecs uint64
	// GenesisHash is the hash of block zero, stable for the lifetime of the
	// chain instance (node wire: api/rpc/wire/src/envelope.rs::ChainHead).
	//
	// The node gained this trailing field in 2026-11. It is decoded when
	// present and left zero when absent, so the same struct works against
	// nodes of both generations.
	GenesisHash TxHash
}

func (ch *ChainHead) MarshalPostcard(serializer *postcard.Serializer) error {
	err := serializer.SerializeU64(ch.ChainId)
	if err != nil {
		return fmt.Errorf("failed to serialize ChainId: %w", err)
	}

	err = serializer.SerializeU64(ch.BlockHeight)
	if err != nil {
		return fmt.Errorf("failed to serialize BlockHeight: %w", err)
	}

	serializer.SerializeFixedBytes(ch.BlockHash[:])

	err = serializer.SerializeU64(ch.TimestampMsecs)
	if err != nil {
		return fmt.Errorf("failed to serialize TimestampMsecs: %w", err)
	}

	serializer.SerializeFixedBytes(ch.GenesisHash[:])

	return nil
}

func (ch *ChainHead) UnmarshalPostcard(deserializer *postcard.Deserializer) error {
	var err error

	ch.ChainId, err = deserializer.DeserializeU64()
	if err != nil {
		return fmt.Errorf("failed to deserialize ChainId: %w", err)
	}

	ch.BlockHeight, err = deserializer.DeserializeU64()
	if err != nil {
		return fmt.Errorf("failed to deserialize BlockHeight: %w", err)
	}

	blockHash, err := deserializer.DeserializeFixedBytes(TxHashLen)
	if err != nil {
		return fmt.Errorf("failed to deserialize BlockHash: %w", err)
	}
	copy(ch.BlockHash[:], blockHash)

	ch.TimestampMsecs, err = deserializer.DeserializeU64()
	if err != nil {
		return fmt.Errorf("failed to deserialize TimestampMsecs: %w", err)
	}

	// The genesis hash is optional: nodes that predate it stop here.
	//
	// The wire format has no version tag, so the only signal is the trailing
	// byte count. Consume the hash only when a full one is present; any other
	// trailing shape is left untouched so callers can keep the postcard
	// allowTrailing contract (lenient mode still succeeds, strict mode reports
	// "N trailing bytes").
	if deserializer.Remaining() >= TxHashLen {
		genesisHash, err := deserializer.DeserializeFixedBytes(TxHashLen)
		if err != nil {
			return fmt.Errorf("failed to deserialize GenesisHash: %w", err)
		}
		copy(ch.GenesisHash[:], genesisHash)
	}

	return nil
}
