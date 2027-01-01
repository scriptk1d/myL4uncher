package screencap

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// AlphaBackgroundMode controls how transparent pixels are displayed behind pinned or previewed images.
type AlphaBackgroundMode string

const (
	AlphaBgCheckerboard AlphaBackgroundMode = "checkerboard"
	AlphaBgTransparent  AlphaBackgroundMode = "transparent"
	AlphaBgWhite        AlphaBackgroundMode = "white"
	AlphaBgBlack        AlphaBackgroundMode = "black"
)

// ExportStyle configures optional drop shadow, border, and rounded-corner framing when saving or copying.
type ExportStyle struct {
	CornerRadius int
	BorderWidth  int
	BorderColor  color.NRGBA
	ShadowRadius int
	ShadowOffset image.Point
	ShadowColor  color.NRGBA
	Padding      int
	Background   color.NRGBA // Alpha 0 keeps transparent outer canvas
}

// DefaultShadowExportStyle returns a clean desktop presentation frame with soft drop shadow.
func DefaultShadowExportStyle() ExportStyle {
	return ExportStyle{
		CornerRadius: 10,
		BorderWidth:  1,
		BorderColor:  color.NRGBA{R: 255, G: 255, B: 255, A: 64},
		ShadowRadius: 18,
		ShadowOffset: image.Pt(0, 8),
		ShadowColor:  color.NRGBA{R: 0, G: 0, B: 0, A: 115},
		Padding:      28,
		Background:   color.NRGBA{R: 0, G: 0, B: 0, A: 0},
	}
}

// ColorSample holds the sampled pixel color in multiple developer-friendly representations.
type ColorSample struct {
	X, Y  int
	RGBA  color.NRGBA
	Hex   string
	RGB   string
	HSL   string
	Valid bool
}

// ToNRGBA converts any image.Image into a freshly allocated 0-origin *image.NRGBA.
func ToNRGBA(src image.Image) *image.NRGBA {
	if src == nil {
		return image.NewNRGBA(image.Rect(0, 0, 1, 1))
	}
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return dst
}

// CloneNRGBA returns an independent deep copy of src.
func CloneNRGBA(src *image.NRGBA) *image.NRGBA {
	if src == nil {
		return nil
	}
	dst := image.NewNRGBA(src.Bounds())
	copy(dst.Pix, src.Pix)
	return dst
}

// Crop extracts r intersected with src bounds and resets origin to (0,0).
func Crop(src *image.NRGBA, r image.Rectangle) *image.NRGBA {
	if src == nil {
		return nil
	}
	clamped := r.Canon().Intersect(src.Bounds())
	if clamped.Empty() {
		return CloneNRGBA(src)
	}
	dst := image.NewNRGBA(image.Rect(0, 0, clamped.Dx(), clamped.Dy()))
	draw.Draw(dst, dst.Bounds(), src, clamped.Min, draw.Src)
	return dst
}

// ApplyRoundedCorners masks the four corners of src with smooth anti-aliased alpha transitions.
func ApplyRoundedCorners(src *image.NRGBA, radius int) *image.NRGBA {
	if src == nil || radius <= 0 {
		return CloneNRGBA(src)
	}
	dst := CloneNRGBA(src)
	b := dst.Bounds()
	w, h := b.Dx(), b.Dy()
	maxR := min(w, h) / 2
	if radius > maxR {
		radius = maxR
	}
	if radius <= 0 {
		return dst
	}
	rf := float64(radius)

	maskCorner := func(px, py int, cx, cy float64) {
		dx := float64(px) + 0.5 - cx
		dy := float64(py) + 0.5 - cy
		dist := math.Hypot(dx, dy)
		if dist <= rf-0.5 {
			return
		}
		off := dst.PixOffset(b.Min.X+px, b.Min.Y+py)
		if dist >= rf+0.5 {
			dst.Pix[off+3] = 0
			return
		}
		cov := clamp01(rf + 0.5 - dist)
		dst.Pix[off+3] = uint8(math.Round(float64(dst.Pix[off+3]) * cov))
	}

	for y := 0; y < radius; y++ {
		for x := 0; x < radius; x++ {
			maskCorner(x, y, rf, rf)
			maskCorner(w-1-x, y, float64(w)-rf, rf)
			maskCorner(x, h-1-y, rf, float64(h)-rf)
			maskCorner(w-1-x, h-1-y, float64(w)-rf, float64(h)-rf)
		}
	}
	return dst
}

