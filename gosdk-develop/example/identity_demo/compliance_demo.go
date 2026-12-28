package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"time"

	"github.com/milon-labs/milon-go-sdk"
	"github.com/milon-labs/milon-go-sdk/api"
	"github.com/milon-labs/milon-go-sdk/crypto"
	"github.com/milon-labs/milon-go-sdk/gen"
	"github.com/milon-labs/milon-go-sdk/lib"
	"lukechampine.com/blake3"
)

// vcCredentialSchema is the credential schema used by the compliance demo.
// kycOrg already declared it in the credential definition demo.
const vcCredentialSchema = "KycLevel2"

// vcAttestationSigningDigest rebuilds the exact 32-byte digest that the compliance
// program verifies the issuer signature against (see vc_attestation_signing_digest in compliance.rs):
//
//	hash32("milon.identity.vc-attestation.v2",
//	    chain_id_le(8) || app_id(1) || subject.digest(20) || issuer.digest(20) ||
//	    issuer_key_id(1) || schema_len_le(2) || schema || serial_le(8) ||
//	    credential_hash(32) || expiry_tag(1) || expiry_le(8))
func vcAttestationSigningDigest(subject, issuer *crypto.Address, issuerKeyID uint8, credentialSchema string, serial uint64, credentialHash [32]byte, validUntilMs *uint64) [32]byte {
	chainID := make([]byte, 8)
	binary.LittleEndian.PutUint64(chainID, lib.GetChainId())

	schemaLen := make([]byte, 2)
	binary.LittleEndian.PutUint16(schemaLen, uint16(len(credentialSchema)))

	serialBytes := make([]byte, 8)
	binary.LittleEndian.PutUint64(serialBytes, serial)

	expiryTag := byte(0) // validUntilMs absent
	var expiryMs uint64
	if validUntilMs != nil {
		expiryTag = 1 // validUntilMs present
		expiryMs = *validUntilMs
	}

	expiry := make([]byte, 9)
	expiry[0] = expiryTag
	binary.LittleEndian.PutUint64(expiry[1:], expiryMs)

	return crypto.Hash32([]byte("milon.identity.vc-attestation.v2"),
		chainID,
		[]byte{0x04}, // identity app id
		subject.Bytes[:],
		issuer.Bytes[:],
		[]byte{issuerKeyID},
		schemaLen,
		[]byte(credentialSchema),
		serialBytes,
		credentialHash[:],
		expiry,
	)
}

// vcDisclosureEncode signs the v2 disclosure digest with the issuer key and returns an
// encoder for DiscloseVcAttestation. The subject submits the transaction; the issuer only
// signs the digest off chain.
func vcDisclosureEncode(subject, issuer *account, issuerKeyID uint8, credentialSchema string, serial uint64, credentialHash [32]byte, validUntilMs *uint64) func() (api.PackedInstruction, error) {
	digest := vcAttestationSigningDigest(subject.addr, issuer.addr, issuerKeyID, credentialSchema, serial, credentialHash, validUntilMs)
	issuerSignature := issuer.sk.SignEd25519(digest[:])
	attestation := gen.IdentitySignedAttestation{
		Issuer:           issuer.addr,
		IssuerKeyId:      issuerKeyID,
		CredentialSchema: credentialSchema,
		Serial:           serial,
		CredentialHash:   credentialHash,
		ValidUntilMs:     validUntilMs,
		IssuerSignature:  issuerSignature,
	}
	return gen.Identity.DiscloseVcAttestation.Args(subject.addr, attestation).Encode
}

