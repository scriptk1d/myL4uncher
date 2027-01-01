//go:build linux

package screencap

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/godbus/dbus/v5"
)

// ProbeCaptureBackends reports which Linux screen capture backends are available.
func ProbeCaptureBackends() []BackendInfo {
	candidates := []struct {
		name   string
		detail string
	}{
		{"kwin-dbus", "KDE KWin ScreenShot2 native D-Bus raw-FD capture"},
		{"xdg-desktop-portal", "XDG Desktop Portal native D-Bus capture"},
		{"grim", "Wayland (wlroots) native capture"},
		{"spectacle", "KDE Plasma Wayland/X11 CLI fallback"},
		{"gnome-shell-dbus", "GNOME Shell native D-Bus capture"},
		{"gnome-screenshot", "GNOME Wayland/X11 CLI fallback"},
		{"maim", "X11 fast region/window capture"},
		{"scrot", "X11 lightweight capture"},
		{"import", "ImageMagick X11 capture"},
		{"ffmpeg", "X11 x11grab lossless frame capture"},
	}
	hasBus := getSessionDBus() != nil
	out := make([]BackendInfo, 0, len(candidates))
	for _, c := range candidates {
		avail := false
		if c.name == "kwin-dbus" || c.name == "xdg-desktop-portal" || c.name == "gnome-shell-dbus" {
			avail = hasBus
		} else {
			_, err := exec.LookPath(c.name)
			avail = err == nil
		}
		out = append(out, BackendInfo{
			Name:      c.name,
			Available: avail,
			Detail:    c.detail,
		})
	}
	return out
}

var (
	linuxCapMu       sync.Mutex
	lastGoodLinuxCap string
	sessionBusMu     sync.Mutex
	sessionBusConn   *dbus.Conn
	portalTokenSeq   atomic.Uint64
)

func getSessionDBus() *dbus.Conn {
	sessionBusMu.Lock()
	defer sessionBusMu.Unlock()
	if sessionBusConn != nil && sessionBusConn.Connected() {
		return sessionBusConn
	}
	conn, err := dbus.SessionBus()
	if err != nil {
		return nil
	}
	sessionBusConn = conn
	return sessionBusConn
}

func runLinuxCapBackend(ctx context.Context, name string, opts CaptureOptions) (*image.NRGBA, error) {
	switch name {
	case "kwin-dbus":
		return captureWithKWinDBus(ctx, opts)
	case "grim":
		return captureWithGrim(ctx, opts)
	case "spectacle":
		return captureWithSpectacle(ctx, opts)
	case "gnome-shell-dbus":
		return captureWithGnomeShellDBus(ctx, opts)
	case "gnome-screenshot":
		return captureWithGnomeScreenshot(ctx, opts)
	case "xdg-desktop-portal":
		return captureWithXDGPortal(ctx, opts)
	case "maim":
		return captureWithMaim(ctx, opts)
	case "scrot":
		return captureWithScrot(ctx, opts)
	case "import":
		return captureWithImport(ctx, opts)
	case "ffmpeg-x11grab":
		return captureWithFFmpegX11(ctx, opts)
	default:
		return nil, errors.New("unknown capture backend")
	}
}

func captureNative(ctx context.Context, opts CaptureOptions) (*image.NRGBA, string, image.Rectangle, error) {
	isWayland := isWaylandSession()

	// Fast path: reuse the previously proven working capture backend on first try.
	linuxCapMu.Lock()
	cached := lastGoodLinuxCap
	linuxCapMu.Unlock()
	if cached != "" {
		if img, err := runLinuxCapBackend(ctx, cached, opts); err == nil {
			return img, cached, img.Bounds(), nil
		}
	}

	var order []string
	if isWayland {
		desk := strings.ToLower(strings.TrimSpace(os.Getenv("XDG_CURRENT_DESKTOP")))
		switch {
		case strings.Contains(desk, "kde") || strings.Contains(desk, "plasma") || strings.TrimSpace(os.Getenv("KDE_FULL_SESSION")) != "":
			// Native KWin ScreenShot2 raw-FD (~20ms) -> resident XDG Portal D-Bus (~60ms) -> grim -> spectacle CLI fallback.
			order = []string{"kwin-dbus", "xdg-desktop-portal", "grim", "spectacle", "gnome-shell-dbus"}
		case strings.Contains(desk, "gnome"):
			order = []string{"gnome-shell-dbus", "xdg-desktop-portal", "gnome-screenshot", "grim", "spectacle"}
		default:
			order = []string{"grim", "kwin-dbus", "xdg-desktop-portal", "gnome-shell-dbus", "spectacle", "gnome-screenshot"}
		}
		order = append(order, "maim", "scrot", "import")
	} else {
		order = []string{"maim", "scrot", "import", "kwin-dbus", "spectacle", "gnome-screenshot", "ffmpeg-x11grab"}
	}

	for _, name := range order {
		if name == cached {
			continue
		}
		if img, err := runLinuxCapBackend(ctx, name, opts); err == nil {
			linuxCapMu.Lock()
			lastGoodLinuxCap = name
			linuxCapMu.Unlock()
			return img, name, img.Bounds(), nil
		}
	}

	return nil, "", image.Rectangle{}, errors.New("no Linux screen capture backend succeeded (install grim on Hyprland/Sway, spectacle on KDE, or xdg-desktop-portal)")
}

