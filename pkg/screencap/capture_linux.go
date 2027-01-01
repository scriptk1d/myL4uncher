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
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
)

// ProbeCaptureBackends reports which Linux screen capture backends are available.
func ProbeCaptureBackends() []BackendInfo {
	candidates := []struct {
		name   string
		detail string
	}{
		{"grim", "Wayland (wlroots) native capture"},
		{"spectacle", "KDE Plasma Wayland/X11 capture"},
		{"gdbus", "GNOME Shell / XDG Portal D-Bus capture"},
		{"gnome-screenshot", "GNOME Wayland/X11 CLI capture"},
		{"maim", "X11 fast region/window capture"},
		{"scrot", "X11 lightweight capture"},
		{"import", "ImageMagick X11 capture"},
		{"ffmpeg", "X11 x11grab lossless frame capture"},
	}
	out := make([]BackendInfo, 0, len(candidates))
	for _, c := range candidates {
		_, err := exec.LookPath(c.name)
		out = append(out, BackendInfo{
			Name:      c.name,
			Available: err == nil,
			Detail:    c.detail,
		})
	}
	return out
}

var (
	linuxCapMu          sync.Mutex
	lastGoodLinuxCap    string
)

func runLinuxCapBackend(ctx context.Context, name string, opts CaptureOptions) (*image.NRGBA, error) {
	switch name {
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
			order = []string{"spectacle", "xdg-desktop-portal", "grim", "gnome-shell-dbus", "gnome-screenshot"}
		case strings.Contains(desk, "gnome"):
			order = []string{"gnome-shell-dbus", "gnome-screenshot", "xdg-desktop-portal", "grim", "spectacle"}
		default:
			order = []string{"grim", "spectacle", "gnome-shell-dbus", "gnome-screenshot", "xdg-desktop-portal"}
		}
		order = append(order, "maim", "scrot", "import")
	} else {
		order = []string{"maim", "scrot", "import", "spectacle", "gnome-screenshot", "ffmpeg-x11grab"}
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

func captureWithGnomeShellDBus(ctx context.Context, opts CaptureOptions) (*image.NRGBA, error) {
	bin, err := exec.LookPath("gdbus")
	if err != nil {
		return nil, err
	}
	tmp, cleanup, err := createTempPNGPath("myl4uncher-cap-gnomeshell")
	if err != nil {
		return nil, err
	}
	defer cleanup()

	incCur := "false"
	if opts.IncludeCursor {
		incCur = "true"
	}
	var args []string
	if opts.Mode == ModeActiveWindow {
		args = []string{
			"call", "--session",
			"--dest", "org.gnome.Shell.Screenshot",
			"--object-path", "/org/gnome/Shell/Screenshot",
			"--method", "org.gnome.Shell.Screenshot.ScreenshotWindow",
			"true", incCur, "false", tmp,
		}
	} else if (opts.Mode == ModeRegion && !opts.Region.Empty()) || (opts.Mode == ModeFullScreen && opts.MultiDisplay && !opts.DisplayBounds.Empty()) {
		r := opts.Region.Canon()
		if opts.Mode == ModeFullScreen {
			r = opts.DisplayBounds.Canon()
		}
		args = []string{
			"call", "--session",
			"--dest", "org.gnome.Shell.Screenshot",
			"--object-path", "/org/gnome/Shell/Screenshot",
			"--method", "org.gnome.Shell.Screenshot.ScreenshotArea",
			fmt.Sprintf("%d", r.Min.X), fmt.Sprintf("%d", r.Min.Y),
			fmt.Sprintf("%d", r.Dx()), fmt.Sprintf("%d", r.Dy()),
			"false", tmp,
		}
	} else {
		args = []string{
			"call", "--session",
			"--dest", "org.gnome.Shell.Screenshot",
			"--object-path", "/org/gnome/Shell/Screenshot",
			"--method", "org.gnome.Shell.Screenshot.Screenshot",
			incCur, "false", tmp,
		}
	}
	if err := exec.CommandContext(ctx, bin, args...).Run(); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(tmp)
	if err != nil || len(data) == 0 {
		return nil, errors.New("gnome-shell screenshot returned empty file")
	}
	return decodeToNRGBA(data)
}

const xdgPortalPyScript = `
import sys
try:
    import gi
    gi.require_version('Gio', '2.0')
    from gi.repository import Gio, GLib

    bus = Gio.bus_get_sync(Gio.BusType.SESSION, None)
    loop = GLib.MainLoop()
    uri_out = []

    def on_resp(conn, sender, path, iface, sig, params):
        code, res = params.unpack()
        if code == 0 and 'uri' in res:
            uri_out.append(res['uri'])
        loop.quit()

    sub = bus.signal_subscribe(
        'org.freedesktop.portal.Desktop',
        'org.freedesktop.portal.Request',
        'Response',
        None, None, Gio.DBusSignalFlags.NONE, on_resp
    )
    GLib.timeout_add(3500, lambda: (loop.quit(), False)[1])
    bus.call_sync(
        'org.freedesktop.portal.Desktop',
        '/org/freedesktop/portal/desktop',
        'org.freedesktop.portal.Screenshot',
        'Screenshot',
        GLib.Variant('(sa{sv})', ('', {'interactive': GLib.Variant('b', False)})),
        GLib.VariantType('(o)'),
        Gio.DBusCallFlags.NONE, 3000, None
    )
    loop.run()
    bus.signal_unsubscribe(sub)
    if not uri_out:
        sys.exit(1)
    print(uri_out[0])
except ImportError:
    import ctypes, os, time
    gio = ctypes.CDLL('libgio-2.0.so.0')
    glib = ctypes.CDLL('libglib-2.0.so.0')
    gobj = ctypes.CDLL('libgobject-2.0.so.0')

    gio.g_bus_get_sync.argtypes = [ctypes.c_int, ctypes.c_void_p, ctypes.c_void_p]
    gio.g_bus_get_sync.restype = ctypes.c_void_p
    gio.g_dbus_connection_get_unique_name.argtypes = [ctypes.c_void_p]
    gio.g_dbus_connection_get_unique_name.restype = ctypes.c_char_p
    gio.g_dbus_connection_signal_subscribe.argtypes = [
        ctypes.c_void_p, ctypes.c_char_p, ctypes.c_char_p, ctypes.c_char_p,
        ctypes.c_char_p, ctypes.c_char_p, ctypes.c_int, ctypes.c_void_p,
        ctypes.c_void_p, ctypes.c_void_p
    ]
    gio.g_dbus_connection_signal_subscribe.restype = ctypes.c_uint
    gio.g_dbus_connection_signal_unsubscribe.argtypes = [ctypes.c_void_p, ctypes.c_uint]
    gio.g_dbus_connection_call_sync.argtypes = [
        ctypes.c_void_p, ctypes.c_char_p, ctypes.c_char_p, ctypes.c_char_p,
        ctypes.c_char_p, ctypes.c_void_p, ctypes.c_void_p, ctypes.c_int,
        ctypes.c_int, ctypes.c_void_p, ctypes.c_void_p
    ]
    gio.g_dbus_connection_call_sync.restype = ctypes.c_void_p

    glib.g_variant_new_parsed.restype = ctypes.c_void_p
    glib.g_variant_get_child_value.argtypes = [ctypes.c_void_p, ctypes.c_size_t]
    glib.g_variant_get_child_value.restype = ctypes.c_void_p
    glib.g_variant_get_uint32.argtypes = [ctypes.c_void_p]
    glib.g_variant_get_uint32.restype = ctypes.c_uint32
    glib.g_variant_lookup_value.argtypes = [ctypes.c_void_p, ctypes.c_char_p, ctypes.c_void_p]
    glib.g_variant_lookup_value.restype = ctypes.c_void_p
    glib.g_variant_get_string.argtypes = [ctypes.c_void_p, ctypes.c_void_p]
    glib.g_variant_get_string.restype = ctypes.c_char_p
    glib.g_variant_unref.argtypes = [ctypes.c_void_p]
    glib.g_main_context_default.restype = ctypes.c_void_p
    glib.g_main_context_iteration.argtypes = [ctypes.c_void_p, ctypes.c_int]
    glib.g_main_context_iteration.restype = ctypes.c_int

    bus = gio.g_bus_get_sync(2, None, None)
    if not bus:
        sys.exit(1)
    uniq = gio.g_dbus_connection_get_unique_name(bus).decode('utf-8').lstrip(':').replace('.', '_')
    tok = f'myl4cap_{os.getpid()}'
    req_path = f'/org/freedesktop/portal/desktop/request/{uniq}/{tok}'.encode('utf-8')
    uri_out = []
    done = [False]

    CBTYPE = ctypes.CFUNCTYPE(
        None, ctypes.c_void_p, ctypes.c_char_p, ctypes.c_char_p,
        ctypes.c_char_p, ctypes.c_char_p, ctypes.c_void_p, ctypes.c_void_p
    )
    def on_sig(conn, sender, path, iface, sig, params, udata):
        c0 = glib.g_variant_get_child_value(params, 0)
        c1 = glib.g_variant_get_child_value(params, 1)
        code = glib.g_variant_get_uint32(c0)
        if code == 0 and c1:
            uv = glib.g_variant_lookup_value(c1, b'uri', None)
            if uv:
                s = glib.g_variant_get_string(uv, None)
                if s:
                    uri_out.append(s.decode('utf-8'))
                glib.g_variant_unref(uv)
        glib.g_variant_unref(c0)
        glib.g_variant_unref(c1)
        done[0] = True

    cb = CBTYPE(on_sig)
    sub_id = gio.g_dbus_connection_signal_subscribe(
        bus, b'org.freedesktop.portal.Desktop', b'org.freedesktop.portal.Request',
        b'Response', req_path, None, 0, cb, None, None
    )
    parsed = glib.g_variant_new_parsed(
        f"('', {{'interactive': <false>, 'handle_token': <'{tok}'>}})".encode('utf-8')
    )
    ret = gio.g_dbus_connection_call_sync(
        bus, b'org.freedesktop.portal.Desktop', b'/org/freedesktop/portal/desktop',
        b'org.freedesktop.portal.Screenshot', b'Screenshot',
        parsed, None, 0, 3000, None, None
    )
    if not ret:
        gio.g_dbus_connection_signal_unsubscribe(bus, sub_id)
        sys.exit(1)
    glib.g_variant_unref(ret)
    ctx_def = glib.g_main_context_default()
    deadline = time.monotonic() + 3.5
    while not done[0] and time.monotonic() < deadline:
        glib.g_main_context_iteration(ctx_def, 1)
    gio.g_dbus_connection_signal_unsubscribe(bus, sub_id)
    if not uri_out:
        sys.exit(1)
    print(uri_out[0])
`

func captureWithXDGPortal(ctx context.Context, opts CaptureOptions) (*image.NRGBA, error) {
	py, err := exec.LookPath("python3")
	if err != nil {
		return nil, err
	}
	out, err := exec.CommandContext(ctx, py, "-c", xdgPortalPyScript).Output()
	if err != nil {
		return nil, err
	}
	rawURI := strings.TrimSpace(string(out))
	u, err := url.Parse(rawURI)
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
