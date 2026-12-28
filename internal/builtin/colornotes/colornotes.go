package colornotes

import (
	"bytes"
	"cmp"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/store"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
)

// Provider exposes the built-in Color Picker/Converter, Image Inspector/Palette Extractor,
// and Multi-Tab Quick Scratchpad Notes.
type Provider struct {
	notesStore *store.NotesStore
}

// NewProvider creates the color, image inspector, and scratchpad built-in provider.
func NewProvider(notesStore *store.NotesStore) *Provider {
	return &Provider{notesStore: notesStore}
}

// Manifest declares color conversion, image palette inspection, and scratchpad features.
func (p *Provider) Manifest() core.ToolManifest {
	return core.ToolManifest{
		ID:            "color_notes",
		Name:          "Color & Scratchpad",
		NameZH:        "取色器、图片分析与随手记",
		Description:   "Color picker/converter, image palette inspector, and persistent multi-tab Markdown scratchpad",
		DescriptionZH: "色值实时互转/OKLCH/WCAG对比度、图片主色板提取与可独立置顶的多标签 Markdown 便签",
		Icon:          uikit.IconNote,
		Features: []core.FeatureSpec{
			{
				Code:       "color.convert",
				Title:      "Color Picker & Converter",
				TitleZH:    "颜色选择器与色值转换",
				Subtitle:   "Inspect HEX, RGB, HSL, OKLCH, CSS variables, and WCAG contrast ratios",
				SubtitleZH: "可视化取色盘与 HEX / RGB / RGBA / HSL / OKLCH / WCAG 对比度实时互转",
				Keywords:   []string{"color", "hex", "rgb", "hsl", "oklch", "picker", "颜色", "取色", "色值"},
				Mode:       core.ModeInlineView,
				SuperPanel: true,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "color"},
					{Kind: core.TriggerRegex, Semantic: core.PayloadColor, Priority: 75},
				},
			},
			{
				Code:       "color.image_info",
				Title:      "Image Inspector & Palette",
				TitleZH:    "图片信息与主色板提取",
				Subtitle:   "Inspect image dimensions, format, dominant color palette, and save PNG",
				SubtitleZH: "查看剪贴板截图或本地图片分辨率、格式、提取前 6 主色调并导出 PNG",
				Keywords:   []string{"image", "img", "palette", "screenshot", "dominant", "图片", "主色", "取色板"},
				Mode:       core.ModeInlineView,
				SuperPanel: true,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "img"},
					{Kind: core.TriggerKeyword, Keyword: "palette"},
					{Kind: core.TriggerImage, Priority: 70},
					{Kind: core.TriggerFiles, Extensions: []string{".png", ".jpg", ".jpeg", ".gif"}, MaxLen: 1, Priority: 50},
				},
			},
			{
				Code:       "notes.scratchpad",
				Title:      "Quick Scratchpad & Snippets",
				TitleZH:    "随手记多标签便签 (Scratchpad)",
				Subtitle:   "Multi-tab persistent notes with live Markdown preview (detachable as sticky window)",
				SubtitleZH: "自动保存的多标签代码/Markdown 随手记，支持分栏预览与 Ctrl+D 置顶便签化",
				Keywords:   []string{"note", "notes", "pad", "scratchpad", "memo", "随手记", "便签", "笔记"},
				Mode:       core.ModeInlineView,
				SuperPanel: true,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "note"},
					{Kind: core.TriggerKeyword, Keyword: "pad"},
					{Kind: core.TriggerOver, Priority: 15},
				},
			},
		},
	}
}

// DynamicCandidates returns an instant color preview row when query is a valid CSS color.
func (p *Provider) DynamicCandidates(query string, payload core.Payload) []core.Candidate {
	if !payload.HasTag(core.PayloadColor) {
		return nil
	}
	col, ok := parseCSSColor(strings.TrimSpace(query))
	if !ok {
		return nil
	}
	r8, g8, b8, _ := colorRGBA8(col)
	hexStr := fmt.Sprintf("#%02X%02X%02X", r8, g8, b8)
	rgbStr := fmt.Sprintf("rgb(%d, %d, %d)", r8, g8, b8)
	h, sat, l := rgbToHSL(r8, g8, b8)
	hslStr := fmt.Sprintf("hsl(%d, %d%%, %d%%)", h, sat, l)
	sub := "Press Enter to open interactive Color Picker, OKLCH & WCAG Contrast Inspector"
	badge := "Color"
	if i18n.PeekZH() {
		sub = "按 Enter 打开可视化取色盘、OKLCH 与 WCAG 对比度检测面板"
		badge = "颜色识别"
	}
	return []core.Candidate{
		{
			ID:          "color:instant",
			FeatureCode: "color.convert",
			ToolID:      "color_notes",
			Title:       fmt.Sprintf("%s  ·  %s  ·  %s", hexStr, rgbStr, hslStr),
			Subtitle:    sub,
			Badge:       badge,
			Score:       1175,
			Icon:        uikit.IconPalette,
			Mode:        core.ModeInlineView,
			Payload:     payload,
			Activate: func(host core.HostContext) {
				if host.OpenFeature != nil {
					host.OpenFeature("color.convert", payload)
				}
			},
		},
	}
}

// ExecuteInstant is unused for color_notes.
func (p *Provider) ExecuteInstant(string, string, core.Payload, core.HostContext) bool { return false }

// OpenSession opens Color Converter, Image Inspector, or Multi-Tab Scratchpad.
func (p *Provider) OpenSession(ctx core.SessionContext) core.ToolSession {
	switch ctx.FeatureCode {
	case "color.convert":
		return newColorSession(ctx)
	case "color.image_info":
		return newImageInfoSession(ctx)
	default:
		return newNotesSession(p.notesStore, ctx)
	}
}

// --- 1. Color Picker & Converter ---

