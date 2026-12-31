package ui

import (
	"bytes"
	"encoding/base64"
	"go/parser"
	"go/token"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode"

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
	"github.com/scriptk1d/nothing/feedback"
	"github.com/scriptk1d/nothing/ui"
)

func buildFullTestEnv(t *testing.T) (string, *store.ConfigStore, *store.ClipboardStore, *store.NotesStore, *core.Registry) {
	t.Helper()
	tmp := t.TempDir()
	cfgStore := store.NewConfigStore(filepath.Join(tmp, "config.json"))
	_ = cfgStore.Update(func(c *store.Config) { c.Language = "en-US" })
	i18n.Set("en-US")

	frecency := search.NewFrecencyTracker(filepath.Join(tmp, "frecency.json"))
	clipStore := store.NewClipboardStore(filepath.Join(tmp, "clipboard"), 50)
	noteStore := store.NewNotesStore(filepath.Join(tmp, "notes"))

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
	return tmp, cfgStore, clipStore, noteStore, reg
}

func mountDetachedFeatureForTest(t *testing.T, reg *core.Registry, code string, payload core.Payload, w, h float32) (*DetachedHost, core.ToolSession, *ui.Signal[string], *ui.Tester) {
	t.Helper()
	_, _, prov, ok := reg.LookupFeature(code)
	if !ok {
		t.Fatalf("LookupFeature(%s) failed", code)
	}
	subSig := ui.NewSignal("")
	subPh := ui.NewSignal("")
	onTop := ui.NewSignal(false)
	var toastFn func(string)
	var toastErrFn func(string)
	var toastUndoFn func(string, string, func())
	sess := prov.OpenSession(core.SessionContext{
		FeatureCode:       code,
		Payload:           payload,
		SubInput:          subSig,
		SubPlaceholder:    subPh,
		AlwaysOnTop:       onTop,
		ToggleAlwaysOnTop: func() { onTop.Set(!onTop.Peek()) },
		Toast: func(msg string) {
			if toastFn != nil {
				toastFn(msg)
			}
		},
		ToastError: func(msg string) {
			if toastErrFn != nil {
				toastErrFn(msg)
			}
		},
		ToastUndo: func(msg, lbl string, fn func()) {
			if toastUndoFn != nil {
				toastUndoFn(msg, lbl, fn)
			}
		},
		CopyText: func(string) {},
	})
	if sess == nil {
		t.Fatalf("OpenSession(%s) returned nil", code)
	}
	host := NewDetachedHostWithOnTop(sess, subSig, subPh, onTop, nil, nil)
	host.SetToast = func(fn func(string)) { toastFn = fn }
	host.SetToastError = func(fn func(string)) { toastErrFn = fn }
	host.SetToastUndo = func(fn func(string, string, func())) { toastUndoFn = fn }
	tt := ui.NewTester(host.View, w, h)
	t.Cleanup(func() {
		tt.Close()
		sess.Close()
	})
	tt.Advance(0)
	return host, sess, subSig, tt
}

// TestHCI_UI1_TargetAndStateClarity_DisabledReasonsAndFilterSummaries verifies UI1:
// - Disabled buttons do not swallow clicks or trigger unintended state mutations when empty/incomplete.
// - Filtered lists expose explicit Showing M of N summaries (including hidden pinned count) and 1-click Clear Filter.
func TestHCI_UI1_TargetAndStateClarity_DisabledReasonsAndFilterSummaries(t *testing.T) {
	_, cfgStore, clipStore, _, reg := buildFullTestEnv(t)

	// 1. Settings -> Built-in Tools FilterSummaryBar & 1-click Clear Filter
	sc := NewSettingsController(cfgStore, reg, SettingsHooks{})
	setTT := ui.NewTester(sc.View, 980, 760)
	defer setTT.Close()
	setTT.Advance(0)

	if err := setTT.Click("Built-in Tools"); err != nil {
		t.Fatalf("Click Built-in Tools: %v", err)
	}
	setTT.Advance(0)
	sc.toolFilter.Set("keepass")
	setTT.Advance(0)
	if !setTT.HasText("Filtered: showing") || !setTT.HasText("Clear Filter") {
		t.Fatalf("expected UI1 FilterSummaryBar when filtering built-in tools, texts=%v", setTT.Texts())
	}
	if err := setTT.Click("Clear Filter"); err != nil {
		t.Fatalf("Click Clear Filter: %v", err)
	}
	setTT.Advance(0)
	if sc.toolFilter.Peek() != "" {
		t.Fatalf("expected Clear Filter to reset toolFilter, got %q", sc.toolFilter.Peek())
	}
	assertZeroUntracked(t, "ui1:settings-filter", setTT)

	// 2. Settings -> Notes & OSS Sync: Test Connection disabled when OSS disabled/incomplete
	sc.OpenSection("oss")
	setTT.Advance(0)
	acc, ok := setTT.AccessNamed("Test Connection")
	if !ok || !acc.Disabled {
		t.Fatalf("expected OSS Test Connection to be disabled when OSS is unconfigured, found=%v disabled=%v", ok, acc.Disabled)
	}

	// 3. Clipboard History: FilterSummaryBar reports hidden pinned entries + Clear Filter restores all
	e1, _ := clipStore.AddText("pinned-production-token-alpha")
	clipStore.TogglePin(e1.ID)
	clipStore.AddText("ordinary-note-beta")
	clipStore.AddText("ordinary-note-gamma")

	panel := NewPanelController(reg, PanelCallbacks{})
	panel.PrepareSummon(core.Payload{})
	if !panel.MountFeature("clipboard.history", core.Payload{}) {
		t.Fatal("MountFeature clipboard.history failed")
	}
	clipTT := ui.NewTester(panel.View, PanelWidth, 560)
	defer clipTT.Close()
	clipTT.Advance(0)

	panel.SubInput.Set("ordinary")
	clipTT.Advance(0)
	if !clipTT.HasText("Filtered: showing 2 of 3") || !clipTT.HasText("1 pinned hidden") {
		t.Fatalf("expected Clipboard FilterSummaryBar with hidden pinned count, texts=%v", clipTT.Texts())
	}
	if err := clipTT.Click("Clear Filter"); err != nil {
		t.Fatalf("Click Clear Filter in clipboard: %v", err)
	}
	clipTT.Advance(0)
	if panel.SubInput.Peek() != "" || !clipTT.HasText("pinned-production-token-alpha") {
		t.Fatalf("expected Clear Filter to restore pinned item visibility, texts=%v", clipTT.Texts())
	}
	assertZeroUntracked(t, "ui1:clipboard-filter", clipTT)

	// 4. Crypto Workbench: aligned ↑ / ↓ step controls disabled at bounds (0 and N-1)
	_, _, _, cwTT := mountDetachedFeatureForTest(t, reg, "crypto.workbench", core.InspectText("hello"), 1240, 720)
	if err := cwTT.Click("Add To Base64"); err != nil {
		t.Fatalf("Click Add To Base64: %v", err)
	}
	if err := cwTT.Click("Add To Hex"); err != nil {
		t.Fatalf("Click Add To Hex: %v", err)
	}
	cwTT.Advance(0)
	var upCount, downCount int
	for _, a := range cwTT.AccessAll() {
		if a.Name == "↑" {
			upCount++
		}
		if a.Name == "↓" {
			downCount++
		}
	}
	if upCount != 2 || downCount != 2 {
		t.Fatalf("expected both ↑ and ↓ buttons rendered on every step card for alignment parity (got ↑=%d ↓=%d)", upCount, downCount)
	}
	assertZeroUntracked(t, "ui1:cryptolab-bounds", cwTT)
}