// ApplyBorderAndShadow frames src with optional rounded corners, border, padding, and soft drop shadow.
func ApplyBorderAndShadow(src *image.NRGBA, style ExportStyle) *image.NRGBA {
	if src == nil {
		return nil
	}
	base := src
	if style.CornerRadius > 0 {
		base = ApplyRoundedCorners(base, style.CornerRadius)
	}
	pad := style.Padding
	if pad < 0 {
		pad = 0
	}
	bw := style.BorderWidth
	if bw < 0 {
		bw = 0
	}
	if style.ShadowRadius > 0 && pad < style.ShadowRadius+absInt(style.ShadowOffset.Y) {
		pad = style.ShadowRadius + absInt(style.ShadowOffset.Y) + 4
	}
	w, h := base.Bounds().Dx(), base.Bounds().Dy()
	outW := w + 2*(pad+bw)
	outH := h + 2*(pad+bw)
	out := image.NewNRGBA(image.Rect(0, 0, outW, outH))

	if style.Background.A > 0 {
		fillSolid(out, style.Background)
	}

	if style.ShadowRadius > 0 && style.ShadowColor.A > 0 {
		shadowShape := image.NewNRGBA(image.Rect(0, 0, w+2*bw, h+2*bw))
		fillSolid(shadowShape, style.ShadowColor)
		if style.CornerRadius > 0 {
			shadowShape = ApplyRoundedCorners(shadowShape, style.CornerRadius+bw)
		}
		shadowMask := image.NewNRGBA(image.Rect(0, 0, outW, outH))
		sx0 := pad + style.ShadowOffset.X
		sy0 := pad + style.ShadowOffset.Y
		draw.Draw(shadowMask, image.Rect(sx0, sy0, sx0+w+2*bw, sy0+h+2*bw), shadowShape, image.Point{}, draw.Src)
		blurred := boxBlurNRGBA(shadowMask, max(1, style.ShadowRadius/2))
		blurred = boxBlurNRGBA(blurred, max(1, style.ShadowRadius/2))
		// Punch out interior behind base so transparent whiteboards keep clean RGBA interior while preserving outer shadow.
		draw.Draw(out, out.Bounds(), blurred, image.Point{}, draw.Over)
		if style.Background.A == 0 {
			innerMask := image.NewNRGBA(image.Rect(0, 0, w, h))
			fillSolid(innerMask, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
			if style.CornerRadius > 0 {
				innerMask = ApplyRoundedCorners(innerMask, style.CornerRadius)
			}
			for y := 0; y < h; y++ {
				for x := 0; x < w; x++ {
					ma := innerMask.NRGBAAt(x, y).A
					if ma == 0 {
						continue
					}
					off := out.PixOffset(pad+bw+x, pad+bw+y)
					if ma == 255 {
						out.Pix[off+0], out.Pix[off+1], out.Pix[off+2], out.Pix[off+3] = 0, 0, 0, 0
					} else {
						keep := 1.0 - float64(ma)/255.0
						out.Pix[off+3] = uint8(math.Round(float64(out.Pix[off+3]) * keep))
					}
				}
			}
		}
	}

	if bw > 0 && style.BorderColor.A > 0 {
		borderImg := image.NewNRGBA(image.Rect(0, 0, w+2*bw, h+2*bw))
		fillSolid(borderImg, style.BorderColor)
		if style.CornerRadius > 0 {
			borderImg = ApplyRoundedCorners(borderImg, style.CornerRadius+bw)
		}
		// Hollow out the interior so BorderColor never contaminates transparent content (C23 + C24).
		innerMask := image.NewNRGBA(image.Rect(0, 0, w, h))
		fillSolid(innerMask, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
		if style.CornerRadius > 0 {
			innerMask = ApplyRoundedCorners(innerMask, style.CornerRadius)
		}
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				ma := innerMask.NRGBAAt(x, y).A
				if ma == 0 {
					continue
				}
				off := borderImg.PixOffset(bw+x, bw+y)
				if ma == 255 {
					borderImg.Pix[off+0], borderImg.Pix[off+1], borderImg.Pix[off+2], borderImg.Pix[off+3] = 0, 0, 0, 0
				} else {
					keep := 1.0 - float64(ma)/255.0
					borderImg.Pix[off+3] = uint8(math.Round(float64(borderImg.Pix[off+3]) * keep))
				}
			}
		}
		draw.Draw(out, image.Rect(pad, pad, pad+w+2*bw, pad+h+2*bw), borderImg, image.Point{}, draw.Over)
	}

	draw.Draw(out, image.Rect(pad+bw, pad+bw, pad+bw+w, pad+bw+h), base, base.Bounds().Min, draw.Over)
	return out
}

