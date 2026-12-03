// voteinit_probe 计算 account.VoteInit 的 intent_hash 与 proposal wire。
//
// MIP-25：intent_hash = vote_batch_hash(全部执行指令的 ix hash, 再喂一遍 auth_bit 命中的 ix hash)。
// 这里以「重放 account.EnsureAccount(自己)」作为待重放指令，幂等无害。
package main

import (
	"encoding/hex"
	"flag"
	"fmt"
	"os"

	milon "github.com/milon-labs/milon-go-sdk"
	"github.com/milon-labs/milon-go-sdk/api"
	"github.com/milon-labs/milon-go-sdk/crypto"
	"github.com/milon-labs/milon-go-sdk/gen"
	"github.com/milon-labs/milon-go-sdk/lib"
)

func main() {
	pkArg := flag.String("pk", "", "owner 公钥（hex 或 base58）")
	ownerArg := flag.String("owner", "", "owner 地址（base58）")
	chainID := flag.Uint64("chain", 900000001, "chain id（devnet=900000001）")
	flag.Parse()

	if *pkArg == "" || *ownerArg == "" {
		fmt.Fprintln(os.Stderr, "usage: voteinit_probe -pk <pubkey> -owner <address> [-chain 900000001]")
		os.Exit(2)
	}

	// ix hash 里带 chain id，必须先设置
	lib.SetChainId(*chainID)
	// 绑定 IDL（gen 包的 PDA 需要 client 初始化后才有 binding）
	_, _ = milon.NewClient(milon.DevNet)

	owner, err := crypto.NewAddressFromRelaxed(*ownerArg)
	if err != nil {
		panic("bad owner address: " + err.Error())
	}
	pk, err := crypto.NewPublicKeyFromStringRelaxed(*pkArg)
	if err != nil {
		panic("bad public key: " + err.Error())
	}
	// 自校验：公钥派生地址必须等于 owner
	derived, err := crypto.NewAddressFromPublicKey(pk)
	if err != nil {
		panic("derive address failed: " + err.Error())
	}
	if derived.String() != owner.String() {
		panic(fmt.Sprintf("pubkey derives %s, expected %s", derived, owner))
	}

	// 1. 待重放的业务指令：account.EnsureAccount(自己)，幂等
	innerWire, err := gen.Account.EnsureAccount.Args(pk).Encode()
	if err != nil {
		panic("encode EnsureAccount: " + err.Error())
	}

	// 2. 取 ix hash（= blake3(root||IX_HASH_DOMAIN||chainId||wire)）
	ixHash := lib.NewTransactionBuilder([]api.PackedInstruction{innerWire}).Tx().IxHashes()[0]

	// 3. 门控位图：只签 ix0
	authBit, err := lib.AuthIx(0)
	if err != nil {
		panic("build auth bit: " + err.Error())
	}
	intentHash := lib.VoteBatchHash(authBit, []api.TxHash{ixHash})

	proposal := gen.AccountVoteProposal{
		Instructions: [][]byte{innerWire},
		AuthBit:      authBit.Raw(),
	}
	voteInitWire, err := gen.Account.VoteInit.Args(owner, intentHash, proposal).Encode()
	if err != nil {
		panic("encode VoteInit: " + err.Error())
	}

	fmt.Printf("owner=%s\n", owner)
	fmt.Printf("inner_wire=%s\n", hex.EncodeToString(innerWire))
	fmt.Printf("ix_hash=%s\n", hex.EncodeToString(ixHash[:]))
	fmt.Printf("auth_bit=%d\n", authBit.Raw())
	fmt.Printf("intent_hash=%s\n", hex.EncodeToString(intentHash[:]))
	fmt.Printf("vote_init_wire=%s\n", hex.EncodeToString(voteInitWire))
	fmt.Printf("proposal_bytes=%d\n", len(innerWire)+9)
}
