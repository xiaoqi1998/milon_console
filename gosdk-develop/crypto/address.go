package crypto

import (
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/milon-labs/milon-go-sdk/postcard"
	"math"
	"strings"

	"github.com/btcsuite/btcutil/base58"
)

// AddressRawLen raw byte length of a address
const AddressRawLen = 20

// AddressHexLen hexadecimal literal length of a address
const AddressHexLen = AddressRawLen * 2

// ContractAppID is the second byte value reserved for the future third-party
// contract namespace (0xFF, 0xFF); the whole address space whose first byte is
// 0xFF is reserved for native app PDAs and contracts.
const ContractAppID uint8 = 0xFF

// pdaPrefix is the first byte shared by every native app PDA and contract address.
const pdaPrefix uint8 = 0xFF

// PdaKind is the native app PDA payload kind tag stored in address byte 2.
type PdaKind uint8

const (
	// PdaKindU64 is the recoverable u64 seed kind (0x00).
	PdaKindU64 PdaKind = 0
	// PdaKindBytes32 is the non-recoverable 32-byte seed kind (0x01).
	PdaKindBytes32 PdaKind = 1
)

// NewAddressFromPublicKey derives an ordinary account address from a public key
// and guarantees IsAppReserved() is false.
//
// The first candidate is the domain-separated Blake3 hash truncated to
// AddressRawLen bytes; when a candidate hits the reserved space it is re-hashed
// with PkAddressRetryDomainBytes, the original domain, the public key bytes and
// a big-endian u64 counter starting from 1. Retrying never changes the private
// key, mnemonic or public key.
func NewAddressFromPublicKey(pk *PublicKey) (*Address, error) {
	domain := PkAddressDomainBytes
	keyBytes := pk.Bytes

	address := firstAccountCandidate(func(counter uint64) *Address {
		var hash [32]byte
		if counter == 0 {
			hash = Hash32(domain, keyBytes)
		} else {
			var counterBytes [8]byte
			binary.BigEndian.PutUint64(counterBytes[:], counter)
			hash = Hash32(PkAddressRetryDomainBytes, domain, keyBytes, counterBytes[:])
		}

		var digest [AddressRawLen]byte
		copy(digest[:], hash[:AddressRawLen])
		return &Address{Bytes: digest}
	})

	return address, nil
}

// firstAccountCandidate returns the first candidate usable for an ordinary
// account and never returns a reserved address; it panics when the counter is
// exhausted.
func firstAccountCandidate(candidate func(counter uint64) *Address) *Address {
	for counter := uint64(0); ; counter++ {
		address := candidate(counter)
		if !address.IsAppReserved() {
			return address
		}
		if counter == math.MaxUint64 {
			panic("public key address retry counter exhausted")
		}
	}
}

// NewAddressFromBytes parses an address from a 20-byte slice
func NewAddressFromBytes(bytes []byte) (*Address, error) {
	if len(bytes) != AddressRawLen {
		return nil, fmt.Errorf("invalid address length: expected %d, got %d", AddressRawLen, len(bytes))
	}

	var digest [AddressRawLen]byte
	copy(digest[:], bytes)
	return &Address{Bytes: digest}, nil
}

// NewAddressFromAppSeed derives a native app PDA from (appID, seed uint64).
// It has no corresponding private key; authorization is granted by the owning
// app at runtime. Layout (MIP-4):
//
//	0xFF | appID | 0x00 | seed_be(8) | Hash32("milon.seed-address.v4", appID || 0x00, seed_be)[0..9]
//
// App ID 255 is reserved for contracts and panics, matching Address::from_app_seed.
func NewAddressFromAppSeed(appID uint8, seed uint64) *Address {
	if appID == ContractAppID {
		panic("reserved App ID")
	}
	var seedBytes [8]byte
	binary.BigEndian.PutUint64(seedBytes[:], seed)

	appKind := [2]byte{appID, byte(PdaKindU64)}
	hash := Hash32(SeedAddressDomainBytes, appKind[:], seedBytes[:])

	var digest [AddressRawLen]byte
	digest[0] = pdaPrefix
	digest[1] = appID
	digest[2] = byte(PdaKindU64)
	copy(digest[3:11], seedBytes[:])
	copy(digest[11:], hash[:9])
	return &Address{Bytes: digest}
}

// NewAddressFromAppSeed32 derives a native app PDA from (appID, seed [32]byte).
// The seed cannot be recovered from the address. Layout (MIP-4):
//
//	0xFF | appID | 0x01 | Hash32("milon.seed-address.v4", appID || 0x01, seed)[0..17]
//
// App ID 255 is reserved for contracts and panics.
func NewAddressFromAppSeed32(appID uint8, seed [32]byte) *Address {
	if appID == ContractAppID {
		panic("reserved App ID")
	}
	appKind := [2]byte{appID, byte(PdaKindBytes32)}
	hash := Hash32(SeedAddressDomainBytes, appKind[:], seed[:])

	var digest [AddressRawLen]byte
	digest[0] = pdaPrefix
	digest[1] = appID
	digest[2] = byte(PdaKindBytes32)
	copy(digest[3:], hash[:17])
	return &Address{Bytes: digest}
}

