//go:build !(linux && !android && (amd64 || arm64 || loong64))

package platformfx

// PrepareLinuxRuntime is a no-op outside desktop Linux.
func PrepareLinuxRuntime() {}

// UseFixedPanelCanvas reports whether the launcher panel should keep a constant OS canvas height.
// macOS and Windows support top-left-anchored SetBounds natively without compositor recentering.
func UseFixedPanelCanvas() bool { return false }
