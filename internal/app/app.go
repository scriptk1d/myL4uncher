package app

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sync"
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
	"github.com/scriptk1d/myL4uncher/internal/search"
	"github.com/scriptk1d/myL4uncher/internal/store"
	launcherui "github.com/scriptk1d/myL4uncher/internal/ui"
)

var (
	defaultMainShortcuts  = []string{"Alt+Space", "Alt+Shift+Space", "CmdOrCtrl+Alt+Shift+Space"}
	defaultSuperShortcuts = []string{"Alt+Shift+C", "Ctrl+Space", "CmdOrCtrl+Shift+Space"}
)

// Application coordinates stores, built-in providers, global shortcuts, system tray,
// clipboard monitoring, and all four pure-Go native UI window surfaces.
type Application struct {
	dataDir   string
	cfgStore  *store.ConfigStore
	frecency  *search.FrecencyTracker
	clipStore *store.ClipboardStore
	noteStore *store.NotesStore
	registry  *core.Registry
	appsProv  *apps.Provider

	panelWin    *mygo.Window
	panelCtrl   *launcherui.PanelController
	superWin    *mygo.Window
	superCtrl   *launcherui.SuperPanelController
	settingsWin *mygo.Window
	tray        *mygo.Tray

	hkMu            sync.Mutex
	activeMainKey   string
	activeSuperKey  string
	activeToolKeys  map[string]string // featureCode -> accelerator
	hotkeysPaused   bool

	clipMu          sync.RWMutex
	lastClipPayload core.Payload
	lastClipAt      time.Time
	ignoreClipUntil time.Time
}

