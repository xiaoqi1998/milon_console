package api

import (
	"fmt"
	"github.com/milon-labs/milon-go-sdk/crypto"
	"github.com/milon-labs/milon-go-sdk/postcard"
)

/*
	rust (api/rpc/wire/src/payload.rs)
		pub struct AccountView {
			address: Address,
			threshold: u8,
			signers: Vec<AccountSignerView>,
		}

		pub struct AccountSignerView {
			index: u8,
			weight: u8,
			identity: SignerIdentityView,
		}

		// Signer identity represented by a public key.
		// Variant order defines its Postcard tags.
		pub enum SignerIdentityView {
			Secp256k1(PublicKeyBytesSecp256k1), // [u8; 33]
			Ed25519(PublicKeyBytesEd25519),     // [u8; 32]
			Bls12381(PublicKeyBytesBls12381),   // [u8; 48]
			FnDsa512(PublicKeyBytesFnDsa512),   // [u8; 897]
		}
*/

// AccountView is the GetAccount response: the account threshold plus every
// signer slot with its index, weight and identity.
type AccountView struct {
	Address   crypto.Address
	Threshold uint8
	Signers   []AccountSignerView
}

// AccountSignerView is one signer slot of an account.
type AccountSignerView struct {
	Index    uint8
	Weight   uint8
	Identity SignerIdentityView
}

// SignerIdentityType numbers the SignerIdentityView variants. The number is the
// Postcard variant tag and follows the chain's declaration order.
type SignerIdentityType uint8

const (
	SignerIdentitySecp256k1 SignerIdentityType = iota
	SignerIdentityEd25519
	SignerIdentityBls12381
	SignerIdentityFnDsa512
)

// SignerIdentityView is a signer identity. Bytes holds the fixed-size payload
// of the active variant (a public key).
type SignerIdentityView struct {
	Variant SignerIdentityType
	Bytes   []byte
}

// String returns the variant name used by the chain IDL, so decoded signer
// lists print the identity type instead of a bare number.
func (variant SignerIdentityType) String() string {
	switch variant {
	case SignerIdentitySecp256k1:
		return "Secp256k1"
	case SignerIdentityEd25519:
		return "Ed25519"
	case SignerIdentityBls12381:
		return "Bls12381"
	case SignerIdentityFnDsa512:
		return "FnDsa512"
	default:
		return fmt.Sprintf("Unknown(%d)", uint8(variant))
	}
}

// signerIdentitySpec maps a variant to its crypto.PublicKey counterpart and to
// the wire byte length of its payload. The chain's SignerIdentityView and
// crypto.PublicKey share the same variant order and byte sizes.
func signerIdentitySpec(variant SignerIdentityType) (crypto.PublicKeyType, int, error) {
	switch variant {
	case SignerIdentitySecp256k1:
		return crypto.PublicKeyTypeSecp256k1, crypto.PublicKeySecp256k1Size, nil
	case SignerIdentityEd25519:
		return crypto.PublicKeyTypeEd25519, crypto.PublicKeyEd25519Size, nil
	case SignerIdentityBls12381:
		return crypto.PublicKeyTypeBLS12381, crypto.PublicKeyBLS12381Size, nil
	case SignerIdentityFnDsa512:
		return crypto.PublicKeyTypeFnDsa512, crypto.PublicKeyFnDsa512Size, nil
	default:
		return 0, 0, fmt.Errorf("unknown signer identity variant: %d", variant)
	}
}

// ToPublicKey converts the identity back into a crypto.PublicKey so callers can
// derive the signer address or compare it with a local key.
func (id *SignerIdentityView) ToPublicKey() (*crypto.PublicKey, error) {
	pkType, expectedLen, err := signerIdentitySpec(id.Variant)
	if err != nil {
		return nil, err
	}
	if len(id.Bytes) != expectedLen {
		return nil, fmt.Errorf("signer identity %d expects %d bytes, got %d", id.Variant, expectedLen, len(id.Bytes))
	}
	return &crypto.PublicKey{Variant: pkType, Bytes: append([]byte(nil), id.Bytes...)}, nil
}

