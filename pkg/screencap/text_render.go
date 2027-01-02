package screencap

import (
	"image"
	"image/color"
	"image/draw"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// FontOption describes an installed system font available for screenshot text annotations.
type FontOption struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

var (
	sysFontListOnce sync.Once
	sysFontList     []FontOption

	fontCacheMu sync.RWMutex
	fontCache   = map[string]*opentype.Font{}

	cjkFontOnce sync.Once
	cjkOTFont   *opentype.Font

	latinFontOnce sync.Once
	latinOTFont   *opentype.Font
)

func parseFontFile(path string) *opentype.Font {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	fontCacheMu.RLock()
	if f, ok := fontCache[path]; ok {
		fontCacheMu.RUnlock()
		return f
	}
	fontCacheMu.RUnlock()

	data, err := os.ReadFile(path)
	if err != nil || len(data) < 256 {
		return nil
	}
	var parsed *opentype.Font
	if f, err := opentype.Parse(data); err == nil {
		parsed = f
	} else if coll, err := opentype.ParseCollection(data); err == nil && coll.NumFonts() > 0 {
		// Prefer a font in the collection that covers common CJK runes if available.
		for i := 0; i < coll.NumFonts(); i++ {
			if f, err := coll.Font(i); err == nil {
				if parsed == nil {
					parsed = f
				}
				if fontHasRune(f, '中') {
					parsed = f
					break
				}
			}
		}
	}
	fontCacheMu.Lock()
	if len(fontCache) >= 4 {
		for k := range fontCache {
			delete(fontCache, k)
			if len(fontCache) < 4 {
				break
			}
		}
	}
	fontCache[path] = parsed
	fontCacheMu.Unlock()
	return parsed
}

func fontHasRune(f *opentype.Font, r rune) bool {
	if f == nil {
		return false
	}
	var buf sfnt.Buffer
	idx, err := f.GlyphIndex(&buf, r)
	return err == nil && idx != 0
}

func discoverCJKFontPaths() []string {
	var paths []string
	switch runtime.GOOS {
	case "windows":
		windir := os.Getenv("WINDIR")
		if windir == "" {
			windir = `C:\Windows`
		}
		paths = []string{
			filepath.Join(windir, "Fonts", "msyh.ttc"),
			filepath.Join(windir, "Fonts", "msyh.ttf"),
			filepath.Join(windir, "Fonts", "simhei.ttf"),
			filepath.Join(windir, "Fonts", "simsun.ttc"),
			filepath.Join(windir, "Fonts", "YuGothM.ttc"),
			filepath.Join(windir, "Fonts", "malgun.ttf"),
			filepath.Join(windir, "Fonts", "segoeui.ttf"),
		}
	case "darwin":
		paths = []string{
			"/System/Library/Fonts/PingFang.ttc",
			"/System/Library/Fonts/STHeiti Light.ttc",
			"/System/Library/Fonts/Hiragino Sans GB.ttc",
			"/System/Library/Fonts/Supplemental/Arial Unicode.ttf",
			"/System/Library/Fonts/Helvetica.ttc",
		}
	default:
		if fc, err := exec.LookPath("fc-match"); err == nil {
			for _, pat := range []string{
				"sans:lang=zh-cn",
				"sans:lang=zh-tw",
				"sans:lang=ja",
				"sans:lang=ko",
				"Noto Sans CJK SC",
				"Source Han Sans CN",
				"WenQuanYi Micro Hei",
				"sans",
			} {
				if out, err := exec.Command(fc, "-f", "%{file}", pat).Output(); err == nil {
					if p := strings.TrimSpace(string(out)); p != "" {
						paths = append(paths, p)
					}
				}
			}
		}
		paths = append(paths,
			"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/noto-cjk/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/google-noto-cjk/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/google-noto-sans-cjk-fonts/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/truetype/noto/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/noto/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/adobe-source-han-sans/SourceHanSansCN-Regular.otf",
			"/usr/share/fonts/truetype/wqy/wqy-microhei.ttc",
			"/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc",
			"/usr/share/fonts/wenquanyi/wqy-microhei/wqy-microhei.ttc",
			"/usr/share/fonts/wenquanyi/wqy-zenhei/wqy-zenhei.ttc",
			"/usr/share/fonts/truetype/droid/DroidSansFallbackFull.ttf",
			"/usr/share/fonts/truetype/arphic/uming.ttc",
			"/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
			"/usr/share/fonts/TTF/DejaVuSans.ttf",
			"/usr/share/fonts/truetype/liberation/LiberationSans-Regular.ttf",
		)
	}
	return paths
}

func loadCJKFallbackFont() *opentype.Font {
	cjkFontOnce.Do(func() {
		var firstValid *opentype.Font
		for _, p := range discoverCJKFontPaths() {
			f := parseFontFile(p)
			if f == nil {
				continue
			}
			if firstValid == nil {
				firstValid = f
			}
			if fontHasRune(f, '中') || fontHasRune(f, 'あ') || fontHasRune(f, '한') {
				cjkOTFont = f
				return
			}
		}
		cjkOTFont = firstValid
	})
	return cjkOTFont
}

func loadLatinFallbackFont() *opentype.Font {
	latinFontOnce.Do(func() {
		var paths []string
		switch runtime.GOOS {
		case "windows":
			windir := os.Getenv("WINDIR")
			if windir == "" {
				windir = `C:\Windows`
			}
			paths = []string{
				filepath.Join(windir, "Fonts", "segoeui.ttf"),
				filepath.Join(windir, "Fonts", "arial.ttf"),
			}
		case "darwin":
			paths = []string{
				"/System/Library/Fonts/Helvetica.ttc",
				"/System/Library/Fonts/SFNS.ttf",
			}
		default:
			if fc, err := exec.LookPath("fc-match"); err == nil {
				if out, err := exec.Command(fc, "-f", "%{file}", "sans").Output(); err == nil {
					if p := strings.TrimSpace(string(out)); p != "" {
						paths = append(paths, p)
					}
				}
			}
			paths = append(paths,
				"/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
				"/usr/share/fonts/TTF/DejaVuSans.ttf",
				"/usr/share/fonts/truetype/liberation/LiberationSans-Regular.ttf",
			)
		}
		for _, p := range paths {
			if f := parseFontFile(p); f != nil {
				latinOTFont = f
				return
			}
		}
		latinOTFont = loadCJKFallbackFont()
	})
	return latinOTFont
}

func loadSystemOpenTypeFont() *opentype.Font {
	if f := loadCJKFallbackFont(); f != nil {
		return f
	}
	return loadLatinFallbackFont()
}

// ListSystemFonts enumerates all installed TrueType/OpenType font families available for text annotations.
// Index 0 is always the automatic multilingual CJK+Latin default ("Auto").
func ListSystemFonts() []FontOption {
	sysFontListOnce.Do(func() {
		seen := map[string]struct{}{}
		var discovered []FontOption
		addOpt := func(name, path string) {
			name = strings.TrimSpace(name)
			path = strings.TrimSpace(path)
			if name == "" || path == "" {
				return
			}
			ext := strings.ToLower(filepath.Ext(path))
			if ext != ".ttf" && ext != ".otf" && ext != ".ttc" {
				return
			}
			key := strings.ToLower(name)
			if _, ok := seen[key]; ok {
				return
			}
			if _, err := os.Stat(path); err != nil {
				return
			}
			seen[key] = struct{}{}
			discovered = append(discovered, FontOption{Name: name, Path: path})
		}

		scanFontDirs := func(dirs []string) {
			type candidate struct {
				name    string
				path    string
				regular bool
			}
			var secondary []candidate
			for _, dir := range dirs {
				if dir == "" {
					continue
				}
				_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
					if err != nil || d.IsDir() {
						return nil
					}
					ext := strings.ToLower(filepath.Ext(p))
					if ext != ".ttf" && ext != ".otf" && ext != ".ttc" {
						return nil
					}
					base := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
					clean := strings.TrimSpace(strings.NewReplacer("_", " ", "-", " ").Replace(base))
					if clean == "" {
						return nil
					}
					low := strings.ToLower(base)
					isReg := !strings.Contains(low, "italic") && !strings.Contains(low, "oblique") && !strings.Contains(low, "bold")
					if isReg {
						addOpt(clean, p)
					} else {
						secondary = append(secondary, candidate{name: clean, path: p, regular: false})
					}
					return nil
				})
			}
			for _, c := range secondary {
				addOpt(c.name, c.path)
			}
		}

		switch runtime.GOOS {
		case "windows":
			windir := os.Getenv("WINDIR")
			if windir == "" {
				windir = `C:\Windows`
			}
			presets := [][2]string{
				{"Microsoft YaHei", filepath.Join(windir, "Fonts", "msyh.ttc")},
				{"SimHei", filepath.Join(windir, "Fonts", "simhei.ttf")},
				{"SimSun", filepath.Join(windir, "Fonts", "simsun.ttc")},
				{"Segoe UI", filepath.Join(windir, "Fonts", "segoeui.ttf")},
				{"Consolas", filepath.Join(windir, "Fonts", "consola.ttf")},
				{"Arial", filepath.Join(windir, "Fonts", "arial.ttf")},
				{"Times New Roman", filepath.Join(windir, "Fonts", "times.ttf")},
			}
			for _, pr := range presets {
				addOpt(pr[0], pr[1])
			}
			dirs := []string{filepath.Join(windir, "Fonts")}
			if localApp := os.Getenv("LOCALAPPDATA"); localApp != "" {
				dirs = append(dirs, filepath.Join(localApp, "Microsoft", "Windows", "Fonts"))
			}
			scanFontDirs(dirs)
		case "darwin":
			presets := [][2]string{
				{"PingFang SC", "/System/Library/Fonts/PingFang.ttc"},
				{"Hiragino Sans GB", "/System/Library/Fonts/Hiragino Sans GB.ttc"},
				{"Helvetica", "/System/Library/Fonts/Helvetica.ttc"},
				{"Menlo", "/System/Library/Fonts/Menlo.ttc"},
				{"Times", "/System/Library/Fonts/Times.ttc"},
			}
			for _, pr := range presets {
				addOpt(pr[0], pr[1])
			}
			dirs := []string{"/System/Library/Fonts", "/Library/Fonts"}
			if home, err := os.UserHomeDir(); err == nil && home != "" {
				dirs = append(dirs, filepath.Join(home, "Library", "Fonts"))
			}
			scanFontDirs(dirs)
		default:
			usedFcList := false
			if fc, err := exec.LookPath("fc-list"); err == nil {
				if out, err := exec.Command(fc, ":", "family", "file", "style").Output(); err == nil {
					usedFcList = true
					type fcEntry struct {
						fam   string
						fpath string
						style string
					}
					var fallback []fcEntry
					for _, ln := range strings.Split(string(out), "\n") {
						// fc-list output format: "/path/to/font.ttf: Family Name,Alt Name:style=Regular"
						colon := strings.IndexByte(ln, ':')
						if colon <= 0 {
							continue
						}
						fpath := strings.TrimSpace(ln[:colon])
						rest := strings.TrimSpace(ln[colon+1:])
						fams := rest
						style := ""
						if c2 := strings.IndexByte(rest, ':'); c2 > 0 {
							fams = strings.TrimSpace(rest[:c2])
							style = strings.ToLower(strings.TrimSpace(rest[c2+1:]))
						}
						if comma := strings.IndexByte(fams, ','); comma > 0 {
							fams = strings.TrimSpace(fams[:comma])
						}
						if fams == "" {
							continue
						}
						lowPath := strings.ToLower(filepath.Base(fpath))
						isNonReg := strings.Contains(style, "italic") || strings.Contains(style, "oblique") || strings.Contains(style, "bold") ||
							strings.Contains(lowPath, "italic") || strings.Contains(lowPath, "oblique") || strings.Contains(lowPath, "bold")
						if !isNonReg {
							addOpt(fams, fpath)
						} else {
							fallback = append(fallback, fcEntry{fam: fams, fpath: fpath, style: style})
						}
					}
					// Second pass: include families that only provide non-regular faces (e.g. Medium/Bold-only families).
					for _, e := range fallback {
						addOpt(e.fam, e.fpath)
					}
				}
			}
			if !usedFcList {
				dirs := []string{"/usr/share/fonts", "/usr/local/share/fonts"}
				if home, err := os.UserHomeDir(); err == nil && home != "" {
					dirs = append(dirs, filepath.Join(home, ".local", "share", "fonts"), filepath.Join(home, ".fonts"))
				}
				scanFontDirs(dirs)
			}
			for _, p := range discoverCJKFontPaths() {
				base := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
				addOpt(base, p)
			}
		}

		// Prioritize CJK & common UI/Mono fonts near the top, then list every remaining installed font alphabetically.
		priority := func(name string) int {
			low := strings.ToLower(name)
			switch {
			case strings.Contains(low, "noto sans cjk") || strings.Contains(low, "source han") || strings.Contains(low, "pingfang") || strings.Contains(low, "yahei"):
				return 0
			case strings.Contains(low, "wqy") || strings.Contains(low, "wenquanyi") || strings.Contains(low, "cjk") || strings.Contains(low, "han") || strings.Contains(low, "sim"):
				return 1
			case strings.Contains(low, "sans") || strings.Contains(low, "inter") || strings.Contains(low, "segoe") || strings.Contains(low, "helvetica"):
				return 2
			case strings.Contains(low, "mono") || strings.Contains(low, "code") || strings.Contains(low, "consola") || strings.Contains(low, "menlo"):
				return 3
			case strings.Contains(low, "serif") || strings.Contains(low, "times"):
				return 4
			default:
				return 5
			}
		}
		sort.SliceStable(discovered, func(i, j int) bool {
			pi, pj := priority(discovered[i].Name), priority(discovered[j].Name)
			if pi != pj {
				return pi < pj
			}
			return strings.ToLower(discovered[i].Name) < strings.ToLower(discovered[j].Name)
		})
		sysFontList = append([]FontOption{{Name: "Auto", Path: ""}}, discovered...)
	})
	return append([]FontOption(nil), sysFontList...)
}

