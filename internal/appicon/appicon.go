package appicon

import (
	_ "embed"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

//go:embed icon_256.png
var embeddedPNG256 []byte

//go:embed icon_64.png
var embeddedPNG64 []byte

//go:embed icon_32.png
var embeddedPNG32 []byte

//go:embed icon.svg
var embeddedSVG []byte

var (
	bmpOnce sync.Once
	bmp64   *ui.Bitmap
)

// PNG256 returns a copy of the embedded 256x256 RGBA PNG application icon.
func PNG256() []byte {
	out := make([]byte, len(embeddedPNG256))
	copy(out, embeddedPNG256)
	return out
}

// PNG64 returns a copy of the embedded 64x64 RGBA PNG application icon.
func PNG64() []byte {
	out := make([]byte, len(embeddedPNG64))
	copy(out, embeddedPNG64)
	return out
}

// PNG32 returns a copy of the embedded 32x32 RGBA PNG application icon for system tray use.
func PNG32() []byte {
	out := make([]byte, len(embeddedPNG32))
	copy(out, embeddedPNG32)
	return out
}

// SVG returns a copy of the embedded vector SVG brand icon.
func SVG() []byte {
	out := make([]byte, len(embeddedSVG))
	copy(out, embeddedSVG)
	return out
}

// Bitmap64 returns a decoded UI bitmap of the 64x64 brand icon for Settings / About views.
func Bitmap64() *ui.Bitmap {
	bmpOnce.Do(func() {
		bmp64, _ = ui.DecodeBitmap(embeddedPNG64)
	})
	return bmp64
}

// BootstrapAppIcon seeds platform desktop/dock icon metadata across macOS Dock,
// Linux Wayland/GTK4 XDG hicolor + .desktop launcher entries, and X11 default window icons.
func BootstrapAppIcon() {
	bootstrapPlatformAppIcon()
	_ = mygo.App.Dock.SetIcon(embeddedPNG256)
}

// ApplyWindowIcon binds the embedded application icon to a newly created top-level mygo.Window
// across Windows (WM_SETICON), Linux X11 (_NET_WM_ICON), Linux Wayland/GTK4 (gtk_window_set_icon_name), and macOS.
func ApplyWindowIcon(win *mygo.Window) {
	if win == nil {
		return
	}
	_ = win.SetIcon(embeddedPNG256)
	applyPlatformWindowIcon(win)
}