type colorSession struct {
	ctx   core.SessionContext
	color *ui.Signal[s.Color]
}

func newColorSession(ctx core.SessionContext) *colorSession {
	initCol := s.RGB(0x4f, 0x7c, 0xff)
	raw := strings.TrimSpace(ctx.Payload.Text)
	if raw == "" {
		raw = strings.TrimSpace(ctx.Query)
	}
	if parsed, ok := parseCSSColor(raw); ok {
		initCol = parsed
	}
	if ctx.SubPlaceholder != nil {
		ctx.SubPlaceholder.Set(i18n.T("输入 #RRGGBB、rgb(...)、hsl(...) 或 oklch(...)…", "Type #RRGGBB, rgb(...), hsl(...), or oklch(...) to jump…"))
	}
	return &colorSession{
		ctx:   ctx,
		color: ui.NewSignal(initCol),
	}
}

func (cs *colorSession) ManifestID() string   { return "color_notes" }
func (cs *colorSession) FeatureCode() string  { return "color.convert" }
func (cs *colorSession) Title() string        { return i18n.T("取色器", "Color Picker") }
func (cs *colorSession) Icon() *ui.SVG        { return uikit.IconPalette }
func (cs *colorSession) PreferredHeight() int { return 520 }
func (cs *colorSession) Close()               {}

func (cs *colorSession) copyColorValue(v string) {
	if cs.ctx.CopyText != nil {
		cs.ctx.CopyText(v)
	}
	if cs.ctx.Toast != nil {
		cs.ctx.Toast(i18n.T("已复制 ", "Copied ") + v)
	}
}

func (cs *colorSession) Actions() []core.ActionItem {
	return []core.ActionItem{
		{ID: "copy-hex", Title: i18n.T("复制 HEX 色值", "Copy HEX Color"), Run: func() {
			r8, g8, b8, _ := colorRGBA8(cs.color.Peek())
			cs.copyColorValue(fmt.Sprintf("#%02X%02X%02X", r8, g8, b8))
		}},
		{ID: "copy-rgb", Title: i18n.T("复制 RGB 色值", "Copy RGB Color"), Run: func() {
			r8, g8, b8, _ := colorRGBA8(cs.color.Peek())
			cs.copyColorValue(fmt.Sprintf("rgb(%d, %d, %d)", r8, g8, b8))
		}},
		{ID: "copy-hsl", Title: i18n.T("复制 HSL 色值", "Copy HSL Color"), Run: func() {
			r8, g8, b8, _ := colorRGBA8(cs.color.Peek())
			h, sat, l := rgbToHSL(r8, g8, b8)
			cs.copyColorValue(fmt.Sprintf("hsl(%d, %d%%, %d%%)", h, sat, l))
		}},
		{ID: "copy-oklch", Title: i18n.T("复制 OKLCH 色值", "Copy OKLCH Color"), Run: func() {
			r8, g8, b8, _ := colorRGBA8(cs.color.Peek())
			cs.copyColorValue(formatOKLCH(r8, g8, b8))
		}},
	}
}

func (cs *colorSession) Render() {
	if cs.ctx.SubInput != nil {
		ui.Watch(cs.ctx.SubInput.Get, func(v, _ string) {
			if parsed, ok := parseCSSColor(v); ok {
				cs.color.Set(parsed)
			}
		})
	}

	ui.Row().Style(uikit.PageFill, s.Padding(14, 16), s.Gap(18)).Children(func() {
		ui.Column().Style(s.Gap(10), s.NoShrink(true)).Children(func() {
			ui.ColorPicker(cs.color)
		})
		ui.ScrollView().Style(s.Grow(1), s.Gap(8)).Children(func() {
			// Reactive Dynamic block follows cs.color.Get() at 60fps as user drags picker!
			ui.Dynamic(func() {
				cpLbl := i18n.T("复制", "Copy")
				col := cs.color.Get()
				r8, g8, b8, a8 := colorRGBA8(col)
				hexStr := fmt.Sprintf("#%02X%02X%02X", r8, g8, b8)
				hex8Str := fmt.Sprintf("#%02X%02X%02X%02X", r8, g8, b8, a8)
				rgbStr := fmt.Sprintf("rgb(%d, %d, %d)", r8, g8, b8)
				rgbaStr := fmt.Sprintf("rgba(%d, %d, %d, %.2f)", r8, g8, b8, float64(a8)/255.0)
				h, sat, l := rgbToHSL(r8, g8, b8)
				hslStr := fmt.Sprintf("hsl(%d, %d%%, %d%%)", h, sat, l)
				oklchStr := formatOKLCH(r8, g8, b8)
				cssVar := fmt.Sprintf("--accent-color: %s;", hexStr)

				lum := relativeLuminance(r8, g8, b8)
				fg := s.RGB(255, 255, 255)
				if lum > 0.35 {
					fg = s.RGB(18, 18, 22)
				}

				ui.Box().Style(
					s.Width(s.Fill),
					s.Height(48),
					s.Radius(0),
					s.BorderWidth(1),
					s.BorderColor(s.Palette.Border),
					s.Background(col),
					s.Align(s.Center),
					s.Justify(s.Center),
				).Children(func() {
					ui.Text(hexStr+"   ·   "+rgbStr).Style(s.TextColor(fg), s.FontWeight(s.Bold), s.FontSize(14))
				})

				uikit.RenderKVCard("HEX", hexStr, cpLbl, cs.copyColorValue)
				uikit.RenderKVCard("HEX8 (Alpha)", hex8Str, cpLbl, cs.copyColorValue)
				uikit.RenderKVCard("RGB", rgbStr, cpLbl, cs.copyColorValue)
				uikit.RenderKVCard("RGBA", rgbaStr, cpLbl, cs.copyColorValue)
				uikit.RenderKVCard("HSL", hslStr, cpLbl, cs.copyColorValue)
				uikit.RenderKVCard("OKLCH", oklchStr, cpLbl, cs.copyColorValue)
				uikit.RenderKVCard("CSS Variable", cssVar, cpLbl, cs.copyColorValue)

				whiteContrast := (1.0 + 0.05) / (lum + 0.05)
				blackContrast := (lum + 0.05) / (0.0 + 0.05)
				wcagTag := func(ratio float64) string {
					if ratio >= 7.0 {
						return "AAA"
					}
					if ratio >= 4.5 {
						return "AA"
					}
					return "Low"
				}
				uikit.RenderKVCard(
					"WCAG Contrast",
					fmt.Sprintf("White %.2f:1 (%s)  ·  Black %.2f:1 (%s)", whiteContrast, wcagTag(whiteContrast), blackContrast, wcagTag(blackContrast)),
					cpLbl,
					cs.copyColorValue,
				)
			})
		})
	})
}

