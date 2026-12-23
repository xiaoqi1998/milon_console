package test

import (
	"encoding/binary"
	"encoding/json"
	"github.com/milon-labs/milon-go-sdk/crypto"
	"github.com/milon-labs/milon-go-sdk/postcard"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAddressFromPublicKeyRoundTrip(t *testing.T) {
	testCases := []struct {
		name     string
		createPk func() *crypto.PublicKey
	}{
		{
			name: "Secp256k1",
			createPk: func() *crypto.PublicKey {
				pk, err := crypto.AsClassicalSecretKey(crypto.NewClassicalSecretKey()).Secp256k1Public()
				assert.NoError(t, err)
				return pk
			},
		},
		{
			name: "Ed25519",
			createPk: func() *crypto.PublicKey {
				return crypto.AsClassicalSecretKey(crypto.NewClassicalSecretKey()).Ed25519Public()
			},
		},
		{
			name: "BLS12381",
			createPk: func() *crypto.PublicKey {
				return crypto.AsClassicalSecretKey(crypto.NewClassicalSecretKey()).BLS12381Public()
			},
		},
		{
			name: "FnDsa512",
			createPk: func() *crypto.PublicKey {
				_, pk, err := crypto.NewFnDsa512SecretKey()
				assert.NoError(t, err)
				return pk
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			addr1, err := crypto.NewAddressFromPublicKey(tc.createPk())
			assert.NoError(t, err)
			assert.Equal(t, crypto.AddressRawLen, len(addr1.Bytes))

			addr2, err := crypto.NewAddressFromBytes(addr1.Bytes[:])
			assert.NoError(t, err)
			assert.Equal(t, addr1.ToBase58(), addr2.ToBase58())

			addr3, err := crypto.NewAddressFromRelaxed(addr1.ToHex())
			assert.NoError(t, err)
			assert.Equal(t, addr1.ToBase58(), addr3.ToBase58())

			addr4, err := crypto.NewAddressFromRelaxed("0x" + addr1.ToHex())
			assert.NoError(t, err)
			assert.Equal(t, addr1.ToBase58(), addr4.ToBase58())

			addr5, err := crypto.NewAddressFromRelaxed(addr1.ToBase58())
			assert.NoError(t, err)
			assert.Equal(t, addr1.ToBase58(), addr5.ToBase58())
		})
	}
}

func TestAddressJSONRoundTrip(t *testing.T) {
	pk := crypto.AsClassicalSecretKey(crypto.NewPureClassicalSecretKey()).Ed25519Public()
	addr, err := crypto.NewAddressFromPublicKey(pk)
	assert.NoError(t, err)

	jsonData, err := addr.MarshalJSON()
	assert.NoError(t, err)

	decoded := &crypto.Address{}
	err = decoded.UnmarshalJSON(jsonData)
	assert.NoError(t, err)
	assert.Equal(t, *addr, *decoded)

	decoded = &crypto.Address{}
	err = json.Unmarshal(jsonData, &decoded)
	assert.NoError(t, err)
	assert.Equal(t, *addr, *decoded)
}

func TestAddressPostcardRoundTrip(t *testing.T) {
	pk := crypto.AsClassicalSecretKey(crypto.NewPureClassicalSecretKey()).Ed25519Public()
	addr, err := crypto.NewAddressFromPublicKey(pk)
	assert.NoError(t, err)

	serializer := postcard.NewSerializer()
	err = addr.MarshalPostcard(serializer)
	assert.NoError(t, err)

	data := serializer.Bytes()
	assert.Equal(t, crypto.AddressRawLen, len(data))

	deserializer := postcard.NewDeserializer(data)
	decoded := &crypto.Address{}
	err = decoded.UnmarshalPostcard(deserializer)
	assert.NoError(t, err)
	assert.Equal(t, *addr, *decoded)

	err = deserializer.AssertEnd()
	assert.NoError(t, err)
}

func TestAddressFromBytesError(t *testing.T) {
	_, err := crypto.NewAddressFromBytes(make([]byte, crypto.AddressRawLen-1))
	assert.Error(t, err)

	_, err = crypto.NewAddressFromBytes(make([]byte, crypto.AddressRawLen+1))
	assert.Error(t, err)
}

func TestAddressFromRelaxedError(t *testing.T) {
	var nilAddr *crypto.Address
	_, err := crypto.NewAddressFromRelaxed(nilAddr)
	assert.Error(t, err)

	_, err = crypto.NewAddressFromRelaxed(12345)
	assert.Error(t, err)

	_, err = crypto.NewAddressFromRelaxed("0xzz")
	assert.Error(t, err)

	_, err = crypto.NewAddressFromRelaxed("!!invalid base58!!")
	assert.Error(t, err)
}

func TestAddressReservedSpaceWithoutValidSeedChecksum(t *testing.T) {
	address := crypto.NewAddressFromAppSeed(8, 1)
	address.Bytes[19] ^= 1

	_, ok := address.U64Seed()
	assert.False(t, ok)
	assert.True(t, address.IsAppReserved())
	assert.True(t, address.IsNativePDA())
	assert.False(t, address.IsContract())
	assert.False(t, address.IsCryptoAddress())
	appID, ok := address.AppID()
	assert.True(t, ok)
	assert.Equal(t, uint8(8), appID)
	kind, ok := address.PdaKind()
	assert.True(t, ok)
	assert.Equal(t, crypto.PdaKindU64, kind)

	restored, err := crypto.NewAddressFromBytes(address.Bytes[:])
	assert.NoError(t, err)
	assert.Equal(t, *address, *restored)

	fromRelaxed, err := crypto.NewAddressFromRelaxed(address.ToBase58())
	assert.NoError(t, err)
	assert.Equal(t, *address, *fromRelaxed)
}

func TestAddressSeedReservationChecksEntireChecksum(t *testing.T) {
	for appID := 0; appID < int(crypto.ContractAppID); appID++ {
		for _, seed := range []uint64{0, 1, math.MaxUint64} {
			address := crypto.NewAddressFromAppSeed(uint8(appID), seed)

			var seedBytes [8]byte
			binary.BigEndian.PutUint64(seedBytes[:], seed)
			hash := crypto.Hash32(crypto.SeedAddressDomainBytes, []byte{uint8(appID), byte(crypto.PdaKindU64)}, seedBytes[:])

			assert.Equal(t, [3]byte{0xFF, uint8(appID), byte(crypto.PdaKindU64)}, [3]byte(address.Bytes[:3]))
			assert.Equal(t, seedBytes[:], address.Bytes[3:11])
			assert.Equal(t, hash[:9], address.Bytes[11:])

			gotSeed, ok := address.U64Seed()
			assert.True(t, ok)
			assert.Equal(t, seed, gotSeed)
			gotAppID, ok := address.AppID()
			assert.True(t, ok)
			assert.Equal(t, uint8(appID), gotAppID)
			kind, ok := address.PdaKind()
			assert.True(t, ok)
			assert.Equal(t, crypto.PdaKindU64, kind)
			assert.True(t, address.IsAppReserved())
			assert.True(t, address.IsNativePDA())
			assert.False(t, address.IsContract())
			assert.False(t, address.IsCryptoAddress())

			for index := 3; index < crypto.AddressRawLen; index++ {
				corrupted := *address
				corrupted.Bytes[index] ^= 1

				_, ok := corrupted.U64Seed()
				assert.False(t, ok)
				assert.True(t, corrupted.IsAppReserved())
				assert.True(t, corrupted.IsNativePDA())
				gotAppID, ok := corrupted.AppID()
				assert.True(t, ok)
				assert.Equal(t, uint8(appID), gotAppID)
				kind, ok := corrupted.PdaKind()
				assert.True(t, ok)
				assert.Equal(t, crypto.PdaKindU64, kind)
			}
		}
	}

	var zero crypto.Address
	assert.False(t, zero.IsAppReserved())
	assert.False(t, zero.IsCryptoAddress())
}

func TestAddressPublicKeyRetry(t *testing.T) {
	testCases := []struct {
		name   string
		domain []byte
		build  func(seed []byte) *crypto.PublicKey
	}{
		{
			name:   "Ed25519",
			domain: crypto.PkAddressDomainBytes,
			build: func(seed []byte) *crypto.PublicKey {
				return &crypto.PublicKey{Variant: crypto.PublicKeyTypeEd25519, Bytes: seed}
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			seed := findReservedFirstCandidate(t, tc.domain)
			pk := tc.build(seed)

			address, err := crypto.NewAddressFromPublicKey(pk)
			assert.NoError(t, err)
			assert.False(t, address.IsAppReserved())

			again, err := crypto.NewAddressFromPublicKey(pk)
			assert.NoError(t, err)
			assert.Equal(t, *address, *again)

			var counterBytes [8]byte
			binary.BigEndian.PutUint64(counterBytes[:], 1)
			hash := crypto.Hash32(crypto.PkAddressRetryDomainBytes, tc.domain, seed, counterBytes[:])

			var expected [crypto.AddressRawLen]byte
			copy(expected[:], hash[:crypto.AddressRawLen])
			assert.Equal(t, crypto.Address{Bytes: expected}, *address)
		})
	}
}

func TestAddressFromPublicKeyMatchesSingleHashWhenUnreserved(t *testing.T) {
	var seed [32]byte
	for i := range seed {
		seed[i] = 7
	}
	pk := &crypto.PublicKey{Variant: crypto.PublicKeyTypeEd25519, Bytes: seed[:]}

	hash := crypto.Hash32(crypto.PkAddressDomainBytes, seed[:])
	var direct crypto.Address
	copy(direct.Bytes[:], hash[:crypto.AddressRawLen])

	if direct.IsAppReserved() {
		t.Skip("fixture hits the reserved space")
	}

	address, err := crypto.NewAddressFromPublicKey(pk)
	assert.NoError(t, err)
	assert.Equal(t, direct, *address)
}

func TestAddressAllPublicKeyTypesDeriveOnlyOrdinary(t *testing.T) {
	classical := crypto.AsClassicalSecretKey(crypto.NewClassicalSecretKey())
	secpPk, err := classical.Secp256k1Public()
	assert.NoError(t, err)

	_, fnDsaPk, err := crypto.NewFnDsa512SecretKey()
	assert.NoError(t, err)

	publicKeys := []*crypto.PublicKey{
		secpPk,
		classical.Ed25519Public(),
		classical.BLS12381Public(),
		fnDsaPk,
	}

	for _, pk := range publicKeys {
		address, err := crypto.NewAddressFromPublicKey(pk)
		assert.NoError(t, err)
		assert.False(t, address.IsAppReserved())

		again, err := crypto.NewAddressFromPublicKey(pk)
		assert.NoError(t, err)
		assert.Equal(t, *address, *again)
	}
}

func TestAddressFromAppSeedDeterministicAndScoped(t *testing.T) {
	a1 := crypto.NewAddressFromAppSeed(254, 1)
	a2 := crypto.NewAddressFromAppSeed(254, 1)
	a3 := crypto.NewAddressFromAppSeed(254, 2)
	a4 := crypto.NewAddressFromAppSeed(2, 1)

	assert.Equal(t, *a1, *a2)
	assert.NotEqual(t, *a1, *a3)
	assert.NotEqual(t, *a1, *a4)

	appID, ok := a1.AppID()
	assert.True(t, ok)
	assert.Equal(t, uint8(254), appID)
	seed, ok := a1.U64Seed()
	assert.True(t, ok)
	assert.Equal(t, uint64(1), seed)

	appID, ok = a4.AppID()
	assert.True(t, ok)
	assert.Equal(t, uint8(2), appID)
	seed, ok = a4.U64Seed()
	assert.True(t, ok)
	assert.Equal(t, uint64(1), seed)

	edAddress, err := crypto.NewAddressFromPublicKey(&crypto.PublicKey{Variant: crypto.PublicKeyTypeEd25519, Bytes: make([]byte, crypto.PublicKeyEd25519Size)})
	assert.NoError(t, err)
	_, ok = edAddress.U64Seed()
	assert.False(t, ok)
	_, ok = edAddress.AppID()
	assert.False(t, ok)
	assert.True(t, edAddress.IsCryptoAddress())
}

// TestAddressMip4PdaVectors pins the MIP-4 v4 derivation vectors from
// milon crates/crypto/src/address.rs::mip4_pda_vectors.
func TestAddressMip4PdaVectors(t *testing.T) {
	var bytes32 [32]byte
	for i := range bytes32 {
		bytes32[i] = byte(i + 1)
	}

	u64Address := crypto.NewAddressFromAppSeed(8, 0x0102030405060708)
	assert.Equal(t, "ff0800010203040506070866465c7282e011a1bc", u64Address.ToHex())

	bytes32Address := crypto.NewAddressFromAppSeed32(8, bytes32)
	assert.Equal(t, "ff0801441c53e889865f4d0c373d653160c04f8e", bytes32Address.ToHex())
}

func TestAddressFromAppSeed32IsScopedAndNotRecoverable(t *testing.T) {
	var seed [32]byte
	for i := range seed {
		seed[i] = 7
	}

	for app := 0; app < int(crypto.ContractAppID); app++ {
		address := crypto.NewAddressFromAppSeed32(uint8(app), seed)
		hash := crypto.Hash32(crypto.SeedAddressDomainBytes, []byte{uint8(app), byte(crypto.PdaKindBytes32)}, seed[:])

		assert.Equal(t, [3]byte{0xFF, uint8(app), byte(crypto.PdaKindBytes32)}, [3]byte(address.Bytes[:3]))
		assert.Equal(t, hash[:17], address.Bytes[3:])

		kind, ok := address.PdaKind()
		assert.True(t, ok)
		assert.Equal(t, crypto.PdaKindBytes32, kind)
		appID, ok := address.AppID()
		assert.True(t, ok)
		assert.Equal(t, uint8(app), appID)
		assert.True(t, address.IsAppReserved())
		assert.True(t, address.IsNativePDA())
		assert.False(t, address.IsContract())
		assert.False(t, address.IsCryptoAddress())
		_, ok = address.U64Seed()
		assert.False(t, ok)
	}
}

func TestAddressUnknownPdaKindsRemainReserved(t *testing.T) {
	for kind := 2; kind <= 255; kind++ {
		address := *crypto.NewAddressFromAppSeed(8, 42)
		address.Bytes[2] = byte(kind)

		assert.True(t, address.IsAppReserved())
		assert.True(t, address.IsNativePDA())
		appID, ok := address.AppID()
		assert.True(t, ok)
		assert.Equal(t, uint8(8), appID)
		_, ok = address.PdaKind()
		assert.False(t, ok)
		_, ok = address.U64Seed()
		assert.False(t, ok)
	}
}

func TestAddressContractIDCannotDerive(t *testing.T) {
	assert.PanicsWithValue(t, "reserved App ID", func() {
		crypto.NewAddressFromAppSeed(crypto.ContractAppID, 0)
	})
	assert.PanicsWithValue(t, "reserved App ID", func() {
		_ = crypto.NewAddressFromAppSeed32(crypto.ContractAppID, [32]byte{})
	})
}

func TestAddressContractNamespace(t *testing.T) {
	var contract crypto.Address
	for i := range contract.Bytes {
		contract.Bytes[i] = 0xFF
	}

	assert.True(t, contract.IsContract())
	assert.True(t, contract.IsAppReserved())
	assert.False(t, contract.IsNativePDA())
	assert.False(t, contract.IsCryptoAddress())
	_, ok := contract.AppID()
	assert.False(t, ok)
	_, ok = contract.PdaKind()
	assert.False(t, ok)
	_, ok = contract.U64Seed()
	assert.False(t, ok)
}

func TestAddressIsCryptoAddress(t *testing.T) {
	var zero crypto.Address
	assert.False(t, zero.IsCryptoAddress())

	var ordinary crypto.Address
	for i := range ordinary.Bytes {
		ordinary.Bytes[i] = 1
	}
	assert.True(t, ordinary.IsCryptoAddress())
	assert.False(t, ordinary.IsAppReserved())

	assert.False(t, crypto.NewAddressFromAppSeed(8, 1).IsCryptoAddress())
}

// findReservedFirstCandidate returns a 32-byte fixture whose first address
// candidate (single domain-separated hash) hits the reserved space.
func findReservedFirstCandidate(t *testing.T, domain []byte) []byte {
	t.Helper()

	for n := uint64(0); n < 100_000; n++ {
		var seed [32]byte
		binary.BigEndian.PutUint64(seed[:8], n)
		if crypto.Hash32(domain, seed[:])[0] == crypto.ContractAppID {
			return seed[:]
		}
	}

	t.Fatal("fixture contains a reserved first candidate")
	return nil
}
