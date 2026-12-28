package uikit

import (
	"math"
	"runtime"
	"strings"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/scriptk1d/nothing"
	"github.com/scriptk1d/nothing/components"
	"github.com/scriptk1d/nothing/icons"
	"github.com/scriptk1d/nothing/theme"
)

// Global reactive appearance and upstream `nothing` theme/zoom controllers shared across all windows.
var (
	OpacitySignal          = ui.NewSignal(0.72)
	GaussianBlurSignal     = ui.NewSignal(true)
	BlurStyleSignal        = ui.NewSignal("liquid-glass") // "frosted" | "liquid-glass"
	BlurChildWindowsSignal = ui.NewSignal(true)
	ThemeModeSignal        = ui.NewSignal("system")           // "system", "light", "dark", "scheme"
	ThemeSchemeSignal      = ui.NewSignal("Catppuccin Mocha") // nothing/theme scheme name
	SystemDarkSignal       = ui.NewSignal(true)               // tracks OS dark/light preference

	ThemeMgr = nothing.NewThemeManager("Catppuccin Mocha")
	ZoomCtrl = nothing.NewZoomController(100)
)

// Shared zero-radius (100% sharp 90-degree square corners) design tokens built on `nothing` semantic palette tokens.
var (
	PageFill = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Radius(0))

	SquareControl = s.Radius(0)

	ToolbarRow = s.Of(
		s.Direction(s.Horizontal),
		s.Padding(8, 12),
		s.Gap(8),
		s.Align(s.Center),
		s.Width(s.Fill),
		s.Radius(0),
	)

	CardBox = s.Of(
		s.Padding(12, 14),
		s.Radius(0),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Background(s.Palette.Surface),
		s.Gap(8),
		s.Width(s.Fill),
	)

	CardRow = s.Of(
		s.Direction(s.Horizontal),
		s.Padding(8, 12),
		s.Radius(0),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Background(s.Palette.Surface),
		s.Align(s.Center),
		s.Gap(10),
		s.Width(s.Fill),
	)

	ChipAccent = s.Of(
		s.Direction(s.Horizontal),
		s.Padding(4, 10),
		s.Radius(0),
		s.Gap(6),
		s.Align(s.Center),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Accent),
		s.Background(s.Palette.SurfaceHover),
		s.TextColor(s.Palette.Accent),
		s.NoShrink(true),
	)

	ChipPayload = s.Of(
		s.Direction(s.Horizontal),
		s.Padding(3, 9),
		s.Radius(0),
		s.Gap(6),
		s.Align(s.Center),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.BorderStrong),
		s.Background(s.Palette.Surface),
		s.FontSize(12),
		s.NoShrink(true),
	)

	BadgePill = s.Of(
		s.Padding(2, 7),
		s.Radius(0),
		s.FontSize(10.5),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.TextColor(s.Palette.TextMuted),
		s.NoShrink(true),
	)

	SectionHeading = s.Of(
		s.FontSize(12),
		s.FontWeight(s.Semibold),
		s.TextColor(s.Palette.TextMuted),
	)

	MonoValue = s.Of(
		s.Font("monospace"),
		s.FontSize(12.5),
		s.SingleLine(true),
		s.Grow(1),
	)
)

// srgbLinear converts an 8-bit sRGB channel (0..255) to linear light (0..1) per WCAG 2.1.
func srgbLinear(v uint8) float64 {
	x := float64(v) / 255.0
	if x <= 0.04045 {
		return x / 12.92
	}
	return math.Pow((x+0.055)/1.055, 2.4)
}

// RelativeLuminance returns the WCAG 2.1 relative luminance (0..1) of an sRGB color.
func RelativeLuminance(c s.Color) float64 {
	sr := c.SRGB()
	return 0.2126*srgbLinear(sr.R) + 0.7152*srgbLinear(sr.G) + 0.0722*srgbLinear(sr.B)
}

// ContrastTextFor selects a crisp dark-ink or pure-white foreground color maximizing WCAG contrast against bg.
func ContrastTextFor(bg s.Color) s.Color {
	if RelativeLuminance(bg) > 0.20 {
		return s.RGB(12, 16, 24)
	}
	return s.RGB(255, 255, 255)
}

// ResolveEffectiveScheme chooses the `nothing/theme` scheme matching mode + preferredScheme + system dark state.
func ResolveEffectiveScheme(mode, preferredScheme string, sysDark bool) string {
	if preferredScheme == "" {
		preferredScheme = "Catppuccin Mocha"
	}
	pal, err := theme.Builtin(preferredScheme)
	palDark := err != nil || pal == nil || pal.IsDark()

	switch mode {
	case "light":
		if palDark {
			return "Catppuccin Latte"
		}
		return preferredScheme
	case "dark":
		if !palDark {
			return "Catppuccin Mocha"
		}
		return preferredScheme
	case "scheme":
		return preferredScheme
	default: // "system"
		if sysDark {
			if !palDark {
				return "Catppuccin Mocha"
			}
			return preferredScheme
		}
		if palDark {
			return "Catppuccin Latte"
		}
		return preferredScheme
	}
}

