//go:build goexperiment.simd

package screencap

import (
	"image"
	"image/color"
	"simd"
)

// SIMDEnabled reports whether this binary was compiled with Go's portable simd package (GOEXPERIMENT=simd).
func SIMDEnabled() bool { return true }

// SIMDVectorBits returns the active hardware/emulated SIMD register width in bits (128, 256, or 512).
func SIMDVectorBits() int { return simd.VectorBitSize() }

// bgraToOpaqueNRGBARow converts a little-endian BGRX/BGRA row into opaque NRGBA ([R, G, B, 255])
// using portable Go SIMD vectors (4-16 pixels per iteration on SSE/AVX2/AVX-512/NEON).
func bgraToOpaqueNRGBARow(dst, src []byte) {
	n := min(len(dst), len(src)) &^ 3
	if n == 0 {
		return
	}
	maskFF := simd.BroadcastUint32s(0x000000FF)
	maskG := simd.BroadcastUint32s(0x0000FF00)
	alphaFF := simd.BroadcastUint32s(0xFF000000)
	vecBytes := maskFF.Len() * 4

	i := 0
	for ; i+vecBytes <= n; i += vecBytes {
		v := simd.LoadUint8s(src[i:]).ReshapeToUint32s()
		r := v.ShiftAllRight(16).And(maskFF)
		g := v.And(maskG)
		b := v.And(maskFF).ShiftAllLeft(16)
		out := r.Or(g).Or(b).Or(alphaFF)
		out.ReshapeToUint8s().Store(dst[i:])
	}
	for ; i < n; i += 4 {
		dst[i+0] = src[i+2]
		dst[i+1] = src[i+1]
		dst[i+2] = src[i+0]
		dst[i+3] = 255
	}
}

// bgraToNRGBARow converts a little-endian BGRA row into NRGBA preserving the alpha byte.
func bgraToNRGBARow(dst, src []byte) {
	n := min(len(dst), len(src)) &^ 3
	if n == 0 {
		return
	}
	maskFF := simd.BroadcastUint32s(0x000000FF)
	maskGA := simd.BroadcastUint32s(0xFF00FF00)
	vecBytes := maskFF.Len() * 4

	i := 0
	for ; i+vecBytes <= n; i += vecBytes {
		v := simd.LoadUint8s(src[i:]).ReshapeToUint32s()
		r := v.ShiftAllRight(16).And(maskFF)
		ga := v.And(maskGA)
		b := v.And(maskFF).ShiftAllLeft(16)
		out := r.Or(ga).Or(b)
		out.ReshapeToUint8s().Store(dst[i:])
	}
	for ; i < n; i += 4 {
		dst[i+0] = src[i+2]
		dst[i+1] = src[i+1]
		dst[i+2] = src[i+0]
		dst[i+3] = src[i+3]
	}
}

// rgbxToOpaqueNRGBARow copies an RGBX row into NRGBA while forcing alpha=255 via a single vector OR.
func rgbxToOpaqueNRGBARow(dst, src []byte) {
	n := min(len(dst), len(src)) &^ 3
	if n == 0 {
		return
	}
	alphaFF := simd.BroadcastUint32s(0xFF000000)
	vecBytes := alphaFF.Len() * 4

	i := 0
	for ; i+vecBytes <= n; i += vecBytes {
		v := simd.LoadUint8s(src[i:]).ReshapeToUint32s()
		v.Or(alphaFF).ReshapeToUint8s().Store(dst[i:])
	}
	for ; i < n; i += 4 {
		dst[i+0] = src[i+0]
		dst[i+1] = src[i+1]
		dst[i+2] = src[i+2]
		dst[i+3] = 255
	}
}

// invertNRGBAPix inverts RGB channels in place while preserving alpha via one vector XOR per 4-16 pixels.
func invertNRGBAPix(pix []byte) {
	n := len(pix) &^ 3
	if n == 0 {
		return
	}
	xorRGB := simd.BroadcastUint32s(0x00FFFFFF)
	vecBytes := xorRGB.Len() * 4

	i := 0
	for ; i+vecBytes <= n; i += vecBytes {
		v := simd.LoadUint8s(pix[i:]).ReshapeToUint32s()
		v.Xor(xorRGB).ReshapeToUint8s().Store(pix[i:])
	}
	for ; i < n; i += 4 {
		pix[i+0] = 255 - pix[i+0]
		pix[i+1] = 255 - pix[i+1]
		pix[i+2] = 255 - pix[i+2]
	}
}