func parseCSSColor(raw string) (s.Color, bool) {
	t := strings.TrimSpace(raw)
	if strings.HasPrefix(t, "#") {
		hexPart := t[1:]
		switch len(hexPart) {
		case 3, 4:
			r, err1 := strconv.ParseUint(strings.Repeat(string(hexPart[0]), 2), 16, 8)
			g, err2 := strconv.ParseUint(strings.Repeat(string(hexPart[1]), 2), 16, 8)
			b, err3 := strconv.ParseUint(strings.Repeat(string(hexPart[2]), 2), 16, 8)
			if err1 == nil && err2 == nil && err3 == nil {
				if len(hexPart) == 4 {
					a, err4 := strconv.ParseUint(strings.Repeat(string(hexPart[3]), 2), 16, 8)
					if err4 != nil {
						return s.Color{}, false
					}
					return s.RGBA(uint8(r), uint8(g), uint8(b), float32(a)/255.0), true
				}
				return s.RGB(uint8(r), uint8(g), uint8(b)), true
			}
		case 6, 8:
			r, err1 := strconv.ParseUint(hexPart[0:2], 16, 8)
			g, err2 := strconv.ParseUint(hexPart[2:4], 16, 8)
			b, err3 := strconv.ParseUint(hexPart[4:6], 16, 8)
			if err1 == nil && err2 == nil && err3 == nil {
				col := s.RGB(uint8(r), uint8(g), uint8(b))
				if len(hexPart) == 8 {
					a, err4 := strconv.ParseUint(hexPart[6:8], 16, 8)
					if err4 != nil {
						return s.Color{}, false
					}
					col = s.RGBA(uint8(r), uint8(g), uint8(b), float32(a)/255.0)
				}
				return col, true
			}
		}
	}
	lower := strings.ToLower(t)
	if strings.HasPrefix(lower, "rgb(") && strings.HasSuffix(lower, ")") {
		inner := strings.Split(lower[4:len(lower)-1], ",")
		if len(inner) == 3 {
			r, e1 := strconv.Atoi(strings.TrimSpace(inner[0]))
			g, e2 := strconv.Atoi(strings.TrimSpace(inner[1]))
			b, e3 := strconv.Atoi(strings.TrimSpace(inner[2]))
			if e1 == nil && e2 == nil && e3 == nil {
				return s.RGB(uint8(clampInt(r, 0, 255)), uint8(clampInt(g, 0, 255)), uint8(clampInt(b, 0, 255))), true
			}
		}
	}
	if strings.HasPrefix(lower, "rgba(") && strings.HasSuffix(lower, ")") {
		inner := strings.Split(lower[5:len(lower)-1], ",")
		if len(inner) == 4 {
			r, e1 := strconv.Atoi(strings.TrimSpace(inner[0]))
			g, e2 := strconv.Atoi(strings.TrimSpace(inner[1]))
			b, e3 := strconv.Atoi(strings.TrimSpace(inner[2]))
			a, e4 := parseAlpha(inner[3])
			if e1 == nil && e2 == nil && e3 == nil && e4 == nil {
				return s.RGBA(uint8(clampInt(r, 0, 255)), uint8(clampInt(g, 0, 255)), uint8(clampInt(b, 0, 255)), a), true
			}
		}
	}
	if (strings.HasPrefix(lower, "hsl(") || strings.HasPrefix(lower, "hsla(")) && strings.HasSuffix(lower, ")") {
		isHSLA := strings.HasPrefix(lower, "hsla(")
		start := 4
		if isHSLA {
			start = 5
		}
		inner := strings.Split(lower[start:len(lower)-1], ",")
		if (isHSLA && len(inner) == 4) || (!isHSLA && len(inner) == 3) {
			h, e1 := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(inner[0]), "deg")), 64)
			sat, e2 := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(inner[1]), "%")), 64)
			l, e3 := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(inner[2]), "%")), 64)
			a := float32(1.0)
			var e4 error
			if isHSLA {
				a, e4 = parseAlpha(inner[3])
			}
			if e1 == nil && e2 == nil && e3 == nil && e4 == nil {
				r8, g8, b8 := hslToRGB(h, sat, l)
				if isHSLA {
					return s.RGBA(r8, g8, b8, a), true
				}
				return s.RGB(r8, g8, b8), true
			}
		}
	}
	if strings.HasPrefix(lower, "oklch(") && strings.HasSuffix(lower, ")") {
		body := strings.TrimSpace(lower[6 : len(lower)-1])
		alpha := float32(1.0)
		hasAlpha := false
		if slash := strings.IndexByte(body, '/'); slash >= 0 {
			a, err := parseAlpha(body[slash+1:])
			if err != nil {
				return s.Color{}, false
			}
			alpha = a
			hasAlpha = true
			body = strings.TrimSpace(body[:slash])
		}
		fields := strings.Fields(strings.ReplaceAll(body, ",", " "))
		if len(fields) == 3 {
			lRaw := fields[0]
			isPct := strings.HasSuffix(lRaw, "%")
			lVal, e1 := strconv.ParseFloat(strings.TrimSuffix(lRaw, "%"), 64)
			if isPct {
				lVal /= 100.0
			}
			cVal, e2 := strconv.ParseFloat(fields[1], 64)
			hVal, e3 := strconv.ParseFloat(strings.TrimSuffix(fields[2], "deg"), 64)
			if e1 == nil && e2 == nil && e3 == nil {
				r8, g8, b8 := oklchToRGB(lVal, cVal, hVal)
				if hasAlpha {
					return s.RGBA(r8, g8, b8, alpha), true
				}
				return s.RGB(r8, g8, b8), true
			}
		}
	}
	return s.Color{}, false
}

