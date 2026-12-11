package provider

import (
	"testing"

	"github.com/milon-labs/milon-go-sdk/crypto"
	"github.com/stretchr/testify/assert"
)

// TestDecodeInstructionAddresses_KnownCases pins the two trickiest shapes with
// exact expected address counts/values so the broad set-equivalence test cannot
// pass vacuously (all-empty). vec<Address> exercises repeated leaves; a direct
// PublicKey exercises variant-byte read + NewAddressFromPublicKey derivation.
func TestDecodeInstructionAddresses_KnownCases(t *testing.T) {
	providers := loadProviders(t, "account")
	reg, err := NewIDLRegistry(providers)
	assert.NoError(t, err)
	pd := providers["account"]

	t.Run("vec<Address>", func(t *testing.T) {
		wire, err := buildSampleWire(pd, lookupInstr(t, pd, "AddSignersByAddress"))
		assert.NoError(t, err)
		decoded, err := reg.DecodeInstruction(wire)
		assert.NoError(t, err)

		addrs, name, err := reg.DecodeInstructionAddresses(wire)
		assert.NoError(t, err)
		assert.Equal(t, "AddSignersByAddress", name)
		// owner:Signer (1) + signers:vec<Address> (2 built elements) => 3 leaves
		owner := decoded["args"].(map[string]any)["owner"].(*crypto.Address)
		assert.Equal(t, []string{owner.ToBase58()}, addrs[:1], "first leaf is the owner signer")
		assert.Len(t, addrs, 3)
		assert.ElementsMatch(t, refAddressesFromDecoded(decoded, lookupInstrPtr(t, pd, "AddSignersByAddress")), addrs)
	})

	t.Run("PublicKey", func(t *testing.T) {
		wire, err := buildSampleWire(pd, lookupInstr(t, pd, "Create"))
		assert.NoError(t, err)
		decoded, err := reg.DecodeInstruction(wire)
		assert.NoError(t, err)

		addrs, name, err := reg.DecodeInstructionAddresses(wire)
		assert.NoError(t, err)
		assert.Equal(t, "Create", name)
		// owner_pk:PublicKey derives exactly one address
		assert.Len(t, addrs, 1)
		assert.NotEmpty(t, addrs[0])
		assert.ElementsMatch(t, refAddressesFromDecoded(decoded, lookupInstrPtr(t, pd, "Create")), addrs)
	})
}

func lookupInstr(t *testing.T, pd *Provider, name string) Instruction {
	t.Helper()
	instr, err := pd.GetInstructionByName(name)
	assert.NoError(t, err)
	return *instr
}

func lookupInstrPtr(t *testing.T, pd *Provider, name string) *Instruction {
	t.Helper()
	instr, err := pd.GetInstructionByName(name)
	assert.NoError(t, err)
	return instr
}
