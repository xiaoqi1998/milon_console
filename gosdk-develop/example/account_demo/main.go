package main

import (
	"fmt"

	"github.com/milon-labs/milon-go-sdk"
	"github.com/milon-labs/milon-go-sdk/api"
	"github.com/milon-labs/milon-go-sdk/crypto"
	"github.com/milon-labs/milon-go-sdk/gen"
	"github.com/milon-labs/milon-go-sdk/helper"
	"github.com/milon-labs/milon-go-sdk/lib"
)

func main() {
	example(milon.DevNet)
}

func example(networkConfig milon.Network) {
	client := milon.MustNewClient(networkConfig)

	// Create 4 signers: signerA/B/C/D as multisig participants.
	//
	// The chain requires post-quantum signatures for multisig authorization
	// (error 69 PqSignatureRequired), so the participants use FN-DSA-512 keys.
	// Classical Ed25519 keys are rejected with that error as soon as an
	// account grows beyond a single signer.
	signerA, pkA, err := crypto.NewFnDsa512SecretKey()
	if err != nil {
		panic("failed to generate signerA key:" + err.Error())
	}
	signerB, pkB, err := crypto.NewFnDsa512SecretKey()
	if err != nil {
		panic("failed to generate signerB key:" + err.Error())
	}
	// signerB 的私钥在本流程中不用于签名：它只被加入账户、随后在第 5 步
	// 被移除。保留私钥是为了完整演示「加入 → 使用 → 移除」的槽位生命周期。
	_ = signerB
	signerC, pkC, err := crypto.NewFnDsa512SecretKey()
	if err != nil {
		panic("failed to generate signerC key:" + err.Error())
	}
	signerD, pkD, err := crypto.NewFnDsa512SecretKey()
	if err != nil {
		panic("failed to generate signerD key:" + err.Error())
	}

	fmt.Printf("pkA = %v \n", pkA)
	fmt.Printf("pkB = %v \n", pkB)
	fmt.Printf("pkC = %v \n", pkC)
	fmt.Printf("pkD = %v \n\n", pkD)

	accountA, _ := crypto.NewAddressFromPublicKey(pkA)
	accountB, _ := crypto.NewAddressFromPublicKey(pkB)
	accountC, _ := crypto.NewAddressFromPublicKey(pkC)
	accountD, _ := crypto.NewAddressFromPublicKey(pkD)

	fmt.Printf("accountA = %v \n", accountA)
	fmt.Printf("accountB = %v \n", accountB)
	fmt.Printf("accountC = %v \n", accountC)
	fmt.Printf("accountD = %v \n\n", accountD)

	if err := client.ClaimFaucet(signerA, accountA, lib.PubKeySignatureMode{PublicKey: *pkA}); err != nil {
		panic("failed to ClaimFaucet MIL:" + err.Error())
	}

	fmt.Printf("\n================ 1.createAccount ================\n")

	createAccount(client, pkA, signerA)
	if err := helper.DisplayAccountGetListSigners(client, accountA); err != nil {
		panic(err)
	}

	fmt.Printf("\n================ 2.addSigner ================\n")
	addSigner(client, pkA, signerA, pkB)
	if err := helper.DisplayAccountGetListSigners(client, accountA); err != nil {
		panic(err)
	}

	fmt.Printf("\n================ 3.addSigners ================\n")
	addSigners(client, pkA, signerA, pkC, pkD)
	if err := helper.DisplayAccountGetListSigners(client, accountA); err != nil {
		panic(err)
	}

	fmt.Printf("\n================ 4.setThreshold ================\n")
	setThreshold(client, pkA, signerA, pkC, signerC)
	if err := helper.DisplayAccountGetListSigners(client, accountA); err != nil {
		panic(err)
	}

	fmt.Printf("\n================ 5.removeSigner ================\n")
	removeSigner(client, pkA, signerA, pkC, signerC, pkD, signerD)
	if err := helper.DisplayAccountGetListSigners(client, accountA); err != nil {
		panic(err)
	}

	fmt.Printf("\n================ 6.setSignerWeight ================\n")
	setSignerWeight(client, pkA, signerA, pkC, signerC, pkD, signerD)
	if err := helper.DisplayAccountGetListSigners(client, accountA); err != nil {
		panic(err)
	}
}

// createAccount 创建多签账户。账户此刻尚不存在，只能由付款方本人签名。
func createAccount(client *milon.Client, pkA *crypto.PublicKey, signerA crypto.SecretKeyer) {
	accountA, _ := crypto.NewAddressFromPublicKey(pkA)

	wire, err := gen.Account.Create.Args(pkA).Encode()
	if err != nil {
		panic("failed to encode Create instruction:" + err.Error())
	}

	tx, err := lib.NewTransactionBuilder([]api.PackedInstruction{wire}).WithPayer(accountA).
		AddPayerSig(*accountA, signerA, lib.PubKeySignatureMode{PublicKey: *pkA}).
		Build()
	if err != nil {
		panic("failed to build and sign transaction:" + err.Error())
	}

	submitAndWait(client, tx, "createAccount")
}