func oklchToRGB(l, c, hDeg float64) (uint8, uint8, uint8) {
	hRad := hDeg * math.Pi / 180.0
	a := c * math.Cos(hRad)
	b := c * math.Sin(hRad)

	l_ := l + 0.3963377774*a + 0.2158037573*b
	m_ := l - 0.1055613458*a - 0.0638541728*b
	s_ := l - 0.0894841775*a - 1.2914855480*b

	ll := l_ * l_ * l_
	mm := m_ * m_ * m_
	ss := s_ * s_ * s_

	rLin := +4.0767416621*ll - 3.3077115913*mm + 0.2309699292*ss
	gLin := -1.2684380046*ll + 2.6097574011*mm - 0.3413193965*ss
	bLin := -0.0041960863*ll - 0.7034186147*mm + 1.7076147010*ss

	toSRGB := func(v float64) uint8 {
		v = max(0, min(1, v))
		if v <= 0.0031308 {
			v = 12.92 * v
		} else {
			v = 1.055*math.Pow(v, 1.0/2.4) - 0.055
		}
		return uint8(clampInt(int(math.Round(v*255.0)), 0, 255))
	}
	return toSRGB(rLin), toSRGB(gLin), toSRGB(bLin)
}

func parseAlpha(raw string) (float32, error) {
	t := strings.TrimSpace(raw)
	if strings.HasSuffix(t, "%") {
		v, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(t, "%")), 64)
		if err != nil {
			return 0, err
		}
		return float32(max(0.0, min(1.0, v/100.0))), nil
	}
	v, err := strconv.ParseFloat(t, 64)
	if err != nil {
		return 0, err
	}
	return float32(max(0.0, min(1.0, v))), nil
}

func hslToRGB(hDeg, satPct, lPct float64) (uint8, uint8, uint8) {
	h := math.Mod(hDeg, 360)
	if h < 0 {
		h += 360
	}
	sat := max(0.0, min(100.0, satPct)) / 100.0
	l := max(0.0, min(100.0, lPct)) / 100.0
	c := (1 - math.Abs(2*l-1)) * sat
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
	toByte := func(v float64) uint8 {
		return uint8(clampInt(int(math.Round((v+m)*255.0)), 0, 255))
	}
	return toByte(r1), toByte(g1), toByte(b1)
}

func colorRGBA8(c s.Color) (uint8, uint8, uint8, uint8) {
	srgb := c.SRGB()
	return srgb.R, srgb.G, srgb.B, srgb.A
}

func rgbToHSL(r8, g8, b8 uint8) (int, int, int) {
	rf, gf, bf := float64(r8)/255.0, float64(g8)/255.0, float64(b8)/255.0
	mx := max(rf, max(gf, bf))
	mn := min(rf, min(gf, bf))
	l := (mx + mn) / 2.0
	var h, sat float64
	if mx != mn {
		d := mx - mn
		if l > 0.5 {
			sat = d / (2.0 - mx - mn)
		} else {
			sat = d / (mx + mn)
		}
		switch mx {
		case rf:
			h = (gf - bf) / d
			if gf < bf {
				h += 6
			}
		case gf:
			h = (bf-rf)/d + 2
		case bf:
			h = (rf-gf)/d + 4
		}
		h /= 6
	}
	return int(math.Round(h * 360)), int(math.Round(sat * 100)), int(math.Round(l * 100))
}