// ToGrayscale returns a luminance-converted grayscale copy of src preserving alpha.
func ToGrayscale(src *image.NRGBA) *image.NRGBA {
	if src == nil {
		return nil
	}
	dst := CloneNRGBA(src)
	for i := 0; i < len(dst.Pix); i += 4 {
		y := uint8(math.Round(0.299*float64(dst.Pix[i]) + 0.587*float64(dst.Pix[i+1]) + 0.114*float64(dst.Pix[i+2])))
		dst.Pix[i] = y
		dst.Pix[i+1] = y
		dst.Pix[i+2] = y
	}
	return dst
}

// InvertColors returns a color-inverted copy of src preserving alpha.
func InvertColors(src *image.NRGBA) *image.NRGBA {
	if src == nil {
		return nil
	}
	dst := CloneNRGBA(src)
	for i := 0; i < len(dst.Pix); i += 4 {
		dst.Pix[i] = 255 - dst.Pix[i]
		dst.Pix[i+1] = 255 - dst.Pix[i+1]
		dst.Pix[i+2] = 255 - dst.Pix[i+2]
	}
	return dst
}

// Rotate90CW rotates src 90 degrees clockwise.
func Rotate90CW(src *image.NRGBA) *image.NRGBA {
	if src == nil {
		return nil
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, h, w))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.SetNRGBA(h-1-y, x, src.NRGBAAt(src.Bounds().Min.X+x, src.Bounds().Min.Y+y))
		}
	}
	return dst
}

// Rotate90CCW rotates src 90 degrees counter-clockwise.
func Rotate90CCW(src *image.NRGBA) *image.NRGBA {
	if src == nil {
		return nil
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, h, w))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.SetNRGBA(y, w-1-x, src.NRGBAAt(src.Bounds().Min.X+x, src.Bounds().Min.Y+y))
		}
	}
	return dst
}

// FlipHorizontal mirrors src left-to-right.
func FlipHorizontal(src *image.NRGBA) *image.NRGBA {
	if src == nil {
		return nil
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.SetNRGBA(w-1-x, y, src.NRGBAAt(src.Bounds().Min.X+x, src.Bounds().Min.Y+y))
		}
	}
	return dst
}

// FlipVertical mirrors src top-to-bottom.
func FlipVertical(src *image.NRGBA) *image.NRGBA {
	if src == nil {
		return nil
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.SetNRGBA(x, h-1-y, src.NRGBAAt(src.Bounds().Min.X+x, src.Bounds().Min.Y+y))
		}
	}
	return dst
}

