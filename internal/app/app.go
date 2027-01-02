package app

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/scriptk1d/myL4uncher/internal/appicon"
	"github.com/scriptk1d/myL4uncher/internal/builtin/apps"
	"github.com/scriptk1d/myL4uncher/internal/builtin/calc"
	"github.com/scriptk1d/myL4uncher/internal/builtin/clipboard"
	"github.com/scriptk1d/myL4uncher/internal/builtin/codec"
	"github.com/scriptk1d/myL4uncher/internal/builtin/colornotes"
	"github.com/scriptk1d/myL4uncher/internal/builtin/fileshare"
	"github.com/scriptk1d/myL4uncher/internal/builtin/keepass"
	"github.com/scriptk1d/myL4uncher/internal/builtin/navigator"
	"github.com/scriptk1d/myL4uncher/internal/builtin/nettopo"
	"github.com/scriptk1d/myL4uncher/internal/builtin/screenrec"
	"github.com/scriptk1d/myL4uncher/internal/builtin/screenshot"
	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/search"
	"github.com/scriptk1d/myL4uncher/internal/store"
	launcherui "github.com/scriptk1d/myL4uncher/internal/ui"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/myL4uncher/pkg/screencap"
	"github.com/scriptk1d/nothing/components"
	"github.com/scriptk1d/nothing/desktop"
	"github.com/scriptk1d/nothing/ui"
)

// Application coordinates stores, built-in providers, global shortcuts, system tray,
// non-blocking clipboard observation, and native UI surfaces.
type Application struct {
	dataDir         string
	cfgStore        *store.ConfigStore
	frecency        *search.FrecencyTracker
	clipStore       *store.ClipboardStore
	noteStore       *store.NotesStore
	registry        *core.Registry
	appsProv        *apps.Provider
	shotProv        *screenshot.Provider
	pinHost         *pinWindowHost
	snipHost        *snipOverlayHost
	screenRecClient *SupervisedScreenRecClient
	hotCorners      *hotCornerMonitor

	panelWin          *desktop.Window
	panelPres         *desktop.PanelPresenter
	panelCtrl         *launcherui.PanelController
	superWin          *desktop.Window
	superPres         *desktop.PanelPresenter
	superCtrl         *launcherui.SuperPanelController
	settingsWin       *desktop.Window
	settingsCtrl      *launcherui.SettingsController
	detachedWins      []*desktop.Window
	tray              *desktop.Tray
	trayMenu          *desktop.Menu
	trayClickMu       sync.Mutex
	trayClickTimer    *time.Timer
	lastTraySignature string
	lastLang          string
	lastZoomPct       int

	waylandSession    bool
	fixedPanelCanvas  bool
	anchorX           int
	anchorY           int
	lastPanelLogicalH int
	lastAppliedVisW   int
	lastAppliedVisH   int

	appCountSig      *ui.Signal[int]
	portalNoteSig    *ui.Signal[string]
	previewActiveSig *ui.Signal[bool]

	summonBlurGuardNS  atomic.Int64
	superBlurGuardNS   atomic.Int64
	dragBlurGuardNS    atomic.Int64
	gripDragUntilNS    atomic.Int64
	gripDragSeq        atomic.Uint64
	gripOriginX        atomic.Int64
	gripOriginY        atomic.Int64
	dragCommitSeq      atomic.Uint64
	lastBlurHideAtNS   atomic.Int64
	previewPanelActive atomic.Bool

	hkMu                 sync.Mutex
	registerShortcutFn   func(accel string, opts desktop.GlobalShortcutOptions, fn func()) error
	unregisterShortcutFn func(accel string)
	unregisterAllShortFn func()
	activeAppFn          func(ctx context.Context) (screencap.ActiveAppInfo, error)
	hkPausedAtomic       atomic.Bool
	resumeSeq            atomic.Uint64
	lastResumeAtNS       atomic.Int64
	activeMainKey        string
	activeSuperKey       string
	activeToolKeys       map[string]string
	portalHotkeyNote     string
	hotkeysPaused        bool

	clipMu          sync.RWMutex
	clipDirty       atomic.Bool
	clipReading     atomic.Bool
	clipChangedAtNS atomic.Int64
	lastClipPayload core.Payload
	lastClipAt      time.Time
	ignoreClipUntil time.Time
}

// New initializes the launcher stores, theme/zoom signals, and built-in tool registry.
func New() *Application {
	return newApplication(true)
}

