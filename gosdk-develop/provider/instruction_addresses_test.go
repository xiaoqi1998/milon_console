package provider

import (
	"fmt"
	"math/big"
	"sort"
	"strings"
	"testing"

	"github.com/milon-labs/milon-go-sdk/crypto"
	"github.com/stretchr/testify/assert"
)

// real IDLs the scanner loads; exercised so the equivalence check runs against
// production type shapes rather than only synthetic ones.
var addrTestIDLs = []string{"account", "token", "identity", "sftoken", "staking", "system", "dex", "funds", "commission", "lucky_box", "social"}

// TestDecodeInstructionAddresses_SetEquivalence builds a valid wire for every
// entry instruction across the real IDLs and asserts the read-only fast path
// yields the same participant addresses as the old
// DecodeInstruction + collectAddresses reference (the exact logic scan-api used
// to run). A byte cursor that drifts from deserializeValue shows up here as an
// error-agreement or trailing-bytes mismatch, which would have panicked the
// whole block in production.
func TestDecodeInstructionAddresses_SetEquivalence(t *testing.T) {
	providers := loadProviders(t, addrTestIDLs...)
	reg, err := NewIDLRegistry(providers)
	assert.NoError(t, err)

	encoded, compared := 0, 0
	for _, name := range addrTestIDLs {
		pd := providers[name]
		for _, instr := range pd.IDL.Instructions {
			if instr.Kind != "entry" {
				continue
			}
			wire, buildErr := buildSampleWire(pd, instr)
			if buildErr != nil {
				continue // synthetic value unsupported by Encode; not a fast-path concern
			}
			encoded++

			decoded, decErr := reg.DecodeInstruction(wire)
			newAddrs, newName, newErr := reg.DecodeInstructionAddresses(wire)

			// Error agreement: the two paths must accept/reject the same bytes.
			assert.Equal(t, decErr == nil, newErr == nil,
				"error agreement app=%s instr=%s: decode=%v fast=%v", name, instr.Name, decErr, newErr)
			if decErr != nil || newErr != nil {
				continue
			}
			compared++

			// Instruction name surfaced for the caller's ClaimFaucet detection.
			assert.Equal(t, instr.Name, newName, "instruction name app=%s", name)

			// Address set must match the reference exactly (order-insensitive:
			// the old path sorted struct/map nodes by name / fmt.Sprint, while
			// the fast path emits wire order).
			want := refAddressesFromDecoded(decoded, &instr)
			assert.ElementsMatch(t, want, newAddrs,
				"address set mismatch app=%s instr=%s", name, instr.Name)
		}
	}
	t.Logf("entry instructions: %d encoded, %d decoded+compared", encoded, compared)
	assert.Greater(t, compared, 0, "expected at least one fully decoded instruction")
}

// TestDecodeInstructionAddresses_TruncationAgreement feeds a valid wire plus
// every truncation of it and asserts both paths agree on accept/reject, pinning
// the byte cursor to deserializeValue even on partial input.
func TestDecodeInstructionAddresses_TruncationAgreement(t *testing.T) {
	providers := loadProviders(t, addrTestIDLs...)
	reg, err := NewIDLRegistry(providers)
	assert.NoError(t, err)

	for _, name := range addrTestIDLs {
		pd := providers[name]
		for _, instr := range pd.IDL.Instructions {
			if instr.Kind != "entry" {
				continue
			}
			wire, buildErr := buildSampleWire(pd, instr)
			if buildErr != nil {
				continue
			}
			if _, decErr := reg.DecodeInstruction(wire); decErr != nil {
				continue
			}
			for cut := 0; cut < len(wire); cut++ {
				part := wire[:cut]
				_, decErr := reg.DecodeInstruction(part)
				_, _, newErr := reg.DecodeInstructionAddresses(part)
				assert.Equal(t, decErr == nil, newErr == nil,
					"truncation agreement app=%s instr=%s cut=%d", name, instr.Name, cut)
			}
		}
	}
}

// ---------------------------------------------------------------------------
// reference path: verbatim port of scan-api tx_addresses.go address collection
// (top-level isAddressArgType gate over instruction.Args + recursive collect over
// the fully decoded map). This is the behaviour the fast path must reproduce.
// ---------------------------------------------------------------------------

func refAddressesFromDecoded(decoded map[string]any, instr *Instruction) []string {
	args, _ := decoded["args"].(map[string]any)
	out := []string{}
	for _, arg := range instr.Args {
		if !refIsAddressArg(arg.Type) {
			continue
		}
		v, ok := args[arg.Name]
		if !ok || v == nil {
			continue
		}
		refCollect(v, func(s string) { out = append(out, s) })
	}
	return out
}

func refIsAddressArg(argType string) bool {
	return strings.Contains(argType, "Address") ||
		strings.Contains(argType, "Signer") ||
		strings.Contains(argType, "AnySigner") ||
		strings.Contains(argType, "PublicKey")
}

