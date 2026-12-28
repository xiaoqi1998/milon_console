package provider

import (
	"encoding/binary"
	"fmt"
	"strings"

	"github.com/btcsuite/btcutil/base58"
	"github.com/milon-labs/milon-go-sdk/crypto"
)

// DecodeInstructionAddresses is a read-only fast path for address extraction.
// It walks a wire-encoded instruction (app_id + u16 LE discriminator + args)
// and returns the base58 addresses it contains, plus the matched instruction
// name, WITHOUT materializing the full argument tree that DecodeInstruction
// builds (no map[string]any / []any boxing, no big.Int for u128, no
// crypto.Address / crypto.PublicKey allocation).
//
// It is meant to replace DecodeInstruction for the single purpose of collecting
// transaction participants: it never allocates the decoded values, only the
// address leaves that scan/collect would keep anyway.
//
// The byte cursor advances exactly like Provider.deserializeValue, so the
// trailing-bytes guard below succeeds on the same inputs DecodeInstruction
// succeeds on. It does NOT deduplicate or reorder addresses; it returns arg
// addresses in wire/declaration order (the caller dedups).
//
// The semantics intentionally mirror the previous scan-api path:
//   - an argument is descended into only when its top-level IDL type string
//     contains "Address"/"Signer"/"PublicKey" (isAddressArgType); a custom
//     struct whose NAME lacks those substrings is byte-skipped even if it
//     embeds an Address field, exactly as before. Once entered, the whole value
//     tree (struct fields, vec/array elements, option/map/tuple payloads) is
//     walked and every address leaf is emitted, matching the reference
//     recursion over the decoded value;
//   - Address/Signer/AnySigner decode to a 20-byte address; PublicKey decodes to
//     an address derived via crypto.NewAddressFromPublicKey;
//   - map<K,V> keys are byte-consumed but never emitted, because the reference
//     collectAddresses only descends into map values (keys drive ordering).
func (m *IDLRegistry) DecodeInstructionAddresses(instruction []byte) (addrs []string, instructionName string, err error) {
	if len(instruction) < 3 {
		return nil, "", fmt.Errorf("empty instruction: need at least 3 bytes (app_id + discriminator)")
	}

	appID := instruction[0]
	discriminator := binary.LittleEndian.Uint16(instruction[1:3])
	offset := 3

	provider, ok := m.providerByAppID[appID]
	if !ok {
		return nil, "", fmt.Errorf("unknown app_id: %d", appID)
	}

	matched, ok := provider.InstructionByDiscriminator[discriminator]
	if !ok {
		return nil, "", fmt.Errorf("unknown discriminator: %d (app: %s)", discriminator, provider.IDL.Metadata.Name)
	}

	for _, arg := range matched.Args {
		if isAddressArgType(arg.Type) {
			if err = walkTypeForAddresses(provider, arg.Type, instruction, &offset, &addrs); err != nil {
				return nil, "", fmt.Errorf("failed to scan argument '%s' (%s): %w", arg.Name, arg.Type, err)
			}
			continue
		}
		if err = consumeType(provider, arg.Type, instruction, &offset); err != nil {
			return nil, "", fmt.Errorf("failed to skip argument '%s' (%s): %w", arg.Name, arg.Type, err)
		}
	}

	if offset != len(instruction) {
		return nil, "", fmt.Errorf("%d trailing bytes after scanning all arguments", len(instruction)-offset)
	}

	return addrs, matched.Name, nil
}

// isAddressArgType reports whether an IDL type string denotes an address-bearing
// type, matching the substring check scan-api has always used: Address / Signer
// (covers AnySigner) / PublicKey, including wrapped forms like vec<Address>.
func isAddressArgType(t string) bool {
	return strings.Contains(t, "Address") ||
		strings.Contains(t, "Signer") ||
		strings.Contains(t, "PublicKey")
}

