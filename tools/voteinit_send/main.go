// voteinit_send 以「多签账户 + 多个成员合并签名」的方式发起 account.VoteInit。
//
// 背景：链上 VoteInit 要求 owner 是多签账户（threshold > 1），且签名权重必须达到
// threshold。单签名模式（unified_payer_all）凑不齐权重，所以这里在一个
// TransactionSignatures 条目里塞多个成员签名（sigBit = 多个 bit）。
//
// 用法：
//
//	go run ./tools/voteinit_send -owner <地址> -owner-pk <hex> \
//	  -k0 <priv:pk> -k1 <priv:pk> ...
package main

import (
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"strings"

	milon "github.com/milon-labs/milon-go-sdk"
	"github.com/milon-labs/milon-go-sdk/api"
	"github.com/milon-labs/milon-go-sdk/crypto"
	"github.com/milon-labs/milon-go-sdk/gen"
	"github.com/milon-labs/milon-go-sdk/lib"
)

type member struct {
	sk crypto.ClassicalSecretKey
	pk crypto.PublicKey
}

func parseMember(spec string) (*member, error) {
	parts := strings.SplitN(strings.TrimSpace(spec), ":", 2)
	if len(parts) != 2 {
		return nil, fmt.Errorf("bad member spec %q, want priv:pk", spec)
	}
	m := &member{}
	if err := m.sk.FromStringRelaxed(parts[0]); err != nil {
		return nil, fmt.Errorf("bad private key: %w", err)
	}
	pk, err := crypto.NewPublicKeyFromStringRelaxed(parts[1])
	if err != nil {
		return nil, fmt.Errorf("bad public key: %w", err)
	}
	m.pk = *pk
	return m, nil
}

type memberFlag []*member

func (f *memberFlag) String() string { return fmt.Sprintf("%d members", len(*f)) }

func (f *memberFlag) Set(v string) error {
	m, err := parseMember(v)
	if err != nil {
		return err
	}
	*f = append(*f, m)
	return nil
}

