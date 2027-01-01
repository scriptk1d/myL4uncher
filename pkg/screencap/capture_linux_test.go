//go:build linux

package screencap

import "testing"

func TestDecodeQImageRawFormats(t *testing.T) {
	// Format 4: QImage::Format_RGB32 (little-endian BGRX)
	rawRGB32 := []byte{
		0x33, 0x22, 0x11, 0x00, // (0,0) -> R=0x11, G=0x22, B=0x33, A=0xFF
		0xAA, 0xBB, 0xCC, 0x00, // (1,0) -> R=0xCC, G=0xBB, B=0xAA, A=0xFF
	}
	img, err := decodeQImageRaw(rawRGB32, 2, 1, 8, 4)
	if err != nil {
		t.Fatalf("format 4 decode failed: %v", err)
	}
	c0 := img.NRGBAAt(0, 0)
	if c0.R != 0x11 || c0.G != 0x22 || c0.B != 0x33 || c0.A != 0xFF {
		t.Fatalf("format 4 pixel(0,0) mismatch: %+v", c0)
	}

	// Format 6: QImage::Format_ARGB32_Premultiplied (little-endian BGRA, 50% alpha)
	rawPremul := []byte{
		0x00, 0x40, 0x80, 0x80, // premul B=0, G=64, R=128, A=128 -> unpremul R=255, G=127, B=0, A=128
	}
	img, err = decodeQImageRaw(rawPremul, 1, 1, 4, 6)
	if err != nil {
		t.Fatalf("format 6 decode failed: %v", err)
	}
	cp := img.NRGBAAt(0, 0)
	if cp.R < 254 || cp.G < 126 || cp.G > 128 || cp.B != 0 || cp.A != 0x80 {
		t.Fatalf("format 6 pixel mismatch: %+v", cp)
	}

	// Format 17: QImage::Format_RGBA8888
	rawRGBA := []byte{0x10, 0x20, 0x30, 0xF0}
	img, err = decodeQImageRaw(rawRGBA, 1, 1, 4, 17)
	if err != nil {
		t.Fatalf("format 17 decode failed: %v", err)
	}
	c17 := img.NRGBAAt(0, 0)
	if c17.R != 0x10 || c17.G != 0x20 || c17.B != 0x30 || c17.A != 0xF0 {
		t.Fatalf("format 17 pixel mismatch: %+v", c17)
	}

	// Format 13: QImage::Format_RGB888 (with row padding stride=4)
	rawRGB888 := []byte{0x55, 0x66, 0x77, 0x00}
	img, err = decodeQImageRaw(rawRGB888, 1, 1, 4, 13)
	if err != nil {
		t.Fatalf("format 13 decode failed: %v", err)
	}
	c13 := img.NRGBAAt(0, 0)
	if c13.R != 0x55 || c13.G != 0x66 || c13.B != 0x77 || c13.A != 0xFF {
		t.Fatalf("format 13 pixel mismatch: %+v", c13)
	}

	// Format 29: QImage::Format_BGR888
	rawBGR888 := []byte{0x77, 0x66, 0x55, 0x00}
	img, err = decodeQImageRaw(rawBGR888, 1, 1, 4, 29)
	if err != nil {
		t.Fatalf("format 29 decode failed: %v", err)
	}
	c29 := img.NRGBAAt(0, 0)
	if c29.R != 0x55 || c29.G != 0x66 || c29.B != 0x77 || c29.A != 0xFF {
		t.Fatalf("format 29 pixel mismatch: %+v", c29)
	}

	// Boundary checks: invalid stride, short payload, unsupported format
	if _, err := decodeQImageRaw(rawRGBA, 2, 1, 4, 17); err == nil {
		t.Fatal("expected error for stride smaller than width*4")
	}
	if _, err := decodeQImageRaw(rawRGBA[:2], 1, 1, 4, 17); err == nil {
		t.Fatal("expected error for truncated payload")
	}
	if _, err := decodeQImageRaw(rawRGBA, 1, 1, 4, 999); err == nil {
		t.Fatal("expected error for unsupported QImage format")
	}
}