// walkTypeForAddresses advances offset exactly like deserializeValue while
// appending only address leaves to addrs. It is entered only for types that
// pass isAddressArgType at the top level; nested values are walked recursively
// so struct fields such as SignerSet.keys or SignerAddressSet.addresses still
// yield their address leaves, mirroring the reference collectAddresses.
func walkTypeForAddresses(p *Provider, typeName string, body []byte, offset *int, addrs *[]string) error {
	typeName = strings.TrimSpace(typeName)

	// Address-bearing primitives: consume and emit.
	switch typeName {
	case "Address", "Signer", "AnySigner":
		return emitAddressLeaf(body, offset, addrs)
	case "PublicKey":
		return emitPublicKeyAddressLeaf(body, offset, addrs)
	}

	// vec<T>
	if inner, ok := parseWrappedType(typeName, "vec"); ok {
		length, err := decodeViewVarUint(body, offset)
		if err != nil {
			return err
		}
		for i := uint64(0); i < length; i++ {
			if err := walkTypeForAddresses(p, inner, body, offset, addrs); err != nil {
				return err
			}
		}
		return nil
	}

	// option<T>: [has_value(varint)] + [value if present]
	if inner, ok := parseWrappedType(typeName, "option"); ok {
		hasValue, err := decodeViewVarUint(body, offset)
		if err != nil {
			return err
		}
		if hasValue == 0 {
			return nil
		}
		return walkTypeForAddresses(p, inner, body, offset, addrs)
	}

	// map<K,V>: keys are consumed but never emitted (reference collectAddresses
	// only descends into values); the value is walked like any other position.
	if keyType, valueType, ok, err := parseMapType(typeName); err != nil {
		return err
	} else if ok {
		length, err := decodeViewVarUint(body, offset)
		if err != nil {
			return err
		}
		for i := uint64(0); i < length; i++ {
			if err := consumeType(p, keyType, body, offset); err != nil {
				return err
			}
			if err := walkTypeForAddresses(p, valueType, body, offset, addrs); err != nil {
				return err
			}
		}
		return nil
	}

	// tuple<T1,T2,...>
	if tupleTypes, ok, err := parseTupleType(typeName); err != nil {
		return err
	} else if ok {
		for _, itemType := range tupleTypes {
			if err := walkTypeForAddresses(p, itemType, body, offset, addrs); err != nil {
				return err
			}
		}
		return nil
	}

	// array<T;N>: N elements in declaration order. array<u8;N> decodes as a
	// fixed byte blob and never yields addresses.
	if elemType, size, ok, err := parseArrayType(typeName); err != nil {
		return err
	} else if ok {
		if elemType == "u8" {
			return consumeFixed(body, offset, size, typeName)
		}
		for i := 0; i < size; i++ {
			if err := walkTypeForAddresses(p, elemType, body, offset, addrs); err != nil {
				return err
			}
		}
		return nil
	}

	if idlType, ok := p.IDLTypeByName[typeName]; ok {
		switch idlType.Kind {
		case "struct":
			for _, field := range idlType.Fields {
				if err := walkTypeForAddresses(p, field.Type, body, offset, addrs); err != nil {
					return err
				}
			}
			return nil
		case "enum":
			variantIndex, err := decodeViewVarUint(body, offset)
			if err != nil {
				return err
			}
			if int(variantIndex) >= len(idlType.Variants) {
				return fmt.Errorf("invalid variant index %d for enum %s (has %d variants)", variantIndex, typeName, len(idlType.Variants))
			}
			for _, field := range idlType.Variants[variantIndex].Fields {
				if err := walkTypeForAddresses(p, field.Type, body, offset, addrs); err != nil {
					return err
				}
			}
			return nil
		case "builtin":
			return consumePrim(typeName, body, offset)
		default:
			return fmt.Errorf("unsupported type kind: %s for type %s", idlType.Kind, typeName)
		}
	}

	// Non-address primitive: consume its bytes without emitting.
	return consumePrim(typeName, body, offset)
}