func refCollect(value any, add func(string)) {
	switch v := value.(type) {
	case crypto.Address:
		add(v.ToBase58())
	case *crypto.Address:
		if v != nil {
			add(v.ToBase58())
		}
	case crypto.PublicKey:
		refAddPK(&v, add)
	case *crypto.PublicKey:
		refAddPK(v, add)
	case []any:
		for _, item := range v {
			refCollect(item, add)
		}
	case map[string]any:
		keys := make([]string, 0, len(v))
		for key := range v {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			refCollect(v[key], add)
		}
	case map[any]any:
		// values only; keys drive ordering (never collected)
		keys := make([]string, 0, len(v))
		values := make(map[string]any, len(v))
		for key := range v {
			ks := fmt.Sprint(key)
			keys = append(keys, ks)
			values[ks] = v[key]
		}
		sort.Strings(keys)
		for _, key := range keys {
			refCollect(values[key], add)
		}
	}
}

func refAddPK(pk *crypto.PublicKey, add func(string)) {
	if pk == nil || len(pk.Bytes) == 0 {
		return
	}
	addr, err := crypto.NewAddressFromPublicKey(pk)
	if err != nil {
		return
	}
	add(addr.ToBase58())
}

// ---------------------------------------------------------------------------
// sample-value builder: constructs an Args map that postcard Encode accepts for
// an arbitrary instruction, so every real entry instruction can be exercised.
// ---------------------------------------------------------------------------

func buildSampleWire(pd *Provider, instr Instruction) ([]byte, error) {
	args := Args{}
	for _, a := range instr.Args {
		v, err := buildSampleValue(pd, strings.TrimSpace(a.Type), 0)
		if err != nil {
			return nil, err
		}
		args[a.Name] = v
	}
	return pd.Encode(instr.Name, args)
}

func buildSampleValue(pd *Provider, t string, depth int) (any, error) {
	if depth > 6 {
		return nil, fmt.Errorf("type too deep: %s", t)
	}

	if inner, ok := parseWrappedType(t, "vec"); ok {
		e1, err := buildSampleValue(pd, inner, depth+1)
		if err != nil {
			return nil, err
		}
		e2, err := buildSampleValue(pd, inner, depth+1)
		if err != nil {
			return nil, err
		}
		return []any{e1, e2}, nil
	}
	if inner, ok := parseWrappedType(t, "option"); ok {
		return buildSampleValue(pd, inner, depth+1)
	}
	if kt, vt, ok, err := parseMapType(t); err != nil {
		return nil, err
	} else if ok {
		k1, err := buildSampleValue(pd, kt, depth+1)
		if err != nil {
			return nil, err
		}
		v1, err := buildSampleValue(pd, vt, depth+1)
		if err != nil {
			return nil, err
		}
		return [][2]any{{k1, v1}}, nil
	}
	if tupleTypes, ok, err := parseTupleType(t); err != nil {
		return nil, err
	} else if ok {
		items := make([]any, len(tupleTypes))
		for i, it := range tupleTypes {
			items[i], err = buildSampleValue(pd, it, depth+1)
			if err != nil {
				return nil, err
			}
		}
		return items, nil
	}

	// custom struct / enum before builtin fall-through
	if idlType, ok := pd.IDLTypeByName[t]; ok {
		switch idlType.Kind {
		case "struct":
			rec := map[string]any{}
			for _, f := range idlType.Fields {
				fv, err := buildSampleValue(pd, strings.TrimSpace(f.Type), depth+1)
				if err != nil {
					return nil, err
				}
				rec[f.Name] = fv
			}
			return rec, nil
		case "enum":
			if len(idlType.Variants) == 0 {
				return nil, fmt.Errorf("enum %s has no variants", t)
			}
			variant := idlType.Variants[0]
			if variant.Kind == "unit" {
				return map[string]any{"variant": variant.Name}, nil
			}
			fields := map[string]any{}
			for _, f := range variant.Fields {
				fv, err := buildSampleValue(pd, strings.TrimSpace(f.Type), depth+1)
				if err != nil {
					return nil, err
				}
				fields[f.Name] = fv
			}
			return map[string]any{"variant": variant.Name, "fields": fields}, nil
		}
		// builtin: fall through to primitive handling below
	}

	switch t {
	case "Address", "Signer", "AnySigner":
		return sampleAddr(depth), nil
	case "PublicKey":
		return sampleEd25519PK(depth), nil
	case "Signature":
		return nil, fmt.Errorf("skip instruction with Signature arg")
	case "String", "string":
		return "s", nil
	case "bool", "boolean":
		return true, nil
	case "u8", "i8", "u16", "i16", "u32", "i32":
		return uint8(1), nil
	case "u64", "i64", "Bitmap64", "Amount", "Epoch":
		return uint64(1), nil
	case "u128":
		return big.NewInt(1), nil
	case "bytes":
		return []byte{1, 2, 3}, nil
	case "B96":
		return [12]byte{1}, nil
	case "B144":
		return [18]byte{1}, nil
	case "B160":
		return [20]byte{1}, nil
	case "B256":
		return [32]byte{1}, nil
	default:
		return nil, fmt.Errorf("no sample builder for type %s", t)
	}
}

func sampleAddr(seed int) *crypto.Address {
	var b [20]byte
	for i := range b {
		b[i] = byte(i + seed + 1)
	}
	a, _ := crypto.NewAddressFromBytes(b[:])
	return a
}

func sampleEd25519PK(seed int) crypto.PublicKey {
	var b [32]byte
	for i := range b {
		b[i] = byte(i + seed + 7)
	}
	pk, _ := crypto.NewPublicKeyFromBytes(b[:])
	return *pk
}
