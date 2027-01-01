package uikit

import (
	"fmt"
	"image/color"
	"math"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/nothing"
	"github.com/scriptk1d/nothing/button"
	"github.com/scriptk1d/nothing/card"
	"github.com/scriptk1d/nothing/components"
	"github.com/scriptk1d/nothing/dialog"
	"github.com/scriptk1d/nothing/feedback"
	"github.com/scriptk1d/nothing/icons"
	"github.com/scriptk1d/nothing/input"
	s "github.com/scriptk1d/nothing/style"
	"github.com/scriptk1d/nothing/theme"
	"github.com/scriptk1d/nothing/ui"
)

// Global reactive theme and zoom controllers shared across all windows.
var (
	ThemeModeSignal          = ui.NewSignal("system")           // "system", "light", "dark", "scheme"
	ThemeSchemeSignal        = ui.NewSignal("Catppuccin Mocha") // nothing/theme scheme name
	SystemDarkSignal         = ui.NewSignal(true)               // tracks OS dark/light preference
	FollowSystemAccentSignal = ui.NewSignal(true)               // override theme accent with OS accent color
	SystemAccentSignal       = ui.NewSignal(color.NRGBA{})      // live OS desktop accent color

	ThemeMgr = nothing.NewThemeManager("Catppuccin Mocha")
	ZoomCtrl = nothing.NewZoomController(100)
)

// Bounded registry mapping active *ui.Context roots to their nothing/feedback.ToastManager.
type ctxToastSlot struct {
	ctx *ui.Context
	mgr *feedback.ToastManager
}

var (
	toastRegistryMu sync.RWMutex
	toastRegistry   []ctxToastSlot
)

func registerToastManager(c *ui.Context, mgr *feedback.ToastManager) {
	if c == nil || mgr == nil {
		return
	}
	toastRegistryMu.Lock()
	defer toastRegistryMu.Unlock()
	for i := range toastRegistry {
		if toastRegistry[i].ctx == c {
			toastRegistry[i].mgr = mgr
			return
		}
	}
	if len(toastRegistry) >= 32 {
		copy(toastRegistry, toastRegistry[1:])
		toastRegistry[len(toastRegistry)-1] = ctxToastSlot{ctx: c, mgr: mgr}
		return
	}
	toastRegistry = append(toastRegistry, ctxToastSlot{ctx: c, mgr: mgr})
}

// ToastManagerFor returns the nothing/feedback.ToastManager bound to c, if mounted.
func ToastManagerFor(c *ui.Context) *feedback.ToastManager {
	if c == nil {
		return nil
	}
	toastRegistryMu.RLock()
	defer toastRegistryMu.RUnlock()
	for i := len(toastRegistry) - 1; i >= 0; i-- {
		if toastRegistry[i].ctx == c {
			return toastRegistry[i].mgr
		}
	}
	return nil
}

func inferToastTone(msg string) feedback.Tone {
	low := strings.ToLower(msg)
	for _, kw := range []string{
		"fail", "error", "invalid", "unable", "denied", "conflict",
		"失败", "错误", "无效", "未通过", "拒绝", "冲突", "损坏",
	} {
		if strings.Contains(low, kw) {
			return feedback.ToneDanger
		}
	}
	return feedback.ToneAccent
}

// Notify pushes a rune-safe floating toast notification via nothing/feedback.ToastManager (UI3),
// keeping error notifications sticky and auto-dismissing normal informational toasts after 4s with hover pause.
func Notify(c *ui.Context, msg string) {
	trimmed := strings.TrimSpace(msg)
	if trimmed == "" || c == nil {
		return
	}
	safeMsg := feedback.TruncateRunes(trimmed, 220)
	if mgr := ToastManagerFor(c); mgr != nil {
		tone := inferToastTone(safeMsg)
		mgr.Push("", safeMsg, tone)
		return
	}
	c.Toast(safeMsg)
}

// NotifyError pushes a sticky ToneDanger error notification so failure details never vanish before reading (UI3).
func NotifyError(c *ui.Context, msg string) {
	trimmed := strings.TrimSpace(msg)
	if trimmed == "" || c == nil {
		return
	}
	safeMsg := feedback.TruncateRunes(trimmed, 240)
	if mgr := ToastManagerFor(c); mgr != nil {
		mgr.PushSticky(i18n.T("操作失败", "Action Failed"), safeMsg, feedback.ToneDanger, "", nil)
		return
	}
	c.Toast(safeMsg)
}

