//go:build !goexperiment.simd

package keepass

func argon2XorFinish(dst, prev, ref, z *argon2Block, xorOut bool) {
	if xorOut {
		for i := 0; i < 128; i++ {
			dst[i] ^= prev[i] ^ ref[i] ^ z[i]
		}
		return
	}
	for i := 0; i < 128; i++ {
		dst[i] = prev[i] ^ ref[i] ^ z[i]
	}
}