// SyncThemeManager updates the shared `nothing.ThemeManager` outside any reactive `ui.Effect`
// so MyGo's owned-scope signal invariant (`WriteInOwnedScope`) is respected across multi-window updates.
func SyncThemeManager() {
	effScheme := ResolveEffectiveScheme(ThemeModeSignal.Peek(), ThemeSchemeSignal.Peek(), SystemDarkSignal.Peek())
	_, pal := theme.DeriveUIThemeByName(effScheme)
	if pal != nil && ThemeMgr.Name.Peek() != pal.Name {
		ThemeMgr.Name.Set(pal.Name)
		ThemeMgr.Palette.Set(pal)
	}
}

// IsLiquidGlassActive reactively reports whether MyGo's Liquid Glass material mode is enabled on the window.
func IsLiquidGlassActive(isChildWindow bool) bool {
	useChild := BlurChildWindowsSignal.Get()
	opacity := float32(OpacitySignal.Get())
	blurOn := GaussianBlurSignal.Get()
	blurStyle := BlurStyleSignal.Get()
	if isChildWindow && !useChild {
		return false
	}
	if opacity >= 0.999 {
		return false
	}
	return blurOn && blurStyle == "liquid-glass"
}

// IsThemeDark reactively reports whether the effective palette is dark.
func IsThemeDark() bool {
	effScheme := ResolveEffectiveScheme(ThemeModeSignal.Get(), ThemeSchemeSignal.Get(), SystemDarkSignal.Get())
	pal, err := theme.Builtin(effScheme)
	return err != nil || pal == nil || pal.IsDark()
}

// EffectiveAccentColor reactively resolves the active theme's sRGB accent color for `glass.Glass.Tint`.
func EffectiveAccentColor() s.Color {
	effScheme := ResolveEffectiveScheme(ThemeModeSignal.Get(), ThemeSchemeSignal.Get(), SystemDarkSignal.Get())
	th, _ := theme.DeriveUIThemeByName(effScheme)
	return th.Accent.SRGB()
}

// ApplyRootSurface configures MyGo's root context following `examples/launcher` and `examples/vibrancy`:
// clears the swapchain root to transparent, enforces 0px square corners, preserves the `nothing` OKLab
// palette, and keeps `th.Background` 100% opaque so `ui.Select`, `ui.Menu`, `ui.Popover`, and
// `CommandPalette` popups always render crisp and solid.
func ApplyRootSurface(c *ui.Context, isFramelessPanel bool, isChildWindow bool) {
	_ = isFramelessPanel
	vibrant := c.Vibrancy()

	c.Root().Style(s.Of(s.Radius(0), s.Background(s.Transparent)))

	c.SetZoom(float32(ZoomCtrl.Percent.Peek()) / 100.0)
	ui.Effect(func() {
		c.SetZoom(ZoomCtrl.Factor())
	})

	ui.Effect(func() {
		mode := ThemeModeSignal.Get()
		scheme := ThemeSchemeSignal.Get()
		sysDark := SystemDarkSignal.Get()
		opacity := float32(OpacitySignal.Get())
		useChild := BlurChildWindowsSignal.Get()
		hasNativeMat := vibrant.Get()
		blurOn := GaussianBlurSignal.Get()
		blurStyle := BlurStyleSignal.Get()

		effScheme := ResolveEffectiveScheme(mode, scheme, sysDark)
		th, pal := theme.DeriveUIThemeByName(effScheme)

		th.Radius = 0
		isDark := pal == nil || pal.IsDark()
		th.Dark = isDark

		hiText := ContrastTextFor(th.Accent)
		th.AccentText = hiText
		th.MenuHighlight = th.Accent
		th.MenuHighlightText = hiText

		effAlpha := opacity
		if isChildWindow && !useChild {
			effAlpha = 1.0
		}

		// Keep `th.Background` 100% opaque at all times because MyGo's built-in Select, Combobox,
		// Menu, and Popover overlays fill their floating popup panels with `s.Palette.Background`.
		baseBg := th.Background.SRGB()
		baseSurf := th.Surface.SRGB()
		baseHover := th.SurfaceHover.SRGB()
		basePress := th.SurfacePressed.SRGB()

		th.Background = baseBg.Alpha(1.0)
		if effAlpha < 0.999 {
			liquid := (blurOn || hasNativeMat) && blurStyle == "liquid-glass" && (!isChildWindow || useChild)
			if liquid {
				// Translucent surface controls and boosted muted-text contrast matching `plugins/glass`
				// `paneTone` so KWin / OS compositor blur reads vividly while text stays legible over any backdrop.
				if isDark {
					surfAlpha := min(0.62, max(0.22, effAlpha*0.44))
					th.Surface = baseSurf.Mix(s.RGB(255, 255, 255), 0.10).Alpha(surfAlpha)
					th.SurfaceHover = baseHover.Mix(s.RGB(255, 255, 255), 0.16).Alpha(min(0.76, surfAlpha+0.14))
					th.SurfacePressed = basePress.Mix(s.RGB(255, 255, 255), 0.20).Alpha(min(0.84, surfAlpha+0.22))
					th.TextMuted = th.TextMuted.SRGB().Mix(s.RGB(255, 255, 255), 0.34)
					th.Border = s.RGBA(255, 255, 255, 0.20)
					th.BorderStrong = s.RGBA(255, 255, 255, 0.34)
				} else {
					surfAlpha := min(0.78, max(0.36, effAlpha*0.66))
					th.Surface = s.RGBA(255, 255, 255, surfAlpha)
					th.SurfaceHover = s.RGBA(255, 255, 255, min(0.88, surfAlpha+0.12))
					th.SurfacePressed = s.RGBA(255, 255, 255, min(0.94, surfAlpha+0.18))
					th.TextMuted = th.TextMuted.SRGB().Mix(s.RGB(12, 16, 24), 0.36)
					th.Border = s.RGBA(15, 23, 42, 0.16)
					th.BorderStrong = s.RGBA(15, 23, 42, 0.28)
				}
			} else {
				surfAlpha := min(0.88, max(0.40, effAlpha*0.78))
				th.Surface = baseSurf.Alpha(surfAlpha)
				th.SurfaceHover = baseHover.Alpha(min(0.94, surfAlpha+0.12))
				th.SurfacePressed = basePress.Alpha(min(0.97, surfAlpha+0.18))
			}
		}

		c.SetTheme(th)
	})
}