func loadFontByFamily(family string) *opentype.Font {
	fam := strings.TrimSpace(family)
	if fam == "" || strings.EqualFold(fam, "Auto") {
		return loadSystemOpenTypeFont()
	}
	for _, opt := range ListSystemFonts() {
		if strings.EqualFold(opt.Name, fam) && opt.Path != "" {
			if f := parseFontFile(opt.Path); f != nil {
				return f
			}
		}
	}
	if runtime.GOOS == "linux" {
		if fc, err := exec.LookPath("fc-match"); err == nil {
			if out, err := exec.Command(fc, "-f", "%{file}", fam).Output(); err == nil {
				if f := parseFontFile(strings.TrimSpace(string(out))); f != nil {
					return f
				}
			}
		}
	}
	return loadSystemOpenTypeFont()
}

type faceChain struct {
	fonts []*opentype.Font
	faces []font.Face
}

func openFaceChain(family string, sizePx float64) *faceChain {
	primary := loadFontByFamily(family)
	cjk := loadCJKFallbackFont()
	latin := loadLatinFallbackFont()

	var unique []*opentype.Font
	add := func(f *opentype.Font) {
		if f == nil {
			return
		}
		for _, ex := range unique {
			if ex == f {
				return
			}
		}
		unique = append(unique, f)
	}
	add(primary)
	add(cjk)
	add(latin)
	if len(unique) == 0 {
		return nil
	}
	fc := &faceChain{}
	for _, f := range unique {
		face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: sizePx, DPI: 72, Hinting: font.HintingFull})
		if err == nil {
			fc.fonts = append(fc.fonts, f)
			fc.faces = append(fc.faces, face)
		}
	}
	if len(fc.faces) == 0 {
		return nil
	}
	return fc
}

