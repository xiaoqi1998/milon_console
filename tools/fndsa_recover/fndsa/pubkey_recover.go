package fndsa

import "errors"

// RecoverPublicKey 从 FN-DSA 私钥(expanded 格式, 头字节 0x50+logn)恢复公钥.
// 数学依据: 公钥 h = g * f^{-1} mod q, 与 KeyGen 的 encode_keypair 完全同构.
// 之所以需要它: milon gosdk 的 FnDsa512Public() 是 not implemented 的 TODO,
// 而 fndsa 包内解码/NTT 函数未导出, 故将本文件放入包内作为导出 wrapper.
func RecoverPublicKey(logn uint, skey []byte) ([]byte, error) {
	n := 1 << logn
	if len(skey) != SigningKeySize(logn) {
		return nil, errBadKeySize
	}
	if skey[0] != byte(0x50+logn) {
		return nil, errBadHeader
	}
	nbits := nbits_fg(logn)
	f := make([]int8, n)
	g := make([]int8, n)
	F := make([]int8, n)
	j := 1
	nj, err := trim_i8_decode(logn, skey[j:], f, nbits)
	if err != nil {
		return nil, err
	}
	j += nj
	nj, err = trim_i8_decode(logn, skey[j:], g, nbits)
	if err != nil {
		return nil, err
	}
	j += nj
	if _, err = trim_i8_decode(logn, skey[j:], F, 8); err != nil {
		return nil, err
	}

	// h = g/f mod q (与 encode_keypair 同一流程)
	tmp := make([]uint16, 2*n)
	h := tmp[:n]
	t1 := tmp[n:]
	mqpoly_small_to_int(logn, g, h)
	mqpoly_small_to_int(logn, f, t1)
	mqpoly_int_to_ntt(logn, h)
	mqpoly_int_to_ntt(logn, t1)
	if !mqpoly_div_ntt(logn, h, t1) {
		return nil, errNonInvertible
	}
	mqpoly_ntt_to_int(logn, h)
	mqpoly_int_to_ext(logn, h)

	vkey := make([]byte, VerifyingKeySize(logn))
	vkey[0] = byte(0x00 + logn)
	modq_encode(logn, h, vkey[1:])
	return vkey, nil
}

var (
	errBadKeySize    = errors.New("bad signing key size")
	errBadHeader     = errors.New("bad signing key header byte")
	errNonInvertible = errors.New("f is not invertible in NTT domain")
)
