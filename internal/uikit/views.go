package uikit

import (
	"runtime"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Shared layout and visual design tokens for built-in tools and launcher chrome.
var (
	PageFill = s.Of(s.Width(s.Fill), s.Height(s.Fill))

	ToolbarRow = s.Of(
		s.Direction(s.Horizontal),
		s.Padding(8, 14),
		s.Gap(8),
		s.Align(s.Center),
		s.Width(s.Fill),
	)

	CardBox = s.Of(
		s.Padding(12, 14),
		s.Radius(10),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Background(s.Palette.Surface.Alpha(0.65)),
		s.Gap(4),
		s.Width(s.Fill),
	)

	CardRow = s.Of(
		s.Direction(s.Horizontal),
		s.Padding(9, 12),
		s.Radius(8),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Background(s.Palette.Surface.Alpha(0.55)),
		s.Align(s.Center),
		s.Gap(10),
		s.Width(s.Fill),
	)

	ChipAccent = s.Of(
		s.Direction(s.Horizontal),
		s.Padding(4, 10),
		s.Radius(999),
		s.Gap(6),
		s.Align(s.Center),
		s.Background(s.Palette.Accent.Alpha(0.16)),
		s.TextColor(s.Palette.Accent),
		s.NoShrink(true),
	)

	ChipPayload = s.Of(
		s.Direction(s.Horizontal),
		s.Padding(3, 9),
		s.Radius(999),
		s.Gap(6),
		s.Align(s.Center),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Background(s.Palette.Surface),
		s.FontSize(12),
		s.NoShrink(true),
	)

	BadgePill = s.Of(
		s.Padding(2, 7),
		s.Radius(6),
		s.FontSize(11),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.TextColor(s.Palette.TextMuted),
		s.NoShrink(true),
	)

	SectionHeading = s.Of(
		s.FontSize(12),
		s.FontWeight(s.Bold),
		s.TextColor(s.Palette.TextMuted),
	)

	MonoValue = s.Of(
		s.FontSize(13),
		s.SingleLine(true),
		s.Grow(1),
	)
)

// KVItem represents a labeled value card with one-click copy functionality.
type KVItem struct {
	Label string
	Value string
}

// RenderKVCard renders a clean horizontal key-value row with a Copy button.
func RenderKVCard(label, value string, onCopy func(string)) {
	ui.Row().Style(CardRow).Children(func() {
		ui.Text(label).Style(s.Width(130), s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		ui.Text(value).Style(MonoValue)
		ui.Button("Copy").Label("Copy " + label).Disabled(value == "").OnClick(func() {
			if onCopy != nil && value != "" {
				onCopy(value)
			}
		})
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
