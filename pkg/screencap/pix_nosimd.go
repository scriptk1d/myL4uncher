//go:build !goexperiment.simd

package screencap

import (
	"image"
	"image/color"
)

// SIMDEnabled reports whether this binary was compiled with Go's portable simd package (GOEXPERIMENT=simd).
func SIMDEnabled() bool { return false }

// SIMDVectorBits returns 0 when compiled without GOEXPERIMENT=simd.
func SIMDVectorBits() int { return 0 }

func bgraToOpaqueNRGBARow(dst, src []byte) {
	n := min(len(dst), len(src)) &^ 3
	for i := 0; i < n; i += 4 {
		dst[i+0] = src[i+2]
		dst[i+1] = src[i+1]
		dst[i+2] = src[i+0]
		dst[i+3] = 255
	}
}

func bgraToNRGBARow(dst, src []byte) {
	n := min(len(dst), len(src)) &^ 3
	for i := 0; i < n; i += 4 {
		dst[i+0] = src[i+2]
		dst[i+1] = src[i+1]
		dst[i+2] = src[i+0]
		dst[i+3] = src[i+3]
	}
}

func rgbxToOpaqueNRGBARow(dst, src []byte) {
	n := min(len(dst), len(src)) &^ 3
	for i := 0; i < n; i += 4 {
		dst[i+0] = src[i+0]
		dst[i+1] = src[i+1]
		dst[i+2] = src[i+2]
		dst[i+3] = 255
	}
}

func invertNRGBAPix(pix []byte) {
	n := len(pix) &^ 3
	for i := 0; i < n; i += 4 {
		pix[i+0] = 255 - pix[i+0]
		pix[i+1] = 255 - pix[i+1]
		pix[i+2] = 255 - pix[i+2]
	}
}

func grayscaleNRGBAPix(pix []byte) {
	n := len(pix) &^ 3
	for i := 0; i < n; i += 4 {
		y := uint8((19595*uint32(pix[i+0]) + 38470*uint32(pix[i+1]) + 7471*uint32(pix[i+2]) + 32768) >> 16)
		pix[i+0] = y
		pix[i+1] = y
		pix[i+2] = y
	}
}

func fillSolidPix(pix []byte, c color.NRGBA) {
	n := len(pix) &^ 3
	for i := 0; i < n; i += 4 {
		pix[i+0] = c.R
		pix[i+1] = c.G
		pix[i+2] = c.B
		pix[i+3] = c.A
	}
}

func boxBlurVerticalPass(tmp, dst *image.NRGBA, radius int) {
	boxBlurVerticalScalar(tmp, dst, radius)
}

func mosaicAverageBlock(src *image.NRGBA, bx0, by0, bx1, by1 int) (ar, ag, ab, aa uint8, ok bool) {
	cnt := (bx1 - bx0) * (by1 - by0)
	if cnt <= 0 {
		return 0, 0, 0, 0, false
	}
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

func rowSADRGB(a, b []byte) int64 {
	n := min(len(a), len(b)) &^ 3
	var total int64
	for i := 0; i < n; i += 4 {
		total += int64(absInt(int(a[i+0]) - int(b[i+0])))
		total += int64(absInt(int(a[i+1]) - int(b[i+1])))
		total += int64(absInt(int(a[i+2]) - int(b[i+2])))
	}
	return total
}