// RootFrameStyle returns the reactive outer container style for a window's root layout box.
// In Liquid Glass mode, it renders `NSGlassEffectView`'s translucent crystal tone (`plugins/glass/glass.go`
// `paneTone`) over the OS compositor's live Gaussian blur (KWin Wayland/X11, macOS `VibrancyGlass`, or
// Windows `VibrancyAcrylic`), paired with `PaintNSGlassRim` for the 1px top/bottom directional rim light.
func RootFrameStyle(isFramelessPanel bool, isChildWindow ...bool) s.Attr {
	child := len(isChildWindow) > 0 && isChildWindow[0]
	vibrant := ui.Current().Vibrancy()
	return s.Dynamic(func() s.Attr {
		mode := ThemeModeSignal.Get()
		scheme := ThemeSchemeSignal.Get()
		sysDark := SystemDarkSignal.Get()
		opacity := float32(OpacitySignal.Get())
		useChild := BlurChildWindowsSignal.Get()
		blurOn := GaussianBlurSignal.Get()
		blurStyle := BlurStyleSignal.Get()
		hasOSVibrancy := vibrant.Get()

		effScheme := ResolveEffectiveScheme(mode, scheme, sysDark)
		th, pal := theme.DeriveUIThemeByName(effScheme)
		isDark := pal == nil || pal.IsDark()
		baseBg := th.Background.SRGB()

		effAlpha := opacity
		if child && !useChild {
			effAlpha = 1.0
		}

		attrs := []s.Attr{
			s.Width(s.Fill),
			s.Height(s.Fill),
			s.Radius(0),
		}

		if effAlpha >= 0.999 {
			attrs = append(attrs, s.Background(baseBg.Alpha(1.0)))
			if isFramelessPanel {
				attrs = append(attrs, s.BorderWidth(1), s.BorderColor(s.Palette.BorderStrong))
			}
			return s.Of(attrs...)
		}

		if (blurOn || hasOSVibrancy) && blurStyle == "liquid-glass" && (!child || useChild) {
			// Exact `NSGlassEffectView` (`plugins/glass/glass.go` `paneDarkLow = 0.15`, `paneDarkHigh = 0.51`,
			// `paneLightLow = 0.54`) affine solution over OS compositor Gaussian blur:
			// At default 72% opacity, `alpha = 0.72 * 0.88 = 0.634` maps pure black (0.0) to 0.15 and pure
			// white (1.0) to 0.51, matching the `plugins/glass` preview pane's frosted tone and legibility.
			scale := float32(0.88)
			if hasOSVibrancy {
				scale = 0.34
			}
			if isDark {
				liftTop, liftMid, liftBot := float32(0.20), float32(0.13), float32(0.16)
				if isFramelessPanel {
					liftTop, liftMid, liftBot = 0.32, 0.21, 0.25
				}
				aMid := max(0.14, min(0.88, effAlpha*scale))
				aTop := min(0.92, aMid+0.07)
				aBot := min(0.90, aMid+0.04)
				topCol := baseBg.Mix(s.RGB(255, 255, 255), liftTop).Alpha(aTop)
				midCol := baseBg.Mix(s.RGB(236, 242, 255), liftMid).Alpha(aMid)
				botCol := baseBg.Mix(s.RGB(244, 248, 255), liftBot).Alpha(aBot)
				attrs = append(attrs, ui.GradientFill(ui.LinearGradient{
					Angle: 180,
					Stops: []ui.GradientStop{
						{Color: topCol, At: 0},
						{Color: midCol, At: 0.46},
						{Color: botCol, At: 1},
					},
				}))
			} else {
				aMid := max(0.18, min(0.90, effAlpha*(scale-0.12)))
				aTop := min(0.94, aMid+0.08)
				aBot := min(0.92, aMid+0.04)
				attrs = append(attrs, ui.GradientFill(ui.LinearGradient{
					Angle: 180,
					Stops: []ui.GradientStop{
						{Color: s.RGBA(255, 255, 255, aTop), At: 0},
						{Color: baseBg.Mix(s.RGB(255, 255, 255), 0.76).Alpha(aMid), At: 0.48},
						{Color: s.RGBA(255, 255, 255, aBot), At: 1},
					},
				}))
			}
			return s.Of(attrs...)
		}

		bgAlpha := effAlpha
		if hasOSVibrancy && blurOn && (!child || useChild) {
			if effAlpha <= 0.20 {
				bgAlpha = 0
			} else {
				bgAlpha = effAlpha * 0.45
			}
		} else if blurOn && (!child || useChild) {
			bgAlpha = max(0.14, min(0.94, effAlpha*0.84))
		}

		if bgAlpha <= 0.001 {
			attrs = append(attrs, s.Background(s.Transparent))
		} else {
			attrs = append(attrs, s.Background(baseBg.Alpha(bgAlpha)))
		}
		if isFramelessPanel {
			attrs = append(attrs, s.BorderWidth(1), s.BorderColor(s.Palette.BorderStrong))
		}
		return s.Of(attrs...)
	})
}