// rgbToOKLCH converts 8-bit sRGB to perceptual OKLCH (L in [0,1], C >= 0, H in [0,360)).
func rgbToOKLCH(r8, g8, b8 uint8) (float64, float64, float64) {
	lin := func(v uint8) float64 {
		c := float64(v) / 255.0
		if c <= 0.04045 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	r, g, b := lin(r8), lin(g8), lin(b8)
	l := 0.4122214708*r + 0.5363325363*g + 0.0514459929*b
	m := 0.2119034982*r + 0.6806995451*g + 0.1073969566*b
	sv := 0.0883024619*r + 0.2817188376*g + 0.6299787005*b

	l3 := math.Cbrt(l)
	m3 := math.Cbrt(m)
	s3 := math.Cbrt(sv)

	L := 0.2104542553*l3 + 0.7936177850*m3 - 0.0040720468*s3
	A := 1.9779984951*l3 - 2.4285922050*m3 + 0.4505937099*s3
	B := 0.0259040371*l3 + 0.7827717662*m3 - 0.8086757660*s3

	C := math.Hypot(A, B)
	H := math.Atan2(B, A) * 180.0 / math.Pi
	if H < 0 {
		H += 360.0
	}
	if C < 1e-4 {
		H = 0
	}
	return max(0, min(1, L)), C, H
}

func formatOKLCH(r8, g8, b8 uint8) string {
	L, C, H := rgbToOKLCH(r8, g8, b8)
	return fmt.Sprintf("oklch(%.1f%% %.3f %.1f)", L*100.0, C, H)
}

func relativeLuminance(r8, g8, b8 uint8) float64 {
	lin := func(v uint8) float64 {
		c := float64(v) / 255.0
		if c <= 0.03928 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(r8) + 0.7152*lin(g8) + 0.0722*lin(b8)
}

func clampInt(v, lo, hi int) int { return max(lo, min(v, hi)) }

// --- 2. Image Inspector & Dominant Palette Extractor ---

// DominantColor represents a quantized palette swatch extracted from an image.
type DominantColor struct {
	R, G, B uint8
	Hex     string
	Share   float64
}

type imageInspection struct {
	Label   string
	Format  string
	Width   int
	Height  int
	Bytes   int
	PNGData []byte
	Bitmap  *ui.Bitmap
	Palette []DominantColor
	Err     string
}

type imageInfoSession struct {
	ctx  core.SessionContext
	info *ui.Signal[imageInspection]
}

func newImageInfoSession(ctx core.SessionContext) *imageInfoSession {
	if ctx.SubPlaceholder != nil {
		ctx.SubPlaceholder.Set(i18n.T("粘贴图片或点击下方按钮选择本地图片文件进行解析…", "Paste an image or click Pick Image to inspect dimensions & palette…"))
	}
	var initInfo imageInspection
	switch {
	case len(ctx.Payload.ImagePNG) > 0:
		initInfo = inspectImageBytes(i18n.T("剪贴板图片", "Clipboard Image"), ctx.Payload.ImagePNG)
	case len(ctx.Payload.Files) > 0:
		if data, err := os.ReadFile(ctx.Payload.Files[0]); err == nil {
			initInfo = inspectImageBytes(filepath.Base(ctx.Payload.Files[0]), data)
		} else {
			initInfo = imageInspection{Err: err.Error()}
		}
	}
	return &imageInfoSession{
		ctx:  ctx,
		info: ui.NewSignalFunc(initInfo, nil),
	}
}

func inspectImageBytes(label string, raw []byte) imageInspection {
	if len(raw) == 0 {
		return imageInspection{Err: "empty image data"}
	}
	img, format, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return imageInspection{Label: label, Bytes: len(raw), Err: err.Error()}
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()

	pngBytes := raw
	if format != "png" {
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err == nil {
			pngBytes = buf.Bytes()
		}
	}
	bmp, _ := ui.DecodeBitmap(pngBytes)
	return imageInspection{
		Label:   label,
		Format:  strings.ToUpper(format),
		Width:   w,
		Height:  h,
		Bytes:   len(raw),
		PNGData: pngBytes,
		Bitmap:  bmp,
		Palette: ExtractDominantColors(img, 6),
	}
}

// ExtractDominantColors quantizes image pixels into RGB buckets and returns up to limit distinct dominant colors.
func ExtractDominantColors(img image.Image, limit int) []DominantColor {
	if img == nil || limit <= 0 {
		return nil
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}
	step := max(1, int(math.Sqrt(float64(w*h)/12000.0)))

	type bucket struct {
		count int
		sumR  int64
		sumG  int64
		sumB  int64
	}
	buckets := map[uint16]*bucket{}
	total := 0
	for y := b.Min.Y; y < b.Max.Y; y += step {
		for x := b.Min.X; x < b.Max.X; x += step {
			r32, g32, b32, a32 := img.At(x, y).RGBA()
			if a32 < 0x4000 {
				continue
			}
			r8, g8, b8 := uint8(r32>>8), uint8(g32>>8), uint8(b32>>8)
			// 4 bits per channel (4096 buckets)
			key := uint16(r8>>4)<<8 | uint16(g8>>4)<<4 | uint16(b8>>4)
			bk := buckets[key]
			if bk == nil {
				bk = &bucket{}
				buckets[key] = bk
			}
			bk.count++
			bk.sumR += int64(r8)
			bk.sumG += int64(g8)
			bk.sumB += int64(b8)
			total++
		}
	}
	if total == 0 {
		return nil
	}

	type scored struct {
		r, g, b uint8
		count   int
	}
	list := make([]scored, 0, len(buckets))
	for _, bk := range buckets {
		list = append(list, scored{
			r:     uint8(bk.sumR / int64(bk.count)),
			g:     uint8(bk.sumG / int64(bk.count)),
			b:     uint8(bk.sumB / int64(bk.count)),
			count: bk.count,
		})
	}
	slices.SortFunc(list, func(a, b scored) int {
		return cmp.Compare(b.count, a.count)
	})

	var out []DominantColor
	for _, c := range list {
		tooClose := false
		for _, prev := range out {
			dr := int(c.r) - int(prev.R)
			dg := int(c.g) - int(prev.G)
			db := int(c.b) - int(prev.B)
			if dr*dr+dg*dg+db*db < 38*38 {
				tooClose = true
				break
			}
		}
		if tooClose {
			continue
		}
		out = append(out, DominantColor{
			R:     c.r,
			G:     c.g,
			B:     c.b,
			Hex:   fmt.Sprintf("#%02X%02X%02X", c.r, c.g, c.b),
			Share: float64(c.count) / float64(total),
		})
		if len(out) >= limit {
			break
		}
	}
	return out
}

func gcdInt(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	if a <= 0 {
		return 1
	}
	return a
}

func (is *imageInfoSession) ManifestID() string   { return "color_notes" }
func (is *imageInfoSession) FeatureCode() string  { return "color.image_info" }
func (is *imageInfoSession) Title() string        { return i18n.T("图片分析与取色", "Image Inspector") }
func (is *imageInfoSession) Icon() *ui.SVG        { return uikit.IconPalette }
func (is *imageInfoSession) PreferredHeight() int { return 540 }
func (is *imageInfoSession) Close()               {}

func (is *imageInfoSession) pickImageFile() {
	win := mygo.CurrentWindow()
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:  win,
			Title:   "Select Image File",
			Filters: []mygo.FileFilter{{Name: "Images", Extensions: []string{"png", "jpg", "jpeg", "gif"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		data, err := os.ReadFile(paths[0])
		if err != nil {
			return
		}
		insp := inspectImageBytes(filepath.Base(paths[0]), data)
		if win != nil {
			win.Update(func() { is.info.Set(insp) })
		} else {
			is.info.Set(insp)
		}
	}()
}

func (is *imageInfoSession) pasteFromClipboard() {
	data := mygo.Clipboard.ReadImage()
	if len(data) == 0 {
		if is.ctx.Toast != nil {
			is.ctx.Toast(i18n.T("剪贴板中没有图片", "No image in clipboard"))
		}
		return
	}
	is.info.Set(inspectImageBytes(i18n.T("剪贴板图片", "Clipboard Image"), data))
}

func (is *imageInfoSession) savePNG() {
	cur := is.info.Peek()
	if len(cur.PNGData) == 0 {
		return
	}
	win := mygo.CurrentWindow()
	data := slices.Clone(cur.PNGData)
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      win,
			DefaultPath: "image.png",
		})
		if err != nil || path == "" {
			return
		}
		_ = store.WriteFileAtomic(path, data)
		if win != nil && is.ctx.Toast != nil {
			win.Update(func() { is.ctx.Toast(i18n.T("已保存 PNG 至 ", "Saved PNG to ") + path) })
		}
	}()
}

func (is *imageInfoSession) Actions() []core.ActionItem {
	return []core.ActionItem{
		{ID: "pick-image", Title: i18n.T("选择本地图片文件…", "Pick Local Image…"), Run: is.pickImageFile},
		{ID: "paste-image", Title: i18n.T("从剪贴板读取图片", "Paste Image from Clipboard"), Run: is.pasteFromClipboard},
		{ID: "save-png", Title: i18n.T("导出保存为 PNG…", "Save Image as PNG…"), Run: is.savePNG},
		{ID: "copy-palette", Title: i18n.T("复制全部主色 HEX 列表", "Copy All Palette HEX Codes"), Run: func() {
			cur := is.info.Peek()
			if len(cur.Palette) == 0 {
				return
			}
			var hexes []string
			for _, c := range cur.Palette {
				hexes = append(hexes, c.Hex)
			}
			out := strings.Join(hexes, ", ")
			if is.ctx.CopyText != nil {
				is.ctx.CopyText(out)
			}
			if is.ctx.Toast != nil {
				is.ctx.Toast(i18n.T("已复制主色板: ", "Copied palette: ") + out)
			}
		}},
	}
}

func (is *imageInfoSession) Render() {
	ui.Column().Style(uikit.PageFill).Children(func() {
		ui.Row().Style(uikit.ToolbarRow).Children(func() {
			ui.PrimaryButton(i18n.TFunc("选择图片…", "Pick Image…")).Style(uikit.SquareControl).OnClick(is.pickImageFile)
			ui.Button(i18n.TFunc("从剪贴板读取", "Paste Clipboard")).Style(uikit.SquareControl).OnClick(is.pasteFromClipboard)
			ui.Spacer()
			ui.Button(i18n.TFunc("保存 PNG…", "Save PNG…")).Style(uikit.SquareControl).OnClick(is.savePNG)
		})
		ui.Divider()
		ui.ScrollView().Style(s.Grow(1), s.Padding(14, 16), s.Gap(12)).Children(func() {
			ui.Dynamic(func() {
				zh := i18n.IsZH()
				cur := is.info.Get()
				if cur.Err != "" {
					ui.Text("Image decode error: " + cur.Err).Style(s.TextColor(s.Palette.Danger))
					return
				}
				if cur.Width == 0 || cur.Height == 0 {
					emptyMsg := "No image loaded. Copy an image or click Pick Image / Paste Clipboard above."
					if zh {
						emptyMsg = "暂无图片。请先截图后唤起，或点击上方「选择图片…」/「从剪贴板读取」。"
					}
					ui.Text(emptyMsg).Style(s.TextColor(s.Palette.TextMuted))
					return
				}

				g := gcdInt(cur.Width, cur.Height)
				meta := fmt.Sprintf("%s  ·  %d × %d px (%d:%d)  ·  %s  ·  %.1f KiB",
					cur.Label, cur.Width, cur.Height, cur.Width/g, cur.Height/g, cur.Format, float64(cur.Bytes)/1024.0)
				ui.Text(meta).Style(uikit.SectionHeading)

				if cur.Bitmap != nil {
					ui.Box().Style(uikit.CardBox, s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Image(cur.Bitmap).Style(s.MaxWidth(s.Fill), s.MaxHeight(220), s.Radius(0))
					})
				}

				if len(cur.Palette) > 0 {
					palHdr, cpLbl, openLbl := "Dominant Color Palette", "Copy", "Inspect"
					if zh {
						palHdr, cpLbl, openLbl = "主色板提取 (点击复制或进入取色器)", "复制", "取色器"
					}
					ui.Text(palHdr).Style(uikit.SectionHeading)
					for _, sw := range cur.Palette {
						swCopy := sw
						col := s.RGB(swCopy.R, swCopy.G, swCopy.B)
						ui.Row().Style(uikit.CardRow).Children(func() {
							ui.Box().Style(s.Width(28), s.Height(28), s.Radius(0), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Background(col), s.NoShrink(true))
							ui.Column().Style(s.Grow(1), s.Gap(1)).Children(func() {
								ui.Text(swCopy.Hex).Style(s.Font("monospace"), s.FontSize(13), s.FontWeight(s.Bold))
								ui.Text(fmt.Sprintf("rgb(%d, %d, %d)  ·  %s  ·  %.1f%%", swCopy.R, swCopy.G, swCopy.B, formatOKLCH(swCopy.R, swCopy.G, swCopy.B), swCopy.Share*100)).
									Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
							})
							ui.Button(cpLbl).Style(uikit.SquareControl).OnClick(func() {
								if is.ctx.CopyText != nil {
									is.ctx.CopyText(swCopy.Hex)
								}
								if is.ctx.Toast != nil {
									is.ctx.Toast(i18n.T("已复制 ", "Copied ") + swCopy.Hex)
								}
							})
							if is.ctx.SwitchFeature != nil {
								ui.Button(openLbl).Style(uikit.SquareControl).OnClick(func() {
									is.ctx.SwitchFeature("color.convert", core.InspectText(swCopy.Hex))
								})
							}
						})
					}
				}
			})
		})
	})
}