// ResizeBilinear resizes src to target dimensions using bilinear interpolation.
func ResizeBilinear(src *image.NRGBA, dstW, dstH int) *image.NRGBA {
	if src == nil || dstW <= 0 || dstH <= 0 {
		return CloneNRGBA(src)
	}
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	if sw == dstW && sh == dstH {
		return CloneNRGBA(src)
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	xRatio := float64(sw) / float64(dstW)
	yRatio := float64(sh) / float64(dstH)

	for y := 0; y < dstH; y++ {
		sy := (float64(y)+0.5)*yRatio - 0.5
		y0 := int(math.Floor(sy))
		y1 := y0 + 1
		fy := sy - float64(y0)
		y0 = clampInt(y0, 0, sh-1)
		y1 = clampInt(y1, 0, sh-1)
		for x := 0; x < dstW; x++ {
			sx := (float64(x)+0.5)*xRatio - 0.5
			x0 := int(math.Floor(sx))
			x1 := x0 + 1
			fx := sx - float64(x0)
			x0 = clampInt(x0, 0, sw-1)
			x1 = clampInt(x1, 0, sw-1)

			c00 := src.NRGBAAt(src.Bounds().Min.X+x0, src.Bounds().Min.Y+y0)
			c10 := src.NRGBAAt(src.Bounds().Min.X+x1, src.Bounds().Min.Y+y0)
			c01 := src.NRGBAAt(src.Bounds().Min.X+x0, src.Bounds().Min.Y+y1)
			c11 := src.NRGBAAt(src.Bounds().Min.X+x1, src.Bounds().Min.Y+y1)

			dst.SetNRGBA(x, y, color.NRGBA{
				R: bilerpU8(c00.R, c10.R, c01.R, c11.R, fx, fy),
				G: bilerpU8(c00.G, c10.G, c01.G, c11.G, fx, fy),
				B: bilerpU8(c00.B, c10.B, c01.B, c11.B, fx, fy),
				A: bilerpU8(c00.A, c10.A, c01.A, c11.A, fx, fy),
			})
		}
	}
	return dst
}

// CompositeAlphaBackground renders src over a selected background mode for alpha preview/pinning.
func CompositeAlphaBackground(src *image.NRGBA, mode AlphaBackgroundMode) *image.NRGBA {
	if src == nil || mode == AlphaBgTransparent {
		return CloneNRGBA(src)
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	bg := image.NewNRGBA(image.Rect(0, 0, w, h))
	switch mode {
	case AlphaBgWhite:
		fillSolid(bg, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	case AlphaBgBlack:
		fillSolid(bg, color.NRGBA{R: 18, G: 18, B: 22, A: 255})
	default: // checkerboard
		c1 := color.NRGBA{R: 214, G: 218, B: 224, A: 255}
		c2 := color.NRGBA{R: 176, G: 182, B: 192, A: 255}
		const cell = 10
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				if ((x/cell)+(y/cell))%2 == 0 {
					bg.SetNRGBA(x, y, c1)
				} else {
					bg.SetNRGBA(x, y, c2)
				}
			}
		}
	}
	draw.Draw(bg, bg.Bounds(), src, src.Bounds().Min, draw.Over)
	return bg
}

// SamplePixel samples a pixel at (x,y) and returns HEX, RGB, and HSL formatted color info.
func SamplePixel(src *image.NRGBA, x, y int) ColorSample {
	if src == nil || !image.Pt(x, y).In(src.Bounds()) {
		return ColorSample{}
	}
	c := src.NRGBAAt(x, y)
	h, s, l := rgbToHSL(c.R, c.G, c.B)
	return ColorSample{
		X:     x,
		Y:     y,
		RGBA:  c,
		Hex:   fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B),
		RGB:   fmt.Sprintf("rgb(%d, %d, %d)", c.R, c.G, c.B),
		HSL:   fmt.Sprintf("hsl(%d, %d%%, %d%%)", h, s, l),
		Valid: true,
	}
}