// PaintNSGlassRim draws the exact `NSGlassEffectView` directional rim light and soft bezel cushion
// from MyGo's official `plugins/glass/glass.glsl` (`light = pi/2`, `rim = 0.35..0.50`, `rimWidth = 1`,
// `l = abs(n.y)`, Gaussian inner falloff `exp(-r*r)`) onto translucent OS-blurred windows and cards
// without overwriting window alpha to 1.0.
func PaintNSGlassRim(p *ui.Painter, box ui.Rect, isChildWindow bool) {
	if box.W <= 4 || box.H <= 4 || !IsLiquidGlassActive(isChildWindow) {
		return
	}
	if p.Theme().Dark {
		// Soft Gaussian lens falloff inside the top & bottom glass bezel (`exp(-r*r)` in `glass.glsl:56`).
		p.InsetShadow(box, 0, 0, 1, 14, 0, s.RGBA(255, 255, 255, 0.22))
		p.InsetShadow(box, 0, 0, -1, 11, 0, s.RGBA(255, 255, 255, 0.12))
		// 1px directional specular rim (`light = pi/2`: top & bottom lit at `rim = 0.50`, sides shaded).
		p.Line(box.X, box.Y+0.5, box.X+box.W, box.Y+0.5, 1, s.RGBA(255, 255, 255, 0.54))
		p.Line(box.X, box.Y+box.H-0.5, box.X+box.W, box.Y+box.H-0.5, 1, s.RGBA(255, 255, 255, 0.40))
		p.Line(box.X+0.5, box.Y+1, box.X+0.5, box.Y+box.H-1, 1, s.RGBA(255, 255, 255, 0.18))
		p.Line(box.X+box.W-0.5, box.Y+1, box.X+box.W-0.5, box.Y+box.H-1, 1, s.RGBA(255, 255, 255, 0.18))
	} else {
		p.InsetShadow(box, 0, 0, 1, 14, 0, s.RGBA(255, 255, 255, 0.84))
		p.Line(box.X, box.Y+0.5, box.X+box.W, box.Y+0.5, 1, s.RGBA(255, 255, 255, 0.96))
		p.Line(box.X, box.Y+box.H-0.5, box.X+box.W, box.Y+box.H-0.5, 1, s.RGBA(255, 255, 255, 0.82))
		p.Line(box.X+0.5, box.Y+1, box.X+0.5, box.Y+box.H-1, 1, s.RGBA(15, 23, 42, 0.14))
		p.Line(box.X+box.W-0.5, box.Y+1, box.X+box.W-0.5, box.Y+box.H-1, 1, s.RGBA(15, 23, 42, 0.14))
	}
}

// SidebarRailStyle returns the reactive navigation sidebar style for Settings,
// following `examples/vibrancy/main.go`.
func SidebarRailStyle() s.Attr {
	vibrant := ui.Current().Vibrancy()
	return s.Dynamic(func() s.Attr {
		hasOSVibrancy := vibrant.Get()
		useChild := BlurChildWindowsSignal.Get()
		liquid := IsLiquidGlassActive(true)
		dark := IsThemeDark()
		base := []s.Attr{
			s.Width(218),
			s.Height(s.Fill),
			s.Padding(14, 10),
			s.Gap(4),
			s.Radius(0),
			s.BorderWidth(0, 1, 0, 0),
			s.BorderColor(s.Palette.Border),
			s.NoShrink(true),
		}
		if hasOSVibrancy && useChild {
			return s.Of(append(base, s.Background(s.Transparent))...)
		}
		if liquid {
			if dark {
				return s.Of(append(base, s.Background(s.RGBA(255, 255, 255, 0.04)))...)
			}
			return s.Of(append(base, s.Background(s.RGBA(255, 255, 255, 0.36)))...)
		}
		return s.Of(append(base, s.Background(s.Palette.Surface))...)
	})
}

