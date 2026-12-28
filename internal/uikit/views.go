package uikit

import (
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
		s.Background(s.Palette.Background),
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

// ApplyRootSurface binds the upstream `nothing` OKLab theme engine and UI zoom controller to c,
// forces 0px sharp square corners everywhere, clears the GPU root framebuffer to s.Transparent,
// and applies live per-window translucency (20% - 100%) to semantic Background and Surface tokens.
func ApplyRootSurface(c *ui.Context, isFramelessPanel bool, isChildWindow bool) {
	vibrant := c.Vibrancy()

	// Always clear the underlying GPU/Vulkan swapchain target to 0-alpha transparent so
	// translucent theme Background/Surface tokens composite cleanly over the OS desktop blur!
	c.Root().Style(s.Of(s.Radius(0), s.Background(s.Transparent)))

	// Apply zoom strictly via each window's own reactive Effect (never ZoomCtrl.AttachContext,
	// which stores a single ctx pointer and would mutate/corrupt other or closed windows).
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
		_ = GaussianBlurSignal.Get()

		effScheme := ResolveEffectiveScheme(mode, scheme, sysDark)
		th, pal := theme.DeriveUIThemeByName(effScheme)
		if pal != nil && ThemeMgr.Name.Peek() != pal.Name {
			ThemeMgr.Name.Set(pal.Name)
			ThemeMgr.Palette.Set(pal)
		}

		// Enforce strict 0px sharp corners across every widget, popup, dropdown, and input.
		th.Radius = 0

		effAlpha := opacity
		if isChildWindow && !useChild {
			effAlpha = 1.0
		} else if hasNativeMat && effAlpha < 0.99 {
			effAlpha = max(0.10, effAlpha*0.72)
		}

		if effAlpha < 0.999 {
			th.Background = th.Background.SRGB().Alpha(effAlpha)
			th.Surface = th.Surface.SRGB().Alpha(min(1.0, max(0.14, effAlpha*0.92)))
		}
		c.SetTheme(th)
	})
}

// RootFrameStyle returns the outer container style for a window's root layout box,
// painting the translucent semantic s.Palette.Background and a crisp 1px outer frame border.
func RootFrameStyle(isFramelessPanel bool) s.Attr {
	base := s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Radius(0),
		s.Background(s.Palette.Background),
	)
	if isFramelessPanel {
		return s.Of(base, s.BorderWidth(1), s.BorderColor(s.Palette.BorderStrong))
	}
	return base
}

// HeaderBlurMaterial returns an in-app GPU Gaussian blur material when GaussianBlurSignal is enabled.
func HeaderBlurMaterial() ui.Material {
	if !GaussianBlurSignal.Get() {
		return nil
	}
	return glass.Blur{Radius: 10}
}

// --- Zero-Radius Wrappers over Upstream `github.com/scriptk1d/nothing/components` ---

// Card renders an upstream `nothing/components.Card` enforced with 0px square corners.
func Card(children func(), extraStyle ...s.Attr) ui.Element {
	attrs := append([]s.Attr{s.Radius(0)}, extraStyle...)
	return components.Card(children, attrs...)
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

// ChipButton renders an upstream `nothing/components.ChipButton` with 0px square corners.
func ChipButton(text, tip string, active bool, onClick func()) ui.Element {
	return components.ChipButton(text, tip, active, onClick).Style(s.Radius(0))
}

// StatusBadge renders an upstream `nothing/components.StatusBadge` with 0px square corners.
func StatusBadge(label string, tone components.BadgeTone) ui.Element {
	return components.StatusBadge(label, tone).Style(s.Radius(0))
}

// InfoHelpPopover renders an upstream `nothing/components.InfoHelpPopover` with 0px square corners
// and a distinct `<title> Help` accessible label so it never shadows adjacent form controls.
func InfoHelpPopover(title string, helpFn func() string) ui.Element {
	lbl := strings.TrimSpace(title)
	if lbl == "" {
		lbl = "Help"
	} else if !strings.HasSuffix(lbl, " Help") {
		lbl += " Help"
	}
	return components.InfoHelpPopover(lbl, helpFn).Style(s.Radius(0))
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
// `ui.SwitchBase(sig)`. Unlike chaining `.OnClick` onto `ui.Switch` (which overwrites SwitchBase's
// internal toggle handler!), ToggleSwitch preserves native click + Space/Enter toggling and fires
// onChange reliably via `ui.Watch`.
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
			trackBg := s.Palette.Background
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
					knobCol = s.Palette.AccentText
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
		s.Background(s.Palette.Background),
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