// RenderColorCard creates a crisp swatch card bitmap for editable color pinning.
func RenderColorCard(c color.NRGBA, w, h int) *image.NRGBA {
	if w < 120 {
		w = 240
	}
	if h < 80 {
		h = 150
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	swatchH := (h * 64) / 100
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if y < swatchH {
				img.SetNRGBA(x, y, color.NRGBA{R: c.R, G: c.G, B: c.B, A: 255})
			} else {
				img.SetNRGBA(x, y, color.NRGBA{R: 28, G: 30, B: 38, A: 255})
			}
		}
	}
	// Draw thin industrial 1px frame.
	border := color.NRGBA{R: 92, G: 98, B: 118, A: 255}
	for x := 0; x < w; x++ {
		img.SetNRGBA(x, 0, border)
		img.SetNRGBA(x, h-1, border)
	}
	for y := 0; y < h; y++ {
		img.SetNRGBA(0, y, border)
		img.SetNRGBA(w-1, y, border)
	}
	hexStr := fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
	rgbStr := fmt.Sprintf("RGB(%d,%d,%d)", c.R, c.G, c.B)
	drawBitmapText(img, 12, swatchH+12, hexStr, 2, color.NRGBA{R: 245, G: 247, B: 250, A: 255}, color.NRGBA{}, 0)
	drawBitmapText(img, 12, swatchH+32, rgbStr, 1, color.NRGBA{R: 180, G: 186, B: 204, A: 255}, color.NRGBA{}, 0)
	return img
}

// RenderTextCard renders plain clipboard text onto a clean dark/light card image for pinning.
func RenderTextCard(text string, dark bool) *image.NRGBA {
	lines := strings.Split(strings.ReplaceAll(strings.TrimSpace(text), "\r\n", "\n"), "\n")
	if len(lines) == 0 || (len(lines) == 1 && lines[0] == "") {
		lines = []string{"(empty)"}
	}
	if len(lines) > 28 {
		lines = append(lines[:27], "...")
	}
	maxCols := 16
	for _, ln := range lines {
		if len([]rune(ln)) > maxCols {
			maxCols = len([]rune(ln))
		}
	}
	if maxCols > 72 {
		maxCols = 72
	}
	w := maxCols*8 + 32
	h := len(lines)*16 + 28
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	bg := color.NRGBA{R: 24, G: 26, B: 34, A: 255}
	fg := color.NRGBA{R: 236, G: 240, B: 248, A: 255}
	border := color.NRGBA{R: 84, G: 92, B: 112, A: 255}
	if !dark {
		bg = color.NRGBA{R: 250, G: 251, B: 253, A: 255}
		fg = color.NRGBA{R: 28, G: 32, B: 42, A: 255}
		border = color.NRGBA{R: 188, G: 194, B: 208, A: 255}
	}
	fillSolid(img, bg)
	for x := 0; x < w; x++ {
		img.SetNRGBA(x, 0, border)
		img.SetNRGBA(x, h-1, border)
	}
	for y := 0; y < h; y++ {
		img.SetNRGBA(0, y, border)
		img.SetNRGBA(w-1, y, border)
	}
	for i, ln := range lines {
		if len(ln) > 72 {
			ln = ln[:72]
		}
		drawBitmapText(img, 16, 14+i*16, ln, 1, fg, color.NRGBA{}, 0)
	}
	return img
}