// SelectedRowMaterial returns MyGo's official `glass.Glass` interactive tinted material when Liquid Glass
// mode is active (`examples/gallery/glass.go:100-102`), or nil in Frosted/Opaque modes.
func SelectedRowMaterial(isChildWindow bool) ui.Material {
	acc := EffectiveAccentColor()
	if !IsLiquidGlassActive(isChildWindow) {
		return nil
	}
	return glass.Glass{
		Style:       glass.Regular,
		Tint:        acc,
		Interactive: true,
	}
}

// SelectedRowStyle returns the selected-row style for the Main Floating Panel and Super Panel:
// when Liquid Glass is active, `SelectedRowMaterial` paints the background with `glass.Glass` and
// foreground text uses high-contrast `s.Palette.AccentText`; otherwise uses `examples/launcher` accent fill.
func SelectedRowStyle(base s.Attr, isChildWindow ...bool) s.Attr {
	child := len(isChildWindow) > 0 && isChildWindow[0]
	if IsLiquidGlassActive(child) {
		return s.Of(
			base,
			s.TextColor(s.Palette.AccentText),
		)
	}
	return s.Of(
		base,
		s.Background(s.Palette.Accent.Alpha(0.88)),
		s.TextColor(s.Palette.AccentText),
	)
}

var previewTiles = [][2]s.Color{
	{s.Hex("#0ea5e9"), s.Hex("#6366f1")},
	{s.Hex("#a855f7"), s.Hex("#ec4899")},
	{s.Hex("#10b981"), s.Hex("#14b8a6")},
	{s.Hex("#ef4444"), s.Hex("#f59e0b")},
}

// RenderLiquidGlassPreview renders an official `plugins/glass` showcase inside Settings -> Appearance
// modeled directly on MyGo's `examples/gallery/glass.go` and `examples/liquid-glass/main.go`.
func RenderLiquidGlassPreview(isZH func() bool) {
	ui.Box().Style(
		s.Width(s.Fill),
		s.Height(104),
		s.Radius(0),
		s.Background(s.Palette.Surface),
		s.Overflow(s.Clip),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Row().Style(
			s.Position(s.Absolute),
			s.Top(0),
			s.Left(0),
			s.Right(0),
			s.Bottom(0),
			s.Padding(10),
			s.Gap(10),
			s.Align(s.Stretch),
		).Children(func() {
			for i, pair := range previewTiles {
				a, b := pair[0], pair[1]
				idx := i + 1
				ui.Column().Style(
					s.Grow(1),
					s.Radius(0),
					s.Padding(8, 10),
					s.Justify(s.SpaceBetween),
					ui.GradientFill(ui.LinearGradient{From: a, To: b, Angle: 135}),
				).Children(func() {
					ui.Text("MyGo").Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.RGB(255, 255, 255)), s.SingleLine(true))
					ui.Text(strings.Repeat("◆ ", idx)).Style(s.FontSize(11), s.TextColor(s.RGBA(255, 255, 255, 0.80)), s.SingleLine(true))
				})
			}
		})

		ui.Row().
			Role(ui.RoleButton).
			Focusable().
			OnClick(func() {}).
			Style(
				s.Position(s.Absolute),
				s.Left(36),
				s.Right(36),
				s.Top(16),
				s.Bottom(16),
				s.Padding(10, 16),
				s.Gap(12),
				s.Align(s.Center),
				s.Justify(s.SpaceBetween),
				s.Radius(0),
				s.Cursor(s.CursorPointer),
			).
			MaterialFunc(func() ui.Material {
				if BlurStyleSignal.Get() == "liquid-glass" {
					return glass.Glass{
						Style:       glass.Regular,
						Clarity:     0.25,
						Interactive: true,
					}
				}
				return glass.Blur{Radius: 10}
			}).
			Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
					ui.Text(func() string {
						liquid := BlurStyleSignal.Get() == "liquid-glass"
						if isZH != nil && isZH() {
							if liquid {
								return "MyGo 官方 plugins/glass · Liquid Glass (Interactive)"
							}
							return "MyGo 官方 plugins/glass · Backdrop Blur"
						}
						if liquid {
							return "Official MyGo plugins/glass · Liquid Glass (Interactive)"
						}
						return "Official MyGo plugins/glass · Backdrop Blur"
					}).Style(s.FontSize(12.5), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text), s.SingleLine(true))

					ui.Text(func() string {
						liquid := BlurStyleSignal.Get() == "liquid-glass"
						if isZH != nil && isZH() {
							if liquid {
								return "悬停点亮边缘高光，按压微缩形变，边缘折射底层内容"
							}
							return "均匀背景高斯柔化，无液态透镜边缘折射"
						}
						if liquid {
							return "Hover lights the rim, press grows the glass, bezel bends what is underneath"
						}
						return "Even backdrop Gaussian blur without glass bezel refraction"
					}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				})

				ui.Row().
					Style(
						s.Padding(6, 12),
						s.Radius(0),
						s.Align(s.Center),
						s.NoShrink(true),
						s.Dynamic(func() s.Attr {
							if BlurStyleSignal.Get() == "liquid-glass" {
								return s.TextColor(s.Palette.AccentText)
							}
							return s.Of(s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText))
						}),
					).
					MaterialFunc(func() ui.Material {
						acc := EffectiveAccentColor()
						if BlurStyleSignal.Get() == "liquid-glass" {
							return glass.Glass{
								Style:       glass.Regular,
								Tint:        acc,
								Interactive: true,
							}
						}
						return nil
					}).
					Children(func() {
						ui.Text(func() string {
							if isZH != nil && isZH() {
								return "实时预览"
							}
							return "Live Glass"
						}).Style(s.FontSize(11), s.FontWeight(s.Bold), s.SingleLine(true))
					})
			})
	})
}

