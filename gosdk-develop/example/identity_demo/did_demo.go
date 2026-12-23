package main

import (
	"bytes"
	"encoding/binary"
	"fmt"

	"github.com/milon-labs/milon-go-sdk"
	"github.com/milon-labs/milon-go-sdk/crypto"
	"github.com/milon-labs/milon-go-sdk/gen"
)

// Constants describing alice's DID document.
const (
	didDemoKeyLabel        = "primary"
	didDemoServiceLabel    = "homepage"
	didDemoServiceEndpoint = "https://alice.example.com"
	didDemoAvatarUri       = "https://alice.example.com/avatar.png"
)

// didNameSuffix derives a 1000-9999 suffix from the account address so that the demo
// can be rerun with fresh random accounts without colliding with names bound by
// previous runs.
func didNameSuffix(addr *crypto.Address, word int) uint32 {
	return 1000 + uint32(binary.BigEndian.Uint16(addr.Bytes[word*2:word*2+2]))%9000
}

// demoDid walks the full personal DID lifecycle for alice: creation with an alias and
// a single key, key / service / avatar operations, alias rotation, and finally
// remove_alias (which releases the name while keeping the DID). It covers every did
// entry and every did view.
func demoDid(client *milon.Client, alice *account) {
	fmt.Printf("\n================ 1.DID: create_with_alias ================\n")

	// create only installs key 0, whose public key is resolved from the AnySigner
	// argument; alice signs the instruction, so key 0 is alice's key.
	doc := gen.IdentityDidDocumentInput{
		SubjectType: gen.IdentityDidSubjectType{Variant: "Personal"},
		KeyLabel:    strPtr(didDemoKeyLabel),
		Services: []gen.IdentityDidServiceInput{
			// a service endpoint must be an absolute URL with an https or wss scheme
			{Label: didDemoServiceLabel, ServiceEndpoint: didDemoServiceEndpoint},
		},
		AvatarUri: didDemoAvatarUri,
	}
	// aliases are normalized on chain (whitespace stripped + unicode lowercased),
	// so "Alice" is stored as "alice"
	aliceName := gen.IdentityDidName{Alias: "Alice", Suffix: didNameSuffix(alice.addr, 0)}
	submitIx(
		client,
		alice,
		"CreateWithAlias",
		gen.Identity.CreateWithAlias.Args(alice.addr, alice.addr, doc, aliceName).Encode,
	)

	// did views: core / document
	core, err := milon.ViewValue(client, gen.Identity.Core.Args(alice.addr).Encode, gen.Identity.Core.DecodeView)
	if err != nil {
		panic("failed to view Core: " + err.Error())
	}
	fmt.Printf("  [view] Core => %+v\n", core)
	if core.SubjectType.Variant != "Personal" ||
		*core.Address != *alice.addr {
		panic(fmt.Sprintf("unexpected DID core: %+v", core))
	}

	document, err := milon.ViewValue(client, gen.Identity.Document.Args(alice.addr).Encode, gen.Identity.Document.DecodeView)
	if err != nil {
		panic("failed to view Document: " + err.Error())
	}
	fmt.Printf("  [view] Document => %+v\n", document)
	if len(document.Keys) != 1 ||
		len(document.Services) != 1 ||
		document.Alias == nil ||
		document.Alias.Alias != "alice" ||
		document.Alias.Suffix != aliceName.Suffix ||
		document.AvatarUri != didDemoAvatarUri ||
		document.UpdatedAtMs == 0 {
		panic(fmt.Sprintf("unexpected DID document: %+v", document))
	}

	// did views: key index / keys / key
	keyIndex, err := milon.ViewValue(client, gen.Identity.KeyIndex.Args(alice.addr).Encode, gen.Identity.KeyIndex.DecodeView)
	if err != nil {
		panic("failed to view KeyIndex: " + err.Error())
	}
	fmt.Printf("  [view] KeyIndex => %+v\n", keyIndex)
	if keyIndex.Bitmap != (1<<0) || keyIndex.Bitmap != 1 {
		panic(fmt.Sprintf("unexpected key index: %+v", keyIndex))
	}

	keys, err := milon.ViewValue(client, gen.Identity.Keys.Args(alice.addr).Encode, gen.Identity.Keys.DecodeView)
	if err != nil {
		panic("failed to view Keys: " + err.Error())
	}
	fmt.Printf("  [view] Keys => %+v\n", keys)
	if len(keys) != 1 ||
		keys[0].Id != 0 ||
		!bytes.Equal(keys[0].PublicKey.Bytes, alice.pk.Bytes) ||
		keys[0].Label == nil ||
		*keys[0].Label != didDemoKeyLabel {
		panic(fmt.Sprintf("unexpected keys: %+v", keys))
	}

	key0, err := milon.ViewValue(client, gen.Identity.Key.Args(alice.addr, 0).Encode, gen.Identity.Key.DecodeView)
	if err != nil {
		panic("failed to view Key(0): " + err.Error())
	}
	fmt.Printf("  [view] Key(0) => %+v\n", key0)

	// did views: service index / services / single service
	serviceIndex, err := milon.ViewValue(client, gen.Identity.ServiceIndex.Args(alice.addr).Encode, gen.Identity.ServiceIndex.DecodeView)
	if err != nil {
		panic("failed to view ServiceIndex: " + err.Error())
	}
	fmt.Printf("  [view] ServiceIndex => %+v\n", serviceIndex)
	if serviceIndex.Bitmap != (1<<0) || serviceIndex.Bitmap != 1 {
		panic(fmt.Sprintf("unexpected service index: %+v", serviceIndex))
	}

	services, err := milon.ViewValue(client, gen.Identity.Services.Args(alice.addr).Encode, gen.Identity.Services.DecodeView)
	if err != nil {
		panic("failed to view Services: " + err.Error())
	}
	fmt.Printf("  [view] Services => %+v\n", services)
	if len(services) != 1 ||
		services[0].Id != 0 ||
		services[0].Label != didDemoServiceLabel ||
		services[0].ServiceEndpoint != didDemoServiceEndpoint {
		panic(fmt.Sprintf("unexpected services: %+v", services))
	}

	service0, err := milon.ViewValue(client, gen.Identity.Service.Args(alice.addr, 0).Encode, gen.Identity.Service.DecodeView)
	if err != nil {
		panic("failed to view Service(0): " + err.Error())
	}
	fmt.Printf("  [view] Service(0) => %+v\n", service0)

	// did views: alias / avatar / updated_at / name_binding
	aliasState, err := milon.ViewValue(client, gen.Identity.Alias.Args(alice.addr).Encode, gen.Identity.Alias.DecodeView)
	if err != nil {
		panic("failed to view Alias: " + err.Error())
	}
	fmt.Printf("  [view] Alias => %+v\n", aliasState)
	if aliasState.Alias == nil ||
		aliasState.Alias.Alias != "alice" ||
		aliasState.Alias.Suffix != aliceName.Suffix {
		panic(fmt.Sprintf("unexpected alias state: %+v", aliasState))
	}

	avatarState, err := milon.ViewValue(client, gen.Identity.Avatar.Args(alice.addr).Encode, gen.Identity.Avatar.DecodeView)
	if err != nil {
		panic("failed to view Avatar: " + err.Error())
	}
	fmt.Printf("  [view] Avatar => %+v\n", avatarState)
	if avatarState.AvatarUri != didDemoAvatarUri {
		panic(fmt.Sprintf("unexpected avatar state: %+v", avatarState))
	}

	updatedAt, err := milon.ViewValue(client, gen.Identity.UpdatedAt.Args(alice.addr).Encode, gen.Identity.UpdatedAt.DecodeView)
	if err != nil {
		panic("failed to view UpdatedAt: " + err.Error())
	}
	fmt.Printf("  [view] UpdatedAt => %+v\n", updatedAt)
	if updatedAt == 0 {
		panic("updated_at must be set after create")
	}

	// the name_binding view normalizes its arguments as well
	binding, err := milon.ViewValue(client, gen.Identity.NameBinding.Args(aliceName).Encode, gen.Identity.NameBinding.DecodeView)
	if err != nil {
		panic(fmt.Sprintf("failed to view NameBinding(Alice-%d): %v", aliceName.Suffix, err))
	}
	fmt.Printf("  [view] NameBinding(Alice-%d) => %+v\n", aliceName.Suffix, binding)
	if *binding.Subject.Address != *alice.addr ||
		binding.Subject.SubjectType.Variant != "Personal" ||
		binding.Name.Alias != "alice" ||
		binding.Name.Suffix != aliceName.Suffix {
		panic(fmt.Sprintf("unexpected name binding: %+v", binding))
	}

	fmt.Printf("\n================ 2.DID: key lifecycle ================\n")

	// AnySigner resolves its public key from the current instruction signature, so
	// each new key has its own account that co-signs the instruction.
	session := newAccount()
	rotated := newAccount()

	// create installed only key 0, so add_key assigns the lowest free id (1 here)
	submitIxWithExtraSigner(
		client,
		alice,
		session,
		"AddKey(session)",
		gen.Identity.AddKey.Args(alice.addr, session.addr, strPtr("session")).Encode,
	)

	keyIndex, err = milon.ViewValue(client, gen.Identity.KeyIndex.Args(alice.addr).Encode, gen.Identity.KeyIndex.DecodeView)
	if err != nil {
		panic("failed to view KeyIndex: " + err.Error())
	}
	fmt.Printf("  [view] KeyIndex => %+v\n", keyIndex)
	if keyIndex.Bitmap != (1<<0|1<<1) || keyIndex.Bitmap != 3 {
		panic(fmt.Sprintf("unexpected key index after add_key: %+v", keyIndex))
	}

	// update_key keeps the numeric id and replaces the public key / label
	submitIxWithExtraSigner(
		client,
		alice,
		rotated,
		"UpdateKey(1)",
		gen.Identity.UpdateKey.Args(alice.addr, 1, rotated.addr, strPtr("session-rotated")).Encode,
	)

	key1, err := milon.ViewValue(client, gen.Identity.Key.Args(alice.addr, 1).Encode, gen.Identity.Key.DecodeView)
	if err != nil {
		panic("failed to view Key(1): " + err.Error())
	}
	fmt.Printf("  [view] Key(1) => %+v\n", key1)
	if !bytes.Equal(key1.PublicKey.Bytes, rotated.pk.Bytes) ||
		key1.Label == nil ||
		*key1.Label != "session-rotated" {
		panic(fmt.Sprintf("unexpected key 1 after update: %+v", key1))
	}

	// update_key_label changes only the label and keeps the existing public key
	submitIx(
		client,
		alice,
		"UpdateKeyLabel(1)",
		gen.Identity.UpdateKeyLabel.Args(alice.addr, 1, strPtr("session-final")).Encode,
	)

	key1, err = milon.ViewValue(client, gen.Identity.Key.Args(alice.addr, 1).Encode, gen.Identity.Key.DecodeView)
	if err != nil {
		panic("failed to view Key(1): " + err.Error())
	}
	fmt.Printf("  [view] Key(1) after update_key_label => %+v\n", key1)
	if !bytes.Equal(key1.PublicKey.Bytes, rotated.pk.Bytes) ||
		key1.Label == nil ||
		*key1.Label != "session-final" {
		panic(fmt.Sprintf("unexpected key 1 after label update: %+v", key1))
	}

	// remove_key frees the id; the next add_key reuses the lowest free id
	submitIx(
		client,
		alice,
		"RemoveKey(1)",
		gen.Identity.RemoveKey.Args(alice.addr, 1).Encode,
	)

	keyIndex, err = milon.ViewValue(client, gen.Identity.KeyIndex.Args(alice.addr).Encode, gen.Identity.KeyIndex.DecodeView)
	if err != nil {
		panic("failed to view KeyIndex: " + err.Error())
	}
	fmt.Printf("  [view] KeyIndex => %+v\n", keyIndex)
	if keyIndex.Bitmap != (1<<0) || keyIndex.Bitmap != 1 {
		panic(fmt.Sprintf("unexpected key index after remove_key: %+v", keyIndex))
	}
	expectViewFail(client,
		"Key(1) after remove_key",
		gen.Identity.Key.Args(alice.addr, 1).Encode,
		gen.Identity.Key.DecodeView,
	)

	submitIxWithExtraSigner(
		client,
		alice,
		session,
		"AddKey(replacement)",
		gen.Identity.AddKey.Args(alice.addr, session.addr, strPtr("replacement")).Encode,
	)

	keyIndex, err = milon.ViewValue(client, gen.Identity.KeyIndex.Args(alice.addr).Encode, gen.Identity.KeyIndex.DecodeView)
	if err != nil {
		panic("failed to view KeyIndex: " + err.Error())
	}
	fmt.Printf("  [view] KeyIndex => %+v\n", keyIndex)
	if keyIndex.Bitmap != (1<<0|1<<1) || keyIndex.Bitmap != 3 {
		panic(fmt.Sprintf("expected key id 1 to be reused: %+v", keyIndex))
	}

	key1, err = milon.ViewValue(client, gen.Identity.Key.Args(alice.addr, 1).Encode, gen.Identity.Key.DecodeView)
	if err != nil {
		panic("failed to view Key(1): " + err.Error())
	}
	fmt.Printf("  [view] Key(1) after add_key(replacement) => %+v\n", key1)
	if !bytes.Equal(key1.PublicKey.Bytes, session.pk.Bytes) ||
		key1.Label == nil ||
		*key1.Label != "replacement" {
		panic(fmt.Sprintf("unexpected replacement key 1: %+v", key1))
	}

	fmt.Printf("\n================ 3.DID: service lifecycle ================\n")

	submitIx(
		client,
		alice,
		"AddService",
		gen.Identity.AddService.Args(alice.addr, gen.IdentityDidServiceInput{Label: "messaging", ServiceEndpoint: "https://msg.alice.example.com"}).Encode,
	)

	serviceIndex, err = milon.ViewValue(client, gen.Identity.ServiceIndex.Args(alice.addr).Encode, gen.Identity.ServiceIndex.DecodeView)
	if err != nil {
		panic("failed to view ServiceIndex: " + err.Error())
	}
	fmt.Printf("  [view] ServiceIndex => %+v\n", serviceIndex)
	if serviceIndex.Bitmap != (1<<0|1<<1) || serviceIndex.Bitmap != 3 {
		panic(fmt.Sprintf("unexpected service index after add_service: %+v", serviceIndex))
	}

	submitIx(client,
		alice,
		"UpdateService(1)",
		gen.Identity.UpdateService.Args(alice.addr, 1, gen.IdentityDidServiceInput{Label: "chat", ServiceEndpoint: "wss://chat.alice.example.com"}).Encode,
	)

	service1, err := milon.ViewValue(client, gen.Identity.Service.Args(alice.addr, 1).Encode, gen.Identity.Service.DecodeView)
	if err != nil {
		panic("failed to view Service(1): " + err.Error())
	}
	fmt.Printf("  [view] Service(1) => %+v\n", service1)
	if service1.Label != "chat" || service1.ServiceEndpoint != "wss://chat.alice.example.com" {
		panic(fmt.Sprintf("unexpected service 1 after update: %+v", service1))
	}

	submitIx(
		client,
		alice, "RemoveService(1)",
		gen.Identity.RemoveService.Args(alice.addr, 1).Encode,
	)

	serviceIndex, err = milon.ViewValue(client, gen.Identity.ServiceIndex.Args(alice.addr).Encode, gen.Identity.ServiceIndex.DecodeView)
	if err != nil {
		panic("failed to view ServiceIndex: " + err.Error())
	}
	fmt.Printf("  [view] ServiceIndex => %+v\n", serviceIndex)
	if serviceIndex.Bitmap != (1<<0) || serviceIndex.Bitmap != 1 {
		panic(fmt.Sprintf("unexpected service index after remove_service: %+v", serviceIndex))
	}

	fmt.Printf("\n================ 4.DID: avatar ================\n")

	submitIx(
		client,
		alice,
		"SetAvatarUri",
		gen.Identity.SetAvatarUri.Args(alice.addr, "https://cdn.example.com/alice.png").Encode,
	)

	avatarState, err = milon.ViewValue(client, gen.Identity.Avatar.Args(alice.addr).Encode, gen.Identity.Avatar.DecodeView)
	if err != nil {
		panic("failed to view Avatar: " + err.Error())
	}
	fmt.Printf("  [view] Avatar => %+v\n", avatarState)
	if avatarState.AvatarUri != "https://cdn.example.com/alice.png" {
		panic(fmt.Sprintf("unexpected avatar after update: %+v", avatarState))
	}

	fmt.Printf("\n================ 5.DID: rotate alias ================\n")

	aliciaName := gen.IdentityDidName{Alias: "Alicia", Suffix: didNameSuffix(alice.addr, 1)}

	submitIx(
		client,
		alice,
		"SetAlias",
		gen.Identity.SetAlias.Args(alice.addr, aliciaName).Encode,
	)

	aliasState, err = milon.ViewValue(client, gen.Identity.Alias.Args(alice.addr).Encode, gen.Identity.Alias.DecodeView)
	if err != nil {
		panic("failed to view Alias: " + err.Error())
	}
	fmt.Printf("  [view] Alias => %+v\n", aliasState)
	if aliasState.Alias == nil ||
		aliasState.Alias.Alias != "alicia" ||
		aliasState.Alias.Suffix != aliciaName.Suffix {
		panic(fmt.Sprintf("unexpected alias state after rotate: %+v", aliasState))
	}

	aliciaBinding, err := milon.ViewValue(client, gen.Identity.NameBinding.Args(aliciaName).Encode, gen.Identity.NameBinding.DecodeView)
	if err != nil {
		panic(fmt.Sprintf("failed to view NameBinding(alicia-%d): %v", aliciaName.Suffix, err))
	}
	fmt.Printf("  [view] NameBinding(alicia-%d) => %+v\n", aliciaName.Suffix, aliciaBinding)
	if *aliciaBinding.Subject.Address != *alice.addr {
		panic(fmt.Sprintf("unexpected alicia binding: %+v", aliciaBinding))
	}

	// rotating the alias releases the previous name binding
	expectViewFail(
		client,
		fmt.Sprintf("NameBinding(alice-%d) after rotate", aliceName.Suffix),
		gen.Identity.NameBinding.Args(aliceName).Encode,
		gen.Identity.NameBinding.DecodeView,
	)

	fmt.Printf("\n================ 6.DID: remove_alias (name released, DID kept) ================\n")

	submitIx(
		client,
		alice,
		"RemoveAlias",
		gen.Identity.RemoveAlias.Args(alice.addr).Encode,
	)

	aliasState, err = milon.ViewValue(client, gen.Identity.Alias.Args(alice.addr).Encode, gen.Identity.Alias.DecodeView)
	if err != nil {
		panic("failed to view Alias: " + err.Error())
	}
	fmt.Printf("  [view] Alias => %+v\n", aliasState)
	if aliasState.Alias != nil {
		panic(fmt.Sprintf("alias should be released after remove_alias: %+v", aliasState))
	}

	expectViewFail(
		client,
		fmt.Sprintf("NameBinding(alicia-%d) after remove_alias", aliciaName.Suffix),
		gen.Identity.NameBinding.Args(aliciaName).Encode,
		gen.Identity.NameBinding.DecodeView)

	// remove_alias keeps the DID document alive, and the released name can be bound again
	core, err = milon.ViewValue(client, gen.Identity.Core.Args(alice.addr).Encode, gen.Identity.Core.DecodeView)
	if err != nil {
		panic("failed to view Core after remove_alias: " + err.Error())
	}
	fmt.Printf("  [view] Core after remove_alias => %+v\n", core)
	if *core.Address != *alice.addr {
		panic(fmt.Sprintf("DID should stay alive after remove_alias: %+v", core))
	}

	// invalid names are rejected deterministically (alias shorter than 3 chars)
	expectOnChainError(
		client,
		alice,
		"SetAlias(too short)",
		gen.Identity.SetAlias.Args(alice.addr, gen.IdentityDidName{Alias: "Al", Suffix: aliceName.Suffix}).Encode,
	)

	submitIx(
		client,
		alice,
		"SetAlias(rebind)",
		gen.Identity.SetAlias.Args(alice.addr, aliceName).Encode,
	)
	aliasState, err = milon.ViewValue(client, gen.Identity.Alias.Args(alice.addr).Encode, gen.Identity.Alias.DecodeView)
	if err != nil {
		panic("failed to view Alias: " + err.Error())
	}
	fmt.Printf("  [view] Alias after rebind => %+v\n", aliasState)
	if aliasState.Alias == nil || aliasState.Alias.Alias != "alice" || aliasState.Alias.Suffix != aliceName.Suffix {
		panic(fmt.Sprintf("unexpected alias state after rebind: %+v", aliasState))
	}

	binding, err = milon.ViewValue(client, gen.Identity.NameBinding.Args(aliceName).Encode, gen.Identity.NameBinding.DecodeView)
	if err != nil {
		panic(fmt.Sprintf("failed to view NameBinding(alice-%d) after rebind: %v", aliceName.Suffix, err))
	}
	fmt.Printf("  [view] NameBinding(alice-%d) after rebind => %+v\n", aliceName.Suffix, binding)
	if *binding.Subject.Address != *alice.addr {
		panic(fmt.Sprintf("unexpected name binding after rebind: %+v", binding))
	}
}