// demoCompliance runs the minimal VC outcome flow: bob creates a personal DID, kycOrg signs
// a mocked off-chain credential, bob discloses the credential hash on chain, then the demo
// walks idempotent retry, serial conflict, serial replacement, withdrawal, restore, freeze,
// unfreeze, revocation through a serial and reissue with a new serial.
// It covers every compliance entry and every compliance view.
func demoCompliance(client *milon.Client, kycOrg, bob, otherOrg *account) {
	fmt.Printf("\n================ 9.Compliance: create subject DID ================\n")

	bobDoc := gen.IdentityDidDocumentInput{
		Alias:     "Bob",
		DidType:   gen.IdentityDidType{Variant: "Personal"},
		KeyLabel:  strPtr("primary"),
		Services:  []gen.IdentityDidServiceInput{},
		AvatarUri: "https://bob.example.com/avatar.png",
	}

	submitIx(
		client,
		bob,
		"Create(bob)",
		gen.Identity.Create.Args(bob.addr, bob.addr, bobDoc).Encode,
	)

	// the attestation is addressed by credential_id, derived from (issuer, schema)
	credentialID := credentialIDFor(client, kycOrg, vcCredentialSchema)
	fmt.Printf("  credential id = %x\n", credentialID)

	viewLifecycle := func(what string) gen.IdentityVcLifecycle {
		lifecycle, err := milon.ViewValue(client, gen.Identity.VcLifecycle.Args(bob.addr, credentialID).Encode, gen.Identity.VcLifecycle.DecodeView)
		if err != nil {
			panic("failed to view VcLifecycle (" + what + "): " + err.Error())
		}
		fmt.Printf("  [view] VcLifecycle (%s) => %+v\n", what, lifecycle)
		return lifecycle
	}
	viewAttestation := func(what string) gen.IdentityVcAttestation {
		attestation, err := milon.ViewValue(client, gen.Identity.VcAttestation.Args(bob.addr, credentialID).Encode, gen.Identity.VcAttestation.DecodeView)
		if err != nil {
			panic("failed to view VcAttestation (" + what + "): " + err.Error())
		}
		fmt.Printf("  [view] VcAttestation (%s) => %+v\n", what, attestation)
		return attestation
	}
	hasValid := func(what string) bool {
		valid, err := milon.ViewValue(client, gen.Identity.HasValidCredential.Args(bob.addr, credentialID).Encode, gen.Identity.HasValidCredential.DecodeView)
		if err != nil {
			panic("failed to view HasValidCredential (" + what + "): " + err.Error())
		}
		fmt.Printf("  [view] HasValidCredential (%s) => %+v\n", what, valid)
		return valid
	}
	assertDisclosedIDs := func(what string, expected int) {
		ids, err := milon.ViewValue(client, gen.Identity.DisclosedCredentialIds.Args(bob.addr).Encode, gen.Identity.DisclosedCredentialIds.DecodeView)
		if err != nil {
			panic("failed to view DisclosedCredentialIds (" + what + "): " + err.Error())
		}
		fmt.Printf("  [view] DisclosedCredentialIds (%s) => %+v\n", what, ids)
		if len(ids) != expected {
			panic(fmt.Sprintf("unexpected DisclosedCredentialIds length (%s): got %d want %d", what, len(ids), expected))
		}
		for _, raw := range ids {
			id, ok := raw.([]byte)
			if !ok || !bytes.Equal(id, credentialID) {
				panic(fmt.Sprintf("unexpected disclosed credential id (%s): %T %v", what, raw, raw))
			}
		}
	}
	viewDisclosedVcs := func(what string) []gen.IdentityDisclosedVcSummary {
		summaries, err := milon.ViewValue(client, gen.Identity.DisclosedVcs.Args(bob.addr, 0, 10).Encode, gen.Identity.DisclosedVcs.DecodeView)
		if err != nil {
			panic("failed to view DisclosedVcs (" + what + "): " + err.Error())
		}
		fmt.Printf("  [view] DisclosedVcs (%s) => %+v\n", what, summaries)
		return summaries
	}
	assertSingleDisclosedVc := func(what string, serial uint64, hash [32]byte, validUntil uint64, status string, valid bool) {
		summaries := viewDisclosedVcs(what)
		if len(summaries) != 1 {
			panic(fmt.Sprintf("unexpected DisclosedVcs length (%s): got %d want 1", what, len(summaries)))
		}
		s := summaries[0]
		id, ok := s.CredentialId.([]byte)
		if !ok || !bytes.Equal(id, credentialID) {
			panic(fmt.Sprintf("unexpected DisclosedVcs credential id (%s): %T %v", what, s.CredentialId, s.CredentialId))
		}
		if s.Serial != serial ||
			s.IssuerKeyId != 0 ||
			s.Definition == nil || s.Definition.Issuer == nil || *s.Definition.Issuer != *kycOrg.addr || s.Definition.CredentialSchema != vcCredentialSchema ||
			s.CredentialHash != hash ||
			s.ValidUntilMs == nil || *s.ValidUntilMs != validUntil ||
			s.Status.Variant != status ||
			s.IsValid != valid {
			panic(fmt.Sprintf("unexpected DisclosedVcs summary (%s): %+v", what, s))
		}
	}
	assertNoDisclosedVcs := func(what string) {
		if summaries := viewDisclosedVcs(what); len(summaries) != 0 {
			panic(fmt.Sprintf("expected no DisclosedVcs (%s): %+v", what, summaries))
		}
	}

	fmt.Printf("\n================ 10.Compliance: disclose_vc_attestation ================\n")

	// the mock VC document is hashed off chain: the document itself is never seen on chain
	firstDocument := []byte(`{"type":"KycLevel2","subject":"Bob","country":"SG","verified":true}`)
	firstHash := blake3.Sum256(firstDocument)
	firstSerial := uint64(1)
	firstValidUntil := uint64(time.Now().Add(72 * time.Hour).UnixMilli())

	// kycOrg signs the v2 digest with its DID key 0 (created in the credential definition demo)
	submitIx(
		client,
		bob,
		"DiscloseVcAttestation(serial=1)",
		vcDisclosureEncode(bob, kycOrg, 0, vcCredentialSchema, firstSerial, firstHash, &firstValidUntil),
	)

	firstAttestation := viewAttestation("after serial=1")
	if firstAttestation.Serial != firstSerial ||
		firstAttestation.IssuerKeyId != 0 ||
		firstAttestation.CredentialHash != firstHash ||
		firstAttestation.ValidUntilMs == nil || *firstAttestation.ValidUntilMs != firstValidUntil ||
		firstAttestation.Status.Variant != "Active" ||
		firstAttestation.DisclosedAtMs == 0 {
		panic(fmt.Sprintf("unexpected VcAttestation after serial=1: %+v", firstAttestation))
	}

	firstDisclosedAt := firstAttestation.DisclosedAtMs

	lifecycle := viewLifecycle("after serial=1")
	if lifecycle.LastSerial != firstSerial ||
		lifecycle.ClosedThrough != 0 ||
		lifecycle.Frozen ||
		lifecycle.Publication.Variant != "Disclosed" ||
		!lifecycle.IsValid {
		panic(fmt.Sprintf("unexpected VcLifecycle after serial=1: %+v", lifecycle))
	}

	if !hasValid("after serial=1") {
		panic("bob should hold a valid VC after serial=1")
	}

	assertDisclosedIDs("after serial=1", 1)

	assertSingleDisclosedVc("after serial=1", firstSerial, firstHash, firstValidUntil, "Active", true)

	fmt.Printf("\n================ 11.Compliance: repeated disclose_vc_attestation is idempotent ================\n")

	// an exactly repeated disclose_vc_attestation succeeds without writing any state
	submitIx(
		client,
		bob,
		"DiscloseVcAttestation(serial=1 repeat)",
		vcDisclosureEncode(bob, kycOrg, 0, vcCredentialSchema, firstSerial, firstHash, &firstValidUntil),
	)

	repeatedAttestation := viewAttestation("after repeat")
	if repeatedAttestation.Serial != firstSerial ||
		repeatedAttestation.CredentialHash != firstHash ||
		repeatedAttestation.Status.Variant != "Active" ||
		repeatedAttestation.DisclosedAtMs != firstDisclosedAt {
		panic(fmt.Sprintf("unexpected VcAttestation after repeat: %+v", repeatedAttestation))
	}

	repeatLifecycle := viewLifecycle("after repeat")
	if repeatLifecycle.LastSerial != firstSerial ||
		repeatLifecycle.ClosedThrough != 0 ||
		repeatLifecycle.Frozen ||
		repeatLifecycle.Publication.Variant != "Disclosed" ||
		!repeatLifecycle.IsValid {
		panic(fmt.Sprintf("unexpected VcLifecycle after repeat: %+v", repeatLifecycle))
	}

	if !hasValid("after repeat") {
		panic("bob should still hold a valid VC after repeat")
	}

	assertDisclosedIDs("after repeat", 1)

	assertSingleDisclosedVc("after repeat", firstSerial, firstHash, firstValidUntil, "Active", true)

	fmt.Printf("\n================ 12.Compliance: same serial cannot overwrite disclosed content ================\n")

	// reusing the current serial with different content is rejected as a serial conflict
	conflictDocument := []byte(`{"type":"KycLevel2","subject":"Bob","country":"SG","verified":false}`)
	conflictHash := blake3.Sum256(conflictDocument)
	expectOnChainError(
		client,
		bob,
		"DiscloseVcAttestation(serial=1, changed content)",
		vcDisclosureEncode(bob, kycOrg, 0, vcCredentialSchema, firstSerial, conflictHash, &firstValidUntil),
	)

	afterConflict := viewAttestation("after serial conflict")
	if afterConflict.Serial != firstSerial ||
		afterConflict.CredentialHash != firstHash ||
		afterConflict.Status.Variant != "Active" ||
		afterConflict.DisclosedAtMs != firstDisclosedAt {
		panic(fmt.Sprintf("unexpected VcAttestation after serial conflict: %+v", afterConflict))
	}

	fmt.Printf("\n================ 13.Compliance: next serial replaces disclosed credential ================\n")

	secondDocument := []byte(`{"type":"KycLevel2","subject":"Bob","country":"SG","tier":"gold","verified":true}`)
	secondHash := blake3.Sum256(secondDocument)
	secondSerial := uint64(2)
	secondValidUntil := uint64(time.Now().Add(96 * time.Hour).UnixMilli())

	submitIx(
		client,
		bob,
		"DiscloseVcAttestation(serial=2)",
		vcDisclosureEncode(bob, kycOrg, 0, vcCredentialSchema, secondSerial, secondHash, &secondValidUntil),
	)

	secondAttestation := viewAttestation("after serial=2")
	if secondAttestation.Serial != secondSerial ||
		secondAttestation.IssuerKeyId != 0 ||
		secondAttestation.CredentialHash != secondHash ||
		secondAttestation.ValidUntilMs == nil || *secondAttestation.ValidUntilMs != secondValidUntil ||
		secondAttestation.Status.Variant != "Active" ||
		secondAttestation.DisclosedAtMs == 0 {
		panic(fmt.Sprintf("unexpected VcAttestation after serial=2: %+v", secondAttestation))
	}

	lifecycle = viewLifecycle("after serial=2")
	if lifecycle.LastSerial != secondSerial ||
		lifecycle.ClosedThrough != 1 ||
		lifecycle.Frozen ||
		lifecycle.Publication.Variant != "Disclosed" ||
		!lifecycle.IsValid {
		panic(fmt.Sprintf("unexpected VcLifecycle after serial=2: %+v", lifecycle))
	}

	if !hasValid("after serial=2") {
		panic("bob should hold a valid VC after serial=2")
	}

	assertDisclosedIDs("after serial=2", 1)

	assertSingleDisclosedVc("after serial=2", secondSerial, secondHash, secondValidUntil, "Active", true)

	// the replaced serial is closed now and can never be disclosed again
	expectOnChainError(
		client,
		bob,
		"DiscloseVcAttestation(serial=1 after serial=2)",
		vcDisclosureEncode(bob, kycOrg, 0, vcCredentialSchema, firstSerial, firstHash, &firstValidUntil),
	)

	fmt.Printf("\n================ 14.Compliance: remove_vc_disclosure ================\n")

	// remove only withdraws the public disclosure; the record stays on chain as Withdrawn
	submitIx(
		client,
		bob,
		"RemoveVcDisclosure",
		gen.Identity.RemoveVcDisclosure.Args(bob.addr, credentialID).Encode,
	)

	lifecycle = viewLifecycle("after remove_vc_disclosure")
	if lifecycle.LastSerial != secondSerial ||
		lifecycle.ClosedThrough != 1 ||
		lifecycle.Frozen ||
		lifecycle.Publication.Variant != "Withdrawn" ||
		lifecycle.IsValid {
		panic(fmt.Sprintf("unexpected VcLifecycle after remove_vc_disclosure: %+v", lifecycle))
	}
	if hasValid("after remove_vc_disclosure") {
		panic("a withdrawn VC must not be valid")
	}

	assertDisclosedIDs("after remove_vc_disclosure", 0)

	assertNoDisclosedVcs("after remove_vc_disclosure")

	expectViewFail(
		client,
		"VcAttestation (withdrawn)",
		gen.Identity.VcAttestation.Args(bob.addr, credentialID).Encode,
		gen.Identity.VcAttestation.DecodeView,
	)

	expectOnChainError(
		client,
		bob,
		"RemoveVcDisclosure(repeat)",
		gen.Identity.RemoveVcDisclosure.Args(bob.addr, credentialID).Encode,
	)

	fmt.Printf("\n================ 15.Compliance: restore disclose_vc_attestation ================\n")

	// re-disclosing the withdrawn serial with identical content restores the publication
	submitIx(
		client,
		bob,
		"DiscloseVcAttestation(serial=2 restore)",
		vcDisclosureEncode(bob, kycOrg, 0, vcCredentialSchema, secondSerial, secondHash, &secondValidUntil),
	)

	restoredAttestation := viewAttestation("after restore")
	if restoredAttestation.Serial != secondSerial ||
		restoredAttestation.CredentialHash != secondHash ||
		restoredAttestation.ValidUntilMs == nil || *restoredAttestation.ValidUntilMs != secondValidUntil ||
		restoredAttestation.Status.Variant != "Active" ||
		restoredAttestation.DisclosedAtMs < secondAttestation.DisclosedAtMs {
		panic(fmt.Sprintf("unexpected VcAttestation after restore: %+v", restoredAttestation))
	}

	lifecycle = viewLifecycle("after restore")
	if lifecycle.LastSerial != secondSerial ||
		lifecycle.ClosedThrough != 1 ||
		lifecycle.Frozen ||
		lifecycle.Publication.Variant != "Disclosed" ||
		!lifecycle.IsValid {
		panic(fmt.Sprintf("unexpected VcLifecycle after restore: %+v", lifecycle))
	}

	if !hasValid("after restore") {
		panic("bob should hold a valid VC after restore")
	}

	assertDisclosedIDs("after restore", 1)

	assertSingleDisclosedVc("after restore", secondSerial, secondHash, secondValidUntil, "Active", true)

	fmt.Printf("\n================ 16.Compliance: freeze_vc_attestation ================\n")

	// only the issuer can freeze; freezing keeps the publication and index intact
	submitIx(
		client,
		kycOrg, "FreezeVcAttestation",
		gen.Identity.FreezeVcAttestation.Args(kycOrg.addr, bob.addr, credentialID).Encode,
	)

	lifecycle = viewLifecycle("after freeze")
	if lifecycle.LastSerial != secondSerial ||
		lifecycle.ClosedThrough != 1 ||
		!lifecycle.Frozen ||
		lifecycle.Publication.Variant != "Disclosed" ||
		lifecycle.IsValid {
		panic(fmt.Sprintf("unexpected VcLifecycle after freeze: %+v", lifecycle))
	}

	frozenAttestation := viewAttestation("after freeze")
	if frozenAttestation.Serial != secondSerial ||
		frozenAttestation.CredentialHash != secondHash ||
		frozenAttestation.Status.Variant != "Frozen" {
		panic(fmt.Sprintf("unexpected VcAttestation after freeze: %+v", frozenAttestation))
	}

	if hasValid("after freeze") {
		panic("a frozen VC must not be valid")
	}

	assertDisclosedIDs("after freeze", 1)

	assertSingleDisclosedVc("after freeze", secondSerial, secondHash, secondValidUntil, "Frozen", false)

	expectOnChainError(
		client,
		kycOrg,
		"FreezeVcAttestation(repeat)",
		gen.Identity.FreezeVcAttestation.Args(kycOrg.addr, bob.addr, credentialID).Encode,
	)

	expectOnChainError(
		client,
		bob,
		"DiscloseVcAttestation(serial=2 while frozen)",
		vcDisclosureEncode(bob, kycOrg, 0, vcCredentialSchema, secondSerial, secondHash, &secondValidUntil),
	)

	expectOnChainError(
		client,
		otherOrg,
		"FreezeVcAttestation(non-issuer)",
		gen.Identity.FreezeVcAttestation.Args(otherOrg.addr, bob.addr, credentialID).Encode,
	)

	fmt.Printf("\n================ 17.Compliance: unfreeze_vc_attestation ================\n")

	// only the issuer can unfreeze; unfreezing restores validity without touching the index
	submitIx(
		client,
		kycOrg,
		"UnfreezeVcAttestation",
		gen.Identity.UnfreezeVcAttestation.Args(kycOrg.addr, bob.addr, credentialID).Encode,
	)

	lifecycle = viewLifecycle("after unfreeze")
	if lifecycle.LastSerial != secondSerial ||
		lifecycle.ClosedThrough != 1 ||
		lifecycle.Frozen ||
		lifecycle.Publication.Variant != "Disclosed" ||
		!lifecycle.IsValid {
		panic(fmt.Sprintf("unexpected VcLifecycle after unfreeze: %+v", lifecycle))
	}

	unfrozenAttestation := viewAttestation("after unfreeze")
	if unfrozenAttestation.Serial != secondSerial ||
		unfrozenAttestation.CredentialHash != secondHash ||
		unfrozenAttestation.Status.Variant != "Active" {
		panic(fmt.Sprintf("unexpected VcAttestation after unfreeze: %+v", unfrozenAttestation))
	}

	if !hasValid("after unfreeze") {
		panic("the unfrozen VC should be valid again")
	}

	assertDisclosedIDs("after unfreeze", 1)

	assertSingleDisclosedVc("after unfreeze", secondSerial, secondHash, secondValidUntil, "Active", true)

	expectOnChainError(
		client,
		kycOrg,
		"UnfreezeVcAttestation(repeat)",
		gen.Identity.UnfreezeVcAttestation.Args(kycOrg.addr, bob.addr, credentialID).Encode,
	)

	fmt.Printf("\n================ 18.Compliance: revoke_vc_through ================\n")

	// only the issuer can revoke; revoking through serial 2 closes the record and clears the index
	submitIx(
		client,
		kycOrg,
		"RevokeVcThrough(through=2)",
		gen.Identity.RevokeVcThrough.Args(kycOrg.addr, bob.addr, credentialID, secondSerial).Encode,
	)

	lifecycle = viewLifecycle("after revoke through 2")
	if lifecycle.LastSerial != secondSerial ||
		lifecycle.ClosedThrough != secondSerial ||
		lifecycle.Frozen ||
		lifecycle.Publication.Variant != "Closed" ||
		lifecycle.IsValid {
		panic(fmt.Sprintf("unexpected VcLifecycle after revoke through 2: %+v", lifecycle))
	}

	if hasValid("after revoke through 2") {
		panic("a revoked VC must not be valid")
	}

	assertDisclosedIDs("after revoke through 2", 0)

	assertNoDisclosedVcs("after revoke through 2")

	expectViewFail(
		client,
		"VcAttestation (revoked)",
		gen.Identity.VcAttestation.Args(bob.addr, credentialID).Encode,
		gen.Identity.VcAttestation.DecodeView,
	)

	// repeating the same through_serial or a lagging one is an idempotent no-op
	submitIx(
		client,
		kycOrg,
		"RevokeVcThrough(through=2 repeat)",
		gen.Identity.RevokeVcThrough.Args(kycOrg.addr, bob.addr, credentialID, secondSerial).Encode,
	)

	submitIx(
		client,
		kycOrg,
		"RevokeVcThrough(through=1 lagging)",
		gen.Identity.RevokeVcThrough.Args(kycOrg.addr, bob.addr, credentialID, firstSerial).Encode,
	)

	lifecycle = viewLifecycle("after idempotent revoke")
	if lifecycle.LastSerial != secondSerial ||
		lifecycle.ClosedThrough != secondSerial ||
		lifecycle.Frozen ||
		lifecycle.Publication.Variant != "Closed" ||
		lifecycle.IsValid {
		panic(fmt.Sprintf("unexpected VcLifecycle after idempotent revoke: %+v", lifecycle))
	}

	fmt.Printf("\n================ 19.Compliance: revoked serials stay closed, new serial reissues ================\n")

	// a revoked serial can never be disclosed again
	expectOnChainError(
		client,
		bob,
		"DiscloseVcAttestation(serial=2 after revoke)",
		vcDisclosureEncode(bob, kycOrg, 0, vcCredentialSchema, secondSerial, secondHash, &secondValidUntil),
	)

	// issuing a higher serial reopens the credential with fresh content
	thirdDocument := []byte(`{"type":"KycLevel2","subject":"Bob","country":"SG","tier":"platinum","reissued":true}`)
	thirdHash := blake3.Sum256(thirdDocument)
	thirdSerial := uint64(3)
	thirdValidUntil := uint64(time.Now().Add(120 * time.Hour).UnixMilli())

	submitIx(
		client,
		bob,
		"DiscloseVcAttestation(serial=3 reissued)",
		vcDisclosureEncode(bob, kycOrg, 0, vcCredentialSchema, thirdSerial, thirdHash, &thirdValidUntil),
	)

	reissuedAttestation := viewAttestation("after serial=3")
	if reissuedAttestation.Serial != thirdSerial ||
		reissuedAttestation.IssuerKeyId != 0 ||
		reissuedAttestation.CredentialHash != thirdHash ||
		reissuedAttestation.ValidUntilMs == nil || *reissuedAttestation.ValidUntilMs != thirdValidUntil ||
		reissuedAttestation.Status.Variant != "Active" ||
		reissuedAttestation.DisclosedAtMs == 0 {
		panic(fmt.Sprintf("unexpected VcAttestation after serial=3: %+v", reissuedAttestation))
	}

	lifecycle = viewLifecycle("after serial=3")
	if lifecycle.LastSerial != thirdSerial ||
		lifecycle.ClosedThrough != secondSerial ||
		lifecycle.Frozen ||
		lifecycle.Publication.Variant != "Disclosed" ||
		!lifecycle.IsValid {
		panic(fmt.Sprintf("unexpected VcLifecycle after serial=3: %+v", lifecycle))
	}

	if !hasValid("after serial=3") {
		panic("bob should hold a valid VC after serial=3")
	}

	assertDisclosedIDs("after serial=3", 1)

	assertSingleDisclosedVc("after serial=3", thirdSerial, thirdHash, thirdValidUntil, "Active", true)
}