// grayscaleNRGBAPix converts an NRGBA pixel buffer in place to BT.601 grayscale while preserving alpha.
func grayscaleNRGBAPix(pix []byte) {
	n := len(pix) &^ 3
	if n == 0 {
		return
	}
	maskFF := simd.BroadcastUint32s(0x000000FF)
	maskA := simd.BroadcastUint32s(0xFF000000)
	cR := simd.BroadcastUint32s(19595)    // round(0.299 * 65536)
	cG := simd.BroadcastUint32s(38470)    // round(0.587 * 65536)
	cB := simd.BroadcastUint32s(7471)     // round(0.114 * 65536)
	cHalf := simd.BroadcastUint32s(32768) // +0.5 rounding bias
	repRGB := simd.BroadcastUint32s(0x00010101)
	vecBytes := maskFF.Len() * 4

	i := 0
	for ; i+vecBytes <= n; i += vecBytes {
		v := simd.LoadUint8s(pix[i:]).ReshapeToUint32s()
		r := v.And(maskFF)
		g := v.ShiftAllRight(8).And(maskFF)
		b := v.ShiftAllRight(16).And(maskFF)
		a := v.And(maskA)
		y := r.Mul(cR).Add(g.Mul(cG)).Add(b.Mul(cB)).Add(cHalf).ShiftAllRight(16)
		out := y.Mul(repRGB).Or(a)
		out.ReshapeToUint8s().Store(pix[i:])
	}
	for ; i < n; i += 4 {
		y := uint8((19595*uint32(pix[i+0]) + 38470*uint32(pix[i+1]) + 7471*uint32(pix[i+2]) + 32768) >> 16)
		pix[i+0] = y
		pix[i+1] = y
		pix[i+2] = y
	}
}

// fillSolidPix fills an NRGBA byte slice with packed color c using wide SIMD vector stores.
func fillSolidPix(pix []byte, c color.NRGBA) {
	n := len(pix) &^ 3
	if n == 0 {
		return
	}
	packed := uint32(c.R) | uint32(c.G)<<8 | uint32(c.B)<<16 | uint32(c.A)<<24
	vec := simd.BroadcastUint32s(packed).ReshapeToUint8s()
	vecBytes := vec.Len()

	i := 0
	for ; i+vecBytes <= n; i += vecBytes {
		vec.Store(pix[i:])
	}
	for ; i < n; i += 4 {
		pix[i+0] = c.R
		pix[i+1] = c.G
		pix[i+2] = c.B
		pix[i+3] = c.A
	}
}