func main() {
	ownerArg := flag.String("owner", "", "多签账户地址（base58）")
	ownerPkArg := flag.String("owner-pk", "", "多签账户 owner 公钥（hex/base58）")
	onlySim := flag.Bool("simulate", false, "只模拟，不上链")
	reverse := flag.Bool("reverse", false, "签名数组按 sigBit 降序排列（排查顺序语义用）")
	splitEntries := flag.Bool("split-entries", false, "每个成员各占一个 txSigs 条目（排查聚合方式用）")
	var members memberFlag
	flag.Var(&members, "k", "成员 priv:pk，按多签槽位顺序重复传")
	flag.Parse()

	if *ownerArg == "" || *ownerPkArg == "" || len(members) == 0 {
		fmt.Fprintln(os.Stderr, "usage: voteinit_send -owner <addr> -owner-pk <hex> -k <priv:pk> [-k ...] [-simulate]")
		os.Exit(2)
	}

	lib.SetChainId(milon.DevNet.ChainId)
	client, err := milon.NewClient(milon.DevNet)
	if err != nil {
		panic("create client: " + err.Error())
	}

	owner, err := crypto.NewAddressFromRelaxed(*ownerArg)
	if err != nil {
		panic("bad owner address: " + err.Error())
	}
	ownerPk, err := crypto.NewPublicKeyFromStringRelaxed(*ownerPkArg)
	if err != nil {
		panic("bad owner public key: " + err.Error())
	}

	// 1. 待重放指令：account.EnsureAccount(owner_pk)，幂等无害
	innerWire, err := gen.Account.EnsureAccount.Args(ownerPk).Encode()
	if err != nil {
		panic("encode EnsureAccount: " + err.Error())
	}

	// 2. ix hash 与 MIP-25 intent hash
	ixHash := lib.NewTransactionBuilder([]api.PackedInstruction{innerWire}).Tx().IxHashes()[0]
	gateBit, err := lib.AuthIx(0)
	if err != nil {
		panic("auth bit: " + err.Error())
	}
	intentHash := lib.VoteBatchHash(gateBit, []api.TxHash{ixHash})

	// 3. 编码 VoteInit
	proposal := gen.AccountVoteProposal{
		Instructions: [][]byte{innerWire},
		AuthBit:      gateBit.Raw(),
	}
	voteInitWire, err := gen.Account.VoteInit.Args(owner, intentHash, proposal).Encode()
	if err != nil {
		panic("encode VoteInit: " + err.Error())
	}

	fmt.Printf("owner=%s\n", owner)
	fmt.Printf("inner_wire=%s\n", hex.EncodeToString(innerWire))
	fmt.Printf("ix_hash=%s\n", hex.EncodeToString(ixHash[:]))
	fmt.Printf("intent_hash=%s\n", hex.EncodeToString(intentHash[:]))
	fmt.Printf("vote_init_wire=%s\n", hex.EncodeToString(voteInitWire))

	// 4. 组交易：payer = 多签账户（gas 从该账户扣）
	tx := lib.NewTransactionBuilder([]api.PackedInstruction{voteInitWire}).WithPayer(owner).Tx()
	txHash := tx.TxHash()

	// auth_bit = ix0 + payer(bit63)，成员签名共同覆盖这个范围
	authBit, err := lib.AuthIxAndPayer(0)
	if err != nil {
		panic("auth ix+payer: " + err.Error())
	}
	ixPart := []lib.IxHashItem{{Index: 0, Hash: ixHash}}

	var sigs []*lib.AccountSignature
	for idx, m := range members {
		derived := m.sk.Ed25519Public()
		fmt.Printf("member[%d] pk_b58=%s derived_b58=%s\n", idx, m.pk.ToBase58(), derived.ToBase58())
		sig, err := lib.Sign(*owner, &m.sk, authBit, txHash, ixPart,
			lib.MultisigKeySignatureMode{Index: uint8(idx), PublicKey: m.pk})
		if err != nil {
			panic(fmt.Sprintf("sign slot %d: %v", idx, err))
		}
		sigs = append(sigs, sig)
	}
	if *reverse {
		for i, j := 0, len(sigs)-1; i < j; i, j = i+1, j-1 {
			sigs[i], sigs[j] = sigs[j], sigs[i]
		}
	}
	// 从一个空的 auth-only 签名开始，按数组顺序逐个 AddMultisigKey，
	// 保证「签名数组顺序」与「sigBit 置位顺序」都是我们指定的排列。
	if *splitEntries {
		for _, sig := range sigs {
			tx.AddSignature(*owner, *sig)
		}
	} else {
		merged := lib.Unsigned(authBit)
		for pos, sig := range sigs {
			keyIndex := uint8(pos)
			if *reverse {
				keyIndex = uint8(len(sigs) - 1 - pos)
			}
			if err := merged.AddMultisigKey(keyIndex, sig.Signatures[0]); err != nil {
				panic(fmt.Sprintf("merge slot %d: %v", pos, err))
			}
		}
		tx.AddSignature(*owner, merged)
	}
	for i, ts := range tx.TxSigs {
		fmt.Printf("txsigs[%d] addr=%s sig_bit=0b%b auth_bit=0x%x n_sigs=%d\n",
			i, ts.Address, ts.AccountSignature.SigBit.Raw(), ts.AccountSignature.AuthBit.Raw(), len(ts.AccountSignature.Signatures))
	}
	fmt.Printf("tx_hash=%s\n", hex.EncodeToString(txHash[:]))

	// 5. 先模拟
	sim, err := client.SimulateTx(tx)
	if err != nil {
		panic("simulate submit failed: " + err.Error())
	}
	sr := sim.BodySimulateReceipt
	if sr == nil {
		panic("empty simulate receipt")
	}
	fmt.Printf("simulate: state=%d gasCharged=%d\n", sr.State, sr.GasCharged)
	if sr.Error != nil {
		fmt.Printf("simulate receipt error: code=%d message=%s\n", sr.Error.Code, sr.Error.Message)
		panic("simulate rejected by chain, abort")
	}

	if *onlySim {
		return
	}

	// 6. 上链
	if _, err := client.SubmitTx(tx); err != nil {
		panic("submit failed: " + err.Error())
	}
	res, err := client.WaitForTransaction(tx.TxHash())
	if err != nil {
		panic("wait failed: " + err.Error())
	}
	fmt.Printf("committed tx=%s gasCharged=%d\n", tx.TxHash(), res.BodyTxHistory.Receipt.GasCharged)
}
