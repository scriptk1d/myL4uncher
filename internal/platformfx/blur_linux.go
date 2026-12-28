//go:build linux && !android && (amd64 || arm64)

package platformfx

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo"
	"golang.org/x/sys/unix"
)

var linuxRuntimeOnce sync.Once

// virtualOrDisplayOnlyDRMDrivers lists virtualized or display-only Linux DRM drivers
// that expose /sys/class/drm/renderD* without a hardware Vulkan physical device.
var virtualOrDisplayOnlyDRMDrivers = map[string]bool{
	"simpledrm":          true,
	"simple-framebuffer": true,
	"bochs":              true,
	"bochs-drm":          true,
	"cirrus":             true,
	"cirrus-qemu":        true,
	"vboxvideo":          true,
	"vmwgfx":             true,
	"virtio_gpu":         true,
	"virtio-pci":         true,
	"qxl":                true,
	"hyperv_drm":         true,
	"xen_drm_front":      true,
	"ast":                true,
	"mgag200":            true,
	"udl":                true,
	"vkms":               true,
	"evdi":               true,
}

// PrepareLinuxRuntime runs before mygo.App.Run. On real hardware Vulkan GPUs it leaves
// GSK_RENDERER, GDK_DISABLE, and GDK_BACKEND untouched so MyGo's official Linux backend
// (chooseRenderer + preloadLayerShell + Vulkan DMA-BUF zero-copy compositor) runs unmodified.
// Only on virtualized VMs without a hardware Vulkan ICD does it select Cairo + disable GL/Vulkan.
func gdkWaylandDisablesExtBgEffect(envVal string) bool {
	for _, part := range strings.Split(envVal, ",") {
		tok := strings.TrimSpace(part)
		if tok == "ext_background_effect_manager_v1" || tok == "all" {
			return true
		}
	}
	return false
}

// ensureGDKWaylandDisableExtBgEffect prevents GTK 4.23+ (GNOME/gtk!10145) from
// binding ext_background_effect_manager_v1 and creating its own empty per-surface
// ext_background_effect_surface_v1 object before our bridge binds it. Per the
// ext-background-effect-v1 spec, creating two effect objects for the same wl_surface
// triggers a fatal background_effect_exists protocol error ("Lost connection to
// Wayland compositor") on KWin 6.7+ and other compliant compositors.
func ensureGDKWaylandDisableExtBgEffect() {
	cur := strings.TrimSpace(os.Getenv("GDK_WAYLAND_DISABLE"))
	if gdkWaylandDisablesExtBgEffect(cur) {
		return
	}
	if cur == "" {
		_ = os.Setenv("GDK_WAYLAND_DISABLE", "ext_background_effect_manager_v1")
		return
	}
	_ = os.Setenv("GDK_WAYLAND_DISABLE", cur+",ext_background_effect_manager_v1")
}

func PrepareLinuxRuntime() {
	linuxRuntimeOnce.Do(func() {
		ensureUserDesktopEntry()
		ensureGDKWaylandDisableExtBgEffect()
		if os.Getenv("GSK_RENDERER") == "" && os.Getenv("GDK_DISABLE") == "" && os.Getenv("GDK_DEBUG") == "" {
			if !hasHardwareVulkanCapableGPU() {
				_ = os.Setenv("GSK_RENDERER", "cairo")
				_ = os.Setenv("GDK_DISABLE", "gl,vulkan")
			}
		}
		installLinuxGTKStderrWarningFilter()
	})
}

// VibrancyForStyle maps the user's blur toggle and material choice to MyGo's official Vibrancy enum.

// UseFixedPanelCanvas reports whether the active Linux session runs on Wayland, where xdg_toplevel
// and unanchored surfaces recenter on resize unless the OS surface keeps a fixed canvas height
// paired with dynamic wl_region input and blur clipping.
func UseFixedPanelCanvas() bool {
	if backend := strings.ToLower(strings.TrimSpace(os.Getenv("GDK_BACKEND"))); backend != "" {
		if strings.HasPrefix(backend, "x11") {
			return false
		}
		if strings.HasPrefix(backend, "wayland") {
			return true
		}
	}
	return os.Getenv("WAYLAND_DISPLAY") != "" || strings.EqualFold(os.Getenv("XDG_SESSION_TYPE"), "wayland")
}

func VibrancyForStyle(enabled bool, style string) mygo.Vibrancy {
	if !enabled {
		return mygo.VibrancyNone
	}
	if style == "liquid-glass" {
		return mygo.VibrancyGlass
	}
	return mygo.VibrancyHUD
}

// --- Pure-Go Linux Wayland (KWin / ext-background-effect-v1) & X11 Compositor Blur Bridge ---
//
// Supports both full-window blur (`Settings`, `Super Panel`, `Detached` windows) and top-anchored
// sub-surface region blur (`panelWin` fixed-height canvas, where only `(0, 0, widthDIP, heightDIP)`
// is blurred so the launcher input bar never shifts vertically on Wayland compositors).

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