func decodeToNRGBA(data []byte) (*image.NRGBA, error) {
	if len(data) == 0 {
		return nil, errors.New("empty screenshot payload")
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return ToNRGBA(src), nil
}

func createTempPNGPath(prefix string) (string, func(), error) {
	f, err := os.CreateTemp("", prefix+"-*.png")
	if err != nil {
		return "", func() {}, err
	}
	name := f.Name()
	_ = f.Close()
	return name, func() { _ = os.Remove(name) }, nil
}

func cropForDisplayBounds(img *image.NRGBA, opts CaptureOptions) *image.NRGBA {
	if img == nil || !opts.MultiDisplay || opts.DisplayBounds.Empty() || opts.Mode != ModeFullScreen {
		return img
	}
	sf := opts.ScaleFactor
	if sf <= 0 {
		sf = 1.0
	}
	db := opts.DisplayBounds
	phys := image.Rect(
		int(float64(db.Min.X)*sf),
		int(float64(db.Min.Y)*sf),
		int(float64(db.Max.X)*sf),
		int(float64(db.Max.Y)*sf),
	)
	if inter := phys.Intersect(img.Bounds()); inter.Dx() >= 64 && inter.Dy() >= 64 && inter != img.Bounds() {
		return Crop(img, inter)
	}
	return img
}

func captureWithGrim(ctx context.Context, opts CaptureOptions) (*image.NRGBA, error) {
	bin, err := exec.LookPath("grim")
	if err != nil {
		return nil, err
	}
	baseArgs := []string{}
	if opts.IncludeCursor {
		baseArgs = append(baseArgs, "-c")
	}
	if opts.Mode == ModeRegion {
		if !opts.Region.Empty() {
			r := opts.Region.Canon()
			args := append(append([]string{}, baseArgs...), "-g", fmt.Sprintf("%d,%d %dx%d", r.Min.X, r.Min.Y, r.Dx(), r.Dy()), "-")
			if out, err := exec.CommandContext(ctx, bin, args...).Output(); err == nil {
				return decodeToNRGBA(out)
			}
		} else if slurpBin, err := exec.LookPath("slurp"); err == nil {
			geomBytes, err := exec.CommandContext(ctx, slurpBin).Output()
			if err != nil {
				return nil, err
			}
			if geom := strings.TrimSpace(string(geomBytes)); geom != "" {
				args := append(append([]string{}, baseArgs...), "-g", geom, "-")
				out, err := exec.CommandContext(ctx, bin, args...).Output()
				if err != nil {
					return nil, err
				}
				return decodeToNRGBA(out)
			}
		}
	}
	if opts.Mode == ModeFullScreen && !opts.DisplayBounds.Empty() {
		db := opts.DisplayBounds.Canon()
		args := append(append([]string{}, baseArgs...), "-g", fmt.Sprintf("%d,%d %dx%d", db.Min.X, db.Min.Y, db.Dx(), db.Dy()), "-")
		if out, err := exec.CommandContext(ctx, bin, args...).Output(); err == nil {
			if img, decErr := decodeToNRGBA(out); decErr == nil {
				return img, nil
			}
		}
	}
	args := append(baseArgs, "-")
	out, err := exec.CommandContext(ctx, bin, args...).Output()
	if err != nil {
		return nil, err
	}
	return decodeToNRGBA(out)
}

func captureWithSpectacle(ctx context.Context, opts CaptureOptions) (*image.NRGBA, error) {
	bin, err := exec.LookPath("spectacle")
	if err != nil {
		return nil, err
	}
	tmp, cleanup, err := createTempPNGPath("myl4uncher-cap-spectacle")
	if err != nil {
		return nil, err
	}
	defer cleanup()

	args := []string{"-b", "-n", "-o", tmp}
	switch {
	case opts.Mode == ModeActiveWindow:
		args = append(args, "-a")
	case opts.Mode == ModeRegion && opts.Region.Empty():
		args = append(args, "-r")
	case opts.Mode == ModeFullScreen && opts.MultiDisplay:
		// -m captures the screen currently containing the mouse pointer on multi-monitor KDE Plasma.
		args = append(args, "-m")
	default:
		args = append(args, "-f")
	}
	if opts.IncludeCursor {
		args = append(args, "-p")
	}
	if err := exec.CommandContext(ctx, bin, args...).Run(); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(tmp)
	if err != nil || len(data) == 0 {
		return nil, errors.New("spectacle wrote no output")
	}
	img, err := decodeToNRGBA(data)
	if err != nil {
		return nil, err
	}
	if opts.Mode == ModeRegion && !opts.Region.Empty() {
		img = Crop(img, opts.Region)
	}
	return img, nil
}

func dbusVariantUint32(m map[string]dbus.Variant, key string) (uint32, bool) {
	v, ok := m[key]
	if !ok {
		return 0, false
	}
	switch val := v.Value().(type) {
	case uint32:
		return val, true
	case int32:
		if val >= 0 {
			return uint32(val), true
		}
	case uint64:
		return uint32(val), true
	case int64:
		if val >= 0 {
			return uint32(val), true
		}
	}
	return 0, false
}

// decodeQImageRaw converts raw framebuffer bytes from KWin ScreenShot2 (Qt QImage::Format) into *image.NRGBA.
func decodeQImageRaw(raw []byte, width, height, stride, format int) (*image.NRGBA, error) {
	if width <= 0 || height <= 0 || stride <= 0 {
		return nil, errors.New("invalid KWin screenshot dimensions")
	}
	minBytesPerPixel := 4
	if format == 13 || format == 29 {
		minBytesPerPixel = 3
	}
	if stride < width*minBytesPerPixel {
		return nil, fmt.Errorf("invalid KWin screenshot stride %d for width %d", stride, width)
	}
	if len(raw) < stride*height {
		return nil, fmt.Errorf("short KWin screenshot pipe payload: got %d need %d", len(raw), stride*height)
	}
	dst := image.NewNRGBA(image.Rect(0, 0, width, height))
	switch format {
	case 4: // QImage::Format_RGB32 (little-endian BGRX)
		for y := 0; y < height; y++ {
			srcRow := raw[y*stride : y*stride+width*4]
			dstRow := dst.Pix[y*dst.Stride : y*dst.Stride+width*4]
			for i := 0; i < width*4; i += 4 {
				dstRow[i+0] = srcRow[i+2]
				dstRow[i+1] = srcRow[i+1]
				dstRow[i+2] = srcRow[i+0]
				dstRow[i+3] = 255
			}
		}
	case 5, 6: // QImage::Format_ARGB32 / Format_ARGB32_Premultiplied (little-endian BGRA)
		for y := 0; y < height; y++ {
			srcRow := raw[y*stride : y*stride+width*4]
			dstRow := dst.Pix[y*dst.Stride : y*dst.Stride+width*4]
			for i := 0; i < width*4; i += 4 {
				b, g, r, a := srcRow[i+0], srcRow[i+1], srcRow[i+2], srcRow[i+3]
				if format == 6 && a > 0 && a < 255 {
					r = uint8(min(255, int(r)*255/int(a)))
					g = uint8(min(255, int(g)*255/int(a)))
					b = uint8(min(255, int(b)*255/int(a)))
				}
				dstRow[i+0] = r
				dstRow[i+1] = g
				dstRow[i+2] = b
				dstRow[i+3] = a
			}
		}
	case 16: // QImage::Format_RGBX8888
		for y := 0; y < height; y++ {
			srcRow := raw[y*stride : y*stride+width*4]
			dstRow := dst.Pix[y*dst.Stride : y*dst.Stride+width*4]
			for i := 0; i < width*4; i += 4 {
				dstRow[i+0] = srcRow[i+0]
				dstRow[i+1] = srcRow[i+1]
				dstRow[i+2] = srcRow[i+2]
				dstRow[i+3] = 255
			}
		}
	case 17, 18: // QImage::Format_RGBA8888 / Format_RGBA8888_Premultiplied
		for y := 0; y < height; y++ {
			srcRow := raw[y*stride : y*stride+width*4]
			dstRow := dst.Pix[y*dst.Stride : y*dst.Stride+width*4]
			if format == 17 {
				copy(dstRow, srcRow)
			} else {
				for i := 0; i < width*4; i += 4 {
					r, g, b, a := srcRow[i+0], srcRow[i+1], srcRow[i+2], srcRow[i+3]
					if a > 0 && a < 255 {
						r = uint8(min(255, int(r)*255/int(a)))
						g = uint8(min(255, int(g)*255/int(a)))
						b = uint8(min(255, int(b)*255/int(a)))
					}
					dstRow[i+0] = r
					dstRow[i+1] = g
					dstRow[i+2] = b
					dstRow[i+3] = a
				}
			}
		}
	case 13: // QImage::Format_RGB888
		for y := 0; y < height; y++ {
			srcRow := raw[y*stride : y*stride+width*3]
			dstRow := dst.Pix[y*dst.Stride : y*dst.Stride+width*4]
			for x := 0; x < width; x++ {
				dstRow[x*4+0] = srcRow[x*3+0]
				dstRow[x*4+1] = srcRow[x*3+1]
				dstRow[x*4+2] = srcRow[x*3+2]
				dstRow[x*4+3] = 255
			}
		}
	case 29: // QImage::Format_BGR888
		for y := 0; y < height; y++ {
			srcRow := raw[y*stride : y*stride+width*3]
			dstRow := dst.Pix[y*dst.Stride : y*dst.Stride+width*4]
			for x := 0; x < width; x++ {
				dstRow[x*4+0] = srcRow[x*3+2]
				dstRow[x*4+1] = srcRow[x*3+1]
				dstRow[x*4+2] = srcRow[x*3+0]
				dstRow[x*4+3] = 255
			}
		}
	default:
		return nil, fmt.Errorf("unsupported KWin QImage format %d", format)
	}
	return dst, nil
}

// captureWithKWinDBus grabs raw framebuffer pixels straight from KDE KWin over D-Bus UnixFD
// without spawning spectacle or encoding/decoding PNG (~15-25ms).
func captureWithKWinDBus(ctx context.Context, opts CaptureOptions) (*image.NRGBA, error) {
	conn := getSessionDBus()
	if conn == nil {
		return nil, errors.New("D-Bus session bus unavailable")
	}
	rPipe, wPipe, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer rPipe.Close()

	// Drain pipe concurrently so KWin never blocks when writing large 4K framebuffers.
	type readRes struct {
		data []byte
		err  error
	}
	readCh := make(chan readRes, 1)
	go func() {
		b, rErr := io.ReadAll(rPipe)
		readCh <- readRes{data: b, err: rErr}
	}()

	kwinOpts := map[string]dbus.Variant{
		"include-cursor":    dbus.MakeVariant(opts.IncludeCursor),
		"native-resolution": dbus.MakeVariant(true),
	}
	obj := conn.Object("org.kde.KWin", dbus.ObjectPath("/org/kde/KWin/ScreenShot2"))
	var call *dbus.Call
	switch {
	case opts.Mode == ModeActiveWindow:
		kwinOpts["include-decoration"] = dbus.MakeVariant(true)
		call = obj.CallWithContext(ctx, "org.kde.KWin.ScreenShot2.CaptureActiveWindow", 0, kwinOpts, dbus.UnixFD(wPipe.Fd()))
	case opts.Mode == ModeFullScreen && opts.MultiDisplay:
		call = obj.CallWithContext(ctx, "org.kde.KWin.ScreenShot2.CaptureActiveScreen", 0, kwinOpts, dbus.UnixFD(wPipe.Fd()))
	case opts.Mode == ModeRegion && !opts.Region.Empty():
		r := opts.Region.Canon()
		call = obj.CallWithContext(ctx, "org.kde.KWin.ScreenShot2.CaptureArea", 0, int32(r.Min.X), int32(r.Min.Y), uint32(r.Dx()), uint32(r.Dy()), kwinOpts, dbus.UnixFD(wPipe.Fd()))
	default:
		call = obj.CallWithContext(ctx, "org.kde.KWin.ScreenShot2.CaptureWorkspace", 0, kwinOpts, dbus.UnixFD(wPipe.Fd()))
	}
	// Close parent write-end immediately after passing FD over D-Bus so reader receives EOF once KWin finishes writing.
	_ = wPipe.Close()

	var meta map[string]dbus.Variant
	if err := call.Store(&meta); err != nil {
		return nil, err
	}
	var rr readRes
	select {
	case rr = <-readCh:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if rr.err != nil {
		return nil, rr.err
	}
	w, okW := dbusVariantUint32(meta, "width")
	h, okH := dbusVariantUint32(meta, "height")
	stride, okS := dbusVariantUint32(meta, "stride")
	qfmt, okF := dbusVariantUint32(meta, "format")
	if !okW || !okH || !okS || !okF {
		return nil, errors.New("incomplete KWin ScreenShot2 metadata")
	}
	img, err := decodeQImageRaw(rr.data, int(w), int(h), int(stride), int(qfmt))
	if err != nil {
		return nil, err
	}
	return cropForDisplayBounds(img, opts), nil
}

// captureWithGnomeShellDBus invokes org.gnome.Shell.Screenshot directly over D-Bus in-process (zero gdbus spawn).
func captureWithGnomeShellDBus(ctx context.Context, opts CaptureOptions) (*image.NRGBA, error) {
	conn := getSessionDBus()
	if conn == nil {
		return nil, errors.New("D-Bus session bus unavailable")
	}
	tmp, cleanup, err := createTempPNGPath("myl4uncher-cap-gnomeshell")
	if err != nil {
		return nil, err
	}
	defer cleanup()

	obj := conn.Object("org.gnome.Shell.Screenshot", dbus.ObjectPath("/org/gnome/Shell/Screenshot"))
	var call *dbus.Call
	if opts.Mode == ModeActiveWindow {
		call = obj.CallWithContext(ctx, "org.gnome.Shell.Screenshot.ScreenshotWindow", 0, true, opts.IncludeCursor, false, tmp)
	} else if (opts.Mode == ModeRegion && !opts.Region.Empty()) || (opts.Mode == ModeFullScreen && opts.MultiDisplay && !opts.DisplayBounds.Empty()) {
		r := opts.Region.Canon()
		if opts.Mode == ModeFullScreen {
			r = opts.DisplayBounds.Canon()
		}
		call = obj.CallWithContext(ctx, "org.gnome.Shell.Screenshot.ScreenshotArea", 0, int32(r.Min.X), int32(r.Min.Y), int32(r.Dx()), int32(r.Dy()), false, tmp)
	} else {
		call = obj.CallWithContext(ctx, "org.gnome.Shell.Screenshot.Screenshot", 0, opts.IncludeCursor, false, tmp)
	}
	var ok bool
	var outFile string
	if err := call.Store(&ok, &outFile); err != nil || !ok {
		if err != nil {
			return nil, err
		}
		return nil, errors.New("gnome-shell screenshot returned false")
	}
	if outFile != "" {
		tmp = outFile
	}
	data, err := os.ReadFile(tmp)
	if err != nil || len(data) == 0 {
		return nil, errors.New("gnome-shell screenshot returned empty file")
	}
	return decodeToNRGBA(data)
}

// captureWithXDGPortal invokes org.freedesktop.portal.Screenshot directly in-process over godbus/dbus/v5,
// communicating with the already-resident xdg-desktop-portal-kde/gnome daemon with zero subprocess startup.
func captureWithXDGPortal(ctx context.Context, opts CaptureOptions) (*image.NRGBA, error) {
	conn := getSessionDBus()
	if conn == nil {
		return nil, errors.New("D-Bus session bus unavailable")
	}
	names := conn.Names()
	if len(names) == 0 {
		return nil, errors.New("D-Bus unique name unavailable")
	}
	sender := strings.ReplaceAll(strings.TrimPrefix(names[0], ":"), ".", "_")
	tok := fmt.Sprintf("myl4cap_%d_%d", os.Getpid(), portalTokenSeq.Add(1))
	reqPath := dbus.ObjectPath(fmt.Sprintf("/org/freedesktop/portal/desktop/request/%s/%s", sender, tok))

	if err := conn.AddMatchSignal(
		dbus.WithMatchInterface("org.freedesktop.portal.Request"),
		dbus.WithMatchMember("Response"),
		dbus.WithMatchObjectPath(reqPath),
	); err != nil {
		return nil, err
	}
	defer func() {
		_ = conn.RemoveMatchSignal(
			dbus.WithMatchInterface("org.freedesktop.portal.Request"),
			dbus.WithMatchMember("Response"),
			dbus.WithMatchObjectPath(reqPath),
		)
	}()

	sigCh := make(chan *dbus.Signal, 4)
	conn.Signal(sigCh)
	defer conn.RemoveSignal(sigCh)

	portalOpts := map[string]dbus.Variant{
		"interactive":  dbus.MakeVariant(false),
		"handle_token": dbus.MakeVariant(tok),
	}
	obj := conn.Object("org.freedesktop.portal.Desktop", dbus.ObjectPath("/org/freedesktop/portal/desktop"))
	var handle dbus.ObjectPath
	if err := obj.CallWithContext(ctx, "org.freedesktop.portal.Screenshot.Screenshot", 0, "", portalOpts).Store(&handle); err != nil {
		return nil, err
	}

	var rawURI string
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case sig := <-sigCh:
			if sig == nil || sig.Path != reqPath || len(sig.Body) < 2 {
				continue
			}
			code, _ := sig.Body[0].(uint32)
			if code != 0 {
				return nil, fmt.Errorf("portal screenshot declined or failed (code=%d)", code)
			}
			res, _ := sig.Body[1].(map[string]dbus.Variant)
			if uv, ok := res["uri"]; ok {
				rawURI, _ = uv.Value().(string)
			}
			goto gotURI
		}
	}
gotURI:
	u, err := url.Parse(strings.TrimSpace(rawURI))
	if err != nil || u.Scheme != "file" || u.Path == "" {
		return nil, errors.New("invalid portal screenshot URI")
	}
	defer os.Remove(u.Path)
	data, err := os.ReadFile(u.Path)
	if err != nil {
		return nil, err
	}
	img, err := decodeToNRGBA(data)
	if err != nil {
		return nil, err
	}
	return cropForDisplayBounds(img, opts), nil
}

