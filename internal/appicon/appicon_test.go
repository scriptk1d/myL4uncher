package appicon

import (
	"bytes"
	"image/png"
	"testing"
)

func TestEmbeddedAppIconsValid(t *testing.T) {
	for _, tc := range []struct {
		name string
		data []byte
		size int
	}{
		{"PNG256", PNG256(), 256},
		{"PNG64", PNG64(), 64},
		{"PNG32", PNG32(), 32},
	} {
		if len(tc.data) == 0 {
			t.Fatalf("%s is empty", tc.name)
		}
		img, err := png.Decode(bytes.NewReader(tc.data))
		if err != nil {
			t.Fatalf("%s decode failed: %v", tc.name, err)
		}
		if img.Bounds().Dx() != tc.size || img.Bounds().Dy() != tc.size {
			t.Fatalf("%s expected %dx%d, got %v", tc.name, tc.size, tc.size, img.Bounds())
		}
	}
	if !bytes.Contains(SVG(), []byte("<svg")) {
		t.Fatalf("expected valid embedded SVG")
	}
}