func newApplication(applyOSTheme bool) *Application {
	dataDir := resolveDataDir()
	cfgStore := store.NewConfigStore(filepath.Join(dataDir, "config.json"))
	cfg := cfgStore.Get()

	i18n.Set(cfg.Language)
	uikit.ThemeModeSignal.Set(cfg.ThemeMode)
	uikit.ThemeSchemeSignal.Set(cfg.ThemeScheme)
	uikit.FollowSystemAccentSignal.Set(cfg.ThemeFollowSystemAccent)
	uikit.SyncThemeManager()
	uikit.ZoomCtrl.Set(cfg.UIZoomPct)

	frecency := search.NewFrecencyTracker(filepath.Join(dataDir, "frecency.json"))
	clipStore := store.NewClipboardStore(filepath.Join(dataDir, "clipboard"), cfg.ClipboardMaxItems)
	notesInitPath := filepath.Join(dataDir, "notes.json")
	if strings.TrimSpace(cfg.NotesDir) != "" {
		notesInitPath = cfg.NotesDir
	}
	noteStore := store.NewNotesStore(notesInitPath)
	registry := core.NewRegistry(cfgStore, frecency)

	a := &Application{
		dataDir:           dataDir,
		cfgStore:          cfgStore,
		frecency:          frecency,
		clipStore:         clipStore,
		noteStore:         noteStore,
		registry:          registry,
		activeToolKeys:    map[string]string{},
		lastLang:          cfg.Language,
		lastZoomPct:       cfg.UIZoomPct,
		lastPanelLogicalH: launcherui.PanelCompactHeight,
		appCountSig:       ui.NewSignal(0),
		portalNoteSig:     ui.NewSignal(""),
		previewActiveSig:  ui.NewSignal(false),
	}

	a.appsProv = apps.NewProvider(cfgStore, dataDir, func() {
		count := a.appsProv.Count()
		a.broadcastUIUpdate(func() {
			a.appCountSig.Set(count)
			if a.panelCtrl != nil {
				q := a.panelCtrl.Query.Peek()
				a.panelCtrl.Query.Set(q)
			}
		})
	})

	registry.Register(a.appsProv)
	registry.Register(calc.NewProvider())
	registry.Register(clipboard.NewProvider(clipStore))
	registry.Register(codec.NewProvider())
	registry.Register(navigator.NewProvider(cfgStore))
	registry.Register(colornotes.NewProvider(noteStore, cfgStore))
	registry.Register(keepass.NewProvider(cfgStore))
	registry.Register(fileshare.NewProvider())
	registry.Register(nettopo.NewProvider())
	shotProv := screenshot.NewProvider(cfgStore, dataDir)
	a.shotProv = shotProv
	pinHost := newPinWindowHost(shotProv.PinManager(), func() string {
		return cfgStore.Get().ScreenshotSaveDir
	})
	pinHost.SetConfigStore(cfgStore)
	pinHost.SetCopyText(a.safeCopyText)
	a.pinHost = pinHost
	shotProv.SetPinWindowHost(pinHost)
	snipHost := newSnipOverlayHost(SnipHostDeps{
		Pins:        shotProv.PinManager(),
		History:     shotProv.HistoryStore(),
		PinWindows:  pinHost,
		ConfigStore: cfgStore,
		SaveDir: func() string {
			return cfgStore.Get().ScreenshotSaveDir
		},
		PrepareDesktop: func() (desktop.Display, bool) {
			hidAny := false
			if a.superWin != nil && !a.superWin.IsDestroyed() && a.superWin.IsVisible() {
				a.hideSuperPanel()
				hidAny = true
			}
			if a.panelWin != nil && !a.panelWin.IsDestroyed() && a.panelWin.IsVisible() {
				a.hideMainPanel()
				hidAny = true
			}
			if hidAny {
				time.Sleep(25 * time.Millisecond)
			}
			displays := desktop.Screen.Displays()
			if len(displays) == 1 {
				return displays[0], false
			}
			cursor := a.resolveCursorPoint(true)
			disp := desktop.Screen.DisplayNearestPoint(cursor)
			return disp, len(displays) > 1
		},
		CopyText: a.safeCopyText,
		NotifyFallback: func(msg string) {
			log.Printf("snip: %s", msg)
			if strings.TrimSpace(msg) != "" && desktop.NotificationsSupported() {
				desktop.RunOnMain(func() {
					defer safeRecover("snip.NotifyFallback")
					desktop.NewNotification(desktop.NotificationOptions{
						Title: i18n.T("截图失败", "Screenshot Failed"),
						Body:  msg,
					}).Show()
				})
			}
		},
	})
	a.snipHost = snipHost
	shotProv.SetSnipOverlayHost(snipHost)
	registry.Register(shotProv)
	recProv := screenrec.NewProvider(cfgStore, dataDir)
	recClient := newSupervisedScreenRecClient(recProv.History(), recProv.LiveAnnotations(), cfgStore)
	a.screenRecClient = recClient
	recProv.SetController(recClient)
	recProv.SetRegionPicker(func(onPicked func(image.Rectangle)) {
		snipHost.StartSnipWithOptions(SnipLaunchOptions{
			Mode:           screencap.ModeFullScreen,
			OnRegionPicked: onPicked,
		})
	})
	registry.Register(recProv)

	a.hotCorners = newHotCornerMonitor(cfgStore, a.dispatchQuickAction)

	if applyOSTheme {
		applyThemeMode(cfg.ThemeMode)
	}
	return a
}

// ApplyEarlyTheme configures the desktop ThemeSource prior to App.Run.
func (a *Application) ApplyEarlyTheme() {
	applyThemeMode(a.cfgStore.Get().ThemeMode)
}

// HandleStartupArgs processes explicit CLI flags passed on first launch.
func (a *Application) HandleStartupArgs(args []string) {
	if cmd, ok := ParseCLICommand(args); ok {
		a.executeCLICommand(cmd)
	}
}

// HandleCommandArgs dispatches second-instance CLI arguments so external WM bindings
// (`myl4uncher --toggle`, `--snip`, `--pin`, `--whiteboard`, `--feature <code>`, etc.) work seamlessly.
func (a *Application) HandleCommandArgs(args []string) {
	if cmd, ok := ParseCLICommand(args); ok && a.executeCLICommand(cmd) {
		return
	}
	a.ToggleMain()
}

