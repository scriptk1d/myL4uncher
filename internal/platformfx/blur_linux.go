//go:build linux && !android && (amd64 || arm64)

package platformfx

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo"
)

// Pure-Go (CGO_ENABLED=0) Linux desktop transparency, positioning & Gaussian blur bridge.
//
// Key GTK4 + Wayland + X11 mechanisms handled here:
//  1. GTK 4.14+ `GtkGraphicsOffload` defaults `black-background = TRUE` and offloads DMA-BUFs
//     to a separate subsurface, painting a 100% opaque black rectangle behind transparent
//     MyGo GPU views. Disabling `black-background` (and disabling subsurface offload so GSK
//     composites the DMA-BUF on the window surface) unlocks true 20%-100% per-pixel alpha
//     transparency AND GTK4 CSS `backdrop-filter: blur(24px)`.
//  2. Wayland GTK 4.18+/4.20+ native CSS `backdrop-filter: blur(24px)` -> drives GTK4's own
//     `ext_background_effect_surface_v1.set_blur_region` without colliding with GTK4's bound object.
//  3. Wayland legacy `org_kde_kwin_blur_manager` (Plasma 5) & `<4.18` `ext_background_effect_manager_v1`.
//  4. X11 / XWayland `_KDE_NET_WM_BLUR_BEHIND_REGION` with `nelements = 0` (full-window dynamic KWin blur,
//     matching KF6WindowSystemX11Plugin, Picom, Compiz, and Deepin/UKUI).

// PrepareLinuxRuntime runs once at process startup (before mygo.App.Run / gtk_init_check):
//  1. Ensures a matching user `.desktop` entry exists in `~/.local/share/applications/` so
//     `xdg-desktop-portal` (`org.freedesktop.host.portal.Registry` & `GlobalShortcuts`) accepts
//     shortcut registration even when running an unpacked binary directly from `build/`.
//  2. On Wayland sessions where `libgtk4-layer-shell.so.0` is NOT installed on the host and
//     XWayland (`DISPLAY`) is available, selects `GDK_BACKEND=x11` (unless overridden by the user)
//     so arbitrary `(X, Y)` summon positioning, drag-to-move memory, AlwaysOnTop, SkipTaskbar,
//     and KWin `_KDE_NET_WM_BLUR_BEHIND_REGION` Gaussian blur all work deterministically.
func PrepareLinuxRuntime() {
	ensureUserDesktopEntry()

	if os.Getenv("WAYLAND_DISPLAY") != "" && os.Getenv("GDK_BACKEND") == "" && os.Getenv("DISPLAY") != "" {
		h, err := purego.Dlopen("libgtk4-layer-shell.so.0", purego.RTLD_LAZY|purego.RTLD_LOCAL)
		if err != nil || h == 0 {
			_ = os.Setenv("GDK_BACKEND", "x11")
		}
	}
}

func ensureUserDesktopEntry() {
	if os.Getenv("GIO_LAUNCHED_DESKTOP_FILE") != "" {
		return
	}
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil && resolved != "" {
		exe = resolved
	}
	base := filepath.Base(exe)
	if base == "" {
		return
	}

	dataHome := os.Getenv("XDG_DATA_HOME")
	if dataHome == "" {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return
		}
		dataHome = filepath.Join(home, ".local", "share")
	}
	appsDir := filepath.Join(dataHome, "applications")
	desktopPath := filepath.Join(appsDir, base+".desktop")
	if _, err := os.Stat(desktopPath); err == nil {
		return
	}
	if err := os.MkdirAll(appsDir, 0o755); err != nil {
		return
	}
	content := fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=myL4uncher
