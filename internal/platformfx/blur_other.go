//go:build !(linux && !android && (amd64 || arm64))

package platformfx

import "github.com/egoist/mygo"

// PrepareLinuxRuntime is a no-op on macOS and Windows.
func PrepareLinuxRuntime() {}

// ApplyWindowBlur enables or disables native OS Gaussian blur / Acrylic / HUD material on macOS and Windows.
func ApplyWindowBlur(win *mygo.Window, enabled bool) {
	if win == nil || win.IsDestroyed() {
		return
	}
	if enabled {
		// VibrancyAcrylic blurs what is behind the window on Windows 11 22H2+ and maps to HUD blur on macOS.
		win.SetVibrancy(mygo.VibrancyAcrylic)
	} else {
		win.SetVibrancy(mygo.VibrancyNone)
	}
}

// AttachBlurLifecycle binds show lifecycle hooks so window blur stays synchronized.
func AttachBlurLifecycle(win *mygo.Window, isEnabled func() bool) {
	if win == nil {
		return
	}
	win.OnShow(func() {
		ApplyWindowBlur(win, isEnabled())
	})
}