// Ready is invoked inside desktop.App.WhenReady on the main UI thread.
func (a *Application) Ready() {
	appicon.BootstrapAppIcon()
	maxScale := 1.0
	for _, d := range desktop.Screen.Displays() {
		maxScale = max(maxScale, d.ScaleFactor)
	}
	a.appsProv.SetShellIconsEnabled(true, maxScale)
	cfg := a.cfgStore.Get()

	uikit.SystemDarkSignal.Set(desktop.Theme.IsDark())
	uikit.FollowSystemAccentSignal.Set(cfg.ThemeFollowSystemAccent)
	uikit.SystemAccentSignal.Set(desktop.Theme.Preferences().Accent)
	uikit.SyncThemeManager()
	desktop.Theme.OnUpdated(func() {
		isDark := desktop.Theme.IsDark()
		sysAccent := desktop.Theme.Preferences().Accent
		a.broadcastUIUpdate(func() {
			uikit.SystemDarkSignal.Set(isDark)
			uikit.SystemAccentSignal.Set(sysAccent)
			uikit.SyncThemeManager()
		})
	})

	a.waylandSession = desktop.IsWaylandSession()
	a.fixedPanelCanvas = desktop.UseFixedPanelCanvas()

	a.panelCtrl = launcherui.NewPanelController(a.registry, launcherui.PanelCallbacks{
		OnHide:          a.hideMainPanel,
		OnGripDragStart: a.onGripDragStart,
		OnResizeHeight:  a.resizeMainPanelHeight,
		OnDetachSession: func(sess core.ToolSession, subInput *ui.Signal[string], subPh *ui.Signal[string]) {
			a.openDetachedWindow(sess, subInput, subPh)
		},
		OnOpenWindowSess: func(sess core.ToolSession) {
			a.openDetachedWindow(sess, nil, nil)
		},
		OnOpenDetached: a.OpenFeatureDetached,
		OnOpenSettings: a.OpenSettings,
		OnCopyText:     a.safeCopyText,
		OnReadClip:     a.readLiveClipboardPayload,
		OnSyncClip:     a.syncPendingClipboard,
		OnSelectTheme: func(scheme string) {
			_ = a.cfgStore.Update(func(c *store.Config) {
				c.ThemeMode = "scheme"
				c.ThemeScheme = scheme
			})
		},
	})
	a.panelCtrl.FixedCanvas = a.fixedPanelCanvas

	initX, initY, initVisW, initVisH := a.computeTargetBounds(launcherui.PanelCompactHeight, false)
	a.anchorX, a.anchorY = initX, initY
	a.lastAppliedVisW, a.lastAppliedVisH = initVisW, initVisH

	initPanelW, initPanelH := initVisW, initVisH
	if a.fixedPanelCanvas {
		initPanelW, initPanelH = a.scaledPanelSize(launcherui.PanelCanvasHeight)
	}

	a.panelWin = desktop.NewPanelWindow(desktop.PanelWindowOptions{
		InitialX: initX,
		InitialY: initY,
		WindowOptions: desktop.WindowOptions{
			Title:         mainPanelWindowTitle,
			Hidden:        true,
			Frameless:     true,
			Transparent:   a.fixedPanelCanvas,
			DisableShadow: true,
			CornerRadius:  0,
			Width:         initPanelW,
			Height:        initPanelH,
			DisableResize: true,
			Page:          components.BuildWindowPageOptions(false),
			Content:       ui.View(a.panelCtrl.View),
		},
	})
	a.panelPres = desktop.NewPanelPresenter(a.panelWin, mainPanelWindowTitle, func(cloaked bool) {
		if a.panelCtrl != nil && a.panelCtrl.Cloaked != nil {
			a.panelCtrl.Cloaked.Set(cloaked)
		}
	})
	a.panelPres.SyncRule(initX, initY, true)
	desktop.OnWaylandPanelDragged(mainPanelWindowTitle, a.onWaylandCompositorDragged)

	appicon.ApplyWindowIcon(a.panelWin)
	if a.fixedPanelCanvas {
		a.panelWin.SetInputRegion([]desktop.Rectangle{{X: 0, Y: 0, Width: initVisW, Height: initVisH}})
	}

	a.panelWin.OnClose(func(e *desktop.CloseEvent) {
		if !e.Quitting {
			e.PreventDefault()
			a.hideMainPanel()
		}
	})
	a.panelWin.OnFocus(func() {
		if a.panelCtrl == nil {
			return
		}
		a.panelCtrl.FocusInput()
		time.AfterFunc(30*time.Millisecond, func() {
			if a.panelWin == nil || a.panelWin.IsDestroyed() {
				return
			}
			a.panelWin.Update(func() {
				if a.panelWin != nil && !a.panelWin.IsDestroyed() && a.panelWin.IsVisible() && a.panelWin.IsFocused() && a.panelCtrl != nil {
					a.panelCtrl.FocusInput()
				}
			})
		})
	})
	a.panelWin.OnBlur(func() {
		nowNS := time.Now().UnixNano()
		if nowNS < a.dragBlurGuardNS.Load() || nowNS < a.summonBlurGuardNS.Load() {
			return
		}
		if a.isSettingsPreviewHoldActive() {
			return
		}
		if !a.cfgStore.Get().HideOnBlur || a.panelCtrl.Pinned.Peek() {
			return
		}
		time.AfterFunc(80*time.Millisecond, func() {
			if a.panelWin == nil || a.panelWin.IsDestroyed() {
				return
			}
			a.panelWin.Update(func() {
				if a.panelWin == nil || a.panelWin.IsDestroyed() || !a.panelWin.IsVisible() || a.panelWin.IsFocused() {
					return
				}
				curNS := time.Now().UnixNano()
				if curNS < a.dragBlurGuardNS.Load() || curNS < a.summonBlurGuardNS.Load() || a.isSettingsPreviewHoldActive() {
					return
				}
				if a.cfgStore.Get().HideOnBlur && !a.panelCtrl.Pinned.Peek() {
					a.lastBlurHideAtNS.Store(time.Now().UnixNano())
					a.hideMainPanel()
				}
			})
		})
	})
	a.panelWin.OnMove(a.onNativePanelMoved)
	a.panelWin.OnFileDrop(func(e *desktop.FileDropEvent) {
		if len(e.Paths) > 0 && a.panelWin != nil && !a.panelWin.IsDestroyed() {
			paths := slices.Clone(e.Paths)
			if a.panelCtrl != nil {
				a.panelCtrl.AttachFiles(paths)
			}
			a.presentMainPanel(true, false)
		}
	})

	a.superCtrl = launcherui.NewSuperPanelController(
		a.registry,
		a.hideSuperPanel,
		func() core.HostContext {
			return core.HostContext{
				CopyText:     a.safeCopyText,
				Toast:        func(string) {},
				HideLauncher: a.hideSuperPanel,
				OpenSettings: a.OpenSettings,
				OpenFeature: func(featureCode string, payload core.Payload) {
					a.ShowMainWithFeature(featureCode, payload)
				},
				OpenDetached: a.OpenFeatureDetached,
				OpenSession: func(sess core.ToolSession, asWindow bool) {
					if asWindow {
						a.openDetachedWindow(sess, nil, nil)
					} else {
						a.ShowMainWithFeature(sess.FeatureCode(), a.superCtrl.Payload.Peek())
						sess.Close()
					}
				},
			}
		},
		func(featureCode string, payload core.Payload) {
			a.ShowMainWithFeature(featureCode, payload)
		},
	)
	a.superCtrl.FixedCanvas = a.fixedPanelCanvas

	spW, spH := a.scaledSuperPanelSize()
	a.superWin = desktop.NewPanelWindow(desktop.PanelWindowOptions{
		InitialX: initX,
		InitialY: initY,
		WindowOptions: desktop.WindowOptions{
			Title:         superPanelWindowTitle,
			Hidden:        true,
			Frameless:     true,
			Transparent:   a.fixedPanelCanvas,
			DisableShadow: true,
			CornerRadius:  0,
			Width:         spW,
			Height:        spH,
			DisableResize: true,
			Page:          components.BuildWindowPageOptions(false),
			Content:       ui.View(a.superCtrl.View),
		},
	})
	a.superPres = desktop.NewPanelPresenter(a.superWin, superPanelWindowTitle, func(cloaked bool) {
		if a.superCtrl != nil && a.superCtrl.Cloaked != nil {
			a.superCtrl.Cloaked.Set(cloaked)
		}
	})
	a.superPres.SyncRule(initX, initY, true)

	appicon.ApplyWindowIcon(a.superWin)
	a.superWin.OnClose(func(e *desktop.CloseEvent) {
		if !e.Quitting {
			e.PreventDefault()
			a.hideSuperPanel()
		}
	})
	a.superWin.OnBlur(func() {
		if time.Now().UnixNano() < a.superBlurGuardNS.Load() {
			return
		}
		time.AfterFunc(80*time.Millisecond, func() {
			if a.superWin == nil || a.superWin.IsDestroyed() {
				return
			}
			a.superWin.Update(func() {
				if a.superWin == nil || a.superWin.IsDestroyed() || !a.superWin.IsVisible() || a.superWin.IsFocused() {
					return
				}
				if time.Now().UnixNano() < a.superBlurGuardNS.Load() {
					return
				}
				a.hideSuperPanel()
			})
		})
	})

	a.cfgStore.OnChange(func(updated store.Config) {
		a.applyVisualSettings(updated)
	})
	desktop.App.OnWillQuit(func(*desktop.QuitEvent) {
		if a.hotCorners != nil {
			a.hotCorners.Stop()
		}
		if a.snipHost != nil {
			a.snipHost.Shutdown()
		}
		if a.screenRecClient != nil {
			a.screenRecClient.Shutdown()
		}
		desktop.CleanupWaylandPlacement()
		_ = a.cfgStore.Flush()
		a.frecency.Flush()
		a.clipStore.Flush()
		a.noteStore.Flush()
	})

	a.registerInitialHotkeys(cfg)
	desktop.Power.OnResume(func() {
		a.schedulePostResumeRecovery("resume")
	})
	desktop.Power.OnUnlockScreen(func() {
		a.schedulePostResumeRecovery("unlock")
	})
	a.startSleepWakeWatchdog()
	a.startClipboardDaemon()
	if a.hotCorners != nil {
		a.hotCorners.Start()
	}
	a.setupTray()
	a.appsProv.RefreshAsync()

	log.Printf("myL4uncher ready in background (summon: %s, super panel: %s)", a.activeMainKey, a.activeSuperKey)

	_, hasExplicitStartupArg := ParseCLICommand(os.Args[1:])
	if !cfg.SilentStartup && !desktop.App.WasOpenedAtLogin() && !hasExplicitStartupArg {
		a.ShowMain()
	}
}