// --- Zero-Radius Wrappers over Upstream `github.com/scriptk1d/nothing/components` ---

// Card renders a zero-radius surface container that adopts `NSGlassEffectView` translucency and
// 1px directional rim lighting over OS compositor blur when Liquid Glass mode is active.
func Card(children func(), extraStyle ...s.Attr) ui.Element {
	return ui.Column().
		Style(
			s.Dynamic(func() s.Attr {
				liquid := IsLiquidGlassActive(true)
				dark := IsThemeDark()
				base := []s.Attr{
					s.Width(s.Fill),
					s.Padding(12, 14),
					s.Gap(8),
					s.Radius(0),
				}
				if !liquid {
					base = append(base,
						s.BorderWidth(1),
						s.BorderColor(s.Palette.Border),
						s.Background(s.Palette.Surface),
					)
					return s.Of(base...)
				}
				if dark {
					base = append(base, s.Background(s.RGBA(255, 255, 255, 0.05)))
				} else {
					base = append(base, s.Background(s.RGBA(255, 255, 255, 0.44)))
				}
				return s.Of(base...)
			}),
			s.Of(extraStyle...),
		).
		Draw(func(p *ui.Painter, box ui.Rect) {
			PaintNSGlassRim(p, box, true)
		}).
		Children(children)
}

// SectionHeader delegates to upstream `nothing/components.SectionHeader`.
func SectionHeader(icon *ui.SVG, title, subtitle string, trailing func()) ui.Element {
	return components.SectionHeader(icon, title, subtitle, trailing)
}

// PrimaryButton renders an upstream `nothing/components.PrimaryButton` with 0px square corners.
func PrimaryButton[T ui.StringValue](label T, onClick func()) ui.Element {
	return components.PrimaryButton(label, onClick).Style(s.Radius(0))
}

// PrimaryButtonSM renders an upstream `nothing/components.PrimaryButtonSM` with 0px square corners.
func PrimaryButtonSM[T ui.StringValue](label T, onClick func()) ui.Element {
	return components.PrimaryButtonSM(label, onClick).Style(s.Radius(0))
}

// SecondaryButton renders an upstream `nothing/components.SecondaryButton` with 0px square corners.
func SecondaryButton[T ui.StringValue](label T, onClick func()) ui.Element {
	return components.SecondaryButton(label, onClick).Style(s.Radius(0))
}

// SecondaryButtonSM renders an upstream `nothing/components.SecondaryButtonSM` with 0px square corners.
func SecondaryButtonSM[T ui.StringValue](label T, onClick func()) ui.Element {
	return components.SecondaryButtonSM(label, onClick).Style(s.Radius(0))
}

// DangerButtonSM renders an upstream `nothing/components.DangerButtonSM` with 0px square corners.
func DangerButtonSM[T ui.StringValue](label T, onClick func()) ui.Element {
	return components.DangerButtonSM(label, onClick).Style(s.Radius(0))
}

// ChipButton renders a sharp 0px-radius selectable chip; when active in Liquid Glass mode, it uses
// MyGo's official interactive tinted `glass.Glass` material with high-contrast `AccentText`.
func ChipButton(text, tip string, active bool, onClick func()) ui.Element {
	btn := ui.ButtonBase().
		Label(text).
		Tooltip(tip).
		Style(s.Dynamic(func() s.Attr {
			liquid := active && IsLiquidGlassActive(true)
			fg := s.Palette.Text
			bg := s.Palette.Surface
			border := s.Palette.Border
			if liquid {
				fg = s.Palette.AccentText
				bg = s.Transparent
				border = s.Transparent
			} else if active {
				fg = s.Palette.Accent
				bg = s.Palette.SurfaceHover
				border = s.Palette.Accent
			}
			attrs := []s.Attr{
				s.Height(24),
				s.Padding(0, 9),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Radius(0),
				s.Background(bg),
				s.BorderWidth(1),
				s.BorderColor(border),
				s.TextColor(fg),
				s.Cursor(s.CursorPointer),
				s.Shrink(0),
			}
			if !liquid {
				attrs = append(attrs, s.Hover(s.Background(s.Palette.SurfaceHover), s.BorderColor(s.Palette.Accent)))
			}
			return s.Of(attrs...)
		})).
		MaterialFunc(func() ui.Material {
			acc := EffectiveAccentColor()
			if active && IsLiquidGlassActive(true) {
				return glass.Glass{
					Style:       glass.Regular,
					Tint:        acc,
					Interactive: true,
				}
			}
			return nil
		})
	if onClick != nil {
		btn = btn.OnClick(onClick)
	}
	weight := s.Regular
	if active {
		weight = s.Semibold
	}
	return btn.Children(func() {
		ui.Text(text).Style(
			s.FontSize(11),
			s.FontWeight(weight),
			s.SingleLine(true),
		)
	})
}

