package app

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/scriptk1d/myL4uncher/internal/builtin/apps"
	"github.com/scriptk1d/myL4uncher/internal/builtin/calc"
	"github.com/scriptk1d/myL4uncher/internal/builtin/clipboard"
	"github.com/scriptk1d/myL4uncher/internal/builtin/codec"
	"github.com/scriptk1d/myL4uncher/internal/builtin/colornotes"
	"github.com/scriptk1d/myL4uncher/internal/builtin/navigator"
	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/platformfx"
	"github.com/scriptk1d/myL4uncher/internal/search"
	"github.com/scriptk1d/myL4uncher/internal/store"
	launcherui "github.com/scriptk1d/myL4uncher/internal/ui"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/nothing/components"
)

var (
	defaultMainShortcuts  = []string{"Alt+Space", "Alt+Shift+Space", "CmdOrCtrl+Alt+Shift+Space"}
	defaultSuperShortcuts = []string{"Alt+Shift+C", "Ctrl+Space", "CmdOrCtrl+Shift+Space"}
)

// Application coordinates stores, built-in providers, global shortcuts, system tray,
// non-blocking clipboard observation, official MyGo Vibrancy, and all four native UI surfaces.
type Application struct {
	dataDir   string
	cfgStore  *store.ConfigStore
	frecency  *search.FrecencyTracker
	clipStore *store.ClipboardStore
	noteStore *store.NotesStore
	registry  *core.Registry
	appsProv  *apps.Provider

	panelWin          *mygo.Window
	panelCtrl         *launcherui.PanelController
	superWin          *mygo.Window
	superCtrl         *launcherui.SuperPanelController
	settingsWin       *mygo.Window
	settingsCtrl      *launcherui.SettingsController
	detachedWins      []*mygo.Window
	tray              *mygo.Tray
	trayMenu          *mygo.Menu
	lastTraySignature string
	lastLang          string
	lastZoomPct       int
	lastWindowOpacity float64
	lastGaussianBlur  bool
	lastBlurStyle     string
	lastBlurChildren  bool
	lastPanelLogicalH int
	lastPanelRegionW  int
	lastPanelRegionH  int
	fixedPanelCanvas  bool
	panelTopX         int
	panelTopY         int
	hasPanelTopAnchor bool

	appCountSig   *ui.Signal[int]
	portalNoteSig *ui.Signal[string]

	isPositioningMain atomic.Bool
	dragGuardUntilNS  atomic.Int64
	dragFocusSeq      atomic.Uint64
	lastBlurHideAt    time.Time

	hkMu             sync.Mutex
	activeMainKey    string
	activeSuperKey   string
	activeToolKeys   map[string]string // featureCode -> accelerator
	portalHotkeyNote string
	hotkeysPaused    bool

	clipMu          sync.RWMutex
	clipDirty       atomic.Bool
	clipReading     atomic.Bool
	clipChangedAtNS atomic.Int64
	lastClipPayload core.Payload
	lastClipAt      time.Time
	ignoreClipUntil time.Time
}

// New initializes the launcher stores, upstream `nothing` theme/zoom signals, and built-in tool registry.
func New() *Application {
	dataDir := resolveDataDir()
	cfgStore := store.NewConfigStore(filepath.Join(dataDir, "config.json"))
	cfg := cfgStore.Get()

	// Sync reactive global appearance, `nothing` OKLab theme, and language signals before any view mounts.
	i18n.Set(cfg.Language)
	uikit.OpacitySignal.Set(cfg.WindowOpacity)
	uikit.GaussianBlurSignal.Set(cfg.GaussianBlur)
	uikit.BlurStyleSignal.Set(cfg.BlurStyle)
	uikit.BlurChildWindowsSignal.Set(cfg.BlurChildWindows)
	uikit.ThemeModeSignal.Set(cfg.ThemeMode)
	uikit.ThemeSchemeSignal.Set(cfg.ThemeScheme)
	uikit.SyncThemeManager()
	uikit.ZoomCtrl.Set(cfg.UIZoomPct)

	frecency := search.NewFrecencyTracker(filepath.Join(dataDir, "frecency.json"))
	clipStore := store.NewClipboardStore(filepath.Join(dataDir, "clipboard"), cfg.ClipboardMaxItems)
	noteStore := store.NewNotesStore(filepath.Join(dataDir, "notes.json"))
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
		lastWindowOpacity: cfg.WindowOpacity,
		lastGaussianBlur:  cfg.GaussianBlur,
		lastBlurStyle:     cfg.BlurStyle,
		lastBlurChildren:  cfg.BlurChildWindows,
		lastPanelLogicalH: launcherui.PanelCompactHeight,
		appCountSig:       ui.NewSignal(0),
		portalNoteSig:     ui.NewSignal(""),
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
	registry.Register(colornotes.NewProvider(noteStore))

	applyThemeMode(cfg.ThemeMode)
	return a
}

// ApplyEarlyTheme configures MyGo's ThemeSource prior to App.Run.
func (a *Application) ApplyEarlyTheme() {
	applyThemeMode(a.cfgStore.Get().ThemeMode)
}