// consumeType advances offset past one value without emitting anything. Its
// branch order and byte math are a byte-exact mirror of
// Provider.deserializeValue (vec/option/map/tuple/array, then custom
// struct/enum/builtin, then primitives); only value construction is dropped.
func consumeType(p *Provider, typeName string, body []byte, offset *int) error {
	typeName = strings.TrimSpace(typeName)

	if inner, ok := parseWrappedType(typeName, "vec"); ok {
		length, err := decodeViewVarUint(body, offset)
		if err != nil {
			return err
		}
		for i := uint64(0); i < length; i++ {
			if err := consumeType(p, inner, body, offset); err != nil {
				return err
			}
		}
		return nil
	}

	if inner, ok := parseWrappedType(typeName, "option"); ok {
		hasValue, err := decodeViewVarUint(body, offset)
		if err != nil {
			return err
		}
		if hasValue == 0 {
			return nil
		}
		return consumeType(p, inner, body, offset)
	}

	if keyType, valueType, ok, err := parseMapType(typeName); err != nil {
		return err
	} else if ok {
		length, err := decodeViewVarUint(body, offset)
		if err != nil {
			return err
		}
		for i := uint64(0); i < length; i++ {
			if err := consumeType(p, keyType, body, offset); err != nil {
				return err
			}
			if err := consumeType(p, valueType, body, offset); err != nil {
				return err
			}
		}
		return nil
	}

	if tupleTypes, ok, err := parseTupleType(typeName); err != nil {
		return err
	} else if ok {
		for _, itemType := range tupleTypes {
			if err := consumeType(p, itemType, body, offset); err != nil {
				return err
			}
		}
		return nil
	}

	// array<T;N>: N elements in declaration order, no length prefix
	if elemType, size, ok, err := parseArrayType(typeName); err != nil {
		return err
	} else if ok {
		for i := 0; i < size; i++ {
			if err := consumeType(p, elemType, body, offset); err != nil {
				return err
			}
		}
		return nil
	}

	if idlType, ok := p.IDLTypeByName[typeName]; ok {
		switch idlType.Kind {
		case "struct":
			for _, field := range idlType.Fields {
				if err := consumeType(p, field.Type, body, offset); err != nil {
					return err
				}
			}
			return nil
		case "enum":
			variantIndex, err := decodeViewVarUint(body, offset)
			if err != nil {
				return err
			}
			if int(variantIndex) >= len(idlType.Variants) {
				return fmt.Errorf("invalid variant index %d for enum %s (has %d variants)", variantIndex, typeName, len(idlType.Variants))
			}
			for _, field := range idlType.Variants[variantIndex].Fields {
				if err := consumeType(p, field.Type, body, offset); err != nil {
					return err
				}
			}
			return nil
		case "builtin":
			return consumePrim(typeName, body, offset)
		default:
			return fmt.Errorf("unsupported type kind: %s for type %s", idlType.Kind, typeName)
		}
	}

	return consumePrim(typeName, body, offset)
}

// consumePrim advances past one primitive. The case grouping mirrors the
// primitive switch at the end of deserializeValue so the byte count is identical.
func consumePrim(typeName string, body []byte, offset *int) error {
	switch typeName {
	case "()":
		// Unit type: zero bytes on the wire.
		return nil
	case "Address", "Signer", "AnySigner":
		return consumeFixed(body, offset, 20, "Address")
	case "PublicKey":
		variant, err := decodeViewVarUint(body, offset)
		if err != nil {
			return err
		}
		n := pubkeyFixedLen(variant)
		if n == 0 {
			return fmt.Errorf("unknown public key variant: %d", variant)
		}
		return consumeFixed(body, offset, n, "PublicKey")
	case "Signature":
		variant, err := decodeViewVarUint(body, offset)
		if err != nil {
			return err
		}
		n := signatureFixedLen(variant)
		if n == 0 {
			return fmt.Errorf("unknown signature variant: %d", variant)
		}
		return consumeFixed(body, offset, n, "Signature")
	case "String", "string", "bytes":
		length, err := decodeViewVarUint(body, offset)
		if err != nil {
			return err
		}
		return consumeFixed(body, offset, int(length), typeName)
	case "bool", "boolean", "u8", "i8":
		if *offset >= len(body) {
			return fmt.Errorf("insufficient data for %s", typeName)
		}
		*offset++
		return nil
	case "u16", "i16":
		_, err := decodeBoundedUint(body, offset, 0xffff, typeName)
		return err
	case "u32", "i32":
		_, err := decodeBoundedUint(body, offset, 0xffffffff, typeName)
		return err
	case "u64", "i64", "Bitmap64", "Amount", "Epoch":
		_, err := decodeViewVarUint(body, offset)
		return err
	case "u128":
		_, err := decodeViewVarUint128(body, offset)
		return err
	case "B96":
		return consumeFixed(body, offset, 12, "B96")
	case "B144":
		return consumeFixed(body, offset, 18, "B144")
	case "B160":
		return consumeFixed(body, offset, 20, "B160")
	case "B256":
		return consumeFixed(body, offset, 32, "B256")
	default:
		return fmt.Errorf("unsupported IDL type: %s", typeName)
	}
}

