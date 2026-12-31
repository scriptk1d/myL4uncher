package ui

import (
	"image/png"
	"os"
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
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	kp "github.com/scriptk1d/myL4uncher/pkg/keepass"
	"github.com/scriptk1d/myL4uncher/pkg/updater"
	"github.com/scriptk1d/nothing/ui"
)

func saveAuditPNG(t *testing.T, dir, name string, tt *ui.Tester) {
	t.Helper()
	tt.Advance(0)
	img := tt.Image()
	if img == nil {
		t.Fatalf("nil image for %s", name)
	}
	outPath := filepath.Join(dir, name)
	f, err := os.Create(outPath)
	if err != nil {
		t.Fatalf("create %s: %v", outPath, err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode %s: %v", outPath, err)
	}
	t.Logf("captured %s (%dx%d)", name, img.Bounds().Dx(), img.Bounds().Dy())
}

func TestAuditCaptureAllScreens(t *testing.T) {
	outDir := os.Getenv("MYL4UNCHER_AUDIT_DIR")
	if outDir == "" {
		t.Skip("set MYL4UNCHER_AUDIT_DIR to capture UI audit screenshots")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}

	lang := os.Getenv("MYL4UNCHER_AUDIT_LANG")
	if lang == "" {
		lang = "zh-CN"
	}
	i18n.Set(lang)

	tmp := t.TempDir()
	cfgStore := store.NewConfigStore(filepath.Join(tmp, "config.json"))
	_ = cfgStore.Update(func(c *store.Config) {
		c.Language = lang
		c.ThemeMode = "dark"
		c.ThemeScheme = "default"
	})

	frecency := search.NewFrecencyTracker(filepath.Join(tmp, "frecency.json"))
	clipStore := store.NewClipboardStore(filepath.Join(tmp, "clipboard"), 100)
	clipStore.AddText(`{"service":"myL4uncher","version":"0.4.4","status":"ready"}`)
	clipStore.AddText("https://github.com/scriptk1d/myL4uncher/releases")
	clipStore.AddText("#38BDF8")
	clipStore.AddText("1767081600")
	clipStore.AddText("Meeting notes: finalize UI polish and user manual before Friday 18:00.")

	noteStore := store.NewNotesStore(filepath.Join(tmp, "notes"))
	_, _ = noteStore.CreateNote("", "Release Checklist", "# v0.4.5 Release Plan\n\n- [x] Standardize release artifact names\n- [x] Polish every UI view\n- [ ] Publish bilingual user manual\n\n> Tip: Press `Ctrl+D` to float this scratchpad above other windows.")
	_, _ = noteStore.CreateNote("", "Daily Standup", "## Today\n- Review launcher search bar spacing\n- Verify KeePass vault list alignment\n- Capture fresh documentation screenshots")

	reg := core.NewRegistry(cfgStore, frecency)
	reg.Register(calc.NewProvider())
	reg.Register(clipboard.NewProvider(clipStore))
	reg.Register(codec.NewProvider())
	reg.Register(navigator.NewProvider(cfgStore))
	reg.Register(colornotes.NewProvider(noteStore, cfgStore))
	reg.Register(keepass.NewProvider(cfgStore))
	reg.Register(fileshare.NewProvider())
	reg.Register(nettopo.NewProvider())

	// 1. Main Search Bar (instant calculation + candidate list)
	{
		panel := NewPanelController(reg, PanelCallbacks{})
		panel.PrepareSummon(core.Payload{})
		panel.Query.Set("20% of 450")
		tt := ui.NewTester(panel.View, PanelWidth, 260)
		tt.Advance(0)
		saveAuditPNG(t, outDir, "main-search-calc.png", tt)
		tt.Close()
	}
	{
		panel := NewPanelController(reg, PanelCallbacks{})
		panel.PrepareSummon(core.Payload{})
		panel.Query.Set("c")
		tt := ui.NewTester(panel.View, PanelWidth, PanelMaxListHeight)
		tt.Advance(0)
		saveAuditPNG(t, outDir, "main-search.png", tt)
		tt.Close()
	}

	// 2. Super Panel (with JSON payload)
	{
		sp := NewSuperPanelController(
			reg,
			func() {},
			func() core.HostContext { return core.HostContext{} },
			func(string, core.Payload) {},
		)
		sp.LoadContext(core.InspectText(`{"service":"myL4uncher","version":"0.4.4","status":"ready"}`))
		tt := ui.NewTester(sp.View, SuperPanelWidth, SuperPanelHeight)
		tt.Advance(0)
		saveAuditPNG(t, outDir, "super-panel.png", tt)
		tt.Close()
	}

	// Helper to render inline session inside PanelController
	captureInline := func(fileName, code string, payload core.Payload, h float32) {
		panel := NewPanelController(reg, PanelCallbacks{})
		panel.PrepareSummon(payload)
		if !panel.MountFeature(code, payload) {
			t.Fatalf("MountFeature(%s) returned false", code)
		}
		if h <= 0 {
			h = 540
		}
		tt := ui.NewTester(panel.View, PanelWidth, h)
		tt.Advance(0)
		time.Sleep(40 * time.Millisecond)
		tt.Advance(0)
		saveAuditPNG(t, outDir, fileName, tt)
		tt.Close()
	}

	// 3-9. Inline tool sessions
	captureInline("calc-pad.png", "calc.pad", core.InspectText("(1920*1080)/1e6"), 520)
	captureInline("clipboard-history.png", "clipboard.history", core.Payload{}, 540)
	captureInline("color-converter.png", "color.convert", core.InspectText("#38BDF8"), 572)
	captureInline("quick-notes.png", "notes.scratchpad", core.Payload{}, 560)
	captureInline("file-navigator.png", "navigator.files", core.Payload{}, 520)
	captureInline("json-studio.png", "crypto.json", core.InspectText(`{"app":"myL4uncher","shortcuts":{"summon":"Alt+Space","super":"Alt+Shift+C"},"themes":["dark","light"]}`), 540)
	captureInline("text-diff.png", "crypto.diff", core.Payload{}, 540)

	// Helper to render detached / ModeWindow workbenches inside DetachedHost
	captureDetached := func(fileName, code string, payload core.Payload, defaultW, defaultH float32) {
		subSig := ui.NewSignal("")
		subPh := ui.NewSignal("")
		_, _, prov, ok := reg.LookupFeature(code)
		if !ok {
			t.Fatalf("LookupFeature(%s) not found", code)
		}
		sess := prov.OpenSession(core.SessionContext{
			FeatureCode:    code,
			Payload:        payload,
			SubInput:       subSig,
			SubPlaceholder: subPh,
		})
		if sess == nil {
			t.Fatalf("Open(%s) returned nil", code)
		}
		defer sess.Close()
		w := defaultW
		if sized, ok := sess.(core.SizedToolSession); ok && sized.PreferredWidth() > 0 {
			w = float32(sized.PreferredWidth())
		}
		h := defaultH
		if ph := float32(sess.PreferredHeight() + 70); ph > h {
			h = ph
		}
		host := NewDetachedHost(sess, subSig, subPh, nil, nil)
		tt := ui.NewTester(host.View, w, h)
		tt.Advance(0)
		time.Sleep(150 * time.Millisecond)
		tt.Advance(0)
		saveAuditPNG(t, outDir, fileName, tt)
		tt.Close()
	}

	// 10-13. Standalone workbenches
	captureDetached("crypto-workbench.png", "crypto.workbench", core.InspectText("SGVsbG8gbXlMNHVuY2hlciE="), 1080, 680)
	captureDetached("keepass-vault.png", "keepass.vault", core.Payload{}, 1040, 660)
	captureDetached("lan-fileshare.png", "fileshare.http", core.Payload{}, 960, 620)
	captureDetached("network-topology.png", "nettopo.local", core.Payload{}, 1100, 680)

	// 14-19. Settings window (all 6 tabs)
	sc := NewSettingsController(cfgStore, reg, SettingsHooks{
		CurrentVersion:    "0.5.0",
		PreviewMainPanel:  func() {},
		ClearClipHistory:  func() { clipStore.ClearUnpinned() },
		ResetFrecency:     func() error { return nil },
		ActiveMainHotkey:  func() string { return "Alt+Space" },
		ActiveSuperHotkey: func() string { return "Alt+Shift+C" },
		AppCount:          func() int { return 128 },
	})
	setTT := ui.NewTester(sc.View, 960, 740)
	defer setTT.Close()

	tabs := []struct {
		sec  string
		file string
	}{
		{"general", "settings-general.png"},
		{"shortcuts", "settings-shortcuts.png"},
		{"tools", "settings-tools.png"},
		{"bangs", "settings-bangs.png"},
		{"oss", "settings-oss.png"},
		{"data", "settings-about.png"},
	}
	for _, tab := range tabs {
		sc.OpenSection(tab.sec)
		setTT.Advance(0)
		saveAuditPNG(t, outDir, tab.file, setTT)
	}
}

func TestAuditCaptureHCIOverlaysAndThemes(t *testing.T) {
	outDir := os.Getenv("MYL4UNCHER_HCI_AUDIT_DIR")
	if outDir == "" {
		t.Skip("set MYL4UNCHER_HCI_AUDIT_DIR to capture HCI overlay & light-theme audit screenshots")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}

	tmp, cfgStore, clipStore, _, reg := buildFullTestEnv(t)
	i18n.Set("zh-CN")
	_ = cfgStore.Update(func(c *store.Config) { c.Language = "zh-CN" })
	defer func() {
		uikit.ThemeModeSignal.Set("dark")
		uikit.ThemeSchemeSignal.Set("Catppuccin Mocha")
		i18n.Set("en-US")
	}()

	// 1. Danger dialog.Confirm modal over Settings Index & About
	{
		e1, _ := clipStore.AddText("pinned-deploy-key")
		clipStore.TogglePin(e1.ID)
		clipStore.AddText("temp-snippet-1")
		clipStore.AddText("temp-snippet-2")

		sc := NewSettingsController(cfgStore, reg, SettingsHooks{
			CurrentVersion:   "0.5.0",
			ClearClipHistory: func() { clipStore.ClearUnpinned() },
			ResetFrecency:    func() error { return nil },
			AppCount:         func() int { return 142 },
		})
		tt := ui.NewTester(sc.View, 980, 740)
		sc.OpenSection("data")
		tt.Advance(0)
		_ = tt.Click("清空剪贴板历史")
		tt.Advance(0)
		saveAuditPNG(t, outDir, "hci-confirm-danger.png", tt)
		tt.Close()
	}

	// 2. Modal dialog.CredentialPrompt privilege escalation over Settings Software Updates
	{
		sc := NewSettingsController(cfgStore, reg, SettingsHooks{
			CurrentVersion: "0.5.0",
			AppCount:       func() int { return 142 },
		})
		tt := ui.NewTester(sc.View, 980, 740)
		sc.OpenSection("data")
		sc.updDownloaded.Set(&updater.DownloadedUpdate{LocalPath: filepath.Join(tmp, "myl4uncher.rpm")})
		sc.updTargetSummary.Set("myl4uncher-v0.5.0-linux-amd64.rpm  ·  RPM 软件包")
		sc.updSudoOpen.Set(true)
		tt.Advance(0)
		saveAuditPNG(t, outDir, "hci-credential-prompt.png", tt)
		tt.Close()
	}

	// 3. Clipboard FilterSummaryBar (hidden pinned count) + sticky Undo & Error toast stack
	{
		panel := NewPanelController(reg, PanelCallbacks{})
		panel.PrepareSummon(core.Payload{})
		panel.MountFeature("clipboard.history", core.Payload{})
		var rootCtx *ui.Context
		tt := ui.NewTester(func() {
			rootCtx = ui.Current()
			panel.View()
		}, PanelWidth, 540)
		tt.Advance(0)
		panel.SubInput.Set("temp")
		uikit.NotifyUndo(rootCtx, "已删除剪贴板记录：API 调试令牌", "撤销", func() {})
		tt.Advance(0)
		saveAuditPNG(t, outDir, "hci-sticky-undo-toast.png", tt)
		tt.Close()
	}

	// 4. KeePass unlocked vault with Unsaved * window badge, Unsaved Edits * strip, and Close guard modal
	{
		vaultPath := filepath.Join(tmp, "audit_vault.kdbx")
		db := kp.NewDatabase("Team Secrets")
		ent := kp.NewEntry("Production PostgreSQL")
		ent.SetField("UserName", "db_admin", false)
		ent.SetField("Password", "Pr0d!PgSql#2026", true)
		ent.SetField("URL", "https://db.internal.example.com", false)
		db.Root.Entries = append(db.Root.Entries, ent)
		creds := kp.NewPasswordCredentials("Audit#Pass1")
		_ = kp.SaveFile(vaultPath, db, creds, kp.DefaultSaveOptions())

		host, _, _, kpTT := mountDetachedFeatureForTest(t, reg, "keepass.vault", core.Payload{Files: []string{vaultPath}}, 1200, 720)
		host.CloseWindow = func() {}
		_ = kpTT.Click("主密码")
		kpTT.Type("Audit#Pass1")
		_ = kpTT.Click("解锁密码库")
		waitForTesterText(t, kpTT, "Production PostgreSQL", 5*time.Second)
		_ = kpTT.Click("Entry Title")
		kpTT.Type(" (Primary)")
		kpTT.Advance(0)
		saveAuditPNG(t, outDir, "hci-keepass-dirty-banner.png", kpTT)
		host.RequestClose()
		kpTT.Advance(0)
		saveAuditPNG(t, outDir, "hci-keepass-close-guard.png", kpTT)
	}

	// 5. Light Theme (Catppuccin Latte) visual contrast & alignment audit
	uikit.ThemeModeSignal.Set("scheme")
	uikit.ThemeSchemeSignal.Set("Catppuccin Latte")
	{
		sc := NewSettingsController(cfgStore, reg, SettingsHooks{
			CurrentVersion:    "0.5.0",
			PreviewMainPanel:  func() {},
			ActiveMainHotkey:  func() string { return "Alt+Space" },
			ActiveSuperHotkey: func() string { return "Alt+Shift+C" },
		})
		sc.themeMode.Set("scheme")
		sc.themeScheme.Set("Catppuccin Latte")
		tt := ui.NewTester(sc.View, 980, 760)
		tt.Advance(0)
		saveAuditPNG(t, outDir, "hci-light-settings.png", tt)
		tt.Close()
	}
	{
		_, _, _, cwTT := mountDetachedFeatureForTest(t, reg, "crypto.workbench", core.InspectText("Zero-radius light theme contrast check"), 1240, 720)
		_ = cwTT.Click("Add To Base64")
		_ = cwTT.Click("Add To Hex")
		cwTT.Advance(0)
		time.Sleep(80 * time.Millisecond)
		cwTT.Advance(0)
		saveAuditPNG(t, outDir, "hci-light-cryptolab.png", cwTT)
	}
}