// Ready is invoked inside mygo.App.WhenReady on the main thread.
func (a *Application) Ready() {
	cfg := a.cfgStore.Get()

	uikit.SystemDarkSignal.Set(mygo.Theme.IsDark())
	uikit.SyncThemeManager()
	mygo.Theme.OnUpdated(func() {
		isDark := mygo.Theme.IsDark()
		a.broadcastUIUpdate(func() {
			uikit.SystemDarkSignal.Set(isDark)
			uikit.SyncThemeManager()
		})
	})

	a.panelCtrl = launcherui.NewPanelController(a.registry, launcherui.PanelCallbacks{
		OnHide: func() {
			if a.panelWin != nil {
				a.panelWin.Hide()
			}
		},
		OnDragArm: func() {
			a.dragGuardUntilNS.Store(time.Now().Add(900 * time.Millisecond).UnixNano())
		},
		OnResizeHeight: func(heightDIP int) {
			if heightDIP <= 0 {
				heightDIP = launcherui.PanelCompactHeight
			}
			a.lastPanelLogicalH = heightDIP
			a.syncMainPanelGeometry(heightDIP)
		},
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

	vibrancy := platformfx.VibrancyForStyle(cfg.GaussianBlur && cfg.WindowOpacity < 0.999, cfg.BlurStyle)

	a.fixedPanelCanvas = platformfx.UseFixedPanelCanvas()
	a.panelCtrl.FixedCanvas = a.fixedPanelCanvas
	initPanelW, initPanelH := a.scaledPanelSize(launcherui.PanelCompactHeight)
	if a.fixedPanelCanvas {
		initPanelW, initPanelH = a.scaledPanelSize(launcherui.PanelCanvasHeight)
	}

	// Official MyGo launcher panel setup (`examples/launcher/main.go`), with 0px sharp corners.
	// On Linux (Wayland/X11), `panelWin` keeps a fixed transparent canvas height (`PanelCanvasHeight`)
	// and clips input + compositor blur to the active top region so Wayland never recenters the input box.
	a.panelWin = mygo.NewWindow(mygo.WindowOptions{
		Title:         "myL4uncher",
		Panel:         true,
		Hidden:        true,
		Frameless:     true,
		Transparent:   true,
		DisableShadow: true,
		Vibrancy:      vibrancy,
		CornerRadius:  0,
		Width:         initPanelW,
		Height:        initPanelH,
		DisableResize: true,
		Page:          components.BuildWindowPageOptions(false),
		Content:       ui.View(a.panelCtrl.View),
	})
	a.syncMainPanelGeometry(launcherui.PanelCompactHeight)
	platformfx.AttachBlurLifecycle(a.panelWin, func() (bool, string) {
		c := a.cfgStore.Get()
		return c.GaussianBlur && c.WindowOpacity < 0.999, c.BlurStyle
	})
	a.panelWin.OnClose(func(e *mygo.CloseEvent) {
		if !e.Quitting {
			e.PreventDefault()
			a.panelWin.Hide()
		}
	})
	a.panelWin.OnFocus(func() {
		if a.panelCtrl != nil && a.panelCtrl.ActiveSession.Peek() == nil {
			a.panelCtrl.FocusInput()
		}
	})
	// Follow MyGo's official launcher blur rule (`examples/launcher/main.go` & `docs-zh/launchers.md`):
	// never keep a Wayland layer-shell `Panel: true` window visible when focus moves to Settings or
	// another window, guarding only transient FocusOut events during an active pointer window-move grab.
	a.panelWin.OnBlur(func() {
		if time.Now().UnixNano() < a.dragGuardUntilNS.Load() {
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
				if time.Now().UnixNano() < a.dragGuardUntilNS.Load() {
					return
				}
				if a.cfgStore.Get().HideOnBlur && !a.panelCtrl.Pinned.Peek() {
					a.lastBlurHideAt = time.Now()
					a.panelWin.Hide()
				}
			})
		})
	})
	a.panelWin.OnMove(func() {
		if a.isPositioningMain.Load() || a.panelWin == nil || !a.panelWin.IsVisible() {
			return
		}
		a.dragGuardUntilNS.Store(time.Now().Add(700 * time.Millisecond).UnixNano())
		seq := a.dragFocusSeq.Add(1)
		time.AfterFunc(260*time.Millisecond, func() {
			if a.dragFocusSeq.Load() != seq || a.panelWin == nil || a.panelWin.IsDestroyed() {
				return
			}
			a.panelWin.Update(func() {
				if a.panelWin != nil && !a.panelWin.IsDestroyed() && a.panelWin.IsVisible() {
					a.panelWin.Focus()
					a.panelCtrl.FocusInput()
				}
			})
		})
		x, y := a.panelWin.Position()
		a.panelTopX, a.panelTopY, a.hasPanelTopAnchor = x, y, true
		cur := a.cfgStore.Get()
		if cur.HasCustomPanelPos && cur.PanelPositionMode == store.PositionCustom && cur.PanelCustomX == x && cur.PanelCustomY == y {
			return
		}
		_ = a.cfgStore.Update(func(c *store.Config) {
			c.PanelPositionMode = store.PositionCustom
			c.PanelCustomX = x
			c.PanelCustomY = y
			c.HasCustomPanelPos = true
		})
		if a.settingsWin != nil && !a.settingsWin.IsDestroyed() && a.settingsCtrl != nil {
			a.settingsWin.Update(func() {
				a.settingsCtrl.SyncPanelCoords(store.PositionCustom, x, y)
			})
		}
	})
	a.panelWin.OnFileDrop(func(e *mygo.FileDropEvent) {
		if len(e.Paths) > 0 {
			a.panelCtrl.AttachFiles(e.Paths)
			a.panelWin.Show()
			a.panelWin.Focus()
		}
	})

	a.superCtrl = launcherui.NewSuperPanelController(
		a.registry,
		func() {
			if a.superWin != nil {
				a.superWin.Hide()
			}
		},
		func() core.HostContext {
			return core.HostContext{
				CopyText:     a.safeCopyText,
				Toast:        func(string) {},
				HideLauncher: func() { a.superWin.Hide() },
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

	a.superWin = mygo.NewWindow(mygo.WindowOptions{
		Title:         "myL4uncher Super Panel",
		Panel:         true,
		Hidden:        true,
		Frameless:     true,
		Transparent:   true,
		DisableShadow: true,
		Vibrancy:      vibrancy,
		CornerRadius:  0,
		Width:         a.scaleDIP(launcherui.SuperPanelWidth),
		Height:        a.scaleDIP(launcherui.SuperPanelHeight),
		DisableResize: true,
		Page:          components.BuildWindowPageOptions(false),
		Content:       ui.View(a.superCtrl.View),
	})
	platformfx.AttachBlurLifecycle(a.superWin, func() (bool, string) {
		c := a.cfgStore.Get()
		return c.GaussianBlur && c.WindowOpacity < 0.999, c.BlurStyle
	})
	a.superWin.OnClose(func(e *mygo.CloseEvent) {
		if !e.Quitting {
			e.PreventDefault()
			a.superWin.Hide()
		}
	})
	a.superWin.OnBlur(func() { a.superWin.Hide() })

	a.cfgStore.OnChange(func(updated store.Config) {
		a.applyVisualSettings(updated)
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		_ = a.cfgStore.Flush()
		a.frecency.Flush()
		a.clipStore.Flush()
		a.noteStore.Flush()
	})

	a.registerInitialHotkeys(cfg)
	a.startClipboardDaemon()
	a.setupTray()
	a.appsProv.RefreshAsync()

	log.Printf("myL4uncher ready in background (summon: %s, super panel: %s)", a.activeMainKey, a.activeSuperKey)

	if !cfg.SilentStartup && !mygo.App.WasOpenedAtLogin() {
		a.ShowMain()
	}
}

func (a *Application) scaleDIP(logical int) int {
	z := float64(uikit.ZoomCtrl.Percent.Peek()) / 100.0
	if z <= 0 {
		z = 1.0
	}
	return int(math.Ceil(float64(logical) * z))
}

func (a *Application) clampToWorkArea(w, h int) (int, int) {
	cursor := mygo.Screen.CursorScreenPoint()
	area := mygo.Screen.DisplayNearestPoint(cursor).WorkArea
	if area.Width > 32 && w > area.Width-24 {
		w = area.Width - 24
	}
	if area.Height > 32 && h > area.Height-32 {
		h = area.Height - 32
	}
	return w, h
}

func (a *Application) scaledPanelSize(logicalH int) (int, int) {
	if logicalH <= 0 {
		logicalH = launcherui.PanelCompactHeight
	}
	return a.clampToWorkArea(a.scaleDIP(launcherui.PanelWidth), a.scaleDIP(logicalH))
}

func (a *Application) scaledSuperPanelSize() (int, int) {
	return a.clampToWorkArea(a.scaleDIP(launcherui.SuperPanelWidth), a.scaleDIP(launcherui.SuperPanelHeight))
}

// broadcastUIUpdate posts fn once to the main UI thread via an active window context.
func (a *Application) broadcastUIUpdate(fn func()) {
	var wins []*mygo.Window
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
	prevZoom := a.lastZoomPct
	if prevZoom <= 0 {
		prevZoom = 100
	}
	zoomChanged := updated.UIZoomPct != prevZoom
	osBlurChanged := updated.GaussianBlur != a.lastGaussianBlur ||
		updated.BlurChildWindows != a.lastBlurChildren ||
		updated.BlurStyle != a.lastBlurStyle ||
		(updated.WindowOpacity >= 0.999) != (a.lastWindowOpacity >= 0.999)
	langChanged := updated.Language != a.lastLang

	signalsDiffer := i18n.LangSignal.Peek() != updated.Language ||
		uikit.OpacitySignal.Peek() != updated.WindowOpacity ||
		uikit.GaussianBlurSignal.Peek() != updated.GaussianBlur ||
		uikit.BlurStyleSignal.Peek() != updated.BlurStyle ||
		uikit.BlurChildWindowsSignal.Peek() != updated.BlurChildWindows ||
		uikit.ThemeModeSignal.Peek() != updated.ThemeMode ||
		uikit.ThemeSchemeSignal.Peek() != updated.ThemeScheme ||
		uikit.ZoomCtrl.Percent.Peek() != updated.UIZoomPct

	a.lastZoomPct = updated.UIZoomPct
	a.lastWindowOpacity = updated.WindowOpacity
	a.lastGaussianBlur = updated.GaussianBlur
	a.lastBlurStyle = updated.BlurStyle
	a.lastBlurChildren = updated.BlurChildWindows
	if langChanged {
		a.lastLang = updated.Language
	}

	// Avoid redundant main-queue `target.Update` storms when SettingsController already mutated
	// shared reactive signals synchronously on the main thread (such as during rapid slider drags).
	if !signalsDiffer && !zoomChanged && !osBlurChanged && !langChanged {
		return
	}

	a.broadcastUIUpdate(func() {
		if i18n.LangSignal.Peek() != updated.Language {
			i18n.Set(updated.Language)
		}
		if uikit.OpacitySignal.Peek() != updated.WindowOpacity {
			uikit.OpacitySignal.Set(updated.WindowOpacity)
		}
		if uikit.GaussianBlurSignal.Peek() != updated.GaussianBlur {
			uikit.GaussianBlurSignal.Set(updated.GaussianBlur)
		}
		if uikit.BlurStyleSignal.Peek() != updated.BlurStyle {
			uikit.BlurStyleSignal.Set(updated.BlurStyle)
		}
		if uikit.BlurChildWindowsSignal.Peek() != updated.BlurChildWindows {
			uikit.BlurChildWindowsSignal.Set(updated.BlurChildWindows)
		}
		if uikit.ThemeModeSignal.Peek() != updated.ThemeMode {
			uikit.ThemeModeSignal.Set(updated.ThemeMode)
		}
		if uikit.ThemeSchemeSignal.Peek() != updated.ThemeScheme {
			uikit.ThemeSchemeSignal.Set(updated.ThemeScheme)
		}
		uikit.SyncThemeManager()
		if uikit.ZoomCtrl.Percent.Peek() != updated.UIZoomPct {
			uikit.ZoomCtrl.Set(updated.UIZoomPct)
		}

		if zoomChanged {
			if a.panelWin != nil && !a.panelWin.IsDestroyed() {
				if a.fixedPanelCanvas {
					cw, ch := a.scaledPanelSize(launcherui.PanelCanvasHeight)
					a.panelWin.SetSize(cw, ch)
					a.lastPanelRegionW, a.lastPanelRegionH = 0, 0
					a.syncMainPanelGeometry(a.lastPanelLogicalH)
				} else {
					a.syncMainPanelGeometry(a.lastPanelLogicalH)
				}
				if a.panelWin.IsVisible() {
					a.positionMainPanel()
				}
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

		if osBlurChanged {
			mainBlur := updated.GaussianBlur && updated.WindowOpacity < 0.999
			platformfx.ApplyWindowBlur(a.panelWin, mainBlur, updated.BlurStyle)
			platformfx.ApplyWindowBlur(a.superWin, mainBlur, updated.BlurStyle)
			childBlur := mainBlur && updated.BlurChildWindows
			if a.settingsWin != nil && !a.settingsWin.IsDestroyed() {
				platformfx.ApplyWindowBlur(a.settingsWin, childBlur, updated.BlurStyle)
			}
			for _, dw := range a.detachedWins {
				if dw != nil && !dw.IsDestroyed() {
					platformfx.ApplyWindowBlur(dw, childBlur, updated.BlurStyle)
				}
			}
		}

		if langChanged {
			a.refreshTrayMenu()
		}
	})
}

// ToggleMain hides or summons the Main Floating Panel (`Alt+Space` press once = summon, press again = close).
func (a *Application) ToggleMain() {
	if a.panelWin == nil {
		return
	}
	if a.panelWin.IsVisible() {
		a.lastBlurHideAt = time.Time{}
		a.panelWin.Hide()
		return
	}
	if !a.lastBlurHideAt.IsZero() && time.Since(a.lastBlurHideAt) < 220*time.Millisecond {
		a.lastBlurHideAt = time.Time{}
		return
	}
	a.ShowMain()
}

// ShowMain positions the Main Floating Panel according to user settings and focuses its input.
func (a *Application) ShowMain() {
	if a.panelWin == nil {
		return
	}
	if a.superWin != nil && a.superWin.IsVisible() {
		a.superWin.Hide()
	}

	var recent core.Payload
	autoSec := a.cfgStore.Get().AutoAttachClipboardSec
	if autoSec > 0 {
		if changedNS := a.clipChangedAtNS.Load(); changedNS > 0 && time.Since(time.Unix(0, changedNS)) <= time.Duration(autoSec)*time.Second {
			a.syncPendingClipboard()
		}
		a.clipMu.RLock()
		if !a.lastClipPayload.IsEmpty() && !a.lastClipAt.IsZero() && time.Since(a.lastClipAt) <= time.Duration(autoSec)*time.Second {
			recent = a.lastClipPayload
		}
		a.clipMu.RUnlock()
	}

	a.panelCtrl.PrepareSummon(recent)
	a.positionMainPanel()
	a.panelWin.Show()
	a.panelWin.Focus()
	a.panelCtrl.FocusInput()
}

// ShowMainWithFeature summons the Main Floating Panel directly mounted to featureCode.
func (a *Application) ShowMainWithFeature(featureCode string, payload core.Payload) {
	if a.panelWin == nil {
		return
	}
	if a.superWin != nil && a.superWin.IsVisible() {
		a.superWin.Hide()
	}
	if featureCode == "clipboard.history" {
		a.syncPendingClipboard()
	}
	if a.panelCtrl.MountFeature(featureCode, payload) {
		if featureCode != "settings.open" {
			a.positionMainPanel()
			a.panelWin.Show()
			a.panelWin.Focus()
			a.panelCtrl.FocusInput()
		}
	}
}

func (a *Application) syncMainPanelGeometry(heightDIP int) {
	if a.panelWin == nil || a.panelWin.IsDestroyed() {
		return
	}
	if heightDIP <= 0 {
		heightDIP = launcherui.PanelCompactHeight
	}
	targetW, targetH := a.scaledPanelSize(heightDIP)
	if a.fixedPanelCanvas {
		if targetW == a.lastPanelRegionW && targetH == a.lastPanelRegionH {
			return
		}
		a.lastPanelRegionW, a.lastPanelRegionH = targetW, targetH
		a.panelWin.SetInputRegion([]mygo.Rectangle{{X: 0, Y: 0, Width: targetW, Height: targetH}})
		cfg := a.cfgStore.Get()
		platformfx.SetWindowBlurRegion(a.panelWin, cfg.GaussianBlur && cfg.WindowOpacity < 0.999, cfg.BlurStyle, targetW, targetH)
		return
	}
	b := a.panelWin.Bounds()
	topX, topY := b.X, b.Y
	if a.hasPanelTopAnchor {
		topX, topY = a.panelTopX, a.panelTopY
	}
	if b.Width != targetW || b.Height != targetH || b.X != topX || b.Y != topY {
		a.isPositioningMain.Store(true)
		a.panelWin.SetBounds(mygo.Rectangle{X: topX, Y: topY, Width: targetW, Height: targetH})
		cfg := a.cfgStore.Get()
		platformfx.ApplyWindowBlur(a.panelWin, cfg.GaussianBlur && cfg.WindowOpacity < 0.999, cfg.BlurStyle)
		time.AfterFunc(80*time.Millisecond, func() {
			a.isPositioningMain.Store(false)
		})
	}
}

func (a *Application) positionMainPanel() {
	if a.panelWin == nil {
		return
	}
	cfg := a.cfgStore.Get()
	cursor := mygo.Screen.CursorScreenPoint()
	d := mygo.Screen.DisplayNearestPoint(cursor)
	area := d.WorkArea
	visW, visH := a.scaledPanelSize(max(launcherui.PanelCompactHeight, a.lastPanelLogicalH))

	var x, y int
	switch {
	case cfg.PanelPositionMode == store.PositionCustom && cfg.HasCustomPanelPos:
		dCustom := mygo.Screen.DisplayNearestPoint(mygo.Point{X: cfg.PanelCustomX, Y: cfg.PanelCustomY})
		if dCustom.WorkArea.Width > 0 {
			area = dCustom.WorkArea
		}
		x = cfg.PanelCustomX
		y = cfg.PanelCustomY
	case cfg.PanelPositionMode == store.PositionCenter:
		// Anchor top Y to a constant reference height (rather than current result count)
		// so the input bar never jumps vertically across queries or re-summons.
		anchorH := min(area.Height, a.scaleDIP(320))
		x = area.X + (area.Width-visW)/2
		y = area.Y + (area.Height-anchorH)/2
	case cfg.PanelPositionMode == store.PositionCursor:
		x = cursor.X - visW/2
		y = cursor.Y - a.scaleDIP(28)
	default: // PositionTopCenter
		pct := max(5, min(75, cfg.PanelOffsetYPct))
		x = area.X + (area.Width-visW)/2
		y = area.Y + (area.Height*pct)/100
	}

	if area.Width > 0 && area.Height > 0 {
		maxX := max(area.X, area.X+area.Width-min(visW, area.Width))
		maxY := max(area.Y, area.Y+area.Height-min(visH, area.Height))
		x = max(area.X, min(x, maxX))
		y = max(area.Y, min(y, maxY))
	}

	a.panelTopX, a.panelTopY, a.hasPanelTopAnchor = x, y, true
	a.isPositioningMain.Store(true)
	if a.fixedPanelCanvas {
		a.panelWin.SetPosition(x, y)
	} else {
		a.panelWin.SetBounds(mygo.Rectangle{X: x, Y: y, Width: visW, Height: visH})
	}
	time.AfterFunc(80*time.Millisecond, func() {
		a.isPositioningMain.Store(false)
	})
}

// ToggleSuperPanel summons or dismisses the cursor-anchored Super Panel.
func (a *Application) ToggleSuperPanel() {
	if a.superWin == nil {
		return
	}
	if a.superWin.IsVisible() {
		a.superWin.Hide()
		return
	}
	if a.panelWin != nil && a.panelWin.IsVisible() && !a.panelCtrl.Pinned.Peek() {
		a.panelWin.Hide()
	}

	payload := a.readLiveClipboardPayload()
	a.superCtrl.LoadContext(payload)

	spW, spH := a.scaledSuperPanelSize()
	a.superWin.SetSize(spW, spH)
	cursor := mygo.Screen.CursorScreenPoint()
	area := mygo.Screen.DisplayNearestPoint(cursor).WorkArea
	x := cursor.X + 8
	y := cursor.Y + 8
	x = max(area.X+4, min(x, area.X+max(4, area.Width-spW-4)))
	y = max(area.Y+4, min(y, area.Y+max(4, area.Height-spH-4)))

	a.superWin.SetPosition(x, y)
	a.superWin.Show()
	a.superWin.Focus()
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
	feat, _, prov, ok := a.registry.LookupFeature(featureCode)
	if !ok {
		return
	}
	subSig := ui.NewSignal("")
	subPh := ui.NewSignal(i18n.T("输入子查询或内容…", "Filter or type input…"))
	var toastFn func(string)
	var closeWin func()
	sess := prov.OpenSession(core.SessionContext{
		FeatureCode:    feat.Code,
		Query:          "",
		Payload:        payload,
		SubInput:       subSig,
		SubPlaceholder: subPh,
		CopyText:       a.safeCopyText,
		Toast: func(msg string) {
			if toastFn != nil && msg != "" {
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
	closeWin = a.openDetachedWindowWithToast(sess, subSig, subPh, func(fn func(string)) {
		toastFn = fn
	})
}

func (a *Application) openDetachedWindow(sess core.ToolSession, subSig *ui.Signal[string], subPh *ui.Signal[string]) {
	_ = a.openDetachedWindowWithToast(sess, subSig, subPh, nil)
}

func (a *Application) openDetachedWindowWithToast(sess core.ToolSession, subSig *ui.Signal[string], subPh *ui.Signal[string], setToast func(func(string))) func() {
	if sess == nil {
		return nil
	}
	if a.panelWin != nil && a.panelWin.IsVisible() && !a.panelCtrl.Pinned.Peek() {
		a.panelWin.Hide()
	}
	cfg := a.cfgStore.Get()
	vibrancy := platformfx.VibrancyForStyle(cfg.GaussianBlur && cfg.BlurChildWindows && cfg.WindowOpacity < 0.999, cfg.BlurStyle)

	var win *mygo.Window
	closeWin := func() {
		if win != nil {
			win.Close()
		}
	}
	host := launcherui.NewDetachedHost(
		sess,
		subSig,
		subPh,
		func(onTop bool) {
			if win != nil {
				win.SetAlwaysOnTop(onTop)
			}
		},
		closeWin,
	)
	host.SetToast = setToast

	win = mygo.NewWindow(mygo.WindowOptions{
		Title:        "myL4uncher — " + sess.Title(),
		StateKey:     "detached:" + sess.FeatureCode(),
		Hidden:       true,
		Transparent:  true,
		Vibrancy:     vibrancy,
		CornerRadius: 0,
		Width:        a.scaleDIP(860),
		Height:       a.scaleDIP(max(500, sess.PreferredHeight()+70)),
		MinWidth:     520,
		MinHeight:    360,
		Page:         components.BuildWindowPageOptions(false),
		Content:      ui.View(host.View),
	})
	a.detachedWins = append(a.detachedWins, win)
	platformfx.AttachBlurLifecycle(win, func() (bool, string) {
		c := a.cfgStore.Get()
		return c.GaussianBlur && c.BlurChildWindows && c.WindowOpacity < 0.999, c.BlurStyle
	})
	win.OnClosed(func() {
		a.detachedWins = slices.DeleteFunc(a.detachedWins, func(w *mygo.Window) bool { return w == win })
		sess.Close()
	})
	win.Show()
	win.Focus()
	return closeWin
}

// OpenSettings opens or focuses the visual Settings & Tool Management window, always hiding
// any active layer-shell Panel first so Wayland compositors never hold exclusive keyboard focus.
func (a *Application) OpenSettings() {
	if a.panelWin != nil && !a.panelWin.IsDestroyed() && a.panelWin.IsVisible() {
		a.panelWin.Hide()
	}
	if a.superWin != nil && !a.superWin.IsDestroyed() && a.superWin.IsVisible() {
		a.superWin.Hide()
	}
	if a.settingsWin != nil && !a.settingsWin.IsDestroyed() {
		a.settingsWin.Show()
		a.settingsWin.Focus()
		return
	}

	cfg := a.cfgStore.Get()
	vibrancy := platformfx.VibrancyForStyle(cfg.GaussianBlur && cfg.BlurChildWindows && cfg.WindowOpacity < 0.999, cfg.BlurStyle)

	ctrl := launcherui.NewSettingsController(a.cfgStore, a.registry, launcherui.SettingsHooks{
		ApplyTheme: applyThemeMode,
		RepositionPanel: func() {
			if a.panelWin != nil && a.panelWin.IsVisible() {
				a.positionMainPanel()
			}
		},
		PreviewMainPanel: func() {
			a.ShowMain()
		},
		RebindMainHotkey:  a.rebindMainHotkey,
		RebindSuperHotkey: a.rebindSuperHotkey,
		RebindToolHotkey:  a.rebindToolHotkey,
		ActiveMainHotkey:  func() string { return a.activeMainKey },
		ActiveSuperHotkey: func() string { return a.activeSuperKey },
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
		SetOpenAtLogin:      mygo.App.SetOpenAtLogin,
		OpenDataDir:         func() { _ = mygo.Shell.OpenPath(a.dataDir) },
	})
	a.appCountSig.Set(a.appsProv.Count())
	ctrl.RefreshOpenAtLogin()
	a.settingsCtrl = ctrl

	setW, setH := a.clampToWorkArea(a.scaleDIP(940), a.scaleDIP(680))
	setMinW, setMinH := a.clampToWorkArea(min(setW, a.scaleDIP(740)), min(setH, a.scaleDIP(480)))
	a.settingsWin = mygo.NewWindow(mygo.WindowOptions{
		Title:        "myL4uncher Settings",
		StateKey:     "settings",
		Hidden:       true,
		Transparent:  true,
		Vibrancy:     vibrancy,
		CornerRadius: 0,
		Width:        setW,
		Height:       setH,
		MinWidth:     setMinW,
		MinHeight:    setMinH,
		Page:         components.BuildWindowPageOptions(false),
		Content:      ui.View(ctrl.View),
	})
	platformfx.AttachBlurLifecycle(a.settingsWin, func() (bool, string) {
		c := a.cfgStore.Get()
		return c.GaussianBlur && c.BlurChildWindows && c.WindowOpacity < 0.999, c.BlurStyle
	})
	a.settingsWin.OnClosed(func() {
		a.settingsWin = nil
		a.settingsCtrl = nil
	})
	a.settingsWin.Show()
	a.settingsWin.Focus()
}

// --- Global Shortcut Management ---

func (a *Application) mainShortcutOpts(requested string) mygo.GlobalShortcutOptions {
	return mygo.GlobalShortcutOptions{
		ID:          "toggle-main-panel",
		Description: "Summon or hide myL4uncher search bar",
		OnKeys: func(bound string) {
			var note string
			a.hkMu.Lock()
			if bound != "" {
				a.activeMainKey = bound
				a.portalHotkeyNote = ""
			} else {
				note = i18n.T(
					"提示：Wayland 桌面未绑定 "+requested+"（KDE Plasma 中 Alt+Space 默认被 KRunner 占用）。可在系统设置 → 快捷键中为 myL4uncher 启用，或在下方录制新热键（如 Alt+Shift+Space）。",
					"Note: Desktop portal did not bind "+requested+" (often held by KRunner on KDE). Free it in OS Shortcuts or record a new chord below.",
				)
				a.portalHotkeyNote = note
			}
			a.hkMu.Unlock()
			a.broadcastUIUpdate(func() {
				a.portalNoteSig.Set(note)
				if bound != "" && a.panelCtrl != nil {
					a.panelCtrl.ShortcutHint.Set(bound)
				}
				a.refreshTrayMenu()
			})
		},
	}
}

func (a *Application) superShortcutOpts() mygo.GlobalShortcutOptions {
	return mygo.GlobalShortcutOptions{
		ID:          "toggle-super-panel",
		Description: "Summon or hide myL4uncher Super Panel",
		OnKeys: func(bound string) {
			if bound != "" {
				a.hkMu.Lock()
				a.activeSuperKey = bound
				a.hkMu.Unlock()
				a.broadcastUIUpdate(func() {
					if a.superCtrl != nil {
						a.superCtrl.ShortcutHint.Set(bound)
					}
					a.refreshTrayMenu()
				})
			}
		},
	}
}

func (a *Application) registerInitialHotkeys(cfg store.Config) {
	a.hkMu.Lock()
	defer a.hkMu.Unlock()

	var mainCandidates []string
	if cfg.MainShortcut != "" {
		mainCandidates = append(mainCandidates, cfg.MainShortcut)
	}
	for _, def := range defaultMainShortcuts {
		if !slices.Contains(mainCandidates, def) {
			mainCandidates = append(mainCandidates, def)
		}
	}
	requestedMain := mainCandidates[0]
	for _, acc := range mainCandidates {
		if err := mygo.GlobalShortcut.RegisterWith(acc, a.mainShortcutOpts(acc), a.ToggleMain); err == nil {
			a.activeMainKey = acc
			a.panelCtrl.ShortcutHint.Set(acc)
			if acc != requestedMain {
				note := i18n.T(
					"提示："+requestedMain+" 已被系统或其他程序占用，当前已自动绑定为 "+acc+"（可在下方重新录制）。",
					"Note: "+requestedMain+" is held by another app; automatically bound to "+acc+" instead.",
				)
				a.portalHotkeyNote = note
				a.portalNoteSig.Set(note)
			}
			break
		} else {
			log.Printf("main shortcut %s unavailable: %v", acc, err)
		}
	}

	var superCandidates []string
	if cfg.SuperPanelShortcut != "" {
		superCandidates = append(superCandidates, cfg.SuperPanelShortcut)
	}
	for _, def := range defaultSuperShortcuts {
		if !slices.Contains(superCandidates, def) {
			superCandidates = append(superCandidates, def)
		}
	}
	for _, acc := range superCandidates {
		if acc == a.activeMainKey {
			continue
		}
		if err := mygo.GlobalShortcut.RegisterWith(acc, a.superShortcutOpts(), a.ToggleSuperPanel); err == nil {
			a.activeSuperKey = acc
			a.superCtrl.ShortcutHint.Set(acc)
			break
		}
	}

	for code, acc := range cfg.FeatureShortcuts {
		if acc == "" {
			continue
		}
		cCopy := code
		opts := mygo.GlobalShortcutOptions{
			ID:          "tool-" + strings.ReplaceAll(cCopy, ".", "-"),
			Description: "Open myL4uncher tool: " + cCopy,
		}
		if err := mygo.GlobalShortcut.RegisterWith(acc, opts, func() {
			a.ShowMainWithFeature(cCopy, a.readLiveClipboardPayload())
		}); err == nil {
			a.activeToolKeys[cCopy] = acc
		}
	}
}

func (a *Application) pauseHotkeys(paused bool) {
	a.hkMu.Lock()
	defer a.hkMu.Unlock()
	if a.hotkeysPaused == paused {
		return
	}
	a.hotkeysPaused = paused
	if paused {
		if a.activeMainKey != "" {
			mygo.GlobalShortcut.Unregister(a.activeMainKey)
		}
		if a.activeSuperKey != "" {
			mygo.GlobalShortcut.Unregister(a.activeSuperKey)
		}
		for _, acc := range a.activeToolKeys {
			if acc != "" {
				mygo.GlobalShortcut.Unregister(acc)
			}
		}
		return
	}
	if a.activeMainKey != "" {
		_ = mygo.GlobalShortcut.RegisterWith(a.activeMainKey, a.mainShortcutOpts(a.activeMainKey), a.ToggleMain)
	}
	if a.activeSuperKey != "" {
		_ = mygo.GlobalShortcut.RegisterWith(a.activeSuperKey, a.superShortcutOpts(), a.ToggleSuperPanel)
	}
	for code, acc := range a.activeToolKeys {
		cCopy := code
		if acc != "" {
			opts := mygo.GlobalShortcutOptions{
				ID:          "tool-" + strings.ReplaceAll(cCopy, ".", "-"),
				Description: "Open myL4uncher tool: " + cCopy,
			}
			_ = mygo.GlobalShortcut.RegisterWith(acc, opts, func() {
				a.ShowMainWithFeature(cCopy, a.readLiveClipboardPayload())
			})
		}
	}
}

func (a *Application) rebindMainHotkey(accel string) error {
	a.hkMu.Lock()
	if a.activeMainKey != "" && !a.hotkeysPaused {
		mygo.GlobalShortcut.Unregister(a.activeMainKey)
	}
	a.portalHotkeyNote = ""
	if accel == "" {
		a.activeMainKey = ""
		a.hkMu.Unlock()
		a.portalNoteSig.Set("")
		a.panelCtrl.ShortcutHint.Set("")
		a.refreshTrayMenu()
		return nil
	}
	if !a.hotkeysPaused {
		if err := mygo.GlobalShortcut.RegisterWith(accel, a.mainShortcutOpts(accel), a.ToggleMain); err != nil {
			if a.activeMainKey != "" {
				_ = mygo.GlobalShortcut.RegisterWith(a.activeMainKey, a.mainShortcutOpts(a.activeMainKey), a.ToggleMain)
			}
			a.hkMu.Unlock()
			return err
		}
	}
	a.activeMainKey = accel
	a.hkMu.Unlock()
	a.portalNoteSig.Set("")
	a.panelCtrl.ShortcutHint.Set(accel)
	a.refreshTrayMenu()
	return nil
}

func (a *Application) rebindSuperHotkey(accel string) error {
	a.hkMu.Lock()
	if a.activeSuperKey != "" && !a.hotkeysPaused {
		mygo.GlobalShortcut.Unregister(a.activeSuperKey)
	}
	if accel == "" {
		a.activeSuperKey = ""
		a.hkMu.Unlock()
		a.superCtrl.ShortcutHint.Set("")
		a.refreshTrayMenu()
		return nil
	}
	if !a.hotkeysPaused {
		if err := mygo.GlobalShortcut.RegisterWith(accel, a.superShortcutOpts(), a.ToggleSuperPanel); err != nil {
			if a.activeSuperKey != "" {
				_ = mygo.GlobalShortcut.RegisterWith(a.activeSuperKey, a.superShortcutOpts(), a.ToggleSuperPanel)
			}
			a.hkMu.Unlock()
			return err
		}
	}
	a.activeSuperKey = accel
	a.hkMu.Unlock()
	a.superCtrl.ShortcutHint.Set(accel)
	a.refreshTrayMenu()
	return nil
}

func (a *Application) rebindToolHotkey(featureCode, accel string) error {
	a.hkMu.Lock()
	defer a.hkMu.Unlock()
	old := a.activeToolKeys[featureCode]
	if old != "" && !a.hotkeysPaused {
		mygo.GlobalShortcut.Unregister(old)
	}
	if accel == "" {
		delete(a.activeToolKeys, featureCode)
		return nil
	}
	opts := mygo.GlobalShortcutOptions{
		ID:          "tool-" + strings.ReplaceAll(featureCode, ".", "-"),
		Description: "Open myL4uncher tool: " + featureCode,
	}
	if !a.hotkeysPaused {
		if err := mygo.GlobalShortcut.RegisterWith(accel, opts, func() {
			a.ShowMainWithFeature(featureCode, a.readLiveClipboardPayload())
		}); err != nil {
			if old != "" {
				_ = mygo.GlobalShortcut.RegisterWith(old, opts, func() {
					a.ShowMainWithFeature(featureCode, a.readLiveClipboardPayload())
				})
			}
			return err
		}
	}
	a.activeToolKeys[featureCode] = accel
	return nil
}

// --- Non-Blocking Official MyGo Clipboard Observation (`examples/clipboard/main.go`) ---

func (a *Application) safeCopyText(text string) {
	a.clipMu.Lock()
	a.ignoreClipUntil = time.Now().Add(450 * time.Millisecond)
	a.clipMu.Unlock()
	mygo.Clipboard.WriteText(text)
	a.clipStore.AddText(text)
}

// startClipboardDaemon follows MyGo's official `examples/clipboard/main.go` pattern:
// `OnChanged` NEVER reads clipboard data synchronously (which on Linux/Wayland invokes nested
// `await()` modal GLib iterations that hold all UI pointer/keyboard events during dropdown or focus changes).
// Instead, it atomically marks `clipDirty` and defers format-checked reading until demanded.
func (a *Application) startClipboardDaemon() {
	a.clipDirty.Store(true)

	off := mygo.Clipboard.OnChanged(func() {
		a.clipMu.RLock()
		ignore := time.Now().Before(a.ignoreClipUntil)
		a.clipMu.RUnlock()
		if ignore {
			return
		}
		a.clipChangedAtNS.Store(time.Now().UnixNano())
		a.clipDirty.Store(true)
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { off() })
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

// readClipboardFormatChecked checks advertised formats via `transfer.PreferredFormat(mygo.Clipboard.Formats(), ...)`
// (which performs zero `await()` calls) before requesting the single preferred representation via `Clipboard.Read`.
func (a *Application) readClipboardFormatChecked(recordToStore bool) core.Payload {
	if !a.clipReading.CompareAndSwap(false, true) {
		return core.Payload{}
	}
	defer a.clipReading.Store(false)

	for _, rawFmt := range mygo.Clipboard.AvailableFormats() {
		if containsConcealedMarker(rawFmt) {
			return core.Payload{}
		}
	}

	preferred, ok := transfer.PreferredFormat(
		mygo.Clipboard.Formats(),
		transfer.FileList,
		transfer.URIList,
		transfer.PNG,
		transfer.Text,
	)
	if !ok || preferred == "" {
		return core.Payload{}
	}

	switch preferred {
	case transfer.FileList, transfer.URIList:
		if files, err := mygo.Clipboard.ReadFiles(); err == nil && len(files) > 0 {
			if recordToStore {
				a.clipStore.AddFiles(files)
			}
			return core.InspectFiles(files)
		}
	case transfer.PNG:
		if data, err := mygo.Clipboard.Read(transfer.PNG); err == nil {
			if img, err := data.Read(transfer.PNG); err == nil && len(img) > 0 {
				if recordToStore {
					a.clipStore.AddImage(img)
				}
				return core.InspectImage(img)
			}
		}
	case transfer.Text:
		if data, err := mygo.Clipboard.Read(transfer.Text); err == nil {
			if b, err := data.Read(transfer.Text); err == nil && len(b) > 0 {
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

func (a *Application) buildTrayMenu() *mygo.Menu {
	a.hkMu.Lock()
	mainKey := a.activeMainKey
	superKey := a.activeSuperKey
	a.hkMu.Unlock()

	zh := i18n.PeekZH()
	labelToggle, labelSuper, labelClip, labelPad, labelJSON, labelSet, labelLogin :=
		"Toggle myL4uncher", "Open Super Panel", "Clipboard History", "Quick Scratchpad", "JSON Workbench", "Settings…", "Start at Login"
	if zh {
		labelToggle, labelSuper, labelClip, labelPad, labelJSON, labelSet, labelLogin =
			"呼出 / 隐藏搜索框", "打开超级面板", "剪贴板历史", "随手记便签", "JSON 格式化工具", "设置中心…", "开机自动启动"
	}

	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: labelToggle, Accelerator: mainKey, Click: func(*mygo.MenuItem, *mygo.Window) { a.ToggleMain() }},
		{Label: labelSuper, Accelerator: superKey, Click: func(*mygo.MenuItem, *mygo.Window) { a.ToggleSuperPanel() }},
		mygo.Separator(),
		{Label: labelClip, Click: func(*mygo.MenuItem, *mygo.Window) { a.ShowMainWithFeature("clipboard.history", core.Payload{}) }},
		{Label: labelPad, Click: func(*mygo.MenuItem, *mygo.Window) { a.ShowMainWithFeature("notes.scratchpad", core.Payload{}) }},
		{Label: labelJSON, Click: func(*mygo.MenuItem, *mygo.Window) { a.ShowMainWithFeature("codec.json", core.Payload{}) }},
		mygo.Separator(),
		{Label: labelSet, Accelerator: "CmdOrCtrl+,", Click: func(*mygo.MenuItem, *mygo.Window) { a.OpenSettings() }},
		{
			Label:   labelLogin,
			Type:    mygo.MenuItemCheckbox,
			Checked: mygo.App.OpenAtLogin(),
			Click: func(it *mygo.MenuItem, _ *mygo.Window) {
				if err := mygo.App.SetOpenAtLogin(it.Checked); err != nil {
					log.Printf("open at login: %v", err)
				}
			},
		},
		mygo.Separator(),
		{Role: mygo.RoleQuit},
	})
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

func (a *Application) setupTray() {
	tray, err := mygo.NewTray(mygo.TrayOptions{
		Icon:           buildTrayIconPNG(),
		IconIsTemplate: runtime.GOOS == "darwin",
		ToolTip:        "myL4uncher (" + uikit.FormatShortcut(a.activeMainKey) + ")",
	})
	if err != nil {
		log.Printf("system tray unavailable: %v", err)
		return
	}
	a.tray = tray
	a.trayMenu = a.buildTrayMenu()
	a.lastTraySignature = a.activeMainKey + "|" + a.activeSuperKey + "|" + i18n.LangSignal.Peek()

	if runtime.GOOS == "linux" {
		tray.SetMenu(a.trayMenu)
		tray.OnClick(a.ToggleMain)
	} else {
		tray.OnClick(a.ToggleMain)
		tray.OnRightClick(func() {
			tray.SetMenu(a.trayMenu)
			defer tray.SetMenu(nil)
			tray.PopUpMenu()
		})
	}

	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		tray.Destroy()
	})
}

func applyThemeMode(mode string) {
	switch mode {
	case "light":
		mygo.Theme.SetSource(mygo.ThemeLight)
	case "dark":
		mygo.Theme.SetSource(mygo.ThemeDark)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
}

func resolveDataDir() string {
	if custom := strings.TrimSpace(os.Getenv("MYL4UNCHER_DATA_DIR")); custom != "" {
		return custom
	}
	if dir, err := mygo.App.Path(mygo.PathUserData); err == nil && dir != "" {
		return dir
	}
	if cfgDir, err := os.UserConfigDir(); err == nil && cfgDir != "" {
		return filepath.Join(cfgDir, "myL4uncher")
	}
	return filepath.Join(os.TempDir(), "myL4uncher")
}

func buildTrayIconPNG() []byte {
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

	// Sharp geometric lightning bolt glyph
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
