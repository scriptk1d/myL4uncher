package screencap

import (
	"image"
	"image/color"
	"testing"
)

func referenceBoxBlur(src *image.NRGBA, radius int) *image.NRGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	tmp := image.NewNRGBA(image.Rect(0, 0, w, h))
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var sr, sg, sb, sa, cnt int
			for dx := -radius; dx <= radius; dx++ {
				sx := clampInt(x+dx, 0, w-1)
				off := src.PixOffset(b.Min.X+sx, b.Min.Y+y)
				sr += int(src.Pix[off+0])
				sg += int(src.Pix[off+1])
				sb += int(src.Pix[off+2])
				sa += int(src.Pix[off+3])
				cnt++
			}
			off := tmp.PixOffset(x, y)
			tmp.Pix[off+0] = uint8(sr / cnt)
			tmp.Pix[off+1] = uint8(sg / cnt)
			tmp.Pix[off+2] = uint8(sb / cnt)
			tmp.Pix[off+3] = uint8(sa / cnt)
		}
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var sr, sg, sb, sa, cnt int
			for dy := -radius; dy <= radius; dy++ {
				sy := clampInt(y+dy, 0, h-1)
				off := tmp.PixOffset(x, sy)
				sr += int(tmp.Pix[off+0])
				sg += int(tmp.Pix[off+1])
				sb += int(tmp.Pix[off+2])
				sa += int(tmp.Pix[off+3])
				cnt++
			}
			off := dst.PixOffset(x, y)
			dst.Pix[off+0] = uint8(sr / cnt)
			dst.Pix[off+1] = uint8(sg / cnt)
			dst.Pix[off+2] = uint8(sb / cnt)
			dst.Pix[off+3] = uint8(sa / cnt)
		}
	}
	return dst
}

func TestSlidingWindowBoxBlurMatchesReference(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 73, 59))
	for y := 0; y < 59; y++ {
		for x := 0; x < 73; x++ {
			src.SetNRGBA(x, y, color.NRGBA{
				R: uint8((x*7 + y*13) % 256),
				G: uint8((x*17 + y*5) % 256),
				B: uint8((x*3 + y*29) % 256),
				A: uint8(128 + (x+y)%128),
			})
		}
	}
	for _, rad := range []int{1, 4, 12, 24} {
		got := boxBlurNRGBA(src, rad)
		want := referenceBoxBlur(src, rad)
		if got.Bounds() != want.Bounds() {
			t.Fatalf("radius=%d bounds mismatch: got %v want %v", rad, got.Bounds(), want.Bounds())
		}
		for i := range want.Pix {
			if got.Pix[i] != want.Pix[i] {
				t.Fatalf("radius=%d pixel byte %d mismatch: got %d want %d", rad, i, got.Pix[i], want.Pix[i])
			}
		}
	}
}