func (fc *faceChain) Close() {
	if fc == nil {
		return
	}
	for _, f := range fc.faces {
		_ = f.Close()
	}
}

func (fc *faceChain) faceForRune(r rune) font.Face {
	for i, ot := range fc.fonts {
		if fontHasRune(ot, r) {
			return fc.faces[i]
		}
	}
	return fc.faces[0]
}

func (fc *faceChain) measureLine(line string) fixed.Int26_6 {
	var total fixed.Int26_6
	for _, r := range line {
		face := fc.faceForRune(r)
		if adv, ok := face.GlyphAdvance(r); ok {
			total += adv
		}
	}
	return total
}

func (fc *faceChain) drawLine(dst *image.NRGBA, startX, baselineY int, line string, col color.NRGBA) {
	src := image.NewUniform(col)
	dot := fixed.P(startX, baselineY)
	for _, r := range line {
		face := fc.faceForRune(r)
		dr, mask, maskp, adv, ok := face.Glyph(dot, r)
		if ok {
			draw.DrawMask(dst, dr, src, image.Point{}, mask, maskp, draw.Over)
		}
		dot.X += adv
	}
}

// drawCenteredBadgeGlyph draws a crisp anti-aliased OpenType number centered inside a step badge disc.
func drawCenteredBadgeGlyph(dst *image.NRGBA, cx, cy, r float64, label string, fg color.NRGBA) bool {
	return drawCenteredBadgeGlyphOutlined(dst, cx, cy, r, label, fg, color.NRGBA{}, 0, false)
}

