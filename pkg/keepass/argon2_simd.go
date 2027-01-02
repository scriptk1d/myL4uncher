//go:build goexperiment.simd

package keepass

import "simd"

func argon2XorFinish(dst, prev, ref, z *argon2Block, xorOut bool) {
	lanes := simd.BroadcastUint64s(0).Len()
	if xorOut {
		for i := 0; i < 128; i += lanes {
			vp := simd.LoadUint64s(prev[i:])
			vr := simd.LoadUint64s(ref[i:])
			vz := simd.LoadUint64s(z[i:])
			vd := simd.LoadUint64s(dst[i:])
			vd.Xor(vp).Xor(vr).Xor(vz).Store(dst[i:])
		}
		return
	}
	for i := 0; i < 128; i += lanes {
		vp := simd.LoadUint64s(prev[i:])
		vr := simd.LoadUint64s(ref[i:])
		vz := simd.LoadUint64s(z[i:])
		vp.Xor(vr).Xor(vz).Store(dst[i:])
	}
}