// NotifyUndo pushes a sticky actionable toast notification with an inline Undo button (UI3 & UI6).
func NotifyUndo(c *ui.Context, msg, actionLabel string, onUndo func()) {
	trimmed := strings.TrimSpace(msg)
	if trimmed == "" || c == nil {
		return
	}
	if actionLabel == "" {
		actionLabel = i18n.T("撤销", "Undo")
	}
	safeMsg := feedback.TruncateRunes(trimmed, 200)
	if mgr := ToastManagerFor(c); mgr != nil && onUndo != nil {
		mgr.PushWithAction("", safeMsg, feedback.ToneAccent, actionLabel, onUndo)
		return
	}
	c.Toast(safeMsg)
}

// Shared zero-radius (100% sharp 90-degree square corners) design tokens built on semantic palette tokens.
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
		s.MinHeight(26),
		s.Padding(3, 10),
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
		s.MinHeight(26),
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

// RelativeLuminance delegates to upstream nothing/style.RelativeLuminance (WCAG 2.1).
func RelativeLuminance(c s.Color) float64 {
	return s.RelativeLuminance(c.SRGB())
}

// ContrastTextFor selects a high-contrast dark-slate or pure-white foreground color against bg.
func ContrastTextFor(bg s.Color) s.Color {
	return s.ContrastText(bg.SRGB())
}

// ResolveEffectiveScheme chooses the theme scheme matching mode + preferredScheme + system dark state.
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

// SyncThemeManager updates the shared ThemeManager outside any reactive Effect
// so the owned-scope signal invariant (WriteInOwnedScope) is respected across multi-window updates.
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