func captureWithGnomeScreenshot(ctx context.Context, opts CaptureOptions) (*image.NRGBA, error) {
	bin, err := exec.LookPath("gnome-screenshot")
	if err != nil {
		return nil, err
	}
	tmp, cleanup, err := createTempPNGPath("myl4uncher-cap-gnome")
	if err != nil {
		return nil, err
	}
	defer cleanup()

	args := []string{"-f", tmp}
	switch {
	case opts.Mode == ModeActiveWindow:
		args = append(args, "-w")
	case opts.Mode == ModeRegion && opts.Region.Empty():
		args = append(args, "-a")
	}
	if opts.IncludeCursor {
		args = append(args, "-p")
	}
	if err := exec.CommandContext(ctx, bin, args...).Run(); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(tmp)
	if err != nil {
		return nil, err
	}
	img, err := decodeToNRGBA(data)
	if err != nil {
		return nil, err
	}
	if opts.Mode == ModeRegion && !opts.Region.Empty() {
		return Crop(img, opts.Region), nil
	}
	return cropForDisplayBounds(img, opts), nil
}

func captureWithMaim(ctx context.Context, opts CaptureOptions) (*image.NRGBA, error) {
	bin, err := exec.LookPath("maim")
	if err != nil {
		return nil, err
	}
	args := []string{"-f", "png"}
	if !opts.IncludeCursor {
		args = append(args, "-u")
	}
	if opts.Mode == ModeRegion {
		if !opts.Region.Empty() {
			r := opts.Region.Canon()
			args = append(args, "-g", fmt.Sprintf("%dx%d+%d+%d", r.Dx(), r.Dy(), r.Min.X, r.Min.Y))
		} else {
			args = append(args, "-s")
		}
	} else if opts.Mode == ModeFullScreen && opts.MultiDisplay && !opts.DisplayBounds.Empty() {
		db := opts.DisplayBounds.Canon()
		args = append(args, "-g", fmt.Sprintf("%dx%d+%d+%d", db.Dx(), db.Dy(), db.Min.X, db.Min.Y))
	} else if opts.Mode == ModeActiveWindow {
		if xdo, err := exec.LookPath("xdotool"); err == nil {
			if wid, err := exec.CommandContext(ctx, xdo, "getactivewindow").Output(); err == nil {
				if id := strings.TrimSpace(string(wid)); id != "" {
					args = append(args, "-i", id)
				}
			}
		}
	}
	out, err := exec.CommandContext(ctx, bin, args...).Output()
	if err != nil {
		return nil, err
	}
	return decodeToNRGBA(out)
}

