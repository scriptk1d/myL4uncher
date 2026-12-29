//go:build !(linux && !android && (amd64 || arm64 || loong64))

package platformfx

// SetWaylandWindowKeepAbove is a no-op outside desktop Linux (Windows and macOS support win.SetAlwaysOnTop natively).
func SetWaylandWindowKeepAbove(_ string, _ bool) {}

// MoveWaylandWindow is a no-op outside desktop Linux (Windows and macOS support win.SetBounds natively).
func MoveWaylandWindow(_ string, _, _ int) {}

// QueryWaylandWindowPos returns false outside desktop Linux.
func QueryWaylandWindowPos(_ string) (int, int, bool) { return 0, 0, false }

// QueryWaylandCursorPos returns false outside desktop Linux.
func QueryWaylandCursorPos() (int, int, bool) { return 0, 0, false }
