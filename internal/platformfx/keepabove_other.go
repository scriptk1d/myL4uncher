//go:build !(linux && !android && (amd64 || arm64))

package platformfx

// SetWaylandWindowKeepAbove is a no-op outside desktop Linux (Windows and macOS support win.SetAlwaysOnTop natively).
func SetWaylandWindowKeepAbove(_ string, _ bool) {}