func captureWithScrot(ctx context.Context, opts CaptureOptions) (*image.NRGBA, error) {
	bin, err := exec.LookPath("scrot")
	if err != nil {
		return nil, err
	}
	tmp, cleanup, err := createTempPNGPath("myl4uncher-cap-scrot")
	if err != nil {
		return nil, err
	}
	defer cleanup()

	args := []string{"-o", tmp}
	if opts.Mode == ModeActiveWindow {
		args = append(args, "-u")
	}
	if opts.IncludeCursor {
		args = append(args, "-p")
	}
	if err := exec.CommandContext(ctx, bin, args...).Run(); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(tmp)
	if err != nil {
		return nil, err
	}
	img, err := decodeToNRGBA(data)
	if err != nil {
		return nil, err
	}
	if opts.Mode == ModeRegion && !opts.Region.Empty() {
		return Crop(img, opts.Region), nil
	}
	return cropForDisplayBounds(img, opts), nil
}

func captureWithImport(ctx context.Context, opts CaptureOptions) (*image.NRGBA, error) {
	bin, err := exec.LookPath("import")
	if err != nil {
		return nil, err
	}
	args := []string{"-window", "root", "png:-"}
	out, err := exec.CommandContext(ctx, bin, args...).Output()
	if err != nil {
		return nil, err
	}
	img, err := decodeToNRGBA(out)
	if err != nil {
		return nil, err
	}
	if opts.Mode == ModeRegion && !opts.Region.Empty() {
		return Crop(img, opts.Region), nil
	}
	return cropForDisplayBounds(img, opts), nil
}

