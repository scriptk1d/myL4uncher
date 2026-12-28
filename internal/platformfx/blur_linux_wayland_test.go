//go:build linux && !android && (amd64 || arm64)

package platformfx

import (
	"fmt"
	"os"
	"slices"
	"sync"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"
)

func TestWaylandCompositorBlurWireProtocol(t *testing.T) {
	if !loadWaylandClientSymbols() {
		t.Skip("libwayland-client.so.0 not available")
	}
	libSrv, err := purego.Dlopen("libwayland-server.so.0", purego.RTLD_LAZY|purego.RTLD_LOCAL)
	if err != nil || libSrv == 0 {
		t.Skip("libwayland-server.so.0 not available")
	}
	libCli, err := purego.Dlopen("libwayland-client.so.0", purego.RTLD_LAZY|purego.RTLD_LOCAL)
	if err != nil || libCli == 0 {
		t.Skip("libwayland-client.so.0 not available")
	}

	var (
		srvDisplayCreate        func() uintptr
		srvDisplayDestroy       func(dpy uintptr)
		srvDisplayAddSocketAuto func(dpy uintptr) *byte
		srvDisplayGetEventLoop  func(dpy uintptr) uintptr
		srvDisplayFlushClients  func(dpy uintptr)
		srvEventLoopDispatch    func(loop uintptr, timeout int32) int32
		srvGlobalCreate         func(dpy, iface uintptr, version int32, data, bind uintptr) uintptr
		srvResourceCreate       func(client, iface uintptr, version int32, id uint32) uintptr
		srvResourceDestroy      func(res uintptr)
		srvResourceSetDisp      func(res, disp, impl, data, destroy uintptr)
		srvResourceGetClass     func(res uintptr) *byte
		srvResourceGetClient    func(res uintptr) uintptr
		srvResourceGetVersion   func(res uintptr) int32

		cliDisplayConnect   func(name *byte) uintptr
		cliDisplayDisconn   func(dpy uintptr)
		cliDisplayRoundtrip func(dpy uintptr) int32
		cliDisplayGetError  func(dpy uintptr) int32
	)

	mustBind := func(lib uintptr, fn any, sym string) {
		t.Helper()
		if !tryBind(lib, fn, sym) {
			t.Fatalf("missing symbol %s", sym)
		}
	}

	mustBind(libSrv, &srvDisplayCreate, "wl_display_create")
	mustBind(libSrv, &srvDisplayDestroy, "wl_display_destroy")
	mustBind(libSrv, &srvDisplayAddSocketAuto, "wl_display_add_socket_auto")
	mustBind(libSrv, &srvDisplayGetEventLoop, "wl_display_get_event_loop")
	mustBind(libSrv, &srvDisplayFlushClients, "wl_display_flush_clients")
	mustBind(libSrv, &srvEventLoopDispatch, "wl_event_loop_dispatch")
	mustBind(libSrv, &srvGlobalCreate, "wl_global_create")
	mustBind(libSrv, &srvResourceCreate, "wl_resource_create")
	mustBind(libSrv, &srvResourceDestroy, "wl_resource_destroy")
	mustBind(libSrv, &srvResourceSetDisp, "wl_resource_set_dispatcher")
	mustBind(libSrv, &srvResourceGetClass, "wl_resource_get_class")
	mustBind(libSrv, &srvResourceGetClient, "wl_resource_get_client")
	mustBind(libSrv, &srvResourceGetVersion, "wl_resource_get_version")

	mustBind(libCli, &cliDisplayConnect, "wl_display_connect")
	mustBind(libCli, &cliDisplayDisconn, "wl_display_disconnect")
	mustBind(libCli, &cliDisplayRoundtrip, "wl_display_roundtrip")
	mustBind(libCli, &cliDisplayGetError, "wl_display_get_error")

	var (
		traceMu sync.Mutex
		trace   []string
	)
	record := func(ev string) {
		traceMu.Lock()
		trace = append(trace, ev)
		traceMu.Unlock()
	}

	var srvDisp uintptr
	srvDisp = purego.NewCallback(func(_ uintptr, res uintptr, opcode uint32, _ uintptr, args *wlArgument) uintptr {
		cls := goString(srvResourceGetClass(res))
		client := srvResourceGetClient(res)
		ver := srvResourceGetVersion(res)
		argAt := func(idx int) uintptr {
			if args == nil {
				return 0
			}
			return (*wlArgument)(unsafe.Add(unsafe.Pointer(args), uintptr(idx)*unsafe.Sizeof(wlArgument{}))).val
		}

		spawn := func(iface uintptr, newID uint32) {
			child := srvResourceCreate(client, iface, ver, newID)
			if child != 0 {
				srvResourceSetDisp(child, srvDisp, 0, 0, 0)
			}
		}

		switch cls {
		case "wl_compositor":
			switch opcode {
			case 0:
				record("compositor.create_surface")
				spawn(wlSurfaceIface, uint32(argAt(0)))
			case 1:
				record("compositor.create_region")
				spawn(wlRegionIface, uint32(argAt(0)))
			}
		case "wl_surface":
			if opcode == 6 {
				record("surface.commit")
			} else if opcode == 0 {
				record("surface.destroy")
				srvResourceDestroy(res)
			}
		case "wl_region":
			switch opcode {
			case 0:
				record("region.destroy")
				srvResourceDestroy(res)
			case 1:
				record(fmt.Sprintf("region.add(%d,%d,%d,%d)", int32(argAt(0)), int32(argAt(1)), int32(argAt(2)), int32(argAt(3))))
			}
		case "org_kde_kwin_blur_manager":
			switch opcode {
			case 0:
				if argAt(1) != 0 {
					record("kde_blur_mgr.create")
				}
				spawn(ifacePtr(&kdeBlurIface), uint32(argAt(0)))
			case 1:
				if argAt(0) != 0 {
					record("kde_blur_mgr.unset")
				}
			}
		case "org_kde_kwin_blur":
			switch opcode {
			case 0:
				record("kde_blur.commit")
			case 1:
				if argAt(0) == 0 {
					record("kde_blur.set_region_full")
				} else {
					record("kde_blur.set_region_sub")
				}
			case 2:
				record("kde_blur.release")
				srvResourceDestroy(res)
			}
		case "org_kde_kwin_contrast_manager":
			if opcode == 1 && argAt(0) != 0 {
				record("kde_contrast_mgr.unset")
			}
		case "ext_background_effect_manager_v1":
			switch opcode {
			case 0:
				record("ext_mgr.destroy")
				srvResourceDestroy(res)
			case 1:
				if argAt(1) != 0 {
					record("ext_mgr.get_background_effect")
				}
				spawn(ifacePtr(&extEffectSurfIface), uint32(argAt(0)))
			}
		case "ext_background_effect_surface_v1":
			switch opcode {
			case 0:
				record("ext_surf.destroy")
				srvResourceDestroy(res)
			case 1:
				if argAt(0) != 0 {
					record("ext_surf.set_blur_region")
				}
			}
		}
		return 0
	})

	const (
		kindCompositor = 1
		kindKDEBlur    = 2
		kindKDEContr   = 3
		kindExtEffect  = 4
	)
	bindCb := purego.NewCallback(func(client, data uintptr, version, id uint32) uintptr {
		var iface uintptr
		switch data {
		case kindCompositor:
			iface = wlCompositorIface
		case kindKDEBlur:
			iface = ifacePtr(&kdeBlurMgrIface)
		case kindKDEContr:
			iface = ifacePtr(&kdeContrastMgrIface)
		case kindExtEffect:
			iface = ifacePtr(&extEffectMgrIface)
		}
		res := srvResourceCreate(client, iface, int32(version), id)
		if res != 0 {
			srvResourceSetDisp(res, srvDisp, 0, 0, 0)
		}
		return 0
	})

	runScenario := func(name string, advertiseKDE, advertiseExt bool, wantFull, wantSub56, wantSub308, wantDisable []string) {
		t.Run(name, func(t *testing.T) {
			runtimeDir := t.TempDir()
			t.Setenv("XDG_RUNTIME_DIR", runtimeDir)

			srvDpy := srvDisplayCreate()
			if srvDpy == 0 {
				t.Fatal("wl_display_create failed")
			}
			sockPtr := srvDisplayAddSocketAuto(srvDpy)
			if sockPtr == nil {
				srvDisplayDestroy(srvDpy)
				t.Fatal("wl_display_add_socket_auto failed")
			}
			sockName := goString(sockPtr)

			srvGlobalCreate(srvDpy, wlCompositorIface, 4, kindCompositor, bindCb)
			if advertiseKDE {
				srvGlobalCreate(srvDpy, ifacePtr(&kdeBlurMgrIface), 1, kindKDEBlur, bindCb)
				srvGlobalCreate(srvDpy, ifacePtr(&kdeContrastMgrIface), 1, kindKDEContr, bindCb)
			}
			if advertiseExt {
				srvGlobalCreate(srvDpy, ifacePtr(&extEffectMgrIface), 1, kindExtEffect, bindCb)
			}

			loop := srvDisplayGetEventLoop(srvDpy)
			stopCh := make(chan struct{})
			doneCh := make(chan struct{})
			go func() {
				defer close(doneCh)
				for {
					select {
					case <-stopCh:
						return
					default:
						srvEventLoopDispatch(loop, 5)
						srvDisplayFlushClients(srvDpy)
					}
				}
			}()

			defer func() {
				close(stopCh)
				<-doneCh
				srvDisplayDestroy(srvDpy)
			}()

			_ = os.Setenv("WAYLAND_DISPLAY", sockName)
			cliDpy := cliDisplayConnect(cstr(sockName))
			if cliDpy == 0 {
				t.Fatalf("wl_display_connect(%q) failed", sockName)
			}
			defer func() {
				wlStateMu.Lock()
				for k := range surfaceEffects {
					releaseSurfaceHandleLocked(k, false)
				}
				resetWaylandGlobalsLocked()
				wlStateMu.Unlock()
				cliDisplayDisconn(cliDpy)
			}()

			wlStateMu.Lock()
			ensureWaylandGlobalsLocked(0, cliDpy)
			comp := wlCompositorObj
			if comp == 0 {
				wlStateMu.Unlock()
				t.Fatal("expected wlCompositorObj to be bound")
			}
			var surfArgs [1]wlArgument
			wlSurf := wlProxyMarshalArrayFlags(comp, 0, wlSurfaceIface, wlProxyGetVersion(comp), 0, &surfArgs[0])
			if wlSurf == 0 {
				wlStateMu.Unlock()
				t.Fatal("failed to create client wl_surface")
			}
			defer wlProxyMarshalArrayFlags(wlSurf, 0, 0, wlProxyGetVersion(wlSurf), wlMarshalFlagDestroy, nil)
			wlStateMu.Unlock()

			cliDisplayRoundtrip(cliDpy)

			step := func(label string, enabled bool, reg blurRegion, want []string) {
				t.Helper()
				traceMu.Lock()
				trace = nil
				traceMu.Unlock()

				wlStateMu.Lock()
				applyWaylandBlurLocked(0, cliDpy, 0, wlSurf, enabled, reg, true)
				wlStateMu.Unlock()
				if rc := cliDisplayRoundtrip(cliDpy); rc < 0 {
					t.Fatalf("%s roundtrip failed: rc=%d err=%d", label, rc, cliDisplayGetError(cliDpy))
				}
				if errCode := cliDisplayGetError(cliDpy); errCode != 0 {
					t.Fatalf("%s wayland client error: %d", label, errCode)
				}
				traceMu.Lock()
				got := slices.Clone(trace)
				traceMu.Unlock()
				if !slices.Equal(got, want) {
					t.Fatalf("%s wire sequence mismatch:\n got: %v\nwant: %v", label, got, want)
				}
			}

			step("enable_full", true, blurRegion{}, wantFull)
			step("sub_720x56", true, blurRegion{w: 720, h: 56}, wantSub56)
			step("sub_720x308", true, blurRegion{w: 720, h: 308}, wantSub308)
			step("disable", false, blurRegion{}, wantDisable)
		})
	}

	runScenario(
		"KDE_KWin_BlurProtocol",
		true,
		false,
		[]string{
			"kde_contrast_mgr.unset",
			"kde_blur_mgr.create",
			"kde_blur.set_region_full",
			"kde_blur.commit",
			"surface.commit",
		},
		[]string{
			"compositor.create_region",
			"region.add(0,0,720,56)",
			"kde_blur.set_region_sub",
			"kde_blur.commit",
			"region.destroy",
			"surface.commit",
		},
		[]string{
			"compositor.create_region",
			"region.add(0,0,720,308)",
			"kde_blur.set_region_sub",
			"kde_blur.commit",
			"region.destroy",
			"surface.commit",
		},
		[]string{
			"kde_contrast_mgr.unset",
			"kde_blur_mgr.unset",
			"kde_blur.release",
			"surface.commit",
		},
	)

	runScenario(
		"Ext_BackgroundEffect_V1_Protocol",
		false,
		true,
		[]string{
			"compositor.create_region",
			"region.add(0,0,32767,32767)",
			"ext_mgr.get_background_effect",
			"ext_surf.set_blur_region",
			"region.destroy",
			"surface.commit",
		},
		[]string{
			"compositor.create_region",
			"region.add(0,0,720,56)",
			"ext_surf.set_blur_region",
			"region.destroy",
			"surface.commit",
		},
		[]string{
			"compositor.create_region",
			"region.add(0,0,720,308)",
			"ext_surf.set_blur_region",
			"region.destroy",
			"surface.commit",
		},
		[]string{
			"ext_surf.destroy",
			"surface.commit",
		},
	)
}