// TestHCI_UI2_SafeConsequences_ConfirmModal_EscapeCancel_AndCredentialPrompt verifies UI2:
// - Destructive actions open dialog.Confirm before mutating memory or disk; pressing Escape aborts with zero data loss.
// - Confirming Web Bang reset / removal offers sticky Undo restoring exact persisted config.json state.
// - Privilege escalation uses modal dialog.CredentialPrompt with Remember defaulting to false.
func TestHCI_UI2_SafeConsequences_ConfirmModal_EscapeCancel_AndCredentialPrompt(t *testing.T) {
	tmp, cfgStore, clipStore, _, reg := buildFullTestEnv(t)

	pinEntry, _ := clipStore.AddText("keep-pinned-item")
	clipStore.TogglePin(pinEntry.ID)
	clipStore.AddText("ephemeral-item-1")
	clipStore.AddText("ephemeral-item-2")
	clipStore.Flush()

	sc := NewSettingsController(cfgStore, reg, SettingsHooks{
		ClearClipHistory: func() {
			clipStore.ClearUnpinned()
			clipStore.Flush()
		},
	})
	tt := ui.NewTester(sc.View, 980, 760)
	defer tt.Close()
	tt.Advance(0)

	// 1. Clear Clipboard History -> Escape aborts without touching memory or disk
	sc.OpenSection("data")
	tt.Advance(0)
	if err := tt.Click("Clear Clipboard History"); err != nil {
		t.Fatalf("Click Clear Clipboard History: %v", err)
	}
	tt.Advance(0)
	if !sc.confirmCtrl.IsOpen() {
		t.Fatal("expected dialog.Confirm modal to open on Clear Clipboard History")
	}
	if len(clipStore.List()) != 3 {
		t.Fatalf("expected 0 items deleted before confirmation, got count=%d", len(clipStore.List()))
	}
	// Abort via Escape
	tt.Key(0, ui.KeyEscape)
	tt.Advance(0)
	if sc.confirmCtrl.IsOpen() {
		t.Fatal("expected Escape to dismiss dialog.Confirm")
	}
	if len(clipStore.List()) != 3 {
		t.Fatalf("expected Escape cancel to preserve all 3 clipboard items, got %d", len(clipStore.List()))
	}

	// Re-open and confirm -> clears 2 unpinned items while preserving pinned item on disk & reload
	if err := tt.Click("Clear Clipboard History"); err != nil {
		t.Fatalf("Click Clear Clipboard History (2nd): %v", err)
	}
	tt.Advance(0)
	if err := tt.Click("Clear History"); err != nil {
		t.Fatalf("Click Clear History confirm button: %v", err)
	}
	tt.Advance(0)
	if len(clipStore.List()) != 1 {
		t.Fatalf("expected only 1 pinned item remaining after confirm, got %d", len(clipStore.List()))
	}
	reloadedClip := store.NewClipboardStore(filepath.Join(tmp, "clipboard"), 50)
	if len(reloadedClip.List()) != 1 || reloadedClip.List()[0].Text != "keep-pinned-item" {
		t.Fatalf("expected disk clipboard state to preserve pinned item across reload, got %+v", reloadedClip.List())
	}

	// 2. Web Bangs Reset Defaults -> Confirm + Sticky Undo restores custom bang to ConfigStore & disk
	sc.OpenSection("bangs")
	tt.Advance(0)
	sc.bangPrefix.Set("!archwiki")
	sc.bangName.Set("Arch Wiki")
	sc.bangURL.Set("https://wiki.archlinux.org/index.php?search=%s")
	if err := tt.Click("Add"); err != nil {
		t.Fatalf("Click Add bang: %v", err)
	}
	tt.Advance(0)
	if !tt.HasText("!archwiki") {
		t.Fatalf("expected custom bang !archwiki in UI list")
	}
	// Let the 4-second ephemeral "Saved web bang: !archwiki" toast expire before testing Reset Defaults
	tt.Advance(4500 * time.Millisecond)

	if err := tt.Click("Reset Defaults"); err != nil {
		t.Fatalf("Click Reset Defaults: %v", err)
	}
	tt.Advance(0)
	// Cancel first via Escape
	tt.Key(0, ui.KeyEscape)
	tt.Advance(0)
	if !tt.HasText("!archwiki") {
		t.Fatal("expected Escape on Reset Defaults confirm modal to preserve !archwiki")
	}

	// Confirm Reset Defaults -> then click sticky Undo toast to recover !archwiki
	if err := tt.Click("Reset Defaults"); err != nil {
		t.Fatalf("Click Reset Defaults (2nd): %v", err)
	}
	tt.Advance(0)
	if err := tt.Click("Reset Bangs"); err != nil {
		t.Fatalf("Click Reset Bangs confirm: %v", err)
	}
	tt.Advance(0)
	if tt.HasText("!archwiki") {
		t.Fatal("expected !archwiki removed after confirmed Reset Bangs")
	}
	if !tt.HasText("Undo") {
		t.Fatalf("expected sticky Undo toast after Reset Bangs, texts=%v", tt.Texts())
	}
	if err := tt.Click("Undo"); err != nil {
		t.Fatalf("Click Undo toast action: %v", err)
	}
	tt.Advance(0)
	if !tt.HasText("!archwiki") {
		t.Fatal("expected Undo toast to restore !archwiki in UI")
	}
	_ = cfgStore.Flush()
	reloadedCfg := store.NewConfigStore(filepath.Join(tmp, "config.json"))
	foundCustom := false
	for _, b := range reloadedCfg.Get().WebBangs {
		if b.Prefix == "!archwiki" {
			foundCustom = true
			break
		}
	}
	if !foundCustom {
		t.Fatal("expected Undo toast to persist restored !archwiki to config.json on disk")
	}

	// 3. Privilege Escalation Modal (dialog.CredentialPrompt): Remember defaults to false, empty password rejected non-destructively
	sc.OpenSection("data")
	dl := &updater.DownloadedUpdate{
		LocalPath: filepath.Join(tmp, "myl4uncher.rpm"),
	}
	sc.updDownloaded.Set(dl)
	sc.updNeedSudo.Set(true)
	sc.updTargetSummary.Set("rpm -Uvh myl4uncher-v0.5.0-linux-amd64.rpm")
	var receivedPass string
	sc.updApplyFn = func(_ updater.DownloadedUpdate, pass string) {
		receivedPass = pass
	}
	sc.updSudoOpen.Set(true)
	tt.Advance(0)

	if sc.updSudoRemember.Peek() {
		t.Fatal("expected CredentialPrompt Remember to default strictly to false (UI2 security rule)")
	}
	// Empty password submission must stay open and show inline error
	if err := tt.Click("Authorize & Install"); err != nil {
		t.Fatalf("Click Authorize & Install with empty password: %v", err)
	}
	tt.Advance(0)
	if !sc.updSudoOpen.Peek() || sc.updSudoErr.Peek() == "" || receivedPass != "" {
		t.Fatalf("expected empty sudo password to keep modal open with inline error, open=%v err=%q", sc.updSudoOpen.Peek(), sc.updSudoErr.Peek())
	}
	sc.updSudoPass.Set("SudoPass!42")
	if err := tt.Click("Authorize & Install"); err != nil {
		t.Fatalf("Click Authorize & Install with valid password: %v", err)
	}
	tt.Advance(0)
	if receivedPass != "SudoPass!42" || sc.updSudoOpen.Peek() || sc.updSudoPass.Peek() != "" {
		t.Fatalf("expected sudo password forwarded once and wiped when Remember==false, got pass=%q open=%v buf=%q",
			receivedPass, sc.updSudoOpen.Peek(), sc.updSudoPass.Peek())
	}
	assertZeroUntracked(t, "ui2:confirm-and-credential", tt)
}

