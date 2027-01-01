package screencap

import (
	"errors"
	"image"
	"image/color"
	"image/draw"
	"strings"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/aztec"
	"github.com/makiuchi-d/gozxing/datamatrix"
	"github.com/makiuchi-d/gozxing/multi/qrcode"
	"github.com/makiuchi-d/gozxing/oned"
	qr "github.com/makiuchi-d/gozxing/qrcode"
)

// decodeBarcodeBuiltIn runs a 100% pure-Go (CGO_ENABLED=0) multi-format QR & barcode decoder
// supporting multiple QR codes, DataMatrix, Aztec, and 1D barcodes (Code128/39/93, EAN-13/8,
// UPC-A/E, ITF, Codabar), with automatic quiet-zone padding, dark-mode inversion, upscaling,
// and 90/180/270-degree rotation retries.
func decodeBarcodeBuiltIn(img image.Image) (ExtractResult, error) {
	if img == nil {
		return ExtractResult{}, errors.New("no image to scan")
	}
	base := ToNRGBA(img)
	// Add a white quiet-zone border so tightly cropped QR/barcodes still decode reliably.
	padded := padImageWhite(base, 24)

	hints := map[gozxing.DecodeHintType]interface{}{
		gozxing.DecodeHintType_TRY_HARDER:    true,
		gozxing.DecodeHintType_CHARACTER_SET: "UTF-8",
	}

	candidates := []*image.NRGBA{
		padded,
		InvertColors(padded), // Dark-mode / white-on-black QR codes
	}
	// Upscale small selections (e.g. tiny QR codes on screen) to improve finder pattern detection.
	b := padded.Bounds()
	if b.Dx() < 420 || b.Dy() < 420 {
		up := ResizeBilinear(padded, b.Dx()*2, b.Dy()*2)
		candidates = append(candidates, up, InvertColors(up))
	}
	// Rotated variants (90, 180, 270 deg) for sideways 1D barcodes and rotated 2D codes.
	r90 := Rotate90CW(padded)
	r180 := Rotate90CW(r90)
	r270 := Rotate90CW(r180)
	candidates = append(candidates, r90, r180, r270)

	// 1. Try multi-QR detection first so screenshots containing multiple QR codes return all of them.
	multiQR := qrcode.NewQRCodeMultiReader()
	for _, cand := range candidates[:min(4, len(candidates))] {
		bmp, err := gozxing.NewBinaryBitmapFromImage(cand)
		if err != nil {
			continue
		}
		if results, err := multiQR.DecodeMultiple(bmp, hints); err == nil && len(results) > 0 {
			seen := map[string]struct{}{}
			var lines []string
			for _, res := range results {
				if txt := strings.TrimSpace(res.GetText()); txt != "" {
					if _, dup := seen[txt]; !dup {
						seen[txt] = struct{}{}
						lines = append(lines, txt)
					}
				}
			}
			if len(lines) > 0 {
				return ExtractResult{
					Text:   strings.Join(lines, "\n"),
					Engine: "builtin-gozxing-qr",
				}, nil
			}
		}
	}

	// 2. Try single-code readers across all 2D & 1D symbologies and orientation/inversion candidates.
	readers := []struct {
		name   string
		reader gozxing.Reader
	}{
		{"builtin-gozxing-qr", qr.NewQRCodeReader()},
		{"builtin-gozxing-code128", oned.NewCode128Reader()},
		{"builtin-gozxing-upcean", oned.NewMultiFormatUPCEANReader(hints)},
		{"builtin-gozxing-code39", oned.NewCode39Reader()},
		{"builtin-gozxing-code93", oned.NewCode93Reader()},
		{"builtin-gozxing-itf", oned.NewITFReader()},
		{"builtin-gozxing-codabar", oned.NewCodaBarReader()},
		{"builtin-gozxing-datamatrix", datamatrix.NewDataMatrixReader()},
		{"builtin-gozxing-aztec", aztec.NewAztecReader()},
	}
	for _, cand := range candidates {
		bmp, err := gozxing.NewBinaryBitmapFromImage(cand)
		if err != nil {
			continue
		}
		for _, rd := range readers {
			if res, err := rd.reader.Decode(bmp, hints); err == nil && res != nil {
				if txt := strings.TrimSpace(res.GetText()); txt != "" {
					return ExtractResult{
						Text:   txt,
						Engine: rd.name,
					}, nil
				}
			}
		}
	}

	return ExtractResult{}, errors.New("no QR code or barcode detected in image")
}

func padImageWhite(src *image.NRGBA, margin int) *image.NRGBA {
	if src == nil || margin <= 0 {
		return src
	}
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx()+margin*2, b.Dy()+margin*2))
	fillSolid(dst, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	// Composite over white so transparent-background QR codes have clean white modules.
	flat := CompositeAlphaBackground(src, AlphaBgWhite)
	draw.Draw(dst, image.Rect(margin, margin, margin+b.Dx(), margin+b.Dy()), flat, flat.Bounds().Min, draw.Src)
	return dst
}
