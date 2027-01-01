package screencap

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

var (
	sysFontOnce sync.Once
	sysOTFont   *opentype.Font
)

func loadSystemOpenTypeFont() *opentype.Font {
	sysFontOnce.Do(func() {
		var candidates []string
		switch runtime.GOOS {
		case "windows":
			windir := os.Getenv("WINDIR")
			if windir == "" {
				windir = `C:\Windows`
			}
			candidates = []string{
				windir + `\Fonts\msyh.ttc`,
				windir + `\Fonts\msyh.ttf`,
				windir + `\Fonts\simhei.ttf`,
				windir + `\Fonts\segoeui.ttf`,
				windir + `\Fonts\arial.ttf`,
			}
		case "darwin":
			candidates = []string{
				"/System/Library/Fonts/PingFang.ttc",
				"/System/Library/Fonts/STHeiti Light.ttc",
				"/System/Library/Fonts/Hiragino Sans GB.ttc",
				"/System/Library/Fonts/Supplemental/Arial Unicode.ttf",
				"/System/Library/Fonts/Helvetica.ttc",
			}
		default:
			if fc, err := exec.LookPath("fc-match"); err == nil {
				for _, pat := range []string{"sans:lang=zh-cn", "sans:lang=zh", "sans"} {
					if out, err := exec.Command(fc, "-f", "%{file}", pat).Output(); err == nil {
						if p := strings.TrimSpace(string(out)); p != "" {
							candidates = append(candidates, p)
						}
					}
				}
			}
			candidates = append(candidates,
				"/usr/share/fonts/truetype/wqy/wqy-microhei.ttc",
				"/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc",
				"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
				"/usr/share/fonts/noto-cjk/NotoSansCJK-Regular.ttc",
				"/usr/share/fonts/google-noto-cjk/NotoSansCJK-Regular.ttc",
				"/usr/share/fonts/google-noto-sans-cjk-fonts/NotoSansCJK-Regular.ttc",
				"/usr/share/fonts/truetype/noto/NotoSansCJK-Regular.ttc",
				"/usr/share/fonts/adobe-source-han-sans/SourceHanSansCN-Regular.otf",
				"/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
				"/usr/share/fonts/TTF/DejaVuSans.ttf",
				"/usr/share/fonts/truetype/liberation/LiberationSans-Regular.ttf",
			)
		}
		for _, p := range candidates {
			data, err := os.ReadFile(p)
			if err != nil || len(data) < 256 {
				continue
			}
			if f, err := opentype.Parse(data); err == nil {
				sysOTFont = f
				return
			}
			if coll, err := opentype.ParseCollection(data); err == nil && coll.NumFonts() > 0 {
				if f, err := coll.Font(0); err == nil {
					sysOTFont = f
					return
				}
			}
		}
	})
	return sysOTFont
}