// --- 3. Multi-Tab Quick Scratchpad ---

type notesSession struct {
	store      *store.NotesStore
	ctx        core.SessionContext
	tabs       *ui.Signal[[]store.NoteTab]
	activeIdx  *ui.Signal[int]
	viewMode   *ui.Signal[int] // 0: Edit, 1: Split, 2: Preview
	splitRatio *ui.Signal[float32]
	buf        *editor.Buffer
	edState    *editor.State
	mdText     *ui.Signal[string]
	switching  bool
}

func newNotesSession(notesStore *store.NotesStore, ctx core.SessionContext) *notesSession {
	tabs := notesStore.Tabs()
	active := 0
	if !ctx.Payload.IsEmpty() && strings.TrimSpace(ctx.Payload.Text) != "" && ctx.Payload.Text != ctx.Query {
		_ = notesStore.CreateTab("", ctx.Payload.Text)
		tabs = notesStore.Tabs()
		active = max(0, len(tabs)-1)
	}
	initialContent := ""
	initialTitle := "Scratchpad"
	if len(tabs) > 0 {
		initialContent = tabs[active].Content
		initialTitle = tabs[active].Title
	}
	buf := editor.NewBuffer(initialContent)
	buf.SetLanguage(editor.LanguageFor("note.md"))

	if ctx.SubPlaceholder != nil {
		ctx.SubPlaceholder.Set(i18n.T("修改当前便签标签名称…", "Rename active scratchpad tab…"))
	}
	if ctx.SubInput != nil {
		ctx.SubInput.Set(initialTitle)
	}

	ns := &notesSession{
		store:      notesStore,
		ctx:        ctx,
		tabs:       ui.NewSignalFunc(tabs, nil),
		activeIdx:  ui.NewSignal(active),
		viewMode:   ui.NewSignal(1),
		splitRatio: ui.NewSignal[float32](52),
		buf:        buf,
		edState:    &editor.State{Buffer: buf, Theme: &editor.Theme{Transparent: true}},
		mdText:     ui.NewSignal(initialContent),
	}
	buf.OnEdit(func(_, _ editor.Snapshot, _ []editor.Change) {
		if ns.switching {
			return
		}
		text := ns.buf.String()
		ns.mdText.Set(text)
		ns.saveCurrent(text)
	})
	return ns
}