// StatusBadge renders a 0px sharp-cornered semantic badge using translucent `s.Palette.Surface`.
func StatusBadge(label string, tone components.BadgeTone) ui.Element {
	dot := s.Palette.TextMuted
	fg := s.Palette.Text
	border := s.Palette.Border
	switch tone {
	case components.ToneAccent:
		dot = s.Palette.Accent
		fg = s.Palette.Accent
		border = s.Palette.Accent.Alpha(0.60)
	case components.ToneSuccess:
		dot = s.Palette.Success
		fg = s.Palette.Success
		border = s.Palette.Success.Alpha(0.60)
	case components.ToneWarning:
		dot = s.Palette.Warning
		fg = s.Palette.Warning
		border = s.Palette.Warning.Alpha(0.60)
	case components.ToneDanger:
		dot = s.Palette.Danger
		fg = s.Palette.Danger
		border = s.Palette.Danger.Alpha(0.60)
	}
	return ui.Row().Style(
		s.Height(20),
		s.Padding(0, 7),
		s.Gap(5),
		s.Align(s.Center),
		s.Radius(0),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(border),
		s.Shrink(0),
	).Children(func() {
		ui.Box().Style(s.Width(5), s.Height(5), s.Radius(0), s.Background(dot), s.Shrink(0))
		ui.Text(label).Style(s.FontSize(10), s.FontWeight(s.Medium), s.TextColor(fg), s.SingleLine(true))
	})
}

// InfoHelpPopover renders an unobtrusive 18x18 0px-radius info button whose popover panel uses
// opaque `s.Palette.Background` and `s.Radius(0)` so contextual help never bleeds background controls through.
func InfoHelpPopover(title string, helpFn func() string) ui.Element {
	lbl := strings.TrimSpace(title)
	if lbl == "" {
		lbl = "Help"
	} else if !strings.HasSuffix(lbl, " Help") {
		lbl += " Help"
	}
	openSig := ui.NewSignal(false)
	btn := ui.ButtonBase().
		Label(lbl).
		Tooltip(func() string {
			if helpFn == nil {
				return ""
			}
			return helpFn()
		}).
		OnClick(func() {
			openSig.Update(func(v bool) bool { return !v })
		}).
		Style(
			s.Width(18),
			s.Height(18),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Radius(0),
			s.TextColor(s.Palette.TextMuted),
			s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Accent)),
			s.Cursor(s.CursorPointer),
			s.Shrink(0),
		).
		Children(func() {
			ui.Icon(icons.Info).Style(s.Width(12), s.Height(12))
		})

	ui.Popover(btn, openSig, func(panel ui.Element) {
		panel.Style(
			s.MaxWidth(320),
			s.Padding(10, 12),
			s.Radius(0),
			s.Background(s.Palette.Background),
			s.BorderWidth(1),
			s.BorderColor(s.Palette.BorderStrong),
			s.Shadow(s.BoxShadow{Y: 8, Blur: 24, Color: s.RGBA(0, 0, 0, 0.35)}),
		)
		ui.Column().Style(s.Gap(6), s.Width(s.Fill), s.MinWidth(0)).Children(func() {
			ui.Row().Style(s.Justify(s.SpaceBetween), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
				ui.Text(lbl).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Accent))
				components.GhostIconButton(icons.Close, "Close", false, func() {
					openSig.Set(false)
				}).Style(s.Radius(0))
			})
			ui.Text(func() string {
				if helpFn == nil {
					return ""
				}
				return helpFn()
			}).Style(s.FontSize(11.5), s.TextColor(s.Palette.Text), s.Width(s.Fill))
		})
	})
	return btn
}

// IconButton renders a reactive 26x26 zero-radius icon button styled consistently with `nothing/components.GhostIconButton`.
func IconButton(icon *ui.SVG, label string, active func() bool, onClick func()) ui.Element {
	btn := ui.ButtonBase().
		Label(label).
		Tooltip(label).
		Style(s.Dynamic(func() s.Attr {
			isAct := active != nil && active()
			fg := s.Palette.TextMuted
			bg := s.Transparent
			border := s.Transparent
			if isAct {
				fg = s.Palette.Accent
				bg = s.Palette.SurfaceHover
				border = s.Palette.Accent
			}
			return s.Of(
				s.Width(26),
				s.Height(26),
				s.Radius(0),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Background(bg),
				s.BorderWidth(1),
				s.BorderColor(border),
				s.TextColor(fg),
				s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
				s.Cursor(s.CursorPointer),
				s.Shrink(0),
			)
		})).
		Children(func() {
			if icon != nil {
				ui.Icon(icon).Style(s.Width(14), s.Height(14))
			}
		})
	if onClick != nil {
		btn = btn.OnClick(onClick)
	}
	return btn
}