// drawCenteredBadgeGlyph draws a crisp anti-aliased OpenType number centered inside a step badge disc.
func drawCenteredBadgeGlyph(dst *image.NRGBA, cx, cy, r float64, label string, fg color.NRGBA) bool {
	ot := loadSystemOpenTypeFont()
	if ot == nil {
		return false
	}
	sz := math.Max(10, r*1.18)
	if len(label) >= 2 {
		sz = math.Max(9, r*0.95)
	}
	face, err := opentype.NewFace(ot, &opentype.FaceOptions{Size: sz, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return false
	}
	defer face.Close()
	d := &font.Drawer{
		Dst:  dst,
		Src:  image.NewUniform(fg),
		Face: face,
	}
	bounds, adv := d.BoundString(label)
	w := adv.Ceil()
	h := (bounds.Max.Y - bounds.Min.Y).Ceil()
	if w <= 0 || h <= 0 {
		return false
	}
	x := int(math.Round(cx - float64(w)*0.5))
	baselineY := int(math.Round(cy + float64(h)*0.5 - float64(bounds.Max.Y.Ceil())))
	d.Dot = fixed.P(x, baselineY)
	d.DrawString(label)
	return true
}

func textFontSizePx(scale int) float64 {
	s := clampInt(scale, 1, 8)
	return float64(10 + s*5)
}

// measureRichText returns pixel (width, height) for rendering txt at fontScale with padding.
func measureRichText(txt string, fontScale int) (int, int) {
	if txt == "" {
		txt = "Note"
	}
	lines := strings.Split(strings.ReplaceAll(txt, "\r\n", "\n"), "\n")
	padX, padY := 8, 6

	if ot := loadSystemOpenTypeFont(); ot != nil {
		sz := textFontSizePx(fontScale)
		if face, err := opentype.NewFace(ot, &opentype.FaceOptions{Size: sz, DPI: 72, Hinting: font.HintingFull}); err == nil {
			defer face.Close()
			d := &font.Drawer{Face: face}
			maxW := 0
			for _, ln := range lines {
				adv := d.MeasureString(ln).Ceil()
				if adv > maxW {
					maxW = adv
				}
			}
			lineH := int(math.Ceil(sz * 1.32))
			return max(24, maxW+padX*2), max(20, len(lines)*lineH+padY*2)
		}
	}

	scale := clampInt(fontScale, 1, 6)
	maxCols := 4
	for _, ln := range lines {
		if n := len([]rune(ln)); n > maxCols {
			maxCols = n
		}
	}
	return maxCols*6*scale + padX*2, len(lines)*(9*scale) + padY*2
}

// drawRichTextAnnotation renders Unicode/CJK text with optional background fill,
// custom stroke outline color & width, and arbitrary rotation.
func drawRichTextAnnotation(dst *image.NRGBA, a Annotation, fg color.NRGBA) {
	txt := a.Text
	if txt == "" {
		txt = "Note"
	}
	lines := strings.Split(strings.ReplaceAll(txt, "\r\n", "\n"), "\n")
	scale := clampInt(a.FontScale, 1, 8)
	outlineW := clampInt(int(math.Round(a.OutlineWidth)), 0, 8)
	outlineCol := a.OutlineColor.ToNRGBA()

	tw, th := measureRichText(txt, scale)
	margin := outlineW + 4
	bufW := tw + margin*2
	bufH := th + margin*2
	buf := image.NewNRGBA(image.Rect(0, 0, bufW, bufH))

	if a.Filled {
		bg := a.FillColor.ToNRGBA()
		if bg.A == 0 {
			bg = color.NRGBA{R: 18, G: 20, B: 28, A: 220}
		}
		fillShapeRectWithRadius(
			buf,
			float64(margin)+float64(tw)*0.5,
			float64(margin)+float64(th)*0.5,
			float64(tw)*0.5,
			float64(th)*0.5,
			a.CornerRadius,
			0,
			bg,
		)
	}

	const padX, padY = 8, 6
	renderedOT := false
	if ot := loadSystemOpenTypeFont(); ot != nil {
		sz := textFontSizePx(scale)
		if face, err := opentype.NewFace(ot, &opentype.FaceOptions{Size: sz, DPI: 72, Hinting: font.HintingFull}); err == nil {
			defer face.Close()
			metrics := face.Metrics()
			ascent := metrics.Ascent.Ceil()
			lineH := int(math.Ceil(sz * 1.32))
			drawPass := func(dx, dy int, col color.NRGBA) {
				d := &font.Drawer{
					Dst:  buf,
					Src:  image.NewUniform(col),
					Face: face,
				}
				for idx, ln := range lines {
					d.Dot = fixed.P(margin+padX+dx, margin+padY+ascent+idx*lineH+dy)
					d.DrawString(ln)
				}
			}
			if outlineW > 0 && outlineCol.A > 0 {
				for oy := -outlineW; oy <= outlineW; oy++ {
					for ox := -outlineW; ox <= outlineW; ox++ {
						if ox == 0 && oy == 0 {
							continue
						}
						if ox*ox+oy*oy > outlineW*outlineW+1 {
							continue
						}
						drawPass(ox, oy, outlineCol)
					}
				}
			}
			drawPass(0, 0, fg)
			renderedOT = true
		}
	}

	if !renderedOT {
		bScale := clampInt(scale, 1, 6)
		for idx, ln := range lines {
			drawBitmapText(buf, margin+padX, margin+padY+idx*(9*bScale), ln, bScale, fg, outlineCol, outlineW)
		}
	}

	// Blit buf onto dst at (a.X - margin, a.Y - margin), rotated around center if RotationDeg != 0.
	if math.Abs(a.RotationDeg) < 0.05 {
		ox := int(math.Round(a.X)) - margin
		oy := int(math.Round(a.Y)) - margin
		draw.Draw(dst, image.Rect(ox, oy, ox+bufW, oy+bufH), buf, image.Point{}, draw.Over)
		return
	}

	cx := a.X + float64(tw)*0.5
	cy := a.Y + float64(th)*0.5
	bufCX := float64(margin) + float64(tw)*0.5
	bufCY := float64(margin) + float64(th)*0.5
	diag := math.Hypot(float64(bufW)*0.5, float64(bufH)*0.5) + 2
	minX := clampInt(int(math.Floor(cx-diag)), dst.Bounds().Min.X, dst.Bounds().Max.X-1)
	maxX := clampInt(int(math.Ceil(cx+diag)), dst.Bounds().Min.X, dst.Bounds().Max.X-1)
	minY := clampInt(int(math.Floor(cy-diag)), dst.Bounds().Min.Y, dst.Bounds().Max.Y-1)
	maxY := clampInt(int(math.Ceil(cy+diag)), dst.Bounds().Min.Y, dst.Bounds().Max.Y-1)
	rad := -a.RotationDeg * math.Pi / 180.0
	cos, sin := math.Cos(rad), math.Sin(rad)
	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			dx, dy := float64(x)-cx, float64(y)-cy
			sx := int(math.Round(bufCX + dx*cos - dy*sin))
			sy := int(math.Round(bufCY + dx*sin + dy*cos))
			if sx >= 0 && sx < bufW && sy >= 0 && sy < bufH {
				c := buf.NRGBAAt(sx, sy)
				if c.A > 0 {
					blendPixel(dst, x, y, c)
				}
			}
		}
	}
}
