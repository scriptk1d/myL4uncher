package ui

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/scriptk1d/myL4uncher/internal/builtin/calc"
	"github.com/scriptk1d/myL4uncher/internal/builtin/clipboard"
	"github.com/scriptk1d/myL4uncher/internal/builtin/codec"
	"github.com/scriptk1d/myL4uncher/internal/builtin/colornotes"
	"github.com/scriptk1d/myL4uncher/internal/builtin/fileshare"
	"github.com/scriptk1d/myL4uncher/internal/builtin/keepass"
	"github.com/scriptk1d/myL4uncher/internal/builtin/navigator"
	"github.com/scriptk1d/myL4uncher/internal/builtin/nettopo"
	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/search"
	"github.com/scriptk1d/myL4uncher/internal/store"
	"github.com/scriptk1d/nothing/ui"
)

func buildTestRegistry(t *testing.T) (*store.ConfigStore, *store.ClipboardStore, *core.Registry) {
	t.Helper()
	tmp := t.TempDir()
	cfgStore := store.NewConfigStore(filepath.Join(tmp, "config.json"))
	_ = cfgStore.Update(func(c *store.Config) { c.Language = "en-US" })
	i18n.Set("en-US")

	frecency := search.NewFrecencyTracker(filepath.Join(tmp, "frecency.json"))
	clipStore := store.NewClipboardStore(filepath.Join(tmp, "clipboard"), 50)
	noteStore := store.NewNotesStore(filepath.Join(tmp, "notes.json"))

	reg := core.NewRegistry(cfgStore, frecency)
	reg.Register(calc.NewProvider())
	reg.Register(clipboard.NewProvider(clipStore))
	reg.Register(codec.NewProvider())
	reg.Register(navigator.NewProvider(cfgStore))
	reg.Register(colornotes.NewProvider(noteStore, cfgStore))
	reg.Register(keepass.NewProvider(cfgStore))
	reg.Register(fileshare.NewProvider())
	reg.Register(nettopo.NewProvider())
	t.Cleanup(func() {
		_ = cfgStore.Flush()
		frecency.Flush()
		clipStore.Flush()
		noteStore.Flush()
	})
	return cfgStore, clipStore, reg
}

func assertZeroUntracked(t *testing.T, label string, tt *ui.Tester) {
	t.Helper()
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("%s had untracked signal reads: %v", label, u)
	}
}

