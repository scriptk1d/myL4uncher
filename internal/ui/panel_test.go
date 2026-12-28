package ui

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/scriptk1d/myL4uncher/internal/builtin/calc"
	"github.com/scriptk1d/myL4uncher/internal/builtin/clipboard"
	"github.com/scriptk1d/myL4uncher/internal/builtin/codec"
	"github.com/scriptk1d/myL4uncher/internal/builtin/colornotes"
	"github.com/scriptk1d/myL4uncher/internal/builtin/navigator"
	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/search"
	"github.com/scriptk1d/myL4uncher/internal/store"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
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
	reg.Register(colornotes.NewProvider(noteStore))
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
		{"codec.json", core.InspectText(`{"framework":"mygo","native":true}`)},
		{"codec.diff", core.InspectText("line 1\nline 2")},
		{"codec.base64", core.InspectText("SGVsbG8gd29ybGQ=")},
		{"codec.url", core.InspectText("https://mygo.run/search?q=launcher&lang=go")},
		{"codec.jwt", core.InspectText("eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiJ1c2VyLTEifQ.sig")},
		{"codec.hash", core.InspectText("checksum target")},
		{"codec.time", core.InspectText("1735312784")},
		{"codec.uuid", core.Payload{}},
		{"codec.regex", core.InspectText("contact dev@myl4uncher.app")},
		{"navigator.files", core.Payload{}},
		{"clipboard.history", core.Payload{}},
		{"color.convert", core.InspectText("#4F7CFF")},
		{"color.image_info", core.Payload{}},
		{"notes.scratchpad", core.InspectText("## Idea\nPure Go launcher")},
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
	if !spTester.HasText("JSON Formatter & Inspector") {
		t.Fatalf("expected Super Panel to surface JSON Formatter for JSON payload, got %v", spTester.Texts())
	}
	assertZeroUntracked(t, "SuperPanel", spTester)
	spTester.Key(0, ui.Key1)
	if openedFeature != "codec.json" {
		t.Fatalf("expected pressing '1' in Super Panel to open 'codec.json', got %q", openedFeature)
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

	// Click Gaussian Blur switch (starts true -> false -> true)
	if !cfgStore.Get().GaussianBlur {
		t.Fatalf("expected initial GaussianBlur=true")
	}
	mustClick("Gaussian Blur")
	if cfgStore.Get().GaussianBlur {
		t.Fatalf("clicking 'Gaussian Blur' switch failed to toggle GaussianBlur to false!")
	}
	mustClick("Gaussian Blur")
	if !cfgStore.Get().GaussianBlur {
		t.Fatalf("second click on 'Gaussian Blur' switch failed to toggle GaussianBlur back to true!")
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

	// Click `nothing/theme` preset chip ("Tokyo Night") & adjust opacity to 25%
	mustClick("Tokyo Night")
	sc.opacityPct.Set(25)
	setTester.Advance(0)
	if cfgStore.Get().ThemeScheme != "Tokyo Night" || uikit.OpacitySignal.Peek() != 0.25 {
		t.Fatalf("expected Tokyo Night scheme & 0.25 opacity, got scheme=%q opacity=%v",
			cfgStore.Get().ThemeScheme, uikit.OpacitySignal.Peek())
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
		{"General & Appearance", "Window Background Opacity"},
	}
	for _, pg := range pages {
		mustClick(pg.navLabel)
		if !setTester.HasText(pg.expected) {
			t.Fatalf("clicking sidebar nav %q did NOT render expected text %q; got %v", pg.navLabel, pg.expected, setTester.Texts())
		}
		assertZeroUntracked(t, "Settings:"+pg.navLabel, setTester)
	}

	// Navigate to Built-in Tools and click "Enable codec.json" switch
	mustClick("Built-in Tools")
	sc.toolFilter.Set("JSON Formatter")
	setTester.Advance(0)
	mustClick("Enable codec.json")
	if !cfgStore.Get().DisabledFeatures["codec.json"] {
		t.Fatalf("clicking 'Enable codec.json' switch failed to disable codec.json in ConfigStore!")
	}
	mustClick("Enable codec.json")
	if cfgStore.Get().DisabledFeatures["codec.json"] {
		t.Fatalf("clicking 'Enable codec.json' switch again failed to re-enable codec.json!")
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
	_, _, prov, ok := reg.LookupFeature("codec.json")
	if !ok {
		t.Fatal("codec.json not found")
	}
	sess := prov.OpenSession(core.SessionContext{
		FeatureCode:    "codec.json",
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
	if detachedCode != "codec.json" {
		t.Fatalf("expected Cmd+D in SuperPanel to detach 'codec.json', got %q", detachedCode)
	}
	assertZeroUntracked(t, "SuperPanelDetach", spTester)
}

func TestDropdownOpaqueLiquidGlassAndMultiWindowStress(t *testing.T) {
	cfgStore, _, reg := buildTestRegistry(t)

	var repositionCalls int
	panel := NewPanelController(reg, PanelCallbacks{})
	sp := NewSuperPanelController(reg, nil, nil, nil)
	sc := NewSettingsController(cfgStore, reg, SettingsHooks{
		RepositionPanel: func() { repositionCalls++ },
	})

	// Mount all three windows simultaneously in the same shared reactive graph, just like runtime!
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

	// 1. Verify SyncPanelCoords does NOT trigger RepositionPanel feedback loop!
	beforeRepo := repositionCalls
	for i := range 40 {
		sc.SyncPanelCoords(store.PositionCustom, 320+i, 140+i)
		advanceAll()
	}
	if repositionCalls != beforeRepo {
		t.Fatalf("SyncPanelCoords triggered RepositionPanel feedback loop: got %d extra calls", repositionCalls-beforeRepo)
	}

	// 2. Reproduce user's exact failing state (image_26c0a7.jpg):
	//    zh-CN, Dracula, 150% UI Zoom, 10% Window Opacity, Liquid Glass, and OPEN "Color Scheme" dropdown!
	sc.langMode.Set("zh-CN")
	sc.themeMode.Set("scheme")
	sc.themeScheme.Set("Dracula")
	sc.blurStyle.Set(store.BlurStyleLiquidGlass)
	sc.gaussianBlur.Set(true)
	sc.blurChildren.Set(true)
	sc.opacityPct.Set(10)
	sc.zoomPct.Set("150")
	advanceAll()

	// Resize Settings tester to 150% scaled viewport just like app.go does on 150% UI Zoom.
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
	// Sample a pixel inside the open dropdown popup menu below the trigger button (in 2x device pixels)
	// and verify its alpha is near-opaque (>= 245) while a backdrop pixel on the far top-right margin
	// is genuinely translucent (< 140) at 10% window opacity!
	popupSampleX := int((trigRect.X + trigRect.W*0.5) * 2)
	popupSampleY := int((trigRect.Y + trigRect.H + 36) * 2)
	if popupSampleX <= 0 || popupSampleX >= rawOpenImg.Bounds().Dx() || popupSampleY <= 0 || popupSampleY >= rawOpenImg.Bounds().Dy() {
		t.Fatalf("invalid popup sample coords (%d, %d) in %v", popupSampleX, popupSampleY, rawOpenImg.Bounds())
	}
	popupPix := rawOpenImg.RGBAAt(popupSampleX, popupSampleY)
	if popupPix.A < 245 {
		t.Fatalf("expected open Select dropdown popup to be opaque (alpha >= 245) at 10%% window opacity, got RGBA=%+v", popupPix)
	}
	backdropPix := rawOpenImg.RGBAAt(rawOpenImg.Bounds().Dx()-16, rawOpenImg.Bounds().Dy()-16)
	if backdropPix.A > 140 {
		t.Fatalf("expected Settings root window backdrop at 10%% opacity to remain translucent (alpha <= 140), got RGBA=%+v", backdropPix)
	}

	saveVerifyCompositeIfRequested(t, "1_dropdown_open_dracula_10pct_150zoom.png", rawOpenImg, true)

	// Choose an option from the open dropdown ("Dracula") to close it cleanly.
	setTT.Key(0, ui.KeyEscape)
	advanceAll()

	// 3. Render Settings & Main Panel in Dark Liquid Glass (100% zoom, 2x Retina) and Light Liquid Glass!
	sc.zoomPct.Set("100")
	setTT.Resize(960, 760)
	sc.opacityPct.Set(42)
	sc.themeMode.Set("scheme")
	sc.themeScheme.Set("Dracula")
	sc.blurStyle.Set(store.BlurStyleLiquidGlass)
	panel.Attached.Set(core.InspectText("checksum target"))
	sp.LoadContext(core.InspectText(`{"glass":"liquid"}`))
	advanceAll()

	saveVerifyCompositeIfRequested(t, "2_settings_liquid_glass_dark.png", setTT.Image(), true)
	saveVerifyCompositeIfRequested(t, "3_main_panel_liquid_glass_dark.png", panelTT.Image(), true)

	// Switch to Light Liquid Glass ("Catppuccin Latte") matching image_26b99e.jpg!
	sc.themeScheme.Set("Catppuccin Latte")
	sc.opacityPct.Set(48)
	advanceAll()

	saveVerifyCompositeIfRequested(t, "4_settings_liquid_glass_light.png", setTT.Image(), false)
	saveVerifyCompositeIfRequested(t, "5_main_panel_liquid_glass_light.png", panelTT.Image(), false)

	// 4. Multi-window rapid settings adjustment stress loop: sweep sliders, blur styles, themes, and zoom!
	schemes := []string{"Catppuccin Mocha", "Dracula", "Tokyo Night", "Nord", "Catppuccin Latte"}
	zooms := []string{"100", "125", "150", "90", "100"}
	for i := range 60 {
		sc.opacityPct.Set(float64(10 + (i*17)%91))
		if i%3 == 0 {
			if sc.blurStyle.Peek() == store.BlurStyleLiquidGlass {
				sc.blurStyle.Set(store.BlurStyleFrosted)
			} else {
				sc.blurStyle.Set(store.BlurStyleLiquidGlass)
			}
		}
		if i%4 == 0 {
			sc.themeScheme.Set(schemes[i%len(schemes)])
		}
		if i%5 == 0 {
			sc.zoomPct.Set(zooms[i%len(zooms)])
		}
		if i%7 == 0 {
			sc.gaussianBlur.Set(i%14 != 0)
			sc.blurChildren.Set(i%21 != 0)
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

func saveVerifyCompositeIfRequested(t *testing.T, name string, fg *image.RGBA, darkDesktop bool) {
	t.Helper()
	dir := os.Getenv("MYL4_SAVE_VERIFY_PNGS")
	if dir == "" || fg == nil {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	b := fg.Bounds()
	w, h := b.Dx(), b.Dy()
	out := image.NewNRGBA(image.Rect(0, 0, w, h))

	// Paint a realistic smooth multi-tone blurred desktop wallpaper behind the translucent window
	// so per-pixel alpha translucency, opaque dropdown menus, Fresnel glass rims, and font contrast
	// can be visually inspected accurately.
	for y := 0; y < h; y++ {
		fy := float64(y) / float64(max(1, h))
		for x := 0; x < w; x++ {
			fx := float64(x) / float64(max(1, w))
			wave1 := 0.5 + 0.5*math.Sin((fx*2.6+fy*1.9)*math.Pi)
			wave2 := 0.5 + 0.5*math.Cos((fx*1.8-fy*2.4)*math.Pi)
			var br, bg, bb float64
			if darkDesktop {
				// Deep indigo/teal/violet blurred KDE desktop + subtle warm aurora ribbon
				br = 18 + 38*wave1 + 48*math.Pow(wave2, 3)
				bg = 24 + 54*(1-wave1)*0.8 + 26*wave2
				bb = 44 + 78*wave2 + 32*wave1
			} else {
				// Soft airy sky/lavender/peach blurred light desktop matching image_26b99e.jpg
				br = 224 + 26*wave1
				bg = 231 + 20*wave2
				bb = 244 + 11*(1-wave1)
			}
			// Premultiplied source-over composite: out = fg + bg * (1 - fg.A)
			p := fg.RGBAAt(x, y)
			invA := 1.0 - float64(p.A)/255.0
			cr := min(255, max(0, int(math.Round(float64(p.R)+br*invA))))
			cg := min(255, max(0, int(math.Round(float64(p.G)+bg*invA))))
			cb := min(255, max(0, int(math.Round(float64(p.B)+bb*invA))))
			out.SetNRGBA(x, y, color.NRGBA{R: uint8(cr), G: uint8(cg), B: uint8(cb), A: 255})
		}
	}

	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, out); err != nil {
		t.Fatal(err)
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

	// 3. Scratchpad stores persistent note tab title in SubInput; single Escape must exit without wiping the note title.
	if !panel.MountFeature("notes.scratchpad", core.Payload{}) {
		t.Fatalf("failed to mount notes.scratchpad")
	}
	tt.Advance(0)
	origTitle := panel.SubInput.Peek()
	if origTitle == "" {
		t.Fatalf("expected non-empty initial scratchpad tab title")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(0)
	if panel.ActiveSession.Peek() != nil {
		t.Fatalf("expected single Escape to exit notes.scratchpad without clearing tab title")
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

	// 3. Typing a query in Liquid Glass mode renders official plugins/glass SelectedRowMaterial with zero untracked reads.
	uikit.GaussianBlurSignal.Set(true)
	uikit.BlurStyleSignal.Set(store.BlurStyleLiquidGlass)
	panel.Query.Set("json")
	tt.Advance(0)
	if !tt.HasText("JSON Formatter & Inspector") {
		t.Fatalf("expected JSON candidate when typing 'json', got %v", tt.Texts())
	}
	assertZeroUntracked(t, "SummonedPanelOfficialGlass", tt)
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
	}
	if len(resizedHeights) == 0 {
		t.Fatal("expected OnResizeHeight notifications")
	}
}