// addSigner 加入第二个签名者（权重 1）。
func addSigner(client *milon.Client, pkA *crypto.PublicKey, signerA crypto.SecretKeyer, pkB *crypto.PublicKey) {
	accountA, _ := crypto.NewAddressFromPublicKey(pkA)

	wire, err := gen.Account.AddSigner.Args(accountA, pkB, 1).Encode()
	if err != nil {
		panic("failed to encode AddSigner instruction:" + err.Error())
	}

	signSingleIx(client, accountA, signerA, pkA, wire, "addSigner")
}

// addSigners 一次加入两个签名者（权重 2 与 3），阈值 2。
//
// 槽位布局：0=signerA, 1=signerB, 2=signerC, 3=signerD。
func addSigners(client *milon.Client, pkA *crypto.PublicKey, signerA crypto.SecretKeyer, pkC *crypto.PublicKey, pkD *crypto.PublicKey) {
	accountA, _ := crypto.NewAddressFromPublicKey(pkA)

	wire, err := gen.Account.AddSigners.Args(accountA, []*crypto.PublicKey{pkC, pkD}, []byte{2, 3}, 2).Encode()
	if err != nil {
		panic("failed to encode AddSigners instruction:" + err.Error())
	}

	signSingleIx(client, accountA, signerA, pkA, wire, "addSigners")
}

// setThreshold 把阈值提到 5。
//
// 授权看的是「参与签名的权重之和 ≥ 当前阈值」，而不是新阈值：此时当前阈值
// 为 2（addSigners 设定），槽位 0（A，权重 1）+ 槽位 2（C，权重 2）合计
// 3 ≥ 2，故通过。新阈值 5 只约束之后的交易。
func setThreshold(client *milon.Client, pkA *crypto.PublicKey, signerA crypto.SecretKeyer, pkC *crypto.PublicKey, signerC crypto.SecretKeyer) {
	accountA, _ := crypto.NewAddressFromPublicKey(pkA)

	wire, err := gen.Account.SetThreshold.Args(accountA, 5).Encode()
	if err != nil {
		panic("failed to encode SetThreshold instruction:" + err.Error())
	}

	signMultisigIx(client, accountA, wire, "setThreshold",
		multisigSigner{sk: signerA, pk: pkA},
		multisigSigner{sk: signerC, pk: pkC},
	)
}

// removeSigner 移除槽位 1（signerB），阈值降到 6。
//
// 授权看的是「参与签名的权重之和 ≥ 当前阈值」（此时为 5）：A(1)+C(2)+D(3)
// 合计 6 ≥ 5，故三者都要签。
//
// 链端移除槽位后不会重排后续槽位号——位图由 0b1111 变 0b1101，C、D 仍在
// 槽位 2、3。签名时必须实时查槽位号，写死会在账户变化后签错槽位。
func removeSigner(client *milon.Client, pkA *crypto.PublicKey, signerA crypto.SecretKeyer, pkC *crypto.PublicKey, signerC crypto.SecretKeyer, pkD *crypto.PublicKey, signerD crypto.SecretKeyer) {
	accountA, _ := crypto.NewAddressFromPublicKey(pkA)

	wire, err := gen.Account.RemoveSigner.Args(accountA, 1, 6).Encode()
	if err != nil {
		panic("failed to encode RemoveSigner instruction:" + err.Error())
	}

	signMultisigIx(client, accountA, wire, "removeSigner",
		multisigSigner{sk: signerA, pk: pkA},
		multisigSigner{sk: signerC, pk: pkC},
		multisigSigner{sk: signerD, pk: pkD},
	)
}

// setSignerWeight 把槽位 0 的权重改为 5。
func setSignerWeight(client *milon.Client, pkA *crypto.PublicKey, signerA crypto.SecretKeyer, pkC *crypto.PublicKey, signerC crypto.SecretKeyer, pkD *crypto.PublicKey, signerD crypto.SecretKeyer) {
	accountA, _ := crypto.NewAddressFromPublicKey(pkA)

	wire, err := gen.Account.SetSignerWeight.Args(accountA, 0, 5).Encode()
	if err != nil {
		panic("failed to encode SetSignerWeight instruction:" + err.Error())
	}

	signMultisigIx(client, accountA, wire, "setSignerWeight",
		multisigSigner{sk: signerA, pk: pkA},
		multisigSigner{sk: signerC, pk: pkC},
		multisigSigner{sk: signerD, pk: pkD},
	)
}