func (a *Application) broadcastUIUpdate(fn func()) {
	var wins []*desktop.Window
	if a.settingsWin != nil && !a.settingsWin.IsDestroyed() {
		wins = append(wins, a.settingsWin)
	}
	if a.panelWin != nil && !a.panelWin.IsDestroyed() {
		wins = append(wins, a.panelWin)
	}
	if a.superWin != nil && !a.superWin.IsDestroyed() {
		wins = append(wins, a.superWin)
	}
	for _, dw := range a.detachedWins {
		if dw != nil && !dw.IsDestroyed() {
			wins = append(wins, dw)
		}
	}
	if len(wins) == 0 {
		fn()
		return
	}
	target := wins[0]
	for _, w := range wins {
		if w.IsVisible() {
			target = w
			break
		}
	}
	target.Update(fn)
}

func (a *Application) applyVisualSettings(updated store.Config) {
	a.broadcastUIUpdate(func() {
		prevZoom := a.lastZoomPct
		if prevZoom <= 0 {
			prevZoom = 100
		}
		zoomChanged := updated.UIZoomPct != prevZoom
		langChanged := updated.Language != a.lastLang

		signalsDiffer := i18n.LangSignal.Peek() != updated.Language ||
			uikit.ThemeModeSignal.Peek() != updated.ThemeMode ||
			uikit.ThemeSchemeSignal.Peek() != updated.ThemeScheme ||
			uikit.FollowSystemAccentSignal.Peek() != updated.ThemeFollowSystemAccent ||
			uikit.ZoomCtrl.Percent.Peek() != updated.UIZoomPct

		a.lastZoomPct = updated.UIZoomPct
		if langChanged {
			a.lastLang = updated.Language
		}

		if !signalsDiffer && !zoomChanged && !langChanged {
			return
		}
		if i18n.LangSignal.Peek() != updated.Language {
			i18n.Set(updated.Language)
		}
		if uikit.ThemeModeSignal.Peek() != updated.ThemeMode {
			uikit.ThemeModeSignal.Set(updated.ThemeMode)
		}
		if uikit.ThemeSchemeSignal.Peek() != updated.ThemeScheme {
			uikit.ThemeSchemeSignal.Set(updated.ThemeScheme)
		}
		if uikit.FollowSystemAccentSignal.Peek() != updated.ThemeFollowSystemAccent {
			uikit.FollowSystemAccentSignal.Set(updated.ThemeFollowSystemAccent)
		}
		uikit.SyncThemeManager()
		if uikit.ZoomCtrl.Percent.Peek() != updated.UIZoomPct {
			uikit.ZoomCtrl.Set(updated.UIZoomPct)
		}

		if zoomChanged {
			if a.panelWin != nil && !a.panelWin.IsDestroyed() && a.panelPres != nil {
				if a.fixedPanelCanvas {
					cw, ch := a.scaledPanelSize(launcherui.PanelCanvasHeight)
					a.panelWin.SetSize(cw, ch)
				}
				tx, ty, visW, visH := a.computeTargetBounds(a.lastPanelLogicalH, a.isSettingsPreviewHoldActive())
				a.anchorX, a.anchorY = tx, ty
				a.lastAppliedVisW, a.lastAppliedVisH = visW, visH
				a.panelPres.MoveAndResize(tx, ty, visW, visH, true, true)
			}
			if a.superWin != nil && !a.superWin.IsDestroyed() {
				sw, sh := a.scaledSuperPanelSize()
				a.superWin.SetSize(sw, sh)
			}
			if a.settingsWin != nil && !a.settingsWin.IsDestroyed() {
				curW, curH := a.settingsWin.Size()
				if curW > 0 && curH > 0 {
					ratio := float64(updated.UIZoomPct) / float64(prevZoom)
					nw := max(a.scaleDIP(740), int(math.Round(float64(curW)*ratio)))
					nh := max(a.scaleDIP(480), int(math.Round(float64(curH)*ratio)))
					nw, nh = a.clampToWorkArea(nw, nh)
					a.settingsWin.SetSize(nw, nh)
				}
			}
		}

		if langChanged {
			a.refreshTrayMenu()
		}
	})
}

// OpenFeatureDetached opens a built-in feature directly inside a standalone detached window with full SessionContext.
func (a *Application) OpenFeatureDetached(featureCode string, payload core.Payload) {
	if featureCode == "settings.open" {
		a.OpenSettings()
		return
	}
	if featureCode == "clipboard.history" {
		a.syncPendingClipboard()
	}
	_, _, prov, ok := a.registry.LookupFeature(featureCode)
	if !ok {
		return
	}
	subSig := ui.NewSignal("")
	subPh := ui.NewSignal(i18n.T("输入子查询或内容…", "Filter or type input…"))
	onTopSig := ui.NewSignal(false)
	var toggleOnTopFn func()
	var toastFn func(string)
	var toastErrFn func(string)
	var toastUndoFn func(string, string, func())
	var closeWin func()
	sess := prov.OpenSession(core.SessionContext{
		FeatureCode:    featureCode,
		Query:          "",
		Payload:        payload,
		SubInput:       subSig,
		SubPlaceholder: subPh,
		AlwaysOnTop:    onTopSig,
		ToggleAlwaysOnTop: func() {
			if toggleOnTopFn != nil {
				toggleOnTopFn()
			}
		},
		OpenSettings:        a.OpenSettings,
		OpenSettingsSection: a.OpenSettingsSection,
		CopyText:            a.safeCopyText,
		Toast: func(msg string) {
			if toastFn != nil && msg != "" {
				toastFn(msg)
			}
		},
		ToastError: func(msg string) {
			if toastErrFn != nil && msg != "" {
				toastErrFn(msg)
			} else if toastFn != nil && msg != "" {
				toastFn(msg)
			}
		},
		ToastUndo: func(msg, actionLabel string, onUndo func()) {
			if toastUndoFn != nil && msg != "" {
				toastUndoFn(msg, actionLabel, onUndo)
			} else if toastFn != nil && msg != "" {
				toastFn(msg)
			}
		},
		RequestHide: func() {
			if closeWin != nil {
				closeWin()
			}
		},
		RequestExit: func() {
			if closeWin != nil {
				closeWin()
			}
		},
		SwitchFeature: func(nextCode string, nextPayload core.Payload) {
			a.ShowMainWithFeature(nextCode, nextPayload)
		},
	})
	if sess == nil {
		return
	}
	closeWin = a.openDetachedWindowFull(
		sess, subSig, subPh, onTopSig, &toggleOnTopFn,
		func(fn func(string)) { toastFn = fn },
		func(fn func(string)) { toastErrFn = fn },
		func(fn func(string, string, func())) { toastUndoFn = fn },
	)
}