// EncodePNG encodes img into PNG bytes.
func EncodePNG(img image.Image) ([]byte, error) {
	if img == nil {
		return nil, fmt.Errorf("nil image")
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// SaveImage writes img atomically to dir using nameTemplate (supporting {date}, {time}, {w}, {h})
// and format ("png" or "jpg"). Transparent images saved as JPEG are composited over white.
// SaveImage atomically writes img to dir using nameTemplate and format ("png" or "jpg").
func SaveImage(img image.Image, dir, nameTemplate, format string) (string, error) {
	return SaveImageWithQuality(img, dir, nameTemplate, format, 92)
}

// SaveImageWithQuality atomically writes img to dir with selectable JPEG compression quality (50..100).
// PNG exports are always lossless.
func SaveImageWithQuality(img image.Image, dir, nameTemplate, format string, jpegQuality int) (string, error) {
	if img == nil {
		return "", fmt.Errorf("nil image")
	}
	if jpegQuality < 50 || jpegQuality > 100 {
		jpegQuality = 92
	}
	if strings.TrimSpace(dir) == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, "Pictures", "myL4uncher")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	now := time.Now()
	if strings.TrimSpace(nameTemplate) == "" {
		nameTemplate = "Capture_{date}_{time}"
	}
	b := img.Bounds()
	name := nameTemplate
	name = strings.ReplaceAll(name, "{date}", now.Format("20060102"))
	name = strings.ReplaceAll(name, "{time}", now.Format("150405"))
	name = strings.ReplaceAll(name, "{w}", fmt.Sprintf("%d", b.Dx()))
	name = strings.ReplaceAll(name, "{h}", fmt.Sprintf("%d", b.Dy()))
	ext := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(format), "."))
	if ext != "jpg" && ext != "jpeg" {
		ext = "png"
	}
	outPath := filepath.Join(dir, name+"."+ext)
	for i := 1; i < 1000; i++ {
		if _, err := os.Stat(outPath); os.IsNotExist(err) {
			break
		}
		outPath = filepath.Join(dir, fmt.Sprintf("%s_%d.%s", name, i, ext))
	}

	tmp, err := os.CreateTemp(dir, ".myl4uncher-save-*.tmp")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	cleanupTmp := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}

	if ext == "jpg" || ext == "jpeg" {
		// Opaque formats cannot store alpha; flatten transparent areas onto white cleanly (C16/C23).
		flat := CompositeAlphaBackground(ToNRGBA(img), AlphaBgWhite)
		if err := jpeg.Encode(tmp, flat, &jpeg.Options{Quality: jpegQuality}); err != nil {
			cleanupTmp()
			return "", err
		}
	} else {
		if err := png.Encode(tmp, img); err != nil {
			cleanupTmp()
			return "", err
		}
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := os.Rename(tmpPath, outPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	return outPath, nil
}

// FormatColor formats c into "hex", "hexa", "rgb", "rgba", or "hsl" string representations (P18).
func FormatColor(c color.NRGBA, format string) string {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "hexa":
		return fmt.Sprintf("#%02X%02X%02X%02X", c.R, c.G, c.B, c.A)
	case "rgb":
		return fmt.Sprintf("rgb(%d, %d, %d)", c.R, c.G, c.B)
	case "rgba":
		return fmt.Sprintf("rgba(%d, %d, %d, %.2f)", c.R, c.G, c.B, float64(c.A)/255.0)
	case "hsl":
		h, s, l := rgbToHSL(c.R, c.G, c.B)
		return fmt.Sprintf("hsl(%d, %d%%, %d%%)", h, s, l)
	default:
		if c.A < 255 {
			return fmt.Sprintf("#%02X%02X%02X%02X", c.R, c.G, c.B, c.A)
		}
		return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
	}
}

// ParseColorText parses #RGB, #RRGGBB, #RRGGBBAA, rgb(r,g,b), rgba(r,g,b,a), or hsl(h,s%,l%)
// returning the parsed color, detected format name, and ok=true on success (P18).
func ParseColorText(raw string) (color.NRGBA, string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return color.NRGBA{}, "", false
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "#") {
		hex := lower[1:]
		var r, g, b, a uint8 = 0, 0, 0, 255
		switch len(hex) {
		case 3:
			var r4, g4, b4 uint8
			if n, err := fmt.Sscanf(hex, "%1x%1x%1x", &r4, &g4, &b4); err == nil && n == 3 {
				return color.NRGBA{R: r4 * 17, G: g4 * 17, B: b4 * 17, A: 255}, "hex", true
			}
		case 6:
			if n, err := fmt.Sscanf(hex, "%02x%02x%02x", &r, &g, &b); err == nil && n == 3 {
				return color.NRGBA{R: r, G: g, B: b, A: 255}, "hex", true
			}
		case 8:
			if n, err := fmt.Sscanf(hex, "%02x%02x%02x%02x", &r, &g, &b, &a); err == nil && n == 4 {
				return color.NRGBA{R: r, G: g, B: b, A: a}, "hexa", true
			}
		}
		return color.NRGBA{}, "", false
	}
	if strings.HasPrefix(lower, "rgba(") && strings.HasSuffix(lower, ")") {
		body := lower[5 : len(lower)-1]
		var r, g, b int
		var af float64
		if n, err := fmt.Sscanf(strings.ReplaceAll(body, ",", " "), "%d %d %d %f", &r, &g, &b, &af); err == nil && n == 4 {
			if af > 1.0 && af <= 255.0 {
				af = af / 255.0
			}
			return color.NRGBA{
				R: uint8(clampInt(r, 0, 255)),
				G: uint8(clampInt(g, 0, 255)),
				B: uint8(clampInt(b, 0, 255)),
				A: uint8(clampInt(int(math.Round(clamp01(af)*255.0)), 0, 255)),
			}, "rgba", true
		}
	}
	if strings.HasPrefix(lower, "rgb(") && strings.HasSuffix(lower, ")") {
		body := lower[4 : len(lower)-1]
		var r, g, b int
		if n, err := fmt.Sscanf(strings.ReplaceAll(body, ",", " "), "%d %d %d", &r, &g, &b); err == nil && n == 3 {
			return color.NRGBA{
				R: uint8(clampInt(r, 0, 255)),
				G: uint8(clampInt(g, 0, 255)),
				B: uint8(clampInt(b, 0, 255)),
				A: 255,
			}, "rgb", true
		}
	}
	if strings.HasPrefix(lower, "hsl(") && strings.HasSuffix(lower, ")") {
		body := strings.ReplaceAll(strings.ReplaceAll(lower[4:len(lower)-1], "%", ""), ",", " ")
		var h, sat, lit float64
		if n, err := fmt.Sscanf(body, "%f %f %f", &h, &sat, &lit); err == nil && n == 3 {
			r, g, b := hslToRGB(h, sat/100.0, lit/100.0)
			return color.NRGBA{R: r, G: g, B: b, A: 255}, "hsl", true
		}
	}
	return color.NRGBA{}, "", false
}

