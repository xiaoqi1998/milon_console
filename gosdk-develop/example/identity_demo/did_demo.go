package main

import (
	"bytes"
	"fmt"

	"github.com/milon-labs/milon-go-sdk"
	"github.com/milon-labs/milon-go-sdk/gen"
)

// Constants describing alice's DID document.
const (
	didDemoKeyLabel        = "primary"
	didDemoServiceLabel    = "homepage"
	didDemoServiceEndpoint = "https://alice.example.com"
	didDemoAvatarUri       = "https://alice.example.com/avatar.png"
)

// demoDid walks the full personal DID lifecycle for alice: creation with a permanent
// alias and a single key, address / number / name resolution, and key / service /
// avatar operations. It covers every did entry and every did view.
func demoDid(client *milon.Client, alice *account) {
	fmt.Printf("\n================ 1.DID: create ================\n")

	// create only installs key 0, whose public key is resolved from the AnySigner
	// argument; alice signs the instruction, so key 0 is alice's key. The suffix of
	// the permanent name is assigned by the chain.
	doc := gen.IdentityDidDocumentInput{
		Alias:    "Alice",
		DidType:  gen.IdentityDidType{Variant: "Personal"},
		KeyLabel: strPtr(didDemoKeyLabel),
		Services: []gen.IdentityDidServiceInput{
			// a service endpoint must be an absolute URL with an https or wss scheme
			{Label: didDemoServiceLabel, ServiceEndpoint: didDemoServiceEndpoint},
		},
		AvatarUri: didDemoAvatarUri,
	}
	// aliases are normalized on chain (ascii lowercased), so "Alice" is stored as "alice"
	submitIx(
		client,
		alice,
		"Create",
		gen.Identity.Create.Args(alice.addr, alice.addr, doc).Encode,
	)

	// did views: did / document
	did, err := milon.ViewValue(client, gen.Identity.Did.Args(alice.addr).Encode, gen.Identity.Did.DecodeView)
	if err != nil {
		panic("failed to view Did: " + err.Error())
	}
	fmt.Printf("  [view] Did => %+v\n", did)
	if did.Number == 0 ||
		did.DidType.Variant != "Personal" ||
		did.Deactivated {
		panic(fmt.Sprintf("unexpected DID: %+v", did))
	}

	document, err := milon.ViewValue(client, gen.Identity.Document.Args(alice.addr).Encode, gen.Identity.Document.DecodeView)
	if err != nil {
		panic("failed to view Document: " + err.Error())
	}
	fmt.Printf("  [view] Document => %+v\n", document)
	if document.Subject.Address == nil ||
		*document.Subject.Address != *alice.addr ||
		document.Subject.Did.Number != did.Number ||
		len(document.Keys) != 1 ||
		len(document.Services) != 1 ||
		document.Alias.Alias != "alice" ||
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
	if keyIndex.Bitmap&(1<<0) != (1<<0) || keyIndex.Bitmap != 1 {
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
	if serviceIndex.Bitmap&(1<<0) != (1<<0) || serviceIndex.Bitmap != 1 {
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

	// did views: alias / avatar / updated_at / address resolution
	aliceName, err := milon.ViewValue(client, gen.Identity.Alias.Args(alice.addr).Encode, gen.Identity.Alias.DecodeView)
	if err != nil {
		panic("failed to view Alias: " + err.Error())
	}
	fmt.Printf("  [view] Alias => %+v\n", aliceName)
	if aliceName.Alias != "alice" || aliceName.Suffix >= 10000 {
		panic(fmt.Sprintf("unexpected alias state: %+v", aliceName))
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

	// address_by_name normalizes its arguments as well
	byName, err := milon.ViewValue(client, gen.Identity.AddressByName.Args(gen.IdentityDidName{Alias: "Alice", Suffix: aliceName.Suffix}).Encode, gen.Identity.AddressByName.DecodeView)
	if err != nil {
		panic(fmt.Sprintf("failed to view AddressByName(Alice-%d): %v", aliceName.Suffix, err))
	}
	fmt.Printf("  [view] AddressByName(Alice-%d) => %+v\n", aliceName.Suffix, byName)
	if *byName != *alice.addr {
		panic(fmt.Sprintf("unexpected address by name: %+v", byName))
	}

	// the permanent number resolves back to the same address
	byNumber, err := milon.ViewValue(client, gen.Identity.AddressByNumber.Args(did.Number).Encode, gen.Identity.AddressByNumber.DecodeView)
	if err != nil {
		panic(fmt.Sprintf("failed to view AddressByNumber(%d): %v", did.Number, err))
	}
	fmt.Printf("  [view] AddressByNumber(%d) => %+v\n", did.Number, byNumber)
	if *byNumber != *alice.addr {
		panic(fmt.Sprintf("unexpected address by number: %+v", byNumber))
	}

	// resolve maps address, number and name references to the same permanent identity
	resolve := func(what string, ref gen.IdentityDidRef) {
		resolved, err := milon.ViewValue(client, gen.Identity.Resolve.Args(ref).Encode, gen.Identity.Resolve.DecodeView)
		if err != nil {
			panic(fmt.Sprintf("failed to view Resolve(%s): %v", what, err))
		}
		fmt.Printf("  [view] Resolve(%s) => %+v\n", what, resolved)
		if resolved.Address == nil || *resolved.Address != *alice.addr || resolved.Did.Number != did.Number {
			panic(fmt.Sprintf("unexpected Resolve(%s): %+v", what, resolved))
		}
	}
	resolve("address", gen.IdentityDidRef{Variant: "Address", Fields: []any{alice.addr}})
	resolve("number", gen.IdentityDidRef{Variant: "Number", Fields: []any{did.Number}})
	resolve("name", gen.IdentityDidRef{Variant: "Name", Fields: []any{aliceName}})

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
	if keyIndex.Bitmap&(1<<0|1<<1) != (1<<0|1<<1) || keyIndex.Bitmap != 3 {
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
	if keyIndex.Bitmap&(1<<0) != (1<<0) || keyIndex.Bitmap != 1 {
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
	if keyIndex.Bitmap&(1<<0|1<<1) != (1<<0|1<<1) || keyIndex.Bitmap != 3 {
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
	if serviceIndex.Bitmap&(1<<0|1<<1) != (1<<0|1<<1) || serviceIndex.Bitmap != 3 {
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
	if serviceIndex.Bitmap&(1<<0) != (1<<0) || serviceIndex.Bitmap != 1 {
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

}