type blurRegion struct {
	w int
	h int
}

const (
	wlMarshalFlagDestroy = 1 << 0
	gConnectAfter        = 1 << 0
)

var (
	bridgeOnce   sync.Once
	bridgeOK     bool
	wlClientOnce sync.Once
	wlClientOK   bool

	gtkGetMajorVersion           func() uint32
	gtkGetMinorVersion           func() uint32
	gtkWidgetGetNative           func(widget uintptr) uintptr
	gtkWidgetGetFirstChild       func(widget uintptr) uintptr
	gtkWidgetGetNextSibling      func(widget uintptr) uintptr
	gtkWidgetQueueDraw           func(widget uintptr)
	gtkGraphicsOffloadGetType    func() uintptr
	gtkGraphicsOffloadSetBlackBg func(offload uintptr, val bool)
	gtkNativeGetSurface          func(native uintptr) uintptr
	gdkSurfaceGetDisplay         func(surface uintptr) uintptr
	gdkSurfaceGetMapped          func(surface uintptr) bool
	gdkSurfaceGetWidth           func(surface uintptr) int32
	gdkSurfaceGetScaleFactor     func(surface uintptr) int32
	gTypeCheckInstanceIsA        func(inst, typ uintptr) bool
	gSignalConnectData           func(inst uintptr, sig *byte, cb, data, destroy uintptr, flags int32) uint64

	hasWayland                bool
	gdkWaylandDisplayGetType  func() uintptr
	gdkWaylandGetWlDisplay    func(display uintptr) uintptr
	gdkWaylandGetWlSurface    func(surface uintptr) uintptr
	gdkWaylandQueryRegistry   func(display uintptr, global *byte) bool
	gdkWaylandForceNextCommit func(surface uintptr)

	hasX11               bool
	gdkX11DisplayGetType func() uintptr
	gdkX11GetXDisplay    func(display uintptr) uintptr
	gdkX11GetSurfaceXID  func(surface uintptr) uintptr
	xInternAtom          func(dpy uintptr, name *byte, onlyIfExists int32) uintptr
	xChangeProperty      func(dpy, win, prop, typ uintptr, format, mode int32, data unsafe.Pointer, nelements int32) int32
	xDeleteProperty      func(dpy, win, prop uintptr) int32
	xFlush               func(dpy uintptr) int32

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
	extEffectMgrIface   wlInterface
	extEffectSurfIface  wlInterface

	registryListener [2]uintptr
	cbGtkWinMap      uintptr
	cbGtkWinUnmap    uintptr
	cbGtkWinDestroy  uintptr

	wlStateMu         sync.Mutex
	wlInitedDisplay   uintptr
	wlCompositorObj   uintptr
	kdeBlurMgrObj     uintptr
	kdeContrastMgrObj uintptr
	extEffectMgrObj   uintptr
	surfaceEffects    = map[uintptr]surfaceBlurHandle{}

	winTrackMu       sync.Mutex
	hookedGtkWins    = map[uintptr]bool{}
	desiredWinBlur   = map[uintptr]bool{}
	desiredWinRegion = map[uintptr]blurRegion{}
	mappedWinAt      = map[uintptr]time.Time{}
)

