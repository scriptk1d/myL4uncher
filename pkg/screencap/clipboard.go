package screencap

import (
	"errors"
	"image"
	"net/url"
	"path/filepath"
	"strings"
)

// WriteImageToClipboard copies an image to the OS clipboard using platform-optimal formats:
//   - Windows: writes BOTH registered "PNG" (alpha) and standard CF_DIB (universal app compat) with OpenClipboard retry.
//   - Linux Wayland: uses wl-copy --type image/png with detached stdio (preventing daemon pipe hangs), with X11/fallback chain.
//   - Linux X11: tries desktop fallback and xclip -selection clipboard -t image/png with detached stdio.
//   - macOS: tries desktop fallback and AppleScript «class PNGf» NSPasteboard write.
func WriteImageToClipboard(img *image.NRGBA, pngBytes []byte, primaryFallback func([]byte) error) error {
	if len(pngBytes) == 0 && img != nil {
		var err error
		pngBytes, err = EncodePNG(img)
		if err != nil {
			return err
		}
	}
	if len(pngBytes) == 0 {
		return errors.New("empty image payload")
	}
	return writeImageToClipboardNative(img, pngBytes, primaryFallback)
}

// WriteFileToClipboard copies a saved file reference to the OS clipboard so users can paste it
// directly into file managers, chat apps, and email clients:
//   - Windows: native CF_HDROP (UTF-16LE DROPFILES struct).
//   - Linux Wayland: wl-copy --type text/uri-list (file:// URI).
//   - Linux X11: xclip -selection clipboard -t text/uri-list.
//   - macOS: desktop fallback or AppleScript POSIX file pasteboard.
func WriteFileToClipboard(filePath string, primaryFallback func(...string) error) error {
	clean := strings.TrimSpace(filePath)
	if clean == "" {
		return errors.New("empty file path")
	}
	if abs, err := filepath.Abs(clean); err == nil {
		clean = abs
	}
	return writeFileToClipboardNative(clean, primaryFallback)
}

// BuildFileURI encodes an absolute filesystem path into an RFC 8089 file:// URI.
func BuildFileURI(absPath string) string {
	slash := filepath.ToSlash(absPath)
	if !strings.HasPrefix(slash, "/") {
		slash = "/" + slash
	}
	u := url.URL{Scheme: "file", Path: slash}
	return u.String()
}

// EncodeCF_DIB encodes an NRGBA image into a standard 40-byte BITMAPINFOHEADER + bottom-up
// 32-bit BGRA DIB buffer composited onto white for maximum compatibility across Windows apps.
func EncodeCF_DIB(img *image.NRGBA) []byte {
	if img == nil {
		return nil
	}
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if w <= 0 || h <= 0 {
		return nil
	}
	const hdrSize = 40
	pixelBytes := w * h * 4
	buf := make([]byte, hdrSize+pixelBytes)

	putU32 := func(off int, v uint32) {
		buf[off+0] = byte(v)
		buf[off+1] = byte(v >> 8)
		buf[off+2] = byte(v >> 16)
		buf[off+3] = byte(v >> 24)
	}
	putU16 := func(off int, v uint16) {
		buf[off+0] = byte(v)
		buf[off+1] = byte(v >> 8)
	}

	putU32(0, hdrSize)             // biSize
	putU32(4, uint32(int32(w)))    // biWidth
	putU32(8, uint32(int32(h)))    // biHeight (positive = bottom-up DIB, most compatible)
	putU16(12, 1)                  // biPlanes
	putU16(14, 32)                 // biBitCount
	putU32(16, 0)                  // biCompression = BI_RGB
	putU32(20, uint32(pixelBytes)) // biSizeImage

	dst := hdrSize
	for y := h - 1; y >= 0; y-- {
		row := y * img.Stride
		for x := 0; x < w; x++ {
			off := row + x*4
			r := uint32(img.Pix[off+0])
			g := uint32(img.Pix[off+1])
			b := uint32(img.Pix[off+2])
			a := uint32(img.Pix[off+3])
			// Composite translucent pixels onto white so legacy apps without DIB alpha stay legible.
			if a < 255 {
				inv := 255 - a
				r = (r*a + 255*inv) / 255
				g = (g*a + 255*inv) / 255
				b = (b*a + 255*inv) / 255
			}
			buf[dst+0] = byte(b)
			buf[dst+1] = byte(g)
			buf[dst+2] = byte(r)
			buf[dst+3] = 255
			dst += 4
		}
	}
	return buf
}

// ReadImageFromClipboard reads PNG image bytes from the OS clipboard, falling back to
// wl-paste / xclip on Linux Wayland/X11 when the app is unfocused in the background (e.g. global F2 pin).
func ReadImageFromClipboard(primaryReader func() ([]byte, error)) ([]byte, error) {
	if primaryReader != nil {
		if data, err := primaryReader(); err == nil && len(data) > 0 {
			return data, nil
		}
	}
	return readImageFromClipboardNative()
}

// ReadTextFromClipboard reads plain text from the OS clipboard, falling back to
// wl-paste / xclip on Linux Wayland/X11 when the app has no focused surface.
func ReadTextFromClipboard(primaryReader func() (string, error)) (string, error) {
	if primaryReader != nil {
		if txt, err := primaryReader(); err == nil && strings.TrimSpace(txt) != "" {
			return txt, nil
		}
	}
	return readTextFromClipboardNative()
}
