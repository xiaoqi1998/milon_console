package main

import (
	"fmt"

	"github.com/milon-labs/milon-go-sdk"
	"github.com/milon-labs/milon-go-sdk/api"
	"github.com/milon-labs/milon-go-sdk/crypto"
	"github.com/milon-labs/milon-go-sdk/gen"
	"github.com/milon-labs/milon-go-sdk/lib"
)

func main() {
	example(milon.DevNet)
}

// account combines a signing key pair with its derived address.
type account struct {
	sk   *crypto.ClassicalSecretKey
	pk   *crypto.PublicKey
	addr *crypto.Address
}

func newAccount() *account {
	sk := crypto.AsClassicalSecretKey(crypto.NewPureClassicalSecretKey())
	pk := sk.Ed25519Public()
	addr, err := crypto.NewAddressFromPublicKey(pk)
	if err != nil {
		panic("failed to derive address from public key: " + err.Error())
	}
	return &account{sk: sk, pk: pk, addr: addr}
}

func strPtr(s string) *string { return &s }

func example(networkConfig milon.Network) {
	client := milon.MustNewClient(networkConfig)

	// alice: the personal DID used by the DID document demo.
	alice := newAccount()
	// kycOrg: an organization DID that declares credential schemas and issues VCs
	// in the compliance demo.
	kycOrg := newAccount()
	// bob: the subject of the VC in the compliance demo.
	bob := newAccount()
	// otherOrg: an unrelated account used to show only the issuer can freeze a VC.
	otherOrg := newAccount()

	fmt.Printf("alice    = %v\nkycOrg   = %v\nbob      = %v\notherOrg = %v\n", alice.addr, kycOrg.addr, bob.addr, otherOrg.addr)

	fmt.Printf("\n================ 0.Fund test accounts ================\n")
	for _, acc := range []*account{alice, kycOrg, bob, otherOrg} {
		if err := client.ClaimFaucet(acc.sk, acc.addr, lib.PubKeySignatureMode{PublicKey: *acc.pk}); err != nil {
			panic("failed to ClaimFaucet: " + err.Error())
		}
		balance, err := client.BalanceOf(acc.addr)
		if err != nil {
			panic("failed to get balance: " + err.Error())
		}
		fmt.Printf("  %v MIL: %d\n", acc.addr, balance)
	}

	demoDid(client, alice)
	demoCredentialDefinitions(client, kycOrg)
	demoCompliance(client, kycOrg, bob, otherOrg)

	fmt.Printf("\nidentity demo finished: did / credential_definition / compliance all covered.\n")
}

// submitIx builds and submits a single-instruction transaction signed and paid by signer.
func submitIx(client *milon.Client, signer *account, what string, encode func() (api.PackedInstruction, error)) {
	wire, err := encode()
	if err != nil {
		panic("failed to encode " + what + ": " + err.Error())
	}
	tx, err := lib.NewTransactionBuilder([]api.PackedInstruction{wire}).
		WithPayer(signer.addr).
		AddIxesSig(*signer.addr, signer.sk, []uint8{0}, true, lib.PubKeySignatureMode{PublicKey: *signer.pk}).
		Build()
	if err != nil {
		panic("failed to build and sign " + what + ": " + err.Error())
	}
	txHistory, err := client.SubmitAndWait(tx)
	if err != nil {
		panic("failed to submit and wait (" + what + "): " + err.Error())
	}
	fmt.Printf("  [tx] %s ok, hash: %s, gas charged: %d\n", what, tx.TxHash(), txHistory.Receipt.GasCharged)
}

// submitIxWithExtraSigner is like submitIx but also adds an instruction signature from
// key, which is required when an AnySigner argument refers to key's address.
func submitIxWithExtraSigner(client *milon.Client, signer, key *account, what string, encode func() (api.PackedInstruction, error)) {
	wire, err := encode()
	if err != nil {
		panic("failed to encode " + what + ": " + err.Error())
	}
	tx, err := lib.NewTransactionBuilder([]api.PackedInstruction{wire}).
		WithPayer(signer.addr).
		AddIxesSig(*signer.addr, signer.sk, []uint8{0}, true, lib.PubKeySignatureMode{PublicKey: *signer.pk}).
		AddIxesSig(*key.addr, key.sk, []uint8{0}, false, lib.PubKeySignatureMode{PublicKey: *key.pk}).
		Build()
	if err != nil {
		panic("failed to build and sign " + what + ": " + err.Error())
	}
	txHistory, err := client.SubmitAndWait(tx)
	if err != nil {
		panic("failed to submit and wait (" + what + "): " + err.Error())
	}
	fmt.Printf("  [tx] %s ok, hash: %s, gas charged: %d\n", what, tx.TxHash(), txHistory.Receipt.GasCharged)
}

// credentialIDFor derives the deterministic 16-byte credential id of (issuer, schema)
// through the on-chain CredentialId view.
func credentialIDFor(client *milon.Client, issuer *account, schema string) []byte {
	raw, err := milon.ViewValue(client, gen.Identity.CredentialId.Args(issuer.addr, schema).Encode, gen.Identity.CredentialId.DecodeView)
	if err != nil {
		panic("failed to view CredentialId(" + schema + "): " + err.Error())
	}
	id, ok := raw.([]byte)
	if !ok || len(id) != 16 {
		panic(fmt.Sprintf("unexpected credential id for %q: %T %v", schema, raw, raw))
	}
	return id
}

// expectOnChainError submits an instruction that is expected to fail and prints the
// error instead of panicking so the demo can continue. Nodes simulate the transaction
// at submission time, so deterministic failures (e.g. DuplicateCredentialSchema) are
// rejected by SubmitTx itself; non-deterministic failures surface in the receipt status.
func expectOnChainError(client *milon.Client, signer *account, what string, encode func() (api.PackedInstruction, error)) {
	wire, err := encode()
	if err != nil {
		panic("failed to encode " + what + ": " + err.Error())
	}
	tx, err := lib.NewTransactionBuilder([]api.PackedInstruction{wire}).
		WithPayer(signer.addr).
		AddIxesSig(*signer.addr, signer.sk, []uint8{0}, true, lib.PubKeySignatureMode{PublicKey: *signer.pk}).
		Build()
	if err != nil {
		panic("failed to build and sign " + what + ": " + err.Error())
	}
	if _, err = client.SubmitTx(tx); err != nil {
		fmt.Printf("  [tx] %s rejected as expected: %v\n", what, err)
		return
	}
	result, err := client.WaitForTransaction(tx.TxHash())
	if err != nil {
		panic("failed to wait for " + what + ": " + err.Error())
	}
	if result.BodyTxHistory.Receipt.State == api.TxStateSuccess {
		panic("expected " + what + " to fail on chain, but it succeeded")
	}
	code := uint16(0)
	if result.BodyTxHistory.Receipt.Error != nil {
		code = *result.BodyTxHistory.Receipt.Error
	}
	fmt.Printf("  [tx] %s rejected as expected, on-chain error code = %d\n", what, code)
}

// expectViewFail asserts that a view fails, for example because the resource does not
// exist. On-chain failures are serialized into the response body and surface at decode
// time.
func expectViewFail[T any](client *milon.Client, what string, encode func() (api.PackedInstruction, error), decode func([]byte) (T, error)) {
	if _, err := milon.ViewValue(client, encode, decode); err != nil {
		fmt.Printf("  [view] %s failed as expected: %v\n", what, err)
		return
	}
	panic("expected view " + what + " to fail, but it succeeded")
}
