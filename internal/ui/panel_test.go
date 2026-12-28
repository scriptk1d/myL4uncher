package ui

import (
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

	// 6. Search Clipboard History using Mandarin Pinyin initials "jtb" ("剪贴板")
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

	// Switch to Simplified Chinese via "简体中文" chip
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
