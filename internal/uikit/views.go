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

// Global reactive appearance & upstream `nothing` theme/zoom controllers shared across all windows.
var (
	OpacitySignal          = ui.NewSignal(0.82)
	GaussianBlurSignal     = ui.NewSignal(true)
	BlurStyleSignal        = ui.NewSignal("frosted") // "frosted" | "liquid-glass"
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
// Fixes low-contrast white-on-pastel highlights on schemes like Dracula (#BD93F9) and Catppuccin Mocha (#CBA6F7).
func ContrastTextFor(bg s.Color) s.Color {
	lum := RelativeLuminance(bg)
	// Contrast against white (L=1.0) is 1.05/(lum+0.05); against deep ink #0C1018 (L≈0.0056) is (lum+0.05)/0.0556.
	// Crossing threshold is lum ≈ 0.19.
	if lum > 0.20 {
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
// so MyGo's owned-scope signal invariant (`WriteInOwnedScope`) is always respected across multi-window updates.
func SyncThemeManager() {
	effScheme := ResolveEffectiveScheme(ThemeModeSignal.Peek(), ThemeSchemeSignal.Peek(), SystemDarkSignal.Peek())
	_, pal := theme.DeriveUIThemeByName(effScheme)
	if pal != nil && ThemeMgr.Name.Peek() != pal.Name {
		ThemeMgr.Name.Set(pal.Name)
		ThemeMgr.Palette.Set(pal)
	}
}

// IsLiquidGlassActive reports whether the window currently renders in Apple Liquid Glass mode.
func IsLiquidGlassActive(isChildWindow bool) bool {
	if isChildWindow && !BlurChildWindowsSignal.Get() {
		return false
	}
	if float32(OpacitySignal.Get()) >= 0.999 {
		return false
	}
	return GaussianBlurSignal.Get() && BlurStyleSignal.Get() == "liquid-glass"
}

// IsThemeDark reactively reports whether the effective palette is dark.
func IsThemeDark() bool {
	effScheme := ResolveEffectiveScheme(ThemeModeSignal.Get(), ThemeSchemeSignal.Get(), SystemDarkSignal.Get())
	pal, err := theme.Builtin(effScheme)
	return err != nil || pal == nil || pal.IsDark()
}

// ApplyRootSurface binds the upstream `nothing` OKLab theme engine and UI zoom controller to c,
// forces 0px sharp square corners everywhere, clears the GPU root framebuffer to s.Transparent,
// and keeps `th.Background` opaque (>= 0.97) so all floating dropdowns, selects, menus, and popovers
// render 100% crisp with zero background bleed-through. Window translucency is painted separately
// by RootFrameStyle.
func ApplyRootSurface(c *ui.Context, isFramelessPanel bool, isChildWindow bool) {
	_ = isFramelessPanel
	vibrant := c.Vibrancy()

	// Clear the underlying GPU swapchain target to 0-alpha transparent so RootFrameStyle's
	// translucent backdrop composites cleanly over the OS desktop Gaussian blur.
	c.Root().Style(s.Of(s.Radius(0), s.Background(s.Transparent)))

	// Apply zoom strictly via each window's own reactive Effect.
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

		// Enforce strict 0px sharp corners across every built-in widget, popup, dropdown, and input.
		th.Radius = 0

		isDark := pal == nil || pal.IsDark()
		th.Dark = isDark

		// Match AccentText & MenuHighlightText by WCAG relative luminance so pastel accents
		// (like Dracula #BD93F9 or Catppuccin #CBA6F7) render crisp dark-ink text instead of washed-out white.
		hiText := ContrastTextFor(th.Accent)
		th.AccentText = hiText
		th.MenuHighlight = th.Accent
		th.MenuHighlightText = hiText

		glassActive := (blurOn || hasNativeMat) && (!isChildWindow || useChild)
		effAlpha := opacity
		if isChildWindow && !useChild {
			effAlpha = 1.0
		}

		// CRITICAL: MyGo's ui.Select, ui.SelectNamed, ui.MultiSelect, ui.Combobox, ui.Menu, and
		// CommandPalette all paint their floating popup panel with `s.Palette.Background` (`th.Background`).
		// Therefore `th.Background` MUST remain solid/near-opaque (alpha >= 0.97) at all times!
		baseBg := th.Background.SRGB()
		baseSurf := th.Surface.SRGB()
		baseHover := th.SurfaceHover.SRGB()
		basePress := th.SurfacePressed.SRGB()

		if effAlpha < 0.999 {
			if glassActive && blurStyle == "liquid-glass" {
				if isDark {
					// Solid deep-crystal popup background for Select/Menu overlays; luminous translucent glass controls.
					th.Background = baseBg.Mix(s.RGB(14, 18, 30), 0.55).Alpha(0.98)
					th.Surface = s.RGBA(255, 255, 255, 0.11)
					th.SurfaceHover = s.RGBA(255, 255, 255, 0.19)
					th.SurfacePressed = s.RGBA(255, 255, 255, 0.27)
					th.Border = s.RGBA(255, 255, 255, 0.22)
					th.BorderStrong = s.RGBA(255, 255, 255, 0.40)
					th.Text = s.RGB(248, 250, 252)
					th.TextMuted = s.RGBA(214, 226, 242, 0.86)
					th.Inverse = s.RGB(248, 250, 252)
					th.InverseText = s.RGB(12, 16, 26)
					th.Scrollbar = s.RGBA(255, 255, 255, 0.36)
				} else {
					th.Background = s.RGBA(248, 250, 254, 0.98)
					th.Surface = s.RGBA(255, 255, 255, 0.62)
					th.SurfaceHover = s.RGBA(255, 255, 255, 0.80)
					th.SurfacePressed = s.RGBA(255, 255, 255, 0.90)
					th.Border = s.RGBA(15, 23, 42, 0.16)
					th.BorderStrong = s.RGBA(15, 23, 42, 0.28)
					th.Text = s.RGB(15, 23, 42)
					th.TextMuted = s.RGBA(51, 65, 85, 0.88)
					th.Inverse = s.RGB(15, 23, 42)
					th.InverseText = s.RGB(248, 250, 252)
					th.Scrollbar = s.RGBA(15, 23, 42, 0.32)
				}
			} else if glassActive {
				// Standard Frosted Glass: opaque popup menus, clean translucent cards & controls.
				th.Background = baseBg.Alpha(0.98)
				surfAlpha := min(0.82, max(0.38, effAlpha*0.74))
				th.Surface = baseSurf.Alpha(surfAlpha)
				th.SurfaceHover = baseHover.Alpha(min(0.90, surfAlpha+0.14))
				th.SurfacePressed = basePress.Alpha(min(0.94, surfAlpha+0.22))
				if isDark {
					th.Border = s.RGBA(255, 255, 255, 0.15)
					th.BorderStrong = s.RGBA(255, 255, 255, 0.26)
				} else {
					th.Border = s.RGBA(15, 23, 42, 0.15)
					th.BorderStrong = s.RGBA(15, 23, 42, 0.26)
				}
			} else {
				th.Background = baseBg.Alpha(0.98)
				surfAlpha := min(0.92, max(0.45, effAlpha*0.84))
				th.Surface = baseSurf.Alpha(surfAlpha)
				th.SurfaceHover = baseHover.Alpha(min(0.96, surfAlpha+0.10))
				th.SurfacePressed = basePress.Alpha(min(0.98, surfAlpha+0.14))
			}
		} else {
			th.Background = baseBg.Alpha(1.0)
		}

		c.SetTheme(th)
	})
}

// RootFrameStyle returns the reactive outer container style for a window's root layout box,
// painting the per-window translucent backdrop (10%-100%) independently of `s.Palette.Background`
// so dropdown popups stay 100% opaque while the window background lets OS blur shine through.
func RootFrameStyle(isFramelessPanel bool, isChildWindow ...bool) s.Attr {
	child := len(isChildWindow) > 0 && isChildWindow[0]
	return s.Dynamic(func() s.Attr {
		mode := ThemeModeSignal.Get()
		scheme := ThemeSchemeSignal.Get()
		sysDark := SystemDarkSignal.Get()
		opacity := float32(OpacitySignal.Get())
		useChild := BlurChildWindowsSignal.Get()
		blurOn := GaussianBlurSignal.Get()
		blurStyle := BlurStyleSignal.Get()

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

		if blurOn && blurStyle == "liquid-glass" && (!child || useChild) {
			// Optical Liquid Glass root backdrop: crystal-clear multi-stop diagonal glass sheen
			// paired with a directional 135-degree Fresnel specular border on frameless panels.
			if isDark {
				aMid := max(0.12, min(0.76, effAlpha*0.64))
				aTop := min(0.84, aMid+0.10)
				aBot := min(0.80, aMid+0.05)
				tintTop := baseBg.Mix(s.RGB(38, 56, 92), 0.36).Alpha(aTop)
				tintMid := baseBg.Mix(s.RGB(12, 16, 28), 0.55).Alpha(aMid)
				tintBot := baseBg.Mix(s.RGB(28, 36, 64), 0.40).Alpha(aBot)
				attrs = append(attrs, ui.GradientFill(ui.LinearGradient{
					Angle: 135,
					Oklab: true,
					Stops: []ui.GradientStop{
						{Color: tintTop, At: 0},
						{Color: tintMid, At: 0.52},
						{Color: tintBot, At: 1},
					},
				}))
				if isFramelessPanel {
					attrs = append(attrs,
						s.BorderWidth(1),
						ui.BorderGradient(ui.LinearGradient{
							Angle: 135,
							Stops: []ui.GradientStop{
								{Color: s.RGBA(255, 255, 255, 0.72), At: 0},
								{Color: s.RGBA(186, 230, 253, 0.28), At: 0.35},
								{Color: s.RGBA(255, 255, 255, 0.14), At: 0.62},
								{Color: s.RGBA(216, 180, 254, 0.50), At: 1},
							},
						}),
					)
				}
			} else {
				aMid := max(0.18, min(0.82, effAlpha*0.72))
				aTop := min(0.90, aMid+0.12)
				aBot := min(0.86, aMid+0.06)
				attrs = append(attrs, ui.GradientFill(ui.LinearGradient{
					Angle: 135,
					Oklab: true,
					Stops: []ui.GradientStop{
						{Color: s.RGBA(255, 255, 255, aTop), At: 0},
						{Color: s.RGBA(236, 243, 252, aMid), At: 0.54},
						{Color: s.RGBA(246, 250, 255, aBot), At: 1},
					},
				}))
				if isFramelessPanel {
					attrs = append(attrs,
						s.BorderWidth(1),
						ui.BorderGradient(ui.LinearGradient{
							Angle: 135,
							Stops: []ui.GradientStop{
								{Color: s.RGBA(255, 255, 255, 0.96), At: 0},
								{Color: s.RGBA(15, 23, 42, 0.16), At: 0.50},
								{Color: s.RGBA(56, 189, 248, 0.42), At: 1},
							},
						}),
					)
				}
			}
			return s.Of(attrs...)
		}

		// Standard Frosted Glass or plain translucent window backdrop.
		bgAlpha := effAlpha
		if blurOn && (!child || useChild) {
			bgAlpha = max(0.14, min(0.96, effAlpha*0.85))
		}
		attrs = append(attrs, s.Background(baseBg.Alpha(bgAlpha)))
		if isFramelessPanel {
			attrs = append(attrs, s.BorderWidth(1), s.BorderColor(s.Palette.BorderStrong))
		}
		return s.Of(attrs...)
	})
}

// DrawLiquidGlassBezel paints a curved-bezel inner lens cushion and subtle prismatic dispersion
// hairlines on Liquid Glass surfaces while keeping the central content region razor-sharp.
func DrawLiquidGlassBezel(p *ui.Painter, box ui.Rect, isChildWindow bool) {
	if box.W <= 4 || box.H <= 4 || !IsLiquidGlassActive(isChildWindow) {
		return
	}
	if p.Theme().Dark {
		// Top-left curved lens inner specular cushion + bottom-right internal reflection glow.
		p.InsetShadow(box, 0, 0, 1.5, 16, 0, s.RGBA(255, 255, 255, 0.20))
		p.InsetShadow(box, 0, 0, -1.0, 12, 0, s.RGBA(125, 211, 252, 0.11))
		// Delicate 1px chromatic dispersion inner rim (cyan-ice top, rose-violet bottom).
		p.Line(box.X+1, box.Y+1.5, box.X+box.W-1, box.Y+1.5, 1, s.RGBA(186, 230, 253, 0.26))
		p.Line(box.X+1.5, box.Y+1, box.X+1.5, box.Y+box.H-1, 1, s.RGBA(255, 255, 255, 0.16))
		p.Line(box.X+1, box.Y+box.H-1.5, box.X+box.W-1, box.Y+box.H-1.5, 1, s.RGBA(216, 180, 254, 0.16))
	} else {
		p.InsetShadow(box, 0, 0, 1.5, 18, 0, s.RGBA(255, 255, 255, 0.85))
		p.InsetShadow(box, 0, 0, -1.0, 12, 0, s.RGBA(56, 189, 248, 0.14))
		p.Line(box.X+1, box.Y+1.5, box.X+box.W-1, box.Y+1.5, 1, s.RGBA(255, 255, 255, 0.92))
		p.Line(box.X+1, box.Y+box.H-1.5, box.X+box.W-1, box.Y+box.H-1.5, 1, s.RGBA(244, 114, 182, 0.16))
	}
}

// SidebarRailStyle returns the reactive navigation sidebar style for Settings, adding
// curved-bezel specular separation in Apple Liquid Glass mode.
func SidebarRailStyle() s.Attr {
	return s.Dynamic(func() s.Attr {
		liquid := IsLiquidGlassActive(true)
		dark := IsThemeDark()
		base := []s.Attr{
			s.Width(218),
			s.Height(s.Fill),
			s.Padding(14, 10),
			s.Gap(4),
			s.Radius(0),
			s.BorderWidth(0, 1, 0, 0),
			s.NoShrink(true),
		}
		if !liquid {
			return s.Of(append(base,
				s.Background(s.Palette.Surface),
				s.BorderColor(s.Palette.Border),
			)...)
		}
		if dark {
			return s.Of(append(base,
				ui.GradientFill(ui.LinearGradient{
					Angle: 165,
					Stops: []ui.GradientStop{
						{Color: s.RGBA(255, 255, 255, 0.11), At: 0},
						{Color: s.RGBA(255, 255, 255, 0.04), At: 0.6},
						{Color: s.RGBA(125, 211, 252, 0.07), At: 1},
					},
				}),
				s.BorderColor(s.RGBA(255, 255, 255, 0.24)),
			)...)
		}
		return s.Of(append(base,
			ui.GradientFill(ui.LinearGradient{
				Angle: 165,
				Stops: []ui.GradientStop{
					{Color: s.RGBA(255, 255, 255, 0.66), At: 0},
					{Color: s.RGBA(255, 255, 255, 0.36), At: 1},
				},
			}),
			s.BorderColor(s.RGBA(15, 23, 42, 0.14)),
		)...)
	})
}

// SelectedRowStyle returns an adaptive selected-row style for the Main Floating Panel and Super Panel:
// in Liquid Glass mode, renders a luminous refractive accent-tinted glass capsule with a bright
// Fresnel rim and high-contrast typography; in Frosted/Opaque modes, renders a crisp high-contrast accent bar.
func SelectedRowStyle(base s.Attr) s.Attr {
	effScheme := ResolveEffectiveScheme(ThemeModeSignal.Get(), ThemeSchemeSignal.Get(), SystemDarkSignal.Get())
	th, pal := theme.DeriveUIThemeByName(effScheme)
	isDark := pal == nil || pal.IsDark()
	acc := th.Accent.SRGB()

	if !IsLiquidGlassActive(false) {
		fg := ContrastTextFor(acc)
		return s.Of(
			base,
			s.Background(acc.Alpha(0.94)),
			s.TextColor(fg),
		)
	}

	if isDark {
		return s.Of(
			base,
			s.BorderWidth(1),
			ui.GradientFill(ui.LinearGradient{
				Angle: 135,
				Oklab: true,
				Stops: []ui.GradientStop{
					{Color: acc.Mix(s.RGB(255, 255, 255), 0.22).Alpha(0.46), At: 0},
					{Color: acc.Mix(s.RGB(15, 23, 42), 0.28).Alpha(0.36), At: 0.55},
					{Color: acc.Alpha(0.44), At: 1},
				},
			}),
			ui.BorderGradient(ui.LinearGradient{
				Angle: 135,
				Stops: []ui.GradientStop{
					{Color: s.RGBA(255, 255, 255, 0.80), At: 0},
					{Color: acc.Mix(s.RGB(255, 255, 255), 0.35).Alpha(0.38), At: 0.5},
					{Color: s.RGBA(186, 230, 253, 0.62), At: 1},
				},
			}),
			s.Shadow(s.BoxShadow{Inset: true, Y: 1, Blur: 10, Color: s.RGBA(255, 255, 255, 0.22)}),
			s.TextColor(s.RGB(255, 255, 255)),
		)
	}

	return s.Of(
		base,
		s.BorderWidth(1),
		ui.GradientFill(ui.LinearGradient{
			Angle: 135,
			Oklab: true,
			Stops: []ui.GradientStop{
				{Color: s.RGBA(255, 255, 255, 0.82).Mix(acc, 0.22), At: 0},
				{Color: s.RGBA(255, 255, 255, 0.64).Mix(acc, 0.16), At: 0.55},
				{Color: s.RGBA(255, 255, 255, 0.76).Mix(acc, 0.24), At: 1},
			},
		}),
		ui.BorderGradient(ui.LinearGradient{
			Angle: 135,
			Stops: []ui.GradientStop{
				{Color: s.RGBA(255, 255, 255, 0.98), At: 0},
				{Color: acc.Alpha(0.45), At: 0.55},
				{Color: acc.Alpha(0.65), At: 1},
			},
		}),
		s.Shadow(
			s.BoxShadow{Y: 3, Blur: 10, Color: s.RGBA(15, 23, 42, 0.08)},
			s.BoxShadow{Inset: true, Y: 1, Blur: 10, Color: s.RGBA(255, 255, 255, 0.85)},
		),
		s.TextColor(s.RGB(15, 23, 42)),
	)
}

// HeaderBlurMaterial returns an in-app GPU backdrop blur material when GaussianBlurSignal is enabled.
func HeaderBlurMaterial() ui.Material {
	if !GaussianBlurSignal.Get() {
		return nil
	}
	if BlurStyleSignal.Get() == "liquid-glass" {
		return glass.Blur{Radius: 14}
	}
	return glass.Blur{Radius: 10}
}

// RenderLiquidGlassPreview renders an interactive optical refraction showcase inside Settings -> Appearance
// using MyGo's native `plugins/glass.Glass` Snell's-law curved-bezel lens shader (`n = 1.5`) when
// Apple Liquid Glass is selected, versus uniform `glass.Blur` in Frosted Glass mode.
func RenderLiquidGlassPreview(isZH func() bool) {
	ui.Box().Style(
		s.Width(s.Fill),
		s.Height(94),
		s.Radius(0),
		s.Overflow(s.Clip),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
	).Draw(func(p *ui.Painter, box ui.Rect) {
		p.Clip(box, 0, func() {
			dark := p.Theme().Dark
			stageBg := s.RGB(234, 239, 247)
			gridCol := s.RGBA(15, 23, 42, 0.06)
			if dark {
				stageBg = s.RGB(15, 20, 34)
				gridCol = s.RGBA(255, 255, 255, 0.06)
			}
			p.Fill(box, stageBg, 0)
			// Subtle optical grid lines so curved-bezel lens bending is clearly visible.
			for x := box.X + 24; x < box.X+box.W; x += 24 {
				p.Line(x, box.Y, x, box.Y+box.H, 1, gridCol)
			}
			for y := box.Y + 24; y < box.Y+box.H; y += 24 {
				p.Line(box.X, y, box.X+box.W, y, 1, gridCol)
			}
			// Slanted diagonal prism color ribbons rising from bottom-left to top-right (matching image_26b99e.jpg)
			// so Snell's-law curved-bezel lens refraction bends the diagonal bands visibly across all four edges!
			var rib1 ui.Path
			rib1.MoveTo(box.X-12, box.Y+box.H*0.70)
			rib1.LineTo(box.X+box.W+12, box.Y+box.H*0.06)
			rib1.LineTo(box.X+box.W+12, box.Y+box.H*0.23)
			rib1.LineTo(box.X-12, box.Y+box.H*0.87)
			rib1.Close()
			p.FillPathGradient(&rib1, ui.LinearGradient{
				Angle: 78,
				Oklab: true,
				Stops: []ui.GradientStop{
					{Color: s.Hex("#0284C7"), At: 0},
					{Color: s.Hex("#6366F1"), At: 0.34},
					{Color: s.Hex("#EC4899"), At: 0.68},
					{Color: s.Hex("#F59E0B"), At: 1},
				},
			})

			var rib2 ui.Path
			rib2.MoveTo(box.X-12, box.Y+box.H*0.98)
			rib2.LineTo(box.X+box.W+12, box.Y+box.H*0.34)
			rib2.LineTo(box.X+box.W+12, box.Y+box.H*0.62)
			rib2.LineTo(box.X-12, box.Y+box.H*1.26)
			rib2.Close()
			p.FillPathGradient(&rib2, ui.LinearGradient{
				Angle: 78,
				Oklab: true,
				Stops: []ui.GradientStop{
					{Color: s.Hex("#0EA5E9"), At: 0},
					{Color: s.Hex("#7C3AED"), At: 0.36},
					{Color: s.Hex("#F43F5E"), At: 0.70},
					{Color: s.Hex("#FBBF24"), At: 1},
				},
			})
		})
	}).Children(func() {
		// Background watermark text refracted by the glass bezel on the left edge.
		ui.Box().Style(
			s.Position(s.Absolute),
			s.Left(14),
			s.Top(8),
		).Children(func() {
			ui.Text("Clarity").Style(
				s.FontSize(30),
				s.FontWeight(s.Bold),
				s.Opacity(0.24),
				s.SingleLine(true),
			)
		})

		// Floating optical glass lens slab positioned over the diagonal ribbons & watermark.
		ui.Column().
			Role(ui.RoleButton).
			Focusable().
			OnClick(func() {}).
			Style(s.Dynamic(func() s.Attr {
				liquid := BlurStyleSignal.Get() == "liquid-glass"
				dark := IsThemeDark()
				base := []s.Attr{
					s.Position(s.Absolute),
					s.Left(88),
					s.Right(88),
					s.Top(12),
					s.Bottom(12),
					s.Padding(10, 16),
					s.Justify(s.SpaceBetween),
					s.Radius(0),
					s.BorderWidth(1),
					s.Cursor(s.CursorPointer),
				}
				if liquid {
					if dark {
						base = append(base, ui.BorderGradient(ui.LinearGradient{
							Angle: 135,
							Stops: []ui.GradientStop{
								{Color: s.RGBA(255, 255, 255, 0.86), At: 0},
								{Color: s.RGBA(255, 255, 255, 0.22), At: 0.5},
								{Color: s.RGBA(186, 230, 253, 0.70), At: 1},
							},
						}))
					} else {
						base = append(base, ui.BorderGradient(ui.LinearGradient{
							Angle: 135,
							Stops: []ui.GradientStop{
								{Color: s.RGBA(255, 255, 255, 0.98), At: 0},
								{Color: s.RGBA(15, 23, 42, 0.16), At: 0.52},
								{Color: s.RGBA(255, 255, 255, 0.92), At: 1},
							},
						}))
					}
				} else {
					base = append(base, s.BorderColor(s.Palette.BorderStrong))
				}
				return s.Of(base...)
			})).
			MaterialFunc(func() ui.Material {
				if BlurStyleSignal.Get() == "liquid-glass" {
					// Real GPU/CPU Snell's-law (n = 1.5) 36px curved-bezel optical refraction + interactive hover rim!
					return glass.Glass{
						Style:       glass.Regular,
						Clarity:     0.45,
						Interactive: true,
					}
				}
				// Standard Frosted Glass: uniform Gaussian diffusion without edge lens bending.
				if dark := IsThemeDark(); dark {
					return glass.Blur{Radius: 12}
				}
				return glass.Blur{Radius: 12}
			}).
			Draw(func(p *ui.Painter, box ui.Rect) {
				if BlurStyleSignal.Get() != "liquid-glass" {
					// Subtle frosted tint overlay in standard frosted mode so foreground text reads cleanly.
					if p.Theme().Dark {
						p.Fill(box, s.RGBA(18, 22, 34, 0.52), 0)
					} else {
						p.Fill(box, s.RGBA(255, 255, 255, 0.62), 0)
					}
				}
			}).
			Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
					ui.Text(func() string {
						liquid := BlurStyleSignal.Get() == "liquid-glass"
						if isZH != nil && isZH() {
							if liquid {
								return "LIQUID / 01 · 光学折射玻璃 (n = 1.5 曲面透镜)"
							}
							return "FROSTED / 01 · 标准高斯毛玻璃 (无边缘折射)"
						}
						if liquid {
							return "LIQUID / 01 · Optical Refractive Glass (n = 1.5 Bezel)"
						}
						return "FROSTED / 01 · Uniform Frosted Blur (No Refraction)"
					}).Style(s.Font("monospace"), s.FontSize(10.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.SingleLine(true))
				})
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
					ui.Text(func() string {
						liquid := BlurStyleSignal.Get() == "liquid-glass"
						if isZH != nil && isZH() {
							if liquid {
								return "背景色带经斯涅尔曲面边缘折射，前景文字自适应高对比清晰"
							}
							return "均匀高斯柔化背景色带，前景文字保持高对比清晰"
						}
						if liquid {
							return "Snell curved-bezel edge refraction with adaptive high-contrast text"
						}
						return "Uniform Gaussian diffusion with crisp high-contrast foreground text"
					}).Style(s.FontSize(12.5), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text), s.SingleLine(true))
				})
			})
	})
}