func TestRenderEffectPatchTransparent_RealPixelMosaicAndBlur(t *testing.T) {
	// Bright warm desktop image (orange/amber) so real mosaic is unmistakably warm, NEVER black.
	bg := image.NewNRGBA(image.Rect(0, 0, 320, 240))
	for y := 0; y < 240; y++ {
		for x := 0; x < 320; x++ {
			r := uint8(230)
			if (x/4+y/4)%2 == 0 {
				r = 250
			}
			bg.SetNRGBA(x, y, color.NRGBA{R: r, G: 165, B: 40, A: 255})
		}
	}

	// 1. Ellipse mosaic patch: center must be real warm averaged pixels, corners outside ellipse must stay transparent (A=0).
	ellAnn := Annotation{
		Tool:       ToolMosaic,
		X:          80,
		Y:          60,
		W:          120,
		H:          100,
		BrushShape: BrushEllipse,
		MosaicSize: 12,
	}
	patch, rect := RenderEffectPatchTransparent(bg, ellAnn, false)
	if patch == nil || rect.Empty() {
		t.Fatal("expected non-empty ellipse mosaic patch")
	}
	if rect.Dx() >= bg.Bounds().Dx() || rect.Dy() >= bg.Bounds().Dy() {
		t.Fatalf("expected tight patch smaller than full image, got %v", rect)
	}
	center := patch.NRGBAAt(rect.Dx()/2, rect.Dy()/2)
	if center.A != 255 || center.R < 220 || center.G < 150 {
		t.Fatalf("expected real warm pixelated mosaic at center (not black), got %+v", center)
	}
	corner := patch.NRGBAAt(0, 0)
	if corner.A != 0 {
		t.Fatalf("expected transparent corner outside ellipse mask (A=0), got %+v", corner)
	}

	// 2. Freehand mosaic brush stroke: pixels along stroke are real warm mosaic, distant pixels stay A=0.
	freeAnn := Annotation{
		Tool:        ToolMosaic,
		BrushShape:  BrushFreehand,
		StrokeWidth: 24,
		MosaicSize:  10,
		Points:      []PointF{{X: 40, Y: 120}, {X: 200, Y: 120}},
	}
	fPatch, fRect := RenderEffectPatchTransparent(bg, freeAnn, true)
	if fPatch == nil || fRect.Empty() {
		t.Fatal("expected non-empty freehand mosaic patch")
	}
	mid := fPatch.NRGBAAt(120-fRect.Min.X, 120-fRect.Min.Y)
	if mid.A != 255 || mid.R < 220 {
		t.Fatalf("expected real warm mosaic along freehand brush stroke, got %+v", mid)
	}
	far := fPatch.NRGBAAt(0, 0)
	if far.A != 0 {
		t.Fatalf("expected transparent pixel outside freehand brush stroke, got %+v", far)
	}

	// 3. Blur patch on high-contrast vertical edge softens the edge and stays transparent outside ellipse.
	edgeBg := image.NewNRGBA(image.Rect(0, 0, 200, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 200; x++ {
			if x < 100 {
				edgeBg.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
			} else {
				edgeBg.SetNRGBA(x, y, color.NRGBA{R: 10, G: 10, B: 10, A: 255})
			}
		}
	}
	blurAnn := Annotation{
		Tool:       ToolBlur,
		X:          50,
		Y:          50,
		W:          100,
		H:          100,
		BrushShape: BrushEllipse,
		BlurRadius: 8,
	}
	bPatch, bRect := RenderEffectPatchTransparent(edgeBg, blurAnn, false)
	if bPatch == nil || bRect.Empty() {
		t.Fatal("expected non-empty blur patch")
	}
	seam := bPatch.NRGBAAt(100-bRect.Min.X, 100-bRect.Min.Y)
	if seam.A != 255 || seam.R < 80 || seam.R > 190 {
		t.Fatalf("expected blurred mid-tone at white/black seam, got %+v", seam)
	}
}

func TestRenderWithoutAndIncrementalOntoMatchFullRender(t *testing.T) {
	base := image.NewNRGBA(image.Rect(0, 0, 300, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 300; x++ {
			base.SetNRGBA(x, y, color.NRGBA{R: uint8(x % 256), G: uint8(y % 256), B: 140, A: 255})
		}
	}
	doc := NewDocument(base)
	a1 := doc.Add(Annotation{Tool: ToolRect, X: 20, Y: 20, W: 90, H: 60, StrokeWidth: 4, Color: FromNRGBA(color.NRGBA{R: 239, G: 68, B: 68, A: 255})})
	a2 := doc.Add(Annotation{Tool: ToolMosaic, X: 120, Y: 40, W: 80, H: 70, BrushShape: BrushRect, MosaicSize: 10})
	_ = a1

	full := doc.Render()
	withoutLast := doc.RenderWithout(a2.ID)
	RenderAnnotationOnto(withoutLast, doc.Base, a2)

	for i := range full.Pix {
		if full.Pix[i] != withoutLast.Pix[i] {
			t.Fatalf("incremental RenderWithout+RenderAnnotationOnto diverged at byte %d: got %d want %d", i, withoutLast.Pix[i], full.Pix[i])
		}
	}
}

func BenchmarkBoxBlurNRGBA_400x400_R18(b *testing.B) {
	img := image.NewNRGBA(image.Rect(0, 0, 400, 400))
	for i := range img.Pix {
		img.Pix[i] = uint8(i % 251)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = boxBlurNRGBA(img, 18)
	}
}

func BenchmarkRenderAnnotationPatch_4K(b *testing.B) {
	img := image.NewNRGBA(image.Rect(0, 0, 3840, 2160))
	for y := 0; y < 2160; y += 8 {
		for x := 0; x < 3840; x += 8 {
			off := img.PixOffset(x, y)
			img.Pix[off+0] = uint8(x)
			img.Pix[off+1] = uint8(y)
			img.Pix[off+2] = 180
			img.Pix[off+3] = 255
		}
	}
	ann := Annotation{
		Tool:        ToolMagnify,
		X:           900,
		Y:           600,
		W:           220,
		H:           220,
		BrushShape:  BrushEllipse,
		MagnifyZoom: 2.5,
		StrokeWidth: 3,
		Color:       FromNRGBA(color.NRGBA{R: 56, G: 189, B: 248, A: 255}),
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = RenderAnnotationPatch(img, img, ann, true)
	}
}

func TestSIMDPixelKernelsBitExact(t *testing.T) {
	t.Logf("SIMDEnabled=%v SIMDVectorBits=%d", SIMDEnabled(), SIMDVectorBits())
	// Non-multiple-of-16 pixel count (e.g. 73 pixels) to exercise both SIMD main loop and scalar tail.
	const nPix = 73
	src := make([]byte, nPix*4)
	for i := range src {
		src[i] = uint8((i*37 + 13) % 256)
	}

	// 1. bgraToOpaqueNRGBARow
	dstOpaque := make([]byte, len(src))
	bgraToOpaqueNRGBARow(dstOpaque, src)
	for i := 0; i < len(src); i += 4 {
		if dstOpaque[i+0] != src[i+2] || dstOpaque[i+1] != src[i+1] || dstOpaque[i+2] != src[i+0] || dstOpaque[i+3] != 255 {
			t.Fatalf("bgraToOpaqueNRGBARow mismatch at px %d", i/4)
		}
	}

	// 2. bgraToNRGBARow
	dstBGRA := make([]byte, len(src))
	bgraToNRGBARow(dstBGRA, src)
	for i := 0; i < len(src); i += 4 {
		if dstBGRA[i+0] != src[i+2] || dstBGRA[i+1] != src[i+1] || dstBGRA[i+2] != src[i+0] || dstBGRA[i+3] != src[i+3] {
			t.Fatalf("bgraToNRGBARow mismatch at px %d", i/4)
		}
	}

	// 3. rgbxToOpaqueNRGBARow
	dstRGBX := make([]byte, len(src))
	rgbxToOpaqueNRGBARow(dstRGBX, src)
	for i := 0; i < len(src); i += 4 {
		if dstRGBX[i+0] != src[i+0] || dstRGBX[i+1] != src[i+1] || dstRGBX[i+2] != src[i+2] || dstRGBX[i+3] != 255 {
			t.Fatalf("rgbxToOpaqueNRGBARow mismatch at px %d", i/4)
		}
	}

	// 4. invertNRGBAPix
	inv := append([]byte(nil), src...)
	invertNRGBAPix(inv)
	for i := 0; i < len(src); i += 4 {
		if inv[i+0] != 255-src[i+0] || inv[i+1] != 255-src[i+1] || inv[i+2] != 255-src[i+2] || inv[i+3] != src[i+3] {
			t.Fatalf("invertNRGBAPix mismatch at px %d", i/4)
		}
	}

	// 5. grayscaleNRGBAPix
	gray := append([]byte(nil), src...)
	grayscaleNRGBAPix(gray)
	for i := 0; i < len(src); i += 4 {
		wantY := uint8((19595*uint32(src[i+0]) + 38470*uint32(src[i+1]) + 7471*uint32(src[i+2]) + 32768) >> 16)
		if gray[i+0] != wantY || gray[i+1] != wantY || gray[i+2] != wantY || gray[i+3] != src[i+3] {
			t.Fatalf("grayscaleNRGBAPix mismatch at px %d: got (%d,%d,%d,%d) want y=%d a=%d", i/4, gray[i], gray[i+1], gray[i+2], gray[i+3], wantY, src[i+3])
		}
	}

	// 6. fillSolidPix
	fill := make([]byte, len(src))
	wantCol := color.NRGBA{R: 56, G: 189, B: 248, A: 210}
	fillSolidPix(fill, wantCol)
	for i := 0; i < len(fill); i += 4 {
		if fill[i+0] != wantCol.R || fill[i+1] != wantCol.G || fill[i+2] != wantCol.B || fill[i+3] != wantCol.A {
			t.Fatalf("fillSolidPix mismatch at px %d", i/4)
		}
	}

	// 7. rowSADRGB
	other := make([]byte, len(src))
	for i := range other {
		other[i] = uint8((i*19 + 91) % 256)
	}
	var wantSAD int64
	for i := 0; i < len(src); i += 4 {
		wantSAD += int64(absInt(int(src[i+0]) - int(other[i+0])))
		wantSAD += int64(absInt(int(src[i+1]) - int(other[i+1])))
		wantSAD += int64(absInt(int(src[i+2]) - int(other[i+2])))
	}
	if got := rowSADRGB(src, other); got != wantSAD {
		t.Fatalf("rowSADRGB mismatch: got %d want %d", got, wantSAD)
	}

	// 8. boxBlurNRGBA radius=31 (boundary of bit-exact fixed-point division) & radius=40 (scalar fallback)
	img := image.NewNRGBA(image.Rect(0, 0, 73, 59))
	for y := 0; y < 59; y++ {
		for x := 0; x < 73; x++ {
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8((x*11 + y*7) % 256),
				G: uint8((x*5 + y*19) % 256),
				B: uint8((x*23 + y*3) % 256),
				A: uint8(100 + (x+y)%155),
			})
		}
	}
	for _, rad := range []int{1, 9, 18, 31, 40} {
		got := boxBlurNRGBA(img, rad)
		want := referenceBoxBlur(img, rad)
		for i := range want.Pix {
			if got.Pix[i] != want.Pix[i] {
				t.Fatalf("boxBlurNRGBA(rad=%d) mismatch at byte %d: got %d want %d", rad, i, got.Pix[i], want.Pix[i])
			}
		}
	}
}

func BenchmarkBGRAToOpaqueNRGBA_4K(b *testing.B) {
	src := make([]byte, 3840*2160*4)
	dst := make([]byte, 3840*2160*4)
	for i := 0; i < len(src); i += 17 {
		src[i] = uint8(i)
	}
	b.SetBytes(int64(len(src)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		bgraToOpaqueNRGBARow(dst, src)
	}
}

func BenchmarkInvertColors_4K(b *testing.B) {
	pix := make([]byte, 3840*2160*4)
	b.SetBytes(int64(len(pix)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		invertNRGBAPix(pix)
	}
}

func BenchmarkGrayscale_4K(b *testing.B) {
	pix := make([]byte, 3840*2160*4)
	b.SetBytes(int64(len(pix)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		grayscaleNRGBAPix(pix)
	}
}

func BenchmarkRowSADRGB_4KRow(b *testing.B) {
	a := make([]byte, 3840*4)
	c := make([]byte, 3840*4)
	for i := range a {
		a[i] = uint8(i)
		c[i] = uint8(i + 37)
	}
	b.SetBytes(int64(len(a)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = rowSADRGB(a, c)
	}
}
