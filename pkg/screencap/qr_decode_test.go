package screencap

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"strings"
	"testing"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/oned"
	"github.com/makiuchi-d/gozxing/qrcode"
)

func makeTestQR(t *testing.T, payload string, size int, margin int) *image.NRGBA {
	t.Helper()
	w := qrcode.NewQRCodeWriter()
	hints := map[gozxing.EncodeHintType]interface{}{
		gozxing.EncodeHintType_CHARACTER_SET: "UTF-8",
		gozxing.EncodeHintType_MARGIN:        margin,
	}
	bm, err := w.Encode(payload, gozxing.BarcodeFormat_QR_CODE, size, size, hints)
	if err != nil {
		t.Fatalf("encode QR failed: %v", err)
	}
	return ToNRGBA(bm)
}

func makeTestCode128(t *testing.T, payload string, width, height int) *image.NRGBA {
	t.Helper()
	w := oned.NewCode128Writer()
	bm, err := w.Encode(payload, gozxing.BarcodeFormat_CODE_128, width, height, nil)
	if err != nil {
		t.Fatalf("encode Code128 failed: %v", err)
	}
	return ToNRGBA(bm)
}

func TestBuiltInQRAndBarcodeDecoding(t *testing.T) {
	ctx := context.Background()

	t.Run("StandardURLAndUTF8", func(t *testing.T) {
		payload := "https://example.com/myl4uncher?lang=\u4e2d\u6587&ok=1"
		img := makeTestQR(t, payload, 240, 2)
		res, err := DecodeBarcode(ctx, img)
		if err != nil {
			t.Fatalf("DecodeBarcode failed: %v", err)
		}
		if res.Text != payload {
			t.Fatalf("expected %q, got %q (engine=%s)", payload, res.Text, res.Engine)
		}
		if !strings.HasPrefix(res.Engine, "builtin-gozxing") {
			t.Fatalf("expected built-in gozxing engine, got %q", res.Engine)
		}
	})

	t.Run("TightlyCroppedZeroMarginQR", func(t *testing.T) {
		payload := "ZERO-MARGIN-CROPPED-QR"
		img := makeTestQR(t, payload, 180, 0)
		res, err := DecodeBarcode(ctx, img)
		if err != nil {
			t.Fatalf("DecodeBarcode failed on zero-margin QR: %v", err)
		}
		if res.Text != payload {
			t.Fatalf("expected %q, got %q", payload, res.Text)
		}
	})

	t.Run("DarkModeInvertedQR", func(t *testing.T) {
		payload := "DARK-MODE-WHITE-ON-BLACK"
		img := InvertColors(makeTestQR(t, payload, 220, 2))
		res, err := DecodeBarcode(ctx, img)
		if err != nil {
			t.Fatalf("DecodeBarcode failed on inverted QR: %v", err)
		}
		if res.Text != payload {
			t.Fatalf("expected %q, got %q", payload, res.Text)
		}
	})

	t.Run("Rotated90QR", func(t *testing.T) {
		payload := "ROTATED-90-DEGREES"
		img := Rotate90CW(makeTestQR(t, payload, 220, 2))
		res, err := DecodeBarcode(ctx, img)
		if err != nil {
			t.Fatalf("DecodeBarcode failed on rotated QR: %v", err)
		}
		if res.Text != payload {
			t.Fatalf("expected %q, got %q", payload, res.Text)
		}
	})

	t.Run("MultipleQRCodesInOneImage", func(t *testing.T) {
		q1 := makeTestQR(t, "FIRST-QR-CODE", 200, 2)
		q2 := makeTestQR(t, "SECOND-QR-CODE", 200, 2)
		canvas := image.NewNRGBA(image.Rect(0, 0, 480, 260))
		fillSolid(canvas, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
		draw.Draw(canvas, image.Rect(20, 30, 220, 230), q1, image.Point{}, draw.Src)
		draw.Draw(canvas, image.Rect(260, 30, 460, 230), q2, image.Point{}, draw.Src)
		res, err := DecodeBarcode(ctx, canvas)
		if err != nil {
			t.Fatalf("DecodeBarcode failed on multi-QR canvas: %v", err)
		}
		if !strings.Contains(res.Text, "FIRST-QR-CODE") || !strings.Contains(res.Text, "SECOND-QR-CODE") {
			t.Fatalf("expected both QR payloads, got %q", res.Text)
		}
	})

	t.Run("OneDCode128Barcode", func(t *testing.T) {
		payload := "MYL4-123456"
		img := makeTestCode128(t, payload, 360, 100)
		res, err := DecodeBarcode(ctx, img)
		if err != nil {
			t.Fatalf("DecodeBarcode failed on Code128: %v", err)
		}
		if res.Text != payload {
			t.Fatalf("expected %q, got %q", payload, res.Text)
		}
	})

	t.Run("BlankImageReturnsError", func(t *testing.T) {
		blank := NewWhiteboard(200, 200, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
		if _, err := DecodeBarcode(ctx, blank); err == nil {
			t.Fatal("expected error when decoding blank image")
		}
	})
}

func TestStepBadgeCompactSizing(t *testing.T) {
	// Default compact slot-1 badge (22px diameter -> 11px radius).
	a := Annotation{
		ID:          1,
		Tool:        ToolNumber,
		X:           100,
		Y:           100,
		Color:       FromNRGBA(color.NRGBA{R: 239, G: 68, B: 68, A: 255}),
		StrokeWidth: 22,
		StepNumber:  1,
		FontScale:   2,
	}
	r := stepBadgeRadius(a)
	if r != 11 {
		t.Fatalf("expected compact radius 11 for 22px diameter, got %v", r)
	}
	x0, y0, x1, y1 := AnnotationBounds(a)
	if x1-x0 > 28 || y1-y0 > 28 {
		t.Fatalf("expected compact badge bounds <= 28px, got (%v,%v)-(%v,%v)", x0, y0, x1, y1)
	}
	if !hitAnnotation(a, 100, 100, 4) {
		t.Fatal("expected center of step badge to hit")
	}
	if hitAnnotation(a, 130, 100, 4) {
		t.Fatal("expected point outside compact badge radius not to hit")
	}

	// Render onto whiteboard and verify badge stays compact and paints center digits.
	base := NewWhiteboard(240, 240, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	doc := NewDocument(base)
	doc.Add(a)
	out := doc.Render()
	// Far outside compact 11px radius (e.g. +20px away) must remain untouched white.
	far := out.NRGBAAt(120, 100)
	if far.R != 255 || far.G != 255 || far.B != 255 {
		t.Fatalf("expected pixel 20px away from compact badge center to stay white, got %+v", far)
	}
	// Inside badge ring (e.g. 8px from center) should be red fill.
	ring := out.NRGBAAt(108, 100)
	if ring.R < 200 || ring.G > 100 || ring.B > 100 {
		t.Fatalf("expected red badge pixel at r=8px, got %+v", ring)
	}
}