func (a *Application) openDetachedWindow(sess core.ToolSession, subSig *ui.Signal[string], subPh *ui.Signal[string]) {
	_ = a.openDetachedWindowFull(sess, subSig, subPh, nil, nil, nil, nil, nil)
}

func (a *Application) openDetachedWindowFull(
	sess core.ToolSession,
	subSig *ui.Signal[string],
	subPh *ui.Signal[string],
	onTopSig *ui.Signal[bool],
	toggleOut *func(),
	setToast func(func(string)),
	setToastErr func(func(string)),
	setToastUndo func(func(string, string, func())),
) func() {
	if sess == nil {
		return nil
	}
	if a.panelWin != nil && !a.panelWin.IsDestroyed() && a.panelWin.IsVisible() && !a.panelCtrl.Pinned.Peek() {
		a.hideMainPanel()
	}

	winTitle := "myL4uncher — " + sess.Title()
	var win *desktop.Window
	closeWin := func() {
		if win != nil {
			win.Close()
		}
	}
	host := launcherui.NewDetachedHostWithOnTop(
		sess,
		subSig,
		subPh,
		onTopSig,
		func(onTop bool) {
			if win != nil {
				win.SetAlwaysOnTop(onTop)
			}
			desktop.SetWaylandWindowKeepAbove(winTitle, onTop)
		},
		closeWin,
	)
	host.SetToast = setToast
	host.SetToastError = setToastErr
	host.SetToastUndo = setToastUndo
	if toggleOut != nil {
		*toggleOut = host.ToggleAlwaysOnTop
	}

	prefW := 880
	if sized, ok := sess.(core.SizedToolSession); ok && sized.PreferredWidth() > 0 {
		prefW = sized.PreferredWidth()
	}
	detW, detH := a.clampToWorkArea(a.scaleDIP(prefW), a.scaleDIP(max(520, sess.PreferredHeight()+70)))
	minW, minH := a.clampToWorkArea(min(detW, a.scaleDIP(540)), min(detH, a.scaleDIP(380)))

	win = desktop.NewWindow(desktop.WindowOptions{
		Title:        winTitle,
		StateKey:     "detached:" + sess.FeatureCode(),
		Hidden:       true,
		Transparent:  false,
		CornerRadius: 0,
		Width:        detW,
		Height:       detH,
		MinWidth:     minW,
		MinHeight:    minH,
		Page:         components.BuildWindowPageOptions(false),
		Content:      ui.View(host.View),
	})
	appicon.ApplyWindowIcon(win)
	a.detachedWins = append(a.detachedWins, win)
	win.OnClosed(func() {
		a.detachedWins = slices.DeleteFunc(a.detachedWins, func(w *desktop.Window) bool { return w == win })
		sess.Close()
		reclaimMemorySoon(350 * time.Millisecond)
	})
	win.Show()
	win.Focus()
	return closeWin
}

// OpenSettingsSection opens or focuses the Settings window directly on the given section ID.
func (a *Application) OpenSettingsSection(section string) {
	a.OpenSettings()
	if section != "" && a.settingsCtrl != nil {
		if a.settingsWin != nil && !a.settingsWin.IsDestroyed() {
			a.settingsWin.Update(func() {
				if a.settingsCtrl != nil {
					a.settingsCtrl.OpenSection(section)
				}
			})
		} else {
			a.settingsCtrl.OpenSection(section)
		}
	}
}