// ToggleSwitch renders a crisp zero-radius (90-degree square) accessible boolean switch built on
// `ui.SwitchBase(sig)`. Preserves native click + Space/Enter toggling and fires onChange via `ui.Watch`.
func ToggleSwitch(sig *ui.Signal[bool], accessibleLabel string, displayLabel string, onChange func(bool)) ui.Element {
	if onChange != nil {
		ready := false
		ui.Watch(sig.Get, func(val, _ bool) {
			if !ready {
				ready = true
				return
			}
			onChange(val)
		})
	}
	lbl := accessibleLabel
	if lbl == "" {
		lbl = displayLabel
	}
	el := ui.SwitchBase(sig).
		Label(lbl).
		Style(
			s.Direction(s.Horizontal),
			s.Align(s.Center),
			s.Gap(8),
			s.Cursor(s.CursorPointer),
			s.Shrink(0),
			s.Radius(0),
		)
	el.Children(func() {
		ui.Box().Style(s.Dynamic(func() s.Attr {
			on := sig.Get()
			trackBg := s.Palette.Surface
			trackBorder := s.Palette.BorderStrong
			if on {
				trackBg = s.Palette.Accent
				trackBorder = s.Palette.Accent
			}
			return s.Of(
				s.Width(38),
				s.Height(20),
				s.Padding(2),
				s.Radius(0),
				s.Direction(s.Horizontal),
				s.Align(s.Center),
				s.Background(trackBg),
				s.BorderWidth(1),
				s.BorderColor(trackBorder),
				s.Shrink(0),
			)
		})).Children(func() {
			ui.Show(sig.Get, func() {
				ui.Box().Style(s.Grow(1))
			})
			ui.Box().Style(s.Dynamic(func() s.Attr {
				knobCol := s.Palette.TextMuted
				if sig.Get() {
					knobCol = s.RGB(255, 255, 255)
				}
				return s.Of(
					s.Width(14),
					s.Height(14),
					s.Radius(0),
					s.Background(knobCol),
					s.Shrink(0),
				)
			}))
		})
		if displayLabel != "" {
			ui.Text(displayLabel).Style(s.FontSize(11.5), s.TextColor(s.Palette.Text), s.SingleLine(true))
		}
	})
	return el
}

// SearchInput renders a sharp zero-radius search/filter bar modeled on `nothing/components.SearchInput`.
func SearchInput(querySig *ui.Signal[string], placeholder func() string, onSubmit func()) ui.Element {
	return ui.Row().Style(
		s.Grow(1),
		s.MinWidth(0),
		s.Height(28),
		s.Padding(0, 4, 0, 8),
		s.Gap(6),
		s.Align(s.Center),
		s.Radius(0),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.BorderStrong),
		s.FocusWithin(s.BorderColor(s.Palette.Accent)),
	).Children(func() {
		ui.Icon(icons.Search).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted), s.Shrink(0))
		inp := ui.TextInput(querySig).
			Placeholder(func() string {
				if placeholder == nil {
					return ""
				}
				return placeholder()
			}).
			OnTextKey(func(tk ui.TextKey) bool {
				if tk.Key == ui.KeyEscape && querySig.Peek() != "" {
					tk.SetText("")
					querySig.Set("")
					return true
				}
				return false
			})
		if onSubmit != nil {
			inp.OnSubmit(onSubmit)
		}
		inp.Label("Search Filter").Style(
			s.Grow(1),
			s.MinWidth(0),
			s.FontSize(12),
			s.Radius(0),
			s.BorderWidth(0),
			s.Background(s.Transparent),
			s.Padding(0),
		)
		ui.Show(func() bool { return querySig.Get() != "" }, func() {
			components.GhostIconButton(icons.Close, "Clear (Esc)", false, func() {
				querySig.Set("")
			}).Style(s.Radius(0))
		})
	})
}

// RenderKVCard renders a sharp-cornered horizontal key-value row with an upstream `nothing` action button.
func RenderKVCard(label, value string, copyLabel string, onCopy func(string)) {
	if copyLabel == "" {
		copyLabel = "Copy"
	}
	ui.Row().Style(CardRow).Children(func() {
		ui.Text(label).Style(s.Width(136), s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		ui.Text(value).Style(MonoValue).Selectable()
		btn := SecondaryButtonSM(copyLabel, func() {
			if onCopy != nil && value != "" {
				onCopy(value)
			}
		}).Label("Copy " + label).Disabled(value == "")
		_ = btn
	})
}

// FormatShortcut renders a platform-appropriate human-readable keybinding label.
func FormatShortcut(accel string) string {
	if accel == "" {
		return ""
	}
	if runtime.GOOS == "darwin" {
		return strings.NewReplacer(
			"CmdOrCtrl+", "⌘",
			"Cmd+", "⌘",
			"Super+", "⌘",
			"Ctrl+", "⌃",
			"Alt+", "⌥",
			"Shift+", "⇧",
		).Replace(accel)
	}
	return strings.ReplaceAll(accel, "CmdOrCtrl+", "Ctrl+")
}