// New initializes the launcher stores and built-in tool registry.
func New() *Application {
	dataDir := resolveDataDir()
	cfgStore := store.NewConfigStore(filepath.Join(dataDir, "config.json"))
	cfg := cfgStore.Get()

	frecency := search.NewFrecencyTracker(filepath.Join(dataDir, "frecency.json"))
	clipStore := store.NewClipboardStore(filepath.Join(dataDir, "clipboard"), cfg.ClipboardMaxItems)
	noteStore := store.NewNotesStore(filepath.Join(dataDir, "notes.json"))
	registry := core.NewRegistry(cfgStore, frecency)

	a := &Application{
		dataDir:        dataDir,
		cfgStore:       cfgStore,
		frecency:       frecency,
		clipStore:      clipStore,
		noteStore:      noteStore,
		registry:       registry,
		activeToolKeys: map[string]string{},
	}

	a.appsProv = apps.NewProvider(cfgStore, dataDir, func() {
		if a.panelWin != nil {
			a.panelWin.Update(func() {
				// Bump query signal identically or trigger reactive refresh when app index finishes loading
				q := a.panelCtrl.Query.Peek()
				a.panelCtrl.Query.Set(q)
			})
		}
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

	a.panelCtrl = launcherui.NewPanelController(a.registry, launcherui.PanelCallbacks{
		OnHide: func() {
			if a.panelWin != nil {
				a.panelWin.Hide()
			}
		},
		OnResizeHeight: func(heightDIP int) {
			if a.panelWin != nil {
				w, curH := a.panelWin.Size()
				if w != launcherui.PanelWidth || curH != heightDIP {
					a.panelWin.SetSize(launcherui.PanelWidth, heightDIP)
				}
			}
		},
		OnDetachSession: func(sess core.ToolSession, subInput *ui.Signal[string], subPh *ui.Signal[string]) {
			a.openDetachedWindow(sess, subInput, subPh)
		},
		OnOpenWindowSess: func(sess core.ToolSession) {
			a.openDetachedWindow(sess, nil, nil)
		},
		OnOpenSettings: a.OpenSettings,
		OnCopyText:     a.safeCopyText,
		OnReadClip:     a.readLiveClipboardPayload,
	})

	vibrancy := mygo.VibrancyNone
	if cfg.Vibrancy {
		vibrancy = mygo.VibrancyGlass
	}

	a.panelWin = mygo.NewWindow(mygo.WindowOptions{
		Title:         "myL4uncher",
		Panel:         true,
		Hidden:        true,
		Frameless:     true,
		Transparent:   true,
		Vibrancy:      vibrancy,
		CornerRadius:  16,
		Width:         launcherui.PanelWidth,
		Height:        launcherui.PanelCompactHeight,
		DisableResize: true,
		Content:       ui.View(a.panelCtrl.View),
	})
	a.panelWin.OnClose(func(e *mygo.CloseEvent) {
		if !e.Quitting {
			e.PreventDefault()
			a.panelWin.Hide()
		}
	})
	a.panelWin.OnBlur(func() {
		if a.cfgStore.Get().HideOnBlur && !a.panelCtrl.Pinned.Peek() {
			a.panelWin.Hide()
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
		Vibrancy:      vibrancy,
		CornerRadius:  14,
		Width:         launcherui.SuperPanelWidth,
		Height:        launcherui.SuperPanelHeight,
		DisableResize: true,
		Content:       ui.View(a.superCtrl.View),
	})
	a.superWin.OnClose(func(e *mygo.CloseEvent) {
		if !e.Quitting {
			e.PreventDefault()
			a.superWin.Hide()
		}
	})
	a.superWin.OnBlur(func() { a.superWin.Hide() })

	a.cfgStore.OnChange(func(updated store.Config) {
		v := mygo.VibrancyNone
		if updated.Vibrancy {
			v = mygo.VibrancyGlass
		}
		if a.panelWin != nil {
			a.panelWin.SetVibrancy(v)
		}
		if a.superWin != nil {
			a.superWin.SetVibrancy(v)
		}
	})

	a.registerInitialHotkeys(cfg)
	a.startClipboardDaemon()
	a.setupTray()
	a.appsProv.RefreshAsync()

	if !mygo.App.WasOpenedAtLogin() {
		a.ShowMain()
	}
}

// ToggleMain hides or summons the Main Floating Panel.
func (a *Application) ToggleMain() {
	if a.panelWin == nil {
		return
	}
	if a.panelWin.IsVisible() {
		a.panelWin.Hide()
	} else {
		a.ShowMain()
	}
}

// ShowMain positions the Main Floating Panel on the cursor's display and focuses its input.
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
		a.clipMu.RLock()
		if !a.lastClipPayload.IsEmpty() && time.Since(a.lastClipAt) <= time.Duration(autoSec)*time.Second {
			recent = a.lastClipPayload
		}
		a.clipMu.RUnlock()
	}

	a.positionMainPanel()
	a.panelCtrl.PrepareSummon(recent)
	a.panelWin.Show()
	a.panelCtrl.FocusInput()
}

// ShowMainWithFeature summons the Main Floating Panel directly mounted to featureCode.
func (a *Application) ShowMainWithFeature(featureCode string, payload core.Payload) {
	if a.panelWin == nil {
		return
	}
	a.positionMainPanel()
	if a.panelCtrl.MountFeature(featureCode, payload) {
		if featureCode != "settings.open" {
			a.panelWin.Show()
			a.panelCtrl.FocusInput()
		}
	}
}

func (a *Application) positionMainPanel() {
	d := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
	x := d.WorkArea.X + (d.WorkArea.Width-launcherui.PanelWidth)/2
	y := d.WorkArea.Y + max(48, d.WorkArea.Height/5)
	a.panelWin.SetPosition(x, y)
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

	cursor := mygo.Screen.CursorScreenPoint()
	area := mygo.Screen.DisplayNearestPoint(cursor).WorkArea
	x := cursor.X + 10
	y := cursor.Y + 10
	x = max(area.X+8, min(x, area.X+max(8, area.Width-launcherui.SuperPanelWidth-8)))
	y = max(area.Y+8, min(y, area.Y+max(8, area.Height-launcherui.SuperPanelHeight-8)))

	a.superWin.SetPosition(x, y)
	a.superWin.Show()
	a.superWin.Focus()
}

func (a *Application) openDetachedWindow(sess core.ToolSession, subSig *ui.Signal[string], subPh *ui.Signal[string]) {
	if sess == nil {
		return
	}
	var win *mygo.Window
	var host *launcherui.DetachedHost
	host = launcherui.NewDetachedHost(
		sess,
		subSig,
		subPh,
		func(onTop bool) {
			if win != nil {
				win.SetAlwaysOnTop(onTop)
			}
		},
		func() {
			if win != nil {
				win.Close()
			}
		},
	)

	// Rebind session context callbacks if we need standalone toast/copy behavior
	win = mygo.NewWindow(mygo.WindowOptions{
		Title:     "myL4uncher — " + sess.Title(),
		StateKey:  "detached:" + sess.FeatureCode(),
		Width:     860,
		Height:    max(500, sess.PreferredHeight()+70),
		MinWidth:  520,
		MinHeight: 360,
		Content:   ui.View(host.View),
	})
	win.OnClosed(func() {
		sess.Close()
	})
	win.Show()
	win.Focus()
}

// OpenSettings opens or focuses the visual Settings & Tool Management window.
func (a *Application) OpenSettings() {
	if a.settingsWin != nil && !a.settingsWin.IsDestroyed() {
		a.settingsWin.Show()
		a.settingsWin.Focus()
		return
	}

	ctrl := launcherui.NewSettingsController(a.cfgStore, a.registry, launcherui.SettingsHooks{
		ApplyTheme:        applyThemeMode,
		RebindMainHotkey:  a.rebindMainHotkey,
		RebindSuperHotkey: a.rebindSuperHotkey,
		RebindToolHotkey:  a.rebindToolHotkey,
		PauseHotkeys:      a.pauseHotkeys,
		ReloadApps:        a.appsProv.RefreshAsync,
		AppCount:          a.appsProv.Count,
		ResetFrecency:     a.frecency.Reset,
		SetMaxClipItems:   a.clipStore.SetMaxItems,
	})
	ctrl.RefreshOpenAtLogin()

	a.settingsWin = mygo.NewWindow(mygo.WindowOptions{
		Title:     "myL4uncher Settings",
		StateKey:  "settings",
		Width:     880,
		Height:    600,
		MinWidth:  680,
		MinHeight: 460,
		Content:   ui.View(ctrl.View),
	})
	a.settingsWin.OnClosed(func() {
		a.settingsWin = nil
	})
	a.settingsWin.Show()
	a.settingsWin.Focus()
}

// --- Global Shortcut Management ---

func (a *Application) registerInitialHotkeys(cfg store.Config) {
	a.hkMu.Lock()
	defer a.hkMu.Unlock()

	// 1. Main Launcher
	mainCandidates := defaultMainShortcuts
	if cfg.MainShortcut != "" {
		mainCandidates = append([]string{cfg.MainShortcut}, defaultMainShortcuts...)
	}
	for _, acc := range mainCandidates {
		if err := mygo.GlobalShortcut.Register(acc, a.ToggleMain); err == nil {
			a.activeMainKey = acc
			a.panelCtrl.ShortcutHint.Set(acc)
			break
		} else {
			log.Printf("main shortcut %s unavailable: %v", acc, err)
		}
	}

	// 2. Super Panel
	superCandidates := defaultSuperShortcuts
	if cfg.SuperPanelShortcut != "" {
		superCandidates = append([]string{cfg.SuperPanelShortcut}, defaultSuperShortcuts...)
	}
	for _, acc := range superCandidates {
		if acc == a.activeMainKey {
			continue
		}
		if err := mygo.GlobalShortcut.Register(acc, a.ToggleSuperPanel); err == nil {
			a.activeSuperKey = acc
			break
		}
	}

	// 3. Direct Tool Hotkeys
	for code, acc := range cfg.FeatureShortcuts {
		if acc == "" {
			continue
		}
		cCopy := code
		if err := mygo.GlobalShortcut.Register(acc, func() {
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
		_ = mygo.GlobalShortcut.Register(a.activeMainKey, a.ToggleMain)
	}
	if a.activeSuperKey != "" {
		_ = mygo.GlobalShortcut.Register(a.activeSuperKey, a.ToggleSuperPanel)
	}
	for code, acc := range a.activeToolKeys {
		cCopy := code
		if acc != "" {
			_ = mygo.GlobalShortcut.Register(acc, func() {
				a.ShowMainWithFeature(cCopy, a.readLiveClipboardPayload())
			})
		}
	}
}

func (a *Application) rebindMainHotkey(accel string) error {
	a.hkMu.Lock()
	defer a.hkMu.Unlock()
	if a.activeMainKey != "" && !a.hotkeysPaused {
		mygo.GlobalShortcut.Unregister(a.activeMainKey)
	}
	if accel == "" {
		a.activeMainKey = ""
		return nil
	}
	if !a.hotkeysPaused {
		if err := mygo.GlobalShortcut.Register(accel, a.ToggleMain); err != nil {
			if a.activeMainKey != "" {
				_ = mygo.GlobalShortcut.Register(a.activeMainKey, a.ToggleMain)
			}
			return err
		}
	}
	a.activeMainKey = accel
	a.panelCtrl.ShortcutHint.Set(accel)
	return nil
}

func (a *Application) rebindSuperHotkey(accel string) error {
	a.hkMu.Lock()
	defer a.hkMu.Unlock()
	if a.activeSuperKey != "" && !a.hotkeysPaused {
		mygo.GlobalShortcut.Unregister(a.activeSuperKey)
	}
	if accel == "" {
		a.activeSuperKey = ""
		return nil
	}
	if !a.hotkeysPaused {
		if err := mygo.GlobalShortcut.Register(accel, a.ToggleSuperPanel); err != nil {
			if a.activeSuperKey != "" {
				_ = mygo.GlobalShortcut.Register(a.activeSuperKey, a.ToggleSuperPanel)
			}
			return err
		}
	}
	a.activeSuperKey = accel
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
	if !a.hotkeysPaused {
		if err := mygo.GlobalShortcut.Register(accel, func() {
			a.ShowMainWithFeature(featureCode, a.readLiveClipboardPayload())
		}); err != nil {
			if old != "" {
				_ = mygo.GlobalShortcut.Register(old, func() {
					a.ShowMainWithFeature(featureCode, a.readLiveClipboardPayload())
				})
			}
			return err
		}
	}
	a.activeToolKeys[featureCode] = accel
	return nil
}

// --- Clipboard Monitoring & Snapshot ---

func (a *Application) safeCopyText(text string) {
	a.clipMu.Lock()
	a.ignoreClipUntil = time.Now().Add(450 * time.Millisecond)
	a.clipMu.Unlock()
	mygo.Clipboard.WriteText(text)
	a.clipStore.AddText(text)
}

func (a *Application) startClipboardDaemon() {
	off := mygo.Clipboard.OnChanged(func() {
		a.clipMu.RLock()
		ignore := time.Now().Before(a.ignoreClipUntil)
		a.clipMu.RUnlock()
		if ignore {
			return
		}

		payload := a.captureAndStoreClipboard()
		if !payload.IsEmpty() {
			a.clipMu.Lock()
			a.lastClipPayload = payload
			a.lastClipAt = time.Now()
			a.clipMu.Unlock()
		}
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { off() })
}

func (a *Application) captureAndStoreClipboard() core.Payload {
	// Skip concealed / password-manager clipboard entries where advertised
	for _, rawFmt := range mygo.Clipboard.AvailableFormats() {
		lower := rawFmt
		if containsConcealedMarker(lower) {
			return core.Payload{}
		}
	}

	formats := mygo.Clipboard.Formats()
	if _, ok := transfer.PreferredFormat(formats, transfer.FileList, transfer.URIList); ok {
		if files, err := mygo.Clipboard.ReadFiles(); err == nil && len(files) > 0 {
			a.clipStore.AddFiles(files)
			return core.InspectFiles(files)
		}
	}
	if img := mygo.Clipboard.ReadImage(); len(img) > 0 {
		a.clipStore.AddImage(img)
		return core.InspectImage(img)
	}
	if txt := mygo.Clipboard.ReadText(); txt != "" {
		a.clipStore.AddText(txt)
		return core.InspectText(txt)
	}
	return core.Payload{}
}

func (a *Application) readLiveClipboardPayload() core.Payload {
	formats := mygo.Clipboard.Formats()
	if _, ok := transfer.PreferredFormat(formats, transfer.FileList, transfer.URIList); ok {
		if files, err := mygo.Clipboard.ReadFiles(); err == nil && len(files) > 0 {
			return core.InspectFiles(files)
		}
	}
	if img := mygo.Clipboard.ReadImage(); len(img) > 0 {
		return core.InspectImage(img)
	}
	if txt := mygo.Clipboard.ReadText(); txt != "" {
		return core.InspectText(txt)
	}
	return core.Payload{}
}

func containsConcealedMarker(formatName string) bool {
	for _, marker := range []string{"ConcealedType", "PasswordManager", "passwordManagerHint", "ExcludeClipboardContentFromMonitorProcessing"} {
		if bytes.Contains([]byte(formatName), []byte(marker)) {
			return true
		}
	}
	return false
}

// --- System Tray ---

func (a *Application) setupTray() {
	tray, err := mygo.NewTray(mygo.TrayOptions{
		Icon:           buildTrayIconPNG(),
		IconIsTemplate: runtime.GOOS == "darwin",
		ToolTip:        "myL4uncher — Productivity Launcher",
	})
	if err != nil {
		log.Printf("system tray unavailable: %v", err)
		return
	}
	a.tray = tray

	menu := mygo.NewMenu([]*mygo.MenuItem{
		{Label: "Toggle myL4uncher", Accelerator: a.activeMainKey, Click: func(*mygo.MenuItem, *mygo.Window) { a.ToggleMain() }},
		{Label: "Open Super Panel", Accelerator: a.activeSuperKey, Click: func(*mygo.MenuItem, *mygo.Window) { a.ToggleSuperPanel() }},
		mygo.Separator(),
		{Label: "Clipboard History", Click: func(*mygo.MenuItem, *mygo.Window) { a.ShowMainWithFeature("clipboard.history", core.Payload{}) }},
		{Label: "Quick Scratchpad", Click: func(*mygo.MenuItem, *mygo.Window) { a.ShowMainWithFeature("notes.scratchpad", core.Payload{}) }},
		{Label: "JSON Workbench", Click: func(*mygo.MenuItem, *mygo.Window) { a.ShowMainWithFeature("codec.json", core.Payload{}) }},
		mygo.Separator(),
		{Label: "Settings…", Accelerator: "CmdOrCtrl+,", Click: func(*mygo.MenuItem, *mygo.Window) { a.OpenSettings() }},
		{
			Label:   "Start at Login",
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

	if runtime.GOOS == "linux" {
		tray.SetMenu(menu)
		tray.OnClick(a.ToggleMain)
	} else {
		tray.OnClick(a.ToggleMain)
		tray.OnRightClick(func() {
			tray.SetMenu(menu)
			defer tray.SetMenu(nil)
			tray.PopUpMenu()
		})
	}

	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		tray.Destroy()
	})
}

func buildTrayIconPNG() []byte {
	img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	bg := color.NRGBA{R: 79, G: 124, B: 255, A: 255}
	fg := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	if runtime.GOOS == "darwin" {
		// Template icon: solid black alpha silhouette
		bg = color.NRGBA{A: 0}
		fg = color.NRGBA{A: 255}
	}

	// Draw rounded badge on non-macOS taskbars
	if runtime.GOOS != "darwin" {
		for y := 3; y < 29; y++ {
			for x := 3; x < 29; x++ {
				img.Set(x, y, bg)
			}
		}
	}

	// Draw sharp lightning bolt polygon inside 32x32
	for y := 6; y <= 26; y++ {
		for x := 8; x <= 24; x++ {
			fx, fy := float64(x), float64(y)
			upper := fy <= 17 && fx >= 18.5-(fy-6)*0.75 && fx <= 19.5-(fy-6)*0.25
			bar := fy >= 15 && fy <= 17 && fx >= 10 && fx <= 22
			lower := fy >= 15 && fx >= 12.5+(17-fy)*0.25 && fx <= 22-(fy-15)*0.82
			if upper || bar || lower {
				img.Set(x, y, fg)
			}
		}
	}

	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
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
	if dir, err := mygo.App.Path(mygo.PathUserData); err == nil && dir != "" {
		return dir
	}
	if cfgDir, err := os.UserConfigDir(); err == nil && cfgDir != "" {
		return filepath.Join(cfgDir, "myL4uncher")
	}
	return filepath.Join(os.TempDir(), "myL4uncher")
}