func hslToRGB(h, s, l float64) (uint8, uint8, uint8) {
	h = math.Mod(h, 360)
	if h < 0 {
		h += 360
	}
	s = clamp01(s)
	l = clamp01(l)
	c := (1 - math.Abs(2*l-1)) * s
	x := c * (1 - math.Abs(math.Mod(h/60.0, 2)-1))
	m := l - c/2
	var r1, g1, b1 float64
	switch {
	case h < 60:
		r1, g1, b1 = c, x, 0
	case h < 120:
		r1, g1, b1 = x, c, 0
	case h < 180:
		r1, g1, b1 = 0, c, x
	case h < 240:
		r1, g1, b1 = 0, x, c
	case h < 300:
		r1, g1, b1 = x, 0, c
	default:
		r1, g1, b1 = c, 0, x
	}
	return uint8(clampInt(int(math.Round((r1+m)*255)), 0, 255)),
		uint8(clampInt(int(math.Round((g1+m)*255)), 0, 255)),
		uint8(clampInt(int(math.Round((b1+m)*255)), 0, 255))
}

func fillSolid(img *image.NRGBA, c color.NRGBA) {
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i+0] = c.R
		img.Pix[i+1] = c.G
		img.Pix[i+2] = c.B
		img.Pix[i+3] = c.A
	}
}

func bilerpU8(c00, c10, c01, c11 uint8, fx, fy float64) uint8 {
	top := float64(c00)*(1-fx) + float64(c10)*fx
	bot := float64(c01)*(1-fx) + float64(c11)*fx
	v := top*(1-fy) + bot*fy
	return uint8(clampInt(int(math.Round(v)), 0, 255))
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func rgbToHSL(r8, g8, b8 uint8) (int, int, int) {
	r := float64(r8) / 255.0
	g := float64(g8) / 255.0
	b := float64(b8) / 255.0
	mx := math.Max(r, math.Max(g, b))
	mn := math.Min(r, math.Min(g, b))
	l := (mx + mn) / 2.0
	var h, s float64
	if mx != mn {
		d := mx - mn
		if l > 0.5 {
			s = d / (2.0 - mx - mn)
		} else {
			s = d / (mx + mn)
		}
		switch mx {
		case r:
			h = (g - b) / d
			if g < b {
				h += 6
			}
		case g:
			h = (b-r)/d + 2
		case b:
			h = (r-g)/d + 4
		}
		h *= 60
	}
	return int(math.Round(h)), int(math.Round(s * 100)), int(math.Round(l * 100))
}