// --- Zero-Radius Glass-Aware Wrappers over Upstream `github.com/scriptk1d/nothing/components` ---

// Card renders a zero-radius surface container that transforms into an optical 3D curved-bezel
// Liquid Glass plate (directional Fresnel specular rim + inner lens cushion + chromatic dispersion)
// when Apple Liquid Glass mode is active.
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
					s.BorderWidth(1),
					s.Overflow(s.Clip),
				}
				if !liquid {
					base = append(base,
						s.Background(s.Palette.Surface),
						s.BorderColor(s.Palette.Border),
					)
					return s.Of(base...)
				}
				if dark {
					base = append(base,
						ui.GradientFill(ui.LinearGradient{
							Angle: 135,
							Stops: []ui.GradientStop{
								{Color: s.RGBA(255, 255, 255, 0.12), At: 0},
								{Color: s.RGBA(255, 255, 255, 0.05), At: 0.50},
								{Color: s.RGBA(186, 230, 253, 0.08), At: 1},
							},
						}),
						ui.BorderGradient(ui.LinearGradient{
							Angle: 135,
							Stops: []ui.GradientStop{
								{Color: s.RGBA(255, 255, 255, 0.64), At: 0},
								{Color: s.RGBA(255, 255, 255, 0.14), At: 0.48},
								{Color: s.RGBA(186, 230, 253, 0.44), At: 1},
							},
						}),
						s.Shadow(s.BoxShadow{Y: 6, Blur: 20, Color: s.RGBA(0, 0, 0, 0.24)}),
					)
				} else {
					base = append(base,
						ui.GradientFill(ui.LinearGradient{
							Angle: 135,
							Stops: []ui.GradientStop{
								{Color: s.RGBA(255, 255, 255, 0.72), At: 0},
								{Color: s.RGBA(255, 255, 255, 0.42), At: 0.52},
								{Color: s.RGBA(255, 255, 255, 0.60), At: 1},
							},
						}),
						ui.BorderGradient(ui.LinearGradient{
							Angle: 135,
							Stops: []ui.GradientStop{
								{Color: s.RGBA(255, 255, 255, 0.96), At: 0},
								{Color: s.RGBA(15, 23, 42, 0.15), At: 0.50},
								{Color: s.RGBA(56, 189, 248, 0.44), At: 1},
							},
						}),
						s.Shadow(s.BoxShadow{Y: 6, Blur: 18, Color: s.RGBA(15, 23, 42, 0.08)}),
					)
				}
				return s.Of(base...)
			}),
			s.Of(extraStyle...),
		).
		Draw(func(p *ui.Painter, box ui.Rect) {
			DrawLiquidGlassBezel(p, box, true)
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

// ChipButton renders a sharp 0px-radius selectable chip using translucent `s.Palette.Surface`
// (instead of opaque `s.Palette.Background`) so chips blend naturally onto frosted & Liquid Glass cards.
func ChipButton(text, tip string, active bool, onClick func()) ui.Element {
	fg := s.Palette.Text
	bg := s.Palette.Surface
	border := s.Palette.Border
	weight := s.Regular
	if active {
		fg = s.Palette.Accent
		bg = s.Palette.SurfaceHover
		border = s.Palette.Accent
		weight = s.Semibold
	}
	btn := ui.ButtonBase().
		Label(text).
		Tooltip(tip).
		Style(
			s.Height(24),
			s.Padding(0, 9),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Radius(0),
			s.Background(bg),
			s.BorderWidth(1),
			s.BorderColor(border),
			s.Hover(s.Background(s.Palette.SurfaceHover), s.BorderColor(s.Palette.Accent)),
			s.Cursor(s.CursorPointer),
			s.Shrink(0),
		)
	if onClick != nil {
		btn = btn.OnClick(onClick)
	}
	return btn.Children(func() {
		ui.Text(text).Style(
			s.FontSize(11),
			s.FontWeight(weight),
			s.TextColor(fg),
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