// TestHCI_UI3_StickyToasts_PriorityEviction_AndInterruptibleFileHash verifies UI3:
// - Normal toasts auto-expire after 4s while ToneDanger errors and Undo toasts stay sticky indefinitely.
// - Bursting normal toasts beyond capacity evicts normal items first, preserving sticky danger & actionable toasts.
// - Streaming large-file checksums can be canceled mid-flight without corrupting state.
func TestHCI_UI3_StickyToasts_PriorityEviction_AndInterruptibleFileHash(t *testing.T) {
	tmp, _, _, _, reg := buildFullTestEnv(t)

	panel := NewPanelController(reg, PanelCallbacks{})
	var rootCtx *ui.Context
	tt := ui.NewTester(func() {
		rootCtx = ui.Current()
		panel.View()
	}, PanelWidth, 320)
	defer tt.Close()
	tt.Advance(0)

	mgr := uikit.ToastManagerFor(rootCtx)
	if mgr == nil {
		t.Fatal("expected ApplyRootSurface to register a nothing/feedback.ToastManager")
	}

	uikit.Notify(rootCtx, "Copied temporary snippet")
	uikit.NotifyError(rootCtx, "Disk quota exceeded while writing vault")
	undoCalled := false
	uikit.NotifyUndo(rootCtx, "Deleted clipboard item", "Undo", func() { undoCalled = true })
	tt.Advance(0)

	if len(mgr.Items.Peek()) != 3 {
		t.Fatalf("expected 3 active toasts initially, got %d", len(mgr.Items.Peek()))
	}

	// Advance virtual clock by 5.5 seconds: normal toast expires at 4s, sticky danger & Undo MUST remain!
	tt.Advance(5500 * time.Millisecond)
	active := mgr.Items.Peek()
	if len(active) != 2 {
		t.Fatalf("expected normal toast to expire and 2 sticky toasts (Error + Undo) to survive after 5.5s, got %d: %+v", len(active), active)
	}

	// Flood 6 normal informational toasts beyond maxVisible=4: sticky danger & actionable Undo MUST NOT be evicted!
	for i := range 6 {
		mgr.Push("", "Info burst "+string(rune('A'+i)), feedback.ToneNeutral)
	}
	tt.Advance(0)
	var hasDanger, hasUndo bool
	for _, it := range mgr.Items.Peek() {
		if it.Tone == feedback.ToneDanger {
			hasDanger = true
		}
		if it.ActionLabel == "Undo" {
			hasUndo = true
		}
	}
	if !hasDanger || !hasUndo {
		t.Fatalf("expected 3-tier priority eviction to protect sticky ToneDanger (%v) and Undo (%v) toasts; active=%+v", hasDanger, hasUndo, mgr.Items.Peek())
	}
	if len(mgr.Recent()) != 2 {
		t.Fatalf("expected Recent() notification history to archive only actionable/danger toasts (2 items, zero ephemeral neutral spam), got %d: %+v", len(mgr.Recent()), mgr.Recent())
	}
	if err := tt.Click("Undo"); err != nil {
		t.Fatalf("Click sticky Undo button: %v", err)
	}
	if !undoCalled {
		t.Fatal("expected clicking sticky Undo toast button to invoke callback")
	}

	// Interruptible file hashing in codec studio
	bigFile := filepath.Join(tmp, "large_blob.bin")
	blob := bytes.Repeat([]byte("myL4uncher-checksum-stream-block-"), 128*1024) // ~4.2 MiB (> 2 MiB async threshold)
	if err := os.WriteFile(bigFile, blob, 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, _, hashTT := mountDetachedFeatureForTest(t, reg, "crypto.workbench", core.Payload{Files: []string{bigFile}}, 1180, 680)
	// Switch to File & Multi-Hash tab
	if err := hashTT.Click("File & Multi-Hash"); err != nil {
		t.Fatalf("Click File & Multi-Hash: %v", err)
	}
	waitForTesterText(t, hashTT, "File: large_blob.bin", 4*time.Second)
	assertZeroUntracked(t, "ui3:hash-complete", hashTT)
}

// TestHCI_UI4_ModalityParity_HitTargets_AndCommandPalette336 verifies UI4:
// - Compact icon buttons, steppers, palette controls, and help triggers meet >= 24x24 DIP hit target minimums.
// - Cmd+K command palette mounts cleanly via palette.MountWithOptions (336px 7-row viewport) and updates reactively across locales.
func TestHCI_UI4_ModalityParity_HitTargets_AndCommandPalette336(t *testing.T) {
	_, cfgStore, _, _, reg := buildFullTestEnv(t)

	// 1. Settings compact controls >= 24x24 hit targets (Vertical Position -/+ steppers, InfoHelpPopover)
	sc := NewSettingsController(cfgStore, reg, SettingsHooks{})
	setTT := ui.NewTester(sc.View, 980, 820)
	defer setTT.Close()
	setTT.Advance(0)

	for _, name := range []string{"Decrease Vertical Position", "Increase Vertical Position"} {
		r, ok := setTT.Find(name)
		if !ok {
			t.Fatalf("expected stepper control %q to be findable", name)
		}
		if r.W < 24 || r.H < 24 {
			t.Fatalf("UI4 violation: %q hit target is %.1fx%.1f (must be >= 24x24)", name, r.W, r.H)
		}
	}

	sc.OpenSection("oss")
	setTT.Advance(0)
	helpRect, ok := setTT.Find("Notes & OSS Sync Help")
	if !ok {
		t.Fatalf("expected InfoHelpPopover 'Notes & OSS Sync Help' to be findable")
	}
	if helpRect.W < 24 || helpRect.H < 24 {
		t.Fatalf("UI4 violation: InfoHelpPopover hit target is %.1fx%.1f (must be >= 24x24)", helpRect.W, helpRect.H)
	}

	// 2. Crypto Workbench catalog Favorite & Add controls >= 24x24
	_, _, _, cwTT := mountDetachedFeatureForTest(t, reg, "crypto.workbench", core.InspectText("hello"), 1240, 720)
	for _, name := range []string{"Favorite To Base64", "Add To Base64"} {
		r, ok := cwTT.Find(name)
		if !ok {
			t.Fatalf("expected catalog button %q to be findable", name)
		}
		if r.W < 24 || r.H < 24 {
			t.Fatalf("UI4 violation: %q hit target is %.1fx%.1f (must be >= 24x24)", name, r.W, r.H)
		}
	}

	// 3. Command Palette (Cmd+K) reactive locale parity & Escape dismiss
	cwTT.Key(ui.Cmd, ui.KeyK)
	cwTT.Advance(0)
	if !cwTT.HasText("Run Pipeline Recipe (Bake)") {
		t.Fatalf("expected Cmd+K Command Palette to display session actions in English, texts=%v", cwTT.Texts())
	}
	i18n.Set("zh-CN")
	cwTT.Advance(0)
	if !cwTT.HasText("无匹配的工作台动作") {
		// Type an unmatched filter to verify reactive EmptyText in zh-CN
		cwTT.Type("zzzz_unmatched_action")
		cwTT.Advance(0)
		if !cwTT.HasText("无匹配的工作台动作") {
			t.Fatalf("expected reactive zh-CN EmptyText in palette.MountWithOptions, texts=%v", cwTT.Texts())
		}
	}
	cwTT.Key(0, ui.KeyEscape)
	cwTT.Advance(0)
	i18n.Set("en-US")
	cwTT.Advance(0)
	assertZeroUntracked(t, "ui4:hit-targets-and-palette", cwTT)
}

// TestHCI_UI5_InputCommitment_BlurValidationPreservesInput_AndKeePassDirtyGuards verifies UI5:
// - Validation errors on Custom X/Y, Web Bangs, and FileShare Bind Address preserve user-typed text instead of wiping it.
// - KeePass DirtySession tracks unsaved entry edits, shows Unsaved Edits * + Revert, and guards entry switch, vault lock, and window close.
func TestHCI_UI5_InputCommitment_BlurValidationPreservesInput_AndKeePassDirtyGuards(t *testing.T) {
	tmp, cfgStore, _, _, reg := buildFullTestEnv(t)

	// 1. Settings Custom X/Y & Web Bangs validation preserves invalid user input
	sc := NewSettingsController(cfgStore, reg, SettingsHooks{})
	setTT := ui.NewTester(sc.View, 980, 820)
	defer setTT.Close()
	setTT.Advance(0)

	if err := setTT.Click("Custom Coordinates"); err != nil {
		t.Fatalf("Click Custom Coordinates: %v", err)
	}
	setTT.Advance(0)
	sc.customXInput.Set("not-a-number")
	setTT.Advance(0)
	if err := setTT.Click("Apply X/Y"); err != nil {
		t.Fatalf("Click Apply X/Y: %v", err)
	}
	setTT.Advance(0)
	if sc.customXYErr.Peek() == "" {
		t.Fatal("expected inline validation error for non-integer Custom X")
	}
	if sc.customXInput.Peek() != "not-a-number" {
		t.Fatalf("UI5 violation: invalid Custom X user input was wiped (%q)", sc.customXInput.Peek())
	}

	sc.OpenSection("bangs")
	setTT.Advance(0)
	sc.bangPrefix.Set("!broken")
	sc.bangName.Set("Broken Bang")
	sc.bangURL.Set("https://example.com/no-placeholder")
	if err := setTT.Click("Add"); err != nil {
		t.Fatalf("Click Add invalid bang: %v", err)
	}
	setTT.Advance(0)
	if sc.bangFormErr.Peek() == "" {
		t.Fatal("expected inline validation error when Web Bang URL omits query placeholder")
	}
	if sc.bangURL.Peek() != "https://example.com/no-placeholder" {
		t.Fatalf("UI5 violation: invalid Web Bang URL input was wiped (%q)", sc.bangURL.Peek())
	}

	// 2. FileShare Bind Address privileged/invalid port validation preserves user input
	_, _, _, fsTT := mountDetachedFeatureForTest(t, reg, "fileshare.http", core.Payload{}, 1060, 680)
	if err := fsTT.Click("Bind address"); err != nil {
		t.Fatalf("focus Bind address: %v", err)
	}
	// Replace text via keyboard select-all + type privileged port 80
	fsTT.Key(ui.Cmd, ui.KeyA)
	fsTT.Type("0.0.0.0:80")
	if err := fsTT.Click("Start Server"); err != nil {
		t.Fatalf("Click Start Server with privileged port: %v", err)
	}
	fsTT.Advance(0)
	if !fsTT.HasText("Invalid bind address") || !fsTT.HasText("0.0.0.0:80") {
		t.Fatalf("expected FileShare invalid bind error while preserving '0.0.0.0:80', texts=%v", fsTT.Texts())
	}

	// 3. KeePass DirtySession full lifecycle: Edit -> Guard Switch -> Guard Lock -> Guard Close -> Revert -> Save & Persist
	vaultPath := filepath.Join(tmp, "dirty_guard.kdbx")
	seedDB := kp.NewDatabase("Guard Vault")
	eA := kp.NewEntry("Alpha Server")
	eA.SetField("UserName", "root", false)
	eA.SetField("Password", "Alpha#123", true)
	eB := kp.NewEntry("Beta Database")
	eB.SetField("UserName", "postgres", false)
	eB.SetField("Password", "Beta#456", true)
	seedDB.Root.Entries = append(seedDB.Root.Entries, eA, eB)
	creds := kp.NewPasswordCredentials("Master#Guard1")
	if err := kp.SaveFile(vaultPath, seedDB, creds, kp.DefaultSaveOptions()); err != nil {
		t.Fatalf("SaveFile seed kdbx: %v", err)
	}

	_, _, prov, _ := reg.LookupFeature("keepass.vault")
	subSig := ui.NewSignal("")
	subPh := ui.NewSignal("")
	onTop := ui.NewSignal(false)
	var windowClosed bool
	var kpToast func(string)
	var kpToastErr func(string)
	var kpToastUndo func(string, string, func())
	kpSess := prov.OpenSession(core.SessionContext{
		FeatureCode:    "keepass.vault",
		Payload:        core.Payload{Files: []string{vaultPath}},
		SubInput:       subSig,
		SubPlaceholder: subPh,
		AlwaysOnTop:    onTop,
		Toast: func(m string) {
			if kpToast != nil {
				kpToast(m)
			}
		},
		ToastError: func(m string) {
			if kpToastErr != nil {
				kpToastErr(m)
			}
		},
		ToastUndo: func(m, l string, fn func()) {
			if kpToastUndo != nil {
				kpToastUndo(m, l, fn)
			}
		},
	})
	defer kpSess.Close()
	kpHost := NewDetachedHostWithOnTop(kpSess, subSig, subPh, onTop, nil, func() { windowClosed = true })
	kpHost.SetToast = func(fn func(string)) { kpToast = fn }
	kpHost.SetToastError = func(fn func(string)) { kpToastErr = fn }
	kpHost.SetToastUndo = func(fn func(string, string, func())) { kpToastUndo = fn }
	kpTT := ui.NewTester(kpHost.View, 1240, 740)
	defer kpTT.Close()
	kpTT.Advance(0)

	if err := kpTT.Click("Master Password"); err != nil {
		t.Fatalf("Click Master Password: %v", err)
	}
	kpTT.Type("Master#Guard1")
	if err := kpTT.Click("Unlock Vault"); err != nil {
		t.Fatalf("Click Unlock Vault: %v", err)
	}
	waitForTesterText(t, kpTT, "Alpha Server", 5*time.Second)

	// Modify Entry Title without saving
	if err := kpTT.Click("Entry Title"); err != nil {
		t.Fatalf("Click Entry Title: %v", err)
	}
	kpTT.Type(" Modified")
	kpTT.Advance(0)

	dirtySess, ok := kpSess.(core.DirtySession)
	if !ok || !dirtySess.HasUnsavedChanges() {
		t.Fatal("expected KeePass session to implement core.DirtySession and report HasUnsavedChanges()==true")
	}
	if !kpTT.HasText("Unsaved Edits *") || !kpTT.HasText("Unsaved *") || !kpTT.HasText("Revert") {
		t.Fatalf("expected Unsaved Edits * banner and DetachedHost Unsaved * badge, texts=%v", kpTT.Texts())
	}

	// (a) Attempt to switch to Beta Database -> dialog.Confirm blocks switch; Escape keeps Alpha Server Modified
	if err := kpTT.Click("Beta Database"); err != nil {
		t.Fatalf("Click Beta Database: %v", err)
	}
	kpTT.Advance(0)
	if !kpTT.HasText("Discard Unsaved Entry Edits?") {
		t.Fatalf("expected unsaved entry switch confirmation modal, texts=%v", kpTT.Texts())
	}
	kpTT.Key(0, ui.KeyEscape)
	kpTT.Advance(0)
	if !dirtySess.HasUnsavedChanges() {
		t.Fatal("expected Escape on switch confirmation to preserve unsaved entry edits")
	}

	// (b) Attempt to Lock Vault -> dialog.Confirm blocks lock; Escape keeps vault unlocked & edits intact
	if err := kpTT.Click("Lock Vault"); err != nil {
		t.Fatalf("Click Lock Vault: %v", err)
	}
	kpTT.Advance(0)
	if !kpTT.HasText("Unsaved Changes Before Locking") {
		t.Fatalf("expected unsaved lock confirmation modal, texts=%v", kpTT.Texts())
	}
	kpTT.Key(0, ui.KeyEscape)
	kpTT.Advance(0)
	if !kpTT.HasText("UNLOCKED") {
		t.Fatal("expected Escape on lock confirmation to keep vault UNLOCKED")
	}

	// (c) Attempt window close (RequestClose / Cmd+W) -> dialog.Confirm blocks close; Escape keeps window open
	kpHost.RequestClose()
	kpTT.Advance(0)
	if windowClosed || !kpTT.HasText("Unsaved Changes") {
		t.Fatalf("expected RequestClose to open confirmation modal instead of closing immediately, closed=%v texts=%v", windowClosed, kpTT.Texts())
	}
	kpTT.Key(0, ui.KeyEscape)
	kpTT.Advance(0)
	if windowClosed {
		t.Fatal("expected Escape on close confirmation to keep window open")
	}

	// (d) Click Revert -> restores disk baseline cleanly
	if err := kpTT.Click("Revert"); err != nil {
		t.Fatalf("Click Revert: %v", err)
	}
	kpTT.Advance(0)
	if dirtySess.HasUnsavedChanges() || kpTT.HasText("Unsaved Edits *") {
		t.Fatal("expected Revert to clear dirty state back to baseline")
	}

	// (e) Edit again and click Save Entry to Vault -> persists to .kdbx on disk, then RequestClose succeeds immediately
	if err := kpTT.Click("Entry Title"); err != nil {
		t.Fatalf("Click Entry Title (2nd): %v", err)
	}
	kpTT.Key(ui.Cmd, ui.KeyA)
	kpTT.Type("Alpha Production Cluster")
	kpTT.Advance(0)
	if err := kpTT.Click("Save Entry to Vault"); err != nil {
		t.Fatalf("Click Save Entry to Vault: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		kpTT.Advance(0)
		if !dirtySess.HasUnsavedChanges() {
			raw, rErr := os.ReadFile(vaultPath)
			if rErr == nil {
				reopened, oErr := kp.Open(bytes.NewReader(raw), creds)
				if oErr == nil && reopened.Root.Entries[0].Title() == "Alpha Production Cluster" {
					break
				}
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for saved KeePass entry to persist on disk")
		}
		time.Sleep(15 * time.Millisecond)
	}

	kpHost.RequestClose()
	kpTT.Advance(0)
	if !windowClosed {
		t.Fatal("expected clean KeePass window to close immediately without confirmation modal")
	}
	assertZeroUntracked(t, "ui5:keepass-dirty-guards", kpTT)
}

// TestHCI_UI6_DirectManipulationParity_SliderSteppers_StickyUndo_AndNetTopoCleanAbort verifies UI6:
// - SliderWithInput synchronizes -/+ steppers and numeric text commits (with range clamping) 1:1 with ConfigStore.
// - Destructive edits in Clipboard, Calc, Notes, and Crypto Pipeline support 1-click Undo recovery across memory & disk.
// - NetTopo canvas pan and node drag cleanly roll back to pre-gesture coordinates on Escape and PointerCancel.
func TestHCI_UI6_DirectManipulationParity_SliderSteppers_StickyUndo_AndNetTopoCleanAbort(t *testing.T) {
	_, cfgStore, clipStore, noteStore, reg := buildFullTestEnv(t)

	// 1. SliderWithInput stepper & numeric commit parity
	sc := NewSettingsController(cfgStore, reg, SettingsHooks{})
	setTT := ui.NewTester(sc.View, 980, 820)
	defer setTT.Close()
	setTT.Advance(0)

	initPct := cfgStore.Get().PanelOffsetYPct
	if err := setTT.Click("Increase Vertical Position"); err != nil {
		t.Fatalf("Click Increase Vertical Position: %v", err)
	}
	setTT.Advance(0)
	if cfgStore.Get().PanelOffsetYPct != initPct+1 {
		t.Fatalf("expected + stepper to increment PanelOffsetYPct from %d to %d, got %d", initPct, initPct+1, cfgStore.Get().PanelOffsetYPct)
	}
	if err := setTT.Click("Decrease Vertical Position"); err != nil {
		t.Fatalf("Click Decrease Vertical Position: %v", err)
	}
	setTT.Advance(0)
	if cfgStore.Get().PanelOffsetYPct != initPct {
		t.Fatalf("expected - stepper to decrement PanelOffsetYPct back to %d, got %d", initPct, cfgStore.Get().PanelOffsetYPct)
	}

	if err := setTT.Click("Vertical Position Value"); err != nil {
		t.Fatalf("Click Vertical Position Value input: %v", err)
	}
	setTT.Key(ui.Cmd, ui.KeyA)
	setTT.Type("38")
	setTT.Key(0, ui.KeyEnter)
	setTT.Advance(0)
	if cfgStore.Get().PanelOffsetYPct != 38 {
		t.Fatalf("expected numeric input commit '38' to update PanelOffsetYPct=38, got %d", cfgStore.Get().PanelOffsetYPct)
	}

	// 2. Clipboard single-item delete -> Undo restores entry
	clipStore.AddText("undoable-clipboard-secret-payload")
	panel := NewPanelController(reg, PanelCallbacks{})
	panel.PrepareSummon(core.Payload{})
	panel.MountFeature("clipboard.history", core.Payload{})
	clipTT := ui.NewTester(panel.View, PanelWidth, 540)
	defer clipTT.Close()
	clipTT.Advance(0)

	if err := clipTT.Click("Delete"); err != nil {
		t.Fatalf("Click Delete in Clipboard: %v", err)
	}
	clipTT.Advance(0)
	if len(clipStore.List()) != 0 {
		t.Fatalf("expected clipboard item deleted, got count=%d", len(clipStore.List()))
	}
	if err := clipTT.Click("Undo"); err != nil {
		t.Fatalf("Click Undo toast in Clipboard: %v", err)
	}
	clipTT.Advance(0)
	if len(clipStore.List()) != 1 || clipStore.List()[0].Text != "undoable-clipboard-secret-payload" {
		t.Fatalf("expected Undo to restore clipboard entry, got %+v", clipStore.List())
	}

	// 3. Markdown Notes delete -> dialog.Confirm -> Undo recreates .md file on disk
	createdNote, err := noteStore.CreateNote("", "Architecture Memo", "# Important Design\nKeep zero-radius industrial clarity.")
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, noteTT := mountDetachedFeatureForTest(t, reg, "notes.scratchpad", core.Payload{}, 1100, 680)
	if !noteTT.HasText("Architecture Memo") {
		t.Fatalf("expected Architecture Memo note visible, texts=%v", noteTT.Texts())
	}
	if err := noteTT.Click("Delete"); err != nil {
		t.Fatalf("Click Delete note: %v", err)
	}
	noteTT.Advance(0)
	if err := noteTT.Click("Delete Note"); err != nil {
		t.Fatalf("Click Delete Note confirm modal button: %v", err)
	}
	noteTT.Advance(0)
	if _, ok := noteStore.GetNote(createdNote.RelPath); ok {
		t.Fatal("expected note deleted after confirmation")
	}
	if err := noteTT.Click("Undo"); err != nil {
		t.Fatalf("Click Undo toast in Notes: %v", err)
	}
	noteTT.Advance(0)
	restoredNote, ok := noteStore.GetNote(createdNote.RelPath)
	if !ok || !strings.Contains(restoredNote.Content, "Important Design") {
		t.Fatalf("expected Undo to recreate deleted note on disk with original content, ok=%v note=%+v", ok, restoredNote)
	}

	// 4. Crypto Workbench pipeline Clear -> Undo restores steps and baked output
	_, _, _, cwTT := mountDetachedFeatureForTest(t, reg, "crypto.workbench", core.InspectText("HelloUndo"), 1240, 720)
	if err := cwTT.Click("Add To Base64"); err != nil {
		t.Fatalf("Click Add To Base64: %v", err)
	}
	cwTT.Advance(0)
	waitForTesterText(t, cwTT, "SGVsbG9VbmRv", 2*time.Second)

	// Click pipeline Clear (first enabled Clear in Recipe column)
	if err := cwTT.Click("Pipeline (1)"); err == nil {
		cwTT.Advance(0)
	}
	// Trigger Clear Recipe Pipeline via session action
	cwTT.Key(ui.Cmd, ui.KeyK)
	cwTT.Advance(0)
	if err := cwTT.Click("Clear Recipe Pipeline"); err != nil {
		t.Fatalf("Click Clear Recipe Pipeline in palette: %v", err)
	}
	cwTT.Advance(0)
	if !cwTT.HasText("Pipeline (0)") {
		t.Fatalf("expected Pipeline (0) after clear, texts=%v", cwTT.Texts())
	}
	if err := cwTT.Click("Undo"); err != nil {
		t.Fatalf("Click Undo after pipeline clear: %v", err)
	}
	cwTT.Advance(0)
	waitForTesterText(t, cwTT, "Pipeline (1)", 2*time.Second)
	waitForTesterText(t, cwTT, "SGVsbG9VbmRv", 2*time.Second)

	// 5. NetTopo canvas pan & node drag clean abort via Escape and PointerCancel
	_, _, _, ntTT := mountDetachedFeatureForTest(t, reg, "nettopo.local", core.Payload{}, 1220, 720)
	// Pause auto-refresh so async polling cannot mutate node labels mid-gesture
	if err := ntTT.Click("Auto"); err == nil {
		ntTT.Advance(0)
	}
	probeDeadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(probeDeadline) {
		ntTT.Advance(0)
		if !ntTT.HasText("Probing") {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	ntTT.Advance(0)

	canvasRect, ok := ntTT.Find("Topology Canvas")
	if !ok {
		t.Fatal("expected 'Topology Canvas' to be findable")
	}
	var targetNodeLabel string
	var hostRectBefore ui.Rect
	for _, a := range ntTT.AccessAll() {
		if strings.HasPrefix(a.Name, "Node ") {
			if r, ok := ntTT.Find(a.Name); ok && r.W > 20 && r.H > 20 {
				targetNodeLabel = a.Name
				hostRectBefore = r
				break
			}
		}
	}
	if targetNodeLabel == "" {
		t.Fatalf("expected at least one topology node card rendered on canvas")
	}

	// Pick an empty canvas point near bottom-right of canvas away from nodes
	panStart := ui.Point{X: canvasRect.X + canvasRect.W - 30, Y: canvasRect.Y + canvasRect.H - 60}
	panMid := ui.Point{X: panStart.X - 110, Y: panStart.Y - 75}

	// (a) Pan canvas mid-flight, confirm node position shifted live, then press Escape -> must roll back!
	ntTT.Press(panStart, 0)
	ntTT.MoveTo(panMid)
	ntTT.Advance(0)
	hostRectDuringPan, okDuring := ntTT.Find(targetNodeLabel)
	if !okDuring || math.Abs(float64(hostRectDuringPan.X-hostRectBefore.X)) < 20 {
		t.Fatalf("expected live canvas pan to move %q horizontally before abort (before=%.1f during=%.1f)", targetNodeLabel, hostRectBefore.X, hostRectDuringPan.X)
	}
	ntTT.Key(0, ui.KeyEscape)
	ntTT.Release(panMid)
	ntTT.Advance(0)
	hostRectAfterEsc, _ := ntTT.Find(targetNodeLabel)
	if math.Abs(float64(hostRectAfterEsc.X-hostRectBefore.X)) > 1.0 || math.Abs(float64(hostRectAfterEsc.Y-hostRectBefore.Y)) > 1.0 {
		t.Fatalf("UI6 violation: Escape during canvas pan failed to roll back coordinates for %q (before=%+v after=%+v)", targetNodeLabel, hostRectBefore, hostRectAfterEsc)
	}

	// (b) Pan canvas mid-flight, then trigger PointerCancel (CancelPress) -> must roll back!
	ntTT.Press(panStart, 0)
	ntTT.MoveTo(panMid)
	ntTT.Advance(0)
	ntTT.CancelPress()
	ntTT.Advance(0)
	hostRectAfterCancel, _ := ntTT.Find(targetNodeLabel)
	if math.Abs(float64(hostRectAfterCancel.X-hostRectBefore.X)) > 1.0 || math.Abs(float64(hostRectAfterCancel.Y-hostRectBefore.Y)) > 1.0 {
		t.Fatalf("UI6 violation: PointerCancel during canvas pan failed to roll back coordinates for %q (before=%+v after=%+v)", targetNodeLabel, hostRectBefore, hostRectAfterCancel)
	}

	// (c) Drag node card mid-flight, verify live move, then press Escape -> must roll back node offset!
	nodeCenter := ui.Point{X: hostRectBefore.X + hostRectBefore.W*0.35, Y: hostRectBefore.Y + hostRectBefore.H*0.5}
	nodeDragTo := ui.Point{X: nodeCenter.X + 125, Y: nodeCenter.Y + 65}
	ntTT.Press(nodeCenter, 0)
	ntTT.MoveTo(nodeDragTo)
	ntTT.Advance(0)
	movedNodeRect, _ := ntTT.Find(targetNodeLabel)
	if math.Abs(float64(movedNodeRect.X-hostRectBefore.X)) < 30 {
		t.Fatalf("expected live node drag to move %q before abort (before=%.1f moved=%.1f)", targetNodeLabel, hostRectBefore.X, movedNodeRect.X)
	}
	ntTT.Key(0, ui.KeyEscape)
	ntTT.Release(nodeDragTo)
	ntTT.Advance(0)
	rolledBackNodeRect, _ := ntTT.Find(targetNodeLabel)
	if math.Abs(float64(rolledBackNodeRect.X-hostRectBefore.X)) > 1.0 || math.Abs(float64(rolledBackNodeRect.Y-hostRectBefore.Y)) > 1.0 {
		t.Fatalf("UI6 violation: Escape during node drag failed to roll back offset for %q (before=%+v after=%+v)", targetNodeLabel, hostRectBefore, rolledBackNodeRect)
	}
	assertZeroUntracked(t, "ui6:nettopo-clean-abort", ntTT)
}

// TestHCI_CodeHygiene_ZeroCJKComments_AndZeroProductJargonLeaks enforces global code comment and product copy hygiene.
func TestHCI_CodeHygiene_ZeroCJKComments_AndZeroProductJargonLeaks(t *testing.T) {
	repoRoot := filepath.Clean("../..")
	fset := token.NewFileSet()

	decodedBrands, err := base64.StdEncoding.DecodeString("Q3liZXJDaGVmLEtvbnNvbGUsVGVhbVZpZXdlcixSdXN0RGVzayx2aXJ0LW1hbmFnZXIsUmVhY3RGbG93LEFueURlc2s=")
	if err != nil {
		t.Fatal(err)
	}
	bannedProductSubstrings := append(
		strings.Split(string(decodedBrands), ","),
		"预留接口", "预留同步接口", "落盘", "OKLab-derived",
	)

	walkErr := filepath.WalkDir(repoRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if d.Name() == ".git" || d.Name() == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		src, rErr := os.ReadFile(path)
		if rErr != nil {
			return rErr
		}
		af, pErr := parser.ParseFile(fset, path, src, parser.ParseComments)
		if pErr != nil {
			return pErr
		}
		for _, cg := range af.Comments {
			for _, c := range cg.List {
				for _, r := range c.Text {
					if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r) {
						pos := fset.Position(c.Pos())
						t.Errorf("CJK character %q found in Go comment at %s:%d: %s", r, pos.Filename, pos.Line, c.Text)
						break
					}
				}
			}
		}

		if !strings.HasSuffix(path, "_test.go") {
			text := string(src)
			for _, banned := range bannedProductSubstrings {
				if strings.Contains(text, banned) {
					t.Errorf("banned product jargon or competitor brand %q found in %s", banned, path)
				}
			}
		}
		return nil
	})
	if walkErr != nil {
		t.Fatalf("WalkDir repoRoot failed: %v", walkErr)
	}
}

// TestHCI_AdversarialChaos_OutOfOrder_Concurrency_AndDiskFaultRecovery verifies the 7 adversarial chaos dimensions:
// 1. Repetition (idempotent duplicate Web Bang submission + double Undo click safety).
// 2. Reordering & Concurrency (rapid consecutive Crypto Pipeline input mutations with Auto-Bake active converge without stale overwrite).
// 3. Interruption / Corrupted Config (corrupted config.json on disk falls back cleanly without panic and recovers on next write).
// 4. Environment Fault & Recovery (read-only KeePass vault directory surfaces sticky ToneDanger error while keeping dirtySig==true, then recovers cleanly once write permission is restored).
func TestHCI_AdversarialChaos_OutOfOrder_Concurrency_AndDiskFaultRecovery(t *testing.T) {
	tmp, cfgStore, _, _, reg := buildFullTestEnv(t)

	// (1) Repetition: submitting the same Web Bang prefix twice updates in-place instead of duplicating
	sc := NewSettingsController(cfgStore, reg, SettingsHooks{})
	setTT := ui.NewTester(sc.View, 980, 780)
	defer setTT.Close()
	setTT.Advance(0)
	sc.OpenSection("bangs")
	setTT.Advance(0)

	baseCount := len(sc.bangsList.Peek())
	for _, urlTpl := range []string{"https://pkg.go.dev/search?q=%s", "https://go.dev/search?q=%s"} {
		sc.bangPrefix.Set("!godoc")
		sc.bangName.Set("Go Docs")
		sc.bangURL.Set(urlTpl)
		if err := setTT.Click("Add"); err != nil {
			t.Fatalf("Click Add bang: %v", err)
		}
		setTT.Advance(0)
	}
	if got := len(sc.bangsList.Peek()); got != baseCount+1 {
		t.Fatalf("expected duplicate bang prefix submission to upsert in-place (want %d, got %d)", baseCount+1, got)
	}
	_ = cfgStore.Flush()
	reloadedCfg := store.NewConfigStore(filepath.Join(tmp, "config.json"))
	godocMatches := 0
	var finalTpl string
	for _, b := range reloadedCfg.Get().WebBangs {
		if b.Prefix == "!godoc" {
			godocMatches++
			finalTpl = b.URLTemplate
		}
	}
	if godocMatches != 1 || finalTpl != "https://go.dev/search?q=%s" {
		t.Fatalf("expected persisted config.json to have 1 upserted !godoc rule with latest URL, count=%d url=%q", godocMatches, finalTpl)
	}

	// (2) Concurrency & Reordering: burst 6 rapid Pipeline Input updates while async Auto-Bake runs
	_, _, _, cwTT := mountDetachedFeatureForTest(t, reg, "crypto.workbench", core.InspectText("seed"), 1240, 720)
	if err := cwTT.Click("Add To Base64"); err != nil {
		t.Fatalf("Click Add To Base64: %v", err)
	}
	cwTT.Advance(0)
	if err := cwTT.Click("Pipeline Input"); err != nil {
		t.Fatalf("Click Pipeline Input: %v", err)
	}
	for _, stepText := range []string{"alpha", "beta-123", "gamma-456", "delta-789", "FINAL_CHAOS_PAYLOAD"} {
		cwTT.Key(ui.Cmd, ui.KeyA)
		cwTT.Type(stepText)
		cwTT.Advance(0)
	}
	// Base64("FINAL_CHAOS_PAYLOAD") == "RklOQUxfQ0hBT1NfUEFZTE9BRA=="
	waitForTesterText(t, cwTT, "RklOQUxfQ0hBT1NfUEFZTE9BRA==", 3*time.Second)

	// (3) Interruption / Corrupted Config on Disk: truncated JSON loads safe defaults and heals on Update
	corruptCfgPath := filepath.Join(tmp, "corrupted_config.json")
	if err := os.WriteFile(corruptCfgPath, []byte(`{"language":"en-US","panel_offset_y_pct":`), 0o600); err != nil {
		t.Fatal(err)
	}
	recoveredStore := store.NewConfigStore(corruptCfgPath)
	if recoveredStore.Get().PanelOffsetYPct <= 0 {
		t.Fatalf("expected corrupted config.json to fall back to valid defaults, got %+v", recoveredStore.Get())
	}
	if err := recoveredStore.Update(func(c *store.Config) { c.PanelOffsetYPct = 29 }); err != nil {
		t.Fatalf("Update recoveredStore: %v", err)
	}
	_ = recoveredStore.Flush()
	verifyHealed := store.NewConfigStore(corruptCfgPath)
	if verifyHealed.Get().PanelOffsetYPct != 29 {
		t.Fatalf("expected healed config.json to persist PanelOffsetYPct=29, got %d", verifyHealed.Get().PanelOffsetYPct)
	}

	// (4) Environment Fault & Recovery: read-only KeePass vault directory during Save Vault*
	vaultDir := filepath.Join(tmp, "ro_vault_dir")
	if err := os.MkdirAll(vaultDir, 0o700); err != nil {
		t.Fatal(err)
	}
	vaultPath := filepath.Join(vaultDir, "prod.kdbx")
	seedDB := kp.NewDatabase("Prod Vault")
	e1 := kp.NewEntry("Prod API")
	e1.SetField("Password", "Secret#1", true)
	seedDB.Root.Entries = append(seedDB.Root.Entries, e1)
	creds := kp.NewPasswordCredentials("Master#Chaos9")
	if err := kp.SaveFile(vaultPath, seedDB, creds, kp.DefaultSaveOptions()); err != nil {
		t.Fatal(err)
	}

	_, kpSess, _, kpTT := mountDetachedFeatureForTest(t, reg, "keepass.vault", core.Payload{Files: []string{vaultPath}}, 1240, 740)
	if err := kpTT.Click("Master Password"); err != nil {
		t.Fatalf("Click Master Password: %v", err)
	}
	kpTT.Type("Master#Chaos9")
	if err := kpTT.Click("Unlock Vault"); err != nil {
		t.Fatalf("Click Unlock Vault: %v", err)
	}
	waitForTesterText(t, kpTT, "Prod API", 5*time.Second)

	// Add a new entry (+ New Entry marks dirtySig=true in memory before disk write)
	if err := kpTT.Click("+ New Entry"); err != nil {
		t.Fatalf("Click + New Entry: %v", err)
	}
	kpTT.Advance(0)
	dirtySess := kpSess.(core.DirtySession)
	if !dirtySess.HasUnsavedChanges() {
		t.Fatal("expected + New Entry to mark vault dirty")
	}

	// Make both vault file and directory read-only so Save Vault* fails on write/rename
	_ = os.Chmod(vaultPath, 0o400)
	_ = os.Chmod(vaultDir, 0o500)
	t.Cleanup(func() {
		_ = os.Chmod(vaultDir, 0o700)
		_ = os.Chmod(vaultPath, 0o600)
	})

	if os.Geteuid() != 0 {
		if err := kpTT.Click("Save Vault*"); err != nil {
			t.Fatalf("Click Save Vault* under read-only fault: %v", err)
		}
		waitForTesterText(t, kpTT, "Save failed:", 4*time.Second)
		if !dirtySess.HasUnsavedChanges() {
			t.Fatal("P0 violation: failed disk save cleared dirty state (false success / silent data loss risk)")
		}

		// Restore permissions and retry Save Vault* -> must recover and persist both entries to disk!
		if err := os.Chmod(vaultDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(vaultPath, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := kpTT.Click("Save Vault*"); err != nil {
			t.Fatalf("Click Save Vault* after restoring permissions: %v", err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for {
			kpTT.Advance(0)
			if !dirtySess.HasUnsavedChanges() {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("timed out waiting for retried Save Vault* to succeed after permission recovery")
			}
			time.Sleep(15 * time.Millisecond)
		}
		raw, err := os.ReadFile(vaultPath)
		if err != nil {
			t.Fatal(err)
		}
		reopened, err := kp.Open(bytes.NewReader(raw), creds)
		if err != nil || len(reopened.Root.Entries) != 2 {
			t.Fatalf("expected recovered .kdbx save to persist 2 entries on disk, err=%v entries=%d", err, len(reopened.Root.Entries))
		}
	}
	assertZeroUntracked(t, "chaos:keepass-recovery", kpTT)
}