func drawCenteredBadgeGlyphOutlined(dst *image.NRGBA, cx, cy, r float64, label string, fg, outline color.NRGBA, outlinePx int, bold bool) bool {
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
	if outlinePx > 0 && outline.A > 0 {
		od := &font.Drawer{Dst: dst, Src: image.NewUniform(outline), Face: face}
		for dy := -outlinePx; dy <= outlinePx; dy++ {
			for dx := -outlinePx; dx <= outlinePx; dx++ {
				if dx*dx+dy*dy > outlinePx*outlinePx {
					continue
				}
				od.Dot = fixed.P(x+dx, baselineY+dy)
				od.DrawString(label)
			}
		}
	}
	d.Dot = fixed.P(x, baselineY)
	d.DrawString(label)
	if bold {
		d.Dot = fixed.P(x+1, baselineY)
		d.DrawString(label)
	}
	return true
}

func textFontSizePx(scale int) float64 {
	s := clampInt(scale, 1, 8)
	return float64(10 + s*5)
}

func effectiveTextFontSizePx(a Annotation) float64 {
	if a.FontSizePx >= 8 {
		return math.Min(160, a.FontSizePx)
	}
	return textFontSizePx(a.FontScale)
}

// measureRichText returns pixel (width, height) for rendering txt at fontScale with padding.
func measureRichText(txt string, fontScale int) (int, int) {
	return measureRichTextForAnnotation(Annotation{Text: txt, FontScale: fontScale})
}