// ApplyRootSurface configures the root UI context with custom in-window drawn menus,
// 0px sharp square corners, 100% solid opaque theme surfaces, and a top-layer ToastManager overlay (UI3).
func ApplyRootSurface(c *ui.Context, transparentCanvas bool) {
	c.SetMenuPresentation(ui.PopoverMenus)

	if transparentCanvas {
		c.Root().Style(s.Of(s.Radius(0), s.Background(s.Transparent)))
	} else {
		c.Root().Style(s.Radius(0))
	}

	toastMgr := feedback.NewToastManager(4)
	registerToastManager(c, toastMgr)
	feedback.RenderToastOverlay(toastMgr)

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
					s.Height(24),
					s.Padding(0, 8),
					s.Align(s.Center),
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
		followAccent := FollowSystemAccentSignal.Get()
		sysAccent := SystemAccentSignal.Get()

		effScheme := ResolveEffectiveScheme(mode, scheme, sysDark)
		th, pal := theme.DeriveUIThemeByName(effScheme)

		// Setting Radius = -2 clamps all built-in controls, menu panels, select popups,
		// dialogs, toasts, and markdown code blocks to an exact 0px square edge.
		th.Radius = -2
		th.Dark = pal == nil || pal.IsDark()

		if followAccent && sysAccent.A > 0 {
			th.Accent = s.RGB(sysAccent.R, sysAccent.G, sysAccent.B)
		}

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

// --- Zero-Radius Wrappers over Upstream nothing packages ---

// Card delegates directly to upstream nothing/card.Card (0px sharp under Theme.Radius <= 0).
func Card(children func(), extraStyle ...s.Attr) ui.Element {
	attrs := []s.Attr{s.Padding(14), s.Gap(10)}
	attrs = append(attrs, extraStyle...)
	return card.Card(children, attrs...)
}

// SectionHeader delegates directly to upstream nothing/card.Header.
func SectionHeader(icon *ui.SVG, title, subtitle string, trailing func()) ui.Element {
	return card.Header(icon, title, subtitle, trailing)
}

// Button renders an upstream nothing/button.Render with 0px sharp square corners,
// supporting DisabledReason, Loading, LoadingLabel, LoadingTooltip, and strict 3-tier heights (UI1 & UI4).
func Button(opts button.Options) ui.Element {
	el := button.Render(opts).Style(s.Radius(0))
	if opts.Size != button.SizeXS {
		el.Style(s.MinWidth(24), s.MinHeight(24))
	}
	return el
}

// PrimaryButton renders an upstream nothing/components.PrimaryButton (28px SizeMD) with 0px square corners.
func PrimaryButton[T ui.StringValue](label T, onClick func()) ui.Element {
	return components.PrimaryButton(label, onClick).Style(s.Radius(0), s.MinWidth(24), s.MinHeight(24))
}

// PrimaryButtonSM renders an upstream nothing/components.PrimaryButtonSM (24px SizeSM) with 0px square corners.
func PrimaryButtonSM[T ui.StringValue](label T, onClick func()) ui.Element {
	return components.PrimaryButtonSM(label, onClick).Style(s.Radius(0), s.MinWidth(24), s.MinHeight(24))
}

// SecondaryButton renders an upstream nothing/components.SecondaryButton (28px SizeMD) with 0px square corners.
func SecondaryButton[T ui.StringValue](label T, onClick func()) ui.Element {
	return components.SecondaryButton(label, onClick).Style(s.Radius(0), s.MinWidth(24), s.MinHeight(24))
}

// SecondaryButtonSM renders an upstream nothing/components.SecondaryButtonSM (24px SizeSM) with 0px square corners.
func SecondaryButtonSM[T ui.StringValue](label T, onClick func()) ui.Element {
	return components.SecondaryButtonSM(label, onClick).Style(s.Radius(0), s.MinWidth(24), s.MinHeight(24))
}

// DangerButtonSM renders an upstream nothing/components.DangerButtonSM (24px SizeSM) with 0px square corners.
func DangerButtonSM[T ui.StringValue](label T, onClick func()) ui.Element {
	return components.DangerButtonSM(label, onClick).Style(s.Radius(0), s.MinWidth(24), s.MinHeight(24))
}

// LoadingButtonSM delegates to upstream nothing/button.Loading for 24px busy toolbar buttons.
func LoadingButtonSM(label string) ui.Element {
	return button.Loading(label, button.VariantPrimary, button.SizeSM).Style(s.Radius(0))
}

// ChipButton delegates to upstream nothing/button.Render (VariantChip, SizeSM = 24px) with solid Surface background.
func ChipButton(text, tip string, active bool, onClick func()) ui.Element {
	el := button.Render(button.Options{
		Label:   text,
		Tooltip: tip,
		Variant: button.VariantChip,
		Size:    button.SizeSM,
		Active:  active,
		OnClick: onClick,
	}).Style(s.Radius(0))
	if !active {
		el.Style(s.Background(s.Palette.Surface))
	}
	return el
}

// PasswordInput wraps upstream nothing/input.Password, providing a focus-preserving inline eye toggle.
func PasswordInput(sig *ui.Signal[string], opts input.PasswordOptions) ui.Element {
	return input.Password(sig, opts)
}

// InlineAlert renders a 100% solid opaque status banner with a 3px left semantic border.
func InlineAlert(message string, isError bool) ui.Element {
	col := s.Palette.Accent
	if isError {
		col = s.Palette.Danger
	}
	return ui.Row().Style(
		s.Direction(s.Horizontal),
		s.Padding(6, 10),
		s.Width(s.Fill),
		s.Radius(0),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1, 1, 1, 3),
		s.BorderColor(col),
	).Children(func() {
		ui.Text(message).Style(s.FontSize(12), s.TextColor(col))
	})
}

// InlineAlertDismissible renders a solid opaque status banner with a 24x24 dismiss icon button (UI3 & UI4).
func InlineAlertDismissible(message string, isError bool, onDismiss func()) ui.Element {
	col := s.Palette.Accent
	if isError {
		col = s.Palette.Danger
	}
	return ui.Row().Style(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Gap(8),
		s.Padding(6, 8, 6, 10),
		s.Width(s.Fill),
		s.Radius(0),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1, 1, 1, 3),
		s.BorderColor(col),
	).Children(func() {
		ui.Text(message).Style(s.FontSize(12), s.TextColor(col), s.Grow(1))
		if onDismiss != nil {
			IconButton(icons.Close, i18n.T("关闭提示", "Dismiss"), nil, onDismiss)
		}
	})
}

// FilterSummaryBar renders a compact UI1 filter/selection awareness strip with a 1-click Clear button.
func FilterSummaryBar(shown, total, hiddenSpecial int, hiddenSpecialLabel string, onClear func()) ui.Element {
	return ui.Row().Style(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Gap(8),
		s.Padding(4, 10),
		s.Width(s.Fill),
		s.Radius(0),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
	).Children(func() {
		msg := fmt.Sprintf(i18n.T("筛选结果：显示 %d / 共 %d 项", "Filtered: showing %d of %d"), shown, total)
		if hiddenSpecial > 0 && hiddenSpecialLabel != "" {
			msg += fmt.Sprintf("  ·  %s", hiddenSpecialLabel)
		}
		ui.Text(msg).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.SingleLine(true))
		if onClear != nil {
			SecondaryButtonSM(i18n.T("清除筛选", "Clear Filter"), onClear)
		}
	})
}