// OpenSettings opens or focuses the visual Settings & Tool Management window.
func (a *Application) OpenSettings() {
	a.setPreviewActive(false)
	if a.panelWin != nil && !a.panelWin.IsDestroyed() && a.panelWin.IsVisible() {
		a.hideMainPanel()
	}
	if a.superWin != nil && !a.superWin.IsDestroyed() && a.superWin.IsVisible() {
		a.hideSuperPanel()
	}
	if a.settingsWin != nil && !a.settingsWin.IsDestroyed() {
		a.settingsWin.Show()
		a.settingsWin.Focus()
		return
	}

	ctrl := launcherui.NewSettingsController(a.cfgStore, a.registry, launcherui.SettingsHooks{
		ApplyTheme: applyThemeMode,
		RepositionPanel: func() {
			a.applySettingsPositionPreview(false)
		},
		PreviewMainPanel: func() {
			a.applySettingsPositionPreview(true)
		},
		DismissPanelPreview: a.dismissSettingsPreview,
		DefaultCustomPos: func() (int, int) {
			cfg := a.cfgStore.Get()
			area, _ := a.targetWorkArea(cfg, true)
			if area.Width > 0 && area.Height > 0 {
				pct := cfg.PanelOffsetYPct
				if pct <= 0 {
					pct = 22
				}
				pct = max(1, min(75, pct))
				visW, compactH := a.clampSizeToArea(area, a.scaleDIP(launcherui.PanelWidth), a.scaleDIP(launcherui.PanelCompactHeight))
				return area.X + max(0, (area.Width-visW)/2), area.Y + (max(0, area.Height-compactH)*pct)/100
			}
			return 360, 180
		},
		PreviewActiveSig:  a.previewActiveSig,
		RebindMainHotkey:  a.rebindMainHotkey,
		RebindSuperHotkey: a.rebindSuperHotkey,
		RebindToolHotkey:  a.rebindToolHotkey,
		ActiveMainHotkey: func() string {
			a.hkMu.Lock()
			defer a.hkMu.Unlock()
			return a.activeMainKey
		},
		ActiveSuperHotkey: func() string {
			a.hkMu.Lock()
			defer a.hkMu.Unlock()
			return a.activeSuperKey
		},
		PortalHotkeyNote: func() string {
			a.hkMu.Lock()
			defer a.hkMu.Unlock()
			return a.portalHotkeyNote
		},
		PortalHotkeyNoteSig: a.portalNoteSig,
		PauseHotkeys:        a.pauseHotkeys,
		ReloadApps:          a.appsProv.RefreshAsync,
		AppCount:            a.appsProv.Count,
		AppCountSig:         a.appCountSig,
		ResetFrecency:       a.frecency.Reset,
		ClearClipHistory:    a.clipStore.ClearUnpinned,
		SetMaxClipItems:     a.clipStore.SetMaxItems,
		SetOpenAtLogin:      desktop.App.SetOpenAtLogin,
		OpenDataDir:         func() { _ = desktop.Shell.OpenPath(a.dataDir) },
		SetNotesDir:         a.noteStore.SetRootDir,
		CurrentVersion:      AppVersion,
		QuitApp:             desktop.App.Quit,
	})
	a.appCountSig.Set(a.appsProv.Count())
	ctrl.RefreshOpenAtLogin()
	a.settingsCtrl = ctrl

	setW, setH := a.clampToWorkArea(a.scaleDIP(940), a.scaleDIP(680))
	setMinW, setMinH := a.clampToWorkArea(min(setW, a.scaleDIP(740)), min(setH, a.scaleDIP(480)))
	a.settingsWin = desktop.NewWindow(desktop.WindowOptions{
		Title:        "myL4uncher Settings",
		StateKey:     "settings",
		Hidden:       true,
		Transparent:  false,
		CornerRadius: 0,
		Width:        setW,
		Height:       setH,
		MinWidth:     setMinW,
		MinHeight:    setMinH,
		Page:         components.BuildWindowPageOptions(false),
		Content:      ui.View(ctrl.View),
	})
	appicon.ApplyWindowIcon(a.settingsWin)
	sw := a.settingsWin
	sw.OnBlur(func() {
		if !a.hkPausedAtomic.Load() {
			return
		}
		time.AfterFunc(60*time.Millisecond, func() {
			sw.Update(func() {
				if a.settingsWin == nil || a.settingsWin.IsDestroyed() || !a.settingsWin.IsFocused() {
					a.pauseHotkeys(false)
				}
			})
		})
	})
	a.settingsWin.OnClosed(func() {
		a.pauseHotkeys(false)
		a.dismissSettingsPreview()
		a.settingsWin = nil
		a.settingsCtrl = nil
	})
	a.settingsWin.Show()
	a.settingsWin.Focus()
}

// --- Non-Blocking Clipboard Observation ---

func (a *Application) safeCopyText(text string) {
	a.clipMu.Lock()
	a.ignoreClipUntil = time.Now().Add(450 * time.Millisecond)
	a.clipMu.Unlock()
	desktop.Clipboard.WriteText(text)
	a.clipStore.AddText(text)
}

func (a *Application) startClipboardDaemon() {
	a.clipDirty.Store(true)

	off := desktop.Clipboard.OnChanged(func() {
		a.clipMu.RLock()
		ignore := time.Now().Before(a.ignoreClipUntil)
		a.clipMu.RUnlock()
		if ignore {
			return
		}
		a.clipChangedAtNS.Store(time.Now().UnixNano())
		a.clipDirty.Store(true)
	})
	desktop.App.OnWillQuit(func(*desktop.QuitEvent) { off() })
}

func (a *Application) syncPendingClipboard() {
	if !a.clipDirty.Swap(false) {
		return
	}
	payload := a.readClipboardFormatChecked(true)
	if !payload.IsEmpty() {
		changedNS := a.clipChangedAtNS.Load()
		at := time.Now()
		if changedNS > 0 {
			at = time.Unix(0, changedNS)
		}
		a.clipMu.Lock()
		a.lastClipPayload = payload
		a.lastClipAt = at
		a.clipMu.Unlock()
	}
}

func (a *Application) readLiveClipboardPayload() core.Payload {
	wasDirty := a.clipDirty.Swap(false)
	payload := a.readClipboardFormatChecked(wasDirty)
	if wasDirty && !payload.IsEmpty() {
		a.clipMu.Lock()
		a.lastClipPayload = payload
		a.lastClipAt = time.Now()
		a.clipMu.Unlock()
	}
	return payload
}

func (a *Application) readClipboardFormatChecked(recordToStore bool) core.Payload {
	if !a.clipReading.CompareAndSwap(false, true) {
		return core.Payload{}
	}
	defer a.clipReading.Store(false)

	for _, rawFmt := range desktop.Clipboard.AvailableFormats() {
		if containsConcealedMarker(rawFmt) {
			return core.Payload{}
		}
	}

	preferred, ok := desktop.PreferredFormat(
		desktop.Clipboard.Formats(),
		desktop.FileList,
		desktop.URIList,
		desktop.PNG,
		desktop.Text,
	)
	if !ok || preferred == "" {
		return core.Payload{}
	}

	switch preferred {
	case desktop.FileList, desktop.URIList:
		if files, err := desktop.Clipboard.ReadFiles(); err == nil && len(files) > 0 {
			if recordToStore {
				a.clipStore.AddFiles(files)
			}
			return core.InspectFiles(files)
		}
	case desktop.PNG:
		if data, err := desktop.Clipboard.Read(desktop.PNG); err == nil {
			if img, err := data.Read(desktop.PNG); err == nil && len(img) > 0 {
				if recordToStore {
					a.clipStore.AddImage(img)
				}
				return core.InspectImage(img)
			}
		}
	case desktop.Text:
		if data, err := desktop.Clipboard.Read(desktop.Text); err == nil {
			if b, err := data.Read(desktop.Text); err == nil && len(b) > 0 {
				txt := string(b)
				if recordToStore {
					a.clipStore.AddText(txt)
				}
				return core.InspectText(txt)
			}
		}
	}
	return core.Payload{}
}