type surfaceBlurHandle struct {
	wlDisplay uintptr
	wlSurface uintptr
	kdeBlur   uintptr
	extBlur   uintptr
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

	cstrMu      sync.Mutex
	cstrPool    = map[string][]byte{}
	pinnedTypes [][]uintptr
	pinnedMsgs  [][]wlMessage

	x11AtomMu       sync.Mutex
	x11CachedDpy    uintptr
	x11AtomBlur     uintptr
	x11AtomContrast uintptr
	x11AtomCardinal uintptr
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

func loadWaylandClientSymbols() bool {
	wlClientOnce.Do(func() {
		libWL, err := purego.Dlopen("libwayland-client.so.0", purego.RTLD_LAZY|purego.RTLD_LOCAL)
		if err != nil || libWL == 0 {
			return
		}
		regSym, e1 := purego.Dlsym(libWL, "wl_registry_interface")
		compSym, e2 := purego.Dlsym(libWL, "wl_compositor_interface")
		surfSym, e3 := purego.Dlsym(libWL, "wl_surface_interface")
		regnSym, e4 := purego.Dlsym(libWL, "wl_region_interface")
		if e1 != nil || e2 != nil || e3 != nil || e4 != nil || regSym == 0 || compSym == 0 || surfSym == 0 || regnSym == 0 {
			return
		}
		wlRegistryIface = regSym
		wlCompositorIface = compSym
		wlSurfaceIface = surfSym
		wlRegionIface = regnSym

		bindWL := func(fnPtr any, sym string) bool {
			return tryBind(purego.RTLD_DEFAULT, fnPtr, sym) || tryBind(libWL, fnPtr, sym)
		}

		wlClientOK = bindWL(&wlDisplayCreateQueue, "wl_display_create_queue") &&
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
		if wlClientOK {
			initWaylandInterfaces()
		}
	})
	return wlClientOK
}

func loadBlurBridge() {
	bridgeOnce.Do(func() {
		libGTK, err := purego.Dlopen("libgtk-4.so.1", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil || libGTK == 0 {
			return
		}
		libGObj, err := purego.Dlopen("libgobject-2.0.so.0", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil || libGObj == 0 {
			libGObj = libGTK
		}
		if !tryBind(libGTK, &gtkWidgetGetNative, "gtk_widget_get_native") ||
			!tryBind(libGTK, &gtkWidgetGetFirstChild, "gtk_widget_get_first_child") ||
			!tryBind(libGTK, &gtkWidgetGetNextSibling, "gtk_widget_get_next_sibling") ||
			!tryBind(libGTK, &gtkWidgetQueueDraw, "gtk_widget_queue_draw") ||
			!tryBind(libGTK, &gtkNativeGetSurface, "gtk_native_get_surface") ||
			!tryBind(libGTK, &gdkSurfaceGetDisplay, "gdk_surface_get_display") ||
			!tryBind(libGTK, &gdkSurfaceGetMapped, "gdk_surface_get_mapped") ||
			!tryBind(libGTK, &gdkSurfaceGetWidth, "gdk_surface_get_width") ||
			!tryBind(libGObj, &gTypeCheckInstanceIsA, "g_type_check_instance_is_a") ||
			!tryBind(libGObj, &gSignalConnectData, "g_signal_connect_data") {
			return
		}
		_ = tryBind(libGTK, &gtkGetMajorVersion, "gtk_get_major_version")
		_ = tryBind(libGTK, &gtkGetMinorVersion, "gtk_get_minor_version")
		_ = tryBind(libGTK, &gdkSurfaceGetScaleFactor, "gdk_surface_get_scale_factor")
		_ = tryBind(libGTK, &gtkGraphicsOffloadGetType, "gtk_graphics_offload_get_type")
		_ = tryBind(libGTK, &gtkGraphicsOffloadSetBlackBg, "gtk_graphics_offload_set_black_background")

		if libX11, err := purego.Dlopen("libX11.so.6", purego.RTLD_LAZY|purego.RTLD_LOCAL); err == nil && libX11 != 0 {
			hasX11 = tryBind(libGTK, &gdkX11DisplayGetType, "gdk_x11_display_get_type") &&
				tryBind(libGTK, &gdkX11GetXDisplay, "gdk_x11_display_get_xdisplay") &&
				tryBind(libGTK, &gdkX11GetSurfaceXID, "gdk_x11_surface_get_xid") &&
				tryBind(libX11, &xInternAtom, "XInternAtom") &&
				tryBind(libX11, &xChangeProperty, "XChangeProperty") &&
				tryBind(libX11, &xDeleteProperty, "XDeleteProperty") &&
				tryBind(libX11, &xFlush, "XFlush")
		}

		if loadWaylandClientSymbols() {
			_ = tryBind(libGTK, &gdkWaylandQueryRegistry, "gdk_wayland_display_query_registry")
			_ = tryBind(libGTK, &gdkWaylandForceNextCommit, "gdk_wayland_surface_force_next_commit")
			hasWayland = tryBind(libGTK, &gdkWaylandDisplayGetType, "gdk_wayland_display_get_type") &&
				tryBind(libGTK, &gdkWaylandGetWlDisplay, "gdk_wayland_display_get_wl_display") &&
				tryBind(libGTK, &gdkWaylandGetWlSurface, "gdk_wayland_surface_get_wl_surface")
		}

		cbGtkWinMap = purego.NewCallback(func(gtkWin, _ uintptr) uintptr {
			winTrackMu.Lock()
			mappedWinAt[gtkWin] = time.Now()
			enabled, ok := desiredWinBlur[gtkWin]
			reg := desiredWinRegion[gtkWin]
			winTrackMu.Unlock()
			if ok {
				applyGtkWindowBlurOnMain(gtkWin, enabled, reg, false)
			}
			return 0
		})
		cbGtkWinUnmap = purego.NewCallback(func(gtkWin, _ uintptr) uintptr {
			winTrackMu.Lock()
			delete(mappedWinAt, gtkWin)
			winTrackMu.Unlock()
			releaseGtkWindowBlurOnMain(gtkWin)
			return 0
		})
		cbGtkWinDestroy = purego.NewCallback(func(gtkWin, _ uintptr) uintptr {
			releaseGtkWindowBlurOnMain(gtkWin)
			winTrackMu.Lock()
			delete(hookedGtkWins, gtkWin)
			delete(desiredWinBlur, gtkWin)
			delete(desiredWinRegion, gtkWin)
			delete(mappedWinAt, gtkWin)
			winTrackMu.Unlock()
			return 0
		})

		bridgeOK = hasWayland || hasX11
	})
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

	kcmCount, kcmMethods := pinMessages(
		wlMessage{name: cstr("create"), signature: cstr("no"), types: pinTypes(0, wlSurfaceIface)},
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

	registryListener[0] = purego.NewCallback(func(_ uintptr, _ uintptr, name uint32, ifaceNamePtr *byte, version uint32) uintptr {
		activeScanMu.Lock()
		st := activeScan
		activeScanMu.Unlock()
		if st == nil {
			return 0
		}
		switch goString(ifaceNamePtr) {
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

func resetWaylandGlobalsLocked() {
	if kdeBlurMgrObj != 0 {
		wlProxyDestroy(kdeBlurMgrObj)
		kdeBlurMgrObj = 0
	}
	if kdeContrastMgrObj != 0 {
		wlProxyDestroy(kdeContrastMgrObj)
		kdeContrastMgrObj = 0
	}
	if extEffectMgrObj != 0 {
		wlProxyMarshalArrayFlags(extEffectMgrObj, 0, 0, 1, wlMarshalFlagDestroy, nil)
		extEffectMgrObj = 0
	}
	if wlCompositorObj != 0 {
		wlProxyDestroy(wlCompositorObj)
		wlCompositorObj = 0
	}
	wlInitedDisplay = 0
}

func canBindExtBackgroundEffectForVersion(major, minor uint32, disableEnv string) bool {
	if major > 4 || (major == 4 && minor >= 23) {
		return gdkWaylandDisablesExtBgEffect(disableEnv)
	}
	return true
}

func canBindExtBackgroundEffect(gdkDisplay uintptr) bool {
	if gdkDisplay == 0 || gtkGetMajorVersion == nil || gtkGetMinorVersion == nil {
		return true
	}
	return canBindExtBackgroundEffectForVersion(gtkGetMajorVersion(), gtkGetMinorVersion(), os.Getenv("GDK_WAYLAND_DISABLE"))
}

func ensureWaylandGlobalsLocked(gdkDisplay, wlDisplay uintptr) {
	if wlInitedDisplay == wlDisplay {
		return
	}
	resetWaylandGlobalsLocked()
	wlInitedDisplay = wlDisplay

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

	if scan.compositorID != 0 && (scan.kdeBlurID != 0 || scan.extEffectID != 0) {
		wlCompositorObj = bindGlobal(scan.compositorID, cstr("wl_compositor"), wlCompositorIface, max(1, scan.compositorVer))
	}
	if scan.kdeBlurID != 0 {
		kdeBlurMgrObj = bindGlobal(scan.kdeBlurID, kdeBlurMgrIface.name, ifacePtr(&kdeBlurMgrIface), 1)
	} else if scan.extEffectID != 0 && canBindExtBackgroundEffect(gdkDisplay) {
		extEffectMgrObj = bindGlobal(scan.extEffectID, extEffectMgrIface.name, ifacePtr(&extEffectMgrIface), 1)
		if extEffectMgrObj != 0 {
			wlProxyAddListener(extEffectMgrObj, unsafe.Pointer(&registryListener[1]), 0)
		}
	}
	if scan.kdeContrastID != 0 {
		kdeContrastMgrObj = bindGlobal(scan.kdeContrastID, kdeContrastMgrIface.name, ifacePtr(&kdeContrastMgrIface), 1)
	}
}

func clearOffloadBlackBackground(widget uintptr, depth int) {
	if widget == 0 || depth > 8 || gtkGraphicsOffloadGetType == nil || gtkGraphicsOffloadSetBlackBg == nil {
		return
	}
	if offloadType := gtkGraphicsOffloadGetType(); offloadType != 0 && gTypeCheckInstanceIsA(widget, offloadType) {
		gtkGraphicsOffloadSetBlackBg(widget, false)
	}
	for child := gtkWidgetGetFirstChild(widget); child != 0; child = gtkWidgetGetNextSibling(child) {
		clearOffloadBlackBackground(child, depth+1)
	}
}

func releaseSurfaceHandleLocked(surfaceKey uintptr, surfaceAlive bool) {
	prev, ok := surfaceEffects[surfaceKey]
	if !ok {
		return
	}
	if prev.kdeBlur != 0 {
		if surfaceAlive && kdeBlurMgrObj != 0 && prev.wlSurface != 0 {
			var unsetArgs [1]wlArgument
			unsetArgs[0].val = prev.wlSurface
			wlProxyMarshalArrayFlags(kdeBlurMgrObj, 1, 0, 1, 0, &unsetArgs[0])
		}
		wlProxyMarshalArrayFlags(prev.kdeBlur, 2, 0, 1, wlMarshalFlagDestroy, nil)
	}
	if prev.extBlur != 0 {
		wlProxyMarshalArrayFlags(prev.extBlur, 0, 0, 1, wlMarshalFlagDestroy, nil)
	}
	delete(surfaceEffects, surfaceKey)
}

func releaseGtkWindowBlurOnMain(gtkWin uintptr) {
	if gtkWin == 0 || gtkWidgetGetNative == nil || gtkNativeGetSurface == nil {
		return
	}
	native := gtkWidgetGetNative(gtkWin)
	if native == 0 {
		return
	}
	gdkSurface := gtkNativeGetSurface(native)
	if gdkSurface == 0 {
		return
	}
	wlStateMu.Lock()
	prev, had := surfaceEffects[gdkSurface]
	// On unmap/destroy, GTK may already have destroyed the underlying wl_surface;
	// pass surfaceAlive=false so we only invoke the blur object destructors and
	// never pass a stale wl_surface ID to org_kde_kwin_blur_manager.unset.
	releaseSurfaceHandleLocked(gdkSurface, false)
	wlStateMu.Unlock()
	if had && prev.wlDisplay != 0 {
		wlDisplayFlush(prev.wlDisplay)
	}
}

func createWaylandRectRegionLocked(w, h int) uintptr {
	if wlCompositorObj == 0 || w <= 0 || h <= 0 {
		return 0
	}
	var regArgs [1]wlArgument
	region := wlProxyMarshalArrayFlags(wlCompositorObj, 1, wlRegionIface, wlProxyGetVersion(wlCompositorObj), 0, &regArgs[0])
	if region == 0 {
		return 0
	}
	var addArgs [4]wlArgument
	addArgs[0].val = 0
	addArgs[1].val = 0
	addArgs[2].val = uintptr(int32(w))
	addArgs[3].val = uintptr(int32(h))
	wlProxyMarshalArrayFlags(region, 1, 0, wlProxyGetVersion(region), 0, &addArgs[0])
	return region
}

func destroyWaylandRegionLocked(region uintptr) {
	if region != 0 {
		wlProxyMarshalArrayFlags(region, 0, 0, wlProxyGetVersion(region), wlMarshalFlagDestroy, nil)
	}
}

func applyWaylandBlurLocked(gdkDisplay, wlDisplay, gdkSurface, wlSurface uintptr, enabled bool, reg blurRegion, commitNow bool) {
	ensureWaylandGlobalsLocked(gdkDisplay, wlDisplay)
	if kdeBlurMgrObj == 0 && extEffectMgrObj == 0 {
		return
	}

	surfaceKey := gdkSurface
	if surfaceKey == 0 {
		surfaceKey = wlSurface
	}

	if !enabled {
		if kdeContrastMgrObj != 0 {
			var unsetArgs [1]wlArgument
			unsetArgs[0].val = wlSurface
			wlProxyMarshalArrayFlags(kdeContrastMgrObj, 1, 0, 1, 0, &unsetArgs[0])
		}
		releaseSurfaceHandleLocked(surfaceKey, true)
	} else {
		existing, hasExisting := surfaceEffects[surfaceKey]
		if hasExisting && existing.wlSurface != wlSurface {
			releaseSurfaceHandleLocked(surfaceKey, false)
			hasExisting = false
		}
		if !hasExisting && kdeContrastMgrObj != 0 {
			var unsetArgs [1]wlArgument
			unsetArgs[0].val = wlSurface
			wlProxyMarshalArrayFlags(kdeContrastMgrObj, 1, 0, 1, 0, &unsetArgs[0])
		}

		handle := existing
		handle.wlDisplay = wlDisplay
		handle.wlSurface = wlSurface

		if kdeBlurMgrObj != 0 {
			if handle.kdeBlur == 0 {
				var createArgs [2]wlArgument
				createArgs[0].val = 0
				createArgs[1].val = wlSurface
				handle.kdeBlur = wlProxyMarshalArrayFlags(kdeBlurMgrObj, 0, ifacePtr(&kdeBlurIface), 1, 0, &createArgs[0])
			}
			if handle.kdeBlur != 0 {
				var wlReg uintptr
				if reg.w > 0 && reg.h > 0 {
					wlReg = createWaylandRectRegionLocked(reg.w, reg.h)
				}
				var setArgs [1]wlArgument
				setArgs[0].val = wlReg
				wlProxyMarshalArrayFlags(handle.kdeBlur, 1, 0, 1, 0, &setArgs[0])
				wlProxyMarshalArrayFlags(handle.kdeBlur, 0, 0, 1, 0, nil)
				destroyWaylandRegionLocked(wlReg)
			}
		} else if extEffectMgrObj != 0 && wlCompositorObj != 0 {
			rw, rh := reg.w, reg.h
			if rw <= 0 || rh <= 0 {
				rw, rh = 32767, 32767
			}
			wlReg := createWaylandRectRegionLocked(rw, rh)
			if wlReg != 0 {
				if handle.extBlur == 0 {
					var createArgs [2]wlArgument
					createArgs[0].val = 0
					createArgs[1].val = wlSurface
					handle.extBlur = wlProxyMarshalArrayFlags(extEffectMgrObj, 1, ifacePtr(&extEffectSurfIface), 1, 0, &createArgs[0])
				}
				if handle.extBlur != 0 {
					var setArgs [1]wlArgument
					setArgs[0].val = wlReg
					wlProxyMarshalArrayFlags(handle.extBlur, 1, 0, 1, 0, &setArgs[0])
				}
				destroyWaylandRegionLocked(wlReg)
			}
		}

		if handle.kdeBlur != 0 || handle.extBlur != 0 {
			surfaceEffects[surfaceKey] = handle
		}
	}

	if gdkSurface != 0 && gdkWaylandForceNextCommit != nil {
		// Let GDK's synchronized frame clock emit wl_surface.commit so we never
		// race xdg_surface or zwlr_layer_surface_v1 configure/ack_configure state.
		gdkWaylandForceNextCommit(gdkSurface)
	} else if commitNow {
		canCommit := gdkSurface == 0 ||
			(gdkSurfaceGetMapped != nil && gdkSurfaceGetWidth != nil &&
				gdkSurfaceGetMapped(gdkSurface) && gdkSurfaceGetWidth(gdkSurface) > 0)
		if canCommit {
			wlProxyMarshalArrayFlags(wlSurface, 6, 0, wlProxyGetVersion(wlSurface), 0, nil)
		}
	}
	wlDisplayFlush(wlDisplay)
}

func applyX11Blur(gdkDisplay, gdkSurface uintptr, enabled bool, reg blurRegion) {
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
	if atomContrast != 0 {
		xDeleteProperty(xDpy, xid, atomContrast)
	}
	if enabled {
		if reg.w > 0 && reg.h > 0 {
			scale := 1
			if gdkSurfaceGetScaleFactor != nil {
				if sf := int(gdkSurfaceGetScaleFactor(gdkSurface)); sf > 1 {
					scale = sf
				}
			}
			// Xlib format=32 expects an array of C unsigned long (uintptr on LP64).
			rect := [4]uintptr{0, 0, uintptr(reg.w * scale), uintptr(reg.h * scale)}
			xChangeProperty(xDpy, xid, atomBlur, atomCardinal, 32, 0, unsafe.Pointer(&rect[0]), 4)
		} else {
			var dummy uintptr
			xChangeProperty(xDpy, xid, atomBlur, atomCardinal, 32, 0, unsafe.Pointer(&dummy), 0)
		}
	} else {
		xDeleteProperty(xDpy, xid, atomBlur)
	}
	xFlush(xDpy)
}

func applyGtkWindowBlurOnMain(gtkWin uintptr, enabled bool, reg blurRegion, allowImmediateCommit bool) bool {
	if gtkWin == 0 {
		return false
	}
	clearOffloadBlackBackground(gtkWin, 0)

	winTrackMu.Lock()
	desiredWinBlur[gtkWin] = enabled
	desiredWinRegion[gtkWin] = reg
	if !hookedGtkWins[gtkWin] {
		hookedGtkWins[gtkWin] = true
		gSignalConnectData(gtkWin, cstr("map"), cbGtkWinMap, 0, 0, gConnectAfter)
		gSignalConnectData(gtkWin, cstr("unmap"), cbGtkWinUnmap, 0, 0, 0)
		gSignalConnectData(gtkWin, cstr("destroy"), cbGtkWinDestroy, 0, 0, 0)
	}
	winTrackMu.Unlock()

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

	winTrackMu.Lock()
	tMap, seenMap := mappedWinAt[gtkWin]
	if !seenMap {
		tMap = time.Now()
		mappedWinAt[gtkWin] = tMap
	}
	winTrackMu.Unlock()

	if hasWayland && gTypeCheckInstanceIsA(gdkDisplay, gdkWaylandDisplayGetType()) {
		wlDisplay := gdkWaylandGetWlDisplay(gdkDisplay)
		wlSurface := gdkWaylandGetWlSurface(gdkSurface)
		if wlDisplay == 0 || wlSurface == 0 {
			return false
		}
		commitNow := allowImmediateCommit && time.Since(tMap) >= 45*time.Millisecond
		wlStateMu.Lock()
		applyWaylandBlurLocked(gdkDisplay, wlDisplay, gdkSurface, wlSurface, enabled, reg, commitNow)
		wlStateMu.Unlock()
		gtkWidgetQueueDraw(gtkWin)
		return true
	}

	if hasX11 && gTypeCheckInstanceIsA(gdkDisplay, gdkX11DisplayGetType()) {
		applyX11Blur(gdkDisplay, gdkSurface, enabled, reg)
		gtkWidgetQueueDraw(gtkWin)
		return true
	}
	return true
}

func currentGtkWindowRegion(gtkWin uintptr) blurRegion {
	winTrackMu.Lock()
	reg := desiredWinRegion[gtkWin]
	winTrackMu.Unlock()
	return reg
}

// ApplyWindowBlur updates MyGo's official Vibrancy and synchronizes Wayland/X11 compositor blur,
// preserving any active sub-surface blur region previously configured on win.
func ApplyWindowBlur(win *mygo.Window, enabled bool, style string) {
	if win == nil || win.IsDestroyed() {
		return
	}
	win.SetVibrancy(VibrancyForStyle(enabled, style))
	loadBlurBridge()
	if !bridgeOK {
		return
	}
	win.Update(func() {
		if win == nil || win.IsDestroyed() {
			return
		}
		gtkWin := win.NativeHandle()
		if gtkWin == 0 {
			return
		}
		reg := currentGtkWindowRegion(gtkWin)
		if !applyGtkWindowBlurOnMain(gtkWin, enabled, reg, true) && win.IsVisible() {
			time.AfterFunc(80*time.Millisecond, func() {
				if win != nil && !win.IsDestroyed() && win.IsVisible() {
					win.Update(func() {
						if h := win.NativeHandle(); h != 0 {
							applyGtkWindowBlurOnMain(h, enabled, currentGtkWindowRegion(h), true)
						}
					})
				}
			})
		}
	})
}

// SetWindowBlurRegion updates MyGo's Vibrancy and restricts Linux Wayland/X11 compositor blur
// to the top-left `(0, 0, widthDIP, heightDIP)` rectangle of a fixed-height transparent canvas window.
func SetWindowBlurRegion(win *mygo.Window, enabled bool, style string, widthDIP, heightDIP int) {
	if win == nil || win.IsDestroyed() {
		return
	}
	win.SetVibrancy(VibrancyForStyle(enabled, style))
	loadBlurBridge()
	if !bridgeOK {
		return
	}
	reg := blurRegion{w: max(0, widthDIP), h: max(0, heightDIP)}
	win.Update(func() {
		if win == nil || win.IsDestroyed() {
			return
		}
		gtkWin := win.NativeHandle()
		if gtkWin == 0 {
			return
		}
		if !applyGtkWindowBlurOnMain(gtkWin, enabled, reg, true) && win.IsVisible() {
			time.AfterFunc(80*time.Millisecond, func() {
				if win != nil && !win.IsDestroyed() && win.IsVisible() {
					win.Update(func() {
						if h := win.NativeHandle(); h != 0 {
							applyGtkWindowBlurOnMain(h, enabled, currentGtkWindowRegion(h), true)
						}
					})
				}
			})
		}
	})
}

// AttachBlurLifecycle binds window show/map hooks so Wayland/X11 compositor blur activates reliably
// both on initial mapping and across repeated Hide/Show launcher summon cycles.
func AttachBlurLifecycle(win *mygo.Window, getState func() (bool, string)) {
	if win == nil {
		return
	}
	loadBlurBridge()
	if bridgeOK {
		win.Update(func() {
			if win == nil || win.IsDestroyed() {
				return
			}
			if gtkWin := win.NativeHandle(); gtkWin != 0 {
				enabled, _ := getState()
				applyGtkWindowBlurOnMain(gtkWin, enabled, currentGtkWindowRegion(gtkWin), false)
			}
		})
	}
	win.OnShow(func() {
		enabled, style := getState()
		win.SetVibrancy(VibrancyForStyle(enabled, style))
		if bridgeOK {
			win.Update(func() {
				if win == nil || win.IsDestroyed() {
					return
				}
				if h := win.NativeHandle(); h != 0 {
					applyGtkWindowBlurOnMain(h, enabled, currentGtkWindowRegion(h), false)
				}
			})
		}
		time.AfterFunc(85*time.Millisecond, func() {
			if win != nil && !win.IsDestroyed() && win.IsVisible() {
				win.Update(func() {
					if win == nil || win.IsDestroyed() || !win.IsVisible() {
						return
					}
					en, _ := getState()
					if h := win.NativeHandle(); h != 0 {
						applyGtkWindowBlurOnMain(h, en, currentGtkWindowRegion(h), true)
					}
				})
			}
		})
	})
	if win.IsVisible() {
		enabled, style := getState()
		ApplyWindowBlur(win, enabled, style)
	}
}

func hasHardwareVulkanCapableGPU() bool {
	if os.Getenv("MYGO_GPU") == "0" {
		return false
	}
	var hwDrivers []string
	if m, _ := filepath.Glob("/dev/nvidia*"); len(m) > 0 {
		hwDrivers = append(hwDrivers, "nvidia")
	}
	nodes, _ := filepath.Glob("/sys/class/drm/renderD*")
	for _, node := range nodes {
		target, err := os.Readlink(filepath.Join(node, "device", "driver"))
		if err != nil {
			continue
		}
		drv := strings.ToLower(filepath.Base(target))
		if drv == "" || virtualOrDisplayOnlyDRMDrivers[drv] {
			continue
		}
		hwDrivers = append(hwDrivers, drv)
	}
	if _, err := os.Stat("/dev/dxg"); err == nil && os.Getenv("GALLIUM_DRIVER") == "d3d12" {
		hwDrivers = append(hwDrivers, "d3d12")
	}
	if len(hwDrivers) == 0 {
		return false
	}
	return hasInstalledHardwareVulkanICD(hwDrivers)
}

func hasInstalledHardwareVulkanICD(hwDrivers []string) bool {
	for _, envKey := range []string{"VK_DRIVER_FILES", "VK_ICD_FILENAMES"} {
		if v := strings.TrimSpace(os.Getenv(envKey)); v != "" {
			for _, p := range filepath.SplitList(v) {
				if p != "" && !strings.Contains(strings.ToLower(filepath.Base(p)), "lvp") {
					if _, err := os.Stat(p); err == nil {
						return true
					}
				}
			}
		}
	}
	icdDirs := []string{
		"/usr/share/vulkan/icd.d",
		"/etc/vulkan/icd.d",
		"/usr/local/share/vulkan/icd.d",
	}
	var icdNames []string
	for _, dir := range icdDirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".json") {
				continue
			}
			lower := strings.ToLower(e.Name())
			if strings.Contains(lower, "lvp") || strings.Contains(lower, "lavapipe") {
				continue
			}
			icdNames = append(icdNames, lower)
		}
	}
	if len(icdNames) == 0 {
		return false
	}
	for _, drv := range hwDrivers {
		for _, icd := range icdNames {
			switch {
			case drv == "nvidia" && strings.Contains(icd, "nvidia"):
				return true
			case (drv == "i915" || drv == "xe") && strings.Contains(icd, "intel"):
				return true
			case (drv == "amdgpu" || drv == "radeon") && (strings.Contains(icd, "radeon") || strings.Contains(icd, "amd")):
				return true
			case drv == "nouveau" && (strings.Contains(icd, "nouveau") || strings.Contains(icd, "nvk")):
				return true
			case drv == "d3d12" && strings.Contains(icd, "dzn"):
				return true
			case !strings.Contains(icd, "intel") && !strings.Contains(icd, "radeon") && !strings.Contains(icd, "nvidia"):
				return true
			}
		}
	}
	return false
}

func isBenignLinuxGTKStartupWarning(line string) bool {
	if strings.Contains(line, `No property named "-gtk-icon-effect"`) ||
		strings.Contains(line, `No property named "-gtk-icon-source"`) ||
		strings.Contains(line, `No property named "-gtk-icon-shadow"`) ||
		strings.Contains(line, `No property named "-gtk-outline-radius"`) {
		return true
	}
	return false
}

func installLinuxGTKStderrWarningFilter() {
	if os.Getenv("MYL4_RAW_GTK_STDERR") == "1" {
		return
	}
	origFD, err := unix.Dup(2)
	if err != nil || origFD < 0 {
		return
	}
	rPipe, wPipe, err := os.Pipe()
	if err != nil {
		_ = unix.Close(origFD)
		return
	}
	if err := unix.Dup2(int(wPipe.Fd()), 2); err != nil {
		_ = rPipe.Close()
		_ = wPipe.Close()
		_ = unix.Close(origFD)
		return
	}
	_ = wPipe.Close()
	origOut := os.NewFile(uintptr(origFD), "stderr-real")

	go func() {
		defer origOut.Close()
		defer rPipe.Close()
		br := bufio.NewReaderSize(rPipe, 16*1024)
		skipBlank := false
		for {
			line, rErr := br.ReadString('\n')
			if len(line) > 0 {
				if isBenignLinuxGTKStartupWarning(line) {
					skipBlank = true
				} else if skipBlank && strings.TrimSpace(line) == "" {
					skipBlank = false
				} else {
					skipBlank = false
					_, _ = io.WriteString(origOut, line)
				}
			}
			if rErr != nil {
				return
			}
		}
	}()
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