// StatusBadge renders a 0px sharp-cornered semantic badge using solid s.Palette.Surface.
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

// InfoHelpPopover renders a 24x24 (UI4 >= 24px minimum hit target) 0px-radius info button
// whose popover panel uses opaque s.Palette.Background and s.Radius(0).
func InfoHelpPopover(title string, helpFn func() string) ui.Element {
	lbl := strings.TrimSpace(title)
	if lbl == "" {
		lbl = "Help"
	} else if !strings.HasSuffix(lbl, " Help") {
		lbl += " Help"
	}
	openSig := ui.NewSignal(false)
	btn := ui.ButtonBase().
		Focusable().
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
			s.Width(24),
			s.Height(24),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Radius(0),
			s.TextColor(s.Palette.TextMuted),
			s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Accent)),
			s.Cursor(s.CursorPointer),
			s.Shrink(0),
		).
		Children(func() {
			ui.Icon(icons.Info).Style(s.Width(13), s.Height(13))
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
				components.GhostIconButton(icons.Close, i18n.T("关闭 (Esc)", "Close (Esc)"), false, func() {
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

// IconButtonOpts configures a >=24x24 zero-radius icon button with UI1 DisabledReason support.
type IconButtonOpts struct {
	Icon           *ui.SVG
	Label          string
	Tooltip        string
	DisabledReason string
	Disabled       bool
	Active         func() bool
	Size           float32
	OnClick        func()
}

// IconButtonWithOpts renders a keyboard-focusable >=24x24 zero-radius icon button (UI1 & UI4).
func IconButtonWithOpts(opts IconButtonOpts) ui.Element {
	sz := opts.Size
	if sz < 24 {
		sz = 24
	}
	tip := opts.Tooltip
	if tip == "" {
		tip = opts.Label
	}
	if opts.Disabled && opts.DisabledReason != "" {
		if tip != "" && tip != opts.DisabledReason {
			tip = tip + " — " + opts.DisabledReason
		} else {
			tip = opts.DisabledReason
		}
	}
	btn := ui.ButtonBase().
		Focusable().
		Label(opts.Label).
		Tooltip(tip).
		Disabled(opts.Disabled).
		Style(s.Dynamic(func() s.Attr {
			isAct := opts.Active != nil && opts.Active()
			fg := s.Palette.TextMuted
			bg := s.Transparent
			border := s.Transparent
			if isAct {
				fg = s.Palette.Accent
				bg = s.Palette.SurfaceHover
				border = s.Palette.Accent
			}
			cursor := s.CursorPointer
			opacity := float32(1.0)
			hoverAttr := s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text))
			if opts.Disabled {
				cursor = s.CursorDefault
				opacity = 0.45
				hoverAttr = s.Of()
			}
			return s.Of(
				s.Width(sz),
				s.Height(sz),
				s.Radius(0),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Background(bg),
				s.BorderWidth(1),
				s.BorderColor(border),
				s.TextColor(fg),
				s.Opacity(opacity),
				hoverAttr,
				s.Cursor(cursor),
				s.Shrink(0),
			)
		})).
		Children(func() {
			if opts.Icon != nil {
				ui.Icon(opts.Icon).Style(s.Width(14), s.Height(14))
			}
		})
	if opts.OnClick != nil && !opts.Disabled {
		btn = btn.OnClick(opts.OnClick)
	}
	return btn
}

// IconButton renders a reactive 26x26 zero-radius icon button styled consistently with GhostIconButton.
func IconButton(icon *ui.SVG, label string, active func() bool, onClick func()) ui.Element {
	return IconButtonWithOpts(IconButtonOpts{
		Icon:    icon,
		Label:   label,
		Active:  active,
		Size:    26,
		OnClick: onClick,
	})
}

// ToggleSwitch wraps github.com/scriptk1d/nothing/input.SwitchWithOptions, inheriting automatic
// 0px sharp industrial corners when Theme.Radius <= 0, glide animation, and Space/Enter toggling.
func ToggleSwitch(sig *ui.Signal[bool], accessibleLabel string, displayLabel string, onChange func(bool)) ui.Element {
	el := input.SwitchWithOptions(sig, input.SwitchOptions{
		Label:    displayLabel,
		Tone:     input.ToneAccent,
		OnChange: onChange,
	})
	if accessibleLabel != "" {
		el.Label(accessibleLabel)
	}
	return el
}

// SearchInput renders a sharp zero-radius search/filter bar modeled on nothing/components.SearchInput
// with a 24x24 accessible clear button (UI4).
func SearchInput(querySig *ui.Signal[string], placeholder func() string, onSubmit func()) ui.Element {
	return ui.Row().Style(
		s.Grow(1),
		s.MinWidth(0),
		s.Height(28),
		s.Padding(0, 2, 0, 8),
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
			IconButtonWithOpts(IconButtonOpts{
				Icon:    icons.Close,
				Label:   i18n.T("清除筛选 (Esc)", "Clear (Esc)"),
				Size:    24,
				OnClick: func() { querySig.Set("") },
			})
		})
	})
}