func (ac *AccountView) MarshalPostcard(serializer *postcard.Serializer) error {
	if err := ac.Address.MarshalPostcard(serializer); err != nil {
		return fmt.Errorf("failed to serialize Address: %w", err)
	}

	if err := serializer.SerializeU8(ac.Threshold); err != nil {
		return fmt.Errorf("failed to serialize Threshold: %w", err)
	}

	if err := postcard.SerializeSeq(serializer, ac.Signers, func(s *postcard.Serializer, signer AccountSignerView) error {
		return signer.MarshalPostcard(s)
	}); err != nil {
		return fmt.Errorf("failed to serialize Signers: %w", err)
	}

	return nil
}

func (sg *AccountSignerView) MarshalPostcard(serializer *postcard.Serializer) error {
	if err := serializer.SerializeU8(sg.Index); err != nil {
		return fmt.Errorf("failed to serialize Index: %w", err)
	}

	if err := serializer.SerializeU8(sg.Weight); err != nil {
		return fmt.Errorf("failed to serialize Weight: %w", err)
	}

	if err := sg.Identity.MarshalPostcard(serializer); err != nil {
		return fmt.Errorf("failed to serialize Identity: %w", err)
	}

	return nil
}

// MarshalPostcard writes [variant(varint)] + [fixed-size payload]; the payload
// carries no length prefix, matching Rust's serde big-array encoding.
func (id *SignerIdentityView) MarshalPostcard(serializer *postcard.Serializer) error {
	_, expectedLen, err := signerIdentitySpec(id.Variant)
	if err != nil {
		return err
	}
	if len(id.Bytes) != expectedLen {
		return fmt.Errorf("failed to serialize signer identity: expects %d bytes, got %d", expectedLen, len(id.Bytes))
	}

	if err = serializer.SerializeEnumVariant(uint32(id.Variant)); err != nil {
		return fmt.Errorf("failed to serialize signer identity variant: %w", err)
	}
	serializer.SerializeFixedBytes(id.Bytes)

	return nil
}

func (ac *AccountView) UnmarshalPostcard(deserializer *postcard.Deserializer) error {
	if err := ac.Address.UnmarshalPostcard(deserializer); err != nil {
		return fmt.Errorf("failed to deserialize Address: %w", err)
	}

	threshold, err := deserializer.DeserializeU8()
	if err != nil {
		return fmt.Errorf("failed to deserialize Threshold: %w", err)
	}
	ac.Threshold = threshold

	signers, err := postcard.DeserializeSeq(deserializer, func(d *postcard.Deserializer) (AccountSignerView, error) {
		var signer AccountSignerView
		if err := signer.UnmarshalPostcard(d); err != nil {
			return signer, err
		}
		return signer, nil
	})
	if err != nil {
		return fmt.Errorf("failed to deserialize Signers: %w", err)
	}
	ac.Signers = signers

	return nil
}

func (sg *AccountSignerView) UnmarshalPostcard(deserializer *postcard.Deserializer) error {
	index, err := deserializer.DeserializeU8()
	if err != nil {
		return fmt.Errorf("failed to deserialize Index: %w", err)
	}
	sg.Index = index

	weight, err := deserializer.DeserializeU8()
	if err != nil {
		return fmt.Errorf("failed to deserialize Weight: %w", err)
	}
	sg.Weight = weight

	if err = sg.Identity.UnmarshalPostcard(deserializer); err != nil {
		return fmt.Errorf("failed to deserialize Identity: %w", err)
	}

	return nil
}

func (id *SignerIdentityView) UnmarshalPostcard(deserializer *postcard.Deserializer) error {
	variant, err := deserializer.DeserializeEnumVariant()
	if err != nil {
		return fmt.Errorf("failed to deserialize signer identity variant: %w", err)
	}

	_, expectedLen, err := signerIdentitySpec(SignerIdentityType(variant))
	if err != nil {
		return err
	}

	buf, err := deserializer.DeserializeFixedBytes(expectedLen)
	if err != nil {
		return fmt.Errorf("failed to deserialize signer identity bytes: %w", err)
	}

	id.Variant = SignerIdentityType(variant)
	id.Bytes = buf
	return nil
}