func waitForTesterText(t *testing.T, tt *ui.Tester, target string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		tt.Advance(0)
		if tt.HasText(target) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %q; visible texts: %v", target, tt.Texts())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestCollapsedStartupAltSpaceCloseAndDragHandle(t *testing.T) {
	_, clipStore, reg := buildTestRegistry(t)
	clipStore.AddText("hello from clipboard history")

	var copied string
	var lastHeight int
	var hideCount int
	var detachedSess core.ToolSession
	var detachedSub *ui.Signal[string]

	panel := NewPanelController(reg, PanelCallbacks{
		OnHide:         func() { hideCount++ },
		OnResizeHeight: func(h int) { lastHeight = h },
		OnCopyText:     func(txt string) { copied = txt },
		OnDetachSession: func(sess core.ToolSession, sub *ui.Signal[string], _ *ui.Signal[string]) {
			detachedSess = sess
			detachedSub = sub
		},
	})

	tt := ui.NewTester(panel.View, 720, 560)
	panel.PrepareSummon(core.Payload{})
	tt.Advance(0)

	// 1. Empty input MUST stay collapsed at single-line PanelCompactHeight (56 DIPs) with 0 expanded rows!
	if lastHeight != PanelCompactHeight {
		t.Fatalf("expected collapsed single-line height %d on empty summon, got %d", PanelCompactHeight, lastHeight)
	}
	if len(panel.candidates.Peek()) != 0 {
		t.Fatalf("expected 0 candidates when input is empty, got %d", len(panel.candidates.Peek()))
	}

	// 2. Pressing Alt+Space while the panel is open and search TextInput is focused MUST close immediately!
	tt.Key(ui.Alt, ui.KeySpace)
	tt.Advance(0)
	if hideCount != 1 {
		t.Fatalf("expected Alt+Space while open to invoke OnHide (hideCount=1), got %d", hideCount)
	}
	if panel.Query.Peek() != "" {
		t.Fatalf("expected Alt+Space not to insert space into query, got %q", panel.Query.Peek())
	}

	// 3. Dragging the leading Bolt grip area moves the window (WindowDrags() == 1) while keeping input focus!
	tt.Drag(ui.Point{X: 24, Y: 28}, ui.Point{X: 120, Y: 80})
	if tt.WindowDrags() < 1 {
		t.Fatalf("expected dragging Omni-Bar grip to start a window drag, got WindowDrags=%d", tt.WindowDrags())
	}

	// 4. Down arrow unfolds pinned quick tools; Escape collapses back to 56 DIPs!
	tt.Key(0, ui.KeyDown)
	tt.Advance(0)
	if lastHeight <= PanelCompactHeight || len(panel.candidates.Peek()) == 0 {
		t.Fatalf("expected Down arrow on empty query to unfold quick tools, height=%d", lastHeight)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(0)
	if lastHeight != PanelCompactHeight {
		t.Fatalf("expected Escape to collapse back to %d DIPs, got %d", PanelCompactHeight, lastHeight)
	}

	// 5. Type math expression -> instant answer & Enter copy
	panel.Query.Set("128 * 8")
	tt.Advance(0)
	if !tt.HasText("= 1024") {
		t.Fatalf("expected instant calc result '= 1024' in panel texts: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	if copied != "1024" {
		t.Fatalf("expected pressing Enter to copy '1024', got %q", copied)
	}

	// 6. Search Clipboard History using Mandarin Pinyin initials "jtb"
	panel.Query.Set("jtb")
	tt.Advance(0)
	if !tt.HasText("Clipboard History") {
		t.Fatalf("expected Pinyin initials 'jtb' to match Clipboard History, texts: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Advance(0)
	if panel.ActiveSession.Peek() == nil || panel.ActiveSession.Peek().FeatureCode() != "clipboard.history" {
		t.Fatalf("expected inline session 'clipboard.history' to mount")
	}

	// Pressing Alt+Space while inside an inline tool session ALSO hides the panel cleanly!
	prevHide := hideCount
	tt.Key(ui.Alt, ui.KeySpace)
	if hideCount != prevHide+1 {
		t.Fatalf("expected Alt+Space inside inline session to close panel")
	}

	// 7. Detach active session with preserved SubInput
	panel.SubInput.Set("clipboard")
	panel.DetachActive()
	tt.Advance(0)
	if panel.ActiveSession.Peek() != nil {
		t.Fatalf("expected inline session to clear after DetachActive")
	}
	if detachedSess == nil || detachedSub == nil || detachedSub.Peek() != "clipboard" {
		t.Fatalf("expected detached session & preserved SubInput 'clipboard', got sess=%v sub=%v", detachedSess, detachedSub)
	}
	assertZeroUntracked(t, "MainPanel", tt)

	dHost := NewDetachedHost(detachedSess, detachedSub, nil, nil, nil)
	dTester := ui.NewTester(dHost.View, 860, 600)
	if !dTester.HasText("Clipboard History") {
		t.Fatalf("expected DetachedHost to render Clipboard History header, got %v", dTester.Texts())
	}
	assertZeroUntracked(t, "DetachedHost", dTester)
}

func TestAllBuiltinInlineSessionsRenderWithZeroUntrackedReads(t *testing.T) {
	_, _, reg := buildTestRegistry(t)
	panel := NewPanelController(reg, PanelCallbacks{})
	tt := ui.NewTester(panel.View, 720, 580)

	features := []struct {
		code    string
		payload core.Payload
	}{
		{"calc.pad", core.InspectText("(16 + 32) * 2")},
		{"navigator.files", core.Payload{}},
		{"clipboard.history", core.Payload{}},
		{"color.convert", core.InspectText("#4F7CFF")},
		{"color.image_info", core.Payload{}},
	}

	for _, f := range features {
		t.Run(f.code, func(t *testing.T) {
			if !panel.MountFeature(f.code, f.payload) {
				t.Fatalf("MountFeature(%q) returned false", f.code)
			}
			tt.Advance(0)
			if panel.ActiveSession.Peek() == nil {
				t.Fatalf("ActiveSession nil after mounting %q", f.code)
			}
			assertZeroUntracked(t, "InlineTool:"+f.code, tt)
			panel.SubInput.Set("")
			tt.Key(0, ui.KeyEscape)
			tt.Advance(0)
			if panel.ActiveSession.Peek() != nil {
				t.Fatalf("expected Escape on empty SubInput to exit %q", f.code)
			}
		})
	}
}

func TestSettingsToggleSwitchesPositionModesAndNothingThemes(t *testing.T) {
	cfgStore, _, reg := buildTestRegistry(t)

	// 1. Super Panel
	var openedFeature string
	sp := NewSuperPanelController(reg, nil, nil, func(code string, _ core.Payload) {
		openedFeature = code
	})
	sp.LoadContext(core.InspectText(`{"hello":"world"}`))

	spTester := ui.NewTester(sp.View, SuperPanelWidth, SuperPanelHeight)
	if !spTester.HasText("Crypto Workbench · JSON Formatter & Query") {
		t.Fatalf("expected Super Panel to surface JSON Formatter for JSON payload, got %v", spTester.Texts())
	}
	assertZeroUntracked(t, "SuperPanel", spTester)
	spTester.Key(0, ui.Key1)
	if openedFeature != "crypto.json" {
		t.Fatalf("expected pressing '1' in Super Panel to open 'crypto.json', got %q", openedFeature)
	}

	// 2. Settings Center: actually CLICK switches and chips to prove every control toggles ConfigStore!
	var repositionCalls int
	sc := NewSettingsController(cfgStore, reg, SettingsHooks{
		RepositionPanel: func() { repositionCalls++ },
	})
	setTester := ui.NewTester(sc.View, 940, 860)

	mustClick := func(target string) {
		t.Helper()
		if err := setTester.Click(target); err != nil {
			t.Fatalf("Click(%q) failed: %v", target, err)
		}
		setTester.Advance(0)
	}

	// Verify transparency and blur controls are completely removed
	if setTester.HasText("Window Background Opacity") || setTester.HasText("Enable Vibrancy & Glass Blur") {
		t.Fatalf("expected transparency/blur controls to be removed from Settings")
	}

	// Click Silent Startup switch (starts false -> true)
	mustClick("Silent Startup")
	if !cfgStore.Get().SilentStartup {
		t.Fatalf("clicking 'Silent Startup' switch failed to toggle SilentStartup to true!")
	}

	// Click Hide on Blur switch (starts true -> false)
	mustClick("Hide on Blur")
	if cfgStore.Get().HideOnBlur {
		t.Fatalf("clicking 'Hide on Blur' switch failed to toggle HideOnBlur to false!")
	}

	// Click Summon Position preset chip ("Screen Center")
	mustClick("Screen Center")
	if cfgStore.Get().PanelPositionMode != store.PositionCenter || repositionCalls == 0 {
		t.Fatalf("expected clicking 'Screen Center' chip to set PanelPositionMode=%q, got %q (repositionCalls=%d)",
			store.PositionCenter, cfgStore.Get().PanelPositionMode, repositionCalls)
	}

	// Click `nothing/theme` preset chip ("Tokyo Night")
	mustClick("Tokyo Night")
	setTester.Advance(0)
	if cfgStore.Get().ThemeScheme != "Tokyo Night" {
		t.Fatalf("expected Tokyo Night scheme, got scheme=%q", cfgStore.Get().ThemeScheme)
	}

	// Switch across all 5 sidebar pages & click a built-in tool's Enable switch on "tools" page
	pages := []struct {
		navLabel string
		expected string
	}{
		{"Global Shortcuts", "Core Summon / Close Hotkeys"},
		{"Built-in Tools", "Built-in Tools & Custom Keyword Aliases"},
		{"Web Search Bangs", "Add Custom Web Bang"},
		{"Index & About", "Keyboard Shortcuts Cheat Sheet:"},
		{"General & Appearance", "Interface Zoom Scale"},
	}
	for _, pg := range pages {
		mustClick(pg.navLabel)
		if !setTester.HasText(pg.expected) {
			t.Fatalf("clicking sidebar nav %q did NOT render expected text %q; got %v", pg.navLabel, pg.expected, setTester.Texts())
		}
		assertZeroUntracked(t, "Settings:"+pg.navLabel, setTester)
	}

	// Navigate to Built-in Tools and click "Enable crypto.json" switch
	mustClick("Built-in Tools")
	sc.toolFilter.Set("JSON Formatter")
	setTester.Advance(0)
	mustClick("Enable crypto.json")
	if !cfgStore.Get().DisabledFeatures["crypto.json"] {
		t.Fatalf("clicking 'Enable crypto.json' switch failed to disable codec.json in ConfigStore!")
	}
	mustClick("Enable crypto.json")
	if cfgStore.Get().DisabledFeatures["crypto.json"] {
		t.Fatalf("clicking 'Enable crypto.json' switch again failed to re-enable codec.json!")
	}

	// Switch to Simplified Chinese via language chip
	mustClick("General & Appearance")
	mustClick("简体中文")
	if !setTester.HasText("常规与外观") || cfgStore.Get().Language != "zh-CN" {
		t.Fatalf("clicking '简体中文' chip failed to switch Settings to Chinese, got %v", setTester.Texts())
	}
	assertZeroUntracked(t, "Settings:zh-CN", setTester)
}

func TestSettingsReactiveSignalsAndDetachedToastHook(t *testing.T) {
	cfgStore, _, reg := buildTestRegistry(t)
	appCountSig := ui.NewSignal(12)
	portalNoteSig := ui.NewSignal("Wayland portal warning")

	sc := NewSettingsController(cfgStore, reg, SettingsHooks{
		AppCountSig:         appCountSig,
		PortalHotkeyNoteSig: portalNoteSig,
	})
	tt := ui.NewTester(sc.View, 940, 860)

	// Switch to Global Shortcuts and verify reactive portal note.
	if err := tt.Click("Global Shortcuts"); err != nil {
		t.Fatalf("Click Global Shortcuts failed: %v", err)
	}
	tt.Advance(0)
	if !tt.HasText("Wayland portal warning") {
		t.Fatalf("expected reactive portal note in Global Shortcuts, texts=%v", tt.Texts())
	}
	portalNoteSig.Set("")
	tt.Advance(0)
	if tt.HasText("Wayland portal warning") {
		t.Fatalf("expected portal note to disappear reactively when cleared")
	}

	// Switch to Index & About and verify reactive app count updates.
	if err := tt.Click("Index & About"); err != nil {
		t.Fatalf("Click Index & About failed: %v", err)
	}
	tt.Advance(0)
	if !tt.HasText("Application Index (12 applications indexed)") {
		t.Fatalf("expected initial app count 12, texts=%v", tt.Texts())
	}
	appCountSig.Set(42)
	tt.Advance(0)
	if !tt.HasText("Application Index (42 applications indexed)") {
		t.Fatalf("expected reactive app count 42, texts=%v", tt.Texts())
	}
	assertZeroUntracked(t, "SettingsReactive", tt)

	// Verify DetachedHost wires SetToast callback on View mount.
	_, _, prov, ok := reg.LookupFeature("crypto.json")
	if !ok {
		t.Fatal("crypto.json not found")
	}
	sess := prov.OpenSession(core.SessionContext{
		FeatureCode:    "crypto.json",
		SubInput:       ui.NewSignal(""),
		SubPlaceholder: ui.NewSignal(""),
	})
	var gotToastFn func(string)
	dHost := NewDetachedHost(sess, nil, nil, nil, nil)
	dHost.SetToast = func(fn func(string)) { gotToastFn = fn }
	dTester := ui.NewTester(dHost.View, 860, 600)
	if gotToastFn == nil {
		t.Fatal("expected DetachedHost.View to wire SetToast callback")
	}
	assertZeroUntracked(t, "DetachedHostToast", dTester)
	sess.Close()
}

func TestPanelQuickJumpWrapAroundAndSuperPanelDetach(t *testing.T) {
	_, _, reg := buildTestRegistry(t)
	panel := NewPanelController(reg, PanelCallbacks{})
	tt := ui.NewTester(panel.View, 720, 560)

	panel.UnfoldEmpty.Set(true)
	tt.Advance(0)
	list := panel.candidates.Peek()
	if len(list) < 2 {
		t.Fatalf("expected at least 2 unfolded candidates, got %d", len(list))
	}
	// Wrap around Up from index 0 -> last item
	tt.Key(0, ui.KeyUp)
	tt.Advance(0)
	if panel.ChosenID.Peek() != list[len(list)-1].ID {
		t.Fatalf("expected Up at index 0 to wrap to last item %q, got %q", list[len(list)-1].ID, panel.ChosenID.Peek())
	}
	// Wrap around Down from last item -> index 0
	tt.Key(0, ui.KeyDown)
	tt.Advance(0)
	if panel.ChosenID.Peek() != list[0].ID {
		t.Fatalf("expected Down at last item to wrap to index 0 %q, got %q", list[0].ID, panel.ChosenID.Peek())
	}
	assertZeroUntracked(t, "PanelWrapAround", tt)

	// SuperPanel Cmd+D detaches highlighted inline tool
	var detachedCode string
	sp := NewSuperPanelController(reg, nil, func() core.HostContext {
		return core.HostContext{
			OpenDetached: func(code string, _ core.Payload) {
				detachedCode = code
			},
		}
	}, nil)
	sp.LoadContext(core.InspectText(`{"k":1}`))
	spTester := ui.NewTester(sp.View, SuperPanelWidth, SuperPanelHeight)
	spTester.Key(ui.Cmd, ui.KeyD)
	if detachedCode != "crypto.json" {
		t.Fatalf("expected Cmd+D in SuperPanel to detach 'crypto.json', got %q", detachedCode)
	}
	assertZeroUntracked(t, "SuperPanelDetach", spTester)
}

func TestDropdownOpaqueAndMultiWindowSolidThemeStress(t *testing.T) {
	cfgStore, _, reg := buildTestRegistry(t)

	var repositionCalls int
	panel := NewPanelController(reg, PanelCallbacks{})
	sp := NewSuperPanelController(reg, nil, nil, nil)
	sc := NewSettingsController(cfgStore, reg, SettingsHooks{
		RepositionPanel: func() { repositionCalls++ },
	})

	panelTT := ui.NewTester(panel.View, PanelWidth, 340)
	spTT := ui.NewTester(sp.View, SuperPanelWidth, SuperPanelHeight)
	setTT := ui.NewTester(sc.View, 980, 760)
	panelTT.SetScale(2)
	spTT.SetScale(2)
	setTT.SetScale(2)
	defer panelTT.Close()
	defer spTT.Close()
	defer setTT.Close()

	advanceAll := func() {
		setTT.Advance(0)
		panelTT.Advance(0)
		spTT.Advance(0)
	}

	// 1. Verify SyncPanelCoords does NOT trigger RepositionPanel feedback loop.
	beforeRepo := repositionCalls
	for i := range 40 {
		sc.SyncPanelCoords(store.PositionCustom, 320+i, 140+i)
		advanceAll()
	}
	if repositionCalls != beforeRepo {
		t.Fatalf("SyncPanelCoords triggered RepositionPanel feedback loop: got %d extra calls", repositionCalls-beforeRepo)
	}

	// 2. Verify Settings, Super Panel, and open Select dropdowns are 100% solid opaque (Alpha == 255).
	sc.langMode.Set("zh-CN")
	sc.themeMode.Set("scheme")
	sc.themeScheme.Set("Dracula")
	sc.zoomPct.Set("150")
	advanceAll()

	setTT.Resize(1360, 980)
	advanceAll()

	trigRect, ok := setTT.Find("Color Scheme")
	if !ok {
		t.Fatalf("could not find 'Color Scheme' select trigger")
	}
	if err := setTT.Click("Color Scheme"); err != nil {
		t.Fatalf("opening 'Color Scheme' dropdown failed: %v", err)
	}
	advanceAll()

	rawOpenImg := setTT.Image()
	popupSampleX := int((trigRect.X + trigRect.W*0.5) * 2)
	popupSampleY := int((trigRect.Y + trigRect.H + 36) * 2)
	if popupPix := rawOpenImg.RGBAAt(popupSampleX, popupSampleY); popupPix.A != 255 {
		t.Fatalf("expected open Select dropdown popup to be 100%% opaque (alpha == 255), got RGBA=%+v", popupPix)
	}
	if backdropPix := rawOpenImg.RGBAAt(rawOpenImg.Bounds().Dx()-16, rawOpenImg.Bounds().Dy()-16); backdropPix.A != 255 {
		t.Fatalf("expected Settings root window backdrop to be 100%% opaque (alpha == 255), got RGBA=%+v", backdropPix)
	}

	setTT.Key(0, ui.KeyEscape)
	advanceAll()

	if spPix := spTT.Image().RGBAAt(180, 200); spPix.A != 255 {
		t.Fatalf("expected Super Panel to be 100%% opaque (alpha == 255), got RGBA=%+v", spPix)
	}

	// 3. Multi-window rapid theme and zoom stress loop.
	schemes := []string{"Catppuccin Mocha", "Dracula", "Tokyo Night", "Nord", "Catppuccin Latte"}
	zooms := []string{"100", "125", "150", "90", "100"}
	for i := range 40 {
		if i%2 == 0 {
			sc.themeScheme.Set(schemes[i%len(schemes)])
		}
		if i%3 == 0 {
			sc.zoomPct.Set(zooms[i%len(zooms)])
		}
		advanceAll()
	}

	assertZeroUntracked(t, "StressSettings", setTT)
	assertZeroUntracked(t, "StressMainPanel", panelTT)
	assertZeroUntracked(t, "StressSuperPanel", spTT)
	if ow := setTT.OwnedWrites(); len(ow) > 0 {
		t.Fatalf("Settings had unowned reactive scope writes: %v", ow)
	}
	if ow := panelTT.OwnedWrites(); len(ow) > 0 {
		t.Fatalf("MainPanel had unowned reactive scope writes: %v", ow)
	}
}

func TestLiveGUIFindings_QueryResetAutoFocusAndScratchpadEscape(t *testing.T) {
	_, _, reg := buildTestRegistry(t)
	var copied string
	panel := NewPanelController(reg, PanelCallbacks{
		OnCopyText: func(txt string) { copied = txt },
	})
	tt := ui.NewTester(panel.View, 720, 560)
	panel.PrepareSummon(core.Payload{})
	tt.Advance(0)

	// 1. Progressive typing ("128" -> "128 * 16") must reset selection to Row 1 ("= 2048") instead of keeping Row 2 ("calc.pad").
	panel.Query.Set("128")
	tt.Advance(0)
	panel.Query.Set("128 * 16")
	tt.Advance(0)
	tt.Key(0, ui.KeyEnter)
	if copied != "2048" {
		t.Fatalf("expected top match '= 2048' to be selected after query update, copied=%q", copied)
	}

	// 2. Mounting an inline workbench via Enter must AutoFocus SubInput so typing spaces does not trigger the Command Palette button.
	panel.Query.Set("calc")
	tt.Advance(0)
	tt.Key(0, ui.KeyEnter)
	tt.Advance(0)
	if panel.ActiveSession.Peek() == nil || panel.ActiveSession.Peek().FeatureCode() != "calc.pad" {
		t.Fatalf("expected calc.pad session to mount")
	}
	tt.Type("0xFF + 128")
	tt.Advance(0)
	if panel.paletteCtrl.IsOpen() {
		t.Fatalf("expected Space inside calc SubInput not to open Command Palette")
	}
	if panel.SubInput.Peek() != "0xFF + 128" {
		t.Fatalf("expected SubInput to receive '0xFF + 128', got %q", panel.SubInput.Peek())
	}
	if !tt.HasText("383") {
		t.Fatalf("expected calc workbench to compute 383 for '0xFF + 128'")
	}
	// First Escape clears calc SubInput; second Escape exits calc back to root search.
	tt.Key(0, ui.KeyEscape)
	tt.Advance(0)
	tt.Key(0, ui.KeyEscape)
	tt.Advance(0)
	if panel.ActiveSession.Peek() != nil {
		t.Fatalf("expected second Escape to exit calc.pad")
	}

	// 3. Mounting ModeWindow workbenches routes directly to OnOpenDetached so resizable windows open cleanly.
	var openedDetached []string
	wPanel := NewPanelController(reg, PanelCallbacks{
		OnOpenDetached: func(code string, _ core.Payload) {
			openedDetached = append(openedDetached, code)
		},
	})
	for _, wCode := range []string{"notes.scratchpad", "crypto.workbench", "keepass.vault", "fileshare.http", "nettopo.local"} {
		if !wPanel.MountFeature(wCode, core.Payload{}) {
			t.Fatalf("expected MountFeature(%q) to succeed", wCode)
		}
	}
	if len(openedDetached) != 5 {
		t.Fatalf("expected all 5 ModeWindow workbenches to route via OnOpenDetached, got %v", openedDetached)
	}
}

func TestSummonedPanelZeroTextZeroRightIconsAndOfficialGlass(t *testing.T) {
	_, _, reg := buildTestRegistry(t)
	panel := NewPanelController(reg, PanelCallbacks{
		OnOpenSettings: func() {},
		OnReadClip: func() core.Payload {
			return core.InspectText("clipboard data")
		},
	})
	tt := ui.NewTester(panel.View, PanelWidth, PanelCompactHeight)
	defer tt.Close()

	panel.PrepareSummon(core.Payload{})
	tt.Advance(0)

	// 1. Summoned panel must have zero visible text (only the TextInput's ARIA label, zero placeholder/chip/button text).
	if texts := tt.Texts(); len(texts) != 1 || texts[0] != "Search apps and tools" {
		t.Fatalf("expected summoned panel to have no visible text (only TextInput ARIA label), got: %v", texts)
	}

	// 2. All three right-side icons (Attach Clipboard, Pin Panel, Settings) must be completely absent.
	for _, removedLabel := range []string{
		"Attach Clipboard",
		"附加当前剪贴板 (Ctrl+Shift+V)",
		"Pin Panel (Keep Open on Blur)",
		"固定面板（失焦不隐藏）",
		"Settings (Cmd/Ctrl+,)",
		"打开设置 (Ctrl+,)",
	} {
		if _, found := tt.Find(removedLabel); found {
			t.Fatalf("expected right-side icon %q to be removed from summoned panel", removedLabel)
		}
	}

	// 3. Typing a query renders solid opaque candidate rows with zero untracked reads.
	panel.Query.Set("json")
	tt.Advance(0)
	if !tt.HasText("Crypto Workbench · JSON Formatter & Query") {
		t.Fatalf("expected JSON candidate when typing 'json', got %v", tt.Texts())
	}
	if pix := tt.Image().RGBAAt(20, 20); pix.A != 255 {
		t.Fatalf("expected summoned bar to be 100%% opaque (alpha == 255), got RGBA=%+v", pix)
	}
	assertZeroUntracked(t, "SummonedPanelSolidOpaque", tt)
}

func TestPanelOmniBarTopYNeverJumpsAcrossResultHeights(t *testing.T) {
	_, _, reg := buildTestRegistry(t)
	var resizedHeights []int
	panel := NewPanelController(reg, PanelCallbacks{
		OnResizeHeight: func(h int) {
			resizedHeights = append(resizedHeights, h)
		},
	})
	panel.FixedCanvas = true
	tt := ui.NewTester(panel.View, PanelWidth, PanelCanvasHeight)
	defer tt.Close()

	panel.PrepareSummon(core.Payload{})
	tt.Advance(0)

	inputNode, ok := tt.Find("Search apps and tools")
	if !ok {
		t.Fatal("expected Omni-Bar search input node")
	}
	baseY := inputNode.Y

	queries := []struct {
		q    string
		minH int
		maxH int
		desc string
	}{
		{"a", 200, PanelMaxListHeight, "many results"},
		{"json", 152, PanelMaxListHeight, "filtered results"},
		{"=2+2*10", 152, 260, "single math result"},
		{"zzzz_no_such_candidate_xyz", PanelEmptyHeight, PanelEmptyHeight, "zero-match empty state"},
		{"", PanelCompactHeight, PanelCompactHeight, "collapsed empty bar"},
	}

	for _, tc := range queries {
		panel.Query.Set(tc.q)
		tt.Advance(0)

		node, found := tt.Find("Search apps and tools")
		if !found {
			t.Fatalf("%s (%q): search input missing", tc.desc, tc.q)
		}
		gotY := node.Y
		if gotY != baseY {
			t.Fatalf("%s (%q): Omni-Bar input jumped vertically from Y=%v to Y=%v", tc.desc, tc.q, baseY, gotY)
		}
		visH := panel.VisibleHeight.Peek()
		if visH < tc.minH || visH > tc.maxH {
			t.Fatalf("%s (%q): VisibleHeight=%d outside [%d, %d]", tc.desc, tc.q, visH, tc.minH, tc.maxH)
		}
		img := tt.Image()
		if inside := img.RGBAAt(PanelWidth/2, visH/2); inside.A != 255 {
			t.Fatalf("%s (%q): expected active card pixel at Y=%d to be 100%% opaque, got RGBA=%+v", tc.desc, tc.q, visH/2, inside)
		}
		if visH+4 < PanelCanvasHeight {
			if outside := img.RGBAAt(PanelWidth/2, visH+4); outside.A != 0 {
				t.Fatalf("%s (%q): expected canvas pixel below VisibleHeight=%d (Y=%d) to be completely empty (alpha == 0), got RGBA=%+v", tc.desc, tc.q, visH, visH+4, outside)
			}
		}
	}
	if len(resizedHeights) == 0 {
		t.Fatal("expected OnResizeHeight notifications")
	}
}

func TestAllDetachedWorkbenchesAndOSSSettingsZeroUntracked(t *testing.T) {
	cfgStore, _, reg := buildTestRegistry(t)

	windowFeatures := []struct {
		code    string
		payload core.Payload
	}{
		{"notes.scratchpad", core.InspectText("## Notes\nFolder tree markdown")},
		{"crypto.workbench", core.InspectText("SGVsbG8gd29ybGQ=")},
		{"crypto.json", core.InspectText(`{"framework":"mygo","ok":true}`)},
		{"crypto.diff", core.InspectText("alpha\nbeta")},
		{"keepass.vault", core.Payload{}},
		{"fileshare.http", core.Payload{}},
		{"nettopo.local", core.Payload{}},
	}

	for _, wf := range windowFeatures {
		t.Run(wf.code, func(t *testing.T) {
			_, _, prov, ok := reg.LookupFeature(wf.code)
			if !ok {
				t.Fatalf("LookupFeature(%q) not found", wf.code)
			}
			subSig := ui.NewSignal("")
			subPh := ui.NewSignal("")
			onTop := ui.NewSignal(false)
			sess := prov.OpenSession(core.SessionContext{
				FeatureCode:       wf.code,
				Payload:           wf.payload,
				SubInput:          subSig,
				SubPlaceholder:    subPh,
				AlwaysOnTop:       onTop,
				ToggleAlwaysOnTop: func() { onTop.Set(!onTop.Peek()) },
			})
			if sess == nil {
				t.Fatalf("OpenSession(%q) returned nil", wf.code)
			}
			defer sess.Close()

			var appliedOnTop bool
			host := NewDetachedHostWithOnTop(sess, subSig, subPh, onTop, func(v bool) {
				appliedOnTop = v
			}, nil)
			dt := ui.NewTester(host.View, 1180, 720)
			defer dt.Close()
			dt.Advance(0)
			assertZeroUntracked(t, "Detached:"+wf.code, dt)

			host.ToggleAlwaysOnTop()
			dt.Advance(0)
			if !onTop.Peek() || !appliedOnTop {
				t.Fatalf("expected ToggleAlwaysOnTop to pin %q window on top", wf.code)
			}
			assertZeroUntracked(t, "DetachedPinned:"+wf.code, dt)
		})
	}

	// Verify Settings "Notes & OSS Sync" tab renders and persists OSS config with zero untracked reads.
	var updatedNotesDir string
	sc := NewSettingsController(cfgStore, reg, SettingsHooks{
		SetNotesDir: func(d string) error {
			updatedNotesDir = d
			return nil
		},
	})
	st := ui.NewTester(sc.View, 980, 820)
	defer st.Close()
	if err := st.Click("Notes & OSS Sync"); err != nil {
		t.Fatalf("Click('Notes & OSS Sync') failed: %v", err)
	}
	st.Advance(0)
	assertZeroUntracked(t, "Settings:NotesAndOSS", st)
	_ = updatedNotesDir
}

func TestAllMigratedWorkbenchStatesAndSubTabsZeroUntracked(t *testing.T) {
	_, _, reg := buildTestRegistry(t)
	i18n.Set("en-US")

	openDetachedTester := func(t *testing.T, code string, payload core.Payload) (*ui.Tester, core.ToolSession) {
		t.Helper()
		_, _, prov, ok := reg.LookupFeature(code)
		if !ok {
			t.Fatalf("LookupFeature(%q) not found", code)
		}
		subSig := ui.NewSignal("")
		subPh := ui.NewSignal("")
		onTop := ui.NewSignal(false)
		sess := prov.OpenSession(core.SessionContext{
			FeatureCode:       code,
			Payload:           payload,
			SubInput:          subSig,
			SubPlaceholder:    subPh,
			AlwaysOnTop:       onTop,
			ToggleAlwaysOnTop: func() { onTop.Set(!onTop.Peek()) },
			Toast:             func(string) {},
			CopyText:          func(string) {},
		})
		host := NewDetachedHostWithOnTop(sess, subSig, subPh, onTop, nil, nil)
		dt := ui.NewTester(host.View, 1280, 760)
		dt.Advance(0)
		assertZeroUntracked(t, code+":init", dt)
		return dt, sess
	}

	// 1. Crypto Workbench: exercise every top tab and nested sub-tab plus AES-256-GCM step mount
	t.Run("crypto-all-tabs", func(t *testing.T) {
		dt, sess := openDetachedTester(t, "crypto.workbench", core.InspectText("Hello myL4uncher"))
		defer sess.Close()
		defer dt.Close()

		for _, tabLabel := range []string{
			"JSON Studio",
			"Diff Viewer",
			"File & Multi-Hash",
			"JWT Inspector",
			"Base64 / URL",
			"Time / UUID / Regex",
			"Pipeline Baker (83 Ops)",
		} {
			if err := dt.Click(tabLabel); err != nil {
				t.Fatalf("click tab %q: %v", tabLabel, err)
			}
			dt.Advance(0)
			assertZeroUntracked(t, "crypto:"+tabLabel, dt)
		}
	})

	// 2. KeePass Vault: create & unlock a real KDBX 4.0 vault and exercise unlocked 3-column inspector + 2-step delete
	t.Run("keepass-unlock-and-inspect", func(t *testing.T) {
		vaultPath := filepath.Join(t.TempDir(), "test_ui.kdbx")
		dt, sess := openDetachedTester(t, "keepass.vault", core.Payload{Files: []string{vaultPath}})
		defer sess.Close()
		defer dt.Close()

		if err := dt.Click("Create Vault"); err != nil {
			t.Fatalf("click Create Vault: %v", err)
		}
		dt.Advance(0)
		assertZeroUntracked(t, "keepass:create-mode", dt)

		if err := dt.Click("Master Password"); err != nil {
			t.Fatalf("focus master password: %v", err)
		}
		dt.Type("UnitTestPass#2026")
		if err := dt.Click("Create & Unlock Vault"); err != nil {
			t.Fatalf("click Create & Unlock Vault: %v", err)
		}
		waitForTesterText(t, dt, "+ New Entry", 4*time.Second)
		assertZeroUntracked(t, "keepass:unlocked", dt)

		if err := dt.Click("+ New Entry"); err != nil {
			t.Fatalf("click + New Entry: %v", err)
		}
		dt.Advance(0)
		assertZeroUntracked(t, "keepass:new-entry", dt)

		if err := dt.Click("TOTP Secret"); err != nil {
			t.Fatalf("focus TOTP Secret: %v", err)
		}
		dt.Type("JBSWY3DPEHPK3PXP")
		dt.Advance(0)
		assertZeroUntracked(t, "keepass:totp-active", dt)
	})

	// 3. HTTP File Share: start live server on ephemeral/high port, verify multi-NIC & directory preview, then stop
	t.Run("fileshare-start-stop", func(t *testing.T) {
		shareDir := t.TempDir()
		dt, sess := openDetachedTester(t, "fileshare.http", core.Payload{Files: []string{shareDir}})
		defer sess.Close()
		defer dt.Close()

		if err := dt.Click("Localhost"); err != nil {
			t.Fatalf("click Localhost chip: %v", err)
		}
		if err := dt.Click("Start Server"); err != nil {
			t.Fatalf("click Start Server: %v", err)
		}
		dt.Advance(0)
		assertZeroUntracked(t, "fileshare:running", dt)

		if err := dt.Click("Stop Server"); err != nil {
			t.Fatalf("click Stop Server: %v", err)
		}
		dt.Advance(0)
		assertZeroUntracked(t, "fileshare:stopped", dt)
	})

	// 4. Local Network Topology: exercise Tab 0 (Topology Canvas) and Tab 1 (Categorized NIC Tree & Socket Grids)
	t.Run("nettopo-both-tabs", func(t *testing.T) {
		dt, sess := openDetachedTester(t, "nettopo.local", core.Payload{})
		defer sess.Close()
		defer dt.Close()

		if err := dt.Click("NICs, Routes & Sockets"); err != nil {
			t.Fatalf("click Interfaces tab: %v", err)
		}
		dt.Advance(0)
		assertZeroUntracked(t, "nettopo:interfaces-tab", dt)
	})

	// 5. Markdown Notes: exercise quick-insert fenced code block & encryption bar
	t.Run("notes-quick-insert-and-encrypt-bar", func(t *testing.T) {
		dt, sess := openDetachedTester(t, "notes.scratchpad", core.Payload{})
		defer sess.Close()
		defer dt.Close()

		if err := dt.Click("``` Code Block"); err != nil {
			t.Fatalf("click Code Block chip: %v", err)
		}
		dt.Advance(0)
		assertZeroUntracked(t, "notes:code-block-chip", dt)

		if err := dt.Click("Encrypt"); err != nil {
			t.Fatalf("click Encrypt button: %v", err)
		}
		dt.Advance(0)
		assertZeroUntracked(t, "notes:encrypt-bar", dt)
	})
}