func measureRichTextForAnnotation(a Annotation) (int, int) {
	txt := a.Text
	if txt == "" {
		txt = "Note"
	}
	lines := strings.Split(strings.ReplaceAll(txt, "\r\n", "\n"), "\n")
	padX, padY := 8, 6
	sz := effectiveTextFontSizePx(a)

	if fc := openFaceChain(a.FontFamily, sz); fc != nil {
		defer fc.Close()
		maxW := 0
		for _, ln := range lines {
			adv := fc.measureLine(ln).Ceil()
			if adv > maxW {
				maxW = adv
			}
		}
		lineH := int(math.Ceil(sz * 1.35))
		return max(24, maxW+padX*2), max(20, len(lines)*lineH+padY*2)
	}

	scale := clampInt(a.FontScale, 1, 6)
	maxCols := 4
	for _, ln := range lines {
		if n := len([]rune(ln)); n > maxCols {
			maxCols = n
		}
	}
	return maxCols*6*scale + padX*2, len(lines)*(9*scale) + padY*2
}

// drawRichTextAnnotation renders multilingual Unicode/CJK text with selectable font family,
// automatic per-rune CJK fallback, optional background fill, custom stroke outline, and rotation.
func drawRichTextAnnotation(dst *image.NRGBA, a Annotation, fg color.NRGBA) {
	txt := a.Text
	if txt == "" {
		txt = "Note"
	}
	lines := strings.Split(strings.ReplaceAll(txt, "\r\n", "\n"), "\n")
	outlineW := clampInt(int(math.Round(a.OutlineWidth)), 0, 8)
	outlineCol := a.OutlineColor.ToNRGBA()

	tw, th := measureRichTextForAnnotation(a)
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
	sz := effectiveTextFontSizePx(a)
	if fc := openFaceChain(a.FontFamily, sz); fc != nil {
		defer fc.Close()
		ascent := fc.faces[0].Metrics().Ascent.Ceil()
		lineH := int(math.Ceil(sz * 1.35))
		drawTextLayer := func(target *image.NRGBA, dx, dy int, col color.NRGBA) {
			for idx, ln := range lines {
				fc.drawLine(target, margin+padX+dx, margin+padY+ascent+idx*lineH+dy, ln, col)
				if a.TextBold {
					fc.drawLine(target, margin+padX+dx+1, margin+padY+ascent+idx*lineH+dy, ln, col)
				}
			}
		}
		textLayer := buf
		if a.TextItalic {
			textLayer = image.NewNRGBA(image.Rect(0, 0, bufW, bufH))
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
					drawTextLayer(textLayer, ox, oy, outlineCol)
				}
			}
		}
		drawTextLayer(textLayer, 0, 0, fg)
		if a.TextItalic {
			cy := float64(bufH) * 0.5
			for y := 0; y < bufH; y++ {
				shear := -0.22 * (float64(y) - cy)
				for x := 0; x < bufW; x++ {
					sx := int(math.Round(float64(x) - shear))
					if sx >= 0 && sx < bufW {
						c := textLayer.NRGBAAt(sx, y)
						if c.A > 0 {
							blendPixel(buf, x, y, c)
						}
					}
				}
			}
		}
		renderedOT = true
	}

	if !renderedOT {
		bScale := clampInt(a.FontScale, 1, 6)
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