// NewAddressFromRelaxed parses an address from an *Address, an Address,
// a hex string (with or without 0x prefix), or a base58 string. Hex-shaped
// inputs try hex first and fall back to base58; other inputs try base58 first
// and fall back to hex.
func NewAddressFromRelaxed(addressRelaxed any) (*Address, error) {
	switch v := addressRelaxed.(type) {
	case *Address:
		if v == nil {
			return nil, fmt.Errorf("nil address")
		}
		return v, nil
	case Address:
		return &v, nil
	case string:
		str := strings.TrimSpace(v)

		hexBody := str
		if len(str) >= 2 && str[0] == '0' && (str[1] == 'x' || str[1] == 'X') {
			hexBody = str[2:]
		}

		tryHexFirst := len(hexBody) == AddressHexLen && isHexString(hexBody)
		if tryHexFirst {
			if addr, err := newAddressFromHex(str); err == nil {
				return addr, nil
			}
			return newAddressFromBase58(str)
		}

		if addr, err := newAddressFromBase58(str); err == nil {
			return addr, nil
		}
		return newAddressFromHex(str)
	default:
		return nil, fmt.Errorf("unsupported address input type %T", addressRelaxed)
	}
}

// isHexString reports whether s consists only of hexadecimal digits
func isHexString(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

func newAddressFromHex(s string) (*Address, error) {
	s = strings.TrimSpace(s)

	hexStr := s
	if len(s) >= 2 && s[0] == '0' && (s[1] == 'x' || s[1] == 'X') {
		hexStr = s[2:]
	}

	if len(hexStr) != AddressHexLen {
		return nil, fmt.Errorf("invalid hex length: expected %d, got %d", AddressHexLen, len(hexStr))
	}

	buf, err := hex.DecodeString(hexStr)
	if err != nil {
		return nil, fmt.Errorf("invalid hex string: %w", err)
	}

	return NewAddressFromBytes(buf)
}

func newAddressFromBase58(s string) (*Address, error) {
	buf := base58.Decode(s)

	if len(buf) != AddressRawLen {
		return nil, fmt.Errorf("invalid base58 decoded length: expected %d, got %d", AddressRawLen, len(buf))
	}

	return NewAddressFromBytes(buf)
}

type Address struct {
	Bytes [AddressRawLen]byte
}

func (a *Address) AsBytes() [AddressRawLen]byte {
	return a.Bytes
}

func (a *Address) ToHex() string {
	return hex.EncodeToString(a.Bytes[:])
}

func (a *Address) ToBase58() string {
	return base58.Encode(a.Bytes[:])
}

// IsAppReserved reports whether the address is in the reserved namespace: every
// address whose first byte is 0xFF (native app PDAs and the future contract
// namespace), whether or not its seed checksum is valid. Reserved addresses are
// forbidden for ordinary account registration, account authentication and
// external transaction authorization, but remain valid for address parsing,
// receiving and balance queries.
func (a Address) IsAppReserved() bool {
	return a.Bytes[0] == pdaPrefix
}

// IsCryptoAddress reports whether the address is nonzero and outside the
// reserved namespace. It does not check account registration, key ownership or
// instruction authorization; native PDAs return false even when acting as Signer.
func (a Address) IsCryptoAddress() bool {
	return a != Address{} && !a.IsAppReserved()
}

// AppID returns the native app ID (0..254) for native PDA addresses. Ordinary
// addresses and the contract namespace (0xFF, 0xFF) return false.
func (a Address) AppID() (uint8, bool) {
	if !a.IsAppReserved() || a.Bytes[1] == ContractAppID {
		return 0, false
	}
	return a.Bytes[1], true
}

// IsNativePDA reports whether the address is in the native app PDA namespace
// (0xFF || appID with appID 0..254). It is namespace-only and grants no authority.
func (a Address) IsNativePDA() bool {
	_, ok := a.AppID()
	return ok
}

// IsContract reports whether the address is in the reserved contract namespace
// (0xFF, 0xFF), irrespective of deployment.
func (a Address) IsContract() bool {
	return a.Bytes[0] == pdaPrefix && a.Bytes[1] == ContractAppID
}

// PdaKind reads the PDA kind tag without validating the payload.
func (a Address) PdaKind() (PdaKind, bool) {
	if _, ok := a.AppID(); !ok {
		return 0, false
	}
	switch PdaKind(a.Bytes[2]) {
	case PdaKindU64, PdaKindBytes32:
		return PdaKind(a.Bytes[2]), true
	default:
		return 0, false
	}
}

// U64Seed returns the u64 seed only when the address is a U64 PDA and the whole
// 9-byte checksum matches. Public-key addresses, Bytes32 PDAs and unknown kinds
// return false.
func (a Address) U64Seed() (uint64, bool) {
	kind, ok := a.PdaKind()
	if !ok || kind != PdaKindU64 {
		return 0, false
	}
	seed := binary.BigEndian.Uint64(a.Bytes[3:11])
	if a == *NewAddressFromAppSeed(a.Bytes[1], seed) {
		return seed, true
	}
	return 0, false
}

func (a *Address) MarshalJSON() ([]byte, error) {
	return json.Marshal(a.ToBase58())
}

func (a *Address) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}

	addr, err := NewAddressFromRelaxed(s)
	if err != nil {
		return fmt.Errorf("failed to parse address: %w", err)
	}

	*a = *addr
	return nil
}

// String implements the Stringer interface, returns base58 format
func (a Address) String() string {
	return a.ToBase58()
}

func (a *Address) MarshalPostcard(serializer *postcard.Serializer) error {
	serializer.SerializeFixedBytes(a.Bytes[:])
	return nil
}

func (a *Address) UnmarshalPostcard(deserializer *postcard.Deserializer) error {
	buf, err := deserializer.DeserializeFixedBytes(AddressRawLen)
	if err != nil {
		return fmt.Errorf("failed to deserialize address bytes: %w", err)
	}

	addr, err := NewAddressFromBytes(buf)
	if err != nil {
		return fmt.Errorf("failed to create address from bytes: %w", err)
	}

	*a = *addr
	return nil
}