func containsConcealedMarker(formatName string) bool {
	lower := strings.ToLower(formatName)
	for _, marker := range []string{"concealedtype", "passwordmanager", "passwordmanagerhint", "excludeclipboardcontentfrommonitorprocessing"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// --- System Tray ---

func (a *Application) buildTrayMenu() *desktop.Menu {
	a.hkMu.Lock()
	mainKey := a.activeMainKey
	superKey := a.activeSuperKey
	a.hkMu.Unlock()

	zh := i18n.PeekZH()
	a.hkMu.Lock()
	snipKey := a.activeToolKeys["screenshot.snip"]
	pinKey := a.activeToolKeys["screenshot.pin_clipboard"]
	a.hkMu.Unlock()

	labelToggle, labelSuper, labelSnip, labelWinSnip, labelPin, labelPinsMgr, labelClip, labelPad, labelCrypto, labelKP, labelShare, labelTopo, labelRec, labelSet, labelLogin, labelRestart :=
		"Toggle myL4uncher", "Open Super Panel", "Screen Snip & Annotate", "Capture Active Window", "Pin Clipboard to Screen", "Pin Groups & Capture History…", "Clipboard History", "Markdown Notes", "Crypto & Encoding Workbench", "KeePass Vault", "HTTP File Share", "Local Network Topology", "Screen Recorder", "Settings…", "Start at Login", "Restart myL4uncher"
	if zh {
		labelToggle, labelSuper, labelSnip, labelWinSnip, labelPin, labelPinsMgr, labelClip, labelPad, labelCrypto, labelKP, labelShare, labelTopo, labelRec, labelSet, labelLogin, labelRestart =
			"呼出 / 隐藏搜索框", "打开超级面板", "屏幕框选截屏与标注", "截取活动窗口", "贴图到屏幕", "贴图分组与截图历史…", "剪贴板历史", "树形便签与加密笔记", "密码学与编码工作台", "KeePass 密码库", "HTTP 文件共享", "本地网络信息拓扑图", "屏幕录制工作台", "设置中心…", "开机自动启动", "重启应用"
	}

	return desktop.NewMenu([]*desktop.MenuItem{
		{Label: labelToggle, Accelerator: mainKey, Click: func(*desktop.MenuItem, *desktop.Window) { a.ToggleMain() }},
		{Label: labelSuper, Accelerator: superKey, Click: func(*desktop.MenuItem, *desktop.Window) { a.ToggleSuperPanel() }},
		desktop.Separator(),
		{Label: labelClip, Click: func(*desktop.MenuItem, *desktop.Window) { a.ShowMainWithFeature("clipboard.history", core.Payload{}) }},
		{Label: labelPad, Click: func(*desktop.MenuItem, *desktop.Window) { a.ShowMainWithFeature("notes.scratchpad", core.Payload{}) }},
		{Label: labelCrypto, Click: func(*desktop.MenuItem, *desktop.Window) { a.ShowMainWithFeature("crypto.workbench", core.Payload{}) }},
		{Label: labelKP, Click: func(*desktop.MenuItem, *desktop.Window) { a.ShowMainWithFeature("keepass.vault", core.Payload{}) }},
		{Label: labelShare, Click: func(*desktop.MenuItem, *desktop.Window) { a.ShowMainWithFeature("fileshare.http", core.Payload{}) }},
		{Label: labelSnip, Accelerator: snipKey, Click: func(*desktop.MenuItem, *desktop.Window) { a.ShowMainWithFeature("screenshot.snip", core.Payload{}) }},
		{Label: labelWinSnip, Click: func(*desktop.MenuItem, *desktop.Window) {
			if a.snipHost != nil {
				a.snipHost.StartActiveWindowSnip()
			}
		}},
		{Label: labelPin, Accelerator: pinKey, Click: func(*desktop.MenuItem, *desktop.Window) {
			if a.snipHost != nil && a.snipHost.IsActive() {
				a.ShowMainWithFeature("screenshot.pin_clipboard", core.Payload{})
				return
			}
			a.ShowMainWithFeature("screenshot.pin_clipboard", a.readLiveClipboardPayload())
		}},
		{Label: labelPinsMgr, Click: func(*desktop.MenuItem, *desktop.Window) { a.ShowMainWithFeature("screenshot.studio", core.Payload{}) }},
		{Label: labelRec, Click: func(*desktop.MenuItem, *desktop.Window) { a.ShowMainWithFeature("screenrec.studio", core.Payload{}) }},
		desktop.Separator(),
		{Label: labelTopo, Click: func(*desktop.MenuItem, *desktop.Window) { a.ShowMainWithFeature("nettopo.local", core.Payload{}) }},
		desktop.Separator(),
		{Label: labelSet, Accelerator: "CmdOrCtrl+,", Click: func(*desktop.MenuItem, *desktop.Window) { a.OpenSettings() }},
		{
			Label:   labelLogin,
			Type:    desktop.MenuItemCheckbox,
			Checked: desktop.App.OpenAtLogin(),
			Click: func(it *desktop.MenuItem, _ *desktop.Window) {
				if err := desktop.App.SetOpenAtLogin(it.Checked); err != nil {
					log.Printf("open at login: %v", err)
				}
			},
		},
		desktop.Separator(),
		{Label: labelRestart, Click: func(*desktop.MenuItem, *desktop.Window) { a.RestartApp() }},
		{Role: desktop.RoleQuit},
	})
}

const relaunchWaitPIDFlag = "--relaunch-wait-pid"

// StripInternalLaunchArgs strips internal relaunch/worker flags before CLI parsing.
func StripInternalLaunchArgs(args []string) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if args[i] == relaunchWaitPIDFlag {
			i++
			continue
		}
		if strings.HasPrefix(args[i], relaunchWaitPIDFlag+"=") {
			continue
		}
		out = append(out, args[i])
	}
	return out
}

// WaitForRelaunchParent waits briefly for the previous process to exit when restarted from the tray.
func WaitForRelaunchParent(args []string) bool {
	var raw string
	for i := 0; i < len(args); i++ {
		if args[i] == relaunchWaitPIDFlag && i+1 < len(args) {
			raw = args[i+1]
			break
		}
		if strings.HasPrefix(args[i], relaunchWaitPIDFlag+"=") {
			raw = strings.TrimPrefix(args[i], relaunchWaitPIDFlag+"=")
			break
		}
	}
	if raw == "" {
		return false
	}
	time.Sleep(350 * time.Millisecond)
	return true
}

// RestartApp flushes persistent state, launches a fresh instance waiting for lock release, and quits cleanly.
func (a *Application) RestartApp() {
	exe, err := os.Executable()
	if err != nil || strings.TrimSpace(exe) == "" {
		log.Printf("restart: resolve executable failed: %v", err)
		return
	}
	if a.hotCorners != nil {
		a.hotCorners.Stop()
	}
	if a.snipHost != nil {
		a.snipHost.Shutdown()
	}
	if a.screenRecClient != nil {
		a.screenRecClient.Shutdown()
	}
	_ = a.cfgStore.Flush()
	a.frecency.Flush()
	a.clipStore.Flush()
	a.noteStore.Flush()

	cmd := exec.Command(exe, relaunchWaitPIDFlag, strconv.Itoa(os.Getpid()))
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		log.Printf("restart: spawn failed: %v", err)
		return
	}
	desktop.App.Quit()
}

func (a *Application) refreshTrayMenu() {
	if a.tray == nil {
		return
	}
	a.hkMu.Lock()
	mainKey := a.activeMainKey
	superKey := a.activeSuperKey
	a.hkMu.Unlock()
	sig := mainKey + "|" + superKey + "|" + i18n.LangSignal.Peek()
	if sig == a.lastTraySignature {
		return
	}
	a.lastTraySignature = sig
	a.tray.SetToolTip("myL4uncher (" + uikit.FormatShortcut(mainKey) + ")")
	a.trayMenu = a.buildTrayMenu()
	if runtime.GOOS == "linux" {
		a.tray.SetMenu(a.trayMenu)
	}
}