func TestGDKWaylandDisableExtBgEffectGuard(t *testing.T) {
	t.Run("sets_when_empty", func(t *testing.T) {
		t.Setenv("GDK_WAYLAND_DISABLE", "")
		ensureGDKWaylandDisableExtBgEffect()
		if got := os.Getenv("GDK_WAYLAND_DISABLE"); got != "ext_background_effect_manager_v1" {
			t.Fatalf("got %q, want ext_background_effect_manager_v1", got)
		}
	})

	t.Run("appends_when_other_tokens_present", func(t *testing.T) {
		t.Setenv("GDK_WAYLAND_DISABLE", "wp_color_manager_v1")
		ensureGDKWaylandDisableExtBgEffect()
		if got := os.Getenv("GDK_WAYLAND_DISABLE"); got != "wp_color_manager_v1,ext_background_effect_manager_v1" {
			t.Fatalf("got %q, want wp_color_manager_v1,ext_background_effect_manager_v1", got)
		}
	})

	t.Run("idempotent_when_present_or_all", func(t *testing.T) {
		t.Setenv("GDK_WAYLAND_DISABLE", "ext_background_effect_manager_v1")
		ensureGDKWaylandDisableExtBgEffect()
		if got := os.Getenv("GDK_WAYLAND_DISABLE"); got != "ext_background_effect_manager_v1" {
			t.Fatalf("got %q", got)
		}
		t.Setenv("GDK_WAYLAND_DISABLE", "all")
		ensureGDKWaylandDisableExtBgEffect()
		if got := os.Getenv("GDK_WAYLAND_DISABLE"); got != "all" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("gtk_version_gate", func(t *testing.T) {
		if !canBindExtBackgroundEffectForVersion(4, 18, "") {
			t.Fatal("GTK 4.18 should allow binding ext_background_effect_manager_v1")
		}
		if !canBindExtBackgroundEffectForVersion(4, 22, "") {
			t.Fatal("GTK 4.22 should allow binding ext_background_effect_manager_v1")
		}
		if canBindExtBackgroundEffectForVersion(4, 23, "") {
			t.Fatal("GTK 4.23 without GDK_WAYLAND_DISABLE must not double-bind ext_background_effect_manager_v1")
		}
		if canBindExtBackgroundEffectForVersion(4, 24, "wp_color_manager_v1") {
			t.Fatal("GTK 4.24 without ext_background_effect_manager_v1 disabled must not double-bind")
		}
		if !canBindExtBackgroundEffectForVersion(4, 24, "ext_background_effect_manager_v1") {
			t.Fatal("GTK 4.24 with GDK_WAYLAND_DISABLE=ext_background_effect_manager_v1 should allow binding")
		}
	})
}