// RenderKVCard renders a sharp-cornered horizontal key-value row with a DisabledReason-aware copy button (UI1).
func RenderKVCard(label, value string, copyLabel string, onCopy func(string)) {
	if copyLabel == "" {
		copyLabel = "Copy"
	}
	empty := value == ""
	ui.Row().Style(CardRow).Children(func() {
		ui.Text(label).Style(s.Width(136), s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		ui.Text(value).Style(MonoValue).Selectable()
		btn := Button(button.Options{
			Label:          copyLabel,
			Variant:        button.VariantSecondary,
			Size:           button.SizeSM,
			Disabled:       empty,
			DisabledReason: i18n.T("当前值为空，无可复制内容", "Nothing to copy when value is empty"),
			OnClick: func() {
				if onCopy != nil && value != "" {
					onCopy(value)
				}
			},
		}).Label("Copy " + label)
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

// SquareSlider renders a 0px sharp-cornered horizontal slider (>=24px height per UI4) built on ui.SliderBase.
func SquareSlider(sig *ui.Signal[float64], lo, hi float64, label string, extraStyle ...s.Attr) ui.Element {
	sl := ui.SliderBase(sig, lo, hi, ui.SliderOptions{Step: 1}).
		Label(label).
		Style(
			s.Height(24),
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

// SliderWithInput pairs SquareSlider with 24x24 -/+ stepper buttons and a synchronized numeric input
// for 1:1 pointer and keyboard/numeric direct-manipulation parity (UI4, UI5, UI6).
func SliderWithInput(sig *ui.Signal[float64], lo, hi, step float64, unit, label string, sliderWidth float32) ui.Element {
	if step <= 0 {
		step = 1
	}
	if sliderWidth <= 0 {
		sliderWidth = 156
	}
	textSig := ui.NewSignal(strconv.Itoa(int(math.Round(sig.Peek()))))
	ui.Watch(sig.Get, func(v, _ float64) {
		formatted := strconv.Itoa(int(math.Round(v)))
		if textSig.Peek() != formatted {
			textSig.Set(formatted)
		}
	})

	commitText := func() {
		raw := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(textSig.Peek()), unit))
		val, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			textSig.Set(strconv.Itoa(int(math.Round(sig.Peek()))))
			return
		}
		clamped := max(lo, min(hi, math.Round(val)))
		sig.Set(clamped)
		textSig.Set(strconv.Itoa(int(clamped)))
	}

	return ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.NoShrink(true)).Children(func() {
		SquareSlider(sig, lo, hi, label, s.Width(sliderWidth))

		ui.Dynamic(func() {
			cur := sig.Get()
			atMin := cur <= lo
			atMax := cur >= hi
			Button(button.Options{
				Label:          "-",
				Tooltip:        i18n.T("减小数值", "Decrease"),
				Variant:        button.VariantSecondary,
				Size:           button.SizeSM,
				Disabled:       atMin,
				DisabledReason: fmt.Sprintf(i18n.T("已达最小值 %.0f%s", "Minimum %.0f%s reached"), lo, unit),
				OnClick: func() {
					sig.Set(max(lo, math.Round(sig.Peek()-step)))
				},
			}).Label("Decrease " + label)

			Button(button.Options{
				Label:          "+",
				Tooltip:        i18n.T("增大数值", "Increase"),
				Variant:        button.VariantSecondary,
				Size:           button.SizeSM,
				Disabled:       atMax,
				DisabledReason: fmt.Sprintf(i18n.T("已达最大值 %.0f%s", "Maximum %.0f%s reached"), hi, unit),
				OnClick: func() {
					sig.Set(min(hi, math.Round(sig.Peek()+step)))
				},
			}).Label("Increase " + label)
		})

		inp := ui.TextInput(textSig).
			OnSubmit(commitText).
			OnTextKey(func(tk ui.TextKey) bool {
				if tk.Key == ui.KeyEscape {
					curStr := strconv.Itoa(int(math.Round(sig.Peek())))
					tk.SetText(curStr)
					textSig.Set(curStr)
					return true
				}
				return false
			})
		inp.OnFocus(func(focused bool) {
			if !focused {
				commitText()
			}
		}).Label(label+" Value").Style(s.Width(52), s.Height(24), s.Padding(2, 6), s.Radius(0), s.Font("monospace"), s.FontSize(12))

		if unit != "" {
			ui.Text(unit).Style(s.Font("monospace"), s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
		}
	})
}

// ConfirmRequest describes one dynamically requested consequence-aware confirmation modal (UI2).
type ConfirmRequest struct {
	Seq              uint64
	Title            string
	Message          string
	Impact           string
	Severity         dialog.Severity
	ConfirmLabel     string
	CancelLabel      string
	RequireTypedText string
	OnConfirm        func()
	OnCancel         func()
}

// ConfirmController coordinates a reusable nothing/dialog.Confirm overlay inside any view or tool session.
type ConfirmController struct {
	openSig *ui.Signal[bool]
	reqSig  *ui.Signal[ConfirmRequest]
	seq     uint64
}

// NewConfirmController creates a consequence-aware confirmation dialog controller.
func NewConfirmController() *ConfirmController {
	return &ConfirmController{
		openSig: ui.NewSignal(false),
		reqSig:  ui.NewSignalFunc(ConfirmRequest{}, nil),
	}
}

// IsOpen reports whether the confirmation modal is currently displayed.
func (cc *ConfirmController) IsOpen() bool {
	return cc != nil && cc.openSig != nil && cc.openSig.Peek()
}

// Ask opens the confirmation modal with explicit Severity, Impact summary, and safe-default focus on Danger.
func (cc *ConfirmController) Ask(req ConfirmRequest) {
	if cc == nil {
		if req.OnConfirm != nil {
			req.OnConfirm()
		}
		return
	}
	if cc.openSig.Peek() {
		cc.openSig.Set(false)
	}
	cc.seq++
	req.Seq = cc.seq
	if req.CancelLabel == "" {
		req.CancelLabel = i18n.T("取消", "Cancel")
	}
	if req.ConfirmLabel == "" {
		if req.Severity == dialog.SeverityDanger {
			req.ConfirmLabel = i18n.T("确认删除", "Confirm Delete")
		} else {
			req.ConfirmLabel = i18n.T("确认继续", "Confirm")
		}
	}
	cc.reqSig.Set(req)
	cc.openSig.Set(true)
}

// Mount attaches the reactive nothing/dialog.Confirm modal overlay to the current UI view tree.
func (cc *ConfirmController) Mount() {
	if cc == nil {
		return
	}
	ui.Dynamic(func() {
		req := cc.reqSig.Get()
		if req.Seq == 0 {
			return
		}
		typedPrompt := ""
		typedReason := ""
		if req.RequireTypedText != "" {
			typedPrompt = fmt.Sprintf(i18n.T("请输入 %s 以确认执行：", "Type %s to confirm:"), req.RequireTypedText)
			typedReason = fmt.Sprintf(i18n.T("请先准确输入 %s 以启用确认按钮", "Type %s above to enable confirmation"), req.RequireTypedText)
		}
		dialog.Confirm(dialog.ConfirmConfig{
			Open:                cc.openSig,
			Title:               req.Title,
			Message:             req.Message,
			Impact:              req.Impact,
			Severity:            req.Severity,
			ConfirmLabel:        req.ConfirmLabel,
			CancelLabel:         req.CancelLabel,
			TypedPromptLabel:    typedPrompt,
			TypedDisabledReason: typedReason,
			CloseTooltip:        i18n.T("关闭对话框 (Esc)", "Close (Esc)"),
			RequireTypedText:    req.RequireTypedText,
			Width:               440,
			OnConfirm:           req.OnConfirm,
			OnCancel:            req.OnCancel,
		})
	})
}
