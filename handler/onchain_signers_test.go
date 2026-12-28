package handler

import (
	"bytes"
	"testing"

	"github.com/milon-labs/milon-go-sdk/crypto"
	"github.com/milon-labs/milon-go-sdk/gen"
	"github.com/milon-labs/milon-go-sdk/provider"
)

func TestUpdatedFlowEncoding(t *testing.T) {
	_, mc := newDeriveHandler(t)
	addr := (&crypto.Address{}).ToBase58()
	transferable := true
	doc := buildDidDocInput("Personal", "Alice", nil, "")
	for _, item := range []struct {
		app, method string
		args        provider.Args
	}{
		{"identity", "Create", provider.Args{"subject": addr, "key": addr, "doc": doc}},
		{"sftoken", "CreateClass", sftClassArgs(addr, addr, &sftFlowSlotOptions{IsTransferable: &transferable})},
		{"sftoken", "Issue", sftIssueArgs(addr, addr, 1, sftFlowDistribution{To: addr, Amount: 1})},
	} {
		if _, err := encodeWithCoercion(mc.GetAllPd()[item.app], item.method, item.args); err != nil {
			t.Errorf("%s.%s: %v", item.app, item.method, err)
		}
	}
}

func TestOnchainSignerKeys(t *testing.T) {
	ed := [32]byte{1}
	sec := bytes.Repeat([]byte{2}, 33)
	keys := onchainSignerKeys([]gen.AccountSignerInfo{
		{Index: 7, Identity: gen.AccountSignerIdentity{Variant: "Ed25519", Fields: []any{ed}}},
		{Index: 2, Identity: gen.AccountSignerIdentity{Variant: "Secp256k1", Fields: []any{sec}}},
	})
	if len(keys) != 2 || keys[7] != (&crypto.PublicKey{Bytes: ed[:]}).ToBase58() ||
		keys[2] != (&crypto.PublicKey{Bytes: sec}).ToBase58() {
		t.Fatalf("unexpected signer keys: %v", keys)
	}
}