// boxBlurVerticalPass executes the cache-friendly row-major vertical sliding-window pass of boxBlurNRGBA
// using SoA Int32s SIMD vectors (4-16 RGBA pixels per step) with exact fixed-point reciprocal division.
func boxBlurVerticalPass(tmp, dst *image.NRGBA, radius int) {
	w, h := tmp.Bounds().Dx(), tmp.Bounds().Dy()
	win := 2*radius + 1
	tStride := tmp.Stride
	dStride := dst.Stride

	// Fixed-point reciprocal (sr * mul) >> 20 is bit-exact with sr / win for all win <= 63 (radius <= 31).
	if radius > 31 {
		boxBlurVerticalScalar(tmp, dst, radius)
		return
	}

	sumR := make([]int32, w)
	sumG := make([]int32, w)
	sumB := make([]int32, w)
	sumA := make([]int32, w)

	maskFF := simd.BroadcastUint32s(0x000000FF)
	vRad1 := simd.BroadcastInt32s(int32(radius + 1))
	vMul := simd.BroadcastInt32s(int32(((1 << 20) + win - 1) / win))
	lanes := maskFF.Len()

	// 1. Initialize row sums with (radius+1)*row[0] + sum(row[1..radius]).
	row0 := tmp.Pix[:w*4]
	x := 0
	for ; x+lanes <= w; x += lanes {
		v := simd.LoadUint8s(row0[x*4:]).ReshapeToUint32s()
		v.And(maskFF).ConvertToInt32().Mul(vRad1).Store(sumR[x:])
		v.ShiftAllRight(8).And(maskFF).ConvertToInt32().Mul(vRad1).Store(sumG[x:])
		v.ShiftAllRight(16).And(maskFF).ConvertToInt32().Mul(vRad1).Store(sumB[x:])
		v.ShiftAllRight(24).ConvertToInt32().Mul(vRad1).Store(sumA[x:])
	}
	r1 := int32(radius + 1)
	for ; x < w; x++ {
		o := x * 4
		sumR[x] = int32(row0[o+0]) * r1
		sumG[x] = int32(row0[o+1]) * r1
		sumB[x] = int32(row0[o+2]) * r1
		sumA[x] = int32(row0[o+3]) * r1
	}

	for dy := 1; dy <= radius; dy++ {
		sy := dy
		if sy >= h {
			sy = h - 1
		}
		row := tmp.Pix[sy*tStride : sy*tStride+w*4]
		x = 0
		for ; x+lanes <= w; x += lanes {
			v := simd.LoadUint8s(row[x*4:]).ReshapeToUint32s()
			simd.LoadInt32s(sumR[x:]).Add(v.And(maskFF).ConvertToInt32()).Store(sumR[x:])
			simd.LoadInt32s(sumG[x:]).Add(v.ShiftAllRight(8).And(maskFF).ConvertToInt32()).Store(sumG[x:])
			simd.LoadInt32s(sumB[x:]).Add(v.ShiftAllRight(16).And(maskFF).ConvertToInt32()).Store(sumB[x:])
			simd.LoadInt32s(sumA[x:]).Add(v.ShiftAllRight(24).ConvertToInt32()).Store(sumA[x:])
		}
		for ; x < w; x++ {
			o := x * 4
			sumR[x] += int32(row[o+0])
			sumG[x] += int32(row[o+1])
			sumB[x] += int32(row[o+2])
			sumA[x] += int32(row[o+3])
		}
	}

	// 2. Sweep rows top-to-bottom: emit averaged pixels and slide vertical window in SIMD.
	mulS := int32(((1 << 20) + win - 1) / win)
	for y := 0; y < h; y++ {
		addY := y + radius + 1
		if addY >= h {
			addY = h - 1
		}
		remY := y - radius
		if remY < 0 {
			remY = 0
		}
		dstRow := dst.Pix[y*dStride : y*dStride+w*4]
		addRow := tmp.Pix[addY*tStride : addY*tStride+w*4]
		remRow := tmp.Pix[remY*tStride : remY*tStride+w*4]

		x = 0
		for ; x+lanes <= w; x += lanes {
			sr := simd.LoadInt32s(sumR[x:])
			sg := simd.LoadInt32s(sumG[x:])
			sb := simd.LoadInt32s(sumB[x:])
			sa := simd.LoadInt32s(sumA[x:])

			outR := sr.Mul(vMul).ShiftAllRight(20).ConvertToUint32()
			outG := sg.Mul(vMul).ShiftAllRight(20).ConvertToUint32()
			outB := sb.Mul(vMul).ShiftAllRight(20).ConvertToUint32()
			outA := sa.Mul(vMul).ShiftAllRight(20).ConvertToUint32()
			packed := outR.Or(outG.ShiftAllLeft(8)).Or(outB.ShiftAllLeft(16)).Or(outA.ShiftAllLeft(24))
			packed.ReshapeToUint8s().Store(dstRow[x*4:])

			va := simd.LoadUint8s(addRow[x*4:]).ReshapeToUint32s()
			vr := simd.LoadUint8s(remRow[x*4:]).ReshapeToUint32s()
			sr.Add(va.And(maskFF).ConvertToInt32()).Sub(vr.And(maskFF).ConvertToInt32()).Store(sumR[x:])
			sg.Add(va.ShiftAllRight(8).And(maskFF).ConvertToInt32()).Sub(vr.ShiftAllRight(8).And(maskFF).ConvertToInt32()).Store(sumG[x:])
			sb.Add(va.ShiftAllRight(16).And(maskFF).ConvertToInt32()).Sub(vr.ShiftAllRight(16).And(maskFF).ConvertToInt32()).Store(sumB[x:])
			sa.Add(va.ShiftAllRight(24).ConvertToInt32()).Sub(vr.ShiftAllRight(24).ConvertToInt32()).Store(sumA[x:])
		}
		for ; x < w; x++ {
			o := x * 4
			dstRow[o+0] = uint8((sumR[x] * mulS) >> 20)
			dstRow[o+1] = uint8((sumG[x] * mulS) >> 20)
			dstRow[o+2] = uint8((sumB[x] * mulS) >> 20)
			dstRow[o+3] = uint8((sumA[x] * mulS) >> 20)

			sumR[x] += int32(addRow[o+0]) - int32(remRow[o+0])
			sumG[x] += int32(addRow[o+1]) - int32(remRow[o+1])
			sumB[x] += int32(addRow[o+2]) - int32(remRow[o+2])
			sumA[x] += int32(addRow[o+3]) - int32(remRow[o+3])
		}
	}
}