func (ns *notesSession) saveCurrent(content string) {
	list := ns.tabs.Peek()
	idx := ns.activeIdx.Peek()
	if idx < 0 || idx >= len(list) {
		return
	}
	cur := list[idx]
	cur.Content = content
	if ns.ctx.SubInput != nil && strings.TrimSpace(ns.ctx.SubInput.Peek()) != "" {
		cur.Title = strings.TrimSpace(ns.ctx.SubInput.Peek())
	}
	list[idx] = cur
	ns.tabs.Set(slices.Clone(list))
	ns.store.SaveTab(cur)
}

func (ns *notesSession) selectTab(idx int) {
	list := ns.tabs.Peek()
	if idx < 0 || idx >= len(list) {
		return
	}
	ns.switching = true
	ns.activeIdx.Set(idx)
	ns.buf.Reset(list[idx].Content)
	ns.mdText.Set(list[idx].Content)
	if ns.ctx.SubInput != nil {
		ns.ctx.SubInput.Set(list[idx].Title)
	}
	ns.switching = false
}

func (ns *notesSession) exportToFile() {
	win := mygo.CurrentWindow()
	title := "scratchpad.md"
	list := ns.tabs.Peek()
	idx := ns.activeIdx.Peek()
	if idx >= 0 && idx < len(list) && list[idx].Title != "" {
		title = list[idx].Title + ".md"
	}
	content := ns.buf.String()
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      win,
			DefaultPath: title,
		})
		if err != nil || path == "" {
			return
		}
		_ = store.WriteFileAtomic(path, []byte(content))
		if win != nil && ns.ctx.Toast != nil {
			win.Update(func() { ns.ctx.Toast(i18n.T("已导出至 ", "Exported to ") + path) })
		}
	}()
}

func (ns *notesSession) importFromFile() {
	win := mygo.CurrentWindow()
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: "Import Markdown / Text File"})
		if err != nil || len(paths) == 0 {
			return
		}
		data, err := os.ReadFile(paths[0])
		if err != nil {
			return
		}
		if win != nil {
			win.Update(func() {
				created := ns.store.CreateTab("", string(data))
				updated := ns.store.Tabs()
				ns.tabs.Set(updated)
				if i := slices.IndexFunc(updated, func(t store.NoteTab) bool { return t.ID == created.ID }); i >= 0 {
					ns.selectTab(i)
				}
			})
		}
	}()
}

func (ns *notesSession) ManifestID() string   { return "color_notes" }
func (ns *notesSession) FeatureCode() string  { return "notes.scratchpad" }
func (ns *notesSession) Title() string        { return i18n.T("随手记", "Scratchpad") }
func (ns *notesSession) Icon() *ui.SVG        { return uikit.IconNote }
func (ns *notesSession) PreferredHeight() int { return 540 }
func (ns *notesSession) Close()               {}

