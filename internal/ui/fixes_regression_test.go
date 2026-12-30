package ui

import (
	"bytes"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/store"
	kp "github.com/scriptk1d/myL4uncher/pkg/keepass"
	"github.com/scriptk1d/nothing/ui"
)

func TestStandardHighIterKDBXUnlockRoundTripAndCustomMenu(t *testing.T) {
	_, _, reg := buildTestRegistry(t)
	i18n.Set("en-US")

	// Build a standard external-style KDBX 4.1 vault with high Argon2id iterations (I = 180).
	vaultPath := filepath.Join(t.TempDir(), "standard_external.kdbx")
	seedDB := kp.NewDatabase("External Production Vault")
	ent := kp.NewEntry("Prod SSH Gateway")
	ent.SetField("UserName", "ops-admin", false)
	ent.SetField("Password", "S3cr3t#Vault!2026", true)
	ent.SetField("URL", "ssh://10.0.0.5", false)
	ent.CustomData = map[string]string{"ext_plugin_flag": "preserve-me"}
	seedDB.Root.Entries = append(seedDB.Root.Entries, ent)

	creds := kp.NewPasswordCredentials("ExtMaster#99")
	saveOpts := kp.SaveOptions{
		MinorVersion:   1,
		KDF:            kp.KDFArgon2id,
		Cipher:         kp.CipherChaCha20,
		Compression:    true,
		Argon2Iters:    180,
		Argon2Memory:   4 * 1024 * 1024,
		Argon2Parallel: 2,
	}
	var buf bytes.Buffer
	if err := kp.Save(&buf, seedDB, creds, saveOpts); err != nil {
		t.Fatalf("kp.Save failed: %v", err)
	}
	rawBytes := buf.Bytes()
	if err := os.WriteFile(vaultPath, rawBytes, 0o600); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	_, _, prov, ok := reg.LookupFeature("keepass.vault")
	if !ok {
		t.Fatal("keepass.vault provider missing")
	}
	subSig := ui.NewSignal("")
	subPh := ui.NewSignal("")
	onTop := ui.NewSignal(false)
	sess := prov.OpenSession(core.SessionContext{
		FeatureCode:       "keepass.vault",
		Payload:           core.Payload{Files: []string{vaultPath}},
		SubInput:          subSig,
		SubPlaceholder:    subPh,
		AlwaysOnTop:       onTop,
		ToggleAlwaysOnTop: func() { onTop.Set(!onTop.Peek()) },
		Toast:             func(string) {},
		CopyText:          func(string) {},
	})
	defer sess.Close()

	host := NewDetachedHostWithOnTop(sess, subSig, subPh, onTop, nil, nil)
	dt := ui.NewTester(host.View, 1280, 760)
	dt.SetSystemMenus(true)
	defer dt.Close()
	dt.Advance(0)

	if err := dt.Click("Master Password"); err != nil {
		t.Fatalf("focus Master Password: %v", err)
	}
	dt.Type("ExtMaster#99")
	if err := dt.Click("Unlock Vault"); err != nil {
		t.Fatalf("click Unlock Vault: %v", err)
	}

	waitForTesterText(t, dt, "Prod SSH Gateway", 6*time.Second)
	assertZeroUntracked(t, "keepass:high-iter-unlocked", dt)

	// Right-click entry row: MUST open in-window custom PopoverMenu (visible in scene tree), NEVER native OS SystemMenu.
	if err := dt.RightClick("Prod SSH Gateway"); err != nil {
		t.Fatalf("RightClick entry failed: %v", err)
	}
	dt.Advance(0)
	if dt.SystemMenu() != nil {
		t.Fatalf("expected custom in-window PopoverMenu on KeePass entry right-click, got native SystemMenu")
	}
	if !dt.HasText("Copy Password") || !dt.HasText("Open URL in Browser") {
		t.Fatalf("expected custom in-window PopoverMenu items ('Copy Password', 'Open URL in Browser') in scene texts: %v", dt.Texts())
	}
	dt.Key(0, ui.KeyEscape)
	dt.Advance(0)

	// Create a second entry and save to verify original KDBX 4.1 + I=180 + ChaCha20 parameters are preserved.
	if err := dt.Click("+ New Entry"); err != nil {
		t.Fatalf("click + New Entry: %v", err)
	}
	dt.Advance(0)
	if err := dt.Click("Save Vault*"); err != nil {
		t.Fatalf("click Save (.kdbx): %v", err)
	}

	deadline := time.Now().Add(6 * time.Second)
	for {
		dt.Advance(0)
		savedRaw, rErr := os.ReadFile(vaultPath)
		if rErr == nil && !bytes.Equal(savedRaw, rawBytes) {
			reopened, oErr := kp.Open(bytes.NewReader(savedRaw), creds)
			if oErr == nil && len(reopened.Root.Entries) == 2 {
				if reopened.Header.FormatVersion() != "4.1" {
					t.Fatalf("expected KDBX 4.1 preserved on save, got %s", reopened.Header.FormatVersion())
				}
				if !strings.Contains(reopened.Header.KDFSummary(), "I=180") {
					t.Fatalf("expected Argon2 I=180 preserved on save, got %s", reopened.Header.KDFSummary())
				}
				if reopened.Header.Cipher != kp.CipherChaCha20 {
					t.Fatalf("expected ChaCha20 cipher preserved on save, got %v", reopened.Header.Cipher)
				}
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for async KDBX save round-trip")
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func TestGlobalCustomPopoverMenusAcrossAllSurfaces(t *testing.T) {
	cfgStore, _, reg := buildTestRegistry(t)
	i18n.Set("en-US")

	// 1. Main Omni-Bar: collapsed TextInput right-click expands panel height and renders custom in-window PopoverMenu.
	var lastHeight int
	panel := NewPanelController(reg, PanelCallbacks{
		OnResizeHeight: func(h int) { lastHeight = h },
	})
	panel.FixedCanvas = true
	tt := ui.NewTester(panel.View, PanelWidth, PanelCanvasHeight)
	tt.SetSystemMenus(true)
	defer tt.Close()

	panel.PrepareSummon(core.Payload{})
	tt.Advance(0)
	if lastHeight != PanelCompactHeight {
		t.Fatalf("expected initial compact height %d, got %d", PanelCompactHeight, lastHeight)
	}

	if err := tt.RightClick("Search apps and tools"); err != nil {
		t.Fatalf("RightClick Omni-Bar TextInput failed: %v", err)
	}
	tt.Advance(0)
	if tt.SystemMenu() != nil {
		t.Fatalf("Omni-Bar TextInput opened native SystemMenu instead of custom PopoverMenu")
	}
	if !tt.HasText("Select All") && !tt.HasText("Paste") {
		t.Fatalf("expected custom edit PopoverMenu items rendered in window, got texts=%v", tt.Texts())
	}
	if lastHeight < 260 {
		t.Fatalf("expected collapsed Omni-Bar to expand height >= 260 while custom PopoverMenu is open, got %d", lastHeight)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(0)
	if lastHeight != PanelCompactHeight {
		t.Fatalf("expected Omni-Bar height to return to %d after closing custom PopoverMenu, got %d", PanelCompactHeight, lastHeight)
	}

	// Candidate row right-click -> custom in-window PopoverMenu.
	panel.Query.Set("json")
	tt.Advance(0)
	if err := tt.RightClick("Crypto Workbench · JSON Formatter & Query"); err != nil {
		t.Fatalf("RightClick candidate row failed: %v", err)
	}
	tt.Advance(0)
	if tt.SystemMenu() != nil || !tt.HasText("Copy Title") {
		t.Fatalf("expected custom PopoverMenu ('Copy Title') on candidate row right-click, system=%v texts=%v", tt.SystemMenu(), tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(0)

	// 2. Super Panel right-click -> custom in-window PopoverMenu.
	sp := NewSuperPanelController(reg, nil, nil, nil)
	sp.LoadContext(core.InspectText(`{"hello":1}`))
	spTT := ui.NewTester(sp.View, SuperPanelWidth, SuperPanelHeight)
	spTT.SetSystemMenus(true)
	defer spTT.Close()
	spTT.Advance(0)
	if err := spTT.RightClick("Crypto Workbench · JSON Formatter & Query"); err != nil {
		t.Fatalf("RightClick Super Panel row failed: %v", err)
	}
	spTT.Advance(0)
	if spTT.SystemMenu() != nil || !spTT.HasText("Run Action") {
		t.Fatalf("expected custom PopoverMenu ('Run Action') on Super Panel right-click, system=%v texts=%v", spTT.SystemMenu(), spTT.Texts())
	}
	spTT.Key(0, ui.KeyEscape)
	spTT.Advance(0)

	// 3. Settings window TextInput right-click -> custom in-window PopoverMenu.
	sc := NewSettingsController(cfgStore, reg, SettingsHooks{})
	setTT := ui.NewTester(sc.View, 960, 760)
	setTT.SetSystemMenus(true)
	defer setTT.Close()
	if err := setTT.Click("Web Search Bangs"); err != nil {
		t.Fatalf("Click Web Search Bangs: %v", err)
	}
	setTT.Advance(0)
	if err := setTT.RightClick("Bang prefix"); err != nil {
		t.Fatalf("RightClick Settings TextInput failed: %v", err)
	}
	setTT.Advance(0)
	if setTT.SystemMenu() != nil || (!setTT.HasText("Select All") && !setTT.HasText("Paste")) {
		t.Fatalf("expected custom PopoverMenu on Settings TextInput right-click, system=%v texts=%v", setTT.SystemMenu(), setTT.Texts())
	}
	setTT.Key(0, ui.KeyEscape)
	setTT.Advance(0)

	// 4. Detached Crypto Workbench code editor (`code.View`) right-click -> custom in-window PopoverMenu.
	_, _, prov, ok := reg.LookupFeature("crypto.workbench")
	if !ok {
		t.Fatal("crypto.workbench missing")
	}
	sess := prov.OpenSession(core.SessionContext{
		FeatureCode:    "crypto.workbench",
		Payload:        core.InspectText("hello custom menu"),
		SubInput:       ui.NewSignal(""),
		SubPlaceholder: ui.NewSignal(""),
	})
	defer sess.Close()
	host := NewDetachedHost(sess, nil, nil, nil, nil)
	edTT := ui.NewTester(host.View, 1240, 760)
	edTT.SetSystemMenus(true)
	defer edTT.Close()
	edTT.Advance(0)
	if err := edTT.RightClick("Pipeline Input"); err != nil {
		t.Fatalf("RightClick Crypto Workbench code.View failed: %v", err)
	}
	edTT.Advance(0)
	if edTT.SystemMenu() != nil || (!edTT.HasText("Select All") && !edTT.HasText("Copy")) {
		t.Fatalf("expected custom PopoverMenu on code.View right-click, system=%v texts=%v", edTT.SystemMenu(), edTT.Texts())
	}
	edTT.Key(0, ui.KeyEscape)
	edTT.Advance(0)
}

func TestDisplayPositionAdjustmentPresetsSliderAndCustomXY(t *testing.T) {
	cfgStore, _, reg := buildTestRegistry(t)
	i18n.Set("en-US")

	var repositionCount int
	var previewToggleCount int
	var dismissPreviewCount int
	var pauseCalls []bool
	previewSig := ui.NewSignal(false)

	sc := NewSettingsController(cfgStore, reg, SettingsHooks{
		RepositionPanel:     func() { repositionCount++ },
		PreviewMainPanel:    func() { previewToggleCount++; previewSig.Set(!previewSig.Peek()) },
		DismissPanelPreview: func() { dismissPreviewCount++; previewSig.Set(false) },
		PreviewActiveSig:    previewSig,
		PauseHotkeys:        func(p bool) { pauseCalls = append(pauseCalls, p) },
	})
	tt := ui.NewTester(sc.View, 980, 820)
	defer tt.Close()
	tt.Advance(0)

	// 1. Toggle live preview button ("Show & Preview" -> "Hide Preview").
	if err := tt.Click("Show & Preview"); err != nil {
		t.Fatalf("Click Show & Preview: %v", err)
	}
	tt.Advance(0)
	if previewToggleCount != 1 || !tt.HasText("Hide Preview") {
		t.Fatalf("expected button label to update to 'Hide Preview', texts=%v", tt.Texts())
	}

	// 2. Switch to Screen Center, Near Cursor, then Custom Coordinates (verifying HasCustomPanelPos turns true!).
	if err := tt.Click("Screen Center"); err != nil {
		t.Fatalf("Click Screen Center: %v", err)
	}
	tt.Advance(0)
	if cfgStore.Get().PanelPositionMode != store.PositionCenter {
		t.Fatalf("expected PositionCenter, got %q", cfgStore.Get().PanelPositionMode)
	}

	if err := tt.Click("Near Cursor"); err != nil {
		t.Fatalf("Click Near Cursor: %v", err)
	}
	tt.Advance(0)
	if cfgStore.Get().PanelPositionMode != store.PositionCursor {
		t.Fatalf("expected PositionCursor, got %q", cfgStore.Get().PanelPositionMode)
	}

	if err := tt.Click("Custom Coordinates"); err != nil {
		t.Fatalf("Click Custom Coordinates: %v", err)
	}
	tt.Advance(0)
	cfg := cfgStore.Get()
	if cfg.PanelPositionMode != store.PositionCustom || !cfg.HasCustomPanelPos {
		t.Fatalf("expected PositionCustom with HasCustomPanelPos=true, got mode=%q has=%v", cfg.PanelPositionMode, cfg.HasCustomPanelPos)
	}

	// 3. Enter exact custom X/Y coordinates and click "Apply X/Y".
	sc.customXInput.Set("412")
	sc.customYInput.Set("238")
	tt.Advance(0)
	beforeApply := repositionCount
	if err := tt.Click("Apply X/Y"); err != nil {
		t.Fatalf("Click Apply X/Y: %v", err)
	}
	tt.Advance(0)
	cfg = cfgStore.Get()
	if cfg.PanelCustomX != 412 || cfg.PanelCustomY != 238 || !cfg.HasCustomPanelPos {
		t.Fatalf("expected custom coords (412, 238) persisted, got (%d, %d) has=%v", cfg.PanelCustomX, cfg.PanelCustomY, cfg.HasCustomPanelPos)
	}
	if repositionCount != beforeApply+1 {
		t.Fatalf("expected Apply X/Y to invoke RepositionPanel once, got delta=%d", repositionCount-beforeApply)
	}

	// 4. Adjust vertical offset slider -> switches back to Top Center and repositions live.
	sc.posOffsetYPct.Set(48)
	tt.Advance(0)
	cfg = cfgStore.Get()
	if cfg.PanelPositionMode != store.PositionTopCenter || cfg.PanelOffsetYPct != 48 {
		t.Fatalf("expected slider update to set TopCenter@48%%, got mode=%q pct=%d", cfg.PanelPositionMode, cfg.PanelOffsetYPct)
	}

	// 5. Navigating away from General -> Global Shortcuts dismisses preview; leaving Global Shortcuts unpauses hotkeys.
	if err := tt.Click("Global Shortcuts"); err != nil {
		t.Fatalf("Click Global Shortcuts: %v", err)
	}
	tt.Advance(0)
	if dismissPreviewCount != 1 {
		t.Fatalf("expected leaving General section to invoke DismissPanelPreview, got %d", dismissPreviewCount)
	}
	if err := tt.Click("Built-in Tools"); err != nil {
		t.Fatalf("Click Built-in Tools: %v", err)
	}
	tt.Advance(0)
	if len(pauseCalls) == 0 || pauseCalls[len(pauseCalls)-1] != false {
		t.Fatalf("expected leaving Global Shortcuts section to unpause hotkeys (PauseHotkeys(false)), got %v", pauseCalls)
	}
	assertZeroUntracked(t, "DisplayPositionSettings", tt)
}

func TestZeroDirectMyGoImportsAndGoModPurity(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repoRoot: %v", err)
	}

	fset := token.NewFileSet()
	goFilesChecked := 0
	nothingImports := 0
	var directMyGoImports []string

	err = filepath.WalkDir(repoRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "dist" || name == "dist-ci" || name == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".go" {
			return nil
		}
		goFilesChecked++
		af, pErr := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if pErr != nil {
			t.Fatalf("parse imports in %s: %v", path, pErr)
		}
		rel, _ := filepath.Rel(repoRoot, path)
		for _, imp := range af.Imports {
			pkgPath, uErr := strconv.Unquote(imp.Path.Value)
			if uErr != nil {
				continue
			}
			if pkgPath == "github.com/egoist/"+"mygo" || strings.HasPrefix(pkgPath, "github.com/egoist/"+"mygo/") {
				directMyGoImports = append(directMyGoImports, rel+" -> "+pkgPath)
			}
			if pkgPath == "github.com/scriptk1d/nothing" || strings.HasPrefix(pkgPath, "github.com/scriptk1d/nothing/") {
				nothingImports++
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk repo go files: %v", err)
	}
	if goFilesChecked == 0 || nothingImports == 0 {
		t.Fatalf("expected non-zero Go files (%d) and nothing imports (%d)", goFilesChecked, nothingImports)
	}
	if len(directMyGoImports) > 0 {
		t.Fatalf("found direct github.com/egoist/mygo imports (must route exclusively through github.com/scriptk1d/nothing):\n%s",
			strings.Join(directMyGoImports, "\n"))
	}

	goModBytes, err := os.ReadFile(filepath.Join(repoRoot, "go.mod"))
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	hasDirectNothing := false
	for idx, rawLine := range strings.Split(string(goModBytes), "\n") {
		line := strings.TrimSpace(rawLine)
		if strings.HasPrefix(line, "replace ") {
			t.Fatalf("go.mod:%d contains unexpected replace directive: %s", idx+1, line)
		}
		if strings.HasPrefix(line, "tool ") && strings.Contains(line, "github.com/egoist/"+"mygo") {
			t.Fatalf("go.mod:%d contains direct mygo tool directive: %s", idx+1, line)
		}
		if strings.Contains(line, "github.com/scriptk1d/nothing ") && !strings.Contains(line, "// indirect") {
			hasDirectNothing = true
		}
		if strings.Contains(line, "github.com/egoist/"+"mygo") && !strings.Contains(line, "// indirect") {
			t.Fatalf("go.mod:%d lists github.com/egoist/mygo as a direct dependency: %s", idx+1, line)
		}
	}
	if !hasDirectNothing {
		t.Fatalf("expected github.com/scriptk1d/nothing as a direct dependency in go.mod")
	}
}

func TestPanelPreShowSummonResetCloakingAndTopOnePercentOffset(t *testing.T) {
	cfgStore, _, reg := buildTestRegistry(t)
	i18n.Set("en-US")

	// 1. Synchronous pre-Show PrepareSummon resets stale expanded height back to 56px PanelCompactHeight.
	var lastHeight int
	panel := NewPanelController(reg, PanelCallbacks{
		OnResizeHeight: func(h int) { lastHeight = h },
	})
	panel.FixedCanvas = true
	tt := ui.NewTester(panel.View, PanelWidth, PanelCanvasHeight)
	defer tt.Close()
	tt.Advance(0)

	panel.Query.Set("json")
	tt.Advance(0)
	if lastHeight <= PanelCompactHeight {
		t.Fatalf("expected expanded height > %d during active query, got %d", PanelCompactHeight, lastHeight)
	}

	panel.PrepareSummon(core.Payload{})
	if lastHeight != PanelCompactHeight || panel.VisibleHeight.Peek() != PanelCompactHeight {
		t.Fatalf("expected PrepareSummon to synchronously reset height to %d before Show(), got lastHeight=%d vis=%d",
			PanelCompactHeight, lastHeight, panel.VisibleHeight.Peek())
	}

	// 2. Pre-move GPU surface cloaking renders 100% transparent RGBA(0,0,0,0) while Cloaked=true,
	// and restores 100% solid opaque card pixels (Alpha=255) once uncloaked.
	panel.Cloaked.Set(true)
	cloakedImg := ui.Render(panel.View, PanelWidth, PanelCanvasHeight, 1.0)
	for y := 0; y < PanelCanvasHeight; y += 8 {
		for x := 0; x < PanelWidth; x += 16 {
			if c := cloakedImg.RGBAAt(x, y); c.A != 0 {
				t.Fatalf("expected 100%% transparent pixel while panel Cloaked=true at (%d,%d), got alpha=%d", x, y, c.A)
			}
		}
	}

	panel.Cloaked.Set(false)
	uncloakedImg := ui.Render(panel.View, PanelWidth, PanelCanvasHeight, 1.0)
	if c := uncloakedImg.RGBAAt(PanelWidth/2, PanelCompactHeight/2); c.A != 255 {
		t.Fatalf("expected solid opaque Omni-Bar pixel (A=255) after uncloaking, got RGBA=%+v", c)
	}
	if c := uncloakedImg.RGBAAt(PanelWidth/2, PanelCompactHeight+80); c.A != 0 {
		t.Fatalf("expected fixed-canvas region below collapsed Omni-Bar to stay transparent (A=0), got RGBA=%+v", c)
	}

	// 3. Super Panel cloaking renders 100% transparent while Cloaked=true and solid opaque once uncloaked.
	sp := NewSuperPanelController(reg, nil, nil, nil)
	sp.FixedCanvas = true
	sp.LoadContext(core.InspectText(`{"top":1}`))
	sp.Cloaked.Set(true)
	spCloaked := ui.Render(sp.View, SuperPanelWidth, SuperPanelHeight, 1.0)
	if c := spCloaked.RGBAAt(SuperPanelWidth/2, SuperPanelHeight/2); c.A != 0 {
		t.Fatalf("expected Super Panel to render 100%% transparent while Cloaked=true, got RGBA=%+v", c)
	}
	sp.Cloaked.Set(false)
	spUncloaked := ui.Render(sp.View, SuperPanelWidth, SuperPanelHeight, 1.0)
	if c := spUncloaked.RGBAAt(SuperPanelWidth/2, 20); c.A != 255 {
		t.Fatalf("expected Super Panel header to render solid opaque (A=255) once uncloaked, got RGBA=%+v", c)
	}

	// 4. Settings vertical offset slider & ConfigStore accept 1% top anchor without clamping up to 5%.
	sc := NewSettingsController(cfgStore, reg, SettingsHooks{})
	setTT := ui.NewTester(sc.View, 980, 820)
	defer setTT.Close()
	setTT.Advance(0)

	sc.posOffsetYPct.Set(1)
	setTT.Advance(0)
	cfg := cfgStore.Get()
	if cfg.PanelPositionMode != store.PositionTopCenter || cfg.PanelOffsetYPct != 1 {
		t.Fatalf("expected 1%% top offset persisted cleanly, got mode=%q pct=%d", cfg.PanelPositionMode, cfg.PanelOffsetYPct)
	}
}

func TestGripOnlyDragIsolationAndSettingsPositionModeSwitching(t *testing.T) {
	cfgStore, _, reg := buildTestRegistry(t)
	i18n.Set("zh-CN")

	var gripStarts int
	panel := NewPanelController(reg, PanelCallbacks{
		OnGripDragStart: func() { gripStarts++ },
	})
	pt := ui.NewTester(panel.View, PanelWidth, PanelCompactHeight)
	defer pt.Close()

	panel.PrepareSummon(core.Payload{})
	pt.Advance(0)

	// Clicking inside the search input must NOT arm window grip dragging.
	if err := pt.Click("Search apps and tools"); err != nil {
		t.Fatalf("Click search input failed: %v", err)
	}
	pt.Advance(0)
	if gripStarts != 0 {
		t.Fatalf("expected clicking search input not to arm grip drag, got %d", gripStarts)
	}

	// Left-pressing the leading 28x28 lightning bolt grip (around X=24, Y=28) MUST arm grip dragging.
	pt.ClickAt(ui.Point{X: 24, Y: 28})
	pt.Advance(0)
	if gripStarts != 1 {
		t.Fatalf("expected left press on bolt grip to arm grip drag once, got %d", gripStarts)
	}

	// Settings position modes: SyncPanelCoords must never fire RepositionPanel feedback loops,
	// and clicking every position mode chip afterwards must always update ConfigStore and fire RepositionPanel.
	var reposCalls int
	sc := NewSettingsController(cfgStore, reg, SettingsHooks{
		RepositionPanel: func() { reposCalls++ },
	})
	st := ui.NewTester(sc.View, 960, 740)
	defer st.Close()
	st.Advance(0)

	sc.SyncPanelCoords(store.PositionCustom, 412, 256)
	st.Advance(0)
	if reposCalls != 0 {
		t.Fatalf("SyncPanelCoords triggered %d unexpected RepositionPanel feedback calls", reposCalls)
	}

	for i, step := range []struct {
		chip string
		want string
	}{
		{"居中偏上", store.PositionTopCenter},
		{"屏幕正中", store.PositionCenter},
		{"跟随鼠标位置", store.PositionCursor},
		{"自定义坐标 / 拖拽记忆", store.PositionCustom},
		{"居中偏上", store.PositionTopCenter},
	} {
		if err := st.Click(step.chip); err != nil {
			t.Fatalf("step %d Click(%q) failed: %v", i, step.chip, err)
		}
		st.Advance(0)
		if got := cfgStore.Get().PanelPositionMode; got != step.want {
			t.Fatalf("step %d (%s): PanelPositionMode = %q, want %q", i, step.chip, got, step.want)
		}
		if reposCalls != i+1 {
			t.Fatalf("step %d (%s): reposCalls = %d, want %d", i, step.chip, reposCalls, i+1)
		}
	}
}