func consumeFixed(body []byte, offset *int, n int, typeName string) error {
	if n < 0 || *offset+n > len(body) {
		return fmt.Errorf("insufficient data for %s", typeName)
	}
	*offset += n
	return nil
}

// emitAddressLeaf reads a 20-byte address and appends its base58 form.
// NewAddressFromBytes only validates the length (fixed 20 here) and ToBase58 is
// base58.Encode(bytes), so the encode is done directly to avoid the alloc.
func emitAddressLeaf(body []byte, offset *int, addrs *[]string) error {
	if *offset+20 > len(body) {
		return fmt.Errorf("insufficient data for Address")
	}
	*addrs = append(*addrs, base58.Encode(body[*offset:*offset+20]))
	*offset += 20
	return nil
}

// emitPublicKeyAddressLeaf reads a PublicKey (variant varint + fixed bytes) and
// appends the address derived from it, matching collectAddresses'
// addPublicKeyAddress: crypto.NewAddressFromPublicKey(pk).ToBase58().
func emitPublicKeyAddressLeaf(body []byte, offset *int, addrs *[]string) error {
	variant, err := decodeViewVarUint(body, offset)
	if err != nil {
		return fmt.Errorf("failed to read PublicKey variant: %w", err)
	}
	n := pubkeyFixedLen(variant)
	if n == 0 {
		return fmt.Errorf("unknown public key variant: %d", variant)
	}
	if *offset+n > len(body) {
		return fmt.Errorf("insufficient data for PublicKey bytes: expected %d, got %d", n, len(body)-*offset)
	}
	pk := &crypto.PublicKey{Variant: crypto.PublicKeyType(uint32(variant)), Bytes: body[*offset : *offset+n]}
	*offset += n
	if len(pk.Bytes) == 0 {
		return nil
	}
	addr, err := crypto.NewAddressFromPublicKey(pk)
	if err != nil {
		return fmt.Errorf("failed to derive address from public key: %w", err)
	}
	*addrs = append(*addrs, addr.ToBase58())
	return nil
}

// pubkeyFixedLen / signatureFixedLen mirror the variant->size maps in
// deserializeValue's PublicKey / Signature branches; 0 means unknown variant.
func pubkeyFixedLen(variant uint64) int {
	switch crypto.PublicKeyType(uint32(variant)) {
	case crypto.PublicKeyTypeSecp256k1:
		return crypto.PublicKeySecp256k1Size
	case crypto.PublicKeyTypeEd25519:
		return crypto.PublicKeyEd25519Size
	case crypto.PublicKeyTypeBLS12381:
		return crypto.PublicKeyBLS12381Size
	case crypto.PublicKeyTypeFnDsa512:
		return crypto.PublicKeyFnDsa512Size
	default:
		return 0
	}
}

func signatureFixedLen(variant uint64) int {
	switch crypto.SignatureType(uint32(variant)) {
	case crypto.SignatureTypeSecp256k1:
		return crypto.SignatureSecp256k1Size
	case crypto.SignatureTypeEd25519:
		return crypto.SignatureEd25519Size
	case crypto.SignatureTypeBLS12381:
		return crypto.SignatureBLS12381Size
	case crypto.SignatureTypeFnDsa512:
		return crypto.SignatureFnDsa512Size
	default:
		return 0
	}
}