func (ns *notesSession) Actions() []core.ActionItem {
	return []core.ActionItem{
		{ID: "new-tab", Title: i18n.T("新建便签标签页", "New Scratchpad Note"), Shortcut: "CmdOrCtrl+N", Run: ns.createNewTab},
		{ID: "duplicate-tab", Title: i18n.T("复制当前便签为新标签", "Duplicate Current Note Tab"), Run: ns.duplicateCurrentTab},
		{ID: "export", Title: i18n.T("导出当前便签到文件…", "Export Note to File…"), Run: ns.exportToFile},
		{ID: "import", Title: i18n.T("从文件导入便签…", "Import File into New Tab…"), Run: ns.importFromFile},
		{ID: "copy-note", Title: i18n.T("复制当前便签全文", "Copy Current Note"), Run: func() {
			if ns.ctx.CopyText != nil {
				ns.ctx.CopyText(ns.buf.String())
			}
			if ns.ctx.Toast != nil {
				ns.ctx.Toast(i18n.T("已复制便签内容", "Copied scratchpad note"))
			}
		}},
	}
}

func (ns *notesSession) createNewTab() {
	created := ns.store.CreateTab("", "")
	updated := ns.store.Tabs()
	ns.tabs.Set(updated)
	idx := slices.IndexFunc(updated, func(t store.NoteTab) bool { return t.ID == created.ID })
	if idx >= 0 {
		ns.selectTab(idx)
	}
}

func (ns *notesSession) duplicateCurrentTab() {
	list := ns.tabs.Peek()
	idx := ns.activeIdx.Peek()
	title := ""
	if idx >= 0 && idx < len(list) && list[idx].Title != "" {
		title = list[idx].Title + " (Copy)"
	}
	created := ns.store.CreateTab(title, ns.buf.String())
	updated := ns.store.Tabs()
	ns.tabs.Set(updated)
	if nextIdx := slices.IndexFunc(updated, func(t store.NoteTab) bool { return t.ID == created.ID }); nextIdx >= 0 {
		ns.selectTab(nextIdx)
	}
}

func (ns *notesSession) Render() {
	if ns.ctx.SubInput != nil {
		ui.Watch(ns.ctx.SubInput.Get, func(_, _ string) {
			if ns.switching {
				return
			}
			ns.saveCurrent(ns.buf.String())
		})
	}
	ui.Shortcut(ui.Cmd, ui.KeyN, ns.createNewTab)

	ui.Column().Style(uikit.PageFill).Children(func() {
		ui.Row().Style(uikit.ToolbarRow).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(4), s.Grow(1), s.Overflow(s.ScrollX)).Children(func() {
				// Reactive tab list updates whenever tabs or activeIdx change!
				ui.Dynamic(func() {
					zh := i18n.IsZH()
					list := ns.tabs.Get()
					curIdx := ns.activeIdx.Get()
					for i, tab := range list {
						idxCopy := i
						tCopy := tab
						if idxCopy == curIdx {
							ui.PrimaryButton(tCopy.Title).Style(uikit.SquareControl).OnClick(func() { ns.selectTab(idxCopy) })
						} else {
							ui.Button(tCopy.Title).Style(uikit.SquareControl).OnClick(func() { ns.selectTab(idxCopy) })
						}
					}
					newLbl := "+ New"
					if zh {
						newLbl = "+ 新建"
					}
					ui.Button(newLbl).Style(uikit.SquareControl).Label("New Scratchpad Tab").OnClick(ns.createNewTab)
				})
			})

			ui.DynamicOn(i18n.LangSignal.Get, func(lang string) {
				if lang == "en-US" {
					ui.Segmented(ns.viewMode, "Edit", "Split", "Preview").Label("Note view mode").Style(uikit.SquareControl)
				} else {
					ui.Segmented(ns.viewMode, "编辑", "分栏", "预览").Label("Note view mode").Style(uikit.SquareControl)
				}
			})

			ui.Button(i18n.TFunc("导出…", "Export…")).Style(uikit.SquareControl).OnClick(ns.exportToFile)
			ui.Button(i18n.TFunc("删除", "Delete")).Style(uikit.SquareControl).OnClick(func() {
				list := ns.tabs.Peek()
				idx := ns.activeIdx.Peek()
				if idx >= 0 && idx < len(list) {
					remaining := ns.store.DeleteTab(list[idx].ID)
					ns.tabs.Set(remaining)
					ns.selectTab(min(idx, len(remaining)-1))
				}
			})
		})
		ui.Divider()
		ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.Height(0)).Children(func() {
			// DynamicOn remounts editor/split/markdown cleanly whenever viewMode changes!
			ui.DynamicOn(ns.viewMode.Get, func(mode int) {
				switch mode {
				case 0:
					editor.View(ns.edState).AutoFocus().Style(s.Width(s.Fill), s.Height(s.Fill))
				case 1:
					ui.SplitPercent(ns.splitRatio,
						func() { editor.View(ns.edState).AutoFocus().Style(s.Width(s.Fill), s.Height(s.Fill)) },
						func() {
							ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(12, 16)).Children(func() {
								markdown.View(ns.mdText, nil)
							})
						},
					).Style(s.Width(s.Fill), s.Height(s.Fill))
				default:
					ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(14, 18)).Children(func() {
						markdown.View(ns.mdText, nil)
					})
				}
			})
		})
		ui.Divider()
		ui.Row().Style(s.Direction(s.Horizontal), s.Height(26), s.Padding(0, 12), s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Text(func() string {
				txt := ns.mdText.Get()
				lines := 0
				if txt != "" {
					lines = strings.Count(txt, "\n") + 1
				}
				words := len(strings.Fields(txt))
				chars := len([]rune(txt))
				if i18n.IsZH() {
					return fmt.Sprintf("%d 行  ·  %d 词  ·  %d 字符", lines, words, chars)
				}
				return fmt.Sprintf("%d lines  ·  %d words  ·  %d chars", lines, words, chars)
			}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Font("monospace"))
		})
	})
}
