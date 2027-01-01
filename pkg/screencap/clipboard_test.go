package screencap

import (
	"encoding/binary"
	"image"
	"image/color"
	"strings"
	"testing"
)

func TestEncodeCF_DIB_HeaderAndBottomUpAlphaCompositing(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	// Top-left (0,0): opaque red
	img.SetNRGBA(0, 0, color.NRGBA{R: 255, G: 0, B: 0, A: 255})
	// Bottom-left (0,1): 50% translucent blue -> composited onto white should be ~(128,128,255)
	img.SetNRGBA(0, 1, color.NRGBA{R: 0, G: 0, B: 255, A: 128})

	dib := EncodeCF_DIB(img)
	wantLen := 40 + 2*2*4
	if len(dib) != wantLen {
		t.Fatalf("expected DIB len %d, got %d", wantLen, len(dib))
	}
	if biSize := binary.LittleEndian.Uint32(dib[0:4]); biSize != 40 {
		t.Fatalf("expected biSize=40, got %d", biSize)
	}
	if biW := int32(binary.LittleEndian.Uint32(dib[4:8])); biW != 2 {
		t.Fatalf("expected biWidth=2, got %d", biW)
	}
	if biH := int32(binary.LittleEndian.Uint32(dib[8:12])); biH != 2 {
		t.Fatalf("expected positive bottom-up biHeight=2, got %d", biH)
	}
	if bpp := binary.LittleEndian.Uint16(dib[14:16]); bpp != 32 {
		t.Fatalf("expected biBitCount=32, got %d", bpp)
	}

	// Row 0 in bottom-up DIB is image row y=1 (bottom-left pixel at offset 40)
	b0, g0, r0, a0 := dib[40], dib[41], dib[42], dib[43]
	if b0 != 255 || r0 < 120 || r0 > 135 || g0 < 120 || g0 > 135 || a0 != 255 {
		t.Fatalf("unexpected bottom-left composited BGRA: (%d,%d,%d,%d)", b0, g0, r0, a0)
	}
	// Row 1 in bottom-up DIB is image row y=0 (top-left pixel at offset 40+8)
	b1, g1, r1, a1 := dib[48], dib[49], dib[50], dib[51]
	if r1 != 255 || g1 != 0 || b1 != 0 || a1 != 255 {
		t.Fatalf("unexpected top-left opaque red BGRA: (%d,%d,%d,%d)", b1, g1, r1, a1)
	}
}

func TestBuildFileURI_Escaping(t *testing.T) {
	uri := BuildFileURI("/tmp/my capture/截图 01.png")
	if !strings.HasPrefix(uri, "file:///tmp/my%20capture/") || !strings.HasSuffix(uri, "%2001.png") {
		t.Fatalf("unexpected escaped file URI: %s", uri)
	}
}
