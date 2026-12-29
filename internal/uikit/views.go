package uikit

import (
	"math"
	"runtime"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/scriptk1d/nothing"
	"github.com/scriptk1d/nothing/components"
	"github.com/scriptk1d/nothing/icons"
	"github.com/scriptk1d/nothing/theme"
)

// Global reactive `nothing` theme and zoom controllers shared across all windows.
var (
	ThemeModeSignal   = ui.NewSignal("system")           // "system", "light", "dark", "scheme"
	ThemeSchemeSignal = ui.NewSignal("Catppuccin Mocha") // nothing/theme scheme name
	SystemDarkSignal  = ui.NewSignal(true)               // tracks OS dark/light preference

	ThemeMgr = nothing.NewThemeManager("Catppuccin Mocha")
	ZoomCtrl = nothing.NewZoomController(100)
)

// Shared zero-radius (100% sharp 90-degree square corners) design tokens built on `nothing` semantic palette tokens.
var (
	PageFill = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Radius(0))

	SquareControl = s.Radius(0)
	SquareInput   = s.Radius(0)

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

// IsThemeDark reactively reports whether the effective palette is dark.
func IsThemeDark() bool {
	effScheme := ResolveEffectiveScheme(ThemeModeSignal.Get(), ThemeSchemeSignal.Get(), SystemDarkSignal.Get())
	pal, err := theme.Builtin(effScheme)
	return err != nil || pal == nil || pal.IsDark()
}

// StyleMenu enforces 0px sharp square corners and 100% solid opaque theme surfaces on a custom context menu.
func StyleMenu(m *ui.Menu) {
	if m == nil {
		return
	}
	m.Style(
		s.Radius(0),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.BorderStrong),
		s.Shadow(s.BoxShadow{}),
	)
	m.ItemStyle(s.Radius(0))
}

// ApplyRootSurface configures MyGo's root UI context with custom in-window drawn menus,
// 0px sharp square corners, and 100% solid opaque `nothing` OKLab theme surfaces. Only when
// transparentCanvas is true (the Wayland fixed-height panel outer canvas) is the swapchain
// root left transparent outside the opaque panel card.
func ApplyRootSurface(c *ui.Context, transparentCanvas bool) {
	// Route every right-click context menu and popup menu (including TextInput, TextArea,
	// editor.View, editor.DiffView, and custom ContextMenu elements) through MyGo's in-window
	// custom renderer rather than OS/GTK system popup menus.
	c.SetMenuPresentation(ui.PopoverMenus)

	if transparentCanvas {
		c.Root().Style(s.Of(s.Radius(0), s.Background(s.Transparent)))
	} else {
		c.Root().Style(s.Radius(0))
	}

	ui.ToastViewportBase(
		func(v ui.Element) {
			v.Style(
				s.Position(s.Absolute),
				s.Right(14),
				s.Bottom(14),
				s.Gap(6),
				s.Align(s.End),
			)
		},
		func(t ui.ToastParts) {
			borderCol := s.Palette.Accent
			if t.Type == "error" {
				borderCol = s.Palette.Danger
			}
			t.Root.Style(
				s.Direction(s.Horizontal),
				s.Align(s.Center),
				s.Gap(10),
				s.Padding(8, 12),
				s.Radius(0),
				s.MaxWidth(420),
				s.Background(s.Palette.Surface),
				s.BorderWidth(1, 1, 1, 3),
				s.BorderColor(borderCol),
			)
			ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
				ui.Text(t.Title).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
				if t.Description != "" {
					ui.Text(t.Description).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				}
			})
			if t.Action != "" {
				t.ActionButton().Style(
					s.Radius(0),
					s.Padding(3, 8),
					s.Background(s.Palette.SurfaceHover),
					s.BorderWidth(1),
					s.BorderColor(borderCol),
				).Children(func() {
					ui.Text(t.Action).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(borderCol))
				})
			}
		},
	)

	c.SetZoom(float32(ZoomCtrl.Percent.Peek()) / 100.0)
	ui.Effect(func() {
		c.SetZoom(ZoomCtrl.Factor())
	})

	ui.Effect(func() {
		mode := ThemeModeSignal.Get()
		scheme := ThemeSchemeSignal.Get()
		sysDark := SystemDarkSignal.Get()

		effScheme := ResolveEffectiveScheme(mode, scheme, sysDark)
		th, pal := theme.DeriveUIThemeByName(effScheme)

		// MyGo's themedRadius(8) on built-in menu/select panels computes max(8 + (th.Radius - 6), 0)
		// and markdown CodeBlockRadius computes th.Radius + 2; setting -2 clamps every built-in
		// control, menu panel, select popup, and markdown code block to an exact 0px square edge.
		th.Radius = -2
		th.Dark = pal == nil || pal.IsDark()

		hiText := ContrastTextFor(th.Accent)
		th.AccentText = hiText
		th.MenuHighlight = th.Accent
		th.MenuHighlightText = hiText

		th.Background = th.Background.SRGB().Alpha(1.0)
		th.Surface = th.Surface.SRGB().Alpha(1.0)
		th.SurfaceHover = th.SurfaceHover.SRGB().Alpha(1.0)
		th.SurfacePressed = th.SurfacePressed.SRGB().Alpha(1.0)
		th.Border = th.Border.SRGB().Alpha(1.0)
		th.BorderStrong = th.BorderStrong.SRGB().Alpha(1.0)

		c.SetTheme(th)
	})
}

