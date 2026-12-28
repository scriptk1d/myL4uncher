//go:build !(linux && !android && (amd64 || arm64))

package platformfx

import "github.com/egoist/mygo"

// PrepareLinuxRuntime is a no-op on macOS and Windows.
func PrepareLinuxRuntime() {}

// VibrancyForStyle maps the user's blur toggle and material choice to MyGo's official Vibrancy enum.
// VibrancyGlass maps to macOS 26 NSGlassEffectView (Popover on older macOS, Acrylic on Windows 11 22H2+);
// VibrancyHUD maps to macOS HUD blur and Windows 11 Acrylic.
func VibrancyForStyle(enabled bool, style string) mygo.Vibrancy {
	if !enabled {
		return mygo.VibrancyNone
	}
	if style == "liquid-glass" {
		return mygo.VibrancyGlass
	}
	return mygo.VibrancyHUD
}

// ApplyWindowBlur applies MyGo's official OS window Vibrancy on macOS and Windows.
func ApplyWindowBlur(win *mygo.Window, enabled bool, style string) {
	if win == nil || win.IsDestroyed() {
		return
	}
	win.SetVibrancy(VibrancyForStyle(enabled, style))
}

// SetWindowBlurRegion updates OS window Vibrancy on macOS and Windows (where top-anchored SetBounds resizes the window).
func SetWindowBlurRegion(win *mygo.Window, enabled bool, style string, widthDIP, heightDIP int) {
	_ = widthDIP
	_ = heightDIP
	ApplyWindowBlur(win, enabled, style)
}

// AttachBlurLifecycle synchronizes MyGo's official window Vibrancy when the window is shown.
func AttachBlurLifecycle(win *mygo.Window, getState func() (bool, string)) {
	if win == nil {
		return
	}
	win.OnShow(func() {
		enabled, style := getState()
		ApplyWindowBlur(win, enabled, style)
	})
	if win.IsVisible() {
		enabled, style := getState()
		ApplyWindowBlur(win, enabled, style)
	}
}

// UseFixedPanelCanvas reports whether the launcher panel should keep a constant OS canvas height.
// macOS and Windows support top-left-anchored SetBounds natively without compositor recentering.
func UseFixedPanelCanvas() bool { return false }