func captureWithFFmpegX11(ctx context.Context, opts CaptureOptions) (*image.NRGBA, error) {
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, err
	}
	disp := strings.TrimSpace(os.Getenv("DISPLAY"))
	if disp == "" {
		return nil, errors.New("DISPLAY is empty")
	}

	var target image.Rectangle
	if opts.Mode == ModeRegion && !opts.Region.Empty() {
		target = opts.Region.Canon()
	} else if !opts.DisplayBounds.Empty() {
		sf := opts.ScaleFactor
		if sf <= 0 {
			sf = 1.0
		}
		db := opts.DisplayBounds.Canon()
		target = image.Rect(
			int(float64(db.Min.X)*sf),
			int(float64(db.Min.Y)*sf),
			int(float64(db.Max.X)*sf),
			int(float64(db.Max.Y)*sf),
		)
	}

	drawMouse := "0"
	if opts.IncludeCursor {
		drawMouse = "1"
	}

	args := []string{"-nostdin", "-loglevel", "error", "-f", "x11grab", "-draw_mouse", drawMouse}
	inputSpec := disp
	if target.Dx() >= 16 && target.Dy() >= 16 && target.Min.X >= 0 && target.Min.Y >= 0 {
		args = append(args, "-video_size", fmt.Sprintf("%dx%d", target.Dx(), target.Dy()))
		inputSpec = fmt.Sprintf("%s+%d,%d", disp, target.Min.X, target.Min.Y)
	}
	args = append(args, "-i", inputSpec, "-frames:v", "1", "-f", "image2pipe", "-vcodec", "png", "-")

	out, err := exec.CommandContext(ctx, bin, args...).Output()
	if err != nil {
		return nil, err
	}
	return decodeToNRGBA(out)
}