// RootFrameStyle returns the solid opaque outer container style for a window's root layout box.
func RootFrameStyle(isFramelessPanel bool) s.Attr {
	attrs := []s.Attr{
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Radius(0),
		s.Background(s.Palette.Background),
	}
	if isFramelessPanel {
		attrs = append(attrs, s.BorderWidth(1), s.BorderColor(s.Palette.BorderStrong))
	}
	return s.Of(attrs...)
}

// SidebarRailStyle returns the solid navigation sidebar style for Settings.
func SidebarRailStyle() s.Attr {
	return s.Of(
		s.Width(218),
		s.Height(s.Fill),
		s.Padding(14, 10),
		s.Gap(4),
		s.Radius(0),
		s.BorderWidth(0, 1, 0, 0),
		s.BorderColor(s.Palette.Border),
		s.Background(s.Palette.Surface),
		s.NoShrink(true),
	)
}

// SelectedRowStyle returns the solid accent selected-row style for the Main Floating Panel and Super Panel.
func SelectedRowStyle(base s.Attr) s.Attr {
	return s.Of(
		base,
		s.Background(s.Palette.Accent),
		s.TextColor(s.Palette.AccentText),
	)
}

// --- Zero-Radius Wrappers over Upstream `github.com/scriptk1d/nothing/components` ---

// Card renders a solid zero-radius surface container.
func Card(children func(), extraStyle ...s.Attr) ui.Element {
	return ui.Column().
		Style(
			CardBox,
			s.Of(extraStyle...),
		).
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

// ChipButton renders a sharp 0px-radius selectable chip.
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
			s.TextColor(fg),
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
			s.SingleLine(true),
		)
	})
}

// StatusBadge renders a 0px sharp-cornered semantic badge using solid `s.Palette.Surface`.
func StatusBadge(label string, tone components.BadgeTone) ui.Element {
	dot := s.Palette.TextMuted
	fg := s.Palette.Text
	border := s.Palette.Border
	switch tone {
	case components.ToneAccent:
		dot = s.Palette.Accent
		fg = s.Palette.Accent
		border = s.Palette.Accent
	case components.ToneSuccess:
		dot = s.Palette.Success
		fg = s.Palette.Success
		border = s.Palette.Success
	case components.ToneWarning:
		dot = s.Palette.Warning
		fg = s.Palette.Warning
		border = s.Palette.Warning
	case components.ToneDanger:
		dot = s.Palette.Danger
		fg = s.Palette.Danger
		border = s.Palette.Danger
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
// opaque `s.Palette.Background` and `s.Radius(0)`.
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

// VDivider renders a crisp 1px full-height vertical divider line.
func VDivider() ui.Element {
	return ui.Box().Style(s.Width(1), s.Height(s.Fill), s.Background(s.Palette.Border), s.NoShrink(true))
}

// WatchChange fires fn whenever sig transitions after initial mount without firing on the first evaluation.
func WatchChange[T comparable](sig *ui.Signal[T], fn func(T)) {
	if sig == nil || fn == nil {
		return
	}
	ready := false
	ui.Watch(sig.Get, func(cur, prev T) {
		if !ready {
			ready = true
			return
		}
		if cur != prev {
			fn(cur)
		}
	})
}

// SquareSlider renders a 0px sharp-cornered horizontal slider built on ui.SliderBase.
func SquareSlider(sig *ui.Signal[float64], lo, hi float64, label string, extraStyle ...s.Attr) ui.Element {
	sl := ui.SliderBase(sig, lo, hi, ui.SliderOptions{Step: 1}).
		Label(label).
		Style(
			s.Height(22),
			s.Width(180),
			s.Radius(0),
			s.Cursor(s.CursorPointer),
			s.Of(extraStyle...),
		)
	sl.Draw(func(p *ui.Painter, r ui.Rect) {
		th := p.Theme()
		span := hi - lo
		t := 0.0
		if span > 0 {
			t = (sig.Peek() - lo) / span
		}
		if t < 0 {
			t = 0
		} else if t > 1 {
			t = 1
		}
		trackH := float32(6)
		trackY := r.Y + (r.H-trackH)/2
		trackRect := ui.Rect{X: r.X, Y: trackY, W: r.W, H: trackH}
		p.Fill(trackRect, th.Surface, 0)
		p.Border(trackRect, th.BorderStrong, 1, 0)

		thumbW := float32(10)
		thumbH := float32(16)
		usableW := r.W - thumbW
		if usableW < 0 {
			usableW = 0
		}
		thumbX := r.X + float32(t)*usableW
		fillW := thumbX + thumbW/2 - r.X
		if fillW > 0 {
			p.Fill(ui.Rect{X: r.X, Y: trackY, W: fillW, H: trackH}, th.Accent, 0)
		}
		thumbRect := ui.Rect{X: thumbX, Y: r.Y + (r.H-thumbH)/2, W: thumbW, H: thumbH}
		p.Fill(thumbRect, s.RGB(255, 255, 255), 0)
		p.Border(thumbRect, th.Accent, 1, 0)
	})
	ui.Effect(func() {
		_ = sig.Get()
		sl.Repaint()
	})
	return sl
}
