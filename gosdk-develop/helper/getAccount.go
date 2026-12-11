package helper

import (
	"fmt"
	"github.com/milon-labs/milon-go-sdk"
)

// DisplayGetAccount prints the account view resolved from a relaxed address.
func DisplayGetAccount(client *milon.Client, accountRelaxed any) error {
	fmt.Printf("\n================ Display GetAccount ================\n\n")

	getAccountResult, err := client.GetAccount(accountRelaxed)
	if err != nil {
		return fmt.Errorf("failed to get account: %w", err)
	}

	fmt.Printf("Address : %v \n", getAccountResult.BodyAccountView.Address)
	fmt.Printf("Threshold : %v \n", getAccountResult.BodyAccountView.Threshold)
	for _, signer := range getAccountResult.BodyAccountView.Signers {
		pk, err := signer.Identity.ToPublicKey()
		if err != nil {
			return fmt.Errorf("failed to decode identity of signer %d: %w", signer.Index, err)
		}
		fmt.Printf("Signer : index=%d weight=%d identity=%s(%v) \n", signer.Index, signer.Weight, signer.Identity.Variant, pk.ToBase58())
	}

	fmt.Printf("\n================ Display GetAccount ================\n")
	return nil
}