Comment=Pure-Go Cross-Platform Productivity Launcher
Exec=%q
StartupWMClass=%s
Terminal=false
NoDisplay=true
Categories=Utility;
`, exe, base)
	_ = os.WriteFile(desktopPath, []byte(content), 0o644)
}

type wlMessage struct {
	name      *byte
	signature *byte
	types     *uintptr
}

type wlInterface struct {
	name        *byte
	version     int32
	methodCount int32
	methods     *wlMessage
	eventCount  int32
	events      *wlMessage
}

type wlArgument struct {
	val uintptr
}

const (
	wlMarshalFlagDestroy         = 1 << 0
	gtkStyleProviderPriorityUser = 800
	gtkGraphicsOffloadDisabled   = 1
	blurCSSClassName             = "myl4uncher-blur"
	blurStylesheet               = "window.myl4uncher-blur { backdrop-filter: blur(24px); }"
	transparentOverrideCSS       = "window.mygo-transparent, window.mygo-transparent.background, window.mygo-transparent.csd, window.mygo-transparent.ssd, window.mygo-transparent > contents, window.mygo-transparent > box { background: none; background-color: transparent; background-image: none; box-shadow: none; }"
)

var (
	initOnce sync.Once
	bridgeOK bool

	// GTK4 / GDK4 / GObject symbols
	gdkDisplayGetDefault                 func() uintptr
	gtkWidgetGetNative                   func(widget uintptr) uintptr
	gtkWidgetGetFirstChild               func(widget uintptr) uintptr
	gtkWidgetGetNextSibling              func(widget uintptr) uintptr
	gtkWidgetQueueDraw                   func(widget uintptr)
	gtkWidgetAddCSSClass                 func(widget uintptr, name *byte)
	gtkWidgetRemoveCSSClass              func(widget uintptr, name *byte)
	gtkCSSProviderNew                    func() uintptr
	gtkCSSProviderLoadFromString         func(provider uintptr, css *byte)
	gtkStyleContextAddProviderForDisplay func(display, provider uintptr, priority uint32)
	gtkGraphicsOffloadGetType            func() uintptr
	gtkGraphicsOffloadSetBlackBg         func(offload uintptr, val bool)
	gtkGraphicsOffloadSetEnabled         func(offload uintptr, enabled int32)
	gtkNativeGetSurface                  func(native uintptr) uintptr
	gdkSurfaceGetDisplay                 func(surface uintptr) uintptr
	gdkSurfaceGetMapped                  func(surface uintptr) bool
	gTypeCheckInstanceIsA                func(inst, typ uintptr) bool
	gSignalConnectData                   func(inst uintptr, sig *byte, cb, data, destroy uintptr, flags int32) uint64
	gObjectUnref                         func(obj uintptr)

	gtkTransparentOnce  sync.Once
	gtkBackdropOnce     sync.Once
	gtkNativeBackdropOK bool
	cssParseErrCount    atomic.Int32
	cssParseErrCB       uintptr

	// GDK Wayland symbols
	hasWayland               bool
	gdkWaylandDisplayGetType func() uintptr
	gdkWaylandGetWlDisplay   func(display uintptr) uintptr
	gdkWaylandGetWlSurface   func(surface uintptr) uintptr
	gdkWaylandQueryRegistry  func(display uintptr, global *byte) bool

	// GDK X11 & libX11 symbols
	hasX11               bool
	gdkX11DisplayGetType func() uintptr
	gdkX11GetXDisplay    func(display uintptr) uintptr
	gdkX11GetSurfaceXID  func(surface uintptr) uintptr
	xInternAtom          func(dpy uintptr, name *byte, onlyIfExists int32) uintptr
	xChangeProperty      func(dpy, win, prop, typ uintptr, format, mode int32, data unsafe.Pointer, nelements int32) int32
	xDeleteProperty      func(dpy, win, prop uintptr) int32
	xFlush               func(dpy uintptr) int32

	// libwayland-client symbols
	wlDisplayCreateQueue     func(display uintptr) uintptr
	wlDisplayRoundtripQueue  func(display, queue uintptr) int32
	wlDisplayFlush           func(display uintptr) int32
	wlEventQueueDestroy      func(queue uintptr)
	wlProxyCreateWrapper     func(proxy uintptr) uintptr
	wlProxyWrapperDestroy    func(wrapper uintptr)
	wlProxySetQueue          func(proxy, queue uintptr)
	wlProxyDestroy           func(proxy uintptr)
	wlProxyGetVersion        func(proxy uintptr) uint32
	wlProxyAddListener       func(proxy uintptr, impl unsafe.Pointer, data uintptr) int32
	wlProxyMarshalArrayFlags func(proxy uintptr, opcode uint32, iface uintptr, version, flags uint32, args *wlArgument) uintptr

	wlRegistryIface   uintptr
	wlCompositorIface uintptr
	wlSurfaceIface    uintptr
	wlRegionIface     uintptr

	kdeBlurMgrIface     wlInterface
	kdeBlurIface        wlInterface
	kdeContrastMgrIface wlInterface
	kdeContrastIface    wlInterface
	extEffectMgrIface   wlInterface
	extEffectSurfIface  wlInterface

	registryListener [2]uintptr

	wlStateMu       sync.Mutex
	wlInitedDisplay uintptr
	wlCompositorObj   uintptr
	kdeBlurMgrObj     uintptr
	kdeContrastMgrObj uintptr
	extEffectMgrObj   uintptr
	surfaceEffects    = map[uintptr]surfaceBlurHandle{}
)

type surfaceBlurHandle struct {
	wlSurface   uintptr
	style       string
	kdeBlur     uintptr
	kdeContrast uintptr
	extBlur     uintptr
}

type registryScanState struct {
	compositorID  uint32
	compositorVer uint32
	kdeBlurID     uint32
	kdeContrastID uint32
	extEffectID   uint32
}

var (
	activeScanMu sync.Mutex
	activeScan   *registryScanState
	cstrMu       sync.Mutex
	cstrPool     = map[string][]byte{}
	pinnedTypes  [][]uintptr
	pinnedMsgs   [][]wlMessage
)

func cstr(s string) *byte {
	cstrMu.Lock()
	defer cstrMu.Unlock()
	if b, ok := cstrPool[s]; ok {
		return &b[0]
	}
	b := append([]byte(s), 0)
	cstrPool[s] = b
	return &b[0]
}

func goString(p *byte) string {
	if p == nil {
		return ""
	}
	var out []byte
	for i := uintptr(0); i < 256; i++ {
		ch := *(*byte)(unsafe.Pointer(uintptr(unsafe.Pointer(p)) + i))
		if ch == 0 {
			break
		}
		out = append(out, ch)
	}
	return string(out)
}

func ifacePtr(i *wlInterface) uintptr {
	return uintptr(unsafe.Pointer(i))
}

func pinTypes(ts ...uintptr) *uintptr {
	s := append([]uintptr(nil), ts...)
	pinnedTypes = append(pinnedTypes, s)
	return &s[0]
}

func pinMessages(ms ...wlMessage) (int32, *wlMessage) {
	if len(ms) == 0 {
		return 0, nil
	}
	s := append([]wlMessage(nil), ms...)
	pinnedMsgs = append(pinnedMsgs, s)
	return int32(len(s)), &s[0]
}

func tryBind(lib uintptr, fnPtr any, sym string) bool {
	addr, err := purego.Dlsym(lib, sym)
	if err != nil || addr == 0 {
		return false
	}
	purego.RegisterFunc(fnPtr, addr)
	return true
}

func loadBridge() {
	initOnce.Do(func() {
		libGTK, err := purego.Dlopen("libgtk-4.so.1", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil || libGTK == 0 {
			return
		}
		libGObj, err := purego.Dlopen("libgobject-2.0.so.0", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil || libGObj == 0 {
			libGObj = libGTK
		}
		if !tryBind(libGTK, &gdkDisplayGetDefault, "gdk_display_get_default") ||
			!tryBind(libGTK, &gtkWidgetGetNative, "gtk_widget_get_native") ||
			!tryBind(libGTK, &gtkWidgetGetFirstChild, "gtk_widget_get_first_child") ||
			!tryBind(libGTK, &gtkWidgetGetNextSibling, "gtk_widget_get_next_sibling") ||
			!tryBind(libGTK, &gtkWidgetQueueDraw, "gtk_widget_queue_draw") ||
			!tryBind(libGTK, &gtkWidgetAddCSSClass, "gtk_widget_add_css_class") ||
			!tryBind(libGTK, &gtkWidgetRemoveCSSClass, "gtk_widget_remove_css_class") ||
			!tryBind(libGTK, &gtkNativeGetSurface, "gtk_native_get_surface") ||
			!tryBind(libGTK, &gdkSurfaceGetDisplay, "gdk_surface_get_display") ||
			!tryBind(libGTK, &gdkSurfaceGetMapped, "gdk_surface_get_mapped") ||
			!tryBind(libGObj, &gTypeCheckInstanceIsA, "g_type_check_instance_is_a") ||
			!tryBind(libGObj, &gSignalConnectData, "g_signal_connect_data") ||
			!tryBind(libGObj, &gObjectUnref, "g_object_unref") {
			return
		}
		_ = tryBind(libGTK, &gtkCSSProviderNew, "gtk_css_provider_new")
		_ = tryBind(libGTK, &gtkCSSProviderLoadFromString, "gtk_css_provider_load_from_string")
		_ = tryBind(libGTK, &gtkStyleContextAddProviderForDisplay, "gtk_style_context_add_provider_for_display")
		_ = tryBind(libGTK, &gtkGraphicsOffloadGetType, "gtk_graphics_offload_get_type")
		_ = tryBind(libGTK, &gtkGraphicsOffloadSetBlackBg, "gtk_graphics_offload_set_black_background")
		_ = tryBind(libGTK, &gtkGraphicsOffloadSetEnabled, "gtk_graphics_offload_set_enabled")

		if libX11, err := purego.Dlopen("libX11.so.6", purego.RTLD_LAZY|purego.RTLD_LOCAL); err == nil && libX11 != 0 {
			hasX11 = tryBind(libGTK, &gdkX11DisplayGetType, "gdk_x11_display_get_type") &&
				tryBind(libGTK, &gdkX11GetXDisplay, "gdk_x11_display_get_xdisplay") &&
				tryBind(libGTK, &gdkX11GetSurfaceXID, "gdk_x11_surface_get_xid") &&
				tryBind(libX11, &xInternAtom, "XInternAtom") &&
				tryBind(libX11, &xChangeProperty, "XChangeProperty") &&
				tryBind(libX11, &xDeleteProperty, "XDeleteProperty") &&
				tryBind(libX11, &xFlush, "XFlush")
		}

		if libWL, err := purego.Dlopen("libwayland-client.so.0", purego.RTLD_LAZY|purego.RTLD_LOCAL); err == nil && libWL != 0 {
			regSym, e1 := purego.Dlsym(libWL, "wl_registry_interface")
			compSym, e2 := purego.Dlsym(libWL, "wl_compositor_interface")
			surfSym, e3 := purego.Dlsym(libWL, "wl_surface_interface")
			regnSym, e4 := purego.Dlsym(libWL, "wl_region_interface")
			if e1 == nil && e2 == nil && e3 == nil && e4 == nil && regSym != 0 && compSym != 0 && surfSym != 0 && regnSym != 0 {
				wlRegistryIface = regSym
				wlCompositorIface = compSym
				wlSurfaceIface = surfSym
				wlRegionIface = regnSym

				bindWL := func(fnPtr any, sym string) bool {
					return tryBind(purego.RTLD_DEFAULT, fnPtr, sym) || tryBind(libWL, fnPtr, sym)
				}

				_ = tryBind(libGTK, &gdkWaylandQueryRegistry, "gdk_wayland_display_query_registry")
				hasWayland = tryBind(libGTK, &gdkWaylandDisplayGetType, "gdk_wayland_display_get_type") &&
					tryBind(libGTK, &gdkWaylandGetWlDisplay, "gdk_wayland_display_get_wl_display") &&
					tryBind(libGTK, &gdkWaylandGetWlSurface, "gdk_wayland_surface_get_wl_surface") &&
					bindWL(&wlDisplayCreateQueue, "wl_display_create_queue") &&
					bindWL(&wlDisplayRoundtripQueue, "wl_display_roundtrip_queue") &&
					bindWL(&wlDisplayFlush, "wl_display_flush") &&
					bindWL(&wlEventQueueDestroy, "wl_event_queue_destroy") &&
					bindWL(&wlProxyCreateWrapper, "wl_proxy_create_wrapper") &&
					bindWL(&wlProxyWrapperDestroy, "wl_proxy_wrapper_destroy") &&
					bindWL(&wlProxySetQueue, "wl_proxy_set_queue") &&
					bindWL(&wlProxyDestroy, "wl_proxy_destroy") &&
					bindWL(&wlProxyGetVersion, "wl_proxy_get_version") &&
					bindWL(&wlProxyAddListener, "wl_proxy_add_listener") &&
					bindWL(&wlProxyMarshalArrayFlags, "wl_proxy_marshal_array_flags")
				if hasWayland {
					initWaylandInterfaces()
				}
			}
		}

		bridgeOK = hasWayland || hasX11 || gtkGraphicsOffloadGetType != nil
	})
}

// clearGTKGraphicsOffloadOpaqueBackdrop removes GTK 4.14+'s default solid black background
// (`GtkGraphicsOffload:black-background = TRUE`) and disables subsurface bypass so GSK composites
// translucent DMA-BUF pixels and `backdrop-filter: blur(...)` cleanly on the window surface.
func clearGTKGraphicsOffloadOpaqueBackdrop(widget uintptr, depth int) {
	if widget == 0 || depth > 8 || gtkGraphicsOffloadGetType == nil {
		return
	}
	offloadType := gtkGraphicsOffloadGetType()
	if offloadType != 0 && gTypeCheckInstanceIsA(widget, offloadType) {
		if gtkGraphicsOffloadSetBlackBg != nil {
			gtkGraphicsOffloadSetBlackBg(widget, false)
		}
		if gtkGraphicsOffloadSetEnabled != nil {
			gtkGraphicsOffloadSetEnabled(widget, gtkGraphicsOffloadDisabled)
		}
		gtkWidgetQueueDraw(widget)
	}
	for child := gtkWidgetGetFirstChild(widget); child != 0; child = gtkWidgetGetNextSibling(child) {
		clearGTKGraphicsOffloadOpaqueBackdrop(child, depth+1)
	}
}

// ensureGTKTransparentCSS installs a USER-priority (800) transparent background rule so desktop
// GTK4 themes like KDE Breeze-GTK cannot paint an opaque window backdrop behind MyGo's alpha surface.
func ensureGTKTransparentCSS(gdkDisplay uintptr) {
	gtkTransparentOnce.Do(func() {
		if gdkDisplay == 0 || gtkCSSProviderNew == nil || gtkCSSProviderLoadFromString == nil || gtkStyleContextAddProviderForDisplay == nil {
			return
		}
		provider := gtkCSSProviderNew()
		if provider == 0 {
			return
		}
		defer gObjectUnref(provider)
		gtkCSSProviderLoadFromString(provider, cstr(transparentOverrideCSS))
		gtkStyleContextAddProviderForDisplay(gdkDisplay, provider, gtkStyleProviderPriorityUser+1)
	})
}

func ensureGTKBackdropCSS(gdkDisplay uintptr) bool {
	gtkBackdropOnce.Do(func() {
		if gdkDisplay == 0 || gtkCSSProviderNew == nil || gtkCSSProviderLoadFromString == nil || gtkStyleContextAddProviderForDisplay == nil {
			return
		}
		provider := gtkCSSProviderNew()
		if provider == 0 {
			return
		}
		defer gObjectUnref(provider)

		cssParseErrCB = purego.NewCallback(func(_, _, _, _ uintptr) uintptr {
			cssParseErrCount.Add(1)
			return 0
		})
		cssParseErrCount.Store(0)
		gSignalConnectData(provider, cstr("parsing-error"), cssParseErrCB, 0, 0, 0)
		gtkCSSProviderLoadFromString(provider, cstr(blurStylesheet))
		if cssParseErrCount.Load() == 0 {
			gtkStyleContextAddProviderForDisplay(gdkDisplay, provider, gtkStyleProviderPriorityUser)
			gtkNativeBackdropOK = true
		}
	})
	return gtkNativeBackdropOK
}

func initWaylandInterfaces() {
	kbCount, kbMethods := pinMessages(
		wlMessage{name: cstr("commit"), signature: cstr(""), types: pinTypes(0)},
		wlMessage{name: cstr("set_region"), signature: cstr("?o"), types: pinTypes(wlRegionIface)},
		wlMessage{name: cstr("release"), signature: cstr(""), types: pinTypes(0)},
	)
	kdeBlurIface = wlInterface{
		name:        cstr("org_kde_kwin_blur"),
		version:     1,
		methodCount: kbCount,
		methods:     kbMethods,
	}

	kbmCount, kbmMethods := pinMessages(
		wlMessage{name: cstr("create"), signature: cstr("no"), types: pinTypes(ifacePtr(&kdeBlurIface), wlSurfaceIface)},
		wlMessage{name: cstr("unset"), signature: cstr("o"), types: pinTypes(wlSurfaceIface)},
	)
	kdeBlurMgrIface = wlInterface{
		name:        cstr("org_kde_kwin_blur_manager"),
		version:     1,
		methodCount: kbmCount,
		methods:     kbmMethods,
	}

	kcCount, kcMethods := pinMessages(
		wlMessage{name: cstr("commit"), signature: cstr(""), types: pinTypes(0)},
		wlMessage{name: cstr("set_region"), signature: cstr("?o"), types: pinTypes(wlRegionIface)},
		wlMessage{name: cstr("set_contrast"), signature: cstr("f"), types: pinTypes(0)},
		wlMessage{name: cstr("set_intensity"), signature: cstr("f"), types: pinTypes(0)},
		wlMessage{name: cstr("set_saturation"), signature: cstr("f"), types: pinTypes(0)},
		wlMessage{name: cstr("release"), signature: cstr(""), types: pinTypes(0)},
	)
	kdeContrastIface = wlInterface{
		name:        cstr("org_kde_kwin_contrast"),
		version:     1,
		methodCount: kcCount,
		methods:     kcMethods,
	}

	kcmCount, kcmMethods := pinMessages(
		wlMessage{name: cstr("create"), signature: cstr("no"), types: pinTypes(ifacePtr(&kdeContrastIface), wlSurfaceIface)},
		wlMessage{name: cstr("unset"), signature: cstr("o"), types: pinTypes(wlSurfaceIface)},
	)
	kdeContrastMgrIface = wlInterface{
		name:        cstr("org_kde_kwin_contrast_manager"),
		version:     1,
		methodCount: kcmCount,
		methods:     kcmMethods,
	}

	ebsCount, ebsMethods := pinMessages(
		wlMessage{name: cstr("destroy"), signature: cstr(""), types: pinTypes(0)},
		wlMessage{name: cstr("set_blur_region"), signature: cstr("?o"), types: pinTypes(wlRegionIface)},
	)
	extEffectSurfIface = wlInterface{
		name:        cstr("ext_background_effect_surface_v1"),
		version:     1,
		methodCount: ebsCount,
		methods:     ebsMethods,
	}

	ebmCount, ebmMethods := pinMessages(
		wlMessage{name: cstr("destroy"), signature: cstr(""), types: pinTypes(0)},
		wlMessage{name: cstr("get_background_effect"), signature: cstr("no"), types: pinTypes(ifacePtr(&extEffectSurfIface), wlSurfaceIface)},
	)
	ebmEvCount, ebmEvents := pinMessages(
		wlMessage{name: cstr("capabilities"), signature: cstr("u"), types: pinTypes(0)},
	)
	extEffectMgrIface = wlInterface{
		name:        cstr("ext_background_effect_manager_v1"),
		version:     1,
		methodCount: ebmCount,
		methods:     ebmMethods,
		eventCount:  ebmEvCount,
		events:      ebmEvents,
	}

	registryListener[0] = purego.NewCallback(func(_ uintptr, _ uintptr, name uint32, ifacePtr *byte, version uint32) uintptr {
		activeScanMu.Lock()
		st := activeScan
		activeScanMu.Unlock()
		if st == nil {
			return 0
		}
		switch goString(ifacePtr) {
		case "wl_compositor":
			st.compositorID = name
			st.compositorVer = min(version, 4)
		case "org_kde_kwin_blur_manager":
			st.kdeBlurID = name
		case "org_kde_kwin_contrast_manager":
			st.kdeContrastID = name
		case "ext_background_effect_manager_v1":
			st.extEffectID = name
		}
		return 0
	})
	registryListener[1] = purego.NewCallback(func(_ uintptr, _ uintptr, _ uint32) uintptr {
		return 0
	})
}

func ensureWaylandGlobalsLocked(gdkDisplay, wlDisplay uintptr, allowRawExtEffect bool) {
	if wlInitedDisplay == wlDisplay {
		return
	}
	wlInitedDisplay = wlDisplay
	wlCompositorObj, kdeBlurMgrObj, kdeContrastMgrObj, extEffectMgrObj = 0, 0, 0, 0

	if gdkWaylandQueryRegistry != nil {
		hasKDE := gdkWaylandQueryRegistry(gdkDisplay, cstr("org_kde_kwin_blur_manager"))
		hasExt := allowRawExtEffect && gdkWaylandQueryRegistry(gdkDisplay, cstr("ext_background_effect_manager_v1"))
		if !hasKDE && !hasExt {
			return
		}
	}

	queue := wlDisplayCreateQueue(wlDisplay)
	if queue == 0 {
		return
	}
	defer wlEventQueueDestroy(queue)

	wrapper := wlProxyCreateWrapper(wlDisplay)
	if wrapper == 0 {
		return
	}
	defer wlProxyWrapperDestroy(wrapper)
	wlProxySetQueue(wrapper, queue)

	var regArgs [1]wlArgument
	registry := wlProxyMarshalArrayFlags(wrapper, 1, wlRegistryIface, wlProxyGetVersion(wlDisplay), 0, &regArgs[0])
	if registry == 0 {
		return
	}
	defer wlProxyDestroy(registry)

	scan := &registryScanState{}
	activeScanMu.Lock()
	activeScan = scan
	activeScanMu.Unlock()

	wlProxyAddListener(registry, unsafe.Pointer(&registryListener[0]), 0)
	wlDisplayRoundtripQueue(wlDisplay, queue)

	activeScanMu.Lock()
	activeScan = nil
	activeScanMu.Unlock()

	wlProxySetQueue(registry, 0)

	bindGlobal := func(name uint32, ifaceName *byte, ifaceAddr uintptr, ver uint32) uintptr {
		if name == 0 {
			return 0
		}
		var args [4]wlArgument
		args[0].val = uintptr(name)
		args[1].val = uintptr(unsafe.Pointer(ifaceName))
		args[2].val = uintptr(ver)
		args[3].val = 0
		return wlProxyMarshalArrayFlags(registry, 0, ifaceAddr, ver, 0, &args[0])
	}

	if scan.kdeBlurID != 0 {
		kdeBlurMgrObj = bindGlobal(scan.kdeBlurID, kdeBlurMgrIface.name, ifacePtr(&kdeBlurMgrIface), 1)
	} else if allowRawExtEffect && scan.extEffectID != 0 {
		if scan.compositorID != 0 {
			wlCompositorObj = bindGlobal(scan.compositorID, cstr("wl_compositor"), wlCompositorIface, max(1, scan.compositorVer))
		}
		extEffectMgrObj = bindGlobal(scan.extEffectID, extEffectMgrIface.name, ifacePtr(&extEffectMgrIface), 1)
		if extEffectMgrObj != 0 {
			wlProxyAddListener(extEffectMgrObj, unsafe.Pointer(&registryListener[1]), 0)
		}
	}
	if scan.kdeContrastID != 0 {
		kdeContrastMgrObj = bindGlobal(scan.kdeContrastID, kdeContrastMgrIface.name, ifacePtr(&kdeContrastMgrIface), 1)
	}
}

func applyWaylandSurfaceBlur(gtkWin, gdkDisplay, wlDisplay, gdkSurface, wlSurface uintptr, enabled bool, style string) {
	nativeBackdrop := ensureGTKBackdropCSS(gdkDisplay)
	if nativeBackdrop {
		cls := cstr(blurCSSClassName)
		if enabled {
			gtkWidgetAddCSSClass(gtkWin, cls)
		} else {
			gtkWidgetRemoveCSSClass(gtkWin, cls)
		}
		gtkWidgetQueueDraw(gtkWin)
	}

	wlStateMu.Lock()
	defer wlStateMu.Unlock()

	ensureWaylandGlobalsLocked(gdkDisplay, wlDisplay, !nativeBackdrop)
	if kdeBlurMgrObj == 0 && extEffectMgrObj == 0 {
		return
	}

	prev, hadPrev := surfaceEffects[gdkSurface]
	if enabled && hadPrev && prev.wlSurface == wlSurface && prev.style == style && (prev.kdeBlur != 0 || prev.extBlur != 0) {
		return
	}

	if hadPrev {
		if prev.kdeBlur != 0 {
			if kdeBlurMgrObj != 0 && prev.wlSurface == wlSurface {
				var unsetArgs [1]wlArgument
				unsetArgs[0].val = wlSurface
				wlProxyMarshalArrayFlags(kdeBlurMgrObj, 1, 0, 1, 0, &unsetArgs[0])
			}
			wlProxyMarshalArrayFlags(prev.kdeBlur, 2, 0, 1, wlMarshalFlagDestroy, nil)
		}
		if prev.kdeContrast != 0 {
			if kdeContrastMgrObj != 0 && prev.wlSurface == wlSurface {
				var unsetArgs [1]wlArgument
				unsetArgs[0].val = wlSurface
				wlProxyMarshalArrayFlags(kdeContrastMgrObj, 1, 0, 1, 0, &unsetArgs[0])
			}
			wlProxyMarshalArrayFlags(prev.kdeContrast, 5, 0, 1, wlMarshalFlagDestroy, nil)
		}
		if prev.extBlur != 0 {
			wlProxyMarshalArrayFlags(prev.extBlur, 0, 0, 1, wlMarshalFlagDestroy, nil)
		}
		delete(surfaceEffects, gdkSurface)
	}

	if !enabled {
		gtkWidgetQueueDraw(gtkWin)
		wlDisplayFlush(wlDisplay)
		return
	}

	var handle surfaceBlurHandle
	handle.wlSurface = wlSurface
	handle.style = style

	if kdeBlurMgrObj != 0 {
		var createArgs [2]wlArgument
		createArgs[0].val = 0
		createArgs[1].val = wlSurface
		blurObj := wlProxyMarshalArrayFlags(kdeBlurMgrObj, 0, ifacePtr(&kdeBlurIface), 1, 0, &createArgs[0])
		if blurObj != 0 {
			var setArgs [1]wlArgument
			setArgs[0].val = 0
			wlProxyMarshalArrayFlags(blurObj, 1, 0, 1, 0, &setArgs[0])
			wlProxyMarshalArrayFlags(blurObj, 0, 0, 1, 0, nil)
			handle.kdeBlur = blurObj
		}
	} else if extEffectMgrObj != 0 && wlCompositorObj != 0 {
		var regArgs [1]wlArgument
		region := wlProxyMarshalArrayFlags(wlCompositorObj, 1, wlRegionIface, wlProxyGetVersion(wlCompositorObj), 0, &regArgs[0])
		if region != 0 {
			var addArgs [4]wlArgument
			addArgs[0].val = 0
			addArgs[1].val = 0
			addArgs[2].val = 32767
			addArgs[3].val = 32767
			wlProxyMarshalArrayFlags(region, 1, 0, wlProxyGetVersion(region), 0, &addArgs[0])

			var createArgs [2]wlArgument
			createArgs[0].val = 0
			createArgs[1].val = wlSurface
			effectObj := wlProxyMarshalArrayFlags(extEffectMgrObj, 1, ifacePtr(&extEffectSurfIface), 1, 0, &createArgs[0])
			if effectObj != 0 {
				var setArgs [1]wlArgument
				setArgs[0].val = region
				wlProxyMarshalArrayFlags(effectObj, 1, 0, 1, 0, &setArgs[0])
				handle.extBlur = effectObj
			}
			wlProxyMarshalArrayFlags(region, 0, 0, wlProxyGetVersion(region), wlMarshalFlagDestroy, nil)
		}
	}

	if kdeContrastMgrObj != 0 {
		var createArgs [2]wlArgument
		createArgs[0].val = 0
		createArgs[1].val = wlSurface
		contrastObj := wlProxyMarshalArrayFlags(kdeContrastMgrObj, 0, ifacePtr(&kdeContrastIface), 1, 0, &createArgs[0])
		if contrastObj != 0 {
			var setReg [1]wlArgument
			setReg[0].val = 0
			wlProxyMarshalArrayFlags(contrastObj, 1, 0, 1, 0, &setReg[0])
			contrast, intensity, saturation := kwinContrastParams(style)
			var cArg, iArg, sArg [1]wlArgument
			cArg[0].val = uintptr(int32(math.Round(contrast * 256.0)))
			iArg[0].val = uintptr(int32(math.Round(intensity * 256.0)))
			sArg[0].val = uintptr(int32(math.Round(saturation * 256.0)))
			wlProxyMarshalArrayFlags(contrastObj, 2, 0, 1, 0, &cArg[0])
			wlProxyMarshalArrayFlags(contrastObj, 3, 0, 1, 0, &iArg[0])
			wlProxyMarshalArrayFlags(contrastObj, 4, 0, 1, 0, &sArg[0])
			wlProxyMarshalArrayFlags(contrastObj, 0, 0, 1, 0, nil)
			handle.kdeContrast = contrastObj
		}
	}

	if handle.kdeBlur != 0 || handle.kdeContrast != 0 || handle.extBlur != 0 {
		surfaceEffects[gdkSurface] = handle
	}
	gtkWidgetQueueDraw(gtkWin)
	wlDisplayFlush(wlDisplay)
}

func kwinContrastParams(style string) (contrast, intensity, saturation float64) {
	if style == "liquid-glass" {
		// Apple Liquid Glass: higher optical clarity, specular brightness, and chroma vibrancy.
		return 1.28, 1.24, 1.88
	}
	// Standard KDE Plasma Breeze frosted glass.
	return 1.18, 1.15, 1.55
}

var (
	x11AtomMu       sync.Mutex
	x11CachedDpy    uintptr
	x11AtomBlur     uintptr
	x11AtomContrast uintptr
	x11AtomCardinal uintptr

	blurGenMu sync.Mutex
	blurGen   = map[*mygo.Window]uint64{}
)

// kwinContrastMatrixWords computes KWin's ContrastEffect 4x4 colorMatrix (cont * sat * int)
// packed as 16 Xlib 32-bit property elements (uintptr per element on 64-bit Linux).
func kwinContrastMatrixWords(contrast, intensity, saturation float64) [16]uintptr {
	rval := (1.0 - saturation) * 0.2126
	gval := (1.0 - saturation) * 0.7152
	bval := (1.0 - saturation) * 0.0722
	sat := [4][4]float64{
		{rval + saturation, rval, rval, 0},
		{gval, gval + saturation, gval, 0},
		{bval, bval, bval + saturation, 0},
		{0, 0, 0, 1},
	}
	intM := [4][4]float64{
		{intensity, 0, 0, 0},
		{0, intensity, 0, 0},
		{0, 0, intensity, 0},
		{0, 0, 0, 1},
	}
	transl := (1.0 - contrast) / 2.0
	cont := [4][4]float64{
		{contrast, 0, 0, 0},
		{0, contrast, 0, 0},
		{0, 0, contrast, 0},
		{transl, transl, transl, 1},
	}
	mul := func(a, b [4][4]float64) [4][4]float64 {
		var out [4][4]float64
		for r := 0; r < 4; r++ {
			for c := 0; c < 4; c++ {
				for k := 0; k < 4; k++ {
					out[r][c] += a[r][k] * b[k][c]
				}
			}
		}
		return out
	}
	m := mul(mul(cont, sat), intM)
	var words [16]uintptr
	for r := 0; r < 4; r++ {
		for c := 0; c < 4; c++ {
			words[r*4+c] = uintptr(math.Float32bits(float32(m[r][c])))
		}
	}
	return words
}

func applyX11Blur(gdkDisplay, gdkSurface uintptr, enabled bool, style string) {
	xDpy := gdkX11GetXDisplay(gdkDisplay)
	xid := gdkX11GetSurfaceXID(gdkSurface)
	if xDpy == 0 || xid == 0 {
		return
	}
	x11AtomMu.Lock()
	if x11CachedDpy != xDpy || x11AtomBlur == 0 || x11AtomContrast == 0 || x11AtomCardinal == 0 {
		x11AtomBlur = xInternAtom(xDpy, cstr("_KDE_NET_WM_BLUR_BEHIND_REGION"), 0)
		x11AtomContrast = xInternAtom(xDpy, cstr("_KDE_NET_WM_BACKGROUND_CONTRAST_REGION"), 0)
		x11AtomCardinal = xInternAtom(xDpy, cstr("CARDINAL"), 0)
		x11CachedDpy = xDpy
	}
	atomBlur, atomContrast, atomCardinal := x11AtomBlur, x11AtomContrast, x11AtomCardinal
	x11AtomMu.Unlock()
	if atomBlur == 0 || atomCardinal == 0 {
		return
	}
	if enabled {
		// In KWin's BlurEffect & KF6WindowSystemX11Plugin, setting _KDE_NET_WM_BLUR_BEHIND_REGION
		// with 0 cardinals (nelements = 0) blurs the ENTIRE window dynamically across resizes.
		var dummy uintptr
		xChangeProperty(xDpy, xid, atomBlur, atomCardinal, 32, 0, unsafe.Pointer(&dummy), 0)
		// Pair with KWin's BackgroundContrastEffect (empty region + 16-float colorMatrix)
		// for crisp, vibrant Plasma-grade frosted glass rather than a flat muddy blur.
		if atomContrast != 0 {
			cVal, iVal, sVal := kwinContrastParams(style)
			words := kwinContrastMatrixWords(cVal, iVal, sVal)
			xChangeProperty(xDpy, xid, atomContrast, atomContrast, 32, 0, unsafe.Pointer(&words[0]), 16)
		}
	} else {
		xDeleteProperty(xDpy, xid, atomBlur)
		if atomContrast != 0 {
			xDeleteProperty(xDpy, xid, atomContrast)
		}
	}
	xFlush(xDpy)
}

func tryApplyNow(win *mygo.Window, enabled bool, style string) bool {
	if win == nil || win.IsDestroyed() {
		return true
	}
	gtkWin := win.NativeHandle()
	if gtkWin == 0 {
		return false
	}

	// Always clear GtkGraphicsOffload's opaque black-background and override opaque GTK themes (e.g. Breeze-GTK)!
	clearGTKGraphicsOffloadOpaqueBackdrop(gtkWin, 0)
	if gdkDefault := gdkDisplayGetDefault(); gdkDefault != 0 {
		ensureGTKTransparentCSS(gdkDefault)
	}

	// On Wayland GTK 4.18+/4.20+, apply native CSS backdrop-filter immediately even before map.
	if gdkDefault := gdkDisplayGetDefault(); gdkDefault != 0 && hasWayland && gTypeCheckInstanceIsA(gdkDefault, gdkWaylandDisplayGetType()) {
		if ensureGTKBackdropCSS(gdkDefault) {
			cls := cstr(blurCSSClassName)
			if enabled {
				gtkWidgetAddCSSClass(gtkWin, cls)
			} else {
				gtkWidgetRemoveCSSClass(gtkWin, cls)
			}
			gtkWidgetQueueDraw(gtkWin)
		}
	}

	native := gtkWidgetGetNative(gtkWin)
	if native == 0 {
		return false
	}
	gdkSurface := gtkNativeGetSurface(native)
	if gdkSurface == 0 || !gdkSurfaceGetMapped(gdkSurface) {
		return false
	}
	gdkDisplay := gdkSurfaceGetDisplay(gdkSurface)
	if gdkDisplay == 0 {
		return false
	}
	if hasWayland && gTypeCheckInstanceIsA(gdkDisplay, gdkWaylandDisplayGetType()) {
		wlDisplay := gdkWaylandGetWlDisplay(gdkDisplay)
		wlSurface := gdkWaylandGetWlSurface(gdkSurface)
		if wlDisplay != 0 && wlSurface != 0 {
			applyWaylandSurfaceBlur(gtkWin, gdkDisplay, wlDisplay, gdkSurface, wlSurface, enabled, style)
			return true
		}
		return false
	}
	if hasX11 && gTypeCheckInstanceIsA(gdkDisplay, gdkX11DisplayGetType()) {
		applyX11Blur(gdkDisplay, gdkSurface, enabled, style)
		gtkWidgetQueueDraw(gtkWin)
		return true
	}
	return true
}

// ApplyWindowBlur enables or disables OS compositor Gaussian background blur on win
// and clears any opaque toolkit subsurface backdrop. Hidden windows are skipped when called
// from settings toggles because AttachBlurLifecycle applies blur automatically on OnShow.
func ApplyWindowBlur(win *mygo.Window, enabled bool, style string) {
	applyWindowBlur(win, enabled, style, false)
}

func applyWindowBlur(win *mygo.Window, enabled bool, style string, fromShow bool) {
	if win == nil || win.IsDestroyed() {
		return
	}
	if !fromShow && !win.IsVisible() {
		return
	}
	loadBridge()
	if !bridgeOK {
		return
	}
	blurGenMu.Lock()
	blurGen[win]++
	gen := blurGen[win]
	blurGenMu.Unlock()

	maxTries := 8
	if fromShow {
		maxTries = 15
	}
	var attempt func(tries int)
	attempt = func(tries int) {
		blurGenMu.Lock()
		cur := blurGen[win]
		blurGenMu.Unlock()
		if cur != gen || win.IsDestroyed() {
			return
		}
		if !fromShow && !win.IsVisible() {
			return
		}
		win.Update(func() {
			blurGenMu.Lock()
			stillCurrent := blurGen[win] == gen
			blurGenMu.Unlock()
			if !stillCurrent || win.IsDestroyed() {
				return
			}
			if !fromShow && !win.IsVisible() {
				return
			}
			if tryApplyNow(win, enabled, style) || tries <= 0 {
				return
			}
			time.AfterFunc(40*time.Millisecond, func() { attempt(tries - 1) })
		})
	}
	attempt(maxTries)
}

// AttachBlurLifecycle automatically applies compositor Gaussian blur and transparent
// GtkGraphicsOffload configuration whenever win is shown.
func AttachBlurLifecycle(win *mygo.Window, getState func() (bool, string)) {
	if win == nil {
		return
	}
	win.OnShow(func() {
		enabled, style := getState()
		applyWindowBlur(win, enabled, style, true)
	})
	if win.IsVisible() {
		enabled, style := getState()
		applyWindowBlur(win, enabled, style, true)
	}
}
