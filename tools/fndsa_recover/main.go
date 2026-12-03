// 从 FN-DSA-512 私钥(hex, 1281B)恢复公钥(897B, 头字节 0x09 + modq 编码).
// 恢复逻辑与 go-fn-dsa KeyGen 的 encode_keypair 完全同构(h = g/f mod q).
package main

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"

	"fndsa_recover/fndsa"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: fndsa_recover <privkey-hex>")
		os.Exit(2)
	}
	skey, err := hex.DecodeString(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, "hex decode:", err)
		os.Exit(1)
	}
	if len(skey) != 1281 {
		fmt.Fprintln(os.Stderr, "expect 1281-byte FN-DSA-512 key, got", len(skey))
		os.Exit(1)
	}
	if skey[0] != 0x59 {
		fmt.Fprintln(os.Stderr, "unexpected key header:", skey[0], "(expect 0x59 = 0x50+logn9)")
		os.Exit(1)
	}
	vkey, err := fndsa.RecoverPublicKey(9, skey)
	if err != nil {
		fmt.Fprintln(os.Stderr, "recover:", err)
		os.Exit(1)
	}
	if vkey[0] != 0x09 {
		fmt.Fprintln(os.Stderr, "unexpected pubkey header:", vkey[0])
		os.Exit(1)
	}
	out := map[string]any{
		"publicKeyHex": hex.EncodeToString(vkey),
		"publicKeyLen": len(vkey),
	}
	b, _ := json.MarshalIndent(out, "", "  ")
	fmt.Println(string(b))
}
