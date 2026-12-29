package colornotes

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"path/filepath"
	"strings"
	"testing"

	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/store"
	"github.com/scriptk1d/nothing/ui"
)

func TestParseCSSColorFormats(t *testing.T) {
	cases := []struct {
		in      string
		r, g, b uint8
	}{
		{"#f00", 255, 0, 0},
		{"#0f08", 0, 255, 0},
		{"#1e293b", 0x1e, 0x29, 0x3b},
		{"#1e293bcc", 0x1e, 0x29, 0x3b},
		{"rgb(10, 20, 30)", 10, 20, 30},
		{"rgba(10, 20, 30, 0.5)", 10, 20, 30},
		{"hsl(0, 100%, 50%)", 255, 0, 0},
		{"hsla(120, 100%, 50%, 0.75)", 0, 255, 0},
		{"hsl(240, 100%, 50%)", 0, 0, 255},
	}
	for _, tc := range cases {
		col, ok := parseCSSColor(tc.in)
		if !ok {
			t.Errorf("parseCSSColor(%q) failed", tc.in)
			continue
		}
		if col.R != tc.r || col.G != tc.g || col.B != tc.b {
			t.Errorf("parseCSSColor(%q) = (%d,%d,%d), want (%d,%d,%d)", tc.in, col.R, col.G, col.B, tc.r, tc.g, tc.b)
		}
	}
}

func TestRGBToOKLCH(t *testing.T) {
	white := formatOKLCH(255, 255, 255)
	if !strings.HasPrefix(white, "oklch(100.0% 0.000") {
		t.Fatalf("unexpected OKLCH for white: %s", white)
	}
	black := formatOKLCH(0, 0, 0)
	if !strings.HasPrefix(black, "oklch(0.0% 0.000") {
		t.Fatalf("unexpected OKLCH for black: %s", black)
	}
	l, c, _ := rgbToOKLCH(255, 0, 0)
	if l < 0.5 || l > 0.75 || c < 0.2 {
		t.Fatalf("unexpected OKLCH for red: L=%.4f C=%.4f", l, c)
	}
}

func TestExtractDominantColorsAndImageInfoSession(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 40, 20))
	for y := 0; y < 20; y++ {
		for x := 0; x < 40; x++ {
			if x < 30 {
				img.Set(x, y, color.NRGBA{R: 30, G: 120, B: 240, A: 255})
			} else {
				img.Set(x, y, color.NRGBA{R: 240, G: 80, B: 40, A: 255})
			}
		}
	}

	pal := ExtractDominantColors(img, 4)
	if len(pal) < 2 {
		t.Fatalf("expected at least 2 dominant colors, got %d", len(pal))
	}
	if pal[0].Hex != "#1E78F0" {
		t.Fatalf("expected primary color #1E78F0, got %s", pal[0].Hex)
	}
	if pal[1].Hex != "#F05028" {
		t.Fatalf("expected secondary color #F05028, got %s", pal[1].Hex)
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}

	prov := NewProvider(store.NewNotesStore(filepath.Join(t.TempDir(), "notes.json")))
	sess := prov.OpenSession(core.SessionContext{
		FeatureCode:    "color.image_info",
		Payload:        core.InspectImage(buf.Bytes()),
		SubInput:       ui.NewSignal(""),
		SubPlaceholder: ui.NewSignal(""),
	})
	if sess == nil {
		t.Fatal("expected non-nil imageInfoSession")
	}
	tt := ui.NewTester(sess.Render, 820, 560)
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("color.image_info has untracked signal reads: %v", u)
	}
	if len(sess.Actions()) == 0 {
		t.Fatalf("expected color.image_info to expose Actions()")
	}
	sess.Close()
}

func TestParseOKLCHColor(t *testing.T) {
	col, ok := parseCSSColor("oklch(100% 0 0)")
	if !ok || col.R != 255 || col.G != 255 || col.B != 255 {
		t.Fatalf("expected white for oklch(100%% 0 0), got (%d,%d,%d) ok=%v", col.R, col.G, col.B, ok)
	}
	colRed, ok := parseCSSColor("oklch(62.8% 0.258 29.2deg / 0.5)")
	if !ok || colRed.R < 240 || colRed.G > 25 || colRed.B > 25 {
		t.Fatalf("expected near-red for oklch(62.8%% 0.258 29.2deg), got (%d,%d,%d) ok=%v", colRed.R, colRed.G, colRed.B, ok)
	}
}