// mosaicAverageBlock computes the average RGBA color of src[bx0:bx1, by0:by1] using SIMD vector sums.
func mosaicAverageBlock(src *image.NRGBA, bx0, by0, bx1, by1 int) (ar, ag, ab, aa uint8, ok bool) {
	bw := bx1 - bx0
	bh := by1 - by0
	cnt := bw * bh
	if cnt <= 0 {
		return 0, 0, 0, 0, false
	}
	maskFF := simd.BroadcastUint32s(0x000000FF)
	lanes := maskFF.Len()
	if bw < lanes {
		var sr, sg, sb, sa int
		for py := by0; py < by1; py++ {
			rowOff := src.PixOffset(bx0, py)
			for px := bx0; px < bx1; px++ {
				sr += int(src.Pix[rowOff+0])
				sg += int(src.Pix[rowOff+1])
				sb += int(src.Pix[rowOff+2])
				sa += int(src.Pix[rowOff+3])
				rowOff += 4
			}
		}
		return uint8(sr / cnt), uint8(sg / cnt), uint8(sb / cnt), uint8(sa / cnt), true
	}

	var accR, accG, accB, accA simd.Uint32s
	var remR, remG, remB, remA uint32
	for py := by0; py < by1; py++ {
		row := src.Pix[src.PixOffset(bx0, py):]
		x := 0
		for ; x+lanes <= bw; x += lanes {
			v := simd.LoadUint8s(row[x*4:]).ReshapeToUint32s()
			accR = accR.Add(v.And(maskFF))
			accG = accG.Add(v.ShiftAllRight(8).And(maskFF))
			accB = accB.Add(v.ShiftAllRight(16).And(maskFF))
			accA = accA.Add(v.ShiftAllRight(24))
		}
		for ; x < bw; x++ {
			o := x * 4
			remR += uint32(row[o+0])
			remG += uint32(row[o+1])
			remB += uint32(row[o+2])
			remA += uint32(row[o+3])
		}
	}

	var bufR, bufG, bufB, bufA [16]uint32
	accR.Store(bufR[:lanes])
	accG.Store(bufG[:lanes])
	accB.Store(bufB[:lanes])
	accA.Store(bufA[:lanes])
	sr, sg, sb, sa := uint64(remR), uint64(remG), uint64(remB), uint64(remA)
	for i := 0; i < lanes; i++ {
		sr += uint64(bufR[i])
		sg += uint64(bufG[i])
		sb += uint64(bufB[i])
		sa += uint64(bufA[i])
	}
	uCnt := uint64(cnt)
	return uint8(sr / uCnt), uint8(sg / uCnt), uint8(sb / uCnt), uint8(sa / uCnt), true
}

// rowSADRGB computes the sum of absolute RGB differences (ignoring alpha bytes) between two RGBA rows.
func rowSADRGB(a, b []byte) int64 {
	n := min(len(a), len(b)) &^ 3
	if n == 0 {
		return 0
	}
	maskFF := simd.BroadcastUint32s(0x000000FF)
	lanes := maskFF.Len()
	vecBytes := lanes * 4
	var acc simd.Uint32s

	i := 0
	for ; i+vecBytes <= n; i += vecBytes {
		va := simd.LoadUint8s(a[i:])
		vb := simd.LoadUint8s(b[i:])
		diff := va.Max(vb).Sub(va.Min(vb)).ReshapeToUint32s()
		dr := diff.And(maskFF)
		dg := diff.ShiftAllRight(8).And(maskFF)
		db := diff.ShiftAllRight(16).And(maskFF)
		acc = acc.Add(dr).Add(dg).Add(db)
	}

	var total int64
	if i > 0 {
		var buf [16]uint32
		acc.Store(buf[:lanes])
		for k := 0; k < lanes; k++ {
			total += int64(buf[k])
		}
	}
	for ; i < n; i += 4 {
		total += int64(absInt(int(a[i+0]) - int(b[i+0])))
		total += int64(absInt(int(a[i+1]) - int(b[i+1])))
		total += int64(absInt(int(a[i+2]) - int(b[i+2])))
	}
	return total
}
