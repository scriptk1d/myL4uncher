//go:build !(linux && !android && (amd64 || arm64))

package platformfx

import (
	"runtime"

	"github.com/egoist/mygo"
)

// PrepareLinuxRuntime is a no-op on macOS and Windows.
func PrepareLinuxRuntime() {}

// ApplyWindowBlur enables or disables native OS Gaussian blur / Acrylic / Apple Liquid Glass on macOS and Windows.
func ApplyWindowBlur(win *mygo.Window, enabled bool, style string) {
	if win == nil || win.IsDestroyed() {
		return
	}
	if !enabled {
		win.SetVibrancy(mygo.VibrancyNone)
		return
	}
	if style == "liquid-glass" && runtime.GOOS == "darwin" {
		win.SetVibrancy(mygo.VibrancyGlassClear)
		return
	}
	// VibrancyAcrylic blurs what is behind the window on Windows 11 22H2+ and maps to HUD blur on macOS.
	win.SetVibrancy(mygo.VibrancyAcrylic)
}

// AttachBlurLifecycle binds show lifecycle hooks so window blur stays synchronized.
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