func (a *Application) dispatchQuickAction(action string) {
	switch action {
	case "", store.TrayActionNone:
		return
	case store.TrayActionToggleMain, "main.toggle":
		a.ToggleMain()
	case store.TrayActionSuperPanel, "super.toggle":
		a.ToggleSuperPanel()
	case store.TrayActionSnip, "screenshot.snip":
		a.ShowMainWithFeature("screenshot.snip", core.Payload{})
	case store.TrayActionSnipLast, "screenshot.repeat_last":
		a.ShowMainWithFeature("screenshot.repeat_last", core.Payload{})
	case store.TrayActionPinClipboard, "screenshot.pin_clipboard":
		if a.snipHost != nil && a.snipHost.IsActive() {
			a.ShowMainWithFeature("screenshot.pin_clipboard", core.Payload{})
			return
		}
		a.ShowMainWithFeature("screenshot.pin_clipboard", a.readLiveClipboardPayload())
	case store.TrayActionTogglePins, "screenshot.toggle_pins":
		a.ShowMainWithFeature("screenshot.toggle_pins", core.Payload{})
	case store.TrayActionSettings, "settings.open":
		a.OpenSettings()
	case store.TrayActionMenu:
		if a.tray != nil && a.trayMenu != nil {
			a.tray.SetMenu(a.trayMenu)
			if runtime.GOOS != "linux" {
				defer a.tray.SetMenu(nil)
			}
			a.tray.PopUpMenu()
		}
	default:
		// Support dispatching any built-in feature code directly!
		a.ShowMainWithFeature(action, core.Payload{})
	}
}

func (a *Application) onTrayPrimaryClick() {
	cfg := a.cfgStore.Get()
	leftAct := cfg.TrayLeftClickAction
	dblAct := cfg.TrayDoubleClickAction
	if dblAct == "" || dblAct == store.TrayActionNone || dblAct == leftAct {
		a.dispatchQuickAction(leftAct)
		return
	}
	a.trayClickMu.Lock()
	if a.trayClickTimer != nil {
		a.trayClickTimer.Stop()
		a.trayClickTimer = nil
		a.trayClickMu.Unlock()
		a.dispatchQuickAction(dblAct)
		return
	}
	a.trayClickTimer = time.AfterFunc(260*time.Millisecond, func() {
		a.trayClickMu.Lock()
		a.trayClickTimer = nil
		a.trayClickMu.Unlock()
		a.broadcastUIUpdate(func() {
			a.dispatchQuickAction(leftAct)
		})
	})
	a.trayClickMu.Unlock()
}

func (a *Application) setupTray() {
	a.hkMu.Lock()
	initMainKey := a.activeMainKey
	initSuperKey := a.activeSuperKey
	a.hkMu.Unlock()

	tray, err := desktop.NewTray(desktop.TrayOptions{
		Icon:           buildTrayIconPNG(),
		IconIsTemplate: runtime.GOOS == "darwin",
		ToolTip:        "myL4uncher (" + uikit.FormatShortcut(initMainKey) + ")",
	})
	if err != nil {
		log.Printf("system tray unavailable: %v", err)
		return
	}
	a.tray = tray
	a.trayMenu = a.buildTrayMenu()
	a.lastTraySignature = initMainKey + "|" + initSuperKey + "|" + i18n.LangSignal.Peek()

	if runtime.GOOS == "linux" {
		tray.SetMenu(a.trayMenu)
		tray.OnClick(a.onTrayPrimaryClick)
	} else {
		tray.OnClick(a.onTrayPrimaryClick)
		tray.OnRightClick(func() {
			act := a.cfgStore.Get().TrayRightClickAction
			if act == "" || act == store.TrayActionMenu {
				tray.SetMenu(a.trayMenu)
				defer tray.SetMenu(nil)
				tray.PopUpMenu()
				return
			}
			a.dispatchQuickAction(act)
		})
	}

	desktop.App.OnWillQuit(func(*desktop.QuitEvent) {
		tray.Destroy()
	})
}

func applyThemeMode(mode string) {
	switch mode {
	case "light":
		desktop.Theme.SetSource(desktop.ThemeLight)
	case "dark":
		desktop.Theme.SetSource(desktop.ThemeDark)
	default:
		desktop.Theme.SetSource(desktop.ThemeSystem)
	}
}

func resolveDataDir() string {
	if custom := strings.TrimSpace(os.Getenv("MYL4UNCHER_DATA_DIR")); custom != "" {
		return custom
	}
	if dir, err := desktop.App.Path(desktop.PathUserData); err == nil && dir != "" {
		return dir
	}
	if cfgDir, err := os.UserConfigDir(); err == nil && cfgDir != "" {
		return filepath.Join(cfgDir, "myL4uncher")
	}
	return filepath.Join(os.TempDir(), "myL4uncher")
}

func buildTrayIconPNG() []byte {
	if runtime.GOOS != "darwin" {
		if png32 := appicon.PNG32(); len(png32) > 0 {
			return png32
		}
	}
	const sz = 32
	img := image.NewNRGBA(image.Rect(0, 0, sz, sz))

	bg := color.NRGBA{R: 79, G: 124, B: 255, A: 255}
	fg := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	if runtime.GOOS == "darwin" {
		fg = color.NRGBA{R: 0, G: 0, B: 0, A: 255}
	}

	if runtime.GOOS != "darwin" {
		for y := 2; y < sz-2; y++ {
			for x := 2; x < sz-2; x++ {
				img.SetNRGBA(x, y, bg)
			}
		}
	}

	pointInTri := func(px, py, ax, ay, bx, by, cx, cy float64) bool {
		d1 := (px-bx)*(ay-by) - (ax-bx)*(py-by)
		d2 := (px-cx)*(by-cy) - (bx-cx)*(py-cy)
		d3 := (px-ax)*(cy-ay) - (cx-ax)*(py-ay)
		hasNeg := (d1 < 0) || (d2 < 0) || (d3 < 0)
		hasPos := (d1 > 0) || (d2 > 0) || (d3 > 0)
		return !(hasNeg && hasPos)
	}

	for y := 0; y < sz; y++ {
		for x := 0; x < sz; x++ {
			fx, fy := float64(x)+0.5, float64(y)+0.5
			upper := pointInTri(fx, fy, 18.5, 5.0, 9.0, 17.5, 16.8, 17.5)
			lower := pointInTri(fx, fy, 13.5, 27.0, 23.0, 14.5, 15.2, 14.5)
			if upper || lower {
				img.SetNRGBA(x, y, fg)
			}
		}
	}

	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}
